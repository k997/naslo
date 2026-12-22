package protection

// configtransfer_test.go — config export/import 的域面钉测(naslo-lrj.4,
// 票面验收逐条)。双面分工:
//
//   - 密文三臂(篡改/截断/错 key 的 age 面)由 providers/configvault 的
//     真二进制竖切钉死;本文件用明文直通的 fakeVault 钉归档面(tar 形状/
//     成员白名单/digest/schema 闸/完整性/外键/预算)与流程面(两臂差异
//     预览如实列未匹配、确认门、决策锚绑定、会话全灭先于换库);
//   - 真 age 的端到端竖切在 age 在场的宿主上补钉装配形状(configvault.
//     Vault 适配 ArchiveVault 端口)与域面的错 key 臂,缺席 skip(带注
//     记,仓库先例)。
//
// 攻击者臂的铸造面:拒绝测试不走 Export 的诚实路径,而是直接 db.Backup
// 取一份等价快照,再 craftArchive 重铸整包(manifest 事实取自快照自身
// nas_meta,tweak 改写 manifest)、mutateSnapshotCopy 以裸连接造坏快照
// ——归档在导入侧眼里就是敌意的,这些臂正是票面"篡改/截断"在归档面
// 的等价物。

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/providers/configvault"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
	"naslo/internal/testutil"

	_ "modernc.org/sqlite" // 坏快照铸造面的裸驱动(FK 可关的读写打开)
)

// ---- 测试替身 -----------------------------------------------------------

// fakeVault 是 ArchiveVault 的明文直通替身:加密=原样落盘,解密=原样
// 交付。variant 是攻击者面钩子(解密交付前对明文归档的最后改写);预
// 算语义与真 age 面同规(超限 typed PAYLOAD_TOO_LARGE,不落部分明文)
// ——预算化是端口语义,替身也不许装傻。
type fakeVault struct {
	variant func(plain []byte) []byte
}

func (fakeVault) Encrypt(_ context.Context, _, inPath, outPath string) error {
	b, err := os.ReadFile(inPath)
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, b, 0o600)
}

func (v fakeVault) DecryptFile(_ context.Context, _, archivePath, outPath string, maxPlaintext int64) error {
	b, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	if v.variant != nil {
		b = v.variant(b)
	}
	if int64(len(b)) > maxPlaintext {
		return errs.E(errs.CodePayloadTooLarge,
			"fake vault: decrypted plaintext exceeds the budget",
			"budget", fmt.Sprint(maxPlaintext))
	}
	return os.WriteFile(outPath, b, 0o600)
}

// fakeRevoker 记录 AllRevoke 调用次数;err 臂钉 fail-closed(全灭失败
// ⇒ 换库绝不发生)。
type fakeRevoker struct {
	calls int
	n     int64
	err   error
}

func (r *fakeRevoker) AllRevoke() (int64, error) {
	r.calls++
	if r.err != nil {
		return 0, r.err
	}
	return r.n, nil
}

// ---- 基座 ----------------------------------------------------------------

func openTransferDB(t *testing.T) *sqlite.DB {
	t.Helper()
	return testutil.OpenControlClone(t)
}

func dbNow() string { return jsonx.FormatTime(time.Now()) }

func mustSeed(t *testing.T, db *sqlite.DB, stmt string, args ...any) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(stmt, args...)
		return err
	}); err != nil {
		t.Fatalf("seed [%s]: %v", stmt, err)
	}
}

func seedSpace(t *testing.T, db *sqlite.DB, id, name string) {
	t.Helper()
	mustSeed(t, db, `INSERT INTO storage_spaces (id, name, management, availability,
		confirmed_revision, observed_revision, entity_version, created_at, updated_at)
		VALUES (?, ?, 'External', 'Unknown', 0, 0, 1, ?, ?)`, id, name, dbNow(), dbNow())
}

func seedShare(t *testing.T, db *sqlite.DB, id, name, spaceID, path, status string) {
	t.Helper()
	mustSeed(t, db, `INSERT INTO shared_folders (id, name, space_id, path, read_only,
		status, entity_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, 1, ?, ?)`, id, name, spaceID, path, status, dbNow(), dbNow())
}

func seedApp(t *testing.T, db *sqlite.DB, id, name, status string) {
	t.Helper()
	mustSeed(t, db, `INSERT INTO apps (id, name, kind, status, compose_path,
		compose_fingerprint, data_dir, custom_data_dir, data_destroyed_at,
		entity_version, created_at, updated_at)
		VALUES (?, ?, 'Generic', ?, '', '', '', 0, '', 1, ?, ?)`, id, name, status, dbNow(), dbNow())
}

func seedBackupTask(t *testing.T, db *sqlite.DB, name string) string {
	t.Helper()
	uid := "bkt-" + ids.NewHex(11) // CHECK: bkt-* 且恰 26 字符
	mustSeed(t, db, `INSERT INTO backup_tasks (uid, name, source, target,
		schedule_json, retention_json, enabled, last_scheduled_slot, revision,
		created_at, updated_at)
		VALUES (?, ?, '/srv/data', '/backup/repo', '{}', '{}', 1, '', 1, ?, ?)`,
		uid, name, dbNow(), dbNow())
	return uid
}

func liveFacts(t *testing.T, db *sqlite.DB) (int64, string) {
	t.Helper()
	var schema int64
	var incarnation string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version, db_incarnation FROM nas_meta WHERE singleton = 1",
		).Scan(&schema, &incarnation)
	}); err != nil {
		t.Fatalf("read live nas_meta: %v", err)
	}
	return schema, incarnation
}

