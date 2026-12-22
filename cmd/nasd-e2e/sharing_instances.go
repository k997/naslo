//go:build linux

package main

// sharing_instances.go — 桌面 harness 的实例读面(api.SharingInstancesSurface
// 的罐头实现;共享 UI 内部化 naslo-0jxys/naslo-8rwsk 的前置事实)。
//
// 单进程 harness 没有真实 nas-manager 装配,manager namespace 是罐头
// (harness.go 的 /api/v1/manager/* 声明):SharingDeps.Instances 缺席时
// 实例级路由不挂载(nil 门控纪律),`GET /api/v1/sharing/instances` 404,
// 共享绑定表单的协议下拉落诚实空态——「导入→开 SMB/NFS」的 UI 全链腿
// (storage-sharing.spec)无从起步。本实现把登记清单按生产的投影语义
// 接上:provider_instances 表(seedSharingInstances 经产品写入路径
// instance.Register 播种)+ instance.List 单点读。
//
// 诚实边界(与 internal/managercore/sharinginstances.go 的生产实现同词):
//   - List 是纯登记投影:行序由 ListInstanceRegistrations 单点钉死,空库
//     如实 [](make 空切片,wire 上是 [] 不是 null);清单是本机登记行,
//     不是发现结果。
//   - InstanceImpact 只答已知事实:未知实例 typed NOT_FOUND 透传,动作词
//     表外 typed SCHEMA_INVALID;本装配没有任何已接线协议面,受影响资源
//     清单如实陈述这一句(静态面),不猜内部形状、不编造条数——与生产
//     「面未接线」分支同一句式。
import (
	"context"
	"fmt"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// harnessSharingInstances 是罐头 manager 面的实例读面:库即全部事实。
type harnessSharingInstances struct {
	db *sqlite.DB
}

// 编译期钉:满足 api 的消费者侧接口(List + InstanceImpact 缺一不可,
// 不存在「清单方法缺失」的静默形态)。
var _ api.SharingInstancesSurface = harnessSharingInstances{}

// List 投影登记行(与生产 managerSharingInstances.List 同一映射,逐字段)。
func (h harnessSharingInstances) List(ctx context.Context) ([]api.SharingInstanceListView, error) {
	recs, err := instance.List(ctx, h.db)
	if err != nil {
		return nil, err
	}
	views := make([]api.SharingInstanceListView, 0, len(recs))
	for _, rec := range recs {
		views = append(views, api.SharingInstanceListView{
			InstanceUID:    rec.UID,
			Provider:       rec.Provider,
			Creation:       string(rec.Creation),
			IdentityState:  string(rec.IdentityState),
			CreationMarker: rec.CreationMarker,
			CreatedAt:      jsonx.FormatTime(rec.CreatedAt),
			UpdatedAt:      jsonx.FormatTime(rec.UpdatedAt),
		})
	}
	return views, nil
}

// InstanceImpact 只答登记事实 + 动作词表;资源清单是静态的一句话(本装配
// 无已接线协议面),不派生、不编造。
func (h harnessSharingInstances) InstanceImpact(ctx context.Context, instanceUID, action string) (api.SharingInstanceImpactView, error) {
	rec, err := instance.Resolve(ctx, h.db, instanceUID)
	if err != nil {
		return api.SharingInstanceImpactView{}, err
	}
	a := instance.Action(action)
	if !instance.KnownAction(a) {
		return api.SharingInstanceImpactView{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("instance action %q is not in the vocabulary (config.apply, users.write, process.start, process.stop)", action),
			"field", "action")
	}
	imp := instance.Impact{
		InstanceUID: rec.UID,
		Provider:    rec.Provider,
		Action:      a,
		Affected: []string{
			fmt.Sprintf("the %s instance's shared management state (this assembly wires no provider face for provider %q)", rec.Provider, rec.Provider),
		},
		Reason: "the canned harness serves the registry rows only: no live provider face is wired, so the checklist is the static face and the registry row is the whole fact",
	}
	if err := imp.Validate(); err != nil {
		return api.SharingInstanceImpactView{}, err
	}
	return api.SharingInstanceImpactView{
		InstanceUID: imp.InstanceUID,
		Provider:    imp.Provider,
		Action:      action,
		Affected:    imp.Affected,
		Reason:      imp.Reason,
	}, nil
}
