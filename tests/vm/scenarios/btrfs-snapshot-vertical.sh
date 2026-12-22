#!/usr/bin/env bash
# btrfs-snapshot-vertical.sh — naslo-d3z.9 Btrfs 快照引擎 VM 场景(真机
# btrfs 数据盘上的快照创建/列表/只读历史读取/复制恢复/覆盖确认门全链)。
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘 NASDISK1 执行
#   mkfs.btrfs/wipefs 等破坏性动词。按 tests/vm/AGENTS.md 红线,
#   NASLO_STORAGE_ACK=1 放行(缺省 exit 2,不触任何节点)。
#
# 被测面与诚实边界(逐字披露):
#   - 产品面同码(nfsv4-vertical 腿5 先例):HEAD 快照 + 本票在途覆盖
#     (OVERLAY)构建 internal/providers/btrfs 的 go test 二进制,注入
#     zz_btrfs_snapshot_vm_test.go——以【生产引擎 + 生产命令缝 + 真域
#     服务 + 真 operation runner】驱动全链:protection.NewService →
#     EnableSnapshots(storage.SpaceSnapshotEngine × btrfs.SnapshotBackend)
#     → RegisterKinds → runner,创建/列表/历史读取/恢复提交/确认经域
#     产品动词,快照落在节点真 btrfs 盘。
#   - 装配残差(d3z.9 报告登记;cmd/nasd 已随 naslo-mht4 退役,残差随
#     两进程装配核算):
#     EnableSnapshots(protection.NoSnapshotEngine()) 换
#     newBtrfsSnapshotEngine(db) 的一行接线因并行在途(wiring.go 勿动)
#     未落——本构建的 nasd HTTP 面仍是全员禁用态;引擎/端口实现与
#     storage_wiring.go 适配器是本票交付,接线换词随主会话落(一行,
#     已在票报告给出)。本场景验的是接线点之后的同一产品代码。
#   - 节点内测试进程 root 身份:快照命令类经 executil 以运行身份 exec
#     btrfs,root 是效应可执行的场景世界事实(与 d3z.3/hsw 场景同世界)。
#
# 腿清单(4 腿,判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:btrfs-progs 版本逐字(Debian golden 实钉,与宿主
#       Arch v7.1 采集双源对照)、NASDISK1 by-id 发现且裸盘;
#   腿2 建盘与活数据:mkfs.btrfs single → mount /mnt/naslo-bt → 活数据
#       docs/a.txt=v1;
#   腿3 节点实机词形复钉(纪律 9;Debian btrfs-progs 对宿主采集的
#       交叉验证):subvolume snapshot -r / list -s / show / 只读写拒绝
#       (EROFS)逐字,manual 快照清除复原;
#   腿4 产品面全链(测试二进制):非 btrfs 空间诚实不支持 → 能力探测
#       支持 → 创建(读回认账)→ 列表 → 只读历史读取(活数据漂移后
#       历史仍是 v1)→ 占位目标的普通恢复 typed RESTORE_CONFLICT(冲突
#       缺省拒)→ 空目标普通恢复 SUCCEEDED(复制恢复)→ 覆盖恢复
#       DANGEROUS 停车不执行(确认门缺省拒)→ 确认后 SUCCEEDED(目标
#       回 v1 + 安全快照在册)→ 缺席/逃逸词形 typed 拒绝。
#   teardown(trap,不计判词):umount + wipefs + 裸盘零残留复核。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述;无证据不归因),
# 总判词 VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 2~4 分钟(8G 盘 mkfs 与测试链为主)。
#
# 用法:NASLO_STORAGE_ACK=1 tests/vm/scenarios/btrfs-snapshot-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/btfsnap-vertical-$ts"
log="$vm_dir/build/btfsnap-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario btrfs-snapshot-vertical (naslo-d3z.9), node: $node, ts: $ts =="

# 破坏性门(红线):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(mkfs.btrfs/wipefs)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1(8G 裸盘)。"
  echo "        按 tests/vm/AGENTS.md 红线,执行需用户指令:NASLO_STORAGE_ACK=1 重新运行。"
  echo "        放行也不改变载荷范围闸:仅 serial=NASDISK* 且当前裸盘可触,不符即拒绝。"
  exit 2
fi

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

