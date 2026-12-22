// Space binding 领域模型与持久层(naslo-i7z):空间与后端真实对象之间的
// 绑定行(architecture.md §3.2"后端绑定":保存具体 Provider 实例、后端
// 身份、管理授权;路径只是访问位置)。
//
// 两条业务不变量:
//
//  1. 纳管(Adopt)是唯一的授权入口:空间从 External 迁移到 Managed 并
//     插入绑定行,同一写事务、同一 CAS(entity_version)——授权与后端
//     身份必须原子成立,不存在"Managed 而无绑定"的中间态留给并发。
//     绑定行的强字段(fs_uuid/wwn/serial)由调用方以 identity.go 决策表
//     判定 VERIFIED 后提供(AdmissionVerdict 把 AMBIGUOUS/CLONE_CONFLICT
//     转为 typed IDENTITY_AMBIGUOUS 拒绝——歧义不猜,交用户)。
//
//  2. 停止管理(Release)≠销毁资源:解绑 = 删除绑定行 + 空间类别
//     Managed→External(CAS),storage_spaces 行与底层真实资源(文件系统、
//     数据)一律保留——"停止管理"与"销毁"是不同操作,失去合格性不产生
//     删除授权(docs/lessons/storage.md §3、architecture.md §4.1)。资源
//     销毁不在本路径:那是带独立确认的后续操作。
//
// 单行约束:space_bindings.space_id UNIQUE(DDL 钉死)。一个空间同一
// 时刻至多一条绑定;换后端是显式 rebind 流程(后续里程碑),不是观察
// 的副产物。单表纪律:space_id 是裸列引用,不建跨表外键。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// CodeSpaceNotManaged 扩展 wire 错误词汇:对 External 空间执行 Managed
// 专属操作(解绑/基线确认)。409 + Blocked:先走纳管授权,不是重试项。
const CodeSpaceNotManaged errs.Code = "SPACE_NOT_MANAGED"

func init() {
	errs.Declare(CodeSpaceNotManaged)
	errs.Define(CodeSpaceNotManaged, 409, errs.Blocked)
}

// Binding 是一条 space_bindings 行:空间的后端绑定事实。
type Binding struct {
	UID      string
	SpaceUID string
	Provider string
	// 后端身份强字段(至少其一,validate + DDL CHECK 双重钉死):
	FsUUID string
	WWN    string
	Serial string
	// Path 是访问位置(挂载根):被记录、被比对(挪动呈现 CHANGED),
	// 从不参与"是否同一对象"。
	Path      string
	CreatedAt time.Time
}

// BindingSpec 是纳管输入的绑定事实。Provider 必填;强字段至少一个
// (没有强字段就没有可核验的身份,绑定无从建立)。字段去首尾空白,
// 空串=未记录(未记录字段不参与身份比对,identity.go)。
type BindingSpec struct {
	Provider string
	FsUUID   string
	WWN      string
	Serial   string
	Path     string
}

// validate 冻结最小充分性:Provider 非空,强字段至少一个非空
// (typed SCHEMA_INVALID——缺证据就拒绝,不静默建立无身份绑定)。
// 路径域闸(naslo-7r4y0):非空 Path 必须是规范形绝对路径——filepath.
// IsAbs(p) 且 filepath.Clean(p) == p 的往返等价。绑定行存的是观察时的
// 字面路径(记录形状),按字面比对的面(delete_guard backup_tasks 引用腿
// 的 pathUnderAnchor)依赖该形状——尾斜杠或含 .. 的字面路径让「相等/前
// 缀」判定失配。祖先关系本身按解析后真实路径裁决(ResolveBindingPaths
// / RealUnderAncestor,naslo-ukf44 腿③),不依赖字面形状。域函数不替调
// 用方规范化——写入面各自 Clean 过的路径本就往返等价,非规范形在采纳入
// 口(AdoptSpace / CreateSpaceWithBinding 都先过本 validate)typed 拒,
// 不做纵深豁免。
func (s BindingSpec) validate() (BindingSpec, error) {
	s.Provider = strings.TrimSpace(s.Provider)
	s.FsUUID = strings.TrimSpace(s.FsUUID)
	s.WWN = strings.TrimSpace(s.WWN)
	s.Serial = strings.TrimSpace(s.Serial)
	s.Path = strings.TrimSpace(s.Path)
	if s.Provider == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"space binding requires a provider instance identity", "field", "provider")
	}
	if s.FsUUID == "" && s.WWN == "" && s.Serial == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"space binding requires at least one strong identity field (fs_uuid/wwn/serial); a path is a location, not an identity",
			"field", "fs_uuid", "hint", "run the identity decision table on fresh evidence first")
	}
	if s.Path != "" && (!filepath.IsAbs(s.Path) || filepath.Clean(s.Path) != s.Path) {
		return s, errs.E(errs.CodeSchemaInvalid,
			"space binding path must be the canonical absolute form: absolute and unchanged by filepath.Clean",
			"field", "path", "path", s.Path)
	}
	return s, nil
}

