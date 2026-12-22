package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// reauthTestProtector lets unrelated service tests assert their own API
// behavior while making the required reauthentication dependency explicit.
type reauthTestProtector struct{}

func (reauthTestProtector) ReserveReauth(_ *http.Request, _ SessionPrincipal, _, _ string, _ []byte) (ReauthReservation, error) {
	return ReauthReservation{TicketHash: strings.Repeat("a", 64)}, nil
}

func (reauthTestProtector) CompleteReauth(context.Context, ReauthReservation) error { return nil }

func (reauthTestProtector) MarkReauthUncertain(context.Context, ReauthReservation) error { return nil }

type reauthTrackingProtector struct {
	completed int
	marked    int
	markErr   error
}

func (p *reauthTrackingProtector) ReserveReauth(*http.Request, SessionPrincipal, string, string, []byte) (ReauthReservation, error) {
	return ReauthReservation{TicketHash: strings.Repeat("a", 64)}, nil
}

func (p *reauthTrackingProtector) CompleteReauth(context.Context, ReauthReservation) error {
	p.completed++
	return nil
}

func (p *reauthTrackingProtector) MarkReauthUncertain(context.Context, ReauthReservation) error {
	p.marked++
	return p.markErr
}

// assertSecondFactorReason 钉 naslo-omjb 契约:取票腿的第二因子 401
// 信封必须携带稳定 details.reason 词(前端分支决策的机器可读信号)。
func assertSecondFactorReason(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope %s: %v", rec.Body.String(), err)
	}
	if env.Error.Code != "UNAUTHORIZED" || env.Error.Details["reason"] != "second_factor_required" {
		t.Fatalf("second-factor 401 envelope = %s/%v, want UNAUTHORIZED + reason=second_factor_required",
			env.Error.Code, env.Error.Details)
	}
}

func TestSensitiveMutationSettlementDistinguishesReturnedUncertainFromInProgress(t *testing.T) {
	reservation := ReauthReservation{TicketHash: strings.Repeat("a", 64)}
	operationErr := errs.E(errs.CodeOperationUncertain, "provider: outcome is unknown")
	protector := &reauthTrackingProtector{}
	if !settleSensitiveEffect(context.Background(), httptest.NewRecorder(), protector, reservation, "UNCERTAIN") ||
		protector.marked != 1 || protector.completed != 0 {
		t.Fatalf("uncertain SMB effect settlement: marked=%d completed=%d", protector.marked, protector.completed)
	}
	protector = &reauthTrackingProtector{}
	response := httptest.NewRecorder()
	writeSensitiveMutationError(context.Background(), response, "identity", protector, reservation, operationErr)
	if protector.marked != 1 || protector.completed != 0 || response.Code != http.StatusServiceUnavailable {
		t.Fatalf("uncertain settlement: marked=%d completed=%d status=%d", protector.marked, protector.completed, response.Code)
	}

	protector = &reauthTrackingProtector{markErr: errs.E(errs.CodeInternal, "ledger unavailable")}
	response = httptest.NewRecorder()
	writeSensitiveMutationError(context.Background(), response, "identity", protector, reservation, operationErr)
	if protector.marked != 1 || protector.completed != 0 || !strings.Contains(response.Body.String(), "reservation could not be updated") {
		t.Fatalf("failed uncertain mark: marked=%d completed=%d status=%d body=%s", protector.marked, protector.completed, response.Code, response.Body.String())
	}
}

type reauthLedgerRow struct {
	record ReauthTicketRecord
	state  string
}

type reauthTestLedger struct {
	mu   sync.Mutex
	rows map[string]reauthLedgerRow
}

func newReauthTestLedger() *reauthTestLedger {
	return &reauthTestLedger{rows: map[string]reauthLedgerRow{}}
}

func (l *reauthTestLedger) CreateReauthTicket(_ context.Context, record ReauthTicketRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.rows[record.TicketHash]; exists {
		return errs.E(errs.CodeAlreadyExists, "test: duplicate ticket")
	}
	l.rows[record.TicketHash] = reauthLedgerRow{record: record, state: "ACTIVE"}
	return nil
}

