package btrfs

// 命令面:四个只读报告类(executil 编译期命令类;注册姿势与 nfs/lvm 同规,
// 跨 Provider 不互 import)。全部 CancelSafe=true:纯只读查询,杀进程不留
// 可观察副作用。argv 里唯一的参数是挂载点/设备路径(单参数,非空、无
// 控制字符——策略在本地钉死,白名单外 spawn 之前拒绝)。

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

// Tools 是命令类绑定的绝对路径集(装配期注入;空 = 工具缺席,类不注册)。
// Btrfs 是观察类二进制(btrfs);MkfsBtrfs 是独立的创建效应二进制
// (mkfs.btrfs;词表内两个 profile 见 commands_effect.go)。
type Tools struct {
	Btrfs     string
	MkfsBtrfs string
}

// DefaultTools 解析 btrfs-progs 到绝对路径(sbin 族;逐字裁剪自 smb/nfs
// 同款先例,跨 Provider 不互 import)。
func DefaultTools() Tools {
	return Tools{Btrfs: lookSbin("btrfs"), MkfsBtrfs: lookSbin("mkfs.btrfs")}
}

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

// pathArgPolicy 是单路径参数类的 argv 策略:固定前缀 + 恰一个非空、无控制
// 字符、无空白折叠歧义的路径参数。
func pathArgPolicy(prefix ...string) executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != len(prefix)+1 {
			return fmt.Errorf("argv must be %q + one path, got %q", prefix, args)
		}
		for i, want := range prefix {
			if args[i] != want {
				return fmt.Errorf("argv prefix must be %q, got %q", prefix, args)
			}
		}
		path := args[len(prefix)]
		if path == "" || len(path) > 4096 {
			return errors.New("path argument must be non-empty and bounded")
		}
		if strings.ContainsAny(path, "\x00\r\n") {
			return errors.New("path argument must not carry control characters")
		}
		return nil
	}
}

// classBudgets 是命令类 → 执行预算的产品常量表:reg()(本文件与
// commands_effect.go 两处)在登记时同步钉入(预算单源——RegisterClasses
// 与 ClassBudget 消费同一份记录;naslo-0o2m 跨进程装配的通道侧按它给
// 投递呼叫定预算),工具缺席只跳过 executil 注册,不注销预算:预算是装
// 配常量,不是本机工具事实(zfs classBudgets 同款形状)。快照类不消费
// 本表(快照链不经聚合通道),词表外类 ClassBudget 如实 ok=false。
var classBudgets = map[string]time.Duration{}

// ClassBudget 返回本 Provider 命令类的执行预算(naslo-0o2m 两进程装配:
// Core 侧聚合通道按它给投递呼叫定预算;类不在本 Provider 词表 = ok=false)。
// 与 executil 注册表解耦:通道侧进程不必装 btrfs 工具也能拿到同一份预算
// 常量。
func ClassBudget(class string) (time.Duration, bool) {
	budget, ok := classBudgets[class]
	return budget, ok
}

// RegisterClasses 登记本 Provider 的全部命令类(按类名幂等;工具缺席跳过)。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name string, args executil.ArgvPolicy) {
		classBudgets[name] = 15 * time.Second
		if t.Btrfs == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        t.Btrfs,
			Args:       args,
			Timeout:    15 * time.Second,
			CancelSafe: true,
		})
		registered = append(registered, name)
	}
	reg(ClassFSShow, executil.ExactArgs("filesystem", "show", "--raw"))
	reg(ClassFSUsage, pathArgPolicy("filesystem", "usage", "--raw"))
	reg(ClassFSDf, pathArgPolicy("filesystem", "df", "--raw"))
	reg(ClassSubvolList, pathArgPolicy("subvolume", "list"))
	registered = append(registered, RegisterEffectClasses(t)...)
	registered = append(registered, RegisterSnapshotClasses(t)...)
	return registered
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}
