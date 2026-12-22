package native

// initsys_test.go — native 消费面按 init 分派的钉测（naslo-7e95）：
//
//   - OpenRC/runit 宿主：观察/登记门/结算走 helper svc 动作族（假 Caller
//     回放实机 wire 形状——svc-vertical 竖切 nas-openrc/nas-runit 实采
//     JSON 同源），executil 观察缝零触碰；
//   - systemd 宿主：既有 executil 路径零漂移（helper 的 status/list 不被
//     systemd 路径消费）；
//   - InitUnknown：诚实缺席（登记门 DEPENDENCY_BLOCKED、观察 Known=false、
//     helper 零副作用决策逐字透传）；
//   - 三 init 结算词表逐词钉定（三态：Succeeded/Failed/Unknown）；
//   - 记录词形 = 跨 init 并集（init 检测漂移不使既有记录不可读——撤权
//     清理路径永不被词形漂移堵死），init 严格词形在各执行门前独立收口。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// fakeSvcCaller 是 helper svc 动作族的替身：按动作名+服务名回放 canned
// wire 结局，并记录呼叫序（分派钉测的观察点）。实机 wire 形状（naslo-50r
// nas-openrc/nas-runit 竖切实采，svc-vertical 同源）：
//
//	status OK  {"unit":"naslo-pin","word":"started","known":true}
//	list   OK  {"units":[{"name":"naslo-pin","word":"stopped","runlevel":"default"},…]}
//	runit list {"units":[{"name":"naslo-pin"}]}（目录枚举无状语义，如实省略）
type fakeSvcCaller struct {
	calls     []string
	status    map[string]helper.SvcStatusResult
	statusErr map[string]error
	list      helper.SvcUnitListResult
	listErr   error
	writeErr  map[string]error // 键 = "action unit"
}

func (f *fakeSvcCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	switch p := payload.(type) {
	case helper.UnitPayload:
		f.calls = append(f.calls, action+" "+p.Unit)
		switch action {
		case helper.ActionSvcUnitStatus:
			if err, ok := f.statusErr[p.Unit]; ok {
				return nil, err
			}
			return json.Marshal(f.status[p.Unit])
		default:
			if err, ok := f.writeErr[action+" "+p.Unit]; ok {
				return nil, err
			}
			return json.RawMessage("{}"), nil
		}
	case helper.ListPayload:
		f.calls = append(f.calls, action)
		if f.listErr != nil {
			return nil, f.listErr
		}
		return json.Marshal(f.list)
	default:
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("unexpected payload shape %T", payload))
	}
}

// invocationFailed 回放 helper 对观察到失败终态的 wire 决策（不存在服务
// 的 status 读回 = exit 1 的实机形状）。
func invocationFailed(msg string) error {
	return errs.E(helper.CodeInvocationFailed, msg, "reason", helper.DecisionInvocationFailed)
}

// openrcList 是 rc-status --all 的实机形状回放（svc-vertical 腿1 同源；
// 升序确定性序）。
func openrcList() helper.SvcUnitListResult {
	return helper.SvcUnitListResult{Units: []helper.SvcUnitListEntry{
		{Name: "naslo-pin", Word: "stopped", Runlevel: "default"},
		{Name: "sshd", Word: "started", Runlevel: "default"},
	}}
}

// runitList 是 runit 服务目录枚举的实机形状回放（无状语义，只有名字）。
func runitList() helper.SvcUnitListResult {
	return helper.SvcUnitListResult{Units: []helper.SvcUnitListEntry{
		{Name: "naslo-pin"},
		{Name: "sshd"},
	}}
}

type initFixture struct {
	ctl    *Control
	db     *sqlite.DB
	caller *fakeSvcCaller
	// runTouched 在 executil 观察缝被触碰时置位——非 systemd 路径必须恒否。
	runTouched *bool
}

