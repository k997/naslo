#!/usr/bin/env bash
# naslo-gdd VM 验收腿(AC 四条中的「VM 腿」)+ naslo-ipkw7.6.1 两进程形态重写:
# FTP/SFTP(SFTPGo)binding 在真机节点(Debian 13 golden nas-core)上的全链
# 验收。
#
# 形态(naslo-ipkw7.6.1):被测能力已是 Manager 两进程形态的生产面(naslo-
# ipkw7.2 起):managercore.assembleFTPSFTPFace 实现
# api.SharingFTPSFTPSurface 四方法,经 assembleSharing/Build 挂载
# /api/v1/sharing/ftpsftp/*。本场景照 protocol-account-api-helper-vertical.sh
# 的两进程重锚先例:宿主 git archive HEAD 快照 → 构建期把注入测试写进快照的
# internal/managercore/(包内可见性直接驱动 sftpFace;Core 侧 roots/folders/
# protocol-access 事实经 loopback HTTP + 服务令牌通道按真实 contentcore 路由
# 形状投射)→ CGO_ENABLED=0 静态编译 go test 二进制 → scp 上节点 → 以 root
# 运行。真 sftpgo 2.7.6 钉版二进制仍由宿主 docker 从钉 digest 镜像抽出(宿主
# 只抽出不执行;NASLO_GDD_SFTPGO_BIN 可覆用本机同名件)。
#
# 语义注记(前身状态,已解除;不留过期叙述):cmd/nasd 的合一装配随 c42332e
# (naslo-mht4)整体退役后,本场景曾以「两进程形态下被测面无生产归属」静态
# 拒绝执行(exit 2)。该裁决已作废——FTP/SFTP 生产面随 naslo-ipkw7.2 在
# Manager 落位(assembleFTPSFTPFace + 四条路由 + 两条 binding 腿),
# naslo-ipkw7.6.1 把 VM 腿按两进程编排重写完毕,守卫解除。providers/ftpsftp
# 的零特权竖切(TestVerticalInstance)仍是 Provider 面证据,本场景补的是
# Manager 装配 + 真后端 + 真客户端的宿主级全链。
#
# 腿清单(判词以 go test -v 的 "--- PASS:" 逐字为准;逐腿子测试):
#   腿1 仓库面钉测 TestManagerFTPSFTP*(HEAD 逐字照跑,10 项):装配登记面的
#       pin- 形状/surface 四方法未知 UID typed NOT_FOUND/空代际零监听零账号/
#       binding 驱动力/双目录拒绝/FTP 无监听拒绝/供给边界 argon2id/形状门/
#       binding 腿预检/观察三级证据轴。它们钉假体与形状门,与下面的真机腿
#       同一测试二进制内跑。
#   腿2 TestSFTPVMVerticalLegs(本场景构建期注入的 VM 腿,本文件外的
#       zz_sftp_vm_legs_test.go 归档 build/):
#         vm-a 装配 + 登记:provider_instances 恰一条 provider='sftpgo' 的
#              pin- 行(Confirmed/NASCreated/marker=受控配置);受控目录
#              0700 + 两封邮件模板;首落盘前配置/dump 零在场。
#         vm-b 供给凭据 RW×2:SetUser → applied+restartPending;写后读回投影
#              enabled/RW(argon2id 在供给边界完成)。
#         vm-c 供给边界 + 渲染/Apply 写后读回:数据目录全树无明文口令、
#              argon2id 在库;双监听/httpd-off/proxy pin/home_dir 落盘读回;
#              L2 双轴 Valid、L3 双轴 Match(digest 逐字);users=两条供给
#              记录、pending=门关对照主体。
#         vm-d 真 sftpgo serve(宿主监督替身)→ L1 门面全 Served。
#         vm-e SFTP 真连读(seed 字节)+ 真连写(盘面字节读回)。
#         vm-f FTP 真连 LIST(协议级证明:NAS 渲染的代际真的在被服务)。
#         vm-g 门关面:已授权未供给的主体与从未授权的用户名,SFTP/FTP 读与
#              写全部拒(认证前拒绝——fail-closed;未授权与门关协议线同形,
#              反枚举),SFTP 写拒零落盘。
#         vm-h 轮换代际诚实:SetUser 轮换 → applied+restartPending;重启前
#              新口令拒、旧代际照旧服务 → 宿主监督重启 → 新口令通、旧口令
#              530(后端无热加载,实测钉死)。
#         vm-i 撤权 ClearUser → applied+restartPending;重启前运行中实例停在
#              旧代际,重启后被撤账号真连拒、RW 存活对照主体照旧、门关对照
#              主体仍然门关;dump 只承载存活主体。
#         vm-j Retire → 登记行删除 → Resolve/Observation 均 NOT_FOUND。
#
# 前置(逐项 fail-closed):宿主 go/ssh/scp/docker(或覆用二进制);节点
# SSH 可达且 golden=nas-core;节点 curl 带 sftp 协议面、可运行钉版 sftpgo
# (golden 自带 libcrypt.so.1)。测试内工具缺席显式 skip——本场景把 skip 视为
# FAIL(skip = 钉版没跑成,不是绿)。
#
# 红线:本场景不调用 reset*/crash/FORCE=1 image-build;不触碰节点既有服务与
# 网络(装配面全在 TMPDIR,监听全在 127.0.0.1 高位端口,运行件全在 /tmp,
# 退出清场);lab 电源态照 smb-vertical 先例——发现关机则本场景 own up/down
# 周期,发现运行中则退出时不改电源态;运行中若检出别家场景的运行件则拒绝
# 抢占(停下报告)。日志与证据逐字存档 tests/vm/build/。
#
# 跨检出运行(单 lab 绑定主检出,同 protocol-account 先例):
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
#
# 用法:tests/vm/scenarios/ftpsftp-vertical.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
run_id="$(date +%Y%m%d-%H%M%S)-$$"
build="$vm_dir/build/ftpsftp-vertical-$run_id"
log="$vm_dir/build/ftpsftp-vertical-$run_id.log"
test_log="$build/go-test.log"
snapshot="$build/src-head"
sftpgo_bin="$build/sftpgo"
test_bin="$build/managercore-sftp-vm.test"
remote_bin="/tmp/naslo-gdd-sftp-vm-$run_id.test"
remote_sftpgo="/tmp/naslo-gdd-sftpgo-$run_id"
remote_tmpdir="/tmp/naslo-gdd-sftp-$run_id"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

uploaded=0
prepared=0
was_down=0
started=0
verdict=PASS
run_rc=0

echo "== scenario ftpsftp-vertical (naslo-ipkw7.6.1 两进程形态), node: $node, run: $run_id =="
echo "vm_dir: $vm_dir"
echo "src repo: $repo (HEAD $(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo unknown))"

