package helper

// network.fw 动作的 argv 词形钉测与词形门钉测(naslo-dz8.1)。
// argv 全部词形先经本地 netns 真内核实证(unshare -rn,2026-10-07,实机
// 事实见 actions_firewall.go 文件头),这里逐字钉死渲染函数与门;真内核
// 字节的观察面证据在 domain/network testdata(netns-nft-ruleset-*.txt)。

import (
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestFwInitArgs:bootstrap 渲染(表/链;链是细粒度 argv token 形态,
// 实采与整段引号等价)。
func TestFwInitArgs(t *testing.T) {
	table := FwInitArgs(FwInitPayload{Object: "table"})
	if strings.Join(table, " ") != "add table inet naslo" {
		t.Errorf("table argv = %v", table)
	}
	chain := FwInitArgs(FwInitPayload{Object: "chain", Chain: "input"})
	want := "add chain inet naslo input { type filter hook input priority filter + 10; policy accept; }"
	if strings.Join(chain, " ") != want {
		t.Errorf("chain argv = %v, want %q", chain, want)
	}
}

// TestFwAddArgs:规则铸造渲染逐形态(实机词形出处逐条标注)。
func TestFwAddArgs(t *testing.T) {
	cases := []struct {
		name string
		p    FwAddPayload
		want string
	}{
		{
			"tcp single port",
			FwAddPayload{Chain: "input", ID: "fw-smb-1", Action: "accept", Proto: "tcp", Port: "8000"},
			"add rule inet naslo input tcp dport 8000 accept comment \"naslo:fw-smb-1\"",
		},
		{
			"v4 source + range port",
			FwAddPayload{Chain: "input", ID: "fw-t-3", Action: "accept", Proto: "tcp",
				Port: "5005-5006", Source: "10.0.0.0/24"},
			"add rule inet naslo input ip saddr 10.0.0.0/24 tcp dport 5005-5006 accept comment \"naslo:fw-t-3\"",
		},
		{
			"portless tcp is meta l4proto",
			FwAddPayload{Chain: "input", ID: "fw-t-1", Action: "accept", Proto: "tcp"},
			"add rule inet naslo input meta l4proto tcp accept comment \"naslo:fw-t-1\"",
		},
		{
			"v6 dest daddr",
			FwAddPayload{Chain: "output", ID: "fw-t-2", Action: "drop", Proto: "udp", Port: "53",
				Dest: "fd00::/64"},
			"add rule inet naslo output ip6 daddr fd00::/64 udp dport 53 drop comment \"naslo:fw-t-2\"",
		},
		{
			"any proto has no protocol axis",
			FwAddPayload{Chain: "input", ID: "fw-t-4", Action: "reject", Proto: "any"},
			"add rule inet naslo input reject comment \"naslo:fw-t-4\"",
		},
	}
	for _, c := range cases {
		if got := strings.Join(FwAddArgs(c.p), " "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// TestFwDelArgs:删除只认 handle(实机钉定:nft 文法 "expected any of:
// handle",规格删除不存在)。
func TestFwDelArgs(t *testing.T) {
	got := strings.Join(FwDelArgs("input", "3"), " ")
	want := "delete rule inet naslo input handle 3"
	if got != want {
		t.Errorf("del argv = %s, want %s", got, want)
	}
}

// TestFwAddRawArgs:观察 Raw 字节的重铸渲染(领域回退产物消费;comment
// 凭证随字节原样恢复)。
func TestFwAddRawArgs(t *testing.T) {
	raw := `tcp dport 8000 accept comment "naslo:fw-smb-1"`
	got := strings.Join(FwAddRawArgs("input", raw), " ")
	want := `add rule inet naslo input tcp dport 8000 accept comment "naslo:fw-smb-1"`
	if got != want {
		t.Errorf("raw re-add argv = %s, want %s", got, want)
	}
}

// TestFwValidateGates:词形门逐臂(ID 注入面收紧/链词表/句柄/CIDR
// canonical/proto-port 语义矛盾)——拒绝 token 读 Details["reason"],
// 与 link 族同姿势。
func TestFwValidateGates(t *testing.T) {
	ok := []struct {
		name string
		err  error
	}{
		{"init table", validateFwInit(&FwInitPayload{Object: "table"})},
		{"init chain", validateFwInit(&FwInitPayload{Object: "chain", Chain: "output"})},
		{"add full", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw-smb-1", Action: "accept",
			Proto: "tcp", Port: "8000", Source: "10.0.0.0/24"})},
		{"add bare ip", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw-x", Action: "drop",
			Proto: "udp", Source: "10.0.0.9"})},
		{"del", validateFwDel(&FwDelPayload{Chain: "input", Handle: "123"})},
	}
	for _, c := range ok {
		if c.err != nil {
			t.Errorf("%s: err = %v, want nil", c.name, c.err)
		}
	}

	bad := []struct {
		name   string
		err    error
		reason string
	}{
		{"init object outside", validateFwInit(&FwInitPayload{Object: "mangle"}), ReasonNetFwObjectInvalid},
		{"init chain outside", validateFwInit(&FwInitPayload{Object: "chain", Chain: "nat"}), ReasonNetFwChainInvalid},
		{"add chain outside", validateFwAdd(&FwAddPayload{Chain: "prerouting", ID: "x", Action: "accept", Proto: "any"}), ReasonNetFwChainInvalid},
		{"id with quote", validateFwAdd(&FwAddPayload{Chain: "input", ID: `fw"a`, Action: "accept", Proto: "any"}), ReasonNetFwIDInvalid},
		{"id with colon", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw:x", Action: "accept", Proto: "any"}), ReasonNetFwIDInvalid},
		{"id with space", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw x", Action: "accept", Proto: "any"}), ReasonNetFwIDInvalid},
		{"id leading dash", validateFwAdd(&FwAddPayload{Chain: "input", ID: "-fw", Action: "accept", Proto: "any"}), ReasonNetFwIDInvalid},
		{"id too long", validateFwAdd(&FwAddPayload{Chain: "input", ID: strings.Repeat("a", 65), Action: "accept", Proto: "any"}), ReasonNetFwIDInvalid},
		{"action outside", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "allow", Proto: "any"}), ReasonNetFwActionInvalid},
		{"proto outside", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "accept", Proto: "sctp"}), ReasonNetFwProtoInvalid},
		{"port on any", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "accept", Proto: "any", Port: "80"}), ReasonNetFwPortInvalid},
		{"port range unordered", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "accept", Proto: "tcp", Port: "100-50"}), ReasonNetFwPortInvalid},
		{"port zero", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "accept", Proto: "tcp", Port: "0"}), ReasonNetFwPortInvalid},
		{"cidr garbage", validateFwAdd(&FwAddPayload{Chain: "input", ID: "fw", Action: "accept", Proto: "tcp", Dest: "nope"}), ReasonNetFwAddrInvalid},
		{"del chain outside", validateFwDel(&FwDelPayload{Chain: "nat", Handle: "3"}), ReasonNetFwChainInvalid},
		{"del handle zero", validateFwDel(&FwDelPayload{Chain: "input", Handle: "0"}), ReasonNetFwHandleInvalid},
		{"del handle alpha", validateFwDel(&FwDelPayload{Chain: "input", Handle: "abc"}), ReasonNetFwHandleInvalid},
	}
	for _, c := range bad {
		var e *errs.Error
		if !errors.As(c.err, &e) || e.Code != CodeHelperGateRefused {
			t.Errorf("%s: err = %v, want %s", c.name, c.err, CodeHelperGateRefused)
			continue
		}
		if e.Details["reason"] != c.reason {
			t.Errorf("%s: reason = %q, want %q", c.name, e.Details["reason"], c.reason)
		}
	}
}

