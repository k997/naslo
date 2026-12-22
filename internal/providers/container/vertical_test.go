package container

// The REAL-docker vertical slice + real-arm matrix (naslo-6xx.1 验收):
// every leg here runs TRUE child processes through the registered classes
// (docs/lessons/concurrency.md §3: fake injection cannot expose
// classification errors). Gated on the docker binary, a reachable daemon
// (the version class probe) and the locally cached alpine image — a
// network-free host skips with a recorded reason (t.Skip 登记), the pure
// legs (naming/argv/matrix) are unaffected.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/executil"
	"naslo/internal/testutil"
)

const (
	verticalImage     = "alpine:latest"
	verticalLogMarker = "naslo-vertical-marker"
)

func writeVerticalCompose(t *testing.T, appID string) Spec {
	t.Helper()
	dir := t.TempDir()
	// 竖切会话标记(naslo-d64h):compose -f 的 working_dir 就是本目录,被
	// 杀会话遗留的栈凭它可证明回收(下一轮 needDaemon 的孤儿清点)。
	testutil.MarkVerticalSession(t, dir)
	file := filepath.Join(dir, "docker-compose.yml")
	// web carries NO healthcheck declaration on purpose — the honest
	// "none" acceptance; api declares a trivial always-passing check.
	content := fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sh", "-c", "echo %s; sleep 600"]
  api:
    image: %s
    command: ["sleep", "600"]
    healthcheck:
      test: ["CMD-SHELL", "exit 0"]
      interval: 1s
      timeout: 1s
      retries: 5
`, verticalImage, verticalLogMarker, verticalImage)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Spec{AppID: appID, ComposeFile: file}
}

func verticalProvider(t *testing.T, reg *MapRegistry, run RunFunc) *Provider {
	t.Helper()
	p, err := New(Config{Bin: dockerBin, Registry: reg, Run: run})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func needVerticalImage(t *testing.T) {
	t.Helper()
	needImage(t, verticalImage)
}

// TestVerticalSliceRealDocker: the full chain on real subprocesses —
// up → ps (state + health three-value) → logs → down, then the down
// 幂性 (second down answers a clean Known=true, never an error).
func TestVerticalSliceRealDocker(t *testing.T) {
	needVerticalImage(t)
	ctx := context.Background()
	appID := "naslo-vertical-app"
	reg := NewMapRegistry()
	if err := reg.Register(writeVerticalCompose(t, appID)); err != nil {
		t.Fatal(err)
	}
	p := verticalProvider(t, reg, realRun)

	t.Cleanup(func() {
		// Best-effort teardown of the temp project (the slice asserts its
		// own downs; this covers earlier exits).
		r, err := p.Down(context.Background(), appID)
		if err != nil {
			t.Logf("cleanup down: %v (parked=%v)", err, r.Parked)
		}
	})

	// up: success settles on the ps read-back — services RUNNING.
	up, err := p.Up(ctx, appID)
	if err != nil {
		t.Fatalf("up: %v", err)
	}
	if !up.Known || up.Parked {
		t.Fatalf("up receipt = %+v, want Known=true", up)
	}
	// The isolation gate consumes the engine's actual project bridge and
	// IPAM read-back, not the compose declaration. Exercise that same provider
	// face against the real Docker daemon before continuing the lifecycle.
	subnets, err := p.AppNetworkSubnets(ctx, appID)
	if err != nil {
		t.Fatalf("AppNetworkSubnets after up: %v", err)
	}
	if len(subnets) == 0 {
		t.Fatal("AppNetworkSubnets returned no engine-observed project subnets")
	}
	if len(up.Observed) != 2 {
		t.Fatalf("up read-back listed %d services, want 2: %+v", len(up.Observed), up.Observed)
	}
	byName := map[string]ServiceState{}
	for _, s := range up.Observed {
		byName[s.Service] = s
	}
	for _, svc := range []string{"web", "api"} {
		if s := byName[svc]; s.State != "running" {
			t.Fatalf("service %s state = %q, want running", svc, s.State)
		}
	}

	// ps: authoritative state, container names riding the derived project.
	ps, err := p.Ps(ctx, appID)
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	if !ps.Known {
		t.Fatalf("ps receipt = %+v", ps)
	}
	project := ProjectName(appID)
	for _, s := range ps.Observed {
		if !strings.HasPrefix(s.Container, project+"-") {
			t.Fatalf("container %q does not ride the derived project %q", s.Container, project)
		}
	}

	// health: the engine's declared facts, presented verbatim. api's
	// declared probe reaches healthy (1s interval; poll the read-back),
	// web has NO HEALTHCHECK and stays the honest "none" throughout.
	deadline := time.Now().Add(40 * time.Second)
	var lastReceipt Receipt[[]ServiceHealth]
	for {
		h, err := p.Health(ctx, appID)
		if err != nil {
			t.Fatalf("health: %v", err)
		}
		lastReceipt = h
		if !h.Known {
			t.Fatalf("health receipt unprovable on a live project: %+v", h)
		}
		status := map[string]string{}
		for _, s := range h.Observed {
			status[s.Service] = s.Health
		}
		if status["web"] != HealthNone {
			t.Fatalf("service web (no HEALTHCHECK declared) = %q, want honest %q", status["web"], HealthNone)
		}
		if status["api"] == HealthHealthy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("api never reached healthy: %+v", lastReceipt.Observed)
		}
		time.Sleep(time.Second)
	}

	// logs: bounded tail of the whole project carries the echo marker.
	logs, err := p.Logs(ctx, appID, "", 200)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if !logs.Known {
		t.Fatalf("logs receipt = %+v", logs)
	}
	if !strings.Contains(logs.Observed, verticalLogMarker) {
		t.Fatalf("logs tail does not contain the marker:\n%s", logs.Observed)
	}

	// down: removes the project (proven by the ps read-back).
	down, err := p.Down(ctx, appID)
	if err != nil {
		t.Fatalf("down: %v", err)
	}
	if !down.Known || len(down.Observed) != 0 {
		t.Fatalf("down receipt = %+v, want Known=true, observed empty", down)
	}

	// down 幂性: the second down on the absent project is a clean
	// Known=true success (observed absence), never an error.
	down2, err := p.Down(ctx, appID)
	if err != nil {
		t.Fatalf("second down must be idempotent, got: %v", err)
	}
	if !down2.Known || down2.Parked || len(down2.Observed) != 0 {
		t.Fatalf("second down receipt = %+v, want Known=true Parked=false observed empty", down2)
	}

	// The engine's authoritative view after teardown: zero services.
	ps2, err := p.Ps(ctx, appID)
	if err != nil {
		t.Fatalf("ps after down: %v", err)
	}
	if !ps2.Known || len(ps2.Observed) != 0 {
		t.Fatalf("ps after down = %+v, want Known=true empty", ps2.Observed)
	}
}

// routingRun sends the first N real invocations of each class to the
// 1ns-deadline docker class (a REAL child killed by a real deadline — the
// same EXEC_TIMEOUT classification production produces), then lets the
// class run for real. Every cell of the real-arm matrix is therefore a
// genuine subprocess leg, never a fake.
type routingRun struct {
	mu           sync.Mutex
	timeoutCount map[string]int
	calls        map[string]int
}

func (r *routingRun) Run(ctx context.Context, class string, args, env []string) (executil.Result, error) {
	r.mu.Lock()
	r.calls[class]++
	if r.calls[class] <= r.timeoutCount[class] {
		class = testTimeoutClass
	}
	r.mu.Unlock()
	return executil.Run(ctx, class, args, env)
}

const testTimeoutClass = "test.docker-timeout"

// TestRealDockerReceiptMatrix runs the same four arms per command as the
// injection matrix, on real docker subprocesses.
func TestRealDockerReceiptMatrix(t *testing.T) {
	needVerticalImage(t)
	ctx := context.Background()
	appID := "naslo-matrix-app"
	reg := NewMapRegistry()
	if err := reg.Register(writeVerticalCompose(t, appID)); err != nil {
		t.Fatal(err)
	}

	// Real bring-up (unrouted) so the read/adjudication legs have data.
	setup := verticalProvider(t, reg, realRun)
	r, err := setup.Up(ctx, appID)
	if err != nil || !r.Known {
		t.Skipf("docker daemon cannot run %s through this provider: %v", verticalImage, err)
	}
	t.Cleanup(func() {
		if _, err := setup.Down(context.Background(), appID); err != nil {
			t.Logf("cleanup down: %v", err)
		}
	})

	runCell := func(t *testing.T, cmd string, timeouts map[string]int) (Receipt[[]ServiceState], *MemoryPark) {
		t.Helper()
		park := &MemoryPark{}
		route := &routingRun{timeoutCount: timeouts, calls: map[string]int{}}
		p := verticalProvider(t, reg, route.Run)
		p.park = park
		var rc Receipt[[]ServiceState]
		var err error
		switch cmd {
		case CmdUp:
			rc, err = p.Up(ctx, appID)
		case CmdDown:
			rc, err = p.Down(ctx, appID)
		case CmdPs:
			rc, err = p.Ps(ctx, appID)
		case CmdLogs:
			var lr Receipt[string]
			lr, err = p.Logs(ctx, appID, "", 100)
			rc = Receipt[[]ServiceState]{Command: lr.Command, AppID: lr.AppID, Known: lr.Known,
				Redriven: lr.Redriven, Adjudicated: lr.Adjudicated, Parked: lr.Parked}
		case CmdHealth:
			var hr Receipt[[]ServiceHealth]
			hr, err = p.Health(ctx, appID)
			rc = Receipt[[]ServiceState]{Command: hr.Command, AppID: hr.AppID, Known: hr.Known,
				Redriven: hr.Redriven, Adjudicated: hr.Adjudicated, Parked: hr.Parked}
		default:
			t.Fatalf("unknown command %q", cmd)
		}
		rc.Err = err
		if err != nil && !IsRuntimeUnavailable(err) {
			t.Fatalf("%s: unexpected err = %v", cmd, err)
		}
		return rc, park
	}

	t.Run("up", func(t *testing.T) {
		t.Run("success", func(t *testing.T) {
			rc, _ := runCell(t, CmdUp, nil)
			if !rc.Known || rc.Err != nil {
				t.Fatalf("receipt = %+v", rc)
			}
		})
		t.Run("known_false_timeout_redrive", func(t *testing.T) {
			// First up call is killed by a real 1ns deadline, the re-send
			// runs for real; the ps read-back settles it.
			rc, _ := runCell(t, CmdUp, map[string]int{ClassComposeUp: 1})
			if !rc.Known || rc.Redriven != 1 {
				t.Fatalf("receipt = %+v, want Known=true Redriven=1", rc)
			}
		})
		t.Run("adjudicated", func(t *testing.T) {
			// Both up re-sends die on real deadlines; the live project's
			// authoritative ps (real) proves the target state.
			rc, _ := runCell(t, CmdUp, map[string]int{ClassComposeUp: 2})
			if !rc.Known || !rc.Adjudicated {
				t.Fatalf("receipt = %+v, want Known=true Adjudicated=true", rc)
			}
		})
		t.Run("unprovable_parks", func(t *testing.T) {
			rc, park := runCell(t, CmdUp, map[string]int{ClassComposeUp: 2, ClassComposePs: 1})
			if rc.Known || !rc.Parked || !IsRuntimeUnavailable(rc.Err) {
				t.Fatalf("receipt = %+v, want Known=false Parked=true RuntimeUnavailable", rc)
			}
			if len(park.Pending()) != 1 {
				t.Fatalf("parked set = %+v", park.Pending())
			}
		})
	})

	t.Run("ps", func(t *testing.T) {
		rc, _ := runCell(t, CmdPs, nil)
		if !rc.Known || rc.Err != nil || len(rc.Observed) != 2 {
			t.Fatalf("ps success = %+v", rc)
		}
		rc, _ = runCell(t, CmdPs, map[string]int{ClassComposePs: 1})
		if !rc.Known || rc.Redriven != 1 {
			t.Fatalf("ps redrive = %+v", rc)
		}
		rc, _ = runCell(t, CmdPs, map[string]int{ClassComposePs: 2})
		if !rc.Known || !rc.Adjudicated {
			t.Fatalf("ps adjudicated = %+v", rc)
		}
		rc, park := runCell(t, CmdPs, map[string]int{ClassComposePs: 3})
		if rc.Known || !rc.Parked || !IsRuntimeUnavailable(rc.Err) || len(park.Pending()) != 1 {
			t.Fatalf("ps park = %+v parked=%+v", rc, park.Pending())
		}
	})

	t.Run("logs", func(t *testing.T) {
		rc, _ := runCell(t, CmdLogs, map[string]int{ClassComposeLogs: 1})
		if !rc.Known || rc.Redriven != 1 {
			t.Fatalf("logs redrive = %+v", rc)
		}
		rc, _ = runCell(t, CmdLogs, map[string]int{ClassComposeLogs: 2})
		if !rc.Known || !rc.Adjudicated {
			t.Fatalf("logs adjudicated = %+v", rc)
		}
		rc, park := runCell(t, CmdLogs, map[string]int{ClassComposeLogs: 3})
		if rc.Known || !rc.Parked || !IsRuntimeUnavailable(rc.Err) || len(park.Pending()) != 1 {
			t.Fatalf("logs park = %+v", rc)
		}
	})

	t.Run("health", func(t *testing.T) {
		rc, _ := runCell(t, CmdHealth, map[string]int{ClassInspectHealth: 2})
		if !rc.Known || !rc.Adjudicated {
			t.Fatalf("health adjudicated = %+v", rc)
		}
		rc, park := runCell(t, CmdHealth, map[string]int{ClassInspectHealth: 3})
		if rc.Known || !rc.Parked || !IsRuntimeUnavailable(rc.Err) || len(park.Pending()) == 0 {
			t.Fatalf("health park = %+v", rc)
		}
	})

	t.Run("down", func(t *testing.T) {
		// down mutates the shared project, so it runs LAST.
		rc, _ := runCell(t, CmdDown, map[string]int{ClassComposeDown: 1})
		if !rc.Known || rc.Redriven != 1 {
			t.Fatalf("down redrive = %+v", rc)
		}
		rc, _ = runCell(t, CmdDown, map[string]int{ClassComposeDown: 2, ClassComposePs: 0})
		if !rc.Known {
			t.Fatalf("down adjudicated = %+v", rc)
		}
	})
}

// TestVerticalUpgradeRealDocker 钉升级两腿的真实引擎竖切(naslo-4kl):
// pull(exit 0,采证 ClassComposePull 注)→ up 收敛,结局以 ps 读回证明;
// 不可解镜像的 pull 是已观察确定失败(Known=true + ExitError),收敛腿
// 绝不运行(项目原样);pull 失败不重试。成功臂需要 registry 可达
// (pull 总是问 registry);失败臂离线同形(不可解与不可达同是 exit 1
// 的已观察失败,断言不区分原因)。
func TestVerticalUpgradeRealDocker(t *testing.T) {
	needDocker(t)
	needDaemon(t)
	needVerticalImage(t)
	ctx := context.Background()

	// registry 可达门(成功臂前提;离线主机 skip 登记,失败臂不受影响)。
	if out, err := exec.Command(dockerBin, "pull", "-q", verticalImage).Output(); err != nil {
		t.Skipf("registry unreachable (pull probe: %v), the upgrade success arm needs it", err)
	} else {
		_ = out
	}

	t.Run("success arm", func(t *testing.T) {
		appID := "naslo-vertical-upgrade"
		reg := NewMapRegistry()
		if err := reg.Register(writeVerticalCompose(t, appID)); err != nil {
			t.Fatal(err)
		}
		p := verticalProvider(t, reg, realRun)
		t.Cleanup(func() {
			if _, err := p.Down(context.Background(), appID); err != nil {
				t.Logf("cleanup down: %v", err)
			}
		})
		if _, err := p.Up(ctx, appID); err != nil {
			t.Fatalf("up: %v", err)
		}
		// pull+收敛:镜像 digest 未变的世界,读回仍是两服务 running
		// (收据声明的是"项目在当前镜像下收敛",不是"镜像已更新到 X")。
		r, err := p.Upgrade(ctx, appID)
		if err != nil {
			t.Fatalf("upgrade: %v (receipt=%+v)", err, r)
		}
		if !r.Known || r.Parked || r.Command != CmdUpgrade {
			t.Fatalf("upgrade receipt = %+v, want Known=true %s", r, CmdUpgrade)
		}
		if len(r.Observed) != 2 {
			t.Fatalf("upgrade read-back listed %d services, want 2: %+v", len(r.Observed), r.Observed)
		}
		for _, s := range r.Observed {
			if s.State != "running" {
				t.Fatalf("service %s state = %q after upgrade, want running", s.Service, s.State)
			}
		}
		// 写后必观察:独立 ps 腿复核升级后的世界。
		ps, err := p.Ps(ctx, appID)
		if err != nil || !ps.Known || len(ps.Observed) != 2 {
			t.Fatalf("ps after upgrade = %+v (%v), want two proven services", ps, err)
		}
	})

	t.Run("definite pull failure short-circuits", func(t *testing.T) {
		appID := "naslo-vertical-upgrade-fail"
		dir := t.TempDir()
		// 竖切会话标记(naslo-d64h):同 writeVerticalCompose,pull 失败腿
		// 也可能遗留 compose 网络面。
		testutil.MarkVerticalSession(t, dir)
		file := filepath.Join(dir, "docker-compose.yml")
		content := "services:\n  web:\n    image: naslo-nonexistent-image-xyz:latest\n" +
			"    command: [\"sleep\", \"60\"]\n"
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		reg := NewMapRegistry()
		if err := reg.Register(Spec{AppID: appID, ComposeFile: file}); err != nil {
			t.Fatal(err)
		}
		p := verticalProvider(t, reg, realRun)
		t.Cleanup(func() {
			if _, err := p.Down(context.Background(), appID); err != nil {
				t.Logf("cleanup down: %v", err)
			}
		})
		r, err := p.Upgrade(ctx, appID)
		if err == nil {
			t.Fatalf("upgrade on an unresolvable image = %+v, want the observed definite failure", r)
		}
		if !r.Known || r.Parked {
			t.Fatalf("receipt = %+v, want Known=true (exit 1 是已观察结局,不是不可证)", r)
		}
		exitErr, ok := AsExitError(err)
		if !ok || exitErr.Code == 0 {
			t.Fatalf("err = %v, want the verbatim ExitError", err)
		}
		// 短路证据:收敛腿从未运行——ps 读回零服务(项目原样,升级绝不
		// 带伤前进)。
		ps, pserr := p.Ps(ctx, appID)
		if pserr != nil || !ps.Known || len(ps.Observed) != 0 {
			t.Fatalf("ps after refused upgrade = %+v (%v), want the untouched absent project", ps, pserr)
		}
	})
}
