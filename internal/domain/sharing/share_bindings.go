// 协议 binding 领域模型与持久层(naslo-f7k.1):一个 Shared Folder 挂多条
// 协议 binding(SMB/NFS/WEBDAV…),各 binding 独立保存协议名称、配置与
// 状态——"一个协议失败不阻断其他协议或目录本身;多协议权限语义冲突显示
// 警告,不强行统一"(architecture.md §5.2;docs/lessons/sharing-apps.md §1:
// 同一 Shared Folder 多协议 binding 各协议独立配置/公开名称,一个 binding
// 失败不让整个 Shared Folder 失败)。
//
// 独立性的落库形状:每条 binding 是独立单行事务(CreateBinding 各自
// Mutate;PublishBindings 逐条执行并把逐条结果放进 per-spec 结果集)。
// 不存在"一个事务写整批 binding"的入口——批量失败回滚兄弟在结构上不可
// 表示,失败记录为该腿的 typed Err,兄弟行照常落库(验收测试:注入单腿
// 写失败,其余 binding 在库中可读出)。
//
// 冲突告警是派生数据,不是第三张表:access_semantics 逐 binding 落库,
// ConflictWarnings 纯函数在同 folder binding 集上成对比对(语义不同即
// PERMISSION_SEMANTICS_MISMATCH 警告,携带双方协议名)。警告不阻塞写入
// (§5.2"不强行统一"),也不落库成事实——读路径随时从 binding 行重算,
// 单一事实源;CreateBinding/FolderConflicts 把当前告警集随结果返回,
// 呈现给产品层。
package sharing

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

// 权限语义词汇(share_bindings.access_semantics,DDL CHECK 钉死)。
// NATIVE/POSIX_PORTABLE 对齐 identity/rights 的 Semantics 词汇;
// WINDOWS_ACL 是共享域对 SMB NT ACL 的显式命名(§6.1:不能无损映射的
// ACL 展示"高级/自定义",由协议 Provider 解释;§5.2:语义冲突警告)。
const (
	SemanticsNative        = "NATIVE"
	SemanticsPOSIXPortable = "POSIX_PORTABLE"
	SemanticsWindowsACL    = "WINDOWS_ACL"
)

// binding 生命周期词汇(share_bindings.status)。Enabled 是初始态;
// Disabled 由协议 Provider 的启停路径维护(f7k.2+,§5.2 最低契约"绑定
// 启停"),本层只落事实、不驱动协议服务。
const (
	BindingEnabled  = "Enabled"
	BindingDisabled = "Disabled"
)

var semanticsVocabulary = map[string]bool{
	SemanticsNative:        true,
	SemanticsPOSIXPortable: true,
	SemanticsWindowsACL:    true,
}

// Binding 是一条 share_bindings 行:folder 的一个协议绑定事实。
type Binding struct {
	UID       string
	FolderUID string
	// Protocol 是归一(大写)后的协议 token(SMB/NFS/WEBDAV…)。
	Protocol string
	// ShareName 是该协议的公开名称(同一 folder 各协议可不同,§5.2)。
	ShareName       string
	AccessSemantics string
	// ConfigJSON 是协议特有配置(仅约束为合法 JSON 对象;键表归各协议
	// Provider,属 f7k.2+;"未记录"是空串)。
	ConfigJSON string
	Status     string
	// EntityVersion 是乐观并发计数器(初值 1),启停/配置变更 CAS 前进。
	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// BindingSpec 是挂接输入。Protocol/ShareName 必填;AccessSemantics 从
// 固定词汇表选取(typed SCHEMA_INVALID——词汇外值直接拒绝,不静默归一);
// ConfigJSON 非空时必须是合法 JSON 对象(jsonx.DecodeStrict 全纪律:
// 重复键、嵌套超限、trailing data 与未知键全拒)。
type BindingSpec struct {
	Protocol        string
	ShareName       string
	AccessSemantics string
	ConfigJSON      string
}

// validate 冻结最小充分性。协议 token 归一为大写(词汇表外协议不在此
// 拒绝:协议目录由 Provider 注册表决定,§5.2"发现/导入"先于语义);
// 语义词汇与配置形状是硬约束——词汇外语义参与冲突比对会产出不可解释
// 的告警,配置不是 JSON 对象进不了 Provider 渲染。
func (s BindingSpec) validate() (BindingSpec, error) {
	protocol := strings.ToUpper(strings.TrimSpace(s.Protocol))
	if protocol == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"share binding requires a protocol", "field", "protocol")
	}
	shareName := strings.TrimSpace(s.ShareName)
	if shareName == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"share binding requires a public share name", "field", "shareName")
	}
	semantics := strings.ToUpper(strings.TrimSpace(s.AccessSemantics))
	if !semanticsVocabulary[semantics] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("binding access semantics %q is not in the vocabulary (NATIVE/POSIX_PORTABLE/WINDOWS_ACL)", semantics),
			"field", "accessSemantics")
	}
	config := strings.TrimSpace(s.ConfigJSON)
	if config != "" {
		var doc map[string]any
		if err := jsonx.DecodeStrict([]byte(config), &doc); err != nil {
			return s, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("binding config must be a JSON object: %v", err),
				"field", "configJSON")
		}
	}
	s.Protocol, s.ShareName, s.AccessSemantics, s.ConfigJSON = protocol, shareName, semantics, config
	return s, nil
}

