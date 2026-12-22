package auth

// 凭据管理与口令登录（docs/lessons/identity-security.md §2，architecture
// §12）。naslo-avp 起控制库是凭据材料的唯一权威：密码 PHC 经
// identity.SealSecret 密封落 secret_blobs（确定性 ref auth/password/<uid>，
// purpose auth.password），identity_credentials 行持 epoch 与引用；本文件
// 剩下的文件面只有 bootstrap 窗口（token 认领/回滚、mint stamp、numericId
// 镜像）。派生一律在写事务外（D-12）；改密吊销旧会话走 SetSessionRevoker
// 钩子第二步（不许把吊销合并进凭据写——OnRevoke 必须提交后锁外发；间隙由
// Resolve 的每请求 epoch 门自愈，与文件店语义等价）。

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
)

// BootstrapTTL is the lifetime of the first-install bootstrap token
// (identity-security.md §2 首装 bootstrap: root-only 本地一次性 15 min
// bootstrap token，原子认领). The token is a bearer credential ONLY inside
// this window from its recorded mint time, and exactly one claim consumes
// it durably.
const BootstrapTTL = 15 * time.Minute

// This package's wire-error vocabulary extension. The shared codes
// (SCHEMA_INVALID for the new-password policy, NOT_FOUND for unknown UIDs,
// PERMISSION_DENIED for lifecycle-refused targets, UNAUTHORIZED for dead
// bootstrap credentials) are used without redeclaration; two conditions
// have no home in the shared vocabulary:
//
//   - CREDENTIAL_INVALID: credential material the binary refuses to verify
//     — wrong algorithm marker, unparsable PHC, below-baseline parameters,
//     epoch below 1. Fail-closed by design, never retryable.
//   - BOOTSTRAP_CLAIM_ESTABLISHED: the bootstrap-claim compensation window
//     is closed (the establishment half committed durably), so a late
//     rollback must be refused instead of reverting the store half against
//     the committed half (the reverse half-state).
const (
	CodeCredentialInvalid         errs.Code = "CREDENTIAL_INVALID"
	CodeBootstrapClaimEstablished errs.Code = "BOOTSTRAP_CLAIM_ESTABLISHED"
)

func init() {
	errs.Declare(CodeCredentialInvalid)
	errs.Define(CodeCredentialInvalid, 500, errs.Terminal)
	errs.Declare(CodeBootstrapClaimEstablished)
	errs.Define(CodeBootstrapClaimEstablished, 409, errs.Replan)
}

// credentialInvalid builds the typed refusal for every "this credential
// material cannot be verified" condition.
func credentialInvalid(msg string, details ...string) error {
	return errs.E(CodeCredentialInvalid, msg, details...)
}

// DerivedCredential is a new-password credential whose expensive half is
// already paid: the policy verdict and the PHC-encoded Argon2id hash of ONE
// password, produced by DeriveCredential OUTSIDE any write transaction.
//
// D-12 (Nexora VM acceptance evidence, tests/vm-acceptance/evidence/
// S3rr-users-roles.log B.3; naslo rule in docs/audit/nexora/reports/
// identity-1.md): one Argon2id derivation costs 341-441ms on a 1 vCPU host,
// while a control-plane write budget is far tighter — deriving inside a
// write transaction turned every credential-reset confirm into SERVER_BUSY
// (8 of 9 real attempts 503). The derivation belongs UP THE CALL STACK,
// before the write transaction opens; the transaction stores the
// precomputed hash and nothing else. The password itself is gone when
// DeriveCredential returns — the PHC string is the exact bytes the store
// seals, no credential-equivalent secret beyond the sealed store itself.
type DerivedCredential struct {
	phc string
}

// Hash returns the PHC-encoded Argon2id hash in exactly the form the store
// persists (consumers re-verifying a pre-derived credential; the hash is not
// a secret beyond the sealed store itself).
func (c DerivedCredential) Hash() string { return c.phc }

// usable refuses an empty or structurally unusable pre-derived hash with
// the baseline the sealed material must satisfy: a hash the binary could
// not later verify must never be written.
func (c DerivedCredential) usable() error {
	if c.phc == "" {
		return credentialInvalid("auth: derived credential carries no hash")
	}
	if _, _, _, err := decodePasswordHash(c.phc); err != nil {
		return credentialInvalid(
			fmt.Sprintf("auth: derived credential is an unusable hash: %v", err))
	}
	return nil
}

