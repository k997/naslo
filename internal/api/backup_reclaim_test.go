package api

// backup_reclaim_test.go — 孤儿回收与 GC 显式重提交动词的产品面接线
// (naslo-sfqdy)。ReclaimOrphans/ConfirmOrphanReclaim(naslo-vmbh1)与
// ResubmitGC/ConfirmGCResubmit(naslo-scbx.1)此前全仓仅测试调用——操
// 作员在生产无法触发,修复实际是死代码。本文件钉传输面形状:
//
//   - 提交腿照 handleSubmitRun 逐字同款:admin 角色门 → 幂等键形状
//     (必填 428、预算 422)→ surface(键转发进装配账本)→ 202 + 操作
//     行视图(受理≠完成);同键重放接回同一行,同键异请求 REUSED。
//   - 确认腿照 DANGEROUS confirm 纪律(trash purge / snapshot restore
//     同款):admin 角色门、无幂等键(op uid 即幂等把手)、提交人绑定
//     判定在域(他人确认 typed PERMISSION_DENIED 逐字透传)。
//   - 确认路由 op 寻址(snapshot restores/{opUid}/confirm 同构;提交
//     路由资源寻址、确认路由操作寻址的既有不对称在 snapshot 面已有
//     先例),本面零复制域绑定语义。
//
// 装配级竖切(真域 + 假引擎注入孤儿 OPEN 态 → 真 forget + 登记行
// RECLAIMED)在 internal/contentcore/backup_reclaim_wiring_test.go。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
)

// --- fake surface 的回收/重提交腿 -------------------------------------

// ReclaimOrphans 以 (principal, key) 账本实现回收提交腿(装配契约:同键
// 同请求重放已录操作行,同键异请求 typed REUSED;键绝不进域)。
func (f *fakeBackupSurface) ReclaimOrphans(_ context.Context, principal, taskUID, key string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reclaimCalls++
	f.lastReclaim.principal, f.lastReclaim.key, f.lastReclaim.taskUID = principal, key, taskUID
	digest := backupTestDigest("orphan-reclaim", taskUID)
	if e, ok := f.ledger[key]; ok {
		if e.kind != "orphan-reclaim" || e.digest != digest {
			return BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup-test: idempotency key was already used for a different request")
		}
		return e.opView, nil // 重放:已录结局,不再提交
	}
	if f.reclaimErr != nil {
		return BackupOperationView{}, f.reclaimErr
	}
	f.seq++
	view := f.reclaimView
	if view.UID == "" {
		view = BackupOperationView{
			UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindBackupOrphanReclaim,
			Target: taskUID, State: "queued", Danger: "DANGEROUS", Confirm: "PENDING",
		}
	}
	if f.ledger == nil {
		f.ledger = map[string]backupTestLedgerEntry{}
	}
	f.ledger[key] = backupTestLedgerEntry{kind: "orphan-reclaim", digest: digest, opView: view}
	return view, nil
}

// ConfirmOrphanReclaim 是确认腿的最小替身:逐字转发 (principal, opUid),
// canned 视图/typed 拒绝由测试注入(绑定判定在域,fake 不复制)。
func (f *fakeBackupSurface) ConfirmOrphanReclaim(_ context.Context, principal, opUID string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.confirmReclaimCalls++
	f.lastConfirmReclaim.principal, f.lastConfirmReclaim.opUID = principal, opUID
	if f.confirmReclaimErr != nil {
		return BackupOperationView{}, f.confirmReclaimErr
	}
	if f.confirmReclaimView.UID == "" {
		return BackupOperationView{
			UID: opUID, Kind: protection.KindBackupOrphanReclaim, Target: backupTestTask,
			State: "queued", Danger: "DANGEROUS", Confirm: "CONFIRMED",
		}, nil
	}
	return f.confirmReclaimView, nil
}

