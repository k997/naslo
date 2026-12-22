#!/usr/bin/env bash
# nfsv4-vertical.sh — naslo-d3z.4 NFSv4 全链 VM 场景(已实现;编写轮不执行)。
#
# ⚠ 执行需用户指令:本场景操作真实 KVM 节点(启停 systemd 服务、内核 nfsd
#   线程归零/重启、写 /etc/exports.d、真实挂载)。按 tests/vm/AGENTS.md,
#   ./vm up 与一切节点内特权动作仅在本轮任务确有需要、且用户明确指示时执行。
#
# 覆盖(naslo-d3z.4 票评论的 VM 腿清单;容器腿做不了的 v4 部分归此——
# 裁决出处 internal/providers/remotemount/doc.go 末段「v4 成功形态、nfs4
# fstype token、以及 v4 侧全链 → tests/vm 腿」):
#   腿1 NFSv4(4.1/4.2)成功链:nfs4 fstype token 观察 + pseudofs 导出树穿越
#       (nfs4 token 的期望形态 = observe_test.go goldenNFS4Style;
#        mountport 对照面 = testdata/mountinfo-nfs3.golden 的 mountport=20048)
#   腿2 v4 侧 导入→读写→断连→重连 全链(soft EIO 族 / hard 探针 exit 124 /
#       同一条目上恢复——「服务死而条目仍在,已挂载≠可达」)
#   腿3 真机 systemd 侧 rpcbind/statd 生命周期(对照容器内 rpcbind 重启丢
#       注册、statd 缺席 exit 32 的实机形态;出处同票评论;含 v3 真宿主
#       挂载对照——NFSv3 的真机腿随本腿完成)
#   腿4 (可选)硬挂载探针超时预算标定:timeout N ≈ N 秒 exit 124,
#       NASLO_NFSV4_SKIP_LEG4=1 可跳过(不计入总判词)
#   腿5 产品面(naslo-d3z.4 执行验收;ftpsftp-vertical 注入测试同形):
#       remotemount 的 Mount/Observe/Unmount 产品动词与 executil 命令类
#       (nfs.mount.add/nfs.mount.remove/remotemount.probe)在真实宿主内核
#       NFSv4 上的行为——产品自身 mountinfo 解析钉 nfs4 token、导入写读、
#       断连观察(条目仍在 = 已挂载≠可达;有界探针 typed 超时收场)、
#       重连恢复(同一条目)、产品面卸载结算。HEAD 快照注入测试构建
#       (zz_nfsv4_vm_legs_test.go,源随场景归档 build/,不进仓库)。
#   腿6 坏条目部分应用(naslo-onth 实机钉死;internal/providers/nfs/
#       control.go 恢复臂的单元钉测形状来源):真实 exportfs -ra 逐条应用、
#       坏条目报错继续、最终非零退出——非零 exit 不是零效果的证据。钉死:
#       混装片段(好新条目在坏条目之前)装载 → rc!=0 且 stderr 指名坏
#       路径,而好新条目已在内核导出表(部分应用是常态);按恢复裁决把
#       片段恢复为旧代际字节后补偿性 exportfs -ra → rc=0 且内核表不再携
#       带新代际条目(补偿装载把内核和解回文件代际——文件=旧、内核=部分
#       新 的分叉被收口)。
#
# 单节点形态:nas-a(nas-core)既做 NFS 服务端又做客户端——loopback 真挂载
# 走节点自身 lab IP(与 golden 注入的源字段书写形态一致);断连注入 =
# rpc.nfsd 0 / 恢复注入 = rpc.nfsd 3(票评论实测过的机制)。
#
# 前置:
#   - golden nas-core 已构建:nfs-kernel-server/nfs-common 已装、初始
#     stopped+disabled,/etc/exports 为空(README「初始状态」表)。缺则先按
#     tests/vm/README 构建(10~25 分钟,不在本脚本预算内)。
#   - 节点内有 systemd(Debian 13):rpcbind.service / rpcbind.socket /
#     rpc-statd.service 由 golden 自带(腿3 的被观察对象)。
#   - exports 由本场景自备:写 /etc/exports.d/nfsv4-vertical.exports
#     (fsid=0 伪根 + 子导出 + v3 对照导出),teardown 移除复原。
#
# 预计时长:lab 已运行约 3~8 分钟——nfsd 宽限期参数(/sys/module/nfsd/
# parameters/nfsd4_grace)不可写时,断连重连腿靠各处 timeout(≤180s)兜底,
# 取上限;lab 关机态另加 ./vm up(已建 golden 约 1 分钟)。
#
# 判词:逐腿 LEGn_RESULT: PASS/FAIL 逐字 tee 到 tests/vm/build/(取证纪律:
# 无证据不归因),总判词 VERDICT: PASS/FAIL;宿主侧仅按日志逐字 grep,
# 不转述。节点内载荷本体同时存档于 build/ 供回查。
#
# 用法:tests/vm/scenarios/nfsv4-vertical.sh [nas-b]
#       NASLO_NFSV4_SKIP_LEG4=1 tests/vm/scenarios/nfsv4-vertical.sh [nas-b]
# (默认节点自 2026-10-07 起为 nas-b:nas-a 归 dz8.1 netns 独占,单 lab
#  礼让纪律;本场景只动 NFS 服务栈与挂载面,不碰任何数据盘。)
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
skip4="${NASLO_NFSV4_SKIP_LEG4:-0}"
log="$vm_dir/build/nfsv4-vertical-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

