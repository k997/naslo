package system

// 指标历史落库(naslo-uty.1,docs/architecture.md §10 "轻量短期历史";
// 表结构 v010)。单写采集循环是 metric_samples 的唯一写方:每样本一行,
// 有界保留(时间过期 + 行数封顶双轴),过期行被 Prune 无声删除——历史
// 是采样流水,不是产品对象,可再生才是它可以被删的理由(v010 注记)。
//
// 缺席的落库形态与采集端一致:CPU 占用率与温度是 NULL 列(该样本没
// 有这条事实),从不写 0 冒充"空闲/常温"(docs/lessons/concurrency.md
// §7:失败=字段缺席)。collected_at 用定宽 30 字符 jsonx UTC,字典序
// 即时间序,时间窗过滤与过期 cutoff 都是字符串比较(docs/lessons/
// persistence.md §4)。

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"math"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB 是消费方侧小接口(匹配控制库的 Mutate/Read 面,architecture
// §2:实现由 cmd/nasd 注入,domain 不 import 实现构造路径)。
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// 历史默认上限:7 天 × 30s 采样 = 20160 行,行数轴与时间轴同界。
// 数值是保守占位(与 observe 预算、容量水位同纪律):现实校准是后续
// 调参事项,重校准是 reviewed change。
const (
	DefaultHistoryMaxAge  = 7 * 24 * time.Hour
	DefaultHistoryMaxRows = 20160
	// DefaultHistoryLimit 是查询未显式给 Limit 时的返回行数上界(最近
	// 的 N 条——历史表会涨到数万行,无界查询不是默认姿态)。
	DefaultHistoryLimit = 20160
)

// RetentionPolicy 是历史双轴保留界。零值 = 该轴用默认;负值 = 该轴
// 显式放开(UnboundedAge/UnboundedRows 的构造形)。两轴在 Prune 内
// 依次生效:先按时间过期,再按行数保留最新 MaxRows 条。
type RetentionPolicy struct {
	MaxAge  time.Duration
	MaxRows int
}

// DefaultRetentionPolicy 返回默认保留界(7 天 / 20160 行,占位校准
// 待证据)。
func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{MaxAge: DefaultHistoryMaxAge, MaxRows: DefaultHistoryMaxRows}
}

// UnboundedAge 返回只按行数封顶的保留策略(时间轴显式放开)。
func UnboundedAge(maxRows int) RetentionPolicy {
	if maxRows <= 0 {
		maxRows = DefaultHistoryMaxRows
	}
	return RetentionPolicy{MaxAge: -1, MaxRows: maxRows}
}

// UnboundedRows 返回只按时间过期的保留策略(行数轴显式放开)。
func UnboundedRows(maxAge time.Duration) RetentionPolicy {
	if maxAge <= 0 {
		maxAge = DefaultHistoryMaxAge
	}
	return RetentionPolicy{MaxAge: maxAge, MaxRows: -1}
}

// withDefaults 把零值轴补成默认(部分配置的选项集不得静默关闭一条
// 轴;要放开用 UnboundedAge/UnboundedRows 的负值构造形)。
func (p RetentionPolicy) withDefaults() RetentionPolicy {
	if p.MaxAge == 0 {
		p.MaxAge = DefaultHistoryMaxAge
	}
	if p.MaxRows == 0 {
		p.MaxRows = DefaultHistoryMaxRows
	}
	return p
}

