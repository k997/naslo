package recovery

// reset_test.go — 配置重置的域级钉测(naslo-so9.5)。真实 fs + 真实
// sqlite(基线克隆 + 真 auth 构造的首装窗口文件),不用 mock 自证:
//
//   - 预览零写入:整树 digest 在 PreviewReset 前后逐字节一致;
//   - 拒绝零变更:确认门/锚复核/marker/归属门拒绝后整树 digest 一致,
//     种入的 ACTIVE 会话行原样;
//   - 执行写后必观察:控制面成员在活路径缺席、产物逐字节保真、用户
//     数据面与外部配置(fstab,数据目录之外)逐字节未动——负向钉测
//     (§13「不触发格式化、目录清理或外部配置重写」做了就要红);
//   - 新管理员凭据可建立:重置后用真 auth.Bootstrap 在同一数据目录
//     铸出新的活 bootstrap 令牌(既有 bootstrap/admin 建立路径,验收
//     标准「需新管理员凭据方可继续」的域级证明)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// resetEnv 是重置钉测的完整老世界:数据目录(真控制库+真身份窗口+
// 全套控制面成员+用户数据面)+ 数据目录之外的外部配置(fstab 与
// provider 配置——「外部配置未被改动」的实体)。
type resetEnv struct {
	outer     string // 数据目录的宿主目录(外部配置住这一层)
	dir       string // dataDir(传给 Reset 的唯一路径)
	fstab     string // 外部配置 1:fstab(数据目录之外)
	provider  string // 外部配置 2:provider 配置(数据目录之外)
	dbDigest  string // 老世界控制库主文件 sha256(产物保真的对照锚)
	incarnate string // 老世界化身
}

func newResetEnv(t *testing.T) *resetEnv {
	t.Helper()
	outer := t.TempDir()
	env := &resetEnv{
		outer:    outer,
		dir:      filepath.Join(outer, "data"),
		fstab:    filepath.Join(outer, "fstab"),
		provider: filepath.Join(outer, "provider-smb.conf"),
	}
	if err := os.MkdirAll(env.dir, 0o700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}

	// 外部配置(数据目录之外;重置只收 dataDir,这些必须逐字节幸存)。
	writeFile(t, env.fstab, []byte("/dev/sdX1 /mnt/pool ext4 rw,relatime 0 0\n"), 0o644)
	writeFile(t, env.provider, []byte("# external smb config\n[global]\nworkgroup = HOME\n"), 0o644)

	// 控制库:基线克隆(链尾 schema),种老世界的事实——一枚 ACTIVE
	// 会话、一名主体、一条空间、一条 APPLIED 挂载台账(预览投影与
	// 「引用清空」的实体)。取 digest 前干净关闭(离线前提;fixture 与
	// 真实世界同一姿态,restoreEnv 同一纪律)。
	db := testutil.OpenControlCloneAt(t, filepath.Join(env.dir, ControlDBFileName))
	seedActiveSession(t, db, "seed-live")
	seedResetWorldRows(t, db)
	if err := db.Close(); err != nil {
		t.Fatalf("close live db: %v", err)
	}
	var err error
	env.dbDigest, _, err = sha256File(env.livePath(ControlDBFileName))
	if err != nil {
		t.Fatalf("digest old world: %v", err)
	}
	env.incarnate = peekIncarnation(t, env.livePath(ControlDBFileName))

	// 身份面:principals.json 用真 auth 构造给出(其凭据/会话权威库与
	// 重置世界解耦,fixture_test.go 同一姿态)。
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
	if _, err := auth.Bootstrap(env.dir, authDB, authMK); err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}

	// 密封主钥:真 LoadOrCreateMasterKey 落在数据目录(与 nasd 同路径)。
	if _, err := identity.LoadOrCreateMasterKey(env.livePath(MasterKeyFileName)); err != nil {
		t.Fatalf("master key: %v", err)
	}

	// 其余控制面成员:token.key / login_limits.json / 向导状态(已完成
	// 形——若不换出,新管理员永远无法建立)。
	writeFile(t, env.livePath(TokenKeyFileName), []byte("old-object-token-hmac-key\n"), 0o600)
	writeFile(t, env.livePath(LoginLimitsFileName), []byte(`{"version":1}`), 0o600)
	writeFile(t, filepath.Join(env.dir, StateDirName, "setup-state.json"),
		[]byte(`{"version":1,"completed":true}`), 0o600)

	// 用户数据面:嵌套真实文件(重置后逐字节对照)。
	writeFile(t, filepath.Join(env.dir, ViewRootDirName, "photos/trip.jpg"), []byte("JPEG-bytes-of-trip"), 0o600)
	writeFile(t, filepath.Join(env.dir, ViewRootDirName, "docs/notes.txt"), []byte("user notes\n"), 0o600)

	// 应用数据根与 TLS/support(保留面;引用随库丢失,数据必须幸存)。
	writeFile(t, filepath.Join(env.dir, AppsDirName, "myapp/compose.yaml"), []byte("services: {}\n"), 0o600)
	writeFile(t, filepath.Join(env.dir, TLSDirName, "nas.crt"), []byte("-----CERTIFICATE-----\n"), 0o600)
	writeFile(t, filepath.Join(env.dir, SupportDirName, "support-grants.json"), []byte(`{}`), 0o600)
	return env
}

