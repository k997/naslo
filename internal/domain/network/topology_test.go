package network

// Bond/VLAN/Bridge/防火墙模型与词表的测试:封闭词表、组合约束、
// 外部规则保留闸(票面验收:外部防火墙规则不被触碰)。

import (
	"errors"
	"testing"

	"naslo/internal/errs"
)

func TestValidateBondSpec(t *testing.T) {
	ok := BondSpec{Name: "bond0", Mode: "active-backup", Members: []string{"eth0", "eth1"}, Miimon: 100, Primary: "eth0"}
	if err := ValidateBondSpec(ok); err != nil {
		t.Fatalf("ValidateBondSpec(ok) = %v", err)
	}
	bad := []struct {
		spec  BondSpec
		field string
	}{
		{BondSpec{Name: "", Mode: "active-backup", Members: []string{"eth0"}}, "name"},
		{BondSpec{Name: "bond0", Mode: "round-robin", Members: []string{"eth0"}}, "mode"},                       // 词表外
		{BondSpec{Name: "bond0", Mode: "active-backup", Members: nil}, "members"},                               // 空成员
		{BondSpec{Name: "bond0", Mode: "active-backup", Members: []string{"bond0"}}, "members"},                 // 含自身
		{BondSpec{Name: "bond0", Mode: "active-backup", Members: []string{"eth0", "eth0"}}, "members"},          // 重复
		{BondSpec{Name: "bond0", Mode: "802.3ad", Members: []string{"eth0"}, Primary: "eth0"}, "primary"},       // 模式不支持 primary
		{BondSpec{Name: "bond0", Mode: "active-backup", Members: []string{"eth0"}, Primary: "eth9"}, "primary"}, // primary 不在成员里
		{BondSpec{Name: "bond0", Mode: "active-backup", Members: []string{"eth0"}, Miimon: -1}, "miimon"},
	}
	for _, c := range bad {
		err := ValidateBondSpec(c.spec)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
			t.Errorf("ValidateBondSpec(%+v) = %v, want %s", c.spec, err, CodeIntentInvalid)
			continue
		}
		if e.Details["field"] != c.field {
			t.Errorf("ValidateBondSpec(%+v) field = %q, want %q", c.spec, e.Details["field"], c.field)
		}
	}
}

func TestValidateVLANSpec(t *testing.T) {
	if err := ValidateVLANSpec(VLANSpec{Name: "eth0.100", Parent: "eth0", ID: 100}); err != nil {
		t.Fatalf("ok vlan = %v", err)
	}
	bad := []VLANSpec{
		{Name: "eth0.100", Parent: "eth0", ID: 0},    // ID 下界
		{Name: "eth0.100", Parent: "eth0", ID: 4095}, // ID 上界
		{Name: "vlan10", Parent: "vlan10", ID: 10},   // 与父同名
		{Name: "", Parent: "eth0", ID: 10},
	}
	for _, s := range bad {
		if err := ValidateVLANSpec(s); err == nil {
			t.Errorf("ValidateVLANSpec(%+v) must refuse", s)
		}
	}
}

func TestValidateBridgeSpec(t *testing.T) {
	if err := ValidateBridgeSpec(BridgeSpec{Name: "br-lan", Members: []string{"eth0", "eth1"}, STP: "on"}); err != nil {
		t.Fatalf("ok bridge = %v", err)
	}
	if err := ValidateBridgeSpec(BridgeSpec{Name: "br-lan", STP: ""}); err != nil {
		t.Fatalf("empty bridge with default stp = %v", err)
	}
	bad := []BridgeSpec{
		{Name: "br-lan", Members: []string{"br-lan"}},       // 含自身
		{Name: "br-lan", Members: []string{"eth0", "eth0"}}, // 重复
		{Name: "br-lan", STP: "maybe"},                      // 词表外
		{Name: "", STP: "on"},
	}
	for _, s := range bad {
		if err := ValidateBridgeSpec(s); err == nil {
			t.Errorf("ValidateBridgeSpec(%+v) must refuse", s)
		}
	}
}

