package remotemount

// 命令面(naslo-d3z.4):mount.nfs / umount.nfs / mount.cifs / umount 全部
// 注册为 executil 编译期命令类——argv 白名单钉死参数形态,词表外在 spawn
// 之前 typed 拒绝(EXEC_ARGV_REJECTED);注册姿势与 nfs/smb Provider 同规
// (privilege.md §1)。工具在装配期解析为绝对路径;缺工具 → 该类不注册 →
// 调用得到 typed EXEC_CLASS_UNREGISTERED(不是运行时 PATH 劫持面)。
//
// cancel-safety 裁决:四个挂载动词全部 CancelSafe=false——mount/umount 是
// 效果发出型(改内核挂载表),杀掉命令进程时效果是否发生不可证明 →
// EXEC_UNCERTAIN,上层必须重新观察 mountinfo(mount.go 的结算腿),永不
// 盲重试(lessons/concurrency.md §3)。唯一 CancelSafe=true 的是可达性
// 探针(stat -f 只读;杀掉不留任何副作用)。
//
// 退出码/stderr 分诊的实机依据见 doc.go(2026-10-05,同版二进制实测):
// mount(2) 失败恒 exit 32,退出码只用于成败分诊,拒绝原因按 stderr 文本。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 命令类名(注册表键;请求只指类名,从不指二进制路径)。与 nfs 服务端
// 包的 nfs.exportfs.* / nfs.showmount.* 不相交。
const (
	// ClassNFSMount:nfs 挂载(mount.nfs)。效果发出型。
	ClassNFSMount = "nfs.mount.add"
	// ClassNFSUmount:nfs 卸载(umount.nfs,nfs-utils 随 mount.nfs 提供)。
	ClassNFSUmount = "nfs.mount.remove"
	// ClassCIFSMount:cifs 挂载(mount.cifs)。StdinMax>0:密码只走 stdin
	// (PASSWD_FD=0,credentials.go 裁决)。
	ClassCIFSMount = "cifs.mount.add"
	// ClassCIFSUmount:cifs 卸载(通用 umount(8);cifs-utils 不再随发
	// umount.cifs,宿主实测缺席,通用 umount 处理 cifs 挂载点实测正常)。
	ClassCIFSUmount = "cifs.mount.remove"
	// ClassReachProbe:有界可达性探针(stat -f <挂载点>,只读)。硬挂载
	// 的 stat 会在内核里挂死,进程级超时是唯一能体面收场的观察形态。
	ClassReachProbe = "remotemount.probe"
)

// 每类的子进程预算(声明即契约,注册期钉死):
//   - 挂载 90s:对已拒绝地址秒级失败;对黑洞地址内核重试到类超时为止,
//     被杀 = EXEC_UNCERTAIN → 重新观察结算(mount.go);
//   - 卸载 30s:本地内核操作,宽裕即可;
//   - 探针 5s:软挂载秒级回报,硬挂载挂到被杀——被杀即"预算内未应答"。
const (
	mountTimeout  = 90 * time.Second
	umountTimeout = 30 * time.Second
	probeTimeout  = 5 * time.Second
)

// CIFSStdinMax 是 cifs 挂载类的 stdin 预算(PIPE_BUF 上限;一次短写、
// 原子投递)。密码长度远小于此;超长密码在 spawn 前 typed 拒绝。
const CIFSStdinMax = 4096

// Tools 是命令类绑定的绝对路径集(装配期注入;空字段 = 工具缺席,对应
// 类不注册)。默认解析入口是 DefaultTools。
type Tools struct {
	MountNFS  string
	UmountNFS string
	MountCIFS string
	UmountBin string
	StatBin   string
}

// DefaultTools 用 PATH + 发行版标准安装点解析工具绝对路径。找不到的留空
// (不是错误):缺 mount.nfs 的宿主上 nfs 挂载腿 typed 拒绝
// (EXEC_CLASS_UNREGISTERED),cifs 腿不受影响。mount.nfs/mount.cifs/
// umount.nfs 是 sbin 族;/usr/bin/{umount,stat} 走 PATH 常规命中。
func DefaultTools() Tools {
	return Tools{
		MountNFS:  lookSbin("mount.nfs"),
		UmountNFS: lookSbin("umount.nfs"),
		MountCIFS: lookSbin("mount.cifs"),
		UmountBin: lookBin("umount"),
		StatBin:   lookBin("stat"),
	}
}

