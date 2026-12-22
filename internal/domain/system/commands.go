package system

// 主机设置的命令面(naslo-uty.1,docs/architecture.md §10 "系统设置涵盖
// NAS 名称、hostname、timezone/NTP、电源"):hostname/timezone/NTP/关机/
// 重启全部经 executil 编译期命令类——argv 白名单钉死参数形态,白名单外
// 在 spawn 之前 typed 拒绝;特权面动作逐类标注 cancel-safe 与否(docs/
// lessons/concurrency.md §3)。
//
// 注册姿势与 helper 动作族同规(privilege.md §1):工具在装配期解析为
// 绝对路径,运行时从不走 PATH;缺工具 → 该类不注册 → 调用得到 typed
// EXEC_CLASS_UNREGISTERED 拒绝(不是运行时 PATH 劫持面)。
//
// cancel-safety 是命令类属性:设置类(hostname/timezone/NTP)把系统
// 属性写成给定值,重放收敛、杀后效果可重观察,标 cancel-safe(被杀
// 回答 typed cancellation);电源动作(关机/重启)是破坏性终局——杀在
// 半途时停机范围不可证明(服务排空到哪一步了?),标非 cancel-safe,
// 被杀回答 EXEC_UNCERTAIN,禁止盲重试。
//
// 关机/重启额外带确认参数:confirm!=true 在领域层直接 typed 拒绝
// (CodePreconditionRequired),命令根本不进注册表。

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 命令类名(wire-stable 注册表键)。
const (
	ClassHostnameSet    = "system.hostname.set"
	ClassHostnameShow   = "system.hostname.show"
	ClassTimezoneSet    = "system.timezone.set"
	ClassTimezoneShow   = "system.timezone.show"
	ClassNTPSet         = "system.ntp.set"
	ClassNTPShow        = "system.ntp.show"
	ClassNTPEnabledShow = "system.ntp.enabled.show"
	ClassPowerOff       = "system.power.off"
	ClassReboot         = "system.power.reboot"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	// settingTimeout 覆盖 hostnamectl/timedatectl 的 D-Bus 往返:10s 宽裕
	// 且远小于任何 systemd 自身超时。
	settingTimeout = 10 * time.Second
	// powerTimeout 给 shutdown/reboot:命令向 systemd 投递终局事务后立即
	// 返回,30s 是宽裕上界;杀入半途是 EXEC_UNCERTAIN(见上)。
	powerTimeout = 30 * time.Second
)

// Tools 是命令类绑定的绝对路径集(装配期由 cmd/nasd 解析注入;空字段
// = 该工具缺席,对应动作不注册)。默认解析入口是 DefaultTools。
type Tools struct {
	Hostnamectl string
	Timedatectl string
	Shutdown    string
	Reboot      string
}

// DefaultTools 用 exec.LookPath 解析四个工具到绝对路径。找不到的工具
// 留空(不是错误):缺 hostnamectl 的宿主上,设置动作如实 typed 拒绝,
// 其余能力照常。
func DefaultTools() Tools {
	var t Tools
	t.Hostnamectl, _ = exec.LookPath("hostnamectl")
	t.Timedatectl, _ = exec.LookPath("timedatectl")
	t.Shutdown, _ = exec.LookPath("shutdown")
	t.Reboot, _ = exec.LookPath("reboot")
	return t
}

// RegisterCommandClasses 登记本域的全部命令类:Bin 必须绝对路径
// (executil 注册期钉死),空路径的工具跳过(该类不注册)。返回实际
// 注册的类名(装配日志素材)。重复注册/Seal 后注册由 executil panic
// ——配置 bug 在第一次测试运行炸掉,不静默漂移。
func RegisterCommandClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args executil.ArgvPolicy, timeout time.Duration, cancelSafe bool) {
		if bin == "" {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        bin,
			Args:       args,
			Timeout:    timeout,
			CancelSafe: cancelSafe,
		})
		registered = append(registered, name)
	}
	reg(ClassHostnameSet, t.Hostnamectl, hostnameSetArgs, settingTimeout, true)
	reg(ClassHostnameShow, t.Hostnamectl, executil.ExactArgs("hostname"), settingTimeout, true)
	reg(ClassTimezoneSet, t.Timedatectl, timezoneSetArgs, settingTimeout, true)
	reg(ClassTimezoneShow, t.Timedatectl, executil.ExactArgs("show", "-p", "Timezone"), settingTimeout, true)
	reg(ClassNTPSet, t.Timedatectl, ntpSetArgs, settingTimeout, true)
	reg(ClassNTPShow, t.Timedatectl, executil.ExactArgs("show", "-p", "NTPSynchronized"), settingTimeout, true)
	reg(ClassNTPEnabledShow, t.Timedatectl, executil.ExactArgs("show", "-p", "NTP"), settingTimeout, true)
	reg(ClassPowerOff, t.Shutdown, executil.ExactArgs("-h", "now"), powerTimeout, false)
	reg(ClassReboot, t.Reboot, executil.ExactArgs(), powerTimeout, false)
	return registered
}

