package system

// selftest_test.go — 自检执行面钉测(naslo-uty.8):三态分类与证据链、
// 写后必观察(触发后 -l selftest 重读)、typed 词汇(复用 errs 既有码
// 与 system 域 CodeHostCommandFailed,不新造词表)、能力缺席 UNSUPPORTED、
// 日程 pass 聚合与窗口语义。全程注入 fake runner 与时钟——不依赖环境
// 真有磁盘或 smartctl(纪律 9:真实盘输出解析归 VM 竖切)。

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/platform/smart"
)

// stRunner 是 smart.CommandRunner 的桩:按 argv 中的动词分发预置形状,
// 记录逐次调用(call order 是「写后必观察」的判据)。
type stRunner struct {
	calls [][]string

	scanOut     []byte
	scanCode    int
	triggerOut  []byte
	triggerCode int
	// triggerCodeByDevice 按设备覆盖 triggerCode(混合聚合场景用)。
	triggerCodeByDevice map[string]int
	logOut              []byte
	logCode             int
	runErr              error
}

func (s *stRunner) Run(_ context.Context, argv []string) ([]byte, int, error) {
	s.calls = append(s.calls, argv)
	if s.runErr != nil {
		return nil, -1, s.runErr
	}
	for i, a := range argv {
		switch a {
		case "--scan":
			return s.scanOut, s.scanCode, nil
		case "-t":
			// argv: smartctl -t KIND DEVICE → 设备在 i+2。
			if i+2 < len(argv) {
				if code, ok := s.triggerCodeByDevice[argv[i+2]]; ok {
					return s.triggerOut, code, nil
				}
			}
			return s.triggerOut, s.triggerCode, nil
		case "-l":
			return s.logOut, s.logCode, nil
		}
	}
	return nil, 0, fmt.Errorf("stRunner: unexpected argv %v", argv)
}

func (s *stRunner) verbs() []string {
	out := make([]string, 0, len(s.calls))
	for _, argv := range s.calls {
		if len(argv) >= 3 {
			out = append(out, argv[1]+" "+argv[2])
			continue
		}
		if len(argv) == 2 {
			out = append(out, argv[1])
		}
	}
	return out
}

func newSelftestFacade(runner *stRunner) *SelftestFacade {
	f, err := NewSelftestFacade("smartctl", runner, nil)
	if err != nil {
		panic(fmt.Sprintf("selftest facade: %v", err))
	}
	return f
}

const stScanTwoDevices = "/dev/sda -d scsi # /dev/sda, SCSI device\n" +
	"/dev/sdb -d scsi # /dev/sdb, SCSI device\n"

func TestSelftestTriggerSucceededWithReadbackObservation(t *testing.T) {
	r := &stRunner{triggerOut: []byte("Testing has begun.\n"), logOut: []byte("selftest log text\n")}
	f := newSelftestFacade(r)

	run, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestShort)
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if run.State != SelftestSucceeded || run.ExitCode != 0 {
		t.Fatalf("run = %+v, want SUCCEEDED exit 0", run)
	}
	if run.Readback == nil || run.Readback.Output != "selftest log text\n" || run.Readback.ExitCode != 0 {
		t.Fatalf("readback = %+v, want raw log observation", run.Readback)
	}
	if run.Device != "/dev/sda" || run.Kind != smart.SelftestShort {
		t.Fatalf("run identity lost: %+v", run)
	}
	if run.ObservedAt.IsZero() {
		t.Fatalf("ObservedAt must come from the server clock")
	}
	// 写后必观察:-t 触发成功后必须跟着一次 -l selftest 重读。
	if got := strings.Join(r.verbs(), "|"); got != "-t short|-l selftest" {
		t.Fatalf("call order = %q, want trigger then readback", got)
	}
}

