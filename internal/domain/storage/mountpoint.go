package storage

// mountpoint.go — 挂载点目录与属主的 ensure 腿(naslo-bt4m):mount 效应
// 落地的事实前提是挂载点目录在宿主上存在,产品空间写面的前提是挂载后
// fs 根 inode 的属主是服务用户——两半都经 helper 的 mountpoint.ensure
// 动作建立(管理根白名单走既有 -mount-root 围栏扩项;contentd 自身绝不
// 施展特权)。层级裁决:根目录属于部署自足(install.sh 预建 /srv/spaces
// 并赋 naslo 属主),<root>/<name> 叶子属于运行自足(本腿链内建立)。
// 效应幂等(缺席则建、属主已对则零写);失败 = typed 拒绝并带可操作原因
// (helper 的 reason token 与三态词经 Manager 腿逐字透传),绝不当作成功
// 继续——typed 拒绝时台账保持 PENDING,boot 对账(boot_fstab.go)或显式
// 重发按事实重新对账。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// mountpointEnsureApplies 报告本记录是否在 ensure 腿的辖域内:ensure 只
// 准备产品空间挂载点叶子(严格位于 SpacesMountRoot 之内的非聚合记录)。
//   - fuse.mergerfs 记录的挂载/属主语义归聚合创建链裁决(SettleMount 的
//     结算腿不重驱它的挂载,同一词形)——ensure 不替聚合发明属主事实;
//   - 挂载根外的记录(naslo-fe1p 钉扎前的外部世界、迁移暂挂点等)路径
//     归其既有管理者,ensure 不越权代建;
//   - 挂载根词形解析失败 = 装配缺陷,ensure 不适用(创建面构造器已对
//     该配置 typed 拒绝;这里是共享动词面的防御半边,不放大配置错误)。
func mountpointEnsureApplies(opts MountApplyOptions, rec MountRecord) bool {
	if rec.FSType == MergerfsFSType {
		return false
	}
	root, err := spacesMountRoot(opts)
	if err != nil {
		return false
	}
	return strings.HasPrefix(rec.MountPoint, root+"/")
}

// ensureMountpoint 执行一次 mountpoint.ensure(helper 命令面,与 fstab.add
// 同一通道同一姿势):属主参数取装配注入的服务用户数字 id;收据是效应侧
// 的写后读回事实(helper 面从锚定 fd 重读),本腿核对收据指向记录的挂载
// 点——指向别处的收据是效应面失真,typed 拒绝。对端 typed 拒绝(白名单
// 门/属主门/读回不认账)与通道三态词(DEPENDENCY_BLOCKED/OPERATION_
// UNCERTAIN)逐字透传。
func ensureMountpoint(ctx context.Context, opts MountApplyOptions, rec MountRecord) error {
	if opts.MountpointOwnerUID == nil || opts.MountpointOwnerGID == nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("mount %s: the mountpoint ensure leg requires the assembled service-user owner (MountpointOwnerUID/GID); a product-path mountpoint without an assembled owner is refused instead of skipped", rec.UID),
			"uid", rec.UID, "mountPoint", rec.MountPoint)
	}
	resultRaw, err := opts.Caller.Call(ctx, helper.ActionMountpointEnsure, helper.MountpointPayload{
		Target: rec.MountPoint,
		UID:    *opts.MountpointOwnerUID,
		GID:    *opts.MountpointOwnerGID,
	})
	if err != nil {
		return fmt.Errorf("storage: settle mount %s: mountpoint ensure: %w", rec.UID, err)
	}
	var result helper.MountpointResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mount %s: mountpoint ensure returned an unparseable receipt; the effect may have landed", rec.UID))
	}
	if result.Target != rec.MountPoint {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("mount %s: mountpoint ensure receipt names %s, not the recorded %s",
				rec.UID, result.Target, rec.MountPoint))
	}
	return nil
}