cd "$vm_dir"

echo "== scenario nfsv4-vertical (naslo-d3z.4), node: $node =="
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up
else
  # 单 lab 纪律:lab 已在运行就不再 ./vm up(同 smb-vertical.sh)。
  echo "lab already running: skipping ./vm up"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

# ── 产品面测试二进制(腿5):HEAD 快照 + 注入测试 → 静态 go test 二进制 ──
echo "build: git archive HEAD 快照 → CGO_ENABLED=0 remotemount 产品面测试(注入腿5 测试,源归档)"
build_dir="$vm_dir/build/nfsv4-vertical-$(date +%Y%m%d-%H%M%S)"
snapshot="$build_dir/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/providers/remotemount/zz_nfsv4_vm_legs_test.go" <<'VMLEGS_EOF'
package remotemount

// zz_nfsv4_vm_legs_test.go — naslo-d3z.4 产品面 VM 腿(由
// tests/vm/scenarios/nfsv4-vertical.sh 构建期写入 HEAD 快照;本文件不进
// 仓库,运行副本与逐字日志归档 tests/vm/build/)。
//
// 分工:场景 bash 腿钉宿主内核 NFSv4 的世界语义(nfs4 token 形态/
// mountinfo 拼写/断连重连/systemd 生命周期);本测试钉【产品面同码】——
// remotemount 的 Mount/Observe/Unmount 产品动词与 executil 命令类
// (nfs.mount.add/nfs.mount.remove/remotemount.probe)在真实宿主内核
// NFSv4 上的行为(容器化 NFSv4 未达成,doc.go 裁决归 tests/vm 腿):
//
//	p-a 产品面导入:Intent(vers=4.2)→ Mount(恰好一次效果 + 写后必
//	    观察结算);收据 Observation 的 FSType 必须是 nfs4 token(产品
//	    自身 mountinfo 解析的真机钉死)、Source/Options 与意图逐字同形。
//	p-b 导入写读:空间语义经产品挂载的写后读回(逐字)。
//	p-c 断连观察:rpc.nfsd 0 后条目仍在(「已挂载」≠「可达」,产品观察
//	    面的语义);有界可达性探针(ClassReachProbe,5s 预算)typed
//	    CodeTimeout 收场——observe.go 进程级探针存在理由的实机复钉。
//	p-d 重连恢复:rpc.nfsd 3 后同一条目读恢复(有界等待,含 v4 宽限);
//	    Unmount 产品动词结算(条目消失),再观察 Mounted=false。
//
// 拒绝腿的逐字输出不折叠成布尔(存证纪律)。

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