func (e *resetEnv) livePath(name string) string {
	return filepath.Join(e.dir, filepath.FromSlash(name))
}

// seedResetWorldRows 种老世界的引用实体(主体/空间/挂载台账),预览的
// identities/resources/mount-bindings 投影才有实体可数。列形逐列核对
// v003(principals_v3 建后 RENAME 回 principals)/v005/v009;时间列
// 定宽 30(jsonx)。
func seedResetWorldRows(t *testing.T, db *sqlite.DB) {
	t.Helper()
	now := jsonx.FormatTime(time.Now())
	seedRow(t, db, `INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
		VALUES ('usr-seedadmin', 'LOCAL', 'USER', 'seedadmin', 'ACTIVE', ?, ?)`, now, now)
	seedRow(t, db, `INSERT INTO storage_spaces (id, name, management, availability, confirmed_revision,
		observed_revision, entity_version, created_at, updated_at)
		VALUES ('sp-pool1', 'pool1', 'Managed', 'Available', 1, 1, 1, ?, ?)`, now, now)
	seedRow(t, db, `INSERT INTO mount_records (id, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at)
		VALUES ('mr-seed1', 'sp-pool1', '/dev/sda1', '/mnt/pool1', 'ext4', 'rw', 'APPLIED', '', ?, ?)`, now, now)
}

