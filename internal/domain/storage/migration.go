package storage

// 显式 Storage Space 迁移(naslo-d3z.2,architecture.md §5.1):
//
//	目标准备 → 数据复制/校验 → 处理写入窗口 → 切换后端绑定 → 验证引用
//
// 「能暂停的 NAS 管理入口暂停;不能证明外部写已停止时保留源并拒绝破坏
// 性切换。稳定产品 ID 可保留,实际后端身份必须更新并确认。」
//
// 状态机与台账纪律:
//   - 一行 space_migrations(v032)= 一次迁移尝试;重试 = 新行,终态行
//     永不复写(行即证据);
//   - 阶段游标 phase 逐段 CAS 前进,每段 typed 语义(下方各 phase 函数
//     的拒绝腿);迁移是长操作,结果对齐三态纪律:RUNNING 在途,
//     SUCCEEDED/FAILED 终态,UNCERTAIN(效应可能已发生而观察证明不了
//     结果)与 COMMIT_UNCERTAIN(切换序列已越过不可回退标记而台账结算
//     未确认)交恢复判定(Adjudicate)——绝不盲结算、绝不盲重试(纪律
//     4/6);
//   - 源永不先毁:全链没有源删除动词;切换前的任何失败都保留源绑定与
//     源数据(红线钉测);切换后的失败保留源数据(旧副本留待显式销毁
//     动词,不在本路径);
//   - 复制校验对齐 sync 的 digest 纪律:复制收据自带读窗口摘要,校验段
//     对目标独立重读比对——不一致即拒绝切换,两串摘要都落台账可回查;
//   - 验证引用对齐 destructive_gate 的 DEVICE_REFERENCED 精神:切换后
//     本空间不得残留指向源的活跃引用;外域引用显式问询,端口失败 =
//     证明不了完整性 = typed 拒绝(fail closed)。
//
// 写入窗口的诚实边界(能测什么/不能测什么):
//   - 能测:NAS 自己的写面台账(活跃上传会话、写面入口在途写)、NAS
//     管理入口的暂停状态、内核可见的打开句柄与挂载表——由装配层实现
//     WriteWindowProbe 端口供给,证据逐条落在行的 note 里;
//   - 不能测:协议直访(SMB/NFS/WebDAV)客户端「将要写」的意图——
//     没有内核级 oplock/lease 证据,「当前无活动」不等于「已停止写」;
//   - 静默证明只覆盖「此刻起停写」,不覆盖「复制读窗关闭以来的窗口」:
//     校验段只比对目标与复制读窗摘要,复制/校验期间落到源的写入对它
//     不可见。因此探针放行后必须在暂停期内对源独立重读一次摘要、与
//     复制读窗摘要比对(naslo-fnrs)——不一致 = 源已带副本之外的数据,
//     typed 拒绝切换(SOURCE_DIGEST_DRIFTED,重试 = 新尝试行重拷一轮,
//     不是重放切换);读不到 = 证明不了无漂移,同一 fail-closed 归宿。
//     「探针放行」与「源摘要未漂移」的合取成立,切换才放行;
//   - 因此证明必须来自显式装配的证据端口;NewFailClosedWriteWindowProbe
//     是默认装配:永远答「证明不了」→ 迁移在写入窗口保留源并拒绝破坏
//     性切换(fail closed,§5.1)。端口缺席连构造都不允许(纪律 7)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 迁移面的 wire 错误码。全部 409 + Blocked:拒绝是决策不是传输错误,
// 重试前必须先让世界回到可证明的状态(§4.1/§4.3)。
const (
	// CodeMigrationWriteWindowOpen:写入窗口不能证明外部写已停止——
	// 源保留,破坏性切换拒绝。解除动作是完成/证明静默,不是重试。
	CodeMigrationWriteWindowOpen errs.Code = "MIGRATION_WRITE_WINDOW_OPEN"
	// CodeMigrationVerifyFailed:复制前后摘要比对不一致——数据分歧
	// 未解释前不得切换绑定(需要人裁决,不是重试项)。
	CodeMigrationVerifyFailed errs.Code = "MIGRATION_VERIFY_FAILED"
	// CodeMigrationNotAdjudicable:恢复判定不接受该行(终态不复活;
	// 同一 migrator 的活跃 runner 持有空间闸,只能对已退出的行按新鲜
	// 观察判定)。
	CodeMigrationNotAdjudicable errs.Code = "MIGRATION_NOT_ADJUDICABLE"
)

func init() {
	errs.Declare(CodeMigrationWriteWindowOpen)
	errs.Define(CodeMigrationWriteWindowOpen, 409, errs.Blocked)
	errs.Declare(CodeMigrationVerifyFailed)
	errs.Define(CodeMigrationVerifyFailed, 409, errs.Blocked)
	errs.Declare(CodeMigrationNotAdjudicable)
	errs.Define(CodeMigrationNotAdjudicable, 409, errs.Blocked)
}

// 迁移拒绝/结算的 typed reason 词汇(UPPER_SNAKE;行 fail_reason 与
// 错误 details["reason"] 逐字上屏)。
const (
	ReasonMigrationWriteWindowNotProven   = "WRITE_WINDOW_NOT_PROVEN"
	ReasonMigrationTargetDigestMismatch   = "TARGET_DIGEST_MISMATCH"
	ReasonMigrationTargetDigestUnreadable = "TARGET_DIGEST_UNREADABLE"
	ReasonMigrationSourceDigestDrifted    = "SOURCE_DIGEST_DRIFTED"
	ReasonMigrationSourceDigestUnreadable = "SOURCE_DIGEST_UNREADABLE"
	ReasonMigrationPrepareFailed          = "PREPARE_EFFECT_FAILED"
	ReasonMigrationPrepareUnproven        = "PREPARE_EFFECT_UNPROVEN"
	ReasonMigrationPrepareUnconfirmed     = "PREPARE_EFFECT_UNCONFIRMED"
	ReasonMigrationPrepareConfirmed       = "PREPARE_EFFECT_CONFIRMED"
	ReasonMigrationPrepareGateRefused     = "PREPARE_GATE_REFUSED"
	ReasonMigrationCopyFailed             = "COPY_FAILED"
	ReasonMigrationCopyUnproven           = "COPY_EFFECT_UNPROVEN"
	ReasonMigrationSwitchNotLanded        = "SWITCH_NOT_LANDED"
	ReasonMigrationSourceNotMounted       = "SOURCE_MOUNT_RECORD_MISSING"
	ReasonMigrationSourceMountAmbiguous   = "SOURCE_MOUNT_AMBIGUOUS"
	ReasonMigrationValidateStaleSourceRef = "SOURCE_REFERENCES_STALE"
	ReasonMigrationValidateUnconfirmed    = "SWITCH_NOT_OBSERVED"
	ReasonMigrationRunClaimed             = "RUN_STILL_CLAIMED"
	ReasonMigrationAbandonedBeforeSwitch  = "ABANDONED_BEFORE_SWITCH"
)

var errMigrationCompletionAudit = errors.New("storage: migration completion audit was not persisted")

// MigrationPhase 是阶段游标词表(冻结;v032 CHECK 钉死)。
type MigrationPhase string

const (
	MigrationPhasePrepare     MigrationPhase = "PREPARE"
	MigrationPhaseCopy        MigrationPhase = "COPY"
	MigrationPhaseVerify      MigrationPhase = "VERIFY"
	MigrationPhaseWriteWindow MigrationPhase = "WRITE_WINDOW"
	MigrationPhaseSwitch      MigrationPhase = "SWITCH"
	MigrationPhaseValidate    MigrationPhase = "VALIDATE"
)

var migrationPhaseVocabulary = map[MigrationPhase]bool{
	MigrationPhasePrepare: true, MigrationPhaseCopy: true, MigrationPhaseVerify: true,
	MigrationPhaseWriteWindow: true, MigrationPhaseSwitch: true, MigrationPhaseValidate: true,
}

// MigrationOutcome 是三态结果词汇(冻结;v032 CHECK 钉死)。UNCERTAIN
// 与 COMMIT_UNCERTAIN 是非终态:交恢复判定,不自动重试、不自动成功。
type MigrationOutcome string

const (
	MigrationOutcomeRunning         MigrationOutcome = "RUNNING"
	MigrationOutcomeSucceeded       MigrationOutcome = "SUCCEEDED"
	MigrationOutcomeFailed          MigrationOutcome = "FAILED"
	MigrationOutcomeUncertain       MigrationOutcome = "UNCERTAIN"
	MigrationOutcomeCommitUncertain MigrationOutcome = "COMMIT_UNCERTAIN"
)

// migrationOpenOutcomes 是占用空间的在途结果集(与 v032 部分唯一索引
// 同源;一处词表,两侧 CHECK/查询手写同形)。
var migrationOpenOutcomes = []MigrationOutcome{
	MigrationOutcomeRunning, MigrationOutcomeUncertain, MigrationOutcomeCommitUncertain,
}

