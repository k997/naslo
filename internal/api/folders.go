package api

// folders.go — 目录资源之上的共享目录面(naslo-cztn Phase 2,split/
// content-core)。Core-only 部署补齐 Phase 1 的已知缺口:内容的索引/搜索
// 策略面依赖 shared_folders 行(contentFolderRoots=sharing.ListFolders),
// 而 Core 没有存储导入/共享协议面——没有 folder 行,索引策略无法启用,
// 搜索是死面。本面在 root registry 之上落最小 folder 事实面(创建/列表/
// 删除),写入走装配注入的 RootsFoldersSurface(archtest 规则 (b)/(e):
// api 不 import 域/sqlite,sharing 域函数路径在装配层闭合)。
//
// 与既有 /api/v1/sharing 族(nasd 管理面)的边界:本面只有 folder 事实动
// 词,没有协议 binding/drain/实例处置腿——那些是协议 Provider 面(Core
// 缺席,诚实不挂载)。路径锚定 /api/v1/roots/{uid}/folders:folder 定义
// 即「某空间中的真实目录」(sharing 域 doc.go),空间 = root registry 的
// 目录资源 UID,同一词汇。
//
// 面内纪律(roots.go 同款):
//   - 全部 admin 门(session → role gate → 形状门,次序即语义);
//   - 删除 fail-closed:启用中的内容索引策略是本面之上的活引用 → typed
//     DEPENDENCY_BLOCKED(sharing 域守卫挡 binding/sync/backup/trash,索引
//     策略行在域里是「记录在案、不阻塞」——它是 Files/content 域自己的配
//     置面,本面的引用预检在装配层闭合,不跨域改域守卫);
//   - DELETE/PUT 走 If-Match 乐观并发(sharing 族同款:缺席/非整数 428)。
//
// 产品位三元组(readOnly/protocolHidden/uiHidden)随创建与更新整组携带
// (naslo-rmmf,GAP-02):Web 管理台的共享文件夹表单三格俱备,域 FolderSpec/
// FolderUpdateSpec 早已支持——本面先前只传 name/path,产品表单的另三格
// 无传输表达,补上即闭环。PUT(更新)的存在同样是对齐:Manager 面
// UpdateFolder 的 UNSUPPORTED 拒词逐字指向 "PUT /api/v1/roots/{uid}/
// folders/{folderUID} on the core origin"(sharingwiring.go:915-918),该
// 路由此前方缺席,拒词指向 404——本提交补齐它。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// FolderView 是一条共享目录的行视图(sharing.Folder 的传输投影)。
type FolderView struct {
	// UID 是 folder uid(shf-*)。
	UID string `json:"uid"`
	// RootUID 是所属目录资源(空间)uid(spc-*)。
	RootUID string `json:"rootUid"`
	// Name 是产品显示名(UNIQUE,含墓碑保留名)。
	Name string `json:"name"`
	// Path 是空间视图根内的 canonical 相对路径(NormalizePath 落库)。
	Path string `json:"path"`
	// ReadOnly/ProtocolHidden/UIHidden 是 folder 行的产品位(naslo-lxg8
	// 起随行:split 部署的 Manager 协议面经本面读取 folder 事实,渲染
	// 输入消费 readOnly——目录写保护承诺是每个客户端读写轴的上界;隐藏
	// 两维独立并行。缺省 false,与域 FolderSpec 缺省同形)。
	ReadOnly       bool `json:"readOnly"`
	ProtocolHidden bool `json:"protocolHidden"`
	UIHidden       bool `json:"uiHidden"`
	// EntityVersion 是乐观并发计数(If-Match 的取值源)。
	EntityVersion int64 `json:"entityVersion"`
	// CreatedAt / UpdatedAt 是行时刻(jsonx 定宽 UTC)。
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// FolderCreateRequest 是 POST /api/v1/roots/{uid}/folders 的请求体。
type FolderCreateRequest struct {
	// Name 是产品显示名(词形校验单点在域:非空等)。
	Name string `json:"name"`
	// Path 是空间(目录资源)内的相对路径;域 NormalizePath 拒绝 ".." 逃
	// 逸、空路径、NUL、超长与保留前缀。
	Path string `json:"path"`
	// ReadOnly/ProtocolHidden/UIHidden 是 folder 行的产品位(naslo-lxg8
	// 起随行,域 FolderSpec 同款缺省 false)。省略即 false——JSON 缺字段
	// 与显式 false 在同一落点,与域缺省同形。
	ReadOnly       bool `json:"readOnly"`
	ProtocolHidden bool `json:"protocolHidden"`
	UIHidden       bool `json:"uiHidden"`
}

// FolderUpdateRequest 是 PUT /api/v1/roots/{uid}/folders/{folderUID} 的
// 请求体(全量替换,sharing 族 api.SharingFolderUpdate 同形:改名/改路径/
// 改 ReadOnly/改隐藏两维整组携带,省略的布尔即 false;无部分更新形状)。
// SpaceUID 不在更新面:一个共享不跨多个空间(sharing 域 doc.go),跨空间
// 是「删除 + 重建」,不是改列。
type FolderUpdateRequest struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	ReadOnly       bool   `json:"readOnly"`
	ProtocolHidden bool   `json:"protocolHidden"`
	UIHidden       bool   `json:"uiHidden"`
}

