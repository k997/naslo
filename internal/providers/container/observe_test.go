package container

// observe_test.go — 引擎全量容器观察腿钉测(naslo-6xx.15):解析面以
// 本机 docker 29.2.1 的真实字节钉死(原则 9:实机采证,在案样本逐字
// 入测——含 label 值自带逗号/等号的歧义样本与多文件 config_files),
// 三值合同逐臂(绿读回 / podman 判别在门 / 探测失败不 latch / 确定失
// 败 Known=true / 不可读降级 park)。真引擎全链竖切由 apps 域
// discovery_vertical_test.go 承载(生产门序 + 生产解析 + 真二进制)。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 在案字节(2026-10-08 本机 docker 29.2.1,`docker ps --format json`
// 逐行;label 值含逗号的样本 = immich depends_on;值含逗号+等号+引号
// 的样本 = cloudflared CI_DOCKER_VERSION——通用 label 切分不可判定的
// 在案证明,observe.go 文件头)。
const (
	psLineComposeManaged = `{"Command":"\"tini -- /bin/bash -…\"","CreatedAt":"2026-10-07 07:51:59 +0800 CST","ID":"c30ec8c8f6e8","Image":"ghcr.io/immich-app/immich-server:v3.2.4","Labels":"com.docker.compose.config-hash=97cb73a6,com.docker.compose.container-number=1,com.docker.compose.depends_on=database:service_started:false,redis:service_started:false,com.docker.compose.oneoff=False,com.docker.compose.project.config_files=/tmp/ext/cloudflared/compose.yaml,com.docker.compose.project.working_dir=/tmp/ext/cloudflared,com.docker.compose.project=nas-fe5b640c8ad9dcc3,com.docker.compose.service=immich-server,com.docker.compose.version=5.0.2,org.opencontainers.image.title=immich","LocalVolumes":"0","Mounts":"/tmp/x:/mnt","Names":"nas-fe5b640c8ad9dcc3-immich-server-1","Networks":"nas-fe5b640c8ad9dcc3_app","Platform":null,"Ports":"127.0.0.1:34687->2283/tcp","RunningFor":"23 hours ago","Size":"0B","State":"running","Status":"Up 23 hours (healthy)"}`

	psLineStandaloneMessyLabels = `{"Command":"\"cloudflared --no-au…\"","CreatedAt":"2026-09-26 19:42:24 +0800 CST","ID":"3fd7affb7ce0","Image":"cloudflare/cloudflared","Labels":"CI_DOCKER_VERSION={\"Platform\": {\"Name\": \"Docker Engine\"}, \"Version\": \"29.5.3\", \"Arch\": \"amd64\"},CI_GIT_COMMIT=96d39adbc812,com.docker.compose.config-hash=3940f77a,com.docker.compose.container-number=1,com.docker.compose.oneoff=False,com.docker.compose.project.config_files=/home/kong/.compose/cloudflared/compose.yaml,com.docker.compose.project.working_dir=/home/kong/.compose/cloudflared,com.docker.compose.project=cloudflared,com.docker.compose.service=cloudflared,com.docker.compose.version=5.0.2,org.opencontainers.image.source=https://github.com/cloudflare/cloudflared","LocalVolumes":"0","Mounts":"","Names":"cloudflared-cloudflared-1","Networks":"host","Platform":null,"Ports":"","RunningFor":"11 days ago","Size":"0B","State":"running","Status":"Up 43 hours"}`

	psLineMultiFile = `{"ID":"aaa9bb8cc7dd","Names":"stack-app-1","Image":"busybox","State":"running","Labels":"com.docker.compose.project.config_files=/srv/stack/compose.yaml,/srv/stack/override.yaml,com.docker.compose.project.working_dir=/srv/stack,com.docker.compose.project=stack,com.docker.compose.service=app"}`

	psLineForgedProjectLabel = `{"ID":"bbb8cc8dd8ee","Names":"sneaky-1","Image":"busybox","State":"running","Labels":"aaa=,com.docker.compose.project=evil,x=y,com.docker.compose.project=goodone"}`
)

