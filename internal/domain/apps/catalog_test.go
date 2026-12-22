package apps

// catalog_test.go — catalog 骨架钉测(naslo-6xx.3):
//   - 来源标注词汇(Official|ThirdParty 是 provenance,不是认证等级;
//     用户添加的源不许自封 Official;列表不按 kind 排级);
//   - URL 准入最小裁决(https-only + 有界 + host + 无内嵌凭据);
//   - 索引拉取解析(thin metadata 各字段;恶意输入 typed 拒:非 https
//     源在准入处拒、超大文档 PAYLOAD_TOO_LARGE、形状违规
//     SCHEMA_INVALID;httptest 本地源,不真连外网);
//   - 安装向导参数流(默认参数 = 不落 .env,compose 声明原生兜底;
//     参数值 → .env 确定字节;高级模式 = compose 原文透传)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/compose-spec/compose-go/v2/dotenv"

	"naslo/internal/errs"
)

// newTLSCatalog 开一个 httptest TLS 源 + 注入其自签客户端的 Catalog
// (https-only 裁决在测试里走真 TLS,不留 http 旁路)。
func newTLSCatalog(t *testing.T, h *harness, index string) (*Catalog, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(index))
	}))
	t.Cleanup(srv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("new catalog: %v", err)
	}
	return c, srv
}

func mustAddSource(t *testing.T, c *Catalog, name, url string, origin CatalogOrigin) CatalogSource {
	t.Helper()
	s, err := c.AddSource(context.Background(), CatalogSourceSpec{Name: name, URL: url}, origin)
	if err != nil {
		t.Fatalf("add source %s: %v", name, err)
	}
	return s
}

// e2eIndex 是钉测目录文档:两个条目(乱序喂入,断言按 ID 稳定排序),
// 覆盖 thin metadata 各字段、参数、入口声明。
const e2eIndex = `{
  "entries": [
    {
      "id": "zeta-app",
      "name": "Zeta App",
      "description": "second in id order",
      "version": "2.0.0",
      "compose": "services:\n  zeta:\n    image: alpine:latest\n    command: [\"sleep\", \"600\"]\n"
    },
    {
      "id": "alpha-app",
      "name": "Alpha App",
      "description": "the reference thin-metadata entry",
      "icon": "https://assets.example.com/alpha.png",
      "version": "1.2.3",
      "compose": "services:\n  alpha:\n    image: alpine:latest\n    command: [\"sleep\", \"600\"]\n    ports:\n      - \"${ALPHA_PORT}:80\"\n",
      "params": [
        {"name": "ALPHA_PORT", "default": "8080", "description": "host port", "required": true},
        {"name": "TZ", "default": "UTC", "description": "timezone"}
      ],
      "entry": {"scheme": "http", "port": 8080, "path": "/"}
    }
  ]
}`

func TestCatalogSourceUserAnnotationCannotSelfCertify(t *testing.T) {
	h := newHarness(t)
	c, err := NewCatalog(CatalogDeps{Service: h.svc})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// 用户添加的源:一律 ThirdParty——Official 是系统策展标注,不许
	// 自封(§7 同一界面展示来源;不发明认证等级的词汇面)。
	s := mustAddSource(t, c, "community feed", "https://feeds.example.com/index.json", OriginUser)
	if s.Kind != SourceThirdParty {
		t.Fatalf("user-added source kind = %q, want %q", s.Kind, SourceThirdParty)
	}

	// 系统侧(OriginSystem):Official 标注的接缝(装配/6xx.4)。
	off := mustAddSource(t, c, "naslo official", "https://apps.naslo.example/index.json", OriginSystem)
	if off.Kind != SourceOfficial {
		t.Fatalf("system source kind = %q, want %q", off.Kind, SourceOfficial)
	}

	// 同 URL 重复订阅:确定性冲突(UNIQUE 承载,TOCTOU-proof)。
	_, err = c.AddSource(ctx, CatalogSourceSpec{Name: "again", URL: "https://feeds.example.com/index.json"}, OriginUser)
	wantCode(t, err, errs.CodeAlreadyExists)

	// 列表按 name 排序、不按 kind 分组:同一界面展示来源,不排成等级
	// (official 的 "naslo official" 排在 third-party 的 "zeta" 之后)。
	mustAddSource(t, c, "zeta feed", "https://zeta.example/index.json", OriginUser)
	sources, err := c.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range sources {
		names = append(names, s.Name)
	}
	want := []string{"community feed", "naslo official", "zeta feed"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("source order = %v, want %v (name order interleaves kinds — no tier ranking)", names, want)
	}

	// 移除:零行是 NOT_FOUND(移除不是可重复授予)。
	if err := c.RemoveSource(ctx, s.UID); err != nil {
		t.Fatalf("remove source: %v", err)
	}
	err = c.RemoveSource(ctx, s.UID)
	wantCode(t, err, errs.CodeNotFound)
}

