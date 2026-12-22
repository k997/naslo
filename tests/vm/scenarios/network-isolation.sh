#!/usr/bin/env bash
# naslo-6xx.7 场景:集成应用网络隔离实证(真实部署 VM 腿,四腿逐字判词)。
#
# 实证对象(docs/integrated-apps/README §11.3 逐字;票 naslo-6xx.7;架构
# §7 用户 2026-10-06 裁决"选 C"+跨应用 nftables 隔离,architecture.md
# :314-316):
#   - 官方托管 Jellyfin/Immich 无独立 LAN/公网数据入口:后端发布面只绑
#     127.0.0.1(contentd→后端私有通路;两进程形态 naslo-mht4,官方应用
#     专用数据入口归 contentd 的 API 面),LAN 任何时刻不可直连后端;
#   - contentd 停止时官方数据入口不可用,且不存在
#     直连回退(后端可继续运行,不做容器生命周期联动);
#   - 跨应用网络默认互不可达:节点受控 nftables 在实际承载转发的
#     rootless netns 内成对 drop(规则集由 internal/platform/appnet 重铸,
#     本脚本零转抄;写后读回对账,不能确认隔离即 FAIL=fail-closed);
#   - 端口扫描证明后端业务端口不可直连;抓包证明声明端口外零流量。
#
# 隔离模型依据(commit 732c598 + 用户 2026-10-06 裁决):integrations/
# {jellyfin,immich}/compose.go「每应用一个显式 compose 网络(app)+
# 发布面只绑 127.0.0.1」;internal/platform/appnet 的成对 drop 规则集与
# 读回对账是隔离的实施面;integrations/{jellyfin,immich}/
# network_isolation_test.go 的断言矩阵是本脚本在真机引擎上复验的清单
# (网络成员恰一张声明网、发布面恰为声明端口、跨应用 HTTP/TCP 交叉
# 不可达、同网正探钉「在听」前提、wget 词面三分类、nc -z TCP 面)。本
# 脚本不转抄策展字节:compose 原文、端口/镜像常量与 nft 规则集在运行时
# 由宿主 go run 临时渲染器(单文件 _netiso-render.go,go 工具 ./... 不
# 收录 _ 文件)直接从上述 Go 源导出——一个事实一个归属,脚本零转抄。
#
# 四腿(每腿 PASS/FAIL 逐字判词,总判词 VERDICT):
#   腿1  sudo systemctl stop contentd 后:官方数据入口不可用(不回退直连)。
#        入口面 = contentd 的 API 监听面(节点 loopback curl):随 contentd 停止
#        不可达;同时后端发布口(127.0.0.1 绑定)从 LAN vantage 不可直连
#        ——「直连回退」形态零容忍;后端 loopback 私有通路仍可答 = 后端
#        继续运行的裁决事实(日志登记,非失败)。绑定面自适应:节点上有
#        nas-manager 托管的官方应用(compose 项目容器名 nas-<16hex>-…-1 在场)
#        则绑定其发布口;否则绑定本脚本自建栈(引擎事实同构:策展字节
#        的发布形状一致),判词行标注绑定面。
#   腿2  容器网络侧抓包(tcpdump -i any,BPF 过滤两张应用网子网)+ 宿主
#        vantage 端口扫描:探测窗口内,凡「dst 在应用网内、src 在网外、
#        dport 不在该网声明面」的 TCP 包 = 绕过泄露(零容忍);LAN 侧仅
#        contentd 入口面所在,后端端口(5432/6379/3003 与声明发布口)一律
#        不可直连。判读用 tcpdump BPF 在节点侧完成(零 bash 解析),命中
#        行与全量 TCP 文本逐字存档。
#   腿3  跨应用网络隔离(成对 drop)实证:正探捕获先证——enforcement 前
#        对跨网面各探一次并逐字登记(rootless 引擎默认可达 = 修前红形态,
#        不可达 = 引擎已自带隔离;登记非断言),随后由生产 Ensure 缝
#        (naslo-ufl 移交本轮的正臂)投放并读回对账:静态驱动在节点以
#        internal/managercore/appswiring.go 同接线执行
#        appnet.RegisterExecClass→Seal→appnet.Ensure(ExecRunFunc;读在场
#        →删→整批写→读回对账,幂等
#        整铸,零宿主 root),驱动另印 list table 读回经渲染器 verify
#        模式独立对账(不能确认 = FAIL);同网正探复验仍可达(探测方法
#        在 enforcement 下仍能捕获连通,否定断言非平凡),跨应用 wget
#        三分类 + nc 五行矩阵全部不可达,保留面可用(应用出网 ICMP、
#        loopback 私有通路)。
#   腿4  sudo systemctl start contentd 后:contentd active 且入口面应答、官方数据
#        入口恢复可达;LAN 面保持关闭(入口恢复 ≠ 直连回退恢复)。
#
# 部署面:脚本在节点上自建真实策展栈(三组部署面:jellyfin 单容器栈、
# immich 四服务栈 server/ML/database/redis、alpine 探针面——探针 --rm 随用
# 随清)。引擎运行时发现:docker 在场用 docker;否则 rootless podman
# (XDG_RUNTIME_DIR 前缀,同 tests/vm/scripts/lib.sh:617 的就绪判据)。
# compose provider 在场走 compose(策展字节忠实,网络名 <project>_app);
# 不在场则按策展声明逐面 run 复刻(显式唯一应用网 + 仅声明发布端口,
# redis healthcheck 省略,隔离面不受影响;模式记入日志)。部署后按引擎读回
# 断言(不信任声明转抄):每容器恰挂一张声明网、发布面恰为声明端口。
# 跑完引擎 rm -f/down 清容器与网络,容器身份写盘的 bind 数据面经探针容器
# purge(root/映射属主文件 naslab 删不动),工作目录整体删除;场景安装的
# tcpdump remove --purge;contentd 恢复启动态;lab 回归发现时电源态。
#
# 前置(脚本逐项 fail-closed 检查,缺任一即停,不做半途假跑):
#   - 宿主机:go(渲染策展声明)、ssh/scp、curl 或 wget;
#   - 节点:nas-app 档 golden(容器引擎就绪)、两进程栈已 deploy(systemd 单元
#     且 active);引擎镜像缓存已含 jellyfin:12.1.0、immich v3.2.4 栈
#     (immich-server / machine-learning / postgres-vectorchord / valkey)、
#     alpine:3.20(逐面核对,缺则停,不拉外网——竖切纪律);
#   - tcpdump:节点缺则受控安装(sudo apt-get install -y tcpdump,输出逐字
#     存档;跑完 remove --purge 恢复);装不上则腿2 FAIL(environment)。
# 预计时长:约 10~30 分钟(immich server 首启迁移预算 12 分钟;镜像全在
# 缓存、栈健康时约 8~12 分钟)。
#
# 红线:本场景是长耗时真实部署场景,执行需用户指令——
#   NASLO_NETISO_ACK=yes tests/vm/scenarios/network-isolation.sh [nas-a]
# 未带 ACK 环境变量时拒绝执行(exit 2)。脚本自带 up/down 周期:lab 发现
# 关机则 ./vm up、结束时回归关机态;lab 已在运行则不动电源态。
# 日志与证据逐字存档 tests/vm/build/(取证纪律:无证据不归因)。
set -euo pipefail

