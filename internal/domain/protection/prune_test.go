package protection

// prune_test.go — pack 回收阶段(naslo-8dct.21,Pr-5)的消费方级覆盖:
// 三态收据分别消费(SUCCEEDED 进结果块/FAILED typed 上抛/UNCERTAIN 封存
// interrupted),UNCERTAIN 重试前先观察(Check 先行),能力组合门与部分
// forget 的跳过腿。场景经 pruneCapableEngine(包裹 fixture 的 fake,
// svc 持包装器、脚本面仍是内层 fake)。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/operation"
)

// pruneCapableEngine 给 fake 引擎补上 Pruner+RepoHealthChecker 两腿
// (能力组合门的命中形态;裸 fake = 能力缺席形态)。
type pruneCapableEngine struct {
	*fakeEngine
	mu          sync.Mutex
	pruneErr    error      // 返回原样(包 ErrUncertain 脚本化不可证明)
	checkErr    error      // 观察腿机制失败脚本
	checkFacts  CheckFacts // 健康收据(默认全零 = 健康)
	pruneCalls  int
	checkCalls  int
	sequence    []string // "check"/"prune" 到达顺序(观察先于效应的钉)
	pruneMillis int64
}

func (e *pruneCapableEngine) Fake() *fakeEngine { return e.fakeEngine }

func (e *pruneCapableEngine) Prune(ctx context.Context) (PruneFacts, error) {
	e.mu.Lock()
	e.pruneCalls++
	e.sequence = append(e.sequence, "prune")
	err := e.pruneErr
	e.mu.Unlock()
	if err != nil {
		return PruneFacts{}, err
	}
	return PruneFacts{CommandSucceeded: true, Duration: time.Duration(e.pruneMillis) * time.Millisecond}, nil
}

func (e *pruneCapableEngine) Check(ctx context.Context) (CheckFacts, error) {
	e.mu.Lock()
	e.checkCalls++
	e.sequence = append(e.sequence, "check")
	facts, err := e.checkFacts, e.checkErr
	e.mu.Unlock()
	return facts, err
}

func (e *pruneCapableEngine) counts() (prune, check int, firstTwo string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.sequence) >= 2 {
		firstTwo = e.sequence[0] + ">" + e.sequence[1]
	}
	return e.pruneCalls, e.checkCalls, firstTwo
}

// newPruneScene seeds the standard three-point world (keepLast 1: p1/p2
// eligible, p3 the floor) on a prune-capable engine.
func newPruneScene(t *testing.T) (*fixture, *pruneCapableEngine, BackupTask, RecoveryPoint, RecoveryPoint, RecoveryPoint) {
	t.Helper()
	wrapped := &pruneCapableEngine{fakeEngine: newFakeEngine(), pruneMillis: 1500}
	f := newFixtureWithEngine(t, wrapped)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor
	return f, wrapped, task, p1, p2, p3
}

// TestGCPruneStageRunsAfterForgetAndLandsResultBlock:引擎带能力、健康
// Check、prune 成功 → GC 成功,结果块携带 prune 两边事实;观察先于效应
// (check 在 prune 前);账本照常结算。
func TestGCPruneStageRunsAfterForgetAndLandsResultBlock(t *testing.T) {
	f, wrapped, task, p1, p2, p3 := newPruneScene(t)

	done := f.waitTerminal(f.mustSubmitGC(task).ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("GC with a healthy prune stage landed %s (%s)", done.State, done.ErrorMessage)
	}
	prune, check, order := wrapped.counts()
	if prune != 1 || check != 1 {
		t.Fatalf("pruneCalls=%d checkCalls=%d, want 1/1 (stage runs exactly once)", prune, check)
	}
	if order != "check>prune" {
		t.Fatalf("stage order = %q, want check>prune (观察先于效应)", order)
	}
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)

	var res gcResult
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("result unmarshal: %v", err)
	}
	if res.Prune == nil {
		t.Fatalf("result carries no prune block: %s", done.Result)
	}
	if !res.Prune.CommandSucceeded || res.Prune.CheckNumErrors != 0 || res.Prune.DurationMillis != 1500 {
		t.Fatalf("prune block = %+v, want succeeded/0/1500", res.Prune)
	}
}