func TestCatalogSourceURLAdmission(t *testing.T) {
	h := newHarness(t)
	c, err := NewCatalog(CatalogDeps{Service: h.svc})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		url  string
	}{
		{"plain http", "http://feeds.example.com/index.json"},
		{"non-http scheme", "ftp://feeds.example.com/index.json"},
		{"empty", ""},
		{"no host", "https://"},
		{"embedded credentials", "https://user:secret@feeds.example.com/index.json"},
		{"oversize", "https://" + strings.Repeat("a", MaxSourceURLBytes) + "/index.json"},
		{"NUL", "https://feeds.example.com/\x00"},
	}
	for _, tc := range cases {
		_, err := c.AddSource(context.Background(), CatalogSourceSpec{Name: "x", URL: tc.url}, OriginUser)
		if err == nil {
			t.Fatalf("%s: url %q accepted, want typed refusal", tc.name, tc.url)
		}
		wantCode(t, err, errs.CodeSchemaInvalid)
	}
}

func TestCatalogIndexParseThinMetadata(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)

	entries, err := c.FetchIndex(context.Background(), src.UID)
	if err != nil {
		t.Fatalf("fetch index: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	// 稳定排序:同一文档同一顺序(按 ID)。
	if entries[0].ID != "alpha-app" || entries[1].ID != "zeta-app" {
		t.Fatalf("entry order = [%s, %s], want [alpha-app, zeta-app]", entries[0].ID, entries[1].ID)
	}
	e := entries[0]
	if e.Name != "Alpha App" || e.Description != "the reference thin-metadata entry" ||
		e.Icon != "https://assets.example.com/alpha.png" || e.Version != "1.2.3" {
		t.Fatalf("thin metadata not preserved: %+v", e)
	}
	if len(e.Params) != 2 || e.Params[0].Name != "ALPHA_PORT" || !e.Params[0].Required ||
		e.Params[1].Name != "TZ" || e.Params[1].Default != "UTC" {
		t.Fatalf("params not preserved: %+v", e.Params)
	}
	if e.Entry == nil || e.Entry.Scheme != "http" || e.Entry.Port != 8080 || e.Entry.Path != "/" {
		t.Fatalf("entry point not preserved: %+v", e.Entry)
	}
	if e.Compose == "" || strings.Contains(e.Compose, "${ALPHA_PORT}") == false {
		t.Fatalf("compose 原文应保留 ${VAR} 插值占位(渲染归引擎):%q", e.Compose)
	}
	// 无入口声明的条目如实呈现 nil。
	if entries[1].Entry != nil {
		t.Fatalf("entry without declared entry point must present nil, got %+v", entries[1].Entry)
	}

	// GetEntry:命中与缺席(NOT_FOUND,如实:源头此刻没有)。
	got, _, err := c.GetEntry(context.Background(), src.UID, "alpha-app")
	if err != nil {
		t.Fatalf("get entry: %v", err)
	}
	if got.ID != "alpha-app" {
		t.Fatalf("get entry id = %q", got.ID)
	}
	_, _, err = c.GetEntry(context.Background(), src.UID, "nope")
	wantCode(t, err, errs.CodeNotFound)

	// 源缺席:NOT_FOUND。
	_, err = c.FetchIndex(context.Background(), "appsrc-absent")
	wantCode(t, err, errs.CodeNotFound)
}

func TestCatalogIndexMalformedRefusals(t *testing.T) {
	base := func(body string) string { return body }
	cases := []struct {
		name  string
		index string
		code  errs.Code
	}{
		{"malformed json", `{"entries": [`, errs.CodeSchemaInvalid},
		{"unknown field", `{"entries": [], "tier": "verified"}`, errs.CodeSchemaInvalid},
		{"duplicate entry ids", `{"entries": [{"id":"a","name":"A","compose":"x"},{"id":"a","name":"A2","compose":"y"}]}`, errs.CodeSchemaInvalid},
		{"bad entry id", `{"entries": [{"id":"Bad_ID","name":"A","compose":"x"}]}`, errs.CodeSchemaInvalid},
		{"missing name", `{"entries": [{"id":"a","compose":"x"}]}`, errs.CodeSchemaInvalid},
		{"missing compose", `{"entries": [{"id":"a","name":"A"}]}`, errs.CodeSchemaInvalid},
		{"compose over budget", `{"entries": [{"id":"a","name":"A","compose":"` + strings.Repeat("x", MaxComposeBytes+1) + `"}]}`, errs.CodeSchemaInvalid},
		{"http icon", `{"entries": [{"id":"a","name":"A","compose":"x","icon":"http://assets.example.com/i.png"}]}`, errs.CodeSchemaInvalid},
		{"bad param name", `{"entries": [{"id":"a","name":"A","compose":"x","params":[{"name":"1BAD","default":"v"}]}]}`, errs.CodeSchemaInvalid},
		{"duplicate param", `{"entries": [{"id":"a","name":"A","compose":"x","params":[{"name":"K"},{"name":"K"}]}]}`, errs.CodeSchemaInvalid},
		{"param default newline", `{"entries": [{"id":"a","name":"A","compose":"x","params":[{"name":"K","default":"a\nb"}]}]}`, errs.CodeSchemaInvalid},
		{"bad entry scheme", `{"entries": [{"id":"a","name":"A","compose":"x","entry":{"scheme":"ftp","port":80,"path":"/"}}]}`, errs.CodeSchemaInvalid},
		{"entry port zero", `{"entries": [{"id":"a","name":"A","compose":"x","entry":{"scheme":"http","port":0,"path":"/"}}]}`, errs.CodeSchemaInvalid},
		{"entry path not rooted", `{"entries": [{"id":"a","name":"A","compose":"x","entry":{"scheme":"http","port":80,"path":"app"}}]}`, errs.CodeSchemaInvalid},
		{"top-level not object", base(`[]`), errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			c, srv := newTLSCatalog(t, h, tc.index)
			src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
			_, err := c.FetchIndex(context.Background(), src.UID)
			if err == nil {
				t.Fatalf("index accepted, want typed refusal")
			}
			wantCode(t, err, tc.code)
		})
	}
}

