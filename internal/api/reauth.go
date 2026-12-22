package api

// reauth.go implements the session-, operation-, target-, and intent-bound
// one-time authorization used by sensitive management writes. The durable
// ledger receives hashes only; credential material and request bodies are
// never logged or persisted by this API.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	ReauthHeader       = "X-Naslo-Reauth"
	ReauthTicketTTL    = 5 * time.Minute
	MaxReauthBodyBytes = 128 << 10
	maxReauthIntent    = 64 << 10
	reauthSettleBudget = 5 * time.Second
	// maxPasskeyAttemptsPerPrincipal 是在途 passkey 管理挑战的按主体配额
	// (naslo-s1ynj 件1):挑战槽的全局上限(1024)只裁总量,而 options 腿
	// 只铸挑战不失败、不积累限流键——没有按主体配额时,单主体在一个 TTL
	// 窗内可占满全部槽,把其他管理员的 passkey 步升取票挤成临时拒绝
	// (有界 DoS)。
	maxPasskeyAttemptsPerPrincipal = 16
)

const (
	ReauthOpIdentityAccountCreate     = "identity.account.create"
	ReauthOpIdentityAccountImport     = "identity.account.import"
	ReauthOpIdentityAccountRole       = "identity.account.role"
	ReauthOpIdentityAccountState      = "identity.account.state"
	ReauthOpIdentityCredentialReset   = "identity.account.credential_reset"
	ReauthOpIdentityAccountDelete     = "identity.account.delete"
	ReauthOpIdentityAccountInvalidate = "identity.account.invalidate"
	ReauthOpSMBCredentialSupply       = "identity.smb.credential_supply"
	ReauthOpSMBCredentialWithdraw     = "identity.smb.credential_withdraw"
	ReauthOpGroupMemberAdd            = "identity.group.member_add"
	ReauthOpGroupMemberRemove         = "identity.group.member_remove"
	ReauthOpIdentityGroupCreate       = "identity.group.create"

	// 登录限流清账(naslo-6l3zh 接线,动词本体 naslo-uig20):反代共享
	// 纯 IP 键的管理恢复路径,清掉的是限流攻击态——持管理员会话者可借
	// 它洗掉自己后续穷举的退避,与管理动词同敏感级(同一次步升,不做
	// 动词差异豁免)。
	ReauthOpIdentityLoginLimitClear = "identity.login_limit.clear"

	// 协议账号凭据供应族(naslo-ipkw7.1,§4.1「凭据变更」清单):SFTPGo
	// 运行时账号供给/撤回写的是协议面登录材料,与 SMB 凭据供给同敏感级
	// ——同一 5 分钟单次步升,不做协议差异豁免。
	ReauthOpFTPSFTPCredentialSupply   = "sharing.ftpsftp.credential_supply"
	ReauthOpFTPSFTPCredentialWithdraw = "sharing.ftpsftp.credential_withdraw"

	// 自助凭据变更族(naslo-zhop,§4.1「凭据变更」腿落在自助面):会话
	// 主体给自己绑定/移除独立持久登录法的动词。票绑定形状与管理动词
	// 同形(会话+操作者+操作+目标+意图),目标恒为会话主体自己的 uid。
	ReauthOpAccountPasskeySetup  = "account.passkey.setup"
	ReauthOpAccountPasskeyRemove = "account.passkey.remove"
	ReauthOpAccountTOTPEnable    = "account.totp.enable"
	ReauthOpAccountTOTPDisable   = "account.totp.disable"

	// 证书身份写族(naslo-s1ynj 件2,§12 cert.* 审计族同词源):rotate/
	// import/rollback 替换 NAS 自身 TLS 服务端身份(store.go 代际切换),
	// 与凭据变更族同敏感级——cert.import/rollback 直接改写服务端身份,
	// 裸角色门覆盖不了「此刻由本人授权了这次具体变更」。词形照 §12 审计
	// 动作词 cert.rotate/cert.import/cert.rollback。
	ReauthOpCertRotate   = "cert.rotate"
	ReauthOpCertImport   = "cert.import"
	ReauthOpCertRollback = "cert.rollback"
)

var reauthOperations = map[string]struct{}{
	ReauthOpIdentityAccountCreate:     {},
	ReauthOpIdentityAccountImport:     {},
	ReauthOpIdentityAccountRole:       {},
	ReauthOpIdentityAccountState:      {},
	ReauthOpIdentityCredentialReset:   {},
	ReauthOpIdentityAccountDelete:     {},
	ReauthOpIdentityAccountInvalidate: {},
	ReauthOpSMBCredentialSupply:       {},
	ReauthOpSMBCredentialWithdraw:     {},
	ReauthOpGroupMemberAdd:            {},
	ReauthOpGroupMemberRemove:         {},
	ReauthOpIdentityGroupCreate:       {},
	ReauthOpIdentityLoginLimitClear:   {},
	ReauthOpFTPSFTPCredentialSupply:   {},
	ReauthOpFTPSFTPCredentialWithdraw: {},
	ReauthOpAccountPasskeySetup:       {},
	ReauthOpAccountPasskeyRemove:      {},
	ReauthOpAccountTOTPEnable:         {},
	ReauthOpAccountTOTPDisable:        {},
	ReauthOpCertRotate:                {},
	ReauthOpCertImport:                {},
	ReauthOpCertRollback:              {},
}

// selfServiceReauthOperations 是敏感受权词表里会话主体可为自己的账户
// 取票的自助凭据子集(naslo-zhop):步升证明本身(当前口令,或既有
// passkey+现行第二因素)就是授权——与管理动词的管理员门相对。词表外
// 一切操作仍走注入的管理员门。
var selfServiceReauthOperations = map[string]struct{}{
	ReauthOpAccountPasskeySetup:  {},
	ReauthOpAccountPasskeyRemove: {},
	ReauthOpAccountTOTPEnable:    {},
	ReauthOpAccountTOTPDisable:   {},
}