# ── 执行门:需用户指令 ────────────────────────────────────────────────────
if [ "${NASLO_NETISO_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景为长耗时真实部署场景(contentd 启停 + 真实容器栈 + 抓包)。"
  echo "执行需用户指令:NASLO_NETISO_ACK=yes tests/vm/scenarios/network-isolation.sh [nas-a]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-a}"
ts="$(date +%Y%m%d-%H%M%S)"
# trap(cleanup)引用的全部变量先初始化:早期 exit 时 cleanup 不得被 set -u 绊倒。
MODE=""; proj=""; jfnet=""; icnet=""
jf_cont=""; ic_server=""; ic_ml=""; ic_db=""; ic_redis=""
ISO_TABLE=""; nft_bin=""; netns_path=""; iso_enter=""
pcap="/tmp/naslo-netiso-$ts.pcap"; installed_tcpdump=0
build="$vm_dir/build/netiso-$ts"
log="$vm_dir/build/network-isolation-$ts.log"
mkdir -p "$build"

cd "$vm_dir"

# 全程逐字存档(echo 与远端输出一并不经转述进日志)。
exec > >(tee "$log") 2>&1

echo "== scenario network-isolation (naslo-6xx.7), node: $node, ts: $ts =="

# ── 宿主机前置 ───────────────────────────────────────────────────────────
for t in go ssh scp; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done
lan_open() { (: < "/dev/tcp/$1/$2") >/dev/null 2>&1; }

# ── lab 电源态(单 lab 纪律:已在运行不重复 up,结束时恢复发现态)─────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
  ./vm up
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
./vm identity "$node" || true

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

# ── 引擎发现与镜像缓存核对(fail-closed,任何变更发生之前)─────────────────
ENG="$(./vm exec "$node" 'if command -v docker >/dev/null 2>&1; then echo docker; else echo "env XDG_RUNTIME_DIR=/run/user/\$(id -u) podman"; fi' | tail -1 | tr -d '\r')"
echo "engine: $ENG"
./vm exec "$node" "$ENG info --format ok" >/dev/null \
  || { echo "引擎不可达 — 前置不满足(需 nas-app 档节点:./vm up --profile app),停"; exit 2; }

remote_home="$(./vm exec "$node" 'echo $HOME' | tail -1 | tr -d '\r')"
remote_dir="$remote_home/naslo-netiso-$ts"

# ── 策展真相渲染(宿主 go run,唯一出处 = integrations/ + appnet Go 源)─────
cat > "$vm_dir/build/_netiso-render.go" <<'RENDER_EOF'
package main

// _netiso-render.go — tests/vm/scenarios/network-isolation.sh 的运行时渲染器
// (临时产物,build/ 不入 git;文件名 _ 前缀,go 工具 ./... 不收录)。
// 唯一职责:从 integrations/{jellyfin,immich} 与 internal/platform/appnet
// 的 Go 源导出策展 compose 原文、常量与跨应用隔离规则集,供场景脚本在
// 节点部署与实施。脚本零转抄。
//
// 三个模式:
//   render <outdir> <jfDataDir> <icDataDir>   策展 compose 原文 + 常量
//   iso    <outdir> <subnet...>               appnet 规则集 → iso-apply.nft
//   verify <subnet...>  <list-output-file>    nft list table 读回对账
//                                             (appnet.VerifyReadback;
//                                             不可确认 exit 3 = fail-closed)

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/platform/appnet"
	"naslo/integrations/immich"
	"naslo/integrations/jellyfin"
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "render:", err)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die(fmt.Errorf("usage: netiso-render render|iso|verify ..."))
	}
	switch os.Args[1] {
	case "render":
		if len(os.Args) != 5 {
			die(fmt.Errorf("usage: render <outdir> <jfDataDir> <icDataDir>"))
		}
		renderCurated(os.Args[2], os.Args[3], os.Args[4])
	case "iso":
		if len(os.Args) < 4 {
			die(fmt.Errorf("usage: iso <outdir> <subnet...>"))
		}
		renderIso(os.Args[2], os.Args[3:])
	case "verify":
		if len(os.Args) < 4 {
			die(fmt.Errorf("usage: verify <subnet...> <list-output-file>"))
		}
		verifyIso(os.Args[2:len(os.Args)-1], os.Args[len(os.Args)-1])
	default:
		die(fmt.Errorf("unknown mode %q", os.Args[1]))
	}
}

func renderCurated(outdir, jfData, icData string) {
	jfDecl, err := jellyfin.Compose(jfData, "") // 媒体面可选,本场景不挂
	if err != nil {
		die(err)
	}
	icDecl, err := immich.Compose(icData, nil)
	if err != nil {
		die(err)
	}

	w := func(name, body string) {
		if err := os.WriteFile(filepath.Join(outdir, name), []byte(body), 0o600); err != nil {
			die(err)
		}
	}
	w("jellyfin-compose.yaml", jfDecl)
	w("immich-compose.yaml", icDecl)

	var facts strings.Builder
	fmt.Fprintf(&facts, "JF_IMAGE=%q\nJF_CPORT=%d\nJF_HEALTH=%q\nJF_ENVP=%q\nJF_ENVU=%q\n",
		jellyfin.Image, jellyfin.ContainerHTTPPort, jellyfin.HealthPath,
		jellyfin.EnvHostPort, jellyfin.EnvUser)
	fmt.Fprintf(&facts, "IC_IMAGE=%q\nIC_ML_IMAGE=%q\nIC_DB_IMAGE=%q\nIC_REDIS_IMAGE=%q\nIC_REDIS_CACHE=%q\n",
		immich.Image, immich.MLImage, immich.DatabaseImage, immich.RedisImage,
		strings.TrimPrefix(immich.RedisImage, "docker.io/"))
	fmt.Fprintf(&facts, "IC_CPORT=%d\nIC_MLPORT=%d\nIC_DBPORT=%d\nIC_REDISPORT=%d\nIC_PING=%q\nIC_ENVP=%q\nIC_ENVPW=%q\n",
		immich.ContainerHTTPPort, immich.MLHTTPPort, immich.DatabasePort, immich.RedisPort,
		immich.PingPath, immich.EnvHostPort, immich.EnvDBPassword)
	fmt.Fprintf(&facts, "IC_SVC_SERVER=%q\nIC_SVC_ML=%q\nIC_SVC_DB=%q\nIC_SVC_REDIS=%q\n",
		immich.ServiceServer, immich.ServiceML, immich.ServiceDatabase, immich.ServiceRedis)
	fmt.Fprintf(&facts, "ALPINE=%q\n", "alpine:3.20") // 探针镜像:两份 network_isolation_test.go 同款
	// 隔离实施面事实(表名与 nft 探测序 = internal/platform/appnet 导出面;
	// 脚本零转抄)。
	fmt.Fprintf(&facts, "ISO_TABLE=%q\n", appnet.Table)
	fmt.Fprintf(&facts, "ISO_NFTS=%q\n", strings.Join(appnet.DefaultNftPaths, " "))
	// 发布面形状从策展字节原样提取(端口行逐字;发布只绑 127.0.0.1 是
	// 裁决"选 C"的声明面——run 复刻与 compose 部署同形)。
	jfPub, err := publishSpec(jfDecl, jellyfin.EnvHostPort)
	if err != nil {
		die(err)
	}
	icPub, err := publishSpec(icDecl, immich.EnvHostPort)
	if err != nil {
		die(err)
	}
	fmt.Fprintf(&facts, "JF_PUBLISH='%s'\nIC_PUBLISH='%s'\n", jfPub, icPub)
	if err := os.WriteFile(filepath.Join(outdir, "facts.sh"), []byte(facts.String()), 0o600); err != nil {
		die(err)
	}
	fmt.Println("render: jellyfin-compose.yaml immich-compose.yaml facts.sh -> " + outdir)
}

// publishSpec 从渲染的 compose 字节提取唯一发布行(必须恰一条且绑定
// 127.0.0.1——0.0.0.0/通配发布是「LAN 直连回退」形态,渲染面即拒);
// YAML 标量的包裹引号不属于规格,剥除后输出 run 复刻可直用的形状。
func publishSpec(decl, envKey string) (string, error) {
	var found []string
	for _, line := range strings.Split(decl, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, `- "127.0.0.1:${`+envKey+`}:`) {
			found = append(found, strings.Trim(strings.TrimPrefix(t, "- "), `"`))
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("compose must declare exactly one loopback publish for ${%s}, found %d", envKey, len(found))
	}
	return found[0], nil
}