func projectOf(t *testing.T, db *sqlite.DB) []ResourceRef {
	t.Helper()
	refs, err := projectResources(context.Background(), db)
	if err != nil {
		t.Fatalf("project live resources: %v", err)
	}
	return refs
}

// refSet 把投影折成 "kind|id|name" 集合(两臂断言的统一形状)。
func refSet(refs []ResourceRef) map[string]bool {
	out := make(map[string]bool, len(refs))
	for _, r := range refs {
		out[r.Kind+"|"+r.ID+"|"+r.Name] = true
	}
	return out
}

func assertRefs(t *testing.T, what string, got []ResourceRef, want ...ResourceRef) {
	t.Helper()
	gotSet := refSet(got)
	wantSet := refSet(want)
	if len(gotSet) != len(got) || len(got) != len(want) {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
	for r := range wantSet {
		if !gotSet[r] {
			t.Fatalf("%s: missing %q in %v", what, r, got)
		}
	}
}

const fakeRecipient = "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8h"

func exportForTest(t *testing.T, db *sqlite.DB, vault ArchiveVault) ExportReceipt {
	t.Helper()
	receipt, err := ExportConfigArchive(context.Background(), db, vault, ExportOptions{
		Recipient: fakeRecipient, // 形状合法即可:fake vault 不看内容
		Dir:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("ExportConfigArchive: %v", err)
	}
	return receipt
}

// exportSnapshot 取一份与导出同源的整库快照(同一 Online Backup API 面),
// 供攻击者臂铸造坏归档——Export 的产物目录是即清的,铸造面从快照出发。
func exportSnapshot(t *testing.T, db *sqlite.DB) string {
	t.Helper()
	snapshot := filepath.Join(t.TempDir(), "attack-source.db")
	if err := db.Backup(context.Background(), snapshot); err != nil {
		t.Fatalf("db.Backup (attack-source snapshot): %v", err)
	}
	return snapshot
}

func wantTyped(t *testing.T, err error, what string, code errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: want typed %s, got nil", what, code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("%s: want typed %s, got %v", what, code, err)
	}
}

// errDetails 取 typed 错误的 detail 字段(age stderr 摘要等);Error()
// 不含 details,失败取证时须显式打印。
func errDetails(err error) map[string]string {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Details
	}
	return nil
}

// ---- 攻击者铸造面 ---------------------------------------------------------

// snapshotFacts 读快照文件自身的 nas_meta(craftArchive 的事实来源)。
func snapshotFacts(t *testing.T, snapshotPath string) (int64, string) {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(snapshotPath)
	if err != nil {
		t.Fatalf("open snapshot for facts: %v", err)
	}
	defer func() { _ = q.Close() }()
	var schema int64
	var incarnation string
	if err := q.QueryRowContext(context.Background(),
		"SELECT schema_version, db_incarnation FROM nas_meta WHERE singleton = 1",
	).Scan(&schema, &incarnation); err != nil {
		t.Fatalf("read snapshot nas_meta: %v", err)
	}
	return schema, incarnation
}

// sqliteRoleForSnapshot is snapshotRole for tar-shape fixtures (same word,
// shorter call site).
func sqliteRoleForSnapshot(t *testing.T, snapshotPath string) string {
	t.Helper()
	return snapshotRole(t, snapshotPath)
}

// snapshotRole reads the snapshot's own db_role word (naslo-816pl): crafted
// manifests must carry the same word their snapshot carries, or the
// window-integrity leg would mask the gate each test actually pins.
func snapshotRole(t *testing.T, snapshotPath string) string {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(snapshotPath)
	if err != nil {
		t.Fatalf("open snapshot for role: %v", err)
	}
	defer func() { _ = q.Close() }()
	var role string
	if err := q.QueryRowContext(context.Background(),
		"SELECT db_role FROM nas_meta WHERE singleton = 1").Scan(&role); err != nil {
		t.Fatalf("read snapshot db_role: %v", err)
	}
	return role
}

type tarMember struct {
	name string
	body []byte
	// declared>0 时谎报 tar 头大小(预算臂:读之前先看头就该被拒)。
	declared int64
	typeflag byte // 0 = 常规文件
}

// writeTarMembers 手拼 tar(USTAR 头 + 512 对齐):读侧只认标准头,
// 手拼面让"谎报头/非常规成员"这类攻击形态可以精确落进字节。
func writeTarMembers(t *testing.T, path string, members []tarMember) {
	t.Helper()
	if err := writeRawTar(path, members); err != nil {
		t.Fatalf("write crafted tar: %v", err)
	}
}

