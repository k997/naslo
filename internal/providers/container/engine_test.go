package container

// The engine-identity probe matrix (naslo-tp9 裁决腿):三值事实各自钉测
// —— podman 判别(banner 臂 / wire 方言臂,latch,typed
// CONTAINER_ENGINE_UNSUPPORTED)、探测失败(docker 在场拨不通,不
// latch,typed CONTAINER_RUNTIME_UNAVAILABLE,下一动词重探)、真 docker
// 绿(探一次,latch,动词照常)。注入腿逐字字节:kok probe 在案样本
// (testdata/podman-network-ls-array.json,tests/vm/build/
// podman-dialect-probe-20261007-090909.log 逐字)与本机真 docker 采样
// (dockerGreenVersion);podman 本机未装,正向形状全部以 kok 字节钉死,
// 不臆测输出(原则 9)。receipt 矩阵(scriptedRun)的绿探测默认应答由
// harness 提供;本文件的 probeRun 显式计数每条腿。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// podmanBannerLine is the kok probe banner line, verbatim testdata
// (tests/vm/build/podman-dialect-probe-20261007-090909.log line 2, byte-
// exact including the line ending — same posture as the array sample
// above: the discriminator samples live as pinned bytes in testdata/).
func podmanBannerLine(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "podman-banner.txt"))
	if err != nil {
		t.Fatalf("kok pinned banner sample unreadable: %v", err)
	}
	return b
}

// podmanArrayBytes is the kok dialect-leg answer, verbatim testdata
// (network ls --format json under the shim: a pretty JSON array, 563
// bytes, first byte '[' — the docker NDJSON stream never opens with '[').
func podmanArrayBytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "podman-network-ls-array.json"))
	if err != nil {
		t.Fatalf("kok pinned sample unreadable: %v", err)
	}
	return b
}

// probeRun is the engine-matrix seam: per-class scripted answers plus
// per-class call counts (the probe contract pins counts and latching).
// The dialect leg only ever accepts the zero-project probe argv — a
// deviating spawn panics (the call shape is part of the contract).
type probeRun struct {
	mu      sync.Mutex
	calls   map[string]int
	version func(call int) (executil.Result, error)
	netls   func(call int) (executil.Result, error)
	other   func(class string, call int) (executil.Result, error)
}

func newProbeRun() *probeRun { return &probeRun{calls: map[string]int{}} }

func (r *probeRun) Run(_ context.Context, class string, args, _ []string) (executil.Result, error) {
	r.mu.Lock()
	r.calls[class]++
	call := r.calls[class]
	r.mu.Unlock()
	switch class {
	case ClassVersion:
		if r.version != nil {
			return r.version(call)
		}
		return okRes(dockerGreenVersion), nil
	case ClassNetworkList:
		if !sameArgv(args, NetworkListArgs(engineProbeProject)) {
			panic("engine probe: network-ls spawned outside the zero-project probe argv")
		}
		if r.netls != nil {
			return r.netls(call)
		}
		return okRes(""), nil
	}
	if r.other != nil {
		return r.other(class, call)
	}
	panic("engine probe: unexpected non-probe class " + class)
}

func (r *probeRun) count(class string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[class]
}

func engineProvider(t *testing.T, run RunFunc) *Provider {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func requireEngineUnsupported(t *testing.T, err error, evidenceFragment string) {
	t.Helper()
	if err == nil {
		t.Fatal("verb proceeded on a non-docker engine, want the typed refusal")
	}
	if !errs.Is(err, CodeEngineUnsupported) {
		t.Fatalf("err = %v, want %s", err, CodeEngineUnsupported)
	}
	if IsRuntimeUnavailable(err) {
		t.Fatalf("podman refusal must never answer the probe-failure word: %v", err)
	}
	if evidenceFragment != "" {
		var e *errs.Error
		if !errors.As(err, &e) {
			t.Fatalf("err %T does not carry typed details: %v", err, err)
		}
		if got := e.Details["evidence"]; !strings.Contains(got, evidenceFragment) {
			t.Fatalf("evidence detail = %q, want it to contain %q", got, evidenceFragment)
		}
	}
}

func requireProbeFailure(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("verb proceeded while the engine probe failed, want RuntimeUnavailable")
	}
	if !IsRuntimeUnavailable(err) {
		t.Fatalf("err = %v, want the typed probe-failure degradation", err)
	}
	if errs.Is(err, CodeEngineUnsupported) {
		t.Fatalf("probe failure must never answer the podman word: %v", err)
	}
}

