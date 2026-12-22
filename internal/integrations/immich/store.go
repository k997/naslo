// store.go — 协调状态持久面(README §3 固定状态模型的集成子集;
// v031 迁移,表契约见 migrations/v031_immich_integration.go)。本轮的
// 消费方就在本包(与 jellyfin 深度集成同款布局;策展样例包保持零持久
// 化):实例登记(§6.3)、principal → Immich 用户映射(§6.4,含密码
// 密封引用)、naslo session → 用户 session 绑定(§6.5)。
//
// 只保存协调集成所需状态,不复制上游业务数据库(§3 首句):时间线、
// 相册、人物等应用语义的事实源是 Immich 本体,不在 Naslo 再建索引
// (immich.md §6.6/§6.8 逐字)。
//
// 纪律(与 jellyfin store 同款):全部走 Read/Mutate;写后 RowsAffected
// 两段式(err 先上抛,n!=1 typed 冲突,n==0 不是成功);写后读回(原则
// 1);时间列 jsonx 定宽 UTC(30 字符)。
package immich

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB 是本集成的持久化消费侧小接口(方法集 = sqlite.DB;与
// identity 包同一形状,cmd 装配注入)。
type ControlDB interface {
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
}

// Store 是协调状态的读写面。
type Store struct {
	db ControlDB
}

// NewStore 接线持久面。
func NewStore(db ControlDB) *Store { return &Store{db: db} }

// InstanceState 是一个集成实例的协调状态行(README §3 状态模型的投影;
// allow_setup_baseline 见 baseline.go,§6.3;BaseURL 见 naslo-27se:
// 实例登记的可达基址——Manager 安装的官方应用其 compose env 在 Manager
// 数据目录,Core 的 BaseURL 解析器不可见,控制面/数据面寻址以本字段优先
// (非空即用),为空回落装配注入的 cfg.BaseURL)。
type InstanceState struct {
	AppInstanceUID      string
	BackendInstanceID   string // 策展契约探针观测的实例身份指纹
	BackendVersion      string // 已观察的上游版本
	SupportedContract   string // 已验收契约标识
	ManagementSecretRef string // §6.3 scoped 管理 key 的密封引用
	BootstrapSecretRef  string // 初始化管理员密码的密封引用(recovery secret)
	AllowSetupBaseline  string // §6.3 setup 入口基线(closed|open)
	ConfigFingerprint   string // 最后确认的配置基线(drift 比对)
	BaseURL             string // 登记的可达基址(空 = 回落 cfg.BaseURL 解析器)
	CreatedAt           string
	UpdatedAt           string
}

// PutInstance 写入(幂等 upsert)实例状态并读回。登记写与"恰好一个已
// 登记实例"策略在同一写事务内 count-first 互斥(naslo-6spr4):异键行在
// 场 = typed ALREADY_EXISTS 零副作用,同键重入幂等照旧。登记人负责把
// AllowSetupBaseline 置为 InitialSetupBaseline()(初始化完成即 closed);
// 基线的后续转移走 SetSetupBaseline(转移规则在域面裁决,不在本面放行)。
func (s *Store) PutInstance(ctx context.Context, st InstanceState) (InstanceState, error) {
	if err := ValidateSetupBaseline(st.AllowSetupBaseline); err != nil {
		return InstanceState{}, err
	}
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		// 恰一实例互斥(naslo-6spr4):调用方的 ListInstances 判空在事务
		// 外,是 check-then-act——两个并发登记(不同 appInstanceUID)可
		// 双双过检各插一行,resolveInstance 从此以"多于一个实例"typed 冲
		// 突楔死全部产品路由且无产品路径摘除整行。判定因此进本写事务:
		// BEGIN IMMEDIATE 串行化写者,后到方在这里看到先到方已提交的异
		// 键行,typed ALREADY_EXISTS(写事务回滚,零副作用);异键指登记
		// 行的 app_instance_uid 不同——同键重入(幂等重登记/VerifyInstance
		// 契约前进/connect 固定键收敛)是 upsert 的合法形态,不受影响。
		rows, err := opdb.New(tx).ListImmichInstances(ctx)
		if err != nil {
			return fmt.Errorf("immich: count instances before write: %w", err)
		}
		for _, row := range rows {
			if row.AppInstanceUid != st.AppInstanceUID {
				return errs.E(errs.CodeAlreadyExists,
					"an immich integration instance is already registered; the photos product resolves exactly one instance",
					"registered", itoa(len(rows)))
			}
		}
		existing, existingErr := opdb.New(tx).GetImmichInstance(ctx, st.AppInstanceUID)
		if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
			return fmt.Errorf("immich: inspect instance before write: %w", existingErr)
		}
		n, err := opdb.New(tx).PutImmichInstance(ctx, opdb.PutImmichInstanceParams{
			AppInstanceUid: st.AppInstanceUID, BackendInstanceID: st.BackendInstanceID,
			BackendVersion: st.BackendVersion, SupportedContract: st.SupportedContract,
			ManagementSecretRef: st.ManagementSecretRef, BootstrapSecretRef: st.BootstrapSecretRef,
			AllowSetupBaseline: st.AllowSetupBaseline, ConfigFingerprint: st.ConfigFingerprint,
			BaseUrl: st.BaseURL, CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("immich: put instance affected %d rows", n))
		}
		row, err := opdb.New(tx).GetImmichInstance(ctx, st.AppInstanceUID)
		if err != nil {
			return fmt.Errorf("immich: verify instance after write: %w", err)
		}
		observed := immichInstanceState(row.AppInstanceUid, row.BackendInstanceID, row.BackendVersion,
			row.SupportedContract, row.ManagementSecretRef, row.BootstrapSecretRef,
			row.AllowSetupBaseline, row.ConfigFingerprint, row.BaseUrl, row.CreatedAt, row.UpdatedAt)
		// Conflict updates intentionally preserve created_at and
		// allow_setup_baseline. Verify every field this upsert accepts while
		// retaining those existing values.
		want := st
		if existingErr == nil {
			want.CreatedAt = existing.CreatedAt
			want.AllowSetupBaseline = existing.AllowSetupBaseline
		}
		if observed != want {
			return errs.E(errs.CodeInternal, "immich: instance write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return InstanceState{}, err
	}
	// 写后读回(原则 1)。
	return s.GetInstance(ctx, st.AppInstanceUID)
}

func immichInstanceState(appInstanceUID, backendInstanceID, backendVersion, supportedContract,
	managementSecretRef, bootstrapSecretRef, allowSetupBaseline, configFingerprint, baseURL,
	createdAt, updatedAt string) InstanceState {
	return InstanceState{
		AppInstanceUID: appInstanceUID, BackendInstanceID: backendInstanceID,
		BackendVersion: backendVersion, SupportedContract: supportedContract,
		ManagementSecretRef: managementSecretRef, BootstrapSecretRef: bootstrapSecretRef,
		AllowSetupBaseline: allowSetupBaseline, ConfigFingerprint: configFingerprint,
		BaseURL: baseURL, CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
}

// GetInstance 读回实例状态;不存在 = typed NOT_FOUND(mapping 事实缺席)。
func (s *Store) GetInstance(ctx context.Context, appInstanceUID string) (InstanceState, error) {
	var st InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImmichInstance(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					fmt.Sprintf("immich integration state for app instance %s is absent", appInstanceUID),
					photosErrorKey, photosMappingMissing)
			}
			return err
		}
		st = immichInstanceState(row.AppInstanceUid, row.BackendInstanceID, row.BackendVersion,
			row.SupportedContract, row.ManagementSecretRef, row.BootstrapSecretRef,
			row.AllowSetupBaseline, row.ConfigFingerprint, row.BaseUrl, row.CreatedAt, row.UpdatedAt)
		return nil
	})
	return st, err
}