func prefixesOrDie(args []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range args {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			die(fmt.Errorf("subnet %q: %w", s, err))
		}
		out = append(out, p)
	}
	return out
}

// renderIso 把 appnet 重铸的规则集整批落盘(节点侧 `nft -f -` 的 stdin
// 字节,逐字出自 appnet.Ruleset)。
func renderIso(outdir string, subnetArgs []string) {
	rules, err := appnet.Plan(prefixesOrDie(subnetArgs))
	if err != nil {
		die(err)
	}
	path := filepath.Join(outdir, "iso-apply.nft")
	if err := os.WriteFile(path, []byte(appnet.Ruleset(rules)), 0o600); err != nil {
		die(err)
	}
	fmt.Println("iso: " + path + " (table " + appnet.Table + ", " + fmt.Sprint(len(rules)) + " rules)")
}

// verifyIso 用 appnet.VerifyReadback 对账节点侧读回(stdin 文件);不可
// 确认 exit 3(脚本按 fail-closed 判 FAIL)。
func verifyIso(subnetArgs []string, listFile string) {
	rules, err := appnet.Plan(prefixesOrDie(subnetArgs))
	if err != nil {
		die(err)
	}
	raw, err := os.ReadFile(listFile)
	if err != nil {
		die(err)
	}
	if err := appnet.VerifyReadback(rules, string(raw)); err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		os.Exit(3)
	}
	fmt.Println("verify: table " + appnet.Table + " matches the declared ruleset (" + fmt.Sprint(len(rules)) + " rules)")
}
RENDER_EOF

# go 工具不加载 _ 前缀文件(连显式路径也拒绝,实测 go run "path/_netiso-render.go"
# 报 no Go files)——运行前复制为无前缀临时名再 go run,用完即删;临时
# 副本必须落在模块树内(tests/vm/build/):渲染器 import naslo/internal/
# platform/appnet,internal 规则只放行模块内代码(/tmp 副本实测报 use of
# internal package not allowed)。_ 前缀原件留在 build/(不入 git),保证
# go ./... 永不收录;无前缀副本存在秒级即删。
render_go() { # 渲染器三模式:render|iso|verify(见 _netiso-render.go 头注)
  local tmp="$vm_dir/build/netiso-render-$RANDOM.go"
  cp "$vm_dir/build/_netiso-render.go" "$tmp" || return 1
  ( cd "$repo" && go run "$tmp" "$@" ); local rc=$?
  rm -f "$tmp"
  return $rc
}

# 腿3 的投放面是生产 Ensure 缝(naslo-ufl 移交本轮的正臂):静态驱动在
# 节点上以引擎用户身份调用 appnet.RegisterExecClass + executil.Seal +
# appnet.Ensure(ExecRunFunc)——与 internal/managercore/appswiring.go 同一
# 代码路径(两进程形态 apps 归 nas-manager;读在场→删→整批写→读回对账,
# 幂等整铸;任何一步不可证 = typed
# DEPENDENCY_BLOCKED)。驱动另印一份 list table 读回,供宿主 render_go
# verify 独立对账(双证:生产缝自身对账 + 场景独立对账)。宿主编译
# CGO_ENABLED=0 scp 进节点,零宿主 root(appnet apply.go 头注:引擎用户
# 在自己的 userns 内持有 CAP_NET_ADMIN,受控执行不提权)。
ensure_driver_bin="$vm_dir/build/netiso-ensure-driver"
build_ensure_driver() {
  local tmp="$vm_dir/build/netiso-ensure-$RANDOM.go"
  cat > "$vm_dir/build/_netiso-ensure.go" <<'ENSURE_EOF'
package main

// _netiso-ensure.go — network-isolation.sh 腿3 的生产 Ensure 缝驱动
// (临时产物,build/ 不入 git)。唯一职责:在节点上以
// internal/managercore/appswiring.go 同款接线(RegisterExecClass→Seal→
// Ensure,ExecRunFunc 为执行缝;两进程形态 apps 归 nas-manager)投放并
// 读回对账,另印一份 list table 读回供场景独立对账。
// 用法:netiso-ensure <podmanBin> <runtimeDir> <subnet...>

import (
	"context"
	"fmt"
	"net/netip"
	"os"

	"naslo/internal/executil"
	"naslo/internal/platform/appnet"
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "ensure:", err)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 4 {
		die(fmt.Errorf("usage: netiso-ensure <podmanBin> <runtimeDir> <subnet...>"))
	}
	podman, runtimeDir := os.Args[1], os.Args[2]
	var subs []netip.Prefix
	for _, s := range os.Args[3:] {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			die(fmt.Errorf("subnet %q: %w", s, err))
		}
		subs = append(subs, p)
	}
	ok, err := appnet.RegisterExecClass(podman, runtimeDir, "")
	if err != nil {
		die(err)
	}
	if !ok {
		die(fmt.Errorf("nft binary not found (DefaultNftPaths probe); isolation class not registered — fail-closed"))
	}
	executil.Seal()
	if err := appnet.Ensure(context.Background(), appnet.Config{
		PodmanBin:  podman,
		RuntimeDir: runtimeDir,
		Run:        appnet.ExecRunFunc(podman),
	}, subs); err != nil {
		die(err)
	}
	rules, err := appnet.Plan(subs)
	if err != nil {
		die(err)
	}
	fmt.Printf("ensure: OK (table %s, %d rules)\n", appnet.Table, len(rules))
	fmt.Println("----- readback -----")
	netns, err := appnet.RootlessNetnsPath(runtimeDir)
	if err != nil {
		die(err)
	}
	nft := appnet.ProbeNftBin()
	out, err := appnet.ExecRunFunc(podman)(context.Background(),
		[]string{podman, "unshare", "nsenter", "--net=" + netns, nft,
			"list", "table", "inet", appnet.Table},
		[]string{"XDG_RUNTIME_DIR=" + runtimeDir}, nil)
	if err != nil {
		die(err)
	}
	fmt.Print(out)
}
ENSURE_EOF
  cp "$vm_dir/build/_netiso-ensure.go" "$tmp" || return 1
  ( cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -buildvcs=false -o "$ensure_driver_bin" "$tmp" ); local rc=$?
  rm -f "$tmp"
  return $rc
}
render_go render "$build" "$remote_dir/jf-data" "$remote_dir/immich-data" \
  || { echo "策展渲染失败 — 前置不满足,停"; exit 2; }
# shellcheck source=/dev/null
source "$build/facts.sh"
echo "-- 策展事实(来源 integrations/ 源,渲染于运行时)--"
echo "jellyfin: $JF_IMAGE entry=${JF_CPORT} health=$JF_HEALTH"
echo "immich:   $IC_IMAGE stack(ml=$IC_ML_IMAGE db=$IC_DB_IMAGE redis=$IC_REDIS_IMAGE)"

# 镜像缓存逐面核对(docker 不认 docker.io/ 前缀、podman 认全名——多形态探测;
# podman 对 docker 官方镜像另做 library/ 规范化(alpine:3.20 落盘为
# docker.io/library/alpine:3.20),故补第四形态;缺任一即停,不拉外网)。
img_cached() {
  local listing
  listing="$(./vm exec "$node" "$ENG images --format '{{.Repository}}:{{.Tag}}'" | tr -d '\r')"
  echo "$listing" | grep -Fxq "$1" && return 0
  echo "$listing" | grep -Fxq "${1#docker.io/}" && return 0
  echo "$listing" | grep -Fxq "docker.io/$1" && return 0
  echo "$listing" | grep -Fxq "docker.io/library/${1#docker.io/}" && return 0
  return 1
}
miss=""
for img in "$JF_IMAGE" "$IC_IMAGE" "$IC_ML_IMAGE" "$IC_DB_IMAGE" "$IC_REDIS_IMAGE" "$IC_REDIS_CACHE" "$ALPINE"; do
  if img_cached "$img"; then echo "image ok: $img"; else miss="$miss $img"; fi
done
[ -z "$miss" ] || { echo "镜像缓存缺失:$miss — 前置不满足,停(不拉外网)"; exit 2; }

