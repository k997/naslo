package recovery

// restore_test.go — 离线替库的崩溃窗口钉测(naslo-so9.1 验收:reality
// 三崩溃窗口测试移植;docs/audit/nexora/reports/recovery.md §2 reality_
// test.go 方法学 + §5.9 残留 WAL 教训)。中间态用直接文件操作确定性
// 复现,重跑 RestoreOffline 必须幂等修复;每个中间态断言"重跑前不猜、
// 重跑后无半态"。

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func confirmOpts(e *restoreEnv) RestoreOptions {
	return RestoreOptions{
		DataDir:      e.dir,
		ArchivePath:  e.archive,
		IdentityPath: "unused-by-fake-vault",
		Anchor:       e.facts.ManifestDigest,
		Confirm:      true,
		Vault:        fakeVault{},
	}
}

// liveIncarnationOpen 重开活库读化身(重启半边:替库后的持久事实)。
func liveIncarnationOpen(t *testing.T, path string) string {
	t.Helper()
	return peekIncarnation(t, path)
}

// TestRestoreSwapsLibraryAndKillsSessions 钉成功面:确认+锚齐备的
// restore 整库替换(化身变为归档世界的化身)、候选库 ACTIVE 会话晋升前
// 撤销(§13:恢复不复活旧登录)、回执如实盘点活库旧会话、marker 消费、
// 回滚产物保留、恢复后库完整。
func TestRestoreSwapsLibraryAndKillsSessions(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 种豆钉(晋升前):活库与归档候选各带一枚 ACTIVE 会话行——恢复要
	// 堵的正是这两处(旧世界随库消亡;候选自带行晋升前撤销)。读回 0
	// 只有建立在「种豆确实在场」上才是证据。
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 1 {
		t.Fatalf("pre-restore live db ACTIVE sessions = %d, want 1 (seed check)", got)
	}
	workDir := t.TempDir()
	if _, err := VerifyArchive(ctx, fakeVault{}, env.archive, "unused", workDir); err != nil {
		t.Fatalf("verify archive (candidate probe): %v", err)
	}
	if got := countActiveSessionsFile(t, filepath.Join(workDir, snapshotMemberName)); got != 1 {
		t.Fatalf("archive candidate ACTIVE sessions = %d, want 1 (seed check)", got)
	}

	receipt, err := RestoreOffline(ctx, confirmOpts(env))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if receipt.DBIncarnation == env.incarnation {
		t.Fatal("live incarnation unchanged after restore; the library was not replaced")
	}
	if receipt.DBIncarnation != env.facts.Manifest.DBIncarnation {
		t.Fatalf("receipt incarnation = %q, want the archive's %q",
			receipt.DBIncarnation, env.facts.Manifest.DBIncarnation)
	}
	if got := liveIncarnationOpen(t, env.liveDBPath()); got != env.facts.Manifest.DBIncarnation {
		t.Fatalf("live incarnation after restore = %q, want %q", got, env.facts.Manifest.DBIncarnation)
	}
	// 会话全灭(写后必观察,直接 SQL 读回):恢复出的世界 ACTIVE=0;
	// 候选自带的那枚行还在但已 REVOKED——晋升前撤销,不是连行删除。
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 0 {
		t.Fatalf("restored world still carries %d ACTIVE session(s); old logins must not resurrect", got)
	}
	if got := countSessionsFile(t, env.liveDBPath(), "REVOKED"); got != 1 {
		t.Fatalf("restored world REVOKED sessions = %d, want 1 (snapshot row revoked, not deleted)", got)
	}
	// 旧推送目标不复活(§13:候选自带的 push_devices 行晋升前整体退役,
	// 设备按 §11.3 正常重新登记;修前该行原样晋升,旧 token 立即恢复
	// 接收推送,含管理告警)。
	if got := countPushDevicesFile(t, env.liveDBPath()); got != 0 {
		t.Fatalf("restored world still carries %d push device(s); old push targets must not resurrect", got)
	}
	// 回执如实:替库前活库可证明的 ACTIVE 会话数(本轮作废的旧登录数)。
	if receipt.SessionsRevoked != 1 {
		t.Fatalf("receipt.SessionsRevoked = %d, want 1", receipt.SessionsRevoked)
	}
	// 回执如实:晋升前退役的候选库推送目标数(被阻止复活的直接事实)。
	if receipt.PushTargetsRetired != 1 {
		t.Fatalf("receipt.PushTargetsRetired = %d, want 1", receipt.PushTargetsRetired)
	}
	// 回滚产物保留;marker 消费。
	if _, err := os.Stat(env.rollbackArtifactPath()); err != nil {
		t.Fatalf("rollback artifact missing: %v", err)
	}
	if m, err := LoadCommitMarker(env.dir); err != nil || m != nil {
		t.Fatalf("marker after successful restore = %+v (%v), want consumed", m, err)
	}
	if receipt.RollbackArtifact != env.rollbackArtifactPath() {
		t.Fatalf("receipt artifact path = %q, want %q", receipt.RollbackArtifact, env.rollbackArtifactPath())
	}
}