// Arm 1 — the shim banner on the version leg's stderr decides podman
// regardless of the exit code, latches, and never spawns the dialect leg
// or any lifecycle class.
func TestEngineGatePodmanBannerLatches(t *testing.T) {
	run := newProbeRun()
	podmanBanner := podmanBannerLine(t)
	run.version = func(int) (executil.Result, error) {
		return executil.Result{Stderr: podmanBanner}, nil
	}
	p := engineProvider(t, run.Run)
	ctx := context.Background()

	up, err := p.Up(ctx, matrixAppID)
	requireEngineUnsupported(t, err, "banner")
	if up.Known || up.Command != CmdUp || up.AppID != matrixAppID {
		t.Fatalf("up receipt = %+v, want the spec-refusal shape (Known=false, named leg)", up)
	}
	// The banner is decisive: the dialect leg and every lifecycle class
	// stayed unspawned.
	if got := run.count(ClassNetworkList); got != 0 {
		t.Fatalf("dialect leg spawned %d times on a banner identification, want 0", got)
	}
	if got := run.count(ClassComposePs); got != 0 {
		t.Fatalf("ps spawned %d times behind a podman refusal, want 0", got)
	}
	// Latched: the second verb refuses without re-probing.
	if _, err := p.Ps(ctx, matrixAppID); !errs.Is(err, CodeEngineUnsupported) {
		t.Fatalf("second verb err = %v, want the latched refusal", err)
	}
	if got := run.count(ClassVersion); got != 1 {
		t.Fatalf("version probe ran %d times across two verbs, want 1 (latched)", got)
	}
}

// Arm 2 — a silenced banner still answers the wire dialect: the kok
// pretty-array bytes (verbatim testdata) refuse with the array evidence.
func TestEngineGatePodmanWireDialectArray(t *testing.T) {
	run := newProbeRun()
	run.netls = func(int) (executil.Result, error) { return okRes(string(podmanArrayBytes(t))), nil }
	p := engineProvider(t, run.Run)
	ctx := context.Background()

	ps, psErr := p.Ps(ctx, matrixAppID)
	requireEngineUnsupported(t, psErr, "JSON array")
	if ps.Known || ps.Command != CmdPs {
		t.Fatalf("ps receipt = %+v, want the spec-refusal shape", ps)
	}
	if got := run.count(ClassVersion); got != 1 {
		t.Fatalf("version probe ran %d times, want 1", got)
	}
	// Latched across verbs and leg kinds (the isolation face too).
	if _, err := p.AppNetworkSubnets(ctx, matrixAppID); !errs.Is(err, CodeEngineUnsupported) {
		t.Fatalf("AppNetworkSubnets err = %v, want the latched refusal", err)
	}
	if got := run.count(ClassNetworkList); got != 1 {
		t.Fatalf("network-ls ran %d times across two verbs, want 1 (latched)", got)
	}
}

// Arm 2, empty set — the kok empty-set fact (3 bytes, not the docker 0):
// a JSON-array answer of the only 3-byte shape still opens with '['.
func TestEngineGatePodmanWireDialectEmptySet(t *testing.T) {
	run := newProbeRun()
	run.netls = func(int) (executil.Result, error) { return okRes("[]\n"), nil }
	p := engineProvider(t, run.Run)
	down, downErr := p.Down(context.Background(), matrixAppID)
	requireEngineUnsupported(t, downErr, "3 bytes")
	if down.Known || down.Command != CmdDown {
		t.Fatalf("down receipt = %+v, want the spec-refusal shape", down)
	}
}

// Green — real docker bytes (this host's sample) pass both legs; the probe
// runs exactly once and every later verb proceeds without re-probing.
func TestEngineGateDockerGreenProceedsAndLatches(t *testing.T) {
	run := newProbeRun()
	run.other = func(string, int) (executil.Result, error) {
		return okRes(psLine("api", "running", "", 0)), nil
	}
	p := engineProvider(t, run.Run)
	ctx := context.Background()

	ps, err := p.Ps(ctx, matrixAppID)
	if err != nil || !ps.Known {
		t.Fatalf("ps on a docker-green engine = %+v (%v), want success", ps, err)
	}
	if _, err := p.Ps(ctx, matrixAppID); err != nil {
		t.Fatalf("second ps: %v", err)
	}
	if got := run.count(ClassVersion); got != 1 {
		t.Fatalf("version probe ran %d times across two green verbs, want 1", got)
	}
	if got := run.count(ClassNetworkList); got != 1 {
		t.Fatalf("dialect leg ran %d times across two green verbs, want 1", got)
	}
}

