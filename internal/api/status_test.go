package api

// status_test.go — 状态读面钉测(naslo-0t4.2):会话门、三态投影
// (新鲜 200 / 未知观察 409 OBSERVATION_STALE / 观察失败逐字)、缺席词汇
// 原样呈现(不折叠零值)、方法白名单与构造期 fail-closed。
//
// stub 全部本文件独立命名(bundle.go 同款纪律:不与并行改动中的既有
// 测试文件共享符号)。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const statusTestSession = "status-session-token"

// statusStubSessions 只认 statusTestSession。
type statusStubSessions struct{}

func (statusStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == statusTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "status-test: invalid session")
}

// statusStubReader 是 StatusReader 的三态 stub:按 failWith/known 投影。
type statusStubReader struct {
	view     StatusView
	known    bool
	failWith error
}

func (r *statusStubReader) ReadStatus(context.Context) (StatusView, bool, error) {
	if r.failWith != nil {
		return StatusView{}, false, r.failWith
	}
	return r.view, r.known, nil
}

// statusStubHistory 是 StatusHistoryReader 的 stub:按 samples/failWith 投影。
type statusStubHistory struct {
	samples  []StatusSampleView
	failWith error
}

func (h *statusStubHistory) ReadHistory(context.Context) (StatusHistoryView, error) {
	if h.failWith != nil {
		return StatusHistoryView{}, h.failWith
	}
	return StatusHistoryView{Samples: h.samples}, nil
}

func statusFixedView() StatusView {
	cpu := 12.5
	return StatusView{
		CollectedAt: jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)),
		CPUPercent:  &cpu,
		Mem:         &MemView{TotalBytes: 1000, AvailableBytes: 250, UsedBytes: 750},
		Temps: []TempView{
			{Name: "thermal_zone0", Type: "x86_pkg_temp", Celsius: 45.5},
		},
		UPS: &UpsView{
			Condition: "ON_BATTERY", OnBattery: true, UpsName: "ups-1",
		},
		Notes: []string{"cpu: first sample, no baseline yet"},
	}
}

func newStatusServer(t *testing.T, reader StatusReader) *httptest.Server {
	t.Helper()
	svc, err := NewStatusService(StatusDeps{Reader: reader, History: &statusStubHistory{}, Sessions: statusStubSessions{}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func statusGet(t *testing.T, srv *httptest.Server, session string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if session != "" {
		req.Header.Set("Cookie", SessionCookieName+"="+session)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestStatusRequiresSession pins the guard: no cookie and an invalid session
// both answer 401 in the standard envelope; the invalid session's typed
// refusal flows verbatim from the resolver.
func TestStatusRequiresSession(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{view: statusFixedView(), known: true})

	resp := statusGet(t, srv, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeUnauthorized {
		t.Fatalf("code = %q, want UNAUTHORIZED", env.Error.Code)
	}

	resp2 := statusGet(t, srv, "not-a-session")
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid-session status = %d, want 401", resp2.StatusCode)
	}
	var env2 struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&env2); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env2.Error.Code != errs.CodeUnauthorized || env2.Error.Message != "status-test: invalid session" {
		t.Fatalf("resolver refusal not verbatim: %+v", env2.Error)
	}
}

// TestStatusFreshViewShape pins the fresh leg: 200 and the projection is the
// domain's absence vocabulary verbatim (nil axes omitted, temps a JSON array,
// UPS condition verbatim, notes carried).
func TestStatusFreshViewShape(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{view: statusFixedView(), known: true})

	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var got StatusView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("body not a StatusView: %v", err)
	}
	if got.CollectedAt != "2026-10-05T08:00:00.000000000Z" {
		t.Fatalf("collectedAt = %q, want the fixed stamp (jsonx.TimeLayout)", got.CollectedAt)
	}
	if got.CPUPercent == nil || *got.CPUPercent != 12.5 {
		t.Fatalf("cpuPercent = %+v, want 12.5", got.CPUPercent)
	}
	if got.Mem == nil || got.Mem.TotalBytes != 1000 || got.Mem.UsedBytes != 750 {
		t.Fatalf("mem = %+v, want {1000 250 750}", got.Mem)
	}
	if len(got.Temps) != 1 || got.Temps[0].Name != "thermal_zone0" || got.Temps[0].Celsius != 45.5 {
		t.Fatalf("temps = %+v, want one x86_pkg_temp reading", got.Temps)
	}
	if got.UPS == nil || got.UPS.Condition != "ON_BATTERY" || !got.UPS.OnBattery || got.UPS.UpsName != "ups-1" {
		t.Fatalf("ups = %+v, want ON_BATTERY/ups-1", got.UPS)
	}
	if len(got.Notes) != 1 || got.Notes[0] != "cpu: first sample, no baseline yet" {
		t.Fatalf("notes = %+v, want the domain note verbatim", got.Notes)
	}
}

// TestStatusAbsentAxesStayAbsent pins the absence vocabulary: nil CPU/mem/UPS
// render omitted and an empty temps slice renders [] — never null, never a
// zero-value reading dressed up as health.
func TestStatusAbsentAxesStayAbsent(t *testing.T) {
	view := StatusView{CollectedAt: jsonx.FormatTime(time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC))}
	srv := newStatusServer(t, &statusStubReader{view: view, known: true})

	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	for _, key := range []string{"cpuPercent", "mem", "ups", "notes"} {
		if _, present := raw[key]; present {
			t.Fatalf("absent axis %q must be omitted, got %v", key, raw[key])
		}
	}
	temps, ok := raw["temps"].([]any)
	if !ok || len(temps) != 0 {
		t.Fatalf("temps = %v, want []", raw["temps"])
	}
	disks, ok := raw["disks"].([]any)
	if !ok || len(disks) != 0 {
		t.Fatalf("disks = %v, want [] (observation gap is an empty set, never null)", raw["disks"])
	}
}

