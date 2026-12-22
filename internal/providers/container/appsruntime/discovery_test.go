package appsruntime

// discovery_test.go — 观察缝适配器钉测(naslo-6xx.15):回执逐字段搬运
// (引擎原词 + compose 锚证据,零折算)、defensive Err 合并、nil provider
// typed 拒绝、ProjectName 派生投影(与 container.ProjectName 同值)。
// 真引擎下的适配器行为由 cmd/nasd 的装配测试回验
// (TestAppsRuntimeAssemblyWithRealEngine)。scriptedRun 复用本包
// appsruntime_test.go 的既有缝(探测腿默认绿)。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/container"
)

func TestObserverTranslatesVerbatim(t *testing.T) {
	run := &scriptedRun{steps: []scriptedStep{{
		class: container.ClassContainerPs,
		res: executil.Result{Stdout: []byte(
			`{"ID":"aaaaaaaaaaaa","Names":"web-1","Image":"busybox","State":"running",` +
				`"Labels":"com.docker.compose.project.config_files=/x/compose.yaml,com.docker.compose.project=extproj"}` + "\n")},
	}}}
	obs := NewObserver(testProvider(t, run.run))

	r := obs.EngineContainers(context.Background())
	if !r.Known || len(r.Containers) != 1 {
		t.Fatalf("receipt = %+v, want Known with 1 container", r)
	}
	c := r.Containers[0]
	if c.ID != "aaaaaaaaaaaa" || c.Name != "web-1" || c.State != "running" ||
		c.Project != "extproj" || c.ComposePath != "/x/compose.yaml" || c.MultiFileCompose {
		t.Fatalf("container = %+v (字段搬运失真)", c)
	}
	if obs.ProjectName("app-xyz") != container.ProjectName("app-xyz") {
		t.Fatal("ProjectName projection diverged from the one derivation")
	}
}

func TestObserverNilProviderRefusesTyped(t *testing.T) {
	obs := NewObserver(nil)
	r := obs.EngineContainers(context.Background())
	if r.Known || !errs.Is(r.Err, errs.CodeInternal) {
		t.Fatalf("nil provider receipt = %+v, want typed INTERNAL refusal", r)
	}
}

func TestObserverUnprovablePassthrough(t *testing.T) {
	sentinel := errs.E(executil.CodeTimeout, "injected deadline")
	// settle 的不可证臂:原腿 + 同腿重驱 + 裁决腿,三发全超时 → park
	// 降级(Known=false + typed RuntimeUnavailable,不谎报空清单)。
	run := &scriptedRun{steps: []scriptedStep{
		{class: container.ClassContainerPs, err: sentinel},
		{class: container.ClassContainerPs, err: sentinel},
		{class: container.ClassContainerPs, err: sentinel},
	}}
	r := NewObserver(testProvider(t, run.run)).EngineContainers(context.Background())
	if r.Known {
		t.Fatalf("unprovable leg settled Known=true: %+v", r)
	}
	var e *errs.Error
	if !errors.As(r.Err, &e) || e.Code != "CONTAINER_RUNTIME_UNAVAILABLE" {
		t.Fatalf("degradation code = %v, want CONTAINER_RUNTIME_UNAVAILABLE", r.Err)
	}
}
