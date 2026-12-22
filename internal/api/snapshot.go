package api

// snapshot.go — Snapshot 统一产品面 HTTP 传输(naslo-dpt.1,
// architecture.md §8.1「Snapshot 是 Storage Space 可选能力,使用后端原
// 生历史,恢复采用非破坏性的历史读取/复制,涉及覆盖时明确确认,不默
// 默丢弃较新历史」、02-requirements §13)。域语义的全部裁决在
// internal/domain/protection(snapshot.go/snapshot_service.go/
// snapshot_restore.go):能力探测、禁用态词汇、创建读回、覆盖守卫、
// 安全快照。本面只是这些域面的传输投影,不复制任何语义。
//
// 端点(读域签名后定,裁决依据随端点):
//
//	GET /api/v1/protection/snapshots/capabilities
//	    全空间的快照能力裁决(禁用态呈现面)。不支持 = supported=false
//	    + reason 逐字(200 的寻常答案,不是错误——禁用态是如实呈现,与
//	    verify/latest 的"从未验证"同姿势);探测机制失败 typed 透传。
//	GET /api/v1/protection/spaces/{spaceUid}/snapshots
//	    一个空间的原生快照历史(引擎读回)。无快照能力 = typed
//	    SNAPSHOT_UNSUPPORTED 409 逐字透传——禁用态不伪造列表。
//	POST /api/v1/protection/spaces/{spaceUid}/snapshots
//	    创建快照(域同步原子动词)→ 201。必带 Idempotency-Key(缺席
//	    428、预算 422):创建没有天然幂等键,重放绑定在 (principal, key)
//	    传输账本(装配契约同 restore 提交:同 key 语义同请求 → 重放已录
//	    条目,绝不二次创建;异请求 → 409 IDEMPOTENCY_KEY_REUSED)。账本
//	    是进程生命周期:服务重启后同 key 重放按新请求处理(持久化边界
//	    见 SnapshotSurface 契约,naslo-kmys)。
//	GET /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/entries?path=
//	    非破坏性历史读取(目录清单/单节点)。path 缺席 = 快照根;语法
//	    校验单点在域(typed 422 逐字透传)。纯读,无请求体。
//	GET /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/file?path=
//	    非破坏性历史读取(文件内容,octet-stream,Content-Length = 引擎
//	    报告字节数)。超过 MaxSnapshotFileReadBytes → 413 + 指向复制恢复
//	    (传输面预算,历史预览用途;整文件恢复走 restore)。
//	POST /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore/preview
//	    恢复前展示(§8.1 来源/目标/覆盖范围;occupied 在普通恢复 = 冲突
//	    集合,在覆盖恢复 = 将被替换的确认范围逐条上屏)。域
//	    PreviewSnapshotRestore 与提交共用同一受理推导,不建操作、目标
//	    零触碰(lstat 之外)。请求体 {target, overwrite};纯推导无账本
//	    事实 → 不收幂等键。
//	POST /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore
//	    提交恢复 Operation → 202。请求体同 preview。overwrite=false 以
//	    NORMAL 提交(只创建,冲突在门口 typed RESTORE_CONFLICT 拒绝);
//	    overwrite=true 以 DANGEROUS 提交(queued/PENDING,确认前绝不派
//	    发——覆盖确认是破坏性动词守卫,守卫自足在域)。应答携带操作视
//	    图 + 冻结计划展示(所见即所冻,RestoreSubmitView 同形状)。
//	POST /api/v1/protection/snapshots/restores/{opUid}/confirm
//	    覆盖恢复确认(CAS 确认事实与派发同一变更,同步 200;重放确认同
//	    答,operation uid 本身就是幂等把手——trash purge confirm 同款,
//	    无请求体无幂等键)。确认绑定提交者:principal 逐字转发,域拒绝
//	    非提交者的确认,装配在确认前重过目标授权门(naslo-3ytn)。
//
// 覆盖确认裁决:确认的授权对象是冻结的占用集(preview.occupied,路径+
// 现存字节大小,scopeDigest 锚进 params);执行前域重扫,digest 漂移 =
// typed OBSERVATION_STALE(绝不放宽也绝不静默收窄);第一次目标写入前
// 域强制建成安全快照(失败/不可证明 → 拒绝/封存,零写入)——「不默
// 默丢弃较新历史」是前置条件,不只是确认披露。与 storage destructive
// gate(naslo-d3z.1,守设备盘)的精神同源(冻结-重验)、机制各自自足;
// 联动点只在 operation 框架的 DANGEROUS 占用可见性,无跨域耦合。
//
// typed 透传:SNAPSHOT_UNSUPPORTED(409 Blocked,禁用态动词拒绝)、
// NOT_FOUND(未知快照,404)、RESTORE_CONFLICT(409 Replan)、
// OBSERVATION_STALE(409)、SCHEMA_INVALID(422)、
// OPERATION_UNCERTAIN(创建结局不可证明)都是域码,信封逐字透传。
//
// 依赖方向(backup.go 同款):api 不 import internal/domain/protection
// (test-only 例外);域事实经 SnapshotSurface 消费者小接口进入,视图
// 是本文件的投影类型(装配逐字段搬运;域 wire 标签逐字镜像)。typed
// 拒绝逐字透传。
//
// 面内纪律(backup.go 同款):会话门 SessionCookieName+SessionResolver;
// JSON 严格解码;错误一律 errs 信封;CSRF 由装配层 CSRFMiddleware 包裹
// 本 mux;读写管道是本面私有副本(独立命名 snapshot*,不与并行改动中
// 的既有文件共享非导出符号)。
//
// 逐请求授权门(naslo-3ytn,backup.go BackupAuthorizer 同族):快照历史
// 读取逐路径过读门、恢复目标过写门、创建过空间写门、列表与能力呈现过
// 空间读门(naslo-zkuv:§6.2「所有操作由后端按当前 Storage 有效授权校
// 验,不能只依赖前端隐藏」)、确认绑定提交者(SnapshotAuthorizer),判
// 定链在装配以 files 词汇的既有链闭合,门先于域调用;授权面不放假门:
// authorizer 缺席即构造拒绝(fail-closed)。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// 传输面常量。
const (
	// MaxSnapshotPlanBodyBytes 是 restore/preview 请求体预算(小定形:
	// target + overwrite,无选集列表)。
	MaxSnapshotPlanBodyBytes = 16 << 10
	// MaxSnapshotFileReadBytes 是历史文件读取的传输预算(历史预览用途;
	// 整文件恢复走 restore)。引擎报告超出 = 413 + 指向复制恢复。
	MaxSnapshotFileReadBytes = 8 << 20
)

