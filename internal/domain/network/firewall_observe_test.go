package network

// nftables 规则集枚举面钉测(naslo-dz8.1 续作腿,观察侧最小面):
// ParseNftRuleset 逐字节钉在真实样本上(testdata/netns-nft-ruleset.txt,
// unshare -rn netns 内 nftables 1.1.7 逐字节采集,2026-10-07;采集序列
// 见 firewall_observe.go 头注)。只做枚举观察的钉测:表/链/规则计数与
// base chain 形状;规则语义永不解释,写动作词表里不存在。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

// TestParseNftRulesetPinnedFixture:真实规则集的枚举形状——一张 inet
// 表、两条 base chain、一个命名 set、三条规则;priority 是符号词
// "filter"(nft 1.1.7 观测词形)。
func TestParseNftRulesetPinnedFixture(t *testing.T) {
	summary, err := ParseNftRuleset(mustFixture(t, "netns-nft-ruleset.txt"))
	if err != nil {
		t.Fatalf("ParseNftRuleset: %v", err)
	}
	if len(summary.Tables) != 1 {
		t.Fatalf("tables = %d, want 1", len(summary.Tables))
	}
	tbl := summary.Tables[0]
	if tbl.Family != "inet" || tbl.Name != "naslo_svc" {
		t.Errorf("table = %s/%s, want inet/naslo_svc", tbl.Family, tbl.Name)
	}
	if tbl.Objects != 1 {
		t.Errorf("objects = %d, want 1 (set mgmt_allow)", tbl.Objects)
	}
	if len(tbl.Chains) != 2 {
		t.Fatalf("chains = %d, want 2", len(tbl.Chains))
	}
	input := tbl.Chains[0]
	if input.Name != "input" || input.BaseType != "filter" || input.Hook != "input" ||
		input.Priority != "filter" || input.Policy != "accept" || input.Rules != 2 {
		t.Errorf("chain input = %+v, want filter/input/filter/accept/2 rules", input)
	}
	output := tbl.Chains[1]
	if output.Name != "output" || output.Rules != 1 || output.BaseType != "filter" {
		t.Errorf("chain output = %+v, want filter/1 rule", output)
	}
}

// TestParseNftRulesetEmpty:空规则集 = 空输出(实测 exit 0 零字节)=
// 零表,不是错误——「没有规则集」是可观察事实,不是失败。
func TestParseNftRulesetEmpty(t *testing.T) {
	summary, err := ParseNftRuleset("")
	if err != nil {
		t.Fatalf("ParseNftRuleset(empty): %v", err)
	}
	if len(summary.Tables) != 0 {
		t.Errorf("tables = %d, want 0", len(summary.Tables))
	}
}

// TestParseNftRulesetRuleWithInlineSet:规则行内联集合(括号配平的规则
// 行)计一条规则,不破坏深度状态。
func TestParseNftRulesetRuleWithInlineSet(t *testing.T) {
	raw := `table ip filter {
	chain forward {
		type filter hook forward priority filter; policy drop;
		ip saddr { 10.0.0.1, 10.0.0.2 } accept
		ct state established,related accept
	}
}`
	summary, err := ParseNftRuleset(raw)
	if err != nil {
		t.Fatalf("ParseNftRuleset: %v", err)
	}
	if len(summary.Tables) != 1 || len(summary.Tables[0].Chains) != 1 {
		t.Fatalf("shape = %+v", summary)
	}
	c := summary.Tables[0].Chains[0]
	if c.Rules != 2 || c.Policy != "drop" {
		t.Errorf("chain = %+v, want 2 rules policy drop", c)
	}
}

// TestParseNftRulesetMalformed:钉定文法外的形态是 typed 协议偏差
// (Terminal——重试永不自愈)。
func TestParseNftRulesetMalformed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"garbage top level", "hello world\n"},
		{"rule outside any chain", "table inet t {\n    tcp dport 1 accept\n}\n"},
		{"unbalanced braces", "table inet t {\n    chain c {\n        tcp dport 1 accept\n"},
		{"stray close", "}\n"},
	}
	for _, c := range cases {
		_, err := ParseNftRuleset(c.raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
			t.Errorf("%s: err = %v, want %s", c.name, err, CodeObservationMalformed)
		}
	}
}

