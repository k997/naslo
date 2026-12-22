package notify

// login_alert_floor_test.go — naslo-s1ynj 件3 钉测:登录告警在零规则订阅
// 时改走管理面兜底形态(EnqueueWithAdminFloor),活跃管理员站内可见
// (SENT 直落);规则命中路径行为不变(规则行、幂等键、渠道照旧)。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// loginAlertTestMessage 是一次异常登录事实的发布形状(contentcore
// login_alert_wiring.go 的逐字投影:WARNING/ALERT,SubjectRef=主体 UID,
// IncidentKey=login-alert/<LoginName>/<PeerIP>)。
func loginAlertTestMessage() Message {
	return Message{
		Title:       "Security alert: successful login after repeated failures",
		Body:        `A login for "alice" succeeded after 5 failed attempt(s) in the rate-limit window (principal usr-alice "alice", peer 203.0.113.9, at 2026-11-19T00:00:00Z).`,
		Severity:    SeverityWarning,
		Kind:        KindAlert,
		SubjectRef:  "usr-alice",
		IncidentKey: "login-alert/alice/203.0.113.9",
	}
}

// newFxNoRules 是无规则订阅的装置(生产现实:零通知规则部署)。
func newFxNoRules(t *testing.T) *fx {
	t.Helper()
	f := &fx{t: t, db: openControlDB(t), clock: newFakeClock(), nb: &fakeNotifier{}}
	f.svc = New(Config{
		DB:        f.db,
		Clock:     f.clock.Now,
		Notifiers: map[string]Notifier{"mem": f.nb},
	})
	return f
}

// TestLoginAlertFallsToAdminFloorWhenNoRuleSubscribes 钉 naslo-s1ynj 件3:
// 修复前 Enqueue 的 typed NOT_FOUND 被发布器接受并停止——零通知规则部署
// 下『失败后成功登录』(口令被穷举到的真实边沿)只留一行日志,不达任何
// 管理员。兜底形态 = 管理面事实(IngestManagementFact 同款):零规则命中
// 时按管理员底线策略对装配解析的活跃管理员落站内行,SENT 直落(站内
// 记录即送达事实源)。
func TestLoginAlertFallsToAdminFloorWhenNoRuleSubscribes(t *testing.T) {
	f := newFxNoRules(t)
	ctx := context.Background()
	msg := loginAlertTestMessage()
	key := "lwa-floorpin000001"

	// 现状钉:零规则 Enqueue 是 typed NOT_FOUND,站内零行(这是兜底存在
	// 的原因,不是兜底的结果)。
	if _, err := f.svc.Enqueue(ctx, key, msg); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("zero-rule enqueue err = %v, want typed NOT_FOUND", err)
	}
	if n := f.rowCount(); n != 0 {
		t.Fatalf("zero-rule enqueue left %d rows, want none", n)
	}

	// 兜底:同一事实、同一键,活跃管理员站内可见。
	res, err := f.svc.EnqueueWithAdminFloor(ctx, key, msg, []string{"usr-admin"})
	if err != nil {
		t.Fatalf("admin-floor fallback = %v, want the alert delivered in-site", err)
	}
	if !res.Created || len(res.UIDs) != 1 {
		t.Fatalf("fallback result = %+v, want one created row", res)
	}
	rec := f.rec(res.UIDs[0])
	if rec.Recipient != "usr-admin" {
		t.Fatalf("floor row recipient = %q, want the active admin", rec.Recipient)
	}
	if rec.Channel != "" {
		t.Fatalf("floor row channel = %q, want the floor channel (empty = no external delivery)", rec.Channel)
	}
	if rec.State != StateSent {
		t.Fatalf("floor row state = %q, want SENT (the in-site record is the delivery fact)", rec.State)
	}
	if rec.Kind != KindAlert || rec.Severity != SeverityWarning || rec.IncidentKey != msg.IncidentKey || rec.SubjectRef != "usr-alice" {
		t.Fatalf("floor row fact = %+v, want the login-alert identity carried through", rec)
	}
	if rec.Title != "core: "+msg.Title {
		t.Fatalf("floor row title = %q, want the management-face producer prefix on the original title", rec.Title)
	}
	if !strings.Contains(rec.Body, "alice") || !strings.Contains(rec.Body, "203.0.113.9") {
		t.Fatalf("floor row body must carry the checkable evidence, got %q", rec.Body)
	}
}

// TestLoginAlertFallbackReplaysIdempotent 钉兜底的 at-least-once 语义:
// 同一键重放接回原行,不重复打扰(管理面底线行的幂等沿用)。
func TestLoginAlertFallbackReplaysIdempotent(t *testing.T) {
	f := newFxNoRules(t)
	ctx := context.Background()
	msg := loginAlertTestMessage()
	key := "lwa-floorpin000002"
	if _, err := f.svc.EnqueueWithAdminFloor(ctx, key, msg, []string{"usr-admin"}); err != nil {
		t.Fatalf("first fallback: %v", err)
	}
	res, err := f.svc.EnqueueWithAdminFloor(ctx, key, msg, []string{"usr-admin"})
	if err != nil {
		t.Fatalf("replayed fallback: %v", err)
	}
	if res.Created || res.Merged {
		t.Fatalf("replayed fallback reported Created=%v Merged=%v, want a replay of the original row", res.Created, res.Merged)
	}
	if n := f.rowCount(); n != 1 {
		t.Fatalf("rows after replay = %d, want 1", n)
	}
}

// TestLoginAlertRuleHitPathUnchanged 钉 naslo-s1ynj 件3 的回归腿:规则
// 命中路径行为不变——规则行照常(用户类规则、规则渠道、规则幂等键),
// 不走管理面兜底、不落底线行。
func TestLoginAlertRuleHitPathUnchanged(t *testing.T) {
	f := newFx(t) // fixture 默认规则:WARNING → usr-admin / mem
	ctx := context.Background()
	msg := loginAlertTestMessage()
	key := "lwa-rulepin0000001"

	res, err := f.svc.EnqueueWithAdminFloor(ctx, key, msg, []string{"usr-admin"})
	if err != nil {
		t.Fatalf("rule-hit publish = %v, want the rule fan-out", err)
	}
	if !res.Created || len(res.UIDs) != 1 {
		t.Fatalf("rule-hit result = %+v, want one rule row", res)
	}
	rec := f.rec(res.UIDs[0])
	if rec.Recipient != "usr-admin" || rec.Channel != "mem" {
		t.Fatalf("rule row = recipient %q channel %q, want the rule's recipient and channel", rec.Recipient, rec.Channel)
	}
	// 幂等键是发布方键 + 规则 UID(用户类发布键空间),不是管理面的
	// mgmt/ 前缀——同一事实没有以两种身份落两行。
	if !strings.HasPrefix(rec.IdempotencyKey, key+"/") || strings.HasPrefix(rec.IdempotencyKey, "mgmt/") {
		t.Fatalf("rule row idempotency key = %q, want the publisher key + rule uid form", rec.IdempotencyKey)
	}
	if f.rowCount() != 1 {
		t.Fatalf("rows = %d, want exactly the rule row (no floor row alongside)", f.rowCount())
	}
}
