package api

// externalrepo.go — 外部备份仓库登记/浏览/恢复 HTTP 传输(naslo-dpt.4,
// architecture.md §8.1「复用已有仓库和可识别配置」「成功以数据读回复
// 核为准」、问答 G18)。域语义的全部裁决在 internal/domain/protection
// (external.go/external_service.go/external_restore.go):登记≠接管的
// 类型边界、验证先行、凭据卫生、只读浏览、恢复出口门序。本面只是这些
// 域面的传输投影,不复制任何语义。
//
// 端点(读域签名后定,裁决依据随端点):
//
//	GET /api/v1/protection/external/repos
//	    登记列表(元数据投影;凭据只以密封引用形状出现,材料永不入响应)。
//	    未接线装配 = typed EXTERNAL_UNSUPPORTED 409 逐字透传。
//	POST /api/v1/protection/external/repos
//	    登记一台外部仓库(验证先行:域先真跑引擎验证再落账)→ 201。必带
//	    Idempotency-Key(缺席 428、预算 422):登记铸造密封 blob,重放绑定
//	    在 (principal, key) 传输账本(装配契约同 snapshot 创建:同 key 语
//	    义同请求 → 重放已录条目,绝不二次密封;异请求 → 409
//	    IDEMPOTENCY_KEY_REUSED)。请求体携带 restic 密码一次;S3 仓库
//	    另带 s3AccessKeyID/s3SecretAccessKey。凭据都只封存一次,响应与
//	    日志零出现(凭据卫生 canary 钉测)。
//	GET /api/v1/protection/external/repos/{repoUid}
//	    单条登记(写后必观察的客户端读面)。
//	DELETE /api/v1/protection/external/repos/{repoUid}
//	    停止管理(只摘登记行;用户仓库本体永不触碰)→ 200。无幂等键:
//	    重复删除第二答 NOT_FOUND。
//	POST /api/v1/protection/external/repos/{repoUid}/verify
//	    重验证(真引擎读回,观察事实刷新)→ 200。观察动作天然幂等,无键。
//	GET /api/v1/protection/external/repos/{repoUid}/snapshots
//	    只读浏览:快照列表(引擎读回)。逐行过捕获根读授权门(naslo-xdp3):
//	    无权行整行剔除,全不可读是诚实空集 [](列表是读面投影,没有单一
//	    寻址,不答 403)。
//	GET /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/entries?path=
//	    只读浏览:快照内目录清单(path 缺席 = 顶层;快照内绝对寻址;
//	    skipped = 本目录不投影的特殊节点计数——视图声明自己没展示什么)。
//	    逐快照读授权门(naslo-xdp3):捕获根无读授权 = typed 拒绝。
//	POST /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore/preview
//	    恢复前展示(§8.1 来源/目标/覆盖范围;occupied 在本面恒为拒绝理
//	    由——没有覆盖确认词,恢复只有非破坏复制)。请求体 {target};纯推
//	    导无账本事实 → 不收幂等键。门序(naslo-xdp3):快照来源读授权 →
//	    目标空间写授权(backup 面 preview 同序)。
//	POST /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore
//	    提交恢复 Operation(kind protection.external.restore)→ 202。必带
//	    Idempotency-Key(绑定同登记)。门序同 preview(naslo-xdp3)。
//	    operation 恒 NORMAL/NOT_REQUIRED:外部仓库恢复没有 overwrite 模式
//	    (原位置在用户的仓库里,NAS 不碰——登记≠接管),没有 confirm 端点。
//
// typed 透传:EXTERNAL_UNSUPPORTED(409 Blocked)、NOT_FOUND(404)、
// ALREADY_EXISTS(409)、RESTORE_CONFLICT(409 Replan)、
// OBSERVATION_STALE(409)、SCHEMA_INVALID(422)、DEPENDENCY_BLOCKED(409)
// 都是域码,信封逐字透传。
//
// 依赖方向(snapshot.go 同款):api 不 import internal/domain/protection
// (test-only 例外);域事实经 ExternalSurface 消费者小接口进入,视图是
// 本文件的投影类型(装配逐字段搬运;域 wire 标签逐字镜像)。
//
// 面内纪律(snapshot.go 同款):会话门 SessionCookieName+SessionResolver;
// JSON 严格解码;错误一律 errs 信封;CSRF 由装配层 CSRFMiddleware 包裹
// 本 mux;读写管道是本面私有副本(独立命名 external*,不与并行改动中
// 的既有文件共享非导出符号)。
//
// 角色门(naslo-t80,2026-10-07 裁决,architecture.md §8.1):登记簿
// 生命周期——登记(携 restic 密码,密封落账)、停止管理(摘登记行)、
// 重验证(携密封凭据真连外部引擎)——是备份基础设施管理,admin-only,过
// 注入的 Authorizer(certs.go 同款:构造期 nil 拒绝,会话门→角色门→形状
// 门)。读面提门(naslo-5exs,2026-10-29 审查轮 R2):登记列表/单条读回
// 同过 admin 门——ExternalRepoView.Location 直接上线仓库的 s3:/sftp:
// URI(含主机/桶/路径),是基础设施敏感事实,与登记同门(selftest 读面
// admin 门 dc4ee50 同判法)。浏览与恢复是用户数据面((principal, key)
// 账本绑定调用方),登录会话只是入口门(naslo-xdp3):数据授权按快照捕获
// 根归因 Storage 读授权——快照列表逐行过滤(无权行剔除,全不可读 = 诚实
// 空集),entries 与 restore preview/submit 逐快照 typed 拒绝(backup 面
// zcpo 恢复点读门同族:门先于域调用,surface 内不重复判定)。两道快照读
// 门与全部依赖同例构造期必填——缺席 = 构造期 nil 拒绝(naslo-ln7c),
// 不是请求期拒绝。

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// 传输面常量。
const (
	// MaxExternalRegisterBodyBytes 是登记请求体预算(小定形:engine +
	// location + restic/S3 credentials)。
	MaxExternalRegisterBodyBytes = 16 << 10
	// MaxExternalPlanBodyBytes 是 restore/preview 请求体预算(小定形:
	// target,无选集列表)。
	MaxExternalPlanBodyBytes = 16 << 10
)

