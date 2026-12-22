package contentcore

// servicecredentials_folder_test.go — 协议面授权行派生的文件夹维度钉测
// (naslo-0fohz;protocolAccessRows 的 &folder= 参数路径):
//   - 逐文件夹隔离:同一空间两 folder、同一主体不同 RW/RO 覆盖 → 两份
//     行集互不串染;
//   - RO 流转:空间 RW 主体被 RO 覆盖收窄;仅 folder RO 主体(无空间授
//     权)在该 folder 发射 RO、在他处不可见;
//   - admin 在 folder 路径恒 RW;空间路径(无 folder 参数)行为零变化
//     (行恒 RW 的回归钉);
//   - 协议账户可作 folder 覆盖主体;folder 缺席 typed NOT_FOUND。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// mustFolderOnSpace 在空间上创建一个 Active folder(覆盖行的宿主)。
func mustFolderOnSpace(t *testing.T, db *sqlite.DB, spaceUID, name, path string) sharing.Folder {
	t.Helper()
	f, err := sharing.CreateFolder(context.Background(), db, sharing.FolderSpec{
		Name: name, SpaceUID: spaceUID, Path: path,
	})
	if err != nil {
		t.Fatalf("create folder %q: %v", name, err)
	}
	return f
}

// mustFolderGrant 是 storage.SetFolderGrant 的 must 形状(覆盖行种子)。
func mustFolderGrantSeed(t *testing.T, db *sqlite.DB, folderUID, subject, access string) {
	t.Helper()
	if _, err := storage.SetFolderGrant(context.Background(), db, folderUID, subject, access, "test"); err != nil {
		t.Fatalf("set folder grant %s=%s on %s: %v", subject, access, folderUID, err)
	}
}

// folderRowsViaFace 是 folder 维度查询的 must 形状(带 folder 参数走派生
// 读面,行集按 username 索引)。
func folderRowsViaFace(t *testing.T, face http.Handler, spaceUID, folderUID, protocol string) map[string]string {
	t.Helper()
	rows := accessRowsViaFace(t, face,
		"/api/v1/service/sharing/protocol-access?space="+spaceUID+"&folder="+folderUID+"&protocol="+protocol)
	got := make(map[string]string, len(rows))
	for _, r := range rows {
		got[r.Username] = r.Access
	}
	return got
}