// ResubmitGC 以 (principal, key) 账本实现重提交腿;失败 OP 引用是语义
// 请求形状的一部分(同键换引用必 REUSED)。
func (f *fakeBackupSurface) ResubmitGC(_ context.Context, principal, taskUID, failedOpUID, key string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resubmitCalls++
	f.lastResubmit.principal, f.lastResubmit.key = principal, key
	f.lastResubmit.taskUID, f.lastResubmit.failedOpUID = taskUID, failedOpUID
	digest := backupTestDigest("gc-resubmit", taskUID, failedOpUID)
	if e, ok := f.ledger[key]; ok {
		if e.kind != "gc-resubmit" || e.digest != digest {
			return BackupOperationView{}, errs.E(errs.CodeIdempotencyKeyReused,
				"backup-test: idempotency key was already used for a different request")
		}
		return e.opView, nil // 重放:已录结局,不再提交
	}
	if f.resubmitErr != nil {
		return BackupOperationView{}, f.resubmitErr
	}
	f.seq++
	view := BackupOperationView{
		UID: fmt.Sprintf("op-%d", f.seq), Kind: protection.KindBackupGCResubmit,
		Target: taskUID, State: "queued", Danger: "DANGEROUS", Confirm: "PENDING",
	}
	if f.ledger == nil {
		f.ledger = map[string]backupTestLedgerEntry{}
	}
	f.ledger[key] = backupTestLedgerEntry{kind: "gc-resubmit", digest: digest, opView: view}
	return view, nil
}

// ConfirmGCResubmit 是重提交确认腿的最小替身(ConfirmOrphanReclaim 同形)。
func (f *fakeBackupSurface) ConfirmGCResubmit(_ context.Context, principal, opUID string) (BackupOperationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.confirmResubmitCalls++
	f.lastConfirmResubmit.principal, f.lastConfirmResubmit.opUID = principal, opUID
	if f.confirmResubmitErr != nil {
		return BackupOperationView{}, f.confirmResubmitErr
	}
	if f.confirmResubmitView.UID == "" {
		return BackupOperationView{
			UID: opUID, Kind: protection.KindBackupGCResubmit, Target: backupTestTask,
			State: "queued", Danger: "DANGEROUS", Confirm: "CONFIRMED",
		}, nil
	}
	return f.confirmResubmitView, nil
}

// --- 钉测 --------------------------------------------------------------

// newReclaimDeniedService 构造一个角色门拒绝的服务(非 admin 403 零触达
// 的钉);门形状与手动运行门同族(principalAdmin 适配)。
func newReclaimDeniedService(t *testing.T, f *backupFixture) *BackupService {
	t.Helper()
	svc, err := NewBackupService(BackupDeps{
		Surface:    f.surface,
		Sessions:   fakeBackupSessions{},
		Authorizer: f.authorizer,
		AdminAuthorize: func(p SessionPrincipal) error {
			return errs.E(errs.CodePermissionDenied,
				"backup: task administration verbs require the admin role", "principal", p.UID)
		},
		Now: func() time.Time { return time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("denied service: %v", err)
	}
	return svc
}

// deniedDo 经指定服务发请求(非 admin 腿需要换服务;backupDo 只走
// fixture 默认服务)。
func deniedDo(t *testing.T, svc *BackupService, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: backupTestSession})
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rr, req)
	return rr
}

