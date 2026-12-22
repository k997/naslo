package api

// dupefind.go — 重复文件查找 HTTP 面(naslo-z5cpk,设计裁决 naslo-zplfk):
// 分级扫描触发(Operation)、分组结果读取、成员读取、入口解析
// (dupefind roots)四个端点的传输投影;扫描语义的全部裁决在
// internal/domain/files/dupefind.go,本面零复制。
//
// 端点裁决:
//
//	POST /api/v1/files/dupefind/scans {rootIds:[spc-*], budget?}
//	    触发一次分级扫描(kind files.dupefind.scan,Danger=普通——纯读
//	    报告,无 confirm 腿)→ 202 + 既有 OperationView(进度/取消零新增,
//	    走操作面)。幂等键纪律照 purge 提交(这是 Operation 提交):缺席
//	    428 PRECONDITION_REQUIRED、预算 ≤200 字节越界 422;逐字转发
//	    (principal + key),绑定判断在装配的账本实现(operation.Store
//	    .Create 的既有钉测)。principal 只取会话(身份判定不在 wire 上)。
//	    rootIds 空集是传输侧形状 422(域面 D-13 守卫的前置形状门)。
//	GET /api/v1/files/dupefind/scans/{uid}/groups?cursor&limit
//	    分组结果页(keyset on (scan_uid, seq),seq 升序=完成序;游标是
//	    十进制 seq 字符串,形状在本面 schema 边界 422——operations.go 的
//	    分页裁决同一哲学:dupefind_groups 有稳定 seq,无需二元组锚)。
//	    属主鉴别与 operations 同词形:scope(Admin/Subject)求值后逐字
//	    交给 surface,非属主/未知=同一 typed NOT_FOUND(反枚举,无第二种
//	    答案形状)。Admin 角色证据读失败 fail-closed typed 拒绝(纪律 5)。
//	GET /api/v1/files/dupefind/scans/{uid}/groups/{seq}/members?cursor&limit
//	    组成员页(keyset on (scan_uid, group_seq, seq);seq 是组内
//	    (rootId, relPath) 稳定序)。keepSeq 建议标记在组视图(纯展示,
//	    零清理语义——首版只报告)。
//	GET /api/v1/files/dupefind/roots
//	    当前主体 RW 授权空间列表(入口解析面)。逐主体过滤是装配职责
//	    (票 A 同型):会话门(非角色门——解析读),principal 逐字交给
//	    注入的 FilesRootsSource(EffectiveStorageRW 投影,与 files roots
//	    枚举同一事实源),本面不替装配判定。空集是诚实空态。
//
// 进度与取消零新增:GET /operations/{uid}、POST /operations/{uid}/cancel
// 是唯一观察/取消面(操作行 uid 即扫描 uid)。
//
// 依赖方向(trash.go/operations.go 同款,archtest 规则 (b)/(e)):api 不
// import internal/domain/files 与 internal/operation;行事实经
// DupefindSurface 消费者小接口进入,视图是本文件的投影类型(装配适配器
// 逐字段搬运;operation.Operation → OperationView 的投影也在装配);
// typed 拒绝逐字透传。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(sync.go 同型);JSON 严格解码(unknown field/重复键
// =422);请求体预算 16 KiB(小定形,bundle 源档);错误一律 errs 信封;
// CSRF 由装配层既有 CSRFMiddleware 包裹本 mux(POST 是 unsafe 方法,
// notify.go 同姿势,不在此重复)。

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// MaxDupefindScanBodyBytes 是扫描提交请求体预算(rootIds+budget 的小定形;
// bundle 源档)。
const MaxDupefindScanBodyBytes = 16 << 10

// DupefindBudgetWire 是请求侧预算形状(域 DupefindBudget 的 wire 镜像;
// 三轴皆可选,零值 = 域默认,负值/放大默认上限由域 typed 拒绝逐字透传)。
type DupefindBudgetWire struct {
	MaxFiles     int64 `json:"maxFiles,omitempty"`
	MaxHashBytes int64 `json:"maxHashBytes,omitempty"`
	DeadlineMs   int64 `json:"deadlineMs,omitempty"`
}

// DupefindGroupView 是一个重复内容组的投影(域 DupefindGroupRecord 的
// 客户端相关子集,逐字段搬运)。KeepSeq 是保留建议成员的成员 seq
// (组内最旧 mtime 优先,并列取 (rootId,relPath) 字典序最小)——纯展示
// 标记,不携带任何删除语义。
type DupefindGroupView struct {
	Seq         int64  `json:"seq"`
	Digest      string `json:"digest"`
	Size        int64  `json:"size"`
	Count       int64  `json:"count"`
	WastedBytes int64  `json:"wastedBytes"`
	KeepSeq     int64  `json:"keepSeq"`
}

