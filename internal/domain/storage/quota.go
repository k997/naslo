package storage

// 三层配额语义的域面(naslo-d3z.5,architecture.md §5.1「Space、Shared
// Folder、User 配额分别按后端语义处理,不增加统一 Quota 对象」;问答 02
// B9 用户裁决「分别存在,按底层真实语义,不强行统一」)。
//
// 三层的执行语义各不相同,这正是"不统一"的原因(naslo-d3z.5 裁决,
// 已落 architecture.md §5.1):
//
//   - SPACE 层只有「后端原生强制」一种真实语义(ZFS 数据集配额,
//     naslo-0t4.3 面)。登记前经 SpaceQuotaCapabilities 端口问后端:
//     未签字支持一律 typed UNSUPPORTED 拒绝——不以 NAS 台账虚构空间
//     限额(§5.1「底层不能强制执行时显示不支持」)。默认端口零装配
//     fail-closed 全拒(与 create_goals.go 的 BackendCapabilities 零值
//     同一纪律:能力不完整就声明,不静默降级)。签字以执行端口
//     (SpaceQuotaEnforcement)在位为前提(naslo-3nzv):签字了但没人
//     执行 = NAS 元数据声明已限而后端未限的两套真相,§5.1 明禁。
//   - SHARED_FOLDER 层在本机 ext4/XFS 无原生目录配额;不发明内核依赖
//     (project quota 不在本构建)。执行位置是 NAS 写面入口——与
//     naslo-d3z.1 破坏性闸同一精神:闸是写面事务外最后的纯判定。诚实
//     边界:只覆盖经 NAS 的写入;协议直访(SMB/NFS/WebDAV)不受其限,
//     读回一律携带执行范围 NAS_WRITE_FACE,不以 NAS 元数据声明"实际
//     写入已受限"。
//   - USER 层按(用户, 空间)登记:用量归因锚是 NAS 写面台账(naslo-ii0m
//     裁决——登记锚定 + 写面结算逐笔记账,BookUserWriteFaceUsage;POSIX
//     属主扫描不可行:NAS-managed 用户无 principal→uid 映射,写面进程
//     身份是服务账号、磁盘属主与写入主体无关);跨空间不聚合——无已确认
//     需求,不引入跨文件系统聚合抽象(工程纪律 10)。
//
// 嵌套裁决(naslo-d3z.5):Space 是 Shared Folder 的物理上界,但该上界
// 由后端(或文件系统容量本身)承担,NAS 写面闸不重复执行空间上界——
// 两套真相禁止;闸只判定写面入口装载进来的层(Shared Folder 限额 +
// User 限额的组合判定,一次写入须同时通过所有已登记适用层;未登记层
// 不施加限制)。层集合由写面入口决定,闸对层词表保持中立。
//
// 用量观察:观察源=文件系统本身(du 语义的台账聚合;生产 walker 归装配
// 层 Provider 面,本文件只定义端口与台账)。用量数字无实时性承诺:
// observedAt 随行携带,新鲜度预算由消费方(写面闸)逐次声明,证据缺席/
// 过期按 OBSERVATION_STALE 拒绝(fail-closed,纪律 5),绝不按"未超限"
// 放行。du 可以下降(删除缩量),台账最新获胜、无单调钳制。
//
// 纪律:写路径全部 CAS(entity_version,RowsAffected 两段式);限额删除
// 时用量观察同事务移除(台账只服务配额闸);跨域存在性核对直读既有表
// (shared_folders/principals,与 sharing 包读 storage_spaces 同一模式:
// 域包之间零 import)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// CodeStorageQuotaExceeded:写面入口的三层配额闸拒绝——目标层限额已触顶。
// 507(Insufficient Storage)+ Blocked:先解除超限(清理/提额)再谈重试,
// 盲重试永不自愈(纪律 6)。
//
// 与 files 上传面的 QUOTA_EXCEEDED 同映射、不同闸:那是上传会话预留账
// (声明尺寸超出主体上传预留容量,传输面内部语义),本码是三层限额登记 +
// 文件系统用量观察的写面判定。两个闸的拒绝理由与解除动作不同(预留超限
// →调小声明/清预留;配额超限→清理/提额),wire 码不合并——合并会掩盖
// 解除路径差异。消费本闸的写面接入票决定呈现方式,但不得把两码混用。
const CodeStorageQuotaExceeded errs.Code = "STORAGE_QUOTA_EXCEEDED"

func init() {
	errs.Declare(CodeStorageQuotaExceeded)
	errs.Define(CodeStorageQuotaExceeded, http.StatusInsufficientStorage, errs.Blocked)
}

// QuotaLayer 是三层词表(冻结字符串;quota_limits.layer CHECK 钉死)。
type QuotaLayer string

const (
	QuotaLayerSpace        QuotaLayer = "SPACE"         // 空间层:后端原生强制
	QuotaLayerSharedFolder QuotaLayer = "SHARED_FOLDER" // 共享目录层:NAS 写面执行
	QuotaLayerUser         QuotaLayer = "USER"          // 用户层(按用户×空间):NAS 写面执行
)

var quotaLayerVocabulary = map[QuotaLayer]bool{
	QuotaLayerSpace: true, QuotaLayerSharedFolder: true, QuotaLayerUser: true,
}

// subjectPrefix 按层钉死主体 UID 前缀(DB CHECK 与此同源)。
var subjectPrefix = map[QuotaLayer]string{
	QuotaLayerSpace: "spc-", QuotaLayerSharedFolder: "shf-", QuotaLayerUser: "usr-",
}

// 执行范围词汇(读回逐字上屏;诚实边界,不虚构)。
const (
	// QuotaEnforcementBackend:后端原生强制,覆盖全部访问路径(ZFS
	// 数据集配额;naslo-0t4.3 面负责其观察与生命周期)。
	QuotaEnforcementBackend = "BACKEND"
	// QuotaEnforcementNASWriteFace:仅 NAS 写面入口执行;协议直访不受
	// 限制——读回必须如实呈现这一边界。
	QuotaEnforcementNASWriteFace = "NAS_WRITE_FACE"
)