// DeriveCredential validates the new-password policy and runs the one
// Argon2id derivation: PURE CPU — no store lock, no I/O, no transaction.
// Call it BEFORE the write transaction that stores the result (D-12) so the
// derivation never runs inside a write transaction; the transaction half is
// EstablishDerivedCredentialAudited / RotateOwnPasswordAudited.
func DeriveCredential(password string) (DerivedCredential, error) {
	if err := ValidateNewPassword(password); err != nil {
		return DerivedCredential{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return DerivedCredential{}, err
	}
	return DerivedCredential{phc: hash}, nil
}

// The non-audited write family (SetCredential/SetDerivedCredential/
// EstablishDerivedCredential and their shared applyCredential half) is
// DELETED (naslo-9i7n): it was the last 密封/行写 two-transaction drift —
// with the deterministic passwordRef the seal is a version replacement on a
// SHARED ref, so a row-write failure after a separately committed seal left
// the OLD password dead and the FAILED new one live (a half-state, not a
// harmless orphan blob). 生产零调用(naslo-pwtn 起管理面走
// EstablishDerivedCredentialAudited、自助面走 RotateOwnPasswordAudited、
// bootstrap 认领走 claimBootstrapLocked 的单 Mutate),删除即消灭「孤儿
// blob 无害」的误用面——凭据写只剩单事务审计族,未来调用方没有两段式可走。

// EstablishDerivedCredentialAudited is the admin-face establish with the
// audit row riding the SAME write transaction (naslo-x1ir①;architecture.md
// §12「审计失败只能使同一数据库事务回滚」): 主体门、密封、凭据行与
// credential.set/reset 审计行(按 established 方向;actor=管理员、
// target=被建立/重置凭据的主体,两个身份分列)一个 Mutate 内结算——审计
// INSERT 失败整支回滚,不留没有账的凭据变更。昂贵计算(Argon2 派生)仍在
// 调用方预派生(D-12:cred 已派生;事务内只有廉价的 AEAD 密封)。会话吊销
// 钩子在提交后锁外触发(与全族一致;首建无活会话,重置全灭——正确性不依
// 赖钩子,epoch 门是腰带)。
func (s *Store) EstablishDerivedCredentialAudited(ctx context.Context, uid string, cred DerivedCredential, now time.Time, actorUID string) (epoch int64, established bool, err error) {
	if err := cred.usable(); err != nil {
		return 0, false, err
	}
	hash := cred.Hash()
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		shim := txControlDB{tx: tx}
		if _, err := requireUsablePrincipal(ctx, shim, uid); err != nil {
			return err
		}
		prev, err := readCredentialEpoch(ctx, shim, uid)
		if err != nil {
			return err
		}
		// 密封先于行写(dbstore.go 文件头纪律);shim 让密封落在同一事务。
		if _, err := identity.SealSecret(ctx, shim, s.mk, passwordRef(uid), purposePassword, []byte(hash)); err != nil {
			return err
		}
		epoch = prev + 1
		if err := upsertCredentialPassword(ctx, shim, uid, epoch, passwordRef(uid), now); err != nil {
			return err
		}
		established = prev == 0
		action := auditActionCredentialSet
		if !established {
			action = auditActionCredentialReset
		}
		return appendCredentialAuditTxAs(ctx, tx, auditSourceHeader, actorUID, uid, action,
			map[string]string{"credential_epoch": strconv.FormatInt(epoch, 10)})
	})
	if err != nil {
		return 0, false, err
	}
	s.fireCredentialSessionRevoke(uid)
	return epoch, established, nil
}