// TestObserveNetworkFirewallPlane:FirewallSource 可选接口的集成——源
// 在场时枚举进观察,源失败按 PARTIAL 覆盖缺口如实携带,不假装「没有
// 防火墙」。
func TestObserveNetworkFirewallPlane(t *testing.T) {
	fixture := mustFixture(t, "netns-nft-ruleset.txt")
	t.Run("source present", func(t *testing.T) {
		src := fakeSource{
			addr:   mustFixture(t, "netns-link-addr-show.json"),
			detail: mustFixture(t, "netns-link-detail.txt"),
			nft:    fixture,
		}
		obs, err := ObserveNetwork(context.Background(), src)
		if err != nil {
			t.Fatalf("ObserveNetwork: %v", err)
		}
		if obs.Firewall == nil || len(obs.Firewall.Tables) != 1 {
			t.Fatalf("firewall = %+v, want one table", obs.Firewall)
		}
		if !obs.HaveLinkDetail {
			t.Error("link detail plane must be collected when the source serves it")
		}
		if len(obs.Links) == 0 || obs.Links[1].DevKind != "bond" {
			t.Errorf("detail must merge by name into the observed links: %+v", obs.Links)
		}
	})
	t.Run("source fails is a coverage gap, not an empty ruleset", func(t *testing.T) {
		src := fakeSource{addr: mustFixture(t, "netns-link-addr-show.json"), nftErr: errors.New("nft: netlink refused")}
		obs, err := ObserveNetwork(context.Background(), src)
		if err != nil {
			t.Fatalf("ObserveNetwork: %v", err)
		}
		if obs.Firewall != nil {
			t.Fatal("failed enumeration must not fabricate a summary")
		}
		if obs.SourceErrs["firewall"] == "" {
			t.Error("coverage gap must be recorded in SourceErrs")
		}
		if obs.Coverage != CoveragePartial {
			t.Errorf("coverage = %s, want PARTIAL", obs.Coverage)
		}
	})
	t.Run("detail plane fails is a coverage gap with HaveLinkDetail false", func(t *testing.T) {
		src := fakeSource{addr: mustFixture(t, "netns-link-addr-show.json"), detailErr: errors.New("ip -d: gone")}
		obs, err := ObserveNetwork(context.Background(), src)
		if err != nil {
			t.Fatalf("ObserveNetwork: %v", err)
		}
		if obs.HaveLinkDetail || obs.SourceErrs["linkdetail"] == "" {
			t.Errorf("failed detail plane = have:%v errs:%v, want false + linkdetail gap", obs.HaveLinkDetail, obs.SourceErrs)
		}
	})
	t.Run("source absent leaves the plane honestly missing", func(t *testing.T) {
		// plainSource 只实现必填 Source:两个可选平面缺席且无 SourceErrs
		// 污染——「没实现」由 HaveLinkDetail/Firewall nil 如实区分(不与
		// 「失败」混淆)。
		src := plainSource{addr: mustFixture(t, "netns-addr-before.json")}
		obs, err := ObserveNetwork(context.Background(), src)
		if err != nil {
			t.Fatalf("ObserveNetwork: %v", err)
		}
		if obs.Firewall != nil || obs.HaveLinkDetail {
			t.Error("absent source must leave both planes missing")
		}
		if _, ok := obs.SourceErrs["firewall"]; ok {
			t.Error("unimplemented source is not a source failure")
		}
		if _, ok := obs.SourceErrs["linkdetail"]; ok {
			t.Error("unimplemented detail source is not a source failure")
		}
	})
}

// plainSource 只实现必填 Source 端口(可选平面的「未实现」形态钉测用)。
type plainSource struct{ addr string }

func (s plainSource) IPAddr(context.Context) (string, error) { return s.addr, nil }
func (plainSource) IPRoute(context.Context) (string, error)  { return "", nil }
func (plainSource) ProcNetDev(context.Context) (string, error) {
	return "", errors.New("proc not served")
}

