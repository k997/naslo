package api

// certs_test.go — 证书传输面钉测：授权门（fail-closed 构造）、typed 拒绝
// 逐字透传、严格解码与预算、信任引导按 ACTIVE 身份事实组合（自签/导入/
// 缺席三形）、写应答 = 晋升后读回的状态（写后必观察的传输投影）。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type fakeCertStore struct {
	state      CertState
	inspect    int
	rotated    int
	imported   [][]byte
	rolledback string
	actors     []string // 写动词收到的 actor（§12 审计 actor 透传钉测）
	err        error    // 下一次调用返回的 typed 拒绝
}

func (f *fakeCertStore) Inspect(context.Context) (CertState, error) {
	f.inspect++
	if f.err != nil {
		return CertState{}, f.err
	}
	return f.state, nil
}

func (f *fakeCertStore) RotateSelfSigned(_ context.Context, actor string) (CertState, error) {
	f.rotated++
	f.actors = append(f.actors, actor)
	if f.err != nil {
		return CertState{}, f.err
	}
	return f.state, nil
}

func (f *fakeCertStore) Import(_ context.Context, actor string, certPEM, keyPEM []byte) (CertState, error) {
	f.imported = append(f.imported, certPEM, keyPEM)
	f.actors = append(f.actors, actor)
	if f.err != nil {
		return CertState{}, f.err
	}
	return f.state, nil
}

func (f *fakeCertStore) Rollback(_ context.Context, actor, target string) (CertState, error) {
	f.rolledback = target
	f.actors = append(f.actors, actor)
	if f.err != nil {
		return CertState{}, f.err
	}
	return f.state, nil
}

// fakeCertsSessions 是 SessionResolver 的最小假体（本文件私有）。
type fakeCertsSessions struct {
	deny bool
}

func (f *fakeCertsSessions) ResolveSession(rawToken string, now time.Time) (SessionPrincipal, error) {
	if f.deny || rawToken != "sess-ok" {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "certs: invalid session")
	}
	return SessionPrincipal{UID: "usr-alice", Name: "alice"}, nil
}

func newCertsService(t *testing.T, store *fakeCertStore, denied *bool) (*CertService, *fakeCertsSessions) {
	t.Helper()
	sessions := &fakeCertsSessions{}
	svc, err := NewCertService(CertDeps{
		Store:    store,
		Sessions: sessions,
		Authorize: func(p SessionPrincipal) error {
			if denied != nil && *denied {
				return errs.E(errs.CodePermissionDenied, "certs: requires the admin role")
			}
			return nil
		},
		// 三写动词已入步升词表(naslo-s1ynj 件2):本夹具的其他钉测只关心
		// 投影/透传形状,步升绑定由 certsStepUpStub 与真实取票面的专测钉。
		Reauth: reauthTestProtector{},
	})
	if err != nil {
		t.Fatalf("NewCertService: %v", err)
	}
	return svc, sessions
}

func certsDo(t *testing.T, svc *CertService, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

func TestNewCertServiceRequiresAllDeps(t *testing.T) {
	sessions := &fakeCertsSessions{}
	store := &fakeCertStore{}
	auth := func(SessionPrincipal) error { return nil }
	if _, err := NewCertService(CertDeps{Sessions: sessions, Authorize: auth}); err == nil {
		t.Fatalf("nil store accepted")
	}
	if _, err := NewCertService(CertDeps{Store: store, Authorize: auth}); err == nil {
		t.Fatalf("nil sessions accepted")
	}
	if _, err := NewCertService(CertDeps{Store: store, Sessions: sessions}); err == nil {
		t.Fatalf("nil authorizer accepted (fail-open)")
	}
}

func TestCertsGuardIsFailClosed(t *testing.T) {
	store := &fakeCertStore{}
	denied := true
	svc, _ := newCertsService(t, store, &denied)

	// 无会话 → 401。
	rec := certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no cookie = %d, want 401", rec.Code)
	}
	// 坏会话 → 401。
	rec = certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-wrong")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad session = %d, want 401", rec.Code)
	}
	// 会话有效但授权拒绝 → typed 403，store 不被触碰。
	rec = certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied = %d, want 403", rec.Code)
	}
	if store.inspect != 0 {
		t.Fatalf("denied request reached the store %d times", store.inspect)
	}
}

