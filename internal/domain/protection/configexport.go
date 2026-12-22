package protection

// configexport.go — 配置导出(naslo-lrj.4,architecture.md §13「配置
// 导出包含 NAS 原生状态、绑定/确认信息和恢复密封凭据所需材料,使用
// 加密包保护;数据库快照通过正规的 Online Backup API 取得,不能直接
// 复制正在写入的主库」)。
//
// 包格式:age 公钥加密的受限 tar,恰两个成员——
//
//	manifest.json  格式标识 + schema 闸材料 + 快照 digest/size(上限
//	               maxManifestBytes,严格 JSON,未知字段拒绝)
//	snapshot.db    Online Backup API 的整库快照(整库 = 原生状态 +
//	               绑定/确认 + secret_blobs 密封材料;不含用户文件)
//
// 单一 fence window(sqlite.BackupFenced):fixation 事务(BEGIN
// IMMEDIATE,读 nas_meta 的 schema/化身事实)与 backup 页拷贝同一次
// 写连接检出——写池 MaxOpenConns(1) 保证两相位之间不存在任何其他
// 写者,fixation 读到的事实就是快照携带的事实;窗口内的并发写按
// SQLite 单写者语义被拒(阻塞至窗口关闭,由调用方自己的超时给出
// typed 拒绝)。导入侧用 manifest 与快照自身 nas_meta 的相等重验这
// 一窗的完整性(撕裂/伪造的 manifest 过不了闸)。
//
// 预算纪律:快照成员与 manifest 成员都有字节上限(超限 typed 拒绝,
// 读之前先看 tar 头);加密/解密经 ArchiveVault 端口(providers/
// configvault 适配装配),解密预算化是该端口契约的一部分。
//
// wire 词汇的唯一出处是 internal/configarchive(受限 tar 读面与四道闸
// 同住该包,protection 导入面与 recovery 读面消费同一实现);本包的
// 导出常量是别名,域 API 面不变。
//
// 不建 lineage:导出是纯产物动作,不写任何账本行(票面裁决);失败
// 只留临时目录的清理,不留部分产物。

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 归档格式常量(wire-stable:落盘契约,不随手改名;唯一出处
// internal/configarchive,别名同值由编译期钉住)。
const (
	// ConfigArchiveFormat 是 manifest 的 format 标识。
	ConfigArchiveFormat = configarchive.Format
	// ConfigArchiveFormatVersion 是本包写出的包格式版本。
	ConfigArchiveFormatVersion = configarchive.FormatVersion

	configMemberManifest = configarchive.MemberManifest
	configMemberSnapshot = configarchive.MemberSnapshot
)

// 归档预算(读之前先看,写的时候不越;唯一出处 internal/configarchive)。
const (
	// MaxSnapshotBytes 是 snapshot.db 成员的字节上限:控制库是设置量级
	// 的库,256MiB 已是宽裕上界;超界是 typed PAYLOAD_TOO_LARGE,不解密
	// 不落盘。
	MaxSnapshotBytes = configarchive.MaxSnapshotBytes
	// MaxManifestBytes 是 manifest.json 成员的字节上限。
	MaxManifestBytes = configarchive.MaxManifestBytes
	// configTarOverhead 是两个成员的 tar 头与 512 对齐垫的上界
	// (2×512 头 + 各自的尾垫 < 2KiB;4KiB 留裕)。
	configTarOverhead = configarchive.TarOverhead
)

// CodeArchiveInvalid 是「这不是一份可导入的 naslo 配置归档」的域级
// typed 码:tar 结构、成员白名单、digest 不匹配、schema 闸、完整性/
// 外键检查全部落此码(与 configvault 的密文认证失败码分立——那是
// age 面,这是归档面)。
const CodeArchiveInvalid errs.Code = "CONFIG_ARCHIVE_INVALID"

func init() {
	errs.Declare(CodeArchiveInvalid)
	errs.Define(CodeArchiveInvalid, 422, errs.Terminal)
}

// archiveNamespace 是本域注入 configarchive 读面/四道闸的词汇:归档
// 面拒绝按本域的码与前缀回答(码表 Declare 按进程去重,码在各域声明)。
var archiveNamespace = configarchive.Namespace{Code: CodeArchiveInvalid, Prefix: "protection", Role: string(sqlite.RoleCore)}

// ArchiveVault 是配置归档加解密的消费端口(域声明端口、装配注入
// providers/configvault 适配的同族纪律;领域永不 import Provider 包)。
// DecryptFile 的实现必须预算化(超限 typed PAYLOAD_TOO_LARGE 且不留
// 部分明文)——这是端口语义,不是调用方自觉。
type ArchiveVault interface {
	Encrypt(ctx context.Context, recipient, inPath, outPath string) error
	DecryptFile(ctx context.Context, identityPath, archivePath, outPath string, maxPlaintext int64) error
}

// configManifest 是 manifest.json 的落盘形状(严格 JSON:未知字段
// 拒绝——包格式不漂移);形状唯一出处 internal/configarchive.Manifest,
// 域内别名保持域词汇。
type configManifest = configarchive.Manifest

// ExportOptions 是一次配置导出的参数。
type ExportOptions struct {
	// Recipient 是 age 公钥(bech32 的 age1… 形态)。
	Recipient string
	// Dir 是产物目录(必须已存在;临时文件在其下创建并清理)。
	Dir string
}

// ExportReceipt 是一次成功导出的事实。
type ExportReceipt struct {
	// ArchivePath 是加密归档的落盘路径。
	ArchivePath string
	// Manifest 是归档携带的清单(快照事实 + digest)。
	Manifest configManifest
	// ManifestDigest 是 manifest 字节的 sha256——Apply 阶段的决策锚。
	ManifestDigest string
}

// ExportConfigArchive 导出一份 age 加密的配置归档:单一 fence window
// 内(fixation 事务 + Online Backup API)取得一致快照,受限 tar 打包
// (manifest + snapshot.db,双成员白名单 + 预算),再经 vault 公钥加
// 密。失败不留部分产物(临时目录整体清理)。
func ExportConfigArchive(ctx context.Context, db *sqlite.DB, vault ArchiveVault, opts ExportOptions) (ExportReceipt, error) {
	if vault == nil {
		return ExportReceipt{}, errs.E(errs.CodeInternal, "protection: archive vault is required (装配注入,无 fail-open 默认)")
	}
	if opts.Recipient == "" {
		return ExportReceipt{}, errs.E(errs.CodeSchemaInvalid, "protection: export recipient must be an age public key", "field", "recipient")
	}
	if opts.Dir == "" {
		return ExportReceipt{}, errs.E(errs.CodeSchemaInvalid, "protection: export directory is required", "field", "dir")
	}
	tmpDir, err := os.MkdirTemp(opts.Dir, "naslo-config-export-*")
	if err != nil {
		return ExportReceipt{}, fmt.Errorf("protection: create export workdir: %w", err)
	}
	archivePath := filepath.Join(opts.Dir, "naslo-config-"+time.Now().UTC().Format("20060102T150405")+"-"+ids.NewHex(6)+".age")
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	keep := false
	defer func() {
		if !keep {
			cleanup()
			_ = os.Remove(archivePath)
		}
	}()

	// 单一 fence window:fixation 事务读 nas_meta 事实,同一次写连接
	// 检出上接 backup 页拷贝——两相位间不存在其他写者。
	snapshotPath := filepath.Join(tmpDir, configMemberSnapshot)
	var schemaVersion int64
	var incarnation, dbRole string
	if err := db.BackupFenced(ctx, snapshotPath, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		meta, err := queries.GetNasMetaFacts(ctx)
		if err != nil {
			return fmt.Errorf("read nas_meta under fixation: %w", err)
		}
		schemaVersion, incarnation = meta.SchemaVersion, meta.DbIncarnation
		// 库角色词(naslo-816pl):同一 fence window 内读,清单与快照页
		// 拷贝携带同一事实。
		dbRole, err = queries.GetNasMetaRole(ctx)
		if err != nil {
			return fmt.Errorf("read nas_meta role under fixation: %w", err)
		}
		return nil
	}); err != nil {
		return ExportReceipt{}, err
	}

	digest, size, err := fileDigest(snapshotPath)
	if err != nil {
		return ExportReceipt{}, err
	}
	manifest := configManifest{
		Format:         ConfigArchiveFormat,
		FormatVersion:  ConfigArchiveFormatVersion,
		SchemaVersion:  schemaVersion,
		DBIncarnation:  incarnation,
		DBRole:         dbRole,
		CreatedAt:      jsonx.FormatTime(time.Now()),
		SnapshotDigest: digest,
		SnapshotBytes:  size,
	}
	manifestBytes, err := jsonx.CanonicalJSON(manifest)
	if err != nil {
		return ExportReceipt{}, fmt.Errorf("protection: encode export manifest: %w", err)
	}
	tarPath := filepath.Join(tmpDir, "bundle.tar")
	if err := writeConfigTar(tarPath, manifestBytes, snapshotPath, size); err != nil {
		return ExportReceipt{}, err
	}
	if err := vault.Encrypt(ctx, opts.Recipient, tarPath, archivePath); err != nil {
		return ExportReceipt{}, err
	}
	keep = true
	return ExportReceipt{
		ArchivePath:    archivePath,
		Manifest:       manifest,
		ManifestDigest: configarchive.ManifestDigest(manifestBytes),
	}, nil
}

