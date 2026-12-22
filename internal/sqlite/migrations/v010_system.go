package migrations

// v10:系统域轻量指标历史(naslo-uty.1,docs/architecture.md §10 "System
// 提供 CPU/Memory、主板/温度/传感器、SMART/自检、硬盘用途、UPS 和轻量
// 短期历史")。
//
// 为什么是 v010 新表:§10 把历史定性为"轻量短期"——它是采样的观测
// 流水,不是产品对象:无身份、无生命周期、无创建归属,与 v2..v9 的
// 任何一张表都无关系(零外键,与 v7 import_intents/v9 mount_records
// 的"新能力新表"落法一致)。指标采样的保留是"尽力保留到界、过期即删"
// (bounded retention),行可被 Prune 无声删除——任何有产品身份的行
// 都不允许这种删除方式,混表必然污染两边的删除纪律。
//
// metric_samples 是单写入者的采样流水(采集循环是唯一写方,写事务
// 只含 SQL):
//   - collected_at:样本采集时刻,定宽 30 字符 jsonx UTC
//     (docs/lessons/persistence.md §4,TEXT 字典序即时间序,过期
//     清理按字符串比较即正确);
//   - cpu_usage_pct:CPU 总体占用百分比,可空(NULL = 本样本不可观察:
//     首个样本无差分基线,或 /proc/stat 读失败)。缺席是合法的
//     NULL,从不落 0 冒充"空闲"(docs/lessons/concurrency.md §7:
//     失败=字段缺席,不用 false/0 化妆);
//   - mem_total_bytes/mem_available_bytes:/proc/meminfo 两列,非负
//     CHECK 钉死;MemAvailable(服务实际可用)而非 MemFree——内核
//     的 reclaimable 页属于可支配空间;
//   - temp_max_celsius:本样本 thermal_zone 读数的最高温,可空
//     (NULL = 无 thermal_zone 设备/全部读失败——合法缺席,§10 的
//     "传感器"按能力探测出现,缺席不是故障);
//   - created_at:落库时刻(诊断用;新鲜度以 collected_at 裁决)。
//
// 有界保留由应用层 Prune 执行(按 collected_at 过期 + 按行数封顶双
// 轴);索引 idx_metric_samples_collected_at 同时服务时间窗查询与
// 过期删除扫描。INTEGER 自增主键:同秒样本的稳定排序与"留最新 N 行"
// 的 DELETE 都按 id 打破平局,结果确定。
const systemV10 = `CREATE TABLE metric_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	collected_at TEXT NOT NULL CHECK (length(collected_at) = 30),
	cpu_usage_pct REAL,
	mem_total_bytes INTEGER NOT NULL CHECK (mem_total_bytes >= 0),
	mem_available_bytes INTEGER NOT NULL CHECK (mem_available_bytes >= 0),
	temp_max_celsius REAL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_metric_samples_collected_at ON metric_samples(collected_at)`

func init() {
	register(Migration{Version: 10, SQL: systemV10})
}
