package managercore

// udevcommands.go — udevadm settle 的 executil 编译期命令类(naslo-tke3)。
// 全仓纪律是 executil 注册表(绝对二进制、argv 白名单、最小显式环境、
// 钉定 DefaultChildPATH/HOME;registry.go 记载动机 naslo-a6ah「被妥协的
// nasd 环境无法借 PATH 注入同名二进制」):settleUdev 是每次磁盘观察前
// 反复运行的生产执行点(boot、周期轮、新鲜化腿),spawn 通道必须同规
// (hw/smart 同姿势,159259f)——二进制在 init()(进程原始 PATH)解析为
// 绝对路径钉死,此后测试/请求进程的 PATH 改写顶替不了它
// (udevcommands_test.go canary 钉死)。解析失败 = 能力诚实缺席:类不注册,
// settleUdev 把 executil 的 typed EXEC_CLASS_UNREGISTERED 如实折进
// SourceErrs——与旧通道的 exec not-found 词汇同消费(缺席/失败如实进
// 源错误,不中断观察,storagescan.go settleUdev 注)。
//
// 类参数:Args = ExactArgs("settle")(唯一冻结词形,settle 无参);
// EnvKeys 空 = 最小显式环境(只带钉定 PATH/HOME——udevadm settle 只读
// udev 事件队列,不需要任何环境键);CancelSafe = true(纯只读排空等待,
// 杀进程无可证副作用);Timeout 见 udevSettleClassTimeout。注册幂等姿势
// 与 hw/smart RegisterClasses 同规:同名类重注册按 Lookup 查重是无操作,
// 同名类不同 Bin panic(naslo-d1a 项9——init() 与装配双注册并存时,静默
// 沿用旧 bin 会让注册表实际指向哪个二进制无从知晓)。

import (
	"os/exec"
	"time"

	"naslo/internal/executil"
)

// ClassUdevSettle 是 udevadm settle 的注册类名(registry key;调用面只经
// settleUdev 走本类,永不携带二进制路径)。
const ClassUdevSettle = "managercore.udev.settle"

// udevSettleClassTimeout 是 settle 命令类的子进程预算(声明即契约,注册
// 期钉死)。旧通道无预算(ctx 之外可无限挂);executil 类预算为强制项,取
// smart probe 档同值(15s)——空队列上的 settle 是毫秒级,调用侧另有
// udevSettleTimeout(5s)作传播屏障预算先到期,类预算只是「永不无限挂」
// 的注册表面下限,正常路径不参与判定。
const udevSettleClassTimeout = 15 * time.Second

// udevSettleArgs 是 settle 的唯一冻结词形(argv 去 bin 头)。
var udevSettleArgs = []string{"settle"}

// RegisterUdevadmClasses 把 udevadm settle 命令类按解析好的绝对二进制
// 注册进 executil 编译期注册表。幂等(同名同类 Bin 重注册是无操作),
// 调用方须在 executil.Seal 之前运行。空 bin = 工具缺席,类不注册。
func RegisterUdevadmClasses(bin string) {
	if bin == "" {
		return
	}
	if existing, ok := executil.Lookup(ClassUdevSettle); ok {
		if existing.Bin != bin {
			panic("managercore: class " + ClassUdevSettle + " is already registered for binary " + existing.Bin +
				"; refusing to keep it silently under " + bin)
		}
		return
	}
	executil.Register(executil.Class{
		Name: ClassUdevSettle,
		Bin:  bin,
		// ExactArgs 冻结词形(settle 无参;类只钉参数形态,二进制在 Bin)。
		Args:       executil.ExactArgs(udevSettleArgs...),
		Timeout:    udevSettleClassTimeout,
		CancelSafe: true,
	})
}

// init 在 import 期从进程原始 PATH 解析 udevadm 并自注册(编译期注册表
// 姿势,hw/smart/restic/pkgmgr 同规);解析失败不注册任何类——能力诚实
// 缺席(使用时 typed EXEC_CLASS_UNREGISTERED,不是运行时 PATH 劫持面)。
func init() {
	bin, err := exec.LookPath("udevadm")
	if err != nil {
		return
	}
	RegisterUdevadmClasses(bin)
}