// TestBackupOrphanReclaimSubmitConfirmShape:提交 202 + 已接纳的操作行
// (kind/state/danger/confirm 逐字),键逐字转发;同键重放接回同一行不
// 再提交;确认 200 回操作行视图且逐字转发 (principal, opUid)。
func TestBackupOrphanReclaimSubmitConfirmShape(t *testing.T) {
	f := newBackupFixture(t)

	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim", "",
		backupTestCookies(false), backupTestKeyHeaders("reclaim-key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("reclaim submit = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if f.surface.reclaimCalls != 1 || f.surface.lastReclaim.taskUID != backupTestTask ||
		f.surface.lastReclaim.principal != "usr-admin" || f.surface.lastReclaim.key != "reclaim-key-1" {
		t.Fatalf("surface reclaim calls = %d last = %+v", f.surface.reclaimCalls, f.surface.lastReclaim)
	}
	var view BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" || view.Kind != protection.KindBackupOrphanReclaim ||
		view.Target != backupTestTask || view.State != "queued" ||
		view.Danger != "DANGEROUS" || view.Confirm != "PENDING" {
		t.Fatalf("accepted reclaim view = %+v, want queued DANGEROUS PENDING operation", view)
	}

	// 同键重放:接回已录操作行,不再提交(幂等契约)。
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim", "",
		backupTestCookies(false), backupTestKeyHeaders("reclaim-key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("reclaim replay = %d, want 202", rec.Code)
	}
	var replay BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
		t.Fatal(err)
	}
	if replay.UID != view.UID {
		t.Fatalf("replay view uid = %s, want the recorded %s", replay.UID, view.UID)
	}

	// 确认腿:200 + 操作行视图;principal/opUid 逐字转发(绑定判定在域)。
	f.surface.confirmReclaimView = BackupOperationView{
		UID: view.UID, Kind: protection.KindBackupOrphanReclaim, Target: backupTestTask,
		State: "queued", Danger: "DANGEROUS", Confirm: "CONFIRMED",
	}
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/orphans/reclaim/"+view.UID+"/confirm", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reclaim confirm = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if f.surface.confirmReclaimCalls != 1 || f.surface.lastConfirmReclaim.principal != "usr-admin" ||
		f.surface.lastConfirmReclaim.opUID != view.UID {
		t.Fatalf("surface confirm calls = %d last = %+v",
			f.surface.confirmReclaimCalls, f.surface.lastConfirmReclaim)
	}
	var confirmed BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &confirmed); err != nil {
		t.Fatal(err)
	}
	if confirmed.Confirm != "CONFIRMED" || confirmed.UID != view.UID {
		t.Fatalf("confirm view = %+v, want the confirmed operation row", confirmed)
	}
}

// TestBackupOrphanReclaimGates:键形状门(必填 428)先于 surface;非
// admin 提交与确认都 403 零触达(部署级删除动词,与手动运行同权威)。
func TestBackupOrphanReclaimGates(t *testing.T) {
	f := newBackupFixture(t)

	// 缺键 → 428,surface 零触达。
	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing key = %d, want 428", rec.Code)
	}
	if f.surface.reclaimCalls != 0 {
		t.Fatal("a keyless reclaim reached the surface")
	}

	// 非 admin:提交 403 零触达。
	denied := newReclaimDeniedService(t, f)
	rr := deniedDo(t, denied, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim",
		map[string]string{HeaderIdempotencyKey: "k"})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin reclaim submit = %d, want 403", rr.Code)
	}
	if f.surface.reclaimCalls != 0 {
		t.Fatal("a non-admin reclaim submit reached the surface")
	}

	// 非 admin:确认 403 零触达。
	rr = deniedDo(t, denied, http.MethodPost,
		"/api/v1/backup/orphans/reclaim/op-reclaim-1/confirm", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin reclaim confirm = %d, want 403", rr.Code)
	}
	if f.surface.confirmReclaimCalls != 0 {
		t.Fatal("a non-admin reclaim confirm reached the surface")
	}
}

// TestBackupOrphanReclaimRefusalVerbatim:域 typed 拒绝逐字透传(无候选
// PRECONDITION_REQUIRED / 未知任务 NOT_FOUND / 他人确认
// PERMISSION_DENIED)——真实后端失败不返回伪成功。
func TestBackupOrphanReclaimRefusalVerbatim(t *testing.T) {
	f := newBackupFixture(t)

	f.surface.reclaimErr = errs.E(errs.CodePreconditionRequired,
		"no unanchored orphan snapshots to reclaim (the ledger already anchors every registered snapshot, or none is OPEN)",
		"uid", backupTestTask)
	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim", "",
		backupTestCookies(false), backupTestKeyHeaders("k"))
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("no-candidate reclaim = %d, want typed 428 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePreconditionRequired ||
		env.Message != "no unanchored orphan snapshots to reclaim (the ledger already anchors every registered snapshot, or none is OPEN)" {
		t.Fatalf("no-candidate envelope = %+v", env)
	}

	f.surface.reclaimErr = errs.E(errs.CodeNotFound, "backup task bkt-x not found")
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/bkt-x/orphans/reclaim", "",
		backupTestCookies(false), backupTestKeyHeaders("k"))
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("unknown task = %d, want typed 404", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodeNotFound {
		t.Fatalf("unknown task envelope = %+v", env)
	}

	f.surface.confirmReclaimErr = errs.E(errs.CodePermissionDenied,
		"orphan reclaim confirmation is bound to the submitting principal", "opUid", "op-reclaim-1")
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/orphans/reclaim/op-reclaim-1/confirm", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign confirm = %d, want typed 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePermissionDenied ||
		env.Message != "orphan reclaim confirmation is bound to the submitting principal" {
		t.Fatalf("foreign confirm envelope = %+v", env)
	}
}

