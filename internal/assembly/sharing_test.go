package assembly

// sharing_test.go — binding 启停动词按协议分派的缝钉测(naslo-c0x3;
// §5.2「域事实切换之后立即驱动渲染路径」):真实 sqlite + 真实域写路径,
// fake 渲染腿钉四件事——
//
//  1. 分派按协议:toggle 只驱动该 binding 协议的腿(SFTP 启停不碰 SMB
//     腿,反向亦然);
//  2. 回执三态如实:served(+Lagged)→ 200;failed/unknown → typed 错误
//     且域事实已落库(不回滚,调用方重读行);
//  3. 腿表没有的协议:enable 在落任何域事实之前 typed 拒绝(零副作用,
//     禁「挂上即静默不服务」);disable 照常落事实(撤下幽灵 binding 的
//     动词不被 trapping);
//  4. 腿表 nil(harness 诚实缺席)= 启停只落域事实,零腿调用;
//  5. create 动词同门(naslo-abq9):腿表非空而协议无腿 = 出生即 Enabled
//     的幽灵 binding,typed 拒且零域事实残留;小写 token 同拒;腿表 nil
//     不收窄 harness。

import (
	"context"
	"encoding/json"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// fakeBindingLeg 是可编程渲染腿:记录调用、按需回归一回执或 typed 拒绝。
type fakeBindingLeg struct {
	protocol string
	calls    int
	receipt  BindingApplyReceipt
	err      error
}

type preflightBindingLeg struct {
	fakeBindingLeg
	preflightCalls int
	preflightErr   error
}

func (l *preflightBindingLeg) PreflightBindingMutation(context.Context) error {
	l.preflightCalls++
	return l.preflightErr
}

func (l *fakeBindingLeg) Protocol() string { return l.protocol }

func (l *fakeBindingLeg) Reconcile(context.Context) (BindingApplyReceipt, error) {
	l.calls++
	if l.err != nil {
		return BindingApplyReceipt{}, l.err
	}
	return l.receipt, nil
}

// seedToggleWorld 落一条空间 + Active folder + SFTP/SMB 两条 Enabled
// binding(不同协议同 folder,域允许;分派钉测据此区分两条腿)。
func seedToggleWorld(t *testing.T) (SharingSurface, sharing.Folder, sharing.Binding, sharing.Binding) {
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
	sftpBinding, _, err := sharing.CreateBinding(ctx, db, folder.UID, sharing.BindingSpec{
		Protocol: "SFTP", ShareName: "media-sftp", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatalf("seed sftp binding: %v", err)
	}
	smbBinding, _, err := sharing.CreateBinding(ctx, db, folder.UID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "media-share", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatalf("seed smb binding: %v", err)
	}
	return SharingSurface{DB: db}, folder, sftpBinding, smbBinding
}

// TestBindingToggleDispatchesByProtocol:启停只驱动该协议的腿;滞后标注
// 不改写 served 的成功语义。
func TestBindingToggleDispatchesByProtocol(t *testing.T) {
	ctx := context.Background()
	surface, folder, sftpBinding, smbBinding := seedToggleWorld(t)
	smbLeg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	sftpLeg := &fakeBindingLeg{protocol: "SFTP", receipt: BindingApplyReceipt{State: ApplyServed, Lagged: true}}
	surface.Appliers = []BindingApplier{smbLeg, sftpLeg}

	// SFTP disable:SFTP 腿驱动(带滞后标注),SMB 腿零触达。
	view, err := surface.DisableBinding(ctx, folder.UID, sftpBinding.UID, sftpBinding.EntityVersion)
	if err != nil {
		t.Fatalf("sftp disable: %v", err)
	}
	if view.Status != sharing.BindingDisabled {
		t.Fatalf("view.Status = %q, want Disabled", view.Status)
	}
	if sftpLeg.calls != 1 || smbLeg.calls != 0 {
		t.Fatalf("leg calls after sftp disable: sftp=%d smb=%d, want 1/0 (分派按协议)", sftpLeg.calls, smbLeg.calls)
	}

	// SFTP re-enable:同腿再次驱动。
	if _, err := surface.EnableBinding(ctx, folder.UID, sftpBinding.UID, view.EntityVersion); err != nil {
		t.Fatalf("sftp re-enable: %v", err)
	}
	if sftpLeg.calls != 2 || smbLeg.calls != 0 {
		t.Fatalf("leg calls after re-enable: sftp=%d smb=%d, want 2/0", sftpLeg.calls, smbLeg.calls)
	}

	// SMB disable:SMB 腿驱动,SFTP 腿零触达。
	if _, err := surface.DisableBinding(ctx, folder.UID, smbBinding.UID, smbBinding.EntityVersion); err != nil {
		t.Fatalf("smb disable: %v", err)
	}
	if smbLeg.calls != 1 || sftpLeg.calls != 2 {
		t.Fatalf("leg calls after smb disable: sftp=%d smb=%d, want 2/1", sftpLeg.calls, smbLeg.calls)
	}
}

// TestBindingToggleApplyOutcomeHonest:非 served 回执如实上抛,域事实不
// 回滚(动词 typed 拒绝逐字透传;回执 Err 在场逐字携带;缺席时
// OPERATION_UNCERTAIN 携带归一状态)。
func TestBindingToggleApplyOutcomeHonest(t *testing.T) {
	ctx := context.Background()

	// 腿动词 typed 拒绝:逐字透传,事实已落库(§4.3 不回滚)。
	surface, folder, sftpBinding, _ := seedToggleWorld(t)
	boom := errs.E(errs.CodeInternal, "reload leg refused")
	surface.Appliers = []BindingApplier{&fakeBindingLeg{protocol: "SFTP", err: boom}}
	if _, err := surface.DisableBinding(ctx, folder.UID, sftpBinding.UID, sftpBinding.EntityVersion); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("leg refusal err = %v, want the leg's typed refusal verbatim", err)
	}
	if row, rerr := sharing.GetBinding(ctx, surface.DB, sftpBinding.UID); rerr != nil || row.Status != sharing.BindingDisabled {
		t.Fatalf("the disabled fact must stay on record (row=%+v err=%v)", row, rerr)
	}

	// failed 回执 + Err 在场:Err 逐字携带。
	surface2, folder2, sftpBinding2, _ := seedToggleWorld(t)
	dead := errs.E(errs.CodeInternal, "reload confirm failed")
	surface2.Appliers = []BindingApplier{&fakeBindingLeg{
		protocol: "SFTP", receipt: BindingApplyReceipt{State: ApplyFailed, Detail: "reload refused", Err: dead},
	}}
	_, err := surface2.DisableBinding(ctx, folder2.UID, sftpBinding2.UID, sftpBinding2.EntityVersion)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("failed receipt err = %v, want the receipt's Err carried verbatim", err)
	}

	// unknown 回执 + 无 Err:OPERATION_UNCERTAIN 携带归一状态(重观察,
	// 永不盲重试)。
	surface3, folder3, sftpBinding3, _ := seedToggleWorld(t)
	surface3.Appliers = []BindingApplier{&fakeBindingLeg{
		protocol: "SFTP", receipt: BindingApplyReceipt{State: ApplyUnknown, Detail: "observation channel dead"},
	}}
	_, err = surface3.DisableBinding(ctx, folder3.UID, sftpBinding3.UID, sftpBinding3.EntityVersion)
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unknown receipt err = %v, want OPERATION_UNCERTAIN", err)
	}
	if row, _ := sharing.GetBinding(ctx, surface3.DB, sftpBinding3.UID); row.Status != sharing.BindingDisabled {
		t.Fatal("the disabled fact must stay on record through an unknown apply outcome")
	}
}

