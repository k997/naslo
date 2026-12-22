package managercore

// sharingwiring_foldergrants_test.go — 文件夹级 RW/RO 授权覆盖的协议面竖
// 切钉测(naslo-0fohz;真实渲染面逐协议一腿):
//   - SMB:RO 主体进 valid users、write list 抑制(逐主体只读的真实执行
//     点在 smb.conf 的 write list 缺席,PermFaceFrom 既有映射);
//   - WebDAV:RO 行进 mount 授权面(plan 的 authz 行),authorizedFace 的
//     逐主体写族 403 是执行点——plan 源字节钉 RO 词;
//   - SFTPGo:RO 账号进 dump 且 permissions 折算为只读臂(list/download,
//     实机钉死的映射);
//   - NFS 不消费授权行:folder 覆盖行在场与否,导出规格逐字节一致
//     (NFS 无逐主体轴,IP/CIDR + folder.ReadOnly 维持)。
//
// 替身注入走 fakeCorePlane.folderAccessRows(逐 folder 优先于 space 键):
// 同一测试里 space 键放不同行作诱饵,渲染产物只认 folder 行 = folder 参
// 数真实流经通道的证明。

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/smb"
	"naslo/internal/providers/webdav"
)

// folderRowsFor 是逐 folder 注入的 must 形状(替身锁内写)。
func folderRowsFor(t *testing.T, core *fakeCorePlane, folderUID string, rows []CoreProtocolAccessRow) {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.folderAccessRows == nil {
		core.folderAccessRows = map[string][]CoreProtocolAccessRow{}
	}
	core.folderAccessRows[folderUID] = rows
}

// TestManagerSMBFolderGrantROSuppressesWriteList:SMB 面对文件夹覆盖的竖
// 切——folder 行集里 RO 主体进 valid users、不进 write list(逐主体只读
// 在 share 准入门内收窄写轴);space 键的诱饵行不出现在产物里(folder 参
// 数真实流经通道)。
func TestManagerSMBFolderGrantROSuppressesWriteList(t *testing.T) {
	requireSMBClasses(t, smb.ClassTestparm, smb.ClassReload)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg may settle; the root full-stack leg is the provider's vertical_test.go")
	}
	w, h, core := assembleSharingForTest(t)

	// 诱饵:space 键只放 boss;folder 键放 boss RW + media-bot RO——产物
	// 出现 media-bot 即证明查询带的是 folder 参数。
	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	folderRowsFor(t, core, testFolderUID, []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "media-bot", Access: "RO"},
	})

	body := `{"protocol":"smb","shareName":"media-smb","accessSemantics":"NATIVE","config":{"guest":false,"browseable":true}}`
	rec := doManager(t, h, http.MethodPost, "/api/v1/sharing/folders/"+testFolderUID+"/bindings", body, adminHeaders(), "")
	if rec.Code < 400 {
		t.Fatalf("create: status %d body %s, want the typed protocol-leg failure on a non-root host", rec.Code, rec.Body.String())
	}

	raw, err := os.ReadFile(w.smb.spec.ConfigPath)
	if err != nil {
		t.Fatalf("the first landing must keep the managed config on disk: %v", err)
	}
	conf := string(raw)
	if !strings.Contains(conf, "[media-smb]") {
		t.Fatalf("the rendered config must carry the share section, got:\n%s", conf)
	}
	if !strings.Contains(conf, "valid users = boss media-bot") {
		t.Fatalf("the RO subject must enter valid users (share admission), got:\n%s", conf)
	}
	if strings.Contains(conf, "write list = boss media-bot") || strings.Contains(conf, "write list = boss media") {
		t.Fatalf("the RO subject must be suppressed from write list, got:\n%s", conf)
	}
	if !strings.Contains(conf, "write list = boss\n") && !strings.HasSuffix(strings.TrimSpace(conf), "write list = boss") {
		// write list 段允许出现在行中,但只允许 boss 一人。
		idx := strings.Index(conf, "write list = ")
		if idx < 0 {
			t.Fatalf("the RW subject must keep its write list entry, got:\n%s", conf)
		}
		line := conf[idx:]
		if cut := strings.Index(line, "\n"); cut >= 0 {
			line = line[:cut]
		}
		if line != "write list = boss" {
			t.Fatalf("write list line = %q, want exactly the RW subject", line)
		}
	}
}