// DeleteInstance 摘除实例状态行(PutInstance 的逆动词,naslo-z7qd;与
// jellyfin 深度集成同批同形状、各自实现不共享代码):官方应用被卸载时,
// Core 侧停止对外声明该集成实例——否则能力探针仍报"已登记",Photos 面
// 会继续朝一个已拆除的容器寻址。语义:
//   - 行本已缺席 = 幂等成功(0 行);重进不是错误,读后缺席即终态;
//   - RowsAffected 两段式(原则 2):err 先上抛,已读出行在场时 n!=1 是
//     typed 冲突,绝不把 0 行更新当成功;
//   - 行与它铸出的两个密封凭据信封(管理 key / bootstrap 管理员口令)在
//     同一写事务内同生共死(protection DeleteExternalRepo 的同款先例);
//     信封销毁后按写后必观察重读,仍读得到 = typed INTERNAL;
//   - 映射普通用户的口令/session 密封引用住在 user_mappings /
//     session_bindings 行上,那些行不在本动词范围(其逆动词归各自面)。
func (s *Store) DeleteInstance(ctx context.Context, appInstanceUID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		row, err := opdb.New(tx).GetImmichInstance(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("immich: inspect instance before delete: %w", err)
		}
		n, err := opdb.New(tx).DeleteImmichInstance(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("immich: delete instance affected %d rows, want 1", n),
				"uid", appInstanceUID, "rows", fmt.Sprint(n))
		}
		if _, err := opdb.New(tx).GetImmichInstance(ctx, appInstanceUID); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return fmt.Errorf("immich: verify instance deletion: %w", err)
			}
			return errs.E(errs.CodeInternal,
				"immich: instance row remains after deletion", "uid", appInstanceUID)
		}
		for _, ref := range []string{row.ManagementSecretRef, row.BootstrapSecretRef} {
			if err := destroySealedRef(ctx, tx, "immich", appInstanceUID, ref); err != nil {
				return err
			}
		}
		return nil
	})
}

