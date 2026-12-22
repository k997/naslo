package helper

// network.addr/route 动作族钉测:argv 渲染纯函数逐词钉死(强制/替换
// 旗标永不入 argv 是红线)、TypedSpec 严格解码与词形门表、注册边界
// (缺工具不注册/相对路径 boot 拒绝)。执行腿的三态结算在领域侧
// (domain/network apply_test 用真实 ip 输出 fixture 钉),本包只保证
// "渲染出的 spawn 计划逐词正确"。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"naslo/internal/errs"
)

// fakeIPBin 在临时目录造一个可执行的假 ip(注册期的 resolveTool 只看
// 绝对路径+常规文件+执行位;spawn 由 cmd/nas-helper 注入,本包不执行)。
func fakeIPBin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ip")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake ip: %v", err)
	}
	return path
}

// TestNetworkArgvRenderers:argv 渲染纯函数逐词钉死——拼写、顺序、
// 缺席轴不渲染、metric 0 不渲染。回退脚本(领域侧)消费同一组函数,
// 这里钉的是唯一拼写来源。
func TestNetworkArgvRenderers(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"addr add", AddrAddArgs("10.0.0.9/24", "eth0"),
			[]string{"addr", "add", "10.0.0.9/24", "dev", "eth0"}},
		{"addr del", AddrDelArgs("10.0.0.9/24", "eth0"),
			[]string{"addr", "del", "10.0.0.9/24", "dev", "eth0"}},
		{"route add full", RouteAddArgs("default", "10.0.0.1", "eth0", 100),
			[]string{"route", "add", "default", "via", "10.0.0.1", "dev", "eth0", "metric", "100"}},
		{"route add no via", RouteAddArgs("10.55.0.0/16", "", "eth0", 42),
			[]string{"route", "add", "10.55.0.0/16", "dev", "eth0", "metric", "42"}},
		{"route add metric 0 omitted", RouteAddArgs("10.55.0.0/16", "", "eth0", 0),
			[]string{"route", "add", "10.55.0.0/16", "dev", "eth0"}},
		{"route del dst only", RouteDelArgs("10.55.0.0/16", "", ""),
			[]string{"route", "del", "10.55.0.0/16"}},
		{"route del dst+via+dev", RouteDelArgs("default", "10.0.0.1", "eth0"),
			[]string{"route", "del", "default", "via", "10.0.0.1", "dev", "eth0"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: argv = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// TestRegisterNetworkFamily:注册边界与 payload 严格解码/词形门。
func TestRegisterNetworkFamily(t *testing.T) {
	t.Run("missing ip registers nothing", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterNetworkFamily(NetworkTools{IPTool: "/nonexistent/ip"})
		if err != nil || len(got) != 0 || len(r.Types()) != 0 {
			t.Errorf("missing ip: got=%v err=%v types=%v, want empty registry", got, err, r.Types())
		}
	})

	t.Run("relative tool path is a boot error", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterNetworkFamily(NetworkTools{IPTool: "ip"})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Errorf("relative path = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})

	t.Run("all four actions register with the tool", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterNetworkFamily(NetworkTools{IPTool: fakeIPBin(t)})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		want := []string{ActionAddrAdd, ActionAddrDel, ActionRouteAdd, ActionRouteDel}
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(r.Types(), want) {
			t.Errorf("registered = %v types = %v, want %v", got, r.Types(), want)
		}
	})

	t.Run("happy payload renders the pinned argv", func(t *testing.T) {
		ipBin := fakeIPBin(t)
		r := NewRegistry()
		if _, err := r.RegisterNetworkFamily(NetworkTools{IPTool: ipBin}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, ok := r.lookup(ActionAddrAdd)
		if !ok {
			t.Fatal("network.addr.add not registered")
		}
		raw, _ := json.Marshal(AddrPayload{Link: "eth0", Addr: "10.0.0.9/24"})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Tool != ipBin {
			t.Fatalf("spawn plan = %+v, want the registered ip bin", eff.spawn)
		}
		if !reflect.DeepEqual(eff.spawn.Args, AddrAddArgs("10.0.0.9/24", "eth0")) {
			t.Errorf("argv = %v, want %v", eff.spawn.Args, AddrAddArgs("10.0.0.9/24", "eth0"))
		}
		if eff.spawn.Timeout != networkFamilyTimeout {
			t.Errorf("timeout = %v, want %v", eff.spawn.Timeout, networkFamilyTimeout)
		}
		if eff.probe != nil {
			t.Error("network family carries no probe leg: settlement is the domain re-observation channel (§10)")
		}
	})

	t.Run("route add renders via/dev/metric axes", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterNetworkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, _ := r.lookup(ActionRouteAdd)
		raw, _ := json.Marshal(RoutePayload{Dst: "default", Via: "10.0.0.1", Dev: "eth0", Metric: 100})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if !reflect.DeepEqual(eff.spawn.Args, RouteAddArgs("default", "10.0.0.1", "eth0", 100)) {
			t.Errorf("argv = %v, want %v", eff.spawn.Args, RouteAddArgs("default", "10.0.0.1", "eth0", 100))
		}
	})

	t.Run("route del renders only the declared axes", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterNetworkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
			t.Fatalf("register: %v", err)
		}
		entry, _ := r.lookup(ActionRouteDel)
		raw, _ := json.Marshal(RoutePayload{Dst: "10.55.0.0/16"})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if !reflect.DeepEqual(eff.spawn.Args, RouteDelArgs("10.55.0.0/16", "", "")) {
			t.Errorf("argv = %v, want %v", eff.spawn.Args, RouteDelArgs("10.55.0.0/16", "", ""))
		}
	})
}

