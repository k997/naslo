package recovery

// fixture_test.go — 域级测试基座(testutil 基线克隆 + 真导出器铸造的归档
// + 明文直通 vault)。白盒测试合法跨包搭 fixture(archtest:_test.go 不在
// 范围),这里 import protection 的导出面来铸造真实格式的归档——
// recovery 的归档读面与 protection 的导出面之间的 wire 契约由这条
// 往返钉死,不是由重declare的常量自证。
//
// 攻击者臂直接 craft:坏 tar、篡改 manifest、损坏快照——归档在读面眼里
// 就是敌意的(configtransfer_test 同一方法学)。

import (
	"archive/tar"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"

	_ "modernc.org/sqlite" // 坏快照/异库铸造面的裸驱动
)

// fakeVault 是 ArchiveVault 的明文直通替身(configtransfer_test 同形):
// 加密=原样落盘,解密=原样交付;预算语义同规(端口语义,替身不装傻)。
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
		return fmt.Errorf("fake vault: plaintext %d exceeds budget %d", len(b), maxPlaintext)
	}
	return os.WriteFile(outPath, b, 0o600)
}

// restoreEnv 造一个完整的老世界 dataDir:真控制库(基线克隆,链尾
// schema,种一枚 ACTIVE 会话行)+ 真 principals.json(bootstrap 窗口,
// 由真 auth 构造给出)。归档从另一个克隆世界铸出(不同化身,同样种一
// 枚 ACTIVE 会话行)——替库才可观察(同库导出的化身与活库相同,替换
// 无从断言),且「候选库自带 ACTIVE 行」的种豆钉才成立(naslo-avp:会
// 话是库内行,恢复要堵的正是活库旧行与候选自带行这两处)。
type restoreEnv struct {
	dir           string // dataDir
	archive       string // 加密(明文直通)归档路径
	facts         protection.ExportReceipt
	oldDigest     string // 老世界 naslo.db 的 sha256
	incarnation   string // 老世界化身
	dbIncarnation string // 归档世界化身(替库后的期望值)
}

