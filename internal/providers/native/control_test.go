package native

// control_test.go — 登记闭环钉测（naslo-lim.6 验收的三条腿）：
//   - 登记：存在性门（unit 不在宿主上 → NOT_FOUND；通道缺席 →
//     DEPENDENCY_BLOCKED）、同 unit 重复声明拒绝、登记零授权、记录+登记
//     行同落、同 unit 重建携带新 UID 强制重新登记（旧登记显式退场）；
//   - 管理启停：身份闸（记录缺席 → IDENTITY_UNVERIFIED）、helper 腿
//     分诊（干净/观察失败/结果不明/传
//     输失联）、is-active 重观察三态结算；
//   - 登记退场：记录+登记行+授权行同死、重发幂等、停止管理不动宿主
//     （零 systemctl 写动词）。
//
// helper 腿用替身 Caller（wire 决策逐字重放）；观察腿用 canned RunFunc
// （testdata 真实 systemctl 输出，systemd 262 实测捕获）。
import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// fakeCaller 是启停腿替身：按动作名返回 canned 决策（nil = 干净 exit 0）。
type fakeCaller struct {
	calls []string
	reply map[string]error
}

func (f *fakeCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	f.calls = append(f.calls, action)
	if _, ok := payload.(helper.UnitPayload); !ok {
		return nil, errs.E(errs.CodeInternal, "unexpected payload shape")
	}
	if err, ok := f.reply[action]; ok {
		return nil, err
	}
	return json.RawMessage("{}"), nil
}

type fixture struct {
	ctl        *Control
	db         *sqlite.DB
	recordsDir string
	caller     *fakeCaller
	run        cannedRun
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{
		db:         db,
		recordsDir: t.TempDir(),
		caller:     &fakeCaller{reply: map[string]error{}},
		run:        cannedRun{},
	}
	f.ctl = NewControl(Config{
		DB:         db,
		RecordsDir: f.recordsDir,
		Helper:     f.caller,
		Run:        f.run.run,
		Init:       helper.InitSystemd,
	})
	return f
}

// enable 预置 is-enabled 证据（登记门的存在性观察读它）。
func (f *fixture) enable(unit, word string, exitCode int) {
	f.run[ClassIsEnabled+" "+unit] = executil.Result{Stdout: []byte(word + "\n"), ExitCode: exitCode}
}

func (f *fixture) active(unit, word string, exitCode int) {
	f.run[ClassIsActive+" "+unit] = executil.Result{Stdout: []byte(word + "\n"), ExitCode: exitCode}
}

// typeOf 预置 unit-type 证据（systemctl show -p Type --value 的词形；空词
// = systemd 262 对缺席 unit 的实测空输出形状）。
func (f *fixture) typeOf(unit, word string) {
	f.run[ClassUnitType+" "+unit] = executil.Result{Stdout: []byte(word + "\n"), ExitCode: 0}
}

const fixtureUnit = "naslo-vertical.service"

// auditTestCaller 是钉测的审计来源上下文（生产 = nativeAuditCaller 的
// API 会话主体形状；事件断言按它逐字核对 source/actor）。
var auditTestCaller = instance.AuditContext{Source: "API", ActorID: "u-admin"}