func TestCertsGetGuidanceVariants(t *testing.T) {
	// 自签 ACTIVE：引导含指纹核对、浏览器例外、不可代装、导入路径。
	store := &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:ff", SelfSigned: true, Source: "self-signed",
		NotBefore: "2026-01-01T00:00:00Z", NotAfter: "2036-01-01T00:00:00Z",
	}}}
	svc, _ := newCertsService(t, store, nil)
	rec := certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d, want 200", rec.Code)
	}
	var got struct {
		Present  bool               `json:"present"`
		Active   *CertIdentity      `json:"active"`
		Retained []CertGeneration   `json:"retained"`
		Trust    *CertTrustGuidance `json:"trust"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Present || got.Active == nil || got.Active.Fingerprint != "sha256:ff" {
		t.Fatalf("state projection wrong: %+v", got)
	}
	if got.Retained == nil {
		t.Fatalf("retained must be a JSON array, got null")
	}
	if got.Trust == nil || !got.Trust.SelfSigned || got.Trust.Fingerprint != "sha256:ff" || len(got.Trust.Steps) != 4 {
		t.Fatalf("self-signed guidance wrong: %+v", got.Trust)
	}
	joined := strings.Join(got.Trust.Steps, " ")
	for _, want := range []string{"out-of-band", "cannot install trust onto client devices", "import"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("guidance missing %q in: %s", want, joined)
		}
	}

	// 导入的 ACTIVE：引导跟随签发者，不冒充自签。Expired 由装配投影方
	// 按当下时间判定（CertIdentity 字段注释），fake 直接给出投影结果。
	store = &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:ee", SelfSigned: false, Source: "imported",
		NotBefore: "2026-01-01T00:00:00Z", NotAfter: "2020-01-01T00:00:00Z", Expired: true,
	}}}
	svc, _ = newCertsService(t, store, nil)
	rec = certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok")
	var got2 struct {
		Active *CertIdentity      `json:"active"`
		Trust  *CertTrustGuidance `json:"trust"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got2.Active == nil || !got2.Active.Expired {
		t.Fatalf("expired flag not projected: %+v", got2.Active)
	}
	if got2.Trust == nil || got2.Trust.SelfSigned || len(got2.Trust.Steps) != 2 {
		t.Fatalf("imported guidance wrong: %+v", got2.Trust)
	}

	// 缺席：present=false、active=null、诚实的一行引导（不冒充材料）。
	store = &fakeCertStore{}
	svc, _ = newCertsService(t, store, nil)
	rec = certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok")
	var got3 struct {
		Present bool               `json:"present"`
		Active  *CertIdentity      `json:"active"`
		Trust   *CertTrustGuidance `json:"trust"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got3); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got3.Present || got3.Active != nil || len(got3.Trust.Steps) != 1 {
		t.Fatalf("absent state wrong: %+v", got3)
	}
}

func TestCertsPostSelfSignedReturnsObservedState(t *testing.T) {
	store := &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:new", Source: "self-signed", SelfSigned: true,
		NotBefore: "2026-01-01T00:00:00Z", NotAfter: "2036-01-01T00:00:00Z",
	}, HasPointer: true}}
	svc, _ := newCertsService(t, store, nil)
	rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/self-signed", "", "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST self-signed = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if store.rotated != 1 {
		t.Fatalf("rotated = %d, want 1", store.rotated)
	}
	var got struct {
		Active *CertIdentity      `json:"active"`
		Trust  *CertTrustGuidance `json:"trust"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Active == nil || got.Active.Fingerprint != "sha256:new" || got.Trust == nil {
		t.Fatalf("write response must be the post-promote observation: %+v", got)
	}
}

func TestCertsImportShapeAndPassthrough(t *testing.T) {
	store := &fakeCertStore{}
	svc, _ := newCertsService(t, store, nil)

	// 未知字段 = 422（严格解码）。
	rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"a","privateKeyPem":"b","extra":1}`, "sess-ok")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field = %d, want 422", rec.Code)
	}
	// 缺字段 = 422。
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/import", `{"certificatePem":"a"}`, "sess-ok")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing field = %d, want 422", rec.Code)
	}
	// 非 JSON Content-Type = 415。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/certs/import", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	rec = httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain = %d, want 415", rec.Code)
	}
	// 超预算 = 413，报实际生效值。
	big := `{"certificatePem":"` + strings.Repeat("a", MaxCertsBodyBytes) + `","privateKeyPem":"b"}`
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/import", big, "sess-ok")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d, want 413", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "limitBytes") {
		t.Fatalf("413 should carry the effective limit: %s", rec.Body.String())
	}
	// 域 typed 拒绝逐字透传。码→状态映射是 errs 注册表的职责（CERT_*
	// 的具体映射由域包自己的钉测管；api 测试二进制不链接域包，注册表
	// 里只有 errs 默认词汇），这里用默认词汇钉透传机制：envelope 携带
	// 原码与映射状态。
	store.err = errs.E(errs.CodeSchemaInvalid, "certs: shaped refusal")
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"cert","privateKeyPem":"key"}`, "sess-ok")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
		t.Fatalf("typed passthrough = %d %s", rec.Code, rec.Body.String())
	}
	// 非 typed 失败折叠为 INTERNAL 信封，不回显原始 err 文本。
	store.err = errors.New("raw driver failure text")
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"cert","privateKeyPem":"key"}`, "sess-ok")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "raw driver failure text") {
		t.Fatalf("non-typed passthrough = %d %s", rec.Code, rec.Body.String())
	}
	// 成功路径：材料原样进入域（此前透传用例也会触到 store，取最后一对）。
	store.err = nil
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"CERT","privateKeyPem":"KEY"}`, "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("import = %d, want 200", rec.Code)
	}
	n := len(store.imported)
	if n < 2 || string(store.imported[n-2]) != "CERT" || string(store.imported[n-1]) != "KEY" {
		t.Fatalf("store received %v", store.imported)
	}
}