// TestManagerWebDAVFolderGrantROAuthorizationRow:WebDAV 面对文件夹覆盖的
// 竖切——folder 行集的 RO 行进 mount 授权面(plan 源字节 authz 行逐字
// RO;authorizedFace 对该主体的写族 403 是既有执行点),space 键诱饵不
// 串染。
func TestManagerWebDAVFolderGrantROAuthorizationRow(t *testing.T) {
	env := assembleWebDAVForTest(t)
	ctx := context.Background()

	env.core.mu.Lock()
	env.core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	env.core.mu.Unlock()
	folderRowsFor(t, env.core, testFolderUID, []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "media-bot", Access: "RO"},
	})

	if _, _, err := insertManagerBinding(ctx, env.db, testFolderUID, mustWEBDAVBindingSpec(t, "media-webdav")); err != nil {
		t.Fatalf("insert webdav binding: %v", err)
	}
	in, err := env.face.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput: %v", err)
	}
	if len(in.Mounts) != 1 {
		t.Fatalf("render input mounts = %+v, want exactly one", in.Mounts)
	}
	access := map[string]rights.DisplayPermission{}
	for _, row := range in.Mounts[0].Access {
		access[row.Principal] = row.Access
	}
	if access["boss"] != rights.DisplayReadWrite {
		t.Fatalf("boss row = %v, want RW", access["boss"])
	}
	if access["media-bot"] != rights.DisplayReadOnly {
		t.Fatalf("media-bot row = %v, want RO mapped to the per-subject read-only arm", access["media-bot"])
	}
	art, err := webdav.Render(in)
	if err != nil {
		t.Fatalf("webdav.Render: %v", err)
	}
	if !strings.Contains(art.Body, "authz media-webdav media-bot RO") {
		t.Fatalf("the plan must carry the RO authz row verbatim, got:\n%s", art.Body)
	}
	if strings.Contains(art.Body, "authz media-webdav media-bot RW") {
		t.Fatal("the RO subject must not be rendered RW")
	}
}

// TestManagerSFTPFolderGrantROPermissions:SFTPGo 面对文件夹覆盖的竖切——
// folder 行集的 RO 行随已供给账号进 dump,permissions 折算只读臂
// (list/download;实机钉死的映射,渲染零新词),space 键诱饵不串染。
func TestManagerSFTPFolderGrantROPermissions(t *testing.T) {
	w, core := assembleFTPSFTPForTest(t)
	ctx := context.Background()

	core.mu.Lock()
	core.accessRows[testRootUID] = []CoreProtocolAccessRow{{Username: "boss", Access: "RW"}}
	core.mu.Unlock()
	folderRowsFor(t, core, testFolderUID, []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "media-bot", Access: "RO"},
	})

	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, mustSFTPBindingSpec(t, "SFTP", "media-sftp")); err != nil {
		t.Fatalf("insert sftp binding: %v", err)
	}
	// media-bot 已供给凭据(门只在供给上;RO 是 folder 覆盖给的词)。
	if err := w.sftp.setAccount(ctx, sftpAccount{Username: "media-bot", SecretHash: sftpTestAccountHash}); err != nil {
		t.Fatalf("supply media-bot: %v", err)
	}

	_, usersIn, err := w.sftp.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput: %v", err)
	}
	byName := map[string]rights.ProductAccess{}
	for _, u := range usersIn.Users {
		byName[u.Username] = u.Access
	}
	if byName["media-bot"] != rights.AccessReadOnly {
		t.Fatalf("media-bot dump row access = %v, want the folder override RO", byName["media-bot"])
	}
	art, err := ftpsftp.RenderUsers(usersIn)
	if err != nil {
		t.Fatalf("RenderUsers: %v", err)
	}
	if !strings.Contains(art.Body, `"download"`) {
		t.Fatalf("the RO record must carry the read-only permission arm (list/download), got:\n%s", art.Body)
	}
	// 产物读回:dump 记录的 permissions 折算回产品词恒 RO(观察与渲染
	// 同源,ViewUsersDump 是既有映射单点)。
	views, err := ftpsftp.ViewUsersDump(art.Body)
	if err != nil {
		t.Fatalf("ViewUsersDump: %v", err)
	}
	for _, v := range views {
		if v.Username == "media-bot" && v.Access != rights.DisplayReadOnly {
			t.Fatalf("dump view for media-bot = %v, want RO (render/observe same source)", v.Access)
		}
	}
}

// TestManagerNFSIgnoresFolderGrantRows:NFS 无逐主体轴——folder 覆盖行在
// 场与否,导出规格逐字节一致(IP/CIDR 客户端轴 + folder.ReadOnly 维持,
// 授权行不泄漏进 exports)。渲染输入仍要求客户端限制与宿主路径的既有
// fail-closed 缝。
func TestManagerNFSIgnoresFolderGrantRows(t *testing.T) {
	w, _, core := assembleSharingForTest(t)
	ctx := context.Background()

	if _, _, err := insertManagerBinding(ctx, w.db, testFolderUID, sharing.BindingSpec{
		Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: "NATIVE",
		ConfigJSON: mustJSON(map[string]any{"clients": []map[string]any{{"pattern": "10.0.0.0/24", "readOnly": false}}}),
	}); err != nil {
		t.Fatalf("insert nfs binding: %v", err)
	}
	bare, err := w.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput without folder rows: %v", err)
	}
	folderRowsFor(t, core, testFolderUID, []CoreProtocolAccessRow{
		{Username: "boss", Access: "RW"},
		{Username: "media-bot", Access: "RO"},
	})
	withRows, err := w.renderInput(ctx)
	if err != nil {
		t.Fatalf("renderInput with folder rows: %v", err)
	}
	if mustJSON(bare) != mustJSON(withRows) {
		t.Fatalf("folder grant rows leaked into the nfs render input:\nbare  = %s\nwith  = %s", mustJSON(bare), mustJSON(withRows))
	}
	for _, ex := range withRows.Exports {
		for _, c := range ex.Clients {
			if c.Pattern == "boss" || c.Pattern == "media-bot" {
				t.Fatalf("a grant subject leaked into the nfs client axis: %+v", ex)
			}
		}
	}
}
