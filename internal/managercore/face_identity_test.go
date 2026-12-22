package managercore

// face_identity_test.go — host-users 管理面(naslo-milm 读腿;naslo-xhaq
// import 写腿)的装配验收:
//   - 挂载钉:观察/建议两读腿在令牌门内在场(401 形态),admin 经通道取
//     到投影(wire 逐字段与 Core 侧同源);includeSystem 过滤是本面的呈现
//     规则(通道给全量,默认列表不含系统账户——nasd 同词);
//   - 授权钉:observe/suggestions 是管理事实,USER 主体 403(nasd 同权
//     威),请求不出 Manager;
//   - import 挂载钉(naslo-xhaq):步升证据体位(票 token)经协调通道转发
//     (actor = 门核验身份头,字段逐字),对端 typed 应答逐字透传;证据缺席
//     答 nasd 同词 428 且不出 Manager;UNCERTAIN 三态(Core 不可达);
//     拒绝与成功路径都不落本地身份行(无双写延续)。
//
// 协调对端是按 wire 契约说话的 httptest 替身(newLedgerStub 复用);Core
// 侧同词形的生产行为由 contentcore 的 serviceidentity_test.go 用真实域函
// 数钉死——两侧独立钉同一契约,缝即词形。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// stubHostUsersDoc 是对端观察文档的 canonical 词形(与 contentcore 的
// projectServiceHostUser 同形):一行普通类候选 + 一行系统账户。
const stubHostUsersDoc = `{"users":[
	{"name":"alice","uid":1000,"gid":1000,"home":"/home/alice","shell":"/bin/bash","class":"NORMAL"},
	{"name":"root","uid":0,"gid":0,"home":"/root","shell":"/bin/bash","class":"SYSTEM"}
]}`

// stubSuggestionsDoc 是对端建议文档的词形(含一行已导入标注——已导入行
// 不是建议,是「已在产品身份体系中」的观察事实)。
const stubSuggestionsDoc = `{"suggestions":[
	{"name":"alice","uid":1000,"gid":1000,"home":"/home/alice","shell":"/bin/bash","class":"NORMAL","imported":false},
	{"name":"bob","uid":1001,"gid":1001,"home":"/home/bob","shell":"/bin/sh","class":"NORMAL","imported":true,"principalUid":"usr-imp123"}
]}`

