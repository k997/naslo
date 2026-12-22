package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// errDetails 提取 typed 错误的 details(测试断言用)。
func errDetails(err error) map[string]string {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Details
	}
	return nil
}

// §5.5.1 ACL 映射规则(逐字钉测):同库 Shared Folder 主体集不一致 =
// typed 拒绝并要求拆分;一致 = 计划通过。
func TestPlanLibrariesACLConsistency(t *testing.T) {
	consistent := []LibrarySpec{{
		Name: "movies", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", AllowedPrincipals: []string{"p1", "p2"}},
			{ID: "sf_b", AllowedPrincipals: []string{"p2", "p1"}}, // 集合等价,顺序无关
		},
	}}
	if _, err := PlanLibraries(consistent); err != nil {
		t.Fatalf("consistent principal sets refused: %v", err)
	}

	mixed := []LibrarySpec{{
		Name: "movies", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", AllowedPrincipals: []string{"p1", "p2"}},
			{ID: "sf_b", AllowedPrincipals: []string{"p1", "p3"}},
		},
	}}
	_, err := PlanLibraries(mixed)
	if err == nil || !strings.Contains(err.Error(), "5.5.1") || !strings.Contains(err.Error(), "split") {
		t.Fatalf("inconsistent principal sets not refused with the split guidance: %v", err)
	}
	if folderB := errDetails(err)["folderB"]; folderB != "sf_b" {
		t.Fatalf("conflict detail missing the offending folder: %v (details %v)", err, errDetails(err))
	}

	empty := []LibrarySpec{{Name: "x", CollectionType: "movies", Folders: nil}}
	if _, err := PlanLibraries(empty); err == nil {
		t.Fatal("library without folders accepted")
	}
}

// CreateLibrary:查询参数形状(name/collectionType/paths/refreshLibrary)
// 实测钉死;写后读回(名字、类型、Locations)。合法派生值逐字透传上游
// (naslo-xvzz:校验是恰等拒绝,不改写不规范化,paths 与
// curated.MediaTarget(ID) 逐字一致)。
func TestCreateLibraryContract(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/Library/VirtualFolders":
			gotQuery = r.URL.Query()
			if r.URL.Query().Get("paths") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/Library/VirtualFolders":
			_ = json.NewEncoder(w).Encode([]virtualFolder{{
				Name: "NasloMovies", Locations: []string{curated.MediaTarget("sf_movies")}, CollectionType: "movies", ItemID: "lib-1",
			}})
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}, "key")
	vf, err := e.CreateLibrary(context.Background(), LibrarySpec{
		Name: "NasloMovies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"p1"}}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if vf.ItemID != "lib-1" {
		t.Fatalf("read-back item id = %q", vf.ItemID)
	}
	if gotQuery["name"][0] != "NasloMovies" || gotQuery["collectionType"][0] != "movies" ||
		gotQuery["refreshLibrary"][0] != "false" || gotQuery["paths"][0] != curated.MediaTarget("sf_movies") {
		t.Fatalf("create query = %v", gotQuery)
	}
}

// §5.5 多 SharedFolder 挂载:一库多路径合法(paths 逐个透传);两个
// Shared Folder 同一路径 = 静默混数据,typed 拒绝(§5.5.1 主体集判定
// 之前的挂载面事实)。naslo-xvzz 后 mountPath 恒为 MediaTarget(ID) 纯
// 派生,两引用同路径只能来自同一 SF 的重复声明——钉测照旧把守该去重
// 规则;派生不变量本体在 Rejects* 两钉。
func TestCreateLibraryMultiMountSurface(t *testing.T) {
	var gotQuery map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/Library/VirtualFolders":
			gotQuery = r.URL.Query()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/Library/VirtualFolders":
			_ = json.NewEncoder(w).Encode([]virtualFolder{{
				Name:           "NasloMulti",
				Locations:      []string{"/naslo/media/sf_a", "/naslo/media/sf_b"},
				CollectionType: "movies", ItemID: "lib-2",
			}})
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()

	e := controlPlane(srv.URL, srv.Client(), clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}, "key")
	vf, err := e.CreateLibrary(context.Background(), LibrarySpec{
		Name: "NasloMulti", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", MountPath: "/naslo/media/sf_a", AllowedPrincipals: []string{"p1"}},
			{ID: "sf_b", MountPath: "/naslo/media/sf_b", AllowedPrincipals: []string{"p1"}},
		},
	})
	if err != nil {
		t.Fatalf("multi-mount create: %v", err)
	}
	if vf.ItemID != "lib-2" || len(vf.Locations) != 2 {
		t.Fatalf("multi-mount read-back = %+v", vf)
	}
	if got := gotQuery["paths"]; len(got) != 2 || got[0] != "/naslo/media/sf_a" || got[1] != "/naslo/media/sf_b" {
		t.Fatalf("multi-mount paths query = %v", got)
	}

	if _, err := e.CreateLibrary(context.Background(), LibrarySpec{
		Name: "Collide", CollectionType: "movies",
		Folders: []SharedFolderRef{
			{ID: "sf_a", MountPath: curated.MediaTarget("sf_a"), AllowedPrincipals: []string{"p1"}},
			{ID: "sf_a", MountPath: curated.MediaTarget("sf_a"), AllowedPrincipals: []string{"p1"}},
		},
	}); err == nil || !strings.Contains(err.Error(), "share one mount path") {
		t.Fatalf("colliding mount paths not refused: %v", err)
	}
}