func TestBindingTogglePreflightRefusalIsZeroTouch(t *testing.T) {
	ctx := context.Background()
	surface, folder, sftpBinding, _ := seedToggleWorld(t)
	conflict := errs.E(errs.CodeVersionConflict, "managed config drifted")
	leg := &preflightBindingLeg{
		fakeBindingLeg: fakeBindingLeg{protocol: "SFTP"},
		preflightErr:   conflict,
	}
	surface.Appliers = []BindingApplier{leg}

	_, err := surface.DisableBinding(ctx, folder.UID, sftpBinding.UID, sftpBinding.EntityVersion)
	if err != conflict {
		t.Fatalf("preflight error = %v, want the typed conflict verbatim", err)
	}
	if leg.preflightCalls != 1 || leg.calls != 0 {
		t.Fatalf("preflight/apply calls = %d/%d, want 1/0", leg.preflightCalls, leg.calls)
	}
	row, err := sharing.GetBinding(ctx, surface.DB, sftpBinding.UID)
	if err != nil || row.Status != sharing.BindingEnabled || row.EntityVersion != sftpBinding.EntityVersion {
		t.Fatalf("preflight refusal must leave the binding untouched, row=%+v err=%v", row, err)
	}
}

// TestBindingToggleLeglessProtocol:腿表非空而协议无腿——enable 在落任
// 何域事实之前 typed 拒绝(零副作用);disable 照常落事实。腿表 nil
// (harness 诚实缺席)= 启停只落域事实。
func TestBindingToggleLeglessProtocol(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, smbBinding := seedToggleWorld(t)
	smbLeg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{smbLeg}

	// SMB disable 照常(腿在)。
	disabled, err := surface.DisableBinding(ctx, folder.UID, smbBinding.UID, smbBinding.EntityVersion)
	if err != nil {
		t.Fatalf("smb disable: %v", err)
	}

	// SMB re-enable:腿在,照常。
	if _, err := surface.EnableBinding(ctx, folder.UID, smbBinding.UID, disabled.EntityVersion); err != nil {
		t.Fatalf("smb re-enable: %v", err)
	}

	// NFS(腿表没有的协议):disable 落事实,不 trapping;enable typed
	// 拒绝且零副作用(行保持 Disabled)。
	nfs, _, err := sharing.CreateBinding(ctx, surface.DB, folder.UID, sharing.BindingSpec{
		Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatalf("seed nfs binding: %v", err)
	}
	if _, err := surface.DisableBinding(ctx, folder.UID, nfs.UID, nfs.EntityVersion); err != nil {
		t.Fatalf("legless disable must commit the fact: %v", err)
	}
	stale, err := sharing.GetBinding(ctx, surface.DB, nfs.UID)
	if err != nil || stale.Status != sharing.BindingDisabled {
		t.Fatalf("legless disable row = %+v err = %v", stale, err)
	}
	_, err = surface.EnableBinding(ctx, folder.UID, nfs.UID, stale.EntityVersion)
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("legless enable err = %v, want UNSUPPORTED (typed refusal)", err)
	}
	if smbLeg.calls != 2 {
		t.Fatalf("the wrong leg must never be driven for a legless protocol: smb calls = %d", smbLeg.calls)
	}
	if row, _ := sharing.GetBinding(ctx, surface.DB, nfs.UID); row.Status != sharing.BindingDisabled {
		t.Fatal("a refused enable must leave zero side effects (row stays Disabled)")
	}

	// 腿表 nil(harness):enable 只落域事实(诚实缺席,不是降级)。
	harness, folderH, sftpH, _ := seedToggleWorld(t)
	if harness.Appliers != nil {
		t.Fatal("the harness surface must carry no legs")
	}
	if _, err := harness.DisableBinding(ctx, folderH.UID, sftpH.UID, sftpH.EntityVersion); err != nil {
		t.Fatalf("harness disable: %v", err)
	}
	disabledH, err := sharing.GetBinding(ctx, harness.DB, sftpH.UID)
	if err != nil || disabledH.Status != sharing.BindingDisabled {
		t.Fatalf("harness disable row = %+v err = %v", disabledH, err)
	}
}