// ExternalRepoIdentityView 是一台仓库验证读回的投影(域
// ExternalRepoIdentity 逐字段镜像)。
type ExternalRepoIdentityView struct {
	RepoID        string `json:"repoId"`
	FormatVersion int    `json:"formatVersion"`
	EngineSeries  string `json:"engineSeries"`
	EngineVersion string `json:"engineVersion"`
	SnapshotCount int    `json:"snapshotCount"`
}

// ExternalRepoView 是一条登记的公开投影。域内凭据引用不对外暴露;
// 词汇表刻意没有
// retention/schedule 字段:登记不是任务(登记≠接管)。
type ExternalRepoView struct {
	UID            string                   `json:"uid"`
	Engine         string                   `json:"engine"`
	Location       string                   `json:"location"`
	Observed       ExternalRepoIdentityView `json:"observed"`
	RegisteredAt   string                   `json:"registeredAt"`
	LastVerifiedAt string                   `json:"lastVerifiedAt"`
}

// ExternalSnapshotView 是仓库快照列表读回的一条(域 ExternalSnapshot
// 逐字段镜像;paths/tags/hostname/username 是外部仓库自己的记录)。
type ExternalSnapshotView struct {
	ID       string   `json:"id"`
	ShortID  string   `json:"shortId"`
	Time     string   `json:"time"`
	Paths    []string `json:"paths,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Hostname string   `json:"hostname,omitempty"`
	Username string   `json:"username,omitempty"`
}

// ExternalEntryView 是浏览投影的一项(域 ExternalEntry 逐字段镜像)。
// Path 是快照内绝对地址;Type 是节点词("file"/"dir" 是本面仅会呈现的
// 词——NAMES_CONTENTS_ONLY 在域钉死)。
type ExternalEntryView struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// ExternalEntriesView 是浏览应答:entries + skipped(本目录不投影的特
// 殊节点计数;不静默消失)。
type ExternalEntriesView struct {
	RepoUID    string              `json:"repoUid"`
	SnapshotID string              `json:"snapshotId"`
	Path       string              `json:"path"`
	Entries    []ExternalEntryView `json:"entries"`
	Skipped    int                 `json:"skipped"`
}

// ExternalCoverageItemView 是恢复覆盖清单一项的投影(域 ManifestItem
// 逐字段镜像,wire 标签逐字一致)。
type ExternalCoverageItemView struct {
	RelativePath string `json:"relativePath"`
	Type         string `json:"type"`
	Size         int64  `json:"size"`
}

// ExternalRestorePreviewView 是恢复前展示的投影(域
// ExternalRestorePreview 逐字段镜像)。Occupied 恒为拒绝理由:本面没有
// 覆盖确认词,提交撞占用 = typed RESTORE_CONFLICT。
type ExternalRestorePreviewView struct {
	RepoUID        string                     `json:"repoUid"`
	SnapshotID     string                     `json:"snapshotId"`
	SnapshotTime   string                     `json:"snapshotTime,omitempty"`
	Target         string                     `json:"target"`
	TargetRootID   string                     `json:"targetRootId"`
	TargetRel      string                     `json:"targetRel"`
	Coverage       []ExternalCoverageItemView `json:"coverage"`
	CoverageDigest string                     `json:"coverageDigest"`
	Occupied       []SnapshotScopeItemView    `json:"occupied"`
	ScopeDigest    string                     `json:"scopeDigest"`
	PlanKey        string                     `json:"planKey"`
}

// ExternalOperationView 是一条操作行的提交视图(装配从
// operation.Operation 逐字段搬运;恒 NORMAL/NOT_REQUIRED)。
type ExternalOperationView struct {
	UID          string          `json:"uid"`
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	State        string          `json:"state"`
	Danger       string          `json:"danger"`
	Confirm      string          `json:"confirm"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
}

