package system

// 健康采样钉测试(naslo-uty.1:observe.Cache 复用,周期采样→状态快照):
//   - 共享确定性时钟驱动 Collector 与 Cache,周期采样的每一拍在
//     快照上留下可核对的采集时刻;
//   - Tick seam 注入节律(Run 请求的周期在 seam 处核对);
//   - UPS 接线腿:快照携带本轮 Observation;
//   - provider 失败经 Get 的 error 通道如实上抛,不化妆成新鲜快照
//     (observe.Cache 既有三态,零重实现)。

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/observe"
)

func TestHealthSourceNilCollectorPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil collector must panic at assembly")
		}
	}()
	NewHealthSource(nil, nil)
}

func TestHealthSamplingCycleProducesSnapshots(t *testing.T) {
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	// 两套独立时钟:采集器时钟每次 Collect 推进 1s(可核对的样本章戳);
	// 缓存新鲜度时钟固定 base+30s——与一切样本章戳保持 0..TTL 年龄,
	// 且被 Peek/Get 的每次新鲜度裁决消耗都无副作用(共享计数器的
	// 版本会被断言路径自己吃掉,stamp 不可预测)。
	var collectN int64
	collectorClock := func() time.Time {
		return base.Add(time.Duration(atomic.AddInt64(&collectN, 1)) * time.Second)
	}
	cacheClock := func() time.Time { return base.Add(30 * time.Second) }

	files := map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
	}
	collector := NewCollector(fixtureSources(files))
	collector.Clock = collectorClock
	// UPS 观察源的章戳不参与缓存新鲜度(快照新鲜度锚定采集时刻)。
	ups := scriptedUPS{obs: Observation{Condition: ConditionOnline, RawStatus: "OL", ObservedAt: base}}
	src := NewHealthSource(collector, ups)

	tickCh := make(chan time.Time, 4)
	cfg := observe.Config{
		TTL:      time.Minute,
		Interval: 10 * time.Second,
		Tick: func(d time.Duration) <-chan time.Time {
			if d != 10*time.Second {
				t.Errorf("Run requested refresh every %s, want 10s (interval clamping is observe's contract)", d)
			}
			return tickCh
		},
	}
	cache := NewHealthCache(src, cfg, cacheClock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { cache.Run(ctx); close(done) }()

	// Run 首轮立即预热(boot 预热腿):一次 Collect + 一次落账 = 两拍
	// 时钟,采集时刻 base+1s,条目时刻 base+2s。
	first := waitForCollected(t, cache, base.Add(time.Second))
	if !first.Known {
		t.Fatal("warm-up snapshot must be Known")
	}
	if first.Value.UPS == nil || first.Value.UPS.Condition != ConditionOnline {
		t.Fatalf("snapshot UPS = %+v, want ONLINE observation", first.Value.UPS)
	}
	if first.Value.Sample.Mem == nil {
		t.Fatal("warm-up snapshot lost the memory axis")
	}
	// CPU 首样无基线:合法缺席。
	if first.Value.Sample.CPUPercent != nil {
		t.Fatal("warm-up snapshot must not carry a CPU percent (first sample, no baseline)")
	}

	// 第二拍:tick 驱动后台刷新;推进 /proc/stat 计数器(Busy 190→300,
	// Idle 不变→总差分 110=Busy 差分),CPU 获得差分基线,快照带
	// 占用率 100%。
	files["proc/stat"] = "cpu  200 10 60 800 100 5 5 20 0 0\n"
	tickCh <- time.Now()
	second := waitForCollected(t, cache, base.Add(2*time.Second))
	if !second.Known {
		t.Fatal("second snapshot must be Known")
	}
	if second.Value.Sample.CPUPercent == nil {
		t.Fatal("second snapshot must carry a CPU percent (baseline established)")
	}
	if second.Value.Sample.CollectedAt.Equal(first.Value.Sample.CollectedAt) {
		t.Fatal("snapshot stamp did not advance with the refresh")
	}

	// Get 在 TTL 窗口内命中新鲜条目。
	snap, err := cache.Get(ctx)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !snap.Known {
		t.Fatal("Get on a fresh entry must be Known")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not exit on context cancel")
	}
}

// waitForCollected 轮询 Peek 直到快照的采集时刻到达 want(测试时钟
// 逐步推进,5s 墙钟兜底)。
func waitForCollected(t *testing.T, cache *observe.Cache[HealthSnapshot], want time.Time) observe.Snapshot[HealthSnapshot] {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap := cache.Peek()
		if snap.Known && snap.Value.Sample.CollectedAt.Equal(want) {
			return snap
		}
		if time.Now().After(deadline) {
			t.Fatalf("snapshot with collectedAt %v never materialized (last: %+v)", want, snap.Value.Sample.CollectedAt)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestHealthProviderFailureSurfacesAsError(t *testing.T) {
	// 全源缺席:采集失败是观察失败——Get 返回 error 且绝不回吐
	// 伪造的"健康"快照(observe.Cache 三态,不 stale-allow)。
	collector := NewCollector(fixtureSources(map[string]string{}))
	cache := NewHealthCache(NewHealthSource(collector, nil),
		observe.Config{TTL: time.Minute}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := cache.RefreshPass(ctx); err == nil {
		t.Fatal("all-sources-missing refresh must report provider failure")
	}
	snap, err := cache.Get(ctx)
	if err == nil {
		t.Fatal("Get must surface the provider failure, not a silent Unknown")
	}
	if snap.Known {
		t.Fatal("a failed observation can never be Known")
	}
}

func TestHealthSnapshotWithoutUPS(t *testing.T) {
	// 未接线 UPS 的宿主:合法缺席(nil),采集照常成功(§10 能力探测)。
	collector := NewCollector(fixtureSources(map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
	}))
	src := NewHealthSource(collector, nil)
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if snap.UPS != nil {
		t.Fatalf("unwired UPS = %+v, want nil (legal absence)", snap.UPS)
	}
}
