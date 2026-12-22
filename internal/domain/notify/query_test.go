package notify

// query_test.go — 查询面钉测(naslo-9ip):到达序新→旧、keyset 续页
// 边界、state/severity 过滤组合、未读计数与 MarkRead 的一致性、合并窗
// 合并行照实列出、last_error 逐字呈现(uty.6 纪律)。全部走注入时钟,
// 无 sleep;装置复用 fixture_test.go(newFx/openControlDB/fakeClock/
// fakeNotifier,uty.6 收口现状)。

import (
	"context"
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
)

// listUIDs 提取一页记录的 uid 序列(断言到达序)。
func listUIDs(p ListPage) []string {
	out := make([]string, 0, len(p.Records))
	for _, r := range p.Records {
		out = append(out, r.UID)
	}
	return out
}

func assertSameUIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("uids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("uids = %v, want %v", got, want)
		}
	}
}

func mustList(t *testing.T, svc *Service, q ListQuery) ListPage {
	t.Helper()
	if q.Recipient == "" {
		q.Recipient = fxSelfRecipient // 装置默认主体(naslo-smuz 个人面)
	}
	p, err := svc.List(context.Background(), q)
	if err != nil {
		t.Fatalf("list %+v: %v", q, err)
	}
	return p
}

// TestListNewestFirstWithKeysetPagination 钉分页形状:新→旧、limit 截
// 页、NextAfterSeq 续页锚、穷尽页 Complete=true 且游标归零;空续页合法。
func TestListNewestFirstWithKeysetPagination(t *testing.T) {
	f := newFx(t)

	var seqs []int64
	var uids []string
	for i := 0; i < 5; i++ {
		res := f.publish(string(rune('a'+i)), alertMessage())
		uids = append(uids, res.UIDs[0])
		rec := f.rec(res.UIDs[0])
		seqs = append(seqs, rec.Seq)
	}

	// 页 1:最新两条(b、e 的 seq 最大……发布序 a..e,seq 递增,新→旧 = e,d)。
	p1 := mustList(t, f.svc, ListQuery{Limit: 2})
	assertSameUIDs(t, listUIDs(p1), uids[4], uids[3])
	if p1.Complete {
		t.Fatal("page 1 must not be complete")
	}
	if p1.NextAfterSeq != seqs[3] {
		t.Fatalf("page 1 cursor = %d, want %d (last row's seq)", p1.NextAfterSeq, seqs[3])
	}

	// 页 2:keyset 严格更旧(ANCHOR=seq[3] → c,b)。
	p2 := mustList(t, f.svc, ListQuery{Limit: 2, AfterSeq: p1.NextAfterSeq})
	assertSameUIDs(t, listUIDs(p2), uids[2], uids[1])
	if p2.Complete || p2.NextAfterSeq != seqs[1] {
		t.Fatalf("page 2 = complete=%v cursor=%d, want false/%d", p2.Complete, p2.NextAfterSeq, seqs[1])
	}

	// 页 3:只剩最旧一条,穷尽。
	p3 := mustList(t, f.svc, ListQuery{Limit: 2, AfterSeq: p2.NextAfterSeq})
	assertSameUIDs(t, listUIDs(p3), uids[0])
	if !p3.Complete || p3.NextAfterSeq != 0 {
		t.Fatalf("page 3 must be exhausted: complete=%v cursor=%d", p3.Complete, p3.NextAfterSeq)
	}

	// 穷尽后续页:空页仍 Complete=true(诚实的边界,不是错误)。
	p4 := mustList(t, f.svc, ListQuery{Limit: 2, AfterSeq: seqs[0]})
	if len(p4.Records) != 0 || !p4.Complete {
		t.Fatalf("past-the-end page = %d records complete=%v, want 0/true", len(p4.Records), p4.Complete)
	}

	// 默认页大小:limit 缺省 = ListDefaultLimit,5 行全回。
	pall := mustList(t, f.svc, ListQuery{})
	assertSameUIDs(t, listUIDs(pall), uids[4], uids[3], uids[2], uids[1], uids[0])
	if !pall.Complete {
		t.Fatal("default page must be complete for 5 rows")
	}
}