// ConflictWarning 是一条协议权限语义冲突告警:同一 folder 上两条 binding
// 的权限语义不一致(§5.2:多协议权限语义冲突显示警告,不强行统一)。
// Kind 固定 PERMISSION_SEMANTICS_MISMATCH;Detail 逐字写明双方协议与
// 语义,呈现层可直接上屏(证据不是散文)。
type ConflictWarning struct {
	FolderUID string `json:"folderUid"`
	ProtocolA string `json:"protocolA"`
	ProtocolB string `json:"protocolB"`
	Kind      string `json:"kind"`
	Detail    string `json:"detail"`
}

// WarningSemanticsMismatch 是唯一的告警种类(§5.2 只裁决了权限语义冲突;
// 其他"冲突"(公开名撞名等)没有已确认需求,不发明抽象——lessons 原则 10)。
const WarningSemanticsMismatch = "PERMISSION_SEMANTICS_MISMATCH"

// ConflictWarnings 是纯函数:在给定 binding 集上逐对比较 access_semantics,
// 语义不同即产一条告警。输入顺序决定输出顺序(调用方用 ListBindings 的
// 确定性序,同输入恒同输出);同一 folder 的全部 binding 两两成对,新挂
// binding 与既有兄弟的冲突和新挂腿自身无关的部分也如实呈现(告警是呈现,
// 不是状态)。零 IO、不落库——派生数据单一事实源在 binding 行。
func ConflictWarnings(bindings []Binding) []ConflictWarning {
	var out []ConflictWarning
	for i := 0; i < len(bindings); i++ {
		for j := i + 1; j < len(bindings); j++ {
			a, b := bindings[i], bindings[j]
			if a.AccessSemantics == b.AccessSemantics {
				continue
			}
			folderUID := a.FolderUID
			if folderUID == "" {
				folderUID = b.FolderUID
			}
			out = append(out, ConflictWarning{
				FolderUID: folderUID,
				ProtocolA: a.Protocol,
				ProtocolB: b.Protocol,
				Kind:      WarningSemanticsMismatch,
				Detail: fmt.Sprintf("%s binding declares %s permission semantics, %s binding declares %s; the folder's protocols are not unified (architecture.md §5.2)",
					a.Protocol, a.AccessSemantics, b.Protocol, b.AccessSemantics),
			})
		}
	}
	return out
}

// PublishResult 是 PublishBindings 的一条腿:spec、成功时的 binding 行与
// 告警集、失败时的 typed 错误。失败只属于本腿——兄弟 binding 的落库
// 状态与本条的 Err 无因果关系(§5.2:一个协议失败不阻断其他协议)。
type PublishResult struct {
	Spec     BindingSpec
	Binding  Binding
	Warnings []ConflictWarning
	Err      error
}

