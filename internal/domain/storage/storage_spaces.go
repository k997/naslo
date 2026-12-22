// Storage Space 领域模型与持久层(naslo-i7z):空间行 = 产品身份 + 管理
// 类别 + 可用性 + 双 revision + 乐观并发版本。依据 architecture.md §3.2
// 状态分层:产品身份与元数据(NAS 稳定 ID、名称)、后端绑定(space_bindings,
// 见 space_bindings.go)、观察结果(observed_revision 承载其版本)、最后
// 确认基线(confirmed_revision)。三轴分别表达、互不坍缩:管理类别
// External|Managed(纳管是明确授予修改权)、可用性 Available|Unavailable|
// Unknown(Unknown 是观察缺失或过期,不是第三种管理关系)、变化 Clean/
// Changed(= SpaceDrift:Managed 且两 revision 不等,呈现变化,不落库成
// 第三状态)。
//
// entity_version 是乐观并发计数器(§4.3:检查产品版本,拒绝旧提交):每次
// 可观察变更以 CAS 前进——UPDATE ... WHERE id=? AND entity_version=<声明
// 值>,RowsAffected 两段式(先上抛 err;n!=1 是 typed 冲突,0 行从不被
// 当作成功)。冲突时读回当前行,把"当前版本"回传(§4.3:服务端拒绝旧提交
// 返回当前状态;客户端基于新基线重新提交,不盲目重试)。
//
// 衔接既有观察文件(消费,不改它们):devicesweep 台账的 JudgedDevice/
// ObservedDevice 经 EvidenceFromObservedDevice 投影成身份证据(wwn/serial/
// fs-uuid 进入强字段;设备名是别名,不进证据),其挂载事实经
// LocationFromDeviceMount 投影成位置证据;capacity.go 的双轴发布事实经
// AvailabilityFromCapacity 折叠成可用性三态(Unknown 优先——不可观察≠
// 健康;任一轴 False→Unavailable;全 True→Available)。
//
// 纪律:CRUD 走 naslo/internal/sqlite 的 Mutate/Read(消费侧小接口
// ControlDB,装配层注入 *sqlite.DB);写后 RowsAffected 两段式;时间戳
// jsonx.FormatTime 定宽 UTC;UID 由 internal/ids 铸造(前缀 spc-),与
// 后端身份分离(§3.2);错误经 internal/errs 类型化。昂贵观察在事务外,
// 本文件只有行级 SQL。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB is the persistence surface the storage space domain consumes:
// the consumer-side small interface matching the control database's
// Mutate/Read (naslo/internal/sqlite.DB satisfies it; the assembly injects
// it). The raw query surface inside a transaction is sqlite.Querier.
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// 管理类别(storage_spaces.management CHECK,§3.2)。External=NAS 只
// 观察、不动后端;Managed=明确授予修改权。没有第三种管理关系——
// Unknown 属于可用性轴,不属于这里。
const (
	ManagementExternal = "External"
	ManagementManaged  = "Managed"
)

// 可用性(storage_spaces.availability CHECK,§3.2)。Unknown 是观察缺失
// 或过期——不是健康,也不是故障。
const (
	AvailabilityAvailable   = "Available"
	AvailabilityUnavailable = "Unavailable"
	AvailabilityUnknown     = "Unknown"
)

var (
	managementVocabulary = map[string]bool{ManagementExternal: true, ManagementManaged: true}
	availabilityVocab    = map[string]bool{
		AvailabilityAvailable: true, AvailabilityUnavailable: true, AvailabilityUnknown: true,
	}
)