// SpaceMigration 是一条 space_migrations 行(一次迁移尝试的全部证据)。
type SpaceMigration struct {
	UID      string
	SpaceUID string
	Phase    string
	Outcome  string

	// 目标事实(请求 + PREPARE 效应回填)。
	TargetDeviceRef    string
	TargetMajorMinor   string
	TargetFSType       string
	TargetStagingMount string
	TargetFsUUID       string
	TargetWWN          string
	TargetSerial       string

	// 源事实(起跑时钉死;失败路径不丢数据的证据基座)。
	SourceFsUUID         string
	SourceDeviceRef      string
	SourceMajorMinor     string
	SourceMountRecordUID string

	// 摘要证据(复制收据读窗口 vs 校验段独立重读)。
	SourceDigest string
	TargetDigest string

	// typed 拒绝落点。
	FailPhase  string
	FailCode   string
	FailReason string

	// note:写入窗口证据(已暂停入口/不能证明的原因)与结算备注。
	Note string

	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// QuiescenceEvidence 是写入窗口证据端口的结构化回答。Proven=false 是
// 如实回答(证明不了),不是错误;Uncertainties 逐条说明不能证明什么
// (上屏进台账 note)。
type QuiescenceEvidence struct {
	Proven          bool
	PausedEntrances []string // 已暂停的 NAS 管理入口(逐条)
	Uncertainties   []string // 不能证明的逐条原因
}

// WriteWindowProbe 是写入窗口的证据端口(装配层实现;生产实现消费 NAS
// 写面台账与内核可见事实)。诚实边界见文件头:协议直访的「将要写」
// 不可测,证明必须来自显式装配的证据端口。错误 = 证明不了(与
// Proven=false 同一 fail-closed 归宿)。
type WriteWindowProbe interface {
	ProveQuiescent(ctx context.Context, spaceUID string) (QuiescenceEvidence, error)
}

// failClosedWriteWindowProbe 是默认装配:永远如实回答「证明不了」。
// 没有任何证据源被装配时,迁移必须在写入窗口保留源并拒绝破坏性切换
// (§5.1 fail closed;与 create_goals 零能力声明、quota 零 Provider
// 签字同一纪律)。
type failClosedWriteWindowProbe struct{}

func (failClosedWriteWindowProbe) ProveQuiescent(context.Context, string) (QuiescenceEvidence, error) {
	return QuiescenceEvidence{
		Proven: false,
		Uncertainties: []string{
			"no quiescence evidence source is assembled: NAS write-face ledgers cannot prove protocol-direct clients stopped writing",
		},
	}, nil
}

// NewFailClosedWriteWindowProbe 返回默认的 fail-closed 探针(装配层在
// 没有真实证据面时用它接线——迁移如实拒绝,不假装静默)。
func NewFailClosedWriteWindowProbe() WriteWindowProbe { return failClosedWriteWindowProbe{} }

// CopyTreeRequest 是一次复制效应的输入:源根(产品挂载点)与目标根
// (复制期暂挂点)。两侧都是位置,不是身份——身份在各自的文件系统
// UUID 上(绑定/收据)。
type CopyTreeRequest struct {
	SourceRoot string
	TargetRoot string
}

// CopyReceipt 是复制效应的收据。SourceDigest 必须非空:复制窗口读到的
// 内容摘要(与 sync 的 copiedDigest 同纪律——校验只复检实际拷贝的字节);
// 缺席 = 效应不自证,执行面拒绝落账。
type CopyReceipt struct {
	Files        int64
	Bytes        int64
	SourceDigest string
}

// TreeDigest 是对一棵树的独立重读摘要(DigestTree;与 CopyReceipt 的
// 摘要同一算法——比较才成立)。
type TreeDigest struct {
	Files  int64
	Bytes  int64
	Digest string
}

// CopyEngine 是数据复制/校验效应端口(生产实现走装配的复制链;测试用
// 临时目录假后端钉真实复制效应)。实现必须三态诚实:失败且结果不明时
// 返回 typed OPERATION_UNCERTAIN,执行面原样上抛、把行交 UNCERTAIN,
// 绝不重试第二个效应(纪律 4/6)。
type CopyEngine interface {
	CopyTree(ctx context.Context, req CopyTreeRequest) (CopyReceipt, error)
	DigestTree(ctx context.Context, root string) (TreeDigest, error)
}

// MountSwapRequest 是切换段物理换挂的输入:产品路径上卸载源、目标接管。
// fstab 不在本端口:源条撤走 RemoveMount(fstab.remove),目标条走
// RecordMount+SettleMount(fstab.add)——每条 fstab 行恰好被既有记录面
// 触碰一次,不重写 mountpersist 的语义。
type MountSwapRequest struct {
	Path            string
	SourceDeviceRef string
	TargetDeviceRef string
}

// MountSwapReceipt 是换挂收据:必须自带对新挂载事实的观察(目标内核
// 身份出现在产品路径)——效应不自证不收(与格式化收据同一纪律)。
type MountSwapReceipt struct {
	Path             string
	TargetDeviceRef  string
	TargetMajorMinor string
}

// MountSwapEffect 是切换动作的物理卸载/挂载端口(特权 mount/umount 动作
// 归 helper 动作族;本票只定义消费侧端口与语义)。实现必须三态诚实:
// 已发生而证明不了结果时返回 typed OPERATION_UNCERTAIN(行保持在
// COMMIT_UNCERTAIN,交恢复判定)。
type MountSwapEffect interface {
	SwapMount(ctx context.Context, req MountSwapRequest) (MountSwapReceipt, error)
}

// MigrateSpaceRequest 是迁移请求:目标侧与 CreateSingleDiskRequest 同形
// (方案时刻的身份期望,执行面以最新观察重核),外加复制期暂挂点。
type MigrateSpaceRequest struct {
	DeviceMajorMinor  string
	DeviceRef         string
	ExpectedWWN       string
	ExpectedSerial    string
	ExpectedSizeBytes int64
	FSType            string
	// StagingMountPoint 是复制期目标的暂挂点(绝对路径;必须异于产品
	// 挂载点——同点意味着源未卸载就重叠,写窗口失去意义)。
	StagingMountPoint string
	// AdvancedStorage 授权目标为高级准入类设备(usb 等非标准 transport;
	// 证据不可分类的设备同路径——2026-10-21 设备分类裁决第5条)。
	// SharedOwnershipConfirmed 确认共享访问类设备(iscsi/nvme-fabric)的
	// 本机使用归属(裁决第8条)。授权绑定本请求的目标身份(裁决第10条)。
	AdvancedStorage          bool
	SharedOwnershipConfirmed bool
}

// MigrationRun 是迁移执行/判定回合的产出事实(台账行 + 重读的空间与
// 绑定行;写后必观察)。
type MigrationRun struct {
	Migration SpaceMigration
	Space     Space
	Binding   Binding
}

type migrationWriteOptions struct{ audit *ManagementAuditActor }

// MigrationWriteOption carries the authenticated API actor into migration
// authorization and adjudication audit writes.
type MigrationWriteOption func(*migrationWriteOptions)

func WithMigrationAudit(actorUID string) MigrationWriteOption {
	return func(o *migrationWriteOptions) { o.audit = &ManagementAuditActor{ActorUID: actorUID} }
}

type migrationAuditProgress struct {
	audit          *ManagementAuditActor
	authorized     bool
	migrationID    string
	spaceUID       string
	sourceIdentity string
	targetIdentity string
	scopeDigest    string
}

type migrationProgressContextKey struct{}

func migrationProgressFromContext(ctx context.Context) *migrationAuditProgress {
	progress, _ := ctx.Value(migrationProgressContextKey{}).(*migrationAuditProgress)
	return progress
}

// migrationAttemptGate prevents adjudication from racing an active migration
// in this process. Once a runner returns, a durable RUNNING row can be
// adjudicated from fresh host and ledger observations after a crash or an
// audit rollback.
type migrationAttemptGate struct {
	mu     sync.Mutex
	spaces map[string]struct{}
}

func newMigrationAttemptGate() *migrationAttemptGate {
	return &migrationAttemptGate{spaces: make(map[string]struct{})}
}

func (g *migrationAttemptGate) acquire(spaceUID string) func() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.spaces[spaceUID]; ok {
		return nil
	}
	g.spaces[spaceUID] = struct{}{}
	return func() {
		g.mu.Lock()
		delete(g.spaces, spaceUID)
		g.mu.Unlock()
	}
}

type migrationDecisionAudit struct {
	actor          ManagementAuditActor
	evidenceReason string
}

type migrationCommitAudit func(context.Context, *sql.Tx, SpaceMigration, SpaceMigration) error

// SpaceMigrator 编排显式迁移链。全部端口构造期 fail-closed(纪律 7:
// 能力不完整就拒绝,不静默降级——没有证据端口的写入窗口不是可选装饰,
// 是破坏性切换的放行闸)。
type SpaceMigrator struct {
	db    ControlDB
	scans FreshScanSource
	refs  DeviceRefResolver
	// stale 是效应后重观察缝(naslo-m59d,与单盘/冗余链同款):phasePrepare
	// 的格式化效应落盘后经它宣告既有观察全部退休,「写后必观察」必是
	// 效应后采集的新观察;构造期必填——无编译期强制的装配承诺不算缝,
	// NOT_IMPLEMENTED 替身转正时缺装配只会启动失败,不会带病放行。
	stale   ScanInvalidator
	foreign ForeignReferenceSource
	format  FormatEffect
	copy    CopyEngine
	probe   WriteWindowProbe
	swap    MountSwapEffect
	mount   MountApplyOptions
	// gate 是与 create 族共享的进程内串行闸(naslo-lgec):phasePrepare
	// 对目标盘的格式化效应与创建链的 mkfs 是同一破坏性动作族——同盘
	// 并发 create+Migrate 在同一张闸下互斥,不再可能各自消费同一笔
	// COMPLETE 观察而双重格式化(dvd6 缺陷族)。
	gate     *CreateSerialGate
	attempts *migrationAttemptGate
}

// NewSpaceMigrator 装配迁移器;端口缺席或挂载参数不完整是部署错误,
// typed 拒绝。stale(ScanInvalidator)是效应后重观察缝(naslo-m59d):
// 没有它,格式化落盘后的世界拿不到重观察,PREPARE 段的「写后必观察」
// 可被效应前 COMPLETE 冒充。gate 变参(naslo-lgec)语义与
// NewSingleDiskCreator 同规:不传 = 自带私有串行闸(单链内同盘互斥不
// 缺席);显式传入 = 与 create 族共享同一闸实例(装配层把迁移面接到
// 创建族的闸上);显式 nil 是部署错误。
func NewSpaceMigrator(db ControlDB, scans FreshScanSource, refs DeviceRefResolver,
	foreign ForeignReferenceSource, stale ScanInvalidator, format FormatEffect, copyEngine CopyEngine,
	probe WriteWindowProbe, swap MountSwapEffect, mount MountApplyOptions, gate ...*CreateSerialGate) (*SpaceMigrator, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a fresh scan source")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a device ref resolver")
	}
	if foreign == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a foreign reference source; unseen domains are not empty domains")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a scan invalidator; without the post-effect seam the format effect can be confirmed by a pre-effect observation")
	}
	if format == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a format effect")
	}
	if copyEngine == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a copy engine")
	}
	if probe == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a write-window probe; without quiescence evidence the destructive switch must refuse")
	}
	if swap == nil {
		return nil, errs.E(errs.CodeInternal, "storage: migrator requires a mount swap effect")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	serial, err := createGateOrOwn("migrator", gate)
	if err != nil {
		return nil, err
	}
	return &SpaceMigrator{db: db, scans: scans, refs: refs, stale: stale, foreign: foreign,
		format: format, copy: copyEngine, probe: probe, swap: swap, mount: mount, gate: serial,
		attempts: newMigrationAttemptGate()}, nil
}

// SerialGate 暴露本迁移器持有的串行闸(装配观测缝,与创建族同款:装配
// 钉测断言迁移面与 create 族共享同一实例)。
func (m *SpaceMigrator) SerialGate() *CreateSerialGate { return m.gate }

