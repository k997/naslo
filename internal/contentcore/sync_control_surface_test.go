package contentcore

// sync_control_surface_test.go — 任务手动控制面的写后读回钉测(naslo-udunp①):
// PauseJob/ResumeJob 在域 CAS 落库后的应答必须是对该任务行的重读——
// 不把「不在 ListJobs 首页」当缺席(纪律 1:读回截断不是缺席证据)。
// 修前:读回只扫 ListMaxLimit(500)一页并线性找,目标行比首页更旧时
// 位已落库、应答恒 typed NOT_FOUND(admin 重试陷入 GetJob 成功→CAS 再赢
// →读回再 miss 的循环)。

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/sqlite"
)

// newSyncControlSurface 构一个只有域库存缝的控制面(setJobPaused 不触
// engine;可见性门不在本面)。
func newSyncControlSurface(t *testing.T) syncSurface {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return syncSurface{store: domainsync.NewStore(db), db: db}
}

func createSyncControlJob(t *testing.T, store *domainsync.Store, uid string) string {
	t.Helper()
	job, err := store.CreateJob(context.Background(), uid, domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    domainsync.EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      domainsync.DirectionONE_WAY,
		ConflictPolicy: domainsync.ConflictFAIL,
		DeletePolicy:   domainsync.DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create job %s: %v", uid, err)
	}
	return job.UID
}

// TestPauseResumeAnswersBeyondFirstListPage:目标行不在首页(整页 500 行
// 更新的 filler 之后才轮到它)时,pause/resume 仍答落定后的摘要,不是
// typed NOT_FOUND;写后必观察顺带断言位确实已落库(现象的前半)。
func TestPauseResumeAnswersBeyondFirstListPage(t *testing.T) {
	surface := newSyncControlSurface(t)
	store := surface.store
	ctx := context.Background()

	target := createSyncControlJob(t, store, "syncjob-target-oldest")
	for i := 0; i < domainsync.ListMaxLimit; i++ {
		createSyncControlJob(t, store, fmt.Sprintf("syncjob-filler-%04d", i))
	}

	out, pauseErr := surface.PauseJob(ctx, "usr-admin", target)
	// 写后必观察:CAS 已提交,暂停位在库——应答失败也不是「没暂停」。
	row, err := store.GetJob(ctx, target)
	if err != nil || !row.Paused {
		t.Fatalf("pause bit not committed: row=%+v err=%v", row, err)
	}
	// 应答必须是落定后的摘要,不是 typed NOT_FOUND。
	if pauseErr != nil {
		t.Fatalf("PauseJob of an off-first-page job = %v, want the committed summary", pauseErr)
	}
	if !out.Paused || out.UID != target {
		t.Fatalf("PauseJob summary = %+v, want paused=true uid=%s", out, target)
	}

	// 恢复同一形状。
	back, resumeErr := surface.ResumeJob(ctx, "usr-admin", target)
	row2, err := store.GetJob(ctx, target)
	if err != nil || row2.Paused {
		t.Fatalf("resume bit not committed: row=%+v err=%v", row2, err)
	}
	if resumeErr != nil {
		t.Fatalf("ResumeJob of an off-first-page job = %v, want the committed summary", resumeErr)
	}
	if back.Paused || back.UID != target {
		t.Fatalf("ResumeJob summary = %+v, want paused=false uid=%s", back, target)
	}
}