// SnapshotCapabilityView 是一个空间的快照能力裁决投影。Supported=false
// 时 Reason 逐字携带禁用词(域词汇 SNAPSHOT_ENGINE_NOT_WIRED /
// BACKEND_NO_SNAPSHOT_SUPPORT)——缺 reason 的禁用态是伪造的诚实。
type SnapshotCapabilityView struct {
	SpaceUID  string `json:"spaceUid"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

// SnapshotEntryView 是一条原生快照的投影(域 SnapshotEntry 逐字段镜像)。
// CreatedAt 是引擎报告的创建时刻,后端不报告时省略(事实缺席省略)。
type SnapshotEntryView struct {
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// SnapshotNodeView 是快照覆盖清单里一项的投影(域 ManifestItem 逐字段
// 镜像,wire 标签逐字一致)。Type 是节点词("file"/"dir" 是本面仅会呈
// 现的词——NAMES_CONTENTS_ONLY 在域受理钉死)。
type SnapshotNodeView struct {
	RelativePath string `json:"relativePath"`
	Type         string `json:"type"`
	Size         int64  `json:"size"`
}

// SnapshotScopeItemView 是占用集一项的对外投影:普通恢复 = 冲突条目;
// 覆盖恢复 = 确认范围(将被替换的较新内容,路径 + 现存字节大小)。域条目
// 另携带内容 sha256(naslo-cngfk 的发布围栏锚)——它是围栏事实,不逐条
// 上屏:内容级冻结已经折进 scopeDigest,确认与 planKey 覆盖的是同一个
// 决策整体。
type SnapshotScopeItemView struct {
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
}

// SnapshotRestorePreviewView 是恢复前展示的投影(域 SnapshotRestorePreview
// 逐字段镜像,wire 标签逐字一致)。Occupied 的语义随 Overwrite:普通恢
// 复 = 冲突集合(提交会被 typed RESTORE_CONFLICT 拒绝);覆盖恢复 = 确
// 认范围(确认即冻结,digest 锚进 params,执行前重验)。
type SnapshotRestorePreviewView struct {
	SpaceUID          string                  `json:"spaceUid"`
	SnapshotName      string                  `json:"snapshotName"`
	SnapshotCreatedAt string                  `json:"snapshotCreatedAt,omitempty"`
	Target            string                  `json:"target"`
	Overwrite         bool                    `json:"overwrite"`
	Coverage          []SnapshotNodeView      `json:"coverage"`
	CoverageDigest    string                  `json:"coverageDigest"`
	Occupied          []SnapshotScopeItemView `json:"occupied"`
	ScopeDigest       string                  `json:"scopeDigest"`
	PlanKey           string                  `json:"planKey"`
}

// SnapshotOperationView 是一条操作行的提交/确认视图(BackupOperationView
// 同形状,装配从 operation.Operation 逐字段搬运)。overwrite=true 的提
// 交 DANGER=DANGEROUS、CONFIRM=PENDING(queued 停留,确认前绝不派发);
// 普通恢复 NORMAL/NOT_REQUIRED 直进执行。
type SnapshotOperationView struct {
	UID          string          `json:"uid"`
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	State        string          `json:"state"`
	Danger       string          `json:"danger"`
	Confirm      string          `json:"confirm"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
}

