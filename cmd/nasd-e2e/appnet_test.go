//go:build linux

package main

// appnet_test.go — harness 隔离腿装配的探针(naslo-b6o):装配事实与主机
// 引擎三事实(podman 在 PATH、非 root 会话、nft 探测可得)逐字一致——
// 在场时 Bin/env 白名单/argv 白名单验收,缺席时是诚实缺席而非静默;Seal
// 是启动事实(迟到注册 panic)。这根探针在无 podman 的 CI 主机上走缺席
// 臂照常绿,在 nas-a/nas-app 档真机上走在场臂钉注册形状。

import (
	"os"
	"os/exec"
	"strconv"
	"testing"

	"naslo/internal/executil"
	"naslo/internal/platform/appnet"
)

func TestAppnetIsolationClassHonestRegistration(t *testing.T) {
	// 装配事实先于断言(本探针可能先于任何 newHarness 运行;once 幂等)。
	registerAppnetIsolationClass()
	podmanBin, podmanErr := exec.LookPath("podman")
	uid := os.Getuid()
	nft := appnet.ProbeNftBin()
	want := podmanErr == nil && uid > 0 && nft != ""

	c, ok := executil.Lookup(appnet.ClassNft)
	if ok != want {
		t.Fatalf("appnet class presence = %v, want %v (podman=%q uid=%d nft=%q)",
			ok, want, podmanBin, uid, nft)
	}
	if !ok {
		t.Logf("appnet isolation class honestly absent (podmanErr=%v uid=%d nft=%q)", podmanErr, uid, nft)
		return
	}
	if c.Bin != podmanBin {
		t.Fatalf("appnet class Bin = %q, want the LookPath podman %q", c.Bin, podmanBin)
	}
	if len(c.EnvKeys) != 1 || c.EnvKeys[0] != "XDG_RUNTIME_DIR" {
		t.Fatalf("appnet class env whitelist = %v, want exactly [XDG_RUNTIME_DIR]", c.EnvKeys)
	}
	netns, err := appnet.RootlessNetnsPath("/run/user/" + strconv.Itoa(uid))
	if err != nil {
		t.Fatalf("netns path: %v", err)
	}
	enter := []string{"unshare", "nsenter", "--net=" + netns, nft}
	for _, tail := range [][]string{
		{"list", "table", "inet", appnet.Table},
		{"delete", "table", "inet", appnet.Table},
		{"-f", "-"},
	} {
		if err := c.Args(append(append([]string{}, enter...), tail...)); err != nil {
			t.Fatalf("Ensure-shaped argv fails the registered class policy: %v", err)
		}
	}
	// Seal 后注册是 panic(编译期注册表纪律,cmd/nasd 同款钉)。
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("executil.Register after the harness Seal did not panic")
			}
		}()
		executil.Register(executil.Class{
			Name: "nasd-e2e.late.probe", Bin: "/bin/true",
			Args: executil.ExactArgs(), Timeout: 1, CancelSafe: true,
		})
	}()
}