// DupefindMemberView 是一个组成员文件的投影(rootId+relPath 可寻址;
// size/mtimeNs/ino 是扫描时刻观察的文件事实)。
type DupefindMemberView struct {
	Seq     int64  `json:"seq"`
	RootID  string `json:"rootId"`
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	MtimeNs int64  `json:"mtimeNs"`
	Ino     int64  `json:"ino"`
}

// dupefindRootsView 是 GET /api/v1/files/dupefind/roots 的应答形状。
type dupefindRootsView struct {
	Roots []DupefindRootView `json:"roots"`
}

// DupefindRootView 是入口解析面的一行(当前主体 RW 授权空间;id 即
// spc-* 寻址词)。
type DupefindRootView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DupefindSurface 是 dupefind 传输面的消费者侧小接口(装配在
// internal/domain/files 之上实现;typed 拒绝逐字透传)。
//
// SubmitScan 的幂等账本契约(装配实现必须满足;operation.Store.Create
// 的既有语义):
//   - 首次提交(账本未见该 key)→ 落 NORMAL 操作行(queued),结局记
//     在 (principal, key) 下;
//   - 同 (principal, key) + 语义同请求 → 重放:返回已录操作行,不再
//     提交(重复不扩影响);
//   - 同 (principal, key) + 语义异请求 → typed IDEMPOTENCY_KEY_REUSED
//     (409),什么都不提交。
type DupefindSurface interface {
	// SubmitScan 提交一次扫描(域 SubmitDupefindScan 的投影;principal
	// 只来自会话)。budget=nil = 域默认预算。
	SubmitScan(ctx context.Context, principal string, rootIDs []string, budget *DupefindBudgetWire, idempotencyKey string) (OperationView, error)
	// ScanGroups 分页一组结果页。属主鉴别与 operations 同词形(未知/
	// 非属主=同一 typed NOT_FOUND);admin=true 是部署级事实面。
	ScanGroups(ctx context.Context, principal string, admin bool, scanUID string, afterSeq int64, limit int) ([]DupefindGroupView, bool, error)
	// ScanMembers 分页一个组的成员页。
	ScanMembers(ctx context.Context, principal string, admin bool, scanUID string, groupSeq, afterSeq int64, limit int) ([]DupefindMemberView, bool, error)
}

// DupefindDeps 是装配注入面。Surface、RootsSource、Sessions 与 Admin
// 必填(构造期 fail-closed:没有会话门或角色判据的面不允许存在——缺
// 角色判据只能拒绝服务,不能静默按非 Admin 放行全局可见性;
// operations.go 同裁决)。
type DupefindDeps struct {
	Surface     DupefindSurface
	RootsSource FilesRootsSource
	Sessions    SessionResolver
	// Admin 报告主体是否持有 ADMIN 产品角色(principal_roles 逐次读,
	// 不缓存)。读错误必须上抛:角色证据不可读时整请求 typed 拒绝
	// (fail-closed),绝不静默按非 Admin 继续(纪律 5)。
	Admin func(ctx context.Context, uid string) (bool, error)
}

// DupefindService 服务 /api/v1/files/dupefind。
type DupefindService struct {
	surface     DupefindSurface
	rootsSource FilesRootsSource
	sessions    SessionResolver
	admin       func(ctx context.Context, uid string) (bool, error)
}

// NewDupefindService 接线重复文件查找面。
func NewDupefindService(deps DupefindDeps) (*DupefindService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: dupefind requires a surface")
	}
	if deps.RootsSource == nil {
		return nil, errs.E(errs.CodeInternal, "api: dupefind requires a roots source")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: dupefind requires a session resolver")
	}
	if deps.Admin == nil {
		return nil, errs.E(errs.CodeInternal, "api: dupefind requires an admin role resolver")
	}
	return &DupefindService{surface: deps.Surface, rootsSource: deps.RootsSource,
		sessions: deps.Sessions, admin: deps.Admin}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *DupefindService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, time.Now, "dupefind")
	mux.Handle("POST /api/v1/files/dupefind/scans", g.session(s.handleSubmitScan))
	mux.Handle("GET /api/v1/files/dupefind/scans/{uid}/groups", g.session(s.handleScanGroups))
	mux.Handle("GET /api/v1/files/dupefind/scans/{uid}/groups/{seq}/members", g.session(s.handleScanMembers))
	mux.Handle("GET /api/v1/files/dupefind/roots", g.session(s.handleRoots))
	return mux
}

// scopeFor 求值一次读取请求的可见性范围:角色证据读失败 typed 上抛
// (fail-closed,不折成非 Admin 继续;operations.go 同款)。
func (s *DupefindService) scopeFor(ctx context.Context, p SessionPrincipal) (bool, string, error) {
	admin, err := s.admin(ctx, p.UID)
	if err != nil {
		return false, "", err
	}
	return admin, p.UID, nil
}

type dupefindScanRequest struct {
	RootIDs []string            `json:"rootIds"`
	Budget  *DupefindBudgetWire `json:"budget,omitempty"`
}

