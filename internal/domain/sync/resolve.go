package sync

// 冲突决议面(naslo-d2j)——OPEN 冲突的唯一合法解除路径。rd6.1 的引擎把
// 冲突 fail-closed 落账(sync_items 的 CONFLICTED 行被 baselineTrustworthy
// 拒绝、sync_conflicts 留 OPEN 行),本文件是操作员显式选择后行回归可信
// 状态的面;不经此面没有任何代码路径能解除一条冲突。
//
// 旧仓三层契约逐字还原(docs/audit/nexora/reports/sync.md:51「三层契约
// (词汇→pin 双方版本→写前双侧重验)是好设计;MANUAL『记录但保持
// OPEN』、重复决议 replay 已录结果、closeSuperseded 失败可重放(NX-0507⑥
// 修的吞错 bug)」——reuse(决议语义,可简化实现);旧仓 Nexora
// internal/domains/sync/resolve.go:18-35):
//
//  1. 词汇层(Presence/vocabulary):每个决议命名本任务的一条 OPEN 冲突
//     和冻结词汇里的一个决定。未知词——SOURCE_WINS 与 DESTINATION_WINS
//     包括在内——一律 422 SCHEMA_INVALID 并点名该决定:词汇里刻意没有
//     「源覆盖」词,决议因此永远变不成反写或全局/自动 WIN 通道(旧仓
//     resolve.go:20-24;SC-16:请求 SOURCE_WINS → 拒绝;§8.2:保留双方,
//     不自动覆盖)。
//  2. 绑定层(Binding):每个决议把双方的对象版本(呈现时带摘要的连
//     摘要一起)钉在冲突视图展示的事实上——请求体就是选集 Plan(旧仓
//     resolve.go:25-27;SC-16:选集 Plan 绑定双方版本)。
//  3. 重验层(双方版本重验):任何写发生之前,对每个带写效果的决议重读
//     双侧端点,要求当前事实仍与钉扎一致。任一侧漂移拒绝整个 Plan
//     (typed RESOURCE_VERSION_CONFLICT;旧仓 409 TARGET_CHANGED)——什么
//     都不应用,调用方从新鲜冲突视图重新 Plan(旧仓 resolve.go:28-35;
//     「任何一端变化均重新 Plan」)。通过的 Plan 也只经 transport 自带
//     围栏写入(KEEP_BOTH 发布是原子 no-replace 创建),基线只提交真正
//     成功的项(「基线只更新成功项」)。
//
// 决议词汇(旧仓 resolve.go:69-90 还原):KEEP_REMOTE(保留目标冲突版
// 本,绝不反写源)、KEEP_BOTH(目的端原对象不动,源对象以稳定冲突名
// no-replace 发布为新目的端对象)、MANUAL(记录未发布决议,冲突保持
// OPEN)。与引擎记账共享一个词:DELETED_VS_MODIFIED 冲突行 detail 的
// disposition 就是 KEEP_REMOTE(engine.go recordConflict)。
//
// 决议后的行可信性(本票裁决,从旧仓语义还原):决议既不是 Rebaseline
// 的特殊形态,也不发明新的可信态词——基线头刻意不动(只有 COMPLETED
// run 提交头;旧仓 resolve.go:42-47),被决定项落在既有已结算态
// (KEEP_REMOTE→KEPT_REMOTE,KEEP_BOTH→原路径 SYNCED+冲突名路径
// KEPT_REMOTE),双侧身份 digest 按决议时刻记录,由 engine.go 既有的
// baselineTrustworthy 按身份钉扎接纳——下一轮比较把它当任何引擎提交行
// 一样判(源/目的仍在钉上→KEEP,不再冲突也不再重拷)。决议本身记在
// 冲突账本:state OPEN→RESOLVED + resolution 决定词 + detail 决议事实。
// 端点身份其后漂移时,被决定行与引擎提交行一样失效→重新冲突(fail
// closed 一致)。
//
// 幂等:持久 Operation(resolveop.go,naslo-i7ou.10 裁决)——Operation
// 创建、冻结完整请求与 phase=authorized 聚合审计同一短 SQLite 事务,逐项
// 结算、终态与 phase=completed 聚合审计同一事务;同 key 同请求接回原
// Operation(重放不重复审计),异请求 typed REUSED;重启后同 key 重试即
// 恢复入口,按 operation_id 与新鲜端点观察收口。域级「重复决议接回同一
// action」保留——同决定同钉扎重放已录结果(重复不扩影响),已决冲突换
// 决定 typed 拒绝。
//
// 零迁移:v016 的 sync_conflicts 已有 state(OPEN|RESOLVED)/resolution/
// detail_json 列,决议所需列齐备(internal/sqlite/migrations/v016_sync.go)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// rd6.1 只把三个 transport 结果词做成域报告词(ports.go:CodeDestinationChanged
// /CodeSourceUnstable/CodeDestinationMissing,「errs 码在 API 面落地时经
// errs.Declare/Define 接线」),本票是那张接线票。接线照域包内 init 先例
// (internal/domain/files/datapath.go:66-69、internal/api/files.go:61-70
// 的 RESCAN 家族——域的码在域的文件里 Declare/Define,errs.go 保持只读
// 集中表不动)。status 逐字取旧仓 errors.go httpStatus 的裁决:
// DESTINATION_CHANGED/DESTINATION_MISSING→409(冲突族),SOURCE_UNSTABLE
// →503(可重试读面)。重试分类:DESTINATION_CHANGED 是条件替换围栏输给
// 并发写——REPLAN(旧确认下绝不自动重试,errs.go VersionConflict 行);
// DESTINATION_MISSING 是被观察目标已消失——REPLAN(新一轮 run 从新鲜
// 扫描重新计划);SOURCE_UNSTABLE 是读侧瞬态——RETRY_READ(旧仓 errors.go:
// 「a source that cannot prove stability … is a retryable read-side
// condition」)。
func init() {
	errs.Declare(CodeDestinationChanged)
	errs.Define(CodeDestinationChanged, 409, errs.Replan)
	errs.Declare(CodeDestinationMissing)
	errs.Define(CodeDestinationMissing, 409, errs.Replan)
	errs.Declare(CodeSourceUnstable)
	errs.Define(CodeSourceUnstable, 503, errs.RetryRead)
	// PASS_CANCELED(naslo-ou06n):预算/取消到点的协作取消结算词——与
	// RunSync 侧 RecoveryCauseCanceled(vocab.go:374 注释的检查点结算)同
	// 一词汇,resolve 侧经 Operation failed 终态的 result 码呈现。到点时
	// 已产出的结算物照常落账,剩余决议须重新 Plan;重试分类读面可重试。
	errs.Declare(CodePassCanceled)
	errs.Define(CodePassCanceled, 503, errs.RetryRead)
}

