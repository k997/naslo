package protection

// orphans_test.go — 未锚定引擎快照的登记与回收钉测(naslo-qyrd6)。
//
// 缺陷:Capture 成功(快照带 tag 落仓库)后 AcceptCapture 瞬态失败或
// RecordAccepted 失败 → operation FAILED,快照留在仓库而账本无行;
// DecideGCCandidates 只对账本行决策,PresentSnapshots 只用于冻结集过滤
// → 孤儿永不进 forget 决策、恢复 UI 也看不见(仓库空间无界泄漏)。
//
// 钉测腿:
//   - 主腿(票面):fakeEngine 注入 AcceptCapture 一次失败 → 运行 FAILED,
//     登记面出现该 SnapshotID 的 OPEN 行;保留清理把它列入决策集并真
//     forget,登记结算 RECLAIMED(修前红:无登记行,GC 报「无候选」)。
//   - 账本权威:账本已锚定的快照即使残留 OPEN 行也绝不成为删除候选。
//   - 成功腿:正常的 run 完成后登记行结 ANCHORED,不留在 OPEN 集合里。

import (
	"context"
	"encoding/json"
	"testing"

	"naslo/internal/operation"
)

// requireOrphan 断言一个 (runKey, snapshotID) 的登记行状态。
func requireOrphan(t *testing.T, f *fixture, taskUID, runKey, snapshotID, wantState string) OrphanSnapshot {
	t.Helper()
	rows, err := OrphanSnapshotsByTask(t.Context(), f.db, taskUID, wantState)
	if err != nil {
		t.Fatalf("OrphanSnapshotsByTask: %v", err)
	}
	uid := orphanSnapshotUIDFor(runKey, snapshotID)
	for _, row := range rows {
		if row.UID == uid {
			return row
		}
	}
	t.Fatalf("no orphan snapshot registration %s (run %s snapshot %s) in state %s; rows=%+v",
		uid, runKey, snapshotID, wantState, rows)
	return OrphanSnapshot{}
}

// snapshotForTag reads the single engine snapshot behind one tag under the
// engine lock (the race detector must not see the fixture map directly).
func (f *fixture) snapshotForTag(tag string) string {
	f.t.Helper()
	f.engine.mu.Lock()
	defer f.engine.mu.Unlock()
	ids := f.engine.byTag[tag]
	if len(ids) != 1 {
		f.t.Fatalf("engine carries %d snapshots behind tag %s, want exactly 1", len(ids), tag)
	}
	return ids[0]
}

// TestOrphanSnapshotRegisteredWhenAcceptanceFails 是票面主腿:acceptance
// 瞬态失败后,已落地快照有登记面(OPEN),保留清理把它当候选并真删除。
func TestOrphanSnapshotRegisteredWhenAcceptanceFails(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	runKey := slotRunKey(task)

	// 快照会真的落地(Capture 正常),只有接纳读回失败一次。
	f.engine.mu.Lock()
	f.engine.acceptFailures = 1
	f.engine.mu.Unlock()

	runOp := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if runOp.State != operation.StateFailed {
		t.Fatalf("run landed %s, want failed after the scripted acceptance refusal", runOp.State)
	}
	// 账本无行(孤儿形状)。
	f.requireNoPoint(runKey)
	snapshotID := f.snapshotForTag(TagFor(PointUIDFor(runKey)))

	// 登记面:已落地快照以 OPEN 行出现(修前红:这里没有行)。
	orphan := requireOrphan(t, f, task.UID, runKey, snapshotID, OrphanSnapshotOpen)
	if orphan.SnapshotID != snapshotID || orphan.TaskUID != task.UID {
		t.Fatalf("orphan registration = %+v, want snapshot %s of task %s", orphan, snapshotID, task.UID)
	}

	// 清理决策把它列为候选(账本空,地板不参与)。
	points, err := PointsByTask(t.Context(), f.db, task.UID)
	if err != nil {
		t.Fatal(err)
	}
	candidates := DecideOrphanCandidates(points, []OrphanSnapshot{orphan})
	if len(candidates) != 1 || candidates[0].SnapshotID != snapshotID {
		t.Fatalf("orphan candidates = %+v, want [%s]", candidates, snapshotID)
	}

	// 保留清理:零账本点 + 一个孤儿候选,GC 必须成立(修前红:无候选)。
	gcOp := f.waitTerminal(f.mustSubmitGC(task).ID)
	if gcOp.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s), want succeeded", gcOp.State, gcOp.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != snapshotID {
		t.Fatalf("engine removed %v, want [%s] (the orphan must enter the forget decision)", got, snapshotID)
	}
	var res gcResult
	if err := json.Unmarshal(gcOp.Result, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != snapshotID {
		t.Fatalf("GC result removed = %v, want [%s] (the orphan fact travels to the result)", res.Removed, snapshotID)
	}
	if len(res.Orphans) != 1 || res.Orphans[0] != snapshotID {
		t.Fatalf("GC result orphans = %v, want [%s] (the result names the orphan provenance)", res.Orphans, snapshotID)
	}
	// 登记结算 RECLAIMED(写后必观察:从库里读回)。
	settled := requireOrphan(t, f, task.UID, runKey, snapshotID, OrphanSnapshotReclaimed)
	if settled.SettledAt == "" {
		t.Fatalf("reclaimed registration carries no settle timestamp: %+v", settled)
	}
}