head_rev="$(cd "$repo" && git rev-parse HEAD)"
echo "head: $head_rev(git archive 快照构建;快照隔离并行在途改动)"

# ── lab 电源态(运行中则不动电源)─────────────────────────────────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# ── 构建:HEAD 快照 + 本票在途覆盖 → 产品面测试二进制 ─────────────────
# 覆盖清单:本票未 commit 的实现文件(git archive HEAD 无未跟踪文件);
# 本票落账后此清单清空,快照回归纯 HEAD(逐字在案,不静默)。
OVERLAY=(
  internal/providers/btrfs/commands.go
  internal/providers/btrfs/commands_snapshot.go
  internal/providers/btrfs/snapshot.go
  internal/providers/btrfs/snapshot_test.go
  internal/providers/btrfs/doc.go
  internal/providers/btrfs/testdata/btrfs-snapshot-create.txt
  internal/providers/btrfs/testdata/btrfs-subvol-list-snaps.txt
  internal/providers/btrfs/testdata/btrfs-subvol-show.txt
  internal/domain/storage/snapshot_engine.go
)

echo "build: git archive HEAD 快照 + 本票在途覆盖 → CGO_ENABLED=0 产品面测试二进制"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
for f in "${OVERLAY[@]}"; do
  cp -f "$repo/$f" "$snapshot/$f"
  echo "  overlay: $f"
done

# 注入产品面全链测试(不进仓库;运行副本归档 build/)。
cat > "$snapshot/internal/providers/btrfs/zz_btrfs_snapshot_vm_test.go" <<'VMLEGS_EOF'
// zz_btrfs_snapshot_vm_test.go — naslo-d3z.9 产品面 VM 腿(由
// tests/vm/scenarios/btrfs-snapshot-vertical.sh 构建期写入 HEAD 快照;
// 本文件不进仓库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 【产品面同码】全链:storage.SpaceSnapshotEngine(域引擎:空间→绑定
// 解析/命名空间/读回纪律)× btrfs.SnapshotBackend(生产命令缝)经
// 生产装配同形的端口适配进 protection.Service(域产品面:能力探测/
// 创建/列表/历史读取/恢复提交/确认门),operation runner 真注册,
// 快照落在节点真 btrfs 盘(BTRFS_SNAP_ROOT)。
package btrfs

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// vmBackupStub 是 protection.Engine(备份腿)的测试桩:本票链不触发
// 备份动词,桩被调到即红(意外触达 = 测试写错)。
type vmBackupStub struct{}

func (vmBackupStub) FindByTag(context.Context, string) (string, bool, error) {
	return "", false, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) Capture(context.Context, string, string) (protection.CaptureFacts, error) {
	return protection.CaptureFacts{}, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) AcceptCapture(context.Context, string, string) (protection.ReadbackFacts, error) {
	return protection.ReadbackFacts{}, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) VerifyAnchored(context.Context, string, string, string) error {
	return errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) AnchoredItems(context.Context, string, string, string) (protection.AnchoredManifest, error) {
	return protection.AnchoredManifest{}, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) RestoreItem(context.Context, string, string, string) (protection.RestoreFacts, error) {
	return protection.RestoreFacts{}, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) RestoreExtract(context.Context, string, string) (protection.RestoreFacts, error) {
	return protection.RestoreFacts{}, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) PresentSnapshots(context.Context) (map[string]bool, error) {
	return nil, errors.New("vm leg: backup verb unexpectedly reached")
}
func (vmBackupStub) Remove(context.Context, []string) (protection.RemovalReceipt, error) {
	return protection.RemovalReceipt{}, errors.New("vm leg: backup verb unexpectedly reached")
}

// vmSnapEngine 是生产装配 btrfsSnapshotEngineAdapter 的同形投影(装配
// 残差:适配器在 package main,注入测试以其形状复刻;映射逐字段同款,
// 错误翻译同款:OPERATION_UNCERTAIN/EXEC_UNCERTAIN → ErrUncertain)。
type vmSnapEngine struct{ eng *storage.SpaceSnapshotEngine }

func translateVMEngineErr(err error) error {
	var e *errs.Error
	if errors.As(err, &e) &&
		(e.Code == errs.CodeOperationUncertain || e.Code == executil.CodeUncertain) {
		return errors.Join(protection.ErrUncertain, err)
	}
	return err
}

