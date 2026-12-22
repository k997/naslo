package appnet

// apply.go — 受控执行缝:把 Plan 重铸的规则集整批投放进 rootless 引擎
// 实际承载转发的 netns,并读回对账(架构 §7:nasd 停用即入口不可用;
// 规则随应用网络生命周期变更并读回确认,不能确认隔离时拒绝启动)。
//
// 执行姿态(库不内置 exec):RunFunc 由装配注入——生产实现是 executil
// 编译期命令类(随容器运行时装配票接线),契约测试注入 os/exec 适配,
// VM 场景经宿主渲染消费本包的纯函数面。nil Run = typed 拒绝(fail-closed,
// 与 apps.Runtime 的诚实降级同款)。库内唯一"命令知识"是 argv 的词序与
// 逐字形状(实机钉死:nas-a rootless podman 5.4.2,2026-10-07):
//
//	podman unshare nsenter --net=<rootless-netns> <nft> <args...>
//
// 该 netns 归引擎用户 userns 所有,故必须经 podman unshare 进入引擎用户
// 的 user namespace 后再进 netns(直接 setns = EPERM,实测);引擎用户
// 在自己的 userns 内持有 CAP_NET_ADMIN(netavark 正是以此配网),无需
// 宿主 root、无需 sudo——"节点受控执行"不提权。

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
)

// RootlessNetnsPath 返回 rootless 引擎共享转发 netns 的确定性路径
// (podman 5.x netavark 后端:$XDG_RUNTIME_DIR/containers/networks/
// rootless-netns/rootless-netns;pasta 以 --netns 挂同一文件,实测与全部
// 应用网 bridge 同一 netns)。runtimeDir 必须非空(引擎用户的
// XDG_RUNTIME_DIR 值)。
func RootlessNetnsPath(runtimeDir string) (string, error) {
	if strings.TrimSpace(runtimeDir) == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"appnet: the engine runtime dir (XDG_RUNTIME_DIR) is required to locate the rootless forwarding netns")
	}
	return filepath.Join(runtimeDir, "containers", "networks", "rootless-netns", "rootless-netns"), nil
}

// RunFunc 是执行缝:一次完整 argv(每个词都由本包给出)、env 白名单
// (XDG_RUNTIME_DIR)与整批 nft 脚本 stdin;返回 stdout 与错误。实现方
// 负责超时/捕获上限/取消语义;错误一律视为"该腿不可证"。
type RunFunc func(ctx context.Context, argv []string, env []string, stdin []byte) (stdout string, err error)

// Config 是 Ensure 的接线。全部必填(nil 缺失 = typed 拒绝):库不猜
// 引擎位置,不内置 exec。
type Config struct {
	// PodmanBin 是引擎二进制的绝对路径(rootless podman;product 目标
	// 运行时,lib.sh D6)。
	PodmanBin string
	// RuntimeDir 是引擎用户的 XDG_RUNTIME_DIR 值(定位 rootless netns
	// 并作为执行 env 的唯一白名单键)。
	RuntimeDir string
	// NftBin 是节点上 nft 的绝对路径。PATH 不可依赖(引擎用户会话的
	// PATH 常缺 /usr/sbin,nft 实测在 /usr/sbin/nft):缺省按
	// DefaultNftPaths 顺序探测文件在场者。
	NftBin string
	// Run 是执行缝(见 RunFunc)。
	Run RunFunc
}

// DefaultNftPaths 是 NftBin 缺席时的探测序(Debian 实测 /usr/sbin/nft;
// sbin 合并后 /usr/bin 亦列入)。
var DefaultNftPaths = []string{"/usr/sbin/nft", "/usr/bin/nft", "/sbin/nft", "/bin/nft"}

// envAllowlist 是投放命令允许看见的唯一环境键(podman unshare 需要它
// 定位引擎 runtime;其余环境一律不传)。
const envAllowlist = "XDG_RUNTIME_DIR"

