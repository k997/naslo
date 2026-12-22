package container

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func TestNewValidatesWiring(t *testing.T) {
	reg := NewMapRegistry()
	cases := []struct {
		name string
		cfg  Config
		code errs.Code
	}{
		{"empty bin", Config{Registry: reg}, errs.CodeSchemaInvalid},
		{"relative bin", Config{Bin: "docker", Registry: reg}, errs.CodeSchemaInvalid},
		{"nil registry", Config{Bin: "/usr/bin/docker"}, errs.CodeDependencyBlocked},
		{"below-sentinel redrive", Config{Bin: "/usr/bin/docker", Registry: reg, MaxRedrive: intPtr(-1)}, errs.CodeSchemaInvalid},
		{"over-cap redrive", Config{Bin: "/usr/bin/docker", Registry: reg, MaxRedrive: intPtr(5)}, errs.CodeSchemaInvalid},
		{"non-whitelisted env key", Config{Bin: "/usr/bin/docker", Registry: reg,
			Env: map[string]string{"DOCKER_API_TOKEN": "x"}}, errs.CodeSchemaInvalid},
		{"NUL in env value", Config{Bin: "/usr/bin/docker", Registry: reg,
			Env: map[string]string{envDockerHost: "unix:/a\x00b"}}, errs.CodeSchemaInvalid},
	}
	for _, c := range cases {
		_, err := New(c.cfg)
		if !errs.Is(err, c.code) {
			t.Errorf("%s: New err = %v, want %s", c.name, err, c.code)
		}
	}
	// The happy wiring.
	if _, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Env: map[string]string{envDockerHost: "unix:///run/docker.sock"}}); err != nil {
		t.Fatalf("happy wiring: %v", err)
	}
}

func intPtr(v int) *int { return &v }

func TestSpecValidate(t *testing.T) {
	good := Spec{AppID: "app", ComposeFile: "/srv/a/docker-compose.yml"}
	if err := good.Validate(); err != nil {
		t.Fatalf("canonical spec: %v", err)
	}
	bad := []Spec{
		{AppID: "", ComposeFile: "/a.yml"},
		{AppID: strings.Repeat("x", 257), ComposeFile: "/a.yml"},
		{AppID: "a\x00b", ComposeFile: "/a.yml"},
		{AppID: "app", ComposeFile: ""},
		{AppID: "app", ComposeFile: "relative.yml"},
		{AppID: "app", ComposeFile: "-f"},
		{AppID: "app", ComposeFile: "/a\x00b.yml"},
		{AppID: "app", ComposeFile: "/" + strings.Repeat("a", 4096)},
	}
	for _, s := range bad {
		if err := s.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("spec %+v accepted: %v", s, err)
		}
	}
}

func TestMapRegistryRegisterLookup(t *testing.T) {
	m := NewMapRegistry()
	if err := m.Register(Spec{AppID: "a", ComposeFile: "relative.yml"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative compose file accepted: %v", err)
	}
	if err := m.Register(Spec{AppID: "a", ComposeFile: "/srv/a.yml"}); err != nil {
		t.Fatal(err)
	}
	if s, ok, err := m.Lookup(context.Background(), "a"); err != nil || !ok || s.ComposeFile != "/srv/a.yml" {
		t.Fatalf("lookup = %+v ok=%v", s, ok)
	}
	if _, ok, err := m.Lookup(context.Background(), "missing"); err != nil || ok {
		t.Fatal("unknown app resolved")
	}
}

// Unknown apps answer typed NOT_FOUND with ZERO invocations (fail-closed
// before any spawn).
func TestUnknownAppNeverSpawns(t *testing.T) {
	calls := 0
	run := func(context.Context, string, []string, []string) (executil.Result, error) {
		calls++
		return executil.Result{}, nil
	}
	reg := NewMapRegistry()
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := p.Up(ctx, "ghost"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Up ghost err = %v, want NOT_FOUND", err)
	}
	if _, err := p.Down(ctx, "ghost"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Down ghost err = %v, want NOT_FOUND", err)
	}
	if _, err := p.Ps(ctx, "ghost"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Ps ghost err = %v, want NOT_FOUND", err)
	}
	if _, err := p.Logs(ctx, "ghost", "", 10); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Logs ghost err = %v, want NOT_FOUND", err)
	}
	if _, err := p.Health(ctx, "ghost"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Health ghost err = %v, want NOT_FOUND", err)
	}
	if calls != 0 {
		t.Fatalf("unregistered app spawned %d invocations, want 0", calls)
	}
}

