//go:build linux

package api

// files_test.go — Files 读 API 钉测(naslo-d9x.3)。
//
// 网关是 internal/domain/files 真 datapath(OpenRoot 钉扎 + 逐段 openat)
// 之上的装配适配器(与 cmd/nasd 将安装的适配器同形状)——测试跑真临时目录、
// 真 dev/ino,不 mock 文件系统。
//
// 旧仓场景移植映射:
//
//	NX-0446(0995540,objectToken 比较轴错位;object_token_binding_test.go 五腿)
//	  腿1 stat→read 流式绑定对象(整体 + 单 Range)   → TestNX0446StatTokenReadsBoundObject
//	  腿2 对象被替换(新 inode)后旧 token 拒 410      → TestNX0446StaleTokenRefusedOnInodeReplacement
//	  腿3 同 inode 原地改写=新版本(naslo-hgxs 重锚:  → TestNX0446SameInodeRewriteBreaksStaleToken
//	    token 绑版本,旧 token 410,新观察续读)
//	  腿4 异物 token 拒(路径轴)                     → TestNX0446ForeignTokenRefused
//	  腿5 IssueLink(下载链接签发)——d9x.3 范围外
//	    (读 API 只有 list/stat/read;链接子系统尚未移植),比较轴
//	    "stat 轴/打开句柄轴" 已由腿 1-4 钉死。
//	NX-0388(0d03023/0b30a78,分页代际失配;list_pagination_test.go)
//	  ① 页窗口成本(域层 fstat 计数)               → files/datapath_test.go TestListStatsOnlyWindow
//	  ② 续页绑定代际:根重注册/目录被替换 → RESCAN  → TestNX0388RescanOnRootRebind /
//	                                                   TestNX0388RescanOnDirectoryReplacement
//	  ② 精确覆盖(不漏不重、cursor 不透明)          → TestNX0388PageWalkCoversExactly
//	  ③ 不可兑现 cursor(伪造/垃圾/异目录)同一 410  → TestNX0388TamperedForeignGarbageCursorAll410
//	  (旧仓对伪造 token 答 SCHEMA_INVALID、对失配答 RESCAN;
//	  naslo 裁决:客户端对二者动作相同(全量重扫),wire 上统一
//	  410 RESCAN,原因进 details.reason,单一回答形状。)
//	  嵌套挂载注入红测(域层)                       → files/datapath_test.go TestNestedMountDevSwitchRefused

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const filesTestSession = "files-session-token"

type filesStubSessions struct{}

func (filesStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == filesTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "files-test: invalid session")
}

// filesStubGateway is the assembly-adapter shape (cmd/nasd will wire the
// same mapping): domain roots behind the FileGateway port, typed refusals
// forwarded verbatim.
type filesStubGateway struct {
	roots map[string]*files.Root
}

func (g filesStubGateway) StatObject(_ context.Context, rootID, rel string) (ObjectInfo, ObjectIdentity, error) {
	root, ok := g.roots[rootID]
	if !ok {
		return ObjectInfo{}, ObjectIdentity{}, errs.E(errs.CodeNotFound, "files-test: root not registered", "rootId", rootID)
	}
	info, present, err := root.Stat(rel)
	if err != nil {
		return ObjectInfo{}, ObjectIdentity{}, err
	}
	if !present {
		return ObjectInfo{}, ObjectIdentity{}, errs.E(errs.CodeNotFound,
			"files: object does not exist", "path", rel)
	}
	return ObjectInfo{Name: info.Name, IsDir: info.IsDir, Size: info.Size,
			ModTime: jsonx.FormatTime(info.ModTime), MtimeNs: info.Identity.MtimeNs},
		ObjectIdentity{Dev: info.Identity.Dev, Ino: info.Identity.Ino}, nil
}

func (g filesStubGateway) OpenObject(_ context.Context, rootID, rel string) (ObjectHandle, error) {
	root, ok := g.roots[rootID]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "files-test: root not registered", "rootId", rootID)
	}
	h, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	// openHandle adapts *files.FileHandle to ObjectHandle: Identity() is
	// the fstat of the OPENED fd (the comparison axis).
	return openHandle{h}, nil
}

// filesStubRootsSource is the roots enumeration stub (the transport half of
// the assembly's EffectiveStorageRW projection; the judgment itself is pinned
// at the wiring level — cmd/nasd files_storage_roots_wiring_test.go).
type filesStubRootsSource struct{ entries []FilesRootEntry }

func (s filesStubRootsSource) ListRoots(context.Context, string) ([]FilesRootEntry, error) {
	return s.entries, nil
}