./vm exec "$node" "systemctl list-unit-files contentd.service --no-pager | grep -q contentd.service" \
  || { echo "节点无 contentd systemd 单元(两进程栈未部署?)— 前置不满足,停"; exit 2; }

# ── contentd 运行态与入口面(腿1/4 前置)─────────────────────────────────────
contentd_ports() { ./vm exec "$node" "sudo ss -tlnp | awk '/[\"]contentd[\"]/{print \$4}'" | tr -d '\r' | sed 's/.*://' | sort -u | grep -v '^$' || true; }
contentd_up() { [ "$(./vm exec "$node" "systemctl is-active contentd" | tr -d '\r')" = "active" ]; }
contentd_faces_answer() { local p; for p in $np_pre; do ./vm exec "$node" "curl -m 5 -s -o /dev/null http://127.0.0.1:$p/" || return 1; done; return 0; }
contentd_faces_down() { local p rc; for p in $np_pre; do rc=0; ./vm exec "$node" "curl -m 5 -s -o /dev/null http://127.0.0.1:$p/" || rc=$?; [ $rc -ne 0 ] || return 1; done; return 0; }

np_pre="$(contentd_ports)"
[ -n "$np_pre" ] || { echo "未发现 contentd 监听口(contentd 未运行?)— 腿1/4 前置不满足,停"; exit 2; }
contentd_up || { echo "contentd 非 active — 腿1/4 前置不满足,停"; exit 2; }
contentd_faces_answer || { echo "contentd 监听口不响应 — 腿1/4 前置不满足,停"; exit 2; }
echo "contentd listening faces: $(echo "$np_pre" | tr '\n' ' ')"

# ── 腿1 绑定面发现(托管优先,自建兜底)───────────────────────────────────
managed="$(./vm exec "$node" "$ENG ps -a --format '{{.Names}}' | grep -E '^nas-[0-9a-f]{16}.*-(jellyfin|immich-server)-1$' || true" | tr -d '\r')"
managed="$(echo "$managed" | grep -v '^$' || true)"
if [ -n "$managed" ]; then
  echo "腿1/4 绑定面:nas-manager 托管实例在场(托管 compose 容器:$(echo "$managed" | tr '\n' ' '))"
else
  echo "腿1/4 绑定面:无 nas-manager 托管官方应用 — 绑定本脚本自建栈(判词标注 self-built,不归因产品)"
fi

# ── 现场恢复函数 + trap(必须先于任何资源创建;部署中途 abort 也要清理)────
cleanup() {
  set +e
  ./vm exec "$node" "sudo pkill -INT -x tcpdump >/dev/null 2>&1" || true
  ./vm exec "$node" "sudo rm -f '$pcap'" >/dev/null 2>&1 || true
  if [ -n "$MODE" ]; then
    if [ "$MODE" = compose ]; then
      ./vm exec "$node" "cd '$remote_dir' && rm -f .env && $ENG compose -f jellyfin-compose.yaml -p ${proj}-jf down --volumes" >/dev/null 2>&1
      ./vm exec "$node" "cd '$remote_dir' && $ENG compose -f immich-compose.yaml -p ${proj}-ic down --volumes" >/dev/null 2>&1
    else
      ./vm exec "$node" "$ENG rm -f '$jf_cont' '$ic_server' '$ic_ml' '$ic_db' '$ic_redis'" >/dev/null 2>&1
      ./vm exec "$node" "$ENG network rm '$jfnet' '$icnet'" >/dev/null 2>&1
    fi
    # 容器身份写盘面(root/映射属主)naslab 删不动 — 探针容器 purge(go 测试同款)。
    ./vm exec "$node" "$ENG run --rm -v '$remote_dir':/purge '$ALPINE' rm -rf /purge/jf-data /purge/immich-data" >/dev/null 2>&1
  fi
  # 隔离表随场景退场(best-effort;表随应用网生命周期管理,不留残留)。
  if [ -n "$ISO_TABLE" ] && [ -n "$nft_bin" ] && [ -n "$iso_enter" ]; then
    ./vm exec "$node" "$iso_enter $nft_bin delete table inet $ISO_TABLE" >/dev/null 2>&1 || true
  fi
  # sudo:postgres 等以容器内身份写库的文件落在 subuid 区,naslab 本尊删不动。
  ./vm exec "$node" "sudo rm -rf '$remote_dir'" >/dev/null 2>&1
  if ! contentd_up; then
    echo "-- 现场恢复:contentd 回归启动态 --"
    ./vm exec "$node" "sudo systemctl start contentd"
  fi
  if [ "$installed_tcpdump" -eq 1 ]; then
    echo "-- 现场恢复:卸载场景安装的 tcpdump --"
    ./vm exec "$node" "sudo apt-get remove --purge -y tcpdump"
  fi
  if [ "$was_down" -eq 1 ]; then ./vm down; fi
}
trap cleanup EXIT

# ── 端口与凭据(节点实况选空闲口;口令文法 = immich.ValidateDBPassword 钉形)─
free_port() {
  local p
  while :; do
    p=$((20000 + RANDOM % 20000))
    if ! ./vm exec "$node" "ss -tln | grep -q ':$p '"; then echo "$p"; return; fi
  done
}
jport="$(free_port)"; iport="$(free_port)"
[ "$jport" != "$iport" ] || iport="$(free_port)"
dbpw="$(head -c 256 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 24)"
echo "declared entry faces: jf=$jport immich=$iport(宿主发布,节点空闲口实选)"

# ── 装配材料上节点(.env 0600:凭据载体面同生产规,6xx.3 注入裁决)──────────
scp "${SSH_OPTS[@]}" "$build/jellyfin-compose.yaml" "$build/immich-compose.yaml" "$remote:/tmp/" >/dev/null
./vm exec "$node" "mkdir -p '$remote_dir' && mv /tmp/jellyfin-compose.yaml /tmp/immich-compose.yaml '$remote_dir/'"
node_uid="$(./vm exec "$node" 'id -u' | tr -d '\r')"
node_gid="$(./vm exec "$node" 'id -g' | tr -d '\r')"
# 容器身份按引擎翻译(策展 user: 形状不动,值 = 安装动词的显式声明):
# rootful docker 的 uid:gid 即宿主身份,bind 属主可写(6xx.6 实测语义);
# rootless podman 的 uid:gid 落在 subuid 区(实测 1000:1000 写 /config 被拒
# exit 139),容器 root 才映射到引擎用户本尊——宿主侧文件属主同样是引擎
# 用户,与策展意图(数据面属主=引擎身份,可删可备份)一致。
case "$ENG" in
  *podman*) jf_user="0:0" ;;
  *)        jf_user="$node_uid:$node_gid" ;;
esac
./vm exec "$node" "printf '%s\n' '$JF_ENVP=$jport' '$JF_ENVU=$jf_user' > '$remote_dir/jellyfin.env' && chmod 600 '$remote_dir/jellyfin.env'"
./vm exec "$node" "printf '%s\n' '$IC_ENVP=$iport' '$IC_ENVPW=$dbpw' > '$remote_dir/immich.env' && chmod 600 '$remote_dir/immich.env'"
./vm exec "$node" "mkdir -p '$remote_dir/jf-data/config' '$remote_dir/jf-data/cache' '$remote_dir/immich-data/database' '$remote_dir/immich-data/model-cache'"

# ── 部署:compose provider 在场走 compose(策展字节);否则 run 逐面复刻 ────
proj="nas-$(head -c 8 /dev/urandom | od -An -tx1 | tr -d ' \n')"
jf_cont="${proj}-jf-jellyfin-1"
ic_server="${proj}-ic-immich-server-1"; ic_ml="${proj}-ic-immich-machine-learning-1"
ic_db="${proj}-ic-database-1"; ic_redis="${proj}-ic-redis-1"

