package smb

// SMB Provider 的命令面(naslo-f7k.2 观察;naslo-f7k.3 控制与账号,
// docs/architecture.md §5.2):全部子进程交互注册为 executil 编译期命令
// 类——argv 白名单钉死参数形态,白名单外在 spawn 之前 typed 拒绝
// (EXEC_ARGV_REJECTED),注册姿势与 restic/system 同规(privilege.md §1)。
//
// 工具在装配期解析为绝对路径;缺工具 → 该类不注册 → 调用得到 typed
// EXEC_CLASS_UNREGISTERED(不是运行时 PATH 劫持面)。
//
// cancel-safety 分两族:ping/testparm 是纯只读探测(杀进程不留下可观察
// 副作用),标 CancelSafe——被杀回答 typed cancellation;控制与账号类
// (reload/shutdown/daemon/passwd/useradd)是"效果发出型",杀掉命令进程
// 时效果是否发生不可证明 → CancelSafe=false,被杀一律 EXEC_UNCERTAIN,
// 上层只重观察、永不盲重试(lessons/config-mutation.md §4,SH-19)。
//
// testparm 的边界必须写清楚:它只验证配置文件语法(§5.2 与
// lessons/config-mutation.md §1),不读取 smbd 内存中的加载状态——"配置
// 可解析"与"服务可用"是不同证据,本包用三级证据链分别表达
// (observer.go),任何一级不得冒充另一级。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	// ClassPing is the L1 network-reachability probe (ICMP echo).
	ClassPing = "smb.ping"
	// ClassTestparm is the L2 config-parseability probe (testparm -s -v).
	ClassTestparm = "smb.testparm"

	// --- naslo-f7k.3:服务控制与账号供给类 -------------------------------
	// 共同姿势:绝对路径 LookPath(缺工具 → 类不注册 → typed
	// EXEC_CLASS_UNREGISTERED)、argv 白名单 + builder/policy 互钉
	// (CheckClassShape)、不 Declare 任何新 errs code。
	//
	// cancel-safety 对照:ping/testparm 是纯只读探测,杀进程无副作用可证
	// 缺失 → CancelSafe=true;以下五个类全部是"效果发出型"(消息投递/
	// 服务启动/passdb 与 /etc/passwd 写),杀掉命令进程时效果是否发生不可
	// 证明 → CancelSafe=false,被杀一律 EXEC_UNCERTAIN,上层只重观察、
	// 永不盲重试(lessons/config-mutation.md §4;SH-19)。

	// ClassReload asks the smbd instance(s) of one config's message bus to
	// re-read their configuration (smbcontrol smbd reload-config
	// --configfile=<path>)。D-42(lessons/config-mutation.md §7):smbcontrol
	// 需要 --configfile= 长选项才能定位该配置的 lock directory/消息总线,
	// 与其他工具的选项面不一致——quirk 由 argv policy + 竖切测试钉死。
	// 实例身份=配置:一个管理配置一个实例,"smbd" 目的地只达该配置总线
	// 上的 smbd(pid 发现机制不进本票)。
	ClassReload = "smb.control.reload"
	// ClassShutdown asks the same bus's smbd instance(s) to terminate
	// (smbcontrol smbd shutdown --configfile=<path>)。优雅停止;完成证明
	// = 端口重观察(HOST-010),不是 exit 0。
	ClassShutdown = "smb.control.shutdown"
	// ClassDaemon starts an smbd instance on one config (smbd -D
	// --configfile=<path> -l <logbase>)。宿主形态的进程钉;容器形态留给
	// 未来组合(architecture.md §5.2:宿主/容器实例由用户选择,QNA A8)。
	ClassDaemon = "smb.control.daemon"
	// ClassPasswdSet writes one account's passdb credential
	// (smbpasswd -c <path> [-a] -s <username>;密码经 stdin 一次性灌入,
	// RunWithStdin)。D-42:smbpasswd 只认 -c,绝不认 --configfile=
	// (Samba 4.22+ 拒绝长选项,4.25 实测同样拒绝);-s = 静默读 stdin
	// (两行 batch:pw\npw\n)。
	ClassPasswdSet = "smb.passwd.set"
	// ClassPasswdList observes the account names actually present in one
	// instance's passdb. It is read-only and is required to settle an earlier
	// interrupted write before any retry.
	ClassPasswdList = "smb.passwd.list"
	// ClassUserAdd creates the restricted-form OS account (useradd --system
	// --no-create-home --shell /usr/sbin/nologin <name>;adapters-a.md:76
	// 裁决逐字):系统账号形态、无家目录、nologin——SMB 账号永远不能
	// 登录 shell。
	ClassUserAdd = "smb.user.add"
	// ClassGroupAdd creates the dedicated primary group for one PROTOCOL
	// account. The numeric GID is durable and is never inferred from a name.
	ClassGroupAdd = "smb.group.add"

	// --- naslo-hm4.5:会话枚举与撤权终止类(sessions.go;cancel-safety
	// 对照与证据边界见其文件头) --------------------------------------

	// ClassStatus enumerates the instance's client connections
	// (smbstatus --json --configfile=<path>)。纯只读探测(杀进程无副作用
	// 可证缺失)→ CancelSafe=true。
	ClassStatus = "smb.status"
	// ClassCloseShare asks the same bus's smbd instance(s) to disconnect
	// every client tree connection on one share (smbcontrol smbd
	// close-share <share> --configfile=<path>)。效果发出型(强断客户端
	// 连接)→ CancelSafe=false,被杀一律 EXEC_UNCERTAIN(SH-19)。
	ClassCloseShare = "smb.session.close-share"

	// --- SMB 运行时验证类(probe.go) --------------------------------------

	// ClassClientEnum enumerates an instance's share inventory over the
	// real protocol (smbclient -L <addr> -p <port> --configfile=<path> -g
	// -U <user>;密码经 stdin 一次交付,绝不进 argv)。实例面共享清单
	// (probe.go probeShares)。
	ClassClientEnum = "smb.client.enum"
	// ClassClientList tree-connects one share and lists it
	// (smbclient //<addr>/<share> -p <port> --configfile=<path> -c ls -U
	// <user>;密码同上经 stdin)。只读树连接诊断。
	ClassClientList = "smb.client.list"
	// ClassClientRW uploads and downloads a uniquely named diagnostic file,
	// then deletes it. It is not cancel-safe because a killed client can leave
	// a remote file behind.
	ClassClientRW = "smb.client.read-write"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	// pingTimeout 覆盖 -c 1 -W 3 的最坏往返加调度余量。
	pingTimeout = 10 * time.Second
	// testparmTimeout 覆盖完整 smb.conf 解析;30s 宽裕且远小于任何
	// systemd 单元超时。
	testparmTimeout = 30 * time.Second
	// reload/shutdown 是消息投递(smbcontrol 发 datagram 即返回);15s
	// 覆盖总线路径与慢锁,远超正常耗时。
	reloadTimeout   = 15 * time.Second
	shutdownTimeout = 15 * time.Second
	// daemonTimeout 覆盖 smbd -D 的配置解析+fork;-D 父进程正常亚秒退出。
	daemonTimeout = 30 * time.Second
	// passwdTimeout 覆盖 passdb.tdb 首建与写盘(冷启动可到秒级)。
	passwdTimeout = 60 * time.Second
	// useraddTimeout 覆盖 /etc/{passwd,shadow} 锁定写。
	useraddTimeout = 30 * time.Second
	// statusTimeout 覆盖 smbstatus 全表读取(会话/树连接/锁;30s 宽裕)。
	statusTimeout = 30 * time.Second
	// closeShareTimeout 与 reload/shutdown 同预算:消息投递(smbcontrol
	// 发 datagram 即返回)。
	closeShareTimeout = 15 * time.Second
	// clientTimeout 覆盖一次真实协议连接+操作(协商/认证/列举或传输,含
	// SMB3 加密握手;30s 宽裕,与 status 同级)。
	clientTimeout = 30 * time.Second
)

