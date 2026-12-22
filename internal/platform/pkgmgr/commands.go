package pkgmgr

// PackageManager 的命令面(票 naslo-uty.5;docs/architecture.md §13):全部
// 子进程交互注册为 executil 编译期命令类——argv 白名单钉死参数形态,白名单
// 外在 spawn 之前 typed 拒绝(EXEC_ARGV_REJECTED),注册姿势与 smb/container
// 先例同规。类名形如 pkg.<family>.<verb>;请求只携带类名,永不携带二进制
// 路径。
//
// 工具在装配期解析为绝对路径(DefaultBins);缺工具 → 该类不注册 → 调用
// 得到 typed EXEC_CLASS_UNREGISTERED(不是运行时 PATH 劫持面)。四家的
// query 二进制不必同 probe/install:apt 的包状态查询是 dpkg-query,zypper
// 的是 rpm——各工具的选项面不一致,逐工具钉死(lessons:后端行为差异实机
// 钉死,不凭文档想象)。
//
// cancel-safety 分两族:probe/query 是纯只读探测(杀进程无副作用可证缺失),
// CancelSafe=true——被杀回答 typed cancellation;install 是"效果发出型",
// 杀掉命令进程时系统包状态是否已变不可证明 → CancelSafe=false,被杀一律
// EXEC_UNCERTAIN,上层只重观察、永不盲重试(lessons/concurrency.md §3;
// 安装的事后裁决由 flow.go 的写后重读承担,绝不靠 exit 0 定案)。
//
// 非交互形态逐家钉死(真实 CLI 的形状,竖切腿在真机验证):
//
//	apt-get  install -y <pkgs…>          (+ DEBIAN_FRONTEND=noninteractive env)
//	dnf      install -y <pkgs…>
//	pacman   -S --noconfirm <pkgs…>
//	zypper   --non-interactive install --auto-agree-with-licenses <pkgs…>

import (
	"fmt"
	"time"

	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	ClassAptProbe      = "pkg.apt.probe"
	ClassAptQuery      = "pkg.apt.query"
	ClassAptInstall    = "pkg.apt.install"
	ClassDnfProbe      = "pkg.dnf.probe"
	ClassDnfQuery      = "pkg.dnf.query"
	ClassDnfInstall    = "pkg.dnf.install"
	ClassPacmanProbe   = "pkg.pacman.probe"
	ClassPacmanQuery   = "pkg.pacman.query"
	ClassPacmanInstall = "pkg.pacman.install"
	ClassZypProbe      = "pkg.zypper.probe"
	ClassZypQuery      = "pkg.zypper.query"
	ClassZypInstall    = "pkg.zypper.install"
)

// envDebianFrontend is the ONE env key the apt install class may receive
// (executil's minimal explicit environment): non-interactive apt is a
// frontend contract, not an argv one.
const envDebianFrontend = "DEBIAN_FRONTEND"

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	// probeTimeout covers a cold `--version` (all four are local, fast).
	probeTimeout = 15 * time.Second
	// queryTimeout covers dnf's cold-start metadata init (the slowest of
	// the four query faces; the others finish in milliseconds).
	queryTimeout = 60 * time.Second
	// installTimeout covers a full dependency-tree transaction (the heaviest
	// legal leg: dist-upgrade-scale installs). The class is NOT cancel-safe:
	// a kill here answers EXEC_UNCERTAIN, never a fabricated outcome.
	installTimeout = 15 * time.Minute
	// installMaxPkgs bounds one install leg's package count: a dependency
	// declaration beyond 64 names is a caller bug, not an install request.
	installMaxPkgs = 64
)

// dpkgQueryFormat is the apt query's pinned -f= format: `<Status> <Version>`
// → e.g. "install ok installed 7:6.0-7". The Status triple (want/eflag/
// status) is dpkg's own vocabulary; parse.go reads it, the class only pins
// the shape.
const dpkgQueryFormat = "${Status} ${Version}"

// --- argv builders (构造与 policy 互钉) -----------------------------------

// ProbeArgs builds the pinned version-probe argv: exactly ["--version"] for
// every family (the one invocation all four CLIs share verbatim).
func ProbeArgs(f Family) ([]string, error) {
	if !validFamily(f) {
		return nil, fmt.Errorf("unknown package-manager family %q", f)
	}
	return []string{"--version"}, nil
}

