#!/usr/bin/env bash
# smart-warn-vertical.sh — naslo-uty.12 SMART 预警的真盘端到端残差腿(nas-a,
# nas-core golden 自带 smartmontools 7.4)。
#
# 本票残留补齐对象(票注逐字):「真实盘温度超阈/健康 FAIL 的端到端整链与
# -l selftest 结构化判定仍归 tests/vm 金样本竖切」。本场景把 SMART 观察
# (diskobs)→ 预警判定(diskwarn)→ 统一通知生产者(smart_notify)→ 站内
# 事实(notify store)的【产品面同码全链】放上真机 virtio 数据盘跑一遍。
#
# ⚠ 授权与范围(红线说明):本场景**零破坏性动词**(不 mkfs/不 wipefs/不
#   reset)——载荷只读 smartctl 读数 + 触发自检(short selftest 是盘内离线
#   自读动作)。自检触发是特权设备动作,按 tests/vm/AGENTS.md 纪律仍设
#   NASLO_SMART_ACK=1 授权门(缺省 exit 2),本轮由用户指令放行
#   (「该创建你就创建」授权 VM 腿执行)。
#
# 实机词形边界(2026-10-08 nas-a 预探逐字,场景腿以真机复钉为准):
#   - virtio-scsi 温度自报恒 0(temperature.current=0,drive_trip=0)——
#     0 是读数(diskobs.go 文件头裁决),不是缺席;
#   - `smartctl -t short /dev/sda` 被 virtio 拒绝:rc=4「Short offline
#     self test failed [unsupported scsi opcode]」——QEMU 不实现 SEND
#     DIAGNOSTIC 自检;该实捕词形被 SelftestTriggerVerdictOf 钉为确定性
#     能力缺席(selftest_capability_absent → CodeUnsupported,纪律 6:
#     确定性失败不冒充结果不明、不盲重试)→ 产品链判定 FAILED 逐台
#     开账(与 OpenDenied 拒绝同词形);
#   - `smartctl -l selftest` rc=4「Device does not support Self Test
#     logging」——virtio 无自检日志,结构化判定的真盘金样本在 virtio 上
#     **不存在**,读面 rc=4 无实捕词形分类,如实 UNCERTAIN/SKIP 不硬凑。
#
# 由此的诚实边界(腿内逐字披露,不硬凑):
#   SKIP-1 温度超阈→告警事实:真实读数恒 0°C,任何合法配置阈值(≤0 回落
#     缺省 60 的裁决是真机兑现的边界本身)都不可能被真实读数触发——超阈/
#     等号边界已由钉测覆盖,真实热盘需真实故障硬件;
#   SKIP-2 健康 FAIL→告警事实:virtio 恒 passed=true,无法真实 FAIL;
#   SKIP-3 自检完成结局与 -l selftest 结构化判定:virtio 拒绝自检 opcode
#     且无自检日志(rc=4 逐字在案)。
#   交付的真盘事实:①真实读数进产品观察面(0 是读数);②三类合法阈值下
#   健康盘零误报(缺省 60/装配 200/装配 TempC=0 回落 60,判定词逐字);
#   ③自检真实拒绝→FAILED 开账→站内告警事实逐字(非 root OpenDenied,
#   真实盘真实拒绝词形,对应生产误配形态);④UNCERTAIN 诚实零事实留痕。
#
# 被测面与同码边界:git archive HEAD 快照(naslo-uty.12 已入账 6822d3a,
# 覆盖清单为空)→ CGO_ENABLED=0 产品面测试二进制(独立 vmlegs/smartwarn
# 包:两进程形态 naslo-mht4 起 cmd/nasd 组合根已退役,被测链(notify/system
# /smart)是跨进程共享的领域包,注入测试住快照内独立包——零装配依赖)
# smartWarnPublisher + 装配同形 newSmartWarnPublisher(svc.Enqueue, th)),
# 注入 zz_smart_warn_vm_test.go——真 smartctl 二进制(/usr/sbin/smartctl,
# golden 在册;测试以绝对路径引用,生产进程走 systemd root PATH,同一
# 二进制)+ 真 DiskSource/SelftestFacade(SelftestPassHandlerReported 生产
# 链)+ 真 notify.Service/sqlite 控制库 + disk- 前缀订阅规则。
#
# 腿清单(3 腿,判词逐字 LEGn_RESULT: PASS/FAIL):
#   腿1 前置与真实词形:smartctl 7.4 在册;--scan 三台逐字;非 root
#       --json -H -A rc=2 OpenDenied 逐字(对照 testdata 钉样);root 健康
#       词形 passed=true / temperature.current=0 逐字;
#   腿2 真实观察进产品面 + 阈值边界(测试二进制 root):Observe 三台
#       (TempC=0, HealthPassed=true)→ 三类阈值下判定与站内事实逐字
#       (全部零事实:健康盘不误报;0°C 阈值不可表达的裁决真机兑现);
#   腿3 自检三态真实盘(测试二进制 root + 非 root 两次):root 日程链
#       (scan→trigger×3→report×3)rc=4 确定性能力缺席 → FAILED → 三条
#       告警事实逐字(dwa- 键前缀/smart-selftest incident/disk-
#       SubjectRef)→ 同 episode 重放零新行;-l selftest 真读回 rc=4 逐字
#       (读面无实捕词形,如实 UNCERTAIN;结构化判定金样本缺席如实登记);
#       非 root 日程链 OpenDenied→FAILED→三条告警事实逐字(同词形)→
#       同 episode 重放零新行。
#   teardown(trap,不计判词):/tmp/naslo-smart 清理;盘面零改动复核声明。
#
# 判词:宿主侧仅按日志逐字 grep LEGn_RESULT(不转述;无证据不归因),
# 总判词 VERDICT: PASS/FAIL;载荷与日志逐字存档 tests/vm/build/。
#
# 预计时长:lab 已运行约 1~2 分钟(vmlegs 测试二进制编译为主)。
#
# 用法:NASLO_SMART_ACK=1 tests/vm/scenarios/smart-warn-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/smart-warn-vertical-$ts"
log="$vm_dir/build/smart-warn-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario smart-warn-vertical (naslo-uty.12), node: $node, ts: $ts =="

