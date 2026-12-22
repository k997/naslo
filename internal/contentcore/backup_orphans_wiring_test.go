package contentcore

// backup_orphans_wiring_test.go — 孤儿快照读面的装配级竖切(naslo-y7nqz
// 验收):真 backupSurface(域投影 ListOrphans)+ 真 api 路由 + 真域行。
// 注入 OPEN/RECLAIMED/PROVEN_ABSENT/ANCHORED 四行登记,读面必须投影前三
// 行(OPEN 是活泄漏,终态两行是审计史;ANCHORED 是账本镜像——那些快照
// 已是恢复点,入读面就是谎报泄漏),openCount 以域常量计数,孤儿绝不混
// 入 points 投影(独立段)。
//
// 未授权不泄露存在性的真链钉:真 backupAuthorizerGate(control clone 无
// Storage 绑定,任务源不可归因 → 任何主体 PERMISSION_DENIED;未知任务 →
// protection.GetTask typed NOT_FOUND)——两腿同一答词(200 + 诚实空段),
// 不泄露任务在册事实(naslo-xdp3「全不可读为空列表」逐字同判)。授权可
// 见腿用 reclaimTestAuthorizer 恒放行替身(files.read 判定链本体已由
// zcpo/overview_readauthz 钉测覆盖,本文件不重复)。

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/protection"
	"naslo/internal/testutil"
)

