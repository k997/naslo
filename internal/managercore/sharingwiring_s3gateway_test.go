package managercore

// sharingwiring_s3gateway_test.go — S3 网关生产面装配的竖切钉测(naslo-
// ipkw7.3):面/Provider 管线全部复用,本文件钉 Manager 侧装配事实——
//   - 装配登记:provider_instances 出现恰一条 s3gateway 行(pin- 前缀 /
//     Confirmed / NASCreated,marker 指向受控 plan.json),受控目录形状
//     (gwroot/ + iam/)成立;
//   - 未知 UID:Surface 两方法 typed NOT_FOUND(错误码断言,不看文案);
//   - plan 基线缝:错误 ExpectedPlanDigest → typed RESOURCE_VERSION_CONFLICT
//     且宿主零触碰(plan.json 未创建/字节不变);
//   - 工具缺席:versitygw 不在 PATH 时类不注册,plan 的 serving 结算以
//     typed EXEC_CLASS_UNREGISTERED 出现在回执 Detail,落盘 plan 文件事实
//     仍成立,观察面照常可读。
//
// 落盘 plan 的夹具由渲染器本身产出(同一代际的字节,不经子进程):基线缝
// 与观察面钉的是「plan 在场」的装配事实,不需要真网关进程。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/s3gateway"
	"naslo/internal/sqlite"
)

// s3GatewayPlanRequestForTest 是一份形状合法的 plan 提交体(空 bucket 集是
// 合法声明:纯网关实例、零 binding)。
func s3GatewayPlanRequestForTest(expected string) api.S3GatewayPlanRequest {
	return api.S3GatewayPlanRequest{
		ExpectedPlanDigest: expected,
		RootAccessKey:      "ROOTKEY123",
		RootSecretKey:      "rootsecretvalue123",
		Endpoint:           api.S3GatewayEndpointSpec{Address: "127.0.0.1", Port: 47123},
		Region:             "us-east-1",
		Metadata:           string(s3gateway.MetadataNometa),
		TLS:                api.S3GatewayTLSSpec{},
	}
}

// assembleS3GatewayForTest 构造 S3 网关面竖切:真实 Manager 库 + fake Core
// 通道 + 临时数据目录。
func assembleS3GatewayForTest(t *testing.T) (*s3GatewayFace, *fakeCorePlane) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	core, coreClient := newFakeCoreChannelForTest(t)
	f, err := assembleS3GatewayFace(context.Background(), db, coreClient, dir)
	if err != nil {
		t.Fatalf("assembleS3GatewayFace: %v", err)
	}
	return f, core
}

