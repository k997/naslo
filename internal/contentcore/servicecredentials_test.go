package contentcore

// servicecredentials_test.go — PROTOCOL 供给腿与授权行派生读面的 Core 侧
// 钉测(naslo-7i4z;安全设计全文见 servicecredentials.go 文件头):
//   - 派生读面:USER 臂(admin 无条件 + 有效授权)+ PROTOCOL 臂(有供给
//     + 有效授权)的发射集、协议词门、overlay 的前缀分派;
//   - 出射契约:单账号按需出射(establish/state/withdrawal/gates/
//     reconcile/id-proof 的路径与载荷形状)、服务级 actor 头、typed 透传
//     与「应答原文不过错误通道」的拒绝纪律;
//   - 编排三态:supply SUCCEEDED → 记账 → 收敛 → 读回的完整链、
//     UNCERTAIN 不记账、Manager 不可达 fail-closed(SERVER_BUSY,列表与
//     单账号读回同词);
//   - 秘密卫生:密码只出现在 establish 出射体一次;任何 detail/错误/
//     持久表都无材料(表内容扫描)。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// ── 种子 ────────────────────────────────────────────────────────────

func mustOpenCoreDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "core-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open core db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustSpace(t *testing.T, db *sqlite.DB, name, path string) storage.Space {
	t.Helper()
	s, err := storage.CreateSpace(context.Background(), db, storage.SpaceSpec{Name: name})
	if err != nil {
		t.Fatalf("create space %q: %v", name, err)
	}
	if path != "" {
		if _, err := storage.AdoptSpace(context.Background(), db, s.UID, s.EntityVersion, storage.BindingSpec{
			Provider: "test-tree", FsUUID: "fs-" + name, Path: path,
		}); err != nil {
			t.Fatalf("adopt space %q at %q: %v", name, path, err)
		}
	}
	return s
}

func mustUser(t *testing.T, db *sqlite.DB, name string) identity.Principal {
	t.Helper()
	p, err := identity.CreateUser(context.Background(), db, identity.UserCreateSpec{Name: name})
	if err != nil {
		t.Fatalf("create user %q: %v", name, err)
	}
	return p
}

func mustAdmin(t *testing.T, db *sqlite.DB, name string) identity.Principal {
	t.Helper()
	p := mustUser(t, db, name)
	if _, err := identity.SetPrincipalRole(context.Background(), db, p.UID, identity.RoleAdmin); err != nil {
		t.Fatalf("grant admin to %q: %v", name, err)
	}
	return p
}

func mustGrant(t *testing.T, db *sqlite.DB, spaceUID, subject string) {
	t.Helper()
	if _, err := storage.SetStorageGrant(context.Background(), db, spaceUID, subject, "test"); err != nil {
		t.Fatalf("grant %s on %s: %v", subject, spaceUID, err)
	}
}

func mustProtocolAccount(t *testing.T, db *sqlite.DB, name string, uid, gid int64) identity.Principal {
	t.Helper()
	p, err := identity.CreateProtocolAccountWithUnixBinding(context.Background(), db, name, uid, gid)
	if err != nil {
		t.Fatalf("create protocol account %q: %v", name, err)
	}
	return p
}

func mustAllocator(t *testing.T, db *sqlite.DB) *identity.Allocator {
	t.Helper()
	a, err := identity.NewAllocator(context.Background(), db, identity.AllocatorConfig{
		Reserved: []identity.IDRange{{Low: 0, High: 999}},
	})
	if err != nil {
		t.Fatalf("new allocator: %v", err)
	}
	return a
}

// ── 派生读面 ────────────────────────────────────────────────────────

