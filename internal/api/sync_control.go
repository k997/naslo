package api

// sync_control.go — Sync 任务手动控制 HTTP 面(naslo-y6b1,architecture.md
// §2.5/§11:Run Now 与自动调度共用同一执行引擎;暂停停的是调度门)。
//
//	POST /api/v1/sync/jobs/{jobUid}/run      202 + Operation 视图(必带
//	    Idempotency-Key;与定时触发互斥——在途第二个 typed
//	    OPERATION_IN_PROGRESS;结局经操作面/事件观察,result 携带 run 的
//	    真实状态与 typed 原因词)
//	POST /api/v1/sync/jobs/{jobUid}/pause   200 + 任务摘要(admin)
//	POST /api/v1/sync/jobs/{jobUid}/resume  200 + 任务摘要(admin)
//	GET  /api/v1/sync/jobs/{jobUid}/runs?limit=  会话门 + 主体过滤(只读)
//	GET  /api/v1/sync/jobs/{jobUid}/runs/{runUid} 会话门 + 主体过滤(只读)
//
// 角色模型(naslo-7pn 延续):任务写动词(创建/决议/删除传播授权/基线重确认/
// 手动运行/调度暂停恢复)一律 admin——同步任务是部署级事实(v016 无归属
// 列),手动运行把 admin 登记的密封端点凭据投入执行、暂停改变任务的自动
// 数据流动命运,都不是个人范围。读面(runs 历史)在会话门之上按主体可
// 见空间过滤(naslo-awqh,sync.go 文件尾「读面主体过滤」段):不可见任
// 务的 run 历史与未知 uid 同一 typed NOT_FOUND。
//
// 动词边界(§2.5 四个动作不互相冒充):run 是显式执行一次;pause/resume 只
// 重开调度门(不中断在途 run、不重新授权删除传播、不绕过 HISTORY_UNKNOWN);
// cancel 属操作面(POST /api/v1/operations/{uid}/cancel,协作式中止);
// rebaseline 是基线重确认(既有独立路由)。恢复后下一轮自动运行的准入判定
// 与暂停前完全同一套。

import (
	"net/http"
	"strconv"

	"naslo/internal/errs"
)

// SyncRunAccepted 是手动运行受理的投影(已接纳的 Operation 行视图——
// 202 语义:受理不等于完成,结局经操作面/事件观察)。
type SyncRunAccepted struct {
	UID          string `json:"uid"`
	Kind         string `json:"kind"`
	Target       string `json:"target"`
	State        string `json:"state"`
	Subject      string `json:"subject,omitempty"`
	CreatedAt    string `json:"createdAt"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	Result       string `json:"result,omitempty"`
}

// SyncRunView 是一行 sync_runs 的读面投影(§8.2 状态机词汇原值;coverage
// 是域证据列的透传,wire 形状由本面钉)。ReadmissionCause/RecoveryCause
// 只在域携带时出现(省略 = 事实缺席)。
type SyncRunView struct {
	UID               string `json:"uid"`
	JobUID            string `json:"jobUid"`
	State             string `json:"state"`
	Complete          bool   `json:"complete"`
	SourceItems       int    `json:"sourceItems"`
	DestItems         int    `json:"destinationItems"`
	Created           int    `json:"created"`
	Updated           int    `json:"updated"`
	Kept              int    `json:"kept"`
	KeptRemote        int    `json:"keptRemote"`
	Conflicts         int    `json:"conflicts"`
	Failures          int    `json:"failures"`
	DeletionsPlanned  int    `json:"deletionsPlanned,omitempty"`
	DeletionsExecuted int    `json:"deletionsExecuted,omitempty"`
	BaselineHead      string `json:"baselineHead,omitempty"`
	ReadmissionCause  string `json:"readmissionCause,omitempty"`
	RecoveryCause     string `json:"recoveryCause,omitempty"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

type syncRunsListResponse struct {
	Runs     []SyncRunView `json:"runs"`
	Complete bool          `json:"complete"`
}

// registerSyncControlRoutes 挂本面路由(由 Handler 调用;写动词过 admin
// 角色门,读面过会话门 + 主体过滤——过滤在装配面,naslo-awqh)。
func (s *SyncService) registerSyncControlRoutes(mux *http.ServeMux, g *sessionGate) {
	mux.Handle("POST /api/v1/sync/jobs/{jobUid}/run", g.admin(principalAdmin(s.taskAuthorize), s.handleRunJob))
	mux.Handle("POST /api/v1/sync/jobs/{jobUid}/pause", g.admin(principalAdmin(s.taskAuthorize), s.handlePauseJob))
	mux.Handle("POST /api/v1/sync/jobs/{jobUid}/resume", g.admin(principalAdmin(s.taskAuthorize), s.handleResumeJob))
	mux.Handle("GET /api/v1/sync/jobs/{jobUid}/runs", g.session(s.handleListRuns))
	mux.Handle("GET /api/v1/sync/jobs/{jobUid}/runs/{runUid}", g.session(s.handleGetRun))
}

// handleRunJob 受理一次手动运行。顺序即语义:会话门(路由层)→ admin 角色
// 门(路由层)→ 幂等键形状(必填 428、预算 422)→ 域受理(任务存在性 +
// 占用围栏)。202 + 已接纳的 Operation 行;同一任务第二个在途 run 由域的
// 单 run 卫兵 typed OPERATION_IN_PROGRESS(409)——手动与定时触发互斥的
// 同一道门,确定性问题不排队不重试。
func (s *SyncService) handleRunJob(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "sync", errs.E(errs.CodePreconditionRequired,
			"sync: manual run requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
			"sync: Idempotency-Key must be at most "+strconv.Itoa(MaxIdempotencyKeyBytes)+" bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	view, err := s.surface.RunJob(r.Context(), principal.UID, r.PathValue("jobUid"), key)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handlePauseJob / handleResumeJob 是调度门的两个方向(§2.5:暂停只停
// 未来自动触发,恢复只重开调度门)。并发双写第二个 typed 冲突(域的
// CAS),调用方重新观察后重试——暂停位不静默覆盖。
func (s *SyncService) handlePauseJob(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	job, err := s.surface.PauseJob(r.Context(), principal.UID, r.PathValue("jobUid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *SyncService) handleResumeJob(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	job, err := s.surface.ResumeJob(r.Context(), principal.UID, r.PathValue("jobUid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// handleListRuns 回一个任务的最近 run(新→旧)。纯读:会话门 + 主体可
// 见性判定(naslo-awqh:不可见任务与未知任务同一 typed NOT_FOUND,装配
// 面先于域)+ limit 形状(数值解析在本面 schema 边界;词形校验单点在
// 域)。空集是 [] 不是 null。
func (s *SyncService) handleListRuns(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
				"sync: limit must be an integer", "field", "limit"))
			return
		}
		limit = n
	}
	runs, err := s.surface.ListRuns(r.Context(), principal.UID, r.PathValue("jobUid"), limit)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if runs == nil {
		runs = []SyncRunView{}
	}
	writeJSON(w, http.StatusOK, syncRunsListResponse{Runs: runs, Complete: true})
}

// handleGetRun 单查一行 run(状态/覆盖/基线头原值)。主体可见性判定随
// run 行归因的任务走(naslo-awqh):不可见任务的 run 与未知 uid 同一
// typed NOT_FOUND(读面不泄露存在性)。
func (s *SyncService) handleGetRun(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	run, err := s.surface.GetRun(r.Context(), principal.UID, r.PathValue("runUid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}
