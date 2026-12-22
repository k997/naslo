package api

// backup_test.go — 备份恢复/验证面钉测(naslo-3tc;verify/latest 读端点
// naslo-5lf):会话门 401 信封逐
// 字(全部六端点)、任务/点列表信封逐字(canonical JSON 全文、空集是
// []、slot/lastScheduledSlot 事实缺席省略)、Preview 信封逐字(§8.1 来
// 源/目标/覆盖范围/依赖字段、域 RestorePreview wire 标签逐字镜像)、
// 提交幂等键绑定(缺席 428 域面零接触、预算 422、同 key 语义同请求重
// 放已录结局逐字节相同、同 key 语义异请求 409 IDEMPOTENCY_KEY_REUSED
// ——fake 传输账本逐字实现文件头契约,域不收键、绑定在 (principal,
// key))、verify level 词汇 typed 422 逐字透传、恢复资格门域码
// (NOT_FOUND/DEPENDENCY_BLOCKED/OBSERVATION_STALE/SCHEMA_INVALID)逐
// 字透传、NORMAL 确认语义(202 操作视图 confirm NOT_REQUIRED)、请求
// 体预算 413、严格解码 422、verify/latest 证据信封 canonical JSON 逐字
// (证据文档 RawMessage 逐字嵌入)与无证据寻常答案(200 + evidence 省
// 略,不是 404——裁决见 backup.go 文件头)、CSRF 门(POST 骑
// middleware、GET 安全方法豁免)、路由 405。
//
// stub 全部本文件独立命名,不与并行改动中的既有测试文件共享符号
// (trash_test.go 同姿势)。域 wire 常量(kind/level/RESTORE_CONFLICT)
// 取自 internal/domain/protection(test-only import;api 非测试代码不
// import 域)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	backupTestSession = "backup-test-session"
	backupTestCSRF    = "backup-test-csrf-token"
	backupTestPoint   = "bpt-testpoint"
	backupTestTask    = "bkt-testtask"
)

const (
	backupTestPreviewBody = `{"targetRootId":"spc-1","targetRel":"restore-here","include":["docs/a.txt"]}`
	backupTestVerifyBody  = `{"level":"CONTENT_METADATA"}`
)

// fakeBackupSessions 只认 backupTestSession。
type fakeBackupSessions struct{}

func (fakeBackupSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == backupTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "backup-test: invalid session")
}

// fakeBackupAuthorizer 记录四类授权问询(naslo-1obz/zcpo 门的测试替身);
// 拒绝注入是 typed PERMISSION_DENIED(files 判定链的拒绝形状)。任务行
// 读的拒绝按 taskUID 注入(refuseTaskReadFor),另有 typed INTERNAL 注入
// (evidenceChannelErr)钉「证据通道失效如实上抛,不当过滤也不放行」。
type fakeBackupAuthorizer struct {
	mu sync.Mutex

	targetCalls   int
	taskCalls     int
	taskReadCalls int
	pointCalls    int
	lastTarget    struct {
		usr  string
		plan BackupRestorePlan
	}
	lastTask     struct{ usr, taskUID string }
	lastTaskRead struct{ usr, taskUID string }
	lastPoint    struct{ usr, pointUID string }
	refuseTarget bool
	refuseTask   bool
	// notFoundTask 把任务点读门注入成 typed NOT_FOUND(protection.GetTask
	// 对未知任务的域答词;孤儿读面 naslo-y7nqz 的「未知任务与未授权主体同
	// 一答词」钉测的另一端)。
	notFoundTask bool
	refusePoint  bool

	refuseTaskReadFor  map[string]bool
	evidenceChannelErr *errs.Error
}

func (a *fakeBackupAuthorizer) AuthorizeRestoreTarget(_ context.Context, principal string, plan BackupRestorePlan) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.targetCalls++
	a.lastTarget.usr, a.lastTarget.plan = principal, plan
	if a.refuseTarget {
		return errs.E(errs.CodePermissionDenied, "backup-test: the kernel denies the write at the target")
	}
	return nil
}

// AuthorizeTaskRead 任务元数据行读门(任务列表逐行过滤,naslo-zcpo):
// 判定链与 AuthorizeTaskPointsRead 同源,拒绝按 taskUID 注入。
func (a *fakeBackupAuthorizer) AuthorizeTaskRead(_ context.Context, principal, taskUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.taskReadCalls++
	a.lastTaskRead.usr, a.lastTaskRead.taskUID = principal, taskUID
	if a.evidenceChannelErr != nil {
		return a.evidenceChannelErr
	}
	if a.refuseTaskReadFor[taskUID] {
		return errs.E(errs.CodePermissionDenied, "backup-test: the task's metadata is not readable")
	}
	return nil
}

func (a *fakeBackupAuthorizer) AuthorizeTaskPointsRead(_ context.Context, principal, taskUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.taskCalls++
	a.lastTask.usr, a.lastTask.taskUID = principal, taskUID
	if a.evidenceChannelErr != nil {
		return a.evidenceChannelErr
	}
	if a.notFoundTask {
		return errs.E(errs.CodeNotFound, "backup task not found", "uid", taskUID)
	}
	if a.refuseTask {
		return errs.E(errs.CodePermissionDenied, "backup-test: the task's recovery points are not readable")
	}
	return nil
}

func (a *fakeBackupAuthorizer) AuthorizePointRead(_ context.Context, principal, pointUID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pointCalls++
	a.lastPoint.usr, a.lastPoint.pointUID = principal, pointUID
	if a.refusePoint {
		return errs.E(errs.CodePermissionDenied, "backup-test: the recovery point is not readable")
	}
	return nil
}

// backupTestLedgerEntry 是 fake 传输账本的一行:语义请求 digest + 已录
// 结局(装配契约:同 (principal, key) 同 digest → 重放,异 digest →
// IDEMPOTENCY_KEY_REUSED;kind 区分 restore/verify/run/reclaim/resubmit
// 的语义形状)。
type backupTestLedgerEntry struct {
	kind        string
	digest      string
	restoreView RestoreSubmitView
	verifyView  BackupOperationView
	runView     BackupOperationView
	opView      BackupOperationView
}

// fakeBackupSurface 以文件头幂等契约实现 BackupSurface(装配适配器的最
// 小测试替身):绑定判断在本 fake 的 (principal, key) 账本,绝不把键转
// 发进域(域不收键——文件头「域形状差异」)。
type fakeBackupSurface struct {
	mu sync.Mutex

	tasks    []BackupTaskView
	tasksErr error

	points        []BackupPointView
	pointsErr     error
	lastPointsUID string

	// 孤儿读面腿(naslo-y7nqz):canned 读面(openCount 由装配层以域常量
	// 计数,本 fake 只钉 api 面的逐字透传)、typed 拒绝注入与触达计数。
	orphans        []BackupOrphanView
	orphansOpen    int
	orphansErr     error
	lastOrphansUID string

	previewCalls int
	lastPreview  struct {
		pointUID, target string
		include          []string
	}
	previewView RestorePreviewView
	previewErr  error

	ledger      map[string]backupTestLedgerEntry
	seq         int
	submitCalls int
	lastSubmit  struct {
		principal, key, pointUID, target string
		include                          []string
	}
	submitErr error

	verifyCalls int
	lastVerify  struct {
		principal, key, pointUID, level string
	}
	verifyErr error

	evidence      BackupVerifyEvidenceView
	evidenceFound bool
	evidenceErr   error
	lastEvidence  struct {
		pointUID, level string
	}

	// 任务手动运行腿(naslo-y6b1):run 的 canned 结果、typed 拒绝注入与
	// 触达计数(键转发形状由本 fake 的账本按 restore/verify 同契约钉)。
	runCalls     int
	lastRun      struct{ principal, key, taskUID string }
	runErr       error
	runView      BackupOperationView
	runReplayUID string

	// 孤儿回收与 GC 重提交腿(naslo-sfqdy):提交/确认的 canned 结果、
	// typed 拒绝注入与触达计数(提交键转发形状由本 fake 的账本按
	// restore/verify/run 同契约钉;确认无键,op uid 即幂等把手)。
	reclaimCalls int
	lastReclaim  struct{ principal, key, taskUID string }
	reclaimErr   error
	reclaimView  BackupOperationView

	resubmitCalls int
	lastResubmit  struct{ principal, key, taskUID, failedOpUID string }
	resubmitErr   error

	confirmReclaimCalls  int
	lastConfirmReclaim   struct{ principal, opUID string }
	confirmReclaimErr    error
	confirmReclaimView   BackupOperationView
	confirmResubmitCalls int
	lastConfirmResubmit  struct{ principal, opUID string }
	confirmResubmitErr   error
	confirmResubmitView  BackupOperationView
}

