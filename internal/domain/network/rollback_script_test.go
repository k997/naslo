package network

// 限时回退脚本的渲染钉测(naslo-dz8.2):两段式逐词钉死——前提重验段
// (本批承诺事实,外部修改停止自动覆盖)与纯 ip 回退行(反演,恢复依据
// 锚定 before 观察)。脚本由宿主定时单元执行,这里钉的是字节形状。

import (
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

func timedScript(t *testing.T, intents []Intent, before Observation) string {
	t.Helper()
	plan := planOf(intents)
	script, err := RenderTimedRollbackScript(plan, before, TimedScriptOptions{
		ScriptPath:   "/rb/" + plan.PlanDigest + ".sh",
		OutcomePath:  "/rb/" + plan.PlanDigest + ".outcome",
		GeneratedAt:  time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC),
		Deadline:     time.Date(2026, 10, 7, 12, 5, 0, 0, time.UTC),
		DelaySeconds: 300,
	})
	if err != nil {
		t.Fatalf("RenderTimedRollbackScript: %v", err)
	}
	return script
}

// TestTimedScriptAddrSwap:换址批的前提=两个承诺事实(旧地址在/新地址
// 缺),回退行=逆序反演;链路守卫、结局标记与人工途径都在字节里。
func TestTimedScriptAddrSwap(t *testing.T) {
	before := rollbackFixtures(t)
	script := timedScript(t, []Intent{
		{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.99/24"},
	}, before)

	want := []string{
		"#!/bin/sh\n",
		"# naslo 网络限时回退脚本(naslo-dz8.2;architecture.md §10)。",
		"# plan digest: " + PlanDigest([]Intent{
			{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.0.0.9/24"},
			{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.99/24"},
		}),
		"# deadline:    2026-10-07T12:05:00Z (确认窗 300s,到期未确认由宿主定时单元执行本脚本)",
		"drift() { printf 'skipped-drift premise=%s\\n' \"$1\" > \"$out\"; exit 0; }",
		"finish() { printf 'rolled-back failed-lines=%s\\n' \"$1\" > \"$out\"; exit 0; }",
		// 触碰链路守卫(链路消失=范围内漂移,fail-closed)。
		`ip link show dev "eth0" >/dev/null 2>&1 || drift "link:eth0"`,
		// 前提段:remove 的承诺=旧地址仍缺席;add 的承诺=新地址仍在场。
		`addr_present "eth0" "10.0.0.9/24" && drift "0:addr-absent:eth0:10.0.0.9/24"`,
		`addr_present "eth0" "10.0.0.99/24" || drift "1:addr-present:eth0:10.0.0.99/24"`,
		// 回退段:逆序反演,逐行失败计数。
		"failed=0",
		"ip addr add 10.0.0.9/24 dev eth0 || failed=$((failed+1))",
		"ip addr del 10.0.0.99/24 dev eth0 || failed=$((failed+1))",
		`finish "$failed"`,
	}
	for _, w := range want {
		if !strings.Contains(script, w) {
			t.Errorf("script missing %q:\n%s", w, script)
		}
	}
	// 回退行相对次序:反演逆序(add 的反演 del 先于 remove 的反演 add)。
	delIdx := strings.Index(script, "ip addr del 10.0.0.99/24")
	addIdx := strings.Index(script, "ip addr add 10.0.0.9/24")
	if delIdx == -1 || addIdx == -1 || delIdx > addIdx {
		t.Errorf("rollback lines must follow the inverted order:\n%s", script)
	}
}

// TestTimedScriptDefaultRouteRestore:default 路由删除批的前提按意图
// 声明轴匹配;反演行保留 via/dev/metric 全轴(断网批的恢复依据)。
func TestTimedScriptDefaultRouteRestore(t *testing.T) {
	before := Observation{}
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-step2.json"))
	before.Links, _ = ParseAddrShow(mustFixture(t, "netns-addr-before.json"))

	script := timedScript(t, []Intent{
		{Kind: IntentKindRouteRemove, Dst: "default", Via: "10.0.0.1", Dev: "eth0"},
	}, before)

	want := []string{
		`ip link show dev "eth0" >/dev/null 2>&1 || drift "link:eth0"`,
		`route_present "default" "10.0.0.1" "eth0" && drift "0:route-absent:default"`,
		"ip route add default via 10.0.0.1 dev eth0 metric 100 || failed=$((failed+1))",
		`finish "$failed"`,
	}
	for _, w := range want {
		if !strings.Contains(script, w) {
			t.Errorf("script missing %q:\n%s", w, script)
		}
	}
	// 通配轴:未声明 via/dev 的删除意图,前提按声明轴匹配(空=通配);
	// 反演仍从 before 取回完整轴。
	script = timedScript(t, []Intent{
		{Kind: IntentKindRouteRemove, Dst: "10.0.0.0/24"},
	}, before)
	if !strings.Contains(script, `route_present "10.0.0.0/24" "" ""`) {
		t.Errorf("undeclared axes must be wildcard premises:\n%s", script)
	}
	if !strings.Contains(script, "ip route add 10.0.0.0/24 dev eth0 || failed=$((failed+1))") {
		t.Errorf("inversion must carry the full observed axis:\n%s", script)
	}
}

// TestTimedScriptV6PremisePredicates(naslo-3ag5):远程管线端到端放行 v6
// (intent 校验/结算双族),限时回退的前提谓词必须同宽——地址谓词认 inet6
// 行,路由谓词查 v4+v6 双表(ip route show + ip -6 route show;awk 词形
// 不变,两表共喂一个谓词);v4-only 谓词会让 v6 批的回退到期必然
// skipped-drift,安全网静默失效。谓词函数体与 helper 词表门逐字节钉死
// (actions_rollback_gate.go),v6 批的渲染产物过门在此一并钉。
func TestTimedScriptV6PremisePredicates(t *testing.T) {
	before := Observation{}
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-step2.json"))
	before.Links, _ = ParseAddrShow(mustFixture(t, "netns-addr-before.json"))

	root := helper.DefaultRollbackRoot
	intents := []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "2001:db8:99::1/64"},
		{Kind: IntentKindRouteAdd, Dst: "2001:db8:dead::/48", Dev: "eth0"},
	}
	digest := PlanDigest(intents)
	script, err := RenderTimedRollbackScript(ApplyPlan{Intents: intents, PlanDigest: digest}, before, TimedScriptOptions{
		ScriptPath:   helper.RollbackScriptPath(root, digest),
		OutcomePath:  helper.RollbackOutcomePath(root, digest),
		GeneratedAt:  time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC),
		Deadline:     time.Date(2026, 10, 29, 12, 5, 0, 0, time.UTC),
		DelaySeconds: 300,
	})
	if err != nil {
		t.Fatalf("RenderTimedRollbackScript: %v", err)
	}

	for _, w := range []string{
		// 地址谓词双族:inet6 行可匹配(dhcp_lease_present 同款族判定)。
		`awk -v a="$2" '($3 == "inet" || $3 == "inet6") && $4 == a {f=1} END {exit !f}'`,
		// 路由谓词双表:v6 main 表对谓词可见。
		`{ ip route show 2>/dev/null; ip -6 route show 2>/dev/null; } | awk -v d="$1" -v v="$2" -v e="$3" '`,
		// v6 批的前提行照常渲染(值域 canonical v6)。
		`addr_present "eth0" "2001:db8:99::1/64" || drift "0:addr-present:eth0:2001:db8:99::1/64"`,
		`route_present "2001:db8:dead::/48" "" "eth0" || drift "1:route-present:2001:db8:dead::/48"`,
		// 回退行:反演词照常渲染(iproute2 按前缀辨族)。
		"ip addr del 2001:db8:99::1/64 dev eth0 || failed=$((failed+1))",
		"ip route del 2001:db8:dead::/48 dev eth0 || failed=$((failed+1))",
	} {
		if !strings.Contains(script, w) {
			t.Errorf("script missing %q:\n%s", w, script)
		}
	}
	// v4-only 残留词形必须不在(词形钉死,不留双拼写)。
	for _, stale := range []string{
		`'$3 == "inet" && $4 == a`,
		"ip route show 2>/dev/null | awk -v d=",
	} {
		if strings.Contains(script, stale) {
			t.Errorf("script still carries the v4-only predicate shape %q:\n%s", stale, script)
		}
	}
	if err := helper.ValidateRollbackScript(root, digest, []byte(script)); err != nil {
		t.Fatalf("v6-batch renderer output must pass the helper gate: %v\nscript:\n%s", err, script)
	}
}