// ExternalRestoreSubmitView 是恢复提交的 202 应答:Operation 是异步把
// 手(NORMAL 直进执行),Preview 是冻结决策的展示(与 preview 端点同一
// 推导,所见即所冻)。
type ExternalRestoreSubmitView struct {
	Operation ExternalOperationView      `json:"operation"`
	Preview   ExternalRestorePreviewView `json:"preview"`
}

// ExternalSurface 是外部仓库传输面的消费者侧小接口(装配在
// internal/domain/protection 之上实现;typed 拒绝逐字透传)。
//
// RegisterExternalRepo 的幂等绑定按 (principal, key) 保留在装配传输账本;
// SubmitExternalRestore 的绑定写入 operation 持久行,跨进程重放接回原
// 预览与 operation。两者同 key + 语义异请求均 typed
// IDEMPOTENCY_KEY_REUSED。verify/delete/preview 无键。
type ExternalSurface interface {
	// ListExternalRepos 登记列表(元数据投影)。
	ListExternalRepos(ctx context.Context) ([]ExternalRepoView, error)
	// RegisterExternalRepo 登记一台外部仓库(验证先行;幂等契约见上)。
	RegisterExternalRepo(ctx context.Context, principal, idempotencyKey, engine, location, password, s3AccessKeyID, s3SecretKey string) (ExternalRepoView, error)
	// GetExternalRepo 单条登记。
	GetExternalRepo(ctx context.Context, repoUID string) (ExternalRepoView, error)
	// DeleteExternalRepo 停止管理(只摘登记行)。
	DeleteExternalRepo(ctx context.Context, principal, repoUID string) error
	// VerifyExternalRepo 重验证(真引擎读回,观察事实刷新)。
	VerifyExternalRepo(ctx context.Context, principal, repoUID string) (ExternalRepoView, error)
	// ListExternalSnapshots 快照列表(引擎读回)。
	ListExternalSnapshots(ctx context.Context, repoUID string) ([]ExternalSnapshotView, error)
	// ReadExternalEntries 快照内目录清单(dir 空 = 顶层;skipped = 不投
	// 影节点计数)。
	ReadExternalEntries(ctx context.Context, repoUID, snapshotID, dir string) (ExternalEntriesView, error)
	// PreviewExternalRestore 恢复前展示(纯推导,目标零触碰)。
	PreviewExternalRestore(ctx context.Context, repoUID, snapshotID, targetRootID, targetRel string) (ExternalRestorePreviewView, error)
	// SubmitExternalRestore 提交恢复 Operation(NORMAL 直进;幂等契约见上)。
	SubmitExternalRestore(ctx context.Context, principal, idempotencyKey, repoUID, snapshotID, targetRootID, targetRel string) (ExternalRestoreSubmitView, error)
}