// passwordMaxBytes 是账号密码的输入上限(输入形状,不是 Samba 的能力上限):
// smb.passwd.set 的 stdin 载荷 = 2×(密码+换行),注册期 StdinMax 由它推导。
const passwordMaxBytes = 1024

// passwdStdinMax 是 smb.passwd.set 类的一次性 stdin 预算:batch 模式读两行,
// 每行 = 密码 + '\n'。
const passwdStdinMax = 2 * (passwordMaxBytes + 1)

// Tools 是命令类绑定的绝对路径集(装配期由 cmd/nasd 解析注入;空字段
// = 该工具缺席,对应命令类不注册)。默认解析入口是 DefaultTools。
type Tools struct {
	Ping       string
	Testparm   string
	Smbcontrol string
	Smbpasswd  string
	Pdbedit    string
	Useradd    string
	Groupadd   string
	Smbd       string
	// Smbstatus 是会话枚举工具(naslo-hm4.5;缺它证明腿缺席——close-share
	// 仍可交付,回执如实 unknown,sessions.go)。
	Smbstatus string
	// Smbclient 是真协议客户端工具(SMB 运行时验证;缺它可选 L4 访问
	// 诊断不可用,不影响无凭据 L1-L3 服务结论)。
	Smbclient string
}

// DefaultTools 用 exec.LookPath 解析全部工具到绝对路径。找不到的工具
// 留空(不是错误):缺 testparm 的宿主上 L2/L3 证据如实 Unknown;缺
// smbcontrol/smbd 的宿主上控制动词 typed 拒绝(EXEC_CLASS_UNREGISTERED),
// 观察能力照常。sbin 族工具先走 PATH,再回落到发行版标准安装点
// (lookSbin)。
func DefaultTools() Tools {
	var t Tools
	t.Ping, _ = exec.LookPath("ping")
	t.Testparm, _ = exec.LookPath("testparm")
	t.Smbcontrol = lookSbin("smbcontrol")
	t.Smbpasswd = lookSbin("smbpasswd")
	t.Pdbedit = lookSbin("pdbedit")
	t.Useradd = lookSbin("useradd")
	t.Groupadd = lookSbin("groupadd")
	t.Smbd = lookSbin("smbd")
	t.Smbstatus = lookSbin("smbstatus")
	t.Smbclient = lookSbin("smbclient")
	return t
}

