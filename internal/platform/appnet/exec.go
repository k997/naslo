package appnet

// exec.go — RunFunc 的生产实现(executil 编译期命令类,naslo-b6o)。库内
// 的执行缝(apply.go RunFunc)由装配注入;本文件是装配侧注入的生产形态:
// 一次完整 argv 经 appnet.nft 类(executil 编译期注册表)spawn,继承
// executil 的全部纪律——绝对二进制、argv 白名单 spawn 前拒绝、最小显式
// env、per-class 超时预算、有界采集、typed kill 契约(docs/lessons/
// concurrency.md §3)。
//
// 类形状(实机钉死:nas-a rootless podman 5.4.2,2026-10-07,apply.go 文件头):
//
//	Bin = <podman 绝对路径>
//	argv = unshare nsenter --net=<rootless-netns> <nft 绝对路径> <nft 词尾>
//
// nft 词尾恰三形(Ensure 的全部腿,rules.go/apply.go 逐字):
//
//	list   table inet naslo_app_iso
//	delete table inet naslo_app_iso
//	-f -
//
// nft 二进制的诚实缺席:PATH 不可依赖(引擎用户会话的 PATH 常缺
// /usr/sbin),显式路径必须绝对;缺省按 DefaultNftPaths 探测文件在场者,
// 全缺席 = 类不注册(与 restic/system 域"缺工具的类不注册"同款诚实)——
// 使用时 executil 答 typed EXEC_CLASS_UNREGISTERED,Ensure 折算为
// DEPENDENCY_BLOCKED,fail-closed 拒启。类从不隐式重探 PATH。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// ClassNft 是 appnet 隔离腿在 executil 编译期注册表里的唯一类名。
const ClassNft = "appnet.nft"

// 隔离腿的类预算:单腿(nft 一次 list/delete/apply)是 netlink 快操作,
// 30s 已是宽裕上界;Ensure 的整体时限由调用方 ctx 承载(EXEC_CANCELLED
// 先于超时分类)。批脚本走 executil 的一次性 stdin 面:上限 4096 字节
// (Linux PIPE_BUF,executil StdinMax 的注册封顶)——超出预算的规则集
// 在 spawn 之前 typed 拒绝(EXEC_ARGV_REJECTED → Ensure →
// DEPENDENCY_BLOCKED 拒启):fail-closed,绝不截断投放。量级事实:每条
// 成对 drop 约 55 字节,预算内约容 74 条 ≈ 9 张应用网的两两全对;家庭
// NAS 的策展集(官方两集成)远在其下,超界形态是 typed 拒绝而非静默
// 破隔离。
const (
	nftLegTimeout        = 30 * time.Second
	maxRulesetStdinBytes = 4096
)

// registeredFacts 记录已注册类的钉死事实(幂等重注册的比对面;Class.Args
// 是闭包不可比,事实单列)。互斥保护:装配是单次的,测试可能并发探测。
var (
	factsMu         sync.Mutex
	registeredFacts struct {
		podman string
		netns  string
		nft    string
	}
)

