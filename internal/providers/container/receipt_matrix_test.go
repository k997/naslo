package container

// The three-arm receipt matrix (naslo-6xx.1 验收):每命令 × 四臂
// {success, Known=false→重驱可决, Known=false→Observe 裁决可决,
// Known=false→不可证 RuntimeUnavailable/park} 逐格通过**同一个** settle
// 通道。注入腿:scripted RunFunc 消费真实 *errs.Error 形状(与 executil
// 的 typed kill 同码),并断言**完整调用序列**(脚本耗尽 = 断言)——
// provider 的调用顺序是合同的一部分。真 docker 子进程腿见
// vertical_test.go(同一矩阵经真实进程走一遍)。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

const matrixAppID = "alpha-app"

var matrixProject = ProjectName(matrixAppID)

// step is one scripted answer of the injected RunFunc.
type step struct {
	class string
	res   executil.Result
	err   error
}

type scriptedRun struct {
	steps []step
	idx   int
}

func (s *scriptedRun) Run(_ context.Context, class string, args, env []string) (executil.Result, error) {
	// The engine-identity gate (engine.go, naslo-tp9) fronts every scripted
	// verb with two read-only probe legs. Scripts that do not pin explicit
	// probe steps get the harness-default docker-green answers, so the
	// receipt matrices keep pinning the settle contract; the probe contract
	// (latching, typed words, call counts) has its own matrix in
	// engine_test.go.
	if class == ClassVersion {
		return okRes(dockerGreenVersion), nil
	}
	if class == ClassNetworkList && sameArgv(args, NetworkListArgs(engineProbeProject)) {
		return okRes(""), nil // empty set = the pinned docker NDJSON dialect
	}
	if s.idx >= len(s.steps) {
		panic(fmt.Sprintf("script exhausted at call %d (class %s, argv %v) — provider made an unexpected call", s.idx, class, args))
	}
	st := s.steps[s.idx]
	s.idx++
	if st.class != class {
		panic(fmt.Sprintf("call %d: class %q, scripted for %q", s.idx, class, st.class))
	}
	return st.res, st.err
}

// dockerGreenVersion is the real docker sample for the harness's green
// probe answer (sampled 2026-10-07, this host's docker 29.2.1:
// `docker version --format '{{.Server.Version}}'` → "29.2.1\n").
const dockerGreenVersion = "29.2.1\n"

func sameArgv(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *scriptedRun) assertConsumed(t *testing.T) {
	t.Helper()
	if s.idx != len(s.steps) {
		var rest []string
		for _, st := range s.steps[s.idx:] {
			rest = append(rest, st.class)
		}
		t.Fatalf("script not consumed, %d steps left (%v) — provider call sequence deviates from the receipt contract", len(rest), rest)
	}
}

func okRes(stdout string) executil.Result {
	return executil.Result{Stdout: []byte(stdout)}
}

func exitRes(code int, stdout, stderr string) executil.Result {
	return executil.Result{Stdout: []byte(stdout), Stderr: []byte(stderr), ExitCode: code}
}

func timeoutErr() error { return errs.E(executil.CodeTimeout, "test: injected deadline fired") }
func killedErr() error  { return errs.E(executil.CodeKilled, "test: injected signal death") }

func psLine(service, state, health string, exit int) string {
	return fmt.Sprintf(`{"ID":"deadbeef01","Name":"%s-%s-1","Image":"alpine:latest","Project":"%s","Service":"%s","State":"%s","Health":"%s","ExitCode":%d}`,
		matrixProject, service, matrixProject, service, state, health, exit)
}

func matrixProvider(t *testing.T, run RunFunc) (*Provider, *MemoryPark) {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	park := &MemoryPark{}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, Park: park})
	if err != nil {
		t.Fatal(err)
	}
	return p, park
}

func mustExitError(t *testing.T, err error, wantCode int) {
	t.Helper()
	var e *ExitError
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *ExitError", err, err)
	}
	if e.Code != wantCode {
		t.Fatalf("exit code = %d, want %d", e.Code, wantCode)
	}
}

// arm asserts the receipt shape each arm must answer.

func requireSuccess(t *testing.T, r Receipt[[]ServiceState], s *scriptedRun, redriven int, adjudicated bool) {
	t.Helper()
	s.assertConsumed(t)
	if !r.Known {
		t.Fatalf("Known = false, want true (err %v)", r.Err)
	}
	if r.Err != nil {
		t.Fatalf("Err = %v, want nil", r.Err)
	}
	if r.Parked {
		t.Fatal("Parked = true on a settled success")
	}
	if r.Redriven != redriven {
		t.Fatalf("Redriven = %d, want %d", r.Redriven, redriven)
	}
	if r.Adjudicated != adjudicated {
		t.Fatalf("Adjudicated = %v, want %v", r.Adjudicated, adjudicated)
	}
}