// lookSbin resolves the sbin-family tools: PATH first, then the fixed
// /usr/sbin and /sbin candidates. Those directories are routinely absent
// from a non-root PATH while the binaries sit at the packaging-standard
// locations; the fallback accepts only an existing, executable regular file
// and still pins the resolved ABSOLUTE path (never a runtime PATH-search
// face).
func lookSbin(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{"/usr/sbin", "/sbin"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// RegisterClasses 登记本 Provider 的全部命令类:Bin 必须绝对路径(executil
// 注册期钉死),空路径的工具跳过(该类不注册)。返回实际注册的类名(装配
// 日志素材)。重复注册/Seal 后注册由 executil panic——配置 bug 在第一次
// 测试运行炸掉,不静默漂移。按类名幂等(与 restic 同规),init 注册与装配
// 侧显式注册共存。同一类、同一 bin 重复登记幂等；同类换 bin 是装配
// 冲突，panic 拒绝静默沿用旧绑定。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args executil.ArgvPolicy, timeout time.Duration, cancelSafe bool, stdinMax int) {
		if bin == "" {
			return
		}
		if existing, ok := executil.Lookup(name); ok {
			if existing.Bin != bin {
				panic(fmt.Sprintf("smb: class %q is already registered for binary %q; refusing to keep it silently under %q",
					name, existing.Bin, bin))
			}
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        bin,
			Args:       args,
			Timeout:    timeout,
			CancelSafe: cancelSafe,
			StdinMax:   stdinMax,
		})
		registered = append(registered, name)
	}
	reg(ClassPing, t.Ping, pingArgsPolicy, pingTimeout, true, 0)
	reg(ClassTestparm, t.Testparm, testparmArgsPolicy, testparmTimeout, true, 0)
	reg(ClassReload, t.Smbcontrol, reloadArgsPolicy, reloadTimeout, false, 0)
	reg(ClassShutdown, t.Smbcontrol, shutdownArgsPolicy, shutdownTimeout, false, 0)
	reg(ClassDaemon, t.Smbd, daemonArgsPolicy, daemonTimeout, false, 0)
	reg(ClassPasswdSet, t.Smbpasswd, passwdSetArgsPolicy, passwdTimeout, false, passwdStdinMax)
	reg(ClassPasswdList, t.Pdbedit, passwdListArgsPolicy, statusTimeout, true, 0)
	reg(ClassUserAdd, t.Useradd, useraddArgsPolicy, useraddTimeout, false, 0)
	reg(ClassGroupAdd, t.Groupadd, groupaddArgsPolicy, useraddTimeout, false, 0)
	reg(ClassStatus, t.Smbstatus, statusArgsPolicy, statusTimeout, true, 0)
	reg(ClassCloseShare, t.Smbcontrol, closeShareArgsPolicy, closeShareTimeout, false, 0)
	reg(ClassClientEnum, t.Smbclient, clientEnumArgsPolicy, clientTimeout, true, passwordMaxBytes+1)
	reg(ClassClientList, t.Smbclient, clientListArgsPolicy, clientTimeout, true, passwordMaxBytes+1)
	reg(ClassClientRW, t.Smbclient, clientRWArgsPolicy, clientTimeout, false, passwordMaxBytes+1)
	return registered
}

