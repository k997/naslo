package executil

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
)

// Defaults for unspecified Class fields.
const (
	DefaultStdoutLimit = 8 << 20
	DefaultStderrLimit = 64 << 10
	DefaultWaitDelay   = 2 * time.Second
)

// ArgvPolicy validates the FULL argument vector (the arguments after the
// class's pinned executable) for one command class. This is the argv
// whitelist: a class "钉死参数形态", everything outside the shape is refused
// before the child exists. A policy MUST be a pure validation over the
// supplied args: it must never mutate args (the slice runs as-is into
// execve) and must never consult the environment, the filesystem, or any
// other world fact (deterministic pre-spawn refusal).
type ArgvPolicy func(args []string) error

// ExactArgs builds the strictest argv shape: the argument vector must equal
// the pinned slice, element for element — the parameterless invocation class.
func ExactArgs(want ...string) ArgvPolicy {
	return func(args []string) error {
		if len(args) != len(want) {
			return fmt.Errorf("argv must be exactly %q, got %q", want, args)
		}
		for i := range want {
			if args[i] != want[i] {
				return fmt.Errorf("argv must be exactly %q, got %q", want, args)
			}
		}
		return nil
	}
}

// Class is one registered command class: the executable, its argv shape, the
// environment it may see, its time bounds, its capture bounds, and its kill
// semantics. Register pins all of it for the process lifetime.
type Class struct {
	// Name is the registry key — the ONLY handle Run/Start accept. Requests
	// never carry a binary path; the executable is the registered one.
	Name string
	// Bin is the ABSOLUTE path of the pinned executable (no shell, argv
	// arrays only — the旧 executor's privileged-spawn posture).
	Bin string
	// Args is the argv whitelist for this class. Required.
	Args ArgvPolicy
	// EnvKeys extends the pinned base environment (DefaultChildPATH/
	// DefaultChildHOME) with the keys this class may receive by request;
	// request-supplied values (KEY=VALUE) for keys outside the whitelist
	// are refused (CodeEnvRejected). PATH/HOME are pinned — not requestable.
	EnvKeys []string
	// Timeout is the class's wall-clock budget (never zero — a run that
	// must not be time-bounded does not belong in this executor).
	Timeout time.Duration
	// WaitDelay bounds the post-exit pipe drain window: a killed child's
	// orphaned grandchildren can never stall the outcome (zero uses
	// DefaultWaitDelay).
	WaitDelay time.Duration
	// StdoutLimit/StderrLimit bound the Run face's captured output (zero
	// uses the defaults; the Stream face's stdout is the pipe and is not
	// captured, so StdoutLimit only bounds the buffered capture).
	StdoutLimit int
	StderrLimit int
	// CancelSafe declares the class's kill semantics (docs/lessons/
	// concurrency.md §3): true for read-only/idempotent commands whose kill
	// provably mutated nothing (a killed run answers a typed cancellation);
	// false for destructive commands (a killed run answers EXEC_UNCERTAIN —
	// side-effect extent unprovable, re-observe, never blind-retry).
	CancelSafe bool
	// StdinMax bounds the class's one-shot stdin face (RunWithStdin, stdin.go)
	// in bytes: 0 = the class does not accept stdin at all — a non-empty
	// secret is refused pre-spawn with EXEC_ARGV_REJECTED, the same typed
	// shape family as the argv whitelist (the class shape seals what may
	// reach the child, whatever the channel). A positive bound is capped at
	// maxStdinWrite (Linux PIPE_BUF): the secret write is a single short,
	// non-blocking pipe write — it can never stall against a child that does
	// not read, and can never be observed half-delivered mid-write.
	// naslo-f7k.3: this is smbpasswd's「秘密只走 stdin」支撑面, NOT a general
	// purpose pipe.
	StdinMax int
}

var (
	registryMu sync.Mutex
	registry   = map[string]*Class{}
	sealed     bool
	// timeoutOverrides 是装配预算覆盖(naslo-w3ed2):只拨时间,不拨类形状。
	// 与 registry 同锁访问,读路径合成生效值(见 effectiveLocked)。
	timeoutOverrides = map[string]time.Duration{}
)

