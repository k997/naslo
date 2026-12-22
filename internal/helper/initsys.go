package helper

// initsys.go — helper 侧 init 系统探测（naslo-50r）：svc 动作族按 init 系
// 统分派的前提是先诚实地知道宿主跑的是哪个 init。探测在注册期（helper
// boot）做一次，结果决定哪一套 svc 词形注册进 registry——Types() 的枚举
// 就是「本宿主的服务管理能力」的机器可查陈述。
//
// 诚实纪律：
//   - 探测只认实机钉死的判词，不认「装了某个包」——openrc/runit 的管理
//     工具可以与 systemd 共存于一个文件系统（Debian 装了 openrc 包的宿主
//     上 rc-service 与 systemctl 同在），只有「正在运行的 init」的运行时
//     痕迹才是分派依据（纪律 9：后端行为差异实机钉死）。
//   - 探测不出（unknown）→ 整族不注册：svc 动作得到 typed unknown-action
//     拒绝，边界陈述保持诚实——不猜测、不默认 systemd。
//
// 探测点（逐点实机证据，见各常量注）：
//   - systemd：/run/systemd/system 目录在场。这是 systemd 自身的运行判词
//     （sd_booted(3) 同款检查；PID1 systemd 启动即创建），装了 systemd 工具
//     而非 systemd 引导的宿主上不存在。
//   - OpenRC：/run/openrc 目录在场。openrc 自 boot 起维护的运行时目录
//     （Alpine 3.22.6 VM 实测在场；openrc 未接管宿主时不存在）。
//   - runit：/run/runit/runsvdir 在场。runit stage-2 起 runsvdir 在此挂出
//     服务监督目录（Void ROOTFS 20250202 实测：/var/service ->
//     ../run/runit/runsvdir/current -> /etc/runit/runsvdir/default）。
//   - 兜底：PID1 comm 逐字比对（/proc/1/comm）。只认无歧义词形
//     （"runit"/"runit-init"——Void 实测 comm="runit"；"init" 对
//     busybox/sysvinit/openrc inittab 形态有歧义——Alpine 实测 comm=
//     "init"，不映射；"openrc-init" 保留给 openrc-init 作 PID1 的形态）；
//     目录探测点在场时本兜底不参与。

import (
	"os"
	"strings"
)

// InitKind 是探测到的 init 系统（封闭词表）。零值不是成员——探测失败用
// InitUnknown 显式陈述，不落零值歧义。
type InitKind string

const (
	InitSystemd InitKind = "systemd"
	InitOpenRC  InitKind = "openrc"
	InitRunit   InitKind = "runit"
	InitUnknown InitKind = "unknown"
)

// init 探测点路径（参数化常量：测试注入替身 FS，生产不覆盖）。
const (
	probeSystemdDir = "/run/systemd/system"
	probeOpenRCDir  = "/run/openrc"
	probeRunitDir   = "/run/runit/runsvdir"
	probePID1Comm   = "/proc/1/comm"
)

// FSProbe 是探测的世界缝：目录存在性 + 文件读取。生产实现走 os；测试
// 注入 canned 世界，不依赖真宿主。
type FSProbe struct {
	// DirExists 报告 path 是否存在且为目录。
	DirExists func(path string) bool
	// ReadFile 读整个文件（不存在的路径返回 error）。
	ReadFile func(path string) ([]byte, error)
}

// DefaultFSProbe 返回生产探测缝。
func DefaultFSProbe() FSProbe {
	return FSProbe{
		DirExists: func(path string) bool {
			fi, err := os.Stat(path)
			return err == nil && fi.IsDir()
		},
		ReadFile: os.ReadFile,
	}
}

// DetectInit 按实机钉死的判词探测宿主 init。顺序即优先级：目录判词全部
// 在场缺失时才落 PID1 comm 兜底；探测不出 = InitUnknown（整族不注册）。
func DetectInit(p FSProbe) InitKind {
	if p.DirExists(probeSystemdDir) {
		return InitSystemd
	}
	if p.DirExists(probeOpenRCDir) {
		return InitOpenRC
	}
	if p.DirExists(probeRunitDir) {
		return InitRunit
	}
	if comm, err := p.ReadFile(probePID1Comm); err == nil {
		switch strings.TrimSpace(string(comm)) {
		case "openrc-init":
			return InitOpenRC
		case "runit", "runit-init":
			return InitRunit
		case "systemd":
			return InitSystemd
		}
	}
	return InitUnknown
}

// InitDetector 是注册期的探测缝（生产 = DetectInit(DefaultFSProbe())；
// 测试注入 canned 结果）。
type InitDetector func() InitKind

// DetectInitDefault 是生产探测函数。
func DetectInitDefault() InitKind {
	return DetectInit(DefaultFSProbe())
}