// ReauthTicketRecord is the API-side projection of the durable one-time
// ticket row. TicketHash, SessionTokenHash, and IntentDigest are hex digests.
type ReauthTicketRecord struct {
	TicketHash       string
	PrincipalUID     string
	SessionTokenHash string
	Operation        string
	Target           string
	IntentDigest     string
	CreatedAt        time.Time
	ExpiresAt        time.Time
}

// ReauthTicketLedger persists ticket creation and the ACTIVE→RESERVED→
// UNCERTAIN/CONSUMED transitions. The implementation verifies rows affected
// and reads each accepted write back before returning success.
type ReauthTicketLedger interface {
	CreateReauthTicket(context.Context, ReauthTicketRecord) error
	// ReadReauthTicket returns the durable row by hash for the coordination
	// reserve (ReserveCoordinatedReauth): the row's persisted session hash is
	// the only key material from which the intent digest can be recomputed
	// without the raw session credential. found=false is the decisive
	// no-such-row answer.
	ReadReauthTicket(ctx context.Context, ticketHash string) (ReauthTicketRecord, bool, error)
	ReserveReauthTicket(context.Context, ReauthTicketRecord, time.Time) error
	MarkReauthTicketUncertain(context.Context, string) error
	CompleteReauthTicket(context.Context, string) error
}

// ReauthSessionLiveness is the coordination-side view of the session ledger:
// whether the PERSISTED session with this token hash is alive and owned by
// the named principal. The coordination reserve binds a ticket to the
// actor's live session without ever seeing the raw session credential —
// the session binding of the header form (the presented cookie is resolved
// per request) is replaced by this row-hash lookup.
type ReauthSessionLiveness interface {
	ReauthSessionAlive(ctx context.Context, sessionTokenHash, principalUID string, now time.Time) (bool, error)
}

// ReauthProtector is injected into each API surface with covered mutations.
// Reserve must reject missing, expired, replayed, or mismatched tickets before
// the mutation surface is called.
type ReauthProtector interface {
	ReserveReauth(r *http.Request, actor SessionPrincipal, operation, target string, intent []byte) (ReauthReservation, error)
	// MarkReauthUncertain separates a returned uncertain result from a handler
	// that may still be executing with its ticket reserved.
	MarkReauthUncertain(ctx context.Context, reservation ReauthReservation) error
	CompleteReauth(ctx context.Context, reservation ReauthReservation) error
}

// ReauthReservation identifies a ledger row already moved to RESERVED.
type ReauthReservation struct {
	TicketHash string
}

func reserveSensitiveMutation(w http.ResponseWriter, r *http.Request, protector ReauthProtector, actor SessionPrincipal, operation, target string, intent []byte) (ReauthReservation, bool) {
	if protector == nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "reauth: sensitive mutation guard is unavailable"))
		return ReauthReservation{}, false
	}
	reservation, err := protector.ReserveReauth(r, actor, operation, target, intent)
	if err != nil {
		writeError(w, "setup", err)
		return ReauthReservation{}, false
	}
	return reservation, true
}

// 结算拒绝的统一词源(nasd 面与协调面共用同一字符串——词形漂移即契约
// 破坏):结算失败永远把公开结果折成 UNCERTAIN,「已发生的宿主效果」
// 不因台账写失败而伪装成失败。
func reauthUnresolvedOutcomeErr() error {
	return errs.E(errs.CodeOperationUncertain,
		"reauth: mutation outcome is uncertain and its reservation could not be updated; observe the target before retrying")
}

func reauthUnsettledSuccessErr() error {
	return errs.E(errs.CodeOperationUncertain,
		"reauth: mutation completed but its one-time authorization could not be settled; observe the target before retrying")
}

func reauthUnsettledRefusalErr() error {
	return errs.E(errs.CodeOperationUncertain,
		"reauth: mutation refusal was observed but its one-time authorization could not be settled")
}

// settleSensitiveSuccess consumes the authorization only after the mutation
// surface has returned a known success. A failed ledger settlement makes the
// public result uncertain because the mutation already completed.
func settleSensitiveSuccess(ctx context.Context, w http.ResponseWriter, protector ReauthProtector, reservation ReauthReservation) bool {
	settleCtx, cancel := reauthSettlementContext(ctx)
	defer cancel()
	if err := protector.CompleteReauth(settleCtx, reservation); err != nil {
		if !markSensitiveUncertain(settleCtx, w, protector, reservation) {
			return false
		}
		writeError(w, "setup", reauthUnsettledSuccessErr())
		return false
	}
	return true
}

func settleSensitiveEffect(ctx context.Context, w http.ResponseWriter, protector ReauthProtector, reservation ReauthReservation, outcome string) bool {
	if outcome == "SUCCEEDED" || outcome == "FAILED" {
		return settleSensitiveSuccess(ctx, w, protector, reservation)
	}
	return markSensitiveUncertain(ctx, w, protector, reservation)
}

func markSensitiveUncertain(ctx context.Context, w http.ResponseWriter, protector ReauthProtector, reservation ReauthReservation) bool {
	settleCtx, cancel := reauthSettlementContext(ctx)
	defer cancel()
	if err := protector.MarkReauthUncertain(settleCtx, reservation); err != nil {
		writeError(w, "setup", reauthUnresolvedOutcomeErr())
		return false
	}
	return true
}