// Ensure 把 subnets 的跨应用隔离规则集整批投放进 rootless 转发 netns 并
// 读回对账;任何一步不可证(执行失败/读回不可得/对账不符)= typed 错误
// ——调用方必须拒绝声明应用已启动(fail-closed 拒启,架构 §7 逐字)。
// 幂等:每次调用整体重铸自有表(读在场→删→写→读回),netavark 对其
// 自有表的重写与本表互不影响(独立表名)。
func Ensure(ctx context.Context, cfg Config, subnets []netip.Prefix) error {
	rules, err := Plan(subnets)
	if err != nil {
		return err
	}
	if err := validateConfig(cfg); err != nil {
		return err
	}
	netns, err := RootlessNetnsPath(cfg.RuntimeDir)
	if err != nil {
		return err
	}
	env := []string{envAllowlist + "=" + cfg.RuntimeDir}
	enter := []string{cfg.PodmanBin, "unshare", "nsenter", "--net=" + netns}

	run := func(argv []string, stdin []byte) (string, error) {
		out, err := cfg.Run(ctx, append(append([]string{}, enter...), argv...), env, stdin)
		if err != nil {
			return "", errs.E(errs.CodeDependencyBlocked,
				"appnet: the nftables leg in the rootless forwarding netns failed; isolation is unconfirmed",
				"argv", strings.Join(argv, " "), "cause", err.Error())
		}
		return out, nil
	}

	// 读(表在场?)→ 删 → 写(整批)→ 读回对账。缺席读回(引擎还没有
	// 任何 netavark 面时 nft list table 报错)按"表不在场"处理:删除腿
	// 跳过,写入腿照常。
	before, listErr := run([]string{nftBin(cfg), "list", "table", "inet", Table}, nil)
	if listErr == nil && strings.TrimSpace(before) != "" {
		if _, err := run([]string{nftBin(cfg), "delete", "table", "inet", Table}, nil); err != nil {
			return err
		}
	}
	if _, err := run([]string{nftBin(cfg), "-f", "-"}, []byte(Ruleset(rules))); err != nil {
		return err
	}
	after, err := run([]string{nftBin(cfg), "list", "table", "inet", Table}, nil)
	if err != nil {
		return err
	}
	return VerifyReadback(rules, after)
}

// validateConfig 钉接线形状(绝对路径、缝在场;fail-closed 先于任何 spawn)。
func validateConfig(cfg Config) error {
	switch {
	case cfg.Run == nil:
		return errs.E(errs.CodeSchemaInvalid,
			"appnet: no execution seam is wired (Run); the isolation leg cannot run unprovisioned")
	case !filepath.IsAbs(cfg.PodmanBin):
		return errs.E(errs.CodeSchemaInvalid,
			"appnet: the podman binary path must be absolute", "podmanBin", cfg.PodmanBin)
	case cfg.NftBin != "" && !filepath.IsAbs(cfg.NftBin):
		return errs.E(errs.CodeSchemaInvalid,
			"appnet: the nft binary path must be absolute when set", "nftBin", cfg.NftBin)
	case strings.TrimSpace(cfg.RuntimeDir) == "":
		return errs.E(errs.CodeSchemaInvalid,
			"appnet: the engine runtime dir (XDG_RUNTIME_DIR) is required")
	}
	return nil
}

// nftBin 解析 nft 绝对路径:显式配置优先(必须绝对),否则按探测序取
// 文件在场者;全缺席 = typed 拒绝(不猜 PATH)。
func nftBin(cfg Config) string {
	if cfg.NftBin != "" {
		return cfg.NftBin
	}
	for _, p := range DefaultNftPaths {
		if fileExists(p) {
			return p
		}
	}
	return DefaultNftPaths[0] // 不可达即执行腿 typed 失败(诚实不可证)
}

// fileExists 是探测序的文件在场比赛(stat 语义,不做打开)。
func fileExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