// TestOrphanCandidateNeverShadowsLedger: 账本是权威——账本已锚定的快照
// 即使有残留 OPEN 登记行(结算写失败的形状)也绝不成为删除候选;已
// 结算行同样不进决策。
func TestOrphanCandidateNeverShadowsLedger(t *testing.T) {
	anchored := RecoveryPoint{UID: "bpt-000000000000000000000001", SnapshotID: snapID('a'), State: PointStateActive,
		Accessibility: PointAccessibilityPresent, Integrity: PointIntegrityHealthy, CapturedAt: "2026-10-01T12:00:00.000000000Z"}
	stale := OrphanSnapshot{UID: "bos-000000000000000000000001", SnapshotID: anchored.SnapshotID,
		State: OrphanSnapshotOpen, DiscoveredAt: "2026-10-01T12:00:00.000000000Z"}
	settled := OrphanSnapshot{UID: "bos-000000000000000000000002", SnapshotID: snapID('b'),
		State: OrphanSnapshotReclaimed, DiscoveredAt: "2026-10-01T11:00:00.000000000Z"}
	genuine := OrphanSnapshot{UID: "bos-000000000000000000000003", SnapshotID: snapID('c'),
		State: OrphanSnapshotOpen, DiscoveredAt: "2026-10-01T13:00:00.000000000Z"}

	got := DecideOrphanCandidates([]RecoveryPoint{anchored}, []OrphanSnapshot{stale, settled, genuine})
	if len(got) != 1 || got[0].SnapshotID != genuine.SnapshotID {
		t.Fatalf("orphan candidates = %+v, want only the unanchored OPEN row %s", got, genuine.SnapshotID)
	}
}

// TestOrphanCandidatesDedupeSnapshotID: 同一引擎快照可能有两行 OPEN(后一个
// runKey 的 adopt 读到同一 tag 的产物),决策集按快照 id 去重——重复 id 会
// 同时扭曲 digest 并给引擎一个重复的 forget 目标。
func TestOrphanCandidatesDedupeSnapshotID(t *testing.T) {
	id := snapID('d')
	first := OrphanSnapshot{UID: "bos-000000000000000000000011", SnapshotID: id,
		State: OrphanSnapshotOpen, DiscoveredAt: "2026-10-01T12:00:00.000000000Z"}
	second := OrphanSnapshot{UID: "bos-000000000000000000000012", SnapshotID: id,
		State: OrphanSnapshotOpen, DiscoveredAt: "2026-10-01T13:00:00.000000000Z"}
	got := DecideOrphanCandidates(nil, []OrphanSnapshot{second, first})
	if len(got) != 1 || got[0].UID != first.UID {
		t.Fatalf("orphan candidates = %+v, want exactly the oldest row naming %s", got, id)
	}
}

// snapID builds a 64-hex engine snapshot id filled with the given byte.
func snapID(b byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = b
	}
	return string(out)
}