// init 在导入期按 PATH 解析注册三个验证类(编译期注册表姿势);解析不到
// 的类不注册,调用得到注册表发出的 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}

// --- argv 形状(注册表钉死 + builder 互钉) -----------------------------

// pingAddressPattern is the probe-target alphabet: IPv4/IPv6 literals and
// RFC-1123 hostnames (letters, digits, dots, hyphens; colons for v6,
// including leading "::" shorthand). It refuses whitespace, NUL, shell
// metacharacters, slashes (CIDR/prefix shapes), flag-shaped leading '-',
// and bracket forms — everything a value would need to become a
// different argument.
var pingAddressPattern = regexp.MustCompile(`^[A-Za-z0-9:][A-Za-z0-9._:-]*$`)

// ValidatePingAddress is the pure shape check shared by the argv policy
// and the domain pre-check (no filesystem, no environment — ArgvPolicy
// contract, privilege.md §1).
func ValidatePingAddress(address string) error {
	switch {
	case address == "":
		return fmt.Errorf("ping address must not be empty")
	case len(address) > 253:
		return fmt.Errorf("ping address exceeds 253 bytes")
	case strings.HasPrefix(address, "-"):
		return fmt.Errorf("ping address %q is flag-shaped", address)
	case strings.ContainsRune(address, 0):
		return fmt.Errorf("ping address must not contain NUL")
	case !pingAddressPattern.MatchString(address):
		return fmt.Errorf("ping address %q is not an IP literal or hostname", address)
	}
	return nil
}

// PingArgs builds the pinned L1 argv: exactly -c 1 -W 3 <address>.
func PingArgs(address string) []string {
	return []string{"-c", "1", "-W", "3", address}
}

// pingArgsPolicy is the smb.ping argv whitelist.
func pingArgsPolicy(args []string) error {
	if len(args) != 5 || args[0] != "-c" || args[1] != "1" || args[2] != "-W" || args[3] != "3" {
		return fmt.Errorf("argv must be [-c 1 -W 3 ADDRESS], got %q", args)
	}
	return ValidatePingAddress(args[4])
}

// configPathArg validates a smb.conf path slot: absolute (no PATH-style
// relative config resolution), non-empty, no NUL, no leading '-', ≤4096
// bytes. Spaces are legal path bytes and stay one argv element.
func configPathArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("config path must be a non-empty absolute path")
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("config path %q is flag-shaped", v)
	case strings.ContainsRune(v, 0):
		return fmt.Errorf("config path must not contain NUL")
	case len(v) > 4096:
		return fmt.Errorf("config path exceeds the 4096-byte path budget")
	case !strings.HasPrefix(v, "/"):
		return fmt.Errorf("config path must be an absolute path, got %q", v)
	}
	return nil
}

// TestparmArgs builds the pinned L2 argv: exactly -s -v <config>.
// -s suppresses the default-value dump, -v requests the full parameter
// listing; both flags are constants of the class shape.
func TestparmArgs(configPath string) []string {
	return []string{"-s", "-v", configPath}
}

// testparmArgsPolicy is the smb.testparm argv whitelist.
func testparmArgsPolicy(args []string) error {
	if len(args) != 3 || args[0] != "-s" || args[1] != "-v" {
		return fmt.Errorf("argv must be [-s -v CONFIG], got %q", args)
	}
	return configPathArg(args[2])
}

// --- f7k.3:控制与账号类的 argv 形状 --------------------------------------