// TestRestoreCrashBeforeReplaceRecovers 是崩溃窗口 W0(marker 已写、
// replace 未开始):重跑必须完整完成替库,恰好一次,无重复产物。
func TestRestoreCrashBeforeReplaceRecovers(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 复现 W0:只写 marker,其余不动(marker 的 digest 取自归档事实,
	// 即本次 restore 将提升的候选)。
	if err := writeCommitMarker(env.dir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: env.facts.Manifest.SnapshotDigest,
		SnapshotBytes:  env.facts.Manifest.SnapshotBytes,
		CreatedAt:      "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatalf("stage W0 marker: %v", err)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); !os.IsNotExist(err) {
		t.Fatalf("rollback artifact exists in W0 (stat err %v)", err)
	}

	receipt, err := RestoreOffline(ctx, confirmOpts(env))
	if err != nil {
		t.Fatalf("re-driven restore after W0: %v", err)
	}
	if got := liveIncarnationOpen(t, env.liveDBPath()); got != env.facts.Manifest.DBIncarnation {
		t.Fatalf("incarnation after W0 recovery = %q, want %q", got, env.facts.Manifest.DBIncarnation)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); err != nil {
		t.Fatalf("rollback artifact missing after W0 recovery: %v", err)
	}
	if m, err := LoadCommitMarker(env.dir); err != nil || m != nil {
		t.Fatalf("marker after W0 recovery = %+v (%v), want consumed", m, err)
	}
	if !receipt.MarkerConsumed {
		t.Error("receipt.MarkerConsumed = false, want true")
	}
	// W0 重跑时活库在置换前还在场:回执如实盘点到那枚种入的旧会话。
	if receipt.SessionsRevoked != 1 {
		t.Fatalf("receipt.SessionsRevoked = %d, want 1 (live db present before the swap)", receipt.SessionsRevoked)
	}
}

// TestRestoreCrashMidSwapCompletes 是崩溃窗口 W1(活库主文件已改名到
// 回滚产物、候选未提升):重跑必须完成中断的替库并留下完整新世界。
func TestRestoreCrashMidSwapCompletes(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 复现 W1:验证归档得候选(真读面),写 marker,把活库主文件改名进
	// 回滚产物(连同 side file),然后死。
	workDir := filepath.Join(env.dir, RecoveryDirName, "restore-fixture")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatalf("mkdir workdir: %v", err)
	}
	snapshot, err := VerifyArchive(ctx, fakeVault{}, env.archive, "unused", workDir)
	if err != nil {
		t.Fatalf("verify archive: %v", err)
	}
	if err := writeCommitMarker(env.dir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: snapshot.SnapshotDigest,
		SnapshotBytes:  snapshot.SnapshotBytes,
		CreatedAt:      "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatalf("stage W1 marker: %v", err)
	}
	live := env.liveDBPath()
	if err := os.Rename(live, live+rollbackArtifactSuffix); err != nil {
		t.Fatalf("simulate mid-swap crash: %v", err)
	}

	// W1 重跑:恢复路径必须从回滚产物在场、活库缺席的状态完成替库。
	receipt, err := RestoreOffline(ctx, confirmOpts(env))
	if err != nil {
		t.Fatalf("re-driven restore after W1: %v", err)
	}
	if !receipt.RecoveredInterrupted {
		t.Error("receipt.RecoveredInterrupted = false, want true (W1 resume)")
	}
	if got := liveIncarnationOpen(t, live); got != env.facts.Manifest.DBIncarnation {
		t.Fatalf("incarnation after W1 recovery = %q, want %q", got, env.facts.Manifest.DBIncarnation)
	}
	if m, err := LoadCommitMarker(env.dir); err != nil || m != nil {
		t.Fatalf("marker after W1 recovery = %+v (%v), want consumed", m, err)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); err != nil {
		t.Fatalf("rollback artifact missing after W1 recovery: %v", err)
	}
	// W1 下活库主文件已在产物里、活路径缺席:可证明的会话数=0(缺席
	// 如实记 0,不虚报;候选自带的行由晋升前撤销堵住)。
	if receipt.SessionsRevoked != 0 {
		t.Fatalf("receipt.SessionsRevoked = %d, want 0 (live db absent in W1)", receipt.SessionsRevoked)
	}
}