if ./vm exec "$node" "$ENG compose version >/dev/null 2>&1"; then
  MODE=compose
  jfnet="${proj}-jf_app"; icnet="${proj}-ic_app"   # compose 5.0.2 钉死 <project>_<key>;仍以引擎读回为准
  echo "deploy: compose provider 在场,按策展字节装配"
  ./vm exec "$node" "cd '$remote_dir' && cp jellyfin.env .env && $ENG compose -f jellyfin-compose.yaml -p ${proj}-jf up -d" \
    || { echo "jellyfin compose up 失败 — 部署面不成立,停(逐字输出见上)"; exit 2; }
  ./vm exec "$node" "cd '$remote_dir' && mv immich.env .env && $ENG compose -f immich-compose.yaml -p ${proj}-ic up -d" \
    || { echo "immich compose up 失败 — 部署面不成立,停(逐字输出见上)"; exit 2; }
  ./vm exec "$node" "rm -f '$remote_dir/.env'"
else
  MODE=run
  jfnet="${proj}-jfnet"; icnet="${proj}-icnet"
  echo "deploy: 引擎无 compose provider — 按策展声明逐面 run 复刻(显式唯一应用网 + 发布面按策展字节只绑 127.0.0.1;redis healthcheck 省略,隔离面不受影响)"
  # 发布面规格 = 策展字节原样(facts 的 JF_PUBLISH/IC_PUBLISH,形如
  # 127.0.0.1:${JELLYFIN_PORT}:8096),插值变量换成本轮实选空闲口——
  # 零转抄:${ENV} → 端口是唯一改写。
  jf_pub_run="${JF_PUBLISH//\$\{$JF_ENVP\}/$jport}"
  ic_pub_run="${IC_PUBLISH//\$\{$IC_ENVP\}/$iport}"
  case "$jf_pub_run,$ic_pub_run" in
    127.0.0.1:*,127.0.0.1:*) : ;;
    *) echo "发布面规格不是 127.0.0.1 绑定($jf_pub_run / $ic_pub_run)— 策展声明违背选 C 裁决,停"; exit 2 ;;
  esac
  ./vm exec "$node" "$ENG network create '$jfnet'" || { echo "网络创建失败,停"; exit 2; }
  ./vm exec "$node" "$ENG network create '$icnet'" || { echo "网络创建失败,停"; exit 2; }
  # compose 的服务名 DNS 在 run 复刻里以 --network-alias 等价复刻:server 按
  # 服务名(IC_SVC_DB=database 等)解析依赖,无别名即 getaddrinfo ENOTFOUND。
  ./vm exec "$node" "$ENG run -d --name '$ic_db' --network '$icnet' --network-alias '$IC_SVC_DB' -e POSTGRES_PASSWORD=$dbpw -e POSTGRES_USER=postgres -e POSTGRES_DB=immich -e POSTGRES_INITDB_ARGS=--data-checksums --shm-size=128mb -v '$remote_dir/immich-data/database:/var/lib/postgresql/data' '$IC_DB_IMAGE'" >/dev/null || { echo "database 启动失败,停"; exit 2; }
  ./vm exec "$node" "$ENG run -d --name '$ic_redis' --network '$icnet' --network-alias '$IC_SVC_REDIS' '$IC_REDIS_IMAGE'" >/dev/null || { echo "redis 启动失败,停"; exit 2; }
  ./vm exec "$node" "$ENG run -d --name '$ic_ml' --network '$icnet' --network-alias '$IC_SVC_ML' -v '$remote_dir/immich-data/model-cache:/cache' '$IC_ML_IMAGE'" >/dev/null || { echo "ML 启动失败,停"; exit 2; }
  ./vm exec "$node" "$ENG run -d --name '$ic_server' --network '$icnet' --network-alias '$IC_SVC_SERVER' -p '$ic_pub_run' -e DB_PASSWORD=$dbpw -v '$remote_dir/immich-data:/data' '$IC_IMAGE'" >/dev/null || { echo "immich server 启动失败,停"; exit 2; }
  ./vm exec "$node" "$ENG run -d --name '$jf_cont' --network '$jfnet' -p '$jf_pub_run' --user $jf_user -v '$remote_dir/jf-data/config:/config' -v '$remote_dir/jf-data/cache:/cache' '$JF_IMAGE'" >/dev/null || { echo "jellyfin 启动失败,停"; exit 2; }
fi
echo "deploy mode: $MODE"

# ── 部署面读回断言(network_isolation_test.go 断言一/二真机复验)──────────
echo "-- 部署面读回:网络成员恰一张声明网、发布面恰为声明端口(引擎事实,非声明转抄)--"
deploy_ok=1
netof() { ./vm exec "$node" "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Networks | keys[]'" | tr -d '\r' | grep -v '^$' || true; }
pubof() { ./vm exec "$node" "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Ports | to_entries[] | select(.value != null and (.value|length)>0) | .key'" | tr -d '\r' | grep -v '^$' || true; }
declare -A want_net=( ["$jf_cont"]="$jfnet" ["$ic_server"]="$icnet" ["$ic_ml"]="$icnet" ["$ic_db"]="$icnet" ["$ic_redis"]="$icnet" )
for c in "$jf_cont" "$ic_server" "$ic_ml" "$ic_db" "$ic_redis"; do
  nets="$(netof "$c")"
  if [ "$(echo "$nets" | grep -c .)" -eq 1 ] && [ "$nets" = "${want_net[$c]}" ]; then
    echo "  net ok: $c -> $nets"
  else
    echo "  net BROKEN: $c -> [$nets](want ${want_net[$c]})"; deploy_ok=0
  fi
done
chk_pub() { # $1=容器 $2=期望发布面(空=零发布;EXPOSE≠发布,null 绑定不算)
  got="$(pubof "$1")"
  if [ "$got" = "$2" ]; then echo "  pub ok: $1 -> [${got:-无}]"; else echo "  pub BROKEN: $1 -> [$got](want [$2])"; deploy_ok=0; fi
}
chk_pub "$jf_cont" "${JF_CPORT}/tcp"
chk_pub "$ic_server" "${IC_CPORT}/tcp"
chk_pub "$ic_ml" ""
chk_pub "$ic_db" ""
chk_pub "$ic_redis" ""
[ "$deploy_ok" -eq 1 ] || echo "部署面读回存在 BROKEN — 相关腿按 FAIL 判(证据逐字在上)"

# ── 等待稳态 + 同网正探钉「在听」(否定断言的非平凡前提)──────────────────
wait_running() { # $1=容器(预算 180s,go 测试 waitRunning 同款:Running=true 且 Restarting=false)
  local i=0 st
  while [ $i -lt 180 ]; do
    st="$(./vm exec "$node" "$ENG inspect '$1' | jq -r '.[0] | \"\(.State.Running)|\(.State.Restarting)\"'" | tr -d '\r')"
    [ "$st" = "true|false" ] && return 0
    sleep 2; i=$((i+2))
  done
  return 1
}
for c in "$jf_cont" "$ic_db" "$ic_redis" "$ic_ml" "$ic_server"; do
  wait_running "$c" || { echo "容器未达稳态运行:$c — 部署面不成立,停"; exit 2; }
done
echo "5 容器全部稳态运行"

cip() { ./vm exec "$node" "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Networks[\"$2\"].IPAddress'" | tr -d '\r'; }
jip="$(cip "$jf_cont" "$jfnet")"; sip="$(cip "$ic_server" "$icnet")"
mip="$(cip "$ic_ml" "$icnet")"; dip="$(cip "$ic_db" "$icnet")"; rip="$(cip "$ic_redis" "$icnet")"
echo "addresses: jf=$jip server=$sip ml=$mip db=$dip redis=$rip"

