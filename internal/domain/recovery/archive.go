package recovery

// archive.go — 配置归档读面:与 protection 导出面(naslo-lrj.4)同一
// wire 格式的 recovery 消费端。
//
// 包格式(age 公钥加密的受限 tar,恰两成员):
//
//	manifest.json  格式标识 + schema 闸材料 + 快照 digest/size(严格
//	               JSON,未知字段拒绝)
//	snapshot.db    Online Backup API 的整库快照
//
// wire 词汇、受限 tar 读面与四道闸的唯一出处是 internal/configarchive
// (公共格式设施,不是域——域不 import 域的规则不阻止共用设施);本包
// 保留导出别名与自己的 typed 码,读面/闸按本域码与前缀回答。真导出器
// 的往返钉测(TestVerifyArchiveRoundTrip / cmd 装配竖切)继续钉住
// 导出面与读面之间的端到端 wire 契约。

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// wire 格式词汇(唯一出处 internal/configarchive;导出别名保持域 API
// 面不变,同值由编译期钉住)。
const (
	// ArchiveFormat 是 manifest 的 format 标识(= protection.ConfigArchiveFormat)。
	ArchiveFormat = configarchive.Format
	// ArchiveFormatVersion 是本包读的包格式版本(= protection.ConfigArchiveFormatVersion)。
	ArchiveFormatVersion = configarchive.FormatVersion
)

// 归档预算(读之前先看头,= protection 的同一组上界;唯一出处
// internal/configarchive)。
const (
	// MaxSnapshotBytes 是 snapshot.db 成员的字节上限。
	MaxSnapshotBytes = configarchive.MaxSnapshotBytes
	// MaxManifestBytes 是 manifest.json 成员的字节上限。
	MaxManifestBytes = configarchive.MaxManifestBytes
	// archiveTarOverhead 是两成员 tar 头与对齐垫的上界。
	archiveTarOverhead = configarchive.TarOverhead
)

// CodeRecoveryArchiveInvalid 是「这不是一份可恢复的 naslo 配置归档」
// 的 typed 码(与 protection 的 CONFIG_ARCHIVE_INVALID 同义分立——
// 码表 Declare 按进程去重,同一字面不得两侧声明)。
const CodeRecoveryArchiveInvalid errs.Code = "RECOVERY_ARCHIVE_INVALID"

func init() {
	errs.Declare(CodeRecoveryArchiveInvalid)
	errs.Define(CodeRecoveryArchiveInvalid, http.StatusUnprocessableEntity, errs.Terminal)
}

// archiveNamespace 是本域注入 configarchive 读面/四道闸的词汇:归档
// 面拒绝按本域的码与前缀回答(码表 Declare 按进程去重,码在各域声明)。
var archiveNamespace = configarchive.Namespace{Code: CodeRecoveryArchiveInvalid, Prefix: "recovery", Role: string(sqlite.RoleCore)}

// ArchiveVault 是归档加解密的消费端口(域声明端口、装配注入 providers/
// configvault 适配;与 protection.ArchiveVault 同形同规——解密预算化是
// 端口语义)。nil = typed 拒绝,无 fail-open 默认。
type ArchiveVault interface {
	Encrypt(ctx context.Context, recipient, inPath, outPath string) error
	DecryptFile(ctx context.Context, identityPath, archivePath, outPath string, maxPlaintext int64) error
}

// archiveManifest 是 manifest.json 的落盘形状(严格 JSON:未知字段
// 拒绝);形状唯一出处 internal/configarchive.Manifest,域内别名保持
// 域词汇。
type archiveManifest = configarchive.Manifest

// SnapshotFacts 是一份已验证归档的事实(恢复回执与预览共用)。
type SnapshotFacts struct {
	SchemaVersion int64  `json:"schemaVersion"`
	DBIncarnation string `json:"dbIncarnation"`
	// DBRole 是快照库的 nas_meta 库角色词(naslo-816pl;恢复面只接受
	// core 角色世界的归档——恢复目标就是 Core 控制库)。随 facts 传递,
	// 替库后的写后必观察用同一份 manifest 事实对照活库。
	DBRole         string `json:"dbRole"`
	CreatedAt      string `json:"createdAt"`
	SnapshotDigest string `json:"snapshotDigest"`
	SnapshotBytes  int64  `json:"snapshotBytes"`
	ManifestDigest string `json:"manifestDigest"` // manifest 字节 sha256(决策锚)
}

// ResourceRef 是资源投影里的一项(space/share/app/backup-task)。
type ResourceRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (r ResourceRef) key() string { return r.Kind + "|" + r.ID }