func TestCertsRollbackShapeAndPassthrough(t *testing.T) {
	store := &fakeCertStore{}
	svc, _ := newCertsService(t, store, nil)

	rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/rollback", `{"target":""}`, "sess-ok")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty target = %d, want 422", rec.Code)
	}
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/rollback", `{"target":"gen-abc"}`, "sess-ok")
	if rec.Code != http.StatusOK || store.rolledback != "gen-abc" {
		t.Fatalf("rollback = %d target=%q", rec.Code, store.rolledback)
	}
	// 未知目标（域 NOT_FOUND）逐字透传。
	store.err = errs.E(errs.CodeNotFound, "certs: rollback target is not a retained generation of this instance")
	rec = certsDo(t, svc, http.MethodPost, "/api/v1/certs/rollback", `{"target":"gen-xyz"}`, "sess-ok")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("not-found passthrough = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCertsUnhandledMethodIs405(t *testing.T) {
	store := &fakeCertStore{}
	svc, _ := newCertsService(t, store, nil)
	rec := certsDo(t, svc, http.MethodDelete, "/api/v1/certs", "", "sess-ok")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE = %d, want 405", rec.Code)
	}
}

// 应答不回显私钥材料：导入的 privateKeyPem 永不出现在任何应答里
// （错误文本是第二数据通道，identity-security.md §5 同纪律）。
func TestCertsImportNeverEchoesKeyMaterial(t *testing.T) {
	store := &fakeCertStore{}
	svc, _ := newCertsService(t, store, nil)
	store.err = errors.New("raw non-typed failure leaks nothing structured")
	rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"CERT","privateKeyPem":"SECRET-KEY-BYTES"}`, "sess-ok")
	if strings.Contains(rec.Body.String(), "SECRET-KEY-BYTES") {
		t.Fatalf("key material echoed in response: %s", rec.Body.String())
	}
}

// §12 cert.* 审计的 actor 透传（naslo-i7ou.5）：三个写动词必须把会话
// 主体 UID 原样带给消费者小接口（装配层据此落审计行的 actor）。拒绝
// 路径不触 store、无 actor 可透。
func TestCertsWriteVerbsPassSessionActorToStore(t *testing.T) {
	store := &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:aa", Source: "self-signed", SelfSigned: true,
	}}}
	svc, _ := newCertsService(t, store, nil)
	if rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/self-signed", "", "sess-ok"); rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"CERT","privateKeyPem":"KEY"}`, "sess-ok"); rec.Code != http.StatusOK {
		t.Fatalf("import = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := certsDo(t, svc, http.MethodPost, "/api/v1/certs/rollback", `{"target":"initial"}`, "sess-ok"); rec.Code != http.StatusOK {
		t.Fatalf("rollback = %d: %s", rec.Code, rec.Body.String())
	}
	if len(store.actors) != 3 {
		t.Fatalf("store saw %d actor carriers, want 3", len(store.actors))
	}
	for i, actor := range store.actors {
		if actor != "usr-alice" {
			t.Fatalf("verb %d actor = %q, want the session principal uid", i, actor)
		}
	}
}