func writeRawTar(path string, members []tarMember) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	blk := make([]byte, 512)
	octal := func(dst []byte, n int64) {
		s := strconv.FormatInt(n, 8)
		for i := 0; i < len(dst)-len(s); i++ {
			dst[i] = '0'
		}
		copy(dst[len(dst)-len(s):], s)
	}
	for _, m := range members {
		typeflag := m.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		size := int64(len(m.body))
		if m.declared > 0 {
			size = m.declared
		}
		for i := range blk {
			blk[i] = 0
		}
		copy(blk[0:100], m.name)
		octal(blk[100:108], 0o600) // mode
		octal(blk[108:116], 0)     // uid
		octal(blk[116:124], 0)     // gid
		octal(blk[124:136], size)  // size(可谎报)
		octal(blk[136:148], time.Now().Unix())
		for i := 148; i < 156; i++ {
			blk[i] = ' ' // checksum 占位
		}
		blk[156] = typeflag
		copy(blk[257:263], "ustar\x00")
		copy(blk[263:265], "00")
		var sum int64
		for _, c := range blk {
			sum += int64(c)
		}
		copy(blk[148:156], fmt.Sprintf("%06o\x00 ", sum))
		if _, err := f.Write(blk); err != nil {
			_ = f.Close()
			return err
		}
		if typeflag == tar.TypeReg && len(m.body) > 0 {
			if _, err := f.Write(m.body); err != nil {
				_ = f.Close()
				return err
			}
		}
		// 512 对齐垫(按实际写出的实体算;谎报头的成员读侧在头检查就拒,
		// 垫的精确性无关紧要)。
		if pad := (512 - len(m.body)%512) % 512; pad != 0 {
			if _, err := f.Write(make([]byte, pad)); err != nil {
				_ = f.Close()
				return err
			}
		}
	}
	if _, err := f.Write(make([]byte, 1024)); err != nil { // 归档尾两块零
		_ = f.Close()
		return err
	}
	return f.Close()
}

// craftArchive 从一份快照文件重铸整包:manifest 事实取自快照自身
// nas_meta(自洽包),tweak 在封包前改写 manifest(伪造面)。
func craftArchive(t *testing.T, workDir, snapshotPath string, tweak func(*configManifest)) string {
	t.Helper()
	snap, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	sum := sha256.Sum256(snap)
	schema, incarnation := snapshotFacts(t, snapshotPath)
	m := configManifest{
		Format:         ConfigArchiveFormat,
		FormatVersion:  ConfigArchiveFormatVersion,
		SchemaVersion:  schema,
		DBIncarnation:  incarnation,
		DBRole:         sqliteRoleForSnapshot(t, snapshotPath),
		CreatedAt:      dbNow(),
		SnapshotDigest: hex.EncodeToString(sum[:]),
		SnapshotBytes:  int64(len(snap)),
	}
	if tweak != nil {
		tweak(&m)
	}
	manifestBytes, err := jsonx.CanonicalJSON(m)
	if err != nil {
		t.Fatalf("canonicalize crafted manifest: %v", err)
	}
	tarPath := filepath.Join(workDir, "crafted.tar")
	writeTarMembers(t, tarPath, []tarMember{
		{name: configMemberManifest, body: manifestBytes},
		{name: configMemberSnapshot, body: snap},
	})
	return tarPath
}

// mutateSnapshotCopy 复制快照后以裸连接(FK 强制关闭)执行语句——坏
// 快照(schema 闸臂/外键臂)的最小铸造工具。
func mutateSnapshotCopy(t *testing.T, src string, stmts ...string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "crafted.db")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatalf("copy snapshot: %v", err)
	}
	raw, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatalf("open raw snapshot: %v", err)
	}
	raw.SetMaxOpenConns(1)
	if _, err := raw.Exec("PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatalf("disable fk on crafted snapshot: %v", err)
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			_ = raw.Close()
			t.Fatalf("craft stmt [%s]: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close crafted snapshot: %v", err)
	}
	return dst
}

// ---- 回环 + 两臂差异 -------------------------------------------------------

// TestConfigTransferRoundTripWithHonestPreview 回环主链:导出 → 零漂预览
// → 导出后世界漂移进 OnlyInTarget → 确认导入换库(漂移被抹掉,manifest
// 事实与决策锚全程一致)。
func TestConfigTransferRoundTripWithHonestPreview(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	seedShare(t, db, "shr-1", "media", "spc-1", "/srv/pool-a/media", "Active")
	seedApp(t, db, "app-1", "jellyfin", "Active")
	taskUID := seedBackupTask(t, db, "nightly")

	schema, incarnation := liveFacts(t, db)
	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)

	// manifest 事实 = 活库事实,schema 恰为本二进制的版本。
	if receipt.Manifest.SchemaVersion != schema || receipt.Manifest.SchemaVersion != migrations.CurrentVersion() {
		t.Fatalf("manifest schema = %d, live = %d, binary = %d",
			receipt.Manifest.SchemaVersion, schema, migrations.CurrentVersion())
	}
	if receipt.Manifest.DBIncarnation != incarnation {
		t.Fatalf("manifest incarnation %q, live %q", receipt.Manifest.DBIncarnation, incarnation)
	}
	if receipt.ManifestDigest == "" {
		t.Fatal("export produced an empty manifest digest (the apply anchor)")
	}

	// 零漂预览:两臂皆空,决策锚与回执一致。
	preview, err := PreviewConfigImport(ctx, db, vault, receipt.ArchivePath, "ignored-identity")
	if err != nil {
		t.Fatalf("zero-drift preview: %v", err)
	}
	assertRefs(t, "zero-drift OnlyInExport", preview.OnlyInExport)
	assertRefs(t, "zero-drift OnlyInTarget", preview.OnlyInTarget)
	if preview.ManifestDigest != receipt.ManifestDigest {
		t.Fatalf("preview digest %q drifted from the export receipt %q",
			preview.ManifestDigest, receipt.ManifestDigest)
	}
	if preview.Manifest.Format != ConfigArchiveFormat || preview.Manifest.FormatVersion != ConfigArchiveFormatVersion {
		t.Fatalf("preview manifest shape drifted: %q v%d", preview.Manifest.Format, preview.Manifest.FormatVersion)
	}

	// 导出后的世界漂移:目标多一个空间,预览必须如实把它列进 OnlyInTarget
	//(恢复将移出视野的现有绑定)。
	seedSpace(t, db, "spc-post", "post-export")
	preview2, err := PreviewConfigImport(ctx, db, vault, receipt.ArchivePath, "ignored-identity")
	if err != nil {
		t.Fatalf("post-export preview: %v", err)
	}
	assertRefs(t, "post-export OnlyInExport", preview2.OnlyInExport)
	assertRefs(t, "post-export OnlyInTarget", preview2.OnlyInTarget,
		ResourceRef{Kind: "space", ID: "spc-post", Name: "post-export"})

	// 导入:全灭 2 条会话,换库,导出后的漂移被抹掉。
	rev := &fakeRevoker{n: 2}
	applied, err := ApplyConfigImport(ctx, db, vault, rev, receipt.ArchivePath,
		"ignored-identity", receipt.ManifestDigest, true)
	if err != nil {
		t.Fatalf("ApplyConfigImport: %v", err)
	}
	if applied.RevokedSessions != 2 {
		t.Fatalf("receipt revoked = %d, want 2", applied.RevokedSessions)
	}
	if applied.SchemaVersion != receipt.Manifest.SchemaVersion || applied.DBIncarnation != receipt.Manifest.DBIncarnation {
		t.Fatalf("receipt facts %+v disagree with the manifest %+v", applied, receipt.Manifest)
	}
	assertRefs(t, "resources after restore", projectOf(t, db),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"},
		ResourceRef{Kind: "share", ID: "shr-1", Name: "media"},
		ResourceRef{Kind: "app", ID: "app-1", Name: "jellyfin"},
		ResourceRef{Kind: "backup-task", ID: taskUID, Name: "nightly"})
	// 换库后写路径照常(库仍是活的)。
	seedSpace(t, db, "spc-after", "after-restore")
}

