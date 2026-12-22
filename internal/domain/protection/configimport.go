package protection

// configimport.go — 配置导入(naslo-lrj.4,architecture.md §13「导入
// 先检查包和版本,预览可匹配与缺失资源……缺失绑定保持未匹配、不执行
// 后端变更」+「凭据恢复后撤销旧会话,不能复活旧登录」;
// docs/lessons/identity-security.md §2「恢复的 DB 配旧会话:恢复流程
// 同事务 REVOKE 全部 ACTIVE session」)。
//
// 三段面:
//
//	PreviewConfigImport  解密→验包(受限 tar/digest/schema 闸/完整性/
//	                     外键/身份连续性)→与目标库做资源投影差异(两
//	                     臂如实列),零变更。
//	ApplyConfigImport    操作员确认门(无 confirm typed 428)→决策锚
//	                     重验(preview 的 manifest digest 漂移即拒)
//	                     →全灭会话(identity-security.md §2)→安全
//	                     副本→Online Backup API 反向恢复→恢复后读回
//	                     复核(写后必观察)。
//
// 会话全灭的次序裁决:恢复的 DB 不得配旧会话。会话店是文件原子重写
// (一次 rename 即提交),页拷贝不是 SQL 事务,「同事务」的可行等价是
// 先全灭(AllRevoke)再恢复:任何时刻都不存在「已恢复的库 + 活旧会
// 话」的并存窗口;若恢复在其后失败,代价是旧世界里多杀了一轮会话
// (操作员重登录),而不是安全不变量被破。AllRevoke 失败则导入中止,
// 库一个字节未动(fail-closed)。
//
// 差异预览:投影 = 固定的绑定承载表(storage_spaces / Active 的
// shared_folders 与 apps / backup_tasks),按 (kind, uid) 对齐,两臂
// ——OnlyInExport(导出有/目标无)与 OnlyInTarget(目标有/导出无)
// ——如实列出,不猜测、不自动认领同名资源(§13)。导入本体不执行
// 任何后端变更:恢复是控制库整库替换,外部后端世界一个都不碰。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ResourceRef 是差异预览里一个被投影的资源(绑定承载行)。
type ResourceRef struct {
	Kind string // space | share | app | backup-task
	ID   string
	Name string
}

func (r ResourceRef) key() string { return r.Kind + "|" + r.ID }

// ConfigPreview 是导入预览:包事实 + 两臂差异。零变更。
type ConfigPreview struct {
	Manifest       configManifest
	ManifestDigest string
	// OnlyInExport:导出有/目标无(恢复后将指向本机不存在的后端——
	// 保持未匹配,不执行后端变更)。
	OnlyInExport []ResourceRef
	// OnlyInTarget:目标有/导出无(将被恢复的库移出视野的现有绑定)。
	OnlyInTarget []ResourceRef
}

// SessionRevoker 是「恢复后 session 全灭」的消费端口(identity-
// security.md §2)。naslo-avp 会话迁库后 AllRevoke 带 ctx,组合根经
// configImportRevokerAdapter(用脱离请求的 Background)满足本端口——
// 恢复动作不得随请求 ctx 半途而废。nil 端口 = 拒绝导入(fail-closed:
// 没有全灭面,不换库)。
type SessionRevoker interface {
	AllRevoke() (int64, error)
}

// ImportReceipt 是一次成功导入的事实。
type ImportReceipt struct {
	RevokedSessions int64
	SchemaVersion   int64
	DBIncarnation   string
	// RetiredIdentityRecords 是恢复后世界里钉在退休身份(已删主体,uid
	// 永不复用)名下的文件身份记录数(§6.1「恢复后需核对留存账号及文件
	// 身份记录」的报告半边;RETAIN 语义=健康形状,如实报告不拒绝——不
	// 转授由 uid 铸造纪律结构性保证)。留存账号半边(密封凭据/通行密钥/
	// 在途仪式 ↔ 主体行的配对)是恢复验证的硬闸:拆散=UNCERTAIN,换库
	// 结局不成立(见 restoreSnapshotVerified)。
	RetiredIdentityRecords int64
}

// PreviewConfigImport 解密并验证归档,与目标库做两臂差异预览;不改
// 任何状态。
func PreviewConfigImport(ctx context.Context, db *sqlite.DB, vault ArchiveVault, archivePath, identityPath string) (ConfigPreview, error) {
	if vault == nil {
		return ConfigPreview{}, errs.E(errs.CodeInternal, "protection: archive vault is required (装配注入,无 fail-open 默认)")
	}
	preview := ConfigPreview{}
	err := withExtractedSnapshot(ctx, vault, archivePath, identityPath, func(manifest configManifest, manifestDigest string, snapshotPath string) error {
		if err := configarchive.ValidateSnapshotDB(ctx, snapshotPath, manifest, archiveNamespace); err != nil {
			return err
		}
		exported, err := projectResourcesOpen(ctx, snapshotPath)
		if err != nil {
			return err
		}
		target, err := projectResources(ctx, db)
		if err != nil {
			return err
		}
		preview.OnlyInExport, preview.OnlyInTarget = diffResources(exported, target)
		preview.Manifest = manifest
		preview.ManifestDigest = manifestDigest
		return nil
	})
	if err != nil {
		return ConfigPreview{}, err
	}
	return preview, nil
}