// The probe failure (docker present, daemon unreachable) and the podman
// identification are DIFFERENT typed facts: the failure answers
// CONTAINER_RUNTIME_UNAVAILABLE, does NOT latch, and the next verb
// re-probes into green.
func TestEngineGateProbeFailureNotLatched(t *testing.T) {
	run := newProbeRun()
	run.version = func(call int) (executil.Result, error) {
		if call == 1 {
			return exitRes(1, "", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock"), nil
		}
		return okRes(dockerGreenVersion), nil
	}
	run.other = func(string, int) (executil.Result, error) {
		return okRes(psLine("api", "running", "", 0)), nil
	}
	p := engineProvider(t, run.Run)
	ctx := context.Background()

	_, err := p.Ps(ctx, matrixAppID)
	requireProbeFailure(t, err)
	if got := run.count(ClassNetworkList); got != 0 {
		t.Fatalf("dialect leg spawned behind a failed version leg, want 0, got %d", got)
	}
	ps, err := p.Ps(ctx, matrixAppID)
	if err != nil || !ps.Known {
		t.Fatalf("ps after the daemon came up = %+v (%v), want success (the failure was not latched)", ps, err)
	}
	if got := run.count(ClassVersion); got != 2 {
		t.Fatalf("version probe ran %d times, want 2 (the failed probe re-ran)", got)
	}
}

// A run-level kill of the probe leg is the same probe-failure fact
// (uncached, retryable), never an engine verdict.
func TestEngineGateProbeRunErrorUncached(t *testing.T) {
	run := newProbeRun()
	run.version = func(call int) (executil.Result, error) {
		if call == 1 {
			return executil.Result{}, timeoutErr()
		}
		return okRes(dockerGreenVersion), nil
	}
	run.other = func(string, int) (executil.Result, error) {
		return okRes(psLine("api", "running", "", 0)), nil
	}
	p := engineProvider(t, run.Run)
	ctx := context.Background()
	_, logsErr := p.Logs(ctx, matrixAppID, "", 10)
	requireProbeFailure(t, logsErr)
	if _, err := p.Logs(ctx, matrixAppID, "", 10); err != nil {
		t.Fatalf("logs after the probe healed = %v, want success", err)
	}
}

// The banner outranks a non-zero exit: a shim that also fails the version
// leg is identified, not degraded. Both streams are scanned — the kok
// probe logs record the banner verbatim but not its stream, so the
// discriminator matches either (the stream is not an in-evidence fact).
func TestEngineGateBannerBeatsExitCode(t *testing.T) {
	t.Run("banner on stderr", func(t *testing.T) {
		run := newProbeRun()
		banner := podmanBannerLine(t)
		run.version = func(int) (executil.Result, error) {
			return exitRes(125, "", string(banner)), nil
		}
		p := engineProvider(t, run.Run)
		_, err := p.Ps(context.Background(), matrixAppID)
		requireEngineUnsupported(t, err, "banner")
	})
	t.Run("banner on stdout", func(t *testing.T) {
		run := newProbeRun()
		banner := podmanBannerLine(t)
		run.version = func(int) (executil.Result, error) {
			return exitRes(0, string(banner), ""), nil
		}
		p := engineProvider(t, run.Run)
		_, err := p.Down(context.Background(), matrixAppID)
		requireEngineUnsupported(t, err, "banner")
	})
}

// Logs input bounds still refuse before ANY spawn — even the probe is a
// spawn (the gate sits behind the input validation).
func TestEngineGateBehindInputBounds(t *testing.T) {
	run := newProbeRun()
	p := engineProvider(t, run.Run)
	if _, err := p.Logs(context.Background(), matrixAppID, "", 0); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("tail 0 err = %v, want SCHEMA_INVALID", err)
	}
	if got := run.count(ClassVersion); got != 0 {
		t.Fatalf("invalid input spawned %d probe legs, want 0", got)
	}
}

// The pure dialect/version classifiers, pinned byte-for-byte: the kok
// array never reads as docker NDJSON, the docker empty set and NDJSON row
// stay green, and the version line bounds hold.
func TestNetworkWireDialectAndVersionLine(t *testing.T) {
	if d := networkWireDialect(podmanArrayBytes(t)); d != wireArray {
		t.Fatalf("kok array dialect = %v, want wireArray", d)
	}
	if d := networkWireDialect([]byte("[]\n")); d != wireArray {
		t.Fatalf("empty-set array dialect = %v, want wireArray", d)
	}
	if d := networkWireDialect(nil); d != wireNDJSON {
		t.Fatalf("docker empty set dialect = %v, want wireNDJSON", d)
	}
	if _, err := parseNetworkList(podmanArrayBytes(t), engineProbeProject); err == nil {
		t.Fatal("the podman array parsed as docker NDJSON — the parse face must refuse it")
	}
	goodRow := `{"name":"nas-0000000000000000_app","labels":"com.docker.compose.project=nas-0000000000000000"}`
	if d := networkWireDialect([]byte(goodRow + "\n")); d != wireNDJSON {
		t.Fatalf("docker NDJSON row dialect = %v, want wireNDJSON", d)
	}
	if d := networkWireDialect([]byte("garbage\n")); d != wireUnreadable {
		t.Fatalf("garbage dialect = %v, want wireUnreadable (a probe failure, not an identity)", d)
	}
	for _, v := range []string{"29.2.1", "27.0.0-dev", "20.10.7+azure"} {
		if got := versionLine([]byte(v + "\n")); got != v {
			t.Fatalf("versionLine(%q) = %q", v+"\n", got)
		}
	}
	for _, bad := range []string{"", " ", "1.2.3\n4.5.6", strings.Repeat("a", 65)} {
		if versionLine([]byte(bad)) != "" {
			t.Fatalf("versionLine(%q) accepted", bad)
		}
	}
}

// The exported assembly face against the REAL registered classes (this
// host runs a true docker): the startup-log fact is EngineDocker.
func TestProbeEngineIdentityRealDocker(t *testing.T) {
	needDaemon(t)
	id, err := ProbeEngineIdentity(context.Background(), dockerBin, nil)
	if err != nil {
		t.Fatalf("ProbeEngineIdentity: %v", err)
	}
	if id != EngineDocker {
		t.Fatalf("identity = %q, want %q", id, EngineDocker)
	}
}
