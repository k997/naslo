package jellyfin

// users_disable_test.go — §10.2 矩阵 #15"用户禁用后的入口隔离"后端腿的
// 客户端钉测:全量策略回写纪律(缺 ProviderId 上游 400,实测钉死)与
// 写后读回(204 不是证据)。真机行为(禁用立即 401、重启用不复活旧
// session)由 matrix_test.go 的真 docker 腿钉死。

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestSetUserDisabledWritesAndReadsBack(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatal(err)
	}
	st, err := fx.store.GetInstance(ctx, fx.appUID)
	if err != nil {
		t.Fatal(err)
	}
	ctl, err := fx.svc.controlEndpoint(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := ctl.CreateUser(ctx, "DisableMe", "pw-DisableMe-1")
	if err != nil {
		t.Fatal(err)
	}

	readPolicy := func() map[string]any {
		t.Helper()
		u, err := ctl.GetUser(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		var policy map[string]any
		if err := json.Unmarshal(u.Policy, &policy); err != nil {
			t.Fatalf("policy decode: %v", err)
		}
		return policy
	}

	if err := ctl.SetUserDisabled(ctx, uid, true); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if got := readPolicy()["IsDisabled"]; got != true {
		t.Fatalf("disable not persisted upstream: %v", got)
	}

	if err := ctl.SetUserDisabled(ctx, uid, false); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if got := readPolicy()["IsDisabled"]; got != false {
		t.Fatalf("re-enable not persisted upstream: %v", got)
	}

	// 上游不可达的观测如实上抛(fake 摘除路由 = 资源缺席)。
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	if err := ctl.SetUserDisabled(ctx, uid, true); err == nil {
		t.Fatal("disable against a dead upstream accepted")
	}
}
