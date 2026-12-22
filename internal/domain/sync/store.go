package sync

// 域表持久化助手(sync_jobs/sync_runs/sync_items/sync_conflicts/
// sync_history_heads,迁移 v016)。写纪律(docs/lessons/persistence.md):
// 全部写走单写入口 Mutate;状态迁移是单语句 CAS(UPDATE ... WHERE
// state=<期望>)— RowsAffected 两段式:err 先上抛,影响行数 != 1 是
// typed 冲突(行在脚下移动过),0 行不是成功。时间戳统一 jsonx UTC 定宽
// 存储,读回 parseTimeOrNow 容忍漂移(不可解析读作 now = 保守不陈旧)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// sqlTx 是事务面的本地别名(端口签名用它,避免各处 import 长名)。
type sqlTx = *sql.Tx

// DB 是引擎的持久化面:生产 *sqlite.DB 满足它;测试包装它建模单写面
// (writeGate,files 域同款 seam)。文件 I/O 与 transport 调用永远在
// 事务外;事务只含 SQL。
type DB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// nowUTC 是引擎的时钟读点(UTC)。
func nowUTC() time.Time { return time.Now().UTC() }

// parseTimeOrNow 容忍存储时间戳漂移的读路径。
func parseTimeOrNow(s string) time.Time {
	if t, err := jsonx.ParseTime(s); err == nil {
		return t
	}
	return time.Now().UTC()
}

// parseTimeOrZero 读授权事实戳(naslo-dpt.6):” = 未授权(零值);
// 不可解析的非空值同样读作零值——fail closed,损坏的授权证据绝不是
// 授权,删除传播在不可信证据上绝不执行(与 parseTimeOrNow 的「读作
// now = 保守不陈旧」方向相反:这里保守方向是「不授权」)。
func parseTimeOrZero(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := jsonx.ParseTime(s); err == nil {
		return t
	}
	return time.Time{}
}

// ---------------------------------------------------------------------------
// sync_jobs
// ---------------------------------------------------------------------------

// specJSON 把任务规格规范化为 canonical JSON 存储。
func specJSON(spec Spec) (string, error) {
	b, err := jsonx.CanonicalJSON(spec)
	if err != nil {
		return "", fmt.Errorf("sync: canonicalize job spec: %w", err)
	}
	return string(b), nil
}

// insertJobTx 在事务内插入一行已通过准入检查的任务。
func insertJobTx(tx *sql.Tx, row JobRow, spec Spec, now time.Time) error {
	sj, err := specJSON(spec)
	if err != nil {
		return err
	}
	stamp := jsonx.FormatTime(now)
	n, err := opdb.New(tx).InsertSyncJob(context.Background(), opdb.InsertSyncJobParams{
		Uid: row.UID, SpecJson: sj, SourceStorage: spec.Source.StorageUID,
		DestinationStorage: spec.Destination.StorageUID, FilterRevision: spec.FilterRevision,
		CreatedAt: stamp, UpdatedAt: stamp,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "sync job", row.UID); err != nil {
		return err
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncJob(context.Background(), row.UID)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.E(errs.CodeInternal, "sync: inserted job is absent on transactional readback", "job", row.UID)
	}
	if err != nil {
		return err
	}
	if stored.SpecJson != sj || stored.SourceStorage != spec.Source.StorageUID ||
		stored.DestinationStorage != spec.Destination.StorageUID || stored.FilterRevision != spec.FilterRevision ||
		stored.LastScheduledSlot != "" || stored.DeleteAuthorizedAt != "" ||
		stored.CreatedAt != stamp || stored.UpdatedAt != stamp {
		return errs.E(errs.CodeInternal, "sync: inserted job differs from its transactional readback", "job", row.UID)
	}
	return nil
}

// jobRowOf 把 spec_json 解回 JobRow(存储容差读路径)。
func jobRowOf(uid string, sj string, filterRevision int64) (JobRow, error) {
	var spec Spec
	if err := json.Unmarshal([]byte(sj), &spec); err != nil {
		return JobRow{}, fmt.Errorf("sync job %s: spec_json is not a Spec: %w", uid, err)
	}
	return JobRow{
		UID:            uid,
		Source:         spec.Source,
		Destination:    spec.Destination,
		Direction:      spec.Direction,
		Mode:           spec.Mode,
		ConflictPolicy: spec.ConflictPolicy,
		DeletePolicy:   spec.DeletePolicy,
		FilterRevision: spec.FilterRevision,
		// 日程词随 spec_json 往返(naslo-beq);存量行无该键 → 零值=手动,
		// 永不自排。last_scheduled_slot 是独立列(v021),由调度器自己的
		// 装载路径读取,不进这个容差读路径。
		Schedule: spec.Schedule,
	}, nil
}

// GetJob 读一个任务行(导出读面:任务控制/详情消费)。未知 uid typed
// NOT_FOUND;读失败逐字上抛(证据通道失效不是「没有这个任务」)。
func (s *Store) GetJob(ctx context.Context, uid string) (JobRow, error) {
	var out JobRow
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getJobTx(ctx, q, uid)
		return err
	})
	return out, err
}

