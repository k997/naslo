package managercore

// sharingsmbaccounts_test.go — SMB 账号出射面 establish 目标资格门的钉测
// (naslo-u9m6c):浏览器可经 /api/v1/manager 代理以 admin 会话直达本面,
// 出射请求自带的 unixName/uid/gid 是调用方转述——本竖切钉死:
//   - 本地先拒腿(不问 Core):uid 0、保留宿主系统账户名(大小写不敏感)、
//     形状违规,typed 拒绝且零台账查询、零宿主触碰、零账本落行;
//   - 台账核验腿:绑定一致的台账主体(协议主体与已导入宿主主体同判据,
//     资格锚在绑定行,面不按类别特判)放行进 provider 链;无台账行、绑定
//     不符、通道失效(SERVER_BUSY / 对端 typed 401 透传)一律 fail-closed
//     拒绝;
//   - 拒绝词形不携带请求体字段(出射安全设计:不落日志/错误)。
//
// Core 侧对端是 fake identity 绑定平面(路径词与客户端共用同一常量,
// fake↔客户端漂移在构造上不可能;真实 Core 形状由 contentcore
// TestServiceIdentityPrincipalUnixBindingPins 钉)。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeIdentityBindingPlane 是 identity 协调通道绑定读腿的替身:服务令牌
// 门 + 单主体绑定投影/typed 404 信封,词形逐字钉对端
// contentcore/serviceidentity.go 的应答。
type fakeIdentityBindingPlane struct {
	mu       sync.Mutex
	token    string
	bindings map[string]corePrincipalUnixBinding
	calls    int
}

func (f *fakeIdentityBindingPlane) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+coreIdentityPrincipalBindingPath, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		if r.Header.Get(serviceTokenHeader) != f.token {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake identity: the service token is required"}}`))
			return
		}
		principal := r.URL.Query().Get("principal")
		binding, ok := f.bindings[principal]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake identity: the principal carries no ledger unix binding"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"principalUid":` + mustBindingJSON(binding.PrincipalUID) +
			`,"unixName":` + mustBindingJSON(binding.UnixName) +
			`,"unixUid":` + strconvFormatInt(binding.UnixUID) +
			`,"unixGid":` + strconvFormatInt(binding.UnixGID) + `}`))
	})
	return mux
}

func mustBindingJSON(v string) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func strconvFormatInt(v int64) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// wireIdentityCore 把账号面的台账核验通道换到替身平面(账号服务面持有
// wiring 指针,装配后换 core 即全链生效)。客户端持通道现行令牌;替身的
// token 字段是它期望的令牌——两者错开即钉 401 typed 透传腿。
func wireIdentityCore(t *testing.T, w *sharingWiring, plane *fakeIdentityBindingPlane) {
	t.Helper()
	srv := httptest.NewServer(plane.handler())
	t.Cleanup(srv.Close)
	client, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	w.core = client
}

func establishBody(principal, name string, uid, gid int64) string {
	raw, err := json.Marshal(map[string]any{
		"principalUid": principal, "unixName": name, "unixUid": uid, "unixGid": gid, "password": "x",
	})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// assertGatesLedgerEmpty 写后必观察:资格拒绝不得在任何账本留行(拒绝发
// 生在 provider 链之前)。
func assertGatesLedgerEmpty(t *testing.T, h http.Handler) {
	t.Helper()
	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/smb/accounts/gates", "", adminHeaders(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"gates":[]`) {
		t.Fatalf("gates read after refusals: status %d body %s, want the empty ledger", rec.Code, rec.Body.String())
	}
}