// 逐冲突决定词汇(冻结;旧仓 resolve.go:69-90 还原。词汇里没有
// SOURCE_WINS/DESTINATION_WINS:决议永远开不出全局赢者通道或删除传播)。
const (
	// ResolutionKeepRemote:保留目标冲突版本——目的端当前对象成为该 item
	// 的已决定状态;源版本不拷贝;两端都不写;结果如实报告「保留但未与
	// 源收敛」(workflow §11:单向模式保留目标冲突版本,并报告未达源目标
	// 一致;从不反写源)。
	ResolutionKeepRemote = "KEEP_REMOTE"
	// ResolutionKeepBoth:双方对象都存活——目的端原对象不动,源端当前
	// 对象以稳定冲突名发布为新的目的端对象(原子 no-replace 创建);副本
	// 传输且核验通过之后基线才接纳两个对象(PS-014;full-product-design
	// §5:两份传输和核验完成后才建立新 baseline)。
	ResolutionKeepBoth = "KEEP_BOTH"
	// ResolutionManual:将候选保留为未发布决议——决定记在冲突行上,但
	// 什么都不应用,冲突保持 OPEN(full-product-design §5 MANUAL)。
	ResolutionManual = "MANUAL"
)

// 决议报告结果词。
const (
	OutcomeResolved = "RESOLVED" // 决定已提交
	OutcomePending  = "PENDING"  // MANUAL:已记录,冲突仍 OPEN
	OutcomeFailed   = "FAILED"   // 该 item 被诚实拒绝,冲突仍 OPEN,基线未动
)

// sync_conflicts.state 的本命令所有权值(账本唯一的既有写者只记 OPEN;
// 字面量今天散在 store.go/engine.go,收口为常量供决议面使用)。
const (
	conflictStateOpen     = "OPEN"
	conflictStateResolved = "RESOLVED"
)

// conflictObjectSuffixChars 界定稳定冲突名片段。片段源自冲突 UID(绝不
// 是墙钟),同一冲突永远派生同一名字,重跑不可能铸出第二份(不能无限
// 复制);截断使后缀留在文件名长度预算内。名字占用按 no-replace 拒绝
// 诚实应答(fail closed),绝不覆盖。
const conflictObjectSuffixChars = 12

// conflictObjectName 为一条冲突派生稳定的 KEEP_BOTH 发布名:冲突相对
// 路径的兄弟名,带冲突 ID 的短稳定片段(full-product-design §5:包含短
// run/conflict ID 而非本机墙钟)。确定性:相同输入派生相同名字,名字可
// 回溯到冲突行。
func conflictObjectName(rel, conflictUID string) string {
	frag := conflictUID
	if i := strings.IndexByte(frag, '-'); i >= 0 && i+1 < len(frag) {
		frag = frag[i+1:] // 剥掉 "cfl-" 式前缀,保留 id 部分
	}
	if len(frag) > conflictObjectSuffixChars {
		frag = frag[len(frag)-conflictObjectSuffixChars:]
	}
	return rel + ".conflict-" + frag
}

// ---------------------------------------------------------------------------
// 命令体与报告
// ---------------------------------------------------------------------------

// ConflictSelection 是选集 Plan 里的一条决议:冲突 UID + 决定 + 按冲突
// 视图展示逐字钉住的双侧事实(SC-16:选集 Plan 绑定双方版本)。空
// SourceVersion 钉「源缺失」(删除侧冲突);非空摘要把钉扎加强到内容级。
type ConflictSelection struct {
	ConflictUID string `json:"conflictUid"`
	Decision    string `json:"decision"`
	// 钉扎的源事实("" version 钉源对象 ABSENT——应用前重验该缺失)。
	SourceVersion string `json:"sourceVersion"`
	SourceDigest  string `json:"sourceDigest,omitempty"`
	// 钉扎的目的端事实。KEEP_REMOTE/KEEP_BOTH 必须携带 DestVersion(保留
	// 或配对一个版本要求它存在);空的目的端钉意味着冲突行的目的端观察
	// 不可用(如竞态创建),只有 MANUAL 可采——事实已陈旧,重跑任务重新
	// Plan。
	DestVersion string `json:"destinationVersion"`
	DestDigest  string `json:"destinationDigest,omitempty"`
}

// ResolveInput 是冲突决议命令体:用户选出的 OPEN 冲突子集,各带一个
// 决定(选集 Plan)。
type ResolveInput struct {
	Selections []ConflictSelection `json:"selections"`
}

// Validate 是契约第 1 层(词汇层):选集非空、每条冲突一个冻结词汇里的
// 决定、钉住该决定需要的事实。未知决定词——SOURCE_WINS 与
// DESTINATION_WINS 包括在内——在此被拒(422 SCHEMA_INVALID 并点名字段;
// SC-16:不借决议开放全局策略)。
func (in ResolveInput) Validate() error {
	if len(in.Selections) == 0 {
		return errs.E(errs.CodeSchemaInvalid,
			"conflict resolutions require at least one decision",
			"field", "selections")
	}
	seen := map[string]bool{}
	for i, sel := range in.Selections {
		if strings.TrimSpace(sel.ConflictUID) == "" {
			return errs.E(errs.CodeSchemaInvalid,
				"each decision must name its conflict",
				"field", "conflictUid", "index", fmt.Sprint(i))
		}
		if seen[sel.ConflictUID] {
			return errs.E(errs.CodeSchemaInvalid,
				"the same conflict may appear at most once per plan",
				"field", "conflictUid", "conflictUid", sel.ConflictUID)
		}
		seen[sel.ConflictUID] = true
		switch sel.Decision {
		case ResolutionKeepRemote:
			if sel.DestVersion == "" {
				return errs.E(errs.CodeSchemaInvalid,
					"KEEP_REMOTE requires the conflict's pinned destination version; "+
						"this conflict's facts are stale — re-run the job to re-plan",
					"field", "destinationVersion", "conflictUid", sel.ConflictUID)
			}
		case ResolutionKeepBoth:
			// 没有源对象 ⇒ 目的端保留对象旁边无事可发布(删除侧冲突):
			// KEEP_BOTH 保留「双方」对象,而其中一侧不存在。
			if sel.SourceVersion == "" {
				return errs.E(errs.CodeSchemaInvalid,
					"KEEP_BOTH requires the conflict's pinned source object; "+
						"this conflict has no source side",
					"field", "sourceVersion", "conflictUid", sel.ConflictUID)
			}
			if sel.DestVersion == "" {
				return errs.E(errs.CodeSchemaInvalid,
					"KEEP_BOTH requires the conflict's pinned destination version; "+
						"this conflict's facts are stale — re-run the job to re-plan",
					"field", "destinationVersion", "conflictUid", sel.ConflictUID)
			}
		case ResolutionManual:
			// 无事实要求:记录未发布决议不读也不写。
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("decision %q is not an admissible conflict resolution (allowed: %s, %s, %s)",
					sel.Decision, ResolutionKeepRemote, ResolutionKeepBoth, ResolutionManual),
				"field", "decision", "conflictUid", sel.ConflictUID)
		}
	}
	return nil
}