func TestParseContainerPsDialect(t *testing.T) {
	out, err := parseContainerPs([]byte(strings.Join([]string{
		psLineComposeManaged, psLineStandaloneMessyLabels, psLineMultiFile,
	}, "\n") + "\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("parsed %d rows, want 3: %+v", len(out), out)
	}

	// compose 管理容器:项目锚 + 单文件声明锚(词法边界在 label 值含
	// 逗号的 depends_on 旁仍无歧义)。
	c := out[0]
	if c.ID != "c30ec8c8f6e8" || c.State != "running" || c.Name != "nas-fe5b640c8ad9dcc3-immich-server-1" {
		t.Fatalf("identity facts = %+v", c)
	}
	if c.Project != "nas-fe5b640c8ad9dcc3" {
		t.Fatalf("project anchor = %q, want nas-fe5b640c8ad9dcc3", c.Project)
	}
	if c.ComposePath != "/tmp/ext/cloudflared/compose.yaml" || c.MultiFileCompose {
		t.Fatalf("config evidence = %q multi=%v", c.ComposePath, c.MultiFileCompose)
	}

	// 独立容器:值含逗号/等号/引号的 label 之侧,compose 锚仍读得出
	// (词法有界解析,不做通用切分)。
	s := out[1]
	if s.ID != "3fd7affb7ce0" || s.Project != "cloudflared" {
		t.Fatalf("standalone = %+v", s)
	}
	if s.ComposePath != "/home/kong/.compose/cloudflared/compose.yaml" {
		t.Fatalf("standalone config evidence = %q", s.ComposePath)
	}

	// 多文件声明证据:如实标 MultiFileCompose,首文件之外不猜。
	m := out[2]
	if !m.MultiFileCompose || m.ComposePath != "/srv/stack/compose.yaml" {
		t.Fatalf("multi-file = %q multi=%v, want first file + honest multi flag", m.ComposePath, m.MultiFileCompose)
	}
}

func TestParseContainerPsHonestArms(t *testing.T) {
	// 空输出 = 空清单(诚实事实,不是解析失败)。
	out, err := parseContainerPs(nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("empty listing = (%+v, %v)", out, err)
	}

	// 非 JSON 行:整个清单不可证(不静默丢行)。
	if _, err := parseContainerPs([]byte("not json\n")); err == nil {
		t.Fatal("non-JSON line accepted")
	}

	// 缺身份事实:不可证。
	if _, err := parseContainerPs([]byte(`{"Names":"x","State":"running"}` + "\n")); err == nil {
		t.Fatal("identity-less row accepted")
	}

	// 方言漂移防御:Labels 渲染为对象(未来引擎形状)→ 整行失败,落
	// settle 的诚实不可证臂——不把漂移误读成零容器。
	if _, err := parseContainerPs([]byte(`{"ID":"aaaaaaaaaaaa","Names":"x","State":"running","Labels":{"com.docker.compose.project":"p"}}` + "\n")); err == nil {
		t.Fatal("object-shaped Labels accepted (dialect drift must fail closed)")
	}

	// 伪造项目标签:首个语法匹配胜出(observe.go 文件头残差——标签是
	// 容器属主可控证据,导入的权威闸是 ID 现场重验,不在本解析面)。
	out, err = parseContainerPs([]byte(psLineForgedProjectLabel + "\n"))
	if err != nil {
		t.Fatalf("forged label parse: %v", err)
	}
	if out[0].Project != "evil" {
		t.Fatalf("forged project = %q (first grammar match wins, residual documented)", out[0].Project)
	}
}

// psScriptedRun 是观察腿的注入缝:绿探测 + 逐类应答脚本。
type psScriptedRun struct {
	calls     map[string]int
	psStdout  func(call int) (string, error)
	psExit    int
	versionFn func() (executil.Result, error)
}

func (r *psScriptedRun) Run(_ context.Context, class string, args, _ []string) (executil.Result, error) {
	r.calls[class]++
	switch class {
	case ClassVersion:
		if r.versionFn != nil {
			return r.versionFn()
		}
		return okRes(dockerGreenVersion), nil
	case ClassNetworkList:
		// 引擎判别腿2(engine.go):全零派生项目的 network-ls,绿臂答
		// docker 空集方言(0 字节)。
		if !sameArgv(args, NetworkListArgs(engineProbeProject)) {
			panic("engine probe: network-ls spawned outside the zero-project probe argv")
		}
		return okRes(""), nil
	case ClassContainerPs:
		if !sameArgv(args, ContainerPsArgs()) {
			panic("container-ps spawned outside the pinned argv")
		}
		if r.psExit != 0 {
			return executil.Result{ExitCode: r.psExit, Stderr: []byte("daemon gone")}, nil
		}
		if r.psStdout == nil {
			return okRes(""), nil
		}
		out, err := r.psStdout(r.calls[ClassContainerPs])
		if err != nil {
			return executil.Result{}, err
		}
		return okRes(out), nil
	}
	panic("unexpected class " + class)
}

func newPsProvider(t *testing.T, run RunFunc) *Provider {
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

func TestEngineContainersGreenReadBack(t *testing.T) {
	run := &psScriptedRun{calls: map[string]int{},
		psStdout: func(int) (string, error) {
			return psLineComposeManaged + "\n" + psLineStandaloneMessyLabels + "\n", nil
		}}
	p := newPsProvider(t, run.Run)

	r, err := p.EngineContainers(context.Background())
	if err != nil {
		t.Fatalf("engine containers: %v", err)
	}
	if !r.Known || len(r.Observed) != 2 {
		t.Fatalf("receipt = %+v err=%v, want Known with 2 listings", r, err)
	}
	if r.Observed[0].Project != "nas-fe5b640c8ad9dcc3" || r.Observed[1].Project != "cloudflared" {
		t.Fatalf("listings = %+v", r.Observed)
	}
	if run.calls[ClassContainerPs] != 1 {
		t.Fatalf("container-ps calls = %d, want exactly one read leg", run.calls[ClassContainerPs])
	}
}

func TestEngineContainersPodmanRefusalAtGate(t *testing.T) {
	// 引擎判别在门:podman banner → typed 拒绝,ps 腿根本不 spawn。
	run := &psScriptedRun{calls: map[string]int{},
		versionFn: func() (executil.Result, error) {
			return executil.Result{Stderr: podmanBannerLine(t)}, nil
		}}
	p := newPsProvider(t, run.Run)

	_, err := p.EngineContainers(context.Background())
	requireEngineUnsupported(t, err, podmanBannerEvidence)
	if run.calls[ClassContainerPs] != 0 {
		t.Fatalf("container-ps spawned %d times on a non-docker engine", run.calls[ClassContainerPs])
	}
}

func TestEngineContainersProbeFailureNotLatched(t *testing.T) {
	// 探测失败(daemon 未起):typed 降级且不 latch——下一次动词重探。
	calls := 0
	run := &psScriptedRun{calls: map[string]int{},
		versionFn: func() (executil.Result, error) {
			calls++
			return executil.Result{}, errs.E(executil.CodeTimeout, "scripted timeout")
		}}
	p := newPsProvider(t, run.Run)

	_, err := p.EngineContainers(context.Background())
	if !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("probe failure = %v, want %s", err, CodeRuntimeUnavailable)
	}
	if _, err := p.EngineContainers(context.Background()); !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("second verb = %v, want a fresh probe (not latched)", err)
	}
	if calls != 2 {
		t.Fatalf("version probe calls = %d, want 2 (re-probed)", calls)
	}
}

