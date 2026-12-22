package notify

// 规则校验清单验收(逐条、typed、不静默丢弃):ValidateRule 纯函数
// 覆盖每一行检查;AddRule 拒绝时注册表不变;fan-out 按轴匹配;
// 未命中规则的发布 typed 拒绝已在 machine_test 钉过。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
)

func validRule() Rule {
	return Rule{
		Name:      "ops",
		Recipient: "usr-admin",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "conn/webhook-1",
	}
}

func TestValidateRuleChecklist(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(r *Rule)
		contains string
	}{
		{"missing name", func(r *Rule) { r.Name = "" }, "name is required"},
		{"blank name", func(r *Rule) { r.Name = "   " }, "name is required"},
		{"long name", func(r *Rule) { r.Name = strings.Repeat("n", 129) }, "max 128"},
		{"control char name", func(r *Rule) { r.Name = "ops\nx" }, "control characters"},
		{"missing recipient", func(r *Rule) { r.Recipient = "" }, "recipient is required"},
		{"long recipient", func(r *Rule) { r.Recipient = strings.Repeat("u", 129) }, "max 128"},
		{"control char recipient", func(r *Rule) { r.Recipient = "usr\x001" }, "control characters"},
		{"remote https ref", func(r *Rule) { r.Channel = "https://evil.example/hook" }, "local connection reference"},
		{"remote http ref", func(r *Rule) { r.Channel = "http://10.0.0.1/x" }, "local connection reference"},
		{"authority form ref", func(r *Rule) { r.Channel = "//host/path" }, "local connection reference"},
		{"scheme-like ref", func(r *Rule) { r.Channel = "ftp://f/x" }, "local connection reference"},
		{"empty channel", func(r *Rule) { r.Channel = "" }, "local connection reference"},
		{"long channel", func(r *Rule) { r.Channel = strings.Repeat("c", 257) }, "local connection reference"},
		{"empty selector", func(r *Rule) { r.Selector = Selector{} }, "at least one criterion"},
		{"unknown severity", func(r *Rule) { r.Selector = Selector{Severities: []string{"LOUD"}} }, "not in the vocabulary"},
		{"duplicate severity", func(r *Rule) { r.Selector = Selector{Severities: []string{"INFO", "INFO"}} }, "duplicate"},
		{"unknown kind", func(r *Rule) { r.Selector = Selector{Kinds: []string{"REBOOT"}} }, "not in the vocabulary"},
		{"duplicate kind", func(r *Rule) { r.Selector = Selector{Kinds: []string{"ALERT", "ALERT"}} }, "duplicate"},
		{"control char prefix", func(r *Rule) { r.Selector = Selector{SubjectPrefix: "st-\n"} }, "control characters"},
		{"long prefix", func(r *Rule) { r.Selector = Selector{SubjectPrefix: strings.Repeat("p", 129)} }, "max 128"},
		{"caller-supplied uid", func(r *Rule) { r.UID = "nr-9" }, "uid is minted"},
	}
	for _, tc := range cases {
		r := validRule()
		tc.mutate(&r)
		problems := ValidateRule(r)
		if len(problems) == 0 {
			t.Errorf("%s: ValidateRule accepted the violation", tc.name)
			continue
		}
		joined := strings.Join(problems, "; ")
		if !strings.Contains(joined, tc.contains) {
			t.Errorf("%s: problems %q lack the reason %q", tc.name, joined, tc.contains)
		}
	}
	if problems := ValidateRule(validRule()); len(problems) != 0 {
		t.Fatalf("valid rule rejected: %v", problems)
	}
}

func TestValidateRuleMultiViolationListsAll(t *testing.T) {
	// 逐条校验 = 一次调用报告全部违规,调用方一次修完(不做逐条往返)。
	problems := ValidateRule(Rule{Name: "", Recipient: "", Channel: "https://x/y", Selector: Selector{}})
	if len(problems) < 4 {
		t.Fatalf("multi-violation rule got %d problems, want >= 4: %v", len(problems), problems)
	}
}

func TestAddRuleRejectsTypedAndKeepsRegistryIntact(t *testing.T) {
	f := newFx(t)
	before := len(f.rules())

	r := validRule()
	r.Channel = "https://push.example.com/hook"
	got, err := f.svc.AddRule(t.Context(), r)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("AddRule(bad channel) = %v, want typed SCHEMA_INVALID", err)
	}
	if got.UID != "" {
		t.Fatalf("rejected rule received a uid: %+v", got)
	}
	if len(f.rules()) != before {
		t.Fatalf("rejected rule entered the registry (silent accept)")
	}
}

func TestFanOutMatchesSelectorAxes(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()

	// 第二条规则:ERROR/CRITICAL 且 subject 前缀 "st-"。
	f.addRule(Rule{
		Name: "storage-ops", Recipient: "usr-storage",
		Selector: Selector{Severities: []string{string(SeverityError), string(SeverityCritical)}, SubjectPrefix: "st-"},
		Channel:  "mem",
	})

	// WARNING → 默认规则(唯一命中)。
	warn := alertMessage()
	warn.SubjectRef = "st-9"
	rw := f.publish("axis-warn", warn)
	if rw.Created {
		// 单规则命中
	}
	if len(rw.UIDs) != 1 {
		t.Fatalf("warning matched %d rules, want 1", len(rw.UIDs))
	}

	// ERROR + st- → 第二条规则。
	err1 := alertMessage()
	err1.Severity = SeverityError
	err1.SubjectRef = "st-42"
	re := f.publish("axis-err", err1)
	if len(re.UIDs) != 1 {
		t.Fatalf("error/st matched %d rules, want 1", len(re.UIDs))
	}

	// ERROR + 非 st- 前缀 → 无规则 → typed NOT_FOUND(不静默丢弃)。
	off := alertMessage()
	off.Severity = SeverityError
	off.SubjectRef = "sp-1"
	if _, err := f.svc.Enqueue(ctx, "axis-off", off); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unmatched publish = %v, want typed NOT_FOUND", err)
	}
}

func TestFanOutFansOutPerRuleAndReplays(t *testing.T) {
	f := newFx(t)
	// 第二条规则与默认规则同轴:同一消息 fan-out 两条记录。
	f.addRule(Rule{
		Name: "ops-copy", Recipient: "usr-oncall",
		Selector: Selector{Severities: []string{string(SeverityWarning)}},
		Channel:  "mem",
	})
	first := f.publish("fan/1", alertMessage())
	if len(first.UIDs) != 2 || !first.Created {
		t.Fatalf("fan-out = %+v, want 2 created", first)
	}
	// 同幂等键重发:两条都接回原记录,零新行(每规则复合键 UNIQUE)。
	second := f.publish("fan/1", alertMessage())
	if second.Created {
		t.Fatalf("replay created new rows: %+v", second)
	}
	if len(second.UIDs) != 2 {
		t.Fatalf("replay uids = %v, want 2", second.UIDs)
	}
	for i, uid := range first.UIDs {
		if second.UIDs[i] != uid {
			t.Fatalf("replay uid[%d] = %s, want %s", i, second.UIDs[i], uid)
		}
	}
	if n := f.rowCount(); n != 2 {
		t.Fatalf("rows = %d, want 2 (fan-out per rule, replay dedups)", n)
	}
}