// newLibraryCreateReadBack 造"建库 204 + 按名读回"的最小上游:建库查询
// 被记录,读回固定 Locations;其余调用按意外失败(钉测断言不触上游时,
// called 保持 false 即证据)。
func newLibraryCreateReadBack(t *testing.T, locations []string) (endpoint, *bool) {
	t.Helper()
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/Library/VirtualFolders":
			called = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/Library/VirtualFolders":
			_ = json.NewEncoder(w).Encode([]virtualFolder{{
				Name: "NasloPin", Locations: locations, CollectionType: "movies", ItemID: "lib-pin",
			}})
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	e := controlPlane(srv.URL, srv.Client(), clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}, "key")
	return e, &called
}

// naslo-xvzz 钉测(§5.5 挂载不变量):建库 mountPath 是 MediaTarget(ID)
// 的纯派生——策展 compose 的绑定落点与库创建 paths 由同一函数产出。客
// 户端声明的 mountPath 与 f.ID 脱钩(如 /config)= 绑定行 SharedFolders
// 失真 + 非策展容器路径可被索引,typed 422(CodeSchemaInvalid)拒绝且
// 不触上游;合法派生值逐字透传由 TestCreateLibraryContract 钉死。
func TestCreateLibraryRejectsNonDerivedMountPath(t *testing.T) {
	e, called := newLibraryCreateReadBack(t, []string{"/config"})
	_, err := e.CreateLibrary(context.Background(), LibrarySpec{
		Name: "NasloPin", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: "/config", AllowedPrincipals: []string{"p1"}}},
	})
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-derived mount path not refused with the 422 schema code: %v", err)
	}
	if field := errDetails(err)["field"]; field != "mountPath" {
		t.Fatalf("rejection detail field = %q, want mountPath (%v)", field, err)
	}
	if *called {
		t.Fatal("refused request still reached the upstream")
	}
}

// naslo-xvzz 钉测:显式拒绝 `..` 段。派生等值检查不能独立兜底——ID 内
// 嵌 `..` 时派生值自身含 `..`(mountPath 恰等于它),受控挂载根会经 ID
// 段逃逸;词形门必须先行拒绝。
func TestCreateLibraryRejectsDotDotMountPath(t *testing.T) {
	e, called := newLibraryCreateReadBack(t, nil)
	_, err := e.CreateLibrary(context.Background(), LibrarySpec{
		Name: "NasloEscape", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_a", MountPath: "/naslo/media/sf_a/../sf_b", AllowedPrincipals: []string{"p1"}}},
	})
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("'..' mount path not refused with the 422 schema code: %v", err)
	}
	if *called {
		t.Fatal("'..' request still reached the upstream")
	}

	e2, called2 := newLibraryCreateReadBack(t, nil)
	id := "sf_movies/../../etc"
	_, err = e2.CreateLibrary(context.Background(), LibrarySpec{
		Name: "NasloEscapeID", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: id, MountPath: curated.MediaTarget(id), AllowedPrincipals: []string{"p1"}}},
	})
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("derivation-equal mount path with an embedded '..' id not refused: %v", err)
	}
	if *called2 {
		t.Fatal("derivation-equal '..' request still reached the upstream")
	}
}

// 扫描契约:Refresh 仅启动;ScanStatus 读 ScheduledTasks 的真实状态,
// 任务缺席 = typed 拒绝(契约不可观察,不装完成)。
func TestScanStatusObservesScheduledTasks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ScheduledTasks" {
			_, _ = w.Write([]byte(`[
				{"Name":"Scan Media Library","State":"Running","CurrentProgressPercentage":42.5},
				{"Name":"Other","State":"Idle"}
			]`))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/Library/Refresh" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	e := controlPlane(srv.URL, srv.Client(), clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}, "key")

	if err := e.RefreshLibrary(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	st, err := e.ScanStatus(context.Background())
	if err != nil {
		t.Fatalf("scan status: %v", err)
	}
	if !st.Running || st.ProgressPercentage == nil || *st.ProgressPercentage != 42.5 {
		t.Fatalf("scan state = %+v", st)
	}

	none := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"Name":"Other","State":"Idle"}]`))
	}))
	defer none.Close()
	e2 := controlPlane(none.URL, none.Client(), clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}, "key")
	if _, err := e2.ScanStatus(context.Background()); err == nil {
		t.Fatal("absent scan task folded into an observation")
	}
}
