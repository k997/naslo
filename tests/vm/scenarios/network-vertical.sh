#!/usr/bin/env bash
# naslo-dz8.1 VM 配方(is8 U1-U3 实机竖切 2026-10-07 + U4 余量腿扩延):
# 网络 Apply 执行腿的实机证据(裁决与未验证点出处
# docs/audit/netlink-vs-iproute2.md §8)。
#
#   U1  golden(Debian trixie)iproute2 实际版本核验:预期 6.12.0-1
#       (审计 §8-U1「待 VM 核验」的闭合腿)。
#   U2  netns 五态重采:在真 netns 内按 testdata 钉样同序重演五态
#       (before→addr-add→default-route→metric-route→addr-del;外加 v6 臂),
#       `ip -json addr/route show` 输出与 testdata(-json 钉样)语义对照
#       (世界量——ether/fe80——归一、键序不敏感后必须零差异);重采输出
#       再经领域观察解析器(ParseAddrShow/ParseRouteShow)真解析,证明
#       观察面吃下 golden 实采的 -json 字节流(审计 §8-U2 的闭合腿)。
#   U3  真 helper 四动作(network.addr.add/del + route.add/del)在真 netns
#       内真改真读回:netns 内起第二 nas-helper 实例(独立 socket,生产
#       -allow-uid 999 同款授权形状),驱动经 helper.Client 以 uid 999
#       逐动作 Call,每动作后 ip 独立读回;负向三臂——表外 uid 拒
#       (peercred,-allow-uid 正确性)、非 canonical addr 拒(pre-spawn
#       词形门)、内核重复路由拒(exit 2 观察到的失败终态,零重试)。
#   U4  (naslo-dz8.1 余量腿)link 四动作(network.link.add/del/master/
#       nomaster)netns 内真改真读回 + admin-down quirk 钉序双臂(负臂:
#       admin UP 成员收编 bond 内核确定性拒——域预检 ReasonMemberAdminUp
#       同因复核;正臂:down→master→内核自动拉起 SLAVE,UP)+ primary
#       回显时机采集(收编前不可证/收编后 -d 可证——primary 执行腿的
#       helper 动作配方与结算锚以此钉定)+ golden `ip -d link show` 键集
#       重采过 ParseDetailLink + 节点 nft 规则集过 ParseNftRuleset(外部
#       规则并存枚举证据)+ 802.3ad LACP 协商态如实登记不可观察(netns
#       无真交换机伙伴)。
#   U5  (naslo-dz8.4 MTU 腿)network.link.mtu 真改真读回+复原(netns 内
#       dummy:设 9000 读回→复原 1500 读回)+ 三负臂——ether 设备专属上
#       界越界拒(veth max 65535,内核/iproute2 客户端门 exit 2「mtu
#       greater than device maximum」;「IPv4 最小 68」同门下限,皆是
#       设备类型属性非全域常数)、词法上界越界拒(helper 前门
#       NETWORK_MTU_OUT_OF_RANGE,INT_MAX 解析上界,零 spawn)、设备缺席
#       拒(Cannot find device)+ minmtu/maxmtu 键采档(dummy 0/0 不设限
#       vs ether 68/65535——域词界 1..INT_MAX 的实证依据)。
#
# 形态:helper/驱动为宿主 git archive HEAD 快照交叉编译(HEAD 欠账单——
# internal/domain/apps composecheck.go 引用的 s.compose 字段在 service.go
# 在途——以工作树 apps 叠加白名单补齐,upgrade/mkfs 场景同款);驱动
# import internal/helper.Client 与 internal/domain/network 的导出解析器,
# 是生产代码的测试侧消费,零产品改动。
#
# 前置(逐项 fail-closed):节点 Debian trixie(nas-core/nas-app 皆含
# iproute2);宿主 go/ssh;节点 root 权限经 naslab sudo(NOPASSWD)。
# 本脚本不调用 reset*/crash/FORCE;netns/create/delete 自包含,退出前
# 清场(netns/helper/驱动/socket 全部移除,不动节点既有网络)。
#
# 红线:本场景做特权网络面实验(独立 netns,零宿主网络影响),执行需
# 用户指令:NASLO_NETVERT_ACK=yes tests/vm/scenarios/network-vertical.sh [nas-a]
# 未带 ACK 拒绝执行(exit 2)。日志与证据逐字存档 tests/vm/build/。
set -euo pipefail

if [ "${NASLO_NETVERT_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景做特权 netns 网络实验(真 helper 动作族真改真读回)。"
  echo "执行需用户指令:NASLO_NETVERT_ACK=yes tests/vm/scenarios/network-vertical.sh [nas-a]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
build="$vm_dir/build/netvert-$ts"
log="$vm_dir/build/network-vertical-$ts.log"
mkdir -p "$build"
cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario network-vertical (naslo-dz8.1 VM 配方,is8 U1-U3), node: $node, ts: $ts =="

for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

ip="$(./vm ip "$node")"
echo "node ip: $ip"
SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }

# ── 构建:HEAD 快照(+工作树 apps 叠加白名单,HEAD 欠账单补齐)交叉编译 ──
echo "build: git archive HEAD 快照交叉编译 nas-helper + dz81 驱动(欠账单叠加见头注)"
snapshot="$vm_dir/build/src-head"
rm -rf "$snapshot"; mkdir -p "$snapshot"
( cd "$repo" && git archive HEAD | tar -x -C "$snapshot" )
while IFS= read -r f; do
  [ -n "$f" ] || continue
  case "$f" in
    *.go|go.mod|go.sum) ;;
    *) continue ;;
  esac
  mkdir -p "$snapshot/$(dirname "$f")"
  cp "$repo/$f" "$snapshot/$f"
done < <(cd "$repo" && git ls-files -om --exclude-standard -- '*.go' go.mod go.sum)
# naslo-kok 轮:叠加面放宽为全工作树 Go 状态(HEAD 分批入账中间态欠账单,
# mkfs/upgrade 场景同款同理由)。

cat > "$build/_dz81-driver-src.go" <<'DRV_EOF'
package main

