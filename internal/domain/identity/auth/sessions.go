package auth

// 会话管理（naslo-gek，extract 自 Nexora sessions.go 会话半边）。naslo-avp
// 起 DB 即权威：会话行落控制库 sessions 表（migrations/v034 契约，
// token_hash 主键），无内存 map——每个读面是 Read 池上的行查询，每个写面
// 是一个 Mutate 事务。旧文件店（sessions.json）不复存在。
//
// extract 映射（旧 → 新）：
//   - SessionGateway（SQL Mutate/Read）→ naslo/internal/sqlite 的
//     Mutate/Read（单写入口 BEGIN IMMEDIATE，读池 WAL 快照）；
//   - 单调滑窗守卫 `UPDATE ... AND idle_expires_at < ?` 在 SQL 里原生
//     表达（文件店时代的锁内先比较后写在此退役）；
//   - Issue 的 principalRowAdmitsLogin → PrincipalAuthority.UsablePrincipal
//     （D-20 缝不变，由 *Store 以 DB 背书实现）；
//   - Resolve 的每请求权威查询（主体行存在+state+凭据代次；读失败 typed
//     INTERNAL 浮出，NX-0505④）逐字保留；
//   - reauth 一次性凭证已按 docs/lessons/identity-security.md §2 reauth
//     段重立并落地：见同包 reauth.go（ledger 实现,绑 principal/session/
//     purpose/digest;Prepare 验证+预留 → Commit 烧 / Release 退;5min;
//     无 20-kind 注册表）与 internal/api/reauth.go（API 面与词汇）。
//   - OnRevoke/notifyRevoke（流拆除观察者）保留：提交后、所有锁外。
//   - AllRevoke：恢复/替库场景的会话全灭入口（identity-security.md §2；
//     architecture.md §13：凭据恢复后撤销旧会话）。
//
// 纪律（docs/lessons/identity-security.md §2 会话）：token 只存 SHA-256
// （不存原 token）；idle 30min 滑动+绝对 12h 双 TTL，懒标 EXPIRED；公开
// 答案单一（不枚举生命周期）；读失败 fail-closed；纯 stdlib；错误
// naslo/internal/errs（复用 UNAUTHORIZED/INTERNAL/SCHEMA_INVALID，无新码）；
// 时间戳 jsonx 定宽 UTC；token naslo/internal/ids。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Session lifetime constants (identity-security.md §2: idle 30min 滑动 +
// 绝对 12h; the old repo's sessions.go carried the same values).
const (
	// SessionIdleTTL is the sliding idle window: every fully-successful
	// authentication read pushes it out; inactivity past it expires the
	// session.
	SessionIdleTTL = 30 * time.Minute
	// SessionAbsoluteTTL caps the session lifetime regardless of activity.
	SessionAbsoluteTTL = 12 * time.Hour
	// SessionTokenLen is the raw token size in bytes (32-byte CSPRNG → 64
	// hex characters via ids.NewHex).
	SessionTokenLen = 32
	// maxDeadSessions bounds the retained REVOKED/EXPIRED rows. Dead rows
	// authenticate nothing (a missing row is refused with the same public
	// answer), so the bound only trims history. The prune runs inside the
	// SAME write transaction that marks a row terminal（终态是死行唯一的
	// 产生方式），全局按 absolute_expires_at 最老先删。
	maxDeadSessions = 1024
)

// session states mirrored by the persisted rows; only ACTIVE
// authenticates.
const (
	sessionStateActive  = "ACTIVE"
	sessionStateRevoked = "REVOKED"
	sessionStateExpired = "EXPIRED"
)

// Session is one resolved session row.
type Session struct {
	TokenHash         string
	PrincipalUID      string
	CredentialEpoch   int64
	IssuedAt          time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
}

// PrincipalAuthority is the identity authority a SessionStore consults: at
// issue (D-20 — the act that mints authority-carrying state cross-checks the
// principal FIRST) and on EVERY authentication read（主体行存在+state+凭据
// 代次，docs/lessons/identity-security.md §2 会话）. The seam keeps sessions
// decoupled from where principals live: naslo-avp 起权威实现在控制库
// （*Store 的 DB 背书方法），缝保持不变——DB 触达方法以 ctx 首参加。
type PrincipalAuthority interface {
	// UsablePrincipal resolves uid for session purposes. ok is true only
	// when the principal EXISTS and is lifecycle-usable (ACTIVE) — one
	// verified answer carries exists-and-usable, and a DISABLED/DELETING/
	// TOMBSTONED row resolves exactly like an unknown uid (no lifecycle
	// enumeration). err != nil is an UNRESOLVED read: the session store must
	// refuse fail-closed with a typed error, never assume ok.
	UsablePrincipal(ctx context.Context, uid string) (Principal, bool, error)
	// SessionCredentialEpoch reports the principal's CURRENT credential
	// epoch; a session whose recorded epoch differs is refused (the
	// credential changed after issue). err != nil is fail-closed like
	// UsablePrincipal — an authentication chain that cannot look must never
	// assume unchanged.
	SessionCredentialEpoch(ctx context.Context, uid string) (int64, error)
}

