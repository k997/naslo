package files

// archive_authorize_test.go — 归档面授权收敛钉测(naslo-df5ix)。
//
// 缺口:OpenArchive/SettleArchive/执行 handle 对 manifest.Members 逐成员
// 调全链 Authorize(≈4-6 SQL+syscall),而授权模型根粒度——同请求内
// 65536 次重复求值 65535 次恒等;状态轮询与 GET/HEAD/Range 都过
// OpenArchive,单用户可饱和全局单写控制库。
//
// 修复钉:单请求面的授权调用数与成员数无关(根段 AuthorizeRoot 每次
// 请求一次;成员级路径粒度只属于内核腿,构建在自己的钉扎根上逐成员
// kernelAsk)。逐成员内核拒绝路径仍红(安全不降)。
import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/platform/faccess"
	"naslo/internal/testutil"
)

// TestArchiveStatusRequestAuthorizeRootBound 是上界钉:1e4 成员归档的一次
// 状态请求恰好一次根段调用、零全链调用——SQL 次数与成员数无关。
func TestArchiveStatusRequestAuthorizeRootBound(t *testing.T) {
	const memberCount = 10000
	rootPath := t.TempDir()
	for i := 0; i < memberCount; i++ {
		if err := os.WriteFile(filepath.Join(rootPath, fmt.Sprintf("member-%05d.txt", i)), []byte("m"), 0o600); err != nil {
			t.Fatalf("write member %d: %v", i, err)
		}
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	db := testutil.OpenControlClone(t)
	auth := &countingArchiveAuthorizer{}
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: auth, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })

	items := make([]ArchiveItem, 0, memberCount)
	for i := 0; i < memberCount; i++ {
		rel := fmt.Sprintf("member-%05d.txt", i)
		info, present, err := root.Stat(rel)
		if err != nil || !present {
			t.Fatalf("stat member %s: present=%v err=%v", rel, present, err)
		}
		items = append(items, ArchiveItem{Path: rel, Dev: info.Identity.Dev, Ino: info.Identity.Ino})
	}
	req := ArchiveRequest{Principal: "user-1", RootID: testRootID, Items: items,
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, IdempotencyKey: "archive-bound-key"}
	op, uid, err := svc.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateSucceeded {
		t.Fatalf("archive operation state=%s error=%s", completed.State, completed.ErrorMessage)
	}

	// 单请求上界:一次 OpenArchive(状态/GET/HEAD/Range 的公共面)恰好
	// 一次根段求值、零全链调用(旧实现此处是 1e4 次全链)。
	rootBefore := auth.rootCalls.Load()
	fullBefore := auth.fullCalls.Load()
	snapshot, err := svc.OpenArchive(context.Background(), "user-1", uid)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}
	if got := auth.rootCalls.Load() - rootBefore; got != 1 {
		t.Fatalf("OpenArchive AuthorizeRoot calls = %d, want exactly 1 (root-granular per-request bound)", got)
	}
	if got := auth.fullCalls.Load() - fullBefore; got != 0 {
		t.Fatalf("OpenArchive full Authorize calls = %d, want 0 (no per-member DB re-evaluation)", got)
	}
	body := make([]byte, snapshot.Size)
	if _, err := snapshot.Reader.ReadAt(body, 0); err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("read immutable archive: %v", err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveKernelAskLegs 钉成员级内核腿的三态:ProvenYes 放行、ProvenNo
// typed 拒绝(内核拒绝路径仍红,安全不降)、Unknown fail-closed。
// ProvenNo 腿的前提是「内核对当前调用方真的拒」:特权身份(容器/CI root
// 的 CAP_DAC_OVERRIDE)覆盖 DAC,chmod-000 问询返回 ProvenYes,拒绝前提
// 在该环境不可复现(naslo-6tbiy)。前提探针按 faccess 包 euid 先例显式
// skip 带观测结局(内核 DAC 事实的门,不是测试放水);探针命中 ProvenNo
// 的环境(开发机)硬钉原样保留。该腿挪到末尾,skip 不吞其余腿。
func TestArchiveKernelAskLegs(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "readable.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	deniedPath := filepath.Join(rootPath, "denied.txt")
	if err := os.WriteFile(deniedPath, []byte("secret"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(deniedPath, 0o600) })
	deniedProvable := false
	if v, _ := faccess.Access(deniedPath, faccess.ModeRead); v == faccess.ProvenNo {
		deniedProvable = true
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := kernelAsk(root, "readable.txt", faccess.ModeRead); err != nil {
		t.Fatalf("readable member refused: %v", err)
	}
	if err := kernelAsk(root, "vanished.txt", faccess.ModeRead); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("kernel-unknown member (ENOENT): want fail-closed PermissionDenied, got %v", err)
	}
	if err := kernelAsk(root, "", faccess.ModeRead); err != nil {
		t.Fatalf("empty rel must be a no-op: %v", err)
	}
	if !deniedProvable {
		v, _ := faccess.Access(deniedPath, faccess.ModeRead)
		t.Skipf("kernel DAC denial not producible for this caller (chmod-000 read ask = %s; privileged caller overrides DAC, same euid gate as the faccess package precedent): the ProvenNo leg is skipped, not silently passed", v)
	}
	if err := kernelAsk(root, "denied.txt", faccess.ModeRead); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("kernel-denied member: want typed PermissionDenied, got %v", err)
	}
}
