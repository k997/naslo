package api

// trash.go — 回收站 HTTP 面(naslo-4hs/naslo-6xg,architecture.md §6.3):
// 入站提交(删除进回收站)、到期候选列表、条目恢复、清空(独立确认
// Operation)的提交与确认、SharedFolder 启用策略的写面。回收站语义的全
// 部裁决在 internal/domain/files/trash.go
// (四条域裁决:MF-009 写前 intent、同 FS rename 同步、到期只形成候选、
// 清空=独立确认 Operation;出处票面 + §6.3 + 旧仓证据);本面只是它的
// 传输投影,不复制任何回收站语义。
//
// 端点裁决(票面建议照 bundle/catalog/sync.go 新文件先例;读域签名后
// 定,依据如下):
//
//	GET /api/v1/files/trash/candidates
//	    到期候选呈现(域 ExpiryCandidates:ACTIVE 且保留期届满的条目)。
//	    到期只形成候选、永不自动删(域裁决 3),本面原样投影这份纯读。
//	    可见性(naslo-jalr):候选行携带 OriginRel/RootID/删除者主体,是
//	    被删文件的路径事实——本面只过会话门,逐主体过滤在装配
//	    (EffectiveStorageRW 判定,admin 全部有绑定空间全见;会话门后的
//	    principal 逐字交给 Surface,判定不在 wire 上)。回收站没有
//	    「全部条目」的域导出面(账本列举都是未导出的 trashLedger 方法),
//	    本面不发明(工程纪律 10)。
//	GET /api/v1/files/trash/folders?rootId=…
//	    回收站 folder 解析读(naslo-atbqu,35lga 裁决票 A):会话门
//	    (非角色门——个人对象动词的解析读),按主体有效 Storage 授权
//	    (EffectiveStorageRW;admin = 全部有绑定空间)枚举该空间下已
//	    启用回收站的 SharedFolder,过滤在装配(naslo-jalr 同款)。
//	    条目投影与 GET roots/{uid}/folders 的条目同形(FolderView)。
//	    此前非管理员的 submit folderUid 解析被堵死:roots/{uid}/folders
//	    全族 admin 门(folders.go)、manager 共享目录代理恒 admin——本
//	    面给解析一条会话门读腿,admin 面语义零变化。
//	POST /api/v1/files/trash/submit
//	    入站:一个对象删除进回收站(naslo-6xg;域 SubmitTrash 的投影)。
//	    端点裁决(票面裁决点「SubmitTrash 由删除 Operation 内部调还是
//	    独立端点」):不是删除 Operation 的内部件——域 files.delete 批量
//	    Operation 的 runDelete 是直接 unlink 的永久删除(executor.go:
//	    「the trash-intent shape of the old verdict, simplified: the
//	    evidence row IS the intent」),全域无人调用 SubmitTrash;两动词
//	    权限位不同(runDelete 判 files.delete,入站判 files.trash);且
//	    入站自身是「单次同 FS 原子 rename(§6.2:同步完成,不进
//	    Operation)」(files/doc.go),带 principal 与独立授权位——面向
//	    用户的独立动词,故投影为独立同步端点,答 200 + 入站后重读的账本
//	    行投影(与 restore 同款,不发 202)。principal 只取会话(身份判
//	    定不在 wire 上),请求体仅 folderUid + path。无幂等键:这不是
//	    Operation 提交;同 (folder, path) 可证未执行的 PREPARED intent
//	    由域 adoption 原样续做(同一 uid 同一 slot),其余未决形状
//	    TRASH_UNSETTLED typed 拒绝——账本行+路径就是幂等把手(restore
//	    同款)。准入(TRASH_DISABLED)、跨 dev(MOUNT_BOUNDARY)、源缺
//	    席(NOT_FOUND)皆域 typed 逐字透传。
//	POST /api/v1/files/trash/{uid}/restore
//	    恢复一条 ACTIVE 条目回原位。域 RestoreTrash 是单次同 FS rename
//	    ——同步完成,不进 Operation(域裁决 2),本面因此答 200(恢复后
//	    重读的账本行投影),不发 202。名称冲突(原位被占)是域 typed
//	    TARGET_OCCUPIED 拒绝,条目保持 ACTIVE,逐字透传。
//	PUT / DELETE /api/v1/files/trash/policies/{folderUid}
//	    SharedFolder 启用/停用(域 EnableTrash/DisableTrash 的投影)。
//	    停用保留既有条目(原则 8:停止启用 ≠ 清空,更 ≠ 删除数据)。
//	    域没有策略读的导出面(trashLedger.TrashPolicy 未导出),本面
//	    只有写,不发明读。
//	POST /api/v1/files/trash/purge
//	    清空提交(域裁决 4:独立确认 Operation,kind files.trash.purge,
//	    DANGEROUS)。提交时域冻结决策集(全部 ACTIVE 条目的身份事实 +
//	    digest),操作行停在 queued/PENDING 直到确认——异步 Operation
//	    提交 → 202 + 操作视图(uid)。请求体为空:决策集服务端冻结,
//	    调用方不选范围(「digest 锚定不可扩范围」是域的门,本面不给
//	    扩范围的入口);空回收站在域受理即拒(D-13 零步骤守卫)。
//	POST /api/v1/files/trash/purge/{uid}/confirm
//	    清空确认。确认事实(confirm_state PENDING→CONFIRMED 的 CAS)与
//	    派发是同一变更落地(NX-0501),同步落库 → 200 + 操作视图;删除
//	    由 runner 认领异步进行(执行期决策集漂移是域 TRASH_DRIFT typed
//	    拒绝:一个都不删,重新观察后重新确认——它经操作行呈现,不经
//	    本面的同步应答)。确认幂等(已 CONFIRMED 的重放同答 200);
//	    终态/NORMAL/未知 uid 各自 typed 拒绝逐字透传。
//	    (没有 GET /api/v1/files/trash/purge/{uid}:files.Service 不投影
//	    操作读取,结局观察属操作面,不发明——工程纪律 10。)
//
//	RecoverTrash 不投影(票面裁决点「BootSweep 类启动动词还是用户面动
//	    词」):BootSweep 类,不落路由。证据:域注释自称「the trash-side
//	    boot reconciliation」(trash.go),SubmitTrash 注释称它
//	    「RecoverOnStartup-style reconciliation」;签名 RecoverTrash(ctx)
//	    无 principal/uid/范围——对全账本 PREPARED/ACTIVE 沿双端核对并报
//	    告隔离区孤儿,是启动清点不是用户可触发的scoped动作;同域同类动
//	    词 BootSweep(files/service.go)与 Reconcile(upload_service.go
//	    「boot sweep of the transfer face」)均由 cmd/nasd 装配
//	    Assembly.Start 接线,internal/api 对它们零引用(wiring.go 先例);
//	    用户面 restore 对 PREPARED 的域拒绝话术也是「settled along
//	    recovery, never stacked over」——未决 intent 的结算被域指向启动
//	    恢复。其 cmd 接线不在本票范围(cmd 属并行票,本面不越界)。
//
// 幂等(sync.go 同款裁决链):purge 提交必带 Idempotency-Key。缺席
// 428 PRECONDITION_REQUIRED(upload commit 的 If-Match 必填先例);
// 形状预算 ≤200 字节(账本唯一键列值的传输预算,非语义判断);逐字
// 转发(principal + key)。绑定判断在装配的账本实现(operation.Store
// .Create 的既有钉测):同 key + 语义同请求(冻结决策集 digest 同)→
// 重放已录操作行,与首次同一 202 信封,客户端无法也无需区分;同 key +
// 决策集已漂移(digest 异)→ 409 IDEMPOTENCY_KEY_REUSED,什么都不提
// 交。确认不收幂等键:operation uid 本身就是幂等把手。
//
// typed 透传:TRASH_DISABLED/TRASH_UNSETTLED/TRASH_NOT_ACTIVE(409
// BLOCKED)与 TRASH_DRIFT(409 REPLAN)都是域码,本面零重包——信封
// code/message/details 逐字、状态取域 Define 的固定映射。
//
// 依赖方向(catalog.go/bundle.go/sync.go 同款,archtest 规则 (b)/(e)):
// api 不 import internal/domain/files 与 internal/operation;域事实经
// TrashSurface 消费者小接口进入,视图是本文件的投影类型(装配适配器
// 逐字段搬运;operation.Operation → TrashPurgeView 的投影也在装配)。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(sync.go 同型,principal 供域的 authorize 与账本键使
// 用);JSON 严格解码(unknown field/重复键=422);请求体预算:策略与
// 入站提交 16 KiB(小定形,bundle 源档),其余端点无请求体;错误一律 errs 信
// 封;CSRF 由装配层既有 CSRFMiddleware 包裹本 mux(POST/PUT/DELETE 是
// unsafe 方法,notify.go 同姿势,不在此重复)。
//
// 角色门(naslo-t80,2026-10-07 裁决,architecture.md §6.3):purge 提交
// 与确认是 admin-only——purge 决策集是全部 ACTIVE 条目(调用方不选范围,
// 全账本破坏性动词,不是个人范围),确认即授权删除,提交与确认两步都过
// 注入的 Authorizer(certs.go 同款:构造期 nil 拒绝,会话门→角色门→形状
// 门)。submit/restore 是个人对象动词(域按 OriginRel 判权);candidates
// 会话门 + 装配侧逐主体有效授权过滤(naslo-jalr:候选行是被删文件的路径
// 事实,泄露任何未授权空间的路径/删除者都越权——principal 逐字交
// Surface,过滤在装配的 EffectiveStorageRW 上)。
//
// 角色门二期(naslo-7pn,2026-10-07 裁决,architecture.md §6.3):回收站
// 策略写面(PUT/DELETE policies/{folderUid})是 admin-only——SharedFolder
// 级回收站启停改变该目录全部主体的删除入站与保留账本行为,是目录级管理
// 决定,与 t80 判 admin 的 sharing folder 写族同权威(§5.2/§6.1:目录
// 管理决定其他主体的数据可见性与行为);启停过注入的 PolicyAuthorize
// (构造期 nil 拒绝,会话门→角色门→形状门)。停用保留既有条目(原则 8)
// 不因门改变;个人对象动词与读面不收窄。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxTrashPolicyBodyBytes 是启用策略请求体预算(spaceUid/anchorRel 两个
// 字段的小定形;bundle 源档)。
const MaxTrashPolicyBodyBytes = 16 << 10