// fileDigest 流式计算一份文件的 sha256 与大小(快照从不整体物化)。
func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("protection: open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("protection: digest %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// writeConfigTar 写受限 tar:恰两个成员(manifest.json + snapshot.db),
// 常规文件、0600、大小取自事实。写侧不越读侧预算。
func writeConfigTar(path string, manifestBytes []byte, snapshotPath string, snapshotSize int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("protection: create archive: %w", err)
	}
	tw := tar.NewWriter(f)
	now := time.Now()
	add := func(name string, size int64, body io.Reader) error {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o600,
			Size:     size,
			ModTime:  now,
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("tar header %s: %w", name, err)
		}
		if _, err := io.Copy(tw, body); err != nil {
			return fmt.Errorf("tar body %s: %w", name, err)
		}
		return nil
	}
	if err := add(configMemberManifest, int64(len(manifestBytes)), bytes.NewReader(manifestBytes)); err != nil {
		_ = tw.Close()
		_ = f.Close()
		return fmt.Errorf("protection: %w", err)
	}
	sf, err := os.Open(snapshotPath)
	if err != nil {
		_ = tw.Close()
		_ = f.Close()
		return fmt.Errorf("protection: open snapshot for archive: %w", err)
	}
	err = add(configMemberSnapshot, snapshotSize, sf)
	_ = sf.Close()
	if err == nil {
		err = tw.Close()
	} else {
		_ = tw.Close()
	}
	if err == nil {
		err = f.Close()
	} else {
		_ = f.Close()
	}
	if err != nil {
		return fmt.Errorf("protection: write archive: %w", err)
	}
	return nil
}

// archiveInvalid 是归档面 typed 拒绝的统一形状(422,Terminal)。
func archiveInvalid(msg string, details ...string) error {
	return errs.E(CodeArchiveInvalid, "protection: "+msg, details...)
}