func TestLogsInputBounds(t *testing.T) {
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: "a", ComposeFile: "/srv/a.yml"}); err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg,
		Run: func(context.Context, string, []string, []string) (executil.Result, error) {
			t.Fatal("invalid input must not spawn")
			return executil.Result{}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tail := range []int{0, -1, 10001} {
		if _, err := p.Logs(ctx, "a", "", tail); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("tail %d accepted: %v", tail, err)
		}
	}
	for _, svc := range []string{"UPPER", "bad svc", "-f"} {
		if _, err := p.Logs(ctx, "a", svc, 10); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("service %q accepted: %v", svc, err)
		}
	}
}

func TestParseServiceLines(t *testing.T) {
	line := `{"ID":"x","Name":"nas-0000000000000000-api-1","Image":"alpine:latest","Project":"nas-0000000000000000","Service":"api","State":"running","Health":"","ExitCode":0}`
	states, err := parseServiceLines([]byte(line + "\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].Service != "api" || states[0].State != "running" {
		t.Fatalf("parsed = %+v", states)
	}
	if states, err := parseServiceLines(nil); err != nil || len(states) != 0 {
		t.Fatalf("empty ps output = %+v err=%v, want empty list", states, err)
	}
	if _, err := parseServiceLines([]byte("not json")); err == nil {
		t.Fatal("garbage accepted")
	}
	if _, err := parseServiceLines([]byte(`{"ID":"x"}`)); err == nil {
		t.Fatal("entry without service/container identity accepted")
	}
}

func TestParseHealthStatus(t *testing.T) {
	cases := []struct {
		stdout string
		want   string
		ok     bool
	}{
		{"null\n", HealthNone, true}, // 无 HEALTHCHECK 声明:如实 none
		{"null", HealthNone, true},   //
		{`{"Status":"healthy"}`, HealthHealthy, true},
		{`{"Status":"unhealthy","FailingStreak":2}`, HealthUnhealthy, true},
		{`{"Status":"starting"}`, HealthStarting, true},
		{`{"Status":"great"}`, "", false}, // 词表外状态不可折叠
		{``, "", false},                   // 空回执不是 "none"
		{`{"Status":""}`, "", false},      // 空 Status 不可证
		{"not json", "", false},
		{`[{"Status":"healthy"}]`, "", false}, // 数组形状非本类输出
	}
	for _, c := range cases {
		got, err := parseHealthStatus([]byte(c.stdout))
		if c.ok {
			if err != nil || got != c.want {
				t.Errorf("parseHealthStatus(%q) = %q, %v; want %q, nil", c.stdout, got, err, c.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("parseHealthStatus(%q) = %q, want refusal", c.stdout, got)
		}
	}
}

// The enumeration leg is itself a settle leg: an unobservable ps listing
// parks the whole health read (不静默丢弃).
func TestHealthEnumerationUnobservableParks(t *testing.T) {
	s := &scriptedRun{steps: []step{
		{ClassComposePs, executil.Result{}, timeoutErr()},
		{ClassComposePs, executil.Result{}, timeoutErr()},
		{ClassComposePs, executil.Result{}, timeoutErr()},
	}}
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/a.yml"}); err != nil {
		t.Fatal(err)
	}
	park := &MemoryPark{}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: s.Run, Park: park})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Health(context.Background(), matrixAppID)
	if !IsRuntimeUnavailable(err) {
		t.Fatalf("err = %v, want RuntimeUnavailable", err)
	}
	s.assertConsumed(t)
	if r.Known || !r.Parked {
		t.Fatalf("receipt = %+v, want Known=false Parked=true", r)
	}
	if got := park.Pending(); len(got) != 1 || got[0].Command != CmdHealth {
		t.Fatalf("parked = %+v", got)
	}
}

