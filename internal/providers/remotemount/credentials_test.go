package remotemount

// 凭据裁决单测:词形预算前置,投递形状(argv/env/秘密通道)可断言——
// PASSWD_FD=0 通道的真实端到端行为(密码逐字、stderr 不回显、带换行即
// error(13))由 2026-10-05 容器实弹钉死,证据存 bd 票,不在单测冒充。

import (
	"strings"
	"testing"
)

func TestCIFSSecretBudget(t *testing.T) {
	if err := cifsSecretBudget(nil); err == nil {
		t.Fatal("nil secret refused")
	}
	if err := cifsSecretBudget([]byte{}); err == nil {
		t.Fatal("empty secret refused (匿名共享走显式语义,不发明隐式空密码)")
	}
	if err := cifsSecretBudget(make([]byte, CIFSStdinMax+1)); err == nil {
		t.Fatal("oversize secret refused")
	}
	if err := cifsSecretBudget([]byte("x")); err != nil {
		t.Fatalf("short secret refused: %v", err)
	}
	if err := cifsSecretBudget(make([]byte, CIFSStdinMax)); err != nil {
		t.Fatalf("budget-boundary secret refused: %v", err)
	}
}

func TestCIFSDeliveryShape(t *testing.T) {
	it := cifsIntent()
	argv, env, err := cifsDelivery(it)
	if err != nil {
		t.Fatalf("delivery shape refused: %v", err)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "user=naslo") {
		t.Fatalf("argv must inject user=, got %v", argv)
	}
	for _, token := range argv {
		if strings.HasPrefix(token, "pass=") || strings.HasPrefix(token, "cred=") {
			t.Fatalf("secret option %q reached argv (double defense must hold)", token)
		}
	}
	if len(env) != 1 || env[0] != "PASSWD_FD=0" {
		t.Fatalf("env = %v, want exactly PASSWD_FD=0", env)
	}
}

func TestCIFSDeliveryRefusesWrongProtocol(t *testing.T) {
	if _, _, err := cifsDelivery(nfsIntent()); err == nil {
		t.Fatal("cifs delivery must refuse an nfs intent")
	}
}