// writeSensitiveMutationError consumes a reservation only for typed refusals
// whose contracts establish that no side effect occurred. Unknown, storage,
// timeout, and UNCERTAIN failures are marked unresolved until observed.
func writeSensitiveMutationError(ctx context.Context, w http.ResponseWriter, face string, protector ReauthProtector, reservation ReauthReservation, operationErr error) {
	settleCtx, cancel := reauthSettlementContext(ctx)
	defer cancel()
	if reauthErrorProvesNoEffect(operationErr) {
		if err := protector.CompleteReauth(settleCtx, reservation); err != nil {
			if !markSensitiveUncertain(settleCtx, w, protector, reservation) {
				return
			}
			writeError(w, face, reauthUnsettledRefusalErr())
			return
		}
	} else if !markSensitiveUncertain(settleCtx, w, protector, reservation) {
		return
	}
	writeError(w, face, operationErr)
}

func reauthSettlementContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), reauthSettleBudget)
}

func reauthErrorProvesNoEffect(err error) bool {
	for _, code := range []errs.Code{
		errs.CodeVersionConflict,
		errs.CodeDependencyBlocked,
		errs.CodeAlreadyExists,
		errs.CodeNotFound,
		errs.CodePermissionDenied,
		errs.CodeSchemaInvalid,
		errs.CodeUnsupported,
		errs.CodeNotImplemented,
		errs.CodeObservationStale,
		errs.CodePreconditionRequired,
		errs.CodeIdempotencyKeyRequired,
		errs.CodeIdempotencyKeyReused,
		errs.CodePayloadTooLarge,
		errs.CodeMalformedBody,
		errs.CodeUnauthorized,
		errs.CodeUnsupportedMediaType,
		errs.CodeMethodNotAllowed,
	} {
		if errs.Is(err, code) {
			return true
		}
	}
	return false
}

// ReauthDeps is the fail-closed composition root for reauth issuance.
type ReauthDeps struct {
	Ledger    ReauthTicketLedger
	Sessions  SessionResolver
	Authorize func(context.Context, string) error
	Passwords PasswordAuthenticator
	Factors   LoginFactorJudge
	Passkeys  PasskeyLoginVerifier // nil when WebAuthn is not deployed
	Limiter   LoginRateLimiter
	TokenHash func(string) string
	// CoordinationSessions 是协调验票面(/api/v1/service/*)的活会话判定
	// 缝;nil = 本部署没有协调消费面,ReserveCoordinatedReauth 恒 typed
	// 拒绝(与 Passkeys 的缺席纪律同款:能拒绝的能力位不允许静默放行)。
	CoordinationSessions ReauthSessionLiveness
	Now                  func() time.Time
}

type ReauthService struct {
	ledger    ReauthTicketLedger
	sessions  SessionResolver
	authorize func(context.Context, string) error
	passwords PasswordAuthenticator
	factors   LoginFactorJudge
	passkeys  PasskeyLoginVerifier
	limiter   LoginRateLimiter
	tokenHash func(string) string
	// coordinationSessions 是协调验票的活会话判定缝(nil = 无协调消费面,
	// ReserveCoordinatedReauth 恒拒绝)。
	coordinationSessions ReauthSessionLiveness
	now                  func() time.Time

	attemptMu  sync.Mutex
	attempts   map[string]reauthPasskeyAttempt
	attemptSeq uint64 // 下一次铸出的序;只在 attemptMu 下推进
}

type reauthIssueRequest struct {
	Operation string          `json:"operation"`
	Target    string          `json:"target"`
	Intent    json.RawMessage `json:"intent"`
	Password  string          `json:"password"`
	TOTP      string          `json:"totp,omitempty"`
}

type reauthPasskeyStartRequest struct {
	Operation string          `json:"operation"`
	Target    string          `json:"target"`
	Intent    json.RawMessage `json:"intent"`
}

type reauthPasskeyVerifyRequest struct {
	AttemptID  string          `json:"attemptId"`
	Credential json.RawMessage `json:"credential"`
	TOTP       string          `json:"totp,omitempty"`
}

type reauthTicketResponse struct {
	Ticket    string `json:"ticket"`
	ExpiresAt string `json:"expiresAt"`
}

type reauthPasskeyOptionsResponse struct {
	AttemptID string          `json:"attemptId"`
	Options   json.RawMessage `json:"options"`
}

type reauthPasskeyAttempt struct {
	PrincipalUID     string
	SessionTokenHash string
	Operation        string
	Target           string
	IntentDigest     string
	Challenge        string
	ExpiresAt        time.Time
	PasskeyVerified  bool
	Claimed          bool
	// MintSeq 是本进程内的铸出序(配额逐出「最旧」的判据)。ExpiresAt
	// 是铸出时刻 + 常量 TTL,本来可作同序判据,但墙上时钟非单调、测试
	// 的注入时钟又把同窗铸出的挑战钉成同一时刻——序号让「最旧」恒定
	// 可判(配额逐出必须可复现,不能掷骰子)。
	MintSeq uint64
}

