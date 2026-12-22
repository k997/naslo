package api

// externaldiscovery_test.go — 外部备份发现/导入面 HTTP 钉测(naslo-qipo):
// 未接线 typed 409 信封逐字(EXTERNAL_DISCOVERY_NOT_WIRED fail-closed)、
// 扫描投影形状(行词/通道降级词/空集 [])、导入判定 reason 逐字透传
// (不可导入 typed 409)、未知 UID 404、管理角色门次序(401→403→形状)、
// 严格解码与预算、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (externalrepo_test.go 同姿势)。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
)

const (
	discoveryTestSession = "external-discovery-test-session"
	discoveryTestUID     = "xbk-0123456789abcdef"
)

func discoveryTestCookies() []*http.Cookie {
	return []*http.Cookie{{Name: SessionCookieName, Value: discoveryTestSession}}
}

type fakeDiscoverySessions struct{}

func (fakeDiscoverySessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == discoveryTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "discovery-test: invalid session")
}

// fakeExternalBackupDiscoverySurface 以 externaldiscovery.go 文件头契约
// 实现消费者小接口(装配适配器的最小测试替身);typed 拒绝按域词构造,
// 信封透传由本面负责——这正是被钉的传输契约。
type fakeExternalBackupDiscoverySurface struct {
	scanView ExternalDiscoveriesView
	scanErr  error

	importTask   BackupTaskView
	importErr    error
	importLog    []struct{ uid, name string }
	authorizeLog []string
}

func (s *fakeExternalBackupDiscoverySurface) ScanExternalBackups(context.Context) (ExternalDiscoveriesView, error) {
	if s.scanErr != nil {
		return ExternalDiscoveriesView{}, s.scanErr
	}
	return s.scanView, nil
}

func (s *fakeExternalBackupDiscoverySurface) ImportDiscoveredBackup(_ context.Context, uid, name string) (BackupTaskView, error) {
	s.importLog = append(s.importLog, struct{ uid, name string }{uid, name})
	if s.importErr != nil {
		return BackupTaskView{}, s.importErr
	}
	return s.importTask, nil
}