func publishOK(t *testing.T, svc *Service, key string, msg Message) string {
	t.Helper()
	res, err := svc.Enqueue(context.Background(), key, msg)
	if err != nil {
		t.Fatalf("enqueue %q: %v", key, err)
	}
	return res.UIDs[0]
}

// seedFilteredDataset 落一组覆盖各状态/级别的记录(注入时钟步进,退避
// 不被踩:FAILED 行的 next_attempt 恒在未来):
//
//	w1  WARNING ALERT  → FAILED (failchan, last_error=渠道原文)
//	w2  WARNING ALERT  → SENT   (failchan 修好后重发成功)
//	c1  CRITICAL ALERT → SENT   (okchan)
//	w3  WARNING ALERT  → EXPIRED(同 incident 恢复作废,superseded by recovery)
//	rec WARNING RECOVERY → PENDING(恢复记录自身)
//	w4  WARNING ALERT  → PENDING(从未驱动)
func seedFilteredDataset(t *testing.T, svc *Service, ck *fakeClock, nbBad *fakeNotifier) {
	t.Helper()
	ctx := context.Background()
	run := func() {
		if _, err := svc.RunOnce(ctx, ck.Now()); err != nil {
			t.Fatalf("run once: %v", err)
		}
	}

	// w1:渠道失败 → FAILED,last_error 逐字收原文(含换行的多行文本,
	// 逐字纪律的硬证据:呈现面见到什么就是什么)。
	nbBad.setErr(errors.New("webhook: 503\nretry-after: 30"))
	publishOK(t, svc, "fact-w1", Message{
		Title: "w1", Severity: SeverityWarning, Kind: KindAlert, SubjectRef: "st-1",
	})
	run()

	// +5s(< BaseBackoff 10s):w2 发送成功;w1 的退避未到期不被踩。
	ck.Advance(5 * time.Second)
	nbBad.setErr(nil)
	publishOK(t, svc, "fact-w2", Message{
		Title: "w2", Severity: SeverityWarning, Kind: KindAlert, SubjectRef: "st-1",
	})
	publishOK(t, svc, "fact-c1", Message{
		Title: "c1", Severity: SeverityCritical, Kind: KindAlert, SubjectRef: "st-9",
	})
	run()

	// w3 + 同 incident 恢复:w3 被作废(EXPIRED,superseded by recovery),
	// 恢复记录自身 PENDING。
	ck.Advance(1 * time.Second)
	publishOK(t, svc, "fact-w3", Message{
		Title: "w3", Severity: SeverityWarning, Kind: KindAlert,
		SubjectRef: "st-1", IncidentKey: "inc-sup",
	})
	publishOK(t, svc, "fact-rec", Message{
		Title: "recovered", Severity: SeverityWarning, Kind: KindRecovery,
		SubjectRef: "st-1", IncidentKey: "inc-sup",
	})

	// w4:从未驱动 → PENDING。
	ck.Advance(1 * time.Second)
	publishOK(t, svc, "fact-w4", Message{
		Title: "w4", Severity: SeverityWarning, Kind: KindAlert, SubjectRef: "st-1",
	})
}