// ResolvedConflict 是报告里一条决议的结局。
type ResolvedConflict struct {
	ConflictUID string `json:"conflictUid"`
	PathKey     string `json:"pathKey"`
	Decision    string `json:"decision"`
	// Outcome:RESOLVED(决定已提交)| PENDING(MANUAL:已记录,冲突仍
	// OPEN)| FAILED(该 item 被诚实拒绝——冲突仍 OPEN,基线未动)。
	Outcome string `json:"outcome"`
	// ConflictObject 是 KEEP_BOTH 发布对象创建后的名字。
	ConflictObject string `json:"conflictObject,omitempty"`
	// Detail 携带 FAILED 结局的原因(诚实:不伪称一致)。
	Detail string `json:"detail,omitempty"`
}

// ResolveResult 报告已应用的选集 Plan(基线只更新成功项)。
type ResolveResult struct {
	JobUID  string             `json:"jobUid"`
	Applied []ResolvedConflict `json:"applied"`
}

// ---------------------------------------------------------------------------
// 冲突视图(决议钉扎的呈现面)
// ---------------------------------------------------------------------------

// ConflictView 是一条冲突的呈现:决议的钉扎「逐字来自这个视图」(第 2
// 层),源/目的 version 取自 detail_json(recordConflict 写入),digest
// 取自专用列。
type ConflictView struct {
	UID       string            `json:"uid"`
	RunUID    string            `json:"runUid,omitempty"`
	PathKey   string            `json:"pathKey"`
	State     string            `json:"state"`
	Reason    string            `json:"reason,omitempty"`
	Policy    string            `json:"policy,omitempty"`
	Source    map[string]string `json:"source"`
	Dest      map[string]string `json:"dest"`
	Detail    map[string]string `json:"detail,omitempty"`
	CreatedAt string            `json:"createdAt"`
}

// conflictLedgerRow 是决议面装载的一行 sync_conflicts:store.go 的
// ConflictRow 之上多带 resolution 列(决定词)。store.go 保持不动——本票
// 裁决:决议面的装载与 CAS 助手全部归 resolve.go。
type conflictLedgerRow struct {
	ConflictRow
	Resolution string
}

// ListConflicts 回答任务的 OPEN 冲突(决议视图;旧仓 commands.go
// ListConflicts 的形状)。detail_json 以 string scan 再 Unmarshal
// (database/sql 对 RawMessage scan 目标不友好——旧仓 commands.go 修过
// 的坑;docs/audit/nexora/reports/sync.md §4.11)。
func (e *Engine) ListConflicts(ctx context.Context, jobUID string) ([]ConflictView, error) {
	ledger, err := listConflictRows(ctx, e.db, jobUID)
	if err != nil {
		return nil, err
	}
	out := make([]ConflictView, 0, len(ledger))
	for _, r := range ledger {
		if r.State != conflictStateOpen {
			continue
		}
		out = append(out, ConflictView{
			UID: r.UID, RunUID: r.RunUID, PathKey: r.PathKey, State: r.State,
			Reason: r.Detail["reason"], Policy: r.Detail["policy"],
			Source: map[string]string{
				"digest": r.SourceDigest, "version": r.Detail["sourceVersion"],
			},
			Dest: map[string]string{
				"digest": r.DestDigest, "version": r.Detail["destinationVersion"],
			},
			Detail:    r.Detail,
			CreatedAt: jsonx.FormatTime(r.CreatedAt),
		})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// 命令执行
// ---------------------------------------------------------------------------

// ResolveConflicts 执行选集 Plan。KEEP_BOTH 写用户数据,决议是与 run/
// Rebaseline 同级的写 pass——经同一全局 worker slot 串行(旧仓
// resolve.go:291-299;考古 §4.2:run/rebaseline/resolve 全走同一 slot),
// 另一 pass 在途时答 OPERATION_IN_PROGRESS。
//
// 执行形状(naslo-i7ou.10 裁决;phase 细节见 resolveop.go):
//
//	校验 → 占 slot → 装载任务 → 冻结完整请求 → 幂等预检(键绑定先于
//	绑定语义)→ 绑定 Plan(只读拒绝路径,不落 Operation)→ 授权事务
//	(幂等接回先于占用围栏;插入 running + authorized 聚合审计,同一
//	短事务)→ 端点效果(事务外;恢复观察先行,证明过的既有效果不盲
//	重做)→ 结算事务(逐项结算 + Operation 终态/result + completed
//	聚合审计,同一事务)。
func (e *Engine) ResolveConflicts(ctx context.Context, jobUID string, in ResolveInput, submit ResolveSubmit, audit ...AuditContext) (ResolveResult, error) {
	if err := in.Validate(); err != nil {
		return ResolveResult{}, err
	}
	if e.transport == nil || e.db == nil {
		return ResolveResult{}, errInternal("no sync transport/database wired; the engine refuses to run (fail closed)")
	}
	releaseWorker, ok := e.tryWorker()
	if !ok {
		return ResolveResult{}, errs.E(errs.CodeOperationInProgress,
			"another sync pass holds the global worker; retry when it finishes")
	}
	defer releaseWorker()

	// --- 单轮 pass 整体预算(naslo-ou06n;RunSync/Rebaseline 同一道)----
	// resolve 的逐 item 会话(KEEP_BOTH 全量下载+远端暂存上传+双端核验)
	// 在健康但慢的链路上单条即无上界;全局 worker slot(一切写动词共享,
	// vocab.go tu32 不变量)至多被本轮占用一个预算期。预算到点按协作
	// 取消结算:已产出的结算物仍进结算事务(结算写换 detached ctx,
	// canceledExit 同姿势——绝不让预算本身把结算事务饿死),剩余决议经
	// planErr=PASS_CANCELED 落 Operation failed 终态,slot 必然有限释放。
	ctx, cancelBudget := context.WithTimeout(ctx, e.runBudget)
	defer cancelBudget()

	var job JobRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		job, err = getJobTx(ctx, q, jobUID)
		return err
	}); err != nil {
		return ResolveResult{}, err
	}

	// 冻结完整请求(naslo-i7ou.10 二次裁决:不只 digest)。准备核在事务外
	// 完成——昂贵编码永不进写事务(工程纪律 3)。
	frozen, err := freezeResolveRequest(jobUID, in)
	if err != nil {
		return ResolveResult{}, err
	}
	// 归属(naslo-gzhd):API 调用带认证主体;域内调用(重驱/恢复)无
	// 会话主体,记 SYSTEM——该行只随 Admin 全量腿可见。
	resolveSubject := submit.Principal
	if resolveSubject == "" {
		resolveSubject = operation.SubjectSystem
	}
	prepared, err := operation.PrepareNew(operation.New{
		Kind:           resolveOperationKind,
		Target:         jobUID,
		Params:         json.RawMessage(frozen),
		IdempotencyKey: resolveIdempotencyKey(submit, preparedHashOf(frozen)),
		Subject:        resolveSubject,
	})
	if err != nil {
		return ResolveResult{}, err
	}

	// 幂等预检(只读):同 key 异请求在绑定语义之前 typed REUSED——键是
	// 外层身份。同请求命中不在此回话,权威判定在授权事务里。
	if existing, found, err := e.lookupResolveOperation(ctx, prepared.IdempotencyKey); err != nil {
		return ResolveResult{}, err
	} else if found && existing.RequestHash != prepared.RequestHash {
		return ResolveResult{}, errs.E(errs.CodeIdempotencyKeyReused,
			"sync: idempotency key was already used for a different resolve plan",
			"operation", existing.ID)
	}

	// 绑定 Plan(只读;拒绝路径——未知/异任务冲突、同路径双决定、已决
	// 冲突换决定——不落 Operation、不发审计,与拒绝语义逐字同今日)。
	ledger, err := listConflictRows(ctx, e.db, jobUID)
	if err != nil {
		return ResolveResult{}, err
	}
	bound, err := bindSelections(job, in, ledger)
	if err != nil {
		return ResolveResult{}, err
	}

	caller := syncAuditContext(audit)
	digest, summary, digestErr := conflictSelectionAuditFacts(in.Selections)
	if digestErr != nil {
		return ResolveResult{}, errs.E(errs.CodeInternal,
			"sync: the conflict selection could not be encoded for its audit")
	}

	op, replayed, err := e.authorizeResolveOperation(ctx, prepared, caller, digest, summary)
	if err != nil {
		return ResolveResult{}, err
	}
	if replayed {
		// 同 key 同请求接回终态 Operation:重放已录 result(不重复审计,
		// 不扩影响;失败终态按落账码词复原 typed 错误)。
		return replayResolveOperation(op)
	}

	// 端点效果(授权事务提交后;全部在事务外)。identity/重验漂移的
	// 确定性放弃在中途发生时,已产出的结算仍进入结算事务收口。
	produced, planErr := e.driveResolution(ctx, job, bound)
	// 取消归因优先(tu32 同纪律:ctx 已死时的失败是取消,不是端点事实)
	//——预算到点不冒充 SOURCE_UNSTABLE 等端点词;结算写换 detached ctx,
	// 已产出结算物必须落账。
	settleCtx := ctx
	if cerr := ctx.Err(); cerr != nil {
		// ctx 已死时结算写一律 detached(全部产出已在手时仍正常结算
		// succeeded,不伪造失败);失败仅在中途放弃时按取消归因。
		settleCtx = context.Background()
		if planErr != nil {
			planErr = errs.E(CodePassCanceled,
				"sync: resolve pass hit its run budget; produced settlements were recorded, the remainder must be re-planned",
				"cause", cerr.Error())
		}
	}
	result, err := e.settleResolveOperation(settleCtx, job, op, produced, len(in.Selections), planErr, caller, digest, summary)
	if err != nil {
		return ResolveResult{}, err
	}
	// 确定性放弃(drift/identity 族)在结算收口之后逐字上抛:调用方按
	// typed 词重新 Plan,Operation 已按真实证据落 failed 终态。
	return result, planErr
}

