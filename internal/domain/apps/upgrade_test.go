package apps

// upgrade_test.go — 用户触发升级动词的钉测(naslo-4kl,§7 逐字:「Generic
// App 更新由用户触发」):确认门(false = typed 428 零效应)、确认锚
// (entityVersion 漂移 = RESOURCE_VERSION_CONFLICT)、门序(NOT_FOUND/
// NOT_IMPLEMENTED/DEPENDENCY_BLOCKED/nil Runtime)、三值结局逐字上抛
// (成功/确定失败/不可证)、记录零写入(版本与指纹不动)。
//
// 破坏性面纪律:每条拒绝腿都断言 Runtime 未被问(零效应);成功臂断言
// 记录与 compose 指纹原样(升级只动容器世界,不动产品记录,原则 8)。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestUpgradeConfirmGateAndEffectFreeRefusals(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("UpgradeApp", "services:\n  web:\n    image: alpine:latest\n")
	rt := h.installOkDownRuntime()

	// 确认门:false = typed 428,Runtime 零调用(绝不带着未确认的破坏面
	// 前进)。
	_, err := h.svc.Upgrade(ctx, app.UID, app.EntityVersion, false)
	wantCode(t, err, errs.CodePreconditionRequired)
	if len(rt.calls) != 0 {
		t.Fatalf("runtime calls = %v, want none (确认门前零效应)", rt.calls)
	}

	// 门序:不存在 NOT_FOUND;Official NOT_IMPLEMENTED;已卸载
	// DEPENDENCY_BLOCKED——每腿 Runtime 零调用。
	_, err = h.svc.Upgrade(ctx, "app-missing", 1, true)
	wantCode(t, err, errs.CodeNotFound)
	seedAppRow(t, h.db, "app-official", "Builtin", KindOfficial, StatusActive)
	_, err = h.svc.Upgrade(ctx, "app-official", 1, true)
	wantCode(t, err, errs.CodeNotImplemented)
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.Upgrade(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, errs.CodeDependencyBlocked)
	if len(rt.calls) != 1 || rt.calls[0] != "down:"+app.UID {
		t.Fatalf("runtime calls = %v, want only the uninstall's down", rt.calls)
	}

	// Active 但 Runtime 未接线:DEPENDENCY_BLOCKED(诚实降级)。
	h2 := newHarness(t)
	app2 := h2.mustInstall("NoRuntime", "services:\n  web:\n    image: alpine:latest\n")
	_, err = h2.svc.Upgrade(ctx, app2.UID, app2.EntityVersion, true)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestUpgradeAnchorDrift(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("DriftyApp", "services:\n  web:\n    image: alpine:latest\n")
	rt := h.installOkDownRuntime()

	// 锚漂移:调用方拿着过期的 entityVersion 确认——拒绝旧提交、报当前
	// 事实(§4.3),Runtime 零调用(过期的确认不执行破坏性动作)。
	_, err := h.svc.Upgrade(ctx, app.UID, app.EntityVersion+99, true)
	wantCode(t, err, errs.CodeVersionConflict)
	if len(rt.calls) != 0 {
		t.Fatalf("runtime calls = %v, want none (锚漂移零效应)", rt.calls)
	}
	// 记录原样:拒绝不写记录。
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || cur.EntityVersion != app.EntityVersion {
		t.Fatalf("record after refused upgrade = %+v (%v), want untouched", cur, gerr)
	}
}

func TestUpgradeThreeArmsAndZeroRecordWrite(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("UpgradeApp", "services:\n  web:\n    image: alpine:latest\n")

	// 成功臂:收敛腿的 ps 读回逐字上抛;记录零写入(版本、指纹、
	// updated_at 原样——升级不动产品记录)。
	readback := okReceipt("upgrade", app.UID, ServiceState{
		Service: "web", Container: "nas-abc-web-1", Image: "alpine:latest", State: "running",
	})
	rt := &fakeRuntime{
		ps: func(appID string) RuntimeReceipt {
			return okReceipt("ps", appID, ServiceState{
				Service: "web", Image: "alpine:3.21", State: "running",
			})
		},
		upgrade: func(appID string) RuntimeReceipt { return readback },
	}
	h.installRuntime(rt)
	before, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	r, err := h.svc.Upgrade(ctx, app.UID, before.EntityVersion, true)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if !r.Known || r.Command != "upgrade" || len(r.Services) != 1 || r.Services[0].State != "running" {
		t.Fatalf("receipt = %+v, want the proven read-back", r)
	}
	if len(rt.calls) != 2 || rt.calls[0] != "ps:"+app.UID || rt.calls[1] != "upgrade:"+app.UID {
		t.Fatalf("runtime calls = %v, want prior Ps read-back before upgrade", rt.calls)
	}
	auditEvents := readAppsAuditEvents(t, h)
	if len(auditEvents) != 2 || auditEvents[0].Action != auditActionAppUpgrade ||
		auditEvents[0].Details["phase"] != "authorized" || auditEvents[0].Details["prior_version"] != "3.21" {
		t.Fatalf("upgrade preflight audit = %+v, want prior runtime version 3.21", auditEvents)
	}
	after, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("get app after upgrade: %v", err)
	}
	if after.EntityVersion != before.EntityVersion || after.UpdatedAt != before.UpdatedAt ||
		after.ComposeFingerprint != before.ComposeFingerprint {
		t.Fatalf("record moved across an upgrade: before=%+v after=%+v (升级不写记录)", before, after)
	}

	// 确定失败臂(pull 非零退出等)逐字上抛;记录依旧原样。
	definite := definiteFailure("upgrade", app.UID)
	rt.upgrade = func(appID string) RuntimeReceipt { return definite }
	if _, err := h.svc.Upgrade(ctx, app.UID, before.EntityVersion, true); err != definite.Err {
		t.Fatalf("err = %v, want the observed definite failure verbatim", err)
	}

	// 不可证臂(Known=false,park)typed 上抛。
	unprovable := unknownReceipt("upgrade", app.UID)
	rt.upgrade = func(appID string) RuntimeReceipt { return unprovable }
	if _, err := h.svc.Upgrade(ctx, app.UID, before.EntityVersion, true); err != unprovable.Err {
		t.Fatalf("err = %v, want the typed degradation verbatim", err)
	}

	// 端口合同防御:Known=false 且 Err=nil 是畸形适配器,INTERNAL。
	rt.upgrade = func(appID string) RuntimeReceipt {
		return RuntimeReceipt{Command: "upgrade", AppID: appID}
	}
	_, err = h.svc.Upgrade(ctx, app.UID, before.EntityVersion, true)
	wantCode(t, err, errs.CodeInternal)

	// 时间尚在:全臂过程中记录的 updated_at 恒定(写后必观察的另一面:
	// 什么都没写)。
	end, err := h.svc.GetApp(ctx, app.UID)
	if err != nil || !end.UpdatedAt.Equal(before.UpdatedAt) || end.EntityVersion != before.EntityVersion {
		t.Fatalf("record drifted across the upgrade arms: %+v vs %+v (%v)", end, before, err)
	}
	if (time.Time{}).Equal(end.UpdatedAt) {
		t.Fatal("updated_at is zero — the record was never read back correctly")
	}
}
