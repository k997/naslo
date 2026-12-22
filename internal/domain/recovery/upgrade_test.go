package recovery

// upgrade_test.go — 自升级的域级钉测(naslo-so9.2 验收:升级中断三窗口/
// 回滚可用/迁移失败恢复路径)。真实 fs + 真实 sqlite(基线克隆)+ 真
// ed25519 密钥真签名,不用 mock 自证:
//
//   - 包验证:真密钥构建 → 真验证往返;篡改一个字节(哈希门)/篡改
//     manifest(签名门)/换钥匙/换符号链接,全 typed 拒绝;
//   - 三窗口(reality 方法学,restore_test 同源):中间态用生产原语
//     确定性复现,重跑 ApplyUpgrade 必须幂等修复;
//   - 回滚可用且独立:删掉新 release 目录后回滚照样成功;迁移失败
//     (模拟新版本迁移过的库)由恢复点放回逐字节原样;
//   - 拒绝零变更:每条拒绝腿断言 root+dataDir 整树 digest 不变;
//   - 三态:恢复点证据门不过=typed 拒绝(不动库);换库后观察不过=
//     OPERATION_UNCERTAIN,重跑绝不折算伪成功。

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// upgradeEnv 是升级钉测的完整布景:A/B 根(v1 在位、current 指针)+
// 数据目录(真控制库,停净姿态)+ 真密钥 + v2 离线包(schema 比活库
// 新一档=迁移预期)。
type upgradeEnv struct {
	root        string // A/B 根
	dataDir     string
	pkg         string // v2 包目录
	pubPath     string
	privPath    string
	anchor      string // v2 manifest digest(决策锚)
	facts       UpgradeFacts
	dbDigest    string // 迁移前活库主文件 sha256(恢复点保真的对照锚)
	incarnation string
	schema      int64
}

func newUpgradeEnv(t *testing.T) *upgradeEnv {
	t.Helper()
	env := &upgradeEnv{
		root:    t.TempDir(),
		dataDir: t.TempDir(),
	}
	env.pubPath = filepath.Join(t.TempDir(), "release.pub")
	env.privPath = filepath.Join(t.TempDir(), "release.key")
	if _, err := GenerateUpgradeKeyPair(env.privPath, env.pubPath); err != nil {
		t.Fatalf("keygen: %v", err)
	}

	// v1 在位(三程序脚本形;域面从不执行它们——执行是 CLI health 腿),
	// current 指针经生产 switchPointer 布出。
	for _, name := range UpgradePayloadNames {
		writeFile(t, filepath.Join(env.root, "releases", "v1", name),
			[]byte("#!/bin/sh\necho "+name+" v1\n"), 0o755)
	}
	if err := switchPointer(UpgradeLayout{Root: env.root}, "v1"); err != nil {
		t.Fatalf("lay out v1 pointer: %v", err)
	}

	// 活控制库:基线克隆(链尾 schema),干净关闭(离线前提;fixture 与
	// 真实世界同一姿态,digest 是纯主文件的稳定事实)。
	db := testutil.OpenControlCloneAt(t, filepath.Join(env.dataDir, ControlDBFileName))
	if err := db.Close(); err != nil {
		t.Fatalf("close live db: %v", err)
	}
	var err error
	env.dbDigest, _, err = sha256File(filepath.Join(env.dataDir, ControlDBFileName))
	if err != nil {
		t.Fatalf("digest live db: %v", err)
	}
	schema, inc, obs := observeDBWorld(context.Background(), env.dataDir)
	if obs != nil {
		t.Fatalf("observe live world: %v", obs)
	}
	env.schema, env.incarnation = schema, inc

	// v2 离线包:真密钥签名,schema 比活库新一档(迁移预期)。
	env.pkg = filepath.Join(t.TempDir(), "pkg-v2")
	env.facts, err = BuildUpgradePackage(env.pkg, BuildUpgradeOptions{
		Version:       "v2",
		SchemaVersion: env.schema + 1,
		CreatedAt:     "2026-10-06T00:00:00Z",
		Bin: map[string]string{
			"contentd":     env.script(t, "v2", "contentd"),
			"nas-manager":  env.script(t, "v2", "nas-manager"),
			"nas-helper":   env.script(t, "v2", "nas-helper"),
			"nas-recovery": env.script(t, "v2", "nas-recovery"),
		},
		KeyPath: env.privPath,
	})
	if err != nil {
		t.Fatalf("build v2 package: %v", err)
	}
	env.anchor = env.facts.ManifestDigest
	return env
}

// script 造一个版本内容的脚本形 payload(唯一性:同版本同内容,跨版本
// 不同——切换的可观察性)。
func (e *upgradeEnv) script(t *testing.T, version, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), version+"-"+name)
	writeFile(t, p, []byte("#!/bin/sh\necho "+name+" "+version+"\n"), 0o755)
	return p
}

func (e *upgradeEnv) liveDB() string        { return filepath.Join(e.dataDir, ControlDBFileName) }
func (e *upgradeEnv) layout() UpgradeLayout { return UpgradeLayout{Root: e.root} }

// upgradeOpts 是 env 的确认态选项(health 由各测试给)。
func (e *upgradeEnv) upgradeOpts(health func(context.Context) error) UpgradeOptions {
	return UpgradeOptions{
		Root:       e.root,
		DataDir:    e.dataDir,
		PkgDir:     e.pkg,
		PubKeyPath: e.pubPath,
		Anchor:     e.anchor,
		Confirm:    true,
		Health:     health,
	}
}

// healthRecorder 是 health 端口的记录替身:计数+可编程结局。
type healthRecorder struct {
	calls int
	fail  error
}

func (h *healthRecorder) check(context.Context) error {
	h.calls++
	if h.fail != nil {
		return h.fail
	}
	return nil
}