// NewReauthService refuses incomplete authentication or persistence
// capability; it never mounts a pass-through reauth surface.
func NewReauthService(deps ReauthDeps) (*ReauthService, error) {
	switch {
	case deps.Ledger == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires a durable ticket ledger")
	case deps.Sessions == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires a session resolver")
	case deps.Authorize == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires an admin authorization gate")
	case deps.Passwords == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires the account password authenticator")
	case deps.Factors == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires the current MFA policy judge")
	case deps.Limiter == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires the login rate limiter")
	case deps.TokenHash == nil:
		return nil, errs.E(errs.CodeInternal, "api: reauth requires a session token hash")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &ReauthService{
		ledger: deps.Ledger, sessions: deps.Sessions, authorize: deps.Authorize,
		passwords: deps.Passwords, factors: deps.Factors, passkeys: deps.Passkeys,
		limiter: deps.Limiter, tokenHash: deps.TokenHash,
		coordinationSessions: deps.CoordinationSessions, now: now,
		attempts: make(map[string]reauthPasskeyAttempt),
	}, nil
}

// Handler mounts the password and separate management-passkey challenges.
// 取票三腿是会话门(不是管理门):同一端点服务两个受权词族,授权分派
// 在 handler 内经 authorizeReauthIssue 完成——自助凭据族(naslo-zhop)
// 对会话自己的主体开放,管理族仍逐票走注入的管理员门。会话门仍先于
// 一切;形状校验先于角色判定是本面的显式例外(操作词在请求体内,
// 分派必须读体后发生),授权先于任何凭据证明的消耗与票据签发。
func (s *ReauthService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "reauth").withFallbackFace("setup")
	mux.Handle("POST /api/v1/account/reauth", g.session(s.handleIssue))
	mux.Handle("POST /api/v1/account/reauth/passkey/options", g.session(s.handlePasskeyOptions))
	mux.Handle("POST /api/v1/account/reauth/passkey/verify", g.session(s.handlePasskeyVerify))
	return mux
}

// authorizeReauthIssue dispatches ticket-issuance authorization by
// vocabulary: the self-service credential family is bound to the session's
// own principal (target must equal the actor uid — a session thief cannot
// mint authorizations for another account), everything else stays behind
// the injected admin gate. Called after the request shape is validated and
// before any credential proof or ceremony is consumed.
func (s *ReauthService) authorizeReauthIssue(r *http.Request, actor SessionPrincipal, operation, target string) error {
	if _, self := selfServiceReauthOperations[operation]; self {
		if target != actor.UID {
			return errs.E(errs.CodePermissionDenied,
				"reauth: self-service authorization only covers the session's own account",
				"operation", operation)
		}
		return nil
	}
	return s.authorize(r.Context(), actor.UID)
}

func (s *ReauthService) handleIssue(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var req reauthIssueRequest
	if !decodeJSON(w, r, "reauth", &req, MaxReauthBodyBytes) {
		return
	}
	canonical, ok := validateReauthIntent(w, req.Operation, req.Target, req.Intent)
	if !ok {
		return
	}
	if err := s.authorizeReauthIssue(r, actor, req.Operation, req.Target); err != nil {
		writeError(w, "setup", err)
		return
	}
	if !reauthPasswordWithin(req.Password) || (req.TOTP != "" && !loginTOTPWithin(req.TOTP)) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "reauth: password or TOTP field has an invalid shape"))
		return
	}
	peer := loginPeerIP(r)
	// 纯 IP 前置门在前(naslo-uefd,与密码登录面/passkey 面同款):reauth
	// 取票面是『持有有效会话但需要重证口令』的最强攻击信号面,喷洒与
	// 撞库的 IP 级攻击态在纯 IP 键上,不被 (name,peer) 键的逐主体视角
	// 漏掉。
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	if wait := s.limiter.LoginRetryAfter(actor.Name, peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	creds, valid := s.passwords.AuthenticatePassword(actor.Name, req.Password)
	if !valid || creds.UID != actor.UID {
		s.limiter.LoginRecordFailure(actor.Name, peer, s.now())
		s.limiter.LoginRecordFailure("", peer, s.now())
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid credentials"))
		return
	}
	switch s.factors.JudgeLoginFactor(actor.UID, req.TOTP, s.now()) {
	case FactorRequired:
		// naslo-omjb:details.reason 是前端二因子分支的机器可读契约。
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: second factor required",
			"reason", "second_factor_required"))
		return
	case FactorInvalid:
		s.limiter.LoginRecordFailure(actor.Name, peer, s.now())
		s.limiter.LoginRecordFailure("", peer, s.now())
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid credentials"))
		return
	}
	rawSession, ok := reauthSessionToken(r)
	if !ok {
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: session required"))
		return
	}
	digest, err := reauthIntentDigest(s.tokenHash(rawSession), actor.UID, req.Operation, req.Target, canonical)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if !s.issueTicket(w, r, actor, req.Operation, req.Target, digest) {
		return
	}
	s.limiter.LoginRecordSuccess(actor.Name, peer)
}