// RootsFoldersSurface 是本面的消费者小接口(装配注入;sharing 域函数路
// 径与索引策略引用预检在装配层闭合,本面零复制)。
type RootsFoldersSurface interface {
	// ListRootFolders 列出该目录资源下的全部 Active folder(确定性序)。
	// 资源不存在是 typed NOT_FOUND。
	ListRootFolders(ctx context.Context, rootUID string) ([]FolderView, error)
	// CreateRootFolder 创建 folder(=导入已有目录;域准入:空间存在性/
	// 路径重叠/名字唯一)并写后读回。req 是已过本面形状门的请求体
	// (name/path 非空在 handler 裁决)。
	CreateRootFolder(ctx context.Context, actor, rootUID string, req FolderCreateRequest) (FolderView, error)
	// UpdateRootFolder 更新一个 Active folder 的产品元数据(改名/改路径/
	// 改产品位三元组;域准入:重叠校验自身除外/墓碑冻结/名字唯一)。
	// expectedVersion 是调用方读到的 entity_version(If-Match 乐观并发,
	// DeleteRootFolder 同款);folder 不属于该 root 是 typed NOT_FOUND。
	UpdateRootFolder(ctx context.Context, actor, rootUID, folderUID string, update FolderUpdateRequest, expectedVersion int64) (FolderView, error)
	// DeleteRootFolder 删除 folder(fail-closed:启用中的内容索引策略或域
	// 守卫的任一引用未清 → typed DEPENDENCY_BLOCKED;If-Match 乐观并发)。
	DeleteRootFolder(ctx context.Context, actor, rootUID, folderUID string, expectedVersion int64) error
	// ListFolderGrants 列出一个 folder 的文件夹级授权覆盖行(主体字典序,
	// 域保证;folder 不存在 typed NOT_FOUND)。
	ListFolderGrants(ctx context.Context, rootUID, folderUID string) ([]FolderGrantView, error)
	// GrantFolder 设(或覆盖)一条文件夹级 RW/RO 授权行(upsert;folder
	// 存在且 Active,主体形状/存在性与 access 二值词汇校验单点在域;
	// storage.folder.grant 审计行骑域写事务)。
	GrantFolder(ctx context.Context, actor, rootUID, folderUID, subject, access string) (FolderGrantView, error)
	// RevokeFolder 移除一条文件夹级授权行(行不存在 typed NOT_FOUND;
	// storage.folder.revoke 审计行骑域写事务)。
	RevokeFolder(ctx context.Context, actor, rootUID, folderUID, subject string) error
}