// TestNetworkPayloadGates:词形门表——严格解码、IFNAMSIZ、canonical
// 拼写、metric 上界、route add 必填出口。每条拒绝都带封闭词表 reason。
func TestNetworkPayloadGates(t *testing.T) {
	r := NewRegistry()
	if _, err := r.RegisterNetworkFamily(NetworkTools{IPTool: fakeIPBin(t)}); err != nil {
		t.Fatalf("register: %v", err)
	}

	// 严格解码:未知字段拒绝(SCHEMA_INVALID,server 断连级)。
	entry, _ := r.lookup(ActionAddrAdd)
	if _, err := entry.prepare(json.RawMessage(`{"link":"eth0","addr":"10.0.0.9/24","evil":1}`)); err == nil {
		t.Error("unknown payload field must be refused")
	}

	cases := []struct {
		name   string
		action string
		raw    string
		reason string
	}{
		{"addr link empty", ActionAddrAdd, `{"link":"","addr":"10.0.0.9/24"}`, ReasonNetLinkNameInvalid},
		{"addr link too long", ActionAddrAdd, `{"link":"aaaaaaaaaaaaaaaa","addr":"10.0.0.9/24"}`, ReasonNetLinkNameInvalid},
		{"addr link slash", ActionAddrAdd, `{"link":"eth/0","addr":"10.0.0.9/24"}`, ReasonNetLinkNameInvalid},
		{"addr link dotdot", ActionAddrAdd, `{"link":"..","addr":"10.0.0.9/24"}`, ReasonNetLinkNameInvalid},
		{"addr link whitespace", ActionAddrAdd, `{"link":"et h0","addr":"10.0.0.9/24"}`, ReasonNetLinkNameInvalid},
		{"addr not cidr", ActionAddrAdd, `{"link":"eth0","addr":"10.0.0.9"}`, ReasonNetAddrNotCanonical},
		{"addr prefix overflow", ActionAddrAdd, `{"link":"eth0","addr":"10.0.0.9/33"}`, ReasonNetAddrNotCanonical},
		{"addr non-canonical v6", ActionAddrAdd, `{"link":"eth0","addr":"2001:DB8::1/64"}`, ReasonNetAddrNotCanonical},
		{"addr del same gates", ActionAddrDel, `{"link":"eth0","addr":"10.0.0.9"}`, ReasonNetAddrNotCanonical},
		{"route dst bad", ActionRouteAdd, `{"dst":"10.0.0.0","dev":"eth0"}`, ReasonNetDstInvalid},
		{"route dst non-canonical", ActionRouteAdd, `{"dst":"2001:DB8::/64","dev":"eth0"}`, ReasonNetDstInvalid},
		{"route via bad", ActionRouteAdd, `{"dst":"default","via":"10.0.0.256","dev":"eth0"}`, ReasonNetViaNotCanonical},
		{"route add dev required", ActionRouteAdd, `{"dst":"default"}`, ReasonNetDevRequired},
		{"route metric negative", ActionRouteAdd, `{"dst":"10.55.0.0/16","dev":"eth0","metric":-1}`, ReasonNetMetricOutOfRange},
		{"route metric overflow", ActionRouteAdd, `{"dst":"10.55.0.0/16","dev":"eth0","metric":4294967296}`, ReasonNetMetricOutOfRange},
		{"route del dev word", ActionRouteDel, `{"dst":"10.55.0.0/16","dev":"eth/0"}`, ReasonNetLinkNameInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			entry, ok := r.lookup(c.action)
			if !ok {
				t.Fatalf("action %s not registered", c.action)
			}
			_, err := entry.prepare(json.RawMessage(c.raw))
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
				t.Fatalf("prepare(%s) = %v, want %s", c.raw, err, CodeHelperGateRefused)
			}
			if e.Details["reason"] != c.reason {
				t.Errorf("reason = %q, want %q", e.Details["reason"], c.reason)
			}
		})
	}

	// 合法形态对照:default 目的、canonical v6、route del 缺省轴都放行。
	ok := []struct {
		action string
		raw    string
	}{
		{ActionAddrAdd, `{"link":"eth0","addr":"2001:db8::1/64"}`},
		{ActionRouteAdd, `{"dst":"default","via":"10.0.0.1","dev":"eth0","metric":100}`},
		{ActionRouteAdd, `{"dst":"2001:db8::/32","dev":"eth0"}`},
		{ActionRouteDel, `{"dst":"10.55.0.0/16"}`},
		{ActionRouteDel, `{"dst":"default","via":"10.0.0.1","dev":"eth0"}`},
	}
	for _, c := range ok {
		entry, _ := r.lookup(c.action)
		if _, err := entry.prepare(json.RawMessage(c.raw)); err != nil {
			t.Errorf("prepare(%s %s) = %v, want nil", c.action, c.raw, err)
		}
	}
}