// smbcontrol 目的地与消息词表(注册期钉死;目的地 "smbd" = 该配置消息总线
// 上的全部 smbd 实例,实例身份由 --configfile= 指向的配置划界)。
const (
	smbcontrolDest = "smbd"
	msgReloadCfg   = "reload-config"
	msgShutdown    = "shutdown"
	// msgCloseShare 断开一个 share 上的全部客户端树连接(naslo-hm4.5,
	// sessions.go;Samba 4.25 man page MESSAGE-TYPES 逐字;实测对不存在
	// share 也 rc=0——沉默投递,ACK 不是证据)。
	msgCloseShare = "close-share"
)

// SmbcontrolReloadArgs builds the pinned reload argv: exactly
// [smbd reload-config --configfile=<path>] — the D-42 form (the long option
// with '=' is how smbcontrol finds this config's message bus).
func SmbcontrolReloadArgs(configPath string) []string {
	return []string{smbcontrolDest, msgReloadCfg, "--configfile=" + configPath}
}

// SmbcontrolShutdownArgs builds the pinned shutdown argv: exactly
// [smbd shutdown --configfile=<path>].
func SmbcontrolShutdownArgs(configPath string) []string {
	return []string{smbcontrolDest, msgShutdown, "--configfile=" + configPath}
}

// smbcontrolArgsPolicy is the whitelist both smbcontrol classes share; the
// message type is the class's own constant.
func smbcontrolArgsPolicy(args []string, msg string) error {
	if len(args) != 3 {
		return fmt.Errorf("argv must be [%s %s --configfile=CONFIG], got %q", smbcontrolDest, msg, args)
	}
	if args[0] != smbcontrolDest {
		return fmt.Errorf("destination must be %q (the config's own message bus), got %q", smbcontrolDest, args[0])
	}
	if args[1] != msg {
		return fmt.Errorf("message must be %q, got %q", msg, args[1])
	}
	const flag = "--configfile="
	if !strings.HasPrefix(args[2], flag) {
		// D-42 钉死:smbcontrol 面向一个配置的总线投递,没有配置就没有
		// 总线;短选项 -s 虽被工具接受,本类只认 lesson 记载的
		// --configfile= 形态(同族工具选项面不一致,逐工具钉死)。
		return fmt.Errorf("argv must carry %s<path>, got %q", flag, args[2])
	}
	return configPathArg(strings.TrimPrefix(args[2], flag))
}

func reloadArgsPolicy(args []string) error { return smbcontrolArgsPolicy(args, msgReloadCfg) }

func shutdownArgsPolicy(args []string) error { return smbcontrolArgsPolicy(args, msgShutdown) }

// SmbdStartArgs builds the pinned daemon argv: exactly
// [-D --configfile=<path> -l <logbase>]。-D = daemonize(默认也是 -D,显式
// 钉出);--configfile = 实例配置;-l LOGFILEBASE = 配置解析前的日志落点
// (缺它 smbd 会去碰发行版默认日志目录——adapters-a.md:79 隔离纪律)。
func SmbdStartArgs(configPath, logBase string) []string {
	return []string{"-D", "--configfile=" + configPath, "-l", logBase}
}

func daemonArgsPolicy(args []string) error {
	if len(args) != 4 || args[0] != "-D" || args[2] != "-l" {
		return fmt.Errorf("argv must be [-D --configfile=CONFIG -l LOGBASE], got %q", args)
	}
	const flag = "--configfile="
	if !strings.HasPrefix(args[1], flag) {
		return fmt.Errorf("argv must carry %s<path>, got %q", flag, args[1])
	}
	if err := configPathArg(strings.TrimPrefix(args[1], flag)); err != nil {
		return err
	}
	return configPathArg(args[3])
}

// SmbpasswdSetArgs builds the pinned credential argv. A fresh account uses
// [-c <path> -a -s <username>]; a reset omits -a and updates the observed
// existing entry. D-42:smbpasswd 只认 -c,绝不认 --configfile=
// (真实二进制拒绝长选项);-s = 静默 stdin(密码两行 batch)。密码本身
// 绝不进 argv(process list 不是秘密仓库)——它只走 RunWithStdin 的管道。
func SmbpasswdSetArgs(configPath, username string, add bool) []string {
	args := []string{"-c", configPath}
	if add {
		args = append(args, "-a")
	}
	return append(args, "-s", username)
}

