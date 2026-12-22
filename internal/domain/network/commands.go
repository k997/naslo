package network

// 网络观察的命令面:只读 `ip` 查询经 executil 编译期命令类(system 域
// commands.go 同规)——argv 白名单钉死参数形态,白名单外在 spawn 之前
// typed 拒绝;工具在装配期解析为绝对路径,运行时从不走 PATH,缺工具 →
// 该类不注册 → 调用得到 typed EXEC_CLASS_UNREGISTERED(不是运行时 PATH
// 劫持面)。只读查询全部 cancel-safe:被杀可证零副作用,回答 typed
// cancellation(docs/lessons/concurrency.md §3)。
//
// 特权写腿(改地址/路由/链路)不经 executil 命令类:写类归 nas-helper
// 受控动作族(architecture.md §10 已入文裁决,helper 包 actions_network/
// actions_link);防火墙规则集只读枚举也经 nas-helper 的窄只读动作,避免
// 非 root nasd 直接读取需要特权的 nft 规则集。这里的命令类只承载 ip
// 查询,全部 cancel-safe。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 命令类名(wire-stable 注册表键)。
const (
	// ClassAddrShow 是 `ip -json addr show` 类:链路与地址的权威观察源
	// (-json 是 iproute2 的机器接口;人读文本词形上游明示不保证稳定,
	// naslo-ez8u 迁移)。
	ClassAddrShow = "network.link.addr.show"
	// ClassRouteShow 是 `ip -json route show` 类:主路由表观察源。
	ClassRouteShow = "network.route.show"
	// ClassLinkDetailShow 是 `ip -d link show` 类:链路设备类型明细源
	// (bond/vlan/bridge 的 kind 与键值;observe_link.go)。
	ClassLinkDetailShow = "network.link.detail.show"
	// ClassNetworkctlStatus 是 `networkctl status --no-pager` 类:
	// systemd-networkd 的每链路配置文件事实源(Network File: 行 →
	// DHCP drop-in 寻址;observe.go 的 NetworkdSource;只读查询)。
	ClassNetworkctlStatus = "network.networkctl.status"
)

// observeTimeout 覆盖 `ip` 查询的内核往返:10s 宽裕且远小于任何调用方
// 的 HTTP 预算;被杀是 typed cancellation(只读,零副作用可证)。
const observeTimeout = 10 * time.Second

// Tools 是命令类绑定的绝对路径集(装配期由 cmd/nasd 解析注入;空字段
// = 工具缺席,对应类不注册)。防火墙观察由 helper 家族负责,不在此表。
type Tools struct {
	IP         string
	Networkctl string
}

// DefaultTools 用 exec.LookPath 解析 ip 与 networkctl 到绝对路径。找不
// 到留空(不是错误):缺 ip 的宿主上观察如实 typed 拒绝,其余能力照常。
func DefaultTools() Tools {
	var t Tools
	t.IP, _ = exec.LookPath("ip")
	t.Networkctl, _ = exec.LookPath("networkctl")
	return t
}

// addrShowArgs / routeShowArgs 是无参数查询类:argv 恒等钉死(-json 词形,
// naslo-ez8u;人读文本词形旧态在白名单外——观测词形漂移双向拒绝)。
func addrShowArgs(args []string) error {
	return executil.ExactArgs("-json", "addr", "show")(args)
}

func routeShowArgs(args []string) error {
	return executil.ExactArgs("-json", "route", "show")(args)
}

func linkDetailShowArgs(args []string) error {
	return executil.ExactArgs("-d", "link", "show")(args)
}

// networkctlStatusArgs 钉按链 status 的 argv 词形:`status <link>
// --no-pager`(不带链名只出概览,无配置文件事实——实机钉定);link 词形
// 收口同 validateIfName 的字符面(白名单策略内联,executil 策略是纯函数)。
func networkctlStatusArgs(args []string) error {
	if len(args) != 3 || args[0] != "status" || args[2] != "--no-pager" {
		return fmt.Errorf("argv must be exactly [status <link> --no-pager], got %q", args)
	}
	link := args[1]
	if link == "" || len(link) > 15 {
		return fmt.Errorf("link %q exceeds the ifname shape", link)
	}
	if link == "." || link == ".." {
		return fmt.Errorf("link %q must not be a path segment", link)
	}
	for i := 0; i < len(link); i++ {
		if c := link[i]; c <= 0x20 || c == 0x7f || c == '/' {
			return fmt.Errorf("link %q must not contain whitespace, control characters or '/'", link)
		}
	}
	return nil
}