// preparedHashOf 是冻结载荷的确定性摘要:域内调用(无键)的幂等身份由
// 请求本身派生——同一计划的重复决议接回同一 Operation。它与 operation 行
// 的 request_hash(PrepareNew 对 (kind,target,danger,domains,params) 规范
// 形状的计算)互不相干:键派生只需要确定性,同请求判据始终是行内
// request_hash 的权威比较。
func preparedHashOf(frozen string) string {
	sum := sha256.Sum256([]byte(frozen))
	return hex.EncodeToString(sum[:])
}

// bindSelections 是契约第 2 层(绑定层):每条决议命名本任务的一行冲突、
// 每条路径至多决定一次;已决行按已录结局 REPLAY(重复决议接回同一
// action)而不是第二次扩大效果(SC-16:重复不扩影响)。只读:全部拒绝
// 词形在任何效果与任何持久账之前 typed 上抛。
func bindSelections(job JobRow, in ResolveInput, ledger []conflictLedgerRow) ([]boundSelection, error) {
	byUID := make(map[string]conflictLedgerRow, len(ledger))
	for _, r := range ledger {
		byUID[r.UID] = r
	}
	bound := make([]boundSelection, 0, len(in.Selections))
	decidedPaths := map[string]string{} // pathKey → 冲突 UID
	for _, sel := range in.Selections {
		row, ok := byUID[sel.ConflictUID]
		if !ok || row.JobUID != job.UID {
			return nil, errs.E(errs.CodeNotFound,
				"no such conflict for this job", "conflictUid", sel.ConflictUID)
		}
		if owner, dup := decidedPaths[row.PathKey]; dup {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"two selected conflicts decide the same path; submit one decision per path and re-plan",
				"field", "selections", "pathKey", row.PathKey, "conflictUid", owner)
		}
		decidedPaths[row.PathKey] = sel.ConflictUID
		b := boundSelection{sel: sel, row: row, rel: relFromPathKey(job.Source, row.PathKey)}
		if row.State != conflictStateOpen {
			if _, ok := replayResolvedOutcome(row, sel); !ok {
				// 已决冲突永不接受第二个不同决定;要换决定,需要新一轮
				// 比较产出的新冲突行(409;旧仓 LIFECYCLE_CONFLICT 位)。
				return nil, errs.E(errs.CodeDependencyBlocked,
					"conflict is already resolved; a different decision requires a conflict row from a fresh comparison",
					"conflictUid", sel.ConflictUID, "resolution", row.Resolution)
			}
			b.replay = true
		}
		bound = append(bound, b)
	}
	return bound, nil
}

type conflictAuditSelection struct {
	ConflictUID string `json:"conflictUid"`
	Decision    string `json:"decision"`
}

// conflictSelectionAuditFacts hashes only the frozen conflict IDs and chosen
// decisions. File versions, content digests, and paths never enter the digest.
func conflictSelectionAuditFacts(selections []ConflictSelection) (string, string, error) {
	facts := make([]conflictAuditSelection, len(selections))
	counts := map[string]int{
		ResolutionKeepBoth:   0,
		ResolutionKeepRemote: 0,
		ResolutionManual:     0,
	}
	for i, selection := range selections {
		facts[i] = conflictAuditSelection{ConflictUID: selection.ConflictUID, Decision: selection.Decision}
		counts[selection.Decision]++
	}
	sort.Slice(facts, func(i, j int) bool {
		if facts[i].ConflictUID == facts[j].ConflictUID {
			return facts[i].Decision < facts[j].Decision
		}
		return facts[i].ConflictUID < facts[j].ConflictUID
	})
	encoded, err := jsonx.CanonicalJSON(facts)
	if err != nil {
		return "", "", err
	}
	digest := sha256.Sum256(encoded)
	decisions := []string{ResolutionKeepBoth, ResolutionKeepRemote, ResolutionManual}
	parts := make([]string, 0, len(decisions))
	for _, decision := range decisions {
		if counts[decision] > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", decision, counts[decision]))
		}
	}
	return hex.EncodeToString(digest[:]), strings.Join(parts, ","), nil
}

