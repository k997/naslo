package api

// selftest_test.go — 自检传输面钉测(naslo-uty.8):构造 fail-closed、
// 会话/授权门次序、方法语义、严格解码、typed 拒绝逐字透传(三态的
// wire 码)、日程 CRUD 的形状拒绝。域语义有自己的一组
// (internal/domain/system/selftest_test.go),这里不重写;Surface 用
// 本文件私有假体,不依赖环境真有磁盘或 smartctl。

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
	// 副作用 import(仅测试二进制):HOST_COMMAND_FAILED 的固定 502
	// 映射声明在 domain/system 的 init(errs 词汇的 Declare/Define 单点
	// 在域);不引入它,透传断言会掉进未知码的 500 兜底。生产面由 nasd
	// 装配自然引入,errs.Validate 启动兜底。
	_ "naslo/internal/domain/system"
)

// selftestRequireCode 是信封断言的本文件私有副本(与 cmd/nasd 同形状,
// 不跨包共享测试符号)。
func selftestRequireCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	if env.Error.Code != code {
		t.Fatalf("error code = %q, want %q", env.Error.Code, code)
	}
}

// fakeSelftestSurface 是 SelftestSurface 的最小假体:记录调用并回放
// 预置应答/typed 拒绝。
type fakeSelftestSurface struct {
	devices   []SelftestDeviceView
	run       SelftestRunView
	entry     SelftestLogView
	schedules []SelftestScheduleView
	added     int
	deleted   string
	err       error // 下一次动词调用返回的 typed 拒绝
	calls     []string
}

func (f *fakeSelftestSurface) Devices(context.Context) ([]SelftestDeviceView, error) {
	f.calls = append(f.calls, "devices")
	if f.err != nil {
		return nil, f.err
	}
	return f.devices, nil
}

func (f *fakeSelftestSurface) Trigger(_ context.Context, device, kind string) (SelftestRunView, error) {
	f.calls = append(f.calls, "trigger:"+device+":"+kind)
	if f.err != nil {
		return SelftestRunView{}, f.err
	}
	return f.run, nil
}

func (f *fakeSelftestSurface) Results(_ context.Context, device string) (SelftestLogView, error) {
	f.calls = append(f.calls, "results:"+device)
	if f.err != nil {
		return SelftestLogView{}, f.err
	}
	return f.entry, nil
}

func (f *fakeSelftestSurface) ListSchedules(context.Context) ([]SelftestScheduleView, error) {
	f.calls = append(f.calls, "list")
	if f.err != nil {
		return nil, f.err
	}
	return f.schedules, nil
}

func (f *fakeSelftestSurface) AddSchedule(_ context.Context, name, dailyAtUTC string) (SelftestScheduleView, error) {
	f.calls = append(f.calls, "add:"+name+":"+dailyAtUTC)
	f.added++
	if f.err != nil {
		return SelftestScheduleView{}, f.err
	}
	return SelftestScheduleView{ID: "mt-new", Name: name, DailyAtUTC: dailyAtUTC}, nil
}

func (f *fakeSelftestSurface) DeleteSchedule(_ context.Context, id string) error {
	f.calls = append(f.calls, "delete:"+id)
	if f.err != nil {
		return f.err
	}
	f.deleted = id
	return nil
}

// fakeSelftestSessions 是 SessionResolver 的最小假体(本文件私有)。
type fakeSelftestSessions struct {
	deny bool
}

func (f *fakeSelftestSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if f.deny || rawToken != "sess-ok" {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "selftest: invalid session")
	}
	return SessionPrincipal{UID: "usr-alice", Name: "alice"}, nil
}

