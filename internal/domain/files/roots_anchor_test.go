//go:build linux

package files

// roots_anchor_test.go — 写面根打开的身份锚核对(naslo-m3p0i)。读面的
// 同场景钉在 contentcore(root_identity_test.go);本文件钉写面三件事:
//   - 钉扎到的根不是账本登记的那个对象时,根打开即 typed 拒绝,替身
//     目录零触碰(不建目录、不建保留段);
//   - 寻址源不提供身份半边(测试替身)或该根无目录锚时,行为不随本票
//     改变(对照组);
//   - 启动清扫腿遇替身根跳过:其保留段不属于本系统,有终态账本依据的
//     残料也不清——身份恢复(锚与对象重新一致)后照常回收。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// anchoredRootResolver 是带身份半边的寻址替身:路径表 + 锚表(两表均可
// 在测试中原地改,模拟绑定行与目录身份各自变化)。
type anchoredRootResolver struct {
	paths   map[string]string
	anchors map[string]RootAnchor
}

func (a *anchoredRootResolver) RootPath(_ context.Context, rootID string) (string, error) {
	p, ok := a.paths[rootID]
	if !ok || p == "" {
		return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	return p, nil
}

func (a *anchoredRootResolver) RootPaths(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(a.paths))
	for k, v := range a.paths {
		out[k] = v
	}
	return out, nil
}

func (a *anchoredRootResolver) RootAnchor(_ context.Context, rootID string) (RootAnchor, bool, error) {
	anchor, ok := a.anchors[rootID]
	return anchor, ok, nil
}

// identityOfDir 读一个目录此刻的 dev:ino,铸成账本锚。
func identityOfDir(t *testing.T, dir string) RootAnchor {
	t.Helper()
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}
	defer root.Close()
	id := root.Identity()
	return RootAnchor{Dev: id.Dev, Ino: id.Ino}
}

func wantDriftRefusal(t *testing.T, err error) {
	t.Helper()
	if !errs.Is(err, errs.CodeDependencyBlocked) || !isRootIdentityDrift(err) {
		t.Fatalf("a stand-in root must be refused with DEPENDENCY_BLOCKED/ROOT_IDENTITY_DRIFT, got %v", err)
	}
}

// TestOpenStorageRootRefusesStandInRoot:登记的目录在同路径被换掉之后
// (原目录挪走、原地新建),写面的根打开必须 typed 拒绝;账本锚与钉扎对象
// 一致、或寻址源无身份半边/无锚时照常打开(行为不变)。
func TestOpenStorageRootRefusesStandInRoot(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	dir := filepath.Join(base, "media")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	registered := identityOfDir(t, dir)

	roots := &anchoredRootResolver{
		paths:   map[string]string{testRootID: dir},
		anchors: map[string]RootAnchor{testRootID: registered},
	}
	if _, release, err := openStorageRoot(ctx, roots, testRootID); err != nil {
		t.Fatalf("identity held: open must succeed, got %v", err)
	} else {
		release()
	}

	// 同路径换目录。
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := openStorageRoot(ctx, roots, testRootID)
	wantDriftRefusal(t, err)

	// 对照:寻址源没有身份半边——无可核对事实,照常打开。
	if _, release, err := openStorageRoot(ctx, mapRootResolver{testRootID: dir}, testRootID); err != nil {
		t.Fatalf("resolver without the anchor half keeps serving, got %v", err)
	} else {
		release()
	}
	// 对照:该根无目录锚(托管空间)——照常打开。
	delete(roots.anchors, testRootID)
	if _, release, err := openStorageRoot(ctx, roots, testRootID); err != nil {
		t.Fatalf("a root without a directory anchor keeps serving, got %v", err)
	} else {
		release()
	}
	// 账本随事实更新(锚重新等于当前对象)——恢复服务。
	roots.anchors[testRootID] = identityOfDir(t, dir)
	if _, release, err := openStorageRoot(ctx, roots, testRootID); err != nil {
		t.Fatalf("re-confirmed anchor must serve, got %v", err)
	} else {
		release()
	}
}