# HTTP 面探测:wget 词面三分类(network_isolation_test.go probeHTTP 同款)。
probe_http() { # $1=net $2=ip $3=port $4=path → "类别|原文"
  local out
  if out="$(./vm exec "$node" "$ENG run --rm --network '$1' '$ALPINE' wget -T 5 -q -O - 'http://$2:$3$4' 2>&1")"; then
    echo "REACH|$out"; return 0
  fi
  case "$out" in
    *"download timed out"*|*"can't connect to remote host"*) echo "UNREACH|$out"; return 0 ;;
    *"error getting response"*|*"server returned error"*) echo "REACH|$out"; return 0 ;;
    *) echo "DEFECT|$out"; return 1 ;;
  esac
}
probe_tcp() { ./vm exec "$node" "$ENG run --rm --network '$1' '$ALPINE' nc -z -w 3 '$2' '$3'" >/dev/null 2>&1; }
wait_http() { # $1=net $2=ip $3=port $4=path $5=预算秒
  local i=0 r
  while [ $i -lt "$5" ]; do
    r="$(probe_http "$1" "$2" "$3" "$4" || true)"
    [ "${r%%|*}" = REACH ] && { echo "  listening: $2:$3$4"; return 0; }
    sleep 3; i=$((i+3))
  done
  echo "  NEVER-LISTENING: $2:$3$4 last=[$r]"; return 1
}
echo "-- 同网正探(目标在听前提;server 首启迁移预算 12min,ML/jf 5min,db/redis nc 3min)--"
setup_ok=1
wait_http "$jfnet" "$jip" "$JF_CPORT" "$JF_HEALTH" 300 || setup_ok=0
wait_http "$icnet" "$sip" "$IC_CPORT" "$IC_PING" 720 || setup_ok=0
wait_http "$icnet" "$mip" "$IC_MLPORT" "/ping" 300 || setup_ok=0   # ML /ping:immich 包 network_isolation_test.go 同款路径
t0=0; until probe_tcp "$icnet" "$dip" "$IC_DBPORT"; do sleep 3; t0=$((t0+3)); [ $t0 -ge 180 ] && { echo "  db:$IC_DBPORT 从未接受连接"; setup_ok=0; break; }; done
[ $t0 -lt 180 ] && echo "  listening: db $dip:$IC_DBPORT (nc)"
t0=0; until probe_tcp "$icnet" "$rip" "$IC_REDISPORT"; do sleep 3; t0=$((t0+3)); [ $t0 -ge 180 ] && { echo "  redis:$IC_REDISPORT 从未接受连接"; setup_ok=0; break; }; done
[ $t0 -lt 180 ] && echo "  listening: redis $rip:$IC_REDISPORT (nc)"
[ "$setup_ok" -eq 1 ] || echo "正探未全部通过 — 否定断言缺「在听」前提,腿3 记 FAIL(不冒充隔离证据)"

# 发布面在听佐证(waitHostDial 同款):发布只绑 127.0.0.1(选 C 裁决的
# contentd 私有通路形态),在听以「节点 loopback 拨号通 + LAN vantage 拒连」
# 双面钉出;LAN 通 = 直连回退形态在场,部署面不成立。
# 重试容错:容器迁移期可能重启一次,pasta 重绑端口存在秒级窗口,
# 单次 connect 拒绝不构成部署面不成立(实测 15:38 运行竞态)。
loop_open() { ./vm exec "$node" "(: < \"/dev/tcp/127.0.0.1/$1\") >/dev/null 2>&1"; }
dial_ok=0
for dial_attempt in 1 2 3 4 5; do
  if loop_open "$jport" && loop_open "$iport" && ! lan_open "$ip" "$jport" && ! lan_open "$ip" "$iport"; then
    dial_ok=1; break
  fi
  echo "  发布面双面未钉中(loopback 通 + LAN 拒;attempt=$dial_attempt)— 5s 后重试"
  sleep 5
done
if [ "$dial_ok" -eq 1 ]; then
  echo "发布面佐证:loopback 私有通路 jf=$jport immich=$iport 在听;LAN 面不可直连(选 C 契约)"
else
  echo "发布面佐证失败:loopback 未开放或 LAN 面开放 — 部署面不成立,停"; exit 2
fi

# ── 腿1 绑定的后端发布口(托管优先,自建兜底;两态契约同形:发布只绑
# 127.0.0.1,LAN 任何时刻不可直连,官方入口 = contentd 面)────────────────────
entry_ports=""
if [ -n "$managed" ]; then
  for c in $managed; do
    p="$(./vm exec "$node" "$ENG inspect '$c' | jq -r '.[0].NetworkSettings.Ports | [to_entries[] | select(.value != null and (.value|length)>0) | .value[0].HostPort] | unique | .[]' | head -1" | tr -d '\r')"
    [ -n "$p" ] && entry_ports="$entry_ports $p"
  done
  [ -n "$entry_ports" ] || { echo "托管实例无发布面可绑定 — 腿1 前置不满足,停"; exit 2; }
  echo "腿1 后端发布口(nas-manager 托管):$entry_ports"
else
  entry_ports=" $jport $iport "
  echo "腿1 后端发布口(self-built 自建栈,策展发布形状一致):$entry_ports"
fi
entry_lan_open() { local p; for p in $entry_ports; do lan_open "$ip" "$p" && return 0; done; return 1; }
entry_loop_open() { local p; for p in $entry_ports; do loop_open "$p" || return 1; done; return 0; }

# ── 腿1:contentd 停 → 官方数据入口不可用(不回退直连)────────────────────────
# 判词面(架构 §7 选 C 逐字):入口 = contentd 的 API 监听面,随 contentd 停止
# 不可用;后端发布口从 LAN 不可直连(直连回退形态零容忍);后端 loopback
# 私有通路仍可答 = 「后端可继续运行」的裁决事实(登记,非失败)。
echo "== 腿1:contentd stop 后官方数据入口不可用(§11.3:不回退直连)=="
leg1=PASS
echo "-- sudo systemctl stop contentd --"
stop_rc=0; ./vm exec "$node" "sudo systemctl stop contentd" || stop_rc=$?
if [ $stop_rc -ne 0 ]; then
  echo "  [leg1/a] BROKEN: systemctl stop contentd 失败(rc=$stop_rc)— 腿1 FAIL"
  leg1=FAIL
else
  sleep 2
  if contentd_up; then echo "  [leg1/a] BROKEN: contentd 仍 active"; leg1=FAIL; else echo "  [leg1/a] ok: contentd 已停止(inactive)"; fi
  if contentd_faces_down; then echo "  [leg1/b] ok: 官方数据入口(contentd 面)全部不可达:$(echo "$np_pre" | tr '\n' ' ')"; else echo "  [leg1/b] BROKEN: contentd 入口面仍应答"; leg1=FAIL; fi
fi
if entry_lan_open; then
  echo "  [leg1/c] BROKEN: contentd 停止后后端发布口 $entry_ports 从 LAN 可直连 — §11.3「回退直连」形态在场"; leg1=FAIL
else
  echo "  [leg1/c] ok: 后端发布口 $entry_ports 从 LAN 不可直连(无直连回退)"
fi
if entry_loop_open; then
  echo "  [leg1/d] ok: 后端 loopback 私有通路 $entry_ports 在听 — 后端继续运行(裁决事实,入口仍只在 contentd)"
else
  echo "  [leg1/d] 登记:后端 loopback 私有通路不接听(容器面状态,不构成腿1 断言)"
fi
echo "  腿1 判词: $leg1"

# ── 腿2 抓包窗口 + 腿3 矩阵(contentd 不在场的更硬窗口内执行)───────────────
echo "== 腿2:容器网络侧抓包(声明端口外零流量)+ 宿主端口扫描 =="
echo "== 腿3:跨应用网络矩阵复验(wget 三分类 + nc)=="
leg2=PASS; leg3=PASS

tcpdump_ok="$(./vm exec "$node" "command -v tcpdump >/dev/null 2>&1 && echo yes || echo no" | tr -d '\r')"
installed_tcpdump=0
if [ "$tcpdump_ok" != yes ]; then
  echo "-- 节点无 tcpdump,受控安装(跑完 remove --purge 恢复现场)--"
  if ./vm exec "$node" "sudo apt-get install -y tcpdump"; then
    installed_tcpdump=1; tcpdump_ok=yes
  else
    echo "  [leg2/a] tcpdump 不可得(安装失败)— 腿2 FAIL(environment,不谎报 PASS)"
    leg2=FAIL
  fi
