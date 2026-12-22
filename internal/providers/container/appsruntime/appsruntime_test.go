package appsruntime

// appsruntime_test.go — 适配缝的钉测(naslo-ufl):三值回执的逐字段翻译
// (Known/Services/Err/Redriven/Adjudicated/Parked)、ServiceState 引擎
// 原词不折算、错误逐字上抛、防御臂(回执 Err 缺席而调用方错误在场不被
// 吞)、nil Provider 的 typed 拒绝形态。注入腿消费真实 *errs.Error 形状
// 并断言完整调用序列(脚本耗尽 = 断言;receipt matrix 同纪律)。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/domain/apps"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/container"
)

const testAppID = "alpha-app"

func testProvider(t *testing.T, run container.RunFunc) *container.Provider {
	t.Helper()
	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: testAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	p, err := container.New(container.Config{Bin: "/usr/bin/docker", Registry: reg, Run: run})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// scriptedRun 是脚本化执行缝:按调用序回放结果,断言完整调用序列。
type scriptedRun struct {
	steps []scriptedStep
	idx   int
}

type scriptedStep struct {
	class string
	res   executil.Result
	err   error
}

func (s *scriptedRun) run(_ context.Context, class string, args, env []string) (executil.Result, error) {
	// 引擎身份门(providers/container engine.go,naslo-tp9)在每条动词腿
	// 之前插入两条只读探测腿。未显式脚脚本的探测调用由 harness 默认答
	// docker 绿(本机真 docker 2026-10-07 采样:version → "29.2.1\n";
	// network ls 全零项目过滤 → 空集 0 字节);探测合同自身的矩阵钉在
	// provider 包 engine_test.go,本包钉翻译合同。
	if class == container.ClassVersion {
		return executil.Result{Stdout: []byte("29.2.1\n")}, nil
	}
	if class == container.ClassNetworkList &&
		sameArgv(args, container.NetworkListArgs(container.EngineProbeProject)) {
		return executil.Result{}, nil
	}
	if s.idx >= len(s.steps) {
		panic("script exhausted — provider made an unexpected call")
	}
	st := s.steps[s.idx]
	s.idx++
	if st.class != class {
		panic("unexpected class " + class)
	}
	return st.res, st.err
}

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
		t.Fatalf("script not consumed, %d steps left — call sequence deviates", len(s.steps)-s.idx)
	}
}

// appsServiceState 只为本测试的可比较字面量存在(字段与 apps.ServiceState
// 一一对应;漂移由适配器的编译期钉红)。
type appsServiceState = struct {
	Service   string
	Container string
	Image     string
	State     string
	Health    string
	ExitCode  int
}

func psLine(service, state string) string {
	return `{"Name":"nas-test-` + service + `-1","Image":"alpine:latest","Service":"` + service +
		`","State":"` + state + `","Health":"","ExitCode":0}`
}

func TestTranslatesThreeValueReceipt(t *testing.T) {
	run := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassComposeUp, res: executil.Result{Stdout: []byte("")}},
		{class: container.ClassComposePs, res: executil.Result{Stdout: []byte(psLine("web", "running"))}},
	}}
	rt := New(testProvider(t, run.run))

	r := rt.Up(t.Context(), testAppID)
	run.assertConsumed(t)
	switch {
	case !r.Known || r.Err != nil:
		t.Fatalf("receipt = %+v, want Known=true Err=nil", r)
	case r.Command != "up" || r.AppID != testAppID:
		t.Fatalf("receipt identity = %s/%s", r.Command, r.AppID)
	case len(r.Services) != 1:
		t.Fatalf("services = %+v, want one entry", r.Services)
	}
	// 引擎原词搬运:六字段逐字(空 Health 是 ps 方言的诚实事实,不折算)。
	want := appsServiceState{Service: "web", Container: "nas-test-web-1",
		Image: "alpine:latest", State: "running", Health: "", ExitCode: 0}
	if r.Services[0] != want {
		t.Fatalf("service state = %+v, want %+v (verbatim engine words)", r.Services[0], want)
	}
}

