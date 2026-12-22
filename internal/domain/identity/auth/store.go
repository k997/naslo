package auth

// principals.json 存储脚手架（自旧仓 Nexora auth.go 裁出的最小子集）。
// naslo-avp 起文件收缩为纯 bootstrap 窗口：记录只含 uid/name/loginName/
// token/numericId/tokenIssuedAt/bootstrapClaimed——凭据材料与会话的事实
// 权威是控制库（architecture.md §9），state/rights/credential/totp 字段
// 从文件记录死亡（装载旧文件时容忍：解析后丢弃，绝不使用、绝不再写回；
// DisallowUnknownFields 对本二进制新写形状继续成立，遗留字段保留 json
// 标签只为旧文件能通过装载）。裁剪点（相对旧仓 auth.go）：
//   - 去掉 kernel resource 词汇表耦合：rights 是不透明字符串，且只在
//     文件窗 bearer 路径残留形状（生产消费者为零，授权=DB principal_roles）；
//   - UID/token 铸造改用 naslo/internal/ids，时间戳落盘改用
//     naslo/internal/jsonx.FormatTime。

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// syncDir fsyncs the directory that contains path, making the directory
// ENTRY durable: without it, an fsynced file whose name was just created or
// renamed into the directory can still vanish on power loss (the rename is
// committed by the dir entry, not the file data). The remaining durable
// write paths in this package after naslo-avp — persistLocked（bootstrap
// 认领/回滚与 mint-stamp 迁移）and Bootstrap's O_EXCL create — fsync file
// contents and must fsync the directory for the write to be durable end to
// end. DB 路径的持久性归 sqlite（WAL+FULL），不经此缝。
// Package-level var is the durability seam (naslo-d1a #1): tests observe
// that every durable write path fsyncs the containing directory, not just
// the file.
var syncDir = func(path string) error {
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

// Principal is the authenticated actor of a request. UID is "usr-..." for
// human principals and "sys-..." for system actors; the prefix is part of
// the audit identity.
type Principal struct {
	// UID is the stable principal identifier; never reused for humans.
	UID string
	// Name is a display name ("admin", or the service name for system
	// principals).
	Name string
	// Rights are the exact right strings the principal holds. Opaque to this
	// package: the store round-trips them verbatim, validates nothing and
	// widens nothing. 遗留字段：仅文件窗 bearer 路径对存量文件残留携带
	// （装载即丢弃，本二进制新写形状不再含 rights）；授权事实是控制库的
	// principal_roles，生产消费者为零。
	Rights []string
}

// PrincipalsFileName is the token store file created inside the bootstrap
// directory.
const PrincipalsFileName = "principals.json"

// credentialRecord 是遗留文件的凭据字段形状：仅为旧文件能通过
// DisallowUnknownFields 装载而保留 json 标签（naslo-avp 装载容忍），解析
// 后立即丢弃——凭据事实在 identity_credentials 行 + secret_blobs，文件值
// 绝不使用、绝不再写回。
type credentialRecord struct {
	Algorithm string `json:"algorithm"`
	Hash      string `json:"hash"`
	Epoch     int64  `json:"epoch"`
	UpdatedAt string `json:"updatedAt"`
}

// principalRecord is one entry of the bootstrap window file. The token is
// the bearer credential: 64 hex characters from 32 crypto-random bytes.
// LoginName is the local login identifier (principals.name 对 LOCAL 即登录
// 名；文件值只服务文件窗自己的展示/配对语义，登录匹配走控制库)。
type principalRecord struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	LoginName string `json:"loginName,omitempty"`
	Token     string `json:"token"`
	// NumericID is the principal's control-plane numeric id, mirrored at the
	// adoption claim (D-21, lessons/identity-security.md §1): the window file
	// survives a control-plane DB file rollback, so this mirror is the
	// surviving floor a numeric-id allocator reconciles its high-water
	// against. It is an identity FACT mirrored for reconciliation, never an
	// authority.
	NumericID int `json:"numericId,omitempty"`
	// TokenIssuedAt stamps when the bootstrap bearer token was minted
	// (identity-security.md §2 首装 bootstrap: 15 分钟一次性凭据). Freshness
	// is enforced at parse/authenticate/claim time; a record without the
	// stamp (pre-declaration file) is NOT provably fresh and its bearer
	// token is refused.
	TokenIssuedAt string `json:"tokenIssuedAt,omitempty"`
	// BootstrapClaimed marks the bootstrap token as CONSUMED (atomic claim).
	// The consumed flag — not merely an emptied token — is what persists, so
	// a restart can never revive the claimed token as a valid credential.
	BootstrapClaimed bool `json:"bootstrapClaimed,omitempty"`
	// ——以下为遗留字段（naslo-avp 材料死亡）：装载容忍（解析后立即丢
	// 弃，绝不使用、绝不再写回），json 标签仅为旧文件通过
	// DisallowUnknownFields 装载而保留。
	State       string            `json:"state,omitempty"`
	Rights      []string          `json:"rights,omitempty"`
	Credential  *credentialRecord `json:"credential,omitempty"`
	TOTP        *totpRecord       `json:"totp,omitempty"`
	TOTPPending *totpRecord       `json:"totpPending,omitempty"`
}

