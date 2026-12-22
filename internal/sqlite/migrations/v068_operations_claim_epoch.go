package migrations

// v68:operations 行落 claim 周期身份 claim_epoch(naslo-ggxo)。裸 revision
// 无法区分"同一 claim 周期内的合法推进"与"回收后的新周期":GC no-drift
// requeue 场景里 handler 封存自身行 interrupted 后迟到终态写,撞上
// settle-to-queued 再派发的新周期,死周期终态落在回收的 running 行上
// (state-only CAS 不辨周期);上一稿改钉 revision 又把同周期合法 bump
// (restore/external handler 执行中 SetOperationProgress 报进度、确认流
// ConfirmOperation)误判为异周期,活周期真实终态被拒、行永停 running
// (restore 五测确定性红,已复现取证)。
//
// 列语义:claim_epoch = 该行被 ClaimQueuedOperation(queued→running 认领
// 迁移)认领的次数。只有认领推进它——seal-interrupted、settle-requeue、
// ConfirmWith、SetProgress 等一切其他迁移与元数据写一律不碰。于是
// "周期"有了精确判据:同 claim 周期的所有写共享同一 epoch,无论期间
// revision 走了几步;re-claim 起的新周期 epoch 必然 +1,死周期迟到写
// 按构造必输。存量行回填 0(从未被认领),首认领取 1,单调不减。
//
// DEFAULT 0 兼做列级缺省,CHECK 拒绝负值(唯一写入方是认领迁移的
// claim_epoch+1,此处是 DDL 兜底)。
const operationsClaimEpochV68 = `
ALTER TABLE operations ADD COLUMN claim_epoch INTEGER NOT NULL DEFAULT 0 CHECK (claim_epoch >= 0)`

func init() {
	register(Migration{Version: 68, SQL: operationsClaimEpochV68,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('operations') WHERE name = 'claim_epoch')`})
}
