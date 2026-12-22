package managercore

// face_support_test.go — support bundle 面(naslo-uhpp)的装配验收:
//   - 挂载钉:导出/状态/下载在令牌门内在场(无令牌 401 形态),admin 门
//     生效(USER 403,请求不出 Manager、不触通道);
//   - 档位通道钉:导出请求档逐字跨通道(Core 侧按档收集路径
//     /api/v1/service/support/entries/{level}),bundle 文档 = 本域条目 +
//     core/ 前缀的域外条目,出口合并在 Build;
//   - 脱敏钉:域外 failed 条目的 raw 错误文本在本域 Build 的合并点被掩
//     (RedactedField 的既有钉法词形——raw 形态绝不进最终字节);
//   - 三态钉:Core 不可达 = typed SERVER_BUSY 诚实拒绝整包,绝不降级成
//     单域包伪装完整;通道客户端对对端 typed 信封逐字重建透传;一次性
//     下载 enforced 消费(二发 410)。
//
// 协调对端是按 wire 契约说话的 httptest 替身(newLedgerStub 复用);Core
// 侧同词形的生产行为由 contentcore 的 servicesupport_test.go 用真实
// builder+Collect 线钉死——两侧独立钉同一契约,缝即词形。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/support"
)

// stubSupportEntriesDocFmt 是对端收集文档的 canonical 词形(与 contentcore
// 的 collectEntries 应答同形;条目 = support.CollectedEntry 的 JSON 投影)
// ——level 词随请求档回填。failed 条目故意携带 raw 路径:Manager 侧 Build
// 的合并点必须把它掩掉(生产对端出线前已预掩过同一条幂等线;替身不预掩
// 以钉合并点的 choke 本职)。
const stubSupportEntriesDocFmt = `{"entries":[
	{"name":"version","status":"ok","content":{"version":"test-core"}},
	{"name":"ledger","status":"failed","error":"read /var/lib/naslo/control.db: permission denied"}
],"level":"%s"}`

// newSupportCoreStub 构造按档回答 support 收集的替身 Core(记录收到的路
// 径供断言;close 由调用方 defer)。
func newSupportCoreStub(t *testing.T, seenPaths *[]string) *httptest.Server {
	t.Helper()
	return newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		if !strings.HasPrefix(r.Path, "/api/v1/service/support/entries/") {
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
		if r.Token != stubCoreToken {
			t.Fatalf("coordination call carries token %q, want the shared service token", r.Token)
		}
		*seenPaths = append(*seenPaths, r.Path)
		level := strings.TrimPrefix(r.Path, "/api/v1/service/support/entries/")
		switch level {
		case "basic", "admin":
			return http.StatusOK, fmt.Sprintf(stubSupportEntriesDocFmt, level)
		default:
			return http.StatusUnprocessableEntity,
				`{"error":{"code":"SCHEMA_INVALID","message":"support: level must be \"basic\" or \"admin\""}}`
		}
	})
}