// TestBackupOrphansWiringProjection:装配级注入孤儿 → API 投影可见(授权
// 主体);非 OPEN 行历史可见;ANCHORED 不入读面;openCount 只数 OPEN;
// points 投影零混入。
func TestBackupOrphansWiringProjection(t *testing.T) {
	apiSvc, _, _, db := newReclaimWiring(t)
	ctx := context.Background()

	task, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "manual", Source: "/srv/data", Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	register := func(runKey, id string) protection.OrphanSnapshot {
		t.Helper()
		row, err := protection.OpenOrphanSnapshot(ctx, db, task.UID, runKey, "",
			protection.TagFor(protection.PointUIDFor(runKey)), id)
		if err != nil {
			t.Fatalf("OpenOrphanSnapshot %s: %v", runKey, err)
		}
		return row
	}
	// 按序登记:发现时间随插入序单调,读面发现序旧→新即此序。
	openRow := register(task.UID+"@manual-run-1", reclaimSnapshotID)
	reclaimedRow := register(task.UID+"@manual-run-2", strings.Repeat("cd", 32))
	absentRow := register(task.UID+"@manual-run-3", strings.Repeat("ef", 32))
	anchoredRow := register(task.UID+"@manual-run-4", strings.Repeat("12", 32))
	if _, err := protection.SettleOrphanSnapshot(ctx, db, reclaimedRow.UID,
		protection.OrphanSnapshotReclaimed, "reclaimed by usr-alice (operation op-1)"); err != nil {
		t.Fatalf("settle RECLAIMED: %v", err)
	}
	if _, err := protection.SettleOrphanSnapshot(ctx, db, absentRow.UID,
		protection.OrphanSnapshotProvenAbsent, "engine re-list proved absence"); err != nil {
		t.Fatalf("settle PROVEN_ABSENT: %v", err)
	}
	if _, err := protection.SettleOrphanSnapshot(ctx, db, anchoredRow.UID,
		protection.OrphanSnapshotAnchored, ""); err != nil {
		t.Fatalf("settle ANCHORED: %v", err)
	}

	rec := reclaimDo(t, apiSvc, http.MethodGet,
		"/api/v1/backup/tasks/"+task.UID+"/orphans", "reclaim-test-session-alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("orphans read = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var view struct {
		TaskUID string `json:"taskUid"`
		Orphans []struct {
			UID          string `json:"uid"`
			SnapshotID   string `json:"snapshotId"`
			Slot         string `json:"slot"`
			RunKey       string `json:"runKey"`
			DiscoveredAt string `json:"discoveredAt"`
			State        string `json:"state"`
			Note         string `json:"note"`
		} `json:"orphans"`
		OpenCount int `json:"openCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode orphans body %q: %v", rec.Body.String(), err)
	}
	if view.TaskUID != task.UID || view.OpenCount != 1 {
		t.Fatalf("orphan segment envelope = taskUid %s openCount %d, want %s/1 (only the OPEN row is a live leak)",
			view.TaskUID, view.OpenCount, task.UID)
	}
	if len(view.Orphans) != 3 {
		t.Fatalf("orphan rows = %+v, want exactly the 3 non-anchored registrations", view.Orphans)
	}
	want := []struct{ uid, snapshotID, state, note string }{
		{openRow.UID, reclaimSnapshotID, protection.OrphanSnapshotOpen, ""},
		{reclaimedRow.UID, reclaimedRow.SnapshotID, protection.OrphanSnapshotReclaimed,
			"reclaimed by usr-alice (operation op-1)"},
		{absentRow.UID, absentRow.SnapshotID, protection.OrphanSnapshotProvenAbsent,
			"engine re-list proved absence"},
	}
	for i, w := range want {
		row := view.Orphans[i]
		if row.UID != w.uid || row.SnapshotID != w.snapshotID || row.State != w.state || row.Note != w.note {
			t.Fatalf("orphan row %d = %+v, want uid %s snapshot %s state %s note %q (discovery order)",
				i, row, w.uid, w.snapshotID, w.state, w.note)
		}
		if row.RunKey == "" || row.DiscoveredAt == "" {
			t.Fatalf("orphan row %d misses the runKey/discoveredAt diagnostics: %+v", i, row)
		}
	}
	if strings.Contains(rec.Body.String(), anchoredRow.UID) {
		t.Fatalf("ANCHORED row (ledger mirror) leaked into the orphan face: %s", rec.Body.String())
	}

	// 独立段纪律:points 投影绝不携带孤儿登记行(孤儿不是恢复点)。
	rec = reclaimDo(t, apiSvc, http.MethodGet,
		"/api/v1/backup/tasks/"+task.UID+"/points", "reclaim-test-session-alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("points read = %d %s, want 200", rec.Code, rec.Body.String())
	}
	for _, leak := range []string{openRow.SnapshotID, reclaimedRow.SnapshotID, absentRow.SnapshotID} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("orphan snapshot %s leaked into the points projection: %s", leak, rec.Body.String())
		}
	}
}

// TestBackupOrphansWiringInvisibleWithRealGate:真 backupAuthorizerGate 下
// 未授权主体(任务源不可归因 → 任何主体都被判权链拒绝)与未知任务
// (GetTask typed NOT_FOUND)同一答词——200 + 诚实空段,不泄露任务在册
// 事实。授权链是恢复点枚举的同一链(AuthorizeTaskPointsRead),判定链本
// 体(storageAttribution 归因 + files.read)由 zcpo 钉测覆盖。
func TestBackupOrphansWiringInvisibleWithRealGate(t *testing.T) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	t.Cleanup(func() { db.Close() })
	engine := &reclaimTestEngine{present: map[string]bool{}}
	svc, err := protection.NewService(db, engine, protection.Config{PollInterval: 15 * time.Millisecond})
	if err != nil {
		t.Fatalf("protection NewService: %v", err)
	}
	apiSvc, err := api.NewBackupService(api.BackupDeps{
		Surface:        backupSurface{db: db, svc: svc, ledger: newBackupSubmitLedger()},
		Sessions:       reclaimTestSessions{},
		Authorizer:     backupAuthorizerGate{auth: filesAuthorizer{db: db}, db: db},
		AdminAuthorize: func(api.SessionPrincipal) error { return nil },
		Now:            func() time.Time { return time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("backup api service: %v", err)
	}

	task, err := protection.CreateTask(context.Background(), db, protection.TaskSpec{
		Name: "manual", Source: "/srv/data", Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 存在的任务 + 不可归因源:判权链对任何主体 PERMISSION_DENIED →
	// 「不可见」(200 + 空段),不是 403。
	rec := reclaimDo(t, apiSvc, http.MethodGet,
		"/api/v1/backup/tasks/"+task.UID+"/orphans", "reclaim-test-session-alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unauthorized orphans = %d %s, want 200 honest empty", rec.Code, rec.Body.String())
	}
	hidden := rec.Body.String()
	if hidden != `{"taskUid":"`+task.UID+`","orphans":[],"openCount":0}` {
		t.Fatalf("unauthorized orphan segment body = %s", hidden)
	}

	// 未知任务:typed NOT_FOUND 同样「不可见」——与未授权主体同一答词
	//(同一状态码、同一空段形状;taskUid 是问句自己的回显,不是服务端
	// 事实——剥掉回显后两答必须逐字节相同,反枚举探针分不出任务在不在
	// 册)。
	rec = reclaimDo(t, apiSvc, http.MethodGet,
		"/api/v1/backup/tasks/bkt-nonexistent-orphans/orphans", "reclaim-test-session-alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown-task orphans = %d %s, want 200", rec.Code, rec.Body.String())
	}
	stripEcho := func(body, uid string) string {
		return strings.ReplaceAll(body, uid, "<echo>")
	}
	if body := rec.Body.String(); stripEcho(body, "bkt-nonexistent-orphans") != stripEcho(hidden, task.UID) {
		t.Fatalf("unknown task answer %q differs from the denied answer %q — existence leak", body, hidden)
	}
}
