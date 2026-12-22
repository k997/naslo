package system

// 指标历史钉测试(naslo-uty.1 验收:写入-查询-过期清理):
//   - RecordMetricSample 校验腿(零时刻/缺内存轴/非有限值 typed 拒绝,
//     零行落库);
//   - 写入→查询 round-trip:NULL 列还原为缺席(nil/空),不折叠成零值;
//     时间窗过滤与 Limit(保留最新)逐条钉;
//   - Prune:时间过期轴、行数封顶轴、双轴同作用,各自返回删除数;
//   - 表由 v010 迁移建立(基线克隆已含全链)。

import (
	"context"
	"math"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

func sampleAt(at time.Time, cpu *float64, temp *float64) Sample {
	s := Sample{
		CollectedAt: at,
		Mem:         &MemUsage{TotalBytes: 16 << 30, AvailableBytes: 8 << 30},
		CPUPercent:  cpu,
	}
	if temp != nil {
		s.Temps = []ThermalReading{{Name: "max", Celsius: *temp}}
	}
	return s
}

func TestRecordMetricSampleValidation(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	nan, inf := math.NaN(), math.Inf(1)

	cases := []struct {
		name  string
		input Sample
	}{
		{"zero collection time", Sample{CollectedAt: time.Time{}, Mem: &MemUsage{TotalBytes: 1, AvailableBytes: 1}}},
		{"missing memory axis", Sample{CollectedAt: base}},
		{"NaN CPU percent", sampleAt(base, &nan, nil)},
		{"Inf CPU percent", sampleAt(base, &inf, nil)},
	}
	for _, tc := range cases {
		_, err := RecordMetricSample(ctx, db, tc.input)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
	// NaN 温度同理。
	nanTemp := nan
	if _, err := RecordMetricSample(ctx, db, sampleAt(base, nil, &nanTemp)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("NaN temp err = %v, want SCHEMA_INVALID", err)
	}
	// 全部拒绝形态都证明未落行:历史为空。
	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil || len(rows) != 0 {
		t.Fatalf("validation refusals must write zero rows: rows=%d err=%v", len(rows), err)
	}
}

func TestRecordListRoundTripPreservesAbsence(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	cpu := 42.5
	temp := 55.25

	if _, err := RecordMetricSample(ctx, db, sampleAt(base, &cpu, &temp)); err != nil {
		t.Fatalf("record full sample: %v", err)
	}
	if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(time.Minute), nil, nil)); err != nil {
		t.Fatalf("record sparse sample: %v", err)
	}

	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	// 升序:第一行是更早的样本,带 cpu/temp。
	first := rows[0]
	if !first.CollectedAt.Equal(base) {
		t.Fatalf("first row time = %v, want %v (ascending order)", first.CollectedAt, base)
	}
	if first.CPUPercent == nil || *first.CPUPercent != 42.5 {
		t.Fatalf("first row CPU = %v, want 42.5", first.CPUPercent)
	}
	if len(first.Temps) != 1 || first.Temps[0].Celsius != 55.25 {
		t.Fatalf("first row temps = %+v, want [55.25]", first.Temps)
	}
	if first.Mem == nil || first.Mem.TotalBytes != 16<<30 || first.Mem.AvailableBytes != 8<<30 {
		t.Fatalf("first row mem = %+v", first.Mem)
	}
	// NULL 列还原为缺席:第二行 CPU nil、Temps 空,绝不 0。
	second := rows[1]
	if second.CPUPercent != nil {
		t.Fatalf("sparse row CPU = %v, want nil (NULL 不折叠成零值)", *second.CPUPercent)
	}
	if len(second.Temps) != 0 {
		t.Fatalf("sparse row temps = %+v, want empty", second.Temps)
	}
	if !second.CollectedAt.Equal(base.Add(time.Minute)) {
		t.Fatalf("second row time = %v", second.CollectedAt)
	}
}