func passwdSetArgsPolicy(args []string) error {
	if (len(args) != 4 && len(args) != 5) || args[0] != "-c" {
		return fmt.Errorf("argv must be [-c CONFIG [-a] -s USERNAME], got %q", args)
	}
	if err := configPathArg(args[1]); err != nil {
		return err
	}
	if len(args) == 5 {
		if args[2] != "-a" || args[3] != "-s" {
			return fmt.Errorf("argv must be [-c CONFIG -a -s USERNAME], got %q", args)
		}
		return validateAccountName(args[4])
	}
	if args[2] != "-s" {
		return fmt.Errorf("argv must be [-c CONFIG -s USERNAME], got %q", args)
	}
	return validateAccountName(args[3])
}

// PdbeditListArgs asks the configured instance's passdb for its complete
// account-name inventory. The instance config path is the only selector.
func PdbeditListArgs(configPath string) []string {
	return []string{"-L", "--configfile=" + configPath}
}

func passwdListArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "-L" || !strings.HasPrefix(args[1], "--configfile=") {
		return fmt.Errorf("argv must be [-L --configfile=CONFIG], got %q", args)
	}
	return configPathArg(strings.TrimPrefix(args[1], "--configfile="))
}

// UseraddArgs builds the restricted-form argv with the persisted numeric
// identity binding. Shell and home policy remain fixed in this class.
func UseraddArgs(username string, uid, gid int64) []string {
	return []string{"--system", "--uid", strconv.FormatInt(uid, 10), "--gid", strconv.FormatInt(gid, 10), "--no-create-home", "--shell", "/usr/sbin/nologin", username}
}

func useraddArgsPolicy(args []string) error {
	const shape = "[--system --uid UID --gid GID --no-create-home --shell /usr/sbin/nologin USERNAME]"
	if len(args) != 9 {
		return fmt.Errorf("argv must be %s, got %q", shape, args)
	}
	for i, want := range []string{"--system", "--uid", args[2], "--gid", args[4], "--no-create-home", "--shell", "/usr/sbin/nologin"} {
		if args[i] != want {
			return fmt.Errorf("argv must be %s, got %q", shape, args)
		}
	}
	if _, err := positiveOSID(args[2]); err != nil {
		return fmt.Errorf("uid: %w", err)
	}
	if _, err := positiveOSID(args[4]); err != nil {
		return fmt.Errorf("gid: %w", err)
	}
	return validateAccountName(args[8])
}

func GroupaddArgs(name string, gid int64) []string {
	return []string{"--system", "--gid", strconv.FormatInt(gid, 10), name}
}

func groupaddArgsPolicy(args []string) error {
	if len(args) != 4 || args[0] != "--system" || args[1] != "--gid" {
		return fmt.Errorf("argv must be [--system --gid GID NAME], got %q", args)
	}
	if _, err := positiveOSID(args[2]); err != nil {
		return fmt.Errorf("gid: %w", err)
	}
	return validateAccountName(args[3])
}

func positiveOSID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("must be a positive 32-bit integer")
	}
	return id, nil
}

