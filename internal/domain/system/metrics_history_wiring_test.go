package system

// 落库历史的采集循环装配钉测(naslo-tcq6 接线验收):
//   - HealthSource 挂 SampleStore 后,Observe 的成功采集落一行
//     metric_samples(轴缺席词汇与采集端一致,不折叠零值);
//   - SampleStore.Record 骑写节律跑保留裁剪(行数轴在小策略下收口);
//   - 落库失败只记日志,不 panic、不连累观察结果(采样流水可再生,
//     观察成功是观察成功,历史缺席是历史缺席)。

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// brokenControlDB 是 Record 失败腿的注入:Mutate 恒失败。
type brokenControlDB struct{}

func (brokenControlDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return errors.New("broken control db")
}

func (brokenControlDB) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return errors.New("broken control db")
}

func TestHealthSourceStorePersistsObservationSamples(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)

	src := NewHealthSource(NewCollector(fixtureSources(map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
	})), nil)
	src.Collector.Clock = func() time.Time { return base }
	src.Store = NewSampleStore(db, DefaultRetentionPolicy())

	snap, err := src.Observe(ctx)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	samples, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(samples) != 1 {
		t.Fatalf("persisted samples = %d, want 1 (one row per successful observation)", len(samples))
	}
	got := samples[0]
	if !got.CollectedAt.Equal(snap.Sample.CollectedAt) {
		t.Errorf("collected_at = %v, want %v", got.CollectedAt, snap.Sample.CollectedAt)
	}
	if snap.Sample.Mem == nil || got.Mem == nil {
		t.Fatalf("mem axis missing: snap=%v got=%v", snap.Sample.Mem, got.Mem)
	}
	if got.Mem.TotalBytes != snap.Sample.Mem.TotalBytes || got.Mem.AvailableBytes != snap.Sample.Mem.AvailableBytes {
		t.Errorf("mem axis = %+v, want %+v", got.Mem, snap.Sample.Mem)
	}
	if (snap.Sample.CPUPercent == nil) != (got.CPUPercent == nil) {
		t.Errorf("cpu axis presence mismatch: snap=%v got=%v", snap.Sample.CPUPercent, got.CPUPercent)
	}
}

func TestSampleStoreRecordPrunesOnWriteCadence(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)

	store := NewSampleStore(db, RetentionPolicy{MaxRows: 10})
	now := base
	store.now = func() time.Time { return now }

	// 前 pruneCadence 条只落样:第 pruneCadence 条才触发第一次裁剪,
	// 行数轴把 120 行收到最新 10 行。
	for i := 0; i < pruneCadence; i++ {
		now = base.Add(time.Duration(i) * time.Second)
		store.Record(ctx, sampleAt(now, nil, nil))
	}
	samples, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(samples) != 10 {
		t.Fatalf("history rows after %d records = %d, want 10 (row axis retention pruned at the write cadence)", pruneCadence, len(samples))
	}
	if !samples[len(samples)-1].CollectedAt.Equal(base.Add(time.Duration(pruneCadence-1) * time.Second)) {
		t.Errorf("newest row = %v, want the latest written sample", samples[len(samples)-1].CollectedAt)
	}

	// 之后 5 条:下一次裁剪要到第 2*pruneCadence 条,行数按落样增长。
	for i := pruneCadence; i < pruneCadence+5; i++ {
		now = base.Add(time.Duration(i) * time.Second)
		store.Record(ctx, sampleAt(now, nil, nil))
	}
	samples, err = ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatalf("ListHistory after tail: %v", err)
	}
	if len(samples) != 15 {
		t.Fatalf("history rows after tail = %d, want 15 (next prune not due until 2*pruneCadence)", len(samples))
	}
}

func TestSampleStoreRecordFailureDoesNotPanic(t *testing.T) {
	store := NewSampleStore(brokenControlDB{}, DefaultRetentionPolicy())
	base := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)
	// 失败腿:落库失败只记日志;连续多拍(含跨过裁剪节拍)都不 panic。
	// 循环走完即 panic 钉(票面原始回归,保留);标准 logger 在测试窗口
	// 内换成缓冲、结束恢复原 writer——包内测试串行,无并发写日志面。
	var logs bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(orig)
	for i := 0; i < pruneCadence+1; i++ {
		store.Record(context.Background(), sampleAt(base.Add(time.Duration(i)*time.Second), nil, nil))
	}
	// post-loop 状态断言(naslo-mzbx 治理裁决:只叠加,不删上面的循环)。
	// 可观察面取实现的最小稳定事实:pending 是失败腿唯一可能被推进的
	// 内存状态(样本无内存缓冲,直写库),日志是「只记日志」承诺的
	// 直接兑现面。
	//
	// ①骑写节拍计数不前进:失败样本不冒充成功落样,跨过 pruneCadence
	//   拍后 pending 仍为 0——裁剪节拍只由成功写推进。
	if store.pending != 0 {
		t.Fatalf("pending = %d after %d failed records, want 0 (failures must not advance the prune cadence)",
			store.pending, pruneCadence+1)
	}
	// ②「失败腿只记日志」逐拍兑现:每拍一条 persistence-skipped 诊断,
	//   一条不多一条不少(失败不被静默吞掉)。
	if got := strings.Count(logs.String(), "metric sample persistence skipped"); got != pruneCadence+1 {
		t.Fatalf("persistence-skipped log lines = %d, want %d (each failed record logs exactly once)",
			got, pruneCadence+1)
	}
	// ③失败腿永不发起裁剪尝试(日志无 prune 词样)。
	if strings.Contains(logs.String(), "prune") {
		t.Fatalf("failure leg must not attempt a prune, logs: %s", logs.String())
	}
}
