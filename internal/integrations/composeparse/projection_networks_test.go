package composeparse

// projection_networks_test.go — naslo-xav5:Service 级 network_mode 与
// networks(含顶层 external 标记解析)的薄投影钉测。纯解析面,不需要
// 引擎;引擎对拍(词形 parity)属 engine_crosscheck 家族,不在此重复。

import (
	"context"
	"testing"
)

func TestProjectNetworksAndNetworkMode(t *testing.T) {
	decl := `
services:
  web:
    image: nginx:1.27
    networks:
      - shared
      - appnet
  sidecar:
    image: busybox:1.37
    network_mode: host
  isolated:
    image: busybox:1.37
    network_mode: none
networks:
  shared:
    external: true
  appnet: {}
`
	got, err := New(DefaultMaxBytes).Parse(context.Background(), Request{Content: decl})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	byName := map[string]Service{}
	for _, s := range got.Services {
		byName[s.Name] = s
	}
	web := byName["web"]
	if web.NetworkMode != "" {
		t.Errorf("web.networkMode = %q, want empty", web.NetworkMode)
	}
	if len(web.Networks) != 2 {
		t.Fatalf("web.networks = %+v, want 2 refs", web.Networks)
	}
	if web.Networks[0].Name != "appnet" || web.Networks[0].External {
		t.Errorf("web.networks[0] = %+v, want appnet non-external", web.Networks[0])
	}
	if web.Networks[1].Name != "shared" || !web.Networks[1].External {
		t.Errorf("web.networks[1] = %+v, want shared external", web.Networks[1])
	}
	if byName["sidecar"].NetworkMode != "host" {
		t.Errorf("sidecar.networkMode = %q, want host", byName["sidecar"].NetworkMode)
	}
	if byName["isolated"].NetworkMode != "none" {
		t.Errorf("isolated.networkMode = %q, want none", byName["isolated"].NetworkMode)
	}
}