// TestTimedScriptAnchoredToObservation:恢复依据锚定在观察事实上——
// 反演意图在 before 不成立(锚缺失)时不给脚本(拒绝是决策,零乐观假设)。
func TestTimedScriptAnchoredToObservation(t *testing.T) {
	before := rollbackFixtures(t)
	intents := []Intent{{Kind: IntentKindAddrRemove, Link: "eth0", Addr: "10.99.99.99/24"}}
	_, err := RenderTimedRollbackScript(planOf(intents), before, TimedScriptOptions{
		ScriptPath: "/rb/x.sh", OutcomePath: "/rb/x.outcome",
		GeneratedAt: time.Now(), Deadline: time.Now(), DelaySeconds: 300,
	})
	wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
}

// TestTimedScriptRejectsForeignKinds:远程面词表外的意图不给脚本
// (编排入口已拒,这里钉渲染器自身的收口)。
func TestTimedScriptRejectsForeignKinds(t *testing.T) {
	before := rollbackFixtures(t)
	_, err := RenderTimedRollbackScript(planOf([]Intent{
		{Kind: IntentKindDHCPEnable, Link: "eth0"},
	}), before, TimedScriptOptions{ScriptPath: "/rb/x.sh", OutcomePath: "/rb/x.outcome",
		GeneratedAt: time.Now(), Deadline: time.Now(), DelaySeconds: 300})
	wantCode(t, err, CodeIntentInvalid, "")
}

