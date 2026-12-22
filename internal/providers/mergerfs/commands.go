package mergerfs

// 命令面:mergerfs 聚合挂载的效应类(executil 编译期命令类,argv 白名单
// 钉死;注册姿势与 zfs/lvm 同规,跨 Provider 不互 import)。配置的读面
// 走原生 xattr(xattr.go),不经子进程;挂载/卸载是子进程效应。
//
// 纪律与词形出处(纪律 9;2026-10-07 Debian stable 容器 root 腿,mergerfs
// 2.40.2-5 + fuse3 3.17.2 真实 FUSE 挂载;逐字输出存本包 testdata/
// mergerfs-effect-*.txt):
//   - mount: mergerfs -o allow_other,default_permissions <branches> <mp>
//     (两选项逐字钉死:挂载表实测形态 rw,user_id=0,group_id=0,
//     default_permissions,allow_other 与 golden 同形;分支 = 冒号连接
//     的目录表,默认 source 0:1 形态同前一轮钉死);
//   - unmount: fusermount3 -u <mp>(fuse3 blessed 路径;实机 RC=0,
//     卸载后 mountinfo 无条目;重复卸载观察到 "not mounted." RC=32
//     ——观察到的缺席形态,testdata/mergerfs-effect-unmount-negative.txt);
//   - 全部 CancelSafe=false:FUSE 挂载的清场范围在 kill 后不可证
//     (EXEC_UNCERTAIN,先观察,纪律 4/6)。
//
// 产品挂载词形(naslo-bene;fsname= 词形与 source 换写:2026-10-07
// mergerfs-vertical-20261007-170955.log 与 2026-10-16
// mergerfs-vertical-20261016-202554.log 各自的腿4 实机复钉,testdata/
// mergerfs-mountinfo-fsname.golden 形态):-o 尾段追加 fsname=<产品生成
// 身份>,挂载表 source 随之换成 fsname 值(同轮实测 fstab 行
// `<branches> <mp> fuse.mergerfs …fsname=… 0 0` 经 mount(8) 装载成功)
// ——聚合由此获得自选稳定身份:挂载表 source 即身份读回面,nasd 非 root
// 进程读 /proc/self/mountinfo 可证,不依赖 xattr 权限。fsname 词形保守:
// [a-z0-9][a-z0-9-]{7,63}(产品恒 "mfs-"+hex;fstab/mountinfo 空白生态
// 敌意字符全部排除)。

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassMount   = "mergerfs.mount.fuse"
	ClassUnmount = "mergerfs.unmount.fuse"
)

// mountOptions 是挂载选项产品常量(逐字;挂载表形态与观察 golden 同源)。
const mountOptions = "allow_other,default_permissions"

// classBudgets 是命令类 → 执行预算的产品常量表:reg() 在登记时同步钉入
// (预算单源——RegisterClasses 与 ClassBudget 消费同一份记录;naslo-0o2m
// 跨进程装配的通道侧按它给投递呼叫定预算),工具缺席只跳过 executil
// 注册,不注销预算:预算是装配常量,不是本机工具事实(zfs classBudgets
// 同款形状)。
var classBudgets = map[string]time.Duration{}

// ClassBudget 返回本 Provider 命令类的执行预算(naslo-0o2m 两进程装配:
// Core 侧聚合通道按它给投递呼叫定预算;类不在本 Provider 词表 = ok=false)。
// 与 executil 注册表解耦:通道侧进程不必装 mergerfs 也能拿到同一份预算
// 常量。
func ClassBudget(class string) (time.Duration, bool) {
	budget, ok := classBudgets[class]
	return budget, ok
}

