package sync

// quota_gate_test.go — sync 写面配额闸钉测(naslo-hyrb;闸装载/归因的
// 装配半边在 cmd/nasd,判定半边在 storage/quota_test.go):
//   - applyItem 受理腿:闸拒绝先于意图行与 durable 写——目的端零字节、
//     无账本残留(首轮 CREATE 无基线行,拒绝只入 coverage 失败投影,
//     不落任何 sync_items 行),item 失败 reason = typed 码,run 终态
//     PARTIAL(其余 item 不受牵连,确定性失败不升级成 run 错误);
//   - 闸输入逐字:写目标端点 selector、端点 rel、声明量 = 扫描钉扎的
//     复制源尺寸;
//   - 双向反向传播腿(WriteSide=SideSource)按源端判定、声明量取目的
//     端(复制源)尺寸;
//   - 删除/保留项零闸(删除侧不增长 scope,files delete-only 批零闸
//     同裁决)。
//
// 闸的 nil 直通腿由全套既有引擎测试背书(它们都跑在未装配闸的缺省上)。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// stubSyncQuotaGate 记录闸输入并按 evalErr 拒绝(测试替身;files 的
// stubQuotaGate 同款纪律——放行是看得见的选择,不是缺省行为)。
type stubSyncQuotaGate struct {
	evalErr error
	seen    []syncQuotaCall
}

type syncQuotaCall struct {
	dest           EndpointSelector
	rel            string
	requestedBytes int64
}

func (g *stubSyncQuotaGate) EvaluateWrite(_ context.Context, dest EndpointSelector, rel string, requestedBytes int64) error {
	g.seen = append(g.seen, syncQuotaCall{dest: dest, rel: rel, requestedBytes: requestedBytes})
	return g.evalErr
}

// withSyncQuotaGate 装配替身闸并在测试收尾拆线(包级缝,save/restore)。
func withSyncQuotaGate(t *testing.T, g *stubSyncQuotaGate) {
	t.Helper()
	prev := quotaGate
	quotaGate = g
	t.Cleanup(func() { quotaGate = prev })
}

// syncQuotaExceededRefusal 复刻 storage 域闸的 typed 超限拒绝形状(码值
// 逐字对齐 storage.CodeStorageQuotaExceeded;files 的 quotaExceededRefusal
// 同款)。
func syncQuotaExceededRefusal() error {
	return errs.E(errs.Code("STORAGE_QUOTA_EXCEEDED"),
		"sync-quota-test: storage quota exceeded; refusing the write")
}

// TestApplyQuotaRefusalFailsItemWithZeroWrite 钉受理腿(naslo-hyrb):
// 超限 typed 拒绝——目的端零字节、零账本残留(先于意图行)、item 失败
// reason = STORAGE_QUOTA_EXCEEDED、run 终态 PARTIAL。
func TestApplyQuotaRefusalFailsItemWithZeroWrite(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createJob("quota-refused", "srcScope", "dstScope")
	f.ft.src.put("blocked.bin", "over-the-limit-bytes")
	gate := &stubSyncQuotaGate{evalErr: syncQuotaExceededRefusal()}
	withSyncQuotaGate(t, gate)

	res := f.run(job)
	if res.State != RunPartial {
		t.Fatalf("run under refused gate = %s, want PARTIAL (coverage %+v)", res.State, res.Coverage)
	}
	if res.Coverage.Failures != 1 {
		t.Fatalf("failures = %d, want 1 (coverage %+v)", res.Coverage.Failures, res.Coverage)
	}
	if len(res.Coverage.FailedItems) != 1 || res.Coverage.FailedItems[0].Reason != "STORAGE_QUOTA_EXCEEDED" {
		t.Fatalf("failed items = %+v, want one STORAGE_QUOTA_EXCEEDED", res.Coverage.FailedItems)
	}
	// 目的端零字节:拒绝先于 durable 写。
	if len(f.ft.dst.Files) != 0 {
		t.Fatalf("destination wrote despite the refused gate: %v", f.ft.dst.Files)
	}
	// 零账本残留:受理闸先于意图行(ITEM_PREPARED)与基线行。
	if items, _, _ := f.itemCounts(job); len(items) != 0 {
		t.Fatalf("refused item left %d ledger rows, want 0", len(items))
	}
	// 闸输入逐字:目的端点 selector、端点 rel、声明量 = 源尺寸。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1: %+v", len(gate.seen), gate.seen)
	}
	c := gate.seen[0]
	if c.dest.StorageUID != "fs-dst" || c.dest.Scope != "dstScope" || c.rel != "blocked.bin" ||
		c.requestedBytes != int64(len("over-the-limit-bytes")) {
		t.Fatalf("gate input = %+v, want fs-dst/dstScope blocked.bin bytes %d",
			c, len("over-the-limit-bytes"))
	}
}