func TestCatalogIndexOversizeRefused(t *testing.T) {
	h := newHarness(t)
	// 预算收紧到 64 字节:正常文档即越界(不需要真传输 4 MiB)。
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(e2eIndex))
	}))
	t.Cleanup(srv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: srv.Client(), MaxIndexBytes: 64})
	if err != nil {
		t.Fatal(err)
	}
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	_, err = c.FetchIndex(context.Background(), src.UID)
	wantCode(t, err, errs.CodePayloadTooLarge)
}

func TestCatalogSourceUnreachableHonest(t *testing.T) {
	h := newHarness(t)
	// 404 源:上游不可读是 DEPENDENCY_BLOCKED,逐字带状态,不折叠成
	// NOT_FOUND(源行存在,是它的文档缺席)。
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(e2eIndex))
	}))
	t.Cleanup(srv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	src := mustAddSource(t, c, "feed", srv.URL+"/gone.json", OriginUser)
	_, err = c.FetchIndex(context.Background(), src.UID)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestCatalogWizardInstallDefaultMode(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	// 普通模式:无参数 → 不落 .env(声明默认 ${VAR:-default} 由 compose
	// 原生兜底;默认值只有一个事实来源);compose = 源头逐字节原文。
	res, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{SourceUID: src.UID, EntryID: "zeta-app"})
	if err != nil {
		t.Fatalf("wizard install: %v", err)
	}
	if res.App.Kind != KindGeneric || res.App.Status != StatusActive {
		t.Fatalf("installed app = %+v", res.App)
	}
	if res.App.Name != "Zeta App" {
		t.Fatalf("app name = %q, want the entry name", res.App.Name)
	}
	if res.Source.UID != src.UID || res.Source.Kind != SourceThirdParty {
		t.Fatalf("result source annotation = %+v", res.Source)
	}
	if res.Entry.ID != "zeta-app" {
		t.Fatalf("result entry = %+v", res.Entry)
	}
	// compose 逐字节原文(保留 ${VAR} 占位;渲染归引擎)。
	placed, rerr := os.ReadFile(res.App.ComposePath)
	if rerr != nil {
		t.Fatalf("read placed compose: %v", rerr)
	}
	zeta := entriesOf(t, c, src.UID)[1]
	if string(placed) != zeta.Compose {
		t.Fatalf("placed compose is not the source declaration byte-exact")
	}
	if res.App.ComposeFingerprint != sha256Hex(zeta.Compose) {
		t.Fatalf("fingerprint is not the source declaration fingerprint")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(res.App.ComposePath), envFileName)); !os.IsNotExist(err) {
		t.Fatalf("no-params install must not place an .env file (stat err = %v)", err)
	}
}

