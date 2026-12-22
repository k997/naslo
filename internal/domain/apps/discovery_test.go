package apps

// discovery_test.go — 发现面钉测(naslo-6xx.15):差集规则(管理派生项
// 目锚/已导入声明锚精确排除)、候选分组与可导入性如实标注、零写路径
// (发现不改记录、观察腿只读)、诚实缺席(nil observer typed 拒绝)与
// 三值逐字透传(podman 词等)。
//
// fakeObserver 的派生是测试内的确定性单射("m-"+appID):差集钉测只用
// 「同一派生在两侧一致」这一事实;生产派生的唯一出处(appsruntime →
// container.ProjectName)由编译期钉与真引擎竖切(discovery_vertical_
// test.go)覆盖,域内不复刻。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// fakeObserver 是 EngineObserver 的可编程 stub:记录观察腿调用,回执
// 逐腿编排。ProjectName 用确定性单射派生(生产派生的投影正确性不归
// 本文件)。
type fakeObserver struct {
	calls    int
	listing  []EngineContainer
	known    bool
	err      error
	projects []string // ProjectName 调用记录
}

func (f *fakeObserver) EngineContainers(_ context.Context) EngineContainersReceipt {
	f.calls++
	if !f.known {
		return EngineContainersReceipt{Err: f.err}
	}
	return EngineContainersReceipt{Known: true, Containers: f.listing}
}

func (f *fakeObserver) ProjectName(appID string) string {
	p := "m-" + appID
	f.projects = append(f.projects, p)
	return p
}

// okObserver 把容器清单装进 known=true 的观察腿。
func okObserver(listing ...EngineContainer) *fakeObserver {
	return &fakeObserver{known: true, listing: listing}
}

// installExternalFile 落一个真实的外部 compose 文件(导入登记的盘面)。
func (h *harness) installExternalFile(t *testing.T, path, content string) {
	t.Helper()
	writeFile(t, path, content)
}

func TestDiscoverHonestAbsenceNilObserver(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.DiscoverExternal(context.Background())
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestDiscoverThreeValuePassthrough(t *testing.T) {
	h := newHarness(t)
	// unprovable 且无 Err:适配器违约,域不把它当全清。
	h.svc.observer = &fakeObserver{known: false}
	_, err := h.svc.DiscoverExternal(context.Background())
	wantCode(t, err, errs.CodeInternal)

	// unprovable 且带 typed Err:逐字透传(podman 判别词的形状)。
	podman := errs.E(errs.CodeUnsupported, "the podman docker-emulation layer is unsupported")
	h.svc.observer = &fakeObserver{known: false, err: podman}
	_, err = h.svc.DiscoverExternal(context.Background())
	wantCode(t, err, errs.CodeUnsupported)
}

func TestDiscoverDiffSetAgainstRegistry(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	managed := h.mustInstall("managed-web", "services:\n  web:\n    image: busybox\n")
	externalFile := extRoot + "/external-tunnel.yaml"
	h.installExternalFile(t, externalFile, "services:\n  tunnel:\n    image: busybox\n")

	obs := okObserver(
		// 管理实例自己的容器(派生项目锚)——必须被排除。
		EngineContainer{ID: "aaaaaaaaaaaa", Name: "nas-managed-web-1", State: "running",
			Project: "m-" + managed.UID, ComposePath: managed.ComposePath},
		// 外部 compose 项目——候选,可导入。
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "tunnel-1", State: "running",
			Project: "cloudflared", ComposePath: externalFile},
		// 独立容器(无 compose 锚)——候选,如实不可导入。
		EngineContainer{ID: "cccccccccccc", Name: "lonely", Image: "nginx:stable", State: "running"},
		// 多文件声明证据——候选,如实不可导入。
		EngineContainer{ID: "dddddddddddd", Name: "multi-1", State: "running",
			Project: "multifile", ComposePath: "/srv/a.yml", MultiFileCompose: true},
	)
	h.svc.observer = obs

	before, err := h.svc.ListApps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.svc.DiscoverExternal(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// 零写路径:发现后记录集合不变;观察腿恰好一次(只读)。
	after, err := h.svc.ListApps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) || len(after) != 1 {
		t.Fatalf("discovery mutated the registry: %d -> %d rows", len(before), len(after))
	}
	if obs.calls != 1 {
		t.Fatalf("observer calls = %d, want exactly 1 read leg", obs.calls)
	}

	if len(v.Candidates) != 3 {
		t.Fatalf("candidates = %+v, want 3 (managed excluded)", v.Candidates)
	}
	byProject := map[string]ExternalCandidate{}
	for _, c := range v.Candidates {
		byProject[c.Project] = c
	}
	// 管理锚排除(差集的正面断言)。
	if _, ok := byProject["m-"+managed.UID]; ok {
		t.Fatalf("managed derived project leaked into candidates: %+v", v.Candidates)
	}
	// compose 候选:可导入 + 身份锚。
	tun := byProject["cloudflared"]
	if !tun.Importable || tun.ComposePath != externalFile || len(tun.ContainerIDs) != 1 ||
		tun.ContainerIDs[0] != "bbbbbbbbbbbb" {
		t.Fatalf("tunnel candidate = %+v", tun)
	}
	if len(tun.Containers) != 1 || tun.Containers[0].ID != "bbbbbbbbbbbb" {
		t.Fatalf("tunnel containers = %+v", tun.Containers)
	}
	// 独立容器:不可导入 + 诚实原因。
	lonely := byProject[""]
	if lonely.Importable || lonely.NotImportableReason == "" || lonely.ContainerIDs[0] != "cccccccccccc" {
		t.Fatalf("standalone candidate = %+v", lonely)
	}
	// 多文件:不可导入。
	multi := byProject["multifile"]
	if multi.Importable || !multi.MultiFileCompose || multi.NotImportableReason == "" {
		t.Fatalf("multifile candidate = %+v", multi)
	}
}