// getJobTx 在事务/查询内装载一个任务行。delete_authorized_at(v035)随
// 行装载:它是运行路径删除传播 armed 判定与授权面的事实源。
func getJobTx(ctx context.Context, q sqlite.Querier, uid string) (JobRow, error) {
	stored, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSyncJob(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return JobRow{}, errs.E(errs.CodeNotFound, "sync job "+uid+" not found")
	}
	if err != nil {
		return JobRow{}, fmt.Errorf("sync: load job %s: %w", uid, err)
	}
	row, err := jobRowOf(stored.Uid, stored.SpecJson, stored.FilterRevision)
	if err != nil {
		return JobRow{}, err
	}
	row.DeleteAuthorizedAt = parseTimeOrZero(stored.DeleteAuthorizedAt)
	row.Paused = stored.Paused != 0
	return row, nil
}

// ---------------------------------------------------------------------------
// sync_runs
// ---------------------------------------------------------------------------

// RunRow 是一行 sync_runs。
type RunRow struct {
	UID                 string
	JobUID              string
	State               string
	SourceIdentity      string
	DestinationIdentity string
	ScanID              string
	Coverage            RunCoverage
	BaselineHead        string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// insertRunTx 建立 run 行(§9 状态机初始态 IDLE)。
func insertRunTx(tx *sql.Tx, row RunRow) error {
	cov, err := json.Marshal(row.Coverage)
	if err != nil {
		return err
	}
	stamp := jsonx.FormatTime(row.CreatedAt)
	err = opdb.New(tx).InsertSyncRun(context.Background(), opdb.InsertSyncRunParams{
		Uid: row.UID, JobUid: row.JobUID, State: row.State,
		SourceIdentityDigest: row.SourceIdentity, DestinationIdentityDigest: row.DestinationIdentity,
		ScanID: row.ScanID, CoverageJson: string(cov), BaselineHead: row.BaselineHead,
		CreatedAt: stamp, UpdatedAt: stamp,
	})
	return err
}

// setRunStateTx 执行 CAS 状态迁移(单语句 UPDATE ... WHERE state=from,
// RowsAffected 两段式),随迁更新身份/扫描/coverage 列。
func setRunStateTx(tx *sql.Tx, runUID, from, to string, mut func(*RunRow)) error {
	stored, err := opdb.New(tx).GetSyncRunForTransition(context.Background(), runUID)
	if err != nil {
		return fmt.Errorf("sync: load run %s: %w", runUID, err)
	}
	row := RunRow{
		UID: stored.Uid, JobUID: stored.JobUid, SourceIdentity: stored.SourceIdentityDigest,
		DestinationIdentity: stored.DestinationIdentityDigest, ScanID: stored.ScanID,
		BaselineHead: stored.BaselineHead, State: stored.State,
	}
	cov := stored.CoverageJson
	if row.State != from {
		return errs.E(errs.CodeVersionConflict,
			"sync run state moved during the transition",
			"run", runUID, "from", row.State, "expected", from, "to", to)
	}
	_ = json.Unmarshal([]byte(covOrDefault(cov)), &row.Coverage)
	if mut != nil {
		mut(&row)
	}
	covBytes, err := json.Marshal(row.Coverage)
	if err != nil {
		return err
	}
	updatedAt := jsonx.FormatTime(nowUTC())
	n, err := opdb.New(tx).UpdateSyncRunStateCAS(context.Background(), opdb.UpdateSyncRunStateCASParams{
		SourceIdentityDigest: row.SourceIdentity, DestinationIdentityDigest: row.DestinationIdentity,
		ScanID: row.ScanID, CoverageJson: string(covBytes), BaselineHead: row.BaselineHead,
		State: to, UpdatedAt: updatedAt, Uid: runUID, ExpectedState: from,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "sync run", runUID); err != nil {
		return err
	}
	stored, err = opdb.New(tx).GetSyncRunForTransition(context.Background(), runUID)
	if err != nil {
		return err
	}
	if stored.State != to || stored.SourceIdentityDigest != row.SourceIdentity ||
		stored.DestinationIdentityDigest != row.DestinationIdentity || stored.ScanID != row.ScanID ||
		stored.CoverageJson != string(covBytes) || stored.BaselineHead != row.BaselineHead ||
		stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: run transition differs from its transactional readback", "run", runUID)
	}
	return nil
}

// activeRunTx 返回任务的唯一非终态 run(每 Job 单 run),连同原始
// updated_at——NX-0501 恢复判定的陈旧性事实(不可解析时间戳读作 now =
// 保守地不陈旧:busy 应答在不可读时间戳下存活)。
func activeRunTx(ctx context.Context, q sqlite.Querier, jobUID string) (uid, state, updatedAt string, err error) {
	row, queryErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetActiveSyncRun(ctx, jobUID)
	err = queryErr
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", nil
	}
	if err != nil {
		return "", "", "", fmt.Errorf("sync: find active run of %s: %w", jobUID, err)
	}
	return row.Uid, row.State, row.UpdatedAt, nil
}