// ExternalRepoAuthorizer 是登记簿生命周期(登记/停止管理/重验证,以及
// 登记列表/单条读回)的管理授权门(naslo-t80 裁决:登记携 restic 密码
// 密封入账,登记簿是备份基础设施事实,admin-only;naslo-5exs 把列表/
// 单条读提进门——Location 直接上线仓库的 s3:/sftp: URI,与登记同敏感
// 级;浏览与恢复是用户数据面,保持会话门 + 逐快照捕获根读授权)。
// 装配接 RBAC 事实,返回 typed 拒绝逐字透传。nil 构造参数是装配错误
// ——没有角色门的外部仓库登记面不允许存在(fail-open 禁止,certs.go
// 同裁决)。
type ExternalRepoAuthorizer func(principal SessionPrincipal) error

// ExternalRestoreTargetAuthorizer 对恢复目标逐请求执行 files.write
// 判权和根路径可寻址性检查。preview 与 submit 共用此门。
type ExternalRestoreTargetAuthorizer func(ctx context.Context, principal string, target ExternalRestoreRequest) error

// ExternalSnapshotReadAuthorizer 是一个外接快照读侧的逐请求授权门
// (naslo-xdp3;backup 面 AuthorizePointRead 同族半环):装配把快照捕获根
// (引擎读回的 paths,仓库自己的记录)按绑定归因成 Storage 授权词形过
// files.read。entries、restore preview 与 restore submit 都过此门,typed
// 拒绝逐字透传。
type ExternalSnapshotReadAuthorizer func(ctx context.Context, principal, repoUID, snapshotID string) error

// ExternalSnapshotPathsReadAuthorizer 是一份快照捕获根集合的读授权门
// (浏览列表的逐行过滤,naslo-xdp3):判定材料是列表行已携带的引擎读回
// paths,不逐行重读引擎。拒绝是 typed PERMISSION_DENIED(或捕获根不可
// 归因的域码),行按「不可见」剔除。
type ExternalSnapshotPathsReadAuthorizer func(ctx context.Context, principal string, paths []string) error

// ExternalRepoDeps 是装配注入面。六个依赖字段全部必填(构造期
// fail-closed:会话、角色、恢复目标门与两道快照读门缺席时外部仓库面
// 不允许存在)。AuthorizeSnapshotRead 与 AuthorizeSnapshotPathsRead 是
// 快照读侧授权半环(naslo-xdp3 引入;naslo-ln7c 从请求期 typed INTERNAL
// 拒绝收口为构造期 nil 拒绝,与其余四字段同惯例)。
type ExternalRepoDeps struct {
	Surface                    ExternalSurface
	Sessions                   SessionResolver
	Authorize                  ExternalRepoAuthorizer
	AuthorizeRestoreTarget     ExternalRestoreTargetAuthorizer
	AuthorizeSnapshotRead      ExternalSnapshotReadAuthorizer
	AuthorizeSnapshotPathsRead ExternalSnapshotPathsReadAuthorizer
	Now                        func() time.Time // nil → time.Now
}

