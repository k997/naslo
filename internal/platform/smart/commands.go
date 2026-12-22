package smart

// commands.go — smartctl 的 executil 编译期命令类(naslo-mbi7)。全仓纪律
// 是 executil 注册表(绝对二进制、argv 白名单、最小显式环境、钉定
// DefaultChildPATH/HOME;registry.go 记载动机 naslo-a6ah):smartctl 是
// SMART 事实源,spawn 通道必须同规——二进制在 init()(进程原始 PATH)
// 解析为绝对路径钉死,此后测试/请求进程的 PATH 改写顶替不了它
// (commands_test.go canary 钉死)。解析失败 = 能力诚实缺席:类不注册,
// ExecRunner 把 typed EXEC_CLASS_UNREGISTERED 折回 seam 既定的
// exec.ErrNotFound 词汇(注册门只有 LookPath,缺席 ⇔ 二进制缺席),域
// classifyStartError 的 UNSUPPORTED 分支照常——客户端据 422 隐藏入口。
//
// 六条冻结词形逐一注册(smart.go Client 的全部调用面,词表冻结即类表):
//
//	smartctl --version            → smart.version
//	smartctl --scan               → smart.scan
//	smartctl -i DEV               → smart.info
//	smartctl --json -H -A DEV     → smart.health
//	smartctl -l selftest DEV      → smart.selftest.log
//	smartctl -t short|long DEV    → smart.selftest.start
//
// 设备槽复用 validateDevice 的调用方形状门(非空、非 '-' 头、无控制字符、
// ≤256)作 argv 白名单——ArgvPolicy 的纯校验契约与它逐字同规;kind 槽钉
// validSelftest 词汇。EnvKeys 全空(最小显式环境:smartctl 是本地只读
// 探测,不需要任何环境键)。cancel-safety 分两族:观察五类是纯只读
// (杀进程无副作用可证缺失)CancelSafe=true;selftest.start 是"效果发出
// 型"(smartctl 被杀时触发是否已落到盘上不可证明)CancelSafe=false——
// 被杀回答 EXEC_UNCERTAIN,ExecRunner 折回 seam 的 (输出,-1,nil) 信号
// 死亡形状,退出码分类把结局交给域 OPERATION_UNCERTAIN(纪律 4),与旧
// 通道逐字同构。注册幂等姿势与 restic RegisterClasses 同规:同名类重
// 注册按 Lookup 查重是无操作,同名类不同 Bin panic(naslo-d1a 项9)。

import (
	"fmt"
	"os/exec"
	"time"

	"naslo/internal/executil"
)

// 命令类名(registry key;请求只携带冻结向量,类由向量词形路由)。
const (
	ClassVersion       = "smart.version"
	ClassScan          = "smart.scan"
	ClassInfo          = "smart.info"
	ClassHealth        = "smart.health"
	ClassSelftestLog   = "smart.selftest.log"
	ClassSelftestStart = "smart.selftest.start"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。旧通道无预算(ctx 之外
// 可无限挂);executil 类预算为强制项,取 pkgmgr 同档——probe 档 15s 覆盖
// --version/--scan 冷启动,设备档 60s 覆盖逐台观察/日志读回/触发(smartctl
// -t 立即返回,盘内异步执行)。只在旧代码会永久挂起的场合收紧。
const (
	probeTimeout  = 15 * time.Second
	deviceTimeout = 60 * time.Second
)

// RegisterClasses 把六条 smartctl 命令类按解析好的绝对二进制注册进
// executil 编译期注册表。幂等(同名同类 Bin 重注册是无操作),调用方须在
// executil.Seal 之前运行。空 bin = 工具缺席,类不注册。
func RegisterClasses(bin string) {
	if bin == "" {
		return
	}
	specs := []executil.Class{
		{Name: ClassVersion, Args: executil.ExactArgs("--version"), Timeout: probeTimeout},
		{Name: ClassScan, Args: executil.ExactArgs("--scan"), Timeout: probeTimeout},
		{Name: ClassInfo, Args: deviceArgsPolicy("-i"), Timeout: deviceTimeout},
		{Name: ClassHealth, Args: deviceArgsPolicy("--json", "-H", "-A"), Timeout: deviceTimeout},
		{Name: ClassSelftestLog, Args: deviceArgsPolicy("-l", "selftest"), Timeout: deviceTimeout},
		{Name: ClassSelftestStart, Args: selftestStartPolicy, Timeout: deviceTimeout},
	}
	for _, c := range specs {
		c := c
		c.Bin = bin
		c.CancelSafe = c.Name != ClassSelftestStart
		if existing, ok := executil.Lookup(c.Name); ok {
			if existing.Bin != bin {
				panic("smart: class " + c.Name + " is already registered for binary " + existing.Bin +
					"; refusing to keep it silently under " + bin)
			}
			continue
		}
		executil.Register(c)
	}
}

// init 在 import 期从进程原始 PATH 解析 smartctl 并自注册(编译期注册表
// 姿势,restic/pkgmgr 同规);解析失败不注册任何类——能力诚实缺席。
func init() {
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return
	}
	RegisterClasses(bin)
}

// --- argv policies(白名单;纯校验,spawn 前可判定)-------------------------

// deviceArgsPolicy 钉「冻结前缀 + 恰一个设备参数」的词形:前缀逐字相等,
// 设备槽过 validateDevice(选项走私/控制字符/超长拒绝)。
func deviceArgsPolicy(prefix ...string) executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != len(prefix)+1 {
			return fmt.Errorf("argv must be exactly %q with one device argument, got %q", prefix, args)
		}
		for i, want := range prefix {
			if args[i] != want {
				return fmt.Errorf("argv must be exactly %q with one device argument, got %q", prefix, args)
			}
		}
		return validateDevice(args[len(prefix)])
	}
}

// selftestStartPolicy 钉「-t <short|long> <device>」的词形:kind 槽钉
// validSelftest 词汇,设备槽过 validateDevice。
func selftestStartPolicy(args []string) error {
	if len(args) != 3 || args[0] != "-t" {
		return fmt.Errorf("argv must be exactly [\"-t\" kind device] (kind short|long), got %q", args)
	}
	if !validSelftest(args[1]) {
		return fmt.Errorf("selftest kind must be short or long, got %q", args[1])
	}
	return validateDevice(args[2])
}

// classFor 把一条向量尾(去 bin 头)路由到它的注册类名;词表外返回空
// (调用方 typed 拒绝,零 spawn)。路由是逐字词形匹配,白名单的再校验由
// executil 的类策略承担。
func classFor(args []string) string {
	switch {
	case len(args) == 1 && args[0] == "--version":
		return ClassVersion
	case len(args) == 1 && args[0] == "--scan":
		return ClassScan
	case len(args) == 2 && args[0] == "-i":
		return ClassInfo
	case len(args) == 4 && args[0] == "--json" && args[1] == "-H" && args[2] == "-A":
		return ClassHealth
	case len(args) == 3 && args[0] == "-l" && args[1] == "selftest":
		return ClassSelftestLog
	case len(args) == 3 && args[0] == "-t":
		return ClassSelftestStart
	default:
		return ""
	}
}