func (s *ReauthService) handlePasskeyOptions(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	if s.passkeys == nil {
		writeError(w, "setup", errs.E(errs.CodeNotImplemented, "reauth: passkey management challenge is unavailable"))
		return
	}
	var req reauthPasskeyStartRequest
	if !decodeJSON(w, r, "reauth", &req, MaxReauthBodyBytes) {
		return
	}
	canonical, ok := validateReauthIntent(w, req.Operation, req.Target, req.Intent)
	if !ok {
		return
	}
	if err := s.authorizeReauthIssue(r, actor, req.Operation, req.Target); err != nil {
		writeError(w, "setup", err)
		return
	}
	peer := loginPeerIP(r)
	// 纯 IP 前置门补齐(naslo-pv1i1,与 handleIssue/handlePasskeyVerify 及
	// auth.go 登录族逐字同形):本腿每次调用执行 BeginPasskeyLogin→
	// putCeremony 一次 synchronous(FULL) 写事务,只 mint 不 fail 的洪泛
	// 不积累任何失败键——纯 IP 键是喷洒形态唯一可读攻击态,缺席即单写者
	// 争用面。
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	if wait := s.limiter.LoginRetryAfter(actor.Name, peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	rawSession, ok := reauthSessionToken(r)
	if !ok {
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: session required"))
		return
	}
	digest, err := reauthIntentDigest(s.tokenHash(rawSession), actor.UID, req.Operation, req.Target, canonical)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	publicKey, err := s.passkeys.BeginPasskeyLogin(s.now())
	if err != nil {
		writeError(w, "reauth", err)
		return
	}
	managementChallenge := reauthPasskeyOptionsChallenge(publicKey)
	if managementChallenge == "" {
		writeError(w, "setup", errs.E(errs.CodeInternal, "reauth: passkey verifier returned options without a valid management challenge"))
		return
	}
	attemptID, err := newOpaqueReauthToken()
	if err != nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "reauth: could not create a management challenge"))
		return
	}
	attempt := reauthPasskeyAttempt{
		PrincipalUID: actor.UID, SessionTokenHash: s.tokenHash(rawSession),
		Operation: req.Operation, Target: req.Target, IntentDigest: digest,
		Challenge: managementChallenge, ExpiresAt: s.now().Add(ReauthTicketTTL),
	}
	s.attemptMu.Lock()
	s.prunePasskeyAttemptsLocked(s.now())
	// 按主体配额(naslo-s1ynj 件1):超配额先逐出该主体自己的最旧挑战
	// 再铸。挑战是短命自持材料,逐出自己的最旧不损他人;typed 拒不选——
	// 那会把洪泛变成对自己 16 个槽位的持续占锁,配额逐出让攻击者的洪泛
	// 退化为自清理,被逐条目的并发 verify 得 typed 401、重铸即恢复。
	s.enforcePasskeyPrincipalQuotaLocked(actor.UID)
	if len(s.attempts) >= 1024 {
		s.attemptMu.Unlock()
		writeError(w, "setup", errs.E(errs.CodeServerBusy, "reauth: too many outstanding management challenges"))
		return
	}
	attempt.MintSeq = s.attemptSeq
	s.attemptSeq++
	s.attempts[attemptID] = attempt
	s.attemptMu.Unlock()
	writeJSON(w, http.StatusOK, reauthPasskeyOptionsResponse{AttemptID: attemptID, Options: publicKey})
}

func (s *ReauthService) handlePasskeyVerify(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	if s.passkeys == nil {
		writeError(w, "setup", errs.E(errs.CodeNotImplemented, "reauth: passkey management challenge is unavailable"))
		return
	}
	var req reauthPasskeyVerifyRequest
	if !decodeJSON(w, r, "reauth", &req, MaxReauthBodyBytes) {
		return
	}
	if !validOpaqueReauthToken(req.AttemptID) || len(req.Credential) == 0 || len(req.Credential) > maxReauthIntent ||
		(req.TOTP != "" && !loginTOTPWithin(req.TOTP)) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "reauth: passkey challenge response has an invalid shape"))
		return
	}
	rawSession, ok := reauthSessionToken(r)
	if !ok {
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: session required"))
		return
	}
	sessionHash := s.tokenHash(rawSession)
	s.attemptMu.Lock()
	attempt, found := s.attempts[req.AttemptID]
	if found && !attempt.Claimed && attempt.PrincipalUID == actor.UID &&
		attempt.SessionTokenHash == sessionHash && s.now().Before(attempt.ExpiresAt) {
		attempt.Claimed = true
		s.attempts[req.AttemptID] = attempt
	} else {
		found = false
	}
	s.attemptMu.Unlock()
	if !found {
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid or expired management challenge"))
		return
	}
	keepAttempt := true
	defer func() {
		if keepAttempt {
			s.attemptMu.Lock()
			if current, exists := s.attempts[req.AttemptID]; exists {
				current.Claimed = false
				s.attempts[req.AttemptID] = current
			}
			s.attemptMu.Unlock()
		}
	}()

	// 签发侧授权分派(naslo-zhop):挑战属于哪个词族在 options 时已定,
	// 此处按挑战绑定的操作/目标再核一次——管理族仍逐票走管理员门,
	// 自助族钉死「目标 = 会话自己的主体」。先于限流与断言消耗。
	if err := s.authorizeReauthIssue(r, actor, attempt.Operation, attempt.Target); err != nil {
		writeError(w, "setup", err)
		return
	}

	peer := loginPeerIP(r)
	// 双键前置门与登录面同形(naslo-4j85a):纯 IP 键承载喷洒形态的可读
	// 攻击态。断言/TOTP 失败在两处分支同样双记账(与 auth.go 逐字同形)。
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	if wait := s.limiter.LoginRetryAfter(actor.Name, peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"reauth: too many failed attempts; retry later", "retryAfterSeconds", fmt.Sprint(int(math.Ceil(wait.Seconds())))))
		return
	}
	if !attempt.PasskeyVerified {
		if reauthPasskeyClientChallenge(req.Credential) != attempt.Challenge {
			s.attemptMu.Lock()
			delete(s.attempts, req.AttemptID)
			s.attemptMu.Unlock()
			keepAttempt = false
			writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid or expired management challenge"))
			return
		}
		creds, valid, err := s.passkeys.FinishPasskeyLogin(req.Credential, s.now())
		if err != nil || !valid || creds.UID != actor.UID {
			s.limiter.LoginRecordFailure(actor.Name, peer, s.now())
			s.limiter.LoginRecordFailure("", peer, s.now())
			s.attemptMu.Lock()
			delete(s.attempts, req.AttemptID)
			s.attemptMu.Unlock()
			keepAttempt = false
			writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid credentials"))
			return
		}
		attempt.PasskeyVerified = true
		s.attemptMu.Lock()
		if current, exists := s.attempts[req.AttemptID]; exists && current.Claimed {
			current.PasskeyVerified = true
			s.attempts[req.AttemptID] = current
		}
		s.attemptMu.Unlock()
	}
	switch s.factors.JudgeLoginFactor(actor.UID, req.TOTP, s.now()) {
	case FactorRequired:
		// naslo-omjb:details.reason 是前端二因子分支的机器可读契约。
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: second factor required",
			"reason", "second_factor_required"))
		return
	case FactorInvalid:
		s.limiter.LoginRecordFailure(actor.Name, peer, s.now())
		s.limiter.LoginRecordFailure("", peer, s.now())
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: invalid credentials"))
		return
	}
	keepAttempt = false
	s.attemptMu.Lock()
	delete(s.attempts, req.AttemptID)
	s.attemptMu.Unlock()
	if !s.issueTicket(w, r, actor, attempt.Operation, attempt.Target, attempt.IntentDigest) {
		return
	}
	s.limiter.LoginRecordSuccess(actor.Name, peer)
}

