#!/usr/bin/env bash
# backup-snapshot-view-vertical.sh — naslo-dpt.8 Backup 复用 Snapshot 一致性
# 读视图 VM 场景(真机数据盘上的备份链全链:运行前取快照视图 →
# restic 源=视图路径 → 视图冻结性证据 → 释放不泄漏 → 无引擎/无释放能力
# 空间的活路径诚实回退)。
#
# 两种引擎模式(同一场景文件;判词与证据逐字归档):
#   btrfs(缺省,node 需 nas-core/btrfs-progs):
#     NASLO_STORAGE_ACK=1 tests/vm/scenarios/backup-snapshot-view-vertical.sh [nas-a]
#   zfs(dpt.8 残差补齐腿,node 需 zfs profile 的 nas-zfs golden):
#     NASLO_STORAGE_ACK=1 ENGINE=zfs tests/vm/scenarios/backup-snapshot-view-vertical.sh nas-b
#
# ⚠ 执行需用户指令 + 破坏性门:本场景对节点数据盘 NASDISK1 执行
#   mkfs.btrfs/wipefs(btrfs 模式)或 zpool create/destroy + wipefs(zfs
#   模式)等破坏性动词。按 tests/vm/AGENTS.md 红线,NASLO_STORAGE_ACK=1
#   放行(缺省 exit 2,不触任何节点)。
#
# 被测面与诚实边界(逐字披露):
#   - 产品面同码(btrfs-snapshot-vertical 腿4 先例):HEAD 快照 + 本票
#     在途覆盖构建 internal/domain/protection 的 go test 二进制,注入
#     zz_backup_view_vm_test.go——以【真域运行链(protection.Service
#     handleRun + 真 operation runner)+ 真 storage 引擎 + 真 btrfs 命令
#     缝】驱动:SubmitRun → 视图获取(既有 SnapshotEngine 端口创建)→
#     捕获(源=视图宿主路径,内容/只读性/subvolume 在册性三重证据)→
#     释放(重列证实缺席)→ 锚定落账(一致性属性入账)。
#   - 释放腿(dpt.8 SnapshotViewRelease 扩展)在本场景由测试适配器承载:
#     raw `btrfs subvolume delete` + 引擎重列 gone-verify。删除词形已由
#     d3z.9 场景腿3 在同一 golden 上实机钉死(rc=0 逐字在案)。生产装配
#     的 btrfs 端口无删除类(d3z.9 逐字:「删除不在本票端口」)——生产
#     走域的 LIVE_FILE/SNAPSHOT_VIEW_RELEASE_UNAVAILABLE 腿,本场景腿3
#     把这扇能力组合门一并钉住(无释放能力零创建)。
#   - ZFS 引擎腿(dpt.8 残差补齐,ENGINE=zfs):ZFS 快照引擎适配器
#     (zz_backup_view_vm_zfs_test.go 的 vmZFSEngine)实现同一
#     protection.SnapshotEngine 端口 + SnapshotViewRelease 扩展,命令缝
#     =真 zfs 二进制(词形照 0t4.3 providers/zfs 实机钉样:`zfs snapshot
#     <ds@snap>` / `zfs list -H -p -t snapshot -o name,guid,creation -r`
#     TAB 分列 / `zfs destroy <ds@snap>` 单对象无 -r/-R/-f),读视图=
#     数据集挂载点下原生 .zfs/snapshot/<name>。域端口按 spaceUID 寻址
#     后端无关由此实证(同一 handleRun/一致性落账/能力组合门代码,ZFS
#     词形逐字上屏);生产装配(ZFS 引擎适配器,两进程形态归 nas-manager
#     第二批链动词,naslo-mht4 注记)归 0t4.3 系
#     装配票,本腿是引擎能力的真机证据。
#   - restic 二进制不在 golden(逐字披露):捕获动词为产品面 stub(真
#     Engine 端口形状),它对源路径做真实读回(内容/只读性)与原生
#     快照在册取证——「备份源取快照视图」的证据是这些读回事实,
#     不是 restic 回执。restic 真二进制竖切由 protection 包 vertical_test
#     (宿主,restic 在 PATH 时)承担,视图编排语义由本场景钉。
#
# 腿清单(btrfs 模式 3 腿,判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:btrfs-progs 版本逐字、NASDISK1 by-id 发现且裸盘;
#   腿2 建盘与活数据:mkfs.btrfs single → mount /mnt/naslo-bt → 活数据
#       docs/a.txt=v1;
#   腿3 产品链(测试二进制):SNAPSHOT_VIEW 全链(捕获源=视图路径逐字 +
#       活数据漂移后视图仍 v1 + 只读写拒绝 EROFS + subvolume list -s
#       原生在册证据 + 释放后重列零残留 + 一致性属性 SNAPSHOT_VIEW/
#       released 落账逐字)+ 界外源 LIVE_FILE/SOURCE_OFF_SNAPSHOT_SPACE
#       + 无释放能力 LIVE_FILE/SNAPSHOT_VIEW_RELEASE_UNAVAILABLE 且零
#       创建(能力组合门)。
#   teardown(trap,不计判词):umount + wipefs + 裸盘零残留复核。
#
# 腿清单(zfs 模式 3 腿,判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与范围闸:zfs version 逐字、NASDISK1 by-id 发现且裸盘、池名
#       空闲、产品状态目录就绪;
#   腿2 建池与活数据:zpool create(0t4.3 产品模板逐字,单盘)→ zfs
#       create(noauto 模板)→ 显式挂载 → 活数据 docs/a.txt=v1;
#   腿3 产品链(测试二进制,ZFS 引擎适配):同一 SNAPSHOT_VIEW 全链
#       (捕获源=挂载点/.zfs/snapshot/<名> 逐字 + 活数据漂移视图仍 v1 +
#       写探针拒绝 errno 逐字 + zfs list -t snapshot 原生在册 + destroy
#       后重列零残留 + 一致性属性落账逐字)+ 界外源回退 + 无释放能力
#       零创建(能力组合门,ZFS 词形)。
#   teardown(trap,不计判词):zpool destroy + wipefs + 裸盘零残留复核。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述;无证据不归因),
# 总判词 VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 2~4 分钟(8G 盘 mkfs/zpool 与测试链为主)。
#
# 用法:
#   NASLO_STORAGE_ACK=1 tests/vm/scenarios/backup-snapshot-view-vertical.sh [nas-a]
#   NASLO_STORAGE_ACK=1 ENGINE=zfs tests/vm/scenarios/backup-snapshot-view-vertical.sh nas-b
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
engine="${ENGINE:-btrfs}"
case "$engine" in
  btrfs|zfs) ;;
  *) echo "ENGINE=$engine 不认识(可选 btrfs|zfs)"; exit 2 ;;
esac
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/btview-vertical-$ts"
log="$vm_dir/build/btview-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario backup-snapshot-view-vertical (naslo-dpt.8), node: $node, engine: $engine, ts: $ts =="

# 破坏性门(红线):执行需用户指令显式放行。
if [ "${NASLO_STORAGE_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含数据盘破坏性腿(mkfs.btrfs/wipefs 或 zpool create/destroy + wipefs)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK1(8G 裸盘;engine=$engine)。"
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

# ── 构建:HEAD 快照 → 产品链测试二进制 ─────────────────────────────────
# 覆盖清单按文件头裁决:本票(naslo-dpt.8)已入账(f0d5210 前的 fb87ab1),
# 清单清空,快照回归纯 HEAD——并行在途的改动(保护面 external discovery
# 等)不进快照,逐字在案不静默。
OVERLAY=()

echo "build: git archive HEAD 快照(覆盖清单为空)→ CGO_ENABLED=0 产品链测试二进制"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
for f in "${OVERLAY[@]}"; do
  cp -f "$repo/$f" "$snapshot/$f"
  echo "  overlay: $f"
done

# 注入产品链测试(不进仓库;运行副本归档 build/)。
cat > "$snapshot/internal/domain/protection/zz_backup_view_vm_test.go" <<'VMLEGS_EOF'
// zz_backup_view_vm_test.go — naslo-dpt.8 产品链 VM 腿(由
// tests/vm/scenarios/backup-snapshot-view-vertical.sh 构建期写入 HEAD
// 快照;本文件不进仓库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 【产品面同码】protection.Service.handleRun(真运行链:受理→视图获取
// →捕获→释放→验收锚定)+ 真 operation runner + 真 storage 引擎
// (storage.SpaceSnapshotEngine × btrfs.SnapshotBackend 生产命令缝)+
// 装配同形适配(vmViewEngine/vmViewResolver,生产装配同形状投影)。
// 释放腿由本测试适配器承载(raw btrfs subvolume delete + 引擎重列
// gone-verify;词形 d3z.9 场景腿3 同 golden 实机钉死)。
package protection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/operation"
	"naslo/internal/providers/btrfs"
	"naslo/internal/sqlite"
)