// ApplyConfigImport 执行导入:确认门 → 决策锚重验 → 会话全灭 → 安全
// 副本 → 反向 Online Backup 恢复 → 恢复后读回复核。任何失败如实报告
// 已落的事实,绝不把「恢复没证明」折成「旧世界还在」。
func ApplyConfigImport(ctx context.Context, db *sqlite.DB, vault ArchiveVault, revoker SessionRevoker, archivePath, identityPath, approvedManifestDigest string, confirm bool) (ImportReceipt, error) {
	if !confirm {
		return ImportReceipt{}, errs.E(errs.CodePreconditionRequired,
			"config import replaces the control database and requires explicit confirmation",
			"action", "config-import", "confirm", "required")
	}
	if revoker == nil {
		return ImportReceipt{}, errs.E(errs.CodeInternal,
			"protection: session revoker is required for config import (恢复的 DB 不得配旧会话,fail-closed)")
	}
	var receipt ImportReceipt
	err := withExtractedSnapshot(ctx, vault, archivePath, identityPath, func(manifest configManifest, digest string, snapshotPath string) error {
		if err := configarchive.ValidateSnapshotDB(ctx, snapshotPath, manifest, archiveNamespace); err != nil {
			return err
		}
		// 决策锚:操作员确认过的 manifest 与现在解出的这一份必须同
		// 一(preview→apply 窗口内被换包 = typed 冲突,绝不静默采新)。
		if approvedManifestDigest == "" {
			return errs.E(errs.CodeSchemaInvalid,
				"config import requires the previewed manifest digest as the decision anchor",
				"field", "approvedManifestDigest")
		}
		if digest != approvedManifestDigest {
			return errs.E(errs.CodeVersionConflict,
				"config archive changed since the preview was approved; re-preview required",
				"approved", configarchive.ShortDigest(approvedManifestDigest), "present", configarchive.ShortDigest(digest))
		}
		// 会话全灭(先灭后换:任何时刻不存在恢复的库配活旧会话)。
		revoked, err := revoker.AllRevoke()
		if err != nil {
			return fmt.Errorf("protection: revoke all sessions before restore: %w", err)
		}
		receipt.RevokedSessions = revoked
		return restoreSnapshotVerified(ctx, db, snapshotPath, manifest, &receipt)
	})
	if err != nil {
		return ImportReceipt{}, err
	}
	return receipt, nil
}

