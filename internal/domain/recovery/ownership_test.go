package recovery

// ownership_test.go — 恢复面落盘产物属主对齐的钉测(naslo-wyb:recovery
// 域全程零 chown,root 操作员形状下恢复点以 root:root 0600 落活路径,
// upgrade-rollback 后 nasd(naslo)重启 EACCES;VM 证据 upgrade-vertical
// UPG4 db_owner_after_rollback=root:root 0600)。
//
// 真实 fs + 真实 sqlite,不用 mock 自证。属主错位 fixture 的两轴:
//
//   - gid 轴(本机可跑,红测本体):非 root 进程 chgrp 到自己的辅组
//     是真实的属主改动——「恢复点属主≠数据目录属主」的错位世界由此
//     确定性铸出,回滚晋升后断言活路径属主被对齐。uid 轴同一条代码
//     路径(chown uid+gid 一次落),非 root 无法铸 uid 错位。
//   - uid 轴(root 形状):TestRootOperatorShapeAlignsPromotedDatabase,
//     仅 root 进程跑(VN/CI root 环境),把数据目录 chown 给服务身份
//     再以 root 操作员执行升级/回滚,断言晋升产物属主=服务身份——
//     VM UPG4 的域级等价物。本机非 root 如实 skip。
//
// 「开库失败」机制钉测(TestMisownedDatabaseFailsOpenAsServiceDoes):
// 真 sqlite 文件、真权限位、真 open 失败——错误文本必须与 VM 日志同文
// (sqlite code 14,unable to open database file),证明属主/权限错位
// 与「服务打不开库」之间的因果是本进程内可观察的事实,不是转述。

import (
	"context"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// ---- 属主事实提取(测试探针;生产侧 ownerOfPath 的读半边同一形状) ----

func uidGIDOf(t *testing.T, path string) (int, int) {
	t.Helper()
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat %s: no POSIX owner facts", path)
	}
	return int(sys.Uid), int(sys.Gid)
}

func assertOwnedByDataDir(t *testing.T, dataDir, path string) {
	t.Helper()
	_, wantGID := uidGIDOf(t, dataDir)
	wantUID, _ := uidGIDOf(t, dataDir)
	gotUID, gotGID := uidGIDOf(t, path)
	if gotUID != wantUID || gotGID != wantGID {
		t.Fatalf("%s owner = %d:%d, want the data directory owner %d:%d",
			path, gotUID, gotGID, wantUID, wantGID)
	}
}

// foreignGID 返回进程所属、又不是主组的一个辅组 gid(铸真实属主错位
// 用的轴);单组环境如实 skip。
func foreignGID(t *testing.T) int {
	t.Helper()
	primary := syscall.Getgid()
	groups, err := syscall.Getgroups()
	if err != nil {
		t.Fatalf("getgroups: %v", err)
	}
	for _, g := range groups {
		if g != primary {
			return g
		}
	}
	t.Skip("no supplementary group available to forge a real ownership mismatch")
	return -1
}

// misalignGroup 把 path 的组属主改到辅组并写后必观察(错位世界必须
// 确实在场,后继断言才是证据)。
func misalignGroup(t *testing.T, path string) int {
	t.Helper()
	gid := foreignGID(t)
	if err := os.Chown(path, -1, gid); err != nil {
		t.Fatalf("chgrp %s to %d: %v", path, gid, err)
	}
	if _, got := uidGIDOf(t, path); got != gid {
		t.Fatalf("forge check: %s gid = %d, want %d (mismatched world must be in place)", path, got, gid)
	}
	return gid
}

// assertServiceOpenable 以「服务身份=数据目录属主」的形状真开库读回
// nas_meta(对齐验收的可观察半边:开不开得开,不是断言字面)。
func assertServiceOpenable(t *testing.T, dataDir string) {
	t.Helper()
	q, err := sqlite.OpenReadOnlyFile(dbPath(dataDir))
	if err != nil {
		t.Fatalf("the service-shaped opener cannot open the live database: %v", err)
	}
	defer func() { _ = q.Close() }()
	var singleton int
	if err := q.QueryRowContext(context.Background(),
		"SELECT count(*) FROM nas_meta WHERE singleton = 1").Scan(&singleton); err != nil || singleton != 1 {
		t.Fatalf("live database does not read back as a control database (n=%d err=%v)", singleton, err)
	}
}

