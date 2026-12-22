package assembly

// sharing_delete_test.go — binding 移除动词的装配钉测(naslo-allv;§5.2
// 「停用或删除 binding 只处理其协议资源」+§6.1 会话终止半边 + 最后
// binding 的实例处置评估):真实 sqlite + 真实域写路径(fake 渲染/撤权
// 腿),钉六件事——
//
//  1. 产品触发点存在:删除先协议腿(撤权终止)后行移除,行删后渲染腿
//     立即驱动(share 段从协议面实际消失);
//  2. drain 腿按协议分派,缺席 = unknown 回执如实(不是删除被拒);
//  3. 版本竞态在 drain 之前 typed 拒绝(零连接打断,零腿调用);
//  4. 跨 folder 的 bindingUid 按不存在处理(NOT_FOUND,不泄漏);
//  5. 最后一条 binding 移除时的 §5.2 处置评估按 NAS-created/External
//     分支陈述,不自动产生停止/删除授权;仍有 binding 时不携带处置;
//  6. 协议无登记实例面/登记簿无行:处置如实陈述缺席,不猜。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// fakeDrainLeg 是可编程撤权终止腿:记录调用、按需回三态回执或 typed 拒绝。
type fakeDrainLeg struct {
	protocol string
	calls    int
	receipt  sharing.ShareDrainReceipt
	err      error
}

func (l *fakeDrainLeg) Protocol() string { return l.protocol }

func (l *fakeDrainLeg) DrainBindingShare(context.Context, sharing.Binding) (sharing.ShareDrainReceipt, error) {
	l.calls++
	if l.err != nil {
		return sharing.ShareDrainReceipt{}, l.err
	}
	return l.receipt, nil
}

// seedDeleteWorld 落一条空间 + Active folder + SMB binding,可选登记一
// 个指定创建归属的 smb 实例行。
func seedDeleteWorld(t *testing.T, creation instance.Creation) (SharingSurface, sharing.Folder, sharing.Binding) {
	t.Helper()
	ctx := context.Background()
	db := mustOpenControlDB(t)
	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{
		Name: "pool0", Availability: storage.AvailabilityAvailable,
	})
	if err != nil {
		t.Fatalf("seed space: %v", err)
	}
	folder, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "media", SpaceUID: space.UID, Path: "media",
	})
	if err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	binding, _, err := sharing.CreateBinding(ctx, db, folder.UID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "media-share", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if creation != "" {
		spec := instance.Spec{
			UID: instance.MintUID(), Provider: "smb", BackendIdentity: "fp-delete-test",
			Creation: creation,
		}
		if creation == instance.CreationNASCreated {
			spec.CreationMarker = "marker-delete-test"
		}
		if _, _, err := instance.Register(ctx, db, spec); err != nil {
			t.Fatalf("seed instance: %v", err)
		}
	}
	return SharingSurface{DB: db, ProtocolInstanceKinds: map[string]string{"SMB": "smb"}}, folder, binding
}

// TestDeleteBindingDrainsThenRemovesThenDrivesLeg — 主链:协议腿收到
// drain(逐字回执透传),行移除,渲染腿随后驱动,回执如实携带 drain。
// naslo-jchs 起 drain 腿恰好两次:先断后删一次 + 渲染 settled served 后
// 收口重连窗口的有界一次(收口观察成为回执)。
func TestDeleteBindingDrainsThenRemovesThenDrivesLeg(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	leg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{leg}
	drain := &fakeDrainLeg{protocol: "SMB",
		receipt: sharing.ShareDrainReceipt{State: sharing.DrainDrained, Share: "media-share"}}
	surface.Drainers = []sharing.ShareDrainer{drain}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if drain.calls != 2 {
		t.Fatalf("drain leg calls = %d, want 2 (pre-delete drain + the bounded post-render drain, naslo-jchs)", drain.calls)
	}
	if leg.calls != 1 {
		t.Fatalf("render leg calls = %d, want 1 (行删后协议面必须收敛)", leg.calls)
	}
	if view.Drain.State != "drained" || view.Drain.Share != "media-share" {
		t.Fatalf("drain receipt must ride the view verbatim, got %+v", view.Drain)
	}
	// 本世界只播种了一条 SMB binding:它就是该协议的最后一条,处置评估
	// 必须在场(登记簿无 smb 实例行 → 空集 + 缺席成因;他协议 binding 的
	// 存在不改变「按协议评估」的口径)。
	if view.LastBindingDisposition == nil || view.LastBindingDisposition.Protocol != "SMB" {
		t.Fatalf("the last binding of its protocol must carry the disposition evaluation, got %+v", view.LastBindingDisposition)
	}
	if _, err := sharing.GetBinding(ctx, surface.DB, binding.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the binding row must be gone, got %v", err)
	}
}