// conflictOutcomeCounts 聚合一条决议批次的结局计数。pending 的词义钉死为
// 「MANUAL 已记录未发布」(OutcomePending);drive 中途确定性放弃、从未
// 处理的选集(selectionCount-len(applied))绝不折入 pending——它们无任何
// 决定记录、冲突仍 OPEN,计入 pending 会让审计读者以为有 MANUAL 决定在册
// (naslo-iqsv),单独以 abandoned 返回,由审计携带独立计数词。
func conflictOutcomeCounts(applied []ResolvedConflict, selectionCount int) (resolved, pending, failed, abandoned int) {
	for _, item := range applied {
		switch item.Outcome {
		case OutcomeResolved:
			resolved++
		case OutcomePending:
			pending++
		case OutcomeFailed:
			failed++
		}
	}
	if unsettled := selectionCount - len(applied); unsettled > 0 {
		abandoned = unsettled
	}
	return resolved, pending, failed, abandoned
}

func syncAuditReason(err error) string {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return string(typed.Code)
	}
	return "internal_error"
}

// boundSelection 是一条请求决议与其账本行、端点相对路径的联结。
type boundSelection struct {
	sel    ConflictSelection
	row    conflictLedgerRow
	rel    string
	replay bool // 已决行且已录结局与本决议一致
}

// resolveSettlement 是一条决议在结算事务里的落地物:报告结局 + 业务行
// (效果在驱动阶段已于事务外发生并观察;结算只持久化证据)。replayOnly
// 结局逐字来自已决冲突行,零新账;manual 只落未发布决议词。
type resolveSettlement struct {
	outcome    ResolvedConflict
	items      []ItemRow // 基线行 upsert(KEEP_REMOTE/KEEP_BOTH)
	uid        string    // 冲突行 UID
	pathKey    string
	resolution string            // 决定词(冲突 CAS 的目标词)
	detail     map[string]string // 冲突决议事实
	manual     bool
	replayOnly bool
}

// driveResolution 是效果阶段(授权事务提交后;全部端点接触在事务外):
// 身份探测 → 逐条双侧重验(任何写之前,一侧漂移确定性拒绝整个 Plan,零
// 效果零结算)→ 逐条产出结算物(KEEP_BOTH 的发布/恢复观察、KEEP_REMOTE
// 的写前重读都是对真实端点的效果派发与观察)。中途确定性放弃时已产出的
// 结算物随 typed 错误一并返回,由结算事务收口——绝不丢已发生的账。
func (e *Engine) driveResolution(ctx context.Context, job JobRow, bound []boundSelection) ([]resolveSettlement, error) {
	src := SelectorOf(job.Source)
	dst := SelectorOf(job.Destination)
	// 身份探测与其他 pass 同一 fail-closed 姿态:不可用或身份不明的端点
	// 绝不被映射成事实。
	srcID, err := e.transport.Identity(ctx, src)
	if err != nil {
		return nil, typedOf(CodeSourceUnstable, "source identity: "+err.Error())
	}
	dstID, err := e.transport.Identity(ctx, dst)
	if err != nil {
		return nil, typedOf(CodeDestinationChanged, "destination identity: "+err.Error())
	}

	// 双方版本重验(第 3 层):任何写之前,对每条带写效果的决议重读双侧,
	// 要求当前事实仍与钉扎一致。一侧漂移拒绝整个 Plan(typed
	// RESOURCE_VERSION_CONFLICT,什么都不应用——任何一端变化均重新
	// Plan;SC-16:失配重新批准)。此刻零效果零结算。
	for _, b := range bound {
		if b.replay || b.sel.Decision == ResolutionManual {
			continue // replay 无效果;MANUAL 不读任何端点
		}
		if err := e.verifySelectionPins(ctx, src, dst, b.sel, b.rel); err != nil {
			return nil, err
		}
	}

	// 产出(结算物的业务行进入结算事务;基线只更新成功项)。逐 item 拒绝
	// (如冲突名被占用)只诚实失败该 item,其余决议继续。
	produced := make([]resolveSettlement, 0, len(bound))
	for _, b := range bound {
		var s resolveSettlement
		var err error
		switch {
		case b.replay:
			s = replaySettlement(b.row, b.sel)
		case b.sel.Decision == ResolutionManual:
			s = prepareManual(b.row)
		case b.sel.Decision == ResolutionKeepRemote:
			s, err = e.prepareKeepRemote(ctx, job, dst, srcID, dstID, b.row, b.sel, b.rel)
		case b.sel.Decision == ResolutionKeepBoth:
			s, err = e.prepareKeepBoth(ctx, job, src, dst, srcID, dstID, b.row, b.sel, b.rel)
		default:
			// 不可达:Validate 冻结了词汇。
			err = errInternal("unexpected decision " + b.sel.Decision)
		}
		if err != nil {
			return produced, err
		}
		produced = append(produced, s)
	}
	return produced, nil
}

// relFromPathKey 从基线账本键恢复端点相对路径(PathKey 对源端 scope 的
// 逆;v1 双端按同一相对路径 1:1 映射)。
func relFromPathKey(source EndpointRef, pathKey string) string {
	scope := CanonicalScopeOrEmpty(source.Scope)
	switch {
	case scope == "":
		return pathKey
	case pathKey == scope:
		return ""
	case strings.HasPrefix(pathKey, scope+"/"):
		return pathKey[len(scope)+1:]
	default:
		return pathKey // 防御:非前缀绝不剥
	}
}

// verifySelectionPins 为一条决议重导双侧当前事实并要求与钉扎一致(第 3
// 层)。version 是权威钉(真实对象身份 token);非空摘要钉必须同时相等。
// 钉「源缺失」用存在性探针证明(naslo-08ceh②):Probe 答在场即漂移——
// 存在性提问不开数据面读窗(修前走 Read,整个源文件先全量下载再弃)。
// 缺席证据只认 typed ErrSourceAbsent(naslo-lqpb,
// 与 mirror.go applyDeleteItem 同裁决):其余读错误(权限/网络/盘故障)
// 区分不了缺失与不可读,而 KEEP_REMOTE 的下游只重验目的端、源端不再复
// 核——把不可读当缺席会让基线记 SourceVersion="",下一轮按「源重新出现」
// 传播 UPDATE,覆盖用户显式选择保留的目的端版本。不可证明 = 整个 Plan
// typed 拒绝,重跑后从新鲜冲突面重新决议。
func (e *Engine) verifySelectionPins(ctx context.Context, src, dst EndpointSelector, sel ConflictSelection, rel string) error {
	if sel.SourceVersion == "" {
		// Plan 钉了源缺失:存在性以探针证明(naslo-08ceh②)——零数据流
		// (修前走 Read:源端重新出现时整个文件先全量下载再弃)。nil =
		// 对象在场,漂移。缺席证据只认 typed ErrSourceAbsent(naslo-lqpb,
		// 与 mirror.go applyDeleteItem 同裁决):其余读错误(权限/网络/
		// 盘故障)区分不了缺失与不可读,缺席钉不成立,拒绝整个 Plan
		// (fail closed),绝不让「无法区分」落成基线事实。
		err := e.transport.Probe(ctx, src, rel)
		switch {
		case err == nil:
			return selectionDrift(sel, "the source object exists although the plan pinned it absent")
		case errors.Is(err, ErrSourceAbsent):
			// 缺席钉成立,继续目的端钉核验。
		default:
			return selectionDrift(sel, fmt.Sprintf("the pinned source absence cannot be proven (unreadable, not absent): %v", err))
		}
	} else {
		window, err := e.transport.Read(ctx, src, rel)
		if err != nil {
			return selectionDrift(sel, fmt.Sprintf("the pinned source object is not readable: %v", err))
		}
		// abandon 协议(NX-0471):这个读只为事实(version/digest 钉),
		// 绝不为字节——窗口在每条退出路径上放弃。
		defer abandonWindow(window)
		if window.Version != sel.SourceVersion {
			return selectionDrift(sel, "the source version moved since the conflict was presented")
		}
		if sel.SourceDigest != "" && window.Digest != sel.SourceDigest {
			return selectionDrift(sel, "the source content moved since the conflict was presented")
		}
	}
	observed, err := e.transport.Verify(ctx, dst, rel)
	if err != nil {
		return selectionDrift(sel, fmt.Sprintf("the pinned destination object is not readable: %v", err))
	}
	if observed.Version != sel.DestVersion {
		return selectionDrift(sel, "the destination version moved since the conflict was presented")
	}
	if sel.DestDigest != "" && observed.Digest != sel.DestDigest {
		return selectionDrift(sel, "the destination content moved since the conflict was presented")
	}
	return nil
}