// ---- btrfsSnapshotEngine 同形投影 + dpt.8 释放扩展 -------------

func translateVMEngineErr(err error) error {
	var e *errs.Error
	if errors.As(err, &e) &&
		(e.Code == errs.CodeOperationUncertain || e.Code == executil.CodeUncertain) {
		return errors.Join(ErrUncertain, err)
	}
	return err
}

type vmViewEngine struct {
	eng *storage.SpaceSnapshotEngine
	db  *sqlite.DB
}

var _ SnapshotEngine = vmViewEngine{}
var _ SnapshotViewRelease = vmViewEngine{}

func (a vmViewEngine) ProbeSnapshotSupport(ctx context.Context, spaceUID string) (SnapshotSupport, error) {
	support, err := a.eng.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return SnapshotSupport{}, err
	}
	return SnapshotSupport{Supported: support.Supported, Reason: support.Reason}, nil
}

func (a vmViewEngine) ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntry, error) {
	entries, err := a.eng.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return nil, translateVMEngineErr(err)
	}
	out := make([]SnapshotEntry, len(entries))
	for i, e := range entries {
		out[i] = SnapshotEntry{Name: e.Name, CreatedAt: e.CreatedAt}
	}
	return out, nil
}

func (a vmViewEngine) CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error) {
	entry, err := a.eng.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		return SnapshotEntry{}, translateVMEngineErr(err)
	}
	return SnapshotEntry{Name: entry.Name, CreatedAt: entry.CreatedAt}, nil
}

func (a vmViewEngine) SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]ManifestItem, error) {
	nodes, err := a.eng.SnapshotEntries(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, translateVMEngineErr(err)
	}
	out := make([]ManifestItem, len(nodes))
	for i, n := range nodes {
		out[i] = ManifestItem{RelativePath: n.RelativePath, Type: n.Type, Size: n.Size}
	}
	return out, nil
}

func (a vmViewEngine) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	rc, size, err := a.eng.OpenSnapshotFile(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, 0, translateVMEngineErr(err)
	}
	return rc, size, nil
}

// ReleaseSnapshot 是 dpt.8 释放扩展(测试世界):raw `btrfs subvolume
// delete <视图路径>` + 引擎重列 gone-verify——结局不可证明包
// protection.ErrUncertain(端口契约逐字)。
func (a vmViewEngine) ReleaseSnapshot(ctx context.Context, spaceUID, snapshotName string) error {
	p, err := a.viewPath(ctx, spaceUID, snapshotName)
	if err != nil {
		return err
	}
	out, rerr := exec.Command("btrfs", "subvolume", "delete", p).CombinedOutput()
	fmt.Printf("[vm] btrfs subvolume delete %s → rc=%v out=%q\n", p, rerr, strings.TrimSpace(string(out)))
	if rerr != nil {
		return errs.E(errs.CodeDependencyBlocked,
			"vm: btrfs subvolume delete failed: "+strings.TrimSpace(string(out)),
			"snapshot", snapshotName)
	}
	entries, lerr := a.eng.ListSnapshots(ctx, spaceUID)
	if lerr != nil {
		return fmt.Errorf("%w: vm: post-release re-list failed: %s", ErrUncertain, lerr.Error())
	}
	for _, e := range entries {
		if e.Name == snapshotName {
			return fmt.Errorf("%w: vm: snapshot %s still answers after delete", ErrUncertain, snapshotName)
		}
	}
	return nil
}

func (a vmViewEngine) viewPath(ctx context.Context, spaceUID, snapshotName string) (string, error) {
	bindings, err := storage.ListBindings(ctx, a.db)
	if err != nil {
		return "", err
	}
	for _, b := range bindings {
		if b.SpaceUID == spaceUID {
			return filepath.Join(filepath.Clean(b.Path), storage.SnapshotNamespace, snapshotName), nil
		}
	}
	return "", errs.E(errs.CodeNotFound, "vm: space has no backend binding", "spaceUid", spaceUID)
}

// plainViewEngine 是不带释放扩展的同形投影(能力组合门腿的输入)。
type plainViewEngine struct{ inner vmViewEngine }

var _ SnapshotEngine = plainViewEngine{}

func (e plainViewEngine) ProbeSnapshotSupport(ctx context.Context, s string) (SnapshotSupport, error) {
	return e.inner.ProbeSnapshotSupport(ctx, s)
}
func (e plainViewEngine) ListSnapshots(ctx context.Context, s string) ([]SnapshotEntry, error) {
	return e.inner.ListSnapshots(ctx, s)
}
func (e plainViewEngine) CreateSnapshot(ctx context.Context, s string) (SnapshotEntry, error) {
	return e.inner.CreateSnapshot(ctx, s)
}
func (e plainViewEngine) SnapshotEntries(ctx context.Context, space, name, rel string) ([]ManifestItem, error) {
	return e.inner.SnapshotEntries(ctx, space, name, rel)
}
func (e plainViewEngine) OpenSnapshotFile(ctx context.Context, space, name, rel string) (io.ReadCloser, int64, error) {
	return e.inner.OpenSnapshotFile(ctx, space, name, rel)
}

// ---- 装配同形视图解析器(backupViewResolver 同形状) ----------------------

type vmViewResolver struct{ db *sqlite.DB }

var _ CaptureViewResolver = vmViewResolver{}

func (r vmViewResolver) ViewSpace(_ context.Context, source string) (string, bool, error) {
	bindings, err := storage.ListBindings(context.Background(), r.db)
	if err != nil {
		return "", false, err
	}
	best := ""
	var uid string
	for _, b := range bindings {
		if b.Provider != storage.BackendBtrfs || strings.TrimSpace(b.Path) == "" {
			continue
		}
		root := filepath.Clean(b.Path)
		if source != root && !strings.HasPrefix(source, root+string(filepath.Separator)) {
			continue
		}
		if len(root) >= len(best) {
			best, uid = root, b.SpaceUID
		}
	}
	if uid == "" {
		return "", false, nil
	}
	return uid, true, nil
}

func (r vmViewResolver) ViewPath(ctx context.Context, spaceUID, snapshotName string) (string, error) {
	bindings, err := storage.ListBindings(ctx, r.db)
	if err != nil {
		return "", err
	}
	for _, b := range bindings {
		if b.SpaceUID == spaceUID {
			return filepath.Join(filepath.Clean(b.Path), storage.SnapshotNamespace, snapshotName), nil
		}
	}
	return "", errs.E(errs.CodeNotFound, "vm: space has no backend binding", "spaceUid", spaceUID)
}

// ---- 捕获动词 stub(真 Engine 端口形状;restic 不在 golden,逐字披露
// 于场景文件头):对源路径做真实读回(视图内容冻结性/只读性)与原生
// subvolume 在册取证。 ------------------------------------------------------------

type vmCaptureEngine struct {
	mu         sync.Mutex
	root       string // 活空间根(视图腿在此漂移活数据)
	byTag      map[string][]string
	present    map[string]bool
	sources    map[string]string // tag → 本次捕获源(锚定 Root 的事实)
	captureLog []string          // 每次捕获的源路径,按序
}

func newVMCaptureEngine(root string) *vmCaptureEngine {
	return &vmCaptureEngine{
		root:    root,
		byTag:   map[string][]string{},
		present: map[string]bool{},
		sources: map[string]string{},
	}
}

func (e *vmCaptureEngine) FindByTag(_ context.Context, tag string) (string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := e.byTag[tag]
	if len(ids) == 0 {
		return "", false, nil
	}
	if len(ids) > 1 {
		return "", false, errs.E(errs.CodeObservationStale, "vm: ambiguous tag read-back")
	}
	return ids[0], true, nil
}

