package managercore

// sharingwiring_test.go — sharing 协议面(folder 事实协调)的钉测(naslo-
// lxg8):Manager 侧的完整竖切——Core folder 事实通道(契约钉:信封形状
// /令牌头/typed 错误透传)、NFS binding 台账(Manager 库)+ 渲染/装载/
// 观察链(真二进制,非 root 宿主姿势照 providers/nfs vertical_test.go 与
// cmd/nasd/nfswiring_test.go 显式 skip 先例)、六协议缺席腿的 typed 拒绝
// (裁决钉)、folder 写动词的 Core 归属拒绝、悬挂台账行的 fail-closed
// 渲染拒绝与解决路径、无双写断言(台账只落 Manager 库)。
//
// Build 挂载已随本票收尾轮落地(wiring.go:「NewCoreClient 复用 +
// assembleSharing + 挂路由」,Core 侧服务门由 naslo-8rsl 提供)——挂载
// 形态的装配级钉测在 sharingmount_test.go(路由在场/缺席协议 UNSUPPORTED/
// Core 不可达 SERVER_BUSY/台账归属);本文件的钉测保持经 assembleSharing
// 直驱装配面的竖切形状。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/nfs"
	"naslo/internal/sqlite"
)

// ── fake Core:通道契约的另一端(信封形状逐字钉 internal/api 的形状)──

// fakeCorePlane 是 Core folder 事实面的替身:roots + folders 信封、服务
// 令牌门(头词与取值是通道契约的一半)、typed 404/401 信封。测试经
// dropFolder 模拟 Core 侧 folder 删除(悬挂台账行的成因)。
//
// 同构锚定(naslo-qm26 教训钉,防止再犯):本替身的路由表按真实 Core 的
// service sharing 事实投影子树(contentcore/servicefolders.go)同构构造
// ——路径词经 coreSharingFactsSubtree 与客户端共用同一常量(fake↔客户端
// 漂移在构造上不可能),真实 Core 形状另由 contentcore 的 wire 钉测
// (TestServiceFoldersFaceWirePins)钉死。第一版替身(naslo-lxg8)在
// /api/v1/roots 上自建了令牌门,与真实 Core 的会话门路由表不同构,掩盖
// 了真实接收腿缺席(naslo-qm26)——替身必须与真实对端同构,不允许自建
// 契约。
type fakeCorePlane struct {
	mu      sync.Mutex
	token   string
	roots   []CoreRoot
	folders map[string][]CoreFolder
	// spaces 是 space 台账单行读面的替身事实(naslo-afde3:apps 数据映射
	// 引用存在性经协调通道校验;uid → 详情视图,缺席键 = typed NOT_FOUND,
	// 与真实 Core 的 storageledger.go getSpace 同词)。
	spaces map[string]api.StorageSpaceDetailView
	// accessRows 是授权行派生读面的替身事实(naslo-7i4z:spaceUID → 行;
	// 缺席键 = 空行集——Core 派生面对未知空间如实回空集)。folder 查询
	// (naslo-0fohz &folder= 参数)按 folderAccessRows 取行,缺席键落回
	// 同 space 的行集(替身持单 folder 语义:无逐 folder 分化事实时,
	// folder 视图 = 空间视图;真实 Core 的逐 folder 求值由 contentcore
	// 投影钉测与本文件的逐 folder 隔离钉测覆盖)。
	accessRows map[string][]CoreProtocolAccessRow
	// folderAccessRows 是逐 folder 隔离钉测的注入点(folderUID → 行;
	// 在场即优先于 space 键——两 folder 同空间不同授权的替身事实)。
	folderAccessRows map[string][]CoreProtocolAccessRow
	// protocolCredentialRecords 是记账端点的替身事实(naslo-rfi4y:
	// RecordProtocolCredential 收到的每次记账按序留痕)。
	protocolCredentialRecords []protocolCredentialRecord
	// credentialRecordStatus 是记账腿的应答注入(0 = 成功 200 recorded:
	// true;-1 = 成功 200 recorded:false——Core 的决定性「无事可记」;
	// 其余 = 以该状态码回 typed 信封,记账腿失败)。
	credentialRecordStatus int
	// pathAuthorityTokens 是签名路径授权签发面的替身事实(naslo-hdexl:
	// GetPathAuthority 回放的 token 集,原样透传给 helper payload)。
	pathAuthorityTokens []string
}

// setPathAuthorityTokens 注入签发面的替身 token 集(Manager 只透传不解析)。
func (f *fakeCorePlane) setPathAuthorityTokens(tokens []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pathAuthorityTokens = tokens
}

// protocolCredentialRecord 是记账端点收到的一次调用留痕(协议词 + 账号名;
// 请求体只有这两个事实,无凭据材料)。
type protocolCredentialRecord struct {
	Protocol string
	Name     string
}

