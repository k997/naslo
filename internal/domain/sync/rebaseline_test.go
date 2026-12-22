package sync

// rebaseline_test.go — 显式重接纳(Rebaseline)的纪律钉。
//
//   - 上限腿(naslo-6wts):接纳集受 §5 tracked item 上限约束——超大树
//     的重接纳是「DELETE 全表 + 逐行 INSERT」的无界单写事务(NX-0537 修
//     的写面饥饿形态),超限 typed 拒绝且旧基线/头未被触动,用户裁剪
//     过滤词后重试。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestRebaselineRefusesOversizedAcceptanceSet:注入小限额 fixture
// (TrackedItemLimit 收缩缝)后,超出限额的接纳集被 typed 拒绝(checkTrackedItemLimit,
// 与 run 计划面同一纪律);拒绝先于任何写事务,旧基线行与头原样保留。
func TestRebaselineRefusesOversizedAcceptanceSet(t *testing.T) {
	f := newEngineFixture(t)
	f.eng = NewEngine(EngineDeps{DB: f.db, Transport: f.ft, TrackedItemLimit: 2})
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("rb-limit", "data", "mirror")

	p1 := f.run(job) // 1 item ≤ 2:基线与头落地
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED with a head", p1.State)
	}
	itemsBefore, _, _ := f.itemCounts(job)
	if len(itemsBefore) != 1 {
		t.Fatalf("fixture invariant: baseline rows = %d, want 1", len(itemsBefore))
	}

	// 目的端树长出限额之外(3 个接纳对象 > 2)。
	f.ft.dst.put("b.txt", "bravo")
	f.ft.dst.put("c.txt", "charlie")

	_, err := f.eng.Rebaseline(context.Background(), job)
	if err == nil {
		t.Fatal("rebaseline of an oversized acceptance set returned nil — the unbounded single write transaction was admitted")
	}
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("oversized rebaseline err = %v, want typed %s", err, errs.CodeInternal)
	}
	// 旧基线/头未被触动:拒绝先于任何写事务。
	if head, ok := f.latestHead(job); !ok || head.Head != p1.BaselineHead || head.Validity != HeadValid {
		t.Fatalf("head after the refusal = %+v (found=%v), want the untouched VALID %q",
			head, ok, p1.BaselineHead)
	}
	itemsAfter, _, _ := f.itemCounts(job)
	if len(itemsAfter) != len(itemsBefore) {
		t.Fatalf("baseline rows after the refusal = %d, want the untouched %d",
			len(itemsAfter), len(itemsBefore))
	}
}

// TestRebaselineRefusesWhenAnyDestinationReadFails(naslo-m9amb 裁决腿:部分
// 失败同拒):部分接纳语义升级为全有全无——任一在范围内目的端对象的验证过
// 重读失败 = 观察不完整,整个重确认 typed 拒绝。部分照落会把旧基线中被证明
// 过的行全表替换摧毁(一次瞬态故障 → 下一轮 N 条假冲突),且与 run 侧姿势
// 不一致(任一 verify 失败的 run 终态 PARTIAL、头不刷新)。
func TestRebaselineRefusesWhenAnyDestinationReadFails(t *testing.T) {
	f := newEngineFixture(t)
	f.eng = NewEngine(EngineDeps{DB: f.db, Transport: f.ft})
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("rb-partialreadfail", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED with a head", p1.State)
	}
	itemsBefore, _, _ := f.itemCounts(job)
	if len(itemsBefore) != 2 {
		t.Fatalf("fixture invariant: baseline rows = %d, want 2", len(itemsBefore))
	}

	// 两个接纳对象只有一个 Read 失败:观察仍不完整,同面拒绝。
	f.ft.readErr["fs-dst:b.txt"] = errors.New("sftp: connection reset by peer")

	_, err := f.eng.Rebaseline(context.Background(), job)
	if err == nil {
		t.Fatal("rebaseline with one destination read failing returned nil — a partially verified acceptance set was admitted as a VALID head")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("partial-read-failure rebaseline err = %v, want typed %s", err, errs.CodeDependencyBlocked)
	}
	if head, ok := f.latestHead(job); !ok || head.Head != p1.BaselineHead || head.Validity != HeadValid {
		t.Fatalf("head after the refusal = %+v (found=%v), want the untouched VALID %q",
			head, ok, p1.BaselineHead)
	}
	itemsAfter, _, _ := f.itemCounts(job)
	if len(itemsAfter) != len(itemsBefore) {
		t.Fatalf("baseline rows after the refusal = %d, want the untouched %d",
			len(itemsAfter), len(itemsBefore))
	}
}