func (s *ReauthService) issueTicket(w http.ResponseWriter, r *http.Request, actor SessionPrincipal, operation, target, intentDigest string) bool {
	rawSession, ok := reauthSessionToken(r)
	if !ok {
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "reauth: session required"))
		return false
	}
	rawTicket, err := newOpaqueReauthToken()
	if err != nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "reauth: could not create a one-time authorization"))
		return false
	}
	now := s.now().UTC()
	expiresAt := now.Add(ReauthTicketTTL)
	err = s.ledger.CreateReauthTicket(r.Context(), ReauthTicketRecord{
		TicketHash: s.tokenHash(rawTicket), PrincipalUID: actor.UID,
		SessionTokenHash: s.tokenHash(rawSession), Operation: operation,
		Target: target, IntentDigest: intentDigest, CreatedAt: now, ExpiresAt: expiresAt,
	})
	if err != nil {
		writeError(w, "setup", err)
		return false
	}
	writeJSON(w, http.StatusOK, reauthTicketResponse{Ticket: rawTicket, ExpiresAt: jsonx.FormatTime(expiresAt)})
	return true
}

// bodyReauthTicketKey carries a one-time ticket presented in the request BODY
// rather than in the X-Naslo-Reauth header. The split deployment's Core→Manager
// proxy strips every X-Naslo-* header (managerproxy.go header hygiene), so a
// manager-plane step-up cannot use the header slot; the handler decodes the
// ticket from its own strictly-decoded request field and attaches it here, and
// the manager-side protector relays it to Core. Both slots carry the same
// evidence at the same trust level — the header stays the local (single-process)
// form.
type bodyReauthTicketKey struct{}

// WithBodyReauthTicket returns a copy of r carrying a body-slot ticket for
// ReserveReauth. A manager-plane handler calls it right after decoding the
// request so the protector reads one uniform evidence source regardless of
// deployment form.
func WithBodyReauthTicket(r *http.Request, ticket string) *http.Request {
	if ticket == "" {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), bodyReauthTicketKey{}, ticket))
}

// BodyReauthTicket reports the body-slot ticket attached by
// WithBodyReauthTicket ("" when the header form is in use).
func BodyReauthTicket(r *http.Request) string {
	ticket, _ := r.Context().Value(bodyReauthTicketKey{}).(string)
	return strings.TrimSpace(ticket)
}

// CanonicalReauthIntent canonicalizes a decoded intent value for the
// coordination reserve. The split-deployment caller sends the SAME JSON object
// shape the browser signed; canonicalizing here makes the digest independent of
// key order and whitespace on both legs (the header form binds the raw body,
// which the browser already emits canonically). A non-object or malformed value
// is a typed SCHEMA_INVALID — never a silent fallback to "empty intent".
func CanonicalReauthIntent(value any) ([]byte, error) {
	if value == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "reauth: mutation intent must be a JSON object")
	}
	canonical, err := jsonx.CanonicalJSON(value)
	if err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "reauth: mutation intent could not be canonicalized")
	}
	if len(canonical) == 0 || string(canonical) == "null" {
		return nil, errs.E(errs.CodeSchemaInvalid, "reauth: mutation intent must be a JSON object")
	}
	return canonical, nil
}

// ReserveReauth verifies the presented bearer against the authenticated
// actor, exact session, operation, target, and complete canonical request
// intent before marking it RESERVED.
func (s *ReauthService) ReserveReauth(r *http.Request, actor SessionPrincipal, operation, target string, intent []byte) (ReauthReservation, error) {
	token := strings.TrimSpace(r.Header.Get(ReauthHeader))
	if token == "" {
		token = BodyReauthTicket(r)
	}
	if !validOpaqueReauthToken(token) {
		return ReauthReservation{}, errs.E(errs.CodePreconditionRequired,
			"reauth: a fresh operation-bound authorization is required")
	}
	if err := validateReauthOperation(operation, target); err != nil {
		return ReauthReservation{}, err
	}
	rawSession, ok := reauthSessionToken(r)
	if !ok {
		return ReauthReservation{}, errs.E(errs.CodeUnauthorized, "reauth: session required")
	}
	digest, err := reauthIntentDigest(s.tokenHash(rawSession), actor.UID, operation, target, intent)
	if err != nil {
		return ReauthReservation{}, err
	}
	ticketHash := s.tokenHash(token)
	record := ReauthTicketRecord{
		TicketHash: ticketHash, PrincipalUID: actor.UID,
		SessionTokenHash: s.tokenHash(rawSession), Operation: operation,
		Target: target, IntentDigest: digest,
	}
	if err := s.ledger.ReserveReauthTicket(r.Context(), record, s.now().UTC()); err != nil {
		return ReauthReservation{}, err
	}
	return ReauthReservation{TicketHash: ticketHash}, nil
}