// PublishBindings 逐条执行 CreateBinding,把逐条结果按输入顺序返回。
// 逐腿独立事务是"一个 binding 失败不回滚其他"的结构性保证;folder
// 不存在时各腿各自得到同一 NOT_FOUND(失败腿不吞兄弟)。
func PublishBindings(ctx context.Context, db ControlDB, folderUID string, specs []BindingSpec) []PublishResult {
	out := make([]PublishResult, len(specs))
	for i, spec := range specs {
		b, warnings, err := CreateBinding(ctx, db, folderUID, spec)
		out[i] = PublishResult{Spec: spec, Binding: b, Warnings: warnings, Err: err}
	}
	return out
}

// CreateBinding 为 Active folder 挂一条协议 binding(独立单行事务)。
// 准入三件:folder 存在(NOT_FOUND);folder 未删除(墓碑上的挂接是
// DEPENDENCY_BLOCKED——名字与路径由新 folder 重建,binding 不复活旧
// 身份);同 folder 同协议 UNIQUE(typed ALREADY_EXISTS:重复挂接是
// 确定性冲突,不重试,§5.2 各 binding 独立意味着每协议一条)。
// 成功后在事务内读同 folder 兄弟并计算告警集:CreateBinding 返回的
// 是"加入本条后该 folder 的全部语义冲突",主记录照常落库——警告从不
// 回滚写入(§5.2"不强行统一,不阻塞写入")。
func CreateBinding(ctx context.Context, db ControlDB, folderUID string, spec BindingSpec) (Binding, []ConflictWarning, error) {
	spec, err := spec.validate()
	if err != nil {
		return Binding{}, nil, err
	}
	var binding Binding
	var warnings []ConflictWarning
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		f, err := getFolder(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		if f.Status == FolderDeleted {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("shared folder %s is deleted: bindings attach to an active folder only", folderUID),
				"uid", folderUID)
		}
		siblings, err := listBindings(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		now := time.Now()
		binding = Binding{
			UID:             ids.NewUID("shb-"),
			FolderUID:       folderUID,
			Protocol:        spec.Protocol,
			ShareName:       spec.ShareName,
			AccessSemantics: spec.AccessSemantics,
			ConfigJSON:      spec.ConfigJSON,
			Status:          BindingEnabled,
			EntityVersion:   1,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		n, err := opdb.New(tx).InsertSharingBinding(ctx, opdb.InsertSharingBindingParams{
			ID: binding.UID, FolderID: binding.FolderUID, Protocol: binding.Protocol,
			ShareName: binding.ShareName, AccessSemantics: binding.AccessSemantics,
			ConfigJson: binding.ConfigJSON, Status: binding.Status,
			CreatedAt: jsonx.FormatTime(binding.CreatedAt), UpdatedAt: jsonx.FormatTime(binding.UpdatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("protocol %s is already bound to shared folder %s", spec.Protocol, folderUID))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("sharing: insert binding affected %d rows, want 1", n))
		}
		warnings = ConflictWarnings(append(siblings, binding))
		return nil
	})
	if err != nil {
		return Binding{}, nil, err
	}
	return binding, warnings, nil
}

// GetBinding loads one binding by stable UID; a missing row is typed
// NOT_FOUND.
func GetBinding(ctx context.Context, db ControlDB, uid string) (Binding, error) {
	var b Binding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		b, err = getBinding(ctx, q, uid)
		return err
	})
	return b, err
}

func getBinding(ctx context.Context, q sqlite.Querier, uid string) (Binding, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSharingBinding(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return Binding{}, errs.E(errs.CodeNotFound, "share binding not found")
	}
	if err != nil {
		return Binding{}, fmt.Errorf("sharing: load binding %s: %w", uid, err)
	}
	return mapBindingColumns(row.ID, row.FolderID, row.Protocol, row.ShareName,
		row.AccessSemantics, row.ConfigJson, row.Status, row.EntityVersion,
		row.CreatedAt, row.UpdatedAt)
}