// archiveInvalid 是归档面 typed 拒绝的统一形状(422,Terminal)。
func archiveInvalid(msg string, details ...string) error {
	return errs.E(CodeRecoveryArchiveInvalid, "recovery: "+msg, details...)
}

// VerifyArchive 解密并验证归档,把通过全部闸门的快照交付到 workDir/
// snapshot.db。workDir 必须已存在(恢复面把它放在数据目录的 recovery/
// 之下以保证同文件系统改名);验证不过不交付任何文件。
func VerifyArchive(ctx context.Context, vault ArchiveVault, archivePath, identityPath, workDir string) (SnapshotFacts, error) {
	if vault == nil {
		return SnapshotFacts{}, errs.E(errs.CodeInternal, "recovery: archive vault is required (装配注入,无 fail-open 默认)")
	}
	if archivePath == "" || identityPath == "" {
		return SnapshotFacts{}, errs.E(errs.CodeSchemaInvalid, "recovery: archive and identity paths are required", "field", "archivePath/identityPath")
	}
	if st, err := os.Stat(archivePath); err != nil || st.IsDir() {
		return SnapshotFacts{}, archiveInvalid("config archive is not a readable file", "path", archivePath)
	}
	// 解密预算化是 ArchiveVault 端口契约:超限 typed PAYLOAD_TOO_LARGE,
	// 部分明文由实现删除。预算对象是解密后的 tar(两成员+头/垫)。
	tarPath := filepath.Join(workDir, "bundle.tar")
	if err := vault.DecryptFile(ctx, identityPath, archivePath, tarPath,
		MaxSnapshotBytes+MaxManifestBytes+archiveTarOverhead); err != nil {
		return SnapshotFacts{}, err
	}
	manifest, manifestDigest, snapshotPath, err := configarchive.ReadTar(tarPath, workDir, archiveNamespace)
	if err != nil {
		// 拒绝不交付:解包出的快照随拒绝一起清掉。
		_ = os.Remove(filepath.Join(workDir, snapshotMemberName))
		return SnapshotFacts{}, err
	}
	// 四道闸(schema 闸 → 窗完整性 → integrity → FK),同一把尺子
	//(实现:internal/configarchive,按本域码回答)。
	if err := configarchive.ValidateSnapshotDB(ctx, snapshotPath, manifest, archiveNamespace); err != nil {
		// 拒绝不交付:解包出的快照随拒绝一起清掉。
		_ = os.Remove(snapshotPath)
		return SnapshotFacts{}, err
	}
	return SnapshotFacts{
		SchemaVersion:  manifest.SchemaVersion,
		DBIncarnation:  manifest.DBIncarnation,
		DBRole:         manifest.DBRole,
		CreatedAt:      manifest.CreatedAt,
		SnapshotDigest: manifest.SnapshotDigest,
		SnapshotBytes:  manifest.SnapshotBytes,
		ManifestDigest: manifestDigest,
	}, nil
}

// projectSnapshotResources 对已验证快照做资源投影(只读;§13「预览可
// 匹配与缺失资源」的归档侧)。投影词汇与 protection 导入面一致(固定
// 绑定承载表;Deleted/Uninstalled 不进两臂)。
func projectSnapshotResources(ctx context.Context, snapshotPath string) ([]ResourceRef, error) {
	q, err := sqlite.OpenReadOnlyFile(snapshotPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = q.Close() }()
	out, err := collectResources(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("recovery: project exported resources: %w", err)
	}
	return out, nil
}

// projectFileResources 对任一控制库文件做资源投影(只读;盘点/预览的
// 目标侧)。
func projectFileResources(ctx context.Context, dbPath string) ([]ResourceRef, error) {
	q, err := sqlite.OpenReadOnlyFile(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = q.Close() }()
	out, err := collectResources(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("recovery: project target resources: %w", err)
	}
	return out, nil
}

// collectResources 是固定投影(列名逐表核对过 migrations;查询是常量,
// 不拼接任何输入):storage_spaces 全量、Active 的 shared_folders 与
// apps、backup_tasks 全量。按 (kind,id) 排序,同一状态永远同一投影。
func collectResources(ctx context.Context, q sqlite.Querier) ([]ResourceRef, error) {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	var out []ResourceRef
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
	backupTasks, err := queries.ListRecoveryBackupTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("backup-task: %w", err)
	}
	for _, row := range backupTasks {
		out = append(out, ResourceRef{Kind: "backup-task", ID: row.Uid, Name: row.Name})
	}
	return out, nil
}

// diffResources 按 (kind,id) 对齐两份投影,返回两臂(§13:预览如实列
// 未匹配项,不猜测、不自动认领同名资源)。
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