// MaxTrashSubmitBodyBytes 是入站提交请求体预算(folderUid/path 两个短字
// 段的小定形;与策略同款源档)。
const MaxTrashSubmitBodyBytes = 16 << 10

// MaxTrashBatchBodyBytes 是批量入站请求体预算(folderUid/rootId/items 的
// 短字段定形,与 files 批端点同款源档;域侧另有逐项账本预算封顶)。
const MaxTrashBatchBodyBytes = 16 << 10

// TrashCandidateView 是一条到期候选的投影(域 ExpiryCandidate 的逐字段
// 镜像,wire 标签逐字一致)。到期只形成候选(域裁决 3):出现在这里的
// 条目没有任何删除已发生或将被自动执行的含义。
type TrashCandidateView struct {
	UID            string `json:"uid"`
	FolderUID      string `json:"folderUid"`
	RootID         string `json:"rootId"`
	OriginRel      string `json:"originRel"`
	DeletedAt      string `json:"deletedAt"`
	RetentionUntil string `json:"retentionUntil"`
}

// TrashEntryView 是一条回收站账本行的投影(域 TrashRecord 的客户端相关
// 子集;装配逐字段搬运)。slot 布局与 inode 锚是隔离区内部事实,不上
// wire。State 是六状态矩阵词汇(PREPARED/ACTIVE/RETIRING/RESTORED/
// PURGED/ABANDONED,与 v018 DDL CHECK 一字不差);ErrorCode/ErrorReason
// 是账本 append-only 的判定注记(有则如实透出,无则省略)。
type TrashEntryView struct {
	UID       string `json:"uid"`
	FolderUID string `json:"folderUid"`
	// RootID 是原位置所在 Storage(origin 锚,oivm.3):恢复按它判权,
	// 隔离槽在该根的 .naslo-trash 保留段。
	RootID         string `json:"rootId"`
	Principal      string `json:"principal"`
	OriginRel      string `json:"originRel"`
	State          string `json:"state"`
	DeletedAt      string `json:"deletedAt,omitempty"`
	RetentionUntil string `json:"retentionUntil,omitempty"`
	ErrorCode      string `json:"errorCode,omitempty"`
	ErrorReason    string `json:"errorReason,omitempty"`
	UpdatedAt      string `json:"updatedAt,omitempty"`
}