// TestRunSuccessSettlesOrphanAnchored: 正常运行的登记行结算 ANCHORED,
// 保留清理面对一个已完全被账本覆盖的世界报「无候选」(不是删除)。
func TestRunSuccessSettlesOrphanAnchored(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	runKey := slotRunKey(task)
	done := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("run landed %s (%s)", done.State, done.ErrorMessage)
	}
	point := f.requirePoint(runKey)
	settled := requireOrphan(t, f, task.UID, runKey, point.SnapshotID, OrphanSnapshotAnchored)

	// 结算后的行不再是 OPEN:清理决策看不到它。
	openRows, err := OrphanSnapshotsByTask(context.Background(), f.db, task.UID, OrphanSnapshotOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(openRows) != 0 {
		t.Fatalf("open orphan rows after a successful run = %+v, want none", openRows)
	}
	if settled.SnapshotID != point.SnapshotID {
		t.Fatalf("anchored registration names %s, want %s", settled.SnapshotID, point.SnapshotID)
	}
}

// TestOrphanSnapshotsAuditByTask 是操作员读面投影函数的域钉(naslo-y7nqz
// 任务详情投影段):读面回答 = OPEN(活泄漏)+ RECLAIMED/PROVEN_ABSENT
// (已结算的审计史,含终态全量更利于审计),发现序旧→新;ANCHORED 是账
// 本镜像——那些快照已是恢复点(points 面可见),绝不进读面,否则读面会
// 把账本已解决的账目谎报成泄漏。无行任务答空(寻常答案)。
func TestOrphanSnapshotsAuditByTask(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("audit", `{}`, `{}`)
	ctx := f.t.Context()

	// 按序登记四行:OPEN → RECLAIMED → PROVEN_ABSENT → ANCHORED,发现
	// 时间随插入序单调(行序即期望序)。
	register := func(n byte, runKey string) string {
		t.Helper()
		id := snapID(n)
		if _, err := OpenOrphanSnapshot(ctx, f.db, task.UID, runKey, "",
			TagFor(PointUIDFor(runKey)), id); err != nil {
			t.Fatalf("OpenOrphanSnapshot %s: %v", runKey, err)
		}
		return id
	}
	idOpen := register('a', task.UID+"@run-open")
	idReclaimed := register('b', task.UID+"@run-reclaimed")
	idAbsent := register('c', task.UID+"@run-absent")
	idAnchored := register('d', task.UID+"@run-anchored")
	settle := func(runKey, id, state, note string) {
		t.Helper()
		// 行 uid 由 (runKey, snapshotId) 派生(不是 taskUID);每行都刚登记
		// 过,结算必须赢。
		won, err := SettleOrphanSnapshot(ctx, f.db, orphanSnapshotUIDFor(runKey, id), state, note)
		if err != nil || !won {
			t.Fatalf("SettleOrphanSnapshot %s → %s: won=%v err=%v", id, state, won, err)
		}
	}
	settle(task.UID+"@run-reclaimed", idReclaimed, OrphanSnapshotReclaimed, "reclaimed by usr-alice (operation op-1)")
	settle(task.UID+"@run-absent", idAbsent, OrphanSnapshotProvenAbsent, "engine re-list proved absence")
	settle(task.UID+"@run-anchored", idAnchored, OrphanSnapshotAnchored, "")

	rows, err := OrphanSnapshotsAuditByTask(ctx, f.db, task.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("audit rows = %+v, want exactly the 3 non-anchored rows", rows)
	}
	want := []struct{ state, snapshotID string }{
		{OrphanSnapshotOpen, idOpen},
		{OrphanSnapshotReclaimed, idReclaimed},
		{OrphanSnapshotProvenAbsent, idAbsent},
	}
	for i, w := range want {
		if rows[i].State != w.state || rows[i].SnapshotID != w.snapshotID {
			t.Fatalf("audit row %d = %s/%s, want %s/%s (discovery order)", i,
				rows[i].State, rows[i].SnapshotID, w.state, w.snapshotID)
		}
	}
	if rows[1].OutcomeNote != "reclaimed by usr-alice (operation op-1)" {
		t.Fatalf("settled note = %q, want the audit trail verbatim", rows[1].OutcomeNote)
	}

	// 无行任务答空(寻常答案,不是错误)。
	empty, err := OrphanSnapshotsAuditByTask(ctx, f.db, f.createTask("quiet", `{}`, `{}`).UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("quiet task audit = %+v, want empty", empty)
	}
}