func (f *fakeBackupSurface) ListTasks(context.Context) ([]BackupTaskView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tasksErr != nil {
		return nil, f.tasksErr
	}
	return f.tasks, nil
}

func (f *fakeBackupSurface) ListPoints(_ context.Context, taskUID string) ([]BackupPointView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastPointsUID = taskUID
	if f.pointsErr != nil {
		return nil, f.pointsErr
	}
	return f.points, nil
}

// ListOrphans 是孤儿读面读签名的最小替身(naslo-y7nqz):逐字转发记录
// taskUid,canned 行/openCount/err 由测试注入(openCount 的派生在装配层,
// fake 不复制状态词汇)。
func (f *fakeBackupSurface) ListOrphans(_ context.Context, taskUID string) ([]BackupOrphanView, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOrphansUID = taskUID
	if f.orphansErr != nil {
		return nil, 0, f.orphansErr
	}
	return f.orphans, f.orphansOpen, nil
}

func (f *fakeBackupSurface) PreviewRestore(_ context.Context, pointUID string, plan BackupRestorePlan) (RestorePreviewView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previewCalls++
	f.lastPreview.pointUID, f.lastPreview.target, f.lastPreview.include = pointUID, plan.TargetRel, plan.Include
	if f.previewErr != nil {
		return RestorePreviewView{}, f.previewErr
	}
	return f.previewView, nil
}

// backupTestDigest 是语义请求的 canonical 形状(装配账本的绑定输入;
// 形状镜像域 PlanKeyFor 的前像 {pointUid, target, include}——fake 只钉
// 「同 key 异请求必可判异」,不重复域的派生)。
func backupTestDigest(parts ...string) string {
	b, err := jsonx.CanonicalJSON(parts)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (f *fakeBackupSurface) SubmitRestore(_ context.Context, principal, pointUID, key string, plan BackupRestorePlan) (RestoreSubmitView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSubmit.principal, f.lastSubmit.key = principal, key
	f.lastSubmit.pointUID, f.lastSubmit.target, f.lastSubmit.include = pointUID, plan.TargetRel, plan.Include
	digest := backupTestDigest("restore", pointUID, plan.TargetRootID, plan.TargetRel, fmt.Sprint(plan.Include))
	if e, ok := f.ledger[key]; ok {
		if e.kind != "restore" || e.digest != digest {
			return RestoreSubmitView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup-test: idempotency key was already used for a different request")
		}
		return e.restoreView, nil // 重放:已录结局,不再提交
	}
	if f.submitErr != nil {
		return RestoreSubmitView{}, f.submitErr
	}
	f.submitCalls++
	f.seq++
	view := RestoreSubmitView{
		Operation: BackupOperationView{
			UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindRestoreRun,
			Target: pointUID, State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
		},
		Preview: f.previewView,
	}
	if f.ledger == nil {
		f.ledger = map[string]backupTestLedgerEntry{}
	}
	f.ledger[key] = backupTestLedgerEntry{kind: "restore", digest: digest, restoreView: view}
	return view, nil
}

func (f *fakeBackupSurface) SubmitVerify(_ context.Context, principal, pointUID, key, level string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastVerify.principal, f.lastVerify.key = principal, key
	f.lastVerify.pointUID, f.lastVerify.level = pointUID, level
	digest := backupTestDigest("verify", pointUID, level)
	if e, ok := f.ledger[key]; ok {
		if e.kind != "verify" || e.digest != digest {
			return BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup-test: idempotency key was already used for a different request")
		}
		return e.verifyView, nil // 重放:已录结局,不再提交
	}
	if f.verifyErr != nil {
		return BackupOperationView{}, f.verifyErr
	}
	f.verifyCalls++
	f.seq++
	view := BackupOperationView{
		UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindVerifyRun,
		Target: pointUID, State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
	}
	if f.ledger == nil {
		f.ledger = map[string]backupTestLedgerEntry{}
	}
	f.ledger[key] = backupTestLedgerEntry{kind: "verify", digest: digest, verifyView: view}
	return view, nil
}

// LatestVerifyEvidence 是域 LatestVerifyEvidence 读签名的最小替身:逐字
// 转发记录 (pointUid, level),found/err 由测试注入(词汇校验单点在域,
// fake 不复制词汇表——typed 拒绝由测试注入钉透传管道)。
func (f *fakeBackupSurface) SubmitRun(_ context.Context, principal, taskUID, key string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runCalls++
	f.lastRun.principal, f.lastRun.key, f.lastRun.taskUID = principal, key, taskUID
	digest := backupTestDigest("run", taskUID)
	if e, ok := f.ledger[key]; ok {
		if e.kind != "run" || e.digest != digest {
			return BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup-test: idempotency key was already used for a different request")
		}
		return e.runView, nil // 重放:已录结局,不再提交
	}
	if f.runErr != nil {
		return BackupOperationView{}, f.runErr
	}
	f.seq++
	view := f.runView
	if view.UID == "" {
		view = BackupOperationView{
			UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindBackupRun,
			Target: taskUID, State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
		}
	}
	if f.ledger == nil {
		f.ledger = map[string]backupTestLedgerEntry{}
	}
	f.ledger[key] = backupTestLedgerEntry{kind: "run", digest: digest, runView: view}
	return view, nil
}

func (f *fakeBackupSurface) LatestVerifyEvidence(_ context.Context, pointUID, level string) (BackupVerifyEvidenceView, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastEvidence.pointUID, f.lastEvidence.level = pointUID, level
	if f.evidenceErr != nil {
		return BackupVerifyEvidenceView{}, false, f.evidenceErr
	}
	return f.evidence, f.evidenceFound, nil
}

type backupFixture struct {
	svc        *BackupService
	surface    *fakeBackupSurface
	authorizer *fakeBackupAuthorizer
}

func newBackupFixture(t *testing.T) *backupFixture {
	t.Helper()
	f := &backupFixture{surface: &fakeBackupSurface{}, authorizer: &fakeBackupAuthorizer{}}
	f.surface.previewView = backupTestPreview()
	svc, err := NewBackupService(BackupDeps{
		Surface:    f.surface,
		Sessions:   fakeBackupSessions{},
		Authorizer: f.authorizer,
		// naslo-y6b1/sfqdy:备份面管理动词 admin 门(测试替身放行;角色
		// 拒绝在 TestBackupTaskRunRequiresKeyAndAdmin 单设)。
		AdminAuthorize: func(SessionPrincipal) error { return nil },
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("backup service: %v", err)
	}
	f.svc = svc
	return f
}

// backupTestPreview 是固定展示(覆盖两项 + 一条选集)。提交应答的
// preview 与 preview 端点共用这一个 fixture 视图——两者逐字节相同正是
// 「展示与冻结决策同一推导」的钉。
func backupTestPreview() RestorePreviewView {
	return RestorePreviewView{
		TaskUID:    backupTestTask,
		TaskName:   "docs",
		PointUID:   backupTestPoint,
		SnapshotID: strings.Repeat("a1", 32),
		CapturedAt: "2026-10-05T08:00:00.000000000Z",
		Source:     "/srv/docs",
		Repository: "/srv/repo",
		Target:     "/restore-here",
		Coverage: []BackupManifestItemView{
			{RelativePath: "docs", Type: "dir", Size: 0},
			{RelativePath: "docs/a.txt", Type: "file", Size: 5},
		},
		CoverageDigest: strings.Repeat("b2", 32),
		Include:        []string{"docs/a.txt"},
		PlanKey:        "rst-0123456789abcdef0123",
	}
}

// backupTestPreviewWant 是 backupTestPreview 的 canonical JSON 全文(域
// RestorePreview wire 标签逐字镜像的信封钉)。
func backupTestPreviewWant() string {
	b, err := jsonx.CanonicalJSON(backupTestPreview())
	if err != nil {
		panic(err)
	}
	return string(b)
}

// backupDo 是本文件的请求助手:带 cookies 与手工头。
func (f *backupFixture) backupDo(t *testing.T, method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.svc.Handler().ServeHTTP(rec, req)
	return rec
}

func backupTestCookies(csrf bool) []*http.Cookie {
	c := []*http.Cookie{{Name: SessionCookieName, Value: backupTestSession}}
	if csrf {
		c = append(c, &http.Cookie{Name: CSRFCookieName, Value: backupTestCSRF})
	}
	return c
}

func backupTestEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// backupTestKeyHeaders 是带 Content-Type 的幂等键头集。
func backupTestKeyHeaders(key string) map[string]string {
	return map[string]string{HeaderIdempotencyKey: key, "Content-Type": "application/json"}
}

// TestBackupConstructorFailClosed 钉构造期 fail-closed:没有 surface、
// 没有会话门或没有授权门的备份面不允许存在。
func TestBackupConstructorFailClosed(t *testing.T) {
	if _, err := NewBackupService(BackupDeps{Sessions: fakeBackupSessions{}}); err == nil {
		t.Fatal("nil surface must be refused")
	}
	if _, err := NewBackupService(BackupDeps{Surface: &fakeBackupSurface{}}); err == nil {
		t.Fatal("nil sessions must be refused")
	}
	if _, err := NewBackupService(BackupDeps{
		Surface: &fakeBackupSurface{}, Sessions: fakeBackupSessions{},
	}); err == nil {
		t.Fatal("nil authorizer must be refused (写位置无授权门的恢复面不允许存在)")
	}
}

// TestBackupRequiresSession 钉会话门:无 cookie → 401 信封逐字(全部七
// 端点,naslo-y7nqz 补孤儿读段);无效会话 → 解析器的 typed 401 逐字透传。
func TestBackupRequiresSession(t *testing.T) {
	f := newBackupFixture(t)
	base := "/api/v1/backup"
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		keys   map[string]string
	}{
		{"tasks", http.MethodGet, base + "/tasks", "", nil},
		{"points", http.MethodGet, base + "/tasks/" + backupTestTask + "/points", "", nil},
		{"orphans", http.MethodGet, base + "/tasks/" + backupTestTask + "/orphans", "", nil},
		{"preview", http.MethodPost, base + "/points/" + backupTestPoint + "/restore/preview", backupTestPreviewBody, nil},
		{"restore submit", http.MethodPost, base + "/points/" + backupTestPoint + "/restore", backupTestPreviewBody, backupTestKeyHeaders("k-1")},
		{"verify submit", http.MethodPost, base + "/points/" + backupTestPoint + "/verify", backupTestVerifyBody, backupTestKeyHeaders("k-1")},
		{"verify latest", http.MethodGet, base + "/points/" + backupTestPoint + "/verify/latest?level=" + protection.VerifyLevelRestoreDrill, "", nil},
	} {
		rec := f.backupDo(t, tc.method, tc.path, tc.body, nil, tc.keys)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: no-session status = %d, want 401 (body %s)", tc.name, rec.Code, rec.Body.String())
		}
		env := backupTestEnvelope(t, rec)
		if env.Code != errs.CodeUnauthorized || env.Message != "backup: session required" {
			t.Fatalf("%s: envelope = %v/%v, want UNAUTHORIZED verbatim", tc.name, env.Code, env.Message)
		}
	}
	if f.surface.previewCalls != 0 || f.surface.submitCalls != 0 || f.surface.verifyCalls != 0 ||
		f.surface.lastEvidence.pointUID != "" {
		t.Fatal("no-session requests must not reach the surface")
	}

	// 无效会话:typed 拒绝逐字透传。
	rec := f.backupDo(t, http.MethodGet, base+"/tasks", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "bogus"}}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status = %d, want 401", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Message != "backup-test: invalid session" {
		t.Fatalf("invalid session message = %q, want verbatim passthrough", env.Message)
	}
}