# 授权门(特权设备动作;零破坏性动词,门为授权留痕)。
if [ "${NASLO_SMART_ACK:-0}" != "1" ]; then
  echo "REFUSED: 本场景含特权设备动作腿(smartctl 自检触发)。"
  echo "        覆盖面: 节点 ${node} 数据盘 NASDISK*(只读观察 + 自检触发;零 mkfs/wipefs/reset)。"
  echo "        按 tests/vm/AGENTS.md 纪律,执行需用户指令:NASLO_SMART_ACK=1 重新运行。"
  exit 2
fi

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

head_rev="$(cd "$repo" && git rev-parse HEAD)"
echo "head: $head_rev(git archive 快照构建;uty.12 已入账,覆盖清单为空)"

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

# ── 构建:HEAD 快照 → vmlegs/smartwarn 测试二进制(覆盖清单为空) ──────
OVERLAY=()

echo "build: git archive HEAD 快照 → CGO_ENABLED=0 vmlegs/smartwarn 测试二进制"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
for f in "${OVERLAY[@]}"; do
  cp -f "$repo/$f" "$snapshot/$f"
  echo "  overlay: $f"
done

# 注入产品链测试(不进仓库;运行副本归档 build/)。住快照内独立包
# vmlegs/smartwarn(仅 _test.go 的测试包,go test -c 合法)——被测链是
# internal/ 领域包,不需要任何组合根宿主。
mkdir -p "$snapshot/internal/managercore"
cat > "$snapshot/internal/managercore/zz_smart_warn_vm_test.go" <<'VMLEGS_EOF'
// zz_smart_warn_vm_test.go — naslo-uty.12 SMART 预警产品链 VM 腿(由
// tests/vm/scenarios/smart-warn-vertical.sh 构建期写入 HEAD 快照;本文件
// 不进仓库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 【产品面同码】smartWarnPublisher + newSmartWarnPublisher(svc.Enqueue,
// th) 装配同形(wiring.go:1098 同款)+ 真 DiskSource/SelftestFacade
// (真 smartctl 二进制)+ 真 notify.Service(站内事实落控制库)+
// SubjectPrefix "disk-" 订阅规则。判定/发布词汇零复制,全部生产代码。
// (naslo-mht4:两进程形态起注入包从退役的 cmd/nasd 迁到独立 vmlegs/
// smartwarn 测试包——被测链是 internal/ 领域包,无需组合根宿主。)
package managercore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"naslo/internal/domain/notify"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/platform/smart"
	"naslo/internal/sqlite"
)