func (f *fakeCorePlane) handler() http.Handler {
	mux := http.NewServeMux()
	gate := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get(serviceTokenHeader) != f.token {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"fake core: the service token is required"}}`))
			return false
		}
		return true
	}
	// 路由表 = 真实 Core 的 service sharing 事实投影子树(同构锚,见文件
	// 头裁决):roots 列表 + 逐资源 folders 列表 + 单 folder 读取,信封
	// 形状逐字钉 contentcore/servicefolders.go 的 writeLedgerJSON 词形。
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/roots", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"roots":` + mustJSON(f.roots) + `}`))
	})
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/roots/{uid}/folders", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		folders, ok := f.folders[r.PathValue("uid")]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake core: no such root"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"folders":` + mustJSON(folders) + `}`))
	})
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/folders/{uid}", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		uid := r.PathValue("uid")
		for _, folders := range f.folders {
			for _, c := range folders {
				if c.UID == uid {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"folder":` + mustJSON(c) + `}`))
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake core: no such folder in the active fact channel"}}`))
	})
	// 协议授权行派生读面(naslo-7i4z;servicecredentials.go 的替身对端):
	// 协议词门 + 行集投影,信封形状逐字钉。naslo-ipkw7.2 起 SFTP 词形与
	// SMB 同一读面;naslo-ha7bc 起 WEBDAV 词形同门(真 Core 的同词门由
	// contentcore 钉测独立钉死),替身按同一词表放行。
	mux.HandleFunc("GET /api/v1/service/sharing/protocol-access", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		protocol := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("protocol")))
		if protocol != "SMB" && protocol != "SFTP" && protocol != "WEBDAV" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: protocol has no wired render leg"}}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		space := r.URL.Query().Get("space")
		folderUID := r.URL.Query().Get("folder")
		var rows []CoreProtocolAccessRow
		if folderUID != "" {
			rows = f.folderAccessRows[folderUID]
			if rows == nil {
				rows = f.accessRows[space]
			}
		} else {
			rows = f.accessRows[space]
		}
		if rows == nil {
			rows = []CoreProtocolAccessRow{}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rows":` + mustJSON(rows) + `}`))
	})
	// space 台账单行读面(naslo-afde3;contentcore/storageledger.go getSpace
	// 的替身对端):信封形状逐字钉真 Core 词形——详情视图是顶层 JSON 文档
	// (无包裹键),缺席 typed NOT_FOUND。
	mux.HandleFunc("GET /api/v1/service/storage/spaces/{uid}", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		detail, ok := f.spaces[r.PathValue("uid")]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"fake core: no such space in the ledger"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(mustJSON(detail)))
	})
	// 签名路径授权签发面(naslo-hdexl;contentcore/servicepathauthority.go
	// 的替身对端):scope 词门 + token 集投影,信封形状逐字钉。Manager 是
	// 被约束方,替身按词表放行并回放预置 token(默认空集=零 folder 事实;
	// 需要非空授权的用例经 setPathAuthorityTokens 注入)。
	mux.HandleFunc("GET "+coreSharingFactsSubtree+"/path-authority", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		scope := r.URL.Query().Get("scope")
		if scope != "nfs.export" && scope != "smb.share" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: scope has no closed-vocabulary member"}}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tokens":` + mustJSON(f.pathAuthorityTokens) + `,"issuedAt":"2026-11-20T12:00:00.000000000Z"}`))
	})
	// 协议凭据供给事实记账(naslo-rfi4y;contentcore
	// serviceprotocolcredential.go 的替身对端):服务令牌门 + 请求体留痕 +
	// 故障注入(非 200 回 typed 信封,与真 Core 的词形同构)。
	mux.HandleFunc("POST /api/v1/service/sharing/protocol-credential", func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			return
		}
		var req struct {
			Protocol string `json:"protocol"`
			Name     string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: the recording body is not the pinned shape"}}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.protocolCredentialRecords = append(f.protocolCredentialRecords, protocolCredentialRecord{Protocol: req.Protocol, Name: req.Name})
		w.Header().Set("Content-Type", "application/json")
		switch {
		case f.credentialRecordStatus == 0:
			_, _ = w.Write([]byte(`{"recorded":true}`))
		case f.credentialRecordStatus == -1:
			_, _ = w.Write([]byte(`{"recorded":false}`))
		default:
			w.WriteHeader(f.credentialRecordStatus)
			_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL","message":"fake core: the recording leg failed"}}`))
		}
	})
	return mux
}