func TestTranslatesDefiniteFailureAndDegradation(t *testing.T) {
	t.Run("observed non-zero exit stays a typed *ExitError", func(t *testing.T) {
		run := &scriptedRun{steps: []scriptedStep{
			{class: container.ClassComposeDown,
				res: executil.Result{Stderr: []byte("engine refused"), ExitCode: 1}},
		}}
		rt := New(testProvider(t, run.run))
		r := rt.Down(t.Context(), testAppID)
		run.assertConsumed(t)
		if !r.Known || r.Err == nil {
			t.Fatalf("receipt = %+v, want Known=true with the observed failure", r)
		}
		var e *container.ExitError
		if !errors.As(r.Err, &e) || e.Stderr != "engine refused" {
			t.Fatalf("err = %v, want the verbatim *ExitError", r.Err)
		}
	})

	t.Run("unprovable leg degrades with park flags intact", func(t *testing.T) {
		timeout := errs.E(executil.CodeTimeout, "injected deadline")
		run := &scriptedRun{steps: []scriptedStep{
			{class: container.ClassComposePs, err: timeout},
			{class: container.ClassComposePs, err: timeout},
			{class: container.ClassComposePs, err: timeout},
		}}
		rt := New(testProvider(t, run.run))
		r := rt.Ps(t.Context(), testAppID)
		run.assertConsumed(t)
		if r.Known || r.Err == nil || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked with typed degradation", r)
		}
		if !errs.Is(r.Err, container.CodeRuntimeUnavailable) {
			t.Fatalf("err = %v, want the typed CONTAINER_RUNTIME_UNAVAILABLE", r.Err)
		}
		if r.Services != nil {
			t.Fatalf("services = %+v, want none (the provider asserts no state)", r.Services)
		}
	})

	t.Run("registry miss passes through typed NOT_FOUND", func(t *testing.T) {
		run := &scriptedRun{}
		rt := New(testProvider(t, run.run))
		r := rt.Up(t.Context(), "no-such-app")
		run.assertConsumed(t)
		if r.Known || !errs.Is(r.Err, errs.CodeNotFound) {
			t.Fatalf("receipt = %+v, want typed NOT_FOUND", r)
		}
	})

	t.Run("defensive arm: caller error never swallowed into an all-clear", func(t *testing.T) {
		r, callerErr := container.Receipt[[]container.ServiceState]{Command: "ps"},
			error(errs.E(executil.CodeTimeout, "injected caller error"))
		out := withErr(translateReceipt(r), callerErr)
		if out.Err == nil {
			t.Fatal("withErr dropped the caller error — all-clear forgery")
		}
	})
}

func TestNilProviderIsTypedRefusal(t *testing.T) {
	rt := New(nil)
	r := rt.Up(context.Background(), testAppID)
	if r.Known || !errs.Is(r.Err, errs.CodeInternal) || strings.TrimSpace(r.Err.Error()) == "" {
		t.Fatalf("nil provider receipt = %+v, want Known=false with a typed INTERNAL refusal", r)
	}
}

// 编译期钉:适配器满足消费侧缝。
var _ apps.Runtime = providerRuntime{}

// TestTranslatesLogsReceipt 钉 logs 腿的翻译(naslo-4kl):字符串回执的
// Observed 投进 LogText(逐字,空文本同成立),六事实同合同搬运,错误
// 逐字上抛。
func TestTranslatesLogsReceipt(t *testing.T) {
	run := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassComposeLogs, res: executil.Result{ExitCode: 0, Stdout: []byte("line-1\nline-2\n")}},
	}}
	rt := New(testProvider(t, run.run))

	r := rt.Logs(t.Context(), testAppID, "web", 500)
	run.assertConsumed(t)
	switch {
	case !r.Known || r.Err != nil:
		t.Fatalf("receipt = %+v, want Known=true Err=nil", r)
	case r.Command != "logs" || r.AppID != testAppID:
		t.Fatalf("receipt identity = %s/%s", r.Command, r.AppID)
	case r.LogText != "line-1\nline-2\n":
		t.Fatalf("LogText = %q, want the bounded capture verbatim", r.LogText)
	}

	// 空文本(安静项目)是 Known=true 的诚实事实。
	run2 := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassComposeLogs, res: executil.Result{ExitCode: 0, Stdout: []byte("")}},
	}}
	rt2 := New(testProvider(t, run2.run))
	if r := rt2.Logs(t.Context(), testAppID, "", 100); !r.Known || r.LogText != "" {
		t.Fatalf("empty read = %+v, want Known=true with empty text", r)
	}

	// 区间外的 tail:provider 的 pinned 语法拒绝逐字上抛(Known=false 且
	// Err 非 nil 的传递形状;域与 API 面见 errs 信封)。
	rt3 := New(testProvider(t, (&scriptedRun{}).run))
	r3 := rt3.Logs(t.Context(), testAppID, "", 0)
	if r3.Known || !errs.Is(r3.Err, errs.CodeSchemaInvalid) {
		t.Fatalf("tail 0 = %+v, want the typed SCHEMA_INVALID pass-through", r3)
	}
}