func newDiscoveryTestService(t *testing.T, surface ExternalBackupDiscoverySurface) (*ExternalBackupDiscoveryService, *[]string) {
	t.Helper()
	authorized := &[]string{}
	svc, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{
		Surface:  surface,
		Sessions: fakeDiscoverySessions{},
		Authorize: func(p SessionPrincipal) error {
			*authorized = append(*authorized, p.UID)
			if p.Name != "admin" {
				return errs.E(errs.CodePermissionDenied,
					"discovery-test: host backup inventory requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewExternalBackupDiscoveryService: %v", err)
	}
	return svc, authorized
}

func discoveryDo(t *testing.T, svc *ExternalBackupDiscoveryService, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

func discoveryEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// TestExternalDiscoveryScanUnwiredIsTypedConflict 钉 fail-closed:发现面
// 未接线的 typed 禁用态逐字上屏(EXTERNAL_UNSUPPORTED 409 +
// details.reason=EXTERNAL_DISCOVERY_NOT_WIRED),绝不以 200 空集伪装接线。
// 字面值经域常量核对(protection 的 test-only 例外,externalrepo.go 头注
// 同款)——信封词改形此处即红。
func TestExternalDiscoveryScanUnwiredIsTypedConflict(t *testing.T) {
	if string(protection.CodeExternalUnsupported) != "EXTERNAL_UNSUPPORTED" ||
		protection.ReasonDiscoveryNotWired != "EXTERNAL_DISCOVERY_NOT_WIRED" {
		t.Fatalf("domain wire words drifted: %q / %q",
			protection.CodeExternalUnsupported, protection.ReasonDiscoveryNotWired)
	}
	unwired := func() error {
		return errs.E(protection.CodeExternalUnsupported,
			"external backup discovery is not available: no channels are wired",
			"reason", protection.ReasonDiscoveryNotWired)
	}
	surface := &fakeExternalBackupDiscoverySurface{scanErr: unwired(), importErr: unwired()}
	svc, _ := newDiscoveryTestService(t, surface)
	rec := discoveryDo(t, svc, http.MethodGet, "/api/v1/protection/external/discoveries", "", discoveryTestCookies())
	if rec.Code != http.StatusConflict {
		t.Fatalf("unwired scan: status = %d, want 409, body %s", rec.Code, rec.Body.String())
	}
	env := discoveryEnvelope(t, rec)
	if env.Code != "EXTERNAL_UNSUPPORTED" {
		t.Fatalf("unwired scan code = %q, want EXTERNAL_UNSUPPORTED", env.Code)
	}
	if got := env.Details["reason"]; got != "EXTERNAL_DISCOVERY_NOT_WIRED" {
		t.Fatalf("unwired scan reason = %q, want EXTERNAL_DISCOVERY_NOT_WIRED (逐字)", got)
	}
	// 导入端点同一 fail-closed 态。
	rec = discoveryDo(t, svc, http.MethodPost, "/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import",
		`{"name":"imported"}`, discoveryTestCookies())
	if rec.Code != http.StatusConflict {
		t.Fatalf("unwired import: status = %d, want 409, body %s", rec.Code, rec.Body.String())
	}
	if got := discoveryEnvelope(t, rec).Details["reason"]; got != "EXTERNAL_DISCOVERY_NOT_WIRED" {
		t.Fatalf("unwired import reason = %q, want EXTERNAL_DISCOVERY_NOT_WIRED", got)
	}
}

// TestExternalDiscoveryScanProjectsRowsAndChannelsVerbatim 钉扫描投影形状:
// 发现行词形(state/importVerdict/importable/逐字 line)、通道盘点行
// (降级词 AVAILABLE/BINARY_ABSENT 如实)、空集恒 [] 不落 null。
func TestExternalDiscoveryScanProjectsRowsAndChannelsVerbatim(t *testing.T) {
	surface := &fakeExternalBackupDiscoverySurface{
		scanView: ExternalDiscoveriesView{
			Discoveries: []ExternalBackupDiscoveryView{
				{
					UID: "xbk-aa", Channel: "crontab", Origin: "/etc/crontab",
					Line:   "30 3 * * * root restic backup --repo /srv/repo /etc",
					Engine: "restic", SubCommand: "backup", State: "PARSED",
					Sources: []string{"/etc"}, Target: "/srv/repo",
					ScheduleWord: "30 3 * * *", Importable: true,
					ImportVerdict: "DISCOVERY_IMPORTABLE", ObservedAt: "2026-10-09T00:00:00Z",
				},
				{
					UID: "xbk-bb", Channel: "script-paths", Origin: "/usr/local/sbin/mirror",
					Line: "rsync -a /data /mnt/mirror", State: "PARSED",
					Importable: false, ImportVerdict: "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
					ObservedAt: "2026-10-09T00:00:00Z",
				},
			},
			Channels: []ExternalDiscoveryChannelView{
				{Channel: "crontab", Available: true, Reason: "AVAILABLE", LinesSeen: 3, RowsEmitted: 1, Unrecognized: 2},
				{Channel: "rclone-config", Available: false, Reason: "BINARY_ABSENT",
					Detail: "rclone binary is not on PATH", LinesSeen: 0, RowsEmitted: 0, Unrecognized: 0},
			},
		},
	}
	svc, _ := newDiscoveryTestService(t, surface)
	rec := discoveryDo(t, svc, http.MethodGet, "/api/v1/protection/external/discoveries", "", discoveryTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("scan: status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	var got ExternalDiscoveriesView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("scan body: %v", err)
	}
	if len(got.Discoveries) != 2 || len(got.Channels) != 2 {
		t.Fatalf("scan projection: %+v", got)
	}
	imp, mirror := got.Discoveries[0], got.Discoveries[1]
	if imp.UID != "xbk-aa" || imp.Channel != "crontab" || imp.State != "PARSED" ||
		imp.Importable != true || imp.ImportVerdict != "DISCOVERY_IMPORTABLE" ||
		imp.ScheduleWord != "30 3 * * *" || imp.Target != "/srv/repo" ||
		len(imp.Sources) != 1 || imp.Sources[0] != "/etc" {
		t.Fatalf("importable row projection: %+v", imp)
	}
	if mirror.Importable || mirror.ImportVerdict != "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT" {
		t.Fatalf("mirror row projection: %+v", mirror)
	}
	// 降级词如实:available=false + BINARY_ABSENT + detail 逐字。
	rc := got.Channels[1]
	if rc.Available || rc.Reason != "BINARY_ABSENT" || rc.Detail != "rclone binary is not on PATH" {
		t.Fatalf("rclone channel projection: %+v", rc)
	}
	// 信封形状:discoveries/channels 都是 [] 起(零行场景单钉于下)。
	if !strings.Contains(rec.Body.String(), `"discoveries":[{`) {
		t.Fatalf("discoveries must render as a JSON array, body %s", rec.Body.String())
	}
}

// TestExternalDiscoveryScanEmptyIsHonestZeroRows 钉:全部通道零产出是 200
// 的寻常答案,discoveries/channels 空集恒 [](不是 null)。
func TestExternalDiscoveryScanEmptyIsHonestZeroRows(t *testing.T) {
	svc, _ := newDiscoveryTestService(t, &fakeExternalBackupDiscoverySurface{})
	rec := discoveryDo(t, svc, http.MethodGet, "/api/v1/protection/external/discoveries", "", discoveryTestCookies())
	if rec.Code != http.StatusOK {
		t.Fatalf("empty scan: status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); !strings.Contains(got, `"discoveries":[]`) || !strings.Contains(got, `"channels":[]`) {
		t.Fatalf("empty scan must answer [] sets, body %s", got)
	}
}

// TestExternalDiscoveryImportVerbatimReasonRefusals 钉导入判定表的传输
// 契约:不可导入行 typed 409,details.reason=判定 reason 词逐字透传——
// 判定表全部 reason 词逐一过面,本面零改写零归类。
func TestExternalDiscoveryImportVerbatimReasonRefusals(t *testing.T) {
	verdicts := []string{
		"DISCOVERY_NOT_UNDERSTOOD",
		"DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
		"DISCOVERY_NOT_A_BACKUP_TASK",
		"DISCOVERY_REPO_FORM_ABSENT",
		"DISCOVERY_SOURCE_SHAPE_UNSUPPORTED",
		"DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY",
		"DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY",
		"DISCOVERY_RCLONE_CHANNEL_UNPINNED",
	}
	for _, verdict := range verdicts {
		verdict := verdict
		t.Run(verdict, func(t *testing.T) {
			surface := &fakeExternalBackupDiscoverySurface{
				importErr: errs.E("EXTERNAL_UNSUPPORTED",
					"this discovery cannot be imported as a backup task",
					"uid", discoveryTestUID, "reason", verdict),
			}
			svc, _ := newDiscoveryTestService(t, surface)
			rec := discoveryDo(t, svc, http.MethodPost,
				"/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import",
				`{"name":"imported"}`, discoveryTestCookies())
			if rec.Code != http.StatusConflict {
				t.Fatalf("import refusal: status = %d, want 409, body %s", rec.Code, rec.Body.String())
			}
			env := discoveryEnvelope(t, rec)
			if env.Code != "EXTERNAL_UNSUPPORTED" {
				t.Fatalf("refusal code = %q, want EXTERNAL_UNSUPPORTED", env.Code)
			}
			if got := env.Details["reason"]; got != verdict {
				t.Fatalf("refusal reason = %q, want %q (逐字透传)", got, verdict)
			}
			if got := env.Details["uid"]; got != discoveryTestUID {
				t.Fatalf("refusal uid = %q, want %q", got, discoveryTestUID)
			}
		})
	}
}

// TestExternalDiscoveryImportSuccessAndUnknownUID 钉:可导入行导入成功
// 201 + 任务投影(源/目标/日程/保留取自现场);未知 UID 答 typed 404
// (域不猜旧寻址)。
func TestExternalDiscoveryImportSuccessAndUnknownUID(t *testing.T) {
	surface := &fakeExternalBackupDiscoverySurface{
		importTask: BackupTaskView{
			UID: "bkt-1", Name: "imported", Source: "/etc", Target: "/srv/repo",
			Schedule:  json.RawMessage(`{}`),
			Retention: json.RawMessage(`{}`),
			Enabled:   true, CreatedAt: "2026-10-09T00:00:00Z", UpdatedAt: "2026-10-09T00:00:00Z",
		},
	}
	svc, _ := newDiscoveryTestService(t, surface)
	rec := discoveryDo(t, svc, http.MethodPost,
		"/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import",
		`{"name":"imported"}`, discoveryTestCookies())
	if rec.Code != http.StatusCreated {
		t.Fatalf("import: status = %d, want 201, body %s", rec.Code, rec.Body.String())
	}
	var task BackupTaskView
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("import body: %v", err)
	}
	if task.UID != "bkt-1" || task.Source != "/etc" || task.Target != "/srv/repo" ||
		string(task.Schedule) != `{}` || string(task.Retention) != `{}` || !task.Enabled {
		t.Fatalf("imported task projection: %+v", task)
	}
	if len(surface.importLog) != 1 || surface.importLog[0].uid != discoveryTestUID || surface.importLog[0].name != "imported" {
		t.Fatalf("surface import call: %+v", surface.importLog)
	}

	surface404 := &fakeExternalBackupDiscoverySurface{
		importErr: errs.E(errs.CodeNotFound,
			"no such discovered external backup on this host (现场已漂移或寻址过期)",
			"uid", "xbk-gone"),
	}
	svc404, _ := newDiscoveryTestService(t, surface404)
	rec = discoveryDo(t, svc404, http.MethodPost,
		"/api/v1/protection/external/discoveries/xbk-gone/import",
		`{"name":"imported"}`, discoveryTestCookies())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("stale uid: status = %d, want 404, body %s", rec.Code, rec.Body.String())
	}
	if env := discoveryEnvelope(t, rec); env.Code != "NOT_FOUND" {
		t.Fatalf("stale uid code = %q, want NOT_FOUND", env.Code)
	}
}

// TestExternalDiscoveryGatesAndConstruction 钉门次序与构造期 fail-closed:
// 无会话 401 先于角色门;非 admin 答 403 typed 逐字;角色门先于形状门;
// admin 过面到达;nil surface/sessions/authorizer 都是构造拒绝。
func TestExternalDiscoveryGatesAndConstruction(t *testing.T) {
	svc, authorized := newDiscoveryTestService(t, &fakeExternalBackupDiscoverySurface{})

	// 无会话 → 401(会话门先于一切)。
	rec := discoveryDo(t, svc, http.MethodGet, "/api/v1/protection/external/discoveries", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session: status = %d, want 401, body %s", rec.Code, rec.Body.String())
	}
	if env := discoveryEnvelope(t, rec); env.Code != "UNAUTHORIZED" {
		t.Fatalf("no session code = %q, want UNAUTHORIZED", env.Code)
	}

	// 非 admin(可解析会话,非 admin 名)→ 403;角色门先于解码(坏体同答)。
	naSvc, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{
		Surface:  &fakeExternalBackupDiscoverySurface{},
		Sessions: fakeTwoUserSessions{},
		Authorize: func(p SessionPrincipal) error {
			if p.Name != "admin" {
				return errs.E(errs.CodePermissionDenied,
					"external discovery: host backup inventory requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("non-admin service: %v", err)
	}
	for _, body := range []string{`{"name":"imported"}`, `{invalid`} {
		rec := discoveryDo(t, naSvc, http.MethodPost,
			"/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import", body,
			[]*http.Cookie{{Name: SessionCookieName, Value: "viewer-session"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin import (body %s): status = %d, want 403 (角色门先于形状门), body %s",
				body, rec.Code, rec.Body.String())
		}
		if env := discoveryEnvelope(t, rec); !strings.Contains(env.Message, "admin role") {
			t.Fatalf("non-admin refusal message: %q", env.Message)
		}
	}

	// admin 过门到达 surface(门不是死墙)。
	rec = discoveryDo(t, svc, http.MethodPost,
		"/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import",
		`{"name":"imported"}`, discoveryTestCookies())
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin import: status = %d, want 201, body %s", rec.Code, rec.Body.String())
	}
	if len(*authorized) == 0 {
		t.Fatal("authorizer was never consulted")
	}

	// 构造期 nil 拒绝(fail-closed)。
	if _, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{Sessions: fakeDiscoverySessions{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("nil surface must be a construction refusal")
	}
	if _, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{Surface: &fakeExternalBackupDiscoverySurface{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("nil sessions must be a construction refusal")
	}
	if _, err := NewExternalBackupDiscoveryService(ExternalBackupDiscoveryDeps{Surface: &fakeExternalBackupDiscoverySurface{}, Sessions: fakeDiscoverySessions{}}); err == nil {
		t.Fatal("nil authorizer must be a construction refusal")
	}
}

// fakeTwoUserSessions 提供 admin 与 viewer 两个可解析会话(门次序钉测用)。
type fakeTwoUserSessions struct{}

func (fakeTwoUserSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case "admin-session":
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	case "viewer-session":
		return SessionPrincipal{UID: "usr-viewer", Name: "viewer"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "discovery-test: invalid session")
}

// TestExternalDiscoveryImportStrictDecode 钉形状门:unknown field/坏
// JSON=422、非 JSON Content-Type=415、超预算=413;形状通过后 domain 形状
// 拒(name 空由域受理门拒绝)逐字透传。
func TestExternalDiscoveryImportStrictDecode(t *testing.T) {
	svc, _ := newDiscoveryTestService(t, &fakeExternalBackupDiscoverySurface{})
	path := "/api/v1/protection/external/discoveries/" + discoveryTestUID + "/import"

	rec := discoveryDo(t, svc, http.MethodPost, path, `{"name":"x","extra":1}`, discoveryTestCookies())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: status = %d, want 422, body %s", rec.Code, rec.Body.String())
	}
	rec = discoveryDo(t, svc, http.MethodPost, path, `{invalid`, discoveryTestCookies())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad json: status = %d, want 422", rec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: discoveryTestSession})
	recorder := httptest.NewRecorder()
	svc.Handler().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain: status = %d, want 415", recorder.Code)
	}

	big := `{"name":"` + strings.Repeat("x", MaxExternalDiscoveryImportBodyBytes) + `"}`
	rec = discoveryDo(t, svc, http.MethodPost, path, big, discoveryTestCookies())
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized: status = %d, want 413, body %s", rec.Code, rec.Body.String())
	}

	// 形状过、域拒:空名是域受理门的 typed SCHEMA_INVALID(422 透传)。
	surface := &fakeExternalBackupDiscoverySurface{
		importErr: errs.E(errs.CodeSchemaInvalid, "backup task requires a name of 1–256 bytes", "name", ""),
	}
	svcDom, _ := newDiscoveryTestService(t, surface)
	rec = discoveryDo(t, svcDom, http.MethodPost, path, `{}`, discoveryTestCookies())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty name: status = %d, want 422 (域受理门透传), body %s", rec.Code, rec.Body.String())
	}
}

// TestExternalDiscoveryRoutesMethodSemantics 钉 405:路径在册、方法未注册
// 一律 405(mux 方法+路径模式)。
func TestExternalDiscoveryRoutesMethodSemantics(t *testing.T) {
	svc, _ := newDiscoveryTestService(t, &fakeExternalBackupDiscoverySurface{})
	rec := discoveryDo(t, svc, http.MethodPost, "/api/v1/protection/external/discoveries", `{}`, discoveryTestCookies())
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST scan path: status = %d, want 405", rec.Code)
	}
	rec = discoveryDo(t, svc, http.MethodGet,
		"/api/v1/protection/external/discoveries/"+discoveryTestUID+"/import", "", discoveryTestCookies())
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET import path: status = %d, want 405", rec.Code)
	}
}