// TestManagerSMBAccountEstablishLocalRefusalLegs:本地先拒腿(不问 Core)
// ——uid 0、保留名(含大小写折迭)、形状违规,全部 typed 拒绝;替身平面
// 收到的查询数恒零(本地腿不发生台账往返),账本零行(零宿主触碰链)。
func TestManagerSMBAccountEstablishLocalRefusalLegs(t *testing.T) {
	w, h, _ := assembleSMBAccountsForTest(t)
	plane := &fakeIdentityBindingPlane{token: testServiceToken, bindings: map[string]corePrincipalUnixBinding{}}
	wireIdentityCore(t, w, plane)

	cases := []struct {
		name    string
		body    string
		status  int
		code    string
		refusal string
	}{
		{"root with uid 0", establishBody("pro-1", "root", 0, 0), http.StatusForbidden, "PERMISSION_DENIED", "reserved superuser"},
		{"reserved nobody", establishBody("pro-1", "nobody", 65534, 65534), http.StatusForbidden, "PERMISSION_DENIED", "reserved host system account"},
		{"reserved mail", establishBody("pro-1", "mail", 4101, 4101), http.StatusForbidden, "PERMISSION_DENIED", "reserved host system account"},
		{"case-folded ROOT", establishBody("pro-1", "ROOT", 4101, 4101), http.StatusForbidden, "PERMISSION_DENIED", "reserved host system account"},
		{"uid 0 under an ordinary name", establishBody("pro-1", "media-bot", 0, 4101), http.StatusForbidden, "PERMISSION_DENIED", "reserved superuser"},
		{"name outside the pinned alphabet", establishBody("pro-1", "media bot", 4101, 4101), http.StatusUnprocessableEntity, "SCHEMA_INVALID", "pinned account alphabet"},
		{"empty principal uid", establishBody("", "media-bot", 4101, 4101), http.StatusUnprocessableEntity, "SCHEMA_INVALID", "ledger principal"},
		{"negative gid", establishBody("pro-1", "media-bot", 4101, -1), http.StatusUnprocessableEntity, "SCHEMA_INVALID", "positive 32-bit"},
		{"uid beyond 32-bit", establishBody("pro-1", "media-bot", 1<<31, 4101), http.StatusUnprocessableEntity, "SCHEMA_INVALID", "positive 32-bit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish", tc.body, adminHeaders(), "")
			if rec.Code != tc.status {
				t.Fatalf("status %d body %s, want %d", rec.Code, rec.Body.String(), tc.status)
			}
			if !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
				t.Fatalf("body %s, want typed %s", rec.Body.String(), tc.code)
			}
			if !strings.Contains(rec.Body.String(), tc.refusal) {
				t.Fatalf("body %s, want the %q refusal word", rec.Body.String(), tc.refusal)
			}
		})
	}
	// 本地腿不问 Core:替身平面零查询。
	plane.mu.Lock()
	calls := plane.calls
	plane.mu.Unlock()
	if calls != 0 {
		t.Fatalf("the local refusal legs queried the identity channel %d time(s), want zero (local refusals precede any ledger round trip)", calls)
	}
	assertGatesLedgerEmpty(t, h)
}

