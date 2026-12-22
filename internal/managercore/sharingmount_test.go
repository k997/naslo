package managercore

// sharingmount_test.go — sharing 协议面 Build 挂载形态的装配级钉测(naslo-
// lxg8 收尾):面经 Core 服务令牌门正式挂载后,routeprobe 的全面 404 钉
// 让位给挂载形态的真实形状——
//   - 挂载钉:folder 读面在令牌门内在场且逐请求投影 Core 事实(复用既有
//     core 客户端,不另开通道);缺席协议的挂接动词 typed UNSUPPORTED;
//     装配未注入的依赖面(instance impact/ftpsftp)落服务 mux 的诚实 404。
//   - 诚实失败钉:Core 不可达 = 通道读失败 typed SERVER_BUSY(RETRY_READ
//     词族,8rsl 传输三态词),不折叠成 404、不降级成空集;挂接动词在
//     Core 事实核验失败时零副作用(台账零行,不落半个事实)。
//   - 无双写钉(挂载形态):NFS binding 台账只落 Manager 库的
//     share_bindings;shared_folders/share_folder_grants 恒零(folder/
//     grant 事实归 Core)。
//
// Core 对端是按通道契约说话的 fakeCorePlane(sharingwiring_test.go 的替
// 身);Core 侧生产行为由 contentcore 的钉测独立钉死——两侧钉同一契约。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// assembleManagerWithSharingCore 构造指向 fake Core 的完整 Build 装配:
// seeding 与 sharingwiring_test.go 的竖切同形(一个目录资源 + 一个 folder
// 事实),NFS 片段路径注入临时目录(装配零宿主落笔,片段在首次 Apply 才
// 落盘)。
func assembleManagerWithSharingCore(t *testing.T) (*Assembly, *fakeCorePlane) {
	t.Helper()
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
	// 授权行派生投影(naslo-7i4z:SMB 渲染输入的 valid users 事实源;替身
	// 对端按 space 寻址)。
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	asm, err := Build(AssemblyConfig{
		DataDir: t.TempDir(), Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: srv.URL,
		NFS:     &NFSConfig{FragmentPath: filepath.Join(t.TempDir(), "naslo.exports"), Address: "127.0.0.1"},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	return asm, core
}

// TestManagerSharingFaceMountedViaBuild 正向钉:挂载面在令牌门内投影 Core
// folder 事实;缺席协议的挂接 typed UNSUPPORTED 零副作用;装配未注入的
// 依赖面落服务 mux 的诚实 404。
func TestManagerSharingFaceMountedViaBuild(t *testing.T) {
	asm, _ := assembleManagerWithSharingCore(t)
	h := asm.Handler

	// folder 读面:Core 事实经 Build 装配的通道逐请求投影(400 族应答即
	// 路由缺席或通道伪装,任一都红)。
	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders", "", adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("mounted sharing folders: status %d body %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Folders []struct {
			UID      string `json:"uid"`
			SpaceUID string `json:"spaceUid"`
			Path     string `json:"path"`
			Status   string `json:"status"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode folders: %v", err)
	}
	if len(doc.Folders) != 1 || doc.Folders[0].UID != testFolderUID ||
		doc.Folders[0].SpaceUID != testRootUID || doc.Folders[0].Status != "Active" {
		t.Fatalf("folders = %+v, want the core folder fact projected through the mounted face", doc.Folders)
	}

	// SMB 挂接(naslo-7i4z 挂载态真实形状):非 root 宿主上装载腿确证
	// 失败 typed 上抛,域事实(台账 Enabled 行)落 Manager 库不回滚;
	// smb.conf 首落盘携带派生 share 段与授权行。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings",
		`{"protocol":"smb","shareName":"media-smb","accessSemantics":"NATIVE","config":{"browseable":true}}`, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("mounted smb create: status %d body %s, want the honest protocol-leg failure on a non-root host", rec.Code, rec.Body.String())
	}
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"status":"Enabled"`) {
		t.Fatalf("mounted bindings list after smb create: status %d body %s, want the landed Enabled row", list.Code, list.Body.String())
	}
	// WEBDAV 挂接(naslo-ha7bc 接线):进程内 serving 在装配里,但本测试
	// 装配用死 Core——Basic 核验通道与 folder 事实不可达,渲染腿以
	// UNCERTAIN 结算(域事实落库不回滚,与 SMB 挂接的诚实失败同族:台账
	// Enabled 行照落,webdav 行随渲染腿落地)。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings",
		`{"protocol":"webdav","shareName":"x","accessSemantics":"NATIVE"}`, adminHeaders(), "")
	requireManagerCode(t, rec, http.StatusServiceUnavailable, errs.CodeOperationUncertain)
	var smbRows, webdavRows int
	if err := asm.db.Read(context.Background(), func(q sqlite.Querier) error {
		if err := q.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM share_bindings WHERE protocol = ?", "SMB").Scan(&smbRows); err != nil {
			return err
		}
		return q.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM share_bindings WHERE protocol = ?", "WEBDAV").Scan(&webdavRows)
	}); err != nil {
		t.Fatal(err)
	}
	if smbRows != 1 || webdavRows != 1 {
		t.Fatalf("ledger rows: smb = %d webdav = %d, want both landed rows (the webdav leg lands its fact before the apply settles uncertain)", smbRows, webdavRows)
	}

	// 依赖面在场(naslo-ipkw7.4/ipkw7.2 起 instance impact 与 ftpsftp 都由
	// Build 注入):路由必须存在,且未知实例答 typed NOT_FOUND——不是裸
	// 404。这两条是「Handler 注册了 ≠ 装配注入了」的反向钉:此前它们恰好
	// 以裸 404 通过,缺口因此在测试里不可见。
	for _, p := range []string{
		"/api/v1/sharing/instances/pin-AAAAAAAAAAAAAAAAAAAAAA/impact?action=config.apply",
		"/api/v1/sharing/ftpsftp/pin-AAAAAAAAAAAAAAAAAAAAAA/observation",
	} {
		rec := doManager(t, h, http.MethodGet, p, "", adminHeaders(), "")
		if rec.Code == http.StatusNotFound && !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("%s: status %d body %s, want a typed refusal (the surface is wired)", p, rec.Code, rec.Body.String())
		}
		if rec.Code < 400 {
			t.Fatalf("%s: status %d, want a refusal for an unregistered instance", p, rec.Code)
		}
	}
}