// TestListFiltersByStateAndSeverity 钉过滤组合:单轴、双轴组合、空结果
// 是 Complete 空页而非错误;EXPIRED 行的 last_error 是作废原因原文。
func TestListFiltersByStateAndSeverity(t *testing.T) {
	svc, nbBad, ck := newSeededService(t)
	seedFilteredDataset(t, svc, ck, nbBad)

	byTitle := func(q ListQuery) map[string]Record {
		if q.Recipient == "" {
			q.Recipient = fxSelfRecipient
		}
		p, err := svc.List(context.Background(), q)
		if err != nil {
			t.Fatalf("list %+v: %v", q, err)
		}
		m := map[string]Record{}
		for _, r := range p.Records {
			m[r.Title] = r
		}
		return m
	}

	// 单轴 state。
	if m := byTitle(ListQuery{State: StateFailed}); len(m) != 1 || m["w1"].Title != "w1" {
		t.Fatalf("state=FAILED → %v", m)
	}
	if m := byTitle(ListQuery{State: StateExpired}); len(m) != 1 || m["w3"].State != StateExpired {
		t.Fatalf("state=EXPIRED → %v", m)
	}
	if got := byTitle(ListQuery{State: StateExpired})["w3"].LastError; got != supersedeByRecovery {
		t.Fatalf("expired last_error = %q, want %q verbatim", got, supersedeByRecovery)
	}
	// 单轴 severity。
	if m := byTitle(ListQuery{Severity: SeverityCritical}); len(m) != 1 || m["c1"].Title != "c1" {
		t.Fatalf("severity=CRITICAL → %v", m)
	}
	// 双轴组合:SENT ∩ CRITICAL = c1(SENT 的 WARNING w2 被滤掉)。
	if m := byTitle(ListQuery{State: StateSent, Severity: SeverityCritical}); len(m) != 1 || m["c1"].Title != "c1" {
		t.Fatalf("state=SENT+severity=CRITICAL → %v", m)
	}
	// 双轴组合空结果:Complete 空页。
	p, err := svc.List(context.Background(), ListQuery{Recipient: fxSelfRecipient, State: StateSending})
	if err != nil || len(p.Records) != 0 || !p.Complete {
		t.Fatalf("state=SENDING = (%v,%d records,complete=%v), want nil/0/true", err, len(p.Records), p.Complete)
	}
	// PENDING:恢复记录 + w4(恢复记录照实入列,不因 kind 隐藏)。
	m := byTitle(ListQuery{State: StatePending})
	if len(m) != 2 || m["w4"].Title != "w4" || m["recovered"].Kind != KindRecovery {
		t.Fatalf("state=PENDING → %v", m)
	}
	// 无过滤:六行全量(w1,w2,c1,w3,rec,w4)。
	p, err = svc.List(context.Background(), ListQuery{Recipient: fxSelfRecipient})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Records) != 6 || !p.Complete {
		t.Fatalf("unfiltered = %d records complete=%v, want 6/true", len(p.Records), p.Complete)
	}
}

// TestListLastErrorVerbatim 钉 uty.6 纪律的呈现半边:渠道错误文本逐字
// 进 last_error(多行、特殊字符原样),查询面不折叠不改写。
func TestListLastErrorVerbatim(t *testing.T) {
	svc, nbBad, ck := newSeededService(t)
	boom := "webhook: 503 service unavailable\ncategory=\"transient\"; trace=abc-123"
	nbBad.setErr(errors.New(boom))
	publishOK(t, svc, "fact-err", Message{
		Title: "boom", Severity: SeverityWarning, Kind: KindAlert, SubjectRef: "st-1",
	})
	if _, err := svc.RunOnce(context.Background(), ck.Now()); err != nil {
		t.Fatal(err)
	}
	p, err := svc.List(context.Background(), ListQuery{Recipient: fxSelfRecipient, State: StateFailed})
	if err != nil || len(p.Records) != 1 {
		t.Fatalf("list FAILED: %v, %d records", err, len(p.Records))
	}
	if got := p.Records[0].LastError; got != boom {
		t.Fatalf("last_error = %q, want verbatim %q", got, boom)
	}
	if p.Records[0].Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", p.Records[0].Attempts)
	}
}

// TestListShowsMergedOccurrences 钉合并行的诚实呈现:窗口内的第二次
// occurrence 折进既有记录(occurrences=2,不新增行),列表照实列出,
// 不折叠成两条、也不把计数洗成 1。
func TestListShowsMergedOccurrences(t *testing.T) {
	f := newFx(t)
	msg := alertMessage()
	msg.IncidentKey = "inc-merge"
	f.publish("fact-m1", msg)
	f.clock.Advance(time.Minute) // < MergeWindow 5m
	f.publish("fact-m2", msg)

	p := mustList(t, f.svc, ListQuery{})
	if len(p.Records) != 1 {
		t.Fatalf("merged window must be ONE record, got %d", len(p.Records))
	}
	if p.Records[0].Occurrences != 2 {
		t.Fatalf("occurrences = %d, want 2", p.Records[0].Occurrences)
	}
}

