package apps

// isolation_test.go — 拒启缝的钉测(naslo-b6o):门控 Runtime 的三臂
// (确认通过原样/确认失败 typed DEPENDENCY_BLOCKED 且观察事实保留/Up 本
// 身不可证或失败透传不触发确认)、Down/Ps 零门控、构造 nil 拒绝,以及
// Service.Start 全链的 typed 拒启(fake ensure 模拟 appnet 的
// DEPENDENCY_BLOCKED——Ensure→VerifyReadback 的 fail-closed 本体由
// appnet 包钉测,这里钉消费面的联动)。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

func gateInner(t *testing.T) (*fakeRuntime, *IsolationRuntime, *[]string) {
	t.Helper()
	inner := &fakeRuntime{
		up:   func(appID string) RuntimeReceipt { return okReceipt("up", appID) },
		down: func(appID string) RuntimeReceipt { return okReceipt("down", appID) },
		ps:   func(appID string) RuntimeReceipt { return okReceipt("ps", appID) },
	}
	var ensured []string
	g, err := NewIsolationRuntime(inner, func(_ context.Context, appID string) error {
		ensured = append(ensured, appID)
		return nil
	})
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	return inner, g, &ensured
}

func TestIsolationRuntimeUpConfirmed(t *testing.T) {
	inner, g, ensured := gateInner(t)
	r := g.Up(context.Background(), "app-1")
	if !r.Known || r.Err != nil {
		t.Fatalf("confirmed isolation must pass the receipt through unmodified: %+v", r)
	}
	if len(*ensured) != 1 || (*ensured)[0] != "app-1" {
		t.Fatalf("ensure called %v, want exactly [app-1]", *ensured)
	}
	// inner 的调用恰一次 Up,Down/Ps 未被牵动。
	if len(inner.calls) != 1 || inner.calls[0] != "up:app-1" {
		t.Fatalf("inner calls = %v, want [up:app-1]", inner.calls)
	}
}

// TestIsolationRuntimeUpRefused 钉拒启形态:确认失败时 Known 与 Services
// (观察事实)保留,Err 换成 typed DEPENDENCY_BLOCKED——运行事实与拒启
// 事实同时如实呈报,不折算成任一单面。
func TestIsolationRuntimeUpRefused(t *testing.T) {
	boom := errs.E(errs.CodeDependencyBlocked, "appnet: the isolation table read-back diverges; isolation is unconfirmed")
	g, err := NewIsolationRuntime(&fakeRuntime{
		up: func(appID string) RuntimeReceipt {
			return okReceipt("up", appID, ServiceState{Service: "server", Container: "nas-abc-server-1", State: "running"})
		},
	}, func(_ context.Context, _ string) error { return boom })
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	r := g.Up(context.Background(), "app-1")
	if !r.Known {
		t.Fatal("the compose up leg WAS observed; Known must stay true (honest reporting)")
	}
	if len(r.Services) != 1 || r.Services[0].Container != "nas-abc-server-1" {
		t.Fatalf("observed services must survive the refusal: %+v", r.Services)
	}
	if !errs.Is(r.Err, errs.CodeDependencyBlocked) {
		t.Fatalf("refusal must be typed DEPENDENCY_BLOCKED, got %v", r.Err)
	}
	if r.Err == boom {
		t.Fatal("the gate must wrap the cause with app identity, not pass the bare appnet error")
	}
	var e *errs.Error
	if !errors.As(r.Err, &e) || e.Details["uid"] != "app-1" || e.Details["cause"] == "" {
		t.Fatalf("refusal must carry uid and cause details: %v", e.Details)
	}
}

func TestIsolationRuntimeUpUnprovablePassthrough(t *testing.T) {
	inner, g, ensured := gateInner(t)
	inner.up = func(appID string) RuntimeReceipt { return unknownReceipt("up", appID) }
	r := g.Up(context.Background(), "app-1")
	if r.Known || !r.Parked {
		t.Fatalf("unprovable up must pass through: %+v", r)
	}
	if len(*ensured) != 0 {
		t.Fatalf("ensure must not run for an unproven start, got %v", *ensured)
	}
}

func TestIsolationRuntimeUpDefiniteFailurePassthrough(t *testing.T) {
	inner, g, ensured := gateInner(t)
	inner.up = func(appID string) RuntimeReceipt { return definiteFailure("up", appID) }
	r := g.Up(context.Background(), "app-1")
	if !r.Known || r.Err == nil {
		t.Fatalf("definite failure must pass through: %+v", r)
	}
	if len(*ensured) != 0 {
		t.Fatalf("ensure must not run for a failed start, got %v", *ensured)
	}
}

func TestIsolationRuntimeDownPsUngated(t *testing.T) {
	inner, g, ensured := gateInner(t)
	if r := g.Down(context.Background(), "app-1"); !r.Known || r.Err != nil {
		t.Fatalf("down must pass through ungated: %+v", r)
	}
	if r := g.Ps(context.Background(), "app-1"); !r.Known || r.Err != nil {
		t.Fatalf("ps must pass through ungated: %+v", r)
	}
	if len(*ensured) != 0 {
		t.Fatalf("isolation confirm must never run on down/ps, got %v", *ensured)
	}
	if len(inner.calls) != 2 || inner.calls[0] != "down:app-1" || inner.calls[1] != "ps:app-1" {
		t.Fatalf("inner calls = %v, want [down:app-1 ps:app-1]", inner.calls)
	}
}