func TestNFS4ProductPlaneVM(t *testing.T) {
	server := os.Getenv("NASLO_NFSV4_SERVER")
	if server == "" {
		t.Skip("NASLO_NFSV4_SERVER not set; the product-plane leg needs the scenario's NFS server")
	}
	if testing.Short() {
		t.Skip("real kernel mounts; skipped in -short")
	}
	const mp = "/mnt/nfsv4prod"
	if err := os.MkdirAll(mp, 0o755); err != nil {
		t.Fatalf("mount point provisioning (explicit product action): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()

	obs, err := NewObserver(storage.DeviceMountTargetReader{})
	if err != nil {
		t.Fatalf("NewObserver: %v", err)
	}
	mnt, err := NewMounter(obs)
	if err != nil {
		t.Fatalf("NewMounter: %v", err)
	}
	intent := Intent{
		Protocol:   ProtocolNFS,
		Server:     server,
		Export:     "/export",
		MountPoint: mp,
		Options:    []string{"vers=4.2"},
	}

	// p-a 产品面导入(恰好一次效果 + 写后必观察结算)。
	rcpt, err := mnt.Mount(ctx, intent, nil)
	if err != nil {
		t.Fatalf("product Mount over real kernel NFSv4: %v", err)
	}
	if rcpt.Observation.FSType != FSTypeNFS4 {
		t.Fatalf("receipt fstype token = %q, want %q (真机 nfs4 token 的产品解析钉死)",
			rcpt.Observation.FSType, FSTypeNFS4)
	}
	if rcpt.Observation.Source != intent.Source() {
		t.Fatalf("receipt source = %q, want %q (源字段保留书写形态)", rcpt.Observation.Source, intent.Source())
	}
	if !strings.Contains(rcpt.Observation.Options, "vers=4.2") {
		t.Fatalf("receipt options = %q, want vers=4.2 verbatim", rcpt.Observation.Options)
	}
	t.Logf("p-a receipt: fstype=%s source=%s options=%s",
		rcpt.Observation.FSType, rcpt.Observation.Source, rcpt.Observation.Options)

	// p-b 导入写读(空间语义经产品挂载)。
	const token = "naslo-nfsv4-product-evidence"
	if err := os.WriteFile(mp+"/product.txt", []byte(token+"\n"), 0o644); err != nil {
		t.Fatalf("write through the product-mounted space: %v", err)
	}
	got, err := os.ReadFile(mp + "/product.txt")
	if err != nil || strings.TrimRight(string(got), "\n") != token {
		t.Fatalf("read-back = %q err=%v, want %q", got, err, token)
	}

	// p-c 断连观察:服务死而条目仍在;有界探针 typed 收场。
	if out, err := exec.Command("rpc.nfsd", "0").CombinedOutput(); err != nil {
		t.Fatalf("disconnect injection (rpc.nfsd 0): %v: %s", err, out)
	}
	entry, err := obs.Observe(ctx, mp)
	if err != nil {
		t.Fatalf("observe during outage: %v", err)
	}
	if !entry.Mounted || entry.FSType != FSTypeNFS4 {
		t.Fatalf("during outage the mountinfo entry must remain (已挂载≠可达): %+v err=%v", entry, err)
	}
	t.Logf("p-c during outage the entry remains: fstype=%s source=%s(条目仍在,可达性另证)", entry.FSType, entry.Source)
	if _, err := executil.Run(ctx, ClassReachProbe, []string{"-f", mp}, nil); !errs.Is(err, executil.CodeTimeout) {
		t.Fatalf("bounded reach probe during outage = %v, want typed %s (5s 预算的进程级收场)", err, executil.CodeTimeout)
	}
	t.Log("p-c bounded probe during outage: typed CodeTimeout (5s budget) — observe.go 的进程级探针理由实机复钉")

	// p-d 重连恢复(同一条目;有界等待含 v4 宽限)+ 产品面卸载结算。
	if out, err := exec.Command("rpc.nfsd", "3").CombinedOutput(); err != nil {
		t.Fatalf("reconnect injection (rpc.nfsd 3): %v: %s", err, out)
	}
	deadline := time.Now().Add(180 * time.Second)
	for {
		got, err := os.ReadFile(mp + "/product.txt")
		if err == nil && strings.TrimRight(string(got), "\n") == token {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("reconnect recovery: read did not recover within 180s (last err=%v got=%q)", err, got)
		}
		time.Sleep(2 * time.Second)
	}
	t.Log("p-d reconnect recovery: same entry serves reads again (逐字一致)")
	if err := mnt.Unmount(ctx, mp); err != nil {
		t.Fatalf("product Unmount: %v", err)
	}
	after, err := obs.Observe(ctx, mp)
	if err != nil {
		t.Fatalf("observe after unmount: %v", err)
	}
	if after.Mounted {
		t.Fatalf("post-unmount observation = %+v, want Mounted=false (卸载结算)", after)
	}
	t.Log("p-d product unmount settled: the entry is gone")
}
VMLEGS_EOF
cp -f "$snapshot/internal/providers/remotemount/zz_nfsv4_vm_legs_test.go" "$build_dir/zz_nfsv4_vm_legs_test.go.archive"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$build_dir/remotemount-product.test" ./internal/providers/remotemount/ ) \
  || { echo "产品面测试二进制编译失败,停"; exit 2; }
prod_sha="$(sha256sum "$build_dir/remotemount-product.test" | awk '{print $1}')"
echo "build: remotemount-product.test sha256=$prod_sha"

# 生成节点内执行载荷(root 执行;宿主只注入 SRV_IP 一行,其余逐字为载荷本体,
# 原样存档于 build/ —— 节点内到底跑了什么,证据可回查)。
remote_script="$vm_dir/build/nfsv4-remote-$(date +%Y%m%d-%H%M%S).sh"
{
  echo "SRV_IP='${ip}'"
  cat <<'REMOTE_PAYLOAD_EOF'
# ---- naslo-d3z.4 NFSv4 全链 — 节点内载荷(由 nfsv4-vertical.sh 生成,root 执行)----
# 判词逐字:LEGn_RESULT: PASS/FAIL;每条断言 [ok]/[FAIL] + 逐字证据。
set -u

PASS=0; FAIL=0; LEG_BASE=0; P_EL=0
ok(){ PASS=$((PASS+1)); printf '  [ok] %s\n' "$*"; }
no(){ FAIL=$((FAIL+1)); printf '  [FAIL] %s\n' "$*"; }
note(){ printf '  [note] %s\n' "$*"; }

# run <desc> <want_rc> <cmd…>:执行并逐字存档输出,rc 与期望一致才算过。
run(){ local d="$1" w="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  [ -n "$out" ] && printf '%s\n' "$out"
  if [ "$rc" -eq "$w" ]; then ok "$d (rc=$rc)"; else no "$d (rc=$rc != want=$w)"; fi
  return 0; }

# expect_stdout <desc> <want> <cmd…>:stdout 逐字等值断言(写后必观察)。
expect_stdout(){ local d="$1" want="$2"; shift 2
  local out rc
  out=$("$@" 2>&1); rc=$?
  printf '    输出(逐字): %s\n' "$out"
  if [ "$rc" -eq 0 ] && [ "$out" = "$want" ]; then ok "$d"; else no "$d (rc=$rc 或内容不符)"; fi
  return 0; }

write_through(){ local d="$1" path="$2" tok="$3"
  printf '%s\n' "$tok" > "$path"; local rc=$?
  if [ "$rc" -eq 0 ]; then ok "$d"; else no "$d (rc=$rc)"; fi
  return 0; }

mnt_line(){ awk -v mp="$1" '$5==mp' /proc/self/mountinfo; }
fstype_of(){ mnt_line "$1" | awk '{for(i=1;i<=NF;i++) if($i=="-"){print $(i+1); exit}}'; }

assert_mount_entry(){ local mp="$1" fs="$2" pat="$3" line
  line="$(mnt_line "$mp")"
  if [ -z "$line" ]; then no "mountinfo 无 $mp 条目(写后必观察失败)"; return 0; fi
  printf '    mountinfo: %s\n' "$line"
  if [ "$(fstype_of "$mp")" = "$fs" ] && printf '%s\n' "$line" | grep -qE -- "$pat"; then
    ok "mountinfo $mp: fstype=$fs 且匹配 '$pat'"
  else
    no "mountinfo $mp: fstype='$(fstype_of "$mp")' 或模式 '$pat' 不匹配"
  fi
  return 0; }

leg_begin(){ LEG_BASE=$FAIL; echo; echo "== $* =="; }
leg_end(){ if [ "$FAIL" -eq "$LEG_BASE" ]; then echo "$1 PASS"; else echo "$1 FAIL"; fi; }

within(){ awk -v v="$1" -v lo="$2" -v hi="$3" 'BEGIN{exit !(v>=lo && v<=hi)}'; }
elapsed(){ awk -v x="$1" -v y="$2" 'BEGIN{printf "%.1f", y-x}'; }

# probe_expect_timeout <budget秒> <挂载点> <desc>:硬挂载上的有界探针,
# 预算外必须 exit 124(进程级收场;实测耗时存 P_EL 供标定范围断言)。
probe_expect_timeout(){ local t="$1" mp="$2" d="$3" a b rc
  a=$(date +%s.%N); timeout "$t" stat -f "$mp" >/dev/null 2>&1; rc=$?; b=$(date +%s.%N)
  P_EL=$(elapsed "$a" "$b")
  printf '    实测耗时: %ss (预算 %ss)\n' "$P_EL" "$t"
  if [ "$rc" -eq 124 ]; then ok "$d: exit 124"; else no "$d: rc=$rc 期望 124"; fi
  return 0; }

# soft_eio_read <文件> <desc>:断连后软挂载读,期望非零 rc + EIO 族 stderr。
soft_eio_read(){ local f="$1" d="$2" a b rc out
  a=$(date +%s.%N); out=$(timeout 60 cat "$f" 2>&1); rc=$?; b=$(date +%s.%N)
  P_EL=$(elapsed "$a" "$b")
  printf '    输出(逐字): %s\n' "$out"
  if [ "$rc" -ne 0 ] && printf '%s' "$out" | grep -q 'Input/output error'; then
    ok "$d: EIO 族(rc=$rc, ${P_EL}s)"
  else
    no "$d: rc=$rc 或 stderr 非 EIO"
  fi
  return 0; }

MPS="/mnt/nfsv42 /mnt/nfsv41 /mnt/nfsv4soft /mnt/nfsv4hard /mnt/nfsv4after /mnt/nfs3statd /mnt/nfsv4cal /mnt/nfsv4cals /mnt/nfsv4prod"
EXPORTS_FILE=/etc/exports.d/nfsv4-vertical.exports

cleanup(){
  echo; echo "-- teardown(尽力而为;判词与证据以上方逐字记录为准) --"
  local mp
  for mp in $MPS; do
    if mountpoint -q "$mp" 2>/dev/null; then
      timeout 20 umount -f "$mp" >/dev/null 2>&1 || timeout 20 umount -l "$mp" >/dev/null 2>&1 || true
    fi
    rmdir "$mp" 2>/dev/null || true
  done
  systemctl stop nfs-server.service >/dev/null 2>&1 || true
  systemctl stop rpc-statd.service >/dev/null 2>&1 || true
  rm -f "$EXPORTS_FILE"
  rm -f /etc/exports.d/nfsv4-badentry-leg.exports
  exportfs -ra >/dev/null 2>&1 || true
  rm -rf /srv/nfsv4root /srv/nfs3plain /srv/nfsv4-badentry-leg
  echo "-- teardown 后写后观察: --"
  for mp in $MPS; do mnt_line "$mp" | grep -q . && echo "  残留挂载: $mp"; done
  echo "  nfs-server: $(systemctl is-active nfs-server.service 2>&1)"
  echo "  exports 片段: $([ -e "$EXPORTS_FILE" ] && echo 仍存在 || echo 已移除)"
  echo "TEARDOWN_DONE"
}
trap cleanup EXIT

echo "== 节点环境(逐字) =="
echo "kernel: $(uname -r)"
echo "nfs-utils: $(mount.nfs -V 2>&1 | head -1)"
echo "SRV_IP: $SRV_IP"
echo "rpcbind: $(systemctl is-active rpcbind.service 2>&1) / socket $(systemctl is-active rpcbind.socket 2>&1)"
echo "rpc-statd(初始): $(systemctl is-active rpc-statd.service 2>&1)"
echo "nfs-server(初始): $(systemctl is-active nfs-server.service 2>&1)"

echo; echo "== 预清理与起始态观察 =="
for mp in $MPS; do
  if mountpoint -q "$mp" 2>/dev/null; then
    timeout 20 umount -f "$mp" >/dev/null 2>&1 || timeout 20 umount -l "$mp" >/dev/null 2>&1 || true
  fi
  rmdir "$mp" 2>/dev/null || true
  mkdir -p "$mp"
done
leftover=0
for mp in $MPS; do mnt_line "$mp" | grep -q . && leftover=1; done
if [ "$leftover" -eq 0 ]; then ok "起始态干净:场景挂载点在 mountinfo 中均无条目"; else no "起始态有残留挂载(预清理无效)"; fi

echo; echo "== setup:nfsd 服务与场景 exports =="
run "systemctl start rpcbind.service" 0 systemctl start rpcbind.service
run "rpcbind.service active(写后必观察)" 0 systemctl is-active --quiet rpcbind.service
run "systemctl start nfs-server.service" 0 systemctl start nfs-server.service
run "nfs-server.service active(写后必观察)" 0 systemctl is-active --quiet nfs-server.service
systemctl is-active --quiet nfs-server.service || systemctl status nfs-server.service --no-pager -l 2>&1 | sed -n '1,15p'
echo "-- /proc/fs/nfsd/versions(逐字) --"
cat /proc/fs/nfsd/versions 2>/dev/null || note "无 /proc/fs/nfsd/versions"
if grep -q '+4.1' /proc/fs/nfsd/versions 2>/dev/null && grep -q '+4.2' /proc/fs/nfsd/versions 2>/dev/null; then
  ok "内核 nfsd 启用 4.1/4.2(成功链前提)"
else
  no "nfsd versions 未启用 4.1/4.2(成功链前提缺失)"
fi
echo "-- rpcinfo -p $SRV_IP(setup 后,逐字) --"
rpcinfo -p "$SRV_IP" 2>&1 || true
if echo 5 > /sys/module/nfsd/parameters/nfsd4_grace 2>/dev/null; then
  note "nfsd4_grace → $(cat /sys/module/nfsd/parameters/nfsd4_grace 2>/dev/null)(重连宽限收敛;写后读回)"
else
  note "/sys/module/nfsd/parameters/nfsd4_grace 不可写/不存在 — 默认宽限(≤90s)由各腿超时预算兜底"
fi
mkdir -p /etc/exports.d /srv/nfsv4root/export /srv/nfs3plain
printf 'naslo-nfsv4-content\n' > /srv/nfsv4root/export/evidence.txt
cat > "$EXPORTS_FILE" <<'EXPORTS_EOF'
/srv/nfsv4root *(rw,fsid=0,no_subtree_check,no_root_squash,sync)
/srv/nfsv4root/export *(rw,no_subtree_check,no_root_squash,sync)
/srv/nfs3plain *(rw,no_subtree_check,no_root_squash,sync)
EXPORTS_EOF
echo "-- $EXPORTS_FILE(逐字) --"; cat "$EXPORTS_FILE"
run "exportfs -ra 装载场景导出" 0 exportfs -ra
echo "-- exportfs -v(逐字) --"; exportfs -v 2>&1 || true

# ---------------- 腿1:NFSv4(4.1/4.2)成功链 ----------------
leg_begin "腿1:NFSv4(4.1/4.2)成功链 — nfs4 fstype token + pseudofs 导出树"
run "v4.2 根(fsid=0)导入: mount -t nfs -o vers=4.2 $SRV_IP:/" 0 mount -t nfs -o vers=4.2 "$SRV_IP":/ /mnt/nfsv42
run "v4.1 子导出导入: mount -t nfs -o vers=4.1 $SRV_IP:/export" 0 mount -t nfs -o vers=4.1 "$SRV_IP":/export /mnt/nfsv41
assert_mount_entry /mnt/nfsv42 nfs4 'vers=4\.2'
assert_mount_entry /mnt/nfsv41 nfs4 'vers=4\.1'
v4line="$(mnt_line /mnt/nfsv42)"
if printf '%s\n' "$v4line" | grep -q 'mountport='; then
  no "v4 mountinfo 条目含 mountport=(不应经 mountd)"
else
  ok "v4 mountinfo 条目无 mountport=(不经 mountd;对照 v3 golden 的 mountport=20048)"
fi
expect_stdout "pseudofs 导出树: 仅挂 fsid=0 根即可穿越读子导出" "naslo-nfsv4-content" cat /mnt/nfsv42/export/evidence.txt
write_through "跨视图写(v4.1 挂载)" /mnt/nfsv41/crossview.txt "naslo-nfsv4-write-v41"
expect_stdout "跨视图读(v4.2 根视图,逐字一致)" "naslo-nfsv4-write-v41" cat /mnt/nfsv42/export/crossview.txt
run "umount /mnt/nfsv41" 0 umount /mnt/nfsv41
run "umount /mnt/nfsv42" 0 umount /mnt/nfsv42
leg_end "LEG1_RESULT:"

# ---------------- 腿2:v4 侧 导入→读写→断连→重连 ----------------
leg_begin "腿2:v4 侧 导入→读写→断连→重连 全链(soft/hard 双面)"
run "soft 导入: vers=4.2,soft,timeo=5,retrans=2" 0 mount -t nfs -o vers=4.2,soft,timeo=5,retrans=2 "$SRV_IP":/export /mnt/nfsv4soft
run "hard 导入: vers=4.2,hard,timeo=600" 0 mount -t nfs -o vers=4.2,hard,timeo=600 "$SRV_IP":/export /mnt/nfsv4hard
assert_mount_entry /mnt/nfsv4soft nfs4 'soft'
assert_mount_entry /mnt/nfsv4hard nfs4 'hard'
write_through "导入写(soft 挂载)" /mnt/nfsv4soft/rw.txt "naslo-nfsv4-rw-evidence"
expect_stdout "写后必观察: soft 回读逐字一致" "naslo-nfsv4-rw-evidence" cat /mnt/nfsv4soft/rw.txt
expect_stdout "hard 挂载读同文件逐字一致" "naslo-nfsv4-rw-evidence" cat /mnt/nfsv4hard/rw.txt
run "断连注入: rpc.nfsd 0" 0 rpc.nfsd 0
assert_mount_entry /mnt/nfsv4soft nfs4 'soft'
assert_mount_entry /mnt/nfsv4hard nfs4 'hard'
note "服务死而条目仍在 — 『已挂载』≠『可达』(上方两行 mountinfo 为证)"
soft_eio_read /mnt/nfsv4soft/rw.txt "断连软挂载读 → EIO 族"
if within "$P_EL" 0 30; then ok "软挂载 EIO 时延 ${P_EL}s ≤ 30s(timeo=5,retrans=2)"; else no "软挂载 EIO 时延 ${P_EL}s 超出 30s"; fi
probe_expect_timeout 5 /mnt/nfsv4hard "硬挂载探针 timeout 5"
note "硬挂载挂死由进程级探针收场(exit 124)— observe.go 有界探针存在理由的实机复钉"
run "重连注入: rpc.nfsd 3" 0 rpc.nfsd 3
expect_stdout "重连恢复: soft 同条目回读逐字一致(≤180s,含可能的 v4 宽限等待)" "naslo-nfsv4-rw-evidence" timeout 180 cat /mnt/nfsv4soft/rw.txt
run "重连恢复: hard stat -f 探针(≤180s)" 0 timeout 180 stat -f /mnt/nfsv4hard
expect_stdout "重连恢复: hard 回读逐字一致" "naslo-nfsv4-rw-evidence" timeout 180 cat /mnt/nfsv4hard/rw.txt
run "umount /mnt/nfsv4soft" 0 umount /mnt/nfsv4soft
run "umount /mnt/nfsv4hard" 0 umount /mnt/nfsv4hard
leg_end "LEG2_RESULT:"

# ---------------- 腿3:systemd 侧 rpcbind/statd 生命周期 ----------------
leg_begin "腿3:systemd 侧 rpcbind/statd 生命周期(容器内 rpcbind 重启丢注册的实机对照)"
run "systemctl restart rpcbind.service" 0 systemctl restart rpcbind.service
run "重启后 rpcbind.service active(写后必观察)" 0 systemctl is-active --quiet rpcbind.service
run "rpcbind.socket active" 0 systemctl is-active --quiet rpcbind.socket
echo "-- rpcbind 重启后 rpcinfo -p $SRV_IP(逐字,对照容器『注册即丢』证据) --"
rpcinfo -p "$SRV_IP" 2>&1 || true
run "rpcbind 重启后 v4.2 立即导入(v4 不经 rpcbind;对照容器 v3 失败形态)" 0 mount -t nfs -o vers=4.2 "$SRV_IP":/export /mnt/nfsv4after
assert_mount_entry /mnt/nfsv4after nfs4 'vers=4\.2'
run "umount /mnt/nfsv4after" 0 umount /mnt/nfsv4after
note "statd 生命周期: 容器腿『rpc.statd is not running but is required for remote locking.』exit 32 — 实机由 systemd 按需拉起"
statd_before="$(systemctl is-active rpc-statd.service 2>&1)"
note "v3 锁定挂载前 rpc-statd.service: $statd_before"
if mount -t nfs -o vers=3 "$SRV_IP":/srv/nfs3plain /mnt/nfs3statd 2>/tmp/nfsv4-v3mount.err; then
  ok "rpcbind 重启后 v3 锁定挂载直接成功(注册保留,warm start 形态;逐字对照已存档)"
else
  note "v3 挂载失败(逐字 stderr):"
  sed 's/^/    /' /tmp/nfsv4-v3mount.err
  note "走 systemd 恢复路径(容器修复法 rpc.nfsd 0 && rpc.nfsd 3 的 systemd 形态)"
  run "systemctl restart nfs-server.service(重注册 nfsd+mountd)" 0 systemctl restart nfs-server.service
  run "恢复后 v3 导入" 0 mount -t nfs -o vers=3 "$SRV_IP":/srv/nfs3plain /mnt/nfs3statd
fi
run "statd 按需拉起: 锁定 v3 挂载后 rpc-statd.service active" 0 systemctl is-active --quiet rpc-statd.service
echo "-- rpcinfo -p $SRV_IP(v3 挂载后,逐字;应见 nlockmgr/status) --"
rpcinfo -p "$SRV_IP" 2>&1 || true
if rpcinfo -p "$SRV_IP" 2>/dev/null | grep -q 'nlockmgr'; then ok "rpcinfo 见 nlockmgr(100021)"; else no "rpcinfo 无 nlockmgr"; fi
run "NLM 锁实战: flock -c true 于 v3 挂载" 0 flock /mnt/nfs3statd/lk -c true
run "umount /mnt/nfs3statd" 0 umount /mnt/nfs3statd
leg_end "LEG3_RESULT:"

# ---------------- 腿4(可选):硬挂载探针超时预算标定 ----------------
leg_begin "腿4(可选标定):硬挂载探针超时预算 — timeout N ≈ N 秒收场"
run "标定 hard 导入" 0 mount -t nfs -o vers=4.2,hard,timeo=600 "$SRV_IP":/export /mnt/nfsv4cal
run "标定 soft 导入" 0 mount -t nfs -o vers=4.2,soft,timeo=5,retrans=2 "$SRV_IP":/export /mnt/nfsv4cals
write_through "标定文件写入(hard)" /mnt/nfsv4cal/cal.txt "naslo-nfsv4-cal"
expect_stdout "标定基线: 回读逐字一致" "naslo-nfsv4-cal" cat /mnt/nfsv4cal/cal.txt
run "断连注入: rpc.nfsd 0" 0 rpc.nfsd 0
probe_expect_timeout 5 /mnt/nfsv4cal "预算 5s 收场"
if within "$P_EL" 4.5 20; then ok "5s 预算实测 ${P_EL}s ∈ [4.5,20](收场即预算,非提前非悬挂)"; else no "5s 预算实测 ${P_EL}s 越界 [4.5,20]"; fi
probe_expect_timeout 10 /mnt/nfsv4cal "预算 10s 收场"
if within "$P_EL" 9.5 25; then ok "10s 预算实测 ${P_EL}s ∈ [9.5,25](预算可线性标定)"; else no "10s 预算实测 ${P_EL}s 越界 [9.5,25]"; fi
soft_eio_read /mnt/nfsv4cals/cal.txt "软挂载对照: 断连读 → EIO 族"
if within "$P_EL" 0 30; then ok "软挂载 EIO 时延 ${P_EL}s ≤ 30s(自愈窗口上限标定)"; else no "软挂载 EIO 时延 ${P_EL}s > 30s"; fi
run "重连注入: rpc.nfsd 3" 0 rpc.nfsd 3
reco_a=$(date +%s.%N)
run "重连恢复: hard stat -f 探针(≤180s)" 0 timeout 180 stat -f /mnt/nfsv4cal
reco_b=$(date +%s.%N)
note "hard 探针恢复耗时 $(elapsed "$reco_a" "$reco_b")s(nfsd4_grace 收敛是否生效据此观察)"
expect_stdout "重连后回读逐字一致" "naslo-nfsv4-cal" timeout 180 cat /mnt/nfsv4cal/cal.txt
run "umount /mnt/nfsv4cal" 0 umount /mnt/nfsv4cal
run "umount /mnt/nfsv4cals" 0 umount /mnt/nfsv4cals
leg_end "LEG4_RESULT:"

# ---------------- 腿5:产品面(remotemount 动词经真内核 NFSv4) ----------------
leg_begin "腿5(产品面):remotemount Mount/Observe/Unmount 与 executil 命令类经真内核 NFSv4(生产执行器同码;注入测试逐字输出)"
if [ -x /tmp/naslo-nfsv4-product.test ]; then
  set +e
  NASLO_NFSV4_SERVER="$SRV_IP" /tmp/naslo-nfsv4-product.test \
    -test.run TestNFS4ProductPlaneVM -test.v -test.timeout 900s \
    > /tmp/naslo-nfsv4-product.log 2>&1
  prod_rc=$?
  set -e
  echo "-- 产品面测试输出(逐字) --"
  cat /tmp/naslo-nfsv4-product.log
  if [ "$prod_rc" -eq 0 ] && grep -q -- '^--- PASS: TestNFS4ProductPlaneVM' /tmp/naslo-nfsv4-product.log; then
    ok "产品面全链(导入 nfs4 token 结算/写读/断连观察 typed 收场/重连恢复/卸载结算)"
  else
    no "产品面测试失败(rc=$prod_rc;逐字输出见上)"
  fi
  rm -f /tmp/naslo-nfsv4-product.log
else
  no "产品面测试二进制缺席(宿主构建/传输失败)"
fi
leg_end "LEG5_RESULT:"

# ---------------- 腿6:坏条目部分应用(naslo-onth 实机钉死) ----------------
leg_begin "腿6:坏条目部分应用 — exportfs -ra 非零退出不证明零效果;恢复后补偿装载和解内核表"
set +e  # 腿5 尾部开启了 set -e;run 助手的失败命令替换会击穿它,本腿内关闭
LEG6_DIR=/srv/nfsv4-badentry-leg
LEG6_NEW="$LEG6_DIR/newgen"
LEG6_BAD="/naslo-onth-badpath-$$"
LEG6_FRAG=/etc/exports.d/nfsv4-badentry-leg.exports
mkdir -p "$LEG6_DIR" "$LEG6_NEW"

# table_has <path>:exportfs -v 首列精确匹配(写后必观察:读内核表实态)。
table_has(){ exportfs -v 2>/dev/null | awk '{print $1}' | grep -qx "$1"; }

# 旧代际基线:仅好条目 $LEG6_DIR。
printf '%s *(rw,no_subtree_check,sync)\n' "$LEG6_DIR" > "$LEG6_FRAG"
run "基线装载(旧代际,exportfs -ra)" 0 exportfs -ra
if table_has "$LEG6_DIR"; then ok "基线:旧代际条目在内核表"; else no "基线:旧代际条目缺席内核表"; fi
if table_has "$LEG6_NEW"; then no "基线:新代际条目不应在内核表"; else ok "基线:新代际条目缺席内核表"; fi

# 新代际:好新条目($LEG6_NEW,先出现) + 坏条目($LEG6_BAD,路径不存在)。
{
  printf '%s *(rw,no_subtree_check,sync)\n' "$LEG6_DIR"
  printf '%s *(rw,no_subtree_check,sync)\n' "$LEG6_NEW"
  printf '%s *(rw,no_subtree_check,sync)\n' "$LEG6_BAD"
} > "$LEG6_FRAG"
echo "-- 新代际片段(逐字) --"; cat "$LEG6_FRAG"
leg6_out="$(exportfs -ra 2>&1)"; leg6_rc=$?
printf '    exportfs -ra 输出(逐字): %s\n' "$leg6_out"
if [ "$leg6_rc" -ne 0 ]; then ok "坏条目装载非零退出 (rc=$leg6_rc)"; else no "坏条目装载 rc=0 — 部分应用前提缺失(实机行为与钉测假设不符,据实改钉)"; fi
if printf '%s' "$leg6_out" | grep -q "$LEG6_BAD"; then ok "stderr/stdout 指名坏条目路径"; else no "输出未指名坏条目路径(逐字输出见上)"; fi
if table_has "$LEG6_NEW"; then
  ok "部分应用是常态:非零退出后好新条目已在内核表(非零 exit 不是零效果的证据)"
else
  no "好新条目未在内核表 — 非零退出在此实机上确为零效果,单元钉测形状须据实修订(naslo-onth)"
fi

# 恢复裁决 + 补偿装载(产品恢复臂同形):片段恢复为旧代际字节 → 补偿
# exportfs -ra → 内核表不再携带新代际条目(文件=旧、内核=部分新 的分叉
# 被收口)。
printf '%s *(rw,no_subtree_check,sync)\n' "$LEG6_DIR" > "$LEG6_FRAG"
run "恢复字节落地后的补偿性 exportfs -ra" 0 exportfs -ra
if table_has "$LEG6_DIR"; then ok "补偿后旧代际条目仍在内核表"; else no "补偿后旧代际条目缺席内核表"; fi
if table_has "$LEG6_NEW"; then no "补偿后新代际条目仍在内核表(分叉未收口)"; else ok "补偿后新代际条目已不在内核表(内核和解回文件代际)"; fi

# 腿收尾:移除腿片段并回归场景基线(后续判词不受本腿残留影响)。
rm -f "$LEG6_FRAG"
run "腿收尾:移除片段后 exportfs -ra 回归场景基线" 0 exportfs -ra
if table_has "$LEG6_DIR"; then no "腿收尾后条目仍残留内核表"; else ok "腿收尾后内核表无本腿条目"; fi
set -e  # 恢复腿5 尾部留下的 set -e 状态
leg_end "LEG6_RESULT:"

echo
echo "remote summary: ok=$PASS fail=$FAIL"
exit 0
REMOTE_PAYLOAD_EOF
} > "$remote_script"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
scp "${SSH_OPTS[@]}" "$remote_script" "$remote:/tmp/naslo-nfsv4-remote.sh"
scp -q "${SSH_OPTS[@]}" "$build_dir/remotemount-product.test" "$remote:/tmp/naslo-nfsv4-product.test"
node_sha="$(./vm exec "$node" "sha256sum /tmp/naslo-nfsv4-product.test" | awk '{print $1}')"
echo "-- 产品面测试二进制 sha 比对(宿主=$prod_sha 节点=$node_sha) --"
if [ "$node_sha" = "$prod_sha" ]; then
  echo "  sha256 一致"
else
  echo "  BROKEN: 节点上的产品面测试二进制与宿主构建件 sha 不符 — 传输损坏,停"; exit 2
fi
r() { ./vm exec "$node" "$@"; }
r 'chmod 755 /tmp/naslo-nfsv4-product.test'

echo "-- run: sudo bash /tmp/naslo-nfsv4-remote.sh --"
set +e
./vm exec "$node" "sudo bash /tmp/naslo-nfsv4-remote.sh" 2>&1 | tee "$log"
run_rc="${PIPESTATUS[0]}"
set -e
./vm exec "$node" "rm -f /tmp/naslo-nfsv4-remote.sh /tmp/naslo-nfsv4-product.test"

# 判词:逐字 grep LEGn_RESULT(载荷 echo 于行首,格式固定)。
verdict=PASS
check_leg(){
  if grep -q '^'"$1"' PASS$' "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$2" "$s"
}
total=6
check_leg "LEG1_RESULT:" "腿1 NFSv4(4.1/4.2)成功链:nfs4 token + pseudofs 导出树"
check_leg "LEG2_RESULT:" "腿2 v4 导入→读写→断连→重连全链"
check_leg "LEG3_RESULT:" "腿3 systemd rpcbind/statd 生命周期(实机对照;含 v3 真宿主挂载)"
if [ "$skip4" = "1" ]; then
  total=$((total-1))
  echo "  腿4(可选标定): SKIP — NASLO_NFSV4_SKIP_LEG4=1,不计入总判词"
else
  check_leg "LEG4_RESULT:" "腿4 硬挂载探针超时预算标定(可选腿)"
fi
check_leg "LEG5_RESULT:" "腿5 产品面 remotemount Mount/Observe/Unmount 经真内核 NFSv4"
check_leg "LEG6_RESULT:" "腿6 坏条目部分应用(naslo-onth):非零退出不证零效果;补偿装载和解内核表"
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  节点内载荷退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
echo "payload(逐字存档): $remote_script"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS ($total/$total legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
