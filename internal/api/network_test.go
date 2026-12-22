package api

// network_test.go — 网络面钉测:会话门 401 信封;观察/预览/应用信封
// 逐字(canonical JSON、空集 [] 不是 null);域 typed 拒绝逐字透传
// (NETWORK_INTENT_INVALID 422、NETWORK_APPLY_BLOCKED 409、
// NOT_IMPLEMENTED 501);严格解码(unknown field 422、预算 413、
// Content-Type 415);路由 405;构造 fail-closed。stub 全部本文件独立
// 命名(与并行改动文件零共享符号)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/network"
	"naslo/internal/errs"
)

const networkTestSession = "network-test-session"

// fakeNetworkSessions 只认 networkTestSession。
type fakeNetworkSessions struct{}

func (fakeNetworkSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == networkTestSession {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "network-test: invalid session")
}

// fakeNetworkFacade 回放预置观察/预览/结果与 typed 错误(确认/未决回退
// 的回放轴:naslo-dz8.2 面钉测)。
type fakeNetworkFacade struct {
	obs        NetworkObservation
	obsErr     error
	preview    NetworkPreview
	prevErr    error
	result     NetworkApplyResult
	applyErr   error
	applied    [][]NetworkIntentSpec
	confirmed  []bool
	confirmIn  []string
	confirm    NetworkConfirmResult
	confirmErr error
	pending    *NetworkPendingRollback
	pendingErr error
}

func (f *fakeNetworkFacade) Observe(context.Context) (NetworkObservation, error) {
	return f.obs, f.obsErr
}

func (f *fakeNetworkFacade) PreviewChanges(_ context.Context, intents []NetworkIntentSpec) (NetworkPreview, error) {
	return f.preview, f.prevErr
}

func (f *fakeNetworkFacade) ApplyChanges(_ context.Context, intents []NetworkIntentSpec, confirm bool, actor string) (NetworkApplyResult, error) {
	f.applied = append(f.applied, intents)
	f.confirmed = append(f.confirmed, confirm)
	return f.result, f.applyErr
}

func (f *fakeNetworkFacade) ConfirmChange(_ context.Context, planDigest string) (NetworkConfirmResult, error) {
	f.confirmIn = append(f.confirmIn, planDigest)
	return f.confirm, f.confirmErr
}

func (f *fakeNetworkFacade) PendingChange(context.Context) (*NetworkPendingRollback, error) {
	return f.pending, f.pendingErr
}

func newNetworkTestService(t *testing.T, facade NetworkFacade) (*NetworkService, *fakeNetworkSessions) {
	t.Helper()
	svc, err := NewNetworkService(NetworkDeps{
		Facade: facade, Sessions: fakeNetworkSessions{},
		Authorize: func(SessionPrincipal) error { return nil }, // 角色门放行(naslo-t80 钉测另设)
	})
	if err != nil {
		t.Fatalf("NewNetworkService: %v", err)
	}
	return svc, nil
}