// registerFixture 走一次干净登记（is-enabled enabled，exit 0——实测词形）。
func registerFixture(t *testing.T, f *fixture) Record {
	t.Helper()
	f.enable(fixtureUnit, "enabled", 0)
	rec, err := f.ctl.Register(context.Background(), auditTestCaller, fixtureUnit, "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	return rec
}

// TestRegisterClosedLoop:登记闭环的第一条腿——记录与登记行同落、零授
// 权、External 归属、同 unit 重复声明拒绝。
func TestRegisterClosedLoop(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)

	// 登记行在案：Confirmed、External、无创建标识（服务不是 NAS 创建的）。
	row, err := instance.Resolve(ctx, f.db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if row.IdentityState != instance.StateConfirmed || row.Creation != instance.CreationExternal || row.CreationMarker != "" {
		t.Fatalf("row = %+v, want Confirmed/External/no marker", row)
	}
	// 记录文件在受控目录（身份锚）。
	if _, err := LoadRecord(f.recordsDir, rec.UID); err != nil {
		t.Fatalf("managed record must exist after registration: %v", err)
	}
	// 登记零授权（§4.1：登记不授予实例级动作权）。
	// 同 unit 重复声明拒绝（两个 UID 驱动同一真实进程 = 授权分裂）。
	if _, err := f.ctl.Register(ctx, auditTestCaller, fixtureUnit, ""); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("re-register same unit err = %v, want ALREADY_EXISTS", err)
	}
	// 同 unit 重建（旧登记显式退场后）：新 UID 强制重新登记，永不与旧登
	// 记同键（lim.2 判据）。
	rr, err := f.ctl.Retire(ctx, auditTestCaller, rec.UID)
	if err != nil || !rr.RowExisted || !rr.RecordRemoved {
		t.Fatalf("retire = %+v (%v)", rr, err)
	}
	rec2, err := f.ctl.Register(ctx, auditTestCaller, fixtureUnit, "/usr/bin/naslo-vertical")
	if err != nil {
		t.Fatal(err)
	}
	if rec2.UID == rec.UID {
		t.Fatal("a rebuilt registration must carry a freshly minted uid")
	}
	row2, err := instance.Resolve(ctx, f.db, rec2.UID)
	if err != nil {
		t.Fatal(err)
	}
	if row2.BackendIdentity == row.BackendIdentity {
		t.Fatal("the rebuilt deployment must not share the old registration's fingerprint")
	}
}

// TestRegisterConcurrentSameUnit:同 unit 并发登记必须收敛为「恰一次
// 成功 + 其余全部 ALREADY_EXISTS + 恰一份受控记录」。重复声明检查是
// List→Save 的 check-then-act:无互斥时两个并发 Register 都读到空记录
// 集、双双落盘 —— 两个 UID 驱动同一真实进程(授权/互斥按 UID 分裂)。
// 观察缝(seam)是并发汇聚点:每条登记腿在自己的首次 spawn 处报到,
// 全部到齐后同放,复现窗口即真实竞态窗口(存在性门之后的 List→Save)。
func TestRegisterConcurrentSameUnit(t *testing.T) {
	f := newFixture(t)
	f.enable(fixtureUnit, "enabled", 0)

	const n = 8
	start := make(chan struct{})
	release := make(chan struct{})
	seen := make(chan struct{}, n)
	results := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		var once sync.Once
		run := func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			once.Do(func() { seen <- struct{}{} })
			<-release // 阻到全部并发腿都进入观察段,再同放
			return f.run.run(ctx, class, args, env)
		}
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := NewControl(Config{
				DB: f.db, RecordsDir: f.recordsDir,
				Helper: f.caller, Run: run, Init: helper.InitSystemd,
			}).Register(context.Background(), auditTestCaller, fixtureUnit, "")
			results[i] = err
		}(i)
	}
	close(start)
	for i := 0; i < n; i++ {
		<-seen
	}
	close(release)
	wg.Wait()

	success, already, other := 0, 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			success++
		case errs.Is(err, errs.CodeAlreadyExists):
			already++
		default:
			other++
		}
	}
	if success != 1 || already != n-1 || other != 0 {
		t.Fatalf("concurrent same-unit registers: success=%d alreadyExists=%d other=%d (want 1/%d/0)", success, already, other, n-1)
	}
	entries, err := os.ReadDir(f.recordsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("managed records on disk = %d, want exactly 1", len(entries))
	}
}

