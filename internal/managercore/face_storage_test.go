package managercore

// face_storage_test.go — storage 管理面(naslo-8rsl)的装配验收:
//   - 挂载钉:观察面 + 台账读/生命周期面在令牌门内在场(401 形态),
//     缺席族子动词按服务 mux 的 404/405 词形诚实缺席;
//   - 协调钉:台账读/基线确认/停止管理逐请求走到 Core 协调对端(令牌头、
//     路径、CAS 体),typed 错误信封逐字透传(404/409),传输三态折叠
//     (读失败 SERVER_BUSY,写失联 OPERATION_UNCERTAIN);
//   - 无双写延续:台账管理写(基线确认)之后,Manager 自持库的
//     space/bindings/grants 行恒零行(§1.1;assertTableEmpty 模式与
//     wiring_test.go 同源)。
//
// 协调对端是按 wire 契约说话的 httptest 替身;Core 侧同词形的生产行为
// 由 contentcore 的 storageledger_test.go 用真实域函数钉死——两侧独立钉
// 同一契约,缝即词形。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/platform/hw"
)

const stubCoreToken = testServiceToken

// ledgerStub 是 Core 台账协调对端的测试替身:按注册的 handler 表逐请求回
// 答,并记录收到的请求(令牌头/路径/体)供断言。
type ledgerStub struct {
	t      *testing.T
	mu     sync.Mutex
	got    []stubRequest
	handle func(t *testing.T, r stubRequest) (int, string)
}

type stubRequest struct {
	Method string
	Path   string
	Token  string
	Body   string
}

func newLedgerStub(t *testing.T, handle func(t *testing.T, r stubRequest) (int, string)) *httptest.Server {
	stub := &ledgerStub{t: t, handle: handle}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := new(strings.Builder)
		_, _ = io.Copy(body, r.Body)
		stub.mu.Lock()
		req := stubRequest{Method: r.Method, Path: r.URL.Path, Token: r.Header.Get(serviceTokenHeader), Body: body.String()}
		stub.got = append(stub.got, req)
		stub.mu.Unlock()
		status, payload := handle(t, req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(payload))
	}))
}

func requireStubCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	if env.Error.Code != code {
		t.Fatalf("error code = %q, want %q", env.Error.Code, code)
	}
}

// stubSpacesDoc 是对端台账文档的 canonical 词形(与 contentcore 的
// projectLedgerDetail 同形):一行 Managed 空间带绑定 + 一行 External 空
// 间无绑定。
const stubSpacesDoc = `{"spaces":[
	{"uid":"spc-ledger1","name":"tank","management":"MANAGED","availability":"AVAILABLE",
	 "confirmedRevision":2,"observedRevision":2,"entityVersion":3,"drift":false,
	 "createdAt":"2026-10-23T00:00:00Z","updatedAt":"2026-10-23T00:00:00Z",
	 "binding":{"uid":"bnd-ledger1","spaceUid":"spc-ledger1","provider":"fslocal","fsUuid":"fs-uuid-1","path":"/mnt/tank","createdAt":"2026-10-23T00:00:00Z"}},
	{"uid":"spc-ext1","name":"external-dir","management":"EXTERNAL","availability":"UNKNOWN",
	 "confirmedRevision":0,"observedRevision":0,"entityVersion":1,"drift":false,
	 "createdAt":"2026-10-23T00:00:00Z","updatedAt":"2026-10-23T00:00:00Z","binding":null}
]}`

