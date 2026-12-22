package api

// storage_migrations.go — Storage Space 显式迁移 HTTP 面(naslo-d3z.2,
// architecture.md §5.1「显式空间迁移采用『目标准备 → 数据复制/校验 →
// 处理写入窗口 → 切换后端绑定 → 验证引用』;不能证明外部写已停止时
// 保留源并拒绝破坏性切换」)。语义全部在 internal/domain/storage
// (migration.go 的状态机 + space_migrations 台账);本面零复制,typed
// 拒绝逐字透传。
//
// 端点(路由在 storage_spaces.go 的 Handler,Migration surface 注入时
// 才存在):
//
//	POST /api/v1/storage/spaces/{uid}/migrate
//	    启动并同步执行迁移。请求是目标侧事实(与 create-disk 同形的
//	    身份期望)+ 复制期暂挂点。三态结果如实投影:拒绝即零写/终态行
//	    (MIGRATION_WRITE_WINDOW_OPEN = 保留源拒绝破坏切换;
//	    MIGRATION_VERIFY_FAILED = 摘要不一致拒绝);UNCERTAIN/
//	    COMMIT_UNCERTAIN 以 200 + 行投影返回(outcome 字段如实),等
//	    adjudicate 恢复判定——结果不明不是 5xx 传输错误。
//	GET /api/v1/storage/spaces/{uid}/migrations
//	    迁移尝试史(一行 = 一次尝试;终态行是证据,永不复写)。
//	GET /api/v1/storage/migrations/{migrationUid}
//	POST /api/v1/storage/migrations/{migrationUid}/adjudicate
//	    恢复判定(同步):按观察结算 SUCCEEDED/FAILED;终态不复活,同一
//	    migrator 的活跃 RUNNING 行 typed MIGRATION_NOT_ADJUDICABLE 拒绝。
//
// 面内纪律与 storage_spaces.go 同源:会话门、严格解码、16 KiB 预算、
// errs 信封、空集是 [] 不是 null。
//
// 角色门(naslo-7pn,2026-10-07 裁决,architecture.md §5.1):migrate 与
// adjudicate 是 admin-only——迁移是替盘执行(目标准备含格式化目标盘,
// 与创建/销毁同族的产品管理动作,§5.1/§11.2),adjudicate 是 UNCERTAIN
// 台账行的恢复判定(按观察结算,终态不可逆的基础设施决策);两者过注入
// 的 MigrationAuthorize(certs.go 同款:构造期 nil 拒绝,会话门→角色门→
// 形状门)。迁移史/台账行读面(两个 GET)保持会话门,不因角色门收窄。

import (
	"context"
	"net/http"
)

// StorageMigrateRequest 是迁移请求的 wire 形状(域 MigrateSpaceRequest
// 的传输投影;目标身份期望来自方案/确认时刻)。
type StorageMigrateRequest struct {
	DeviceMajorMinor  string `json:"deviceMajorMinor"`
	DeviceRef         string `json:"deviceRef"`
	ExpectedWWN       string `json:"expectedWwn,omitempty"`
	ExpectedSerial    string `json:"expectedSerial,omitempty"`
	ExpectedSizeBytes int64  `json:"expectedSizeBytes,omitempty"`
	FSType            string `json:"fsType"`
	// StagingMountPoint 是复制期目标的暂挂点(必须异于产品挂载点)。
	StagingMountPoint string `json:"stagingMountPoint"`
	// AdvancedStorage/SharedOwnershipConfirmed 是请求级高级准入授权
	// (2026-10-21 设备分类裁决;缺席且目标为高级/共享类 = typed 428)。
	AdvancedStorage          bool `json:"advancedStorage,omitempty"`
	SharedOwnershipConfirmed bool `json:"sharedOwnershipConfirmed,omitempty"`
}

// StorageMigrationView 是一条迁移尝试的投影(域 SpaceMigration 逐字段
// 镜像;摘要/失败原因/写入窗口证据都随行,证据可回查)。
type StorageMigrationView struct {
	UID      string `json:"uid"`
	SpaceUID string `json:"spaceUid"`
	Phase    string `json:"phase"`
	Outcome  string `json:"outcome"`

	TargetDeviceRef    string `json:"targetDeviceRef"`
	TargetMajorMinor   string `json:"targetMajorMinor"`
	TargetFSType       string `json:"targetFsType"`
	TargetStagingMount string `json:"targetStagingMount"`
	TargetFsUUID       string `json:"targetFsUuid,omitempty"`
	SourceFsUUID       string `json:"sourceFsUuid,omitempty"`
	SourceDeviceRef    string `json:"sourceDeviceRef,omitempty"`
	SourceDigest       string `json:"sourceDigest,omitempty"`
	TargetDigest       string `json:"targetDigest,omitempty"`

	FailPhase  string `json:"failPhase,omitempty"`
	FailCode   string `json:"failCode,omitempty"`
	FailReason string `json:"failReason,omitempty"`
	Note       string `json:"note,omitempty"`

	EntityVersion int64  `json:"entityVersion"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// StorageMigrationSurface 是迁移传输面的消费者侧小接口(装配在
// internal/domain/storage 的 SpaceMigrator 之上实现;typed 拒绝逐字
// 透传)。
type StorageMigrationSurface interface {
	// Migrate 启动并同步执行一次显式迁移(域 MigrateSpaceRequest 的投影)。
	Migrate(ctx context.Context, actorUID, spaceUID string, req StorageMigrateRequest) (StorageMigrationView, error)
	// ListMigrations 一个空间的迁移尝试史(老到新)。
	ListMigrations(ctx context.Context, spaceUID string) ([]StorageMigrationView, error)
	// GetMigration 读一次尝试的台账行。
	GetMigration(ctx context.Context, migrationUID string) (StorageMigrationView, error)
	// Adjudicate 恢复判定(UNCERTAIN/COMMIT_UNCERTAIN → 按观察结算)。
	Adjudicate(ctx context.Context, actorUID, migrationUID string) (StorageMigrationView, error)
}

// handleMigrate 启动并同步执行迁移(同步 200 + 行投影;拒绝/不确定都
// 以事实应答,见文件头)。管理角色门先于形状门(naslo-7pn:替盘执行
// admin-only)。principal 只取会话,绝不取请求体。
func (s *StorageSpacesService) handleMigrate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req StorageMigrateRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.migration.Migrate(r.Context(), principal.UID, r.PathValue("uid"), req)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleListMigrations 迁移尝试史(空集是 [] 不是 null)。
func (s *StorageSpacesService) handleListMigrations(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	views, err := s.migration.ListMigrations(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if views == nil {
		views = []StorageMigrationView{}
	}
	writeJSON(w, http.StatusOK, views)
}

// handleGetMigration 读一次尝试的台账行。
func (s *StorageSpacesService) handleGetMigration(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.migration.GetMigration(r.Context(), r.PathValue("migrationUid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleAdjudicate 恢复判定(同步 200 + 结算后的行投影)。管理角色门
// 同 migrate(naslo-7pn:UNCERTAIN 行的恢复判定是不可逆的基础设施决策,
// admin-only)。
func (s *StorageSpacesService) handleAdjudicate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.migration.Adjudicate(r.Context(), principal.UID, r.PathValue("migrationUid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
