package notify

// 真实渠道落地(uty.6)后的域侧钉测。生产渠道在 internal/platform/
// smtpmail 与 internal/platform/webhook(platform 不 import domain,
// 组装层把 Notification 投影为渠道载荷);本文件钉的是域与渠道之间
// 不变的契约,不是渠道内部:
//
//   - 「渠道不可用时显示原因」(§11.3):渠道错误文本逐字进入站内记录
//     的 last_error(512 字节 rune 边界截断),不吞错、不改写;
//   - 「站内持久记录是事实源,Push 是尽力送达提示」:渠道持续失败、
//     直至生命周期耗尽,记录本身不丢、可读、已读状态独立照常落账、
//     合并窗照常折进、显式重投照常可走——通知面从不因渠道故障丢事实;
//   - 未注册渠道是配置错误,一次性 EXPIRED 并携带原因(重试永不自愈,
//     不无限重试一条永远发不出去的记录)。

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// representativeChannelErr 是生产渠道真实形状的失败原因(smtpmail 的
// STARTTLS 拒绝);域测试用它钉「原因逐字呈现」的呈现链。
const representativeChannelErr = "smtpmail: server relay.local:587 does not advertise STARTTLS; refusing to send in plaintext (policy require-starttls)"

// TestChannelFailureReasonIsVerbatimInRecord:渠道错误文本一字不改地
// 落进 last_error;超长错误在 512 字节处按 rune 边界截断,前缀完整、
// 不产生半个 UTF-8 序列。
func TestChannelFailureReasonIsVerbatimInRecord(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/1", alertMessage())
	uid := res.UIDs[0]

	f.nb.setErr(errors.New(representativeChannelErr))
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := f.rec(uid).LastError; got != representativeChannelErr {
		t.Fatalf("last_error = %q, want verbatim %q", got, representativeChannelErr)
	}

	// 超长错误:600 字节的 3 字节 rune,截断 ≤512 字节、合法 UTF-8、
	// 是原文前缀(截断是容量纪律,不是改写)。
	oversized := strings.Repeat("€", 200) // 3 字节 ×200 = 600 字节
	f.nb.setErr(errors.New(oversized))
	if _, err := f.svc.RunOnce(ctx, f.clock.Now().Add(10*time.Second)); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	got := f.rec(uid).LastError
	if len(got) > 512 {
		t.Fatalf("last_error is %d bytes, max 512", len(got))
	}
	if !utf8.ValidString(got) {
		t.Fatalf("last_error is not valid UTF-8: %q", got)
	}
	if !strings.HasPrefix(oversized, got) {
		t.Fatalf("last_error is not a prefix of the original error")
	}
	if got == oversized {
		t.Fatalf("oversized error must be truncated, got %d bytes", len(got))
	}
}

// TestTruncateErrTable 表驱动钉 truncateErr 的字节容量与 rune 边界纪律:
// 结果恒 ≤512 字节、恒为原文字节前缀、恒是完整 UTF-8 序列(修前红:
// 旧实现回退到边界后又切回 512,把半个 rune 写进 last_error)。
func TestTruncateErrTable(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"short ascii verbatim", "connection refused"},
		{"exactly 512 ascii", strings.Repeat("a", 512)},
		{"ascii cut at 512", strings.Repeat("b", 513)},
		{"2-byte runes aligned", strings.Repeat("é", 256)},          // 512B,恰好对齐
		{"2-byte runes straddling", strings.Repeat("é", 300)},       // 600B,切在序列中
		{"3-byte runes straddling", strings.Repeat("€", 200)},       // 600B
		{"4-byte runes aligned", strings.Repeat("\U0001F600", 128)}, // 512B 对齐
		{"ascii then 4-byte split", strings.Repeat("a", 510) + strings.Repeat("\U0001F600", 2)},
	}
	for _, tc := range cases {
		got := truncateErr(errors.New(tc.raw))
		if len(got) > 512 {
			t.Errorf("%s: %d bytes, max 512", tc.name, len(got))
		}
		if !utf8.ValidString(got) {
			t.Errorf("%s: truncated text is not valid UTF-8: %q", tc.name, got)
		}
		if !strings.HasPrefix(tc.raw, got) {
			t.Errorf("%s: result is not a prefix of the original", tc.name)
		}
		if got == tc.raw && len(tc.raw) > 512 {
			t.Errorf("%s: oversized input must be truncated", tc.name)
		}
	}
}