// QueryArgs builds the pinned is-installed argv for one family and one
// validated package name.
func QueryArgs(f Family, name string) ([]string, error) {
	if err := ValidatePackageName(name); err != nil {
		return nil, err
	}
	switch f {
	case Apt:
		// dpkg-query -W -f='${Status} ${Version}' <name>
		return []string{"-W", "-f=" + dpkgQueryFormat, name}, nil
	case Dnf:
		// dnf list installed <name>
		return []string{"list", "installed", name}, nil
	case Pacman:
		// pacman -Q <name>
		return []string{"-Q", name}, nil
	case Zypper:
		// rpm -q <name>
		return []string{"-q", name}, nil
	default:
		return nil, fmt.Errorf("unknown package-manager family %q", f)
	}
}

// InstallArgs builds the pinned non-interactive install argv: the family's
// fixed prefix followed by 1..installMaxPkgs validated names.
func InstallArgs(f Family, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("an install leg needs at least one package name")
	}
	if len(names) > installMaxPkgs {
		return nil, fmt.Errorf("an install leg carries at most %d packages, got %d", installMaxPkgs, len(names))
	}
	for _, n := range names {
		if err := ValidatePackageName(n); err != nil {
			return nil, err
		}
	}
	var argv []string
	switch f {
	case Apt:
		argv = []string{"install", "-y"}
	case Dnf:
		argv = []string{"install", "-y"}
	case Pacman:
		argv = []string{"-S", "--noconfirm"}
	case Zypper:
		// zypper global non-interactive flag, then the install verb with
		// automatic license acceptance.
		argv = []string{"--non-interactive", "install", "--auto-agree-with-licenses"}
	default:
		return nil, fmt.Errorf("unknown package-manager family %q", f)
	}
	return append(argv, names...), nil
}

// --- argv policies (白名单;纯校验,spawn 前可判定) --------------------------

func probeArgsPolicy(f Family) executil.ArgvPolicy {
	return executil.ExactArgs("--version")
}