// setRunCoverageTx 在批界原位 checkpoint 累计 coverage(状态轴不动)。
// RowsAffected 两段式(naslo-dtfh/p9rj):SetSyncRunCoverage 是 :execrows,
// err 先上抛;行消失的 0 行 UPDATE typed 上抛(rowsAffectedOne)——长
// apply 的批界进度事实绝不无声丢失,0 行的读回复核由计数两段式更强达成。
func setRunCoverageTx(tx *sql.Tx, runUID string, coverage RunCoverage) error {
	cov, err := json.Marshal(coverage)
	if err != nil {
		return err
	}
	n, err := opdb.New(tx).SetSyncRunCoverage(context.Background(), opdb.SetSyncRunCoverageParams{
		CoverageJson: string(cov), UpdatedAt: jsonx.FormatTime(nowUTC()), Uid: runUID,
	})
	if err != nil {
		return err
	}
	return rowsAffectedOne(n, "run coverage checkpoint", runUID)
}

func covOrDefault(cov string) string {
	if cov == "" {
		return "{}"
	}
	return cov
}

// ---------------------------------------------------------------------------
// sync_items(逐 item 双侧基线账本——引擎的事实核心)
// ---------------------------------------------------------------------------

// ItemRow 是一行 sync_items:上次可信传输时双侧 version token + 传输
// digest + 状态。KEEP/UPDATE/CONFLICT 的全部判定都是「当前观察 vs 本行」
// 的本地比较,不读远端历史。
type ItemRow struct {
	JobUID              string
	PathKey             string
	SourceIdentity      string
	SourceVersion       string
	DestinationIdentity string
	DestinationVersion  string
	LastTransferredHash string
	LastSuccessRun      string
	ItemActionID        string
	State               string
	UpdatedAt           time.Time
}