func TestCatalogWizardInstallParamsToEnvFile(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	// 普通模式 + 参数:.env 确定字节(键排序,KEY=VALUE 行),compose
	// 文件仍是源头原文。alpha 条目要求 ALPHA_PORT(required)。
	res, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID,
		EntryID:   "alpha-app",
		Name:      "My Alpha",
		Params:    map[string]string{"ALPHA_PORT": "18234", "TZ": "Asia/Shanghai"},
	})
	if err != nil {
		t.Fatalf("wizard install: %v", err)
	}
	if res.App.Name != "My Alpha" {
		t.Fatalf("name override = %q", res.App.Name)
	}
	env, rerr := os.ReadFile(filepath.Join(filepath.Dir(res.App.ComposePath), envFileName))
	if rerr != nil {
		t.Fatalf("read .env: %v", rerr)
	}
	// 键排序 → ALPHA_PORT 在 TZ 前;字节确定;值单引号逐字包裹
	// (compose dotenv 文法:裸值的空白剥离/" #"注释剥离/引号语义
	// 都不适用——向导输入与引擎插值逐字一致)。
	if string(env) != "ALPHA_PORT='18234'\nTZ='Asia/Shanghai'\n" {
		t.Fatalf(".env bytes = %q, want sorted quoted KEY='VALUE' lines", env)
	}
	placed, _ := os.ReadFile(res.App.ComposePath)
	alpha := entriesOf(t, c, src.UID)[0]
	if string(placed) != alpha.Compose {
		t.Fatalf("params must not rewrite the compose declaration")
	}
}