// TestCountUnreadTracksMarkRead 钉未读计数与 MarkRead 的一致性:计数只
// 看 read_at 缺席;已读重放是 no-op,计数不因重放漂移;未知 uid typed
// NOT_FOUND。
func TestCountUnreadTracksMarkRead(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	var uids []string
	for i := 0; i < 3; i++ {
		res := f.publish(string(rune('x'+i)), alertMessage())
		uids = append(uids, res.UIDs[0])
	}
	count := func() int {
		n, err := f.svc.CountUnread(ctx, fxSelfRecipient)
		if err != nil {
			t.Fatalf("count unread: %v", err)
		}
		return n
	}
	if n := count(); n != 3 {
		t.Fatalf("unread = %d, want 3", n)
	}
	if err := f.svc.MarkRead(ctx, uids[1], fxSelfRecipient, f.clock.Now()); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if n := count(); n != 2 {
		t.Fatalf("unread after read = %d, want 2", n)
	}
	// 已读重放:幂等 no-op,首读时刻不被覆盖。
	if err := f.svc.MarkRead(ctx, uids[1], fxSelfRecipient, f.clock.Now().Add(time.Hour)); err != nil {
		t.Fatalf("mark read replay: %v", err)
	}
	if n := count(); n != 2 {
		t.Fatalf("unread after replay = %d, want 2", n)
	}
	if got := f.rec(uids[1]).ReadAt; !got.Equal(f.clock.Now()) {
		t.Fatalf("read_at = %v, want first-read moment %v (replay must not overwrite)", got, f.clock.Now())
	}
	// 列表的 ReadAt 与计数一致:未读行 ReadAt 零值。
	p := mustList(t, f.svc, ListQuery{})
	for _, r := range p.Records {
		if r.UID == uids[1] && r.ReadAt.IsZero() {
			t.Fatalf("read row %s lost ReadAt in listing", r.UID)
		}
		if r.UID != uids[1] && !r.ReadAt.IsZero() {
			t.Fatalf("unread row %s carries ReadAt %v", r.UID, r.ReadAt)
		}
	}
	if err := f.svc.MarkRead(ctx, "nt-doesnotexist000000", fxSelfRecipient, f.clock.Now()); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("mark read unknown uid = %v, want NOT_FOUND", err)
	}
}

