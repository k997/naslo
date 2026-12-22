//go:build linux

package files

// upload_dmrk_test.go — naslo-dmrk 钉测:Commit 的 AckCommit 台账错误臂。
//
// 修前:发布 rename + 双目录 fsync 已全部落地(效果可见),AckCommit 的
// Mutate 失败(磁盘满/库忙)直接 return 裸错误——与 !won CAS 臂
// (upload_service.go:875-883)是同一世界状态,却呈现裸 500;会话滞留
// ACTIVE + publish_intent,运行期无任何腿再触碰(Reconcile 仅启动时运
// 行,uploadSweepLoop 不重导 intent 会话),Abort 拒绝(publish window),
// 配额预留悬挂。修后:err 臂与 !won 臂同形——markUncertain 落
// COMMIT_UNCERTAIN(intent 清除、目标身份回执、证据行),返回
// CodeOperationUncertain,裁决 CONFIRM 可结算。
//
// 注入:upload 夹具的 wrapped write face——BeforeCommitAck 缝(全 fsync
// 完成、rename 成功、恰在 ACK 前)武装「下一次 Mutate 必败」,失败的那次
// 恰是 AckCommit 的事务。

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// ackFailFace wraps the real control store: once armed, the NEXT Mutate
// fails with a bare store error (the AckCommit transaction's disk-full/busy
// shape — no typed code, exactly the world the err arm must classify). It
// implements writeFace (Read rides the embedded *sqlite.DB).
type ackFailFace struct {
	*sqlite.DB
	failNext bool
}

func (f *ackFailFace) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if f.failNext {
		f.failNext = false
		return errors.New("injected store failure inside the commit-ack transaction (no writable pages left)")
	}
	return f.DB.Mutate(ctx, fn)
}

// TestDmrkAckCommitLedgerFailureSettlesCommitUncertain — AckCommit 事务失败
// 注入:效果已可见、ACK 未落账。断言:返回 CodeOperationUncertain(修前:
// 裸 500 错误)、会话行迁 COMMIT_UNCERTAIN(intent 清为 MarkUncertain 语义、
// 目标身份回执、证据行)、预留悬挂不判、adjudicate CONFIRM 可结算。
func TestDmrkAckCommitLedgerFailureSettlesCommitUncertain(t *testing.T) {
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	face := &ackFailFace{DB: db}
	svc, err := NewUploadServiceOn(face, UploadConfig{
		Roots:      mapRootResolver{testRootID: root},
		Authorizer: allowAllAuthorizer{},
		Hooks: UploadHooks{BeforeCommitAck: func(string) error {
			face.failNext = true // the classified crash point: everything durable landed, only the ack remains
			return nil
		}},
	})
	if err != nil {
		t.Fatalf("NewUploadServiceOn: %v", err)
	}
	f := &uploadFixture{t: t, svc: svc, db: db, root: root, staging: filepath.Join(root, stagingNamespace)}
	ctx := context.Background()
	content := []byte("published-but-ack-ledger-failed")
	u := f.create(t, "alice", "dmrk/ack.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)

	res, cerr := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: r.Revision})
	wantUploadCode(t, cerr, errs.CodeOperationUncertain)
	if res.State != UploadStateCommitUncertain || !res.Uncertain {
		t.Fatalf("commit result = %+v, want COMMIT_UNCERTAIN/uncertain", res)
	}
	// The publish effect is visible with the right bytes (rename + fsyncs landed).
	if got := f.readFile("dmrk/ack.bin"); got != string(content) {
		t.Fatalf("published bytes = %q, want the chunked content", got)
	}
	// The session row moved to COMMIT_UNCERTAIN — MarkUncertain semantics:
	// intent cleared, target identity receipt recorded, evidence present
	// (修前:滞留 ACTIVE + publish_intent 直至重启).
	s := f.get(t, "alice", u.UID)
	if s.State != UploadStateCommitUncertain {
		t.Fatalf("session state = %s, want COMMIT_UNCERTAIN", s.State)
	}
	if s.PublishIntent {
		t.Fatal("the publish receipt survived into the uncertain state")
	}
	if s.LastCode != "COMMIT_UNCERTAIN" || s.LastReason == "" {
		t.Fatalf("missing evidence on the uncertain session: %+v", s)
	}
	if !s.HasTargetIdentity {
		t.Fatal("the target identity receipt was not recorded")
	}
	// The reservation stays held while uncertain (not consumed, not released).
	if q, _, _ := newUploadLedger(f.db).Quota(ctx, "alice"); q.ReservedBytes != int64(len(content)) || q.UsedBytes != 0 {
		t.Fatalf("quota during the uncertain window: %+v", q)
	}
	// 不二次覆盖: a second commit refuses; the published object stays.
	before, oerr := os.Lstat(f.targetPath("dmrk/ack.bin"))
	if oerr != nil {
		t.Fatal(oerr)
	}
	if _, rerr := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: s.Revision}); !errs.Is(rerr, errs.CodeVersionConflict) {
		t.Fatalf("re-commit of the uncertain session accepted: %v", rerr)
	}
	// Adjudication CONFIRM settles the visible effect (修前:COMMIT_UNCERTAIN
	// 永不出现,CONFIRM 只会 VERSION_CONFLICT 拒绝).
	up, aerr := f.svc.Adjudicate(ctx, "alice", u.UID, AdjudicationConfirm)
	if aerr != nil || up.State != UploadStateCommitted {
		t.Fatalf("adjudicate CONFIRM: %+v err=%v", up, aerr)
	}
	after, oerr := os.Lstat(f.targetPath("dmrk/ack.bin"))
	if oerr != nil || !os.SameFile(before, after) {
		t.Fatalf("CONFIRM re-wrote the published object: %v", oerr)
	}
	if q, _, _ := newUploadLedger(f.db).Quota(ctx, "alice"); q.UsedBytes != int64(len(content)) || q.ReservedBytes != 0 {
		t.Fatalf("quota after CONFIRM: %+v", q)
	}
	if _, serr := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(serr) {
		t.Fatalf("staging survived the settlement: %v", serr)
	}
}
