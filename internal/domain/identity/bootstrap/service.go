package bootstrap

// First-install bootstrap service (naslo-2j9). This package composes the
// auth package primitives into the wizard's single authorization act:
// present the one-time token → classify → claim/adopt → issue a session.
// It owns no storage format and no credential math — every durable fact
// (the 0600 principals.json bootstrap window, the sealed Argon2id
// credential in the control DB, the session row) belongs to
// internal/domain/identity/auth, whose
// ClaimBootstrapWithPassword / ClaimBootstrapWithPasswordForAdoption /
// RollbackBootstrapClaim / MarkBootstrapClaimEstablished / Issue primitives
// this service calls. The claim's two-phase discipline (claim, then a
// durable establishment half, then close the compensation window) is the
// D-24a sequence of docs/lessons/identity-security.md §2 and mirrors the
// old repo's bootstrap.go + bootstrap_claim.go — package names and error
// vocabulary renamed, dropped mechanics (network default admin, second
// credential formats) not carried over.

import (
	"context"
	"fmt"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
)

// TargetState is the classification outcome of one bootstrap token, decided
// BEFORE the token is consumed (identity-security.md §2 首装 bootstrap:
// 先只读分类（ABSENT/ESTABLISHED/INCOMPLETE）再烧 token，D-24a).
type TargetState string

const (
	// TargetAbsent: the live bootstrap record carries no local password —
	// the claim is a first-install establishment (password required).
	TargetAbsent TargetState = "ABSENT"
	// TargetEstablished: the live bootstrap record is a usable principal
	// that already holds a password credential — the recovery world: the
	// claim adopts the existing administrator (session issued, password
	// untouched, 不得重置密码).
	TargetEstablished TargetState = "ESTABLISHED"
	// TargetIncomplete: the bootstrap record's principal is outside the
	// usable lifecycle. The claim refuses fail-closed: establishing a
	// credential onto a refused identity hands a login to an identity the
	// authorization planes refuse, and re-seeding authority is never a
	// bootstrap act's job.
	TargetIncomplete TargetState = "INCOMPLETE"
)

// Classification is the read-only answer of Classify: which path a token
// would take if it were spent, and the principal facts that path binds to.
type Classification struct {
	State     TargetState
	UID       string
	Name      string
	LoginName string
	// Reason explains an INCOMPLETE refusal (human-readable repair
	// direction, lessons §2 fail-closed with a reason).
	Reason string
}

// Outcome is the result of a successful Complete call: the established or
// adopted administrator plus the raw session token to deliver in the
// session cookie. SessionToken is a bearer credential: callers pass it to
// Set-Cookie exactly once, never log it, never echo it.
type Outcome struct {
	State        TargetState
	UID          string
	Name         string
	LoginName    string
	SessionToken string
}

// SessionIssuer mints a session for a principal whose identity just passed
// the authority check — the seam over auth.SessionStore.Issue (IssueSession
// narrows the signature to what this service needs; NewSessionIssuer
// adapts an *auth.SessionStore). ctx 首参：Issue 是 DB 触达方法
// （naslo-avp），签发路径的取消语义随调用方请求走。
type SessionIssuer interface {
	// IssueSession creates an ACTIVE session for principalUID bound to
	// credentialEpoch at now and returns the raw session token.
	IssueSession(ctx context.Context, principalUID string, credentialEpoch int64, now time.Time) (string, error)
}

// sessionIssuer adapts *auth.SessionStore to SessionIssuer.
type sessionIssuer struct{ s *auth.SessionStore }

// NewSessionIssuer wraps an auth session store as this service's SessionIssuer.
func NewSessionIssuer(s *auth.SessionStore) SessionIssuer { return sessionIssuer{s: s} }

// IssueSession implements SessionIssuer over auth.SessionStore.Issue.
func (a sessionIssuer) IssueSession(ctx context.Context, principalUID string, credentialEpoch int64, now time.Time) (string, error) {
	raw, _, err := a.s.Issue(ctx, principalUID, credentialEpoch, now)
	if err != nil {
		return "", err
	}
	return raw, nil
}

// AdminProvisioner is the seam for the first-install administrator's
// CONTROL-PLANE identity: the durable rows the authorization planes read
// beyond the bootstrap-window credential (in naslo's vocabulary, the
// principals row + the ADMIN product role for the minted uid). EnsureAdmin
// must be IDEMPOTENT — a retried establishment can never duplicate identity
// facts.
//
// The assembly (cmd/nasd) wires the implementation against
// internal/domain/identity. A nil provisioner is a construction error: the
// control DB is the identity authority (session issuance walks the DB
// principals row), so a service that cannot mirror the row would burn the
// one-time token establishing a principal whose session is refused as
// invalid at first use — 没有会话签发资格的服务不存在,与 nil sessions
// 同姿态(NewService typed 拒绝)。
type AdminProvisioner interface {
	EnsureAdmin(ctx context.Context, uid, name string) error
}

// Service runs the first-install bootstrap use case over an auth token
// store. All clock reads flow through one injectable function so tests
// walk the 15-minute window without sleeping.
type Service struct {
	store       *auth.Store
	sessions    SessionIssuer
	provisioner AdminProvisioner
	now         func() time.Time
}