// MaxRedrive 0: the same leg is NOT re-sent; the Observe arm adjudicates.
func TestMaxRedriveZeroGoesStraightToAdjudication(t *testing.T) {
	s := &scriptedRun{steps: []step{
		{ClassComposePs, executil.Result{}, timeoutErr()},
		{ClassComposePs, okRes(psLine("api", "running", "", 0)), nil}, // the adjudication re-read
	}}
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/a.yml"}); err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: s.Run, MaxRedrive: intPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Ps(context.Background(), matrixAppID)
	if err != nil {
		t.Fatal(err)
	}
	s.assertConsumed(t)
	if !r.Known || !r.Adjudicated || r.Redriven != 0 {
		t.Fatalf("receipt = %+v, want Known=true Adjudicated=true Redriven=0", r)
	}
}

func TestRuntimeUnavailableWireShape(t *testing.T) {
	err := RuntimeUnavailable("test: leg unobservable")
	if !IsRuntimeUnavailable(err) {
		t.Fatal("IsRuntimeUnavailable false on its own constructor")
	}
	if !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("typed error must carry the wire code through Unwrap: %v", err)
	}
	if got := CodeRuntimeUnavailable.HTTPStatus(); got != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", got, http.StatusServiceUnavailable)
	}
	if got := CodeRuntimeUnavailable.RetryClass(); got != errs.RetryRead {
		t.Fatalf("retry class = %q, want %q", got, errs.RetryRead)
	}
	if IsRuntimeUnavailable(errors.New("plain")) {
		t.Fatal("plain errors are not RuntimeUnavailable")
	}
}

// The env wiring: Config.Env renders the whitelisted key into the exact
// env slice handed to EVERY class invocation (the minimal explicit env) —
// the engine-identity probe legs (engine.go) included: the probe must
// reach the same DOCKER_HOST daemon the verbs will drive.
func TestProviderEnvRendering(t *testing.T) {
	var seen [][]string
	run := func(_ context.Context, class string, _, env []string) (executil.Result, error) {
		seen = append(seen, env)
		switch class {
		case ClassVersion, ClassNetworkList:
			// the engine-identity probe legs (green defaults)
			if class == ClassVersion {
				return okRes(dockerGreenVersion), nil
			}
			return okRes(""), nil
		}
		return okRes(`{"ID":"x","Name":"nas-0000000000000000-api-1","Service":"api","State":"running"}`), nil
	}
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: "a", ComposeFile: "/srv/a.yml"}); err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run,
		Env: map[string]string{envDockerHost: "unix:///run/docker.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ps(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	// one Ps drive = two probe legs + the ps leg, every one carrying the
	// same minimal explicit env.
	if len(seen) != 3 {
		t.Fatalf("calls = %d (%v), want 3 (version + network-ls probes, ps)", len(seen), seen)
	}
	for i, env := range seen {
		if len(env) != 1 || env[0] != "DOCKER_HOST=unix:///run/docker.sock" {
			t.Fatalf("env handed to call %d = %v, want [DOCKER_HOST=unix:///run/docker.sock]", i, env)
		}
	}
}

// failingLookupRegistry 是记录存储读取失败的注入替身(naslo-9ns7s):
// 控制库瞬时故障必须原样上抛,不得折成 !ok 的 NOT_FOUND。
type failingLookupRegistry struct{ err error }

func (failingLookupRegistry) Lookup(context.Context, string) (Spec, bool, error) {
	return Spec{}, false, nil
}

