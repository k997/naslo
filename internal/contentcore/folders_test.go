package contentcore

// folders_test.go — 共享目录事实面的验收测试(naslo-cztn Phase 2,验收
// 4):创建 folder → 索引策略可启用(content search policy API)→ 删除阻
// 塞语义(索引策略在用 → DEPENDENCY_BLOCKED;停用后放行)。补 Phase 1
// 缺口:Core-only 部署此前无法创建 folder 行,搜索策略面是死面。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// doCoreDeleteWithIfMatch 发携带 If-Match 的 DELETE(folder 删除的乐观
// 并发门;CSRF 回显与 doCore 同款)。
func doCoreDeleteWithIfMatch(t *testing.T, h http.Handler, path, ifMatch string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for _, c := range cookies {
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	req.Header.Set("If-Match", ifMatch)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestRootFoldersLifecycle 走 Phase 2 的验收链路(全 HTTP 级断言)。
func TestRootFoldersLifecycle(t *testing.T) {
	asm, dir := assembleCore(t)
	h := asm.Handler
	cookies := coreWizard(t, asm)

	// 目录资源在场(folder 的宿主空间)。
	rootDir := filepath.Join(dir, "docs-root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootUID := registerRoot(t, h, cookies, "docs", rootDir)

	// (1) 创建 folder:name + 相对路径;应答是写后读回的行(shf-*)。
	recCreate := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/folders",
		`{"name":"Documents","path":"documents"}`, cookies)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create folder: status %d body %s", recCreate.Code, recCreate.Body.String())
	}
	var folder api.FolderView
	if err := json.Unmarshal(recCreate.Body.Bytes(), &folder); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(folder.UID, "shf-") || folder.Path != "documents" ||
		folder.EntityVersion != 1 || folder.RootUID != rootUID || folder.Name != "Documents" {
		t.Fatalf("folder view: %+v", folder)
	}

	// (2) 列表读回(写后必观察)。
	recList := doCore(t, h, http.MethodGet, "/api/v1/roots/"+rootUID+"/folders", "", cookies)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), folder.UID) {
		t.Fatalf("list folders: status %d body %s", recList.Code, recList.Body.String())
	}

	// (3) 索引策略可启用(content search policy API;补齐的死面)。
	recPolicy := doCore(t, h, http.MethodPut, "/api/v1/search/policies/"+folder.UID,
		fmt.Sprintf(`{"spaceUid":%q,"anchorRel":"documents"}`, rootUID), cookies)
	if recPolicy.Code != http.StatusOK {
		t.Fatalf("enable index policy: status %d body %s", recPolicy.Code, recPolicy.Body.String())
	}

	// (4) 删除阻塞语义:索引策略在用 → typed DEPENDENCY_BLOCKED。
	recDelBlocked := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	requireCoreCode(t, recDelBlocked, http.StatusConflict, errs.CodeDependencyBlocked)

	// (5) If-Match 缺席 → 428(乐观并发门是传输面的形状门)。
	recNoIfMatch := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "", cookies)
	requireCoreCode(t, recNoIfMatch, http.StatusPreconditionRequired, errs.CodePreconditionRequired)

	// (6) 停用索引策略 → 删除放行(204)。
	recDisable := doCore(t, h, http.MethodDelete, "/api/v1/search/policies/"+folder.UID, "", cookies)
	if recDisable.Code != http.StatusOK {
		t.Fatalf("disable index policy: status %d body %s", recDisable.Code, recDisable.Body.String())
	}
	recDel := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("delete folder after policy disabled: status %d body %s", recDel.Code, recDel.Body.String())
	}

	// (7) 墓碑语义:同路径可由新名字复用(域裁决:路径释放,名字保留)。
	recRecreate := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/folders",
		`{"name":"Documents2","path":"documents"}`, cookies)
	if recRecreate.Code != http.StatusCreated {
		t.Fatalf("recreate on the freed path: status %d body %s", recRecreate.Code, recRecreate.Body.String())
	}

	// (8) 归属事实:folder 不属于该 root → typed NOT_FOUND(删除动词不
	// 在别人的资源上落笔)。
	other := filepath.Join(dir, "other-root")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	otherUID := registerRoot(t, h, cookies, "other", other)
	var recreated api.FolderView
	if err := json.Unmarshal(recRecreate.Body.Bytes(), &recreated); err != nil {
		t.Fatal(err)
	}
	recWrongRoot := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+otherUID+"/folders/"+recreated.UID, "1", cookies)
	requireCoreCode(t, recWrongRoot, http.StatusNotFound, errs.CodeNotFound)

	// (9) 未知 root → typed NOT_FOUND(空间存在性事实,不是空列表)。
	recMissingRoot := doCore(t, h, http.MethodGet, "/api/v1/roots/spc-nonexistent/folders", "", cookies)
	requireCoreCode(t, recMissingRoot, http.StatusNotFound, errs.CodeNotFound)
}