// destroySealedRef 销毁一个密封凭据信封(secret_blobs 行;本包零凭据明文,
// 只按引用定位)。销毁后重读:仍读得到 = typed INTERNAL(销毁未发生,绝不
// 冒充成功)。空引用 = 历史遗留行本就无信封,照常删行。
func destroySealedRef(ctx context.Context, tx *sql.Tx, pkg, uid, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return nil
	}
	if err := opdb.New(tx).DeleteSecret(ctx, ref); err != nil {
		return fmt.Errorf("%s: destroy sealed credential %s of instance %s: %w", pkg, ref, uid, err)
	}
	if _, err := opdb.New(tx).GetSecret(ctx, ref); !errors.Is(err, sql.ErrNoRows) {
		if err != nil {
			return fmt.Errorf("%s: verify sealed credential destruction of %s: %w", pkg, ref, err)
		}
		return errs.E(errs.CodeInternal,
			pkg+": the sealed credential envelope survived its destruction readback",
			"uid", uid, "ref", ref)
	}
	return nil
}

// ListInstances 列出全部集成实例(Photos 产品面解析"唯一活动实例"用)。
func (s *Store) ListInstances(ctx context.Context) ([]InstanceState, error) {
	var out []InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListImmichInstances(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, immichInstanceState(row.AppInstanceUid, row.BackendInstanceID,
				row.BackendVersion, row.SupportedContract, row.ManagementSecretRef,
				row.BootstrapSecretRef, row.AllowSetupBaseline, row.ConfigFingerprint,
				row.BaseUrl, row.CreatedAt, row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// SetSetupBaseline 裁决并落地一次 §6.3 基线转移:现值读出 → 域规则
// (ValidSetupTransition)放行 → 单事务条件更新。转移被拒是 typed
// SCHEMA_INVALID(带现值),不是静默服从;0 行更新不是成功(原则 2)。
func (s *Store) SetSetupBaseline(ctx context.Context, appInstanceUID, to string) (InstanceState, error) {
	if err := ValidateSetupBaseline(to); err != nil {
		return InstanceState{}, err
	}
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		current, err := opdb.New(tx).GetImmichSetupBaseline(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					fmt.Sprintf("immich integration state for app instance %s is absent", appInstanceUID),
					photosErrorKey, photosMappingMissing)
			}
			return err
		}
		if !ValidSetupTransition(current, to) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("immich setup baseline transition %s → %s is not a valid §6.3 transition", current, to),
				"field", "allowSetupBaseline", "current", current)
		}
		updatedAt := nowStamp(time.Now())
		n, err := opdb.New(tx).UpdateImmichSetupBaseline(ctx, opdb.UpdateImmichSetupBaselineParams{
			AllowSetupBaseline: to, UpdatedAt: updatedAt, AppInstanceUid: appInstanceUID,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("immich: set setup baseline affected %d rows", n))
		}
		observed, err := opdb.New(tx).GetImmichInstance(ctx, appInstanceUID)
		if err != nil {
			return fmt.Errorf("immich: verify setup baseline after write: %w", err)
		}
		if observed.AppInstanceUid != appInstanceUID || observed.AllowSetupBaseline != to || observed.UpdatedAt != updatedAt {
			return errs.E(errs.CodeInternal, "immich: setup baseline write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return InstanceState{}, err
	}
	// 写后读回(原则 1):基线以读回值为准。
	return s.GetInstance(ctx, appInstanceUID)
}