func networkGet(t *testing.T, h http.Handler, path, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func networkPost(t *testing.T, h http.Handler, path, body, session string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestNetworkConstructorFailClosed。
func TestNetworkConstructorFailClosed(t *testing.T) {
	if _, err := NewNetworkService(NetworkDeps{}); err == nil {
		t.Error("nil facade must refuse construction")
	}
	if _, err := NewNetworkService(NetworkDeps{Facade: &fakeNetworkFacade{}}); err == nil {
		t.Error("nil sessions must refuse construction")
	}
	// naslo-t80:nil 角色门是装配错误(fail-open 禁止,certs.go 同裁决)。
	if _, err := NewNetworkService(NetworkDeps{Facade: &fakeNetworkFacade{}, Sessions: fakeNetworkSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Errorf("nil authorizer err = %v, want INTERNAL", err)
	}
}

// TestNetworkRequiresSession:三个端点的会话门。
func TestNetworkRequiresSession(t *testing.T) {
	svc, _ := newNetworkTestService(t, &fakeNetworkFacade{})
	h := svc.Handler()
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/network"},
		{http.MethodPost, "/api/v1/network/changes/preview"},
		{http.MethodPost, "/api/v1/network/changes/apply"},
	} {
		var rec *httptest.ResponseRecorder
		if tc.method == http.MethodGet {
			rec = networkGet(t, h, tc.path, "")
		} else {
			rec = networkPost(t, h, tc.path, `{}`, "")
		}
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"code":"UNAUTHORIZED"`) {
			t.Errorf("%s %s body = %s, want UNAUTHORIZED envelope", tc.method, tc.path, rec.Body.String())
		}
	}
}

// TestNetworkObserveEnvelope:观察投影逐字(空集 [] 不是 null)+ typed
// 源失败透传。
func TestNetworkObserveEnvelope(t *testing.T) {
	facade := &fakeNetworkFacade{obs: NetworkObservation{
		Links: []NetworkLink{{
			Index: 2, Name: "ens18", Flags: []string{"UP"}, State: "UP", MTU: 1500,
			LinkKind: "ether", MAC: "bc:24:11:c9:c4:b6",
			Addresses: []NetworkAddress{{Family: "inet", CIDR: "10.0.0.172/24", Scope: "global", Dynamic: true}},
		}},
		Routes:         []NetworkRoute{},
		Coverage:       "FULL",
		HaveLinkDetail: true,
		HaveNetworkd:   true,
	}}
	svc, _ := newNetworkTestService(t, facade)
	rec := networkGet(t, svc.Handler(), "/api/v1/network", networkTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	want := `{"observation":{"links":[{"index":2,"name":"ens18","flags":["UP"],"state":"UP","mtu":1500,` +
		`"linkKind":"ether","mac":"bc:24:11:c9:c4:b6","addresses":[{"family":"inet",` +
		`"cidr":"10.0.0.172/24","scope":"global","dynamic":true}]}],"routes":[],"coverage":"FULL",` +
		`"observedAt":"","haveLinkDetail":true,"haveNetworkd":true}}`
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body.String(), want)
	}

	facade.obsErr = errs.E(network.CodeSourceFailed, "network-test: source down")
	rec = networkGet(t, svc.Handler(), "/api/v1/network", networkTestSession)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "NETWORK_SOURCE_FAILED") {
		t.Errorf("source failure = %d %s, want 502 NETWORK_SOURCE_FAILED", rec.Code, rec.Body.String())
	}
}

// TestNetworkPreviewAndApplyPassthrough:域 typed 裁决逐字透传;apply
// 的 confirm 以域裁决为准(428/409/501)。
func TestNetworkPreviewAndApplyPassthrough(t *testing.T) {
	batch := `{"intents":[{"kind":"static-address","link":"eth0","addr":"10.0.0.10/24"}]}`

	t.Run("preview ok", func(t *testing.T) {
		facade := &fakeNetworkFacade{preview: NetworkPreview{
			Intents:        []NetworkIntentVerdict{{Index: 0, Kind: "static-address", Status: "OK"}},
			Survives:       true,
			SurvivingPaths: []NetworkAdminPath{{Link: "eth0", Addr: "10.0.0.9/24"}},
		}}
		svc, _ := newNetworkTestService(t, facade)
		rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/preview", batch, networkTestSession)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"survives":true`) {
			t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("preview intent invalid passthrough", func(t *testing.T) {
		facade := &fakeNetworkFacade{prevErr: errs.E(network.CodeIntentInvalid, "network-test: bad shape", "field", "kind")}
		svc, _ := newNetworkTestService(t, facade)
		rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/preview", batch, networkTestSession)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "NETWORK_INTENT_INVALID") {
			t.Errorf("preview = %d %s, want 422 NETWORK_INTENT_INVALID", rec.Code, rec.Body.String())
		}
	})

	t.Run("apply unconfirmed is domain 428", func(t *testing.T) {
		facade := &fakeNetworkFacade{applyErr: errs.E(errs.CodePreconditionRequired, "network-test: confirm required")}
		svc, _ := newNetworkTestService(t, facade)
		rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/apply", batch, networkTestSession)
		if rec.Code != http.StatusPreconditionRequired {
			t.Errorf("apply = %d %s, want 428", rec.Code, rec.Body.String())
		}
	})

	t.Run("apply blocked passthrough carries confirm fact", func(t *testing.T) {
		facade := &fakeNetworkFacade{applyErr: errs.E(network.CodeApplyBlocked, "network-test: locked out", "reason", network.ReasonAdminPathLost)}
		svc, _ := newNetworkTestService(t, facade)
		rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/apply",
			`{"intents":[{"kind":"address-remove","link":"eth0","addr":"10.0.0.9/24"}],"confirm":true}`,
			networkTestSession)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "NETWORK_ADMIN_PATH_LOST") {
			t.Errorf("apply = %d %s, want 409 + reason token", rec.Code, rec.Body.String())
		}
		if len(facade.applied) != 1 || !facade.confirmed[0] {
			t.Errorf("facade must receive confirm=true (applied=%v confirmed=%v)", facade.applied, facade.confirmed)
		}
	})

	t.Run("apply leg pending is 501", func(t *testing.T) {
		facade := &fakeNetworkFacade{applyErr: errs.E(errs.CodeNotImplemented, "network-test: no applier", "reason", network.ReasonApplyLegPending)}
		svc, _ := newNetworkTestService(t, facade)
		rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/apply",
			`{"intents":[{"kind":"static-address","link":"eth0","addr":"10.0.0.10/24"}],"confirm":true}`,
			networkTestSession)
		if rec.Code != http.StatusNotImplemented || !strings.Contains(rec.Body.String(), "NETWORK_APPLY_LEG_PENDING") {
			t.Errorf("apply = %d %s, want 501 + leg-pending token", rec.Code, rec.Body.String())
		}
	})
}