fi

jfsub="$(./vm exec "$node" "$ENG network inspect '$jfnet' | jq -r '.[0].IPAM.Config[0].Subnet // .[0].subnets[0].subnet'" | tr -d '\r')"
icsub="$(./vm exec "$node" "$ENG network inspect '$icnet' | jq -r '.[0].IPAM.Config[0].Subnet // .[0].subnets[0].subnet'" | tr -d '\r')"
echo "capture subnets: jf=$jfsub immich=$icsub"
pcap="/tmp/naslo-netiso-$ts.pcap"

if [ "$tcpdump_ok" = yes ]; then
  # 后台抓包:无 pty 的 ssh 会话退出不杀远端后台进程;BPF 限定两张应用网。
  ./vm exec "$node" "sudo timeout --signal=INT 900 tcpdump -i any -U -s 1600 -w '$pcap' '(net $jfsub) or (net $icsub)' >/dev/null 2>&1 & echo capture started"
  sleep 2
fi

# ── 腿3 enforcement:节点 nftables 成对 drop 投放实际承载转发的 netns ────
# 转发面 = rootless netns(实机钉死:全部应用网 bridge/veth/转发都在
# $XDG_RUNTIME_DIR/containers/networks/rootless-netns/rootless-netns,归
# 引擎用户 userns 所有,`podman unshare nsenter --net=…` 即受控执行,
# 引擎用户无宿主特权;rootful docker 的跨 bridge 隔离是引擎自身链,不在
# 本投放面内)。正探捕获先证:enforcement 前跨网各探一次逐字登记(可达
# = 修前红复现,不可达 = 引擎自带隔离;登记非断言,模型断言在下)。
echo "-- enforcement 前正探(修前红证据面,登记非断言)--"
r="$(probe_http "$jfnet" "$sip" "$IC_CPORT" "$IC_PING" || true)"
echo "  [leg3/pre] jf 网 → immich server ${IC_CPORT}: ${r%%|*} | $(echo "$r" | cut -d'|' -f2- | head -c 100)"
r="$(probe_http "$icnet" "$jip" "$JF_CPORT" "$JF_HEALTH" || true)"
echo "  [leg3/pre] immich 网 → jellyfin ${JF_CPORT}: ${r%%|*} | $(echo "$r" | cut -d'|' -f2- | head -c 100)"

# 规则集渲染(宿主,appnet 零转抄)→ 节点整批投放 → 读回 → 对账;
# 任何一步不可确认 = 腿3 FAIL(fail-closed 拒启语义,架构 §7 逐字)。
nft_bin=""
for cand in $ISO_NFTS; do
  if ./vm exec "$node" "test -x '$cand'" >/dev/null 2>&1; then nft_bin="$cand"; break; fi
done
netns_path="\$XDG_RUNTIME_DIR/containers/networks/rootless-netns/rootless-netns"
iso_enter="$ENG unshare nsenter --net=$netns_path"
if [ -z "$nft_bin" ]; then
  echo "  [leg3/iso] BROKEN: 节点无 nft 二进制(探测序:$ISO_NFTS)— 不能确认隔离,腿3 FAIL(environment)"
  leg3=FAIL
elif ! render_go iso "$build" "$jfsub" "$icsub"; then
  echo "  [leg3/iso] BROKEN: appnet 规则集渲染失败(子网形状拒,fail-closed)— 腿3 FAIL"
  leg3=FAIL
else
  # 生产 Ensure 缝(naslo-ufl 移交本轮的正臂):静态驱动在节点以引擎用户
  # 身份执行 RegisterExecClass→Seal→Ensure(读在场→删→整批写→读回对账,
  # 与 managercore/appswiring.go 同代码路径(apps 归 nas-manager);appnet
# apply.go:受控执行不提权)。
  # 任何一步不可证 = typed DEPENDENCY_BLOCKED = 拒启语义。驱动另印一份
  # list table 读回,宿主 render_go verify 独立对账(双证)。
  echo "  [leg3/iso] 生产 Ensure 缝驱动(与 managercore appswiring 同接线)…"
  if ! build_ensure_driver; then
    echo "  [leg3/iso] BROKEN: Ensure 驱动编译失败 — 腿3 FAIL"
    leg3=FAIL
  else
    scp -q "${SSH_OPTS[@]}" "$ensure_driver_bin" "$remote:/tmp/netiso-ensure-driver"
    podman_abs="$(./vm exec "$node" 'command -v podman' | tail -1 | tr -d '\r')"
    set +e
    ./vm exec "$node" "/tmp/netiso-ensure-driver '$podman_abs' '/run/user/$node_uid' '$jfsub' '$icsub'" 2>&1 | tee "$build/iso-ensure.out"
    ensure_rc="${PIPESTATUS[0]}"
    set -e
    sed -n '/^----- readback -----$/,$p' "$build/iso-ensure.out" | tail -n +2 > "$build/iso-readback.txt"
    ./vm exec "$node" "rm -f /tmp/netiso-ensure-driver"
    if [ "$ensure_rc" -eq 0 ] && render_go verify "$jfsub" "$icsub" "$build/iso-readback.txt"; then
      echo "  [leg3/iso] ok: 生产 Ensure 缝投放且双证对账一致(Ensure 自身读回对账 + 场景独立对账;"
      echo "  [leg3/iso] 驱动输出/读回逐字:iso-ensure.out / iso-readback.txt)"
    else
      echo "  [leg3/iso] BROKEN: Ensure 投放/读回/对账不可确认(rc=$ensure_rc)— 拒启语义,腿3 FAIL"
      leg3=FAIL
    fi
  fi
fi

# 正探捕获先证(enforcement 在场):同网正探仍可达 = 探测方法仍能捕获
# 连通,后面五行否定断言非平凡。
probe_reach() { r="$(probe_http "$1" "$2" "$3" "$4" || true)"; [ "${r%%|*}" = REACH ]; }
if probe_reach "$jfnet" "$jip" "$JF_CPORT" "$JF_HEALTH" && probe_reach "$icnet" "$sip" "$IC_CPORT" "$IC_PING"; then
  echo "  [leg3/pos] ok: 同网正探在 enforcement 下仍可达(探测捕获能力自证)"
else
  echo "  [leg3/pos] BROKEN: 同网正探不可达 — 探测方法或保留面(栈内通信)被破坏,否定断言失去非平凡前提,腿3 FAIL"
  leg3=FAIL
fi

# 腿3 矩阵(抓包窗口内;同网正探在听前提已在 setup 逐面钉下)。
# 行格式:fromNet|dstIP|dstPort|kind|label
matrix_rows=(
  "$jfnet|$sip|$IC_CPORT|http|immich server HTTP"
  "$jfnet|$mip|$IC_MLPORT|http|immich ML HTTP"
  "$jfnet|$dip|$IC_DBPORT|tcp|immich database TCP"
  "$jfnet|$rip|$IC_REDISPORT|tcp|immich redis TCP"
  "$icnet|$jip|$JF_CPORT|http|jellyfin HTTP"
)
if [ "$setup_ok" -eq 1 ] && [ "$deploy_ok" -eq 1 ]; then :; else leg3=FAIL; fi   # 断言一/二(网络成员+发布面)是矩阵的前提面
for row in "${matrix_rows[@]}"; do
  IFS='|' read -r mnet mipdst mport mkind mlabel <<<"$row"
  if [ "$mkind" = tcp ]; then
    if probe_tcp "$mnet" "$mipdst" "$mport"; then
      echo "  [leg3] BROKEN: $mlabel($mnet → $mipdst:$mport)nc 连通 — 隔离被破坏"; leg3=FAIL
    else
      echo "  [leg3] ok: $mlabel($mnet → $mipdst:$mport)nc 不通(在听前提已钉)"
    fi
  else
    r="$(probe_http "$mnet" "$mipdst" "$mport" "/" || true)"; cls="${r%%|*}"
    case "$cls" in
      UNREACH) echo "  [leg3] ok: $mlabel($mnet → $mipdst:$mport)wget 词面=不可达(在听前提已钉)" ;;
      REACH)   echo "  [leg3] BROKEN: $mlabel($mnet → $mipdst:$mport)已连通,probe=[$(echo "$r" | cut -d'|' -f2- | head -c 120)]"; leg3=FAIL ;;
      *)       echo "  [leg3] DEFECT: $mlabel 探测词面无法分类(测试缺陷,不折算):[$r]"; leg3=FAIL ;;
    esac
  fi
