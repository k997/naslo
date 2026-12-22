package helper

// network.link 动作族钉测(naslo-dz8.1 续作腿):argv 渲染纯函数逐词钉
// 死(实机钉死的词序——VLAN 的 link <parent> 必须在 type 之前;内核缺
// 省轴不渲染;强制/替换旗标永不入 argv)、TypedSpec 严格解码与词形门表、
// 注册边界。与 actions_network_test.go 同构;执行腿结算在领域侧。

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"naslo/internal/errs"
)

// TestLinkArgvRenderers:argv 渲染纯函数逐词钉死——拼写、词序、缺席轴
// 不渲染(STP off/mode 空/miimon 0 都是内核缺省,不进 argv)。
func TestLinkArgvRenderers(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"bond bare", LinkAddArgs(LinkPayload{Name: "bond0", Kind: "bond"}),
			[]string{"link", "add", "name", "bond0", "type", "bond"}},
		{"bond mode+miimon", LinkAddArgs(LinkPayload{Name: "bond0", Kind: "bond", Mode: "active-backup", Miimon: 100}),
			[]string{"link", "add", "name", "bond0", "type", "bond", "mode", "active-backup", "miimon", "100"}},
		{"bond lacp mode", LinkAddArgs(LinkPayload{Name: "b3", Kind: "bond", Mode: "802.3ad", Miimon: 50}),
			[]string{"link", "add", "name", "b3", "type", "bond", "mode", "802.3ad", "miimon", "50"}},
		{"vlan parent-then-type (pinned word order)", LinkAddArgs(LinkPayload{Name: "bond0.100", Kind: "vlan", Parent: "bond0", VlanID: 100}),
			[]string{"link", "add", "name", "bond0.100", "link", "bond0", "type", "vlan", "id", "100"}},
		{"bridge bare", LinkAddArgs(LinkPayload{Name: "br0", Kind: "bridge"}),
			[]string{"link", "add", "name", "br0", "type", "bridge"}},
		{"bridge stp on", LinkAddArgs(LinkPayload{Name: "br0", Kind: "bridge", STP: "on"}),
			[]string{"link", "add", "name", "br0", "type", "bridge", "stp_state", "1"}},
		{"bridge stp off omitted (kernel default)", LinkAddArgs(LinkPayload{Name: "br0", Kind: "bridge", STP: "off"}),
			[]string{"link", "add", "name", "br0", "type", "bridge"}},
		{"link del", LinkDelArgs("bond0"), []string{"link", "del", "bond0"}},
		{"master", LinkMasterArgs("eth0", "bond0"), []string{"link", "set", "eth0", "master", "bond0"}},
		{"nomaster", LinkNomasterArgs("eth0"), []string{"link", "set", "eth0", "nomaster"}},
		{"primary (U4/p1-2 pinned word order: dev→type→primary)", LinkPrimaryArgs("bond0", "eth0"),
			[]string{"link", "set", "dev", "bond0", "type", "bond", "primary", "eth0"}},
		{"mtu (dz8.4 netns-pinned word form: dev→mtu)", LinkMTUArgs("dummy9", 9000),
			[]string{"link", "set", "dev", "dummy9", "mtu", "9000"}},
		{"mtu at the INT_MAX parse ceiling", LinkMTUArgs("d0", 2147483647),
			[]string{"link", "set", "dev", "d0", "mtu", "2147483647"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: argv = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// TestLinkGateRefusals:词形门逐 token 钉死——kind 词表、kind 参数错位、
// bond 模式词表、miimon 上界、vlan 母口必填/id 词界、bridge stp 词表、
// IFNAMSIZ 名词形。全部 spawn 之前的纯事实。
func TestLinkGateRefusals(t *testing.T) {
	cases := []struct {
		name   string
		want   string // 期望的 Details["reason"] token;""=只验 CodeHelperGateRefused
		refuse bool
	}{
		// 见下表:payload 与期望 token 逐行钉。
	}
	_ = cases

	arms := []struct {
		name    string
		payload LinkPayload
		reason  string
	}{
		{"unknown kind", LinkPayload{Name: "x0", Kind: "macvlan"}, ReasonNetLinkKindInvalid},
		{"empty kind", LinkPayload{Name: "x0"}, ReasonNetLinkKindInvalid},
		{"bad bond mode", LinkPayload{Name: "x0", Kind: "bond", Mode: "round-robin"}, ReasonNetBondModeInvalid},
		{"negative miimon", LinkPayload{Name: "x0", Kind: "bond", Miimon: -1}, ReasonNetBondMiimonOutOfRange},
		{"miimon over u32", LinkPayload{Name: "x0", Kind: "bond", Miimon: 4294967296}, ReasonNetBondMiimonOutOfRange},
		{"vlan without parent", LinkPayload{Name: "x0", Kind: "vlan", VlanID: 5}, ReasonNetVlanParentRequired},
		{"vlan bad id 0", LinkPayload{Name: "x0", Kind: "vlan", Parent: "eth0", VlanID: 0}, ReasonNetVlanIDRange},
		{"vlan bad id 4095", LinkPayload{Name: "x0", Kind: "vlan", Parent: "eth0", VlanID: 4095}, ReasonNetVlanIDRange},
		{"vlan bad parent form", LinkPayload{Name: "x0", Kind: "vlan", Parent: "eth/0", VlanID: 5}, ReasonNetLinkNameInvalid},
		{"bad stp word", LinkPayload{Name: "x0", Kind: "bridge", STP: "yes"}, ReasonNetStpInvalid},
		{"bond mode on bridge", LinkPayload{Name: "x0", Kind: "bridge", Mode: "802.3ad"}, ReasonNetLinkParamMismatch},
		{"miimon on vlan", LinkPayload{Name: "x0", Kind: "vlan", Parent: "eth0", VlanID: 5, Miimon: 100}, ReasonNetLinkParamMismatch},
		{"parent on bond", LinkPayload{Name: "x0", Kind: "bond", Parent: "eth0"}, ReasonNetLinkParamMismatch},
		{"stp on bond", LinkPayload{Name: "x0", Kind: "bond", STP: "on"}, ReasonNetLinkParamMismatch},
		{"name not IFNAMSIZ", LinkPayload{Name: "way/too/long/name", Kind: "bridge"}, ReasonNetLinkNameInvalid},
	}
	for _, arm := range arms {
		err := validateLinkAdd(&arm.payload)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Errorf("%s: err = %v, want %s", arm.name, err, CodeHelperGateRefused)
			continue
		}
		if e.Details["reason"] != arm.reason {
			t.Errorf("%s: reason = %q, want %q", arm.name, e.Details["reason"], arm.reason)
		}
	}
}

// TestLinkPrimaryGateRefusals:primary 动作的词形门逐 token 钉死——
// bond 名与成员名都必须是 IFNAMSIZ 词形(缺项/空白/'/' 全拒,spawn 之前
// 的纯事实;成员资格归领域预检,helper 不复制该语义)。
func TestLinkPrimaryGateRefusals(t *testing.T) {
	r := NewRegistry()
	got, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)})
	if err != nil || len(got) != 6 {
		t.Fatalf("register: got=%v err=%v", got, err)
	}
	entry, ok := r.lookup(ActionLinkPrimary)
	if !ok {
		t.Fatal("network.link.primary not registered")
	}
	arms := []struct {
		name    string
		payload LinkPrimaryPayload
	}{
		{"empty bond", LinkPrimaryPayload{Primary: "eth0"}},
		{"empty primary", LinkPrimaryPayload{Dev: "bond0"}},
		{"bond with slash", LinkPrimaryPayload{Dev: "bond/0", Primary: "eth0"}},
		{"primary too long", LinkPrimaryPayload{Dev: "bond0", Primary: "way/too/long/name"}},
		{"primary dot-dot", LinkPrimaryPayload{Dev: "bond0", Primary: ".."}},
	}
	for _, arm := range arms {
		raw, err := json.Marshal(arm.payload)
		if err != nil {
			t.Fatalf("%s: marshal: %v", arm.name, err)
		}
		_, err = entry.prepare(raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Errorf("%s: err = %v, want %s", arm.name, err, CodeHelperGateRefused)
			continue
		}
		if arm.name == "empty primary" && e.Details["reason"] != ReasonNetLinkNameInvalid {
			t.Errorf("empty primary: reason = %v, want %s", e.Details["reason"], ReasonNetLinkNameInvalid)
		}
	}
}