func (l *reauthTestLedger) ReadReauthTicket(_ context.Context, ticketHash string) (ReauthTicketRecord, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.rows[ticketHash]
	if !ok {
		return ReauthTicketRecord{}, false, nil
	}
	return row.record, true, nil
}

func (l *reauthTestLedger) ReserveReauthTicket(_ context.Context, record ReauthTicketRecord, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.rows[record.TicketHash]
	if !ok || row.state != "ACTIVE" || !now.Before(row.record.ExpiresAt) ||
		row.record.PrincipalUID != record.PrincipalUID || row.record.SessionTokenHash != record.SessionTokenHash ||
		row.record.Operation != record.Operation || row.record.Target != record.Target || row.record.IntentDigest != record.IntentDigest {
		if ok && row.state == "RESERVED" {
			return errs.E(errs.CodeOperationUncertain, "test: already reserved")
		}
		return errs.E(errs.CodeUnauthorized, "test: ticket mismatch")
	}
	row.state = "RESERVED"
	l.rows[record.TicketHash] = row
	return nil
}

func (l *reauthTestLedger) CompleteReauthTicket(_ context.Context, ticketHash string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.rows[ticketHash]
	if !ok || row.state != "RESERVED" {
		return errs.E(errs.CodeOperationUncertain, "test: ticket not reserved")
	}
	row.state = "CONSUMED"
	l.rows[ticketHash] = row
	return nil
}

func (l *reauthTestLedger) MarkReauthTicketUncertain(_ context.Context, ticketHash string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.rows[ticketHash]
	if !ok {
		return errs.E(errs.CodeNotFound, "test: ticket missing")
	}
	if row.state == "UNCERTAIN" {
		return nil
	}
	if row.state != "RESERVED" {
		return errs.E(errs.CodeOperationUncertain, "test: ticket is not reserved")
	}
	row.state = "UNCERTAIN"
	l.rows[ticketHash] = row
	return nil
}

func (l *reauthTestLedger) row(ticketHash string) (reauthLedgerRow, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	row, ok := l.rows[ticketHash]
	return row, ok
}

var reauthTestNow = time.Date(2026, 10, 13, 5, 0, 0, 0, time.UTC)

