package lvm

// 效应命令类:pvcreate/vgcreate/lvcreate(聚合创建)、vgchange(导入/
// 激活)、vgextend/lvextend(扩容修改)、lvremove/vgremove(拆卸)。
// executil 编译期命令类,argv 白名单钉死;只读报告类在
// commands.go,本文件不改它们。拆卸刻意不渲染 pvremove:PV 签名保留
// 在盘上是 devicecandidate 复核「曾入组」的依据(effects.go Remove 注释
// 同文)。
//
// 纪律与词形出处(纪律 9;2026-10-07 实机钉死腿,特权容器 root LVM
// 2.03 + 回环盘,逐字输出存 testdata/lvm-effect-*.txt):
//   - 全部 CancelSafe=false(kill = EXEC_UNCERTAIN——元数据写入范围
//     不可证,先观察,绝不盲重试,纪律 4/6);
//   - 零强制旗标(-f/--force 没有渲染路径):pvcreate 对带签名的盘的
//     确定性拒绝是诚实的回答,永不覆盖;
//   - lvcreate 恒 `--type linear -l 100%FREE -n <lv> <vg>`(域
//     LVM_LINEAR = 全空闲区间线性聚合;容量算术不进产品——LVM 自己
//     按 PE 结算);lvextend 恒 `-l +100%FREE`(扩容吃满新增空闲区间);
//   - 拆卸动词恒带 --yes(非交互确认;打开/占用中的 LV 由内核确定性
//     拒绝——--yes 只回答确认提问,不越过任何占用拒绝);
//   - 容器 quirk(doc.go 在案):无 udev 环境里 lvcreate 失败于
//     "wipe start of new LV"(exit 5,-Zn 绕开)。-Zn 是容器腿的观察
//     工作形态,不入产品词表——生产 udev 宿主不需要它,argv 白名单
//     因此拒绝 -Zn(testdata 两形都在案)。

import (
	"fmt"
	"strings"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassPVCreate = "lvm.pvcreate.device"
	ClassVGCreate = "lvm.vgcreate.group"
	ClassLVCreate = "lvm.lvcreate.linear"
	ClassVGChange = "lvm.vgchange.activate"
	ClassVGExtend = "lvm.vgextend.member"
	ClassLVExtend = "lvm.lvextend.free"
	ClassLVRemove = "lvm.lvremove.volume"
	ClassVGRemove = "lvm.vgremove.group"
)

// lvmLVName 是产品 LV 名常量(每个 VG 恰一个空间 LV;名字在 VG 命名
// 空间内,无跨组冲突)。
const lvmLVName = "data"

// validLVMName 是保守的 LVM 名字准入:≤127 字节,非空、非「.」「..」、
// 不以「-」开头(选项形拒),字符集 [A-Za-z0-9._+-]。
func validLVMName(name string) bool {
	if name == "" || len(name) > 127 || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_' || c == '-' || c == '.' || c == '+':
		default:
			return false
		}
	}
	return true
}