// TestConfigImportDiffPreviewListsUnmatchedHonestly 差异预览的两臂纪律:
// 导出有/目标无进 OnlyInExport,目标有/导出无进 OnlyInTarget;同名不同
// 身不自动认领;Deleted/Uninstalled 行不是可匹配资源,哪一臂都不出现。
func TestConfigImportDiffPreviewListsUnmatchedHonestly(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	seedShare(t, db, "shr-1", "media", "spc-1", "/srv/pool-a/media", "Active")
	seedShare(t, db, "shr-gone", "scratch", "spc-1", "/srv/pool-a/scratch", "Deleted") // 导出侧即删除行:不进投影
	seedApp(t, db, "app-1", "jellyfin", "Active")

	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)

	// 目标世界漂移:sh-1 删除(导出有/目标无);spc-2/shr-2 新增;app-1
	// 卸载的同时 app-2 以同名 Active 登场——同名不同身,不自动认领。
	mustSeed(t, db, `UPDATE shared_folders SET status = 'Deleted', updated_at = ? WHERE id = 'shr-1'`, dbNow())
	mustSeed(t, db, `UPDATE apps SET status = 'Uninstalled', updated_at = ? WHERE id = 'app-1'`, dbNow())
	seedSpace(t, db, "spc-2", "pool-b")
	seedShare(t, db, "shr-2", "docs", "spc-2", "/srv/pool-b/docs", "Active")
	seedApp(t, db, "app-2", "jellyfin", "Active") // 与 app-1 同名:不同身即不同资源

	preview, err := PreviewConfigImport(context.Background(), db, vault, receipt.ArchivePath, "ignored-identity")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	assertRefs(t, "OnlyInExport", preview.OnlyInExport,
		ResourceRef{Kind: "share", ID: "shr-1", Name: "media"},
		ResourceRef{Kind: "app", ID: "app-1", Name: "jellyfin"})
	assertRefs(t, "OnlyInTarget", preview.OnlyInTarget,
		ResourceRef{Kind: "space", ID: "spc-2", Name: "pool-b"},
		ResourceRef{Kind: "share", ID: "shr-2", Name: "docs"},
		ResourceRef{Kind: "app", ID: "app-2", Name: "jellyfin"})
	for _, refs := range [][]ResourceRef{preview.OnlyInExport, preview.OnlyInTarget} {
		if refSet(refs)["share|shr-gone|scratch"] {
			t.Fatal("a Deleted share row leaked into the diff arms; only live resources are matchable")
		}
	}
}

// ---- 确认门 + 决策锚 -------------------------------------------------------