// selectionDrift 因一条决议的双侧失配拒绝整个 Plan(typed
// RESOURCE_VERSION_CONFLICT:客户端必须重读再重新提交,旧确认下绝不自动
// 重试——errs.go CodeVersionConflict 行的 Replan 语义;旧仓此处为 409
// TARGET_CHANGED,「失配重新批准」)。
func selectionDrift(sel ConflictSelection, why string) error {
	return errs.E(errs.CodeVersionConflict,
		"endpoint facts drifted since the conflicts were presented; "+
			"re-run the job and re-plan from a fresh conflicts view: "+why,
		"field", "selections", "conflictUid", sel.ConflictUID)
}

// prepareManual 产出显式未发布决议的结算物:决定词由结算事务记在冲突行
// 上(行保持 OPEN),任何端点都不写,基线不动(full-product-design §5
// MANUAL)。
func prepareManual(row conflictLedgerRow) resolveSettlement {
	return resolveSettlement{
		outcome: ResolvedConflict{ConflictUID: row.UID, PathKey: row.PathKey,
			Decision: ResolutionManual, Outcome: OutcomePending},
		uid: row.UID, manual: true,
	}
}

// replaySettlement 报告重复决议的已录结局(结局逐字来自冲突行;零新账,
// 零效果)。
func replaySettlement(row conflictLedgerRow, sel ConflictSelection) resolveSettlement {
	res, _ := replayResolvedOutcome(row, sel)
	return resolveSettlement{outcome: res, replayOnly: true}
}

// prepareKeepRemote 产出保留目标版本的决定:无端点写;item 基线记录被
// 决定的一对(源侧已消失时记录保留的目的端独有对象),冲突结算。下一轮
// 比较
// 把记录的一对当可信状态(baselineTrustworthy 按身份钉扎接纳;workflow
// §11:新决定使冲突退役);结果如实注明源与目的未收敛到同一内容。
// 目的对象在钉扎时刻已重验过;这里用新鲜重读取已验证 digest,使基线
// 记录证据而不是只记呈现(Rebaseline 先例)。
func (e *Engine) prepareKeepRemote(ctx context.Context, job JobRow, dst EndpointSelector,
	srcID, dstID EndpointIdentity, row conflictLedgerRow, sel ConflictSelection, rel string,
) (resolveSettlement, error) {
	observed, err := e.transport.Verify(ctx, dst, rel)
	if err != nil || observed.Version != sel.DestVersion {
		// 预检与提交之间丢失:诚实拒绝 Plan——什么都没写;调用方重新
		// Plan。
		return resolveSettlement{}, selectionDrift(sel,
			"the destination object changed between verification and commit")
	}
	item := ItemRow{
		JobUID: job.UID, PathKey: row.PathKey,
		SourceIdentity:      srcID.IdentityDigest,
		SourceVersion:       sel.SourceVersion, // "" 记录源缺失的决定
		DestinationIdentity: dstID.IdentityDigest,
		DestinationVersion:  observed.Version,
		LastTransferredHash: observed.Digest,
		State:               ItemKeptRemote,
	}
	detail := resolvedDetail(row, sel)
	detail["outcomeNote"] = "destination version retained; source not converged (one-way keep-remote decision)"
	return resolveSettlement{
		outcome: ResolvedConflict{ConflictUID: row.UID, PathKey: row.PathKey,
			Decision: ResolutionKeepRemote, Outcome: OutcomeResolved},
		items: []ItemRow{item}, uid: row.UID, pathKey: row.PathKey,
		resolution: ResolutionKeepRemote, detail: detail,
	}, nil
}