// 真实路径祖先判定单点(naslo-ukf44 腿③;architecture.md §5.1「父子关系
// 按规范化真实路径的祖先关系确定」):绑定行的字面路径是观察时 Clean 后
// 的记录形状,经未解析路径(符号链接)纳管的绑定字面嵌套与真实嵌套可以
// 分叉——祖先关系一律以解析后真实路径裁决,同一判定不许有第二裁判。消
// 费方:授权求值/继承来源(storage_grants)、拓扑投影(space_topology)、
// 销毁预检嵌套绑定命中(destructive_gate,解析结果由装载面供给以保持纯
// 判定)与 Files roots 嵌套标注(contentcore wiring,主会话集成本票时经
// 本节两个导出面接线)。
//
// 导出面分工(两件,不设逐对便利形):ResolveBindingPaths 在一次投影/请求
// 内把全部绑定字面路径解析一次(逐对调用会在 n 个空间上退化成 n² 次
// EvalSymlinks,ListRoots/拓扑是逐请求路径,不可接受);RealUnderAncestor
// 只在已解析真实路径上做单点判定,不落字面回退——解析失败的条目缺席,
// 调用方按各自语义 fail-closed 处置(求值/投影:不继承/不报关系;销毁预
// 检:按可能嵌套阻塞),绝不把不可证读成「无祖先关系」。

// resolveBindingPath 解析单条绑定路径的真实路径(EvalSymlinks 后 Clean);
// ok=false = 不可证(空/相对/解析失败)。相对路径缺席的理由:它会以进程
// cwd 为解析基准,绑定路径不是那个事实。解析失败不是「路径不存在即无嵌
// 套」——调用方按各自语义 fail-closed 处置,绝不回落字面比较
// (naslo-0jac8③ 同纪律)。
func resolveBindingPath(literal string) (string, bool) {
	clean := filepath.Clean(strings.TrimSpace(literal))
	if !filepath.IsAbs(clean) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", false
	}
	return filepath.Clean(resolved), true
}

// ResolveBindingPaths 批量解析绑定字面路径(space_uid → 真实路径):一次
// 投影/请求解析一次的导出面(域内求值/投影先经本函数,再以 RealUnderAncestor
// 逐对判定;跨域消费方同法)。解析失败的条目缺席——调用方按 fail-closed
// 处置(不可证的真实路径不参与祖先推断)。
func ResolveBindingPaths(pathOf map[string]string) map[string]string {
	out := make(map[string]string, len(pathOf))
	for uid, literal := range pathOf {
		if resolved, ok := resolveBindingPath(literal); ok {
			out[uid] = resolved
		}
	}
	return out
}

// RealUnderAncestor 报告两条**已解析**真实路径的严格祖先关系:child 严格
// 位于 parent 之下(段边界;相等不算后代——绑定同一真实路径的两空间分
// 不出父子)。输入必须是 ResolveBindingPaths 的产物,本函数不做解析、不
// 落字面回退;字面路径先进 ResolveBindingPaths。
func RealUnderAncestor(childReal, parentReal string) bool {
	return childReal != parentReal && pathUnderAnchor(childReal, parentReal)
}

// AdoptSpace 纳管:External → Managed,并在同一写事务插入绑定行。
// expectedVersion 是调用方读到的 entity_version(CAS 闸,同 ObserveSpace:
// 旧提交 typed RESOURCE_VERSION_CONFLICT 并携带当前版本)。已是 Managed
// 的空间重复纳管是 typed BINDING_CONFLICT 语义的 ALREADY_EXISTS:纳管
// 不是可重复授予的开关,换后端走显式 rebind。
func AdoptSpace(ctx context.Context, db ControlDB, uid string, expectedVersion int64, spec BindingSpec) (Binding, error) {
	spec, err := spec.validate()
	if err != nil {
		return Binding{}, err
	}
	var binding Binding
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		binding, err = adoptSpaceTx(ctx, tx, uid, expectedVersion, spec)
		return err
	})
	if err != nil {
		return Binding{}, err
	}
	return binding, nil
}