// TestPersonalScopeIsolatesRecipients 钉个人面(naslo-smuz,pkod 裁决):
// 列表/未读计数/已读都按 recipient 隔离——他人记录不可见、不可数、
// 不可标读(NOT_FOUND 同形答案,不泄露存在性);读面无绕过个人范围的
// 合法入口(空主体 typed 拒绝)。
func TestPersonalScopeIsolatesRecipients(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	// 本人一条 + 他人一条(第二条规则定向另一主体)。
	f.addRule(Rule{
		Name:      "other",
		Recipient: fxOtherRecipient,
		Selector:  Selector{Severities: []string{string(SeverityCritical)}},
		Channel:   "mem",
	})
	f.publish("fact-self", alertMessage()) // WARNING → usr-admin
	other := alertMessage()
	other.Severity = SeverityCritical
	f.publish("fact-other", other) // CRITICAL → usr-other

	// 本人列表只见本人记录;他人列表为空且穷尽。
	self := mustList(t, f.svc, ListQuery{})
	if len(self.Records) != 1 || self.Records[0].Recipient != fxSelfRecipient {
		t.Fatalf("self list = %+v, want exactly 1 own record", self.Records)
	}
	otherList, err := f.svc.List(ctx, ListQuery{Recipient: fxOtherRecipient})
	if err != nil {
		t.Fatal(err)
	}
	if len(otherList.Records) != 1 || otherList.Records[0].Recipient != fxOtherRecipient {
		t.Fatalf("other list = %+v, want exactly 1 other-recipient record", otherList.Records)
	}

	// 未读计数按主体隔离。
	nSelf, err := f.svc.CountUnread(ctx, fxSelfRecipient)
	if err != nil {
		t.Fatal(err)
	}
	nOther, err := f.svc.CountUnread(ctx, fxOtherRecipient)
	if err != nil {
		t.Fatal(err)
	}
	if nSelf != 1 || nOther != 1 {
		t.Fatalf("unread self=%d other=%d, want 1/1", nSelf, nOther)
	}

	// 他人 uid 对本人不可标读:NOT_FOUND 同形,不泄露存在性;本人自己
	// 的 uid 正常 204 语义(nil)。
	otherUID := otherList.Records[0].UID
	if err := f.svc.MarkRead(ctx, otherUID, fxSelfRecipient, f.clock.Now()); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("mark read other's row = %v, want NOT_FOUND", err)
	}
	if err := f.svc.MarkRead(ctx, otherUID, fxOtherRecipient, f.clock.Now()); err != nil {
		t.Fatalf("mark read own row: %v", err)
	}
	// 他人已读不改变本人未读计数。
	nSelf, err = f.svc.CountUnread(ctx, fxSelfRecipient)
	if err != nil {
		t.Fatal(err)
	}
	if nSelf != 1 {
		t.Fatalf("self unread after other read = %d, want 1", nSelf)
	}

	// 读面没有空主体的合法入口。
	if _, err := f.svc.List(ctx, ListQuery{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("list without recipient = %v, want SCHEMA_INVALID", err)
	}
	if _, err := f.svc.CountUnread(ctx, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("count without recipient = %v, want SCHEMA_INVALID", err)
	}
}

// TestListRejectsBadQuery 钉查询参数的 typed 校验:词汇越界、负游标、
// 页大小越界都是 SCHEMA_INVALID(不静默钳制、不当空结果)。
func TestListRejectsBadQuery(t *testing.T) {
	f := newFx(t)
	cases := []ListQuery{
		{State: State("BOGUS")},
		{Recipient: fxSelfRecipient, State: State("BOGUS")},
		{Recipient: fxSelfRecipient, Severity: Severity("LOUD")},
		{Recipient: fxSelfRecipient, AfterSeq: -1},
		{Recipient: fxSelfRecipient, Limit: -3},
		{Recipient: fxSelfRecipient, Limit: ListMaxLimit + 1},
	}
	for _, q := range cases {
		if _, err := f.svc.List(context.Background(), q); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("list %+v = %v, want SCHEMA_INVALID", q, err)
		}
	}
}

// newSeededService 是过滤/逐字测试的装置:双渠道 + 注入时钟一步到位
// (newQueryFx 的完整版——装置与数据分开放,测试可分别断言)。
func newSeededService(t *testing.T) (svc *Service, nbBad *fakeNotifier, ck *fakeClock) {
	t.Helper()
	db := openControlDB(t)
	ck = newFakeClock()
	nbBad = &fakeNotifier{}
	nbGood := &fakeNotifier{}
	svc = New(Config{
		DB:    db,
		Clock: ck.Now,
		Notifiers: map[string]Notifier{
			"failchan": nbBad,
			"okchan":   nbGood,
		},
	})
	for _, r := range []Rule{
		{Name: "warn-fail", Recipient: "usr-admin", Selector: Selector{Severities: []string{string(SeverityWarning)}}, Channel: "failchan"},
		{Name: "crit-ok", Recipient: "usr-admin", Selector: Selector{Severities: []string{string(SeverityCritical)}}, Channel: "okchan"},
	} {
		if _, err := svc.AddRule(context.Background(), r); err != nil {
			t.Fatalf("add rule %q: %v", r.Name, err)
		}
	}
	t.Cleanup(func() { _ = db.Close() })
	return svc, nbBad, ck
}
