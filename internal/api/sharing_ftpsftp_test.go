package api

// sharing_ftpsftp_test.go — FTP/SFTP(SFTPGo)观察与账号供给面钉测(naslo-gdd):
// 会话门、未注入诚实缺席(404)、供给请求体严格解码(422)、typed 拒绝逐字
// 透传(403/404)、空集归一为 [](不落 null)、405。
//
// stub 全部本文件独立命名(sharing.go 同款纪律:不与并行改动中的既有
// 测试文件共享符号)。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const sharingFTPSFTPTestSession = "sharing-ftpsftp-session-token"

// sharingFTPSFTPStubSessions 只认本文件会话(独立命名纪律)。
type sharingFTPSFTPStubSessions struct{}

func (sharingFTPSFTPStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == sharingFTPSFTPTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "sharing-ftpsftp-test: invalid session")
}

// sharingFTPSFTPStubSurface 是 SharingFTPSFTPSurface 的可编程 stub:记录
// 调用、按需回 typed 拒绝。
type sharingFTPSFTPStubSurface struct {
	obsCalls, usersCalls, setCalls, clearCalls []string
	obsView                                    SharingFTPSFTPObservationView
	usersView                                  SharingFTPSFTPUsersView
	editView                                   SharingFTPSFTPUserEditView
	obsErr, usersErr, setErr, clearErr         error
}

func (s *sharingFTPSFTPStubSurface) Observation(_ context.Context, uid string) (SharingFTPSFTPObservationView, error) {
	s.obsCalls = append(s.obsCalls, uid)
	if s.obsErr != nil {
		return SharingFTPSFTPObservationView{}, s.obsErr
	}
	return s.obsView, nil
}

func (s *sharingFTPSFTPStubSurface) Users(_ context.Context, uid string) (SharingFTPSFTPUsersView, error) {
	s.usersCalls = append(s.usersCalls, uid)
	if s.usersErr != nil {
		return SharingFTPSFTPUsersView{}, s.usersErr
	}
	return s.usersView, nil
}

func (s *sharingFTPSFTPStubSurface) SetUser(_ context.Context, uid, username string, in SharingFTPSFTPUserSet) (SharingFTPSFTPUserEditView, error) {
	s.setCalls = append(s.setCalls, uid+"/"+username)
	if s.setErr != nil {
		return SharingFTPSFTPUserEditView{}, s.setErr
	}
	return s.editView, nil
}

func (s *sharingFTPSFTPStubSurface) ClearUser(_ context.Context, uid, username string) (SharingFTPSFTPUserEditView, error) {
	s.clearCalls = append(s.clearCalls, uid+"/"+username)
	if s.clearErr != nil {
		return SharingFTPSFTPUserEditView{}, s.clearErr
	}
	return s.editView, nil
}