// UsablePrincipal is the control-plane PrincipalAuthority view: the
// principals row is the lifecycle authority（state==ACTIVE 才可用；行缺失
// 是决定性 false，其余读失败 typed 上抛）.
func (s *Store) UsablePrincipal(ctx context.Context, uid string) (Principal, bool, error) {
	return s.LookupUID(ctx, uid)
}

// SessionCredentialEpoch is the control-plane epoch view: the
// identity_credentials row is the epoch authority (no row = 0).
func (s *Store) SessionCredentialEpoch(ctx context.Context, uid string) (int64, error) {
	return readCredentialEpoch(ctx, s.db, uid)
}

// SetSessionRevoker wires the credential-change session revocation hook
// (the old repo's seam name). NewSessionStore wires it automatically when
// the control-plane store is the authority; the setter exists for
// compositions that build the pieces separately. A nil argument is ignored —
// un-wiring must never silently disable an already-wired channel.
func (s *Store) SetSessionRevoker(fn func(principalUID string)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionRevoke = fn
}

// fireCredentialSessionRevoke runs the wired hook for principalUID AFTER
// the credential change committed and the store lock is released (the
// lock-order note on Store.sessionRevoke). Unwired (nil) is the documented
// posture: Resolve's epoch gate still refuses every pre-change session at
// its next read.
func (s *Store) fireCredentialSessionRevoke(principalUID string) {
	s.mu.RLock()
	fn := s.sessionRevoke
	s.mu.RUnlock()
	if fn != nil {
		fn(principalUID)
	}
}

// sessionRow is one sessions-table row as scanned. The raw token never
// reaches the database — only its SHA-256 hex（旧仓纪律：不存原 token）.
// Timestamps ride the jsonx canonical layout (fixed-width UTC,
// lexicographically ordered).
type sessionRow struct {
	TokenHash         string
	PrincipalUID      string
	CredentialEpoch   int64
	IssuedAt          string
	IdleExpiresAt     string
	AbsoluteExpiresAt string
	State             string
}

// toSession resolves the persisted timestamps. An unparsable value is the
// zero time, which fails every "before now" lifetime check — a corrupted
// timestamp refuses the session instead of extending it.
func (r sessionRow) toSession() Session {
	return Session{
		TokenHash:         r.TokenHash,
		PrincipalUID:      r.PrincipalUID,
		CredentialEpoch:   r.CredentialEpoch,
		IssuedAt:          parseSessionTime(r.IssuedAt),
		IdleExpiresAt:     parseSessionTime(r.IdleExpiresAt),
		AbsoluteExpiresAt: parseSessionTime(r.AbsoluteExpiresAt),
	}
}

// readSessionRow loads one session row by its token-hash primary key on the
// read pool; ok=false 是决定性的「无此行」（对公开答案是同一个 invalid），
// 读失败上抛由 Resolve 折成 typed INTERNAL（fail-closed，不折成没这个人）.
func readSessionRow(ctx context.Context, db *sqlite.DB, tokenHash string) (sessionRow, bool, error) {
	var r sessionRow
	found := false
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		r, found, err = getSessionRow(ctx, opdb.New(sqlite.ReadOnly{Querier: q}), tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("auth: read session row: %w", err)
		}
		return nil
	})
	if err != nil {
		return sessionRow{}, false, err
	}
	return r, found, nil
}

func getSessionRow(ctx context.Context, queries *opdb.Queries, tokenHash string) (sessionRow, bool, error) {
	row, err := queries.AuthGetSession(ctx, tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		return sessionRow{}, false, nil
	}
	if err != nil {
		return sessionRow{}, false, err
	}
	return sessionRow{
		TokenHash: row.TokenHash, PrincipalUID: row.PrincipalUid,
		CredentialEpoch: row.CredentialEpoch, IssuedAt: row.IssuedAt,
		IdleExpiresAt: row.IdleExpiresAt, AbsoluteExpiresAt: row.AbsoluteExpiresAt,
		State: row.State,
	}, true, nil
}