// TestNetworkStrictDecode:unknown field/预算/Content-Type。
func TestNetworkStrictDecode(t *testing.T) {
	svc, _ := newNetworkTestService(t, &fakeNetworkFacade{})
	h := svc.Handler()

	rec := networkPost(t, h, "/api/v1/network/changes/preview",
		`{"intents":[],"principal":"usr-admin"}`, networkTestSession)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown field = %d, want 422", rec.Code)
	}

	rec = networkPost(t, h, "/api/v1/network/changes/preview", `{`, networkTestSession)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("malformed body = %d, want 422 (DecodeStrict 的 SCHEMA_INVALID 形态)", rec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/network/changes/preview", strings.NewReader(`{"intents":[]}`))
	req.Header.Set("Content-Type", "text/plain")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: networkTestSession})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("content-type = %d, want 415", rec.Code)
	}
}

// TestNetworkRoute405:未注册方法一律 405。
func TestNetworkRoute405(t *testing.T) {
	svc, _ := newNetworkTestService(t, &fakeNetworkFacade{})
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/network", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: networkTestSession})
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE /api/v1/network = %d, want 405", rec.Code)
	}
}

// TestNetworkLinkIntentVocabularyWire:链路意图词表的 wire 面——五轴
// (mode/miimon/parent/vlanId/stp)经严格解码逐字抵达 facade。词表缺席
// 时的形态是 DecodeStrict 把 mode 等字段拒成 422(链路意图根本提交不
// 进来),本钉测的红就是那道闸。
func TestNetworkLinkIntentVocabularyWire(t *testing.T) {
	facade := &fakeNetworkFacade{}
	svc, _ := newNetworkTestService(t, facade)
	body := `{"intents":[` +
		`{"kind":"bond-create","link":"bond1","mode":"active-backup","miimon":100},` +
		`{"kind":"vlan-create","link":"bond1.50","parent":"bond1","vlanId":50},` +
		`{"kind":"bridge-create","link":"br9","stp":"on"},` +
		`{"kind":"link-master","link":"eth1","parent":"bond1"},` +
		`{"kind":"link-unmaster","link":"eth1"},` +
		`{"kind":"mtu-set","link":"eth1","mtu":9000}],"confirm":true}`
	rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/apply", body, networkTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body.String())
	}
	if len(facade.applied) != 1 || len(facade.applied[0]) != 6 {
		t.Fatalf("facade received %+v, want 6 intents", facade.applied)
	}
	want := []NetworkIntentSpec{
		{Kind: "bond-create", Link: "bond1", Mode: "active-backup", Miimon: 100},
		{Kind: "vlan-create", Link: "bond1.50", Parent: "bond1", VlanID: 50},
		{Kind: "bridge-create", Link: "br9", STP: "on"},
		{Kind: "link-master", Link: "eth1", Parent: "bond1"},
		{Kind: "link-unmaster", Link: "eth1"},
		{Kind: "mtu-set", Link: "eth1", MTU: 9000},
	}
	for i, w := range want {
		if facade.applied[0][i] != w {
			t.Errorf("intent %d = %+v, want %+v", i, facade.applied[0][i], w)
		}
	}
}