// RebindSpace 是 Managed 空间的显式换绑原语(§5.1「稳定产品 ID 可保留,
// 实际后端身份必须更新并确认」):同一写事务内 CAS space entity_version
// 并替换绑定行强字段。空间行、产品 UID、名称一律不动——换的是后端身份,
// 不是产品身份。External 空间 / 缺绑定行 typed 拒绝。
func RebindSpace(ctx context.Context, db ControlDB, uid string, expectedVersion int64, spec BindingSpec) (Binding, Space, error) {
	spec, err := spec.validate()
	if err != nil {
		return Binding{}, Space{}, err
	}
	var binding Binding
	var space Space
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).RebindStorageSpaceCAS(ctx, opdb.RebindStorageSpaceCASParams{
			UpdatedAt: jsonx.FormatTime(updatedAt), ID: uid, EntityVersion: expectedVersion,
			Management: ManagementManaged,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: rebind space affected %d rows, want 1", n))
			}
			cur, err := getSpace(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload space %s: %w", uid, err)
			}
			if cur.Management != ManagementManaged && cur.EntityVersion == expectedVersion {
				return errs.E(CodeSpaceNotManaged,
					fmt.Sprintf("space %s is %s: rebinding requires a managed space", uid, cur.Management),
					"uid", uid, "management", cur.Management)
			}
			return classifyVersionConflict(ctx, tx, uid, expectedVersion)
		}
		n, err = opdb.New(tx).UpdateStorageSpaceBindingIdentity(ctx, opdb.UpdateStorageSpaceBindingIdentityParams{
			Provider: spec.Provider, FsUuid: spec.FsUUID, Wwn: spec.WWN, Serial: spec.Serial,
			Path: spec.Path, SpaceID: uid,
		})
		if err != nil {
			return fmt.Errorf("storage: rebind space: update binding: %w", err)
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: rebind space binding affected %d rows, want 1", n))
		}
		binding, err = getBinding(ctx, tx, uid)
		if err != nil {
			return err
		}
		space, err = getSpace(ctx, tx, uid)
		if err != nil {
			return err
		}
		if binding.Provider != spec.Provider || binding.FsUUID != spec.FsUUID || binding.WWN != spec.WWN ||
			binding.Serial != spec.Serial || binding.Path != spec.Path || space.EntityVersion != expectedVersion+1 ||
			!space.UpdatedAt.Equal(updatedAt) {
			return errsInternal(fmt.Sprintf("storage: rebound space %s did not persist the accepted identity", uid))
		}
		return nil
	})
	if err != nil {
		return Binding{}, Space{}, err
	}
	return binding, space, nil
}

// GetMigration 按稳定 UID 读一行;缺席 typed NOT_FOUND。
func GetMigration(ctx context.Context, db ControlDB, uid string) (SpaceMigration, error) {
	var out SpaceMigration
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getMigration(ctx, q, uid)
		return err
	})
	return out, err
}

// ListMigrationsBySpace 列出一个空间的全部迁移尝试(老到新,终态行全留
// ——行即证据)。
func ListMigrationsBySpace(ctx context.Context, db ControlDB, spaceUID string) ([]SpaceMigration, error) {
	var out []SpaceMigration
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageMigrationsBySpace(ctx, spaceUID)
		if err != nil {
			return fmt.Errorf("storage: list migrations: %w", err)
		}
		out = []SpaceMigration{}
		for _, row := range rows {
			m, err := migrationFromValues(row.Uid, row.SpaceUid, row.Phase, row.Outcome,
				row.TargetDeviceRef, row.TargetMajorMinor, row.TargetFsType, row.TargetStagingMount,
				row.TargetFsUuid, row.TargetWwn, row.TargetSerial,
				row.SourceFsUuid, row.SourceDeviceRef, row.SourceMajorMinor, row.SourceMountRecordUid,
				row.SourceDigest, row.TargetDigest, row.FailPhase, row.FailCode, row.FailReason, row.Note,
				row.EntityVersion, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func getMigration(ctx context.Context, q sqlite.Querier, uid string) (SpaceMigration, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageMigration(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return SpaceMigration{}, errs.E(errs.CodeNotFound, "migration attempt not found")
	}
	if err != nil {
		return SpaceMigration{}, fmt.Errorf("storage: get migration: %w", err)
	}
	return migrationFromValues(row.Uid, row.SpaceUid, row.Phase, row.Outcome,
		row.TargetDeviceRef, row.TargetMajorMinor, row.TargetFsType, row.TargetStagingMount,
		row.TargetFsUuid, row.TargetWwn, row.TargetSerial,
		row.SourceFsUuid, row.SourceDeviceRef, row.SourceMajorMinor, row.SourceMountRecordUid,
		row.SourceDigest, row.TargetDigest, row.FailPhase, row.FailCode, row.FailReason, row.Note,
		row.EntityVersion, row.CreatedAt, row.UpdatedAt)
}

func migrationFromValues(uid, spaceUID, phase, outcome,
	targetDeviceRef, targetMajorMinor, targetFSType, targetStagingMount,
	targetFsUUID, targetWWN, targetSerial,
	sourceFsUUID, sourceDeviceRef, sourceMajorMinor, sourceMountRecordUID,
	sourceDigest, targetDigest, failPhase, failCode, failReason, note string,
	entityVersion int64, created, updated string) (SpaceMigration, error) {
	m := SpaceMigration{UID: uid, SpaceUID: spaceUID, Phase: phase, Outcome: outcome,
		TargetDeviceRef: targetDeviceRef, TargetMajorMinor: targetMajorMinor, TargetFSType: targetFSType,
		TargetStagingMount: targetStagingMount, TargetFsUUID: targetFsUUID, TargetWWN: targetWWN,
		TargetSerial: targetSerial, SourceFsUUID: sourceFsUUID, SourceDeviceRef: sourceDeviceRef,
		SourceMajorMinor: sourceMajorMinor, SourceMountRecordUID: sourceMountRecordUID,
		SourceDigest: sourceDigest, TargetDigest: targetDigest, FailPhase: failPhase, FailCode: failCode,
		FailReason: failReason, Note: note, EntityVersion: entityVersion}
	var err error
	if m.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return SpaceMigration{}, errsInternal(fmt.Sprintf("storage: migration %s has corrupt created_at %q", m.UID, created))
	}
	if m.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return SpaceMigration{}, errsInternal(fmt.Sprintf("storage: migration %s has corrupt updated_at %q", m.UID, updated))
	}
	return m, nil
}

func sameSpaceMigration(want, got SpaceMigration) bool {
	return want.UID == got.UID && want.SpaceUID == got.SpaceUID && want.Phase == got.Phase && want.Outcome == got.Outcome &&
		want.TargetDeviceRef == got.TargetDeviceRef && want.TargetMajorMinor == got.TargetMajorMinor &&
		want.TargetFSType == got.TargetFSType && want.TargetStagingMount == got.TargetStagingMount &&
		want.TargetFsUUID == got.TargetFsUUID && want.TargetWWN == got.TargetWWN && want.TargetSerial == got.TargetSerial &&
		want.SourceFsUUID == got.SourceFsUUID && want.SourceDeviceRef == got.SourceDeviceRef &&
		want.SourceMajorMinor == got.SourceMajorMinor && want.SourceMountRecordUID == got.SourceMountRecordUID &&
		want.SourceDigest == got.SourceDigest && want.TargetDigest == got.TargetDigest &&
		want.FailPhase == got.FailPhase && want.FailCode == got.FailCode && want.FailReason == got.FailReason &&
		want.Note == got.Note && want.EntityVersion == got.EntityVersion &&
		want.CreatedAt.Equal(got.CreatedAt) && want.UpdatedAt.Equal(got.UpdatedAt)
}

// createMigrationRow 落一条新尝试行(phase=PREPARE, outcome=RUNNING,
// 源事实钉死)。一个空间至多一条在途尝试(v032 部分唯一索引;
// MapUnique → ALREADY_EXISTS)。
func createMigrationRow(ctx context.Context, db ControlDB, row SpaceMigration) (SpaceMigration, error) {
	row.UID = ids.NewUID("smig-")
	row.Phase = string(MigrationPhasePrepare)
	row.Outcome = string(MigrationOutcomeRunning)
	now := time.Now().UTC()
	row.CreatedAt = now
	row.UpdatedAt = now
	row.EntityVersion = 1
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertStorageMigration(ctx, opdb.InsertStorageMigrationParams{
			ID: row.UID, SpaceUid: row.SpaceUID, Phase: row.Phase, Outcome: row.Outcome,
			TargetDeviceRef: row.TargetDeviceRef, TargetMajorMinor: row.TargetMajorMinor,
			TargetFsType: row.TargetFSType, TargetStagingMount: row.TargetStagingMount,
			TargetFsUuid: row.TargetFsUUID, TargetWwn: row.TargetWWN, TargetSerial: row.TargetSerial,
			SourceFsUuid: row.SourceFsUUID, SourceDeviceRef: row.SourceDeviceRef,
			SourceMajorMinor: row.SourceMajorMinor, SourceMountRecordUid: row.SourceMountRecordUID,
			SourceDigest: row.SourceDigest, TargetDigest: row.TargetDigest,
			FailPhase: row.FailPhase, FailCode: row.FailCode, FailReason: row.FailReason, Note: row.Note,
			EntityVersion: row.EntityVersion, CreatedAt: jsonx.FormatTime(row.CreatedAt), UpdatedAt: jsonx.FormatTime(row.UpdatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("space %s already carries an open migration attempt", row.SpaceUID))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: insert migration affected %d rows, want 1", n))
		}
		persisted, err := getMigration(ctx, tx, row.UID)
		if err != nil {
			return fmt.Errorf("storage: observe inserted migration: %w", err)
		}
		if !sameSpaceMigration(row, persisted) {
			return errsInternal(fmt.Sprintf("storage: inserted migration %s did not persist the accepted values", row.UID))
		}
		return nil
	})
	if err != nil {
		return SpaceMigration{}, err
	}
	return row, nil
}