// restoreSnapshotVerified 换库并读回复核:安全副本 → 反向 backup →
// schema/完整性/外键三重复核。复核不过或恢复失败都是「结局未证明」
// (CodeOperationUncertain)——安全副本路径随错误给出,绝不折成伪
// 终态。
func restoreSnapshotVerified(ctx context.Context, db *sqlite.DB, snapshotPath string, manifest configManifest, receipt *ImportReceipt) error {
	// 安全副本是换库的前提(fail-closed:没有回退锚,不动库)。
	tmpDir, err := os.MkdirTemp("", "naslo-config-restore-*")
	if err != nil {
		return fmt.Errorf("protection: create restore workdir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	keepPath := filepath.Join(tmpDir, "pre-restore-keep.db")
	if err := db.Backup(ctx, keepPath); err != nil {
		return fmt.Errorf("protection: pre-restore safety backup failed; the live database is untouched: %w", err)
	}
	if err := db.RestoreSnapshot(ctx, snapshotPath); err != nil {
		return errs.E(errs.CodeOperationUncertain,
			"config import: snapshot restore did not prove completion; verify before reuse",
			"cause", err.Error(),
			"preRestoreCopy", keepPath)
	}
	// 写后必观察:恢复后的库必须自我证明(schema/化身一致 + 完整 +
	// 外键干净 + 留存账号身份配对),并把退休身份名下的文件身份记录数
	// 核对进回执。任何一条不过 = 换库结局未证明。
	if err := verifyRestoredDB(ctx, db, manifest, receipt); err != nil {
		return errs.E(errs.CodeOperationUncertain,
			"config import: restored database failed verification",
			"cause", err.Error(),
			"preRestoreCopy", keepPath)
	}
	receipt.SchemaVersion = manifest.SchemaVersion
	receipt.DBIncarnation = manifest.DBIncarnation
	return nil
}

// verifyRestoredDB 读回复核恢复后的活库(状态闸:internal/configarchive.
// ValidateDBState,按本域码回答;身份连续性硬闸在其中——留存账号的密封
// 半边必须逐行配得上主体行,拆散=换库结局未证明),并把「文件身份记录」
// 核对半边的退休身份计数如实填进回执(§6.1,显式报告不拒绝)。任何一条
// 不过都是 CodeOperationUncertain,安全副本路径随错误给出。
func verifyRestoredDB(ctx context.Context, db *sqlite.DB, manifest configManifest, receipt *ImportReceipt) error {
	return db.Read(ctx, func(q sqlite.Querier) error {
		if err := configarchive.ValidateDBState(ctx, q, manifest, archiveNamespace); err != nil {
			return err
		}
		n, err := configarchive.CountRetiredIdentityRecords(ctx, q)
		if err != nil {
			return fmt.Errorf("count retired identity records: %w", err)
		}
		receipt.RetiredIdentityRecords = n
		return nil
	})
}

// ---- 资源投影与两臂差异 ----

// projectResources 对活库做资源投影(只读)。
func projectResources(ctx context.Context, db *sqlite.DB) ([]ResourceRef, error) {
	var out []ResourceRef
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = collectResources(ctx, q)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("protection: project target resources: %w", err)
	}
	return out, nil
}

// projectResourcesOpen 对快照文件做资源投影(独立只读打开)。
func projectResourcesOpen(ctx context.Context, snapshotPath string) ([]ResourceRef, error) {
	q, err := sqlite.OpenReadOnlyFile(snapshotPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = q.Close() }()
	out, err := collectResources(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("protection: project exported resources: %w", err)
	}
	return out, nil
}

// collectResources 是固定投影:storage_spaces 全量、Active 的
// shared_folders 与 apps、backup_tasks 全量。 Deleted/Uninstalled 行
// 不是「可匹配资源」——预览只对活资源说话(删除行随整库恢复走,不
// 进两臂差异)。按 (kind,id) 排序,同一状态永远同一投影。
func collectResources(ctx context.Context, q sqlite.Querier) ([]ResourceRef, error) {
	var out []ResourceRef
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	spaces, err := queries.ListRecoveryStorageSpaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("space: %w", err)
	}
	for _, row := range spaces {
		out = append(out, ResourceRef{Kind: "space", ID: row.ID, Name: row.Name})
	}
	shares, err := queries.ListRecoveryActiveSharedFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("share: %w", err)
	}
	for _, row := range shares {
		out = append(out, ResourceRef{Kind: "share", ID: row.ID, Name: row.Name})
	}
	apps, err := queries.ListRecoveryActiveApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	for _, row := range apps {
		out = append(out, ResourceRef{Kind: "app", ID: row.ID, Name: row.Name})
	}
	tasks, err := queries.ListRecoveryBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("backup-task: %w", err)
	}
	for _, row := range tasks {
		out = append(out, ResourceRef{Kind: "backup-task", ID: row.Uid, Name: row.Name})
	}
	return out, nil
}

// diffResources 按 (kind,id) 对齐两份投影,返回两臂;两臂各自按投影
// 序(已排序)输出。
func diffResources(exported, target []ResourceRef) (onlyInExport, onlyInTarget []ResourceRef) {
	inTarget := make(map[string]bool, len(target))
	for _, r := range target {
		inTarget[r.key()] = true
	}
	inExport := make(map[string]bool, len(exported))
	for _, r := range exported {
		inExport[r.key()] = true
	}
	for _, r := range exported {
		if !inTarget[r.key()] {
			onlyInExport = append(onlyInExport, r)
		}
	}
	for _, r := range target {
		if !inExport[r.key()] {
			onlyInTarget = append(onlyInTarget, r)
		}
	}
	return onlyInExport, onlyInTarget
}

// ---- 解包(受限 tar 读面) ----

// withExtractedSnapshot 解密归档、验 tar 形状与 digest,把快照落成
// 临时文件后以回调交付;返回即清理(成功与失败同规)。tar 读面只认
// 恰两个白名单成员的常规文件,成员大小在读之前先看头(预算前置)。
func withExtractedSnapshot(ctx context.Context, vault ArchiveVault, archivePath, identityPath string, fn func(manifest configManifest, manifestDigest string, snapshotPath string) error) error {
	if archivePath == "" || identityPath == "" {
		return errs.E(errs.CodeSchemaInvalid, "protection: archive and identity paths are required", "field", "archivePath/identityPath")
	}
	if st, err := os.Stat(archivePath); err != nil || st.IsDir() {
		return archiveInvalid("config archive is not a readable file", "path", archivePath)
	}
	tmpDir, err := os.MkdirTemp("", "naslo-config-import-*")
	if err != nil {
		return fmt.Errorf("protection: create import workdir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	tarPath := filepath.Join(tmpDir, "bundle.tar")
	// 解密预算化是 ArchiveVault 端口契约:超限 typed PAYLOAD_TOO_LARGE,
	// 部分明文由实现删除。预算对象是解密后的 tar(两成员 + 头/垫),
	// 故在成员预算之和上加 tar 开销上界。
	if err := vault.DecryptFile(ctx, identityPath, archivePath, tarPath, MaxSnapshotBytes+MaxManifestBytes+configTarOverhead); err != nil {
		return err
	}
	manifest, digest, snapshotPath, err := configarchive.ReadTar(tarPath, tmpDir, archiveNamespace)
	if err != nil {
		return err
	}
	return fn(manifest, digest, snapshotPath)
}