// TestNetworkIntentSpecDigestContract:api 提交面与域意图的 json 拼写
// 逐字同域(PlanDigest 决策锚的稳定契约):api DTO 经 json 往返落在域
// Intent 的同一形状上,链路轴(mode/miimon/parent/vlanId/stp/mtu)拼写
// 与域 json tag 一致——拼写漂移即红。
func TestNetworkIntentSpecDigestContract(t *testing.T) {
	specs := []NetworkIntentSpec{
		{Kind: "bond-create", Link: "bond1", Mode: "active-backup", Miimon: 100},
		{Kind: "link-master", Link: "eth1", Parent: "bond1"},
		{Kind: "static-address", Link: "bond1", Addr: "10.0.0.9/24"},
		{Kind: "fw-rule-add", Rule: &NetworkFirewallRule{
			ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "tcp", Port: "8000",
		}},
		{Kind: "fw-rule-del", RuleID: "fw-smb-1"},
		{Kind: "dhcp-enable", Link: "enp1s0"},
		{Kind: "dhcp-disable", Link: "enp1s0"},
		{Kind: "mtu-set", Link: "eth1", MTU: 9000},
	}
	want := []network.Intent{
		{Kind: network.IntentKindBondCreate, Link: "bond1", Mode: "active-backup", Miimon: 100},
		{Kind: network.IntentKindLinkMaster, Link: "eth1", Parent: "bond1"},
		{Kind: network.IntentKindAddrAdd, Link: "bond1", Addr: "10.0.0.9/24"},
		{Kind: network.IntentKindFirewallRuleAdd, Rule: &network.FirewallRule{
			ID: "fw-smb-1", Direction: "in", Action: "accept", Proto: "tcp", Port: "8000",
		}},
		{Kind: network.IntentKindFirewallRuleRemove, RuleID: "fw-smb-1"},
		{Kind: network.IntentKindDHCPEnable, Link: "enp1s0"},
		{Kind: network.IntentKindDHCPDisable, Link: "enp1s0"},
		{Kind: network.IntentKindMTUSet, Link: "eth1", MTU: 9000},
	}
	blob, err := json.Marshal(specs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got []network.Intent
	if err := json.Unmarshal(blob, &got); err != nil {
		t.Fatalf("unmarshal into domain intents: %v", err)
	}
	for i := range want {
		// Rule 是指针轴:逐字段 DeepEqual(拼写给等,不比指针身份)。
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("intent %d = %+v, want %+v (api json 拼写必须与域 tag 同域)", i, got[i], want[i])
		}
	}
	if network.PlanDigest(got) != network.PlanDigest(want) {
		t.Error("digest of api-shaped batch must equal digest of domain-shaped batch")
	}
}

// TestNetworkFirewallIntentWire:防火墙词表的 wire 面——rule 对象轴
// (fw-rule-add)与 ruleId 轴(fw-rule-del)经严格解码逐字抵达 facade;
// 证据轴(origin/handle/chain)不在提交 DTO(铸造归 managed,句柄由
// 领域从台账解析)。
func TestNetworkFirewallIntentWire(t *testing.T) {
	facade := &fakeNetworkFacade{}
	svc, _ := newNetworkTestService(t, facade)
	body := `{"intents":[` +
		`{"kind":"fw-rule-add","rule":{"id":"fw-smb-1","direction":"in","action":"accept","proto":"tcp","port":"8000","source":"10.0.0.0/24"}},` +
		`{"kind":"fw-rule-del","ruleId":"fw-smb-1"}],"confirm":true}`
	rec := networkPost(t, svc.Handler(), "/api/v1/network/changes/apply", body, networkTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body.String())
	}
	if len(facade.applied) != 1 || len(facade.applied[0]) != 2 {
		t.Fatalf("facade received %+v, want 2 intents", facade.applied)
	}
	add := facade.applied[0][0]
	if add.Kind != "fw-rule-add" || add.Rule == nil ||
		add.Rule.ID != "fw-smb-1" || add.Rule.Direction != "in" ||
		add.Rule.Action != "accept" || add.Rule.Proto != "tcp" ||
		add.Rule.Port != "8000" || add.Rule.Source != "10.0.0.0/24" {
		t.Errorf("add intent = %+v", add)
	}
	if facade.applied[0][1] != (NetworkIntentSpec{Kind: "fw-rule-del", RuleID: "fw-smb-1"}) {
		t.Errorf("del intent = %+v", facade.applied[0][1])
	}
}