// TestSpecResolutionPropagatesRegistryReadFailure 钉:Registry 读取失败
// → Up/Down 答域 typed 原词(带 cause),零引擎 spawn——修前 Lookup 把
// err 与 !ok 同折,消费方一律 NOT_FOUND(确定性 Terminal 词形误导
// 重试策略)。
func TestSpecResolutionPropagatesRegistryReadFailure(t *testing.T) {
	readErr := errs.E(errs.CodeInternal, "apps: control store read failed: database is locked")
	reg := struct{ Registry }{}
	_ = reg
	p, err := New(Config{
		Bin:      "/usr/bin/docker",
		Registry: funcLookupErr{readErr},
		Run: func(context.Context, string, []string, []string) (executil.Result, error) {
			t.Fatal("a registry read failure must spawn nothing")
			return executil.Result{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(context.Background(), "app-1"); !errors.Is(err, readErr) {
		t.Fatalf("Up = %v, want the propagated typed read failure (not NOT_FOUND)", err)
	}
}

type funcLookupErr struct{ err error }

func (f funcLookupErr) Lookup(context.Context, string) (Spec, bool, error) {
	return Spec{}, false, f.err
}

// TestRecordedProjectOverrideIsTheAddressingWord(naslo-q8s4p):已接管实例
// 的记录原项目名经 Spec.ProjectOverride 替换派生词成为寻址词——spawn 的
// -p 值与 label 过滤值都跟它走,派生词不再出现;值只经 registry 记录进入
// (本测试经 MapRegistry 注册,模拟 composeSpecRegistry 的装配投影)。
// 越出引擎项目文法的记录值在 Spec.Validate 就 typed 拒绝(零 spawn)。
func TestRecordedProjectOverrideIsTheAddressingWord(t *testing.T) {
	const recorded = "tunnelproj"
	reg := NewMapRegistry()
	if err := reg.Register(Spec{
		AppID: "app-alpha", ComposeFile: "/srv/user/tunnel/docker-compose.yaml",
		ProjectOverride: recorded,
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(Spec{
		AppID: "app-bad", ComposeFile: "/srv/user/bad/docker-compose.yaml",
		ProjectOverride: "has.dot",
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("out-of-grammar override register = %v, want SCHEMA_INVALID", err)
	}

	var spawned [][]string
	s := &scriptedRun{steps: []step{
		{ClassComposePs, okRes(`{"ID":"deadbeef01","Name":"tunnelproj-web-1","Image":"alpine:latest","Project":"tunnelproj","Service":"web","State":"running","Health":"none","ExitCode":0}` + "\n"), nil},
	}}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
		spawned = append(spawned, args)
		return s.Run(ctx, class, args, env)
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Ps(context.Background(), "app-alpha")
	if err != nil || !r.Known || len(r.Observed) != 1 {
		t.Fatalf("ps over recorded project = %+v err=%v, want one proven service", r, err)
	}
	// 引擎身份门先走两条探测腿(engine.go);找真正的 compose 腿钉寻址词。
	var composeLeg []string
	for _, args := range spawned {
		if len(args) > 0 && args[0] == "compose" {
			if composeLeg != nil {
				t.Fatalf("compose leg spawned twice: %v", spawned)
			}
			composeLeg = args
		}
	}
	if composeLeg == nil {
		t.Fatalf("no compose leg spawned: %v", spawned)
	}
	argv := strings.Join(composeLeg, " ")
	if !strings.Contains(argv, "-p "+recorded+" ") {
		t.Fatalf("spawn argv %q lacks the recorded project as the addressing word", argv)
	}
	if strings.Contains(argv, ProjectName("app-alpha")) {
		t.Fatalf("spawn argv %q still carries the derived name", argv)
	}
	// 默认未替换:无 override 的记录继续走派生命名(既有形状逐字不动);
	// 越文法的记录值在 Register/Validate 就被拒(上面已钉),越形值永远
	// 进不了注册表,更进不了 spawn(fail-closed 双层:形状层 + 值来源层)。
	reg2 := NewMapRegistry()
	if err := reg2.Register(Spec{AppID: "app-beta", ComposeFile: "/srv/apps/beta/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	p2, err := New(Config{Bin: "/usr/bin/docker", Registry: reg2, Run: func(context.Context, string, []string, []string) (executil.Result, error) {
		t.Fatal("no leg expected")
		return executil.Result{}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, project, err := p2.spec(context.Background(), "app-beta"); err != nil || project != ProjectName("app-beta") {
		t.Fatalf("spec without override = project %q err %v, want the derived name", project, err)
	}
}