// TestRegisterLinkFamily:注册边界与 payload 严格解码/词形门。
func TestRegisterLinkFamily(t *testing.T) {
	t.Run("missing ip registers nothing", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterLinkFamily(NetworkTools{IPTool: "/nonexistent/ip"})
		if err != nil || len(got) != 0 || len(r.Types()) != 0 {
			t.Errorf("missing ip: got=%v err=%v types=%v, want empty registry", got, err, r.Types())
		}
	})

	t.Run("empty tool path registers nothing", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterLinkFamily(NetworkTools{})
		if err != nil || len(got) != 0 || len(r.Types()) != 0 {
			t.Errorf("empty ip: got=%v err=%v types=%v, want empty registry", got, err, r.Types())
		}
	})

	t.Run("registers five actions on the shared ip binary", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterNetworkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("addr/route family: %v", err)
		}
		got, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		want := []string{ActionLinkAdd, ActionLinkDel, ActionLinkMaster, ActionLinkNomaster, ActionLinkPrimary, ActionLinkMTU}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("registered = %v, want %v", got, want)
		}
	})

	t.Run("link add happy plan renders pinned argv", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, ok := r.lookup(ActionLinkAdd)
		if !ok {
			t.Fatal("network.link.add not registered")
		}
		raw, err := json.Marshal(LinkPayload{Name: "bond0", Kind: "bond", Mode: "active-backup", Miimon: 100})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatal("link add must be a spawn effect")
		}
		want := []string{"link", "add", "name", "bond0", "type", "bond", "mode", "active-backup", "miimon", "100"}
		if !reflect.DeepEqual(eff.spawn.Args, want) {
			t.Errorf("spawn argv = %v, want %v", eff.spawn.Args, want)
		}
	})

	t.Run("link primary happy plan renders pinned argv", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, ok := r.lookup(ActionLinkPrimary)
		if !ok {
			t.Fatal("network.link.primary not registered")
		}
		raw, err := json.Marshal(LinkPrimaryPayload{Dev: "bond0", Primary: "eth0"})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatal("link primary must be a spawn effect")
		}
		want := []string{"link", "set", "dev", "bond0", "type", "bond", "primary", "eth0"}
		if !reflect.DeepEqual(eff.spawn.Args, want) {
			t.Errorf("spawn argv = %v, want %v", eff.spawn.Args, want)
		}
	})

	t.Run("unknown fields are refused", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, _ := r.lookup(ActionLinkDel)
		if _, err := entry.prepare(json.RawMessage(`{"name":"x0","extra":1}`)); err == nil {
			t.Fatal("unknown payload field must be refused (strict decode)")
		}
	})
}