// TestTimedScriptDHCPRollbackRestoresFrozenWord(naslo-ptcm G):dhcp-disable
// 的回退词 = 计划冻结时观察台账里的原 DHCP= 词(architecture.md §10 逐字
// 「组合词的回退先恢复原 DHCP 状态…恢复词取自计划冻结时的观察台账」),
// 不恒 DHCP=ipv4——原 DHCP=yes(双栈)的链路回退后 v6 租约也必须回来;
// 台账无词条(原文件无 DHCP= 词/源无文件读取能力)维持既有现状词 ipv4。
func TestTimedScriptDHCPRollbackRestoresFrozenWord(t *testing.T) {
	intents := []Intent{{Kind: IntentKindDHCPDisable, Link: "eth0"}}
	world := func(dhcp map[string]string) Observation {
		before := rollbackFixtures(t)
		// eth0 上的 dynamic 全局租约(fail-closed 词形,disable 反演的
		// 结算锚——TestTimedScriptPassesHelperScheduleGate 同款补齐)。
		for i := range before.Links {
			if before.Links[i].BaseName != "eth0" {
				continue
			}
			for j := range before.Links[i].Addrs {
				if before.Links[i].Addrs[j].Scope == "global" {
					before.Links[i].Addrs[j].Dynamic = true
				}
			}
		}
		before.HaveNetworkd = true
		before.NetworkdConfigs = map[string]string{
			"eth0": "/run/systemd/network/10-netplan-eth0.network",
		}
		before.NetworkdDHCP = dhcp
		return before
	}

	t.Run("frozen DHCP=yes is restored verbatim", func(t *testing.T) {
		script := timedScript(t, intents, world(map[string]string{"eth0": "yes"}))
		if !strings.Contains(script, `printf "[Network]\nDHCP=yes\n"`) {
			t.Fatalf("rollback line must restore the frozen DHCP=yes word:\n%s", script)
		}
		if strings.Contains(script, "DHCP=ipv4") {
			t.Fatalf("rollback line must not fall back to the ipv4 default word when the frozen word exists:\n%s", script)
		}
	})
	t.Run("no frozen word keeps the status-quo ipv4 word", func(t *testing.T) {
		script := timedScript(t, intents, world(nil))
		if !strings.Contains(script, `printf "[Network]\nDHCP=ipv4\n"`) {
			t.Fatalf("absent frozen word must keep the status-quo ipv4 word:\n%s", script)
		}
	})
	t.Run("frozen ipv4 keeps ipv4", func(t *testing.T) {
		script := timedScript(t, intents, world(map[string]string{"eth0": "ipv4"}))
		if !strings.Contains(script, `printf "[Network]\nDHCP=ipv4\n"`) {
			t.Fatalf("frozen ipv4 must restore ipv4:\n%s", script)
		}
	})
	t.Run("frozen no restores no", func(t *testing.T) {
		script := timedScript(t, intents, world(map[string]string{"eth0": "no"}))
		if !strings.Contains(script, `printf "[Network]\nDHCP=no\n"`) {
			t.Fatalf("frozen no must restore no:\n%s", script)
		}
	})
	t.Run("frozen ipv6 restores ipv6", func(t *testing.T) {
		script := timedScript(t, intents, world(map[string]string{"eth0": "ipv6"}))
		if !strings.Contains(script, `printf "[Network]\nDHCP=ipv6\n"`) {
			t.Fatalf("frozen ipv6 must restore ipv6:\n%s", script)
		}
	})
	t.Run("frozen word outside the systemd vocabulary refuses (never guessed)", func(t *testing.T) {
		_, err := RenderTimedRollbackScript(planOf(intents), world(map[string]string{"eth0": "maybe"}), TimedScriptOptions{
			ScriptPath: "/rb/x.sh", OutcomePath: "/rb/x.outcome",
			GeneratedAt: time.Now(), Deadline: time.Now(), DelaySeconds: 300,
		})
		wantCode(t, err, CodeApplyBlocked, ReasonRollbackAnchorMissing)
	})
}