// TestTranslatesUpgradeReceipt 钉 upgrade 腿的翻译:pull→up→ps 读回的
// 调用序列逐字脚本断言;读回投进 Services(引擎原词);pull 确定失败
// 短路(收敛腿绝不运行);truncate 的 pull 走 park 臂的诚实不可证。
func TestTranslatesUpgradeReceipt(t *testing.T) {
	// 成功:pull(exit 0)→ up(exit 0)→ ps 读回 running。
	run := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassComposePull, res: executil.Result{ExitCode: 0, Stdout: []byte("Pulled\n")}},
		{class: container.ClassComposeUp, res: executil.Result{ExitCode: 0, Stdout: []byte("")}},
		{class: container.ClassComposePs, res: executil.Result{ExitCode: 0, Stdout: []byte(psLine("web", "running"))}},
	}}
	rt := New(testProvider(t, run.run))
	r := rt.Upgrade(t.Context(), testAppID)
	run.assertConsumed(t)
	switch {
	case !r.Known || r.Err != nil:
		t.Fatalf("receipt = %+v, want Known=true Err=nil", r)
	case r.Command != "upgrade" || r.AppID != testAppID:
		t.Fatalf("receipt identity = %s/%s", r.Command, r.AppID)
	case len(r.Services) != 1 || r.Services[0].State != "running":
		t.Fatalf("services = %+v, want the ps read-back", r.Services)
	}

	// pull 确定失败(镜像不可解,exit 1):Known=true 的确定失败,收敛
	// 腿绝不运行(脚本耗尽 = 断言:up/ps 从未被问)。
	run2 := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassComposePull,
			res: executil.Result{ExitCode: 1, Stderr: []byte("Error response from daemon: pull access denied")}},
	}}
	rt2 := New(testProvider(t, run2.run))
	r2 := rt2.Upgrade(t.Context(), testAppID)
	run2.assertConsumed(t)
	if !r2.Known || r2.Err == nil {
		t.Fatalf("pull failure = %+v, want a Known=true definite failure", r2)
	}
	var exitErr *container.ExitError
	if !errors.As(r2.Err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("err = %v, want the observed ExitError verbatim", r2.Err)
	}
}

// TestTranslatesVolumesReceipt 钉卷读回腿的翻译(naslo-mcod):卷名按读回
// 序投进 Volumes(解析面已按名排序),三值事实与 settle 字段逐字段搬运,
// 不可读降级不折算成空清单(Known=false + typed Err,Err 非空)。
func TestTranslatesVolumesReceipt(t *testing.T) {
	volumeRow := func(key string) string {
		return `{"Name":"` + container.ProjectName(testAppID) + `_` + key +
			`","Labels":"com.docker.compose.project=` + container.ProjectName(testAppID) + `"}` + "\n"
	}
	t.Run("green read-back carries the engine's names verbatim", func(t *testing.T) {
		run := &scriptedRun{steps: []scriptedStep{
			{class: container.ClassVolumeList, res: executil.Result{Stdout: []byte(volumeRow("cache") + volumeRow("dbdata"))}},
		}}
		rt := New(testProvider(t, run.run))
		r := rt.ProjectVolumes(t.Context(), testAppID)
		run.assertConsumed(t)
		switch {
		case !r.Known || r.Err != nil:
			t.Fatalf("receipt = %+v, want Known=true Err=nil", r)
		case r.Command != "volumes" || r.AppID != testAppID:
			t.Fatalf("receipt identity = %s/%s", r.Command, r.AppID)
		case len(r.Volumes) != 2 || r.Volumes[0] != container.ProjectName(testAppID)+"_cache" ||
			r.Volumes[1] != container.ProjectName(testAppID)+"_dbdata":
			t.Fatalf("volumes = %v, want the engine's sorted names", r.Volumes)
		}
	})

	t.Run("proven-empty listing is an empty slice fact, not a failure", func(t *testing.T) {
		run := &scriptedRun{steps: []scriptedStep{
			{class: container.ClassVolumeList, res: executil.Result{Stdout: []byte("")}},
		}}
		rt := New(testProvider(t, run.run))
		r := rt.ProjectVolumes(t.Context(), testAppID)
		run.assertConsumed(t)
		if !r.Known || r.Err != nil || len(r.Volumes) != 0 {
			t.Fatalf("receipt = %+v, want the proven-empty listing", r)
		}
	})

	t.Run("unprovable read degrades, never folds into an empty all-clear", func(t *testing.T) {
		timeout := errs.E(executil.CodeTimeout, "injected deadline")
		run := &scriptedRun{steps: []scriptedStep{
			{class: container.ClassVolumeList, err: timeout},
			{class: container.ClassVolumeList, err: timeout},
			{class: container.ClassVolumeList, err: timeout},
		}}
		rt := New(testProvider(t, run.run))
		r := rt.ProjectVolumes(t.Context(), testAppID)
		run.assertConsumed(t)
		if r.Known || r.Err == nil || !r.Parked {
			t.Fatalf("receipt = %+v, want Known=false Parked with the typed degradation", r)
		}
		if !errs.Is(r.Err, container.CodeRuntimeUnavailable) {
			t.Fatalf("err = %v, want the typed CONTAINER_RUNTIME_UNAVAILABLE", r.Err)
		}
		if len(r.Volumes) != 0 {
			t.Fatalf("volumes = %v, want none (the provider asserts no state)", r.Volumes)
		}
	})

	t.Run("nil provider refuses typed", func(t *testing.T) {
		rt := New(nil)
		out := rt.ProjectVolumes(context.Background(), testAppID)
		if out.Known || !errs.Is(out.Err, errs.CodeInternal) {
			t.Fatalf("nil provider volumes receipt = %+v, want typed INTERNAL refusal", out)
		}
	})
}