// SnapshotRestoreSubmitView 是恢复提交的 202 应答:Operation 是异步把手
// (覆盖恢复需再经 confirm 端点),Preview 是冻结决策的展示(与
// preview 端点同一推导,所见即所冻)。
type SnapshotRestoreSubmitView struct {
	Operation SnapshotOperationView      `json:"operation"`
	Preview   SnapshotRestorePreviewView `json:"preview"`
}

// SnapshotCreateView 是创建快照 201 应答的投影(域读回的 entry 逐字段
// 镜像;安静回执在端口契约里就不算数,名字必然在场)。
type SnapshotCreateView struct {
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// SnapshotAuthorizer 是 snapshot 面的逐请求授权门族(naslo-3ytn;backup.go
// BackupAuthorizer 的同族半环,判定链在装配以 files 词汇的既有链闭合,
// 不旁路):快照历史读是跨用户数据内容读(§6.3「查询……下载均按当前
// 权限检查」),恢复目标是写操作且携带覆盖能力,快照创建是空间上的保护
// 写动词(naslo-zkuv:冻结当下内容并占用后端引擎)。拒绝是 typed
// PERMISSION_DENIED(或寻址事实缺席的域码),本面逐字透传。
type SnapshotAuthorizer interface {
	// AuthorizeSnapshotCreate 一个空间的快照创建写授权(naslo-zkuv:创建
	// 是空间上的保护写动词——§8.1 快照能力使用;不寻址根内路径)。
	AuthorizeSnapshotCreate(ctx context.Context, principal, spaceUID string) error
	// AuthorizeSnapshotRead 一个空间的快照历史源读授权(历史列表、
	// preview/submit 的覆盖清单推导、能力呈现面的逐行投影——列表与
	// capabilities 是同源同权的空间读,naslo-zkuv;空间挂载根上的读)。
	AuthorizeSnapshotRead(ctx context.Context, principal, spaceUID string) error
	// AuthorizeSnapshotPathRead 快照内逐路径读授权(entries/file 的历史
	// 读取;rel 为空间内相对路径,空 = 快照根)。
	AuthorizeSnapshotPathRead(ctx context.Context, principal, spaceUID, snapshotName, rel string) error
	// AuthorizeRestoreTarget 恢复目标位置的逐请求授权门(显式目标;
	// preview/submit/confirm 的目标位同过一门)。
	AuthorizeRestoreTarget(ctx context.Context, principal string, plan SnapshotRestorePlan) error
}

// SnapshotSurface 是 snapshot 传输面的消费者侧小接口(装配在
// internal/domain/protection 之上实现;typed 拒绝逐字透传)。
//
// CreateSnapshot/SubmitSnapshotRestore 的幂等账本契约(装配实现必须满
// 足;backup.go 文件头同款):绑定在 (principal, key) 传输账本——首次
// 调域提交并记结局;同 key + 语义同请求重放已录结局(创建绝不二次执
// 行);同 key + 语义异请求 typed IDEMPOTENCY_KEY_REUSED。confirm 无键:
// operation uid 本身就是幂等把手(store CAS 重放同答);confirm 绑定
// 提交 principal——principal 逐字转发进装配/域(naslo-3ytn:确认者必须
// 是提交者,装配在确认前重过目标授权门)。
//
// 持久化边界(naslo-kmys):传输账本是进程生命周期,不跨服务重启——
// 域侧恢复提交的幂等键不落持久(每次提交都是新 operation,lrj.3 裁决),
// 重启后同 key 重放按新请求走完整首次腿。重启窗口的实际后果边界:
// plain restore 的二次提交在目标已被占住时由受理门 RESTORE_CONFLICT
// 自限;overwrite 的二次提交在前一个操作未终结时撞 operation 占用
// 围栏 typed OPERATION_IN_PROGRESS,终结后是新的 DANGEROUS/PENDING 行,
// 不自动派发;快照创建可能二次执行。真持久幂等是独立票,不在本契约内。
type SnapshotSurface interface {
	// SnapshotCapabilities 全空间能力裁决(禁用态呈现面)。
	SnapshotCapabilities(ctx context.Context) ([]SnapshotCapabilityView, error)
	// ListSnapshots 一个空间的原生快照历史(引擎读回)。
	ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntryView, error)
	// CreateSnapshot 创建快照(域同步原子动词;幂等契约见上)。
	CreateSnapshot(ctx context.Context, principal, spaceUID, idempotencyKey string) (SnapshotCreateView, error)
	// ReadSnapshotEntries 非破坏性历史读取(目录清单/单节点;rel 空 =
	// 根;语法校验单点在域)。
	ReadSnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]SnapshotNodeView, error)
	// OpenSnapshotFile 非破坏性历史读取(文件内容句柄 + 引擎报告字节
	// 数;句柄由本面关闭)。
	OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error)
	// PreviewSnapshotRestore 恢复前展示(域 PreviewSnapshotRestore;纯推
	// 导,目标零触碰)。计划整体转发:目标绝对化在装配。
	PreviewSnapshotRestore(ctx context.Context, spaceUID, snapshotName string, plan SnapshotRestorePlan) (SnapshotRestorePreviewView, error)
	// SubmitSnapshotRestore 提交恢复 Operation(域 SubmitSnapshotRestore;
	// NORMAL 直进 / DANGEROUS 停 queued 等确认;幂等契约见上)。
	SubmitSnapshotRestore(ctx context.Context, principal, spaceUID, snapshotName, idempotencyKey string, plan SnapshotRestorePlan) (SnapshotRestoreSubmitView, error)
	// ConfirmSnapshotRestore 覆盖恢复确认(principal 逐字转发:域绑定
	// 提交者,装配重过目标授权门;重放安全)。
	ConfirmSnapshotRestore(ctx context.Context, principal, opUID string) (SnapshotOperationView, error)
}