// UserMapping 是 principal ↔ Immich 普通用户的稳定映射行(§6.4:记录
// principal_uid → Immich user UUID → 加密口令引用)。
type UserMapping struct {
	AppInstanceUID    string
	PrincipalUID      string
	BackendUserID     string // Immich user UUID(稳定关联键)
	BackendEmail      string // §6.4 内部登录标识(仅满足上游唯一登录)
	BackendName       string // 仅诊断呈现,不是关联键
	PasswordSecretRef string // 随机密码的密封引用(§6.5 登录凭据)
	UpdatedAt         string
}

// PutUserMapping 写入(幂等 upsert)映射并读回。
func (s *Store) PutUserMapping(ctx context.Context, m UserMapping) (UserMapping, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutImmichUserMapping(ctx, opdb.PutImmichUserMappingParams{
			AppInstanceUid: m.AppInstanceUID, PrincipalUid: m.PrincipalUID,
			BackendUserID: m.BackendUserID, BackendEmail: m.BackendEmail,
			BackendName: m.BackendName, PasswordSecretRef: m.PasswordSecretRef, UpdatedAt: m.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("immich: put user mapping affected %d rows", n))
		}
		row, err := opdb.New(tx).GetImmichUserMapping(ctx,
			opdb.GetImmichUserMappingParams{AppInstanceUid: m.AppInstanceUID, PrincipalUid: m.PrincipalUID})
		if err != nil {
			return fmt.Errorf("immich: verify user mapping after write: %w", err)
		}
		observed := UserMapping{
			AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
			BackendUserID: row.BackendUserID, BackendEmail: row.BackendEmail,
			BackendName: row.BackendName, PasswordSecretRef: row.PasswordSecretRef,
			UpdatedAt: row.UpdatedAt,
		}
		if observed != m {
			return errs.E(errs.CodeInternal, "immich: user mapping write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return UserMapping{}, err
	}
	return s.GetUserMapping(ctx, m.AppInstanceUID, m.PrincipalUID)
}

// GetUserMapping 读回映射(不存在 = typed NOT_FOUND + mapping_missing)。
func (s *Store) GetUserMapping(ctx context.Context, appInstanceUID, principalUID string) (UserMapping, error) {
	var m UserMapping
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImmichUserMapping(ctx,
			opdb.GetImmichUserMappingParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					"no stable backend user mapping for this principal and app instance",
					photosErrorKey, photosMappingMissing)
			}
			return err
		}
		m = UserMapping{
			AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
			BackendUserID: row.BackendUserID, BackendEmail: row.BackendEmail,
			BackendName: row.BackendName, PasswordSecretRef: row.PasswordSecretRef,
			UpdatedAt: row.UpdatedAt,
		}
		return nil
	})
	return m, err
}

// ListUserMappings 列出实例的全部映射(授权面批量撤销/恢复用)。
func (s *Store) ListUserMappings(ctx context.Context, appInstanceUID string) ([]UserMapping, error) {
	var out []UserMapping
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListImmichUserMappings(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, UserMapping{
				AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
				BackendUserID: row.BackendUserID, BackendEmail: row.BackendEmail,
				BackendName: row.BackendName, PasswordSecretRef: row.PasswordSecretRef,
				UpdatedAt: row.UpdatedAt,
			})
		}
		return nil
	})
	return out, err
}

