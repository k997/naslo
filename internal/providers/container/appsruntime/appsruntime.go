// Package appsruntime — apps.Runtime 消费缝的适配器(naslo-ufl):
// internal/providers/container 的 Provider 与 internal/domain/apps.Runtime
// 端口之间的逐方法翻译。独立子包(不并入父包)的原因:domain/apps 的
// 竖切测试 import providers/container(catalog_vertical_test),父包反向
// import domain 会在测试编译期成环;适配子包只被装配层消费,两个方向
// 各行其道。依赖方向与 smb→storage 先例同款:provider 侧面向它服务的
// 域契约;域不 import 本包——Runtime 接口声明在消费方
// (internal/domain/apps/runtime.go),由装配层注入本适配器。
//
// 三值合同零折算(runtime.go 域注释逐字):Known/Services/Err/Redriven/
// Adjudicated/Parked 六事实逐字段搬运,ServiceState 六字段(引擎原词
// State/Health 不折算;ps 方言里无 HEALTHCHECK 是空串,权威的 "none"
// 词属 inspect 健康面,不在本端口)逐字段搬运;错误逐字上抛——
// *ExitError、typed RuntimeUnavailable(CONTAINER_RUNTIME_UNAVAILABLE)、
// NOT_FOUND 等分类沿用 provider 的 executil settle 语义,域层与 API 面
// 按 errs 信封如实呈现。域层注释「域层不翻译、不折算、不伪造」对本
// 适配器同样成立:本包没有一处错误分类改写。
//
// Logs/Upgrade 在本缝(naslo-4kl 扩口):Logs 是有界回看(Receipt[string]
// 的 Observed 投进 RuntimeReceipt.LogText;空文本是安静项目的诚实事实,
// 不造占位符),Upgrade 是用户触发的 pull+收敛腿(Services 读回逐字段
// 搬运)。Health 仍不在本缝:inspect 健康面至今无票,适配器不私自扩大面。
//
// 编译期钉:适配器满足消费侧缝(文件尾 var _);端口漂移(域加/改
// 方法)在本包编译期即红。
package appsruntime

import (
	"context"

	"naslo/internal/domain/apps"
	"naslo/internal/errs"
	"naslo/internal/providers/container"
)

// New 返回 Provider 满足 apps.Runtime 端口的适配视图(装配经它注入
// apps.NewIsolationRuntime 的内层——本函数返回的是未门控的内层,拒启
// 联动在装配层组合)。nil Provider 是装配畸形,typed 拒绝。
func New(p *container.Provider) apps.Runtime {
	if p == nil {
		return failingRuntime{err: errs.E(errs.CodeInternal,
			"appsruntime: the container provider is required (a nil provider is an assembly bug, not an honest absence)")}
	}
	return providerRuntime{p: p}
}

// providerRuntime 是逐方法翻译的薄视图(无独立状态:引擎事实只活在
// Provider 与它的 settle 通道里)。
type providerRuntime struct {
	p *container.Provider
}

// Up 收敛一个应用到声明状态:回执按三值合同逐字段搬运(成功结局以
// ps 读回复核,不以静默 stdout——provider Up 注)。provider 的第二
// 返回值是回执 Err 的同一值(逐字合同);适配器以防御姿态取两者中
// 非零者,绝不把错误吞成全清。
func (a providerRuntime) Up(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.Up(ctx, appID)
	return withErr(translateReceipt(r), err)
}

// Down 拆除一个应用(引擎读回证明项目缺席;幂等)。
func (a providerRuntime) Down(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.Down(ctx, appID)
	return withErr(translateReceipt(r), err)
}

// Ps 呈现一个应用的观察状态(空列表 = 项目缺席的诚实事实)。
func (a providerRuntime) Ps(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.Ps(ctx, appID)
	return withErr(translateReceipt(r), err)
}

// Logs 读取有界日志回看:provider 的字符串回执投进域回执的 LogText
// (Known/Err/settle 事实同合同搬运;service 词形与 tail 区间由 provider
// 的 pinned 语法拒绝,逐字上抛)。
func (a providerRuntime) Logs(ctx context.Context, appID, service string, tail int) apps.RuntimeReceipt {
	r, err := a.p.Logs(ctx, appID, service, tail)
	out := translateStringReceipt(r)
	return withErr(out, err)
}

// Pull 刷新项目镜像(naslo-vpve 跨版本升级的第一腿,置于新声明放置
// 之前):pull 腿失败短路的确定失败与不可证 park,按三值合同逐字段搬运;
// 回执只说"镜像在场",绝不说"应用已是某版本"。
func (a providerRuntime) Pull(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.Pull(ctx, appID)
	out := translateReceipt(r)
	return withErr(out, err)
}

// ImageDigest 读本地镜像的注册表 digest(naslo-vpve 拉取腿的本地核对):
// 只读腿,Observed 投进域回执的 Digest(空 = 可证的缺席),三值事实逐字段
// 搬运。
func (a providerRuntime) ImageDigest(ctx context.Context, imageRef string) apps.RuntimeReceipt {
	r, err := a.p.ImageDigest(ctx, imageRef)
	return withErr(translateStringReceipt(r), err)
}

// Upgrade 拉新收敛一个应用(用户触发,§7):pull 腿失败短路的确定失败
// 与收敛腿的 ps 读回,都按三值合同逐字段搬运。
func (a providerRuntime) Upgrade(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.Upgrade(ctx, appID)
	return withErr(translateReceipt(r), err)
}

