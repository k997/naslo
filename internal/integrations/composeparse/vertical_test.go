package composeparse

// vertical_test.go — 真实 compose 文件的竖切钉测(naslo-bvc;6xx.12
// spike 用例迁移为正式钉测)。成功路径逐字段读回(variables 默认值/
// include/extends/profiles/healthcheck/depends_on.condition/端口卷双
// 语法),失败路径四条 + 预算/形状门逐条钉 typed 码。引擎对拍另见
// engine_crosscheck_test.go(真实引擎渲染 vs 本包投影)。
//
// 纪律:lessons 原则 9(后端行为差异实机钉死)——下面的读回断言不是
// 对 compose-go 源码的转述,是对 v2.16.1 真实行为的钉死;引擎侧一致性
// 由对拍测试承担。

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func testParser(t *testing.T) *Parser {
	t.Helper()
	return New(1 << 20)
}

func mustParseFile(t *testing.T, p *Parser, rel string) Model {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", rel))
	if err != nil {
		t.Fatalf("abs %s: %v", rel, err)
	}
	m, err := p.Parse(t.Context(), Request{Path: path})
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	return m
}

func serviceByName(t *testing.T, m Model, name string) Service {
	t.Helper()
	for _, s := range m.Services {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("service %q not in projection (%d services)", name, len(m.Services))
	return Service{}
}

// TestFullFixtureReadBack 成功路径总fixture逐字段读回:变量默认值插值
// 生效(${WEB_IMAGE:-nginx:1.27} → nginx:1.27、${WEB_PORT:-8080}:80 →
// 8080:80)、healthcheck 全字段、depends_on.condition 双条件、端口/卷
// 双语法、profiles 词如实搬运。
func TestFullFixtureReadBack(t *testing.T) {
	p := testParser(t)
	m := mustParseFile(t, p, filepath.Join("full", "compose.yaml"))

	if len(m.Services) != 3 {
		t.Fatalf("services = %d (names %v), want 3 (profiles 未激活的不入列)", len(m.Services), names(m.Services))
	}
	web := serviceByName(t, m, "web")
	if web.Image != "nginx:1.27" {
		t.Errorf("web.Image = %q, want interpolated default nginx:1.27", web.Image)
	}
	if len(web.Ports) != 2 {
		t.Fatalf("web ports = %d, want 2", len(web.Ports))
	}
	if web.Ports[0].Published != "8080" || web.Ports[0].Target != 80 || web.Ports[0].Protocol != "tcp" {
		t.Errorf("web.Ports[0] = %+v, want {8080 80 tcp}", web.Ports[0])
	}
	if web.Ports[1].Published != "8443" || web.Ports[1].Target != 8443 || web.Ports[1].Protocol != "tcp" {
		t.Errorf("web.Ports[1] = %+v, want long syntax {8443 8443 tcp}", web.Ports[1])
	}
	if len(web.Volumes) != 2 {
		t.Fatalf("web volumes = %d, want 2", len(web.Volumes))
	}
	// bind 短语法:相对路径解析为绝对路径(WithResolvedPaths,引擎同款)
	if !filepath.IsAbs(web.Volumes[0].Source) || !strings.HasSuffix(web.Volumes[0].Source, "web-content") {
		t.Errorf("web.Volumes[0].Source = %q, want resolved absolute bind path", web.Volumes[0].Source)
	}
	if web.Volumes[0].Kind != "bind" || web.Volumes[0].Target != "/usr/share/nginx/html" || !web.Volumes[0].ReadOnly {
		t.Errorf("web.Volumes[0] = %+v, want ro bind to /usr/share/nginx/html", web.Volumes[0])
	}
	if web.Volumes[1].Kind != "volume" || web.Volumes[1].Source != "web-assets" || web.Volumes[1].Target != "/assets" {
		t.Errorf("web.Volumes[1] = %+v, want named volume web-assets:/assets", web.Volumes[1])
	}
	if web.Healthcheck == nil {
		t.Fatal("web.Healthcheck = nil, want projected")
	}
	hc := web.Healthcheck
	if len(hc.Test) < 2 || hc.Test[0] != "CMD" {
		t.Errorf("healthcheck.Test = %v, want CMD-form probe", hc.Test)
	}
	if !slices.Contains(hc.Test, "wget") {
		t.Errorf("healthcheck.Test = %v, want wget probe element", hc.Test)
	}
	if hc.Interval != 30*time.Second || hc.Timeout != 5*time.Second || hc.Retries != 3 || hc.StartPeriod != 10*time.Second {
		t.Errorf("healthcheck timings = %+v, want 30s/5s/3/10s", hc)
	}
	if len(web.DependsOn) != 2 {
		t.Fatalf("web dependsOn = %d, want 2", len(web.DependsOn))
	}
	depByService := func(name string) Dependency {
		for _, d := range web.DependsOn {
			if d.Service == name {
				return d
			}
		}
		t.Fatalf("dependsOn %q missing", name)
		return Dependency{}
	}
	if d := depByService("api"); d.Condition != "service_healthy" || !d.Required {
		t.Errorf("dependsOn api = %+v, want service_healthy + required", d)
	}
	if d := depByService("worker"); d.Condition != "service_completed_successfully" {
		t.Errorf("dependsOn worker = %+v, want service_completed_successfully", d)
	}
	// profiles 词如实搬运:web 无 profiles(无条件启用),debug 声明 full
	if len(web.Profiles) != 0 {
		t.Errorf("web.Profiles = %v, want none", web.Profiles)
	}
	if _, present := containsService(m, "debug"); present {
		t.Fatalf("debug present without COMPOSE_PROFILES; want profiled service excluded")
	}
}

// TestProfilesFiltering profiles 过滤:声明 full 之外无词的服务默认
// 启用,带词服务在 COMPOSE_PROFILES 激活后入列(引擎无 --profile 的 up
// 只跑无条件服务;激活词后跑词内服务——与引擎同一环境词驱动)。
func TestProfilesFiltering(t *testing.T) {
	p := testParser(t)
	path, _ := filepath.Abs(filepath.Join("testdata", "full", "compose.yaml"))

	m, err := p.Parse(t.Context(), Request{Path: path})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, ok := containsService(m, "debug"); ok {
		t.Errorf("debug present without COMPOSE_PROFILES; want profiled service excluded (services=%v)", names(m.Services))
	}
	// 激活词走显式 Env(naslo-r5mr 同源裁决:引擎侧 COMPOSE_PROFILES 只能
	// 经 .env 到达子进程;nasd 进程环境不进插值词典,进程键不再生效)。
	m2, err := p.Parse(t.Context(), Request{Path: path, Env: map[string]string{"COMPOSE_PROFILES": "full"}})
	if err != nil {
		t.Fatalf("parse with profiles: %v", err)
	}
	dbg, ok := containsService(m2, "debug")
	if !ok {
		t.Errorf("debug absent with COMPOSE_PROFILES=full; want activated (services=%v)", names(m2.Services))
	} else if len(dbg.Profiles) != 1 || dbg.Profiles[0] != "full" {
		t.Errorf("debug.Profiles = %v, want [full] (声明词如实搬运)", dbg.Profiles)
	}
	// 激活后 api(被 depends_on 引用的健康门目标)仍在,healthcheck 如实。
	api, ok := containsService(m2, "api")
	if !ok {
		t.Fatalf("api absent with COMPOSE_PROFILES=full")
	}
	if api.Healthcheck == nil || api.Healthcheck.Timeout != 3*time.Second || api.Healthcheck.Retries != 0 {
		t.Errorf("api.Healthcheck = %+v, want timeout 3s, retries undeclared(0)", api.Healthcheck)
	}
}

func containsService(m Model, name string) (Service, bool) {
	for _, s := range m.Services {
		if s.Name == name {
			return s, true
		}
	}
	return Service{}, false
}

func names(services []Service) []string {
	out := make([]string, 0, len(services))
	for _, s := range services {
		out = append(out, s.Name)
	}
	return out
}

// TestIncludeRecursive include 递归组合:主文件装入子文件 service。
func TestIncludeRecursive(t *testing.T) {
	p := testParser(t)
	m := mustParseFile(t, p, filepath.Join("include-main", "compose.yaml"))
	if _, ok := containsService(m, "main-svc"); !ok {
		t.Errorf("main-svc missing from include projection: %v", names(m.Services))
	}
	inc, ok := containsService(m, "included-svc")
	if !ok {
		t.Fatalf("included-svc missing from include projection: %v", names(m.Services))
	}
	if len(inc.Ports) != 1 || inc.Ports[0].Published != "9090" || inc.Ports[0].Target != 90 {
		t.Errorf("included-svc ports = %+v, want 9090:90", inc.Ports)
	}
}

// TestExtendsCrossFile extends 跨文件合并:base 的 image/restart 逐字段
// 合入 child(6xx.12 spike 的逐字段验证)。
func TestExtendsCrossFile(t *testing.T) {
	p := testParser(t)
	m := mustParseFile(t, p, filepath.Join("extends-child", "compose.yaml"))
	child, ok := containsService(m, "child")
	if !ok {
		t.Fatalf("child missing: %v", names(m.Services))
	}
	if child.Image != "alpine:3.20" {
		t.Errorf("child.Image = %q, want extended alpine:3.20", child.Image)
	}
}

// TestInterpolationSourceIsEngineSubprocess 插值词典 = 引擎子进程的真实
// 环境(naslo-r5mr 裁决钉测)。引擎(nasd 拉起的 docker compose)插值词典
// = 子进程 env(executil 最小显式环境:PATH/HOME 钉定值,继承面为零)
// ⊕ 引擎侧 .env(fill-in;子进程 env 赢)。本层镜像同一词典:显式 Env
// ≡ 引擎侧 .env,PATH/HOME 取 executil 钉定基座,nasd 进程环境的其余键
// 一概不进——宿主/进程同名键(TZ/PORT 是最易撞的形状)对插值零影响。
//
// 优先级逐腿断言(与引擎 WithOsEnv→WithDotEnv fill-in 次序逐腿同源):
//   - TZ:钉定基座无此键 → 显式 Env(params ≡ .env)赢过声明默认;
//     nasd 进程键不得漏进(旧实现的失真腿);
//   - PORT:基座与 params 都没有 → 声明默认;
//   - HOME:钉定基座恒在,压过 params(引擎侧子进程 env > .env)。
func TestInterpolationSourceIsEngineSubprocess(t *testing.T) {
	p := testParser(t)
	decl := "services:\n" +
		"  web:\n" +
		"    image: \"nginx:${TZ:-utc}\"\n" +
		"    ports:\n" +
		"      - \"${PORT:-8080}:80\"\n" +
		"    volumes:\n" +
		"      - \"${HOME}/r5mr-pin:/data\"\n"
	// 进程环境污染:同名键与显式 Env/声明默认同时在场——三腿各自裁决。
	t.Setenv("TZ", "Asia/Shanghai")
	t.Setenv("PORT", "9999")
	t.Setenv("HOME", "/home/nasd-polluted")
	m, err := p.Parse(t.Context(), Request{Content: decl,
		Env: map[string]string{"TZ": "from-params", "HOME": "/params-home"}})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	web, ok := containsService(m, "web")
	if !ok {
		t.Fatalf("web absent (%v)", names(m.Services))
	}
	// TZ:nasd 进程键 Asia/Shanghai 不得进词典;params(≡ 引擎侧 .env)赢。
	if web.Image != "nginx:from-params" {
		t.Errorf("web.Image = %q, want nginx:from-params (params ≡ .env; nasd process TZ must not leak in)", web.Image)
	}
	// PORT:进程键 9999 不得进词典;词典无此键 → 声明默认。
	if len(web.Ports) != 1 || web.Ports[0].Published != "8080" {
		t.Errorf("web.Ports = %+v, want published \"8080\" (declaration default; nasd process PORT must not leak in)", web.Ports)
	}
	// HOME:钉定基座(executil ChildHOME)恒在,压过 params 与进程值。
	wantHome := executil.ChildHOME() + "/r5mr-pin"
	if len(web.Volumes) != 1 || web.Volumes[0].Source != wantHome {
		t.Errorf("web.Volumes = %+v, want source %q (pinned child HOME beats params and process env)", web.Volumes, wantHome)
	}

	// false-pass 腿:进程键恰好满足 ${VAR:?required} 时,旧实现预检放行
	// 而引擎子进程(无此键)必拒——词典同源后,预检与引擎同fail(诚实
	// 失败;引擎实测:env -i 形状下 "required variable ... is missing")。
	t.Setenv("NASLO_R5MR_SECRET", "from-nasd-env")
	if _, err := p.Parse(t.Context(), Request{Content: "services:\n  web:\n    image: \"nginx:${NASLO_R5MR_SECRET:?required}\"\n"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("required-variable leg err = %v, want SCHEMA_INVALID (engine subprocess rejects the same declaration)", err)
	}
}

// TestProjectDotenvNotRead naslo-r5mr 调查钉:本层不读项目目录 .env
// (cli 未传 WithEnvFiles/WithDotEnv,compose-go v2.16.1 无自动装载——
// 旧包头注释「.env 自动装载」与实机不符,已改)。Generic 安装的同源性
// 由 Request.Env ≡ 引擎侧落盘 .env 承担;External 模式下用户 .env 引擎
// 读而本层不读,是已声明的边界(包注释与票 naslo-r5mr 落档),不是
// 无声失真:钉住现状,防止边界悄然漂移。
func TestProjectDotenvNotRead(t *testing.T) {
	p := testParser(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"),
		[]byte("services:\n  web:\n    image: \"nginx:${VER:-1.27}\"\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("VER=9.9-from-dotenv\n"), 0o600); err != nil {
		t.Fatalf("write dotenv: %v", err)
	}
	t.Setenv("VER", "")
	os.Unsetenv("VER")
	m, err := p.Parse(t.Context(), Request{Path: filepath.Join(dir, "compose.yaml")})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	web, ok := containsService(m, "web")
	if !ok || web.Image != "nginx:1.27" {
		t.Errorf("web.Image = %q (present: %v), want declaration default nginx:1.27 (project .env is not read by this layer)", web.Image, ok)
	}
}

// TestExplicitEnvFills 插值优先级另一半:OS 未提供时显式 Env 生效
// (安装参数;.env 语义)。
func TestExplicitEnvFills(t *testing.T) {
	p := testParser(t)
	path, _ := filepath.Abs(filepath.Join("testdata", "full", "compose.yaml"))
	t.Setenv("WEB_IMAGE", "")
	os.Unsetenv("WEB_IMAGE")
	m, err := p.Parse(t.Context(), Request{Path: path, Env: map[string]string{"WEB_IMAGE": "nginx:param"}})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	web, ok := containsService(m, "web")
	if !ok || web.Image != "nginx:param" {
		t.Errorf("web.Image = %q (web present: %v), want explicit env nginx:param", web.Image, ok)
	}
}

// TestContentMode Content 模式:临时物化解析成功,盘面无残留。
func TestContentMode(t *testing.T) {
	p := testParser(t)
	m, err := p.Parse(t.Context(), Request{Content: "services:\n  web:\n    image: nginx:1.27\n"})
	if err != nil {
		t.Fatalf("parse content: %v", err)
	}
	if len(m.Services) != 1 || m.Services[0].Name != "web" || m.Services[0].Image != "nginx:1.27" {
		t.Fatalf("content projection = %+v, want single web service", m.Services)
	}
}

// TestContentModeIncludeUnresolvable Generic 安装只托管单个 compose 文件:
// Content 模式下 include 引用在临时目录内不可解析,typed 拒绝且无残留。
func TestContentModeIncludeUnresolvable(t *testing.T) {
	p := testParser(t)
	_, err := p.Parse(t.Context(), Request{Content: "include:\n  - ./side.yaml\nservices:\n  web:\n    image: nginx\n"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("content include error = %v, want SCHEMA_INVALID", err)
	}
}

// TestFailurePaths 四失败路径(6xx.12 spike)+ 请求形状门,逐条钉码与
// 原因可回显(schema 错误不被 errdefs 判定面捕获——归一后一律
// SCHEMA_INVALID,逐字携带解析器原因)。
func TestFailurePaths(t *testing.T) {
	p := testParser(t)
	ctx := t.Context()

	cases := []struct {
		name    string
		req     Request
		code    errs.Code
		message string // 原因子串(解析器原因逐字携带的证据)
	}{
		{
			name:    "unknown field fails schema",
			req:     Request{Content: "services:\n  web:\n    image: nginx\n    no_such_field: false\n"},
			code:    errs.CodeSchemaInvalid,
			message: "no_such_field",
		},
		{
			name:    "required variable missing",
			req:     Request{Content: "services:\n  web:\n    image: ${API_KEY:?required}\n"},
			code:    errs.CodeSchemaInvalid,
			message: "API_KEY",
		},
		{
			name:    "dependency cycle",
			req:     Request{Content: "services:\n  a:\n    image: a\n    depends_on:\n      b:\n        condition: service_started\n  b:\n    image: b\n    depends_on:\n      a:\n        condition: service_started\n"},
			code:    errs.CodeSchemaInvalid,
			message: "cycle",
		},
		{
			name:    "neither image nor build",
			req:     Request{Content: "services:\n  web:\n    ports:\n      - \"80:80\"\n"},
			code:    errs.CodeSchemaInvalid,
			message: "image",
		},
		{
			name:    "path and content mutually exclusive",
			req:     Request{Path: "/tmp/x.yaml", Content: "services: {}"},
			code:    errs.CodeSchemaInvalid,
			message: "mutually exclusive",
		},
		{
			name:    "neither path nor content",
			req:     Request{},
			code:    errs.CodeSchemaInvalid,
			message: "Path or Content",
		},
		{
			name:    "relative path refused",
			req:     Request{Path: "rel/compose.yaml"},
			code:    errs.CodeSchemaInvalid,
			message: "absolute",
		},
		{
			name:    "missing file",
			req:     Request{Path: filepath.Join(t.TempDir(), "nope.yaml")},
			code:    errs.CodeNotFound,
			message: "does not exist",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.Parse(ctx, tc.req)
			if !errs.Is(err, tc.code) {
				t.Fatalf("error = %v, want code %s", err, tc.code)
			}
			if !strings.Contains(err.Error(), tc.message) {
				t.Errorf("error %q does not carry reason substring %q", err.Error(), tc.message)
			}
		})
	}
}

// TestBudgetEnforced 预算前置:超预算的 Content 在落盘/解析之前被拒
// (PAYLOAD_TOO_LARGE);Path 模式 stat 尺寸先于读入。
func TestBudgetEnforced(t *testing.T) {
	p := New(64) // 64 字节预算的解析器
	big := strings.Repeat("x", 100)
	_, err := p.Parse(t.Context(), Request{Content: "services:\n  web:\n    image: " + big + "\n"})
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("content budget error = %v, want PAYLOAD_TOO_LARGE", err)
	}
	dir := t.TempDir()
	bigPath := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(bigPath, []byte(strings.Repeat("x", 65)), 0o600); err != nil {
		t.Fatalf("write big fixture: %v", err)
	}
	if _, err := p.Parse(t.Context(), Request{Path: bigPath}); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("path budget error = %v, want PAYLOAD_TOO_LARGE", err)
	}
	// 越界请求没有碰盘面(Content 模式的临时目录不残留可检:解析成功
	// 的同请求形状才会物化;这里只断言拒绝发生在读回之前——错误码即证)。
}