// ---- 红测本体:属主错位的恢复点,回滚晋升必须治愈(naslo-wyb) --------

// VM UPG4 的域级等价物(非 root 可跑的 gid 轴):升级提交后把恢复点的
// 属主错位到「非数据目录属主」,迁移分道后回滚——晋升把恢复点落活路径,
// 活库属主必须被对齐回数据目录属主,服务形状的开库必须成功。
// 修复前:回滚零 chown,错位属主原样落活路径 → 断言红。
func TestMisownedRestorePointHealedByUpgradeRollback(t *testing.T) {
	env := newUpgradeEnv(t)
	ctx := context.Background()
	receipt, err := ApplyUpgrade(ctx, env.upgradeOpts((&healthRecorder{}).check))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	// 铸错位世界:恢复点属主≠数据目录属主(root 操作员形状下这是
	// 创建即发生的事实;gid 轴是本机可复现的同构错位)。
	misalignGroup(t, receipt.RestorePointPath)

	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
	if _, err := RollbackUpgrade(ctx, UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	// 晋升后的活路径:属主=数据目录属主,服务形状开库读回迁移前世界。
	assertOwnedByDataDir(t, env.dataDir, env.liveDB())
	st, err := os.Lstat(env.liveDB())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("live db mode after rollback = %04o, want 0600", st.Mode().Perm())
	}
	schema, inc, obs := observeDBWorld(context.Background(), env.dataDir)
	if obs != nil || schema != env.schema || inc != env.incarnation {
		t.Fatalf("rolled-back world = schema %d inc %q (obs %v), want the pre-upgrade world", schema, inc, obs)
	}
	assertServiceOpenable(t, env.dataDir)
}

// 平文件回滚的同一缺陷面:替库后把 .pre-restore 产物属主错位,回滚晋升
// 必须治愈(rollback.go 的晋升路径与 upgrade.go 同票同治)。
func TestMisownedRollbackArtifactHealedByFlatRollback(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()
	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	misalignGroup(t, env.rollbackArtifactPath())

	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true}); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	assertOwnedByDataDir(t, env.dir, env.liveDBPath())
	if got := peekIncarnation(t, env.liveDBPath()); got != env.incarnation {
		t.Fatalf("incarnation after rollback = %q, want old world %q", got, env.incarnation)
	}
	assertServiceOpenable(t, env.dir)
}

// ---- 常驻钉测:恢复面落盘产物属主全对齐(两形状共用的 uid+gid 断言) ----