// CreateSpaceWithBinding 把空间行、storage.create 审计行与绑定行落进同一
// 写事务(naslo-ukf44 腿①;CreateManagedSpaceWithZFSIntent 同款原子登记
// 形状:CreateSpace 与 AdoptSpace 各自成事务时,采纳腿失败或进程崩溃会在
// 中间留下无绑定的 External 空间行——空间名 UNIQUE(v005)使重登记无法
// 覆盖,孤儿永久占名;root registry 登记面是本函数的产品调用方)。spec
// 与 binding 先各自校验,Management 必须从 External 起步(纳管是同一事务
// 内的显式授权,「Managed 而无绑定」不存在中间态——本文件不变量 1);
// 分步导出面 CreateSpace/AdoptSpace 行为不变(种子/导入等其他调用方零漂
// 移)。可选变参 WithSpaceAudit:创建审计行与 CreateSpace 同链同位(审计
// 失败即本事务回滚,台账零行)。返回采纳后的空间行(Managed,entity_
// version 已 +1)与绑定行。
func CreateSpaceWithBinding(ctx context.Context, db ControlDB, spec SpaceSpec, binding BindingSpec,
	opts ...SpaceWriteOption) (Space, Binding, error) {
	spec, err := spec.validate()
	if err != nil {
		return Space{}, Binding{}, err
	}
	if spec.Management != ManagementExternal {
		return Space{}, Binding{}, errs.E(errs.CodeSchemaInvalid,
			"registered space creation must start from External before its atomic adoption", "field", "management")
	}
	binding, err = binding.validate()
	if err != nil {
		return Space{}, Binding{}, err
	}
	var o spaceWriteOpts
	for _, opt := range opts {
		opt(&o)
	}
	var (
		space Space
		bound Binding
	)
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		created, err := createSpaceTx(ctx, tx, spec)
		if err != nil {
			return err
		}
		if o.audit != nil {
			if err := appendSpaceAuditTx(ctx, tx, *o.audit, auditActionStorageCreate, created.UID); err != nil {
				return err
			}
		}
		bound, err = adoptSpaceTx(ctx, tx, created.UID, created.EntityVersion, binding)
		if err != nil {
			return err
		}
		// 写后必观察:返回采纳后的实际行状态(adoptSpaceTx 的行级读回
		// 之后,以库内事实为返回值,不给调用方过期版本)。
		space, err = getSpace(ctx, tx, created.UID)
		return err
	})
	if err != nil {
		return Space{}, Binding{}, err
	}
	return space, bound, nil
}