// SessionStore manages the identity domain's sessions: issue (login),
// resolve (per-request authentication), revoke (logout, credential change,
// lifecycle propagation, restore world). Persistence is the control
// database's sessions table — DB 即权威，无内存镜像；一个 Mutate 即提交
// 点，批量吊销天然全有或全无（旧仓"调用方事务内 UPDATE"的 SQL 对应物）。
// The clock is caller-injected (every method takes now) so tests walk expiry
// boundaries without sleeping. revokeMu/revokeCallbacks carry the teardown
// observers (OnRevoke) — a durable revocation notifies them AFTER the commit
// and OUTSIDE every store lock, so an observer may re-enter either store.
type SessionStore struct {
	db        *sqlite.DB
	authority PrincipalAuthority

	revokeMu        sync.RWMutex
	revokeCallbacks []func(principalUID, tokenHash string)
}

// NewSessionStore returns a session store authenticating against authority
// over the control database. sessions.json 不复存在（naslo-avp）：无文件
// 创建、无装载——存量的会话事实已随存储迁移裁决失效，持有者重新登录。
// db 与 authority 缺一拒绝装配（fail-closed）：没有权威的会话店会放行
// 幽灵，没有库的会话店无家可归。When authority is the package's
// control-plane store, the credential-change revocation hook is wired
// automatically (改密吊销旧会话): a credential set/reset/establishment
// immediately revokes that principal's sessions.
func NewSessionStore(authority PrincipalAuthority, db *sqlite.DB) (*SessionStore, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "auth: session store requires the control database")
	}
	if authority == nil {
		return nil, errs.E(errs.CodeInternal, "auth: session store requires a principal authority")
	}
	s := &SessionStore{db: db, authority: authority}
	if st, ok := authority.(*Store); ok {
		ss := s
		st.SetSessionRevoker(func(uid string) {
			// The revocation is the suspenders — Resolve's per-request epoch
			// gate is the belt: a failed session-row update here must not
			// fail the already-committed credential change, but it must not
			// stay silent either (login_limit's snapshot precedent: log and
			// continue). Background ctx：吊销不随触发它的请求半途而废。
			if _, err := ss.RevokePrincipalSessions(context.Background(), uid); err != nil {
				log.Printf("auth: revoke sessions of %s after credential change: %v", uid, err)
			}
		})
	}
	return s, nil
}

// NewSessionToken mints a 32-byte CSPRNG opaque token as 64 lowercase hex
// characters (ids.NewHex — the naslo token shape, cookie-safe). It panics on
// a degraded random source: credential uniqueness is a correctness
// requirement, never best-effort (the ids package discipline).
func NewSessionToken() string {
	return ids.NewHex(SessionTokenLen)
}

// TokenHashHex is the persisted form of a raw session token: SHA-256 hex.
// The raw token is never persisted（"不存原 token"）.
func TokenHashHex(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// sessionInvalid is the single public answer of every session
// authentication refusal — missing row, REVOKED, EXPIRED, principal gone or
// disabled, stale credential epoch. One shape: no lifecycle or account
// enumeration (旧仓 Issue/Resolve: the same public answer as any other
// invalid credential).
func sessionInvalid() error {
	return errs.E(errs.CodeUnauthorized, "auth: invalid session")
}

// Issue creates a new ACTIVE session for principalUID at time now and
// returns the raw token (for the Set-Cookie) plus the stored row.
//
// D-20（旧仓 VM acceptance S4-old-db.log §5；identity-security.md §2 幽灵
// 登录）: the credential authority and the session store are separate
// tables, and a rollback can desync them — a principal whose authority row
// is gone (or outside ACTIVE) must not OBTAIN A SESSION even when a caller
// presents a just-verified credential epoch. Issue — the act that mints
// authority-carrying state — therefore consults the PrincipalAuthority
// FIRST: an unresolved read refuses fail-closed (typed INTERNAL), a verified
// non-usable principal refuses with the public invalid answer, and no row is
// inserted for a refused principal. The credential epoch is the caller's
// just-verified value; a change between verification and issue is caught by
// Resolve's per-request epoch gate (the session simply never resolves).
func (s *SessionStore) Issue(ctx context.Context, principalUID string, credentialEpoch int64, now time.Time) (string, Session, error) {
	if principalUID == "" {
		return "", Session{}, sessionInvalid()
	}
	if _, ok, err := s.authority.UsablePrincipal(ctx, principalUID); err != nil {
		return "", Session{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: read the principal before session issue: %v", err),
			"uid", principalUID)
	} else if !ok {
		return "", Session{}, sessionInvalid()
	}
	raw := NewSessionToken()
	sess := Session{
		TokenHash:         TokenHashHex(raw),
		PrincipalUID:      principalUID,
		CredentialEpoch:   credentialEpoch,
		IssuedAt:          now.UTC(),
		IdleExpiresAt:     now.UTC().Add(SessionIdleTTL),
		AbsoluteExpiresAt: now.UTC().Add(SessionAbsoluteTTL),
	}
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		issuedAt, idleExpiresAt, absoluteExpiresAt := jsonx.FormatTime(sess.IssuedAt),
			jsonx.FormatTime(sess.IdleExpiresAt), jsonx.FormatTime(sess.AbsoluteExpiresAt)
		n, err := queries.AuthCreateSession(ctx, opdb.AuthCreateSessionParams{
			TokenHash: sess.TokenHash, PrincipalUid: sess.PrincipalUID, CredentialEpoch: sess.CredentialEpoch,
			IssuedAt: issuedAt, IdleExpiresAt: idleExpiresAt, AbsoluteExpiresAt: absoluteExpiresAt,
			State: sessionStateActive,
		})
		if err != nil {
			return fmt.Errorf("auth: insert session: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: insert session affected %d rows, want 1", n))
		}
		stored, found, err := getSessionRow(ctx, queries, sess.TokenHash)
		if err != nil {
			return err
		}
		if !found || stored.PrincipalUID != sess.PrincipalUID || stored.CredentialEpoch != sess.CredentialEpoch ||
			stored.IssuedAt != issuedAt || stored.IdleExpiresAt != idleExpiresAt ||
			stored.AbsoluteExpiresAt != absoluteExpiresAt || stored.State != sessionStateActive {
			return errs.E(errs.CodeInternal, "auth: inserted session read-back disagrees with accepted values; refusing",
				"principalUid", sess.PrincipalUID)
		}
		return nil
	})
	if err != nil {
		return "", Session{}, err
	}
	return raw, sess, nil
}