func (g filesStubGateway) ListDir(_ context.Context, rootID, rel, after string, limit int) ([]DirEntry, string, bool, ObjectIdentity, error) {
	root, ok := g.roots[rootID]
	if !ok {
		return nil, "", false, ObjectIdentity{}, errs.E(errs.CodeNotFound, "files-test: root not registered", "rootId", rootID)
	}
	page, dirID, err := root.ListDir(rel, after, limit)
	if err != nil {
		return nil, "", false, ObjectIdentity{}, err
	}
	out := make([]DirEntry, 0, len(page.Entries))
	for _, e := range page.Entries {
		out = append(out, DirEntry{
			Name: e.Name, IsDir: e.IsDir, Size: e.Size,
			ModTime: jsonx.FormatTime(e.ModTime),
			Dev:     e.Identity.Dev, Ino: e.Identity.Ino,
			MtimeNs: e.Identity.MtimeNs,
		})
	}
	return out, page.NextAfter, page.Complete,
		ObjectIdentity{Dev: dirID.Dev, Ino: dirID.Ino}, nil
}

// openHandle adapts *files.FileHandle to ObjectHandle (identity of the
// OPENED fd — the comparison axis the whole file exists to pin; Observe
// projects the full version evidence the download face rechecks).
type openHandle struct{ h *files.FileHandle }

func (o openHandle) ReadAt(p []byte, off int64) (int, error) { return o.h.ReadAt(p, off) }
func (o openHandle) Identity() ObjectIdentity {
	id := o.h.Identity()
	return ObjectIdentity{Dev: id.Dev, Ino: id.Ino}
}
func (o openHandle) Observe() (ObjectVersion, error) {
	id, _, err := o.h.Observe()
	if err != nil {
		return ObjectVersion{}, err
	}
	return ObjectVersion{Dev: id.Dev, Ino: id.Ino, MtimeNs: id.MtimeNs, Size: id.Size}, nil
}
func (o openHandle) Size() (int64, error) { return o.h.Size() }
func (o openHandle) Close() error         { return o.h.Close() }

var _ ObjectHandle = openHandle{}

type filesClock struct{ t time.Time }

