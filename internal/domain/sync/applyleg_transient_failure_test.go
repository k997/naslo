package sync

// naslo-0qsbp 场景钉测——apply 腿瞬态失败的世界零变化分类(im2w 只修了
// verify 腿,本票把同一分类推进到 apply 腿)。
//
// 现象 → apply 腿复制源 Read 拨号失败(syncsftp 看门狗击杀→DEPENDENCY_
// BLOCKED 纯瞬态,世界零变化)被结算成行 FAILED:FAILED 是已结算态,
// baselineTrustworthy 拒绝它——下一轮 legacy/双向计划器对「双侧在场但行
// 不可信」判 CONFLICT,且决议词汇无 SOURCE_WINS(KEEP_REMOTE 永久放弃
// 源版本、KEEP_BOTH 分叉文件名):一条网络抖动 = 该路径永久退出自动传播
// +人工 toil;quota OBSERVATION_STALE 同形(闸先于意图行与 durable 写,
// 证据失效也不是对行的判决)。
// 根因 → Read 失败点在一切端点/账本效果之前(世界零变化,旧基线仍真),
// 却被当成对行的内容证据下判;意图行(ITEM_PREPARED)还先于 Read 落账,
// 把行版本列毒化成未发生的传输。im2w 的修复只覆盖 verify 腿。
// 修复 → im2w 同款分类:apply 腿 Read 失败(正向与双向反向)与 quota
// OBSERVATION_STALE 保持行原状态,仅 run 级 PARTIAL 计数,下一轮从新鲜
// 扫描重新观察;意图行后置到读窗口成功之后(纯读失败不留在途意图);
// 写面失败(结局真不确定)与确定性超限 STORAGE_QUOTA_EXCEEDED 维持
// FAILED——分别由既有钉测 TestNX0569Leg1CorrectnessAdmittedCombinationHonestStates
// 的 P5 腿与 TestApplyQuotaRefusedUpdateSettlesExistingRow 钉住,本文件
// 不重复。
// 原则 → 同 im2w:结算态是账本对世界的判决,只有确定性证据能下判;
// 读不到证据 ≠ 证据不存在。

import (
	"context"
	"fmt"
	"testing"

	"naslo/internal/errs"
)

// TestApplyTransientReadFailureKeepsBaselineTrustworthy:legacy 任务基线
// run 后,单 item UPDATE 的复制源 Read 拨号失败(看门狗击杀的 typed
// DEPENDENCY_BLOCKED 形状)——run 终态 PARTIAL、行保持 SYNCED(修前红:
// 行被结算 FAILED)、零冲突行、目的端字节不动;瞬态清除后下一轮
// COMPLETED 自动收敛,待传的源变化照常传播。
func TestApplyTransientReadFailureKeepsBaselineTrustworthy(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("apply-transient", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.Coverage.Created != 2 {
		t.Fatalf("baseline run = %s %+v", p1.State, p1.Coverage)
	}

	// a.txt 源侧移动;其复制源 Read 被看门狗击杀(纯瞬态基础设施故障:
	// 既非缺席、也非内容证据)。b.txt 双侧未变。
	f.ft.src.put("a.txt", "alpha-2")
	f.ft.readErr["fs-src:a.txt"] = errs.E(errs.CodeDependencyBlocked,
		"syncsftp: session killed by the idle watchdog before the copy window opened")
	writes := f.writesTotal()
	p2, err := passTransient(t, "RunSync (transient apply read)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("transient-apply run: %v", err)
	}
	if p2.State != RunPartial || p2.Coverage.Updated != 0 || p2.Coverage.Failures != 1 {
		t.Fatalf("transient-apply run = %s %+v, want PARTIAL updated=0 failures=1", p2.State, p2.Coverage)
	}
	if reason := failureReasons(p2.Coverage)["data/a.txt"]; reason != string(errs.CodeDependencyBlocked) {
		t.Fatalf("failure reason = %q, want the typed infrastructure word %s", reason, errs.CodeDependencyBlocked)
	}
	if f.writesTotal() != writes {
		t.Fatal("a failed source read must not attempt any durable write")
	}

	// 账本行保持 SYNCED:读失败发生在一切效果之前,世界零变化——红面:
	// 修前代码把它结算 FAILED,基线被毒化成不可信行。
	items, _, open := f.itemCounts(job)
	if row := items["data/a.txt"]; row.State != ItemSynced {
		t.Fatalf("transient apply read failure settled the row to %s; the world-unchanged failure must keep the baseline row trustworthy", row.State)
	}
	if open != 0 {
		t.Fatalf("transient apply read failure must not open conflicts, got %d", open)
	}

	// 下一轮:瞬态清除,a.txt 的源变化照常传播(不是假冲突、不是重基线)
	// ——COMPLETED、零冲突行、目的端拿到 alpha-2。红面:被毒化的 FAILED
	// 行让 legacy 计划器判 CONFLICT,一轮假冲突进人工决议面。
	delete(f.ft.readErr, "fs-src:a.txt")
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Updated != 1 || p3.Coverage.Kept != 1 {
		t.Fatalf("follow-up run = %s %+v, want COMPLETED updated=1 kept=1 (auto-converged)", p3.State, p3.Coverage)
	}
	_, conflicts, open := f.itemCounts(job)
	if conflicts != 0 || open != 0 {
		t.Fatalf("follow-up conflicts=%d open=%d, want zero phantom conflict rows", conflicts, open)
	}
	if got := string(f.ft.dst.Files["a.txt"].Content); got != "alpha-2" {
		t.Fatalf("follow-up must propagate the pending source change, got %q", got)
	}
}

// TestTwoWayReverseTransientReadFailureKeepsBaselineTrustworthy:双向行2
// 反向传播(复制源 = 目的端,写面 = 源端)的 Read 拨号失败同形——行保持
// SYNCED(修前红:FAILED→下一轮假 CONFLICT),瞬态清除后反向传播照常
// 收敛到源端。
func TestTwoWayReverseTransientReadFailureKeepsBaselineTrustworthy(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("rev-transient", "data", "mirror", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "rev.txt", "stable-baseline")

	// 目的端独立变化 → 行2 反向传播;复制源 Read(读目的端)拨号失败。
	f.ft.dst.put("rev.txt", "changed-on-destination")
	f.ft.readErr["fs-dst:rev.txt"] = fmt.Errorf("dial tcp 203.0.113.7:22: connect: connection refused")
	writes := f.writesTotal()
	p2, err := passTransient(t, "RunSync (transient reverse read)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), job)
	})
	if err != nil {
		t.Fatalf("transient-reverse run: %v", err)
	}
	if p2.State != RunPartial || p2.Coverage.Updated != 0 || p2.Coverage.Failures != 1 {
		t.Fatalf("transient-reverse run = %s %+v, want PARTIAL updated=0 failures=1", p2.State, p2.Coverage)
	}
	if reason := failureReasons(p2.Coverage)["data/rev.txt"]; reason != string(errs.CodeInternal) {
		t.Fatalf("failure reason = %q, want the unclassified infrastructure word %s", reason, errs.CodeInternal)
	}
	if f.writesTotal() != writes {
		t.Fatal("a failed source read must not attempt any durable write")
	}
	items, _, open := f.itemCounts(job)
	if row := items["data/rev.txt"]; row.State != ItemSynced {
		t.Fatalf("transient reverse read failure settled the row to %s; the world-unchanged failure must keep the baseline row trustworthy", row.State)
	}
	if open != 0 {
		t.Fatalf("transient reverse read failure must not open conflicts, got %d", open)
	}

	// 瞬态清除:反向传播照常落地源端,COMPLETED 零冲突。
	delete(f.ft.readErr, "fs-dst:rev.txt")
	p3 := f.twowayRun(job)
	if p3.State != RunCompleted || p3.Coverage.Updated != 1 {
		t.Fatalf("follow-up reverse run = %s %+v, want COMPLETED updated=1 (auto-converged)", p3.State, p3.Coverage)
	}
	if got := string(f.ft.src.Files["rev.txt"].Content); got != "changed-on-destination" {
		t.Fatalf("follow-up must propagate the pending destination change to the source side, got %q", got)
	}
	_, conflicts, open := f.itemCounts(job)
	if conflicts != 0 || open != 0 {
		t.Fatalf("follow-up conflicts=%d open=%d, want zero phantom conflict rows", conflicts, open)
	}
}