// TestTimedScriptPassesHelperScheduleGate:渲染器产物必须过 helper 的
// schedule 内容词表门(naslo-ktgq)——渲染器改词形而 helper 词表没跟,
// 或反之,都在这里红。真实布局(netplan drop-in 词、dhcp 词、路由轴)
// 全谱进样本;helper 词表声明见 internal/helper/actions_rollback_gate.go。
func TestTimedScriptPassesHelperScheduleGate(t *testing.T) {
	root := helper.DefaultRollbackRoot
	before := Observation{}
	before.Routes, _ = ParseRouteShow(mustFixture(t, "netns-route-step2.json"))
	before.Links, _ = ParseAddrShow(mustFixture(t, "netns-addr-before.json"))
	// DHCP 词的反演锚:eth0 上有 dynamic 全局租约(fail-closed 词形,不是
	// fixture 的既有事实——这里补齐语义前提)。
	for i := range before.Links {
		if before.Links[i].BaseName != "eth0" {
			continue
		}
		for j := range before.Links[i].Addrs {
			if before.Links[i].Addrs[j].Scope == "global" {
				before.Links[i].Addrs[j].Dynamic = true
			}
		}
	}
	before.HaveNetworkd = true
	before.NetworkdConfigs = map[string]string{
		"eth0": "/run/systemd/network/10-netplan-eth0.network",
	}
	// naslo-ptcm G:词面在册且冻结原词是 DHCP=yes——渲染器↔门的新词形
	// (回退词 yes)双向钉在既有模式上。
	before.NetworkdDHCP = map[string]string{"eth0": "yes"}
	// naslo-3ag5:v6 词形(双族前提谓词 + v6 前提行/回退行)进同一样本——
	// 渲染器↔门的双族同步也钉在这条钉测上。
	intents := []Intent{
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "10.0.0.99/24"},
		{Kind: IntentKindAddrAdd, Link: "eth0", Addr: "2001:db8:99::1/64"},
		{Kind: IntentKindRouteAdd, Dst: "2001:db8:dead::/48", Dev: "eth0"},
		{Kind: IntentKindRouteRemove, Dst: "default", Via: "10.0.0.1", Dev: "eth0"},
		{Kind: IntentKindDHCPDisable, Link: "eth0"},
	}
	digest := PlanDigest(intents)
	script, err := RenderTimedRollbackScript(ApplyPlan{Intents: intents, PlanDigest: digest}, before, TimedScriptOptions{
		ScriptPath:   helper.RollbackScriptPath(root, digest),
		OutcomePath:  helper.RollbackOutcomePath(root, digest),
		GeneratedAt:  time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC),
		Deadline:     time.Date(2026, 10, 18, 12, 5, 0, 0, time.UTC),
		DelaySeconds: 300,
	})
	if err != nil {
		t.Fatalf("RenderTimedRollbackScript: %v", err)
	}
	if !strings.Contains(script, `printf "[Network]\nDHCP=yes\n"`) {
		t.Fatalf("the frozen-word world must render the DHCP=yes rollback line:\n%s", script)
	}
	if err := helper.ValidateRollbackScript(root, digest, []byte(script)); err != nil {
		t.Fatalf("renderer output must pass the helper schedule gate: %v\nscript:\n%s", err, script)
	}
	// 词表外改一字即拒:门不是摆设。
	tampered := strings.Replace(script, "networkctl reload", "reboot", 1)
	if err := helper.ValidateRollbackScript(root, digest, []byte(tampered)); err == nil {
		t.Fatal("tampered script must be refused by the helper gate")
	}
	// 内容词的词表门:DHCP=yes 改成词表外词形(maybe)同样拒——扩词不松
	// exact-match 纪律。
	wordTampered := strings.Replace(script, `"[Network]\nDHCP=yes\n"`, `"[Network]\nDHCP=maybe\n"`, 1)
	if err := helper.ValidateRollbackScript(root, digest, []byte(wordTampered)); err == nil {
		t.Fatal("an out-of-vocabulary DHCP content word must be refused by the helper gate")
	}
}

