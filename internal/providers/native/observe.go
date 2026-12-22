package native

// observe.go — 原生服务观察面（qna 05 B.4 Service Adapter 的 status 腿；
// qna 05 B.6：普通权限可完成的读取不进 helper——is-active/is-enabled 是
// 只读查询，nasd 经 executil 编译期命令类直接 spawn systemctl）。
//
// 诚实纪律：stdout 的状态词是事实，逐字呈现，不折算成产品状态词
// （§7「基本状态靠观察呈现」）；词在词表外/通道缺席/不可解析 = Known=
// false 如实上抛，绝不猜（观察不冒充裁决；nfs/smb 观察器同一姿势）。
// is-active 的 exit 4 是「unit 未加载/未找到」的独立事实（systemd 262
// 实测：缺失 unit 打印 "inactive" 但 exit 4——词与退出码都保留，不互相
// 改写）。
//
// 写后读回的结算（start/stop 的三态回执）消费同一观察面——单一结算通
// 道，helper svc.unit.* 族不再造第二个结算面（network 族同一裁决）。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
)

// 命令类名（注册表键；只读查询类，杀进程无可观察副作用 → CancelSafe）。
const (
	// ClassIsActive 查询一个 unit 的激活态（systemctl is-active <unit>）。
	ClassIsActive = "nativesvc.is-active"
	// ClassIsEnabled 查询一个 unit 的 unit-file 状态（systemctl
	// is-enabled <unit>；登记门的存在性证据源）。
	ClassIsEnabled = "nativesvc.is-enabled"
	// ClassUnitType 查询一个 unit 的 Type 属性（systemctl show -p Type
	// --value <unit>；启停结算的单元类型证据源，naslo-ug0d）。
	ClassUnitType = "nativesvc.unit-type"
)

// observeTimeout 是只读查询的子进程预算（D-Bus 往返，毫秒级；15s 对慢
// 总线宽裕）。
const observeTimeout = 15 * time.Second

// Tools 是观察类绑定的绝对路径集（装配期解析注入；空 = 该类不注册）。
type Tools struct {
	Systemctl string
}

// DefaultTools 按 PATH 解析 systemctl 到绝对路径（sbin 族回落发行版标准
// 安装点；缺席留空——类不注册，观察如实 typed 拒绝，不是 PATH 劫持面）。
func DefaultTools() Tools {
	var t Tools
	if p, err := exec.LookPath("systemctl"); err == nil {
		t.Systemctl = p
	} else {
		for _, dir := range []string{"/usr/bin", "/usr/sbin", "/bin", "/sbin"} {
			p := filepath.Join(dir, "systemctl")
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
				t.Systemctl = p
				break
			}
		}
	}
	return t
}

// RegisterClasses 登记观察命令类（bin 缺席 → 类不注册，使用时 typed
// EXEC_CLASS_UNREGISTERED）。同一类、同一 bin 重复登记幂等；同类换 bin
// 是装配冲突，panic 拒绝静默沿用旧绑定。
func RegisterClasses(t Tools) []string {
	var registered []string
	if t.Systemctl == "" {
		return nil
	}
	reg := func(name string, verb string, policy executil.ArgvPolicy) {
		if existing, ok := executil.Lookup(name); ok {
			if existing.Bin != t.Systemctl {
				panic(fmt.Sprintf("native: class %q is already registered for binary %q; refusing to keep it silently under %q",
					name, existing.Bin, t.Systemctl))
			}
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        t.Systemctl,
			Args:       policy,
			Timeout:    observeTimeout,
			CancelSafe: true,
		})
		registered = append(registered, name)
	}
	reg(ClassIsActive, "is-active", isActiveArgsPolicy)
	reg(ClassIsEnabled, "is-enabled", isEnabledArgsPolicy)
	reg(ClassUnitType, "show", unitTypeArgsPolicy)
	return registered
}

// IsActiveArgs 构造 is-active 查询 argv（不含 argv[0]）。
func IsActiveArgs(unit string) []string { return []string{"is-active", unit} }

// IsEnabledArgs 构造 is-enabled 查询 argv（不含 argv[0]）。
func IsEnabledArgs(unit string) []string { return []string{"is-enabled", unit} }

