package recovery

// rollback.go — 平文件回滚(审计裁决的 nas-recovery 形状之一:平文件
// 回滚+三件套处理)。restore 替库把旧世界保留为 .pre-restore 回滚产物;
// 回滚把它按同样的崩溃窗口纪律放回活路径,被置换下来的恢复世界保留为
// .pre-rollback 弃置产物(可指认,不删除)。
//
// 停服前提与 restore 同一证据面(naslo-hi4y):回滚 rename 活库,活库
// 持有探针(liveprobe.go,可注入)先于一切数据目录变更——有进程持有
// 活库即 typed 拒绝、零变更,不静默停服(停服是 systemd/操作员腿)。
//
// 会话裁决(naslo-avp 重立,DB 世界;architecture.md §13「凭据恢复后
// 撤销旧会话,不能复活旧登录」):会话迁入控制库后,回滚产物库
// (.pre-restore)就是替库前的整个旧世界,自带 ACTIVE 会话行——晋升前
// 必须整体撤销(revokeSessionsBeforePromotion,与 restore 的候选撤销
// 同一 helper),回滚才不会把旧登录原样带回来。旧裁决「回滚不再作废
// 会话店」的前提(会话店是库旁文件,回滚不触碰库)随迁移失效;
// 「回滚自身不引入会话损失」的精神保留:被撤销的只是产物库里复活即
// 幽灵的行,不是回滚这个动作额外追加了损失。崩溃重跑幂等(重跑再撤销
// 0 行)。
//
// 程序级 A/B 目录回滚(独立版本目录+原子指针)是 naslo-so9.2 的自升级
// 面,落在 upgrade.go(与.restore/.pre-restore 平文件回滚相互独立:本
// 文件只做控制库的平文件回滚)。
//
// 崩溃窗口(重跑 RollbackOffline 幂等修复):
//
//	活库在场+产物在场     → 置换(主文件先于 side file 改名)
//	活库缺席+产物在场     → 续:side file 配对+提升
//	产物缺席+弃置产物在场 → 已回滚,如实回答 already
//	marker 在场           → typed 拒绝(先解决中断的 restore)