// lookSbin 解析 sbin 族工具:PATH 优先,回落 /usr/sbin 与 /sbin(nfs 包
// 同款先例,跨 Provider 不互 import,逐字裁剪)。只接受存在、可执行的
// 普通文件,且仍钉绝对路径。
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

// lookBin 解析常规 bin 族工具(PATH 命中即用,钉绝对路径)。
func lookBin(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// RegisterClasses 登记本 Provider 全部命令类:Bin 必须绝对路径,空路径
// 跳过(该类不注册)。返回实际注册的类名。按类名幂等(与 nfs/smb 同规),
// init 注册与装配侧显式注册共存。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args executil.ArgvPolicy, timeout time.Duration, cancelSafe bool, stdinMax int, envKeys []string) {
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
			StdinMax:   stdinMax,
			EnvKeys:    envKeys,
		})
		registered = append(registered, name)
	}
	reg(ClassNFSMount, t.MountNFS, mountArgsPolicy, mountTimeout, false, 0, nil)
	reg(ClassNFSUmount, t.UmountNFS, umountArgsPolicy, umountTimeout, false, 0, nil)
	reg(ClassCIFSMount, t.MountCIFS, cifsMountArgsPolicy, mountTimeout, false, CIFSStdinMax,
		[]string{cifsCredentialEnvKey})
	reg(ClassCIFSUmount, t.UmountBin, umountArgsPolicy, umountTimeout, false, 0, nil)
	reg(ClassReachProbe, t.StatBin, probeArgsPolicy, probeTimeout, true, 0, nil)
	return registered
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的
// 类不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}

// --- argv 形状(builder 与 policy 互钉)-------------------------------

// NFSMountArgs 渲染 nfs 挂载 argv:[-o opts] source target。opts 为空时
// 不带 -o(交给 mount.nfs 默认)。
func NFSMountArgs(it Intent) ([]string, error) {
	if it.Protocol != ProtocolNFS {
		return nil, errsSchema(fmt.Sprintf("class %s requires an nfs intent, got %s", ClassNFSMount, it.Protocol))
	}
	return mountArgs(renderOptions(it.Options), it.Source(), it.MountPoint)
}

// CIFSMountArgs 渲染 cifs 挂载 argv:[-o opts] source target,opts 内由
// 执行腿注入 user=(凭据本身走 stdin,见 credentials.go)。
func CIFSMountArgs(it Intent) ([]string, error) {
	if it.Protocol != ProtocolCIFS {
		return nil, errsSchema(fmt.Sprintf("class %s requires a cifs intent, got %s", ClassCIFSMount, it.Protocol))
	}
	opts := make([]string, 0, len(it.Options)+1)
	opts = append(opts, it.Options...)
	opts = append(opts, "user="+it.UserName)
	return mountArgs(renderOptions(opts), it.Source(), it.MountPoint)
}

// mountArgs 是共享的 argv 形状:[-o opts] source target。
func mountArgs(opts, source, target string) ([]string, error) {
	args := make([]string, 0, 4)
	if opts != "" {
		args = append(args, "-o", opts)
	}
	return append(args, source, target), nil
}

// mountArgsPolicy 钉挂载类 argv 形状:2 或 4 个元素;带 -o 时第二元素是
// 选项串(内容合法性由意图词表闸负责,这里钉词形:无空白与控制字符
// ——逗号分隔串进单个 argv 元素,空白是敌意输入)。
func mountArgsPolicy(args []string) error {
	switch len(args) {
	case 2:
	case 4:
		if args[0] != "-o" {
			return fmt.Errorf("argv must be [-o OPTS SOURCE TARGET], got %q", args)
		}
		if strings.ContainsAny(args[1], " \t\n\r\x00") {
			return fmt.Errorf("mount option string %q contains whitespace or a control character", args[1])
		}
	default:
		return fmt.Errorf("argv must be [SOURCE TARGET] or [-o OPTS SOURCE TARGET], got %q", args)
	}
	if err := sourceArg(args[len(args)-2]); err != nil {
		return err
	}
	return targetArg(args[len(args)-1])
}

// cifsMountArgsPolicy 在 mount 形状之上再钉:cifs 的 -o 串永不携带
// pass=/cred=(凭据只走 stdin;词表闸+策略双防线)。
func cifsMountArgsPolicy(args []string) error {
	if len(args) == 4 {
		for _, kv := range strings.Split(args[1], ",") {
			if strings.HasPrefix(kv, "pass=") || strings.HasPrefix(kv, "cred=") {
				return fmt.Errorf("cifs options must not carry secrets (stdin only), found %q prefix", strings.SplitN(kv, "=", 2)[0])
			}
		}
	}
	return mountArgsPolicy(args)
}