// ListBindings returns every binding of one folder in deterministic order
// (created_at, id——定宽时间戳字典序即时间序,lessons §4)。
func ListBindings(ctx context.Context, db ControlDB, folderUID string) ([]Binding, error) {
	var out []Binding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listBindings(ctx, q, folderUID)
		return err
	})
	return out, err
}

func listBindings(ctx context.Context, q sqlite.Querier, folderUID string) ([]Binding, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingBindings(ctx, folderUID)
	if err != nil {
		return nil, fmt.Errorf("sharing: list bindings: %w", err)
	}
	var out []Binding
	for _, row := range rows {
		b, err := mapBindingColumns(row.ID, row.FolderID, row.Protocol, row.ShareName,
			row.AccessSemantics, row.ConfigJson, row.Status, row.EntityVersion,
			row.CreatedAt, row.UpdatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// DeleteBinding 移除一条协议 binding(naslo-d9x.10):folder 删除守卫的
// 解除路径——share_bindings.folder_id 是 folder 删除的阻塞面,清掉引用
// 行删除才放行(delete_guard.go)。本动词只移除 NAS 侧引用行;协议资源
// (listener/share 配置)的实际停用与验证是协议 Provider 的写后观察
// (§5.2,f7k.2+),不在本路径宣称完成。控制库内今天没有引用
// share_bindings 的表(守卫面逐表核过),所以本动词不设前置阻塞;新引用
// 面出现时在此加守卫段,不经由本注释假设"永远无引用"。CAS:
// expectedVersion 是调用方读到的 entity_version,stale 提交 typed
// RESOURCE_VERSION_CONFLICT 并携带当前版本(§4.3);行不存在是 NOT_FOUND。
func DeleteBinding(ctx context.Context, db ControlDB, uid string, expectedVersion int64) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteSharingBindingCas(ctx, opdb.DeleteSharingBindingCasParams{
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return fmt.Errorf("sharing: delete binding: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("sharing: delete binding affected %d rows, want 1", n))
			}
			return classifyBindingDeleteConflict(ctx, tx, uid, expectedVersion)
		}
		return nil
	})
}

// EnableBinding / DisableBinding 是 binding 的启停动词(naslo-lzw;§5.2
// 最低契约「绑定启停」):Enabled/Disabled 是事实切换,不是过程——同一
// 目标态的重复提交幂等收敛(返回库内行,零写入、entity_version 不动);
// 事实翻转是 CAS 更新(expectedVersion 是调用方读到的 entity_version,
// stale 提交 typed RESOURCE_VERSION_CONFLICT 携带当前版本,§4.3);行
// 不存在 typed NOT_FOUND。本层只落事实、不驱动协议服务:协议面
// (smb.conf 段的 available 状态)的渲染与写后观察归 Provider 装配路径
// (调用方在本动词返回后重渲染+Apply+读回,见 cmd/nasd 装配)。
func EnableBinding(ctx context.Context, db ControlDB, uid string, expectedVersion int64) (Binding, error) {
	return setBindingStatus(ctx, db, uid, expectedVersion, BindingEnabled)
}

func DisableBinding(ctx context.Context, db ControlDB, uid string, expectedVersion int64) (Binding, error) {
	return setBindingStatus(ctx, db, uid, expectedVersion, BindingDisabled)
}

// setBindingStatus 是两个启停动词的共同执行体:单行写事务内读行(存在性
// 与幂等判定都基于库内事实,不基于调用方声明的版本)→ 已在目标态则零写
// 入返回 → 否则 CAS UPDATE(status 与 entity_version 同行前进,
// RowsAffected 两段式)→ 零行退出按库内现状归因(NOT_FOUND / 版本竞态)。
func setBindingStatus(ctx context.Context, db ControlDB, uid string, expectedVersion int64, status string) (Binding, error) {
	var b Binding
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		cur, err := getBinding(ctx, tx, uid)
		if err != nil {
			return err
		}
		if cur.Status == status {
			b = cur
			return nil
		}
		n, err := opdb.New(tx).SetSharingBindingStatusCas(ctx, opdb.SetSharingBindingStatusCasParams{
			Status: status, UpdatedAt: jsonx.FormatTime(time.Now()),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return fmt.Errorf("sharing: set binding %s status: %w", uid, err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("sharing: set binding %s status affected %d rows, want 1", uid, n))
			}
			// 零行:读行已确认存在,唯一可能是版本竞态——按库内现状归因
			// (§4.3:拒绝旧提交并回传当前版本,客户端基于新基线重读重提)。
			fresh, ferr := getBinding(ctx, tx, uid)
			if ferr != nil {
				return ferr
			}
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("share binding %s changed under the caller: expected entity_version %d, current %d",
					uid, expectedVersion, fresh.EntityVersion),
				"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(fresh.EntityVersion))
		}
		// 写后必观察:回读实际落库行再回执(状态/版本以库为准,不回显)。
		fresh, ferr := getBinding(ctx, tx, uid)
		if ferr != nil {
			return ferr
		}
		if fresh.Status != status {
			return errsInternal(fmt.Sprintf("sharing: binding %s status read-back = %q, want %q", uid, fresh.Status, status))
		}
		b = fresh
		return nil
	})
	if err != nil {
		return Binding{}, err
	}
	return b, nil
}