func (f *fakeCorePlane) dropFolder(folderUID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for uid, folders := range f.folders {
		var kept []CoreFolder
		for _, c := range folders {
			if c.UID != folderUID {
				kept = append(kept, c)
			}
		}
		f.folders[uid] = kept
	}
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// ── 装配:真实 Manager 库 + fake Core 通道 + 完整门链 ────────────────

const (
	testRootUID   = "spc-manager000000000001"
	testFolderUID = "shf-manager000000000001"
)

// assembleSharingForTest 构造 sharing 面竖切:真实自持库(完整迁移链)、
// fake Core 通道、临时片段路径,HTTP 侧经服务令牌门全链驱动。
func assembleSharingForTest(t *testing.T) (*sharingWiring, http.Handler, *fakeCorePlane) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	core := &fakeCorePlane{token: testServiceToken, folders: map[string][]CoreFolder{}}
	core.accessRows = map[string][]CoreProtocolAccessRow{}
	dataRoot := t.TempDir()
	shareDir := filepath.Join(dataRoot, "media")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	core.roots = []CoreRoot{{
		UID: testRootUID, Name: "vault", Path: dataRoot,
		Provider: "fslocal", Status: "Managed", Availability: "Available",
	}}
	core.folders[testRootUID] = []CoreFolder{{
		UID: testFolderUID, RootUID: testRootUID, Name: "media", Path: "media",
		ReadOnly: false, EntityVersion: 1,
	}}
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	coreClient, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	smbCaller, smbRoot := newScriptedSMBCallerForTest(t)
	w, err := assembleSharing(context.Background(), db, coreClient, dir, &SharingConfig{
		NFS: &NFSConfig{
			FragmentPath: filepath.Join(t.TempDir(), "naslo.exports"),
			Address:      "127.0.0.1",
		},
		SMB:      &SMBConfig{Address: "127.0.0.1", Port: 1445, Root: smbRoot},
		NFSSeams: localNFSSeams(),
	}, smbCaller)
	if err != nil {
		t.Fatalf("assembleSharing: %v", err)
	}
	resolver := &actorSessionResolver{token: []byte(testServiceToken)}
	h, err := managerSharingHandler(w, resolver, managerPrincipalAdmin("sharing"))
	if err != nil {
		t.Fatalf("managerSharingHandler: %v", err)
	}
	// SMB 账号服务面(naslo-7i4z:PROTOCOL 供给腿的 Manager 执行端)与
	// sharing 面同门挂载——account 动词走它自己的 mux(更长前缀)。
	accountsSvc, err := assembleSMBAccountsFace(w.db, w, resolver)
	if err != nil {
		t.Fatalf("assembleSMBAccountsFace: %v", err)
	}
	inner := http.NewServeMux()
	inner.Handle("/api/v1/sharing", h)
	inner.Handle("/api/v1/sharing/", h)
	inner.Handle("/api/v1/sharing/smb", accountsSvc.Handler())
	inner.Handle("/api/v1/sharing/smb/", accountsSvc.Handler())
	gated := &serviceTokenGate{token: testServiceToken, resolver: resolver, next: inner}
	return w, gated, core
}

// requireNFSClasses 是竖切的宿主门槛(nasd nfswiring_test.go 同款)。
func requireNFSClasses(t *testing.T, classes ...string) {
	t.Helper()
	for _, c := range classes {
		if _, ok := executil.Lookup(c); !ok {
			t.Skipf("nfs command class %q is not registered on this host: the vertical chain needs real tooling", c)
		}
	}
}

const nfsVerticalBindingConfig = `{"clients":[{"pattern":"192.168.77.0/24"}]}`

// shareBindingCreateNFS 是竖切挂接体(小写协议 token:归一在形状门)。
func shareBindingCreateNFS() api.SharingBindingCreate {
	return api.SharingBindingCreate{
		Protocol:        "nfs",
		ShareName:       "media-nfs",
		AccessSemantics: "NATIVE",
		Config:          json.RawMessage(nfsVerticalBindingConfig),
	}
}

// createVerticalBinding 经面创建一条可派生的 NFS binding(非 root 宿主上
// 渲染链的装载腿确证失败,返回的 err 是如实上抛的协议腿回执)。
func createVerticalBinding(t *testing.T, ctx context.Context, w *sharingWiring) (api.SharingBindingView, error) {
	t.Helper()
	m := managerSharingSurface{s: w, legs: []managerProtocolLeg{nfsBindingLeg{s: w}, smbBindingLeg{s: w}}}
	b, _, err := m.CreateBinding(ctx, testFolderUID, shareBindingCreateNFS())
	return b, err
}

// ── 通道契约钉 ───────────────────────────────────────────────────────

// TestManagerCoreFolderChannelPinsContract:folder 事实通道的两端契约——
// 信封形状({"roots":…}/{"folders":…}/{"folder":…})、服务令牌头、typed
// 错误透传(401/404 的信封 code 逐字透传,不猜不吞)。
func TestManagerCoreFolderChannelPinsContract(t *testing.T) {
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()

	roots, err := w.core.ListRoots(ctx)
	if err != nil {
		t.Fatalf("ListRoots: %v", err)
	}
	if len(roots) != 1 || roots[0].UID != testRootUID || roots[0].Path == "" {
		t.Fatalf("roots = %+v, want the seeded directory resource with its host path", roots)
	}
	folders, err := w.core.ListRootFolders(ctx, testRootUID)
	if err != nil {
		t.Fatalf("ListRootFolders: %v", err)
	}
	if len(folders) != 1 || folders[0].UID != testFolderUID ||
		folders[0].RootUID != testRootUID || folders[0].Path != "media" || folders[0].EntityVersion != 1 {
		t.Fatalf("folders = %+v, want the seeded folder fact", folders)
	}
	// 单 folder 读取(挂接动词的存在性核验腿;naslo-qm26 起的第三条读路)。
	folder, err := w.core.GetFolder(ctx, testFolderUID)
	if err != nil {
		t.Fatalf("GetFolder: %v", err)
	}
	if folder.UID != testFolderUID || folder.RootUID != testRootUID {
		t.Fatalf("folder = %+v, want the seeded single folder fact", folder)
	}

	// 同构锚定钉(教训钉):fake 对端的路由表必须逐条覆盖通道消费的全部
	// 真实 Core 路径——错令牌对每条路径各答一次 401,任何一条缺席(路由
	// 漂移/漏建)即红。真实 Core 形状的另一半钉在 contentcore 的
	// TestServiceFoldersFaceWirePins,两侧夹住同一契约词。
	srv := httptest.NewServer(core.handler())
	defer srv.Close()
	bad, err := NewCoreClient(srv.URL, "wrong-token")
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		name string
		call func() error
	}{
		{"roots list", func() error { _, err := bad.ListRoots(ctx); return err }},
		{"root folders list", func() error { _, err := bad.ListRootFolders(ctx, testRootUID); return err }},
		{"single folder read", func() error { _, err := bad.GetFolder(ctx, testFolderUID); return err }},
	} {
		if err := probe.call(); !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("wrong-token %s err = %v, want the core envelope's UNAUTHORIZED passthrough (fake route table must stay isomorphic with the real core)", probe.name, err)
		}
	}
	// 未知资源 → Core 的 NOT_FOUND 透传(列表腿与单读腿同一 typed 词)。
	if _, err := w.core.ListRootFolders(ctx, "spc-absent000000000001"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent root err = %v, want typed NOT_FOUND", err)
	}
	if _, err := w.core.GetFolder(ctx, "shf-absent000000000001"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent folder err = %v, want typed NOT_FOUND", err)
	}
}