// Resolve loads a session by raw token and enforces the lifetime, state and
// authority rules at time now:
//
//   - row missing, state REVOKED/EXPIRED → typed refusal (invalid session);
//   - now ≥ absolute/idle expiry → lazily marked EXPIRED, refused;
//   - principal gone or outside the usable lifecycle → refused, and the row
//     is lazily marked REVOKED (D-20: the authority is consulted EVERY
//     request — a session never outlives its principal row; the lazy mark is
//     the propagation act the change should have carried, and a re-enabled
//     principal re-logs in — old sessions never resurrect);
//   - the principal's CURRENT credential epoch differs from the recorded
//     one → refused, lazily marked REVOKED (the credential hook should have
//     revoked it; the mark self-heals a lost one);
//   - otherwise the idle window SLIDES: idle_expires_at moves to
//     now+SessionIdleTTL, monotonically — activity never shortens it (the
//     guard lives in the SQL: `AND idle_expires_at < ?`).
//
// An unresolved authority read refuses fail-closed with a typed INTERNAL —
// it floats out as an infrastructure failure instead of folding into the
// invalid-session answer（identity-security.md §6 NX-0505④：仅已验证的缺失
// 是 deny，其余读取错误浮出；会话行读失败同款）. A failure to persist the
// terminal marking or the slide still refuses/authenticates on the read
// truth — the marking/slide is retried on the next read（尽力语义，请求
// 结果不受影响）.
func (s *SessionStore) Resolve(ctx context.Context, rawToken string, now time.Time) (Session, error) {
	if rawToken == "" {
		return Session{}, sessionInvalid()
	}
	hash := TokenHashHex(rawToken)
	rec, ok, err := readSessionRow(ctx, s.db, hash)
	if err != nil {
		return Session{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: resolve session: session row read failed: %v", err))
	}
	if !ok || rec.State != sessionStateActive {
		return Session{}, sessionInvalid()
	}
	sess := rec.toSession()
	nowUTC := now.UTC()
	if !nowUTC.Before(sess.AbsoluteExpiresAt) || !nowUTC.Before(sess.IdleExpiresAt) {
		s.markTerminal(ctx, hash, sessionStateExpired)
		return Session{}, sessionInvalid()
	}
	// Per-request authority check (D-20): the principal must still exist,
	// still be usable, and still carry the exact credential epoch.
	if _, ok, err := s.authority.UsablePrincipal(ctx, sess.PrincipalUID); err != nil {
		return Session{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: resolve session: principal authority read failed: %v", err),
			"uid", sess.PrincipalUID)
	} else if !ok {
		// Verified deny — this row can never authenticate again.
		s.markTerminal(ctx, hash, sessionStateRevoked)
		return Session{}, sessionInvalid()
	}
	epoch, err := s.authority.SessionCredentialEpoch(ctx, sess.PrincipalUID)
	if err != nil {
		return Session{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: resolve session: credential epoch read failed: %v", err),
			"uid", sess.PrincipalUID)
	}
	if epoch != sess.CredentialEpoch {
		// Verified stale credential — self-heal the revocation the credential
		// change should have carried.
		s.markTerminal(ctx, hash, sessionStateRevoked)
		return Session{}, sessionInvalid()
	}
	// Slide the idle window — monotonic: only a LATER deadline is written
	// (the guard is in the SQL). 尽力语义：写失败时窗口未推进，下次读重试；
	// 失败只能缩短一个未来的窗，绝不伪造成功。
	if next := nowUTC.Add(SessionIdleTTL); next.After(sess.IdleExpiresAt) {
		slid := false
		err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
			queries := opdb.New(tx)
			nextText := jsonx.FormatTime(next)
			n, err := queries.AuthSlideSessionIdle(ctx, opdb.AuthSlideSessionIdleParams{
				Deadline: nextText, TokenHash: hash, DeadlineAgain: nextText,
			})
			if err != nil {
				return fmt.Errorf("auth: slide session idle window: %w", err)
			}
			if n > 1 {
				return errs.E(errs.CodeInternal, "auth: slide session idle window affected more than one row; refusing",
					"tokenHash", hash)
			}
			slid = n == 1
			if slid {
				stored, found, err := getSessionRow(ctx, queries, hash)
				if err != nil {
					return err
				}
				if !found || stored.State != sessionStateActive || stored.IdleExpiresAt != nextText {
					return errs.E(errs.CodeInternal, "auth: slid session read-back disagrees with accepted deadline; refusing",
						"tokenHash", hash)
				}
			}
			return nil
		})
		if err == nil && slid {
			sess.IdleExpiresAt = next
		}
	}
	return sess, nil
}

