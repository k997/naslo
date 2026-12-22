package notify

// 状态机族验收(旧仓 telemetry 场景移植,旧场景号对照见 issue):
//   - claim 互斥并发(两个 worker 并发 pass,同一行只被领取一次);
//   - SENDING 租约回收(旧 TestStaleSendingOutcomeUnknown:崩溃在
//     发送中,租约过期重发同幂等键);
//   - 退避封顶(旧 TestDeliveryStateMachineRetryAndPermanentFailure:
//     指数 10s→20s→…,封顶 1h,超生命周期停发→EXPIRED);
//   - 显式重投(旧 redeliver_test:失败记录经显式重投回 PENDING,
//     同幂等键、带 notify.requeue 审计;非失败态拒绝);
//   - at-least-once 崩溃点:发送成功+落账前注入崩溃 → 重发同幂等键,
//     消费端(fake)按键去重。

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ---- 旧场景 1:claim 互斥并发 ----

func TestClaimCASMutualExclusion(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/1", alertMessage())
	uid := res.UIDs[0]
	if !res.Created {
		t.Fatalf("first publish must create, got %+v", res)
	}

	// 两个 worker 并发跑同一 pass:领取 CAS 必须让恰好一个赢。
	var wg sync.WaitGroup
	errsCh := make(chan error, 2)
	now := f.clock.Now()
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.RunOnce(ctx, now)
			errsCh <- err
		}()
	}
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		if err != nil {
			t.Fatalf("concurrent RunOnce: %v", err)
		}
	}

	if n := f.nb.countFor("src/1/" + f.rules()[0].UID); n != 1 {
		t.Fatalf("channel saw %d sends for one row, want exactly 1 (CAS 互斥)", n)
	}
	rec := f.rec(uid)
	if rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
	if rec.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1 (双 worker 不得双计数)", rec.Attempts)
	}
}

// ---- 旧场景 2:at-least-once 崩溃点(发送成功、落账前崩溃)----

func TestCrashAfterSendResendsSameIdempotencyKey(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	key := "disk-slow/1"
	res := f.publish(key, alertMessage())
	uid := res.UIDs[0]

	// 渠道接受成功后、落账事务前崩溃:pass 以注入崩溃结束,行留在
	// SENDING(attempts=1)——发送成功是事实,落账没发生也是事实。
	f.nb.setCrash(key, true)
	_, err := f.svc.RunOnce(ctx, f.clock.Now())
	if !errors.Is(err, errCrashInjected) {
		t.Fatalf("RunOnce err = %v, want the injected crash", err)
	}
	if n := f.nb.countFor(key + "/" + f.rules()[0].UID); n != 1 {
		t.Fatalf("crash pass sent %d times, want 1", n)
	}
	rec := f.rec(uid)
	if rec.State != StateSending {
		t.Fatalf("state after simulated crash = %s, want SENDING", rec.State)
	}

	// 租约未到期绝不提前重发(结果不明的窗口里,在途就是唯一在途)。
	if _, err := f.svc.RunOnce(ctx, f.clock.Now().Add(30*time.Second)); err != nil {
		t.Fatalf("pre-lease RunOnce: %v", err)
	}
	if rec := f.rec(uid); rec.State != StateSending {
		t.Fatalf("state before lease expiry = %s, want SENDING (no early resend)", rec.State)
	}
	if n := f.nb.countFor(key + "/" + f.rules()[0].UID); n != 1 {
		t.Fatalf("sends before lease expiry = %d, want 1", n)
	}

	// 租约到期:回收同一行(PENDING),重发同一幂等键,这次落账成功。
	f.nb.setCrash(key, false)
	f.clock.Advance(SendingLease + time.Second)
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("post-lease RunOnce: %v", err)
	}
	if stats.Reclaimed != 1 || stats.Sent != 1 {
		t.Fatalf("stats = %+v, want Reclaimed=1 Sent=1", stats)
	}

	// 消费端去重(fake 断言):两次发送共享同一幂等键 → 一个逻辑通知。
	sends := f.nb.sends()
	if len(sends) != 2 {
		t.Fatalf("channel total sends = %d, want 2 (at-least-once resends)", len(sends))
	}
	consumer := map[string]int{}
	for _, n := range sends {
		consumer[n.IdempotencyKey]++
	}
	if len(consumer) != 1 || consumer[key+"/"+f.rules()[0].UID] != 2 {
		t.Fatalf("consumer dedup: %+v, want 2 sends under one key", consumer)
	}
	if sends[0].IdempotencyKey != sends[1].IdempotencyKey {
		t.Fatalf("resend changed the idempotency key: %q vs %q", sends[0].IdempotencyKey, sends[1].IdempotencyKey)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("final state = %s, want SENT", rec.State)
	}
}

