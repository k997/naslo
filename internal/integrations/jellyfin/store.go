// store.go — 协调状态持久面(README §3 固定状态模型的集成子集;
// v025 迁移,表契约见 migrations/v025_jellyfin_integration.go)。
//
// 只保存协调集成所需状态,不复制上游业务数据库(§3 首句):
//   - jellyfin_instances:app_instance_uid ↔ backend_instance_id/版本/
//     契约/管理 key 密封引用/配置指纹;
//   - jellyfin_user_mappings:principal_uid → backend_user_id(稳定映射;
//     名字/email 不是关联键,§3 逐字);
//   - jellyfin_session_bindings:naslo_session → backend_session_ref
//     (密封引用,不是 token 明文);
//   - jellyfin_library_bindings:resource_binding(Shared Folder ↔ 库)
//   - mount_path + §5.5.1 主体集(授权判定的事实源)。
//
// 纪律:全部走 Read/Mutate;写后 RowsAffected 两段式(err 先上抛,
// n!=1 typed 冲突,n==0 不是成功);时间列 jsonx 定宽 UTC(30 字符)。
package jellyfin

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

// InstanceState 是一个集成实例的协调状态行(README §3 状态模型的投影)。
//
// BaseURL 是实例登记的可达基址(naslo-27se):Manager 安装的官方应用其
// compose env 在 Manager 数据目录,Core 的 BaseURL 解析器(读 Core
// DataDir/apps-compose)不可见——实例行登记发布基址后,控制面/数据面
// 寻址以本字段优先(非空即用),为空回落装配注入的 cfg.BaseURL(compose
// env 兜底,harness 路径行为不变)。
type InstanceState struct {
	AppInstanceUID      string
	BackendInstanceID   string // Jellyfin ServerId(实例身份指纹)
	BackendVersion      string // 已观察的上游版本
	SupportedContract   string // 已验收契约标识
	ManagementSecretRef string // 管理 key 的密封引用
	BootstrapSecretRef  string // bootstrap 管理密码的密封引用(recovery secret)
	ConfigFingerprint   string // 最后确认的配置基线(drift 比对)
	BaseURL             string // 登记的可达基址(空 = 回落 cfg.BaseURL 解析器)
	CreatedAt           string
	UpdatedAt           string
}