// Capture 是「备份源取快照视图」的取证点:视图腿(source 在 snapshot/
// 命名空间下)先漂移活数据 v1→v2,再读回视图必须仍是 v1(冻结性),
// 并钉只读性(EROFS)与原生在册(subvolume list -s);活路径腿只记账。
func (e *vmCaptureEngine) Capture(_ context.Context, source, tag string) (CaptureFacts, error) {
	e.mu.Lock()
	e.captureLog = append(e.captureLog, source)
	e.sources[tag] = source
	e.mu.Unlock()
	fmt.Printf("[vm] capture source: %s\n", source)

	if !strings.HasPrefix(source, e.root+string(filepath.Separator)+storage.SnapshotNamespace+"/") {
		// 活路径腿:无视图语义可证,记账即可。
		id := e.mint(tag)
		return CaptureFacts{SnapshotID: id, FilesNew: 1, TotalFilesProcessed: 1}, nil
	}

	// 证据1:活数据漂移后视图必须冻结(v1)。
	live := filepath.Join(e.root, "docs", "a.txt")
	if err := os.WriteFile(live, []byte("hello-v2\n"), 0o600); err != nil {
		return CaptureFacts{}, fmt.Errorf("vm: live drift failed: %w", err)
	}
	got, err := os.ReadFile(filepath.Join(source, "docs", "a.txt"))
	if err != nil {
		return CaptureFacts{}, fmt.Errorf("vm: view read of %s: %w", source, err)
	}
	fmt.Printf("[vm] view content read-back: %q (live now %q)\n", string(got), "hello-v2\n")
	if string(got) != "hello-v1\n" {
		return CaptureFacts{}, fmt.Errorf("vm: view drifted with live data: %q", string(got))
	}

	// 证据2:只读性(内核 EROFS;词形 d3z.9 腿3 同源)。
	probe := filepath.Join(source, ".vm-write-probe")
	f, werr := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE, 0o600)
	if werr == nil {
		_ = f.Close()
		_ = os.Remove(probe)
		return CaptureFacts{}, errors.New("vm: the view path is WRITABLE — not a read-only snapshot view")
	}
	fmt.Printf("[vm] view write probe refused: %v\n", werr)

	// 证据3:原生在册(btrfs subvolume list -s 逐字)。
	out, lerr := exec.Command("btrfs", "subvolume", "list", "-s", e.root).CombinedOutput()
	fmt.Printf("[vm] btrfs subvolume list -s %s:\n%s\n", e.root, strings.TrimSpace(string(out)))
	if lerr != nil || !strings.Contains(string(out), filepath.Base(source)) {
		return CaptureFacts{}, fmt.Errorf("vm: the view is not listed as a snapshot subvolume (err=%v)", lerr)
	}

	id := e.mint(tag)
	return CaptureFacts{SnapshotID: id, FilesNew: 2, TotalFilesProcessed: 2, TotalBytesProcessed: 18}, nil
}

func (e *vmCaptureEngine) mint(tag string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	sum := sha256.Sum256([]byte(tag + fmt.Sprint(time.Now().UnixNano())))
	id := hex.EncodeToString(sum[:])
	e.byTag[tag] = append(e.byTag[tag], id)
	e.present[id] = true
	return id
}

func (e *vmCaptureEngine) AcceptCapture(_ context.Context, tag, wantID string) (ReadbackFacts, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := e.byTag[tag]
	if len(ids) != 1 || ids[0] != wantID {
		return ReadbackFacts{}, errs.E(errs.CodeObservationStale, "vm: acceptance read-back absent or ambiguous")
	}
	root := e.sources[tag]
	if root == "" {
		return ReadbackFacts{}, errors.New("vm: no capture source recorded for the tag")
	}
	sum := sha256.Sum256([]byte("vm-manifest|" + tag + "|" + wantID))
	return ReadbackFacts{SnapshotID: wantID, Root: root, ManifestDigest: hex.EncodeToString(sum[:]), Items: 2}, nil
}

func (e *vmCaptureEngine) VerifyAnchored(_ context.Context, tag, wantID, anchorDigest string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	sum := sha256.Sum256([]byte("vm-manifest|" + tag + "|" + wantID))
	if hex.EncodeToString(sum[:]) != anchorDigest {
		return errors.Join(ErrReadbackRefuted, errs.E(errs.CodeObservationStale, "vm: anchored digest drift"))
	}
	return nil
}

func (e *vmCaptureEngine) AnchoredItems(_ context.Context, tag, wantID, anchorDigest string) (AnchoredManifest, error) {
	if err := e.VerifyAnchored(context.Background(), tag, wantID, anchorDigest); err != nil {
		return AnchoredManifest{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return AnchoredManifest{Root: e.sources[tag], Items: []ManifestItem{
		{RelativePath: "docs", Type: "dir"},
		{RelativePath: "docs/a.txt", Type: "file", Size: 9},
	}}, nil
}

func (e *vmCaptureEngine) PresentSnapshots(_ context.Context) (map[string]bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]bool, len(e.present))
	for id := range e.present {
		out[id] = true
	}
	return out, nil
}

func (e *vmCaptureEngine) RestoreItem(context.Context, string, string, string) (RestoreFacts, error) {
	return RestoreFacts{}, errors.New("vm: restore verbs not used by the capture-view legs")
}
func (e *vmCaptureEngine) RestoreExtract(context.Context, string, string) (RestoreFacts, error) {
	return RestoreFacts{}, errors.New("vm: restore verbs not used by the capture-view legs")
}
func (e *vmCaptureEngine) Remove(context.Context, []string) (RemovalReceipt, error) {
	return RemovalReceipt{}, errors.New("vm: removal not used by the capture-view legs")
}

// vmSpace 建一个 Managed 空间并绑定 provider/root(d3z.9 场景同款)。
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