// Register adds one command class. It is an init-time/装配-time call: the
// registry is a compile-time surface (docs: 编译期注册表). Register panics on
// a malformed spec, a duplicate name, or a registration after Seal — a
// configuration bug fails the first test run instead of drifting silently
// (the errs.Declare posture).
func Register(c Class) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if sealed {
		panic(fmt.Sprintf("executil: Register(%q) after the registry was sealed — command classes are compile-time", c.Name))
	}
	if c.Name == "" {
		panic("executil: Register: empty class name")
	}
	if _, dup := registry[c.Name]; dup {
		panic(fmt.Sprintf("executil: duplicate command class %q", c.Name))
	}
	if !filepath.IsAbs(c.Bin) {
		panic(fmt.Sprintf("executil: class %q: Bin must be an absolute path, got %q", c.Name, c.Bin))
	}
	if c.Args == nil {
		panic(fmt.Sprintf("executil: class %q: missing argv policy", c.Name))
	}
	if c.Timeout <= 0 {
		panic(fmt.Sprintf("executil: class %q: Timeout must be positive", c.Name))
	}
	if c.WaitDelay < 0 {
		panic(fmt.Sprintf("executil: class %q: negative WaitDelay", c.Name))
	}
	if c.StdoutLimit < 0 || c.StderrLimit < 0 {
		panic(fmt.Sprintf("executil: class %q: negative capture limit", c.Name))
	}
	if c.StdinMax < 0 || c.StdinMax > maxStdinWrite {
		panic(fmt.Sprintf("executil: class %q: StdinMax must be 0 (no stdin) or 1..%d (single-shot pipe write), got %d", c.Name, maxStdinWrite, c.StdinMax))
	}
	seen := map[string]bool{}
	for _, k := range c.EnvKeys {
		if !validEnvKey(k) {
			panic(fmt.Sprintf("executil: class %q: %q is not a valid env key", c.Name, k))
		}
		if k == "PATH" || k == "HOME" {
			panic(fmt.Sprintf("executil: class %q: %s is pinned (DefaultChildPATH/DefaultChildHOME) and not requestable; drop the EnvKeys entry", c.Name, k))
		}
		if seen[k] {
			panic(fmt.Sprintf("executil: class %q: duplicate EnvKeys entry %q", c.Name, k))
		}
		seen[k] = true
	}
	cls := c
	registry[c.Name] = &cls
}

// OverrideClassTimeout sets one registered class's effective wall-clock
// budget (naslo-w3ed2 的装配旋钮支撑面). This is the ONLY field an assembly
// may change after registration: the argv/env/capture/kill-semantics shapes
// stay frozen (they are the whitelist), while the time budget is a deployment
// fact (a large first backup legitimately outlives a hardcoded hour).
//
// 实现形状:覆盖值住注册表侧的独立 map,不改共享 Class 结构——Run/Start
// 的读取路径经 Lockup/lookupClass 在同一把锁下合成生效值,并发读写的
// data race 在结构上不存在(不用「装配期不会有并发」来赌)。
//
// Seal 语义边界(naslo-w3ed2 裁决):Seal 冻结的是「类集合与类形状」——不得
// 新增类、不得改 argv/env/capture/cancel-safety。时间预算不在该白名单面
// 内,它是部署事实(与 SetChildHOME 的「装配事实、后到者胜」同一裁决形
// 状):装配在同一进程内重复装配合法,后到装配的预算胜出。请求路径从不
// 调用本函数——运行时没有任何逐请求改预算的入口。
//
// 其余纪律不变:类必须已存在、值必须为正,违者是 typed 拒绝。
func OverrideClassTimeout(name string, timeout time.Duration) error {
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, ok := registry[name]; !ok {
		return errs.E(CodeClassUnregistered,
			fmt.Sprintf("executil: no command class named %q", name), "class", name)
	}
	if timeout <= 0 {
		return errs.E(CodeEnvRejected,
			fmt.Sprintf("executil: class %q timeout override must be positive, got %s", name, timeout), "class", name)
	}
	timeoutOverrides[name] = timeout
	return nil
}