// Space 是一条 storage_spaces 行。
type Space struct {
	UID          string
	Name         string
	Management   string
	Availability string
	// ConfirmedRevision 是最后确认基线:用户最后接受(或 NAS 验证成功)
	// 的管理字段对应的观察 revision。
	ConfirmedRevision int64
	// ObservedRevision 是最近一次落账观察的 revision(观察结果的版本)。
	ObservedRevision int64
	// EntityVersion 是乐观并发计数器,每次可观察变更 +1(初值 1)。
	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// SpaceSpec 是创建输入。Management 省略时为 External——发现/导入先于
// 纳管,纳管是后续显式决策(§4.1 四件事四种授权:发现≠导入≠管理≠销毁;
// 采纳腿 adoptSpaceTx——AdoptSpace 与 CreateSpaceWithBinding 同走——是
// 唯一授予修改权的入口)。Availability 省略时为 Unknown——
// 未观察过就是未知,不得以占位 True 假装健康。
type SpaceSpec struct {
	Name         string
	Management   string
	Availability string
}

// spaceNameMaxBytes 是空间名的字节上限(与 LVM 名字上限同值;字符集纯
// ASCII,字符串长即字节长)。
const spaceNameMaxBytes = 127

// validSpaceName 冻结产品空间名词形,与 providers/lvm 的 validLVMName 同
// 精神(跨包不互 import,独立实现)、与 web/src/api/storageSpaces.ts 的
// spaceNameDefect 同款:非空、≤127 字节、非「.」「..」、不以「-」开头
// (选项形拒)、字符集 [A-Za-z0-9._+-]。词形排除「/」与一切空白,空间
// 名因此永不携带路径段——由名字派生挂载点的产品面(前端
// /srv/spaces/<name>)不可能被名字推出挂载根,naslo-ar8u 的 UI 准入在
// 域面同构钉死。
func validSpaceName(name string) bool {
	if name == "" || len(name) > spaceNameMaxBytes || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_' || c == '-' || c == '.' || c == '+':
		default:
			return false
		}
	}
	return true
}

// spaceNameSchemaError 是名字词形拒绝的 typed 形状(errs 词汇里的
// 词形/schema 类,SCHEMA_INVALID,不新增错误码)。
func spaceNameSchemaError(name string) error {
	return errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("space name %q is outside the product word shape (non-empty, at most %d bytes, not \".\"/\"..\", no leading \"-\", charset [A-Za-z0-9._+-])", name, spaceNameMaxBytes),
		"field", "name")
}

// validate 冻结词汇:非白名单值 typed SCHEMA_INVALID。Name 规范化为去
// 首尾空白后过产品词形(validSpaceName):穿越段/空白/选项形的名字
// typed 拒(naslo-fe1p;展示与引用入口;产品重名由 API 层先行拒绝,
// DDL UNIQUE 兜底)。
func (s SpaceSpec) validate() (SpaceSpec, error) {
	name := strings.TrimSpace(s.Name)
	if !validSpaceName(name) {
		return s, spaceNameSchemaError(s.Name)
	}
	s.Name = name
	if s.Management == "" {
		s.Management = ManagementExternal
	}
	if !managementVocabulary[s.Management] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("space management %q is not in the vocabulary (External/Managed)", s.Management),
			"field", "management")
	}
	if s.Availability == "" {
		s.Availability = AvailabilityUnknown
	}
	if !availabilityVocab[s.Availability] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("space availability %q is not in the vocabulary (Available/Unavailable/Unknown)", s.Availability),
			"field", "availability")
	}
	return s, nil
}

// CreateSpace inserts one storage_spaces row: 新空间以 External+Unknown
// 起步(未纳管、未观察),双 revision 从 0 起,entity_version 从 1 起。
// 可选变参 WithSpaceAudit(naslo-2ea0 落缝,naslo-duik 换词):创建链在
// 首笔台账写的事务内落 storage.create 审计行(格式化收据进 details;
// audit_tx.go)——审计 INSERT 失败即本事务回滚,台账零行(拒绝即零写,
// 审计拒绝是其中一腿);不带选项的调用方(种子/导入等非破坏链)零发射。
func CreateSpace(ctx context.Context, db ControlDB, spec SpaceSpec, opts ...SpaceWriteOption) (Space, error) {
	spec, err := spec.validate()
	if err != nil {
		return Space{}, err
	}
	var o spaceWriteOpts
	for _, opt := range opts {
		opt(&o)
	}
	var created Space
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		created, err = createSpaceTx(ctx, tx, spec)
		if err != nil {
			return err
		}
		if o.audit != nil {
			return appendSpaceAuditTx(ctx, tx, *o.audit, auditActionStorageCreate, created.UID)
		}
		return nil
	})
	if err != nil {
		return Space{}, err
	}
	return created, nil
}