func (s *ReauthService) CompleteReauth(ctx context.Context, reservation ReauthReservation) error {
	if !validReauthHash(reservation.TicketHash) {
		return errs.E(errs.CodeInternal, "reauth: malformed reservation handle")
	}
	return s.ledger.CompleteReauthTicket(ctx, reservation.TicketHash)
}

func (s *ReauthService) MarkReauthUncertain(ctx context.Context, reservation ReauthReservation) error {
	if !validReauthHash(reservation.TicketHash) {
		return errs.E(errs.CodeInternal, "reauth: malformed reservation handle")
	}
	return s.ledger.MarkReauthTicketUncertain(ctx, reservation.TicketHash)
}

// ReserveCoordinatedReauth is ReserveReauth's cookie-free twin for the
// same-host coordination endpoints (/api/v1/service/*, naslo-xhaq): the
// caller is the trusted manager process behind the service-token gate, the
// actor identity is the proxied session principal, and the one-time ticket
// crossed the process boundary in the coordination request body (the
// core→manager proxy strips X-Naslo-* headers; credentials never travel).
// The binding verified here is byte-for-byte the header form's: ticket
// shape → operation vocabulary → target shape → durable row → the actor's
// LIVE session (by the row's persisted session hash — the header form
// resolves the presented cookie instead) → intent digest recomputed from
// that row hash → the same ACTIVE→RESERVED ledger transition with the same
// typed refusal words on every mismatch branch.
func (s *ReauthService) ReserveCoordinatedReauth(ctx context.Context, actorUID, ticket, operation, target string, intent []byte) (ReauthReservation, error) {
	if s.coordinationSessions == nil {
		return ReauthReservation{}, errs.E(errs.CodeInternal,
			"reauth: the coordination reserve requires a session liveness source")
	}
	if !validOpaqueReauthToken(ticket) {
		return ReauthReservation{}, errs.E(errs.CodePreconditionRequired,
			"reauth: a fresh operation-bound authorization is required")
	}
	if err := validateReauthOperation(operation, target); err != nil {
		return ReauthReservation{}, err
	}
	ticketHash := s.tokenHash(ticket)
	row, found, err := s.ledger.ReadReauthTicket(ctx, ticketHash)
	if err != nil {
		return ReauthReservation{}, err
	}
	if !found {
		// 词形与台账六字段不匹配分支同源:形状合法而无行的票在 nasd 面也
		// 是这一词(ReserveReauthTicket 的 n!=1 折叠)。
		return ReauthReservation{}, errs.E(errs.CodeUnauthorized,
			"auth: invalid or expired reauth authorization")
	}
	alive, err := s.coordinationSessions.ReauthSessionAlive(ctx, row.SessionTokenHash, actorUID, s.now())
	if err != nil {
		// 会话存续读失败是证据通道失效:typed INTERNAL 上抛,绝不折成
		// 「会话已死」(SessionAlive 的只读判定纪律)。
		return ReauthReservation{}, errs.E(errs.CodeInternal,
			"reauth: the authorization's session could not be observed")
	}
	if !alive {
		return ReauthReservation{}, errs.E(errs.CodeUnauthorized,
			"reauth: the authorization's session is no longer active")
	}
	digest, err := reauthIntentDigest(row.SessionTokenHash, row.PrincipalUID, operation, target, intent)
	if err != nil {
		return ReauthReservation{}, err
	}
	record := ReauthTicketRecord{
		TicketHash: ticketHash, PrincipalUID: actorUID,
		SessionTokenHash: row.SessionTokenHash, Operation: operation,
		Target: target, IntentDigest: digest,
	}
	if err := s.ledger.ReserveReauthTicket(ctx, record, s.now().UTC()); err != nil {
		return ReauthReservation{}, err
	}
	return ReauthReservation{TicketHash: ticketHash}, nil
}

// SettleCoordinatedSuccess consumes the reservation after the coordinated
// mutation returned a known success. A failed settlement makes the public
// result uncertain because the mutation already completed; a non-nil return
// is the typed answer to relay.
func (s *ReauthService) SettleCoordinatedSuccess(ctx context.Context, reservation ReauthReservation) error {
	settleCtx, cancel := reauthSettlementContext(ctx)
	defer cancel()
	if err := s.CompleteReauth(settleCtx, reservation); err != nil {
		if err := s.MarkReauthUncertain(settleCtx, reservation); err != nil {
			return reauthUnresolvedOutcomeErr()
		}
		return reauthUnsettledSuccessErr()
	}
	return nil
}

// SettleCoordinatedError settles a reservation for a failed coordinated
// mutation with nasd's evidence rules: a typed refusal whose contract proves
// no side effect consumes the authorization; every other failure stays
// unresolved until the target is observed. A nil return means "settlement
// is complete — relay the original error"; a non-nil return is the typed
// uncertain answer to relay instead.
func (s *ReauthService) SettleCoordinatedError(ctx context.Context, reservation ReauthReservation, operationErr error) error {
	settleCtx, cancel := reauthSettlementContext(ctx)
	defer cancel()
	if reauthErrorProvesNoEffect(operationErr) {
		if err := s.CompleteReauth(settleCtx, reservation); err != nil {
			if err := s.MarkReauthUncertain(settleCtx, reservation); err != nil {
				return reauthUnresolvedOutcomeErr()
			}
			return reauthUnsettledRefusalErr()
		}
		return nil
	}
	if err := s.MarkReauthUncertain(settleCtx, reservation); err != nil {
		return reauthUnresolvedOutcomeErr()
	}
	return nil
}