// classifyBindingDeleteConflict 把零行退出归因到具体 typed 冲突(存储域
// classifySpaceDeleteConflict 同款):不存在是 NOT_FOUND,版本竞态是
// RESOURCE_VERSION_CONFLICT 并携带当前值。
func classifyBindingDeleteConflict(ctx context.Context, q sqlite.Querier, uid string, expected int64) error {
	cur, err := getBinding(ctx, q, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("sharing: reload binding %s: %w", uid, err)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("share binding %s changed under the caller: expected entity_version %d, current %d",
			uid, expected, cur.EntityVersion),
		"uid", uid, "expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

// bindingRowScanner is used only by the documented dynamic-IN revocation
// exception, whose result shape still maps through mapBindingColumns.
type bindingRowScanner interface{ Scan(dest ...any) error }

func scanBinding(row bindingRowScanner) (Binding, error) {
	var id, folderID, protocol, shareName, accessSemantics, configJSON, status string
	var entityVersion int64
	var created, updated string
	err := row.Scan(&id, &folderID, &protocol, &shareName, &accessSemantics,
		&configJSON, &status, &entityVersion, &created, &updated)
	if err != nil {
		return Binding{}, fmt.Errorf("sharing: scan binding: %w", err)
	}
	return mapBindingColumns(id, folderID, protocol, shareName, accessSemantics,
		configJSON, status, entityVersion, created, updated)
}

// mapBindingColumns transfers every selected column, including config_json,
// into the domain model; corrupt timestamps are typed INTERNAL errors.
func mapBindingColumns(uid, folderUID, protocol, shareName, accessSemantics, configJSON,
	status string, entityVersion int64, created, updated string) (Binding, error) {
	b := Binding{
		UID: uid, FolderUID: folderUID, Protocol: protocol, ShareName: shareName,
		AccessSemantics: accessSemantics, ConfigJSON: configJSON,
		Status: status, EntityVersion: entityVersion,
	}
	var err error
	if b.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Binding{}, errsInternal(fmt.Sprintf("sharing: binding %s has corrupt created_at %q", uid, created))
	}
	if b.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Binding{}, errsInternal(fmt.Sprintf("sharing: binding %s has corrupt updated_at %q", uid, updated))
	}
	return b, nil
}

// FolderConflicts 是告警的呈现入口:读一个 folder 的全部 binding,
// 返回当前语义冲突告警集(纯派生,不落库;§5.2 冲突显示警告)。
func FolderConflicts(ctx context.Context, db ControlDB, folderUID string) ([]ConflictWarning, error) {
	var warnings []ConflictWarning
	err := db.Read(ctx, func(q sqlite.Querier) error {
		bindings, err := listBindings(ctx, q, folderUID)
		if err != nil {
			return err
		}
		warnings = ConflictWarnings(bindings)
		return nil
	})
	return warnings, err
}
