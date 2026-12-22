package container

// volumes_test.go — 项目命名卷读回腿钉测(naslo-mcod):解析面以本机
// docker 29.2.1 + Docker Compose 5.0.2 的真实字节钉死(原则 9:实机采证
// 2026-10-19,scratch 项目 nas-0123456789abcdef 双卷,行序 cache 先于
// dbdata——引擎不保证按名排序),三值合同逐臂(绿读回 / 未注册 typed
// NOT_FOUND / 确定失败 / 不可读降级 park)。真引擎全链竖切(卷在 down
// 后残留的票面前提)由 TestVolumeResidualRealDocker 钉住。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 在案字节(2026-10-19 本机 docker 29.2.1,`docker volume ls --format json
// --filter label=com.docker.compose.project=nas-0123456789abcdef` 逐行;
// Labels 是逗号拼接的单个字符串——与 network ls 同形状;每行以 \n 结尾,
// 空集 0 字节)。行序保留采证原序(cache 先于 dbdata):引擎不保证按名
// 排序,解析面必须自行排序,读回呈现确定。
const volumeLsProject = "nas-0123456789abcdef"

const volumeLsRowCache = `{"Availability":"N/A","Driver":"local","Group":"N/A","Labels":"com.docker.compose.config-hash=1de85fcda748853fcf4a528e24b136a2dfbed9cfe313ff53bcf2c0c3864b55fd,com.docker.compose.project=` + volumeLsProject + `,com.docker.compose.version=5.0.2,com.docker.compose.volume=cache","Links":"N/A","Mountpoint":"/var/lib/docker/volumes/nas-0123456789abcdef_cache/_data","Name":"nas-0123456789abcdef_cache","Scope":"local","Size":"N/A","Status":"N/A"}` + "\n"

const volumeLsRowDbdata = `{"Availability":"N/A","Driver":"local","Group":"N/A","Labels":"com.docker.compose.config-hash=36d8e67b8c6d5f5a13a8c2f990cf2a3486e1a9647c25ad2e9161c3238c8c752d3,com.docker.compose.project=` + volumeLsProject + `,com.docker.compose.version=5.0.2,com.docker.compose.volume=dbdata","Links":"N/A","Mountpoint":"/var/lib/docker/volumes/nas-0123456789abcdef_dbdata/_data","Name":"nas-0123456789abcdef_dbdata","Scope":"local","Size":"N/A","Status":"N/A"}` + "\n"

// matrixVolumeRow builds one NDJSON row for the receipt-matrix project (the
// shape of the sampled bytes; label keyed to the project the leg filters by).
func matrixVolumeRow(key string) string {
	return `{"Availability":"N/A","Driver":"local","Group":"N/A","Labels":"com.docker.compose.project=` +
		matrixProject + `,com.docker.compose.version=5.0.2,com.docker.compose.volume=` + key +
		`","Mountpoint":"/var/lib/docker/volumes/` + matrixProject + `_` + key + `/_data","Name":"` +
		matrixProject + `_` + key + `","Scope":"local"}` + "\n"
}

// TestParseVolumeListPinnedDialect pins the parse face against the real
// binary's shapes: NDJSON rows (comma-joined Labels), the proven-empty 0-byte
// answer, engine-order input → sorted output, and typed refusals for
// anything this face cannot honestly read.
func TestParseVolumeListPinnedDialect(t *testing.T) {
	// 采证行序(cache 先于 dbdata);名字序同样是 cache < dbdata('c'<'d')。
	got, err := parseVolumeList([]byte(volumeLsRowCache+volumeLsRowDbdata), volumeLsProject)
	if err != nil {
		t.Fatalf("two-row NDJSON of the sampled dialect: %v", err)
	}
	if len(got) != 2 || got[0].Name != volumeLsProject+"_cache" || got[1].Name != volumeLsProject+"_dbdata" {
		t.Fatalf("rows = %+v, want [cache dbdata]", got)
	}
	if !strings.Contains(got[0].Labels, "com.docker.compose.project="+volumeLsProject) {
		t.Fatalf("labels not carried: %+v", got[0])
	}
	// 逆序输入(dbdata 先)→ 解析面按名排序(cache 先):读回呈现确定,
	// 不复刻引擎行序。
	reversed, err := parseVolumeList([]byte(volumeLsRowDbdata+volumeLsRowCache), volumeLsProject)
	if err != nil {
		t.Fatalf("reversed-order dialect: %v", err)
	}
	if reversed[0].Name != volumeLsProject+"_cache" || reversed[1].Name != volumeLsProject+"_dbdata" {
		t.Fatalf("reversed rows = %+v, want name-sorted [cache dbdata]", reversed)
	}

	// 空集 0 字节 = 证明缺席(在案方言),不是解析失败。
	empty, err := parseVolumeList([]byte(""), volumeLsProject)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty-set dialect: rows=%v err=%v, want a proven-empty listing", empty, err)
	}

	refusals := []struct {
		name   string
		stdout string
	}{
		{"garbage line", "garbage\n"},
		{"row without a name", `{"Labels":"com.docker.compose.project=` + volumeLsProject + `"}` + "\n"},
		{"row without the project label", `{"Name":"` + volumeLsProject + `_db","Labels":""}` + "\n"},
		{"name outside the engine grammar", `{"Name":"bad name\nhere","Labels":"com.docker.compose.project=` + volumeLsProject + `"}` + "\n"},
		{"name smuggles a path", `{"Name":"../etc","Labels":"com.docker.compose.project=` + volumeLsProject + `"}` + "\n"},
	}
	for _, r := range refusals {
		if _, err := parseVolumeList([]byte(r.stdout), volumeLsProject); err == nil {
			t.Fatalf("%s: the parse face accepted it — must refuse (fail-closed)", r.name)
		}
	}
}