// TestBackupGCResubmitSubmitConfirmShape:重提交腿与回收腿同构(同 admin
// 门 + 幂等键),失败 OP 引用逐字转发;同键换失败 OP 必 REUSED(引用是
// 语义请求形状的一部分);确认 200。
func TestBackupGCResubmitSubmitConfirmShape(t *testing.T) {
	f := newBackupFixture(t)

	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1", "",
		backupTestCookies(false), backupTestKeyHeaders("resubmit-key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("resubmit = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if f.surface.resubmitCalls != 1 || f.surface.lastResubmit.taskUID != backupTestTask ||
		f.surface.lastResubmit.failedOpUID != "op-failed-1" ||
		f.surface.lastResubmit.principal != "usr-admin" || f.surface.lastResubmit.key != "resubmit-key-1" {
		t.Fatalf("surface resubmit calls = %d last = %+v", f.surface.resubmitCalls, f.surface.lastResubmit)
	}
	var view BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Kind != protection.KindBackupGCResubmit || view.State != "queued" ||
		view.Danger != "DANGEROUS" || view.Confirm != "PENDING" {
		t.Fatalf("accepted resubmit view = %+v, want queued DANGEROUS PENDING operation", view)
	}

	// 同键重放:同一行。
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1", "",
		backupTestCookies(false), backupTestKeyHeaders("resubmit-key-1"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("resubmit replay = %d, want 202", rec.Code)
	}
	var replay BackupOperationView
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
		t.Fatal(err)
	}
	if replay.UID != view.UID {
		t.Fatalf("replay view uid = %s, want the recorded %s", replay.UID, view.UID)
	}

	// 同键异请求(换失败 OP 引用)→ REUSED,零新提交。
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-2", "",
		backupTestCookies(false), backupTestKeyHeaders("resubmit-key-1"))
	if rec.Code != errs.CodeIdempotencyKeyReused.HTTPStatus() {
		t.Fatalf("resubmit key reuse = %d %s, want typed 409", rec.Code, rec.Body.String())
	}
	if len(f.surface.ledger) != 1 {
		t.Fatalf("reused-key resubmit ledger entries = %d, want 1 (refusal before any new submission)", len(f.surface.ledger))
	}

	// 确认腿:200;(principal, opUid) 逐字转发。
	f.surface.confirmResubmitView = BackupOperationView{
		UID: view.UID, Kind: protection.KindBackupGCResubmit, Target: backupTestTask,
		State: "queued", Danger: "DANGEROUS", Confirm: "CONFIRMED",
	}
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/gc/resubmit/"+view.UID+"/confirm", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("resubmit confirm = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if f.surface.confirmResubmitCalls != 1 || f.surface.lastConfirmResubmit.principal != "usr-admin" ||
		f.surface.lastConfirmResubmit.opUID != view.UID {
		t.Fatalf("surface confirm calls = %d last = %+v",
			f.surface.confirmResubmitCalls, f.surface.lastConfirmResubmit)
	}
}