func newReauthServiceForTest(t *testing.T, ledger ReauthTicketLedger, factors LoginFactorJudge, passkeys PasskeyLoginVerifier) *ReauthService {
	t.Helper()
	if factors == nil {
		factors = fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }}
	}
	if ledger == nil {
		ledger = newReauthTestLedger()
	}
	svc, err := NewReauthService(ReauthDeps{
		Ledger: ledger, Sessions: fakeTOTPSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{}, Factors: factors, Passkeys: passkeys,
		Limiter: &countingLimiter{}, TokenHash: reauthTestHash,
		Now: func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	return svc
}

func reauthTestHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func reauthRequest(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw-session-token"})
	req.RemoteAddr = "203.0.113.14:5100"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestReauthPasswordIssueBindsExactSessionOperationTargetAndIntent(t *testing.T) {
	ledger := newReauthTestLedger()
	svc := newReauthServiceForTest(t, ledger, nil, nil)
	intent := `{"role":"ADMIN"}`
	issue := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth",
		`{"operation":"identity.account.role","target":"usr-target","intent":`+intent+`,"password":"pw"}`)
	if issue.Code != http.StatusOK {
		t.Fatalf("issue = %d %s", issue.Code, issue.Body.String())
	}
	var response reauthTicketResponse
	if err := json.Unmarshal(issue.Body.Bytes(), &response); err != nil || !validOpaqueReauthToken(response.Ticket) {
		t.Fatalf("ticket response = %s, err=%v", issue.Body.String(), err)
	}
	row, ok := ledger.row(reauthTestHash(response.Ticket))
	if !ok || row.state != "ACTIVE" {
		t.Fatalf("ticket row = %+v, exists=%v; want ACTIVE", row, ok)
	}
	storedJSON, _ := json.Marshal(row.record)
	if strings.Contains(string(storedJSON), `"pw"`) || strings.Contains(string(storedJSON), `"ADMIN"`) {
		t.Fatalf("ticket ledger contains secret or request body: %s", storedJSON)
	}

	mutation := httptest.NewRequest(http.MethodPost, "/api/v1/identity/accounts/usr-target/role", nil)
	mutation.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw-session-token"})
	mutation.Header.Set(ReauthHeader, response.Ticket)
	if _, err := svc.ReserveReauth(mutation, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountState, "usr-target", []byte(intent)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("wrong operation reservation = %v, want UNAUTHORIZED", err)
	}
	if _, err := svc.ReserveReauth(mutation, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountRole, "another-user", []byte(intent)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("wrong target reservation = %v, want UNAUTHORIZED", err)
	}
	if _, err := svc.ReserveReauth(mutation, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountRole, "usr-target", []byte(`{"role":"USER"}`)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("wrong intent reservation = %v, want UNAUTHORIZED", err)
	}
	wrongSession := httptest.NewRequest(http.MethodPost, "/api/v1/identity/accounts/usr-target/role", nil)
	wrongSession.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "another-session"})
	wrongSession.Header.Set(ReauthHeader, response.Ticket)
	if _, err := svc.ReserveReauth(wrongSession, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountRole, "usr-target", []byte(intent)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("wrong session reservation = %v, want UNAUTHORIZED", err)
	}

	reservation, err := svc.ReserveReauth(mutation, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountRole, "usr-target", []byte(intent))
	if err != nil {
		t.Fatalf("exact reservation = %v", err)
	}
	if _, err := svc.ReserveReauth(mutation, SessionPrincipal{UID: "usr-1", Name: "admin"},
		ReauthOpIdentityAccountRole, "usr-target", []byte(intent)); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("replay reservation = %v, want OPERATION_UNCERTAIN", err)
	}
	if err := svc.CompleteReauth(context.Background(), reservation); err != nil {
		t.Fatalf("consume: %v", err)
	}
	row, _ = ledger.row(reauthTestHash(response.Ticket))
	if row.state != "CONSUMED" {
		t.Fatalf("settled state = %q, want CONSUMED", row.state)
	}
}

func TestReauthPreservesMFAAndHasSeparatePasskeyManagementChallenge(t *testing.T) {
	ledger := newReauthTestLedger()
	judge := fakeFactorJudge{answer: func(uid, code string) LoginFactor {
		if uid != "usr-1" {
			return FactorInvalid
		}
		if code == "654321" {
			return FactorOK
		}
		if code == "" {
			return FactorRequired
		}
		return FactorInvalid
	}}
	passkey := &fakePasskeyLogin{options: json.RawMessage(`{"publicKey":{"challenge":"management"}}`),
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin"}}
	svc := newReauthServiceForTest(t, ledger, judge, passkey)
	intent := `{"state":"DISABLED"}`
	missingFactor := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth",
		`{"operation":"identity.account.state","target":"usr-target","intent":`+intent+`,"password":"pw"}`)
	if missingFactor.Code != http.StatusUnauthorized || len(ledger.rows) != 0 {
		t.Fatalf("password without MFA = %d %s; tickets=%d", missingFactor.Code, missingFactor.Body.String(), len(ledger.rows))
	}
	// naslo-omjb:第二因子 401 的机器可读契约是 details.reason 固定词;
	// 两个取票腿(密码、passkey verify)都必须携带。
	assertSecondFactorReason(t, missingFactor)

	options := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/options",
		`{"operation":"identity.account.state","target":"usr-target","intent":`+intent+`}`)
	if options.Code != http.StatusOK || !strings.Contains(options.Body.String(), `"options":{"publicKey":{"challenge":"management"}}`) {
		t.Fatalf("management passkey options = %d %s", options.Code, options.Body.String())
	}
	var challenge reauthPasskeyOptionsResponse
	if err := json.Unmarshal(options.Body.Bytes(), &challenge); err != nil || !validOpaqueReauthToken(challenge.AttemptID) {
		t.Fatalf("management challenge = %s err=%v", options.Body.String(), err)
	}
	missingPasskeyFactor := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/verify",
		`{"attemptId":"`+challenge.AttemptID+`","credential":`+reauthPasskeyAssertion("management")+`}`)
	if missingPasskeyFactor.Code != http.StatusUnauthorized || len(ledger.rows) != 0 {
		t.Fatalf("passkey without MFA = %d %s; tickets=%d", missingPasskeyFactor.Code, missingPasskeyFactor.Body.String(), len(ledger.rows))
	}
	assertSecondFactorReason(t, missingPasskeyFactor)
	verify := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/verify",
		`{"attemptId":"`+challenge.AttemptID+`","credential":`+reauthPasskeyAssertion("management")+`,"totp":"654321"}`)
	if verify.Code != http.StatusOK {
		t.Fatalf("management passkey verify = %d %s", verify.Code, verify.Body.String())
	}
	if passkey.finishCalls != 1 {
		t.Fatalf("passkey assertion verified %d times, want once across MFA step-up", passkey.finishCalls)
	}
	if len(ledger.rows) != 1 {
		t.Fatalf("passkey ticket count = %d, want 1", len(ledger.rows))
	}
	for _, row := range ledger.rows {
		if row.record.Operation != ReauthOpIdentityAccountState || row.record.Target != "usr-target" || row.state != "ACTIVE" {
			t.Fatalf("passkey ticket binding = %+v state=%s", row.record, row.state)
		}
	}
}

