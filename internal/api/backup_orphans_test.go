package api

// backup_orphans_test.go — 孤儿快照读面钉测(naslo-y7nqz):任务详情投影
// OPEN 孤儿(数量/发现时间/处置状态),读取复用任务恢复点的既有授权链。
//
// 裁决形状:GET /api/v1/backup/tasks/{taskUid}/orphans 是独立投影段(孤儿
// 不是恢复点,绝不混入 points 列表),读门与 handleListPoints 同门同授权
// 器(AuthorizeTaskPointsRead——路径任务按捕获根归因 files.read,应用任务
// 收 admin);拒绝语义照快照列表的授权先例(naslo-xdp3「全不可读为空列
// 表」)逐字同判:PERMISSION_DENIED 与 NOT_FOUND 都按「不可见」处理——
// 未授权主体与未知任务同一答词(200 + 诚实空段),不泄露任务在册事实;
// 门的其他 typed 错误(证据通道失效)如实上抛,不当过滤也不放行。

import (
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// TestBackupOrphansReadFaceAuthorization 钉读面授权链与不可见答词(修前
// 红:路由缺席——404 是本测试的红信号)。
func TestBackupOrphansReadFaceAuthorization(t *testing.T) {
	f := newBackupFixture(t)
	path := "/api/v1/backup/tasks/" + backupTestTask + "/orphans"

	// 会话门:无 cookie → 401(与 points 同门姿势;路由缺席时这里是
	// 404——红)。
	rec := f.backupDo(t, http.MethodGet, path, "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("orphans without session = %d %s, want 401", rec.Code, rec.Body.String())
	}

	// 授权门复用恢复点枚举链:门先于域调用,寻址逐字(principal+taskUid)。
	f.authorizer.refuseTask = true
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("denied orphans = %d %s, want 200 honest empty (naslo-xdp3 同判:拒绝不泄露存在性)",
			rec.Code, rec.Body.String())
	}
	denyBody := rec.Body.String()
	if f.authorizer.lastTask.usr != "usr-admin" || f.authorizer.lastTask.taskUID != backupTestTask {
		t.Fatalf("orphans gate addressing = %+v", f.authorizer.lastTask)
	}
	f.authorizer.refuseTask = false

	// 未知任务与未授权主体同一答词(NOT_FOUND 按「不可见」处理,反枚举)。
	f.authorizer.notFoundTask = true
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown-task orphans = %d %s, want 200 (与拒绝同一答词)", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); body != denyBody {
		t.Fatalf("unknown task answer %q differs from the denied answer %q — existence leak", body, denyBody)
	}
	f.authorizer.notFoundTask = false

	// 空段信封逐字:空集是 [](不是 null)、openCount 是 0(canonical 全文)。
	if denyBody != `{"taskUid":"`+backupTestTask+`","orphans":[],"openCount":0}` {
		t.Fatalf("empty orphan segment body = %s", denyBody)
	}

	// 证据通道失效如实上抛(不当过滤也不放行)。
	f.authorizer.evidenceChannelErr = errs.E(errs.CodeInternal, "backup-test: evidence channel failed")
	rec = f.backupDo(t, http.MethodGet, path, "", backupTestCookies(false), nil)
	if rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("channel-failure orphans = %d %s, want typed passthrough", rec.Code, rec.Body.String())
	}
	if env := backupTestEnvelope(t, rec); env.Code != errs.CodeInternal ||
		env.Message != "backup-test: evidence channel failed" {
		t.Fatalf("channel-failure envelope = %+v", env)
	}
	f.authorizer.evidenceChannelErr = nil
}

// TestBackupOrphansProjectionPin 钉投影段信封(canonical JSON 全文):
// OPEN 行携带发现时间与诊断 runKey、RECLAIMED 历史行携带结算注记、slot
// 省略 = 手动运行、note 省略 = 未结算;openCount 逐字透传(openCount 的
// 派生由装配层以域常量计数,装配级钉测在 contentcore);空读面照常
// 200 + [](事实缺席不是错误);寻址逐字到达读面。
func TestBackupOrphansProjectionPin(t *testing.T) {
	f := newBackupFixture(t)
	f.surface.orphans = []BackupOrphanView{
		{
			UID:          "bos-9a8b7c6d5e4f0123456789",
			SnapshotID:   strings.Repeat("ef", 32),
			RunKey:       backupTestTask + "@manual-2",
			DiscoveredAt: "2026-11-18T08:00:00.000000000Z",
			State:        "RECLAIMED",
			Note:         "reclaimed by usr-alice (operation op-1)",
		},
		{
			UID:          "bos-0f1e2d3c4b5a697812345678",
			SnapshotID:   strings.Repeat("cd", 32),
			Slot:         "hourly",
			RunKey:       backupTestTask + "@2026-11-19T09:00:00Z",
			DiscoveredAt: "2026-11-19T09:05:00.000000000Z",
			State:        "OPEN",
		},
	}
	f.surface.orphansOpen = 1

	rec := f.backupDo(t, http.MethodGet,
		"/api/v1/backup/tasks/"+backupTestTask+"/orphans", "", backupTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("orphans status = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if f.surface.lastOrphansUID != backupTestTask {
		t.Fatalf("orphan read addressing = %q, want the addressed task verbatim", f.surface.lastOrphansUID)
	}
	want := BackupOrphansEnvelope()
	b, err := jsonx.CanonicalJSON(want)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != string(b) {
		t.Fatalf("orphans body = %s, want canonical %s", rec.Body.String(), b)
	}
}

// BackupOrphansEnvelope 是 TestBackupOrphansProjectionPin 的期望信封
// (wire 形状:taskUid 寻址回显、orphans 行 uid/snapshotId/slot/runKey/
// discoveredAt/state/note、openCount)。信封结构独立声明(字段序与生产
// 应答一致)——canonical 全文钉的是 wire 顺序本身,生产行类型逐字段
// 复用以保持镜像。
func BackupOrphansEnvelope() struct {
	TaskUID   string             `json:"taskUid"`
	Orphans   []BackupOrphanView `json:"orphans"`
	OpenCount int                `json:"openCount"`
} {
	return struct {
		TaskUID   string             `json:"taskUid"`
		Orphans   []BackupOrphanView `json:"orphans"`
		OpenCount int                `json:"openCount"`
	}{
		TaskUID: backupTestTask,
		Orphans: []BackupOrphanView{
			{
				UID:          "bos-9a8b7c6d5e4f0123456789",
				SnapshotID:   strings.Repeat("ef", 32),
				RunKey:       backupTestTask + "@manual-2",
				DiscoveredAt: "2026-11-18T08:00:00.000000000Z",
				State:        "RECLAIMED",
				Note:         "reclaimed by usr-alice (operation op-1)",
			},
			{
				UID:          "bos-0f1e2d3c4b5a697812345678",
				SnapshotID:   strings.Repeat("cd", 32),
				Slot:         "hourly",
				RunKey:       backupTestTask + "@2026-11-19T09:00:00Z",
				DiscoveredAt: "2026-11-19T09:05:00.000000000Z",
				State:        "OPEN",
			},
		},
		OpenCount: 1,
	}
}