// TestConfigImportConfirmGateAndAnchor 确认门(无确认 typed 428)、空锚
// typed 拒绝、锚绑定(preview→apply 之间换包 = typed 冲突,换库不发生、
// 会话一条不多杀)。
func TestConfigImportConfirmGateAndAnchor(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)
	rev := &fakeRevoker{n: 5}

	// 无确认:typed PRECONDITION_REQUIRED,revoker 不被调用。
	_, err := ApplyConfigImport(ctx, db, vault, rev, receipt.ArchivePath,
		"ignored-identity", receipt.ManifestDigest, false)
	wantTyped(t, err, "missing confirmation", errs.CodePreconditionRequired)
	if rev.calls != 0 {
		t.Fatalf("unconfirmed import touched the session store %d times", rev.calls)
	}

	// 有确认、无锚:typed 拒绝。
	_, err = ApplyConfigImport(ctx, db, vault, rev, receipt.ArchivePath,
		"ignored-identity", "", true)
	wantTyped(t, err, "missing decision anchor", errs.CodeSchemaInvalid)
	if rev.calls != 0 {
		t.Fatalf("anchor-less import touched the session store %d times", rev.calls)
	}

	// 锚绑定:换一份合法但不同的包(manifest digest 必然不同),拿旧锚
	// 导入 = typed RESOURCE_VERSION_CONFLICT;锚检查先于全灭与恢复。
	seedSpace(t, db, "spc-2", "pool-b")
	other := exportForTest(t, db, vault)
	if other.ManifestDigest == receipt.ManifestDigest {
		t.Fatal("two distinct exports share a manifest digest; the anchor cannot bind")
	}
	seedSpace(t, db, "spc-marker", "proves-no-restore")
	_, err = ApplyConfigImport(ctx, db, vault, rev, other.ArchivePath,
		"ignored-identity", receipt.ManifestDigest, true)
	wantTyped(t, err, "swapped archive under the approved anchor", errs.CodeVersionConflict)
	if rev.calls != 0 {
		t.Fatalf("anchor-mismatched import revoked %d sessions before refusing", rev.calls)
	}
	// 活库未被换:marker 仍在(被换掉的话它必然消失)。
	assertRefs(t, "live resources after anchor refusal", projectOf(t, db),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"},
		ResourceRef{Kind: "space", ID: "spc-2", Name: "pool-b"},
		ResourceRef{Kind: "space", ID: "spc-marker", Name: "proves-no-restore"})
}

// ---- 会话全灭(先灭后换,fail-closed)--------------------------------------

// TestConfigImportRevokeGatesRestore 会话全灭的次序与 fail-closed:全灭
// 失败 ⇒ 换库绝不发生(灭失败时库一个字节未动——先灭后换的因果证据);
// 全灭成功 ⇒ 换库执行,回执记下杀掉的条数。
func TestConfigImportRevokeGatesRestore(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)
	// 导出后写入 marker:换库一旦发生,它必然消失——它是"恢复没发生"
	// 的可观察证据。
	seedSpace(t, db, "spc-marker", "after-export")
	_, incarnation := liveFacts(t, db)

	// fail-closed 臂:全灭失败,导入中止,库未动。
	bad := &fakeRevoker{err: errors.New("scripted revoke failure")}
	_, err := ApplyConfigImport(ctx, db, vault, bad, receipt.ArchivePath,
		"ignored-identity", receipt.ManifestDigest, true)
	if err == nil || !strings.Contains(err.Error(), "scripted revoke failure") {
		t.Fatalf("failed AllRevoke must abort the import with the cause, got %v", err)
	}
	if bad.calls != 1 {
		t.Fatalf("revoker called %d times, want exactly 1", bad.calls)
	}
	assertRefs(t, "live resources after failed revoke", projectOf(t, db),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"},
		ResourceRef{Kind: "space", ID: "spc-marker", Name: "after-export"})
	if _, inc := liveFacts(t, db); inc != incarnation {
		t.Fatalf("incarnation changed to %q after a failed revoke; the restore must not have run", inc)
	}

	// 成功臂:全灭 3 条,换库,marker 被抹掉。
	good := &fakeRevoker{n: 3}
	applied, err := ApplyConfigImport(ctx, db, vault, good, receipt.ArchivePath,
		"ignored-identity", receipt.ManifestDigest, true)
	if err != nil {
		t.Fatalf("ApplyConfigImport: %v", err)
	}
	if good.calls != 1 || applied.RevokedSessions != 3 {
		t.Fatalf("good revoker calls=%d receipt=%d, want 1/3", good.calls, applied.RevokedSessions)
	}
	assertRefs(t, "live resources after restore", projectOf(t, db),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"})
}

// TestConfigImportNilCollaboratorsIsInternal vault/revoker 缺席是装配
// bug:typed INTERNAL(fail-closed,无 fail-open 默认)。
func TestConfigImportNilCollaboratorsIsInternal(t *testing.T) {
	db := openTransferDB(t)
	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)
	_, err := PreviewConfigImport(context.Background(), db, nil, receipt.ArchivePath, "id")
	wantTyped(t, err, "nil vault", errs.CodeInternal)
	_, err = ApplyConfigImport(context.Background(), db, vault, nil, receipt.ArchivePath,
		"id", receipt.ManifestDigest, true)
	wantTyped(t, err, "nil revoker", errs.CodeInternal)
}

// ---- 归档面拒绝(篡改/截断的等价物 + 四道闸 + 白名单 + 预算)---------------

// TestConfigArchiveRejectsTamperedSnapshot 篡改:tar 中部一个字节翻转
// (落在 snapshot 成员数据里)= digest 不匹配,typed CONFIG_ARCHIVE_INVALID。
func TestConfigArchiveRejectsTamperedSnapshot(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	crafted := craftArchive(t, t.TempDir(), exportSnapshot(t, db), nil)
	tampering := fakeVault{variant: func(b []byte) []byte {
		mid := 3 * len(b) / 4 // manifest(头部)之后的 snapshot 数据区
		b[mid] ^= 0xFF
		return b
	}}
	_, err := PreviewConfigImport(context.Background(), db, tampering, crafted, "id")
	wantTyped(t, err, "tampered snapshot member", CodeArchiveInvalid)
}