// TestManagerIdentityUsersFaceMounted 正向钉:观察/建议在令牌门内在场
// (无令牌 401 = 路由存在),admin 200 且投影逐字段保真;includeSystem
// 过滤在本面生效。
func TestManagerIdentityUsersFaceMounted(t *testing.T) {
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch r.Path {
		case "/api/v1/service/identity/host-users":
			if r.Method != http.MethodGet {
				t.Fatalf("observe called with %s", r.Method)
			}
			if r.Token != stubCoreToken {
				t.Fatalf("coordination call carries token %q, want the shared service token", r.Token)
			}
			return http.StatusOK, stubHostUsersDoc
		case "/api/v1/service/identity/host-users/import-suggestions":
			return http.StatusOK, stubSuggestionsDoc
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	for _, r := range [][2]string{
		{http.MethodGet, "/api/v1/identity/host-users"},
		{http.MethodGet, "/api/v1/identity/host-users/import-suggestions"},
	} {
		rec := doManager(t, h, r[0], r[1], "", nil, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token → %d, want the gate's 401 (route must exist behind the gate)", r[0], r[1], rec.Code)
		}
	}

	// 默认观察:系统账户被本面过滤掉(呈现规则),普通类行逐字段保真。
	recDefault := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users", "", adminHeaders(), "")
	if recDefault.Code != http.StatusOK {
		t.Fatalf("observe: status %d body %s", recDefault.Code, recDefault.Body.String())
	}
	var defaultDoc struct {
		Users []struct {
			Name  string `json:"name"`
			UID   int64  `json:"uid"`
			GID   int64  `json:"gid"`
			Home  string `json:"home"`
			Shell string `json:"shell"`
			Class string `json:"class"`
		} `json:"users"`
	}
	if err := json.Unmarshal(recDefault.Body.Bytes(), &defaultDoc); err != nil {
		t.Fatalf("decode observe: %v", err)
	}
	if len(defaultDoc.Users) != 1 || defaultDoc.Users[0].Name != "alice" ||
		defaultDoc.Users[0].UID != 1000 || defaultDoc.Users[0].GID != 1000 ||
		defaultDoc.Users[0].Home != "/home/alice" || defaultDoc.Users[0].Shell != "/bin/bash" ||
		defaultDoc.Users[0].Class != "NORMAL" {
		t.Fatalf("default observe rows = %+v, want only the normal-class row field-for-field", defaultDoc.Users)
	}
	// 高级观察:includeSystem=true 是显式选择(其余取值 422,nasd 同词)。
	recSystem := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users?includeSystem=true", "", adminHeaders(), "")
	if recSystem.Code != http.StatusOK || !strings.Contains(recSystem.Body.String(), `"SYSTEM"`) {
		t.Fatalf("includeSystem observe: status %d body %s, want the system row present", recSystem.Code, recSystem.Body.String())
	}
	recGarbage := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users?includeSystem=yes-please", "", adminHeaders(), "")
	if recGarbage.Code != http.StatusUnprocessableEntity {
		t.Fatalf("garbage includeSystem → %d, want 422", recGarbage.Code)
	}

	// 建议:已导入标注随行(principalUid 指向已导入主体)。
	recSug := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users/import-suggestions", "", adminHeaders(), "")
	if recSug.Code != http.StatusOK {
		t.Fatalf("suggestions: status %d body %s", recSug.Code, recSug.Body.String())
	}
	if !strings.Contains(recSug.Body.String(), `"principalUid":"usr-imp123"`) ||
		!strings.Contains(recSug.Body.String(), `"imported":true`) {
		t.Fatalf("suggestions body %s, want the imported annotation passthrough", recSug.Body.String())
	}

	// USER 主体:宿主账户枚举是管理事实,403 且请求不出 Manager。
	recUser := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users", "", userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
}

// TestManagerIdentityImportVerbRelaysStepUpEvidence 正向钉:import 在挂载
// 态经协调腿落地(naslo-xhaq)——证据位(票 token)与 actor/字段经通道转发,
// 对端应答逐字透传;USER 主体 403 且请求不出 Manager。
func TestManagerIdentityImportVerbRelaysStepUpEvidence(t *testing.T) {
	var importCalls int
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch r.Path {
		case "/api/v1/service/identity/host-users/import-suggestions":
			return http.StatusOK, stubSuggestionsDoc
		case "/api/v1/service/identity/host-users/import":
			if r.Method != http.MethodPost {
				t.Fatalf("import called with %s", r.Method)
			}
			if r.Token != stubCoreToken {
				t.Fatalf("coordination call carries token %q, want the shared service token", r.Token)
			}
			importCalls++
			var body struct {
				ActorUID string `json:"actorUid"`
				Name     string `json:"name"`
				Role     string `json:"role"`
				Reauth   struct {
					Ticket string `json:"ticket"`
				} `json:"reauth"`
			}
			if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
				t.Fatalf("decode coordination body %q: %v", r.Body, err)
			}
			if body.ActorUID != "usr-admin123" || body.Name != "alice" || body.Role != "USER" || len(body.Reauth.Ticket) != 64 {
				t.Fatalf("coordination body = %+v, want the verified actor, the verb fields and the ticket", body)
			}
			return http.StatusOK, `{"uid":"usr-imported1","source":"LINUX_LOCAL","type":"USER","name":"alice","state":"ACTIVE","createdAt":"2026-10-23T00:00:00Z"}`
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	ticket := strings.Repeat("a", 64)
	rec := doManager(t, h, http.MethodPost, "/api/v1/identity/host-users/import",
		`{"name":"alice","role":"USER","reauth":{"ticket":"`+ticket+`"}}`, adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d (body %s)", rec.Code, rec.Body.String())
	}
	if importCalls != 1 {
		t.Fatalf("coordination import calls = %d, want 1", importCalls)
	}
	if !strings.Contains(rec.Body.String(), `"uid":"usr-imported1"`) {
		t.Fatalf("relayed answer lost the principal view: %s", rec.Body.String())
	}
	// USER 主体:导入是管理事实,403 且请求不出 Manager。
	recUser := doManager(t, h, http.MethodPost, "/api/v1/identity/host-users/import",
		`{"name":"alice","reauth":{"ticket":"`+ticket+`"}}`, userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
	if importCalls != 1 {
		t.Fatalf("USER import reached the coordination channel: calls = %d", importCalls)
	}
}

// TestManagerIdentityImportEvidenceLegs 反向钉(naslo-xhaq):证据缺席答
// nasd 同词 428 且零通道调用;对端 typed 拒绝逐字透传;Core 不可达 = 已
// 派发而失联 → UNCERTAIN(票可能已消费,观察后决定)。
func TestManagerIdentityImportEvidenceLegs(t *testing.T) {
	t.Run("absent evidence answers the nasd word without a channel call", func(t *testing.T) {
		var importCalls int
		core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
			if r.Path == "/api/v1/service/identity/host-users/import" {
				importCalls++
			}
			return http.StatusOK, stubSuggestionsDoc
		})
		defer core.Close()
		asm := assembleManagerWithCore(t, core.URL)
		rec := doManager(t, asm.Handler, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice"}`, adminHeaders(), "")
		requireManagerCode(t, rec, errs.CodePreconditionRequired.HTTPStatus(), errs.CodePreconditionRequired)
		if !strings.Contains(rec.Body.String(), "a fresh operation-bound authorization is required") {
			t.Fatalf("refusal body %s, want the nasd word verbatim", rec.Body.String())
		}
		if importCalls != 0 {
			t.Fatalf("evidence-absent refusal made a channel call: %d", importCalls)
		}
	})
	t.Run("core typed refusal relays verbatim", func(t *testing.T) {
		core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
			if r.Path == "/api/v1/service/identity/host-users/import" {
				return errs.CodeUnauthorized.HTTPStatus(),
					`{"error":{"code":"UNAUTHORIZED","message":"auth: invalid or expired reauth authorization"}}`
			}
			return http.StatusOK, stubSuggestionsDoc
		})
		defer core.Close()
		asm := assembleManagerWithCore(t, core.URL)
		rec := doManager(t, asm.Handler, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, adminHeaders(), "")
		requireManagerCode(t, rec, errs.CodeUnauthorized.HTTPStatus(), errs.CodeUnauthorized)
		if !strings.Contains(rec.Body.String(), "invalid or expired reauth authorization") {
			t.Fatalf("relayed body lost the typed word: %s", rec.Body.String())
		}
	})
	t.Run("unreachable core on the dispatched write answers UNCERTAIN", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		closed.Close() // 端口已释放:拨号必败(写动词已派发)
		asm := assembleManagerWithCore(t, closed.URL)
		rec := doManager(t, asm.Handler, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, adminHeaders(), "")
		requireManagerCode(t, rec, errs.CodeOperationUncertain.HTTPStatus(), errs.CodeOperationUncertain)
	})
}

// TestManagerIdentityChannelTriStates 钉传输三态:Core 不可达时读动词
// SERVER_BUSY(RETRY_READ)——与台账通道同词同因。
func TestManagerIdentityChannelTriStates(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closed.Close() // 端口已释放:拨号必败
	asm := assembleManagerWithCore(t, closed.URL)
	h := asm.Handler

	recRead := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users", "", adminHeaders(), "")
	requireManagerCode(t, recRead, http.StatusServiceUnavailable, errs.CodeServerBusy)
	recSug := doManager(t, h, http.MethodGet, "/api/v1/identity/host-users/import-suggestions", "", adminHeaders(), "")
	requireManagerCode(t, recSug, http.StatusServiceUnavailable, errs.CodeServerBusy)
}