// saveMigration 以 entity_version CAS 前进一行:mut 在内存副本上改字段,
// 落库零行退出 = 并发移动,typed RESOURCE_VERSION_CONFLICT 并回传当前
// 版本(§4.3)。返回重读后的行(写后必观察)。
func saveMigration(ctx context.Context, db ControlDB, expected SpaceMigration, mut func(*SpaceMigration), audit ...migrationCommitAudit) (SpaceMigration, error) {
	updated := expected
	if mut != nil {
		mut(&updated)
	}
	updatedAt := time.Now().UTC()
	updated.EntityVersion = expected.EntityVersion + 1
	updated.UpdatedAt = updatedAt
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SaveStorageMigrationCAS(ctx, opdb.SaveStorageMigrationCASParams{
			Phase: updated.Phase, Outcome: updated.Outcome, TargetFsUuid: updated.TargetFsUUID,
			TargetWwn: updated.TargetWWN, TargetSerial: updated.TargetSerial,
			SourceDigest: updated.SourceDigest, TargetDigest: updated.TargetDigest,
			FailPhase: updated.FailPhase, FailCode: updated.FailCode, FailReason: updated.FailReason,
			Note: updated.Note, UpdatedAt: jsonx.FormatTime(updatedAt), ID: updated.UID,
			EntityVersion: expected.EntityVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: save migration affected %d rows, want 1", n))
			}
			cur, err := getMigration(ctx, tx, expected.UID)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload migration %s: %w", expected.UID, err)
			}
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("migration %s changed under the caller: expected entity_version %d, current %d",
					expected.UID, expected.EntityVersion, cur.EntityVersion),
				"uid", expected.UID,
				"expectedVersion", fmt.Sprint(expected.EntityVersion),
				"currentVersion", fmt.Sprint(cur.EntityVersion))
		}
		persisted, err := getMigration(ctx, tx, updated.UID)
		if err != nil {
			return fmt.Errorf("storage: observe saved migration: %w", err)
		}
		if !sameSpaceMigration(updated, persisted) {
			return errsInternal(fmt.Sprintf("storage: saved migration %s did not persist the accepted values", updated.UID))
		}
		if len(audit) > 1 {
			return errsInternal("storage: save migration received multiple audit commit hooks")
		}
		if len(audit) == 1 && audit[0] != nil {
			if err := audit[0](ctx, tx, expected, persisted); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return SpaceMigration{}, err
	}
	return updated, nil
}

func migrationCompletionCommit(progress *migrationAuditProgress) migrationCommitAudit {
	return func(ctx context.Context, tx *sql.Tx, prior, persisted SpaceMigration) error {
		if progress == nil || !progress.authorized || progress.audit == nil {
			return nil
		}
		if persisted.Outcome != string(MigrationOutcomeSucceeded) && persisted.Outcome != string(MigrationOutcomeFailed) {
			return nil
		}
		if prior.Outcome == string(MigrationOutcomeSucceeded) || prior.Outcome == string(MigrationOutcomeFailed) {
			return nil
		}
		result := auditMigrationOutcome(persisted.Outcome)
		details := map[string]string{
			"phase":           "completed",
			"migration_id":    persisted.UID,
			"source_identity": progress.sourceIdentity,
			"target_identity": progress.targetIdentity,
			"scope_digest":    progress.scopeDigest,
			"migration_phase": persisted.Phase,
			"outcome":         persisted.Outcome,
		}
		if result != "OK" {
			if strings.TrimSpace(persisted.FailReason) == "" {
				return fmt.Errorf("%w: terminal migration %s has no persisted reason", errMigrationCompletionAudit, persisted.UID)
			}
			details["reason"] = persisted.FailReason
		}
		if err := appendStorageManagementAuditOnceTx(ctx, tx, *progress.audit,
			auditActionStorageMigrate, result, progress.spaceUID, details); err != nil {
			return fmt.Errorf("%w: %v", errMigrationCompletionAudit, err)
		}
		return nil
	}
}

// codeOf 取错误的 wire 码文本(nil = 空标记;非 errs 错误按 INTERNAL)。
func codeOf(err error) string {
	if err == nil {
		return ""
	}
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return string(errs.CodeInternal)
}

// joinNote 追加一条备注(逗号连接;note 承载写入窗口证据与结算备注)。
func joinNote(note, add string) string {
	if note == "" {
		return add
	}
	return note + "," + add
}

// Migrate 执行一次显式迁移(同步链,阶段游标逐段落账)。前提拒绝零行
// (无尝试行);行存在后的拒绝/不确定都落台账(行即证据)。返回前重读
// 空间/绑定(写后必观察)。
//
// 阶段序(§5.1):目标准备 → 数据复制/校验 → 处理写入窗口 → 切换后端
// 绑定 → 验证引用。切换段先落 COMMIT_UNCERTAIN 标记再动挂载事实——
// 标记之后的任何中断交恢复判定(Adjudicate)按观察结算。
func (m *SpaceMigrator) Migrate(ctx context.Context, spaceUID string, req MigrateSpaceRequest, options ...MigrationWriteOption) (result MigrationRun, retErr error) {
	var writeOpts migrationWriteOptions
	for _, option := range options {
		if option != nil {
			option(&writeOpts)
		}
	}
	releaseAttempt := m.attempts.acquire(spaceUID)
	if releaseAttempt == nil {
		return MigrationRun{}, errs.E(errs.CodeOperationInProgress,
			fmt.Sprintf("storage: space %s already has a migration attempt in this process", spaceUID),
			"reason", ReasonMigrationRunClaimed, "uid", spaceUID)
	}
	defer releaseAttempt()
	progress := &migrationAuditProgress{audit: writeOpts.audit, spaceUID: spaceUID}
	ctx = context.WithValue(ctx, migrationProgressContextKey{}, progress)
	defer func() {
		if !progress.authorized || progress.audit == nil || progress.migrationID == "" {
			return
		}
		settled, err := GetMigration(ctx, m.db, progress.migrationID)
		if err != nil {
			retErr = errs.E(errs.CodeOperationUncertain,
				"storage: migration authorization persisted but final outcome could not be observed",
				"reason", "MIGRATION_OUTCOME_NOT_OBSERVED")
			return
		}
		result.Migration = settled
		if !errors.Is(retErr, errMigrationCompletionAudit) {
			return
		}
		if settled.Outcome != string(MigrationOutcomeRunning) && settled.Outcome != string(MigrationOutcomeCommitUncertain) {
			retErr = fmt.Errorf("storage: completion audit failed after terminal row unexpectedly persisted: %w", errMigrationCompletionAudit)
			return
		}
		facts, factsErr := m.runFacts(ctx, settled)
		if factsErr != nil {
			uncertain := errs.E(errs.CodeOperationUncertain,
				"storage: completion audit failed and migration facts could not be observed",
				"reason", "COMPLETION_AUDIT_NOT_PERSISTED")
			retErr = fmt.Errorf("%w (readback: %v)", uncertain, factsErr)
			return
		}
		facts.Migration.Outcome = string(MigrationOutcomeUncertain)
		facts.Migration.FailPhase = settled.Phase
		facts.Migration.FailCode = string(errs.CodeOperationUncertain)
		facts.Migration.FailReason = "COMPLETION_AUDIT_NOT_PERSISTED"
		result = facts
		retErr = nil
	}()
	// (0) 请求词形:全部在效应之前拒绝(SCHEMA_INVALID 是调用方错误)。
	deviceRef, err := normalizeDeviceRef(req.DeviceRef)
	if err != nil {
		return MigrationRun{}, err
	}
	staging, err := normalizeMountPath(req.StagingMountPoint)
	if err != nil {
		return MigrationRun{}, err
	}
	if !validDeviceString(req.DeviceMajorMinor) {
		return MigrationRun{}, errs.E(errs.CodeSchemaInvalid,
			"migration target must be a major:minor kernel identity",
			"field", "deviceMajorMinor", "deviceMajorMinor", req.DeviceMajorMinor)
	}
	if !helper.FstabFSTypeAllowed(req.FSType) || helper.BlindMountForbidden(req.FSType) {
		return MigrationRun{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("space migration does not offer fsType %q (outside the fstab closed vocabulary, or blind-mount forbidden)", req.FSType),
			"field", "fsType", "fsType", req.FSType)
	}
	// (1) 空间与绑定:Managed 才有可迁移的后端身份。
	space, err := GetSpace(ctx, m.db, spaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	binding, err := GetBinding(ctx, m.db, spaceUID)
	if errs.Is(err, errs.CodeNotFound) {
		return MigrationRun{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s carries no backend binding: nothing to migrate", spaceUID),
			"uid", spaceUID)
	}
	if err != nil {
		return MigrationRun{}, err
	}
	if space.Management != ManagementManaged {
		return MigrationRun{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: migrating requires a managed space", spaceUID, space.Management),
			"uid", spaceUID, "management", space.Management)
	}
	// 暂挂点与产品挂载点必须互为不相交的根(naslo-lgec,照创建面
	// normalizeSpaceMountPath 的前缀钉法):相等之外,产品挂载点之内
	// 的嵌套暂挂点让复制读窗读到自己的写入,包住产品路径的暂挂点让
	// 写入窗口「先卸源再挂目标」失去意义——嵌套一律 typed 拒绝。
	if err := requireDisjointMountPaths(staging, binding.Path); err != nil {
		return MigrationRun{}, err
	}
	// (2) 新鲜观察 + 源定位(绑定强字段 → 身份决策表,与销毁预检同一张表;
	// 旧的定位事实不授权新的迁移,执行面重新核对)。
	scan, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return MigrationRun{}, err
	}
	// 证据集与观察全向量一一对应(下标同序):身份判定的 Matches 索引
	// 输入证据切片(naslo-lgec),下方源定位据此按下标取回匹配的那一行。
	// 行源是全设备行(分区行在内)——绑定文件系统可能坐在分区上,只喂
	// 顶层候选行对分区锚定的源结构性失明(naslo-gf3e)。
	rows := scanDeviceRows(scan)
	evidences := make([]IdentityEvidence, 0, len(rows))
	for _, row := range rows {
		evidences = append(evidences, EvidenceFromObservedDevice(row))
	}
	var locations []LocationEvidence
	for _, mt := range scan.Mounts {
		locations = append(locations, LocationEvidence{Device: mt.Device, Path: mt.MountPoint})
	}
	coverage := CoveragePartial
	if scan.Coverage == DeviceCoverageComplete {
		coverage = CoverageComplete
	}
	verdict := EvaluateIdentity(IdentityInput{
		Expected:     IdentityEvidence{FSUUID: binding.FsUUID, WWN: binding.WWN, Serial: binding.Serial},
		ExpectedPath: binding.Path,
		Evidences:    evidences,
		Locations:    locations,
		Coverage:     coverage,
	})
	var source ObservedDevice
	switch verdict.Decision {
	case IdentityVerified:
		source = rows[verdict.Matches[0]]
	case IdentityMissing:
		if verdict.Provisional {
			return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"the bound filesystem of space %s cannot be confirmed: %s", spaceUID, joinReasons(verdict.Reasons))
		}
		return MigrationRun{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"the bound filesystem of space %s is absent from complete observation: %s",
			spaceUID, joinReasons(verdict.Reasons))
	default:
		return MigrationRun{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("space %s does not verify against a single device (%s): %s",
				spaceUID, verdict.Decision, joinReasons(verdict.Reasons)),
			"reason", ReasonGateIdentityFieldsChanged, "decision", string(verdict.Decision),
			"reasons", joinReasons(verdict.Reasons))
	}
	// (2.5) 串行闸(naslo-lgec 目标键;naslo-jl8k 并入源键):目标设备键
	//     与源成员键(上方身份判定定位出的源设备 major:minor——迁移源
	//     恒为单设备,多设备绑定在(2)即被身份判定拒绝)一次性原子 try
	//     占用,与 create 族/销毁链同一张装配闸、同一 busy 语义(typed
	//     OPERATION_IN_PROGRESS,零效应、零台账——占用先于迁移行创建)。
	//     占用点在源定位之后是结构性的(与销毁链 Destroy 的 (2.5) 同理,
	//     create_gate.go 的「词形之后、观察消费之前占用」对迁移面不可
	//     达):源键只存在于绑定锚定身份判定所消费的同一笔观察里,被拒
	//     者比创建族多付一次观察。迁移整段(格式化/复制/校验/切换/验证)
	//     持有{目标∪源}:并发 create 的 mkfs 与 phasePrepare 格式化同盘
	//     互斥(dvd6 缺陷族)之外,销毁链的成员集键(=源盘)在飞互斥——
	//     否则交错序列「销毁预检装载引用(无迁移行)→迁移落行进入复制→
	//     销毁占源盘键、越过 loadDeviceReferences 的开放迁移行防线
	//     umount+wipe 源盘」与迁移复制读窗并发(naslo-jl8k);同一源上的
	//     第二个迁移同样在此被拒。键在链出口释放(含 panic 路径),前一
	//     请求结束后的串行重放不受影响(create_gate.go 同款)。
	release, err := m.gate.Acquire([]string{req.DeviceMajorMinor, source.MajorMinor})
	if err != nil {
		return MigrationRun{}, err
	}
	defer release()
	// (3) 源 APPLIED 挂载记录:源必须经 NAS 挂载在产品路径——不经 NAS
	// 管理的源没有有意义的写入窗口,也没有可撤的挂载归属。
	records, err := ListMountRecords(ctx, m.db)
	if err != nil {
		return MigrationRun{}, err
	}
	var sourceRecord MountRecord
	var sourceFound bool
	for _, r := range records {
		if r.SpaceID != spaceUID || r.State != MountStateApplied || r.MountPoint != binding.Path {
			continue
		}
		key, class, rerr := resolveMountRef(ctx, m.refs, r)
		if class == mountRefUnreadable {
			return MigrationRun{}, fmt.Errorf("storage: resolve mount ref %s: %w", r.UID, rerr)
		}
		if class == mountRefResolved && key == source.MajorMinor {
			if sourceFound {
				return MigrationRun{}, errs.E(CodeDeviceIdentityMismatch,
					fmt.Sprintf("space %s carries multiple applied mount records resolving to %s", spaceUID, source.MajorMinor),
					"reason", ReasonMigrationSourceMountAmbiguous)
			}
			sourceRecord, sourceFound = r, true
		}
	}
	if !sourceFound {
		return MigrationRun{}, gateRefuse(errs.CodeNotFound, ReasonMigrationSourceNotMounted,
			"space %s has no applied mount record for the source device at %s: a source outside NAS-managed mounts has no meaningful write window",
			spaceUID, binding.Path)
	}
	// (4) 落尝试行:源事实钉死。从此刻起一切拒绝/不确定都落终态或
	// 非终态行——行即证据,重试 = 新行。
	row, err := createMigrationRow(ctx, m.db, SpaceMigration{
		SpaceUID:             spaceUID,
		TargetDeviceRef:      deviceRef,
		TargetMajorMinor:     req.DeviceMajorMinor,
		TargetFSType:         req.FSType,
		TargetStagingMount:   staging,
		TargetWWN:            req.ExpectedWWN,
		TargetSerial:         req.ExpectedSerial,
		SourceFsUUID:         binding.FsUUID,
		SourceDeviceRef:      sourceRecord.Device,
		SourceMajorMinor:     source.MajorMinor,
		SourceMountRecordUID: sourceRecord.UID,
	})
	if err != nil {
		return MigrationRun{}, err
	}
	// (5-8) 准备 → 复制 → 校验 → 写入窗口(任一拒绝/不确定:行已落,
	// 错误逐字上抛)。
	progress.migrationID = row.UID
	if err := m.phasePrepare(ctx, &row, req, scan, progress); err != nil {
		return MigrationRun{Migration: row}, err
	}
	if err := m.phaseCopy(ctx, &row, binding.Path); err != nil {
		return MigrationRun{Migration: row}, err
	}
	if err := m.phaseVerify(ctx, &row); err != nil {
		return MigrationRun{Migration: row}, err
	}
	if err := m.phaseWriteWindow(ctx, &row, binding.Path); err != nil {
		return MigrationRun{Migration: row}, err
	}
	// (9) 切换(越过不可回退标记;行保持 COMMIT_UNCERTAIN 直到结算)。
	if err := m.phaseSwitch(ctx, &row, binding, sourceRecord); err != nil {
		return MigrationRun{Migration: row}, err
	}
	// (10) 验证引用 + 结算。
	return m.phaseValidate(ctx, &row)
}