// dropLegacyFields 把装载进来的遗留身份/材料事实清零（解析后丢弃的落地
// 点）：文件不再是这些字段的权威，内存也不再持有——「绝不使用」由构造
// 保证而不是靠约定。
func (r *principalRecord) dropLegacyFields() {
	r.State = ""
	r.Rights = nil
	r.Credential = nil
	r.TOTP = nil
	r.TOTPPending = nil
}

// bootstrapWindowRecord 是本二进制写盘的唯一形状（persist 序列化只含新
// 字段集）：纯 bootstrap 窗口。遗留字段在这里没有成员——「绝不再写回」
// 由类型保证。
type bootstrapWindowRecord struct {
	UID              string `json:"uid"`
	Name             string `json:"name"`
	LoginName        string `json:"loginName,omitempty"`
	Token            string `json:"token"`
	NumericID        int    `json:"numericId,omitempty"`
	TokenIssuedAt    string `json:"tokenIssuedAt,omitempty"`
	BootstrapClaimed bool   `json:"bootstrapClaimed,omitempty"`
}

// principalsFile is the on-disk document format of principals.json.
type principalsFile struct {
	Principals []principalRecord `json:"principals"`
}

// Store is the loaded bootstrap window. The mutex guards the file-window
// fields (token claim/rollback, mint-stamp migration); the principal set
// itself only grows by claims, never by request traffic. db+mk 背书 DB 面
// （凭据/会话/TOTP/身份查询）；两者缺一 Bootstrap 拒绝装配——密封面无法
// 上线时静默降级正是 fail-open。
// now is the injectable clock the bootstrap-token freshness checks run on;
// bootstrapIssuedAt is the mint time of the live bootstrap token (zero when
// the token predates the stamp or is absent), and bootstrapClaimed records
// that the bootstrap token was consumed, so a reload can keep it dead
// instead of demanding a token that no longer exists.
type Store struct {
	mu         sync.RWMutex
	adminToken string
	entries    []principalRecord
	path       string

	db *sqlite.DB
	mk *identity.MasterKey

	now               func() time.Time
	bootstrapIssuedAt time.Time
	bootstrapClaimed  bool
	// claimRollback remembers the pre-claim image of the most recent
	// successful bootstrap claim IN THIS PROCESS (credential.go, D-24a) so
	// a failed establishment half can compensate instead of burning the
	// one-time token. Never persisted — a restart cannot revive a claimed
	// token, and nil disables the compensation.
	claimRollback *bootstrapClaimRollback
	// sessionRevoke is the credential-change session revocation hook
	// (改密吊销旧会话, sessions.go): set by NewSessionStore when the session
	// store is built over this store as its identity authority, fired AFTER
	// a credential change is durably committed AND outside the store lock —
	// the hook re-enters session storage (its Resolve consults this store's
	// authority methods), so firing under the lock would invert the
	// Store→DB lock order. Nil (unwired) skips the revocation: correctness
	// never depends on it, because Resolve's per-request epoch gate refuses
	// every pre-change session at its next read anyway.
	sessionRevoke func(principalUID string)
	// loginFailureAudit is the login-failure audit seam (登录失败审计缝,
	// login_audit.go): set by the composition root, invoked on every password
	// login failure branch outside the store lock. Nil (unwired) skips the
	// audit row — the refusal itself never depends on it; production wiring
	// installs it and the assembly test pins the row.
	loginFailureAudit LoginFailureAudit
}