// TestWriteVerbsNeverTouchStandInRoot:替身根上的写动词在根打开处即被拒,
// 替身目录里不留下任何东西(不建目录、不建保留段)。
func TestWriteVerbsNeverTouchStandInRoot(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	dir := filepath.Join(base, "media")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleAnchor := RootAnchor{Dev: 1, Ino: 1} // 不是任何真实目录的身份
	roots := &anchoredRootResolver{
		paths:   map[string]string{testRootID: dir},
		anchors: map[string]RootAnchor{testRootID: staleAnchor},
	}
	f := newFilesFixture(t, Config{Roots: roots})

	if _, err := f.svc.Mkdir(ctx, "alice", testRootID, "newdir"); err == nil {
		_ = os.RemoveAll(filepath.Join(dir, "newdir")) // 修前红路径的现场清理
		t.Fatal("mkdir on a stand-in root must be refused")
	} else {
		wantDriftRefusal(t, err)
	}
	if _, err := f.svc.CreateFile(ctx, "alice", testRootID, "newfile.txt"); err != nil {
		wantDriftRefusal(t, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("the stand-in directory was touched: %v", names)
	}
}

// TestSweepTerminalStagingSkipsStandInRoot:有终态账本依据的残料在替身根
// 上也不清(保留段不属于本系统),清扫腿不报错、零计数;锚与对象重新一致
// 后照常回收(证明残料本身是可回收的,跳过来自身份核对)。
func TestSweepTerminalStagingSkipsStandInRoot(t *testing.T) {
	ctx := context.Background()
	rootDir := t.TempDir()
	roots := &anchoredRootResolver{
		paths:   map[string]string{testRootID: rootDir},
		anchors: map[string]RootAnchor{},
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewUploadServiceOn(db, UploadConfig{Roots: roots, Authorizer: allowAllAuthorizer{}})
	if err != nil {
		t.Fatalf("NewUploadServiceOn: %v", err)
	}
	f := &uploadFixture{t: t, svc: svc, db: db, root: rootDir, staging: filepath.Join(rootDir, stagingNamespace)}
	content := []byte("stand-in-leftover-bytes")

	// 终态残料会话:Abort 时根不可寻址,best-effort 清理被跳过,staging
	// 原地保留(TestSweepTerminalStagingReclaimsLeftovers 同款造法)。
	dead := f.create(t, "alice", "m3p0/dead.bin", content)
	f.sendChunk(t, "alice", dead.UID, 0, content)
	delete(roots.paths, testRootID)
	ab, err := f.svc.Abort(ctx, "alice", dead.UID)
	if err != nil || ab.State != UploadStateAborted {
		t.Fatalf("abort while unaddressable: %+v err=%v", ab, err)
	}
	leftover := filepath.Join(f.staging, dead.UID)
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("fixture premise broken: the aborted-while-unaddressable session must keep its staging dir: %v", err)
	}
	roots.paths[testRootID] = rootDir

	// 账本锚指向别的对象:该路径下已是替身根——清扫跳过,残料原地保留。
	roots.anchors[testRootID] = RootAnchor{Dev: 1, Ino: 1}
	swept, err := f.svc.SweepTerminalStaging(ctx)
	if err != nil {
		t.Fatalf("sweep with a stand-in root must skip it, got %v", err)
	}
	if swept != 0 {
		t.Fatalf("swept = %d, want 0 (a stand-in root's reserved segment is not ours to reclaim)", swept)
	}
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("the sweep touched a stand-in root: %v", err)
	}

	// 身份重新一致:同一残料照常回收。
	roots.anchors[testRootID] = identityOfDir(t, rootDir)
	swept, err = f.svc.SweepTerminalStaging(ctx)
	if err != nil {
		t.Fatalf("sweep with the identity held: %v", err)
	}
	if swept != 1 {
		t.Fatalf("swept = %d, want 1 (the terminal leftover is reclaimable once the identity holds)", swept)
	}
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("terminal leftover survived the sweep after re-confirmation: %v", err)
	}
}
