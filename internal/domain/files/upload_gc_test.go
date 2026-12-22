//go:build linux

package files

// upload_gc_test.go — d1a #4:废弃上传会话 GC 钉测(naslo-d1a 审查项 4)。
//
// 审查发现:PENDING/ACTIVE 会话唯一的出口是属主自愿 Abort/Commit;崩溃
// 或被遗弃的客户端把 staging 磁盘空间与配额预留永久钉住。SweepAbandoned
// 把超过空闲窗口的开放会话按 Abort 的规范闭环(ABORTED + 配额释放 +
// staging 清理)收掉,且绝不触碰:
//   - 活动会话(updated_at 新于 cutoff);
//   - 发布窗口会话(publish_intent=1——那是 Reconcile/Adjudicate 的辖区);
//   - 终态会话(COMMITTED/ABORTED 不可变,重复 sweep 幂等)。
// 证据列与 chunk 行(append-only)不因 GC 被擦除。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

type gcClock struct{ t time.Time }

func (c *gcClock) Now() time.Time { return c.t }

func TestSweepAbandonedReclaimsIdleSession(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Now: (&gcClock{t: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}).Now})
	ctx := context.Background()
	content := []byte("abandoned-payload-bytes")

	u := f.create(t, "alice", "g/abandoned.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)

	acct, ok, err := newUploadLedger(f.db).Quota(ctx, "alice")
	if err != nil || !ok {
		t.Fatalf("quota account: ok=%v err=%v", ok, err)
	}
	if acct.ReservedBytes != int64(len(content)) {
		t.Fatalf("after create: reserved=%d, want %d", acct.ReservedBytes, len(content))
	}

	t0 := f.svc.now()
	// 窗口内(1h < 24h):不收。
	n, err := f.svc.SweepAbandoned(ctx, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("sweep inside window: %v", err)
	}
	if n != 0 {
		t.Fatalf("sweep inside window swept %d, want 0", n)
	}
	if got := f.get(t, "alice", u.UID); got.State != UploadStateActive {
		t.Fatalf("state after early sweep = %s, want ACTIVE", got.State)
	}
	// 边界:恰好等于窗口(cutoff == updated_at,严格小于)不收;
	// 越过窗口 1 秒收。
	if n, err := f.svc.SweepAbandoned(ctx, t0.Add(DefaultUploadAbandonAfter)); err != nil || n != 0 {
		t.Fatalf("sweep at exact window edge: n=%d err=%v, want 0/nil", n, err)
	}
	n, err = f.svc.SweepAbandoned(ctx, t0.Add(DefaultUploadAbandonAfter+time.Second))
	if err != nil {
		t.Fatalf("sweep past window: %v", err)
	}
	if n != 1 {
		t.Fatalf("sweep past window = %d, want 1", n)
	}

	// 写后必观察:会话终态、配额释放、staging 目录消失、证据保留。
	if got := f.get(t, "alice", u.UID); got.State != UploadStateAborted {
		t.Fatalf("state after sweep = %s, want ABORTED", got.State)
	}
	acct, ok, err = newUploadLedger(f.db).Quota(ctx, "alice")
	if err != nil || !ok {
		t.Fatalf("quota account after sweep: ok=%v err=%v", ok, err)
	}
	if acct.ReservedBytes != 0 {
		t.Fatalf("reserved after sweep = %d, want 0", acct.ReservedBytes)
	}
	if _, err := os.Stat(filepath.Join(f.staging, u.UID)); !os.IsNotExist(err) {
		t.Fatalf("staging dir survived the sweep: %v", err)
	}
	var chunkRows int
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM upload_chunks WHERE session_uid = ?`, u.UID).Scan(&chunkRows)
	}); err != nil {
		t.Fatalf("count chunk rows: %v", err)
	}
	if chunkRows != 1 {
		t.Fatalf("chunk evidence rows = %d, want the append-only row preserved", chunkRows)
	}

	// 幂等:重复 sweep 不再计数,终态不动。
	if n, err := f.svc.SweepAbandoned(ctx, t0.Add(48*time.Hour)); err != nil || n != 0 {
		t.Fatalf("second sweep = %d/%v, want 0/nil", n, err)
	}
	if got := f.get(t, "alice", u.UID); got.State != UploadStateAborted {
		t.Fatalf("state after second sweep = %s, want ABORTED (terminal, immutable)", got.State)
	}
}

func TestSweepAbandonedSparesPublishWindow(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{Now: (&gcClock{t: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}).Now})
	ctx := context.Background()
	content := []byte("publish-window-payload")

	u := f.create(t, "alice", "g/inflight.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	// 直入发布窗口(等同 Commit 的 BeginPublish 回执),会话停在 ACTIVE+intent。
	// BeginPublish CAS 绑当前 revision:先回读。
	s0 := f.get(t, "alice", u.UID)
	if _, won, err := f.svc.ledger.BeginPublish(ctx, u.UID, s0.Revision, jsonx.FormatTime(f.svc.now().UTC())); err != nil || !won {
		t.Fatalf("BeginPublish: won=%v err=%v", won, err)
	}

	// 远越窗口:发布窗口会话绝不进 GC——它属于 Reconcile/Adjudicate。
	if n, err := f.svc.SweepAbandoned(ctx, f.svc.now().Add(30*24*time.Hour)); err != nil || n != 0 {
		t.Fatalf("sweep over publish-window session = %d/%v, want 0/nil", n, err)
	}
	got := f.get(t, "alice", u.UID)
	if got.State != UploadStateActive || !got.PublishIntent {
		t.Fatalf("publish-window session swept: state=%s intent=%v", got.State, got.PublishIntent)
	}
}

// TestSweepTerminalStagingReclaimsLeftovers — naslo-pzm1 钉测:Abort/清扫
// 的 staging 清理是 best-effort(目标 Storage 解绑时 openSessionStaging
// 失败即跳过),而终态(COMMITTED/ABORTED)会话不再进任何既有腿的工作集
// (StaleOpenSessions 只列 PENDING/ACTIVE,Reconcile 只处理带 intent 的
// 行)——重新绑定后残料必须有确定回收路径。修前红:SweepTerminalStaging
// 不存在,终态残料永久留存共享树。
// 2026-10-21 VM 取证(naslo-8dct.6 实施轮,agg-privileged-vertical 两段
// 式 B 段):已建空间的挂载不在 boot 时,RootPaths 里该 root 的
// OpenRoot 打开即 NOT_FOUND——修前 sweep 整体 typed 上抛,main.go 的
// 「装配未完成不监听」裁决把整个 boot 拒掉。根缺席是被证明的缺席:该
// root 此刻没有可清扫的对象,跳过(零计数);不可读(权限/IO)依旧
// typed 上抛。
func TestSweepTerminalStagingSkipsAbsentRoot(t *testing.T) {
	roots := mapRootResolver{
		testRootID:    t.TempDir(),
		"absent-root": filepath.Join(t.TempDir(), "does-not-exist"),
	}
	f := newUploadFixtureCfg(t, UploadConfig{Roots: roots})
	ctx := context.Background()
	content := []byte("absent-root-probe")
	live := f.create(t, "alice", "vm9/live.bin", content)
	f.sendChunk(t, "alice", live.UID, 0, content)

	swept, err := f.svc.SweepTerminalStaging(ctx)
	if err != nil {
		t.Fatalf("sweep with an absent root = %v, want absent root skipped (proven absence, not an error)", err)
	}
	if swept != 0 {
		t.Fatalf("swept = %d, want 0 (nothing terminal on disk)", swept)
	}
	if got := f.get(t, "alice", live.UID); got.State != UploadStateActive {
		t.Fatalf("live session touched by the sweep: %+v", got)
	}
}

func TestSweepTerminalStagingReclaimsLeftovers(t *testing.T) {
	rootDir := t.TempDir()
	roots := mapRootResolver{testRootID: rootDir}
	f := newUploadFixtureCfg(t, UploadConfig{Roots: roots})
	ctx := context.Background()
	content := []byte("leftover-payload-bytes")

	// 在途会话:清扫不得触碰。
	live := f.create(t, "alice", "pzm1/live.bin", content)
	f.sendChunk(t, "alice", live.UID, 0, content)

	// 终态残料会话:Abort 时根不可寻址,best-effort 清理被跳过,staging
	// 原地保留——这正是修前无人再清的泄漏形状。
	dead := f.create(t, "alice", "pzm1/dead.bin", content)
	f.sendChunk(t, "alice", dead.UID, 0, content)
	delete(roots, testRootID)
	ab, err := f.svc.Abort(ctx, "alice", dead.UID)
	if err != nil || ab.State != UploadStateAborted {
		t.Fatalf("abort while unaddressable: %+v err=%v", ab, err)
	}
	if _, err := os.Stat(filepath.Join(f.staging, dead.UID)); err != nil {
		t.Fatalf("fixture premise broken: the aborted-while-unaddressable session must keep its staging dir (the leak under fix): %v", err)
	}

	// Storage 重新可寻址(重新绑定同一宿主路径)。
	roots[testRootID] = rootDir

	// 孤儿目录(无账本行):无删除依据,保留(回收站孤儿槽同款纪律)。
	orphan := filepath.Join(f.staging, "upl-orphan-no-ledger-row")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	// COMMIT_UNCERTAIN 会话:非终态,属 Adjudicate,不清。
	unc := f.create(t, "alice", "pzm1/uncertain.bin", content)
	f.sendChunk(t, "alice", unc.UID, 0, content)
	s0 := f.get(t, "alice", unc.UID)
	if _, won, err := f.svc.ledger.BeginPublish(ctx, unc.UID, s0.Revision, jsonx.FormatTime(f.svc.now().UTC())); err != nil || !won {
		t.Fatalf("BeginPublish: won=%v err=%v", won, err)
	}
	if _, won, err := f.svc.ledger.MarkUncertain(ctx, unc.UID, 0, 0, "fixture: simulate the crash window",
		jsonx.FormatTime(f.svc.now().UTC())); err != nil || !won {
		t.Fatalf("MarkUncertain: won=%v err=%v", won, err)
	}

	// 启动清点腿:只清有终态账本依据的目录。
	n, err := f.svc.SweepTerminalStaging(ctx)
	if err != nil {
		t.Fatalf("SweepTerminalStaging: %v", err)
	}
	if n != 1 {
		t.Fatalf("SweepTerminalStaging cleaned %d dir(s), want exactly the terminal session's leftover", n)
	}

	// 写后必观察:终态残料消失、账本行保留、其余形状不受影响。
	if _, err := os.Stat(filepath.Join(f.staging, dead.UID)); !os.IsNotExist(err) {
		t.Fatalf("terminal leftover survived the sweep: %v", err)
	}
	if got := f.get(t, "alice", dead.UID); got.State != UploadStateAborted {
		t.Fatalf("the sweep disturbed the terminal ledger row: %+v", got)
	}
	if _, err := os.Stat(f.stagingFile(live.UID)); err != nil {
		t.Fatalf("in-flight session's staging was disturbed: %v", err)
	}
	if s := f.get(t, "alice", live.UID); s.State != UploadStateActive {
		t.Fatalf("in-flight session state = %s, want ACTIVE", s.State)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("orphan staging dir without a ledger row must be kept: %v", err)
	}
	if _, err := os.Stat(f.stagingFile(unc.UID)); err != nil {
		t.Fatalf("COMMIT_UNCERTAIN session's staging must be kept for adjudication: %v", err)
	}

	// 幂等:残料清空后再次清点为 0。
	if n, err := f.svc.SweepTerminalStaging(ctx); err != nil || n != 0 {
		t.Fatalf("second sweep = %d/%v, want 0/nil", n, err)
	}
}

func TestUploadAbandonAfterConfigValidation(t *testing.T) {
	db := testutil.OpenControlClone(t)
	viewRoot := t.TempDir()
	if _, err := NewUploadServiceOn(db, UploadConfig{
		Roots: mapRootResolver{testRootID: viewRoot}, Authorizer: allowAllAuthorizer{}, AbandonAfter: -time.Minute,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative AbandonAfter: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 零值 = 默认窗口(装配方不需要配置就有 GC)。
	svc, err := NewUploadServiceOn(db, UploadConfig{Roots: mapRootResolver{testRootID: viewRoot}, Authorizer: allowAllAuthorizer{}})
	if err != nil {
		t.Fatalf("default config: %v", err)
	}
	if svc.cfg.AbandonAfter != DefaultUploadAbandonAfter {
		t.Fatalf("default AbandonAfter = %s, want %s", svc.cfg.AbandonAfter, DefaultUploadAbandonAfter)
	}
}

// TestSweepTerminalStagingReclaimsStaleExtractResidue — naslo-0xzny 钉测:
// 崩溃中断的解压暂存(ext- 前缀,无任何账本行)按「前缀 + 时龄」回收:
// 超龄残料回收、新鲜 ext- 留给下一轮、非 ext- 无行目录(其他持有者的
// 命名空间)零触碰。修前红:ext- 残料与普通孤儿同待遇,永久留存。
func TestSweepTerminalStagingReclaimsStaleExtractResidue(t *testing.T) {
	roots := mapRootResolver{testRootID: t.TempDir()}
	f := newUploadFixtureCfg(t, UploadConfig{Roots: roots})
	ctx := context.Background()

	mkdirWithAge := func(name string, age time.Duration) string {
		p := filepath.Join(f.staging, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(-age)
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 超龄 ext- 残料(崩溃中断的解压暂存):回收。
	stale := mkdirWithAge("ext-stale-crash-leftover", staleExtractSweepAge+time.Hour)
	// 新鲜 ext-(可能是刚起步的解压,boot 后不足时龄):留给下一轮。
	fresh := mkdirWithAge("ext-fresh", time.Minute)
	// 非 ext- 无行目录(如 fbatch- 残料):别的持有者的命名空间,零触碰。
	foreign := mkdirWithAge("fbatch-foreign-no-row", staleExtractSweepAge+time.Hour)

	n, err := f.svc.SweepTerminalStaging(ctx)
	if err != nil {
		t.Fatalf("SweepTerminalStaging: %v", err)
	}
	if n != 1 {
		t.Fatalf("swept = %d, want exactly the stale extract residue", n)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale ext- residue survived the sweep: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh ext- directory must be kept for the next pass: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("a non-ext directory with no row must never be touched: %v", err)
	}
}
