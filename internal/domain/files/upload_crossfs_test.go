//go:build linux

package files

// upload_crossfs_test.go — 跨目录发布名称竞争(naslo-d9x.4,验收 §2):
// staging 与目标位于不同目录,两个会话并发争抢同一目标名。发布走
// RENAME_NOREPLACE:原子 no-replace,先到者赢,败者拿 typed
// TARGET_OCCUPIED——绝不静默覆盖,败者的 staging 与字节保持原样。
// (同 FS 的 EXDEV 复制腿在 publishStaged 中实现;真实双设备挂载不在
// 单测宿主上具备,旧仓同场景用内存双 fs 建模,本仓按验收条款钉名称
// 竞争轴——rename 的 NOREPLACE 语义与设备无关。)

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"naslo/internal/errs"
)

func TestCrossFSConcurrentCommitNameRace(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	contentA := []byte("winner-payload-AAAAAAAA")
	contentB := []byte("loser-payload-BBBBBBBB!")

	// Two distinct staging locations (per-session dirs), one target name.
	a := f.create(t, "alice", "race/blob.bin", contentA)
	b := f.create(t, "bob", "race/blob.bin", contentB)
	ra := f.sendChunk(t, "alice", a.UID, 0, contentA)
	rb := f.sendChunk(t, "bob", b.UID, 0, contentB)
	if a.UID == b.UID {
		t.Fatal("sessions must stage in distinct locations")
	}

	// Fire both commits concurrently against the same destination name.
	var wg sync.WaitGroup
	type outcome struct {
		uid string
		res CommitResult
		err error
	}
	results := make(chan outcome, 2)
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: a.UID,
			Revision: ra.Revision})
		results <- outcome{a.UID, res, err}
	}()
	go func() {
		defer wg.Done()
		<-start
		res, err := f.svc.Commit(ctx, CommitRequest{Principal: "bob", UID: b.UID,
			Revision: rb.Revision})
		results <- outcome{b.UID, res, err}
	}()
	close(start)
	wg.Wait()
	close(results)

	// Exactly one winner (COMMITTED); the loser takes the typed conflict.
	var winners, losers []outcome
	for o := range results {
		switch {
		case o.err == nil && o.res.State == UploadStateCommitted:
			winners = append(winners, o)
		case errs.Is(o.err, CodeTargetOccupied):
			losers = append(losers, o)
		default:
			t.Fatalf("unexpected race outcome: %+v err=%v", o, o.err)
		}
	}
	if len(winners) != 1 || len(losers) != 1 {
		t.Fatalf("race results = %d winners %d losers, want 1/1", len(winners), len(losers))
	}
	winner, loser := winners[0], losers[0]

	// The target carries the winner's bytes; the incumbent is never
	// silently replaced.
	want := contentA
	if winner.uid == b.UID {
		want = contentB
	}
	if got := []byte(f.readFile("race/blob.bin")); string(got) != string(want) {
		t.Fatalf("target content = %q, want the winner's bytes", got)
	}
	// The loser keeps its staging material (可裁决/可重定向), the target
	// untouched by the loser's attempt.
	if _, err := os.Lstat(f.stagingFile(loser.uid)); err != nil {
		t.Fatalf("the loser's staging was destroyed: %v", err)
	}
	ls, err := f.svc.Get(ctx, func() string {
		if loser.uid == a.UID {
			return "alice"
		}
		return "bob"
	}(), loser.uid)
	if err != nil {
		t.Fatal(err)
	}
	if ls.State != UploadStateActive || ls.PublishIntent {
		t.Fatalf("loser session = %+v, want ACTIVE with the receipt rolled back", ls)
	}
	if ls.LastCode != CodeTargetOccupied {
		t.Fatalf("loser evidence = %q, want %s", ls.LastCode, CodeTargetOccupied)
	}
}

func TestCrossFSExternalIncumbentNeverAdopted(t *testing.T) {
	// The reconcile leg of the same race: an EXTERNAL object (not this
	// session's) occupies the destination when the session's publish
	// window closes. Reconciliation must record TARGET_OCCUPIED evidence
	// and keep the session ACTIVE — a foreign object is never adopted
	// as this session's publication, and never deleted.
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{
		BeforeCommitAck: func(string) error { return errCrashWindow },
	}})
	ctx := context.Background()
	content := []byte("session-payload")
	u := f.create(t, "alice", "race/external.bin", content)
	r := f.sendChunk(t, "alice", u.UID, 0, content)
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision}); !errors.Is(err, errCrashWindow) {
		t.Fatalf("commit: %v", err)
	}
	// Swap in a foreign object under the destination name (simulating
	// the external writer that won the race).
	if err := os.Remove(f.targetPath("race/external.bin")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.targetPath("race/external.bin"), []byte("external-bytes!!!"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc2, _ := NewUploadServiceOn(f.db, UploadConfig{Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{}})
	settled, err := svc2.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settled != 0 {
		t.Fatalf("reconcile adopted a foreign object: settled=%d", settled)
	}
	s, err := svc2.Get(ctx, "alice", u.UID)
	if err != nil {
		t.Fatal(err)
	}
	if s.State != UploadStateActive || s.PublishIntent {
		t.Fatalf("session = %+v, want ACTIVE with the receipt cleared", s)
	}
	if s.LastCode != CodeTargetOccupied {
		t.Fatalf("evidence = %q, want %s", s.LastCode, CodeTargetOccupied)
	}
	if got := f.readFile("race/external.bin"); got != "external-bytes!!!" {
		t.Fatalf("the external object was touched: %q", got)
	}
}