// QuotaLimit 是一条 quota_limits 行(限额登记,产品配置面)。
type QuotaLimit struct {
	UID        string
	Layer      string
	SubjectUID string
	// ScopeUID 是作用域空间:SPACE 层 = SubjectUID 自身;SHARED_FOLDER
	// 层从目录行派生;USER 层为用户登记所在的空间。
	ScopeUID   string
	LimitBytes int64 // 含值上界(usage + requested <= limit 放行)
	// EntityVersion 是乐观并发计数器,每次可观察变更 +1(初值 1)。
	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Enforcement 返回本限额的真实执行范围(派生,不落库):层决定语义。
// SPACE 层登记本身以能力端口签字为前提,读回恒 BACKEND;能力若被后端
// 撤除,由后端面(naslo-0t4.3)负责暴露,本面不重复判。
func (q QuotaLimit) Enforcement() string {
	if q.Layer == string(QuotaLayerSpace) {
		return QuotaEnforcementBackend
	}
	return QuotaEnforcementNASWriteFace
}

// QuotaSpec 是限额登记输入。expectedVersion=0 创建;>0 按 CAS 更新。
type QuotaSpec struct {
	Layer      string
	SubjectUID string
	// ScopeUID:SHARED_FOLDER 层留空(从目录行派生,调用方值须与派生
	// 事实一致);USER 层必填;SPACE 层留空(恒为 subject 自身)。
	ScopeUID   string
	LimitBytes int64
}

type quotaWriteOptions struct{ audit *ManagementAuditActor }

// QuotaWriteOption carries the authenticated API actor into the quota write
// transaction. Calls without this option remain suitable for seeding and
// internal maintenance and do not claim a management actor.
type QuotaWriteOption func(*quotaWriteOptions)

func WithQuotaAudit(actorUID string) QuotaWriteOption {
	return func(o *quotaWriteOptions) { o.audit = &ManagementAuditActor{ActorUID: actorUID} }
}

// validate 冻结词汇:层词表、非正限额、主体前缀与 scope 规则
// (typed SCHEMA_INVALID)。
func (s QuotaSpec) validate() (QuotaSpec, error) {
	layer := QuotaLayer(strings.TrimSpace(s.Layer))
	if !quotaLayerVocabulary[layer] {
		return s, errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", s.Layer)
	}
	s.Layer = string(layer)
	s.SubjectUID = strings.TrimSpace(s.SubjectUID)
	if s.SubjectUID == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "quota subject must not be empty", "field", "subjectUid")
	}
	if !strings.HasPrefix(s.SubjectUID, subjectPrefix[layer]) {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("quota subject %q does not carry the %s-layer prefix %q",
				s.SubjectUID, s.Layer, subjectPrefix[layer]),
			"field", "subjectUid")
	}
	if s.LimitBytes <= 0 {
		return s, errs.E(errs.CodeSchemaInvalid, "quota limit must be positive", "field", "limitBytes")
	}
	s.ScopeUID = strings.TrimSpace(s.ScopeUID)
	switch layer {
	case QuotaLayerSpace:
		if s.ScopeUID != "" && s.ScopeUID != s.SubjectUID {
			return s, errs.E(errs.CodeSchemaInvalid,
				"space-layer quota scope is always the space itself",
				"field", "scopeUid")
		}
		s.ScopeUID = s.SubjectUID
	case QuotaLayerUser:
		if s.ScopeUID == "" {
			return s, errs.E(errs.CodeSchemaInvalid,
				"user-layer quota requires the scope space it is registered on",
				"field", "scopeUid")
		}
	}
	return s, nil
}

// SpaceQuotaCapabilities 是消费方声明的端口:哪个后端 Provider 在本机
// 原生强制空间层配额(生产实现由具体 Provider 面装配注入;ZFS 归
// naslo-0t4.3)。零值 fail-closed:没有任何 Provider 被签字支持——
// 空间层登记全部 typed UNSUPPORTED,不虚构(纪律 5/7)。
//
// 签字前置(naslo-3nzv):实现必须把 SpaceQuotaEnforcement 执行端口
// 在位作为签字前提——「签字了但没人执行」= NAS 元数据声明已限而后端
// 未限(§5.1 两套真相禁止)。签字只声明后端事实,不伪造执行证据;
// 执行端口在位而登记管线未驱动它,同样是两套真相,驱动腿随
// naslo-0t4.3 实装。
type SpaceQuotaCapabilities interface {
	SupportsSpaceQuota(provider string) bool
}

// SpaceQuotaEnforcement 是 SPACE 层配额的执行端口(naslo-3nzv 声明的
// 接线缝,实装随 naslo-0t4.3):SetQuota/DeleteQuota 的 SPACE 分支在写
// 事务外驱动本端口对后端设限/撤限并读回收据,收据不认账 typed 拒绝、
// quota_limits 行不落/不删。当前无生产实现——端口在位前,签字端口
// (SpaceQuotaCapabilities)不得签字,SPACE 层登记保持 typed
// UNSUPPORTED(fail-closed,消除「签字了但没人执行」的两套真相)。
type SpaceQuotaEnforcement interface {
	// EnforceSpaceQuota 对 binding 指向的后端实体设原生空间限额;
	// limit=nil 撤限。实现必须写后读回(纪律 1),读回漂移或不可证明
	// 返回 typed OPERATION_UNCERTAIN,调用方据此拒绝登记,不盲重试。
	EnforceSpaceQuota(ctx context.Context, binding Binding, limit *int64) error
}

type failClosedSpaceQuotaCaps struct{}

func (failClosedSpaceQuotaCaps) SupportsSpaceQuota(string) bool { return false }

// spaceQuotaCaps 持有装配注入的适配器;
// nil 注入被忽略——拆线从不放宽能力声明。
var spaceQuotaCaps SpaceQuotaCapabilities = failClosedSpaceQuotaCaps{}

// SetSpaceQuotaCapabilities 接线装配层能力声明。
func SetSpaceQuotaCapabilities(caps SpaceQuotaCapabilities) {
	if caps != nil {
		spaceQuotaCaps = caps
	}
}

// SetQuota 登记或更新一条限额(CAS)。三层准入各按真实语义:
//
//   - SPACE:主体空间必须存在;空间必须有后端绑定,且绑定 Provider 被
//     能力端口签字支持,否则 typed UNSUPPORTED(无绑定=没有后端身份,
//     谈不上"后端强制")。每次登记(含更新)都重新问端口。签字本身以
//     执行端口在位为前提(naslo-3nzv,见 SpaceQuotaCapabilities 头注)
//     ——执行腿驱动(设限/撤限 + 读回收据)随 naslo-0t4.3 实装。
//   - SHARED_FOLDER:主体必须是 Active 目录行(v008,SQL 直读,不
//     import sharing 包);scope 从目录行 space_id 派生——调用方给的
//     scope 与派生事实不一致是 SCHEMA_INVALID,不静默改写调用方输入。
//   - USER:主体必须是 principals 里 ACTIVE 的 USER 行;scope 空间必须
//     存在。非 ACTIVE 主体不收新限额(不活跃主体不该配置限制)。创建
//     即锚定写面台账:同事务播种用量行(记账零、observedAt=登记时刻)
//     ——台账语义是「自锚定起经 NAS 写面结算记账的字节」,登记把该主
//     体在该 scope 的归因起点钉在此时(naslo-ii0m;更新永不重锚,已记账
//     字节不因改额清零;删除限额时台账随迁,重登记重新锚定)。
//
// 创建冲突(唯一键)typed ALREADY_EXISTS;更新 stale 版本 typed
// RESOURCE_VERSION_CONFLICT 携带当前版本(§4.3,调用方基于新基线重读,
// 不盲重试)。返回写后重读的行(写后必观察,纪律 1)。
func SetQuota(ctx context.Context, db ControlDB, spec QuotaSpec, expectedVersion int64, opts ...QuotaWriteOption) (QuotaLimit, error) {
	spec, err := spec.validate()
	if err != nil {
		return QuotaLimit{}, err
	}
	layer := QuotaLayer(spec.Layer)
	if expectedVersion < 0 {
		return QuotaLimit{}, errs.E(errs.CodeSchemaInvalid, "expected version must not be negative",
			"field", "expectedVersion")
	}
	var options quotaWriteOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	var out QuotaLimit
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = setQuotaTx(ctx, tx, layer, spec, expectedVersion, options.audit)
		return err
	})
	if err != nil {
		return QuotaLimit{}, err
	}
	return out, nil
}