// ExternalRepoService 服务 /api/v1/protection/external 的外部仓库面。
type ExternalRepoService struct {
	surface                    ExternalSurface
	sessions                   SessionResolver
	authorize                  ExternalRepoAuthorizer
	authorizeRestoreTarget     ExternalRestoreTargetAuthorizer
	authorizeSnapshotRead      ExternalSnapshotReadAuthorizer
	authorizeSnapshotPathsRead ExternalSnapshotPathsReadAuthorizer
	now                        func() time.Time
}

// NewExternalRepoService 接线外部仓库产品面。
func NewExternalRepoService(deps ExternalRepoDeps) (*ExternalRepoService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require an authorizer")
	}
	if deps.AuthorizeRestoreTarget == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require a restore target authorizer")
	}
	if deps.AuthorizeSnapshotRead == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require a snapshot read authorizer")
	}
	if deps.AuthorizeSnapshotPathsRead == nil {
		return nil, errs.E(errs.CodeInternal, "api: external repos require a snapshot paths read authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &ExternalRepoService{
		surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize,
		authorizeRestoreTarget:     deps.AuthorizeRestoreTarget,
		authorizeSnapshotRead:      deps.AuthorizeSnapshotRead,
		authorizeSnapshotPathsRead: deps.AuthorizeSnapshotPathsRead,
		now:                        now,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *ExternalRepoService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "external repos")
	mux.Handle("GET /api/v1/protection/external/repos", g.admin(principalAdmin(s.authorize), s.handleListRepos))
	mux.Handle("POST /api/v1/protection/external/repos", g.admin(principalAdmin(s.authorize), s.handleRegisterRepo))
	mux.Handle("GET /api/v1/protection/external/repos/{repoUid}", g.admin(principalAdmin(s.authorize), s.handleGetRepo))
	mux.Handle("DELETE /api/v1/protection/external/repos/{repoUid}", g.admin(principalAdmin(s.authorize), s.handleDeleteRepo))
	mux.Handle("POST /api/v1/protection/external/repos/{repoUid}/verify", g.admin(principalAdmin(s.authorize), s.handleVerifyRepo))
	mux.Handle("GET /api/v1/protection/external/repos/{repoUid}/snapshots", g.session(s.handleListSnapshots))
	mux.Handle("GET /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/entries", g.session(s.handleReadEntries))
	mux.Handle("POST /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore/preview", g.session(s.handlePreviewRestore))
	mux.Handle("POST /api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore", g.session(s.handleSubmitRestore))
	return mux
}

// requireExternalIdempotencyKey 是提交端点的键形状门(必填 428、预算
// 422;独立实现不共享非导出符号)。
func requireExternalIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "external repos", errs.E(errs.CodePreconditionRequired,
			"external repos: submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return "", false
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "external repos", errs.E(errs.CodeSchemaInvalid,
			"external repos: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return "", false
	}
	return key, true
}

type externalRepoListResponse struct {
	Repos []ExternalRepoView `json:"repos"`
}

// handleListRepos 登记列表:空集是 [] 不是 null。admin 门在路由层
// (naslo-5exs:ExternalRepoView.Location 直接上线仓库地址,与登记同门)。
func (s *ExternalRepoService) handleListRepos(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	rows, err := s.surface.ListExternalRepos(r.Context())
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	if rows == nil {
		rows = []ExternalRepoView{}
	}
	writeJSON(w, http.StatusOK, externalRepoListResponse{Repos: rows})
}

// ExternalRegisterRequest 是登记请求体:restic 密码与可选 S3 凭据只在
// 此刻穿越一次(域先真验证再密封落账;响应与日志零出现)。S3 凭据仅
// 在 location 为 s3: URI 时接受。
type ExternalRegisterRequest struct {
	Engine        string `json:"engine"`
	Location      string `json:"location"`
	Password      string `json:"password"`
	S3AccessKeyID string `json:"s3AccessKeyID,omitempty"`
	S3SecretKey   string `json:"s3SecretAccessKey,omitempty"`
}