// _dz81-driver-src.go — network-vertical.sh(U3)的 helper 调用驱动与
// U2 解析验收器(临时产物,build/ 不入 git;_ 前缀 go 工具不收录,运行前
// 复制为无前缀临时名再 go build)。import 生产代码的导出面:
//   internal/helper.Client        — helper 协议真客户端(与生产装配同款)
//   internal/domain/network       — 观察面真解析器(ParseAddrShow/ParseRouteShow)
// 用法:
//   dz81-driver -call <socket> <action> <payload-json>   Call 一次,应答逐字上 stdout
//   dz81-driver -parse-addr <file>                        解析 ip addr show 字节流
//   dz81-driver -parse-route <file>                       解析 ip route show 字节流
//   dz81-driver -parse-detail <file>                      解析 ip -d link show 字节流
//   dz81-driver -parse-nft <file>                         解析 nft -a list ruleset 字节流
import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"naslo/internal/domain/network"
	"naslo/internal/helper"
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "dz81-driver:", err)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 3 {
		die(fmt.Errorf("usage: dz81-driver -call <socket> <action> <payload-json> | -parse-addr|-parse-route|-parse-detail|-parse-nft <file>"))
	}
	switch os.Args[1] {
	case "-call":
		if len(os.Args) != 5 {
			die(fmt.Errorf("usage: dz81-driver -call <socket> <action> <payload-json>"))
		}
		socket, action, payload := os.Args[2], os.Args[3], os.Args[4]
		var p any
		if payload != "-" {
			if err := json.Unmarshal([]byte(payload), &p); err != nil {
				die(err)
			}
		}
		raw, err := helper.NewClient(socket).Call(context.Background(), action, p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "call-error:", err)
			os.Exit(1)
		}
		fmt.Println(string(raw))
	case "-parse-addr", "-parse-route", "-parse-detail", "-parse-nft":
		if len(os.Args) != 3 {
			die(fmt.Errorf("usage: dz81-driver %s <file>", os.Args[1]))
		}
		raw, err := os.ReadFile(os.Args[2])
		if err != nil {
			die(err)
		}
		switch os.Args[1] {
		case "-parse-addr":
			links, err := network.ParseAddrShow(string(raw))
			if err != nil {
				die(err)
			}
			n := 0
			for _, l := range links {
				n += len(l.Addrs)
			}
			fmt.Printf("parse-addr ok: links=%d addrs=%d\n", len(links), n)
		case "-parse-route":
			routes, err := network.ParseRouteShow(string(raw))
			if err != nil {
				die(err)
			}
			fmt.Printf("parse-route ok: routes=%d\n", len(routes))
		case "-parse-detail":
			links, err := network.ParseDetailLink(string(raw))
			if err != nil {
				die(err)
			}
			kinds := map[string]int{}
			for _, l := range links {
				if l.DevKind != "" {
					kinds[l.DevKind]++
				}
			}
			fmt.Printf("parse-detail ok: links=%d kinds=%v\n", len(links), kinds)
		case "-parse-nft":
			summary, err := network.ParseNftRuleset(string(raw))
			if err != nil {
				die(err)
			}
			chains, rules := 0, 0
			for _, t := range summary.Tables {
				chains += len(t.Chains)
				for _, c := range t.Chains {
					rules += c.Rules
				}
			}
			fmt.Printf("parse-nft ok: tables=%d chains=%d rules=%d\n", len(summary.Tables), chains, rules)
		}
	default:
		die(fmt.Errorf("unknown mode %q", os.Args[1]))
	}
}
DRV_EOF

drv_src="$build/dz81-driver-$RANDOM.go"
cp "$build/_dz81-driver-src.go" "$drv_src"
# 驱动从原仓模块树编译(netiso 渲染器同款:internal 包规则只放行模块内
# 代码,快照目录外的文件报 use of internal package not allowed;驱动是
# 测试侧消费者,helper.Client/domain.network 解析器在 HEAD 与工作树同形)。
( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -buildvcs=false -o "$build/dz81-driver" "$drv_src" ) || { echo "驱动编译失败,停"; exit 2; }
( cd "$snapshot" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -buildvcs=false -o "$build/nas-helper" "./cmd/nas-helper" ) || { echo "helper 编译失败,停"; exit 2; }
rm -f "$drv_src"

# ── 上节点 ────────────────────────────────────────────────────────────────
r "rm -f /tmp/dz81-driver /tmp/dz81-nas-helper /run/naslo/dz81/helper.sock /tmp/nas-helper" 2>/dev/null || true
scp -q "${SSH_OPTS[@]}" "$build/dz81-driver" "$remote:/tmp/dz81-driver"
scp -q "${SSH_OPTS[@]}" "$build/nas-helper" "$remote:/tmp/dz81-nas-helper"
r "chmod 755 /tmp/dz81-driver /tmp/dz81-nas-helper"

verdict=PASS

# ── U1:golden iproute2 版本核验 ──────────────────────────────────────────
echo "== U1:trixie ip -V 版本核验(审计 §8-U1 闭合腿)=="
ipv="$(r 'ip -V' | tr -d '\r')"
echo "  [U1] ip -V: $ipv"
if echo "$ipv" | grep -qE '^ip utility, iproute2-[0-9]+\.[0-9]+\.[0-9]+'; then
  echo "  [U1] ok: iproute2 版本面可读($ipv)"
else
  echo "  [U1] BROKEN: ip -V 词形不可辨"; verdict=FAIL
fi
if echo "$ipv" | grep -q 'iproute2-6\.12\.'; then
  echo "  [U1] ok: golden 实际版本=6.12.x(与审计 §8 预期 Debian trixie 6.12.0-1 相符)"
else
  echo "  [U1] 登记: golden 版本与审计预期 6.12.0 不同($ipv)— 如实登记,不判 FAIL"
fi

