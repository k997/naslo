package api

// sync_rebaseline.go — sync Rebaseline 的 HTTP 面(naslo-jbx 项13;
// architecture.md §8.2:端点身份重建、完整扫描失败或基线丢失时停止删除
// 传播,要求重新确认基线。HISTORY_UNKNOWN run 之后,显式 Rebaseline 是
// 唯一回路——internal/domain/sync/rebaseline.go 的域动词;本票此前只有
// 域动词,没有生产入口)。本面只是它的传输投影,不复制任何重接纳语义。
//
// 端点裁决:
//
//	POST /api/v1/sync/jobs/{jobUid}/rebaseline
//
// 无字段命令体:重接纳的范围是任务准入钉住的双侧端点全域,域面拒绝从
// 扫描推断删除,也没有逐文件参数(工程纪律 10:不发明域没有的输入)。
// 体是字面 {}——「无字段」指 JSON 文档 {},不是空 body(setup.go
// completeRequest 先例:DecodeStrict 拒绝空文档 422),与本面其余端点
// 同一严格解码纪律;unknown field 一律 422。
//
// 幂等键刻意缺席:重接纳是从当前事实重新推导的观察性命令,重复调用零
// 累积副作用(同一树上重跑重产同一基线;端点在两次之间漂移时,第二次
// 如实重新接纳漂移后的事实)。这不是「同一操作的重放」语义,账本绑定
// 反而会伪造一条不存在的重放通道——与 resolve(写用户数据的选集 Plan)
// 的 Idempotency-Key 裁决分野在此。
//
// 装配:Surface 经 SyncDeps.Rebaseline 注入;未注入时路由缺席——诚实
// 缺席,没有实现的面不冒充 503。路由骑 SyncService 既有的
// /api/v1/sync 子 mux(装配挂载点零新增),CSRF 由装配层既有
// CSRFMiddleware 包裹本 mux(POST 是 unsafe 方法,resolve 同姿势),
// 会话门复用 guard(sync.go),其上的任务管理角色门见 sync.go 文件头
// 角色门段(naslo-7pn:rebaseline admin-only)。

import (
	"context"
	"net/http"
)

// MaxSyncRebaselineBodyBytes 是重接纳命令体的传输预算:一个无字段 JSON
// 文档的形状预算,不是语义判断(超形状的体在解码处 422)。
const MaxSyncRebaselineBodyBytes = 512

// SyncRebaselineSurface 是重接纳动词的消费者侧小接口(装配在
// internal/domain/sync 之上实现;typed 拒绝逐字透传)。principal 是
// 会话门的传递形状:域命令本身是部署级事实,调用者身份由本面与会话门
// 鉴别,不进入域词汇。
type SyncRebaselineSurface interface {
	Rebaseline(ctx context.Context, principal, jobUID string) (SyncRebaselineResult, error)
}

// SyncRebaselineCoverage 是重接纳报告的扫描覆盖投影(域 RunCoverage 中
// 重接纳实际设置的字段;ScanIDs 是双侧枚举的 scan id 对)。
type SyncRebaselineCoverage struct {
	ScanIDs     []string `json:"scanIds,omitempty"`
	Complete    bool     `json:"complete"`
	SourceItems int      `json:"sourceItems"`
	DestItems   int      `json:"destItems"`
}

// SyncRebaselineResult 是一次显式重接纳的投影(域 RebaselineResult 的
// wire 形状;装配逐字段搬运)。Head 是新落库的 VALID 基线头;
// SupersededHead 是被标记不可用的旧头(首次基线化时没有旧头,省略);
// Accepted 是重读验摘要通过而被接纳的对象数——读不出的对象不接纳,
// 保持无基线(域面裁决,本面零复制)。
type SyncRebaselineResult struct {
	JobUID         string                 `json:"jobUid"`
	Head           string                 `json:"head"`
	SupersededHead string                 `json:"supersededHead,omitempty"`
	Accepted       int                    `json:"accepted"`
	Coverage       SyncRebaselineCoverage `json:"coverage"`
}

// handleRebaseline 执行显式重接纳。顺序即语义:任务管理角色门(naslo-7pn:
// 基线重确认是重新武装删除传播的唯一回路,授权半边与 authorize-deletion
// 同权威,admin-only)→ 无字段命令体严格解码 → 域命令逐字转发(jobUid
// 来自路径段)。域 typed 拒绝逐字透传:端点失联(SOURCE_UNSTABLE 503 族)、
// 部分扫描、未知任务(NOT_FOUND)——重接纳的每个前置都 fail closed 在域,
// 本面零复制。
func (s *SyncService) handleRebaseline(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var body struct{}
	if !decodeJSON(w, r, "sync", &body, MaxSyncRebaselineBodyBytes) {
		return
	}
	res, err := s.rebaseline.Rebaseline(r.Context(), principal.UID, r.PathValue("jobUid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
