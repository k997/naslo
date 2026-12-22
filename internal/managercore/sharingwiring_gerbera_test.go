package managercore

// sharingwiring_gerbera_test.go — Gerbera 生产面装配的竖切钉测(naslo-
// ipkw7.3):面/Provider 管线全部复用,本文件钉的是 Manager 侧装配事实——
//   - 装配登记:provider_instances 出现恰一条 gerbera 行(pin- 前缀 /
//     Confirmed / NASCreated,marker 指向受控 plan.json),受控目录形状成立;
//   - 未知 UID:Surface 四方法 typed NOT_FOUND(错误码断言,不看文案);
//   - plan 基线缝:错误 ExpectedPlanDigest → typed RESOURCE_VERSION_CONFLICT
//     且宿主零触碰(plan.json 字节未变);
//   - 工具缺席的诚实形状:docker/ss 类缺席时 Deploy/Stop typed
//     EXEC_CLASS_UNREGISTERED,观察面照常可读(plan 落盘后)。
//
// 装配走 assembleGerberaFace 直驱(reshape 同 sharingwiring_smb_test.go 的
// 竖切姿势),不进 Build:注入缝是 dataDir + Core 通道,不需要整机装配。
// 内容源折算钉测用 fakeCorePlane(sharingwiring_test.go 的 Core 替身):
// folder 事实 → 资源行 Path ⊕ folder.Path。

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// gerberaTestImage 是渲染门接受的 digest 钉版镜像引用(形状合法即通过;
// 装配钉测不真拉镜像)。
const gerberaTestImage = "gerbera/gerbera@sha256:" +
	"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// assembleGerberaForTest 构造 Gerbera 面竖切:真实 Manager 库 + fake Core
// 通道 + 临时数据目录。
func assembleGerberaForTest(t *testing.T) (*gerberaFace, *fakeCorePlane) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	core, coreClient := newFakeCoreChannelForTest(t)
	f, err := assembleGerberaFace(context.Background(), db, coreClient, dir)
	if err != nil {
		t.Fatalf("assembleGerberaFace: %v", err)
	}
	return f, core
}

// newFakeCoreChannelForTest 起一个 fake Core folder 事实面并返回客户端(与
// assembleSharingForTest 的替身同一契约:folder 行 + 资源访问根)。
func newFakeCoreChannelForTest(t *testing.T) (*fakeCorePlane, *CoreClient) {
	t.Helper()
	core := &fakeCorePlane{token: testServiceToken, folders: map[string][]CoreFolder{}}
	core.accessRows = map[string][]CoreProtocolAccessRow{}
	dataRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataRoot, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	core.roots = []CoreRoot{{
		UID: testRootUID, Name: "vault", Path: dataRoot,
		Provider: "fslocal", Status: "Managed", Availability: "Available",
	}}
	core.folders[testRootUID] = []CoreFolder{{
		UID: testFolderUID, RootUID: testRootUID, Name: "media", Path: "media",
		EntityVersion: 1,
	}}
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	client, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	return core, client
}

// gerberaPlanRequestForTest 是一份形状合法的 plan 提交体(内容源引用 fake
// Core 的 folder)。
func gerberaPlanRequestForTest(expected string) api.GerberaPlanRequest {
	return api.GerberaPlanRequest{
		ExpectedPlanDigest: expected,
		FriendlyName:       "Naslo Media",
		Port:               49494,
		Image:              gerberaTestImage,
		Sources:            []api.GerberaSourceSpec{{FolderUID: testFolderUID, Name: "media"}},
	}
}