func TestSelftestTriggerSucceededToleratesReadbackFailure(t *testing.T) {
	r := &stRunner{triggerOut: []byte("ok\n"), logOut: []byte("refused\n"), logCode: 1}
	f := newSelftestFacade(r)

	run, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestShort)
	if err != nil {
		t.Fatalf("accepted trigger must not fail on readback: %v", err)
	}
	if run.State != SelftestSucceeded || run.Readback != nil {
		t.Fatalf("run = %+v, want SUCCEEDED with readback honestly absent", run)
	}
}

func TestSelftestTriggerRefusedIsHostCommandFailed(t *testing.T) {
	for _, tc := range []struct {
		code    int
		out     string
		outcome string
	}{
		{1, "Unable to detect device type\n", "CLI_FAILURE"},
		{2, "Smartctl open device: failed: Permission denied\n", "OPEN_DENIED"},
	} {
		r := &stRunner{triggerOut: []byte(tc.out), triggerCode: tc.code}
		f := newSelftestFacade(r)

		run, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestLong)
		if !errs.Is(err, CodeHostCommandFailed) {
			t.Fatalf("exit %d: want HOST_COMMAND_FAILED, got %v", tc.code, err)
		}
		if run.State != SelftestFailed || run.ExitCode != tc.code {
			t.Fatalf("exit %d: run = %+v", tc.code, run)
		}
		if run.Readback != nil {
			t.Fatalf("exit %d: refused trigger must not read back (old log is not post-write evidence)", tc.code)
		}
		// 证据链:触发输出原文与分类进错误详情。
		if len(r.calls) != 1 {
			t.Fatalf("exit %d: calls = %d, want only the trigger", tc.code, len(r.calls))
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["outcome"] != tc.outcome {
			t.Fatalf("exit %d: outcome detail = %v, want %s", tc.code, e.Details["outcome"], tc.outcome)
		}
		if e.Details["exitCode"] != fmt.Sprint(tc.code) {
			t.Fatalf("exit %d: exitCode detail = %q", tc.code, e.Details["exitCode"])
		}
	}
}

func TestSelftestTriggerUnknownExitIsUncertain(t *testing.T) {
	r := &stRunner{triggerOut: []byte("weird\n"), triggerCode: 4}
	f := newSelftestFacade(r)

	run, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestShort)
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("exit 4: want OPERATION_UNCERTAIN, got %v", err)
	}
	if run.State != SelftestUncertain || run.ExitCode != 4 {
		t.Fatalf("run = %+v, want UNCERTAIN carrying raw code", run)
	}
	if run.Readback != nil {
		t.Fatalf("uncertain trigger must not read back (state unknown, old log proves nothing)")
	}
}

func TestSelftestTriggerGatesRunBeforeRunner(t *testing.T) {
	r := &stRunner{}
	f := newSelftestFacade(r)

	for _, tc := range []struct{ device, kind string }{
		{"/dev/sda", "weekly"},
		{"/dev/sda", ""},
		{"", smart.SelftestShort},
		{"-x", smart.SelftestShort},
	} {
		if _, err := f.Trigger(t.Context(), tc.device, tc.kind); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("device %q kind %q: want SCHEMA_INVALID, got %v", tc.device, tc.kind, err)
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("invalid words must never reach the runner, got %v", r.calls)
	}
}

func TestSelftestMissingBinaryIsUnsupported(t *testing.T) {
	r := &stRunner{runErr: &exec.Error{Name: "smartctl", Err: exec.ErrNotFound}}
	f := newSelftestFacade(r)

	if _, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestShort); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("trigger: want UNSUPPORTED, got %v", err)
	}
	if _, err := f.Results(t.Context(), "/dev/sda"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("results: want UNSUPPORTED, got %v", err)
	}
	if _, err := f.Devices(t.Context()); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("devices: want UNSUPPORTED, got %v", err)
	}
}

func TestSelftestStartFailureIsHostCommandFailed(t *testing.T) {
	r := &stRunner{runErr: errors.New("fork: resource temporarily unavailable")}
	f := newSelftestFacade(r)

	if _, err := f.Trigger(t.Context(), "/dev/sda", smart.SelftestShort); !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("want HOST_COMMAND_FAILED, got %v", err)
	}
}

