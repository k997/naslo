package contentcore

// servicefolders_test.go — folder/roots 事实投影子树的 Core 侧 wire 钉测
// (naslo-qm26):真实组合链(newServiceFace 服务令牌门 →
// newServiceFoldersOverlay → 内层面)上钉住 Manager 通道消费的 wire 词形
// ——路径、信封形状({"roots":…}/{"folders":…}/{"folder":…})、三维产品
// 位投影、墓碑/缺席的 typed NOT_FOUND、门 401 形态与方法分派。
//
// 同构锚定(教训钉):Manager 侧 sharingwiring_test.go 的 fake 对端按本测
// 试钉住的真实路由表重建——本文件是「fake 与真实 Core 路由表同构」的锚,
// 两侧路径词漂移任一侧即红。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/domain/sharing"
)

func foldersWireRequest(t *testing.T, h http.Handler, method, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestServiceFoldersFaceWirePins:投影子树的完整 wire 形状(真实门链)。
func TestServiceFoldersFaceWirePins(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	ro, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "media", SpaceUID: space.UID, Path: "media", ReadOnly: true, ProtocolHidden: true, UIHidden: true,
	})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	gone, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "removed", SpaceUID: space.UID, Path: "removed",
	})
	if err != nil {
		t.Fatalf("create tombstone folder: %v", err)
	}
	if err := sharing.DeleteFolder(ctx, db, gone.UID, gone.EntityVersion, "test"); err != nil {
		t.Fatalf("delete tombstone folder: %v", err)
	}

	innerHits := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		innerHits++
		_, _ = w.Write([]byte("inner"))
	})
	const token = "folders-wire-token"
	h := newServiceFace(token, newServiceFoldersOverlay(db, inner))

	// ① roots 列表:信封 {"roots":[…]},行形状逐字段(api.RootView 词形)。
	rec := foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("roots list: status %d body %s", rec.Code, rec.Body.String())
	}
	var rootsDoc struct {
		Roots []struct {
			UID          string `json:"uid"`
			Name         string `json:"name"`
			Path         string `json:"path"`
			Provider     string `json:"provider"`
			Status       string `json:"status"`
			Availability string `json:"availability"`
			CreatedAt    string `json:"createdAt"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rootsDoc); err != nil {
		t.Fatalf("roots envelope: %v (%s)", err, rec.Body.String())
	}
	if len(rootsDoc.Roots) != 1 || rootsDoc.Roots[0].UID != space.UID ||
		rootsDoc.Roots[0].Path != "/srv/vault" || rootsDoc.Roots[0].Provider != "test-tree" ||
		rootsDoc.Roots[0].Status == "" || rootsDoc.Roots[0].Availability == "" || rootsDoc.Roots[0].CreatedAt == "" {
		t.Fatalf("roots = %+v, want the registered directory resource row with its host path", rootsDoc.Roots)
	}

	// ② folders 列表:三维产品位随行(lxg8 的 FolderView 扩展字段)。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots/"+space.UID+"/folders", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("folders list: status %d body %s", rec.Code, rec.Body.String())
	}
	var foldersDoc struct {
		Folders []struct {
			UID            string `json:"uid"`
			RootUID        string `json:"rootUid"`
			Name           string `json:"name"`
			Path           string `json:"path"`
			ReadOnly       bool   `json:"readOnly"`
			ProtocolHidden bool   `json:"protocolHidden"`
			UIHidden       bool   `json:"uiHidden"`
			EntityVersion  int64  `json:"entityVersion"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &foldersDoc); err != nil {
		t.Fatalf("folders envelope: %v (%s)", err, rec.Body.String())
	}
	if len(foldersDoc.Folders) != 1 || foldersDoc.Folders[0].UID != ro.UID ||
		foldersDoc.Folders[0].RootUID != space.UID || !foldersDoc.Folders[0].ReadOnly ||
		!foldersDoc.Folders[0].ProtocolHidden || !foldersDoc.Folders[0].UIHidden ||
		foldersDoc.Folders[0].EntityVersion != ro.EntityVersion {
		t.Fatalf("folders = %+v, want the active folder row with the three product bits", foldersDoc.Folders)
	}

	// ③ 单 folder 读取:信封 {"folder":{…}}(挂接动词的存在性核验用)。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/folders/"+ro.UID, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("folder read: status %d body %s", rec.Code, rec.Body.String())
	}
	var folderDoc struct {
		Folder struct {
			UID      string `json:"uid"`
			RootUID  string `json:"rootUid"`
			ReadOnly bool   `json:"readOnly"`
			Status   string `json:"status"`
		} `json:"folder"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &folderDoc); err != nil {
		t.Fatalf("folder envelope: %v (%s)", err, rec.Body.String())
	}
	if folderDoc.Folder.UID != ro.UID || folderDoc.Folder.RootUID != space.UID || !folderDoc.Folder.ReadOnly {
		t.Fatalf("folder = %+v, want the single active folder fact", folderDoc.Folder)
	}

	// ④ 墓碑不进事实通道:单读命中墓碑行 typed NOT_FOUND(Manager 投影恒
	// Active 的契约不因单读腿裂缝)。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/folders/"+gone.UID, token)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("tombstone read: status %d body %s, want typed NOT_FOUND", rec.Code, rec.Body.String())
	}

	// ⑤ 缺席:未知空间 → NOT_FOUND(列表腿的空间存在性事实);未知 folder
	// → NOT_FOUND。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots/spc-absent/folders", token)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("absent root folders: status %d body %s, want typed NOT_FOUND", rec.Code, rec.Body.String())
	}
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/folders/shf-absent", token)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("absent folder read: status %d body %s, want typed NOT_FOUND", rec.Code, rec.Body.String())
	}

	// ⑥ 门 401 形态:缺头/错值 → typed UNAUTHORIZED,消息逐字钉(serviceface.go
	// 的门文案——Manager 通道把信封 code 透传,401 形态漂移即红)。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots", "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") ||
		!strings.Contains(rec.Body.String(), "a valid service token is required") {
		t.Fatalf("missing token: status %d body %s, want the pinned 401 envelope", rec.Code, rec.Body.String())
	}
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/service/sharing/roots", "wrong-token")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
		t.Fatalf("wrong token: status %d body %s, want the pinned 401 envelope", rec.Code, rec.Body.String())
	}

	// ⑦ 方法分派:读面的 POST 落 405(精确 method+path 分派,未注册方法
	// 拒绝——写动词不因读腿存在而获得服务门内的入口)。
	rec = foldersWireRequest(t, h, http.MethodPost, "/api/v1/service/sharing/roots", token)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post to roots read: status %d body %s, want 405", rec.Code, rec.Body.String())
	}

	// ⑧ 前缀分派边界:protocol-access(storage sharing overlay 的读面)与
	// storage 台账子树不受本 overlay 截留,原样落内层桩。
	before := innerHits
	for _, p := range []string{"/api/v1/service/sharing/protocol-access", "/api/v1/service/storage/spaces"} {
		rec = foldersWireRequest(t, h, http.MethodGet, p, token)
		if rec.Code != http.StatusOK || rec.Body.String() != "inner" {
			t.Fatalf("prefix %s: status %d body %q, want the inner face (delegation must stay intact)", p, rec.Code, rec.Body.String())
		}
	}
	if innerHits != before+2 {
		t.Fatalf("inner hits = %d, want %d (both delegated requests must reach the inner face)", innerHits, before+2)
	}

	// ⑨ 会话面零变化钉(边界的另一半):/api/v1/roots 族不在本面也不在
	// 服务门内——无令牌的会话面请求落 overlay 之外(本桩组合不含会话路由,
	// 委托链尽头答 inner 即说明 roots 族没有被服务门收编)。
	rec = foldersWireRequest(t, h, http.MethodGet, "/api/v1/roots", token)
	if rec.Body.String() != "inner" {
		t.Fatalf("session face /api/v1/roots must stay outside the service namespace (got %q); the admin face is not this face's business", rec.Body.String())
	}
}
