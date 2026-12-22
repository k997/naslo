package api

// versions.go — 统一文件历史/Version History HTTP 传输(naslo-dpt.2,
// architecture.md §6.3「统一文件历史入口可以展示快照或备份中的版本,
// 注明来源和可访问性。没有历史提供者时不显示虚构历史。恢复既支持原位
// 置,也支持其他已授权位置」)。聚合、来源标注、可访问性、原位置恢复
// 的目标派生与两目标位语义的全部裁决在 internal/domain/protection
// (versions.go + restore.go 的 in-place 准入 + snapshot_restore.go):
// 本面只是这些域面的传输投影,不复制任何语义。
//
// 端点(读域签名后定,裁决依据随端点):
//
//	GET /api/v1/protection/versions/sources
//	    产品级来源门(§6.3 没有历史提供者时不显示虚构历史):两条来源
//	    (snapshot/backup)各自的 available + 缺席 reason 逐字。全缺席是
//	    200 的寻常答案——隐藏入口是客户端的动作,服务端只如实报告。
//	GET /api/v1/protection/versions/object?rootId=&rel=
//	    一个对象的版本聚合(来源词/时间/类型/字节数/可访问性逐条标注;
//	    不可考的点以 notes 逐字披露)。rootId+rel 是 files 读面同一套对
//	    象寻址词汇(客户端所见即所寻址);绝对路径/空间解析的裁决在装配
//	    (域不 import storage),词汇校验单点在域(typed 422 逐字透传)。
//	    纯读,无请求体。
//	POST /api/v1/protection/versions/restore/preview
//	    恢复前展示(§8.1 来源/目标/覆盖范围/依赖)。backup 来源走域
//	    BuildRestoreObject(original=true 原位置——目标由域派生,拒绝手选;
//	    original=false 显式目标——隔离校验单点在域);snapshot 来源走域
//	    PreviewSnapshotRestore(整快照覆盖,dpt.1 语义,occupied 随
//	    overwrite)。纯推导不建操作 → 不收幂等键。
//	POST /api/v1/protection/versions/restore
//	    提交恢复 Operation → 202。请求体同 preview;必带 Idempotency-Key
//	    (缺席 428、预算 422;重放绑定在 (principal, key) 传输账本——同
//	    key 语义同请求重放已录结局,绝不二次提交;异请求 409
//	    IDEMPOTENCY_KEY_REUSED)。backup 两模式 NORMAL(结构上不可覆盖:
//	    冲突 FAIL only,无覆盖能力即无确认流可授权——backup.go 裁决逐
//	    字);snapshot overwrite=true DANGEROUS 停 queued,确认走既有
//	    /api/v1/protection/snapshots/restores/{opUid}/confirm(同一
//	    runner 把手,本面不另设)。
//
// 目标位授权(§6.3「其他已授权位置」):恢复目标的逐请求授权门在装配
// (VersionsDeps.RestoreAuthorizer),复用 files 写词汇的既有判定链
// (filesAuthorizer 同构,不旁路);两目标位(original/explicit)的
// 目标位置都过门。对象源读同过一套判定链的读半环(naslo-1obz:版本聚
// 合与恢复的源内容按当前权限检查,VersionsAuthorizer 完整半环)。授权面
// 不放假门:authorizer 缺席即构造拒绝(fail-closed,files 预览面同纪律)。
//
// typed 透传:SNAPSHOT_UNSUPPORTED(409)、RESTORE_CONFLICT(409)、
// NOT_FOUND(404)、OBSERVATION_STALE(409)、SCHEMA_INVALID(422)、
// DEPENDENCY_BLOCKED(409)都是域码,信封逐字透传。
//
// 依赖方向(snapshot.go/backup.go 同款):api 不 import
// internal/domain/protection(test-only 例外);域事实经 VersionsSurface
// 消费者小接口进入,视图是本文件的投影类型(装配逐字段搬运;备份/快照
// 预览直接复用 RestorePreviewView/SnapshotRestorePreviewView 既有投影,
// wire 标签零漂移)。typed 拒绝逐字透传。
//
// 面内纪律(backup.go/snapshot.go 同款):会话门 SessionCookieName+
// SessionResolver;JSON 严格解码;错误一律 errs 信封;CSRF 由装配层
// CSRFMiddleware 包裹本 mux;读写管道是本面私有副本(独立命名
// versions*)。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxVersionsPlanBodyBytes 是 restore/preview 请求体预算(小定形:寻址
// 与目标,无大选集)。
const MaxVersionsPlanBodyBytes = 16 << 10