// advance 是 saveMigration 的指针包装:落库成功后把重读行写回。
func (m *SpaceMigrator) advance(ctx context.Context, row *SpaceMigration, mut func(*SpaceMigration)) error {
	var hooks []migrationCommitAudit
	if progress := migrationProgressFromContext(ctx); progress != nil {
		hooks = append(hooks, migrationCompletionCommit(progress))
	}
	nr, err := saveMigration(ctx, m.db, *row, mut, hooks...)
	if err != nil {
		return err
	}
	*row = nr
	return nil
}

func migrationAdjudicationCommit(actor ManagementAuditActor, evidenceReason string) migrationCommitAudit {
	return func(ctx context.Context, tx *sql.Tx, prior, persisted SpaceMigration) error {
		if persisted.Outcome != string(MigrationOutcomeSucceeded) && persisted.Outcome != string(MigrationOutcomeFailed) {
			return errsInternal("storage: adjudication audit requires a committed terminal migration outcome")
		}
		if evidenceReason == "" {
			return errsInternal("storage: adjudication audit requires a structured evidence reason")
		}
		return appendStorageManagementAuditOnceTx(ctx, tx, actor, auditActionStorageMigrationAdjudicate, "OK", prior.UID,
			map[string]string{
				"migration_id":    persisted.UID,
				"prior_outcome":   prior.Outcome,
				"outcome":         persisted.Outcome,
				"evidence_reason": evidenceReason,
			})
	}
}

func (m *SpaceMigrator) recordOutcomeAdjudication(ctx context.Context, row *SpaceMigration, outcome MigrationOutcome,
	reason, note string, actor *ManagementAuditActor, cause error) error {
	mut := func(mm *SpaceMigration) {
		mm.Outcome = string(outcome)
		mm.FailPhase = mm.Phase
		mm.FailCode = codeOf(cause)
		mm.FailReason = reason
		if note != "" {
			mm.Note = joinNote(mm.Note, note)
		}
	}
	var hooks []migrationCommitAudit
	if actor != nil {
		hooks = append(hooks, migrationAdjudicationCommit(*actor, reason))
	}
	nr, err := saveMigration(ctx, m.db, *row, mut, hooks...)
	if err != nil {
		if cause == nil {
			return err
		}
		return fmt.Errorf("%w (recording the adjudication failed: %v)", cause, err)
	}
	*row = nr
	return cause
}

func (m *SpaceMigrator) advanceAdjudication(ctx context.Context, row *SpaceMigration, mut func(*SpaceMigration), actor *ManagementAuditActor, evidenceReason string) error {
	var hooks []migrationCommitAudit
	if actor != nil {
		hooks = append(hooks, migrationAdjudicationCommit(*actor, evidenceReason))
	}
	nr, err := saveMigration(ctx, m.db, *row, mut, hooks...)
	if err != nil {
		return err
	}
	*row = nr
	return nil
}

// recordOutcome 把一次 typed 结果(FAILED/UNCERTAIN/COMMIT_UNCERTAIN 标记)
// 落到台账并返回原始原因;落账失败时原因仍返回、落账失败并入错误
// (两个事实都不吞)。cause 为 nil = 纯标记(如 COMMIT_UNCERTAIN)。
func (m *SpaceMigrator) recordOutcome(ctx context.Context, row *SpaceMigration, outcome MigrationOutcome, reason, note string, cause error) error {
	return m.recordOutcomeWith(ctx, row, outcome, reason, note, cause, nil)
}

// recordOutcomeWith 是 recordOutcome 的扩展形:extra 在同一次落账里追加
// 字段(如校验不一致时把目标摘要一并落台账——证据可回查)。
func (m *SpaceMigrator) recordOutcomeWith(ctx context.Context, row *SpaceMigration, outcome MigrationOutcome, reason, note string, cause error, extra func(*SpaceMigration)) error {
	var hooks []migrationCommitAudit
	if progress := migrationProgressFromContext(ctx); progress != nil {
		hooks = append(hooks, migrationCompletionCommit(progress))
	}
	nr, serr := saveMigration(ctx, m.db, *row, func(mm *SpaceMigration) {
		mm.Outcome = string(outcome)
		mm.FailPhase = mm.Phase
		mm.FailCode = codeOf(cause)
		mm.FailReason = reason
		if note != "" {
			mm.Note = joinNote(mm.Note, note)
		}
		if extra != nil {
			extra(mm)
		}
	}, hooks...)
	if serr != nil {
		if errors.Is(serr, errMigrationCompletionAudit) {
			return serr
		}
		if cause == nil {
			return serr
		}
		return fmt.Errorf("%w (recording the outcome failed: %v)", cause, serr)
	}
	*row = nr
	return cause
}

