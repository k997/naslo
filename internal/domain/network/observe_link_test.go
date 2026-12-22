package network

// 链路明细观察面钉测(naslo-dz8.1 续作腿):ParseDetailLink 逐字节钉在
// 真实样本上(testdata/netns-link-detail.txt,unshare -rn netns 内
// iproute2-7.2.0 逐字节采集,2026-10-07;采集序列见 observe_link.go 头
// 注)。断言的是实机钉出的形状事实——设备类型词、bond/vlan/bridge 键
// 值回显、BaseName 拆分、slave 行噪声——不是想象中的键名。

import (
	"errors"
	"testing"

	"naslo/internal/errs"
)

// linkDetailFixture 采集世界的链路集(lo/bond0/eth0(dummy,入 bond0)/
// br0/bond0.100@bond0(vlan,入 br0)/veth0↔veth1/dummy9)。
func linkDetailFixture(t *testing.T) []Link {
	t.Helper()
	links, err := ParseDetailLink(mustFixture(t, "netns-link-detail.txt"))
	if err != nil {
		t.Fatalf("ParseDetailLink: %v", err)
	}
	return links
}

func linkByName(links []Link, name string) Link {
	for _, l := range links {
		if l.Name == name {
			return l
		}
	}
	return Link{}
}

// TestParseDetailLinkKinds:设备类型词逐链路钉死——bond 的 mode/miimon
// 创建参数回显、dummy 的独立类型行、veth 类型行、slave 行不进 DevKind。
func TestParseDetailLinkKinds(t *testing.T) {
	links := linkDetailFixture(t)

	bond := linkByName(links, "bond0")
	if bond.DevKind != "bond" {
		t.Errorf("bond0 DevKind = %q, want bond", bond.DevKind)
	}
	if bond.Detail == nil || bond.Detail.BondMode != "active-backup" || bond.Detail.BondMiimon != 100 {
		t.Errorf("bond0 detail = %+v, want mode active-backup miimon 100", bond.Detail)
	}

	eth := linkByName(links, "eth0")
	if eth.DevKind != "dummy" {
		t.Errorf("eth0 (dummy) DevKind = %q, want dummy", eth.DevKind)
	}
	if eth.Master != "bond0" {
		t.Errorf("eth0 master = %q, want bond0 (header token, not the _slave line)", eth.Master)
	}
	if eth.Detail != nil && (eth.Detail.BondMode != "" || eth.Detail.VLANID != 0) {
		t.Errorf("slave line keys must not leak into detail: %+v", eth.Detail)
	}

	vlan := linkByName(links, "bond0.100@bond0")
	if vlan.DevKind != "vlan" {
		t.Errorf("vlan DevKind = %q, want vlan", vlan.DevKind)
	}
	if vlan.Detail == nil || vlan.Detail.VLANID != 100 || vlan.Detail.VLANProto != "802.1Q" {
		t.Errorf("vlan detail = %+v, want id 100 protocol 802.1Q", vlan.Detail)
	}
	if vlan.BaseName != "bond0.100" {
		t.Errorf("vlan BaseName = %q, want bond0.100", vlan.BaseName)
	}

	br := linkByName(links, "br0")
	if br.DevKind != "bridge" {
		t.Errorf("br0 DevKind = %q, want bridge", br.DevKind)
	}
	if br.Detail == nil || br.Detail.BridgeSTP {
		t.Errorf("br0 detail = %+v, want stp_state 0 (stp off)", br.Detail)
	}

	v0 := linkByName(links, "veth0@veth1")
	if v0.DevKind != "veth" || v0.BaseName != "veth0" {
		t.Errorf("veth0 DevKind/BaseName = %q/%q, want veth/veth0", v0.DevKind, v0.BaseName)
	}

	d9 := linkByName(links, "dummy9")
	if d9.DevKind != "dummy" {
		t.Errorf("dummy9 DevKind = %q, want dummy", d9.DevKind)
	}

	if lo := linkByName(links, "lo"); lo.DevKind != "" || lo.Detail != nil {
		t.Errorf("lo has no detail line, got kind %q detail %+v", lo.DevKind, lo.Detail)
	}
}

// TestParseDetailLinkAddrShowSharesHeaderGrammar:addr show 与 -d link
// show 的链路头是同一条文法(实测 -d 头行多 mode DEFAULT 展示键)——
// 同一世界的两通道对同一链路给出同一 Index/Name/BaseName/Master;
// `ip -json link show`(无地址,addr_info 键缺席)与 `ip -json addr
// show` 同一词形,ParseAddrShow 照吃(naslo-ez8u)。
func TestParseDetailLinkAddrShowSharesHeaderGrammar(t *testing.T) {
	links := linkDetailFixture(t)
	addrLinks, err := ParseAddrShow(mustFixture(t, "netns-link-addr-show.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow: %v", err)
	}
	if len(links) != len(addrLinks) {
		t.Fatalf("link count mismatch: detail %d vs addr %d", len(links), len(addrLinks))
	}
	for i := range links {
		if links[i].Name != addrLinks[i].Name || links[i].Index != addrLinks[i].Index ||
			links[i].BaseName != addrLinks[i].BaseName || links[i].Master != addrLinks[i].Master {
			t.Errorf("link %d: detail %+v vs addr %+v", i, links[i], addrLinks[i])
		}
	}

	linkShow, err := ParseAddrShow(mustFixture(t, "netns-link-show.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow(ip link show): %v", err)
	}
	if len(linkShow) != len(links) {
		t.Fatalf("ip link show link count = %d, want %d", len(linkShow), len(links))
	}
	for i := range linkShow {
		if linkShow[i].Name != links[i].Name || linkShow[i].Master != links[i].Master {
			t.Errorf("ip link show %d: %+v vs detail %+v", i, linkShow[i], links[i])
		}
	}
}