// RotateOwnPasswordAudited is the SELF-SERVICE password change write half
// (naslo-vurw;architecture.md §6.1「用户可修改自己的密码」)for an
// ALREADY-DERIVED credential (DeriveCredential, run outside any write
// transaction — D-12; the current-password VERIFICATION half lives at the
// api face over AuthenticatePassword, reauth.go's handleIssue posture).
// 主体门、密封、凭据行与 credential.set 审计行(自助面形状:actor=target=
// 本人,appendCredentialAuditTx 的词汇裁决见下)一个 Mutate 内结算;epoch
// 提升 + 会话吊销钩子照 EstablishDerivedCredentialAudited 在提交后触发
// (该主体全部会话死,含发起改密的会话——改密即全灭,与 admin 重置/TOTP
// 绑定同语义,间隙由 Resolve 的每请求 epoch 门自愈)。
//
// prev==0 typed 拒绝:自助改密的前提是当前口令验证通过,而验证通过要求
// 凭据行在场——prev==0 只能是验证与写入之间凭据行被并发移除(如认领补
// 偿),此时「已验证的当前口令」不再对应任何事实,fail-closed 拒绝,绝不
// 静默降级为首建。
//
// 审计词汇裁决(naslo-vurw):credential.set 的词汇注释是「建立/轮换口令;
// 第二因子绑定确认」,credential.reset 是「管理员重置他人凭据」——自助
// 轮换自己的口令落 credential.set(与 TOTP/passkey 绑定确认的自助行同族:
// 同样 epoch 提升 + 会话全灭),actor=target=本人使行自证自助身份(管理员
// 重置行 actor≠target);不发明新词。
func (s *Store) RotateOwnPasswordAudited(ctx context.Context, uid string, cred DerivedCredential, now time.Time) (epoch int64, err error) {
	if err := cred.usable(); err != nil {
		return 0, err
	}
	hash := cred.Hash()
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		shim := txControlDB{tx: tx}
		if _, err := requireUsablePrincipal(ctx, shim, uid); err != nil {
			return err
		}
		prev, err := readCredentialEpoch(ctx, shim, uid)
		if err != nil {
			return err
		}
		if prev == 0 {
			return errs.E(errs.CodeUnauthorized,
				"auth: no local password credential to change (the verified current password no longer has a row)")
		}
		// 密封先于行写(dbstore.go 文件头纪律);shim 让密封落在同一事务。
		if _, err := identity.SealSecret(ctx, shim, s.mk, passwordRef(uid), purposePassword, []byte(hash)); err != nil {
			return err
		}
		epoch = prev + 1
		if err := upsertCredentialPassword(ctx, shim, uid, epoch, passwordRef(uid), now); err != nil {
			return err
		}
		return appendCredentialAuditTxAs(ctx, tx, auditSourceHeader, uid, uid, auditActionCredentialSet,
			map[string]string{"credential_epoch": strconv.FormatInt(epoch, 10)})
	})
	if err != nil {
		return 0, err
	}
	s.fireCredentialSessionRevoke(uid)
	return epoch, nil
}

// AuthenticatePassword resolves a loginName/password pair to its principal.
// 登录链的解析与材料都在控制库：identity.LookupLoginPrincipal 是
// loginName→principal 的唯一查询（LOCAL/USER/name 精确匹配，含 state），
// 口令材料按 credential 行的 password_ref 开封验证。
// The public answer is a single boolean: unknown login name, known name
// without a credential, a DISABLED/deleting row, and wrong password are
// indistinguishable — every refusal runs the same bounded work (decoy
// EqualCostVerify for the no-credential paths) so response timing does not
// enumerate accounts or lifecycle states (identity-security.md §2 等成本).
// A claimed bootstrap token disqualifies only the TOKEN, never the record's
// password: the intended lifecycle is set-password → claim, and the
// password survives.
//
// 读失败折叠进同一个公开答案（拒绝，绝不放行）：证据通道失效不是「没有
// 这个人」，但登录面没有 error 返回位——等成本工作照跑，结构化事实（含
// 不可验证原因）交审计缝留痕，运维可查而攻击者不可区分。
// The refusal branches carry the login-failure audit seam (login_audit.go):
// every failure fires the structured fact (login name + reason) once, after
// the equal-cost work, so the public answer and its cost shape are unchanged
// (success never audits — 成功登录不在审计词汇).
func (s *Store) AuthenticatePassword(ctx context.Context, loginName, password string) (Principal, int64, bool) {
	p, found, err := identity.LookupLoginPrincipal(ctx, s.db, loginName)
	if err != nil {
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailUnverifiable)
		return Principal{}, 0, false
	}
	if !found {
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailUnknownName)
		return Principal{}, 0, false
	}
	if p.State != identity.StateActive {
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailNotUsable)
		return Principal{}, 0, false
	}
	row, ok, err := readCredentialRow(ctx, s.db, p.UID)
	if err != nil {
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailUnverifiable)
		return Principal{}, 0, false
	}
	if !ok {
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailNoCredential)
		return Principal{}, 0, false
	}
	phc, err := identity.OpenSecret(ctx, s.db, s.mk, row.PasswordRef, purposePassword)
	if err != nil {
		// 行在而材料不可开封（引用悬空/密封面失效）：与哈希解码失败同一
		// 类——store 完整性事实，拒绝且等成本。
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailUnverifiable)
		return Principal{}, 0, false
	}
	ok, err = VerifyPassword(string(phc), password)
	if err != nil {
		// A decode error (corrupt sealed material) is refused exactly like a
		// wrong password — no distinguishing public signal, and the SAME
		// Argon2 work runs first: this branch must not be the cheap arm of
		// the enumeration-timing shape (等成本防枚举;the decode fails
		// before any hash work, so the cost is paid here). The audit row
		// records the store-integrity fact for the operator.
		EqualCostVerify(password)
		s.auditLoginFailure(loginName, loginFailUnverifiable)
		return Principal{}, 0, false
	}
	if !ok {
		s.auditLoginFailure(loginName, loginFailInvalidPassword)
		return Principal{}, 0, false
	}
	return Principal{UID: p.UID, Name: p.Name}, row.Epoch, true
}