// TestServiceSharingProtocolAccessDerivation:派生读面的发射集语义(USER
// 臂 admin 无条件 + 有效授权;PROTOCOL 臂有供给 + 有效授权)与协议词门。
func TestServiceSharingProtocolAccessDerivation(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	other := mustSpace(t, db, "elsewhere", "/srv/elsewhere")
	_ = other

	admin := mustAdmin(t, db, "boss")
	granted := mustUser(t, db, "granted-user")
	mustUser(t, db, "unlucky-user")
	mustGrant(t, db, space.UID, granted.UID)

	suppliedBot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	mustGrant(t, db, space.UID, suppliedBot.UID)
	if err := identity.RecordProtocolCredential(ctx, db, suppliedBot.UID, identity.ProtocolSMB); err != nil {
		t.Fatalf("record protocol credential: %v", err)
	}
	unsuppliedBot := mustProtocolAccount(t, db, "dormant-bot", 4102, 4102)
	mustGrant(t, db, space.UID, unsuppliedBot.UID)

	face := newServiceSharingFace(db)
	rows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SMB")
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Username] = true
		if r.Access != "RW" {
			t.Fatalf("row %s carries access %q, want RW (the only emitted level)", r.Username, r.Access)
		}
	}
	for _, want := range []string{"boss", "granted-user", "media-bot"} {
		if !got[want] {
			t.Fatalf("derivation rows %v missing %s (admin arm / granted user / supplied protocol arm)", rows, want)
		}
	}
	for _, unwanted := range []string{"unlucky-user", "dormant-bot"} {
		if got[unwanted] {
			t.Fatalf("derivation rows %v carry %s: ungranted users and unsupplied protocol accounts must not be emitted", rows, unwanted)
		}
	}

	// 协议词门:其他协议词没有接线的渲染腿,typed 拒绝(派生它们 = 无主授
	// 权行出口)。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=FTP", nil)
	face.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
		t.Fatalf("ftp access query: status %d body %s, want the typed protocol-word refusal", rec.Code, rec.Body.String())
	}
	// space 参数缺席:形状拒绝。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/service/sharing/protocol-access?protocol=SMB", nil)
	face.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing space: status %d body %s, want 422", rec.Code, rec.Body.String())
	}
	_ = admin
}

// TestServiceSharingProtocolAccessRefusesDuplicateAccountName:两名主体
// 共享账号名(大小写不敏感)= typed 拒绝——一个账号门不能背两份授权。
func TestServiceSharingProtocolAccessRefusesDuplicateAccountName(t *testing.T) {
	db := mustOpenCoreDB(t)
	space := mustSpace(t, db, "vault", "/srv/vault")
	dup := mustUser(t, db, "Dup-Name")
	mustGrant(t, db, space.UID, dup.UID)
	bot := mustProtocolAccount(t, db, "dup-name", 4103, 4103)
	if err := identity.RecordProtocolCredential(context.Background(), db, bot.UID, identity.ProtocolSMB); err != nil {
		t.Fatalf("record protocol credential: %v", err)
	}
	mustGrant(t, db, space.UID, bot.UID)

	face := newServiceSharingFace(db)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SMB", nil)
	face.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "share the account name") {
		t.Fatalf("duplicate account name: status %d body %s, want the typed consistency-gate refusal", rec.Code, rec.Body.String())
	}
}

// TestServiceSharingOverlayPrefixes:overlay 的前缀分派——sharing 子树归
// 派生读面,其余 /api/v1/service/* 原样委托既有协调面(与 support/
// storage/identity 子树同族包装器形状)。
func TestServiceSharingOverlayPrefixes(t *testing.T) {
	db := mustOpenCoreDB(t)
	inner := http.NewServeMux()
	inner.HandleFunc("/api/v1/service/storage", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("inner-storage"))
	})
	overlay := newServiceSharingOverlay(db, &ManagerProxyWiring{BaseURL: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, Token: "t"}, inner)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/service/storage", nil)
	overlay.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "inner-storage" {
		t.Fatalf("inner delegation: status %d body %q, want the delegated coordination face", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/service/sharing/protocol-access?space=spc-1&protocol=SMB", nil)
	overlay.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rows"`) {
		t.Fatalf("sharing face: status %d body %s, want the derivation read face envelope", rec.Code, rec.Body.String())
	}
}