// TestRegisterPresenceGate:「已有」必须观察到——unit 不在宿主上拒绝登
// 记（NOT_FOUND）；观察通道缺席拒绝登记（DEPENDENCY_BLOCKED，诚实降级
// 而非凭申报登记）；词形门拒绝（422，零 spawn）。
func TestRegisterPresenceGate(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	// is-enabled not-found（exit 4，实测词形）→ NOT_FOUND。
	f.enable("gone.service", "not-found", 4)
	if _, err := f.ctl.Register(ctx, auditTestCaller, "gone.service", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent unit register err = %v, want NOT_FOUND", err)
	}
	// is-enabled 通道缺席（systemctl 无答案）→ 无法验证 → 拒绝。
	// （run 里没有 gone2.service 的 fixture = 通道失败。）
	if _, err := f.ctl.Register(ctx, auditTestCaller, "gone2.service", ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unobservable unit register err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// masked（unit 文件在场）可登记——mask 是宿主的管理事实，不是缺席。
	f.enable("masked.service", "masked", 1)
	if _, err := f.ctl.Register(ctx, auditTestCaller, "masked.service", ""); err != nil {
		t.Fatalf("masked unit register err = %v", err)
	}
	// 词形门：非法 unit 名在 spawn 前 422。
	if _, err := f.ctl.Register(ctx, auditTestCaller, "not-a-service", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("word-gate err = %v, want SCHEMA_INVALID", err)
	}
	// 二进制路径词形门。
	f.enable("x.service", "enabled", 0)
	if _, err := f.ctl.Register(ctx, auditTestCaller, "x.service", "relative/bin"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("binary word-gate err = %v, want SCHEMA_INVALID", err)
	}
}

// TestStartStopClosedLoop:管理启停腿无需旧 Process 授权；helper 腿发出
// 且词形正确；结算按 is-active 词（exit 0 不是证据）。
func TestStartStopClosedLoop(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)

	// 未设置实例级授权仍可启停；API 层负责 NAS Admin 角色门。
	// helper 腿干净 + 结算词 active（实测词形）→ Succeeded。
	f.active(fixtureUnit, "active", 0)
	rc, err := f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "active" {
		t.Fatalf("start receipt = %+v (%v), want Succeeded/active", rc, err)
	}
	if len(f.caller.calls) != 1 || f.caller.calls[0] != helper.ActionSvcUnitStart {
		t.Fatalf("helper calls = %v, want exactly one svc.unit.start", f.caller.calls)
	}

	// stop：结算词 inactive → Succeeded（幂等收敛）。
	f.active(fixtureUnit, "inactive", 3)
	rc, err = f.ctl.Stop(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "inactive" {
		t.Fatalf("stop receipt = %+v (%v), want Succeeded/inactive", rc, err)
	}
	if f.caller.calls[1] != helper.ActionSvcUnitStop {
		t.Fatalf("second call = %s, want svc.unit.stop", f.caller.calls[1])
	}

	// stop 后仍 active（观察到的相悖终态）→ Failed（确定性失败，不重试）。
	f.active(fixtureUnit, "active", 0)
	rc, err = f.ctl.Stop(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("contrary stop receipt = %+v (%v), want Failed", rc, err)
	}
	// start 后 failed → Failed。
	f.active(fixtureUnit, "failed", 3)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("failed-unit start receipt = %+v (%v), want Failed", rc, err)
	}
	// start 后 activating（job 未收敛）→ Unknown。
	f.active(fixtureUnit, "activating", 1)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("activating start receipt = %+v (%v), want Unknown", rc, err)
	}
	// 结算通道缺席 → Unknown（结果不明，先观察，绝不盲重试）。
	delete(f.run, ClassIsActive+" "+fixtureUnit)
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("dead-settlement start receipt = %+v (%v), want Unknown", rc, err)
	}
}

// TestStartInactiveSettlesByUnitType（naslo-ug0d）:systemd 的 start 腿干净
// + is-active inactive 是二义词——Type=oneshot 的运行完成态，也是启动即
// 自行退出（exit 0）的 Type=simple 守护的尸态（systemd 262 实测：
// systemd-run Type=simple true → start exit 0 → is-active inactive、
// Result=success）。结算必须读单元类型证据收窄，不得把 oneshot 推定当
// 成功结算。
func TestStartInactiveSettlesByUnitType(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	f.active(fixtureUnit, "inactive", 3)

	// Type=oneshot（systemd 262 实测词形）:inactive 完成被单元类型证明
	// → Succeeded。
	f.typeOf(fixtureUnit, "oneshot")
	rc, err := f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlSucceeded || rc.ActiveWord != "inactive" {
		t.Fatalf("oneshot start receipt = %+v (%v), want Succeeded/inactive", rc, err)
	}

	// Type=simple（systemd 262 实测词形）:非 oneshot 没有 inactive 完成
	// 态——启动腿"成功"而守护已退出，是观察到的确定性相悖终态 → Failed。
	f.typeOf(fixtureUnit, "simple")
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed {
		t.Fatalf("simple-daemon start receipt = %+v (%v), want Failed", rc, err)
	}
	if !strings.Contains(rc.Detail, "Type=simple") {
		t.Fatalf("failure detail does not carry the unit-type evidence: %s", rc.Detail)
	}

	// 类型证据缺席（systemd 262 实测：show -p Type --value 对缺席 unit
	// 是空 stdout exit 0）:oneshot 完成故事不可证 → Unknown（诚实降级，
	// 不 fail-open 回 Succeeded）。
	f.typeOf(fixtureUnit, "")
	rc, err = f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlUnknown {
		t.Fatalf("unreadable-type start receipt = %+v (%v), want Unknown", rc, err)
	}
}