// TestConfigArchiveRejectsTruncatedTar 截断:切掉归档尾部 = tar 面读
// 错误,typed CONFIG_ARCHIVE_INVALID。
func TestConfigArchiveRejectsTruncatedTar(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	crafted := craftArchive(t, t.TempDir(), exportSnapshot(t, db), nil)
	truncating := fakeVault{variant: func(b []byte) []byte {
		// 切到半程:snapshot 成员声明的大小超过剩余字节(tar 读侧对缺失
		// 尾零块是宽容的,截断必须切进成员数据才构成攻击)。
		return b[:len(b)/2]
	}}
	_, err := PreviewConfigImport(context.Background(), db, truncating, crafted, "id")
	wantTyped(t, err, "truncated tar", CodeArchiveInvalid)
}

// TestConfigArchiveRejectsForgedManifest 伪造清单:manifest 的事实与快
// 照自身 nas_meta 不相等(窗完整性闸)/digest 不匹配/格式漂移——都进
// 单一归档面码。
func TestConfigArchiveRejectsForgedManifest(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	snapshot := exportSnapshot(t, db)
	vault := fakeVault{}

	cases := []struct {
		name  string
		tweak func(*configManifest)
	}{
		{"lying schema version", func(m *configManifest) { m.SchemaVersion = m.SchemaVersion + 1 }},
		{"lying incarnation", func(m *configManifest) { m.DBIncarnation = "inc-forged" }},
		{"lying digest", func(m *configManifest) { m.SnapshotDigest = strings.Repeat("ab", 32) }},
		{"foreign format", func(m *configManifest) { m.Format = "someone-elses-archive" }},
		{"wrong format version", func(m *configManifest) { m.FormatVersion = 99 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			crafted := craftArchive(t, t.TempDir(), snapshot, tc.tweak)
			_, err := PreviewConfigImport(context.Background(), db, vault, crafted, "id")
			wantTyped(t, err, "forged manifest ("+tc.name+")", CodeArchiveInvalid)
		})
	}
}

// TestConfigArchiveSchemaGate schema 闸:快照的 schema 比本二进制新
// (降级不支持)或更旧(用匹配版本的二进制恢复)都是 typed 拒绝。
func TestConfigArchiveSchemaGate(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	snapshot := exportSnapshot(t, db)
	current := migrations.CurrentVersion()

	cases := []struct {
		name    string
		version int64
	}{
		{"newer than binary", current + 1},
		{"older than binary", current - 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := mutateSnapshotCopy(t, snapshot,
				fmt.Sprintf("UPDATE nas_meta SET schema_version = %d WHERE singleton = 1", tc.version))
			crafted := craftArchive(t, t.TempDir(), snap, nil) // manifest 与坏快照自洽:闸 1 裁决
			_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, crafted, "id")
			wantTyped(t, err, "schema gate ("+tc.name+")", CodeArchiveInvalid)
		})
	}
}

// TestConfigArchiveRejectsFKOrphans 外键检查:孤儿行(引用不存在的
// principal)在 integrity_check 通过的情况下仍被闸 4 拒绝,违规如实
// 列在错误里。
func TestConfigArchiveRejectsFKOrphans(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	snap := mutateSnapshotCopy(t, exportSnapshot(t, db),
		`INSERT INTO group_members (group_id, member_id, created_at)
		 VALUES ('grp-ghost', 'usr-ghost', '`+dbNow()+`')`)
	crafted := craftArchive(t, t.TempDir(), snap, nil)
	_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, crafted, "id")
	wantTyped(t, err, "orphan foreign-key rows", CodeArchiveInvalid)
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("orphan refusal is not a typed error: %v", err)
	}
	if !strings.Contains(ee.Details["violations"], "group_members") {
		t.Fatalf("refusal details must name the violating table, got %v", ee.Details)
	}
}

// TestConfigArchiveWhitelistAndShape 成员白名单与 tar 形状:第三个成员、
// 非常规文件成员、缺成员、根本不是 tar——白名单之外没有容身之处。
func TestConfigArchiveWhitelistAndShape(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	snapshot := exportSnapshot(t, db)

	snap, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	sum := sha256.Sum256(snap)
	schema, incarnation := snapshotFacts(t, snapshot)
	manifestBytes, err := jsonx.CanonicalJSON(configManifest{
		Format:         ConfigArchiveFormat,
		FormatVersion:  ConfigArchiveFormatVersion,
		SchemaVersion:  schema,
		DBIncarnation:  incarnation,
		DBRole:         sqliteRoleForSnapshot(t, snapshot),
		CreatedAt:      dbNow(),
		SnapshotDigest: hex.EncodeToString(sum[:]),
		SnapshotBytes:  int64(len(snap)),
	})
	if err != nil {
		t.Fatal(err)
	}
	base := []tarMember{
		{name: configMemberManifest, body: manifestBytes},
		{name: configMemberSnapshot, body: snap},
	}

	t.Run("third member outside the whitelist", func(t *testing.T) {
		tarPath := filepath.Join(t.TempDir(), "extra.tar")
		writeTarMembers(t, tarPath, append(append([]tarMember{}, base...),
			tarMember{name: "evil.sh", body: []byte("rm -rf /")}))
		_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, tarPath, "id")
		wantTyped(t, err, "extra member", CodeArchiveInvalid)
	})

	t.Run("symlink member is not a regular file", func(t *testing.T) {
		tarPath := filepath.Join(t.TempDir(), "link.tar")
		writeTarMembers(t, tarPath, append(append([]tarMember{}, base...),
			tarMember{name: "link", typeflag: tar.TypeSymlink}))
		_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, tarPath, "id")
		wantTyped(t, err, "symlink member", CodeArchiveInvalid)
	})

	t.Run("missing snapshot member", func(t *testing.T) {
		tarPath := filepath.Join(t.TempDir(), "manifest-only.tar")
		writeTarMembers(t, tarPath, []tarMember{{name: configMemberManifest, body: manifestBytes}})
		_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, tarPath, "id")
		wantTyped(t, err, "missing snapshot", CodeArchiveInvalid)
	})

	t.Run("not an archive at all", func(t *testing.T) {
		tarPath := filepath.Join(t.TempDir(), "junk.tar")
		if err := os.WriteFile(tarPath, []byte("this is not a tar"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, tarPath, "id")
		wantTyped(t, err, "junk payload", CodeArchiveInvalid)
	})
}