// TestParseDetailLinkMalformed:消费键的解析失败是 typed 协议偏差。
func TestParseDetailLinkMalformed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"bad header", "nonsense line\n"},
		{"body before header", "    bond mode x\n"},
		{"bond miimon not a number", "1: b0: <UP> mtu 1500\n    bond mode balance-rr miimon x\n"},
		{"bond mode without value", "1: b0: <UP> mtu 1500\n    bond mode\n"},
		{"vlan id not a number", "1: v0: <UP> mtu 1500\n    vlan protocol 802.1Q id x\n"},
		{"bridge stp_state not a number", "1: br0: <UP> mtu 1500\n    bridge stp_state auto\n"},
	}
	for _, c := range cases {
		_, err := ParseDetailLink(c.raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeObservationMalformed {
			t.Errorf("%s: err = %v, want %s", c.name, err, CodeObservationMalformed)
		}
	}
}

// TestParseDetailLinkBridgeSTPOn:on 态的 stp_state 1 摆成 BridgeSTP true
// (真实采集断言,不是词表想象)。
func TestParseDetailLinkBridgeSTPOn(t *testing.T) {
	links, err := ParseDetailLink("4: br0: <BROADCAST,MULTICAST,UP> mtu 1500 qdisc noqueue state UP\n" +
		"    link/ether aa:bb:cc:dd:ee:ff brd ff:ff:ff:ff:ff:ff\n" +
		"    bridge forward_delay 1500 stp_state 1 priority 32768 vlan_filtering 0\n")
	if err != nil {
		t.Fatalf("ParseDetailLink: %v", err)
	}
	if len(links) != 1 || links[0].Detail == nil || !links[0].Detail.BridgeSTP {
		t.Fatalf("bridge stp_state 1 = %+v, want BridgeSTP true", links)
	}
}

// TestParseDetailLinkPrimaryQuirk:primary 键只在成员已收编后回显(实机
// quirk)——解析按「在则读」处理,创建时点不可证的事实在域侧拒绝进词表。
func TestParseDetailLinkPrimaryQuirk(t *testing.T) {
	links, err := ParseDetailLink("3: bond2: <BROADCAST,MULTICAST,MASTER> mtu 1500 qdisc noop state DOWN\n" +
		"    link/ether aa:bb:cc:dd:ee:ff brd ff:ff:ff:ff:ff:ff\n" +
		"    bond mode active-backup active_slave d1 miimon 0 primary d1 primary_reselect always\n")
	if err != nil {
		t.Fatalf("ParseDetailLink: %v", err)
	}
	d := links[0].Detail
	if d.BondPrimary != "d1" || d.BondMode != "active-backup" || d.BondMiimon != 0 {
		t.Errorf("bond detail = %+v, want primary d1 mode active-backup miimon 0", d)
	}
}

// TestParseDetailLinkPrimaryFixture:primary 结算锚的真实采集钉测(p1 态
// fixture,unshare -rn netns 内 iproute2-7.2.0 逐字节采集,2026-10-07;
// 采集序列:lo up → dummy9 up+地址 → bond1(active-backup miimon 100)→
// dummy8 down 入 bond1 → `ip link set dev bond1 type bond primary
// dummy8`)。收编后 -d 明细回显 `primary dummy8` 键——bond-primary 意图
// 的唯一结算证据形态;同文件 addr 面钉成员 master 令牌与管理路径载体。
func TestParseDetailLinkPrimaryFixture(t *testing.T) {
	links, err := ParseDetailLink(mustFixture(t, "netns-link-detail-p1.txt"))
	if err != nil {
		t.Fatalf("ParseDetailLink: %v", err)
	}
	bond := linkByName(links, "bond1")
	if bond.DevKind != "bond" || bond.Detail == nil {
		t.Fatalf("bond1 = %+v, want bond with detail", bond)
	}
	if bond.Detail.BondPrimary != "dummy8" || bond.Detail.BondMode != "active-backup" || bond.Detail.BondMiimon != 100 {
		t.Errorf("bond1 detail = %+v, want primary dummy8 mode active-backup miimon 100", bond.Detail)
	}
	member := linkByName(links, "dummy8")
	if member.Master != "bond1" || member.DevKind != "dummy" {
		t.Errorf("dummy8 = %+v, want dummy master bond1", member)
	}
	carrier := linkByName(links, "dummy9")
	if carrier.DevKind != "dummy" {
		t.Errorf("dummy9 = %+v, want dummy (management path carrier)", carrier)
	}

	addrs, err := ParseAddrShow(mustFixture(t, "netns-link-addr-p1.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow: %v", err)
	}
	byBase := baseLinkIndex(addrs)
	if i, ok := byBase["dummy9"]; !ok {
		t.Fatal("dummy9 missing from the addr fixture")
	} else {
		found := false
		for _, a := range addrs[i].Addrs {
			if a.CIDR == "10.99.0.9/24" && a.Scope == "global" {
				found = true
			}
		}
		if !found {
			t.Errorf("dummy9 addrs = %+v, want global 10.99.0.9/24", addrs[i].Addrs)
		}
	}
	if i, ok := byBase["bond1"]; !ok || len(addrs[i].Addrs) != 0 {
		t.Errorf("bond1 addrs = %+v, want none (bond stays addressless in the p1 world)", addrs)
	}
	if i, ok := byBase["dummy8"]; !ok || addrs[i].Master != "bond1" {
		t.Errorf("dummy8 master fact = %+v, want bond1 (addr-plane master token)", addrs)
	}
}