func TestListHistoryWindowAndLimit(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 6; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(time.Duration(i)*time.Hour), nil, nil)); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}

	// 时间窗 [13:00, 15:00):含 13、14 两点(闭起开止)。
	rows, err := ListHistory(ctx, db, HistoryQuery{
		From: base.Add(1 * time.Hour),
		To:   base.Add(3 * time.Hour),
	})
	if err != nil {
		t.Fatalf("window query: %v", err)
	}
	if len(rows) != 2 || !rows[0].CollectedAt.Equal(base.Add(time.Hour)) {
		t.Fatalf("window rows = %d (first %v), want 2 starting 13:00", len(rows), rows[0].CollectedAt)
	}

	// Limit 保留窗内最新 N 条,输出仍升序。
	rows, err = ListHistory(ctx, db, HistoryQuery{Limit: 2})
	if err != nil {
		t.Fatalf("limited query: %v", err)
	}
	if len(rows) != 2 || !rows[0].CollectedAt.Equal(base.Add(4*time.Hour)) || !rows[1].CollectedAt.Equal(base.Add(5*time.Hour)) {
		t.Fatalf("limited rows = %v, want the two newest ascending", timesOf(rows))
	}
}

func timesOf(rows []Sample) []time.Time {
	out := make([]time.Time, len(rows))
	for i, r := range rows {
		out[i] = r.CollectedAt
	}
	return out
}

func TestPruneByAgeExpiresOldSamples(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	// 5 天前与 1 天前各若干。
	for i := 0; i < 3; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(-120*time.Hour), nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(-24*time.Hour), nil, nil)); err != nil {
			t.Fatal(err)
		}
	}

	deleted, err := PruneHistory(ctx, db, UnboundedRows(48*time.Hour), base)
	if err != nil {
		t.Fatalf("prune by age: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("deleted = %d, want 3 (120h-old rows expire, 24h-old stay)", deleted)
	}
	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("remaining rows = %d, want 2", len(rows))
	}
}

func TestPruneByRowsKeepsNewest(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(time.Duration(i)*time.Hour), nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	// 行数轴:全历史 100h,时间轴放开 → 留最新 2 条。
	deleted, err := PruneHistory(ctx, db, UnboundedAge(2), base.Add(100*time.Hour))
	if err != nil {
		t.Fatalf("prune by rows: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("deleted = %d, want 3", deleted)
	}
	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows[0].CollectedAt.Equal(base.Add(3*time.Hour)) || !rows[1].CollectedAt.Equal(base.Add(4*time.Hour)) {
		t.Fatalf("remaining = %v, want newest 2 ascending", timesOf(rows))
	}
}

func TestPruneBothAxesInOneTransaction(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	// 2 条 30h 前(过期),4 条在 24h 内;策略 MaxAge=24h + MaxRows=3:
	// 过期轴先删 2,封顶轴再从剩余 4 条留最新 3。
	for i := 0; i < 2; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(-30*time.Hour), nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(time.Duration(i)*time.Hour), nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	deleted, err := PruneHistory(ctx, db, RetentionPolicy{MaxAge: 24 * time.Hour, MaxRows: 3}, base)
	if err != nil {
		t.Fatalf("dual-axis prune: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("deleted = %d, want 3 (2 by age + 1 by row cap)", deleted)
	}
	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("remaining = %d, want 3", len(rows))
	}
	for _, r := range rows {
		if r.CollectedAt.Before(base) {
			t.Fatalf("stale row survived: %v", r.CollectedAt)
		}
	}
}

func TestPruneRejectsZeroEvaluationTime(t *testing.T) {
	db := testutil.OpenControlClone(t)
	if _, err := PruneHistory(context.Background(), db, DefaultRetentionPolicy(), time.Time{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero evaluation time = %v, want SCHEMA_INVALID", err)
	}
}

func TestDefaultRetentionPolicyShape(t *testing.T) {
	p := DefaultRetentionPolicy()
	if p.MaxAge != DefaultHistoryMaxAge || p.MaxRows != DefaultHistoryMaxRows {
		t.Fatalf("default policy = %+v", p)
	}
	// 部分配置不静默关闭一轴:零值补默认。
	got := (RetentionPolicy{MaxAge: 6 * time.Hour}).withDefaults()
	if got.MaxAge != 6*time.Hour || got.MaxRows != DefaultHistoryMaxRows {
		t.Fatalf("withDefaults = %+v, want 6h + default rows", got)
	}
}
