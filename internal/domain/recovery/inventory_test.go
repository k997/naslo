package recovery

// inventory_test.go — 检查/盘点面(票面第 1 件「检查安装:库存在性分类」
// + 任务面的「恢复前 dry-run 盘点报告」)钉测:分类词汇逐腿、盘点零
// 写入、权威态成员逐一如实。
//
// 分类腿与 sqlite.Open/migrate 的拒绝分支一一对应(同一把尺子的只读
// 投影):absent / no-schema(异库) / bootstrap-interrupted / schema-newer
// / schema-older / current(含完整性+外键) / unreadable。

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// TestInventoryClassifiesControlDB 逐腿钉分类。
func TestInventoryClassifiesControlDB(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		inv, err := Inventory(t.TempDir())
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassAbsent {
			t.Fatalf("class = %q, want absent", inv.DB.Class)
		}
	})
	t.Run("current", func(t *testing.T) {
		dir := t.TempDir()
		testutil.CloneBaselineFile(t, dir, ControlDBFileName)
		inv, err := Inventory(dir)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassCurrent {
			t.Fatalf("class = %q, want current", inv.DB.Class)
		}
		if inv.DB.SchemaVersion != sqlite.CurrentSchemaVersion() {
			t.Fatalf("schema = %d, want %d", inv.DB.SchemaVersion, sqlite.CurrentSchemaVersion())
		}
		if inv.DB.Incarnation == "" {
			t.Error("incarnation empty on a current db")
		}
		if inv.DB.Integrity != "ok" || inv.DB.ForeignKeys != "ok" {
			t.Fatalf("integrity/fk = %q/%q, want ok/ok", inv.DB.Integrity, inv.DB.ForeignKeys)
		}
	})
	t.Run("no-schema", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ControlDBFileName), []byte("not a database at all"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		inv, err := Inventory(dir)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassNoSchema && inv.DB.Class != DBClassUnreadable {
			t.Fatalf("class = %q, want no-schema or unreadable", inv.DB.Class)
		}
	})
	t.Run("bootstrap-interrupted", func(t *testing.T) {
		dir := t.TempDir()
		path := testutil.CloneBaselineFile(t, dir, ControlDBFileName)
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("open raw: %v", err)
		}
		if _, err := raw.Exec(`DELETE FROM nas_meta`); err != nil {
			t.Fatalf("strip nas_meta: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close raw: %v", err)
		}
		inv, err := Inventory(dir)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassBootstrapInterrupted {
			t.Fatalf("class = %q, want bootstrap-interrupted", inv.DB.Class)
		}
	})
	t.Run("schema-newer", func(t *testing.T) {
		dir := t.TempDir()
		path := testutil.CloneBaselineFile(t, dir, ControlDBFileName)
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("open raw: %v", err)
		}
		if _, err := raw.Exec(`UPDATE nas_meta SET schema_version = schema_version + 1 WHERE singleton = 1`); err != nil {
			t.Fatalf("bump version: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close raw: %v", err)
		}
		inv, err := Inventory(dir)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassNewer {
			t.Fatalf("class = %q, want schema-newer", inv.DB.Class)
		}
	})
	t.Run("schema-older", func(t *testing.T) {
		dir := t.TempDir()
		path := testutil.CloneBaselineFile(t, dir, ControlDBFileName)
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("open raw: %v", err)
		}
		if _, err := raw.Exec(`UPDATE nas_meta SET schema_version = schema_version - 1 WHERE singleton = 1`); err != nil {
			t.Fatalf("drop version: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close raw: %v", err)
		}
		inv, err := Inventory(dir)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		if inv.DB.Class != DBClassOlder {
			t.Fatalf("class = %q, want schema-older", inv.DB.Class)
		}
	})
}

// --- nas_meta 探针失败的注入缝(naslo-h3cee①)------------------------------
//
// classifyControlDB 自己按路径开库,而「第二个探针失败」无法用数据构造:
// 同一只读句柄上的两次 sqlite_master 扫描,后者不会先于前者失败。钉测经
// classifyNoMetaDB 的 sqlite.Querier 缝注入:脚本化 database/sql 驱动回
// 真实 *sql.Row(第一探针 objects=3,第二探针失败=证据通道中断)。

// probeScriptDriver 是脚本化探针替身:第一次查询回 objects=3(有对象,
// 排除「空库」分支),此后一律失败——模拟盘上证据通道中断。
type probeScriptDriver struct{ calls int }

func (d *probeScriptDriver) Open(string) (driver.Conn, error)    { return d, nil }
func (d *probeScriptDriver) Prepare(string) (driver.Stmt, error) { return d, nil }
func (d *probeScriptDriver) Close() error                        { return nil }
func (d *probeScriptDriver) Begin() (driver.Tx, error)           { return nil, errors.New("script: no tx") }
func (d *probeScriptDriver) NumInput() int                       { return -1 }
func (d *probeScriptDriver) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("script: no exec")
}
func (d *probeScriptDriver) Query([]driver.Value) (driver.Rows, error) {
	d.calls++
	if d.calls == 1 {
		return &probeScriptRows{}, nil
	}
	return nil, errors.New("script: simulated probe failure (evidence channel down)")
}