// phasePrepare 目标准备:目标过 FORMAT 闸(空白盘四拒腿,任何引用不豁免)
// → 格式化效应(恰好一次)→ 写后必观察(收据身份必须被最新观察确认;
// 证明不了 = UNCERTAIN,绝不结算成已准备)。
func (m *SpaceMigrator) phasePrepare(ctx context.Context, row *SpaceMigration, req MigrateSpaceRequest, scan *CommittedScan, progress *migrationAuditProgress) error {
	refs, err := loadDeviceReferences(ctx, m.db, m.refs, "")
	if err != nil {
		return err
	}
	// 豁免本迁移自身的在途行(naslo-pn43):它指向的目标盘正是本次
	// phasePrepare 要格式化的对象,那是本迁移的工作事实,不是引用。
	refs.ExcludeMigrationUID = row.UID
	refKey, err := m.refs.ResolveDeviceRef(ctx, row.TargetDeviceRef)
	if err != nil {
		return fmt.Errorf("storage: resolve target ref %s: %w", row.TargetDeviceRef, err)
	}
	if _, err := CheckDestructiveTargetVerdict(GateInput{
		Verb: GateFormat,
		Expected: DeviceExpectation{
			MajorMinor: row.TargetMajorMinor, DeviceRef: row.TargetDeviceRef,
			WWN: row.TargetWWN, Serial: row.TargetSerial, SizeBytes: req.ExpectedSizeBytes,
			Blank: true,
		},
		Scan:           scan,
		ResolvedRefKey: refKey,
		References:     refs,
		Authorization: DeviceAuthorization{
			Advanced:                 req.AdvancedStorage,
			SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
		},
	}); err != nil {
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareGateRefused, "", err)
	}
	// 格式化效应的证据同创建链:取闸运行所依据的最新观察(闸已确证目标
	// 在场且身份一致)。
	target, _, targetFound := findJudgedDevice(scan, row.TargetMajorMinor)
	if !targetFound {
		err := gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"device %s vanished between the gate and the format effect", row.TargetMajorMinor)
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareGateRefused, "", err)
	}
	if progress != nil && progress.audit != nil {
		// 源身份在授权观察的全向量里找(分区锚定的源不在判定候选集,
		// findJudgedDevice 对它结构性失明,naslo-gf3e)。
		source, sourceFound := findDeviceRow(scan, row.SourceMajorMinor)
		if !sourceFound {
			return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareGateRefused, "",
				errs.E(errs.CodeObservationStale, "storage: source identity is absent from the migration authorization observation", "reason", ReasonMigrationPrepareGateRefused))
		}
		progress.sourceIdentity, err = storageAuditDeviceIdentity(source)
		if err != nil {
			return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareGateRefused, "", err)
		}
		progress.targetIdentity, err = storageAuditDeviceIdentity(target)
		if err != nil {
			return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareGateRefused, "", err)
		}
		progress.scopeDigest = storageMigrationScopeDigest(row.SpaceUID)
		details := map[string]string{
			"phase":           "authorized",
			"migration_id":    row.UID,
			"source_identity": progress.sourceIdentity,
			"target_identity": progress.targetIdentity,
			"scope_digest":    progress.scopeDigest,
		}
		err := m.db.Mutate(ctx, func(tx *sql.Tx) error {
			return appendStorageManagementAuditOnceTx(ctx, tx, *progress.audit,
				auditActionStorageMigrate, "OK", progress.spaceUID, details)
		})
		if err != nil {
			cause := fmt.Errorf("storage: persist migration authorization before target preparation: %w", err)
			if recordErr := m.recordOutcome(ctx, row, MigrationOutcomeFailed, "MIGRATION_AUTHORIZATION_NOT_PERSISTED", "", cause); recordErr != nil {
				return recordErr
			}
			return cause
		}
		progress.authorized = true
	}
	receipt, err := m.format.FormatDevice(ctx, FormatRequest{
		DeviceRef:  row.TargetDeviceRef,
		FSType:     row.TargetFSType,
		MajorMinor: row.TargetMajorMinor,
		Serial:     target.Serial,
		SizeBytes:  target.SizeBytes,
	})
	if err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			return m.recordOutcome(ctx, row, MigrationOutcomeUncertain, ReasonMigrationPrepareUnproven, "", err)
		}
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareFailed, "", err)
	}
	if receipt.FSUUID == "" {
		err := errs.E(errs.CodeInternal,
			"format effect did not report the new filesystem identity; refusing to settle on an unobserved receipt",
			"deviceRef", row.TargetDeviceRef)
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareFailed, "", err)
	}
	if err := m.advance(ctx, row, func(mm *SpaceMigration) { mm.TargetFsUUID = receipt.FSUUID }); err != nil {
		return err
	}
	// 写后必观察:效应已改变世界——先经 ScanInvalidator 宣告既有观察全部
	// 退休(naslo-m59d 缝,与单盘链 create_disk 同形),再取新鲜观察。
	// 水位线同时是域级兜底钉:拿到的观察若采集不晚于水位线(观察面实现
	// 不诚实,或配额内合并了效应进行中的扫描),一律 typed 拒——「复用
	// 效应前观察」确认新 fs 的路径全部堵死,确认谓词不再有陈旧世界可借。
	watermark := m.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		err := gateRefuse(errs.CodeObservationStale, ReasonMigrationPrepareUnconfirmed,
			"post-format observation was not collected after the format effect (waterline %s); the pre-effect world cannot confirm fs %q on device %s; the attempt stays UNCERTAIN for adjudication",
			watermark.Format(time.RFC3339), receipt.FSUUID, row.TargetMajorMinor)
		return m.recordOutcome(ctx, row, MigrationOutcomeUncertain, ReasonMigrationPrepareUnconfirmed, "", err)
	}
	// 刚诞生的文件系统身份要经 udev 传播窗才对 lsblk 可解析(与创建/销毁
	// 链同一有界重观察窗,confirmPostEffectScan:每次推进都是真实的重观察,
	// 不是 sleep 等待):窗口耗尽仍不认账才按结果不明拒绝——绝不重试效应。
	scan2, confirmed, err := confirmPostEffectScan(ctx, m.scans, m.stale, scan2,
		func(s *CommittedScan) bool {
			d, _, ok := findJudgedDevice(s, row.TargetMajorMinor)
			return ok && d.UUID == receipt.FSUUID && d.Fstype == receipt.FSType
		})
	if err != nil {
		return err
	}
	if !confirmed {
		err := gateRefuse(errs.CodeObservationStale, ReasonMigrationPrepareUnconfirmed,
			"post-format observation does not confirm fs %q on device %s; the attempt stays UNCERTAIN for adjudication",
			receipt.FSUUID, row.TargetMajorMinor)
		return m.recordOutcome(ctx, row, MigrationOutcomeUncertain, ReasonMigrationPrepareUnconfirmed, "", err)
	}
	dev, _, _ := findJudgedDevice(scan2, row.TargetMajorMinor)
	if progress != nil && progress.audit != nil {
		progress.targetIdentity, err = storageAuditDeviceIdentity(dev)
		if err != nil {
			return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationPrepareUnconfirmed, "", err)
		}
	}
	return m.advance(ctx, row, func(mm *SpaceMigration) { mm.Phase = string(MigrationPhaseCopy) })
}

// phaseCopy 数据复制:复制效应恰好一次;收据必须自带读窗口摘要
// (与 sync 的 copiedDigest 同纪律——校验只复检实际拷贝的字节)。
func (m *SpaceMigrator) phaseCopy(ctx context.Context, row *SpaceMigration, sourceRoot string) error {
	receipt, err := m.copy.CopyTree(ctx, CopyTreeRequest{SourceRoot: sourceRoot, TargetRoot: row.TargetStagingMount})
	if err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			return m.recordOutcome(ctx, row, MigrationOutcomeUncertain, ReasonMigrationCopyUnproven,
				"target may hold a partial copy; do not reuse it as blank", err)
		}
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationCopyFailed, "", err)
	}
	if receipt.SourceDigest == "" {
		err := errs.E(errs.CodeInternal,
			"copy receipt carries no read-window digest; refusing to verify against an unanchored copy",
			"sourceRoot", sourceRoot)
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationCopyFailed, "", err)
	}
	return m.advance(ctx, row, func(mm *SpaceMigration) {
		mm.SourceDigest = receipt.SourceDigest
		mm.Phase = string(MigrationPhaseVerify)
	})
}

// phaseVerify 数据校验:对目标独立重读摘要并与读窗口摘要比对。读不到
// = 证明不了校验通过 = 拒绝(fail closed,不能校验 ≠ 已校验);不一致
// = 数据分歧未解释 = 拒绝破坏性切换,两串摘要都落台账可回查。
func (m *SpaceMigrator) phaseVerify(ctx context.Context, row *SpaceMigration) error {
	digest, err := m.copy.DigestTree(ctx, row.TargetStagingMount)
	if err != nil {
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationTargetDigestUnreadable, "",
			gateRefuse(errs.CodeObservationStale, ReasonMigrationTargetDigestUnreadable,
				"target digest is unreadable at %s: verification cannot complete and the switch is refused: %v",
				row.TargetStagingMount, err))
	}
	if digest.Digest != row.SourceDigest {
		return m.recordOutcomeWith(ctx, row, MigrationOutcomeFailed, ReasonMigrationTargetDigestMismatch, "",
			errs.E(CodeMigrationVerifyFailed,
				fmt.Sprintf("copied tree digest %q does not match the read-window digest %q: refusing the destructive switch",
					digest.Digest, row.SourceDigest),
				"reason", ReasonMigrationTargetDigestMismatch,
				"sourceDigest", row.SourceDigest, "targetDigest", digest.Digest,
				"targetFiles", fmt.Sprint(digest.Files), "targetBytes", fmt.Sprint(digest.Bytes)),
			func(mm *SpaceMigration) { mm.TargetDigest = digest.Digest })
	}
	return m.advance(ctx, row, func(mm *SpaceMigration) {
		mm.TargetDigest = digest.Digest
		mm.Phase = string(MigrationPhaseWriteWindow)
	})
}