// TestRestoreAmbiguousMarkerRefuses 是崩溃窗口 W3(marker 在场、活库
// 既非候选、回滚产物又在场——marker 不明禁止自动二选一):typed 拒绝
// 且零改动。
func TestRestoreAmbiguousMarkerRefuses(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if err := writeCommitMarker(env.dir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: strings.Repeat("ab", 32), // 与任何真实候选都不符
		SnapshotBytes:  1234,
		CreatedAt:      "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatalf("stage ambiguous marker: %v", err)
	}
	// 复现 W3:回滚产物在场(上次替库动过产物),活库却是既非候选的
	// 第三种状态(这里=老世界)。
	artifact := env.rollbackArtifactPath()
	if err := copyFile(env.liveDBPath(), artifact); err != nil {
		t.Fatalf("stage artifact: %v", err)
	}

	_, err := RestoreOffline(ctx, confirmOpts(env))
	if !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("ambiguous marker = %v, want RECOVERY_REQUIRED", err)
	}
	// 零改动断言:活库未动、marker 未被消费。
	if got, _, sErr := sha256File(env.liveDBPath()); sErr != nil || got != env.oldDigest {
		t.Fatalf("live db changed under refusal (digest %q, err %v)", got, sErr)
	}
	if m, err := LoadCommitMarker(env.dir); err != nil || m == nil {
		t.Fatalf("marker must survive the refusal, got %+v (%v)", m, err)
	}
}

// copyFile 整文件复制(测试布景用)。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// TestRestoreWithoutConfirmRefusesFailClosed 钉确认门与锚门:无确认
// typed 拒绝且零改动;确认但锚不符(换包)typed 冲突且零改动。
func TestRestoreWithoutConfirmRefusesFailClosed(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	opts := confirmOpts(env)
	opts.Confirm = false
	if _, err := RestoreOffline(ctx, opts); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("no-confirm = %v, want PRECONDITION_REQUIRED", err)
	}
	opts = confirmOpts(env)
	opts.Anchor = strings.Repeat("cd", 32)
	if _, err := RestoreOffline(ctx, opts); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("wrong anchor = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	opts = confirmOpts(env)
	opts.Anchor = ""
	if _, err := RestoreOffline(ctx, opts); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty anchor = %v, want SCHEMA_INVALID", err)
	}
	// 零改动:库(含库内会话行)、产物、marker 全部原样。
	if got, _, err := sha256File(env.liveDBPath()); err != nil || got != env.oldDigest {
		t.Fatalf("live db changed under refusals (digest %q, err %v)", got, err)
	}
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 1 {
		t.Fatalf("seeded ACTIVE session must survive refusals, got %d", got)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); !os.IsNotExist(err) {
		t.Fatalf("rollback artifact created under refusals (stat err %v)", err)
	}
	if m, err := LoadCommitMarker(env.dir); err != nil || m != nil {
		t.Fatalf("marker must be absent after refusals, got %+v (%v)", m, err)
	}
}