// craftMarkerWorld 用生产原语把升级布到「marker 已写」的确定中间态
// (W2;加 doSwitch=W3)。这是生产序列本身,不是合成废料——重跑收敛
// 走的是真实路径。
func craftMarkerWorld(t *testing.T, e *upgradeEnv, doSwitch bool) *UpgradeMarker {
	t.Helper()
	ctx := context.Background()
	layout := e.layout()
	facts, err := VerifyUpgradePackage(e.pkg, e.pubPath)
	if err != nil {
		t.Fatalf("verify pkg for craft: %v", err)
	}
	status, err := gateLiveDBForUpgrade(ctx, e.dataDir, 0)
	if err != nil {
		t.Fatalf("gate live db for craft: %v", err)
	}
	rp, err := takeRestorePoint(ctx, e.dataDir, status)
	if err != nil {
		t.Fatalf("take restore point for craft: %v", err)
	}
	if err := stageReleaseDir(layout, facts, e.pkg); err != nil {
		t.Fatalf("stage release for craft: %v", err)
	}
	previous, err := currentRelease(layout)
	if err != nil {
		t.Fatalf("read pointer for craft: %v", err)
	}
	m := UpgradeMarker{
		SchemaVersion:         upgradeMarkerSchemaVersion,
		Phase:                 upgradePhaseSwitched,
		TargetVersion:         facts.Version,
		PreviousVersion:       previous,
		ManifestDigest:        facts.ManifestDigest,
		RestorePointPath:      rp.Path,
		RestorePointDigest:    rp.Digest,
		RestorePointBytes:     rp.Bytes,
		PreUpgradeSchema:      status.SchemaVersion,
		PreUpgradeIncarnation: status.Incarnation,
		CreatedAt:             jsonx.FormatTime(time.Now()),
	}
	if err := writeUpgradeMarker(e.root, m); err != nil {
		t.Fatalf("write marker for craft: %v", err)
	}
	if doSwitch {
		if err := switchPointer(layout, facts.Version); err != nil {
			t.Fatalf("switch pointer for craft: %v", err)
		}
	}
	return &m
}

// migrateLikeNewRelease 模拟新版本首启的 schema 迁移:开活库造一张新表
// 并把 nas_meta 的版本抬一档(迁移世界=旧版本不可读的世界)。probe 是
// 表名(序列迁移各自一张,同名重入=SQLITE_ERROR 不是迁移语义)。
func migrateLikeNewRelease(t *testing.T, path, probe string) {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open live db for migration: %v", err)
	}
	if _, err := raw.Exec("CREATE TABLE " + probe + "(x)"); err != nil {
		t.Fatalf("migration create: %v", err)
	}
	if _, err := raw.Exec(`UPDATE nas_meta SET schema_version = schema_version + 1 WHERE singleton = 1`); err != nil {
		t.Fatalf("migration bump: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close after migration: %v", err)
	}
}

// assertUnchanged 断言两棵树在拒绝前后逐字节一致(拒绝零变更)。
func assertUnchanged(t *testing.T, beforeRoot, beforeData, root, dataDir string) {
	t.Helper()
	if after := treeDigest(t, root); after != beforeRoot {
		t.Fatal("release root changed under a refusal")
	}
	if after := treeDigest(t, dataDir); after != beforeData {
		t.Fatal("data directory changed under a refusal")
	}
}

// ---- 包:构建/验证(真密钥真签名) ---------------------------------------