// Bootstrap loads <dir>/principals.json, creating it (mode 0600) with a
// single admin principal — name "admin", a "usr-" UID (naslo/internal/ids)
// and a random 64-hex token — when it does not exist. The directory is
// created (mode 0700) if missing. An existing store is loaded as-is (the
// bootstrap window fields; legacy state/rights/credential/totp fields of an
// old file are tolerated and dropped); the admin token is therefore stable
// across restarts. The admin token must be delivered to the operator out of
// band exactly once; the file is never world-readable. There is no default
// password (identity-security.md §2 不存在网络默认管理员): the credential
// stays absent until the operator sets one.
//
// db 与 mk 缺一拒绝装配（fail-closed）：凭据/会话/TOTP 的事实权威是控制
// 库，密封面（MasterKey）不能上线时继续以文件窗冒充权威正是双事实源的
// 复活路径。
func Bootstrap(dir string, db *sqlite.DB, mk *identity.MasterKey) (*Store, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "auth: bootstrap requires the control database")
	}
	if mk == nil {
		return nil, errs.E(errs.CodeInternal, "auth: bootstrap requires the secret master key")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("auth: create principals directory: %w", err)
	}
	path := filepath.Join(dir, PrincipalsFileName)
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		s, err := parseStore(path, data)
		if err != nil {
			return nil, err
		}
		s.db, s.mk = db, mk
		return s, nil
	case errors.Is(err, fs.ErrNotExist):
		rec, err := newAdminRecord()
		if err != nil {
			return nil, err
		}
		// The 15-minute bootstrap window starts at mint time; the stamp
		// persists with the token so a later boot inherits the SAME window
		// instead of silently re-arming the credential.
		issued := time.Now().UTC()
		rec.TokenIssuedAt = jsonx.FormatTime(issued)
		pf := principalsFile{Principals: []principalRecord{rec}}
		buf := &bytes.Buffer{}
		enc := json.NewEncoder(buf)
		enc.SetIndent("", "  ")
		if err := enc.Encode(pf); err != nil {
			return nil, fmt.Errorf("auth: encode %s: %w", path, err)
		}
		// O_EXCL: a concurrently created store must not be clobbered — the
		// file holds the only copy of the admin credential.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, fmt.Errorf("auth: create %s: %w", path, err)
		}
		if _, err := f.Write(buf.Bytes()); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("auth: write %s: %w", path, err)
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("auth: sync %s: %w", path, err)
		}
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("auth: close %s: %w", path, err)
		}
		// The file is durable only once its DIRECTORY ENTRY is: on a fresh
		// install the store file (the only copy of the admin credential)
		// can vanish on power loss without this fsync.
		if err := syncDir(path); err != nil {
			return nil, fmt.Errorf("auth: sync dir %s: %w", dir, err)
		}
		return &Store{
			adminToken: rec.Token, entries: pf.Principals, path: path,
			db: db, mk: mk,
			now: time.Now, bootstrapIssuedAt: issued,
		}, nil
	default:
		return nil, fmt.Errorf("auth: read %s: %w", path, err)
	}
}

// parseStore loads an existing bootstrap window file. Unknown fields are
// refused (SCHEMA_INVALID): a principals file the binary does not fully
// understand must not boot — 本二进制新写形状继续受同一纪律约束，遗留字段
// 以保留的 json 标签被容忍（解析后立即丢弃）。The bootstrap token is
// expected in exactly one of two shapes: present (adminToken with its mint
// stamp) or consumed (BootstrapClaimed with an emptied token — the claim is
// durable, a restart cannot revive it). A present token WITHOUT a mint
// stamp (pre-declaration file) is stamped at its first load by this binary
// and the stamp persisted — the one migration that starts its only
// 15-minute window; no later boot re-arms it.
func parseStore(path string, data []byte) (*Store, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var pf principalsFile
	if err := dec.Decode(&pf); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: parse %s: %v", path, err))
	}
	if len(pf.Principals) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: %s contains no principals", path))
	}
	for i := range pf.Principals {
		// 遗留字段容忍的落点：解析成功即丢弃（naslo-avp 材料死亡裁决）。
		pf.Principals[i].dropLegacyFields()
	}
	s := &Store{entries: pf.Principals, path: path, now: time.Now}
	migratedStamp := false
	for i := range pf.Principals {
		e := pf.Principals[i]
		if e.Name != "admin" {
			continue
		}
		switch {
		case e.BootstrapClaimed:
			// Consumed stays consumed: the marker (not just the emptied
			// token) is durable, so no restart path re-arms the credential.
			s.bootstrapClaimed = true
		case e.Token != "" && s.adminToken == "":
			s.adminToken = e.Token
			s.bootstrapIssuedAt, _ = parseStoreTime(e.TokenIssuedAt)
			if s.bootstrapIssuedAt.IsZero() {
				// Migration: a token without a mint stamp (a
				// pre-declaration file) gets its one and only 15-minute
				// window at the first load by this binary. The stamp is
				// persisted so NO later boot re-arms the credential; the
				// window is bounded either way (the in-memory stamp dies
				// with the boot even if the persist fails — the boot then
				// refuses rather than run an unstamped store).
				s.bootstrapIssuedAt = s.now().UTC()
				pf.Principals[i].TokenIssuedAt = jsonx.FormatTime(s.bootstrapIssuedAt)
				s.entries[i].TokenIssuedAt = pf.Principals[i].TokenIssuedAt
				migratedStamp = true
			}
		}
	}
	if s.adminToken == "" && !s.bootstrapClaimed {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: %s has no admin principal", path))
	}
	if migratedStamp {
		// The migrated mint stamp must be durable, or the next boot would
		// quietly start a NEW 15-minute window for the same token — an
		// unstamped store must not keep booting (same rule as unknown
		// fields).
		if err := s.persistLocked(); err != nil {
			return nil, fmt.Errorf("auth: %s persist bootstrap mint stamp: %w", path, err)
		}
	}
	return s, nil
}