// ---- 参数形状纯校验(ArgvPolicy 与领域预检共用) ----

// hostnamePattern 是 RFC 1123 hostname 形态:点分隔标签,每标签字母数
// 字与连字符、不以连字符起止。禁空白、NUL、前导 '-'(argv 选项伪装,
// privilege.md §2)。
var hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

// validateHostname 是纯形状校验(不读环境/文件系统——ArgvPolicy 契约)。
func validateHostname(name string) error {
	if name == "" {
		return errs.E(CodeSettingInvalid, "hostname must not be empty", "field", "hostname")
	}
	if len(name) > 253 {
		return errs.E(CodeSettingInvalid, "hostname exceeds 253 characters", "field", "hostname")
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) > 63 {
			return errs.E(CodeSettingInvalid, "hostname label exceeds 63 characters", "field", "hostname")
		}
	}
	if !hostnamePattern.MatchString(name) {
		return errs.E(CodeSettingInvalid, "hostname must be an RFC 1123 hostname (letters, digits, dots and hyphens; no leading/trailing hyphen)",
			"field", "hostname")
	}
	return nil
}

// tzSegmentPattern 是 IANA 时区名每段的合法形态:以字母/数字起头,
// 后随字母数字、下划线、加号、连字符(如 Asia/Shanghai、Etc/GMT+8)。
// 首字符禁 '-'(argv 选项伪装,privilege.md §2);路径遍历(".." 含
// 点、不在字符集)与空段在分段形态上被拒;整体非空与长度由
// validateTimezone 钉。
var tzSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+-]*$`)

// validateTimezone 是纯形状校验;调用方(SetTimezone)额外用
// time.LoadLocation 核对 tzdata 在册(域侧预检,不进 ArgvPolicy——
// 策略必须纯,privilege.md §1)。
func validateTimezone(tz string) error {
	if tz == "" || len(tz) > 256 {
		return errs.E(CodeSettingInvalid, "timezone must be a non-empty IANA name (max 256 characters)", "field", "timezone")
	}
	for _, seg := range strings.Split(tz, "/") {
		if !tzSegmentPattern.MatchString(seg) {
			return errs.E(CodeSettingInvalid, "timezone segments must be letters, digits, underscore, plus and hyphen (no traversal, no whitespace, no leading '-')",
				"field", "timezone")
		}
	}
	return nil
}

// ntpVocabulary 是 NTP 开关的封闭词表(closed vocabulary:运行时不猜,
// true/false 之外一律拒绝)。
var ntpVocabulary = map[string]bool{"true": true, "false": true}

func validateNTP(value string) error {
	if !ntpVocabulary[value] {
		return errs.E(CodeSettingInvalid, "NTP toggle must be \"true\" or \"false\"", "field", "ntp")
	}
	return nil
}

// ---- argv 策略(注册表钉死的参数形态) ----

func hostnameSetArgs(args []string) error {
	if len(args) != 2 || args[0] != "set-hostname" {
		return fmt.Errorf("argv must be [set-hostname NAME], got %q", args)
	}
	return validateHostname(args[1])
}

func timezoneSetArgs(args []string) error {
	if len(args) != 2 || args[0] != "set-timezone" {
		return fmt.Errorf("argv must be [set-timezone ZONE], got %q", args)
	}
	return validateTimezone(args[1])
}

func ntpSetArgs(args []string) error {
	if len(args) != 2 || args[0] != "set-ntp" {
		return fmt.Errorf("argv must be [set-ntp true|false], got %q", args)
	}
	return validateNTP(args[1])
}

// ---- 领域动作面 ----

// runChecked 跑一个命令类并把"观察到的非零退出"翻译成 typed
// HOST_COMMAND_FAILED:exit 0 是唯一成功形态。
func runChecked(ctx context.Context, class string, args []string, detail string) (string, error) {
	res, err := executil.Run(ctx, class, args, nil)
	if err != nil {
		// EXEC_* 类型化结局(被杀/起不来):底层事实原样上浮,领域
		// 不化妆(§12:底层错误不泄露宿主敏感信息——executil 的
		// 消息已按此措辞)。
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errs.E(CodeHostCommandFailed,
			fmt.Sprintf("%s: host command exited %d", detail, res.ExitCode),
			"class", class, "exitCode", fmt.Sprint(res.ExitCode),
			"stderr", strings.TrimSpace(string(res.Stderr)))
	}
	return string(res.Stdout), nil
}

// oneLine 把单行型 stdout 收敛为无尾换行的字符串;空输出是失败事实
// (命令成功但没给答案 = 没有可用读数),typed 拒绝,不交空串给调用方
// 猜。
func oneLine(class, out, what string) (string, error) {
	line := strings.TrimSpace(out)
	if line == "" {
		return "", errs.E(CodeHostCommandFailed,
			fmt.Sprintf("%s: host command succeeded with empty %s output", class, what),
			"class", class)
	}
	return line, nil
}

// parseProperty 解析 timedatectl show 的单属性应答行
// ("Timezone=Asia/Shanghai")。前缀不匹配是协议偏差,typed 失败,
// 不猜内容。
func parseProperty(class, line, property string) (string, error) {
	prefix := property + "="
	if !strings.HasPrefix(line, prefix) {
		return "", errs.E(CodeHostCommandFailed,
			fmt.Sprintf("unexpected timedatectl reply %q for property %s", line, property),
			"class", class)
	}
	return strings.TrimPrefix(line, prefix), nil
}

// SetHostname 经 system.hostname.set 类设置静态 hostname。参数先过
// 纯形状校验(422 SETTING_INVALID 在 spawn 之前);写后必观察(纪律 1:
// exit 0 不是证据):set 后立即读回静态 hostname 比对,不符是 typed
// INTERNAL——结果已观察,重观察后可重试。非零退出是
// HOST_COMMAND_FAILED。
func SetHostname(ctx context.Context, name string) error {
	if err := validateHostname(name); err != nil {
		return err
	}
	if _, err := runChecked(ctx, ClassHostnameSet, []string{"set-hostname", name}, "hostnamectl set-hostname"); err != nil {
		return err
	}
	got, err := Hostname(ctx)
	if err != nil {
		return err
	}
	if got != name {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("hostname read back as %q after setting %q", got, name),
			"class", ClassHostnameShow, "hostname", got)
	}
	return nil
}

// Hostname 读回静态 hostname(system.hostname.show 类)。
func Hostname(ctx context.Context) (string, error) {
	out, err := runChecked(ctx, ClassHostnameShow, []string{"hostname"}, "hostnamectl hostname")
	if err != nil {
		return "", err
	}
	return oneLine(ClassHostnameShow, out, "hostname")
}

// SetTimezone 经 system.timezone.set 类设置时区。域侧先核 shape,再核
// tzdata 在册(time.LoadLocation——不在册的 IANA 名是 422,不发给
// timedatectl 撞运气)。写后必观察:set 后读回 Timezone 属性比对,不符
// 是 typed INTERNAL(exit 0 不是证据,纪律 1)。
func SetTimezone(ctx context.Context, tz string) error {
	if err := validateTimezone(tz); err != nil {
		return err
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return errs.E(CodeSettingInvalid,
			fmt.Sprintf("timezone %q is not in the local tzdata", tz),
			"field", "timezone")
	}
	if _, err := runChecked(ctx, ClassTimezoneSet, []string{"set-timezone", tz}, "timedatectl set-timezone"); err != nil {
		return err
	}
	got, err := Timezone(ctx)
	if err != nil {
		return err
	}
	if got != tz {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("timezone read back as %q after setting %q", got, tz),
			"class", ClassTimezoneShow, "timezone", got)
	}
	return nil
}

// Timezone 读回当前时区(system.timezone.show,解析
// "Timezone=Asia/Shanghai" 单属性应答)。
func Timezone(ctx context.Context) (string, error) {
	out, err := runChecked(ctx, ClassTimezoneShow,
		[]string{"show", "-p", "Timezone"}, "timedatectl show -p Timezone")
	if err != nil {
		return "", err
	}
	line, err := oneLine(ClassTimezoneShow, out, "Timezone")
	if err != nil {
		return "", err
	}
	return parseProperty(ClassTimezoneShow, line, "Timezone")
}

// SetNTP 开关 NTP 同步(system.ntp.set;value 走封闭词表 true/false)。
// 写后必观察:set 后读回 enabled 态(NTPEnabled——set-ntp 写的开关事实,
// 与 NTPSynchronized 的「时钟已同步」观察分家:刚开启 NTP 不会立刻同步,
// 刚关闭也可能保持已同步,比对后者会把正确写入误报为失败)比对,不符
// 是 typed INTERNAL。
func SetNTP(ctx context.Context, enabled bool) error {
	value := "false"
	if enabled {
		value = "true"
	}
	if err := validateNTP(value); err != nil {
		return err
	}
	if _, err := runChecked(ctx, ClassNTPSet, []string{"set-ntp", value}, "timedatectl set-ntp"); err != nil {
		return err
	}
	got, err := NTPEnabled(ctx)
	if err != nil {
		return err
	}
	if got != enabled {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("NTP enabled read back as %v after setting %v", got, enabled),
			"class", ClassNTPEnabledShow, "ntpEnabled", fmt.Sprint(got))
	}
	return nil
}

// NTPEnabled 读回 NTP 开关态(system.ntp.enabled.show,"NTP=yes|no" 单属
// 性应答)。只认 yes/no 两值;其他文本是协议偏差,typed 失败,不猜布尔。
func NTPEnabled(ctx context.Context) (bool, error) {
	out, err := runChecked(ctx, ClassNTPEnabledShow,
		[]string{"show", "-p", "NTP"}, "timedatectl show -p NTP")
	if err != nil {
		return false, err
	}
	line, err := oneLine(ClassNTPEnabledShow, out, "NTP")
	if err != nil {
		return false, err
	}
	value, err := parseProperty(ClassNTPEnabledShow, line, "NTP")
	if err != nil {
		return false, err
	}
	switch value {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, errs.E(CodeHostCommandFailed,
			"timedatectl NTP answer outside yes/no", "class", ClassNTPEnabledShow)
	}
}

// NTPSynchronized 读回同步状态(system.ntp.show,"NTPSynchronized=
// yes|no" 单属性应答)。只认 yes/no 两值;其他文本是协议偏差,typed
// 失败,不猜布尔。
func NTPSynchronized(ctx context.Context) (bool, error) {
	out, err := runChecked(ctx, ClassNTPShow,
		[]string{"show", "-p", "NTPSynchronized"}, "timedatectl show -p NTPSynchronized")
	if err != nil {
		return false, err
	}
	line, err := oneLine(ClassNTPShow, out, "NTPSynchronized")
	if err != nil {
		return false, err
	}
	value, err := parseProperty(ClassNTPShow, line, "NTPSynchronized")
	if err != nil {
		return false, err
	}
	switch value {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, errs.E(CodeHostCommandFailed,
			"timedatectl NTPSynchronized answer outside yes/no", "class", ClassNTPShow)
	}
}

// confirmRefusal 是电源动作的确认门:未确认的关机/重启在领域层 typed
// 拒绝(428),命令不进注册表——客户端自报"来自 Web"不是安全依据
// (§11.2:API 始终按权限和确认条件校验)。
func confirmRefusal(action string) error {
	return errs.E(errs.CodePreconditionRequired,
		fmt.Sprintf("%s requires explicit confirmation", action),
		"action", action, "confirm", "required")
}

// PowerOff 经 system.power.off 类向宿主下达关机(shutdown -h now)。
// confirm 必须为 true,否则 428 PRECONDITION_REQUIRED;命令类声明为
// 非 cancel-safe——被杀的运行回答 EXEC_UNCERTAIN,副作用范围不可证明,
// 禁止盲重试。
func PowerOff(ctx context.Context, confirm bool) error {
	if !confirm {
		return confirmRefusal("power-off")
	}
	_, err := runChecked(ctx, ClassPowerOff, []string{"-h", "now"}, "shutdown -h now")
	return err
}

// Reboot 经 system.power.reboot 类下达重启(reboot)。确认门与
// cancel-safety 姿态同 PowerOff。
func Reboot(ctx context.Context, confirm bool) error {
	if !confirm {
		return confirmRefusal("reboot")
	}
	_, err := runChecked(ctx, ClassReboot, []string{}, "reboot")
	return err
}