func newSelftestService(t *testing.T, surface *fakeSelftestSurface, denied *bool) (*SelftestService, *fakeSelftestSessions) {
	t.Helper()
	sessions := &fakeSelftestSessions{}
	svc, err := NewSelftestService(SelftestDeps{
		Surface:  surface,
		Sessions: sessions,
		Authorize: func(_ context.Context, _ SessionPrincipal) error {
			if denied != nil && *denied {
				return errs.E(errs.CodePermissionDenied, "selftest: requires the admin role")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewSelftestService: %v", err)
	}
	return svc, sessions
}

func selftestDo(t *testing.T, svc *SelftestService, method, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

func TestNewSelftestServiceRequiresAllDeps(t *testing.T) {
	sessions := &fakeSelftestSessions{}
	surface := &fakeSelftestSurface{}
	auth := func(context.Context, SessionPrincipal) error { return nil }
	if _, err := NewSelftestService(SelftestDeps{Sessions: sessions, Authorize: auth}); err == nil {
		t.Fatalf("nil surface accepted")
	}
	if _, err := NewSelftestService(SelftestDeps{Surface: surface, Authorize: auth}); err == nil {
		t.Fatalf("nil sessions accepted")
	}
	if _, err := NewSelftestService(SelftestDeps{Surface: surface, Sessions: sessions}); err == nil {
		t.Fatalf("nil authorizer accepted (fail-open)")
	}
}

// TestSelftestGuardOrdering 钉门次序:全端点统一 admin 门(naslo-ptcm A
// 提门:读面是宿主硬件枚举)——会话门先于一切;授权门放行时读照常到达
// 域面;写腿授权拒绝 typed 透传,surface 不被触达。
func TestSelftestGuardOrdering(t *testing.T) {
	surface := &fakeSelftestSurface{}
	svc, _ := newSelftestService(t, surface, nil)

	// 无会话:读与写都 401(会话门先于一切;路由在场的反证是 404)。
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/system/selftest/devices", ""},
		{http.MethodPost, "/api/v1/system/selftest/trigger", `{"device":"/dev/sda","kind":"short"}`},
	} {
		rec := selftestDo(t, svc, tc.method, tc.path, tc.body, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: status = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	// 读:会话 + 授权门放行即达(naslo-ptcm A:角色语义归授权门,提门
	// 后的读面钉测在 admin_gate_test.go TestTptcmSelftestReadFaceAdminGate)。
	rec := selftestDo(t, svc, http.MethodGet, "/api/v1/system/selftest/devices", "", "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("read with session: status = %d, body %s", rec.Code, rec.Body.String())
	}

	// 写:授权拒绝 → typed 透传(403),surface 不被触达。
	denied := true
	svc2, _ := newSelftestService(t, surface, &denied)
	before := len(surface.calls)
	rec = selftestDo(t, svc2, http.MethodPost, "/api/v1/system/selftest/trigger",
		`{"device":"/dev/sda","kind":"short"}`, "sess-ok")
	selftestRequireCode(t, rec, http.StatusForbidden, errs.CodePermissionDenied)
	if len(surface.calls) != before {
		t.Fatalf("denied write reached the surface")
	}
}

func TestSelftestRoutesAndMethods(t *testing.T) {
	surface := &fakeSelftestSurface{}
	svc, _ := newSelftestService(t, surface, nil)
	// 未注册方法一律 405(方法语义归面内 mux)。
	rec := selftestDo(t, svc, http.MethodDelete, "/api/v1/system/selftest/devices", "", "sess-ok")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE devices: status = %d, want 405", rec.Code)
	}
	rec = selftestDo(t, svc, http.MethodGet, "/api/v1/system/selftest/trigger", "", "sess-ok")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET trigger: status = %d, want 405", rec.Code)
	}
}

func TestSelftestTriggerWire(t *testing.T) {
	surface := &fakeSelftestSurface{
		run: SelftestRunView{
			Device: "/dev/sda", Kind: "short", ExitCode: 0, Output: "Testing has begun.",
			Readback:   &SelftestLogView{Device: "/dev/sda", Output: "log", ObservedAt: "2026-10-06T00:00:00Z"},
			ObservedAt: "2026-10-06T00:00:00Z",
		},
	}
	svc, _ := newSelftestService(t, surface, nil)

	rec := selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/trigger",
		`{"device":"/dev/sda","kind":"short"}`, "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("trigger: status = %d, body %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(surface.calls, ","); got != "trigger:/dev/sda:short" {
		t.Fatalf("surface calls = %q", got)
	}

	// 严格解码:unknown field 422。
	rec = selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/trigger",
		`{"device":"/dev/sda","kind":"short","force":true}`, "sess-ok")
	selftestRequireCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)

	// 设备形状:空/控制字符 422,域词汇("-x" 走私、kind 词)单点在域。
	rec = selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/trigger",
		`{"device":"","kind":"short"}`, "sess-ok")
	selftestRequireCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)
}