// TestManagerSupportFaceMounted 正向钉:门内 401 形态(路由在场)、USER
// 403(admin 门,不触通道)、admin 导出走 basic 档通道并拿到一次性
// token;bundle 字节 = 本域 + core/ 前缀域外条目,域外 raw 错误文本已掩;
// 一次性下载二发 410。
func TestManagerSupportFaceMounted(t *testing.T) {
	var seen []string
	core := newSupportCoreStub(t, &seen)
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	// 无令牌 → 401(路由存在,门先行;通道零调用)。
	recNoTok := doManager(t, h, http.MethodPost, "/api/v1/support/bundles", `{"level":"basic"}`, nil, "")
	if recNoTok.Code != http.StatusUnauthorized {
		t.Fatalf("export without token → %d, want the gate's 401", recNoTok.Code)
	}
	// USER → 403(admin 门;通道零调用)。
	recUser := doManager(t, h, http.MethodPost, "/api/v1/support/bundles", `{"level":"basic"}`, userHeaders(), "")
	if recUser.Code != http.StatusForbidden {
		t.Fatalf("export as USER → %d, want 403", recUser.Code)
	}
	if len(seen) != 0 {
		t.Fatalf("refused exports reached the coordination channel (%v); the gate must answer first", seen)
	}

	// 导出:请求档逐字跨通道(basic)。
	recExport := doManager(t, h, http.MethodPost, "/api/v1/support/bundles", `{"level":"basic"}`, adminHeaders(), "")
	if recExport.Code != http.StatusOK {
		t.Fatalf("export: %d (body %s)", recExport.Code, recExport.Body.String())
	}
	var grant struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Level  string `json:"level"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(recExport.Body.Bytes(), &grant); err != nil {
		t.Fatalf("decode export response %q: %v", recExport.Body.String(), err)
	}
	if grant.Status != "available" || grant.Level != "basic" || len(grant.Token) != 64 {
		t.Fatalf("grant = %+v, want available/basic with a 64-hex one-shot token", grant)
	}
	if len(seen) != 1 || seen[0] != "/api/v1/service/support/entries/basic" {
		t.Fatalf("coordination calls %v, want exactly the basic-level collection path", seen)
	}

	// 状态读面:诚实三态。
	recStatus := doManager(t, h, http.MethodGet, "/api/v1/support/bundles/"+grant.ID, "", adminHeaders(), "")
	if recStatus.Code != http.StatusOK || !strings.Contains(recStatus.Body.String(), `"status":"available"`) {
		t.Fatalf("status: %d (body %s)", recStatus.Code, recStatus.Body.String())
	}

	// 下载:bundle 文档词形(format/level/来源条目)+ 脱敏钉。
	recDownload := doManager(t, h, http.MethodGet, "/api/v1/support/bundles/"+grant.ID+"/download?token="+grant.Token, "", adminHeaders(), "")
	if recDownload.Code != http.StatusOK {
		t.Fatalf("download: %d (body %s)", recDownload.Code, recDownload.Body.String())
	}
	bundle := recDownload.Body.String()
	for _, want := range []string{
		`"format":"naslo-support-bundle"`, `"level":"basic"`,
		`"name":"version"`, `"name":"health"`,
		`"name":"core/version"`, `"version":"test-core"`,
		`"name":"core/ledger"`, `"status":"failed"`, `"error":"read <path>: permission denied"`,
	} {
		if !strings.Contains(bundle, want) {
			t.Fatalf("bundle missing %s\ndoc: %s", want, bundle)
		}
	}
	if strings.Contains(bundle, "/var/lib/naslo") {
		t.Fatal("bundle carries the raw path from a domain entry; the merge-point mask did not fire")
	}

	// 一次性:二发 consumed(410 SUPPORT_GRANT_CONSUMED)。
	recReplay := doManager(t, h, http.MethodGet, "/api/v1/support/bundles/"+grant.ID+"/download?token="+grant.Token, "", adminHeaders(), "")
	if recReplay.Code != http.StatusGone || !strings.Contains(recReplay.Body.String(), `"SUPPORT_GRANT_CONSUMED"`) {
		t.Fatalf("replayed download → %d (body %s), want typed 410 SUPPORT_GRANT_CONSUMED", recReplay.Code, recReplay.Body.String())
	}
}

// TestManagerSupportLevelCrossesChannel 钉档位通道的另一半:admin 档导出
// 请求 /entries/admin,文档自带 admin 词。
func TestManagerSupportLevelCrossesChannel(t *testing.T) {
	var seen []string
	core := newSupportCoreStub(t, &seen)
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler
	rec := doManager(t, h, http.MethodPost, "/api/v1/support/bundles", `{"level":"admin"}`, adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin export: %d (body %s)", rec.Code, rec.Body.String())
	}
	var grant struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &grant); err != nil {
		t.Fatalf("decode export response %q: %v", rec.Body.String(), err)
	}
	recDownload := doManager(t, h, http.MethodGet, "/api/v1/support/bundles/"+grant.ID+"/download?token="+grant.Token, "", adminHeaders(), "")
	if recDownload.Code != http.StatusOK || !strings.Contains(recDownload.Body.String(), `"level":"admin"`) {
		t.Fatalf("admin download: %d (body %s), want the admin-level document", recDownload.Code, recDownload.Body.String())
	}
	if len(seen) != 1 || seen[0] != "/api/v1/service/support/entries/admin" {
		t.Fatalf("coordination calls %v, want exactly the admin-level collection path", seen)
	}
}

// TestManagerSupportUnreachableCoreHonestRefusal 钉三态:Core 不可达 =
// typed SERVER_BUSY 诚实拒绝整包(词形逐字),绝不降级成单域包伪装完
// 整——200 + 本域条目就是伪装,缺席必须说出缺席。
func TestManagerSupportUnreachableCoreHonestRefusal(t *testing.T) {
	asm, _ := assembleManager(t) // CoreURL 指向死端口
	rec := doManager(t, asm.Handler, http.MethodPost, "/api/v1/support/bundles", `{"level":"basic"}`, adminHeaders(), "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("export with unreachable core → %d (body %s), want 503", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"SERVER_BUSY"`) ||
		!strings.Contains(body, "support coordination: the core is unreachable") {
		t.Fatalf("refusal body %q, want the typed SERVER_BUSY envelope with the coordination word form", body)
	}
}

// TestManagerSupportClientFoldsTypedEnvelope 钉通道客户端的折叠语义:对
// 端 typed 错误信封逐字重建透传(对端词表裁决权单点在对端);不可解析
// 应答 typed INTERNAL,不猜。
func TestManagerSupportClientFoldsTypedEnvelope(t *testing.T) {
	stub := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch r.Path {
		case "/api/v1/service/support/entries/basic":
			return http.StatusUnprocessableEntity,
				`{"error":{"code":"SCHEMA_INVALID","message":"support: level must be \"basic\" or \"admin\"","details":{"field":"level"}}}`
		case "/api/v1/service/support/entries/admin":
			return http.StatusOK, `{"entries":` + "not-json"
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
	})
	defer stub.Close()
	core, err := NewCoreClient(stub.URL, stubCoreToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	client := coreSupportClient{core: core}

	_, err = client.collect(context.Background(), support.LevelBasic)
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeSchemaInvalid ||
		typed.Message != `support: level must be "basic" or "admin"` {
		t.Fatalf("typed fold err = %v, want verbatim SCHEMA_INVALID passthrough", err)
	}

	_, err = client.collect(context.Background(), support.LevelAdmin)
	if !errors.As(err, &typed) || typed.Code != errs.CodeInternal ||
		!strings.Contains(typed.Message, "unparseable support document") {
		t.Fatalf("unparseable fold err = %v, want typed INTERNAL refusal", err)
	}
}
