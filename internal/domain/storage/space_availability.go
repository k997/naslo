// 空间可用性折叠(naslo-6jw;architecture.md §3.2/§5.1:可用性
// Available|Unavailable|Unknown 三态,Unknown 是观察缺失或过期,不是第三
// 种管理关系)。
//
// 本文件是 devicesweep→capacity→ObserveSpace 链的域半边,补齐票据深挖
// 注记指名的两个缺口:
//
//   - MountOfSpace 做「空间→挂载点解析」:从一笔已结算扫描里选出承载
//     绑定路径的挂载,取其 statfs 双轴投影作为空间的判定输入。嵌套空间
//     各自解析到自己的承载挂载(轴归属互不串);聚合空间(mergerfs 等)
//     解析到聚合挂载本身——后端在自己挂载点上报告的聚合数字就是该空间
//     的真实轴,不另发明聚合公式;同一文件系统的多挂载共享 superblock,
//     哪个挂载被选中判定的都是同一组数字。
//
//   - FoldSpaceAvailability 把判定输入折成可用性词表:双轴独立判定经
//     SpaceGate 滞回门(capacity.go,纯函数零复制),确证 I/O 错误覆盖为
//     Unavailable——Unknown 从不覆盖已确证的故障,反之确证故障也不被
//     「轴读数健康」撤销(IOErrorsObserved 是独立事实腿)。
//
// 解析按记录形状的字面前缀比对,不做路径规范化、不解析符号链接、不发明
// join(与 space_topology 的点对判定、delete_guard 的 pathUnderAnchor
// 同一纪律):绑定行的 Path 是纳管/导入时刻记录的访问位置,挂载表记录
// 的是内核解析结果,两者都是字面事实。身份腿(fs_uuid→设备→挂载)刻意
// 缺席:台账的 Judged 集只含顶层整盘(devicecandidate.go),分区文件系统
// 的 uuid 不在其中——一条只覆盖整盘的「身份通道」会冒充完整覆盖;绑定
// 路径缺席的空集与 quota_walker 的 SPACE_NO_BINDING_PATH 是同一缺席事实
// (无可解析宿主位置,Unknown,不虚构)。
//
// 已知边界(如实声明,不假装钉死):绑定路径形如挂载点而该后端被带外
// 卸载时,解析会落到承载挂载点目录的上级文件系统(通常是根 fs)——此时
// 可用性折叠的是「该路径当前所在文件系统」的水位;「空间不再位于其记录
// 位置」的检出归位置/CHANGED 呈现轴(LocationEvidence 参与的呈现判定),
// 不归可用性轴。发现≠导入≠管理:External 无绑定空间不进折叠(调用方
// 跳过,连 Unknown 都不必写——行初值就是 Unknown)。
package storage

import (
	"strings"
)

// MountOfSpace 从一笔已结算扫描为绑定行选出承载挂载的判定输入:
// MountPoint 是绑定路径前缀(或相等)的最深挂载,mountinfo 顺序里首个
// 最深者胜(确定性)。返回的 ObservedMountSpace 是该挂载的 statfs 投影;
// 挂载在册而 statfs 缺席时返回零值投影与 true(缺席参与折叠,不静默
// 剔除)。绑定路径为空/非绝对,或没有任何在册挂载承载它,返回 false
// ——空集在折叠里是 NO_OBSERVED_MOUNT(Unknown),不是 0,更不是健康。
func MountOfSpace(b Binding, scan CommittedScan) (ObservedMountSpace, bool) {
	path := strings.TrimSpace(b.Path)
	if !strings.HasPrefix(path, "/") {
		return ObservedMountSpace{}, false
	}
	best := -1
	for i, m := range scan.Mounts {
		if m.MountPoint == "" || !mountCarries(m.MountPoint, path) {
			continue
		}
		if best < 0 || len(m.MountPoint) > len(scan.Mounts[best].MountPoint) {
			best = i
		}
	}
	if best < 0 {
		return ObservedMountSpace{}, false
	}
	carrier := scan.Mounts[best]
	if carrier.Space == nil {
		return ObservedMountSpace{}, true
	}
	return *carrier.Space, true
}

// mountCarries 报告挂载点是否承载路径(相等或为其祖先)。根挂载("/",
// pathUnderAnchor 的 anchor+"/" 拼接对它失效)承载一切绝对路径。
func mountCarries(mountPoint, path string) bool {
	if mountPoint == "/" {
		return strings.HasPrefix(path, "/")
	}
	return pathUnderAnchor(path, mountPoint)
}

// SpaceAvailabilityFold 是一次空间可用性折叠的完整发布:Availability 是
// 可用性词表(storage_spaces CHECK 词汇),Bytes/Inodes 是两轴经滞回门
// 之后的发布事实(消费方直接渲染 reason/detail,不重推物理),IOErrors
// 报告本拍是否由确证 I/O 错误覆盖为 Unavailable。
type SpaceAvailabilityFold struct {
	Availability string
	Bytes        SpaceFact
	Inodes       SpaceFact
	IOErrors     bool
}

// FoldSpaceAvailability 把空间的挂载判定输入折成可用性词表。mounts 为空
// = 无承载挂载(后端未挂载/已拔除/绑定无路径):双轴按 NO_OBSERVED_MOUNT
// 降 Unknown(capacity.go 的空集语义),不冒充任何一边。wasFalse 是「故
// 障在册」的调用方声明(装配从空间行现行 availability 派生:单一事实源,
// 重启后恢复滞回只会更慢不会更快——fail closed 与 SpaceGate 的进程内
// streak 纪律同向)。门永远消费双轴读数(streak 反映轴证据的连续性);
// 确证 I/O 错误在门后覆盖发布态为 Unavailable。
func FoldSpaceAvailability(mounts []ObservedMountSpace, w SpaceWatermarks, bytes, inodes *SpaceGate, wasFalse bool) SpaceAvailabilityFold {
	bytesReading := ReadBytesAxis(mounts, w)
	inodesReading := ReadInodesAxis(mounts, w)
	bytesFact := bytes.Apply(bytesReading, wasFalse, w.RecoveryConfirmations)
	inodesFact := inodes.Apply(inodesReading, wasFalse, w.RecoveryConfirmations)
	out := SpaceAvailabilityFold{
		Availability: AvailabilityFromCapacity(bytesFact.State, inodesFact.State),
		Bytes:        bytesFact,
		Inodes:       inodesFact,
	}
	if IOErrorsObserved(mounts) {
		out.IOErrors = true
		out.Availability = AvailabilityUnavailable
	}
	return out
}