cleanup() {
  local rc=$? cleanup_failed=0 absence present
  trap - EXIT
  set +e
  # 1) 停进程:宿主监督替身起的 sftpgo serve(bracket 形只匹配目标进程,
  #    不会把承载本命令的远端 shell 一起杀掉)。
  ./vm exec "$node" "sudo pkill -f 'naslo-gdd-sftp[g]o-$run_id' >/dev/null 2>&1 || true" >/dev/null 2>&1
  # 2) 删临时件与场景临时目录,并做写后观察(缺席才是清场成立)。
  if [ "$uploaded" -eq 1 ] || [ "$prepared" -eq 1 ]; then
    ./vm exec "$node" "sudo rm -f '$remote_bin' '$remote_sftpgo'; sudo rm -rf '$remote_tmpdir'" >/dev/null 2>&1 || cleanup_failed=1
    present="$(./vm exec "$node" "for p in '$remote_bin' '$remote_sftpgo' '$remote_tmpdir'; do [ -e \"\$p\" ] && printf 'PRESENT:%s\n' \"\$p\"; done; echo CLEANUP_CHECK_DONE" 2>/dev/null)"
    case "$present" in
      *CLEANUP_CHECK_DONE*) ;;
      *) echo "CLEANUP UNCERTAIN: could not read back the node cleanup ($node)"; cleanup_failed=1 ;;
    esac
    absence="$(printf '%s\n' "$present" | grep -c '^PRESENT:' || true)"
    if [ "${absence:-0}" -ne 0 ]; then
      printf '%s\n' "$present" | grep '^PRESENT:' | sed 's/^/  residual: /'
      cleanup_failed=1
    fi
  fi
  # 3) 删注入测试源:快照里的运行副本在归档后移除(证据副本是
  #    "$build/zz_sftp_vm_legs_test.go.archive",快照只作编译产物出处)。
  if [ -f "$snapshot/internal/managercore/zz_sftp_vm_legs_test.go" ]; then
    rm -f "$snapshot/internal/managercore/zz_sftp_vm_legs_test.go" || cleanup_failed=1
    [ -f "$snapshot/internal/managercore/zz_sftp_vm_legs_test.go" ] && cleanup_failed=1
  fi
  # 4) 电源态恢复:发现关机才 own 周期;运行中进入的场景不动电源态。
  if [ "$was_down" -eq 1 ] && [ "$started" -eq 1 ]; then
    ./vm down >/dev/null 2>&1 || cleanup_failed=1
  fi
  if [ "$cleanup_failed" -ne 0 ]; then
    echo "CLEANUP UNCERTAIN: inspect $node paths $remote_bin, $remote_sftpgo, $remote_tmpdir, and the sftpgo serve processes"
    [ "$rc" -ne 0 ] || rc=1
  else
    echo "cleanup: node restored (processes stopped, temp paths removed and read back absent, injected source removed)"
  fi
  if [ "$run_rc" -ne 0 ]; then rc=1; fi
  echo "scenario-log=$log"
  exit "$rc"
}
trap cleanup EXIT

for t in go ssh scp docker sha256sum; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done
[ -d "$vm_dir/runtime" ] && [ -f "$vm_dir/keys/nas-lab" ] \
  || { echo "lab 目录不完整($vm_dir 缺 runtime/keys)——单 lab 绑定主检出,请以 NASLO_VM_DIR=主检出/tests/vm NASLO_SCENARIO_SRC_REPO=本worktree 运行,停"; exit 2; }

# ── lab 电源态(smb-vertical 先例:发现关机则 own 周期;运行中则不动)──
# 先收集再解析:awk 在管道里提前 exit 会让上游 ./vm status 收 SIGNAL
# PIPE,pipefail 下整条命令替换返回 141 把脚本打停(不是电源态问题)。
status_out="$(./vm status 2>/dev/null || true)"
state_line="$(printf '%s\n' "$status_out" | awk -v n="$node" '$1==n')"
case "$state_line" in
  *"state=shut off"*)
    was_down=1
    echo "lab state: idle (shut off) — scenario owns the up/down cycle"
    ;;
  *"state=running"*)
    echo "lab state: already running — leaving the power state untouched at exit"
    # 共享节点纪律:运行中且检出别家场景的运行件 = 被占用,拒绝抢占。
    # bracket 折词形:模式文本自身不出现在 ps 的匹配结果里(不自命中)。
    foreign="$(./vm exec "$node" "ps -eo args= | grep -E '(/tmp/naslo-[^ ]*\\.tes[t]|/run/naslo[/])' | grep -v grep || true" 2>/dev/null)"
    if [ -n "$foreign" ]; then
      echo "BLOCKED: $node 检出别家场景的运行件 — 不抢占,停:"
      printf '%s\n' "$foreign" | sed 's/^/  /'
      exit 2
    fi
    ;;
  *)
    echo "BLOCKED: $node 电源态不可解读($state_line)— 不动电源态,停"; exit 2
    ;;
esac
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过,场景留给资源可用时再跑"; exit 2; }
  started=1
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头身份登记)--"
identity_out="$(./vm identity "$node")"
printf '%s\n' "$identity_out"
grep -q '^golden=nas-core$' <<<"$identity_out" \
  || { echo "BROKEN: 节点 golden 不是 nas-core — 本场景只对 golden nas-core 成立,停"; exit 2; }

# ── sftpgo 2.7.6 钉版二进制(doc.go 钉 digest 同源;缺镜像时 docker 会按
#    digest 拉取,拉取量 ~190MB 属正常预算)────────────────────────────
SFTPGO_PIN="drakkan/sftpgo@sha256:1edd28d80de2a008863fbfc58c8ff7db47b1b410bae48d4e6076192337809b11"
if [ -n "${NASLO_GDD_SFTPGO_BIN:-}" ] && [ -x "${NASLO_GDD_SFTPGO_BIN}" ]; then
  echo "sftpgo: 覆用 NASLO_GDD_SFTPGO_BIN=$NASLO_GDD_SFTPGO_BIN"
  cp -f "$NASLO_GDD_SFTPGO_BIN" "$sftpgo_bin"
else
  echo "sftpgo: 从钉版镜像抽出 /usr/local/bin/sftpgo($SFTPGO_PIN)"
  cid="$(docker create "$SFTPGO_PIN")" || { echo "docker create 钉版镜像失败,停"; exit 2; }
  docker cp "$cid":/usr/local/bin/sftpgo "$sftpgo_bin" || { docker rm "$cid" >/dev/null 2>&1 || true; echo "docker cp 抽出 sftpgo 失败,停"; exit 2; }
  docker rm "$cid" >/dev/null
fi
chmod 755 "$sftpgo_bin"
echo "sftpgo: sha256=$(sha256sum "$sftpgo_bin" | awk '{print $1}')"
# 宿主只抽出不执行(钉值=digest+sha256;版本核验在节点侧——宿主可能缺
# libcrypt.so.1 而根本跑不了它,sftpgo 宿主可运行不是本场景前置)。

# ── 构建:HEAD 快照 + 注入测试 → 静态 go test 二进制 ──────────────────────
echo "build: git archive HEAD 快照 + 注入 internal/managercore/ VM 腿 → CGO_ENABLED=0 go test -c"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/managercore/zz_sftp_vm_legs_test.go" <<'VMLEGS_EOF'
package managercore