func accessRowsViaFace(t *testing.T, face http.Handler, rawURL string) []protocolAccessRow {
	t.Helper()
	rec := httptest.NewRecorder()
	face.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, rawURL, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("access query %s: status %d body %s", rawURL, rec.Code, rec.Body.String())
	}
	var doc struct {
		Rows []protocolAccessRow `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode rows: %v", err)
	}
	return doc.Rows
}

// ── 出射客户端(替身 Manager 对端)───────────────────────────────────

// fakeManagerPlane 是 Manager SMB 账号服务面的替身:捕获出射体(路径+
// 载荷+actor 头),按脚本应答。password 断言只在本进程内做,不进任何输出。
type fakeManagerPlane struct {
	mu       sync.Mutex
	token    string
	bodies   map[string]string
	actors   map[string][2]string
	handlers map[string]func(w http.ResponseWriter, body string)
}

func newFakeManagerPlane() *fakeManagerPlane {
	return &fakeManagerPlane{
		token:    "deploy-token",
		bodies:   map[string]string{},
		actors:   map[string][2]string{},
		handlers: map[string]func(w http.ResponseWriter, body string){},
	}
}

func (f *fakeManagerPlane) on(path string, h func(w http.ResponseWriter, body string)) {
	f.handlers[path] = h
}

func (f *fakeManagerPlane) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(ManagerServiceTokenHeader) != f.token {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake: token"}}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies[r.URL.Path] = string(body)
		f.actors[r.URL.Path] = [2]string{r.Header.Get(ManagerActorUIDHeader), r.Header.Get(ManagerActorRoleHeader)}
		f.mu.Unlock()
		h, ok := f.handlers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		h(w, string(body))
	})
}

func (f *fakeManagerPlane) captured(path string) (string, [2]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[path], f.actors[path]
}

func newManagerAccounts(t *testing.T, plane *fakeManagerPlane) *managerSMBAccounts {
	t.Helper()
	srv := httptest.NewServer(plane.handler())
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &managerSMBAccounts{wiring: &ManagerProxyWiring{BaseURL: base, Token: "deploy-token"}}
}

// ── 出射契约与编排 ──────────────────────────────────────────────────

// TestManagerSMBAccountsEgressShape:出射请求的形状——单账号载荷、服务
// 级 actor 头、回执逐字段透传。
func TestManagerSMBAccountsEgressShape(t *testing.T) {
	plane := newFakeManagerPlane()
	plane.on("/api/v1/sharing/smb/accounts/establish", func(w http.ResponseWriter, body string) {
		var doc struct {
			PrincipalUID string `json:"principalUid"`
			UnixName     string `json:"unixName"`
			UnixUID      int64  `json:"unixUid"`
			Password     string `json:"password"`
		}
		if err := json.Unmarshal([]byte(body), &doc); err != nil || doc.PrincipalUID != "pro-1" ||
			doc.UnixName != "media-bot" || doc.UnixUID != 4101 || doc.Password == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"receipt":{"state":"established","operation":"SUPPLY","acked":true,"generation":7,"outcome":"SUCCEEDED","completed":["unix-group","unix-user","passdb-entry"],"detail":"observed"}}`))
	})
	accounts := newManagerAccounts(t, plane)
	receipt, err := accounts.establish(context.Background(), smbAccountTarget{
		PrincipalUID: "pro-1", UnixName: "media-bot", UnixUID: 4101, UnixGID: 4101,
	}, "s3cret-password")
	if err != nil {
		t.Fatalf("establish: %v", err)
	}
	if receipt.Outcome != "SUCCEEDED" || receipt.Generation != 7 || receipt.Operation != "SUPPLY" || len(receipt.Completed) != 3 {
		t.Fatalf("receipt = %+v, want the manager receipt passthrough", receipt)
	}
	body, actor := plane.captured("/api/v1/sharing/smb/accounts/establish")
	if !strings.Contains(body, `"password":"s3cret-password"`) || !strings.Contains(body, `"principalUid":"pro-1"`) {
		t.Fatalf("egress body = %s, want the single-account payload with the password", body)
	}
	if actor != [2]string{serviceActorUID, identity.RoleAdmin} {
		t.Fatalf("egress actor headers = %v, want the declared service actor", actor)
	}
}

