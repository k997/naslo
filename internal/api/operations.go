package api

// operations.go — Operation 读面与取消面(naslo-can,architecture.md §12
// 「API 支持…Operation 查询/取消」;六态词汇见 internal/operation/state.go
// §9)。4hs 遗留的缺口:purge 结局只能经操作行观察但一直没有读取面
// (trash.go 端点裁决里写明「结局观察属操作面,不发明」——本文件就是那张
// 操作面)。本面是 internal/operation 域面的传输投影,不复制任何状态机
// 语义:状态迁移、占用围栏、恢复清点全部留在 operation 包。
//
// 端点裁决(读域面后定,依据如下):
//
//	GET /api/v1/operations?kind=&state=&limit=&cursor=
//	    列表,新→旧;kind/state 逐字透传(词汇校验单点在域查询面,本面
//	    不复制六态词汇知识——notify.go 同纪律),limit 整数解析,cursor
//	    形状在 schema 边界判定(见下),域 typed 拒绝逐字透传。
//	GET /api/v1/operations/{uid}
//	    单查:state/kind/target/进度词汇/错误逐字(uty.6:lastError 纪律
//	    的同款——errorMessage 原文透传,不折叠不改写;result 是操作行
//	    result_json 逐字;startedAt/finishedAt/result 缺席 = 事实缺席,
//	    省略,绝不造零值冒充)。未知 uid 一律同一 typed NOT_FOUND 逐字。
//	POST /api/v1/operations/{uid}/cancel
//	    取消。无请求体(动作在路径里,不需要载荷——trash confirm 同
//	    姿势);幂等键必绑照 sync.go(缺席 428、预算 422,逐字转发
//	    uid + key,绑定判断在装配的账本实现)。
//
// 分页裁决(keyset on (created_at,id),cursor = "<createdAt>|<uid>";
// 注释即裁决记录):notifications 的 seq 游标依赖 v13 AUTOINCREMENT 单调
// 列,operations 表没有 seq;稳定序键是 (created_at, id) 二元组——
// created_at 是 jsonx.TimeLayout 定宽布局(jsonx/time.go:字典序 == 时间
// 序),id(ids.NewUID,随机体)只作同刻行决胜。cursor 两半都进 keyset
// 谓词,形状(恰好一个 "|"、左半 canonical 时间、右半非空)在本面
// schema 边界 422,不触域面(notify.go 的十进制 seq 同纪律);键序语义
// (字典序比较)由装配的查询实现兑现。为这个二元组引入签名 token 机器
// (files.list 的 NX-0388 代际签名)是无真实需求的抽象:operations 是
// append+CAS 的账本行,不存在目录被换的代际问题,可伪造 cursor 至多把
// 读窗挪到别处(工程纪律 10)。
//
// 取消语义裁决(域只有一个统一取消动词,本面零复制;证据 runner.go/
// store.go):Runner.Cancel 对一切 kind 同一语义——终态拒绝(typed
// DEPENDENCY_BLOCKED 逐字透传);queued/interrupted 当场 CAS 到
// cancelled(无 CANCELLING 中间态);running 是请求信号,handler 协作
// 退出,终态由 execute 的裁决序落定(用户取消请求胜过迟到的 handler
// 成功,runner.go execute switch),取消从不清零已发生的进度(store
// writeTerminal 的 COALESCE,§9 已发生的部分不清零)。域没有 per-kind
// 可取消性注册表(runner 的 entries 私有,无导出能力面),本面不发明
// (工程纪律 10):当前注册 kind(files.copy/move/delete/files.trash.purge、
// protection.backup.run/gc/restore.run/verify.run)的 handler 全部在
// 条目循环观察 ctx(files/service.go:443,468;files/trash.go:864;
// protection/service.go:226;protection/restore_service.go:236;
// protection/verify.go:272),取消生效时延 = handler 到下一个 ctx 检查
// 点的距离;子进程级被杀的归类是 executil 类的 CancelSafe 声明
// (cancel-safe → EXEC_CANCELLED,效果发出型 → EXEC_UNCERTAIN 重观察),
// 操作行终态两种情形都落 cancelled。取消 ≠ 删除资源:取消结束的是操作
// 行的执行,已发生的效果不回滚、范围不扩大(原则 8;删除范围只由确认
// 的清空 Operation 授权——取消 purge 既不复活已删项也不授权删除)。
//
// 取消幂等(sync.go 裁决链的对应物):Runner.Cancel 本身不是重放安全
// ——丢失响应后的重试会撞上终态拒绝(DEPENDENCY_BLOCKED),调用方无法
// 区分「我此前的取消已生效」与「别的终态先落」。账本契约(装配实现必须
// 满足):首次提交(账本未见该 key)→ 执行取消,结局记在 (principal,
// key) 下;同 (principal, key) + 同 uid → 重放已录操作行,不再执行
// (已取消再取消同答,同一 200 信封);同 (principal, key) + 异 uid →
// typed IDEMPOTENCY_KEY_REUSED(409),什么都不执行。请求无体,请求
// 身份 = 方法 + 路径 uid。重放已录行与首次执行同一 200 信封,客户端
// 无法也无需区分。
//
// 状态码:cancel 答 200 + 应答时刻的操作行视图——queued/interrupted 腿
// 应答时已是 cancelled;running 腿的取消完成由 handler 退出落定,应答
// 可能仍显示 running(诚实呈现:请求已送达,终态经 operation.changed
// 事件或轮询观察)。不发 202:queued 腿没有「稍后」可言,202 是谎。
//
// 反枚举与属主鉴别(naslo-gzhd):v064 起 operations 行携带 subject
// (提交主体 UID;系统提交记 SYSTEM)。可见性语义按现行授权模型
// (§6.1 Admin 全权,实例 scope 面已退役):Admin 全量(部署级事实面,
// 含 SYSTEM 行);普通会话只见表内 subject = 自身 UID 的行。GET 与
// cancel 对「未知 uid」与「存在但非属主」回答同一个 typed NOT_FOUND
// 逐字——不存在第二种答案形状,无差别可枚举;取消仅属主或 Admin,
// 他人取消是零效应拒绝(行不动)。
//
// 依赖方向:照 sync.go/trash.go/notify.go 先例,消费者侧小接口——行
// 事实经 OperationsSurface 进入,视图是本文件的投影类型(装配把
// operation.Operation 逐字段搬运为 OperationView);typed 拒绝逐字透传。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(notify.go 同型);三端点均无请求体,故无 decode/预算
// 面;错误一律 errs 信封;CSRF 由装配层既有 CSRFMiddleware 包裹本 mux
// (POST cancel 是 unsafe 方法,notify.go 同姿势,不在此重复);读写
// 管道是本面私有副本(独立命名,不与并行改动中的既有文件共享非导出
// 符号)。

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// OperationView 是一条操作行的投影(装配从 operation.Operation 逐字段
// 搬运)。State 是 §9 六态词汇(queued/running/succeeded/failed/
// cancelled/interrupted,与 v004 DDL CHECK 一字不差);Danger/Confirm 是
// NORMAL|DANGEROUS 与 NOT_REQUIRED|PENDING|CONFIRMED。ProgressDone/
// ProgressTotal 是进度词汇(终态行保留最后已知进度,不清零)。Result
// 是 result_json 逐字(终态前装配投影为空,省略);ErrorMessage 是
// error_message 逐字(uty.6:不折叠不改写;取消行携带取消注记)。时间
// 为 jsonx.FormatTime 布局;StartedAt/FinishedAt 空串 = 事实缺席,省略。
// Params/conflict domains/idempotency key/request hash 是提交面与账本
// 内部事实,不上读面 wire(本票没有提交面;行是「做到哪了」的答案,不
// 是「当时要什么」的重放)。
type OperationView struct {
	UID           string          `json:"uid"`
	Kind          string          `json:"kind"`
	Target        string          `json:"target"`
	State         string          `json:"state"`
	Danger        string          `json:"danger"`
	Confirm       string          `json:"confirm"`
	ProgressDone  int64           `json:"progressDone"`
	ProgressTotal int64           `json:"progressTotal"`
	Result        json.RawMessage `json:"result,omitempty"`
	ErrorMessage  string          `json:"errorMessage,omitempty"`
	CreatedAt     string          `json:"createdAt"`
	StartedAt     string          `json:"startedAt,omitempty"`
	FinishedAt    string          `json:"finishedAt,omitempty"`
	UpdatedAt     string          `json:"updatedAt"`
}