// markTerminal lazily persists a terminal state (EXPIRED after a failed
// lifetime check, REVOKED after a verified authority/epoch deny) for an
// ACTIVE row, with the dead-row prune in the SAME write transaction（死行
// 修剪在终态标记同一 Mutate 内——终态是死行唯一产生方式）. Best-effort
// exactly like the old Mutate-and-ignore: a failed write leaves the row
// ACTIVE and the next resolution re-attempts; the request is refused either
// way.
func (s *SessionStore) markTerminal(ctx context.Context, hash, state string) {
	_ = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		n, err := queries.AuthMarkSessionTerminal(ctx, opdb.AuthMarkSessionTerminalParams{State: state, TokenHash: hash})
		if err != nil {
			return fmt.Errorf("auth: mark session %s: %w", state, err)
		}
		if n > 1 {
			return errs.E(errs.CodeInternal, "auth: terminal session update affected more than one row; refusing", "tokenHash", hash)
		}
		if n == 1 {
			stored, found, err := getSessionRow(ctx, queries, hash)
			if err != nil {
				return err
			}
			if !found || stored.State != state {
				return errs.E(errs.CodeInternal, "auth: terminal session read-back disagrees with accepted state; refusing", "tokenHash", hash)
			}
		}
		return pruneDeadRows(ctx, tx)
	})
}

// ExpiredSessionHashes returns the token hashes of ACTIVE sessions whose
// idle or absolute lifetime has ended at now — the durable facts an
// assembly-side sweeper needs to tear down in-flight application streams
// (naslo-hy2a;architecture.md §7「会话失效……关闭对应活动流」的到期半边).
//
// 到期判定在域内是纯惰性(Resolve 拒绝时才标 EXPIRED),在途流不再发请求
// 永远等不来那次惰性判定;本方法把「域事实上已过期」的行交给装配侧清扫,
// 判定边界与 Resolve 同式(now ≥ 截止即过期;时间列是 jsonx 定宽词,字典
// 序即时序)。READ-ONLY:EXPIRED 状态的持久化仍归 Resolve 的惰性路径,
// 本方法不改任何行——清扫只取消在途流,不发明第二条例行写。行是唯一
// 权威(无内存镜像):他处活动把滑窗推进(idle_expires_at 更新)后,同会话
// 自然落出本查询,清扫不误伤在别处续期的流。
func (s *SessionStore) ExpiredSessionHashes(ctx context.Context, now time.Time) ([]string, error) {
	var hashes []string
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).AuthListExpiredSessionHashes(ctx,
			opdb.AuthListExpiredSessionHashesParams{
				IdleCutoff: jsonx.FormatTime(now.UTC()), AbsoluteCutoff: jsonx.FormatTime(now.UTC()),
			})
		if err != nil {
			return fmt.Errorf("auth: list expired sessions: %w", err)
		}
		hashes = rows
		return nil
	})
	if err != nil {
		return nil, err
	}
	return hashes, nil
}