func TestUpgradeKeygenBuildVerifyRoundTrip(t *testing.T) {
	env := newUpgradeEnv(t)

	// keygen 幂等拒绝:已存在即拒绝,永不静默覆盖。
	if _, err := GenerateUpgradeKeyPair(env.privPath, env.pubPath); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("keygen overwrite = %v, want ALREADY_EXISTS", err)
	}

	// 构建 → 验证往返:事实逐项一致,digest 即决策锚。
	facts, err := VerifyUpgradePackage(env.pkg, env.pubPath)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if facts.Version != "v2" || facts.SchemaVersion != env.schema+1 {
		t.Fatalf("facts = %+v", facts)
	}
	if facts.ManifestDigest != env.facts.ManifestDigest {
		t.Fatal("verify digest differs from build digest")
	}
	if len(facts.Files) != len(UpgradePayloadNames) {
		t.Fatalf("files = %d, want %d", len(facts.Files), len(UpgradePayloadNames))
	}
	// manifest 字节确定(CreatedAt 固定):两次构建同一 digest。
	pkg2 := filepath.Join(t.TempDir(), "pkg-again")
	again, err := BuildUpgradePackage(pkg2, BuildUpgradeOptions{
		Version:       "v2",
		SchemaVersion: env.schema + 1,
		CreatedAt:     "2026-10-06T00:00:00Z",
		Bin: map[string]string{
			"contentd":     env.script(t, "v2", "contentd"),
			"nas-manager":  env.script(t, "v2", "nas-manager"),
			"nas-helper":   env.script(t, "v2", "nas-helper"),
			"nas-recovery": env.script(t, "v2", "nas-recovery"),
		},
		KeyPath: env.privPath,
	})
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if again.ManifestDigest != env.facts.ManifestDigest {
		t.Fatal("manifest bytes are not deterministic for identical inputs")
	}

	// 拒绝腿:坏版本名 / 缺程序 / 负 schema / 缺钥匙。
	if _, err := BuildUpgradePackage(t.TempDir(), BuildUpgradeOptions{
		Version: "../evil", SchemaVersion: 1, KeyPath: env.privPath,
		Bin: map[string]string{"contentd": env.script(t, "x", "contentd")},
	}); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("evil version = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
	if _, err := BuildUpgradePackage(t.TempDir(), BuildUpgradeOptions{
		Version: "v2", SchemaVersion: 1, KeyPath: env.privPath,
		Bin: map[string]string{"contentd": env.script(t, "x", "contentd")},
	}); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("incomplete payload = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
	if _, err := BuildUpgradePackage(t.TempDir(), BuildUpgradeOptions{
		Version: "v2", SchemaVersion: -1, KeyPath: env.privPath,
		Bin: map[string]string{"contentd": env.script(t, "x", "contentd")},
	}); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("negative schema = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
	if _, err := BuildUpgradePackage(t.TempDir(), BuildUpgradeOptions{
		Version: "v2", SchemaVersion: 1, KeyPath: filepath.Join(t.TempDir(), "absent.key"),
		Bin: map[string]string{"contentd": env.script(t, "x", "contentd")},
	}); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("absent key = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
}

func TestUpgradePackageVerificationRefuses(t *testing.T) {
	env := newUpgradeEnv(t)
	tamper := func(t *testing.T, path string) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		b[len(b)/2] ^= 0xFF
		writeFile(t, path, b, 0o600)
	}

	// 哈希门:payload 翻一个字节(同长)→ typed 拒绝。
	pkg := filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	tamper(t, filepath.Join(pkg, "contentd"))
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("tampered payload = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// 签名门:manifest 翻一个字节 → 签名不过。
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	tamper(t, filepath.Join(pkg, upgradeManifestName))
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("tampered manifest = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// 换钥匙:另一对密钥的公钥 → 签名不过(来源不可证)。
	otherPub := filepath.Join(t.TempDir(), "other.pub")
	otherPriv := filepath.Join(t.TempDir(), "other.key")
	if _, err := GenerateUpgradeKeyPair(otherPriv, otherPub); err != nil {
		t.Fatalf("other keygen: %v", err)
	}
	if _, err := VerifyUpgradePackage(env.pkg, otherPub); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("wrong pubkey = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// 签名缺席/截断。
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	if err := os.Remove(filepath.Join(pkg, upgradeSignatureName)); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("missing sig = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	writeFile(t, filepath.Join(pkg, upgradeSignatureName), []byte("short"), 0o644)
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("truncated sig = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// symlink payload:签名名指向包外是逃逸通道,Lstat 拒绝。
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside-contentd")
	writeFile(t, outside, []byte("evil"), 0o755)
	if err := os.Remove(filepath.Join(pkg, "contentd")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(pkg, "contentd")); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("symlink payload = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// 严格解码:未知字段拒绝(形状漂移不进包)。
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(pkg, upgradeManifestName))
	if err != nil {
		t.Fatal(err)
	}
	poisoned := strings.Replace(string(raw), `{"format"`, `{"extra":1,"format"`, 1)
	writeFile(t, filepath.Join(pkg, upgradeManifestName), []byte(poisoned), 0o644)
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("unknown manifest field = %v, want UPGRADE_PACKAGE_INVALID", err)
	}

	// 版本词形:真密钥签的恶意版本名照样拒绝(词形门先于信任)。
	priv, err := loadHexKeyFile(env.privPath, ed25519.PrivateKeySize)
	if err != nil {
		t.Fatal(err)
	}
	evilBytes, err := jsonx.CanonicalJSON(PackageManifest{
		Format: UpgradeFormat, FormatVersion: UpgradeFormatVersion,
		Version: "../evil", SchemaVersion: 1, CreatedAt: "2026-10-06T00:00:00Z",
		Files: env.facts.Files,
	})
	if err != nil {
		t.Fatal(err)
	}
	pkg = filepath.Join(t.TempDir(), "pkg")
	if err := copyTree(env.pkg, pkg); err != nil {
		t.Fatalf("copy pkg: %v", err)
	}
	writeFile(t, filepath.Join(pkg, upgradeManifestName), evilBytes, 0o644)
	writeFile(t, filepath.Join(pkg, upgradeSignatureName),
		ed25519.Sign(ed25519.PrivateKey(priv), evilBytes), 0o644)
	if _, err := VerifyUpgradePackage(pkg, env.pubPath); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("signed evil version = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
}

// copyTree 递归拷目录(测试铸造臂)。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o755)
	})
}

// ---- 预览与拒绝(零变更) -------------------------------------------------

func TestUpgradePreviewFactsAndZeroWrite(t *testing.T) {
	env := newUpgradeEnv(t)
	beforeRoot := treeDigest(t, env.root)
	beforeData := treeDigest(t, env.dataDir)

	p, err := PreviewUpgrade(context.Background(), env.root, env.dataDir, env.pkg, env.pubPath)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)

	if p.Anchor != env.anchor || p.SchemaGate != "upgrade-migrates" {
		t.Fatalf("preview = %+v", p)
	}
	if p.Layout.PointerClass != "current" || p.Layout.PointerVersion != "v1" {
		t.Fatalf("layout = %+v", p.Layout)
	}
	if p.ControlDB.Class != DBClassCurrent || p.ControlDB.SchemaVersion != env.schema {
		t.Fatalf("controlDb = %+v", p.ControlDB)
	}
	if p.SideFilesPresent || p.RestoreMarkerPresent || p.UpgradeMarkerPresent || p.AlreadyCurrent {
		t.Fatalf("preview flags = %+v", p)
	}

	// 未采纳布局(空根)如实进预览事实,不是预览错误。
	p2, err := PreviewUpgrade(context.Background(), t.TempDir(), env.dataDir, env.pkg, env.pubPath)
	if err != nil {
		t.Fatalf("preview on bare root: %v", err)
	}
	if p2.Layout.PointerClass != "absent" || len(p2.Warnings) == 0 {
		t.Fatalf("bare-root preview = %+v", p2)
	}
}

func TestUpgradeRefusalsLeaveWorldUntouched(t *testing.T) {
	env := newUpgradeEnv(t)
	ok := func(context.Context) error { return nil }

	leg := func(name string, opts UpgradeOptions, wantCode errs.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			beforeRoot := treeDigest(t, env.root)
			beforeData := treeDigest(t, env.dataDir)
			_, err := ApplyUpgrade(context.Background(), opts)
			if !errs.Is(err, wantCode) {
				t.Fatalf("err = %v, want %s", err, wantCode)
			}
			assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
		})
	}

	noConfirm := env.upgradeOpts(ok)
	noConfirm.Confirm = false
	leg("no-confirm", noConfirm, errs.CodePreconditionRequired)

	noAnchor := env.upgradeOpts(ok)
	noAnchor.Anchor = ""
	leg("no-anchor", noAnchor, errs.CodeSchemaInvalid)

	badAnchor := env.upgradeOpts(ok)
	badAnchor.Anchor = strings.Repeat("ab", 32)
	leg("wrong-anchor", badAnchor, errs.CodeVersionConflict)

	noHealth := env.upgradeOpts(nil)
	leg("no-health", noHealth, errs.CodeInternal)

	// 降级包:schema 比活库旧一档(自洽签名包;执行闸拒绝数据降级)。
	downPkg := filepath.Join(t.TempDir(), "pkg-down")
	if _, err := BuildUpgradePackage(downPkg, BuildUpgradeOptions{
		Version: "v2", SchemaVersion: env.schema - 1,
		CreatedAt: "2026-10-06T00:00:00Z",
		Bin: map[string]string{
			"contentd":     env.script(t, "v2", "contentd"),
			"nas-manager":  env.script(t, "v2", "nas-manager"),
			"nas-helper":   env.script(t, "v2", "nas-helper"),
			"nas-recovery": env.script(t, "v2", "nas-recovery"),
		},
		KeyPath: env.privPath,
	}); err != nil {
		t.Fatalf("build downgrade pkg: %v", err)
	}
	downDigest, _, err := sha256File(filepath.Join(downPkg, upgradeManifestName))
	if err != nil {
		t.Fatal(err)
	}
	down := env.upgradeOpts(ok)
	down.PkgDir, down.Anchor = downPkg, downDigest
	leg("downgrade-schema", down, errs.CodeUnsupported)

	// side file 在场(业务进程未停净):恢复点不可证。铸一枚真实的 wal
	// (rw 连接写入;写落在 wal,主文件不动),连接在 apply 拒绝期间
	// 保持打开——假字节会被驱动当无效 wal 收掉,不是证据。
	walEnv := newUpgradeEnv(t)
	raw, err := sql.Open("sqlite", walEnv.liveDB())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE unclean_shutdown_probe(x)`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(walEnv.liveDB() + "-wal"); err != nil {
		t.Fatalf("seed check: no -wal while the writer is open: %v", err)
	}
	_, refErr := ApplyUpgrade(context.Background(), walEnv.upgradeOpts(ok))
	// 主文件 digest 在 raw.Close() 之前取:拒绝必须没碰主文件;close 是
	// 我们自己的干净收尾(检查点进主文件),不属拒绝的世界。
	d, dderr := func() (string, error) { v, _, e := sha256File(walEnv.liveDB()); return v, e }()
	raw.Close()
	if !errs.Is(refErr, sqlite.CodeRecoveryRequired) {
		t.Fatalf("side-file leg = %v, want RECOVERY_REQUIRED", refErr)
	}
	if dderr != nil || d != walEnv.dbDigest {
		t.Fatalf("side-file refusal changed the main database file (err %v)", dderr)
	}

	// 中断的 restore 先解决(commit marker 与升级的恢复点语义冲突)。
	rmEnv := newUpgradeEnv(t)
	if err := writeCommitMarker(rmEnv.dataDir, CommitMarker{
		SchemaVersion: markerSchemaVersion, SnapshotDigest: strings.Repeat("0", 64),
		SnapshotBytes: 1, CreatedAt: "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	leg("restore-marker", rmEnv.upgradeOpts(ok), sqlite.CodeRecoveryRequired)

	// 布局未采纳(空根,无指针)。
	bare := newUpgradeEnv(t)
	bareOpts := bare.upgradeOpts(ok)
	bareOpts.Root = t.TempDir()
	leg("layout-absent", bareOpts, errs.CodeNotFound)

	// 缺程序的签名包(异源自洽):apply 的发布完整性门拒绝。
	partial := newUpgradeEnv(t)
	ppkg := filepath.Join(t.TempDir(), "pkg-partial")
	priv, err := loadHexKeyFile(partial.privPath, ed25519.PrivateKeySize)
	if err != nil {
		t.Fatal(err)
	}
	manifest := PackageManifest{
		Format: UpgradeFormat, FormatVersion: UpgradeFormatVersion,
		Version: "v2", SchemaVersion: partial.schema + 1, CreatedAt: "2026-10-06T00:00:00Z",
		Files: []PackageFile{{Name: "contentd", SHA256: strings.Repeat("a", 64), Size: 3}},
	}
	// nasd 的真实哈希(真文件真哈希,不是编的):
	if err := os.MkdirAll(ppkg, 0o755); err != nil {
		t.Fatal(err)
	}
	nasd := partial.script(t, "v2", "nasd")
	digest, size, err := sha256File(nasd)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Files[0].SHA256, manifest.Files[0].Size = digest, size
	mb, err := jsonx.CanonicalJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(ppkg, upgradeManifestName), mb, 0o644)
	writeFile(t, filepath.Join(ppkg, upgradeSignatureName), ed25519.Sign(ed25519.PrivateKey(priv), mb), 0o644)
	if err := copyFileSync(nasd, filepath.Join(ppkg, "contentd"), 0o755); err != nil {
		t.Fatal(err)
	}
	popts := partial.upgradeOpts(ok)
	pdigest, _, err := sha256File(filepath.Join(ppkg, upgradeManifestName))
	if err != nil {
		t.Fatal(err)
	}
	popts.PkgDir, popts.Anchor = ppkg, pdigest
	leg("partial-payload", popts, CodeUpgradePackageInvalid)
}

// ---- 成功面、写后必观察、幂等重跑 ---------------------------------------

func TestUpgradeAppliesSwitchesAndObserves(t *testing.T) {
	env := newUpgradeEnv(t)
	health := &healthRecorder{}
	receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !receipt.Switched || !receipt.HealthChecked || receipt.RolledBack || receipt.AlreadyCurrent {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.TargetVersion != "v2" || receipt.PreviousVersion != "v1" {
		t.Fatalf("receipt versions = %+v", receipt)
	}
	// 写后必观察:指针真读回 v2;marker 已消费。
	if v, err := currentRelease(env.layout()); err != nil || v != "v2" {
		t.Fatalf("pointer after apply = %q (%v), want v2", v, err)
	}
	if m, err := loadUpgradeMarker(env.root); err != nil || m == nil || m.Phase != upgradePhaseCommitted {
		t.Fatalf("marker after apply = %+v (%v), want phase=committed", m, err)
	}
	// release 内容=验证过的包成员(逐文件字节对照)。
	for _, f := range env.facts.Files {
		want := mustRead(t, filepath.Join(env.pkg, f.Name))
		got := mustRead(t, filepath.Join(env.layout().releaseDir("v2"), f.Name))
		if string(want) != string(got) {
			t.Fatalf("staged %s differs from the package member", f.Name)
		}
	}
	// v1 完整保留(回滚的实体);活库未被升级触碰。
	if b := mustRead(t, filepath.Join(env.layout().releaseDir("v1"), "contentd")); !strings.Contains(string(b), "v1") {
		t.Fatal("previous release was disturbed")
	}
	digest, _, err := sha256File(env.liveDB())
	if err != nil || digest != env.dbDigest {
		t.Fatalf("live db changed under a pure switch (err %v)", err)
	}
	// 恢复点在盘且自证是迁移前世界(新版本首启迁移失败时的退路)。
	if _, err := os.Stat(receipt.RestorePointPath); err != nil {
		t.Fatalf("restore point missing: %v", err)
	}
	schema, inc, obs := observeDBWorldFile(t, receipt.RestorePointPath)
	if obs != nil || schema != env.schema || inc != env.incarnation {
		t.Fatalf("restore point does not read back as the pre-upgrade world (schema %d inc %q obs %v)", schema, inc, obs)
	}
	if health.calls != 1 {
		t.Fatalf("health calls = %d, want 1", health.calls)
	}

	// 幂等重跑:已提交世界,零写入。
	beforeRoot := treeDigest(t, env.root)
	beforeData := treeDigest(t, env.dataDir)
	again, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
	if err != nil || !again.AlreadyCurrent {
		t.Fatalf("rerun = %+v (%v), want AlreadyCurrent", again, err)
	}
	assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
	if health.calls != 1 {
		t.Fatalf("rerun must not re-run health, calls = %d", health.calls)
	}
}

// observeDBWorldFile 对任一库文件做只读观察(测试探针)。
func observeDBWorldFile(t *testing.T, path string) (int64, string, error) {
	t.Helper()
	return observeDBWorldAt(context.Background(), path)
}

// ---- health 失败自动回滚 ------------------------------------------------

func TestUpgradeHealthFailureAutoRollsBack(t *testing.T) {
	env := newUpgradeEnv(t)
	health := &healthRecorder{fail: errors.New("healthz: 503")}
	receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
	if !errs.Is(err, CodeUpgradeFailed) {
		t.Fatalf("err = %v, want UPGRADE_FAILED", err)
	}
	if !receipt.RolledBack || receipt.HealthChecked {
		t.Fatalf("receipt = %+v", receipt)
	}
	// 世界已放回:v1 在位、marker 消费、库逐字节原样、v2 目录留存(可指认)。
	if v, err := currentRelease(env.layout()); err != nil || v != "v1" {
		t.Fatalf("pointer after rollback = %q (%v), want v1", v, err)
	}
	if m, _ := loadUpgradeMarker(env.root); m != nil {
		t.Fatalf("marker after auto-rollback = %+v, want consumed", m)
	}
	digest, _, err := sha256File(env.liveDB())
	if err != nil || digest != env.dbDigest {
		t.Fatalf("live db changed by a failed upgrade (err %v)", err)
	}
	if _, err := os.Stat(env.layout().releaseDir("v2")); err != nil {
		t.Fatalf("failed release dir should remain for forensics: %v", err)
	}
	if health.calls != 1 {
		t.Fatalf("health calls = %d, want 1", health.calls)
	}
}

// ---- 迁移失败恢复路径(显式回滚;回滚独立于新版本可用性) ------------------

func TestRollbackAfterMigrationRestoresPreUpgradeWorld(t *testing.T) {
	env := newUpgradeEnv(t)
	if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts((&healthRecorder{}).check)); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// 新版本首启迁移(升级命令结束后发生的世界变化)。
	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
	schema, _, obs := observeDBWorld(context.Background(), env.dataDir)
	if obs != nil || schema != env.schema+1 {
		t.Fatalf("seed check: live schema = %d (obs %v), want %d", schema, obs, env.schema+1)
	}

	// 回滚独立于新版本可用性:把新 release 目录整个毁掉再回滚。
	if err := os.RemoveAll(env.layout().releaseDir("v2")); err != nil {
		t.Fatal(err)
	}

	receipt, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if receipt.RestoredVersion != "v1" || receipt.AbortedBeforeSwitch {
		t.Fatalf("receipt = %+v", receipt)
	}
	// 库放回迁移前世界:逐字节(恢复点=迁移前的活库拷贝)。
	digest, _, err := sha256File(env.liveDB())
	if err != nil || digest != env.dbDigest {
		t.Fatalf("live db after rollback = %x (err %v), want the pre-upgrade bytes", digest, err)
	}
	if receipt.SchemaVersion != env.schema || receipt.DBIncarnation != env.incarnation {
		t.Fatalf("receipt world = %+v", receipt)
	}
	// 换下的迁移世界可指认;marker 消费;指针回 v1。
	if _, err := os.Stat(env.liveDB() + upgradeDiscardSuffix); err != nil {
		t.Fatalf("discard artifact missing: %v", err)
	}
	if m, _ := loadUpgradeMarker(env.root); m != nil {
		t.Fatal("marker survived a completed rollback")
	}
	if v, _ := currentRelease(env.layout()); v != "v1" {
		t.Fatalf("pointer after rollback = %q, want v1", v)
	}
	// 幂等:marker 已消费,再滚=如实无事可滚。
	if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("rerun rollback = %v, want NOT_FOUND", err)
	}
}

// 序列升级:committed 锚让位给新的一轮(同版本换包=409;新版本=取代,
// 新恢复点取自可能已被迁移过的世界;回滚 v3 放回 v2+migrated)。
func TestUpgradeSupersedesCommittedMarker(t *testing.T) {
	env := newUpgradeEnv(t)
	if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts((&healthRecorder{}).check)); err != nil {
		t.Fatalf("apply v2: %v", err)
	}
	// v2 首启迁移(世界前进)。
	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")

	// 同版本换包:typed 409(不悄悄重装)。
	tampered := filepath.Join(t.TempDir(), "pkg-v2b")
	if _, err := BuildUpgradePackage(tampered, BuildUpgradeOptions{
		Version: "v2", SchemaVersion: env.schema + 2,
		CreatedAt: "2026-10-06T00:00:00Z",
		Bin: map[string]string{
			"contentd":     env.script(t, "v2b", "contentd"),
			"nas-manager":  env.script(t, "v2b", "nas-manager"),
			"nas-helper":   env.script(t, "v2b", "nas-helper"),
			"nas-recovery": env.script(t, "v2b", "nas-recovery"),
		},
		KeyPath: env.privPath,
	}); err != nil {
		t.Fatal(err)
	}
	tamperedDigest, _, err := sha256File(filepath.Join(tampered, upgradeManifestName))
	if err != nil {
		t.Fatal(err)
	}
	opts := env.upgradeOpts((&healthRecorder{}).check)
	opts.PkgDir, opts.Anchor = tampered, tamperedDigest
	beforeRoot := treeDigest(t, env.root)
	if _, err := ApplyUpgrade(context.Background(), opts); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("same-version re-package = %v, want 409", err)
	}
	if after := treeDigest(t, env.root); after != beforeRoot {
		t.Fatal("root changed under a same-version re-package refusal")
	}

	// v3 取代 v2:committed 锚不拦后继升级;新恢复点=v2 迁移后的世界。
	v3 := filepath.Join(t.TempDir(), "pkg-v3")
	if _, err := BuildUpgradePackage(v3, BuildUpgradeOptions{
		Version: "v3", SchemaVersion: env.schema + 2,
		CreatedAt: "2026-10-06T00:00:00Z",
		Bin: map[string]string{
			"contentd":     env.script(t, "v3", "contentd"),
			"nas-manager":  env.script(t, "v3", "nas-manager"),
			"nas-helper":   env.script(t, "v3", "nas-helper"),
			"nas-recovery": env.script(t, "v3", "nas-recovery"),
		},
		KeyPath: env.privPath,
	}); err != nil {
		t.Fatal(err)
	}
	v3Digest, _, err := sha256File(filepath.Join(v3, upgradeManifestName))
	if err != nil {
		t.Fatal(err)
	}
	opts = env.upgradeOpts((&healthRecorder{}).check)
	opts.PkgDir, opts.Anchor = v3, v3Digest
	receipt, err := ApplyUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("apply v3: %v", err)
	}
	if receipt.PreviousVersion != "v2" || receipt.TargetVersion != "v3" || !receipt.Switched {
		t.Fatalf("v3 receipt = %+v", receipt)
	}
	if v, _ := currentRelease(env.layout()); v != "v3" {
		t.Fatalf("pointer = %q, want v3", v)
	}
	// v3 的回滚放回 v2 的提交世界(迁移过的 schema),不是 v1。
	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe_v3")
	rb, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	})
	if err != nil {
		t.Fatalf("rollback v3: %v", err)
	}
	if rb.RestoredVersion != "v2" || rb.SchemaVersion != env.schema+1 {
		t.Fatalf("v3 rollback = %+v, want v2 @ schema v%d", rb, env.schema+1)
	}
	if v, _ := currentRelease(env.layout()); v != "v2" {
		t.Fatalf("pointer after v3 rollback = %q, want v2", v)
	}
}

// ---- 三窗口(reality 方法学:中间态用生产原语复现,重跑幂等收敛) ---------

// W1:下载后/staging 中断(release 目录残缺+自产 tmp 残渣,无 marker)。
func TestUpgradeWindow1PartialStagingRecovers(t *testing.T) {
	env := newUpgradeEnv(t)
	// 残缺世界:v2 目录里只有一份坏 contentd 与本面 tmp 残渣。
	bad := filepath.Join(env.layout().releaseDir("v2"), "contentd")
	writeFile(t, bad, []byte("truncated-garbage"), 0o755)
	writeFile(t, filepath.Join(env.layout().releaseDir("v2"), ".contentd.tmp-777"), []byte("debris"), 0o644)

	health := &healthRecorder{}
	receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
	if err != nil {
		t.Fatalf("apply after W1: %v", err)
	}
	if !receipt.Switched || receipt.RecoveredInterrupted {
		t.Fatalf("receipt = %+v", receipt)
	}
	// 残渣清掉,成员补齐到验证过的包内容。
	if _, err := os.Stat(filepath.Join(env.layout().releaseDir("v2"), ".contentd.tmp-777")); !os.IsNotExist(err) {
		t.Fatal("staging debris survived")
	}
	for _, f := range env.facts.Files {
		want := mustRead(t, filepath.Join(env.pkg, f.Name))
		if got := mustRead(t, filepath.Join(env.layout().releaseDir("v2"), f.Name)); string(want) != string(got) {
			t.Fatalf("staged %s was not repaired from the package", f.Name)
		}
	}
	if v, _ := currentRelease(env.layout()); v != "v2" {
		t.Fatalf("pointer after W1 recovery = %q", v)
	}

	// 外来内容腿:版本目录里的非本面文件=篡改信号,typed 拒绝,零变更。
	env2 := newUpgradeEnv(t)
	writeFile(t, filepath.Join(env2.layout().releaseDir("v2"), "README"), []byte("foreign"), 0o644)
	beforeRoot := treeDigest(t, env2.root)
	beforeData := treeDigest(t, env2.dataDir)
	if _, err := ApplyUpgrade(context.Background(), env2.upgradeOpts(health.check)); !errs.Is(err, CodeUpgradePackageInvalid) {
		t.Fatalf("foreign content = %v, want UPGRADE_PACKAGE_INVALID", err)
	}
	assertUnchanged(t, beforeRoot, beforeData, env2.root, env2.dataDir)
}

// W2:切换中(marker 已写、rename 未做)。重跑补齐;分世界:库未变=复用
// 恢复点;库变(schema 未变)=重取恢复点;schema 变=typed 拒绝。
func TestUpgradeWindow2MarkerBeforeRenameRecovers(t *testing.T) {
	t.Run("reuse-restore-point", func(t *testing.T) {
		env := newUpgradeEnv(t)
		m := craftMarkerWorld(t, env, false)
		if v, _ := currentRelease(env.layout()); v != "v1" {
			t.Fatalf("craft check: pointer = %q, want v1", v)
		}
		health := &healthRecorder{}
		receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
		if err != nil {
			t.Fatalf("apply after W2: %v", err)
		}
		if !receipt.RecoveredInterrupted || !receipt.Switched {
			t.Fatalf("receipt = %+v", receipt)
		}
		if receipt.RestorePointDigest != m.RestorePointDigest {
			t.Fatal("restore point was re-taken although the database never changed")
		}
		if v, _ := currentRelease(env.layout()); v != "v2" {
			t.Fatalf("pointer after W2 recovery = %q", v)
		}
		mm, _ := loadUpgradeMarker(env.root)
		if mm == nil || mm.Phase != upgradePhaseCommitted {
			t.Fatalf("marker after W2 recovery = %+v, want phase=committed", mm)
		}
	})

	t.Run("re-take-restore-point", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, false)
		// 预升级窗口内的合法库写入(schema 未变):重取恢复点才对。
		raw, err := sql.Open("sqlite", env.liveDB())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`CREATE TABLE pre_switch_probe(x)`); err != nil {
			t.Fatal(err)
		}
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		health := &healthRecorder{}
		if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check)); err != nil {
			t.Fatalf("apply after W2 with changed db: %v", err)
		}
		// 回滚的对照锚=重取后的恢复点(预升级真相的最后一份)。
		if err := os.Remove(env.liveDB() + upgradeDiscardSuffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
		if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
			Root: env.root, DataDir: env.dataDir, Confirm: true,
		}); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		schema, _, obs := observeDBWorld(context.Background(), env.dataDir)
		if obs != nil || schema != env.schema {
			t.Fatalf("restored schema = %d (obs %v), want the pre-upgrade %d", schema, obs, env.schema)
		}
		// probe 表在场=回滚放回的是重取的那份(含预升级写入),不是旧
		// marker 里的第一份恢复点。
		q := openReadOnly(t, env.liveDB())
		defer func() { _ = q.Close() }()
		var tables int
		if err := q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM sqlite_master WHERE type='table' AND name='pre_switch_probe'").Scan(&tables); err != nil {
			t.Fatal(err)
		}
		if tables != 1 {
			t.Fatal("rollback restored the first restore point, not the re-taken pre-upgrade truth")
		}
	})

	t.Run("changed-schema-refuses", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, false)
		// 新版本曾被手动拉起迁移过库:恢复点语义不可自证,拒绝。
		migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
		beforeRoot := treeDigest(t, env.root)
		beforeData := treeDigest(t, env.dataDir)
		if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts((&healthRecorder{}).check)); !errs.Is(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("W2 with migrated db = %v, want RECOVERY_REQUIRED", err)
		}
		assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
	})
}

// W3:health check 前(rename 已做、marker 在场)。重跑补 health/提交;
// health 失败腿走自动回滚。
func TestUpgradeWindow3SwitchedBeforeHealthRecovers(t *testing.T) {
	t.Run("health-ok-commits", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, true)
		health := &healthRecorder{}
		receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
		if err != nil {
			t.Fatalf("apply after W3: %v", err)
		}
		if !receipt.RecoveredInterrupted || receipt.Switched {
			// Switched=false:本轮没有再次 rename(指针已是目标),如实。
			t.Fatalf("receipt = %+v", receipt)
		}
		if v, _ := currentRelease(env.layout()); v != "v2" {
			t.Fatalf("pointer after W3 recovery = %q", v)
		}
		if m, _ := loadUpgradeMarker(env.root); m == nil || m.Phase != upgradePhaseCommitted {
			t.Fatalf("marker after W3 recovery = %+v, want phase=committed", m)
		}
	})
	t.Run("health-fails-rolls-back", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, true)
		health := &healthRecorder{fail: errors.New("probe down")}
		receipt, err := ApplyUpgrade(context.Background(), env.upgradeOpts(health.check))
		if !errs.Is(err, CodeUpgradeFailed) || !receipt.RolledBack {
			t.Fatalf("err=%v receipt=%+v, want UPGRADE_FAILED+RolledBack", err, receipt)
		}
		if v, _ := currentRelease(env.layout()); v != "v1" {
			t.Fatalf("pointer after W3 rollback = %q", v)
		}
		if m, _ := loadUpgradeMarker(env.root); m != nil {
			t.Fatal("marker survived the W3 auto-rollback")
		}
		digest, _, err := sha256File(env.liveDB())
		if err != nil || digest != env.dbDigest {
			t.Fatalf("live db changed (err %v)", err)
		}
	})
}

// 指针不明禁止自动二选一:marker 在场、指针在第三种状态 → typed 拒绝。
func TestUpgradeAmbiguousPointerRefuses(t *testing.T) {
	env := newUpgradeEnv(t)
	craftMarkerWorld(t, env, false)
	// 第三态:手工布 v3 并把指针拧过去。
	for _, name := range UpgradePayloadNames {
		writeFile(t, filepath.Join(env.root, "releases", "v3", name), []byte("v3"), 0o755)
	}
	if err := switchPointer(env.layout(), "v3"); err != nil {
		t.Fatal(err)
	}
	beforeRoot := treeDigest(t, env.root)
	beforeData := treeDigest(t, env.dataDir)
	if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts((&healthRecorder{}).check)); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("apply ambiguous = %v, want RECOVERY_REQUIRED", err)
	}
	if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("rollback ambiguous = %v, want RECOVERY_REQUIRED", err)
	}
	assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
}

// ---- 回滚的证据门与三态(UNCERTAIN 不折算) -------------------------------

// 恢复点证据门:在盘字节对不上 marker 的账=typed 拒绝,活库原样。
func TestRollbackRestorePointDigestGate(t *testing.T) {
	env := newUpgradeEnv(t)
	m := craftMarkerWorld(t, env, true)
	// 迁移先行:活库与恢复点分道,回滚才需要动用恢复点(否则活库已是
	// 恢复点世界,回滚只动指针,损坏的恢复点无关本案)。
	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")

	// 恢复点损坏(同长篡改):digest 对不上账。
	b, err := os.ReadFile(m.RestorePointPath)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 0xFF
	writeFile(t, m.RestorePointPath, b, 0o600)

	beforeRoot := treeDigest(t, env.root)
	beforeData := treeDigest(t, env.dataDir)
	if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("rollback with corrupted restore point = %v, want RECOVERY_REQUIRED", err)
	}
	assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
	if m2, _ := loadUpgradeMarker(env.root); m2 == nil {
		t.Fatal("marker must survive a refused rollback")
	}
}

// UNCERTAIN 腿:恢复点换成了同长垃圾且 marker 账目一致(伪造)——换库
// 已发生而观察不过=UNCERTAIN;重跑绝不折算伪成功,marker 留场直到人裁。
func TestRollbackUncertainNeverFoldsToSuccess(t *testing.T) {
	env := newUpgradeEnv(t)
	m := craftMarkerWorld(t, env, true)

	// 同长垃圾 + 按垃圾重写 marker 的账(digest 门被账本放行)。
	garbage := []byte(strings.Repeat("\xA5", int(m.RestorePointBytes)))
	writeFile(t, m.RestorePointPath, garbage, 0o600)
	gd, _, err := sha256File(m.RestorePointPath)
	if err != nil {
		t.Fatal(err)
	}
	m.RestorePointDigest = gd
	if err := writeUpgradeMarker(env.root, *m); err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		_, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
			Root: env.root, DataDir: env.dataDir, Confirm: true,
		})
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("attempt %d = %v, want OPERATION_UNCERTAIN", attempt, err)
		}
		if mm, _ := loadUpgradeMarker(env.root); mm == nil {
			t.Fatalf("attempt %d consumed the marker on an unproven world", attempt)
		}
	}
}

// 弃置前的升级放弃:指针仍在 previous、库与恢复点一致 → 收口消费
// marker;库与恢复点分歧 → 拒绝(不盲改不盲弃)。
func TestRollbackAbortBeforeSwitch(t *testing.T) {
	t.Run("converges", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, false)
		receipt, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
			Root: env.root, DataDir: env.dataDir, Confirm: true,
		})
		if err != nil || !receipt.AbortedBeforeSwitch {
			t.Fatalf("receipt=%+v err=%v", receipt, err)
		}
		if m, _ := loadUpgradeMarker(env.root); m != nil {
			t.Fatal("marker survived the abort")
		}
		if v, _ := currentRelease(env.layout()); v != "v1" {
			t.Fatalf("pointer moved during an abort: %q", v)
		}
		digest, _, err := sha256File(env.liveDB())
		if err != nil || digest != env.dbDigest {
			t.Fatalf("abort rewrote the database (err %v)", err)
		}
	})
	t.Run("divergence-refuses", func(t *testing.T) {
		env := newUpgradeEnv(t)
		craftMarkerWorld(t, env, false)
		// 升级没切、库却被写过一个不同的世界:分歧不可折算。
		raw, err := sql.Open("sqlite", env.liveDB())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`CREATE TABLE divergence_probe(x)`); err != nil {
			t.Fatal(err)
		}
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		beforeRoot := treeDigest(t, env.root)
		beforeData := treeDigest(t, env.dataDir)
		if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
			Root: env.root, DataDir: env.dataDir, Confirm: true,
		}); !errs.Is(err, sqlite.CodeRecoveryRequired) {
			t.Fatalf("divergent abort = %v, want RECOVERY_REQUIRED", err)
		}
		assertUnchanged(t, beforeRoot, beforeData, env.root, env.dataDir)
	})
}

// 回滚对恢复点旁只读打开残渣的防御清理(promote 前清 stale side file,
// promoteCandidate 同款):残渣在场不阻碍回滚。
func TestRollbackSurvivesRestorePointSidecar(t *testing.T) {
	env := newUpgradeEnv(t)
	m := craftMarkerWorld(t, env, true)
	writeFile(t, m.RestorePointPath+"-wal", []byte("stale"), 0o600)
	writeFile(t, m.RestorePointPath+"-shm", []byte("stale"), 0o600)
	if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); err != nil {
		t.Fatalf("rollback with stale restore-point sidecars: %v", err)
	}
	digest, _, err := sha256File(env.liveDB())
	if err != nil || digest != env.dbDigest {
		t.Fatalf("live db after rollback = %x (err %v)", digest, err)
	}
}

// marker 形状漂移=typed 拒绝(marker 面的未知与库面的未知同权)。
func TestUpgradeMarkerFormatRefusal(t *testing.T) {
	env := newUpgradeEnv(t)
	writeFile(t, upgradeMarkerPath(env.root), []byte("{not json"), 0o600)
	beforeRoot := treeDigest(t, env.root)
	if _, err := ApplyUpgrade(context.Background(), env.upgradeOpts((&healthRecorder{}).check)); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("apply with corrupt marker = %v, want RECOVERY_REQUIRED", err)
	}
	if after := treeDigest(t, env.root); after != beforeRoot {
		t.Fatal("root changed under a corrupt-marker refusal")
	}
	if _, err := RollbackUpgrade(context.Background(), UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("rollback with corrupt marker = %v, want RECOVERY_REQUIRED", err)
	}
}

// ---- 小工具 -------------------------------------------------------------

// observeDBWorldAt 对任一库文件做只读观察(测试探针;observeDBWorld 的
// 任意路径版)。
func observeDBWorldAt(ctx context.Context, path string) (int64, string, error) {
	tq, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = tq.Close() }()
	var schema int64
	var incarnation string
	if err := tq.QueryRowContext(ctx,
		"SELECT schema_version, db_incarnation FROM nas_meta WHERE singleton = 1",
	).Scan(&schema, &incarnation); err != nil {
		return 0, "", err
	}
	if v, err := integrityViolations(ctx, tq); err != nil {
		return 0, "", err
	} else if len(v) > 0 {
		return 0, "", fmt.Errorf("integrity_check: %s", configarchive.BoundedLines(v))
	}
	return schema, incarnation, nil
}

// openReadOnly 打开一个库文件的只读连接(测试探针)。
func openReadOnly(t *testing.T, path string) *sql.DB {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		t.Fatalf("open %s read-only: %v", path, err)
	}
	return q
}
