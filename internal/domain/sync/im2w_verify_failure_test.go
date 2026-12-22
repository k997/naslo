package sync

// naslo-im2w 场景钉测——verify 腿的确定性分类结算。
//
// 现象 → verify 失败分支不区分原因:摘要不符(内容坏)与拨号失败/端点
// 瞬断(基础设施)同样 recordItemFailure+setItemStateTx(FAILED);结算写
// 错误被 `_ =` 丢弃(与全库 RowsAffected 两段式纪律相悖)。FAILED 是已
// 结算态,baselineTrustworthy 拒绝它——下一轮 legacy 计划器对「双侧在场
// 但行不可信」判 CONFLICT:一次瞬态故障 → N 条假冲突进人工决议面;mirror
// 任务表现为全量重拷。
// 根因 → verify 重读失败被当成内容证据。apply 已有两级内容证明
// (write.Digest==window.Digest + transport 发布后 re-stat),verify 读
// 失败推不出「副本坏」(纪律 6:瞬态与确定性失败不分型;§9 三态纪律:
// 无法确定保留重观察入口)。
// 修复 → verify 失败按 failureReasonOf 分类:仅 ErrDestinationMissing
// (缺席)与摘要不符(在场但非本轮拷贝字节)结算 FAILED;基础设施类码
// 保持行 SYNCED、只计 run 级 PARTIAL 失败;`_ =` 改上抛。
// 原则 → 结算态是账本对世界的判决,只有确定性证据能下判;读不到证据
// ≠ 证据不存在。

import (
	"context"
	"fmt"
	"testing"

	"naslo/internal/errs"
)

// TestVerifyTransientReadFailureKeepsBaselineTrustworthy:已接纳 item 的
// Verify 拨号失败——行保持 SYNCED、run 终态 PARTIAL、下一轮重新观察
// (零冲突行、零重拷)。
func TestVerifyTransientReadFailureKeepsBaselineTrustworthy(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("verify-transient", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.Coverage.Created != 2 {
		t.Fatalf("baseline run = %s %+v", p1.State, p1.Coverage)
	}

	// a.txt 源侧移动;其 verify 读拨号失败(基础设施类:既非缺席、
	// 也非内容证据)。b.txt 双侧未变。
	f.ft.src.put("a.txt", "alpha-2")
	f.ft.verifyErr["a.txt"] = fmt.Errorf("dial tcp 203.0.113.7:22: connect: connection refused")
	p2, err := passTransient(t, "RunSync (transient verify)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("transient-verify run: %v", err)
	}
	if p2.State != RunPartial || p2.Coverage.Updated != 1 || p2.Coverage.Failures != 1 {
		t.Fatalf("transient-verify run = %s %+v, want PARTIAL updated=1 failures=1", p2.State, p2.Coverage)
	}
	if reason := failureReasons(p2.Coverage)["data/a.txt"]; reason != string(errs.CodeInternal) {
		t.Fatalf("failure reason = %q, want the typed infrastructure word %s", reason, errs.CodeInternal)
	}

	// 账本行保持 SYNCED:apply 的两级内容证明不被一次读失败推翻——
	// 红面:现行代码把它改判 FAILED,基线被污染成不可信行。
	items, _, open := f.itemCounts(job)
	if row := items["data/a.txt"]; row.State != ItemSynced {
		t.Fatalf("transient verify failure settled the row to %s; the durable-proven copy must stay SYNCED", row.State)
	}
	if open != 0 {
		t.Fatalf("transient verify failure must not open conflicts, got %d", open)
	}

	// 下一轮:瞬态清除,双侧都在基线上——KEEP、零写、零冲突。红面:
	// 被污染的 FAILED 行让 legacy 计划器判 CONFLICT,一轮假冲突。
	delete(f.ft.verifyErr, "a.txt")
	writes := f.writesTotal()
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Kept != 2 {
		t.Fatalf("follow-up run = %s %+v, want COMPLETED kept=2 (re-observed, no phantom conflict)", p3.State, p3.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the follow-up round must not re-copy a durable-proven item")
	}
	_, conflicts, open := f.itemCounts(job)
	if conflicts != 0 || open != 0 {
		t.Fatalf("follow-up conflicts=%d open=%d, want zero phantom conflict rows", conflicts, open)
	}
}

// TestVerifyDeterministicFailuresStillSettleFailed:确定性内容事实仍结算
// FAILED(既有行为保持,红绿对照的另一面)——缺席(ErrDestinationMissing:
// 副本发布后消失)与摘要不符(在场但不是本轮拷贝的字节)是副本证据,
// 不是基础设施噪音。
func TestVerifyDeterministicFailuresStillSettleFailed(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("verify-deterministic", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.Coverage.Created != 2 {
		t.Fatalf("baseline run = %s %+v", p1.State, p1.Coverage)
	}

	// a.txt:副本发布后消失(verify 观察到缺席)。b.txt:verify 观察到
	// 内容原地漂移(摘要不符——可证坏)。
	f.ft.src.put("a.txt", "alpha-2")
	f.ft.src.put("b.txt", "bravo-2")
	f.ft.vanishOnVerify["a.txt"] = true
	f.ft.corruptOnVerify["b.txt"] = "corrupted-quietly"

	p2, err := passTransient(t, "RunSync (deterministic verify)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("deterministic-verify run: %v", err)
	}
	if p2.State != RunPartial || p2.Coverage.Updated != 2 || p2.Coverage.Failures != 2 {
		t.Fatalf("deterministic-verify run = %s %+v, want PARTIAL updated=2 failures=2", p2.State, p2.Coverage)
	}
	reasons := failureReasons(p2.Coverage)
	if reasons["data/a.txt"] != string(CodeDestinationMissing) {
		t.Fatalf("missing-copy reason = %q, want %s", reasons["data/a.txt"], CodeDestinationMissing)
	}
	if reasons["data/b.txt"] != ReasonDigestMismatch {
		t.Fatalf("digest-mismatch reason = %q, want %s", reasons["data/b.txt"], ReasonDigestMismatch)
	}

	// 两条都结算 FAILED:确定性内容事实照旧下判。
	items, _, _ := f.itemCounts(job)
	if row := items["data/a.txt"]; row.State != ItemFailed {
		t.Fatalf("vanished copy settled to %s, want FAILED", row.State)
	}
	if row := items["data/b.txt"]; row.State != ItemFailed {
		t.Fatalf("corrupted copy settled to %s, want FAILED", row.State)
	}
}