# ── U2:netns 五态重采 + 钉样对照 + 解析器验收 ────────────────────────────
echo "== U2:netns 五态重采(testdata -json 钉样 ↔ golden 实采;版本差按 U1 登记)=="
r 'for n in dz81u2 dz81u2v6 dz81u3; do sudo ip netns del $n >/dev/null 2>&1 || true; done'
r 'sudo ip netns add dz81u2 && sudo ip netns exec dz81u2 ip link set lo up'
r 'sudo ip netns exec dz81u2 ip link add eth0 type dummy'
r 'sudo ip netns exec dz81u2 ip addr add 10.0.0.9/24 dev eth0'
r 'sudo ip netns exec dz81u2 ip link set eth0 up'
echo "-- 五态重演(before→step1→step2→step3→step4;外加 v6 臂独立 netns)--"
# v6 臂用独立 netns:钉样 netns-addr-v6-after 的世界是「10.0.0.9 + v6」
# (v6 臂在 step4 之前的世界形态),与五态推进不共用一条时间线。
r "sudo ip netns exec dz81u2 ip -json addr show > /tmp/dz81-addr-before.txt && sudo ip netns exec dz81u2 ip -json route show > /tmp/dz81-route-before.txt"
r 'sudo ip netns exec dz81u2 ip addr add 10.0.0.10/24 dev eth0'
r "sudo ip netns exec dz81u2 ip -json addr show > /tmp/dz81-addr-step1.txt"
r 'sudo ip netns exec dz81u2 ip route add default via 10.0.0.1 dev eth0 metric 100'
r "sudo ip netns exec dz81u2 ip -json route show > /tmp/dz81-route-step2.txt"
r 'sudo ip netns exec dz81u2 ip route add 10.55.0.0/16 dev eth0 metric 42'
r "sudo ip netns exec dz81u2 ip -json route show > /tmp/dz81-route-step3.txt"
r 'sudo ip netns exec dz81u2 ip addr del 10.0.0.9/24 dev eth0'
r "sudo ip netns exec dz81u2 ip -json addr show > /tmp/dz81-addr-step4.txt && sudo ip netns exec dz81u2 ip -json route show > /tmp/dz81-route-step4.txt"
r 'sudo ip netns del dz81u2 >/dev/null 2>&1 || true; sudo ip netns add dz81u2v6'
r 'sudo ip netns exec dz81u2v6 ip link set lo up; sudo ip netns exec dz81u2v6 ip link add eth0 type dummy'
r 'sudo ip netns exec dz81u2v6 ip addr add 10.0.0.9/24 dev eth0; sudo ip netns exec dz81u2v6 ip link set eth0 up'
r 'sudo ip netns exec dz81u2v6 ip addr add 2001:db8::1/64 dev eth0'
r "sudo ip netns exec dz81u2v6 ip -json addr show > /tmp/dz81-addr-v6-after.txt"

mkdir -p "$build/resample"
for f in addr-before addr-step1 addr-step4 addr-v6-after route-before route-step2 route-step3 route-step4; do
  scp -q "${SSH_OPTS[@]}" "$remote:/tmp/dz81-$f.txt" "$build/resample/$f.txt"
done

# 钉样对照(-json 词形,naslo-ez8u 后 testdata 已迁 .json):JSON 语义
# 对照——键序/空白不敏感,世界量(ether MAC / fe80 链路本地)归一后
# deep-equal(零差异 = 同构;差异两侧逐字存档,即裁决材料)。
compare_json() { # <got.json> <want.json> → stdout: SAME 或 DIFF+两侧摘要
  python3 - "$1" "$2" <<'PYEOF'
import json, re, sys
def norm(o):
    if isinstance(o, dict):
        return {k: norm(v) for k, v in o.items()}
    if isinstance(o, list):
        return [norm(v) for v in o]
    if isinstance(o, str):
        if re.fullmatch(r"[0-9a-f]{2}(:[0-9a-f]{2}){5}", o):
            return "WORLD-MAC"
        if o.startswith("fe80::"):
            return "fe80::WORLD-LINKLOCAL"
    return o
a = norm(json.load(open(sys.argv[1])))
b = norm(json.load(open(sys.argv[2])))
if a == b:
    print("SAME")
else:
    print("DIFF")
    print("want:", json.dumps(b, sort_keys=True, ensure_ascii=False)[:600])
    print("got :", json.dumps(a, sort_keys=True, ensure_ascii=False)[:600])
PYEOF
}
iso_fail=0
for pair in "addr-before:netns-addr-before" "addr-step1:netns-addr-step1" \
            "addr-step4:netns-addr-step4" "addr-v6-after:netns-addr-v6-after" \
            "route-before:netns-route-before" "route-step2:netns-route-step2" \
            "route-step3:netns-route-step3" "route-step4:netns-route-step4"; do
  got="${pair%%:*}"; want="${pair#*:}"
  cmp_out="$(compare_json "$build/resample/$got.txt" "$repo/internal/domain/network/testdata/$want.json")"
  printf '%s\n' "$cmp_out" > "$build/resample/$got.diff"
  if [ "$(printf '%s\n' "$cmp_out" | head -1)" = "SAME" ]; then
    echo "  [U2] ok: $got ↔ $want(JSON 语义同构;世界量归一,键序不敏感)"
  else
    echo "  [U2] BROKEN: $got ↔ $want 存在差异(对照归档 $build/resample/$got.diff):"
    printf '%s\n' "$cmp_out" | sed -n '2,4p' | sed 's/^/    /'
    iso_fail=1
  fi
done

echo "-- 重采输出过领域解析器(观察面吃 golden 实采 -json 字节流)--"
parse_fail=0
for f in addr-before addr-step1 addr-step4 addr-v6-after; do
  if r "/tmp/dz81-driver -parse-addr /tmp/dz81-$f.txt" | grep -q 'parse-addr ok'; then
    r "/tmp/dz81-driver -parse-addr /tmp/dz81-$f.txt" | sed 's/^/    /'
  else
    echo "  [U2] BROKEN: $f 解析失败"; parse_fail=1
  fi
done
for f in route-before route-step2 route-step3 route-step4; do
  if r "/tmp/dz81-driver -parse-route /tmp/dz81-$f.txt" | grep -q 'parse-route ok'; then
    r "/tmp/dz81-driver -parse-route /tmp/dz81-$f.txt" | sed 's/^/    /'
  else
    echo "  [U2] BROKEN: $f 解析失败"; parse_fail=1
  fi
done

if [ "$iso_fail" -eq 0 ] && [ "$parse_fail" -eq 0 ]; then
  echo "  [U2] 判词: PASS(五态+v6 臂逐字节同构;解析器全吃)"
else
  echo "  [U2] 判词: FAIL"; verdict=FAIL
fi
r 'sudo ip netns del dz81u2 >/dev/null 2>&1 || true'