func TestSelftestResultsVerdicts(t *testing.T) {
	t.Run("ok returns raw observation", func(t *testing.T) {
		r := &stRunner{logOut: []byte("log body\n")}
		f := newSelftestFacade(r)
		entry, err := f.Results(t.Context(), "/dev/sda")
		if err != nil {
			t.Fatalf("results: %v", err)
		}
		if entry.Device != "/dev/sda" || entry.Output != "log body\n" || entry.ExitCode != 0 || entry.ObservedAt.IsZero() {
			t.Fatalf("entry = %+v", entry)
		}
	})
	t.Run("refused read is host failure with evidence", func(t *testing.T) {
		r := &stRunner{logOut: []byte("open denied\n"), logCode: 2}
		f := newSelftestFacade(r)
		entry, err := f.Results(t.Context(), "/dev/sda")
		if !errs.Is(err, CodeHostCommandFailed) {
			t.Fatalf("want HOST_COMMAND_FAILED, got %v", err)
		}
		if entry.Output != "open denied\n" || entry.ExitCode != 2 {
			t.Fatalf("evidence lost: %+v", entry)
		}
	})
	t.Run("unclassified exit is uncertain", func(t *testing.T) {
		r := &stRunner{logOut: []byte("mystery\n"), logCode: 8}
		f := newSelftestFacade(r)
		if _, err := f.Results(t.Context(), "/dev/sda"); !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("want OPERATION_UNCERTAIN, got %v", err)
		}
	})
}

func TestSelftestDevicesScan(t *testing.T) {
	r := &stRunner{scanOut: []byte(stScanTwoDevices)}
	f := newSelftestFacade(r)
	devices, err := f.Devices(t.Context())
	if err != nil {
		t.Fatalf("devices: %v", err)
	}
	if len(devices) != 2 || devices[0].Path != "/dev/sda" || devices[1].Path != "/dev/sdb" {
		t.Fatalf("devices = %+v", devices)
	}
}

// TestSelftestPassAggregation 直驱 pass handler 钉聚合三态(不经宿主,
// 状态标签直读)。
func TestSelftestPassAggregation(t *testing.T) {
	task := Task{ID: "mt-test0000000000000000000", Kind: KindSelftest, Name: "nightly"}
	ctx := t.Context()

	t.Run("all accepted is succeeded", func(t *testing.T) {
		r := &stRunner{scanOut: []byte(stScanTwoDevices), triggerOut: []byte("ok\n")}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestSucceeded {
			t.Fatalf("state = %q err = %v", state, err)
		}
	})
	t.Run("empty scan is a trivial pass", func(t *testing.T) {
		r := &stRunner{scanOut: []byte("")}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestSucceeded {
			t.Fatalf("state = %q err = %v", state, err)
		}
	})
	t.Run("one refusal is failed and others still triggered", func(t *testing.T) {
		r := &stRunner{scanOut: []byte(stScanTwoDevices), triggerOut: []byte("refused\n"), triggerCode: 2}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestFailed {
			t.Fatalf("state = %q err = %v", state, err)
		}
		if len(r.calls) != 3 { // --scan + 两台各一次 -t:失败不中断 pass
			t.Fatalf("calls = %d, want scan + 2 triggers", len(r.calls))
		}
	})
	t.Run("uncertain outranks failed", func(t *testing.T) {
		// 两台:第一台拒绝(exit 2),第二台未实测码(exit 4)——有
		// 结果不明就不许报 FAILED/假成功。
		r := &stRunner{
			scanOut:             []byte(stScanTwoDevices),
			triggerOut:          []byte("x\n"),
			triggerCodeByDevice: map[string]int{"/dev/sda": 2, "/dev/sdb": 4},
		}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestUncertain {
			t.Fatalf("state = %q err = %v, want UNCERTAIN", state, err)
		}
		// 全体确定拒绝:FAILED。
		r2 := &stRunner{scanOut: []byte(stScanTwoDevices), triggerOut: []byte("x\n"), triggerCode: 2}
		state, err = newSelftestFacade(r2).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestFailed {
			t.Fatalf("state = %q err = %v, want FAILED", state, err)
		}
	})
	t.Run("unsupported scan is a deterministic consumed pass", func(t *testing.T) {
		r := &stRunner{runErr: &exec.Error{Name: "smartctl", Err: exec.ErrNotFound}}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err != nil || state != SelftestUnsupported {
			t.Fatalf("state = %q err = %v, want UNSUPPORTED with nil error", state, err)
		}
	})
	t.Run("transient scan failure keeps the window", func(t *testing.T) {
		r := &stRunner{runErr: errors.New("spawn failed")}
		state, err := newSelftestFacade(r).SelftestPassHandler()(ctx, task)
		if err == nil || state != "" {
			t.Fatalf("transient failure must return error (window stays unconsumed), got %q %v", state, err)
		}
	})
}

