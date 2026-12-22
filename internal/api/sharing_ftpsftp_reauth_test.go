package api

// sharing_ftpsftp_reauth_test.go — 协议账号凭据供给/撤回的步升钉测
// (naslo-ipkw7.1)。三条不变量:
//
//  1. 没有步升守卫的 FTPSFTP 面构造期拒绝——缺口在装配期暴露,不靠上线
//     后回看代码发现。
//  2. 缺票时写面在触达 Provider 之前答前置条件拒绝(票是守卫的输入,不是
//     写面自己判断的东西)。
//  3. Apply 回执的结局决定票的归宿:applied → 消费;unknown → 挂起;surface
//     报确定性拒绝 → 消费(该拒绝的契约证明零副作用)。绝不存在「写失败
//     但票还在 ACTIVE,可重放一次」或「结局不明却把票当成功消费」。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ftpsftpStepUpStub 记录守卫与写面的相对次序——「先验票后触 provider」
// 是本面的核心不变量,单看调用计数不够。
type ftpsftpStepUpStub struct {
	reserved      int
	completed     int
	marked        int
	reserveErr    error
	reserveIntent []byte
	reserveTarget string
	reserveOp     string
}

func (p *ftpsftpStepUpStub) ReserveReauth(_ *http.Request, _ SessionPrincipal, operation, target string, intent []byte) (ReauthReservation, error) {
	p.reserved++
	p.reserveOp = operation
	p.reserveTarget = target
	p.reserveIntent = intent
	if p.reserveErr != nil {
		return ReauthReservation{}, p.reserveErr
	}
	return ReauthReservation{TicketHash: strings.Repeat("a", 64)}, nil
}

func (p *ftpsftpStepUpStub) CompleteReauth(context.Context, ReauthReservation) error {
	p.completed++
	return nil
}

func (p *ftpsftpStepUpStub) MarkReauthUncertain(context.Context, ReauthReservation) error {
	p.marked++
	return nil
}

// newSharingFTPSFTPReauthServer 装配一个带可观测步升守卫的 FTPSFTP 面。
func newSharingFTPSFTPReauthServer(t *testing.T, surface SharingFTPSFTPSurface, guard ReauthProtector) http.Handler {
	t.Helper()
	svc, err := NewSharingService(SharingDeps{
		Surface:          &sharingStubSurface{},
		FTPSFTP:          surface,
		FTPSFTPAuthorize: func(SessionPrincipal) error { return nil },
		FTPSFTPReauth:    guard,
		Sessions:         sharingFTPSFTPStubSessions{},
		Authorize:        func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("sharing service: %v", err)
	}
	return svc.Handler()
}

// TestFTPSFTPFaceRequiresStepUpGuard 钉构造期 fail-closed:没有守卫的
// 凭据写面不允许存在。角色门不足以覆盖「此刻本人授权了这次变更」。
func TestFTPSFTPFaceRequiresStepUpGuard(t *testing.T) {
	_, err := NewSharingService(SharingDeps{
		Surface:          &sharingStubSurface{},
		FTPSFTP:          &sharingFTPSFTPStubSurface{},
		FTPSFTPAuthorize: func(SessionPrincipal) error { return nil },
		Sessions:         sharingFTPSFTPStubSessions{},
		Authorize:        func(SessionPrincipal) error { return nil },
	})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing step-up guard err = %v, want typed INTERNAL (fail-closed at construction)", err)
	}
	if err == nil || !strings.Contains(err.Error(), "step-up") {
		t.Fatalf("refusal must name the missing capability, got %v", err)
	}
}