// TestNetworkctlReloadFamily:reload 动作的 argv 词形与注册双臂(工具
// 缺席不注册=诚实缺席;点名后 reload 注册,argv=["reload"])。
func TestNetworkctlReloadFamily(t *testing.T) {
	// 前提必须 env 无关（naslo-6tbiy）：缺席腿保持"未点名"（env 无关）；
	// 点名腿的工具要真的在场——真实系统路径（/usr/bin/networkctl）在
	// 最小容器缺席，resolveTool 诚实"不注册"，断言塌掉。helper 测试
	// 不真执行工具（runner 是假的），stub 只需 stat 到。
	dir := t.TempDir()
	r := NewRegistry()
	registered, err := r.RegisterNetworkctlFamily(NetworkTools{})
	if err != nil {
		t.Fatalf("RegisterNetworkctlFamily(no tool): %v", err)
	}
	if len(registered) != 0 {
		t.Errorf("registered = %v, want empty", registered)
	}
	registered, err = r.RegisterNetworkctlFamily(NetworkTools{NetworkctlTool: fakeTool(t, dir, "networkctl")})
	if err != nil {
		t.Fatalf("RegisterNetworkctlFamily: %v", err)
	}
	if len(registered) != 1 || registered[0] != ActionNetworkctlReload {
		t.Fatalf("registered = %v, want [%s]", registered, ActionNetworkctlReload)
	}
}

// TestFirewallFamilyRegistration:nft 工具缺席 → 整族不注册(诚实缺席);
// 点名后读取与三项受限写动作注册。
func TestFirewallFamilyRegistration(t *testing.T) {
	// 前提必须 env 无关（naslo-6tbiy）：缺席腿保持"未点名 nft"（env 无
	// 关，RegisterFirewallFamily 只看 NftTool）；在场腿用 fakeTool——
	// 真实系统路径（/usr/sbin/nft 等）在最小容器缺席，整族不注册，断
	// 言塌掉。helper 测试不真执行工具（runner 是假的），stub 只需 stat 到。
	dir := t.TempDir()
	r := NewRegistry()
	registered, err := r.RegisterFirewallFamily(NetworkTools{IPTool: fakeTool(t, dir, "ip")})
	if err != nil {
		t.Fatalf("RegisterFirewallFamily(no nft): %v", err)
	}
	if len(registered) != 0 {
		t.Errorf("registered = %v, want empty (NftTool absent)", registered)
	}
	registered, err = r.RegisterFirewallFamily(NetworkTools{NftTool: fakeTool(t, dir, "nft")})
	if err != nil {
		t.Fatalf("RegisterFirewallFamily: %v", err)
	}
	want := []string{ActionFwRulesetShow, ActionFwInit, ActionFwAdd, ActionFwDel}
	if len(registered) != len(want) {
		t.Fatalf("registered = %v, want %v", registered, want)
	}
	for i, a := range want {
		if registered[i] != a {
			t.Errorf("registered[%d] = %s, want %s", i, registered[i], a)
		}
	}
}