func validateReauthIntent(w http.ResponseWriter, operation, target string, raw json.RawMessage) ([]byte, bool) {
	if err := validateReauthOperation(operation, target); err != nil {
		writeError(w, "setup", err)
		return nil, false
	}
	if len(raw) == 0 || len(raw) > maxReauthIntent {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "reauth: intent must be a JSON object within the size limit"))
		return nil, false
	}
	var object map[string]any
	if err := jsonx.DecodeStrict(raw, &object); err != nil || object == nil {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "reauth: intent must be a valid JSON object"))
		return nil, false
	}
	canonical, err := jsonx.CanonicalJSON(object)
	if err != nil {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "reauth: intent could not be canonicalized"))
		return nil, false
	}
	return canonical, true
}

func validateReauthOperation(operation, target string) error {
	if _, ok := reauthOperations[operation]; !ok {
		return errs.E(errs.CodeSchemaInvalid, "reauth: operation is not in the sensitive management vocabulary", "field", "operation")
	}
	if target == "" || len(target) > 512 {
		return errs.E(errs.CodeSchemaInvalid, "reauth: target must be 1-512 bytes", "field", "target")
	}
	for i := 0; i < len(target); i++ {
		if target[i] < 0x20 || target[i] == 0x7f {
			return errs.E(errs.CodeSchemaInvalid, "reauth: target contains a control character", "field", "target")
		}
	}
	return nil
}

// reauthIntentDigest binds (session, principal, operation, target, intent)
// into the ledger's IntentDigest. The HMAC key is the session token's
// PERSISTED hash (naslo-xhaq 裁决), not the raw token: the raw credential
// never reaches the ledger either way, and keying by the stored hash keeps
// every accept/reject verdict of the header form identical (the six-field
// row match already carries SessionTokenHash as its own binding leg) while
// making the row SELF-VERIFYING — the coordination reserve can recompute
// the digest from the row alone, so the step-up evidence can cross the
// split deployment's process boundary in the coordination request body
// without any session credential ever leaving Core.
func reauthIntentDigest(sessionTokenHash, principalUID, operation, target string, rawIntent []byte) (string, error) {
	if sessionTokenHash == "" {
		return "", errs.E(errs.CodeUnauthorized, "reauth: session required")
	}
	var object map[string]any
	if err := jsonx.DecodeStrict(rawIntent, &object); err != nil || object == nil {
		return "", errs.E(errs.CodeSchemaInvalid, "reauth: mutation intent must be a valid JSON object")
	}
	canonical, err := jsonx.CanonicalJSON(object)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid, "reauth: mutation intent could not be canonicalized")
	}
	mac := hmac.New(sha256.New, []byte(sessionTokenHash))
	for _, field := range []string{"naslo:reauth:intent:v1", principalUID, operation, target} {
		writeReauthField(mac, []byte(field))
	}
	writeReauthField(mac, canonical)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func writeReauthField(mac interface{ Write([]byte) (int, error) }, value []byte) {
	var length [8]byte
	n := uint64(len(value))
	for i := len(length) - 1; i >= 0; i-- {
		length[i] = byte(n)
		n >>= 8
	}
	_, _ = mac.Write(length[:])
	_, _ = mac.Write(value)
}

func newOpaqueReauthToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func validOpaqueReauthToken(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validReauthHash(value string) bool { return validOpaqueReauthToken(value) }

func reauthPasskeyOptionsChallenge(options []byte) string {
	var wire struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &wire); err != nil || wire.PublicKey.Challenge == "" {
		return ""
	}
	if _, err := base64.RawURLEncoding.DecodeString(wire.PublicKey.Challenge); err != nil {
		if _, err := base64.URLEncoding.DecodeString(wire.PublicKey.Challenge); err != nil {
			return ""
		}
	}
	return wire.PublicKey.Challenge
}

func reauthPasskeyClientChallenge(credential []byte) string {
	var wire struct {
		Response struct {
			ClientDataJSON string `json:"clientDataJSON"`
		} `json:"response"`
	}
	if err := json.Unmarshal(credential, &wire); err != nil || wire.Response.ClientDataJSON == "" {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(wire.Response.ClientDataJSON)
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(wire.Response.ClientDataJSON)
		if err != nil {
			return ""
		}
	}
	var clientData struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(raw, &clientData); err != nil {
		return ""
	}
	return clientData.Challenge
}

func reauthPasswordWithin(password string) bool {
	if password == "" || len(password) > MaxLoginFieldBytes {
		return false
	}
	for i := 0; i < len(password); i++ {
		if password[i] < 0x20 || password[i] == 0x7f {
			return false
		}
	}
	return true
}

func reauthSessionToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

func (s *ReauthService) prunePasskeyAttemptsLocked(now time.Time) {
	for id, attempt := range s.attempts {
		if !now.Before(attempt.ExpiresAt) {
			delete(s.attempts, id)
		}
	}
}

// enforcePasskeyPrincipalQuotaLocked 施行在途挑战的按主体配额
// (naslo-s1ynj 件1):该主体在途挑战达到 maxPasskeyAttemptsPerPrincipal
// 时,逐出其中 MintSeq 最小(最早铸出)的一条,给本次铸出让位。调用方
// 必须持有 attemptMu。全局 1024 上限照旧在上层独立生效——配额约束的是
// 单主体份额,不是总容量。
func (s *ReauthService) enforcePasskeyPrincipalQuotaLocked(principalUID string) {
	oldestID := ""
	var oldestSeq uint64
	count := 0
	for id, attempt := range s.attempts {
		if attempt.PrincipalUID != principalUID {
			continue
		}
		count++
		if oldestID == "" || attempt.MintSeq < oldestSeq {
			oldestID, oldestSeq = id, attempt.MintSeq
		}
	}
	if count < maxPasskeyAttemptsPerPrincipal || oldestID == "" {
		return
	}
	delete(s.attempts, oldestID)
}