func TestCatalogWizardInstallAdvancedPassThrough(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	// 高级模式:用户看过真实声明后的 compose 原文透传——逐字节放置,
	// 指纹基线 = 用户声明(不是源头原文)。
	custom := "services:\n  mine:\n    image: alpine:latest\n    command: [\"sleep\", \"600\"]\n"
	res, err := c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID,
		EntryID:   "zeta-app",
		Compose:   custom,
	})
	if err != nil {
		t.Fatalf("wizard install: %v", err)
	}
	placed, _ := os.ReadFile(res.App.ComposePath)
	if string(placed) != custom {
		t.Fatalf("advanced mode must place the user declaration byte-exact")
	}
	if res.App.ComposeFingerprint != sha256Hex(custom) {
		t.Fatalf("fingerprint must be the user declaration")
	}
}

func TestCatalogWizardParamRefusals(t *testing.T) {
	h := newHarness(t)
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)
	ctx := context.Background()

	cases := []struct {
		name string
		spec CatalogInstallSpec
	}{
		{"required param omitted", CatalogInstallSpec{SourceUID: src.UID, EntryID: "alpha-app"}},
		{"required param empty", CatalogInstallSpec{SourceUID: src.UID, EntryID: "alpha-app",
			Params: map[string]string{"ALPHA_PORT": "  "}}},
		{"undeclared param", CatalogInstallSpec{SourceUID: src.UID, EntryID: "zeta-app",
			Params: map[string]string{"NOT_DECLARED": "x"}}},
		{"param newline", CatalogInstallSpec{SourceUID: src.UID, EntryID: "alpha-app",
			Params: map[string]string{"ALPHA_PORT": "80\n8080"}}},
		{"param oversize", CatalogInstallSpec{SourceUID: src.UID, EntryID: "alpha-app",
			Params: map[string]string{"ALPHA_PORT": strings.Repeat("x", MaxParamValueBytes+1)}}},
		{"source absent", CatalogInstallSpec{SourceUID: "appsrc-absent", EntryID: "alpha-app"}},
		{"entry absent", CatalogInstallSpec{SourceUID: src.UID, EntryID: "nope"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.InstallFromCatalog(ctx, tc.spec)
			if err == nil {
				t.Fatalf("install accepted, want typed refusal")
			}
			switch tc.name {
			case "source absent":
				wantCode(t, err, errs.CodeNotFound)
			case "entry absent":
				wantCode(t, err, errs.CodeNotFound)
			default:
				wantCode(t, err, errs.CodeSchemaInvalid)
			}
		})
	}

	// params 属 Generic 专属:ExternalCompose 导入带参数是准入错误。
	external := filepath.Join(t.TempDir(), "compose.yaml")
	writeFile(t, external, "services: {}\n")
	_, err := h.svc.Install(ctx, InstallSpec{
		Name: "ext", Kind: KindExternalCompose, ComposePath: external,
		Params: map[string]string{"K": "v"},
	})
	wantCode(t, err, errs.CodeSchemaInvalid)
}

// entriesOf 重新拉取索引(测试辅助:条目按 ID 排序,zeta 在 alpha 后)。
func entriesOf(t *testing.T, c *Catalog, sourceUID string) []CatalogEntry {
	t.Helper()
	entries, err := c.FetchIndex(context.Background(), sourceUID)
	if err != nil {
		t.Fatalf("refetch index: %v", err)
	}
	return entries
}

// TestCatalogSourceRedirectDowngradeRefused:https-only 是准入裁决,3xx
// 不得绕过——TLS 源 302 到明文 http 的回落必须 typed 拒绝,且明文服务
// 永不被触达(目录订阅是会被安装成容器的代码来源;2026-10-05 审查
// 裁决)。
func TestCatalogSourceRedirectDowngradeRefused(t *testing.T) {
	h := newHarness(t)
	var plainHits int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&plainHits, 1)
		_, _ = w.Write([]byte(e2eIndex))
	}))
	t.Cleanup(plain.Close)
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/index.json", http.StatusFound)
	}))
	t.Cleanup(tlsSrv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: tlsSrv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	src := mustAddSource(t, c, "redirector", tlsSrv.URL, OriginUser)
	_, err = c.FetchIndex(context.Background(), src.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) || !strings.Contains(err.Error(), "must be https") {
		t.Fatalf("downgrading redirect = %v, want the unreadable-source refusal carrying the hop gate", err)
	}
	if n := atomic.LoadInt32(&plainHits); n != 0 {
		t.Fatalf("the plaintext target was fetched %d times; the redirect must be gated before the hop", n)
	}
}