// SnapshotDeps 是装配注入面。Surface、Sessions 与 Authorizer 必填(构造
// 期 fail-closed:没有会话门,或没有快照创建/读/恢复目标授权门的快照面
// 不允许存在——backup.go 构造纪律同款)。
type SnapshotDeps struct {
	Surface    SnapshotSurface
	Sessions   SessionResolver
	Authorizer SnapshotAuthorizer
	Now        func() time.Time // nil → time.Now
}

// SnapshotService 服务 /api/v1/protection 的快照面。
type SnapshotService struct {
	surface   SnapshotSurface
	sessions  SessionResolver
	authorize SnapshotAuthorizer
	now       func() time.Time
}

// NewSnapshotService 接线快照产品面。
func NewSnapshotService(deps SnapshotDeps) (*SnapshotService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: snapshot requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: snapshot requires a session resolver")
	}
	if deps.Authorizer == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: snapshot requires a snapshot read and restore target authorizer (读与写位置无授权门的面不允许存在)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SnapshotService{surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorizer, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *SnapshotService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "snapshot")
	mux.Handle("GET /api/v1/protection/snapshots/capabilities", g.session(s.handleCapabilities))
	mux.Handle("GET /api/v1/protection/spaces/{spaceUid}/snapshots", g.session(s.handleListSnapshots))
	mux.Handle("POST /api/v1/protection/spaces/{spaceUid}/snapshots", g.session(s.handleCreateSnapshot))
	mux.Handle("GET /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/entries", g.session(s.handleReadEntries))
	mux.Handle("GET /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/file", g.session(s.handleReadFile))
	mux.Handle("POST /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore/preview", g.session(s.handlePreviewRestore))
	mux.Handle("POST /api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore", g.session(s.handleSubmitRestore))
	mux.Handle("POST /api/v1/protection/snapshots/restores/{opUid}/confirm", g.session(s.handleConfirmRestore))
	return mux
}

