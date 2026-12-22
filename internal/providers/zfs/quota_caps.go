package zfs

// 空间层配额能力签字(internal/domain/storage/quota.go 的
// SpaceQuotaCapabilities 端口;naso-0t4.3 面):ZFS 数据集 quota 是后端
// 原生强制的空间上界(含后代与快照;quota.go 注释「Space 层只有后端原生
// 强制一种真实语义(ZFS)」的本实现)。签字与执行分开:签字面只声明
// "provider 绑定身份是 zfs + 执行端口在位"两个事实,不伪造执行证据;
// 执行面的写后读回核验在 ops.go QuotaSet。
//
// 接线前置(naslo-3nzv 裁决,轻量侧):签字判据除 zfs 绑定身份外,必须
// 以 SPACE 层执行端口(storage.SpaceQuotaEnforcement)在位为前提——
// 「签字了但没人执行」= NAS 元数据声明已限而后端未限,违反
// architecture.md §5.1「两套真相禁止」。因此 Caps 只能经 NewCaps 与
// 执行端口同源构造;零值 Caps(执行腿缺席)对一切 provider 不签字,
// 被装配接进 storage.SetSpaceQuotaCapabilities 后 SPACE 层登记保持
// typed UNSUPPORTED,不虚构空间层配额能力(纪律 5/7)。执行端口的
// 登记管线驱动(SetQuota 事务外设限/撤限 + 读回收据)随 naslo-0t4.3
// 的装配转正同批实装——届时 NewCaps 收到的执行端口由域面驱动,本文件
// 只持有它作为签字前置的存在证明。
//
// 装配:接线随 naslo-0t4.3 的装配转正同批;当前生产未接线,SPACE 层
// 配额在产品路径恒 UNSUPPORTED。

import (
	storage "naslo/internal/domain/storage"
)

// Caps 是本 Provider 的空间层能力签字。零值不可用(不签字);经 NewCaps
// 与执行端口同源构造。
type Caps struct {
	// enforce 是执行端口在位的构造期证明(签字前置,naslo-3nzv)。本类型
	// 绝不调用它——驱动归域 SetQuota 的 SPACE 分支(0t4.3 实装);这里
	// 只以非空作为「执行腿已装配」的事实依据。
	enforce storage.SpaceQuotaEnforcement
}

// NewCaps 构造签字面:执行端口必须已装配(构造期强制接线前置)。
func NewCaps(enforce storage.SpaceQuotaEnforcement) Caps {
	return Caps{enforce: enforce}
}

// SupportsSpaceQuota 实现 storage.SpaceQuotaCapabilities:执行腿在位时
// 仅对 zfs 绑定签字;执行腿缺席(零值/未接线)一律不签字。
func (c Caps) SupportsSpaceQuota(provider string) bool {
	return c.enforce != nil && provider == storage.BackendZFS
}