// OperationListQuery 是列表查询参数的传输侧形状。Kind/State 逐字透传
// (kind 词汇按注册面在域判定,state 六态词汇校验单点在域查询面,越界
// typed SCHEMA_INVALID);Limit 0 = 域缺省,越界由域 typed 拒绝;
// AfterCreatedAt/AfterID 是 keyset 锚(只返回 (created_at,id) 严格更旧
// 的行;二者同为空 = 从最新起)。Created_at 布局的字典序 == 时间序
// (jsonx/time.go),锚比较由装配的查询实现按 TEXT 字典序兑现。
type OperationListQuery struct {
	Kind           string
	State          string
	Limit          int
	AfterCreatedAt string
	AfterID        string
}

// OperationsScope 是一次请求的可见性范围(naslo-gzhd 属主鉴别):由
// handler 从会话主体与注入的 Admin 谓词求值,surface 据此过滤与鉴权。
// Admin=true 是部署级全量(§6.1 Admin 全权;含 SYSTEM 行);Subject
// 恒为请求会话主体 UID——非 Admin 腿的列表/单查/取消都只作用于
// subject 行,取消幂等账本也按 Subject 绑定。
type OperationsScope struct {
	Admin   bool
	Subject string
}

// OperationsSurface 是 Operation 传输面的消费者侧小接口(装配在
// internal/operation 之上实现;typed 拒绝逐字透传)。
//
// 契约:
//   - ListOperations:新→旧( created_at,id 降序)返回至多 limit 行;
//     hasMore=true 表示还有更旧的行(续页锚 = 本页最后一行的
//     (CreatedAt, UID));行缺 created_at 不是合法实现。scope 非
//     Admin 时只返回 subject 行。
//   - GetOperation:未知 uid 与「存在但非属主」同答 typed NOT_FOUND
//     (唯一未知答案,反枚举)。
//   - CancelOperation:取消 + 幂等账本,语义见文件头裁决与
//     operation.Runner.Cancel;重放已录行,同 key 异 uid →
//     IDEMPOTENCY_KEY_REUSED。仅属主或 Admin(scope),他人取消零效应
//     拒绝为同一 NOT_FOUND。
//   - ConfirmOperation:确认一条 DANGEROUS 操作(files.delete 批的确认
//     门;确认 CAS 与派发同一变更落地——Runner.Confirm)。幂等(已
//     CONFIRMED 重放同答 200);NORMAL 操作 SCHEMA_INVALID,终态操作
//     DEPENDENCY_BLOCKED,均逐字透传。仅属主或 Admin(scope),操作 uid
//     本身就是幂等把手,不收幂等键(trash confirm 同款)。
type OperationsSurface interface {
	ListOperations(ctx context.Context, scope OperationsScope, q OperationListQuery) (ops []OperationView, hasMore bool, err error)
	GetOperation(ctx context.Context, scope OperationsScope, uid string) (OperationView, error)
	CancelOperation(ctx context.Context, scope OperationsScope, uid, idempotencyKey string) (OperationView, error)
	ConfirmOperation(ctx context.Context, scope OperationsScope, uid string) (OperationView, error)
}