// certsStepUpSessions 让取票面(ReauthService)与证书面看到同一会话主体:
// 票的会话绑定腿在 mint 与 reserve 两侧必须对得上。
type certsStepUpSessions struct{}

func (certsStepUpSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken != "sess-ok" {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "certs: invalid session")
	}
	return SessionPrincipal{UID: "usr-1", Name: "admin"}, nil
}

// certsStepUpStub 是三写动词守卫的可编程假体(本面私有副本,不与并行改动
// 文件共享非导出符号);记录守卫与写面的相对次序与绑定输入。
type certsStepUpStub struct {
	reserveErr    error
	reserved      int
	completed     int
	marked        int
	reserveOp     string
	reserveTarget string
	reserveIntent []byte
}

func (p *certsStepUpStub) ReserveReauth(_ *http.Request, _ SessionPrincipal, operation, target string, intent []byte) (ReauthReservation, error) {
	p.reserved++
	p.reserveOp, p.reserveTarget = operation, target
	p.reserveIntent = append([]byte(nil), intent...)
	if p.reserveErr != nil {
		return ReauthReservation{}, p.reserveErr
	}
	return ReauthReservation{TicketHash: strings.Repeat("a", 64)}, nil
}

func (p *certsStepUpStub) CompleteReauth(context.Context, ReauthReservation) error {
	p.completed++
	return nil
}

func (p *certsStepUpStub) MarkReauthUncertain(context.Context, ReauthReservation) error {
	p.marked++
	return nil
}

func newCertsServiceWithGuard(t *testing.T, store *fakeCertStore, guard ReauthProtector) *CertService {
	t.Helper()
	svc, err := NewCertService(CertDeps{
		Store: store, Sessions: certsStepUpSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
		Reauth:    guard,
	})
	if err != nil {
		t.Fatalf("NewCertService: %v", err)
	}
	return svc
}

// certsReauthMint 走真实取票面为证书动词铸一枚票(会话 cookie 与证书面
// 同一假体,authorization 门放行,factors 判无第二因子)。
func certsReauthMint(t *testing.T, reauth *ReauthService, body string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/reauth", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "sess-ok"})
	req.RemoteAddr = "203.0.113.14:5100"
	rec := httptest.NewRecorder()
	reauth.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth mint = %d %s", rec.Code, rec.Body.String())
	}
	var resp reauthTicketResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Ticket == "" {
		t.Fatalf("reauth mint response = %s err=%v", rec.Body.String(), err)
	}
	return resp.Ticket
}