// PutInstance 写入(幂等 upsert)实例状态并读回。登记写与"恰好一个已
// 登记实例"策略在同一写事务内 count-first 互斥(naslo-6spr4):异键行在
// 场 = typed ALREADY_EXISTS 零副作用,同键重入幂等照旧。
func (s *Store) PutInstance(ctx context.Context, st InstanceState) (InstanceState, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		// 恰一实例互斥(naslo-6spr4):调用方的 ListInstances 判空在事务
		// 外,是 check-then-act——两个并发登记(不同 appInstanceUID)可
		// 双双过检各插一行,resolveInstance 从此以"多于一个实例"typed 冲
		// 突楔死全部产品路由且无产品路径摘除整行。判定因此进本写事务:
		// BEGIN IMMEDIATE 串行化写者,后到方在这里看到先到方已提交的异
		// 键行,typed ALREADY_EXISTS(写事务回滚,零副作用);异键指登记
		// 行的 app_instance_uid 不同——同键重入(幂等重登记/VerifyInstance
		// 契约前进/connect 固定键收敛)是 upsert 的合法形态,不受影响。
		rows, err := opdb.New(tx).ListJellyfinInstances(ctx)
		if err != nil {
			return fmt.Errorf("jellyfin: count instances before write: %w", err)
		}
		for _, row := range rows {
			if row.AppInstanceUid != st.AppInstanceUID {
				return errs.E(errs.CodeAlreadyExists,
					"a jellyfin integration instance is already registered; the media product resolves exactly one instance",
					"registered", itoa(len(rows)))
			}
		}
		existing, existingErr := opdb.New(tx).GetJellyfinInstance(ctx, st.AppInstanceUID)
		if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
			return fmt.Errorf("jellyfin: inspect instance before write: %w", existingErr)
		}
		n, err := opdb.New(tx).PutJellyfinInstance(ctx, opdb.PutJellyfinInstanceParams{
			AppInstanceUid: st.AppInstanceUID, BackendInstanceID: st.BackendInstanceID,
			BackendVersion: st.BackendVersion, SupportedContract: st.SupportedContract,
			ManagementSecretRef: st.ManagementSecretRef, BootstrapSecretRef: st.BootstrapSecretRef,
			ConfigFingerprint: st.ConfigFingerprint, BaseUrl: st.BaseURL,
			CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put instance affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinInstance(ctx, st.AppInstanceUID)
		if err != nil {
			return fmt.Errorf("jellyfin: verify instance after write: %w", err)
		}
		observed := jellyfinInstanceState(row.AppInstanceUid, row.BackendInstanceID, row.BackendVersion,
			row.SupportedContract, row.ManagementSecretRef, row.BootstrapSecretRef,
			row.ConfigFingerprint, row.BaseUrl, row.CreatedAt, row.UpdatedAt)
		want := st
		if existingErr == nil {
			// The upsert conflict clause intentionally leaves created_at intact.
			want.CreatedAt = existing.CreatedAt
		}
		if observed != want {
			return errs.E(errs.CodeInternal, "jellyfin: instance write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return InstanceState{}, err
	}
	// 写后读回(原则 1)。
	return s.GetInstance(ctx, st.AppInstanceUID)
}

// GetInstance 读回实例状态;不存在 = typed NOT_FOUND(mapping 事实缺席)。
func (s *Store) GetInstance(ctx context.Context, appInstanceUID string) (InstanceState, error) {
	var st InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinInstance(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return mediaErr(errs.CodeNotFound, stateMappingMissing,
					fmt.Sprintf("jellyfin integration state for app instance %s is absent", appInstanceUID))
			}
			return err
		}
		st = jellyfinInstanceState(row.AppInstanceUid, row.BackendInstanceID, row.BackendVersion,
			row.SupportedContract, row.ManagementSecretRef, row.BootstrapSecretRef,
			row.ConfigFingerprint, row.BaseUrl, row.CreatedAt, row.UpdatedAt)
		return nil
	})
	return st, err
}

// DeleteInstance 摘除实例状态行(PutInstance 的逆动词,naslo-z7qd):官方
// 应用被卸载时,Core 侧停止对外声明该集成实例——否则能力探针仍报
// "已登记",Media 面会继续朝一个已拆除的容器寻址。语义:
//   - 行本已缺席 = 幂等成功(0 行);重进不是错误,读后缺席即终态;
//   - RowsAffected 两段式(原则 2):err 先上抛,已读出行在场时 n!=1 是
//     typed 冲突,绝不把 0 行更新当成功;
//   - 行与它铸出的两个密封凭据信封(管理 key / bootstrap 口令)在同一写
//     事务内同生共死(protection DeleteExternalRepo 的同款先例,行与信封
//     不分离);信封销毁后按写后必观察重读,仍读得到 = typed INTERNAL
//     (销毁未发生,绝不冒充成功);
//   - 从属行(user_mappings / session_bindings / library_bindings /
//     access_revocations)不在本动词范围:它们由各自面的动词写入,其逆动词
//     也归那些面。同名 uid 重新登记时对应 upsert 覆盖;陈旧的会话绑定在
//     新实例上以 typed 拒绝收口(后端 session 已随旧容器销毁),不构成
//     越权面。
func (s *Store) DeleteInstance(ctx context.Context, appInstanceUID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		row, err := opdb.New(tx).GetJellyfinInstance(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("jellyfin: inspect instance before delete: %w", err)
		}
		n, err := opdb.New(tx).DeleteJellyfinInstance(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("jellyfin: delete instance affected %d rows, want 1", n),
				"uid", appInstanceUID, "rows", fmt.Sprint(n))
		}
		if _, err := opdb.New(tx).GetJellyfinInstance(ctx, appInstanceUID); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return fmt.Errorf("jellyfin: verify instance deletion: %w", err)
			}
			return errs.E(errs.CodeInternal,
				"jellyfin: instance row remains after deletion", "uid", appInstanceUID)
		}
		for _, ref := range []string{row.ManagementSecretRef, row.BootstrapSecretRef} {
			if err := destroySealedRef(ctx, tx, "jellyfin", appInstanceUID, ref); err != nil {
				return err
			}
		}
		return nil
	})
}