// RecordMetricSample 落一条采样行,返回自增行号。校验:采集时刻零值
// 拒绝(零时刻无法参与时间序/过期算术);Mem 缺失拒绝(行的必填列);
// CPU 与温度非有限值拒绝(REAL 列可存 ±Inf/NaN,落进去的腐败读数
// 会污染一切后续聚合)。负温度是合法读数(零下),照落。
func RecordMetricSample(ctx context.Context, db ControlDB, s Sample) (int64, error) {
	if s.CollectedAt.IsZero() {
		return 0, errs.E(errs.CodeSchemaInvalid, "metric sample requires a collection time", "field", "collectedAt")
	}
	if s.Mem == nil {
		return 0, errs.E(errs.CodeSchemaInvalid, "metric sample requires the memory axis", "field", "mem")
	}
	if s.CPUPercent != nil && (math.IsNaN(*s.CPUPercent) || math.IsInf(*s.CPUPercent, 0)) {
		return 0, errs.E(errs.CodeSchemaInvalid, "metric sample CPU percent must be finite", "field", "cpuPercent")
	}
	var tempMax *float64
	for _, t := range s.Temps {
		if math.IsNaN(t.Celsius) || math.IsInf(t.Celsius, 0) {
			return 0, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("thermal zone %s temperature must be finite", t.Name), "field", "temps")
		}
		if tempMax == nil || t.Celsius > *tempMax {
			v := t.Celsius
			tempMax = &v
		}
	}
	var fanMax *float64
	for _, f := range s.Fans {
		if fanMax == nil || float64(f.RPM) > *fanMax {
			v := float64(f.RPM)
			fanMax = &v
		}
	}
	var id int64
	if s.Mem.TotalBytes > uint64(1<<63-1) || s.Mem.AvailableBytes > uint64(1<<63-1) {
		return 0, errs.E(errs.CodeSchemaInvalid,
			"metric memory values exceed SQLite INTEGER's signed 64-bit range", "field", "mem")
	}
	var cpuUsage, maxTemp sql.NullFloat64
	if s.CPUPercent != nil {
		cpuUsage = sql.NullFloat64{Float64: *s.CPUPercent, Valid: true}
	}
	if tempMax != nil {
		maxTemp = sql.NullFloat64{Float64: *tempMax, Valid: true}
	}
	var maxFan sql.NullFloat64
	if fanMax != nil {
		maxFan = sql.NullFloat64{Float64: *fanMax, Valid: true}
	}
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = opdb.New(tx).InsertSystemMetricSampleReturningID(ctx, opdb.InsertSystemMetricSampleReturningIDParams{
			CollectedAt: jsonx.FormatTime(s.CollectedAt), CpuUsagePct: cpuUsage,
			MemTotalBytes: int64(s.Mem.TotalBytes), MemAvailableBytes: int64(s.Mem.AvailableBytes),
			TempMaxCelsius: maxTemp, FanMaxRpm: maxFan, CreatedAt: jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// HistoryQuery 是历史读取的时间窗(闭起开止,零值时间 = 该侧无界)。
// Limit 非正回落 DefaultHistoryLimit;结果按采集时刻升序(图表左起
// 点),超过 Limit 时保留窗内最新的 Limit 条。
type HistoryQuery struct {
	From  time.Time
	To    time.Time
	Limit int
}

// pruneCadence 是骑写节律的保留裁剪频率:每成功落 pruneCadence 条样本
// 跑一次 PruneHistory(零新增常驻任务——裁剪只在有新行时才需要推进,
// 采集停则表不再增长,时间轴过期的裁剪推迟到下一写也无害)。保守占位
// (15s 采样节律下约 30 分钟一裁,期间表最多越界 pruneCadence 行):
// 现实校准同保留界,是后续调参事项,重校准是 reviewed change。
const pruneCadence = 120

// SampleStore 是落库历史在采集循环侧的单写适配(naslo-tcq6 接线):
// HealthSource 挂上它之后,既有健康采集循环的每次成功采集落一行
// metric_samples,并按骑写节律跑双轴保留裁剪——文件头"单写采集循环
// 是 metric_samples 的唯一写方"自此成立。Record 只该被采集循环调用
// (单写者契约,内部计数无锁);装配把 store 挂到 HealthSource.Store,
// 不另造第二条写路径。
type SampleStore struct {
	db     ControlDB
	policy RetentionPolicy
	// now 供测试注入;nil 落 time.Now。
	now func() time.Time
	// pending 是距上次保留裁剪的成功落样数(单写者独占,无锁)。
	pending int
}

// NewSampleStore 构造采集循环侧的落库适配;db 为 nil 是装配期程序错误,
// 构造即 panic(与 NewHealthSource 对 nil collector 同姿态)。policy 零值
// 轴 = 默认保留界(与 PruneHistory 内的 withDefaults 同词)。
func NewSampleStore(db ControlDB, policy RetentionPolicy) *SampleStore {
	if db == nil {
		panic("system: nil control db — the metric history store has nowhere to persist")
	}
	return &SampleStore{db: db, policy: policy}
}

// Record 落一条样本并按骑写节律跑保留裁剪。失败只记日志不上抛:本轮
// 观察已经成功,历史是采样流水、可再生(缺席语义与采集端同族——落库
// 缺席 = 该样本不在历史里,不化妆成"已保存"),把诊断面连累成故障源
// 反而是错;删除数留日志痕(写后必观察)。
func (s *SampleStore) Record(ctx context.Context, sample Sample) {
	if _, err := RecordMetricSample(ctx, s.db, sample); err != nil {
		log.Printf("system: metric sample persistence skipped: %v", err)
		return
	}
	s.pending++
	if s.pending < pruneCadence {
		return
	}
	s.pending = 0
	now := s.now
	if now == nil {
		now = time.Now
	}
	deleted, err := PruneHistory(ctx, s.db, s.policy, now())
	if err != nil {
		log.Printf("system: metric history prune skipped: %v", err)
		return
	}
	if deleted > 0 {
		log.Printf("system: metric history pruned %d expired samples", deleted)
	}
}

// historyRow 是 ListHistory 的内层扫描形态(CPU/温度/风扇列可 NULL)。
type historyRow struct {
	id        int64
	collected string
	cpu       sql.NullFloat64
	total     uint64
	available uint64
	tempMax   sql.NullFloat64
	fanMax    sql.NullFloat64
}

// ListHistory 读取时间窗内的样本历史(升序)。空窗返回空切片;NULL
// 轴(CPU/温度)还原为 nil/空,不折叠成零值。存储层时间戳损坏是数据
// 腐败,typed INTERNAL fail closed,不静默跳过(docs/lessons/
// concurrency.md §7)。
func ListHistory(ctx context.Context, db ControlDB, q HistoryQuery) ([]Sample, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	var rows []historyRow
	err := db.Read(ctx, func(sq sqlite.Querier) error {
		hasFrom, hasTo := int64(0), int64(0)
		fromAt, toAt := "", ""
		if !q.From.IsZero() {
			hasFrom, fromAt = 1, jsonx.FormatTime(q.From)
		}
		if !q.To.IsZero() {
			hasTo, toAt = 1, jsonx.FormatTime(q.To)
		}
		// 内层取最新 limit 条(DESC),调用方侧还原升序:有界返回与
		// 时间序输出的兼容形态。
		result, err := opdb.New(sqlite.ReadOnly{Querier: sq}).ListSystemMetricHistory(ctx, opdb.ListSystemMetricHistoryParams{
			HasFrom: hasFrom, FromAt: fromAt, HasTo: hasTo, ToAt: toAt, Limit: int64(limit),
		})
		if err != nil {
			return fmt.Errorf("system: list history: %w", err)
		}
		for _, row := range result {
			if row.MemTotalBytes < 0 || row.MemAvailableBytes < 0 {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("metric sample %d has a negative memory byte count", row.ID))
			}
			rows = append(rows, historyRow{
				id: row.ID, collected: row.CollectedAt, cpu: row.CpuUsagePct,
				total: uint64(row.MemTotalBytes), available: uint64(row.MemAvailableBytes), tempMax: row.TempMaxCelsius,
				fanMax: row.FanMaxRpm,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	samples := make([]Sample, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- { // DESC → ASC
		r := rows[i]
		at, err := jsonx.ParseTime(r.collected)
		if err != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("metric sample %d has corrupt collected_at %q", r.id, r.collected))
		}
		s := Sample{CollectedAt: at, Mem: &MemUsage{TotalBytes: r.total, AvailableBytes: r.available}}
		if r.cpu.Valid {
			v := r.cpu.Float64
			s.CPUPercent = &v
		}
		if r.tempMax.Valid {
			v := r.tempMax.Float64
			s.Temps = []ThermalReading{{Name: "max", Celsius: v}}
		}
		if r.fanMax.Valid {
			s.Fans = []FanReading{{Name: "max", RPM: uint64(r.fanMax.Float64)}}
		}
		samples = append(samples, s)
	}
	return samples, nil
}

// PruneHistory 应用保留策略,返回删除行数。双轴在同一事务内依次
// 生效:①collected_at 早于 (now−MaxAge) 的行删除(MaxAge>0 时);
// ②剩余行按时间序保留最新 MaxRows 条,更早的删除(MaxRows>0 时)。
// 行数封顶让单表体积有与采样节律解耦的硬上界;两轴同时作用时,过期
// 先行、封顶收口。
func PruneHistory(ctx context.Context, db ControlDB, p RetentionPolicy, now time.Time) (int64, error) {
	if now.IsZero() {
		return 0, errs.E(errs.CodeSchemaInvalid, "prune requires an evaluation time", "field", "now")
	}
	p = p.withDefaults()
	var deleted int64
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if p.MaxAge > 0 {
			cutoff := jsonx.FormatTime(now.UTC().Add(-p.MaxAge))
			n, err := opdb.New(tx).DeleteSystemMetricsBefore(ctx, cutoff)
			if err != nil {
				return fmt.Errorf("system: prune by age: %w", err)
			}
			deleted += n
		}
		if p.MaxRows > 0 {
			n, err := opdb.New(tx).PruneSystemMetricsToLatestRows(ctx, int64(p.MaxRows))
			if err != nil {
				return fmt.Errorf("system: prune by rows: %w", err)
			}
			deleted += n
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