// seedS3GatewayPlanForTest 用渲染器产出当前代际的 plan 字节并落盘(「plan
// 在场」的夹具;不经子进程,不证明任何运行中的网关)。
func seedS3GatewayPlanForTest(t *testing.T, f *s3GatewayFace, req api.S3GatewayPlanRequest) string {
	t.Helper()
	in, _, err := f.renderInput(req)
	if err != nil {
		t.Fatalf("render the fixture plan input: %v", err)
	}
	art, err := s3gateway.Render(in)
	if err != nil {
		t.Fatalf("render the fixture plan: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(f.planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.planPath, []byte(art.Body), 0o640); err != nil {
		t.Fatal(err)
	}
	return art.Digest
}

// TestManagerS3GatewayAssemblyRegistersInstance:装配落恰一条 s3gateway 登记
// (Confirmed/NASCreated,pin- 前缀,marker 指向受控 plan.json),受控目录
// 形状成立(gwroot/ 与 iam/),plan 未落盘(零宿主落笔)。
func TestManagerS3GatewayAssemblyRegistersInstance(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	ctx := context.Background()
	recs, err := instance.List(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == s3gateway.ProviderKind {
			if rec != nil {
				t.Fatalf("the s3gateway assembly must register exactly one instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no s3gateway registration landed at assembly")
	}
	if !strings.HasPrefix(rec.UID, "pin-") || len(rec.UID) != 26 {
		t.Fatalf("registered uid = %q, want the registry-minted pin-* shape", rec.UID)
	}
	if rec.UID != f.uid || rec.IdentityState != instance.StateConfirmed ||
		rec.Creation != instance.CreationNASCreated || rec.CreationMarker != f.planPath {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated pinned to the managed plan", rec)
	}
	// 受控目录形状:根 0700,gwroot/ 与 iam/ 在场;plan 未落盘。
	fi, err := os.Stat(f.dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("controlled state dir = %+v (%v), want a 0700 directory", fi, err)
	}
	for _, sub := range []string{f.root, f.iam} {
		if fi, err := os.Stat(sub); err != nil || !fi.IsDir() {
			t.Fatalf("controlled subdirectory %s missing (%v)", sub, err)
		}
	}
	if _, err := os.Stat(f.planPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the serving plan must not exist before the first apply, stat = %v", err)
	}
	// 命令类注册前置条件:versitygw 在场时类必须已注册(init 期注册早于
	// Seal);缺席时类不注册是诚实缺席。
	if _, ok := executil.Lookup(s3gateway.ClassGatewayStart); ok {
		if _, ok := executil.Lookup(s3gateway.ClassVersion); !ok {
			t.Fatal("the versitygw classes must be registered together when the binary resolves")
		}
	}
}

// TestManagerS3GatewayAssemblyRefusesUnmarkedPlan(naslo-vhgcy 同批):受管
// plan.json 在场但不携带 NAS managed header(外来替换/宿主编辑的形态)=
// 装配 typed 拒绝,错误点名受管 plan 与处置办法(备份移出 + 重启)。拒绝
// 发生在任何登记写之前——provider_instances 零新增行;外来字节原样保留。
// plan 缺席的铸造分支与带标记读回分支由 TestManagerS3GatewayAssemblyRegistersInstance
// 钉死(零宿主落笔断言)。
func TestManagerS3GatewayAssemblyRefusesUnmarkedPlan(t *testing.T) {
	dir := t.TempDir()
	db := openManagerTestDBForTest(t)
	_, coreClient := newFakeCoreChannelForTest(t)
	ctx := context.Background()
	planPath := filepath.Join(dir, s3GatewayStateDirName, "plan.json")
	const foreign = `{"buckets":{"externally-edited":{}}}`
	if err := os.MkdirAll(filepath.Dir(planPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	before := countProviderInstancesForTest(t, ctx, db, s3gateway.ProviderKind)
	_, err := assembleS3GatewayFace(ctx, db, coreClient, dir)
	if err == nil {
		t.Fatal("assembly over an unmarked managed plan: err = nil, want the typed refusal")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unmarked managed plan err = %v, want typed RESOURCE_VERSION_CONFLICT (aligned with the baseline drift refusal)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, planPath) || !strings.Contains(msg, "back it up and move it out of the managed path") {
		t.Fatalf("refusal %q must name the managed plan and the remediation", msg)
	}
	if after := countProviderInstancesForTest(t, ctx, db, s3gateway.ProviderKind); after != before {
		t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
	}
	raw, rerr := os.ReadFile(planPath)
	if rerr != nil || string(raw) != foreign {
		t.Fatalf("the refusal must leave the foreign bytes in place, got %q (%v)", raw, rerr)
	}
}

// TestManagerS3GatewaySurfaceUnknownUIDIsTypedNotFound:未知/别家 UID 在两个
// Surface 方法上都是 typed NOT_FOUND(错误码断言)。
func TestManagerS3GatewaySurfaceUnknownUIDIsTypedNotFound(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	ctx := context.Background()
	unknown := "pin-unknown000000000000aa"
	if _, err := f.Observation(ctx, unknown); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("observation of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
	if _, err := f.ApplyPlan(ctx, unknown, s3GatewayPlanRequestForTest(""), "usr-admin123"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("apply of unknown uid: err = %v, want typed NOT_FOUND", err)
	}
}

// TestManagerS3GatewayPlanBaselineConflictTouchesNothing:错误
// ExpectedPlanDigest → typed RESOURCE_VERSION_CONFLICT,宿主零触碰(plan.json
// 未创建;plan 在场时字节不变)。
func TestManagerS3GatewayPlanBaselineConflictTouchesNothing(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	ctx := context.Background()

	// 首落盘之前的非空基线:文件缺席 = 客户端基线过期,typed 冲突。
	if _, err := f.ApplyPlan(ctx, f.uid, s3GatewayPlanRequestForTest(strings.Repeat("a", 64)), "usr-admin123"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("first-landing with a stale baseline: err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if _, err := os.Stat(f.planPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a refused submission must not create the plan, stat = %v", err)
	}

	// plan 在场(夹具):带错误基线提交 → typed 冲突,落盘字节不变。
	landed := seedS3GatewayPlanForTest(t, f, s3GatewayPlanRequestForTest(""))
	before, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApplyPlan(ctx, f.uid, s3GatewayPlanRequestForTest(strings.Repeat("b", 64)), "usr-admin123"); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale baseline against a persisted plan: err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	after, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("the refused submission rewrote the plan:\nbefore %q\nafter  %q", before, after)
	}
	if got := s3gateway.DigestOfBody(string(after)); got != landed {
		t.Fatalf("persisted plan digest = %s, want the fixture generation %s", got, landed)
	}
}

// TestManagerS3GatewayPlanOnlyToolAbsenceHonest:versitygw 不在 PATH 时,plan
// 提交仍落盘(文件面事实),serving 结算以 typed EXEC_CLASS_UNREGISTERED
// 出现在回执 Detail,观察面照常可读。工具在场时本测试 skip(真网关进程
// 不归单测;竖切在 providers/s3gateway/vertical_docker_test.go)。
func TestManagerS3GatewayPlanOnlyToolAbsenceHonest(t *testing.T) {
	if _, ok := executil.Lookup(s3gateway.ClassGatewayStart); ok {
		t.Skip("versitygw is registered on this host: the real gateway process belongs to the provider's vertical test")
	}
	f, _ := assembleS3GatewayForTest(t)
	ctx := context.Background()

	view, err := f.ApplyPlan(ctx, f.uid, s3GatewayPlanRequestForTest(""), "usr-admin123")
	if err != nil {
		t.Fatalf("apply with the versitygw class absent must return the receipt (file facts stand), got err %v", err)
	}
	if view.State != string(s3gateway.StateProvablyDead) && view.State != string(s3gateway.StateUnknown) {
		t.Fatalf("apply state = %q, want the typed failure vocabulary (provably-dead/unknown)", view.State)
	}
	if !strings.Contains(view.Detail, string(executil.CodeClassUnregistered)) {
		t.Fatalf("apply detail = %q, want the typed %s cause (the absent tool is named, not swallowed)",
			view.Detail, executil.CodeClassUnregistered)
	}
	// 启动腿在 spawn 之前就失败:回执没有基址(没有代际可指认),但
	// load_known 为真——「未装载」是确证事实,不是未知。
	if !view.LoadKnown {
		t.Fatalf("apply receipt = %+v, want load_known=true (the load outcome is a decided fact)", view)
	}
	// 文件面事实:plan 已落盘且 digest 可读回(调用方的下一基线)。
	raw, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatalf("the plan must land even when the gateway child cannot start: %v", err)
	}
	if view.PlanDigest == "" || view.PlanDigest != s3gateway.DigestOfBody(string(raw)) {
		t.Fatalf("plan digest = %q, want the read-back digest of the persisted plan", view.PlanDigest)
	}

	// 观察面照常可读:plan 在场、三链证据如实。L1 在本进程没有 NAS 管理的
	// 网关代际时确证 Unreachable;L3 的比对对象是「已装载代际的 plan 体」,
	// 本进程从未启动过网关 = 证据没赚到,如实 Unknown(不拿落盘 plan 冒充
	// 已装载的代际)。
	obs, err := f.Observation(ctx, f.uid)
	if err != nil {
		t.Fatalf("observation must keep serving when versitygw is absent: %v", err)
	}
	if !obs.PlanPersisted || obs.PlanDigest != view.PlanDigest || obs.Evidence == nil {
		t.Fatalf("observation = %+v, want the persisted plan with its three-chain evidence", obs)
	}
	if obs.Evidence.Plan == nil || obs.Evidence.Plan.Outcome != string(s3gateway.PlanUnknown) {
		t.Fatalf("L3 evidence = %+v, want Unknown (no gateway generation is loaded in this process)", obs.Evidence.Plan)
	}
	if obs.Evidence.Reachability == nil || obs.Evidence.Reachability.Outcome != string(s3gateway.Unreachable) {
		t.Fatalf("L1 evidence = %+v, want Unreachable (no NAS-managed child runs in this process)", obs.Evidence.Reachability)
	}
	if obs.Evidence.Face == nil || obs.Evidence.Face.Outcome != string(s3gateway.FaceNotServed) {
		t.Fatalf("L2 evidence = %+v, want NotServed (a third-party listener is never attributed)", obs.Evidence.Face)
	}
}

// TestManagerS3GatewayObservationBeforeAnyPlan:plan 未落盘 = planPersisted
// false + Detail,不发明观察。
func TestManagerS3GatewayObservationBeforeAnyPlan(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	view, err := f.Observation(context.Background(), f.uid)
	if err != nil {
		t.Fatalf("observation before the first landing: %v", err)
	}
	if view.PlanPersisted || view.Detail == "" || view.Evidence != nil {
		t.Fatalf("observation = %+v, want planPersisted=false with a Detail and no evidence", view)
	}
}

// TestManagerS3GatewayHandlerConstruction:面 + 会话门 + 角色门组成 handler;
// 缺任一依赖在构造期 fail-closed(api 服务的构造期钉)。
func TestManagerS3GatewayHandlerConstruction(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	resolver := &actorSessionResolver{token: []byte(testServiceToken)}
	if _, err := newS3GatewayHandler(f, resolver, managerPrincipalAdmin("sharing")); err != nil {
		t.Fatalf("newS3GatewayHandler: %v", err)
	}
	if _, err := newS3GatewayHandler(nil, resolver, managerPrincipalAdmin("sharing")); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil face: err = %v, want typed INTERNAL", err)
	}
	if _, err := newS3GatewayHandler(f, resolver, nil); err == nil {
		t.Fatal("a handler without the plan authorizer must be refused at construction")
	}
}

// TestManagerS3GatewayPlanApplyAuditLands:plan 提交在独立事务里落一条
// sharing.s3gateway.plan_apply 审计行(§12 键集逐字命中——键集漂移只会在
// 日志里留下写失败)。四个状态轴各自独立:config_state 来自写后真实读回,
// generation_state/serving_state 是回执与三链观察的词。
func TestManagerS3GatewayPlanApplyAuditLands(t *testing.T) {
	f, _ := assembleS3GatewayForTest(t)
	ctx := context.Background()
	view, err := f.ApplyPlan(ctx, f.uid, s3GatewayPlanRequestForTest(""), "usr-admin123")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var actor, result, details string
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			"sharing.s3gateway.plan_apply", f.uid).Scan(&actor, &result, &details)
	}); err != nil {
		t.Fatalf("the s3gateway plan_apply audit row is missing (%v)", err)
	}
	if actor != "usr-admin123" {
		t.Fatalf("audit actor = %q, want usr-admin123", actor)
	}
	if result != "OK" && result != "FAILED" && result != "UNCERTAIN" {
		t.Fatalf("audit result = %q, outside the audit result vocabulary", result)
	}
	// 工具缺席 + 落盘成功 = provably-dead → FAILED;工具在场则可能是 OK/
	// UNCERTAIN。两条都要求键集与事实轴成立。
	for _, want := range []string{
		`"phase":"completed"`, `"config_state":"applied"`, `"prior_plan_digest":"none"`,
		`"scopes":"SharedConfig,Process"`, `"generation_state":"`, `"serving_state":"`,
		`"load_known":"true"`, `"plan_digest":"`,
	} {
		if !strings.Contains(details, want) {
			t.Fatalf("audit details %s lacks %s", details, want)
		}
	}
	if result != "OK" && !strings.Contains(details, `"reason":"`) {
		t.Fatalf("non-OK audit row %s carries no typed reason", details)
	}
	if view.PlanDigest == "" {
		t.Fatal("the receipt must carry the read-back plan digest")
	}
}