func adoptSpaceTx(ctx context.Context, tx *sql.Tx, uid string, expectedVersion int64, spec BindingSpec) (Binding, error) {
	updatedAt := jsonx.FormatTime(time.Now())
	n, err := opdb.New(tx).AdoptStorageSpaceCAS(ctx, opdb.AdoptStorageSpaceCASParams{
		Management: ManagementManaged, UpdatedAt: updatedAt, ID: uid,
		EntityVersion: expectedVersion, ExpectedManagement: ManagementExternal,
	})
	if err != nil {
		return Binding{}, err
	}
	if n != 1 {
		if n != 0 {
			return Binding{}, errsInternal(fmt.Sprintf("storage: adopt space affected %d rows, want 1", n))
		}
		cur, err := getSpace(ctx, tx, uid)
		if errs.Is(err, errs.CodeNotFound) {
			return Binding{}, err
		}
		if err != nil {
			return Binding{}, fmt.Errorf("storage: reload space %s: %w", uid, err)
		}
		if cur.Management == ManagementManaged && cur.EntityVersion == expectedVersion {
			return Binding{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("space %s is already managed: adoption is not a repeatable grant", uid),
				"uid", uid)
		}
		return Binding{}, classifyVersionConflict(ctx, tx, uid, expectedVersion)
	}
	binding := Binding{
		UID:       ids.NewUID("sbnd-"),
		SpaceUID:  uid,
		Provider:  spec.Provider,
		FsUUID:    spec.FsUUID,
		WWN:       spec.WWN,
		Serial:    spec.Serial,
		Path:      spec.Path,
		CreatedAt: time.Now(),
	}
	n, err = opdb.New(tx).InsertStorageSpaceBinding(ctx, opdb.InsertStorageSpaceBindingParams{
		ID: binding.UID, SpaceID: binding.SpaceUID, Provider: binding.Provider,
		FsUuid: binding.FsUUID, Wwn: binding.WWN, Serial: binding.Serial,
		Path: binding.Path, CreatedAt: jsonx.FormatTime(binding.CreatedAt),
	})
	if err != nil {
		return Binding{}, sqlite.MapUnique(err,
			fmt.Sprintf("space %s already carries a binding", uid))
	}
	if n != 1 {
		return Binding{}, errsInternal(fmt.Sprintf("storage: insert binding affected %d rows, want 1", n))
	}
	persistedSpace, err := getSpace(ctx, tx, uid)
	if err != nil {
		return Binding{}, fmt.Errorf("storage: adopt space readback: %w", err)
	}
	if persistedSpace.Management != ManagementManaged || persistedSpace.EntityVersion != expectedVersion+1 ||
		jsonx.FormatTime(persistedSpace.UpdatedAt) != updatedAt {
		return Binding{}, errsInternal(fmt.Sprintf("storage: adopted space %s did not persist the accepted state", uid))
	}
	persistedBinding, err := getBinding(ctx, tx, uid)
	if err != nil {
		return Binding{}, fmt.Errorf("storage: inserted binding readback: %w", err)
	}
	if !sameBinding(binding, persistedBinding) {
		return Binding{}, errsInternal(fmt.Sprintf("storage: inserted binding %s did not persist the accepted values", binding.UID))
	}
	return binding, nil
}

// ReleaseSpace 停止管理:Managed → External(CAS)并删除绑定行。
// 空间行原样保留(name/两 revision/entity_version 语义不变,仅类别与
// 版本前进);底层真实资源不经由本路径——解绑不卸载、不格式化、不删
// 数据("停止管理保留实际资源",architecture.md §4.1)。绑定行不存在
// 时允许 0 行删除(纳管在并发中未完成,解绑幂等于行级事实)。
// 可选变参 WithSpaceAudit(naslo-2ea0):销毁链在本结算事务内落
// storage.destroy 审计行(擦除收据;audit_tx.go)——审计 INSERT 失败即
// 本事务回滚,空间保持 Managed、绑定保留;不带选项的停止管理(独立的
// 解绑动词,非销毁)零发射。
func ReleaseSpace(ctx context.Context, db ControlDB, uid string, expectedVersion int64, opts ...SpaceWriteOption) error {
	var o spaceWriteOpts
	for _, opt := range opts {
		opt(&o)
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := jsonx.FormatTime(time.Now())
		n, err := opdb.New(tx).ReleaseStorageSpaceCAS(ctx, opdb.ReleaseStorageSpaceCASParams{
			Management: ManagementExternal, UpdatedAt: updatedAt, ID: uid,
			EntityVersion: expectedVersion, ExpectedManagement: ManagementManaged,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: release space affected %d rows, want 1", n))
			}
			cur, err := getSpace(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload space %s: %w", uid, err)
			}
			if cur.Management == ManagementExternal && cur.EntityVersion == expectedVersion {
				return errs.E(CodeSpaceNotManaged,
					fmt.Sprintf("space %s is %s: releasing requires a managed space", uid, ManagementExternal),
					"uid", uid)
			}
			return classifyVersionConflict(ctx, tx, uid, expectedVersion)
		}
		// 删除绑定 = 收回管理授权。space_bindings 与真实资源之间没有
		// 级联:DELETE 只触本表,storage_spaces 行与宿主文件系统不动。
		n, err = opdb.New(tx).DeleteStorageSpaceBinding(ctx, uid)
		if err != nil {
			return fmt.Errorf("storage: delete binding: %w", err)
		}
		if n < 0 || n > 1 {
			return errsInternal(fmt.Sprintf("storage: delete binding affected %d rows, want 0..1", n))
		}
		// zfs 池记录行随释放事务退役(naslo-yoj9 zfs 销毁链收口):
		// 物理池已销毁,记录行与绑定行同一事务消亡。RowsAffected 两段式
		// ——0 行(行缺席/已删/并发收口)是 typed 冲突,不是成功。
		if o.zfsRecordUID != "" {
			n, err = opdb.New(tx).DeleteZFSRecordByUID(ctx, o.zfsRecordUID)
			if err != nil {
				return fmt.Errorf("storage: delete zfs record: %w", err)
			}
			if n != 1 {
				return errsInternal(fmt.Sprintf(
					"storage: delete zfs record %s affected %d rows, want 1: the record was already retired", o.zfsRecordUID, n))
			}
		}
		// 销毁尝试行随释放事务落 SETTLED(naslo-8dct.13 块设备销毁链
		// 收口):在途授权与台账结算原子——行已非 RUNNING/缺席 = typed
		// 冲突,本事务回滚(空间保持 Managed,两者永不失配)。
		if o.destroyAttemptUID != "" {
			if err := settleDestroyAttemptTx(ctx, tx, o.destroyAttemptUID, updatedAt); err != nil {
				return err
			}
		}
		if o.audit != nil {
			if err := appendSpaceAuditTx(ctx, tx, *o.audit, auditActionStorageDestroy, uid); err != nil {
				return err
			}
		}
		persistedSpace, err := getSpace(ctx, tx, uid)
		if err != nil {
			return fmt.Errorf("storage: release space readback: %w", err)
		}
		if persistedSpace.Management != ManagementExternal || persistedSpace.EntityVersion != expectedVersion+1 ||
			jsonx.FormatTime(persistedSpace.UpdatedAt) != updatedAt {
			return errsInternal(fmt.Sprintf("storage: released space %s did not persist the accepted state", uid))
		}
		if _, err := getBinding(ctx, tx, uid); err == nil {
			return errsInternal(fmt.Sprintf("storage: released space %s still carries a binding", uid))
		} else if !errs.Is(err, errs.CodeNotFound) {
			return fmt.Errorf("storage: verify released binding: %w", err)
		}
		return nil
	})
}