// SessionAlive reports whether the session row with this persisted token
// hash is ACTIVE and inside both lifetime windows at now — a read-only
// liveness verdict for in-flight stream probes (naslo-g9yb;SSE 流的会话
// 存续复验). 与 Resolve 的分工:Resolve 是请求路径的鉴权解析(成功会
// 推进滑动 idle 窗、失败会惰性标终态),本方法只观察——复验不得推进会
// 话的 idle 窗(否则静默长流自身成为续命源,到期拆除永不生效),终态
// 持久化仍归 Resolve 的惰性路径(ExpiredSessionHashes 同款只读纪律)。
// false 覆盖一切决定性死亡形:行缺失、REVOKED、EXPIRED、或已过任一截
// 止(判定边界与 Resolve 同式:now ≥ 截止即不再存活);err 非 nil 是
// 基础设施读失败,已验证与否未知,由调用方裁决(绝不折成 false)。
func (s *SessionStore) SessionAlive(ctx context.Context, tokenHash string, now time.Time) (bool, error) {
	if tokenHash == "" {
		return false, nil
	}
	rec, ok, err := readSessionRow(ctx, s.db, tokenHash)
	if err != nil {
		return false, err
	}
	if !ok || rec.State != sessionStateActive {
		return false, nil
	}
	sess := rec.toSession()
	nowUTC := now.UTC()
	return nowUTC.Before(sess.AbsoluteExpiresAt) && nowUTC.Before(sess.IdleExpiresAt), nil
}

// SessionAliveForPrincipal 是 SessionAlive 的属主绑定读(naslo-xhaq):行
// 存在、ACTIVE、在双生命周期窗内、且属主是 principalUID 四者同时成立才答
// true——协调验票面的「票绑 actor 的活会话」腿(reauth 票经通道回 Core
// 验时,呈现方是服务令牌对端进程,会话只能按台账行的持久哈希对账,不能
// 像 nasd 面那样逐请求解析呈现 cookie)。判定边界与只读纪律跟 SessionAlive
// 同式:now ≥ 截止即不再存活;不推进 idle 窗(复验不得成为续命源);
// err 是基础设施读失败,由调用方裁决,绝不折成 false。
func (s *SessionStore) SessionAliveForPrincipal(ctx context.Context, tokenHash, principalUID string, now time.Time) (bool, error) {
	if tokenHash == "" || principalUID == "" {
		return false, nil
	}
	rec, ok, err := readSessionRow(ctx, s.db, tokenHash)
	if err != nil {
		return false, err
	}
	if !ok || rec.State != sessionStateActive || rec.PrincipalUID != principalUID {
		return false, nil
	}
	sess := rec.toSession()
	nowUTC := now.UTC()
	return nowUTC.Before(sess.AbsoluteExpiresAt) && nowUTC.Before(sess.IdleExpiresAt), nil
}

// Revoke persists the REVOKED state for the session presented by raw token
// (logout). It reports whether an ACTIVE session was found; revoking an
// already-dead or unknown session is not an error and notifies nobody. The
// teardown observers run AFTER the durable commit and outside every store
// lock.
func (s *SessionStore) Revoke(ctx context.Context, rawToken string) (bool, error) {
	if rawToken == "" {
		return false, nil
	}
	return s.revokeHash(ctx, TokenHashHex(rawToken))
}

// revokeHash persists the REVOKED state for one hash and notifies the
// teardown observers after the durable commit, outside every store lock
// (Revoke/RevokeByHashPrefix 共用核心)。状态翻转与死行修剪在同一事务。
func (s *SessionStore) revokeHash(ctx context.Context, hash string) (bool, error) {
	var principalUID string
	revoked := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		row, err := queries.AuthGetSessionPrincipalState(ctx, hash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // 未知行：非错误，不通知
		}
		if err != nil {
			return fmt.Errorf("auth: revoke session: %w", err)
		}
		principalUID = row.PrincipalUid
		state := row.State
		if state != sessionStateActive {
			return nil // 已死行：幂等 false
		}
		n, err := queries.AuthRevokeSession(ctx, opdb.AuthRevokeSessionParams{State: sessionStateRevoked, TokenHash: hash})
		if err != nil {
			return fmt.Errorf("auth: revoke session: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: revoke session affected %d rows, want 1", n))
		}
		stored, found, err := getSessionRow(ctx, queries, hash)
		if err != nil {
			return err
		}
		if !found || stored.State != sessionStateRevoked {
			return errs.E(errs.CodeInternal, "auth: revoked session read-back disagrees with accepted state; refusing", "tokenHash", hash)
		}
		revoked = true
		return pruneDeadRows(ctx, tx)
	})
	if err != nil {
		return false, err
	}
	if revoked {
		s.notifyRevoke(principalUID, hash)
	}
	return revoked, nil
}

// SessionIDPrefixLen is the display/selection id length (hex chars of the
// token hash) the product face exposes: enough bits (48) that prefix
// collisions within one principal's live sessions are not a practical
// event, and never enough to matter off-box (完整哈希是持久化形态,不
// 出面;前缀只是选择器)。
const SessionIDPrefixLen = 12