// TestManagerMountedSharingFaceDeadCoreHonest 诚实失败钉:Core 不可达时
// folder 读 = typed SERVER_BUSY(RETRY_READ 词族——不是 404、不是空集);
// 挂接动词在 Core 事实核验失败时零副作用(台账零行)。
func TestManagerMountedSharingFaceDeadCoreHonest(t *testing.T) {
	asm, _ := assembleManager(t) // CoreURL 指向不存在的对端
	h := asm.Handler

	rec := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders", "", adminHeaders(), "")
	requireManagerCode(t, rec, http.StatusServiceUnavailable, errs.CodeServerBusy)
	if strings.Contains(rec.Body.String(), `"folders"`) {
		t.Fatalf("dead-core folders read must not masquerade as an empty list (body %s)", rec.Body.String())
	}

	// 挂接在 Core 事实核验处失败:零副作用(核验先于任何落库)。
	rec = doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings",
		`{"protocol":"nfs","shareName":"x","accessSemantics":"NATIVE","config":{"clients":[{"pattern":"10.0.0.9"}]}}`,
		adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("create against a dead core: status %d body %s, want a typed channel failure", rec.Code, rec.Body.String())
	}
	assertManagerTableEmpty(t, context.Background(), asm.db, "share_bindings")
}

// TestManagerMountedSharingLedgerStaysSplit 挂载形态的无双写钉:经
// Build 挂载面挂接的 NFS binding 只落 Manager 库的 share_bindings(装载
// 腿成败随宿主如实回执,域事实不回滚——清单读回 Enabled 行);Core 侧
// 的 shared_folders/share_folder_grants 在 Manager 库恒零(folder/grant
// 事实不镜像、不双写)。
func TestManagerMountedSharingLedgerStaysSplit(t *testing.T) {
	asm, _ := assembleManagerWithSharingCore(t)
	h := asm.Handler
	ctx := context.Background()

	body := `{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE","config":{"clients":[{"pattern":"192.168.77.0/24"}]}}`
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", body, adminHeaders(), "")
	if rec.Code != http.StatusCreated && rec.Code < 400 {
		t.Fatalf("mounted create: status %d body %s, want 201 or the honest protocol-leg failure", rec.Code, rec.Body.String())
	}

	// 写后必观察:台账行 Enabled(非 root 宿主的装载腿失败 typed 上抛,
	// 域事实不回滚——与竖切钉测同词)。
	list := doManager(t, h, http.MethodGet, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", "", adminHeaders(), "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"status":"Enabled"`) {
		t.Fatalf("mounted bindings list: status %d body %s, want the landed Enabled ledger row", list.Code, list.Body.String())
	}
	var n int
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT COUNT(*) FROM share_bindings").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("share_bindings count = %d (%v), want exactly the mounted-face ledger row", n, err)
	}
	for _, table := range []string{"shared_folders", "share_folder_grants"} {
		assertManagerTableEmpty(t, ctx, asm.db, table)
	}
}