// assembleManagerWithCore 构造指向替身 Core 的完整装配(罐头观察源,扫描
// 腿不 exec)。
func assembleManagerWithCore(t *testing.T, coreURL string) *Assembly {
	t.Helper()
	dir := t.TempDir()
	asm, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL:  coreURL,
		Observer: &hw.Real{Runner: cannedManagerLSBLK{stdout: twoDiskManagerLSBLK}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm
}

// TestManagerStorageFaceRoutesMounted 正向钉:storage 观察面与台账面在令
// 牌门内在场;无令牌 401(路由存在),admin 200。
func TestManagerStorageFaceRoutesMounted(t *testing.T) {
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		if r.Method == http.MethodGet && r.Path == "/api/v1/service/storage/spaces" {
			return http.StatusOK, stubSpacesDoc
		}
		return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"absent"}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	present := [][2]string{
		{http.MethodGet, "/api/v1/storage/spaces"},
		{http.MethodGet, "/api/v1/storage/disks"},
	}
	for _, r := range present {
		rec := doManager(t, h, r[0], r[1], "", nil, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without token → %d, want the gate's 401 (route must exist behind the gate)", r[0], r[1], rec.Code)
		}
	}

	// 台账读:投影自对端文档(两行;列表词形无绑定——绑定在详情,api 面
	// 同源)。
	recSpaces := doManager(t, h, http.MethodGet, "/api/v1/storage/spaces", "", adminHeaders(), "")
	if recSpaces.Code != http.StatusOK {
		t.Fatalf("spaces: status %d body %s", recSpaces.Code, recSpaces.Body.String())
	}
	var doc struct {
		Spaces []struct {
			UID          string `json:"uid"`
			Management   string `json:"management"`
			Availability string `json:"availability"`
			Drift        bool   `json:"drift"`
		} `json:"spaces"`
	}
	if err := json.Unmarshal(recSpaces.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode spaces: %v", err)
	}
	if len(doc.Spaces) != 2 || doc.Spaces[0].UID != "spc-ledger1" ||
		doc.Spaces[0].Management != "MANAGED" || doc.Spaces[1].UID != "spc-ext1" ||
		doc.Spaces[1].Availability != "UNKNOWN" {
		t.Fatalf("projected spaces = %+v", doc.Spaces)
	}

	// 观察读:罐头观察源的扫描投影应答 200,scan/disks 词形在场。
	recDisks := doManager(t, h, http.MethodGet, "/api/v1/storage/disks", "", adminHeaders(), "")
	if recDisks.Code != http.StatusOK {
		t.Fatalf("disks: status %d body %s", recDisks.Code, recDisks.Body.String())
	}
	var disksDoc struct {
		Scan  *json.RawMessage `json:"scan"`
		Disks []struct {
			MajorMinor string `json:"majorMinor"`
		} `json:"disks"`
	}
	if err := json.Unmarshal(recDisks.Body.Bytes(), &disksDoc); err != nil {
		t.Fatalf("decode disks: %v", err)
	}
	if len(disksDoc.Disks) == 0 {
		t.Fatalf("disks empty — the canned observation must reach the face (body %s)", recDisks.Body.String())
	}

	// USER 主体:读面 session 门放行(与 nasd 同权威)。
	recUser := doManager(t, h, http.MethodGet, "/api/v1/storage/spaces", "", userHeaders(), "")
	if recUser.Code != http.StatusOK {
		t.Fatalf("user spaces read: status %d body %s", recUser.Code, recUser.Body.String())
	}
}