// ── NFS 竖切(真二进制,非 root 姿势)────────────────────────────────

// TestManagerNFSShareBindingVertical:创建 → 台账(Manager 库)→ 渲染
// (片段首落盘携带派生导出行与实例标记)→ 装载腿 root 域确证失败 →
// typed 错误如实上抛;域事实(Enabled binding)不回滚。
func TestManagerNFSShareBindingVertical(t *testing.T) {
	requireNFSClasses(t, nfs.ClassExportfsReload, nfs.ClassShowmountQuery)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg succeeds and this pin would mislead; the root full-stack leg is the provider's TestVerticalApplyFullStack")
	}
	w, h, _ := assembleSharingForTest(t)
	ctx := context.Background()

	body := `{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE","config":` + nfsVerticalBindingConfig + `}`
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", body, adminHeaders(), "")
	if rec.Code == http.StatusCreated {
		t.Fatalf("create answered 201 on a non-root host: the reload leg cannot settle here, a 201 would mean the receipt lied (body %s)", rec.Body.String())
	}
	if rec.Code < 400 {
		t.Fatalf("create: status %d body %s, want the typed protocol-leg failure surfaced", rec.Code, rec.Body.String())
	}

	// 写后必观察:台账行 Enabled(域事实不回滚)。
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"status":"Enabled"`) {
		t.Fatalf("bindings list: status %d body %s, want the landed Enabled row", list.Code, list.Body.String())
	}
	// 片段首落盘:派生导出行(宿主路径 = Core 资源路径 ⊕ folder 相对路
	// 径;客户端 pattern)+ 实例标记可出证(登记身份连续)。
	raw, err := os.ReadFile(w.nfs.spec.FragmentPath)
	if err != nil {
		t.Fatalf("the first landing must keep the fragment on disk: %v", err)
	}
	if !strings.Contains(string(raw), "192.168.77.0/24") || !strings.Contains(string(raw), filepath.Join(coreRootPathForTest(t, w), "media")) {
		t.Fatalf("the rendered fragment must carry the derived export line, got:\n%s", raw)
	}
	if uid, ok := nfs.ManagedUID(string(raw)); !ok || uid != w.nfs.uid {
		t.Fatalf("the managed fragment must carry the minted instance uid (got %q ok=%v)", uid, ok)
	}
	if _, err := nfs.AttestInstance(w.nfs.spec); err != nil {
		t.Fatalf("the landed fragment must attest as the registered identity: %v", err)
	}
	// 无双写:folder 事实只在 Core(fakeroot),Manager 库的 shared_folders
	// 恒零行——台账行引用的是 Core folder 的 UID。
	assertManagerTableEmpty(t, ctx, w.db, "shared_folders")
}

// TestManagerNFSShareBindingDisableLandsFact:停用动词的域事实 CAS 与如实
// 三态(非 root 宿主:装载腿确证失败 typed 上抛,行停用事实不回滚)。
func TestManagerNFSShareBindingDisableLandsFact(t *testing.T) {
	requireNFSClasses(t, nfs.ClassExportfsReload, nfs.ClassShowmountQuery)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg succeeds and this pin would mislead")
	}
	w, h, _ := assembleSharingForTest(t)
	ctx := context.Background()
	binding, cerr := createVerticalBinding(t, ctx, w)
	if cerr == nil || binding.UID == "" {
		t.Fatalf("precondition: the non-root create must surface the reload failure with the landed row (%v)", cerr)
	}

	rec := doManager(t, h, http.MethodPost,
		"/api/v1/sharing/folders/"+testFolderUID+"/bindings/"+binding.UID+"/disable", "",
		map[string]string{"If-Match": fmt.Sprint(binding.EntityVersion), serviceTokenHeader: testServiceToken, actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"}, "")
	if rec.Code != http.StatusOK && rec.Code < 500 {
		t.Fatalf("disable: status %d body %s", rec.Code, rec.Body.String())
	}
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"status":"Disabled"`) {
		t.Fatalf("bindings list after disable: status %d body %s, want the Disabled row (the domain fact never rolls back)", list.Code, list.Body.String())
	}
}