// parseStoreTime reads a token mint stamp: the canonical jsonx layout this
// binary writes first, then plain RFC3339(Nano) for stamps written by other
// tooling — the same acceptance the old store loader had. An unparseable
// stamp reports zero (not provably fresh → the migration path re-stamps it
// exactly once).
func parseStoreTime(s string) (time.Time, bool) {
	if t, err := jsonx.ParseTime(s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// newAdminRecord mints the bootstrap admin principal: a "usr-" UID from
// naslo/internal/ids and a 64-hex token. The record carries NO rights, NO
// state and NO credential — 授权事实是控制库的 principal_roles，材料事实
// 是 identity_credentials（naslo-avp 后文件只做 bootstrap 窗口）。
func newAdminRecord() (principalRecord, error) {
	return principalRecord{
		UID:       ids.NewUID("usr-"),
		Name:      "admin",
		LoginName: "admin",
		Token:     ids.NewHex(32),
	}, nil
}

// Authenticate resolves a bearer token to its principal. Each comparison is
// constant-time (crypto/subtle); the window file is tiny, so which entry
// matched is not treated as secret.
//
// The bearer surface is the bootstrap window only: a consumed bootstrap
// token never authenticates again, and the live bootstrap token
// authenticates only inside its 15-minute window from mint time — after
// that it is dead even though the operator may still hold a copy of the
// string. 生命周期不再由文件裁决（state 字段死亡）：DB principals 行是
// state 权威，会话链的每请求权威查询在 SessionStore 一侧。
func (s *Store) Authenticate(token string) (Principal, bool) {
	if token == "" {
		return Principal{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.entries {
		if e.BootstrapClaimed ||
			subtle.ConstantTimeCompare([]byte(token), []byte(e.Token)) != 1 {
			continue
		}
		// 新鲜度门对每个未认领条目生效(naslo-ftucw):此前只判
		// adminToken——遗留多条目文件中非 admin 条目的 token 永不过期,
		// 是与 admin 条目同一攻击面的潜伏缺口(本方法当前零生产调用方,
		// 修正潜伏面优于留着洞等接线)。
		if !s.bootstrapFreshLocked() {
			return Principal{}, false
		}
		return Principal{
			UID:    e.UID,
			Name:   e.Name,
			Rights: append([]string(nil), e.Rights...),
		}, true
	}
	return Principal{}, false
}

// bootstrapFreshLocked reports whether the live bootstrap token is inside
// its 15-minute window. The mutex must be held (reads only, but callers
// hold it anyway).
func (s *Store) bootstrapFreshLocked() bool {
	if s.adminToken == "" || s.bootstrapIssuedAt.IsZero() {
		return false
	}
	return s.now().UTC().Before(s.bootstrapIssuedAt.Add(BootstrapTTL))
}

// AdminToken returns the bootstrap admin bearer token. Tests and the boot
// output path consume it; it must never be logged or included in API
// responses.
func (s *Store) AdminToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.adminToken
}