func vmNewService(t *testing.T, db *sqlite.DB, eng *storage.SpaceSnapshotEngine, engine Engine, snap SnapshotEngine, resolver CaptureViewResolver) (*Service, *operation.Runner) {
	t.Helper()
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableSnapshots(snap); err != nil {
		t.Fatalf("EnableSnapshots: %v", err)
	}
	if err := svc.EnableCaptureViews(resolver); err != nil {
		t.Fatalf("EnableCaptureViews: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	rctx, stop := context.WithCancel(context.Background())
	t.Cleanup(func() { stop(); runner.Stop(context.Background()) })
	if err := runner.Start(rctx); err != nil {
		stop()
		t.Fatalf("runner.Start: %v", err)
	}
	return svc, runner
}

func TestVMBackupSnapshotViewChain(t *testing.T) {
	root := os.Getenv("BTRFS_SNAP_VIEW_ROOT")
	if root == "" {
		t.Skip("BTRFS_SNAP_VIEW_ROOT not set (run via backup-snapshot-view-vertical.sh)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	// ---- SNAPSHOT_VIEW 全链(真 btrfs 引擎 + 释放扩展) ----
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	eng, err := storage.NewSpaceSnapshotEngine(db, btrfs.NewSnapshotBackend())
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	space := vmSpace(t, db, "btview", storage.BackendBtrfs, root)
	capEng := newVMCaptureEngine(root)
	// sources 记账:Capture 记录源,AcceptCapture 以它为 manifest Root。
	svc, runner := vmNewService(t, db, eng, capEng, vmViewEngine{eng: eng, db: db}, vmViewResolver{db: db})

	task, err := CreateTask(ctx, db, TaskSpec{
		Name: "view", Source: root, Target: "/tmp/naslo-btview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	op, err := svc.SubmitRun(ctx, task.UID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	done := vmWaitTerminal(t, runner, ctx, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("view run landed %s (%s)", done.State, done.ErrorMessage)
	}
	fmt.Printf("[vm] run result: %s\n", string(done.Result))
	var result runResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatalf("result: %v", err)
	}
	if result.Consistency == nil || result.Consistency.Source != ConsistencySourceSnapshotView || !result.Consistency.Released {
		t.Fatalf("consistency = %+v, want released SNAPSHOT_VIEW", result.Consistency)
	}
	if !strings.HasPrefix(result.Consistency.Snapshot, "snap-") {
		t.Fatalf("view snapshot word form: %q", result.Consistency.Snapshot)
	}
	// 捕获源逐字 = 视图宿主路径。
	log := capEng.sourceLog()
	if len(log) != 1 || log[0] != filepath.Join(root, storage.SnapshotNamespace, result.Consistency.Snapshot) {
		t.Fatalf("capture sources = %v, want exactly the view path of %s", log, result.Consistency.Snapshot)
	}
	// 账本复合回执逐字上屏(一致性属性入账)。
	point, found, err := PointByRunKey(ctx, db, vmPointRunKeyOf(t, db, task.UID))
	if err != nil || !found {
		t.Fatalf("ledger row: %v, %v", found, err)
	}
	fmt.Printf("[vm] ledger receipt: %s\n", point.ReceiptJSON)
	if !strings.Contains(point.ReceiptJSON, `"consistency"`) || !strings.Contains(point.ReceiptJSON, ConsistencySourceSnapshotView) {
		t.Fatalf("receipt lacks the consistency document: %s", point.ReceiptJSON)
	}
	if point.ManifestRoot != log[0] {
		t.Fatalf("manifest root %q != view path %q", point.ManifestRoot, log[0])
	}
	// 清理不泄漏:产品快照历史与原生 subvolume 双面零残留。
	entries, err := svc.ListSnapshots(ctx, space)
	if err != nil || len(entries) != 0 {
		t.Fatalf("post-run snapshot history = %+v, %v (temp view leaked)", entries, err)
	}
	vmAssertNoSnapshotSubvolumes(t, root)

	// ---- 界外源:活路径诚实回退(SOURCE_OFF_SNAPSHOT_SPACE) ----
	liveDir := "/tmp/naslo-btview-live"
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	task2, err := CreateTask(ctx, db, TaskSpec{
		Name: "offspace", Source: liveDir, Target: "/tmp/naslo-btview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask2: %v", err)
	}
	op2, err := svc.SubmitRun(ctx, task2.UID)
	if err != nil {
		t.Fatalf("SubmitRun2: %v", err)
	}
	done2 := vmWaitTerminal(t, runner, ctx, op2.ID)
	if done2.State != operation.StateSucceeded {
		t.Fatalf("off-space run landed %s (%s)", done2.State, done2.ErrorMessage)
	}
	fmt.Printf("[vm] off-space result: %s\n", string(done2.Result))
	var result2 runResult
	if err := json.Unmarshal(done2.Result, &result2); err != nil || result2.Consistency == nil {
		t.Fatalf("off-space result: %v", err)
	}
	if result2.Consistency.Source != ConsistencySourceLiveFile || result2.Consistency.Reason != ReasonCaptureSourceOffSpace {
		t.Fatalf("off-space consistency = %+v, want LIVE_FILE/%s", result2.Consistency, ReasonCaptureSourceOffSpace)
	}
	log = capEng.sourceLog()
	if len(log) != 2 || log[1] != liveDir {
		t.Fatalf("off-space capture source = %v, want %s", log, liveDir)
	}

	// ---- 能力组合门:无释放扩展 → 零创建 + 活路径回退(逐字词) ----
	db2, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control2.db"), Bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	eng2, err := storage.NewSpaceSnapshotEngine(db2, btrfs.NewSnapshotBackend())
	if err != nil {
		t.Fatal(err)
	}
	vmSpace(t, db2, "btview2", storage.BackendBtrfs, root)
	capEng2 := newVMCaptureEngine(root)
	svc2, runner2 := vmNewService(t, db2, eng2, capEng2, plainViewEngine{inner: vmViewEngine{eng: eng2, db: db2}}, vmViewResolver{db: db2})
	task3, err := CreateTask(ctx, db2, TaskSpec{
		Name: "gate", Source: root, Target: "/tmp/naslo-btview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	op3, err := svc2.SubmitRun(ctx, task3.UID)
	if err != nil {
		t.Fatalf("SubmitRun3: %v", err)
	}
	done3 := vmWaitTerminal(t, runner2, ctx, op3.ID)
	if done3.State != operation.StateSucceeded {
		t.Fatalf("gate run landed %s (%s)", done3.State, done3.ErrorMessage)
	}
	fmt.Printf("[vm] gate result: %s\n", string(done3.Result))
	var result3 runResult
	if err := json.Unmarshal(done3.Result, &result3); err != nil || result3.Consistency == nil {
		t.Fatalf("gate result: %v", err)
	}
	if result3.Consistency.Source != ConsistencySourceLiveFile || result3.Consistency.Reason != ReasonSnapshotViewReleaseUnavailable {
		t.Fatalf("gate consistency = %+v, want LIVE_FILE/%s", result3.Consistency, ReasonSnapshotViewReleaseUnavailable)
	}
	// 零创建:能力组合不完整不制造临时快照(discipline 7)。
	if log3 := capEng2.sourceLog(); len(log3) != 1 || log3[0] != root {
		t.Fatalf("gate capture sources = %v, want the live root only", log3)
	}
	if gentries, _ := eng2.ListSnapshots(ctx, space2Of(t, db2, root)); len(gentries) != 0 {
		t.Fatalf("gate leg manufactured snapshots: %+v", gentries)
	}
	vmAssertNoSnapshotSubvolumes(t, root)
	t.Log("LEG-VM chain complete: view captured/released/recorded, fallbacks typed")
}

func (e *vmCaptureEngine) sourceLog() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.captureLog...)
}

func space2Of(t *testing.T, db *sqlite.DB, root string) string {
	t.Helper()
	bindings, err := storage.ListBindings(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if filepath.Clean(b.Path) == filepath.Clean(root) {
			return b.SpaceUID
		}
	}
	t.Fatal("no binding for root")
	return ""
}

func vmPointRunKeyOf(t *testing.T, db *sqlite.DB, taskUID string) string {
	t.Helper()
	points, err := PointsByTask(context.Background(), db, taskUID)
	if err != nil || len(points) == 0 {
		t.Fatalf("points: %v (n=%d)", err, len(points))
	}
	return points[len(points)-1].RunKey
}

func vmAssertNoSnapshotSubvolumes(t *testing.T, root string) {
	t.Helper()
	out, err := exec.Command("btrfs", "subvolume", "list", "-s", root).CombinedOutput()
	if err != nil {
		t.Fatalf("native re-list failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	fmt.Printf("[vm] post-run btrfs subvolume list -s %s:\n%s\n", root, strings.TrimSpace(string(out)))
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "path "+storage.SnapshotNamespace+"/") {
			t.Fatalf("native history carries a residual snapshot: %s", strings.TrimSpace(line))
		}
	}
}
VMLEGS_EOF
cp -f "$snapshot/internal/domain/protection/zz_backup_view_vm_test.go" "$build/zz_backup_view_vm_test.go.archive"

# 注入 ZFS 引擎适配腿(两模式都注入:同一包同编译,各自 env 门控只跑
# 本模式的测试;不进仓库,运行副本归档 build/)。
cat > "$snapshot/internal/domain/protection/zz_backup_view_vm_zfs_test.go" <<'VMZFS_EOF'
// zz_backup_view_vm_zfs_test.go — naslo-dpt.8 ZFS 引擎腿(残差补齐,由
// tests/vm/scenarios/backup-snapshot-view-vertical.sh ENGINE=zfs 构建期
// 写入 HEAD 快照;本文件不进仓库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 【引擎适配器承载,ZFS 词形实机钉死】vmZFSEngine 实现 protection.
// SnapshotEngine 端口 + SnapshotViewRelease 扩展,命令缝=真 zfs 二进制
// (词形照 naslo-0t4.3 providers/zfs 实机钉样):
//   - 创建:`zfs snapshot <ds@snap>`(即时 COW,原生只读);
//   - 重列:`zfs list -H -p -t snapshot -o name,guid,creation -r <ds>`
//     (TAB 分列;creation 是 epoch 绝对秒,无时区词面陷阱);
//   - 释放:`zfs destroy <ds@snap>`(单对象,无 -r/-R/-f)+ 重列
//     gone-verify(结局不可证明包 ErrUncertain,端口契约逐字)。
//
// 读视图 = 数据集挂载点下原生 .zfs/snapshot/<name>(OpenZFS snapdir;
// 直接路径访问)。域链(handleRun/一致性落账/能力组合门)与 btrfs 腿
// 同一份产品代码——「域端口按 spaceUID 寻址后端无关」由此实证。
package protection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// vmZFSEngine 是 ZFS 快照引擎的测试适配器(产品装配适配器落地前的
// 真机证据件;生产装配归 0t4.3 系装配票,场景文件头逐字披露)。
type vmZFSEngine struct {
	ds string // 数据集(zfs list/snapshot/destroy 的目标)
	mp string // 数据集挂载点(视图宿主路径根)
}

var _ SnapshotEngine = vmZFSEngine{}
var _ SnapshotViewRelease = vmZFSEngine{}

func (a vmZFSEngine) ProbeSnapshotSupport(ctx context.Context, spaceUID string) (SnapshotSupport, error) {
	out, err := exec.CommandContext(ctx, "zfs", "list", "-H", "-o", "name", a.ds).CombinedOutput()
	fmt.Printf("[vm] zfs list -H -o name %s → rc=%v out=%q\n", a.ds, err, strings.TrimSpace(string(out)))
	if err != nil {
		return SnapshotSupport{}, err
	}
	return SnapshotSupport{Supported: true}, nil
}

// ListSnapshots 按产品窄缝读回:重列命令逐字上屏,TAB 分列(0t4.3 钉样
// 词形),creation epoch 绝对秒读入。空历史 = 空 slice(合法缺席)。
func (a vmZFSEngine) ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntry, error) {
	out, err := exec.CommandContext(ctx, "zfs", "list", "-H", "-p", "-t", "snapshot", "-o", "name,guid,creation", "-r", a.ds).CombinedOutput()
	fmt.Printf("[vm] zfs list -H -p -t snapshot -o name,guid,creation -r %s:\n%s\n", a.ds, strings.TrimSpace(string(out)))
	if err != nil {
		return nil, err
	}
	entries := []SnapshotEntry{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 3 || !strings.HasPrefix(f[0], a.ds+"@") {
			continue
		}
		name := strings.TrimPrefix(f[0], a.ds+"@")
		var created time.Time
		if sec, perr := strconv.ParseInt(f[2], 10, 64); perr == nil {
			created = time.Unix(sec, 0).UTC()
		}
		entries = append(entries, SnapshotEntry{Name: name, CreatedAt: created})
	}
	return entries, nil
}

func (a vmZFSEngine) CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error) {
	name := storage.SnapshotNameFor(time.Now())
	out, err := exec.CommandContext(ctx, "zfs", "snapshot", a.ds+"@"+name).CombinedOutput()
	fmt.Printf("[vm] zfs snapshot %s@%s → rc=%v out=%q\n", a.ds, name, err, strings.TrimSpace(string(out)))
	if err != nil {
		return SnapshotEntry{}, errs.E(errs.CodeDependencyBlocked,
			"vm: zfs snapshot create failed: "+strings.TrimSpace(string(out)), "snapshot", name)
	}
	// 写后必观察:重列在册认账(creation 事实读回);读不了 = 结果不明。
	entries, lerr := a.ListSnapshots(ctx, spaceUID)
	if lerr != nil {
		return SnapshotEntry{}, fmt.Errorf("%w: vm: post-create re-list failed: %s", ErrUncertain, lerr.Error())
	}
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	return SnapshotEntry{}, fmt.Errorf("%w: vm: snapshot %s absent from post-create re-list", ErrUncertain, name)
}

func (a vmZFSEngine) viewPathOf(name string) string {
	return filepath.Join(a.mp, ".zfs", "snapshot", name)
}

func (a vmZFSEngine) SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]ManifestItem, error) {
	p := a.viewPathOf(snapshotName)
	if rel != "" {
		p = filepath.Join(p, filepath.FromSlash(rel))
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	out := []ManifestItem{}
	if !fi.IsDir() {
		return append(out, ManifestItem{RelativePath: rel, Type: "file", Size: fi.Size()}), nil
	}
	dir, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	for _, d := range dir {
		childRel := d.Name()
		if rel != "" {
			childRel = rel + "/" + d.Name()
		}
		cfi, err := d.Info()
		if err != nil {
			return nil, err
		}
		if cfi.IsDir() {
			out = append(out, ManifestItem{RelativePath: childRel, Type: "dir"})
		} else {
			out = append(out, ManifestItem{RelativePath: childRel, Type: "file", Size: cfi.Size()})
		}
	}
	return out, nil
}

func (a vmZFSEngine) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	if rel == "" {
		return nil, 0, errors.New("vm: snapshot root is a directory")
	}
	p := filepath.Join(a.viewPathOf(snapshotName), filepath.FromSlash(rel))
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

// ReleaseSnapshot 是 dpt.8 释放扩展(ZFS 测试世界):`zfs destroy
// <ds@snap>` 单对象销毁(无 -r/-R/-f,0t4.3 词形)+ 引擎重列
// gone-verify——结局不可证明包 protection.ErrUncertain(端口契约逐字)。
func (a vmZFSEngine) ReleaseSnapshot(ctx context.Context, spaceUID, snapshotName string) error {
	out, rerr := exec.CommandContext(ctx, "zfs", "destroy", a.ds+"@"+snapshotName).CombinedOutput()
	fmt.Printf("[vm] zfs destroy %s@%s → rc=%v out=%q\n", a.ds, snapshotName, rerr, strings.TrimSpace(string(out)))
	if rerr != nil {
		return errs.E(errs.CodeDependencyBlocked,
			"vm: zfs destroy failed: "+strings.TrimSpace(string(out)), "snapshot", snapshotName)
	}
	entries, lerr := a.ListSnapshots(ctx, spaceUID)
	if lerr != nil {
		return fmt.Errorf("%w: vm: post-release re-list failed: %s", ErrUncertain, lerr.Error())
	}
	for _, e := range entries {
		if e.Name == snapshotName {
			return fmt.Errorf("%w: vm: snapshot %s still answers after destroy", ErrUncertain, snapshotName)
		}
	}
	return nil
}

// vmZFSPlainEngine 是不带释放扩展的同形投影(能力组合门腿的输入)。
type vmZFSPlainEngine struct{ inner vmZFSEngine }

var _ SnapshotEngine = vmZFSPlainEngine{}

func (e vmZFSPlainEngine) ProbeSnapshotSupport(ctx context.Context, s string) (SnapshotSupport, error) {
	return e.inner.ProbeSnapshotSupport(ctx, s)
}
func (e vmZFSPlainEngine) ListSnapshots(ctx context.Context, s string) ([]SnapshotEntry, error) {
	return e.inner.ListSnapshots(ctx, s)
}
func (e vmZFSPlainEngine) CreateSnapshot(ctx context.Context, s string) (SnapshotEntry, error) {
	return e.inner.CreateSnapshot(ctx, s)
}
func (e vmZFSPlainEngine) SnapshotEntries(ctx context.Context, sp, name, rel string) ([]ManifestItem, error) {
	return e.inner.SnapshotEntries(ctx, sp, name, rel)
}
func (e vmZFSPlainEngine) OpenSnapshotFile(ctx context.Context, sp, name, rel string) (io.ReadCloser, int64, error) {
	return e.inner.OpenSnapshotFile(ctx, sp, name, rel)
}

// vmZFSResolver 是装配同形视图解析器(backupViewResolver 同形状,ZFS
// 绑定;绑定事实源=控制库,视图路径=绑定挂载点/.zfs/snapshot/<名>)。
type vmZFSResolver struct{ db *sqlite.DB }

var _ CaptureViewResolver = vmZFSResolver{}

func (r vmZFSResolver) ViewSpace(_ context.Context, source string) (string, bool, error) {
	bindings, err := storage.ListBindings(context.Background(), r.db)
	if err != nil {
		return "", false, err
	}
	best := ""
	var uid string
	for _, b := range bindings {
		if b.Provider != storage.BackendZFS || strings.TrimSpace(b.Path) == "" {
			continue
		}
		root := filepath.Clean(b.Path)
		if source != root && !strings.HasPrefix(source, root+string(filepath.Separator)) {
			continue
		}
		if len(root) >= len(best) {
			best, uid = root, b.SpaceUID
		}
	}
	if uid == "" {
		return "", false, nil
	}
	return uid, true, nil
}

func (r vmZFSResolver) ViewPath(_ context.Context, spaceUID, snapshotName string) (string, error) {
	bindings, err := storage.ListBindings(context.Background(), r.db)
	if err != nil {
		return "", err
	}
	for _, b := range bindings {
		if b.SpaceUID == spaceUID {
			return filepath.Join(filepath.Clean(b.Path), ".zfs", "snapshot", snapshotName), nil
		}
	}
	return "", errs.E(errs.CodeNotFound, "vm: space has no backend binding", "spaceUid", spaceUID)
}

// vmZCaptureEngine 是捕获动词 stub(真 Engine 端口形状;restic 不在
// golden,逐字披露于场景文件头),视图前缀 = 挂载点/.zfs/snapshot/。
// 取证点同 btrfs 腿:活数据漂移后视图冻结(v1)/写探针拒绝(errno 词形
// 逐字)/原生在册(zfs list -t snapshot,@<名> 在册)。
type vmZCaptureEngine struct {
	mu         sync.Mutex
	root       string // 活空间挂载点(视图腿在此漂移活数据)
	viewPrefix string // 视图路径前缀(root/.zfs/snapshot/)
	ds         string // 数据集(原生在册取证目标)
	byTag      map[string][]string
	present    map[string]bool
	sources    map[string]string // tag → 本次捕获源(锚定 Root 的事实)
	captureLog []string          // 每次捕获的源路径,按序
}

func newVMZCaptureEngine(root, ds string) *vmZCaptureEngine {
	return &vmZCaptureEngine{
		root:       root,
		ds:         ds,
		viewPrefix: filepath.Join(root, ".zfs", "snapshot") + string(filepath.Separator),
		byTag:      map[string][]string{},
		present:    map[string]bool{},
		sources:    map[string]string{},
	}
}

func (e *vmZCaptureEngine) FindByTag(_ context.Context, tag string) (string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := e.byTag[tag]
	if len(ids) == 0 {
		return "", false, nil
	}
	if len(ids) > 1 {
		return "", false, errs.E(errs.CodeObservationStale, "vm: ambiguous tag read-back")
	}
	return ids[0], true, nil
}

func (e *vmZCaptureEngine) Capture(_ context.Context, source, tag string) (CaptureFacts, error) {
	e.mu.Lock()
	e.captureLog = append(e.captureLog, source)
	e.sources[tag] = source
	e.mu.Unlock()
	fmt.Printf("[vm] capture source: %s\n", source)

	if !strings.HasPrefix(source, e.viewPrefix) {
		// 活路径腿:无视图语义可证,记账即可。
		id := e.mint(tag)
		return CaptureFacts{SnapshotID: id, FilesNew: 1, TotalFilesProcessed: 1}, nil
	}

	// 证据1:活数据漂移后视图必须冻结(v1)。
	live := filepath.Join(e.root, "docs", "a.txt")
	if err := os.WriteFile(live, []byte("hello-v2\n"), 0o600); err != nil {
		return CaptureFacts{}, fmt.Errorf("vm: live drift failed: %w", err)
	}
	got, err := os.ReadFile(filepath.Join(source, "docs", "a.txt"))
	if err != nil {
		return CaptureFacts{}, fmt.Errorf("vm: view read of %s: %w", source, err)
	}
	fmt.Printf("[vm] view content read-back: %q (live now %q)\n", string(got), "hello-v2\n")
	if string(got) != "hello-v1\n" {
		return CaptureFacts{}, fmt.Errorf("vm: view drifted with live data: %q", string(got))
	}

	// 证据2:只读性(写探针被拒;errno 词形逐字上屏,不预设)。
	probe := filepath.Join(source, ".vm-write-probe")
	f, werr := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE, 0o600)
	if werr == nil {
		_ = f.Close()
		_ = os.Remove(probe)
		return CaptureFacts{}, errors.New("vm: the view path is WRITABLE — not a read-only snapshot view")
	}
	fmt.Printf("[vm] view write probe refused: %v\n", werr)

	// 证据3:原生在册(zfs list -t snapshot 逐字;@<名> 在册)。
	out, lerr := exec.Command("zfs", "list", "-H", "-t", "snapshot", "-o", "name,creation", "-r", e.ds).CombinedOutput()
	fmt.Printf("[vm] zfs list -H -t snapshot -o name,creation -r %s:\n%s\n", e.ds, strings.TrimSpace(string(out)))
	if lerr != nil || !strings.Contains(string(out), "@"+filepath.Base(source)) {
		return CaptureFacts{}, fmt.Errorf("vm: the view is not listed as a zfs snapshot (err=%v)", lerr)
	}

	id := e.mint(tag)
	return CaptureFacts{SnapshotID: id, FilesNew: 2, TotalFilesProcessed: 2, TotalBytesProcessed: 18}, nil
}