// CredentialEpoch reports the principal's current credential epoch (0 when
// the principal has no credential row). Session authentication compares the
// epoch recorded at issue time with this value; a mismatch means the
// credential changed after the session was issued and the session must be
// refused. 读失败 typed 上抛（fail-closed：证据通道失效不得读成 0）。
func (s *Store) CredentialEpoch(ctx context.Context, uid string) (int64, error) {
	return readCredentialEpoch(ctx, s.db, uid)
}

// PrincipalByUID resolves a principal UID to its Principal (for session
// authentication, where the client never presents the login name). A row
// outside the usable lifecycle (DISABLED/DELETING/TOMBSTONED) does not
// resolve — the same answer an unknown UID gets. A claimed bootstrap token
// does not affect this resolution: it killed the token, not the principal.
func (s *Store) PrincipalByUID(ctx context.Context, uid string) (Principal, bool, error) {
	return s.LookupUID(ctx, uid)
}

// LookupUID is the minimal by-UID query of the control plane for lifecycle
// re-verification consumers (notification recipient re-check, 发送前再验:
// the recipient must still exist and be ACTIVE immediately before a send).
// ok is true only when the row exists AND is lifecycle-usable (ACTIVE) —
// one boolean carries the whole exists-and-ACTIVE answer, and a
// DISABLED/DELETING/TOMBSTONED row resolves exactly like an unknown UID.
// 读失败 typed 上抛（不折成「没有这个人」）。
func (s *Store) LookupUID(ctx context.Context, uid string) (Principal, bool, error) {
	p, err := identity.GetPrincipal(ctx, s.db, uid)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return Principal{}, false, nil
		}
		return Principal{}, false, err
	}
	if p.State != identity.StateActive {
		return Principal{}, false, nil
	}
	return Principal{UID: p.UID, Name: p.Name}, true, nil
}

// PrincipalRow resolves a principal UID to its control-plane row WITH the
// lifecycle state — the D-24a classification's read（先分类后烧）. ok is
// 「行存在」, the state verdict belongs to the caller: a NOT-yet-provisioned
// fresh-install admin（认领成功后 EnsureAdmin 才镜像行）与一个被拒身份
// （DISABLED/DELETING/TOMBSTONED）在 LookupUID 的 exists-and-ACTIVE 折叠
// 里是同一个 false，而分类必须区分「还没建」与「建了但被拒」——前者是
// ABSENT 的正常首装世界，后者才是 INCOMPLETE 的拒绝世界. ok=false 是决定
// 性的无行；读失败 typed 上抛。
func (s *Store) PrincipalRow(ctx context.Context, uid string) (identity.Principal, bool, error) {
	p, err := identity.GetPrincipal(ctx, s.db, uid)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return identity.Principal{}, false, nil
		}
		return identity.Principal{}, false, err
	}
	return p, true, nil
}

