package gerbera

// 观察器折叠与文件轴钉测(naslo-lim.7):三级证据轴互不冒充、Unknown
// 优先、漂移分级诊断。

import (
	"strings"
	"testing"
)

func TestObserveFilesFirstLanding(t *testing.T) {
	in := testInput()
	obs, err := ObserveFiles(in, nil, nil)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Plan.Outcome != StructUnknown || obs.Config.Outcome != StructUnknown {
		t.Fatal("absent files must present Unknown structural evidence (first landing), not health")
	}
	if obs.RenderedPlan.Outcome != BytesUnknown || obs.RenderedConfig.Outcome != BytesUnknown {
		t.Fatal("absent bytes must be Unknown")
	}
	if obs.Availability != "Unknown" {
		t.Fatalf("first landing folds Unknown, got %q", obs.Availability)
	}
}

func TestObserveFilesDriftArms(t *testing.T) {
	in := testInput()
	artPlan, _ := RenderPlan(in)
	artConfig, _ := RenderConfig(in)

	// 手改 config(管理值变更):L2 Valid、L3 Drift、诊断「managed values」。
	handEdited := strings.Replace(artConfig.Body, "naslo-media", "hand-edited", 1)
	obs, err := ObserveFiles(in, []byte(artPlan.Body), []byte(handEdited))
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.RenderedConfig.Outcome != BytesDrift || !strings.Contains(obs.RenderedConfig.Diagnosis, "different managed values") {
		t.Fatalf("a value drift must diagnose managed values, got %+v", obs.RenderedConfig)
	}
	if obs.Availability != "Unavailable" {
		t.Fatalf("a drift folds Unavailable, got %q", obs.Availability)
	}

	// 空白级漂移:管理值未变(诊断素材),仍是 Drift。
	ws := strings.Replace(artConfig.Body, "<alive>180</alive>", "<alive>180</alive>", 1)
	ws = strings.Replace(ws, "  <server>", "    <server>", 1)
	obs2, err := ObserveFiles(in, []byte(artPlan.Body), []byte(ws))
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs2.RenderedConfig.Outcome != BytesDrift || !strings.Contains(obs2.RenderedConfig.Diagnosis, "outside the semantic surface") {
		t.Fatalf("a whitespace drift must diagnose the semantic surface, got %+v", obs2.RenderedConfig)
	}

	// 结构损坏:诊断「no longer parses」。
	broken := strings.Replace(artConfig.Body, "</server>", "", 1)
	obs3, err := ObserveFiles(in, []byte(artPlan.Body), []byte(broken))
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs3.Config.Outcome != StructInvalid || !strings.Contains(obs3.RenderedConfig.Diagnosis, "no longer parses") {
		t.Fatalf("a broken config must diagnose the structure, got %+v / %+v", obs3.Config, obs3.RenderedConfig)
	}

	// plan 手改(NAS 独占产物,无语义等价面):漂移如实。
	planEdited := strings.Replace(artPlan.Body, "naslo-media", "hand-edited", 1)
	obs4, err := ObserveFiles(in, []byte(planEdited), []byte(artConfig.Body))
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs4.RenderedPlan.Outcome != BytesDrift || !strings.Contains(obs4.RenderedPlan.Diagnosis, "drifted") {
		t.Fatalf("a plan drift must be diagnosed, got %+v", obs4.RenderedPlan)
	}
}

func TestFoldObservationArms(t *testing.T) {
	in := testInput()
	artPlan, _ := RenderPlan(in)
	artConfig, _ := RenderConfig(in)
	full, err := ObserveFiles(in, []byte(artPlan.Body), []byte(artConfig.Body))
	if err != nil {
		t.Fatalf("observe: %v", err)
	}

	// 容器在跑 + 门面 Served = Available。
	obs := full
	obs.Container = ContainerState{Present: true, Running: true, Status: "running"}
	obs.Face = &FaceProbe{Outcome: FaceServed}
	if got := FoldObservation(obs); got != "Available" {
		t.Fatalf("all-positive arms fold Available, got %q", got)
	}

	// 门面 Unknown 优先(不可观察≠健康)。
	obs.Face = &FaceProbe{Outcome: FaceUnknown}
	if got := FoldObservation(obs); got != "Unknown" {
		t.Fatalf("an unknown face folds Unknown, got %q", got)
	}

	// 门面否定 = Unavailable。
	obs.Face = &FaceProbe{Outcome: FaceNotServed}
	if got := FoldObservation(obs); got != "Unavailable" {
		t.Fatalf("a not-served face folds Unavailable, got %q", got)
	}

	// 容器缺席 = 确证负。
	obs.Face = &FaceProbe{Outcome: FaceServed}
	obs.Container = ContainerState{Present: false, Detail: "no container carries the instance name"}
	if got := FoldObservation(obs); got != "Unavailable" {
		t.Fatalf("an absent container folds Unavailable, got %q", got)
	}

	// 容器轴证据没赚到(零值)= Unknown。
	obs.Container = ContainerState{}
	if got := FoldObservation(obs); got != "Unknown" {
		t.Fatalf("an unobserved container axis folds Unknown, got %q", got)
	}
}