// requireSnapshotIdempotencyKey 是提交端点的键形状门(必填 428、预算
// 422;独立实现不共享非导出符号)。
func requireSnapshotIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "snapshot", errs.E(errs.CodePreconditionRequired,
			"snapshot: submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return "", false
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "snapshot", errs.E(errs.CodeSchemaInvalid,
			"snapshot: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return "", false
	}
	return key, true
}

type snapshotCapabilitiesResponse struct {
	Capabilities []SnapshotCapabilityView `json:"capabilities"`
}

// handleCapabilities 全空间能力裁决(禁用态呈现面):禁用是 200 的寻常
// 答案 + reason 逐字;空集是 [] 不是 null。逐主体投影(naslo-zkuv,backup
// 任务列表同姿势):域全列 → 逐行空间读门——未覆盖行整行剔除(空间
// UID/支持状态零泄露);拒绝(PERMISSION_DENIED)与行已消失(NOT_FOUND,
// 全列与门读回之间的并发消失)都按「不可见」处理,门的其他 typed 错误
// 如实上抛(证据通道失效不是过滤理由,也不是放行理由);全不可见是
// 200 + [](诚实空答——capabilities 没有单一寻址,403 是寻址读的答案)。
func (s *SnapshotService) handleCapabilities(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	caps, err := s.surface.SnapshotCapabilities(r.Context())
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	visible := make([]SnapshotCapabilityView, 0, len(caps))
	for _, c := range caps {
		if err := s.authorize.AuthorizeSnapshotRead(r.Context(), principal.UID, c.SpaceUID); err != nil {
			if errs.Is(err, errs.CodePermissionDenied) || errs.Is(err, errs.CodeNotFound) {
				continue
			}
			writeError(w, "snapshot", err)
			return
		}
		visible = append(visible, c)
	}
	writeJSON(w, http.StatusOK, snapshotCapabilitiesResponse{Capabilities: visible})
}

type snapshotListResponse struct {
	SpaceUID  string              `json:"spaceUid"`
	Snapshots []SnapshotEntryView `json:"snapshots"`
}