// volumeProviderForTest scripts the volume read-back leg behind the standard
// engine-identity probe legs (version + all-zero network-ls).
func volumeProviderForTest(t *testing.T, volumeStdout string) (*Provider, *int) {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	listCalls := 0
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			if sameArgv(args, NetworkListArgs(engineProbeProject)) {
				return okRes(""), nil
			}
			panic("unexpected network-list argv " + fmt.Sprint(args))
		case ClassVolumeList:
			if !sameArgv(args, VolumeListArgs(matrixProject)) {
				panic("unexpected volume-list argv " + fmt.Sprint(args))
			}
			listCalls++
			return okRes(volumeStdout), nil
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	return p, &listCalls
}

// TestProjectVolumesAcceptsDerivedProjectVolumes pins the green arm: the
// label-filtered read-back settles Known=true with the engine's own names,
// sorted, project-scoped by the argv policy's derived-project pin.
func TestProjectVolumesAcceptsDerivedProjectVolumes(t *testing.T) {
	p, listCalls := volumeProviderForTest(t, matrixVolumeRow("dbdata")+matrixVolumeRow("cache"))

	r, err := p.ProjectVolumes(context.Background(), matrixAppID)
	if err != nil || !r.Known {
		t.Fatalf("ProjectVolumes = known:%t err=%v, want the proven read-back", r.Known, err)
	}
	if len(r.Observed) != 2 || r.Observed[0].Name != matrixProject+"_cache" || r.Observed[1].Name != matrixProject+"_dbdata" {
		t.Fatalf("observed = %+v, want the project's name-sorted volumes", r.Observed)
	}
	if *listCalls != 1 {
		t.Fatalf("volume list calls = %d, want 1", *listCalls)
	}
}

// TestProjectVolumesUnregisteredAppIsTypedNotFound: an app the registry
// cannot resolve answers the typed NOT_FOUND before any spawn (spec() 门).
func TestProjectVolumesUnregisteredAppIsTypedNotFound(t *testing.T) {
	p, listCalls := volumeProviderForTest(t, "")
	_, err := p.ProjectVolumes(context.Background(), "ghost-app")
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unregistered app err = %v, want NOT_FOUND", err)
	}
	if *listCalls != 0 {
		t.Fatalf("spawned %d legs for an unregistered app", *listCalls)
	}
}

// TestProjectVolumesDefiniteFailureIsKnown pins the observed-failure arm: a
// non-zero engine exit settles Known=true with the typed ExitError — the
// caller reads "the read failed", never "no volumes".
func TestProjectVolumesDefiniteFailureIsKnown(t *testing.T) {
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			return okRes(""), nil
		case ClassVolumeList:
			return exitRes(1, "", "docker: daemon down"), nil
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.ProjectVolumes(context.Background(), matrixAppID)
	if err == nil || !r.Known {
		t.Fatalf("definite failure = known:%t err=%v, want Known=true with the typed failure", r.Known, err)
	}
	exitErr, ok := AsExitError(err)
	if !ok || exitErr.Code != 1 {
		t.Fatalf("err = %v, want the observed ExitError", err)
	}
	if r.Observed != nil {
		t.Fatalf("definite failure carried observed volumes: %+v", r.Observed)
	}
}