// TestConfigArchiveBudgetIsCheckedFromHeaders 预算前置:谎报头的超大
// 成员在读实体之前就被拒(typed PAYLOAD_TOO_LARGE),不解密不落盘。
func TestConfigArchiveBudgetIsCheckedFromHeaders(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	snapshot := exportSnapshot(t, db)

	snap, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(snap)
	schema, incarnation := snapshotFacts(t, snapshot)
	manifestBytes, err := jsonx.CanonicalJSON(configManifest{
		Format:         ConfigArchiveFormat,
		FormatVersion:  ConfigArchiveFormatVersion,
		SchemaVersion:  schema,
		DBIncarnation:  incarnation,
		DBRole:         sqliteRoleForSnapshot(t, snapshot),
		CreatedAt:      dbNow(),
		SnapshotDigest: hex.EncodeToString(sum[:]),
		SnapshotBytes:  int64(len(snap)),
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		members []tarMember
	}{
		{"lying snapshot header", []tarMember{
			{name: configMemberManifest, body: manifestBytes},
			{name: configMemberSnapshot, body: []byte("tiny"), declared: MaxSnapshotBytes + 1},
		}},
		{"lying manifest header", []tarMember{
			{name: configMemberManifest, body: manifestBytes, declared: MaxManifestBytes + 1},
			{name: configMemberSnapshot, body: snap},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tarPath := filepath.Join(t.TempDir(), "liar.tar")
			writeTarMembers(t, tarPath, tc.members)
			_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, tarPath, "id")
			wantTyped(t, err, "over-budget member", errs.CodePayloadTooLarge)
		})
	}
}

// ---- 真 age 竖切(缺席 skip,仓库先例)-------------------------------------

// ageBinary 解析真 age 二进制;缺席 skip(带注记)。与 configvault 竖切
// 同规:NASLO_TEST_AGE_BIN 优先,PATH 其次。
func ageBinary(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("NASLO_TEST_AGE_BIN"); p != "" {
		abs, err := filepath.Abs(p)
		if err != nil || !filepath.IsAbs(abs) {
			t.Fatalf("NASLO_TEST_AGE_BIN must be absolute, got %q", p)
		}
		if _, err := os.Stat(abs); err != nil {
			t.Fatalf("NASLO_TEST_AGE_BIN %q is not readable: %v", abs, err)
		}
		return abs
	}
	p, err := exec.LookPath("age")
	if err != nil {
		t.Skip("age binary not present on host (install age or set NASLO_TEST_AGE_BIN); domain-face age vertical skipped with annotation")
	}
	return p
}

// writeIdentityFile 落一份 0600 身份文件(age CLI 的 -i 形态)。同一目录
// 内每份身份必须用不同的 name:同名互覆会让先写的身份静默变成后写的
// 内容(VM 竖切 naslo-so9.1 实测:对 key 预览报 no identity matched)。
func writeIdentityFile(t *testing.T, dir, name, secret string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatalf("write identity file: %v", err)
	}
	return p
}

