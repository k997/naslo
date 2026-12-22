package notify

// 管理面告警事实摄入验收(naslo-m4m6 用户裁决):规则订阅照常 fan-out;
// 零规则时管理员底线行 SENT 直落、幂等重放接回原行、合并窗计数、恢复
// 作废沿用域语义;提交形状越界 typed 拒绝;无规则且无底线收件人诚实
// NOT_FOUND。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// ingestAdminRecipient 是 fixture 的可证管理员主体(naslo-rgaty 的管理类
// 收件人角色门:管理事实只投给可证管理员)。fixture 只认这一个主体为
// 管理员——普通用户(usr-normal)与未知主体都不可证。
const ingestAdminRecipient = "usr-admin"

func ingestFixture(t *testing.T) (*Service, *fakeClock) {
	t.Helper()
	db := openControlDB(t)
	ck := newFakeClock()
	return New(Config{
		DB: db, Clock: ck.Now, Notifiers: map[string]Notifier{"mem": &fakeNotifier{}},
		RecipientIsAdmin: func(_ context.Context, recipient string) (bool, error) {
			return recipient == ingestAdminRecipient, nil
		},
	}), ck
}

func ingestFact(eventID string) ManagementFact {
	return ManagementFact{
		EventID:     eventID,
		Producer:    "manager",
		IncidentKey: "manager:smart:disk-01",
		Kind:        KindAlert,
		Severity:    SeverityWarning,
		SubjectRef:  "disk-01",
		Reason:      "SMART health degraded",
		Summary:     "SMART attributes degraded on disk-01",
	}
}

func TestIngestManagementFactAdminFloor(t *testing.T) {
	svc, _ := ingestFixture(t)
	res, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-floor-0001"), []string{"usr-admin"})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !res.Created || len(res.UIDs) != 1 {
		t.Fatalf("res = %+v, want one created floor row", res)
	}
	page, err := svc.List(context.Background(), ListQuery{Recipient: "usr-admin"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Records) != 1 {
		t.Fatalf("admin list has %d rows, want 1", len(page.Records))
	}
	row := page.Records[0]
	if row.Recipient != "usr-admin" || row.Channel != "" || row.State != StateSent {
		t.Fatalf("floor row = %+v, want recipient=usr-admin channel='' state=SENT", row)
	}
	if !strings.Contains(row.Title, "manager: SMART health degraded") {
		t.Fatalf("title %q missing producer prefix", row.Title)
	}
	// 重放同 EventID:接回原行,零新增。
	if _, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-floor-0001"), []string{"usr-admin"}); err != nil {
		t.Fatalf("replay: %v", err)
	}
	page, _ = svc.List(context.Background(), ListQuery{Recipient: "usr-admin"})
	if len(page.Records) != 1 {
		t.Fatalf("replay created a second row (%d), want idempotent replay", len(page.Records))
	}
}

func TestIngestManagementFactRulesTakePrecedence(t *testing.T) {
	svc, _ := ingestFixture(t)
	if _, err := svc.AddRule(context.Background(), Rule{
		Name: "disk-watch", Recipient: "usr-admin", Channel: "mem",
		Selector: Selector{Severities: []string{string(SeverityWarning)}, Kinds: []string{string(KindAlert)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	res, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-rules-0001"), []string{"usr-admin"})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(res.UIDs) != 1 {
		t.Fatalf("res = %+v, want exactly the rule row", res)
	}
	page, _ := svc.List(context.Background(), ListQuery{Recipient: "usr-admin"})
	if len(page.Records) != 1 || page.Records[0].Channel != "mem" {
		t.Fatalf("rows = %+v, want single rule row via channel mem", page.Records)
	}
}

func TestIngestManagementFactMergeWindowAndRecovery(t *testing.T) {
	svc, ck := ingestFixture(t)
	if _, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-mw-0001"), []string{"usr-admin"}); err != nil {
		t.Fatalf("first alert: %v", err)
	}
	ck.Advance(4 * time.Minute)
	replay := ingestFact("evt-mw-0002")
	if _, err := svc.IngestManagementFact(context.Background(), replay, []string{"usr-admin"}); err != nil {
		t.Fatalf("second alert in window: %v", err)
	}
	page, _ := svc.List(context.Background(), ListQuery{Recipient: "usr-admin"})
	if len(page.Records) != 1 || page.Records[0].Occurrences != 2 {
		t.Fatalf("in-window alert should merge occurrences (=2), got %+v", page.Records)
	}
	recovery := ingestFact("evt-mw-0003")
	recovery.Kind = KindRecovery
	recovery.Severity = SeverityInfo
	if _, err := svc.IngestManagementFact(context.Background(), recovery, []string{"usr-admin"}); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	page, _ = svc.List(context.Background(), ListQuery{Recipient: "usr-admin"})
	var kinds []Kind
	for _, it := range page.Records {
		kinds = append(kinds, it.Kind)
	}
	if !strings.Contains(fmt.Sprintf("%v", kinds), string(KindRecovery)) {
		t.Fatalf("recovery row missing, kinds = %v", kinds)
	}
}

func TestIngestManagementFactValidationAndHonestNotFound(t *testing.T) {
	svc, _ := ingestFixture(t)
	bad := ingestFact("short")
	bad.Producer = "Manager"
	if _, err := svc.IngestManagementFact(context.Background(), bad, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("producer with uppercase should be schema-invalid, got %v", err)
	}
	if _, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-none-0001"), nil); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("no rules + no floor should be typed NOT_FOUND, got %v", err)
	}
	if _, err := svc.IngestManagementFact(context.Background(), ingestFact("evt-val-0009"), nil); err == nil || !strings.Contains(err.Error(), "NOT_FOUND") {
		t.Fatalf("no rules + no floor = typed NOT_FOUND, got %v", err)
	}
}