// TestDeleteBindingLastBindingDispositionBranches — 票面验收:删除最后
// binding 的处置按 NAS-created/External 分支陈述;登记缺席如实陈述。
// (分支平铺为顶层测试:mustOpenControlDB 以 t.Name() 命名库文件,子测
// 名带斜杠不是合法路径。)
func TestDeleteBindingLastBindingDispositionBranches(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, instance.CreationNASCreated)
	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	d := view.LastBindingDisposition
	if d == nil || d.Protocol != "SMB" || d.ProviderKind != "smb" || len(d.Instances) != 1 {
		t.Fatalf("the last-binding deletion must evaluate the instance disposition, got %+v", d)
	}
	if d.Instances[0].Disposition != "instance-retained" || d.Instances[0].Creation != "NASCreated" {
		t.Fatalf("NAS-created branch must state instance-retained, got %+v", d.Instances[0])
	}
}

// TestDeleteBindingLastBindingExternalBranch — External 分支:仅移除引用,
// 外部实例保留(导入或停止管理不是删除授权)。
func TestDeleteBindingLastBindingExternalBranch(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, instance.CreationExternal)
	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	d := view.LastBindingDisposition
	if d == nil || len(d.Instances) != 1 || d.Instances[0].Disposition != "reference-removed" {
		t.Fatalf("external branch must state reference-removed, got %+v", d)
	}
}

// TestDeleteBindingLastBindingNoRegisteredInstance — 类别词有映射、登记
// 簿无行:处置如实陈述缺席(空集 + 成因),不猜登记行。
func TestDeleteBindingLastBindingNoRegisteredInstance(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	d := view.LastBindingDisposition
	if d == nil || len(d.Instances) != 0 || d.Detail == "" {
		t.Fatalf("a kind with no registered rows must state the absence honestly, got %+v", d)
	}
}

// TestDeleteBindingProtocolWithoutInstanceFace — 协议不在协议→类别词表
// 内(NFS 本装配无登记实例面):处置如实陈述,不猜。
func TestDeleteBindingProtocolWithoutInstanceFace(t *testing.T) {
	ctx := context.Background()
	db := mustOpenControlDB(t)
	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "p", Availability: storage.AvailabilityAvailable})
	if err != nil {
		t.Fatal(err)
	}
	folder, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{Name: "f", SpaceUID: space.UID, Path: "f"})
	if err != nil {
		t.Fatal(err)
	}
	binding, _, err := sharing.CreateBinding(ctx, db, folder.UID, sharing.BindingSpec{
		Protocol: "NFS", ShareName: "nfsexp", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatal(err)
	}
	surface := SharingSurface{DB: db} // 无 ProtocolInstanceKinds:harness 诚实缺席
	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	d := view.LastBindingDisposition
	if d == nil || d.ProviderKind != "" || d.Detail == "" {
		t.Fatalf("an unmapped protocol must state the missing instance face, got %+v", d)
	}
}

// TestDeleteBindingDispositionOnlyWhenProtocolEmpty — 同协议另一 folder
// 仍有 binding 时删除:实例处置无从谈起(omitted ≠ 评估过为空);删掉
// 最后一条时处置才在场。
func TestDeleteBindingDispositionOnlyWhenProtocolEmpty(t *testing.T) {
	ctx := context.Background()
	db := mustOpenControlDB(t)
	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "p2", Availability: storage.AvailabilityAvailable})
	if err != nil {
		t.Fatal(err)
	}
	f1, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{Name: "f1", SpaceUID: space.UID, Path: "f1"})
	if err != nil {
		t.Fatal(err)
	}
	f2, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{Name: "f2", SpaceUID: space.UID, Path: "f2"})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(folder sharing.Folder, name string) sharing.Binding {
		b, _, err := sharing.CreateBinding(ctx, db, folder.UID, sharing.BindingSpec{
			Protocol: "SMB", ShareName: name, AccessSemantics: sharing.SemanticsNative,
		})
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		return b
	}
	b1, b2 := mk(f1, "share-one"), mk(f2, "share-two")
	surface := SharingSurface{DB: db, ProtocolInstanceKinds: map[string]string{"SMB": "smb"}}

	view, err := surface.DeleteBinding(ctx, f1.UID, b1.UID, b1.EntityVersion)
	if err != nil {
		t.Fatalf("delete first: %v", err)
	}
	if view.LastBindingDisposition != nil {
		t.Fatalf("a sibling binding of the same protocol remains: no disposition is assertable, got %+v", view.LastBindingDisposition)
	}
	view, err = surface.DeleteBinding(ctx, f2.UID, b2.UID, b2.EntityVersion)
	if err != nil {
		t.Fatalf("delete last: %v", err)
	}
	if view.LastBindingDisposition == nil {
		t.Fatal("removing the protocol's last binding must carry the disposition evaluation")
	}
}