func nameSlot(what, name string) error {
	if err := ValidatePackageName(name); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func queryArgsPolicy(f Family, args []string) error {
	argv, err := QueryArgs(f, "probe-name")
	if err != nil {
		return err // unreachable: "probe-name" is a valid name
	}
	if len(args) != len(argv) {
		return fmt.Errorf("argv must be %q, got %q", argv, args)
	}
	for i := range argv {
		if argv[i] == "probe-name" {
			return nameSlot("package name", args[i])
		}
		if args[i] != argv[i] {
			return fmt.Errorf("argv must be %q, got %q", argv, args)
		}
	}
	return nil
}

func installArgsPolicy(f Family, args []string) error {
	// The prefix is class-constant; the tail is 1..installMaxPkgs names.
	var prefix []string
	switch f {
	case Apt, Dnf:
		prefix = []string{"install", "-y"}
	case Pacman:
		prefix = []string{"-S", "--noconfirm"}
	case Zypper:
		prefix = []string{"--non-interactive", "install", "--auto-agree-with-licenses"}
	default:
		return fmt.Errorf("unknown package-manager family %q", f)
	}
	if len(args) <= len(prefix) {
		return fmt.Errorf("an install leg needs at least one package name, got %q", args)
	}
	if len(args) > len(prefix)+installMaxPkgs {
		return fmt.Errorf("an install leg carries at most %d packages, got %d", installMaxPkgs, len(args)-len(prefix))
	}
	for i, want := range prefix {
		if args[i] != want {
			return fmt.Errorf("argv must start with the pinned prefix %q, got %q", prefix, args)
		}
	}
	for _, n := range args[len(prefix):] {
		if err := ValidatePackageName(n); err != nil {
			return err
		}
	}
	return nil
}

// --- 注册 -----------------------------------------------------------------

// classSpecs returns the twelve command classes pinned to bins. Empty bin =
// the tool is absent on this host and the class does not register (the probe
// then reports the family honestly unavailable, never fabricated).
func classSpecs(b Bins) []executil.Class {
	cls := []executil.Class{}
	add := func(name, bin string, args executil.ArgvPolicy, timeout time.Duration, cancelSafe bool, envKeys ...string) {
		if bin == "" {
			return
		}
		cls = append(cls, executil.Class{
			Name: name, Bin: bin, Args: args,
			Timeout: timeout, CancelSafe: cancelSafe, EnvKeys: envKeys,
		})
	}

	add(ClassAptProbe, b.AptGet, probeArgsPolicy(Apt), probeTimeout, true)
	add(ClassAptQuery, b.DpkgQuery, func(a []string) error { return queryArgsPolicy(Apt, a) }, queryTimeout, true)
	add(ClassAptInstall, b.AptGet, func(a []string) error { return installArgsPolicy(Apt, a) }, installTimeout, false, envDebianFrontend)

	add(ClassDnfProbe, b.Dnf, probeArgsPolicy(Dnf), probeTimeout, true)
	add(ClassDnfQuery, b.Dnf, func(a []string) error { return queryArgsPolicy(Dnf, a) }, queryTimeout, true)
	add(ClassDnfInstall, b.Dnf, func(a []string) error { return installArgsPolicy(Dnf, a) }, installTimeout, false)

	add(ClassPacmanProbe, b.Pacman, probeArgsPolicy(Pacman), probeTimeout, true)
	add(ClassPacmanQuery, b.Pacman, func(a []string) error { return queryArgsPolicy(Pacman, a) }, queryTimeout, true)
	add(ClassPacmanInstall, b.Pacman, func(a []string) error { return installArgsPolicy(Pacman, a) }, installTimeout, false)

	add(ClassZypProbe, b.Zypper, probeArgsPolicy(Zypper), probeTimeout, true)
	add(ClassZypQuery, b.Rpm, func(a []string) error { return queryArgsPolicy(Zypper, a) }, queryTimeout, true)
	add(ClassZypInstall, b.Zypper, func(a []string) error { return installArgsPolicy(Zypper, a) }, installTimeout, false)
	return cls
}

// probeClass / queryClass / installClass map a family to its registry keys.
func probeClass(f Family) string   { return "pkg." + string(f) + ".probe" }
func queryClass(f Family) string   { return "pkg." + string(f) + ".query" }
func installClass(f Family) string { return "pkg." + string(f) + ".install" }

// RegisterClasses registers the package-manager command classes for one
// resolved Bins set into the executil compile-time registry. Idempotent by
// class name (a re-register is a no-op), so the init() posture and an
// assembly-side explicit registration coexist (smb/container 同规). Callers
// must run before executil.Seal. Returns the registered class names.
func RegisterClasses(b Bins) []string {
	var registered []string
	for _, c := range classSpecs(b) {
		if _, ok := executil.Lookup(c.Name); ok {
			continue
		}
		executil.Register(c)
		registered = append(registered, c.Name)
	}
	return registered
}

// init registers the classes at import time from PATH resolution (the
// compile-time-registry posture); an unresolved tool registers nothing — the
// family is then simply unavailable and the probe reports it honestly.
func init() {
	RegisterClasses(DefaultBins())
}

// CheckClassShape is the assembly-time self-check: every registered class's
// builder output passes its own argv whitelist (builder/policy dual-pin,
// keeps 构造 and 白名单 from drifting). A violation is a programmer bug and
// panics. Unregistered classes (binary absent) are skipped — the shape check
// covers only the classes that exist (smb 同规).
func CheckClassShape(b Bins) {
	probe := []string{"--version"}
	cases := map[string][]string{
		ClassAptProbe:      probe,
		ClassAptQuery:      {"-W", "-f=" + dpkgQueryFormat, "libc6"},
		ClassAptInstall:    {"install", "-y", "libc6", "libssl3"},
		ClassDnfProbe:      probe,
		ClassDnfQuery:      {"list", "installed", "glibc"},
		ClassDnfInstall:    {"install", "-y", "glibc", "ffmpeg"},
		ClassPacmanProbe:   probe,
		ClassPacmanQuery:   {"-Q", "glibc"},
		ClassPacmanInstall: {"-S", "--noconfirm", "glibc", "ffmpeg"},
		ClassZypProbe:      probe,
		ClassZypQuery:      {"-q", "glibc"},
		ClassZypInstall:    {"--non-interactive", "install", "--auto-agree-with-licenses", "glibc", "ffmpeg"},
	}
	for name, argv := range cases {
		c, ok := executil.Lookup(name)
		if !ok {
			continue // binary absent on this host
		}
		if err := c.Args(argv); err != nil {
			panic(fmt.Sprintf("pkgmgr: builder output for class %q fails its own argv policy: %v", name, err))
		}
	}
	// The negative end of the dual-pin: a flag-shaped or empty name is
	// refused by EVERY registered install class (the whitelist takes the
	// conservative intersection of the four families' alphabets).
	for _, bad := range []string{"-y", "", "pkg with space"} {
		for _, f := range familyOrder {
			argv, err := InstallArgs(f, []string{"glibc", bad})
			if err == nil {
				panic(fmt.Sprintf("pkgmgr: InstallArgs(%s) accepted invalid name %q", f, bad))
			}
			if argv != nil {
				panic(fmt.Sprintf("pkgmgr: InstallArgs(%s) returned argv alongside an error", f))
			}
		}
	}
}