// ClaimBootstrapToken is the EXPLICIT, opt-in one-time-claim primitive for
// the first-install bootstrap token (identity-security.md §2: root-only 本
// 地一次性 15 min bootstrap token，原子认领并使其失效). When token matches
// the current bootstrap admin token exactly (constant time) AND the token
// is still inside its 15-minute window, the token is consumed: AdminToken()
// stops returning it, Authenticate() stops accepting it, and the
// consumption is PERSISTED (bootstrapClaimed marker plus emptied token in
// principals.json) — a restart reloads a consumed credential, never a live
// one. One caller wins, all later callers fail, forever. 纯文件窗操作：
// 不触凭据（adoption 走 ClaimBootstrapToken 的服务路径不写材料）。
//
// On a persistence failure the in-memory claim is rolled back so memory and
// file agree (the store's consistency rule: a failed write leaves the old
// credential intact) and the claim reports false.
func (s *Store) ClaimBootstrapToken(token string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adminToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.adminToken)) != 1 {
		return false
	}
	if !s.bootstrapFreshLocked() {
		// An expired bootstrap token is dead for every purpose, including
		// claiming: no caller can spend a stale credential to look current.
		return false
	}
	claimedIdx := -1
	for i := range s.entries {
		if s.entries[i].Token == token {
			claimedIdx = i
			break
		}
	}
	s.adminToken = ""
	if claimedIdx >= 0 {
		s.entries[claimedIdx].Token = ""
		s.entries[claimedIdx].BootstrapClaimed = true
	}
	if err := s.persistLocked(); err != nil {
		// Roll back so memory and file stay consistent; the token remains
		// valid (and the claim unmade) exactly as on disk.
		s.adminToken = token
		if claimedIdx >= 0 {
			s.entries[claimedIdx].Token = token
			s.entries[claimedIdx].BootstrapClaimed = false
		}
		return false
	}
	return true
}

// RequireFreshBootstrap reports whether the store currently holds a LIVE
// bootstrap credential: unclaimed and inside its 15-minute window. The boot
// path calls it before advertising the token to the operator, so a stale or
// consumed token is never re-printed as if usable (the token must be
// delivered out of band exactly once). A consumed bootstrap token is a
// terminal fact: this function never mints or extends credentials. When it
// reports an error the bearer token is equally dead at Authenticate time
// (same checks); the recovery path for an unclaimed-but-expired token is
// root deleting the 0600 store file to re-run first-install bootstrap. All
// three refusals are typed UNAUTHORIZED with distinct messages.
func (s *Store) RequireFreshBootstrap() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.adminToken == "" {
		return errs.E(errs.CodeUnauthorized, "auth: bootstrap token already claimed; use the local password credential (a claimed bootstrap token never revives)")
	}
	if s.bootstrapIssuedAt.IsZero() {
		return errs.E(errs.CodeUnauthorized, "auth: bootstrap token carries no mint stamp; it is not provably fresh and is refused")
	}
	if !s.now().UTC().Before(s.bootstrapIssuedAt.Add(BootstrapTTL)) {
		return errs.E(errs.CodeUnauthorized, "auth: bootstrap token expired (15-minute window passed); root may delete the principals store to re-run first-install bootstrap")
	}
	return nil
}

// bootstrapClaimRollback is the in-memory rollback image of the most recent
// successful bootstrap claim IN THIS PROCESS (D-24a): the token that was
// consumed, the window entry index it belonged to and the entry's pre-claim
// content, plus the uid whose credential row the claim wrote (the
// compensation must kill that row too — 见 RollbackBootstrapClaim).
// It is deliberately NEVER persisted — a restart cannot revive a claimed
// token (the file carries the consumed marker with the token emptied), so
// after a restart the compensation below is impossible by construction and
// the documented recovery stays root's re-bootstrap (RequireFreshBootstrap:
// root deletes the 0600 store file to re-run first-install bootstrap).
type bootstrapClaimRollback struct {
	token string
	idx   int
	entry principalRecord
	// credentialUID 是认领写下的凭据行主体：adoption 认领写在被重指的
	// uid 名下，补偿必须删同一行（文件还原+行删除两半都死才是保守方向）。
	credentialUID string
	// established records the claim's terminal state (CONCERN-B): once the
	// establishment half committed durably (MarkBootstrapClaimEstablished),
	// the compensation window is CLOSED — a later rollback must be refused
	// instead of reverting the store half against the already committed DB
	// half (the reverse half-state).
	established bool
}

// ErrBootstrapClaimEstablished is the typed sentinel returned by
// RollbackBootstrapClaim when this process's most recent claim already
// completed its establishment half: the identity committed, so compensating
// the store half would strand that committed identity (store rolled back,
// DB committed — the reverse half-state). Callers test it with errors.Is;
// the store state is untouched when it is returned.
var ErrBootstrapClaimEstablished = errs.E(CodeBootstrapClaimEstablished,
	"auth: bootstrap claim was already established; the compensation window is closed")