// NewService wires the bootstrap service. sessions must not be nil (a
// claim that cannot mint a session has nothing to hand the operator) and
// provisioner must not be nil (the control DB is the identity authority —
// a claim that cannot mirror the principals row establishes a principal
// whose sessions are refused; see AdminProvisioner).
func NewService(store *auth.Store, sessions SessionIssuer, provisioner AdminProvisioner) (*Service, error) {
	if store == nil {
		return nil, errs.E(errs.CodeInternal, "bootstrap: service requires a token store")
	}
	if sessions == nil {
		return nil, errs.E(errs.CodeInternal, "bootstrap: service requires a session issuer")
	}
	if provisioner == nil {
		return nil, errs.E(errs.CodeInternal, "bootstrap: service requires an admin provisioner (the control DB is the identity authority)")
	}
	return &Service{store: store, sessions: sessions, provisioner: provisioner, now: time.Now}, nil
}

// Classify reports, WITHOUT consuming or mutating anything, which path the
// presented token would take (D-24a 先分类后烧). It returns a typed
// UNAUTHORIZED error when no live bootstrap credential exists — consumed,
// expired (15-minute window closed), mint-stamp-less, or an empty token.
//
// The read-only guarantee: Classify calls only the store's read surface
// (RequireFreshBootstrap, BootstrapIdentity, LookupUID, CredentialEpoch);
// the token string is compared inside the store's constant-time claim
// path, never here. 权威读都是 DB 触达（naslo-avp）：读失败 typed 上抛
// （fail-closed，不折成 INCOMPLETE——生命周期答案必须建立在读到的证据上）.
func (s *Service) Classify(ctx context.Context, token string) (Classification, error) {
	if token == "" {
		return Classification{}, tokenDead()
	}
	// Freshness first: RequireFreshBootstrap is read-only and refuses a
	// consumed, expired, or mint-stamp-less credential with a typed
	// UNAUTHORIZED carrying the honest reason.
	if err := s.store.RequireFreshBootstrap(); err != nil {
		return Classification{}, err
	}
	uid, loginName, ok := s.store.BootstrapIdentity()
	if !ok {
		// No live unclaimed record carries the token — the claim would
		// fail exactly the same way, and nothing has been burned.
		return Classification{}, tokenDead()
	}
	c := Classification{UID: uid, LoginName: loginName}
	// 行存在+state 的三态读（auth.Store.PrincipalRow）:首装世界 principals
	// 行尚未镜像（EnsureAdmin 在认领成功后才跑）→ 不存在不是 INCOMPLETE,
	// 而是待建立;「行在但被拒」才是 INCOMPLETE 的拒绝世界。LookupUID 的
	// exists-and-ACTIVE 折叠区分不了这两者,会把首装误判成拒绝。
	row, exists, err := s.store.PrincipalRow(ctx, uid)
	if err != nil {
		return Classification{}, err
	}
	if exists && row.State != identity.StateActive {
		c.State = TargetIncomplete
		c.Reason = fmt.Sprintf("bootstrap principal %s is outside the usable lifecycle; the claim never establishes a credential on a refused identity — repair the principal through the recovery path before claiming", uid)
		return c, nil
	}
	if exists {
		c.Name = row.Name
	}
	epoch, err := s.store.CredentialEpoch(ctx, uid)
	if err != nil {
		return Classification{}, err
	}
	if epoch > 0 && exists {
		// ESTABLISHED 需要「可用主体行 + 凭据」两者。两个判据读完后新鲜
		// 度必须复检:行与凭据只在认领之后才存在,而认领在同一个锁内烧掉
		// token——「事实在而 token 死」说明认领落在读窗内,这是并发认领的
		// 落败世界,答单一公开答案(UNAUTHORIZED),绝不误派 adoption(那是
		// SCHEMA_INVALID 的口令泄漏面)。
		if err := s.store.RequireFreshBootstrap(); err != nil {
			return Classification{}, err
		}
		c.State = TargetEstablished
		return c, nil
	}
	c.State = TargetAbsent
	return c, nil
}

// Complete runs the wizard's authorization act for one token presentation:
// classify (read-only), then exactly one of the two durable paths, then a
// session. It is the single entry the API layer calls.
//
// Failure before the claim burns nothing — including every password-policy
// rejection (ValidateNewPassword runs BEFORE ClaimBootstrapWithPassword,
// which validates again internally: the cheap pre-check exists so a policy
// refusal can never be the one case the durable claim swallows).
// Failure after the claim (provisioning, session issue) compensates via
// RollbackBootstrapClaim, restoring the live token, so a claim that did not
// establish never strands a credential (D-24a: 认领+设密码+建立全有或全无).
func (s *Service) Complete(ctx context.Context, token, password string) (Outcome, error) {
	c, err := s.Classify(ctx, token)
	if err != nil {
		return Outcome{}, err
	}
	switch c.State {
	case TargetEstablished:
		return s.adopt(ctx, token, password, c)
	case TargetAbsent:
		return s.establish(ctx, token, password, c)
	default: // TargetIncomplete — refuse fail-closed, token stays live.
		return Outcome{}, errs.E(errs.CodePreconditionRequired,
			"bootstrap: the presented world has an unusable administrator identity; the claim refuses: "+c.Reason,
			"uid", c.UID)
	}
}