func TestIsolationRuntimeConstructionRejections(t *testing.T) {
	noop := func(context.Context, string) error { return nil }
	if _, err := NewIsolationRuntime(nil, noop); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nil inner must be a typed refusal, got %v", err)
	}
	if _, err := NewIsolationRuntime(&fakeRuntime{}, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nil ensure must be a typed refusal (fail-closed seam), got %v", err)
	}
}

// TestServiceStartRefusedWhenIsolationUnconfirmed 是 Start 全链的拒启钉:
// gate 过 harness.installRuntime 注入,Ensure 失败 → Start 答 typed
// DEPENDENCY_BLOCKED,回执携带观察事实。
func TestServiceStartRefusedWhenIsolationUnconfirmed(t *testing.T) {
	h := newHarness(t)
	app := h.mustInstall("iso", "services:\n  a:\n    image: nginx\n")
	boom := errs.E(errs.CodeDependencyBlocked, "appnet: the nftables leg failed; isolation is unconfirmed")
	g, err := NewIsolationRuntime(&fakeRuntime{
		up: func(appID string) RuntimeReceipt { return okReceipt("up", appID) },
	}, func(_ context.Context, _ string) error { return boom })
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	h.installRuntime(g)
	r, err := h.svc.Start(context.Background(), app.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("start must be refused with typed DEPENDENCY_BLOCKED, got %v", err)
	}
	if !r.Known || len(r.Services) != 0 {
		t.Fatalf("receipt must honestly carry the observed up leg: %+v", r)
	}
	if !errs.Is(r.Err, errs.CodeDependencyBlocked) {
		t.Fatalf("receipt err must be the refusal, got %v", r.Err)
	}
}

// TestIsolationRuntimeUpgradeGated 钉升级腿过同一缝(isolation.go 推导
// 第 4 步「升级后的启动都过同一缝」):确认通过原样;确认失败 = typed
// DEPENDENCY_BLOCKED 且收敛腿的观察事实保留;pull/收敛本身失败/不可证
// 透传不触发确认;Logs 读动词零门控。
func TestIsolationRuntimeUpgradeGated(t *testing.T) {
	inner := &fakeRuntime{
		upgrade: func(appID string) RuntimeReceipt {
			return okReceipt("upgrade", appID, ServiceState{Service: "web", State: "running"})
		},
	}
	var ensured []string
	g, err := NewIsolationRuntime(inner, func(_ context.Context, appID string) error {
		ensured = append(ensured, appID)
		return nil
	})
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	// 确认通过:回执原样,ensure 恰一次。
	r := g.Upgrade(context.Background(), "app-1")
	if !r.Known || r.Err != nil || len(r.Services) != 1 {
		t.Fatalf("confirmed upgrade must pass through: %+v", r)
	}
	if len(ensured) != 1 || ensured[0] != "app-1" {
		t.Fatalf("ensure calls = %v, want [app-1]", ensured)
	}

	// 确认失败:观察事实保留,Err 换 typed 拒启(与 Up 同型)。
	boom := errs.E(errs.CodeDependencyBlocked, "appnet: isolation read-back diverges")
	inner2 := &fakeRuntime{upgrade: func(appID string) RuntimeReceipt {
		return okReceipt("upgrade", appID, ServiceState{Service: "web", State: "running"})
	}}
	g2, err := NewIsolationRuntime(inner2, func(context.Context, string) error { return boom })
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	r2 := g2.Upgrade(context.Background(), "app-1")
	if !r2.Known || len(r2.Services) != 1 {
		t.Fatalf("the converge leg WAS observed; Known/Services must survive: %+v", r2)
	}
	if !errs.Is(r2.Err, errs.CodeDependencyBlocked) || r2.Err == boom {
		t.Fatalf("refusal must wrap the cause with app identity, got %v", r2.Err)
	}

	// 收敛腿确定失败:透传,ensure 不运行(没有已证明的启动可门控)。
	definite := definiteFailure("upgrade", "app-1")
	inner3 := &fakeRuntime{upgrade: func(appID string) RuntimeReceipt { return definite }}
	g3, err := NewIsolationRuntime(inner3, func(context.Context, string) error {
		t.Fatal("ensure must not run on a failed converge leg")
		return nil
	})
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	if r3 := g3.Upgrade(context.Background(), "app-1"); r3.Err != definite.Err {
		t.Fatalf("definite failure must pass through verbatim, got %v", r3.Err)
	}

	// Logs:读动词原样透传(不触发 ensure)。
	inner4 := &fakeRuntime{}
	g4, err := NewIsolationRuntime(inner4, func(context.Context, string) error {
		t.Fatal("logs must not trigger the isolation gate")
		return nil
	})
	if err != nil {
		t.Fatalf("new isolation runtime: %v", err)
	}
	lr := g4.Logs(context.Background(), "app-1", "web", 500)
	if lr.Command != "logs" || lr.AppID != "app-1" {
		t.Fatalf("logs pass-through = %+v", lr)
	}
	if len(inner4.calls) != 1 || inner4.calls[0] != "logs:app-1:web:500" {
		t.Fatalf("inner calls = %v, want the verbatim logs leg", inner4.calls)
	}
}