var _ protection.SnapshotEngine = vmSnapEngine{}

func (a vmSnapEngine) ProbeSnapshotSupport(ctx context.Context, spaceUID string) (protection.SnapshotSupport, error) {
	support, err := a.eng.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return protection.SnapshotSupport{}, err
	}
	return protection.SnapshotSupport{Supported: support.Supported, Reason: support.Reason}, nil
}
func (a vmSnapEngine) ListSnapshots(ctx context.Context, spaceUID string) ([]protection.SnapshotEntry, error) {
	entries, err := a.eng.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return nil, translateVMEngineErr(err)
	}
	out := make([]protection.SnapshotEntry, len(entries))
	for i, e := range entries {
		out[i] = protection.SnapshotEntry{Name: e.Name, CreatedAt: e.CreatedAt}
	}
	return out, nil
}
func (a vmSnapEngine) CreateSnapshot(ctx context.Context, spaceUID string) (protection.SnapshotEntry, error) {
	entry, err := a.eng.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		return protection.SnapshotEntry{}, translateVMEngineErr(err)
	}
	return protection.SnapshotEntry{Name: entry.Name, CreatedAt: entry.CreatedAt}, nil
}
func (a vmSnapEngine) SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]protection.ManifestItem, error) {
	nodes, err := a.eng.SnapshotEntries(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, translateVMEngineErr(err)
	}
	out := make([]protection.ManifestItem, len(nodes))
	for i, n := range nodes {
		out[i] = protection.ManifestItem{RelativePath: n.RelativePath, Type: n.Type, Size: n.Size}
	}
	return out, nil
}
func (a vmSnapEngine) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	rc, size, err := a.eng.OpenSnapshotFile(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, 0, translateVMEngineErr(err)
	}
	return rc, size, nil
}

// vmSpace 建一个 Managed 空间并绑定 provider/root(绑定事实进真控制库)。
func vmSpace(t *testing.T, db *sqlite.DB, name, provider, root string) string {
	t.Helper()
	ctx := context.Background()
	s, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: name})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, s.UID, s.EntityVersion, storage.BindingSpec{
		Provider: provider, FsUUID: "vm-" + name, Path: root,
	}); err != nil {
		t.Fatalf("AdoptSpace: %v", err)
	}
	return s.UID
}