// GetBinding loads the space's binding; a missing row is typed NOT_FOUND.
func GetBinding(ctx context.Context, db ControlDB, spaceUID string) (Binding, error) {
	var b Binding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		b, err = getBinding(ctx, q, spaceUID)
		return err
	})
	return b, err
}

func getBinding(ctx context.Context, q sqlite.Querier, spaceUID string) (Binding, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageSpaceBinding(ctx, spaceUID)
	if errors.Is(err, sql.ErrNoRows) {
		return Binding{}, errs.E(errs.CodeNotFound, "space binding not found")
	}
	if err != nil {
		return Binding{}, fmt.Errorf("storage: load binding: %w", err)
	}
	return bindingFromValues(row.Uid, row.SpaceUid, row.Provider, row.FsUuid, row.Wwn, row.Serial, row.Path, row.CreatedAt)
}

// ListBindings returns every binding in deterministic order (the assembly
// layer joins them to spaces by space_id; no cross-domain import).
func ListBindings(ctx context.Context, db ControlDB) ([]Binding, error) {
	var out []Binding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listBindings(ctx, q)
		return err
	})
	return out, err
}

func listBindings(ctx context.Context, q sqlite.Querier) ([]Binding, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageSpaceBindings(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: list bindings: %w", err)
	}
	var out []Binding
	for _, row := range rows {
		b, err := bindingFromValues(row.Uid, row.SpaceUid, row.Provider, row.FsUuid, row.Wwn, row.Serial, row.Path, row.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// bindingFromValues maps a generated space_bindings row and rejects corrupt timestamps.
func bindingFromValues(uid, spaceUID, provider, fsUUID, wwn, serial, path, created string) (Binding, error) {
	b := Binding{UID: uid, SpaceUID: spaceUID, Provider: provider, FsUUID: fsUUID, WWN: wwn, Serial: serial, Path: path}
	var err error
	if b.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Binding{}, errsInternal(fmt.Sprintf("storage: binding %s has corrupt created_at %q", b.UID, created))
	}
	return b, nil
}

func sameBinding(want, got Binding) bool {
	return want.UID == got.UID && want.SpaceUID == got.SpaceUID && want.Provider == got.Provider &&
		want.FsUUID == got.FsUUID && want.WWN == got.WWN && want.Serial == got.Serial &&
		want.Path == got.Path && want.CreatedAt.Equal(got.CreatedAt)
}