func createSpaceTx(ctx context.Context, tx *sql.Tx, spec SpaceSpec) (Space, error) {
	now := time.Now()
	s := Space{
		UID:           ids.NewUID("spc-"),
		Name:          spec.Name,
		Management:    spec.Management,
		Availability:  spec.Availability,
		CreatedAt:     now,
		UpdatedAt:     now,
		EntityVersion: 1,
	}
	n, err := opdb.New(tx).InsertStorageSpace(ctx, opdb.InsertStorageSpaceParams{
		ID: s.UID, Name: s.Name, Management: s.Management, Availability: s.Availability,
		CreatedAt: jsonx.FormatTime(s.CreatedAt), UpdatedAt: jsonx.FormatTime(s.UpdatedAt),
	})
	if err != nil {
		return Space{}, sqlite.MapUnique(err,
			fmt.Sprintf("storage space %q already exists", s.Name))
	}
	if n != 1 {
		return Space{}, errsInternal(fmt.Sprintf("storage: insert space affected %d rows, want 1", n))
	}
	persisted, err := getSpace(ctx, tx, s.UID)
	if err != nil {
		return Space{}, fmt.Errorf("storage: observe inserted space: %w", err)
	}
	if !sameCreatedSpace(s, persisted) {
		return Space{}, errsInternal(fmt.Sprintf("storage: inserted space %s did not persist the accepted values", s.UID))
	}
	return s, nil
}

// GetSpace loads one space by stable UID; a missing row is typed NOT_FOUND.
func GetSpace(ctx context.Context, db ControlDB, uid string) (Space, error) {
	var s Space
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		s, err = getSpace(ctx, q, uid)
		return err
	})
	return s, err
}

// ListSpaces returns every space in deterministic order.
func ListSpaces(ctx context.Context, db ControlDB) ([]Space, error) {
	var out []Space
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listSpaces(ctx, q)
		return err
	})
	return out, err
}

func getSpace(ctx context.Context, q sqlite.Querier, uid string) (Space, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageSpace(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return Space{}, errs.E(errs.CodeNotFound, "storage space not found")
	}
	if err != nil {
		return Space{}, fmt.Errorf("storage: load space: %w", err)
	}
	return spaceFromValues(row.Uid, row.Name, row.Management, row.Availability,
		row.ConfirmedRevision, row.ObservedRevision, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
}

func listSpaces(ctx context.Context, q sqlite.Querier) ([]Space, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageSpaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: list spaces: %w", err)
	}
	var out []Space
	for _, row := range rows {
		s, err := spaceFromValues(row.Uid, row.Name, row.Management, row.Availability,
			row.ConfirmedRevision, row.ObservedRevision, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// scanner is the subset of *sql.Row / *sql.Rows the space scan needs.
type scanner interface{ Scan(dest ...any) error }

// spaceFromValues maps a generated storage_spaces row and rejects corrupt timestamps.
func spaceFromValues(uid, name, management, availability string, confirmed, observed, version int64, created, updated string) (Space, error) {
	s := Space{
		UID: uid, Name: name, Management: management, Availability: availability,
		ConfirmedRevision: confirmed, ObservedRevision: observed, EntityVersion: version,
	}
	var err error
	if s.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Space{}, errsInternal(fmt.Sprintf("storage: space %s has corrupt created_at %q", s.UID, created))
	}
	if s.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Space{}, errsInternal(fmt.Sprintf("storage: space %s has corrupt updated_at %q", s.UID, updated))
	}
	return s, nil
}

func sameCreatedSpace(want, got Space) bool {
	return want.UID == got.UID && want.Name == got.Name &&
		want.Management == got.Management && want.Availability == got.Availability &&
		want.ConfirmedRevision == got.ConfirmedRevision && want.ObservedRevision == got.ObservedRevision &&
		want.EntityVersion == got.EntityVersion && want.CreatedAt.Equal(got.CreatedAt) && want.UpdatedAt.Equal(got.UpdatedAt)
}

// errsInternal builds a typed INTERNAL error for package invariants (a bug
// or an unusable store, never a caller mistake).
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}

