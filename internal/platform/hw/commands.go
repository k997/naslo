package hw

// commands.go — lsblk 的 executil 编译期命令类(naslo-mbi7)。全仓纪律是
// executil 注册表(绝对二进制、argv 白名单、最小显式环境、钉定
// DefaultChildPATH/HOME;registry.go 记载动机 naslo-a6ah「被妥协的 nasd
// 环境无法借 PATH 注入同名二进制」):lsblk 拓扑是存储域五级判定/空白盘
// 准入/销毁预检的身份证据源,spawn 通道必须同规——二进制在 init()(进程
// 原始 PATH)解析为绝对路径钉死,此后测试/请求进程的 PATH 改写顶替不了它
// (commands_test.go canary 钉死)。解析失败 = 能力诚实缺席:类不注册,
// 使用时 executil 的 typed EXEC_CLASS_UNREGISTERED 上抛,观察源如实降级
// (observeLSBLK 记入 SourceErrs),不是运行时 PATH 劫持面。
//
// 类参数:Args = ExactArgs 冻结向量(frozenLSBLK 去头);EnvKeys 空 =
// 最小显式环境(只带钉定 PATH/HOME——lsblk 是本地 sysfs/udev 读取,不
// 需要任何环境键);CancelSafe = true(纯只读拓扑列举,杀进程无可证副
// 作用);Timeout 见 lsblkTimeout。注册幂等姿势与 restic RegisterClasses
// 同规:同名类重注册按 Lookup 查重是无操作,同名类不同 Bin panic
// (naslo-d1a 项9——init() 与装配双注册并存时,静默沿用旧 bin 会让注册表
// 实际指向哪个二进制无从知晓)。

import (
	"os/exec"
	"time"

	"naslo/internal/executil"
)

// ClassLSBLK 是 lsblk 冻结向量的注册类名(registry key;请求只经
// ExecRunner 走本类,永不携带二进制路径)。
const ClassLSBLK = "hw.lsblk"

// lsblkTimeout 是一次全拓扑列举的类预算。旧通道无预算(ctx 之外可无限
// 挂);executil 类预算为强制项,取 pkgmgr queryTimeout 同档(60s)——
// 只在旧代码会永久挂起的场合收紧,正常宿主的 lsblk 毫秒级返回。
const lsblkTimeout = 60 * time.Second

// RegisterClasses 把 lsblk 命令类按解析好的绝对二进制注册进 executil
// 编译期注册表。幂等(同名同类 Bin 重注册是无操作),调用方须在
// executil.Seal 之前运行。空 bin = 工具缺席,类不注册。
func RegisterClasses(bin string) {
	if bin == "" {
		return
	}
	if existing, ok := executil.Lookup(ClassLSBLK); ok {
		if existing.Bin != bin {
			panic("hw: class " + ClassLSBLK + " is already registered for binary " + existing.Bin +
				"; refusing to keep it silently under " + bin)
		}
		return
	}
	executil.Register(executil.Class{
		Name: ClassLSBLK,
		Bin:  bin,
		// ExactArgs 冻结向量(去 argv[0] 头;类只钉参数形态,二进制在 Bin)。
		Args:       executil.ExactArgs(frozenLSBLK[1:]...),
		Timeout:    lsblkTimeout,
		CancelSafe: true,
	})
}

// init 在 import 期从进程原始 PATH 解析 lsblk 并自注册(编译期注册表
// 姿势,restic/pkgmgr 同规);解析失败不注册任何类——能力诚实缺席。
func init() {
	bin, err := exec.LookPath("lsblk")
	if err != nil {
		return
	}
	RegisterClasses(bin)
}
