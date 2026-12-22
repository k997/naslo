package sync

// mirror_probe_pin_test.go — 删除传播源端缺失重验的探针钉测(naslo-08ceh②,
// 引擎级):源端存在性提问必须走 Probe(存在性原语,零数据流),绝不打开
// 数据面读窗。修前该重验走 Read——「源端复现」腿把整个源文件先全量下载
// 进读窗再确定性放弃(NX-0471 只保证丢弃不泄漏,挡不住带宽与 scratch 被
// 无谓的全量读灌满);本文件以调用计数把「探针零读窗」钉成引擎契约。
//
// 修前红(两腿):探针计数为 0、源读计数 ≥ 1——存在性提问发生在数据面上。

import (
	"testing"
)

// TestMirrorDeleteProbeNeverOpensSourceWindow:源端可证缺席的删除候选——
// 重验恰好一次探针、零数据面源读,删除照常执行(正常删除行为不回归)。
func TestMirrorDeleteProbeNeverOpensSourceWindow(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)

	// P1 的复制读是合法数据面动作;计数面只关于删除轮的存在性提问。
	f.ft.probes = nil
	f.ft.sourceReads = nil

	// 源端删除:dst 独有对象成为删除候选;执行前重验源端缺失。
	delete(f.ft.src.Files, "a.txt")
	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	if p2.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("deletions executed = %d, want 1 (a provably absent source must not block the deletion)", p2.Coverage.DeletionsExecuted)
	}
	if _, ok := f.ft.dst.Files["a.txt"]; ok {
		t.Fatal("a.txt must be deleted at the destination")
	}
	if countOf(f.ft.probes, "fs-src:a.txt") != 1 {
		t.Fatalf("RED (naslo-08ceh): source-absence re-verification must probe exactly once, probes = %v", f.ft.probes)
	}
	if countOf(f.ft.sourceReads, "fs-src:a.txt") != 0 {
		t.Fatalf("RED (naslo-08ceh): the existence question must never open a data-plane window, source reads = %v", f.ft.sourceReads)
	}
}

// TestMirrorDeleteProbeSeesReappearedSourceWithoutDataPlane:「源端在扫描→
// 探针窗重新出现」腿(修前的「读成功即弃」场景)——探针答在场即跳过删除,
// 全程零数据面源读。修前该重验走 Read:整个复现文件先全量下载再弃,且
// 复现只能注入在 Read 时刻。
func TestMirrorDeleteProbeSeesReappearedSourceWithoutDataPlane(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createMirrorJob("mm", "data", "mirror", ModeMirrorMirror)

	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s, want COMPLETED", p1.State)
	}
	f.authorize(job)

	// P1 的复制读是合法数据面动作;计数面只关于删除轮的存在性提问。
	f.ft.probes = nil
	f.ft.sourceReads = nil

	// 源端在扫描窗删除、探针窗复现:删除前提失效,候选按保留处置。
	delete(f.ft.src.Files, "a.txt")
	f.ft.reappearOnProbe["fs-src:a.txt"] = true
	p2, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("P2: %v", err)
	}
	if p2.Coverage.DeletionsSkipped != 1 || p2.Coverage.DeletionsExecuted != 0 {
		t.Fatalf("deletion face = skipped %d executed %d, want 1/0 (a reappeared source lifts the deletion mandate)",
			p2.Coverage.DeletionsSkipped, p2.Coverage.DeletionsExecuted)
	}
	reasons := failureReasons(p2.Coverage)
	if reasons["data/a.txt"] != ReasonDeleteSourceReappeared {
		t.Fatalf("reappearance reason = %q, want %s", reasons["data/a.txt"], ReasonDeleteSourceReappeared)
	}
	if _, ok := f.ft.dst.Files["a.txt"]; !ok {
		t.Fatal("a reappeared source must keep the destination copy")
	}
	if countOf(f.ft.probes, "fs-src:a.txt") != 1 {
		t.Fatalf("RED (naslo-08ceh): the reappearance must be observed by the probe, probes = %v", f.ft.probes)
	}
	if countOf(f.ft.sourceReads, "fs-src:a.txt") != 0 {
		t.Fatalf("RED (naslo-08ceh): the reappeared source must not be downloaded for an existence question, source reads = %v", f.ft.sourceReads)
	}
}

// countOf 数 slice 中精确等于 want 的元素。
func countOf(xs []string, want string) int {
	n := 0
	for _, x := range xs {
		if x == want {
			n++
		}
	}
	return n
}