// zz_sftp_vm_legs_test.go — FTP/SFTP(SFTPGo)两进程 VM 腿的注入测试(由
// tests/vm/scenarios/ftpsftp-vertical.sh 构建期写入 HEAD 快照的
// internal/managercore/;本文件不进仓库,运行副本与逐字日志归档
// tests/vm/build/)。
//
// naslo-ipkw7.6.1:旧形态(cmd/nasd 包内注入 + nasd 真装配)随 nasd 退役
// (c42332e)不存在。被测能力已是 Manager 两进程形态的生产面:
// assembleFTPSFTPFace(naslo-ipkw7.2)实现 api.SharingFTPSFTPSurface 四方法,
// 由 assembleSharing/Build 挂载;本测试用包内可见性直接驱动该面(装配入口
// 二选一中的「直接 assembleFTPSFTPFace + Core 通道替身」),Core 侧事实
// (roots/folders/protocol-access)经 loopback HTTP + 服务令牌通道按真实
// contentcore 路由形状投射(contentcore/servicefolders.go、servicecredentials.go
// 的路径词;fake↔客户端漂移在构造上被 coreSharingFactsSubtree 同一个常量
// 夹住)。
//
// 腿表(逐腿子测试;判词以 go test -v 的 "--- PASS:" 逐字为准):
//
//	vm-a 装配 + 登记:provider_instances 恰一条 provider='sftpgo' 的 pin-
//	     行(Confirmed/NASCreated,marker=受控配置路径);受控目录 0700 与
//	     两封空邮件模板在场;配置/dump 首落盘前零在场。
//	vm-b 供给凭据 RW×2:SetUser → applied + restartPending;写后读回投影
//	     enabled/RW(门面 Authorization 在 api 层,本腿直驱 surface)。
//	vm-c 供给边界 + 渲染/Apply 写后读回:数据目录全树无明文口令、argon2id
//	     在库;双监听/httpd-off/proxy pin/home_dir 落盘读回;L2 Valid、
//	     L3 digest 双轴 Match;users=2、pending=门关对照主体。
//	vm-d 真 sftpgo serve(宿主监督替身)→ L1 门面全 Served。
//	vm-e SFTP 真连读(seed 字节)+ 真连写(盘面字节读回)。
//	vm-f FTP 真连 LIST(协议级证明:NAS 渲染的代际真的在被服务)。
//	vm-g 门关面:已授权未供给主体与从未授权用户名,SFTP/FTP 读与写全部
//	     拒(认证前拒绝,fail-closed),SFTP 写拒零落盘。
//	vm-h 轮换代际诚实:SetUser 轮换口令 → applied+restartPending;重启前
//	     新口令拒、旧代际照旧 → 宿主监督重启 → 新口令通、旧口令 530
//	     (后端无热加载的诚实证明)。
//	vm-i 撤权 + 重启反转:ClearUser → applied+restartPending;重启前运行中
//	     实例停在旧代际,重启后被撤账号真连拒、存活对照主体照旧、门关
//	     对照主体仍然门关;dump 只承载存活主体。
//	vm-j 退场:instance.Retire → 登记行删除,Resolve/Observation NOT_FOUND
//	     (存在性单点在登记面)。
//
// 装配与仓库面钉测(TestManagerFTPSFTP*)同二进制内照跑:钉测钉假体与形状
// 门,本测试补真二进制/真客户端/真进程腿。

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// 本测试的固定事实(与仓库面钉测同名的池分处:这里是真实 Core 事实替身
// 的词形,不是内部域函数的落库形状)。
const (
	vmSFTPRootUID   = "spc-sftpvm000000000001"
	vmSFTPFolderUID = "shf-sftpvm000000000001"
	vmSFTPSpace     = vmSFTPRootUID

	vmSFTPRwPassword      = "vt-password-rw-42"
	vmSFTPRw2Password     = "vt-password-rw2-44"
	vmSFTPRotatedPassword = "vt-password-rw-new-45"

	vmSFTPAccount     = "naslo-vertical"
	vmSFTPAccountRw2  = "naslo-vertical-rw2"
	vmSFTPAccountGate = "naslo-vertical-gate"
	vmSFTPAccountGone = "naslo-vertical-gone"

	// vmSFTPToken 是本现场两份装配共享的部署服务令牌(通道两端同值;
	// 自持一份常量,不借别人测试文件的字面)。
	vmSFTPToken = "ftpsftp-vm-service-token-0123456789abcdef"
)

// vmSFTPFakeCore 是 Core 侧 sharing 事实投射面的替身:路由表按真实
// contentcore 服务子树同构构造(roots/folders/protocol-access 三读腿 +
// 服务令牌门),行形状是 coreclient_sharing.go 的通道 DTO。
type vmSFTPFakeCore struct {
	mu         sync.Mutex
	token      string
	root       CoreRoot
	folder     CoreFolder
	accessRows map[string][]CoreProtocolAccessRow
}

func (f *vmSFTPFakeCore) handler() http.Handler {
	mux := http.NewServeMux()
	gate := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get(serviceTokenHeader) != f.token {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake core: the service token is required"}}`))
			return false
		}
		return true
	}
	write := func(w http.ResponseWriter, v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/roots", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		write(w, map[string]any{"roots": []CoreRoot{f.root}})
	})
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/roots/{uid}/folders", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.PathValue("uid") != f.root.UID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake core: no such root"}}`))
			return
		}
		write(w, map[string]any{"folders": []CoreFolder{f.folder}})
	})
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/folders/{uid}", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.PathValue("uid") != f.folder.UID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake core: no such folder"}}`))
			return
		}
		write(w, map[string]any{"folder": f.folder})
	})
	// 协议授权行派生读面:协议词门(SMB/SFTP)与 space 寻址同真实 Core
	// (contentcore/servicecredentials.go 的 serviceSharingAccessPath)。
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/protocol-access", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		protocol := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("protocol")))
		if protocol != "SMB" && protocol != "SFTP" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: protocol has no wired render leg"}}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		rows := f.accessRows[r.URL.Query().Get("space")]
		if rows == nil {
			rows = []CoreProtocolAccessRow{}
		}
		write(w, map[string]any{"rows": rows})
	})
	return mux
}

// vmSFTPFreePort 领一个 127.0.0.1 空闲高位端口(领后即还)。
func vmSFTPFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// vmSFTPRequireTools 解析真二进制竖切的外部依赖:sftpgo(NASLO_SFTPGO_BIN
// 可钉绝对路径)+ curl。缺席显式 skip——本场景把 skip 视为 FAIL。
func vmSFTPRequireTools(t *testing.T) (sftpgo, curl string) {
	t.Helper()
	if bin := os.Getenv("NASLO_SFTPGO_BIN"); bin != "" {
		if fi, err := os.Stat(bin); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			sftpgo = bin
		}
	}
	if sftpgo == "" {
		found, err := exec.LookPath("sftpgo")
		if err != nil {
			t.Skipf("sftpgo absent on this host (%v); the vertical chain needs the pinned backend (NASLO_SFTPGO_BIN)", err)
		}
		sftpgo = found
	}
	found, err := exec.LookPath("curl")
	if err != nil {
		t.Skipf("curl absent on this host: %v; the protocol legs need a real client", err)
	}
	return sftpgo, found
}

// vmSFTPCurl 跑一条真实客户端腿(逐字 exit code 与合并输出;extra 允许
// --insecure/-T 等协议面参数)。
func vmSFTPCurl(t *testing.T, curl string, timeout time.Duration, userpass, url string, extra ...string) (int, string) {
	t.Helper()
	args := append([]string{"-sS", "--max-time", strconv.Itoa(int(timeout.Seconds()))}, extra...)
	if userpass != "" {
		args = append(args, "--user", userpass)
	}
	args = append(args, url)
	cmd := exec.Command(curl, args...)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("curl %v: %v", url, err)
		}
		code = ee.ExitCode()
	}
	return code, string(out)
}

// vmSFTPSupervisor 是宿主监督进程的测试替身(前台 serve + 进程组;进程
// 生命周期归宿主服务管理域,不是包内命令类)。重启腿必须先观察到旧进程
// 真退出再绑定同一端口——wait 的 done 通道是这条观察的唯一证据。
type vmSFTPSupervisor struct {
	cmd     *exec.Cmd
	bootLog string
	done    chan struct{}
	stopped bool
}