// TestBindingCreateLeglessProtocol(naslo-abq9,c0x3 enable 门同型):
// CreateBinding 落 Enabled 事实——腿表非空而协议无腿时,binding 会出生即
// Enabled 且永不参与任何渲染。create 在落任何域事实之前 typed 拒绝(零副
// 作用,无「回滚域事实」问题);腿上的协议照常创建;腿表 nil(harness
// 诚实缺席)不收窄;空 token 仍归域形状门(能力门不冒充形状门)。
func TestBindingCreateLeglessProtocol(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, _ := seedToggleWorld(t)
	smbLeg := &fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{smbLeg}

	// WEBDAV(腿表外协议):typed 拒,零域事实残留。
	_, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "WEBDAV", ShareName: "media-webdav", AccessSemantics: sharing.SemanticsNative,
	})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("legless create err = %v, want UNSUPPORTED (typed refusal)", err)
	}
	if smbLeg.calls != 0 {
		t.Fatalf("a refused create must not drive any leg: calls = %d", smbLeg.calls)
	}
	rows, err := sharing.ListBindings(ctx, surface.DB, folder.UID)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("refused create must leave zero domain facts: rows = %d, want the 2 seeds only", len(rows))
	}
	for _, row := range rows {
		if row.Protocol == "WEBDAV" {
			t.Fatal("a legless protocol binding must never be born")
		}
	}

	// 小写 token:归一与域 validate 同式,同拒。
	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "webdav", ShareName: "media-webdav", AccessSemantics: sharing.SemanticsNative,
	}); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("lowercase legless create err = %v, want UNSUPPORTED", err)
	}

	// 腿上的协议照常创建(Enabled 事实 + 有腿可渲染)。
	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: sharing.SemanticsNative,
	}); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("legged create (NFS leg absent from this table) must also be refused, err = %v", err)
	}
	surface.Appliers = []BindingApplier{smbLeg, &fakeBindingLeg{protocol: "NFS", receipt: BindingApplyReceipt{State: ApplyServed}}}
	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: sharing.SemanticsNative,
	}); err != nil {
		t.Fatalf("legged create: %v", err)
	}

	// 空 token:形状缺陷归域形状门(能力门不冒充形状门)。
	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		ShareName: "media-x", AccessSemantics: sharing.SemanticsNative,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty protocol err = %v, want the domain's SCHEMA_INVALID", err)
	}

	// 腿表 nil(harness):域事实照常落(诚实缺席,不是降级)。
	harness, folderH, _, _ := seedToggleWorld(t)
	if harness.Appliers != nil {
		t.Fatal("the harness surface must carry no legs")
	}
	if _, _, err := harness.CreateBinding(ctx, folderH.UID, api.SharingBindingCreate{
		Protocol: "WEBDAV", ShareName: "media-webdav", AccessSemantics: sharing.SemanticsNative,
	}); err != nil {
		t.Fatalf("harness legless create must commit the domain fact: %v", err)
	}
}

