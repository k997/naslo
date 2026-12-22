package notify

// 恢复优先验收(§11.3 合并语义的恢复半边):
//   - incident resolved 到达 → 同 incident 未决(PENDING)告警作废,
//     不再发送;
//   - 已 SENDING(在途)的告警无法召回——at-least-once 不假装能撤回
//     已派发;
//   - 投递序:恢复记录在同刻到期的扫描中先于普通告警。

import (
	"testing"
	"time"
)

func recoveryMessage(incident string) Message {
	m := alertMessage()
	m.Kind = KindRecovery
	m.IncidentKey = incident
	m.Title = "disk recovered"
	return m
}

// ---- incident resolved 到达:未决告警作废,恢复优先送达 ----

func TestRecoverySupersedesUnsentAlert(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()
	alert := alertMessage()
	alert.IncidentKey = "disk-1"
	res := f.publish("alert-1", alert)
	uid := res.UIDs[0]

	rec := f.publish("recover-1", recoveryMessage("disk-1"))
	if rec.Superseded != 1 {
		t.Fatalf("recovery superseded = %d, want 1", rec.Superseded)
	}
	if !rec.Created {
		t.Fatalf("recovery must create its own record: %+v", rec)
	}

	// 未决告警:EXPIRED,原因记录在 last_error——站内事实保留。
	ar := f.rec(uid)
	if ar.State != StateExpired {
		t.Fatalf("alert state = %s, want EXPIRED", ar.State)
	}
	if ar.LastError != supersedeByRecovery {
		t.Fatalf("alert last_error = %q, want %q", ar.LastError, supersedeByRecovery)
	}

	// 投递:只有恢复通知发出,被作废的告警永不打扰。
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("run: %v", err)
	}
	sends := f.nb.sends()
	if len(sends) != 1 {
		t.Fatalf("sends = %d, want 1 (superseded alert never sends)", len(sends))
	}
	if sends[0].Kind != KindRecovery {
		t.Fatalf("sent kind = %s, want RECOVERY", sends[0].Kind)
	}
	if ar := f.rec(uid); ar.State == StateSent {
		t.Fatal("superseded alert must never reach SENT")
	}
	if rr := f.rec(rec.UIDs[0]); rr.State != StateSent {
		t.Fatalf("recovery state = %s, want SENT", rr.State)
	}
}

// ---- 恢复在投递序上优先于普通告警 ----

func TestRecoveryDeliveredBeforePendingAlert(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()
	alert := alertMessage()
	alert.IncidentKey = "disk-2"
	res := f.publish("alert-2", alert)
	uid := res.UIDs[0]

	// 让告警进入"在途"(SENDING):崩溃注入让第一次 pass 在发送后
	// 截停——此时恢复到达,在途告警不可作废(at-least-once 不假装
	// 能撤回已派发)。
	f.nb.setCrash("alert-2/"+f.rules()[0].UID, true)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err == nil {
		t.Fatal("crash injection must abort the pass")
	}
	f.nb.setCrash("alert-2/"+f.rules()[0].UID, false)
	if rec := f.rec(uid); rec.State != StateSending {
		t.Fatalf("alert state = %s, want SENDING", rec.State)
	}

	// 恢复 1 分钟后到达:Superseded=0(在途),但恢复自己入队。
	f.clock.Advance(time.Minute)
	rr := f.publish("recover-2", recoveryMessage("disk-2"))
	if rr.Superseded != 0 {
		t.Fatalf("in-flight alert must not be superseded, got %d", rr.Superseded)
	}

	// 租约到期后:两条都 PENDING 且都已到期;投递序恢复优先。
	f.clock.Advance(SendingLease + time.Second)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("recovery run: %v", err)
	}
	sends := f.nb.sends()
	if len(sends) != 3 {
		t.Fatalf("sends = %d, want 3 (crashed send, recovery first, alert resend)", len(sends))
	}
	if sends[1].Kind != KindRecovery {
		t.Fatalf("second send = %s, want RECOVERY (恢复通知优先于未决告警)", sends[1].Kind)
	}
	if sends[2].Kind != KindAlert {
		t.Fatalf("third send = %s, want ALERT after the recovery", sends[2].Kind)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("alert state = %s, want SENT", rec.State)
	}
	if rec := f.rec(rr.UIDs[0]); rec.State != StateSent {
		t.Fatalf("recovery state = %s, want SENT", rec.State)
	}
}

// ---- 作废只针对未决告警;恢复自己不受任何退避/合并约束 ----

func TestRecoveryBypassesMergeAndArrivesAsFact(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()
	alert := alertMessage()
	alert.IncidentKey = "disk-3"
	// 两条告警在窗内:第二条被合并(计数 2)。
	f.publish("alert-3a", alert)
	f.clock.Advance(time.Minute)
	merged := f.publish("alert-3b", alert)
	if !merged.Merged {
		t.Fatal("second in-window alert must merge")
	}
	// 恢复到达:作废合并后的单条未决告警。
	f.clock.Advance(30 * time.Second)
	rec := f.publish("recover-3", recoveryMessage("disk-3"))
	if rec.Superseded != 1 {
		t.Fatalf("superseded = %d, want 1 (the merged record)", rec.Superseded)
	}
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	sends := f.nb.sends()
	if len(sends) != 1 || sends[0].Kind != KindRecovery {
		t.Fatalf("sends = %+v, want exactly one RECOVERY send", sends)
	}
}