// SessionBinding 是 naslo session ↔ Immich 用户 session(§6.5
// accessToken 的密封引用)的绑定行。SessionID 是持久化键 =
// auth.TokenHashHex(原始 naslo 会话 token)的哈希形态(naslo-30m5:原始
// 会话 token 从不落库,与 identity 会话域同一纪律)。折算在生产供给装饰
// 器(cmd/nasd integration_sessions.go),存量行归一在装配期;本存储对
// 词形不敏感、原样存取。
type SessionBinding struct {
	SessionID         string // 持久化键:原始会话 token 的 SHA-256 hex
	AppInstanceUID    string
	PrincipalUID      string
	BackendSessionRef string // 密封引用(不是 token 明文,§8.1)
	UpdatedAt         string
}

// PutSessionBinding 写入(幂等 upsert)会话绑定并读回。
func (s *Store) PutSessionBinding(ctx context.Context, b SessionBinding) (SessionBinding, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutImmichSessionBinding(ctx, opdb.PutImmichSessionBindingParams{
			SessionID: b.SessionID, AppInstanceUid: b.AppInstanceUID,
			PrincipalUid: b.PrincipalUID, BackendSessionRef: b.BackendSessionRef, UpdatedAt: b.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("immich: put session binding affected %d rows", n))
		}
		row, err := opdb.New(tx).GetImmichSessionBinding(ctx, b.SessionID)
		if err != nil {
			return fmt.Errorf("immich: verify session binding after write: %w", err)
		}
		observed := SessionBinding{
			SessionID: row.SessionID, AppInstanceUID: row.AppInstanceUid,
			PrincipalUID: row.PrincipalUid, BackendSessionRef: row.BackendSessionRef,
			UpdatedAt: row.UpdatedAt,
		}
		if observed != b {
			return errs.E(errs.CodeInternal, "immich: session binding write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return SessionBinding{}, err
	}
	return s.GetSessionBinding(ctx, b.SessionID)
}

// GetSessionBinding 读回会话绑定(缺席 = NOT_FOUND + mapping_missing:
// 该 naslo session 尚未建立后端 session)。
func (s *Store) GetSessionBinding(ctx context.Context, sessionID string) (SessionBinding, error) {
	var b SessionBinding
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImmichSessionBinding(ctx, sessionID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					"this naslo session has no bound backend photos session",
					photosErrorKey, photosMappingMissing)
			}
			return err
		}
		b = SessionBinding{
			SessionID: row.SessionID, AppInstanceUID: row.AppInstanceUid,
			PrincipalUID: row.PrincipalUid, BackendSessionRef: row.BackendSessionRef,
			UpdatedAt: row.UpdatedAt,
		}
		return nil
	})
	return b, err
}

// DeleteSessionBinding 撤销会话绑定(先撤销上游 session,再摘绑定;
// 0 行 = 已撤销,幂等成立)。
func (s *Store) DeleteSessionBinding(ctx context.Context, sessionID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteImmichSessionBinding(ctx, sessionID)
		if err != nil {
			return err
		}
		if n < 0 || n > 1 {
			return errs.E(errs.CodeInternal, "immich: session binding delete affected an invalid row count", "rows", fmt.Sprint(n))
		}
		_, err = opdb.New(tx).GetImmichSessionBinding(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("immich: verify session binding deletion: %w", err)
		}
		return errs.E(errs.CodeInternal, "immich: session binding remains after deletion")
	})
}

// AccessRevocation 是一次「撤销使用权」的持久事实(README §4.3:150 逐字
// "取消应用使用权:关闭该主体对该应用的入口,并同步后端策略;不等于删除
// 后端用户"):(app_instance_uid, principal_uid) 主键,重复撤销幂等覆盖
// revoked_at(撤销不是可重复授予,但重复执行不报错——会话清理腿每次都要
// 能重跑)。撤销只关门:后端映射行与上游用户都不动(v036 迁移,表契约见
// migrations/v036_integration_access_revocations.go)。
type AccessRevocation struct {
	AppInstanceUID string
	PrincipalUID   string
	RevokedAt      string
}

