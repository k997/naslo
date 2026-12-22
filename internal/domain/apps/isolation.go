package apps

// isolation.go — 跨应用隔离的拒启缝(naslo-b6o;架构 §7 用户 2026-10-06
// 裁决,docs/architecture.md「不同应用的容器网络默认互不可达……」段逐字):
//
//	「规则随应用网络生命周期变更并读回确认,不能确认隔离时拒绝启动。」
//
// # 拒启语义的推导(四步,全部回扣裁决原文)
//
//  1. 「规则随应用网络生命周期变更」——规则投放点在应用网络存在之后:
//     策展 compose 的唯一应用网(<project>_app)由 compose Up 创建,子网
//     只能从引擎读回(不从声明转抄,integrations/*/network_isolation_test.go
//     的纪律)。因此「Up 之后确认」是 Docker 部署面的物理次序,不是
//     产品选择;本缝就是这次序的承载面。
//  2. 「读回确认」——生产仅支持 rootful Docker(tp9):启动前读回项目独立
//     bridge、driver 与 IPAM,并受真实 Docker 跨网契约约束。执行失败、
//     读回不可得、事实不符一律 typed DEPENDENCY_BLOCKED,exit 0/stdout
//     都不是证据。rootless Podman 的 appnet 实现由独立测试/VM 覆盖,
//     不接入生产生命周期;engineGate 对 Podman shim typed 拒绝。
//  3. 「不能确认隔离时拒绝启动」——被拒绝的是「启动」这个产品动词的
//     成立,不是授予自动拆除权:裁决没有授权 Up 后失败即回滚(拆除是
//     独立动词,自带三态契约;对刚落地的运行状态自动执行破坏性动作,
//     是在「结果不明」上扩大破坏面,违背原则 4)。因此联动形态 =
//     compose Up 照常执行,Ensure 失败后本次启动以 typed
//     DEPENDENCY_BLOCKED 拒绝:容器运行事实(Services 读回)与拒启事实
//     (Err)在同一回执里同时如实呈报,不折算、不回滚。产品面上该应用
//     不得被呈现为「已启动」——消费方(drive/Start 的调用链)以 Err 为准。
//  4. 幂等面:每次 Up 都重新确认隔离。stop 后再 start、升级后的启动都
//     过同一缝——「随生命周期变更」由重读成立,无独立规则维护通道。
//
// # 装配现状
//
// 生产装配(cmd/nasd(已退役,naslo-mht4)/appswiring.go)经 apps.NewIsolationRuntime 注入
// Config.Runtime。生产仅支持 Docker(tp9):ensure 读回项目独立 bridge 与
// IPAM,并依靠 Docker 管理的跨 bridge 隔离契约；Podman shim 在 engineGate
// typed 拒绝。appnet 的 rootless Podman nftables 执行面由独立测试/VM
// 覆盖,不接入生产生命周期。Up/Start/升级后启动都过同一拒启缝。依据
// naslo-6xx.7 用户裁决及 naslo-temb(2026-10-08)的 Docker 接线。

import (
	"context"
	"fmt"

	"naslo/internal/errs"
)

// IsolationEnsure 是隔离确认缝(consumer-side 函数缝,装配注入):对一
// 个应用的 compose 项目确认跨应用隔离；实现按引擎读取事实并执行对应
// 的隔离确认。任何失败都是 typed DEPENDENCY_BLOCKED。nil 缺席在构造处
// typed 拒绝(能力不完整的拒启缝不装配,原则 7)。
type IsolationEnsure func(ctx context.Context, appID string) error

// IsolationRuntime 是隔离门控的 Runtime 装饰器:Down/Ps 原样透传(隔离
// 是启动时性质;停止/观察不改变 Docker 引擎拥有的 bridge 规则);Up 在
// 读回证明启动结局(Known=true 且无确定失败)之后执行隔离确认——
//
//   - 确认通过:回执原样(已证明的结局不被二次修饰);
//   - 确认失败:回执保留观察事实(Known、Services),Err 换成本缝的
//     typed DEPENDENCY_BLOCKED(cause 携带引擎确认原因)——「已观察的
//     确定失败」的三值形状,启动被拒;
//   - Up 本身不可证/确定失败:透传,隔离确认不运行(没有已证明的启动
//     可门控;原样上抛失败)。
type IsolationRuntime struct {
	inner  Runtime
	ensure IsolationEnsure
}

