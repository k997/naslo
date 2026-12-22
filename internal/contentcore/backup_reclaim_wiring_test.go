package contentcore

// backup_reclaim_wiring_test.go — 孤儿回收动词的装配级竖切(naslo-sfqdy
// 验收②):真 backupSurface(记录重放账本 + 投影)+ 真 api 路由 + 真域
// (真 operation runner),引擎是注入点——假引擎把一条已落地快照做成
// 孤儿(登记行 OPEN、账本无行)。retention 关闭任务经 API 提交 → 确认
// → 恰好冻结集真 forget → 登记行结算 RECLAIMED。整链任何一环缺失(路
// 由、账本、投影、域、执行核心)测试都红——这正是票面说的死代码检验。
//
// 确认绑定提交人在装配层逐字钉:他人(bob)确认 typed
// PERMISSION_DENIED 且状态不动,提交人(alice)确认才执行。
//
// GC 重提交的装配形状与回收同构(同门同账本),其域行为已由
// gc_resubmit_test.go 与 api 面 pin 覆盖,本文件不重复。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// reclaimSnapshotID 是注入孤儿的假引擎快照 id(64 hex,域登记的词形门)。
var reclaimSnapshotID = strings.Repeat("ab", 32)

// reclaimTestEngine 只把回收链需要的两个引擎动词做真(PresentSnapshots
// 的重列读回与 Remove 的 forget),其余动词一律 typed 拒绝——回收路径
// 意外触达它们时测试大声失败,绝不静默通过。
type reclaimTestEngine struct {
	mu      sync.Mutex
	present map[string]bool
	removed []string
}

func (e *reclaimTestEngine) RepositoryLocation() string { return "/backup/repo" }

func (e *reclaimTestEngine) FindByTag(context.Context, string) (string, bool, error) {
	return "", false, errors.New("reclaim-test: unexpected FindByTag call")
}

func (e *reclaimTestEngine) Capture(context.Context, string, string) (protection.CaptureFacts, error) {
	return protection.CaptureFacts{}, errors.New("reclaim-test: unexpected Capture call")
}

func (e *reclaimTestEngine) AcceptCapture(context.Context, string, string) (protection.ReadbackFacts, error) {
	return protection.ReadbackFacts{}, errors.New("reclaim-test: unexpected AcceptCapture call")
}

func (e *reclaimTestEngine) VerifyAnchored(context.Context, string, string, string) error {
	return errors.New("reclaim-test: unexpected VerifyAnchored call")
}

func (e *reclaimTestEngine) AnchoredItems(context.Context, string, string, string) (protection.AnchoredManifest, error) {
	return protection.AnchoredManifest{}, errors.New("reclaim-test: unexpected AnchoredItems call")
}

func (e *reclaimTestEngine) RestoreItem(context.Context, string, string, string) (protection.RestoreFacts, error) {
	return protection.RestoreFacts{}, errors.New("reclaim-test: unexpected RestoreItem call")
}

func (e *reclaimTestEngine) RestoreExtract(context.Context, string, string) (protection.RestoreFacts, error) {
	return protection.RestoreFacts{}, errors.New("reclaim-test: unexpected RestoreExtract call")
}

func (e *reclaimTestEngine) PresentSnapshots(context.Context) (map[string]bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]bool, len(e.present))
	for k, v := range e.present {
		out[k] = v
	}
	return out, nil
}

func (e *reclaimTestEngine) Remove(_ context.Context, ids []string) (protection.RemovalReceipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var still []string
	for _, id := range ids {
		if !e.present[id] {
			still = append(still, id)
			continue
		}
		delete(e.present, id)
		e.removed = append(e.removed, id)
	}
	return protection.RemovalReceipt{Removed: e.removed, StillPresent: still}, nil
}

// snapshotRemoved 是引擎删除事实的读回快照(测试观察面)。
func (e *reclaimTestEngine) snapshotRemoved() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.removed...)
}

// reclaimTestSessions 把两条会话 token 解析成两个不同主体(绑定钉的
// 两端:alice 提交,bob 试图确认)。
type reclaimTestSessions struct{}

func (reclaimTestSessions) ResolveSession(rawToken string, _ time.Time) (api.SessionPrincipal, error) {
	switch rawToken {
	case "reclaim-test-session-alice":
		return api.SessionPrincipal{UID: "usr-alice", Name: "alice"}, nil
	case "reclaim-test-session-bob":
		return api.SessionPrincipal{UID: "usr-bob", Name: "bob"}, nil
	}
	return api.SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "reclaim-test: invalid session")
}

