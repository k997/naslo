package sync

// digest_equal_keep_test.go — §8.2 矩阵行3 的红绿钉测(naslo-jbx 项8,
// d1a 票面:「双侧变化但 digest 相等仍 CONFLICT,应在 plan 加 digest 相等
// 即 KEEP+基线刷新」)。三腿:
//
//  1. 双侧独立变化、内容摘要相等 → KEEP(零传输)+ 基线刷新到当前对,
//     run COMPLETED、头推进;紧接一轮安静轮复现头(行稳定)。
//  2. 内容相等但枚举期证明不了(一侧扫描摘要缺席)→ 保持 CONFLICT
//     fail closed(NX-0425 边界不放松:内容级一致必须被证明)。
//  3. KEPT_REMOTE 行(源删除保留)之上源重现+目的端独立移动、内容相等
//     → 同一分支刷新到 SYNCED(收敛对如实记账)。

import (
	"testing"
)

// TestDigestEqualBothSidesChangedKeepsAndRefreshesBaseline 腿1:行3 落
// KEEP+基线刷新,绝不重复传输。
func TestDigestEqualBothSidesChangedKeepsAndRefreshesBaseline(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "one")
	job := f.createJob("eq", "eq", "eqd")

	// P1:可信基线(src v101 / dst v201 / 摘要 D("one"))。
	p1 := f.run(job)
	if p1.State != RunCompleted {
		t.Fatalf("P1 = %s", p1.State)
	}
	head1 := p1.BaselineHead

	// P2:双侧独立变化,内容逐字节一致(src v102 / dst v202 / 摘要
	// D("two"))——§8.2 行3:更新基线,无需重复传输。
	f.ft.src.put("a.txt", "two")
	f.ft.dst.put("a.txt", "two")
	writesBefore := f.writesTotal()
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Conflicts != 0 {
		t.Fatalf("P2 = %s %+v, want COMPLETED conflicts=0 (§8.2 row 3: equal content is not a conflict)", p2.State, p2.Coverage)
	}
	if p2.Coverage.Kept != 1 || p2.Coverage.Updated != 0 || p2.Coverage.Created != 0 {
		t.Fatalf("P2 coverage = %+v, want kept=1 updated=0 created=0 (no repeated transfer)", p2.Coverage)
	}
	if f.writesTotal() != writesBefore {
		t.Fatal("equal-content round must not write either endpoint")
	}
	f.assertDestBytes(map[string]string{"a.txt": "two"})

	// 基线刷新到当前对(证据是双侧扫描/重验摘要,不是旧呈现)。
	items, _, open := f.itemCounts(job)
	if open != 0 {
		t.Fatalf("P2 must leave no OPEN conflict, got %d", open)
	}
	row := items["eq/a.txt"]
	if row.State != ItemSynced ||
		row.SourceVersion != f.ft.src.Files["a.txt"].Version ||
		row.DestinationVersion != f.ft.dst.Files["a.txt"].Version ||
		row.LastTransferredHash != fakeDigest([]byte("two")) {
		t.Fatalf("P2 baseline row = %+v, want refreshed to the current verified pair (src %s / dst %s / digest %s)",
			row, f.ft.src.Files["a.txt"].Version, f.ft.dst.Files["a.txt"].Version, fakeDigest([]byte("two")))
	}

	// 头推进(已结算变化产生新头),紧接安静轮复现它。
	if p2.BaselineHead == "" || p2.BaselineHead == head1 {
		t.Fatalf("P2 head = %q, want a new head distinct from %q", p2.BaselineHead, head1)
	}
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Kept != 1 {
		t.Fatalf("P3 = %s %+v, want a quiet COMPLETED keep", p3.State, p3.Coverage)
	}
	if p3.BaselineHead != p2.BaselineHead {
		t.Fatalf("P3 head = %q, want reproduced %q", p3.BaselineHead, p2.BaselineHead)
	}
}

// TestDigestEqualUnprovableStaysConflict 腿2:枚举期一侧摘要缺席,内容
// 相等推不出证明——CONFLICT 保持(fail closed),绝不凭信任刷新基线。
func TestDigestEqualUnprovableStaysConflict(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "one")
	job := f.createJob("eq2", "eq2", "eq2d")

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s", p1.State)
	}
	f.ft.scanDigestOmit["fs-src:"+("a.txt")] = true
	f.ft.src.put("a.txt", "two")
	f.ft.dst.put("a.txt", "two")

	p2 := f.run(job)
	if p2.State != RunConflicted || p2.Coverage.Conflicts != 1 {
		t.Fatalf("P2 = %s %+v, want CONFLICTED conflicts=1 (content equality must be provable, not assumed)", p2.State, p2.Coverage)
	}
	_, _, open := f.itemCounts(job)
	if open != 1 {
		t.Fatalf("P2 must leave exactly one OPEN conflict, got %d", open)
	}
}

// TestDigestEqualRefreshesKeptRemoteRowToSynced 腿3:KEPT_REMOTE 行(源
// 删除时的保留)之上,源重现且目的端独立移动、内容相等——同一分支把
// 收敛对如实刷新为 SYNCED。
func TestDigestEqualRefreshesKeptRemoteRowToSynced(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("y.txt", "one")
	job := f.createJob("eq3", "eq3", "eq3d")

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s", p1.State)
	}
	delete(f.ft.src.Files, "y.txt")
	if p2 := f.run(job); p2.State != RunCompleted || p2.Coverage.KeptRemote != 1 {
		t.Fatalf("P2 = %s %+v, want COMPLETED keptRemote=1", p2.State, p2.Coverage)
	}

	// 源重现、目的端独立移动、内容一致:行(源侧还是删除前的幻影
	// version)与双侧当前事实都不同,但内容可证相等 → 刷新到 SYNCED。
	f.ft.src.put("y.txt", "two")
	f.ft.dst.put("y.txt", "two")
	p3 := f.run(job)
	if p3.State != RunCompleted || p3.Coverage.Conflicts != 0 || p3.Coverage.Kept != 1 {
		t.Fatalf("P3 = %s %+v, want COMPLETED kept=1 conflicts=0", p3.State, p3.Coverage)
	}
	items, _, open := f.itemCounts(job)
	if open != 0 {
		t.Fatalf("P3 must leave no OPEN conflict, got %d", open)
	}
	row := items["eq3/y.txt"]
	if row.State != ItemSynced ||
		row.SourceVersion != f.ft.src.Files["y.txt"].Version ||
		row.DestinationVersion != f.ft.dst.Files["y.txt"].Version {
		t.Fatalf("P3 row = %+v, want the converged pair re-baselined as SYNCED", row)
	}
	if p3.BaselineHead == "" {
		t.Fatal("P3 must commit a head")
	}
}