func requireParked(t *testing.T, r Receipt[[]ServiceState], s *scriptedRun, park *MemoryPark) {
	t.Helper()
	s.assertConsumed(t)
	if r.Known {
		t.Fatalf("Known = true, want false (unprovable leg)")
	}
	if !r.Parked {
		t.Fatal("Parked = false on an unprovable leg")
	}
	if !IsRuntimeUnavailable(r.Err) {
		t.Fatalf("Err = %v, want RuntimeUnavailable", r.Err)
	}
	if !errs.Is(r.Err, CodeRuntimeUnavailable) {
		t.Fatalf("Err lacks the wire code %s", CodeRuntimeUnavailable)
	}
	pending := park.Pending()
	if len(pending) != 1 {
		t.Fatalf("parked set = %d entries, want 1", len(pending))
	}
	if pending[0].AppID != matrixAppID || pending[0].Project != matrixProject {
		t.Fatalf("park record = %+v, want app %q project %q", pending[0], matrixAppID, matrixProject)
	}
}

// --- the up leg (4 arms) --------------------------------------------------

func TestMatrixUp(t *testing.T) {
	running := psLine("api", "running", "", 0)
	t.Run("success", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, okRes("Container started\n"), nil},
			{ClassComposePs, okRes(running), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 0, false)
		if len(r.Observed) != 1 || r.Observed[0].State != "running" {
			t.Fatalf("observed = %+v", r.Observed)
		}
		if r.Command != CmdUp || r.AppID != matrixAppID {
			t.Fatalf("receipt identity = %+v", r)
		}
		_ = park
	})
	t.Run("known_false_timeout_redrive_resolves", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, executil.Result{}, timeoutErr()},
			{ClassComposeUp, okRes(""), nil},
			{ClassComposePs, okRes(running), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, false)
	})
	t.Run("known_false_adjudicated", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, executil.Result{}, timeoutErr()},
			{ClassComposeUp, executil.Result{}, killedErr()},
			{ClassComposePs, okRes(running), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, true)
	})
	t.Run("unprovable_parks", func(t *testing.T) {
		// Every up re-send is killed and the ps authority shows NOTHING
		// for the project: an empty listing cannot prove an up — the leg
		// degrades to RuntimeUnavailable and parks (不谎报,不静默丢弃).
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, executil.Result{}, timeoutErr()},
			{ClassComposeUp, executil.Result{}, timeoutErr()},
			{ClassComposePs, okRes(""), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		requireParked(t, r, s, park)
	})
	t.Run("observed_failure_exit", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, exitRes(17, "", "service not found"), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		s.assertConsumed(t)
		if !r.Known || r.Redriven != 0 {
			t.Fatalf("receipt = %+v, want Known=true Redriven=0", r)
		}
		mustExitError(t, err, 17)
	})
	// naslo-xgko0:an exit-0 up whose read-back carries a non-running
	// service must NOT settle as Known=true observed-success(修前主臂
	// 只要求 ps 可解析,崩溃容器落『已观察成功』,apps 域记 auditResultOK)。
	// 收紧后主臂判不可证→重驱→ps 裁决(仍 exited)→park。
	t.Run("exit0_with_exited_service_is_not_success", func(t *testing.T) {
		exited := psLine("api", "exited", "", 17)
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, okRes("Container started\n"), nil},
			{ClassComposePs, okRes(exited), nil},
			{ClassComposeUp, okRes("Container started\n"), nil},
			{ClassComposePs, okRes(exited), nil},
			{ClassComposePs, okRes(exited), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable (an exited service under exit-0 up is unprovable, not success)", err)
		}
		requireParked(t, r, s, park)
	})
	// naslo-xgko0 第二臂:exit-0 up + 空清单——空清单证明不了任何事,
	// 修前主臂把空清单当 Known=true 的『成功』返回。
	t.Run("exit0_with_empty_listing_is_not_success", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, okRes("Container started\n"), nil},
			{ClassComposePs, okRes(""), nil},
			{ClassComposeUp, okRes("Container started\n"), nil},
			{ClassComposePs, okRes(""), nil},
			{ClassComposePs, okRes(""), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable (an empty listing proves nothing)", err)
		}
		requireParked(t, r, s, park)
	})
	t.Run("argv_rejection_is_decided", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, executil.Result{}, errs.E(executil.CodeArgvRejected, "test: flag-shaped file")},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		s.assertConsumed(t)
		if !r.Known || !errs.Is(err, executil.CodeArgvRejected) {
			t.Fatalf("receipt = %+v err=%v, want Known=true with the executil refusal verbatim", r, err)
		}
	})
	t.Run("unparseable_readback_parks", func(t *testing.T) {
		// exit 0 with bytes the engine never emits: the receipt is not
		// observable; re-reads fail the same way → park.
		s := &scriptedRun{steps: []step{
			{ClassComposeUp, okRes(""), nil},
			{ClassComposePs, okRes("not json"), nil},
			{ClassComposeUp, okRes(""), nil},
			{ClassComposePs, okRes("not json"), nil},
			{ClassComposePs, okRes("not json"), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Up(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		requireParked(t, r, s, park)
	})
}

// --- the down leg (4 arms) ------------------------------------------------

func TestMatrixDown(t *testing.T) {
	lingering := psLine("api", "running", "", 0)
	t.Run("success", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeDown, okRes("Network removed\n"), nil},
			{ClassComposePs, okRes(""), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Down(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 0, false)
		if len(r.Observed) != 0 {
			t.Fatalf("observed = %+v, want empty (absent proven)", r.Observed)
		}
	})
	t.Run("known_false_timeout_redrive_resolves", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeDown, executil.Result{}, timeoutErr()},
			{ClassComposeDown, okRes(""), nil},
			{ClassComposePs, okRes(""), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Down(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, false)
	})
	t.Run("known_false_adjudicated", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeDown, executil.Result{}, timeoutErr()},
			{ClassComposeDown, executil.Result{}, killedErr()},
			{ClassComposePs, okRes(""), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Down(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, true)
	})
	t.Run("unprovable_parks", func(t *testing.T) {
		// Containers survive every re-send: absence is unprovable.
		s := &scriptedRun{steps: []step{
			{ClassComposeDown, executil.Result{}, timeoutErr()},
			{ClassComposeDown, executil.Result{}, timeoutErr()},
			{ClassComposePs, okRes(lingering), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Down(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		requireParked(t, r, s, park)
	})
}

// --- the ps leg (4 arms) ---------------------------------------------------

func TestMatrixPs(t *testing.T) {
	running := psLine("api", "running", "", 0)
	t.Run("success", func(t *testing.T) {
		s := &scriptedRun{steps: []step{{ClassComposePs, okRes(running), nil}}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Ps(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 0, false)
		if r.Observed[0].Service != "api" || r.Observed[0].Container != matrixProject+"-api-1" {
			t.Fatalf("observed = %+v", r.Observed)
		}
	})
	t.Run("known_false_timeout_redrive_resolves", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, executil.Result{}, timeoutErr()},
			{ClassComposePs, okRes(running), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Ps(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, false)
	})
	t.Run("known_false_adjudicated", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, executil.Result{}, timeoutErr()},
			{ClassComposePs, executil.Result{}, killedErr()},
			{ClassComposePs, okRes(running), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Ps(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 1, true)
	})
	t.Run("unprovable_parks", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, executil.Result{}, timeoutErr()},
			{ClassComposePs, executil.Result{}, timeoutErr()},
			{ClassComposePs, executil.Result{}, timeoutErr()},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Ps(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		requireParked(t, r, s, park)
	})
	t.Run("empty_project_is_a_honest_empty_list", func(t *testing.T) {
		s := &scriptedRun{steps: []step{{ClassComposePs, okRes(""), nil}}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Ps(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, r, s, 0, false)
		if len(r.Observed) != 0 {
			t.Fatalf("observed = %+v, want empty", r.Observed)
		}
	})
}

// --- the logs leg (4 arms) -------------------------------------------------

func TestMatrixLogs(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		s := &scriptedRun{steps: []step{{ClassComposeLogs, okRes("api-1 | hello naslo\n"), nil}}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Logs(context.Background(), matrixAppID, "api", 100)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || r.Err != nil {
			t.Fatalf("receipt = %+v", r)
		}
		if !strings.Contains(r.Observed, "hello naslo") {
			t.Fatalf("observed = %q", r.Observed)
		}
	})
	t.Run("known_false_timeout_redrive_resolves", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
			{ClassComposeLogs, okRes("api-1 | late\n"), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Logs(context.Background(), matrixAppID, "api", 100)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || r.Redriven != 1 {
			t.Fatalf("receipt = %+v, want Known=true Redriven=1", r)
		}
	})
	t.Run("known_false_adjudicated", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
			{ClassComposeLogs, okRes("api-1 | adjudicated\n"), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Logs(context.Background(), matrixAppID, "api", 100)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || !r.Adjudicated {
			t.Fatalf("receipt = %+v, want Known=true Adjudicated=true", r)
		}
	})
	t.Run("unprovable_parks", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
			{ClassComposeLogs, executil.Result{}, timeoutErr()},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Logs(context.Background(), matrixAppID, "api", 100)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		s.assertConsumed(t)
		if r.Known || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked=true", r)
		}
		if got := park.Pending(); len(got) != 1 || got[0].Command != CmdLogs {
			t.Fatalf("parked = %+v", got)
		}
	})
	t.Run("truncated_tail_is_honest_not_short", func(t *testing.T) {
		// The bounded capture overflowing is NOT a whole read: the leg
		// re-reads, and a truncating daemon parks (never a silently short
		// tail presented as complete).
		s := &scriptedRun{steps: []step{
			{ClassComposeLogs, executil.Result{Stdout: []byte("partial"), Truncated: true}, nil},
			{ClassComposeLogs, executil.Result{Stdout: []byte("partial"), Truncated: true}, nil},
			{ClassComposeLogs, executil.Result{Stdout: []byte("partial"), Truncated: true}, nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Logs(context.Background(), matrixAppID, "api", 100)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		s.assertConsumed(t)
		if r.Known || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked=true", r)
		}
		if len(park.Pending()) != 1 {
			t.Fatalf("parked set = %+v, want 1 entry", park.Pending())
		}
	})
}

// --- the health leg (4 arms + honest none) ---------------------------------

func TestMatrixHealth(t *testing.T) {
	twoLines := psLine("api", "running", "starting", 0) + "\n" + psLine("web", "running", "", 0)
	t.Run("success_honors_declared_and_absent_checks", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, okRes(twoLines), nil},
			{ClassInspectHealth, okRes(`{"Status":"healthy","FailingStreak":0}`), nil},
			{ClassInspectHealth, okRes("null\n"), nil}, // web: NO HEALTHCHECK
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Health(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || r.Err != nil {
			t.Fatalf("receipt = %+v", r)
		}
		// 验收:无 HEALTHCHECK 的服务如实 "none" — 不折算 healthy,
		// 不发明 "unknown-healthy"。
		byService := map[string]string{}
		for _, h := range r.Observed {
			byService[h.Service] = h.Health
		}
		if byService["api"] != HealthHealthy {
			t.Fatalf("api health = %q, want %q", byService["api"], HealthHealthy)
		}
		if byService["web"] != HealthNone {
			t.Fatalf("web (no HEALTHCHECK) health = %q, want honest %q", byService["web"], HealthNone)
		}
	})
	t.Run("known_false_timeout_redrive_resolves", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, okRes(psLine("api", "running", "", 0)), nil},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
			{ClassInspectHealth, okRes(`{"Status":"healthy"}`), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Health(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || r.Redriven != 1 {
			t.Fatalf("receipt = %+v, want Known=true Redriven=1", r)
		}
		if r.Observed[0].Health != HealthHealthy {
			t.Fatalf("health = %+v", r.Observed)
		}
	})
	t.Run("known_false_adjudicated", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, okRes(psLine("api", "running", "", 0)), nil},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
			{ClassInspectHealth, okRes(`{"Status":"starting"}`), nil},
		}}
		p, _ := matrixProvider(t, s.Run)
		r, err := p.Health(context.Background(), matrixAppID)
		if err != nil {
			t.Fatal(err)
		}
		s.assertConsumed(t)
		if !r.Known || !r.Adjudicated {
			t.Fatalf("receipt = %+v, want Known=true Adjudicated=true", r)
		}
		if r.Observed[0].Health != HealthStarting {
			t.Fatalf("health = %+v, want starting verbatim", r.Observed)
		}
	})
	t.Run("unprovable_parks", func(t *testing.T) {
		s := &scriptedRun{steps: []step{
			{ClassComposePs, okRes(psLine("api", "running", "", 0)), nil},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
			{ClassInspectHealth, executil.Result{}, timeoutErr()},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Health(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		s.assertConsumed(t)
		if r.Known || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked=true", r)
		}
		if r.Observed[0].Health != "" {
			t.Fatalf("a parked health leg must fabricate NO status, got %q", r.Observed[0].Health)
		}
		if got := park.Pending(); len(got) != 1 || got[0].Command != CmdHealth {
			t.Fatalf("parked = %+v", got)
		}
	})
	t.Run("unparseable_status_parks_never_folds_to_none", func(t *testing.T) {
		// A health answer outside the engine vocabulary is NOT readable
		// as "none" (that would fold an unknown into a declared fact).
		s := &scriptedRun{steps: []step{
			{ClassComposePs, okRes(psLine("api", "running", "", 0)), nil},
			{ClassInspectHealth, okRes(`{"Status":"great"}`), nil},
			{ClassInspectHealth, okRes(`{"Status":"great"}`), nil},
			{ClassInspectHealth, okRes(`{"Status":"great"}`), nil},
		}}
		p, park := matrixProvider(t, s.Run)
		r, err := p.Health(context.Background(), matrixAppID)
		if !IsRuntimeUnavailable(err) {
			t.Fatalf("err = %v, want RuntimeUnavailable", err)
		}
		s.assertConsumed(t)
		if r.Known || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked=true", r)
		}
		for _, h := range r.Observed {
			if h.Health == HealthNone {
				t.Fatalf("unparseable health folded into %q — the honest none belongs to declared-absence only", HealthNone)
			}
		}
		if len(park.Pending()) != 1 {
			t.Fatalf("parked = %+v", park.Pending())
		}
	})
}