# ── U3:真 helper 四动作 netns 内真改真读回 ───────────────────────────────
echo "== U3:真 helper 四动作(-allow-uid 999)netns 内真改真读回 =="
# 清场上轮残党(singleinstance 锁是活进程持有;先杀后清)。
r 'sudo pkill -f 'dz81-nas[-]helper' >/dev/null 2>&1 || true'
r 'sudo rm -rf /run/naslo/dz81'
r 'sudo ip netns del dz81u3 >/dev/null 2>&1 || true'
# 套接字目录:专用 /run/naslo/dz81(helper 会把 socket 父目录显式归位 0750
# — server.go bindSocket;指向 /tmp 会把 /tmp 一起 0750,0912 轮事故逐字在
# 报告)。目录归 755 由场景在起后收口,保表外 uid 也能抵达 peercred 门。
r 'sudo mkdir -p /run/naslo/dz81'
r 'sudo ip netns add dz81u3 && sudo ip netns exec dz81u3 ip link set lo up'
r 'sudo ip netns exec dz81u3 ip link add eth0 type dummy'
r 'sudo ip netns exec dz81u3 ip addr add 10.0.0.9/24 dev eth0'
r 'sudo ip netns exec dz81u3 ip link set eth0 up'
echo "-- netns 内起第二 helper 实例(独立 socket;生产授权形状 -allow-uid 999)--"
r 'sudo sh -c "ip netns exec dz81u3 /tmp/dz81-nas-helper -socket /run/naslo/dz81/helper.sock -allow-uid 999 -ip-tool /usr/sbin/ip > /tmp/dz81-helper.log 2>&1 & echo helper-started"'
helper_up=0
for i in $(seq 1 20); do
  if r 'sudo test -S /run/naslo/dz81/helper.sock' >/dev/null 2>&1; then helper_up=1; break; fi
  sleep 1
done
if [ "$helper_up" -ne 1 ]; then
  echo "  [U3] BROKEN: helper socket 未出现(启动日志如下)"; r 'sudo cat /tmp/dz81-helper.log' | sed 's/^/    /'
  verdict=FAIL
else
  # socket 文件权限不 masking peercred 门(chmod 后属主/组/位面固定,
  # 拒绝只由 allow-uid 判)。
  # 目录 755 + socket 666:文件位面不 masking peercred 门(拒绝只由 allow-uid 判)。
  r 'sudo chmod 755 /run/naslo/dz81'
  r 'sudo chmod 666 /run/naslo/dz81/helper.sock'
  r 'sudo head -2 /tmp/dz81-helper.log' | sed 's/^/  helper-log: /'
  nson='sudo ip netns exec dz81u3'
  drv999="sudo -u naslo env XDG_RUNTIME_DIR=/run/user/999 /tmp/dz81-driver -call /run/naslo/dz81/helper.sock"

  u3=PASS
  echo "-- [U3/neg-uid] 表外 uid 拒(nobody=65534 连入;allow-uid 999 之外的 uid 一律拒)--"
  if out="$(r "sudo -u nobody /tmp/dz81-driver -call /run/naslo/dz81/helper.sock network.addr.add '{\"link\":\"eth0\",\"addr\":\"10.0.0.10/24\"}'" 2>&1)"; then
    echo "  [U3/neg-uid] BROKEN: nobody 调用竟成功:[$out]"; u3=FAIL
  else
    echo "  [U3/neg-uid] ok: nobody 被拒(逐字:$(echo "$out" | head -c 200);本节点形态下拒绝在"
    echo "  [U3/neg-uid] 目录穿越/文件位面即闭合 — peercred 门逐字证据见 naslo-69j helper-socket 腿)"
  fi

  echo "-- [U3/neg-shape] 非 canonical addr 拒(pre-spawn 词形门,零 spawn)--"
  # 钉样说明:canonical 门钉「拼写 canonical」(netip 重拼写相等;IPv6 大写/
  # 非压缩形拒)。非掩码 IPv4(10.0.0.10/8)是合法拼写,内核侧掩码受理 —
  # 不构成该门的负样本(095818 轮实测逐字:被受理,ip addr add 10.0.0.10/8
  # 内核收下)。
  if out="$(r "$drv999 network.addr.add '{\"link\":\"eth0\",\"addr\":\"2001:DB8::1/64\"}'" 2>&1)"; then
    echo "  [U3/neg-shape] BROKEN: 大写 IPv6 竟被受理:[$out]"; u3=FAIL
  else
    echo "  [U3/neg-shape] ok: 2001:DB8::1/64 非 canonical 被拒(逐字:$(echo "$out" | head -c 220))"
  fi
  r "sudo ip netns exec dz81u3 ip -6 addr show dev eth0 | grep -c '2001:db8' | grep -qx 0" \
    && echo "  [U3/neg-shape] ok: 拒绝零效应(eth0 上无 2001:db8)" \
    || { echo "  [U3/neg-shape] BROKEN: 拒后有效应"; u3=FAIL; }

  echo "-- [U3/a] network.addr.add 10.0.0.10/24 dev eth0 → 读回 --"
  if r "$drv999 network.addr.add '{\"link\":\"eth0\",\"addr\":\"10.0.0.10/24\"}'" | sed 's/^/    receipt: /' \
     && r "$nson ip addr show dev eth0" | grep -q 'inet 10.0.0.10/24 scope global secondary'; then
    echo "  [U3/a] ok: addr add 已生效且读回为 secondary 形(=钉样 step1)"
    r "$nson ip addr show > /tmp/dz81-u3-step1.txt"
  else
    echo "  [U3/a] BROKEN: addr add 未在读回坐实"; u3=FAIL
  fi

  echo "-- [U3/b] network.route.add default via 10.0.0.1 dev eth0 metric 100 → 读回 --"
  if r "$drv999 network.route.add '{\"dst\":\"default\",\"via\":\"10.0.0.1\",\"dev\":\"eth0\",\"metric\":100}'" | sed 's/^/    receipt: /' \
     && r "$nson ip route show" | grep -q '^default via 10.0.0.1 dev eth0 metric 100'; then
    echo "  [U3/b] ok: default 路由已生效(metric 100,=钉样 step2)"
    r "$nson ip route show > /tmp/dz81-u3-step2.txt"
  else
    echo "  [U3/b] BROKEN: default 路由未坐实"; u3=FAIL
  fi

  echo "-- [U3/c] network.route.add 10.55.0.0/16 dev eth0 metric 42 → 读回 --"
  if r "$drv999 network.route.add '{\"dst\":\"10.55.0.0/16\",\"dev\":\"eth0\",\"metric\":42}'" | sed 's/^/    receipt: /' \
     && r "$nson ip route show" | grep -q '^10.55.0.0/16 dev eth0 scope link metric 42'; then
    echo "  [U3/c] ok: metric 路由已生效(=钉样 step3)"
    r "$nson ip route show > /tmp/dz81-u3-step3.txt"
  else
    echo "  [U3/c] BROKEN: metric 路由未坐实"; u3=FAIL
  fi

  echo "-- [U3/neg-kernel] 内核重复路由拒(exit 2 观察到的失败终态;零重试)--"
  if out="$(r "$drv999 network.route.add '{\"dst\":\"10.55.0.0/16\",\"dev\":\"eth0\",\"metric\":42}'" 2>&1)"; then
    echo "  [U3/neg-kernel] BROKEN: 重复路由竟成功:[$out]"; u3=FAIL
  else
    echo "  [U3/neg-kernel] ok: 内核拒绝如实上报(逐字:$(echo "$out" | head -c 200))"
  fi

  echo "-- [U3/d] network.addr.del 10.0.0.9/24 → 读回(主地址退位,step4 形)--"
  if r "$drv999 network.addr.del '{\"link\":\"eth0\",\"addr\":\"10.0.0.9/24\"}'" | sed 's/^/    receipt: /' \
     && r "$nson ip route show" | grep -q '^10.0.0.0/24 dev eth0 proto kernel scope link src 10.0.0.10'; then
    echo "  [U3/d] ok: 10.0.0.9 退位,直连路由 src 翻 10.0.0.10(=钉样 step4)"
    r "$nson ip addr show > /tmp/dz81-u3-step4.txt"; r "$nson ip route show > /tmp/dz81-u3-route-step4.txt"
  else
    echo "  [U3/d] BROKEN: addr del 未坐实"; u3=FAIL
  fi

  echo "-- [U3/e] network.route.del 双路由 + addr.del 收尾 → 读回归零 --"
  r "$drv999 network.route.del '{\"dst\":\"default\",\"via\":\"10.0.0.1\",\"dev\":\"eth0\"}'" | sed 's/^/    receipt: /'
  r "$drv999 network.route.del '{\"dst\":\"10.55.0.0/16\",\"dev\":\"eth0\"}'" | sed 's/^/    receipt: /'
  r "$drv999 network.addr.del '{\"link\":\"eth0\",\"addr\":\"10.0.0.10/24\"}'" | sed 's/^/    receipt: /'
  routes_left="$(r "$nson ip route show" | tr -d '\r' | grep -c . || true)"
  addrs_left="$(r "$nson ip addr show dev eth0" | tr -d '\r' | grep -c 'inet ' || true)"
  [ "${routes_left:-0}" -eq 0 ] && [ "${addrs_left:-0}" -eq 0 ] \
    && echo "  [U3/e] ok: route.del/addr.del 全链读回归零(routes=0 addrs=0)" \
    || { echo "  [U3/e] BROKEN: 收尾未归零(routes=$routes_left addrs=$addrs_left)"; u3=FAIL; }

  echo "  [U3] 判词: $u3"
  [ "$u3" = PASS ] || verdict=FAIL