// ── 跨库守卫腿(naslo-nqzj):删除预检核对 Manager share_bindings 台账 ──

// fakeManagerLedger 是 Manager bindings 读面的替身(GET
// /api/v1/sharing/folders/{uid}/bindings,服务令牌门内的 session 面):钉
// 通道契约的两端事实——服务令牌 + actor 身份头缺失/错词 401(身份契约是
// managerproxy.go 与 managercore serviceTokenGate 的同词钉,替身按同词复
// 核);台账行由测试驱动(mode 驱动信封破坏腿)。
type fakeManagerLedger struct {
	t     *testing.T
	token string

	mu       sync.Mutex
	rows     []map[string]string // uid/protocol/shareName/status
	garbage  bool                // true = 应答非钉定信封(通道失效腿)
	lastHdr  http.Header
	lastPath string
}

func (f *fakeManagerLedger) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/sharing/folders/{uid}/bindings", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.lastHdr = r.Header.Clone()
		f.lastPath = r.URL.Path
		rows := append([]map[string]string(nil), f.rows...)
		garbage := f.garbage
		f.mu.Unlock()
		if r.Header.Get(ManagerServiceTokenHeader) != f.token {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake manager: a valid service token is required"}}`))
			return
		}
		if strings.TrimSpace(r.Header.Get(ManagerActorUIDHeader)) == "" ||
			r.Header.Get(ManagerActorRoleHeader) != "ADMIN" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake manager: the actor identity header is missing or malformed"}}`))
			return
		}
		if garbage {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`not-the-pinned-envelope`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"bindings":` + mustJSONTest(rows) + `}`))
	})
	return mux
}

func (f *fakeManagerLedger) setRows(rows ...map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = rows
	f.garbage = false
}

func (f *fakeManagerLedger) setGarbage() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.garbage = true
}

func (f *fakeManagerLedger) seenRequest() (http.Header, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastHdr, f.lastPath
}

func mustJSONTest(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// TestRootFolderDeleteGuardsManagerLedger(naslo-nqzj 钉测):split 部署的
// 删除路径在落墓碑前核对 Manager 台账——
//  1. 台账行在场(Enabled)→ typed DEPENDENCY_BLOCKED 点名行,墓碑未落
//     (folder 仍在列表、entityVersion 不变);
//  2. Disabled 行同拒(停用不是移除——域守卫同词);
//  3. 应答非钉定信封 → typed 拒绝(通道失效不是「无引用」,纪律 5);
//  4. 台账空 → 204,且请求携带身份契约(服务令牌 + actor UID + ADMIN);
//  5. Manager 不可达 → typed SERVER_BUSY,folder 原样在场(fail-closed,
//     可等 Manager 回来重试)。
func TestRootFolderDeleteGuardsManagerLedger(t *testing.T) {
	fake := &fakeManagerLedger{t: t, token: "shared-manager-token"}
	backend := httptest.NewServer(fake.handler())
	asm := assembleCoreWithManager(t, backend.URL)
	cookies := coreWizard(t, asm)
	h := asm.Handler

	rootDir := filepath.Join(t.TempDir(), "guard-root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootUID := registerRoot(t, h, cookies, "guard", rootDir)
	recCreate := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/folders",
		`{"name":"Guarded","path":"guarded"}`, cookies)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create folder: status %d body %s", recCreate.Code, recCreate.Body.String())
	}
	var folder api.FolderView
	if err := json.Unmarshal(recCreate.Body.Bytes(), &folder); err != nil {
		t.Fatal(err)
	}

	// (1) Enabled 台账行 → DEPENDENCY_BLOCKED 点名行(行 UID/协议/状态进
	// blockers 明细),墓碑未落。
	fake.setRows(map[string]string{
		"uid": "shb-manager000000000001", "protocol": "NFS",
		"shareName": "media-nfs", "status": "Enabled",
	})
	recBlocked := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	requireCoreCode(t, recBlocked, http.StatusConflict, errs.CodeDependencyBlocked)
	if !strings.Contains(recBlocked.Body.String(), "shb-manager000000000001") ||
		!strings.Contains(recBlocked.Body.String(), "manager share_bindings") ||
		!strings.Contains(recBlocked.Body.String(), "Enabled") {
		t.Fatalf("blocked delete must name the ledger row, got: %s", recBlocked.Body.String())
	}
	recStillThere := doCore(t, h, http.MethodGet, "/api/v1/roots/"+rootUID+"/folders", "", cookies)
	if recStillThere.Code != http.StatusOK || !strings.Contains(recStillThere.Body.String(), `"entityVersion":1`) {
		t.Fatalf("folder must stay intact (no tombstone) after the refused delete: status %d body %s", recStillThere.Code, recStillThere.Body.String())
	}

	// (2) Disabled 行同拒:停用不是移除,引用行仍在。
	fake.setRows(map[string]string{
		"uid": "shb-manager000000000001", "protocol": "NFS",
		"shareName": "media-nfs", "status": "Disabled",
	})
	recDisabled := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	requireCoreCode(t, recDisabled, http.StatusConflict, errs.CodeDependencyBlocked)

	// (3) 应答非钉定信封 → typed 拒绝(不折成「无引用」),墓碑仍未落。
	fake.setGarbage()
	recGarbage := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	if recGarbage.Code < 400 {
		t.Fatalf("unpinned ledger reply must refuse the delete, got status %d body %s", recGarbage.Code, recGarbage.Body.String())
	}
	recIntact := doCore(t, h, http.MethodGet, "/api/v1/roots/"+rootUID+"/folders", "", cookies)
	if recIntact.Code != http.StatusOK || !strings.Contains(recIntact.Body.String(), folder.UID) {
		t.Fatalf("folder must stay intact after the unreadable-ledger refusal: status %d body %s", recIntact.Code, recIntact.Body.String())
	}

	// (4) 台账空 → 删除放行(204);契约头逐词复核(服务令牌值 + actor
	// UID = 删除会话主体 + ADMIN 角色)与查询路径逐段钉死。
	fake.setRows()
	recDel := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder.UID, "1", cookies)
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("delete with an empty manager ledger: status %d body %s, want 204", recDel.Code, recDel.Body.String())
	}
	hdr, path := fake.seenRequest()
	if hdr.Get(ManagerServiceTokenHeader) != "shared-manager-token" ||
		strings.TrimSpace(hdr.Get(ManagerActorUIDHeader)) == "" ||
		hdr.Get(ManagerActorRoleHeader) != "ADMIN" {
		t.Fatalf("ledger query headers = %v, want the pinned identity contract (service token, actor uid, ADMIN role)", hdr)
	}
	wantPath := "/api/v1/sharing/folders/" + folder.UID + "/bindings"
	if path != wantPath {
		t.Fatalf("ledger query path = %s, want %s", path, wantPath)
	}

	// (5) Manager 不可达 → typed SERVER_BUSY(folder 原样在场:拒绝先于
	// 一切效应,等 Manager 回来可重试)。
	recCreate2 := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/folders",
		`{"name":"Guarded2","path":"guarded2"}`, cookies)
	if recCreate2.Code != http.StatusCreated {
		t.Fatalf("create second folder: status %d body %s", recCreate2.Code, recCreate2.Body.String())
	}
	var folder2 api.FolderView
	if err := json.Unmarshal(recCreate2.Body.Bytes(), &folder2); err != nil {
		t.Fatal(err)
	}
	backend.Close()
	recDown := doCoreDeleteWithIfMatch(t, h,
		"/api/v1/roots/"+rootUID+"/folders/"+folder2.UID, "1", cookies)
	requireCoreCode(t, recDown, errs.CodeServerBusy.HTTPStatus(), errs.CodeServerBusy)
	recAlive := doCore(t, h, http.MethodGet, "/api/v1/roots/"+rootUID+"/folders", "", cookies)
	if recAlive.Code != http.StatusOK || !strings.Contains(recAlive.Body.String(), folder2.UID) {
		t.Fatalf("folder must stay intact while the manager is down: status %d body %s", recAlive.Code, recAlive.Body.String())
	}
}
