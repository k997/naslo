package main

// main_test.go — nas-manager 入口的监听门钉测(naslo-cztn;cmd/contentd
// main_test.go 的对应面,门是收紧版:仅裸 loopback 字面量)。

import (
	"testing"

	"naslo/internal/managercore"
)

func TestValidateLoopbackListenAddr(t *testing.T) {
	ok := []string{"127.0.0.1:8092", "[::1]:8092", "127.0.0.1:1"}
	for _, addr := range ok {
		if err := managercore.ValidateLoopbackListenAddr(addr); err != nil {
			t.Errorf("ValidateLoopbackListenAddr(%q) = %v, want nil", addr, err)
		}
	}
	// nasd 的 IsLoopback 门会放过 127.5.4.3(环回段任意地址);Manager 收
	// 紧到字面量——服务令牌面没有用户会话/CSRF,非字面量监听 = 把弱认证
	// 面暴露到网络。
	bad := []string{
		"127.5.4.3:8092",      // 环回段非字面量(收紧点)
		"0.0.0.0:8092",        // 通配
		"localhost:8092",      // 主机名不是裸 IP
		"[::]:8092",           // IPv6 通配
		"192.168.1.5:8092",    // 非 loopback
		"[fe80::1%eth0]:8092", // zone 标识
		"127.0.0.1",           // 缺端口
		"127.0.0.1:0",         // 非法端口
		"127.0.0.1:65536",     // 越界端口
		"127.0.0.1:notaport",  // 非数字端口
	}
	for _, addr := range bad {
		if err := managercore.ValidateLoopbackListenAddr(addr); err == nil {
			t.Errorf("ValidateLoopbackListenAddr(%q) = nil, want typed refusal", addr)
		}
	}
}

func TestServeRefusesWithoutToken(t *testing.T) {
	// 空令牌是启动拒绝:门不能是恒放行门(错误信息点名 env 白名单)。
	err := serve([]string{"serve", "-data-dir", t.TempDir()})
	if err == nil {
		t.Fatal("serve without NASLO_MANAGER_TOKEN must refuse")
	}
}