// prepareKeepBoth 产出双方存活的决定:源端当前对象以稳定冲突名发布为新
// 的目的端对象(原子 no-replace 创建——发布拒绝被占用的名字,绝不覆盖),
// 核验持久副本,基线才接纳两个对象(full-product-design §5)。发布与核验
// 全部在结算事务之外;本函数只产出结算物。
//
// 恢复观察先于发布(naslo-i7ou.10:能证明的既有目标效果不盲重做):稳定
// 冲突名已存在且内容与源窗口逐字一致 ⇒ 上一次派发的发布已被端点证实,
// 复用其事实收口,绝不二次发布;名字缺席才发布;名字被异内容占用或观察
// 失败(无法证明在场或缺席)按逐 item 诚实失败收口——冲突保持 OPEN,
// 未跟踪对象由下一轮比较重新呈现,绝不无声成功。
func (e *Engine) prepareKeepBoth(ctx context.Context, job JobRow,
	src, dst EndpointSelector, srcID, dstID EndpointIdentity,
	row conflictLedgerRow, sel ConflictSelection, rel string,
) (resolveSettlement, error) {
	name := conflictObjectName(rel, row.UID)
	window, err := e.transport.Read(ctx, src, rel)
	if err != nil {
		return resolveSettlement{}, selectionDrift(sel,
			fmt.Sprintf("the source object became unreadable before the copy: %v", err))
	}
	// abandon 协议(NX-0471):从这里起副本拥有窗口——漂移拒绝与被拒的
	// 发布带着(未消费的)窗口确定性离开;成功发布已把窗口耗尽到 EOF、
	// 自行关闭(abandon 幂等)。恢复复用路径不消费窗口,由 defer 确定性
	// 放弃。
	defer abandonWindow(window)
	if window.Version != sel.SourceVersion ||
		(sel.SourceDigest != "" && window.Digest != sel.SourceDigest) {
		return resolveSettlement{}, selectionDrift(sel,
			"the source object moved between verification and copy")
	}
	var write DestWriteResult
	existing, verr := e.transport.Verify(ctx, dst, name)
	switch {
	case verr == nil && existing.Digest == window.Digest:
		// 恢复收口:发布已被端点证明存在且内容一致(同 UID 派生同名,
		// 不可能第二份),补记结果,不重复执行。
		write = DestWriteResult{Version: existing.Version, Digest: existing.Digest}
	case verr == nil:
		// 名字被异内容占用:本 item 诚实失败——冲突保持 OPEN、基线不变;
		// 绝不覆盖。
		return failedSettlement(row, sel, "the conflict name is occupied by different content"), nil
	case errors.Is(verr, ErrDestinationMissing):
		// 名字可证缺席:正常发布(本 drive 的首次派发,或上一次派发被
		// 证明未发生)。
		w, err := e.transport.WriteNoReplace(ctx, dst, name, window)
		if err != nil {
			// 名字被占用或 transport 拒绝:本 item 诚实失败——冲突保持
			// OPEN、基线不变(基线只更新成功项);其余决议继续。
			return failedSettlement(row, sel, fmt.Sprintf("the conflict object could not be published: %v", err)), nil
		}
		copied, err := e.transport.Verify(ctx, dst, name)
		if err != nil || copied.Digest != window.Digest {
			// 无法核验的副本不入基线(IO-001 族):它保持为未跟踪的目的端
			// 对象,下一轮比较把它作为新冲突呈现——绝不是无声成功。
			return failedSettlement(row, sel, "the published conflict object failed verification"), nil
		}
		write = w
	default:
		// 观察失败:无法证明发布在场或缺席(fail closed,不把读错误映射
		// 成缺席)。本 item 诚实失败,冲突保持 OPEN,重新 Plan 拥有该路径。
		return failedSettlement(row, sel, fmt.Sprintf("the conflict object could not be observed: %v", verr)), nil
	}
	// 被决定的一对保持目的端「原对象」不动;重读它使基线记录这一对的
	// 已验证内容证据。
	orig, err := e.transport.Verify(ctx, dst, rel)
	if err != nil || orig.Version != sel.DestVersion {
		// 发布已发生,绝不丢已发生的账(naslo-e1859):冲突副本已核验落
		// 地,原对象却在窗口内漂移——本 item 诚实失败(冲突保持 OPEN、基
		// 线不变),但结算物携带「副本已落 <name>」的事实随 produced 集
		// 交结算事务收口;此前这里返回空结算物,已落地的 .conflict 副本
		// 不进任何账面,成为来源不明的未跟踪对象。副本按既有纪律保持未
		// 跟踪,下一轮作为 dst-only 冲突重新呈现。
		return resolveSettlement{outcome: ResolvedConflict{
			ConflictUID: row.UID, PathKey: row.PathKey, Decision: sel.Decision,
			Outcome: OutcomeFailed, ConflictObject: name,
			Detail: "the conflict copy was published and verified, but the destination object changed during the copy; the copy remains untracked and will re-surface as a new conflict"}}, nil
	}
	pair := ItemRow{
		JobUID: job.UID, PathKey: row.PathKey,
		SourceIdentity:      srcID.IdentityDigest,
		SourceVersion:       sel.SourceVersion,
		DestinationIdentity: dstID.IdentityDigest,
		DestinationVersion:  orig.Version,
		LastTransferredHash: orig.Digest,
		State:               ItemSynced,
	}
	copyRow := ItemRow{
		JobUID: job.UID, PathKey: PathKey(job.Source, name),
		SourceIdentity:      srcID.IdentityDigest,
		DestinationIdentity: dstID.IdentityDigest,
		DestinationVersion:  write.Version,
		LastTransferredHash: write.Digest,
		State:               ItemKeptRemote,
	}
	detail := resolvedDetail(row, sel)
	detail["conflictObject"] = name
	return resolveSettlement{
		outcome: ResolvedConflict{ConflictUID: row.UID, PathKey: row.PathKey,
			Decision: ResolutionKeepBoth, Outcome: OutcomeResolved, ConflictObject: name},
		items: []ItemRow{pair, copyRow}, uid: row.UID, pathKey: row.PathKey,
		resolution: ResolutionKeepBoth, detail: detail,
	}, nil
}

// failedSettlement 报告一条 item 级拒绝;冲突行保持 OPEN,下一轮比较/
// 重新 Plan 仍拥有该未决路径。
func failedSettlement(row conflictLedgerRow, sel ConflictSelection, why string) resolveSettlement {
	return resolveSettlement{outcome: ResolvedConflict{ConflictUID: row.UID, PathKey: row.PathKey,
		Decision: sel.Decision, Outcome: OutcomeFailed, Detail: why}}
}

// resolvedDetail 把行既有 detail 与决议事实合并——域级 replay(重复决议
// 接回同一 action)据此匹配。
func resolvedDetail(row conflictLedgerRow, sel ConflictSelection) map[string]string {
	detail := make(map[string]string, len(row.Detail)+3)
	for k, v := range row.Detail {
		detail[k] = v
	}
	detail["resolvedSourceVersion"] = sel.SourceVersion
	detail["resolvedDestinationVersion"] = sel.DestVersion
	detail["resolvedAt"] = jsonx.FormatTime(nowUTC())
	return detail
}

// replayResolvedOutcome 报告重复决议的已录结局:同决定 + 同双侧版本钉
// 逐字返回首次执行的结果(重复决议接回同一 action)。任何其他形状拒绝
// (调用方答 409——已决冲突绝不接受第二个不同决定)。
func replayResolvedOutcome(row conflictLedgerRow, sel ConflictSelection) (ResolvedConflict, bool) {
	if row.Resolution != sel.Decision {
		return ResolvedConflict{}, false
	}
	if row.Detail["resolvedSourceVersion"] != sel.SourceVersion ||
		row.Detail["resolvedDestinationVersion"] != sel.DestVersion {
		return ResolvedConflict{}, false
	}
	return ResolvedConflict{
		ConflictUID:    row.UID,
		PathKey:        row.PathKey,
		Decision:       sel.Decision,
		Outcome:        OutcomeResolved,
		ConflictObject: row.Detail["conflictObject"],
	}, true
}

// ---------------------------------------------------------------------------
// 决议面的账本助手(resolve 拥有;store.go 不动——本票裁决:新 CAS 助手
// 加在 resolve.go)。写纪律与 store.go 相同:RowsAffected 两段式,err 先
// 上抛,影响行数 != 1 是 typed 冲突,0 行绝不是成功。
// ---------------------------------------------------------------------------

