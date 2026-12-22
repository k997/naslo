#!/usr/bin/env bash
# naslo-dpt.7 VM 实机回归腿(2026-10-07):NAS↔NAS 同步端点与能力门控的
# 「实机打通」AC 收尾腿。既有证据面:9156b36 的实现竖切(docker alpine 真
# sshd 十组腿,docker 在宿主)+ 7678885 的装配接线容器 e2e(v6y)——两者
# 的对端都在宿主 docker 里,且都不到 VM。本场景把全链放进 VM 节点
# (Debian 13 golden nas-core):
#
#   nasd 真装配(节点上 newAssembly,真 sqlite+真密封主钥)
#     → sync 端点注册表(经 API 登记 SFTP 端点,凭据密封落库,行内只存
#       密封引用,明文 canary 直刺)
#     → 真 sshd 对端(节点本机 openssh-server 专用实例:独立宿主钥/独立
#       配置/127.0.0.1 高位端口/专用系统账号;不触碰节点既有 sshd)
#     → 传输真走(生产 leg:registry+sealer+engine 全生产件,引擎全量
#       同步/幂等重跑/源漂移条件替换/MIRROR_MIRROR 删除传播)
#     → 能力门控矩阵如实呈现(经 API 三态:PROVEN/UNSUPPORTED/
#       UNAVAILABLE,错误指纹行内钉扎不改写)
#     → 断连/重连语义(杀对端=瞬态 UNAVAILABLE 非能力裁决;同钥重启=
#       PROVEN 回归,端点恢复可复跑)
#     → 部分枚举不推删除(naslo-j5u7,naslo-ndr9(b) 收尾:真 sshd 扫描
#       窗内源对象消失 → BLOCKED/PARTIAL_SCAN + 已授权镜像轮零删除;
#       完整枚举恢复轮删除恰一次)
#
# 独立观察不走 transport 自己的眼:测试内节点本机 find/sha256sum 读盘面
# 字节(竖切的 docker exec 独立通道在 VM 里的同构替换);场景脚本在测试
# 结束后另经 SSH 做宿主侧 find/sha256sum 终检(双通道互证)。
#
# naslo-pdfy 两进程重锚(2026-10-23):sync 域在两进程形态归 contentd
# (生产面=internal/contentcore/syncwiring.go 的 syncSealer/syncEndpoint
# Registry/syncTransportLeg 三件套,wiring.go 生产恒装配;scratch 装配字段
# ScratchDirName 同名钉 dataDir/scratch)。注入测试从退役的 cmd/nasd 包
# (c42332e)改挂 internal/contentcore 包内测试(同族助手:buildForTest
# 装配/coreWizard 首装会话/doCore HTTP 驱动;装配字段 asm.db/asm.runner/
# asm.Handler 包内同权)。API 词形两进程核对:端点/任务/授权删除面路径与
# 负载形状零变化(/api/v1/sync/*,api/sync.go);密封 purpose=sync/sftp/
# credential 零变化;引擎腿配方(registry+sealer+scratch)与生产装配
# 同源(syncwiring.go 同名件直用)。
#
# 腿清单(逐字标记 [dpt7/<id>];naslo-j5u7 增补的腿标 [j5u7/<id>],
# 判词以 go test -v 的 "--- PASS:" 逐字为
# 准,注入测试源随 build/ 归档、不进仓库):
#   A 登记与密封:A1 七端点 201/响应无材料;A2 行内明文 canary+密封引用
#       词形+指纹原样;A3 secret_blobs 信封(purpose=sync/sftp/credential,
#       信封无明文);A4 列表投影无材料。
#   B 能力门控矩阵如实呈现(经 API):B1 全能力=CAPABILITIES_PROVEN+四轴
#       全真+三模式全开;B2 无子系统=ENDPOINT_CAPABILITY_UNSUPPORTED;
#       B3 非 SSH banner=UNSUPPORTED;B4 关闭端口=ENDPOINT_UNAVAILABLE
#       (瞬态,detail 到真实拨号 dial tcp);B5 错误指纹=UNAVAILABLE+
#       SFTP_HOST_KEY_MISMATCH 且行内钉扎不改写;B6 错误口令=UNAVAILABLE
#       (认证失败不是能力裁决)。
#   C 传输真走:C1 生产装配配方重建 leg;C2 API 建任务;C3 全量同步
#       COMPLETED created=2;C4 find/sha256sum 独立观察;C5 幂等重跑零
#       重写;C6 源漂移条件替换 updated=1+盘面新字节;C7 MIRROR_MIRROR
#       专属树(src2→dst2)显式授权+删除传播(镜像传播不扰动主任务树)。
#   D 重启重开封:D1 重装配行仍在(库是权威);D2 能力查询 UNAVAILABLE
#       +dial tcp(密封引用重新开封,已到真实拨号);D3 重跑 COMPLETED。
#   E 引擎门控不降级硬跑:E1 dst=无子系统 → BLOCKED(
#       ENDPOINT_CAPABILITY_UNSUPPORTED)且远端零写入;E2 dst=关闭端口
#       → BLOCKED(ENDPOINT_UNAVAILABLE)。
#   F 断连/重连语义:F1 杀对端;F2 能力查询=UNAVAILABLE(瞬态);F3
#       run=BLOCKED(ENDPOINT_UNAVAILABLE);F4 同钥重启;F5 能力查询回
#       PROVEN(指纹稳定);F6 复跑 COMPLETED(端点恢复可复跑);F7 行内
#       指纹全程未被改写。
#   H 部分枚举不推删除(naslo-j5u7,naslo-ndr9(b);§8.2 矩阵末行):真
#       sshd 扫描窗内让一个源对象消失(inotify IN_OPEN 钉住「readdir
#       已收全名字、open 还没轮到 victim」的确定性窗口)→ H2 run=
#       BLOCKED(PARTIAL_SCAN)+coverage 零宣称;H3 已授权 MIRROR_MIRROR
#       轮零删除(目的端 victim 副本字节级原样独立观察);H4 同作业同
#       授权、完整枚举的恢复轮删除恰好执行一次——证明 H3 的零删除是
#       枚举完整性裁决,不是删除机构被关掉。
#
# 形态:宿主机 git archive HEAD 快照(实现面 9156b36+7678885 已在 HEAD;
# 快照隔离并行在途的未提交改动)+ 构建期注入测试文件,CGO_ENABLED=0 静
# 态编译 go test 二进制;scp 送节点,/tmp 运行,naslab+sudo NOPASSWD。
# 节点前置(逐项 fail-closed):/usr/sbin/sshd、ssh-keygen、useradd/
# chpasswd、find/sha256sum(golden nas-core 自带)。
#
# 红线:本场景不调用 reset*/crash/FORCE=1 image-build;不触碰节点既有
# 服务与网络(sshd 实例全在 127.0.0.1 高位端口,配置/宿主钥/日志全在
# /tmp 专用目录,专用系统账号,退出清场);lab 电源态照 smb-vertical
# 先例——发现关机则本场景 own up/down 周期,发现运行中则退出时不改电源
# 态。日志与证据逐字存档 tests/vm/build/。
#
# 用法:tests/vm/scenarios/sync-sftp.sh [nas-a]
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 跨检出运行(单 lab 绑定主检出,同 smb-vertical/disk-init 先例):lab 属于
# 持有它的 tests/vm 目录;被测代码可来自另一个 worktree:
#   NASLO_VM_DIR=主检出/tests/vm            (缺省=本脚本定位的 ../)
#   NASLO_SCENARIO_SRC_REPO=worktree 根     (缺省=$NASLO_VM_DIR/../..)
vm_dir="$(cd "${NASLO_VM_DIR:-$here/..}" && pwd)"
repo="$(cd "${NASLO_SCENARIO_SRC_REPO:-$vm_dir/../..}" && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/sync-sftp-$ts"
log="$vm_dir/build/sync-sftp-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario sync-sftp (naslo-dpt.7 VM 实机回归腿), node: $node, ts: $ts =="

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

# ── lab 电源态(smb-vertical 先例:发现关机则 own 周期,运行中则不动)──
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up || { echo "./vm up 被拒(内存预飞/golden 缺失等)— 不绕过,场景留给资源可用时再跑"; exit 2; }
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity(证据轮开头身份登记)--"
./vm identity "$node" | tee "$build/identity-start.txt"
grep -q '^golden=nas-core$' "$build/identity-start.txt" || { echo "FAIL: sync-sftp requires nas-core identity"; exit 2; }
grep -q '^golden_fp=.\+' "$build/identity-start.txt" || { echo "FAIL: golden fingerprint absent"; exit 2; }

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }
cleanup_peer() {
  r "sudo pkill -f 'naslo-dpt7-pee[r]' >/dev/null 2>&1 || true" || true
  r 'sudo userdel -r naslo-dpt7 >/dev/null 2>&1 || true' || true
  r 'sudo rm -rf /tmp/naslo-dpt7 /tmp/naslo-dpt7-peer; sudo rm -f /tmp/naslo-dpt7-core-sync.test' || true
}
# Registered before any peer mutation, including transfer failures/interruption.
trap cleanup_peer EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

echo "-- 节点前置(逐项 fail-closed;openssh-server/find/sha256sum 由 golden 自带)--"
r 'test -x /usr/sbin/sshd' || { echo "  BROKEN: 节点缺 /usr/sbin/sshd — 真 sshd 对端无从起,停"; exit 2; }
r 'command -v ssh-keygen >/dev/null' || { echo "  BROKEN: 节点缺 ssh-keygen — 宿主钥无从钉扎,停"; exit 2; }
# useradd/chpasswd 在 /usr/sbin(naslab 的 PATH 不含 sbin,按绝对路径探)。
r 'test -x /usr/sbin/useradd && test -x /usr/sbin/chpasswd' || { echo "  BROKEN: 节点缺 useradd/chpasswd — 专用账号无从建,停"; exit 2; }
r 'command -v find >/dev/null && command -v sha256sum >/dev/null' || { echo "  BROKEN: 节点缺 find/sha256sum — 独立观察腿无从跑,停"; exit 2; }
r 'test -x /usr/sbin/sshd && /usr/sbin/sshd -V 2>&1 | head -1; true' | sed 's/^/  sshd: /'