// ---- 旧场景 3:SENDING 租约回收(直接置 SENDING 的崩溃态)----

func TestStaleSendingLeaseReclaim(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/2", alertMessage())
	uid := res.UIDs[0]

	// 直接模拟"崩溃在发送中":SENDING + 一个已过期的租约(旧场景的
	// SENDING + stale updated_at 落法,在 naslo 词汇下租约列表达)。
	leaseExpired := jsonx.FormatTime(f.clock.Now().Add(2 * time.Minute))
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE notifications SET state = 'SENDING', lease_expires_at = ? WHERE uid = ?`,
			leaseExpired, uid)
		return err
	}); err != nil {
		t.Fatalf("simulate stale SENDING: %v", err)
	}
	// 渠道此刻已恢复。
	f.nb.setErr(nil)

	f.clock.Set(f.clock.Now().Add(2*time.Minute + time.Second))
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("recovery run: %v", err)
	}
	if stats.Reclaimed != 1 {
		t.Fatalf("Reclaimed = %d, want 1", stats.Reclaimed)
	}
	if stats.Sent != 1 {
		t.Fatalf("Sent = %d, want 1 (回收后同幂等键重发成功)", stats.Sent)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
}

// ---- 旧场景 4:退避封顶(指数,上限常量)----

func TestBackoffForTable(t *testing.T) {
	want := map[int]time.Duration{
		1:  10 * time.Second,
		2:  20 * time.Second,
		3:  40 * time.Second,
		4:  80 * time.Second,
		5:  160 * time.Second,
		6:  320 * time.Second,
		7:  640 * time.Second,
		8:  1280 * time.Second,
		9:  2560 * time.Second,
		10: MaxBackoff,
		11: MaxBackoff,
		64: MaxBackoff,
	}
	for attempt, d := range want {
		if got := BackoffFor(attempt); got != d {
			t.Errorf("BackoffFor(%d) = %v, want %v", attempt, got, d)
		}
	}
	prev := time.Duration(0)
	for a := 1; a <= 64; a++ {
		d := BackoffFor(a)
		if d < prev {
			t.Fatalf("BackoffFor not monotonic at %d: %v < %v", a, d, prev)
		}
		if d > MaxBackoff {
			t.Fatalf("BackoffFor(%d) = %v, exceeds the cap %v", a, d, MaxBackoff)
		}
		prev = d
	}
}

func TestBackoffGrowsAndCapsInStateMachine(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/3", alertMessage())
	uid := res.UIDs[0]
	f.nb.setErr(errors.New("connection refused"))
	t0 := f.clock.Now()

	// attempts: next_attempt_at = 上一次的到期时刻 + 2^n 退避,封顶 1h。
	steps := []struct {
		runAt, nextAt time.Duration
		attempt       int
	}{
		{0, 10 * time.Second, 1},
		{10 * time.Second, 30 * time.Second, 2},
		{30 * time.Second, 70 * time.Second, 3},
		{70 * time.Second, 150 * time.Second, 4},
		{150 * time.Second, 310 * time.Second, 5},
		{310 * time.Second, 630 * time.Second, 6},
		{630 * time.Second, 1270 * time.Second, 7},
		{1270 * time.Second, 2550 * time.Second, 8},
		{2550 * time.Second, 5110 * time.Second, 9},
		{5110 * time.Second, 8710 * time.Second, 10},  // capped at 1h
		{8710 * time.Second, 12310 * time.Second, 11}, // capped at 1h
	}
	for _, st := range steps {
		f.clock.Set(t0.Add(st.runAt))
		if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
			t.Fatalf("run at +%v: %v", st.runAt, err)
		}
		rec := f.rec(uid)
		if rec.Attempts != st.attempt {
			t.Fatalf("at +%v attempts = %d, want %d", st.runAt, rec.Attempts, st.attempt)
		}
		if !rec.NextAttemptAt.Equal(t0.Add(st.nextAt)) {
			t.Fatalf("at +%v next_attempt_at = %v, want %v", st.runAt, rec.NextAttemptAt, t0.Add(st.nextAt))
		}
	}
	// 退避未到期时不发送:第 11 次失败后的下一个到期时刻是 +12310s。
	if _, err := f.svc.RunOnce(ctx, t0.Add(12300*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.nb.sends()); n != 11 {
		t.Fatalf("sends = %d, want 11 (backoff gates resend; 11 failed attempts)", n)
	}

	// 渠道恢复:第 12 次尝试落账 SENT,退避链终止。
	f.nb.setErr(nil)
	f.clock.Set(t0.Add(12310 * time.Second))
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("success run: %v", err)
	}
	if stats.Sent != 1 {
		t.Fatalf("Sent = %d, want 1", stats.Sent)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
}

// ---- 旧场景 5:显式重投(FAILED→PENDING + notify.requeue 审计)----

func TestRequeueFailedNotificationWithAudit(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/4", alertMessage())
	uid := res.UIDs[0]
	f.nb.setErr(errors.New("channel down"))
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("failing run: %v", err)
	}
	rec := f.rec(uid)
	if rec.State != StateFailed {
		t.Fatalf("state = %s, want FAILED", rec.State)
	}
	nextDue := rec.NextAttemptAt

	// 显式重投:跳过退避,回 PENDING、清空 last_error、同幂等键;
	// 同事务落一条 notify.requeue 审计。
	if err := f.svc.Requeue(ctx, uid, "usr-admin", "operator approved"); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	rec = f.rec(uid)
	if rec.State != StatePending {
		t.Fatalf("state after requeue = %s, want PENDING", rec.State)
	}
	if !rec.NextAttemptAt.Equal(f.clock.Now()) {
		t.Fatalf("next_attempt_at = %v, want now (backoff bypassed), was %v", rec.NextAttemptAt, nextDue)
	}
	if rec.LastError != "" {
		t.Fatalf("last_error = %q, want cleared", rec.LastError)
	}
	if rec.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1 (history preserved, not reset)", rec.Attempts)
	}
	if n := f.countAudit("notify.requeue"); n != 1 {
		t.Fatalf("notify.requeue audit rows = %d, want 1", n)
	}
	source, actor, target, details := f.auditRow("notify.requeue")
	if source != "SERVICE" || target != uid {
		t.Fatalf("audit row source=%q target=%q, want SERVICE/%s", source, target, uid)
	}
	if !actor.Valid || actor.String != "usr-admin" {
		t.Fatalf("audit actor_id = %q valid=%v, want usr-admin", actor.String, actor.Valid)
	}
	if details != `{"reason":"operator approved"}` {
		t.Fatalf("audit details = %q, want canonical JSON", details)
	}

	// 渠道恢复:重投后的记录在下一 pass 送达,同幂等键。
	f.nb.setErr(nil)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("post-requeue run: %v", err)
	}
	if n := f.nb.countFor("src/4/" + f.rules()[0].UID); n != 2 {
		t.Fatalf("sends = %d, want 2 (failed attempt + requeued attempt, same key)", n)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
}

// TestRequeueAuditWriteFailureRollsBackRequeue(naslo-h3cee④):审计行与
// 重投 CAS 同一事务(§12)——审计 INSERT 失败整支回滚,通知留在 FAILED
// (状态与 last_error 原样),零审计行,typed 上抛;注入解除后同一重投
// 原样成功。appendRequeueAuditTx 的两段式拒绝(err 腿)与单事务形状由
// 此钉死(TestRuleAuditFailureRollsBackRuleWrite 同一方法学;触发器注入
// 机制与 credential_test.go 同款——n!=1 腿对纯 INSERT 无可达形态,纪律
// 字面与 err 腿由本测钉住)。
func TestRequeueAuditWriteFailureRollsBackRequeue(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/4", alertMessage())
	uid := res.UIDs[0]
	f.nb.setErr(errors.New("channel down"))
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("failing run: %v", err)
	}
	if rec := f.rec(uid); rec.State != StateFailed {
		t.Fatalf("state = %s, want FAILED before the requeue attempt", rec.State)
	}

	// 注入:audit_events 的 INSERT 一律 ABORT。
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER fail_requeue_audit_insert
			BEFORE INSERT ON audit_events
			BEGIN SELECT RAISE(ABORT, 'injected requeue-audit write failure'); END`)
		return err
	}); err != nil {
		t.Fatalf("install requeue-audit failure trigger: %v", err)
	}
	if err := f.svc.Requeue(ctx, uid, "usr-admin", "operator approved"); err == nil {
		t.Fatal("requeue with a failing audit insert unexpectedly succeeded")
	}
	// 写后必观察:整支回滚——状态留在 FAILED,last_error 原样,无审计行。
	if rec := f.rec(uid); rec.State != StateFailed || rec.LastError == "" {
		t.Fatalf("record after failed requeue = %+v, want FAILED with last_error preserved", rec)
	}
	if n := f.countAudit("notify.requeue"); n != 0 {
		t.Fatalf("refused requeue left %d audit rows, want 0", n)
	}

	// 注入解除:同一重投原样成功,审计行恰一条。
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TRIGGER fail_requeue_audit_insert`)
		return err
	}); err != nil {
		t.Fatalf("drop requeue-audit failure trigger: %v", err)
	}
	if err := f.svc.Requeue(ctx, uid, "usr-admin", "operator approved"); err != nil {
		t.Fatalf("retry requeue: %v", err)
	}
	if rec := f.rec(uid); rec.State != StatePending {
		t.Fatalf("state after retry = %s, want PENDING", rec.State)
	}
	if n := f.countAudit("notify.requeue"); n != 1 {
		t.Fatalf("notify.requeue audit rows after retry = %d, want 1", n)
	}
}

func TestRequeueRejectsNonRequeueableStates(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()

	// PENDING(活工作):拒绝。
	res := f.publish("src/5", alertMessage())
	if err := f.svc.Requeue(ctx, res.UIDs[0], "usr-admin", ""); !errs.Is(err, CodeLifecycleConflict) {
		t.Fatalf("Requeue(PENDING) = %v, want typed LIFECYCLE_CONFLICT", err)
	}
	if n := f.countAudit("notify.requeue"); n != 0 {
		t.Fatalf("rejected requeue must write no audit, rows = %d", n)
	}

	// SENT:终态,永不复活(at-least-once)。
	f.nb.setErr(nil)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Requeue(ctx, res.UIDs[0], "usr-admin", "too late"); !errs.Is(err, CodeLifecycleConflict) {
		t.Fatalf("Requeue(SENT) = %v, want typed LIFECYCLE_CONFLICT", err)
	}

	// SENDING(在途):拒绝。
	res2 := f.publish("src/6", alertMessage())
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE notifications SET state = 'SENDING', lease_expires_at = ? WHERE uid = ?`,
			jsonx.FormatTime(f.clock.Now().Add(SendingLease)), res2.UIDs[0])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Requeue(ctx, res2.UIDs[0], "usr-admin", "in flight"); !errs.Is(err, CodeLifecycleConflict) {
		t.Fatalf("Requeue(SENDING) = %v, want typed LIFECYCLE_CONFLICT", err)
	}

	// 未知记录:NOT_FOUND。
	if err := f.svc.Requeue(ctx, "nt-does-not-exist", "usr-admin", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Requeue(unknown) = %v, want NOT_FOUND", err)
	}

	// actor/reason 形状:控制字符 typed 拒绝,不落审计。
	if err := f.svc.Requeue(ctx, res2.UIDs[0], "usr\nadmin", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Requeue(control-char actor) = %v, want SCHEMA_INVALID", err)
	}
	if n := f.countAudit("notify.requeue"); n != 0 {
		t.Fatalf("rejected requeues must write no audit, rows = %d", n)
	}
}