func vmSFTPStartSupervised(t *testing.T, bin, root, cfgPath string) *vmSFTPSupervisor {
	t.Helper()
	cmd := exec.Command(bin, "serve", "--config-dir", root, "--config-file", cfgPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	logFile, err := os.CreateTemp(root, "boot-*.log")
	if err != nil {
		t.Fatalf("create backend boot log: %v", err)
	}
	bootLog := logFile.Name()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start sftpgo serve: %v", err)
	}
	s := &vmSFTPSupervisor{cmd: cmd, bootLog: bootLog, done: make(chan struct{})}
	// 日志句柄随进程退出关闭(顺带避免 fd 泄漏);done 是退出观察面。
	go func() {
		_, _ = cmd.Process.Wait()
		_ = logFile.Close()
		close(s.done)
	}()
	return s
}

// stop 优雅停(SIGTERM 进程组),有界等待真退出(SIGKILL 兜底同样有界);
// 观察不到退出 = 场景失败(端口交接不成立,后续腿的协议证据会被旧代际
// 污染)。
func (s *vmSFTPSupervisor) stop(t *testing.T) {
	t.Helper()
	if s == nil || s.stopped || s.cmd == nil || s.cmd.Process == nil {
		return
	}
	s.stopped = true
	if err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("stop backend process group: %v", err)
	}
	select {
	case <-s.done:
		return
	case <-time.After(15 * time.Second):
	}
	if err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("kill backend process group: %v", err)
	}
	select {
	case <-s.done:
		t.Logf("backend needed SIGKILL to exit; SIGTERM was not honoured within 15s")
	case <-time.After(10 * time.Second):
		t.Fatalf("the backend did not exit within 25s of SIGTERM/SIGKILL; the port cannot be handed over")
	}
}

// bootLogTail 是失败诊断素材(逐字进失败信息)。
func (s *vmSFTPSupervisor) bootLogTail() string {
	if s == nil || s.bootLog == "" {
		return ""
	}
	raw, err := os.ReadFile(s.bootLog)
	if err != nil {
		return ""
	}
	return string(raw)
}

