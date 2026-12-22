package api

// files_sort_test.go — 列表排序 wire 钉测(naslo-nub6p):缺省请求逐字节
// 兼容(响应不得新增键、走既有网关面),非缺省键走有序面,续页词形
// (cursor + sort/order 逐字回传 + afterValue 键值回传)逐页一致,不一致
// = CodeSchemaInvalid(复用超额 limit 拒绝码,不新增错误码)。

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// filesSortGateway 在 filesStubGateway 之上补广义列面(与 assembly.FileGateway
// 同一投影形状),并记录两个面各自的调用次数:缺省请求必须走旧面(路由
// 兼容钉测),非缺省键必须走有序面。
type filesSortGateway struct {
	filesStubGateway
	listDirCalls     int
	listOrderedCalls int
}

func (g *filesSortGateway) ListDir(ctx context.Context, rootID, rel, after string, limit int) (
	[]DirEntry, string, bool, ObjectIdentity, error) {
	g.listDirCalls++
	return g.filesStubGateway.ListDir(ctx, rootID, rel, after, limit)
}

func (g *filesSortGateway) ListDirOrdered(_ context.Context, rootID, rel, after string, afterValue int64, limit int, sort, order string) (
	[]DirEntry, string, int64, bool, ObjectIdentity, error) {
	g.listOrderedCalls++
	root, ok := g.roots[rootID]
	if !ok {
		return nil, "", 0, false, ObjectIdentity{}, errs.E(errs.CodeNotFound, "files-test: root not registered", "rootId", rootID)
	}
	page, dirID, err := root.ListDirOrdered(rel, after, afterValue, limit, files.ListSortKey(sort), files.ListSortOrder(order))
	if err != nil {
		return nil, "", 0, false, ObjectIdentity{}, err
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
	return out, page.NextAfter, page.NextValue, page.Complete,
		ObjectIdentity{Dev: dirID.Dev, Ino: dirID.Ino}, nil
}

type sortListOut struct {
	Entries []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	} `json:"entries"`
	NextCursor      string `json:"nextCursor"`
	NextCursorValue *int64 `json:"nextCursorValue"`
	Complete        bool   `json:"complete"`
}