// ListSessions returns the principal's ACTIVE sessions oldest-first
// (naslo-0t4.5.5 自助查看面). Token hashes never leave the store: the
// caller gets Session values whose TokenHash IS the persisted hash — the
// api layer truncates to the selection prefix before anything crosses the
// wire. Read 池查询，ORDER BY issued_at（token_hash 定序同刻并列）.
func (s *SessionStore) ListSessions(ctx context.Context, principalUID string) ([]Session, error) {
	if principalUID == "" {
		return nil, nil
	}
	var out []Session
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).AuthListActiveSessionsByPrincipal(ctx, principalUID)
		if err != nil {
			return fmt.Errorf("auth: list sessions: %w", err)
		}
		for _, row := range rows {
			out = append(out, sessionRow{
				TokenHash: row.TokenHash, PrincipalUID: row.PrincipalUid, CredentialEpoch: row.CredentialEpoch,
				IssuedAt: row.IssuedAt, IdleExpiresAt: row.IdleExpiresAt,
				AbsoluteExpiresAt: row.AbsoluteExpiresAt, State: row.State,
			}.toSession())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeByHashPrefix revokes the principal's ACTIVE session whose token
// hash carries the given hex prefix (naslo-0t4.5.5 自助单撤:选择器是
// 持久化哈希的前缀,主体范围由 principalUID 钉死——够不到别人的会话)。
// Reports whether an ACTIVE session was revoked; no match is not an error.
// Multiple matches (practically impossible at 48 bits) are a typed refusal:
// never revoke a guess.
func (s *SessionStore) RevokeByHashPrefix(ctx context.Context, principalUID, prefix string) (bool, error) {
	if principalUID == "" || prefix == "" {
		return false, nil
	}
	if _, err := hex.DecodeString(prefix); err != nil || len(prefix) < SessionIDPrefixLen {
		return false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: session id prefix must be at least %d hex chars", SessionIDPrefixLen))
	}
	var matches []string
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).AuthFindSessionHashesByPrefix(ctx,
			opdb.AuthFindSessionHashesByPrefixParams{
				PrincipalUid: principalUID, PrefixLength: int64(len(prefix)), Prefix: prefix,
			})
		if err != nil {
			return fmt.Errorf("auth: match session by id prefix: %w", err)
		}
		matches = rows
		return nil
	})
	if err != nil {
		return false, err
	}
	switch len(matches) {
	case 0:
		return false, nil
	case 1:
		revoked, err := s.revokeHash(ctx, matches[0])
		if err != nil {
			return false, fmt.Errorf("auth: revoke session by id: %w", err)
		}
		return revoked, nil
	default:
		return false, errs.E(errs.CodeSchemaInvalid,
			"auth: session id prefix matches multiple sessions; refuse to guess")
	}
}

// RevokePrincipalSessions revokes EVERY ACTIVE session of principalUID in
// one atomic transaction and returns how many were revoked. This is the
// credential-change and lifecycle-propagation seam（改密吊销旧会话；禁用/
// 删除传播的会话半边）: the 12h absolute lifetime must not outlive the
// credential or the principal's usable state. 状态翻转与死行修剪同事务，
// 全有或全无。Observers are notified after the commit with an empty token
// hash (all sessions of the principal).
func (s *SessionStore) RevokePrincipalSessions(ctx context.Context, principalUID string) (int64, error) {
	if principalUID == "" {
		return 0, nil
	}
	n, err := s.revokeAll(ctx, principalUID)
	if err != nil {
		return 0, fmt.Errorf("auth: revoke sessions of principal: %w", err)
	}
	if n > 0 {
		s.notifyRevoke(principalUID, "")
	}
	return n, nil
}

// AllRevoke revokes EVERY ACTIVE session in the store — the restored-world
// entry point（identity-security.md §2：恢复的 DB 配旧会话，恢复流程同事务
// REVOKE 全部 ACTIVE session；architecture.md §6.1/§13：凭据恢复后撤销旧
// 会话，不能复活旧登录）. One atomic transaction commits the whole kill; a
// failed write leaves every row untouched. Observers are notified per
// affected principal with an empty token hash, after the commit (排序通知,
// 与旧实现同款确定性).
func (s *SessionStore) AllRevoke(ctx context.Context) (int64, error) {
	var uids []string
	n, err := func() (int64, error) {
		var count int64
		err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
			queries := opdb.New(tx)
			rows, err := queries.AuthListActiveSessionPrincipals(ctx)
			if err != nil {
				return fmt.Errorf("auth: revoke all sessions: %w", err)
			}
			uids = append(uids[:0], rows...)
			count, err = queries.AuthRevokeAllActiveSessions(ctx, sessionStateRevoked)
			if err != nil {
				return fmt.Errorf("auth: revoke all sessions: %w", err)
			}
			if count < 0 {
				return errs.E(errs.CodeInternal, "auth: revoke all sessions returned a negative affected-row count; refusing")
			}
			remaining, err := queries.AuthCountActiveSessions(ctx)
			if err != nil {
				return err
			}
			if remaining != 0 {
				return errs.E(errs.CodeInternal, "auth: revoke all session read-back found active rows; refusing",
					"remaining", fmt.Sprint(remaining))
			}
			return pruneDeadRows(ctx, tx)
		})
		return count, err
	}()
	if err != nil {
		return 0, fmt.Errorf("auth: revoke all sessions: %w", err)
	}
	sort.Strings(uids)
	for _, uid := range uids {
		s.notifyRevoke(uid, "")
	}
	return n, nil
}