func (e *vmZCaptureEngine) mint(tag string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	sum := sha256.Sum256([]byte(tag + fmt.Sprint(time.Now().UnixNano())))
	id := hex.EncodeToString(sum[:])
	e.byTag[tag] = append(e.byTag[tag], id)
	e.present[id] = true
	return id
}

func (e *vmZCaptureEngine) sourceLog() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.captureLog...)
}

func (e *vmZCaptureEngine) AcceptCapture(_ context.Context, tag, wantID string) (ReadbackFacts, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := e.byTag[tag]
	if len(ids) != 1 || ids[0] != wantID {
		return ReadbackFacts{}, errs.E(errs.CodeObservationStale, "vm: acceptance read-back absent or ambiguous")
	}
	root := e.sources[tag]
	if root == "" {
		return ReadbackFacts{}, errors.New("vm: no capture source recorded for the tag")
	}
	sum := sha256.Sum256([]byte("vm-manifest|" + tag + "|" + wantID))
	return ReadbackFacts{SnapshotID: wantID, Root: root, ManifestDigest: hex.EncodeToString(sum[:]), Items: 2}, nil
}

func (e *vmZCaptureEngine) VerifyAnchored(_ context.Context, tag, wantID, anchorDigest string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	sum := sha256.Sum256([]byte("vm-manifest|" + tag + "|" + wantID))
	if hex.EncodeToString(sum[:]) != anchorDigest {
		return errors.Join(ErrReadbackRefuted, errs.E(errs.CodeObservationStale, "vm: anchored digest drift"))
	}
	return nil
}