// listConflictRows 装载任务的全部冲突行(决议绑定与视图共用;排序确定:
// created_at, uid)。
func listConflictRows(ctx context.Context, db DB, jobUID string) ([]conflictLedgerRow, error) {
	var out []conflictLedgerRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSyncConflictLedgerRows(ctx, jobUID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			r := conflictLedgerRow{
				UID: row.Uid, JobUID: row.JobUid, RunUID: row.RunUid, PathKey: row.PathKey,
				SourceDigest: row.SourceDigest, DestDigest: row.DestinationDigest,
				State: row.State, Resolution: row.Resolution,
			}
			_ = json.Unmarshal([]byte(row.DetailJson), &r.Detail)
			r.CreatedAt = parseTimeOrNow(row.CreatedAt)
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

// upsertResolvedItemTx 写一条被决定 item 的基线行。行可能以任何状态先于
// 决议存在(SYNCED/CONFLICTED/FAILED/ITEM_PREPARED——决定是 workflow §11
// 要求的适用新决定,取代它们全部),也可能根本不存在(首次同名目标/
// 目的端独有冲突),所以是完整 upsert;item_action_id 一并清空——决定不
// 是传输,在途意图 id 不得在被取代后存活。
func upsertResolvedItemTx(tx *sql.Tx, row ItemRow, now time.Time) error {
	return opdb.New(tx).UpsertResolvedSyncItem(context.Background(), opdb.UpsertResolvedSyncItemParams{
		JobUid: row.JobUID, PathKey: row.PathKey, SourceIdentity: row.SourceIdentity,
		SourceVersion: row.SourceVersion, DestinationIdentity: row.DestinationIdentity,
		DestinationVersion: row.DestinationVersion, LastTransferredHash: row.LastTransferredHash,
		State: row.State, UpdatedAt: jsonx.FormatTime(now),
	})
}

// markConflictResolvedTx 以决定词与决议事实结算一条 OPEN 冲突(CAS 钉
// OPEN:脚下移动过的行拒绝——Plan 已陈旧;影响行数两段式收口)。
func markConflictResolvedTx(tx *sql.Tx, uid, resolution string, detail map[string]string, now time.Time) error {
	d, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	detailJSON := string(d)
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).MarkSyncConflictResolvedCAS(context.Background(), opdb.MarkSyncConflictResolvedCASParams{
		State: conflictStateResolved, Resolution: resolution, DetailJson: detailJSON,
		UpdatedAt: updatedAt, Uid: uid, ExpectedState: conflictStateOpen,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "open conflict", uid); err != nil {
		return err
	}
	stored, err := opdb.New(tx).GetSyncConflictByUID(context.Background(), uid)
	if err != nil {
		return err
	}
	if stored.State != conflictStateResolved || stored.Resolution != resolution ||
		stored.DetailJson != detailJSON || stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: resolved conflict differs from its transactional readback", "conflictUid", uid)
	}
	return nil
}

// markConflictManualTx 记录 MANUAL 未发布决议:行保持 OPEN——什么都没发
// 布——决定词与记录时刻落在既有 detail 旁(CAS 钉 OPEN,两段式)。
func markConflictManualTx(tx *sql.Tx, uid string, now time.Time) error {
	detail, err := opdb.New(tx).GetOpenSyncConflictDetail(context.Background(), opdb.GetOpenSyncConflictDetailParams{
		Uid: uid, State: conflictStateOpen,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return errs.E(errs.CodeVersionConflict,
			"conflict row moved before the decision committed", "conflictUid", uid)
	}
	if err != nil {
		return err
	}
	merged, err := mergeDetail(detail, map[string]string{"resolutionRecordedAt": jsonx.FormatTime(now)})
	if err != nil {
		return err
	}
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).MarkSyncConflictManualCAS(context.Background(), opdb.MarkSyncConflictManualCASParams{
		Resolution: ResolutionManual, DetailJson: merged, UpdatedAt: updatedAt,
		Uid: uid, State: conflictStateOpen,
	})
	if err != nil {
		return err
	}
	if err := rowsAffectedOne(n, "open conflict", uid); err != nil {
		return err
	}
	stored, err := opdb.New(tx).GetSyncConflictByUID(context.Background(), uid)
	if err != nil {
		return err
	}
	if stored.State != conflictStateOpen || stored.Resolution != ResolutionManual ||
		stored.DetailJson != merged || stored.UpdatedAt != updatedAt {
		return errs.E(errs.CodeInternal, "sync: manual conflict decision differs from its transactional readback", "conflictUid", uid)
	}
	return nil
}

// supersedeOpenConflictsTx 关闭该路径上指向旧事实的其他 OPEN 行。调用方
// 在决定结算或观察到新冲突事实时传入当前保留行;旧行以 RESOLVED +
// supersededBy 指针保留审计历史,不伪装成它们自己的决定。
func supersedeOpenConflictsTx(tx *sql.Tx, jobUID, pathKey, successorUID string, now time.Time) error {
	rows, err := opdb.New(tx).ListSupersededOpenSyncConflicts(context.Background(), opdb.ListSupersededOpenSyncConflictsParams{
		JobUid: jobUID, PathKey: pathKey, State: conflictStateOpen, ResolvedUid: successorUID,
	})
	if err != nil {
		return err
	}
	return supersedeConflictRowsTx(tx, rows, successorUID, now)
}

// supersedeMatchingConflictsTx collapses duplicate OPEN rows only when they
// describe the current source/destination observation. Other observations of
// the same path remain individually actionable until a later observed change
// establishes a successor for them.
func supersedeMatchingConflictsTx(tx *sql.Tx, rows []opdb.ListOpenSyncConflictsForPathRow,
	item plannedItem, successorUID string, now time.Time,
) error {
	var matching []opdb.ListSupersededOpenSyncConflictsRow
	for _, row := range rows {
		if row.Uid == successorUID {
			continue
		}
		unchanged, err := conflictObservationMatches(row, item)
		if err != nil {
			return err
		}
		if unchanged {
			matching = append(matching, opdb.ListSupersededOpenSyncConflictsRow{
				Uid: row.Uid, DetailJson: row.DetailJson,
			})
		}
	}
	return supersedeConflictRowsTx(tx, matching, successorUID, now)
}

func supersedeConflictRowsTx(tx *sql.Tx, rows []opdb.ListSupersededOpenSyncConflictsRow,
	successorUID string, now time.Time,
) error {
	for _, row := range rows {
		merged, err := mergeDetail(row.DetailJson, map[string]string{"supersededBy": successorUID})
		if err != nil {
			return err
		}
		updatedAt := jsonx.FormatTime(now)
		n, err := opdb.New(tx).SupersedeOpenSyncConflictCAS(context.Background(), opdb.SupersedeOpenSyncConflictCASParams{
			State: conflictStateResolved, DetailJson: merged, UpdatedAt: updatedAt,
			Uid: row.Uid, ExpectedState: conflictStateOpen,
		})
		if err != nil {
			return err
		}
		if err := rowsAffectedOne(n, "open conflict", row.Uid); err != nil {
			return err
		}
		stored, err := opdb.New(tx).GetSyncConflictByUID(context.Background(), row.Uid)
		if err != nil {
			return err
		}
		if stored.State != conflictStateResolved || stored.DetailJson != merged || stored.UpdatedAt != updatedAt {
			return errs.E(errs.CodeInternal, "sync: superseded conflict differs from its transactional readback", "conflictUid", row.Uid)
		}
	}
	return nil
}

// mergeDetail 把 kv 合并进一份 detail_json 文档(Go 侧 patch:列带
// json_valid CHECK,合并后的文档按构造保持合法)。
func mergeDetail(detail string, kv map[string]string) (string, error) {
	m := map[string]string{}
	if detail != "" {
		_ = json.Unmarshal([]byte(detail), &m)
	}
	for k, v := range kv {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