// UmountArgs 渲染卸载 argv:[target]。
func UmountArgs(mountPoint string) ([]string, error) {
	if _, err := normalizeMountPoint(mountPoint); err != nil {
		return nil, err
	}
	return []string{mountPoint}, nil
}

func umountArgsPolicy(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("argv must be [TARGET], got %q", args)
	}
	return targetArg(args[0])
}

// ProbeArgs 渲染探针 argv:恒 [-f <挂载点>](statfs 挂载点;死远端上
// 这正是会阻塞的调用,类超时负责收口)。
func ProbeArgs(mountPoint string) ([]string, error) {
	if _, err := normalizeMountPoint(mountPoint); err != nil {
		return nil, err
	}
	return []string{"-f", mountPoint}, nil
}

func probeArgsPolicy(args []string) error {
	if len(args) != 2 || args[0] != "-f" {
		return fmt.Errorf("argv must be [-f TARGET], got %q", args)
	}
	return targetArg(args[1])
}

// sourceArg 校验源槽位:非空、无 NUL、无 flag 形、≤4096。斜杠与冒号是
// 源拼写的结构字符(host:path / //host/share),由意图词表保证词形,
// 这里只挡词法敌意。
func sourceArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("source must not be empty")
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("source %q is flag-shaped", v)
	case strings.ContainsRune(v, 0):
		return fmt.Errorf("source must not contain NUL")
	case len(v) > 4096:
		return fmt.Errorf("source exceeds the 4096-byte budget")
	}
	return nil
}

// targetArg 校验挂载点槽位:绝对、无空白/控制字符、≤4096(空白是
// mount/mountinfo 生态的敌意输入,与 domain/storage 同一保守词形)。
func targetArg(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("target must not be empty")
	case !strings.HasPrefix(v, "/"):
		return fmt.Errorf("target %q must be an absolute path", v)
	case strings.ContainsAny(v, " \t\n\r\x00\x7f"):
		return fmt.Errorf("target %q contains whitespace or a control character", v)
	case len(v) > 4096:
		return fmt.Errorf("target exceeds the 4096-byte path budget")
	}
	return nil
}

// CheckClassShape 是装配期自检:每个 builder 的规范输出必须通过自己类的
// argv 白名单(builder/policy 互钉);违例是程序 bug,panic。
func CheckClassShape() {
	nfsIntent := Intent{Protocol: ProtocolNFS, Server: "192.168.77.11", Export: "/srv/data", MountPoint: "/mnt/data"}
	cifsIntent := Intent{Protocol: ProtocolCIFS, Server: "192.168.77.11", Export: "share", UserName: "naslo", MountPoint: "/mnt/share"}
	cases := []struct {
		class string
		argv  func() ([]string, error)
	}{
		{ClassNFSMount, func() ([]string, error) { return NFSMountArgs(nfsIntent) }},
		{ClassNFSUmount, func() ([]string, error) { return UmountArgs("/mnt/data") }},
		{ClassCIFSMount, func() ([]string, error) { return CIFSMountArgs(cifsIntent) }},
		{ClassCIFSUmount, func() ([]string, error) { return UmountArgs("/mnt/share") }},
		{ClassReachProbe, func() ([]string, error) { return ProbeArgs("/mnt/data") }},
	}
	for _, c := range cases {
		cls, ok := executil.Lookup(c.class)
		if !ok {
			continue // 工具缺席的宿主上该类不注册,形状自检只覆盖存在的类
		}
		argv, err := c.argv()
		if err != nil {
			panic(fmt.Sprintf("remotemount: builder for class %q refused its own sample: %v", c.class, err))
		}
		if err := cls.Args(argv); err != nil {
			panic(fmt.Sprintf("remotemount: builder output for class %q fails its own argv policy: %v", c.class, err))
		}
	}
}

// errsSchema 把 builder 侧的意图错配折成 typed SCHEMA_INVALID(词表/
// 协议错配是请求侧事实,不是内部错误;消费方对已 typed 的 builder 拒绝
// 原样上抛,只在裸错误上包 INTERNAL)。
func errsSchema(msg string) error {
	return errs.E(errs.CodeSchemaInvalid, "remotemount: "+msg)
}