// TestSelftestTypedRefusalsPassThrough 钉三态的 wire 词汇:确定性拒绝
// 502 / 结果不明 503 / 能力缺席 422,逐字透传。
func TestSelftestTypedRefusalsPassThrough(t *testing.T) {
	for _, tc := range []struct {
		code   errs.Code
		status int
	}{
		{errs.Code("HOST_COMMAND_FAILED"), http.StatusBadGateway},
		{errs.CodeOperationUncertain, http.StatusServiceUnavailable},
		{errs.CodeUnsupported, http.StatusUnprocessableEntity},
	} {
		surface := &fakeSelftestSurface{err: errs.E(tc.code, "refused")}
		svc, _ := newSelftestService(t, surface, nil)
		rec := selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/trigger",
			`{"device":"/dev/sda","kind":"short"}`, "sess-ok")
		selftestRequireCode(t, rec, tc.status, tc.code)
	}
}

func TestSelftestLogAndDevicesWire(t *testing.T) {
	surface := &fakeSelftestSurface{
		entry: SelftestLogView{Device: "/dev/sda", Output: "log", ExitCode: 0, ObservedAt: "2026-10-06T00:00:00Z"},
	}
	svc, _ := newSelftestService(t, surface, nil)

	rec := selftestDo(t, svc, http.MethodGet,
		"/api/v1/system/selftest/log?device=%2Fdev%2Fsda", "", "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("log: status = %d, body %s", rec.Code, rec.Body.String())
	}

	// 缺 device 参数 422。
	rec = selftestDo(t, svc, http.MethodGet, "/api/v1/system/selftest/log", "", "sess-ok")
	selftestRequireCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)

	// 空 devices 投影成 [],不是 null。
	rec = selftestDo(t, svc, http.MethodGet, "/api/v1/system/selftest/devices", "", "sess-ok")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"devices":null`) {
		t.Fatalf("devices = %d %s, want []", rec.Code, rec.Body.String())
	}
}

func TestSelftestSchedulesWire(t *testing.T) {
	surface := &fakeSelftestSurface{err: errors.New("unused")}
	surface.err = nil
	svc, _ := newSelftestService(t, surface, nil)

	// 登记:必填 name/dailyAtUtc。
	rec := selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/schedules",
		`{"name":"nightly","dailyAtUtc":"04:30"}`, "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("add schedule: status = %d, body %s", rec.Code, rec.Body.String())
	}
	rec = selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/schedules",
		`{"name":"nightly"}`, "sess-ok")
	selftestRequireCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)
	rec = selftestDo(t, svc, http.MethodPost, "/api/v1/system/selftest/schedules",
		`{"name":"","dailyAtUtc":"04:30"}`, "sess-ok")
	selftestRequireCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)

	// 列表:空投影 []。
	rec = selftestDo(t, svc, http.MethodGet, "/api/v1/system/selftest/schedules", "", "sess-ok")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"schedules":null`) {
		t.Fatalf("schedules = %d %s, want []", rec.Code, rec.Body.String())
	}

	// 注销:未知 id 的 typed 404 逐字透传。
	surface.err = errs.E(errs.CodeNotFound, "selftest: schedule not found")
	rec = selftestDo(t, svc, http.MethodDelete, "/api/v1/system/selftest/schedules/mt-unknown", "", "sess-ok")
	selftestRequireCode(t, rec, http.StatusNotFound, errs.CodeNotFound)
	surface.err = nil
	rec = selftestDo(t, svc, http.MethodDelete, "/api/v1/system/selftest/schedules/mt-new", "", "sess-ok")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete schedule: status = %d, body %s", rec.Code, rec.Body.String())
	}
}
