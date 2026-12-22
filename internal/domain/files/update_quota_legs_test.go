//go:build linux

package files

// update_quota_legs_test.go — naslo 配额双腿钉测(code-review 2026-11-18):
// 条件覆盖写的 settleQuota 只许走写后观察腿(quotaRecordWriteUsage)——
// 装配层的 RecordWriteUsage 实现内部已把 USER 层台账记入(quota_wiring.go
// 的 bookUserLedger),外层再调 quotaBookWriteUsage 会同额双记;USER 台账
// 无收敛腿,双记即永久虚增,配额用户被提前 STORAGE_QUOTA_EXCEEDED 误拒。
// 本钉测以同时实现两接口的替身闸钉死:效果落地路径(成功/UNCERTAIN 共用
// 同一 settleQuota 闭包)外层记账腿必须零调用;干净拒绝零结算。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// ledgerProbeGate 同时实现 QuotaGate 与 QuotaLedgerGate,分别记录两腿的
// 调用次数与最后输入(stubQuotaGate 只实现观察腿,观察不到外层记账腿)。
type ledgerProbeGate struct {
	recordCalls int
	bookCalls   int
	lastRecord  QuotaWrite
	lastBook    QuotaWrite
}

func (g *ledgerProbeGate) EvaluateWrite(context.Context, QuotaWrite) error { return nil }

func (g *ledgerProbeGate) RecordWriteUsage(_ context.Context, w QuotaWrite) {
	g.recordCalls++
	g.lastRecord = w
}

func (g *ledgerProbeGate) BookWriteFaceUsage(_ context.Context, w QuotaWrite) {
	g.bookCalls++
	g.lastBook = w
}

// TestUpdateFileSettlesQuotaSingleLeg:干净拒绝(版本漂移,效果未落)零结
// 算;成功覆盖写恰走一次观察腿,外层记账腿零调用;观察腿输入携带会话主
// 体与请求字节(装配层在此腿内记 USER 台账)。
func TestUpdateFileSettlesQuotaSingleLeg(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "notes/todo.md", "old body")
	stale := f.identity(t, "notes/todo.md")
	// 外部移动身份,使 stale 过期:随后的条件覆盖写必须 typed 拒绝且零结算。
	f.writeRel(t, "notes/todo.md", "externally replaced\n")

	gate := &ledgerProbeGate{}
	withQuotaGate(t, gate)

	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "notes/todo.md",
		[]byte("must not land\n"), &stale); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale expect: err = %v, want typed VERSION_CONFLICT", err)
	}
	if gate.recordCalls != 0 || gate.bookCalls != 0 {
		t.Fatalf("clean refusal settled quota: record=%d book=%d, want zero (nothing landed)",
			gate.recordCalls, gate.bookCalls)
	}

	fresh := f.identity(t, "notes/todo.md")
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "notes/todo.md",
		[]byte("new body\n"), &fresh); err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	if gate.recordCalls != 1 {
		t.Fatalf("RecordWriteUsage calls = %d, want exactly 1 (the single settle leg)", gate.recordCalls)
	}
	if gate.bookCalls != 0 {
		t.Fatalf("BookWriteFaceUsage calls = %d, want 0 — the outer ledger call double-books the USER ledger (RecordWriteUsage already books inside the assembly); last=%+v",
			gate.bookCalls, gate.lastBook)
	}
	if gate.lastRecord.Principal != "alice" {
		t.Fatalf("settle leg principal = %q, want the session principal", gate.lastRecord.Principal)
	}
	if gate.lastRecord.RequestedBytes != int64(len("new body\n")) {
		t.Fatalf("settle leg requested = %d, want %d", gate.lastRecord.RequestedBytes, len("new body\n"))
	}
}
