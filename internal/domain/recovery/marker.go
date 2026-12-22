package recovery

// marker.go — 替库 commit marker 与文件持久化纪律(原子写、目录 fsync、
// sha256)。崩溃窗口排序的锚:marker 先于一切置换落盘,中断的替库由
// 重跑 RestoreOffline 按 marker+在场产物分类修复;marker 不明禁止自动
// 二选一(docs/audit/nexora/reports/recovery.md §4 reality.go 移植)。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// markerSchemaVersion 守 marker 文档格式(格式漂移=typed 拒绝,不猜)。
const markerSchemaVersion = 1

// recoveryRequired 统一「替库状态不可用」的 typed 拒绝(sqlite 的
// RECOVERY_REQUIRED,503 Blocked):marker 不明、中断态冲突、marker 与
// 活库互相矛盾——同一个「数据库侧恢复条件」词汇,与开库面同尺。
func recoveryRequired(msg string, details ...string) error {
	return errs.E(sqlite.CodeRecoveryRequired, msg, details...)
}

// CommitMarker 是替库的持久事实(naslo 形状:无 lineage/化身链——
// 审计裁决不建链,候选 digest 唯一指认这次替库)。
type CommitMarker struct {
	SchemaVersion  int    `json:"schemaVersion"`
	SnapshotDigest string `json:"snapshotDigest"` // 候选快照(提升后的主文件)sha256 hex
	SnapshotBytes  int64  `json:"snapshotBytes"`
	CreatedAt      string `json:"createdAt"`
}

// LoadCommitMarker 读在场 marker;(nil, nil)=无 marker(正常态)。
// 解不开或 schemaVersion 不认识 = typed RECOVERY_REQUIRED:marker 面的
// 未知与库面的未知同权,绝不猜(§5:「marker 不明禁止自动二选一」)。
func LoadCommitMarker(dataDir string) (*CommitMarker, error) {
	raw, err := os.ReadFile(markerPath(dataDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("recovery: read commit marker: %w", err)
	}
	var m CommitMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, recoveryRequired(
			"recovery commit marker does not decode; refusing to act on this data directory",
			"cause", err.Error())
	}
	if m.SchemaVersion != markerSchemaVersion {
		return nil, recoveryRequired(
			"recovery commit marker schemaVersion is not supported",
			"schemaVersion", fmt.Sprint(m.SchemaVersion))
	}
	return &m, nil
}

// writeCommitMarker 以原子写落 marker(临时文件+0600+fsync+rename+
// 父目录 fsync;recovery.md §4 文件纪律),随后目录 fsync 保证 marker
// 先于任何改名持久。属主对齐(naslo-wyb):marker 与宿主恢复面目录按
// 数据目录属主落盘——中断世界的后继操作员/服务侧要读得开它;对齐失败
// =确定性拒绝(marker 刚落、零改名,重跑收敛)。
func writeCommitMarker(dataDir string, m CommitMarker) error {
	p := markerPath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return fmt.Errorf("recovery: create marker dir: %w", err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("recovery: encode commit marker: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeFileSync(p, raw, 0o600); err != nil {
		return err
	}
	if err := alignOwnership(p, dataDir); err != nil {
		return err
	}
	if err := alignOwnership(filepath.Dir(p), dataDir); err != nil {
		return err
	}
	return syncDir(filepath.Dir(p))
}

// consumeCommitMarker 删除已验证的 marker(替库验证通过关闭保护窗),
// 并 fsync 父目录。
func consumeCommitMarker(dataDir string) error {
	if err := os.Remove(markerPath(dataDir)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("recovery: consume commit marker: %w", err)
	}
	return syncDir(filepath.Dir(markerPath(dataDir)))
}

// writeFileSync 是受限文件的唯一写入点:同目录临时文件、重申 0600
// (OpenFile 的 mode 只在创建时生效——每次写入点重申权限,recovery.md
// §5 教训 10)、fsync、原子改名、父目录 fsync。
func writeFileSync(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("recovery: create temp for %s: %w", filepath.Base(path), err)
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("recovery: chmod %s: %w", filepath.Base(path), err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("recovery: write %s: %w", filepath.Base(path), err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("recovery: sync %s: %w", filepath.Base(path), err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return fmt.Errorf("recovery: close %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return fmt.Errorf("recovery: promote %s: %w", filepath.Base(path), err)
	}
	return syncDir(dir)
}

// syncDir fsync 一个目录(改名序列的持久性收口)。
func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("recovery: open dir %s for fsync: %w", filepath.Base(path), err)
	}
	defer func() { _ = d.Close() }()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("recovery: fsync dir %s: %w", filepath.Base(path), err)
	}
	return nil
}

// sha256File 流式计算一份文件的 sha256 与大小(候选快照从不整体物化)。
// manifest 字节的 digest(决策锚)是 configarchive.ManifestDigest——
// 与 protection 导出回执同一把尺子。
func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("recovery: open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("recovery: digest %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