// TrashPurgeView 是回收站操作行的投影(装配从 operation.Operation 逐字段
// 搬运;清空 kind files.trash.purge 与批量入站 kind files.trash.batch 两种
// 行同形——操作面词汇一致,客户端按 kind 分流)。State 是 §9 操作词汇
// (queued/running/succeeded/failed/cancelled/interrupted);Confirm 是
// NOT_REQUIRED/PENDING/CONFIRMED。Result 是操作行的 result_json 逐字
// (域 PurgeResult / TrashBatchResult 的 wire 形状;终态前为空,省略)。
type TrashPurgeView struct {
	UID          string          `json:"uid"`
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	State        string          `json:"state"`
	Danger       string          `json:"danger"`
	Confirm      string          `json:"confirm"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
}

// TrashSurface 是 trash 传输面的消费者侧小接口(装配在
// internal/domain/files 之上实现;typed 拒绝逐字透传)。
//
// SubmitPurge 的幂等账本契约(装配实现必须满足;operation.Store.Create
// 的既有语义):
//   - 首次提交(账本未见该 key)→ 冻结决策集并落 DANGEROUS 操作行
//     (queued/PENDING),结局记在 (principal, key) 下;
//   - 同 (principal, key) + 语义同请求(决策集 digest 同)→ 重放:返回
//     已录操作行,不再提交(重复不扩影响);
//   - 同 (principal, key) + 语义异请求(决策集已漂移,digest 异)→
//     typed IDEMPOTENCY_KEY_REUSED(409),什么都不提交。
type TrashSurface interface {
	// ExpiryCandidates 列出到期候选(域 ExpiryCandidates 的投影;纯读,
	// 永不删除)。principal 是会话主体:候选行只含该主体持有有效 Storage
	// 授权的空间行(naslo-jalr,装配按 EffectiveStorageRW 过滤;admin 全
	// 部有绑定空间全见),过滤是装配的义务——本面不替装配判定。
	ExpiryCandidates(ctx context.Context, principal string) ([]TrashCandidateView, error)
	// ActiveEntries lists every ACTIVE entry visible to the principal
	// (naslo-5ms8: the trash view's listing face; naslo-jalr 同款逐主体
	// 授权过滤是装配的义务——本面不替装配判定).
	ActiveEntries(ctx context.Context, principal string) ([]TrashEntryView, error)
	// TrashFolders enumerates the trash-ENABLED shared folders of one
	// storage root that the principal may address (naslo-atbqu: the
	// non-admin submit flow's folderUid resolution face; rows are
	// FolderView — the roots/{uid}/folders entry projection verbatim).
	// Space existence/authorization words are assembly facts
	// (AuthorizeStorageRW family); per-subject filtering is assembly duty
	// (naslo-jalr 同款)——本面不替装配判定.
	TrashFolders(ctx context.Context, principal, rootID string) ([]FolderView, error)
	// Submit 把一个对象删除进回收站(域 SubmitTrash 的投影;同步单次同
	// FS rename,不进 Operation)。重复提交不是错误面的事:同 (folder,
	// path) 可证未执行的 PREPARED intent 由域 adoption 原样续做,其余
	// 未决形状 TRASH_UNSETTLED 拒绝——传输面不收幂等键(restore 同款)。
	Submit(ctx context.Context, principal, folderUID, rootID, path string) (TrashEntryView, error)
	// SubmitBatch 把一批对象删除进回收站(域 SubmitTrashBatch 的投影;
	// kind files.trash.batch 的 NORMAL Operation:入站是可逆隔离,范围由
	// 调用方逐项授权,不走确认门)。必带幂等键:这是 Operation 提交
	// (与 purge 提交同款 (principal, key) 账本绑定;同 key 语义同请求
	// 重放已录行,异请求 IDEMPOTENCY_KEY_REUSED)。
	SubmitBatch(ctx context.Context, principal, folderUID, rootID string, paths []string, idempotencyKey string) (TrashPurgeView, error)
	// Restore 恢复一条 ACTIVE 条目(域 RestoreTrash 的投影;同步,无
	// Operation)。
	Restore(ctx context.Context, principal, uid string) (TrashEntryView, error)
	// EnablePolicy / DisablePolicy 是 SharedFolder 启用开关的写面(域
	// EnableTrash/DisableTrash 的投影;停用保留既有条目)。
	EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error
	DisablePolicy(ctx context.Context, actor, folderUID string) error
	// SubmitPurge 提交清空 Operation(域 SubmitPurge 的投影;DANGEROUS,
	// queued/PENDING 直到 Confirm)。
	SubmitPurge(ctx context.Context, principal, idempotencyKey string) (TrashPurgeView, error)
	// ConfirmPurge 确认清空 Operation(域 runner.Confirm 的投影:确认
	// CAS 与派发同一变更落地;幂等,已 CONFIRMED 重放同答)。
	ConfirmPurge(ctx context.Context, actor, uid string) (TrashPurgeView, error)
}

// TrashAuthorizer 是清空 Operation(提交/确认)的管理授权门(naslo-t80
// 裁决:purge 决策集是全部 ACTIVE 条目——全账本破坏性动词,不是个人
// 范围;确认即授权删除,提交与确认两步都 admin-only。submit/restore 是
// 个人对象动词,保持会话门)。装配接 RBAC 事实,返回 typed 拒绝逐字
// 透传。nil 构造参数是装配错误——没有角色门的清空面不允许存在
// (fail-open 禁止,certs.go 同裁决)。
type TrashAuthorizer func(principal SessionPrincipal) error

// TrashPolicyAuthorizer 是回收站策略写面(SharedFolder 启用/停用)的
// 管理授权门(naslo-7pn 裁决:目录级回收站启停改变该目录全部主体的
// 删除入站与保留账本行为,与 sharing folder 写族同权威(§5.2/§6.1),
// admin-only)。装配接 RBAC 事实,返回 typed 拒绝逐字透传。nil 构造参数
// 是装配错误——没有角色门的策略写面不允许存在(fail-open 禁止,certs.go
// 同裁决)。
type TrashPolicyAuthorizer func(principal SessionPrincipal) error

// TrashDeps 是装配注入面。Surface、Sessions、Authorize 与 PolicyAuthorize
// 必填(构造期 fail-closed:没有会话门或角色门的回收站面不允许存在)。
type TrashDeps struct {
	Surface         TrashSurface
	Sessions        SessionResolver
	Authorize       TrashAuthorizer
	PolicyAuthorize TrashPolicyAuthorizer
	// Events 是入站/恢复生效后的变更提示接缝(naslo-nro6f;nil = 不发布)。
	// submit 发源目录一帧、restore 发恢复落点(目标)目录一帧——隔离区
	// (.naslo-trash)在保留命名空间里不可列举,永不成帧;purge 不发
	// (回收站命名空间不可浏览,裁决钉死)。与 FilesDeps.Events 同一
	// ChangePublisher 接口、同一装配实现。
	Events ChangePublisher
	Now    func() time.Time // nil → time.Now
}

// TrashService 服务 /api/v1/files/trash。
type TrashService struct {
	surface         TrashSurface
	sessions        SessionResolver
	authorize       TrashAuthorizer
	policyAuthorize TrashPolicyAuthorizer
	events          ChangePublisher
	now             func() time.Time
}

// NewTrashService 接线回收站面。
func NewTrashService(deps TrashDeps) (*TrashService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: trash requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: trash requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: trash requires a purge authorizer")
	}
	if deps.PolicyAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: trash requires a policy authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &TrashService{surface: deps.Surface, sessions: deps.Sessions,
		authorize: deps.Authorize, policyAuthorize: deps.PolicyAuthorize,
		events: deps.Events, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *TrashService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "trash")
	mux.Handle("GET /api/v1/files/trash/candidates", g.session(s.handleListCandidates))
	mux.Handle("GET /api/v1/files/trash/entries", g.session(s.handleListEntries))
	mux.Handle("GET /api/v1/files/trash/folders", g.session(s.handleListTrashFolders))
	mux.Handle("POST /api/v1/files/trash/submit", g.session(s.handleSubmit))
	mux.Handle("POST /api/v1/files/trash/batch", g.session(s.handleSubmitBatch))
	mux.Handle("PUT /api/v1/files/trash/policies/{folderUid}", g.admin(principalAdmin(s.policyAuthorize), s.handleEnablePolicy))
	mux.Handle("DELETE /api/v1/files/trash/policies/{folderUid}", g.admin(principalAdmin(s.policyAuthorize), s.handleDisablePolicy))
	mux.Handle("POST /api/v1/files/trash/purge", g.admin(principalAdmin(s.authorize), s.handleSubmitPurge))
	mux.Handle("POST /api/v1/files/trash/purge/{uid}/confirm", g.admin(principalAdmin(s.authorize), s.handleConfirmPurge))
	mux.Handle("POST /api/v1/files/trash/{uid}/restore", g.session(s.handleRestore))
	return mux
}

type trashCandidatesResponse struct {
	Candidates []TrashCandidateView `json:"candidates"`
}

// handleListCandidates 回到期候选(ACTIVE 且保留期届满)。会话门后的
// principal 逐字交给 Surface(naslo-jalr:候选按主体有效授权过滤,判定
// 在装配);空集是 [] 不是 null;候选是纯读报告,不含任何删除承诺(域
// 裁决 3)。
func (s *TrashService) handleListCandidates(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	candidates, err := s.surface.ExpiryCandidates(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	if candidates == nil {
		candidates = []TrashCandidateView{}
	}
	writeJSON(w, http.StatusOK, trashCandidatesResponse{Candidates: candidates})
}

// handleListEntries 列出主体可见的全部 ACTIVE 条目(naslo-5ms8:回收站
// 视图的列表面;授权过滤在装配,naslo-jalr 同款)。
func (s *TrashService) handleListEntries(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	entries, err := s.surface.ActiveEntries(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	if entries == nil {
		entries = []TrashEntryView{}
	}
	writeJSON(w, http.StatusOK, trashEntriesResponse{Entries: entries})
}

// trashEntriesResponse 是列表面的应答形状。
type trashEntriesResponse struct {
	Entries []TrashEntryView `json:"entries"`
}

// handleListTrashFolders 列出一个空间下「已启用回收站」的共享目录
// (naslo-atbqu:非管理员 submit 的 folderUid 解析面;此前解析只能走
// admin 门 GET roots/{uid}/folders 或恒 admin 的 manager 代理面,非管理
// 员两腿必败)。会话门(非角色门——个人对象动词的解析读,提交授权本
// 身仍由域逐请求判 files.trash);rootId 必填(422 词形与 submit 的
// rootId 形状门同族);主体逐字交给 Surface,空间存在性/授权与逐主体
// 过滤在装配(naslo-jalr 同款,判定不在 wire 上)。条目投影与
// roots/{uid}/folders 同形(FolderView),信封同形({"folders":[…]}),
// 空集是 [] 不是 null。未启用回收站的 folder 不出现在本面(策略行缺席
// /enabled=0 都是「未启用」,fail-closed)。
func (s *TrashService) handleListTrashFolders(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	rootID := r.URL.Query().Get("rootId")
	if rootID == "" {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: root id is required", "field", "rootId"))
		return
	}
	folders, err := s.surface.TrashFolders(r.Context(), principal.UID, rootID)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	if folders == nil {
		folders = []FolderView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

// handleRestore 恢复一条 ACTIVE 条目回原位(同步;域裁决 2)。principal
// 逐字转发,域按 OriginRel 判权(files.restore)。
func (s *TrashService) handleRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.Restore(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	// 恢复落点(目标)目录一帧(naslo-nro6f):对象回到 OriginRel,其父
	// 目录的列举变了;隔离区侧不可列举,永不成帧。
	publishWriteFrames(s.events, view.RootID, view.OriginRel)
	writeJSON(w, http.StatusOK, view)
}

type trashSubmitRequest struct {
	FolderUID string `json:"folderUid"`
	RootID    string `json:"rootId"`
	Path      string `json:"path"`
}

// handleSubmit 把一个对象删除进回收站(域 SubmitTrash 的投影;同步:单
// 次同 FS rename,§6.2/域裁决 2,不进 Operation → 200 + 入站后重读的账
// 本行投影,与 restore 同款不发 202)。principal 只取会话,绝不取请求体
// (身份判定不在 wire 上);重复提交由域账本结算(adoption 续做可证未
// 执行的 PREPARED intent,其余 TRASH_UNSETTLED 拒绝),传输面零幂等键。
func (s *TrashService) handleSubmit(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req trashSubmitRequest
	if !decodeJSON(w, r, "trash", &req, MaxTrashSubmitBodyBytes) {
		return
	}
	if req.RootID == "" {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: root id is required", "field", "rootId"))
		return
	}
	view, err := s.surface.Submit(r.Context(), principal.UID, req.FolderUID, req.RootID, req.Path)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	// 源目录一帧(naslo-nro6f):对象离开 OriginRel 的父目录,同 FS 原子
	// rename 已生效;隔离区侧在保留命名空间里不可列举,永不成帧。
	publishWriteFrames(s.events, view.RootID, view.OriginRel)
	writeJSON(w, http.StatusOK, view)
}

type trashPolicyRequest struct {
	SpaceUID  string `json:"spaceUid"`
	AnchorRel string `json:"anchorRel,omitempty"`
}

type trashPolicyResponse struct {
	FolderUID string `json:"folderUid"`
	Enabled   bool   `json:"enabled"`
}

// trashBatchSubmitRequest 是批量入站的请求形状(folderUid/rootId/items;
// path 是根内相对路径,归一与逐项锚定在域受理门)。
type trashBatchSubmitRequest struct {
	FolderUID string               `json:"folderUid"`
	RootID    string               `json:"rootId"`
	Items     []trashBatchItemWire `json:"items"`
}

type trashBatchItemWire struct {
	Path string `json:"path"`
}

// handleSubmitBatch 把一批对象删除进回收站(域 SubmitTrashBatch 的投影;
// kind files.trash.batch 的 NORMAL Operation → 202 + 操作行视图)。顺序
// 即语义:会话门 → 形状门(rootId/items)→ 幂等键形状(缺席 428、超长
// 422,与 purge 提交同一纪律——这是 Operation 提交)→ 账本面(principal
// + key 逐字转发;逐项授权/锚定/冻结全部在域受理门)。
func (s *TrashService) handleSubmitBatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req trashBatchSubmitRequest
	if !decodeJSON(w, r, "trash", &req, MaxTrashBatchBodyBytes) {
		return
	}
	if req.RootID == "" {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: root id is required", "field", "rootId"))
		return
	}
	if len(req.Items) == 0 {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: a batch quarantine must carry at least one item", "field", "items"))
		return
	}
	paths := make([]string, 0, len(req.Items))
	for i := range req.Items {
		if req.Items[i].Path == "" {
			writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("trash: item %d requires a path", i), "field", "items"))
			return
		}
		paths = append(paths, req.Items[i].Path)
	}
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "trash", errs.E(errs.CodePreconditionRequired,
			"trash: batch submission requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	view, err := s.surface.SubmitBatch(r.Context(), principal.UID, req.FolderUID, req.RootID, paths, key)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleEnablePolicy 启用一个 SharedFolder 的回收站(锚改变需重新启用,
// 域重新钉锚;准入语义全部在域,本面零复制)。管理角色门先于形状门
// (naslo-7pn:目录级启停 admin-only)。
func (s *TrashService) handleEnablePolicy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req trashPolicyRequest
	if !decodeJSON(w, r, "trash", &req, MaxTrashPolicyBodyBytes) {
		return
	}
	folderUID := r.PathValue("folderUid")
	if err := s.surface.EnablePolicy(r.Context(), principal.UID, folderUID, req.SpaceUID, req.AnchorRel); err != nil {
		writeError(w, "trash", err)
		return
	}
	writeJSON(w, http.StatusOK, trashPolicyResponse{FolderUID: folderUID, Enabled: true})
}

// handleDisablePolicy 停用一个 SharedFolder 的回收站。既有条目保留(原
// 则 8:停止启用 ≠ 清空,更 ≠ 删除数据;删除范围只由确认的清空
// Operation 授权)。管理角色门同启用(naslo-7pn:启停同权威)。
func (s *TrashService) handleDisablePolicy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	folderUID := r.PathValue("folderUid")
	if err := s.surface.DisablePolicy(r.Context(), principal.UID, folderUID); err != nil {
		writeError(w, "trash", err)
		return
	}
	writeJSON(w, http.StatusOK, trashPolicyResponse{FolderUID: folderUID, Enabled: false})
}

// handleSubmitPurge 提交清空 Operation。顺序即语义:管理角色门
// (naslo-t80:全账本破坏性动词)→ 幂等键形状(必填 428、预算 422)→
// 账本面(principal + key 逐字交给装配的账本实现;决策集域内冻结)。
// 重放已录操作行与首次提交同一 202 信封。无请求体:范围不可由调用方选择。
func (s *TrashService) handleSubmitPurge(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "trash", errs.E(errs.CodePreconditionRequired,
			"trash: purge requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "trash", errs.E(errs.CodeSchemaInvalid,
			"trash: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	view, err := s.surface.SubmitPurge(r.Context(), principal.UID, key)
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// handleConfirmPurge 确认清空 Operation:确认 CAS 与派发是同一变更
// (NX-0501),同步落库答 200;删除由 runner 异步认领。确认即授权删除,
// 管理角色门同提交(naslo-t80)。无幂等键:operation uid 本身就是幂等
// 把手(重放确认同答)。
func (s *TrashService) handleConfirmPurge(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ConfirmPurge(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "trash", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