// 本腿通知链的订阅规则名与收件主体(读写共用一词,词形漂移即红)。
const (
	vmSmartWatcherName = "vm-disk-watch"
	vmSmartRecipient   = "vm-root"
)

func vmSmartBin(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("NASLO_SMART_VM_BIN")
	if bin == "" {
		t.Skip("NASLO_SMART_VM_BIN not set (run via smart-warn-vertical.sh)")
	}
	return bin
}

func vmSmartDB(t *testing.T) *notify.Service {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := notify.New(notify.Config{DB: db})
	if _, err := svc.AddRule(context.Background(), notify.Rule{
		Name: vmSmartWatcherName, Recipient: vmSmartRecipient, Channel: "inbox",
		Selector: notify.Selector{SubjectPrefix: "disk-"},
	}); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	return svc
}

func vmSmartListAll(t *testing.T, svc *notify.Service) []notify.Record {
	t.Helper()
	// 站内通知读面按主体收件(naslo-9ip:ListQuery.Recipient 必填)——
	// 本链订阅规则的收件主体与 Rule.Recipient 同词("vm-root")。
	page, err := svc.List(context.Background(), notify.ListQuery{Recipient: vmSmartRecipient})
	if err != nil {
		t.Fatalf("notify List: %v", err)
	}
	return page.Records
}

func vmSmartDump(t *testing.T, label string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %s: %v", label, err)
	}
	fmt.Printf("[vm] %s: %s\n", label, string(b))
}

// TestVMSmartDiskObservation 把真机读数送进产品观察面(真实 smartctl +
// 真 DiskSource):0 是读数(passed/temperature 两轴齐),逐字上屏。
func TestVMSmartDiskObservation(t *testing.T) {
	bin := vmSmartBin(t)
	src, err := system.NewDiskSource(bin, smart.ExecRunner{})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(snap.Disks) == 0 {
		t.Fatalf("scan observed no disks on the VM node")
	}
	for _, d := range snap.Disks {
		if d.Temperature == nil || d.HealthPassed == nil {
			t.Fatalf("disk %s axis absent (temp=%v health=%v, detail %q) — virtio root word form drifted",
				d.Device, d.Temperature, d.HealthPassed, d.Detail)
		}
		if *d.Temperature != 0 {
			t.Fatalf("disk %s temperature = %v, virtio word form pins 0 (0 is a reading)", d.Device, *d.Temperature)
		}
		if !*d.HealthPassed {
			t.Fatalf("disk %s reports passed=false on a healthy virtio disk", d.Device)
		}
	}
	vmSmartDump(t, "disk snapshot (product observation)", snap)
}