// revokeAll flips one principal's ACTIVE rows to REVOKED and prunes dead rows
// in the SAME transaction (one commit = all rows die together or none).
// It returns the number of revoked sessions.
func (s *SessionStore) revokeAll(ctx context.Context, principalUID string) (int64, error) {
	var n int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		var err error
		n, err = queries.AuthRevokePrincipalActiveSessions(ctx, opdb.AuthRevokePrincipalActiveSessionsParams{
			State: sessionStateRevoked, PrincipalUid: principalUID,
		})
		if err != nil {
			return err
		}
		if n < 0 {
			return errs.E(errs.CodeInternal, "auth: revoke sessions returned a negative affected-row count; refusing",
				"principalUid", principalUID)
		}
		remaining, err := queries.AuthCountActiveSessionsByPrincipal(ctx, principalUID)
		if err != nil {
			return err
		}
		if remaining != 0 {
			return errs.E(errs.CodeInternal, "auth: principal session revoke read-back found active rows; refusing",
				"principalUid", principalUID, "remaining", fmt.Sprint(remaining))
		}
		return pruneDeadRows(ctx, tx)
	})
	return n, err
}

// OnRevoke registers a revocation observer for teardown（旧仓 identity.md §1
// logout: "持久 revoke session，关闭对应流"）: the subscriber runs AFTER a
// durable revocation with the principal uid and the revoked token hash — or
// an empty hash when ALL of a principal's sessions died (propagation,
// restore world). naslo has no SSE/watch layer yet; the seam is carried so
// the future stream owner subscribes without touching this logic. A nil
// callback is ignored; registering never blocks revocation.
func (s *SessionStore) OnRevoke(cb func(principalUID, tokenHash string)) {
	if cb == nil {
		return
	}
	s.revokeMu.Lock()
	defer s.revokeMu.Unlock()
	s.revokeCallbacks = append(s.revokeCallbacks, cb)
}

// notifyRevoke runs the observers; it must be called without holding any
// store lock the callbacks could re-enter (either store's).
func (s *SessionStore) notifyRevoke(principalUID, tokenHash string) {
	s.revokeMu.RLock()
	cbs := append([]func(string, string){}, s.revokeCallbacks...)
	s.revokeMu.RUnlock()
	for _, cb := range cbs {
		cb(principalUID, tokenHash)
	}
}

// pruneDeadRows drops the oldest dead (REVOKED/EXPIRED) rows past the
// retention cap, INSIDE the caller's transaction; ACTIVE rows are never
// touched. The fixed-width jsonx timestamps make the lexicographic string
// order the chronological one（最老 absolute_expires_at 先删；token_hash
// 定序同刻并列）.
func pruneDeadRows(ctx context.Context, tx *sql.Tx) error {
	queries := opdb.New(tx)
	deadBefore, err := queries.AuthCountDeadSessions(ctx)
	if err != nil {
		return fmt.Errorf("auth: count dead sessions before prune: %w", err)
	}
	removed, err := queries.AuthPruneDeadSessions(ctx, int64(maxDeadSessions))
	if err != nil {
		return fmt.Errorf("auth: prune dead sessions: %w", err)
	}
	count, err := queries.AuthCountDeadSessions(ctx)
	if err != nil {
		return fmt.Errorf("auth: verify dead session prune: %w", err)
	}
	if removed != deadBefore-count || count > int64(maxDeadSessions) {
		return errs.E(errs.CodeInternal, "auth: dead-session prune read-back disagrees with removed row count; refusing",
			"before", fmt.Sprint(deadBefore), "removed", fmt.Sprint(removed),
			"remaining", fmt.Sprint(count), "limit", fmt.Sprint(maxDeadSessions))
	}
	return nil
}

// parseSessionTime reads a persisted session timestamp: the canonical jsonx
// layout this binary writes first, then plain RFC3339(Nano) for values
// written by other tooling — the same acceptance the principal store's mint
// stamps get. An unparseable value reports zero, which fails every
// "before now" lifetime check — a corrupted timestamp refuses the session
// instead of extending it.
func parseSessionTime(v string) time.Time {
	if t, err := jsonx.ParseTime(v); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t
	}
	return time.Time{}
}
