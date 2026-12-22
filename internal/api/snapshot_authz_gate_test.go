package api

// snapshot_authz_gate_test.go — snapshot capabilities/list/create 三腿的
// 逐请求授权门钉测(naslo-zkuv,files_readgate_test.go 同形状)。
//
// §6.2「所有操作由后端按当前 Storage 有效授权校验,不能只依赖前端隐藏」;
// §6.3「查询……均按当前权限检查」。修前三腿只过会话门——未授权主体可
// 对任意有绑定空间无限创建只读快照,capabilities/list 泄露全部空间
// UID/快照名/时间。本文件钉:创建先过空间写门、历史列表先过空间读门
// (拒绝 typed 403 且域零调用)、能力呈现面逐行投影未覆盖空间(拒绝判
// 落下时整行剔除),门先于域调用。

import (
	"net/http"
	"strings"
	"testing"

	"naslo/internal/domain/protection"
	"naslo/internal/errs"
)

// TestSnapshotCreateGateAllowRefuse:创建快照先过空间写门——拒绝 typed
// 403 逐字、surface 零调用(账本与域创建都不发生);判定携带会话主体与
// 空间寻址逐字,放行 201 照常且判定真的发生过。
func TestSnapshotCreateGateAllowRefuse(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"

	f.authorizer.refuseCreate = true
	rec := f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-gate"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("refused create status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != errs.CodePermissionDenied ||
		env.Message != "snapshot-test: the snapshot create is refused" {
		t.Fatalf("refused create envelope = %v", env)
	}
	if f.surface.createCalls != 0 {
		t.Fatal("refused create must not reach the surface")
	}
	if f.authorizer.lastCreateGate.usr != "usr-admin" || f.authorizer.lastCreateGate.space != snapshotTestSpace {
		t.Fatalf("create gate addressing = %+v", f.authorizer.lastCreateGate)
	}
	f.authorizer.refuseCreate = false

	rec = f.do(t, http.MethodPost, base, "", snapshotTestCookies(false), snapshotTestKeyHeaders("k-gate"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("allowed create status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.createCalls != 1 || f.authorizer.createGateCalls != 2 {
		t.Fatalf("createCalls = %d, createGateCalls = %d, want 1/2 (the gate must judge every create)",
			f.surface.createCalls, f.authorizer.createGateCalls)
	}
}

// TestSnapshotListGateAllowRefuse:快照历史列表先过空间读门——拒绝
// typed 403 逐字、域零调用(快照名/时间零泄露);放行时域收到寻址逐字,
// 200 + 快照行照常。
func TestSnapshotListGateAllowRefuse(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	base := "/api/v1/protection/spaces/" + snapshotTestSpace + "/snapshots"

	f.authorizer.refuseRead = true
	rec := f.do(t, http.MethodGet, base, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("refused list status = %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	env := snapshotTestEnvelope(t, rec)
	if env.Code != errs.CodePermissionDenied ||
		env.Message != "snapshot-test: the space history read is refused" {
		t.Fatalf("refused list envelope = %v", env)
	}
	if f.surface.lastList != "" {
		t.Fatal("refused list must not reach the surface")
	}
	if f.authorizer.lastReadUsr != "usr-admin" || f.authorizer.lastReadSpc != snapshotTestSpace {
		t.Fatalf("list gate addressing = %s/%s", f.authorizer.lastReadUsr, f.authorizer.lastReadSpc)
	}
	f.authorizer.refuseRead = false

	f.surface.entries = []SnapshotEntryView{{Name: "snap-001", CreatedAt: "2026-10-05T12:00:00.000000000Z"}}
	rec = f.do(t, http.MethodGet, base, "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed list status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if f.surface.lastList != snapshotTestSpace {
		t.Fatalf("list forwarding = %q", f.surface.lastList)
	}
}

// TestSnapshotCapabilitiesProjection:能力呈现面逐行过空间读门(naslo-zkuv)
// ——未覆盖行整行剔除(空间 UID/支持状态零泄露),判定逐行真的发生过;
// 门的其他 typed 错误如实上抛(证据通道失效不是过滤理由);全不可见与空
// 集都是 200 + [](诚实空答,不是 403——列表没有单一寻址)。
func TestSnapshotCapabilitiesProjection(t *testing.T) {
	f := newSnapshotAPIFixture(t)
	f.surface.caps = []SnapshotCapabilityView{
		{SpaceUID: "spc-covered-1", Supported: false, Reason: protection.ReasonSnapshotNoEngine},
		{SpaceUID: "spc-hidden", Supported: true},
		{SpaceUID: "spc-covered-2", Supported: false, Reason: protection.ReasonSnapshotBackendUnsupported},
	}
	f.authorizer.refuseReadSpaces = map[string]bool{"spc-hidden": true}
	rec := f.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("projection status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"capabilities":[{"spaceUid":"spc-covered-1","supported":false,"reason":"` +
		protection.ReasonSnapshotNoEngine + `"},{"spaceUid":"spc-covered-2","supported":false,"reason":"` +
		protection.ReasonSnapshotBackendUnsupported + `"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("projected capabilities = %s, want %s", got, want)
	}
	if f.authorizer.readCalls != 3 {
		t.Fatalf("authorization judgments = %d, want one per capability row", f.authorizer.readCalls)
	}

	// 门的非授权类 typed 错误如实上抛,绝不静默当「不可见」。
	f2 := newSnapshotAPIFixture(t)
	f2.surface.caps = []SnapshotCapabilityView{{SpaceUID: "spc-x", Supported: false}}
	f2.authorizer.errReadSpaces = map[string]error{
		"spc-x": errs.E(errs.CodeDependencyBlocked, "snapshot-test: coverage evidence channel broken"),
	}
	rec = f2.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("broken evidence status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	if env := snapshotTestEnvelope(t, rec); env.Code != errs.CodeDependencyBlocked {
		t.Fatalf("broken evidence envelope = %v", env)
	}

	// 全不可见与空集:200 + [](诚实空答)。
	f3 := newSnapshotAPIFixture(t)
	f3.surface.caps = []SnapshotCapabilityView{{SpaceUID: "spc-y", Supported: true}}
	f3.authorizer.refuseReadSpaces = map[string]bool{"spc-y": true}
	rec = f3.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"capabilities":[]}` {
		t.Fatalf("all-invisible capabilities = %d %s, want 200 {\"capabilities\":[]}",
			rec.Code, rec.Body.String())
	}
	f3.surface.caps = nil
	rec = f3.do(t, http.MethodGet, "/api/v1/protection/snapshots/capabilities", "", snapshotTestCookies(false), nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"capabilities":[]}` {
		t.Fatalf("empty capabilities = %d %s, want 200 {\"capabilities\":[]}",
			rec.Code, rec.Body.String())
	}
}
