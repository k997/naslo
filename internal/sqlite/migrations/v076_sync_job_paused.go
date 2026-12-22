package migrations

// v76:sync_jobs 的调度暂停列(naslo-y6b1,architecture.md §11「内部日程用于
// 备份、同步……只触发明确任务」+ §2.5 任务控制语义)。
//
// 暂停的是「调度」不是「任务能力」:paused=1 的任务不再被自调度循环触发
// (停止未来自动触发),手动 Run Now 仍然可用(显式用户动作),在途 run 不被
// 强制中断(协作式中止只在操作面取消时发生)。与备份任务的 enabled 语义
// 同族但不同词——备份侧停用即拒绝运行,同步侧暂停只关调度门,两个词不
// 互相冒充(Cancel/Pause/Disable/Rebaseline 是四个动作)。
//
// 为什么只有一列:暂停是调度门的一个事实位,不是新状态机——run 的状态机
// (§8.2)不因暂停改变,基线/端点引用/删除传播授权全部原样保留。默认 0 =
// 存量任务不受影响(升级不改变任何任务的调度命运)。

const syncJobPausedColumnV76 = `
ALTER TABLE sync_jobs ADD COLUMN paused INTEGER NOT NULL DEFAULT 0
	CHECK (paused IN (0,1));`

func init() {
	register(Migration{Version: 76, SQL: syncJobPausedColumnV76,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('sync_jobs') WHERE name = 'paused')`})
}