// TestRebaselineAcceptsProvenVacuum(naslo-m9amb 裁决腿:真空合法):目的端
// 被完整枚举(Complete)且在范围对象为零——零读零失败是被证明的空集,空
// 接纳集落 VALID 头是正确的显式重确认,不是失败。与「读取失败拒绝」的分界
// 在证明,不在数量。
func TestRebaselineAcceptsProvenVacuum(t *testing.T) {
	f := newEngineFixture(t)
	f.eng = NewEngine(EngineDeps{DB: f.db, Transport: f.ft})
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("rb-vacuum", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED with a head", p1.State)
	}

	// 目的端真空:唯一对象消失,完整枚举为零条目(零读零失败)。
	delete(f.ft.dst.Files, "a.txt")

	res, err := f.eng.Rebaseline(context.Background(), job)
	if err != nil {
		t.Fatalf("rebaseline of a proven vacuum: %v", err)
	}
	if res.Accepted != 0 {
		t.Fatalf("vacuum rebaseline Accepted = %d, want 0", res.Accepted)
	}
	if head, ok := f.latestHead(job); !ok || head.Validity != HeadValid || head.Head == p1.BaselineHead {
		t.Fatalf("head after vacuum rebaseline = %+v (found=%v), want a fresh VALID head (superseded %q)",
			head, ok, p1.BaselineHead)
	}
	if res.SupersededHead != p1.BaselineHead {
		t.Fatalf("SupersededHead = %q, want %q", res.SupersededHead, p1.BaselineHead)
	}
	itemsAfter, _, _ := f.itemCounts(job)
	if len(itemsAfter) != 0 {
		t.Fatalf("baseline rows after vacuum rebaseline = %d, want 0", len(itemsAfter))
	}
}

// TestRebaselineRefusesWhenEveryDestinationReadFails(naslo-m9amb 探针,修前
// 红):逐接纳对象 Read 全部失败(dial-refused 远端形态)时,重确认的观察
// 不完整——绝不允许以空接纳集落 VALID 头(那会把「读不到」伪装成「已确认
// 空集」,摧毁全部被证明过的基线行,且后续轮次把未证明对象当无基线处置)。
// 期望:typed 拒绝,旧头/旧基线行保持调用前形状。
func TestRebaselineRefusesWhenEveryDestinationReadFails(t *testing.T) {
	f := newEngineFixture(t)
	f.eng = NewEngine(EngineDeps{DB: f.db, Transport: f.ft})
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("rb-allreadfail", "data", "mirror")

	p1 := f.run(job) // 基线与头落地
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED with a head", p1.State)
	}
	itemsBefore, _, _ := f.itemCounts(job)
	if len(itemsBefore) != 1 {
		t.Fatalf("fixture invariant: baseline rows = %d, want 1", len(itemsBefore))
	}

	// 目的端每个接纳对象的 Read 都失败(基础设施拒绝,非 typed 传输词)。
	f.ft.readErr["fs-dst:a.txt"] = errors.New("dial tcp 10.0.0.9:22: connect: connection refused")

	_, err := f.eng.Rebaseline(context.Background(), job)
	if err == nil {
		t.Fatal("rebaseline with every destination read failing returned nil — an unverified empty acceptance set was admitted as a VALID head")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("all-reads-fail rebaseline err = %v, want typed %s", err, errs.CodeDependencyBlocked)
	}
	// 世界保持调用前形状:旧头未被动过(仍是 VALID 的旧头),基线行原样。
	if head, ok := f.latestHead(job); !ok || head.Head != p1.BaselineHead || head.Validity != HeadValid {
		t.Fatalf("head after the refusal = %+v (found=%v), want the untouched VALID %q",
			head, ok, p1.BaselineHead)
	}
	itemsAfter, _, _ := f.itemCounts(job)
	if len(itemsAfter) != len(itemsBefore) {
		t.Fatalf("baseline rows after the refusal = %d, want the untouched %d",
			len(itemsAfter), len(itemsBefore))
	}
}