// TestSelftestPassReportedOutcomes 钉 uty.12 的逐台报告变体:同一轮触
// 发(单实现)把每台结局交给 report——状态标签与聚合 handler 的三态同
// 源,FAILED/UNCERTAIN 携带拒绝原话首行(预警通知的证据链),SUCCEEDED
// 的 Detail 为空;聚合三态不因回调改变。
func TestSelftestPassReportedOutcomes(t *testing.T) {
	task := Task{ID: "mt-test0000000000000000000", Kind: KindSelftest, Name: "nightly"}
	ctx := t.Context()

	t.Run("mixed outcomes reported per device", func(t *testing.T) {
		r := &stRunner{
			scanOut:             []byte(stScanTwoDevices),
			triggerOut:          []byte("Smartctl open device: /dev/sda failed: Permission denied\n"),
			triggerCodeByDevice: map[string]int{"/dev/sda": 2, "/dev/sdb": 0},
		}
		var got []SelftestPassOutcome
		state, err := newSelftestFacade(r).SelftestPassHandlerReported(func(o SelftestPassOutcome) {
			got = append(got, o)
		})(ctx, task)
		if err != nil || state != SelftestFailed {
			t.Fatalf("state = %q err = %v, want FAILED", state, err)
		}
		if len(got) != 2 {
			t.Fatalf("outcomes = %d, want one per device", len(got))
		}
		if got[0].Device != "/dev/sda" || got[0].State != SelftestFailed {
			t.Fatalf("outcome[0] = %+v, want sda FAILED", got[0])
		}
		if got[0].Detail != "Smartctl open device: /dev/sda failed: Permission denied" {
			t.Fatalf("outcome[0].Detail = %q, want the refusal first line", got[0].Detail)
		}
		if got[0].At.IsZero() {
			t.Fatal("outcome[0].At is zero (want the trigger observation time)")
		}
		if got[1].Device != "/dev/sdb" || got[1].State != SelftestSucceeded || got[1].Detail != "" {
			t.Fatalf("outcome[1] = %+v, want sdb SUCCEEDED with empty detail", got[1])
		}
	})
	t.Run("uncertain reported as uncertain, aggregation unchanged", func(t *testing.T) {
		r := &stRunner{
			scanOut:             []byte(stScanTwoDevices),
			triggerOut:          []byte("x\n"),
			triggerCodeByDevice: map[string]int{"/dev/sda": 0, "/dev/sdb": 4},
		}
		states := map[string]string{}
		state, err := newSelftestFacade(r).SelftestPassHandlerReported(func(o SelftestPassOutcome) {
			states[o.Device] = o.State
		})(ctx, task)
		if err != nil || state != SelftestUncertain {
			t.Fatalf("state = %q err = %v, want UNCERTAIN", state, err)
		}
		if states["/dev/sda"] != SelftestSucceeded || states["/dev/sdb"] != SelftestUncertain {
			t.Fatalf("states = %v, want sda SUCCEEDED / sdb UNCERTAIN", states)
		}
	})
	t.Run("reported variant matches unreported aggregation", func(t *testing.T) {
		r := &stRunner{scanOut: []byte(stScanTwoDevices), triggerOut: []byte("ok\n")}
		state, err := newSelftestFacade(r).SelftestPassHandlerReported(nil)(ctx, task)
		if err != nil || state != SelftestSucceeded {
			t.Fatalf("nil report: state = %q err = %v (want identical to SelftestPassHandler)", state, err)
		}
	})
}