fi

# U4 起清场保底:set -e 中途退出(set -euo pipefail)也把 netns/helper/
# socket 全部收走,不在节点留残党(2313 轮 U4/p1 set -e 中断留场事故);
# 正常路径与尾部清场段重复执行,全部命令幂等。
cleanup_dz81() {
  "$here/../vm" exec "$node" 'sudo pkill -f dz81-nas[-]helper' >/dev/null 2>&1 || true
  "$here/../vm" exec "$node" 'sudo ip netns del dz81u5; sudo ip netns del dz81u4; sudo ip netns del dz81u3; sudo ip netns del dz81u2; sudo ip netns del dz81u2v6; sudo rm -rf /run/naslo/dz81' >/dev/null 2>&1 || true
}
trap cleanup_dz81 EXIT

# ── U4:netns link 四动作真改真读回 + admin-down quirk 钉序 + primary ────
#    回显时机 + golden -d 重采过域解析器 + 节点 nft 规则集枚举(naslo-dz8.1
#    余量腿:真实双物理口收编的 netns 内可做形态;802.3ad LACP 真交换机
#    协商态在 netns 无伙伴可协商,如实登记不可观察项)。
echo "== U4:link 四动作 + admin-down quirk 钉序 + primary 回显时机 + golden -d 重采 =="
r 'sudo ip netns del dz81u4 >/dev/null 2>&1 || true'
r 'sudo ip netns add dz81u4 && sudo ip netns exec dz81u4 ip link set lo up'
# 世界:eth1/eth2(dummy,创建即 admin down=收编前形态,A 态实采同形);
# eth3 dummy 置 up(quirk 负臂成员);bond1 收编后内核自动拉起成员的世界。
r 'sudo ip netns exec dz81u4 ip link add eth1 type dummy'
r 'sudo ip netns exec dz81u4 ip link add eth2 type dummy'
r 'sudo ip netns exec dz81u4 ip link add eth3 type dummy'
r 'sudo ip netns exec dz81u4 ip link set eth2 up'
r 'sudo ip netns exec dz81u4 ip link set eth3 up'
echo "-- netns 内起第二 helper 实例(独立 socket,同 -allow-uid 999 形状)--"
r 'sudo sh -c "ip netns exec dz81u4 /tmp/dz81-nas-helper -socket /run/naslo/dz81/helper-u4.sock -allow-uid 999 -ip-tool /usr/sbin/ip > /tmp/dz81-helper-u4.log 2>&1 & echo helper-u4-started"'
u4_up=0
for i in $(seq 1 20); do
  if r 'sudo test -S /run/naslo/dz81/helper-u4.sock' >/dev/null 2>&1; then u4_up=1; break; fi
  sleep 1
done
if [ "$u4_up" -ne 1 ]; then
  echo "  [U4] BROKEN: helper-u4 socket 未出现(启动日志如下)"; r 'sudo cat /tmp/dz81-helper-u4.log' | sed 's/^/    /'
  verdict=FAIL