// ProbeNftBin 按 DefaultNftPaths 探测 nft 的绝对路径(stat 在场语义),
// 返回首个在场者;全缺席 = ""(诚实缺席,不是猜测的默认值)。显式配置
// 的路径不走探测(见 RegisterExecClass)。
func ProbeNftBin() string {
	for _, p := range DefaultNftPaths {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// RegisterExecClass 把隔离腿注册进 executil 编译期注册表(装配期调用,
// 必须先于 Seal;cmd/nasd 的 registerAndSealCommandClasses 同批)。
//
//   - podmanBin 必须非空绝对路径,RuntimeDir 必须非空(定位 rootless
//     netns 并作为执行 env 的唯一白名单值)——畸形是编程错误,typed 拒绝;
//   - nftBin 为空 = 按 DefaultNftPaths 探测;显式给出则必须绝对;
//   - nft 解析不出(探测全缺席)= 返回 (false, nil):类不注册,使用时
//     typed EXEC_CLASS_UNREGISTERED(诚实缺席,绝不注册一个猜测路径);
//   - 同事实重注册 = 幂等 no-op(cmd/nasd 测试进程多次装配同款);异事实
//     重注册 = typed 冲突(一个进程只有一份编译期注册表)。
//
// 返回 true 表示类已注册(Bin=podmanBin,env 白名单恰 XDG_RUNTIME_DIR,
// 超时/预算/取消安全见常量注)。注册即自检:Ensure 实际产出的三种 argv
// 逐字过本类白名单(builder/policy 双钉,漂移在装配即炸)。
func RegisterExecClass(podmanBin, runtimeDir, nftBin string) (bool, error) {
	switch {
	case podmanBin == "":
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: the podman binary path is required to register the isolation class")
	case !filepath.IsAbs(podmanBin):
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: the podman binary path must be absolute", "podmanBin", podmanBin)
	case runtimeDir == "":
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: the engine runtime dir (XDG_RUNTIME_DIR) is required to register the isolation class")
	case nftBin != "" && !filepath.IsAbs(nftBin):
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: the nft binary path must be absolute (PATH is never consulted)", "nftBin", nftBin)
	}
	if nftBin == "" {
		nftBin = ProbeNftBin()
		if nftBin == "" {
			return false, nil
		}
	}
	netns, err := RootlessNetnsPath(runtimeDir)
	if err != nil {
		return false, err
	}

	factsMu.Lock()
	defer factsMu.Unlock()
	if registeredFacts.podman != "" {
		if registeredFacts.podman == podmanBin && registeredFacts.netns == netns && registeredFacts.nft == nftBin {
			return true, nil
		}
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: the isolation class is already registered with different engine facts",
			"podman", registeredFacts.podman+"/"+podmanBin,
			"netns", registeredFacts.netns+"/"+netns,
			"nft", registeredFacts.nft+"/"+nftBin)
	}
	if _, dup := executil.Lookup(ClassNft); dup {
		return false, errs.E(errs.CodeSchemaInvalid,
			"appnet: an isolation class is already registered outside this package's fact ledger",
			"class", ClassNft)
	}
	policy := nftClassPolicy(netns, nftBin)
	executil.Register(executil.Class{
		Name: ClassNft,
		Bin:  podmanBin,
		Args: policy,
		// env 白名单恰一个键:XDG_RUNTIME_DIR(executil 基础环境钉定:
		// PATH/HOME 钉 DefaultChildPATH/DefaultChildHOME——最小显式集;
		// podman unshare 定位引擎 runtime 只读 XDG_RUNTIME_DIR,实测逐字,
		// apply.go 文件头)。
		EnvKeys: []string{"XDG_RUNTIME_DIR"},
		// CancelSafe = true:nft -f 的整批投放是单次 netlink 事务(全有或
		// 全无),list 是只读,delete 的效果由下一次 Ensure 的读→写整体
		// 重铸——被杀的腿答 typed 取消/超时,唯一合法后续是重新 Ensure
		//(Ensure 自身就是观察操作,读回对账重证一切),不存在盲重试。
		CancelSafe: true,
		Timeout:    nftLegTimeout,
		StdinMax:   maxRulesetStdinBytes,
	})
	registeredFacts = struct{ podman, netns, nft string }{podmanBin, netns, nftBin}
	// 注册即自检(builder/policy 双钉):Ensure 的三种实际 argv 逐字过
	// 白名单,漂移在装配点炸掉,不等到第一次拒启才发现是错的。
	for _, argv := range [][]string{
		ensureArgv(podmanBin, runtimeDir, nftBin, "list"),
		ensureArgv(podmanBin, runtimeDir, nftBin, "delete"),
		ensureArgv(podmanBin, runtimeDir, nftBin, "apply"),
	} {
		if err := policy(argv[1:]); err != nil {
			panic(fmt.Sprintf("appnet: the Ensure argv shape fails the registered class policy (builder/policy drift): %v", err))
		}
	}
	return true, nil
}

// ExecRunFunc 返回生产执行缝:Ensure 给出的完整 argv(argv[0] 必须是注
// 册类的引擎二进制——Config.PodmanBin 与装配事实漂移是编程错误,typed
// 拒绝且零 spawn)经 appnet.nft 类执行。类未注册(nft/引擎缺席的诚实
// 形态)时每次调用答 typed EXEC_CLASS_UNREGISTERED——Ensure 折算为
// DEPENDENCY_BLOCKED,拒启链路天然成立。
//
// 结局翻译(executil 契约之上,Ensure 契约之下):
//   - executil typed 错误(拒绝/被杀/取消)原样上抛,分类不折算——
//     Ensure 统一包成 DEPENDENCY_BLOCKED(cause 携带原分类);
//   - 自行退出的任何非零码 = 已观察的确定失败 → typed
//     DEPENDENCY_BLOCKED(nft 对缺席表的 list 也走此臂,Ensure 据此按
//     "表不在场"处理,apply.go 次序注);
//   - 退出 0 = stdout 交付。StdinComplete=false 永不独自折算成功:投放
//     腿的事实裁决者是 Ensure 的读回对账(写后必观察),交付位只随
//     Result 如实携带。
func ExecRunFunc(podmanBin string) RunFunc {
	return func(ctx context.Context, argv, env []string, stdin []byte) (string, error) {
		if len(argv) == 0 || argv[0] != podmanBin {
			first := ""
			if len(argv) > 0 {
				first = argv[0]
			}
			return "", errs.E(errs.CodeInternal,
				"appnet: the exec seam received an argv outside the registered engine binary",
				"registered", podmanBin, "argv0", first)
		}
		if len(stdin) > 0 {
			res, err := executil.RunWithStdin(ctx, ClassNft, argv[1:], env, stdin)
			return translateExecResult(res, err)
		}
		res, err := executil.Run(ctx, ClassNft, argv[1:], env)
		return translateExecResult(res, err)
	}
}

// translateExecResult 把 executil 的结局折算进 RunFunc 契约(纯函数,
// 合成 Result 可钉)。stderr 前缀进错误详情是取证纪律(可回查),不是
// 秘密面:nft 的 stderr 只有引擎/方言错误。
func translateExecResult(res executil.Result, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errs.E(errs.CodeDependencyBlocked,
			"appnet: nft exited non-zero in the rootless forwarding netns",
			"exit", fmt.Sprint(res.ExitCode), "stderr", truncateForEvidence(string(res.Stderr)))
	}
	return string(res.Stdout), nil
}