// TestRestoreKillsSessionsOnlyAfterGates 钉次序纪律:归档验证不过(坏
// 包)时数据目录一个字节未动——验证先于任何变更;库内的 ACTIVE 会话行
// 也原样(会话变更只发生在晋升前的撤销里)。
func TestRestoreKillsSessionsOnlyAfterGates(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 坏包:白名单外的第三成员。
	badArchive := filepath.Join(t.TempDir(), "bad.age")
	craftArchive(t, badArchive, map[string][]byte{
		"manifest.json": []byte(env.facts.ManifestDigest[:32]), // 内容无关紧要,结构先违规
		"snapshot.db":   []byte("not a database"),
		"extra.txt":     []byte("smuggled"),
	})
	opts := confirmOpts(env)
	opts.ArchivePath = badArchive
	if _, err := RestoreOffline(ctx, opts); !errs.Is(err, CodeRecoveryArchiveInvalid) {
		t.Fatalf("smuggled member = %v, want RECOVERY_ARCHIVE_INVALID", err)
	}
	if got, _, err := sha256File(env.liveDBPath()); err != nil || got != env.oldDigest {
		t.Fatalf("live db changed under a failed gate (digest %q, err %v)", got, err)
	}
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 1 {
		t.Fatalf("seeded ACTIVE session must survive a failed gate, got %d", got)
	}
}

// TestRestoreRejectsNilVault 钉装配契约:vault 缺席是装配 bug,fail-closed
// 拒绝,不静默降级。
func TestRestoreRejectsNilVault(t *testing.T) {
	env := newRestoreEnv(t)
	opts := confirmOpts(env)
	opts.Vault = nil
	if _, err := RestoreOffline(context.Background(), opts); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil vault = %v, want INTERNAL", err)
	}
}

// TestRestoreSurvivesSidecarPairing 钉残留 WAL 三件套纪律(recovery.md
// §5.9:残留 WAL 配新主文件会损坏恢复出的库):活路径上有一个 stale
// -wal 时,替库必须先清掉它再提升候选;恢复出的库必须通过完整性闸。
func TestRestoreSurvivesSidecarPairing(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 伪造 stale side file:垃圾字节。替库路径从不打开活库(只做
	// digest 与改名),所以这是确定性中间态,不是碰运气的 checkpoint 时机。
	if err := os.WriteFile(env.liveDBPath()+"-wal", []byte("stale-wal-garbage"), 0o600); err != nil {
		t.Fatalf("stage stale wal: %v", err)
	}

	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore with stale wal: %v", err)
	}
	// 恢复后的库必须自我证明:重新打开(会带 side file 语义)读化身成功
	// = 完整性闸在替库内部已过;stale wal 若残留,这里就是「database
	// disk image is malformed」而不是新世界的化身。
	if got := liveIncarnationOpen(t, env.liveDBPath()); got != env.facts.Manifest.DBIncarnation {
		t.Fatalf("incarnation after restore with stale wal = %q, want %q", got, env.facts.Manifest.DBIncarnation)
	}
}

// TestRestoreReportsRetiredIdentityRecords 身份连续性的「文件身份记录」
// 报告半边(naslo-b429,architecture.md §6.1「恢复后需核对留存账号及文
// 件身份记录」):归档世界携带一枚钉在退休身份(无主体行,RETAIN 形状)
// 名下的授权行时,替库照常完成(不拒绝——uid 从不复用,死者身份不转授
// 由铸造纪律结构性保证),回执如实携带退休身份计数;留存账号半边(密封
// 凭据↔主体配对)由替库后写后必观察的硬闸在同一验证里核对。
func TestRestoreReportsRetiredIdentityRecords(t *testing.T) {
	env := newRestoreEnv(t, func(t *testing.T, export *sqlite.DB) {
		now := jsonx.FormatTime(time.Now())
		if err := export.Mutate(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at)
				VALUES ('shf-retired', 'usr-dead', 'RW', ?, ?)`, now, now)
			return err
		}); err != nil {
			t.Fatalf("seed retired-identity grant: %v", err)
		}
	})
	receipt, err := RestoreOffline(context.Background(), confirmOpts(env))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if receipt.RetiredIdentityRecords != 1 {
		t.Fatalf("receipt.RetiredIdentityRecords = %d, want 1 (the retired-identity grant; the seeded sessions rows are not identity records)", receipt.RetiredIdentityRecords)
	}
}