// phaseWriteWindow 写入窗口:窗口危害有两条腿,都要证据闭合才放行切换。
//   - 「此后不再写」:外部写已停止必须被证据端口证明——证明不了
//     (Proven=false 或端口错误)保留源并拒绝破坏性切换(§5.1 fail
//     closed;诚实边界见文件头)。
//   - 「复制以来没有写」:静默证明只证「此刻起停写」不证「复制读窗关闭
//     以来无写」——复制/校验期间落到源的写入对校验段不可见(校验只比对
//     目标与复制读窗摘要)。探针放行后、换挂前,在暂停期内对源独立重读
//     摘要并与复制读窗摘要比对:读不到 = 证明不了无漂移 = 同一 fail
//     closed 归宿;不一致 = 源已带副本之外的数据,typed 拒绝切换
//     (SOURCE_DIGEST_DRIFTED,漂移摘要落台账 note;重试 = 新尝试行重拷
//     一轮,不是重放切换)。
//
// 证据(已暂停入口/不能证明的原因/漂移摘要)进台账 note。
func (m *SpaceMigrator) phaseWriteWindow(ctx context.Context, row *SpaceMigration, sourceRoot string) error {
	ev, err := m.probe.ProveQuiescent(ctx, row.SpaceUID)
	if err != nil || !ev.Proven {
		note := "unproven:" + strings.Join(ev.Uncertainties, ",")
		if err != nil {
			note = "probe-error:" + err.Error()
		}
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationWriteWindowNotProven, note,
			errs.E(CodeMigrationWriteWindowOpen,
				"the write window cannot prove external writes have stopped: the source is preserved and the destructive switch is refused",
				"reason", ReasonMigrationWriteWindowNotProven))
	}
	// 源摘要复核(naslo-fnrs):必须在探针之后——探针先证明静默并暂停
	// 入口,重读在暂停期内取景,与复制读窗摘要的等式才把「复制以来无写」
	// 与「此后不再写」两段拼成完整覆盖;先复核后探针会留下
	// (复核, 探针) 的暴露缝。
	now, derr := m.copy.DigestTree(ctx, sourceRoot)
	if derr != nil {
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationSourceDigestUnreadable,
			"source-digest-unreadable:"+derr.Error(),
			gateRefuse(errs.CodeObservationStale, ReasonMigrationSourceDigestUnreadable,
				"the source digest cannot be re-read at %s: drift since the copy window is unprovable and the switch is refused: %v",
				sourceRoot, derr))
	}
	if now.Digest != row.SourceDigest {
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, ReasonMigrationSourceDigestDrifted,
			"sourceDrift:"+now.Digest,
			errs.E(CodeMigrationWriteWindowOpen,
				fmt.Sprintf("the source tree changed after the copy read window (digest %q, copy window %q): the late data is not on the target and the destructive switch is refused",
					now.Digest, row.SourceDigest),
				"reason", ReasonMigrationSourceDigestDrifted,
				"copyWindowDigest", row.SourceDigest, "sourceDigest", now.Digest,
				"sourceFiles", fmt.Sprint(now.Files), "sourceBytes", fmt.Sprint(now.Bytes)))
	}
	return m.advance(ctx, row, func(mm *SpaceMigration) {
		mm.Note = joinNote(mm.Note, "paused:"+strings.Join(ev.PausedEntrances, ","))
		mm.Note = joinNote(mm.Note, "sourceRecheck:equal")
		mm.Phase = string(MigrationPhaseSwitch)
	})
}

// phaseSwitch 切换后端绑定:先落 COMMIT_UNCERTAIN 标记(从这一步起序列
// 开始改写挂载事实;标记之后的任何中断交恢复判定按观察结算,绝不自动
// 重试效应),再依次:物理换挂(收据自证目标在位)→ 源条撤账(fstab
// .remove)→ 目标意图+结算(fstab.add;每条 fstab 行恰好被记录面触碰
// 一次)→ 重绑(稳定产品 ID 保留,后端身份更新)。
func (m *SpaceMigrator) phaseSwitch(ctx context.Context, row *SpaceMigration, binding Binding, sourceRecord MountRecord) error {
	if err := m.advance(ctx, row, func(mm *SpaceMigration) {
		mm.Outcome = string(MigrationOutcomeCommitUncertain)
	}); err != nil {
		return err
	}
	receipt, err := m.swap.SwapMount(ctx, MountSwapRequest{
		Path:            binding.Path,
		SourceDeviceRef: row.SourceDeviceRef,
		TargetDeviceRef: row.TargetDeviceRef,
	})
	if err != nil {
		return err
	}
	if receipt.TargetMajorMinor != row.TargetMajorMinor {
		return gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
			"swap receipt reports %q at %s, not the prepared target %s; the attempt stays COMMIT_UNCERTAIN",
			receipt.TargetMajorMinor, receipt.Path, row.TargetMajorMinor)
	}
	if _, _, err := RemoveMount(ctx, m.db, sourceRecord.UID, m.mount); err != nil {
		return err
	}
	rec, err := RecordMount(ctx, m.db, RecordMountSpec{
		SpaceID:    row.SpaceUID,
		Device:     row.TargetDeviceRef,
		MountPoint: binding.Path,
		FSType:     row.TargetFSType,
		Options:    sourceRecord.Options,
	})
	if err != nil {
		return err
	}
	if _, _, err := SettleMount(ctx, m.db, rec.UID, m.mount); err != nil {
		return err
	}
	cur, err := GetSpace(ctx, m.db, row.SpaceUID)
	if err != nil {
		return err
	}
	if _, _, err := RebindSpace(ctx, m.db, row.SpaceUID, cur.EntityVersion, BindingSpec{
		Provider: binding.Provider,
		FsUUID:   row.TargetFsUUID,
		WWN:      row.TargetWWN,
		Serial:   row.TargetSerial,
		Path:     binding.Path,
	}); err != nil {
		return err
	}
	return m.advance(ctx, row, func(mm *SpaceMigration) {
		mm.Outcome = string(MigrationOutcomeRunning)
		mm.Phase = string(MigrationPhaseValidate)
	})
}

// phaseValidate 验证引用(切换后引用完整性,DEVICE_REFERENCED 精神):
// 绑定回读已是目标身份(不变量)→ 挂载台账无残留源引用、目标记录已
// 结算 → 最新观察确认目标在位、产品路径由目标承载、源不在路径 → 外域
// 引用显式问询(端口失败 = 证明不了完整性 = 拒绝)→ 结算 SUCCEEDED。
func (m *SpaceMigrator) phaseValidate(ctx context.Context, row *SpaceMigration, adjudicationActor ...*ManagementAuditActor) (MigrationRun, error) {
	var decisionActor *ManagementAuditActor
	if len(adjudicationActor) > 1 {
		return MigrationRun{}, errsInternal("storage: phase validation received multiple adjudication actors")
	}
	if len(adjudicationActor) == 1 {
		decisionActor = adjudicationActor[0]
	}
	recordFailure := func(reason string, cause error) error {
		if decisionActor != nil {
			return m.recordOutcomeAdjudication(ctx, row, MigrationOutcomeFailed, reason, "", decisionActor, cause)
		}
		return m.recordOutcome(ctx, row, MigrationOutcomeFailed, reason, "", cause)
	}
	binding, err := GetBinding(ctx, m.db, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	if binding.FsUUID != row.TargetFsUUID {
		err := errsInternal(fmt.Sprintf(
			"migration %s: binding does not carry the target identity after the switch (invariant)", row.UID))
		return MigrationRun{}, recordFailure(ReasonMigrationValidateUnconfirmed, err)
	}
	records, err := ListMountRecords(ctx, m.db)
	if err != nil {
		return MigrationRun{}, err
	}
	targetSettled := false
	for _, r := range records {
		if r.SpaceID != row.SpaceUID || r.MountPoint != binding.Path {
			continue
		}
		switch {
		case r.Device == row.SourceDeviceRef && (r.State == MountStatePending || r.State == MountStateApplied):
			return MigrationRun{}, recordFailure(ReasonMigrationValidateStaleSourceRef,
				errs.E(CodeDeviceReferenced,
					fmt.Sprintf("space %s still carries an active mount record on the source device %s after the switch",
						row.SpaceUID, row.SourceDeviceRef),
					"reason", ReasonMigrationValidateStaleSourceRef, "record", r.UID))
		case r.Device == row.TargetDeviceRef && r.State == MountStateApplied:
			targetSettled = true
		case r.Device == row.TargetDeviceRef:
			return MigrationRun{}, recordFailure(ReasonMigrationValidateUnconfirmed,
				gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
					"target mount record %s is %s: the fstab settlement is unproven", r.UID, r.State))
		}
	}
	if !targetSettled {
		return MigrationRun{}, recordFailure(ReasonMigrationValidateUnconfirmed,
			gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
				"no applied mount record for the target at %s: the switch settlement is unproven", binding.Path))
	}
	scan, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return MigrationRun{}, err
	}
	dev, _, found := findJudgedDevice(scan, row.TargetMajorMinor)
	if !found || dev.UUID != row.TargetFsUUID {
		return MigrationRun{}, recordFailure(ReasonMigrationValidateUnconfirmed,
			gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
				"post-switch observation does not confirm fs %q on device %s",
				row.TargetFsUUID, row.TargetMajorMinor))
	}
	targetAtPath, sourceAtPath := false, false
	for _, mt := range scan.Mounts {
		if mt.MountPoint != binding.Path {
			continue
		}
		switch mt.Device {
		case row.TargetMajorMinor:
			targetAtPath = true
		case row.SourceMajorMinor:
			sourceAtPath = true
		}
	}
	if !targetAtPath || sourceAtPath {
		return MigrationRun{}, recordFailure(ReasonMigrationValidateUnconfirmed,
			gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
				"product path %s is not observed on the target (or the source is still mounted there)", binding.Path))
	}
	foreign, err := m.foreign.ReferencesOnSpace(ctx, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, fmt.Errorf("storage: foreign references for %s: %w", row.SpaceUID, err)
	}
	mut := func(mm *SpaceMigration) {
		mm.Outcome = string(MigrationOutcomeSucceeded)
		mm.Note = joinNote(mm.Note, fmt.Sprintf("foreignRefs:%d", len(foreign)))
	}
	var settleErr error
	if decisionActor != nil {
		settleErr = m.advanceAdjudication(ctx, row, mut, decisionActor, "TARGET_MOUNTED_AND_VALIDATED")
	} else {
		settleErr = m.advance(ctx, row, mut)
	}
	if settleErr != nil {
		return MigrationRun{}, settleErr
	}
	return m.runFacts(ctx, *row)
}