// UnitTypeArgs 构造 unit Type 查询 argv（不含 argv[0]）。--value 让输出
// 是单词属性值（systemd 262 实测：加载中的 unit 打 "simple"/"oneshot"
// 等单词 exit 0；缺席 unit 打空行仍 exit 0——空词落词表外，Known=false
// 如实折叠）。
func UnitTypeArgs(unit string) []string { return []string{"show", "-p", "Type", "--value", unit} }

// isActiveArgsPolicy 是 nativesvc.is-active 的 argv 白名单。
func isActiveArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "is-active" {
		return fmt.Errorf("argv must be [is-active UNIT], got %q", args)
	}
	return helper.ValidateUnitName(args[1])
}

// isEnabledArgsPolicy 是 nativesvc.is-enabled 的 argv 白名单。
func isEnabledArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "is-enabled" {
		return fmt.Errorf("argv must be [is-enabled UNIT], got %q", args)
	}
	return helper.ValidateUnitName(args[1])
}

// unitTypeArgsPolicy 是 nativesvc.unit-type 的 argv 白名单。
func unitTypeArgsPolicy(args []string) error {
	if len(args) != 5 || args[0] != "show" || args[1] != "-p" || args[2] != "Type" || args[3] != "--value" {
		return fmt.Errorf("argv must be [show -p Type --value UNIT], got %q", args)
	}
	return helper.ValidateUnitName(args[4])
}

// CheckClassShape 是装配期 builder/policy 双钉自检：构造 argv 必须过本
// 类白名单、白名单外的形状必须被拒（漂移在启动即炸，container/restic
// 同姿势）。
func CheckClassShape() {
	const fixture = "shape-check.service"
	for _, c := range []struct {
		class string
		args  []string
	}{
		{ClassIsActive, IsActiveArgs(fixture)},
		{ClassIsEnabled, IsEnabledArgs(fixture)},
		{ClassUnitType, UnitTypeArgs(fixture)},
	} {
		policy, ok := executil.Lookup(c.class)
		if !ok {
			continue // 类未注册（systemctl 缺席）= 诚实缺席，无可校验
		}
		if err := policy.Args(c.args); err != nil {
			panic(fmt.Sprintf("native: %s builder/policy drift: %v", c.class, err))
		}
		if err := policy.Args(append(c.args[:1:1], "shape-check.timer")); err == nil {
			panic(fmt.Sprintf("native: %s policy accepted a non-service unit", c.class))
		}
	}
}

// RunFunc 是观察 spawn 缝（生产 = ExecRunFunc 的 executil 类；测试注入
// canned Result——真实 systemctl 输出钉在 testdata）。
type RunFunc func(ctx context.Context, class string, args []string, env []string) (executil.Result, error)

// ExecRunFunc 返回生产执行缝（executil 编译期类）。
func ExecRunFunc() RunFunc {
	return func(ctx context.Context, class string, args []string, env []string) (executil.Result, error) {
		return executil.Run(ctx, class, args, env)
	}
}

// --- 状态词表（systemd 262 实测钉定；词表外如实 Known=false） ----------

// activeWords 是 is-active 输出的封闭词表（systemctl(1) 的 state 词）。
var activeWords = map[string]bool{
	"active": true, "reloading": true, "inactive": true, "failed": true,
	"activating": true, "deactivating": true, "unknown": true,
}

// unitFileWords 是 is-enabled 输出的封闭词表（unit file state 词）。
var unitFileWords = map[string]bool{
	"enabled": true, "enabled-runtime": true,
	"linked": true, "linked-runtime": true,
	"attached": true, "attached-runtime": true,
	"disabled": true, "static": true, "indirect": true,
	"generated": true, "generated-mixed": true,
	"transient": true, "masked": true, "masked-runtime": true,
	"not-found": true, "bad": true,
}

// exitCodeNotFound 是 systemctl 对「unit 未加载/未找到」的约定退出码
// （systemd 262 实测：is-active 与 is-enabled 对缺失 unit 同报 4——is-
// active 的 stdout 词可能仍是 "inactive"，退出码是 not-found 的独立证据，
// 两者都保留）。
const exitCodeNotFound = 4

