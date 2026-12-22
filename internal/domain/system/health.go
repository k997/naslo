package system

// 健康采样(naslo-uty.1,docs/architecture.md §10 "运行能力探测决定
// 功能可用性…健康"):周期采样 → 状态快照的复用面。节律、单飞、新鲜
// 度全部落在 internal/observe.Cache(479 落地件),本文件只做接线:
// HealthSource 是 observe.Provider[HealthSnapshot] 形状的观察源,把
// 指标采集与(可选的)UPS 观察折成一份快照;装配层用 observe.NewCache
// 接上节律,读侧 Get/Peek、后台 Run 全走缓存既有纪律(读取不续期、
// 过期不 stale-allow、观察失败经 error 通道上抛)。

import (
	"context"
	"fmt"
	"time"

	"naslo/internal/observe"
)

// HealthSnapshot 是一次健康采样的状态快照:指标全量 + UPS 观察(可选
// 接线)。零值不是健康——观察缺失由 observe.Snapshot.Known=false 表达,
// 快照本身只陈述采到的事实。
type HealthSnapshot struct {
	// Sample 是本轮指标采集(含各轴缺席形态)。
	Sample Sample
	// UPS 是本轮 NUT 观察;nil = 宿主未配置 UPS 观察源(合法缺席,
	// §10 能力探测决定可用性)。
	UPS *Observation
}

// HealthSource 是健康快照的观察源。Collector 必填;UPS 可选(测试与
// 无 UPS 宿主都不接线);Store 可选(落库历史,metrics_history.go——
// naslo-tcq6 接线:骑本源既有的采集节律每样一行 metric_samples,零新增
// 常驻任务,纪律 10)。实现 observe.Provider 形状(Observe 方法),直接
// 交给 observe.NewCache。
type HealthSource struct {
	// Collector 是指标采集器。
	Collector *Collector
	// UPS 是可选的 UPS 观察源(NUT Client 是最常用实现)。
	UPS Observer
	// Store 是可选的落库历史单写适配;非 nil 时每次成功采集后落一行
	// 并按骑写节律裁剪,读侧经 ListHistory 取历史。落库失败只记日志,
	// 不连累本轮观察(历史可再生,观察成功是观察成功)。
	Store *SampleStore
}

// NewHealthSource 构造健康观察源;collector 为 nil 是装配期程序错误,
// 构造即 panic(与 observe.NewCache 对 nil provider 同姿态)。
func NewHealthSource(collector *Collector, ups Observer) *HealthSource {
	if collector == nil {
		panic("system: nil collector — the health source has no metrics to draw from")
	}
	return &HealthSource{Collector: collector, UPS: ups}
}

// Observe 采一轮健康快照。指标采集失败是观察失败,如实上抛(缓存
// 不把它化妆成"没有故障");UPS 通道从不 error——typed Unknown 已经
// 是它的失败形态,原样入快照;落库历史只在采集成功后落样(失败样本不
// 进历史,历史是观察流水,不是失败流水)。
func (h *HealthSource) Observe(ctx context.Context) (HealthSnapshot, error) {
	sample, err := h.Collector.Collect(ctx)
	if err != nil {
		return HealthSnapshot{}, fmt.Errorf("system: health sample: %w", err)
	}
	if h.Store != nil {
		h.Store.Record(ctx, sample)
	}
	snap := HealthSnapshot{Sample: sample}
	if h.UPS != nil {
		obs := h.UPS.Observe(ctx)
		snap.UPS = &obs
	}
	return snap, nil
}

// NewHealthCache 把健康观察源接到 observe.Cache:周期采样由缓存的
// Run/RefreshPass 腿驱动,读取走 Get/Peek 三态投影。cfg 的节律数值
// 是保守占位(TTL 30s 默认),现实校准同 observe 纪律。
func NewHealthCache(src *HealthSource, cfg observe.Config, clock func() time.Time) *observe.Cache[HealthSnapshot] {
	return observe.NewCache[HealthSnapshot](src, cfg, clock)
}