// TestFTPSFTPUserSetReservesBeforeSurface:票在写面之前预订;意图覆盖实例、
// 账号与凭据材料;回执 applied 时消费一次。
func TestFTPSFTPUserSetReservesBeforeSurface(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{
		editView: SharingFTPSFTPUserEditView{
			User:  SharingFTPSFTPUserView{Username: "alu", Display: "RW", Mappable: true},
			Apply: SharingFTPSFTPApplyView{State: "applied"},
		},
	}
	guard := &ftpsftpStepUpStub{}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, `{"password":"a-long-enough-password-42"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("supply = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if guard.reserved != 1 || guard.completed != 1 || guard.marked != 0 {
		t.Fatalf("guard calls reserved=%d completed=%d marked=%d, want 1/1/0",
			guard.reserved, guard.completed, guard.marked)
	}
	if guard.reserveOp != ReauthOpFTPSFTPCredentialSupply {
		t.Fatalf("reserve operation = %q, want %q", guard.reserveOp, ReauthOpFTPSFTPCredentialSupply)
	}
	if guard.reserveTarget != "pin-a/alu" {
		t.Fatalf("reserve target = %q, want the instance/account pair", guard.reserveTarget)
	}
	// 意图投影包含实例、账号与凭据材料——票绑的是「这次具体供给」。
	for _, want := range []string{`"username":"alu"`, `"password":"a-long-enough-password-42"`, `"publicKeys":[]`} {
		if !strings.Contains(string(guard.reserveIntent), want) {
			t.Fatalf("intent %s must contain %s", guard.reserveIntent, want)
		}
	}
	if len(stub.setCalls) != 1 {
		t.Fatalf("surface set calls = %v, want exactly one", stub.setCalls)
	}
}

// TestFTPSFTPUserSetUnknownOutcomeMarksUncertain:Apply 报 unknown = 结局
// 不可观察,票必须挂起等观察;回执本身照常返回(receipt 是写面的答案,
// 调用方要拿它和 digest 才对得上),结局词如实留在 apply.state。
func TestFTPSFTPUserSetUnknownOutcomeMarksUncertain(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{
		editView: SharingFTPSFTPUserEditView{
			User:  SharingFTPSFTPUserView{Username: "alu", Display: "RW", Mappable: true},
			Apply: SharingFTPSFTPApplyView{State: "unknown"},
		},
	}
	guard := &ftpsftpStepUpStub{}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, `{"password":"a-long-enough-password-42"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown-outcome supply = %d, want 200 with the receipt (body %s)", rec.Code, rec.Body.String())
	}
	var view SharingFTPSFTPUserEditView
	if err := jsonx.DecodeStrict(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("receipt body: %v", err)
	}
	if view.Apply.State != "unknown" {
		t.Fatalf("receipt apply.state = %q, want the verbatim unknown word", view.Apply.State)
	}
	if guard.completed != 0 || guard.marked != 1 {
		t.Fatalf("guard completed=%d marked=%d, want 0/1 (an unknown outcome never consumes the ticket)",
			guard.completed, guard.marked)
	}
}

// TestFTPSFTPUserSetSurfaceRefusalConsumesTicket:surface 的确定性拒绝
// (如授权闸 403)证明零副作用,票可消费;错误逐字透传。
func TestFTPSFTPUserSetSurfaceRefusalConsumesTicket(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{setErr: errs.E(errs.CodePermissionDenied, "authorization required")}
	guard := &ftpsftpStepUpStub{}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, `{"password":"a-long-enough-password-42"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("typed surface refusal = %d, want 403", rec.Code)
	}
	if guard.reserved != 1 || guard.completed != 1 || guard.marked != 0 {
		t.Fatalf("guard reserved=%d completed=%d marked=%d, want 1/1/0 (a typed refusal with no side effect consumes the ticket)",
			guard.reserved, guard.completed, guard.marked)
	}
}

// TestFTPSFTPUserSetReserveRefusalSkipsSurface:票被拒时写面零触达——
// 守卫是前置门,不是事后装饰。
func TestFTPSFTPUserSetReserveRefusalSkipsSurface(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{}
	guard := &ftpsftpStepUpStub{reserveErr: errs.E(errs.CodePreconditionRequired,
		"reauth: a fresh operation-bound authorization is required")}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, `{"password":"a-long-enough-password-42"}`)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing ticket = %d, want 428", rec.Code)
	}
	if len(stub.setCalls) != 0 {
		t.Fatalf("surface reached %v despite the reservation refusal; the guard must run BEFORE the mutation", stub.setCalls)
	}
}

// TestFTPSFTPUserSetEmptyCredentialRefusedBeforeTicketing:两者皆空的供给
// 必然失败,不该先花一张票再做一次注定被拒的写面。
func TestFTPSFTPUserSetEmptyCredentialRefusedBeforeTicketing(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{}
	guard := &ftpsftpStepUpStub{}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, `{"password":"","publicKeys":[]}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty credential supply = %d, want 422", rec.Code)
	}
	if guard.reserved != 0 || len(stub.setCalls) != 0 {
		t.Fatalf("guard reserved=%d surface calls=%v; a structurally impossible supply must not consume a ticket",
			guard.reserved, stub.setCalls)
	}
}

