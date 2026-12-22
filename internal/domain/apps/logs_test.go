package apps

// logs_test.go — 有界日志回看动词的钉测(naslo-4kl,§7 逐字:「NAS 只管理
// 安装/导入、启停、日志、端口、数据映射和基本状态」):门序(缺席/
// 已卸载/Official/nil Runtime 各自 typed 拒绝)、tail/service 逐字转发、
// 三值回执逐字上抛(成功/确定失败/不可证)、端口合同防御臂。
//
// 门序钉:loadActiveApp 先于 runtime 门——不存在 NOT_FOUND 压过
// DEPENDENCY_BLOCKED,与 drive 的门序一致。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

func TestAppLogsGateOrder(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// (1) 不存在:NOT_FOUND(runtime 都不被问)。
	rt := h.installOkDownRuntime()
	_, err := h.svc.AppLogs(ctx, "app-missing", "", 100)
	wantCode(t, err, errs.CodeNotFound)
	if len(rt.calls) != 0 {
		t.Fatalf("runtime calls = %v, want none (门在接缝之前)", rt.calls)
	}

	// (2) Official:通用路径 NOT_IMPLEMENTED(日志面归专用集成代码,§7)。
	seedAppRow(t, h.db, "app-official", "Builtin", KindOfficial, StatusActive)
	_, err = h.svc.AppLogs(ctx, "app-official", "", 100)
	wantCode(t, err, errs.CodeNotImplemented)
	if len(rt.calls) != 0 {
		t.Fatalf("runtime calls = %v, want none", rt.calls)
	}

	// (3) 已卸载:DEPENDENCY_BLOCKED(生命周期动词不服务停止管理的应用)。
	app := h.mustInstall("LogsApp", "services:\n  web:\n    image: alpine:latest\n")
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	rt.calls = nil // 卸载自身的 down 腿不计:以下断言的是 logs 的零调用。
	_, err = h.svc.AppLogs(ctx, app.UID, "", 100)
	wantCode(t, err, errs.CodeDependencyBlocked)
	if len(rt.calls) != 0 {
		t.Fatalf("runtime calls = %v, want none", rt.calls)
	}

	// (4) Active 但 Runtime 未接线:DEPENDENCY_BLOCKED(诚实降级,不伪装)。
	h2 := newHarness(t) // 默认 runtime=nil 的 harness
	app2 := h2.mustInstall("NoRuntime", "services:\n  web:\n    image: alpine:latest\n")
	_, err = h2.svc.AppLogs(ctx, app2.UID, "", 100)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestAppLogsReadbackVerbatim(t *testing.T) {
	h := newHarness(t)
	app := h.mustInstall("LogsApp", "services:\n  web:\n    image: alpine:latest\n")
	ctx := context.Background()

	// 成功臂:tail/service 逐字到接缝,LogText 逐字回传(空文本同成立:
	// 安静项目的诚实事实)。
	rt := &fakeRuntime{
		logs: func(appID, service string, tail int) RuntimeReceipt {
			return RuntimeReceipt{Command: "logs", AppID: appID, Known: true,
				LogText: "line-1\nline-2\n"}
		},
	}
	h.installRuntime(rt)
	r, err := h.svc.AppLogs(ctx, app.UID, "web", 500)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if !r.Known || r.LogText != "line-1\nline-2\n" || r.Command != "logs" {
		t.Fatalf("receipt = %+v, want Known=true with the verbatim text", r)
	}
	if len(rt.calls) != 1 || rt.calls[0] != "logs:"+app.UID+":web:500" {
		t.Fatalf("runtime calls = %v, want the verbatim selector forwarded", rt.calls)
	}
	// 空回看:Known=true、Text 空——不是失败。
	rt.logs = func(appID, service string, tail int) RuntimeReceipt {
		return RuntimeReceipt{Command: "logs", AppID: appID, Known: true}
	}
	r, err = h.svc.AppLogs(ctx, app.UID, "", 10000)
	if err != nil || !r.Known || r.LogText != "" {
		t.Fatalf("empty tail = (%+v, %v), want a clean Known=true empty read", r, err)
	}

	// 确定失败臂(known,Err!=nil:如 provider 的区间 SCHEMA_INVALID 或
	// 引擎非零退出)逐字上抛。
	typed := errs.E(errs.CodeSchemaInvalid, "the log tail must be between 1 and 10000 lines")
	rt.logs = func(appID, service string, tail int) RuntimeReceipt {
		return RuntimeReceipt{Command: "logs", AppID: appID, Err: typed}
	}
	if _, err := h.svc.AppLogs(ctx, app.UID, "", 20000); err != typed {
		t.Fatalf("err = %v, want the typed refusal verbatim", err)
	}

	// 不可证臂(Known=false + typed 降级)逐字上抛。
	unprovable := unknownReceipt("logs", app.UID)
	rt.logs = func(appID, service string, tail int) RuntimeReceipt { return unprovable }
	if _, err := h.svc.AppLogs(ctx, app.UID, "", 100); err != unprovable.Err {
		t.Fatalf("err = %v, want the typed degradation verbatim", err)
	}

	// 端口合同防御:Known=false 且 Err=nil 的回执是畸形适配器,INTERNAL
	// 拒绝,绝不当全清。
	rt.logs = func(appID, service string, tail int) RuntimeReceipt {
		return RuntimeReceipt{Command: "logs", AppID: appID}
	}
	_, err = h.svc.AppLogs(ctx, app.UID, "", 100)
	wantCode(t, err, errs.CodeInternal)
}