// ObserveSpace 落账一次观察:推进 observed_revision 并更新可用性。
// expectedVersion 是调用方读到的 entity_version——CAS 闸:行被并发移动
// 时输家零行退出,得到 typed RESOURCE_VERSION_CONFLICT,错误携带当前
// 版本(§4.3:拒绝旧提交并返回当前状态;调用方基于新基线重读,不盲重试)。
// observedRevision 必须不小于已落账值:revision 单调前进,旧观察迟到
// 不得退休新事实(与 devicesweep "先落账、后释放" 的顺序纪律同理)。
func ObserveSpace(ctx context.Context, db ControlDB, uid string, observedRevision int64, availability string, expectedVersion int64) error {
	if !availabilityVocab[availability] {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("availability %q is not in the vocabulary (Available/Unavailable/Unknown)", availability),
			"field", "availability")
	}
	if observedRevision < 0 {
		return errs.E(errs.CodeSchemaInvalid, "observed revision must not be negative", "field", "observedRevision")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := jsonx.FormatTime(time.Now())
		n, err := opdb.New(tx).ObserveStorageSpaceCAS(ctx, opdb.ObserveStorageSpaceCASParams{
			ObservedRevision: observedRevision,
			Availability:     availability,
			UpdatedAt:        updatedAt,
			ID:               uid,
			EntityVersion:    expectedVersion,
		})
		if err != nil {
			return err
		}
		if n == 1 {
			persisted, err := getSpace(ctx, tx, uid)
			if err != nil {
				return fmt.Errorf("storage: observe space readback: %w", err)
			}
			if persisted.ObservedRevision != observedRevision || persisted.Availability != availability ||
				persisted.EntityVersion != expectedVersion+1 || jsonx.FormatTime(persisted.UpdatedAt) != updatedAt {
				return errsInternal(fmt.Sprintf("storage: observed space %s did not persist the accepted state", uid))
			}
			return nil
		}
		if n != 0 {
			return errsInternal(fmt.Sprintf("storage: observe space affected %d rows, want 1", n))
		}
		return classifyVersionConflict(ctx, tx, uid, expectedVersion)
	})
}

// ConfirmBaseline 把最后确认基线推进到当前 observed_revision(用户接受
// 当前状态 = 更新基线,§4.3:接受 B 只更新基线,不自动重放任何写)。
// 同样经 entity_version CAS:基线确认是写,旧提交被拒绝。
type baselineWriteOptions struct{ audit *ManagementAuditActor }

// BaselineWriteOption carries the authenticated API actor into the baseline
// CAS transaction. Without it, internal callers retain the existing domain
// behavior and do not create an audit claim.
type BaselineWriteOption func(*baselineWriteOptions)

func WithBaselineAudit(actorUID string) BaselineWriteOption {
	return func(o *baselineWriteOptions) { o.audit = &ManagementAuditActor{ActorUID: actorUID} }
}

func ConfirmBaseline(ctx context.Context, db ControlDB, uid string, expectedVersion int64, opts ...BaselineWriteOption) error {
	var options baselineWriteOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		var prior Space
		if options.audit != nil {
			var err error
			prior, err = getSpace(ctx, tx, uid)
			if err != nil {
				return fmt.Errorf("storage: observe space before baseline confirmation: %w", err)
			}
		}
		updatedAt := jsonx.FormatTime(time.Now())
		n, err := opdb.New(tx).ConfirmStorageSpaceBaselineCAS(ctx, opdb.ConfirmStorageSpaceBaselineCASParams{
			UpdatedAt:     updatedAt,
			ID:            uid,
			EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n == 1 {
			persisted, err := getSpace(ctx, tx, uid)
			if err != nil {
				return fmt.Errorf("storage: confirm baseline readback: %w", err)
			}
			if persisted.ConfirmedRevision != persisted.ObservedRevision ||
				persisted.EntityVersion != expectedVersion+1 || jsonx.FormatTime(persisted.UpdatedAt) != updatedAt {
				return errsInternal(fmt.Sprintf("storage: confirmed baseline for space %s did not persist the accepted state", uid))
			}
			if options.audit != nil {
				details := map[string]string{
					"observed_revision":        fmt.Sprint(persisted.ObservedRevision),
					"prior_confirmed_revision": fmt.Sprint(prior.ConfirmedRevision),
					"confirmed_revision":       fmt.Sprint(persisted.ConfirmedRevision),
				}
				if err := appendStorageManagementAuditTx(ctx, tx, *options.audit,
					auditActionStorageBaselineConfirm, "OK", uid, details); err != nil {
					return err
				}
			}
			return nil
		}
		if n != 0 {
			return errsInternal(fmt.Sprintf("storage: confirm baseline affected %d rows, want 1", n))
		}
		return classifyVersionConflict(ctx, tx, uid, expectedVersion)
	})
}

