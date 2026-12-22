package contentcore

// storageledger_test.go — Manager 服务协调面(/api/v1/service/*,naslo-
// 8rsl)的验收钉测:
//   - 门契约:未接线部署路由级 typed 404;接线后缺头/错头 401,对头放行
//     (naslo-pdxc 的通用边缘,后续同族协调面消费同一门);
//   - 台账 wire 词形:列表/详情逐字段与 api 面同源(投影经域行,External
//     空间 binding 如实 null);
//   - CAS 词形:stale 基线提交 typed RESOURCE_VERSION_CONFLICT 携带当前
//     版本;命中提交推进基线;release 走「停止管理」语义(Managed →
//     External + 绑定行删除,不删空间行)。
//
// 全部走真实域函数 + 真实 sqlite(完整迁移链)——协调面的业务零复制,
// 钉的是面与 wire,不是域语义(域语义在 internal/domain/storage 自己的
// 测试里)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const serviceToken = "shared-manager-token" // assembleCoreWithManager 的同值令牌

// doService 是协调面的 HTTP 驱动:显式令牌头(门凭据,不是环境 cookie)。
func doService(t *testing.T, h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(ManagerServiceTokenHeader, token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// seedLedger 在 Core 控制库落两行台账事实:一行 Managed 空间带 fslocal 绑
// 定(登记词汇与 root registry 同款),一行 External 空间无绑定。返回两行
// 的 uid。
func seedLedger(t *testing.T, asm *Assembly) (string, string) {
	t.Helper()
	managed, err := storage.CreateSpace(context.Background(), asm.db, storage.SpaceSpec{
		Name:         "tank",
		Management:   storage.ManagementExternal,
		Availability: storage.AvailabilityAvailable,
	})
	if err != nil {
		t.Fatalf("seed managed space: %v", err)
	}
	if _, err := storage.AdoptSpace(context.Background(), asm.db, managed.UID, managed.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "fs-uuid-1", Path: "/mnt/tank",
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	external, err := storage.CreateSpace(context.Background(), asm.db, storage.SpaceSpec{
		Name:         "external-dir",
		Management:   storage.ManagementExternal,
		Availability: storage.AvailabilityUnknown,
	})
	if err != nil {
		t.Fatalf("seed external space: %v", err)
	}
	return managed.UID, external.UID
}

// TestServiceNamespaceAbsentWhenUnwired 钉缺席形态:未接线 Manager 的部署
// 不挂 /api/v1/service/*,回答 BuildMux 兜底的 typed 404(路由级诚实缺
// 席,不是 401/403)。
func TestServiceNamespaceAbsentWhenUnwired(t *testing.T) {
	asm, _ := assembleCore(t)
	for _, r := range [][2]string{
		{http.MethodGet, "/api/v1/service/storage/spaces"},
		{http.MethodPost, "/api/v1/service/storage/spaces/spc-x/baseline"},
		{http.MethodPost, "/api/v1/service/storage/spaces/spc-x/release"},
	} {
		rec := doCore(t, asm.Handler, r[0], r[1], "", nil)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("%s %s unwired → %d (body %s), want typed 404", r[0], r[1], rec.Code, rec.Body.String())
		}
	}
}

// TestServiceTokenGate 钉门契约:缺头/错头 typed 401(不区分两种失败),
// 对头放行进子树。
func TestServiceTokenGate(t *testing.T) {
	asm := assembleCoreWithManager(t, "http://127.0.0.1:9")
	h := asm.Handler
	_, externalUID := seedLedger(t, asm)

	recNoToken := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces", "", "")
	if recNoToken.Code != http.StatusUnauthorized || !strings.Contains(recNoToken.Body.String(), `"UNAUTHORIZED"`) {
		t.Fatalf("no token → %d (body %s), want typed 401", recNoToken.Code, recNoToken.Body.String())
	}
	recBadToken := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces", "", "not-the-shared-secret")
	if recBadToken.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token → %d, want 401 (the gate must not leak which part failed)", recBadToken.Code)
	}
	// 错头不因方法而异:写动词同门。
	recBadWrite := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+externalUID+"/release",
		`{"expectedVersion":1}`, "wrong-again")
	if recBadWrite.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token on write → %d, want 401", recBadWrite.Code)
	}
	recOK := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces", "", serviceToken)
	if recOK.Code != http.StatusOK {
		t.Fatalf("correct token → %d (body %s), want 200", recOK.Code, recOK.Body.String())
	}
}