func (e *vmZCaptureEngine) AnchoredItems(_ context.Context, tag, wantID, anchorDigest string) (AnchoredManifest, error) {
	if err := e.VerifyAnchored(context.Background(), tag, wantID, anchorDigest); err != nil {
		return AnchoredManifest{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return AnchoredManifest{Root: e.sources[tag], Items: []ManifestItem{
		{RelativePath: "docs", Type: "dir"},
		{RelativePath: "docs/a.txt", Type: "file", Size: 9},
	}}, nil
}

func (e *vmZCaptureEngine) PresentSnapshots(_ context.Context) (map[string]bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]bool, len(e.present))
	for id := range e.present {
		out[id] = true
	}
	return out, nil
}

func (e *vmZCaptureEngine) RestoreItem(context.Context, string, string, string) (RestoreFacts, error) {
	return RestoreFacts{}, errors.New("vm: restore verbs not used by the capture-view legs")
}
func (e *vmZCaptureEngine) RestoreExtract(context.Context, string, string) (RestoreFacts, error) {
	return RestoreFacts{}, errors.New("vm: restore verbs not used by the capture-view legs")
}
func (e *vmZCaptureEngine) Remove(context.Context, []string) (RemovalReceipt, error) {
	return RemovalReceipt{}, errors.New("vm: removal not used by the capture-view legs")
}