// 全落盘点对齐:升级创建的恢复面(recovery/、upgrade-*/、恢复点)、
// 替库晋升的活库、回滚晋升的活库,属主一律=数据目录属主。
func TestRecoveryProductsOwnershipAlignedToDataDir(t *testing.T) {
	ctx := context.Background()

	// 升级腿:恢复面创建点(含 root 操作员形状下 root 落盘的世界)。
	env := newUpgradeEnv(t)
	receipt, err := ApplyUpgrade(ctx, env.upgradeOpts((&healthRecorder{}).check))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOwnedByDataDir(t, env.dataDir, filepath.Join(env.dataDir, RecoveryDirName))
	assertOwnedByDataDir(t, env.dataDir, filepath.Dir(receipt.RestorePointPath))
	assertOwnedByDataDir(t, env.dataDir, receipt.RestorePointPath)

	// 显式回滚腿:晋升产物落活路径的属主。
	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
	if _, err := RollbackUpgrade(ctx, UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	assertOwnedByDataDir(t, env.dataDir, env.liveDB())

	// 替库腿:候选晋升后的活库属主。
	renv := newRestoreEnv(t)
	if _, err := RestoreOffline(ctx, confirmOpts(renv)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	assertOwnedByDataDir(t, renv.dir, renv.liveDBPath())
}

// commit marker 对齐:中断 restore 世界留下的 marker,后继操作员/服务
// 侧要读得开(marker 与宿主目录同属对齐面)。
func TestCommitMarkerOwnershipAlignedToDataDir(t *testing.T) {
	dir := t.TempDir()
	db := testutil.OpenControlCloneAt(t, filepath.Join(dir, ControlDBFileName))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeCommitMarker(dir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: strings.Repeat("0", 64),
		SnapshotBytes:  1,
		CreatedAt:      "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatalf("write commit marker: %v", err)
	}
	assertOwnedByDataDir(t, dir, filepath.Join(dir, RecoveryDirName))
	assertOwnedByDataDir(t, dir, markerPath(dir))
}

// ---- root 形状(uid 轴;root 环境才跑,本机如实 skip) -------------------

// VM UPG4 的 uid 轴等价物:数据目录属主是服务身份(nobody 形状替演
// naslo),root 操作员执行升级/回滚——恢复点创建即 root 属主,晋升后
// 活库必须对齐回服务身份。修复前:创建与晋升全程零 chown,活库=root
// 属主,nasd(naslo)重启 EACCES(UPG4 逐字缺陷)。
func TestRootOperatorShapeAlignsPromotedDatabase(t *testing.T) {
	if syscall.Geteuid() != 0 {
		t.Skip("root-shape pin (uid axis) requires a root test process; covered on VM/root CI (UPG4) — non-root local runs exercise the same code path via the gid axis")
	}
	svc, err := user.Lookup("nobody")
	if err != nil {
		t.Fatalf("lookup service-uid fixture user: %v", err)
	}
	svcUID, err := strconv.Atoi(svc.Uid)
	if err != nil {
		t.Fatalf("service uid: %v", err)
	}
	svcGID, err := strconv.Atoi(svc.Gid)
	if err != nil {
		t.Fatalf("service gid: %v", err)
	}

	env := newUpgradeEnv(t)
	// 服务身份的数据目录:整树 chown(真 fs fixture 的世界形状)。
	for _, p := range []string{env.dataDir, env.liveDB()} {
		if err := os.Chown(p, svcUID, svcGID); err != nil {
			t.Fatalf("chown %s to the service identity: %v", p, err)
		}
	}

	ctx := context.Background()
	receipt, err := ApplyUpgrade(ctx, env.upgradeOpts((&healthRecorder{}).check))
	if err != nil {
		t.Fatalf("apply as root operator: %v", err)
	}
	// 创建点:恢复点必须以服务身份落盘(root 进程的手笔不得留在属主里)。
	assertOwnedByDataDir(t, env.dataDir, filepath.Join(env.dataDir, RecoveryDirName))
	assertOwnedByDataDir(t, env.dataDir, receipt.RestorePointPath)

	migrateLikeNewRelease(t, env.liveDB(), "upgrade_probe")
	if _, err := RollbackUpgrade(ctx, UpgradeRollbackOptions{
		Root: env.root, DataDir: env.dataDir, Confirm: true,
	}); err != nil {
		t.Fatalf("rollback as root operator: %v", err)
	}
	// UPG4 的断言:晋升后的活库属主=数据目录属主(服务身份)。
	assertOwnedByDataDir(t, env.dataDir, env.liveDB())
}

// ---- 「开库失败」机制钉测(真 fs、真 sqlite、真 EACCES) ----------------

// VM 日志逐字机制(sqlite ping write pool unable to open database
// file(14)):当库文件对进程不可开时,sqlite open 必须以同一失败表面
// 拒绝。两个形状在各自进程身份下真铸同一 open(2) EACCES:
//
//   - 非 root(本机):权限位同构——0600→0000 对任何非特权进程都不可开,
//     与属主错位同走 open(2) 的 EACCES 表面。
//   - root(VM/root CI):UPG4 缺陷世界原样铸出——数据目录交给服务身份
//     (nobody 替演 naslo),活库保持操作员 root:root 0600,进程 setuid
//     投影到服务身份后开库。root 直开永远成功(CAP_DAC_OVERRIDE,EACCES
//     机制物理不可复现,VM 2026-10-07 轮逐字红:ownership_test.go
//     「opened successfully; the EACCES mechanism is not reproduced」),
//     投影是 root 环境唯一能真复现服务世界的方式:CAP_DAC_OVERRIDE 不随
//     投影走,nobody 对 root:root 0600 无任何权限位,open(2) 真 EACCES。
//
// 对照臂:世界修复(权限/属主对齐)后同一进程身份、同一 opener 必须开
// 得开——失败归因于权限/属主形状,不是文件或驱动坏了。
func TestMisownedDatabaseFailsOpenAsServiceDoes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mechanism.db")
	db := testutil.OpenControlCloneAt(t, path)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	var openErr error
	if syscall.Geteuid() == 0 {
		openErr = misownedOpenUnderProjectedService(t, dir, path)
	} else {
		openErr = misownedOpenUnderPermissionBits(t, path)
	}
	if openErr == nil {
		t.Fatal("an unopenable-to-the-service database opened successfully; the EACCES mechanism is not reproduced")
	}
	if !strings.Contains(openErr.Error(), "unable to open database file") {
		t.Fatalf("open failure %q does not carry the sqlite code-14 surface (VM verbatim: unable to open database file(14))", openErr)
	}
}

// misownedOpenUnderPermissionBits 非 root 形状:权限位同构铸「不可开」
// 世界,对照臂在权限恢复(0600)后同一 opener 必须成功。
func misownedOpenUnderPermissionBits(t *testing.T, path string) error {
	t.Helper()
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("chmod 0000: %v", err)
	}
	_, openErr := sqlite.OpenReadOnlyFile(path)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod 0600: %v", err)
	}
	if q, err := sqlite.OpenReadOnlyFile(path); err != nil {
		t.Fatalf("control arm: aligned database must open: %v", err)
	} else {
		_ = q.Close()
	}
	return openErr
}