// WordFact 是一次状态查询的诚实事实：Word 是逐字 stdout（trim 后），
// Known 声明词在封闭词表内，NotFound 携带 exit 4 的 not-found 事实，
// Detail 是通道失败/不可解析的如实细节（Known=false 时非空）。
type WordFact struct {
	Word     string `json:"word"`
	Known    bool   `json:"known"`
	NotFound bool   `json:"notFound,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// Observation 是一个登记实例的完整状态观察（is-active + is-enabled 两
// 轴独立，互不冒充）。
type Observation struct {
	Active  WordFact `json:"active"`
	Enabled WordFact `json:"enabled"`
}

// wordShape 是防御性的 stdout 形状门：is-active/is-enabled 的正常输出是
// 单行状态词；多行/异常长的输出按不可解析处理（不猜）。
var wordShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// observeLeg 跑一条查询腿并把结局折成 WordFact（通道失败/词表外都是
// Known=false 的如实事实，不是 panic 级错误）。
func observeLeg(ctx context.Context, run RunFunc, class, unit string, args []string, vocabulary map[string]bool) WordFact {
	if run == nil {
		return WordFact{Detail: "observation face is not wired", Known: false}
	}
	res, err := run(ctx, class, args, nil)
	if err != nil {
		// EXEC_* 结局（类未注册/被杀/启动失败）：证据通道没产结果。
		return WordFact{Detail: fmt.Sprintf("channel failed: %v", err)}
	}
	if res.ExitCode < 0 {
		return WordFact{Detail: fmt.Sprintf("systemctl killed by signal (exit %d)", res.ExitCode)}
	}
	word := strings.TrimSpace(string(res.Stdout))
	if strings.ContainsAny(word, " \t\n\r") {
		return WordFact{Word: word,
			Detail: fmt.Sprintf("systemctl exited %d with a multi-word output; refusing to guess the state", res.ExitCode)}
	}
	fact := WordFact{
		Word:     word,
		Known:    vocabulary[word],
		NotFound: res.ExitCode == exitCodeNotFound,
	}
	if !fact.Known {
		fact.Detail = fmt.Sprintf("state word %q (exit %d) is outside the vocabulary; refusing to guess", word, res.ExitCode)
	}
	return fact
}

// Observe 观察一个 unit 的 is-active / is-enabled 两轴。unit 词形在
// spawn 前 typed 拒绝（与 argv policy 双钉）。观察永不改写（§4.2）。
func Observe(ctx context.Context, run RunFunc, unit string) (Observation, error) {
	if err := ValidateUnitWord(unit); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service observe: %v", err), "unit", unit)
	}
	return Observation{
		Active:  observeLeg(ctx, run, ClassIsActive, unit, IsActiveArgs(unit), activeWords),
		Enabled: observeLeg(ctx, run, ClassIsEnabled, unit, IsEnabledArgs(unit), unitFileWords),
	}, nil
}

// unitTypeWords 是 systemctl show -p Type --value 输出的封闭词表
// （systemd 文档化的 Type 值；systemd 262 实测词形）。空输出
// （缺席 unit 实测 exit 0 空行）落词表外，Known=false 如实折叠。
var unitTypeWords = map[string]bool{
	"oneshot": true, "simple": true, "exec": true, "forking": true,
	"notify": true, "notify-reload": true, "dbus": true,
}

// observeUnitType 是启停结算腿的单元类型证据读回（naslo-ug0d）：
// start+inactive 的结算词二义（oneshot 完成态 vs 启动即退出的守护尸态）
// 只能由 Type 收窄。证据缺席（通道失败/词表外/空输出）= Known=false
// 如实事实，由结算腿降 Unknown，绝不回退成 oneshot 推定。
func observeUnitType(ctx context.Context, run RunFunc, unit string) WordFact {
	return observeLeg(ctx, run, ClassUnitType, unit, UnitTypeArgs(unit), unitTypeWords)
}

// activeSettled 报告一个 is-active 词是否意味着 unit 处于 active 面
// （start 结算的成功词；reloading 视同在跑）。
func activeSettled(word string) bool {
	return word == "active" || word == "reloading"
}
