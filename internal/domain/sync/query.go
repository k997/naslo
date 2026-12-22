package sync

// query.go — Sync Job 列表的只读查询面(naslo-0t4.5.2;mobile-scope.md
// §2.2 B3「域查询+路由,由实现票定稿」)。Scheduler.scheduledJobs 是内部
// 调度循环的私有装载(装载后域内过滤,绝不导出);本文件是任务列表的导出
// 面:Store 在受理面(CreateJob)之外新增的只读动词,契约文本见
// internal/api/sync.go 的 SyncSurface.ListJobs 注释。
//
// 纪律(operation/query.go naslo-z2g 同源,notify/query.go naslo-9ip 立法):
//   - 只读:全部走 db.Read 单快照,不触任何状态机写路径(本票零写腿,
//     RowsAffected 两段式无落点);
//   - 形状校验单点在本域(limit 界、keyset 锚形状),调用方零复制——越界
//     一律 typed SCHEMA_INVALID,绝不静默当"无此行";
//   - 分页是 keyset on (created_at, uid) 降序:sync_jobs 无单调 seq 列
//     (v016 DDL),created_at 是 jsonx 定宽布局(TEXT 字典序 == 时间序),
//     uid(TEXT PRIMARY KEY)只作同刻行决胜;锚谓词是"严格更旧",不跳行、
//     不重放。operations 账本行的同款裁决,不引入签名 token 机器:任务行
//     是纯本地事实(append-only,v016 无 DELETE 通道),可伪造 cursor 至多
//     把读窗挪到别处,既不是授权边界也不是一致性边界(工程纪律 10);
//   - 多取一行探测 hasMore(探测行不进结果);
//   - 主体可见空间过滤(naslo-awqh)是调用方(装配)求值好的集合传入,
//    本域只做成员判定——授权判定原语(EffectiveStorageRW)不在本域,
//    不新建授权模型;过滤腿按批扫描推进锚,页大小契约对可见集成立。
//
// 状态投影(activeRunState/openConflicts)以域现有表为源(sync_runs 非终态
// 行、sync_conflicts OPEN 行),不造字段(mobile-scope B3「以域现有数据为
// 准」):任务此刻"在不在跑、有没有未决冲突"是 Task Center 列表需要的
// 最小状态,两者都是已有事实的计数/词汇,不是新词汇。