func TestEngineContainersDefiniteAndUnprovableArms(t *testing.T) {
	// 非零退出:确定失败 Known=true(ExitError),不重驱。
	run := &psScriptedRun{calls: map[string]int{}, psExit: 1}
	p := newPsProvider(t, run.Run)
	r, err := p.EngineContainers(context.Background())
	if err == nil || r.Known != true {
		t.Fatalf("nonzero exit = (%+v, %v), want Known=true definite failure", r, err)
	}
	if _, ok := AsExitError(err); !ok {
		t.Fatalf("err = %v, want ExitError", err)
	}
	if run.calls[ClassContainerPs] != 1 {
		t.Fatalf("definite failure re-driven: %d calls", run.calls[ClassContainerPs])
	}

	// exit 0 但答案不可读:重驱 → 裁决(同幂等读重跑)→ 仍不可读则
	// park + RuntimeUnavailable(不谎报空清单)。
	run2 := &psScriptedRun{calls: map[string]int{},
		psStdout: func(int) (string, error) { return "garbage\n", nil }}
	p2 := newPsProvider(t, run2.Run)
	r2, err := p2.EngineContainers(context.Background())
	if r2.Known || !r2.Parked || err == nil {
		t.Fatalf("unparseable listing = (%+v, %v), want Known=false parked", r2, err)
	}
	if !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("unprovable arm err = %v, want %s", err, CodeRuntimeUnavailable)
	}
	// 1 次原腿 + 1 次重驱(maxRedrive 默认 1)+ 1 次裁决腿。
	if run2.calls[ClassContainerPs] != 3 {
		t.Fatalf("unprovable leg calls = %d, want 3 (send/redrive/adjudicate)", run2.calls[ClassContainerPs])
	}
}