// TestProjectVolumesUnprovableParks pins the honest-unknown arm: an
// unobservable leg (timeout) re-drives (bounded), adjudicates, then parks and
// degrades to the typed RuntimeUnavailable — Observed stays empty and Known
// false, so the apps settlement registers "unknown", never "none".
func TestProjectVolumesUnprovableParks(t *testing.T) {
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	park := &MemoryPark{}
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			return okRes(""), nil
		case ClassVolumeList:
			return executil.Result{}, timeoutErr()
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, Park: park, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.ProjectVolumes(context.Background(), matrixAppID)
	if err == nil || r.Known || !r.Parked {
		t.Fatalf("unprovable read = known:%t parked:%t err=%v, want the parked honest-unknown arm", r.Known, r.Parked, err)
	}
	if !IsRuntimeUnavailable(err) {
		t.Fatalf("err = %v, want the typed RuntimeUnavailable degradation", err)
	}
	if r.Observed != nil || len(park.Pending()) != 1 {
		t.Fatalf("parked record missing or observed carried: observed=%+v pending=%d", r.Observed, len(park.Pending()))
	}
}

// TestVolumeResidualRealDocker pins the ticket's PREMISE against the real
// engine (原则 9,2026-10-19 本机 docker 29.2.1 采证的复钉):a compose
// project with named volumes, brought down WITHOUT -v, keeps its volumes in
// the engine — and ProjectVolumes proves them before AND after the down.
// The cleanup removes the scratch volumes through the raw binary (the
// volume-DELETION class deliberately does not exist: 破坏性动作需产品决策).
func TestVolumeResidualRealDocker(t *testing.T) {
	needVerticalImage(t)
	ctx := context.Background()
	appID := "naslo-volume-residual"
	project := ProjectName(appID)

	dir := t.TempDir()
	file := filepath.Join(dir, "docker-compose.yml")
	compose := fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sleep", "600"]
    volumes:
      - dbdata:/var/lib/data
      - cache:/var/cache
volumes:
  dbdata:
  cache:
`, verticalImage)
	if err := os.WriteFile(file, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: appID, ComposeFile: file}); err != nil {
		t.Fatal(err)
	}
	p := verticalProvider(t, reg, realRun)

	rmVolumes := func() {
		out, err := exec.Command(dockerBin, "volume", "rm", project+"_dbdata", project+"_cache").CombinedOutput()
		if err != nil {
			t.Logf("cleanup volume rm: %v (%s)", err, out)
		}
	}
	t.Cleanup(func() {
		if r, err := p.Down(context.Background(), appID); err != nil {
			t.Logf("cleanup down: %v (parked=%v)", err, r.Parked)
		}
		rmVolumes()
	})

	if _, err := p.Up(ctx, appID); err != nil {
		t.Fatalf("up: %v", err)
	}
	during, err := p.ProjectVolumes(ctx, appID)
	if err != nil || !during.Known || len(during.Observed) != 2 {
		t.Fatalf("ProjectVolumes on the live project = known:%t rows:%d err=%v, want 2 proven volumes", during.Known, len(during.Observed), err)
	}

	// down(无 -v——argv.go 的 down 类钉死拒绝 -v):容器与网络拆除,
	// 卷必须仍在(ProjectVolumes 的票面前提)。
	if _, err := p.Down(ctx, appID); err != nil {
		t.Fatalf("down: %v", err)
	}
	after, err := p.ProjectVolumes(ctx, appID)
	if err != nil || !after.Known {
		t.Fatalf("ProjectVolumes after down: known:%t err=%v — the residual read must stay provable", after.Known, err)
	}
	names := make([]string, 0, len(after.Observed))
	for _, v := range after.Observed {
		names = append(names, v.Name)
	}
	want := []string{project + "_cache", project + "_dbdata"}
	if len(names) != 2 || names[0] != want[0] || names[1] != want[1] {
		t.Fatalf("residual volumes after down = %v, want %v (the ticket premise: down without -v keeps them)", names, want)
	}

	// 删卷后同一读回答「证明缺席」(0 字节空集方言):无残余结算的原型。
	rmVolumes()
	gone, err := p.ProjectVolumes(ctx, appID)
	if err != nil || !gone.Known || len(gone.Observed) != 0 {
		t.Fatalf("ProjectVolumes after volume rm = known:%t rows:%d err=%v, want the proven-empty listing", gone.Known, len(gone.Observed), err)
	}
}