// TestLinkMTUGateAndPlan:mtu 动作(dz8.4)的词形门与 spawn 计划——词界
// 1..2147483647(INT_MAX 是 iproute2 的 mtu 解析上界,实机钉定 exit 255;
// 设备类型专属的 minmtu/maxmtu 不归本门,那是内核侧观察到的失败终态,
// 结算归领域重观察)、IFNAMSIZ 名词形、happy 计划渲染钉定 argv。
func TestLinkMTUGateAndPlan(t *testing.T) {
	r := NewRegistry()
	if _, err := r.RegisterLinkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
		t.Fatalf("register: %v", err)
	}
	entry, ok := r.lookup(ActionLinkMTU)
	if !ok {
		t.Fatal("network.link.mtu not registered")
	}

	okArms := []LinkMTUPayload{
		{Dev: "dummy9", MTU: 9000},
		{Dev: "d0", MTU: 1},
		{Dev: "d0", MTU: 2147483647},
	}
	for _, p := range okArms {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("%+v: marshal: %v", p, err)
		}
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Errorf("%+v: prepare = %v, want nil", p, err)
			continue
		}
		if eff.spawn == nil {
			t.Errorf("%+v: must be a spawn effect", p)
		}
	}
	raw, _ := json.Marshal(LinkMTUPayload{Dev: "dummy9", MTU: 9000})
	eff, err := entry.prepare(raw)
	if err != nil {
		t.Fatalf("prepare(happy): %v", err)
	}
	want := []string{"link", "set", "dev", "dummy9", "mtu", "9000"}
	if !reflect.DeepEqual(eff.spawn.Args, want) {
		t.Errorf("spawn argv = %v, want %v", eff.spawn.Args, want)
	}

	refusals := []struct {
		name    string
		payload LinkMTUPayload
		reason  string
	}{
		{"mtu zero (not an expressible intent)", LinkMTUPayload{Dev: "d0", MTU: 0}, ReasonNetMTUOutOfRange},
		{"mtu negative", LinkMTUPayload{Dev: "d0", MTU: -1}, ReasonNetMTUOutOfRange},
		{"mtu over INT_MAX (iproute2 lexical reject, pinned)", LinkMTUPayload{Dev: "d0", MTU: 2147483648}, ReasonNetMTUOutOfRange},
		{"empty dev", LinkMTUPayload{MTU: 1500}, ReasonNetLinkNameInvalid},
		{"dev with slash", LinkMTUPayload{Dev: "et/h0", MTU: 1500}, ReasonNetLinkNameInvalid},
	}
	for _, arm := range refusals {
		raw, err := json.Marshal(arm.payload)
		if err != nil {
			t.Fatalf("%s: marshal: %v", arm.name, err)
		}
		_, err = entry.prepare(raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Errorf("%s: err = %v, want %s", arm.name, err, CodeHelperGateRefused)
			continue
		}
		if e.Details["reason"] != arm.reason {
			t.Errorf("%s: reason = %v, want %s", arm.name, e.Details["reason"], arm.reason)
		}
	}
}