// RegisterCommandClasses 登记本域的全部命令类:Bin 必须绝对路径,空路径
// 的工具跳过(该类不注册)。返回实际注册的类名(装配日志素材)。重复
// 注册/Seal 后注册由 executil panic——配置 bug 在第一次测试运行炸掉,
// 不静默漂移。
func RegisterCommandClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args executil.ArgvPolicy) {
		if bin == "" {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        bin,
			Args:       args,
			Timeout:    observeTimeout,
			CancelSafe: true,
		})
		registered = append(registered, name)
	}
	reg(ClassAddrShow, t.IP, addrShowArgs)
	reg(ClassRouteShow, t.IP, routeShowArgs)
	reg(ClassLinkDetailShow, t.IP, linkDetailShowArgs)
	reg(ClassNetworkctlStatus, t.Networkctl, networkctlStatusArgs)
	return registered
}

// HostSource 是生产证据源:命令类(addr/route/-d link 明细) + /proc/net/dev
// 直读。防火墙 ruleset 单独经组合根注入的 helper-backed FirewallSource
// 读取。零全局状态;测试经 Source 端口注入 fixture,不经过本类型。
type HostSource struct{}

// IPAddr 读 `ip -json addr show` 全文。退出码非零是观察到的失败结局,
// 翻译为 typed CodeSourceFailed(exit 0 是唯一成功形态;EXEC_* 结局原样
// 上浮)。
func (HostSource) IPAddr(ctx context.Context) (string, error) {
	return runObserve(ctx, ClassAddrShow, []string{"-json", "addr", "show"})
}

// IPRoute 读 `ip -json route show` 全文(主表)。
func (HostSource) IPRoute(ctx context.Context) (string, error) {
	return runObserve(ctx, ClassRouteShow, []string{"-json", "route", "show"})
}

// IPDetailLink 读 `ip -d link show` 全文(链路设备类型明细;LinkDetailSource)。
func (HostSource) IPDetailLink(ctx context.Context) (string, error) {
	return runObserve(ctx, ClassLinkDetailShow, []string{"-d", "link", "show"})
}

// NetworkctlStatus 读 `networkctl status --no-pager` 全文(每链路的
// networkd 配置文件事实;NetworkdSource)。只读查询。
func (HostSource) NetworkctlStatus(ctx context.Context, link string) (string, error) {
	return runObserve(ctx, ClassNetworkctlStatus, []string{"status", link, "--no-pager"})
}

// netdControlledDirs 是 networkd .network 生效文件的受控搜索目录
// (internal/helper 的 rollbackNetDirs 同表对齐;drop-in 路径也从台账
// 路径推导,出不了这些目录——读取面收在同一集合内,不一致即装配事故)。
var netdControlledDirs = map[string]bool{
	"/etc/systemd/network":     true,
	"/run/systemd/network":     true,
	"/usr/lib/systemd/network": true,
}

// NetworkdFile 读生效 .network 文件全文(原 DHCP= 词的冻结事实源;
// NetworkdFileSource)。只读,且只读 networkd 受控目录内的路径——台账
// 路径之外的任何请求 typed CodeSourceFailed 拒绝(观察面不是任意文件
// 读取面;drop-in 写面同样落不进受控目录外的路径,两侧同一边界)。
func (HostSource) NetworkdFile(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !netdControlledDirs[filepath.Dir(path)] {
		return "", errs.E(CodeSourceFailed,
			"network: effective .network path is outside the networkd controlled directories",
			"path", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errs.E(CodeSourceFailed, "network: effective .network file unreadable: "+err.Error(), "path", path)
	}
	return string(raw), nil
}

// runObserve 跑一个观察命令类:exit 0 → stdout 文本;观察到的非零退出
// → typed CodeSourceFailed(结果已观察,重观察后可重试);EXEC_*(被杀/
// 起不来)原样上浮不化妆。
func runObserve(ctx context.Context, class string, args []string) (string, error) {
	res, err := executil.Run(ctx, class, args, nil)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errsSourceFailed(class, res.ExitCode, res.Stderr)
	}
	return string(res.Stdout), nil
}

// errsSourceFailed 构造证据源失败(携带 class 与 stderr 摘要;stderr 全
// 文在 executil 的有界采集里,这里只带去空白摘要,不泄露多余宿主信息)。
func errsSourceFailed(class string, exitCode int, stderr []byte) error {
	detail := strings.TrimSpace(string(stderr))
	if len(detail) > 256 {
		detail = detail[:256]
	}
	return errs.E(CodeSourceFailed,
		"network: observation command exited non-zero",
		"class", class, "exitCode", strconv.Itoa(exitCode), "stderr", detail)
}