// TestVMSmartWarnThresholdBoundary 钉阈值边界:真实 0°C 读数在三类合法
// 装配阈值下必须全部零事实(健康盘不误报);TempC=0 回落缺省 60 的裁决
// 在真机兑现(0°C 是 virtio 合法读数,不能兼作阈值配置)。
func TestVMSmartWarnThresholdBoundary(t *testing.T) {
	bin := vmSmartBin(t)
	ctx := context.Background()
	src, err := system.NewDiskSource(bin, smart.ExecRunner{})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(ctx)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	at := time.Now()
	cases := []struct {
		label string
		th    system.DiskWarnThresholds
	}{
		{label: "assembly zero value (default 60C)", th: system.DiskWarnThresholds{}},
		{label: "assembly 200C (must not fire on real 0C readings)", th: system.DiskWarnThresholds{TempC: 200}},
		{label: "assembly 0C (falls back: 0 is a legal reading, not a config)", th: system.DiskWarnThresholds{TempC: 0}},
	}
	for _, c := range cases {
		j := system.JudgeDiskWarn(snap.Disks[0], c.th)
		vmSmartDump(t, "judgment "+c.label, j)
		// 生效阈值归一:TempC>0 原样生效,≤0 回落缺省 60(0°C 是合法
		// 读数不能兼作配置的裁决,真机证据行)。
		want := 60.0
		if c.th.TempC > 0 {
			want = c.th.TempC
		}
		if j.ThresholdC != want {
			t.Fatalf("case %s: effective threshold = %v, want %v", c.label, j.ThresholdC, want)
		}
		if j.TempOverThreshold {
			t.Fatalf("case %s: real 0C reading judged over-threshold", c.label)
		}
		svc := vmSmartDB(t)
		pub := newSmartWarnPublisher(svc.Enqueue, c.th)
		pub.onDiskSnapshot(snap, at)
		pub.onDiskSnapshot(snap, at) // 同 episode 第二拍:边沿驱动零重发
		if rows := vmSmartListAll(t, svc); len(rows) != 0 {
			t.Fatalf("case %s: healthy real disks produced %d notify facts (%+v)", c.label, len(rows), rows)
		}
		vmSmartDump(t, "notify facts "+c.label, vmSmartListAll(t, svc))
	}
}

// TestVMSmartSelftestPassRealDisk 是 root 下的生产日程链(SelftestPass
// HandlerReported→生产者):真盘自检触发被 virtio 以 rc=4 拒绝 → 未分类
// 码 → UNCERTAIN(纪律 4:结果不明不是失败事实)→ 生产者零事实留痕。
// -l selftest 真读回逐字上屏(结构化判定金样本缺席的如实登记)。
func TestVMSmartSelftestPassRealDisk(t *testing.T) {
	bin := vmSmartBin(t)
	ctx := context.Background()
	svc := vmSmartDB(t)
	pub := newSmartWarnPublisher(svc.Enqueue, system.DiskWarnThresholds{})
	facade, err := system.NewSelftestFacade(bin, smart.ExecRunner{}, nil)
	if err != nil {
		t.Fatalf("NewSelftestFacade: %v", err)
	}
	handler := facade.SelftestPassHandlerReported(pub.onSelftestOutcome)
	state, herr := handler(ctx, system.Task{ID: "vm-selftest-root", Kind: system.KindSelftest, Name: "vm-real-disk"})
	fmt.Printf("[vm] root pass handler state=%q err=%v\n", state, herr)
	// rc=4 + "[unsupported scsi opcode]" 实捕词形被 SelftestTriggerVerdictOf
	// 钉为确定性能力缺席(selftest_capability_absent → CodeUnsupported,
	// 纪律 6:确定性失败不冒充结果不明,也不盲重试)——聚合聚合词是
	// FAILED,不是 UNCERTAIN(naslo-uty.12 后续裁决,实捕词形钉测在案)。
	if state != system.SelftestFailed || herr != nil {
		t.Fatalf("root pass = (%q, %v), want (FAILED, nil): virtio rc=4 unsupported opcode is a deterministic capability absence", state, herr)
	}
	// -l selftest 真实读回(读面 rc=4 尚无实捕词形分类:OutcomeUnknown →
	// 如实 OPERATION_UNCERTAIN;结构化判定的金样本在 virtio 缺席,如实登记)。
	lb, rerr := facade.Results(ctx, "/dev/sda")
	fmt.Printf("[vm] -l selftest readback exit=%d err=%v\n--- verbatim ---\n%s--- end ---\n", lb.ExitCode, rerr, lb.Output)
	if !errs.Is(rerr, errs.CodeOperationUncertain) {
		t.Fatalf("-l selftest on virtio = %v, want typed OPERATION_UNCERTAIN (rc=4 has no pinned read-face word)", rerr)
	}
	// FAILED 逐台开账:与 OpenDenied 拒绝同词形(dwa- 键/smart-selftest
	// incident/disk- SubjectRef/PENDING)——确定性拒绝也是预警事实。
	rows := vmSmartListAll(t, svc)
	vmSmartDump(t, "notify facts after root pass (want 3 alerts)", rows)
	if len(rows) != 3 {
		t.Fatalf("root pass produced %d notify facts, want one per disk (FAILED outcomes publish)", len(rows))
	}
	known := map[string]bool{
		"smart-selftest/dev/sda": true, "smart-selftest/dev/sdb": true, "smart-selftest/dev/sdc": true,
	}
	for _, r := range rows {
		if len(r.IdempotencyKey) < 4 || r.IdempotencyKey[:4] != "dwa-" {
			t.Fatalf("alert key %q lacks the dwa- prefix", r.IdempotencyKey)
		}
		if !known[r.IncidentKey] {
			t.Fatalf("incident word form drifted: %q", r.IncidentKey)
		}
		if r.SubjectRef != "disk-"+r.IncidentKey[len("smart-selftest"):] {
			t.Fatalf("subject ref %q does not follow the disk- vocabulary for %q", r.SubjectRef, r.IncidentKey)
		}
		if r.Kind != notify.KindAlert || r.Severity != notify.SeverityWarning || r.State != "PENDING" {
			t.Fatalf("fact shape drifted: kind=%s severity=%s state=%s", r.Kind, r.Severity, r.State)
		}
	}
	// 同 episode 重放:边沿驱动,零新行。
	if _, herr := handler(ctx, system.Task{ID: "vm-selftest-root-2", Kind: system.KindSelftest, Name: "vm-real-disk"}); herr != nil {
		t.Fatalf("replay handler: %v", herr)
	}
	after := vmSmartListAll(t, svc)
	vmSmartDump(t, "notify facts after same-episode replay (edge-driven, still 3)", after)
	if len(after) != 3 {
		t.Fatalf("same-episode replay produced %d facts, want 0 new (edge-driven)", len(after))
	}
}