// TestManagerStorageFaceAbsentRoutesAndVerbs 反向钉(naslo-ca0d 修订;
// naslo-0o2m 冗余创建族、naslo-zq3u 销毁族摘除缺席后缺席清单收缩):挂载
// 面扩展后的缺席分两形——
//   - 依赖未注入的路径(quotas/migrations/grants)不在服务 mux,
//     404(路径无归属);
//   - 路径在服务 mux 而面方法诚实缺席的动词(zfs export 族),
//     typed NOT_IMPLEMENTED 501(Terminal——缺席词保留给真正缺席的装配,
//     缺席清单与理由见 storageforward.go 文件头)。
//
// 都不是假成功;创建/初始化/冗余/销毁链已挂载,其钉在链转发钉测。
func TestManagerStorageFaceAbsentRoutesAndVerbs(t *testing.T) {
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		t.Fatalf("absent family verb reached the core coordination channel: %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"absent"}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler
	// 依赖未注入 → 服务 mux typed 404(路径无归属;与 8rsl 缺席钉同形:
	// 服务 mux 的默认 404 是纯词形,装配级 typed 兜底只覆盖未挂载前缀)。
	for _, r := range [][2]string{
		{http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/migrate"},
		{http.MethodGet, "/api/v1/storage/spaces/spc-ledger1/migrations"},
		{http.MethodGet, "/api/v1/storage/migrations/mig-1"},
		{http.MethodGet, "/api/v1/storage/spaces/spc-ledger1/grants"},
		{http.MethodGet, "/api/v1/storage/quotas/SHARED_FOLDER/shf-1"},
	} {
		rec := doManager(t, h, r[0], r[1], "{}", adminHeaders(), "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("absent route %s %s answered %d (body %s), want the service mux's 404", r[0], r[1], rec.Code, rec.Body.String())
		}
	}
	// 路径挂载而面缺席 → typed NOT_IMPLEMENTED(501)。
	for _, r := range [][2]string{
		{http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/export"},
		{http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/import-exported"},
	} {
		rec := doManager(t, h, r[0], r[1], "{}", adminHeaders(), "")
		requireManagerCode(t, rec, http.StatusNotImplemented, errs.CodeNotImplemented)
	}
}

// TestManagerDestroyChainForwardsToCore 钉销毁族链转发契约(naslo-zq3u 摘
// 除 501 缺席后的转发形状,create/init 同族):admin 门通过后,destroy-
// precheck/destroy-plan/destroy 携带令牌头与请求字段转发 Core 的 chains
// 子树(执行链另携 actor——storage.destroy 审计行的落账主体);应答视图
// 逐字透传;对端 typed 信封(确认门 428/锚失配 409)逐字重建;USER 主体
// 在 admin 门即拒,请求不出 Manager;链转发之后 Manager 自持库的台账表恒
// 零行(§1.1,台账落 Core)。
func TestManagerDestroyChainForwardsToCore(t *testing.T) {
	var mu sync.Mutex
	last := map[string]stubRequest{}
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch r.Path {
		case "/api/v1/service/storage/chains/destroy-precheck",
			"/api/v1/service/storage/chains/destroy-plan",
			"/api/v1/service/storage/chains/destroy":
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
		}
		mu.Lock()
		last[r.Path] = r
		mu.Unlock()
		if r.Token != stubCoreToken {
			t.Fatalf("chain call carries token %q, want the shared service token", r.Token)
		}
		switch r.Path {
		case "/api/v1/service/storage/chains/destroy-precheck":
			if strings.Contains(r.Body, `"spaceUid":"spc-dest1"`) {
				return http.StatusOK, `{"spaceUid":"spc-dest1","bindingUid":"bnd-dest1","deviceName":"sdb","deviceMajorMinor":"8:16","fsUuid":"fs-dest-1","identity":"VERIFIED","deviceClass":"BASIC","sharedAccess":false}`
			}
			return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"space absent"}}`
		case "/api/v1/service/storage/chains/destroy-plan":
			if strings.Contains(r.Body, `"spaceUid":"spc-dest1"`) {
				return http.StatusOK, `{"spaceUid":"spc-dest1","bindingUid":"bnd-dest1","deviceName":"sdb","deviceMajorMinor":"8:16","fsUuid":"fs-dest-1","identity":"VERIFIED","anchor":"anchor-abc","deviceClass":"BASIC","sharedAccess":false,"members":[{"deviceName":"sdb","deviceMajorMinor":"8:16"}]}`
			}
			return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"space absent"}}`
		case "/api/v1/service/storage/chains/destroy":
			if strings.Contains(r.Body, `"confirm":false`) {
				return http.StatusPreconditionRequired, `{"error":{"code":"PRECONDITION_REQUIRED","message":"destroy clears the verified filesystem signatures and requires explicit confirmation","details":{"action":"destroy","confirm":"required"}}}`
			}
			if strings.Contains(r.Body, `"anchor":"anchor-stale"`) {
				return http.StatusConflict, `{"error":{"code":"RESOURCE_VERSION_CONFLICT","message":"the destroy target changed since the preview was approved; re-preview required"}}`
			}
			if strings.Contains(r.Body, `"anchor":"anchor-abc"`) && strings.Contains(r.Body, `"actor":"usr-admin123"`) {
				return http.StatusOK, `{"spaceUid":"spc-dest1","name":"vault","management":"External","deviceRef":"/dev/block/8:16","cleared":true,"clearedFsUuid":"fs-dest-1","deviceMajorMinor":"8:16","memberReceipts":[{"deviceRef":"/dev/block/8:16","cleared":true,"deviceMajorMinor":"8:16"}]}`
			}
			return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"space absent"}}`
		}
		return http.StatusInternalServerError, `{"error":{"code":"INTERNAL","message":"unreachable"}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	// USER 主体:销毁族是 admin 门,请求不出 Manager。
	recUser := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy-precheck", "{}", userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
	mu.Lock()
	reached := len(last) != 0
	mu.Unlock()
	if reached {
		t.Fatal("the forbidden request must not reach the chain channel")
	}

	// admin:预检 200,应答视图逐字透传;请求体携空间身份。
	recPre := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy-precheck", "{}", adminHeaders(), "")
	if recPre.Code != http.StatusOK || !strings.Contains(recPre.Body.String(), `"identity":"VERIFIED"`) ||
		!strings.Contains(recPre.Body.String(), `"deviceMajorMinor":"8:16"`) {
		t.Fatalf("destroy-precheck forward: status %d body %s", recPre.Code, recPre.Body.String())
	}
	mu.Lock()
	body := last["/api/v1/service/storage/chains/destroy-precheck"].Body
	mu.Unlock()
	if !strings.Contains(body, `"spaceUid":"spc-dest1"`) {
		t.Fatalf("precheck chain body must carry the space identity (body %q)", body)
	}

	// admin:预览 200,决策锚逐字透传。
	recPlan := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy-plan", "{}", adminHeaders(), "")
	if recPlan.Code != http.StatusOK || !strings.Contains(recPlan.Body.String(), `"anchor":"anchor-abc"`) ||
		!strings.Contains(recPlan.Body.String(), `"members":[{"deviceName":"sdb"`) {
		t.Fatalf("destroy-plan forward: status %d body %s", recPlan.Code, recPlan.Body.String())
	}

	// admin:执行链——确认门 428 与锚失配 409 的 typed 信封逐字重建;
	// 放行请求携锚+确认+actor,应答是台账重读行 + 收据(External 结算词
	// 零改写)。
	recNoConfirm := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy", `{"anchor":"anchor-abc"}`, adminHeaders(), "")
	requireManagerCode(t, recNoConfirm, http.StatusPreconditionRequired, errs.CodePreconditionRequired)
	recStale := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy", `{"anchor":"anchor-stale","confirm":true}`, adminHeaders(), "")
	requireManagerCode(t, recStale, http.StatusConflict, errs.CodeVersionConflict)
	recOK := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-dest1/destroy", `{"anchor":"anchor-abc","confirm":true}`, adminHeaders(), "")
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), `"management":"External"`) ||
		!strings.Contains(recOK.Body.String(), `"clearedFsUuid":"fs-dest-1"`) ||
		!strings.Contains(recOK.Body.String(), `"deviceRef":"/dev/block/8:16"`) {
		t.Fatalf("destroy forward: status %d body %s", recOK.Code, recOK.Body.String())
	}
	mu.Lock()
	execBody := last["/api/v1/service/storage/chains/destroy"].Body
	mu.Unlock()
	if !strings.Contains(execBody, `"actor":"usr-admin123"`) || !strings.Contains(execBody, `"anchor":"anchor-abc"`) ||
		!strings.Contains(execBody, `"confirm":true`) || !strings.Contains(execBody, `"spaceUid":"spc-dest1"`) {
		t.Fatalf("destroy chain body must carry the verified actor and the verbatim request (body %q)", execBody)
	}

	// 无双写:链转发之后 Manager 自持库的台账表恒零行(§1.1;台账落 Core)。
	ctx := context.Background()
	for _, table := range []string{"storage_spaces", "space_bindings", "storage_grants", "mount_records", "storage_zfs_pool_records"} {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}

// TestManagerRedundantChainForwardsToCore 钉冗余创建链转发契约(naslo-
// 0o2m 摘除 501 缺席后的转发形状,create/init 同族):admin 门通过后,
// create-redundant 携带令牌头、actor(会话主体)与产品请求逐字段转发
// Core 的 chains/create-redundant;应答视图逐字透传;对端 typed 信封
// (逐成员四拒腿闸)逐字重建;USER 主体在 admin 门即拒,请求不出
// Manager;链转发之后 Manager 自持库的台账表恒零行(§1.1,台账落 Core)。
func TestManagerRedundantChainForwardsToCore(t *testing.T) {
	var mu sync.Mutex
	var last stubRequest
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		if r.Method != http.MethodPost || r.Path != "/api/v1/service/storage/chains/create-redundant" {
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
		}
		mu.Lock()
		last = r
		mu.Unlock()
		if r.Token != stubCoreToken {
			t.Fatalf("chain call carries token %q, want the shared service token", r.Token)
		}
		if strings.Contains(r.Body, `"layout":"ZFS_MIRROR"`) && strings.Contains(r.Body, `"actor":"usr-admin123"`) {
			return http.StatusOK, `{"spaceUid":"spc-red1","name":"tank","management":"MANAGED","bindingUid":"bnd-red1","fsUuid":"12345678901234567890","mountUid":"zr-red1","mountState":"MOUNTED","mountPoint":"/srv/spaces/tank","fstabBackupPath":"","backend":"zfs","layout":"ZFS_MIRROR","backendIdentity":"12345678901234567890","deviceRef":"nsl-0123456789abcdef/data","members":["/dev/disk/by-id/ata-fake-8_16","/dev/disk/by-id/ata-fake-8_32"]}`
		}
		return http.StatusConflict, `{"error":{"code":"OBSERVATION_STALE","message":"storage: member 0 (8:16): the device world moved","details":{"reason":"GATE_OBSERVATION_INCOMPLETE"}}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	body := `{"name":"tank","layout":"ZFS_MIRROR","members":[
		{"deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16"},
		{"deviceMajorMinor":"8:32","deviceRef":"/dev/disk/by-id/ata-fake-8_32"}],
		"mountPoint":"/srv/spaces/tank"}`

	// USER 主体:创建链是 admin 门,请求不出 Manager。
	recUser := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-redundant", body, userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
	mu.Lock()
	reached := last.Body != ""
	mu.Unlock()
	if reached {
		t.Fatal("the forbidden request must not reach the chain channel")
	}

	// admin:200,应答视图逐字透传(zfs 腿的 MOUNTED 结算词与空 fstab 词
	// 形零改写);请求体携带 actor 与请求字段。
	recOK := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-redundant", body, adminHeaders(), "")
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), `"mountState":"MOUNTED"`) ||
		!strings.Contains(recOK.Body.String(), `"backendIdentity":"12345678901234567890"`) ||
		!strings.Contains(recOK.Body.String(), `"fstabBackupPath":""`) {
		t.Fatalf("create-redundant forward: status %d body %s", recOK.Code, recOK.Body.String())
	}
	mu.Lock()
	fwd := last.Body
	mu.Unlock()
	if !strings.Contains(fwd, `"actor":"usr-admin123"`) || !strings.Contains(fwd, `"layout":"ZFS_MIRROR"`) ||
		!strings.Contains(fwd, `"deviceRef":"/dev/disk/by-id/ata-fake-8_32"`) {
		t.Fatalf("chain body must carry the verified actor and the verbatim request (body %q)", fwd)
	}

	// admin:对端 typed 四拒腿拒绝逐字透传(OBSERVATION_STALE 的 reason
	// 词不经通道改写)。
	recGate := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-redundant",
		`{"name":"other","layout":"MDADM_RAID1","members":[{"deviceMajorMinor":"8:0","deviceRef":"/dev/disk/by-id/ata-fake-8_0"}],"mountPoint":"/srv/spaces/other","fsType":"ext4"}`,
		adminHeaders(), "")
	requireManagerCode(t, recGate, http.StatusConflict, errs.CodeObservationStale)

	// 无双写:链转发之后 Manager 自持库的台账表恒零行(§1.1;台账落 Core)。
	ctx := context.Background()
	for _, table := range []string{"storage_spaces", "space_bindings", "storage_grants", "mount_records", "storage_zfs_pool_records"} {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}

// TestManagerChainVerbsForwardToCore 钉链转发契约(naslo-ca0d):admin 门
// 通过后,创建/初始化链动词携带令牌头、actor(会话主体)与产品请求转发
// Core 的 chains 子树;应答视图逐字透传;对端 typed 信封逐字重建;通道
// 失联 = OPERATION_UNCERTAIN(链状态不明,绝不盲重发)。USER 主体在
// admin 门即拒,请求不出 Manager。
func TestManagerChainVerbsForwardToCore(t *testing.T) {
	var mu sync.Mutex
	var last stubRequest
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch {
		case r.Method == http.MethodPost && r.Path == "/api/v1/service/storage/chains/create-disk":
			mu.Lock()
			last = r
			mu.Unlock()
			if r.Token != stubCoreToken {
				t.Fatalf("chain call carries token %q, want the shared service token", r.Token)
			}
			if strings.Contains(r.Body, `"deviceMajorMinor":"8:16"`) && strings.Contains(r.Body, `"actor":"usr-admin123"`) {
				return http.StatusOK, `{"spaceUid":"spc-new1","name":"tank","management":"MANAGED","bindingUid":"bnd-new1","fsUuid":"fs-uuid-new","mountUid":"mnt-new1","mountState":"APPLIED","mountPoint":"/srv/spaces/tank","fstabBackupPath":"/var/backups/fstab"}`
			}
			return http.StatusConflict, `{"error":{"code":"OPERATION_IN_PROGRESS","message":"gate refuses"}}`
		case r.Method == http.MethodPost && r.Path == "/api/v1/service/storage/chains/disk-init":
			mu.Lock()
			last = r
			mu.Unlock()
			if strings.Contains(r.Body, `"deviceRef":"/dev/disk/by-id/ata-fake-8_16"`) {
				return http.StatusOK, `{"deviceMajorMinor":"8:16","table":"GPT","partition":{"nodePath":"/dev/sdb1","number":1,"label":"gpt","majorMinor":"8:17","sizeBytes":8000000000},"fsType":"ext4","fsUuid":"fs-init-1","stableDeviceRef":"/dev/disk/by-partlabel/naslo-abc","space":{"spaceUid":"spc-init1","name":"vault","mountPoint":"/srv/spaces/vault","mountState":"APPLIED"}}`
			}
			return http.StatusPreconditionRequired, `{"error":{"code":"PRECONDITION_REQUIRED","message":"confirm required"}}`
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	// USER 主体:创建链是 admin 门(nasd 同权威),请求不出 Manager。
	recUser := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}`,
		userHeaders(), "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
	mu.Lock()
	reached := last.Body != ""
	mu.Unlock()
	if reached {
		t.Fatal("the forbidden request must not reach the chain channel")
	}

	// admin:创建链 200,应答视图逐字透传;请求体携带 actor 与请求字段。
	recOK := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}`,
		adminHeaders(), "")
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), `"spaceUid":"spc-new1"`) ||
		!strings.Contains(recOK.Body.String(), `"mountState":"APPLIED"`) {
		t.Fatalf("create-disk forward: status %d body %s", recOK.Code, recOK.Body.String())
	}
	mu.Lock()
	body := last.Body
	last = stubRequest{}
	mu.Unlock()
	if !strings.Contains(body, `"actor":"usr-admin123"`) || !strings.Contains(body, `"deviceMajorMinor":"8:16"`) ||
		!strings.Contains(body, `"fsType":"ext4"`) {
		t.Fatalf("chain body must carry the verified actor and the verbatim request (body %q)", body)
	}

	// admin:对端 typed 409 逐字透传(闸拒绝语义不经通道改写)。
	recConflict := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"other","deviceMajorMinor":"8:0","mountPoint":"/srv/spaces/other","fsType":"xfs"}`,
		adminHeaders(), "")
	requireManagerCode(t, recConflict, http.StatusConflict, errs.Code("OPERATION_IN_PROGRESS"))

	// admin:初始化链转发(请求不带 deviceRef 时 Manager 词形腿先解析——
	// 测试宿主无 by-id 别名,词形腿 typed 拒绝且请求不出 Manager;带显式
	// 引用则逐字段透传)。
	recNoRef := doManager(t, h, http.MethodPost, "/api/v1/storage/disks/init",
		`{"deviceMajorMinor":"8:16","table":"GPT","fsType":"ext4","confirm":true}`,
		adminHeaders(), "")
	requireManagerCode(t, recNoRef, http.StatusConflict, errs.CodeDependencyBlocked)
	recInit := doManager(t, h, http.MethodPost, "/api/v1/storage/disks/init",
		`{"deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","table":"GPT","fsType":"ext4","registerSpace":true,"mountPoint":"/srv/spaces/vault","confirm":true}`,
		adminHeaders(), "")
	if recInit.Code != http.StatusOK || !strings.Contains(recInit.Body.String(), `"stableDeviceRef":"/dev/disk/by-partlabel/naslo-abc"`) {
		t.Fatalf("init forward: status %d body %s", recInit.Code, recInit.Body.String())
	}
	mu.Lock()
	body = last.Body
	mu.Unlock()
	if !strings.Contains(body, `"actor":"usr-admin123"`) || !strings.Contains(body, `"registerSpace":true`) ||
		!strings.Contains(body, `"confirm":true`) {
		t.Fatalf("init chain body must carry the actor and the verbatim request (body %q)", body)
	}

	// 无双写:链转发之后 Manager 自持库的台账表恒零行(§1.1;台账落 Core)。
	ctx := context.Background()
	for _, table := range []string{"storage_spaces", "space_bindings", "storage_grants", "mount_records"} {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}