# ── 构建:HEAD 快照 + 注入测试 → 静态 go test 二进制 ──────────────────────
echo "build: git archive HEAD 快照(实现面 9156b36+7678885 已在 HEAD;快照隔离并行在途改动)"
snapshot="$build/src-head"
mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
cat > "$snapshot/internal/contentcore/zz_sync_sftp_vm_legs_test.go" <<'VMLEGS_EOF'
package contentcore

// zz_sync_sftp_vm_legs_test.go — naslo-dpt.7 VM 实机回归腿的注入测试(由
// tests/vm/scenarios/sync-sftp.sh 构建期写入 HEAD 快照的
// internal/contentcore/;本文件不进仓库,运行副本与逐字日志归档
// tests/vm/build/)。
//
// 与既有证据的分工:9156b36 的竖切(syncsftp/vertical_test.go,宿主
// docker 里的 alpine 真 sshd)钉 transport 协议行为;7678885 的容器 e2e
// 钉装配 API 面。本测试是 VM 腿——真机节点上:contentcore 真装配
// (naslo-pdfy 两进程重锚:sync 域归 contentd,生产面
// syncwiring.go 三件套)→ sync 端点注册表(经 API 登记+凭据密封)→
// 节点本机 openssh-server 真 sshd 对端(专用实例/独立宿主钥/127.0.0.1,
// 不触碰节点既有 sshd)→ 生产 leg(registry+sealer+scratch 全生产件
// ——syncwiring.go 同名件直用)引擎全链真传输 → 能力门控三态如实呈现
// → 断连/重连语义。独立观察不走 transport 自己的眼:节点本机
// find/sha256sum(场景脚本另有宿主侧经 SSH 的同工具终检)。
//
// 助手改挂(naslo-pdfy,cmd/nasd 同族助手的 contentcore 侧):
// buildForTest(装配,配额闸拆线缝同款)/coreWizard(首装向导 → admin
// 会话)/doCore(CSRF 半环 HTTP 驱动)/asm.db/asm.runner/asm.Handler;
// 引擎腿配方(registry 快照 + sealer + scratch)逐字同源。拒绝腿的逐
// 字输出不折叠成布尔。

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

const (
	dpt7User     = "naslo-dpt7"
	dpt7DataRoot = "/tmp/naslo-dpt7"
	dpt7PeerDir  = "/tmp/naslo-dpt7-peer"
)

// Runtime-only random credential: never printed or persisted in source artifacts.
var dpt7Password string

// dpt7AssembleAt 在指定数据目录构造 contentcore 真装配(naslo-pdfy 重锚:
// cmd/nasd assembleSyncAt 的 contentcore 侧同族——buildForTest 含配额闸
// 拆线缝;D1 重启腿对同一 dir 重装配,库是权威)。Close 挂测试出口
// (幂等;D1 的显式 Close 先行)。
func dpt7AssembleAt(t *testing.T, dir string) *Assembly {
	t.Helper()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dir, Version: "test-core"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm
}

// dpt7EndpointRowData 是 sync_endpoints 行的直读投影(库是权威;
// A2/F7/B5 的行内断言不取信 API 投影)。
type dpt7EndpointRowData struct {
	uid, name, host, port, username, authMethod, credRef, fingerprint, root string
}

func dpt7EndpointRow(t *testing.T, asm *Assembly, uid string) (dpt7EndpointRowData, bool) {
	t.Helper()
	var row dpt7EndpointRowData
	var port int
	err := asm.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT uid, name, host, port, username, auth_method, credential_ref,
			        host_key_fingerprint, root
			   FROM sync_endpoints WHERE uid = ?`, uid).
			Scan(&row.uid, &row.name, &row.host, &port, &row.username,
				&row.authMethod, &row.credRef, &row.fingerprint, &row.root)
	})
	if err != nil {
		if strings.Contains(err.Error(), "no rows in result set") {
			return dpt7EndpointRowData{}, false
		}
		t.Fatalf("read sync_endpoints row: %v", err)
	}
	row.port = strconv.Itoa(port)
	return row, true
}

// dpt7Run 在节点本机执行命令(测试进程以 root 运行),输出逐字返回。
func dpt7Run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("node exec %v: %v: %s", args, err, strings.TrimSpace(string(out)))
	}
	return string(out)
}

// dpt7FreePort 领一个 127.0.0.1 空闲高位端口(领后即还,交给 sshd)。
func dpt7FreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// dpt7WaitBanner 等端口给出 SSH 版本串(对端就绪的确定性信号)。
func dpt7WaitBanner(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			buf := make([]byte, 32)
			n, rerr := conn.Read(buf)
			_ = conn.Close()
			if rerr == nil && strings.HasPrefix(string(buf[:n]), "SSH-") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("sshd on port %d never produced an SSH banner", port)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// dpt7StopSSHD 按 pidfile 停本场景的 sshd 实例,并等端口真正拒绝连接
// (写后必观察:停稳是观察事实,不是发送信号的假设)。
func dpt7StopSSHD(t *testing.T, pidFile string, port int) {
	t.Helper()
	raw, err := os.ReadFile(pidFile)
	if err == nil {
		if pid, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil && pid > 0 {
			if p, ferr := os.FindProcess(pid); ferr == nil {
				_ = p.Signal(syscall.SIGTERM)
			}
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, derr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
		if derr != nil {
			return
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatalf("sshd on port %d still accepting after SIGTERM", port)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// dpt7Peer 是真 sshd 对端(另一台 NAS 的替身):带 internal-sftp 子系统
// 的全能力实例 + 无子系统实例(确定性不支持的实机)+ 非 SSH banner 监听
// (协议类缺席的实机);关闭端口由 port 1 承担(瞬态不可达的实机)。
type dpt7Peer struct {
	fullPort    int
	nosubPort   int
	junkPort    int
	fingerprint string
	junkLn      net.Listener
}

// dpt7StartPeer 起对端:专用账号/独立宿主钥/独立配置/数据树;任何前置
// 缺席显式 Fatal(本场景 skip=FAIL,钉版没跑成不是绿)。
func dpt7StartPeer(t *testing.T) *dpt7Peer {
	t.Helper()
	var password [32]byte
	if _, err := rand.Read(password[:]); err != nil { t.Fatal(err) }
	dpt7Password = fmt.Sprintf("%x", password[:])
	for _, bin := range []string{"/usr/sbin/sshd", "/usr/bin/ssh-keygen", "/usr/sbin/useradd", "/usr/sbin/chpasswd", "/usr/bin/find", "/usr/bin/sha256sum"} {
		if strings.HasPrefix(bin, "/") {
			if _, err := os.Stat(bin); err != nil {
				t.Fatalf("node prerequisite %s absent: %v", bin, err)
			}
			continue
		}
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("node prerequisite %s absent: %v", bin, err)
		}
	}
	_ = exec.Command("mkdir", "-p", "/run/sshd").Run() // 特权分离目录(Debian)

	p := &dpt7Peer{}
	if _, err := os.Stat(dpt7PeerDir); err != nil {
		dpt7Run(t, "mkdir", "-p", dpt7PeerDir)
		dpt7Run(t, "chmod", "700", dpt7PeerDir)
	}
	keyPath := filepath.Join(dpt7PeerDir, "ssh_host_ed25519_key")
	if _, err := os.Stat(keyPath); err != nil {
		dpt7Run(t, "ssh-keygen", "-t", "ed25519", "-N", "", "-f", keyPath, "-C", "naslo-dpt7-vm")
	}
	if err := exec.Command("id", "-u", dpt7User).Run(); err != nil {
		dpt7Run(t, "useradd", "-m", "-s", "/usr/sbin/nologin", dpt7User)
	}
	pw := exec.Command("chpasswd")
	pw.Stdin = strings.NewReader(dpt7User + ":" + dpt7Password + "\n")
	if out, err := pw.CombinedOutput(); err != nil {
		t.Fatalf("chpasswd: %v: %s", err, strings.TrimSpace(string(out)))
	}

	dpt7Run(t, "mkdir", "-p", dpt7DataRoot+"/src/nested", dpt7DataRoot+"/dst", dpt7DataRoot+"/nosubdst")
	if err := os.WriteFile(dpt7DataRoot+"/src/a.txt", []byte("alpha-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dpt7DataRoot+"/src/nested/b.txt", []byte("beta-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	dpt7Run(t, "chown", "-R", dpt7User, dpt7DataRoot)

	out := dpt7Run(t, "ssh-keygen", "-lf", keyPath+".pub")
	for _, f := range strings.Fields(out) {
		if strings.HasPrefix(f, "SHA256:") {
			p.fingerprint = f
		}
	}
	if p.fingerprint == "" {
		t.Fatalf("no SHA256 fingerprint in ssh-keygen output: %s", out)
	}

	// 端口先定死再写配置(freePort 领后即还;先领后拼,避免漂移)。
	p.fullPort = dpt7FreePort(t)
	p.nosubPort = dpt7FreePort(t)
	fullCfg := fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
HostKey %s
PasswordAuthentication yes
KbdInteractiveAuthentication no
PubkeyAuthentication no
PermitRootLogin no
UsePAM no
AllowTcpForwarding no
X11Forwarding no
Subsystem sftp internal-sftp
PidFile %s
LogLevel VERBOSE
`, p.fullPort, keyPath, filepath.Join(dpt7PeerDir, "sshd-full.pid"))
	nosubCfg := fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
