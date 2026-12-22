package appsruntime

// discovery.go — 引擎全量观察缝的适配器(naslo-6xx.15):Provider 的
// EngineContainers 回执与 apps.EngineObserver 端口之间的逐字段翻译。
// 独立于 runtime.go 的原因相同:域不 import 本包,装配层经它注入;
// ProjectName 是 naming.go 那条唯一派生的端口投影(域内不复刻派生)。
//
// 三值合同零折算:Known/Err 逐字段搬运;ContainerListing 的引擎原词
// (ID/Name/Image/State)与 compose 锚证据(Project/ComposePath/
// MultiFileCompose)逐字段搬运,读不出 = 空串如实搬运——适配器没有
// 一处分类改写(与 runtime.go 文件头同一纪律)。settle 事实(Redriven
// /Adjudicated/Parked)不进发现回执:发现视图是候选呈现,park 诊断
// 属 provider 面(receipt.go 的 MemoryPark 仍是其居所)。

import (
	"context"

	"naslo/internal/domain/apps"
	"naslo/internal/errs"
	"naslo/internal/providers/container"
)

// NewObserver 返回 Provider 满足 apps.EngineObserver 端口的适配视图
// (装配注入 apps.Config.Observer)。nil Provider 是装配畸形,typed
// 拒绝(与 New 的姿态一致,fail-closed)。
func NewObserver(p *container.Provider) apps.EngineObserver {
	if p == nil {
		return failingObserver{err: errs.E(errs.CodeInternal,
			"appsruntime: the container provider is required (a nil provider is an assembly bug, not an honest absence)")}
	}
	return providerObserver{p: p}
}

// providerObserver 是逐方法翻译的薄视图(无独立状态)。
type providerObserver struct {
	p *container.Provider
}

// EngineContainers 观察引擎全量运行容器:回执逐字段搬运,defensive
// Err 合并(runtime.go withErr 同款)。
func (a providerObserver) EngineContainers(ctx context.Context) apps.EngineContainersReceipt {
	r, err := a.p.EngineContainers(ctx)
	out := apps.EngineContainersReceipt{
		Known: r.Known,
		Err:   r.Err,
	}
	if r.Observed != nil {
		out.Containers = make([]apps.EngineContainer, 0, len(r.Observed))
		for _, c := range r.Observed {
			out.Containers = append(out.Containers, apps.EngineContainer{
				ID:               c.ID,
				Name:             c.Name,
				Image:            c.Image,
				State:            c.State,
				Project:          c.Project,
				ComposePath:      c.ComposePath,
				MultiFileCompose: c.MultiFileCompose,
			})
		}
	}
	if out.Err == nil && err != nil {
		out.Err = err
	}
	return out
}

// ProjectName 投影引擎侧派生项目名(naming.go 的唯一派生,域经端口
// 取用,不复刻)。
func (a providerObserver) ProjectName(appID string) string {
	return container.ProjectName(appID)
}

// failingObserver 是 nil Provider 的 typed 拒绝形态。
type failingObserver struct{ err error }

func (f failingObserver) EngineContainers(_ context.Context) apps.EngineContainersReceipt {
	return apps.EngineContainersReceipt{Err: f.err}
}

func (f failingObserver) ProjectName(string) string { return "" }

// 编译期钉:适配器满足消费侧缝(端口漂移编译期即红)。
var _ apps.EngineObserver = providerObserver{}
var _ apps.EngineObserver = failingObserver{}