// ---- 旧场景 6:生命周期耗尽 → EXPIRED;显式重投是唯一出路 ----

func TestDeliveryLifetimeExpiryAndExplicitRedelivery(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/7", alertMessage())
	uid := res.UIDs[0]
	f.nb.setErr(errors.New("channel down"))
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	// 越过 24h 生命周期:自动通道停发,记录 EXPIRED。
	f.clock.Advance(DeliveryLifetime + time.Second)
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Expired != 1 {
		t.Fatalf("Expired = %d, want 1", stats.Expired)
	}
	rec := f.rec(uid)
	if rec.State != StateExpired {
		t.Fatalf("state = %s, want EXPIRED", rec.State)
	}
	if n := len(f.nb.sends()); n != 1 {
		t.Fatalf("sends = %d, want 1 (no send past the lifetime)", n)
	}

	// EXPIRED 只能经显式重投回到 PENDING(旧 redeliver 场景:24h 后
	// 需要显式重投);重投后同幂等键补发成功。
	if err := f.svc.Requeue(ctx, uid, "usr-admin", "channel restored"); err != nil {
		t.Fatalf("requeue expired: %v", err)
	}
	f.nb.setErr(nil)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
	if n := f.nb.countFor("src/7/" + f.rules()[0].UID); n != 2 {
		t.Fatalf("sends for key = %d, want 2 (same idempotency key across redelivery)", n)
	}
}