// destroySealedRef 销毁一个密封凭据信封(secret_blobs 行;本包零凭据明文,
// 只按引用定位)。销毁后重读:仍读得到 = typed INTERNAL(销毁未发生,绝不
// 冒充成功)。空引用 = 历史遗留行本就无信封,照常删行(终态一致,证成来自
// 读回的缺席)。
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

// ListInstances 列出全部集成实例(Media 产品面解析"唯一活动实例"用)。
func (s *Store) ListInstances(ctx context.Context) ([]InstanceState, error) {
	var out []InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListJellyfinInstances(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, jellyfinInstanceState(row.AppInstanceUid, row.BackendInstanceID,
				row.BackendVersion, row.SupportedContract, row.ManagementSecretRef,
				row.BootstrapSecretRef, row.ConfigFingerprint, row.BaseUrl,
				row.CreatedAt, row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// UserMapping 是 principal ↔ 后端普通用户的稳定映射行。
type UserMapping struct {
	AppInstanceUID string
	PrincipalUID   string
	BackendUserID  string
	BackendName    string
	UpdatedAt      string
}

func jellyfinInstanceState(appInstanceUID, backendInstanceID, backendVersion, supportedContract,
	managementSecretRef, bootstrapSecretRef, configFingerprint, baseURL, createdAt, updatedAt string) InstanceState {
	return InstanceState{
		AppInstanceUID: appInstanceUID, BackendInstanceID: backendInstanceID,
		BackendVersion: backendVersion, SupportedContract: supportedContract,
		ManagementSecretRef: managementSecretRef, BootstrapSecretRef: bootstrapSecretRef,
		ConfigFingerprint: configFingerprint, BaseURL: baseURL,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
}

// PutUserMapping 写入(幂等)映射并读回。
func (s *Store) PutUserMapping(ctx context.Context, m UserMapping) (UserMapping, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutJellyfinUserMapping(ctx, opdb.PutJellyfinUserMappingParams{
			AppInstanceUid: m.AppInstanceUID, PrincipalUid: m.PrincipalUID,
			BackendUserID: m.BackendUserID, BackendName: m.BackendName, UpdatedAt: m.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put user mapping affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinUserMapping(ctx,
			opdb.GetJellyfinUserMappingParams{AppInstanceUid: m.AppInstanceUID, PrincipalUid: m.PrincipalUID})
		if err != nil {
			return fmt.Errorf("jellyfin: verify user mapping after write: %w", err)
		}
		observed := UserMapping{
			AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
			BackendUserID: row.BackendUserID, BackendName: row.BackendName, UpdatedAt: row.UpdatedAt,
		}
		if observed != m {
			return errs.E(errs.CodeInternal, "jellyfin: user mapping write did not persist accepted fields")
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
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinUserMapping(ctx,
			opdb.GetJellyfinUserMappingParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return mediaErr(errs.CodeNotFound, stateMappingMissing,
					"no stable backend user mapping for this principal and app instance")
			}
			return err
		}
		m = UserMapping{
			AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
			BackendUserID: row.BackendUserID, BackendName: row.BackendName, UpdatedAt: row.UpdatedAt,
		}
		return nil
	})
	return m, err
}

// ListUserMappings 列出实例的全部映射(策略授权面批量更新用)。
func (s *Store) ListUserMappings(ctx context.Context, appInstanceUID string) ([]UserMapping, error) {
	var out []UserMapping
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListJellyfinUserMappings(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, UserMapping{
				AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid,
				BackendUserID: row.BackendUserID, BackendName: row.BackendName, UpdatedAt: row.UpdatedAt,
			})
		}
		return nil
	})
	return out, err
}

// SessionBinding 是 naslo session ↔ 后端 session(密封引用)的绑定行。
// SessionID 是持久化键 = auth.TokenHashHex(原始 naslo 会话 token)的哈
// 希形态(naslo-30m5:原始会话 token 从不落库,与 identity 会话域同一纪
// 律)。折算在生产供给装饰器(cmd/nasd integration_sessions.go),存量行
// 归一在装配期;本存储对词形不敏感、原样存取。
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
		n, err := opdb.New(tx).PutJellyfinSessionBinding(ctx, opdb.PutJellyfinSessionBindingParams{
			SessionID: b.SessionID, AppInstanceUid: b.AppInstanceUID,
			PrincipalUid: b.PrincipalUID, BackendSessionRef: b.BackendSessionRef, UpdatedAt: b.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put session binding affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinSessionBinding(ctx, b.SessionID)
		if err != nil {
			return fmt.Errorf("jellyfin: verify session binding after write: %w", err)
		}
		observed := SessionBinding{
			SessionID: row.SessionID, AppInstanceUID: row.AppInstanceUid,
			PrincipalUID: row.PrincipalUid, BackendSessionRef: row.BackendSessionRef,
			UpdatedAt: row.UpdatedAt,
		}
		if observed != b {
			return errs.E(errs.CodeInternal, "jellyfin: session binding write did not persist accepted fields")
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
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinSessionBinding(ctx, sessionID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return mediaErr(errs.CodeNotFound, stateMappingMissing,
					"this naslo session has no bound backend media session")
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
		n, err := opdb.New(tx).DeleteJellyfinSessionBinding(ctx, sessionID)
		if err != nil {
			return err
		}
		if n < 0 || n > 1 {
			return errs.E(errs.CodeInternal, "jellyfin: session binding delete affected an invalid row count", "rows", fmt.Sprint(n))
		}
		_, err = opdb.New(tx).GetJellyfinSessionBinding(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("jellyfin: verify session binding deletion: %w", err)
		}
		return errs.E(errs.CodeInternal, "jellyfin: session binding remains after deletion")
	})
}

// LibraryBinding 是 resource_binding 行:Shared Folder 集合 ↔ Jellyfin 库
// (§5.5.1 的主体集是授权判定的事实源)。
//
// 挂载路径(§5.5 多 SharedFolder 挂载面):一个库可含多个 Shared
// Folder,每个各有自己的容器内受控挂载路径。MountPaths 是全部路径(建
// 库请求的声明顺序);MountPath 是首路径(视图投影的既定字段)。持久
// 列 mount_path(TEXT NOT NULL,v025)自本面起存 canonical JSON 路径数
// 组;读取兼容旧单路径字面量(同一未发布特性早期竖切产物),按单元素
// 集还原。
type LibraryBinding struct {
	AppInstanceUID    string
	LibraryUID        string // naslo 稳定库 ID
	JellyfinLibraryID string // 上游 CollectionFolder ItemId
	JellyfinName      string
	CollectionType    string
	MountPath         string   // 首个容器内受控挂载路径(视图投影字段)
	MountPaths        []string // 全部容器内受控挂载路径(声明顺序)
	SharedFolders     []string
	AllowedPrincipals []string
	UpdatedAt         string
}

// mountPathsOf 归一一条绑定行的挂载路径集:MountPaths 在场用它,否则从
// MountPath 还原单元素集(调用方只填首路径的形状也成立)。
func mountPathsOf(b LibraryBinding) []string {
	if len(b.MountPaths) > 0 {
		return b.MountPaths
	}
	if b.MountPath == "" {
		return nil
	}
	return []string{b.MountPath}
}

// decodeMountPaths 解 mount_path 列:canonical JSON 数组为本位;非 JSON
// 字面量 = 旧单路径形态,按单元素集还原(读面兼容,不再产生)。
func decodeMountPaths(raw string) ([]string, error) {
	var paths []string
	if err := jsonx.DecodeStrict([]byte(raw), &paths); err == nil {
		return paths, nil
	}
	if raw == "" {
		return nil, errs.E(errs.CodeInternal, "jellyfin: library binding records no mount path")
	}
	return []string{raw}, nil
}

func equalStringSlices(a, b []string) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func jellyfinLibraryBinding(appInstanceUID, libraryUID, jellyfinLibraryID, jellyfinName,
	collectionType, mountPath, folders, principals, updatedAt string) (LibraryBinding, error) {
	b := LibraryBinding{
		AppInstanceUID: appInstanceUID, LibraryUID: libraryUID,
		JellyfinLibraryID: jellyfinLibraryID, JellyfinName: jellyfinName,
		CollectionType: collectionType, MountPath: mountPath, UpdatedAt: updatedAt,
	}
	paths, err := decodeMountPaths(mountPath)
	if err != nil {
		return LibraryBinding{}, err
	}
	b.MountPaths = paths
	b.MountPath = paths[0]
	if err := jsonx.DecodeStrict([]byte(folders), &b.SharedFolders); err != nil {
		return LibraryBinding{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: shared folders binding is not canonical JSON: %v", err))
	}
	if err := jsonx.DecodeStrict([]byte(principals), &b.AllowedPrincipals); err != nil {
		return LibraryBinding{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: principals binding is not canonical JSON: %v", err))
	}
	return b, nil
}

// PutLibraryBinding 写入(幂等)库绑定并读回。mount_path 列存全部挂载
// 路径的 canonical JSON 数组(空集是装配缺损,typed 拒绝——绑定行没有
// "无挂载路径"的合法形态)。
func (s *Store) PutLibraryBinding(ctx context.Context, b LibraryBinding) (LibraryBinding, error) {
	paths := mountPathsOf(b)
	if len(paths) == 0 {
		return LibraryBinding{}, errs.E(errs.CodeSchemaInvalid,
			"jellyfin: a library binding requires at least one mount path")
	}
	b.MountPath = paths[0]
	b.MountPaths = paths
	folders, err := jsonx.CanonicalJSON(b.SharedFolders)
	if err != nil {
		return LibraryBinding{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode shared folders: %v", err))
	}
	principals, err := jsonx.CanonicalJSON(b.AllowedPrincipals)
	if err != nil {
		return LibraryBinding{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode principals: %v", err))
	}
	mounts, err := jsonx.CanonicalJSON(paths)
	if err != nil {
		return LibraryBinding{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode mount paths: %v", err))
	}
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutJellyfinLibraryBinding(ctx, opdb.PutJellyfinLibraryBindingParams{
			AppInstanceUid: b.AppInstanceUID, LibraryUid: b.LibraryUID,
			JellyfinLibraryID: b.JellyfinLibraryID, JellyfinName: b.JellyfinName,
			CollectionType: b.CollectionType, MountPath: string(mounts),
			SharedFolders: string(folders), AllowedPrincipals: string(principals), UpdatedAt: b.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put library binding affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinLibraryBinding(ctx,
			opdb.GetJellyfinLibraryBindingParams{AppInstanceUid: b.AppInstanceUID, LibraryUid: b.LibraryUID})
		if err != nil {
			return fmt.Errorf("jellyfin: verify library binding after write: %w", err)
		}
		observed, err := jellyfinLibraryBinding(row.AppInstanceUid, row.LibraryUid, row.JellyfinLibraryID,
			row.JellyfinName, row.CollectionType, row.MountPath, row.SharedFolders,
			row.AllowedPrincipals, row.UpdatedAt)
		if err != nil {
			return fmt.Errorf("jellyfin: decode library binding after write: %w", err)
		}
		if observed.AppInstanceUID != b.AppInstanceUID || observed.LibraryUID != b.LibraryUID ||
			observed.JellyfinLibraryID != b.JellyfinLibraryID || observed.JellyfinName != b.JellyfinName ||
			observed.CollectionType != b.CollectionType || observed.MountPath != b.MountPath ||
			!equalStringSlices(observed.MountPaths, b.MountPaths) ||
			!equalStringSlices(observed.SharedFolders, b.SharedFolders) ||
			!equalStringSlices(observed.AllowedPrincipals, b.AllowedPrincipals) || observed.UpdatedAt != b.UpdatedAt {
			return errs.E(errs.CodeInternal, "jellyfin: library binding write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return LibraryBinding{}, err
	}
	return s.GetLibraryBinding(ctx, b.AppInstanceUID, b.LibraryUID)
}

// GetLibraryBinding 读回库绑定。
func (s *Store) GetLibraryBinding(ctx context.Context, appInstanceUID, libraryUID string) (LibraryBinding, error) {
	var b LibraryBinding
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinLibraryBinding(ctx,
			opdb.GetJellyfinLibraryBindingParams{AppInstanceUid: appInstanceUID, LibraryUid: libraryUID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return mediaErr(errs.CodeNotFound, stateLibraryUnavailable, "no such library binding")
			}
			return err
		}
		b, err = jellyfinLibraryBinding(row.AppInstanceUid, row.LibraryUid, row.JellyfinLibraryID,
			row.JellyfinName, row.CollectionType, row.MountPath, row.SharedFolders,
			row.AllowedPrincipals, row.UpdatedAt)
		if err != nil {
			return err
		}
		return nil
	})
	return b, err
}

// ListLibraryBindings 列出实例的全部库绑定(策略授权 + 管理列表用)。
func (s *Store) ListLibraryBindings(ctx context.Context, appInstanceUID string) ([]LibraryBinding, error) {
	var out []LibraryBinding
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListJellyfinLibraryBindings(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			b, err := jellyfinLibraryBinding(row.AppInstanceUid, row.LibraryUid, row.JellyfinLibraryID,
				row.JellyfinName, row.CollectionType, row.MountPath, row.SharedFolders,
				row.AllowedPrincipals, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return nil
	})
	return out, err
}

// DeleteLibraryBinding 摘除库绑定(0 行 = 已缺席,幂等)。
func (s *Store) DeleteLibraryBinding(ctx context.Context, appInstanceUID, libraryUID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteJellyfinLibraryBinding(ctx,
			opdb.DeleteJellyfinLibraryBindingParams{AppInstanceUid: appInstanceUID, LibraryUid: libraryUID})
		if err != nil {
			return err
		}
		if n < 0 || n > 1 {
			return errs.E(errs.CodeInternal, "jellyfin: library binding delete affected an invalid row count", "rows", fmt.Sprint(n))
		}
		_, err = opdb.New(tx).GetJellyfinLibraryBinding(ctx,
			opdb.GetJellyfinLibraryBindingParams{AppInstanceUid: appInstanceUID, LibraryUid: libraryUID})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("jellyfin: verify library binding deletion: %w", err)
		}
		return errs.E(errs.CodeInternal, "jellyfin: library binding remains after deletion")
	})
}

// AccessRevocation 是一条「撤销使用权」事实行(§4.3:150"取消应用使用
// 权:关闭该主体对该应用的入口,并同步后端策略;不等于删除后端用户";
// 表契约见 migrations/v036_integration_access_revocations.go)。撤销是对
// 既有 (app_instance, principal) 关系的陈述,不是可重复授予;重复撤销
// 幂等覆盖 revoked_at(会话清理腿每次都要能重跑)。
type AccessRevocation struct {
	AppInstanceUID string
	PrincipalUID   string
	RevokedAt      string // jsonx.FormatTime 定宽 30 字符
}

// PutAccessRevocation 写入(幂等 upsert)撤权事实并读回。
func (s *Store) PutAccessRevocation(ctx context.Context, r AccessRevocation) (AccessRevocation, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutJellyfinAccessRevocation(ctx, opdb.PutJellyfinAccessRevocationParams{
			AppInstanceUid: r.AppInstanceUID, PrincipalUid: r.PrincipalUID, RevokedAt: r.RevokedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put access revocation affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinAccessRevocation(ctx,
			opdb.GetJellyfinAccessRevocationParams{AppInstanceUid: r.AppInstanceUID, PrincipalUid: r.PrincipalUID})
		if err != nil {
			return fmt.Errorf("jellyfin: verify access revocation after write: %w", err)
		}
		observed := AccessRevocation{AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid, RevokedAt: row.RevokedAt}
		if observed != r {
			return errs.E(errs.CodeInternal, "jellyfin: access revocation write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return AccessRevocation{}, err
	}
	// 写后读回(原则 1)。
	return s.GetAccessRevocation(ctx, r.AppInstanceUID, r.PrincipalUID)
}

// GetAccessRevocation 读回撤权事实(缺席 = typed NOT_FOUND:未撤销是
// 入口门的正常路径,门里只判命中)。
func (s *Store) GetAccessRevocation(ctx context.Context, appInstanceUID, principalUID string) (AccessRevocation, error) {
	var r AccessRevocation
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinAccessRevocation(ctx,
			opdb.GetJellyfinAccessRevocationParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound,
					"no access revocation is recorded for this principal and app instance")
			}
			return err
		}
		r = AccessRevocation{AppInstanceUID: row.AppInstanceUid, PrincipalUID: row.PrincipalUid, RevokedAt: row.RevokedAt}
		return nil
	})
	return r, err
}

// ListSessionBindingsOfPrincipal 列出一个主体在一个实例上的全部会话绑定
// (撤销使用权/禁用腿用它留存引用,摘绑后逐个驱逐进程内 token 缓存)。
func (s *Store) ListSessionBindingsOfPrincipal(ctx context.Context, appInstanceUID, principalUID string) ([]SessionBinding, error) {
	var out []SessionBinding
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListJellyfinPrincipalSessionBindings(ctx,
			opdb.ListJellyfinPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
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

// CollectionOwnership 是一条合集属主登记行(naslo-au18;表契约见
// migrations/v080_jellyfin_collection_ownerships.go):collection 写动词经
// 管理 key 上游无属主校验、BoxSet 也无创建者面可比对,属主事实由 naslo
// 在 CreateCollection 时登记,后续写动词按本行断言。行缺席 = 未经 naslo
// 创建(上游原生/外部 BoxSet),写动词 fail-closed 拒绝。
type CollectionOwnership struct {
	AppInstanceUID string
	CollectionID   string
	BackendUserID  string // 属主 = 创建者会话的映射后端用户(经 user_mappings 关联主体)
	UpdatedAt      string // jsonx.FormatTime 定宽 30 字符
}

// PutCollectionOwnership 写入(幂等 upsert)属主登记并读回。
func (s *Store) PutCollectionOwnership(ctx context.Context, o CollectionOwnership) (CollectionOwnership, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).PutJellyfinCollectionOwnership(ctx, opdb.PutJellyfinCollectionOwnershipParams{
			AppInstanceUid: o.AppInstanceUID, CollectionID: o.CollectionID,
			BackendUserID: o.BackendUserID, UpdatedAt: o.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: put collection ownership affected %d rows", n))
		}
		row, err := opdb.New(tx).GetJellyfinCollectionOwnership(ctx, opdb.GetJellyfinCollectionOwnershipParams{
			AppInstanceUid: o.AppInstanceUID, CollectionID: o.CollectionID})
		if err != nil {
			return fmt.Errorf("jellyfin: verify collection ownership after write: %w", err)
		}
		observed := CollectionOwnership{
			AppInstanceUID: row.AppInstanceUid, CollectionID: row.CollectionID,
			BackendUserID: row.BackendUserID, UpdatedAt: row.UpdatedAt,
		}
		if observed != o {
			return errs.E(errs.CodeInternal, "jellyfin: collection ownership write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return CollectionOwnership{}, err
	}
	// 写后读回(原则 1)。
	return s.GetCollectionOwnership(ctx, o.AppInstanceUID, o.CollectionID)
}

// GetCollectionOwnership 读回属主登记(缺席 = typed NOT_FOUND +
// mapping_missing:属主事实缺席,写动词的属主门据此拒绝,不当作"无属主
// 约束"继续)。
func (s *Store) GetCollectionOwnership(ctx context.Context, appInstanceUID, collectionID string) (CollectionOwnership, error) {
	var o CollectionOwnership
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinCollectionOwnership(ctx,
			opdb.GetJellyfinCollectionOwnershipParams{AppInstanceUid: appInstanceUID, CollectionID: collectionID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return mediaErr(errs.CodeNotFound, stateMappingMissing,
					"no naslo-registered owner for this collection")
			}
			return err
		}
		o = CollectionOwnership{
			AppInstanceUID: row.AppInstanceUid, CollectionID: row.CollectionID,
			BackendUserID: row.BackendUserID, UpdatedAt: row.UpdatedAt,
		}
		return nil
	})
	return o, err
}

// DeleteCollectionOwnership 摘除属主登记(合集删除的收口腿;0 行 = 已
// 缺席,幂等;读回缺席才结算,不冒充干净成功)。
func (s *Store) DeleteCollectionOwnership(ctx context.Context, appInstanceUID, collectionID string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteJellyfinCollectionOwnership(ctx, opdb.DeleteJellyfinCollectionOwnershipParams{
			AppInstanceUid: appInstanceUID, CollectionID: collectionID})
		if err != nil {
			return err
		}
		if n < 0 || n > 1 {
			return errs.E(errs.CodeInternal, "jellyfin: collection ownership delete affected an invalid row count",
				"rows", fmt.Sprint(n))
		}
		_, err = opdb.New(tx).GetJellyfinCollectionOwnership(ctx, opdb.GetJellyfinCollectionOwnershipParams{
			AppInstanceUid: appInstanceUID, CollectionID: collectionID})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("jellyfin: verify collection ownership deletion: %w", err)
		}
		return errs.E(errs.CodeInternal, "jellyfin: collection ownership remains after deletion")
	})
}

// DeletePrincipalSessionBindings 摘除主体在一个实例上的全部会话绑定
// (§4.3:149"撤销已知后端会话"的绑定半边;上游 session 撤销走
// SetUserDisabled 的实机事实——禁用后活 token 立即 401)。
// 0 行 = 已缺席,幂等;返回删除行数。
func (s *Store) DeletePrincipalSessionBindings(ctx context.Context, appInstanceUID, principalUID string) (int64, error) {
	var deleted int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, err := opdb.New(tx).ListJellyfinPrincipalSessionBindings(ctx,
			opdb.ListJellyfinPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return fmt.Errorf("jellyfin: inspect principal session bindings before deletion: %w", err)
		}
		n, err := opdb.New(tx).DeleteJellyfinPrincipalSessionBindings(ctx,
			opdb.DeleteJellyfinPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return err
		}
		rows, err := opdb.New(tx).ListJellyfinPrincipalSessionBindings(ctx,
			opdb.ListJellyfinPrincipalSessionBindingsParams{AppInstanceUid: appInstanceUID, PrincipalUid: principalUID})
		if err != nil {
			return fmt.Errorf("jellyfin: verify principal session binding deletion: %w", err)
		}
		if n != int64(len(before)) || len(rows) != 0 {
			return errs.E(errs.CodeInternal, "jellyfin: principal session binding delete read-back disagrees with affected rows",
				"before", fmt.Sprint(len(before)), "deleted", fmt.Sprint(n), "remaining", fmt.Sprint(len(rows)))
		}
		deleted = n
		return nil
	})
	return deleted, err
}

// nowStamp 是定宽 UTC 时间列的统一产出(jsonx 全库规范形态)。
func nowStamp(t time.Time) string { return jsonx.FormatTime(t) }