HostKey %s
PasswordAuthentication yes
KbdInteractiveAuthentication no
PubkeyAuthentication no
PermitRootLogin no
UsePAM no
AllowTcpForwarding no
X11Forwarding no
PidFile %s
LogLevel VERBOSE
`, p.nosubPort, keyPath, filepath.Join(dpt7PeerDir, "sshd-nosub.pid"))
	if err := os.WriteFile(filepath.Join(dpt7PeerDir, "sshd-full.conf"), []byte(fullCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dpt7PeerDir, "sshd-nosub.conf"), []byte(nosubCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// 对端进程与宿主钥就地清场;数据树与专用账号留给场景脚本的宿主侧
		// 终检(find/sha256sum)与收尾清场——双通道观察需要盘面还在。
		if p.junkLn != nil {
			_ = p.junkLn.Close()
		}
		_ = exec.Command("pkill", "-f", "dpt7-pee[r]/sshd").Run()
		_ = os.RemoveAll(dpt7PeerDir)
	})
	dpt7Run(t, "/usr/sbin/sshd", "-f", filepath.Join(dpt7PeerDir, "sshd-full.conf"),
		"-E", filepath.Join(dpt7PeerDir, "sshd-full.log"))
	dpt7Run(t, "/usr/sbin/sshd", "-f", filepath.Join(dpt7PeerDir, "sshd-nosub.conf"),
		"-E", filepath.Join(dpt7PeerDir, "sshd-nosub.log"))
	dpt7WaitBanner(t, p.fullPort)
	dpt7WaitBanner(t, p.nosubPort)

	// 非 SSH banner 监听(协议类缺席的实机;竖切的 busybox nc 在 VM 的
	// 同构替换:进程内 Go listener)。
	junk, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("junk listener: %v", err)
	}
	p.junkLn = junk
	p.junkPort = junk.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			conn, err := junk.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				_, _ = io.Copy(io.Discard, c)
				_ = c.Close()
			}(conn)
		}
	}()

	t.Logf("[dpt7/peer] ok: real sshd peer ready: full=%d (internal-sftp) nosub=%d junk=%d fingerprint=%s user=%s root=%s",
		p.fullPort, p.nosubPort, p.junkPort, p.fingerprint, dpt7User, dpt7DataRoot)
	return p
}

// dpt7CapsView 是能力查询应答的投影(逐字段,与 api 同形)。
type dpt7CapsView struct {
	UID     string `json:"uid"`
	Verdict string `json:"verdict"`
	Caps    *struct {
		Enumeration         bool `json:"enumeration"`
		FencedWrite         bool `json:"fencedWrite"`
		ContentIdentity     bool `json:"contentIdentity"`
		ConditionalDeletion bool `json:"conditionalDeletion"`
	} `json:"capabilities"`
	ModeGates []struct {
		Mode    string `json:"mode"`
		Enabled bool   `json:"enabled"`
		Reason  string `json:"reason"`
	} `json:"modeGates"`
	Detail string `json:"detail"`
}

// dpt7NodeSHA 经 sha256sum 独立读盘面(不走 transport 自己的眼)。
func dpt7NodeSHA(t *testing.T, path string) string {
	t.Helper()
	out := dpt7Run(t, "sha256sum", path)
	fields := strings.Fields(out)
	if len(fields) == 0 {
		t.Fatalf("sha256sum %s: empty output", path)
	}
	return fields[0]
}

// dpt7FileCount 经 find 独立数盘面文件。
func dpt7FileCount(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("find", dir, "-type", "f").CombinedOutput()
	if err != nil {
		t.Fatalf("find %s: %v: %s", dir, err, strings.TrimSpace(string(out)))
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return 0
	}
	return len(strings.Split(s, "\n"))
}

// dpt7ExpectSHA 独立观察断言:盘面字节必须是种子内容(写后必观察)。
func dpt7ExpectSHA(t *testing.T, path, content string) {
	t.Helper()
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	got := dpt7NodeSHA(t, path)
	if got != want {
		t.Fatalf("independent observation of %s: got sha256:%s want sha256:%s", path, got, want)
	}
	t.Logf("[dpt7/obs] ok: %s = sha256:%s… (find/sha256sum, independent of the transport)", path, want[:16])
}

// dpt7RunSyncWithRetry 只重试 typed SERVER_BUSY(共享写面瞬态;与竖切
// 同纪律),其余错误原样 Fatal。
func dpt7RunSyncWithRetry(t *testing.T, eng *domainsync.Engine, jobUID string) domainsync.RunResult {
	t.Helper()
	var res domainsync.RunResult
	for i := 0; i < 5; i++ {
		r, err := eng.RunSync(context.Background(), jobUID)
		if err == nil || !errs.Is(err, errs.CodeServerBusy) {
			if err != nil {
				t.Fatalf("run %s: %v", jobUID, err)
			}
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("run %s kept answering SERVER_BUSY", jobUID)
	return res
}

// ---------------------------------------------------------------------------
// naslo-j5u7 助手:部分枚举不推删除(§8.2 矩阵末行)的实机腿
// ---------------------------------------------------------------------------

// j5u7ExpectFileDigest 独立观察断言的大文件变体:期望摘要不是复述
// transport 的答案,而是 anchor 写入时同趟算出的字节事实;盘面经节点
// 本机 sha256sum 复核。
func j5u7ExpectFileDigest(t *testing.T, path, wantHex string) {
	t.Helper()
	out := dpt7Run(t, "sha256sum", path)
	fields := strings.Fields(out)
	if len(fields) == 0 || fields[0] != wantHex {
		t.Fatalf("independent observation of %s: got %v, want sha256:%s", path, fields, wantHex)
	}
	t.Logf("[j5u7/obs] ok: %s = sha256:%s… (sha256sum, independent of the transport)", path, wantHex[:16])
}

// j5u7WriteAnchor 写腿 H 的 64MiB anchor(16 字节 pattern 的整重复;
// 宿主侧终检用同一公式对前 4KiB 独立复算)。分块写(1MiB/块)不整块
// 驻留内存(节点 1G),返回写入时同趟计算的内容摘要。
func j5u7WriteAnchor(t *testing.T, path string) string {
	t.Helper()
	const (
		unit  = "naslo-j5u7anchor" // 16 字节;64MiB 是它的整倍数
		total = 64 << 20
	)
	block := bytes.Repeat([]byte(unit), 1<<16) // 1MiB
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	hasher := sha256.New()
	var written int64
	for written < total {
		n, werr := f.Write(block)
		if werr != nil {
			_ = f.Close()
			t.Fatalf("write anchor: %v", werr)
		}
		_, _ = hasher.Write(block[:n])
		written += int64(n)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

// j5u7ArmVanishWatch 构造「扫描窗内消失」的确定性窗口(不是概率竞速):
// 对 dir 挂 inotify IN_OPEN,在独立 goroutine 里等名为 anchorName 的
// open 事件,此刻删除 victim 并把结果送进 done。
//
// 为什么那一刻是确定性窗口:walkScope 对每个目录先收全 readdir 名字、
// 排序,再逐文件 open+read+close 计摘要。anchorName 排序最先、victim
// 排序最后;收到 anchor 的 open 事件 ⇔ readdir 已观察到 victim 的名字
// 且扫描正在读 anchor(64MiB / 32KiB READ = 2048 个往返,秒级),此刻
// 本地 unlink 只需微秒——领先四个数量级。若把事件挂早了(readdir 之前
// 删除),victim 根本不进扫描,vanish 无从发生;挂这里是唯一正确的
// 时刻。opendir(watched 目录自身)的事件 name 为空,按名字过滤天然
// 排除(能力预检的 opendir/readdir 只读,不产文件 open 事件)。
func j5u7ArmVanishWatch(dir, anchorName, victim string, done chan<- error) {
	fd, err := syscall.InotifyInit1(0)
	if err != nil {
		done <- fmt.Errorf("inotify init: %w", err)
		return
	}
	defer func() { _ = syscall.Close(fd) }()
	if _, err := syscall.InotifyAddWatch(fd, dir, syscall.IN_OPEN); err != nil {
		done <- fmt.Errorf("inotify add watch %s: %w", dir, err)
		return
	}
	buf := make([]byte, 64<<10)
	for {
		n, rerr := syscall.Read(fd, buf)
		if rerr != nil {
			done <- fmt.Errorf("inotify read: %w", rerr)
			return
		}
		for off := 0; off+syscall.SizeofInotifyEvent <= n; {
			mask := binary.LittleEndian.Uint32(buf[off+4:])
			nameLen := int(binary.LittleEndian.Uint32(buf[off+12:]))
			start := off + syscall.SizeofInotifyEvent
			end := start + nameLen
			if end > n {
				break
			}
			name := strings.TrimRight(string(buf[start:end]), "\x00")
			if mask&syscall.IN_OPEN != 0 && name == anchorName {
				done <- os.Remove(victim)
				return
			}
			off = end
		}
	}
}

// TestSyncSFTPVMVerticalLegs 是 VM 实机回归主体(A/B/C/D/E/F 六组腿)。
func TestSyncSFTPVMVerticalLegs(t *testing.T) {
	if testing.Short() {
		t.Skip("the VM legs boot real processes; skipped in -short")
	}
	peer := dpt7StartPeer(t)
	ctx := context.Background()

	dir := t.TempDir()
	asm := dpt7AssembleAt(t, dir)
	cookies := coreWizard(t, asm)
	post := func(path, body string) *httptest.ResponseRecorder {
		return doCore(t, asm.Handler, http.MethodPost, path, body, cookies)
	}
	get := func(path string) *httptest.ResponseRecorder {
		return doCore(t, asm.Handler, http.MethodGet, path, "", cookies)
	}

	badFP := "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	badPinned := strings.TrimSuffix(badFP, "=")

	// ── 腿 A:登记与密封 ──────────────────────────────────────────────
	dpt7Register := func(name string, port int, fp, root, password string) string {
		body := fmt.Sprintf(`{"name":%q,"host":"127.0.0.1","port":%d,"username":%q,`+
			`"authMethod":"PASSWORD","password":%q,"hostKeyFingerprint":%q,"root":%q}`,
			name, port, dpt7User, password, fp, root)
		rec := post("/api/v1/sync/endpoints", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("[dpt7/A1] register %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.UID, "sep-") {
			t.Fatalf("[dpt7/A1] register %s uid: %s (%v)", name, rec.Body.String(), err)
		}
		if strings.Contains(rec.Body.String(), password) || strings.Contains(rec.Body.String(), "credentialRef") {
			t.Fatalf("[dpt7/A1] registration response must never carry material or its ref: %s", rec.Body.String())
		}
		return out.UID
	}
	srcUID := dpt7Register("vm-src", peer.fullPort, peer.fingerprint, dpt7DataRoot+"/src", dpt7Password)
	dstUID := dpt7Register("vm-dst", peer.fullPort, peer.fingerprint, dpt7DataRoot+"/dst", dpt7Password)
	nosubUID := dpt7Register("vm-nosub", peer.nosubPort, peer.fingerprint, dpt7DataRoot+"/nosubdst", dpt7Password)
	junkUID := dpt7Register("vm-junk", peer.junkPort, peer.fingerprint, dpt7DataRoot+"/dst", dpt7Password)
	deadUID := dpt7Register("vm-dead", 1, peer.fingerprint, dpt7DataRoot+"/dst", dpt7Password)
	badkeyUID := dpt7Register("vm-badkey", peer.fullPort, badFP, dpt7DataRoot+"/src", dpt7Password)
	badpassUID := dpt7Register("vm-badpass", peer.fullPort, peer.fingerprint, dpt7DataRoot+"/src", "definitely-wrong-password")
	t.Logf("[dpt7/A1] ok: 7 endpoints registered via the API, responses carry no material: src=%s dst=%s nosub=%s junk=%s dead=%s badkey=%s badpass=%s",
		srcUID, dstUID, nosubUID, junkUID, deadUID, badkeyUID, badpassUID)

	row, ok := dpt7EndpointRow(t, asm, srcUID)
	if !ok {
		t.Fatal("[dpt7/A2] endpoint row absent after registration (写后必观察红)")
	}
	for _, col := range []string{row.name, row.host, row.username, row.authMethod, row.credRef, row.fingerprint, row.root} {
		if strings.Contains(col, dpt7Password) {
			t.Fatalf("[dpt7/A2] plaintext leaked into sync_endpoints column %q", col)
		}
	}
	if !strings.HasPrefix(row.credRef, "sec-") {
		t.Fatalf("[dpt7/A2] row must carry a sealed reference, got %q", row.credRef)
	}
	if row.fingerprint != peer.fingerprint {
		t.Fatalf("[dpt7/A2] pinned fingerprint must be stored verbatim, got %q want %q", row.fingerprint, peer.fingerprint)
	}
	t.Log("[dpt7/A2] ok: row carries connection facts + sealed ref only; plaintext canary clean; fingerprint verbatim")

	var envelope []byte
	var purpose string
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT envelope, purpose FROM secret_blobs WHERE secret_uid = ?`, row.credRef).
			Scan(&envelope, &purpose)
	}); err != nil {
		t.Fatalf("[dpt7/A3] sealed blob for %s: %v", row.credRef, err)
	}
	if purpose != "sync/sftp/credential" {
		t.Fatalf("[dpt7/A3] sealed purpose = %q, want sync/sftp/credential", purpose)
	}
	if len(envelope) == 0 || strings.Contains(string(envelope), dpt7Password) {
		t.Fatal("[dpt7/A3] sealed envelope must be present and must not carry plaintext")
	}
	t.Log("[dpt7/A3] ok: secret_blobs envelope present with purpose sync/sftp/credential, no plaintext")

	rec := get("/api/v1/sync/endpoints")
	if rec.Code != http.StatusOK {
		t.Fatalf("[dpt7/A4] list: %d %s", rec.Code, rec.Body.String())
	}
	for _, uid := range []string{srcUID, dstUID, nosubUID, badpassUID} {
		if !strings.Contains(rec.Body.String(), uid) {
			t.Fatalf("[dpt7/A4] list must carry %s: %s", uid, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), dpt7Password) {
		t.Fatal("[dpt7/A4] list projection must never carry material")
	}
	t.Log("[dpt7/A4] ok: list projection carries rows, no material")

	// ── 腿 B:能力门控矩阵如实呈现(经 API,判定单一权威在域)──────────
	capsFor := func(uid string) dpt7CapsView {
		rec := get("/api/v1/sync/endpoints/" + uid + "/capabilities")
		if rec.Code != http.StatusOK {
			t.Fatalf("[dpt7/B] capabilities %s: %d %s", uid, rec.Code, rec.Body.String())
		}
		var v dpt7CapsView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("[dpt7/B] parse capabilities %s: %v (%s)", uid, err, rec.Body.String())
		}
		return v
	}
	caps := capsFor(srcUID)
	if caps.Verdict != "CAPABILITIES_PROVEN" || caps.Caps == nil ||
		!caps.Caps.Enumeration || !caps.Caps.FencedWrite ||
		!caps.Caps.ContentIdentity || !caps.Caps.ConditionalDeletion {
		t.Fatalf("[dpt7/B1] real sshd must prove full capabilities: %+v", caps)
	}
	if len(caps.ModeGates) != 3 {
		t.Fatalf("[dpt7/B1] mode matrix must project all three modes: %+v", caps.ModeGates)
	}
	wantModes := map[string]bool{"": true, "MIRROR_UPDATE": true, "MIRROR_MIRROR": true}
	for _, g := range caps.ModeGates {
		if !wantModes[g.Mode] || !g.Enabled {
			t.Fatalf("[dpt7/B1] fully capable endpoint must enable mode %q (gates %+v)", g.Mode, caps.ModeGates)
		}
	}
	t.Logf("[dpt7/B1] ok: CAPABILITIES_PROVEN with 4 real-protocol axes and all three mode gates enabled (%+v)", caps.ModeGates)

	for _, tc := range []struct {
		uid, label, want string
	}{
		{nosubUID, "B2 no-subsystem sshd", "ENDPOINT_CAPABILITY_UNSUPPORTED"},
		{junkUID, "B3 non-SSH banner", "ENDPOINT_CAPABILITY_UNSUPPORTED"},
		{deadUID, "B4 closed port", "ENDPOINT_UNAVAILABLE"},
		{badkeyUID, "B5 wrong pinned fingerprint", "ENDPOINT_UNAVAILABLE"},
		{badpassUID, "B6 wrong password", "ENDPOINT_UNAVAILABLE"},
	} {
		v := capsFor(tc.uid)
		if v.Verdict != tc.want {
			t.Fatalf("[dpt7/%s] verdict = %q, want %q (detail %q)", tc.label, v.Verdict, tc.want, v.Detail)
		}
		t.Logf("[dpt7/%s] ok: verdict %s (detail %.90s)", tc.label, v.Verdict, v.Detail)
	}
	if v := capsFor(deadUID); !strings.Contains(v.Detail, "dial tcp") {
		t.Fatalf("[dpt7/B4] unavailable detail must show the real dial (sealed credential opened), got %q", v.Detail)
	}
	if v := capsFor(badkeyUID); !strings.Contains(v.Detail, "SFTP_HOST_KEY_MISMATCH") {
		t.Fatalf("[dpt7/B5] mismatch must surface the typed reason, got %q", v.Detail)
	}
	if r2, ok2 := dpt7EndpointRow(t, asm, badkeyUID); !ok2 || r2.fingerprint != badPinned {
		t.Fatalf("[dpt7/B5] pinned fingerprint must never be rewritten by a refused connection: %+v", r2)
	}
	t.Log("[dpt7/B5] ok: refused connection left the pinned fingerprint untouched in the row")

	// ── 腿 C:传输真走(生产 leg:registry+sealer+engine 全生产件)─────
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("[dpt7/C1] load master key: %v", err)
	}
	buildLeg := func(a *Assembly) (*syncTransportLeg, *domainsync.Engine) {
		rows, err := domainsync.NewEndpointStore(a.db).ListEndpoints(ctx)
		if err != nil {
			t.Fatalf("[dpt7/C1] load registry rows: %v", err)
		}
		// scratch 读窗暂存根(naslo-ty9o 装配注入;SCRATCH_NOT_WIRED
		// fail-closed):与生产装配同源——数据目录下的 ScratchDirName,
		// newAssembly 已按同一路径创建。
		leg := syncTransportLeg{reg: newSyncEndpointRegistry(rows), sealer: syncSealer{db: a.db, mk: mk},
			scratch: filepath.Join(dir, ScratchDirName)}
		eng := domainsync.NewEngine(domainsync.EngineDeps{DB: a.db, Transport: leg})
		return &leg, eng
	}
	// buildLeg 返回 (leg, engine);leg 需要留作探针时用双返回值接收。
	_, eng := buildLeg(asm)
	t.Log("[dpt7/C1] ok: production leg rebuilt with the wiring.go recipe (registry snapshot + sealer + engine)")

	dpt7CreateJob := func(src, dst, mode, deletePolicy string) string {
		// 镜像模式没有冲突面(域准入:mirror profile 的 conflictPolicy 必须
		// 为空);legacy profile 才携 FAIL。
		var body string
		if mode == "" {
			body = fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
				`"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":%q,"filterRevision":1`,
				src, dst, deletePolicy)
		} else {
			body = fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
				`"direction":"ONE_WAY","mode":%q,"deletePolicy":%q,"filterRevision":1`,
				src, dst, mode, deletePolicy)
		}
		body += "}"
		rec := post("/api/v1/sync/jobs", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("[dpt7/C2] create job: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.UID == "" {
			t.Fatalf("[dpt7/C2] parse job: %s (%v)", rec.Body.String(), err)
		}
		return out.UID
	}
	jobUID := dpt7CreateJob(srcUID, dstUID, "", "KEEP_REMOTE")
	t.Logf("[dpt7/C2] ok: job created via the API: %s (src=%s dst=%s ONE_WAY/FAIL/KEEP_REMOTE)", jobUID, srcUID, dstUID)

	res := dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunCompleted || res.Coverage.Created != 2 {
		t.Fatalf("[dpt7/C3] first run must complete with 2 creates: %+v (%s)", res, res.BlockedReason)
	}
	t.Logf("[dpt7/C3] ok: full sync COMPLETED created=%d updated=%d (real sshd, sealed credential opened per call)",
		res.Coverage.Created, res.Coverage.Updated)
	dpt7ExpectSHA(t, dpt7DataRoot+"/dst/a.txt", "alpha-bytes")
	dpt7ExpectSHA(t, dpt7DataRoot+"/dst/nested/b.txt", "beta-bytes")
	t.Log("[dpt7/C4] ok: independent observation sees both propagated objects at their real bytes")

	res = dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunCompleted || res.Coverage.Created != 0 || res.Coverage.Updated != 0 {
		t.Fatalf("[dpt7/C5] idempotent rerun must not rewrite: %+v", res.Coverage)
	}
	t.Log("[dpt7/C5] ok: idempotent rerun COMPLETED with zero rewrites (content-identity baseline)")

	if err := os.WriteFile(dpt7DataRoot+"/src/a.txt", []byte("alpha-bytes-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunCompleted || res.Coverage.Updated != 1 {
		t.Fatalf("[dpt7/C6] drift run must conditionally replace once: %+v", res.Coverage)
	}
	dpt7ExpectSHA(t, dpt7DataRoot+"/dst/a.txt", "alpha-bytes-v2")
	t.Log("[dpt7/C6] ok: source drift conditionally replaced once; new bytes observed on disk")

	// 镜像腿用专属 source/destination 树(src2→dst2):镜像传播不得扰动
	// 主任务的源树与基线——否则 D3/F6 的主任务重跑会因基线分歧 CONFLICTED
	//(165601 轮逐字在案),镜像腿的可判定性靠专属树保住。
	dpt7Run(t, "mkdir", "-p", dpt7DataRoot+"/src2", dpt7DataRoot+"/dst2")
	dpt7Run(t, "chown", "-R", dpt7User, dpt7DataRoot)
	if err := os.WriteFile(dpt7DataRoot+"/src2/m1.txt", []byte("mirror-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dpt7DataRoot+"/dst2/orphan.txt", []byte("orphan-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	dpt7Run(t, "chown", dpt7User, dpt7DataRoot+"/src2/m1.txt", dpt7DataRoot+"/dst2/orphan.txt")
	src2UID := dpt7Register("vm-src2", peer.fullPort, peer.fingerprint, dpt7DataRoot+"/src2", dpt7Password)
	dst2UID := dpt7Register("vm-dst2", peer.fullPort, peer.fingerprint, dpt7DataRoot+"/dst2", dpt7Password)
	// 登记即换快照(生产 API 登记面对装配内注册表做的事);测试侧 leg 持有
	// 的注册表是 C1 时刻的快照,缺席端点在 transport 侧 typed 拒绝(fail-
	// closed)——镜像腿之前必须重拍快照(170241 轮 ENDPOINT_UNAVAILABLE
	// 迷障的根因)。
	var mleg *syncTransportLeg
	mleg, eng = buildLeg(asm)
	probeSrc2, perr := mleg.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: src2UID})
	if perr != nil {
		t.Fatalf("[dpt7/C7] probe src2 right after registration: %v", perr)
	}
	if !probeSrc2.Enumeration {
		t.Fatalf("[dpt7/C7] src2 must enumerate right after registration: %+v", probeSrc2)
	}
	mmJob := dpt7CreateJob(src2UID, dst2UID, "MIRROR_MIRROR", "MIRROR")
	rec = post("/api/v1/sync/jobs/"+mmJob+"/authorize-deletion", "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("[dpt7/C7] authorize deletion: %d %s", rec.Code, rec.Body.String())
	}
	mmRes := dpt7RunSyncWithRetry(t, eng, mmJob)
	if mmRes.State != domainsync.RunCompleted || mmRes.Coverage.Created != 1 ||
		mmRes.Coverage.DeletionsPlanned != 1 || mmRes.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("[dpt7/C7] mirror run must create the source object and execute exactly the orphan deletion: %+v", mmRes)
	}
	if _, serr := os.Stat(dpt7DataRoot + "/dst2/orphan.txt"); serr == nil {
		t.Fatal("[dpt7/C7] orphan must be gone at independent observation")
	}
	dpt7ExpectSHA(t, dpt7DataRoot+"/dst2/m1.txt", "mirror-bytes")
	t.Log("[dpt7/C7] ok: MIRROR_MIRROR authorized via the API, deletion propagated on a dedicated tree (orphan gone, m1.txt propagated)")

	// G: dedicated real SFTP trees, explicit TWO_WAY baseline and two-sided edits.
	gsrc, gdst := dpt7DataRoot+"/conflict-src", dpt7DataRoot+"/conflict-dst"
	dpt7Run(t, "mkdir", "-p", gsrc, gdst)
	writeConflict := func(root, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte(content), 0o644); err != nil { t.Fatal(err) }
		dpt7Run(t, "chown", "-R", dpt7User, root)
	}
	writeConflict(gsrc, "baseline")
	writeConflict(gdst, "baseline")
	gs := dpt7Register("conflict-src", peer.fullPort, peer.fingerprint, gsrc, dpt7Password)
	gd := dpt7Register("conflict-dst", peer.fullPort, peer.fingerprint, gdst, dpt7Password)
	_, geng := buildLeg(asm)
	grec := post("/api/v1/sync/jobs", fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},"direction":"TWO_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","filterRevision":1}`, gs, gd))
	if grec.Code != http.StatusCreated { t.Fatalf("[dpt7/G1] create TWO_WAY: %d %s", grec.Code, grec.Body.String()) }
	var gjob struct { UID string `json:"uid"` }
	if err := json.Unmarshal(grec.Body.Bytes(), &gjob); err != nil || gjob.UID == "" { t.Fatalf("job: %s %v", grec.Body.String(), err) }
	if rb, err := geng.Rebaseline(ctx, gjob.UID); err != nil || rb.Accepted != 1 { t.Fatalf("[dpt7/G1] baseline: %+v %v", rb, err) }
	writeConflict(gsrc, "source-edit")
	writeConflict(gdst, "dest-edit")
	if gr := dpt7RunSyncWithRetry(t, geng, gjob.UID); gr.State != domainsync.RunConflicted || gr.Coverage.Conflicts != 1 { t.Fatalf("[dpt7/G1] two-sided edits: %+v", gr) }
	views, err := geng.ListConflicts(ctx, gjob.UID)
	if err != nil || len(views) != 1 { t.Fatalf("[dpt7/G1] conflicts: %+v %v", views, err) }
	selectionFor := func(v domainsync.ConflictView) domainsync.ResolveInput {
		return domainsync.ResolveInput{Selections: []domainsync.ConflictSelection{{ConflictUID:v.UID, Decision:domainsync.ResolutionKeepBoth, SourceVersion:v.Source["version"], SourceDigest:v.Source["digest"], DestVersion:v.Dest["version"], DestDigest:v.Dest["digest"]}}}
	}
	stalePlan := selectionFor(views[0])
	writeConflict(gdst, "late-destination-edit")
	if _, err := geng.ResolveConflicts(ctx,gjob.UID,stalePlan,domainsync.ResolveSubmit{Principal:"vm-conflict",IdempotencyKey:"vm-drift"}); !errs.Is(err,errs.CodeVersionConflict) { t.Fatalf("[dpt7/G2] drift refusal: %v",err) }
	dpt7ExpectSHA(t,filepath.Join(gdst,"keep.txt"),"late-destination-edit")
	if count := dpt7FileCount(t,gdst); count != 1 { t.Fatalf("[dpt7/G2] drift published objects: %d",count) }
	remaining, err := geng.ListConflicts(ctx,gjob.UID)
	if err != nil || len(remaining)!=1 { t.Fatalf("[dpt7/G2] refused conflict must remain OPEN: %+v %v",remaining,err) }
	t.Log("[dpt7/G2] ok: real SFTP destination drift refuses stale plan; zero publication and conflict stays OPEN")
	// A fresh run records the changed endpoint facts before a newly approved plan.
	if gr := dpt7RunSyncWithRetry(t,geng,gjob.UID); gr.State != domainsync.RunConflicted { t.Fatalf("fresh conflict: %+v",gr) }
	views, err = geng.ListConflicts(ctx,gjob.UID)
	if err != nil || len(views)!=1 { t.Fatalf("fresh views: %+v %v",views,err) }
	keepPlan := selectionFor(views[0])
	keepSubmit := domainsync.ResolveSubmit{Principal:"vm-conflict",IdempotencyKey:"vm-keep-both"}
	// Inject only settlement failure: transport still publishes through the real
	// sshd endpoint. This leaves an unknown external effect for boot observation.
	if err := asm.db.Mutate(ctx,func(tx *sql.Tx) error {
		_, err := tx.Exec(`CREATE TRIGGER vm_fail_conflict_settlement BEFORE INSERT ON audit_events
		WHEN NEW.action = 'sync.conflict.resolve' AND json_extract(NEW.details_json, '$.phase') = 'completed'
		BEGIN SELECT RAISE(ABORT, 'VM injected settlement failure'); END`)
		return err
	}); err != nil { t.Fatal(err) }
	if _, err := geng.ResolveConflicts(ctx,gjob.UID,keepPlan,keepSubmit); err == nil { t.Fatal("[dpt7/G3] settlement injection did not fail") }
	objects, err := filepath.Glob(filepath.Join(gdst,"*.conflict-*"))
	if err != nil || len(objects)!=1 { t.Fatalf("[dpt7/G3] real publication absent: %v %v",objects,err) }
	conflictName := filepath.Base(objects[0])
	dpt7ExpectSHA(t,filepath.Join(gsrc,"keep.txt"),"source-edit")
	dpt7ExpectSHA(t,filepath.Join(gdst,"keep.txt"),"late-destination-edit")
	dpt7ExpectSHA(t,filepath.Join(gdst,conflictName),"source-edit")
	beforeReplay := dpt7Run(t,"find",gdst,"-type","f","-printf","%P %i %s %T@\n")
	remaining, err = geng.ListConflicts(ctx,gjob.UID)
	if err != nil || len(remaining)!=1 { t.Fatalf("[dpt7/G3] failed settlement must retain OPEN: %+v %v",remaining,err) }
	t.Log("[dpt7/G3] ok: true SFTP KEEP_BOTH published source sibling, originals preserved; settlement failure retains OPEN for recovery")

	// ── 腿 D:重启重开封(库是权威;密封引用跨重启重新开封)─────────────
	if err := asm.Close(); err != nil {
		t.Fatalf("[dpt7/D1] close assembly: %v", err)
	}
	asm2 := dpt7AssembleAt(t, dir)
	// 写面闭包重绑:post/dpt7CreateJob 捕获 asm1 的 Handler,装配已 Close
	//(库连接池关闭)——此后所有 API 写腿(E 腿建任务)必须走 asm2 的
	// Handler(170917 轮 500 database-is-closed 逐字在案)。会话 cookie 是
	// 控制库事实,跨重启有效,无需重取。
	post = func(path, body string) *httptest.ResponseRecorder {
		return doCore(t, asm2.Handler, http.MethodPost, path, body, cookies)
	}
	rec = doCore(t, asm2.Handler, http.MethodGet, "/api/v1/sync/endpoints", "", cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), srcUID) {
		t.Fatalf("[dpt7/D1] list after restart: %d %s", rec.Code, rec.Body.String())
	}
	t.Log("[dpt7/D1] ok: rows survive the restart (the database is the authority); session valid across restart")
	v := capsFor2(t, asm2, cookies, deadUID)
	if v.Verdict != "ENDPOINT_UNAVAILABLE" || !strings.Contains(v.Detail, "dial tcp") {
		t.Fatalf("[dpt7/D2] post-restart probe must re-open the sealed credential and reach the real dial: %+v", v)
	}
	t.Log("[dpt7/D2] ok: capability query after restart re-opened the sealed credential (detail carries the real dial)")
	_, eng = buildLeg(asm2)
	res = dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunCompleted || res.Coverage.Created != 0 || res.Coverage.Updated != 0 {
		t.Fatalf("[dpt7/D3] rerun after restart must complete with zero rewrites: %+v", res.Coverage)
	}
	t.Log("[dpt7/D3] ok: transfer healthy after restart through the rebuilt production leg")

	_, restartedConflictEngine := buildLeg(asm2)
	if _, err := asm2.runner.Reconcile(ctx); err != nil { t.Fatalf("[dpt7/G4] production boot sweep: %v",err) }
	var interrupted int
	if err := asm2.db.Read(ctx,func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,`SELECT count(*) FROM operations WHERE kind='sync.conflict.resolve' AND target=? AND state='interrupted'`,gjob.UID).Scan(&interrupted)
	}); err != nil || interrupted != 1 { t.Fatalf("[dpt7/G4] boot must seal unknown operation interrupted: %d %v",interrupted,err) }
	if err := asm2.db.Mutate(ctx,func(tx *sql.Tx) error { _, err := tx.Exec(`DROP TRIGGER vm_fail_conflict_settlement`); return err }); err != nil { t.Fatal(err) }
	replayed, err := restartedConflictEngine.ResolveConflicts(ctx,gjob.UID,keepPlan,keepSubmit)
	if err != nil || len(replayed.Applied)!=1 || replayed.Applied[0].Outcome!=domainsync.OutcomeResolved || replayed.Applied[0].ConflictObject!=conflictName { t.Fatalf("[dpt7/G4] recover after assembly restart: %+v %v",replayed,err) }
	again, err := restartedConflictEngine.ResolveConflicts(ctx,gjob.UID,keepPlan,keepSubmit)
	if err != nil || len(again.Applied)!=1 || again.Applied[0]!=replayed.Applied[0] { t.Fatalf("[dpt7/G4] settled result replay: %+v %v",again,err) }
	if after := dpt7Run(t,"find",gdst,"-type","f","-printf","%P %i %s %T@\n"); after != beforeReplay { t.Fatalf("[dpt7/G4] replay changed disk objects: before=%s after=%s",beforeReplay,after) }
	dpt7ExpectSHA(t,filepath.Join(gdst,conflictName),"source-edit")
	changed := keepPlan
	changed.Selections = append([]domainsync.ConflictSelection(nil),keepPlan.Selections...)
	changed.Selections[0].Decision = domainsync.ResolutionKeepRemote
	if _, err := restartedConflictEngine.ResolveConflicts(ctx,gjob.UID,changed,keepSubmit); !errs.Is(err,errs.CodeIdempotencyKeyReused) { t.Fatalf("[dpt7/G4] changed request reused key: %v",err) }
	t.Log("[dpt7/G4] ok: boot seals interrupted; fresh SFTP observation recovers KEEP_BOTH with unchanged inode/mtime/size; settled replay and changed-request refusal proven")

	// ── 腿 E:引擎门控不降级硬跑(扫描之前 BLOCKED,远端零写入)─────────
	gateJob := dpt7CreateJob(srcUID, nosubUID, "", "KEEP_REMOTE")
	before := dpt7FileCount(t, dpt7DataRoot+"/nosubdst")
	gateRes := dpt7RunSyncWithRetry(t, eng, gateJob)
	if gateRes.State != domainsync.RunBlocked ||
		gateRes.BlockedReason != domainsync.BlockedCapabilityEndpointUnsupported {
		t.Fatalf("[dpt7/E1] gate run must be BLOCKED(%s), got %+v", domainsync.BlockedCapabilityEndpointUnsupported, gateRes)
	}
	if after := dpt7FileCount(t, dpt7DataRoot+"/nosubdst"); after != before {
		t.Fatalf("[dpt7/E1] capability-blocked run must not touch the endpoint: %d -> %d files", before, after)
	}
	t.Logf("[dpt7/E1] ok: unsupported-endpoint run BLOCKED(%s) before any scan; remote file count unchanged at %d",
		gateRes.BlockedReason, before)
	deadJob := dpt7CreateJob(srcUID, deadUID, "", "KEEP_REMOTE")
	deadRes := dpt7RunSyncWithRetry(t, eng, deadJob)
	if deadRes.State != domainsync.RunBlocked || deadRes.BlockedReason != domainsync.BlockedEndpointUnavailable {
		t.Fatalf("[dpt7/E2] dead-endpoint run must be BLOCKED(%s), got %+v", domainsync.BlockedEndpointUnavailable, deadRes)
	}
	t.Logf("[dpt7/E2] ok: unreachable-endpoint run BLOCKED(%s) — transient fact, not a capability verdict", deadRes.BlockedReason)

	// ── 腿 F:断连/重连语义(瞬态与确定性失败分离;端点恢复可复跑)─────
	dpt7StopSSHD(t, filepath.Join(dpt7PeerDir, "sshd-full.pid"), peer.fullPort)
	t.Log("[dpt7/F1] ok: full-capability sshd peer stopped (port observed refusing)")
	v = capsFor2(t, asm2, cookies, srcUID)
	if v.Verdict != "ENDPOINT_UNAVAILABLE" || !strings.Contains(v.Detail, "dial tcp") {
		t.Fatalf("[dpt7/F2] disconnected endpoint must answer transient UNAVAILABLE with the real dial, got %+v", v)
	}
	t.Log("[dpt7/F2] ok: disconnected endpoint answers ENDPOINT_UNAVAILABLE (transient; no capability verdict)")
	res = dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunBlocked || res.BlockedReason != domainsync.BlockedEndpointUnavailable {
		t.Fatalf("[dpt7/F3] run against a disconnected endpoint must BLOCK(%s), got %+v",
			domainsync.BlockedEndpointUnavailable, res)
	}
	t.Log("[dpt7/F3] ok: run against the disconnected endpoint BLOCKED(ENDPOINT_UNAVAILABLE), zero blind retries")
	dpt7Run(t, "/usr/sbin/sshd", "-f", filepath.Join(dpt7PeerDir, "sshd-full.conf"),
		"-E", filepath.Join(dpt7PeerDir, "sshd-full.log"))
	dpt7WaitBanner(t, peer.fullPort)
	t.Log("[dpt7/F4] ok: peer restarted on the same host key (same pinned fingerprint)")
	v = capsFor2(t, asm2, cookies, srcUID)
	if v.Verdict != "CAPABILITIES_PROVEN" || v.Caps == nil || !v.Caps.Enumeration {
		t.Fatalf("[dpt7/F5] recovered endpoint must prove capabilities again: %+v", v)
	}
	t.Log("[dpt7/F5] ok: recovered endpoint answers CAPABILITIES_PROVEN again (fingerprint stable across reconnect)")
	res = dpt7RunSyncWithRetry(t, eng, jobUID)
	if res.State != domainsync.RunCompleted || res.Coverage.Created != 0 || res.Coverage.Updated != 0 {
		t.Fatalf("[dpt7/F6] run after recovery must complete with zero rewrites: %+v", res.Coverage)
	}
	t.Log("[dpt7/F6] ok: endpoint recovery is re-runnable (COMPLETED, zero rewrites)")
	if r3, ok3 := dpt7EndpointRow(t, asm2, srcUID); !ok3 || r3.fingerprint != peer.fingerprint {
		t.Fatalf("[dpt7/F7] the pinned fingerprint must survive disconnect/reconnect untouched: %+v", r3)
	}
	t.Log("[dpt7/F7] ok: pinned fingerprint unchanged through every refused dial and the reconnect")

	t.Log("[dpt7/ALL] ok — registration+sealing, capability matrix, real transfer, restart re-open, engine gates, disconnect/reconnect all pinned on the VM node")
}

// TestSyncSFTPPartialScanVMJ5u7 — naslo-j5u7(naslo-ndr9(b)):部分枚举不推
// 删除的 VM 实机腿(§8.2 矩阵末行「枚举不完整 → 暂停该轮,不把缺失当
// 删除」)。独立测试函数:判词独立归因,不受竖切主函数在途改动的裁决
// 影响;自起对端/自装配,与主函数零状态共享。
//
// 真 sshd 对端的 SFTP 扫描进行中,让一个源对象在「readdir 已观察到它的
// 名字、open 还没轮到它」的窗口里消失(inotify 钉住确定性窗口,见
// j5u7ArmVanishWatch)→ transport 答 Complete=false,引擎翻成 BLOCKED/
// PARTIAL_SCAN(engine.go「不完整枚举永远不是 keep/删除判断的依据」)。
// 已授权的 MIRROR_MIRROR 轮必须零删除:若引擎把部分枚举当完整,src 侧
// victim 的「消失」会被镜像计划当成删除候选并在已授权轮次真删掉 dst 侧
// 副本——H3 断言这绝不发生(盘面字节级独立观察)。H4 恢复轮(同作业同
// 授权,唯一差别是枚举完整性)证明删除传播仍在:H3 的零删除是枚举完整
// 性裁决,不是删除机构被关掉。
func TestSyncSFTPPartialScanVMJ5u7(t *testing.T) {
	if testing.Short() {
		t.Skip("the VM legs boot real processes; skipped in -short")
	}
	peer := dpt7StartPeer(t)
	ctx := context.Background()

	dir := t.TempDir()
	asm := dpt7AssembleAt(t, dir)
	cookies := coreWizard(t, asm)
	post := func(path, body string) *httptest.ResponseRecorder {
		return doCore(t, asm.Handler, http.MethodPost, path, body, cookies)
	}

	const (
		j5u7AnchorName    = "00-anchor"
		j5u7VictimName    = "zz-victim"
		j5u7VictimContent = "victim-bytes-j5u7"
	)
	hsrc, hdst := dpt7DataRoot+"/src3", dpt7DataRoot+"/dst3"
	dpt7Run(t, "mkdir", "-p", hsrc, hdst)
	anchorDigest := j5u7WriteAnchor(t, filepath.Join(hsrc, j5u7AnchorName))
	if err := os.WriteFile(filepath.Join(hsrc, j5u7VictimName), []byte(j5u7VictimContent), 0o644); err != nil {
		t.Fatal(err)
	}
	dpt7Run(t, "chown", "-R", dpt7User, hsrc, hdst)

	// H1:专属树 + 专属作业(经 API 登记/建任务/授权,生产配方重建 leg)。
	register := func(name, root string) string {
		body := fmt.Sprintf(`{"name":%q,"host":"127.0.0.1","port":%d,"username":%q,`+
			`"authMethod":"PASSWORD","password":%q,"hostKeyFingerprint":%q,"root":%q}`,
			name, peer.fullPort, dpt7User, dpt7Password, peer.fingerprint, root)
		rec := post("/api/v1/sync/endpoints", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("[j5u7/H1] register %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.UID, "sep-") {
			t.Fatalf("[j5u7/H1] register %s uid: %s (%v)", name, rec.Body.String(), err)
		}
		return out.UID
	}
	src3UID := register("vm-src3", hsrc)
	dst3UID := register("vm-dst3", hdst)

	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("[j5u7/H1] load master key: %v", err)
	}
	rows, err := domainsync.NewEndpointStore(asm.db).ListEndpoints(ctx)
	if err != nil {
		t.Fatalf("[j5u7/H1] load registry rows: %v", err)
	}
	// scratch 读窗暂存根(naslo-ty9o 装配注入;SCRATCH_NOT_WIRED
	// fail-closed):与生产装配同源——数据目录下的 ScratchDirName。
	leg := syncTransportLeg{reg: newSyncEndpointRegistry(rows), sealer: syncSealer{db: asm.db, mk: mk},
		scratch: filepath.Join(dir, ScratchDirName)}
	eng := domainsync.NewEngine(domainsync.EngineDeps{DB: asm.db, Transport: leg})
	if probe, perr := leg.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: src3UID}); perr != nil || !probe.Enumeration {
		t.Fatalf("[j5u7/H1] src3 must enumerate right after registration: %+v (%v)", probe, perr)
	}

	jobBody := fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
		`"direction":"ONE_WAY","mode":"MIRROR_MIRROR","deletePolicy":"MIRROR","filterRevision":1}`,
		src3UID, dst3UID)
	rec := post("/api/v1/sync/jobs", jobBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("[j5u7/H1] create job: %d %s", rec.Code, rec.Body.String())
	}
	var jobOut struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &jobOut); err != nil || jobOut.UID == "" {
		t.Fatalf("[j5u7/H1] parse job: %s (%v)", rec.Body.String(), err)
	}
	hjob := jobOut.UID
	if recH := post("/api/v1/sync/jobs/"+hjob+"/authorize-deletion", "{}"); recH.Code != http.StatusOK {
		t.Fatalf("[j5u7/H1] authorize deletion: %d %s", recH.Code, recH.Body.String())
	}

	hres := dpt7RunSyncWithRetry(t, eng, hjob)
	if hres.State != domainsync.RunCompleted || hres.Coverage.Created != 2 || hres.Coverage.DeletionsPlanned != 0 {
		t.Fatalf("[j5u7/H1] baseline run must complete with 2 creates and zero deletions: %+v", hres)
	}
	j5u7ExpectFileDigest(t, filepath.Join(hdst, j5u7AnchorName), anchorDigest)
	dpt7ExpectSHA(t, filepath.Join(hdst, j5u7VictimName), j5u7VictimContent)
	t.Logf("[j5u7/H1] ok: dedicated mirror job baselined via real transfer (anchor 64MiB + victim, authorized, nothing to delete yet)")

	// H2:确定性窗口——扫描进行中源对象消失 → BLOCKED(PARTIAL_SCAN)。
	vanish := make(chan error, 1)
	go j5u7ArmVanishWatch(hsrc, j5u7AnchorName, filepath.Join(hsrc, j5u7VictimName), vanish)
	hres = dpt7RunSyncWithRetry(t, eng, hjob)
	select {
	case verr := <-vanish:
		if verr != nil {
			t.Fatalf("[j5u7/H2] deterministic vanish failed: %v", verr)
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("[j5u7/H2] vanish watch never observed the anchor open — the scan never reached hashing?")
	}
	if hres.State != domainsync.RunBlocked || hres.BlockedReason != domainsync.BlockedPartialScan {
		t.Fatalf("[j5u7/H2] a source object vanishing inside the scan window must BLOCK(%s) — partial enumeration is never a judgment basis, got %+v",
			domainsync.BlockedPartialScan, hres)
	}
	if hres.Coverage.Complete || hres.Coverage.DeletionsPlanned != 0 || hres.Coverage.DeletionsExecuted != 0 ||
		hres.Coverage.Created != 0 || hres.Coverage.Updated != 0 {
		t.Fatalf("[j5u7/H2] blocked run must claim no coverage facts: %+v", hres.Coverage)
	}
	t.Logf("[j5u7/H2] ok: mid-scan source vanish → BLOCKED(%s), run row claims no facts (real sshd, no fake transport)",
		domainsync.BlockedPartialScan)

	// H3:零删除的盘面事实(独立观察,不走 transport 自己的眼)。
	if _, serr := os.Stat(filepath.Join(hdst, j5u7VictimName)); serr != nil {
		t.Fatalf("[j5u7/H3] the partial round must not delete the destination copy: %v", serr)
	}
	dpt7ExpectSHA(t, filepath.Join(hdst, j5u7VictimName), j5u7VictimContent)
	j5u7ExpectFileDigest(t, filepath.Join(hdst, j5u7AnchorName), anchorDigest)
	if cnt := dpt7FileCount(t, hdst); cnt != 2 {
		t.Fatalf("[j5u7/H3] destination tree must keep both objects untouched: %d files", cnt)
	}
	t.Log("[j5u7/H3] ok: authorized MIRROR round on a partial scan deleted nothing — victim copy intact at real bytes (independent observation)")

	// H4:恢复轮——同一作业同一授权,唯一变量是枚举完整性。
	hres = dpt7RunSyncWithRetry(t, eng, hjob)
	if hres.State != domainsync.RunCompleted || hres.Coverage.DeletionsPlanned != 1 || hres.Coverage.DeletionsExecuted != 1 ||
		hres.Coverage.Created != 0 || hres.Coverage.Updated != 0 {
		t.Fatalf("[j5u7/H4] recovery run (complete enumeration, same job and authorization) must execute exactly the victim deletion: %+v", hres)
	}
	if _, serr := os.Stat(filepath.Join(hdst, j5u7VictimName)); serr == nil {
		t.Fatal("[j5u7/H4] victim must be gone once the deletion is judged on a complete enumeration")
	}
	j5u7ExpectFileDigest(t, filepath.Join(hdst, j5u7AnchorName), anchorDigest)
	t.Log("[j5u7/H4] ok: same job+authorization, complete enumeration — deletion executes exactly once; anchor untouched (the only variable was enumeration completeness)")
}

// capsFor2 是重启后装配(asm2)上的能力查询助手(腿 B 的 capsFor 闭包绑
// 定 asm1,重启后不能再用;分离成函数避免误用)。
func capsFor2(t *testing.T, asm *Assembly, cookies []*http.Cookie, uid string) dpt7CapsView {
	t.Helper()
	rec := doCore(t, asm.Handler, http.MethodGet, "/api/v1/sync/endpoints/"+uid+"/capabilities", "", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities %s: %d %s", uid, rec.Code, rec.Body.String())
	}
	var v dpt7CapsView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("parse capabilities %s: %v (%s)", uid, err, rec.Body.String())
	}
	return v
}
VMLEGS_EOF
cp -f "$snapshot/internal/contentcore/zz_sync_sftp_vm_legs_test.go" "$build/zz_sync_sftp_vm_legs_test.go.archive"
echo "build: CGO_ENABLED=0 go test -c ./internal/contentcore/ (注入 VM 实机腿测试,源已归档)"
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go test -c -o "$build/core-sync-vm.test" ./internal/contentcore/ ) \
  || { echo "测试二进制编译失败,停"; exit 2; }

# ── 上节点(清场上轮残党;pkill 折词形单独会话,rm 另会话——ftpsftp 教训;
#    残党属 root/专用账号(/tmp 粘滞位),清理必须 sudo)──
r "sudo pkill -f 'naslo-dpt7-pee[r]' >/dev/null 2>&1 || true"
r 'sudo rm -rf /tmp/naslo-dpt7 /tmp/naslo-dpt7-peer'
r 'sudo rm -f /tmp/naslo-dpt7-core-sync.test'
r 'sudo userdel -r naslo-dpt7 >/dev/null 2>&1 || true'
scp -q "${SSH_OPTS[@]}" "$build/core-sync-vm.test" "$remote:/tmp/naslo-dpt7-core-sync.test"
r 'chmod 755 /tmp/naslo-dpt7-core-sync.test'

# ── 运行(只跑注入测试;skip 视为 FAIL,钉版没跑成不是绿)──────────────────
echo "-- run: sudo <test binary> -test.run 'TestSyncSFTPVMVerticalLegs|TestSyncSFTPPartialScanVMJ5u7' -test.v --"
# 判词收集段:从此处到结尾按 +e 收集(终检对缺失文件逐项登记,判词统一
# 收口;不许任何一步把脚本带崩而跳过清场与判词——163803 轮教训在案)。
set +e
r "sudo /tmp/naslo-dpt7-core-sync.test -test.run '^(TestSyncSFTPVMVerticalLegs|TestSyncSFTPPartialScanVMJ5u7)$' -test.v -test.timeout 1500s"
run_rc=$?

echo "-- 宿主侧独立终检(经 SSH 的 find/sha256sum;与测试内节点本机观察双通道互证)--"
sweep_ok=1
# 注意 $(( )) 是算术展开:命令替换里的子壳必须写成 $( { …; } ) 形。
got_list="$( { r 'find /tmp/naslo-dpt7/dst -type f -printf "%P\n" | sort'; } 2>/dev/null || true)"
want_list="$(printf 'a.txt\nnested/b.txt')"
# ./vm exec 的行界在传输中可能退化,比较前把行界归一到空格词表。
norm_list() { printf '%s' "$1" | tr -s '[:space:]' '\n' | sed '/^$/d' | sort | tr '\n' ' '; }
echo "  dst tree: $(norm_list "$got_list")"
if [ -n "$got_list" ] && [ "$(norm_list "$got_list")" = "$(norm_list "$want_list")" ]; then
  echo "  ok: dst tree = a.txt + nested/b.txt (主任务树;镜像腿在专属 dst2 树,见下)"
else
  echo "  BROKEN: dst tree 与期望不符(expect a.txt + nested/b.txt)"
  sweep_ok=0
fi
check_sha() { # <node path> <expected content>
  local want got
  want="$(printf '%s' "$2" | sha256sum | awk '{print $1}')"
  # r 失败(文件缺席/链路问题)不算脚本错误:got 落空即 BROKEN 登记。
  got="$( { r "sha256sum '$1'" || true; } 2>/dev/null | awk '{print $1}' | tr -d '\r')"
  if [ "$got" = "$want" ]; then
    echo "  ok: $1 = sha256:$want"
  else
    echo "  BROKEN: $1 got=$got want=$want"
    sweep_ok=0
  fi
}
check_sha /tmp/naslo-dpt7/dst/a.txt 'alpha-bytes-v2'
check_sha /tmp/naslo-dpt7/dst/nested/b.txt 'beta-bytes'
check_sha /tmp/naslo-dpt7/dst2/m1.txt 'mirror-bytes'
if r 'test ! -e /tmp/naslo-dpt7/dst2/orphan.txt && echo absent' | grep -q absent; then
  echo "  ok: dst2/orphan.txt absent at host-side observation"
else
  echo "  BROKEN: dst2/orphan.txt 仍在盘面(镜像删除传播未生效?)"
  sweep_ok=0
fi

# j5u7 腿宿主侧终检:部分枚举零删除(H3)+恢复轮删除恰一次(H4)后的
# dst3 终态 = {00-anchor}。anchor 前缀字节用宿主侧同一 pattern 公式独立
# 复算(与测试内节点本机 sha256sum 双通道互证;全量 64MiB 摘要已由测试
# 内观察覆盖)。
h3_list="$( { r 'find /tmp/naslo-dpt7/dst3 -type f -printf "%P\n" | sort'; } 2>/dev/null || true)"
echo "  dst3 tree: $(norm_list "$h3_list")"
if [ -n "$h3_list" ] && [ "$(norm_list "$h3_list")" = "$(norm_list "00-anchor")" ]; then
  echo "  ok: dst3 tree = 00-anchor only (victim deleted exactly once by the complete-enumeration round, never by the partial round)"
else
  echo "  BROKEN: dst3 tree 与期望不符(expect only 00-anchor — H3 零删除/H4 恢复删除的终态)"
  sweep_ok=0
fi
h3_size="$( { r 'stat -c %s /tmp/naslo-dpt7/dst3/00-anchor'; } 2>/dev/null | tr -d '[:space:]')"
if [ "$h3_size" = "67108864" ]; then
  echo "  ok: dst3/00-anchor size = 64MiB"
else
  echo "  BROKEN: dst3/00-anchor size=$h3_size want=67108864"
  sweep_ok=0
fi
want_prefix_sha="$( { for _ in $(seq 256); do printf %s 'naslo-j5u7anchor'; done; } | sha256sum | awk '{print $1}')"
got_prefix_sha="$( { r 'head -c 4096 /tmp/naslo-dpt7/dst3/00-anchor | sha256sum'; } 2>/dev/null | awk '{print $1}' | tr -d '\r')"
if [ "$got_prefix_sha" = "$want_prefix_sha" ]; then
  echo "  ok: dst3/00-anchor 前 4KiB 前缀摘要与 pattern 公式独立复算一致"
else
  echo "  BROKEN: dst3/00-anchor prefix sha got=$got_prefix_sha want=$want_prefix_sha"
  sweep_ok=0
fi
if r 'test ! -e /tmp/naslo-dpt7/src3/zz-victim && echo absent' | grep -q absent; then
  echo "  ok: src3/zz-victim absent (the vanish of the scan window)"
else
  echo "  BROKEN: src3/zz-victim 仍在盘面(vanish 注入未发生?)"
  sweep_ok=0
fi

echo "-- 清场(节点运行件;装配面在 go test 的 t.TempDir 内自清,对端进程由测试清理,残党在此兜底)--"
r "sudo pkill -f 'naslo-dpt7-pee[r]' >/dev/null 2>&1 || true"
r 'sudo rm -rf /tmp/naslo-dpt7 /tmp/naslo-dpt7-peer'
r 'sudo rm -f /tmp/naslo-dpt7-core-sync.test'
r 'sudo userdel -r naslo-dpt7 >/dev/null 2>&1 || true'

verdict=PASS
declare -a legs=(
  "TestSyncSFTPVMVerticalLegs|VM 实机全链(登记密封/能力矩阵三态/生产 leg 真传输/重启重开封/引擎门控/断连重连)"
  "TestSyncSFTPPartialScanVMJ5u7|部分枚举不推删除(真 sshd 扫描窗内源对象消失→BLOCKED/PARTIAL_SCAN+已授权镜像轮零删除;完整枚举恢复轮删除恰一次)"
)
for leg in "${legs[@]}"; do
  name="${leg%%|*}"; label="${leg#*|}"
  if grep -q -- "--- PASS: $name" "$log"; then s=PASS; else s=FAIL; verdict=FAIL; fi
  printf '  %s: %s\n' "$label" "$s"
done
# skip 即 FAIL(前置缺席显式登记,不是静默绿;grep 逐字 SKIP 记号)。
if grep -q -- "--- SKIP:" "$log"; then
  echo "  skip 检查: 检出 --- SKIP(显式 skip 在本场景=FAIL)"
  grep -- "--- SKIP:" "$log" | sed 's/^/    /'
  verdict=FAIL
fi
if [ "$run_rc" -ne 0 ]; then
  verdict=FAIL
  echo "  go test 进程退出码 $run_rc != 0 — 总判词按 FAIL"
fi
if [ "$sweep_ok" -ne 1 ]; then
  verdict=FAIL
  echo "  宿主侧独立终检不齐 — 总判词按 FAIL"
fi

echo "log: $log"
echo "evidence: $build/(注入测试源归档+编译二进制+HEAD 快照)"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (${#legs[@]}/${#legs[@]} legs + 宿主侧终检, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

# 现场恢复:发现关机态则回归关机态(单 lab,礼貌让出)。
if [ "$was_down" -eq 1 ]; then
  ./vm down
fi

[ "$verdict" = PASS ]