// TestManagerTopologyCoordinatedRead 钉拓扑读的协调转发:GET 拓扑 → Core
// 协调子树的 topology 动词(令牌头),应答视图逐字透传;通道失联
// SERVER_BUSY(读动词)。
func TestManagerTopologyCoordinatedRead(t *testing.T) {
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		if r.Method == http.MethodGet && r.Path == "/api/v1/service/storage/topology" {
			if r.Token != stubCoreToken {
				t.Fatalf("topology call carries token %q, want the shared service token", r.Token)
			}
			return http.StatusOK, `{"spaces":[{"spaceUid":"spc-ledger1","relations":[{"otherSpaceUid":"spc-ext1","kind":"NESTED_UNDER"}]}],"aggregate":{"backendFsCount":1,"groups":[{"fsUuid":"fs-uuid-1","spaceUids":["spc-ledger1"],"bytesTotal":8000000000,"observed":true}],"totalBytes":8000000000,"unobservedFs":0,"unboundSpaces":1}}`
		}
		t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
		return 0, ""
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	rec := doManager(t, h, http.MethodGet, "/api/v1/storage/topology", "", adminHeaders(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"NESTED_UNDER"`) ||
		!strings.Contains(rec.Body.String(), `"totalBytes":8000000000`) {
		t.Fatalf("topology: status %d body %s", rec.Code, rec.Body.String())
	}
	// 拓扑是 session 门(与 nasd 同权威):USER 主体放行。
	recUser := doManager(t, h, http.MethodGet, "/api/v1/storage/topology", "", userHeaders(), "")
	if recUser.Code != http.StatusOK {
		t.Fatalf("topology user read: status %d body %s", recUser.Code, recUser.Body.String())
	}
}

// TestManagerChainChannelTriStates 钉链通道三态:Core 不可达(拨号层失败
// ——请求从未离开)= 建立连接前的拒绝按 UNCERTAIN 词上抛(链状态在 Core,
// Manager 无法证明未派发——保守词,消费方观察后再决定);typed 透传由
// TestManagerChainVerbsForwardToCore 覆盖。
func TestManagerChainChannelTriStates(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closed.Close() // 端口已释放:拨号必败
	asm := assembleManagerWithCore(t, closed.URL)
	h := asm.Handler
	rec := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"tank","deviceMajorMinor":"8:16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}`,
		adminHeaders(), "")
	requireManagerCode(t, rec, http.StatusServiceUnavailable, errs.CodeOperationUncertain)
}

// TestManagerStorageHostLegsMounted 钉宿主腿面(naslo-ca0d):观察腿携带
// 罐头观察源的宿主事实(扫描/退休/引用解析/嵌套挂载/挂载表);效应腿的
// helper 通道缺席时按拨号语义 typed DEPENDENCY_BLOCKED(零副作用,依赖
// 恢复后显式重发);mount/call 白名单外动作在通道层拒绝,一个都不到
// helper。腿在服务令牌门内:无令牌 401。
func TestManagerStorageHostLegsMounted(t *testing.T) {
	restore := swapUdevSettleForTest(func(ctx context.Context) error { return nil })
	defer restore()
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		t.Fatalf("host legs must not touch the core coordination channel: %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"absent"}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	// 无令牌:腿在门内。
	recNoToken := doManager(t, h, http.MethodGet, "/api/v1/service/storage-host/scan", "", nil, "")
	if recNoToken.Code != http.StatusUnauthorized {
		t.Fatalf("host leg without token → %d, want the gate's 401", recNoToken.Code)
	}

	// 扫描腿:罐头观察源投影应答 200,域 CommittedScan 词形在场。fresh 键
	// 是契约的判定半——Core 的 remoteScanPort 按它结算域门;键缺席时解码
	// 恒零值 false,破坏性链在真部署上恒 OBSERVATION_STALE(naslo-mht4 VM
	// 轮实证)。值不定钉(真机/罐头观察源的 COMPLETE 与否随环境),键在场
	// 即契约在。
	recScan := doManager(t, h, http.MethodGet, "/api/v1/service/storage-host/scan", "", adminHeaders(), "")
	if recScan.Code != http.StatusOK || !strings.Contains(recScan.Body.String(), `"scanId"`) ||
		!strings.Contains(recScan.Body.String(), `"8:16"`) ||
		!strings.Contains(recScan.Body.String(), `"fresh":`) {
		t.Fatalf("scan leg: status %d body %s", recScan.Code, recScan.Body.String())
	}

	// 退休腿:幂等标记 + 水位线应答。
	recInval := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/scan/invalidate", "", adminHeaders(), "")
	if recInval.Code != http.StatusOK || !strings.Contains(recInval.Body.String(), `"watermark"`) {
		t.Fatalf("invalidate leg: status %d body %s", recInval.Code, recInval.Body.String())
	}

	// 引用解析腿:悬空引用的结构化分类(NotExist)。
	recRef := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/resolve-ref",
		`{"ref":"/dev/disk/by-id/does-not-exist"}`, adminHeaders(), "")
	if recRef.Code != http.StatusOK || !strings.Contains(recRef.Body.String(), `"resolved":false`) ||
		!strings.Contains(recRef.Body.String(), `"notExist":true`) {
		t.Fatalf("resolve-ref leg: status %d body %s", recRef.Code, recRef.Body.String())
	}

	// 嵌套挂载腿与挂载表腿:宿主事实 200。
	recNested := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/nested-mounts",
		`{"under":"/srv/spaces/x"}`, adminHeaders(), "")
	if recNested.Code != http.StatusOK || !strings.Contains(recNested.Body.String(), `"nested"`) {
		t.Fatalf("nested-mounts leg: status %d body %s", recNested.Code, recNested.Body.String())
	}
	recTable := doManager(t, h, http.MethodGet, "/api/v1/service/storage-host/mount/table", "", adminHeaders(), "")
	if recTable.Code != http.StatusOK || !strings.Contains(recTable.Body.String(), `"table"`) {
		t.Fatalf("mount-table leg: status %d body %s", recTable.Code, recTable.Body.String())
	}

	// 效应腿:helper 通道缺席(测试宿主无 socket)= 拨号层失败,typed
	// DEPENDENCY_BLOCKED——请求未到 helper,零副作用。
	recFormat := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/effects/format",
		`{"deviceRef":"/dev/disk/by-id/x","fsType":"ext4","majorMinor":"8:16","sizeBytes":8000000000}`,
		adminHeaders(), "")
	requireStubCode(t, recFormat, http.StatusConflict, errs.CodeDependencyBlocked)

	// mount/call 腿:白名单外动作在通道层拒绝(typed DEPENDENCY_BLOCKED
	// 的 ACTION_UNKNOWN 词形),一个都不到 helper。
	recCall := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/mount/call",
		`{"action":"shell.exec","payload":{}}`, adminHeaders(), "")
	requireStubCode(t, recCall, http.StatusConflict, errs.CodeDependencyBlocked)
}

