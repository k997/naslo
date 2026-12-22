package migrations

// v21:sync_jobs 的日程窗口消费列(naslo-beq「sync 日程驱动:S2 slot 制」,
// docs/architecture.md §11「内部日程用于备份、同步……只触发明确任务;
// 不回放无限积压」)。
//
// 为什么只有一列:日程「词汇」本身(schedule word)随 Spec 进 spec_json
// ——它是任务规格的一部分,由域内准入(mvpSpecRefusal)把守,v016 的
// 「存了不能执行的词汇等于埋一个将来必然误读的字段(S2 教训)」由此兑现:
// 只存能解释的词({} 或 {"dailyAtUtc":"HH:MM"}),不解释的词在准入处
// typed 拒绝,schema 不需要新列。本列存的是另一类事实——调度窗口的
// 「消费事实」(last_scheduled_slot):单调 CAS(last < slot)的唯一
// 落点,语义与 backup_tasks.last_scheduled_slot 同族(v015 先例):
//
//   - '' = 从未消费;
//   - 8 位 UTC 日期("20060102",定宽,字典序即时间序)= 已消费的最近
//     窗口;只看「最近一个到期 slot」,错过(停机一周)最多补 1 次,
//     不回放积压。
//
// CHECK 钉住词形('' 或 8 位数字),半截/畸形 slot 进不了库——与 v016
// 的 digest 列 CHECK 同一纪律:畸形证据绝不冒充事实。

const syncScheduleColumnV21 = `
ALTER TABLE sync_jobs ADD COLUMN last_scheduled_slot TEXT NOT NULL DEFAULT ''
	CHECK (last_scheduled_slot = ''
		OR (length(last_scheduled_slot) = 8
			AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]'))`

func init() {
	register(Migration{Version: 21, SQL: syncScheduleColumnV21})
}