// misownedOpenUnderProjectedService root 形状:UPG4 缺陷世界原样铸出。
// 无服务 fixture 用户(或其 uid 退化成 0,投影造不出服务世界)时如实
// skip——不伪造、不静默降级。
func misownedOpenUnderProjectedService(t *testing.T, dir, path string) error {
	t.Helper()
	svc, err := user.Lookup("nobody")
	if err != nil {
		t.Skipf("lookup service-uid fixture user: %v", err)
	}
	svcUID, svcGID := mustAtoi(t, svc.Uid), mustAtoi(t, svc.Gid)
	if svcUID == 0 {
		t.Skipf("service-uid fixture user resolves to uid 0; the service identity cannot be projected")
	}

	// UPG4 缺陷世界:数据目录=服务身份(naslo 形状,0700),活库=操作员
	// root:root 0600。临时链的根只加穿越位(0711),不放大权限面——
	// 服务能走到数据目录门口,但进不去别家。
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod 0600: %v", err)
	}
	if err := os.Chmod(filepath.Dir(dir), 0o711); err != nil {
		t.Fatalf("chmod temp root 0711: %v", err)
	}
	if err := os.Chown(dir, svcUID, svcGID); err != nil {
		t.Fatalf("chown data dir to the service identity: %v", err)
	}
	// 投影守卫:任何中途失败退出都必须回到 root 有效身份——测试进程绝不
	// 能以服务身份继续跑;还原失败 panic 报警(fail loud,不静默)。
	t.Cleanup(func() {
		if syscall.Geteuid() != 0 {
			if err := syscall.Seteuid(0); err != nil {
				panic("recovery: cleanup cannot restore effective uid 0: " + err.Error())
			}
		}
	})

	// 红半边:服务身份开属主错位的活库 → open(2) 真 EACCES。
	openErr := asProjectedService(t, svcUID, func() error {
		q, err := sqlite.OpenReadOnlyFile(path)
		if err == nil {
			_ = q.Close()
		}
		return err
	})

	// 对照臂(UPG4 闭合半边 db_owner_after_rollback=naslo:naslo 0600):
	// 属主对齐服务身份后,同一身份同一 opener 必须开得开——失败归因于
	// 属主形状,不是文件或驱动坏了。
	if err := os.Chown(path, svcUID, svcGID); err != nil {
		t.Fatalf("chown db to the service identity: %v", err)
	}
	if err := asProjectedService(t, svcUID, func() error {
		q, err := sqlite.OpenReadOnlyFile(path)
		if err != nil {
			return err
		}
		return q.Close()
	}); err != nil {
		t.Fatalf("control arm: service-owned database must open under the projected service uid: %v", err)
	}
	return openErr
}

// asProjectedService 把进程有效身份整体切到服务 uid 执行 op 后立即还原
// (syscall.Seteuid 作用于本进程全部线程;还原失败 panic——进程不能以
// 服务身份继续)。
func asProjectedService(t *testing.T, svcUID int, op func() error) error {
	t.Helper()
	if err := syscall.Seteuid(svcUID); err != nil {
		t.Fatalf("project process to service uid %d: %v", svcUID, err)
	}
	err := op()
	if rerr := syscall.Seteuid(0); rerr != nil {
		panic("recovery: cannot restore effective uid 0 after service projection: " + rerr.Error())
	}
	return err
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi %q: %v", s, err)
	}
	return n
}