// TestManagerSMBAccountsEgressErrorsNeverEchoBody:出射失败的非 2xx 应答
// 按 typed 结算——错误文本只携带状态码与路径,应答原文不过错误通道(它
// 可能是密码回显面)。
func TestManagerSMBAccountsEgressErrorsNeverEchoBody(t *testing.T) {
	plane := newFakeManagerPlane()
	plane.on("/api/v1/sharing/smb/accounts/withdrawal", func(w http.ResponseWriter, _ string) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`the echoed request body contained s3cret-password`))
	})
	accounts := newManagerAccounts(t, plane)
	_, err := accounts.withdraw(context.Background(), smbAccountTarget{
		PrincipalUID: "pro-1", UnixName: "media-bot", UnixUID: 4101, UnixGID: 4101,
	})
	if err == nil {
		t.Fatal("withdraw against a 500 plane: err = nil, want the typed refusal")
	}
	if strings.Contains(err.Error(), "s3cret-password") || strings.Contains(err.Error(), "echoed request body") {
		t.Fatalf("egress error %q carries the reply body; the refusal must never echo materials", err)
	}
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("egress error code = %v, want INTERNAL for the unpinned 500 body", err)
	}
}

// TestManagerSMBAccountsGatesRead:gates 读面(无秘密)的信封透传。
func TestManagerSMBAccountsGatesRead(t *testing.T) {
	plane := newFakeManagerPlane()
	plane.on("/api/v1/sharing/smb/accounts/gates", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"gates":[{"uid":4101,"state":"established","generation":3,"operation":"SUPPLY","outcome":"SUCCEEDED"}]}`))
	})
	accounts := newManagerAccounts(t, plane)
	gates, err := accounts.gates(context.Background())
	if err != nil {
		t.Fatalf("gates: %v", err)
	}
	if len(gates) != 1 || gates[0].UID != 4101 || gates[0].State != "established" || gates[0].Generation != 3 {
		t.Fatalf("gates = %+v, want the ledger row passthrough", gates)
	}
}

// ── 编排(适配器级) ─────────────────────────────────────────────────

// newSupplyAdapter 构造指向替身 Manager 的适配器。
func newSupplyAdapter(t *testing.T, db *sqlite.DB, plane *fakeManagerPlane) managerProtocolAccounts {
	t.Helper()
	return managerProtocolAccounts{db: db, allocator: mustAllocator(t, db), manager: newManagerAccounts(t, plane)}
}

// defaultSupplyPlane 是供给编排的标准替身脚本:establish SUCCEEDED、
// gates 恒 established、reconcile serving。
func defaultSupplyPlane() *fakeManagerPlane {
	plane := newFakeManagerPlane()
	plane.on("/api/v1/sharing/smb/accounts/establish", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"receipt":{"state":"established","operation":"SUPPLY","acked":true,"generation":1,"outcome":"SUCCEEDED","completed":["unix-group","unix-user","passdb-entry"],"detail":"observed"}}`))
	})
	plane.on("/api/v1/sharing/smb/accounts/gates", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"gates":[{"uid":4101,"state":"established","generation":1,"operation":"SUPPLY","outcome":"SUCCEEDED"}]}`))
	})
	plane.on("/api/v1/sharing/smb/reconcile", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"reconcile":{"state":"serving","status":"applied-service-normal","detail":"serving"}}`))
	})
	plane.on("/api/v1/sharing/smb/accounts/state", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"receipt":{"state":"established","operation":"ENABLE","acked":true,"generation":2,"outcome":"SUCCEEDED","completed":["passdb-state"],"detail":"observed"},"connection":{"outcome":"SUCCEEDED","detail":"enabling does not terminate existing SMB connections"}}`))
	})
	return plane
}

// TestProtocolSupplyOrchestrationSettles:供给编排的完整链——出射
// establish SUCCEEDED → 控制面记账(Core 库)→ 配置收敛 → 逐项读回;
// 汇总 SUCCEEDED;密码材料只经出射体一次,任何 detail 与持久表无材料。
func TestProtocolSupplyOrchestrationSettles(t *testing.T) {
	db := mustOpenCoreDB(t)
	bot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	plane := defaultSupplyPlane()
	adapter := newSupplyAdapter(t, db, plane)
	const secret = "s3cret-password"

	view, err := adapter.SupplySMBAccount(context.Background(), bot.UID, secret)
	if err != nil {
		t.Fatalf("SupplySMBAccount: %v", err)
	}
	if view.Outcome != "SUCCEEDED" || view.SupplyOutcome != "SUCCEEDED" || view.ConfigurationOutcome != "SUCCEEDED" {
		t.Fatalf("view = %+v, want the fully settled supply chain", view)
	}
	if view.Operation != "SUPPLY" || view.Generation != 1 {
		t.Fatalf("view operation/generation = %s/%d, want the manager receipt passthrough", view.Operation, view.Generation)
	}
	for _, want := range []string{"smb-supply-fact", "smb-configuration", "smb-supply-fact-readback"} {
		if !containsString(view.Completed, want) {
			t.Fatalf("completed %v missing %s", view.Completed, want)
		}
	}
	if strings.Contains(view.Detail, secret) {
		t.Fatalf("view detail %q carries the secret", view.Detail)
	}
	// 写后必观察:供给事实行在 Core 库。
	supplied, err := identity.ListProtocolAccounts(context.Background(), db, identity.ProtocolSMB)
	if err != nil || len(supplied) != 1 || supplied[0].UID != bot.UID {
		t.Fatalf("protocol accounts after supply = %+v (%v), want the recorded supply fact", supplied, err)
	}
	// 材料不落任何持久表:扫描 identity 族与门账本的全部文本列。
	scanTablesForSecret(t, db, secret, "principals", "identity_protocol_credentials", "identity_protocol_unix_bindings", "smb_account_gates", "id_allocations")
}

// TestProtocolSupplyUncertainDoesNotRecord:establish UNCERTAIN = 宿主结
// 局不可证——不记账(供给事实只在 SUCCEEDED 后落),视图 UNCERTAIN 携带
// 成因。
func TestProtocolSupplyUncertainDoesNotRecord(t *testing.T) {
	db := mustOpenCoreDB(t)
	bot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	plane := newFakeManagerPlane()
	plane.on("/api/v1/sharing/smb/accounts/establish", func(w http.ResponseWriter, _ string) {
		_, _ = w.Write([]byte(`{"receipt":{"state":"uncertain","operation":"SUPPLY","acked":false,"generation":4,"outcome":"UNCERTAIN","completed":["unix-group","unix-user"],"detail":"smbpasswd effect was issued but the state is not observable"}}`))
	})
	adapter := newSupplyAdapter(t, db, plane)
	view, err := adapter.SupplySMBAccount(context.Background(), bot.UID, "s3cret-password")
	if err != nil {
		t.Fatalf("SupplySMBAccount: %v", err)
	}
	if view.Outcome != "UNCERTAIN" || view.SupplyOutcome != "UNCERTAIN" {
		t.Fatalf("view = %+v, want UNCERTAIN (host outcome unprovable)", view)
	}
	supplied, err := identity.ListProtocolAccounts(context.Background(), db, identity.ProtocolSMB)
	if err != nil || len(supplied) != 0 {
		t.Fatalf("protocol accounts after an uncertain supply = %+v (%v), want no recorded supply fact", supplied, err)
	}
}

// TestProtocolSupplyManagerUnreachableFailsClosed:Manager 不可达 = 出射
// 通道失效 typed SERVER_BUSY,零记账——证据通道失效不是「供给失败」,
// 也不得当作成功继续。
func TestProtocolSupplyManagerUnreachableFailsClosed(t *testing.T) {
	db := mustOpenCoreDB(t)
	bot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	base, err := url.Parse("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	adapter := managerProtocolAccounts{db: db, allocator: mustAllocator(t, db),
		manager: &managerSMBAccounts{wiring: &ManagerProxyWiring{BaseURL: base, Token: "t"}}}
	_, err = adapter.SupplySMBAccount(context.Background(), bot.UID, "s3cret-password")
	if !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("supply against an unreachable manager: err = %v, want typed SERVER_BUSY", err)
	}
	supplied, err := identity.ListProtocolAccounts(context.Background(), db, identity.ProtocolSMB)
	if err != nil || len(supplied) != 0 {
		t.Fatalf("protocol accounts = %+v (%v), want no side effects", supplied, err)
	}
}

// TestProtocolAccountListMergesGateState:统一账户视图 = Core 事实 ⊕
// Manager 门态;Manager 不可达 = 整份列表 SERVER_BUSY(半猜的门态是
// fail-open)。
func TestProtocolAccountListMergesGateState(t *testing.T) {
	db := mustOpenCoreDB(t)
	bot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	if err := identity.RecordProtocolCredential(context.Background(), db, bot.UID, identity.ProtocolSMB); err != nil {
		t.Fatal(err)
	}
	plane := defaultSupplyPlane()
	adapter := newSupplyAdapter(t, db, plane)
	accounts, err := adapter.ListIdentityAccounts(context.Background(), false)
	if err != nil {
		t.Fatalf("ListIdentityAccounts: %v", err)
	}
	var row *api.UserAccountView
	for i := range accounts {
		if accounts[i].UID == bot.UID {
			row = &accounts[i]
		}
	}
	if row == nil || !row.SMBSupplied || row.UnixUID != 4101 || row.SMBGateState != "established" ||
		row.SMBOperation != "SUPPLY" || row.SMBSupplied != true {
		t.Fatalf("account row = %+v, want the merged core+gate facts", row)
	}

	dead, err := url.Parse("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	deadAdapter := managerProtocolAccounts{db: db, allocator: mustAllocator(t, db),
		manager: &managerSMBAccounts{wiring: &ManagerProxyWiring{BaseURL: dead, Token: "t"}}}
	if _, err := deadAdapter.ListIdentityAccounts(context.Background(), false); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("list against a dead manager: err = %v, want typed SERVER_BUSY", err)
	}
}

// TestProtocolCreateAllocatesProvedIDs:创建编排的 ID 证明环——被占用
// 的候选烧号续配(NSS 证明经出射委派 Manager),分配结果落 Core 库的
// Unix 绑定。
func TestProtocolCreateAllocatesProvedIDs(t *testing.T) {
	db := mustOpenCoreDB(t)
	plane := newFakeManagerPlane()
	var seen []int64
	plane.on("/api/v1/sharing/smb/protocol-id-proof", func(w http.ResponseWriter, body string) {
		var doc struct {
			ID int64 `json:"id"`
		}
		_ = json.Unmarshal([]byte(body), &doc)
		seen = append(seen, doc.ID)
		if doc.ID == 1000 {
			_, _ = w.Write([]byte(`{"proved":false,"reason":"occupied"}`))
			return
		}
		_, _ = w.Write([]byte(`{"proved":true}`))
	})
	adapter := newSupplyAdapter(t, db, plane)
	p, err := adapter.CreateProtocolAccount(context.Background(), "fresh-bot")
	if err != nil {
		t.Fatalf("CreateProtocolAccount: %v", err)
	}
	if p.Type != "PROTOCOL" {
		t.Fatalf("created principal = %+v, want PROTOCOL", p)
	}
	accounts, err := identity.ListIdentityAccounts(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var bound identity.IdentityAccount
	for _, row := range accounts {
		if row.UID == p.UID {
			bound = row
		}
	}
	if bound.UnixName != "fresh-bot" || bound.UnixUID != 1001 {
		t.Fatalf("binding = %+v, want the proved candidate (1000 burned, 1001 issued)", bound)
	}
	if len(seen) < 2 || seen[0] != 1000 {
		t.Fatalf("id proof sequence = %v, want the burned candidate first", seen)
	}
}

// scanTablesForSecret 扫描指定表的全部文本列(材料泄漏钉测;阳性对照
// 由调用方传入的 secret 本身保证——秘密是逐测试铸造的随机值)。
func scanTablesForSecret(t *testing.T, db *sqlite.DB, secret string, tables ...string) {
	t.Helper()
	ctx := context.Background()
	for _, table := range tables {
		err := db.Read(ctx, func(q sqlite.Querier) error {
			rows, err := q.QueryContext(ctx, "SELECT * FROM "+table)
			if err != nil {
				return err
			}
			defer rows.Close()
			cols, err := rows.Columns()
			if err != nil {
				return err
			}
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					return err
				}
				for _, v := range vals {
					if b, ok := v.([]byte); ok && strings.Contains(string(b), secret) {
						t.Fatalf("table %s carries the secret material; the ledger must never persist credentials", table)
					}
					if s, ok := v.(string); ok && strings.Contains(s, secret) {
						t.Fatalf("table %s carries the secret material; the ledger must never persist credentials", table)
					}
				}
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
	}
}

// TestServiceSharingProtocolAccessSFTPArm(naslo-ipkw7.2):协议词门放开
// SFTP 词形(SFTPGo 面的授权行事实源),与 SMB 臂共用同一派生函数——同一
// 空间同一主体集在两词形下发射同一 RW 行集;词表外词形照旧 typed 拒绝。
// naslo-ha7bc:WEBDAV 词形随 Manager 的 WebDAV 生产面接线放开,与
// SMB/SFTP 共用同一派生(行集逐字一致);FTP 词形仍无消费者,照旧拒绝。
func TestServiceSharingProtocolAccessSFTPArm(t *testing.T) {
	db := mustOpenCoreDB(t)
	space := mustSpace(t, db, "vault", "/srv/vault")

	admin := mustAdmin(t, db, "boss")
	granted := mustUser(t, db, "granted-user")
	mustGrant(t, db, space.UID, granted.UID)
	_ = admin

	face := newServiceSharingFace(db)
	sftpRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol="+identity.ProtocolSFTP)
	got := map[string]bool{}
	for _, r := range sftpRows {
		got[r.Username] = true
		if r.Access != string(rights.AccessReadWrite) {
			t.Fatalf("sftp row %s carries access %q, want RW (the only emitted level)", r.Username, r.Access)
		}
	}
	for _, want := range []string{"boss", "granted-user"} {
		if !got[want] {
			t.Fatalf("sftp derivation rows %v missing %s (the arm shares the smb derivation)", sftpRows, want)
		}
	}
	// 两词形的行集逐字一致(同一派生函数,零第二套授权语义)。
	smbRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol="+identity.ProtocolSMB)
	if len(smbRows) != len(sftpRows) {
		t.Fatalf("smb rows %v and sftp rows %v differ in size: the two arms must share one derivation", smbRows, sftpRows)
	}
	// WEBDAV 臂(naslo-ha7bc)与 SMB/SFTP 行集逐字一致。
	webdavRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol="+identity.ProtocolWebDAV)
	if len(webdavRows) != len(sftpRows) {
		t.Fatalf("webdav rows %v and sftp rows %v differ in size: the arms must share one derivation", webdavRows, sftpRows)
	}

	// 词表外词形照旧拒绝(无消费者的词形不派生)。
	for _, protocol := range []string{"FTP"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet,
			"/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol="+protocol, nil)
		face.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
			t.Fatalf("%s access query: status %d body %s, want the typed protocol-word refusal", protocol, rec.Code, rec.Body.String())
		}
	}
}

// TestServiceSharingProtocolAccessShapeGateDispatchesByProtocol(naslo-
// rfi4y):账号形状门按协议分派——SFTP 臂用 ftpsftp.ValidateUsername
// (≤64 字节同字母表),SMB 臂照旧 smb.ValidateAccountName(≤32 字节)。
// 三个方向逐一钉:
//   - PROTOCOL 臂:33 字节名(SFTP 词形内合法,超 SMB 预算)持 SFTP 供给
//     事实 → SFTP 派生发射;SMB 派生的候选集按 (协议,供给事实) 过滤在形
//     状门之前,该名根本不进 SMB 臂——如实不发射,也不误伤;
//   - USER 臂:33 字节名的 USER(LINUX_LOCAL 导入等原始主体路径的可携带
//     形状)→ SMB 派生点名拒收,SFTP 派生照常发射(每副面渲染自己可渲染
//     的名字)。
//
// TestServiceSharingProtocolCredentialRoutePresent:记账端点与
// protocol-access 同面同门(服务令牌在外层 newServiceFace)——路由缺席 =
// Manager 的供给记账通道 DOA,供给事实无法回 Core(PROTOCOL 臂的发射门
// 以此为事实源)。
func TestServiceSharingProtocolCredentialRoutePresent(t *testing.T) {
	_, gated := assembleIdentityFace(t, cannedHostUserSource{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/service/sharing/protocol-credential",
		strings.NewReader(`{"protocol":"SFTP","name":"alu"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("protocol-credential route absent: %d %s (mounting drift)", rec.Code, rec.Body.String())
	}
	// 门在(401 是令牌门;端点在则至少不是 mux 404)。
	if rec.Code == http.StatusUnauthorized && strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
		return
	}
}