// handleRegisterRepo 登记(201)。顺序即语义:管理角色门(naslo-t80)→
// 幂等键形状 → 请求严格解码 → 域登记(验证先行,密封引用落账)。
func (s *ExternalRepoService) handleRegisterRepo(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireExternalIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in ExternalRegisterRequest
	if !decodeJSON(w, r, "external repos", &in, MaxExternalRegisterBodyBytes) {
		return
	}
	view, err := s.surface.RegisterExternalRepo(r.Context(), principal.UID, key, in.Engine, in.Location, in.Password, in.S3AccessKeyID, in.S3SecretKey)
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

type externalDeleteResponse struct {
	UID     string `json:"uid"`
	Removed bool   `json:"removed"`
}

// handleDeleteRepo 停止管理(只摘登记行;仓库本体永不触碰)。登记簿
// 生命周期管理角色门(naslo-t80)。
func (s *ExternalRepoService) handleDeleteRepo(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	uid := r.PathValue("repoUid")
	if err := s.surface.DeleteExternalRepo(r.Context(), principal.UID, uid); err != nil {
		writeError(w, "external repos", err)
		return
	}
	writeJSON(w, http.StatusOK, externalDeleteResponse{UID: uid, Removed: true})
}

// handleGetRepo 单条登记(写后必观察的客户端读面)。admin 门在路由层
// (naslo-5exs:与列表同敏感级——单条同样携带 Location)。
func (s *ExternalRepoService) handleGetRepo(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.GetExternalRepo(r.Context(), r.PathValue("repoUid"))
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleVerifyRepo 重验证(观察动作天然幂等,无键)。登记簿生命周期
// 管理角色门(naslo-t80:重验证携密封凭据真连外部引擎)。
func (s *ExternalRepoService) handleVerifyRepo(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.VerifyExternalRepo(r.Context(), principal.UID, r.PathValue("repoUid"))
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type externalSnapshotListResponse struct {
	RepoUID   string                 `json:"repoUid"`
	Snapshots []ExternalSnapshotView `json:"snapshots"`
}

// handleListSnapshots 快照列表(引擎读回;禁用态 = typed 409 逐字透传)。
// 顺序即语义(naslo-xdp3):会话门 → 引擎读回 → 逐行过滤(行读授权门
// 构造期必填,naslo-ln7c)。判定材料是每行携带的捕获根(仓库自己的
// 记录):无权行整行剔除(快照 id/paths/时间零泄露),PERMISSION_DENIED
// 与 NOT_FOUND 都按「不可见」处理,门的其他 typed 错误如实上抛(证据
// 通道失效不是过滤理由,也不是放行理由);全不可读是 200 + [](诚实
// 空集,不是 403——列表是读面投影,没有单一寻址;backup 任务列表同
// 姿势)。
func (s *ExternalRepoService) handleListSnapshots(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	repoUID := r.PathValue("repoUid")
	snaps, err := s.surface.ListExternalSnapshots(r.Context(), repoUID)
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	visible := make([]ExternalSnapshotView, 0, len(snaps))
	for _, sn := range snaps {
		if err := s.authorizeSnapshotPathsRead(r.Context(), principal.UID, sn.Paths); err != nil {
			if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
				continue
			}
			writeError(w, "external repos", err)
			return
		}
		visible = append(visible, sn)
	}
	writeJSON(w, http.StatusOK, externalSnapshotListResponse{RepoUID: repoUID, Snapshots: visible})
}

// handleReadEntries 只读浏览:目录清单/单节点。path 缺席 = 顶层(空串
// 逐字转发,寻址语法单点在域)。纯读,无请求体。逐快照读授权门
// (naslo-xdp3,构造期必填)先于域:捕获根无读授权 = typed 拒绝,域面
// 零接触;门的寻址(principal, repoUID, snapshotID)逐字交给装配(在册
// 重读与捕获根解析在装配,backup 恢复点读门同形状)。
func (s *ExternalRepoService) handleReadEntries(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	dir := r.URL.Query().Get("path")
	if err := s.authorizeSnapshotRead(r.Context(), principal.UID,
		r.PathValue("repoUid"), r.PathValue("snapshotId")); err != nil {
		writeError(w, "external repos", err)
		return
	}
	view, err := s.surface.ReadExternalEntries(r.Context(),
		r.PathValue("repoUid"), r.PathValue("snapshotId"), dir)
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	if view.Entries == nil {
		view.Entries = []ExternalEntryView{}
	}
	writeJSON(w, http.StatusOK, view)
}

// ExternalRestoreRequest 是 preview/restore 共用的请求体:目标由 Storage
// root 身份与其下相对路径组成。
// ——本面没有 overwrite 词(登记≠接管:外部仓库恢复只有非破坏复制)。
type ExternalRestoreRequest struct {
	TargetRootID string `json:"targetRootId"`
	TargetRel    string `json:"targetRel"`
}

// handlePreviewRestore 恢复前展示。无幂等键:纯推导,不建操作、目标
// 零触碰。顺序即语义(naslo-xdp3):会话门 → 体严格解码 → 快照来源读
// 授权门 → 目标空间写授权门 → 域(backup 面 preview 同序:源内容读在
// 目标写之前)。
func (s *ExternalRepoService) handlePreviewRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in ExternalRestoreRequest
	if !decodeJSON(w, r, "external repos", &in, MaxExternalPlanBodyBytes) {
		return
	}
	if err := s.authorizeSnapshotRead(r.Context(), principal.UID,
		r.PathValue("repoUid"), r.PathValue("snapshotId")); err != nil {
		writeError(w, "external repos", err)
		return
	}
	if err := s.authorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "external repos", err)
		return
	}
	preview, err := s.surface.PreviewExternalRestore(r.Context(),
		r.PathValue("repoUid"), r.PathValue("snapshotId"), in.TargetRootID, in.TargetRel)
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	writeJSON(w, http.StatusOK, normalizeExternalPreview(preview))
}

