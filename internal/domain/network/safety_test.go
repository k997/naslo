package network

// 管理面存活预检测试:判定表在真实样本(intentObs 的小观察)与本机
// testdata 大样本上各跑一遍——前者钉决策逻辑,后者证明真实宿主的
// 混合形态(docker 网桥/libvirt/tailscale)按同一规则落位。

import (
	"testing"
)

// TestAdminPathsSynthetic:载体判定表。
func TestAdminPathsSynthetic(t *testing.T) {
	paths := AdminPaths(intentObs())
	// eth0(UP+global)是唯一载体:eth1 DOWN、lo 回环、host scope 不算。
	if len(paths) != 1 || paths[0].Link != "eth0" || paths[0].Addr != "10.0.0.9/24" {
		t.Fatalf("paths = %+v, want [eth0 10.0.0.9/24]", paths)
	}

	// 未知状态("")按不存活处理(fail-closed)。
	obs := intentObs()
	obs.Links[1].OperState = ""
	if got := AdminPaths(obs); len(got) != 0 {
		t.Errorf("unknown operstate must not be a path carrier: %+v", got)
	}

	// POINTOPOINT 的 UNKNOWN(如 tailscale)在 flags UP 时构成路径。
	obs = intentObs()
	obs.Links[1].OperState = "UNKNOWN"
	paths = AdminPaths(obs)
	if len(paths) != 1 || paths[0].Link != "eth0" {
		t.Errorf("UNKNOWN+UP must be a path carrier: %+v", paths)
	}

	// 回环永不构成管理路径。
	obs = intentObs()
	obs.Links[0].OperState = "UP"
	obs.Links[0].Flags = []string{"LOOPBACK", "UP"}
	obs.Links[0].Addrs = []IfaceAddr{{Family: "inet", CIDR: "127.0.0.1/8", Scope: "global"}}
	obs.Links[1].OperState = "DOWN" // 关掉 eth0
	obs.Links[1].Flags = []string{"BROADCAST"}
	if got := AdminPaths(obs); len(got) != 0 {
		t.Errorf("loopback must never be a management path: %+v", got)
	}

	// master 成员(转发 fabric)不是管理端点:eth0 一旦被桥收编,
	// 哪怕 UP 且带全局地址,也不再构成管理路径。
	obs = intentObs()
	obs.Links[1].Master = "br0"
	if got := AdminPaths(obs); len(got) != 0 {
		t.Errorf("enslaved port must not be a path carrier: %+v", got)
	}
}

// TestAdminPathsAgainstRealSample:真实宿主样本上,UP 态物理口、
// UNKNOWN 的 tailscale/zerotier 与 UP 态网桥构成路径;DOWN 的
// NO-CARRIER 网桥(哪怕带全局地址)与 veth 成员不构成。
func TestAdminPathsAgainstRealSample(t *testing.T) {
	links, err := ParseAddrShow(mustTestdata(t, "ip-addr-show.json"))
	if err != nil {
		t.Fatalf("ParseAddrShow: %v", err)
	}
	obs := Observation{Links: links, Coverage: CoverageFull}
	paths := AdminPaths(obs)
	byLink := map[string][]string{}
	for _, p := range paths {
		byLink[p.Link] = append(byLink[p.Link], p.Addr)
	}
	want := map[string]bool{
		"ens18": true, "tailscale0": true, "zthnhabwu3": true,
		"br-aaf61a86d876": true, "docker0": true, "br-f4050254e63b": true,
		"br-1a12b8f92952": true, "virbr79": true,
	}
	for link := range byLink {
		if !want[link] {
			t.Errorf("unexpected path carrier %s (sample pinned: DOWN 桥/veth 成员不构成路径)", link)
		}
	}
	for link := range want {
		if len(byLink[link]) == 0 {
			t.Errorf("missing path carrier %s", link)
		}
	}
	if got := byLink["ens18"]; len(got) == 0 || got[0] != "10.0.0.172/24" {
		t.Errorf("ens18 paths = %v, want 10.0.0.172/24 first", got)
	}
	// DOWN 的 NO-CARRIER 网桥(virbr77/78/80 等)与 veth 成员必须缺席。
	for _, absent := range []string{"virbr77", "virbr78", "virbr80", "veth058050a@if2", "lo", "vnet105"} {
		if len(byLink[absent]) != 0 {
			t.Errorf("%s must not be a path carrier (DOWN/master/loopback/点对点成员)", absent)
		}
	}
}

// TestCheckAdminPathSurvivalProjected:投影集是唯一事实源——移除最后
// 的全局地址 = 不存活;投影缺口(调用方构造错误)= 不存活,不猜补。
func TestCheckAdminPathSurvivalProjected(t *testing.T) {
	obs := intentObs()
	projected := map[string]map[string]bool{}
	for _, l := range obs.Links {
		set := map[string]bool{}
		for _, a := range l.Addrs {
			if a.Scope == "global" {
				set[a.CIDR] = true
			}
		}
		projected[l.Name] = set
	}

	survives, paths := CheckAdminPathSurvival(obs, projected)
	if !survives || len(paths) != 1 {
		t.Fatalf("baseline survives = %v paths = %+v", survives, paths)
	}

	delete(projected["eth0"], "10.0.0.9/24")
	survives, paths = CheckAdminPathSurvival(obs, projected)
	if survives || len(paths) != 0 {
		t.Errorf("after removing the last global addr: survives=%v paths=%+v", survives, paths)
	}

	// 投影缺口:唯一载体链路不在投影里 → 按不存活处理(不猜补)。
	survives, _ = CheckAdminPathSurvival(obs, map[string]map[string]bool{
		"eth1": {"192.168.50.1/24": true}, // eth1 DOWN,不构成路径;eth0 缺席
	})
	if survives {
		t.Error("a link missing from the projection must not count as surviving (fail-closed)")
	}
}