// handleListSnapshots 一个空间的原生快照历史。顺序即语义:会话门 → 空间
// 历史读门(naslo-zkuv:历史枚举是跨用户数据内容读,快照名/时间零泄露,
// 空间寻址逐字交给判定链)→ 域。禁用态 = typed 409 逐字透传(不伪造空
// 列表);未授权 = typed 403,域零接触;历史为空是诚实空集 []。
func (s *SnapshotService) handleListSnapshots(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	spaceUID := r.PathValue("spaceUid")
	if err := s.authorize.AuthorizeSnapshotRead(r.Context(), principal.UID, spaceUID); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	entries, err := s.surface.ListSnapshots(r.Context(), spaceUID)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	if entries == nil {
		entries = []SnapshotEntryView{}
	}
	writeJSON(w, http.StatusOK, snapshotListResponse{SpaceUID: spaceUID, Snapshots: entries})
}

// handleCreateSnapshot 创建快照(201)。顺序即语义:会话门 → 幂等键形
// 状(必填 428、预算 422)→ 空间创建写门(naslo-zkuv:创建是空间上的保
// 护写动词,先于域提交)→ 域提交(传输账本绑定在装配,重放已录条目,
// 绝不二次创建;账本是进程生命周期,重启后同 key 是新请求——
// SnapshotSurface 契约的持久化边界,naslo-kmys)。未授权 = typed 403,
// 域零接触。
func (s *SnapshotService) handleCreateSnapshot(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireSnapshotIdempotencyKey(w, r)
	if !ok {
		return
	}
	spaceUID := r.PathValue("spaceUid")
	if err := s.authorize.AuthorizeSnapshotCreate(r.Context(), principal.UID, spaceUID); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	view, err := s.surface.CreateSnapshot(r.Context(), principal.UID, spaceUID, key)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

// handleReadEntries 非破坏性历史读取(目录清单/单节点)。path 缺席 =
// 快照根(空串逐字转发,语法校验单点在域)。顺序即语义:会话门 → 逐路
// 径读授权门(naslo-3ytn:跨用户的历史读取按当前权限检查)→ 域。纯读,
// 无请求体。
func (s *SnapshotService) handleReadEntries(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	spaceUID, snapshotName, rel := r.PathValue("spaceUid"), r.PathValue("snapshotName"), r.URL.Query().Get("path")
	if err := s.authorize.AuthorizeSnapshotPathRead(r.Context(), principal.UID, spaceUID, snapshotName, rel); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	nodes, err := s.surface.ReadSnapshotEntries(r.Context(), spaceUID, snapshotName, rel)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	if nodes == nil {
		nodes = []SnapshotNodeView{}
	}
	// 私密历史清单与文件字节不经中间层缓存(files_archive 下载面同款
	// 政策,naslo-s1wgb)。
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, snapshotEntriesResponse{
		SpaceUID: spaceUID, SnapshotName: snapshotName,
		Path: rel, Entries: nodes,
	})
}

type snapshotEntriesResponse struct {
	SpaceUID     string             `json:"spaceUid"`
	SnapshotName string             `json:"snapshotName"`
	Path         string             `json:"path"`
	Entries      []SnapshotNodeView `json:"entries"`
}