func TestValidateFirewallRule(t *testing.T) {
	ok := FirewallRule{ID: "nas-smb-445", Direction: FirewallDirIn, Action: FirewallActionAccept,
		Proto: FirewallProtoTCP, Port: "445", Source: "192.168.1.0/24", Origin: FirewallOriginManaged}
	if err := ValidateFirewallRule(ok); err != nil {
		t.Fatalf("ok rule = %v", err)
	}
	rangeRule := ok
	rangeRule.Port = "8000-8100"
	if err := ValidateFirewallRule(rangeRule); err != nil {
		t.Fatalf("range rule = %v", err)
	}
	bad := []FirewallRule{
		{ID: "x", Direction: "sideways", Action: "accept", Proto: "tcp", Origin: "managed"},
		{ID: "x", Direction: "in", Action: "permit", Proto: "tcp", Origin: "managed"},              // 词表外动作
		{ID: "x", Direction: "in", Action: "accept", Proto: "sctp", Origin: "managed"},             // 词表外协议
		{ID: "x", Direction: "in", Action: "accept", Proto: "tcp", Origin: "unknown"},              // 词表外归属
		{ID: "x", Direction: "in", Action: "accept", Proto: "any", Port: "445", Origin: "managed"}, // any+port 矛盾
		{ID: "x", Direction: "in", Action: "accept", Proto: "tcp", Port: "0", Origin: "managed"},
		{ID: "x", Direction: "in", Action: "accept", Proto: "tcp", Port: "9000-8000", Origin: "managed"}, // 倒序区间
		{ID: "x", Direction: "in", Action: "accept", Proto: "tcp", Port: "abc", Origin: "managed"},
		{ID: "x", Direction: "in", Action: "accept", Proto: "tcp", Source: "192.168.1.0/33", Origin: "managed"},
	}
	for _, r := range bad {
		if err := ValidateFirewallRule(r); err == nil {
			t.Errorf("ValidateFirewallRule(%+v) must refuse", r)
		}
	}
}

// TestPlanFirewallChange:外部规则保留闸——触碰不能证明 managed 的规则
// (unknown / external)typed 拒绝;managed 放行;空变更面形状拒绝。
func TestPlanFirewallChange(t *testing.T) {
	inventory := []FirewallRule{
		{ID: "nas-1", Direction: "in", Action: "accept", Proto: "tcp", Origin: FirewallOriginManaged},
		{ID: "ext-1", Direction: "in", Action: "accept", Proto: "tcp", Origin: FirewallOriginExternal},
	}

	if err := PlanFirewallChange(inventory, []string{"nas-1"}); err != nil {
		t.Errorf("managed rule must pass: %v", err)
	}

	var e *errs.Error
	err := PlanFirewallChange(inventory, []string{"ext-1"})
	if !errors.As(err, &e) || e.Code != CodeApplyBlocked || e.Details["reason"] != ReasonExternalRuleUnsafe {
		t.Errorf("external rule = %v, want %s/%s", err, CodeApplyBlocked, ReasonExternalRuleUnsafe)
	}

	err = PlanFirewallChange(inventory, []string{"unknown-id"})
	if !errors.As(err, &e) || e.Code != CodeApplyBlocked || e.Details["reason"] != ReasonExternalRuleUnsafe {
		t.Errorf("unknown rule = %v, want %s/%s(无证据不归因,拒绝)", err, CodeApplyBlocked, ReasonExternalRuleUnsafe)
	}

	err = PlanFirewallChange(inventory, []string{"nas-1", "ext-1"})
	if !errors.As(err, &e) || e.Code != CodeApplyBlocked {
		t.Errorf("mixed batch = %v, want %s(组合不安全整体拒绝)", err, CodeApplyBlocked)
	}

	err = PlanFirewallChange(inventory, nil)
	if !errors.As(err, &e) || e.Code != CodeIntentInvalid {
		t.Errorf("empty touch list = %v, want %s", err, CodeIntentInvalid)
	}
}
