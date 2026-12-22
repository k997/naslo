package migrations

// v58:metric_samples 风扇轴(naslo-04ke,docs/architecture.md §10 "风扇
// 默认监控")。
//
// fan_max_rpm:本样本 hwmon 风扇读数的最高转速,可空(NULL = 宿主无
// hwmon 风扇传感器或全部读失败——合法缺席,VM 常态;与 temp_max_
// celsius 同词:单值聚合的是"仪表盘事实",逐传感器读数住在采集端的
// Sample.Fans,不进采样流水)。0 RPM 是合法读数(真实停转的风扇,
// beszel fans.go 同款保留),照落不 NULL——缺席只能是"没有读数",
// 从不用 0 化妆(docs/lessons/concurrency.md §7)。
//
// ALTER ADD COLUMN(可空、无 CHECK)是 SQLite 的原生增量,老行新列
// 读作 NULL = 历史样本没有这条事实,语义自洽,无需表重建。
const metricFanRpmV58 = `ALTER TABLE metric_samples ADD COLUMN fan_max_rpm REAL`

func init() { register(Migration{Version: 58, SQL: metricFanRpmV58}) }
