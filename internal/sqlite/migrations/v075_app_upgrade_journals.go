package migrations

// v75:app_upgrade_journals(naslo-vpve 官方应用升级 journal)——官方应用
// 升级的跨文件/跨进程事务记录。设计裁决(cqi3 13 故障窗口 + 用户 2026-10-24
// 裁决):
//   - journal 是版本无关的事务机制:phase/effect_issued/evidence 三列本体
//     不感知 Jellyfin/Immich 版本语义;版本支持矩阵(源版本→目标版本)是
//     集成层数据,不进本表;
//   - 恢复资格三态显式落库:pre-start-rollback(新容器未起,声明文件可从
//     备份证明恢复)/restore-required(旧容器已停,需旧声明+旧镜像恢复)/
//     manual-recovery-required(新容器已起,数据迁移可能已发生——不能证明
//     备份一致性时拒绝自动恢复保证,绝不默认回退旧镜像);
//   - settled_outcome 三态:succeeded/failed/uncertain;uncertain 保留同
//     目标围栏等待观察结算,永不静默重放(SH-19);
//   - from/to_generation 是声明代际标识(镜像 digest 或 compose 指纹,
//     词形由调用方给,本表只做有界存储)。
//
// 一应用一活跃 journal:部分唯一索引(活跃 = settled_outcome 为空或
// uncertain)保证同一 app 的第二个升级在旧 journal 到达终态前 typed 拒绝
// ——幂等重试与崩溃恢复都走同一 journal 的观察结算,不并发双开、不静默
// 重放(naslo-mcod 同款部分索引手法;uncertain 是 parked 不是终态,终态
// 只有 succeeded/failed)。

const appUpgradeJournalsV75 = `
CREATE TABLE app_upgrade_journals (
	id TEXT PRIMARY KEY CHECK (id GLOB 'upgj-*' AND length(id) = 27),
	app_uid TEXT NOT NULL CHECK (length(app_uid) = 26 AND app_uid GLOB 'app-*'),
	phase TEXT NOT NULL CHECK (phase IN ('authorized','prepared','stopped','started','verified','settled','recovery-pending')),
	effect_issued TEXT NOT NULL CHECK (length(effect_issued) > 0 AND length(effect_issued) <= 64),
	evidence TEXT NOT NULL CHECK (length(evidence) <= 4096),
	recovery_eligibility TEXT NOT NULL CHECK (recovery_eligibility IN ('none','pre-start-rollback','restore-required','manual-recovery-required')),
	settled_outcome TEXT NOT NULL CHECK (settled_outcome IN ('','succeeded','failed','uncertain')),
	from_generation TEXT NOT NULL CHECK (length(from_generation) > 0 AND length(from_generation) <= 128),
	to_generation TEXT NOT NULL CHECK (length(to_generation) > 0 AND length(to_generation) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_app_upgrade_journals_app_created
	ON app_upgrade_journals (app_uid, created_at);
CREATE UNIQUE INDEX idx_app_upgrade_journals_one_active
	ON app_upgrade_journals (app_uid) WHERE settled_outcome <> 'succeeded' AND settled_outcome <> 'failed'`

func init() {
	register(Migration{Version: 75, SQL: appUpgradeJournalsV75,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name = 'app_upgrade_journals' AND sql LIKE '%manual-recovery-required%')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_app_upgrade_journals_one_active')`})
}