// reclaimTestAuthorizer 恒放行的读门替身:回收路由不经过任务/点读门
// (admin 门是唯一授权面),构造期必填只是 fail-closed 形状。
type reclaimTestAuthorizer struct{}

func (reclaimTestAuthorizer) AuthorizeRestoreTarget(context.Context, string, api.BackupRestorePlan) error {
	return nil
}

func (reclaimTestAuthorizer) AuthorizeTaskRead(context.Context, string, string) error { return nil }

func (reclaimTestAuthorizer) AuthorizeTaskPointsRead(context.Context, string, string) error {
	return nil
}

func (reclaimTestAuthorizer) AuthorizePointRead(context.Context, string, string) error { return nil }

// newReclaimWiring builds the full assembly: control-clone DB + real
// protection service over the stub engine + real runner + real
// backupSurface + real api routes (admin gate allow-all; the gate's
// role mechanics are pinned at the api layer). Cleanup is registered here.
func newReclaimWiring(t *testing.T) (*api.BackupService, *operation.Runner, *reclaimTestEngine, *sqlite.DB) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	engine := &reclaimTestEngine{present: map[string]bool{reclaimSnapshotID: true}}
	svc, err := protection.NewService(db, engine, protection.Config{PollInterval: 15 * time.Millisecond})
	if err != nil {
		t.Fatalf("protection NewService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	apiSvc, err := api.NewBackupService(api.BackupDeps{
		Surface:        backupSurface{db: db, svc: svc, ledger: newBackupSubmitLedger()},
		Sessions:       reclaimTestSessions{},
		Authorizer:     reclaimTestAuthorizer{},
		AdminAuthorize: func(api.SessionPrincipal) error { return nil },
		Now:            func() time.Time { return time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("backup api service: %v", err)
	}
	return apiSvc, runner, engine, db
}

func reclaimDo(t *testing.T, svc *api.BackupService, method, path, token string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: token})
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rr, req)
	return rr
}

func reclaimEnvelope(t *testing.T, rr *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rr.Body.String(), err)
	}
	return env.Error
}

func reclaimWaitTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not reach a terminal state within the deadline", opID)
	return operation.Operation{}
}