func TestReauthPasskeyRejectsAssertionFromAnotherCeremony(t *testing.T) {
	ledger := newReauthTestLedger()
	passkey := &fakePasskeyLogin{options: json.RawMessage(`{"publicKey":{"challenge":"management"}}`),
		creds: PasskeyCredentials{UID: "usr-1", Name: "admin"}}
	svc := newReauthServiceForTest(t, ledger, fakeFactorJudge{}, passkey)
	options := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/options",
		`{"operation":"identity.account.state","target":"usr-target","intent":{"state":"DISABLED"}}`)
	var challenge reauthPasskeyOptionsResponse
	if err := json.Unmarshal(options.Body.Bytes(), &challenge); err != nil {
		t.Fatal(err)
	}
	verify := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/verify",
		`{"attemptId":"`+challenge.AttemptID+`","credential":`+reauthPasskeyAssertion("login-ceremony")+`}`)
	if verify.Code != http.StatusUnauthorized || passkey.finishCalls != 0 || len(ledger.rows) != 0 {
		t.Fatalf("other ceremony assertion = %d %s, finish calls=%d tickets=%d",
			verify.Code, verify.Body.String(), passkey.finishCalls, len(ledger.rows))
	}
}

func reauthPasskeyAssertion(challenge string) string {
	clientData, err := json.Marshal(map[string]string{"challenge": challenge})
	if err != nil {
		panic(err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(clientData)
	credential, err := json.Marshal(map[string]any{
		"id":       "credential",
		"response": map[string]string{"clientDataJSON": encoded},
	})
	if err != nil {
		panic(err)
	}
	return string(credential)
}

// ipKeyBlockedLimiter 只对纯 IP 键(name=="")返回封禁(naslo-pv1i1):
// 钉「passkey options 腿的纯 IP 前置门在场且先于 (name,peer) 键」——
// 修复前该腿只有 (name,peer) 键,纯 IP 攻击态不可读。
type ipKeyBlockedLimiter struct{ countingLimiter }

func (l *ipKeyBlockedLimiter) LoginRetryAfter(name string, _ string, _ time.Time) time.Duration {
	if name == "" {
		return time.Minute
	}
	return 0
}

// TestReauthPasskeyOptionsPureIPGate 钉 naslo-pv1i1:纯 IP 键封禁时,
// reauth passkey options 腿必须 503(与 handleIssue/handlePasskeyVerify
// 及 auth.go 登录族同形)。修复前:该腿无纯 IP 前置门,请求照常走
// BeginPasskeyLogin 的一次 synchronous(FULL) 写事务。
func TestReauthPasskeyOptionsPureIPGate(t *testing.T) {
	passkey := &fakePasskeyLogin{options: json.RawMessage(`{"publicKey":{"challenge":"management"}}`)}
	svc, err := NewReauthService(ReauthDeps{
		Ledger: newReauthTestLedger(), Sessions: fakeTOTPSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{}, Factors: fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Passkeys: passkey,
		Limiter:  &ipKeyBlockedLimiter{}, TokenHash: reauthTestHash,
		Now: func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	res := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth/passkey/options",
		`{"operation":"identity.account.state","target":"usr-target","intent":{"state":"DISABLED"}}`)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("passkey options under a blocked pure-IP key = %d %s, want 503", res.Code, res.Body.String())
	}
}

// reauthQuotaSessions 让配额钉测持有两个会话主体(usr-a / usr-b):
// 件1 的不变量是「主体 A 的洪泛不损主体 B」,需要两个真实主体对照。
type reauthQuotaSessions struct{}

func (reauthQuotaSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case "sess-a":
		return SessionPrincipal{UID: "usr-a", Name: "alice"}, nil
	case "sess-b":
		return SessionPrincipal{UID: "usr-b", Name: "bob"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "reauth: invalid session")
}

// reauthQuotaOptions 向 passkey options 腿投一次请求,返回应答码与
// challenge 槽位(会话 cookie 由调用方挑主体)。
func reauthQuotaOptions(t *testing.T, h http.Handler, session string) (reauthPasskeyOptionsResponse, int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/reauth/passkey/options",
		strings.NewReader(`{"operation":"identity.account.state","target":"usr-target","intent":{"state":"DISABLED"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	req.RemoteAddr = "203.0.113.14:5100"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var resp reauthPasskeyOptionsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp, rec.Code
}

// TestReauthPasskeyChallengeSlotsPerPrincipalQuota 钉 naslo-s1ynj 件1:
// 在途 passkey 管理挑战槽有按主体配额(16)。修复前:槽只有全局 1024 上限,
// 而本腿只铸挑战不失败、不积累限流键——单主体在 5 分钟 TTL 窗内可占满
// 全部槽,把其他管理员的 passkey 步升取票挤成临时拒绝(有界 DoS)。
// 不变量:
//  1. 主体 A 连铸 17 个:A 的最旧被逐出,A 仍可继续铸(配额内行为不变,
//     攻击者的洪泛变成对自己最旧挑战的自清理);
//  2. 主体 B 全程不受影响:B 可铸,B 的槽绝不被 A 的配额逐出触碰;
//  3. 配额以内一切照旧(铸 5 个留 5 个)。
func TestReauthPasskeyChallengeSlotsPerPrincipalQuota(t *testing.T) {
	passkey := &fakePasskeyLogin{options: json.RawMessage(`{"publicKey":{"challenge":"management"}}`)}
	svc, err := NewReauthService(ReauthDeps{
		Ledger: newReauthTestLedger(), Sessions: reauthQuotaSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{}, Factors: fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Passkeys: passkey,
		Limiter:  &countingLimiter{}, TokenHash: reauthTestHash,
		Now: func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	h := svc.Handler()

	// 主体 A 连铸 17 个:全部成功(逐出不拒绝服务),最旧出槽。
	aIDs := make([]string, 0, 17)
	for i := 0; i < 17; i++ {
		resp, code := reauthQuotaOptions(t, h, "sess-a")
		if code != http.StatusOK || resp.AttemptID == "" {
			t.Fatalf("mint #%d for principal A = %d %s, want a challenge (quota eviction must not refuse service)", i+1, code, resp.AttemptID)
		}
		aIDs = append(aIDs, resp.AttemptID)
	}
	if len(svc.attempts) != 16 {
		t.Fatalf("in-flight challenges after 17 mints = %d, want the per-principal quota 16", len(svc.attempts))
	}
	if _, still := svc.attempts[aIDs[0]]; still {
		t.Fatalf("principal A's oldest challenge survived the quota eviction; the flood keeps everyone else locked out")
	}
	for i := 1; i < len(aIDs); i++ {
		if _, kept := svc.attempts[aIDs[i]]; !kept {
			t.Fatalf("challenge #%d was evicted though only the oldest should go", i+1)
		}
	}

	// 第 18 铸:仍成功,新的最旧(aIDs[1])让位,槽位不增长。
	resp, code := reauthQuotaOptions(t, h, "sess-a")
	if code != http.StatusOK || resp.AttemptID == "" {
		t.Fatalf("mint #18 for principal A = %d, want a challenge", code)
	}
	if _, still := svc.attempts[aIDs[1]]; still {
		t.Fatalf("the previous oldest challenge survived the second eviction")
	}
	if _, kept := svc.attempts[resp.AttemptID]; !kept {
		t.Fatalf("the newest challenge must be in the table")
	}
	if len(svc.attempts) != 16 {
		t.Fatalf("in-flight challenges = %d, want 16 after the 18th mint", len(svc.attempts))
	}

	// 主体 B:可铸,且 A 的 16 个槽原样健在(B 从不被 A 的配额逐出)。
	respB, code := reauthQuotaOptions(t, h, "sess-b")
	if code != http.StatusOK || respB.AttemptID == "" {
		t.Fatalf("principal B mint under A's flood = %d, want a challenge (bounded DoS)", code)
	}
	if _, kept := svc.attempts[respB.AttemptID]; !kept {
		t.Fatalf("principal B's own challenge must be in the table")
	}
	for i := 2; i < len(aIDs); i++ {
		if _, kept := svc.attempts[aIDs[i]]; !kept {
			t.Fatalf("principal A challenge #%d vanished when B minted; one principal's quota must never evict another's slots", i+1)
		}
	}
	if len(svc.attempts) != 17 {
		t.Fatalf("in-flight challenges = %d, want 16 (A) + 1 (B)", len(svc.attempts))
	}

	// 配额以内行为不变:全新服务铸 5 个,5 个全在。
	fresh, err := NewReauthService(ReauthDeps{
		Ledger: newReauthTestLedger(), Sessions: reauthQuotaSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{}, Factors: fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Passkeys: passkey,
		Limiter:  &countingLimiter{}, TokenHash: reauthTestHash,
		Now: func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	within := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		resp, code := reauthQuotaOptions(t, fresh.Handler(), "sess-a")
		if code != http.StatusOK || resp.AttemptID == "" {
			t.Fatalf("quota-within mint #%d = %d, want 200", i+1, code)
		}
		within = append(within, resp.AttemptID)
	}
	if len(fresh.attempts) != 5 {
		t.Fatalf("quota-within challenges = %d, want 5 (no eviction below the quota)", len(fresh.attempts))
	}
	for _, id := range within {
		if _, kept := fresh.attempts[id]; !kept {
			t.Fatalf("a within-quota challenge was evicted")
		}
	}
}

// TestReauthVocabularyCoversCertVerbs 钉 naslo-s1ynj 件2:certs 三个写动词
// (rotate/import/rollback,词形与 §12 cert.* 审计动作词对齐)在 reauth
// 步升词表内——证书写面可取票。修复前:reauthOperations 无 cert.*,
// 取票腿 typed SCHEMA_INVALID,证书写面永远只能裸角色门。
func TestReauthVocabularyCoversCertVerbs(t *testing.T) {
	svc := newReauthServiceForTest(t, newReauthTestLedger(), nil, nil)
	for _, op := range []string{"cert.rotate", "cert.import", "cert.rollback"} {
		body := `{"operation":"` + op + `","target":"nas:tls","intent":{},"password":"pw"}`
		issue := reauthRequest(t, svc.Handler(), "/api/v1/account/reauth", body)
		if issue.Code != http.StatusOK {
			t.Fatalf("mint %s = %d %s, want a ticket", op, issue.Code, issue.Body.String())
		}
	}
}