// vmSFTPWaitServed 有界轮询 L1 门面直到全 Served(写后必观察的协议面腿;
// 超时拒绝谎报 serving,后端 boot 日志逐字进失败信息)。
func vmSFTPWaitServed(t *testing.T, face *sftpFace, sup *vmSFTPSupervisor, window time.Duration) {
	t.Helper()
	deadline := time.Now().Add(window)
	for {
		obs, err := face.Observe(context.Background())
		if err != nil {
			t.Fatalf("observe during serve wait: %v", err)
		}
		all := len(obs.Bindings) > 0
		for _, p := range obs.Bindings {
			if p.Outcome != ftpsftp.ProbeServed {
				all = false
			}
		}
		if all {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("bindings never all served within %s: %+v\nbackend boot log:\n%s", window, obs.Bindings, sup.bootLogTail())
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// vmSFTPGateClosedLegs 钉门关面:授权在册但凭据未供给的主体与从未授权的
// 主体在协议线上同形——认证前拒绝(fail-closed;反枚举)。写试图同样在
// 触盘前拒绝(零落盘)。
func vmSFTPGateClosedLegs(t *testing.T, curl string, sftpPort, ftpPort int, shareDir, payload string, subjects []struct{ name, pw string }) {
	t.Helper()
	for _, s := range subjects {
		code, out := vmSFTPCurl(t, curl, 20*time.Second, s.name+":"+s.pw,
			"sftp://127.0.0.1:"+strconv.Itoa(sftpPort)+"/hello.txt", "--insecure")
		if code == 0 {
			t.Fatalf("gate-closed sftp read must be refused (subject %s): exit=%d out=%q", s.name, code, out)
		}
		code, out = vmSFTPCurl(t, curl, 20*time.Second, s.name+":"+s.pw,
			"sftp://127.0.0.1:"+strconv.Itoa(sftpPort)+"/gate-upload.txt", "--insecure", "-T", payload)
		if code == 0 {
			t.Fatalf("gate-closed sftp upload must be refused (subject %s): exit=%d out=%q", s.name, code, out)
		}
		if _, err := os.Stat(filepath.Join(shareDir, "gate-upload.txt")); err == nil {
			t.Fatalf("the refused gate-closed upload must not land bytes (gate-upload.txt exists, subject %s)", s.name)
		}
		code, out = vmSFTPCurl(t, curl, 20*time.Second, s.name+":"+s.pw,
			"ftp://127.0.0.1:"+strconv.Itoa(ftpPort)+"/hello.txt")
		if code != 67 || !strings.Contains(out, "530") {
			t.Fatalf("gate-closed ftp read must fail login with 530 (subject %s): exit=%d out=%q", s.name, code, out)
		}
		code, out = vmSFTPCurl(t, curl, 20*time.Second, s.name+":"+s.pw,
			"ftp://127.0.0.1:"+strconv.Itoa(ftpPort)+"/gate-upload.txt", "-T", payload)
		if code == 0 {
			t.Fatalf("gate-closed ftp upload must be refused (subject %s): exit=%d out=%q", s.name, code, out)
		}
	}
}

// vmSFTPState 是跨腿共享的装配现场(子测试串行推进,任一腿失败即中止
// 后续腿——不在残缺现场上继续制造误导证据)。
type vmSFTPState struct {
	sftpgo string
	curl   string
	data   string
	share  string
	sftp   int
	ftp    int
	db     *sqlite.DB
	face   *sftpFace
	sup    *vmSFTPSupervisor
	core   *vmSFTPFakeCore
}

// vmSFTPAssembly 构造现场:真 Manager 库 + 真 loopback Core 通道 + 直接
// assembleFTPSFTPFace(部署事实:回环 SFTP + 明文 FTP 双监听)。
func vmSFTPAssembly(t *testing.T) *vmSFTPState {
	t.Helper()
	sftpgo, curl := vmSFTPRequireTools(t)
	data := t.TempDir()
	shareRoot := filepath.Join(t.TempDir(), "share-root")
	shareDir := filepath.Join(shareRoot, "media")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatalf("seed share directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(shareDir, "hello.txt"), []byte("naslo-vertical\n"), 0o644); err != nil {
		t.Fatalf("seed hello.txt: %v", err)
	}
	core := &vmSFTPFakeCore{
		token: vmSFTPToken,
		root: CoreRoot{
			UID: vmSFTPRootUID, Name: "vault", Path: shareRoot,
			Provider: "fslocal", Status: "Managed", Availability: "Available",
		},
		folder: CoreFolder{
			UID: vmSFTPFolderUID, RootUID: vmSFTPRootUID, Name: "media", Path: "media",
			ReadOnly: false, EntityVersion: 1,
		},
		accessRows: map[string][]CoreProtocolAccessRow{
			vmSFTPSpace: {
				{Username: vmSFTPAccount, Access: "RW"},
				{Username: vmSFTPAccountRw2, Access: "RW"},
				{Username: vmSFTPAccountGate, Access: "RW"},
			},
		},
	}
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	coreClient, err := NewCoreClient(srv.URL, vmSFTPToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(data, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	sftpPort, ftpPort := vmSFTPFreePort(t), vmSFTPFreePort(t)
	for sftpPort == ftpPort {
		ftpPort = vmSFTPFreePort(t)
	}
	face, err := assembleFTPSFTPFace(context.Background(), db, coreClient, data, &SFTPConfig{
		Address: "127.0.0.1", SFTPPort: sftpPort,
		FTP: &SFTPFTPConfig{Port: ftpPort, TLSMode: "plain"},
	})
	if err != nil {
		t.Fatalf("assembleFTPSFTPFace: %v", err)
	}
	return &vmSFTPState{
		sftpgo: sftpgo, curl: curl, data: data, share: shareDir,
		sftp: sftpPort, ftp: ftpPort, db: db, face: face, core: core,
	}
}

func TestSFTPVMVerticalLegs(t *testing.T) {
	if testing.Short() {
		t.Skip("the VM legs boot real processes; skipped in -short")
	}
	state := vmSFTPAssembly(t)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
	defer cancel()

	// 现场兜底:任何腿失败/提前退出都把后端进程组收掉(干净退出时
	// vm-i 已显式停过一次,幂等)。
	t.Cleanup(func() {
		if state.sup != nil {
			state.sup.stop(t)
		}
	})

	legs := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"vm-a-assembly-registration", func(t *testing.T) { vmSFTPLegACheck(t, ctx, state) }},
		{"vm-b-supply-credentials", func(t *testing.T) { vmSFTPLegBSupply(t, ctx, state) }},
		{"vm-c-supply-boundary-and-apply-readback", func(t *testing.T) { vmSFTPLegCBoundary(t, ctx, state) }},
		{"vm-d-real-serve", func(t *testing.T) { vmSFTPLegDServe(t, ctx, state) }},
		{"vm-e-sftp-read-write", func(t *testing.T) { vmSFTPLegESFTP(t, ctx, state) }},
		{"vm-f-ftp-list", func(t *testing.T) { vmSFTPLegFFTP(t, ctx, state) }},
		{"vm-g-gate-closed", func(t *testing.T) { vmSFTPLegGGate(t, ctx, state) }},
		{"vm-h-rotation-no-hot-reload", func(t *testing.T) { vmSFTPLegHRotate(t, ctx, state) }},
		{"vm-i-revoke-and-restart", func(t *testing.T) { vmSFTPLegIRevoke(t, ctx, state) }},
		{"vm-j-retire", func(t *testing.T) { vmSFTPLegJRetire(t, ctx, state) }},
	}
	for _, leg := range legs {
		if !t.Run(leg.name, leg.run) {
			t.Fatalf("leg %s failed; later legs are not evaluated on a broken scene", leg.name)
		}
	}
}

// vmSFTPLegACheck:装配 + 登记(provider_instances 的 sftpgo pin- 行)。
func vmSFTPLegACheck(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	if !strings.HasPrefix(face.uid, "pin-") || len(face.uid) != 26 {
		t.Fatalf("assembly uid = %q, want the pin-* 26-character registry shape", face.uid)
	}
	if face.ftpListener == nil {
		t.Fatal("the deployment must carry the ftp listener (this scene renders both protocols)")
	}
	// provider_instances 的落库读回(判词要的是库内事实,不是内存投影)。
	type row struct{ id, provider, creation, marker, state string }
	var rows []row
	if err := state.db.Read(ctx, func(q sqlite.Querier) error {
		res, err := q.QueryContext(ctx, "SELECT id, provider, creation, creation_marker, identity_state FROM provider_instances ORDER BY provider, id")
		if err != nil {
			return err
		}
		defer res.Close()
		for res.Next() {
			var r row
			if err := res.Scan(&r.id, &r.provider, &r.creation, &r.marker, &r.state); err != nil {
				return err
			}
			rows = append(rows, r)
		}
		return res.Err()
	}); err != nil {
		t.Fatalf("read provider_instances: %v", err)
	}
	var sftpgoRows int
	for _, r := range rows {
		if r.provider != ftpsftp.ProviderKind {
			continue
		}
		sftpgoRows++
		if r.id != face.uid {
			t.Fatalf("provider_instances row id = %q, want the assembled face uid %q", r.id, face.uid)
		}
		if r.creation != string(instance.CreationNASCreated) || r.state != string(instance.StateConfirmed) {
			t.Fatalf("provider_instances row = %+v, want NASCreated/Confirmed", r)
		}
		if r.marker != face.spec.ConfigPath {
			t.Fatalf("creation marker = %q, want the managed config path %q", r.marker, face.spec.ConfigPath)
		}
	}
	if sftpgoRows != 1 {
		t.Fatalf("provider_instances carries %d sftpgo rows, want exactly one (rows=%+v)", sftpgoRows, rows)
	}
	rec, err := instance.Resolve(ctx, state.db, face.uid)
	if err != nil || rec.Provider != ftpsftp.ProviderKind {
		t.Fatalf("registration resolve = %+v/%v, want the sftpgo registration", rec, err)
	}
	// 受控目录形状 + 首落盘前零在场(写前观察)。
	stateDir := filepath.Dir(face.spec.ConfigPath)
	fi, err := os.Stat(stateDir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("controlled instance directory %s = %v/%v, want a 0700 directory", stateDir, fi, err)
	}
	for _, name := range sftpEmailTemplates {
		p := filepath.Join(stateDir, "templates", "email", name)
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("email template %s missing (the backend refuses to boot without it): %v", p, err)
		}
	}
	for _, p := range []string{face.spec.ConfigPath, face.usersDumpPath} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("managed file %s must not exist before the first apply (zero host touch at assembly), stat=%v", p, err)
		}
	}
	t.Logf("VM_A: provider_instances provider=%s id=%s creation=%s state=%s marker=%s",
		ftpsftp.ProviderKind, face.uid, instance.CreationNASCreated, instance.StateConfirmed, face.spec.ConfigPath)
}

// vmSFTPLegBSupply:供给 RW×2(argon2id 在供给边界完成;回执 applied +
// restartPending;读回投影 enabled/RW)。
func vmSFTPLegBSupply(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	// 两条 binding 驱动双监听进入本代际(Manager 台账;生产动词
	// CreateBinding 的落库形状,存在性在 Core 侧已由 folder 事实核验)。
	for _, proto := range []string{sharingProtocolSFTP, sharingProtocolFTP} {
		if _, _, err := insertManagerBinding(ctx, state.db, vmSFTPFolderUID, sharing.BindingSpec{
			Protocol: proto, ShareName: "media-" + strings.ToLower(proto), AccessSemantics: sharing.SemanticsNative,
		}); err != nil {
			t.Fatalf("insert %s binding: %v", proto, err)
		}
	}
	pwRw := vmSFTPRwPassword
	edit, err := face.SetUser(ctx, face.uid, vmSFTPAccount, api.SharingFTPSFTPUserSet{Password: &pwRw})
	if err != nil {
		t.Fatalf("supply %s: %v", vmSFTPAccount, err)
	}
	vmSFTPAssertAppliedRw(t, "first supply", edit, vmSFTPAccount)
	pwRw2 := vmSFTPRw2Password
	edit2, err := face.SetUser(ctx, face.uid, vmSFTPAccountRw2, api.SharingFTPSFTPUserSet{Password: &pwRw2})
	if err != nil {
		t.Fatalf("supply %s: %v", vmSFTPAccountRw2, err)
	}
	vmSFTPAssertAppliedRw(t, "second supply", edit2, vmSFTPAccountRw2)
	t.Logf("VM_B: supplied %s and %s (applied+restartPending, argon2id at the supply boundary)",
		vmSFTPAccount, vmSFTPAccountRw2)
}