// TestStatusUnknownObservationIsTyped pins the Unknown leg: ok=false answers
// 409 OBSERVATION_STALE (未知观察单独表达,§12) — never a zero-value 200.
func TestStatusUnknownObservationIsTyped(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{known: false})

	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeObservationStale {
		t.Fatalf("code = %q, want OBSERVATION_STALE", env.Error.Code)
	}
}

// TestStatusObserverErrorFlowsVerbatim pins the failure leg: a typed error
// from the reader reaches the wire unmangled (TIMEOUT → 504 envelope).
func TestStatusObserverErrorFlowsVerbatim(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{
		failWith: errs.E(errs.CodeTimeout, "status-test: observation attempt timed out"),
	})

	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	if resp.StatusCode != errs.CodeTimeout.HTTPStatus() {
		t.Fatalf("status = %d, want %d", resp.StatusCode, errs.CodeTimeout.HTTPStatus())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeTimeout {
		t.Fatalf("code = %q, want TIMEOUT verbatim", env.Error.Code)
	}
}

// TestStatusMethodNotAllowed pins GET-only (Go mux answers 405 for every
// registered path's wrong method).
func TestStatusMethodNotAllowed(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{known: true})

	resp, err := http.Post(srv.URL+"/api/v1/status", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/status = %d, want 405", resp.StatusCode)
	}
}

// TestNewStatusServiceRequiresDeps pins construction fail-closed.
func TestNewStatusServiceRequiresDeps(t *testing.T) {
	if _, err := NewStatusService(StatusDeps{Sessions: statusStubSessions{}}); err == nil {
		t.Fatal("nil reader must refuse at construction")
	}
	if _, err := NewStatusService(StatusDeps{Reader: &statusStubReader{}}); err == nil {
		t.Fatal("nil sessions must refuse at construction")
	}
	if _, err := NewStatusService(StatusDeps{Reader: &statusStubReader{}, Sessions: statusStubSessions{}}); err == nil {
		t.Fatal("nil history must refuse at construction")
	}
	// 未分类错误经管道折叠成稳定 INTERNAL,绝不泄露底层错误(与既有面
	// 同款纪律;在 reader 失败腿上钉一次)。
	srv := newStatusServer(t, &statusStubReader{failWith: errors.New("raw host error")})
	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("untyped failure = %d, want 500", resp.StatusCode)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeInternal {
		t.Fatalf("code = %q, want INTERNAL collapse", env.Error.Code)
	}
}

// --- naslo-jaq 增补:disks 轴与 /api/v1/status/history -------------------