import (
	"context"
	"strconv"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 列表页大小纪律(notify.List/operation.ListOperations 同档:默认 100、
// 上限 500——单页响应体有界,不回放无限积压,§10)。
const (
	// ListDefaultLimit 是 Limit=0(未指定)时的页大小。
	ListDefaultLimit = 100
	// ListMaxLimit 是单页上限;越界 typed SCHEMA_INVALID(不悄悄钳制:
	// 调用方写错了就该知道)。
	ListMaxLimit = 500
)

// JobListQuery 是一次任务列表查询的参数。零值 = "从最新起、默认页大小"。
// 本域无业务过滤词:任务量面小(selfschedule.go 同判断),direction 等过滤
// 没有已确认需求,不发明(工程纪律 10)。VisibleSpaces 是主体可见空间过滤
// (naslo-awqh):任务行携带双侧空间的路径事实,读面按调用方求值好的
// Storage 有效授权集过滤——授权判定原语(EffectiveStorageRW)不在本域,
// 集合由装配传入,本域只做成员判定,不新建授权模型。
type JobListQuery struct {
	// Limit 是页大小;0 = ListDefaultLimit;越出 1..ListMaxLimit 是
	// typed SCHEMA_INVALID。
	Limit int
	// AfterCreatedAt/AfterUID 是 keyset 锚:只返回 (created_at,uid) 严格
	// 更旧的行。二者必须同空或同非空(单边锚是形状违规);AfterCreatedAt
	// 必须能按 jsonx 定宽布局解析。
	AfterCreatedAt string
	AfterUID       string
	// VisibleSpaces 是主体可见空间 UID 集(naslo-awqh):nil = 不过滤
	// (调度装载、foreign-ref 清点等部署级读者);非 nil(含空集)= 只返回
	// source 与 destination 空间都在集内的行——任务的冲突 PathKey 与预览
	// 清单携带双侧路径,单侧可见不是任务可见。空集 = 主体无可见空间,
	// 诚实空页。
	VisibleSpaces map[string]struct{}
}

// JobSummary 是一行任务的状态摘要(域现有事实的投影;wire 形状由 api 层
// 定义,装配逐字段搬运)。CreatedAt/UpdatedAt 是存储列的定宽原值(字符串
// 原样透传:续页锚必须与存储值逐字一致,不做时间往返转换)。
type JobSummary struct {
	UID            string
	Source         EndpointRef
	Destination    EndpointRef
	Direction      string
	Mode           string
	ConflictPolicy string
	DeletePolicy   string
	FilterRevision int64
	// Schedule 是准入钉住的日程词(零值=手动,永不自排);
	// LastScheduledSlot 是调度窗口消费事实('' = 从未消费,v021)。
	Schedule          Schedule
	LastScheduledSlot string
	// DeleteAuthorized 是镜像删除传播的作业级授权事实(v035 列;
	// '' = 未授权)。DeleteAuthorizedAt 是授权戳定宽原值('' 未授权)。
	DeleteAuthorized   bool
	DeleteAuthorizedAt string
	// ActiveRunState 是任务唯一非终态 run 的状态词(§9 在途词汇;
	// '' = 没有在途 run)。OpenConflicts 是 OPEN 冲突行数(FAIL 策略:
	// 只记事实不写数据,OPEN 行是未决路径)。
	ActiveRunState string
	OpenConflicts  int
	// Paused 是调度暂停位(v076;§2.5 任务控制):true = 自动调度已暂停,
	// 手动运行仍可用。UI 据此区分「可运行/调度已暂停」,不把暂停当成
	// 任务停用。
	Paused    bool
	CreatedAt string
	UpdatedAt string
}

// ListJobs 按 (created_at,uid) 新→旧返回一页任务摘要,并报告是否还有
// 更旧的行(hasMore=true 时续页锚 = 本页最后一行的 (CreatedAt,UID))。
func (s *Store) ListJobs(ctx context.Context, q JobListQuery) (jobs []JobSummary, hasMore bool, err error) {
	limit := q.Limit
	if limit == 0 {
		limit = ListDefaultLimit
	}
	if limit < 1 || limit > ListMaxLimit {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"sync: limit must be between 1 and "+strconv.Itoa(ListMaxLimit),
			"field", "limit", "max", strconv.Itoa(ListMaxLimit))
	}
	switch {
	case q.AfterCreatedAt == "" && q.AfterUID == "":
		// 从最新起。
	case q.AfterCreatedAt != "" && q.AfterUID != "":
		if _, err := jsonx.ParseTime(q.AfterCreatedAt); err != nil {
			return nil, false, errs.E(errs.CodeSchemaInvalid,
				"sync: cursor anchor must carry a canonical created_at", "field", "cursor")
		}
	default:
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"sync: cursor anchor carries exactly one of (created_at, uid)", "field", "cursor")
	}

	// 多取一行探测 hasMore(探测行不进结果)。主体过滤腿(naslo-awqh)按
	// 批扫描推进锚:可见行才数页,页大小契约(limit 可见行 + 对可见集的
	// hasMore)不因过滤漂移——不采用"先取一页再过滤"的形状(那会把被
	// 剔除行算进 limit,漏发 nextCursor 或提前宣穷尽)。不过滤腿
	// (VisibleSpaces=nil)首批即 limit+1,与既有单查形状等价。
	batch := limit + 1
	if q.VisibleSpaces != nil {
		batch = ListMaxLimit + 1
	}

	err = s.db.Read(ctx, func(qq sqlite.Querier) error {
		afterCreatedAt, afterUID := q.AfterCreatedAt, q.AfterUID
		for {
			hasCursor := int64(0)
			if afterCreatedAt != "" {
				hasCursor = 1
			}
			rows, err := opdb.New(sqlite.ReadOnly{Querier: qq}).ListSyncJobs(ctx, opdb.ListSyncJobsParams{
				HasCursor: hasCursor, AfterCreatedAt: afterCreatedAt,
				AfterUid: afterUID, Limit: int64(batch),
			})
			if err != nil {
				return err
			}
			for _, row := range rows {
				job, err := jobRowOf(row.Uid, row.SpecJson, row.FilterRevision)
				if err != nil {
					// 读面不跳坏行:spec 损坏是事实损坏,typed INTERNAL 诚实
					// 拒绝整页(绝不"当作没有继续"——原则 5;调度循环的跳行
					// 是它自己的存活纪律,不适用于读面)。
					return errs.E(errs.CodeInternal,
						"sync: job row has an unreadable spec", "job", row.Uid)
				}
				if q.VisibleSpaces != nil &&
					(!jobEndpointVisible(q.VisibleSpaces, job.Source) ||
						!jobEndpointVisible(q.VisibleSpaces, job.Destination)) {
					continue
				}
				jobs = append(jobs, JobSummary{
					UID:               job.UID,
					Source:            job.Source,
					Destination:       job.Destination,
					Direction:         job.Direction,
					Mode:              job.Mode,
					ConflictPolicy:    job.ConflictPolicy,
					DeletePolicy:      job.DeletePolicy,
					FilterRevision:    job.FilterRevision,
					Schedule:          job.Schedule,
					LastScheduledSlot: row.LastScheduledSlot,
					// 授权事实(v035):'' / 不可解析戳读作未授权(parseTimeOrZero
					// 的 fail-closed 方向);定宽原值透传(与 CreatedAt 同纪律)。
					DeleteAuthorized:   !parseTimeOrZero(row.DeleteAuthorizedAt).IsZero(),
					DeleteAuthorizedAt: row.DeleteAuthorizedAt,
					Paused:             row.Paused != 0,
					// CreatedAt/UpdatedAt 原样透传(定宽列值;续页锚逐字一致)。
					CreatedAt: row.CreatedAt,
					UpdatedAt: row.UpdatedAt,
				})
			}
			if len(rows) < batch || len(jobs) > limit {
				// 表穷尽,或已集满探测行(limit+1 可见行,探测行不进结果)。
				break
			}
			// 未穷尽且未集满:锚推进到本批最后一行,继续扫更旧的行。
			afterCreatedAt, afterUID = rows[len(rows)-1].CreatedAt, rows[len(rows)-1].Uid
		}
		return fillJobStatus(ctx, qq, jobs)
	})
	if err != nil {
		return nil, false, err
	}
	if jobs == nil {
		// 空页是空集不是 nil(notify.List 同纪律):调用方拿到即安全,
		// 不必人人补默认值。
		jobs = []JobSummary{}
	}
	if len(jobs) > limit {
		jobs = jobs[:limit]
		hasMore = true
	}
	return jobs, hasMore, nil
}