// TestBackupReclaimWiringEndToEnd:retention 关闭任务的孤儿快照经 API
// 提交+确认真回收——admin 会话提交(202,DANGEROUS/PENDING)、他人确认
// typed 拒绝且状态不动、提交人确认执行(恰好冻结集 forget)、登记行
// RECLAIMED 且注记携带授权提交人;同键重放接回同一操作行。
func TestBackupReclaimWiringEndToEnd(t *testing.T) {
	apiSvc, runner, engine, db := newReclaimWiring(t)
	ctx := context.Background()

	task, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "manual", Source: "/srv/data", Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	runKey := task.UID + "@manual-run-1"
	orphan, err := protection.OpenOrphanSnapshot(ctx, db, task.UID, runKey, "",
		protection.TagFor(protection.PointUIDFor(runKey)), reclaimSnapshotID)
	if err != nil {
		t.Fatalf("OpenOrphanSnapshot: %v", err)
	}

	// 提交(admin 会话 alice;幂等键必填)。
	rr := reclaimDo(t, apiSvc, http.MethodPost,
		"/api/v1/backup/tasks/"+task.UID+"/orphans/reclaim", "reclaim-test-session-alice",
		map[string]string{"Idempotency-Key": "reclaim-wiring-1"})
	if rr.Code != http.StatusAccepted {
		t.Fatalf("reclaim submit = %d %s, want 202", rr.Code, rr.Body.String())
	}
	var view api.BackupOperationView
	if err := json.Unmarshal(rr.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Kind != protection.KindBackupOrphanReclaim || view.State != "queued" ||
		view.Danger != "DANGEROUS" || view.Confirm != "PENDING" {
		t.Fatalf("accepted view = %+v, want queued DANGEROUS PENDING", view)
	}

	// 同键重放:同一行(装配账本,丢失响应的重试不双跑)。
	rr = reclaimDo(t, apiSvc, http.MethodPost,
		"/api/v1/backup/tasks/"+task.UID+"/orphans/reclaim", "reclaim-test-session-alice",
		map[string]string{"Idempotency-Key": "reclaim-wiring-1"})
	if rr.Code != http.StatusAccepted {
		t.Fatalf("reclaim replay = %d, want 202", rr.Code)
	}
	var replay api.BackupOperationView
	if err := json.Unmarshal(rr.Body.Bytes(), &replay); err != nil {
		t.Fatal(err)
	}
	if replay.UID != view.UID {
		t.Fatalf("replay uid = %s, want the recorded %s", replay.UID, view.UID)
	}

	// 他人(bob)确认:typed PERMISSION_DENIED 逐字,确认态不动,引擎零触达。
	rr = reclaimDo(t, apiSvc, http.MethodPost,
		"/api/v1/backup/orphans/reclaim/"+view.UID+"/confirm", "reclaim-test-session-bob", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("foreign confirm = %d %s, want 403", rr.Code, rr.Body.String())
	}
	if env := reclaimEnvelope(t, rr); env.Code != errs.CodePermissionDenied ||
		env.Message != "orphan reclaim confirmation is bound to the submitting principal" {
		t.Fatalf("foreign confirm envelope = %+v", env)
	}
	parked, err := runner.Get(ctx, view.UID)
	if err != nil || parked.Confirm != operation.ConfirmPending {
		t.Fatalf("refused confirm moved the op: confirm=%s err=%v", parked.Confirm, err)
	}
	if got := engine.snapshotRemoved(); len(got) != 0 {
		t.Fatalf("unconfirmed reclaim reached the engine: %v", got)
	}

	// 提交人(alice)确认 → 执行:恰好冻结集 forget。
	rr = reclaimDo(t, apiSvc, http.MethodPost,
		"/api/v1/backup/orphans/reclaim/"+view.UID+"/confirm", "reclaim-test-session-alice", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s, want 200", rr.Code, rr.Body.String())
	}
	done := reclaimWaitTerminal(t, runner, view.UID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("reclaim landed %s (%s)", done.State, done.ErrorMessage)
	}
	if got := engine.snapshotRemoved(); len(got) != 1 || got[0] != reclaimSnapshotID {
		t.Fatalf("engine removed %v, want exactly [%s]", got, reclaimSnapshotID)
	}

	// 登记行结算 RECLAIMED(写后必观察:从库读回,不信内存)。
	settled, err := protection.OrphanSnapshotsByTask(ctx, db, task.UID, protection.OrphanSnapshotReclaimed)
	if err != nil {
		t.Fatal(err)
	}
	if len(settled) != 1 || settled[0].UID != orphan.UID {
		t.Fatalf("reclaimed registrations = %+v, want exactly the injected orphan %s", settled, orphan.UID)
	}
	if !strings.Contains(settled[0].OutcomeNote, "usr-alice") {
		t.Fatalf("settle note %q must carry the authorized submitter", settled[0].OutcomeNote)
	}

	// 结果携带删除事实与孤儿出处(GC 形 result)。
	var result struct {
		Removed []string `json:"removed"`
		Orphans []string `json:"orphans"`
	}
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatalf("reclaim result is not GC-shaped: %v", err)
	}
	if len(result.Removed) != 1 || result.Removed[0] != reclaimSnapshotID ||
		len(result.Orphans) != 1 || result.Orphans[0] != reclaimSnapshotID {
		t.Fatalf("reclaim result = %+v, want removed+orphans [%s]", result, reclaimSnapshotID)
	}
}

// TestBackupReclaimWiringNoCandidatesTypedRefusal:零候选(无孤儿行)是
// typed PRECONDITION_REQUIRED 透传,不发明操作行。
func TestBackupReclaimWiringNoCandidatesTypedRefusal(t *testing.T) {
	apiSvc, _, _, db := newReclaimWiring(t)

	task, err := protection.CreateTask(context.Background(), db, protection.TaskSpec{
		Name: "manual", Source: "/srv/data", Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	rr := reclaimDo(t, apiSvc, http.MethodPost,
		"/api/v1/backup/tasks/"+task.UID+"/orphans/reclaim", "reclaim-test-session-alice",
		map[string]string{"Idempotency-Key": "reclaim-empty-1"})
	if rr.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("no-candidate reclaim = %d %s, want typed 428", rr.Code, rr.Body.String())
	}
	if env := reclaimEnvelope(t, rr); env.Code != errs.CodePreconditionRequired ||
		!strings.Contains(env.Message, "no unanchored orphan snapshots to reclaim") {
		t.Fatalf("no-candidate envelope = %+v", env)
	}
}