func certsDoWithTicket(t *testing.T, svc *CertService, method, path, body, session, ticket string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set(ReauthHeader, ticket)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

// TestCertsMutationsRequireReauthTicket 钉 naslo-s1ynj 件2:三个证书写动词
// 是敏感变更面——无票请求在触达 store 之前 typed 428(票是守卫的输入);
// 读面不受步升守卫影响。
func TestCertsMutationsRequireReauthTicket(t *testing.T) {
	store := &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:aa", SelfSigned: true, Source: "self-signed",
	}}}
	guard := &certsStepUpStub{reserveErr: errs.E(errs.CodePreconditionRequired,
		"reauth: a fresh operation-bound authorization is required")}
	svc := newCertsServiceWithGuard(t, store, guard)

	for _, tc := range []struct{ name, method, path, body string }{
		{"rotate", http.MethodPost, "/api/v1/certs/self-signed", ""},
		{"import", http.MethodPost, "/api/v1/certs/import", `{"certificatePem":"CERT","privateKeyPem":"KEY"}`},
		{"rollback", http.MethodPost, "/api/v1/certs/rollback", `{"target":"initial"}`},
	} {
		rec := certsDoWithTicket(t, svc, tc.method, tc.path, tc.body, "sess-ok", "")
		if rec.Code != http.StatusPreconditionRequired {
			t.Fatalf("%s without a ticket = %d %s, want typed 428", tc.name, rec.Code, rec.Body.String())
		}
	}
	if store.rotated != 0 || len(store.imported) != 0 || store.rolledback != "" {
		t.Fatalf("store reached without a ticket: rotated=%d imported=%d rolledback=%q; the guard must run BEFORE the mutation",
			store.rotated, len(store.imported), store.rolledback)
	}
	if guard.reserved != 3 {
		t.Fatalf("guard reserved = %d, want one consult per write verb", guard.reserved)
	}
	// 读面照常:GET 不消耗票也不要求票。
	if rec := certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok"); rec.Code != http.StatusOK {
		t.Fatalf("GET with a refusing guard = %d, want 200 (reads are not step-up faces)", rec.Code)
	}
}