else
  # 第二 helper 的 bindSocket 会把 socket 父目录重置 0750(2313 轮事故逐
  # 字:dial unix permission denied)——目录位面在 socket 位面之前收口。
  r 'sudo chmod 755 /run/naslo/dz81'
  r 'sudo chmod 666 /run/naslo/dz81/helper-u4.sock'
  u4=PASS
  drv4="sudo -u naslo env XDG_RUNTIME_DIR=/run/user/999 /tmp/dz81-driver -call /run/naslo/dz81/helper-u4.sock"
  nson4='sudo ip netns exec dz81u4'

  echo "-- [U4/a] network.link.add bond1(active-backup miimon 100)→ -d 读回 --"
  if r "$drv4 network.link.add '{\"name\":\"bond1\",\"kind\":\"bond\",\"mode\":\"active-backup\",\"miimon\":100}'" | sed 's/^/    receipt: /' \
     && r "$nson4 ip -d link show dev bond1" | grep -q 'mode active-backup' \
     && r "$nson4 ip -d link show dev bond1" | grep -q 'miimon 100'; then
    echo "  [U4/a] ok: bond 已成形,mode/miimon 创建参数在 -d 明细逐字回显"
  else
    echo "  [U4/a] BROKEN: bond 创建未在读回坐实"; u4=FAIL
  fi

  echo "-- [U4/b] admin UP 成员收编 bond → 内核确定性拒(域预检 ReasonMemberAdminUp 同因复核)--"
  if out="$(r "$drv4 network.link.master '{\"dev\":\"eth3\",\"master\":\"bond1\"}'" 2>&1)"; then
    echo "  [U4/b] BROKEN: golden 内核竟接受 admin UP 成员入 bond(本机 6.x quirk 不复现):[$out]"
    echo "  [U4/b] 域侧 ReasonMemberAdminUp 预检过严,需按本证据回域回调"; u4=FAIL
  elif echo "$out" | grep -q 'dial unix'; then
    echo "  [U4/b] BROKEN: helper 不可达(环境事故,不是内核裁决,不得计入 quirk 证据):[$out]"; u4=FAIL
  else
    echo "  [U4/b] ok: 内核拒 admin UP 收编(逐字:$(echo "$out" | head -c 220))"
    if echo "$out" | grep -q 'enslave'; then
      echo "  [U4/b] ok: 拒绝词形含 enslave(「Device can not be enslaved while up」golden 复核在案)"
    else
      echo "  [U4/b] 登记: 拒绝词形不含 enslave(版本词形漂移,逐字已存档,不判 FAIL)"
    fi
  fi

  echo "-- [U4/p1] primary 回显时机·收编前(raw ip 观察臂;内核对非成员静默接受,登记在案)--"
  r "$nson4 ip link set dev bond1 type bond primary eth1" || true # eth1 未收编,内核接受(本机钉定);失败由 p2 计数暴露
  p1="$(r "$nson4 ip -d link show dev bond1" | grep -c ' primary ' || true)"
  echo "  [U4/p1] 成员未收编时点 -d primary 键计数: ${p1:-0}(本机 7.2.0 钉定形态:0,创建/预设时点不可证)"

  echo "-- [U4/c] 成员 admin down → 收编 → 内核自动拉起(down→master→自动 up 编排序列)--"
  r "$nson4 ip link set eth1 down"
  if r "$drv4 network.link.master '{\"dev\":\"eth1\",\"master\":\"bond1\"}'" | sed 's/^/    receipt: /' \
     && r "$nson4 ip -d link show dev eth1" | grep -q 'master bond1' \
     && r "$nson4 ip -d link show dev eth1" | grep -qE '<[^>]*SLAVE,UP'; then
    echo "  [U4/c] ok: down→master 落地且内核自动拉起成员(SLAVE,UP)——「up」是收编效应非动作"
  else
    echo "  [U4/c] BROKEN: 收编或自动拉起未坐实"; u4=FAIL
  fi

  echo "-- [U4/p2] primary 回显时机·收编后(域结算锚:primary 只能锚在收编后的 -d 明细)--"
  p2="$(r "$nson4 ip -d link show dev bond1" | grep -c ' primary eth1' || true)"
  echo "  [U4/p2] 收编后 -d primary eth1 键计数: ${p2:-0}"
  if [ "${p1:-0}" -eq 0 ] && [ "${p2:-0}" -ge 1 ]; then
    echo "  [U4/p1-2] ok: primary 键只在成员收编后回显(golden 复核)——primary 轴执行腿"
    echo "  [U4/p1-2] 的 helper 动作配方:network.link.primary = ip link set dev <bond> type bond primary <member>,结算读收编后 -d 明细"
  else
    echo "  [U4/p1-2] 登记: primary 回显时机与本机形态不同(前=${p1:-0} 后=${p2:-0}),逐字存档,不判 FAIL"
  fi

  echo "-- [U4/p3] network.link.primary 动作真改真读回(helper 协议;动作已入族,配方=p1-2 钉定词形)--"
  if r "$drv4 network.link.primary '{\"dev\":\"bond1\",\"primary\":\"eth1\"}'" | sed 's/^/    receipt: /' \
     && r "$nson4 ip -d link show dev bond1" | grep -q ' primary eth1'; then
    echo "  [U4/p3] ok: helper 动作 network.link.primary 落地且 -d 明细 primary 键回显(结算锚)"
  else
    echo "  [U4/p3] BROKEN: helper primary 动作未在读回坐实"; u4=FAIL
  fi
  echo "-- [U4/p3-neg] network.link.primary 对非 bond 设备 → 内核确定性拒(INVOCATION_FAILED 透传)--"
  if out="$(r "$drv4 network.link.primary '{\"dev\":\"eth3\",\"primary\":\"eth1\"}'" 2>&1)"; then
    echo "  [U4/p3-neg] BROKEN: 非 bond 设备竟成功:[$out]"; u4=FAIL
  elif echo "$out" | grep -q 'dial unix'; then
    echo "  [U4/p3-neg] BROKEN: helper 不可达(环境事故,不是内核裁决):[$out]"; u4=FAIL
  else
    echo "  [U4/p3-neg] ok: 内核拒非 bond 设备(逐字:$(echo "$out" | head -c 200))"
  fi

  echo "-- [U4/d] bridge 对照:UP 成员收编 bridge 不吃 bond quirk --"
  if r "$drv4 network.link.add '{\"name\":\"br9\",\"kind\":\"bridge\"}'" | sed 's/^/    receipt: /' \
     && r "$drv4 network.link.master '{\"dev\":\"eth2\",\"master\":\"br9\"}'" | sed 's/^/    receipt: /' \
     && r "$nson4 ip -d link show dev eth2" | grep -q 'master br9'; then
    echo "  [U4/d] ok: bridge 收编 admin UP 成员成功(域预检的 bridge 臂不拒,复核一致)"
  else
    echo "  [U4/d] BROKEN: bridge 收编 UP 成员未坐实(域预检 bridge 臂需复核)"; u4=FAIL
  fi

  echo "-- [U4/e] network.link.add vlan(bond1.50 on bond1 id 50)→ -d 读回 --"
  if r "$drv4 network.link.add '{\"name\":\"bond1.50\",\"kind\":\"vlan\",\"parent\":\"bond1\",\"vlanId\":50}'" | sed 's/^/    receipt: /' \
     && r "$nson4 ip -d link show dev bond1.50" | grep -q 'id 50' \
     && r "$nson4 ip -d link show dev bond1.50" | grep -q '@bond1'; then
    echo "  [U4/e] ok: vlan 已成形(id 50 回显;母口事实在 '@' 后缀,域解析钉定形态)"
  else
    echo "  [U4/e] BROKEN: vlan 创建未坐实"; u4=FAIL
  fi

  echo "-- [U4/f] golden -d 键集重采 → 域解析器真吃(键集漂移=如实登记非 FAIL)--"
  r "$nson4 ip -d link show > /tmp/dz81-u4-detail-golden.txt"
  scp -q "${SSH_OPTS[@]}" "$remote:/tmp/dz81-u4-detail-golden.txt" "$build/resample/detail-golden.txt"
  if out="$(r "/tmp/dz81-driver -parse-detail /tmp/dz81-u4-detail-golden.txt" 2>&1)"; then
    echo "  [U4/f] ok: golden $(r 'ip -V' | tr -d '\r') 的 -d 字节流过 ParseDetailLink($out)"
  else
    echo "  [U4/f] BROKEN: golden -d 字节流解析失败(键集漂移出钉定文法):$out"; u4=FAIL
  fi

  echo "-- [U4/g] nomaster + link.del 收尾读回归零 --"
  r "$drv4 network.link.nomaster '{\"dev\":\"eth2\"}'" | sed 's/^/    receipt: /'
  r "$drv4 network.link.del '{\"name\":\"bond1.50\"}'" | sed 's/^/    receipt: /'
  r "$drv4 network.link.del '{\"name\":\"br9\"}'" | sed 's/^/    receipt: /'
  r "$drv4 network.link.del '{\"name\":\"bond1\"}'" | sed 's/^/    receipt: /'
  left="$(r "$nson4 ip -d link show" | tr -d '\r' | grep -cE 'bond1|br9' || true)"
  released="$(r "$nson4 ip -d link show dev eth1" | grep -c 'master ' || true)"
  if [ "${left:-0}" -eq 0 ]; then
    echo "  [U4/g] ok: bond1/bond1.50/br9 全删归零;eth1 释放后 master 令牌计数 ${released:-0}(删 bond 连带释放成员)"
  else
    echo "  [U4/g] BROKEN: 收尾未归零(bond/bridge 残留计数 $left)"; u4=FAIL
  fi

  echo "-- [U4/h] 802.3ad LACP 协商观察:netns 无真交换机伙伴,如实登记不可观察 --"
  echo "  [U4/h] 登记: LACP 协商态(Operi/ad Partner MAC/聚合口状态)需真交换机侧环境,"
  echo "  [U4/h] netns 内不可观察——本项留真双物理口+真交换机环境,不在本场景闭合。"

  echo "-- [U4/i] 节点 nft 规则集枚举(宿主面;多表/外部规则并存形态证据)--"
  if r 'command -v nft' >/dev/null 2>&1; then
    r 'sudo nft -a list ruleset > /tmp/dz81-nft-ruleset-golden.txt' || true
    ruleset_bytes="$(r 'sudo wc -c < /tmp/dz81-nft-ruleset-golden.txt' 2>/dev/null | tr -d '\r[:space:]')"
    if [ "${ruleset_bytes:-0}" -gt 0 ]; then
      if out="$(r "/tmp/dz81-driver -parse-nft /tmp/dz81-nft-ruleset-golden.txt" 2>&1)"; then
        echo "  [U4/i] ok: 节点真实规则集过 ParseNftRuleset($out)——外部规则并存枚举证据在案"
      else
        echo "  [U4/i] 登记: 节点规则集解析失败(形态漂出钉定文法,managed/external 归属腿的输入证据):$out"
      fi
    else
      echo "  [U4/i] 登记: 节点规则集为空(nft -a list ruleset 无输出)——枚举面空集形态如实"
    fi
  else
    echo "  [U4/i] 登记: 节点缺 nft——枚举面缺席形态如实(域侧 SourceErrs['firewall'] 同因)"
  fi

  echo "  [U4] 判词: $u4"
  [ "$u4" = PASS ] || verdict=FAIL