// ---- 幂等键 UNIQUE:同一事实的重复发布接回原记录 ----

func TestIdempotencyKeyDedup(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	first := f.publish("src/8", alertMessage())
	if !first.Created {
		t.Fatal("first publish must create")
	}
	second, err := f.svc.Enqueue(ctx, "src/8", alertMessage())
	if err != nil {
		t.Fatalf("replay publish: %v", err)
	}
	if second.Created {
		t.Fatalf("replay must not create a second record: %+v", second)
	}
	if len(second.UIDs) != 1 || second.UIDs[0] != first.UIDs[0] {
		t.Fatalf("replay uids = %v, want the original %v", second.UIDs, first.UIDs)
	}
	if n := f.rowCount(); n != 1 {
		t.Fatalf("notifications rows = %d, want 1 (UNIQUE 幂等)", n)
	}
	// 同一键的第二次发布不会在渠道上产生第二条发送。
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if n := f.nb.countFor("src/8/" + f.rules()[0].UID); n != 1 {
		t.Fatalf("sends = %d, want 1", n)
	}
}

// ---- 无规则命中:typed 拒绝,不静默丢弃 ----

func TestPublishWithNoRuleIsTypedRejection(t *testing.T) {
	f := newFx(t)
	msg := alertMessage()
	msg.Severity = SeverityInfo // 默认规则只订阅 WARNING
	_, err := f.svc.Enqueue(context.Background(), "src/9", msg)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("no-rule publish = %v, want typed NOT_FOUND", err)
	}
	if n := f.rowCount(); n != 0 {
		t.Fatalf("rejected publish wrote %d rows, want 0 (nothing silently dropped either)", n)
	}
}