// effectiveLocked returns the class with any assembly-set timeout override
// applied. Caller holds registryMu.
func effectiveLocked(c *Class) Class {
	out := *c
	if t, ok := timeoutOverrides[c.Name]; ok {
		out.Timeout = t
	}
	return out
}

// Seal freezes the registry (idempotent): after assembly, no class may be
// added. The first Run/Start seals automatically, so a process that forgets
// to call Seal still cannot register classes on the request path.
func Seal() {
	registryMu.Lock()
	defer registryMu.Unlock()
	sealed = true
}

// Lookup returns a registered class (read-only; it does NOT seal the
// registry — inspection after assembly stays possible).
func Lookup(name string) (Class, bool) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if c, ok := registry[name]; ok {
		return effectiveLocked(c), true
	}
	return Class{}, false
}

// lookupClass resolves and seals: the Run/Start path.
func lookupClass(name string) (*Class, error) {
	registryMu.Lock()
	defer registryMu.Unlock()
	sealed = true
	c, ok := registry[name]
	if !ok {
		return nil, errs.E(CodeClassUnregistered,
			fmt.Sprintf("executil: no command class named %q", name), "class", name)
	}
	effective := effectiveLocked(c)
	return &effective, nil
}

// argvRejected folds an argv policy refusal into the typed wire error.
func argvRejected(c *Class, perr error) error {
	return errs.E(CodeArgvRejected,
		fmt.Sprintf("executil: class %q argv rejected: %v", c.Name, perr),
		"class", c.Name)
}

// startFailed is the one "the child never existed" shape: a configuration
// fact (ENOENT/EACCES/pipe setup), provably zero subprocess side effects.
func startFailed(c *Class, err error) error {
	return errs.E(CodeStartFailed,
		fmt.Sprintf("executil: class %q: executable %q could not be started: %v", c.Name, c.Bin, err),
		"class", c.Name)
}

// DefaultChildPATH 是每个子进程 PATH 的钉定值：标准 FHS 系统目录集。
// 调用进程（nasd）的 PATH 不再进子进程——被妥协的 nasd 环境无法借
// PATH 把恶意同名二进制注入子进程及其内部再解析（如 restic sftp 后端
// 的 ssh、dpkg 维护脚本、compose 的凭据助手）。注册表钉死的可执行文件
// 都是绝对路径，本值只服务子进程内部的按名解析；仓库全部工具缺省安装
// 点（/sbin、/usr/sbin、/usr/bin、/bin，usrmerge 等价）都在集内。
// naslo-a6ah。
const DefaultChildPATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// DefaultChildHOME 是子进程 HOME 的钉定缺省值（可写暂存目录；生产由
// nasd 装配经 SetChildHOME 注入 DataDir 派生的真值）。HOME 整键剔除的
// 方案被实机否决（纪律 9）：restic 打不开缓存目录时硬退出
// "unable to open cache: unable to locate cache directory: neither
// $XDG_CACHE_HOME nor $HOME are defined"（2026-10-19 本机 restic 0.19.1
// 实测，restic.catconfig exit 1）。钉定值本身也要可写才成立——同一实机
// 竖切证明写死产品状态目录常量在开发宿主不可满足（mkdir /var/lib/naslo:
// permission denied）；缓存根是装配事实不是执行器常量，故 nasd 装配以
// DataDir 经 SetChildHOME 注入（组合根面；同进程重复装配合法，后到者
// 胜——装配竖切多装配序实机钉死）。缺省取字面 "/tmp" 而非
// os.TempDir()：TMPDIR 是调用方环境变量，经它取缺省等于把 HOME 的决定
// 权还给要防的那个环境。被妥协的 nasd 无法经环境摆布子进程 HOME；
// XDG_CACHE_HOME 不在任何类白名单，无从注入。naslo-a6ah。
const DefaultChildHOME = "/tmp"