// jobEndpointVisible 钉一端空间引用的可见性判定(naslo-awqh):引用的
// 空间 UID 在主体可见集内。无绑定/不可寻址的空间不在任何主体的有效授
// 权集内(求值原语 fail-closed),引用它的任务对谁都不出现——包括
// admin(有效授权集的 admin 腿 = 全部有绑定空间,trash 同款)。
func jobEndpointVisible(visible map[string]struct{}, ref EndpointRef) bool {
	_, ok := visible[ref.StorageUID]
	return ok
}

// activeRunStates 是"在途"run 状态词(activeRunTx 同一份词:每 Job 单 run
// 的占用围栏词汇);状态投影与恢复判定读同一在途集,不另立词汇。
var activeRunStates = []string{RunIdle, RunScanning, RunPlanned, RunApplying, RunVerifying}

// fillJobStatus 在同一读快照内回填本页任务的状态投影:非终态 run 状态与
// OPEN 冲突计数(两条批量 IN 查询,参数化;零任务页零查询)。
func fillJobStatus(ctx context.Context, q sqlite.Querier, jobs []JobSummary) error {
	if len(jobs) == 0 {
		return nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(jobs)), ",")
	uidArgs := make([]any, len(jobs))
	for i, j := range jobs {
		uidArgs[i] = j.UID
	}

	// 在途 run:每 Job 单 run 是引擎不变量(NX-0501 占用围栏);若不变量
	// 被破坏出现多行,按 created_at 最新一行投影(最新状态是最诚实的答案,
	// 绝不拼接臆造)。created_at DESC 使首行即最新。
	runArgs := make([]any, 0, len(uidArgs)+len(activeRunStates))
	runArgs = append(runArgs, uidArgs...)
	statePh := strings.TrimSuffix(strings.Repeat("?,", len(activeRunStates)), ",")
	for _, st := range activeRunStates {
		runArgs = append(runArgs, st)
	}
	// SQLite sqlc has no sqlc.slice expansion. Keep this fixed table query's
	// variable-length IN list parameterized and isolated here.
	rows, err := q.QueryContext(ctx,
		`SELECT job_uid, state FROM sync_runs
		 WHERE job_uid IN (`+ph+`) AND state IN (`+statePh+`)
		 ORDER BY job_uid, created_at DESC`, runArgs...)
	if err != nil {
		return err
	}
	defer rows.Close()
	active := map[string]string{}
	for rows.Next() {
		var jobUID, state string
		if err := rows.Scan(&jobUID, &state); err != nil {
			return err
		}
		if _, seen := active[jobUID]; !seen {
			active[jobUID] = state
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// OPEN 冲突计数(缺行 = 0,零值即"没有未决冲突",诚实)。
	// The conflict projection needs the same page-sized IN list; sqlc.slice is
	// unsupported for SQLite, so this second batch query remains handwritten.
	cRows, err := q.QueryContext(ctx,
		`SELECT job_uid, count(*) FROM sync_conflicts
		 WHERE state = 'OPEN' AND job_uid IN (`+ph+`) GROUP BY job_uid`, uidArgs...)
	if err != nil {
		return err
	}
	defer cRows.Close()
	open := map[string]int{}
	for cRows.Next() {
		var jobUID string
		var n int
		if err := cRows.Scan(&jobUID, &n); err != nil {
			return err
		}
		open[jobUID] = n
	}
	if err := cRows.Err(); err != nil {
		return err
	}

	for i := range jobs {
		jobs[i].ActiveRunState = active[jobs[i].UID]
		jobs[i].OpenConflicts = open[jobs[i].UID]
	}
	return nil
}
