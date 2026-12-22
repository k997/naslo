package api

// roots.go — 目录资源登记面(naslo-ujzr,split/content-core Phase 1)。
// Core-only 部署没有存储导入面(设备扫描/单盘创建归管理面);已存在的
// 宿主目录经本面手动登记成 Files 可寻址的目录资源(storage space +
// binding 行),授权/撤权复用 storage 授权行词汇。
//
// 面内纪律(与既有管理面同款):
//   - 全部 admin 门(session → role gate → 形状门,次序即语义);
//   - 写动词走装配注入的 RootsSurface(archtest 规则 (b)/(e):api 不
//     import 域/sqlite,域函数路径在装配层闭合);
//   - 解除登记 fail-closed:残留授权/活跃引用未清 → typed
//     DEPENDENCY_BLOCKED 携阻塞清单,不级联删数据、不删磁盘目录;
//   - GET /api/v1/roots 是管理读面(admin 门;主体的 Files 根可见性走
//     既有 /api/v1/files/roots 的 EffectiveStorageRW 投影,本面不复制)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// RootView 是一条已登记目录资源的行视图。
type RootView struct {
	// UID 是空间 uid(spc-*;Files rootId 同一词)。
	UID string `json:"uid"`
	// Name 是登记名(产品空间名词形)。
	Name string `json:"name"`
	// Path 是登记的宿主绝对路径(绑定行事实)。
	Path string `json:"path"`
	// Provider 是绑定行 Provider 词(root registry 登记恒 fslocal)。
	Provider string `json:"provider"`
	// Status 呈现空间管理类别(Managed=登记在册)。
	Status string `json:"status"`
	// Availability 呈现空间可用性轴(观察词汇原样)。
	Availability string `json:"availability"`
	// CreatedAt 是登记时刻(jsonx 定宽 UTC)。
	CreatedAt string `json:"createdAt"`
}

// RootGrantView 是一条目录资源授权行。
type RootGrantView struct {
	// UID 是目录资源 uid。
	UID string `json:"uid"`
	// Subject 是被授权主体(裸 UID 或 "group:<组UID>")。
	Subject string `json:"subject"`
	// CreatedAt / UpdatedAt 是授权行时刻(jsonx 定宽 UTC)。
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// RootRegisterRequest 是 POST /api/v1/roots 的请求体。
type RootRegisterRequest struct {
	// Name 是产品空间名(词形校验单点在域:非空、≤127 字节、非「.」
	//「..」、不以「-」开头、字符集 [A-Za-z0-9._+-])。
	Name string `json:"name"`
	// Path 是宿主绝对路径;目录必须真实存在且是目录(装配在写前观察)。
	Path string `json:"path"`
}

// RootGrantRequest 是 POST /api/v1/roots/{uid}/grants 的请求体。
type RootGrantRequest struct {
	// Subject 是被授权主体(裸 UID 或 "group:<组UID>";存在性与形状校
	// 验单点在域)。
	Subject string `json:"subject"`
}

// RootGrantsView 是一个目录资源的授权视图:直接行 + 继承来源标注
// (naslo-rmmf:管理台既有展示「父级继承来源」——Core 面是该展示在生产
// 的唯一来源(Manager 授权路由不挂载),继承标注随直接行同面应答,产品
// 展示不因迁移而静默丢失)。Inherited 行型复用 StorageGrantInheritance
// View(同一 wire 词汇,零第二投影)。
type RootGrantsView struct {
	Grants    []RootGrantView               `json:"grants"`
	Inherited []StorageGrantInheritanceView `json:"inherited"`
}

// RootsSurface 是目录资源登记面的消费者小接口(装配注入;域函数路径与
// fail-closed 引用预检在装配层闭合,本面零复制)。
type RootsSurface interface {
	// ListRoots 列出全部已登记目录资源(有绑定行的空间;确定性序)。
	ListRoots(ctx context.Context) ([]RootView, error)
	// RegisterRoot 登记一个已存在的宿主目录(写前观察目录真实存在且是
	// 目录;同路径/同目录身份重复登记 typed 拒绝;写后读回核对)。
	RegisterRoot(ctx context.Context, actor, name, path string) (RootView, error)
	// DeregisterRoot 解除登记(fail-closed:残留授权/活跃引用 typed
	// DEPENDENCY_BLOCKED 携阻塞清单;不删数据、不删磁盘目录)。
	DeregisterRoot(ctx context.Context, actor, uid string) error
	// ListGrants 列出目录资源的授权行与继承来源标注。
	ListGrants(ctx context.Context, uid string) (RootGrantsView, error)
	// GrantRoot 授予某主体对该目录资源的 RW。
	GrantRoot(ctx context.Context, actor, uid, subject string) (RootGrantView, error)
	// RevokeRoot 撤回某主体对该目录资源的 RW。
	RevokeRoot(ctx context.Context, actor, uid, subject string) error
}

// RootsDeps 是装配注入面。Surface/Sessions/Authorize 必填(构造期
// fail-closed,工程纪律 7)。Core-only 无 SMB 传播腿——授权变更的协议
// 渲染腿由更完整的部署闭合,这里不伪装传播成功(域授权行是唯一事实)。
type RootsDeps struct {
	Surface   RootsSurface
	Sessions  SessionResolver
	Authorize func(p SessionPrincipal) error
	Now       func() time.Time // nil → time.Now
}

// RootsService serves /api/v1/roots 子树。
type RootsService struct {
	surface   RootsSurface
	sessions  SessionResolver
	authorize func(p SessionPrincipal) error
	now       func() time.Time
}

// NewRootsService 接线目录资源登记面。
func NewRootsService(deps RootsDeps) (*RootsService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: roots requires a registry surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: roots requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: roots requires an authorization gate")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &RootsService{
		surface:   deps.Surface,
		sessions:  deps.Sessions,
		authorize: deps.Authorize,
		now:       now,
	}, nil
}