// listItemsTx 装载任务的基线账本(按 pathKey 键控)。
func listItemsTx(ctx context.Context, q sqlite.Querier, jobUID string) (map[string]ItemRow, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSyncItems(ctx, jobUID)
	if err != nil {
		return nil, fmt.Errorf("sync: list items of %s: %w", jobUID, err)
	}
	out := map[string]ItemRow{}
	for _, stored := range rows {
		r := ItemRow{
			JobUID: stored.JobUid, PathKey: stored.PathKey, SourceIdentity: stored.SourceIdentity,
			SourceVersion: stored.SourceVersion, DestinationIdentity: stored.DestinationIdentity,
			DestinationVersion: stored.DestinationVersion, LastTransferredHash: stored.LastTransferredHash,
			LastSuccessRun: stored.LastSuccessRun, ItemActionID: stored.ItemActionID, State: stored.State,
			UpdatedAt: parseTimeOrNow(stored.UpdatedAt),
		}
		out[r.PathKey] = r
	}
	return out, nil
}

// upsertItemPreparedTx 在复制之前记录 ITEM_PREPARED 意图行(三段式第一段:
// 意图先行)。wantHash 是本次复制必须产出的源 digest。
func upsertItemPreparedTx(tx *sql.Tx, jobUID, pathKey, actionID, srcIdentity, srcVersion, dstIdentity, wantHash string, now time.Time) error {
	return opdb.New(tx).UpsertPreparedSyncItem(context.Background(), opdb.UpsertPreparedSyncItemParams{
		JobUid: jobUID, PathKey: pathKey, SourceIdentity: srcIdentity, SourceVersion: srcVersion,
		DestinationIdentity: dstIdentity, LastTransferredHash: wantHash, ItemActionID: actionID,
		State: ItemPrepared, UpdatedAt: jsonx.FormatTime(now),
	})
}

// commitItemTx 把一个已准备 item 推进到 SYNCED,记录实际目的端事实
// (三段式第三段:目的 durable 之后基线提交;destination_identity 已在
// 意图段写入)。WHERE 不钉状态——意图行是本 run 自己刚写的,行消失是
// 恒久故障不是竞态(RowsAffected 两段式上报)。
func commitItemTx(tx *sql.Tx, jobUID, pathKey, dstVersion, transferredHash, runUID string, now time.Time) error {
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).CommitSyncItem(context.Background(), opdb.CommitSyncItemParams{
		DestinationVersion: dstVersion, LastTransferredHash: transferredHash,
		LastSuccessRun: runUID, State: ItemSynced, UpdatedAt: updatedAt,
		JobUid: jobUID, PathKey: pathKey,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "prepared item", pathKey); err != nil {
		return err
	}
	stored, err := opdb.New(tx).GetSyncItem(context.Background(), opdb.GetSyncItemParams{JobUid: jobUID, PathKey: pathKey})
	if err != nil {
		return err
	}
	if stored.DestinationVersion != dstVersion || stored.LastTransferredHash != transferredHash ||
		stored.LastSuccessRun != runUID || stored.State != ItemSynced || stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: committed item differs from its transactional readback", "job", jobUID, "path", pathKey)
	}
	return nil
}