// truncateForEvidence 把 stderr 取证面封顶(错误文本不是日志转储面)。
func truncateForEvidence(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 512 {
		return s[:512] + "…"
	}
	return s
}

// nftClassPolicy 构造类的 argv 白名单(纯校验,不碰环境/文件系统——
// ArgvPolicy 契约):enter 前缀(podman unshare nsenter --net=<netns>)+
// nft 绝对路径 + 恰一种 Ensure 词尾。比较是逐元素相等(argvEqual,与
// executil.ExactArgs 同形),不是 join 整串相等——元素内含空格的不同
// 切分 join 同串也绝不互认(naslo-r6lj)。
func nftClassPolicy(netns, nft string) executil.ArgvPolicy {
	legal := [][]string{
		{"unshare", "nsenter", "--net=" + netns, nft, "list", "table", "inet", Table},
		{"unshare", "nsenter", "--net=" + netns, nft, "delete", "table", "inet", Table},
		{"unshare", "nsenter", "--net=" + netns, nft, "-f", "-"},
	}
	return func(args []string) error {
		for _, want := range legal {
			if argvEqual(args, want) {
				return nil
			}
		}
		return fmt.Errorf("argv %q is outside the isolation class shape (unshare nsenter --net=<rootless-netns> <nft> list|delete table inet %s | -f -)", args, Table)
	}
}

// argvEqual 逐元素比较两条 argv(长度相等且每个元素逐字相等)。白名单
// 钉的是元素序列本身:argv 数组到内核是逐元素传递的,"a b" 与
// ["a","b"] 是两个不同的执行事实,join 整串比较会混淆二者(naslo-r6lj)。
func argvEqual(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// ensureArgv 按 Ensure 的实际构造(apply.go)复建一条腿的完整 argv,供
// 注册自检与测试双钉。leg ∈ list|delete|apply。
func ensureArgv(podmanBin, runtimeDir, nft, leg string) []string {
	netns, _ := RootlessNetnsPath(runtimeDir)
	argv := []string{podmanBin, "unshare", "nsenter", "--net=" + netns, nft}
	switch leg {
	case "list":
		return append(argv, "list", "table", "inet", Table)
	case "delete":
		return append(argv, "delete", "table", "inet", Table)
	default:
		return append(argv, "-f", "-")
	}
}