// TestUnregisteredChannelExpiresWithReason:渠道未注册是配置错误,重试
// 永不自愈 → 单次 pass 直接 EXPIRED 并携带逐字原因;一次都不发送。
func TestUnregisteredChannelExpiresWithReason(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	f.addRule(Rule{
		Name:      "ghost",
		Recipient: "usr-admin",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "ghost",
	})
	res := f.publish("src/2", alertMessage())
	if len(res.UIDs) != 2 {
		t.Fatalf("UIDs = %v, want fan-out to both rules", res.UIDs)
	}
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Expired != 1 {
		t.Fatalf("Expired = %d, want 1 (unregistered channel never retries)", stats.Expired)
	}
	if stats.Sent != 1 || stats.Failed != 0 {
		t.Fatalf("Sent = %d Failed = %d, want the registered mem rule delivered normally", stats.Sent, stats.Failed)
	}
	// 找到 ghost 那条记录:两条 fan-out,渠道名区分。
	var ghostUID string
	for _, uid := range res.UIDs {
		if f.rec(uid).Channel == "ghost" {
			ghostUID = uid
		}
	}
	rec := f.rec(ghostUID)
	if rec.State != StateExpired {
		t.Fatalf("state = %s, want EXPIRED", rec.State)
	}
	if want := "no notifier registered for channel ghost"; rec.LastError != want {
		t.Fatalf("last_error = %q, want %q", rec.LastError, want)
	}
	// 时间前进也不复活:EXPIRED 只能显式重投。
	f.clock.Advance(DeliveryLifetime + time.Second)
	if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if rec := f.rec(ghostUID); rec.State != StateExpired {
		t.Fatalf("state after lifetime = %s, want still EXPIRED", rec.State)
	}
}

func TestPermanentChannelFailureExpiresWithoutBackoffRetry(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	res := f.publish("src/permanent", alertMessage())
	uid := res.UIDs[0]
	f.nb.setErr(&PermanentSendError{Reason: "provider rejected INVALID_ARGUMENT"})

	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Expired != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v, want one terminal expiration and no retry failure", stats)
	}
	if rec := f.rec(uid); rec.State != StateExpired || rec.Attempts != 1 ||
		rec.LastError != "notify: permanent channel failure: provider rejected INVALID_ARGUMENT" || !rec.LeaseExpires.IsZero() {
		t.Fatalf("terminal readback = %+v", rec)
	}

	f.clock.Advance(DeliveryLifetime)
	stats, err = f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("run after lifetime: %v", err)
	}
	if stats.Sent != 0 || stats.Failed != 0 || stats.Expired != 0 || len(f.nb.sends()) != 1 {
		t.Fatalf("terminal failure was retried: stats=%+v sends=%d", stats, len(f.nb.sends()))
	}
}

