package files

import (
	"errors"
	"fmt"
	"testing"
)

// naslo-lg7w: the result projection's buckets are EXCLUSIVE — one item
// lands in exactly one of Done/Failed/Unresolved/Pending. A
// PERMISSION_DENIED PENDING item used to count in BOTH Pending and
// Unresolved, so the wire fact could claim Done+Failed+Unresolved+Pending
// > Total.
func TestProjectResultCountsAreMutuallyExclusive(t *testing.T) {
	items := []ItemRecord{
		{BatchUID: "u1", Seq: 1, SrcRel: "a", State: StateDone},
		{BatchUID: "u1", Seq: 2, SrcRel: "b", State: StateFailed, ErrorCode: CodePermissionDenied},
		{BatchUID: "u1", Seq: 3, SrcRel: "c", State: StateUnresolved, ErrorCode: CodePermissionDenied},
		{BatchUID: "u1", Seq: 4, SrcRel: "d", State: StatePending, ErrorCode: CodePermissionDenied},
		{BatchUID: "u1", Seq: 5, SrcRel: "e", State: StatePending},
	}
	res := projectResult("u1", "copy", items, nil)
	if got := res.Done + res.Failed + res.Unresolved + res.Pending; got != res.Total {
		t.Fatalf("buckets overlap: Done+Failed+Unresolved+Pending = %d, Total = %d (res=%+v)", got, res.Total, res)
	}
	// The denied PENDING item is an authorization fact: it belongs to the
	// Unresolved bucket alone (the resume-not-authorized read), never to
	// both.
	if res.Unresolved != 2 || res.Pending != 1 {
		t.Fatalf("denied pending item must be Unresolved-only: Unresolved=%d Pending=%d", res.Unresolved, res.Pending)
	}
}

// naslo-7c46i: unresolved 投影截断必须携带与 failed 同款的 wire 标志——
// 「恰 100 条未决」与「已截断」在消费面不可混同(计数不截断,只能靠
// Unresolved 与 len 差值反推不是契约)。
func TestProjectResultUnresolvedTruncationFlag(t *testing.T) {
	items := make([]ItemRecord, 0, 150)
	for i := 1; i <= 150; i++ {
		items = append(items, ItemRecord{BatchUID: "u1", Seq: i,
			SrcRel: fmt.Sprintf("f%03d", i), State: StateUnresolved, ErrorCode: CodePermissionDenied})
	}
	res := projectResult("u1", "copy", items, nil)
	if res.Unresolved != 150 {
		t.Fatalf("count truncated: Unresolved = %d, want 150", res.Unresolved)
	}
	if len(res.UnresolvedItems) != 100 || !res.UnresolvedItemsTruncated {
		t.Fatalf("projection = %d items, truncated=%v; want 100 + flag", len(res.UnresolvedItems), res.UnresolvedItemsTruncated)
	}
	// 恰好 100 条:不截断,标志不置位。
	exact := items[:100]
	res2 := projectResult("u1", "copy", exact, nil)
	if len(res2.UnresolvedItems) != 100 || res2.UnresolvedItemsTruncated {
		t.Fatalf("exact-100 projection must not flag truncation: %d/%v", len(res2.UnresolvedItems), res2.UnresolvedItemsTruncated)
	}
}

// naslo-dfyv: the json-extension detector must match the json1 functions
// this package actually uses (json_extract), never a different missing
// function (a schema drift or a typo'd query must fail loudly, not be
// swallowed into "boot prune skipped").
func TestIsJSONUnsupportedOnlyMatchesTheJSONExtension(t *testing.T) {
	if !isJSONUnsupported(errors.New(`no such function: json_extract`)) {
		t.Fatal("the json1 extension shape must be recognized")
	}
	if isJSONUnsupported(errors.New(`no such function: some_other_fn`)) {
		t.Fatal("a different missing function must not be swallowed as json-unsupported")
	}
	if isJSONUnsupported(nil) {
		t.Fatal("nil is never json-unsupported")
	}
}