// ProjectVolumes 读回项目派生命名卷(naslo-mcod DeleteData 结算腿):卷名
// 按读回序搬运(解析面已按名排序),三值事实与 settle 字段逐字段搬运,
// 同一搬运纪律,不折算。
func (a providerRuntime) ProjectVolumes(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.ProjectVolumes(ctx, appID)
	var names []string
	if r.Observed != nil {
		names = make([]string, 0, len(r.Observed))
		for _, v := range r.Observed {
			names = append(names, v.Name)
		}
	}
	out := apps.RuntimeReceipt{
		Command:     r.Command,
		AppID:       r.AppID,
		Known:       r.Known,
		Volumes:     names,
		Err:         r.Err,
		Redriven:    r.Redriven,
		Adjudicated: r.Adjudicated,
		Parked:      r.Parked,
	}
	return withErr(out, err)
}

// Mounts 读回容器真实挂载(naslo-0g55d 数据映射运行时确认腿):逐容器
// 观察与逐挂载行(engine 原词 Type/Name/Source/Destination/Mode/RW/
// Propagation)逐字段搬运,三值事实与 settle 字段同合同搬运,不折算。
func (a providerRuntime) Mounts(ctx context.Context, appID string) apps.RuntimeReceipt {
	r, err := a.p.ContainerMounts(ctx, appID)
	out := apps.RuntimeReceipt{
		Command:     r.Command,
		AppID:       r.AppID,
		Known:       r.Known,
		Err:         r.Err,
		Redriven:    r.Redriven,
		Adjudicated: r.Adjudicated,
		Parked:      r.Parked,
	}
	if r.Observed != nil {
		out.Mounts = make([]apps.MountObservation, 0, len(r.Observed))
		for _, mo := range r.Observed {
			obs := apps.MountObservation{Container: mo.Container,
				Mounts: make([]apps.ContainerMountState, 0, len(mo.Mounts))}
			for _, m := range mo.Mounts {
				obs.Mounts = append(obs.Mounts, apps.ContainerMountState{
					Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination,
					Mode: m.Mode, RW: m.RW, Propagation: m.Propagation,
				})
			}
			out.Mounts = append(out.Mounts, obs)
		}
	}
	return withErr(out, err)
}

// failingRuntime 是 nil Provider 的 typed 拒绝形态(fail-closed:适配器
// 的装配畸形永不伪装成能力,原则 5)。
type failingRuntime struct{ err error }

func (f failingRuntime) Up(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "up", AppID: appID, Err: f.err}
}

func (f failingRuntime) Down(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "down", AppID: appID, Err: f.err}
}

func (f failingRuntime) Ps(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "ps", AppID: appID, Err: f.err}
}

func (f failingRuntime) Logs(ctx context.Context, appID, service string, tail int) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "logs", AppID: appID, Err: f.err}
}

func (f failingRuntime) Pull(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "pull", AppID: appID, Err: f.err}
}

func (f failingRuntime) ImageDigest(_ context.Context, imageRef string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "image-digest", AppID: imageRef, Err: f.err}
}

func (f failingRuntime) Upgrade(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "upgrade", AppID: appID, Err: f.err}
}

func (f failingRuntime) ProjectVolumes(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "volumes", AppID: appID, Err: f.err}
}

func (f failingRuntime) Mounts(ctx context.Context, appID string) apps.RuntimeReceipt {
	return apps.RuntimeReceipt{Command: "mounts", AppID: appID, Err: f.err}
}

// withErr keeps the defensive fallback: a receipt whose Err is nil but
// whose caller-facing error is not would be an all-clear forgery.
func withErr(r apps.RuntimeReceipt, err error) apps.RuntimeReceipt {
	if r.Err == nil && err != nil {
		r.Err = err
	}
	return r
}

// translateReceipt 把 provider 的三值回执逐字段投进域回执。up/down/ps/
// upgrade 的 Observed 同为 []ServiceState,单一翻译路径(不引入第二条)。
func translateReceipt(r container.Receipt[[]container.ServiceState]) apps.RuntimeReceipt {
	out := apps.RuntimeReceipt{
		Command:     r.Command,
		AppID:       r.AppID,
		Known:       r.Known,
		Err:         r.Err,
		Redriven:    r.Redriven,
		Adjudicated: r.Adjudicated,
		Parked:      r.Parked,
	}
	if r.Observed != nil {
		out.Services = make([]apps.ServiceState, 0, len(r.Observed))
		for _, s := range r.Observed {
			out.Services = append(out.Services, apps.ServiceState{
				Service:   s.Service,
				Container: s.Container,
				Image:     s.Image,
				State:     s.State,
				Health:    s.Health,
				ExitCode:  s.ExitCode,
			})
		}
	}
	return out
}

// translateStringReceipt 是 logs/digest 腿的翻译(Observed 是有界文本;
// 六事实与 LogText/Digest 逐字段搬运,同一搬运纪律,不折算)。文本腿按
// Command 词形分派落点:logs 的观测进 LogText,image-digest 的观测进
// Digest——同一个 string 回执类型,两个域字段,词形是唯一分派依据。
func translateStringReceipt(r container.Receipt[string]) apps.RuntimeReceipt {
	out := apps.RuntimeReceipt{
		Command:     r.Command,
		AppID:       r.AppID,
		Known:       r.Known,
		Err:         r.Err,
		Redriven:    r.Redriven,
		Adjudicated: r.Adjudicated,
		Parked:      r.Parked,
	}
	if r.Command == "image-digest" {
		out.Digest = r.Observed
		return out
	}
	out.LogText = r.Observed
	return out
}

// 编译期钉:适配器满足消费侧缝(端口漂移编译期即红)。
var _ apps.Runtime = providerRuntime{}