// TestCreateBindingDrivesProtocolLeg 钉 naslo-75dv:CreateBinding 落
// Enabled 事实后立即驱动该协议渲染腿——回执 served 零错误;回执非
// served 以 typed 错误随行(binding 行已落库,事实不回滚);预检拒绝
// 发生在落任何域事实之前(零副作用,库中无行)。
func TestCreateBindingDrivesProtocolLeg(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, _ := seedToggleWorld(t)
	leg := &preflightBindingLeg{fakeBindingLeg: fakeBindingLeg{
		protocol: "NFS", receipt: BindingApplyReceipt{State: ApplyServed},
	}}
	surface.Appliers = []BindingApplier{leg}

	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "NFS", ShareName: "m-nfs", AccessSemantics: sharing.SemanticsNative,
	}); err != nil {
		t.Fatalf("create with served receipt: %v", err)
	}
	if leg.preflightCalls != 1 || leg.calls != 1 {
		t.Fatalf("leg engagement = preflight %d reconcile %d, want 1/1 (create must drive the protocol face)", leg.preflightCalls, leg.calls)
	}

	// 非 served 回执:typed 随行,Enabled 行照常存在。
	failing := &fakeBindingLeg{protocol: "WEBDAV", receipt: BindingApplyReceipt{State: ApplyFailed}}
	surface.Appliers = append(surface.Appliers, failing)
	_, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "WEBDAV", ShareName: "m-webdav", AccessSemantics: sharing.SemanticsNative,
	})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create with failed receipt err = %v, want OPERATION_UNCERTAIN carried verbatim", err)
	}
	rows, lerr := sharing.ListBindings(ctx, surface.DB, folder.UID)
	if lerr != nil {
		t.Fatal(lerr)
	}
	var webdav *sharing.Binding
	for i := range rows {
		if rows[i].Protocol == "WEBDAV" {
			webdav = &rows[i]
		}
	}
	if webdav == nil || webdav.Status != sharing.BindingEnabled {
		t.Fatalf("webdav binding row = %+v, want committed Enabled fact (domain facts are never rolled back)", webdav)
	}

	// 预检拒绝:零副作用,库中无新行。
	refuse := &preflightBindingLeg{fakeBindingLeg: fakeBindingLeg{protocol: "S3", receipt: BindingApplyReceipt{State: ApplyServed}}}
	refuse.preflightErr = errs.E(errs.CodeVersionConflict, "managed config drifted: shell edit detected")
	surface.Appliers = append(surface.Appliers, refuse)
	before, lerr := sharing.ListBindings(ctx, surface.DB, folder.UID)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if _, _, err := surface.CreateBinding(ctx, folder.UID, api.SharingBindingCreate{
		Protocol: "S3", ShareName: "m-s3", AccessSemantics: sharing.SemanticsNative,
	}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("preflight refusal err = %v, want typed passthrough", err)
	}
	after, lerr := sharing.ListBindings(ctx, surface.DB, folder.UID)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(after) != len(before) {
		t.Fatalf("bindings after refused create = %d, want %d (zero side effects)", len(after), len(before))
	}
}