import (
	"context"
	"fmt"
	"os"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// RollbackOptions 是一次平文件回滚的输入。
type RollbackOptions struct {
	// DataDir 是目标数据目录(显式输出目标)。
	DataDir string
	// Confirm 是操作员确认门(false = typed 428,零变更)。
	Confirm bool
	// LiveHoldProbe 是活库持有探针的可注入缝(与 RestoreOptions 同形,
	// naslo-hi4y):输入活库主文件路径,报告「是否有进程仍持有它」与
	// 线索词。nil = 生产探针(liveprobe.go);held=true 时 RollbackOffline
	// 在任何数据目录变更(含产物库的会话撤销)之前 typed 拒绝。
	LiveHoldProbe func(path string) (held bool, detail string)
}

// RollbackReceipt 是一次回滚的事实回执。
type RollbackReceipt struct {
	DBIncarnation     string `json:"dbIncarnation"` // 回滚后观察值
	SchemaVersion     int64  `json:"schemaVersion"`
	DiscardedArtifact string `json:"discardedArtifact"` // 被置换下的恢复世界
	AlreadyRolledBack bool   `json:"alreadyRolledBack"`
}

// RollbackOffline 把 .pre-restore 回滚产物放回活路径。
func RollbackOffline(ctx context.Context, opts RollbackOptions) (RollbackReceipt, error) {
	if opts.DataDir == "" {
		return RollbackReceipt{}, errs.E(errs.CodeSchemaInvalid, "recovery: data-dir is required", "field", "dataDir")
	}
	if info, err := os.Stat(opts.DataDir); err != nil || !info.IsDir() {
		return RollbackReceipt{}, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", opts.DataDir)
	}
	if !opts.Confirm {
		return RollbackReceipt{}, errs.E(errs.CodePreconditionRequired,
			"rollback replaces the control database and requires explicit confirmation",
			"action", "rollback", "confirm", "required")
	}
	// 中断的 restore 必须先解决(marker 不明禁止自动二选一:回滚与续跑
	// 的替库对「活库缺席」的解释互相冲突,不允许并存)。
	if marker, err := LoadCommitMarker(opts.DataDir); err != nil {
		return RollbackReceipt{}, err
	} else if marker != nil {
		return RollbackReceipt{}, recoveryRequired(
			"a restore commit marker is present; finish or resolve the interrupted restore before rolling back",
			"action", "rollback")
	}

	live := dbPath(opts.DataDir)
	artifact := live + rollbackArtifactSuffix
	discard := live + discardArtifactSuffix

	if _, err := os.Lstat(artifact); err != nil {
		if !os.IsNotExist(err) {
			return RollbackReceipt{}, fmt.Errorf("recovery: stat rollback artifact: %w", err)
		}
		// 产物不在:弃置产物在场=已回滚(幂等重跑);否则无事可回。
		if _, derr := os.Lstat(discard); derr == nil {
			receipt, err := observeRolledBack(ctx, opts.DataDir, discard)
			if err != nil {
				return RollbackReceipt{}, err
			}
			receipt.AlreadyRolledBack = true
			return receipt, nil
		} else if !os.IsNotExist(derr) {
			return RollbackReceipt{}, fmt.Errorf("recovery: stat discarded artifact: %w", derr)
		}
		return RollbackReceipt{}, errs.E(errs.CodeNotFound,
			"recovery: no rollback artifact is present (nothing to roll back)",
			"artifact", artifact)
	}

	// 防御性停服探针(naslo-hi4y,与 restore 同形;探针本体的锁语义
	// 实机钉死见 liveprobe.go):回滚同样 rename 活库——nasd 仍持活库
	// 时,它的已打开 fd 会继续写被改名进弃置产物的库,产物晋升后新旧
	// 库脑裂(活库 rename 脑裂面与 restore 同形)。探针先于一切数据目
	// 录变更(含产物库的会话撤销):拒绝即零变更。未停服=typed 拒绝并
	// 报告操作员动作,不静默停服(停服是 systemd/操作员腿,与 restore
	// 同一语义);已回滚的幂等重跑(产物缺席,纯观察零变更)不设此闸。
	probe := opts.LiveHoldProbe
	if probe == nil {
		probe = probeLiveDBHeld
	}
	if held, detail := probe(live); held {
		return RollbackReceipt{}, errs.E(errs.CodePreconditionRequired,
			"the live control database is still held by a running process; nasd may still be running — stop it first (systemctl stop nasd) and rerun",
			"action", "rollback", "probe", detail, "path", live)
	}

	// 晋升前撤销产物库的 ACTIVE 会话行(§13:回滚不复活旧登录;文件
	// 头会话裁决段)。必须在置换序列最前、产物还在原名时处理——helper
	// 内部干净关闭收掉 -wal 之后,下面的改名序列才动它。失败=typed
	// 拒绝,回滚中止(撤销先于一切改名:两界都原样);幂等:上次尝试
	// 已撤过的产物,这里再撤销 0 行。
	if _, _, err := revokeSessionsAndPushTargetsBeforePromotion(ctx, artifact); err != nil {
		return RollbackReceipt{}, err
	}

	// 属主对齐(naslo-wyb):产物(与配对 side file)晋升前对齐数据
	// 目录属主——晋升带着正确属主落活路径,nasd(数据目录属主)才开得
	// 开库。改名前失败=确定性拒绝,两界原样,重跑收敛(上面的撤销幂等,
	// 重复对齐=零动作)。
	if err := alignOwnership(artifact, opts.DataDir); err != nil {
		return RollbackReceipt{}, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := alignOwnership(artifact+suffix, opts.DataDir); err != nil {
			return RollbackReceipt{}, err
		}
	}

	// 置换序列:活库主文件先改名(绝不先改 wal——先改 wal 会孤儿化已
	// 提交帧),随后 side file 进弃置产物;老世界的 wal/shm 先回活路径,
	// 主文件最后提升;目录 fsync 收口。每个中间态可由重跑续完。
	if _, err := os.Lstat(live); err == nil {
		if err := os.Rename(live, discard); err != nil {
			return RollbackReceipt{}, fmt.Errorf("recovery: discard live database: %w", err)
		}
		for _, suffix := range []string{"-wal", "-shm"} {
			if err := os.Rename(live+suffix, discard+suffix); err != nil && !os.IsNotExist(err) {
				return RollbackReceipt{}, fmt.Errorf("recovery: discard %s: %w", suffix, err)
			}
		}
	} else if !os.IsNotExist(err) {
		return RollbackReceipt{}, fmt.Errorf("recovery: stat live database: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Rename(artifact+suffix, live+suffix); err != nil && !os.IsNotExist(err) {
			return RollbackReceipt{}, fmt.Errorf("recovery: restore %s sidecar: %w", suffix, err)
		}
	}
	if err := os.Rename(artifact, live); err != nil {
		return RollbackReceipt{}, fmt.Errorf("recovery: promote rollback artifact: %w", err)
	}
	if err := syncDir(opts.DataDir); err != nil {
		return RollbackReceipt{}, err
	}
	return observeRolledBack(ctx, opts.DataDir, discard)
}

// observeRolledBack 是回滚后的写后必观察:重新打开实际状态,完整性与
// 外键干净(无 manifest 可对照——回滚把世界放回替库前,如实报告观察
// 到的 schema/化身)。不过=typed OPERATION_UNCERTAIN。
func observeRolledBack(ctx context.Context, dataDir, discard string) (RollbackReceipt, error) {
	receipt := RollbackReceipt{DiscardedArtifact: discard}
	q, err := sqlite.OpenReadOnlyFile(dbPath(dataDir))
	if err != nil {
		return receipt, errs.E(errs.CodeOperationUncertain,
			"rolled-back database failed verification", "cause", err.Error(),
			"discardedArtifact", discard)
	}
	defer func() { _ = q.Close() }()
	meta, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaFacts(ctx)
	if err != nil {
		return receipt, errs.E(errs.CodeOperationUncertain,
			"rolled-back database carries no readable nas_meta", "cause", err.Error(),
			"discardedArtifact", discard)
	}
	version, incarnation := meta.SchemaVersion, meta.DbIncarnation
	if v, err := integrityViolations(ctx, q); err != nil || len(v) > 0 {
		detail := "integrity_check failed"
		if err != nil {
			detail = "integrity_check error: " + err.Error()
		} else {
			detail = "integrity_check: " + configarchive.BoundedLines(v)
		}
		return receipt, errs.E(errs.CodeOperationUncertain,
			"rolled-back database failed verification", "cause", detail,
			"discardedArtifact", discard)
	}
	if v, err := foreignKeyViolations(ctx, q); err != nil || len(v) > 0 {
		detail := "foreign_key_check failed"
		if err != nil {
			detail = "foreign_key_check error: " + err.Error()
		} else {
			detail = "foreign_key_check: " + configarchive.BoundedLines(v)
		}
		return receipt, errs.E(errs.CodeOperationUncertain,
			"rolled-back database failed verification", "cause", detail,
			"discardedArtifact", discard)
	}
	receipt.DBIncarnation = incarnation
	receipt.SchemaVersion = version
	return receipt, nil
}