// TestStatusDisksProjectedVerbatim pins the disk axis (naslo-jaq): the
// domain's DiskReading words flow verbatim — readings stay readings (0 is a
// device-reported reading), per-axis Unknown stays nil + detail.
func TestStatusDisksProjectedVerbatim(t *testing.T) {
	temp := 0.0 // virtio 真机钉样:0 是设备自报读数,不是缺席
	health := true
	view := statusFixedView()
	view.Disks = []DiskView{
		{Device: "/dev/sda", TemperatureCelsius: &temp, HealthPassed: &health},
		{Device: "/dev/sdb", Detail: "smartctl exited 2: Smartctl open device: /dev/sdb failed: Permission denied"},
	}
	srv := newStatusServer(t, &statusStubReader{view: view, known: true})

	resp := statusGet(t, srv, statusTestSession)
	defer resp.Body.Close()
	var raw struct {
		Disks []DiskView `json:"disks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	if len(raw.Disks) != 2 {
		t.Fatalf("disks = %+v, want two rows", raw.Disks)
	}
	if raw.Disks[0].TemperatureCelsius == nil || *raw.Disks[0].TemperatureCelsius != 0 {
		t.Fatalf("temperature 0 must survive as a reading: %+v", raw.Disks[0])
	}
	if raw.Disks[0].HealthPassed == nil || !*raw.Disks[0].HealthPassed {
		t.Fatalf("healthPassed = %+v, want &true", raw.Disks[0].HealthPassed)
	}
	if raw.Disks[0].Detail != "" {
		t.Fatalf("full reading must carry no detail: %q", raw.Disks[0].Detail)
	}
	if raw.Disks[1].TemperatureCelsius != nil || raw.Disks[1].HealthPassed != nil {
		t.Fatalf("unknown axes must stay nil: %+v", raw.Disks[1])
	}
	if raw.Disks[1].Detail == "" {
		t.Fatalf("unknown axes must state the reason in detail")
	}
}

func statusHistoryGet(t *testing.T, srv *httptest.Server, session string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status/history", nil)
	if err != nil {
		t.Fatal(err)
	}
	if session != "" {
		req.Header.Set("Cookie", SessionCookieName+"="+session)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestStatusHistoryRequiresSession pins the guard on the history subtree.
func TestStatusHistoryRequiresSession(t *testing.T) {
	srv := newStatusServer(t, &statusStubReader{known: true})
	resp := statusHistoryGet(t, srv, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie history = %d, want 401", resp.StatusCode)
	}
}

// TestStatusHistoryShape pins the sample projection: ascending samples with
// the same per-axis absence vocabulary; an empty ring is a legal [] (not an
// error, not OBSERVATION_STALE — history is accumulated, "none yet" is its
// honest form).
func TestStatusHistoryShape(t *testing.T) {
	hist := &statusStubHistory{
		samples: []StatusSampleView{
			{CollectedAt: "2026-10-06T08:00:00.000000000Z"},
			{
				CollectedAt: "2026-10-06T08:00:15.000000000Z",
				CPUPercent:  statusFloatPtr(7.5),
				Mem:         &MemView{TotalBytes: 1000, AvailableBytes: 500, UsedBytes: 500},
				TempMax:     statusFloatPtr(45.5),
			},
		},
	}
	svc, err := NewStatusService(StatusDeps{
		Reader: &statusStubReader{known: true}, History: hist, Sessions: statusStubSessions{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(svc.Handler())
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/status/history", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+statusTestSession)
	resp2, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("history = %d, want 200", resp2.StatusCode)
	}
	var got StatusHistoryView
	if err := json.NewDecoder(resp2.Body).Decode(&got); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	if len(got.Samples) != 2 {
		t.Fatalf("samples = %+v, want two", got.Samples)
	}
	if got.Samples[0].CPUPercent != nil || got.Samples[0].Mem != nil || got.Samples[0].TempMax != nil {
		t.Fatalf("absent axes must stay nil: %+v", got.Samples[0])
	}
	if got.Samples[1].CPUPercent == nil || *got.Samples[1].CPUPercent != 7.5 {
		t.Fatalf("cpu = %+v, want 7.5", got.Samples[1].CPUPercent)
	}
	if got.Samples[1].TempMax == nil || *got.Samples[1].TempMax != 45.5 {
		t.Fatalf("tempMax = %+v, want 45.5", got.Samples[1].TempMax)
	}

	// 空环:200 + [](合法缺席)。
	empty := &statusStubHistory{}
	svc2, err := NewStatusService(StatusDeps{
		Reader: &statusStubReader{known: true}, History: empty, Sessions: statusStubSessions{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts2 := httptest.NewServer(svc2.Handler())
	defer ts2.Close()
	req3, err := http.NewRequest(http.MethodGet, ts2.URL+"/api/v1/status/history", nil)
	if err != nil {
		t.Fatal(err)
	}
	req3.Header.Set("Cookie", SessionCookieName+"="+statusTestSession)
	resp3, err := ts2.Client().Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("empty history = %d, want 200", resp3.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp3.Body).Decode(&raw); err != nil {
		t.Fatalf("body not JSON: %v", err)
	}
	samples, ok := raw["samples"].([]any)
	if !ok || len(samples) != 0 {
		t.Fatalf("samples = %v, want []", raw["samples"])
	}
}

// TestStatusHistoryTypedFailureFlowsVerbatim pins the failure leg of the
// history read.
func TestStatusHistoryTypedFailureFlowsVerbatim(t *testing.T) {
	hist := &statusStubHistory{failWith: errs.E(errs.CodeTimeout, "status-test: history read timed out")}
	svc, err := NewStatusService(StatusDeps{
		Reader: &statusStubReader{known: true}, History: hist, Sessions: statusStubSessions{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(svc.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/status/history", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+statusTestSession)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != errs.CodeTimeout.HTTPStatus() {
		t.Fatalf("history failure = %d, want %d", resp.StatusCode, errs.CodeTimeout.HTTPStatus())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("body not an envelope: %v", err)
	}
	if env.Error.Code != errs.CodeTimeout {
		t.Fatalf("code = %q, want TIMEOUT verbatim", env.Error.Code)
	}
}

func statusFloatPtr(v float64) *float64 { return &v }
