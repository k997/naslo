package contentcore

// serviceidentity_test.go — identity 协调子树(/api/v1/service/identity,
// naslo-milm 读腿;naslo-xhaq import 写腿)的验收钉测:
//   - 门契约:identity 子树与 storage 子树同门——未接线部署 typed 404,
//     接线后缺头/错头 401,对头放行(写腿同门);
//   - wire 词形:观察/建议两读腿逐字段与 api 面同源(api.HostUserView/
//     api.ImportSuggestionView 原样投影;观察给全量含系统账户——列表过
//     滤是 Manager api 面的呈现规则);建议的已导入标注与 Core 库
//     principals 交叉(域 ExternalUserImportSuggestions 的原样结果);
//   - import 写腿(naslo-xhaq):全链成功路径(取票面签发 → 服务端点验票
//     落地)→ reauth 台账消费态 → principals/principal_roles 落 Core 库;
//     拒绝腿逐词(nasd 同款 428/401、可证无效应消费、UNCERTAIN 留观);
//     验票权威缺席 typed 拒绝不放行。
//
// 全部走真实域函数 + 真实 sqlite(完整迁移链)——协调面业务零复制,钉
// 的是面与 wire;观察源经注入缝给罐头,不随宿主 /etc/passwd 漂移。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/bootstrap"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// cannedHostUsers 是观察源注入缝的罐头:一个普通类候选 + 一个系统账户
// (系统账户必须出现在观察里——「完整观察,过滤在消费面」的钉)。
var cannedHostUsers = []identity.HostUser{
	{Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash", Class: identity.HostUserClassNormal},
	{Name: "root", UID: 0, GID: 0, Home: "/root", Shell: "/bin/bash", Class: identity.HostUserClassSystem},
}

type cannedHostUserSource struct{}

func (cannedHostUserSource) ObserveHostUsers(context.Context) ([]identity.HostUser, error) {
	return cannedHostUsers, nil
}

type failingHostUserSource struct{}

func (failingHostUserSource) ObserveHostUsers(context.Context) ([]identity.HostUser, error) {
	return nil, errs.E(errs.CodeInternal, "identity: host user observation unavailable (fixture)")
}

// assembleIdentityFace 构造挂进门后的完整服务面(与生产同一组合路径),
// 观察源给罐头——直接驱动 serviceface 门(令牌同 storageledger_test)。
// reauth 权威缺席(读腿钉测不需要它;import 写腿的装配在
// assembleIdentityImportFace)。
func assembleIdentityFace(t *testing.T, source identity.HostUserSource) (*sqlite.DB, http.Handler) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// storage 面按生产形状构造(真 ManagerProxyWiring,链端点不为本票
	// 的 identity 腿服务——nil wiring 的链面 fail-closed 拒绝构造,不掺假)。
	wiring, err := ManagerProxyFromFlags("http://127.0.0.1:8092", "test-shared-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	ledgerFace, err := newStorageLedgerFace(db, wiring, t.TempDir())
	if err != nil {
		t.Fatalf("storage ledger face: %v", err)
	}
	gated := newServiceFace("test-shared-token", newServiceCoordinationFace(db, ledgerFace, source, nil))
	return db, gated
}

// doIdentityService 是 identity 子树的 HTTP 驱动(显式令牌头)。
func doIdentityService(t *testing.T, h http.Handler, method, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestServiceIdentityNamespaceGate 钉门契约与缺席形态:未接线部署对
// identity 子树答 BuildMux 兜底 typed 404;接线后缺头/错头 401(与
// storage 子树同门同词),对头放行。
func TestServiceIdentityNamespaceGate(t *testing.T) {
	unwired, _ := assembleCore(t)
	rec := doCore(t, unwired.Handler, http.MethodGet, "/api/v1/service/identity/host-users", "", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("unwired identity subtree → %d (body %s), want typed 404", rec.Code, rec.Body.String())
	}

	_, gated := assembleIdentityFace(t, cannedHostUserSource{})
	recNoToken := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/identity/host-users", "")
	if recNoToken.Code != http.StatusUnauthorized || !strings.Contains(recNoToken.Body.String(), `"UNAUTHORIZED"`) {
		t.Fatalf("no token → %d (body %s), want typed 401", recNoToken.Code, recNoToken.Body.String())
	}
	recBadToken := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/identity/host-users/import-suggestions", "wrong-token")
	if recBadToken.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token → %d, want 401 (the gate must not leak which part failed)", recBadToken.Code)
	}
	// 未登记的协调路径不因新子树而改变词形(Go mux 兜底 404)。
	recUnknown := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/elsewhere", "test-shared-token")
	if recUnknown.Code != http.StatusNotFound {
		t.Fatalf("unknown coordination path → %d, want 404", recUnknown.Code)
	}
}

// TestServiceIdentityObserveWireShape 钉观察读词形:全量观察(系统账户
// 在列——过滤是消费面呈现规则)、逐字段投影、域 typed 拒绝逐字透传。
func TestServiceIdentityObserveWireShape(t *testing.T) {
	_, gated := assembleIdentityFace(t, cannedHostUserSource{})
	rec := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/identity/host-users", "test-shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("observe: %d (body %s)", rec.Code, rec.Body.String())
	}
	var wire struct {
		Users []struct {
			Name  string `json:"name"`
			UID   int64  `json:"uid"`
			GID   int64  `json:"gid"`
			Home  string `json:"home"`
			Shell string `json:"shell"`
			Class string `json:"class"`
		} `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode observe doc %q: %v", rec.Body.String(), err)
	}
	if len(wire.Users) != 2 {
		t.Fatalf("observe rows = %d, want the full canned observation (system account included)", len(wire.Users))
	}
	if wire.Users[0].Name != "alice" || wire.Users[0].UID != 1000 || wire.Users[0].GID != 1000 ||
		wire.Users[0].Home != "/home/alice" || wire.Users[0].Shell != "/bin/bash" ||
		wire.Users[0].Class != identity.HostUserClassNormal {
		t.Fatalf("observe row[0] = %+v, want the canned normal-class row field-for-field", wire.Users[0])
	}
	if wire.Users[1].Name != "root" || wire.Users[1].Class != identity.HostUserClassSystem {
		t.Fatalf("observe row[1] = %+v, want the canned system row (the channel must not pre-filter)", wire.Users[1])
	}

	// 观察源失效 = typed INTERNAL 逐字透传(证据通道失效,绝不折成空表)。
	_, failing := assembleIdentityFace(t, failingHostUserSource{})
	recFail := doIdentityService(t, failing, http.MethodGet, "/api/v1/service/identity/host-users", "test-shared-token")
	if recFail.Code != http.StatusInternalServerError || !strings.Contains(recFail.Body.String(), `"INTERNAL"`) {
		t.Fatalf("failing source → %d (body %s), want typed INTERNAL passthrough", recFail.Code, recFail.Body.String())
	}
}

// TestServiceIdentitySuggestionsWireShape 钉建议读词形:域交叉结果的逐字
// 投影——未导入行 imported=false 且无 principalUid;LINUX_LOCAL/USER 主
// 体落库后同名行翻成 imported=true 携带 principalUid;系统账户永不出现
// 在建议面。
func TestServiceIdentitySuggestionsWireShape(t *testing.T) {
	db, gated := assembleIdentityFace(t, cannedHostUserSource{})
	rec := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/identity/host-users/import-suggestions", "test-shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("suggestions: %d (body %s)", rec.Code, rec.Body.String())
	}
	var wire struct {
		Suggestions []struct {
			Name         string `json:"name"`
			UID          int64  `json:"uid"`
			Class        string `json:"class"`
			Imported     bool   `json:"imported"`
			PrincipalUID string `json:"principalUid"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode suggestions %q: %v", rec.Body.String(), err)
	}
	if len(wire.Suggestions) != 1 || wire.Suggestions[0].Name != "alice" ||
		wire.Suggestions[0].Class != identity.HostUserClassNormal ||
		wire.Suggestions[0].Imported {
		t.Fatalf("suggestions = %+v, want only the normal-class unimported candidate (system accounts never appear)", wire.Suggestions)
	}

	// 导入事实落 Core 库(域 CreatePrincipal,与未来 import 通道同一落
	// 点)后,建议面的已导入标注随行——交叉读走的是同一张 principals 表。
	p, err := identity.CreatePrincipal(context.Background(), db, identity.PrincipalSpec{
		Source: identity.SourceLinuxLocal, Type: identity.TypeUser, Name: "alice",
	})
	if err != nil {
		t.Fatalf("seed imported principal: %v", err)
	}
	recAfter := doIdentityService(t, gated, http.MethodGet, "/api/v1/service/identity/host-users/import-suggestions", "test-shared-token")
	if recAfter.Code != http.StatusOK {
		t.Fatalf("suggestions after import: %d (body %s)", recAfter.Code, recAfter.Body.String())
	}
	var after struct {
		Suggestions []struct {
			Name         string `json:"name"`
			Imported     bool   `json:"imported"`
			PrincipalUID string `json:"principalUid"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal(recAfter.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode suggestions after import: %v", err)
	}
	if len(after.Suggestions) != 1 || !after.Suggestions[0].Imported ||
		after.Suggestions[0].PrincipalUID != p.UID {
		t.Fatalf("suggestions after import = %+v, want alice marked imported with principalUid %s", after.Suggestions, p.UID)
	}
}

// ── import 写腿(naslo-xhaq):服务令牌门 → 验票 → 域函数落 Core 库 ────────

// identityImportFace 是 import 写腿钉测的完整装配:真实 sqlite + 真实
// auth store/会话店 + 真实 api.ReauthService(与生产同一组合路径的构造),
// 取票走生产面(POST /api/v1/account/reauth),票经协调请求体回落本端点。
type identityImportFace struct {
	h      http.Handler
	db     *sqlite.DB
	store  *auth.Store
	sess   *auth.SessionStore
	uid    string
	cookie *http.Cookie
}

// assembleIdentityImportFace 经 bootstrap 建管理员主体(ADMIN 角色)与活
// 会话,取票面与服务端点挂同一 mux。
func assembleIdentityImportFace(t *testing.T, source identity.HostUserSource) *identityImportFace {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	store, err := auth.Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("auth bootstrap: %v", err)
	}
	sessions, err := auth.NewSessionStore(store, db)
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	bSvc, err := bootstrap.NewService(store, bootstrap.NewSessionIssuer(sessions), &adminProvisioner{DB: db})
	if err != nil {
		t.Fatalf("bootstrap service: %v", err)
	}
	outcome, err := bSvc.Complete(context.Background(), store.AdminToken(), coreTestPassword)
	if err != nil {
		t.Fatalf("bootstrap complete: %v", err)
	}
	reauthSvc, err := api.NewReauthService(api.ReauthDeps{
		Ledger:               reauthTicketLedgerAdapter{Store: store},
		Sessions:             sessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize:            testIdentityAdminAuthorize(db),
		Passwords:            passwordAuthenticatorAdapter{Store: store},
		Factors:              totpJudgeAdapter{store: store},
		Limiter:              loginLimiterAdapter{Limiter: auth.NewPersistentLoginLimiter(filepath.Join(dir, LoginLimiterFileName))},
		TokenHash:            auth.TokenHashHex,
		CoordinationSessions: reauthCoordinationSessionsAdapter{Sessions: sessions},
	})
	if err != nil {
		t.Fatalf("reauth service: %v", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/account/", reauthSvc.Handler())
	wiring, err := ManagerProxyFromFlags("http://127.0.0.1:8092", "test-shared-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	ledgerFace, err := newStorageLedgerFace(db, wiring, t.TempDir())
	if err != nil {
		t.Fatalf("storage ledger face: %v", err)
	}
	mux.Handle("/api/v1/service/", newServiceFace("test-shared-token", newServiceCoordinationFace(db, ledgerFace, source, reauthSvc)))
	return &identityImportFace{
		h: mux, db: db, store: store, sess: sessions,
		uid:    outcome.UID,
		cookie: &http.Cookie{Name: api.SessionCookieName, Value: outcome.SessionToken},
	}
}

func testIdentityAdminAuthorize(db *sqlite.DB) func(context.Context, string) error {
	return func(ctx context.Context, uid string) error {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return err
		}
		if !ok || role != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied, "identity-test: admin only", "principal", uid)
		}
		return nil
	}
}

// mintImportTicket 走生产取票面为 import 动词签票(票绑定 operation/
// target/intent;口令重证在同一面)。
func (f *identityImportFace) mintImportTicket(t *testing.T, operation, target, intent string) string {
	t.Helper()
	body := fmt.Sprintf(`{"password":%q,"operation":%q,"target":%q,"intent":%s}`,
		coreTestPassword, operation, target, intent)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/reauth", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(f.cookie)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth issue (%s %s): %d %s", operation, target, rec.Code, rec.Body.String())
	}
	var issued struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil || issued.Ticket == "" {
		t.Fatalf("issue body: %v %s", err, rec.Body.String())
	}
	return issued.Ticket
}

// importCall 驱动协调导入端点(服务令牌 + 身份头同服务门契约)。
func (f *identityImportFace) importCall(t *testing.T, name, role, ticket string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"actorUid": f.uid, "name": name, "reauth": map[string]any{"ticket": ticket}}
	if role != "" {
		body["role"] = role
	}
	payload, err := jsonx.CanonicalJSON(body)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/service/identity/host-users/import", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ManagerServiceTokenHeader, "test-shared-token")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// reauthState 读台账行的状态(消费/留观钉)。
func (f *identityImportFace) reauthState(t *testing.T, ticket string) string {
	t.Helper()
	var state string
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT state FROM identity_reauth_tickets WHERE token_hash = ?", auth.TokenHashHex(ticket)).Scan(&state)
	})
	if err != nil {
		t.Fatalf("read reauth row: %v", err)
	}
	return state
}

// principalRow 读 Core 库 principals 行(无双写钉:落点只能是 Core 库)。
func (f *identityImportFace) principalRow(t *testing.T, name string) (uid, source string) {
	t.Helper()
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT id, source FROM principals WHERE name = ?", name).Scan(&uid, &source)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ""
		}
		t.Fatalf("read principal row: %v", err)
	}
	return uid, source
}

func TestServiceIdentityImportFullChainAndLedgerConsumption(t *testing.T) {
	face := assembleIdentityImportFace(t, cannedHostUserSource{})
	ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "alice", `{"name":"alice","role":"USER"}`)
	rec := face.importCall(t, "alice", "USER", ticket)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d (body %s)", rec.Code, rec.Body.String())
	}
	var view api.ImportedPrincipalView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode view: %v %s", err, rec.Body.String())
	}
	if view.Name != "alice" || view.Source != "LINUX_LOCAL" || view.Type != "USER" || view.State != "ACTIVE" {
		t.Fatalf("view = %+v, want the fresh LINUX_LOCAL principal projection", view)
	}
	// principals 落 Core 库 + 角色行(域函数的既有落点)。
	uid, source := face.principalRow(t, "alice")
	if uid != view.UID || source != "LINUX_LOCAL" {
		t.Fatalf("principals row = (%s,%s), want (%s,LINUX_LOCAL)", uid, source, view.UID)
	}
	var role string
	if err := face.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT role FROM principal_roles WHERE principal_id = ?", uid).Scan(&role)
	}); err != nil {
		t.Fatalf("read role row: %v", err)
	}
	if role != "USER" {
		t.Fatalf("role row = %q, want USER", role)
	}
	// 一次性:票消费落 CONSUMED;重放 typed 拒绝(nasd 同词)。
	if state := face.reauthState(t, ticket); state != "CONSUMED" {
		t.Fatalf("reauth row state = %q, want CONSUMED", state)
	}
	recReplay := face.importCall(t, "alice", "USER", ticket)
	if recReplay.Code != errs.CodeUnauthorized.HTTPStatus() {
		t.Fatalf("replay: %d (body %s), want UNAUTHORIZED", recReplay.Code, recReplay.Body.String())
	}
}

func TestServiceIdentityImportRefusalLegs(t *testing.T) {
	t.Run("no ticket answers the nasd precondition word", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		rec := face.importCall(t, "alice", "USER", "")
		if rec.Code != errs.CodePreconditionRequired.HTTPStatus() ||
			!strings.Contains(rec.Body.String(), "a fresh operation-bound authorization is required") {
			t.Fatalf("no ticket: %d (body %s), want PRECONDITION_REQUIRED (nasd word)", rec.Code, rec.Body.String())
		}
	})
	t.Run("ticket for another operation refuses", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountCreate, "alice", `{"name":"alice","role":"USER"}`)
		rec := face.importCall(t, "alice", "USER", ticket)
		if rec.Code != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("cross-operation ticket: %d (body %s), want UNAUTHORIZED", rec.Code, rec.Body.String())
		}
		if state := face.reauthState(t, ticket); state != "ACTIVE" {
			t.Fatalf("rejected ticket state = %q, want ACTIVE (未消费)", state)
		}
	})
	t.Run("ticket intent mismatch refuses", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "alice", `{"name":"alice","role":"ADMIN"}`)
		rec := face.importCall(t, "alice", "USER", ticket)
		if rec.Code != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("intent mismatch: %d (body %s), want UNAUTHORIZED (digest leg)", rec.Code, rec.Body.String())
		}
		if state := face.reauthState(t, ticket); state != "ACTIVE" {
			t.Fatalf("rejected ticket state = %q, want ACTIVE", state)
		}
	})
	t.Run("ticket whose session died refuses", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "alice", `{"name":"alice","role":"USER"}`)
		if _, err := face.sess.Revoke(context.Background(), face.cookie.Value); err != nil {
			t.Fatalf("revoke session: %v", err)
		}
		rec := face.importCall(t, "alice", "USER", ticket)
		if rec.Code != errs.CodeUnauthorized.HTTPStatus() ||
			!strings.Contains(rec.Body.String(), "session is no longer active") {
			t.Fatalf("dead session: %d (body %s), want UNAUTHORIZED (session leg)", rec.Code, rec.Body.String())
		}
	})
	t.Run("proven-no-effect refusal consumes the ticket", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		// 目标不在场(nasd 同款 NOT_FOUND:域写前重观察失败)。
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "ghost", `{"name":"ghost"}`)
		rec := face.importCall(t, "ghost", "", ticket)
		if rec.Code != errs.CodeNotFound.HTTPStatus() {
			t.Fatalf("absent host user: %d (body %s), want NOT_FOUND relayed verbatim", rec.Code, rec.Body.String())
		}
		if state := face.reauthState(t, ticket); state != "CONSUMED" {
			t.Fatalf("refused ticket state = %q, want CONSUMED (可证无效应,消费票)", state)
		}
		if uid, _ := face.principalRow(t, "ghost"); uid != "" {
			t.Fatalf("refused import left a principal row: %s", uid)
		}
	})
	t.Run("system account refusal consumes the ticket", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "root", `{"name":"root"}`)
		rec := face.importCall(t, "root", "", ticket)
		if rec.Code != errs.CodeUnsupported.HTTPStatus() {
			t.Fatalf("system account: %d (body %s), want UNSUPPORTED relayed verbatim", rec.Code, rec.Body.String())
		}
		if state := face.reauthState(t, ticket); state != "CONSUMED" {
			t.Fatalf("refused ticket state = %q, want CONSUMED", state)
		}
	})
	t.Run("unproven failure holds the ticket UNCERTAIN", func(t *testing.T) {
		face := assembleIdentityImportFace(t, failingHostUserSource{})
		ticket := face.mintImportTicket(t, api.ReauthOpIdentityAccountImport, "alice", `{"name":"alice"}`)
		rec := face.importCall(t, "alice", "", ticket)
		if rec.Code != errs.CodeInternal.HTTPStatus() {
			t.Fatalf("observation failure: %d (body %s), want INTERNAL relayed verbatim", rec.Code, rec.Body.String())
		}
		if state := face.reauthState(t, ticket); state != "UNCERTAIN" {
			t.Fatalf("unproven ticket state = %q, want UNCERTAIN (observe-before-retry)", state)
		}
	})
	t.Run("service token gate still guards the write leg", func(t *testing.T) {
		face := assembleIdentityImportFace(t, cannedHostUserSource{})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/service/identity/host-users/import",
			strings.NewReader(`{"actorUid":"x","name":"alice","reauth":{"ticket":""}}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		face.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("no token: %d, want the gate's 401", rec.Code)
		}
	})
	t.Run("reauth authority absent is a typed refusal, not a pass", func(t *testing.T) {
		db, gated := assembleIdentityFace(t, cannedHostUserSource{})
		_ = db
		payload, _ := jsonx.CanonicalJSON(map[string]any{
			"actorUid": "usr-1", "name": "alice", "reauth": map[string]any{"ticket": ""},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/service/identity/host-users/import", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(ManagerServiceTokenHeader, "test-shared-token")
		rec := httptest.NewRecorder()
		gated.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"INTERNAL"`) {
			t.Fatalf("absent reauth authority: %d (body %s), want typed INTERNAL", rec.Code, rec.Body.String())
		}
	})
}

// TestServiceIdentityPrincipalUnixBindingPins(naslo-u9m6c):单主体 Unix
// 绑定窄查询读腿的验收钉测——Manager SMB 账号出射面的目标资格核验事实
// 源。钉:wire 词形(principalUid/unixName/unixUid/unixGid 四字段,逐字段
// 与台账行同源)、协议主体正例、已导入宿主主体判据(有绑定行的台账主体
// 即合格,本面不按类别特判——这里以 LINUX_LOCAL 主体 + 绑定行钉「资格锚
// 在绑定行」)、无绑定行 typed NOT_FOUND、未知主体 typed NOT_FOUND、查询
// 参数形状门、服务令牌门。
func TestServiceIdentityPrincipalUnixBindingPins(t *testing.T) {
	db, gated := assembleIdentityFace(t, cannedHostUserSource{})
	ctx := context.Background()
	// 协议主体 + 绑定行(域既有写入口,走 CreateProtocolAccountWithUnix
	// Binding 的原子路径)。
	if _, err := identity.CreateProtocolAccountWithUnixBinding(ctx, db, "media-bot", 4101, 4101); err != nil {
		t.Fatalf("seed protocol principal: %v", err)
	}
	// 已导入宿主主体(LINUX_LOCAL/USER,显式导入流程的台账行)。绑定行的
	// 类别不变量(PRINCIPAL 须 PROTOCOL)是域写入口的规则,不是本表的
	// DDL——这里按表形状直接落一行绑定,钉协调面自身的判据:资格锚在绑
	// 定行,不按主体类别特判(裁决「已导入宿主主体天然满足——它们在台账
	// 里」:后续产品流给已导入主体落绑定行时,同一判据零特判地覆盖)。
	imported, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLinuxLocal, Type: identity.TypeUser, Name: "alice",
	})
	if err != nil {
		t.Fatalf("seed imported principal: %v", err)
	}
	now := jsonx.FormatTime(time.Now())
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, ierr := tx.ExecContext(ctx,
			"INSERT INTO identity_protocol_unix_bindings (principal_uid, unix_name, unix_uid, unix_gid, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
			imported.UID, "alice", 1000, 1000, now, now)
		return ierr
	}); err != nil {
		t.Fatalf("seed imported principal binding: %v", err)
	}
	// 纯 USER 主体、无绑定行:主体在台账而绑定缺席 = 无铸凭据资格。
	if _, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLocal, Type: identity.TypeUser, Name: "plain-user",
	}); err != nil {
		t.Fatalf("seed bindingless principal: %v", err)
	}

	t.Run("protocol principal returns the ledger binding verbatim", func(t *testing.T) {
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding?principal="+importedUIDOf(t, ctx, db, "media-bot"), "test-shared-token")
		if rec.Code != http.StatusOK {
			t.Fatalf("binding read: status %d body %s", rec.Code, rec.Body.String())
		}
		var doc struct {
			PrincipalUID string `json:"principalUid"`
			UnixName     string `json:"unixName"`
			UnixUID      int64  `json:"unixUid"`
			UnixGID      int64  `json:"unixGid"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("decode body %s: %v", rec.Body.String(), err)
		}
		if doc.UnixName != "media-bot" || doc.UnixUID != 4101 || doc.UnixGID != 4101 || doc.PrincipalUID == "" {
			t.Fatalf("binding projection = %+v, want the seeded ledger row verbatim", doc)
		}
	})
	t.Run("an imported host principal with a binding qualifies on the binding fact alone", func(t *testing.T) {
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding?principal="+imported.UID, "test-shared-token")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unixName":"alice"`) {
			t.Fatalf("imported principal binding: status %d body %s, want the binding fact without a type special-case", rec.Code, rec.Body.String())
		}
	})
	t.Run("a ledger principal without a binding is typed NOT_FOUND", func(t *testing.T) {
		uid := importedUIDOf(t, ctx, db, "plain-user")
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding?principal="+uid, "test-shared-token")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("bindingless principal: status %d body %s, want typed NOT_FOUND", rec.Code, rec.Body.String())
		}
	})
	t.Run("an unknown principal is typed NOT_FOUND", func(t *testing.T) {
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding?principal=pro-never-was", "test-shared-token")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("unknown principal: status %d body %s, want typed NOT_FOUND", rec.Code, rec.Body.String())
		}
	})
	t.Run("a missing query principal is a shape refusal", func(t *testing.T) {
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding", "test-shared-token")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"SCHEMA_INVALID"`) {
			t.Fatalf("missing principal: status %d body %s, want 422 SCHEMA_INVALID", rec.Code, rec.Body.String())
		}
	})
	t.Run("the service token gate guards the read leg", func(t *testing.T) {
		rec := doIdentityService(t, gated, http.MethodGet,
			"/api/v1/service/identity/principal-unix-binding?principal=pro-1", "wrong-token")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong token: status %d, want the gate's 401", rec.Code)
		}
	})
}

// importedUIDOf 按 (source,name) 自然键取主体的稳定 UID(测试侧定位辅助)。
func importedUIDOf(t *testing.T, ctx context.Context, db *sqlite.DB, name string) string {
	t.Helper()
	p, err := identity.FindPrincipal(ctx, db, identity.SourceLocal, name)
	if err != nil {
		t.Fatalf("find principal %s: %v", name, err)
	}
	return p.UID
}