// handleSubmitScan 提交一次扫描(202 + 操作行视图)。顺序即语义:会话门
// → 形状门(rootIds 空集)→ 幂等键形状(缺席 428、预算 422,与 purge
// 提交同一纪律——这是 Operation 提交)→ 账本面(principal + key 逐字
// 转发;逐根授权/预算归一全部在域受理门)。重放已录操作行与首次提交
// 同一 202 信封。
func (s *DupefindService) handleSubmitScan(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req dupefindScanRequest
	if !decodeJSON(w, r, "dupefind", &req, MaxDupefindScanBodyBytes) {
		return
	}
	if len(req.RootIDs) == 0 {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: a scan must carry at least one root id", "field", "rootIds"))
		return
	}
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "dupefind", errs.E(errs.CodePreconditionRequired,
			"dupefind: scan submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	view, err := s.surface.SubmitScan(r.Context(), principal.UID, req.RootIDs, req.Budget, key)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// dupefindSeqCursor parses the decimal seq cursor (the keyset anchor). The
// shape lives at this boundary (422); the keyset predicate belongs to the
// assembly's query implementation (operations.go 分页裁决同哲学).
func dupefindSeqCursor(raw string) (int64, bool) {
	if raw == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 || strings.HasPrefix(raw, "+") || strings.HasPrefix(raw, "-") {
		return 0, false
	}
	return n, true
}

func dupefindLimit(raw string) (int, bool) {
	if raw == "" {
		return 100, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

type dupefindGroupsResponse struct {
	Groups     []DupefindGroupView `json:"groups"`
	NextCursor string              `json:"nextCursor,omitempty"`
	Complete   bool                `json:"complete"`
}

// handleScanGroups 回分组结果页。顺序即语义:会话门 → scope(角色证据
// 读失败 typed 拒绝)→ 游标/limit 形状门 → 属主鉴别在 surface(未知/
// 非属主同一 typed NOT_FOUND)。穷尽页不带游标(notify.go 同纪律)。
func (s *DupefindService) handleScanGroups(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	admin, subject, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	afterSeq, ok := dupefindSeqCursor(r.URL.Query().Get("cursor"))
	if !ok {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: cursor must be a group continuation anchor", "field", "cursor"))
		return
	}
	limit, ok := dupefindLimit(r.URL.Query().Get("limit"))
	if !ok {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: limit must be a positive integer", "field", "limit"))
		return
	}
	groups, hasMore, err := s.surface.ScanGroups(r.Context(), subject, admin, r.PathValue("uid"), afterSeq, limit)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	if groups == nil {
		groups = []DupefindGroupView{}
	}
	out := dupefindGroupsResponse{Groups: groups, Complete: !hasMore}
	if hasMore && len(groups) > 0 {
		out.NextCursor = strconv.FormatInt(groups[len(groups)-1].Seq, 10)
	}
	writeJSON(w, http.StatusOK, out)
}

type dupefindMembersResponse struct {
	Members    []DupefindMemberView `json:"members"`
	NextCursor string               `json:"nextCursor,omitempty"`
	Complete   bool                 `json:"complete"`
}

// handleScanMembers 回一个组的成员页。groupSeq 是路径段(十进制形状门);
// 其余与 groups 页同纪律。
func (s *DupefindService) handleScanMembers(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	admin, subject, err := s.scopeFor(r.Context(), principal)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	groupSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || groupSeq <= 0 {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: group seq must be a positive integer", "field", "seq"))
		return
	}
	afterSeq, ok := dupefindSeqCursor(r.URL.Query().Get("cursor"))
	if !ok {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: cursor must be a member continuation anchor", "field", "cursor"))
		return
	}
	limit, ok := dupefindLimit(r.URL.Query().Get("limit"))
	if !ok {
		writeError(w, "dupefind", errs.E(errs.CodeSchemaInvalid,
			"dupefind: limit must be a positive integer", "field", "limit"))
		return
	}
	members, hasMore, err := s.surface.ScanMembers(r.Context(), subject, admin, r.PathValue("uid"), groupSeq, afterSeq, limit)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	if members == nil {
		members = []DupefindMemberView{}
	}
	out := dupefindMembersResponse{Members: members, Complete: !hasMore}
	if hasMore && len(members) > 0 {
		out.NextCursor = strconv.FormatInt(members[len(members)-1].Seq, 10)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRoots 回当前主体 RW 授权空间列表(入口解析面)。会话门(非角色
// 门——解析读),principal 逐字交给注入的 FilesRootsSource(逐主体过滤
// 是装配职责,票 A 同型);空集是诚实空态,绝不造默认根。
func (s *DupefindService) handleRoots(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	entries, err := s.rootsSource.ListRoots(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "dupefind", err)
		return
	}
	roots := make([]DupefindRootView, 0, len(entries))
	for _, e := range entries {
		roots = append(roots, DupefindRootView{ID: e.ID, Name: e.Name})
	}
	writeJSON(w, http.StatusOK, dupefindRootsView{Roots: roots})
}