// TestManagerBaselineCoordinatesWithCore 钉协调写路径:基线确认携带令牌
// 头、对端路径与 CAS 体;stale 提交的对端 typed 409 逐字透传给客户端;
// 写后 Manager 自持库的台账表恒零行(无双写延续)。
func TestManagerBaselineCoordinatesWithCore(t *testing.T) {
	var mu sync.Mutex
	var last stubRequest
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		if r.Method != http.MethodPost || r.Path != "/api/v1/service/storage/spaces/spc-ledger1/baseline" {
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
		}
		if r.Token != stubCoreToken {
			t.Fatalf("coordination call carries token %q, want the shared service token", r.Token)
		}
		mu.Lock()
		last = r
		mu.Unlock()
		var body struct {
			ExpectedVersion int64  `json:"expectedVersion"`
			ActorUID        string `json:"actorUid"`
		}
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			t.Fatalf("decode coordination body %q: %v", r.Body, err)
		}
		if body.ExpectedVersion == 3 && body.ActorUID == "usr-admin123" {
			return http.StatusOK, `{"uid":"spc-ledger1"}`
		}
		return http.StatusConflict, `{"error":{"code":"RESOURCE_VERSION_CONFLICT","message":"storage: entity moved","details":{"entityVersion":"4"}}}`
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	// USER 主体:基线确认是 admin 门(nasd 同权威),请求不出 Manager。
	// CAS 词是既有 api 面的 If-Match 头(调用方读到的 entityVersion)。
	userCAS := userHeaders()
	userCAS["If-Match"] = "3"
	recUser := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/baseline", "", userCAS, "")
	requireManagerCode(t, recUser, http.StatusForbidden, errs.CodePermissionDenied)
	mu.Lock()
	reached := last.Body != ""
	mu.Unlock()
	if reached {
		t.Fatal("the forbidden request must not reach the coordination channel")
	}

	// admin + CAS 命中:200,对端收到 actor(会话主体)与 expectedVersion。
	adminCAS := adminHeaders()
	adminCAS["If-Match"] = "3"
	recOK := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/baseline", "", adminCAS, "")
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), "spc-ledger1") {
		t.Fatalf("baseline confirm: status %d body %s", recOK.Code, recOK.Body.String())
	}
	mu.Lock()
	sawActor := strings.Contains(last.Body, `"actorUid":"usr-admin123"`)
	sawVersion := strings.Contains(last.Body, `"expectedVersion":3`)
	mu.Unlock()
	if !sawActor || !sawVersion {
		t.Fatalf("the coordination body must carry the verified actor and the CAS anchor (body %q)", last.Body)
	}

	// admin + CAS 落空:对端 typed 409 逐字透传(REPLAN 语义不经通道改写)。
	staleCAS := adminHeaders()
	staleCAS["If-Match"] = "9"
	recStale := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/baseline", "", staleCAS, "")
	requireStubCode(t, recStale, http.StatusConflict, errs.CodeVersionConflict)

	// 无双写:台账管理写后,Manager 自持库的 space/bindings/grants 行恒
	// 零行(§1.1;assertTableEmpty 与 wiring_test.go 的无双写证明同源)。
	ctx := context.Background()
	for _, table := range []string{"storage_spaces", "space_bindings", "storage_grants", "shared_folders"} {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}