// TestCertsMutationsBindExactReauthTicket 钉 naslo-s1ynj 件2 的绑定形状:
// 带正确票三动词照常(票被消费);操作词/目标/意图不匹配的票 typed 拒绝,
// store 零触达;消费过的票重放无效。
func TestCertsMutationsBindExactReauthTicket(t *testing.T) {
	ledger := newReauthTestLedger()
	reauth, err := NewReauthService(ReauthDeps{
		Ledger: ledger, Sessions: certsStepUpSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{},
		Factors:   fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Limiter:   &countingLimiter{}, TokenHash: reauthTestHash,
		Now: func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	store := &fakeCertStore{state: CertState{Present: true, Active: &CertIdentity{
		Fingerprint: "sha256:aa", SelfSigned: true, Source: "self-signed",
	}}}
	svc := newCertsServiceWithGuard(t, store, reauth)

	// rotate:无体动词意图恒 {}(与管理动词 invalidate 同形)。
	rotateTicket := certsReauthMint(t, reauth, `{"operation":"cert.rotate","target":"nas:tls","intent":{},"password":"pw"}`)
	if rec := certsDoWithTicket(t, svc, http.MethodPost, "/api/v1/certs/self-signed", "", "sess-ok", rotateTicket); rec.Code != http.StatusOK {
		t.Fatalf("rotate with ticket = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if store.rotated != 1 {
		t.Fatalf("rotated = %d, want 1", store.rotated)
	}

	// import:意图绑定完整请求体(材料本身;台账只落 HMAC 摘要,不落 PEM)。
	importTicket := certsReauthMint(t, reauth, `{"operation":"cert.import","target":"nas:tls","intent":{"certificatePem":"CERT","privateKeyPem":"KEY"},"password":"pw"}`)
	if rec := certsDoWithTicket(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"CERT","privateKeyPem":"KEY"}`, "sess-ok", importTicket); rec.Code != http.StatusOK {
		t.Fatalf("import with ticket = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if n := len(store.imported); n == 0 || string(store.imported[n-2]) != "CERT" || string(store.imported[n-1]) != "KEY" {
		t.Fatalf("store received %v", store.imported)
	}

	// rollback:意图绑定目标代际词。
	rollbackTicket := certsReauthMint(t, reauth, `{"operation":"cert.rollback","target":"nas:tls","intent":{"target":"initial"},"password":"pw"}`)
	if rec := certsDoWithTicket(t, svc, http.MethodPost, "/api/v1/certs/rollback", `{"target":"initial"}`, "sess-ok", rollbackTicket); rec.Code != http.StatusOK {
		t.Fatalf("rollback with ticket = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if store.rolledback != "initial" {
		t.Fatalf("rollback target = %q, want initial", store.rolledback)
	}

	// 错动词的票:rotate 票不能投 import(六字段绑定腿逐票核)。
	wrongTicket := certsReauthMint(t, reauth, `{"operation":"cert.rotate","target":"nas:tls","intent":{},"password":"pw"}`)
	before := len(store.imported)
	if rec := certsDoWithTicket(t, svc, http.MethodPost, "/api/v1/certs/import",
		`{"certificatePem":"CERT","privateKeyPem":"KEY"}`, "sess-ok", wrongTicket); rec.Code != http.StatusUnauthorized {
		t.Fatalf("rotate ticket on import = %d %s, want typed 401", rec.Code, rec.Body.String())
	}
	if len(store.imported) != before {
		t.Fatalf("store reached with a mismatched ticket")
	}

	// 消费过的票重放:一次授权一次变更。
	if rec := certsDoWithTicket(t, svc, http.MethodPost, "/api/v1/certs/self-signed", "", "sess-ok", rotateTicket); rec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed ticket = %d %s, want typed 401", rec.Code, rec.Body.String())
	}
	if store.rotated != 1 {
		t.Fatalf("replay reached the store: rotated=%d", store.rotated)
	}
}

// TestCertsNilGuardRefusesWriteVerbs 钉 naslo-s1ynj 件2 的缺席守卫形状:
// 装配未接线步升守卫时三写动词 typed 拒绝(能力不完整按组合关闭,绝不
// 退回「仅角色门」继续跑);GET 读面不受影响。
func TestCertsNilGuardRefusesWriteVerbs(t *testing.T) {
	store := &fakeCertStore{}
	svc, err := NewCertService(CertDeps{
		Store: store, Sessions: certsStepUpSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewCertService without a guard: %v", err)
	}
	for _, tc := range []struct{ name, method, path, body string }{
		{"rotate", http.MethodPost, "/api/v1/certs/self-signed", ""},
		{"import", http.MethodPost, "/api/v1/certs/import", `{"certificatePem":"CERT","privateKeyPem":"KEY"}`},
		{"rollback", http.MethodPost, "/api/v1/certs/rollback", `{"target":"initial"}`},
	} {
		rec := certsDo(t, svc, tc.method, tc.path, tc.body, "sess-ok")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s with a nil guard = %d %s, want typed INTERNAL refusal", tc.name, rec.Code, rec.Body.String())
		}
	}
	if store.rotated != 0 || len(store.imported) != 0 || store.rolledback != "" {
		t.Fatalf("store reached with a nil guard")
	}
	if rec := certsDo(t, svc, http.MethodGet, "/api/v1/certs", "", "sess-ok"); rec.Code != http.StatusOK {
		t.Fatalf("GET with a nil guard = %d, want 200", rec.Code)
	}
}
