package notify

// rules_rolefilter_test.go — naslo-rgaty 强读法钉测(2026-11-18 代裁决:
// §11.3「投递范围由 Core 按告警分类与用户角色决定;管理告警默认仅面向
// 管理员」按字面兑现)。
//
// 强读法语义:
//   - 管理类消息 = 经 IngestManagementFact 摄入的管理面事实(唯一管理面
//     入口,分类是来源面而非 severity 启发式);
//   - 命中规则的收件人必须是可证的活跃管理员,否则跳过该规则并计数
//     (EnqueueResult.Suppressed,不静默丢弃);
//   - 命中规则全被跳过时管理员底线兜底——管理告警不因「规则都指向普通
//     用户」而丢失;
//   - 角色证据通道失效 fail-closed typed 拒绝;装配未注入角色缝同样拒绝;
//   - 用户面消息(异常登录告警等 Enqueue 发布)不做角色过滤,不误伤。
//
// 修前红:admin 建 recipient=普通用户、severities=[ERROR] 的规则后,SMART
// 故障类管理事实被原样投递给该普通用户。逐字失败输出存档
// /tmp/rgaty-red.log("normal user received 1 management record(s), want 0")。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// smartFaultFact 是一条 SMART 故障类的管理面事实:severity ERROR 让
// severities=[ERROR] 的规则命中,subjectRef 走磁盘轴词汇(disk-)。
func smartFaultFact(eventID string) ManagementFact {
	return ManagementFact{
		EventID:     eventID,
		Producer:    "manager",
		IncidentKey: "manager:smart:disk-01",
		Kind:        KindAlert,
		Severity:    SeverityError,
		SubjectRef:  "disk-/dev/sda",
		Reason:      "SMART health degraded",
		Summary:     "SMART overall-health self-assessment failed on /dev/sda",
	}
}

// TestManagementFactSuppressedForNonAdminRuleRecipient 是票面钉测:管理
// 事实 + 指向普通用户的命中规则 → 该普通用户零记录。
func TestManagementFactSuppressedForNonAdminRuleRecipient(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "smart-to-user",
		Recipient: "usr-normal",
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	res, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0001"), []string{ingestAdminRecipient})
	if err != nil {
		t.Fatalf("ingest management fact: %v", err)
	}
	if res.Suppressed != 1 {
		t.Fatalf("suppressed = %d, want 1 (the non-admin rule must be skipped and counted)", res.Suppressed)
	}
	page, err := svc.List(ctx, ListQuery{Recipient: "usr-normal"})
	if err != nil {
		t.Fatalf("list normal user: %v", err)
	}
	if len(page.Records) != 0 {
		t.Fatalf("normal user received %d management record(s): %+v (管理告警默认仅面向管理员,指向普通用户的命中规则必须跳过)", len(page.Records), page.Records)
	}
}

// TestManagementFactRoleGateKeepsAdminRules:管理员规则照常投递,普通用户
// 规则被跳过;计数与收件面同时可断言。
func TestManagementFactRoleGateKeepsAdminRules(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	for _, r := range []Rule{
		{Name: "smart-to-admin", Recipient: ingestAdminRecipient, Channel: "mem",
			Selector: Selector{Severities: []string{string(SeverityError)}}},
		{Name: "smart-to-user", Recipient: "usr-normal", Channel: "mem",
			Selector: Selector{Severities: []string{string(SeverityError)}}},
	} {
		if _, err := svc.AddRule(ctx, r); err != nil {
			t.Fatalf("add rule %q: %v", r.Name, err)
		}
	}
	res, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0002"), []string{ingestAdminRecipient})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Suppressed != 1 {
		t.Fatalf("suppressed = %d, want 1", res.Suppressed)
	}
	if len(res.UIDs) != 1 {
		t.Fatalf("uids = %v, want exactly the admin rule row", res.UIDs)
	}
	adminPage, _ := svc.List(ctx, ListQuery{Recipient: ingestAdminRecipient})
	if len(adminPage.Records) != 1 || adminPage.Records[0].Channel != "mem" {
		t.Fatalf("admin rows = %+v, want one rule row via the mem channel", adminPage.Records)
	}
	userPage, _ := svc.List(ctx, ListQuery{Recipient: "usr-normal"})
	if len(userPage.Records) != 0 {
		t.Fatalf("normal user rows = %+v, want none", userPage.Records)
	}
}

