package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// 探针与契约客户端的钉测:钉的是本包对"钉定契约形状"的判定纪律
// (200 + 钉定体词才算健康/契约成立;宽 DTO 未知字段拒;观测事实进错
// 误)。真实上游的逐字节形状由 apps 的 immich_vertical_test 实机钉死。

func TestCheckHealthVerdicts(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PingPath {
			t.Fatalf("probe hit %q, want %s", r.URL.Path, PingPath)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"res":"pong"}`))
	}))
	defer ok.Close()
	if err := CheckHealth(context.Background(), ok.Client(), ok.URL); err != nil {
		t.Fatalf("healthy instance refused: %v", err)
	}

	bad := []struct {
		name string
		code int
		body string
	}{
		{"wrong word", 200, `{"res":"nope"}`},
		{"error status", 500, `{"res":"pong"}`},
		{"not json", 200, `pong`},
		{"empty", 200, ``},
	}
	for _, tc := range bad {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.code)
			_, _ = w.Write([]byte(tc.body))
		}))
		err := CheckHealth(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if err == nil {
			t.Fatalf("%s: accepted", tc.name)
		}
	}

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := dead.URL
	dead.Close() // 拒连面:不可达也是"此刻不健康",不是 panic
	if err := CheckHealth(context.Background(), nil, url); err == nil {
		t.Fatalf("unreachable instance accepted")
	}
}

func TestCheckHealthOversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"res":"` + strings.Repeat("x", MaxProbeBodyBytes+10) + `"}`))
	}))
	defer srv.Close()
	if err := CheckHealth(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatalf("oversized body accepted")
	}
}

func TestBaseURLGrammar(t *testing.T) {
	for _, bad := range []string{"", "immich:2283", "ftp://immich:2283", "http://"} {
		if err := CheckHealth(context.Background(), nil, bad); err == nil {
			t.Fatalf("base url %q accepted", bad)
		}
	}
}

const versionBody = `{"major":3,"minor":2,"patch":4,"prerelease":""}`

// JudgeContract 是版本→契约兼容的 fail-closed 判定器(README §10.1):
// 3.2 线内稳定版在契约内;跨线与 prerelease typed UNSUPPORTED 且消息
// 携带观测版本。
func TestJudgeContractFailClosed(t *testing.T) {
	for _, v := range []Version{
		{Major: 3, Minor: 2, Patch: 4},  // 实钉基线 3.2.4
		{Major: 3, Minor: 2, Patch: 0},  // 线内更早补丁
		{Major: 3, Minor: 2, Patch: 99}, // 线内补丁演进
	} {
		if err := JudgeContract(v); err != nil {
			t.Fatalf("in-line version %s refused: %v", v, err)
		}
	}
	for _, v := range []Version{
		{Major: 3, Minor: 1, Patch: 4},                       // 上一线
		{Major: 3, Minor: 3, Patch: 0},                       // 下一线
		{Major: 4, Minor: 0, Patch: 0},                       // 跨主版本
		{Major: 3, Minor: 2, Patch: 5, Prerelease: "beta.1"}, // prerelease 不是已验收契约
	} {
		err := JudgeContract(v)
		if err == nil || !strings.Contains(err.Error(), v.String()) ||
			!strings.Contains(err.Error(), SupportedContract) {
			t.Fatalf("version %s not refused with observed version and contract: %v", v, err)
		}
	}
}