// TestUpdateFolderDrivesLegsOnlyForRenderInputs 钉 naslo-75dv:folder 更
// 新仅在渲染输入(Path/ReadOnly/ProtocolHidden)变化时驱动 Enabled
// binding 的协议腿(按协议去重;Disabled binding 不触碰);纯改名
// (Name/UIHidden)零腿调用;腿失败 typed 随行且 folder 事实已更新。
func TestUpdateFolderDrivesLegsOnlyForRenderInputs(t *testing.T) {
	ctx := context.Background()
	surface, folder, sftpBinding, _ := seedToggleWorld(t)
	smbLeg := &preflightBindingLeg{fakeBindingLeg: fakeBindingLeg{
		protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed},
	}}
	sftpLeg := &fakeBindingLeg{protocol: "SFTP", receipt: BindingApplyReceipt{State: ApplyServed}}
	surface.Appliers = []BindingApplier{smbLeg, sftpLeg}
	// SFTP binding 停用(域直调,不驱动腿):受影响面只剩 SMB。
	if _, err := sharing.DisableBinding(ctx, surface.DB, sftpBinding.UID, sftpBinding.EntityVersion); err != nil {
		t.Fatal(err)
	}

	sameInputs := func(name string, path string) api.SharingFolderUpdate {
		return api.SharingFolderUpdate{
			Name: name, Path: path,
			ReadOnly: folder.ReadOnly, ProtocolHidden: folder.ProtocolHidden, UIHidden: folder.UIHidden,
		}
	}

	// 纯改名:渲染输入未变,零腿调用。
	view, err := surface.UpdateFolder(ctx, folder.UID, folder.EntityVersion, sameInputs("media-renamed", folder.Path))
	if err != nil {
		t.Fatalf("rename-only update: %v", err)
	}
	if smbLeg.calls != 0 || sftpLeg.calls != 0 || smbLeg.preflightCalls != 0 {
		t.Fatalf("legs after rename-only = smb(p%d/r%d) sftp(r%d), want all zero", smbLeg.preflightCalls, smbLeg.calls, sftpLeg.calls)
	}
	if view.Name != "media-renamed" {
		t.Fatalf("view.Name = %q", view.Name)
	}

	// Path 变化:SMB 腿预检+渲染各一次,SFTP 腿零触达。
	view2, err := surface.UpdateFolder(ctx, folder.UID, view.EntityVersion, sameInputs("media-renamed", "media/v2"))
	if err != nil {
		t.Fatalf("path update: %v", err)
	}
	if smbLeg.preflightCalls != 1 || smbLeg.calls != 1 || sftpLeg.calls != 0 {
		t.Fatalf("legs after path change = smb(p%d/r%d) sftp(r%d), want 1/1/0", smbLeg.preflightCalls, smbLeg.calls, sftpLeg.calls)
	}
	if view2.Path != "media/v2" {
		t.Fatalf("view.Path = %q, want media/v2", view2.Path)
	}

	// 腿失败:typed 随行,folder 事实已更新(不回滚)。
	smbLeg.receipt = BindingApplyReceipt{State: ApplyUnknown}
	view3, err := surface.UpdateFolder(ctx, folder.UID, view2.EntityVersion, sameInputs("media-renamed", "media/v3"))
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("path update with unknown receipt err = %v, want OPERATION_UNCERTAIN", err)
	}
	if view3.Path != "media/v3" || view3.EntityVersion <= view2.EntityVersion {
		t.Fatalf("view after failed leg = %+v, want committed fact carried alongside the typed error", view3)
	}
}