// OperationsDeps 是装配注入面。Surface、Sessions 与 Admin 必填(构造期
// fail-closed:没有会话门或角色判据的操作面不允许存在——缺角色判据
// 只能拒绝服务,不能静默按非 Admin 放行全局可见性)。
type OperationsDeps struct {
	Surface  OperationsSurface
	Sessions SessionResolver
	// Admin 报告主体是否持有 ADMIN 产品角色(principal_roles 逐次读,
	// 不缓存)。读错误必须上抛:角色证据不可读时整请求 typed 拒绝
	// (fail-closed),绝不静默按非 Admin 继续(纪律 5)。
	Admin func(ctx context.Context, uid string) (bool, error)
	Now   func() time.Time // nil → time.Now
}

// OperationsService 服务 /api/v1/operations。
type OperationsService struct {
	surface  OperationsSurface
	sessions SessionResolver
	admin    func(ctx context.Context, uid string) (bool, error)
	now      func() time.Time
}

// NewOperationsService 接线操作面。
func NewOperationsService(deps OperationsDeps) (*OperationsService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: operations requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: operations requires a session resolver")
	}
	if deps.Admin == nil {
		return nil, errs.E(errs.CodeInternal, "api: operations requires an admin role resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &OperationsService{surface: deps.Surface, sessions: deps.Sessions, admin: deps.Admin, now: now}, nil
}

// scopeFor 求值一次请求的可见性范围:角色证据读失败 typed 上抛
// (fail-closed,不折成非 Admin 继续)。
func (s *OperationsService) scopeFor(ctx context.Context, p SessionPrincipal) (OperationsScope, error) {
	admin, err := s.admin(ctx, p.UID)
	if err != nil {
		return OperationsScope{}, err
	}
	return OperationsScope{Admin: admin, Subject: p.UID}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *OperationsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "operations")
	mux.Handle("GET /api/v1/operations", g.session(s.handleList))
	mux.Handle("GET /api/v1/operations/{uid}", g.session(s.handleGet))
	mux.Handle("POST /api/v1/operations/{uid}/cancel", g.session(s.handleCancel))
	// naslo-tijz:DANGEROUS 操作(files.delete 批)的确认门——操作行停在
	// queued/PENDING 直到确认,确认即授权执行(与派发同一变更落地)。
	mux.Handle("POST /api/v1/operations/{uid}/confirm", g.session(s.handleConfirm))
	return mux
}