// adopt is the restored-world path (identity-security.md §2 恢复世界): the
// token is consumed and the session is issued for the EXISTING administrator
// — the password credential is never touched.
func (s *Service) adopt(ctx context.Context, token, password string, c Classification) (Outcome, error) {
	if password != "" {
		// 不得重置密码: the wizard's "set admin password" step must be
		// skipped in a restored world. Accepting a password here would be
		// a silent credential reset on an identity that proved its own
		// secret at install time — the token authorizes adoption, not
		// takeover.
		return Outcome{}, errs.E(errs.CodeSchemaInvalid,
			"bootstrap: an existing administrator was detected; the wizard adopts it and must not submit a new password",
			"uid", c.UID)
	}
	epoch, err := s.store.CredentialEpoch(ctx, c.UID)
	if err != nil {
		// 分类时凭据还在、读时不可得：证据通道失效，拒绝而不是按 0 处理
		// （fail-closed）。
		return Outcome{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("bootstrap: the existing administrator's credential is unreadable: %v", err),
			"uid", c.UID)
	}
	if epoch < 1 {
		// Classification raced a credential wipe between Classify and here
		// — refuse rather than issue a session at an unproven epoch.
		return Outcome{}, errs.E(errs.CodeInternal,
			"bootstrap: the existing administrator's credential vanished during the claim",
			"uid", c.UID)
	}
	if !s.store.ClaimBootstrapToken(token) {
		// Lost the race to a concurrent claim (the only way an
		// already-classified-live token dies): one winner, one session.
		return Outcome{}, tokenDead()
	}
	sessionToken, err := s.sessions.IssueSession(ctx, c.UID, epoch, s.now())
	if err != nil {
		// The token is consumed (ClaimBootstrapToken carries no rollback
		// image by design — it set no credential). No lockout is possible
		// on this path: the administrator's existing password is intact
		// and the documented recovery (root re-mints the token) stays
		// open.
		return Outcome{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("bootstrap: session issuance failed after token consumption: %v", err),
			"uid", c.UID)
	}
	return Outcome{State: TargetEstablished, UID: c.UID, Name: c.Name,
		LoginName: c.LoginName, SessionToken: sessionToken}, nil
}

// establish is the first-install path: validate the password (outside any
// store lock — D-12: the Argon2id derivation is paid before the durable
// write), then the atomic claim+password rewrite, then the optional
// control-plane provisioning, then the session. Every failure before
// MarkBootstrapClaimEstablished compensates the claim.
func (s *Service) establish(ctx context.Context, token, password string, c Classification) (Outcome, error) {
	if password == "" {
		return Outcome{}, errs.E(errs.CodeSchemaInvalid,
			"bootstrap: no administrator exists; the first-install wizard must choose the admin password")
	}
	// Policy check BEFORE anything can burn the token.
	if err := auth.ValidateNewPassword(password); err != nil {
		return Outcome{}, err
	}
	principal, epoch, ok := s.store.ClaimBootstrapWithPassword(ctx, token, password, s.now())
	if !ok {
		// Lost the race to a concurrent claim, or the window closed
		// between classify and claim.
		return Outcome{}, tokenDead()
	}
	if err := s.provisioner.EnsureAdmin(ctx, principal.UID, principal.Name); err != nil {
		s.compensate(token)
		return Outcome{}, err
	}
	sessionToken, err := s.sessions.IssueSession(ctx, principal.UID, epoch, s.now())
	if err != nil {
		s.compensate(token)
		return Outcome{}, err
	}
	// The establishment half is durably committed: close the compensation
	// window so a later caller can never revert the store half against the
	// committed identity (CONCERN-B, auth.MarkBootstrapClaimEstablished).
	s.store.MarkBootstrapClaimEstablished(token)
	return Outcome{State: TargetAbsent, UID: principal.UID, Name: principal.Name,
		LoginName: c.LoginName, SessionToken: sessionToken}, nil
}

// compensate attempts to undo a claim whose establishment half failed
// (D-24a): the token is restored to live, exactly as on disk. When the
// compensation window is already closed (auth returns
// ErrBootstrapClaimEstablished) there is nothing to undo — the
// establishment half committed durably, the password is set, and the
// operator's recovery is a normal password login (no lockout exists on
// this path); the caller's own error stands as the refusal.
func (s *Service) compensate(token string) {
	_, _ = s.store.RollbackBootstrapClaim(token)
}

// tokenDead builds the single public refusal of every "this token is not a
// live unclaimed bootstrap credential" condition — consumed, expired,
// mint-stamp-less, empty, or lost to a concurrent claim. One shape, one
// status (401): the API never reveals WHICH happened (identity-security.md
// §4 anti-enumeration).
func tokenDead() error {
	return errs.E(errs.CodeUnauthorized,
		"bootstrap: the presented token is not a live unclaimed bootstrap credential")
}