// RootsFoldersDeps 是装配注入面。Surface/Sessions/Authorize 必填(构造期
// fail-closed,工程纪律 7)。
type RootsFoldersDeps struct {
	Surface   RootsFoldersSurface
	Sessions  SessionResolver
	Authorize func(p SessionPrincipal) error
	Now       func() time.Time // nil → time.Now
}

// FolderGrantView 是一条文件夹级授权覆盖行(naslo-0fohz):一个主体在一
// 个 folder 上的 RW/RO 覆盖事实(逐主体覆盖空间授权;无 DENY——缺席即
// 不可访问)。
type FolderGrantView struct {
	// UID 是所属目录资源(空间)uid(spc-*,与 RootGrantView.UID 同词)。
	UID string `json:"uid"`
	// FolderUID 是覆盖行所在的 folder uid(shf-*)。
	FolderUID string `json:"folderUid"`
	// Subject 是被授权主体(裸 UID 或 "group:<组UID>")。
	Subject string `json:"subject"`
	// Access 是覆盖词汇(RW|RO 二值)。
	Access string `json:"access"`
	// CreatedAt / UpdatedAt 是授权行时刻(jsonx 定宽 UTC)。
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// FolderGrantRequest 是 POST /api/v1/roots/{uid}/folders/{folderUID}/grants
// 的请求体。
type FolderGrantRequest struct {
	// Subject 是被授权主体(裸 UID 或 "group:<组UID>";存在性与形状校
	// 验单点在域)。
	Subject string `json:"subject"`
	// Access 是覆盖词汇(RW|RO;DENY 与词形外值 typed SCHEMA_INVALID——
	// 词汇裁决:DENY 不进本表,缺席即不可访问)。
	Access string `json:"access"`
}

// RootsFoldersService serves /api/v1/roots/{uid}/folders 子树。
type RootsFoldersService struct {
	surface   RootsFoldersSurface
	sessions  SessionResolver
	authorize func(p SessionPrincipal) error
	now       func() time.Time
}

// NewRootsFoldersService 接线共享目录事实面。
func NewRootsFoldersService(deps RootsFoldersDeps) (*RootsFoldersService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: root folders requires a folders surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: root folders requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: root folders requires an authorization gate")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &RootsFoldersService{
		surface:   deps.Surface,
		sessions:  deps.Sessions,
		authorize: deps.Authorize,
		now:       now,
	}, nil
}

// Handler builds the routing. Go 的 method+path pattern 对其他方法答 405。
func (s *RootsFoldersService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "folders").withFallbackFace("setup")
	admin := contextPrincipalAdmin(func(ctx context.Context, p SessionPrincipal) error { return s.authorize(p) })
	mux.Handle("GET /api/v1/roots/{uid}/folders", g.admin(admin, s.handleList))
	mux.Handle("POST /api/v1/roots/{uid}/folders", g.admin(admin, s.handleCreate))
	mux.Handle("PUT /api/v1/roots/{uid}/folders/{folderUID}", g.admin(admin, s.handleUpdate))
	mux.Handle("DELETE /api/v1/roots/{uid}/folders/{folderUID}", g.admin(admin, s.handleDelete))
	// 文件夹级授权覆盖族(naslo-0fohz;roots.go 既有 grants 家族同款门序
	// 与形状:admin 门 → 域裁定 typed 透传)。
	mux.Handle("GET /api/v1/roots/{uid}/folders/{folderUID}/grants", g.admin(admin, s.handleListFolderGrants))
	mux.Handle("POST /api/v1/roots/{uid}/folders/{folderUID}/grants", g.admin(admin, s.handleGrantFolder))
	mux.Handle("DELETE /api/v1/roots/{uid}/folders/{folderUID}/grants/{subject}", g.admin(admin, s.handleRevokeFolder))
	return mux
}