// accountNamePattern is the account-name alphabet shared by the useradd and
// smbpasswd classes: first char [A-Za-z_], then [A-Za-z0-9._-], at most 32
// bytes. 前导 '-' 与一切结构/空白字符被形状排除;两工具对名的接受面不同,
// 白名单取交集(保守形状,身份域投影到本包之前已按自己的规则成形)。
var accountNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]{0,31}$`)

// validateAccountName is the pure shape check behind both account classes'
// argv policies (no filesystem, no environment — ArgvPolicy contract).
func validateAccountName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("account name must not be empty")
	case len(name) > 32:
		return fmt.Errorf("account name exceeds 32 bytes")
	case !accountNamePattern.MatchString(name):
		return fmt.Errorf("account name %q is outside the pinned alphabet ([A-Za-z_] then [A-Za-z0-9._-])", name)
	}
	return nil
}

// ValidateAccountName exposes the fixed Unix/Samba intersection to account
// creation surfaces before they persist a principal.
func ValidateAccountName(name string) error { return validateAccountName(name) }

// validateProbeShareName is the share-name slot of the smb.client.list
// argv (the UNC argument needs its own shape on top of the renderer's
// config-structural one: no path separators, since a '/' in the name would
// re-split the //ADDR/SHARE UNC). Non-empty, ≤80 bytes (Samba share-name
// budget), no NUL, no path separators, no control bytes, never flag-shaped.
// Spaces and non-ASCII names are legal share-name bytes and stay one argv
// element (the vertical fixtures use unicode share names). A declared share
// outside this shape cannot be exercised by the access probe — its argv is
// refused pre-spawn and the access result settles Unknown (honest).
func validateProbeShareName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("share name must not be empty")
	case len(name) > 80:
		return fmt.Errorf("share name exceeds 80 bytes")
	case strings.HasPrefix(name, "-"):
		return fmt.Errorf("share name %q is flag-shaped", name)
	case strings.ContainsAny(name, "/\\"):
		return fmt.Errorf("share name %q carries a path separator", name)
	case strings.ContainsRune(name, 0):
		return fmt.Errorf("share name must not contain NUL")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("share name %q carries a control byte", name)
		}
	}
	return nil
}

// --- SMB 运行时验证类的 argv 形状 -------------------------------------

// ClientEnumArgs builds the pinned share-inventory argv: exactly
// [-L ADDR -p PORT --configfile=CONF -g -U USER]. The password never rides
// argv — it is delivered once through RunWithStdin's pipe.
func ClientEnumArgs(address string, port int, configPath, username string) []string {
	return []string{"-L", address, "-p", strconv.Itoa(port), "--configfile=" + configPath, "-g", "-U", username}
}

func clientEnumArgsPolicy(args []string) error {
	if len(args) != 8 || args[0] != "-L" || args[2] != "-p" || args[5] != "-g" || args[6] != "-U" {
		return fmt.Errorf("argv must be [-L ADDR -p PORT --configfile=CONFIG -g -U USER], got %q", args)
	}
	if err := ValidatePingAddress(args[1]); err != nil {
		return fmt.Errorf("address: %w", err)
	}
	if _, err := strconv.Atoi(args[3]); err != nil {
		return fmt.Errorf("port %q is not numeric", args[3])
	}
	if !strings.HasPrefix(args[4], "--configfile=") {
		return fmt.Errorf("argv must carry --configfile=<path>, got %q", args[4])
	}
	if err := configPathArg(strings.TrimPrefix(args[4], "--configfile=")); err != nil {
		return err
	}
	return validateAccountName(args[7])
}

// ClientListArgs builds the pinned tree-connect listing argv: exactly
// [//ADDR/SHARE -p PORT --configfile=CONF -c ls -U USER]. The password
// never rides argv — it is delivered once through RunWithStdin's pipe.
func ClientListArgs(address string, port int, configPath, share, username string) []string {
	return []string{"//" + address + "/" + share, "-p", strconv.Itoa(port), "--configfile=" + configPath, "-c", "ls", "-U", username}
}

func clientListArgsPolicy(args []string) error {
	if len(args) != 8 || args[1] != "-p" || args[4] != "-c" || args[5] != "ls" || args[6] != "-U" {
		return fmt.Errorf("argv must be [//ADDR/SHARE -p PORT --configfile=CONFIG -c ls -U USER], got %q", args)
	}
	unc := args[0]
	rest, ok := strings.CutPrefix(unc, "//")
	if !ok {
		return fmt.Errorf("first argument must be a //ADDR/SHARE UNC, got %q", unc)
	}
	addr, share, found := strings.Cut(rest, "/")
	if !found || addr == "" || share == "" {
		return fmt.Errorf("first argument must be a //ADDR/SHARE UNC, got %q", unc)
	}
	if err := ValidatePingAddress(addr); err != nil {
		return fmt.Errorf("address: %w", err)
	}
	if err := validateProbeShareName(share); err != nil {
		return err
	}
	if _, err := strconv.Atoi(args[2]); err != nil {
		return fmt.Errorf("port %q is not numeric", args[2])
	}
	if !strings.HasPrefix(args[3], "--configfile=") {
		return fmt.Errorf("argv must carry --configfile=<path>, got %q", args[3])
	}
	if err := configPathArg(strings.TrimPrefix(args[3], "--configfile=")); err != nil {
		return err
	}
	return validateAccountName(args[7])
}

var (
	clientProbeLocalPathPattern  = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
	clientProbeRemoteNamePattern = regexp.MustCompile(`^naslo-verify-[a-f0-9]{32}$`)
)

// ClientRWArgs builds one constrained file-transfer operation for the
// optional access diagnostic. Only put/get/del commands on generated probe
// paths pass the class policy.
func ClientRWArgs(address string, port int, configPath, share, username, operation, localPath, remoteName string) []string {
	var command string
	switch operation {
	case "put":
		command = "put " + localPath + " " + remoteName
	case "get":
		command = "get " + remoteName + " " + localPath
	case "del":
		command = "del " + remoteName
	default:
		command = operation
	}
	return []string{"//" + address + "/" + share, "-p", strconv.Itoa(port), "--configfile=" + configPath, "-c", command, "-U", username}
}

func clientRWArgsPolicy(args []string) error {
	if len(args) != 8 {
		return clientListArgsPolicy(args)
	}
	base := append([]string(nil), args...)
	base[5] = "ls"
	if err := clientListArgsPolicy(base); err != nil {
		return err
	}
	parts := strings.Fields(args[5])
	var localPath, remoteName string
	switch {
	case len(parts) == 3 && parts[0] == "put":
		localPath, remoteName = parts[1], parts[2]
	case len(parts) == 3 && parts[0] == "get":
		remoteName, localPath = parts[1], parts[2]
	case len(parts) == 2 && parts[0] == "del":
		remoteName = parts[1]
	default:
		return fmt.Errorf("command must be one generated put/get/del operation, got %q", args[5])
	}
	if localPath != "" {
		if !clientProbeLocalPathPattern.MatchString(localPath) || strings.Contains(localPath, "/../") || strings.HasSuffix(localPath, "/..") {
			return fmt.Errorf("local probe path %q is outside the restricted temporary path shape", localPath)
		}
	}
	if !clientProbeRemoteNamePattern.MatchString(remoteName) {
		return fmt.Errorf("remote probe name %q is outside the generated diagnostic shape", remoteName)
	}
	return nil
}

// CheckClassShape is the assembly-time self-check: every builder's
// canonical output passes its class's pinned argv whitelist (builder/policy
// dual-pin). A spec violation is a programmer bug and panics.
func CheckClassShape() {
	cases := map[string][]string{
		ClassPing:       PingArgs("192.168.77.11"),
		ClassTestparm:   TestparmArgs("/etc/samba/smb.conf"),
		ClassReload:     SmbcontrolReloadArgs("/etc/samba/smb.conf"),
		ClassShutdown:   SmbcontrolShutdownArgs("/etc/samba/smb.conf"),
		ClassDaemon:     SmbdStartArgs("/etc/samba/smb.conf", "/var/log/samba"),
		ClassPasswdSet:  SmbpasswdSetArgs("/etc/samba/smb.conf", "nasuser", true),
		ClassPasswdList: PdbeditListArgs("/etc/samba/smb.conf"),
		ClassUserAdd:    UseraddArgs("nasuser", 2000, 2001),
		ClassGroupAdd:   GroupaddArgs("nasuser", 2001),
		ClassStatus:     SmbstatusJSONArgs("/etc/samba/smb.conf"),
		ClassCloseShare: SmbcontrolCloseShareArgs("/etc/samba/smb.conf", "documents"),
		ClassClientEnum: ClientEnumArgs("192.168.77.11", 445, "/etc/samba/smb.conf", "nasuser"),
		ClassClientList: ClientListArgs("192.168.77.11", 445, "/etc/samba/smb.conf", "documents", "nasuser"),
		ClassClientRW:   ClientRWArgs("192.168.77.11", 445, "/etc/samba/smb.conf", "documents", "nasuser", "put", "/tmp/naslo-smb-probe-a1", "naslo-verify-0123456789abcdef0123456789abcdef"),
	}
	for name, argv := range cases {
		c, ok := executil.Lookup(name)
		if !ok {
			// Unregistered class = the binary is absent on this host; the
			// shape check covers only the classes that exist.
			continue
		}
		if err := c.Args(argv); err != nil {
			panic(fmt.Sprintf("smb: builder output for class %q fails its own argv policy: %v", name, err))
		}
	}
}
