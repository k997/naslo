package contentcore

// trash_folders_authz_test.go — trash/folders 解析读的逐主体过滤矩阵端到端
// 钉测(naslo-atbqu,35lga 裁决票 A):会话门下,普通用户只见「自己有有效
// Storage 授权且已启用回收站」的空间的启用目录;无授权空间 typed
// PERMISSION_DENIED(现有拒绝族原词)、未知空间 typed NOT_FOUND;未启用
// 回收站的 folder 不出现;停用后诚实消失(空集 [] 不是错误);admin 拿全
// 集;授权主体能沿枚举出的 folderUid 完成非管理员入站 submit(裁决验收
// 「能枚举并 submit」)。真实装配(完整迁移链 sqlite、真实授权求值、真实
// trash 域)。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// createCoreFolder 走 admin 面在空间里建共享目录(roots/{uid}/folders
// 族,本票不改其语义),回 folder uid。
func createCoreFolder(t *testing.T, h http.Handler, admin []*http.Cookie, rootUID, name, path string) string {
	t.Helper()
	rec := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/folders",
		fmt.Sprintf(`{"name":%q,"path":%q}`, name, path), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create folder %s: status %d body %s", name, rec.Code, rec.Body.String())
	}
	var view api.FolderView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" {
		t.Fatalf("create folder %s: no uid in %s", name, rec.Body.String())
	}
	return view.UID
}

// enableCoreTrash / disableCoreTrash 走生产策略写面(naslo-7pn admin 门,
// admin 会话驱动)。
func enableCoreTrash(t *testing.T, h http.Handler, admin []*http.Cookie, folderUID, spaceUID string) {
	t.Helper()
	rec := doCore(t, h, http.MethodPut, "/api/v1/files/trash/policies/"+folderUID,
		fmt.Sprintf(`{"spaceUid":%q}`, spaceUID), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable trash on %s: status %d body %s", folderUID, rec.Code, rec.Body.String())
	}
}

func disableCoreTrash(t *testing.T, h http.Handler, admin []*http.Cookie, folderUID string) {
	t.Helper()
	rec := doCore(t, h, http.MethodDelete, "/api/v1/files/trash/policies/"+folderUID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable trash on %s: status %d body %s", folderUID, rec.Code, rec.Body.String())
	}
}

func TestTrashFoldersResolvePerSubject(t *testing.T) {
	asm, dir := assembleCore(t)
	h := asm.Handler
	admin := coreWizard(t, asm)

	// 两个空间:A 授给 bob,B 独享。
	mkDir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rootA := registerRoot(t, h, admin, "trash-a", mkDir("trash-a"))
	rootB := registerRoot(t, h, admin, "trash-b", mkDir("trash-b"))

	// A 上两个目录:一个启用回收站、一个不启用;B 上一个启用。
	folderA := createCoreFolder(t, h, admin, rootA, "docs-a", "docs")
	folderPlain := createCoreFolder(t, h, admin, rootA, "plain-a", "plain")
	folderB := createCoreFolder(t, h, admin, rootB, "docs-b", "docs")
	enableCoreTrash(t, h, admin, folderA, rootA)
	enableCoreTrash(t, h, admin, folderB, rootB)

	bobUID, bob := createCoreUser(t, h, admin, "bob")

	// (1) 无授权:typed PERMISSION_DENIED,现有拒绝族原词
	// (AuthorizeStorageRW 的词形,词形逐字钉)。
	rec := doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId="+rootA, "", bob)
	requireCoreCode(t, rec, http.StatusForbidden, errs.CodePermissionDenied)
	if env := decodeCoreError(t, rec); !strings.Contains(env.Message, "holds no storage grant covering space") {
		t.Fatalf("unauthorized refusal = %+v", env)
	}

	// (2) 未知空间:typed NOT_FOUND(空间存在性与授权同一门链)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId=spc-absent000000000001", "", bob)
	requireCoreCode(t, rec, http.StatusNotFound, errs.CodeNotFound)

	// (3) 授权 A:只见 A 的启用目录;未启用的 plain-a 与 B 的 docs-b 都
	// 不出现(条目投影与 roots/{uid}/folders 同形)。
	grantRoot(t, h, admin, rootA, bobUID)
	rec = doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId="+rootA, "", bob)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob folders: status %d body %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, folderA) ||
		strings.Contains(body, folderPlain) || strings.Contains(body, folderB) {
		t.Fatalf("bob folders body = %s, want only the enabled folder of the granted root", body)
	}

	// (4) B 未授权:403(A 的授权不跨空间)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId="+rootB, "", bob)
	requireCoreCode(t, rec, http.StatusForbidden, errs.CodePermissionDenied)

	// (5) 缺 rootId:422 形状门(Surface 零接触的形状拒绝)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders", "", bob)
	requireCoreCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)

	// (6) admin 拿全集(EffectiveStorageRW 的 admin 腿 = 全部有绑定空间)。
	for _, tc := range []struct{ root, folder string }{{rootA, folderA}, {rootB, folderB}} {
		rec := doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId="+tc.root, "", admin)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.folder) {
			t.Fatalf("admin folders (root %s): status %d body %s", tc.root, rec.Code, rec.Body.String())
		}
	}

	// (7) 停用后诚实消失:空集 [] 是答案,不是错误。
	disableCoreTrash(t, h, admin, folderA)
	rec = doCore(t, h, http.MethodGet, "/api/v1/files/trash/folders?rootId="+rootA, "", bob)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"folders":[]`) {
		t.Fatalf("disabled folder must leave the enumeration: status %d body %s", rec.Code, rec.Body.String())
	}

	// (8) 重新启用后,授权主体沿枚举出的 folderUid 完成非管理员入站
	// submit(裁决验收):上传 → submit 200 ACTIVE,账本行逐字段核对。
	enableCoreTrash(t, h, admin, folderA, rootA)
	tusUpload(t, h, bob, rootA, "hello.txt", []byte("bob's payload\n"))
	recSubmit := doCore(t, h, http.MethodPost, "/api/v1/files/trash/submit",
		fmt.Sprintf(`{"folderUid":%q,"rootId":%q,"path":"hello.txt"}`, folderA, rootA), bob)
	if recSubmit.Code != http.StatusOK {
		t.Fatalf("bob trash submit: status %d body %s", recSubmit.Code, recSubmit.Body.String())
	}
	var entry api.TrashEntryView
	if err := json.Unmarshal(recSubmit.Body.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.State != "ACTIVE" || entry.FolderUID != folderA || entry.RootID != rootA ||
		entry.OriginRel != "hello.txt" || entry.Principal != bobUID {
		t.Fatalf("bob trash submit view = %+v", entry)
	}
}
