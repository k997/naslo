package contentcore

// submit_ledger_bound_test.go — naslo-8gd6:backup/versions/snapshot/external
// 四个提交幂等账本逐主体有界。修复前 binding 只增不减,已认证主体换新幂
// 等键循环提交即线性刷大常驻内存(纯累积型弱 DoS;naslo-5y6b cancelLedger
// 同族同判定),且行体是整份应答视图,比 cancelLedger 的 uid 字符串大得多。
// 修复后单主体配额 128 FIFO 淘汰最老绑定,被淘汰键重走完整首次腿,其他
// 主体不受牵连(cancelLedger 钉测形状)。

import "testing"

// ledgerBoundKey 生成第 i 个互异幂等键(灌配额用)。
func ledgerBoundKey(i int) string { return "key-" + ledgerBoundItoa(i) }

func ledgerBoundItoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func TestBackupSubmitLedgerPerPrincipalBound(t *testing.T) {
	l := newBackupSubmitLedger()
	for i := 0; i < backupSubmitLedgerPerPrincipalBound+1; i++ {
		l.record("usr-a", ledgerBoundKey(i), backupRecord{reqHash: "h-" + ledgerBoundItoa(i)})
	}
	if _, ok := l.lookup("usr-a", ledgerBoundKey(0)); ok {
		t.Fatal("the oldest binding past the bound must be evicted")
	}
	if len(l.binding) != backupSubmitLedgerPerPrincipalBound {
		t.Fatalf("binding map must cap at the per-principal bound, got %d", len(l.binding))
	}
	// 主体 B 的绑定不受 A 的配额牵连。
	l.record("usr-b", "b-key", backupRecord{reqHash: "hb"})
	if _, ok := l.lookup("usr-b", "b-key"); !ok {
		t.Fatal("foreign principal binding lost")
	}
	// 同键重写不追加次序(幂等重放不烧配额),值原地更新。
	inPlace := l.order["usr-a"][0][len("usr-a\x00"):]
	before := len(l.order["usr-a"])
	l.record("usr-a", inPlace, backupRecord{reqHash: "h-rewritten"})
	if len(l.order["usr-a"]) != before {
		t.Fatalf("re-record of an in-place key must not grow the order queue: %d → %d", before, len(l.order["usr-a"]))
	}
	if rec, ok := l.lookup("usr-a", inPlace); !ok || rec.reqHash != "h-rewritten" {
		t.Fatalf("in-place re-record must update the value: %q %v", rec.reqHash, ok)
	}
}

func TestVersionsLedgerPerPrincipalBound(t *testing.T) {
	l := newVersionsLedger()
	for i := 0; i < versionsLedgerPerPrincipalBound+1; i++ {
		l.record("usr-a", ledgerBoundKey(i), versionsRecord{reqHash: "h-" + ledgerBoundItoa(i)})
	}
	if _, ok := l.lookup("usr-a", ledgerBoundKey(0)); ok {
		t.Fatal("the oldest binding past the bound must be evicted")
	}
	if len(l.binding) != versionsLedgerPerPrincipalBound {
		t.Fatalf("binding map must cap at the per-principal bound, got %d", len(l.binding))
	}
	// 主体 B 的绑定不受 A 的配额牵连。
	l.record("usr-b", "b-key", versionsRecord{reqHash: "hb"})
	if _, ok := l.lookup("usr-b", "b-key"); !ok {
		t.Fatal("foreign principal binding lost")
	}
	// 同键重写不追加次序(幂等重放不烧配额),值原地更新。
	inPlace := l.order["usr-a"][0][len("usr-a\x00"):]
	before := len(l.order["usr-a"])
	l.record("usr-a", inPlace, versionsRecord{reqHash: "h-rewritten"})
	if len(l.order["usr-a"]) != before {
		t.Fatalf("re-record of an in-place key must not grow the order queue: %d → %d", before, len(l.order["usr-a"]))
	}
	if rec, ok := l.lookup("usr-a", inPlace); !ok || rec.reqHash != "h-rewritten" {
		t.Fatalf("in-place re-record must update the value: %q %v", rec.reqHash, ok)
	}
}

func TestSnapshotLedgerPerPrincipalBound(t *testing.T) {
	l := newSnapshotLedger()
	for i := 0; i < snapshotLedgerPerPrincipalBound+1; i++ {
		l.record("usr-a", ledgerBoundKey(i), snapshotRecord{reqHash: "h-" + ledgerBoundItoa(i)})
	}
	if _, ok := l.lookup("usr-a", ledgerBoundKey(0)); ok {
		t.Fatal("the oldest binding past the bound must be evicted")
	}
	if len(l.binding) != snapshotLedgerPerPrincipalBound {
		t.Fatalf("binding map must cap at the per-principal bound, got %d", len(l.binding))
	}
	// 主体 B 的绑定不受 A 的配额牵连。
	l.record("usr-b", "b-key", snapshotRecord{reqHash: "hb"})
	if _, ok := l.lookup("usr-b", "b-key"); !ok {
		t.Fatal("foreign principal binding lost")
	}
	// 同键重写不追加次序(幂等重放不烧配额),值原地更新。
	inPlace := l.order["usr-a"][0][len("usr-a\x00"):]
	before := len(l.order["usr-a"])
	l.record("usr-a", inPlace, snapshotRecord{reqHash: "h-rewritten"})
	if len(l.order["usr-a"]) != before {
		t.Fatalf("re-record of an in-place key must not grow the order queue: %d → %d", before, len(l.order["usr-a"]))
	}
	if rec, ok := l.lookup("usr-a", inPlace); !ok || rec.reqHash != "h-rewritten" {
		t.Fatalf("in-place re-record must update the value: %q %v", rec.reqHash, ok)
	}
}

func TestExternalLedgerPerPrincipalBound(t *testing.T) {
	l := newExternalLedger()
	for i := 0; i < externalLedgerPerPrincipalBound+1; i++ {
		l.record("usr-a", ledgerBoundKey(i), externalRecord{reqHash: "h-" + ledgerBoundItoa(i)})
	}
	if _, ok := l.lookup("usr-a", ledgerBoundKey(0)); ok {
		t.Fatal("the oldest binding past the bound must be evicted")
	}
	if len(l.binding) != externalLedgerPerPrincipalBound {
		t.Fatalf("binding map must cap at the per-principal bound, got %d", len(l.binding))
	}
	// 主体 B 的绑定不受 A 的配额牵连。
	l.record("usr-b", "b-key", externalRecord{reqHash: "hb"})
	if _, ok := l.lookup("usr-b", "b-key"); !ok {
		t.Fatal("foreign principal binding lost")
	}
	// 同键重写不追加次序(幂等重放不烧配额),值原地更新。
	inPlace := l.order["usr-a"][0][len("usr-a\x00"):]
	before := len(l.order["usr-a"])
	l.record("usr-a", inPlace, externalRecord{reqHash: "h-rewritten"})
	if len(l.order["usr-a"]) != before {
		t.Fatalf("re-record of an in-place key must not grow the order queue: %d → %d", before, len(l.order["usr-a"]))
	}
	if rec, ok := l.lookup("usr-a", inPlace); !ok || rec.reqHash != "h-rewritten" {
		t.Fatalf("in-place re-record must update the value: %q %v", rec.reqHash, ok)
	}
}