func setQuotaTx(ctx context.Context, tx *sql.Tx, layer QuotaLayer, spec QuotaSpec, expectedVersion int64, auditActor *ManagementAuditActor) (QuotaLimit, error) {
	queries := opdb.New(tx)
	switch layer {
	case QuotaLayerSpace:
		if _, err := getSpace(ctx, tx, spec.SubjectUID); err != nil {
			return QuotaLimit{}, err
		}
		binding, err := getBinding(ctx, tx, spec.SubjectUID)
		if errs.Is(err, errs.CodeNotFound) {
			return QuotaLimit{}, errs.E(errs.CodeUnsupported,
				"space-layer quota requires a backend binding; this space has none to enforce it",
				"spaceUid", spec.SubjectUID)
		}
		if err != nil {
			return QuotaLimit{}, fmt.Errorf("storage: load binding for space quota %s: %w", spec.SubjectUID, err)
		}
		if !spaceQuotaCaps.SupportsSpaceQuota(binding.Provider) {
			return QuotaLimit{}, errs.E(errs.CodeUnsupported,
				fmt.Sprintf("backend %q does not enforce space-layer quota on this host; the limit would be NAS metadata, not enforcement", binding.Provider),
				"spaceUid", spec.SubjectUID, "provider", binding.Provider)
		}
	case QuotaLayerSharedFolder:
		scope, err := queries.StorageGetActiveSharedFolderSpace(ctx, spec.SubjectUID)
		if errors.Is(err, sql.ErrNoRows) {
			return QuotaLimit{}, errs.E(errs.CodeNotFound, "active shared folder not found",
				"folderUid", spec.SubjectUID)
		}
		if err != nil {
			return QuotaLimit{}, fmt.Errorf("storage: load shared folder %s for quota: %w", spec.SubjectUID, err)
		}
		if spec.ScopeUID != "" && spec.ScopeUID != scope {
			return QuotaLimit{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("shared folder %s belongs to space %s, not %q",
					spec.SubjectUID, scope, spec.ScopeUID),
				"field", "scopeUid")
		}
		spec.ScopeUID = scope
	case QuotaLayerUser:
		n, err := queries.StorageCountActiveUserPrincipal(ctx, spec.SubjectUID)
		if err != nil {
			return QuotaLimit{}, fmt.Errorf("storage: load principal %s for quota: %w", spec.SubjectUID, err)
		}
		if n == 0 {
			return QuotaLimit{}, errs.E(errs.CodeNotFound, "active user principal not found",
				"userUid", spec.SubjectUID)
		}
		if _, err := getSpace(ctx, tx, spec.ScopeUID); err != nil {
			return QuotaLimit{}, err
		}
	}

	now := jsonx.FormatTime(time.Now())
	if expectedVersion == 0 {
		created := QuotaLimit{
			UID:           ids.NewUID("qta-"),
			Layer:         spec.Layer,
			SubjectUID:    spec.SubjectUID,
			ScopeUID:      spec.ScopeUID,
			LimitBytes:    spec.LimitBytes,
			EntityVersion: 1,
		}
		created.CreatedAt = time.Now()
		created.UpdatedAt = created.CreatedAt
		n, err := queries.StorageInsertQuotaLimit(ctx, opdb.StorageInsertQuotaLimitParams{
			ID: created.UID, Layer: created.Layer, SubjectUid: created.SubjectUID,
			ScopeUid: created.ScopeUID, LimitBytes: created.LimitBytes,
			CreatedAt: jsonx.FormatTime(created.CreatedAt), UpdatedAt: now,
		})
		if err != nil {
			return QuotaLimit{}, sqlite.MapUnique(err,
				fmt.Sprintf("quota already registered for %s %s on %s",
					created.Layer, created.SubjectUID, created.ScopeUID))
		}
		if err := requireOneRow(n, "insert quota limit"); err != nil {
			return QuotaLimit{}, err
		}
		stored, err := getQuotaRow(ctx, queries, QuotaLayer(created.Layer), created.SubjectUID, created.ScopeUID)
		if err != nil {
			return QuotaLimit{}, fmt.Errorf("storage: read back inserted quota limit: %w", err)
		}
		if stored.UID != created.UID || stored.Layer != created.Layer || stored.SubjectUID != created.SubjectUID ||
			stored.ScopeUID != created.ScopeUID || stored.LimitBytes != created.LimitBytes ||
			stored.EntityVersion != 1 || !stored.CreatedAt.Equal(created.CreatedAt) ||
			jsonx.FormatTime(stored.UpdatedAt) != now {
			return QuotaLimit{}, errsInternal("storage: inserted quota limit did not read back as written")
		}
		if auditActor != nil {
			if err := appendStorageManagementAuditTx(ctx, tx, *auditActor, auditActionStorageQuotaSet, "OK", stored.UID,
				quotaSetAuditDetails(stored, "absent")); err != nil {
				return QuotaLimit{}, err
			}
		}
		if layer == QuotaLayerUser {
			// 创建即锚定写面台账(naslo-ii0m):记账零、observedAt=登记时
			// 刻,同一事务原子可见。写后必观察(纪律 1):读回播种值才算
			// 落定。更新路径不进此腿——重锚会清掉已记账字节(见 SetQuota
			// 注释);未经此腿锚定的限额行(直插/历史遗留)保持台账缺席,
			// 闸如实拒绝(可区分拒绝语义,naslo-so1g)。
			n, err := queries.StorageUpsertQuotaUsage(ctx, opdb.StorageUpsertQuotaUsageParams{
				Layer: spec.Layer, SubjectUid: spec.SubjectUID, ScopeUid: spec.ScopeUID,
				UsageBytes: 0, ObservedAt: jsonx.FormatTime(created.CreatedAt), UpdatedAt: now,
			})
			if err != nil {
				return QuotaLimit{}, fmt.Errorf("storage: anchor user-layer usage ledger: %w", err)
			}
			if err := requireOneRow(n, "anchor user-layer usage ledger"); err != nil {
				return QuotaLimit{}, err
			}
			seeded, _, err := getQuotaUsageState(ctx, queries, layer, spec.SubjectUID, spec.ScopeUID)
			if err != nil {
				return QuotaLimit{}, fmt.Errorf("storage: read back anchored usage ledger: %w", err)
			}
			if !seeded.Observed || seeded.Bytes != 0 || !seeded.ObservedAt.Equal(created.CreatedAt) {
				return QuotaLimit{}, errsInternal("storage: anchored usage ledger did not read back as written")
			}
		}
		return stored, nil
	}
	var prior QuotaLimit
	if auditActor != nil {
		var err error
		prior, err = getQuotaRow(ctx, queries, layer, spec.SubjectUID, spec.ScopeUID)
		if err != nil {
			return QuotaLimit{}, fmt.Errorf("storage: observe quota before update: %w", err)
		}
	}

	n, err := queries.StorageUpdateQuotaLimitCAS(ctx, opdb.StorageUpdateQuotaLimitCASParams{
		LimitBytes: spec.LimitBytes, UpdatedAt: now, Layer: spec.Layer,
		SubjectUid: spec.SubjectUID, ScopeUid: spec.ScopeUID, ExpectedVersion: expectedVersion,
	})
	if err != nil {
		return QuotaLimit{}, fmt.Errorf("storage: update quota limit: %w", err)
	}
	if err := requireOneRow(n, "update quota limit"); err != nil {
		if errs.Is(err, errs.CodeInternal) {
			return QuotaLimit{}, classifyQuotaConflict(ctx, queries, layer, spec.SubjectUID, spec.ScopeUID, expectedVersion)
		}
		return QuotaLimit{}, err
	}
	stored, err := getQuotaRow(ctx, queries, layer, spec.SubjectUID, spec.ScopeUID)
	if err != nil {
		return QuotaLimit{}, fmt.Errorf("storage: read back updated quota limit: %w", err)
	}
	const maxInt64 = int64(1<<63 - 1)
	if expectedVersion == maxInt64 || stored.Layer != spec.Layer || stored.SubjectUID != spec.SubjectUID ||
		stored.ScopeUID != spec.ScopeUID || stored.LimitBytes != spec.LimitBytes ||
		stored.EntityVersion != expectedVersion+1 || jsonx.FormatTime(stored.UpdatedAt) != now {
		return QuotaLimit{}, errsInternal("storage: updated quota limit did not read back as written")
	}
	if auditActor != nil {
		if err := appendStorageManagementAuditTx(ctx, tx, *auditActor, auditActionStorageQuotaSet, "OK", stored.UID,
			quotaSetAuditDetails(stored, fmt.Sprint(prior.LimitBytes))); err != nil {
			return QuotaLimit{}, err
		}
	}
	return stored, nil
}