// TestManagementFactAllRulesSuppressedFallsToAdminFloor:命中规则全被跳过
// 时管理员底线兜底——管理告警不因「规则都指向普通用户」而丢失。
func TestManagementFactAllRulesSuppressedFallsToAdminFloor(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "smart-to-user",
		Recipient: "usr-normal",
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	res, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0003"), []string{ingestAdminRecipient})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Suppressed != 1 {
		t.Fatalf("suppressed = %d, want 1", res.Suppressed)
	}
	if len(res.UIDs) != 1 {
		t.Fatalf("uids = %v, want the admin floor row", res.UIDs)
	}
	adminPage, _ := svc.List(ctx, ListQuery{Recipient: ingestAdminRecipient})
	if len(adminPage.Records) != 1 || adminPage.Records[0].Channel != "" ||
		adminPage.Records[0].State != StateSent {
		t.Fatalf("admin floor rows = %+v, want one channel-less SENT row", adminPage.Records)
	}
	userPage, _ := svc.List(ctx, ListQuery{Recipient: "usr-normal"})
	if len(userPage.Records) != 0 {
		t.Fatalf("normal user rows = %+v, want none", userPage.Records)
	}
}

// TestUserClassMessagesAreNotRoleFiltered:用户面消息(异常登录告警等
// Enqueue 发布)照常投给普通用户——强读法只收紧管理面,不误伤用户面。
func TestUserClassMessagesAreNotRoleFiltered(t *testing.T) {
	svc, ck := ingestFixture(t)
	ctx := context.Background()
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "login-alert-to-user",
		Recipient: "usr-normal",
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}, Kinds: []string{string(KindAlert)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	res, err := svc.Enqueue(ctx, "login-alert/1", Message{
		Title:      "Security alert: successful login after repeated failures",
		Body:       "A login succeeded after 3 failed attempts.",
		Severity:   SeverityWarning,
		Kind:       KindAlert,
		SubjectRef: "usr-normal",
	})
	if err != nil {
		t.Fatalf("enqueue user fact: %v", err)
	}
	if res.Suppressed != 0 || len(res.UIDs) != 1 {
		t.Fatalf("user-class fan-out = %+v, want one delivered record and zero suppressions", res)
	}
	page, _ := svc.List(ctx, ListQuery{Recipient: "usr-normal"})
	if len(page.Records) != 1 {
		t.Fatalf("normal user rows = %d, want 1 (user-class facts are not role-filtered)", len(page.Records))
	}
	if _, err := svc.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("run once: %v", err)
	}
}

// TestManagementFactRoleEvidenceFailureIsTyped:角色证据通道失效 fail-
// closed——typed 上抛,绝不把「读不出角色」当作「可以投」(纪律 5)。
func TestManagementFactRoleEvidenceFailureIsTyped(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	svc.recipientAdmin = func(context.Context, string) (bool, error) {
		return false, errs.E(errs.CodeInternal, "identity role read failed")
	}
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "smart-to-admin",
		Recipient: ingestAdminRecipient,
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if _, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0004"), []string{ingestAdminRecipient}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("role evidence failure = %v, want typed INTERNAL", err)
	}
	page, _ := svc.List(ctx, ListQuery{Recipient: ingestAdminRecipient})
	if len(page.Records) != 0 {
		t.Fatalf("admin rows = %d, want 0 (fail-closed: no role evidence, no delivery)", len(page.Records))
	}
}

// TestManagementFactWithoutRoleSeamIsRefused:装配未注入角色缝时管理类
// 命中 typed 拒绝——「不知道收件人角色」绝不默认放行。
func TestManagementFactWithoutRoleSeamIsRefused(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	svc.recipientAdmin = nil
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "smart-to-admin",
		Recipient: ingestAdminRecipient,
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	_, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0005"), []string{ingestAdminRecipient})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing role seam = %v, want typed INTERNAL refusal", err)
	}
	page, _ := svc.List(ctx, ListQuery{Recipient: ingestAdminRecipient})
	if len(page.Records) != 0 {
		t.Fatalf("admin rows = %d, want 0 (no role evidence seam, no management fan-out)", len(page.Records))
	}
}

// TestManagementFactNonAdminRuleDoesNotConsumeFloor:被跳过的普通用户规则
// 不得让「零规则」兜底逻辑认为已投递——底线必须在存活规则为零时执行。
func TestManagementFactNonAdminRuleDoesNotConsumeFloor(t *testing.T) {
	svc, _ := ingestFixture(t)
	ctx := context.Background()
	if _, err := svc.AddRule(ctx, Rule{
		Name:      "smart-to-user",
		Recipient: "usr-normal",
		Channel:   "mem",
		Selector:  Selector{Severities: []string{string(SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	// 底线收件人为空:规则被角色门跳空之后没有任何合法收件人 →
	// typed NOT_FOUND(诚实:没有可投递对象),不是静默零投。
	_, err := svc.IngestManagementFact(ctx, smartFaultFact("evt-role-0006"), nil)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("suppressed-only ingest = %v, want typed NOT_FOUND (no legal recipient)", err)
	}
}