func TestDiscoverImportedPathCorrelationExcluded(t *testing.T) {
	extRoot := t.TempDir()
	h := newHarness(t)
	externalFile := extRoot + "/ext.yaml"
	h.installExternalFile(t, externalFile, "services:\n  app:\n    image: busybox\n")
	obs := okObserver(
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "ext-app-1", State: "running",
			Project: "extproj", ComposePath: externalFile},
	)
	h.svc.observer = obs

	// 用户显式导入(走 ImportRunning 的完整链;身份锚 = 候选回传)。
	app, err := h.svc.ImportRunning(context.Background(), ImportRunningSpec{
		Name: "imported", ComposePath: externalFile, Project: "extproj",
		ContainerIDs: []string{"bbbbbbbbbbbb"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	// 复用一份登记(§3.2):导入后同一实例不再列为 External 候选。
	obs2 := okObserver(
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "ext-app-1", State: "running",
			Project: "extproj", ComposePath: externalFile},
		// 另一个真正的外部项目仍在。
		EngineContainer{ID: "eeeeeeeeeeee", Name: "other-1", State: "running",
			Project: "otherproj", ComposePath: "/srv/other/compose.yaml"},
	)
	h.svc.observer = obs2
	v, err := h.svc.DiscoverExternal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Candidates) != 1 || v.Candidates[0].Project != "otherproj" {
		t.Fatalf("candidates after import = %+v, want only otherproj", v.Candidates)
	}
	_ = app
}

func TestDiscoverDisagreementNotImportable(t *testing.T) {
	h := newHarness(t)
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", Name: "c1", State: "running",
			Project: "split", ComposePath: "/srv/one.yaml"},
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "c2", State: "running",
			Project: "split", ComposePath: "/srv/two.yaml"},
	)
	v, err := h.svc.DiscoverExternal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Candidates) != 1 || v.Candidates[0].Importable || v.Candidates[0].NotImportableReason == "" {
		t.Fatalf("split candidate = %+v, want not-importable with reason", v.Candidates)
	}
}

func TestDiscoverDeterministicOrdering(t *testing.T) {
	h := newHarness(t)
	h.svc.observer = okObserver(
		EngineContainer{ID: "dddddddddddd", Name: "d", State: "running", Project: "zzz", ComposePath: "/z.yaml"},
		EngineContainer{ID: "aaaaaaaaaaaa", Name: "a", State: "running", Project: "zzz", ComposePath: "/z.yaml"},
		EngineContainer{ID: "cccccccccccc", Name: "c", State: "running"},
		EngineContainer{ID: "bbbbbbbbbbbb", Name: "b", State: "running"},
	)
	v, err := h.svc.DiscoverExternal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Candidates) != 3 {
		t.Fatalf("candidates = %+v", v.Candidates)
	}
	if v.Candidates[0].Project != "zzz" {
		t.Fatalf("first candidate = %+v, want zzz (项目组在前,按名排序)", v.Candidates[0])
	}
	if v.Candidates[0].ContainerIDs[0] != "aaaaaaaaaaaa" || v.Candidates[0].ContainerIDs[1] != "dddddddddddd" {
		t.Fatalf("container order = %+v, want ID-sorted", v.Candidates[0].ContainerIDs)
	}
	if v.Candidates[1].ContainerIDs[0] != "bbbbbbbbbbbb" || v.Candidates[2].ContainerIDs[0] != "cccccccccccc" {
		t.Fatalf("standalone order = %+v", v.Candidates)
	}
}

func TestDiscoverEmptyListingAnswersEmpty(t *testing.T) {
	h := newHarness(t)
	h.svc.observer = okObserver()
	v, err := h.svc.DiscoverExternal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v.Candidates == nil || len(v.Candidates) != 0 {
		t.Fatalf("empty listing = %+v, want empty (non-nil) candidates", v.Candidates)
	}
}