// 未知版本拒绝路径(必做):健康端点(如 /api/server/ping)应答健康、
// 版本端点报告契约外版本——健康成功不得标记兼容,判定器 typed 拒绝
// (README §10.1 逐字)。
func TestHealthyUnknownVersionNotMarkedCompatible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case PingPath:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"res":"pong"}`))
		case VersionPath:
			_, _ = w.Write([]byte(`{"major":3,"minor":3,"patch":0,"prerelease":""}`))
		default:
			t.Errorf("unexpected probe path %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	if err := CheckHealth(context.Background(), srv.Client(), srv.URL); err != nil {
		t.Fatalf("precondition: instance answers healthy: %v", err)
	}
	v, err := ServerVersion(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("version probe: %v", err)
	}
	if err := JudgeContract(v); err == nil {
		t.Fatalf("healthy instance with unknown version %s marked compatible", v)
	}
}

func TestServerVersionPinned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != VersionPath {
			t.Fatalf("probe hit %q, want %s", r.URL.Path, VersionPath)
		}
		_, _ = w.Write([]byte(versionBody))
	}))
	defer srv.Close()
	v, err := ServerVersion(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("version probe: %v", err)
	}
	if v.String() != ContractVersion {
		t.Fatalf("observed %s, want pinned %s", v, ContractVersion)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("nope"))
	}))
	defer errSrv.Close()
	if _, err := ServerVersion(context.Background(), errSrv.Client(), errSrv.URL); err == nil {
		t.Fatalf("non-200 version accepted")
	}
}

const configBody = `{"externalDomain":"","isInitialized":false,"isOnboarded":false,
"loginPageMessage":"","maintenanceMode":false,"mapDarkStyleUrl":"","mapLightStyleUrl":"",
"minFaces":1,"oauthAccountManagementUrl":"","oauthButtonText":"","publicUsers":true,
"trashDays":30,"userDeleteDelay":7}`

func TestServerConfigPinned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ConfigPath {
			t.Fatalf("probe hit %q, want %s", r.URL.Path, ConfigPath)
		}
		_, _ = w.Write([]byte(configBody))
	}))
	defer srv.Close()
	c, err := ObserveServerConfig(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("config probe: %v", err)
	}
	if c.IsInitialized {
		t.Fatalf("fresh instance reported initialized")
	}

	// 未知字段 = 不是钉定形状(上游契约漂移的最直接信号)。
	drift := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"isInitialized":false,"surprise":true}`))
	}))
	defer drift.Close()
	if _, err := ObserveServerConfig(context.Background(), drift.Client(), drift.URL); err == nil {
		t.Fatalf("contract-drifted config body accepted")
	}
}

func TestManagementPermissionsPinned(t *testing.T) {
	// §6.3:20 项、逐字对固定版本 Permission 枚举核对(开放 API 枚举
	// 在 vertical 测试的实机契约里再证一次);all 永不在集合内。
	if len(ManagementPermissions) != 20 {
		t.Fatalf("management permission set drifted: %d items", len(ManagementPermissions))
	}
	seen := map[string]bool{}
	for _, p := range ManagementPermissions {
		if p == "all" || p == "" || seen[p] {
			t.Fatalf("management permission set contains %q", p)
		}
		seen[p] = true
	}
}

func TestAdminSignUpContract(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/admin-sign-up" {
			t.Fatalf("hit %q", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"uuid-1","email":"naslo-system@users.invalid","name":"Naslo System","isAdmin":true}`))
	}))
	defer srv.Close()

	err := AdminSignUp(context.Background(), srv.Client(), srv.URL, AdminSignUpInput{
		Email: "naslo-system@users.invalid", Password: strings.Repeat("aB3c9d2e", 4), Name: "Naslo System",
	})
	if err != nil {
		t.Fatalf("sign-up: %v", err)
	}
	if gotBody["email"] != "naslo-system@users.invalid" || gotBody["name"] != "Naslo System" {
		t.Fatalf("sign-up body drifted: %v", gotBody)
	}

	// 已初始化实例:上游 typed 拒(403 → PERMISSION_DENIED,初始化唯一性
	// 是上游权威)。naslo-9n2z0:上游体词("already exists")不进客户端信
	// 封,只进服务端日志。
	taken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Admin user already exists","error":"Bad Request","statusCode":403}`))
	}))
	defer taken.Close()
	var takenLog bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&takenLog)
	defer log.SetOutput(oldW)
	err = AdminSignUp(context.Background(), taken.Client(), taken.URL, AdminSignUpInput{
		Email: "naslo-system@users.invalid", Password: strings.Repeat("aB3c9d2e", 4), Name: "Naslo System",
	})
	var takenErr *errs.Error
	if !errors.As(err, &takenErr) || takenErr.Code != errs.CodePermissionDenied {
		t.Fatalf("initialized-instance refusal lost the typed code: %v", err)
	}
	if strings.Contains(err.Error(), "already exists") {
		t.Fatalf("initialized-instance refusal leaks the upstream body: %v", err)
	}
	if !strings.Contains(takenLog.String(), "already exists") {
		t.Fatalf("server log lost the upstream reason: %q", takenLog.String())
	}

	// 响应缺 id = 不是钉定形状。
	shapeless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer shapeless.Close()
	if err := AdminSignUp(context.Background(), shapeless.Client(), shapeless.URL, AdminSignUpInput{
		Email: "e@x", Password: strings.Repeat("aB3c9d2e", 4), Name: "n",
	}); err == nil {
		t.Fatalf("shapeless sign-up response accepted")
	}

	if err := AdminSignUp(context.Background(), nil, srv.URL, AdminSignUpInput{
		Email: "e@x", Password: "weak", Name: "n",
	}); err == nil {
		t.Fatalf("weak password accepted")
	}
}

func TestLoginContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/login" {
			t.Fatalf("hit %q", r.URL.Path)
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Email == "user@x" && in.Password == strings.Repeat("aB3c9d2e", 4) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"accessToken":"at-1","userId":"u-1","isAdmin":false,"userEmail":"user@x","name":"u"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Incorrect email or password","error":"Unauthorized","statusCode":401}`))
	}))
	defer srv.Close()

	s, err := Login(context.Background(), srv.Client(), srv.URL, "user@x", strings.Repeat("aB3c9d2e", 4))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if s.AccessToken != "at-1" || s.UserID != "u-1" || s.IsAdmin {
		t.Fatalf("session drifted: %+v", s)
	}

	// 错口令:上游 401 typed 拒(UNAUTHORIZED)。naslo-9n2z0:上游体词
	// ("Incorrect email or password")不进客户端信封,只进服务端日志。
	var loginLog bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&loginLog)
	defer log.SetOutput(oldW)
	_, loginRefused := Login(context.Background(), srv.Client(), srv.URL, "user@x", "wrong-password-1")
	var loginErr *errs.Error
	if !errors.As(loginRefused, &loginErr) || loginErr.Code != errs.CodeUnauthorized {
		t.Fatalf("bad-credential refusal lost the typed code: %v", loginRefused)
	}
	if strings.Contains(loginRefused.Error(), "Incorrect email or password") {
		t.Fatalf("bad-credential refusal leaks the upstream body: %v", loginRefused)
	}
	if !strings.Contains(loginLog.String(), "Incorrect email or password") {
		t.Fatalf("server log lost the upstream reason: %q", loginLog.String())
	}

	tokenless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"userId":"u-1"}`))
	}))
	defer tokenless.Close()
	if _, err := Login(context.Background(), tokenless.Client(), tokenless.URL, "user@x", strings.Repeat("aB3c9d2e", 4)); err == nil {
		t.Fatalf("tokenless login accepted")
	}
}

func TestCreateAPIKeyContract(t *testing.T) {
	var gotPermissions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/api-keys" {
			t.Fatalf("hit %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer admin-token" {
			t.Fatalf("bearer missing")
		}
		var in struct {
			Permissions []string `json:"permissions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		gotPermissions = in.Permissions
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"k-1","secret":"sk-secret-1","name":"naslo","permissions":["asset.read"],"createdAt":"2026-10-05T00:00:00.000Z","updatedAt":"2026-10-05T00:00:00.000Z"}`))
	}))
	defer srv.Close()

	secret, err := CreateAPIKey(context.Background(), srv.Client(), srv.URL, "admin-token", "naslo", ManagementPermissions)
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	if secret != "sk-secret-1" {
		t.Fatalf("secret drifted: %q", secret)
	}
	if len(gotPermissions) != len(ManagementPermissions) {
		t.Fatalf("permissions not forwarded verbatim")
	}

	if _, err := CreateAPIKey(context.Background(), srv.Client(), srv.URL, "admin-token", "naslo", []string{"all"}); err == nil {
		t.Fatalf(`the "all" permission must be refused client-side (§6.3 逐字)`)
	}
	if _, err := CreateAPIKey(context.Background(), srv.Client(), srv.URL, "admin-token", "naslo", nil); err == nil {
		t.Fatalf("empty permission set accepted")
	}
	if _, err := CreateAPIKey(context.Background(), srv.Client(), srv.URL, "", "naslo", ManagementPermissions); err == nil {
		t.Fatalf("bearer-less key creation accepted")
	}
}