type probeScriptRows struct{ sent bool }

func (r *probeScriptRows) Columns() []string { return []string{"n"} }
func (r *probeScriptRows) Close() error      { return nil }
func (r *probeScriptRows) Next(dest []driver.Value) error {
	if r.sent {
		return io.EOF
	}
	r.sent = true
	dest[0] = int64(3)
	return nil
}

var probeScriptRegistered bool

// TestClassifyNoMetaDBProbeFailureIsUnreadable:nas_meta 探针失败必须归
// Unreadable——修前该错误被丢弃(_ = …Scan),metaTables=0,损坏库/中断
// bootstrap 被误报为 NoSchema(异库「拒绝触碰」分支),与上方兄弟探针
// (probe failed → Unreadable)的裁决不对称(纪律 5:读失败不得当作没有)。
func TestClassifyNoMetaDBProbeFailureIsUnreadable(t *testing.T) {
	if !probeScriptRegistered {
		sql.Register("recovery-probe-script", &probeScriptDriver{})
		probeScriptRegistered = true
	}
	db, err := sql.Open("recovery-probe-script", "")
	if err != nil {
		t.Fatalf("open scripted db: %v", err)
	}
	defer func() { _ = db.Close() }()
	status := classifyNoMetaDB(context.Background(), db, DBStatus{BinaryVersion: 1})
	if status.Class != DBClassUnreadable {
		t.Fatalf("nas_meta probe failure classified %q (%q), want unreadable — 探针失败不是异库证据",
			status.Class, status.Detail)
	}
}

