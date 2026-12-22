package composeparse

// engine_crosscheck_test.go — 真实引擎对拍(naslo-bvc 票面:真实引擎
// 对拍,docker compose config 渲染结果与 compose-go 投影的关键字段一致
// 性)。版本锚:compose-go v2.16.1 ↔ 引擎 5.0.2(architecture.md §7)。
//
// 对拍语义:同一 compose 文件,引擎渲染(config --format json)与本包
// 投影逐字段比对——服务集合、镜像、端口(发布/目标/协议/宿主 IP)、
// 卷(类型/源/目标/只读)、depends_on 条件、healthcheck。插值环境:总
// 对拍在同一进程环境下进行(shell > .env 的 compose 通用优先级);引擎
// 子进程形状(nasd 拉起的 executil 最小显式环境,零继承)下的插值同源
// 由 TestEngineCrossCheckSubprocessInterpolationParity 单独对拍钉住
// (naslo-r5mr)。
//
// 升级纪律:升级 docker compose 引擎版本时**同票重采对齐证据**——重跑
// 本测试,结论入票。docker 缺席时 SKIP(诚实缺席,不伪装通过);引擎
// 版本 ≠ 锚 5.0.2 时 t.Logf 大声提示(对拍仍有价值,但结论要注明实际
// 引擎版本)。`docker compose config` 是纯客户端渲染,不依赖 daemon。

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
)

// engineAnchorVersion 是当前版本锚的引擎侧(docker compose 5.0.2,
// architecture.md §7;升级时同票重采)。
const engineAnchorVersion = "5.0.2"

type engineProject struct {
	Services map[string]engineService `json:"services"`
}

type engineService struct {
	Image       string                  `json:"image"`
	Ports       []enginePort            `json:"ports"`
	Volumes     []engineVolume          `json:"volumes"`
	DependsOn   map[string]engineDepsOn `json:"depends_on"`
	Healthcheck *engineHealthcheck      `json:"healthcheck"`
	Profiles    []string                `json:"profiles"`
}

type enginePort struct {
	Published string `json:"published"`
	Target    int    `json:"target"`
	Protocol  string `json:"protocol"`
	HostIP    string `json:"host_ip"`
}

type engineVolume struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

type engineDepsOn struct {
	Condition string `json:"condition"`
	Required  bool   `json:"required"`
}

type engineHealthcheck struct {
	Test        []string `json:"test"`
	Interval    string   `json:"interval"`
	Timeout     string   `json:"timeout"`
	StartPeriod string   `json:"start_period"`
	Retries     int      `json:"retries"`
	Disable     bool     `json:"disable"`
}

// requireEngine 校验引擎在场并报告版本锚状态(缺席 = SKIP,版本漂移 =
// 大声提示)。
func requireEngine(t *testing.T) context.Context {
	t.Helper()
	bin, err := exec.LookPath("docker")
	if err != nil {
		t.Skipf("docker binary not on PATH; engine cross-check needs the pinned engine (anchor %s)", engineAnchorVersion)
	}
	out, err := exec.Command(bin, "compose", "version", "--short").Output()
	if err != nil {
		t.Skipf("docker compose version unreadable (%v); cross-check needs the pinned engine", err)
	}
	version := strings.TrimSpace(string(out))
	if version != engineAnchorVersion {
		t.Logf("WARNING: engine version = %s, anchor = %s (对拍结论须注明实际引擎版本;升级引擎时同票重采)", version, engineAnchorVersion)
	}
	return t.Context()
}

func engineRender(t *testing.T, ctx context.Context, file string) engineProject {
	t.Helper()
	out, err := exec.CommandContext(ctx, "docker", "compose",
		"-f", file, "config", "--format", "json").Output()
	if err != nil {
		t.Fatalf("docker compose config %s: %v\nstderr/stdout: %s", file, err, out)
	}
	var proj engineProject
	if err := json.Unmarshal(out, &proj); err != nil {
		t.Fatalf("engine render %s is not JSON: %v", file, err)
	}
	return proj
}