// renderPreflightLeg 是可编程的可渲染性 dry-run 腿(naslo-1jq9):记录装
// 配递来的 folder/binding 事实,按需 typed 拒绝。继承 preflightBindingLeg
// 以同时钉「指纹预检 → 渲染预检 → 域写 → 渲染腿」的顺序。
type renderPreflightLeg struct {
	preflightBindingLeg
	renderCalls int
	renderErr   error
	gotFolder   sharing.Folder
	gotBinding  sharing.Binding
}

func (l *renderPreflightLeg) PreflightBindingRender(_ context.Context, folder sharing.Folder, b sharing.Binding) error {
	l.renderCalls++
	l.gotFolder, l.gotBinding = folder, b
	return l.renderErr
}

// TestBindingCreateRenderPreflightRefusalIsZeroEffect(naslo-1jq9):create
// 面的 dry-run 拒绝——typed 逐字透传,零域事实残留,渲染腿零触达;装配
// 递给腿的是归一后的 prospective 行(protocol 大写、config 去边空、
// Status 空 = 尚未在册)与 folder 行。
func TestBindingCreateRenderPreflightRefusalIsZeroEffect(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, _ := seedToggleWorld(t)
	fresh, err := sharing.CreateFolder(ctx, surface.DB, sharing.FolderSpec{
		Name: "docs", SpaceUID: folder.SpaceUID, Path: "docs",
	})
	if err != nil {
		t.Fatalf("seed fresh folder: %v", err)
	}
	refusal := errs.E(errs.CodeSchemaInvalid,
		"smb render input: binding shb-x carries configuration outside the closed key table", "binding", "shb-x")
	leg := &renderPreflightLeg{
		preflightBindingLeg: preflightBindingLeg{
			fakeBindingLeg: fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}},
		},
		renderErr: refusal,
	}
	surface.Appliers = []BindingApplier{leg}

	view, _, err := surface.CreateBinding(ctx, fresh.UID, api.SharingBindingCreate{
		Protocol: " smb ", ShareName: " docs-share ", AccessSemantics: " native ",
		Config: json.RawMessage(` {"guest":true,"typo":1} `),
	})
	if err == nil || err.Error() != refusal.Error() {
		t.Fatalf("render preflight error = %v, want the typed refusal verbatim", err)
	}
	if view.UID != "" {
		t.Fatalf("refused create must return no view, got %+v", view)
	}
	if leg.preflightCalls != 1 || leg.renderCalls != 1 {
		t.Fatalf("preflight/render calls = %d/%d, want 1/1 (fingerprint check first, render dry-run next)", leg.preflightCalls, leg.renderCalls)
	}
	if leg.calls != 0 {
		t.Fatalf("reconcile calls = %d, want 0 (a refused create must not drive the protocol leg)", leg.calls)
	}
	rows, err := sharing.ListBindings(ctx, surface.DB, fresh.UID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("refused create must leave zero binding rows: rows=%d err=%v", len(rows), err)
	}
	if leg.gotFolder.UID != fresh.UID || leg.gotFolder.SpaceUID != fresh.SpaceUID {
		t.Fatalf("handed folder = %+v, want the create folder row", leg.gotFolder)
	}
	got := leg.gotBinding
	if got.Protocol != "SMB" || got.ShareName != "docs-share" || got.AccessSemantics != sharing.SemanticsNative ||
		got.ConfigJSON != `{"guest":true,"typo":1}` || got.Status != "" || got.FolderUID != fresh.UID {
		t.Fatalf("handed prospective binding = %+v, want the domain-normalized spec with empty Status", got)
	}
}