// setItemStateTx 把 item 移入非同步结果状态(FAILED/CONFLICTED/KEPT_REMOTE)。
// RowsAffected 两段式:行消失/存储异常下的 0 行 UPDATE 按 typed 上抛
// (rowsAffectedOne),绝不静默当成功——意图行停留 ITEM_PREPARED 的
// fail-safe 由恢复面按 uncertain 处理,不靠这里吞证据。
func setItemStateTx(tx *sql.Tx, jobUID, pathKey, state string, now time.Time) error {
	n, err := opdb.New(tx).SetSyncItemState(context.Background(), opdb.SetSyncItemStateParams{
		State: state, UpdatedAt: jsonx.FormatTime(now), JobUid: jobUID, PathKey: pathKey,
	})
	if err != nil {
		return err
	}
	return rowsAffectedOne(n, "item", pathKey)
}

// refreshKeptEqualItemTx 把一条 §8.2 行3 KEEP(双侧独立变化但内容相等,
// apply 已当场双侧重验通过——engine.go applyKeepEqualBaseline)的基线行
// 刷新到当前对。CAS 钉可信态(基线判定只读 SYNCED/KEPT_REMOTE 行,脚下
// 状态变了拒绝——rowsAffectedOne 两段式),状态落 SYNCED:两侧都在、
// 内容被证相等。last_success_run 记本轮:本轮是重新证明并刷新该行的
// run;item_action_id 一并清空——刷新不是传输,不携带在途意图。
func refreshKeptEqualItemTx(tx *sql.Tx, row ItemRow, runUID string, now time.Time) error {
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).RefreshKeptEqualSyncItemCAS(context.Background(), opdb.RefreshKeptEqualSyncItemCASParams{
		SourceIdentity: row.SourceIdentity, SourceVersion: row.SourceVersion,
		DestinationIdentity: row.DestinationIdentity, DestinationVersion: row.DestinationVersion,
		LastTransferredHash: row.LastTransferredHash, LastSuccessRun: runUID, State: ItemSynced,
		UpdatedAt: updatedAt, JobUid: row.JobUID, PathKey: row.PathKey,
		ExpectedSynced: ItemSynced, ExpectedKeptRemote: ItemKeptRemote,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "kept item", row.PathKey); err != nil {
		return err
	}
	stored, err := opdb.New(tx).GetSyncItem(context.Background(), opdb.GetSyncItemParams{JobUid: row.JobUID, PathKey: row.PathKey})
	if err != nil {
		return err
	}
	if stored.SourceIdentity != row.SourceIdentity || stored.SourceVersion != row.SourceVersion ||
		stored.DestinationIdentity != row.DestinationIdentity || stored.DestinationVersion != row.DestinationVersion ||
		stored.LastTransferredHash != row.LastTransferredHash || stored.LastSuccessRun != runUID ||
		stored.ItemActionID != "" || stored.State != ItemSynced || stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: refreshed item differs from its transactional readback", "job", row.JobUID, "path", row.PathKey)
	}
	return nil
}

// deleteBaselineItemTx 把一条路径移出 tracked 基线(naslo-dpt.6:镜像
// 删除的第三段——源与目的端都无对象后,该路径无可比较事实,基线行
// 退场)。影响行数 0 合法:无基线的删除候选(首次运行/外部新增目的端
// 对象)本就没有行,移除是幂等收尾;>1 不可能((job_uid,path_key) 是
// 主键)。与 rowsAffectedOne 的「!=1 即冲突」不同,这里的语义是「至多
// 一行」,故单独收口。
func deleteBaselineItemTx(tx *sql.Tx, jobUID, pathKey string) error {
	if err := opdb.New(tx).DeleteSyncBaselineItem(context.Background(), opdb.DeleteSyncBaselineItemParams{
		JobUid: jobUID, PathKey: pathKey,
	}); err != nil {
		return err
	}
	_, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncItem(context.Background(), opdb.GetSyncItemParams{JobUid: jobUID, PathKey: pathKey})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return errs.E(errs.CodeInternal, "sync: deleted baseline item remains on transactional readback", "job", jobUID, "path", pathKey)
}