func quotaSetAuditDetails(stored QuotaLimit, priorLimit string) map[string]string {
	return map[string]string{
		"layer": stored.Layer, "subject_uid": stored.SubjectUID, "scope_uid": stored.ScopeUID,
		"prior_limit_bytes": priorLimit, "limit_bytes": fmt.Sprint(stored.LimitBytes),
		"enforcement": stored.Enforcement(),
	}
}

// BookUserWriteFaceUsage 把一笔已落地的 NAS 写面写入记入 USER 层写面台账
// (naslo-ii0m,增量记账)。调用方是写面闸的结算腿:效果已落地、字节已核
// 实(上传发布尺寸=声明尺寸,解压按落地成员、批写按落地条目、存档按核
// 实发布尺寸),按 (主体, scope) 累加。台账语义:自登记锚定起累计的结算
// 记账字节,单调递增——删除不缩量(删除者≠属主,负记账无从归因,不虚构
// 缩量);UNCERTAIN/崩溃窗口的已落地未结算写入不补记(与预留引擎覆盖空
// 窗同族,如实声明)。限额行必须存在(NOT_FOUND:台账跟着限额走,结算时
// 限额已删则该笔不记账,调用方留痕);无用量行时从零起记账(结算是证据
// 生产腿不是消费腿,不适用 fail-closed;正常路径登记已锚定)。单事务读
// 改写(SQLite 单写者串行化,无丢更新),写后读回逐字节核对(纪律 1/2)。
// delta<=0 或时钟倒挂是调用方 bug,SCHEMA_INVALID。
func BookUserWriteFaceUsage(ctx context.Context, db ControlDB, subjectUID, scopeUID string, delta int64, at time.Time) error {
	if delta <= 0 {
		return errs.E(errs.CodeSchemaInvalid, "booked write-face bytes must be positive", "field", "bytes")
	}
	if at.IsZero() {
		return errs.E(errs.CodeSchemaInvalid, "booking time must not be zero", "field", "observedAt")
	}
	if at.After(time.Now()) {
		return errs.E(errs.CodeSchemaInvalid, "booking time is in the future", "field", "observedAt")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		if _, err := getQuotaRow(ctx, queries, QuotaLayerUser, subjectUID, scopeUID); err != nil {
			return err
		}
		prior, err := getUsageRow(ctx, queries, QuotaLayerUser, subjectUID, scopeUID)
		if err != nil {
			return err
		}
		booked := delta
		if prior.Observed {
			booked = prior.Bytes + delta
		}
		now := jsonx.FormatTime(time.Now())
		n, err := queries.StorageUpsertQuotaUsage(ctx, opdb.StorageUpsertQuotaUsageParams{
			Layer: string(QuotaLayerUser), SubjectUid: subjectUID, ScopeUid: scopeUID,
			UsageBytes: booked, ObservedAt: jsonx.FormatTime(at), UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("storage: book user write-face usage: %w", err)
		}
		if err := requireOneRow(n, "book user write-face usage"); err != nil {
			return err
		}
		stored, updatedAt, err := getQuotaUsageState(ctx, queries, QuotaLayerUser, subjectUID, scopeUID)
		if err != nil {
			return fmt.Errorf("storage: read back booked usage: %w", err)
		}
		if !stored.Observed || stored.Bytes != booked || !stored.ObservedAt.Equal(at) || updatedAt != now {
			return errsInternal(fmt.Sprintf("storage: booked user usage %s/%s did not read back as written",
				subjectUID, scopeUID))
		}
		return nil
	})
}