// MarkBootstrapClaimEstablished closes the compensation window of this
// process's most recent claim (CONCERN-B): the establishment half committed
// durably, so the store half must never be reverted afterwards. Only the
// exact token of the most recent not-yet-established claim is accepted —
// the same constant-time discipline as RollbackBootstrapClaim. The mark is
// process-local like the rollback image itself (never persisted): a restart
// has no compensation window to close by construction.
func (s *Store) MarkBootstrapClaimEstablished(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rb := s.claimRollback
	if rb == nil || token == "" || rb.established ||
		subtle.ConstantTimeCompare([]byte(token), []byte(rb.token)) != 1 {
		return false
	}
	rb.established = true
	return true
}

// ClaimBootstrapWithPassword is the FIRST-INSTALL credential-establishment
// operation (identity-security.md §2 原子认领；不存在网络默认管理员): the
// operator presents the bootstrap token AND the new local password in one
// atomic act — the password is sealed and the token is consumed by the same
// committed sequence. Doing the two halves in either order has a lockout
// window (a failed credential write after a claim leaves the administrator
// token-less and password-less), so this is one operation, not two.
//
// The claim keeps every one-time property of ClaimBootstrapToken: exact
// constant-time token match, 15-minute freshness window, durable consumed
// marker, one winner forever. On a failure of the DB half the file claim is
// compensated internally（claimRollback 图像机制）and the claim reports
// false.
func (s *Store) ClaimBootstrapWithPassword(ctx context.Context, token, password string, now time.Time) (Principal, int64, bool) {
	return s.claimBootstrap(ctx, token, password, nil, now)
}

// ClaimBootstrapWithPasswordForAdoption is the claim's restored-world form
// (D-24a, lessons: 恢复操作员重建受批准的认证资格): the SAME one-time act
// re-points the bootstrap record at an ALREADY-ESTABLISHED control-plane
// principal (uid and numeric mirror) and sets the new password — so the
// window never carries a credential under a uid the control plane does not
// carry and never mints a second same-name administrator. The caller MUST
// have verified the target's establishment first — this method only rebinds
// identity facts, it grants no rights (authorization stays with the control
// plane's role chains).
func (s *Store) ClaimBootstrapWithPasswordForAdoption(ctx context.Context, token, password, uid string, numericID int, now time.Time) (Principal, int64, bool) {
	if uid == "" || numericID <= 0 {
		return Principal{}, 0, false
	}
	return s.claimBootstrap(ctx, token, password, &adoptInto{uid: uid, numericID: numericID}, now)
}

// adoptInto is the adoption rebind target of one claim (see
// ClaimBootstrapWithPasswordForAdoption).
type adoptInto struct {
	uid       string
	numericID int
}

// claimBootstrap is the shared one-time claim: token burn (file) + password
// seal (DB), (+ optional adoption rebind). 派生在锁与事务之前（D-12；worker
// 信号量限并发，昂贵计算不进临界区）。On success the credential-change
// hook fires (outside the store lock, after the commit): the
// claimed-or-adopted principal's pre-claim sessions die with the new
// credential. A later compensation (RollbackBootstrapClaim) never
// resurrects them — a re-armable session over a restored pre-claim
// credential would be the non-conservative direction.
func (s *Store) claimBootstrap(ctx context.Context, token, password string, adopt *adoptInto, now time.Time) (Principal, int64, bool) {
	if token == "" {
		return Principal{}, 0, false
	}
	if err := ValidateNewPassword(password); err != nil {
		return Principal{}, 0, false
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Principal{}, 0, false
	}
	p, epoch, ok := s.claimBootstrapLocked(ctx, token, hash, adopt, now)
	if ok {
		s.fireCredentialSessionRevoke(p.UID)
	}
	return p, epoch, ok
}