// Adjudicate 恢复判定:对 UNCERTAIN / COMMIT_UNCERTAIN 与已退出的 RUNNING
// 行重新观察世界,按可证明的事实结算 SUCCEEDED/FAILED;证明不了就 typed
// 拒绝并保持原状(绝不盲结算、绝不盲重试,纪律 4/6)。终态行永不复活。
func (m *SpaceMigrator) Adjudicate(ctx context.Context, migrationUID string, options ...MigrationWriteOption) (MigrationRun, error) {
	var writeOpts migrationWriteOptions
	for _, option := range options {
		if option != nil {
			option(&writeOpts)
		}
	}
	row, err := GetMigration(ctx, m.db, migrationUID)
	if err != nil {
		return MigrationRun{}, err
	}
	releaseAttempt := m.attempts.acquire(row.SpaceUID)
	if releaseAttempt == nil {
		return MigrationRun{}, errs.E(CodeMigrationNotAdjudicable,
			fmt.Sprintf("migration %s has an active runner in this process", row.UID),
			"reason", ReasonMigrationRunClaimed, "uid", row.UID)
	}
	defer releaseAttempt()
	// Read again after taking the per-space gate. The first row locates the
	// gate; only the second read is evidence for the decision below.
	row, err = GetMigration(ctx, m.db, migrationUID)
	if err != nil {
		return MigrationRun{}, err
	}
	switch MigrationOutcome(row.Outcome) {
	case MigrationOutcomeSucceeded, MigrationOutcomeFailed:
		return MigrationRun{}, errs.E(CodeMigrationNotAdjudicable,
			fmt.Sprintf("migration %s is %s: terminal rows are evidence, never revived", row.UID, row.Outcome),
			"uid", row.UID, "outcome", row.Outcome)
	case MigrationOutcomeRunning:
		switch MigrationPhase(row.Phase) {
		case MigrationPhasePrepare, MigrationPhaseCopy, MigrationPhaseVerify,
			MigrationPhaseWriteWindow, MigrationPhaseSwitch:
			return m.adjudicateRunningBeforeSwitch(ctx, row, writeOpts.audit)
		case MigrationPhaseValidate:
			return m.adjudicateCommit(ctx, row, writeOpts.audit)
		default:
			return MigrationRun{}, errs.E(CodeMigrationNotAdjudicable,
				fmt.Sprintf("migration %s has an unsupported RUNNING phase %q", row.UID, row.Phase),
				"reason", ReasonMigrationRunClaimed, "uid", row.UID)
		}
	case MigrationOutcomeUncertain:
		return m.adjudicateUncertain(ctx, row, writeOpts.audit)
	default:
		return m.adjudicateCommit(ctx, row, writeOpts.audit)
	}
}

func (m *SpaceMigrator) adjudicateRunningBeforeSwitch(ctx context.Context, row SpaceMigration, actor *ManagementAuditActor) (MigrationRun, error) {
	scan, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return MigrationRun{}, err
	}
	binding, err := GetBinding(ctx, m.db, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	if binding.FsUUID != row.SourceFsUUID {
		return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonGateIdentityFieldsChanged,
			"migration %s is RUNNING before switch, but the binding no longer confirms its source filesystem", row.UID)
	}
	mounted, count := "", 0
	for _, mount := range scan.Mounts {
		if mount.MountPoint == binding.Path {
			mounted = mount.Device
			count++
		}
	}
	if count != 1 || mounted != row.SourceMajorMinor {
		return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
			"migration %s is RUNNING before switch, but fresh observation does not show its source as the sole product-path mount", row.UID)
	}
	records, err := ListMountRecords(ctx, m.db)
	if err != nil {
		return MigrationRun{}, err
	}
	sourceApplied := false
	for _, record := range records {
		if record.UID == row.SourceMountRecordUID && record.SpaceID == row.SpaceUID &&
			record.MountPoint == binding.Path && record.State == MountStateApplied {
			key, class, resolveErr := resolveMountRef(ctx, m.refs, record)
			if class == mountRefUnreadable {
				return MigrationRun{}, fmt.Errorf("storage: resolve source mount ref %s during adjudication: %w", record.UID, resolveErr)
			}
			if class == mountRefResolved && key == row.SourceMajorMinor {
				sourceApplied = true
			}
		}
		if record.SpaceID == row.SpaceUID && record.MountPoint == binding.Path &&
			record.Device == row.TargetDeviceRef && (record.State == MountStatePending || record.State == MountStateApplied) {
			return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
				"migration %s is RUNNING before switch, but the target already has an active product-path mount record", row.UID)
		}
	}
	if !sourceApplied {
		return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonMigrationValidateUnconfirmed,
			"migration %s is RUNNING before switch, but its source mount record is not confirmed applied", row.UID)
	}
	if err := m.recordOutcomeAdjudication(ctx, &row, MigrationOutcomeFailed,
		ReasonMigrationAbandonedBeforeSwitch, "fresh observation confirms source binding and mount remain active", actor, nil); err != nil {
		return MigrationRun{}, err
	}
	return m.runFacts(ctx, row)
}

// adjudicateUncertain 结算 UNCERTAIN 行:按阶段与最新观察归因。
func (m *SpaceMigrator) adjudicateUncertain(ctx context.Context, row SpaceMigration, actor *ManagementAuditActor) (MigrationRun, error) {
	scan, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return MigrationRun{}, err
	}
	var reason, note string
	switch MigrationPhase(row.Phase) {
	case MigrationPhasePrepare:
		reason = ReasonMigrationPrepareUnproven
		note = "attempt abandoned; source untouched"
		if row.TargetFsUUID != "" {
			if dev, _, found := findJudgedDevice(scan, row.TargetMajorMinor); found && dev.UUID == row.TargetFsUUID {
				// 收据身份被观察确认:效应落地、尝试废弃。目标已不是空盘,
				// 下一次尝试的空白盘闸会如实拒绝——这里不假装可以重跑。
				reason = ReasonMigrationPrepareConfirmed
				note = "target carries the prepared fs and is not blank anymore"
			}
		}
	case MigrationPhaseCopy:
		reason = ReasonMigrationCopyUnproven
		note = "target may hold a partial copy; do not reuse it as blank"
	default:
		return MigrationRun{}, errsInternal(fmt.Sprintf(
			"migration %s is UNCERTAIN at %s: deterministic phases cannot be uncertain (invariant)", row.UID, row.Phase))
	}
	if err := m.recordOutcomeAdjudication(ctx, &row, MigrationOutcomeFailed, reason, note, actor, nil); err != nil {
		return MigrationRun{}, err
	}
	return m.runFacts(ctx, row)
}

// adjudicateCommit 结算 COMMIT_UNCERTAIN 行:观察产品路径此刻由谁承载,
// 三岔归因——目标在位:补完台账结算(重绑幂等)+ 验证引用 → SUCCEEDED;
// 源在位/空:切换没有落地 → FAILED(源数据完好);异客:证明不了,typed
// 拒绝保持原状。
func (m *SpaceMigrator) adjudicateCommit(ctx context.Context, row SpaceMigration, actor *ManagementAuditActor) (MigrationRun, error) {
	scan, err := requireFreshScan(ctx, m.scans)
	if err != nil {
		return MigrationRun{}, err
	}
	binding, err := GetBinding(ctx, m.db, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	mountedMM, mounts := "", 0
	for _, mt := range scan.Mounts {
		if mt.MountPoint == binding.Path {
			mountedMM = mt.Device
			mounts++
		}
	}
	if mounts > 1 {
		return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"product path %s carries multiple mounts: the switch outcome cannot be adjudicated", binding.Path)
	}
	switch {
	case mounts == 1 && mountedMM == row.TargetMajorMinor:
		if err := m.reconcileSwitchLedger(ctx, &row, binding); err != nil {
			return MigrationRun{}, err
		}
		if binding.FsUUID != row.TargetFsUUID {
			cur, err := GetSpace(ctx, m.db, row.SpaceUID)
			if err != nil {
				return MigrationRun{}, err
			}
			if _, _, err := RebindSpace(ctx, m.db, row.SpaceUID, cur.EntityVersion, BindingSpec{
				Provider: binding.Provider,
				FsUUID:   row.TargetFsUUID,
				WWN:      row.TargetWWN,
				Serial:   row.TargetSerial,
				Path:     binding.Path,
			}); err != nil {
				return MigrationRun{}, err
			}
		}
		run, err := m.phaseValidate(ctx, &row, actor)
		if err != nil {
			return MigrationRun{Migration: row}, err
		}
		return run, nil
	case mounts == 0 || mountedMM == row.SourceMajorMinor:
		note := "source still mounted at the product path; binding and data intact"
		if mounts == 0 {
			note = "nothing mounted at the product path; source data intact"
		}
		if err := m.recordOutcomeAdjudication(ctx, &row, MigrationOutcomeFailed, ReasonMigrationSwitchNotLanded, note, actor, nil); err != nil {
			return MigrationRun{}, err
		}
		return m.runFacts(ctx, row)
	default:
		return MigrationRun{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"product path %s is carried by %s, neither the source nor the target: refusing to adjudicate",
			binding.Path, mountedMM)
	}
}

// reconcileSwitchLedger 补完 SWITCH 段的挂载台账(幂等:仍 APPLIED 的源
// 条撤掉、PENDING 的目标条结算、缺失的目标条补齐——崩溃点不同,残局
// 形状不同)。
func (m *SpaceMigrator) reconcileSwitchLedger(ctx context.Context, row *SpaceMigration, binding Binding) error {
	options := "defaults"
	records, err := ListMountRecords(ctx, m.db)
	if err != nil {
		return err
	}
	for _, r := range records {
		if r.SpaceID != row.SpaceUID || r.MountPoint != binding.Path {
			continue
		}
		switch {
		case r.Device == row.SourceDeviceRef && r.State == MountStateApplied:
			options = r.Options
			if _, _, err := RemoveMount(ctx, m.db, r.UID, m.mount); err != nil {
				return err
			}
		case r.Device == row.TargetDeviceRef && r.State == MountStatePending:
			options = r.Options
			if _, _, err := SettleMount(ctx, m.db, r.UID, m.mount); err != nil {
				return err
			}
		}
	}
	records, err = ListMountRecords(ctx, m.db)
	if err != nil {
		return err
	}
	for _, r := range records {
		if r.SpaceID == row.SpaceUID && r.Device == row.TargetDeviceRef && r.MountPoint == binding.Path {
			return nil
		}
	}
	rec, err := RecordMount(ctx, m.db, RecordMountSpec{
		SpaceID: row.SpaceUID, Device: row.TargetDeviceRef,
		MountPoint: binding.Path, FSType: row.TargetFSType, Options: options,
	})
	if err != nil {
		return err
	}
	_, _, err = SettleMount(ctx, m.db, rec.UID, m.mount)
	return err
}

// runFacts 重读空间与绑定(写后必观察的收尾)。
func (m *SpaceMigrator) runFacts(ctx context.Context, row SpaceMigration) (MigrationRun, error) {
	space, err := GetSpace(ctx, m.db, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	binding, err := GetBinding(ctx, m.db, row.SpaceUID)
	if err != nil {
		return MigrationRun{}, err
	}
	return MigrationRun{Migration: row, Space: space, Binding: binding}, nil
}