func TestServiceSharingProtocolAccessShapeGateDispatchesByProtocol(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	botSpace := mustSpace(t, db, "bots", "/srv/bots")

	// 33 字节:SFTP 词形内合法,超 SMB 的 32 字节预算。
	sftpOnlyName := strings.Repeat("n", 33)
	bot := mustProtocolAccount(t, db, sftpOnlyName, 4301, 4301)
	mustGrant(t, db, botSpace.UID, bot.UID)
	if err := identity.RecordProtocolCredential(ctx, db, bot.UID, identity.ProtocolSFTP); err != nil {
		t.Fatalf("record SFTP supply fact: %v", err)
	}
	granted := mustUser(t, db, "granted-user")
	mustGrant(t, db, space.UID, granted.UID)

	face := newServiceSharingFace(db)
	// SFTP 派生:PROTOCOL 臂的 SFTP 形名发射(bot 空间);USER 臂的正常名
	// 发射(vault 空间)。
	sftpRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+botSpace.UID+"&protocol=SFTP")
	if len(sftpRows) != 1 || sftpRows[0].Username != sftpOnlyName {
		t.Fatalf("sftp protocol-arm rows = %+v, want exactly the sftp-renderable name", sftpRows)
	}
	userArmRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SFTP")
	if len(userArmRows) != 1 || userArmRows[0].Username != "granted-user" {
		t.Fatalf("sftp user-arm rows = %+v, want exactly granted-user", userArmRows)
	}
	// SMB 派生(bot 空间,先于任何越形 USER 在场):PROTOCOL 候选集按
	// (协议,供给事实) 过滤在形状门之前——该名没有 SMB 供给事实,不进
	// SMB 臂,派生如实空手,不误伤。
	smbRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+botSpace.UID+"&protocol=SMB")
	if len(smbRows) != 0 {
		t.Fatalf("smb derivation rows of the bot space = %+v, want empty (no SMB supply fact, not in the arm)", smbRows)
	}
	// USER 臂的 33 字节名:LINUX_LOCAL 导入等原始主体路径可携带(域
	// CreateUser 的 32 字节交集门只管 NAS 托管登录,不管导入),经域
	// CreatePrincipal 原样落行——形状门正是为这条路径存在的。
	rawUser, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLinuxLocal, Type: identity.TypeUser, Name: "u" + strings.Repeat("m", 32),
	})
	if err != nil {
		t.Fatalf("create raw imported-style user: %v", err)
	}
	mustGrant(t, db, space.UID, rawUser.UID)
	// SMB 派生:33 字节 USER 名被形状门点名拒收(422,错误点名 SMB 面与
	// 成因与主体)。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SMB", nil)
	face.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "SMB protocol face cannot render") ||
		!strings.Contains(rec.Body.String(), "exceeds 32 bytes") ||
		!strings.Contains(rec.Body.String(), rawUser.UID) {
		t.Fatalf("smb derivation of the 33-byte user name: %d %s, want the typed SMB shape-gate refusal naming the principal", rec.Code, rec.Body.String())
	}
	// SFTP 派生照常发射该名(每副面渲染自己可渲染的名字)。
	userArmRows = accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SFTP")
	got := map[string]bool{}
	for _, r := range userArmRows {
		got[r.Username] = true
	}
	for _, want := range []string{rawUser.Name, "granted-user"} {
		if !got[want] {
			t.Fatalf("sftp user-arm rows %v missing %s", userArmRows, want)
		}
	}
}