// TestConfigTransferAgeVertical 真二进制端到端:Export(真 age 加密)→
// 错 key 预览 typed CONFIG_VAULT_AUTH_FAILED → 对的身份全链走通(预览
// 零漂 + 确认导入换库)。同时钉住装配形状:configvault.Vault 结构性满
// 足 protection.ArchiveVault。
func TestConfigTransferAgeVertical(t *testing.T) {
	bin := ageBinary(t)
	if _, ok := executil.Lookup(configvault.ClassEncrypt); !ok {
		configvault.RegisterClasses(bin)
	}
	// 固定测试密钥对(仅测试,非秘密;与 configvault 竖切同族材料)。
	const (
		recipient = "age1seykgy3uut3pat8r6q3vqthe8w52h0j2hzewz5nlzcar22rp3dzss4m3ux"
		identityA = "AGE-SECRET-KEY-133Q5WAXGS9453DM7P4EFXWS75JFZSG0VNRQ30FLPT44S253CQ9RS6DAFTF"
		identityB = "AGE-SECRET-KEY-1ZMTHFSKPNH7LDJ0MVVUC0WVHS8QYTLNFFRNPQGZFX9JWWD3FJD9Q38S5JF"
	)
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	keys := t.TempDir()

	vault := configvault.Vault{}
	dir := t.TempDir()
	receipt, err := ExportConfigArchive(context.Background(), db, vault,
		ExportOptions{Recipient: recipient, Dir: dir})
	if err != nil {
		t.Fatalf("ExportConfigArchive (real age): %v", err)
	}
	rightKey := writeIdentityFile(t, keys, "right.key", identityA)
	wrongKey := writeIdentityFile(t, keys, "wrong.key", identityB)

	// 错 key:密文面单一答案,库不动。
	_, err = PreviewConfigImport(context.Background(), db, vault, receipt.ArchivePath, wrongKey)
	wantTyped(t, err, "wrong-key preview (real age)", configvault.CodeVaultAuthFailed)

	// 对的身份:预览零漂,决策锚一致。
	preview, err := PreviewConfigImport(context.Background(), db, vault, receipt.ArchivePath, rightKey)
	if err != nil {
		// typed 的 detail 字段(age stderr 摘要)不进 Error();失败时
		// 打出来,否则密文面失败只剩单一公开答案,无法取证。
		t.Fatalf("preview (real age): %v (details=%v)", err, errDetails(err))
	}
	assertRefs(t, "real-age zero-drift OnlyInExport", preview.OnlyInExport)
	assertRefs(t, "real-age zero-drift OnlyInTarget", preview.OnlyInTarget)
	if preview.ManifestDigest != receipt.ManifestDigest {
		t.Fatalf("real-age preview digest drifted: %q vs %q", preview.ManifestDigest, receipt.ManifestDigest)
	}

	// 确认导入:全链走通,换库发生。
	applied, err := ApplyConfigImport(context.Background(), db, vault, &fakeRevoker{n: 1},
		receipt.ArchivePath, rightKey, receipt.ManifestDigest, true)
	if err != nil {
		t.Fatalf("ApplyConfigImport (real age): %v", err)
	}
	if applied.RevokedSessions != 1 || applied.DBIncarnation != receipt.Manifest.DBIncarnation {
		t.Fatalf("real-age apply receipt %+v disagrees with the manifest %+v", applied, receipt.Manifest)
	}
	assertRefs(t, "real-age resources after restore", projectOf(t, db),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"})
}

// ---- 身份连续性(naslo-b429,architecture.md §6.1)-------------------------

// seedImportPrincipal 落一枚主体行(LOCAL USER;导入面身份连续性臂的
// fixture 基座)。
func seedImportPrincipal(t *testing.T, db *sqlite.DB, uid, name string) {
	t.Helper()
	mustSeed(t, db, `INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
		VALUES (?, 'LOCAL', 'USER', ?, 'ACTIVE', ?, ?)`, uid, name, dbNow(), dbNow())
}

// TestConfigArchiveRejectsTornIdentityAccounts 身份连续性硬闸(恢复路径
// 上的「留存账号」核对):密封账号半边(本地口令)在场而主体行缺席的
// 世界=撕裂/异源恢复,预览即 typed CONFIG_ARCHIVE_INVALID——撕裂世界
// 进不了库,恢复面不存在「先换库再发现」的窗口。
func TestConfigArchiveRejectsTornIdentityAccounts(t *testing.T) {
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	seedImportPrincipal(t, db, "usr-alice", "alice")
	mustSeed(t, db, `INSERT INTO identity_credentials (principal_uid, credential_epoch, password_ref, updated_at)
		VALUES ('usr-alice', 1, 'auth/password/usr-alice', ?)`, dbNow())
	// 攻击者臂:裸连接删掉主体行,留下配不上主体的密封凭据(任何健康
	// 路径都产生不了的形状——删除动词随主体销毁凭据行)。
	snap := mutateSnapshotCopy(t, exportSnapshot(t, db),
		`DELETE FROM principals WHERE id = 'usr-alice'`)
	crafted := craftArchive(t, t.TempDir(), snap, nil)
	_, err := PreviewConfigImport(context.Background(), db, fakeVault{}, crafted, "id")
	wantTyped(t, err, "torn identity account", CodeArchiveInvalid)
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("refusal is not a typed error: %v", err)
	}
	if !strings.Contains(ee.Details["violations"], "identity_credentials: usr-alice") {
		t.Fatalf("refusal details must name the torn account, got %v", ee.Details)
	}
}

// TestConfigImportReceiptReportsRetiredIdentityRecords 导入回执的「文件
// 身份记录」核对半边(显式报告,不拒绝):RETAIN 形状的世界——授权行钉
// 在已删主体名下——合法导入,回执如实携带退休身份计数;活主体引用不计。
func TestConfigImportReceiptReportsRetiredIdentityRecords(t *testing.T) {
	ctx := context.Background()
	db := openTransferDB(t)
	seedSpace(t, db, "spc-1", "pool-a")
	seedImportPrincipal(t, db, "usr-live", "live")
	mustSeed(t, db, `INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at) VALUES
		('shf-1', 'usr-live', 'RW', ?, ?),
		('shf-1', 'usr-dead', 'RW', ?, ?)`,
		dbNow(), dbNow(), dbNow(), dbNow())
	vault := fakeVault{}
	receipt := exportForTest(t, db, vault)

	applied, err := ApplyConfigImport(ctx, db, vault, &fakeRevoker{n: 0},
		receipt.ArchivePath, "ignored-identity", receipt.ManifestDigest, true)
	if err != nil {
		t.Fatalf("ApplyConfigImport: %v", err)
	}
	if applied.RetiredIdentityRecords != 1 {
		t.Fatalf("receipt retired-identity records = %d, want 1 (usr-dead grant; usr-live grant not counted)",
			applied.RetiredIdentityRecords)
	}
}