func vmSFTPAssertAppliedRw(t *testing.T, what string, edit api.SharingFTPSFTPUserEditView, username string) {
	t.Helper()
	if edit.Apply.State != string(ftpsftp.StateApplied) || !edit.Apply.RestartPending {
		t.Fatalf("%s receipt = %+v, want applied+restartPending (no hot reload)", what, edit.Apply)
	}
	if edit.User.Username != username || edit.User.Status != "enabled" ||
		edit.User.Display != string(rights.DisplayReadWrite) || !edit.User.Mappable {
		t.Fatalf("%s read-back user = %+v, want %s enabled/RW/mappable", what, edit.User, username)
	}
}

// vmSFTPLegCBoundary:供给边界取证 + 渲染/Apply 写后读回(digest 双轴)。
func vmSFTPLegCBoundary(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	// 1) 明文零落盘、argon2id 在库(数据目录全树扫描)。
	plaintextIn := ""
	hashSeen := false
	walkErr := filepath.WalkDir(state.data, func(path string, d os.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil // 不可读件(套接字等)不冒充证据;可读面足够钉边界。
		}
		body := string(raw)
		if strings.Contains(body, vmSFTPRwPassword) || strings.Contains(body, vmSFTPRw2Password) {
			plaintextIn = path
		}
		if strings.Contains(body, "$argon2id$") {
			hashSeen = true
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk data dir: %v", walkErr)
	}
	if plaintextIn != "" {
		t.Fatalf("the plaintext password must never rest on disk, found in %s", plaintextIn)
	}
	if !hashSeen {
		t.Fatal("the argon2id hash form must be on record in the data directory")
	}

	// 2) 渲染落盘读回:双监听 + httpd-off + proxy pin + 双账号 + home_dir。
	cfgRaw, err := os.ReadFile(face.spec.ConfigPath)
	if err != nil {
		t.Fatalf("read landed config: %v", err)
	}
	cfgBody := string(cfgRaw)
	if !strings.Contains(cfgBody, strconv.Itoa(state.sftp)) || !strings.Contains(cfgBody, strconv.Itoa(state.ftp)) {
		t.Fatalf("the managed config must carry both listeners:\n%s", cfgBody)
	}
	if !strings.Contains(cfgBody, `"httpd":`) || !strings.Contains(cfgBody, `"apply_proxy_config": false`) {
		t.Fatalf("the rendered baseline must carry the httpd-off face and the proxy pin:\n%s", cfgBody)
	}
	dumpRaw, err := os.ReadFile(face.usersDumpPath)
	if err != nil {
		t.Fatalf("read landed users dump: %v", err)
	}
	dumpBody := string(dumpRaw)
	for _, name := range []string{vmSFTPAccount, vmSFTPAccountRw2} {
		if !strings.Contains(dumpBody, `"username": "`+name+`"`) {
			t.Fatalf("the dump must carry %s:\n%s", name, dumpBody)
		}
	}
	if strings.Contains(dumpBody, `"username": "`+vmSFTPAccountGate+`"`) {
		t.Fatalf("the granted-but-unsupplied subject must not reach the dump (the gate is closed):\n%s", dumpBody)
	}
	if !strings.Contains(dumpBody, `"home_dir": "`+state.share+`"`) {
		t.Fatalf("the dump home_dir must be the folder host path %s:\n%s", state.share, dumpBody)
	}

	// 3) 写后读回:再跑一次 Reconcile,回执 digest 必须与盘面字节逐字一致
	//    (写后必观察;L3 双轴 Match 是同一事实的观察面投影)。
	receipt, err := face.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile readback: %v", err)
	}
	if receipt.State != ftpsftp.StateApplied || !receipt.RestartPending {
		t.Fatalf("reconcile receipt = %+v, want applied+restartPending", receipt)
	}
	if got := ftpsftp.Digest(cfgBody); got != receipt.ConfigDigest {
		t.Fatalf("landed config digest = %s, want the applied generation %s", got, receipt.ConfigDigest)
	}
	if got := ftpsftp.Digest(dumpBody); got != receipt.UsersDigest {
		t.Fatalf("landed users digest = %s, want the applied generation %s", got, receipt.UsersDigest)
	}
	obs, err := face.Observe(ctx)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Config.Outcome != ftpsftp.StructValid || obs.Users.Outcome != ftpsftp.StructValid {
		t.Fatalf("L2 axes = %+v / %+v, want Valid/Valid", obs.Config, obs.Users)
	}
	if obs.RenderedConfig.Outcome != ftpsftp.BytesMatch || obs.RenderedUsers.Outcome != ftpsftp.BytesMatch {
		t.Fatalf("L3 axes = %+v / %+v, want Match/Match (the landed files are the rendered generation)",
			obs.RenderedConfig, obs.RenderedUsers)
	}

	// 4) 供给面读回:users=两条供给记录;pending=已授权未供给的门关主体。
	users, err := face.Users(ctx, face.uid)
	if err != nil {
		t.Fatalf("users view: %v", err)
	}
	if len(users.Users) != 2 {
		t.Fatalf("users = %+v, want exactly the two supplied accounts", users.Users)
	}
	seen := map[string]bool{}
	for _, u := range users.Users {
		if u.Status != "enabled" || u.Display != string(rights.DisplayReadWrite) {
			t.Fatalf("supplied account projection = %+v, want enabled/RW", u)
		}
		seen[u.Username] = true
	}
	if !seen[vmSFTPAccount] || !seen[vmSFTPAccountRw2] {
		t.Fatalf("users = %+v, want both supplied accounts", users.Users)
	}
	if len(users.Pending) != 1 || users.Pending[0] != vmSFTPAccountGate {
		t.Fatalf("pending = %v, want [%s] (granted but unsupplied: the gate is closed)", users.Pending, vmSFTPAccountGate)
	}
	t.Logf("VM_C: config=%s users=%s (L2 Valid/Valid, L3 Match/Match; plaintext absent, argon2id on record)",
		receipt.ConfigDigest, receipt.UsersDigest)
}

// vmSFTPLegDServe:真 sftpgo 起在 NAS 管理配置上 → L1 全 Served。
func vmSFTPLegDServe(t *testing.T, ctx context.Context, state *vmSFTPState) {
	root := filepath.Dir(state.face.spec.ConfigPath)
	state.sup = vmSFTPStartSupervised(t, state.sftpgo, root, state.face.spec.ConfigPath)
	vmSFTPWaitServed(t, state.face, state.sup, 30*time.Second)
	obs, err := state.face.Observe(ctx)
	if err != nil {
		t.Fatalf("observe after serve: %v", err)
	}
	for _, p := range obs.Bindings {
		if p.Outcome != ftpsftp.ProbeServed {
			t.Fatalf("L1 binding = %+v, want Served", p)
		}
	}
	t.Logf("VM_D: sftpgo serve is up; L1 bindings=%+v", obs.Bindings)
}

// vmSFTPLegESFTP:SFTP 真连读 + 写(写后必观察=盘面字节)。
func vmSFTPLegESFTP(t *testing.T, _ context.Context, state *vmSFTPState) {
	code, out := vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRwPassword,
		"sftp://127.0.0.1:"+strconv.Itoa(state.sftp)+"/hello.txt", "--insecure")
	if code != 0 || !strings.Contains(out, "naslo-vertical") {
		t.Fatalf("sftp read leg: exit=%d out=%q", code, out)
	}
	payload := filepath.Join(t.TempDir(), "payload.txt")
	if err := os.WriteFile(payload, []byte("written-via-sftp-vm\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRwPassword,
		"sftp://127.0.0.1:"+strconv.Itoa(state.sftp)+"/payload-vm.txt", "--insecure", "-T", payload)
	if code != 0 {
		t.Fatalf("sftp write leg: exit=%d out=%q", code, out)
	}
	got, err := os.ReadFile(filepath.Join(state.share, "payload-vm.txt"))
	if err != nil || !strings.Contains(string(got), "written-via-sftp-vm") {
		t.Fatalf("sftp write must land real bytes: %v/%q", err, got)
	}
	t.Log("VM_E: sftp read+write landed real bytes on the share (disk readback)")
}