// TestServiceStorageLedgerWireShape 钉台账读词形:列表逐字段与 api 面同
// 源(绑定强字段、drift、External 空间 binding null);详情 404 typed 透
// 传。
func TestServiceStorageLedgerWireShape(t *testing.T) {
	asm := assembleCoreWithManager(t, "http://127.0.0.1:9")
	h := asm.Handler
	managedUID, externalUID := seedLedger(t, asm)

	rec := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces", "", serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d (body %s)", rec.Code, rec.Body.String())
	}
	var doc struct {
		Spaces []apiStorageSpaceDetailShim `json:"spaces"`
	}
	if err := json.Unmarshal([]byte(rec.Body.String()), &doc); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(doc.Spaces) != 2 {
		t.Fatalf("list rows = %d, want 2", len(doc.Spaces))
	}
	byUID := map[string]apiStorageSpaceDetailShim{}
	for _, s := range doc.Spaces {
		byUID[s.UID] = s
	}
	managed := byUID[managedUID]
	if managed.Name != "tank" || managed.Management != string(storage.ManagementManaged) ||
		managed.Availability != string(storage.AvailabilityAvailable) ||
		managed.EntityVersion != 2 || managed.Drift {
		t.Fatalf("managed row = %+v", managed)
	}
	if managed.Binding == nil || managed.Binding.Provider != "fslocal" ||
		managed.Binding.FsUUID != "fs-uuid-1" || managed.Binding.Path != "/mnt/tank" ||
		managed.Binding.SpaceUID != managedUID {
		t.Fatalf("managed binding = %+v", managed.Binding)
	}
	external := byUID[externalUID]
	if external.Binding != nil {
		t.Fatalf("external binding = %+v, want honest null", external.Binding)
	}

	// 详情:命中/未命中两形态。
	recDetail := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces/"+managedUID, "", serviceToken)
	if recDetail.Code != http.StatusOK || !strings.Contains(recDetail.Body.String(), "fs-uuid-1") {
		t.Fatalf("detail: %d (body %s)", recDetail.Code, recDetail.Body.String())
	}
	recMissing := doService(t, h, http.MethodGet, "/api/v1/service/storage/spaces/spc-none", "", serviceToken)
	if recMissing.Code != http.StatusNotFound || !strings.Contains(recMissing.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("missing detail: %d (body %s), want typed 404", recMissing.Code, recMissing.Body.String())
	}
}