// TestInventoryListsAuthoritativeState 盘点如实列权威态成员,且零写入。
func TestInventoryListsAuthoritativeState(t *testing.T) {
	env := newRestoreEnv(t)

	before := map[string]string{}
	entries, err := os.ReadDir(env.dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil {
			before[e.Name()] = info.ModTime().String() + "|" + fmtSig(info)
		}
	}

	inv, err := Inventory(env.dir)
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	byName := map[string]FileFact{}
	for _, f := range inv.Files {
		byName[f.Name] = f
	}
	for name, wantPresent := range map[string]bool{
		ControlDBFileName:   true,
		PrincipalsFileName:  true,
		MasterKeyFileName:   false, // 老世界 fixture 未铸密钥
		TokenKeyFileName:    false,
		LoginLimitsFileName: false,
		ViewRootDirName:     false,
		TLSDirName:          false,
	} {
		f, ok := byName[name]
		if !ok {
			t.Fatalf("inventory missing authoritative member %q", name)
		}
		if f.Present != wantPresent {
			t.Fatalf("%s present = %v, want %v", name, f.Present, wantPresent)
		}
	}
	// 用户数据面必须带明示注记(恢复动作永不触碰)。
	if f := byName[ViewRootDirName]; !strings.Contains(f.Note, "永不") && !strings.Contains(f.Note, "用户数据") {
		t.Fatalf("view root note = %q, want an explicit user-data marker", f.Note)
	}
	// 零写入:目录内容与 mtime 全程未变。
	entries, err = os.ReadDir(env.dir)
	if err != nil {
		t.Fatalf("re-read dir: %v", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && before[e.Name()] != info.ModTime().String()+"|"+fmtSig(info) {
			t.Fatalf("inventory mutated %s", e.Name())
		}
	}
	if len(entries) != len(before) {
		t.Fatalf("inventory changed the directory listing: %d entries, want %d", len(entries), len(before))
	}
}

// TestInventoryRejectsMissingDataDir 数据目录缺席是盘点自身的 typed 拒绝。
func TestInventoryRejectsMissingDataDir(t *testing.T) {
	if _, err := Inventory(filepath.Join(t.TempDir(), "nope")); !os.IsNotExist(err) {
		t.Fatalf("missing dataDir = %v, want ENOENT", err)
	}
}

func fmtSig(info os.FileInfo) string {
	return info.Mode().String()
}

// ---- 归档读面(四道闸)钉测 ----

// TestVerifyArchiveRoundTrip 真导出器铸造的归档必须通过 recovery 读面:
// 事实与 manifest 一致,digest 相等。这是与 protection 之间 wire 契约的
// 往返钉(词汇同源 internal/configarchive,端到端行为仍由真包往返自证)。
func TestVerifyArchiveRoundTrip(t *testing.T) {
	env := newRestoreEnv(t)
	workDir := t.TempDir()
	facts, err := VerifyArchive(context.Background(), fakeVault{}, env.archive, "unused", workDir)
	if err != nil {
		t.Fatalf("verify archive: %v", err)
	}
	if facts.SchemaVersion != env.facts.Manifest.SchemaVersion ||
		facts.DBIncarnation != env.facts.Manifest.DBIncarnation ||
		facts.SnapshotDigest != env.facts.Manifest.SnapshotDigest ||
		facts.SnapshotBytes != env.facts.Manifest.SnapshotBytes {
		t.Fatalf("facts = %+v, want the exporter's manifest %+v", facts, env.facts.Manifest)
	}
	if facts.ManifestDigest != env.facts.ManifestDigest {
		t.Fatalf("manifest digest = %q, want %q", facts.ManifestDigest, env.facts.ManifestDigest)
	}
	// 交付的快照文件必须真实在盘且 digest 相等(写后必观察)。
	digest, size, err := sha256File(filepath.Join(workDir, "snapshot.db"))
	if err != nil {
		t.Fatalf("digest delivered snapshot: %v", err)
	}
	if digest != facts.SnapshotDigest || size != facts.SnapshotBytes {
		t.Fatalf("delivered snapshot %s/%d, want %s/%d", digest, size, facts.SnapshotDigest, facts.SnapshotBytes)
	}
}

// TestVerifyArchiveGateLegs 四道闸的攻击者臂:伪造成员/谎报 digest/
// 异库快照/损坏快照,全部 typed 拒绝且不交付快照。
func TestVerifyArchiveGateLegs(t *testing.T) {
	ctx := context.Background()
	env := newRestoreEnv(t)
	badDigest := strings.Repeat("ff", 32)

	legs := []struct {
		name    string
		members map[string][]byte
		wantErr func(err error) bool
	}{
		{
			name: "third-member-whitelist",
			members: map[string][]byte{
				"manifest.json": []byte("{}"),
				"snapshot.db":   []byte("x"),
				"extra.txt":     []byte("smuggled"),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
		{
			name: "missing-manifest",
			members: map[string][]byte{
				"snapshot.db": []byte("x"),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
		{
			name: "lying-digest",
			members: map[string][]byte{
				"manifest.json": forgedManifest(t, ArchiveFormat, ArchiveFormatVersion,
					env.facts.Manifest.SchemaVersion, env.incarnation, env.facts.Manifest.DBRole, badDigest,
					env.facts.Manifest.SnapshotBytes),
				"snapshot.db": mustRead(t, env.liveDBPath()),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
		{
			name: "foreign-format",
			members: map[string][]byte{
				"manifest.json": forgedManifest(t, "other-product-export", 1,
					env.facts.Manifest.SchemaVersion, env.incarnation, env.facts.Manifest.DBRole,
					env.facts.Manifest.SnapshotDigest, env.facts.Manifest.SnapshotBytes),
				"snapshot.db": mustRead(t, env.liveDBPath()),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
		{
			name: "foreign-schema-db",
			members: map[string][]byte{
				"manifest.json": forgedManifest(t, ArchiveFormat, ArchiveFormatVersion,
					env.facts.Manifest.SchemaVersion, "inc-alien", env.facts.Manifest.DBRole,
					env.facts.Manifest.SnapshotDigest, env.facts.Manifest.SnapshotBytes),
				"snapshot.db": mustRead(t, foreignSnapshotDB(t, t.TempDir())),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
		{
			name: "broken-db",
			members: map[string][]byte{
				"manifest.json": forgedManifest(t, ArchiveFormat, ArchiveFormatVersion,
					env.facts.Manifest.SchemaVersion, env.incarnation, env.facts.Manifest.DBRole, "", 0),
				"snapshot.db": mustRead(t, brokenSnapshotDB(t, t.TempDir())),
			},
			wantErr: func(err error) bool { return errsIs(err, CodeRecoveryArchiveInvalid) },
		},
	}
	for _, leg := range legs {
		t.Run(leg.name, func(t *testing.T) {
			// broken-db 臂的 manifest digest/size 由铸造结果回填。
			if leg.name == "broken-db" {
				brokenPath := brokenSnapshotDB(t, t.TempDir())
				leg.members["snapshot.db"] = mustRead(t, brokenPath)
				digest, size, err := sha256File(brokenPath)
				if err != nil {
					t.Fatalf("digest broken snapshot: %v", err)
				}
				leg.members["manifest.json"] = forgedManifest(t, ArchiveFormat, ArchiveFormatVersion,
					env.facts.Manifest.SchemaVersion, env.incarnation, env.facts.Manifest.DBRole, digest, size)
			}
			archive := filepath.Join(t.TempDir(), "leg.age")
			craftArchive(t, archive, leg.members)
			workDir := t.TempDir()
			_, err := VerifyArchive(ctx, fakeVault{}, archive, "unused", workDir)
			if !leg.wantErr(err) {
				t.Fatalf("gate leg = %v, want RECOVERY_ARCHIVE_INVALID", err)
			}
			// 拒绝不交付:workDir 不留快照。
			if _, statErr := os.Stat(filepath.Join(workDir, "snapshot.db")); !os.IsNotExist(statErr) {
				t.Fatalf("refused verification delivered a snapshot (stat err %v)", statErr)
			}
		})
	}
}