// TestParseRollbackOutcome:结局标记的封闭词形(脚本写、nasd 读)。
func TestParseRollbackOutcome(t *testing.T) {
	t.Run("rolled-back carries the failed-line count", func(t *testing.T) {
		got, err := ParseRollbackOutcome("rolled-back failed-lines=2\n")
		if err != nil || got.Kind != RollbackOutcomeRolledBack || got.FailedLines != 2 {
			t.Fatalf("parse = %+v err = %v", got, err)
		}
	})
	t.Run("skipped-drift carries the premise label", func(t *testing.T) {
		got, err := ParseRollbackOutcome("skipped-drift premise=0:addr-absent:eth0:10.0.0.9/24\n")
		if err != nil || got.Kind != RollbackOutcomeSkippedDrift ||
			got.Premise != "0:addr-absent:eth0:10.0.0.9/24" {
			t.Fatalf("parse = %+v err = %v", got, err)
		}
	})
	t.Run("anything else is evidence damage, not a guess", func(t *testing.T) {
		for _, bad := range []string{
			"",
			"rolled-back\n",
			"rolled-back failed-lines=x\n",
			"skipped-drift\n",
			"skipped-drift premise=\n",
			"exploded reason=who-knows\n",
		} {
			if _, err := ParseRollbackOutcome(bad); err == nil {
				t.Errorf("parse(%q) = nil error, want malformed", bad)
			}
		}
	})
}

// TestRollbackLineRefusesShellMetacharacterRuleText(naslo-sk8o6)——重铸
// 词形门:nft comment 是规则作者任意串,观察原文携带引号/分号/反引号时
// 产物行必须 typed 拒绝,绝不把 shell 语法字节拼进 root 执行的回退脚本。
func TestRollbackLineRefusesShellMetacharacterRuleText(t *testing.T) {
	for _, raw := range []string{
		`ip saddr 10.0.0.1 accept comment "x";touch /tmp/pwned`,
		"ip saddr 10.0.0.1 accept comment \"back`id`\"",
		`ip saddr 10.0.0.1 accept comment "$(id)"`,
		`ip saddr 10.0.0.1 accept comment 'q'`,
	} {
		in := Intent{Kind: IntentKindFirewallRuleAdd, RuleSpec: raw,
			Rule: &FirewallRule{Direction: "in"}}
		_, err := rollbackLine(in)
		if !errs.Is(err, CodeApplyBlocked) {
			t.Fatalf("raw %q = %v, want APPLY_BLOCKED (shell metacharacters are never re-minted)", raw, err)
		}
		var e *errs.Error
		if errors.As(err, &e) && e.Details["reason"] != ReasonExternalRuleUnsafe {
			t.Fatalf("reason = %v, want %s", e.Details["reason"], ReasonExternalRuleUnsafe)
		}
	}
	// 合法 canonical 词形照常渲染(受控旗标/地址/合法 comment 词)。
	ok := Intent{Kind: IntentKindFirewallRuleAdd,
		RuleSpec: "ip saddr 10.0.0.1 tcp dport 443 accept comment naslo_managed",
		Rule:     &FirewallRule{Direction: "in"}}
	line, err := rollbackLine(ok)
	if err != nil || !strings.Contains(line, "comment naslo_managed") {
		t.Fatalf("in-vocabulary rule = %q err=%v, want rendered", line, err)
	}
}
