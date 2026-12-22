package appnet

// rules_test.go — 纯合成与对账的钉测。读回样本逐字取自真机(2026-10-07,
// nas-a,nas-app 档 rootless podman 5.4.2:`podman unshare nsenter --net=
// $XDG_RUNTIME_DIR/containers/networks/rootless-netns/rootless-netns
// /usr/sbin/nft list table inet naslo_app_iso` 的真实回显,实探轮取证;
// lessons 原则 9:解析与对账只钉真实样本,不凭想象写 nft 方言)。

import (
	"net/netip"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func mp(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatalf("test prefix %q: %v", s, err)
	}
	return p
}

// TestPlanPairwiseDeterministic 钉合成形状:两张策展网 → 两条有序 drop
// (A→B 与 B→A),同输入同序;三张网 → 六条(无白名单,新网加入即被
// 成对规则覆盖)。
func TestPlanPairwiseDeterministic(t *testing.T) {
	rules, err := Plan([]netip.Prefix{mp(t, "10.89.1.0/24"), mp(t, "10.89.0.0/24")})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []string{
		"ip saddr 10.89.0.0/24 ip daddr 10.89.1.0/24 drop",
		"ip saddr 10.89.1.0/24 ip daddr 10.89.0.0/24 drop",
	}
	if len(rules) != 2 {
		t.Fatalf("plan produced %d rules, want 2: %v", len(rules), rules)
	}
	for i, w := range want {
		if rules[i].String() != w {
			t.Fatalf("rule[%d] = %q, want %q", i, rules[i], w)
		}
	}
	again, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24")})
	if err != nil {
		t.Fatalf("plan again: %v", err)
	}
	for i := range rules {
		if rules[i] != again[i] {
			t.Fatalf("plan is order-dependent: %v vs %v", rules, again)
		}
	}

	three, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24"), mp(t, "10.89.2.0/24")})
	if err != nil {
		t.Fatalf("plan three: %v", err)
	}
	if len(three) != 6 {
		t.Fatalf("three nets produced %d rules, want 6 (every ordered pair)", len(three))
	}
}

// TestPlanRejections 钉 fail-closed 形状:v6 子网(模型未覆盖面)与重叠
// 子网(成对模型前提)typed 拒绝,绝不出半覆盖规则集。
func TestPlanRejections(t *testing.T) {
	if _, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "fd00::/64")}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("v6 subnet accepted: %v", err)
	}
	if _, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/23"), mp(t, "10.89.1.0/24")}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("overlapping subnets accepted: %v", err)
	}
	if _, err := Plan([]netip.Prefix{netip.Prefix{}}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("invalid prefix accepted: %v", err)
	}
	// <2 张网 = 无跨应用对,空规则集合法(表与 chain 仍在场,隔离面
	// 恒可对账)。
	if rules, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24")}); err != nil || len(rules) != 0 {
		t.Fatalf("single net: rules=%v err=%v, want empty ruleset", rules, err)
	}
}

// TestRulesetShape 钉整批脚本的逐字节形状(真机 `nft -f -` 接受的同形
// 样本;policy accept = 拒绝面只有成对 drop,保留面由"不匹配"成立)。
func TestRulesetShape(t *testing.T) {
	rules, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24")})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := "table inet " + Table + " {\n" +
		"\tchain " + Chain + " {\n" +
		"\t\ttype filter hook forward priority " + HookPriority + "; policy accept;\n" +
		"\t\tip saddr 10.89.0.0/24 ip daddr 10.89.1.0/24 drop\n" +
		"\t\tip saddr 10.89.1.0/24 ip daddr 10.89.0.0/24 drop\n" +
		"\t}\n}\n"
	if got := Ruleset(rules); got != want {
		t.Fatalf("ruleset mismatch:\n got: %q\nwant: %q", got, want)
	}
}

// sampleReadback 是真机回显逐字样本(实探轮;两张网,规则序 = Plan 序)。
const sampleReadback = "table inet naslo_app_iso {\n" +
	"\tchain forward {\n" +
	"\t\ttype filter hook forward priority filter + 10; policy accept;\n" +
	"\t\tip saddr 10.89.0.0/24 ip daddr 10.89.1.0/24 drop\n" +
	"\t\tip saddr 10.89.1.0/24 ip daddr 10.89.0.0/24 drop\n" +
	"\t}\n}\n"

// TestVerifyReadbackAcceptsRealSample 钉对账通过臂:真机逐字样本 + 同
// 输入 Plan = 通过。
func TestVerifyReadbackAcceptsRealSample(t *testing.T) {
	rules, err := Plan([]netip.Prefix{mp(t, "10.89.1.0/24"), mp(t, "10.89.0.0/24")})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := VerifyReadback(rules, sampleReadback); err != nil {
		t.Fatalf("real-sample read-back must confirm: %v", err)
	}
}

// TestVerifyReadbackRejectsDrift 钉 fail-closed 各臂:规则缺失/多余/被
// 篡改/hook 被改/输出为空,一律 typed 不符——「不能确认隔离」绝不让
// 读回假装通过。
func TestVerifyReadbackRejectsDrift(t *testing.T) {
	rules, err := Plan([]netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24")})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	cases := map[string]string{
		"empty output":    "",
		"missing rule":    strings.Replace(sampleReadback, "\t\tip saddr 10.89.1.0/24 ip daddr 10.89.0.0/24 drop\n", "", 1),
		"mutated rule":    strings.Replace(sampleReadback, "10.89.0.0/24 ip daddr 10.89.1.0/24 drop", "10.89.0.0/24 ip daddr 10.89.1.0/24 accept", 1),
		"swallowed hook":  strings.Replace(sampleReadback, "priority filter + 10", "priority 0", 1),
		"policy flipped":  strings.Replace(sampleReadback, "policy accept;", "policy drop;", 1),
		"extraneous rule": strings.Replace(sampleReadback, "\t}\n}\n", "\t\tip saddr 0.0.0.0/0 ip daddr 10.89.0.0/24 drop\n\t}\n}\n", 1),
		"foreign table":   "table inet netavark {\n\tchain FORWARD {\n\t\ttype filter hook forward priority filter; policy accept;\n\t}\n}\n",
	}
	for name, output := range cases {
		if err := VerifyReadback(rules, output); err == nil {
			t.Fatalf("%s: read-back drift must not confirm", name)
		} else if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("%s: drift must be typed DEPENDENCY_BLOCKED (isolation unconfirmed), got %v", name, err)
		}
	}
}