// GetQuota 按自然键读回一条限额 + 最新用量观察;限额不存在 typed
// NOT_FOUND(用量行缺席 = 从未观察,不是错误)。
//
// USER 层语义呈现(naslo-ptcm D,naslo-ii0m 已裁决钉死):USER 限额按
// (用户×空间)封闭——读回的 Usage 只累计该 (subjectUID, scopeUID) 锚
// 的写面台账;嵌套空间拓扑下写入计入最深归因空间,不跨空间聚合。呈现侧
// (UI/客户端)把这条读回当作「该用户在该空间」的封闭限额,不得读成
// 「该用户的全部用量」;若产品需要外层空间总量意图,另开重裁票。
func GetQuota(ctx context.Context, db ControlDB, layer QuotaLayer, subjectUID, scopeUID string) (QuotaWithUsage, error) {
	if !quotaLayerVocabulary[layer] {
		return QuotaWithUsage{}, errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", string(layer))
	}
	var out QuotaWithUsage
	err := db.Read(ctx, func(q sqlite.Querier) error {
		queries := opdb.New(sqlite.ReadOnly{Querier: q})
		limit, err := getQuotaRow(ctx, queries, layer, subjectUID, scopeUID)
		if err != nil {
			return err
		}
		usage, err := getUsageRow(ctx, queries, layer, subjectUID, scopeUID)
		if err != nil {
			return err
		}
		out = QuotaWithUsage{Quota: limit, Usage: usage}
		return nil
	})
	return out, err
}

// ListQuotas 列出某层在某作用域空间内的全部限额(确定序;空集是空切片
// 不是 nil——诚实呈现)。USER 层每行是(用户×本空间)的封闭投影
// (naslo-ptcm D,naslo-ii0m):Usage 锚在本 scope 的写面台账,嵌套空间
// 写入计入最深归因空间、不跨空间聚合——呈现侧不得把行内用量读成用户
// 全量;外层总量意图须另开重裁票。
func ListQuotas(ctx context.Context, db ControlDB, layer QuotaLayer, scopeUID string) ([]QuotaWithUsage, error) {
	if !quotaLayerVocabulary[layer] {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", string(layer))
	}
	var out []QuotaWithUsage
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).StorageListQuotasWithUsage(ctx,
			opdb.StorageListQuotasWithUsageParams{Layer: string(layer), ScopeUid: scopeUID})
		if err != nil {
			return fmt.Errorf("storage: list quotas: %w", err)
		}
		out = make([]QuotaWithUsage, 0, len(rows))
		for _, row := range rows {
			qw, err := quotaWithUsageFromQueryRow(row)
			if err != nil {
				return err
			}
			out = append(out, qw)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteQuota 按 CAS 移除限额;用量观察同事务移除(台账只服务配额闸,
// 观察跟着限额走)。
func DeleteQuota(ctx context.Context, db ControlDB, layer QuotaLayer, subjectUID, scopeUID string, expectedVersion int64, opts ...QuotaWriteOption) error {
	if !quotaLayerVocabulary[layer] {
		return errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", string(layer))
	}
	if expectedVersion <= 0 {
		return errs.E(errs.CodeSchemaInvalid, "delete requires the current entity_version",
			"field", "expectedVersion")
	}
	var options quotaWriteOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		var prior QuotaLimit
		if options.audit != nil {
			var err error
			prior, err = getQuotaRow(ctx, queries, layer, subjectUID, scopeUID)
			if err != nil {
				return fmt.Errorf("storage: observe quota before removal: %w", err)
			}
		}
		n, err := queries.StorageDeleteQuotaLimitCAS(ctx, opdb.StorageDeleteQuotaLimitCASParams{
			Layer: string(layer), SubjectUid: subjectUID, ScopeUid: scopeUID,
			ExpectedVersion: expectedVersion,
		})
		if err != nil {
			return fmt.Errorf("storage: delete quota limit: %w", err)
		}
		if err := requireOneRow(n, "delete quota limit"); err != nil {
			if errs.Is(err, errs.CodeInternal) {
				return classifyQuotaConflict(ctx, queries, layer, subjectUID, scopeUID, expectedVersion)
			}
			return err
		}
		usageRows, err := queries.StorageDeleteQuotaUsage(ctx, opdb.StorageDeleteQuotaUsageParams{
			Layer: string(layer), SubjectUid: subjectUID, ScopeUid: scopeUID,
		})
		if err != nil {
			return fmt.Errorf("storage: delete quota usage: %w", err)
		}
		if usageRows < 0 || usageRows > 1 {
			return errsInternal(fmt.Sprintf("storage: delete quota usage affected %d rows, want at most 1", usageRows))
		}
		if _, err := getQuotaRow(ctx, queries, layer, subjectUID, scopeUID); !errs.Is(err, errs.CodeNotFound) {
			if err != nil {
				return fmt.Errorf("storage: verify deleted quota limit: %w", err)
			}
			return errsInternal("storage: deleted quota limit is still present")
		}
		usage, err := getUsageRow(ctx, queries, layer, subjectUID, scopeUID)
		if err != nil {
			return fmt.Errorf("storage: verify deleted quota usage: %w", err)
		}
		if usage.Observed {
			return errsInternal("storage: deleted quota usage is still present")
		}
		if options.audit != nil {
			details := map[string]string{
				"layer": prior.Layer, "subject_uid": prior.SubjectUID, "scope_uid": prior.ScopeUID,
				"prior_limit_bytes": fmt.Sprint(prior.LimitBytes), "enforcement": prior.Enforcement(),
			}
			if err := appendStorageManagementAuditTx(ctx, tx, *options.audit, auditActionStorageQuotaRemove, "OK", prior.UID, details); err != nil {
				return err
			}
		}
		return nil
	})
}

// Usage 是一次用量观察投影(Observed=false = 该键从未落过观察)。
type Usage struct {
	Bytes      int64
	ObservedAt time.Time
	Observed   bool
}