// currentLedgerVersion 读回台账行的当前 entityVersion(CAS 取值源)。
func currentLedgerVersion(t *testing.T, ctx context.Context, w *sharingWiring, bindingUID string) int64 {
	t.Helper()
	b, err := sharing.GetBinding(ctx, w.db, bindingUID)
	if err != nil {
		t.Fatalf("read binding %s: %v", bindingUID, err)
	}
	return b.EntityVersion
}

// ── 台账准入与缺席腿裁决钉 ───────────────────────────────────────────

// TestManagerShareBindingRefusesUnknownCoreFolder:挂接的 folder 存在性
// 是 Core 事实——未知 folder typed NOT_FOUND 零副作用(台账零行)。
func TestManagerShareBindingRefusesUnknownCoreFolder(t *testing.T) {
	w, h, _ := assembleSharingForTest(t)
	ctx := context.Background()
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/shf-absent0000000000001/bindings",
		`{"protocol":"nfs","shareName":"x","accessSemantics":"NATIVE","config":{"clients":[{"pattern":"10.0.0.9"}]}}`, adminHeaders(), "")
	requireManagerCode(t, rec, http.StatusNotFound, errs.CodeNotFound)
	assertManagerTableEmpty(t, ctx, w.db, "share_bindings")
}

// TestManagerShareBindingRefusesAbsentProtocolLegs(naslo-lxg8 六协议裁决
// 钉,naslo-7i4z 收窄,naslo-ipkw7.2 再收窄):腿表成员是 NFS + SMB + SFTP +
// FTP;其余协议(webdav/s3/gerbera)的挂接 typed UNSUPPORTED 零副作用
// ——「出生即无人服务」的 fail-open 禁。
//
// SFTP/FTP 在 ipkw7.2 接线前属于本表;接线后它们走各自的渲染腿,不再
// 以 UNSUPPORTED 拒绝——本测因此只断言「仍未接线的协议」。每接一条腿都
// 要在这里删一项,这条纪律让「腿表成员」与「拒绝清单」不会静默分叉。
func TestManagerShareBindingRefusesAbsentProtocolLegs(t *testing.T) {
	w, h, _ := assembleSharingForTest(t)
	ctx := context.Background()
	for _, protocol := range []string{"s3", "gerbera"} {
		body := `{"protocol":"` + protocol + `","shareName":"x","accessSemantics":"NATIVE"}`
		rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", body, adminHeaders(), "")
		requireManagerCode(t, rec, errs.CodeUnsupported.HTTPStatus(), errs.CodeUnsupported)
	}
	assertManagerTableEmpty(t, ctx, w.db, "share_bindings")
}