// SpaceDrift 是变化轴的纯函数呈现判定(§3.2:Managed 资源比较最后确认
// 基线,显示变化及影响):managed 且 confirmed/observed revision 不等 =
// 自基线以来观察到了移动。External 空间不产 drift——外部变化直接刷新
// 展示,不存在"覆盖用户基线"的冲突(§4.2)。
func SpaceDrift(s Space) bool {
	return s.Management == ManagementManaged && s.ConfirmedRevision != s.ObservedRevision
}

// classifyVersionConflict 把一次 CAS 零行退出归因到具体 typed 冲突:
// 行不存在是 NOT_FOUND;版本不符是 RESOURCE_VERSION_CONFLICT(携带调用方
// 声明的 expected 与数据库当前值,供上层按 §4.3 展示 A/B 差异);版本
// 相符而 CAS 未命中,说明并发方已把行移走(重读后的版本又变了)——
// 同样按 RESOURCE_VERSION_CONFLICT 报告当前事实。
func classifyVersionConflict(ctx context.Context, q sqlite.Querier, uid string, expected int64) error {
	cur, err := getSpace(ctx, q, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("storage: reload space %s: %w", uid, err)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("storage space %s changed under the caller: expected entity_version %d, current %d",
			uid, expected, cur.EntityVersion),
		"uid", uid, "expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

// EvidenceFromObservedDevice 把 devicesweep 台账里一台已观察设备
// (ObservedDevice)投影为身份判定消费的文件系统证据:强字段取
// wwn/serial/fs-uuid,后备设备取 boot 期内核身份 major:minor。
// Name/Label 是别名,从不进入证据(路径、名称相同不证明是同一对象,
// §3.2);SizeBytes/ReadOnly 是容量与状态事实,归容量轴,不归身份。
// 证据新鲜度与覆盖三态由调用方按扫描世代供给(纯函数不读台账)。
func EvidenceFromObservedDevice(d ObservedDevice) IdentityEvidence {
	return IdentityEvidence{
		Device: d.MajorMinor,
		FSUUID: d.UUID,
		WWN:    d.WWN,
		Serial: d.Serial,
		Fstype: d.Fstype,
	}
}

// LocationFromDeviceMount 把设备扫描观察到的一次挂载
// (ObservedDeviceMount)投影为位置证据:后备设备 + 挂载点。挂载点是
// 解析结果(访问位置),不是身份;它参与 CHANGED 呈现判定,从不单独
// 证明"同一对象"。
func LocationFromDeviceMount(m ObservedDeviceMount) LocationEvidence {
	return LocationEvidence{Device: m.Device, Path: m.MountPoint}
}

// AvailabilityFromCapacity 把 capacity.go 的双轴发布事实折叠成可用性
// 三态:任一轴 Unknown(观察缺失)→ Unknown——不可观察不得读成健康,
// 也不得读成故障;任一轴 False(确证耗尽)→ Unavailable;全 True →
// Available。这是"观察与判定"到空间状态的一次性映射,不引入第三套
// 词汇。
func AvailabilityFromCapacity(bytesState, inodesState FactState) string {
	switch {
	case bytesState == FactUnknown || inodesState == FactUnknown:
		return AvailabilityUnknown
	case bytesState == FactFalse || inodesState == FactFalse:
		return AvailabilityUnavailable
	default:
		return AvailabilityAvailable
	}
}