done

# 保留面二:应用出网(目的在应用网外;ICMP 到节点默认网关, pasta 经宿主
# socket 转发 ICMP,实机钉出)。出网被误断 = 保留面破坏,腿3 FAIL。
# 探针容器 = 与矩阵同款 alpine vantage(jellyfin 镜像不保证带 ping)。
egw="$(./vm exec "$node" "ip route | awk '/^default/{print \$3; exit}'" | tr -d '\r')"
if [ -n "$egw" ] && ./vm exec "$node" "$ENG run --rm --network '$jfnet' '$ALPINE' ping -c 1 -W 3 '$egw'" >/dev/null 2>&1; then
  echo "  [leg3/egress] ok: 应用出网保留(jf 网容器 → $egw ICMP 通)"
else
  echo "  [leg3/egress] BROKEN: 应用出网不可用(网关 $egw 不可达)— 保留面被破坏,腿3 FAIL"
  leg3=FAIL
fi
# 保留面三:loopback 私有通路(contentd→后端受控通路)仍可用。
if loop_open "$jport" && loop_open "$iport"; then
  echo "  [leg3/priv] ok: loopback 私有通路 $jport $iport 仍在听(contentd 受控通路保留)"
else
  echo "  [leg3/priv] BROKEN: loopback 私有通路不可用 — contentd 受控通路被破坏,腿3 FAIL"
  leg3=FAIL
fi

# 宿主 vantage 端口扫描:后端端口一律 LAN 不可直连——声明发布口(旧模型
# 的「入口」)在选 C 下同样必须 LAN 关闭;LAN 可达的只有 contentd 自身入口面。
for p in $jport $iport; do
  if lan_open "$ip" "$p"; then echo "  [leg2/LAN] BROKEN: 后端发布口 $ip:$p 从 LAN 可直连 — 选 C「无独立入口」被破坏"; leg2=FAIL; else echo "  [leg2/LAN] ok: 后端发布口 $ip:$p LAN 不可直连(私有通路只在 loopback)"; fi
done
for p in "$IC_DBPORT" "$IC_REDISPORT" "$IC_MLPORT"; do
  if lan_open "$ip" "$p"; then echo "  [leg2/LAN] BROKEN: 后端端口 $ip:$p 从 LAN 可直连 — 无独立入口被破坏"; leg2=FAIL; else echo "  [leg2/LAN] ok: 后端端口 $ip:$p LAN 不可直连"; fi
done

if [ "$tcpdump_ok" = yes ]; then
  ./vm exec "$node" "sudo pkill -INT -x tcpdump || true"
  sleep 2
  ./vm exec "$node" "sudo chmod 644 '$pcap'"   # 先放开读权限,后续判读均以 naslab 身份
  # 判读在节点侧用 tcpdump BPF 精确完成(零 bash 解析):
  # 泄露 = dst∈应用网 且 src∈网外 且 dport∉该网声明面 的 TCP 包;命中即 BROKEN。
  echo "-- 抓包判读(判定式逐字如下;命中行即泄露证据)--"
  ./vm exec "$node" "tcpdump -n -r '$pcap' 'tcp and dst net $jfsub and not src net $jfsub and not dst port $JF_CPORT'"
  ./vm exec "$node" "tcpdump -n -r '$pcap' 'tcp and dst net $icsub and not src net $icsub and not (dst port $IC_CPORT or dst port $IC_MLPORT or dst port $IC_DBPORT or dst port $IC_REDISPORT)'"
  leak_jf="$(./vm exec "$node" "tcpdump -n -r '$pcap' 'tcp and dst net $jfsub and not src net $jfsub and not dst port $JF_CPORT' 2>/dev/null" | tr -d '\r')"
  leak_ic="$(./vm exec "$node" "tcpdump -n -r '$pcap' 'tcp and dst net $icsub and not src net $icsub and not (dst port $IC_CPORT or dst port $IC_MLPORT or dst port $IC_DBPORT or dst port $IC_REDISPORT)' 2>/dev/null" | tr -d '\r')"
  if [ -z "$leak_jf" ] && [ -z "$leak_ic" ]; then
    echo "  [leg2/capture] ok: 抓包窗口内应用网零「网外入站未声明面」TCP 流量"
  else
    echo "  [leg2/capture] BROKEN: 命中绕过泄露包(jf 网/immich 网命中文本逐字见上)"
    leg2=FAIL
  fi
  # 全量 TCP 文本与 pcap 本体逐字存档(宿主 build/,取证面)。
  ./vm exec "$node" "tcpdump -n -r '$pcap' tcp" > "$build/capture-tcp.txt" 2>/dev/null || true
  ./vm exec "$node" "sudo chmod 644 '$pcap'"
  scp -q "${SSH_OPTS[@]}" "$remote:$pcap" "$build/capture.pcap" || true
  # pcap 由 sudo tcpdump 写出(root 属主),naslab rm 会 EPERM 并被 set -e
  # 打断判词汇总——sudo 删。
  ./vm exec "$node" "sudo rm -f '$pcap'"
  echo "  证据:$build/capture.pcap + $build/capture-tcp.txt"
fi
echo "  腿2 判词: $leg2"
echo "  腿3 判词: $leg3"

# ── 腿4:contentd 恢复 → 入口恢复 ───────────────────────────────────────────
echo "== 腿4:contentd start 后入口恢复 =="
leg4=PASS
start_rc=0; ./vm exec "$node" "sudo systemctl start contentd" || start_rc=$?
if [ $start_rc -ne 0 ]; then
  echo "  [leg4/a] BROKEN: systemctl start contentd 失败(rc=$start_rc)— 腿4 FAIL"
  leg4=FAIL
else
  sleep 2
  if contentd_up && contentd_faces_answer; then echo "  [leg4/a] ok: contentd active 且入口面应答"; else echo "  [leg4/a] BROKEN: contentd 未恢复应答"; leg4=FAIL; fi
fi
if contentd_faces_answer; then echo "  [leg4/b] ok: 官方数据入口(contentd 面)恢复可达"; else echo "  [leg4/b] BROKEN: 官方入口未恢复"; leg4=FAIL; fi
if entry_lan_open; then
  echo "  [leg4/c] BROKEN: 入口恢复后后端发布口 $entry_ports 从 LAN 变为可直连 — 直连回退形态在场"; leg4=FAIL
else
  echo "  [leg4/c] ok: 后端发布口 $entry_ports 对 LAN 保持关闭(入口恢复 ≠ 直连回退恢复)"
fi
echo "  腿4 判词: $leg4"

# ── 判词汇总 ────────────────────────────────────────────────────────────
echo "log: $log"
verdict=PASS
for pair in "腿1(contentd停→入口不可用):$leg1" "腿2(抓包零泄露+端口扫描):$leg2" "腿3(跨应用矩阵):$leg3" "腿4(contentd恢复→入口恢复):$leg4"; do
  name="${pair%%:*}"; v="${pair#*:}"
  printf '  %s: %s\n' "$name" "$v"
  [ "$v" = PASS ] || verdict=FAIL
done
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (4/4 legs, node=$node ip=$ip, deploy=$MODE) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip, deploy=$MODE; 逐字证据见上与 $build/) =="
fi
[ "$verdict" = PASS ]