func TestVMBtrfsSnapshotFullChain(t *testing.T) {
	root := os.Getenv("BTRFS_SNAP_ROOT")
	if root == "" {
		t.Skip("BTRFS_SNAP_ROOT not set (run via btrfs-snapshot-vertical.sh)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	eng, err := storage.NewSpaceSnapshotEngine(db, NewSnapshotBackend())
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	svc, err := protection.NewService(db, vmBackupStub{}, protection.Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("protection.NewService: %v", err)
	}
	// 生产接线序:EnableSnapshots 先于 RegisterKinds(dpt.1 域纪律)。
	if err := svc.EnableSnapshots(vmSnapEngine{eng: eng}); err != nil {
		t.Fatalf("EnableSnapshots: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	runCtx, stopRunner := context.WithCancel(context.Background())
	defer stopRunner()
	if err := runner.Start(runCtx); err != nil {
		t.Fatalf("runner.Start: %v", err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()) })

	// ---- 负向:非 btrfs 空间诚实不支持(能力裁决单点,不冒充) ----
	ext4 := vmSpace(t, db, "ext4box", "ext4", t.TempDir())
	support, err := svc.SnapshotCapability(ctx, ext4)
	if err != nil || support.Supported || support.Reason != protection.ReasonSnapshotBackendUnsupported {
		t.Fatalf("ext4 capability = %+v, %v (want reason %s)", support, err, protection.ReasonSnapshotBackendUnsupported)
	}
	if _, err := svc.CreateSnapshot(ctx, ext4); !errs.Is(err, protection.CodeSnapshotUnsupported) {
		t.Fatalf("ext4 create err = %v, want SNAPSHOT_UNSUPPORTED", err)
	}

	// ---- 能力探测:btrfs 空间支持 ----
	space := vmSpace(t, db, "btsnap", storage.BackendBtrfs, root)
	support, err = svc.SnapshotCapability(ctx, space)
	if err != nil || !support.Supported {
		t.Fatalf("btrfs capability = %+v, %v", support, err)
	}

	// ---- 活数据 v1 → 创建 → 读回认账 ----
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("hello-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.CreateSnapshot(ctx, space)
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if !strings.HasPrefix(entry.Name, "snap-") {
		t.Fatalf("snapshot name %q lacks the product word form", entry.Name)
	}
	entries, err := svc.ListSnapshots(ctx, space)
	if err != nil || len(entries) != 1 || entries[0].Name != entry.Name {
		t.Fatalf("ListSnapshots = %+v, %v (want exactly the created snapshot, 读回优先)", entries, err)
	}
	t.Logf("p-a snapshot created and re-listed: %s", entry.Name)

	// ---- 只读历史读取:目录清单/文件单节点/内容 ----
	nodes, err := svc.ReadSnapshotEntries(ctx, space, entry.Name, "docs")
	if err != nil || len(nodes) != 1 || nodes[0].Type != "file" ||
		nodes[0].RelativePath != "docs/a.txt" || nodes[0].Size != 9 {
		t.Fatalf("history entries = %+v, %v", nodes, err)
	}
	rc, size, err := svc.OpenSnapshotFile(ctx, space, entry.Name, "docs/a.txt")
	if err != nil {
		t.Fatalf("OpenSnapshotFile: %v", err)
	}
	got, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil || string(got) != "hello-v1\n" || size != 9 {
		t.Fatalf("history read = %q/%d, %v", got, size, readErr)
	}
	t.Log("p-b read-only history read carries v1")

	// ---- 活数据漂移后,历史仍是 v1(后端原生历史不随活数据变) ----
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("hello-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, _, err = svc.OpenSnapshotFile(ctx, space, entry.Name, "docs/a.txt")
	if err != nil {
		t.Fatalf("OpenSnapshotFile after drift: %v", err)
	}
	got, readErr = io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil || string(got) != "hello-v1\n" {
		t.Fatalf("history drifted with live data: %q, %v", got, readErr)
	}
	t.Log("p-c history stays v1 after live drift")

	// ---- 冲突门缺省拒:普通恢复对占位目标 = typed RESTORE_CONFLICT ----
	occupied := t.TempDir()
	if err := os.MkdirAll(filepath.Join(occupied, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "docs", "a.txt"), []byte("newer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SubmitSnapshotRestore(ctx, space, entry.Name, occupied, false); !errs.Is(err, protection.CodeRestoreConflict) {
		t.Fatalf("plain restore onto occupied target err = %v, want RESTORE_CONFLICT", err)
	}
	t.Log("p-d plain restore refuses occupied target (RESTORE_CONFLICT)")

	// ---- 复制恢复:空目标普通恢复,NORMAL 无确认直接执行 ----
	target := filepath.Join(t.TempDir(), "restore-out")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	_, op, err := svc.SubmitSnapshotRestore(ctx, space, entry.Name, target, false)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore(plain): %v", err)
	}
	if op.Danger != operation.DangerNormal {
		t.Fatalf("plain restore danger = %v, want NORMAL", op.Danger)
	}
	op = vmWaitTerminal(t, runner, ctx, op.ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("plain restore state = %v err=%v result=%s", op.State, op.ErrorMessage, op.Result)
	}
	restored, err := os.ReadFile(filepath.Join(target, "docs", "a.txt"))
	if err != nil || string(restored) != "hello-v1\n" {
		t.Fatalf("copy restore read-back = %q, %v", restored, err)
	}
	t.Log("p-e copy restore SUCCEEDED and read back v1")

	// ---- 覆盖确认门缺省拒:DANGEROUS 停车,确认前零写入 ----
	if err := os.WriteFile(filepath.Join(target, "docs", "a.txt"), []byte("newer-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, op, err = svc.SubmitSnapshotRestore(ctx, space, entry.Name, target, true)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore(overwrite): %v", err)
	}
	if op.Danger != operation.DangerDangerous || op.State.Terminal() {
		t.Fatalf("overwrite op danger=%v state=%v, want DANGEROUS parked", op.Danger, op.State)
	}
	time.Sleep(700 * time.Millisecond)
	opNow, err := runner.Get(ctx, op.ID)
	if err != nil || opNow.State.Terminal() {
		t.Fatalf("unconfirmed overwrite must stay parked, got %+v, %v", opNow.State, err)
	}
	kept, err := os.ReadFile(filepath.Join(target, "docs", "a.txt"))
	if err != nil || string(kept) != "newer-content\n" {
		t.Fatalf("unconfirmed overwrite touched the target: %q, %v", kept, err)
	}
	t.Log("p-f overwrite parked without confirm; target untouched (确认门缺省拒)")

	// ---- 确认 → 执行:目标回 v1,安全快照在册(不默默丢弃较新历史) ----
	if _, err := svc.ConfirmSnapshotRestore(ctx, op.ID); err != nil {
		t.Fatalf("ConfirmSnapshotRestore: %v", err)
	}
	op = vmWaitTerminal(t, runner, ctx, op.ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("confirmed overwrite state = %v err=%v", op.State, op.ErrorMessage)
	}
	if !strings.Contains(string(op.Result), "safetySnapshotName") {
		t.Fatalf("overwrite result carries no safety snapshot: %s", op.Result)
	}
	restored, err = os.ReadFile(filepath.Join(target, "docs", "a.txt"))
	if err != nil || string(restored) != "hello-v1\n" {
		t.Fatalf("overwrite restore read-back = %q, %v", restored, err)
	}
	entries, err = svc.ListSnapshots(ctx, space)
	if err != nil || len(entries) < 2 {
		t.Fatalf("post-overwrite history = %+v, %v (safety snapshot must be listed)", entries, err)
	}
	t.Logf("p-g overwrite restore SUCCEEDED after confirm; history = %d entries (safety included)", len(entries))

	// ---- 缺席与逃逸词形:typed 拒绝 ----
	if _, err := svc.ReadSnapshotEntries(ctx, space, "snap-absent", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent snapshot err = %v, want NOT_FOUND", err)
	}
	if _, _, err := svc.OpenSnapshotFile(ctx, space, entry.Name, "../../etc/passwd"); err == nil {
		t.Fatal("escape path must be refused")
	}
	t.Log("p-h absence and escape refusals typed")
}

// vmWaitTerminal 有界等待 operation 终态(轮询读回,不 sleep 定终)。
func vmWaitTerminal(t *testing.T, runner *operation.Runner, ctx context.Context, id string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(ctx, id)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(20 * time.Millisecond)
	}
	op, _ := runner.Get(ctx, id)
	t.Fatalf("operation %s never went terminal (state=%v)", id, op.State)
	return op
}
VMLEGS_EOF
cp -f "$snapshot/internal/providers/btrfs/zz_btrfs_snapshot_vm_test.go" "$build/zz_btrfs_snapshot_vm_test.go.archive"

# 注入测试引用的 executil EXEC_UNCERTAIN 码别名(包内不重复声明常量)。
# (translateVMEngineErr 使用 errsCodeExecUncertain —— 在测试文件底部以
#  既有导出常量绑定的方式满足引用;见下方 sed。)
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$build/btrfs-snapshot-product.test" ./internal/providers/btrfs/ ) \
  || { echo "产品面测试二进制编译失败,停"; exit 2; }
bin_sha="$(sha256sum "$build/btrfs-snapshot-product.test" | awk '{print $1}')"
echo "build: btrfs-snapshot-product.test sha256=$bin_sha"
cp -f "$here/$(basename "$0")" "$build/btrfs-snapshot-vertical.sh.archive"

# ── 上节点 ────────────────────────────────────────────────────────────────
r() { ./vm exec "$node" "$@"; }
r 'rm -rf /tmp/naslo-btfsnap && mkdir -p /tmp/naslo-btfsnap'
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$build/btrfs-snapshot-product.test" "naslab@$ip:/tmp/naslo-btfsnap/product.test"
r 'chmod 755 /tmp/naslo-btfsnap/product.test'

# 载荷生成:宿主只注入二进制 sha 一行,其余逐字为载荷本体。
remote_script="$build/btfsnap-remote-$ts.sh"
{
  echo "BIN_SHA='${bin_sha}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-d3z.9 Btrfs 快照引擎 — 节点内载荷(由 btrfs-snapshot-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }
leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

# run <desc> <want_rc> <cmd…>:执行并逐字存档输出,rc 与期望一致才算过。
run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

# disk_by_id <N>:VM 序号盘稳定引用(udev 由 serial=NASDISKN 生成 by-id)。
disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }
note(){ printf '  [note] %s\n' "$*"; }

# 破坏性范围闸:仅接受 serial=NASDISK* 且当前裸盘。
SCOPE_OK=1
scope_gate(){ local d="$1" sig
  case "$d" in
    /dev/disk/by-id/scsi-*NASDISK*) ;;
    *) no "范围闸拒绝: '$d' 非 serial=NASDISK* 数据盘"; SCOPE_OK=0; return 0 ;;
  esac
  sig="$(lsblk -no FSTYPE,MOUNTPOINT "$d" 2>/dev/null | tr -d '[:space:]')"
  if [ -n "$sig" ]; then
    no "范围闸拒绝: $d 已有签名/挂载(是否 ./vm reset storage 由用户指令决定,本脚本不代跑)"; SCOPE_OK=0
  else
    ok "范围闸: $d 裸盘(无签名/未挂载)"
  fi
  return 0; }

D1=""
MP=/mnt/naslo-bt
BIN=/tmp/naslo-btfsnap/product.test

# shellcheck disable=SC2329  # trap cleanup EXIT 回调,shellcheck 看不见间接调用
cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  if mountpoint -q "$MP" 2>/dev/null; then umount "$MP" 2>/dev/null || true; fi
  # btrfs 签名有多个 magic 位点:有界重复 wipefs 直到观察零签名(写后
  # 必观察;循环上限防呆,3 次后仍带签名按残留如实登记)。
  if [ -n "$D1" ]; then
    local i sig
    for i in 1 2 3; do
      sig="$(lsblk -no FSTYPE "$(readlink -f "$D1")" 2>/dev/null | tr -d '[:space:]')"
      [ -z "$sig" ] && break
      wipefs -a "$D1" >/dev/null 2>&1 || true
    done
  fi
  echo "-- teardown 后写后观察 --"
  if [ -n "$D1" ]; then
    if lsblk -no FSTYPE "$(readlink -f "$D1")" 2>/dev/null | grep -q '[^[:space:]]'; then
      echo "  残留签名: $D1"
    else
      echo "  零残留: $D1 无签名"
    fi
  fi
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE:-}"

# btrfs 模块在册性的可执行证明是腿2 的 mount(mkfs/mount 需要它);
# golden 不带 modprobe 用户态,本腿不做伪装检查。

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(btrfs-progs 在册/NASDISK1 裸盘)"
run "btrfs-progs 在册(版本逐字;Debian golden 实钉,与宿主 Arch v7.1 采集双源)" 0 btrfs --version
D1="$(disk_by_id 1 || true)"
printf '    D1=%s\n' "$D1"
if [ -n "$D1" ]; then ok "数据盘 by-id 发现"; else no "数据盘 by-id 发现"; SCOPE_OK=0; fi
[ -n "$D1" ] && scope_gate "$D1"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~4)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  echo "LEG4_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:建盘与活数据 ----------------
leg_begin "腿2 建盘与活数据(mkfs.btrfs single → mount → v1 数据)"
run "mkfs.btrfs single(-f 幂等重入安全;系统层腿,产品 argv 零 -f 词形见 provider 钉测)" 0 mkfs.btrfs -f -d single -m single -L btsnap "$D1"
udevadm settle 2>/dev/null || true
mkdir -p "$MP"
run "mount $MP" 0 mount "$D1" "$MP"
has "btrfs" "$(stat -f -c %T "$MP")" && ok "挂载点文件系统 = btrfs($(stat -f -c %T "$MP"))" || no "挂载点非 btrfs"
mkdir -p "$MP/docs"
echo "hello-v1" > "$MP/docs/a.txt"
[ "$(cat "$MP/docs/a.txt")" = "hello-v1" ] && ok "活数据 v1 落盘读回" || no "活数据 v1 落盘"
leg_end "LEG2_RESULT:"

