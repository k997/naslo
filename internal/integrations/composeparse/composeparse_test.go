package composeparse

// composeparse_test.go — 安全姿态投影钉测(naslo-41uf1):privileged/
// cap_add/security_opt/devices/pid/ipc/uts/userns_mode/group_add/sysctls
// 逐字进入投影;sysctls 排序为 "k=v" 串,devices 是
// "source:target:perms" 声明串。apps 域安装准入门(classifySecurityDeviations)
// 按此消费。其余投影行为钉在 projection_networks_test.go / engine_
// crosscheck_test.go,此处不重复。

import (
	"context"
	"strings"
	"testing"
)

func TestProjectionCarriesSecurityPosture(t *testing.T) {
	compose := `services:
  risky:
    image: nginx:1.27
    privileged: true
    cap_add:
      - NET_ADMIN
      - SYS_TIME
    security_opt:
      - seccomp:unconfined
    devices:
      - /dev/net/tun:/dev/net/tun:rwm
    pid: "host"
    ipc: host
    uts: host
    userns_mode: host
    group_add:
      - "101"
    sysctls:
      - net.ipv4.ip_forward=1
      - net.ipv6.conf.all.forwarding=1
  clean:
    image: nginx:1.27
`
	m, err := New(DefaultMaxBytes).Parse(context.Background(), Request{Content: compose})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var risky, clean *Service
	for i := range m.Services {
		switch m.Services[i].Name {
		case "risky":
			risky = &m.Services[i]
		case "clean":
			clean = &m.Services[i]
		}
	}
	if risky == nil || clean == nil {
		t.Fatalf("services = %+v", m.Services)
	}
	if !risky.Privileged {
		t.Error("privileged not projected")
	}
	if strings.Join(risky.CapAdd, ",") != "NET_ADMIN,SYS_TIME" {
		t.Errorf("capAdd = %v", risky.CapAdd)
	}
	if strings.Join(risky.SecurityOpt, ",") != "seccomp:unconfined" {
		t.Errorf("securityOpt = %v", risky.SecurityOpt)
	}
	if strings.Join(risky.Devices, ",") != "/dev/net/tun:/dev/net/tun:rwm" {
		t.Errorf("devices = %v", risky.Devices)
	}
	if risky.Pid != "host" || risky.Ipc != "host" || risky.Uts != "host" || risky.UserNSMode != "host" {
		t.Errorf("namespace sharing = pid:%s ipc:%s uts:%s userns:%s", risky.Pid, risky.Ipc, risky.Uts, risky.UserNSMode)
	}
	if strings.Join(risky.GroupAdd, ",") != "101" {
		t.Errorf("groupAdd = %v", risky.GroupAdd)
	}
	if strings.Join(risky.Sysctls, ",") != "net.ipv4.ip_forward=1,net.ipv6.conf.all.forwarding=1" {
		t.Errorf("sysctls = %v (want sorted k=v)", risky.Sysctls)
	}
	if clean.Privileged || clean.CapAdd != nil || clean.Pid != "" || clean.Sysctls != nil {
		t.Errorf("clean service carries posture fields: %+v", clean)
	}
}