// TestDeleteBindingAbsentDrainLegIsHonestUnknown — 腿缺席:删除照常执行,
// drain 回执 unknown 携带范围与成因(不是拒绝,更不是谎称 drained)。
func TestDeleteBindingAbsentDrainLegIsHonestUnknown(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete without a drain leg must proceed, got %v", err)
	}
	if view.Drain.State != "unknown" || view.Drain.Detail == "" {
		t.Fatalf("an absent drain leg must settle unknown with scope detail, got %+v", view.Drain)
	}
	if _, err := sharing.GetBinding(ctx, surface.DB, binding.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the binding row must still be removed, got %v", err)
	}
}

// TestDeleteBindingVersionConflictRefusesBeforeDrain — 版本竞态在 drain
// 之前 typed 拒绝(版本不符的撤销不先打断客户端连接,域 RevokeBinding
// 语义逐字),行保留,零腿调用。
func TestDeleteBindingVersionConflictRefusesBeforeDrain(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	drain := &fakeDrainLeg{protocol: "SMB"}
	surface.Drainers = []sharing.ShareDrainer{drain}

	_, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion+7)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale delete must refuse typed, got %v", err)
	}
	if drain.calls != 0 {
		t.Fatalf("the drain leg must not be reached on a version conflict, calls=%d", drain.calls)
	}
	if _, err := sharing.GetBinding(ctx, surface.DB, binding.UID); err != nil {
		t.Fatalf("the binding row must survive the refused delete, got %v", err)
	}
}

// TestDeleteBindingCrossFolderUIDIsNotFound — 归属是路径事实:其它
// folder 的 bindingUid 按不存在处理。
func TestDeleteBindingCrossFolderUIDIsNotFound(t *testing.T) {
	ctx := context.Background()
	surface, _, binding := seedDeleteWorld(t, "")
	_, err := surface.DeleteBinding(ctx, "shf-other", binding.UID, binding.EntityVersion)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("a cross-folder bindingUid must answer NOT_FOUND, got %v", err)
	}
}

// TestDeleteBindingRenderLegFailureRidesAlong — 渲染腿失败:行移除事实
// 不回滚,typed 错误随行上抛(回执已携带 drain;调用方重读/重试)。
func TestDeleteBindingRenderLegFailureRidesAlong(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	leg := &fakeBindingLeg{protocol: "SMB", err: errors.New("reload refused by script")}
	surface.Appliers = []BindingApplier{leg}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err == nil {
		t.Fatalf("the render leg failure must ride the delete, got view %+v", view)
	}
	if _, err := sharing.GetBinding(ctx, surface.DB, binding.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the removed row must stay removed (域事实不回滚), got %v", err)
	}
	if view.Drain.State != "drained" && view.Drain.State != "unknown" {
		t.Fatalf("the drain receipt must still ride the view, got %+v", view.Drain)
	}
}

// TestDeleteBindingSecondDrainClosesReconnectWindow(naslo-jchs):首 drain
// 在旧 share 段与 valid users 仍现行时执行,断开的客户端可在删行→渲染完
// 成的结构性窗口内按旧准入重连——渲染 settled served 后必须再执行一次有
// 界 drain 收口:腿恰好两次(先断后删一次 + 收口一次),回执携带第二次观
// 察与窗口收口声明,删除本身零错误。
func TestDeleteBindingSecondDrainClosesReconnectWindow(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	leg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{leg}
	drain := &fakeDrainLeg{protocol: "SMB",
		receipt: sharing.ShareDrainReceipt{State: sharing.DrainDrained, Share: "media-share"}}
	surface.Drainers = []sharing.ShareDrainer{drain}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if drain.calls != 2 {
		t.Fatalf("drain leg calls = %d, want 2 (pre-delete drain + one bounded post-render drain closing the reconnect window)", drain.calls)
	}
	if view.Drain.State != "drained" || view.Drain.Share != "media-share" {
		t.Fatalf("the receipt must carry the post-render observation, got %+v", view.Drain)
	}
	if !strings.Contains(view.Drain.Detail, "reconnect window") {
		t.Fatalf("the receipt detail must declare the window closure, got %q", view.Drain.Detail)
	}
}