// newFilesSortEnv 与 newFilesEnv 同一装配,网关换成带调用记录的排序网关。
func newFilesSortEnv(t *testing.T) (*filesSortGateway, *FilesService, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := files.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	gw := &filesSortGateway{filesStubGateway: filesStubGateway{roots: map[string]*files.Root{"sp1": root}}}
	svc, err := NewFilesService(FilesDeps{
		Gateway:        gw,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	return gw, svc, svc.Handler(), dir
}

func sortPost(t *testing.T, h http.Handler, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/files/list", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestFilesListSortDefaultWireUnchanged — 缺省请求(无 sort/order/afterValue)
// 逐字节兼容:走既有 ListDir 面(不触有序面),响应不出现 nextCursorValue
// 键;显式 name/asc 同形。
func TestFilesListSortDefaultWireUnchanged(t *testing.T) {
	gw, _, h, dir := newFilesSortEnv(t)
	for _, n := range []string{"b", "a", "c"} {
		if err := os.WriteFile(filepath.Join(dir, n+".txt"), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, body := range []map[string]any{
		{"rootId": "sp1", "limit": 2},
		{"rootId": "sp1", "limit": 2, "sort": "name", "order": "asc"},
	} {
		rec := sortPost(t, h, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("default list = %d %s", rec.Code, rec.Body.String())
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if _, present := raw["nextCursorValue"]; present {
			t.Fatal("a default (name) page must not carry nextCursorValue")
		}
		var out sortListOut
		decodeBody(t, rec, &out)
		if len(out.Entries) != 2 || out.Entries[0].Name != "a.txt" || out.Entries[1].Name != "b.txt" {
			t.Fatalf("default page = %+v", out.Entries)
		}
		if out.NextCursor == "" || out.Complete {
			t.Fatalf("page must continue: complete=%v cursor=%q", out.Complete, out.NextCursor)
		}
	}
	if gw.listDirCalls != 2 || gw.listOrderedCalls != 0 {
		t.Fatalf("default shapes must ride the legacy face: ListDir=%d ListDirOrdered=%d",
			gw.listDirCalls, gw.listOrderedCalls)
	}
}

// TestFilesListSortSizeWalk — size 键全走有序面:序 = (size, name) 复合,
// 续页响应带 nextCursorValue(穷尽页不带),客户端逐字回传 sort/order/
// afterValue 可完整装完,不断不重。
func TestFilesListSortSizeWalk(t *testing.T) {
	_, _, h, dir := newFilesSortEnv(t)
	// sizes: a=1, b=3, c=2, d=3, e=1 → asc = a,e,c,b,d
	sizes := map[string]string{"a": "x", "b": "xxx", "c": "xx", "d": "xxx", "e": "x"}
	for n, content := range sizes {
		if err := os.WriteFile(filepath.Join(dir, n+".txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cursor := ""
	var afterValue int64
	var walked []string
	pages := 0
	for {
		body := map[string]any{"rootId": "sp1", "limit": 2, "sort": "size"}
		if cursor != "" {
			body["cursor"] = cursor
			body["afterValue"] = afterValue
		}
		rec := sortPost(t, h, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("page %d: %d %s", pages+1, rec.Code, rec.Body.String())
		}
		var out sortListOut
		decodeBody(t, rec, &out)
		for _, en := range out.Entries {
			walked = append(walked, en.Name)
		}
		if !out.Complete {
			if out.NextCursorValue == nil {
				t.Fatal("an incomplete size page must carry nextCursorValue")
			}
			if out.NextCursor == "" {
				t.Fatal("an incomplete page must carry a cursor")
			}
			afterValue = *out.NextCursorValue
			cursor = out.NextCursor
		} else if out.NextCursorValue != nil {
			t.Fatal("a Complete page must not carry nextCursorValue")
		}
		pages++
		if out.Complete || pages > 10 {
			break
		}
	}
	if pages != 3 {
		t.Fatalf("5 entries at limit 2 must take 3 pages, took %d", pages)
	}
	want := []string{"a.txt", "e.txt", "c.txt", "b.txt", "d.txt"}
	if len(walked) != len(want) {
		t.Fatalf("walk = %v, want %v", walked, want)
	}
	for i := range want {
		if walked[i] != want[i] {
			t.Fatalf("walk = %v, want %v (position %d)", walked, want, i)
		}
	}
}

// TestFilesListSortMtimeWalkValueEcho — mtime 键:nextCursorValue = 窗口
// 边界的纳秒值;回传后继续。Chtimes 钉死时间源。
func TestFilesListSortMtimeWalkValueEcho(t *testing.T) {
	_, _, h, dir := newFilesSortEnv(t)
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	stamps := map[string]time.Time{
		"a.txt": base.Add(3 * time.Second),
		"b.txt": base.Add(1 * time.Second),
		"c.txt": base,
	}
	for name, mt := range stamps {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("m"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	rec := sortPost(t, h, map[string]any{"rootId": "sp1", "limit": 2, "sort": "mtime"})
	if rec.Code != http.StatusOK {
		t.Fatalf("mtime page 1 = %d %s", rec.Code, rec.Body.String())
	}
	var out sortListOut
	decodeBody(t, rec, &out)
	if len(out.Entries) != 2 || out.Entries[0].Name != "c.txt" || out.Entries[1].Name != "b.txt" {
		t.Fatalf("mtime page 1 = %+v", out.Entries)
	}
	if out.NextCursorValue == nil || *out.NextCursorValue != base.Add(1*time.Second).UnixNano() {
		t.Fatalf("anchor value = %v, want %d", out.NextCursorValue, base.Add(1*time.Second).UnixNano())
	}
	// 逐字回传三件套:cursor + afterValue + sort。
	rec = sortPost(t, h, map[string]any{
		"rootId": "sp1", "limit": 2, "sort": "mtime",
		"cursor": out.NextCursor, "afterValue": *out.NextCursorValue,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("mtime page 2 = %d %s", rec.Code, rec.Body.String())
	}
	var out2 sortListOut
	decodeBody(t, rec, &out2)
	if len(out2.Entries) != 1 || out2.Entries[0].Name != "a.txt" || !out2.Complete {
		t.Fatalf("mtime page 2 = %+v complete=%v", out2.Entries, out2.Complete)
	}
}

// TestFilesListSortContinuationRefusals — 续页一致性全部 CodeSchemaInvalid
// (422,与超额 limit 同码,不新增错误码):sort 与令牌不符、order 与令牌
// 不符、缺键值回传、键值与令牌锚不符、首页带键值、name 键带键值、未知键、
// 未知序。
func TestFilesListSortContinuationRefusals(t *testing.T) {
	_, _, h, dir := newFilesSortEnv(t)
	for n, content := range map[string]string{"a": "x", "b": "xx", "c": "xxx"} {
		if err := os.WriteFile(filepath.Join(dir, n+".txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rec := sortPost(t, h, map[string]any{"rootId": "sp1", "limit": 2, "sort": "size"})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	var out sortListOut
	decodeBody(t, rec, &out)
	if out.NextCursor == "" || out.NextCursorValue == nil {
		t.Fatal("setup page must continue with a key value")
	}
	cur := out.NextCursor
	val := *out.NextCursorValue

	refuse := func(body map[string]any, why string) {
		t.Helper()
		rec := sortPost(t, h, body)
		if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeSchemaInvalid {
			t.Fatalf("%s: = %d %v", why, rec.Code, decodeEnvelope(t, rec))
		}
	}

	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "name", "cursor": cur},
		"sort 与令牌不符")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "order": "desc", "cursor": cur, "afterValue": val},
		"order 与令牌不符")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "cursor": cur},
		"缺键值回传")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "cursor": cur, "afterValue": val + 1},
		"键值与令牌锚不符")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "afterValue": 1},
		"首页带键值")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "name", "afterValue": 1},
		"name 键带键值")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "bytes"},
		"未知键")
	refuse(map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "order": "up"},
		"未知序")

	// 诚实对照:词形完全一致 + 值精确匹配的回传放行(走到网关)。
	rec = sortPost(t, h, map[string]any{"rootId": "sp1", "limit": 2, "sort": "size", "cursor": cur, "afterValue": val})
	if rec.Code != http.StatusOK {
		t.Fatalf("faithful echo must pass, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestFilesListSortOrderedFaceRequired — 能力不完整就拒绝:未实现
// FileListSorter 的网关收到非缺省排序 = CodeInternal(装配故障,不是
// 客户端错误);缺省请求照常走旧面。
func TestFilesListSortOrderedFaceRequired(t *testing.T) {
	dir := t.TempDir()
	root, err := files.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	svc, err := NewFilesService(FilesDeps{
		Gateway:        filesStubGateway{roots: map[string]*files.Root{"sp1": root}},
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Preview:        newFilesStubPreview(),
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := sortPost(t, h, map[string]any{"rootId": "sp1", "sort": "size"})
	if rec.Code != http.StatusInternalServerError || decodeEnvelope(t, rec).Code != errs.CodeInternal {
		t.Fatalf("ordered request against a plain gateway = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	rec = sortPost(t, h, map[string]any{"rootId": "sp1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("default request must keep working, got %d %s", rec.Code, rec.Body.String())
	}
}