func (c *filesClock) Now() time.Time          { return c.t }
func (c *filesClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type filesEnv struct {
	t       *testing.T
	dir     string
	gateway filesStubGateway
	clock   *filesClock
	preview *filesStubPreview
	auth    *filesStubReadAuth
	svc     *FilesService
	handler http.Handler
}

func writeKeyFile(t *testing.T, mode os.FileMode) string {
	t.Helper()
	key := filepath.Join(t.TempDir(), "files.key")
	secret := "naslo-test-files-token-key-32-bytes!!"
	if err := os.WriteFile(key, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	if mode != 0o600 {
		if err := os.Chmod(key, mode); err != nil {
			t.Fatal(err)
		}
	}
	return key
}

func newFilesEnv(t *testing.T) *filesEnv {
	t.Helper()
	dir := t.TempDir()
	root, err := files.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	clock := &filesClock{t: time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)}
	gw := filesStubGateway{roots: map[string]*files.Root{"sp1": root}}
	preview := newFilesStubPreview()
	auth := &filesStubReadAuth{}
	svc, err := NewFilesService(FilesDeps{
		Gateway:        gw,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            clock.Now,
		Preview:        preview,
		ReadAuthorizer: auth,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	return &filesEnv{t: t, dir: dir, gateway: gw, clock: clock, preview: preview, auth: auth,
		svc: svc, handler: svc.Handler()}
}

func (e *filesEnv) write(t *testing.T, rel, content string) {
	e.t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// post issues one files POST with the test session (cookie "" = anonymous).
func (e *filesEnv) post(path string, body map[string]any, cookie string) *httptest.ResponseRecorder {
	e.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", path, strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *filesEnv) sess() string { return filesTestSession }

// --- session + root registration ---------------------------------------------

func TestFilesRequireSessionAndRegisteredRoot(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")

	rec := e.post("/api/v1/files/list", map[string]any{"rootId": "sp1", "path": "docs"}, "")
	if rec.Code != http.StatusUnauthorized || decodeEnvelope(t, rec).Code != errs.CodeUnauthorized {
		t.Fatalf("unauthenticated list = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	// Unaddressable root: the api layer holds no registration table
	// (naslo-oivm.2) — the typed 404 for a non-space id is the assembly
	// authorizer's answer (here: the stub gateway's same 404 word shape).
	rec = e.post("/api/v1/files/list", map[string]any{"rootId": "ghost", "path": ""}, e.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unaddressable root = %d", rec.Code)
	}
	// Virtual aggregate root: listable only — every verb is a typed 403
	// before any authorization or gateway open (requireRoot word gate).
	for _, route := range []string{"/api/v1/files/list", "/api/v1/files/stat", "/api/v1/files/read", "/api/v1/files/preview", "/api/v1/files/thumbnail"} {
		body := map[string]any{"rootId": FilesVirtualRootID}
		if route != "/api/v1/files/list" {
			body["path"] = "docs/a.txt"
		}
		rec = e.post(route, body, e.sess())
		if rec.Code != http.StatusForbidden || decodeEnvelope(t, rec).Code != errs.CodePermissionDenied {
			t.Fatalf("virtual root %s = %d %v, want 403 PERMISSION_DENIED", route, rec.Code, decodeEnvelope(t, rec))
		}
	}
	// (extract-on-virtual is pinned where the extract route is wired:
	// cmd/nasd files_storage_roots_wiring_test.go.)
	// GET (wrong method) on every registered path: 405.
	rec = httptest.NewRecorder()
	e.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/files/stat", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET stat = %d, want 405", rec.Code)
	}
}

func TestFilesPathAndNamespaceValidation(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	e.write(t, ".zfs/snap/secret", "s")
	e.write(t, "snapshot/old", "s")
	e.write(t, ".naslo-staging/part.bin", "s")

	for _, p := range []string{"../escape", "/etc/passwd", "docs/../../x", "a//b", "a/./b", "docs/", "..", "snapshot", "docs/.zfs/x", "docs/.naslo-staging/x"} {
		rec := e.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": p}, e.sess())
		if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
			t.Fatalf("stat %q = %d %v, want 422 SCHEMA_INVALID", p, rec.Code, decodeEnvelope(t, rec))
		}
	}
	// The root is addressable; reserved entries are invisible in listings.
	rec := e.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": ""}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("stat(root) = %d", rec.Code)
	}
	rec = e.post("/api/v1/files/list", map[string]any{"rootId": "sp1", "path": ""}, e.sess())
	var out struct {
		Entries []struct {
			Name string `json:"name"`
		} `json:"entries"`
		Complete bool `json:"complete"`
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("list(root) = %d", rec.Code)
	}
	decodeBody(t, rec, &out)
	if !out.Complete {
		t.Fatal("root listing at limit default must be complete")
	}
	for _, en := range out.Entries {
		if en.Name == ".zfs" || en.Name == "snapshot" || en.Name == ".naslo-staging" {
			t.Fatalf("listing exposed reserved namespace %q", en.Name)
		}
	}
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
}

// --- NX-0446: comparison axis = opened handle --------------------------------

func statTokenOf(t *testing.T, e *filesEnv, path string) string {
	t.Helper()
	rec := e.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": path}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("stat %q = %d: %s", path, rec.Code, rec.Body.String())
	}
	var out struct {
		ObjectToken string `json:"objectToken"`
	}
	decodeBody(t, rec, &out)
	if out.ObjectToken == "" {
		t.Fatalf("stat %q issued no objectToken", path)
	}
	return out.ObjectToken
}

func readWith(t *testing.T, e *filesEnv, path, token, rng string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"rootId": "sp1", "path": path}
	if token != "" {
		body["objectToken"] = token
	}
	if rng != "" {
		body["range"] = rng
	}
	return e.post("/api/v1/files/read", body, e.sess())
}

// NX0446 leg 1 (red pre-fix: the parent-directory comparison refused EVERY
// token-bearing read — a directory is never its own child, so the documented
// stat→read flow was mechanically unreachable).
func TestNX0446StatTokenReadsBoundObject(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-bytes")
	e.write(t, "docs/b.txt", "beta-bytes")

	// stat→read: the token from a fresh observation streams its object.
	tok := statTokenOf(t, e, "docs/a.txt")
	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "alpha-bytes" {
		t.Fatalf("stat-token read = %d %q", rec.Code, rec.Body.String())
	}

	// list→read with the entry token (single range → 206).
	rec = e.post("/api/v1/files/list", map[string]any{"rootId": "sp1", "path": "docs"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Entries []struct {
			Name        string `json:"name"`
			ObjectToken string `json:"objectToken"`
		} `json:"entries"`
	}
	decodeBody(t, rec, &list)
	var bTok string
	for _, en := range list.Entries {
		if en.Name == "b.txt" {
			bTok = en.ObjectToken
		}
	}
	if bTok == "" {
		t.Fatal("list issued no token for b.txt")
	}
	rec = readWith(t, e, "docs/b.txt", bTok, "bytes=0-3")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "beta" {
		t.Fatalf("list-token range read = %d %q", rec.Code, rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 0-3/10" {
		t.Fatalf("Content-Range = %q", cr)
	}
}

// NX0446 leg 2: the object at the path is REPLACED (new inode) after the
// observation — the stale token refuses 410 OBJECT_DRIFTED and the
// replacement content never streams. (Pre-fix this "passed" only because
// every token was refused; it pins that the repair did not loosen it.)
func TestNX0446StaleTokenRefusedOnInodeReplacement(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-v1")
	tok := statTokenOf(t, e, "docs/a.txt")

	// Replace with a NEW inode: rename aside, create fresh at the path.
	if err := os.Rename(filepath.Join(e.dir, "docs/a.txt"), filepath.Join(e.dir, "docs/a.txt.old")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "docs/a.txt"), []byte("alpha-v2-EVIL"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectDrifted {
		t.Fatalf("stale-token read = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	if strings.Contains(rec.Body.String(), "alpha-v2-EVIL") {
		t.Fatalf("stale token streamed the REPLACED content: %s", rec.Body.String())
	}
}

// NX0446 leg 3 (naslo-hgxs re-anchor): an in-place rewrite keeps the INODE
// but changes the VERSION (size here; the mtime axis is pinned in
// files_download_version_test.go). The read face pins versions (§6.2 重新
// 开始而非拼接不同版本): the pre-rewrite token refuses OBJECT_DRIFTED and
// a fresh stat rebinds onto the rewritten bytes — the identity axis (legs
// 1/2/4) is untouched: replacement still refuses, an UNCHANGED object still
// streams under its token.
func TestNX0446SameInodeRewriteBreaksStaleToken(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-v1")
	tok := statTokenOf(t, e, "docs/a.txt")

	f, err := os.OpenFile(filepath.Join(e.dir, "docs/a.txt"), os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("alpha-rewritten"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectDrifted {
		t.Fatalf("same-inode rewrite + stale token = %d %v, want 410 OBJECT_DRIFTED",
			rec.Code, decodeEnvelope(t, rec))
	}
	fresh := statTokenOf(t, e, "docs/a.txt")
	rec = readWith(t, e, "docs/a.txt", fresh, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "alpha-rewritten" {
		t.Fatalf("fresh token after same-inode rewrite = %d %q", rec.Code, rec.Body.String())
	}
}

// NX0446 leg 4: a token observed for a DIFFERENT object cannot read another
// path (the claim's path+identity axis).
func TestNX0446ForeignTokenRefused(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	e.write(t, "docs/b.txt", "beta")
	bTok := statTokenOf(t, e, "docs/b.txt")

	rec := readWith(t, e, "docs/a.txt", bTok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectDrifted {
		t.Fatalf("foreign-token read = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

// --- NX-0388: pagination binds the generation it was issued under ------------

type listOut struct {
	Entries []struct {
		Name string `json:"name"`
	} `json:"entries"`
	NextCursor string `json:"nextCursor"`
	Complete   bool   `json:"complete"`
}

func TestNX0388PageWalkCoversExactly(t *testing.T) {
	e := newFilesEnv(t)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		e.write(t, "docs/"+n+".txt", n)
	}
	seen := map[string]int{}
	cursor := ""
	pages := 0
	for {
		rec := e.post("/api/v1/files/list", map[string]any{
			"rootId": "sp1", "path": "docs", "limit": 2, "cursor": cursor,
		}, e.sess())
		if rec.Code != http.StatusOK {
			t.Fatalf("page %d: %d %s", pages+1, rec.Code, rec.Body.String())
		}
		var out listOut
		decodeBody(t, rec, &out)
		for _, en := range out.Entries {
			seen[en.Name]++
		}
		pages++
		if out.Complete {
			if out.NextCursor != "" {
				t.Fatal("a Complete page must not carry a continuation cursor")
			}
			break
		}
		if out.NextCursor == "" {
			t.Fatal("an incomplete page must carry a continuation cursor")
		}
		if !strings.HasPrefix(out.NextCursor, "fcur1.") {
			t.Fatalf("cursor must stay opaque (server-signed, not a bare name), got %q", out.NextCursor)
		}
		cursor = out.NextCursor
		if pages > 10 {
			t.Fatal("walk did not terminate")
		}
	}
	if pages != 3 {
		t.Fatalf("5 entries at limit 2 must take 3 pages, took %d", pages)
	}
	for _, n := range []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"} {
		if seen[n] != 1 {
			t.Fatalf("entry %q seen %d times (want exactly 1)", n, seen[n])
		}
	}
	if len(seen) != 5 {
		t.Fatalf("unexpected extra entries: %v", seen)
	}
}

// NX0388 ② (root rebind): the assembly re-registers the root ID over a NEW
// directory (the storage re-bind/incarnation of the old shape). Replaying
// the page-1 cursor on the new generation refuses RESCAN_REQUIRED — pages
// are never stitched across generations.
func TestNX0388RescanOnRootRebind(t *testing.T) {
	e := newFilesEnv(t)
	for _, n := range []string{"a", "b", "c"} {
		e.write(t, "docs/"+n+".txt", n)
	}
	rec := e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "docs", "limit": 1,
	}, e.sess())
	var out listOut
	decodeBody(t, rec, &out)
	if rec.Code != http.StatusOK || out.NextCursor == "" {
		t.Fatalf("page 1 = %d %s", rec.Code, rec.Body.String())
	}

	// Re-bind: a fresh directory with the SAME layout registered under the
	// same ID (the storage re-bind/incarnation of the old shape).
	newDir := t.TempDir()
	for _, n := range []string{"a", "b", "c"} {
		if err := os.MkdirAll(filepath.Join(newDir, "docs"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(newDir, "docs", n+".txt"), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	newRoot, err := files.OpenRoot(newDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = newRoot.Close() })
	e.gateway.roots["sp1"] = newRoot

	rec = e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "docs", "limit": 1, "cursor": out.NextCursor,
	}, e.sess())
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeRescanRequired {
		t.Fatalf("cross-generation continuation = %d %v, want 410 RESCAN", rec.Code, decodeEnvelope(t, rec))
	}
}

// NX0388 ② (directory replacement): the paged directory is replaced mid-walk
// (same path, different dev/ino). The continuation refuses RESCAN_REQUIRED.
// The old directory is renamed aside first so the replacement cannot reuse
// the pinned inode.
func TestNX0388RescanOnDirectoryReplacement(t *testing.T) {
	e := newFilesEnv(t)
	for _, n := range []string{"a", "b", "c"} {
		e.write(t, "docs/"+n+".txt", n)
	}
	rec := e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "docs", "limit": 1,
	}, e.sess())
	var out listOut
	decodeBody(t, rec, &out)
	if rec.Code != http.StatusOK || out.NextCursor == "" {
		t.Fatalf("page 1 = %d %s", rec.Code, rec.Body.String())
	}
	if err := os.Rename(filepath.Join(e.dir, "docs"), filepath.Join(e.dir, "docs-aside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(e.dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec = e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "docs", "limit": 1, "cursor": out.NextCursor,
	}, e.sess())
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeRescanRequired {
		t.Fatalf("continuation across a directory replacement = %d %v, want 410 RESCAN", rec.Code, decodeEnvelope(t, rec))
	}
}

// NX0388 ③: every cursor the server cannot honor answers the SAME 410
// RESCAN_REQUIRED — HMAC-tampered (acceptance: 篡改 → 410), a foreign
// directory's cursor, and garbage. A full rescan from page 1 is the legal
// client path in every case.
func TestNX0388TamperedForeignGarbageCursorAll410(t *testing.T) {
	e := newFilesEnv(t)
	for _, n := range []string{"a", "b", "c"} {
		e.write(t, "docs/"+n+".txt", n)
	}
	e.write(t, "other/x.txt", "x")
	rec := e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "docs", "limit": 1,
	}, e.sess())
	var out listOut
	decodeBody(t, rec, &out)
	tok := out.NextCursor
	if tok == "" {
		t.Fatal("page 1 must carry a continuation cursor")
	}

	// HMAC tamper: flip the FIRST character of the MAC segment. (The LAST
	// character of a base64 string carries decoder-discarded padding bits,
	// so flipping it can decode byte-identically — the tamper must hit a
	// significant bit to be a real forgery attempt.)
	parts := strings.Split(strings.TrimPrefix(tok, "fcur1."), ".")
	if len(parts) != 2 {
		t.Fatalf("cursor shape: %q", tok)
	}
	mac := []byte(parts[1])
	if mac[0] == 'A' {
		mac[0] = 'B'
	} else {
		mac[0] = 'A'
	}
	tampered := "fcur1." + parts[0] + "." + string(mac)

	cases := map[string]string{
		"tampered":   tampered,
		"bare-name":  "a.txt",
		"not-base64": "fcur1.not-base64..",
		"garbage":    "totally-bogus",
		"truncated":  strings.TrimPrefix(tok, "fcur1.")[:10],
	}
	for name, cursor := range cases {
		rec := e.post("/api/v1/files/list", map[string]any{
			"rootId": "sp1", "path": "docs", "limit": 2, "cursor": cursor,
		}, e.sess())
		if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeRescanRequired {
			t.Fatalf("cursor %q: = %d %v, want 410 RESCAN", name, rec.Code, decodeEnvelope(t, rec))
		}
	}

	// Foreign directory: the docs cursor replayed on "other" → 410 RESCAN
	// (the naslo single-answer shape; the old repo answered 422 — a client
	// cannot act on anything but a rescan either way).
	rec = e.post("/api/v1/files/list", map[string]any{
		"rootId": "sp1", "path": "other", "limit": 2, "cursor": tok,
	}, e.sess())
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeRescanRequired {
		t.Fatalf("foreign-directory cursor = %d %v, want 410 RESCAN", rec.Code, decodeEnvelope(t, rec))
	}
}

// --- Range semantics: 206 single / 416 unsatisfiable / 200 full fallback -----

func TestRangeSingleSatisfiable206(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-bytes") // size 11
	tok := statTokenOf(t, e, "docs/a.txt")

	for _, tc := range []struct {
		spec, body, cr string
	}{
		{"bytes=1-3", "lph", "bytes 1-3/11"},
		{"bytes=5-", "-bytes", "bytes 5-10/11"},
		{"bytes=-2", "es", "bytes 9-10/11"},
		{"bytes=2-100", "pha-bytes", "bytes 2-10/11"}, // end clamped to size
	} {
		rec := readWith(t, e, "docs/a.txt", tok, tc.spec)
		if rec.Code != http.StatusPartialContent {
			t.Fatalf("range %q = %d, want 206", tc.spec, rec.Code)
		}
		if rec.Body.String() != tc.body {
			t.Fatalf("range %q body = %q, want %q", tc.spec, rec.Body.String(), tc.body)
		}
		if cr := rec.Header().Get("Content-Range"); cr != tc.cr {
			t.Fatalf("range %q Content-Range = %q, want %q", tc.spec, cr, tc.cr)
		}
		if cl := rec.Header().Get("Content-Length"); cl != "3" && tc.spec == "bytes=1-3" {
			t.Fatalf("range %q Content-Length = %q", tc.spec, cl)
		}
		if ar := rec.Header().Get("Accept-Ranges"); ar != "bytes" {
			t.Fatalf("Accept-Ranges = %q", ar)
		}
	}
	// Whole-file read with NO range: 200 full body, no Content-Range.
	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "alpha-bytes" {
		t.Fatalf("full read = %d %q", rec.Code, rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Fatalf("full read must not carry Content-Range, got %q", cr)
	}
}

func TestRangeUnsatisfiable416(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-bytes") // size 11
	rec := readWith(t, e, "docs/a.txt", "", "bytes=11-20")
	if rec.Code != http.StatusRequestedRangeNotSatisfiable ||
		decodeEnvelope(t, rec).Code != CodeRangeNotSatisfiable {
		t.Fatalf("start beyond size = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes */11" {
		t.Fatalf("416 Content-Range = %q, want bytes */11", cr)
	}
	rec = readWith(t, e, "docs/a.txt", "", "bytes=11-")
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("open-ended start at size = %d", rec.Code)
	}
}

func TestRangeMultiFallsBackToFullRead200(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-bytes")
	rec := readWith(t, e, "docs/a.txt", "", "bytes=0-1,3-4")
	if rec.Code != http.StatusOK {
		t.Fatalf("multi-part range = %d, want full 200", rec.Code)
	}
	if rec.Body.String() != "alpha-bytes" {
		t.Fatalf("multi-part fallback body = %q, want the whole object", rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Fatalf("200 fallback must not carry Content-Range, got %q", cr)
	}
}

func TestRangeMalformed422(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha-bytes")
	for _, spec := range []string{"items=0-1", "bytes=5-2", "bytes=abc", "bytes=-0", "0-1"} {
		rec := readWith(t, e, "docs/a.txt", "", spec)
		if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
			t.Fatalf("range %q = %d %v, want 422 SCHEMA_INVALID", spec, rec.Code, decodeEnvelope(t, rec))
		}
	}
}

func TestRangeEmptyFile(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/empty.txt", "")
	rec := readWith(t, e, "docs/empty.txt", "", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "" {
		t.Fatalf("full read of empty file = %d %q", rec.Code, rec.Body.String())
	}
	rec = readWith(t, e, "docs/empty.txt", "", "bytes=0-0")
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("range on empty file = %d, want 416", rec.Code)
	}
}

func TestReadStreamsLargeBodyBounded(t *testing.T) {
	e := newFilesEnv(t)
	content := strings.Repeat("0123456789abcdef", 1<<16) // 1 MiB
	e.write(t, "big.bin", content)
	tok := statTokenOf(t, e, "big.bin")
	rec := readWith(t, e, "big.bin", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("large read = %d", rec.Code)
	}
	if rec.Body.Len() != len(content) {
		t.Fatalf("streamed %d bytes, want %d", rec.Body.Len(), len(content))
	}
}

// --- objectToken lifecycle: ISSUED → (expiry | GONE | DRIFT) ----------------

func TestObjectTokenExpires(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	tok := statTokenOf(t, e, "docs/a.txt")

	e.clock.advance(11 * time.Minute) // default TTL 10 minutes
	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectTokenExpired {
		t.Fatalf("expired token = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	rec = e.post("/api/v1/files/stat", map[string]any{"rootId": "sp1", "path": "docs/a.txt", "objectToken": tok}, e.sess())
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectTokenExpired {
		t.Fatalf("expired token on stat = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

func TestObjectGoneDistinctFromDrift(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	tok := statTokenOf(t, e, "docs/a.txt")
	if err := os.Remove(filepath.Join(e.dir, "docs/a.txt")); err != nil {
		t.Fatal(err)
	}
	rec := readWith(t, e, "docs/a.txt", tok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectGone {
		t.Fatalf("removed object = %d %v, want 410 OBJECT_GONE", rec.Code, decodeEnvelope(t, rec))
	}
	// Path addressing WITHOUT a token keeps the plain NOT_FOUND shape (the
	// token lifecycle is a distinct axis).
	rec = readWith(t, e, "docs/a.txt", "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("tokenless read of missing object = %d, want 404", rec.Code)
	}
}

func TestObjectTokenNonceUnforgeable(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	tok1 := statTokenOf(t, e, "docs/a.txt")
	tok2 := statTokenOf(t, e, "docs/a.txt")
	if tok1 == tok2 {
		t.Fatal("tokens for the same object must carry per-issuance randomness (nonce)")
	}
	// Both tokens stream the same object (the nonce changes the bytes, not
	// the identity binding).
	rec := readWith(t, e, "docs/a.txt", tok1, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("tok1 read = %d", rec.Code)
	}
	rec = readWith(t, e, "docs/a.txt", tok2, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("tok2 read = %d", rec.Code)
	}
	// A token whose payload is valid but whose MAC is not ours (signatures
	// are unforgeable without the 0600 key): SCHEMA_INVALID (422).
	forged := tok1[:len(tok1)-6] + "AAAAAA"
	rec = readWith(t, e, "docs/a.txt", forged, "")
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
		t.Fatalf("forged token = %d %v, want 422 SCHEMA_INVALID", rec.Code, decodeEnvelope(t, rec))
	}
	rec = readWith(t, e, "docs/a.txt", "otok1.abc.def", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("garbage token = %d, want 422", rec.Code)
	}
}

func TestTokenKeyFileModeEnforced(t *testing.T) {
	// A signing key readable by group/other is refused at construction
	// (密钥文件 0600,fail-closed).
	gw := filesStubGateway{roots: map[string]*files.Root{}}
	svc, err := NewFilesService(FilesDeps{
		Gateway:        gw,
		Sessions:       filesStubSessions{},
		TokenKeyFile:   writeKeyFile(t, 0o644),
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err == nil || !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("0644 key accepted: %v", err)
	}
	// Missing key file: construction fails.
	svc, err = NewFilesService(FilesDeps{
		Gateway:        gw,
		Sessions:       filesStubSessions{},
		TokenKeyFile:   filepath.Join(t.TempDir(), "absent.key"),
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err == nil {
		t.Fatal("missing key file must refuse construction")
	}
	_ = svc
}

// TestTokenKeySymlinkRefused:naslo-b69sb——符号链接形态的密钥路径构造期
// typed 拒。os.Stat 跟随链接时,世界可读目录里的链接指向 0600 普通文件
// 即可通过检查,密钥可经链接名被替换;Lstat+显式拒链接后该形态关闭。
func TestTokenKeySymlinkRefused(t *testing.T) {
	realKey := writeKeyFile(t, 0o600)
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "files.key")
	if err := os.Symlink(realKey, link); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTokenKey(link); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("symlinked key accepted: %v", err)
	}
	// 直连真实文件仍然通过(回归腿)。
	if _, err := loadTokenKey(realKey); err != nil {
		t.Fatalf("direct 0600 key refused: %v", err)
	}
}

// A symlink-named object is not served (the domain refuses at the fd; the
// API carries the typed refusal verbatim).
func TestReadRefusesNonRegularAndSymlinks(t *testing.T) {
	e := newFilesEnv(t)
	if err := os.Symlink("/etc/passwd", filepath.Join(e.dir, "passwd-link")); err != nil {
		t.Fatal(err)
	}
	rec := readWith(t, e, "passwd-link", "", "")
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeUnsupported {
		t.Fatalf("symlink read = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

// --- roots enumeration (naslo-oivm.2) -----------------------------------------

// TestFilesRootsEndpointShape pins the transport half of GET /files/roots:
// session-gated, source-projected, empty set = honest empty answer, source
// refusals verbatim, and the virtual aggregate root marker on every answer.
func TestFilesRootsEndpointShape(t *testing.T) {
	e := newFilesEnv(t)

	// Projected entries pass through field-for-field; the marker is constant.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/roots", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: e.sess()})
	out := httptest.NewRecorder()
	e.handler.ServeHTTP(out, req)
	if out.Code != http.StatusOK {
		t.Fatalf("roots = %d %s", out.Code, out.Body.String())
	}
	var view FilesRootsView
	decodeBody(t, out, &view)
	if view.VirtualRootID != FilesVirtualRootID || len(view.Roots) != 1 ||
		view.Roots[0].ID != "sp1" || view.Roots[0].Name != "Storage 1" {
		t.Fatalf("roots view = %+v, want [sp1] + marker", view)
	}

	// Anonymous: the session gate answers before the source is touched.
	out = httptest.NewRecorder()
	e.handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v1/files/roots", nil))
	if out.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous roots = %d, want 401", out.Code)
	}

	// Empty covered set: honest empty answer (never a fabricated default).
	e2 := newFilesEnvCustom(t, filesStubRootsSource{})
	out = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/files/roots", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: e2.sess()})
	e2.handler.ServeHTTP(out, req)
	if out.Code != http.StatusOK {
		t.Fatalf("empty roots = %d %s", out.Code, out.Body.String())
	}
	decodeBody(t, out, &view)
	if view.Roots == nil || len(view.Roots) != 0 || view.VirtualRootID != FilesVirtualRootID {
		t.Fatalf("empty roots view = %+v, want [] + marker", view)
	}

	// Source refusal: typed, verbatim (fail-closed — no fabricated empty).
	e3 := newFilesEnvCustom(t, failingRootsSource{})
	out = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/files/roots", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: e3.sess()})
	e3.handler.ServeHTTP(out, req)
	if out.Code != http.StatusForbidden || decodeEnvelope(t, out).Code != errs.CodePermissionDenied {
		t.Fatalf("refusing roots source = %d %v, want typed verbatim", out.Code, decodeEnvelope(t, out))
	}
}

// newFilesEnvCustom is newFilesEnv with an explicit roots source (the
// roots-endpoint transport tests swap the projection).
func newFilesEnvCustom(t *testing.T, src FilesRootsSource) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	clock := &filesClock{t: time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)}
	svc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    src,
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            clock.Now,
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc = svc
	e.handler = svc.Handler()
	return e
}

type failingRootsSource struct{}

func (failingRootsSource) ListRoots(context.Context, string) ([]FilesRootEntry, error) {
	return nil, errs.E(errs.CodePermissionDenied, "files-test: roots evidence channel failed")
}

// newFilesStreamTestEnv wires the session-revocation stream registry into the
// standard files env (naslo-nyvk: read/preview byte streams register like the
// archive face; tokenHash mirrors the assembly's persisted-hash pairing).
func newFilesStreamTestEnv(t *testing.T, streams *appstream.Registry) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	svc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        e.preview,
		ReadAuthorizer: e.auth,
		Streams:        streams,
		TokenHash:      func(raw string) string { return "hash:" + raw },
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc = svc
	e.handler = svc.Handler()
	return e
}

// naslo-nyvk:files.read 字节流接入会话撤销拆流缝——在途读流在写出第一块
// 前登记进活动流注册表,单会话撤销(键 = 持久化 token 哈希)即中断拷贝,
// 撤销会话的下载不再传完整个文件(§6.1 撤销即时生效;archive 面钉测
// TestFilesArchiveStreamIsRegisteredForSessionRevocation 同形状)。
func TestFilesReadStreamIsRegisteredForSessionRevocation(t *testing.T) {
	streams := appstream.NewRegistry()
	e := newFilesStreamTestEnv(t, streams)
	e.write(t, "big.bin", strings.Repeat("a", streamBufferSize+32))
	body, err := json.Marshal(map[string]any{"rootId": "sp1", "path": "big.bin"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/read", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	writer := &archiveBlockingWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan struct{})
	go func() { e.handler.ServeHTTP(writer, req); close(done) }()
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("read stream did not start")
	}
	if n := streams.CancelSession("hash:" + filesTestSession); n != 1 {
		t.Fatalf("active stream registrations=%d, want 1", n)
	}
	close(writer.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked read stream did not stop")
	}
	if got := writer.bodyLen(); got != streamBufferSize {
		t.Fatalf("bytes written after revocation=%d, want exactly the already-blocked buffer %d", got, streamBufferSize)
	}
	if n := streams.CancelSession("hash:" + filesTestSession); n != 0 {
		t.Fatalf("completed stream registrations=%d, want 0", n)
	}
	if writer.status != http.StatusOK {
		t.Fatalf("stream status=%d", writer.status)
	}
}