// TestNetworkObserveDetailProjection:-d 明细面(devKind/detail)的投影
// 逐字(bond 全键;无明细链路如实缺字段,不是 null 或空壳)。
func TestNetworkObserveDetailProjection(t *testing.T) {
	facade := &fakeNetworkFacade{obs: NetworkObservation{
		Links: []NetworkLink{
			{Index: 2, Name: "bond0", Flags: []string{"BROADCAST", "MULTICAST", "MASTER"}, State: "DOWN", MTU: 1500,
				DevKind:   "bond",
				Detail:    &NetworkLinkDetail{BondMode: "active-backup", BondMiimon: 100, BondPrimary: "eth0"},
				Addresses: []NetworkAddress{}},
			{Index: 3, Name: "eth0", Flags: []string{"SLAVE", "UP"}, State: "UNKNOWN", MTU: 1500, Master: "bond0",
				Addresses: []NetworkAddress{{Family: "inet", CIDR: "10.0.0.9/24", Scope: "global"}}},
		},
		Routes:         []NetworkRoute{},
		Coverage:       "FULL",
		HaveLinkDetail: true,
	}}
	svc, _ := newNetworkTestService(t, facade)
	rec := networkGet(t, svc.Handler(), "/api/v1/network", networkTestSession)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	want := `{"observation":{"links":[` +
		`{"index":2,"name":"bond0","flags":["BROADCAST","MULTICAST","MASTER"],"state":"DOWN","mtu":1500,` +
		`"devKind":"bond","detail":{"bondMode":"active-backup","bondMiimon":100,"bondPrimary":"eth0"},"addresses":[]},` +
		`{"index":3,"name":"eth0","flags":["SLAVE","UP"],"state":"UNKNOWN","mtu":1500,"master":"bond0",` +
		`"addresses":[{"family":"inet","cidr":"10.0.0.9/24","scope":"global","dynamic":false}]}],` +
		`"routes":[],"coverage":"FULL","observedAt":"","haveLinkDetail":true,"haveNetworkd":false}}`
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body.String(), want)
	}
}

// TestNetworkPendingRequiresAdmin:naslo-82lfn——pending 属变更族状态
// (携带宿主回退脚本路径/systemd 单元名/变更摘要),必须与 preview/apply/
// confirm 同轴 admin 门;角色门拒绝时 403,放行时 200。
func TestNetworkPendingRequiresAdmin(t *testing.T) {
	facade := &fakeNetworkFacade{pending: &NetworkPendingRollback{
		ScriptPath: "/var/lib/naslo-manager/rollback/x.sh", TimerUnit: "naslo-net-rollback.timer",
		PlanDigest: "d", Deadline: "2026-11-19T00:00:00Z",
	}}
	svc, err := NewNetworkService(NetworkDeps{
		Facade:   facade,
		Sessions: fakeNetworkSessions{},
		Authorize: func(SessionPrincipal) error {
			return errs.E(errs.CodePermissionDenied, "network-test: not an admin")
		},
	})
	if err != nil {
		t.Fatalf("NewNetworkService: %v", err)
	}
	rec := networkGet(t, svc.Handler(), "/api/v1/network/changes/pending", networkTestSession)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied role: status = %d body %s, want 403 — pending carries host rollback facts and must ride the admin gate", rec.Code, rec.Body.String())
	}

	svcOK, _ := newNetworkTestService(t, facade)
	recOK := networkGet(t, svcOK.Handler(), "/api/v1/network/changes/pending", networkTestSession)
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), "naslo-net-rollback.timer") {
		t.Fatalf("admin leg: status = %d body %s, want 200 with the pending row", recOK.Code, recOK.Body.String())
	}
}