// PutAccessRevocation 写入(幂等 upsert)撤销事实并读回。
func (s *Store) PutAccessRevocation(ctx context.Context, r AccessRevocation) (AccessRevocation, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutImmichAccessRevocation(ctx, opdb.PutImmichAccessRevocationParams{
			AppInstanceUid: r.AppInstanceUID, PrincipalUid: r.PrincipalUID, RevokedAt: r.RevokedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("immich: put access revocation affected %d rows", n))
		}
		row, err := opdb.New(tx).GetImmichAccessRevocation(ctx,
			opdb.GetImmichAccessRevocationParams{AppInstanceUid: r.AppInstanceUID, PrincipalUid: r.PrincipalUID})
		if err != nil {
			return fmt.Errorf("immich: verify access revocation after write: %w", err)
		}
		observed := AccessRevocation{AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid, RevokedAt: row.RevokedAt}
		if observed != r {
			return errs.E(errs.CodeInternal, "immich: access revocation write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return AccessRevocation{}, err
	}
	// 写后读回(原则 1)。
	return s.GetAccessRevocation(ctx, r.AppInstanceUID, r.PrincipalUID)
}

// GetAccessRevocation 读回撤销事实;缺席 = typed NOT_FOUND(未撤销是正常
// 路径,入口门只判命中,不另设状态词)。
func (s *Store) GetAccessRevocation(ctx context.Context, appInstanceUID, principalUID string) (AccessRevocation, error) {
	var r AccessRevocation
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImmichAccessRevocation(ctx,
			opdb.GetImmichAccessRevocationParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					"no access revocation fact for this principal and app instance")
			}
			return err
		}
		r = AccessRevocation{AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid, RevokedAt: row.RevokedAt}
		return nil
	})
	return r, err
}

// ListSessionBindingsOfPrincipal 列出一个主体在一个实例下的全部 session
// 绑定(主体级撤销/禁用腿的摘除清单与写后观察读法)。
func (s *Store) ListSessionBindingsOfPrincipal(ctx context.Context, appInstanceUID, principalUID string) ([]SessionBinding, error) {
	var out []SessionBinding
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListImmichPrincipalSessionBindings(ctx,
			opdb.ListImmichPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, SessionBinding{
				SessionID: row.SessionID, AppInstanceUID: row.AppInstanceUid,
				PrincipalUID: row.PrincipalUid, BackendSessionRef: row.BackendSessionRef,
				UpdatedAt: row.UpdatedAt,
			})
		}
		return nil
	})
	return out, err
}

// DeletePrincipalSessionBindings 摘除主体在一个实例下的全部绑定(先撤上
// 游 session,再摘绑定);返回删除行数,0 行 = 没有绑定,幂等成立。
func (s *Store) DeletePrincipalSessionBindings(ctx context.Context, appInstanceUID, principalUID string) (int64, error) {
	var deleted int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, err := opdb.New(tx).ListImmichPrincipalSessionBindings(ctx,
			opdb.ListImmichPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return fmt.Errorf("immich: inspect principal session bindings before deletion: %w", err)
		}
		n, err := opdb.New(tx).DeleteImmichPrincipalSessionBindings(ctx,
			opdb.DeleteImmichPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return err
		}
		rows, err := opdb.New(tx).ListImmichPrincipalSessionBindings(ctx,
			opdb.ListImmichPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return fmt.Errorf("immich: verify principal session binding deletion: %w", err)
		}
		if n != int64(len(before)) || len(rows) != 0 {
			return errs.E(errs.CodeInternal, "immich: principal session binding delete read-back disagrees with affected rows",
				"before", fmt.Sprint(len(before)), "deleted", fmt.Sprint(n), "remaining", fmt.Sprint(len(rows)))
		}
		deleted = n
		return nil
	})
	return deleted, err
}

// nowStamp 是定宽 UTC 时间列的统一产出(jsonx 全库规范形态)。
func nowStamp(t time.Time) string { return jsonx.FormatTime(t) }