// RecordUsage 落一笔用量观察(最新获胜,无单调钳制——du 随删除下降是
// 真实事实)。登记限额必须已存在(NOT_FOUND):观察没有登记对象就没有
// 语义,用量跟着限额走。observedAt 不得为零或在将来(时钟倒挂=证据
// 不可靠,SCHEMA_INVALID)。
func RecordUsage(ctx context.Context, db ControlDB, layer QuotaLayer, subjectUID, scopeUID string, obs Usage) error {
	if !quotaLayerVocabulary[layer] {
		return errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", string(layer))
	}
	if obs.Bytes < 0 {
		return errs.E(errs.CodeSchemaInvalid, "usage bytes must not be negative", "field", "bytes")
	}
	if obs.ObservedAt.IsZero() {
		return errs.E(errs.CodeSchemaInvalid, "usage observation time must not be zero", "field", "observedAt")
	}
	if obs.ObservedAt.After(time.Now()) {
		return errs.E(errs.CodeSchemaInvalid, "usage observation time is in the future", "field", "observedAt")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		if _, err := getQuotaRow(ctx, queries, layer, subjectUID, scopeUID); err != nil {
			return err
		}
		now := jsonx.FormatTime(time.Now())
		n, err := queries.StorageUpsertQuotaUsage(ctx, opdb.StorageUpsertQuotaUsageParams{
			Layer: string(layer), SubjectUid: subjectUID, ScopeUid: scopeUID,
			UsageBytes: obs.Bytes, ObservedAt: jsonx.FormatTime(obs.ObservedAt), UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("storage: record quota usage: %w", err)
		}
		if err := requireOneRow(n, "record quota usage"); err != nil {
			return err
		}
		stored, updatedAt, err := getQuotaUsageState(ctx, queries, layer, subjectUID, scopeUID)
		if err != nil {
			return fmt.Errorf("storage: read back recorded quota usage: %w", err)
		}
		if !stored.Observed || stored.Bytes != obs.Bytes || !stored.ObservedAt.Equal(obs.ObservedAt) || updatedAt != now {
			return errsInternal(fmt.Sprintf("storage: recorded quota usage %s/%s did not read back as written",
				subjectUID, scopeUID))
		}
		return nil
	})
}

// GetUsage 读最新用量观察;无行 = 从未观察(Observed=false),不是错误。
func GetUsage(ctx context.Context, db ControlDB, layer QuotaLayer, subjectUID, scopeUID string) (Usage, error) {
	if !quotaLayerVocabulary[layer] {
		return Usage{}, errs.E(errs.CodeSchemaInvalid,
			"quota layer is not in the vocabulary (SPACE/SHARED_FOLDER/USER)",
			"field", "layer", "layer", string(layer))
	}
	var out Usage
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getUsageRow(ctx, opdb.New(sqlite.ReadOnly{Querier: q}), layer, subjectUID, scopeUID)
		return err
	})
	return out, err
}

// QuotaWithUsage 是读回投影:限额行 + 最新用量观察。
type QuotaWithUsage struct {
	Quota QuotaLimit
	Usage Usage
}

// QuotaClaim 是写面闸的一次层判定输入:已登记限额 + 最新用量观察。
// 层集合由写面入口装配(naslo-d3z.5 裁决:NAS 写面闸装载 SHARED_FOLDER
// 与 USER 层;SPACE 上界由后端承担,不进闸)。
type QuotaClaim struct {
	Limit QuotaLimit
	Usage Usage
}

// EvaluateWrite 是写面入口的配额闸:纯判定,零 IO、零全局态,同输入恒
// 同输出(naslo-d3z.1 闸精神)。逐 claim 判定:
//
//   - 证据 fail-closed:从未观察、零时刻、时钟倒挂,一律
//     OBSERVATION_STALE——"用量不明"不是"未超限"(纪律 5:诚实降级,
//     拒绝 fail-open);新鲜度预算轴只约束 du 语义的 SHARED_FOLDER 层:
//     USER 层台账是结算记账的累计计数,不因时间失真(每笔经闸写入在结
//     算腿记账,在途窗口由预留引擎垫付;闸外通道本就在 NAS_WRITE_FACE
//     执行范围之外),对它豁免该轴(naslo-ii0m);
//   - usage + requested > limit → QUOTA_EXCEEDED,details 带层归因与
//     全部数字(证据可回查);恰好触顶放行(limit 是含值上界);
//   - 未登记层不施加限制:空 claims 放行任意请求。
//
// requestedBytes<0 或 budget<0 是调用方 bug,SCHEMA_INVALID。闸不做任何
// 容量预判:空间容量耗尽在真实写入处以 ENOSPC 呈现(容量轴归 capacity.go),
// 不属配额语义。
func EvaluateWrite(now time.Time, budget time.Duration, requestedBytes int64, claims ...QuotaClaim) error {
	if requestedBytes < 0 {
		return errs.E(errs.CodeSchemaInvalid, "requested bytes must not be negative", "field", "requestedBytes")
	}
	if budget < 0 {
		return errs.E(errs.CodeSchemaInvalid, "freshness budget must not be negative", "field", "budget")
	}
	for _, claim := range claims {
		layer := QuotaLayer(claim.Limit.Layer)
		if !quotaLayerVocabulary[layer] {
			return errsInternal(fmt.Sprintf("storage: quota claim carries unknown layer %q", claim.Limit.Layer))
		}
		where := fmt.Sprintf("%s %s (scope %s)", claim.Limit.Layer, claim.Limit.SubjectUID, claim.Limit.ScopeUID)
		switch {
		case !claim.Usage.Observed || claim.Usage.ObservedAt.IsZero():
			if layer == QuotaLayerUser {
				// 属主锚缺席可区分文案(naslo-so1g 语义,naslo-ii0m 更新):
				// USER 层台账由登记锚定 + 写面结算记账;没有锚定用量行的限
				// 额(直插/历史遗留)无从归因属主——如实拒绝而非折算为零,
				// 拒绝必须与普通「还没观察到」可区分。
				return errs.E(errs.CodeObservationStale,
					fmt.Sprintf("quota usage for %s has no anchored user-layer ledger: NAS-managed users carry no POSIX owner mapping and this limit was never anchored by registration, so it refuses every NAS write-face write until it is removed or re-registered", where),
					"layer", claim.Limit.Layer, "subjectUid", claim.Limit.SubjectUID,
					"reason", SkipUserNoPosixAnchor)
			}
			return errs.E(errs.CodeObservationStale,
				fmt.Sprintf("quota usage for %s has never been observed; refusing the write without evidence", where),
				"layer", claim.Limit.Layer, "subjectUid", claim.Limit.SubjectUID)
		case claim.Usage.ObservedAt.After(now):
			return errs.E(errs.CodeObservationStale,
				fmt.Sprintf("quota usage for %s is dated in the future; evidence unreliable", where),
				"layer", claim.Limit.Layer, "subjectUid", claim.Limit.SubjectUID)
		case now.Sub(claim.Usage.ObservedAt) > budget && layer != QuotaLayerUser:
			// 新鲜度预算轴对 USER 层豁免(naslo-ii0m,理由见函数头注)。
			return errs.E(errs.CodeObservationStale,
				fmt.Sprintf("quota usage for %s is older than the caller's freshness budget", where),
				"layer", claim.Limit.Layer, "subjectUid", claim.Limit.SubjectUID,
				"budgetSeconds", fmt.Sprint(int64(budget/time.Second)))
		}
		// 减法判定(naslo-b3jl):加法形式 usage+requested 翻过 MaxInt64
		// 即整型溢出为负、恒假放行;减法对非负的 limit/usage/requested
		// 永不溢出(差值域 [-MaxInt64, MaxInt64]),usage 已越限时差值
		// 为负、任何请求照拒。
		if requestedBytes > claim.Limit.LimitBytes-claim.Usage.Bytes {
			return errs.E(CodeStorageQuotaExceeded,
				fmt.Sprintf("write of %d bytes exceeds the %s quota of %s: %d used of %d",
					requestedBytes, claim.Limit.Layer, where, claim.Usage.Bytes, claim.Limit.LimitBytes),
				"layer", claim.Limit.Layer,
				"subjectUid", claim.Limit.SubjectUID, "scopeUid", claim.Limit.ScopeUID,
				"limitBytes", fmt.Sprint(claim.Limit.LimitBytes),
				"usageBytes", fmt.Sprint(claim.Usage.Bytes),
				"requestedBytes", fmt.Sprint(requestedBytes))
		}
	}
	return nil
}