// handleReadFile 非破坏性历史读取(文件内容):逐路径读授权门(同
// entries)→ 预算门(引擎报告超出 = 413 + 指向复制恢复)→ octet-stream,
// Content-Length = 引擎报告字节数。句柄任何分支都关闭。
func (s *SnapshotService) handleReadFile(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	spaceUID, snapshotName, rel := r.PathValue("spaceUid"), r.PathValue("snapshotName"), r.URL.Query().Get("path")
	if err := s.authorize.AuthorizeSnapshotPathRead(r.Context(), principal.UID, spaceUID, snapshotName, rel); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	rc, size, err := s.surface.OpenSnapshotFile(r.Context(), spaceUID, snapshotName, rel)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	defer rc.Close()
	if size > MaxSnapshotFileReadBytes {
		writeError(w, "snapshot", errs.E(errs.CodePayloadTooLarge,
			"snapshot file exceeds the history-read budget; use copy-restore for whole files",
			"size", strconv.FormatInt(size, 10),
			"limitBytes", strconv.Itoa(MaxSnapshotFileReadBytes)))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

// SnapshotRestorePlan 是 preview/restore 共用的请求体(overwrite=false =
// 非破坏性复制恢复;true = 覆盖恢复,DANGEROUS 停 queued 等确认)。恢复目
// 标寻址(naslo-oivm.3):(TargetRootID=spc-*, TargetRel) 过
// EffectiveStorageRW,目标绝对化在装配。
type SnapshotRestorePlan struct {
	TargetRootID string `json:"targetRootId"`
	TargetRel    string `json:"targetRel"`
	Overwrite    bool   `json:"overwrite,omitempty"`
}

// handlePreviewRestore 恢复前展示。顺序即语义:会话门 → 体 → 快照源读
// 授权门(覆盖清单是他人的文件名事实)→ 目标位置授权门(occupied 是目
// 标侧的现存内容披露)→ 域。无幂等键:纯推导,不建操作、目标零触碰。
func (s *SnapshotService) handlePreviewRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in SnapshotRestorePlan
	if !decodeJSON(w, r, "snapshot", &in, MaxSnapshotPlanBodyBytes) {
		return
	}
	spaceUID := r.PathValue("spaceUid")
	if err := s.authorize.AuthorizeSnapshotRead(r.Context(), principal.UID, spaceUID); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	preview, err := s.surface.PreviewSnapshotRestore(r.Context(),
		spaceUID, r.PathValue("snapshotName"), in)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	writeJSON(w, http.StatusOK, normalizeSnapshotPreview(preview))
}

// handleSubmitRestore 提交恢复 Operation。顺序即语义:会话门 → 幂等键
// 形状 → 计划严格解码 → 快照源读授权门 → 目标位置授权门 → 域提交。
// 202 + 操作视图 + 冻结计划展示;覆盖恢复的 Operation 停 queued/PENDING,
// 确认走 confirm 端点。
func (s *SnapshotService) handleSubmitRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireSnapshotIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in SnapshotRestorePlan
	if !decodeJSON(w, r, "snapshot", &in, MaxSnapshotPlanBodyBytes) {
		return
	}
	spaceUID := r.PathValue("spaceUid")
	if err := s.authorize.AuthorizeSnapshotRead(r.Context(), principal.UID, spaceUID); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "snapshot", err)
		return
	}
	view, err := s.surface.SubmitSnapshotRestore(r.Context(), principal.UID,
		spaceUID, r.PathValue("snapshotName"), key, in)
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	view.Preview = normalizeSnapshotPreview(view.Preview)
	writeJSON(w, http.StatusAccepted, view)
}

// handleConfirmRestore 覆盖恢复确认:principal 逐字转发(域绑定提交者,
// 装配在确认前重过目标授权门——naslo-3ytn:确认者与提交者无绑定、确认
// 不授权目标是本票关闭的两个洞)。确认 CAS 与派发是同一变更,同步落库
// 答 200;执行由 runner 异步认领。无幂等键:operation uid 本身就是幂等
// 把手(重放确认同答)。
func (s *SnapshotService) handleConfirmRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ConfirmSnapshotRestore(r.Context(), principal.UID, r.PathValue("opUid"))
	if err != nil {
		writeError(w, "snapshot", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// normalizeSnapshotPreview 把空覆盖/占用集正规化为 [](展示列表,空集是
// [] 不是 null——域投影零改字的边界内正规化)。
func normalizeSnapshotPreview(v SnapshotRestorePreviewView) SnapshotRestorePreviewView {
	if v.Coverage == nil {
		v.Coverage = []SnapshotNodeView{}
	}
	if v.Occupied == nil {
		v.Occupied = []SnapshotScopeItemView{}
	}
	return v
}