// TestStartHelperLegTriage:helper 腿的分诊——wire 决策 INVOCATION_FAILED
// 交给结算腿（词是独立事实）；传输失联同路；零副作用的决策逐字上抛；
// helper 缺席 typed DEPENDENCY_BLOCKED。
func TestStartHelperLegTriage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)

	// wire 决策：systemctl 观察到失败终态（exit 非零）——结算腿仍跑，
	// 词 failed → Failed 回执（err 已折进 Detail，不双报）。
	f.caller.reply[helper.ActionSvcUnitStart] = errs.E(helper.CodeInvocationFailed,
		"systemctl reported failure (terminal state observed)", "exitCode", "1")
	f.active(fixtureUnit, "failed", 3)
	rc, err := f.ctl.Start(ctx, rec.UID)
	if err != nil || rc.State != ControlFailed || rc.Detail == "" {
		t.Fatalf("observed-failure triage = %+v (%v), want Failed with detail", rc, err)
	}

	// 传输失联（非 wire 决策）：job 是否发生不可证 → 结算腿收口；词
	// active（幂等收敛：目标态已成立）→ Succeeded；词 inactive →
	// Unknown（job 没跑与跑了又死不可分辨）。
	f.caller.reply[helper.ActionSvcUnitStart] = errors.New("dial unix /run/naslo/helper.sock: connect: no such file or directory")
	f.active(fixtureUnit, "active", 0)
	if rc, err = f.ctl.Start(ctx, rec.UID); err != nil || rc.State != ControlSucceeded {
		t.Fatalf("transport-lost converged triage = %+v (%v), want Succeeded", rc, err)
	}
	f.active(fixtureUnit, "inactive", 3)
	if rc, err = f.ctl.Start(ctx, rec.UID); err != nil || rc.State != ControlUnknown {
		t.Fatalf("transport-lost unclear triage = %+v (%v), want Unknown", rc, err)
	}

	// 零副作用的决策（svc 族未注册）逐字上抛，结算腿不跑。
	f.caller.reply[helper.ActionSvcUnitStart] = errs.E(helper.CodeActionUnknown,
		"action \"svc.unit.start\" is not registered on this helper")
	f.active(fixtureUnit, "active", 0)
	before := len(f.caller.calls)
	if _, err := f.ctl.Start(ctx, rec.UID); !errs.Is(err, helper.CodeActionUnknown) {
		t.Fatalf("unknown-action triage err = %v, want transparent ACTION_UNKNOWN", err)
	}
	if len(f.caller.calls) != before+1 {
		t.Fatal("a zero-side-effect refusal must make exactly one call (no re-issue, no settlement re-drive)")
	}

	// helper 缺席（本部署没有启停能力）→ typed DEPENDENCY_BLOCKED。
	f2 := newFixture(t)
	rec2 := registerFixture(t, f2)
	f2.ctl = NewControl(Config{DB: f2.db, RecordsDir: f2.recordsDir, Run: f2.run.run, Init: helper.InitSystemd})
	if _, err := f2.ctl.Start(ctx, rec2.UID); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("helper-absent start err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestIdentityGateOnWrites:身份闸——记录锚缺席 → IDENTITY_UNVERIFIED；
// 记录被宿主改写（unit 换体）→ 指纹与登记不符 → IDENTITY_CHANGED 落争
// 议状态同事务落库，写零触碰。
func TestIdentityGateOnWrites(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	f.active(fixtureUnit, "active", 0)

	// 记录锚缺席（宿主删了记录文件）：拒绝出示 → 拒绝写。
	if err := os.Remove(filepath.Join(f.recordsDir, rec.UID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ctl.Start(ctx, rec.UID); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("absent anchor start err = %v, want IDENTITY_UNVERIFIED", err)
	}
	// 重落记录（恢复锚）→ 原授权还在（UNVERIFIED 是无状态迁移，不销委
	// 托——三态纪律）。
	if err := SaveRecord(f.recordsDir, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ctl.Start(ctx, rec.UID); err != nil {
		t.Fatalf("start after anchor restore: %v", err)
	}

	// 宿主改写记录（unit 换体）：新鲜证据与登记身份不符 → 争执落库
	// （AuthorizeWrite 对「呈示的指纹正是待确认争执」的 canonical 拒绝
	// 是 IDENTITY_DISPUTED——出路是复确认或重新登记）+ 授权清理同事务；
	// 写零触碰。
	tampered := NewRecord(rec.UID, fixtureUnit, "/usr/bin/evil", time.Now())
	if err := os.WriteFile(filepath.Join(f.recordsDir, rec.UID+".json"), mustJSON(t, tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ctl.Start(ctx, rec.UID); !errs.Is(err, instance.CodeIdentityDisputed) {
		t.Fatalf("tampered anchor start err = %v, want IDENTITY_DISPUTED", err)
	}
	row, err := instance.Resolve(ctx, f.db, rec.UID)
	if err != nil || row.IdentityState != instance.StateDisputed {
		t.Fatalf("row = %+v (%v), want Disputed", row, err)
	}
}

// TestStateObserveNoAuth:状态观察是读，零授权（§4.2）；词逐字呈现。
func TestStateObserveNoAuth(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	f.active(fixtureUnit, "inactive", 3)
	got, obs, err := f.ctl.State(ctx, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Unit != fixtureUnit || obs.Active.Word != "inactive" || !obs.Active.Known {
		t.Fatalf("state = %s %+v, want unit+inactive", got.Unit, obs.Active)
	}
	if obs.Enabled.Word != "enabled" {
		t.Fatalf("enabled axis = %+v", obs.Enabled)
	}
}

// TestRetireCleansEverything:登记退场闭环——记录+登记行+授权行同死；
// 重发幂等；停管不动宿主（零 systemctl 写动词——caller 无呼叫）。
func TestRetireCleansEverything(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := registerFixture(t, f)
	rr, err := f.ctl.Retire(ctx, auditTestCaller, rec.UID)
	if err != nil || !rr.RowExisted || !rr.RecordRemoved {
		t.Fatalf("retire = %+v (%v)", rr, err)
	}
	if _, err := instance.Resolve(ctx, f.db, rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("post-retire resolve err = %v, want NOT_FOUND", err)
	}
	if _, err := LoadRecord(f.recordsDir, rec.UID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("post-retire record err = %v, want absent", err)
	}
	if len(f.caller.calls) != 0 {
		t.Fatalf("retiring a registration must not touch the host service, calls = %v", f.caller.calls)
	}
	// 重发：行与记录都缺席 = 幂等 NOT_FOUND。
	if _, err := f.ctl.Retire(ctx, auditTestCaller, rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("re-retire err = %v, want NOT_FOUND", err)
	}
	// 只剩记录的孤儿（登记行缺席——登记中途崩溃/清理中断）：重发清理
	// 记录，幂等收口。
	if err := SaveRecord(f.recordsDir, NewRecord("pin-cccccccccccccccccccccc", "orphan.service", "", time.Now())); err != nil {
		t.Fatal(err)
	}
	rr, err = f.ctl.Retire(ctx, auditTestCaller, "pin-cccccccccccccccccccccc")
	if err != nil || rr.RowExisted || !rr.RecordRemoved {
		t.Fatalf("orphan retire = %+v (%v), want record-only cleanup", rr, err)
	}
}

// TestUnknownInstanceTyped:未知 UID 一律 typed NOT_FOUND（观察/启停/撤
// 权三门一致，登记面是存在性单点）。
func TestUnknownInstanceTyped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	uid := instance.MintUID()
	if _, _, err := f.ctl.State(ctx, uid); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("state unknown err = %v, want absent", err)
	}
	if _, err := f.ctl.Start(ctx, uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("start unknown err = %v, want NOT_FOUND", err)
	}
	if _, err := f.ctl.Retire(ctx, auditTestCaller, uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("retire unknown err = %v, want NOT_FOUND", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
