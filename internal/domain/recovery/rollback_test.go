package recovery

// rollback_test.go — 平文件回滚的钉测(审计裁决的 nas-recovery 形状:
// 平文件回滚+三件套处理)。会话裁决(naslo-avp 重立,DB 世界;§13「回
// 滚不复活旧登录」):回滚产物库自带的 ACTIVE 会话行在晋升前整体撤销
// ——种 ACTIVE 会话 → 跑回滚 → 直接 SQL 读回 ACTIVE=0(写后必观察)。

import (
	"context"
	"os"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// TestRollbackRestoresArtifact 全周期:restore → rollback → 活库回到
// 老世界(化身相等;字节不再逐位相等——晋升前对产物库的会话撤销改写
// 了它,这是裁决不是损伤),被换下的恢复世界保留为弃置产物,旧登录不
// 复活(§13:产物库的 ACTIVE 行晋升前撤销)。
func TestRollbackRestoresArtifact(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// 种豆钉(晋升前):回滚产物(旧世界)确带一枚 ACTIVE 会话行——
	// 回滚要堵的复活源必须先确实在场。
	if got := countActiveSessionsFile(t, env.rollbackArtifactPath()); got != 1 {
		t.Fatalf("rollback artifact ACTIVE sessions = %d, want 1 (seed check)", got)
	}

	receipt, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	// 世界回到老身:化身相等(身份锚;字节级相等的旧断言随会话撤销裁决
	// 失效,见会话读回)。
	if got := peekIncarnation(t, env.liveDBPath()); got != env.incarnation {
		t.Fatalf("incarnation after rollback = %q, want the old world %q", got, env.incarnation)
	}
	// 旧登录不复活(写后必观察,直接 SQL 读回):ACTIVE=0;老世界那枚
	// 行还在但已 REVOKED——晋升前撤销,不是连行删除。
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 0 {
		t.Fatalf("rolled-back world still carries %d ACTIVE session(s); old logins must not resurrect", got)
	}
	if got := countSessionsFile(t, env.liveDBPath(), "REVOKED"); got != 1 {
		t.Fatalf("rolled-back world REVOKED sessions = %d, want 1 (artifact row revoked, not deleted)", got)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); !os.IsNotExist(err) {
		t.Fatalf("rollback artifact still present after rollback (stat err %v)", err)
	}
	if _, err := os.Stat(receipt.DiscardedArtifact); err != nil {
		t.Fatalf("discarded artifact missing: %v", err)
	}
	if receipt.AlreadyRolledBack {
		t.Error("receipt.AlreadyRolledBack = true on a real rollback")
	}
}

// TestRollbackIdempotentRerun 重跑已完成的回滚:如实回答 already,
// 不再搬运任何文件(以第一次回滚落定的状态为基线逐字节不动)。
func TestRollbackIdempotentRerun(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true}); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	// 基线取第一次回滚后的落定状态(含晋升前的会话撤销改写;不与替库
	// 前的旧世界比——那是另一个世界的字节)。
	settled, _, err := sha256File(env.liveDBPath())
	if err != nil {
		t.Fatalf("digest settled world: %v", err)
	}
	receipt, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true})
	if err != nil {
		t.Fatalf("rollback rerun: %v", err)
	}
	if !receipt.AlreadyRolledBack {
		t.Fatal("rollback rerun did not report AlreadyRolledBack")
	}
	if got, _, err := sha256File(env.liveDBPath()); err != nil || got != settled {
		t.Fatalf("live db changed on rerun (digest %q, err %v), want settled %q", got, err, settled)
	}
	// 重跑幂等不动会话:撤销过的世界保持 ACTIVE=0。
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 0 {
		t.Fatalf("rerun resurrected %d ACTIVE session(s)", got)
	}
}

// TestRollbackRefusalLegs 拒绝面:无确认 typed 拒绝零改动;无产物
// typed NOT_FOUND;中断的 restore(marker 在场)必须先解决,回滚拒绝。
func TestRollbackRefusalLegs(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("no-confirm = %v, want PRECONDITION_REQUIRED", err)
	}
	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("no artifact = %v, want NOT_FOUND", err)
	}
	if got, _, err := sha256File(env.liveDBPath()); err != nil || got != env.oldDigest {
		t.Fatalf("live db changed under refusals (digest %q, err %v)", got, err)
	}

	// 中断的 restore:marker 在场 → 回滚拒绝(禁止自动二选一)。
	if err := writeCommitMarker(env.dir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: env.facts.Manifest.SnapshotDigest,
		SnapshotBytes:  env.facts.Manifest.SnapshotBytes,
		CreatedAt:      "2026-10-06T00:00:00Z",
	}); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true}); !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("rollback with pending marker = %v, want RECOVERY_REQUIRED", err)
	}
	if got, _, err := sha256File(env.liveDBPath()); err != nil || got != env.oldDigest {
		t.Fatalf("live db changed under marker refusal (digest %q, err %v)", got, err)
	}
}

// TestRollbackCrashMidSwapCompletes 回滚自身的崩溃窗口:活库主文件已
// 挪进弃置产物、老世界尚未提升——重跑完成提升并留下自洽状态。
func TestRollbackCrashMidSwapCompletes(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// 复现回滚中段崩溃:活库主文件改名进弃置产物(连 side file),其余不动。
	live := env.liveDBPath()
	discard := live + discardArtifactSuffix
	if err := os.Rename(live, discard); err != nil {
		t.Fatalf("simulate rollback mid-swap: %v", err)
	}

	receipt, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true})
	if err != nil {
		t.Fatalf("re-driven rollback after mid-swap crash: %v", err)
	}
	// 续跑后的世界:老身(化身)+ 旧登录不复活(产物库的 ACTIVE 行在
	// 晋升前撤销——续跑路径与首次同一 helper)。
	if got := peekIncarnation(t, live); got != env.incarnation {
		t.Fatalf("incarnation after resumed rollback = %q, want old world %q", got, env.incarnation)
	}
	if got := countActiveSessionsFile(t, live); got != 0 {
		t.Fatalf("resumed rollback resurrected %d ACTIVE session(s)", got)
	}
	if got := countSessionsFile(t, live, "REVOKED"); got != 1 {
		t.Fatalf("resumed rollback REVOKED sessions = %d, want 1 (artifact row revoked)", got)
	}
	if _, err := os.Stat(env.rollbackArtifactPath()); !os.IsNotExist(err) {
		t.Fatalf("artifact must be consumed by the resumed rollback (stat err %v)", err)
	}
	if _, err := os.Stat(receipt.DiscardedArtifact); err != nil {
		t.Fatalf("discarded artifact missing after resume: %v", err)
	}
}

// TestRollbackSurvivesStaleSidecar 回滚自身也守三件套:活路径上的
// stale -wal 必须先清再提升,回滚出的老世界必须通过完整性闸。
func TestRollbackSurvivesStaleSidecar(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := os.WriteFile(env.liveDBPath()+"-wal", []byte("stale-wal-garbage"), 0o600); err != nil {
		t.Fatalf("stage stale wal: %v", err)
	}
	if _, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true}); err != nil {
		t.Fatalf("rollback with stale wal: %v", err)
	}
	if got := peekIncarnation(t, env.liveDBPath()); got != env.incarnation {
		t.Fatalf("incarnation after rollback with stale wal = %q, want %q", got, env.incarnation)
	}
	// 会话裁决同样穿过 stale side file 腿:旧登录不复活。
	if got := countActiveSessionsFile(t, env.liveDBPath()); got != 0 {
		t.Fatalf("rollback with stale wal resurrected %d ACTIVE session(s)", got)
	}
}