// TestSelftestScheduleEndToEnd 是 uty.9 宿主的接线钉:SELFTEST 任务经
// 真宿主(真 sqlite,真 slot 数学)把 pass 交给域 handler,窗口单次消费
// 且落库可读回(写后必观察:读库,不读进程内状态)。
//
// 时序对齐宿主词汇(uty.9「每次只考虑最近到期槽,错过最多补最新一轮」):
// 新登记任务的 last_scheduled_slot 为空,任何已过去的每日时刻都是它的
// 「最近到期槽」——首个 pass 必触发(补昨天的槽),这正是宿主三域一致
// 的语义,本测试按事实钉住而不是按直觉改宿主。
func TestSelftestScheduleEndToEnd(t *testing.T) {
	ctx := t.Context()
	db := openMaintenanceDB(t)
	ck := newMTClock() // 2026-10-05 04:00 UTC

	if _, err := AddTask(ctx, db, ck.Now(), KindSelftest, "nightly", Schedule{DailyAtUTC: "04:30"}, ""); err != nil {
		t.Fatalf("add: %v", err)
	}
	r := &stRunner{scanOut: []byte(stScanTwoDevices), triggerOut: []byte("ok\n")}
	facade := newSelftestFacade(r)
	consumed := make(chan string, 4)
	sched, err := NewMaintenanceScheduler(db, map[string]TaskHandler{
		KindSelftest: facade.SelftestPassHandler(),
	}, MaintenanceSchedulerConfig{}, nil)
	if err != nil {
		t.Fatalf("scheduler: %v", err)
	}
	sched.onSlotConsumed = func(id, slot string, ok bool) {
		if ok {
			consumed <- slot
		}
	}

	// 首轮(04:00):昨天的 04:30 槽是最近到期槽,立即补跑一次。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if got := strings.Join(r.verbs(), "|"); got != "--scan|-t short|-l selftest|-t short|-l selftest" {
		t.Fatalf("first pass verbs = %q", got)
	}
	select {
	case slot := <-consumed:
		if slot != "20261004" {
			t.Fatalf("first consumed slot = %q, want 20261004", slot)
		}
	default:
		t.Fatalf("most recent due slot was not consumed on the first pass")
	}

	// 今日槽(04:30)到期:第二轮触发今天的自检。每轮 pass = scan +
	// 两台各(trigger+readback)= 5 次调用;两轮共 10。
	ck.Set(time.Date(2026, 10, 5, 4, 30, 0, 0, time.UTC))
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(r.calls) != 10 {
		t.Fatalf("today's slot must fire exactly one more pass: %d calls, want 10", len(r.calls))
	}
	select {
	case slot := <-consumed:
		if slot != "20261005" {
			t.Fatalf("consumed slot = %q, want 20261005", slot)
		}
	default:
		t.Fatalf("due slot was not consumed")
	}
	tasks, err := ListTasks(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if tasks[0].LastScheduledSlot != "20261005" {
		t.Fatalf("persisted slot = %q, want 20261005", tasks[0].LastScheduledSlot)
	}

	// 同一槽不重复提交(§10):第三轮无新触发。
	if err := sched.RunOnce(ctx, ck.Now()); err != nil {
		t.Fatalf("third run: %v", err)
	}
	if len(r.calls) != 10 {
		t.Fatalf("same slot re-fired: %d calls, want 10", len(r.calls))
	}
}