// TestManagerSpaceDetailAndReleaseCoordination 钉详情读与停止管理:详情
// 的对端 404 typed 透传;停止管理走对端 release 动词(CAS 体)且零宿主
// 效应、零本地台账行。
func TestManagerSpaceDetailAndReleaseCoordination(t *testing.T) {
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		switch {
		case r.Method == http.MethodGet && r.Path == "/api/v1/service/storage/spaces/spc-ledger1":
			return http.StatusOK, `{"uid":"spc-ledger1","name":"tank","management":"MANAGED","availability":"AVAILABLE","confirmedRevision":2,"observedRevision":2,"entityVersion":3,"drift":false,"createdAt":"2026-10-23T00:00:00Z","updatedAt":"2026-10-23T00:00:00Z","binding":{"uid":"bnd-ledger1","spaceUid":"spc-ledger1","provider":"fslocal","fsUuid":"fs-uuid-1","path":"/mnt/tank","createdAt":"2026-10-23T00:00:00Z"}}`
		case r.Method == http.MethodGet && strings.HasPrefix(r.Path, "/api/v1/service/storage/spaces/spc-unknown"):
			return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"storage space not found"}}`
		case r.Method == http.MethodPost && r.Path == "/api/v1/service/storage/spaces/spc-ledger1/release":
			var body struct {
				ExpectedVersion int64 `json:"expectedVersion"`
			}
			if err := json.Unmarshal([]byte(r.Body), &body); err != nil || body.ExpectedVersion != 3 {
				t.Fatalf("release body %q: %v", r.Body, err)
			}
			return http.StatusOK, `{"uid":"spc-ledger1"}`
		default:
			t.Fatalf("unexpected coordination call %s %s", r.Method, r.Path)
			return 0, ""
		}
	})
	defer core.Close()
	asm := assembleManagerWithCore(t, core.URL)
	h := asm.Handler

	recDetail := doManager(t, h, http.MethodGet, "/api/v1/storage/spaces/spc-ledger1", "", adminHeaders(), "")
	if recDetail.Code != http.StatusOK || !strings.Contains(recDetail.Body.String(), "fs-uuid-1") {
		t.Fatalf("detail: status %d body %s", recDetail.Code, recDetail.Body.String())
	}
	recMissing := doManager(t, h, http.MethodGet, "/api/v1/storage/spaces/spc-unknown", "", adminHeaders(), "")
	requireStubCode(t, recMissing, http.StatusNotFound, errs.CodeNotFound)

	releaseCAS := adminHeaders()
	releaseCAS["If-Match"] = "3"
	recRelease := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/release", "", releaseCAS, "")
	if recRelease.Code != http.StatusOK {
		t.Fatalf("release: status %d body %s", recRelease.Code, recRelease.Body.String())
	}
	for _, table := range []string{"storage_spaces", "space_bindings"} {
		assertTableEmpty(t, context.Background(), asm.db, table)
	}
}

// TestManagerLedgerChannelTriStates 钉传输三态:Core 不可达时读动词
// SERVER_BUSY(RETRY_READ,「稍后再试」);写动词失联 OPERATION_UNCERTAIN
// (效应可能已落地,不盲重试)。CoreURL 指向已关闭的对端。
func TestManagerLedgerChannelTriStates(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closed.Close() // 端口已释放:拨号必败
	asm := assembleManagerWithCore(t, closed.URL)
	h := asm.Handler

	recRead := doManager(t, h, http.MethodGet, "/api/v1/storage/spaces", "", adminHeaders(), "")
	requireManagerCode(t, recRead, http.StatusServiceUnavailable, errs.CodeServerBusy)

	triCAS := adminHeaders()
	triCAS["If-Match"] = "3"
	recWrite := doManager(t, h, http.MethodPost, "/api/v1/storage/spaces/spc-ledger1/baseline", "", triCAS, "")
	requireManagerCode(t, recWrite, http.StatusServiceUnavailable, errs.CodeOperationUncertain)
}