// TestApplyQuotaGateAllowsWriteThrough 钉放行腿:放行时写入照常落地,
// 基线照常提交。
func TestApplyQuotaGateAllowsWriteThrough(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createJob("quota-allowed", "srcScope", "dstScope")
	f.ft.src.put("ok.bin", "payload")
	gate := &stubSyncQuotaGate{}
	withSyncQuotaGate(t, gate)

	res := f.run(job)
	if res.State != RunCompleted {
		t.Fatalf("run under allowing gate = %s (coverage %+v)", res.State, res.Coverage)
	}
	if f.ft.dst.Files["ok.bin"] == nil {
		t.Fatal("allowing gate must let the write land")
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
}

// TestApplyQuotaRefusedUpdateSettlesExistingRow 钉有基线行的形状:UPDATE
// 拒绝把既有账本行结算 FAILED(不是留 PREPARED),下一轮可重新判定。
func TestApplyQuotaRefusedUpdateSettlesExistingRow(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createJob("quota-update", "srcScope", "dstScope")
	f.ft.src.put("grow.bin", "v1")
	if res := f.run(job); res.State != RunCompleted {
		t.Fatalf("baseline run = %s (coverage %+v)", res.State, res.Coverage)
	}
	f.ft.src.put("grow.bin", "v2-longer-content")
	gate := &stubSyncQuotaGate{evalErr: syncQuotaExceededRefusal()}
	withSyncQuotaGate(t, gate)

	res := f.run(job)
	if res.State != RunPartial || res.Coverage.Failures != 1 {
		t.Fatalf("update round under refused gate = %s failures %d (coverage %+v)",
			res.State, res.Coverage.Failures, res.Coverage)
	}
	items, _, _ := f.itemCounts(job)
	row, ok := items[PathKey(EndpointRef{StorageUID: "fs-src", Scope: "srcScope"}, "grow.bin")]
	if !ok {
		t.Fatalf("update item has no ledger row: %+v", items)
	}
	if row.State != ItemFailed {
		t.Fatalf("refused update row state = %s, want FAILED (never left PREPARED)", row.State)
	}
	if got := f.ft.dst.Files["grow.bin"]; got == nil || string(got.Content) != "v1" {
		t.Fatalf("destination changed despite the refused gate: %+v", got)
	}
}

// TestApplyQuotaReverseLegGatesSourceSide 钉双向反向传播腿(naslo-hyrb):
// 写面是源端——闸按源端 selector 判定,声明量取复制源(目的端)尺寸。
func TestApplyQuotaReverseLegGatesSourceSide(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("quota-reverse", "srcScope", "dstScope", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "rev.txt", "stable-baseline")
	f.ft.dst.put("rev.txt", "changed-on-destination")
	gate := &stubSyncQuotaGate{}
	withSyncQuotaGate(t, gate)

	res := f.twowayRun(job)
	if res.State != RunCompleted {
		t.Fatalf("reverse run = %s (coverage %+v)", res.State, res.Coverage)
	}
	if f.ft.src.Files["rev.txt"] == nil {
		t.Fatal("reverse propagation must land on the source side")
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1: %+v", len(gate.seen), gate.seen)
	}
	c := gate.seen[0]
	if c.dest.StorageUID != "fs-src" || c.dest.Scope != "srcScope" ||
		c.rel != "rev.txt" || c.requestedBytes != int64(len("changed-on-destination")) {
		t.Fatalf("reverse gate input = %+v, want fs-src/srcScope rev.txt bytes %d",
			c, len("changed-on-destination"))
	}
}

// TestApplyQuotaReverseCreateLegGatesSourceSide 钉无基线反向 CREATE 腿
// (naslo-7dqe):双向第二遍计划(目的端独有、无可信基线)的加法反向传播
// 写源端,声明量 = 复制源(目的端)尺寸——plannedItem 不得漏带 DestSize
// (漏带 = 以 0 字节申报,写面配额被该写入类系统性绕过)。
func TestApplyQuotaReverseCreateLegGatesSourceSide(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createTwoWayJob("quota-rev-create", "srcScope", "dstScope", DeleteKEEP_REMOTE)
	f.establishTwoWay(job, "base.txt", "stable") // 基线只覆盖 base.txt
	f.ft.dst.put("dstonly.bin", "destination-only-bytes")
	gate := &stubSyncQuotaGate{}
	withSyncQuotaGate(t, gate)

	res := f.twowayRun(job)
	if res.State != RunCompleted {
		t.Fatalf("reverse-create run = %s (coverage %+v)", res.State, res.Coverage)
	}
	if f.ft.src.Files["dstonly.bin"] == nil {
		t.Fatal("additive reverse propagation must land on the source side")
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1: %+v", len(gate.seen), gate.seen)
	}
	c := gate.seen[0]
	if c.dest.StorageUID != "fs-src" || c.dest.Scope != "srcScope" ||
		c.rel != "dstonly.bin" || c.requestedBytes != int64(len("destination-only-bytes")) {
		t.Fatalf("reverse-create gate input = %+v, want fs-src/srcScope dstonly.bin bytes %d",
			c, len("destination-only-bytes"))
	}
}

// TestApplyQuotaSkipsKeepRemote 钉入口盘点裁决之一:KEPT_REMOTE 不是
// 增长写入,零闸(仅更新镜像轮次)。
func TestApplyQuotaSkipsKeepRemote(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("keep.bin", "payload")
	job := f.createMirrorJob("quota-keep", "srcScope", "dstScope", ModeMirrorUpdate)
	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("baseline run = %s (coverage %+v)", p1.State, p1.Coverage)
	}
	gate := &stubSyncQuotaGate{}
	withSyncQuotaGate(t, gate)
	delete(f.ft.src.Files, "keep.bin")
	f.ft.dst.put("dstonly.bin", "survivor")

	res := f.run(job)
	if res.Coverage.KeptRemote != 2 {
		t.Fatalf("kept-remote round coverage = %+v, want 2 kept", res.Coverage)
	}
	if len(gate.seen) != 0 {
		t.Fatalf("kept-remote round loaded the gate: %+v", gate.seen)
	}
}

// TestApplyQuotaSkipsDeletion 钉入口盘点裁决之二:已授权镜像删除轮次的
// DELETE 不是增长写入,零闸(files delete-only 批零闸同裁决)。
func TestApplyQuotaSkipsDeletion(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("keep.bin", "payload")
	job := f.createMirrorJob("quota-del", "srcScope", "dstScope", ModeMirrorMirror)
	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("baseline run = %s (coverage %+v)", p1.State, p1.Coverage)
	}
	f.authorize(job)
	delete(f.ft.src.Files, "keep.bin")
	gate := &stubSyncQuotaGate{}
	withSyncQuotaGate(t, gate)

	res, err := f.mirrorRun(job)
	if err != nil {
		t.Fatalf("deletion round: %v", err)
	}
	if res.Coverage.DeletionsExecuted != 1 {
		t.Fatalf("deletion round executed %d deletions, want 1 (coverage %+v)",
			res.Coverage.DeletionsExecuted, res.Coverage)
	}
	if len(gate.seen) != 0 {
		t.Fatalf("deletion round loaded the gate: %+v", gate.seen)
	}
}