// ValidFSName 钉产品 fsname 词形:小写字母/数字开头,字符集
// [a-z0-9-],8..64 字节(产品恒 "mfs-"+16 hex)。fstab 选项值与
// mountinfo source 字段共享空白敏感生态,大写/空白/符号不入词表。
func ValidFSName(fsname string) bool {
	if len(fsname) < 8 || len(fsname) > 64 {
		return false
	}
	for i := 0; i < len(fsname); i++ {
		c := fsname[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	if fsname[0] == '-' {
		return false
	}
	return true
}

// Tools 是命令类绑定的绝对路径集(装配期注入;空 = 工具缺席,类不注册)。
type Tools struct {
	Mergerfs    string
	Fusermount3 string
}

// DefaultTools 解析 mergerfs/fusermount3 到绝对路径(mergerfs 在
// /usr/bin;fusermount3 随 fuse3;先 PATH 再标准安装点)。
func DefaultTools() Tools {
	return Tools{
		Mergerfs:    lookBin("mergerfs", "/usr/bin"),
		Fusermount3: lookBin("fusermount3", "/usr/bin", "/bin"),
	}
}

func lookBin(name string, dirs ...string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// validBranchPath 钉单分支词形:绝对路径、有界、字符集保守(无空白、无
// 控制字符、无冒号——冒号是分支表分隔符,glob 转义形态未实测,不入词表;
// doc.go 在案)。允许可选 =RW/=RO 后缀(实机 xattr 分支表形态)。
func validBranchPath(b string) bool {
	if b == "" || len(b) > 4096 || !filepath.IsAbs(b) {
		return false
	}
	if mode, hasMode := strings.CutSuffix(b, "=RW"); hasMode {
		b = mode
	} else if mode, hasMode := strings.CutSuffix(b, "=RO"); hasMode {
		b = mode
	}
	if !filepath.IsAbs(b) {
		return false
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '/' || c == '_' || c == '-' || c == '.':
		default:
			return false
		}
	}
	return true
}

// validBranchSpec 钉分支表词形:冒号连接、≥1 分支、逐词形校验、无重复。
func validBranchSpec(spec string) error {
	if spec == "" || len(spec) > 8192 {
		return errors.New("mergerfs: branch spec must be non-empty and bounded")
	}
	seen := map[string]bool{}
	for i, b := range strings.Split(spec, ":") {
		if !validBranchPath(b) {
			return fmt.Errorf("mergerfs: branch %d %q is not an absolute directory path (no colon, no whitespace)", i, b)
		}
		if seen[b] {
			return fmt.Errorf("mergerfs: branch %d %q repeats in the spec", i, b)
		}
		seen[b] = true
	}
	return nil
}

// validMountPoint 钉挂载点词形:绝对路径、有界、无控制字符、无空白折叠
// 歧义(与 btrfs pathArgPolicy 同精神,独立实现)。
func validMountPoint(p string) bool {
	if p == "" || len(p) > 4096 || !filepath.IsAbs(p) {
		return false
	}
	return !strings.ContainsAny(p, "\x00\r\n")
}

// mountArgs 渲染挂载 argv:-o <常量>,fsname=<身份> <branches> <mp>
// (词形与实机证据同形;fsname 是产品身份,词形闸 ValidFSName——挂载表
// source 与 fstab 选项值随之换写,聚合身份读回的锚)。
func mountArgs(spec, mp, fsname string) ([]string, error) {
	if err := validBranchSpec(spec); err != nil {
		return nil, err
	}
	if !validMountPoint(mp) {
		return nil, fmt.Errorf("mergerfs: mountpoint %q is not an absolute bounded path", mp)
	}
	if !ValidFSName(fsname) {
		return nil, fmt.Errorf("mergerfs: fsname %q is outside the product identity word form", fsname)
	}
	return []string{"-o", mountOptions + ",fsname=" + fsname, spec, mp}, nil
}

// RegisterClasses 登记本 Provider 的全部命令类(按类名幂等;工具缺席跳过)。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, timeout time.Duration, args executil.ArgvPolicy) {
		classBudgets[name] = timeout
		if bin == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{Name: name, Bin: bin, Args: args,
			Timeout: timeout, CancelSafe: false})
		registered = append(registered, name)
	}

	reg(ClassMount, t.Mergerfs, 2*time.Minute, func(args []string) error {
		// [-o allow_other,default_permissions,fsname=<身份> <branches> <mp>]
		// ——选项段按产品词形精判;分支表与挂载点逐词形校验。
		if len(args) != 4 || args[0] != "-o" {
			return fmt.Errorf("argv must be [-o %s,fsname=<identity> <branches> <mountpoint>], got %q", mountOptions, args)
		}
		opts, ok := strings.CutPrefix(args[1], mountOptions+",fsname=")
		if !ok || !ValidFSName(opts) {
			return fmt.Errorf("options must be exactly %q plus a product fsname, got %q", mountOptions+",fsname=", args[1])
		}
		if err := validBranchSpec(args[2]); err != nil {
			return err
		}
		if !validMountPoint(args[3]) {
			return fmt.Errorf("mergerfs: mountpoint %q is not an absolute bounded path", args[3])
		}
		return nil
	})
	reg(ClassUnmount, t.Fusermount3, time.Minute, func(args []string) error {
		if len(args) != 2 || args[0] != "-u" || !validMountPoint(args[1]) {
			return fmt.Errorf("argv must be [-u <mountpoint>], got %q", args)
		}
		return nil
	})
	return registered
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}