// NewIsolationRuntime 组装隔离门控 Runtime。inner 与 ensure 都必填
// (nil = typed 拒绝——拒启缝自身 fail-closed)。
func NewIsolationRuntime(inner Runtime, ensure IsolationEnsure) (*IsolationRuntime, error) {
	switch {
	case inner == nil:
		return nil, errs.E(errs.CodeSchemaInvalid,
			"apps: the isolation-gated runtime requires the inner container runtime")
	case ensure == nil:
		return nil, errs.E(errs.CodeSchemaInvalid,
			"apps: the isolation-gated runtime requires an isolation ensure seam (refusing to start without isolation is the contract)")
	}
	return &IsolationRuntime{inner: inner, ensure: ensure}, nil
}

// Up 收敛一个应用到声明状态,随后确认跨应用隔离;确认失败 = 本次启动
// typed DEPENDENCY_BLOCKED(语义推导见文件头)。
func (g *IsolationRuntime) Up(ctx context.Context, appID string) RuntimeReceipt {
	r := g.inner.Up(ctx, appID)
	if !r.Known || r.Err != nil {
		// 不可证(parked 降级)或已观察的确定失败:启动没有成立,原样
		// 上抛——隔离确认不运行,也不修饰既有结局。
		return r
	}
	if err := g.ensure(ctx, appID); err != nil {
		r.Err = errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("cross-app isolation for app %s could not be confirmed after compose up; the start is refused (fail-closed, architecture §7)", appID),
			"uid", appID, "cause", err.Error())
	}
	return r
}

// Down 拆除一个应用(原样透传:拆除不是启动,不受隔离门控)。
func (g *IsolationRuntime) Down(ctx context.Context, appID string) RuntimeReceipt {
	return g.inner.Down(ctx, appID)
}

// Ps 呈现一个应用的观察状态(原样透传)。
func (g *IsolationRuntime) Ps(ctx context.Context, appID string) RuntimeReceipt {
	return g.inner.Ps(ctx, appID)
}

// Logs 读取有界日志回看(原样透传:读动词不启动任何东西,不受门控)。
func (g *IsolationRuntime) Logs(ctx context.Context, appID, service string, tail int) RuntimeReceipt {
	return g.inner.Logs(ctx, appID, service, tail)
}

// ImageDigest 读本地镜像 digest(原样透传:只读腿,不启动任何东西,
// 不受隔离门控)。
func (g *IsolationRuntime) ImageDigest(ctx context.Context, imageRef string) RuntimeReceipt {
	return g.inner.ImageDigest(ctx, imageRef)
}

// Pull 刷新项目镜像(原样透传:拉取不启动任何东西,不受隔离门控——
// 门控语义属于启动腿,naslo-vpve 跨版本升级里 Pull 先于放置与停止)。
func (g *IsolationRuntime) Pull(ctx context.Context, appID string) RuntimeReceipt {
	return g.inner.Pull(ctx, appID)
}

// Upgrade 收敛升级(用户触发),随后确认跨应用隔离:升级里的启动腿与
// Up 过同一缝(isolation.go 推导第 4 步「stop 后再 start、升级后的启动都
// 过同一缝——随生命周期变更由重铸成立」)。门控语义与 Up 逐字同型:
// 确认失败时回执保留观察事实(Known、Services),Err 换成 typed
// DEPENDENCY_BLOCKED——升级已拉新并收敛的容器事实与拒启事实同回执
// 如实呈报;pull/收敛本身不可证或确定失败:透传,隔离确认不运行。
func (g *IsolationRuntime) Upgrade(ctx context.Context, appID string) RuntimeReceipt {
	r := g.inner.Upgrade(ctx, appID)
	if !r.Known || r.Err != nil {
		return r
	}
	if err := g.ensure(ctx, appID); err != nil {
		r.Err = errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("cross-app isolation for app %s could not be confirmed after the upgrade converge; the upgrade is refused (fail-closed, architecture §7)", appID),
			"uid", appID, "cause", err.Error())
	}
	return r
}

// ProjectVolumes 读回项目命名卷(原样透传:读动词不启动任何东西,不受
// 拒启门控;naslo-mcod DeleteData 结算腿经本装饰器照常到达内层)。
func (g *IsolationRuntime) ProjectVolumes(ctx context.Context, appID string) RuntimeReceipt {
	return g.inner.ProjectVolumes(ctx, appID)
}

// Mounts 读回容器真实挂载(原样透传:只读观察动词,不启动任何东西,
// 不受拒启门控;naslo-0g55d 数据映射运行时确认腿经本装饰器照常到达内层)。
func (g *IsolationRuntime) Mounts(ctx context.Context, appID string) RuntimeReceipt {
	return g.inner.Mounts(ctx, appID)
}

// 编译期钉:门控 Runtime 满足消费侧缝。
var _ Runtime = (*IsolationRuntime)(nil)