func newInitFixture(t *testing.T, kind helper.InitKind) *initFixture {
	t.Helper()
	db := openInitDB(t)
	touched := new(bool)
	f := &initFixture{
		db:         db,
		caller:     &fakeSvcCaller{status: map[string]helper.SvcStatusResult{}, statusErr: map[string]error{}, writeErr: map[string]error{}},
		runTouched: touched,
	}
	f.ctl = NewControl(Config{
		DB:         db,
		RecordsDir: t.TempDir(),
		Helper:     f.caller,
		Init:       kind,
		Run: func(context.Context, string, []string, []string) (executil.Result, error) {
			*touched = true
			return executil.Result{}, errors.New("the executil observation seam must not be touched on this init")
		},
	})
	return f
}

func openInitDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "init-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// registerSvc 走一次干净登记（服务在宿主服务列表在场）。
func (f *initFixture) registerSvc(t *testing.T, svc string) Record {
	t.Helper()
	rec, err := f.ctl.Register(context.Background(), auditTestCaller, svc, "")
	if err != nil {
		t.Fatalf("register %s: %v", svc, err)
	}
	return rec
}

// ---- OpenRC 分派 -------------------------------------------------------

func TestOpenRCRegisterGateDispatchesToHelper(t *testing.T) {
	f := newInitFixture(t, helper.InitOpenRC)
	f.caller.list = openrcList()
	ctx := context.Background()

	rec := f.registerSvc(t, "naslo-pin")
	if rec.Unit != "naslo-pin" {
		t.Fatalf("record unit = %q, want the bare host service name", rec.Unit)
	}
	if *f.runTouched {
		t.Fatal("the openrc register gate touched the executil systemctl seam")
	}
	if len(f.caller.calls) != 2 ||
		f.caller.calls[0] != "svc.unit.status naslo-pin" ||
		f.caller.calls[1] != helper.ActionSvcUnitList {
		t.Fatalf("register gate calls = %v, want [svc.unit.status naslo-pin svc.unit.list]", f.caller.calls)
	}
	// 登记行同落（External 归属）。
	if _, err := instance.Resolve(ctx, f.db, rec.UID); err != nil {
		t.Fatalf("instance row missing after register: %v", err)
	}

	// 不在宿主服务列表 → NOT_FOUND（存在性观察的如实缺席）。
	f.caller.list = helper.SvcUnitListResult{Units: []helper.SvcUnitListEntry{
		{Name: "sshd", Word: "started", Runlevel: "default"},
	}}
	if _, err := f.ctl.Register(ctx, auditTestCaller, "gone-svc", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent-service register err = %v, want NOT_FOUND", err)
	}
	// 列表通道失败 → 无法验证 → DEPENDENCY_BLOCKED（诚实降级，绝不凭申报登记）。
	f.caller.listErr = invocationFailed("rc-status: exit 1")
	if _, err := f.ctl.Register(ctx, auditTestCaller, "gone-svc", ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unobservable list register err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 词形门：裸名敌意输入在 spawn 前 422，零 helper 触碰。
	before := len(f.caller.calls)
	if _, err := f.ctl.Register(ctx, auditTestCaller, "bad/name", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("word-gate err = %v, want SCHEMA_INVALID", err)
	}
	if len(f.caller.calls) != before {
		t.Fatal("a word-gate refusal must not touch the helper")
	}
}

func TestOpenRCNilHelperRegisterBlocked(t *testing.T) {
	db := openInitDB(t)
	touched := new(bool)
	ctl := NewControl(Config{
		DB:         db,
		RecordsDir: t.TempDir(),
		Helper:     nil,
		Init:       helper.InitOpenRC,
		Run: func(context.Context, string, []string, []string) (executil.Result, error) {
			*touched = true
			return executil.Result{}, errors.New("unreachable")
		},
	})
	if _, err := ctl.Register(context.Background(), auditTestCaller, "naslo-pin", ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nil-helper openrc register err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if *touched {
		t.Fatal("nil-helper openrc register touched the executil seam")
	}
}

func TestOpenRCStartStopSettlement(t *testing.T) {
	f := newInitFixture(t, helper.InitOpenRC)
	f.caller.list = openrcList()
	ctx := context.Background()
	rec := f.registerSvc(t, "naslo-pin")
	f.caller.calls = nil // 登记门自己的两轴呼叫已钉在分派测试里，此后逐腿清点
	status := func(word string, known bool) {
		f.caller.status["naslo-pin"] = helper.SvcStatusResult{Unit: "naslo-pin", Word: word, Known: known}
	}
	expectCalls := func(t *testing.T, want ...string) {
		t.Helper()
		if len(f.caller.calls) != len(want) {
			t.Fatalf("calls = %v, want %v", f.caller.calls, want)
		}
		for i := range want {
			if f.caller.calls[i] != want[i] {
				t.Fatalf("calls = %v, want %v", f.caller.calls, want)
			}
		}
		f.caller.calls = nil
	}

	// start：结算词 started（Known）→ Succeeded；呼叫序 = 写动词 + status
	// 读回（结算走同一 helper 通道，list 不参与）。
	status("started", true)
	rc, err := f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "started" || !rc.ActiveKnown {
		t.Fatalf("start receipt = %+v (%v), want Succeeded/started", rc, err)
	}
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")

	// stop：结算词 stopped → Succeeded（幂等收敛）。
	status("stopped", true)
	rc, err = f.ctl.Stop(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "stopped" {
		t.Fatalf("stop receipt = %+v (%v), want Succeeded/stopped", rc, err)
	}
	expectCalls(t, "svc.unit.stop naslo-pin", "svc.unit.status naslo-pin")

	// start 后 crashed（观察到的确定性失败终态）→ Failed。
	status("crashed", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("crashed start receipt = %+v (%v), want Failed", rc, err)
	}
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")

	// start 后 starting（job 未收敛）→ Unknown。
	status("starting", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("starting start receipt = %+v (%v), want Unknown", rc, err)
	}
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")

	// start 腿报了失败 + 结算词 stopped（相悖终态，确定性）→ Failed。
	f.caller.writeErr["svc.unit.start naslo-pin"] = invocationFailed("rc-service naslo-pin start: exit 1")
	status("stopped", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("contrary start receipt = %+v (%v), want Failed", rc, err)
	}
	delete(f.caller.writeErr, "svc.unit.start naslo-pin")
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")

	// 结算通道失联 → Unknown（结果不明，先观察，绝不盲重试）。
	status("started", true)
	f.caller.statusErr["naslo-pin"] = errors.New("dial: connection refused")
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown || rc.ActiveKnown {
		t.Fatalf("dead-settlement start receipt = %+v (%v), want Unknown", rc, err)
	}
	f.caller.statusErr = map[string]error{}
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")

	// start 腿干净 + inactive（openrc 的运行完成态，oneshot 同形）→
	// Succeeded 带词；腿不干净 → Unknown（job 没跑与跑了又完不可分辨）。
	status("inactive", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded {
		t.Fatalf("oneshot start receipt = %+v (%v), want Succeeded/inactive", rc, err)
	}
	expectCalls(t, "svc.unit.start naslo-pin", "svc.unit.status naslo-pin")
	f.caller.writeErr["svc.unit.start naslo-pin"] = invocationFailed("rc-service naslo-pin start: exit 1")
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("dirty oneshot start receipt = %+v (%v), want Unknown", rc, err)
	}
	delete(f.caller.writeErr, "svc.unit.start naslo-pin")

	// 状态观察：两轴走 helper——active=状态词，enabled=runlevel 在场事实。
	status("started", true)
	_, obs, err := f.ctl.State(ctx, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Active.Word != "started" || !obs.Active.Known {
		t.Fatalf("state active = %+v, want started/known", obs.Active)
	}
	if obs.Enabled.Word != "default" || !obs.Enabled.Known {
		t.Fatalf("state enabled = %+v, want default/known (runlevel membership fact)", obs.Enabled)
	}
	if *f.runTouched {
		t.Fatal("the openrc state face touched the executil systemctl seam")
	}
}

// ---- runit 分派 --------------------------------------------------------

func TestRunitDispatchAndSettlement(t *testing.T) {
	f := newInitFixture(t, helper.InitRunit)
	f.caller.list = runitList()
	ctx := context.Background()
	rec := f.registerSvc(t, "naslo-pin")
	f.caller.calls = nil
	status := func(word string, known bool) {
		f.caller.status["naslo-pin"] = helper.SvcStatusResult{Unit: "naslo-pin", Word: word, Known: known}
	}

	// 状态观察：active=sv 状态词；enabled=软链在场事实（"linked"——与
	// systemctl 的 unit-file linked 同词表成员：软链使能语义同形）。
	status("run", true)
	_, obs, err := f.ctl.State(ctx, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Active.Word != "run" || !obs.Active.Known {
		t.Fatalf("runit state active = %+v, want run/known", obs.Active)
	}
	if obs.Enabled.Word != "linked" || !obs.Enabled.Known {
		t.Fatalf("runit state enabled = %+v, want linked/known", obs.Enabled)
	}
	f.caller.calls = nil

	// start → run → Succeeded；stop → down → Succeeded。
	rc, err := f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "run" {
		t.Fatalf("runit start receipt = %+v (%v), want Succeeded/run", rc, err)
	}
	if len(f.caller.calls) != 2 || f.caller.calls[1] != "svc.unit.status naslo-pin" {
		t.Fatalf("runit start calls = %v, want [svc.unit.start naslo-pin svc.unit.status naslo-pin]", f.caller.calls)
	}
	f.caller.calls = nil
	status("down", true)
	rc, err = f.ctl.Stop(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "down" {
		t.Fatalf("runit stop receipt = %+v (%v), want Succeeded/down", rc, err)
	}
	f.caller.calls = nil

	// start 后 down（sv start 的 exit 0 只在 up 时给出；相悖终态）→ Failed。
	status("down", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("runit contrary start receipt = %+v (%v), want Failed", rc, err)
	}
	// finish（finish 脚本在跑，瞬态）→ Unknown。
	status("finish", true)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("runit finish start receipt = %+v (%v), want Unknown", rc, err)
	}
	// stop 后 run → Failed（相悖终态）。
	status("run", true)
	rc, err = f.ctl.Stop(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("runit contrary stop receipt = %+v (%v), want Failed", rc, err)
	}
	// 词表外词（helper 已判 Known=false）→ Unknown，绝不折算。
	status("bogus", false)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown || rc.ActiveWord != "bogus" {
		t.Fatalf("runit out-of-vocab receipt = %+v (%v), want Unknown/bogus", rc, err)
	}
	if *f.runTouched {
		t.Fatal("the runit face touched the executil systemctl seam")
	}
}

// ---- systemd 零漂移 ----------------------------------------------------

func TestSystemdFaceZeroDrift(t *testing.T) {
	// systemd 分派：观察走 executil 缝（canned systemctl），helper 的
	// status/list 不被消费；启停 helper 腿只有写动词。
	db := openInitDB(t)
	caller := &fakeSvcCaller{status: map[string]helper.SvcStatusResult{}, statusErr: map[string]error{}, writeErr: map[string]error{}}
	run := cannedRun{}
	run[ClassIsEnabled+" naslo-pin.service"] = executil.Result{Stdout: []byte("enabled\n"), ExitCode: 0}
	ctl := NewControl(Config{
		DB:         db,
		RecordsDir: t.TempDir(),
		Helper:     caller,
		Init:       helper.InitSystemd,
		Run:        run.run,
	})
	ctx := context.Background()
	rec, err := ctl.Register(ctx, auditTestCaller, "naslo-pin.service", "")
	if err != nil {
		t.Fatalf("systemd register: %v", err)
	}
	if len(caller.calls) != 0 {
		t.Fatalf("systemd register consumed the helper face: %v", caller.calls)
	}
	run[ClassIsActive+" naslo-pin.service"] = executil.Result{Stdout: []byte("active\n"), ExitCode: 0}
	rc, err := ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "active" {
		t.Fatalf("systemd start receipt = %+v (%v), want Succeeded/active", rc, err)
	}
	run[ClassIsActive+" naslo-pin.service"] = executil.Result{Stdout: []byte("inactive\n"), ExitCode: 3}
	if _, err := ctl.Stop(ctx, rec.UID); err != nil {
		t.Fatal(err)
	}
	want := []string{"svc.unit.start naslo-pin.service", "svc.unit.stop naslo-pin.service"}
	if len(caller.calls) != 2 || caller.calls[0] != want[0] || caller.calls[1] != want[1] {
		t.Fatalf("systemd helper calls = %v, want exactly %v (no status/list on the systemd path)", caller.calls, want)
	}
}

// ---- InitUnknown：诚实缺席 ---------------------------------------------

func TestInitUnknownHonestAbsence(t *testing.T) {
	f := newInitFixture(t, helper.InitUnknown)
	ctx := context.Background()

	// 探测不出 init：登记门诚实缺席（DEPENDENCY_BLOCKED），不是词形 422
	// 也不是凭申报登记——拒绝原因是「无法验证」，逐字如实。
	if _, err := f.ctl.Register(ctx, auditTestCaller, "naslo-pin", ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unknown-init register err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if _, err := f.ctl.Register(ctx, auditTestCaller, "bad/name", ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unknown-init register (bad name) err = %v, want DEPENDENCY_BLOCKED (the refusal reason is the undetectable init, not the name)", err)
	}

	// helper 零副作用决策（unknown-action = 宿主 helper 整族未注册）逐字
	// 透传，结算腿不跑。登记记录手工落（登记门在 InitUnknown 下诚实缺席，
	// 这正是被钉的行为；此处的登记行只为给启停闸一个在手身份）。
	db := f.db
	dir := t.TempDir()
	rec := NewRecord("pin-"+strings.Repeat("U", 22), "any-svc", "", time.Now())
	if err := SaveRecord(dir, rec); err != nil {
		t.Fatalf("seed record: %v", err)
	}
	fp, err := InstanceFingerprint(rec.Unit, rec.Binary, rec.UID)
	if err != nil {
		t.Fatalf("seed fingerprint: %v", err)
	}
	if _, _, err := instance.Register(ctx, db, instance.Spec{
		UID:             rec.UID,
		Provider:        ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationExternal,
	}); err != nil {
		t.Fatalf("seed instance row: %v", err)
	}
	ctl := NewControl(Config{DB: db, RecordsDir: dir, Helper: f.caller, Init: helper.InitUnknown,
		Run: func(context.Context, string, []string, []string) (executil.Result, error) {
			return executil.Result{}, errors.New("unreachable")
		}})
	f.caller.writeErr["svc.unit.start any-svc"] = errs.E(helper.CodeActionUnknown,
		"action \"svc.unit.start\" is not registered on this helper", "reason", helper.DecisionActionUnknown)
	if _, err := ctl.Start(ctx, rec.UID); !errs.Is(err, helper.CodeActionUnknown) {
		t.Fatalf("unknown-init start err = %v, want verbatim ACTION_UNKNOWN", err)
	}
}

// ---- 结算词表（逐词三态钉定） ------------------------------------------

func TestSettleTables(t *testing.T) {
	fact := func(word string) Observation {
		return Observation{Active: WordFact{Word: word, Known: true}}
	}
	for _, tc := range []struct {
		kind  helper.InitKind
		verb  string
		word  string
		want  ControlState
		dirty bool // helper 腿不干净（INVOCATION_FAILED）
	}{
		// OpenRC（rc-service 实机词表，naslo-50r nas-openrc 钉）。
		{helper.InitOpenRC, "start", "started", ControlSucceeded, false},
		{helper.InitOpenRC, "start", "started", ControlSucceeded, true}, // 幂等收敛：目标态在案
		{helper.InitOpenRC, "start", "crashed", ControlFailed, false},
		{helper.InitOpenRC, "start", "stopped", ControlFailed, false},
		{helper.InitOpenRC, "start", "starting", ControlUnknown, false},
		{helper.InitOpenRC, "start", "stopping", ControlUnknown, false},
		{helper.InitOpenRC, "start", "inactive", ControlSucceeded, false}, // 运行完成态（oneshot 同形）
		{helper.InitOpenRC, "start", "inactive", ControlUnknown, true},    // 腿不干净：不可分辨
		{helper.InitOpenRC, "stop", "stopped", ControlSucceeded, false},
		{helper.InitOpenRC, "stop", "inactive", ControlSucceeded, false},
		{helper.InitOpenRC, "stop", "crashed", ControlSucceeded, false}, // 已离开 active
		{helper.InitOpenRC, "stop", "started", ControlFailed, false},
		{helper.InitOpenRC, "stop", "starting", ControlFailed, false},
		{helper.InitOpenRC, "stop", "stopping", ControlUnknown, false},
		// runit（sv 实机词表，naslo-50r nas-runit 钉）。
		{helper.InitRunit, "start", "run", ControlSucceeded, false},
		{helper.InitRunit, "start", "run", ControlSucceeded, true},
		{helper.InitRunit, "start", "down", ControlFailed, false},
		{helper.InitRunit, "start", "finish", ControlUnknown, false},
		{helper.InitRunit, "stop", "down", ControlSucceeded, false},
		{helper.InitRunit, "stop", "run", ControlFailed, false},
		{helper.InitRunit, "stop", "finish", ControlUnknown, false},
	} {
		var jobErr error
		if tc.dirty {
			jobErr = invocationFailed("leg failed")
		}
		rc := settleByInit(tc.kind, tc.verb, "pin-"+strings.Repeat("S", 22), "svc-x", jobErr, fact(tc.word), WordFact{})
		if rc.State != tc.want {
			t.Fatalf("settle(%s, %s, %s) = %s, want %s", tc.kind, tc.verb, tc.word, rc.State, tc.want)
		}
		if rc.ActiveWord != tc.word || !rc.ActiveKnown {
			t.Fatalf("settle receipt lost the word fact: %+v", rc)
		}
	}
	// 词事实缺席（通道失败/词表外）= Unknown，三 init 同一诚实折叠。
	for _, kind := range []helper.InitKind{helper.InitSystemd, helper.InitOpenRC, helper.InitRunit, helper.InitUnknown} {
		obs := Observation{Active: WordFact{Word: "", Detail: "channel failed"}}
		rc := settleByInit(kind, "start", "pin-"+strings.Repeat("S", 22), "svc-x", nil, obs, WordFact{})
		if rc.State != ControlUnknown {
			t.Fatalf("settle(%s, unknown word) = %s, want Unknown", kind, rc.State)
		}
	}
}

// ---- 记录词形 = 跨 init 并集 -------------------------------------------

func TestRecordWordFormUnion(t *testing.T) {
	// 裸服务名是合法记录词形（openrc/runit 宿主的登记记录）。
	dir := t.TempDir()
	uid := "pin-" + strings.Repeat("A", 22)
	rec := NewRecord(uid, "naslo-pin", "", time.Now())
	if err := SaveRecord(dir, rec); err != nil {
		t.Fatalf("save bare-name record: %v", err)
	}
	got, err := LoadRecord(dir, uid)
	if err != nil || got.Unit != "naslo-pin" {
		t.Fatalf("load bare-name record = %+v (%v)", got, err)
	}
	// 身份指纹接受裸名（init 检测漂移不得使身份锚不可出证）。
	if _, err := InstanceFingerprint("naslo-pin", "", uid); err != nil {
		t.Fatalf("fingerprint for bare name: %v", err)
	}
	// 词形外的名字仍拒（门在，词表是并集不是放开）。
	if err := SaveRecord(dir, NewRecord("pin-"+strings.Repeat("B", 22), "bad/name", "", time.Now())); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("save garbage-name record err = %v, want SCHEMA_INVALID", err)
	}
}