// handleSubmitRestore 提交恢复 Operation。顺序即语义:会话门 → 幂等键
// 形状 → 计划严格解码 → 快照来源读授权门(naslo-xdp3)→ 目标空间写授
// 权门 → 域提交。202 + 操作视图(恒 NORMAL/NOT_REQUIRED)
// + 冻结计划展示(所见即所冻)。
func (s *ExternalRepoService) handleSubmitRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireExternalIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in ExternalRestoreRequest
	if !decodeJSON(w, r, "external repos", &in, MaxExternalPlanBodyBytes) {
		return
	}
	if err := s.authorizeSnapshotRead(r.Context(), principal.UID,
		r.PathValue("repoUid"), r.PathValue("snapshotId")); err != nil {
		writeError(w, "external repos", err)
		return
	}
	if err := s.authorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "external repos", err)
		return
	}
	view, err := s.surface.SubmitExternalRestore(r.Context(), principal.UID, key,
		r.PathValue("repoUid"), r.PathValue("snapshotId"), in.TargetRootID, in.TargetRel)
	if err != nil {
		writeError(w, "external repos", err)
		return
	}
	view.Preview = normalizeExternalPreview(view.Preview)
	writeJSON(w, http.StatusAccepted, view)
}

// normalizeExternalPreview 把空覆盖/占用集正规化为 [](展示列表,空集
// 是 [] 不是 null——域投影零改字的边界内正规化)。
func normalizeExternalPreview(v ExternalRestorePreviewView) ExternalRestorePreviewView {
	if v.Coverage == nil {
		v.Coverage = []ExternalCoverageItemView{}
	}
	if v.Occupied == nil {
		v.Occupied = []SnapshotScopeItemView{}
	}
	return v
}