// VersionSourceView 是一条来源可用性的投影(域 VersionSourceStatus 逐字
// 段镜像):available=false 时 reason 逐字携带缺席词(不伪造可用,也不
// 把不可观察折叠成不支持)。
type VersionSourceView struct {
	Source    string `json:"source"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// ObjectVersionView 是一条版本条目的投影(域 ObjectVersion 逐字段镜像):
// source 是来源词(snapshot/backup),name 是工件寻址(快照名/恢复点
// uid),accessibility 是可访问性词(RESTORABLE/READ_ONLY);time 为空
// = 后端未报告(事实缺席省略);taskUid/taskName/snapshotId 仅 backup
// 来源携带。
type ObjectVersionView struct {
	Source        string `json:"source"`
	Name          string `json:"name"`
	Time          string `json:"time,omitempty"`
	ItemType      string `json:"itemType"`
	Size          int64  `json:"size"`
	Accessibility string `json:"accessibility"`
	TaskUID       string `json:"taskUid,omitempty"`
	TaskName      string `json:"taskName,omitempty"`
	SnapshotID    string `json:"snapshotId,omitempty"`
}

// VersionNoteView 是一条披露性非条目(域 VersionNote 逐字段镜像):账本
// 在册但读回证不了/资格不活的恢复点,以轴词/漂移词逐字披露,绝不静默。
type VersionNoteView struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// ObjectVersionsView 是一个对象的版本聚合投影。Sources 是两条来源的逐
// 来源诚实状态;空版本表与空注释集是 [] 不是 null;truncated=true 披露
// examined 预算截断(绝不静默截断)。
type ObjectVersionsView struct {
	RootID    string              `json:"rootId"`
	Rel       string              `json:"rel"`
	Path      string              `json:"path"`
	SpaceUID  string              `json:"spaceUid"`
	Sources   []VersionSourceView `json:"sources"`
	Versions  []ObjectVersionView `json:"versions"`
	Notes     []VersionNoteView   `json:"notes"`
	Truncated bool                `json:"truncated"`
}

// 对象恢复目标位词汇(targetMode):original = 原位置(目标由域派生);
// explicit = 其他已授权位置(显式目标,授权门+域隔离校验)。
const (
	VersionsTargetOriginal = "original"
	VersionsTargetExplicit = "explicit"
)

// ObjectRestorePlan 是 preview/restore 共用的请求体。Source 分派两来源;
// backup 用 pointUid,snapshot 用 snapshotName;寻址是 spc-*(oivm.3):
// RootID 是对象所在 Storage,explicit 目标另带 TargetRootID+TargetRel
// (original 模式目标由域派生,targetRel/targetRootId 必须缺席);overwrite
// 仅 snapshot 来源(覆盖恢复,DANGEROUS 确认流在域与既有 confirm 端点)。
// 词汇与寻址的深校验单点在域/装配,本面零复制。
type ObjectRestorePlan struct {
	Source       string `json:"source"`
	RootID       string `json:"rootId"`
	Rel          string `json:"rel"`
	PointUID     string `json:"pointUid,omitempty"`
	SnapshotName string `json:"snapshotName,omitempty"`
	TargetMode   string `json:"targetMode"`
	TargetRootID string `json:"targetRootId,omitempty"`
	TargetRel    string `json:"targetRel,omitempty"`
	Overwrite    bool   `json:"overwrite,omitempty"`
}

// ObjectRestorePreviewView 是恢复前展示的投影:backup 来源携带 Backup
// (域 RestorePreview 的既有投影 RestorePreviewView,含来源/目标/覆盖范
// 围/依赖),snapshot 来源携带 Snapshot(域 SnapshotRestorePreview 的既有
// 投影,含 occupied 随 overwrite 的语义)。二选一,域的分派结果,本面
// 不合成第三种形状。
type ObjectRestorePreviewView struct {
	Source   string                      `json:"source"`
	Original bool                        `json:"original"`
	Backup   *RestorePreviewView         `json:"backup,omitempty"`
	Snapshot *SnapshotRestorePreviewView `json:"snapshot,omitempty"`
}

// ObjectRestoreSubmitView 是恢复提交的 202 应答:Operation 是异步把手
// (backup 两模式 NORMAL 直进;snapshot overwrite=true DANGEROUS 停
// queued 等既有 confirm 端点),Preview 是冻结决策的展示。
type ObjectRestoreSubmitView struct {
	Operation BackupOperationView      `json:"operation"`
	Preview   ObjectRestorePreviewView `json:"preview"`
}

// RestoreTargetAuthorizer 是恢复目标位置的逐请求授权门(§6.3「其他已授
// 权位置」的授权半环):装配以 files 写词汇的既有判定链实现(复用,不
// 旁路),对 original(域派生目标=对象原目录)与 explicit(显式目标)
// 两个目标位一视同仁——计划是完整寻址(rootId+rel+targetMode+
// targetRel),目标的绝对化与授权同在装配。拒绝是 typed
// PERMISSION_DENIED,本面逐字透传。
type RestoreTargetAuthorizer interface {
	AuthorizeRestoreTarget(ctx context.Context, principal string, plan ObjectRestorePlan) error
}

// VersionObjectReadAuthorizer 是对象源读的逐请求授权门(naslo-1obz 收口
// 的同族读半环;§6.3 对象的历史聚合与源内容读按当前权限检查):寻址是
// files 读面同一套词汇(rootId+rel),授权同一判定链。
type VersionObjectReadAuthorizer interface {
	AuthorizeObjectRead(ctx context.Context, principal, rootID, rel string) error
}

// VersionsAuthorizer 是 versions 面的完整授权半环(目标写 + 对象源读)。
// 装配以同一个判定链实现两半环(versions_wiring.go 同一 gate 类型)。
type VersionsAuthorizer interface {
	RestoreTargetAuthorizer
	VersionObjectReadAuthorizer
}

// VersionsSurface 是 versions 传输面的消费者侧小接口(装配在
// internal/domain/protection 之上实现;typed 拒绝逐字透传)。
//
// SubmitObjectRestore 的幂等账本契约(装配实现必须满足;backup.go 文件
// 头同款):绑定在 (principal, key) 传输账本——首次调域提交并记结局;
// 同 key + 语义同请求重放已录结局(绝不二次提交);同 key + 语义异请
// 求 typed IDEMPOTENCY_KEY_REUSED。preview 无键:纯推导无账本事实。
type VersionsSurface interface {
	// VersionSources 产品级来源门(入口诚实性裁决)。
	VersionSources(ctx context.Context) ([]VersionSourceView, error)
	// ObjectVersions 一个对象的版本聚合(rootId+rel 是 files 读面同一套
	// 对象寻址;绝对路径/空间解析的裁决在装配)。
	ObjectVersions(ctx context.Context, rootID, rel string) (ObjectVersionsView, error)
	// PreviewObjectRestore 恢复前展示(纯推导;目标位置授权在装配)。
	PreviewObjectRestore(ctx context.Context, principal string, plan ObjectRestorePlan) (ObjectRestorePreviewView, error)
	// SubmitObjectRestore 提交恢复 Operation(幂等契约见上)。
	SubmitObjectRestore(ctx context.Context, principal string, plan ObjectRestorePlan, idempotencyKey string) (ObjectRestoreSubmitView, error)
}

// VersionsDeps 是装配注入面。Surface、Sessions 与 RestoreAuthorizer 必填
// (构造期 fail-closed:没有会话门或没有目标授权门的版本历史面不允许
// 存在——恢复是写操作,写位置无授权门的面不诚实;naslo-1obz 起该门同
// 时携带对象源读半环,VersionsAuthorizer 形状)。
type VersionsDeps struct {
	Surface           VersionsSurface
	Sessions          SessionResolver
	RestoreAuthorizer VersionsAuthorizer
	Now               func() time.Time // nil → time.Now
}

// VersionsService 服务 /api/v1/protection/versions 的文件历史面。
type VersionsService struct {
	surface   VersionsSurface
	sessions  SessionResolver
	authorize VersionsAuthorizer
	now       func() time.Time
}

// NewVersionsService 接线文件历史面。
func NewVersionsService(deps VersionsDeps) (*VersionsService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: versions requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: versions requires a session resolver")
	}
	if deps.RestoreAuthorizer == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: versions requires a restore target authorizer (写位置无授权门的恢复面不允许存在)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &VersionsService{surface: deps.Surface, sessions: deps.Sessions, authorize: deps.RestoreAuthorizer, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *VersionsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "versions")
	mux.Handle("GET /api/v1/protection/versions/sources", g.session(s.handleSources))
	mux.Handle("GET /api/v1/protection/versions/object", g.session(s.handleObjectVersions))
	mux.Handle("POST /api/v1/protection/versions/restore/preview", g.session(s.handlePreviewRestore))
	mux.Handle("POST /api/v1/protection/versions/restore", g.session(s.handleSubmitRestore))
	return mux
}

// requireVersionsIdempotencyKey 是提交端点的键形状门(必填 428、预算
// 422;独立实现不共享非导出符号)。
func requireVersionsIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "versions", errs.E(errs.CodePreconditionRequired,
			"versions: submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return "", false
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "versions", errs.E(errs.CodeSchemaInvalid,
			"versions: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return "", false
	}
	return key, true
}

type versionsSourcesResponse struct {
	Sources []VersionSourceView `json:"sources"`
}

// handleSources 产品级来源门:全缺席是 200 + 逐来源 reason 逐字的寻常
// 答案(隐藏入口是客户端的动作);空集是 [] 不是 null。
func (s *VersionsService) handleSources(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	sources, err := s.surface.VersionSources(r.Context())
	if err != nil {
		writeError(w, "versions", err)
		return
	}
	if sources == nil {
		sources = []VersionSourceView{}
	}
	writeJSON(w, http.StatusOK, versionsSourcesResponse{Sources: sources})
}

// handleObjectVersions 一个对象的版本聚合。顺序即语义:会话门 → 对象源
// 读授权门(naslo-1obz:历史聚合按当前权限检查)→ 域。rootId/rel 逐字
// 转发(寻址与路径语法的校验单点在域/装配);纯读,无请求体。
func (s *VersionsService) handleObjectVersions(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	rootID := r.URL.Query().Get("rootId")
	rel := r.URL.Query().Get("rel")
	if err := s.authorize.AuthorizeObjectRead(r.Context(), principal.UID, rootID, rel); err != nil {
		writeError(w, "versions", err)
		return
	}
	view, err := s.surface.ObjectVersions(r.Context(), rootID, rel)
	if err != nil {
		writeError(w, "versions", err)
		return
	}
	view.Sources = normalizeVersionSources(view.Sources)
	view.Versions = normalizeObjectVersions(view.Versions)
	view.Notes = normalizeVersionNotes(view.Notes)
	writeJSON(w, http.StatusOK, view)
}

// handlePreviewRestore 恢复前展示。顺序即语义:会话门 → 计划严格解码 →
// 对象源读授权门(源内容按当前权限检查,naslo-1obz)→ 目标位置授权门
// (original 派生目标/explicit 显式目标都过门——授权半环在装配,对两目
// 标位一视同仁)→ 域纯推导。无幂等键:纯推导,不建操作。
func (s *VersionsService) handlePreviewRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in ObjectRestorePlan
	if !decodeJSON(w, r, "versions", &in, MaxVersionsPlanBodyBytes) {
		return
	}
	if err := s.authorize.AuthorizeObjectRead(r.Context(), principal.UID, in.RootID, in.Rel); err != nil {
		writeError(w, "versions", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "versions", err)
		return
	}
	preview, err := s.surface.PreviewObjectRestore(r.Context(), principal.UID, in)
	if err != nil {
		writeError(w, "versions", err)
		return
	}
	writeJSON(w, http.StatusOK, normalizeObjectPreview(preview))
}

// handleSubmitRestore 提交恢复 Operation。顺序即语义:会话门 → 幂等键
// 形状(必填 428、预算 422)→ 计划严格解码 → 对象源读授权门 → 目标位
// 置授权门 → 传输账本(principal + key + 计划逐字交给装配;绑定判断在
// 装配,重放绝不二次提交)。202 + 操作视图 + 冻结计划展示。
func (s *VersionsService) handleSubmitRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key, ok := requireVersionsIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in ObjectRestorePlan
	if !decodeJSON(w, r, "versions", &in, MaxVersionsPlanBodyBytes) {
		return
	}
	if err := s.authorize.AuthorizeObjectRead(r.Context(), principal.UID, in.RootID, in.Rel); err != nil {
		writeError(w, "versions", err)
		return
	}
	if err := s.authorize.AuthorizeRestoreTarget(r.Context(), principal.UID, in); err != nil {
		writeError(w, "versions", err)
		return
	}
	view, err := s.surface.SubmitObjectRestore(r.Context(), principal.UID, in, key)
	if err != nil {
		writeError(w, "versions", err)
		return
	}
	view.Preview = normalizeObjectPreview(view.Preview)
	writeJSON(w, http.StatusAccepted, view)
}

// normalizeObjectPreview 把快照腿的空覆盖/占用集 [] 化(复用 snapshot.go
// 的边界内正规化);backup 腿的既有投影字段由投影侧保证。
func normalizeObjectPreview(v ObjectRestorePreviewView) ObjectRestorePreviewView {
	if v.Snapshot != nil {
		normalized := normalizeSnapshotPreview(*v.Snapshot)
		v.Snapshot = &normalized
	}
	if v.Backup != nil {
		v.Backup.Coverage = normalizeBackupPreview(*v.Backup)
	}
	return v
}

// normalizeBackupPreview 把空覆盖正规化为 [](notify/trash 同纪律;域投
// 影零改字的边界内正规化)。
func normalizeBackupPreview(v RestorePreviewView) []BackupManifestItemView {
	if v.Coverage == nil {
		return []BackupManifestItemView{}
	}
	return v.Coverage
}

func normalizeVersionSources(v []VersionSourceView) []VersionSourceView {
	if v == nil {
		return []VersionSourceView{}
	}
	return v
}

func normalizeObjectVersions(v []ObjectVersionView) []ObjectVersionView {
	if v == nil {
		return []ObjectVersionView{}
	}
	return v
}

func normalizeVersionNotes(v []VersionNoteView) []VersionNoteView {
	if v == nil {
		return []VersionNoteView{}
	}
	return v
}