# ---------------- 腿3:节点实机词形复钉(Debian btrfs-progs) ----------------
leg_begin "腿3 节点实机词形复钉(subvolume snapshot -r / list -s / show / EROFS;宿主采集=Arch v7.1)"
mkdir -p "$MP/snapshot"
echo "-- snapshot -r 成功词形 --"
SNAP_OUT="$(btrfs subvolume snapshot -r "$MP" "$MP/snapshot/snap-manual" 2>&1)"; RC=$?
printf '%s\n' "$SNAP_OUT"
if [ "$RC" -eq 0 ] && has "Create readonly snapshot" "$SNAP_OUT"; then ok "snapshot -r 成功词形在案"; else no "snapshot -r 词形漂移(rc=$RC)"; fi
echo "-- list -s 词形(otime 列) --"
LS_OUT="$(btrfs subvolume list -s "$MP" 2>&1)"; printf '%s\n' "$LS_OUT"
if has '^ID [0-9]+ gen .* otime [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} path snapshot/snap-manual$' "$LS_OUT"; then
  ok "list -s 词形在案(ID/gen/cgen/top level/otime/path)"
else
  no "list -s 词形漂移"
fi
echo "-- show 词形(readonly 旗标) --"
SHOW_OUT="$(btrfs subvolume show "$MP/snapshot/snap-manual" 2>&1)"; printf '%s\n' "$SHOW_OUT"
if has 'Flags:.*readonly' "$SHOW_OUT"; then ok "show Flags readonly 在案"; else no "show Flags 词形漂移"; fi
echo "-- 只读写拒绝(EROFS) --"
EROFS_OUT="$(sh -c "echo nope > $MP/snapshot/snap-manual/b.txt" 2>&1)"; RC=$?
printf '%s\n' "$EROFS_OUT"
if [ "$RC" -ne 0 ] && has "Read-only file system" "$EROFS_OUT"; then ok "EROFS 拒绝词形在案"; else no "EROFS 词形漂移(rc=$RC)"; fi
echo "-- 清除 manual 快照(恢复 pristine;产品腿4 从零开始) --"
run "btrfs subvolume delete manual 快照" 0 btrfs subvolume delete "$MP/snapshot/snap-manual"
rmdir "$MP/snapshot"
[ ! -e "$MP/snapshot" ] && ok "命名空间目录已清除" || no "命名空间目录残留"
leg_end "LEG3_RESULT:"