func newRestoreEnv(t *testing.T, seedExport ...func(*testing.T, *sqlite.DB)) *restoreEnv {
	t.Helper()
	dir := t.TempDir()
	env := &restoreEnv{dir: dir}

	// 老世界控制库:基线克隆(真 bootstrap、链尾 schema),种一枚
	// ACTIVE 会话行(活库旧会话;替库把它随库消亡,回执如盘点数)。
	db := testutil.OpenControlCloneAt(t, filepath.Join(dir, ControlDBFileName))
	seedActiveSession(t, db, "seed-live")

	// 身份面(naslo-avp):principals.json 是纯 bootstrap 窗口文件,用真
	// auth 构造给出;凭据/会话的权威库与恢复语义的克隆库解耦(那枚
	// Issue 出的会话落在本 temp 目录的 auth 库里,不是恢复世界的实体
	// ——恢复世界的会话钉测走上面的直接种豆)。
	authDB, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open auth control db: %v", err)
	}
	t.Cleanup(func() { _ = authDB.Close() })
	authMK, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("identity master key: %v", err)
	}
	if _, err := auth.Bootstrap(dir, authDB, authMK); err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}

	// 老世界库事实与 digest(替库前后的对照锚)。取事实前干净关闭活库
	// 句柄:恢复的前提是 nasd 已停服——打开的句柄会占住 -shm,晋升前的
	// 会话撤销就无法经干净关闭把事务收进主文件(真实世界没有第二个
	// 连接;fixture 必须同一姿态)。干净关闭同时折叠种豆事务,-wal/
	// -shm 消失,digest/化身是纯主文件的稳定事实。
	if err := db.Close(); err != nil {
		t.Fatalf("close live db before staging: %v", err)
	}
	env.oldDigest, _, err = sha256File(env.liveDBPath())
	if err != nil {
		t.Fatalf("digest old world: %v", err)
	}
	env.incarnation = peekIncarnation(t, env.liveDBPath())

	// 归档世界:另一个克隆,化身改写(基线克隆共享同一化身;替库的
	// 可观察性要求两个世界不同身)——从它铸归档。
	otherDir := t.TempDir()
	otherPath := filepath.Join(otherDir, ControlDBFileName)
	other := testutil.OpenControlCloneAt(t, otherPath)
	env.dbIncarnation = peekIncarnation(t, otherPath)
	if env.dbIncarnation == env.incarnation {
		if err := other.Close(); err != nil {
			t.Fatalf("close export world before rewrite: %v", err)
		}
		raw, err := sql.Open("sqlite", otherPath)
		if err != nil {
			t.Fatalf("open export world: %v", err)
		}
		if _, err := raw.Exec(
			`UPDATE nas_meta SET db_incarnation = 'f1e2d3c4b5a69788' WHERE singleton = 1`); err != nil {
			t.Fatalf("re-incarnate export world: %v", err)
		}
		if err := raw.Close(); err != nil {
			t.Fatalf("close export world: %v", err)
		}
		env.dbIncarnation = "f1e2d3c4b5a69788"
		other = testutil.ReopenControlDB(t, otherPath)
	}
	// 候选库种豆:导出世界种一枚 ACTIVE 会话行与一枚推送目标行——归档
	// 快照随之自带,替库晋升前的撤销/退役才有实体可堵(写后必观察由
	// seeder 自证;§13:不能复活旧登录或旧推送目标)。
	seedActiveSession(t, other, "seed-export")
	seedPushDevice(t, other, "seed-export")
	// 身份世界的附加种豆(身份连续性钉测用):在导出世界落额外行,归档
	// 快照随之携带。
	for _, seed := range seedExport {
		seed(t, other)
	}
	receipt, err := protection.ExportConfigArchive(context.Background(), other, fakeVault{},
		protection.ExportOptions{Recipient: "age1fixture", Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("export config archive: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatalf("close export source: %v", err)
	}
	env.archive = receipt.ArchivePath
	env.facts = receipt
	return env
}

func (e *restoreEnv) liveDBPath() string { return filepath.Join(e.dir, ControlDBFileName) }

func (e *restoreEnv) rollbackArtifactPath() string { return e.liveDBPath() + rollbackArtifactSuffix }

// seedActiveSession 给一个已打开的控制库直接种一枚 ACTIVE 会话行。种豆
// 钉(naslo-avp:会话是库内行):恢复/回滚要堵的实体必须先确实在场,
// 「读回 0」才是证据而不是同义反复。恢复面只认行,不认签发语义——签发
// 路径(Issue 的权威门/epoch 门)由 auth 包自己的测试钉。写后必观察:
// 重读 ACTIVE 计数恰一枚。
func seedActiveSession(t *testing.T, db *sqlite.DB, principalUID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions
			   (token_hash, principal_uid, credential_epoch, issued_at, idle_expires_at, absolute_expires_at, state)
			 VALUES (?, ?, 0, ?, ?, ?, 'ACTIVE')`,
			"seeded-"+strings.Repeat("ab", 28), principalUID,
			jsonx.FormatTime(now), jsonx.FormatTime(now.Add(30*time.Minute)),
			jsonx.FormatTime(now.Add(12*time.Hour)))
		return err
	})
	if err != nil {
		t.Fatalf("seed active session: %v", err)
	}
	if got := countActiveSessionsDB(t, db); got != 1 {
		t.Fatalf("seeded ACTIVE session count = %d, want 1 (write-after-observe)", got)
	}
}

// seedPushDevice 给一个已打开的控制库直接种一枚推送目标行(种豆钉同
// seedActiveSession:恢复要堵的实体先确实在场,「读回 0」才是证据)。
func seedPushDevice(t *testing.T, db *sqlite.DB, principalUID string) {
	t.Helper()
	ctx := context.Background()
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO push_devices (id, principal, token, label, created_at, updated_at)
			 VALUES (?, ?, ?, 'fixture', ?, ?)`,
			"pd-seed0000000000000000x2", principalUID, "seeded-device-token", now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed push device: %v", err)
	}
	var got int64
	if rerr := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM push_devices`).Scan(&got)
	}); rerr != nil || got != 1 {
		t.Fatalf("seeded push device count = %d err=%v, want 1 (write-after-observe)", got, rerr)
	}
}

// countSessionsDB 数一个已打开控制库里指定状态的会话行(测试探针)。
func countSessionsDB(t *testing.T, db *sqlite.DB, state string) int64 {
	t.Helper()
	var n int64
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM sessions WHERE state = ?", state).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s sessions: %v", state, err)
	}
	return n
}

func countActiveSessionsDB(t *testing.T, db *sqlite.DB) int64 {
	return countSessionsDB(t, db, "ACTIVE")
}

// countSessionsFile 打开只读文件连接数指定状态的会话行(测试探针:写后
// 必观察的读回半边——直接 SQL 读磁盘上的库文件,不走任何缓存面)。
func countSessionsFile(t *testing.T, path, state string) int64 {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open %s read-only: %v", path, err)
	}
	defer func() { _ = q.Close() }()
	var n int64
	if err := q.QueryRowContext(context.Background(),
		"SELECT count(*) FROM sessions WHERE state = ?", state).Scan(&n); err != nil {
		t.Fatalf("count %s sessions in %s: %v", state, path, err)
	}
	return n
}

func countActiveSessionsFile(t *testing.T, path string) int64 {
	return countSessionsFile(t, path, "ACTIVE")
}

// countPushDevicesFile 打开只读文件连接数推送目标行(测试探针,写后必
// 观察的读回半边)。
func countPushDevicesFile(t *testing.T, path string) int64 {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open %s read-only: %v", path, err)
	}
	defer func() { _ = q.Close() }()
	var n int64
	if err := q.QueryRowContext(context.Background(),
		"SELECT count(*) FROM push_devices").Scan(&n); err != nil {
		t.Fatalf("count push devices in %s: %v", path, err)
	}
	return n
}

// peekIncarnation 用只读文件打开读 nas_meta(测试探针)。
func peekIncarnation(t *testing.T, path string) string {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open read-only %s: %v", path, err)
	}
	defer func() { _ = q.Close() }()
	var inc string
	if err := q.QueryRowContext(context.Background(),
		"SELECT db_incarnation FROM nas_meta WHERE singleton = 1").Scan(&inc); err != nil {
		t.Fatalf("read incarnation from %s: %v", path, err)
	}
	return inc
}

// craftArchive 直接铸一份任意成员的 tar(攻击者臂:白名单外成员/坏形状)。
func craftArchive(t *testing.T, path string, members map[string][]byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatalf("craft archive: %v", err)
	}
	defer func() { _ = f.Close() }()
	tw := tar.NewWriter(f)
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		body := members[name]
		if err := tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o600, Size: int64(len(body)),
			ModTime: time.Now(), Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatalf("craft header %s: %v", name, err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatalf("craft body %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close crafted tar: %v", err)
	}
}

// forgedManifest 铸一份 recovery 读面词汇的 manifest 字节(攻击者臂:
// 谎报 digest/format/schema 的清单)。
func forgedManifest(t *testing.T, format string, formatVersion int, schema int64,
	incarnation, role, digest string, size int64) []byte {
	t.Helper()
	raw, err := json.Marshal(archiveManifest{
		Format: format, FormatVersion: formatVersion,
		SchemaVersion: schema, DBIncarnation: incarnation, DBRole: role,
		CreatedAt:      "2026-10-06T00:00:00Z",
		SnapshotDigest: digest, SnapshotBytes: size,
	})
	if err != nil {
		t.Fatalf("forge manifest: %v", err)
	}
	return raw
}

// foreignSnapshotDB 铸一个有对象但无 nas_meta 的异库快照。
func foreignSnapshotDB(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "foreign.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE alien(x)"); err != nil {
		t.Fatalf("seed alien: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}
	return path
}

// brokenSnapshotDB 铸一个 integrity_check 不过的损坏快照(截断页污染)。
func brokenSnapshotDB(t *testing.T, dir string) string {
	t.Helper()
	base := testutil.CloneBaselineFile(t, dir, "base.db")
	raw, err := sql.Open("sqlite", base)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE t(x)"); err != nil {
		t.Fatalf("seed raw: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatalf("read base: %v", err)
	}
	mid := len(data) / 2
	for i := mid; i < len(data) && i < mid+4096; i++ {
		data[i] = 0xDE
	}
	broken := filepath.Join(dir, "broken.db")
	if err := os.WriteFile(broken, data, 0o600); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	return broken
}

// mustRead 读整个文件(铸造臂用),失败即测试失败。
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// errsIs 是 errs.Is 的测试侧简写。
func errsIs(err error, code errs.Code) bool { return errs.Is(err, code) }
