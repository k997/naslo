package helper

// 盲挂占位词表(naslo-te0,docs/lessons/storage.md §8):`zfs mount` 这类
// 后端原生挂载会"盲挂"——自动把数据集挂到其 mountpoint,遮蔽占位目录
// 的内容,无回退、无拒绝。产品链面必须在执行侧与领域侧用同一词表拒绝
// 盲挂:本文件是唯一的定义源,helper 动作族与 internal/domain/storage
// 都 import 这里,不存在第二份可漂移的清单。

// ReasonBlindMountForbidden 是两侧共用的拒绝 token:helper 动作族与
// 领域持久化流对盲挂类型给出的稳定 reason(mount 族在封闭词表外的
// 防线,fstab 词表与落盘前置共享本 token)。
const ReasonBlindMountForbidden = "BLIND_MOUNT_FORBIDDEN"

// BlindMountFSTypes 是禁止盲挂的文件系统类型封闭词表:这些类型的挂载
// 由后端自身发起(mount(8) 路径不适用于它们),挂载会无条件遮蔽目标处
// 已有内容,因此既不得经 mount.add 下发,也不得作为 fstab 持久化条目
// 落盘。扩表是代码变更,不是运行时输入(词表=安全边界陈述)。
var BlindMountFSTypes = []string{"zfs"}

// BlindMountForbidden 报告一个文件系统类型是否属于禁止盲挂词表。
// helper 侧(mount/fstab 动作族的 Validate 防线)与领域侧(mount 持久化
// 的落盘前置拒绝)共用这一个判定函数——词表两侧同源。
func BlindMountForbidden(fsType string) bool {
	for _, forbidden := range BlindMountFSTypes {
		if fsType == forbidden {
			return true
		}
	}
	return false
}