// replaceBaselineTx 用已接纳集合整体替换任务的 tracked 基线(Rebaseline
// 的单事务重接纳;§8.2:重新确认基线)。先 DELETE 后逐行 INSERT 在同一
// 事务内:基线替换不可分裂。
func replaceBaselineTx(tx *sql.Tx, jobUID string, baseline map[string]ItemRow, now time.Time) error {
	queries := opdb.New(tx)
	if err := queries.DeleteSyncItemsForJob(context.Background(), jobUID); err != nil {
		return err
	}
	remaining, err := queries.ListSyncItems(context.Background(), jobUID)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return errs.E(errs.CodeInternal, "sync: baseline rows remain after transactional delete", "job", jobUID)
	}
	stamp := jsonx.FormatTime(now)
	for _, row := range baseline {
		if err := queries.InsertSyncBaselineItem(context.Background(), opdb.InsertSyncBaselineItemParams{
			JobUid: row.JobUID, PathKey: row.PathKey, SourceIdentity: row.SourceIdentity,
			SourceVersion: row.SourceVersion, DestinationIdentity: row.DestinationIdentity,
			DestinationVersion: row.DestinationVersion, LastTransferredHash: row.LastTransferredHash,
			LastSuccessRun: row.LastSuccessRun, ItemActionID: row.ItemActionID,
			State: row.State, UpdatedAt: stamp,
		}); err != nil {
			return err
		}
	}
	stored, err := queries.ListSyncItems(context.Background(), jobUID)
	if err != nil {
		return err
	}
	if len(stored) != len(baseline) {
		return errs.E(errs.CodeInternal, "sync: replacement baseline count differs from its transactional readback", "job", jobUID)
	}
	for _, got := range stored {
		want, ok := baseline[got.PathKey]
		if !ok || got.JobUid != jobUID || got.SourceIdentity != want.SourceIdentity ||
			got.SourceVersion != want.SourceVersion || got.DestinationIdentity != want.DestinationIdentity ||
			got.DestinationVersion != want.DestinationVersion || got.LastTransferredHash != want.LastTransferredHash ||
			got.LastSuccessRun != want.LastSuccessRun || got.ItemActionID != want.ItemActionID ||
			got.State != want.State || got.UpdatedAt != stamp {
			return errs.E(errs.CodeInternal, "sync: replacement baseline differs from its transactional readback", "job", jobUID, "path", got.PathKey)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// sync_conflicts
// ---------------------------------------------------------------------------

// ConflictRow 是一行 sync_conflicts(OPEN = 未决,留给显式决议面)。
type ConflictRow struct {
	UID          string
	JobUID       string
	RunUID       string
	PathKey      string
	SourceDigest string
	DestDigest   string
	Detail       map[string]string
	State        string
	CreatedAt    time.Time
}

// insertConflictTx 记录一条未决冲突(FAIL 策略:只记事实,不写数据)。
func insertConflictTx(tx *sql.Tx, row ConflictRow) error {
	detail, err := json.Marshal(row.Detail)
	if err != nil {
		return err
	}
	stamp := jsonx.FormatTime(row.CreatedAt)
	return opdb.New(tx).InsertSyncConflict(context.Background(), opdb.InsertSyncConflictParams{
		Uid: row.UID, JobUid: row.JobUID, RunUid: row.RunUID, PathKey: row.PathKey,
		SourceDigest: row.SourceDigest, DestinationDigest: row.DestDigest,
		DetailJson: string(detail), CreatedAt: stamp, UpdatedAt: stamp,
	})
}

// countOpenConflictsTx 返回任务的 OPEN 冲突行数(测试/报告面)。
func countOpenConflictsTx(ctx context.Context, q sqlite.Querier, jobUID string) (int, error) {
	n, err := opdb.New(sqlite.ReadOnly{Querier: q}).CountOpenSyncConflicts(ctx, jobUID)
	if err != nil {
		return 0, err
	}
	count := int(n)
	if int64(count) != n {
		return 0, errs.E(errs.CodeInternal, "sync: open conflict count exceeds the platform integer range", "job", jobUID)
	}
	return count, nil
}

// ---------------------------------------------------------------------------
// sync_history_heads(dbHistory:HistorySource 默认实现)
// ---------------------------------------------------------------------------

// insertHeadTx 记录基线头(insert-or-replace:同一基线可合法地被重录)。
func insertHeadTx(tx *sql.Tx, rec HeadRecord) error {
	incs, err := json.Marshal(rec.EndpointIncarnations)
	if err != nil {
		return err
	}
	return opdb.New(tx).UpsertSyncHistoryHead(context.Background(), opdb.UpsertSyncHistoryHeadParams{
		JobUid: rec.JobUID, Head: rec.Head, EndpointIncarnationsJson: string(incs),
		FilterRevision: rec.FilterRevision, Validity: rec.Validity,
		RecordedAt: jsonx.FormatTime(rec.RecordedAt),
	})
}

// markHeadUnknownTx 把原头翻成 HISTORY_UNKNOWN(§8.2:失效要求重新确认)。
// RowsAffected 两段式(naslo-dtfh/p9rj):MarkSyncHistoryHeadUnknown 是
// :execrows,走生成调用 + rowsAffectedOne 收口(手写逐字 SQL 双源已删,
// 消除与 sync.sql 的漂移风险)。(job_uid,head) 主键 ⇒ 至多一行:WHERE
// 不命中的 0 行 UPDATE typed 上抛——「头已标不可用」绝不被静默当成功。
func markHeadUnknownTx(tx *sql.Tx, jobUID, head string, now time.Time) error {
	n, err := opdb.New(tx).MarkSyncHistoryHeadUnknown(context.Background(), opdb.MarkSyncHistoryHeadUnknownParams{
		Validity: HeadHistoryUnknown, RecordedAt: jsonx.FormatTime(now), JobUid: jobUID, Head: head,
	})
	if err != nil {
		return err
	}
	return rowsAffectedOne(n, "sync history head", jobUID+"/"+head)
}

// dbHistory 是 HistorySource 的默认控制库实现。
type dbHistory struct {
	db DB
}

// LatestHead 返回最近记录的头(任意有效性)。
func (h dbHistory) LatestHead(ctx context.Context, jobUID string) (HeadRecord, bool, error) {
	var rec HeadRecord
	err := h.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetLatestSyncHistoryHead(ctx, jobUID)
		if err != nil {
			return err
		}
		rec.JobUID, rec.Head, rec.FilterRevision, rec.Validity = row.JobUid, row.Head, row.FilterRevision, row.Validity
		incs, recorded := row.EndpointIncarnationsJson, row.RecordedAt
		_ = json.Unmarshal([]byte(incs), &rec.EndpointIncarnations)
		rec.RecordedAt = parseTimeOrNow(recorded)
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return HeadRecord{}, false, nil
	}
	if err != nil {
		return HeadRecord{}, false, err
	}
	return rec, true, nil
}

// RecordHeadTx 在调用方事务内插入头。
func (h dbHistory) RecordHeadTx(tx sqlTx, rec HeadRecord) error {
	return insertHeadTx(tx, rec)
}

// MarkHeadUnknownTx 在调用方事务内使头失效。
func (h dbHistory) MarkHeadUnknownTx(tx sqlTx, jobUID, head string, now time.Time) error {
	return markHeadUnknownTx(tx, jobUID, head, now)
}

// ---------------------------------------------------------------------------
// 共用
// ---------------------------------------------------------------------------

// rowsAffectedOne 是 RowsAffected 两段式的收口:err 先上抛;影响行数 != 1
// 是 typed 版本冲突(行在脚下移动/消失),0 行绝不是成功。
func rowsAffectedOne(n int64, what, key string) error {
	if n != 1 {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("sync %s %s moved underneath the write (affected %d rows)", what, key, n))
	}
	return nil
}