// TestGCPruneStageUncertainSealsInterruptedAndSettleConverges:验收句
// 「UNCERTAIN is observed or adjudicated before any retry」——不可证明
// 的 prune 封存 interrupted(账本零改动,与 unproven forget 腿同向);
// Settle→requeue 后重跑:已 forget 的 id 经 present 读回成为
// provenAbsent(零引擎 forget),Check 先行裁决健康后 prune 重试成功,
// 随后 MarkRemoved 一次性结算。
func TestGCPruneStageUncertainSealsInterruptedAndSettleConverges(t *testing.T) {
	f, wrapped, task, p1, p2, p3 := newPruneScene(t)

	wrapped.mu.Lock()
	wrapped.pruneErr = fmt.Errorf("fake prune killed mid-rewrite: %w", ErrUncertain)
	wrapped.mu.Unlock()

	opID := f.mustSubmitGC(task).ID
	f.waitInterrupted(opID)
	// 账本零改动:unproven 阶段(含 prune)绝不改写账本。
	assertActive(t, f, p1)
	assertActive(t, f, p2)
	assertActive(t, f, p3)
	if _, _, order := wrapped.counts(); order != "check>prune" {
		t.Fatalf("first attempt order = %q, want check>prune", order)
	}

	wrapped.mu.Lock()
	wrapped.pruneErr = nil
	wrapped.mu.Unlock()

	if _, err := f.runner.Settle(context.Background(), opID, operation.StateQueued, nil, "re-observed: repository index healthy, prune retryable"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	done := f.waitTerminal(opID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resumed GC landed %s (%s)", done.State, done.ErrorMessage)
	}
	prune, check, order := wrapped.counts()
	if prune != 2 {
		t.Fatalf("pruneCalls=%d, want 2 (first unproven + retried)", prune)
	}
	if check < 2 {
		t.Fatalf("checkCalls=%d, want ≥2 (every prune is check-first, UNCERTAIN retried only after observation)", check)
	}
	if order != "check>prune" {
		t.Fatalf("first-attempt order = %q, want check>prune", order)
	}
	// 收敛后的账本事实。
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
	// forget 只在第一趟真实跑过:重跑经 provenAbsent 认账,零第二次引擎
	// forget(removedIDs 恰为第一趟的 p1+p2 两条,重跑零追加)。
	if got := f.engine.removals(); len(got) != 2 {
		t.Fatalf("engine forget removed ids = %v, want exactly the first pass's two ids (the resumed pass proves absence instead of re-forgetting)", got)
	}
}

// TestGCPruneStageRefusesOnUnhealthyCheck:结构性错误/建议修索引 = typed
// 拒绝,绝不带伤改写 pack(prune 零调用),操作 FAILED,账本零改动。
func TestGCPruneStageRefusesOnUnhealthyCheck(t *testing.T) {
	f, wrapped, task, p1, p2, p3 := newPruneScene(t)

	wrapped.mu.Lock()
	wrapped.checkFacts = CheckFacts{NumErrors: 2, SuggestRepairIndex: true}
	wrapped.mu.Unlock()

	done := f.waitTerminal(f.mustSubmitGC(task).ID)
	if done.State != operation.StateFailed {
		t.Fatalf("unhealthy-check GC landed %s, want failed", done.State)
	}
	if prune, check, _ := wrapped.counts(); prune != 0 || check != 1 {
		t.Fatalf("pruneCalls=%d checkCalls=%d, want 0/1 (observation refuses, rewrite never starts)", prune, check)
	}
	if done.ErrorMessage == "" || !containsAll(done.ErrorMessage, "health check refuses the prune stage") {
		t.Fatalf("error message = %q, want the health-refusal words with receipt facts", done.ErrorMessage)
	}
	assertActive(t, f, p1)
	assertActive(t, f, p2)
	assertActive(t, f, p3)
}

// TestGCPruneStageSkippedWithoutCapability:引擎不带两腿能力(裸 fake)
// → forget-only GC,结果块无 prune 键(能力组合门,既有世界零回退)。
func TestGCPruneStageSkippedWithoutCapability(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour))

	done := f.waitTerminal(f.mustSubmitGC(task).ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("forget-only GC landed %s (%s)", done.State, done.ErrorMessage)
	}
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
	if res := string(done.Result); containsAll(res, "\"prune\"") {
		t.Fatalf("capability-absent result carries a prune block: %s", res)
	}
}

// TestGCPruneStageSkippedOnPartialForget:remove 抵抗(stillPresent 非空)
// → 阶段不起跑(先收 forget 的残局),操作 DEPENDENCY_BLOCKED 失败,账本
// 保留 ACTIVE 行(既有语义零回退)。
func TestGCPruneStageSkippedOnPartialForget(t *testing.T) {
	f, wrapped, task, p1, p2, p3 := newPruneScene(t)
	f.engine.removeStill = []string{p1.SnapshotID}

	done := f.waitTerminal(f.mustSubmitGC(task).ID)
	if done.State != operation.StateFailed {
		t.Fatalf("partial-forget GC landed %s, want failed", done.State)
	}
	if prune, _, _ := wrapped.counts(); prune != 0 {
		t.Fatalf("pruneCalls=%d, want 0 (a resisted pass never reclaims)", prune)
	}
	assertActive(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