// vmAssertNoZFSSnapshots 是释放不泄漏的原生复核(重列空集逐字)。
func vmAssertNoZFSSnapshots(t *testing.T, ds string) {
	t.Helper()
	out, err := exec.Command("zfs", "list", "-H", "-t", "snapshot", "-o", "name", "-r", ds).CombinedOutput()
	if err != nil {
		t.Fatalf("native re-list failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	fmt.Printf("[vm] post-run zfs list -H -t snapshot -o name -r %s:\n%s\n", ds, strings.TrimSpace(string(out)))
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("native history carries residual snapshots: %s", strings.TrimSpace(string(out)))
	}
}

func TestVMBackupSnapshotViewChainZFS(t *testing.T) {
	ds := os.Getenv("ZFS_SNAP_VIEW_DS")
	mp := os.Getenv("ZFS_SNAP_VIEW_MP")
	if ds == "" || mp == "" {
		t.Skip("ZFS_SNAP_VIEW_DS/ZFS_SNAP_VIEW_MP not set (run via backup-snapshot-view-vertical.sh ENGINE=zfs)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	// ---- SNAPSHOT_VIEW 全链(真 zfs 引擎适配 + 释放扩展) ----
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	space := vmSpace(t, db, "ztview", storage.BackendZFS, mp)
	capEng := newVMZCaptureEngine(mp, ds)
	svc, runner := vmNewService(t, db, nil, capEng, vmZFSEngine{ds: ds, mp: mp}, vmZFSResolver{db: db})

	task, err := CreateTask(ctx, db, TaskSpec{
		Name: "zview", Source: mp, Target: "/tmp/naslo-ztview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	op, err := svc.SubmitRun(ctx, task.UID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	done := vmWaitTerminal(t, runner, ctx, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("view run landed %s (%s)", done.State, done.ErrorMessage)
	}
	fmt.Printf("[vm] run result: %s\n", string(done.Result))
	var result runResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatalf("result: %v", err)
	}
	if result.Consistency == nil || result.Consistency.Source != ConsistencySourceSnapshotView || !result.Consistency.Released {
		t.Fatalf("consistency = %+v, want released SNAPSHOT_VIEW (zfs engine)", result.Consistency)
	}
	if !strings.HasPrefix(result.Consistency.Snapshot, "snap-") {
		t.Fatalf("view snapshot word form: %q", result.Consistency.Snapshot)
	}
	// 捕获源逐字 = ZFS 原生视图路径(挂载点/.zfs/snapshot/<名>)。
	log := capEng.sourceLog()
	if len(log) != 1 || log[0] != filepath.Join(mp, ".zfs", "snapshot", result.Consistency.Snapshot) {
		t.Fatalf("capture sources = %v, want exactly the zfs view path of %s", log, result.Consistency.Snapshot)
	}
	// 账本复合回执逐字上屏(一致性属性入账)。
	point, found, err := PointByRunKey(ctx, db, vmPointRunKeyOf(t, db, task.UID))
	if err != nil || !found {
		t.Fatalf("ledger row: %v, %v", found, err)
	}
	fmt.Printf("[vm] ledger receipt: %s\n", point.ReceiptJSON)
	if !strings.Contains(point.ReceiptJSON, `"consistency"`) || !strings.Contains(point.ReceiptJSON, ConsistencySourceSnapshotView) {
		t.Fatalf("receipt lacks the consistency document: %s", point.ReceiptJSON)
	}
	if point.ManifestRoot != log[0] {
		t.Fatalf("manifest root %q != zfs view path %q", point.ManifestRoot, log[0])
	}
	// 清理不泄漏:产品快照历史与原生 zfs 快照双面零残留。
	entries, err := svc.ListSnapshots(ctx, space)
	if err != nil || len(entries) != 0 {
		t.Fatalf("post-run snapshot history = %+v, %v (temp view leaked)", entries, err)
	}
	vmAssertNoZFSSnapshots(t, ds)

	// ---- 界外源:活路径诚实回退(SOURCE_OFF_SNAPSHOT_SPACE) ----
	liveDir := "/tmp/naslo-ztview-live"
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	task2, err := CreateTask(ctx, db, TaskSpec{
		Name: "zoffspace", Source: liveDir, Target: "/tmp/naslo-ztview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateTask2: %v", err)
	}
	op2, err := svc.SubmitRun(ctx, task2.UID)
	if err != nil {
		t.Fatalf("SubmitRun2: %v", err)
	}
	done2 := vmWaitTerminal(t, runner, ctx, op2.ID)
	if done2.State != operation.StateSucceeded {
		t.Fatalf("off-space run landed %s (%s)", done2.State, done2.ErrorMessage)
	}
	fmt.Printf("[vm] off-space result: %s\n", string(done2.Result))
	var result2 runResult
	if err := json.Unmarshal(done2.Result, &result2); err != nil || result2.Consistency == nil {
		t.Fatalf("off-space result: %v", err)
	}
	if result2.Consistency.Source != ConsistencySourceLiveFile || result2.Consistency.Reason != ReasonCaptureSourceOffSpace {
		t.Fatalf("off-space consistency = %+v, want LIVE_FILE/%s", result2.Consistency, ReasonCaptureSourceOffSpace)
	}
	log = capEng.sourceLog()
	if len(log) != 2 || log[1] != liveDir {
		t.Fatalf("off-space capture source = %v, want %s", log, liveDir)
	}

	// ---- 能力组合门:无释放扩展 → 零创建 + 活路径回退(逐字词;ZFS) ----
	db2, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control2.db"), Bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	space2 := vmSpace(t, db2, "ztview2", storage.BackendZFS, mp)
	capEng2 := newVMZCaptureEngine(mp, ds)
	svc2, runner2 := vmNewService(t, db2, nil, capEng2, vmZFSPlainEngine{inner: vmZFSEngine{ds: ds, mp: mp}}, vmZFSResolver{db: db2})
	task3, err := CreateTask(ctx, db2, TaskSpec{
		Name: "zgate", Source: mp, Target: "/tmp/naslo-ztview/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	op3, err := svc2.SubmitRun(ctx, task3.UID)
	if err != nil {
		t.Fatalf("SubmitRun3: %v", err)
	}
	done3 := vmWaitTerminal(t, runner2, ctx, op3.ID)
	if done3.State != operation.StateSucceeded {
		t.Fatalf("gate run landed %s (%s)", done3.State, done3.ErrorMessage)
	}
	fmt.Printf("[vm] gate result: %s\n", string(done3.Result))
	var result3 runResult
	if err := json.Unmarshal(done3.Result, &result3); err != nil || result3.Consistency == nil {
		t.Fatalf("gate result: %v", err)
	}
	if result3.Consistency.Source != ConsistencySourceLiveFile || result3.Consistency.Reason != ReasonSnapshotViewReleaseUnavailable {
		t.Fatalf("gate consistency = %+v, want LIVE_FILE/%s", result3.Consistency, ReasonSnapshotViewReleaseUnavailable)
	}
	// 零创建:能力组合不完整不制造临时快照(discipline 7,ZFS 词形)。
	if log3 := capEng2.sourceLog(); len(log3) != 1 || log3[0] != mp {
		t.Fatalf("gate capture sources = %v, want the live mountpoint only", log3)
	}
	if gentries, _ := svc2.ListSnapshots(ctx, space2); len(gentries) != 0 {
		t.Fatalf("gate leg manufactured snapshots: %+v", gentries)
	}
	vmAssertNoZFSSnapshots(t, ds)
	t.Log("LEG-VM-ZFS chain complete: view captured/released/recorded, fallbacks typed (zfs engine)")
}
VMZFS_EOF
cp -f "$snapshot/internal/domain/protection/zz_backup_view_vm_zfs_test.go" "$build/zz_backup_view_vm_zfs_test.go.archive"

( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$build/backup-snapshot-view.test" ./internal/domain/protection/ ) \
  || { echo "产品链测试二进制编译失败,停"; exit 2; }
bin_sha="$(sha256sum "$build/backup-snapshot-view.test" | awk '{print $1}')"
echo "build: backup-snapshot-view.test sha256=$bin_sha"
cp -f "$here/$(basename "$0")" "$build/backup-snapshot-view-vertical.sh.archive"

# ── 上节点 ────────────────────────────────────────────────────────────────
case "$engine" in
  btrfs) paydir=/tmp/naslo-btview ;;
  zfs)   paydir=/tmp/naslo-ztview ;;
esac
r() { ./vm exec "$node" "$@"; }
r "rm -rf $paydir && mkdir -p $paydir"
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$build/backup-snapshot-view.test" "naslab@$ip:$paydir/product.test"
r "chmod 755 $paydir/product.test"

# 载荷生成:宿主只注入二进制 sha 一行,其余逐字为载荷本体(按引擎分模式;
# btrfs 载荷保持已入账形状不动)。
remote_script="$build/btview-remote-$ts.sh"
{
  echo "BIN_SHA='${bin_sha}'"
  if [ "$engine" = btrfs ]; then
    cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-dpt.8 Backup 一致性读视图 — 节点内载荷(由
# backup-snapshot-view-vertical.sh 生成,root 执行)----
# shellcheck shell=bash
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }
leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }
note(){ printf '  [note] %s\n' "$*"; }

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
BIN=/tmp/naslo-btview/product.test

cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  if mountpoint -q "$MP" 2>/dev/null; then umount "$MP" 2>/dev/null || true; fi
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

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(btrfs-progs 在册/NASDISK1 裸盘)"
run "btrfs-progs 在册(版本逐字)" 0 btrfs --version
D1="$(disk_by_id 1 || true)"
printf '    D1=%s\n' "$D1"
if [ -n "$D1" ]; then ok "数据盘 by-id 发现"; else no "数据盘 by-id 发现"; SCOPE_OK=0; fi
[ -n "$D1" ] && scope_gate "$D1"
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~3)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:建盘与活数据 ----------------
leg_begin "腿2 建盘与活数据(mkfs.btrfs single → mount → v1 数据)"
run "mkfs.btrfs single(-f 幂等重入安全)" 0 mkfs.btrfs -f -d single -m single -L btview "$D1"
udevadm settle 2>/dev/null || true
mkdir -p "$MP"
run "mount $MP" 0 mount "$D1" "$MP"
has "btrfs" "$(stat -f -c %T "$MP")" && ok "挂载点文件系统 = btrfs($(stat -f -c %T "$MP"))" || no "挂载点非 btrfs"
mkdir -p "$MP/docs"
echo "hello-v1" > "$MP/docs/a.txt"
[ "$(cat "$MP/docs/a.txt")" = "hello-v1" ] && ok "活数据 v1 落盘读回(视图创建时的世界)" || no "活数据 v1 落盘"
leg_end "LEG2_RESULT:"

# ---------------- 腿3:产品链(测试二进制) ----------------
leg_begin "腿3 产品链(视图获取→捕获→释放不泄漏→一致性落账;回退与能力门)"
SHA_NOW="$(sha256sum "$BIN" | awk '{print $1}')"
[ "$SHA_NOW" = "$BIN_SHA" ] && ok "传输 sha256 比对一致" || no "传输 sha256 漂移($SHA_NOW != $BIN_SHA)"
TEST_OUT="$(BTRFS_SNAP_VIEW_ROOT=$MP "$BIN" -test.v -test.run '^TestVMBackupSnapshotViewChain$' -test.count=1 -test.timeout=300s 2>&1)"; RC=$?
printf '%s\n' "$TEST_OUT"
if [ "$RC" -eq 0 ] && has '^PASS$' "$TEST_OUT"; then
  ok "产品链全绿(视图捕获源逐字/冻结性/只读性/原生在册/释放零残留/一致性落账/两回退腿)"
else
  no "产品链测试失败(rc=$RC)"
fi
leg_end "LEG3_RESULT:"
REMOTE_PAYLOAD_EOF
  else
    cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-dpt.8 Backup 一致性读视图 — ZFS 引擎腿节点内载荷(由
# backup-snapshot-view-vertical.sh ENGINE=zfs 生成,root 执行)----
# shellcheck shell=bash
set -u

PASS=0; FAIL=0; LEG_BASE=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
has(){ printf '%s\n' "$2" | grep -qE -- "$1"; }
leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

disk_by_id(){ local n="$1" p
  p="/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK$n"
  if [ -e "$p" ]; then printf '%s\n' "$p"; return 0; fi
  for p in /dev/disk/by-id/scsi-*NASDISK"$n"; do
    if [ -e "$p" ]; then note "by-id 形态与预期不同: $p(逐字在案,按实际引用继续)"; printf '%s\n' "$p"; return 0; fi
  done
  return 1; }
note(){ printf '  [note] %s\n' "$*"; }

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
POOL=naslozt
DS=naslozt/zview
MP=/naslo-ztview
CF=/var/lib/nasd/zfs/zpool.cache # nasd 时代捕获常量(两进程归属随第二批链动词裁决,naslo-mht4 注记)
BIN=/tmp/naslo-ztview/product.test

cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  local i sig
  for i in 1 2 3; do
    zpool list -H -o name 2>/dev/null | grep -qx "$POOL" || break
    zpool destroy -f "$POOL" >/dev/null 2>&1 || true
  done
  if [ -n "$D1" ]; then
    for i in 1 2 3; do
      sig="$(lsblk -no FSTYPE "$(readlink -f "$D1")" 2>/dev/null | tr -d '[:space:]')"
      [ -z "$sig" ] && break
      wipefs -a "$D1" >/dev/null 2>&1 || true
    done
  fi
  rm -rf /var/lib/nasd/zfs /tmp/naslo-ztview /tmp/naslo-ztview-live
  echo "-- teardown 后写后观察 --"
  if zpool list -H -o name 2>/dev/null | grep -qx "$POOL"; then
    echo "  残留池: $POOL"
  else
    echo "  零残留: 池 $POOL 已销毁(zpool list 无条目)"
  fi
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

# ---------------- 腿1:前置与范围闸 ----------------
leg_begin "腿1 前置与范围闸(zfs 在册/NASDISK1 裸盘/池名空闲)"
run "zfs 在册(版本逐字)" 0 zfs version
D1="$(disk_by_id 1 || true)"
printf '    D1=%s\n' "$D1"
if [ -n "$D1" ]; then ok "数据盘 by-id 发现"; else no "数据盘 by-id 发现"; SCOPE_OK=0; fi
[ -n "$D1" ] && scope_gate "$D1"
if zpool list -H -o name 2>/dev/null | grep -qx "$POOL"; then
  no "池名 $POOL 已被占用(范围闸拒绝)"; SCOPE_OK=0
else
  ok "池名 $POOL 空闲"
fi
# /var/lib/nasd/zfs 是退役合一装配的捕获常量(naslo-mht4 语义注记:zfs 族
# 两进程归属随 nas-manager 第二批链动词裁决);本腿保留字面量作契约捕获。
mkdir -p /var/lib/nasd/zfs
if [ -d /var/lib/nasd/zfs ]; then
  ok "产品状态目录 /var/lib/nasd/zfs 就绪(nasd 时代捕获常量,写后必观察)"
else
  no "产品状态目录创建失败"
fi
leg_end "LEG1_RESULT:"

if [ "$SCOPE_OK" != "1" ]; then
  echo
  echo "范围闸未通过 — 破坏性腿(2~3)全部不执行(fail closed)"
  echo "LEG2_RESULT: FAIL(范围闸未通过)"
  echo "LEG3_RESULT: FAIL(范围闸未通过)"
  exit 0
fi

# ---------------- 腿2:建池与活数据(0t4.3 产品模板逐字) ----------------
leg_begin "腿2 建池与活数据(zpool create 单盘产品模板 → zfs create noauto → 显式挂载 → v1 数据)"
run "zpool create(产品模板逐字,单盘)" 0 zpool create \
  -o autoexpand=off -o autoreplace=off -o autotrim=off \
  -o cachefile=$CF \
  -O canmount=off -O mountpoint=none \
  "$POOL" "$D1"
run "zfs create(noauto 模板逐字)" 0 zfs create \
  -o canmount=noauto -o mountpoint=$MP \
  -o sharenfs=off -o sharesmb=off -o devices=off \
  -o setuid=off -o acltype=posix -o xattr=sa \
  "$DS"
run "zfs mount(显式挂载)" 0 zfs mount "$DS"
mnt="$(findmnt -n -o TARGET "$MP" 2>/dev/null)"
if [ "$mnt" = "$MP" ]; then ok "findmnt 确认挂载在 $MP"; else no "findmnt 未确认: '$mnt'"; fi
has "zfs" "$(stat -f -c %T "$MP")" && ok "挂载点文件系统 = zfs($(stat -f -c %T "$MP"))" || no "挂载点非 zfs"
mkdir -p "$MP/docs"
echo "hello-v1" > "$MP/docs/a.txt"
[ "$(cat "$MP/docs/a.txt")" = "hello-v1" ] && ok "活数据 v1 落盘读回(视图创建时的世界)" || no "活数据 v1 落盘"
leg_end "LEG2_RESULT:"

# ---------------- 腿3:产品链(ZFS 引擎适配,测试二进制) ----------------
leg_begin "腿3 产品链(ZFS 引擎:视图捕获=挂载点/.zfs/snapshot/漂移免疫/destroy 释放零残留/一致性落账;回退与能力门)"
SHA_NOW="$(sha256sum "$BIN" | awk '{print $1}')"
[ "$SHA_NOW" = "$BIN_SHA" ] && ok "传输 sha256 比对一致" || no "传输 sha256 漂移($SHA_NOW != $BIN_SHA)"
TEST_OUT="$(ZFS_SNAP_VIEW_DS=$DS ZFS_SNAP_VIEW_MP=$MP "$BIN" -test.v \
  -test.run '^TestVMBackupSnapshotViewChainZFS$' -test.count=1 -test.timeout=300s 2>&1)"; RC=$?
printf '%s\n' "$TEST_OUT"
if [ "$RC" -eq 0 ] && has '^PASS$' "$TEST_OUT"; then
  ok "产品链全绿(ZFS 词形逐字:捕获源=.zfs/snapshot 路径/冻结性/写探针拒绝/原生在册/destroy 零残留/一致性落账/两回退腿)"
else
  no "产品链测试失败(rc=$RC)"
fi
leg_end "LEG3_RESULT:"
REMOTE_PAYLOAD_EOF
  fi
} > "$remote_script"

echo "-- 载荷存档: $remote_script --"
r "mkdir -p $paydir"
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$remote_script" "naslab@$ip:$paydir/remote.sh"
echo "-- run: sudo bash $paydir/remote.sh(特权腿:mkfs/mount/zpool 效应) --"
./vm exec "$node" "NASLO_NODE='$node' sudo bash $paydir/remote.sh"

echo
echo "== 宿主侧判词(按日志逐字 grep,不转述) =="
for leg in 1 2 3; do
  grep -o "LEG${leg}_RESULT: .*" "$log" | tail -1 || echo "LEG${leg}_RESULT: MISSING"
done
if grep -q "LEG1_RESULT: PASS" "$log" && grep -q "LEG2_RESULT: PASS" "$log" \
   && grep -q "LEG3_RESULT: PASS" "$log"; then
  echo "VERDICT: PASS"
else
  echo "VERDICT: FAIL"
fi