// TestBuildEnvFileHostileValues:向导值按 compose dotenv 文法逐字到达——
// 单引号包裹让 " #"注释剥离、首尾空白剥离、引号语义重解释都不适用;
// 内嵌单引号按 \' 转义(2026-10-05 审查裁决:裸值会被引擎静默改写;
// naslo-7uztq 修正词形:shell 的 '\” 会被 compose-go dotenv 读成值截断
// +整文件语法错误,\' 才是该解析器的 skip-escaped-quote 语义)。
func TestBuildEnvFileHostileValues(t *testing.T) {
	out, err := buildEnvFile(map[string]string{
		"PASS":  "pa ss #not-a-comment",
		"QUOTE": "it's",
		"LEAD":  "  spaces kept  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "LEAD='  spaces kept  '\nPASS='pa ss #not-a-comment'\nQUOTE='it\\'s'\n"
	if out != want {
		t.Fatalf("env bytes = %q, want %q", out, want)
	}
}

// TestBuildEnvFileRealDotenvRoundTrip:naslo-7uztq 竖切——渲染产物必须被
// compose CLI 加载项目 .env 的同一解析器(compose-go dotenv,本仓 go.mod
// 钉 v2.16.1)逐字节读回。转义词形若漂移回 shell 形态,该测试以「解析
// 错误」或「值截断」红,而不是渲染器自证(纪律 9:解析须实机钉死)。
func TestBuildEnvFileRealDotenvRoundTrip(t *testing.T) {
	params := map[string]string{
		"PASS":      "pa ss #not-a-comment",
		"QUOTE":     "it's a 'test' with '' quotes",
		"LEAD":      "  spaces kept  ",
		"EMPTY":     "",
		"DOLLAR":    "$HOME ${NOT_INTERPOLATED}",
		"BACKSLASH": `a\b`,
		"TRAILING":  "value'",
		"LEADING":   "'value",
	}
	doc, err := buildEnvFile(params)
	if err != nil {
		t.Fatal(err)
	}
	got, perr := dotenv.Parse(strings.NewReader(doc))
	if perr != nil {
		t.Fatalf("compose-go dotenv rejected the rendered env file: %v\nfile:\n%s", perr, doc)
	}
	for k, want := range params {
		if got[k] != want {
			t.Fatalf("dotenv round-trip drifted for %s: parsed %q, want %q\nfile:\n%s", k, got[k], want, doc)
		}
	}
}

// TestCatalogSourceOriginPortFact 钉住审计 origin 的端口事实(naslo-88ok):
// 无端口的 https 源记 :443(有效缺省);非 https 词形(现行准入已拒,仅
// 遗留行可携带)不得发明 443——那是错误端点事实。
func TestCatalogSourceOriginPortFact(t *testing.T) {
	if got := catalogSourceOrigin("https://feeds.example.com/index.json"); got != "https://feeds.example.com:443" {
		t.Fatalf("https default port = %q", got)
	}
	if got := catalogSourceOrigin("https://feeds.example.com:8443/index.json"); got != "https://feeds.example.com:8443" {
		t.Fatalf("explicit port = %q", got)
	}
	if got := catalogSourceOrigin("http://feeds.example.com/index.json"); got != "http://feeds.example.com" {
		t.Fatalf("non-https shape must not invent a port: %q", got)
	}
}
