package btrfs

// 效应命令类:mkfs.btrfs(创建效应)、device scan(导入/纳管)、
// device add/delete(扩缩修改)。executil 编译期命令类,argv 白名单
// 钉死;只读观察类在 commands.go,本文件不改它们。
//
// 纪律与词形出处(纪律 9;2026-10-07 实机钉死腿,特权容器 root
// btrfs-progs + 回环盘实建 raid1/single;逐字输出存本包 testdata/
// btrfs-effect-*.txt):
//   - mkfs.btrfs 恒 `-d <profile> -m <profile> <members...>`,profile
//     词表 {single, raid1}(域布局词 BTRFS_SINGLE/BTRFS_RAID1;RAID10
//     不保证任意双盘、RAID56 长期不稳定——域不出,argv 层同拒);
//     零强制旗标(-f 没有渲染路径):对已带 btrfs 签名的成员的确定性
//     拒绝是诚实回答(实机非零退出形态 testdata 在案);
//   - device scan <members...> = 导入/纳管词形(内核注册 btrfs 超块;
//     幂等注册);
//   - device add/delete <member> <path> = 挂载点上的扩缩修改(删除
//     受占用拒绝——内核的诚实回答,永不 -f);
//   - 全部 CancelSafe=false:元数据/段树写入的清场范围 kill 后不可证
//     (EXEC_UNCERTAIN,先观察,纪律 4/6);预算 10 分钟(大阵列段
//     写入与 add 的块组分配)。

import (
	"fmt"
	"strings"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassFSMkfs       = "btrfs.mkfs.fs"
	ClassDeviceScan   = "btrfs.device.scan"
	ClassDeviceAdd    = "btrfs.device.add"
	ClassDeviceDelete = "btrfs.device.delete"
)

// mkfsProfiles 是 mkfs.btrfs 的 profile 封闭词表(域布局词映射在
// effects.go;词表外 profile 在 argv 层拒绝——RAID10/RAID56 不出,
// 与域词表同表)。数据与元数据 profile 恒一致(产品词形;异形 profile
// 是容量/保护语义漂移,不开放)。
var mkfsProfiles = map[string]bool{"single": true, "raid1": true}

// validMemberRef 钉成员盘词形:稳定 by-id/by-path 引用(zfs 同规,独立
// 实现),非空、有界、无空白。
func validMemberRef(p string) bool {
	if p == "" || len(p) > 4096 {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// validMembers 校验成员引用参数表(≥1、词形、无重复)。
func validMembers(members []string) error {
	if len(members) == 0 {
		return fmt.Errorf("btrfs: effect requires at least 1 member device, got none")
	}
	seen := map[string]bool{}
	for i, m := range members {
		if !validMemberRef(m) {
			return fmt.Errorf("btrfs: device %d %q is not a stable by-id/by-path identity", i, m)
		}
		if seen[m] {
			return fmt.Errorf("btrfs: device %d %q repeats in the device list", i, m)
		}
		seen[m] = true
	}
	return nil
}

// mkfsArgs 渲染创建 argv:-d <prof> -m <prof> <members...>(纯函数;
// validateMkfsArgs 是它的 argv 层镜像,钉测锁死同形)。
func mkfsArgs(profile string, members []string) ([]string, error) {
	if !mkfsProfiles[profile] {
		return nil, fmt.Errorf("btrfs: profile %q is outside the product vocabulary (single/raid1)", profile)
	}
	if err := validMembers(members); err != nil {
		return nil, err
	}
	return append([]string{"-d", profile, "-m", profile}, members...), nil
}

// validateMkfsArgs 是创建类的 argv 白名单策略(渲染函数的镜像校验;
// 零 -f 渲染路径——强制旗标在词形层不可表达)。
func validateMkfsArgs(args []string) error {
	if len(args) < 5 || args[0] != "-d" || args[2] != "-m" {
		return fmt.Errorf("argv must be [-d <profile> -m <profile> <devices...>], got %q", args)
	}
	if args[1] != args[3] {
		return fmt.Errorf("data/metadata profiles must match (product form), got %q/%q", args[1], args[3])
	}
	if !mkfsProfiles[args[1]] {
		return fmt.Errorf("btrfs: profile %q is outside the product vocabulary (single/raid1)", args[1])
	}
	return validMembers(args[4:])
}

// RegisterEffectClasses 登记本 Provider 的效应命令类(与只读类同规:
// 按类名幂等;工具缺席跳过)。
func RegisterEffectClasses(t Tools) []string {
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

	const effectBudget = 10 * time.Minute
	reg(ClassFSMkfs, t.MkfsBtrfs, effectBudget, validateMkfsArgs)
	reg(ClassDeviceScan, t.Btrfs, effectBudget, func(args []string) error {
		if len(args) < 3 || strings.Join(args[0:2], " ") != "device scan" {
			return fmt.Errorf("argv must be [device scan <devices...>], got %q", args)
		}
		return validMembers(args[2:])
	})
	reg(ClassDeviceAdd, t.Btrfs, effectBudget, validateDeviceVerbArgs("add"))
	reg(ClassDeviceDelete, t.Btrfs, effectBudget, validateDeviceVerbArgs("delete"))
	return registered
}

// validateDeviceVerbArgs 是 device add/delete 的 argv 白名单策略
// ([device <verb> <device> <mountpoint>]):成员词形 + 挂载点绝对路径词形。
// 纯函数(不碰环境/文件系统);命名导出给策略层钉测直呼(naslo-w7fdr)。
func validateDeviceVerbArgs(verb string) executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != 4 || strings.Join(args[0:2], " ") != "device "+verb {
			return fmt.Errorf("argv must be [device %s <device> <mountpoint>], got %q", verb, args)
		}
		if !validMemberRef(args[2]) {
			return fmt.Errorf("btrfs: device %q is not a stable by-id/by-path identity", args[2])
		}
		if !validPathArg(args[3]) {
			return fmt.Errorf("btrfs: mountpoint %q is not an absolute bounded path", args[3])
		}
		return nil
	}
}

// validPathArg 钉挂载点参数词形:绝对、非空、有界、无控制字符。绝对前缀
// 是硬要求(naslo-w7fdr):相对路径按守护进程 cwd 解析,mountpoint 位参
// 与身份锚之间会多出一条请求之外的解析规则——效应目标必须能由请求字面
// 定位。
func validPathArg(p string) bool {
	if p == "" || len(p) > 4096 || p[0] != '/' {
		return false
	}
	return !strings.ContainsAny(p, "\x00\r\n")
}