// TestEngineCrossCheckFull 总 fixture 对拍:投影关键字段与引擎渲染一致。
func TestEngineCrossCheckFull(t *testing.T) {
	ctx := requireEngine(t)
	file, _ := filepath.Abs(filepath.Join("testdata", "full", "compose.yaml"))

	got, err := testParser(t).Parse(ctx, Request{Path: file})
	if err != nil {
		t.Fatalf("composeparse: %v", err)
	}
	want := engineRender(t, ctx, file)

	if len(got.Services) != len(want.Services) {
		t.Fatalf("service count: projection %d (%v) vs engine %d (%v)",
			len(got.Services), names(got.Services), len(want.Services), engineNames(want.Services))
	}
	for _, s := range got.Services {
		es, ok := want.Services[s.Name]
		if !ok {
			t.Errorf("service %q in projection but not in engine render", s.Name)
			continue
		}
		if s.Image != es.Image {
			t.Errorf("%s.Image: projection %q vs engine %q", s.Name, s.Image, es.Image)
		}
		if len(s.Ports) != len(es.Ports) {
			t.Errorf("%s ports: projection %d vs engine %d", s.Name, len(s.Ports), len(es.Ports))
		} else {
			for i, p := range s.Ports {
				e := es.Ports[i]
				if p.Published != e.Published || p.Target != e.Target || p.Protocol != e.Protocol || p.HostIP != e.HostIP {
					t.Errorf("%s ports[%d]: projection %+v vs engine %+v", s.Name, i, p, e)
				}
			}
		}
		if len(s.Volumes) != len(es.Volumes) {
			t.Errorf("%s volumes: projection %d vs engine %d", s.Name, len(s.Volumes), len(es.Volumes))
		} else {
			for i, v := range s.Volumes {
				e := es.Volumes[i]
				if v.Kind != e.Type || v.Source != e.Source || v.Target != e.Target || v.ReadOnly != e.ReadOnly {
					t.Errorf("%s volumes[%d]: projection %+v vs engine %+v", s.Name, i, v, e)
				}
			}
		}
		if len(s.DependsOn) != len(es.DependsOn) {
			t.Errorf("%s depends_on: projection %d vs engine %d", s.Name, len(s.DependsOn), len(es.DependsOn))
		} else {
			for _, d := range s.DependsOn {
				e, ok := es.DependsOn[d.Service]
				if !ok {
					t.Errorf("%s depends_on %q: absent in engine render", s.Name, d.Service)
					continue
				}
				if d.Condition != e.Condition || d.Required != e.Required {
					t.Errorf("%s depends_on %s: projection %+v vs engine %+v", s.Name, d.Service, d, e)
				}
			}
		}
		compareHealthcheck(t, s.Name, s.Healthcheck, es.Healthcheck)
	}
}

// TestEngineCrossCheckIncludeAndExtends include/extends 的引擎一致性:
// 递归组合与跨文件继承在引擎渲染里同样成立,服务集合一致。
func TestEngineCrossCheckIncludeAndExtends(t *testing.T) {
	ctx := requireEngine(t)
	parser := testParser(t)

	for _, rel := range []string{
		filepath.Join("include-main", "compose.yaml"),
		filepath.Join("extends-child", "compose.yaml"),
	} {
		file, _ := filepath.Abs(filepath.Join("testdata", rel))
		got, err := parser.Parse(ctx, Request{Path: file})
		if err != nil {
			t.Fatalf("composeparse %s: %v", rel, err)
		}
		want := engineRender(t, ctx, file)
		for name := range want.Services {
			if _, ok := containsService(got, name); !ok {
				t.Errorf("%s: service %q in engine render but not in projection (%v)", rel, name, names(got.Services))
			}
		}
		for _, s := range got.Services {
			if _, ok := want.Services[s.Name]; !ok {
				t.Errorf("%s: service %q in projection but not in engine render", rel, s.Name)
			}
		}
	}
	// extends 的字段合入引擎同源:child 的镜像与 restart 在引擎渲染一致
	child, _ := filepath.Abs(filepath.Join("testdata", "extends-child", "compose.yaml"))
	want := engineRender(t, ctx, child)
	if es, ok := want.Services["child"]; ok && es.Image != "alpine:3.20" {
		t.Errorf("engine child.Image = %q, want extended alpine:3.20", es.Image)
	}
}

