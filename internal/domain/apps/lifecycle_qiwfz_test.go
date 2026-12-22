package apps

// lifecycle_qiwfz_test.go — Generic 生命周期动词 completed 审计的断连存
// 活钉测(naslo-qiwfz):runtime 腿结算的瞬间客户端断开(请求 ctx 取消),
// 结算事实的审计必须照常落账(context.WithoutCancel,官方动词 jellyfin/
// immich 同款),应答是已结算回执——不得把已知结局降级成
// "completion audit failed"。

import (
	"context"
	"testing"
)

// cancelOnUpRuntime 在 Up 结算返回的瞬间取消请求 ctx(客户端断开的确定
// 性注入);其余动词照旧。
type cancelOnUpRuntime struct {
	*fakeRuntime
	cancel context.CancelFunc
}

func (r *cancelOnUpRuntime) Up(ctx context.Context, appID string) RuntimeReceipt {
	r.cancel()
	return r.fakeRuntime.Up(ctx, appID)
}

func TestStartCompletionAuditSurvivesClientDisconnect(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	caller := AuditContext{Source: auditSourceAPI, ActorID: "usr-admin"}
	app := h.mustInstall("disconnect-window", "services:\n  web:\n    image: nginx:1.27\n")
	base := &fakeRuntime{
		up:   func(uid string) RuntimeReceipt { return okReceipt("up", uid) },
		down: func(uid string) RuntimeReceipt { return okReceipt("down", uid) },
		ps:   func(uid string) RuntimeReceipt { return okReceipt("ps", uid) },
	}
	h.installRuntime(&cancelOnUpRuntime{fakeRuntime: base, cancel: cancel})

	receipt, err := h.svc.Start(ctx, app.UID, caller)
	if err != nil {
		t.Fatalf("start answered %v; the settled receipt must not be degraded into an audit error", err)
	}
	if !receipt.Known {
		t.Fatalf("receipt = %+v, want Known (the engine leg settled before the disconnect)", receipt)
	}
	for _, ev := range readAppsAuditEvents(t, h) {
		if ev.Action == auditActionAppStart && ev.Details["phase"] == "completed" {
			return // the completed fact outlived the request
		}
	}
	t.Fatalf("no completed start audit survived the client disconnect: %+v", readAppsAuditEvents(t, h))
}