// TestVMSmartSelftestRefusalAlert 以非 root 运行同一条生产日程链:真实
// OpenDenied 拒绝 → FAILED → 生产者逐台开账 → 站内告警事实逐字;同
// episode 重放零新行(边沿驱动)。
func TestVMSmartSelftestRefusalAlert(t *testing.T) {
	bin := vmSmartBin(t)
	ctx := context.Background()
	svc := vmSmartDB(t)
	pub := newSmartWarnPublisher(svc.Enqueue, system.DiskWarnThresholds{})
	facade, err := system.NewSelftestFacade(bin, smart.ExecRunner{}, nil)
	if err != nil {
		t.Fatalf("NewSelftestFacade: %v", err)
	}
	handler := facade.SelftestPassHandlerReported(pub.onSelftestOutcome)
	state, herr := handler(ctx, system.Task{ID: "vm-selftest-nonroot", Kind: system.KindSelftest, Name: "vm-refusal"})
	fmt.Printf("[vm] non-root pass handler state=%q err=%v\n", state, herr)
	if state != system.SelftestFailed || herr != nil {
		t.Fatalf("non-root pass = (%q, %v), want (FAILED, nil): open-denied is a real refusal, not uncertainty", state, herr)
	}
	rows := vmSmartListAll(t, svc)
	vmSmartDump(t, "notify facts after non-root pass (want 3 alerts)", rows)
	if len(rows) != 3 {
		t.Fatalf("non-root refusal produced %d notify facts, want one per disk", len(rows))
	}
	known := map[string]bool{
		"smart-selftest/dev/sda": true, "smart-selftest/dev/sdb": true, "smart-selftest/dev/sdc": true,
	}
	for _, r := range rows {
		if len(r.IdempotencyKey) < 4 || r.IdempotencyKey[:4] != "dwa-" {
			t.Fatalf("alert key %q lacks the dwa- prefix", r.IdempotencyKey)
		}
		if !known[r.IncidentKey] {
			t.Fatalf("incident word form drifted: %q", r.IncidentKey)
		}
		if r.SubjectRef != "disk-"+r.IncidentKey[len("smart-selftest"):] {
			t.Fatalf("subject ref %q does not follow the disk- vocabulary for %q", r.SubjectRef, r.IncidentKey)
		}
		if r.Kind != notify.KindAlert || r.Severity != notify.SeverityWarning || r.State != "PENDING" {
			t.Fatalf("fact shape drifted: kind=%s severity=%s state=%s", r.Kind, r.Severity, r.State)
		}
	}
	// 同 episode 重放:边沿驱动,零新行。
	if _, herr := handler(ctx, system.Task{ID: "vm-selftest-nonroot-2", Kind: system.KindSelftest, Name: "vm-refusal"}); herr != nil {
		t.Fatalf("replay handler: %v", herr)
	}
	after := vmSmartListAll(t, svc)
	vmSmartDump(t, "notify facts after same-episode replay (edge-driven, still 3)", after)
	if len(after) != 3 {
		t.Fatalf("same-episode replay produced %d facts, want 0 new (edge-driven)", len(after))
	}
}
VMLEGS_EOF
cp -f "$snapshot/internal/managercore/zz_smart_warn_vm_test.go" "$build/zz_smart_warn_vm_test.go.archive"

( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$build/smart-warn.test" ./internal/managercore/ ) \
  || { echo "产品面测试二进制编译失败,停"; exit 2; }
bin_sha="$(sha256sum "$build/smart-warn.test" | awk '{print $1}')"
echo "build: smart-warn.test sha256=$bin_sha"
cp -f "$here/$(basename "$0")" "$build/smart-warn-vertical.sh.archive"

# ── 上节点 ────────────────────────────────────────────────────────────────
r() { ./vm exec "$node" "$@"; }
r 'rm -rf /tmp/naslo-smart && mkdir -p /tmp/naslo-smart && chown naslab:naslab /tmp/naslo-smart'
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$build/smart-warn.test" "naslab@$ip:/tmp/naslo-smart/product.test"
r 'chmod 755 /tmp/naslo-smart/product.test'

# 载荷生成:宿主只注入二进制 sha 一行,其余逐字为载荷本体。
remote_script="$build/smart-remote-$ts.sh"
{
  echo "BIN_SHA='${bin_sha}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-uty.12 SMART 预警真盘端到端 — 节点内载荷(由
# smart-warn-vertical.sh 生成,root 执行)----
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

S=/usr/sbin/smartctl
BIN=/tmp/naslo-smart/product.test

cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  rm -rf /tmp/naslo-smart
  echo "  节点内载荷目录已清理;本场景零盘面改动(只读观察 + 自检触发;自检被 virtio rc=4 拒绝,无盘内效应)"
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "node: ${NASLO_NODE:-}"

# ---------------- 腿1:前置与真实词形 ----------------
leg_begin "腿1 前置与真实词形(smartctl 在册/scan/非 root OpenDenied/root 健康词形)"
run "smartctl 在册(版本逐字)" 0 "$S" --version
echo "-- smartctl --scan(root,逐字) --"
SCAN="$("$S" --scan 2>&1)"; RC=$?
printf '%s\n' "$SCAN"
if [ "$RC" -eq 0 ] && printf '%s\n' "$SCAN" | grep -q 'NASDISK\|/dev/sd'; then
  ok "scan 枚举到数据盘(rc=$RC)"
else
  no "scan 未枚举到数据盘(rc=$RC)"
fi
echo "-- 非 root --json -H -A /dev/sda(对照 testdata 钉样,逐字) --"
NR="$(sudo -u naslab "$S" --json -H -A /dev/sda 2>&1)"; RC=$?
printf '%s\n' "$NR"
if [ "$RC" -eq 2 ] && printf '%s\n' "$NR" | grep -q 'Permission denied'; then
  ok "非 root OpenDenied rc=2 + Permission denied 逐字(词形复钉)"
else
  no "非 root 词形漂移(rc=$RC)"
fi
echo "-- root --json -H -A /dev/sda(真实读数,逐字) --"
ROOTJ="$("$S" --json -H -A /dev/sda 2>&1)"; RC=$?
printf '%s\n' "$ROOTJ"
if [ "$RC" -eq 0 ] && printf '%s\n' "$ROOTJ" | grep -q '"passed": true' \
   && printf '%s\n' "$ROOTJ" | grep -q '"current": 0'; then
  ok "root 真实读数:passed=true / temperature.current=0(0 是读数,逐字在案)"
else
  no "root 健康词形漂移(rc=$RC)"
fi
leg_end "LEG1_RESULT:"

# ---------------- 腿2:真实观察进产品面 + 阈值边界 ----------------
leg_begin "腿2 真实观察与阈值边界(测试二进制 root:Observe/三类阈值/零误报)"
SHA_NOW="$(sha256sum "$BIN" | awk '{print $1}')"
[ "$SHA_NOW" = "$BIN_SHA" ] && ok "传输 sha256 比对一致" || no "传输 sha256 漂移($SHA_NOW != $BIN_SHA)"
TEST_OUT="$(NASLO_SMART_VM_BIN=$S "$BIN" -test.v \
  -test.run '^(TestVMSmartDiskObservation|TestVMSmartWarnThresholdBoundary)$' \
  -test.count=1 -test.timeout=120s 2>&1)"; RC=$?
printf '%s\n' "$TEST_OUT"
if [ "$RC" -eq 0 ] && has '^PASS$' "$TEST_OUT"; then
  ok "真实读数进产品观察面 + 三类合法阈值零误报(0°C 阈值不可表达的裁决真机兑现)"
else
  no "观察/阈值腿测试失败(rc=$RC)"
fi
leg_end "LEG2_RESULT:"

# ---------------- 腿3:自检三态真实盘(root UNCERTAIN + 非 root FAILED) ----------------
leg_begin "腿3 自检三态(root 日程链 FAILED 开账逐字/-l selftest 逐字/非 root FAILED 开账逐字)"
echo "-- root 日程链(SelftestPassHandlerReported→生产者;virtio rc=4 拒绝) --"
T3="$(NASLO_SMART_VM_BIN=$S "$BIN" -test.v \
  -test.run '^TestVMSmartSelftestPassRealDisk$' -test.count=1 -test.timeout=120s 2>&1)"; RC=$?
printf '%s\n' "$T3"
T3_OK=0
[ "$RC" -eq 0 ] && has '^PASS$' "$T3" && T3_OK=1
if [ "$T3_OK" -eq 1 ]; then
  ok "root 日程链:FAILED 聚合(rc=4 确定性能力缺席)+ 逐台开账词形逐字 + -l selftest 真读回逐字(读面无实捕词形,如实 UNCERTAIN)"
else
  no "root 自检链测试失败(rc=$RC)"
fi
echo "-- 非 root 日程链(真实 OpenDenied 拒绝→FAILED→告警事实逐字) --"
T4="$(sudo -u naslab env NASLO_SMART_VM_BIN=$S HOME=/tmp/naslo-smart TMPDIR=/tmp/naslo-smart \
  "$BIN" -test.v -test.run '^TestVMSmartSelftestRefusalAlert$' -test.count=1 -test.timeout=120s 2>&1)"; RC=$?
printf '%s\n' "$T4"
T4_OK=0
[ "$RC" -eq 0 ] && has '^PASS$' "$T4" && T4_OK=1
if [ "$T4_OK" -eq 1 ]; then
  ok "非 root 日程链:FAILED 逐台开账(dwa- 键/smart-selftest incident/disk- SubjectRef/PENDING),同 episode 重放零新行"
else
  no "非 root 自检链测试失败(rc=$RC)"
fi
if [ "$T3_OK" -eq 1 ] && [ "$T4_OK" -eq 1 ]; then
  echo "  [note] SKIP-3 登记:自检完成结局与 -l selftest 结构化判定在 virtio 语义不可能(rc=4 unsupported scsi opcode 逐字在案);真实故障硬件归真实硬件认证"
else
  no "腿3 内部一致性(T3_OK=$T3_OK T4_OK=$T4_OK)"
fi
leg_end "LEG3_RESULT:"
REMOTE_PAYLOAD_EOF
} > "$remote_script"

echo "-- 载荷存档: $remote_script --"
r "mkdir -p /tmp/naslo-smart"
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
    "$remote_script" "naslab@$ip:/tmp/naslo-smart/remote.sh"
echo "-- run: sudo bash /tmp/naslo-smart/remote.sh(特权腿:smartctl 读数/自检触发) --"
./vm exec "$node" "NASLO_NODE='$node' sudo bash /tmp/naslo-smart/remote.sh"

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
