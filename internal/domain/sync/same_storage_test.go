package sync

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// naslo-y4t9:同 StorageUID 双 scope 是准入获准组合(service.go 只拒
// scope 重叠),端点身份是 per-(storage,scope) 的(真实 transport 的
// IdentityDigest=hash{hostKey,realpath(root/scope)})。化身按 UID 折叠
// 会让源侧对上目的侧化身——首轮落头后每轮误判 ENDPOINT_IDENTITY_DRIFT,
// Rebaseline 记录同形状头,死循环。

// sameStorageFixture 造同 UID 双 scope 形状:两侧端点共享 StorageUID,
// scope/身份独立。
func sameStorageFixture(t *testing.T) (*engineFixture, string) {
	t.Helper()
	f := newEngineFixture(t)
	f.ft.src.StorageUID = "fs-one"
	f.ft.src.Identity = "one-src-ident"
	f.ft.src.Scope = "from"
	f.ft.dst.StorageUID = "fs-one"
	f.ft.dst.Identity = "one-dst-ident"
	f.ft.dst.Scope = "to"
	f.ft.src.put("a.txt", "hello")
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-same-storage", Spec{
		Source:         EndpointRef{StorageUID: "fs-one", Scope: "from"},
		Destination:    EndpointRef{StorageUID: "fs-one", Scope: "to"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create same-storage job: %v", err)
	}
	f.job = job.UID
	return f, job.UID
}

// 纯函数钉:同 UID 双 scope 的头在两侧化身各自吻合时必须适用;
// 任一侧化身漂移仍必须拒绝(不得修成放行)。
func TestReadmissionSameStorageDualScopeHead(t *testing.T) {
	now := time.Now().UTC()
	head := HeadRecord{
		JobUID: "job-1", Head: "h1",
		EndpointIncarnations: []EndpointIncarnation{
			{StorageUID: "fs-one", Incarnation: 1, IdentityDigest: "dig-src"},
			{StorageUID: "fs-one", Incarnation: 1, IdentityDigest: "dig-dst"},
		},
		FilterRevision: 1, Validity: HeadValid, RecordedAt: now,
	}
	src := EndpointIdentity{StorageUID: "fs-one", Incarnation: 1, IdentityDigest: "dig-src"}
	dst := EndpointIdentity{StorageUID: "fs-one", Incarnation: 1, IdentityDigest: "dig-dst"}
	if cause := readmissionCauseOf(head, src, dst, 1, now); cause != ReadmissionCauseNone {
		t.Fatalf("same-storage dual-scope head misjudged: cause=%s want none", cause)
	}
	driftedSrc := src
	driftedSrc.IdentityDigest = "dig-src-rebuilt"
	if cause := readmissionCauseOf(head, driftedSrc, dst, 1, now); cause != ReadmissionCauseIdentityDrift {
		t.Fatalf("source rebuild must stay drift: cause=%s", cause)
	}
	driftedDst := dst
	driftedDst.Incarnation = 2
	if cause := readmissionCauseOf(head, src, driftedDst, 1, now); cause != ReadmissionCauseIdentityDrift {
		t.Fatalf("destination rebuild must stay drift: cause=%s", cause)
	}
}

// 引擎两轮钉:首轮成功落头;第二轮必须正常推进(修复前第二轮恒
// HISTORY_UNKNOWN——头被 UID 折叠误判漂移)。
func TestSameStorageDualScopeJobTwoRounds(t *testing.T) {
	f, job := sameStorageFixture(t)
	p1 := f.run(job)
	if p1.State != RunCompleted {
		t.Fatalf("P1 = %s want COMPLETED", p1.State)
	}
	head, ok := f.latestHead(job)
	if !ok || head.Validity != HeadValid {
		t.Fatalf("P1 head = ok:%v validity=%s", ok, head.Validity)
	}
	if len(head.EndpointIncarnations) != 2 ||
		head.EndpointIncarnations[0].IdentityDigest == head.EndpointIncarnations[1].IdentityDigest {
		t.Fatalf("head incarnations must pin both sides distinctly: %+v", head.EndpointIncarnations)
	}
	p2 := f.run(job)
	if p2.State == RunHistoryUnknown {
		t.Fatal("second round misjudged a valid same-storage head as identity drift")
	}
	if p2.State != RunCompleted {
		t.Fatalf("P2 = %s want COMPLETED", p2.State)
	}
	// 收敛事实:目的端拿到源内容(端点分派按 scope,不串树)。
	if got := f.ft.dst.Files["a.txt"]; got == nil || string(got.Content) != "hello" {
		t.Fatalf("dst missing copied content: %+v", got)
	}
}

// Rebaseline 出口钉:即使头因故失效,同 UID 双 scope 任务走 Rebaseline
// 后下一轮必须恢复推进(修复前 Rebaseline 记录的头同形状,死循环)。
func TestSameStorageDualScopeRebaselineRecovers(t *testing.T) {
	f, job := sameStorageFixture(t)
	if p1 := f.run(job); p1.State != RunCompleted {
		t.Fatalf("P1 = %s want COMPLETED", p1.State)
	}
	// 直接把头标记失效(等价一次完整扫描失败后的状态)。
	if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		head, ok, err := (dbHistory{db: f.db}).LatestHead(context.Background(), job)
		if err != nil || !ok {
			return err
		}
		return (dbHistory{}).MarkHeadUnknownTx(tx, job, head.Head, time.Now().UTC())
	}); err != nil {
		t.Fatalf("mark head unknown: %v", err)
	}
	if p2 := f.run(job); p2.State != RunHistoryUnknown {
		t.Fatalf("P2 = %s want HISTORY_UNKNOWN (head invalidated)", p2.State)
	}
	if _, err := f.eng.Rebaseline(context.Background(), job); err != nil {
		t.Fatalf("rebaseline: %v", err)
	}
	p3 := f.run(job)
	if p3.State == RunHistoryUnknown {
		t.Fatal("post-rebaseline round still misjudged as identity drift")
	}
	if p3.State != RunCompleted {
		t.Fatalf("P3 = %s want COMPLETED", p3.State)
	}
}