// TestManagerGerberaAssemblyRegistersInstance:装配落恰一条 gerbera 登记
// (Confirmed/NASCreated,pin- 前缀,marker 指向受控 plan.json),受控目录
// 形状成立(config/ + data/ 在 0700 根下),plan.json 未落盘(零宿主落笔)。
func TestManagerGerberaAssemblyRegistersInstance(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()
	recs, err := instance.List(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == gerbera.ProviderKind {
			if rec != nil {
				t.Fatalf("the gerbera assembly must register exactly one instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no gerbera registration landed at assembly")
	}
	if !strings.HasPrefix(rec.UID, "pin-") || len(rec.UID) != 26 {
		t.Fatalf("registered uid = %q, want the registry-minted pin-* shape", rec.UID)
	}
	if rec.UID != f.uid || rec.IdentityState != instance.StateConfirmed ||
		rec.Creation != instance.CreationNASCreated || rec.CreationMarker != f.paths.PlanPath {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated pinned to the managed plan", rec)
	}
	if rec.BackendIdentity == "" {
		t.Fatal("registration carries no provider backend identity fingerprint")
	}
	// 受控目录形状:根 0700,config/ 与 data/ 在场。
	fi, err := os.Stat(f.dir)
	if err != nil || !fi.IsDir() {
		t.Fatalf("controlled state dir missing: %v", err)
	}
	if mode := fi.Mode().Perm(); mode != 0o700 {
		t.Fatalf("controlled state dir mode = %o, want 0700", mode)
	}
	for _, sub := range []string{filepath.Dir(f.paths.ConfigPath), f.dataDir} {
		if fi, err := os.Stat(sub); err != nil || !fi.IsDir() {
			t.Fatalf("controlled subdirectory %s missing (%v)", sub, err)
		}
	}
	// 装配零宿主落笔:plan.json 只在首次 Apply 落盘。
	if _, err := os.Stat(f.paths.PlanPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the managed plan must not exist before the first apply, stat = %v", err)
	}
	rec2, err := instance.Resolve(ctx, f.db, f.uid)
	if err != nil || rec2.IdentityState != instance.StateConfirmed {
		t.Fatalf("registration must resolve as confirmed: %+v (%v)", rec2, err)
	}
	// 落盘之后同路径重装配:UID 从 plan 的 managed 标记读回,复认同一身份
	// (首落盘前没有 on-disk 锚,重装配铸新 UID 是设计事实)。
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123"); err != nil {
		t.Fatalf("first landing apply: %v", err)
	}
	rewired, err := assembleGerberaFace(ctx, f.db, f.core, filepath.Dir(f.dir))
	if err != nil {
		t.Fatalf("re-assembly on the same data dir: %v", err)
	}
	if rewired.uid != f.uid {
		t.Fatalf("same-path re-assembly minted %s, want the on-disk uid %s", rewired.uid, f.uid)
	}
	rec3, err := instance.Resolve(ctx, f.db, rewired.uid)
	if err != nil || rec3.IdentityState != instance.StateConfirmed {
		t.Fatalf("re-assembly must land on the confirmed registration: %+v (%v)", rec3, err)
	}
}

// TestManagerGerberaAssemblyRefusesUnmarkedPlan(naslo-vhgcy 同批):受管
// plan.json 在场但不携带 NAS managed 标记(外来替换/宿主编辑的形态)=
// 装配 typed 拒绝,错误点名受管 plan 与处置办法(备份移出 + 重启)。拒绝
// 发生在任何登记写之前——provider_instances 零新增行;外来字节原样保留。
// plan 缺席的铸造分支与带标记读回分支由 TestManagerGerberaAssemblyRegistersInstance
// 钉死(零宿主落笔断言 + 同路径重装配)。
func TestManagerGerberaAssemblyRefusesUnmarkedPlan(t *testing.T) {
	dir := t.TempDir()
	db := openManagerTestDBForTest(t)
	_, coreClient := newFakeCoreChannelForTest(t)
	ctx := context.Background()
	planPath := filepath.Join(dir, gerberaStateDirName, "plan.json")
	const foreign = `{"friendly_name":"externally-edited"}`
	if err := os.MkdirAll(filepath.Dir(planPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	before := countProviderInstancesForTest(t, ctx, db, gerbera.ProviderKind)
	_, err := assembleGerberaFace(ctx, db, coreClient, dir)
	if err == nil {
		t.Fatal("assembly over an unmarked managed plan: err = nil, want the typed refusal")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unmarked managed plan err = %v, want typed RESOURCE_VERSION_CONFLICT (aligned with the baseline drift refusal)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, planPath) || !strings.Contains(msg, "back it up and move it out of the managed path") {
		t.Fatalf("refusal %q must name the managed plan and the remediation", msg)
	}
	if after := countProviderInstancesForTest(t, ctx, db, gerbera.ProviderKind); after != before {
		t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
	}
	raw, rerr := os.ReadFile(planPath)
	if rerr != nil || string(raw) != foreign {
		t.Fatalf("the refusal must leave the foreign bytes in place, got %q (%v)", raw, rerr)
	}
}

// TestManagerGerberaSurfaceUnknownUIDIsTypedNotFound:未知/别家 UID 在四个
// Surface 方法上都是 typed NOT_FOUND(错误码断言),且宿主零触碰。
func TestManagerGerberaSurfaceUnknownUIDIsTypedNotFound(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()
	unknown := "pin-unknown000000000000aa"

	if _, err := f.Observation(ctx, unknown); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("observation of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
	if _, err := f.ApplyPlan(ctx, unknown, gerberaPlanRequestForTest(""), "usr-admin123"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("apply of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
	if _, err := f.Deploy(ctx, unknown, "usr-admin123"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("deploy of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
	if _, err := f.Stop(ctx, unknown, "usr-admin123"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("stop of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
	// 别家 Provider 的登记同样按本面缺席(存在性单点在登记面,类别词核对
	// 在本面)。
	if _, _, err := instance.Register(ctx, f.db, instance.Spec{
		Provider: "smb", BackendIdentity: "smb-cfg-v2:foreign", Creation: instance.CreationExternal,
	}); err != nil {
		t.Fatal(err)
	}
	recs, err := instance.List(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	var foreign string
	for _, r := range recs {
		if r.Provider == "smb" {
			foreign = r.UID
		}
	}
	if foreign == "" {
		t.Fatal("foreign registration missing")
	}
	if _, err := f.Observation(ctx, foreign); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("observation of a foreign-provider uid: err = %v, want typed NOT_FOUND", err)
	}
}

// TestManagerGerberaPlanBaselineConflictTouchesNothing:错误
// ExpectedPlanDigest → typed RESOURCE_VERSION_CONFLICT,且宿主零触碰
// (plan.json 与 config.xml 都不在盘;先落一版再打错误基线时字节不变)。
func TestManagerGerberaPlanBaselineConflictTouchesNothing(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()

	// 首落盘之前的非空基线:文件缺席 = 客户端基线过期,typed 冲突。
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(strings.Repeat("a", 64)), "usr-admin123"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("first-landing with a stale baseline: err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if _, err := os.Stat(f.paths.PlanPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a refused submission must not create the plan, stat = %v", err)
	}

	// 首落盘成功,读回落盘 digest。
	first, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123")
	if err != nil {
		t.Fatalf("first landing apply: %v", err)
	}
	if first.State != string(gerbera.StateApplied) {
		t.Fatalf("first landing state = %q detail %q, want applied", first.State, first.Detail)
	}
	if first.PlanDigest == "" || !first.RestartPending {
		t.Fatalf("first landing receipt = %+v, want a read-back plan digest and restartPending=true", first)
	}
	before, err := os.ReadFile(f.paths.PlanPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeConfig, err := os.ReadFile(f.paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}

	// 带错误基线再提交:typed 冲突,宿主零触碰(双文件字节不变)。
	req := gerberaPlanRequestForTest(strings.Repeat("b", 64))
	req.FriendlyName = "Another Name"
	if _, err := f.ApplyPlan(ctx, f.uid, req, "usr-admin123"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale baseline: err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	after, err := os.ReadFile(f.paths.PlanPath)
	if err != nil {
		t.Fatal(err)
	}
	afterConfig, err := os.ReadFile(f.paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("the refused submission rewrote the plan:\nbefore %q\nafter  %q", before, after)
	}
	if string(afterConfig) != string(beforeConfig) {
		t.Fatalf("the refused submission rewrote the config")
	}

	// 正确基线再提交:成功并推进到新代际(改友好名让渲染产物确定变化;
	// 同输入重渲染恒同 digest,不推进代际是正确行为)。
	next := gerberaPlanRequestForTest(first.PlanDigest)
	next.FriendlyName = "Naslo Media 2"
	second, err := f.ApplyPlan(ctx, f.uid, next, "usr-admin123")
	if err != nil {
		t.Fatalf("apply on the current baseline: %v", err)
	}
	if second.State != string(gerbera.StateApplied) || second.PlanDigest == first.PlanDigest {
		t.Fatalf("second apply = %+v, want applied with a new plan digest", second)
	}
}

// TestManagerGerberaPlanContentViewSourcesFoldToHostPath:内容源以 folderUid
// 提交,装配折算成 资源行 Path ⊕ folder.Path 的宿主路径并落进 plan(挂载
// 恒 ro 是 Provider 的构造事实)。
func TestManagerGerberaPlanContentViewSourcesFoldToHostPath(t *testing.T) {
	f, core := assembleGerberaForTest(t)
	ctx := context.Background()
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	raw, err := os.ReadFile(f.paths.PlanPath)
	if err != nil {
		t.Fatal(err)
	}
	in, err := gerbera.PlanInputOf(string(raw))
	if err != nil {
		t.Fatalf("rebuild the persisted plan: %v", err)
	}
	if len(in.Sources) != 1 {
		t.Fatalf("sources = %+v, want one folded content source", in.Sources)
	}
	core.mu.Lock()
	rootPath := core.roots[0].Path
	core.mu.Unlock()
	want := filepath.Join(rootPath, "media")
	if in.Sources[0].HostPath != want || in.Sources[0].FolderUID != testFolderUID || in.Sources[0].Name != "media" {
		t.Fatalf("folded source = %+v, want folder %s at %s", in.Sources[0], testFolderUID, want)
	}

	// folder 在 Core 侧消失:折算 typed NOT_FOUND(逐字透传 Core 信封),
	// 宿主零触碰(提交带的是当前落盘基线,拒绝发生在渲染输入折算处)。
	core.dropFolder(testFolderUID)
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(gerbera.Digest(string(raw))), "usr-admin123"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("apply with a vanished core folder: err = %v, want the core channel's typed NOT_FOUND", err)
	}
}

// scriptedGerberaLifecycle 是容器生命周期的替身:命令类缺席的宿主形态
// (docker 不在 PATH)由 Provider 在 spawn 之前以 typed
// EXEC_CLASS_UNREGISTERED 拒绝——这里原样重放该结局,钉装配面「typed 拒绝
// 逐字透传、不发明成功」的姿势(真实缺席语义由 providers/gerbera 自己的
// 测试与命令类注册闸钉死;本机 docker 在场时无法在进程内注销类)。
type scriptedGerberaLifecycle struct {
	refuse error
}

func (l scriptedGerberaLifecycle) Deploy(context.Context, string, gerbera.ConfigInput, gerbera.Paths, string, int) (gerbera.DeployReceipt, error) {
	return gerbera.DeployReceipt{}, l.refuse
}

func (l scriptedGerberaLifecycle) Stop(context.Context, string) (gerbera.ContainerState, error) {
	return gerbera.ContainerState{}, l.refuse
}

func (l scriptedGerberaLifecycle) State(context.Context, string) (gerbera.ContainerState, error) {
	return gerbera.ContainerState{}, l.refuse
}

// TestManagerGerberaLifecycleTypedRefusalAndObservationStayReadable:工具
// 缺席时 Deploy/Stop 的 typed 拒绝原样上抛(EXEC_CLASS_UNREGISTERED),观察
// 面照常可读(plan 落盘后逐字段投影;容器/占用轴按「证据没赚到」呈现)。
func TestManagerGerberaLifecycleTypedRefusalAndObservationStayReadable(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()

	// plan 先落盘(观察与部署的前置)。
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	_, ssRegistered := executil.Lookup(gerbera.ClassSSTCP)
	// 生命周期类在测试世界恒在场(naslo-6tbiy:真 docker 宿主上是 init 的
	// 真注册,工具缺席宿主上由 toolpresence_test.go 的假工具补位)——注册
	// 表是进程级编译期表面(不能注销),typed 缺席拒绝用注入缝重放:装配
	// 面必须原样透传 Provider 的 EXEC_CLASS_UNREGISTERED 结局(生产闸的真
	// 实缺席语义由 providers/gerbera 自己的测试与命令类注册闸钉死)。原
	// 「dockerRegistered 才装替身」的条件分支在 docker 缺席宿主上会落到
	// 生产链,而引擎身份探测把缺席原因折进 RuntimeUnavailable 的文案
	// (%v 折叠,typed 码不上抛)——前提塌掉,钉测红。
	f.life = scriptedGerberaLifecycle{refuse: errs.E(executil.CodeClassUnregistered,
		"executil: no command class named \""+gerbera.ClassDeploy+"\"")}

	if _, err := f.Deploy(ctx, f.uid, "usr-admin123"); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("deploy without the docker class: err = %v, want typed EXEC_CLASS_UNREGISTERED", err)
	}
	if _, err := f.Stop(ctx, f.uid, "usr-admin123"); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("stop without the docker class: err = %v, want typed EXEC_CLASS_UNREGISTERED", err)
	}

	// 观察面不因生命周期工具缺席而拒绝服务。
	view, err := f.Observation(ctx, f.uid)
	if err != nil {
		t.Fatalf("observation must keep serving regardless of the lifecycle tooling: %v", err)
	}
	if !view.PlanPersisted || view.PlanDigest == "" || view.Plan == nil || view.RenderedConfig == nil {
		t.Fatalf("observation = %+v, want the persisted plan projected field by field", view)
	}
	if !ssRegistered && view.Occupancy != nil {
		t.Fatalf("the occupancy axis must stay absent when ss is unregistered, got %+v", view.Occupancy)
	}

	// 无 plan 的部署:typed SCHEMA_INVALID(「部署什么」必须先有确认基线)。
	fresh, _ := assembleGerberaForTest(t)
	if _, err := fresh.Deploy(ctx, fresh.uid, "usr-admin123"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("deploy before any plan: err = %v, want typed SCHEMA_INVALID", err)
	}
}

// TestManagerGerberaObservationBeforeAnyPlan:plan 未落盘 = planPersisted
// false + Detail,不发明观察(零轴投影)。
func TestManagerGerberaObservationBeforeAnyPlan(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	view, err := f.Observation(context.Background(), f.uid)
	if err != nil {
		t.Fatalf("observation before the first landing: %v", err)
	}
	if view.PlanPersisted || view.Detail == "" {
		t.Fatalf("observation = %+v, want planPersisted=false with a Detail (no invented evidence)", view)
	}
	if view.Plan != nil || view.Config != nil || view.RenderedPlan != nil || view.Container != nil || view.Face != nil {
		t.Fatalf("observation before the first landing must not project evidence axes: %+v", view)
	}
}

// TestManagerGerberaHandlerRoutesAndGates:导出的 handler 构造器把面接成
// api 服务的四条路由;会话门/角色门/严格解码是 api 服务的既有语义(装配
// 只投影)。这里钉装配层最关心的一条:未知 UID 的观察按本面 typed NOT_FOUND,
// 未授权主体在 plan/deploy/stop 上 403 且面零触达。
func TestManagerGerberaHandlerRoutesAndGates(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	resolver := &actorSessionResolver{token: []byte(testServiceToken)}
	h, err := newGerberaHandler(f, resolver, managerPrincipalAdmin("sharing"))
	if err != nil {
		t.Fatalf("newGerberaHandler: %v", err)
	}
	inner := http.NewServeMux()
	inner.Handle("/api/v1/sharing/gerbera", h)
	inner.Handle("/api/v1/sharing/gerbera/", h)
	gated := &serviceTokenGate{token: testServiceToken, resolver: resolver, next: inner}

	unknown := "pin-unknown000000000000aa"
	rec := doManager(t, gated, http.MethodGet,
		"/api/v1/sharing/gerbera/instances/"+unknown+"/observation", "", adminHeaders(), "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("observation of unknown uid: status %d body %s, want the typed 404 envelope", rec.Code, rec.Body.String())
	}
	planBody := mustJSON(gerberaPlanRequestForTest(""))
	for _, route := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/v1/sharing/gerbera/instances/" + f.uid + "/plan", planBody},
		{http.MethodPost, "/api/v1/sharing/gerbera/instances/" + f.uid + "/deploy", ""},
		{http.MethodPost, "/api/v1/sharing/gerbera/instances/" + f.uid + "/stop", ""},
	} {
		rec := doManager(t, gated, route.method, route.path, route.body, userHeaders(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s as USER: status %d body %s, want 403 before the surface", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
	// 非管理员请求零触达:plan 仍未落盘。
	if _, err := os.Stat(f.paths.PlanPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a forbidden request must not touch the managed plan, stat = %v", err)
	}
	// 会话缺席:401(门在),不是 404。
	rec = doManager(t, gated, http.MethodGet,
		"/api/v1/sharing/gerbera/instances/"+f.uid+"/observation", "", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("session-less observation: status %d body %s, want the gate's 401", rec.Code, rec.Body.String())
	}
}

// TestManagerGerberaHandlerConstruction:缺面/缺依赖在构造期 fail-closed
// (api 服务的构造期钉;装配不组装半条面)。
func TestManagerGerberaHandlerConstruction(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	resolver := &actorSessionResolver{token: []byte(testServiceToken)}
	if _, err := newGerberaHandler(nil, resolver, managerPrincipalAdmin("sharing")); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil face: err = %v, want typed INTERNAL", err)
	}
	if _, err := newGerberaHandler(f, nil, managerPrincipalAdmin("sharing")); err == nil {
		t.Fatal("a handler without the session resolver must be refused at construction")
	}
	if _, err := newGerberaHandler(f, resolver, nil); err == nil {
		t.Fatal("a handler without the plan authorizer must be refused at construction")
	}
}

// TestManagerGerberaPlanApplyAuditLands:成功的首落盘在独立事务里落一条
// sharing.gerbera.plan_apply 审计行(§12 白名单的键集必须逐字命中——键集
// 漂移只会在日志里留下一条写失败,所以这里直接读表)。restart_pending 恒
// true、config_state=applied、prior 记 none(首落盘是确定事实)。
func TestManagerGerberaPlanApplyAuditLands(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var actor, result, details string
	err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			"sharing.gerbera.plan_apply", f.uid).Scan(&actor, &result, &details)
	})
	if err != nil {
		t.Fatalf("the gerbera plan_apply audit row is missing (%v); a details-key drift would only log a write failure", err)
	}
	if actor != "usr-admin123" || result != "OK" {
		t.Fatalf("audit row = actor %q result %q, want usr-admin123/OK", actor, result)
	}
	for _, want := range []string{
		`"phase":"completed"`, `"config_state":"applied"`, `"restart_pending":"true"`,
		`"prior_plan_digest":"none"`, `"scopes":"SharedConfig"`, `"plan_digest":"`,
	} {
		if !strings.Contains(details, want) {
			t.Fatalf("audit details %s lacks %s", details, want)
		}
	}
	// actor 空 = 无主体不落账(内部调用)。
	before := auditRowCount(t, f, "sharing.gerbera.plan_apply")
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(gerbera.Digest(readFileForTest(t, f.paths.PlanPath))), ""); err != nil {
		t.Fatalf("actor-less apply: %v", err)
	}
	if after := auditRowCount(t, f, "sharing.gerbera.plan_apply"); after != before {
		t.Fatalf("an actor-less apply wrote %d audit rows, want none", after-before)
	}
}

// auditRowCount 是审计表的行计数(取证面断言用)。
func auditRowCount(t *testing.T, f *gerberaFace, action string) int {
	t.Helper()
	var n int
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT COUNT(*) FROM audit_events WHERE action = ?`, action).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit rows for %s: %v", action, err)
	}
	return n
}

// readFileForTest 读一个受管文件(测试夹具)。
func readFileForTest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

// TestManagerGerberaDurableBaselineAndCommonVersion:写后读回复核成立时,
// 双文件指纹落进 managed_config_baselines 且共同配置版本发布(纪元从 1
// 起);外部改动管理文件后,下一次提交按持久基线 typed 冲突拒绝(零覆盖)。
func TestManagerGerberaDurableBaselineAndCommonVersion(t *testing.T) {
	f, _ := assembleGerberaForTest(t)
	ctx := context.Background()
	first, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123")
	if err != nil {
		t.Fatalf("first landing: %v", err)
	}
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigGerbera, f.paths.PlanPath)
	if err != nil || !ok {
		t.Fatalf("durable confirmed baseline = (%q, %v, %v), want a saved fingerprint", baseline, ok, err)
	}
	want := gerberaManagedFingerprint(first.PlanDigest, first.ConfigDigest)
	if baseline != want {
		t.Fatalf("durable baseline = %q, want the plan⊕config fingerprint %q", baseline, want)
	}
	if _, had := f.coord.InstanceConfig(f.uid); !had {
		t.Fatal("the common config version was not published after a verified generation")
	}

	// 外部改动 config.xml(管理值不变也可):下一次提交按持久基线冲突拒绝,
	// 外部字节保留。
	cfg, err := os.ReadFile(f.paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.paths.ConfigPath, append(cfg, []byte("\n<!-- external -->\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	tampered, err := os.ReadFile(f.paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	req := gerberaPlanRequestForTest(first.PlanDigest)
	req.FriendlyName = "Naslo Media 3"
	if _, err := f.ApplyPlan(ctx, f.uid, req, "usr-admin123"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply over an externally edited config: err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	after, err := os.ReadFile(f.paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(tampered) {
		t.Fatal("the refusal must leave the external edit in place (no silent overwrite)")
	}
}

// TestManagerGerberaSourcesRefuseResourceWithoutHostPath:资源行不携带宿主
// 路径 = 渲染输入无法兑现挂载边界,typed SCHEMA_INVALID 且宿主零触碰。
func TestManagerGerberaSourcesRefuseResourceWithoutHostPath(t *testing.T) {
	f, core := assembleGerberaForTest(t)
	ctx := context.Background()
	core.mu.Lock()
	core.roots[0].Path = ""
	core.mu.Unlock()
	if _, err := f.ApplyPlan(ctx, f.uid, gerberaPlanRequestForTest(""), "usr-admin123"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("apply with an unresolvable host path: err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := os.Stat(f.paths.PlanPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the refused submission must not create the plan, stat = %v", err)
	}
}