// TestBindingCreateRenderPreflightGreenPathNotRegressed(naslo-1jq9):dry-run
// 通过的合法创建不回退——行落 Enabled,渲染腿照常驱动一次。
func TestBindingCreateRenderPreflightGreenPathNotRegressed(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, _ := seedToggleWorld(t)
	fresh, err := sharing.CreateFolder(ctx, surface.DB, sharing.FolderSpec{
		Name: "docs", SpaceUID: folder.SpaceUID, Path: "docs",
	})
	if err != nil {
		t.Fatalf("seed fresh folder: %v", err)
	}
	leg := &renderPreflightLeg{
		preflightBindingLeg: preflightBindingLeg{
			fakeBindingLeg: fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}},
		},
	}
	surface.Appliers = []BindingApplier{leg}

	view, _, err := surface.CreateBinding(ctx, fresh.UID, api.SharingBindingCreate{
		Protocol: "SMB", ShareName: "docs-share", AccessSemantics: sharing.SemanticsNative,
		Config: json.RawMessage(`{"guest":true}`),
	})
	if err != nil {
		t.Fatalf("legal create: %v", err)
	}
	if view.Status != sharing.BindingEnabled || leg.calls != 1 || leg.renderCalls != 1 {
		t.Fatalf("legal create view=%+v calls=%d render=%d, want Enabled + 1 reconcile + 1 dry-run", view, leg.calls, leg.renderCalls)
	}
	rows, err := sharing.ListBindings(ctx, surface.DB, fresh.UID)
	if err != nil || len(rows) != 1 || rows[0].Status != sharing.BindingEnabled {
		t.Fatalf("legal create rows = %+v err = %v, want the single Enabled binding", rows, err)
	}
}

// TestBindingEnableRenderPreflightRefusalIsZeroEffect(naslo-1jq9):enable
// 面的 dry-run 拒绝——行保持 Disabled、版本不动,渲染腿零触达;递给腿的
// 是库内现行行(含当前 Status)与 folder 行。disable 不咨询渲染预检
// (撤下渲染面不引入渲染拒绝,同一腿上钉)。
func TestBindingEnableRenderPreflightRefusalIsZeroEffect(t *testing.T) {
	ctx := context.Background()
	surface, folder, _, smbBinding := seedToggleWorld(t)
	refusal := errs.E(errs.CodeSchemaInvalid, "nfs render input: binding shb-y carries no client restriction", "binding", "shb-y")
	leg := &renderPreflightLeg{
		preflightBindingLeg: preflightBindingLeg{
			fakeBindingLeg: fakeBindingLeg{protocol: "SMB", receipt: BindingApplyReceipt{State: ApplyServed}},
		},
		renderErr: refusal,
	}
	surface.Appliers = []BindingApplier{leg}
	disabled, err := surface.DisableBinding(ctx, folder.UID, smbBinding.UID, smbBinding.EntityVersion)
	if err != nil {
		t.Fatalf("seed disable: %v", err)
	}
	if leg.renderCalls != 0 {
		t.Fatalf("disable must not consult the render dry-run (render calls = %d)", leg.renderCalls)
	}

	view, err := surface.EnableBinding(ctx, folder.UID, smbBinding.UID, disabled.EntityVersion)
	if err == nil || err.Error() != refusal.Error() {
		t.Fatalf("enable render preflight error = %v, want the typed refusal verbatim", err)
	}
	if view.UID != "" {
		t.Fatalf("refused enable must return no view, got %+v", view)
	}
	if leg.renderCalls != 1 || leg.calls != 1 {
		t.Fatalf("render/reconcile calls = %d/%d, want 1/1 (the seed disable drove the leg once)", leg.renderCalls, leg.calls)
	}
	row, err := sharing.GetBinding(ctx, surface.DB, smbBinding.UID)
	if err != nil || row.Status != sharing.BindingDisabled || row.EntityVersion != disabled.EntityVersion {
		t.Fatalf("refused enable must leave the binding Disabled and untouched: row=%+v err=%v", row, err)
	}
	if leg.gotBinding.UID != smbBinding.UID || leg.gotBinding.Status != sharing.BindingDisabled {
		t.Fatalf("handed binding = %+v, want the current on-record row with its status", leg.gotBinding)
	}
	if leg.gotFolder.UID != folder.UID {
		t.Fatalf("handed folder = %+v, want the binding's folder", leg.gotFolder)
	}
}