// TestServiceSharingFolderAccessDerivation:文件夹维度派生的核心三形状。
func TestServiceSharingFolderAccessDerivation(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	movies := mustFolderOnSpace(t, db, space.UID, "movies", "movies")
	docs := mustFolderOnSpace(t, db, space.UID, "docs", "docs")

	admin := mustAdmin(t, db, "boss")
	spaceRW := mustUser(t, db, "space-rw")
	mustGrant(t, db, space.UID, spaceRW.UID)
	narrowed := mustUser(t, db, "narrowed-user")
	mustGrant(t, db, space.UID, narrowed.UID)
	overrideOnly := mustUser(t, db, "override-only")
	ungranted := mustUser(t, db, "unlucky-user")
	// 协议账户:folder 覆盖的合法主体(供给事实不进 folder 行——发射集
	// 由覆盖行决定,与空间级「无供给不发射」同一门)。
	bot := mustProtocolAccount(t, db, "media-bot", 4101, 4101)
	if err := identity.RecordProtocolCredential(ctx, db, bot.UID, identity.ProtocolSMB); err != nil {
		t.Fatalf("record protocol credential: %v", err)
	}

	// 覆盖行:空间 RW 主体在 movies 被 RO 收窄;override-only 主体在 movies
	// 独得 RW(无空间授权);协议账户在 docs 得 RO。
	mustFolderGrantSeed(t, db, movies.UID, narrowed.UID, "RO")
	mustFolderGrantSeed(t, db, movies.UID, overrideOnly.UID, "RW")
	mustFolderGrantSeed(t, db, docs.UID, bot.UID, "RO")

	face := newServiceSharingFace(db)
	moviesRows := folderRowsViaFace(t, face, space.UID, movies.UID, "SMB")
	if moviesRows[admin.Name] != "RW" {
		t.Fatalf("admin on folder = %q, want RW (admin is a global right, never narrowed)", moviesRows[admin.Name])
	}
	if moviesRows[spaceRW.Name] != "RW" {
		t.Fatalf("space-RW user without override = %q, want RW via the space base", moviesRows[spaceRW.Name])
	}
	if moviesRows[narrowed.Name] != "RO" {
		t.Fatalf("RO-overridden user = %q, want the override to narrow the space base", moviesRows[narrowed.Name])
	}
	if moviesRows[overrideOnly.Name] != "RW" {
		t.Fatalf("override-only user = %q, want RW via the folder override alone", moviesRows[overrideOnly.Name])
	}
	if _, ok := moviesRows[ungranted.Name]; ok {
		t.Fatalf("ungranted user emitted on %v: absence refuses (no DENY)", moviesRows)
	}
	if _, ok := moviesRows[bot.Name]; ok {
		t.Fatalf("protocol account without a folder override emitted on movies (%v): the override is the only axis there", moviesRows)
	}

	// 同空间第二 folder:覆盖不串染(override-only 在 docs 不可见;协议账
	// 户在 docs 是 RO;space-rw 在 docs 仍是 RW 底座)。
	docsRows := folderRowsViaFace(t, face, space.UID, docs.UID, "SMB")
	if _, ok := docsRows[overrideOnly.Name]; ok {
		t.Fatalf("movies override leaked into docs (%v): folder grants do not propagate", docsRows)
	}
	if docsRows[bot.Name] != "RO" {
		t.Fatalf("protocol account on docs = %q, want RO via its override", docsRows[bot.Name])
	}
	if docsRows[spaceRW.Name] != "RW" {
		t.Fatalf("space-RW user on docs = %q, want RW via the space base", docsRows[spaceRW.Name])
	}

	// 空间路径回归:同一 face 无 folder 参数的查询行为零变化(行恒 RW,
	// 空间授权 ∪ admin;覆盖行不参与空间级派生)。
	spaceRows := accessRowsViaFace(t, face, "/api/v1/service/sharing/protocol-access?space="+space.UID+"&protocol=SMB")
	spaceGot := map[string]string{}
	for _, r := range spaceRows {
		spaceGot[r.Username] = r.Access
		if r.Access != "RW" {
			t.Fatalf("space-level row %s carries %q, want RW (the space path is unchanged)", r.Username, r.Access)
		}
	}
	for _, want := range []string{admin.Name, spaceRW.Name, narrowed.Name} {
		if _, ok := spaceGot[want]; !ok {
			t.Fatalf("space-level rows %v missing %s", spaceGot, want)
		}
	}
	if _, ok := spaceGot[overrideOnly.Name]; ok {
		t.Fatalf("folder-only subject %s emitted on the space level (%v): overrides are folder-scoped", overrideOnly.Name, spaceGot)
	}
	if _, ok := spaceGot[bot.Name]; ok {
		t.Fatalf("unsupplied-on-SMB protocol account semantics changed on the space path (%v)", spaceGot)
	}
}

// folder 维度的 typed 缺席:folder 不存在 → NOT_FOUND 逐字透传(事实通
// 道不造空集)。
func TestServiceSharingFolderAccessRefusesMissingFolder(t *testing.T) {
	db := mustOpenCoreDB(t)
	space := mustSpace(t, db, "vault", "/srv/vault")
	face := newServiceSharingFace(db)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/service/sharing/protocol-access?space="+space.UID+"&folder=shf-missing0000000001&protocol=SMB", nil)
	face.ServeHTTP(rec, req)
	if rec.Code != errs.CodeNotFound.HTTPStatus() || !strings.Contains(rec.Body.String(), "NOT_FOUND") {
		t.Fatalf("missing folder query: status %d body %s, want the typed NOT_FOUND passthrough", rec.Code, rec.Body.String())
	}
}