type operationsListResponse struct {
	Operations []OperationView `json:"operations"`
	NextCursor string          `json:"nextCursor,omitempty"`
	Complete   bool            `json:"complete"`
}

// handleList 回列表页。查询参数:kind、state(逐字透传给域校验)、
// limit(整数)、cursor("<createdAt>|<uid>" 形状)。scope 先行:角色
// 证据读失败 typed 拒绝(fail-closed),属主过滤在 surface。
func (s *OperationsService) handleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	scope, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	params := r.URL.Query()
	q := OperationListQuery{
		Kind:  params.Get("kind"),
		State: params.Get("state"),
	}
	if raw := params.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, "operations", errs.E(errs.CodeSchemaInvalid,
				"operations: limit must be an integer", "field", "limit"))
			return
		}
		q.Limit = n
	}
	if raw := params.Get("cursor"); raw != "" {
		createdAt, id, ok := strings.Cut(raw, "|")
		if !ok || createdAt == "" || id == "" || strings.Contains(id, "|") {
			writeError(w, "operations", errs.E(errs.CodeSchemaInvalid,
				"operations: cursor must be an operation continuation anchor", "field", "cursor"))
			return
		}
		if _, err := jsonx.ParseTime(createdAt); err != nil {
			writeError(w, "operations", errs.E(errs.CodeSchemaInvalid,
				"operations: cursor must be an operation continuation anchor", "field", "cursor"))
			return
		}
		q.AfterCreatedAt, q.AfterID = createdAt, id
	}
	ops, hasMore, err := s.surface.ListOperations(r.Context(), scope, q)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	if ops == nil {
		ops = []OperationView{}
	}
	out := operationsListResponse{
		Operations: ops,
		Complete:   !hasMore,
	}
	// 续页锚 = 本页最后一行的 (createdAt, uid);穷尽页不带游标
	// (notify.go 同纪律:Complete 页带 cursor 是契约 bug)。
	if hasMore && len(ops) > 0 {
		out.NextCursor = ops[len(ops)-1].CreatedAt + "|" + ops[len(ops)-1].UID
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGet 单查一条操作行(state/kind/进度词汇/错误逐字)。未知 uid
// 与非属主的 typed NOT_FOUND 逐字透传——同一答案形状,无差别可枚举。
func (s *OperationsService) handleGet(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	scope, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	view, err := s.surface.GetOperation(r.Context(), scope, r.PathValue("uid"))
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCancel 请求取消一条非终态操作。顺序即语义:会话门 → 幂等键
// 形状(必填 428、预算 422)→ 账本面(scope + uid + key 逐字交给
// 装配的账本实现;取消语义全部在域 Runner.Cancel;scope 先做属主
// 鉴权,非属主零效应拒绝为同一 NOT_FOUND)。重放已录操作行与
// 首次取消同一 200 信封。无请求体。CSRF 由装配层 CSRFMiddleware 把守
// (unsafe 方法)。
func (s *OperationsService) handleCancel(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "operations", errs.E(errs.CodePreconditionRequired,
			"operations: cancel requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "operations", errs.E(errs.CodeSchemaInvalid,
			"operations: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	scope, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	view, err := s.surface.CancelOperation(r.Context(), scope, r.PathValue("uid"), key)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleConfirm 确认一条 DANGEROUS 操作(naslo-tijz:files.delete 批的确认
// 门)。顺序即语义:会话门 → scope(角色证据读失败 typed 上抛)→ 账本面
// (scope + uid 逐字交给装配的实现;确认语义全部在域 Runner.Confirm)。无
// 请求体、无幂等键:操作 uid 本身就是幂等把手(已 CONFIRMED 重放同答
// 200;NORMAL → SCHEMA_INVALID;终态 → DEPENDENCY_BLOCKED,逐字透传)。
// 应答时刻的操作行视图:queued 腿确认后由 claim 循环异步派发,应答可能仍
// 显示 queued(诚实呈现:请求已送达,执行经 operation.changed 事件或轮询
// 观察)。CSRF 由装配层 CSRFMiddleware 把守(unsafe 方法)。
func (s *OperationsService) handleConfirm(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	scope, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	view, err := s.surface.ConfirmOperation(r.Context(), scope, r.PathValue("uid"))
	if err != nil {
		writeError(w, "operations", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