// pinnedHome 是当前进程子进程 HOME 的钉定值；SetChildHOME 在 Seal 前
// 一次性改写，之后恒定。
var pinnedHome = DefaultChildHOME

// SetChildHOME 以装配事实改写子进程 HOME 的钉定值（naslo-a6ah）：组合根
// 面（与 Register 的 init/装配姿态同类），必须是绝对路径（相对 = 配置
// bug，panic）。不设 Seal 闸：同进程重复装配（装配竖切测试逐字实证）是
// 合法序列，后到者胜；请求路径（Run/Start）从不调用本函数——子进程环境
// 不存在逐请求改写面。
func SetChildHOME(dir string) {
	if !filepath.IsAbs(dir) {
		panic(fmt.Sprintf("executil: SetChildHOME: %q is not an absolute path", dir))
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	pinnedHome = filepath.Clean(dir)
}

// ChildHOME 返回当前钉定的子进程 HOME（诊断/测试素材）。
func ChildHOME() string {
	registryMu.Lock()
	defer registryMu.Unlock()
	return pinnedHome
}

// buildEnv renders the child's MINIMAL EXPLICIT environment (旧仓 NX-0355
// posture): PATH/HOME pinned to the controlled constants (naslo-a6ah — the
// calling process's PATH/HOME no longer reach the child; HOME is the
// assembly-injected pinned value, never inherited), plus the request's
// values for the class's whitelisted keys only. The child never inherits
// anything else — locale, proxy, credential, shell and canary variables stay
// out of the certified subprocess.
func (c *Class) buildEnv(request []string) ([]string, error) {
	registryMu.Lock()
	home := pinnedHome
	registryMu.Unlock()
	allowed := map[string]bool{}
	for _, k := range c.EnvKeys {
		allowed[k] = true
	}
	env := []string{
		"PATH=" + DefaultChildPATH,
		"HOME=" + home,
	}
	seen := map[string]bool{}
	for i, kv := range request {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			// 拒绝词不回显条目内容:无 "=" 的畸形项整条都可能是秘密材料
			// (本通道承载 RESTIC_PASSWORD/AWS_* 凭据,§8.1 凭据永不进
			// 错误串),键形态正常时才允许回显键名。
			return nil, errs.E(CodeEnvRejected,
				fmt.Sprintf("executil: class %q: env entry #%d is not KEY=VALUE", c.Name, i),
				"class", c.Name)
		}
		if !allowed[k] {
			return nil, errs.E(CodeEnvRejected,
				fmt.Sprintf("executil: class %q: env key %q is not whitelisted", c.Name, k),
				"class", c.Name, "key", k)
		}
		if seen[k] {
			return nil, errs.E(CodeEnvRejected,
				fmt.Sprintf("executil: class %q: duplicate env key %q", c.Name, k),
				"class", c.Name, "key", k)
		}
		seen[k] = true
		env = append(env, kv)
	}
	return env, nil
}

// validEnvKey is the POSIX env-name shape: letters, digits and underscores,
// not starting with a digit.
func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		ch := k[i]
		ok := ch == '_' ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= 'a' && ch <= 'z') ||
			(i > 0 && ch >= '0' && ch <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// Accessors applying the documented defaults (registered specs are frozen;
// these never mutate the class).

func (c *Class) timeout() time.Duration { return c.Timeout }

func (c *Class) waitDelay() time.Duration {
	if c.WaitDelay == 0 {
		return DefaultWaitDelay
	}
	return c.WaitDelay
}

func (c *Class) stdoutLimit() int {
	if c.StdoutLimit == 0 {
		return DefaultStdoutLimit
	}
	return c.StdoutLimit
}

func (c *Class) stderrLimit() int {
	if c.StderrLimit == 0 {
		return DefaultStderrLimit
	}
	return c.StderrLimit
}