func newSharingFTPSFTPServer(t *testing.T, ftpsftp SharingFTPSFTPSurface) *httptest.Server {
	t.Helper()
	svc, err := NewSharingService(SharingDeps{
		Surface: &sharingStubSurface{},
		FTPSFTP: ftpsftp,
		// 协议账号面角色门(naslo-89e3)放行:门语义在 admin_gate_test.go
		// 钉,本文件的形状/透传钉测只关心门后的面。
		FTPSFTPAuthorize: func(SessionPrincipal) error { return nil },
		// 步升守卫(naslo-ipkw7.1):本文件的形状/透传钉测以放行守卫为
		// 前提;票语义(缺票 428、结算次数)另有专测。
		FTPSFTPReauth: reauthTestProtector{},
		Sessions:      sharingFTPSFTPStubSessions{},
		Authorize:     func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

// newSharingFTPSFTPPlainServer 不注入 FTPSFTP surface(诚实缺席)。
func newSharingFTPSFTPPlainServer(t *testing.T) *httptest.Server {
	t.Helper()
	svc, err := NewSharingService(SharingDeps{
		Surface:   &sharingStubSurface{},
		Sessions:  sharingFTPSFTPStubSessions{},
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func sharingFTPSFTPDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestSharingFTPSFTPRequiresSession(t *testing.T) {
	srv := newSharingFTPSFTPServer(t, &sharingFTPSFTPStubSurface{})
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/sharing/ftpsftp/pin-a/observation"},
		{"GET", "/api/v1/sharing/ftpsftp/pin-a/users"},
		{"PUT", "/api/v1/sharing/ftpsftp/pin-a/users/alu"},
		{"DELETE", "/api/v1/sharing/ftpsftp/pin-a/users/alu"},
	} {
		resp := sharingFTPSFTPDo(t, srv, tc.method, tc.path, "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s without session = %d, want 401 (会话门先于一切)", tc.method, tc.path, resp.StatusCode)
		}
	}
}

// TestSharingFTPSFTPUnwiredAbsent:未注入 surface 的路由诚实缺席(404;
// manifest Unwired 反向钉同判——当前生产装配恒注入,本钉保机制)。
func TestSharingFTPSFTPUnwiredAbsent(t *testing.T) {
	srv := newSharingFTPSFTPPlainServer(t)
	resp := sharingFTPSFTPDo(t, srv, "GET", "/api/v1/sharing/ftpsftp/pin-a/observation", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unwired observation = %d, want 404", resp.StatusCode)
	}
}

// TestSharingFTPSFTPObservationAndUsersViews:读回路由的逐字段透传与空集
// 归一([] 不落 null);typed 拒绝逐字透传。
func TestSharingFTPSFTPObservationAndUsersViews(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{
		obsView: SharingFTPSFTPObservationView{
			InstanceUID: "pin-a", Availability: "Available",
			Config: SharingFTPSFTPL2View{Outcome: "Valid"},
			RenderedConfig: SharingFTPSFTPL3View{Outcome: "Match",
				ExpectedDigest: "d1", ObservedDigest: "d1"},
		},
		usersView: SharingFTPSFTPUsersView{InstanceUID: "pin-a",
			Users: []SharingFTPSFTPUserView{{Username: "alu", Status: "enabled", Display: "RW", Mappable: true}}},
	}
	srv := newSharingFTPSFTPServer(t, stub)
	resp := sharingFTPSFTPDo(t, srv, "GET", "/api/v1/sharing/ftpsftp/pin-a/observation", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("observation = %d, want 200", resp.StatusCode)
	}
	var obs SharingFTPSFTPObservationView
	if err := jsonx.DecodeStrict(mustReadAll(t, resp), &obs); err != nil {
		t.Fatalf("observation body: %v", err)
	}
	if obs.InstanceUID != "pin-a" || obs.Availability != "Available" || len(obs.Bindings) != 0 {
		t.Fatalf("observation = %+v (bindings must normalize to [])", obs)
	}
	resp = sharingFTPSFTPDo(t, srv, "GET", "/api/v1/sharing/ftpsftp/pin-a/users", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("users = %d, want 200", resp.StatusCode)
	}
	var users SharingFTPSFTPUsersView
	if err := jsonx.DecodeStrict(mustReadAll(t, resp), &users); err != nil {
		t.Fatalf("users body: %v", err)
	}
	if len(users.Users) != 1 || users.Users[0].Display != "RW" || users.Pending == nil {
		t.Fatalf("users view = %+v (pending must normalize to [])", users)
	}
	// typed 拒绝逐字透传(404/403 都不吞)。
	stub.usersErr = errs.E(errs.CodeNotFound, "no sftpgo instance")
	resp = sharingFTPSFTPDo(t, srv, "GET", "/api/v1/sharing/ftpsftp/pin-x/users", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("typed NOT_FOUND = %d, want 404", resp.StatusCode)
	}
	stub.obsErr = errs.E(errs.CodeInternal, "boom")
	resp = sharingFTPSFTPDo(t, srv, "GET", "/api/v1/sharing/ftpsftp/pin-a/observation", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("typed internal = %d, want 500", resp.StatusCode)
	}
}

// TestSharingFTPSFTPUserSetShape:供给请求体的形状门(严格解码/未知字段
// 422;至少一项凭据的语义在 surface,面不复制——stub 回 422 验透传)。
func TestSharingFTPSFTPUserSetShape(t *testing.T) {
	stub := &sharingFTPSFTPStubSurface{}
	srv := newSharingFTPSFTPServer(t, stub)
	// 未知字段 = 422(严格解码)。
	resp := sharingFTPSFTPDo(t, srv, "PUT", "/api/v1/sharing/ftpsftp/pin-a/users/alu", sharingFTPSFTPTestSession,
		`{"password":"p","bogus":1}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field = %d, want 422", resp.StatusCode)
	}
	// surface 的 typed 403(授权闸在 Provider 缝)逐字透传。
	stub.setErr = errs.E(errs.CodePermissionDenied, "authorization required")
	resp = sharingFTPSFTPDo(t, srv, "PUT", "/api/v1/sharing/ftpsftp/pin-a/users/alu", sharingFTPSFTPTestSession,
		`{"password":"a-long-enough-password-42"}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("typed 403 = %d, want 403", resp.StatusCode)
	}
	if len(stub.setCalls) != 1 || stub.setCalls[0] != "pin-a/alu" {
		t.Fatalf("set calls = %v, want exactly one pin-a/alu", stub.setCalls)
	}
	// DELETE 透传同判。
	stub.clearErr = errors.New("plain error")
	resp = sharingFTPSFTPDo(t, srv, "DELETE", "/api/v1/sharing/ftpsftp/pin-a/users/alu", sharingFTPSFTPTestSession, "")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("non-typed clear error = %d, want 500", resp.StatusCode)
	}
	// 405:观察路径不支持 PUT。
	resp = sharingFTPSFTPDo(t, srv, "PUT", "/api/v1/sharing/ftpsftp/pin-a/observation", sharingFTPSFTPTestSession, `{}`)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT observation = %d, want 405", resp.StatusCode)
	}
}

func mustReadAll(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	// fail loud(naslo-5omdh):读体错误不得与 EOF 同待遇——静默截断体会
	// 以解析失败或宽松断言仍绿,掩盖短体/连接掐断。
	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}
