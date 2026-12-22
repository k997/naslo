package migrations

// v65:临时快照视图的恢复证据表 protection_view_leases(naslo-vk0m)。
// dpt.8 的视图生命周期在进程内退路上闭合(创建之后的每个退出路径都过
// 释放腿),但 CreateSnapshot 成功到释放完成之间 SIGKILL 时视图名只在
// 进程内存里——boot 清点无重观察入口,残留临时快照永久留存(2026-10-18
// 全仓审查证实的 P2 缺陷:§8.1「任何退出路径都过释放腿」在崩溃路径不
// 成立)。
//
// 行语义:一行 = 一次视图创建的可回收证据(运行前先落,捕获/释放期间
// 崩溃时它就是启动清点的输入):
//
//	state       OPEN|RELEASED|RESIDUAL(DDL CHECK 钉死词汇)
//	            OPEN     = 视图可能仍在(创建后、释放证实前);
//	            RELEASED = 释放已证实缺席(引擎事后重列);
//	            RESIDUAL = 确定性拒绝释放——真实残留事实(note 携带原因,
//	                       确定性失败不重试,discipline 6);
//	释放结局不可证明(ErrUncertain)不落词:行保持 OPEN,是下一次
//	boot 清点/运行续跑的重观察入口(三态纪律:不确定要可观察)。
//	outcome_note 结算注记(512 字节预算,失败投影有界)。
//
//	uid 由 (op_id, snapshot_name) 单向派生(bvl- 前缀,keys 同族纪律):
//	同一运行的同一视图名幂等收敛到同一行;跨续跑的新视图是新行。
//	本表是恢复证据,不是账本:RELEASED 行保留(留痕),无删路。
//
//	索引:boot 清点扫 state='OPEN'(created_at, uid 序);运行续跑扫
//	本 op 的 OPEN 行(op_id, state)。
const protectionViewLeasesV65 = `
CREATE TABLE protection_view_leases (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bvl-*' AND length(uid) = 28),
	op_id TEXT NOT NULL CHECK (length(op_id) >= 1 AND length(op_id) <= 128),
	run_key TEXT NOT NULL CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	space_uid TEXT NOT NULL CHECK (length(space_uid) >= 1 AND length(space_uid) <= 256),
	snapshot_name TEXT NOT NULL CHECK (length(snapshot_name) >= 1 AND length(snapshot_name) <= 256),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','RELEASED','RESIDUAL')),
	outcome_note TEXT NOT NULL DEFAULT '' CHECK (length(outcome_note) <= 512),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	settled_at TEXT NOT NULL DEFAULT '' CHECK (settled_at = '' OR length(settled_at) = 30)
);
CREATE INDEX idx_protection_view_leases_open ON protection_view_leases (state, created_at, uid);
CREATE INDEX idx_protection_view_leases_op ON protection_view_leases (op_id, state, uid)`

func init() {
	register(Migration{Version: 65, SQL: protectionViewLeasesV65,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'protection_view_leases')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_protection_view_leases_open')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_protection_view_leases_op')`})
}