// TestBackupGCResubmitGates:键形状门与非 admin 门,与回收腿同判。
func TestBackupGCResubmitGates(t *testing.T) {
	f := newBackupFixture(t)

	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1", "",
		backupTestCookies(false), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing key = %d, want 428", rec.Code)
	}
	if f.surface.resubmitCalls != 0 {
		t.Fatal("a keyless resubmit reached the surface")
	}

	denied := newReclaimDeniedService(t, f)
	rr := deniedDo(t, denied, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1",
		map[string]string{HeaderIdempotencyKey: "k"})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin resubmit = %d, want 403", rr.Code)
	}
	rr = deniedDo(t, denied, http.MethodPost,
		"/api/v1/backup/gc/resubmit/op-resubmit-1/confirm", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin resubmit confirm = %d, want 403", rr.Code)
	}
	if f.surface.resubmitCalls != 0 || f.surface.confirmResubmitCalls != 0 {
		t.Fatal("a non-admin resubmit leg reached the surface")
	}
}

// TestBackupGCResubmitRefusalVerbatim:域 typed 拒绝逐字透传(retention
// 关闭 / 非 FAILED 原操作 / 他人确认)。
func TestBackupGCResubmitRefusalVerbatim(t *testing.T) {
	f := newBackupFixture(t)

	f.surface.resubmitErr = errs.E(errs.CodePreconditionRequired,
		"backup task has no retention policy; GC is disabled", "uid", backupTestTask)
	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1", "",
		backupTestCookies(false), backupTestKeyHeaders("k"))
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("retention-off resubmit = %d, want typed 428 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "backup task has no retention policy; GC is disabled" {
		t.Fatalf("retention-off envelope = %+v", env)
	}

	f.surface.resubmitErr = errs.E(errs.CodePreconditionRequired,
		"only a FAILED GC operation can be explicitly resubmitted; terminal replay and Settle own the other states",
		"state", "SUCCEEDED")
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/gc/resubmit/op-failed-1", "",
		backupTestCookies(false), backupTestKeyHeaders("k"))
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("non-failed resubmit = %d, want typed 428", rec.Code)
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodePreconditionRequired {
		t.Fatalf("non-failed envelope = %+v", env)
	}

	f.surface.confirmResubmitErr = errs.E(errs.CodePermissionDenied,
		"GC resubmit confirmation is bound to the submitting principal", "opUid", "op-resubmit-1")
	rec = f.backupDo(t, http.MethodPost,
		"/api/v1/backup/gc/resubmit/op-resubmit-1/confirm", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign confirm = %d, want typed 403 (body %s)", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Message != "GC resubmit confirmation is bound to the submitting principal" {
		t.Fatalf("foreign confirm envelope = %+v", env)
	}
}

// TestBackupReclaimRoutesRejectWrongMethod:未注册方法一律 405(mux
// method+path 模式的结构性答案)。
func TestBackupReclaimRoutesRejectWrongMethod(t *testing.T) {
	f := newBackupFixture(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/backup/tasks/" + backupTestTask + "/orphans/reclaim"},
		{http.MethodDelete, "/api/v1/backup/tasks/" + backupTestTask + "/orphans/reclaim"},
		{http.MethodGet, "/api/v1/backup/orphans/reclaim/op-1/confirm"},
		{http.MethodGet, "/api/v1/backup/tasks/" + backupTestTask + "/gc/resubmit/op-1"},
		{http.MethodGet, "/api/v1/backup/gc/resubmit/op-1/confirm"},
	} {
		rec := f.backupDo(t, tc.method, tc.path, "", backupTestCookies(false), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", tc.method, tc.path, rec.Code)
		}
	}
}

// TestBackupReclaimIdempotencyKeyBudget 钉键预算(422 先于 surface);与
// run 腿共用 requireIdempotencyKey 形状门。
func TestBackupReclaimIdempotencyKeyBudget(t *testing.T) {
	f := newBackupFixture(t)
	key := strings.Repeat("k", 201)
	rec := f.backupDo(t, http.MethodPost,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans/reclaim", "",
		backupTestCookies(false), map[string]string{HeaderIdempotencyKey: key})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized key = %d, want 422", rec.Code)
	}
	if f.surface.reclaimCalls != 0 {
		t.Fatal("an oversized-key reclaim reached the surface")
	}
}