// TestManagerFolderWriteVerbsRefuseOnManager:folder 事实的写动词归 Core
// (§1.1)——Manager 面上的 create/update/delete typed UNSUPPORTED,产品
// 面指向 Core 的 /api/v1/roots/{uid}/folders。
func TestManagerFolderWriteVerbsRefuseOnManager(t *testing.T) {
	_, h, _ := assembleSharingForTest(t)
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders",
		`{"name":"x","spaceUid":"`+testRootUID+`","path":"x"}`, adminHeaders(), "")
	requireManagerCode(t, rec, errs.CodeUnsupported.HTTPStatus(), errs.CodeUnsupported)
	rec = doManager(t, h, http.MethodPut, "/api/v1/sharing/folders/"+testFolderUID,
		`{"name":"x","path":"x"}`, adminHeaders(), "")
	requireManagerCode(t, rec, http.StatusPreconditionRequired, errs.CodePreconditionRequired)
	rec = doManager(t, h, http.MethodPut, "/api/v1/sharing/folders/"+testFolderUID,
		`{"name":"x","path":"x"}`, map[string]string{"If-Match": "1", serviceTokenHeader: testServiceToken, actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"}, "")
	requireManagerCode(t, rec, errs.CodeUnsupported.HTTPStatus(), errs.CodeUnsupported)
	rec = doManager(t, h, http.MethodDelete, "/api/v1/sharing/folders/"+testFolderUID, "",
		map[string]string{"If-Match": "1", serviceTokenHeader: testServiceToken, actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"}, "")
	requireManagerCode(t, rec, errs.CodeUnsupported.HTTPStatus(), errs.CodeUnsupported)
}

// ── 读面与角色门 ─────────────────────────────────────────────────────

// TestManagerSharingReadFacesProjectCoreFacts:folder 列表是 Core 事实的
// 只读投影(readOnly/隐藏两维随行);USER 主体可读、写族 403(nasd 面
// 的会话/管理门同款)。
func TestManagerSharingReadFacesProjectCoreFacts(t *testing.T) {
	_, h, core := assembleSharingForTest(t)
	core.mu.Lock()
	core.folders[testRootUID] = []CoreFolder{{
		UID: testFolderUID, RootUID: testRootUID, Name: "media", Path: "media",
		ReadOnly: true, ProtocolHidden: true, EntityVersion: 3,
	}}
	core.mu.Unlock()

	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders", "", userHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("user folders list: status %d body %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Folders []struct {
			UID            string `json:"uid"`
			Name           string `json:"name"`
			SpaceUID       string `json:"spaceUid"`
			Path           string `json:"path"`
			ReadOnly       bool   `json:"readOnly"`
			ProtocolHidden bool   `json:"protocolHidden"`
			Status         string `json:"status"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Folders) != 1 {
		t.Fatalf("folders = %+v, want the single core projection", doc.Folders)
	}
	f := doc.Folders[0]
	if f.UID != testFolderUID || f.SpaceUID != testRootUID || f.Path != "media" ||
		!f.ReadOnly || !f.ProtocolHidden || f.Status != "Active" {
		t.Fatalf("folder projection = %+v, want the core facts carried verbatim (readOnly/protocolHidden) with Active status", f)
	}
	// 写族 USER 403。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings",
		`{"protocol":"nfs","shareName":"x","accessSemantics":"NATIVE","config":{"clients":[{"pattern":"10.0.0.9"}]}}`, userHeaders(), "")
	requireManagerCode(t, rec, http.StatusForbidden, errs.CodePermissionDenied)
}

// ── 悬挂台账行的 fail-closed 渲染拒绝与解决路径 ─────────────────────

const testFolder2UID = "shf-manager000000000002"

// TestManagerRenderRefusesDanglingLedgerRows:Core 侧 folder 删除后残留的
// Enabled 台账行让渲染输入 fail-closed 拒绝(typed,点名行,不静默跳过
// ——Enabled 声明服务而实际不渲染是 fail-open);对悬挂行自身的 enable 被
// folder 存在性门先行拒绝(Core 事实缺席,零副作用);删除悬挂 binding 是
// 解决路径,行移除后渲染链对活 folder 恢复。
func TestManagerRenderRefusesDanglingLedgerRows(t *testing.T) {
	requireNFSClasses(t, nfs.ClassExportfsReload, nfs.ClassShowmountQuery)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg succeeds and the drive error shape below would mislead")
	}
	w, h, core := assembleSharingForTest(t)
	ctx := context.Background()
	binding, cerr := createVerticalBinding(t, ctx, w)
	if cerr == nil || binding.UID == "" {
		t.Fatalf("precondition: the non-root create must surface the reload failure with the landed row (%v)", cerr)
	}
	bindingUID := binding.UID

	// 第二个活 folder(渲染输入拒绝的旁观动词落点)。
	core.mu.Lock()
	core.folders[testRootUID] = append(core.folders[testRootUID], CoreFolder{
		UID: testFolder2UID, RootUID: testRootUID, Name: "docs", Path: "docs", EntityVersion: 1,
	})
	core.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(coreRootPathForTest(t, w), "docs"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Core 侧 folder 消失(split 守卫缝隙的成因)。
	core.dropFolder(testFolderUID)
	// 对悬挂行自身的 enable:folder 存在性门先行拒绝(Core 事实缺席,
	// 零副作用——重申服务对 Core 已不登记的目录没有事实基础)。
	rec := doManager(t, h, http.MethodPost,
		"/api/v1/sharing/folders/"+testFolderUID+"/bindings/"+bindingUID+"/enable", "",
		map[string]string{"If-Match": fmt.Sprint(currentLedgerVersion(t, ctx, w, bindingUID)), serviceTokenHeader: testServiceToken, actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"}, "")
	requireManagerCode(t, rec, http.StatusNotFound, errs.CodeNotFound)

	// 悬挂行让其他动词的渲染输入 fail-closed 拒绝:活 folder 上的挂接
	// 在落库前被拒(typed,点名悬挂行,零副作用)。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolder2UID+"/bindings",
		`{"protocol":"nfs","shareName":"docs-nfs","accessSemantics":"NATIVE","config":{"clients":[{"pattern":"10.0.0.9"}]}}`,
		map[string]string{serviceTokenHeader: testServiceToken, actorUIDHeader: "usr-admin123", actorRoleHeader: "ADMIN"}, "")
	if rec.Code == http.StatusCreated || !strings.Contains(rec.Body.String(), bindingUID) {
		t.Fatalf("create beside a dangling ledger row: status %d body %s, want a typed pre-write refusal naming the stale binding", rec.Code, rec.Body.String())
	}

	// 解决路径:删除悬挂 binding → 行移除,渲染链不再有悬挂输入(非 root
	// 宿主上装载腿仍确证失败,typed 错误随行——事实不回滚;Go 回执携带
	// 实例处置评估)。
	m := managerSharingSurface{s: w, legs: []managerProtocolLeg{nfsBindingLeg{s: w}, smbBindingLeg{s: w}}}
	out, derr := m.DeleteBinding(ctx, testFolderUID, bindingUID, currentLedgerVersion(t, ctx, w, bindingUID))
	if derr == nil {
		t.Fatal("the non-root delete re-render cannot settle served; a nil err would mean the receipt lied")
	}
	if out.BindingUID != bindingUID || out.Drain.State != string(sharing.DrainUnknown) {
		t.Fatalf("delete receipt = %+v, want the removed row with the honest unknown drain (no drain leg for nfs)", out)
	}
	if out.LastBindingDisposition == nil || out.LastBindingDisposition.Protocol != "NFS" ||
		len(out.LastBindingDisposition.Instances) != 1 || out.LastBindingDisposition.Instances[0].Disposition != "instance-retained" {
		t.Fatalf("delete receipt disposition = %+v, want the NAS-created retention assessment over the registered nfs instance", out.LastBindingDisposition)
	}
	// 删除后该 folder 的台账行清零(folder 的 Core 事实仍缺席——列表读
	// 面对缺席 folder 的台账照常可读,解决路径不被 trapping)。
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), bindingUID) {
		t.Fatalf("bindings list after resolving the dangle: status %d body %s", list.Code, list.Body.String())
	}
}

// ── 台账归属与登记面钉 ───────────────────────────────────────────────

// TestManagerShareLedgerStaysInsideManagerDB(naslo-lxg8 无双写断言):
// binding 台账只落 Manager 自持库;Core 库的表(shared_folders/
// share_folder_grants/storage_spaces/storage_grants)在 Manager 库恒零行
// ——folder 事实不镜像、不双写。
func TestManagerShareLedgerStaysInsideManagerDB(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	ctx := context.Background()
	binding, cerr := createVerticalBinding(t, ctx, w)
	if cerr == nil || binding.UID == "" {
		t.Fatalf("precondition: the binding must land in the ledger despite the non-root reload failure (%v)", cerr)
	}
	var n int
	if err := w.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM share_bindings").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("share_bindings count = %d (%v), want exactly the landed ledger row", n, err)
	}
	for _, table := range []string{"shared_folders", "share_folder_grants", "storage_spaces", "space_bindings", "storage_grants"} {
		assertManagerTableEmpty(t, ctx, w.db, table)
	}
}

// TestManagerSharingAssemblyRegistersNFSInstance(naslo-0u2h 同款):装配
// 落恰一条 nfs 登记(Confirmed/NASCreated,marker 指向受控片段,零宿主落
// 笔);同路径重装配复认同一份登记。
func TestManagerSharingAssemblyRegistersNFSInstance(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	ctx := context.Background()
	recs, err := instance.List(ctx, w.db)
	if err != nil {
		t.Fatal(err)
	}
	var rec *instance.Record
	for i := range recs {
		if recs[i].Provider == nfs.ProviderKind {
			if rec != nil {
				t.Fatalf("the sharing assembly must register exactly one nfs instance, got several")
			}
			rec = &recs[i]
		}
	}
	if rec == nil {
		t.Fatal("no nfs registration landed at assembly")
	}
	if rec.UID != w.nfs.uid || rec.IdentityState != instance.StateConfirmed ||
		rec.Creation != instance.CreationNASCreated || rec.CreationMarker != w.nfs.spec.FragmentPath {
		t.Fatalf("registration = %+v, want Confirmed/NASCreated pinned to the managed fragment", rec)
	}
	if _, err := os.Stat(w.nfs.spec.FragmentPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the managed fragment must not exist before the first apply (zero host touch at assembly), stat = %v", err)
	}
	// 前提自检(naslo-6tbiy):nfs.exportfs.reload 类必须已注册(toolpresence_
	// test.go 的 TestMain 假工具补位;真工具宿主上是真注册)——缺席预检先
	// 于任何写腿拒绝时片段落不了盘,「盘上 UID 读回」的前提塌掉,显式红。
	if _, ok := executil.Lookup(nfs.ClassExportfsReload); !ok {
		t.Fatalf("premise: nfs.exportfs.reload must be registered in the test world (TestMain fake-tool backfill); the class-absence preflight would refuse before any write leg and no fragment would land on disk")
	}
	// 首落盘(非 root 宿主:装载腿确证失败,片段与标记照常落盘)后,同
	// 路径重装配复认同一身份。
	if _, cerr := createVerticalBinding(t, ctx, w); cerr == nil {
		t.Fatal("precondition: the non-root create must surface the reload failure")
	}
	rewired, err := assembleNFSFace(ctx, w.db, t.TempDir(), &NFSConfig{
		FragmentPath: w.nfs.spec.FragmentPath, Address: "127.0.0.1",
	}, localNFSSeams())
	if err != nil {
		t.Fatal(err)
	}
	if rewired.uid != w.nfs.uid {
		t.Fatalf("same-path re-assembly minted a new identity %s, want the on-disk uid %s", rewired.uid, w.nfs.uid)
	}
	rec2, err := instance.Resolve(ctx, w.db, rewired.uid)
	if err != nil || rec2.IdentityState != instance.StateConfirmed {
		t.Fatalf("re-assembly must land on the confirmed registration: %+v (%v)", rec2, err)
	}
}

// coreRootPathForTest 读回竖切的宿主数据根(fake Core 资源登记的 Path)。
func coreRootPathForTest(t *testing.T, w *sharingWiring) string {
	t.Helper()
	roots, err := w.core.ListRoots(context.Background())
	if err != nil || len(roots) != 1 {
		t.Fatalf("channel roots: %+v (%v)", roots, err)
	}
	return roots[0].Path
}

// assertManagerTableEmpty 断言表存在且零行(wiring_test 的同款断言对任意
// 库连接的复用;表名漂移显式红)。
func assertManagerTableEmpty(t *testing.T, ctx context.Context, db *sqlite.DB, table string) {
	t.Helper()
	var name string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT name FROM sqlite_master WHERE type='table' AND name = ?", table).Scan(&name)
	})
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("table %s does not exist in the manager db (migration chain changed? update the pinned list)", table)
	}
	if err != nil {
		t.Fatalf("lookup table %s: %v", table, err)
	}
	var n int
	err = db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if n != 0 {
		t.Fatalf("table %s has %d row(s), want zero (the manager must never write the core's tables)", table, n)
	}
}

// openManagerTestDBForTest 起一个真实 Manager 库(完整迁移链)的装配竖切
// (各面装配钉测共用同一搭法,不另造替身)。
func openManagerTestDBForTest(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// countProviderInstancesForTest 数 provider_instances 里某 provider 的行数
// (「装配失败不留半个事实」的取证断言用:typed 拒绝前后零新增)。
func countProviderInstancesForTest(t *testing.T, ctx context.Context, db *sqlite.DB, provider string) int {
	t.Helper()
	var n int
	err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM provider_instances WHERE provider = ?", provider).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count provider_instances rows for %s: %v", provider, err)
	}
	return n
}

// TestManagerNFSAssemblyRefusesUnmarkedFragment(naslo-vhgcy 同批):受管
// 片段在位但不携带 NAS 标记(外来截断/替换/宿主编辑的形态)= 装配 typed
// 拒绝,错误点名受管片段与处置办法(备份移出 + 重启)。拒绝发生在任何登
// 记写之前——provider_instances 零新增行,装配失败不留半个事实;外来字节
// 原样保留(不覆盖、不重基)。片段缺席的铸造分支与带标记读回分支由
// TestManagerSharingAssemblyRegistersNFSInstance 的零宿主落笔断言与同路径
// 重装配钉死。
func TestManagerNFSAssemblyRefusesUnmarkedFragment(t *testing.T) {
	db := openManagerTestDBForTest(t)
	ctx := context.Background()
	fragmentPath := filepath.Join(t.TempDir(), "naslo.exports")
	const foreign = "/srv/foreign *(ro,insecure)\n"
	if err := os.WriteFile(fragmentPath, []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}
	before := countProviderInstancesForTest(t, ctx, db, nfs.ProviderKind)
	_, err := assembleNFSFace(ctx, db, t.TempDir(), &NFSConfig{FragmentPath: fragmentPath, Address: "127.0.0.1"}, localNFSSeams())
	if err == nil {
		t.Fatal("assembly over an unmarked managed fragment: err = nil, want the typed refusal")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("unmarked fragment err = %v, want typed RESOURCE_VERSION_CONFLICT (aligned with the baseline drift refusal)", err)
	}
	if msg := err.Error(); !strings.Contains(msg, fragmentPath) || !strings.Contains(msg, "back it up and move it out of the managed path") {
		t.Fatalf("refusal %q must name the managed fragment and the remediation", msg)
	}
	if after := countProviderInstancesForTest(t, ctx, db, nfs.ProviderKind); after != before {
		t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
	}
	raw, rerr := os.ReadFile(fragmentPath)
	if rerr != nil || string(raw) != foreign {
		t.Fatalf("the refusal must leave the foreign bytes in place, got %q (%v)", raw, rerr)
	}
}

// localNFSSeams 是测试侧的 NFS 受控通道实现:进程内以当前身份直做写与
// exportfs 装载(非 root 宿主上装载腿照旧确证失败——竖切钉的正是「失败
// 如实上抛、域事实不回滚」)。生产形态由组合根注入经 nas-helper 的实现
// (naslo-6om78);本替身让 provider 链的其余机械可在单测驱动。
func localNFSSeams() nfsSeams {
	return nfsSeams{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			return executil.Run(ctx, class, args, env)
		},
		write: func(path string, data []byte) error {
			return os.WriteFile(path, data, 0o600)
		},
	}
}

// naslo-6om78① 钉测：没有受控写/装载通道时 NFS 面在触碰宿主之前诚实
// 拒绝——生产两进程形态下 Manager 非特权，/etc/exports.d 与 exportfs -ra
// 属 root，直做必然 EACCES；能力声明不得先于事实宣称可用。
func TestManagerNFSAbsentChannelIsHonestlyUnavailable(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fragment := filepath.Join(t.TempDir(), "naslo.exports")
	face, err := assembleNFSFace(context.Background(), db, dir, &NFSConfig{
		FragmentPath: fragment, Address: "127.0.0.1",
	}, nfsSeams{})
	if err != nil {
		t.Fatalf("assembleNFSFace without seams: %v", err)
	}
	if face.ctl != nil || face.unavailable == "" {
		t.Fatalf("face = %+v, want the honest-absence state (no control face, a stated reason)", face)
	}

	// 每个宿主写动词都 typed 拒绝且零宿主触碰。
	in := nfs.RenderInput{InstanceUID: face.uid}
	_, rerr := face.Reconcile(context.Background(), in)
	if !errs.Is(rerr, errs.CodeUnsupported) {
		t.Fatalf("reconcile without the channel = %v, want UNSUPPORTED", rerr)
	}
	var typed *errs.Error
	if !errors.As(rerr, &typed) || typed.Details["reason"] != "NFS_PRIVILEGED_CHANNEL_ABSENT" {
		t.Fatalf("refusal = %+v, want the NFS_PRIVILEGED_CHANNEL_ABSENT reason token", rerr)
	}
	if _, err := os.Lstat(fragment); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the honest refusal must not touch the host: fragment stat = %v", err)
	}
	if perr := face.PreflightBindingMutation(context.Background()); !errs.Is(perr, errs.CodeUnsupported) {
		t.Fatalf("binding preflight without the channel = %v, want UNSUPPORTED", perr)
	}
}
