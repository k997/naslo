//go:build linux

package contentcore

// archive_adapter_test.go — 生产 filesArchiveGatewayAdapter 的投影钉测
// (naslo-sa08i):api 层的同形副本(filesArchiveDomainGateway)有 HTTP 竖切,
// 但生产适配器本体此前零 CI 内测试(唯一引用在 cmd/nasd-e2e,不在 CI)——
// 胶水层的字段投影(Done/Total→ProgressDone/Total、ETag、SavedPath 等)
// 漂移不红任何测试。本文件在真域 ArchiveService(真库+真文件系统+真
// runner)之上直接钉生产适配器的三动词投影。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"syscall"

	"naslo/internal/testutil"
)

type archiveAdapterRoots struct{ path string }

func (r archiveAdapterRoots) RootPath(context.Context, string) (string, error) { return r.path, nil }
func (r archiveAdapterRoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string{"sp1": r.path}, nil
}

type archiveAdapterAllowAll struct{}

func (archiveAdapterAllowAll) Authorize(context.Context, string, string, string, string) error {
	return nil
}

func (archiveAdapterAllowAll) AuthorizeRoot(context.Context, string, string, string) error {
	return nil
}

// TestFilesArchiveGatewayAdapterProjection 提交→终态→打开全链走生产适配
// 器,断言每个投影字段与域事实一致(修前红面:Done/Total 错位、ETag 或
// SavedPath 丢失均不红)。
func TestFilesArchiveGatewayAdapterProjection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "report.txt"), []byte("adapter projection payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(root, "docs", "report.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dev, ino := int64(fi.Sys().(*syscall.Stat_t).Dev), int64(fi.Sys().(*syscall.Stat_t).Ino)

	db := testutil.OpenControlClone(t)
	archives, err := files.NewArchiveService(db, files.ArchiveConfig{
		Roots:      archiveAdapterRoots{path: root},
		Authorizer: archiveAdapterAllowAll{},
		SpoolRoot:  filepath.Join(t.TempDir(), "archive-spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := archives.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := runner.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer runner.Stop(context.WithoutCancel(t.Context()))

	adapter := filesArchiveGatewayAdapter{svc: archives}
	ctx := context.Background()
	sub, err := adapter.SubmitArchive(ctx, api.FilesArchiveSubmitRequest{
		Principal: "alice", RootID: "sp1",
		Items:  []api.FilesArchiveItem{{Path: "docs/report.txt", Dev: dev, Ino: ino}},
		Format: "zip", OutputMode: "download", IdempotencyKey: "adapter-projection-1",
	})
	if err != nil {
		t.Fatalf("SubmitArchive: %v", err)
	}
	if sub.UID == "" || sub.OperationID == "" {
		t.Fatalf("submission = %+v, want uid and operationId", sub)
	}
	// 等终态(真生成毫秒级;轮询 SettleArchive 的时间预算与 api e2e 同档)。
	deadline := time.Now().Add(10 * time.Second)
	var snap api.FilesArchiveSnapshot
	for time.Now().Before(deadline) {
		snap, err = adapter.OpenArchive(ctx, "alice", sub.UID)
		if err == nil && snap.State != string(operation.StateRunning) && snap.State != string(operation.StateQueued) {
			break
		}
		if err != nil && !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("OpenArchive: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil || snap.State != string(operation.StateSucceeded) {
		t.Fatalf("archive state = %+v err=%v, want SUCCEEDED", snap, err)
	}
	// 投影字段逐一与域事实核对:进度收口、快照身份与域行一致、下载模式
	// 回读、字节面可读且 ETag 在场(域 ETag 是内容摘要,适配器不得丢失)。
	if snap.ProgressDone != 1 || snap.ProgressTotal != 1 {
		t.Fatalf("progress projection = %d/%d, want 1/1", snap.ProgressDone, snap.ProgressTotal)
	}
	if snap.UID != sub.UID || snap.OperationID != sub.OperationID {
		t.Fatalf("snapshot identity = %s/%s, want %s/%s", snap.UID, snap.OperationID, sub.UID, sub.OperationID)
	}
	if snap.Format != "zip" || snap.OutputMode != "download" {
		t.Fatalf("format/outputMode projection = %q/%q", snap.Format, snap.OutputMode)
	}
	if snap.Size == 0 || snap.ETag == "" || snap.Reader == nil || snap.Close == nil {
		t.Fatalf("download projection incomplete: %+v", snap)
	}
	buf := make([]byte, snap.Size)
	if _, err := snap.Reader.ReadAt(buf, 0); err != nil {
		t.Fatalf("read snapshot bytes: %v", err)
	}
	if err := snap.Close(); err != nil {
		t.Fatalf("close snapshot: %v", err)
	}
	// SettleArchive 是中断操作的重观察入口:对已结算操作按域裁决 typed
	// 拒绝,适配器逐字透传(投影契约的另一半——错误面零改写)。
	if _, err := adapter.SettleArchive(ctx, "alice", sub.UID); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("SettleArchive on a settled operation = %v, want the domain's typed DEPENDENCY_BLOCKED verbatim", err)
	}
}