// ---- 发布面校验:全部 typed,零落行 ----

func TestPublishValidationIsTyped(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()

	if _, err := f.svc.Enqueue(ctx, "", alertMessage()); !errs.Is(err, errs.CodeIdempotencyKeyRequired) {
		t.Fatalf("missing idempotency key = %v, want IDMPOTENCY_KEY_REQUIRED", err)
	}
	cases := []struct {
		name string
		key  string
		msg  Message
	}{
		{"empty title", "k", func() Message { m := alertMessage(); m.Title = ""; return m }()},
		{"control char title", "k", func() Message { m := alertMessage(); m.Title = "a\nb"; return m }()},
		{"unknown severity", "k", func() Message { m := alertMessage(); m.Severity = Severity("LOUD"); return m }()},
		{"unknown kind", "k", func() Message { m := alertMessage(); m.Kind = Kind("REBOOT"); return m }()},
		{"control char key", "k\nx", alertMessage()},
	}
	for _, tc := range cases {
		if _, err := f.svc.Enqueue(ctx, tc.key, tc.msg); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
	if n := f.rowCount(); n != 0 {
		t.Fatalf("rejected publishes wrote %d rows, want 0", n)
	}
}

// ---- 已读状态(站内事实,§11.3)----

func TestMarkReadIsDurableAndIdempotent(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/10", alertMessage())
	uid := res.UIDs[0]

	if rec := f.rec(uid); !rec.ReadAt.IsZero() {
		t.Fatalf("fresh record read_at = %v, want zero", rec.ReadAt)
	}
	first := f.clock.Now().Add(time.Hour)
	if err := f.svc.MarkRead(ctx, uid, fxSelfRecipient, first); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if rec := f.rec(uid); !rec.ReadAt.Equal(first) {
		t.Fatalf("read_at = %v, want %v", rec.ReadAt, first)
	}
	// 重放不覆盖首读时刻。
	if err := f.svc.MarkRead(ctx, uid, fxSelfRecipient, first.Add(time.Hour)); err != nil {
		t.Fatalf("replay mark read: %v", err)
	}
	if rec := f.rec(uid); !rec.ReadAt.Equal(first) {
		t.Fatalf("read_at = %v after replay, want the first read %v", rec.ReadAt, first)
	}
	if err := f.svc.MarkRead(ctx, "nt-missing", fxSelfRecipient, first); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("mark read unknown = %v, want NOT_FOUND", err)
	}
}

// ---- 装配契约:没有无库的 Service ----

func TestNewRequiresDB(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("New(Config{}) must panic on missing DB")
		}
	}()
	_ = New(Config{})
}