// seedExtraActiveSession 种第二枚 ACTIVE 会话(与 fixture_test.go 的
// seedActiveSession 不同的 token_hash——token_hash 是主键,同豆重种是
// UNIQUE 冲突,不是幂等)。
func seedExtraActiveSession(t *testing.T, db *sqlite.DB, principalUID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions
			   (token_hash, principal_uid, credential_epoch, issued_at, idle_expires_at, absolute_expires_at, state)
			 VALUES (?, ?, 0, ?, ?, ?, 'ACTIVE')`,
			"seeded-extra-"+strings.Repeat("ef", 24), principalUID,
			jsonx.FormatTime(now), jsonx.FormatTime(now.Add(30*time.Minute)),
			jsonx.FormatTime(now.Add(12*time.Hour)))
		return err
	})
	if err != nil {
		t.Fatalf("seed extra active session: %v", err)
	}
}

// seedRow 执行一条种豆 INSERT 并写后必观察(行数必须 1,RowsAffected
// 两段式)。
func seedRow(t *testing.T, db *sqlite.DB, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("seed rows affected = %d, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed row: %v", err)
	}
}

// writeFile 落一个固定内容的文件(铸造臂用;父目录自动创建)。
func writeFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// treeDigest 对一棵目录树做逐字节摘要(相对路径+内容+模式),外部
// 单文件走同一入口(单成员树)。零写入断言与「用户数据/外部配置未被
// 改动」的对照锚。
func treeDigest(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	var paths []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		if !d.IsDir() {
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		info, err := os.Lstat(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("lstat %s: %v", rel, err)
		}
		fmt.Fprintf(h, "entry %s mode=%s\n", rel, info.Mode().String())
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			fmt.Fprintf(h, "bytes %d %x\n", len(b), sha256.Sum256(b))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func mustFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// mustAnchor 跑一次预览取决策锚(每条拒绝腿用自己的锚;预览零写入)。
func mustAnchor(t *testing.T, dir string) string {
	t.Helper()
	preview, err := PreviewReset(context.Background(), dir)
	if err != nil {
		t.Fatalf("preview %s: %v", dir, err)
	}
	if preview.Anchor == "" {
		t.Fatalf("preview of %s produced no anchor", dir)
	}
	return preview.Anchor
}

// ---- 预览:零写入 + 失去/保留如实 ----

func TestResetPreviewListsLostAndRetainedWithoutWriting(t *testing.T) {
	env := newResetEnv(t)
	ctx := context.Background()

	before := treeDigest(t, env.dir)
	preview, err := PreviewReset(ctx, env.dir)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if after := treeDigest(t, env.dir); after != before {
		t.Fatalf("preview wrote to the data dir (tree digest changed)")
	}

	// 决策锚:活库主文件 digest(执行期同一把尺子)。
	if preview.Anchor != env.dbDigest {
		t.Fatalf("preview anchor = %q, want live db digest %q", preview.Anchor, env.dbDigest)
	}
	if preview.DB.Class != DBClassCurrent {
		t.Fatalf("preview db class = %q, want current", preview.DB.Class)
	}

	// 失去清单:族级计数逐一有实体(种豆钉:先确实在场,「如实列出」
	// 才是证据而不是同义反复)。
	lost := map[string]LostRef{}
	for _, lr := range preview.Lost {
		lost[lr.Family] = lr
		if lr.Detail != "" {
			t.Fatalf("lost family %s failed to project: %s", lr.Family, lr.Detail)
		}
	}
	if got := lost["sessions-active"].Count; got != 1 {
		t.Fatalf("lost sessions-active = %d, want 1 (seeded)", got)
	}
	if got := lost["identities"].Count; got < 1 {
		t.Fatalf("lost identities = %d, want >= 1 (seeded principal)", got)
	}
	if got := lost["mount-bindings"].Count; got != 1 {
		t.Fatalf("lost mount-bindings = %d, want 1 (seeded APPLIED claim)", got)
	}
	if got := lost["resources"].Count; got != 1 {
		t.Fatalf("lost resources = %d, want 1 (seeded space)", got)
	}
	var hasSpace bool
	for _, r := range preview.Resources {
		if r.Kind == "space" && r.ID == "sp-pool1" {
			hasSpace = true
		}
	}
	if !hasSpace {
		t.Fatalf("preview resources must list the seeded space, got %+v", preview.Resources)
	}

	// 保留清单:用户数据面在场且语义明示;外部配置不在数据目录——
	// 结构性保留(本面只收 dataDir 一个路径)。
	var dataPlane *FileFact
	for i := range preview.Retained {
		if preview.Retained[i].Name == ViewRootDirName {
			dataPlane = &preview.Retained[i]
		}
	}
	if dataPlane == nil || !dataPlane.Present {
		t.Fatalf("preview must list the user data plane as present, got %+v", preview.Retained)
	}
}

// ---- 拒绝臂:确认门/锚/marker/归属门,拒绝后什么都没变 ----

func TestResetRefusalsLeaveWorldUntouched(t *testing.T) {
	env := newResetEnv(t)
	ctx := context.Background()

	// 先完成测试自身的全部布景变更(再种一枚会话,供锚复核腿用),
	// 再取零变更对照锚——种豆是测试的写入,不是重置的。
	db := testutil.ReopenControlDB(t, env.livePath(ControlDBFileName))
	seedExtraActiveSession(t, db, "seed-second")
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	before := treeDigest(t, env.dir)

	// 确认门:无 -confirm = typed 428。
	_, err := Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: env.dbDigest, Confirm: false})
	if !errsIs(err, errs.CodePreconditionRequired) {
		t.Fatalf("no-confirm err = %v, want PRECONDITION_REQUIRED", err)
	}
	// 锚词形:确认了但没带锚 = SCHEMA_INVALID。
	_, err = Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: "", Confirm: true})
	if !errsIs(err, errs.CodeSchemaInvalid) {
		t.Fatalf("no-anchor err = %v, want SCHEMA_INVALID", err)
	}
	// marker 拒绝:中断的 restore 在场,重置与续跑不并存(锚先用预览
	// 取好,marker 门在锚复核之后)。
	if err := writeCommitMarker(env.dir, CommitMarker{
		SchemaVersion: markerSchemaVersion, SnapshotDigest: strings.Repeat("ab", 32),
		CreatedAt: jsonx.FormatTime(time.Now()),
	}); err != nil {
		t.Fatalf("write marker in data dir: %v", err)
	}
	_, err = Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: mustAnchor(t, env.dir), Confirm: true})
	if !errsIs(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("marker-present err = %v, want RECOVERY_REQUIRED", err)
	}
	if err := os.Remove(markerPath(env.dir)); err != nil {
		t.Fatalf("remove marker: %v", err)
	}
	// 锚复核:预览时取的锚是老 digest,再种豆后主文件已变 = 409。
	stalePreview := mustAnchor(t, env.dir)
	_, err = Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: env.dbDigest, Confirm: true})
	if !errsIs(err, errs.CodeVersionConflict) {
		t.Fatalf("stale-anchor err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if stalePreview == env.dbDigest {
		t.Fatal("test setup broken: extra session must change the db digest")
	}

	// 归属门:异库(no nas_meta 有对象)与不可读库都拒绝——形状不是
	// 归属,证据缺席不处置。各自的锚先用自己的预览取(锚只证明「就是
	// 这份字节」,归属判断在归属门)。
	foreign := t.TempDir()
	if err := os.Rename(foreignSnapshotDB(t, t.TempDir()), filepath.Join(foreign, ControlDBFileName)); err != nil {
		t.Fatalf("place foreign db: %v", err)
	}
	_, err = Reset(ctx, ResetOptions{DataDir: foreign, Anchor: mustAnchor(t, foreign), Confirm: true})
	if !errsIs(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("foreign-db err = %v, want RECOVERY_REQUIRED", err)
	}
	unreadable := t.TempDir()
	// 无 SQLite magic 的纯文本:驱动开箱即拒(与损坏页不同,这是任何
	// sqlite 面都无法读取的文件,归属证据缺席)。
	writeFile(t, filepath.Join(unreadable, ControlDBFileName), []byte("definitely not a database file"), 0o600)
	_, err = Reset(ctx, ResetOptions{DataDir: unreadable, Anchor: mustAnchor(t, unreadable), Confirm: true})
	if !errsIs(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("unreadable-db err = %v, want RECOVERY_REQUIRED", err)
	}

	// 全部拒绝之后:数据目录逐字节原样(拒绝先于任何变更)。
	if after := treeDigest(t, env.dir); after != before {
		t.Fatalf("data dir changed under refusals")
	}
}

// ---- 执行臂:换出 + 写后必观察 + 负向钉测 + 凭据建立缝 ----

func TestResetExecutesPreservesUserDataAndReopensBootstrap(t *testing.T) {
	env := newResetEnv(t)
	ctx := context.Background()

	// 执行前固定对照锚:用户数据面/外部配置/保留面的逐字节内容。
	oldUser := map[string][]byte{
		"photos/trip.jpg": mustFileBytes(t, filepath.Join(env.dir, ViewRootDirName, "photos/trip.jpg")),
		"docs/notes.txt":  mustFileBytes(t, filepath.Join(env.dir, ViewRootDirName, "docs/notes.txt")),
	}
	oldFstab := mustFileBytes(t, env.fstab)
	oldProvider := mustFileBytes(t, env.provider)
	oldApp := mustFileBytes(t, filepath.Join(env.dir, AppsDirName, "myapp/compose.yaml"))
	oldTLS := mustFileBytes(t, filepath.Join(env.dir, TLSDirName, "nas.crt"))

	receipt, err := Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: env.dbDigest, Confirm: true})
	if err != nil {
		t.Fatalf("reset: %v", err)
	}

	// 写后必观察 1:控制面成员在活路径全部缺席(直接 stat,不取信回执);
	// 在场过的成员(回执 moved)逐件在产物目录(缺席成员本就没有产物)。
	for _, name := range resetMembers {
		if _, err := os.Lstat(env.livePath(name)); !os.IsNotExist(err) {
			t.Fatalf("member %s still observable at live path after reset (err=%v)", name, err)
		}
	}
	for _, name := range receipt.Moved {
		if _, err := os.Lstat(filepath.Join(receipt.ArtifactDir, filepath.Base(name))); err != nil {
			t.Fatalf("moved member %s missing from artifact dir: %v", name, err)
		}
	}
	// 写后必观察 2:换出的控制库逐字节保真(旧世界可指认,不是销毁)。
	artifactDB := filepath.Join(receipt.ArtifactDir, ControlDBFileName)
	digest, _, err := sha256File(artifactDB)
	if err != nil || digest != env.dbDigest {
		t.Fatalf("artifact db digest = %q (err %v), want old world %q", digest, err, env.dbDigest)
	}
	if got := peekIncarnation(t, artifactDB); got != env.incarnate {
		t.Fatalf("artifact incarnation = %q, want %q", got, env.incarnate)
	}
	// 写后必观察 3(负向钉测):用户数据面、应用数据根、TLS、外部配置
	// 逐字节未动——「保留空间数据」「不触发外部配置重写」的执行证据。
	for name, want := range oldUser {
		if got := mustFileBytes(t, filepath.Join(env.dir, ViewRootDirName, name)); string(got) != string(want) {
			t.Fatalf("user file %s changed after reset", name)
		}
	}
	if got := mustFileBytes(t, env.fstab); string(got) != string(oldFstab) {
		t.Fatal("external fstab changed after reset (外部配置重写红线)")
	}
	if got := mustFileBytes(t, env.provider); string(got) != string(oldProvider) {
		t.Fatal("external provider config changed after reset (外部配置重写红线)")
	}
	if got := mustFileBytes(t, filepath.Join(env.dir, AppsDirName, "myapp/compose.yaml")); string(got) != string(oldApp) {
		t.Fatal("app data root changed after reset (目录清理红线)")
	}
	if got := mustFileBytes(t, filepath.Join(env.dir, TLSDirName, "nas.crt")); string(got) != string(oldTLS) {
		t.Fatal("TLS material changed after reset")
	}
	// 负向钉测:数据目录根不得出现保留面与产物宿主之外的任何新条目
	// (重置既不清理目录,也不在根上重排世界);fixture 建过的保留项
	// 必须逐个在场。
	entries, err := os.ReadDir(env.dir)
	if err != nil {
		t.Fatalf("read data dir: %v", err)
	}
	gotNames := map[string]bool{}
	for _, e := range entries {
		gotNames[e.Name()] = true
	}
	allowed := map[string]bool{
		ViewRootDirName: true, AppsDirName: true, AppsComposeDirName: true,
		TLSDirName: true, SupportDirName: true, RecoveryDirName: true,
		// 单实例护栏锁文件(naslo-89cn):fixture 打开过控制库,锁文件即
		// 常驻数据目录根(内容只是持有者线索,不是控制面成员——不进
		// reset 的换出清单,reset 不动它)。
		filepath.Base(sqlite.InstanceLockPath(ControlDBFileName)): true,
	}
	for name := range gotNames {
		if !allowed[name] {
			t.Fatalf("unexpected entry %q left in data dir root after reset: %v", name, gotNames)
		}
	}
	for _, name := range []string{ViewRootDirName, AppsDirName, TLSDirName, SupportDirName, RecoveryDirName} {
		if !gotNames[name] {
			t.Fatalf("retained entry %q missing from data dir root after reset: %v", name, gotNames)
		}
	}

	// 回执事实:换出清单=在场的六个成员(三件套里 wal/shm 经干净关闭
	// 本就缺席——缺席成员如实跳过)、保留清单含用户数据面。
	if len(receipt.Moved) != 6 {
		t.Fatalf("receipt moved = %v, want the six present members", receipt.Moved)
	}
	for _, want := range []string{ControlDBFileName, PrincipalsFileName, MasterKeyFileName, TokenKeyFileName, LoginLimitsFileName, StateDirName} {
		if !contains(receipt.Moved, want) {
			t.Fatalf("receipt moved missing %q: %v", want, receipt.Moved)
		}
	}
	if receipt.DBIncarnation != env.incarnate {
		t.Fatalf("receipt incarnation = %q, want %q", receipt.DBIncarnation, env.incarnate)
	}
	var dataPlaneRetained bool
	for _, name := range receipt.RetainedPresent {
		if name == ViewRootDirName {
			dataPlaneRetained = true
		}
	}
	if !dataPlaneRetained {
		t.Fatalf("receipt must report the user data plane as retained, got %v", receipt.RetainedPresent)
	}
	if !receipt.BootstrapRequired {
		t.Fatal("receipt must state that new admin credentials are required")
	}

	// 分类自证:重置后的世界,盘点分类=absent(配置世界已清空的读回
	// 证据,不取信回执)。
	status := classifyControlDB(ctx, env.livePath(ControlDBFileName))
	if status.Class != DBClassAbsent {
		t.Fatalf("post-reset control db class = %q, want absent", status.Class)
	}

	// 凭据建立缝(验收标准「需新管理员凭据方可继续」):重置后的数据
	// 目录里,既有 auth.Bootstrap 路径铸出新的活 bootstrap 令牌——首装
	// 向导可建立新管理员(identity 域零改动,复用既有建立路径)。
	freshDB, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "fresh-control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open fresh control db: %v", err)
	}
	t.Cleanup(func() { _ = freshDB.Close() })
	freshMK, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("fresh master key: %v", err)
	}
	store, err := auth.Bootstrap(env.dir, freshDB, freshMK)
	if err != nil {
		t.Fatalf("bootstrap on reset world: %v", err)
	}
	if err := store.RequireFreshBootstrap(); err != nil {
		t.Fatalf("reset world must mint a live bootstrap token: %v", err)
	}
	uid, login, ok := store.BootstrapIdentity()
	if !ok || uid == "" || login == "" {
		t.Fatalf("bootstrap identity missing after reset (uid=%q login=%q ok=%v)", uid, login, ok)
	}
	// 且铸出的是新的窗口文件(旧 token 已随重置换出,不存在复活)。
	if _, err := os.Lstat(env.livePath(PrincipalsFileName)); err != nil {
		t.Fatalf("fresh principals.json must exist after bootstrap: %v", err)
	}
}

// ---- 崩溃窗口:中断重跑收敛 + 幂等 ----

func TestResetRerunCompletesInterruptedWorld(t *testing.T) {
	env := newResetEnv(t)
	ctx := context.Background()

	// W1 模拟:上一轮中断——主文件已入产物目录,其余成员还在活路径
	// (主文件先于 side file 的执行序留下的真实中间态)。
	interrupted := filepath.Join(env.dir, RecoveryDirName, "reset-interrupted")
	if err := os.MkdirAll(interrupted, 0o700); err != nil {
		t.Fatalf("mkdir interrupted artifact dir: %v", err)
	}
	if err := os.Rename(env.livePath(ControlDBFileName), filepath.Join(interrupted, ControlDBFileName)); err != nil {
		t.Fatalf("simulate interrupted move: %v", err)
	}

	// 中断世界的预览:主文件缺席 → 锚=absent(分类如实,不猜)。
	preview, err := PreviewReset(ctx, env.dir)
	if err != nil {
		t.Fatalf("preview interrupted world: %v", err)
	}
	if preview.Anchor != anchorAbsent {
		t.Fatalf("interrupted world anchor = %q, want %q", preview.Anchor, anchorAbsent)
	}
	if preview.DB.Class != DBClassAbsent {
		t.Fatalf("interrupted world db class = %q, want absent", preview.DB.Class)
	}

	// 重跑收敛:剩余成员照搬,收口观察通过。
	receipt, err := Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: anchorAbsent, Confirm: true})
	if err != nil {
		t.Fatalf("reset interrupted world: %v", err)
	}
	for _, name := range resetMembers {
		if _, err := os.Lstat(env.livePath(name)); !os.IsNotExist(err) {
			t.Fatalf("member %s still at live path after rerun (err=%v)", name, err)
		}
	}
	// 中断轮的产物目录不被覆盖(旧世界可指认,零删除纪律)。
	if _, err := os.Lstat(filepath.Join(interrupted, ControlDBFileName)); err != nil {
		t.Fatalf("interrupted artifact dir must survive reruns: %v", err)
	}
	// 本轮产物目录独立新建,只含剩余成员(主文件在上一轮目录里)。
	if !contains(receipt.Moved, PrincipalsFileName) || contains(receipt.Moved, ControlDBFileName) {
		t.Fatalf("rerun moved = %v, want the remaining members only", receipt.Moved)
	}

	// 幂等重跑(W2):零改名,直接收口,如实注记。
	again, err := Reset(ctx, ResetOptions{DataDir: env.dir, Anchor: anchorAbsent, Confirm: true})
	if err != nil {
		t.Fatalf("idempotent rerun: %v", err)
	}
	if len(again.Moved) != 0 {
		t.Fatalf("idempotent rerun moved %v, want nothing", again.Moved)
	}
	if len(again.Notes) == 0 {
		t.Fatal("idempotent rerun must carry an honest nothing-to-do note")
	}
	if !again.BootstrapRequired {
		t.Fatal("idempotent rerun must still state that new admin credentials are required")
	}
}

// contains 是测试侧的切片包含判断。
func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// ---- 拒绝后零变更的 SQL 级自证(会话实体原样) ----

func TestResetRefusalKeepsSeededSession(t *testing.T) {
	env := newResetEnv(t)
	// 确认了但没带锚(SCHEMA_INVALID)后,种入的 ACTIVE 会话行原样在库。
	if _, err := Reset(context.Background(), ResetOptions{DataDir: env.dir, Confirm: true}); !errsIs(err, errs.CodeSchemaInvalid) {
		t.Fatalf("no-anchor err = %v, want SCHEMA_INVALID", err)
	}
	if got := countActiveSessionsFile(t, env.livePath(ControlDBFileName)); got != 1 {
		t.Fatalf("seeded ACTIVE session must survive refusals, got %d", got)
	}
	if _, err := os.Lstat(env.livePath(PrincipalsFileName)); err != nil {
		t.Fatalf("principals.json must survive refusals: %v", err)
	}
}