// TestApplyQuotaObservationStaleKeepsExistingRow:闸的 OBSERVATION_STALE
// (证据失效,RetryRead 词)不是对行的判决——有基线行的 UPDATE 拒绝保持
// 行原状态(修前红:结算 FAILED→下一轮假 CONFLICT);确定性超限
// STORAGE_QUOTA_EXCEEDED 仍结算 FAILED(TestApplyQuotaRefusedUpdate-
// SettlesExistingRow 既有钉)。证据刷新(闸放行)后下一轮照常传播。
func TestApplyQuotaObservationStaleKeepsExistingRow(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createJob("quota-stale", "srcScope", "dstScope")
	f.ft.src.put("grow.bin", "v1")
	if res := f.run(job); res.State != RunCompleted {
		t.Fatalf("baseline run = %s (coverage %+v)", res.State, res.Coverage)
	}
	f.ft.src.put("grow.bin", "v2-longer-content")
	gate := &stubSyncQuotaGate{evalErr: errs.E(errs.CodeObservationStale,
		"sync-quota-test: quota evidence is stale; refusing to evaluate")}
	withSyncQuotaGate(t, gate)
	pathKey := PathKey(EndpointRef{StorageUID: "fs-src", Scope: "srcScope"}, "grow.bin")

	res := f.run(job)
	if res.State != RunPartial || res.Coverage.Failures != 1 {
		t.Fatalf("stale-evidence round = %s failures %d (coverage %+v), want PARTIAL failures=1",
			res.State, res.Coverage.Failures, res.Coverage)
	}
	if reason := failureReasons(res.Coverage)[pathKey]; reason != string(errs.CodeObservationStale) {
		t.Fatalf("failure reason = %q, want %s", reason, errs.CodeObservationStale)
	}
	items, _, open := f.itemCounts(job)
	if row := items[pathKey]; row.State != ItemSynced {
		t.Fatalf("stale-evidence refusal settled the row to %s; stale evidence is not a verdict, the row must stay trustworthy", row.State)
	}
	if open != 0 {
		t.Fatalf("stale-evidence refusal must not open conflicts, got %d", open)
	}
	if got := f.ft.dst.Files["grow.bin"]; got == nil || string(got.Content) != "v1" {
		t.Fatalf("destination changed despite the stale-evidence refusal: %+v", got)
	}

	// 证据刷新后(闸放行)下一轮照常传播,零冲突。
	gate.evalErr = nil
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Updated != 1 {
		t.Fatalf("follow-up run = %s %+v, want COMPLETED updated=1 (self-healed on fresh evidence)", p3.State, p3.Coverage)
	}
	_, conflicts, open := f.itemCounts(job)
	if conflicts != 0 || open != 0 {
		t.Fatalf("follow-up conflicts=%d open=%d, want zero phantom conflict rows", conflicts, open)
	}
}