// TestParseNftRulesetAttributed:`nft -a list ruleset` 的文法与逐规则
// 观测(netns-nft-ruleset-attributed.txt,unshare -rn netns 内 nftables
// 实采,2026-10-07;naslo 表两条 managed 形态规则 + 外部 ip/filter 表并
// 存)。钉定新形态事实:表/链头带 `# handle N` 尾注、规则行尾 handle
// 尾注、base chain priority 出现 `filter + 10` 复合词(观测原文保留)、
// 规则 comment 词形是归属唯一凭证。写腿的删除寻址(handle)与
// managed/external 归属都以此面为事实基础;匹配语义仍不解释。
func TestParseNftRulesetAttributed(t *testing.T) {
	summary, err := ParseNftRuleset(mustFixture(t, "netns-nft-ruleset-attributed.txt"))
	if err != nil {
		t.Fatalf("ParseNftRuleset: %v", err)
	}
	if len(summary.Tables) != 2 {
		t.Fatalf("tables = %d, want 2 (naslo + external filter)", len(summary.Tables))
	}
	naslo := summary.Tables[0]
	if naslo.Family != "inet" || naslo.Name != "naslo" {
		t.Errorf("table 0 = %s/%s, want inet/naslo", naslo.Family, naslo.Name)
	}
	input := naslo.Chains[0]
	if input.Name != "input" || input.Rules != 3 || len(input.Entries) != 3 {
		t.Fatalf("input chain = %+v, want 3 rules with entries", input)
	}
	if input.Priority != "filter + 10" {
		t.Errorf("priority = %q, want composite raw %q", input.Priority, "filter + 10")
	}
	if input.Entries[0].Handle != "2" {
		t.Errorf("entry 0 handle = %q, want 2", input.Entries[0].Handle)
	}
	if input.Entries[0].Comment != "naslo:fw-smb-1" {
		t.Errorf("entry 0 comment = %q, want naslo:fw-smb-1", input.Entries[0].Comment)
	}
	if input.Entries[1].Comment != "naslo:fw-sync-1" {
		t.Errorf("entry 1 comment = %q, want naslo:fw-sync-1", input.Entries[1].Comment)
	}
	if input.Entries[2].Comment != "" || input.Entries[2].Handle != "4" {
		t.Errorf("entry 2 = %+v, want commentless rule with handle 4", input.Entries[2])
	}
	ext := summary.Tables[1]
	if ext.Family != "ip" || ext.Name != "filter" || ext.Chains[0].Rules != 1 {
		t.Fatalf("external table = %+v, want ip/filter with 1 rule", ext)
	}
	if ext.Chains[0].Entries[0].Comment != "" || ext.Chains[0].Entries[0].Handle != "2" {
		t.Errorf("external entry = %+v, want commentless with handle 2", ext.Chains[0].Entries[0])
	}
	if ext.Chains[0].Entries[0].Raw != "meta mark 0x0000002a accept" {
		t.Errorf("external raw = %q, want handle suffix stripped", ext.Chains[0].Entries[0].Raw)
	}

	// 归属投影:comment `naslo:<id>` 前缀是 managed 的唯一凭证;无前缀
	// = external(复合标识,永不触碰)。
	rules := AttributedFirewallRules(summary)
	if len(rules) != 4 {
		t.Fatalf("attributed = %d rules, want 4", len(rules))
	}
	managed := map[string]bool{}
	external := 0
	for _, r := range rules {
		switch r.Origin {
		case FirewallOriginManaged:
			managed[r.ID] = true
		case FirewallOriginExternal:
			external++
		default:
			t.Errorf("rule without origin: %+v", r)
		}
	}
	if !managed["fw-smb-1"] || !managed["fw-sync-1"] || len(managed) != 2 {
		t.Errorf("managed ids = %v, want fw-smb-1 + fw-sync-1", managed)
	}
	if external != 2 {
		t.Errorf("external = %d, want 2 (commentless naslo rule + external table rule)", external)
	}
}