// validMemberRef 钉成员盘词形:稳定 by-id/by-path 引用(zfs 同规;跨
// Provider 不互 import,独立实现),非空、有界、无空白。
func validMemberRef(p string) bool {
	if p == "" || len(p) > 4096 {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// validDeviceArgs 校验成员引用参数表(≥1、词形、无重复)。
func validDeviceArgs(members []string) error {
	if len(members) == 0 {
		return fmt.Errorf("lvm: effect requires at least 1 member device, got none")
	}
	seen := map[string]bool{}
	for i, m := range members {
		if !validMemberRef(m) {
			return fmt.Errorf("lvm: device %d %q is not a stable by-id/by-path identity", i, m)
		}
		if seen[m] {
			return fmt.Errorf("lvm: device %d %q repeats in the device list", i, m)
		}
		seen[m] = true
	}
	return nil
}

// validVGLVPath 钉 <vg>/<lv> 词形。
func validVGLVPath(p string) bool {
	vg, lv, ok := strings.Cut(p, "/")
	return ok && validLVMName(vg) && validLVMName(lv)
}

// RegisterEffectClasses 登记本 Provider 的效应命令类(与 RegisterClasses
// 同规:按类名幂等;工具缺席跳过)。预算:元数据写入秒级、大盘偶发慢,
// 创建/扩容/拆卸 10 分钟;激活 5 分钟。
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
	reg(ClassPVCreate, t.PVCreate, effectBudget, func(args []string) error {
		return validDeviceArgs(args)
	})
	reg(ClassVGCreate, t.VGCreate, effectBudget, func(args []string) error {
		if len(args) < 2 || !validLVMName(args[0]) {
			return fmt.Errorf("argv must be [<vg> <device...>], got %q", args)
		}
		return validDeviceArgs(args[1:])
	})
	reg(ClassLVCreate, t.LVCreate, effectBudget, func(args []string) error {
		want := []string{"--type", "linear", "-l", "100%FREE", "-n", lvmLVName}
		if len(args) != len(want)+1 || strings.Join(args[0:len(want)], " ") != strings.Join(want, " ") {
			return fmt.Errorf("argv must be %q + <vg> (linear over all free extents), got %q", want, args)
		}
		if !validLVMName(args[len(want)]) {
			return fmt.Errorf("vg name %q is not a legal lvm name", args[len(want)])
		}
		return nil
	})
	reg(ClassVGChange, t.VGChange, 5*time.Minute, func(args []string) error {
		if len(args) != 2 || args[0] != "-ay" || !validLVMName(args[1]) {
			return fmt.Errorf("argv must be [-ay <vg>], got %q", args)
		}
		return nil
	})
	reg(ClassVGExtend, t.VGExtend, effectBudget, func(args []string) error {
		if len(args) != 2 || !validLVMName(args[0]) {
			return fmt.Errorf("argv must be [<vg> <device>], got %q", args)
		}
		return validDeviceArgs(args[1:])
	})
	reg(ClassLVExtend, t.LVExtend, effectBudget, func(args []string) error {
		if len(args) != 3 || args[0] != "-l" || args[1] != "+100%FREE" || !validVGLVPath(args[2]) {
			return fmt.Errorf("argv must be [-l +100%%FREE <vg/lv>], got %q", args)
		}
		return nil
	})
	reg(ClassLVRemove, t.LVRemove, effectBudget, func(args []string) error {
		if len(args) != 2 || args[0] != "--yes" || !validVGLVPath(args[1]) {
			return fmt.Errorf("argv must be [--yes <vg/lv>], got %q", args)
		}
		return nil
	})
	reg(ClassVGRemove, t.VGRemove, effectBudget, func(args []string) error {
		if len(args) != 2 || args[0] != "--yes" || !validLVMName(args[1]) {
			return fmt.Errorf("argv must be [--yes <vg>], got %q", args)
		}
		return nil
	})
	return registered
}

// effectArgvOf 是钉测用的渲染小面(类名 → argv;纯函数,与各白名单
// 策略镜像,钉测锁死同形)。仅覆盖本文件注册的类。
func effectArgvOf(class, vg string, members []string) ([]string, error) {
	switch class {
	case ClassPVCreate:
		if err := validDeviceArgs(members); err != nil {
			return nil, err
		}
		return append([]string(nil), members...), nil
	case ClassVGCreate:
		if !validLVMName(vg) {
			return nil, fmt.Errorf("vg name %q is not a legal lvm name", vg)
		}
		if err := validDeviceArgs(members); err != nil {
			return nil, err
		}
		return append([]string{vg}, members...), nil
	case ClassLVCreate:
		if !validLVMName(vg) {
			return nil, fmt.Errorf("vg name %q is not a legal lvm name", vg)
		}
		return []string{"--type", "linear", "-l", "100%FREE", "-n", lvmLVName, vg}, nil
	case ClassVGChange:
		if !validLVMName(vg) {
			return nil, fmt.Errorf("vg name %q is not a legal lvm name", vg)
		}
		return []string{"-ay", vg}, nil
	case ClassVGExtend:
		if len(members) != 1 {
			return nil, fmt.Errorf("vgextend renders exactly one new member, got %d", len(members))
		}
		if err := validDeviceArgs(members); err != nil {
			return nil, err
		}
		return []string{vg, members[0]}, nil
	case ClassLVExtend:
		return []string{"-l", "+100%FREE", vg + "/" + lvmLVName}, nil
	case ClassLVRemove:
		return []string{"--yes", vg + "/" + lvmLVName}, nil
	case ClassVGRemove:
		return []string{"--yes", vg}, nil
	}
	return nil, fmt.Errorf("lvm: unknown effect class %q", class)
}
