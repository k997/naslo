package files

// guard_d13_test.go — D-13 零 item 守卫 + 受理面校验(旧仓 D-13 教训:
// MKDIR 计划项生成在源循环里,零 item 的计划 confirm 报 SUCCEEDED 而盘上
// 什么都没有 = 伪造成功)。naslo 落位:空批在受理时 typed 拒绝,绝不进
// queued;路径词汇与 kind 词汇同门拒绝;注册完整性有红例。

import (
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

func TestD13ZeroItemBatchRefusedAtAcceptance(t *testing.T) {
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx := t.Context()

	// D-13: an empty batch is refused with a typed error at acceptance —
	// it never reaches the queue.
	_, err = svc.Submit(ctx, BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Submit(empty batch) err = %v, want SCHEMA_INVALID (D-13 零 item 守卫)", err)
	}
	_, err = svc.Submit(ctx, BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice", Items: []Item{}})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Submit(nil items) err = %v, want SCHEMA_INVALID", err)
	}

	// Nothing was queued, and no evidence rows were booked: an accepted
	// batch must carry a step to run; a refused batch leaves no trace.
	ops, err := r.ListNonTerminal(ctx)
	if err != nil {
		t.Fatalf("ListNonTerminal: %v", err)
	}
	if len(ops) != 0 {
		t.Fatalf("queued operations after refusals = %d, want 0", len(ops))
	}
	var rows int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM file_op_items`).Scan(&rows)
	}); err != nil {
		t.Fatalf("count ledger rows: %v", err)
	}
	if rows != 0 {
		t.Fatalf("ledger rows after refusals = %d, want 0 (a refused batch must leave no evidence)", rows)
	}
}

func TestAcceptanceRejectsBadKindAndPaths(t *testing.T) {
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx := t.Context()

	cases := []struct {
		name string
		req  BatchRequest
		code errs.Code
	}{
		{"unknown kind", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: "files.rename", Principal: "a", Items: []Item{{Src: "x"}}}, errs.CodeSchemaInvalid},
		{"absolute src", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "a", Items: []Item{{Src: "/etc/passwd", Dst: "out/x"}}}, errs.CodeSchemaInvalid},
		{"parent traversal", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "a", Items: []Item{{Src: "../escape", Dst: "out/x"}}}, errs.CodeSchemaInvalid},
		{"staging namespace", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindDelete, Principal: "a", Items: []Item{{Src: stagingNamespace + "/x"}}}, errs.CodeSchemaInvalid},
		{"copy without dst", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "a", Items: []Item{{Src: "x"}}}, errs.CodeSchemaInvalid},
		{"delete with dst", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindDelete, Principal: "a", Items: []Item{{Src: "x", Dst: "y"}}}, errs.CodeSchemaInvalid},
		{"src equals dst", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindMove, Principal: "a", Items: []Item{{Src: "x", Dst: "x"}}}, errs.CodeSchemaInvalid},
		{"duplicate src", BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: KindDelete, Principal: "a", Items: []Item{{Src: "x"}, {Src: "x"}}}, errs.CodeSchemaInvalid},
		{"missing source on disk", BatchRequest{RootID: testRootID, Kind: KindDelete, Principal: "a", Items: []Item{{Src: "work/ghost.bin"}}}, errs.CodeNotFound},
	}
	for _, tc := range cases {
		_, err := svc.Submit(ctx, tc.req)
		if !errs.Is(err, tc.code) {
			t.Errorf("%s: Submit err = %v, want %s", tc.name, err, tc.code)
		}
	}
}
