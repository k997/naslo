package nfs

// NFS Provider 的命令面(naslo-0t4.4;docs/architecture.md §5.2):全部子
// 进程交互注册为 executil 编译期命令类——argv 白名单钉死参数形态,白名单
// 外在 spawn 之前 typed 拒绝(EXEC_ARGV_REJECTED),注册姿势与 smb/restic
// 同规(privilege.md §1)。
//
// 工具在装配期解析为绝对路径;缺工具 → 该类不注册 → 调用得到 typed
// EXEC_CLASS_UNREGISTERED(不是运行时 PATH 劫持面)。
//
// cancel-safety 分两族:showmount/exportfs -v 是纯只读探测(杀进程不留
// 下可观察副作用),标 CancelSafe——被杀回答 typed cancellation;
// exportfs -ra 是"效果发出型"(改写内核导出表与 /var/lib/nfs 状态),
// 杀掉命令进程时效果是否发生不可证明 → CancelSafe=false,被杀一律
// EXEC_UNCERTAIN,上层只重观察、永不盲重试(lessons/config-mutation.md
// §4,SH-19)。
//
// nfs-utils 3.1.1 实测(本机钉死,vertical_test.go 记录):非 root 的
// exportfs -ra 以 exit 1 失败(etab 锁 Permission denied)——宿主内核
// nfsd 形态本就是 root 域;exportfs -v 非 root 打印锁错误但 exit 0——
// exit code 永远不单独作数,L1 以 stderr 是否携带 exportfs 诊断分诊
// (通道损坏 = Unknown,不是确证负)。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	// ClassExportfsList read-only queries the kernel export table
	// (exportfs -v)——L1 观察腿。2026-10-05 审查裁决:观察链只走只读
	// 询问;装载动词 -ra 只属于 Control.Apply 管线(§4.2 观察是只读
	// 刷新,观察即写/双重 reload/非 root 误折叠三重违纪已收回)。
	ClassExportfsList = "nfs.exportfs.list"
	// ClassExportfsReload reloads the kernel export table from the exports
	// files (exportfs -ra)。这是 Control.Apply 的变更动词(效果发出型,
	// CancelSafe=false):解析+装载 ACK 不是 serving 证据(HOST-006
	// 同族;观察面在 observer.go)。
	ClassExportfsReload = "nfs.exportfs.reload"
	// ClassShowmountQuery queries a host's mountd for the served export
	// list (showmount -e <addr>)——L2 协议面枚举探测。
	ClassShowmountQuery = "nfs.showmount.query"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	// listTimeout 覆盖本地内核表读出;宽裕即可,表是本机状态。
	listTimeout = 10 * time.Second
	// reloadTimeout 覆盖全部 exports 文件的解析与内核装载;30s 宽裕且远
	// 小于任何 systemd 单元超时。
	reloadTimeout = 30 * time.Second
	// probeTimeout 覆盖 showmount 的 rpcbind/mountd 往返;rpc 重试可能
	// 慢,20s 后宁可 Unknown 也不挂观察面。
	probeTimeout = 20 * time.Second
)

// Tools 是命令类绑定的绝对路径集(装配期由 cmd/nasd 解析注入;空字段
// = 该工具缺席,对应命令类不注册)。默认解析入口是 DefaultTools。
type Tools struct {
	Exportfs  string
	Showmount string
}

// DefaultTools 用 exec.LookPath 解析两个工具到绝对路径。找不到的工具留
// 空(不是错误):缺 exportfs 的宿主上装载腿 typed 拒绝
// (EXEC_CLASS_UNREGISTERED),缺 showmount 的宿主上 L2 如实 Unknown。
// 两者都是 sbin 族工具:先走 PATH,再回落到发行版标准安装点(lookSbin)。
func DefaultTools() Tools {
	var t Tools
	t.Exportfs = lookSbin("exportfs")
	t.Showmount = lookSbin("showmount")
	return t
}

// lookSbin resolves the sbin-family tools: PATH first, then the fixed
// /usr/sbin and /sbin candidates. Those directories are routinely absent
// from a non-root PATH while the binaries sit at the packaging-standard
// locations; the fallback accepts only an existing, executable regular file
// and still pins the resolved ABSOLUTE path (never a runtime PATH-search
// face). (smb 包同款先例,跨 Provider 不互 import,逐字裁剪。)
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
// 日志素材)。按类名幂等(与 smb/restic 同规),init 注册与装配侧显式注册
// 共存。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args executil.ArgvPolicy, timeout time.Duration, cancelSafe bool) {
		if bin == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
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
	reg(ClassExportfsList, t.Exportfs, exportfsListArgsPolicy, listTimeout, true)
	reg(ClassExportfsReload, t.Exportfs, exportfsReloadArgsPolicy, reloadTimeout, false)
	reg(ClassShowmountQuery, t.Showmount, showmountArgsPolicy, probeTimeout, true)
	return registered
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到注册表发出的 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}