// TestManagerSMBAccountEstablishLedgerVerificationLegs:台账核验腿——绑定
// 一致的台账主体放行进 provider 链(协议主体与已导入宿主主体同判据:资
// 格锚在绑定行,面不按类别特判);无台账行、绑定不符、通道失效全部
// fail-closed 拒绝。
func TestManagerSMBAccountEstablishLedgerVerificationLegs(t *testing.T) {
	w, h, _ := assembleSMBAccountsForTest(t)
	plane := &fakeIdentityBindingPlane{token: testServiceToken, bindings: map[string]corePrincipalUnixBinding{
		// 协议主体(台账绑定行 = 出射请求的事实源)。
		"pro-1": {PrincipalUID: "pro-1", UnixName: "media-bot", UnixUID: 4101, UnixGID: 4101},
		// 已导入宿主主体:同判据——有绑定行的台账主体即合格(裁决:已导入
		// 宿主主体天然满足;本面对主体类别零特判)。
		"usr-imported": {PrincipalUID: "usr-imported", UnixName: "host-alice", UnixUID: 1000, UnixGID: 1000},
	}}
	wireIdentityCore(t, w, plane)

	t.Run("a ledger-matching protocol principal passes the gate and reaches the provider chain", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("pro-1", "media-bot", 4101, 4101), adminHeaders(), "")
		// 竖切的 scripted caller 对 passdb 动作 typed 拒绝(零宿主触碰)——
		// 到达 provider 链的证明是拒绝词换了来源:不再是资格门,而是调用腿。
		if rec.Code < 400 {
			t.Fatalf("status %d body %s, want the provider-chain refusal", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "scripted smb caller") {
			t.Fatalf("body %s, want the scripted-caller refusal proving the eligibility gates passed", rec.Body.String())
		}
		plane.mu.Lock()
		calls := plane.calls
		plane.mu.Unlock()
		if calls != 1 {
			t.Fatalf("the identity binding leg was queried %d time(s), want exactly one per establish", calls)
		}
	})
	t.Run("an imported host principal qualifies on the binding fact alone", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("usr-imported", "host-alice", 1000, 1000), adminHeaders(), "")
		if rec.Code < 400 || !strings.Contains(rec.Body.String(), "scripted smb caller") {
			t.Fatalf("status %d body %s, want the provider-chain refusal (the ledger principal with a matching binding qualifies)", rec.Code, rec.Body.String())
		}
	})
	t.Run("a principal without a ledger binding is typed NOT_FOUND", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("pro-never-was", "media-bot", 4101, 4101), adminHeaders(), "")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("status %d body %s, want typed NOT_FOUND (no ledger row, no credential)", rec.Code, rec.Body.String())
		}
	})
	t.Run("a binding mismatch is typed PERMISSION_DENIED", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("pro-1", "media-bot", 4199, 4101), adminHeaders(), "")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"PERMISSION_DENIED"`) {
			t.Fatalf("status %d body %s, want typed PERMISSION_DENIED (the transcribed binding is not the ledger binding)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "does not match the principal's unix binding") {
			t.Fatalf("body %s, want the ledger-mismatch refusal word", rec.Body.String())
		}
	})
	assertGatesLedgerEmpty(t, h)
}

// TestManagerSMBAccountEstablishChannelFailureFailsClosed:台账查询通道失
// 效(替身 401 typed 透传 / 通道不可达 SERVER_BUSY)= 资格证明做不出来,
// 一律拒绝,绝不当作存在继续(纪律 5)。
func TestManagerSMBAccountEstablishChannelFailureFailsClosed(t *testing.T) {
	w, h, _ := assembleSMBAccountsForTest(t)

	t.Run("a typed refusal from the core passes through verbatim", func(t *testing.T) {
		plane := &fakeIdentityBindingPlane{token: "rotated-away-token", bindings: map[string]corePrincipalUnixBinding{}}
		wireIdentityCore(t, w, plane)
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("pro-1", "media-bot", 4101, 4101), adminHeaders(), "")
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"UNAUTHORIZED"`) {
			t.Fatalf("status %d body %s, want the typed 401 passthrough", rec.Code, rec.Body.String())
		}
	})
	t.Run("an unreachable core is a typed SERVER_BUSY refusal", func(t *testing.T) {
		dead := httptest.NewServer(http.NewServeMux())
		dead.Close()
		client, err := NewCoreClient(dead.URL, testServiceToken)
		if err != nil {
			t.Fatalf("NewCoreClient: %v", err)
		}
		w.core = client
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish",
			establishBody("pro-1", "media-bot", 4101, 4101), adminHeaders(), "")
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"SERVER_BUSY"`) {
			t.Fatalf("status %d body %s, want typed SERVER_BUSY (an unverifiable target is a refused target)", rec.Code, rec.Body.String())
		}
	})
	assertGatesLedgerEmpty(t, h)
}

// TestManagerSMBAccountEstablishRefusalCarriesNoRequestBodyFields:资格拒
// 绝词不携带请求体字段(出射安全设计:不落日志/错误——拒绝文本点名词形
// 与处置,不回显 unixName/uid/gid)。
func TestManagerSMBAccountEstablishRefusalCarriesNoRequestBodyFields(t *testing.T) {
	w, h, _ := assembleSMBAccountsForTest(t)
	plane := &fakeIdentityBindingPlane{token: testServiceToken, bindings: map[string]corePrincipalUnixBinding{
		"pro-1": {PrincipalUID: "pro-1", UnixName: "media-bot", UnixUID: 4101, UnixGID: 4101},
	}}
	wireIdentityCore(t, w, plane)
	for _, body := range []string{
		establishBody("pro-1", "nobody", 65534, 65534),
		establishBody("pro-1", "media-bot", 0, 4101),
		establishBody("pro-1", "media-bot", 4199, 4101),
	} {
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/smb/accounts/establish", body, adminHeaders(), "")
		if rec.Code < 400 {
			t.Fatalf("status %d body %s, want the typed refusal", rec.Code, rec.Body.String())
		}
		for _, secret := range []string{"nobody", "media-bot", "65534", "4199", "4101"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("refusal body %s carries the request field %q; eligibility refusals must not echo request body fields", rec.Body.String(), secret)
			}
		}
	}
}