// FolderScope 读一个共享目录的 scope 空间(Active 目录行的 space_id;
// WriteFaceClaims 的同源事实单点)。缺席/墓碑 typed NOT_FOUND——调用方
// (写面结算腿)按缺席留痕,不编造 scope。
func FolderScope(ctx context.Context, db ControlDB, folderUID string) (string, error) {
	var scope string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		scope, err = opdb.New(sqlite.ReadOnly{Querier: q}).StorageGetActiveSharedFolderSpace(ctx, folderUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "active shared folder not found", "folderUid", folderUID)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return scope, nil
}

// WriteFaceClaims 装载一次写入的全部已登记 NAS 写面层 claims(naslo-6d0
// 闸装载的域半边;naslo-1sij 扩形为多层合取):folderUIDs 是写面入口路径
// 归因命中的全部 Active 目录——目标自身(最深归因,首元素)与其全部
// 祖先/中间层目录。嵌套空间拓扑(§3.1 允许)下,祖先目录层的 du 观察跨
// 嵌套挂载计入子树字节(quota_walker walkDU 无挂载边界停),写面合取必须
// 覆盖同一批「路径落在其下」的已登记目录层(§5.1「一次经 NAS 的写入须
// 同时通过所有已登记适用层」),否则观察说超限、写面持续放行——两面
// 口径分裂。逐目录按自然键读限额 + 最新用量,未登记层不进 claims(未登
// 记层不施加限制,不是拒绝);目录行 Active 与 scope 派生按 setQuotaTx
// 同一先例 SQL 直读(不 import sharing 包)。USER(主体=写入者)按目标
// 目录(folderUIDs[0])的 scope 空间装载:嵌套不改 USER 层的 scope 派生
// ——写入落在最深归因空间,跨空间不聚合(naslo-ii0m)。未经锚定的
// USER 限额行(直插/历史遗留)台账缺席,EvaluateWrite 对它如实答
// OBSERVATION_STALE(reason=USER_LAYER_NO_POSIX_ANCHOR 可区分拒绝)。
// 任一归因目录行缺席/非 Active = typed NOT_FOUND fail-closed(归因命中
// 的目录没有在册行是证据缺席,不是"无限额")。空 folderUIDs = 归因未
// 命中,空 claims。claims 顺序确定(目录按入参序、USER 最后),判定语义
// 与顺序无关(合取)。
func WriteFaceClaims(ctx context.Context, db ControlDB, folderUIDs []string, principal string) ([]QuotaClaim, error) {
	var claims []QuotaClaim
	if len(folderUIDs) == 0 {
		return nil, nil
	}
	// 单次 Read(naslo-k0fs):scope 解析与 claims 装载同一读快照——两个
	// 独立事务之间目录行转墓碑时会按旧 scope 多判一层(保守方向,但判
	// 定与求值观察一个状态才是既定纪律,evaluateStorageRW 同款)。
	var targetScope string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		queries := opdb.New(sqlite.ReadOnly{Querier: q})
		for _, folderUID := range folderUIDs {
			scope, err := queries.StorageGetActiveSharedFolderSpace(ctx, folderUID)
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound, "active shared folder not found", "folderUid", folderUID)
			}
			if err != nil {
				return err
			}
			if targetScope == "" {
				targetScope = scope
			}
			limit, err := getQuotaRow(ctx, queries, QuotaLayerSharedFolder, folderUID, scope)
			switch {
			case errs.Is(err, errs.CodeNotFound):
				// 未登记:该层不施加限制。
			case err != nil:
				return err
			default:
				usage, err := getUsageRow(ctx, queries, QuotaLayerSharedFolder, folderUID, scope)
				if err != nil {
					return err
				}
				claims = append(claims, QuotaClaim{Limit: limit, Usage: usage})
			}
		}
		if principal == "" {
			return nil
		}
		userLimit, err := getQuotaRow(ctx, queries, QuotaLayerUser, principal, targetScope)
		if errs.Is(err, errs.CodeNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		userUsage, err := getUsageRow(ctx, queries, QuotaLayerUser, principal, targetScope)
		if err != nil {
			return err
		}
		claims = append(claims, QuotaClaim{Limit: userLimit, Usage: userUsage})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// ObserveFolderUsage 是写面闸的单 scope 观察腿(naslo-6d0;walker
// ObserveQuotaUsage 的 per-scope 半边,SHARED_FOLDER 层):解析目录 →
// du 走树 → RecordUsage。生产消费方是装配的 walker 循环(cmd/nasd
// quotaUsageLoop):写后腿(j00j 裁决)不在请求路径内 await 本函数,仅
// 非阻塞唤醒循环对本 scope 定向加跑一轮;周期节律的整轮观察照旧全量。
// 结局三态:obs 非 nil = 已落账(observedAt = 走树开始,walker 同一语
// 义);skip 非 nil = scope 级缺席事实(walker 同一 skip 词汇:目录非
// Active/空间无绑定路径/走树失败/落账时限额已删),台账保持缺席或旧
// 值,绝不落部分数字;err = 控制面 DB 失败(证据通道失灵,不是"无观
// 察")。调用方(装配循环)对 skip/err 留痕,绝不翻转已落地写入的结局。
func ObserveFolderUsage(ctx context.Context, db ControlDB, folderUID string) (obs *UsageObservation, skip *UsageSkip, err error) {
	dir, reason, detail, ok, err := sharedFolderHostDir(ctx, db, folderUID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, &UsageSkip{Layer: QuotaLayerSharedFolder, SubjectUID: folderUID,
			Reason: reason, Detail: detail}, nil
	}
	started := time.Now()
	bytes, err := walkDU(ctx, dir)
	if err != nil {
		return nil, &UsageSkip{Layer: QuotaLayerSharedFolder, SubjectUID: folderUID,
			Reason: SkipWalkFailed, Detail: err.Error()}, nil
	}
	// scope 从目录行再取(落账自然键需要它;sharedFolderHostDir 已验过
	// Active,竞态窗口内目录行转墓碑 = skip 事实,不是错误)。
	var scope string
	err = db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		scope, err = opdb.New(sqlite.ReadOnly{Querier: q}).StorageGetActiveSharedFolderSpace(ctx, folderUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errSkipFact(SkipFolderNotActive,
				"folder row left Active between dir resolution and recording")
		}
		return err
	})
	if err != nil {
		var sf *skipFact
		if errors.As(err, &sf) {
			return nil, &UsageSkip{Layer: QuotaLayerSharedFolder, SubjectUID: folderUID,
				Reason: sf.reason, Detail: sf.detail}, nil
		}
		return nil, nil, fmt.Errorf("storage: reload shared folder %s scope for usage: %w", folderUID, err)
	}
	if err := RecordUsage(ctx, db, QuotaLayerSharedFolder, folderUID, scope,
		Usage{Bytes: bytes, ObservedAt: started}); err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return nil, &UsageSkip{Layer: QuotaLayerSharedFolder, SubjectUID: folderUID,
				ScopeUID: scope, Reason: SkipLimitGone,
				Detail: "the quota limit row was deleted while the observation ran"}, nil
		}
		return nil, nil, err
	}
	return &UsageObservation{Layer: QuotaLayerSharedFolder, SubjectUID: folderUID,
		ScopeUID: scope, Dir: dir, Bytes: bytes, ObservedAt: started}, nil, nil
}