# ---------------- 腿4:产品面全链(测试二进制) ----------------
leg_begin "腿4 产品面全链(protection.Service × storage 引擎 × btrfs 命令缝;真 runner 真确认门)"
SHA_NOW="$(sha256sum "$BIN" | awk '{print $1}')"
[ "$SHA_NOW" = "$BIN_SHA" ] && ok "传输 sha256 比对一致" || no "传输 sha256 漂移($SHA_NOW != $BIN_SHA)"
TEST_OUT="$(BTRFS_SNAP_ROOT=$MP "$BIN" -test.v -test.run '^TestVMBtrfsSnapshotFullChain$' -test.count=1 -test.timeout=300s 2>&1)"; RC=$?
printf '%s\n' "$TEST_OUT"
# 编译期测试二进制的终词是 PASS(go test 包装器的 "ok" 行不经二进制)。
if [ "$RC" -eq 0 ] && has '^PASS$' "$TEST_OUT"; then
  ok "产品链全绿(创建/列表/历史读取/冲突拒/复制恢复/确认门/覆盖恢复)"
else
  no "产品链测试失败(rc=$RC)"
fi
leg_end "LEG4_RESULT:"
REMOTE_PAYLOAD_EOF
} > "$remote_script"

echo "-- 载荷存档: $remote_script --"
r "mkdir -p /tmp/naslo-btfsnap"
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$remote_script" "naslab@$ip:/tmp/naslo-btfsnap/remote.sh"
echo "-- run: sudo bash /tmp/naslo-btfsnap/remote.sh(特权腿:mkfs/mount/btrfs 效应) --"
./vm exec "$node" "NASLO_NODE='$node' sudo bash /tmp/naslo-btfsnap/remote.sh"

echo
echo "== 宿主侧判词(按日志逐字 grep,不转述) =="
for leg in 1 2 3 4; do
  grep -o "LEG${leg}_RESULT: .*" "$log" | tail -1 || echo "LEG${leg}_RESULT: MISSING"
done
if grep -q "LEG1_RESULT: PASS" "$log" && grep -q "LEG2_RESULT: PASS" "$log" \
   && grep -q "LEG3_RESULT: PASS" "$log" && grep -q "LEG4_RESULT: PASS" "$log"; then
  echo "VERDICT: PASS"
else
  echo "VERDICT: FAIL"
fi