// TestFTPSFTPUserClearReservesAndConsumes:撤回与供给同一敏感级,票的
// 目标同样是「实例/账号」对。
func TestFTPSFTPUserClearReservesAndConsumes(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{
		editView: SharingFTPSFTPUserEditView{
			User:  SharingFTPSFTPUserView{Username: "alu", Display: "NONE", Mappable: true},
			Apply: SharingFTPSFTPApplyView{State: "applied"},
		},
	}
	guard := &ftpsftpStepUpStub{}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	rec := sharingFTPSFTPDoHandler(t, h, http.MethodDelete, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("withdraw = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if guard.reserveOp != ReauthOpFTPSFTPCredentialWithdraw {
		t.Fatalf("reserve operation = %q, want %q", guard.reserveOp, ReauthOpFTPSFTPCredentialWithdraw)
	}
	if guard.reserveTarget != "pin-a/alu" || guard.completed != 1 {
		t.Fatalf("guard target=%q completed=%d, want pin-a/alu and one consumption", guard.reserveTarget, guard.completed)
	}
	if len(stub.clearCalls) != 1 {
		t.Fatalf("clear calls = %v, want exactly one", stub.clearCalls)
	}
}

// TestFTPSFTPUserSetBodyTicketReachesGuard:split 部署的票走请求体(代理剥
// 净 X-Naslo-*);handler 必须把它 attach 给守卫,否则生产面上这个写面永远
// 428。
func TestFTPSFTPUserSetBodyTicketReachesGuard(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{
		editView: SharingFTPSFTPUserEditView{
			User:  SharingFTPSFTPUserView{Username: "alu", Display: "RW", Mappable: true},
			Apply: SharingFTPSFTPApplyView{State: "applied"},
		},
	}
	var seen string
	guard := &ticketCapturingGuard{onReserve: func(r *http.Request) { seen = BodyReauthTicket(r) }}
	h := newSharingFTPSFTPReauthServer(t, stub, guard)

	body := `{"password":"a-long-enough-password-42","reauth":{"ticket":"` + strings.Repeat("b", 64) + `"}}`
	rec := sharingFTPSFTPDoHandler(t, h, http.MethodPut, "/api/v1/sharing/ftpsftp/pin-a/users/alu",
		sharingFTPSFTPTestSession, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("supply with body ticket = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if seen != strings.Repeat("b", 64) {
		t.Fatalf("guard saw body ticket %q, want the one carried by the request", seen)
	}
}

// ticketCapturingGuard 记录 ReserveReauth 拿到的请求(用于钉证据位接线)。
type ticketCapturingGuard struct{ onReserve func(*http.Request) }

func (g *ticketCapturingGuard) ReserveReauth(r *http.Request, _ SessionPrincipal, _, _ string, _ []byte) (ReauthReservation, error) {
	if g.onReserve != nil {
		g.onReserve(r)
	}
	return ReauthReservation{TicketHash: strings.Repeat("a", 64)}, nil
}

func (g *ticketCapturingGuard) CompleteReauth(context.Context, ReauthReservation) error { return nil }

func (g *ticketCapturingGuard) MarkReauthUncertain(context.Context, ReauthReservation) error {
	return nil
}

// sharingFTPSFTPDoHandler 是 in-process handler 的请求助手(与
// sharingFTPSFTPDo 同门同头,不经监听)。
func sharingFTPSFTPDoHandler(t *testing.T, h http.Handler, method, path, session, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