// TestRebaselineDisclosesSourceDestinationDivergence(naslo-pyhq4,修前红):
// 双侧分歧对——目的端内容被人工重写(远端 NAS 重刷后的人工编辑),源也
// 各自移动——Rebaseline 接纳目的端内容后,「源在场但 digest≠接纳内容」的
// 行 sourceVersion 落空串、State=ItemSynced,下一轮 run 走 ActionUpdate 且
// 围栏(钉在接纳版本上)必然通过:源字节静默覆盖刚被接纳的目的端内容,
// 无 CONFLICT、无冲突副本、报告只是常规 Updated。最小修复(低限度):接纳
// 循环对分歧计数,RebaselineResult+审计 detail 携带 divergentCount(及有界
// 样本)——操作员至少能从结果与审计预知「重确认收进了分歧」。
//
// 红的形状:修前结果与审计都不携带任何分歧披露(审计 sync.baseline.confirm
// 的 details_json 无 divergent_count 键)。语义裁决项(分歧行落 KEPT_REMOTE
// 或要求显式选择)属产品裁决,本票不动,run 后目的端内容的去向(源覆盖)
// 按现状如实钉住,留待裁决时以本钉测为基线改语义。
func TestRebaselineDisclosesSourceDestinationDivergence(t *testing.T) {
	f := newEngineFixture(t)
	f.eng = NewEngine(EngineDeps{DB: f.db, Transport: f.ft})
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("same.txt", "identical")
	job := f.createJob("rb-divergence", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted || p1.BaselineHead == "" {
		t.Fatalf("baseline run = %s, want COMPLETED with a head", p1.State)
	}

	// 双侧分歧对:a.txt 目的端被人工重写(接纳对象),源同步前移。
	f.ft.dst.put("a.txt", "human-edit")
	f.ft.src.put("a.txt", "source-new")
	// same.txt 不动:源 Verify 摘要与接纳内容相等 → 源版本照常 pin,绝不入
	// 分歧计数(一致对象零误报的对照腿)。

	res, err := f.eng.Rebaseline(context.Background(), job)
	if err != nil {
		t.Fatalf("rebaseline of a two-sided divergence: %v", err)
	}
	if res.Accepted != 2 {
		t.Fatalf("Accepted = %d, want both destination objects", res.Accepted)
	}

	// 分歧披露:结果与审计都必须携带 divergentCount(+有界样本)。
	if res.Divergent != 1 {
		t.Fatalf("RED (naslo-pyhq4): RebaselineResult.Divergent = %d, want exactly the divergent pair (zero false positives on the consistent object)", res.Divergent)
	}
	if len(res.DivergentSample) != 1 || res.DivergentSample[0] != "a.txt" {
		t.Fatalf("RED (naslo-pyhq4): DivergentSample = %v, want [a.txt]", res.DivergentSample)
	}
	_, _, _, details := readSyncAudit(t, f, auditActionSyncBaselineConfirm, job)
	if !strings.Contains(details, `"divergent_count":"1"`) {
		t.Fatalf("RED (naslo-pyhq4): the baseline-confirm audit event carries no divergence disclosure: %s", details)
	}
	if !strings.Contains(details, "a.txt") {
		t.Fatalf("RED (naslo-pyhq4): the audit divergence sample must name the divergent object: %s", details)
	}

	// run 的去向按现状如实钉住(语义裁决不动):接纳的分歧内容被源静默
	// 覆盖——无 CONFLICT、无冲突副本,报告只是常规 Updated;披露
	// (上面的 divergentCount)是本票修的唯一防线。一致对象零重写。
	p2 := f.run(job)
	if p2.State != RunCompleted {
		t.Fatalf("post-rebaseline run = %s, want COMPLETED", p2.State)
	}
	if p2.Coverage.Updated != 1 || p2.Coverage.Conflicts != 0 {
		t.Fatalf("post-rebaseline run coverage = %+v, want exactly the divergent item Updated with no conflict rows (the silent-overwrite fate the disclosure must warn about)", p2.Coverage)
	}
	f.assertDestBytes(map[string]string{
		"a.txt":    "source-new", // 分歧内容被源覆盖(现状语义,裁决留痕)
		"same.txt": "identical",  // 一致对象零扰动
	})
}