fi

# ── U5:network.link.mtu 真改真读回 + 复原 + 词界三负臂(naslo-dz8.4)──
echo "== U5:MTU 腿(设 9000 读回→复原;ether 界/词法界/设备缺席三负臂)=="
r 'sudo ip netns del dz81u5 >/dev/null 2>&1 || true'
r 'sudo ip netns add dz81u5 && sudo ip netns exec dz81u5 ip link set lo up'
r 'sudo ip netns exec dz81u5 ip link add eth9 type dummy'
r 'sudo ip netns exec dz81u5 ip link add eth10 mtu 1500 type veth peer name eth10p'
echo "-- netns 内第三 helper 实例(独立 socket,同 -allow-uid 999 形状)--"
r 'sudo sh -c "ip netns exec dz81u5 /tmp/dz81-nas-helper -socket /run/naslo/dz81/helper-u5.sock -allow-uid 999 -ip-tool /usr/sbin/ip > /tmp/dz81-helper-u5.log 2>&1 & echo helper-u5-started"'
u5_up=0
for i in $(seq 1 20); do
  if r 'sudo test -S /run/naslo/dz81/helper-u5.sock' >/dev/null 2>&1; then u5_up=1; break; fi
  sleep 1
done
if [ "$u5_up" -ne 1 ]; then
  echo "  [U5] BROKEN: helper-u5 socket 未出现(启动日志如下)"; r 'sudo cat /tmp/dz81-helper-u5.log' | sed 's/^/    /'
  verdict=FAIL