// TestDeleteBindingSecondDrainStillConnectedIsReported(naslo-jchs):收口
// drain 枚举仍见连接 → 回执如实 still-connected(只重观察,永不盲重发,
// 删除事实不因观察被拒)。
func TestDeleteBindingSecondDrainStillConnectedIsReported(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	leg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{leg}
	drain := &sequenceDrainLeg{protocol: "SMB"}
	surface.Drainers = []sharing.ShareDrainer{drain}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("a still-connected observation is not a refusal: %v", err)
	}
	if view.Drain.State != "still-connected" {
		t.Fatalf("the receipt must carry the honest post-render state, got %+v", view.Drain)
	}
	if !strings.Contains(view.Drain.Detail, "reconnect window") {
		t.Fatalf("the receipt detail must still scope the window, got %q", view.Drain.Detail)
	}
}

// TestDeleteBindingUnsettledRenderDeclaresOpenWindow(naslo-jchs):渲染腿
// 未 settled served → typed 错误随行,回执 Detail 明确声明重连窗口未关
// (旧准入可能仍现行,直到后续渲染收敛),不谎称收口。
func TestDeleteBindingUnsettledRenderDeclaresOpenWindow(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	leg := &fakeBindingLeg{protocol: "SMB", err: errors.New("reload refused by script")}
	surface.Appliers = []BindingApplier{leg}
	drain := &fakeDrainLeg{protocol: "SMB",
		receipt: sharing.ShareDrainReceipt{State: sharing.DrainDrained, Share: "media-share"}}
	surface.Drainers = []sharing.ShareDrainer{drain}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err == nil {
		t.Fatalf("the render leg failure must ride the delete, got view %+v", view)
	}
	if drain.calls != 1 {
		t.Fatalf("no post-render drain may run on an unsettled render, calls=%d", drain.calls)
	}
	if !strings.Contains(view.Drain.Detail, "reconnect window") {
		t.Fatalf("the receipt detail must declare the open reconnect window, got %q", view.Drain.Detail)
	}
}

// TestDeleteBindingNoRenderLegDeclaresOpenWindow(naslo-jchs):本装配没有
// 该协议的渲染腿(harness 诚实缺席)→ share 段未被本次删除重渲染,回执
// Detail 声明重连窗口未在此收口;drain 腿仍只执行先断后删的那一次。
func TestDeleteBindingNoRenderLegDeclaresOpenWindow(t *testing.T) {
	ctx := context.Background()
	surface, folder, binding := seedDeleteWorld(t, "")
	drain := &fakeDrainLeg{protocol: "SMB",
		receipt: sharing.ShareDrainReceipt{State: sharing.DrainDrained, Share: "media-share"}}
	surface.Drainers = []sharing.ShareDrainer{drain}

	view, err := surface.DeleteBinding(ctx, folder.UID, binding.UID, binding.EntityVersion)
	if err != nil {
		t.Fatalf("delete without a render leg must proceed, got %v", err)
	}
	if drain.calls != 1 {
		t.Fatalf("no post-render drain may run without a render leg, calls=%d", drain.calls)
	}
	if !strings.Contains(view.Drain.Detail, "reconnect window") {
		t.Fatalf("the receipt detail must declare the unclosed window, got %q", view.Drain.Detail)
	}
}

// sequenceDrainLeg 逐次回放回执:第一次 drained(先断后删的窗口内确实断
// 干净),第二次 still-connected(收口观察发现窗口内重连的客户端)——
// 钉「回执携带最后一次观察」的诚实投影。
type sequenceDrainLeg struct {
	protocol string
	calls    int
}

func (l *sequenceDrainLeg) Protocol() string { return l.protocol }

func (l *sequenceDrainLeg) DrainBindingShare(context.Context, sharing.Binding) (sharing.ShareDrainReceipt, error) {
	l.calls++
	if l.calls == 1 {
		return sharing.ShareDrainReceipt{State: sharing.DrainDrained, Share: "media-share", Detail: "first drain enumeration saw no connections"}, nil
	}
	return sharing.ShareDrainReceipt{State: sharing.DrainStillConnected, Share: "media-share", Detail: "post-render enumeration still sees a tree connection (a client reconnected under the old admission rules)"}, nil
}