// vmSFTPLegFFTP:FTP 真连 LIST。
func vmSFTPLegFFTP(t *testing.T, _ context.Context, state *vmSFTPState) {
	code, out := vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRwPassword,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code != 0 || !strings.Contains(out, "hello.txt") {
		t.Fatalf("ftp LIST leg: exit=%d out=%q", code, out)
	}
	t.Log("VM_F: ftp LIST served the rendered generation")
}

// vmSFTPLegGGate:门关面(授权在册未供给 + 从未授权,协议线同形拒)。
func vmSFTPLegGGate(t *testing.T, _ context.Context, state *vmSFTPState) {
	payload := filepath.Join(t.TempDir(), "payload.txt")
	if err := os.WriteFile(payload, []byte("gate-payload\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vmSFTPGateClosedLegs(t, state.curl, state.sftp, state.ftp, state.share, payload,
		[]struct{ name, pw string }{
			{vmSFTPAccountGate, "gate-credential-never-supplied"}, // 授权在册、凭据未供给
			{vmSFTPAccountGone, "gone-credential-never-granted"},  // 从未授权(反枚举对照)
		})
	t.Log("VM_G: gate-closed subjects refused before authentication on both protocols (zero bytes landed)")
}

// vmSFTPLegHRotate:轮换代际诚实(无热加载)。
func vmSFTPLegHRotate(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	rotated := vmSFTPRotatedPassword
	edit, err := face.SetUser(ctx, face.uid, vmSFTPAccount, api.SharingFTPSFTPUserSet{Password: &rotated})
	if err != nil {
		t.Fatalf("rotate supply: %v", err)
	}
	vmSFTPAssertAppliedRw(t, "rotation", edit, vmSFTPAccount)

	// 重启前:运行中实例停在旧代际——新口令拒,旧口令照旧服务。
	code, out := vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+rotated,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code == 0 {
		t.Fatalf("the rotated password must not serve before the supervisor restart (no hot reload): %q", out)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRwPassword,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code != 0 {
		t.Fatalf("the old generation must keep serving the old credential until restart (exit %d: %s)", code, out)
	}

	// 宿主监督重启 → 新代际生效。
	state.sup.stop(t)
	root := filepath.Dir(face.spec.ConfigPath)
	state.sup = vmSFTPStartSupervised(t, state.sftpgo, root, face.spec.ConfigPath)
	vmSFTPWaitServed(t, face, state.sup, 30*time.Second)
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+rotated,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code != 0 || !strings.Contains(out, "hello.txt") {
		t.Fatalf("the rotated password must serve after the restart (exit %d: %s)", code, out)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRwPassword,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("the old password must be refused after the restart (exit %d: %s)", code, out)
	}
	t.Log("VM_H: rotation stayed pending until the supervisor restart, then inverted (new serves, old 530)")
}

// vmSFTPLegIRevoke:撤权 → restartPending → 重启反转;存活对照主体照旧。
func vmSFTPLegIRevoke(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	edit, err := face.ClearUser(ctx, face.uid, vmSFTPAccount)
	if err != nil {
		t.Fatalf("clear %s: %v", vmSFTPAccount, err)
	}
	if edit.Apply.State != string(ftpsftp.StateApplied) || !edit.Apply.RestartPending {
		t.Fatalf("clear receipt = %+v, want applied+restartPending", edit.Apply)
	}
	if edit.User.Display != string(rights.DisplayNone) {
		t.Fatalf("post-clear projection = %+v, want NONE (absent from the next dump)", edit.User)
	}
	// 重启前:运行中实例仍是旧代际(被撤口令照旧能认证——无热加载的诚实)。
	code, out := vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRotatedPassword,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/hello.txt")
	if code != 0 {
		t.Fatalf("the un-restarted instance must keep serving the old generation (exit %d: %s)", code, out)
	}

	state.sup.stop(t)
	root := filepath.Dir(face.spec.ConfigPath)
	state.sup = vmSFTPStartSupervised(t, state.sftpgo, root, face.spec.ConfigPath)
	vmSFTPWaitServed(t, face, state.sup, 30*time.Second)

	// 写后必观察:重启后的 dump 只承载存活对照主体,被撤账号退场。
	dumpAfter, err := os.ReadFile(face.usersDumpPath)
	if err != nil {
		t.Fatal(err)
	}
	dumpAfterBody := string(dumpAfter)
	if strings.Contains(dumpAfterBody, `"username": "`+vmSFTPAccount+`"`) {
		t.Fatalf("the revoked account must be absent from the post-restart dump:\n%s", dumpAfterBody)
	}
	if !strings.Contains(dumpAfterBody, `"username": "`+vmSFTPAccountRw2+`"`) {
		t.Fatalf("the surviving account must stay in the post-restart dump:\n%s", dumpAfterBody)
	}

	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRotatedPassword,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/hello.txt")
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("the revoked account must fail real connect with 530: exit=%d out=%q", code, out)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccount+":"+vmSFTPRotatedPassword,
		"sftp://127.0.0.1:"+strconv.Itoa(state.sftp)+"/hello.txt", "--insecure")
	if code == 0 {
		t.Fatalf("the revoked account must fail the sftp connect too: %q", out)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccountRw2+":"+vmSFTPRw2Password,
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/")
	if code != 0 || !strings.Contains(out, "hello.txt") {
		t.Fatalf("the surviving account must keep serving after the restart (exit %d: %s)", code, out)
	}
	code, out = vmSFTPCurl(t, state.curl, 20*time.Second, vmSFTPAccountGate+":gate-credential-never-supplied",
		"ftp://127.0.0.1:"+strconv.Itoa(state.ftp)+"/hello.txt")
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("the gate-closed subject must stay refused after the restart: exit=%d out=%q", code, out)
	}
	t.Log("VM_I: ClearUser settled applied+restartPending; restart inverted the face (revoked 530/refused, survivor serving, gate still closed)")
}

// vmSFTPLegJRetire:Retire → 登记行删除 → Resolve/Observation NOT_FOUND。
func vmSFTPLegJRetire(t *testing.T, ctx context.Context, state *vmSFTPState) {
	face := state.face
	retired, err := instance.Retire(ctx, state.db, face.uid)
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if retired.UID != face.uid {
		t.Fatalf("retire receipt = %+v, want the retired registration %s", retired, face.uid)
	}
	if _, err := instance.Resolve(ctx, state.db, face.uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("post-retire resolve err = %v, want NOT_FOUND", err)
	}
	if _, err := face.Observation(ctx, face.uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("post-retire observation err = %v, want NOT_FOUND (existence is a registry fact)", err)
	}
	t.Log("VM_J: registration retired; resolve and the observation surface both answer typed NOT_FOUND")
}

// 编译期钉:本测试现场消费的装配入口与被测面形状不漂移。
var (
	_ func(context.Context, *sqlite.DB, *CoreClient, string, *SFTPConfig) (*sftpFace, error) = assembleFTPSFTPFace
	_ api.SharingFTPSFTPSurface                                                              = (*sftpFace)(nil)
)
VMLEGS_EOF
cp -f "$snapshot/internal/managercore/zz_sftp_vm_legs_test.go" "$build/zz_sftp_vm_legs_test.go.archive"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$test_bin" ./internal/managercore/ ) \
  || { echo "测试二进制编译失败,停"; exit 2; }
sha256sum "$test_bin"

# ── 上节点 ────────────────────────────────────────────────────────────────
# 两条分开跑:pkill 的 -f 正则会命中同一条远端命令行里 rm 的明文路径,
# 把承载命令的远端 shell 一起杀掉(ssh 255)——pkill 调用自身只许出现
# [g] 折词形,明文路径的清理走独立会话。
./vm exec "$node" "sudo install -d -m 0700 '$remote_tmpdir'" || { echo "节点临时目录准备失败,停"; exit 2; }
prepared=1
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
  -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes \
  "$sftpgo_bin" "naslab@$ip:$remote_sftpgo" || { echo "scp sftpgo 失败,停"; exit 2; }
scp -q -i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
  -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes \
  "$test_bin" "naslab@$ip:$remote_bin" || { echo "scp 测试二进制失败,停"; exit 2; }
uploaded=1
./vm exec "$node" "sudo chmod 0755 '$remote_sftpgo' '$remote_bin'"

echo "-- 节点钉版核验(与宿主抽出件同一 sha 断言;版本在节点侧实跑)--"
node_sha="$(./vm exec "$node" "sha256sum '$remote_sftpgo'" | awk '{print $1}')"
host_sha="$(sha256sum "$sftpgo_bin" | awk '{print $1}')"
echo "  host=$host_sha"
echo "  node=$node_sha"
if [ "$node_sha" != "$host_sha" ]; then
  echo "  BROKEN: 节点上的 sftpgo 与宿主抽出件 sha 不符 — 传输损坏,停"; exit 2
fi
version_out="$(./vm exec "$node" "'$remote_sftpgo' --version" | tr -d '\r')"
node_ver="$(printf '%s\n' "$version_out" | awk 'NR==1')"
echo "  version: $node_ver"
echo "$node_ver" | grep -q '^SFTPGo 2\.7\.6' \
  || { echo "  BROKEN: 节点上的后端不是钉版 2.7.6 — 停"; exit 2; }

echo "-- 节点客户端前置(curl sftp/scp 协议面;golden 自带,缺席即停)--"
./vm exec "$node" 'curl --version | grep -i "^Protocols" | grep -qw sftp && curl --version | grep -i "^Protocols" | grep -qw scp' \
  || { echo "  BROKEN: 节点 curl 无 sftp/scp 协议面 — 协议真连腿无从跑,停"; exit 2; }
./vm exec "$node" 'curl --version | grep -i "^Protocols"' | sed 's/^/  /'

# ── 运行(腿1 仓库面钉测 + 腿2 VM 真机腿;skip 视为 FAIL)─────────────────
echo "-- run: sudo <test binary> -test.run '^(TestSFTPVMVerticalLegs|TestManagerFTPSFTP.*)$' -test.v --"
set +e
./vm exec "$node" "sudo env NASLO_SFTPGO_BIN='$remote_sftpgo' TMPDIR='$remote_tmpdir' '$remote_bin' -test.run '^(TestSFTPVMVerticalLegs|TestManagerFTPSFTP.*)$' -test.v -test.timeout 900s" 2>&1 | tee "$test_log"
run_rc="${PIPESTATUS[0]}"
set -e
echo "go-test-exit=$run_rc"

# ── 判词(逐腿 grep 逐字;skip 即 FAIL)───────────────────────────────────
declare -a legs=(
  "TestManagerFTPSFTPAssemblyRegistersInstance|腿1a 仓库面钉测:装配登记 pin- 形状/受控目录/首落盘前零在场"
  "TestManagerFTPSFTPSurfaceUnknownUID|腿1b 仓库面钉测:四方法未知 UID typed NOT_FOUND"
  "TestManagerFTPSFTPEmptyGenerationLandsZeroListenersAndAccounts|腿1c 仓库面钉测:空代际零监听零账号(naslo-inkb)"
  "TestManagerFTPSFTPBindingDrivesRenderInput|腿1d 仓库面钉测:binding 驱动监听与账号面,未供给不进 dump"
  "TestManagerFTPSFTPRefusesSameAccountTwoDirectories|腿1e 仓库面钉测:同账号双目录 typed 拒绝"
  "TestManagerFTPSFTPRefusesFTPBindingWithoutDeploymentListener|腿1f 仓库面钉测:FTP binding 无部署监听 typed 拒绝"
  "TestManagerFTPSFTPSetUserHashesAtSupplyBoundary|腿1g 仓库面钉测:供给边界 argon2id,明文零落库"
  "TestManagerFTPSFTPSetUserRefusesShapeGates|腿1h 仓库面钉测:供给形状门 typed 422"
  "TestManagerFTPSFTPBindingLegPreflights|腿1i 仓库面钉测:两条 binding 腿预检"
  "TestManagerFTPSFTPObservationProjectsProviderAxes|腿1j 仓库面钉测:观察三级证据轴投影"
  "TestSFTPVMVerticalLegs/vm-a-assembly-registration|腿2a 装配+登记(provider_instances 的 sftpgo pin- 行)"
  "TestSFTPVMVerticalLegs/vm-b-supply-credentials|腿2b 供给凭据 RW×2(argon2id;applied+restartPending;读回投影)"
  "TestSFTPVMVerticalLegs/vm-c-supply-boundary-and-apply-readback|腿2c 渲染/Apply 写后读回(digest 双轴 Match;明文零落盘)"
  "TestSFTPVMVerticalLegs/vm-d-real-serve|腿2d 真 sftpgo serve → L1 门面全 Served"
  "TestSFTPVMVerticalLegs/vm-e-sftp-read-write|腿2e SFTP 真连读/写(盘面字节验证)"
  "TestSFTPVMVerticalLegs/vm-f-ftp-list|腿2f FTP 真连 LIST"
  "TestSFTPVMVerticalLegs/vm-g-gate-closed|腿2g 门关面:已授权未供给与未授权同形拒(认证前拒绝)"
  "TestSFTPVMVerticalLegs/vm-h-rotation-no-hot-reload|腿2h 轮换 applied+restartPending;重启前无热加载诚实、重启后反转"
  "TestSFTPVMVerticalLegs/vm-i-revoke-and-restart|腿2i ClearUser 撤权 → 重启 → 被撤账号拒、存活账号照旧"
  "TestSFTPVMVerticalLegs/vm-j-retire|腿2j Retire → NOT_FOUND"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "--- PASS: $name" "$test_log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
# skip 即 FAIL(前置缺席显式登记,不是静默绿;grep 逐字 SKIP 记号)。
if grep -q -- "--- SKIP:" "$test_log"; then
  echo "  skip 检查: 检出 --- SKIP(sftpgo/curl 缺席的显式 skip 在本场景=FAIL)"
  grep -- "--- SKIP:" "$test_log" | sed 's/^/    /'
  verdict=FAIL
fi
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi

echo "log: $log"
echo "test-log: $test_log"
echo "evidence: $build/(注入测试源归档+钉版二进制+sha256+HEAD 快照)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (20/20 legs, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

[ "$verdict" = PASS ]