else
  r 'sudo chmod 755 /run/naslo/dz81'
  r 'sudo chmod 666 /run/naslo/dz81/helper-u5.sock'
  u5=PASS
  drv5="sudo -u naslo env XDG_RUNTIME_DIR=/run/user/999 /tmp/dz81-driver -call /run/naslo/dz81/helper-u5.sock"
  nson5='sudo ip netns exec dz81u5'

  echo "-- [U5/bounds] minmtu/maxmtu 键采档(dummy 0/0 不设限 vs ether 68/65535)——域词界 1..INT_MAX 的实证 --"
  r "$nson5 ip -d link show dev eth9  | grep -o 'minmtu [0-9]* maxmtu [0-9]*'" | sed 's/^/  dummy eth9 : /'
  r "$nson5 ip -d link show dev eth10 | grep -o 'minmtu [0-9]* maxmtu [0-9]*'" | sed 's/^/  ether eth10: /'
  r "$nson5 ip -d link show > /tmp/dz81-u5-detail-bounds.txt"
  scp -q "${SSH_OPTS[@]}" "$remote:/tmp/dz81-u5-detail-bounds.txt" "$build/resample/detail-u5-bounds.txt"

  echo "-- [U5/a] network.link.mtu 设 9000(admin DOWN 的 dummy 照常受理)→ 读回 --"
  if r "$drv5 network.link.mtu '{\"dev\":\"eth9\",\"mtu\":9000}'" | sed 's/^/    receipt: /' \
     && r "$nson5 ip link show dev eth9" | grep -q 'mtu 9000'; then
    echo "  [U5/a] ok: mtu 9000 已生效且读回坐实(exit 0 不是证据,读回才是)"
  else
    echo "  [U5/a] BROKEN: mtu 设定未在读回坐实"; u5=FAIL
  fi

  echo "-- [U5/a-neg] ether 设备专属上界越界拒(veth max 65535;内核/iproute2 客户端门 exit 2)→ 读回不变 --"
  if out="$(r "$drv5 network.link.mtu '{\"dev\":\"eth10\",\"mtu\":65536}'" 2>&1)"; then
    echo "  [U5/a-neg] BROKEN: golden 内核竟接受 ether mtu 65536(本机钉定形态不复现):[$out]"
    echo "  [U5/a-neg] 域侧「设备专属界归内核裁决」的注释需按本证据回调"; u5=FAIL
  elif echo "$out" | grep -q 'dial unix'; then
    echo "  [U5/a-neg] BROKEN: helper 不可达(环境事故,不是内核裁决):[$out]"; u5=FAIL
  else
    echo "  [U5/a-neg] ok: 越界拒如实上报(逐字:$(echo "$out" | head -c 220))"
    if echo "$out" | grep -q 'greater than device maximum'; then
      echo "  [U5/a-neg] ok: 拒绝词形含 greater than device maximum(实机钉定词形复核在案)"
    else
      echo "  [U5/a-neg] 登记: 拒绝词形漂移(逐字已存档,不判 FAIL)"
    fi
    r "$nson5 ip link show dev eth10" | grep -q 'mtu 1500' \
      && echo "  [U5/a-neg] ok: 拒后零效应(eth10 mtu 仍 1500)" \
      || { echo "  [U5/a-neg] BROKEN: 拒后有效应"; u5=FAIL; }
  fi

  echo "-- [U5/b] 词法上界越界拒(helper 前门 NETWORK_MTU_OUT_OF_RANGE;INT_MAX 解析上界,零 spawn)→ 读回不变 --"
  if out="$(r "$drv5 network.link.mtu '{\"dev\":\"eth9\",\"mtu\":2147483648}'" 2>&1)"; then
    echo "  [U5/b] BROKEN: 词法越界竟受理:[$out]"; u5=FAIL
  elif echo "$out" | grep -q 'dial unix'; then
    echo "  [U5/b] BROKEN: helper 不可达(环境事故):[$out]"; u5=FAIL
  else
    echo "  [U5/b] ok: 前门拒绝(逐字:$(echo "$out" | head -c 220))"
    r "$nson5 ip link show dev eth9" | grep -q 'mtu 9000' \
      && echo "  [U5/b] ok: 拒后零效应(eth9 mtu 仍 9000)" \
      || { echo "  [U5/b] BROKEN: 拒后有效应"; u5=FAIL; }
  fi

  echo "-- [U5/c] 设备缺席拒(Cannot find device;观察到的失败终态)——"
  if out="$(r "$drv5 network.link.mtu '{\"dev\":\"nope9\",\"mtu\":1500}'" 2>&1)"; then
    echo "  [U5/c] BROKEN: 不存在设备竟成功:[$out]"; u5=FAIL
  elif echo "$out" | grep -q 'dial unix'; then
    echo "  [U5/c] BROKEN: helper 不可达(环境事故):[$out]"; u5=FAIL
  else
    echo "  [U5/c] ok: 缺席拒如实上报(逐字:$(echo "$out" | head -c 200))"
  fi

  echo "-- [U5/d] 复原:mtu 1500 → 读回(回退反演的真机腿:改回 before 值)--"
  if r "$drv5 network.link.mtu '{\"dev\":\"eth9\",\"mtu\":1500}'" | sed 's/^/    receipt: /' \
     && r "$nson5 ip link show dev eth9" | grep -q 'mtu 1500'; then
    echo "  [U5/d] ok: 复原坐实(9000→1500,回退行 ip link set dev eth9 mtu 1500 同一词形)"
  else
    echo "  [U5/d] BROKEN: 复原未坐实"; u5=FAIL
  fi

  echo "  [U5] 判词: $u5"
  [ "$u5" = PASS ] || verdict=FAIL
fi

# ── 清场 ──────────────────────────────────────────────────────────────────
echo "-- 清场(helper/netns/节点临时件)--"
r 'sudo pkill -f 'dz81-nas[-]helper' >/dev/null 2>&1 || true'
r 'sudo ip netns del dz81u5 >/dev/null 2>&1 || true'
r 'sudo ip netns del dz81u4 >/dev/null 2>&1 || true'
r 'sudo ip netns del dz81u3 >/dev/null 2>&1 || true'
r 'sudo ip netns del dz81u2 >/dev/null 2>&1 || true'
r 'sudo ip netns del dz81u2v6 >/dev/null 2>&1 || true'
r 'sudo ip netns list' | sed 's/^/  netns-left: /' || true
r 'sudo rm -f /tmp/dz81-driver /tmp/dz81-nas-helper /tmp/dz81-*.txt /tmp/dz81-helper.log /tmp/dz81-helper-u4.log /tmp/nas-helper'
r 'sudo rm -rf /run/naslo/dz81'

echo "log: $log"
echo "evidence: $build/(重采原样+归一+diff)、testdata 对照见 $repo/internal/domain/network/testdata/"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (U1 版本核验 + U2 五态重采同构 + U3 addr/route 四动作 + U4 link 四动作/quirk 钉序/primary 时机/golden -d + U5 MTU 真改真读回/复原/词界三负臂, node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字证据见上与 $build/) =="
fi
[ "$verdict" = PASS ]