// TestStationRecordSurvivesTotalChannelFailure 是「站内持久记录是事实源,
// Push 是尽力送达提示」的钉测:渠道全程失败、退避链走满、记录 EXPIRED
// 之后——
//
//   - 记录仍可读,标题/正文/计数原样(事实没丢);
//   - last_error 携带最后一次尝试的逐字原因(Push 侧的失败如实呈现);
//   - 已读状态独立落账(已读不依赖送达);
//   - 合并窗照常把后续 occurrence 折进失败中的记录(计数不丢);
//   - 显式重投是唯一出路,渠道恢复后同幂等键补发成功。
func TestStationRecordSurvivesTotalChannelFailure(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	msg := alertMessage()
	msg.IncidentKey = "disk-st-1"
	res := f.publish("src/3", msg)
	uid := res.UIDs[0]
	t0 := f.clock.Now()
	f.nb.setErr(errors.New(representativeChannelErr))

	// 第 1 次尝试失败(退避 10s 起)。
	if _, err := f.svc.RunOnce(ctx, t0); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if rec := f.rec(uid); rec.State != StateFailed || rec.Attempts != 1 {
		t.Fatalf("after 1st attempt state=%s attempts=%d, want FAILED/1", rec.State, rec.Attempts)
	}

	// 渠道仍坏:合并窗内的后续 occurrence 折进失败中的记录(occurrences
	// 递增、不新增记录)——事实流不因渠道故障中断。
	f.clock.Set(t0.Add(time.Minute))
	second := msg
	second.Body = "second occurrence"
	res2 := f.publish("src/4", second)
	if !res2.Merged {
		t.Fatalf("second occurrence must fold into the failed record, got %+v", res2)
	}
	if len(res2.UIDs) != 1 || res2.UIDs[0] != uid {
		t.Fatalf("fold returned %v, want the existing record %s", res2.UIDs, uid)
	}
	if f.rowCount() != 1 {
		t.Fatalf("rows = %d, want 1 (occurrence folded, not a new record)", f.rowCount())
	}
	if rec := f.rec(uid); rec.Occurrences != 2 {
		t.Fatalf("occurrences = %d, want 2", rec.Occurrences)
	}

	// 已读状态独立落账:渠道坏着,站内已读照常生效且幂等。
	if err := f.svc.MarkRead(ctx, uid, fxSelfRecipient, f.clock.Now()); err != nil {
		t.Fatalf("mark read while channel down: %v", err)
	}
	if err := f.svc.MarkRead(ctx, uid, fxSelfRecipient, f.clock.Now().Add(time.Hour)); err != nil {
		t.Fatalf("mark read replay: %v", err)
	}
	if rec := f.rec(uid); rec.ReadAt.IsZero() {
		t.Fatal("read_at must be recorded even while delivery is failing")
	}

	// 退避链走满直到生命周期耗尽:每次 pass 恰好一次尝试(attempts
	// 记账),EXPIRED 后自动通道永不再发。
	attempts := 1
	f.clock.Set(t0.Add(10 * time.Second))
	for i := 0; i < 64; i++ {
		if _, err := f.svc.RunOnce(ctx, f.clock.Now()); err != nil {
			t.Fatalf("run at %v: %v", f.clock.Now(), err)
		}
		rec := f.rec(uid)
		if rec.State == StateExpired {
			break
		}
		if rec.Attempts != attempts+1 {
			t.Fatalf("attempts = %d, want %d (one attempt per pass)", rec.Attempts, attempts+1)
		}
		attempts = rec.Attempts
		f.clock.Set(f.clock.Now().Add(time.Hour))
	}
	rec := f.rec(uid)
	if rec.State != StateExpired {
		t.Fatalf("state = %s, want EXPIRED after the bounded retry chain", rec.State)
	}
	// EXPIRED 的原因如实呈现是哪一种终态:生命周期耗尽(渠道失败原因在
	// FAILED 阶段已逐字呈现,见上方与本文件第一条钉测)。
	if rec.LastError != "delivery lifetime exceeded" {
		t.Fatalf("last_error = %q, want the expiry reason", rec.LastError)
	}
	// 事实原样:标题/正文/计数/已读全部还在。
	if rec.Title != "disk degraded" || rec.Body != "SMART reports reallocated sectors" || rec.Occurrences != 2 {
		t.Fatalf("record content drifted: %+v", rec)
	}
	if rec.ReadAt.IsZero() {
		t.Fatal("read_at lost across the retry chain")
	}

	// 显式重投是唯一出路:渠道恢复后同幂等键补发成功。
	if err := f.svc.Requeue(ctx, uid, "usr-admin", "STARTTLS now available"); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	f.nb.setErr(nil)
	stats, err := f.svc.RunOnce(ctx, f.clock.Now())
	if err != nil {
		t.Fatalf("final run: %v", err)
	}
	if stats.Sent != 1 {
		t.Fatalf("Sent = %d, want 1", stats.Sent)
	}
	if rec := f.rec(uid); rec.State != StateSent {
		t.Fatalf("state = %s, want SENT", rec.State)
	}
	// 同一逻辑事实共 3 次渠道交接:1(首败)+ 走链中每次失败 + 重投后
	// 的成功。attempts 的总账与 sends 总数一致(渠道交接=尝试记账)。
	if n := len(f.nb.sends()); n != attempts+1 {
		t.Fatalf("total sends = %d, want %d (attempts ledger equals channel handoffs)", n, attempts+1)
	}
	if f.countAudit("notify.requeue") != 1 {
		t.Fatalf("requeue audit rows = %d, want 1", f.countAudit("notify.requeue"))
	}
}