// TestEngineCrossCheckFailureParity 失败路径对拍:本包 typed 拒绝的声明
// 引擎同样拒绝(预检结论与引擎接受度一致性;引擎读回仍是唯一裁决者,
// 预检只是提前给出诚实失败)。
func TestEngineCrossCheckFailureParity(t *testing.T) {
	ctx := requireEngine(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	decl := "services:\n  web:\n    image: nginx\n    no_such_field: false\n"
	if err := writeFile(file, decl); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if _, err := testParser(t).Parse(ctx, Request{Path: file}); err == nil {
		t.Fatal("composeparse accepted an unknown field; want typed reject")
	}
	out, err := exec.CommandContext(ctx, "docker", "compose", "-f", file, "config").CombinedOutput()
	if err == nil {
		t.Errorf("engine accepted the same declaration; parity broken\nengine output: %s", out)
	} else if !strings.Contains(string(out), "no_such_field") {
		t.Errorf("engine rejection does not name the offending field (out: %s)", out)
	}
}

// TestEngineCrossCheckSubprocessInterpolationParity 插值环境对拍
// (naslo-r5mr 票面验收:预检插值 == 引擎子进程实际插值)。引擎以 nasd
// 拉起形状渲染——executil 最小显式环境(PATH/HOME 钉定值,零继承,
// registry.go buildEnv 基座;生产装配当前不传 DOCKER_HOST),而预检在
// nasd 进程环境被同名键污染(TZ/PORT/VER)的进程中解析。四个插值腿各
// 落一个投影字段(image/发布端口/卷源×2;发布端口被两侧解析器同样
// 钉死为数字,非数字腿走卷路径段),两侧逐字段一致。同名字典逐腿钉:
//   - VER:params(≡ 引擎侧 .env)赢过声明默认,nasd 进程键不漏进;
//   - TZ:基座与 params 均无 → 声明默认(进程键 Asia/Shanghai 不算数);
//   - PORT:同上(进程键 9999 不算数);
//   - HOME:钉定基座,压过 .env(引擎侧子进程 env > .env)。
func TestEngineCrossCheckSubprocessInterpolationParity(t *testing.T) {
	ctx := requireEngine(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	decl := "services:\n" +
		"  web:\n" +
		"    image: \"nginx:${VER:-1.27}\"\n" +
		"    ports:\n" +
		"      - \"${PORT:-8080}:80\"\n" +
		"    volumes:\n" +
		"      - \"/srv/${TZ:-utc}/data:/tz\"\n" +
		"      - \"${HOME}/r5mr-pin:/data\"\n"
	if err := writeFile(file, decl); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	// VER 的 params 腿按 Generic 安装流程同源放置:Request.Env ≡ 引擎侧
	// 同目录 .env(placeEnvFile 的形状),两侧各自从自己的那条腿拿到
	// 同一值——对拍才有非空前提。
	if err := writeFile(filepath.Join(dir, ".env"), "VER=3.3-from-params\n"); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	// nasd 进程形状:恰含与 compose 变量同名的键(票面触发形状)。
	t.Setenv("TZ", "Asia/Shanghai")
	t.Setenv("PORT", "9999")
	t.Setenv("VER", "9.9-from-nasd-env")

	got, err := testParser(t).Parse(ctx, Request{Path: file,
		Env: map[string]string{"VER": "3.3-from-params"}})
	if err != nil {
		t.Fatalf("composeparse: %v", err)
	}
	web, ok := containsService(got, "web")
	if !ok {
		t.Fatalf("web absent in projection (%v)", names(got.Services))
	}

	// 引擎子进程形状:executil buildEnv 的钉定基座,零继承。
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", file, "config", "--format", "json")
	cmd.Env = []string{
		"PATH=" + executil.DefaultChildPATH,
		"HOME=" + executil.ChildHOME(),
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config (subprocess env): %v\noutput: %s", err, out)
	}
	var want engineProject
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatalf("engine render is not JSON: %v", err)
	}
	es, ok := want.Services["web"]
	if !ok {
		t.Fatalf("web absent in engine render (%v)", engineNames(want.Services))
	}

	// 引擎侧前提自钉:最小环境形状下引擎必须渲染出这四条——否则对拍
	// 空转(引擎吃到了测试进程环境,形状失真),先炸前提。
	if es.Image != "nginx:3.3-from-params" || len(es.Ports) != 1 ||
		es.Ports[0].Published != "8080" {
		t.Fatalf("engine subprocess render broke the fixture premise: image=%q ports=%+v (render: %s)",
			es.Image, es.Ports, out)
	}
	if len(es.Volumes) != 2 || es.Volumes[0].Source != "/srv/utc/data" ||
		es.Volumes[1].Source != executil.ChildHOME()+"/r5mr-pin" {
		t.Fatalf("engine subprocess volume sources broke the fixture premise: %+v", es.Volumes)
	}

	// 逐字段对拍:预检投影 vs 引擎子进程实际插值。
	if web.Image != es.Image {
		t.Errorf("image: projection %q vs engine-subprocess %q", web.Image, es.Image)
	}
	if len(web.Ports) != len(es.Ports) {
		t.Errorf("ports: projection %d vs engine-subprocess %d", len(web.Ports), len(es.Ports))
	} else if web.Ports[0].Published != es.Ports[0].Published {
		t.Errorf("ports[0].published: projection %q vs engine-subprocess %q",
			web.Ports[0].Published, es.Ports[0].Published)
	}
	if len(web.Volumes) != len(es.Volumes) {
		t.Errorf("volumes: projection %d vs engine-subprocess %d", len(web.Volumes), len(es.Volumes))
	} else {
		for i := range es.Volumes {
			if web.Volumes[i].Source != es.Volumes[i].Source {
				t.Errorf("volumes[%d].source: projection %q vs engine-subprocess %q",
					i, web.Volumes[i].Source, es.Volumes[i].Source)
			}
		}
	}
}

func compareHealthcheck(t *testing.T, svc string, got *Healthcheck, want *engineHealthcheck) {
	t.Helper()
	switch {
	case got == nil && want == nil:
		return
	case got == nil || want == nil:
		t.Errorf("%s healthcheck presence: projection %v vs engine %v", svc, got != nil, want != nil)
		return
	}
	if !slices.Equal(got.Test, want.Test) {
		t.Errorf("%s healthcheck test: projection %v vs engine %v", svc, got.Test, want.Test)
	}
	if d := parseEngineDuration(t, svc, "interval", want.Interval); d != got.Interval {
		t.Errorf("%s healthcheck interval: projection %v vs engine %s", svc, got.Interval, want.Interval)
	}
	if d := parseEngineDuration(t, svc, "timeout", want.Timeout); d != got.Timeout {
		t.Errorf("%s healthcheck timeout: projection %v vs engine %s", svc, got.Timeout, want.Timeout)
	}
	if d := parseEngineDuration(t, svc, "start_period", want.StartPeriod); d != got.StartPeriod {
		t.Errorf("%s healthcheck start_period: projection %v vs engine %s", svc, got.StartPeriod, want.StartPeriod)
	}
	if uint64(want.Retries) != got.Retries {
		t.Errorf("%s healthcheck retries: projection %d vs engine %d", svc, got.Retries, want.Retries)
	}
	if got.Disable != want.Disable {
		t.Errorf("%s healthcheck disable: projection %v vs engine %v", svc, got.Disable, want.Disable)
	}
}

func parseEngineDuration(t *testing.T, svc, field, raw string) time.Duration {
	t.Helper()
	if raw == "" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		t.Fatalf("%s healthcheck %s: engine duration %q unparseable: %v", svc, field, raw, err)
	}
	return d
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func engineNames(services map[string]engineService) []string {
	out := make([]string, 0, len(services))
	for name := range services {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