// The park sink closure face: a later observation resolves the parked leg.
func TestMemoryParkResolveCloses(t *testing.T) {
	m := &MemoryPark{}
	m.Park(Parked{Command: CmdUp, AppID: "a", Project: "nas-0000000000000000", Reason: "r1", Attempts: 3})
	m.Park(Parked{Command: CmdLogs, AppID: "a", Project: "nas-0000000000000000", Reason: "r2", Attempts: 3})
	m.Park(Parked{Command: CmdUp, AppID: "b", Project: "nas-1111111111111111", Reason: "r3", Attempts: 3})

	got := m.Resolve("a", CmdUp)
	if len(got) != 1 || got[0].Reason != "r1" {
		t.Fatalf("Resolve = %+v, want the r1 up leg", got)
	}
	if len(m.Pending()) != 2 {
		t.Fatalf("pending = %+v, want the logs(a) and up(b) legs", m.Pending())
	}
	if len(m.Resolve("a", "")) != 1 {
		t.Fatal("resolve-by-app should close the logs leg")
	}
	if len(m.Pending()) != 1 {
		t.Fatalf("pending = %+v, want app b only", m.Pending())
	}
}

// TestMemoryParkIsBounded 钉住 naslo-d1a 项5:park 集合必须有界。生产装配
// 无人调用 Resolve(收口面至今只有测试消费),无上限的 append 让不可证腿
// 的驻留随时间无界增长。超上限时最老的先淘汰(FIFO),最新腿必在场,
// Resolve 的收口语义不受影响。
func TestMemoryParkIsBounded(t *testing.T) {
	m := &MemoryPark{}
	total := maxParkedLegs + 16
	for i := 0; i < total; i++ {
		m.Park(Parked{Command: CmdUp, AppID: fmt.Sprintf("a-%06d", i), Reason: "r", Attempts: 3})
	}
	if got := len(m.Pending()); got != maxParkedLegs {
		t.Fatalf("pending = %d, want the cap %d", got, maxParkedLegs)
	}
	for _, p := range m.Pending() {
		if p.AppID == "a-000000" {
			t.Fatal("oldest parked leg survived the cap eviction (unbounded residency)")
		}
	}
	pending := m.Pending()
	if want := fmt.Sprintf("a-%06d", total-1); pending[len(pending)-1].AppID != want {
		t.Fatalf("newest parked leg = %s, want %s (FIFO eviction must keep the latest)", pending[len(pending)-1].AppID, want)
	}
	// 收口面照常:按 app 解析仍然摘走对应腿。
	if got := m.Resolve(fmt.Sprintf("a-%06d", total-1), CmdUp); len(got) != 1 {
		t.Fatalf("Resolve of the newest leg = %+v, want exactly it", got)
	}
}

// classify coverage: every executil kill code settles Known=false and
// every pre-spawn refusal settles a definite observed failure.
func TestClassifyCodeTables(t *testing.T) {
	for _, code := range []errs.Code{
		executil.CodeTimeout, executil.CodeCancelled, executil.CodeKilled, executil.CodeUncertain,
	} {
		if !isUnobservable(errs.E(code, "x")) {
			t.Errorf("code %s must settle as unobservable", code)
		}
	}
	for _, code := range []errs.Code{
		executil.CodeArgvRejected, executil.CodeEnvRejected, executil.CodeClassUnregistered, executil.CodeStartFailed,
	} {
		if !isObservedRefusal(errs.E(code, "x")) {
			t.Errorf("code %s must settle as an observed refusal", code)
		}
	}
	if isUnobservable(errors.New("plain error")) {
		t.Error("plain errors are not kill outcomes")
	}
}