// TestServiceBaselineAndReleaseCAS 钉写动词:CAS 词形与「停止管理」语义。
func TestServiceBaselineAndReleaseCAS(t *testing.T) {
	asm := assembleCoreWithManager(t, "http://127.0.0.1:9")
	h := asm.Handler
	managedUID, _ := seedLedger(t, asm)
	ctx := context.Background()

	// 词形门:expectedVersion 缺席/非正、基线缺 actor → typed SCHEMA_INVALID。
	recBad := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/baseline",
		`{"expectedVersion":0}`, serviceToken)
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), `"SCHEMA_INVALID"`) {
		t.Fatalf("baseline without version: %d (body %s)", recBad.Code, recBad.Body.String())
	}
	recNoActor := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/baseline",
		`{"expectedVersion":2}`, serviceToken)
	if recNoActor.Code != http.StatusUnprocessableEntity {
		t.Fatalf("baseline without actor: %d (body %s), want 422 — the audit row has no actorless form", recNoActor.Code, recNoActor.Body.String())
	}
	recMalformed := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/baseline",
		`{"expectedVersion":2,"actorUid":"usr-x","extra":true}`, serviceToken)
	if recMalformed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed body: %d, want 422 (strict decode)", recMalformed.Code)
	}

	// CAS 落空:stale 提交 typed RESOURCE_VERSION_CONFLICT 携带当前版本。
	recStale := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/baseline",
		`{"expectedVersion":1,"actorUid":"usr-admin123"}`, serviceToken)
	if recStale.Code != http.StatusConflict || !strings.Contains(recStale.Body.String(), `"RESOURCE_VERSION_CONFLICT"`) {
		t.Fatalf("stale baseline: %d (body %s), want typed 409", recStale.Code, recStale.Body.String())
	}

	// CAS 命中:200;写后必观察——confirmed 推进到 observed(域行事实)。
	before, err := storage.GetSpace(ctx, asm.db, managedUID)
	if err != nil {
		t.Fatalf("read space: %v", err)
	}
	recOK := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/baseline",
		jsonMust(map[string]any{"expectedVersion": before.EntityVersion, "actorUid": "usr-admin123"}), serviceToken)
	if recOK.Code != http.StatusOK {
		t.Fatalf("baseline confirm: %d (body %s)", recOK.Code, recOK.Body.String())
	}
	after, err := storage.GetSpace(ctx, asm.db, managedUID)
	if err != nil {
		t.Fatalf("reread space: %v", err)
	}
	if after.ConfirmedRevision != after.ObservedRevision {
		t.Fatalf("confirmed %d != observed %d — the baseline did not advance", after.ConfirmedRevision, after.ObservedRevision)
	}
	if after.EntityVersion != before.EntityVersion+1 {
		t.Fatalf("entityVersion %d after baseline, want %d (CAS 命中也是可观察变更)", after.EntityVersion, before.EntityVersion+1)
	}

	// 停止管理:CAS 命中 → Managed → External + 绑定行删除;空间行保留。
	recRelease := doService(t, h, http.MethodPost, "/api/v1/service/storage/spaces/"+managedUID+"/release",
		jsonMust(map[string]any{"expectedVersion": after.EntityVersion}), serviceToken)
	if recRelease.Code != http.StatusOK {
		t.Fatalf("release: %d (body %s)", recRelease.Code, recRelease.Body.String())
	}
	released, err := storage.GetSpace(ctx, asm.db, managedUID)
	if err != nil {
		t.Fatalf("reread released space: %v", err)
	}
	if released.Management != storage.ManagementExternal {
		t.Fatalf("management = %s, want External — releasing stops management, it does not delete the space", released.Management)
	}
	if _, err := storage.GetBinding(ctx, asm.db, managedUID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after release: %v, want typed NOT_FOUND (绑定行删除)", err)
	}
}

// apiStorageSpaceDetailShim 是协调面 wire 行的测试解码形状(与
// api.StorageSpaceDetailView 同形;测试本地 shim,不把 api 类型绑进断言)。
type apiStorageSpaceDetailShim struct {
	UID               string `json:"uid"`
	Name              string `json:"name"`
	Management        string `json:"management"`
	Availability      string `json:"availability"`
	ConfirmedRevision int64  `json:"confirmedRevision"`
	ObservedRevision  int64  `json:"observedRevision"`
	EntityVersion     int64  `json:"entityVersion"`
	Drift             bool   `json:"drift"`
	Binding           *struct {
		Provider string `json:"provider"`
		FsUUID   string `json:"fsUuid"`
		Path     string `json:"path"`
		SpaceUID string `json:"spaceUid"`
	} `json:"binding"`
}

func jsonMust(v any) string {
	data, err := jsonx.CanonicalJSON(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