func (s *RootsFoldersService) handleList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	uid := r.PathValue("uid")
	if uid == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid, "folders: uid is required", "field", "uid"))
		return
	}
	folders, err := s.surface.ListRootFolders(r.Context(), uid)
	if err != nil {
		writeError(w, "folders", err)
		return
	}
	if folders == nil {
		folders = []FolderView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (s *RootsFoldersService) handleCreate(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	var req FolderCreateRequest
	if !decodeJSON(w, r, "folders", &req, 1<<20) {
		return
	}
	if uid == "" || req.Name == "" || req.Path == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: creating a folder requires uid, name and path", "field", "uid,name,path"))
		return
	}
	view, err := s.surface.CreateRootFolder(r.Context(), actor.UID, uid, req)
	if err != nil {
		writeError(w, "folders", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

// handleUpdate 全量更新一个 folder 的产品元数据(If-Match 乐观并发与
// delete 同门:缺席/非整数 428——先读再改是本面的形状要求)。应答是
// 200 + 写后读回的行视图(装配层以库内事实应答)。
func (s *RootsFoldersService) handleUpdate(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	folderUID := r.PathValue("folderUID")
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "folders", errs.E(errs.CodePreconditionRequired,
			"folders: update requires an If-Match entity version (read the folder first)",
			"field", "If-Match"))
		return
	}
	var req FolderUpdateRequest
	if !decodeJSON(w, r, "folders", &req, 1<<20) {
		return
	}
	if uid == "" || folderUID == "" || req.Name == "" || req.Path == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: updating a folder requires uid, folderUID, name and path", "field", "uid,folderUID,name,path"))
		return
	}
	view, err := s.surface.UpdateRootFolder(r.Context(), actor.UID, uid, folderUID, req, expected)
	if err != nil {
		writeError(w, "folders", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *RootsFoldersService) handleDelete(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	folderUID := r.PathValue("folderUID")
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "folders", errs.E(errs.CodePreconditionRequired,
			"folders: delete requires an If-Match entity version (read the folder first)",
			"field", "If-Match"))
		return
	}
	if uid == "" || folderUID == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: delete requires uid and folderUID", "field", "uid,folderUID"))
		return
	}
	if err := s.surface.DeleteRootFolder(r.Context(), actor.UID, uid, folderUID, expected); err != nil {
		writeError(w, "folders", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *RootsFoldersService) handleListFolderGrants(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	uid := r.PathValue("uid")
	folderUID := r.PathValue("folderUID")
	if uid == "" || folderUID == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: listing grants requires uid and folderUID", "field", "uid,folderUID"))
		return
	}
	grants, err := s.surface.ListFolderGrants(r.Context(), uid, folderUID)
	if err != nil {
		writeError(w, "folders", err)
		return
	}
	if grants == nil {
		grants = []FolderGrantView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": grants})
}

// handleGrantFolder 设(或覆盖)一条文件夹授权行(body {subject, access};
// 重复设值是覆盖——upsert,201 应答写后读回的库内行)。
func (s *RootsFoldersService) handleGrantFolder(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	folderUID := r.PathValue("folderUID")
	var req FolderGrantRequest
	if !decodeJSON(w, r, "folders", &req, 1<<20) {
		return
	}
	if uid == "" || folderUID == "" || req.Subject == "" || req.Access == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: a folder grant requires uid, folderUID, subject and access", "field", "uid,folderUID,subject,access"))
		return
	}
	view, err := s.surface.GrantFolder(r.Context(), actor.UID, uid, folderUID, req.Subject, req.Access)
	if err != nil {
		writeError(w, "folders", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *RootsFoldersService) handleRevokeFolder(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := r.PathValue("uid")
	folderUID := r.PathValue("folderUID")
	subject := r.PathValue("subject")
	if uid == "" || folderUID == "" || subject == "" {
		writeError(w, "folders", errs.E(errs.CodeSchemaInvalid,
			"folders: a folder revocation requires uid, folderUID and subject", "field", "uid,folderUID,subject"))
		return
	}
	if err := s.surface.RevokeFolder(r.Context(), actor.UID, uid, folderUID, subject); err != nil {
		writeError(w, "folders", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