// TestBackupListTasksVerbatim 钉任务列表:canonical JSON 全文(存储的
// schedule/retention 词汇文档逐字)、lastScheduledSlot 事实缺席省略、
// 空集是 [] 不是 null、typed 拒绝逐字透传。
func TestBackupListTasksVerbatim(t *testing.T) {
	f := newBackupFixture(t)
	f.surface.tasks = []BackupTaskView{{
		UID:       backupTestTask,
		Name:      "docs",
		Source:    "/srv/docs",
		Target:    "/srv/repo",
		Schedule:  json.RawMessage(`{"dailyAtUtc":"03:15"}`),
		Retention: json.RawMessage(`{"keepLast":7}`),
		Enabled:   true,
		CreatedAt: "2026-10-01T09:00:00.000000000Z",
		UpdatedAt: "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("tasks status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"tasks":[{"uid":"bkt-testtask","name":"docs","source":"/srv/docs","target":"/srv/repo",` +
		`"schedule":{"dailyAtUtc":"03:15"},"retention":{"keepLast":7},"enabled":true,` +
		`"createdAt":"2026-10-01T09:00:00.000000000Z","updatedAt":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("tasks body =\n%s\nwant\n%s", got, want)
	}

	// 空集:tasks 是 [],不是 null。
	f.surface.tasks = nil
	rec = f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"tasks":[]}` {
		t.Fatalf("empty tasks body = %s", got)
	}

	// typed 拒绝逐字透传。
	f.surface.tasksErr = errs.E(errs.CodeInternal, "backup-test: ledger unreadable")
	rec = f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeInternal.HTTPStatus())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "backup-test: ledger unreadable" {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestBackupListPointsVerbatim 钉恢复点列表:决策三轴 + 身份的信封逐
// 字、slot 事实缺席(”=手动)省略、taskUid 逐字转发、空集是 []、
// typed 拒绝逐字透传。
func TestBackupListPointsVerbatim(t *testing.T) {
	f := newBackupFixture(t)
	path := "/api/v1/backup/tasks/" + backupTestTask + "/points"
	f.surface.points = []BackupPointView{{
		UID:           backupTestPoint,
		TaskUID:       backupTestTask,
		SnapshotID:    strings.Repeat("a1", 32),
		State:         "ACTIVE",
		Accessibility: "PRESENT",
		Integrity:     "HEALTHY",
		CapturedAt:    "2026-10-05T08:00:00.000000000Z",
		UpdatedAt:     "2026-10-05T08:00:00.000000000Z",
	}}
	rec := f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("points status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"taskUid":"bkt-testtask","points":[{"uid":"bpt-testpoint","taskUid":"bkt-testtask",` +
		`"snapshotId":"a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1",` +
		`"state":"ACTIVE","accessibility":"PRESENT","integrity":"HEALTHY",` +
		`"capturedAt":"2026-10-05T08:00:00.000000000Z","updatedAt":"2026-10-05T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("points body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastPointsUID != backupTestTask {
		t.Fatalf("forwarded taskUid = %q", f.surface.lastPointsUID)
	}

	// slot 携带时出现(计划窗口消费事实)。
	f.surface.points[0].Slot = "2026-10-05T03"
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if !strings.Contains(rec.Body.String(), `"slot":"2026-10-05T03",`) {
		t.Fatalf("slot fact missing from body: %s", rec.Body.String())
	}

	// 空集:points 是 [] 不是 null。
	f.surface.points = nil
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if got := rec.Body.String(); got != `{"taskUid":"bkt-testtask","points":[]}` {
		t.Fatalf("empty points body = %s", got)
	}

	// typed 拒绝逐字透传。
	f.surface.pointsErr = errs.E(errs.CodeNotFound, "backup-test: no such task", "uid", backupTestTask)
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want 404", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Details["uid"] != backupTestTask {
		t.Fatalf("typed refusal envelope = %v", env)
	}
}

// TestBackupPreviewVerbatim 钉恢复前展示(§8.1):信封 canonical JSON 全
// 文(来源/目标/覆盖范围/依赖字段,域 wire 标签逐字)、target/include/
// pointUid 逐字转发、空覆盖正规化为 []、域 typed 拒绝(NOT_FOUND /
// SCHEMA_INVALID 目标隔离 / OBSERVATION_STALE 读回漂移)逐字透传。
func TestBackupPreviewVerbatim(t *testing.T) {
	f := newBackupFixture(t)
	path := "/api/v1/backup/points/" + backupTestPoint + "/restore/preview"
	rec := f.backupDo(t, http.MethodPost, path, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if want := backupTestPreviewWant(); rec.Body.String() != want {
		t.Fatalf("preview body =\n%s\nwant\n%s", rec.Body.String(), want)
	}
	p := f.surface.lastPreview
	if p.pointUID != backupTestPoint || p.target != "restore-here" || len(p.include) != 1 || p.include[0] != "docs/a.txt" {
		t.Fatalf("forwarded plan = %+v", p)
	}

	// 空覆盖:coverage 是 [] 不是 null(展示列表的空集纪律)。
	f.surface.previewView = RestorePreviewView{PointUID: backupTestPoint, Target: "/restore-here"}
	rec = f.backupDo(t, http.MethodPost, path, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if !strings.Contains(rec.Body.String(), `"coverage":[]`) {
		t.Fatalf("empty coverage body = %s", rec.Body.String())
	}

	// 域 typed 拒绝逐字透传:未知点、目标不隔离(恢复默认隔离)、读回
	// 漂移。code/message/details 逐字,状态取域固定映射。
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "unknown point",
			err:  errs.E(errs.CodeNotFound, "recovery point not found", "uid", "bpt-404"),
		},
		{
			name: "target not isolated",
			err: errs.E(errs.CodeSchemaInvalid,
				"restore target must be isolated from the backup repository (恢复默认隔离)",
				"target", "/srv/repo/nested"),
		},
		{
			name: "read-back drifted",
			err: errs.E(errs.CodeObservationStale,
				"recovery point read-back is not provably the anchored point; restore plan refused",
				"uid", backupTestPoint, "cause", "digest mismatch"),
		},
	} {
		f.surface.previewErr = tc.err
		rec := f.backupDo(t, http.MethodPost, path, backupTestPreviewBody, backupTestCookies(false),
			map[string]string{"Content-Type": "application/json"})
		var e *errs.Error
		if !errors.As(tc.err, &e) {
			t.Fatal("test bug: refusal must be typed")
		}
		if rec.Code != e.Code.HTTPStatus() {
			t.Fatalf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, e.Code.HTTPStatus(), rec.Body.String())
		}
		env := backupTestEnvelope(t, rec)
		if env.Code != e.Code || env.Message != e.Message {
			t.Fatalf("%s: envelope = %v, want verbatim %v", tc.name, env, e.Envelope().Error)
		}
	}
}

// TestBackupSubmitRestoreIdempotencyBinding 钉恢复提交:
//   - 缺席键 → 428 信封逐字,域面零接触;
//   - 超预算键 → 422;
//   - 首次提交 → 202 信封逐字(NORMAL 直进执行:queued/NOT_REQUIRED +
//     冻结计划展示);
//   - 同 key 语义同请求 → 重放已录结局:逐字节相同,只提交一次;
//   - 同 key 语义异请求(换目标)→ 409 IDEMPOTENCY_KEY_REUSED 逐字,
//     不提交;
//   - 异 key → 新提交;
//   - 域受理拒绝(NOT_FOUND/DEPENDENCY_BLOCKED 受损点/OBSERVATION_STALE
//     漂移)逐字透传;
//   - principal/key 逐字转发(传输账本的键)。
func TestBackupSubmitRestoreIdempotencyBinding(t *testing.T) {
	f := newBackupFixture(t)
	path := "/api/v1/backup/points/" + backupTestPoint + "/restore"
	do := func(key, body string) *httptest.ResponseRecorder {
		return f.backupDo(t, http.MethodPost, path, body, backupTestCookies(false), backupTestKeyHeaders(key))
	}

	// 缺席键:428,域面零接触。
	rec := f.backupDo(t, http.MethodPost, path, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)", rec.Code, errs.CodePreconditionRequired.HTTPStatus(), rec.Body.String())
	}
	env := backupTestEnvelope(t, rec)
	if env.Code != errs.CodePreconditionRequired ||
		env.Message != "backup: submission requires an Idempotency-Key header" ||
		env.Details["field"] != HeaderIdempotencyKey {
		t.Fatalf("missing key envelope = %v", env)
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("missing key must not reach the surface")
	}

	// 超预算键:422。
	rec = do(strings.Repeat("k", 201), backupTestPreviewBody)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Message != "backup: Idempotency-Key must be at most 200 bytes" {
		t.Fatalf("oversized key envelope = %v", env)
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("oversized key must not reach the surface")
	}

	// 首次提交:202 信封逐字(NORMAL 直进执行,无确认流——确认语义裁
	// 决见文件头:冲突 FAIL only,覆盖能力不存在)。
	rec = do("k-1", backupTestPreviewBody)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("first submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	want := `{"operation":{"uid":"op-1","kind":"protection.restore.run","target":"bpt-testpoint",` +
		`"state":"queued","danger":"NORMAL","confirm":"NOT_REQUIRED"},` +
		`"preview":` + backupTestPreviewWant() + `}`
	if first != want {
		t.Fatalf("first submit body =\n%s\nwant\n%s", first, want)
	}
	if f.surface.lastSubmit.principal != "usr-admin" || f.surface.lastSubmit.key != "k-1" {
		t.Fatalf("forwarded principal/key = %q/%q", f.surface.lastSubmit.principal, f.surface.lastSubmit.key)
	}

	// 同 key 语义同请求:重放已录结局——逐字节相同,不再提交。
	rec = do("k-1", backupTestPreviewBody)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("replay status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != first {
		t.Fatalf("replay body =\n%s\nwant the recorded outcome\n%s", got, first)
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("replay must not re-submit, calls = %d", f.surface.submitCalls)
	}

	// 同 key 语义异请求(换目标):409 REUSED,不提交。
	rec = do("k-1", `{"targetRootId":"spc-1","targetRel":"restore-there","include":["docs/a.txt"]}`)
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d (body %s)", rec.Code, errs.CodeIdempotencyKeyReused.HTTPStatus(), rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodeIdempotencyKeyReused ||
		env.Message != "backup-test: idempotency key was already used for a different request" {
		t.Fatalf("reused key envelope = %v", env)
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("reused key must not submit, calls = %d", f.surface.submitCalls)
	}

	// 异 key:新提交(op-2)。
	rec = do("k-2", backupTestPreviewBody)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("new key status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitCalls != 2 {
		t.Fatalf("new key must submit, calls = %d", f.surface.submitCalls)
	}

	// 域受理拒绝逐字透传:未知点(404)、受损点资格门(409)、读回漂移
	// (409)。code/message/details 逐字。
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "unknown point",
			err:  errs.E(errs.CodeNotFound, "recovery point not found", "uid", "bpt-404"),
		},
		{
			name: "damaged point",
			err: errs.E(errs.CodeDependencyBlocked,
				"recovery point integrity is DAMAGED; the verify flow owns its disposition, restore is refused",
				"integrity", "DAMAGED"),
		},
		{
			name: "read-back drifted",
			err: errs.E(errs.CodeObservationStale,
				"recovery point read-back is not provably the anchored point; restore plan refused",
				"uid", backupTestPoint, "cause", "digest mismatch"),
		},
		{
			// 域码透传管道:RESTORE_CONFLICT(409 REPLAN)是执行期域码
			// (冲突扫描在 run 门序第 6 步,不经提交同步应答;结局经操作
			// 行观察)——这里只钉管道对它零改写(trash_test TRASH_DRIFT
			// 同姿势),与本面的提交语义无冲突。
			name: "restore conflict pipe",
			err: errs.E(protection.CodeRestoreConflict,
				"restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): docs/a.txt",
				"count", "1", "planKey", "rst-0123456789abcdef0123"),
		},
	} {
		f.surface.submitErr = tc.err
		rec := do("k-err", backupTestPreviewBody)
		var e *errs.Error
		if !errors.As(tc.err, &e) {
			t.Fatal("test bug: refusal must be typed")
		}
		if rec.Code != e.Code.HTTPStatus() {
			t.Fatalf("%s: status = %d, want %d (body %s)", tc.name, rec.Code, e.Code.HTTPStatus(), rec.Body.String())
		}
		env := backupTestEnvelope(t, rec)
		if env.Code != e.Code || env.Message != e.Message {
			t.Fatalf("%s: envelope = %v, want verbatim %v", tc.name, env, e.Envelope().Error)
		}
	}
}

// TestBackupSubmitVerifyLevelAndBinding 钉验证提交:缺席键 428、超预算
// 422、level 词汇逐字转发、越界词汇 typed 422 逐字透传(校验单点在域)、
// 202 信封逐字(NORMAL/NOT_REQUIRED)、同 key 语义同请求重放逐字节相同、
// 同 key 异 level 409 REUSED。
func TestBackupSubmitVerifyLevelAndBinding(t *testing.T) {
	f := newBackupFixture(t)
	path := "/api/v1/backup/points/" + backupTestPoint + "/verify"
	do := func(key, level string) *httptest.ResponseRecorder {
		body := `{"level":"` + level + `"}`
		return f.backupDo(t, http.MethodPost, path, body, backupTestCookies(false), backupTestKeyHeaders(key))
	}

	// 缺席键:428,域面零接触。
	rec := f.backupDo(t, http.MethodPost, path, backupTestVerifyBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want %d (body %s)", rec.Code, errs.CodePreconditionRequired.HTTPStatus(), rec.Body.String())
	}
	if f.surface.verifyCalls != 0 {
		t.Fatal("missing key must not reach the surface")
	}

	// 超预算键:422。
	rec = do(strings.Repeat("k", 201), protection.VerifyLevelContentMetadata)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("oversized key status = %d, want 422", rec.Code)
	}

	// 词汇逐字转发(两个词都到域)。
	for _, level := range []string{protection.VerifyLevelContentMetadata, protection.VerifyLevelRestoreDrill} {
		rec := do("kv-"+level, level)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("level %s status = %d, want 202 (body %s)", level, rec.Code, rec.Body.String())
		}
		if f.surface.lastVerify.level != level || f.surface.lastVerify.pointUID != backupTestPoint {
			t.Fatalf("forwarded level/point = %q/%q", f.surface.lastVerify.level, f.surface.lastVerify.pointUID)
		}
	}

	// 越界词汇:域 typed SCHEMA_INVALID 逐字透传(422,level 进 details)。
	f.surface.verifyErr = errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", "FULL")
	rec = do("kv-bad", "FULL")
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("bad level status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "verify level is outside the vocabulary" || env.Details["level"] != "FULL" {
		t.Fatalf("bad level envelope = %v", env)
	}
	f.surface.verifyErr = nil

	// 幂等重放:同 key 同 level → 逐字节相同,不再提交。
	rec = do("kv-replay", protection.VerifyLevelRestoreDrill)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("first verify status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	first := rec.Body.String()
	rec = do("kv-replay", protection.VerifyLevelRestoreDrill)
	if rec.Code != http.StatusAccepted || rec.Body.String() != first {
		t.Fatalf("verify replay = %d/%s, want 202/%s", rec.Code, rec.Body.String(), first)
	}
	callsBefore := f.surface.verifyCalls
	rec = do("kv-replay", protection.VerifyLevelRestoreDrill)
	if rec.Body.String() != first || f.surface.verifyCalls != callsBefore {
		t.Fatalf("verify replay must be byte-identical without re-submit")
	}

	// 同 key 异 level:409 REUSED,不提交。
	rec = do("kv-replay", protection.VerifyLevelContentMetadata)
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("reused key status = %d, want %d (body %s)", rec.Code, errs.CodeIdempotencyKeyReused.HTTPStatus(), rec.Body.String())
	}
	if f.surface.verifyCalls != callsBefore {
		t.Fatalf("reused key must not submit, calls = %d", f.surface.verifyCalls)
	}

	// 202 信封逐字(NORMAL 直进执行:queued/NOT_REQUIRED)。
	if !strings.Contains(first, `"kind":"protection.verify.run"`) ||
		!strings.Contains(first, `"danger":"NORMAL"`) ||
		!strings.Contains(first, `"confirm":"NOT_REQUIRED"`) ||
		!strings.Contains(first, `"state":"queued"`) {
		t.Fatalf("verify submit envelope = %s", first)
	}
}

// TestBackupStrictDecodeAndBudgets 钉请求体纪律:unknown field/重复键
// 422 域面零接触、Content-Type 415、预算 413(limitBytes 进 details)、
// 空体 422。
func TestBackupStrictDecodeAndBudgets(t *testing.T) {
	f := newBackupFixture(t)
	previewPath := "/api/v1/backup/points/" + backupTestPoint + "/restore/preview"
	restorePath := "/api/v1/backup/points/" + backupTestPoint + "/restore"
	verifyPath := "/api/v1/backup/points/" + backupTestPoint + "/verify"
	jsonHeaders := map[string]string{"Content-Type": "application/json"}

	// unknown field:422,域面零接触。
	rec := f.backupDo(t, http.MethodPost, previewPath, `{"target":"/x","evil":true}`,
		backupTestCookies(false), jsonHeaders)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.previewCalls != 0 {
		t.Fatal("decode-refused preview must not reach the surface")
	}

	// 重复键:422。
	rec = f.backupDo(t, http.MethodPost, previewPath, `{"target":"/x","target":"/y"}`,
		backupTestCookies(false), jsonHeaders)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("duplicate key status = %d, want 422", rec.Code)
	}

	// 空体:422(target 必填的形状门在域,但空体在解码即拒)。
	rec = f.backupDo(t, http.MethodPost, previewPath, "", backupTestCookies(false), jsonHeaders)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("empty body status = %d, want 422", rec.Code)
	}

	// Content-Type:415。
	rec = f.backupDo(t, http.MethodPost, restorePath, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{HeaderIdempotencyKey: "k-1", "Content-Type": "text/plain"})
	if rec.Code != errs.CodeUnsupportedMediaType.HTTPStatus() {
		t.Fatalf("wrong content type status = %d, want 415", rec.Code)
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("content-type-refused submit must not reach the surface")
	}

	// 预算:preview/restore 64 KiB、verify 16 KiB,413 + limitBytes。
	rec = f.backupDo(t, http.MethodPost, previewPath, `{"target":"/x"}`+strings.Repeat("a", MaxBackupPlanBodyBytes),
		backupTestCookies(false), jsonHeaders)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize preview status = %d, want 413", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Details["limitBytes"] != "65536" {
		t.Fatalf("oversize preview envelope = %v", env)
	}
	rec = f.backupDo(t, http.MethodPost, verifyPath, `{"level":"RESTORE_DRILL"}`+strings.Repeat("a", MaxBackupVerifyBodyBytes),
		backupTestCookies(false), backupTestKeyHeaders("k-1"))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize verify status = %d, want 413", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Details["limitBytes"] != "16384" {
		t.Fatalf("oversize verify envelope = %v", env)
	}
	if f.surface.previewCalls != 0 || f.surface.verifyCalls != 0 {
		t.Fatal("oversize bodies must not reach the surface")
	}
}

// TestBackupRoutesRejectWrongMethod 钉方法分派:未注册方法由 mux 答 405
// (路由先于一切业务语义)。
func TestBackupRoutesRejectWrongMethod(t *testing.T) {
	f := newBackupFixture(t)
	base := "/api/v1/backup"
	for _, tc := range []struct {
		name, method, path string
	}{
		{"POST on tasks", http.MethodPost, base + "/tasks"},
		{"DELETE on tasks", http.MethodDelete, base + "/tasks"},
		{"POST on points", http.MethodPost, base + "/tasks/" + backupTestTask + "/points"},
		{"POST on orphans", http.MethodPost, base + "/tasks/" + backupTestTask + "/orphans"},
		{"DELETE on orphans", http.MethodDelete, base + "/tasks/" + backupTestTask + "/orphans"},
		{"GET on preview", http.MethodGet, base + "/points/" + backupTestPoint + "/restore/preview"},
		{"DELETE on preview", http.MethodDelete, base + "/points/" + backupTestPoint + "/restore/preview"},
		{"GET on restore submit", http.MethodGet, base + "/points/" + backupTestPoint + "/restore"},
		{"PUT on restore submit", http.MethodPut, base + "/points/" + backupTestPoint + "/restore"},
		{"GET on verify submit", http.MethodGet, base + "/points/" + backupTestPoint + "/verify"},
		{"DELETE on verify submit", http.MethodDelete, base + "/points/" + backupTestPoint + "/verify"},
		{"POST on verify latest", http.MethodPost,
			base + "/points/" + backupTestPoint + "/verify/latest?level=" + protection.VerifyLevelRestoreDrill},
		{"DELETE on verify latest", http.MethodDelete,
			base + "/points/" + backupTestPoint + "/verify/latest?level=" + protection.VerifyLevelRestoreDrill},
	} {
		rec := f.backupDo(t, tc.method, tc.path, "", backupTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", tc.name, rec.Code)
		}
	}
}

// TestBackupBehindCSRF 钉 CSRF 双提交半环:POST restore 骑
// CSRFMiddleware——有会话无回显 → 403 门答案逐字、域面零接触;回显一致
// → 202;GET tasks 是安全方法,带会话不要求回显。
func TestBackupBehindCSRF(t *testing.T) {
	f := newBackupFixture(t)
	h := CSRFMiddleware(f.svc.Handler())

	do := func(method, path, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for _, c := range cookies {
			req.AddCookie(c)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	path := "/api/v1/backup/points/" + backupTestPoint + "/restore"
	rec := do(http.MethodPost, path, backupTestPreviewBody, backupTestCookies(true), backupTestKeyHeaders("k-1"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf-less POST status = %d, want 403", rec.Code)
	}
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != errs.CodePermissionDenied || env.Error.Message != "api: CSRF validation failed" {
		t.Fatalf("csrf refusal envelope = %v", env.Error)
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("CSRF-refused submit must not reach the surface")
	}

	headers := backupTestKeyHeaders("k-1")
	headers[CSRFHeaderName] = backupTestCSRF
	rec = do(http.MethodPost, path, backupTestPreviewBody, backupTestCookies(true), headers)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("csrf echo POST status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.submitCalls != 1 {
		t.Fatalf("submitCalls = %d, want 1", f.surface.submitCalls)
	}

	rec = do(http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET without csrf echo status = %d, want 200", rec.Code)
	}

	// GET verify/latest 同为安全方法:带会话、无回显 → 直达读面
	// (naslo-5lf 端点同样豁免)。
	f.surface.evidenceFound = true
	rec = do(http.MethodGet,
		"/api/v1/backup/points/"+backupTestPoint+"/verify/latest?level="+protection.VerifyLevelRestoreDrill,
		"", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET verify/latest without csrf echo status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestBackupLatestVerifyEvidence 钉验证证据读端点(naslo-5lf):
//   - 有证据:信封 canonical JSON 逐字(证据行七字段逐字搬运,证据文档
//     RawMessage 逐字嵌入为 JSON 对象——本面不重新解释);
//   - 无证据:200 + evidence 省略的寻常答案,不是 404(裁决依据见
//     backup.go 文件头 verify/latest 端点注记);
//   - level 逐字转发(两个词汇词都到域)、缺席 level 空串照转(词汇
//     校验单点在域);
//   - 越界词汇 typed SCHEMA_INVALID 422 逐字透传、typed 拒绝管道零改写;
//   - pointUid 路径值逐字转发。
func TestBackupLatestVerifyEvidence(t *testing.T) {
	f := newBackupFixture(t)
	base := "/api/v1/backup/points/" + backupTestPoint + "/verify/latest"

	// 有证据:RESTORE_DRILL PASSED 行,信封 canonical JSON 全文逐字
	// (证据文档 `{"reason":…}` 是存储的 canonical 单行 JSON,嵌入即逐
	// 字)。fixture 值域照 DDL 形状(ver- 26 字符、anchor 64 字符)。
	f.surface.evidence = BackupVerifyEvidenceView{
		UID:          "ver-0123456789abcdefghijkl",
		PointUID:     backupTestPoint,
		Level:        protection.VerifyLevelRestoreDrill,
		Outcome:      protection.VerifyOutcomePassed,
		AnchorDigest: strings.Repeat("c3", 32),
		Evidence:     json.RawMessage(`{"reason":"restore drill reproduced all 2 anchored items (type+size read-back)"}`),
		CreatedAt:    "2026-10-05T09:30:00.000000000Z",
	}
	f.surface.evidenceFound = true
	rec := f.backupDo(t, http.MethodGet,
		base+"?level="+protection.VerifyLevelRestoreDrill, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("evidence status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"pointUid":"bpt-testpoint","level":"RESTORE_DRILL","evidence":` +
		`{"uid":"ver-0123456789abcdefghijkl","pointUid":"bpt-testpoint",` +
		`"level":"RESTORE_DRILL","outcome":"PASSED",` +
		`"anchorDigest":"` + strings.Repeat("c3", 32) + `",` +
		`"evidence":{"reason":"restore drill reproduced all 2 anchored items (type+size read-back)"},` +
		`"createdAt":"2026-10-05T09:30:00.000000000Z"}}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("evidence body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastEvidence.pointUID != backupTestPoint || f.surface.lastEvidence.level != protection.VerifyLevelRestoreDrill {
		t.Fatalf("forwarded pointUid/level = %q/%q", f.surface.lastEvidence.pointUID, f.surface.lastEvidence.level)
	}

	// 词汇逐字转发:CONTENT_METADATA 也到达域。
	f.backupDo(t, http.MethodGet,
		base+"?level="+protection.VerifyLevelContentMetadata, "", backupTestCookies(false), nil)
	if f.surface.lastEvidence.level != protection.VerifyLevelContentMetadata {
		t.Fatalf("forwarded level = %q, want verbatim CONTENT_METADATA", f.surface.lastEvidence.level)
	}

	// 无证据语义:200 + evidence 省略(pointUid/level 两寻址键照回显)
	// ——不是 404:缺席是"该级从未验证"的寻常前态(裁决见文件头)。
	f.surface.evidenceFound = false
	f.surface.evidence = BackupVerifyEvidenceView{}
	rec = f.backupDo(t, http.MethodGet,
		base+"?level="+protection.VerifyLevelContentMetadata, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-evidence status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got, want := rec.Body.String(), `{"pointUid":"bpt-testpoint","level":"CONTENT_METADATA"}`; got != want {
		t.Fatalf("no-evidence body =\n%s\nwant\n%s", got, want)
	}

	// 缺席 level:空串照转,词汇校验单点在域(fake 以注入的 typed 拒绝
	// 应答)。
	f.surface.evidenceErr = errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", "")
	rec = f.backupDo(t, http.MethodGet, base, "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("missing level status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastEvidence.level != "" {
		t.Fatalf("missing level must forward empty string, forwarded %q", f.surface.lastEvidence.level)
	}
	if env := backupTestEnvelope(t, rec); env.Message != "verify level is outside the vocabulary" || env.Details["level"] != "" {
		t.Fatalf("missing level envelope = %v", env)
	}

	// 越界词汇:typed SCHEMA_INVALID 422 逐字透传(域词表,本面零复制)。
	f.surface.evidenceErr = errs.E(errs.CodeSchemaInvalid, "verify level is outside the vocabulary", "level", "FULL")
	rec = f.backupDo(t, http.MethodGet, base+"?level=FULL", "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("bad level status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "verify level is outside the vocabulary" || env.Details["level"] != "FULL" {
		t.Fatalf("bad level envelope = %v", env)
	}

	// typed 拒绝管道零改写:任意域码逐字透传(状态取域固定映射)。
	f.surface.evidenceErr = errs.E(errs.CodeInternal, "backup-test: ledger unreadable")
	rec = f.backupDo(t, http.MethodGet, base+"?level="+protection.VerifyLevelRestoreDrill, "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d", rec.Code, errs.CodeInternal.HTTPStatus())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodeInternal || env.Message != "backup-test: ledger unreadable" {
		t.Fatalf("typed refusal envelope = %v", env)
	}
	f.surface.evidenceErr = nil
}

// TestBackupAppSourceWire 钉官方应用源的传输投影(naslo-bshq):
//   - 任务视图:应用任务携带 appSource{kind,appUid},路径任务省略;
//   - 点视图:应用组成(carrier receipt 的 app 块投影)在应用点出现,
//     路径点省略;凭据只出现密封引用;
//   - 恢复预览:App 组合 + AppRestore 能力词(应用任务专属)逐字镜像。
//
// 域 wire 标签逐字镜像的字段纪律与 RestorePreview 相同。
func TestBackupAppSourceWire(t *testing.T) {
	f := newBackupFixture(t)

	// 任务视图:应用源在、路径源省略(同一应答两行,canonical JSON 全文)。
	f.surface.tasks = []BackupTaskView{
		{
			UID: backupTestTask, Name: "photos",
			Source: "app:immich:app-ABCDEFGHIJKLMNOPQRSTUV", Target: "/srv/repo",
			Schedule: json.RawMessage(`{}`), Retention: json.RawMessage(`{}`),
			Enabled: true,
			AppSource: &BackupTaskAppSourceView{
				Kind: "immich", AppUID: "app-ABCDEFGHIJKLMNOPQRSTUV",
			},
			CreatedAt: "2026-10-09T08:00:00.000000000Z",
			UpdatedAt: "2026-10-09T08:00:00.000000000Z",
		},
		{
			UID: "bkt-pathtask", Name: "docs", Source: "/srv/docs", Target: "/srv/repo",
			Schedule: json.RawMessage(`{}`), Retention: json.RawMessage(`{}`),
			Enabled:   true,
			CreatedAt: "2026-10-09T08:00:00.000000000Z",
			UpdatedAt: "2026-10-09T08:00:00.000000000Z",
		},
	}
	rec := f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("tasks status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"tasks":[` +
		`{"uid":"bkt-testtask","name":"photos","source":"app:immich:app-ABCDEFGHIJKLMNOPQRSTUV","target":"/srv/repo",` +
		`"schedule":{},"retention":{},"enabled":true,` +
		`"appSource":{"kind":"immich","appUid":"app-ABCDEFGHIJKLMNOPQRSTUV"},` +
		`"createdAt":"2026-10-09T08:00:00.000000000Z","updatedAt":"2026-10-09T08:00:00.000000000Z"},` +
		`{"uid":"bkt-pathtask","name":"docs","source":"/srv/docs","target":"/srv/repo",` +
		`"schedule":{},"retention":{},"enabled":true,` +
		`"createdAt":"2026-10-09T08:00:00.000000000Z","updatedAt":"2026-10-09T08:00:00.000000000Z"}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("tasks body =\n%s\nwant\n%s", got, want)
	}

	// 点视图:应用组成在应用点出现(密封凭据引用 + external 状态词),
	// 组合缺席时省略。
	f.surface.points = []BackupPointView{{
		UID: backupTestPoint, TaskUID: backupTestTask,
		SnapshotID: strings.Repeat("a1", 32),
		State:      "ACTIVE", Accessibility: "PRESENT", Integrity: "HEALTHY",
		CapturedAt: "2026-10-09T08:00:00.000000000Z",
		UpdatedAt:  "2026-10-09T08:00:00.000000000Z",
		App: &BackupAppCompositionView{
			Kind: "immich", AppUID: "app-ABCDEFGHIJKLMNOPQRSTUV",
			BackendInstanceID: "inst-1", SupportedContract: "immich-3.2",
			ArtifactVersion: "v3.2.4", RecordedVersion: "v3.2.4",
			Credentials:   []BackupAppCredentialRefView{{Purpose: "immich/management", Ref: "sec-mgmt"}},
			RawDataSource: "/srv/library",
			Artifact:      json.RawMessage(`{"filename":"backup.sql.gz"}`),
			External: []BackupAppExternalStateView{{
				Name: "ext", Paths: []string{"/srv/photos-external"}, State: "UNPROTECTED",
			}},
		},
	}}
	path := "/api/v1/backup/tasks/" + backupTestTask + "/points"
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("points status = %d (body %s)", rec.Code, rec.Body.String())
	}
	want = `{"taskUid":"bkt-testtask","points":[{"uid":"bpt-testpoint","taskUid":"bkt-testtask",` +
		`"snapshotId":"` + strings.Repeat("a1", 32) + `",` +
		`"state":"ACTIVE","accessibility":"PRESENT","integrity":"HEALTHY",` +
		`"capturedAt":"2026-10-09T08:00:00.000000000Z","updatedAt":"2026-10-09T08:00:00.000000000Z",` +
		`"app":{"kind":"immich","appUid":"app-ABCDEFGHIJKLMNOPQRSTUV","backendInstanceId":"inst-1",` +
		`"supportedContract":"immich-3.2","artifactVersion":"v3.2.4","recordedVersion":"v3.2.4",` +
		`"credentials":[{"purpose":"immich/management","ref":"sec-mgmt"}],"rawDataSource":"/srv/library",` +
		`"artifact":{"filename":"backup.sql.gz"},` +
		`"external":[{"name":"ext","paths":["/srv/photos-external"],"state":"UNPROTECTED"}]}}]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("points body =\n%s\nwant\n%s", got, want)
	}

	// 恢复预览:App + AppRestore 逐字镜像(应用半边能力词上屏)。
	f.surface.previewView = RestorePreviewView{
		TaskUID: backupTestTask, TaskName: "photos", PointUID: backupTestPoint,
		SnapshotID: strings.Repeat("a1", 32),
		CapturedAt: "2026-10-09T08:00:00.000000000Z",
		Source:     "/fake/source", Repository: "/srv/repo", Target: "/restore-here",
		Coverage:       []BackupManifestItemView{{RelativePath: "a.txt", Type: "file", Size: 6}},
		CoverageDigest: strings.Repeat("b2", 32),
		PlanKey:        "rst-abc",
		App: &BackupAppCompositionView{
			Kind: "immich", AppUID: "app-ABCDEFGHIJKLMNOPQRSTUV",
			ArtifactVersion: "v3.2.4", RecordedVersion: "v3.2.4",
			RawDataSource: "/srv/library",
		},
		AppRestore: &BackupAppRestoreView{Available: false, Reason: "APP_RESTORE_FACT_ABSENT"},
	}
	previewPath := "/api/v1/backup/points/" + backupTestPoint + "/restore/preview"
	rec = f.backupDo(t, http.MethodPost, previewPath, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d (body %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, frag := range []string{
		`"app":{"kind":"immich","appUid":"app-ABCDEFGHIJKLMNOPQRSTUV",`,
		`"artifactVersion":"v3.2.4","recordedVersion":"v3.2.4"`,
		`"appRestore":{"available":false,"reason":"APP_RESTORE_FACT_ABSENT"}`,
	} {
		if !strings.Contains(body, frag) {
			t.Fatalf("preview body missing %s:\n%s", frag, body)
		}
	}
	// 路径任务预览:app 字段缺席(omit)。
	f.surface.previewView = RestorePreviewView{PointUID: backupTestPoint, Target: "/restore-here"}
	rec = f.backupDo(t, http.MethodPost, previewPath, backupTestPreviewBody, backupTestCookies(false),
		map[string]string{"Content-Type": "application/json"})
	if strings.Contains(rec.Body.String(), `"app"`) || strings.Contains(rec.Body.String(), `"appRestore"`) {
		t.Fatalf("path preview carries app facts: %s", rec.Body.String())
	}
}

// TestBackupAuthorizationGates 钉逐请求授权门(naslo-1obz):恢复点枚举、
// 预览/提交的源内容读、恢复目标写,三门都在域调用之前——拒绝是 typed
// PERMISSION_DENIED 逐字,域面零接触;寻址逐字交给门(任务/点/计划)。
func TestBackupAuthorizationGates(t *testing.T) {
	f := newBackupFixture(t)

	// 恢复点枚举:任务读门拒绝 → 403 逐字,域零接触。
	f.authorizer.refuseTask = true
	rec := f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks/"+backupTestTask+"/points", "",
		backupTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("points gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "backup-test: the task's recovery points are not readable" {
		t.Fatalf("points gate envelope = %v", env)
	}
	if f.surface.lastPointsUID != "" {
		t.Fatal("refused points listing must not reach the surface")
	}
	if f.authorizer.lastTask.usr != "usr-admin" || f.authorizer.lastTask.taskUID != backupTestTask {
		t.Fatalf("task gate addressing = %+v", f.authorizer.lastTask)
	}
	f.authorizer.refuseTask = false

	// 预览:点读门拒绝 → 403,域零接触。
	f.authorizer.refusePoint = true
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/points/"+backupTestPoint+"/restore/preview", backupTestPreviewBody,
		backupTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("preview point gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.previewCalls != 0 {
		t.Fatal("refused preview must not reach the surface")
	}
	f.authorizer.refusePoint = false

	// 提交:目标写门拒绝 → 403,域零接触(点读门已过,寻址逐字)。
	f.authorizer.refuseTarget = true
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/points/"+backupTestPoint+"/restore", backupTestPreviewBody,
		backupTestCookies(false), backupTestKeyHeaders("k-authz"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("target gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "backup-test: the kernel denies the write at the target" {
		t.Fatalf("target gate envelope = %v", env)
	}
	if f.surface.submitCalls != 0 {
		t.Fatal("refused submit must not reach the surface")
	}
	if f.authorizer.lastPoint.usr != "usr-admin" || f.authorizer.lastPoint.pointUID != backupTestPoint {
		t.Fatalf("point gate addressing = %+v", f.authorizer.lastPoint)
	}
	if f.authorizer.lastTarget.usr != "usr-admin" || f.authorizer.lastTarget.plan.TargetRootID != "spc-1" ||
		f.authorizer.lastTarget.plan.TargetRel != "restore-here" ||
		len(f.authorizer.lastTarget.plan.Include) != 1 || f.authorizer.lastTarget.plan.Include[0] != "docs/a.txt" {
		t.Fatalf("target gate plan = %+v", f.authorizer.lastTarget.plan)
	}
	f.authorizer.refuseTarget = false

	// 门齐放行:提交照常受理(本会话用户的正常流程零收窄)。
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/points/"+backupTestPoint+"/restore", backupTestPreviewBody,
		backupTestCookies(false), backupTestKeyHeaders("k-authz"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("authorized submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
}

// backupTestRowTask 构造一行任务视图(列表过滤钉测的两行任务:路径任务
// 与应用源任务,捕获根/归属两族判定各一行)。
func backupTestRowTask(uid, name, source string, app *BackupTaskAppSourceView) BackupTaskView {
	return BackupTaskView{
		UID: uid, Name: name, Source: source, Target: "/srv/repo",
		Schedule: json.RawMessage(`{}`), Retention: json.RawMessage(`{}`),
		Enabled:   true,
		AppSource: app,
		CreatedAt: "2026-10-09T08:00:00.000000000Z",
		UpdatedAt: "2026-10-09T08:00:00.000000000Z",
	}
}

// TestBackupListTasksAuthorizationFilter 钉任务列表的逐行授权过滤门
// (naslo-zcpo):列表不再是仅会话门的全量枚举——每一行都过任务读门
// (与该任务恢复点枚举同一判定链),无权行整行剔除(名/源/仓库路径零
// 泄露);全不可读是 200 + [](诚实空答,不是 403);门的其他 typed 错误
// (证据通道失效)如实上抛,不当过滤也不放行。
func TestBackupListTasksAuthorizationFilter(t *testing.T) {
	f := newBackupFixture(t)
	pathTask := backupTestRowTask("bkt-pathtask", "docs", "/srv/docs", nil)
	appTask := backupTestRowTask("bkt-apptask", "photos",
		"app:immich:app-ABCDEFGHIJKLMNOPQRSTUV",
		&BackupTaskAppSourceView{Kind: "immich", AppUID: "app-ABCDEFGHIJKLMNOPQRSTUV"})
	f.surface.tasks = []BackupTaskView{pathTask, appTask}

	// 逐行判定:门对每一行都被问询,寻址逐字(principal + taskUID)。
	f.authorizer.refuseTaskReadFor = map[string]bool{"bkt-apptask": true}
	rec := f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("tasks status = %d (body %s)", rec.Code, rec.Body.String())
	}
	if f.authorizer.taskReadCalls != 2 {
		t.Fatalf("task read gate calls = %d, want one per listed row (2)", f.authorizer.taskReadCalls)
	}
	if f.authorizer.lastTaskRead.usr != "usr-admin" || f.authorizer.lastTaskRead.taskUID != "bkt-apptask" {
		t.Fatalf("task read gate addressing = %+v", f.authorizer.lastTaskRead)
	}

	// 无权行整行缺席:任务名与源/仓库路径零泄露。
	body := rec.Body.String()
	if strings.Contains(body, "bkt-apptask") || strings.Contains(body, "app:immich:") {
		t.Fatalf("unauthorized task leaked in the listing: %s", body)
	}
	// 有权行照常在列。
	if !strings.Contains(body, `"uid":"bkt-pathtask"`) || !strings.Contains(body, `"source":"/srv/docs"`) {
		t.Fatalf("authorized task missing from the listing: %s", body)
	}

	// 全部无权:200 + 空集([] 不是 null)。
	f.authorizer.refuseTaskReadFor = map[string]bool{"bkt-pathtask": true, "bkt-apptask": true}
	rec = f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"tasks":[]}` {
		t.Fatalf("fully unauthorized listing = %d %s, want 200 {\"tasks\":[]}", rec.Code, rec.Body.String())
	}

	// 证据通道失效(typed INTERNAL):如实上抛,不静默过滤成短清单。
	f.authorizer.refuseTaskReadFor = nil
	f.authorizer.evidenceChannelErr = errs.E(errs.CodeInternal, "backup-test: role evidence channel failed")
	rec = f.backupDo(t, http.MethodGet, "/api/v1/backup/tasks", "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("evidence-channel failure status = %d, want typed INTERNAL passthrough (body %s)",
			rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "backup-test: role evidence channel failed" {
		t.Fatalf("evidence-channel envelope = %v", env)
	}
}

// TestBackupVerifyGates 钉 verify 两端点的恢复点读门(naslo-zcpo):
// verify 提交(真抽取,读的是恢复点源内容)与 verify/latest(点侧验证
// 证据)都与预览/恢复提交同过 AuthorizePointRead——拒绝是 typed
// PERMISSION_DENIED 逐字,域面零接触;门放行后端点行为零变化
// (202 提交 / 200 证据信封)。
func TestBackupVerifyGates(t *testing.T) {
	f := newBackupFixture(t)

	// verify 提交:点读门拒绝 → 403 逐字,域零接触。
	f.authorizer.refusePoint = true
	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/points/"+backupTestPoint+"/verify", backupTestVerifyBody,
		backupTestCookies(false), backupTestKeyHeaders("k-verify-authz"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("verify gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "backup-test: the recovery point is not readable" {
		t.Fatalf("verify gate envelope = %v", env)
	}
	if f.surface.verifyCalls != 0 {
		t.Fatal("refused verify submit must not reach the surface")
	}

	// verify/latest:点读门拒绝 → 403,域零接触。
	rec = f.backupDo(t, http.MethodGet,
		"/api/v1/backup/points/"+backupTestPoint+"/verify/latest?level="+protection.VerifyLevelRestoreDrill,
		"", backupTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("verify latest gate status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastEvidence.pointUID != "" {
		t.Fatal("refused evidence read must not reach the surface")
	}
	if f.authorizer.lastPoint.usr != "usr-admin" || f.authorizer.lastPoint.pointUID != backupTestPoint {
		t.Fatalf("point gate addressing = %+v", f.authorizer.lastPoint)
	}
	f.authorizer.refusePoint = false

	// 门放行:提交 202、latest 200 照常(正常流程零收窄)。
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/points/"+backupTestPoint+"/verify", backupTestVerifyBody,
		backupTestCookies(false), backupTestKeyHeaders("k-verify-authz"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("authorized verify status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	f.surface.evidenceFound = true
	rec = f.backupDo(t, http.MethodGet,
		"/api/v1/backup/points/"+backupTestPoint+"/verify/latest?level="+protection.VerifyLevelRestoreDrill,
		"", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized verify latest status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
}

// TestBackupTaskRunAcceptsOperation:手动 Run Now(naslo-y6b1,§2.3)——
// 202 + 已接纳的 Operation 行(受理不等于完成;结局经操作面观察),键逐字
// 转发进装配账本,(principal,key) 重放接回同一行(丢失响应的重试不双跑)。
func TestBackupTaskRunAcceptsOperation(t *testing.T) {
	f := newBackupFixture(t)
	f.surface.runView = BackupOperationView{
		UID: "op-run-1", Kind: protection.KindBackupRun, Target: backupTestTask,
		State: "queued", Danger: "NORMAL", Confirm: "NOT_REQUIRED",
	}
	keys := map[string]string{HeaderIdempotencyKey: "run-key-1"}
	rec := f.backupDo(t, http.MethodPost, "/api/v1/backup/tasks/"+backupTestTask+"/run", "", backupTestCookies(false), keys)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if f.surface.runCalls != 1 || f.surface.lastRun.taskUID != backupTestTask ||
		f.surface.lastRun.principal != "usr-admin" || f.surface.lastRun.key != "run-key-1" {
		t.Fatalf("surface run calls = %d last = %+v", f.surface.runCalls, f.surface.lastRun)
	}
	var view BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID != "op-run-1" || view.Kind != protection.KindBackupRun || view.State != "queued" {
		t.Fatalf("accepted view = %+v", view)
	}
	// 同键重放:接回已录 Operation,不再提交(幂等契约)。
	rec = f.backupDo(t, http.MethodPost, "/api/v1/backup/tasks/"+backupTestTask+"/run", "", backupTestCookies(false), keys)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("replay = %d, want 202", rec.Code)
	}
	if f.surface.runCalls != 2 { // 触达两次,第二次走账本重放(域零提交由 fake 账本保证)
		t.Fatalf("replay surface calls = %d", f.surface.runCalls)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID != "op-run-1" {
		t.Fatalf("replay view = %+v, want the recorded operation", view)
	}
}

// TestBackupTaskRunRequiresKeyAndAdmin:键形状门(必填 428)先于域面;
// 非 admin 角色 403 且零触达(§2.4:部署级任务,手动运行投入仓库凭据)。
func TestBackupTaskRunRequiresKeyAndAdmin(t *testing.T) {
	f := newBackupFixture(t)
	// 缺键 → 428,域面零触达。
	rec := f.backupDo(t, http.MethodPost, "/api/v1/backup/tasks/"+backupTestTask+"/run", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing key = %d, want 428", rec.Code)
	}
	if f.surface.runCalls != 0 {
		t.Fatal("a keyless run reached the surface")
	}
	// 非 admin:构造一个拒绝角色门的服务(同形状,门拒绝)。
	denied, err := NewBackupService(BackupDeps{
		Surface:    f.surface,
		Sessions:   fakeBackupSessions{},
		Authorizer: f.authorizer,
		AdminAuthorize: func(p SessionPrincipal) error {
			return errs.E(errs.CodePermissionDenied,
				"backup: task manual run requires the admin role", "principal", p.UID)
		},
		Now: func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("denied service: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/backup/tasks/"+backupTestTask+"/run", strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: backupTestSession})
	req.Header.Set(HeaderIdempotencyKey, "k")
	rr := httptest.NewRecorder()
	denied.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin run = %d, want 403", rr.Code)
	}
	if f.surface.runCalls != 0 {
		t.Fatal("a non-admin run reached the surface")
	}
}

// TestBackupTaskRunRefusalVerbatim:域的 typed 拒绝逐字透传(停用任务
// DEPENDENCY_BLOCKED / 在途围栏 OPERATION_IN_PROGRESS)——真实后端失败
// 不返回伪成功。
func TestBackupTaskRunRefusalVerbatim(t *testing.T) {
	f := newBackupFixture(t)
	f.surface.runErr = errs.E(errs.CodeDependencyBlocked,
		"backup task is disabled; runs are refused", "uid", backupTestTask)
	rec := f.backupDo(t, http.MethodPost, "/api/v1/backup/tasks/"+backupTestTask+"/run", "",
		backupTestCookies(false), map[string]string{HeaderIdempotencyKey: "k"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("disabled run = %d, want 409", rec.Code)
	}
	env := backupTestEnvelope(t, rec)
	if env.Code != errs.Code("DEPENDENCY_BLOCKED") {
		t.Fatalf("want DEPENDENCY_BLOCKED verbatim, got %+v", env)
	}
}