// claimBootstrapLocked is the locked whole of claimBootstrap: the file half
// (exact one-time match, 15-minute freshness, durable consumed marker) and
// the DB half (sealed material + credential row) commit in one held lock —
// 两半之间放开锁会让并发 Rollback 在半途复活 token（旧文件店一个锁内完成
// 全部变更的原子性在这里逐字保留；冷路径，DB 写毫秒级）。The DB half is
// ONE Mutate（密封与行写同事务，naslo-pwtn 同票收口）：adoption 的
// claimUID 可能已有口令 blob，passwordRef 是确定性的——密封单独提交而行
// 写失败时 blob 已被认领口令替换而行保持旧 epoch，文件补偿还原不了 DB
// 半边（旧口令死、『认领失败』的口令反而活着）。On a DB-half failure the
// file claim is compensated in place and the claim reports false（DB 半边
// 整支回滚，盘上无任何残留）。
func (s *Store) claimBootstrapLocked(ctx context.Context, token, hash string, adopt *adoptInto, now time.Time) (Principal, int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adminToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.adminToken)) != 1 {
		return Principal{}, 0, false
	}
	if !s.bootstrapFreshLocked() {
		return Principal{}, 0, false // an expired token is dead for claiming too
	}
	claimedIdx := -1
	for i := range s.entries {
		if s.entries[i].Token == token {
			claimedIdx = i
			break
		}
	}
	if claimedIdx < 0 {
		return Principal{}, 0, false
	}
	// Rollback images.
	oldEntry := s.entries[claimedIdx]
	oldAdminToken := s.adminToken
	claimUID := oldEntry.UID

	if adopt != nil {
		s.entries[claimedIdx].UID = adopt.uid
		s.entries[claimedIdx].NumericID = adopt.numericID
		claimUID = adopt.uid
	}
	s.entries[claimedIdx].Token = ""
	s.entries[claimedIdx].BootstrapClaimed = true
	s.adminToken = ""
	if err := s.persistLocked(); err != nil {
		// Both halves roll back: the token stays valid exactly as on disk.
		s.entries[claimedIdx] = oldEntry
		s.adminToken = oldAdminToken
		return Principal{}, 0, false
	}
	// DB half: ONE write transaction — epoch 读、密封与凭据行原子（密封先
	// 于行写，dbstore.go 文件头纪律；txControlDB 垫片让密封落在同一事务，
	// EstablishDerivedCredentialAudited 同款范式）。认领半边不做主体存在
	// 门——首装世界里 principals 行要等认领成功后的 EnsureAdmin 镜像才存在
	// （D-24a 序：claim → provision → session）；epoch 沿既有行 +1
	// （adoption 撞上已有凭据的主体）否则 1。compensateFileClaim 把文件认
	// 领同步还原（内存+盘）——文件半边已提交过一次，只还原内存会让盘上留
	// 下烧掉的 token，正是要避免的半态；还原的 persist 再失败就保持认领态
	// （盘上真相，fail-closed，root 重装是文档化恢复）。
	claimedEntry := s.entries[claimedIdx]
	compensateFileClaim := func() {
		s.entries[claimedIdx] = oldEntry
		s.adminToken = oldAdminToken
		if err := s.persistLocked(); err != nil {
			// 还原失败：内存跟盘（盘上是认领态，token 保持烧掉）。
			s.entries[claimedIdx] = claimedEntry
			s.adminToken = ""
		}
	}
	var epoch int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		shim := txControlDB{tx: tx}
		prev, err := readCredentialEpoch(ctx, shim, claimUID)
		if err != nil {
			return err
		}
		if _, err := identity.SealSecret(ctx, shim, s.mk, passwordRef(claimUID), purposePassword, []byte(hash)); err != nil {
			return err
		}
		epoch = prev + 1
		return upsertCredentialPassword(ctx, shim, claimUID, epoch, passwordRef(claimUID), now)
	})
	if err != nil {
		// DB 半边整支回滚（blob 未动，旧世界原样），文件认领同步还原。
		compensateFileClaim()
		return Principal{}, 0, false
	}
	// Remember the compensation image (D-24a): while THIS process lives, a
	// claim whose establishment half failed can be undone exactly — 文件
	// 还原 + 凭据行删除（credentialUID 记账）。
	s.claimRollback = &bootstrapClaimRollback{
		token: token, idx: claimedIdx, entry: oldEntry, credentialUID: claimUID,
	}
	e := s.entries[claimedIdx]
	return Principal{UID: e.UID, Name: e.Name}, epoch, true
}

