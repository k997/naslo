package main

// 聚合通道的类装配（naslo-yxcjw）：internal/helper 不 import executil（archtest
// 规则 f 的传递升级钉住——executil 自持 os/exec，helper 的依赖闭包携带它即
// 重新在 root 进程里开出第二执行面）。本文件是规格交付的唯一边界：组合根在
// 装配期从 executil 编译期注册表 Lookup 产物逐字段拷贝成 helper.AggClass，
// helper 只消费值，不消费执行器。
//
// 类清单是封闭表（顺序即 boot 日志顺序；与 managercore 的 aggClassWhitelist
// 同一产品面，两侧各自持有常量以避免 cmd 与内部包互相 import）。只有表内
// 名字会被拷贝——调用方（flags/payload）永远不能新增类；表外类即使被某个
// provider 的 init() 注册进 executil，也不会进入 helper 的动作族。
//
// 纪律 10：只开冗余创建/销毁/boot 对账链实际呼叫的命令（无消费者的面不开）。

import (
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/btrfs"
	"naslo/internal/providers/lvm"
	"naslo/internal/providers/mdadm"
	"naslo/internal/providers/mergerfs"
	"naslo/internal/providers/zfs"
)

// aggClassWhitelist 是 agg 动作族可绑定的全部命令类（封闭表，唯一来源）。
// zfs 数据集创建/挂载两类只在数据集围栏在场时进入（无围栏的 zfs 挂载面
// 不开放，naslo-mwf8q）；是否进入由 assembleAggClasses 按 datasetFence 裁决。
var aggClassWhitelist = []string{
	btrfs.ClassFSMkfs, btrfs.ClassFSShow,
	mdadm.ClassCreate, mdadm.ClassDetailRead,
	lvm.ClassPVCreate, lvm.ClassVGCreate, lvm.ClassLVCreate,
	lvm.ClassPVReport, lvm.ClassVGReport, lvm.ClassLVReport,
	mergerfs.ClassMount,
	zfs.ClassPoolCreate, zfs.ClassPoolGet,
	zfs.ClassDatasetCreate, zfs.ClassDatasetGet, zfs.ClassDatasetMount,
	// zfs 销毁链两类(naslo-yoj9):zpool status 只读(成员表作用域证据)与
	// zpool destroy(池销毁效应;argv 携池名不携设备引用,空成员证据集与
	// 数据集类同形自洽——成员擦除走 disk.wipe 族,不经 agg 通道)。destroy
	// 类另带内容身份前门(naslo-hqxve):payload 必携域面确认的池 GUID,
	// spawn 前经 zpool.get.read 只读探针精确比对(组合根恒注入
	// PoolDestroyFence——带 destroy 类的装配不带前门是被禁止的形状)。与
	// 创建链五类分开登记:销毁链可用性不进创建能力声明(aggChainClasses),两链
	// 独立诚实缺席。
	zfs.ClassPoolStatus, zfs.ClassPoolDestroy,
	// zfs boot 对账腿两类(naslo-hrw3;缺类由 naslo-pt2s VM 轮 2026-10-21
	// 实机首钉抓获:zpool.import.pool 在册而其 fence 的 zfs.list.read 缺席,
	// boot 导入恒 OPERATION_UNCERTAIN——围栏是导入效应的组成腿,同批登记):
	// zpool import(池导入效应;argv 携 -d 成员分区 by-id 引用,通道成员证据
	// 门逐成员核验)+ zfs list -r(导入 -N fence 的零挂载复核读,ImportPool
	// 消费)。与创建链五类分开登记同因:boot 链可用性不进创建能力声明。
	zfs.ClassPoolImport, zfs.ClassDatasetList,
}

// aggClassLookup 是 executil.Lookup 的函数形状（测试注入替身，验证拷贝
// 逐字段与缺席类跳过；生产即 executil.Lookup）。
type aggClassLookup func(name string) (executil.Class, bool)

// assembleAggClasses 把白名单类的注册表规格逐字段拷贝成 helper 侧规格：
// Bin/argv 策略/预算/读写性单源不变（同一策略函数对象，两侧词形零漂移），
// 执行缝只在 helper.AggTools.Runner 一处。工具缺席（Lookup 无此名）的类
// 静默跳过——对应动作不注册（诚实缺席）。围栏缺席时 zfs 数据集创建/挂载
// 两类不进入（无围栏的挂载面不开放）。
func assembleAggClasses(lookup aggClassLookup, fence *helper.AggDatasetFence) []helper.AggClass {
	out := make([]helper.AggClass, 0, len(aggClassWhitelist))
	for _, name := range aggClassWhitelist {
		if fence == nil && (name == zfs.ClassDatasetCreate || name == zfs.ClassDatasetMount) {
			continue
		}
		class, ok := lookup(name)
		if !ok {
			continue
		}
		out = append(out, helper.AggClass{
			Name:       class.Name,
			Bin:        class.Bin,
			Args:       class.Args,
			Timeout:    class.Timeout,
			CancelSafe: class.CancelSafe,
		})
	}
	return out
}