// getQuotaRow 按自然键读限额行;缺席 typed NOT_FOUND。
func getQuotaRow(ctx context.Context, q *opdb.Queries, layer QuotaLayer, subjectUID, scopeUID string) (QuotaLimit, error) {
	row, err := q.StorageGetQuotaLimit(ctx, opdb.StorageGetQuotaLimitParams{
		Layer: string(layer), SubjectUid: subjectUID, ScopeUid: scopeUID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return QuotaLimit{}, errs.E(errs.CodeNotFound, "quota limit not found",
			"layer", string(layer), "subjectUid", subjectUID)
	}
	if err != nil {
		return QuotaLimit{}, fmt.Errorf("storage: scan quota limit: %w", err)
	}
	return quotaLimitFromQueryFields(row.Uid, row.Layer, row.SubjectUid, row.ScopeUid,
		row.LimitBytes, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
}

// getUsageRow 读用量行;无行返回 Observed=false(不是错误)。
func getUsageRow(ctx context.Context, q *opdb.Queries, layer QuotaLayer, subjectUID, scopeUID string) (Usage, error) {
	u, _, err := getQuotaUsageState(ctx, q, layer, subjectUID, scopeUID)
	return u, err
}

func getQuotaUsageState(ctx context.Context, q *opdb.Queries, layer QuotaLayer, subjectUID, scopeUID string) (Usage, string, error) {
	row, err := q.StorageGetQuotaUsage(ctx, opdb.StorageGetQuotaUsageParams{
		Layer: string(layer), SubjectUid: subjectUID, ScopeUid: scopeUID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Usage{Observed: false}, "", nil
	}
	if err != nil {
		return Usage{}, "", fmt.Errorf("storage: scan quota usage: %w", err)
	}
	observedAt, err := jsonx.ParseTime(row.ObservedAt)
	if err != nil {
		return Usage{}, "", errsInternal(fmt.Sprintf(
			"storage: quota usage %s/%s has corrupt observed_at %q", subjectUID, scopeUID, row.ObservedAt))
	}
	return Usage{Bytes: row.UsageBytes, ObservedAt: observedAt, Observed: true}, row.UpdatedAt, nil
}

func quotaLimitFromQueryFields(uid, layer, subjectUID, scopeUID string, limitBytes, entityVersion int64,
	created, updated string) (QuotaLimit, error) {
	l := QuotaLimit{
		UID: uid, Layer: layer, SubjectUID: subjectUID, ScopeUID: scopeUID,
		LimitBytes: limitBytes, EntityVersion: entityVersion,
	}
	var err error
	if l.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return QuotaLimit{}, errsInternal(fmt.Sprintf("storage: quota %s has corrupt created_at %q", l.UID, created))
	}
	if l.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return QuotaLimit{}, errsInternal(fmt.Sprintf("storage: quota %s has corrupt updated_at %q", l.UID, updated))
	}
	return l, nil
}

// quotaWithUsageFromQueryRow maps the LEFT JOIN projection; both nullable
// usage columns absent means the quota has never been observed.
func quotaWithUsageFromQueryRow(row opdb.StorageListQuotasWithUsageRow) (QuotaWithUsage, error) {
	l, err := quotaLimitFromQueryFields(row.Uid, row.Layer, row.SubjectUid, row.ScopeUid,
		row.LimitBytes, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return QuotaWithUsage{}, err
	}
	qw := QuotaWithUsage{Quota: l, Usage: Usage{Observed: false}}
	if row.UsageBytes.Valid && row.ObservedAt.Valid {
		at, err := jsonx.ParseTime(row.ObservedAt.String)
		if err != nil {
			return QuotaWithUsage{}, errsInternal(fmt.Sprintf(
				"storage: quota usage %s/%s has corrupt observed_at %q", l.SubjectUID, l.ScopeUID, row.ObservedAt.String))
		}
		qw.Usage = Usage{Bytes: row.UsageBytes.Int64, ObservedAt: at, Observed: true}
	}
	return qw, nil
}

// classifyQuotaConflict 把一次 CAS 零行退出归因到 typed 冲突(storage_spaces.go
// 的 classifyVersionConflict 同款):行不存在 NOT_FOUND;版本不符
// RESOURCE_VERSION_CONFLICT 携带当前版本。
func classifyQuotaConflict(ctx context.Context, q *opdb.Queries, layer QuotaLayer, subjectUID, scopeUID string, expected int64) error {
	cur, err := getQuotaRow(ctx, q, layer, subjectUID, scopeUID)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("storage: reload quota %s/%s: %w", subjectUID, scopeUID, err)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("quota %s/%s changed under the caller: expected entity_version %d, current %d",
			subjectUID, scopeUID, expected, cur.EntityVersion),
		"subjectUid", subjectUID, "scopeUid", scopeUID,
		"expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

// requireOneRow 把 RowsAffected 两段式收敛为一个闸:err 先上抛;n!=1 是
// 内部不变量破坏(调用方把 0 行当冲突分类处理时先判 CodeInternal)。
func requireOneRow(n int64, what string) error {
	if n != 1 {
		return errsInternal(fmt.Sprintf("storage: %s affected %d rows, want 1", what, n))
	}
	return nil
}