// RollbackBootstrapClaim compensates a claim whose ESTABLISHMENT half
// failed (D-24a — 原子认领 means claim + establishment: a claim that did
// not establish must not burn the one-time token nor strand a credential
// the authorization planes refuse). The token is restored to live, the
// pre-claim entry content is restored, AND the credential row the claim
// wrote is deleted — 凭据已是 DB 事实后，只还原文件会留下「token 活着、
// 口令也活着」的半态，正是补偿要消灭的东西；两半都死是保守方向（先删行
// 再还原文件，失败窗是可重试的双死）。A persistence failure keeps the
// claimed state (fail-closed, the documented root re-bootstrap remains the
// recovery). Only the exact token of this process's most recent claim is
// accepted; a restart forgets the image by construction (see
// bootstrapClaimRollback).
//
// The compensation window closes once the establishment half committed
// (MarkBootstrapClaimEstablished, CONCERN-B): a call after that returns
// (false, ErrBootstrapClaimEstablished) and changes NOTHING — reverting the
// store half against the committed DB half would be the reverse half-state.
// All other refusals (no image, wrong token, superseded claim, persistence
// failure) stay (false, nil), exactly the pre-guard bool semantics.
func (s *Store) RollbackBootstrapClaim(token string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rb := s.claimRollback
	if rb == nil || token == "" ||
		subtle.ConstantTimeCompare([]byte(token), []byte(rb.token)) != 1 {
		return false, nil
	}
	if rb.established {
		// CONCERN-B guard: the establishment half already committed, so
		// reverting the store half would strand the committed DB identity
		// (the reverse half-state). Loud typed refusal; nothing changes.
		return false, ErrBootstrapClaimEstablished
	}
	if rb.idx < 0 || rb.idx >= len(s.entries) || !s.entries[rb.idx].BootstrapClaimed {
		return false, nil
	}
	if s.adminToken != "" {
		// A later claim already superseded this one; nothing to undo.
		return false, nil
	}
	// DB compensation first（见方法注：双死是保守方向，且行删除幂等——重试
	// 补偿时 0 行即成功）。Background ctx：方法签名是文件窗形状（不加
	// ctx），内部 DB 触达用脱离请求作用域的 Background（补偿不随任何请求
	// 半途而废）。
	if err := deleteCredentialRow(context.Background(), s.db, rb.credentialUID); err != nil {
		// 删除失败：保持认领态（磁盘真相未动），下次补偿原样重试。
		return false, nil
	}
	restore := rb.entry
	restore.Token = rb.token
	restore.BootstrapClaimed = false
	saved := s.entries[rb.idx]
	s.entries[rb.idx] = restore
	s.adminToken = rb.token
	if err := s.persistLocked(); err != nil {
		// Keep the claimed state exactly as on disk; memory follows. The
		// deleted credential row makes the world conservatively dead (token
		// burned + credential gone), never half-live.
		s.entries[rb.idx] = saved
		s.adminToken = ""
		return false, nil
	}
	s.claimRollback = nil
	return true, nil
}

// BootstrapIdentity reports the live unclaimed bootstrap record's identity
// (uid, login name) WITHOUT consuming or mutating anything — the input the
// claim handler classifies BEFORE spending the one-time token (D-24a).
// ok is false when no live bootstrap credential exists (claimed, expired,
// or absent), in which case the claim itself would fail the same way.
func (s *Store) BootstrapIdentity() (uid, loginName string, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.adminToken == "" {
		return "", "", false
	}
	for i := range s.entries {
		// The live admin token IS the unclaimed record's token (one mint,
		// same string).
		if s.entries[i].Token == s.adminToken {
			name := s.entries[i].LoginName
			if name == "" {
				name = s.entries[i].Name
			}
			return s.entries[i].UID, name, true
		}
	}
	return "", "", false
}

// persistLocked rewrites the bootstrap window file atomically: same
// directory, temp name, fsync, rename. The store mutex must be held. The
// serialized shape is bootstrapWindowRecord ONLY — 遗留字段在类型上就没有
// 成员，「绝不再写回」由构造保证。
func (s *Store) persistLocked() error {
	if s.path == "" {
		return errs.E(errs.CodeInternal, "auth: store has no file path (in-memory store)")
	}
	docs := make([]bootstrapWindowRecord, 0, len(s.entries))
	for i := range s.entries {
		e := &s.entries[i]
		docs = append(docs, bootstrapWindowRecord{
			UID:              e.UID,
			Name:             e.Name,
			LoginName:        e.LoginName,
			Token:            e.Token,
			NumericID:        e.NumericID,
			TokenIssuedAt:    e.TokenIssuedAt,
			BootstrapClaimed: e.BootstrapClaimed,
		})
	}
	pf := struct {
		Principals []bootstrapWindowRecord `json:"principals"`
	}{Principals: docs}
	buf := &bytes.Buffer{}
	enc := json.NewEncoder(buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(pf); err != nil {
		return fmt.Errorf("auth: encode %s: %w", s.path, err)
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("auth: create %s: %w", tmp, err)
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		_ = f.Close()
		return fmt.Errorf("auth: write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("auth: sync %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("auth: close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("auth: rename %s: %w", tmp, err)
	}
	if err := syncDir(s.path); err != nil {
		return fmt.Errorf("auth: sync dir for %s: %w", s.path, err)
	}
	return nil
}
