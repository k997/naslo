package lvm

// 命令面:pvs/vgs/lvs 三个只读报告类(executil 编译期命令类,argv 白名单
// 钉死;注册姿势与 nfs/smb 同规,跨 Provider 不互 import)。三类全部
// CancelSafe=true:纯只读报告,杀进程不留下任何可观察副作用。
//
// 冻结 argv 向量即 2026-10-06 实测钉死的字段集(doc.go):字段词表是解析
// 契约的一半,报告 JSON 是另一半。--units b + 字符串值带 B 后缀的形态由
// 解析器统一消化。

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassPVReport = "lvm.pvs.report"
	ClassVGReport = "lvm.vgs.report"
	ClassLVReport = "lvm.lvs.report"
)

// 冻结字段向量(2026-10-06 实测;无效字段 = 空 report + log 转储,见 doc.go)。
const (
	pvFields = "pv_name,pv_uuid,vg_name,pv_size,pv_free,pv_attr,pv_fmt,dev_size"
	vgFields = "vg_name,vg_uuid,vg_size,vg_free,lv_count,pv_count,vg_attr"
	lvFields = "lv_name,vg_name,lv_uuid,lv_size,lv_attr,lv_layout,segtype,lv_path,lv_dm_path"
)

// 每类的子进程预算:本地报告读出,宽裕即可。
const reportTimeout = 10 * time.Second

// classBudgets 是命令类 → 执行预算的产品常量表:reg()(本文件与
// commands_effect.go 两处)在登记时同步钉入(预算单源——RegisterClasses
// 与 ClassBudget 消费同一份记录;naslo-0o2m 跨进程装配的通道侧按它给
// 投递呼叫定预算),工具缺席只跳过 executil 注册,不注销预算:预算是装
// 配常量,不是本机工具事实(zfs classBudgets 同款形状)。
var classBudgets = map[string]time.Duration{}

// ClassBudget 返回本 Provider 命令类的执行预算(naslo-0o2m 两进程装配:
// Core 侧聚合通道按它给投递呼叫定预算;类不在本 Provider 词表 = ok=false)。
// 与 executil 注册表解耦:通道侧进程不必装 lvm 工具也能拿到同一份预算常量。
func ClassBudget(class string) (time.Duration, bool) {
	budget, ok := classBudgets[class]
	return budget, ok
}

// reportArgs 是三个类共用的 argv 形态(ExactArgs 钉死)。
func reportArgs(fields string) []string {
	return []string{"--reportformat", "json", "--units", "b", "-o", fields}
}

// Tools 是命令类绑定的绝对路径集(装配期注入;空 = 工具缺席,类不注册)。
// 读面 PVS/VGS/LVS(commands.go)+ 效应面八工具(commands_effect.go),
// 全部 sbin 族解析(lvm2 的每个动词都是独立二进制/符号链接)。pvremove
// 刻意不在工具面:拆卸保留 PV 签名(devicecandidate 复核依据),不渲染。
type Tools struct {
	PVS string
	VGS string
	LVS string

	PVCreate string
	VGCreate string
	LVCreate string
	VGChange string
	VGExtend string
	LVExtend string
	LVRemove string
	VGRemove string
}

// DefaultTools 解析全部工具到绝对路径(sbin 族,先 PATH 再标准安装点;
// smb/nfs 同款先例,跨 Provider 不互 import,逐字裁剪)。
func DefaultTools() Tools {
	return Tools{
		PVS: lookSbin("pvs"), VGS: lookSbin("vgs"), LVS: lookSbin("lvs"),

		PVCreate: lookSbin("pvcreate"), VGCreate: lookSbin("vgcreate"),
		LVCreate: lookSbin("lvcreate"), VGChange: lookSbin("vgchange"),
		VGExtend: lookSbin("vgextend"), LVExtend: lookSbin("lvextend"),
		LVRemove: lookSbin("lvremove"), VGRemove: lookSbin("vgremove"),
	}
}

// lookSbin 解析 sbin 族工具:PATH 优先,回落 /usr/sbin 与 /sbin(只接受
// 存在且可执行的普通文件,解析结果恒为绝对路径)。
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

// RegisterClasses 登记本 Provider 的全部命令类(按类名幂等;空路径跳过)。
// 只读报告类在本文件;效应类经 RegisterEffectClasses(commands_effect.go)
// 同批注册。
func RegisterClasses(t Tools) []string {
	var registered []string
	reg := func(name, bin string, args []string) {
		classBudgets[name] = reportTimeout
		if bin == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        bin,
			Args:       executil.ExactArgs(args...),
			Timeout:    reportTimeout,
			CancelSafe: true,
		})
		registered = append(registered, name)
	}
	reg(ClassPVReport, t.PVS, reportArgs(pvFields))
	reg(ClassVGReport, t.VGS, reportArgs(vgFields))
	reg(ClassLVReport, t.LVS, reportArgs(lvFields))
	registered = append(registered, RegisterEffectClasses(t)...)
	return registered
}

// init 在导入期按 PATH 解析注册命令类(编译期注册表姿势);解析不到的类
// 不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
func init() {
	RegisterClasses(DefaultTools())
}