// --- argv 形状(注册表钉死 + builder 互钉) -----------------------------

// ExportfsListArgs builds the pinned list argv: exactly [-v] (verbose =
// print the current kernel export table; read-only).
func ExportfsListArgs() []string {
	return []string{"-v"}
}

func exportfsListArgsPolicy(args []string) error {
	if len(args) != 1 || args[0] != "-v" {
		return fmt.Errorf("argv must be exactly [-v], got %q", args)
	}
	return nil
}

// ExportfsReloadArgs builds the pinned reload argv: exactly [-ra]. The
// getopt-cluster form is the documented invocation (usage: exportfs
// [-adfhioruvs]).
func ExportfsReloadArgs() []string {
	return []string{"-ra"}
}

func exportfsReloadArgsPolicy(args []string) error {
	if len(args) != 1 || args[0] != "-ra" {
		return fmt.Errorf("argv must be exactly [-ra], got %q", args)
	}
	return nil
}

// ShowmountArgs builds the pinned probe argv: exactly [-e <address>].
func ShowmountArgs(address string) []string {
	return []string{"-e", address}
}

func showmountArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "-e" {
		return fmt.Errorf("argv must be [-e ADDRESS], got %q", args)
	}
	return ValidateProbeAddress(args[1])
}

// probeAddressPattern is the probe-target alphabet: IPv4/IPv6 literals and
// RFC-1123 hostnames (letters, digits, dots, hyphens; colons for v6,
// including leading "::" shorthand). It refuses whitespace, NUL, shell
// metacharacters, slashes (CIDR/prefix shapes), flag-shaped leading '-',
// and bracket forms — everything a value would need to become a different
// argument. (smb 包 ping 目标同款字母表;跨 Provider 不互 import,逐字裁剪。)
var probeAddressPattern = regexp.MustCompile(`^[A-Za-z0-9:][A-Za-z0-9._:-]*$`)

// ValidateProbeAddress is the pure shape check shared by the argv policy
// and the observation pre-check (no filesystem, no environment — ArgvPolicy
// contract, privilege.md §1).
func ValidateProbeAddress(address string) error {
	switch {
	case address == "":
		return fmt.Errorf("probe address must not be empty")
	case len(address) > 253:
		return fmt.Errorf("probe address exceeds 253 bytes")
	case strings.HasPrefix(address, "-"):
		return fmt.Errorf("probe address %q is flag-shaped", address)
	case strings.ContainsRune(address, 0):
		return fmt.Errorf("probe address must not contain NUL")
	case !probeAddressPattern.MatchString(address):
		return fmt.Errorf("probe address %q is not an IP literal or hostname", address)
	}
	return nil
}

// fragmentPathArg validates a fragment path slot: absolute, non-empty, no
// NUL, no leading '-', ≤4096 bytes. Spaces are legal path bytes and stay
// one argv element. (smb configPathArg 同款形状,逐字裁剪。)
func fragmentPathArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("fragment path must be a non-empty absolute path")
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("fragment path %q is flag-shaped", v)
	case strings.ContainsRune(v, 0):
		return fmt.Errorf("fragment path must not contain NUL")
	case len(v) > 4096:
		return fmt.Errorf("fragment path exceeds the 4096-byte path budget")
	case !strings.HasPrefix(v, "/"):
		return fmt.Errorf("fragment path must be an absolute path, got %q", v)
	}
	return nil
}

// CheckClassShape is the assembly-time self-check: every builder's
// canonical output passes its class's pinned argv whitelist (builder/policy
// dual-pin). A spec violation is a programmer bug and panics.
func CheckClassShape() {
	cases := map[string][]string{
		ClassExportfsList:   ExportfsListArgs(),
		ClassExportfsReload: ExportfsReloadArgs(),
		ClassShowmountQuery: ShowmountArgs("192.168.77.11"),
	}
	for name, argv := range cases {
		c, ok := executil.Lookup(name)
		if !ok {
			// Unregistered class = the binary is absent on this host; the
			// shape check covers only the classes that exist.
			continue
		}
		if err := c.Args(argv); err != nil {
			panic(fmt.Sprintf("nfs: builder output for class %q fails its own argv policy: %v", name, err))
		}
	}
}