// Handler builds the routing. Go 的 method+path pattern 对其他方法答 405。
func (s *RootsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "roots").withFallbackFace("setup")
	admin := contextPrincipalAdmin(func(ctx context.Context, p SessionPrincipal) error { return s.authorize(p) })
	mux.Handle("GET /api/v1/roots", g.admin(admin, s.handleList))
	mux.Handle("POST /api/v1/roots", g.admin(admin, s.handleRegister))
	mux.Handle("DELETE /api/v1/roots/{uid}", g.admin(admin, s.handleDeregister))
	mux.Handle("GET /api/v1/roots/{uid}/grants", g.admin(admin, s.handleListGrants))
	mux.Handle("POST /api/v1/roots/{uid}/grants", g.admin(admin, s.handleGrant))
	mux.Handle("DELETE /api/v1/roots/{uid}/grants/{subject}", g.admin(admin, s.handleRevoke))
	return mux
}

func (s *RootsService) handleList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	roots, err := s.surface.ListRoots(r.Context())
	if err != nil {
		writeError(w, "roots", err)
		return
	}
	if roots == nil {
		roots = []RootView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"roots": roots})
}

func (s *RootsService) handleRegister(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var req RootRegisterRequest
	if !decodeJSON(w, r, "roots", &req, 1<<20) {
		return
	}
	if req.Name == "" || req.Path == "" {
		writeError(w, "roots", errs.E(errs.CodeSchemaInvalid,
			"roots: registration requires both name and path", "field", "name,path"))
		return
	}
	view, err := s.surface.RegisterRoot(r.Context(), actor.UID, req.Name, req.Path)
	if err != nil {
		writeError(w, "roots", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *RootsService) handleDeregister(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeError(w, "roots", errs.E(errs.CodeSchemaInvalid, "roots: uid is required", "field", "uid"))
		return
	}
	if err := s.surface.DeregisterRoot(r.Context(), actor.UID, uid); err != nil {
		writeError(w, "roots", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *RootsService) handleListGrants(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeError(w, "roots", errs.E(errs.CodeSchemaInvalid, "roots: uid is required", "field", "uid"))
		return
	}
	view, err := s.surface.ListGrants(r.Context(), uid)
	if err != nil {
		writeError(w, "roots", err)
		return
	}
	if view.Grants == nil {
		view.Grants = []RootGrantView{}
	}
	if view.Inherited == nil {
		view.Inherited = []StorageGrantInheritanceView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": view.Grants, "inherited": view.Inherited})
}

func (s *RootsService) handleGrant(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	var req RootGrantRequest
	if !decodeJSON(w, r, "roots", &req, 1<<20) {
		return
	}
	if uid == "" || req.Subject == "" {
		writeError(w, "roots", errs.E(errs.CodeSchemaInvalid,
			"roots: a grant requires uid and subject", "field", "uid,subject"))
		return
	}
	view, err := s.surface.GrantRoot(r.Context(), actor.UID, uid, req.Subject)
	if err != nil {
		writeError(w, "roots", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *RootsService) handleRevoke(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	subject := r.PathValue("subject")
	if uid == "" || subject == "" {
		writeError(w, "roots", errs.E(errs.CodeSchemaInvalid,
			"roots: a revocation requires uid and subject", "field", "uid,subject"))
		return
	}
	if err := s.surface.RevokeRoot(r.Context(), actor.UID, uid, subject); err != nil {
		writeError(w, "roots", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
