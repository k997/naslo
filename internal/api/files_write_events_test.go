//go:build linux

package api

// files_write_events_test.go — 同步写动词 files.changed 发布矩阵钉测
// (naslo-nro6f)。钉的形状:
//
//	mkdir / create / update / delete   → 生效路径的父目录一帧
//	rename(同目录)                  → 源=目标父目录,单操作去重为一帧
//	rename(跨目录)                  → 源父目录 + 目标父目录各一帧
//	move(同根 200 腿)               → 源 + 目标各一帧
//	UNCERTAIN(503,效果已可见)      → 拒绝呈现前发一帧(upload 同款)
//	其他 typed 拒绝(零效果)        → 零帧
//	发布时机                            → 生效重读(200 观察)之后
//
// 发布形状沿 upload_tus_events_test.go 的 recordingPublisher 记录桩;
// 域走真 Service(与 files_write_test.go 同款竖切),发布缝在 api 层观察
// 结果处——钉的是传输面自己的发布位,不是域语义。

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"naslo/internal/errs"
)

// TestSyncWriteVerbsPublishFileChanged 走真域逐动词断言帧集合(发布矩阵
// 的同步腿):每动词生效后的父目录帧、rename/move 的源+目标帧与同目录
// 去重,逐字按发布顺序。
func TestSyncWriteVerbsPublishFileChanged(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesWriteEnvWithEvents(t, filesWriteAllowAll{}, pub)

	// mkdir 根下:父目录 = 根("")。
	rec := e.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// mkdir 深一层:父目录 = "docs"。
	rec = e.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs/sub"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir sub = %d, want 200", rec.Code)
	}

	// create:父目录 = "docs/sub"。
	rec = e.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "docs/sub/f.txt"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// 同目录 rename:源=目标父目录,去重为一帧。
	rec = e.post("/api/v1/files/rename", map[string]any{"rootId": "sp1", "src": "docs/sub/f.txt", "dst": "docs/sub/g.txt"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("rename in-dir = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// 跨目录 rename:源父目录 + 目标父目录各一帧(photos 先建,帧 +1)。
	rec = e.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "photos"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir photos = %d, want 200", rec.Code)
	}
	rec = e.post("/api/v1/files/rename", map[string]any{"rootId": "sp1", "src": "docs/sub/g.txt", "dst": "photos/g.txt"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("rename cross-dir = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// update:所在目录一帧(内容替换改变 size/mtime 列)。
	rec = e.post("/api/v1/files/update", map[string]any{
		"rootId": "sp1", "path": "photos/g.txt",
		"content": []byte("v2"),
	}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// delete:被删路径的父目录一帧。
	rec = e.post("/api/v1/files/delete", map[string]any{"rootId": "sp1", "path": "photos/g.txt"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// move 同根(200 腿):源 + 目标父目录各一帧。
	rec = e.post("/api/v1/files/move", map[string]any{
		"rootId": "sp1", "src": "docs/sub", "dst": "photos/moved",
	}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("move same-root = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	want := [][2]string{
		{"sp1", ""},         // mkdir docs(父 = 根)
		{"sp1", "docs"},     // mkdir docs/sub
		{"sp1", "docs/sub"}, // create docs/sub/f.txt
		{"sp1", "docs/sub"}, // rename 同目录(去重一帧)
		{"sp1", ""},         // mkdir photos(父 = 根)
		{"sp1", "docs/sub"}, // rename 跨目录:源
		{"sp1", "photos"},   // rename 跨目录:目标
		{"sp1", "photos"},   // update 所在目录
		{"sp1", "photos"},   // delete 的父目录
		{"sp1", "docs"},     // move:源(docs/sub 的父 = "docs")
		{"sp1", "photos"},   // move:目标
	}
	if got := pub.recorded(); len(got) != len(want) {
		t.Fatalf("published %d frames %v, want %d %v", len(got), got, len(want), want)
	}
	for i, w := range want {
		if got := pub.recorded()[i]; got != w {
			t.Fatalf("frame[%d] = %v, want %v (all: %v)", i, got, w, pub.recorded())
		}
	}
}

// TestSyncWriteRefusalDoesNotPublish pins the zero-effect leg: typed
// refusals (NOT_FOUND on delete, ALREADY_EXISTS on a re-create) publish
// nothing — a refusal never invents a change.
func TestSyncWriteRefusalDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesWriteEnvWithEvents(t, filesWriteAllowAll{}, pub)

	rec := e.post("/api/v1/files/delete", map[string]any{"rootId": "sp1", "path": "absent.bin"}, e.sess())
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("absent delete = %d, want 404", rec.Code)
	}
	rec = e.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "also-absent.bin"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d, want 200", rec.Code)
	}
	rec = e.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "also-absent.bin"}, e.sess())
	if rec.Code != http.StatusConflict {
		t.Fatalf("re-create = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
	if calls := pub.recorded(); len(calls) != 1 || calls[0] != [2]string{"sp1", ""} {
		t.Fatalf("refusals published %v, want only the create frame (sp1, \"\")", calls)
	}
}

// filesWriteStubGateway 是 OPERATION_UNCERTAIN 拒绝腿的桩:每个动词同答
// 注入的 typed 拒绝(发布在拒绝呈现之前,upload UNCERTAIN 腿同裁决)。
type filesWriteStubGateway struct{ err error }

func (s filesWriteStubGateway) Mkdir(context.Context, string, string, string) (FilesWriteResult, error) {
	return FilesWriteResult{}, s.err
}

func (s filesWriteStubGateway) CreateFile(context.Context, string, string, string) (FilesWriteResult, error) {
	return FilesWriteResult{}, s.err
}

func (s filesWriteStubGateway) Rename(context.Context, string, string, string, string) (FilesWriteResult, error) {
	return FilesWriteResult{}, s.err
}

func (s filesWriteStubGateway) Delete(context.Context, string, string, string) (FilesWriteResult, error) {
	return FilesWriteResult{}, s.err
}

func (s filesWriteStubGateway) UpdateFile(context.Context, string, string, string, []byte, *ObjectVersion) (FilesUpdateResult, error) {
	return FilesUpdateResult{}, s.err
}

// filesBatchStubGateway 是批面触达即 panic 的桩(与 wire pin 同纪律):move
// 同根腿只走写网关,批面被触达即测试形状错误。
type filesBatchStubGateway struct{}

func (filesBatchStubGateway) SubmitBatch(context.Context, string, FilesBatchSubmitRequest) (OperationView, error) {
	panic("files-write-events-test: the batch face must not be reached by a same-root leg")
}

// newFilesWriteStubEnv 构造写桩环境(真 filesEnv 的会话门/根门/读门照常,
// 仅写网关换桩;批网关挂 panic 桩——move 路由的挂载条件需要它非 nil)。
func newFilesWriteStubEnv(t *testing.T, gw FilesWriteGateway, pub ChangePublisher) *filesEnv {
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
		WriteGateway:   gw,
		BatchGateway:   filesBatchStubGateway{},
		Events:         pub,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = svc, svc.Handler()
	return e
}

// TestSyncWriteUncertainPublishesFileChanged pins the publish-window leg on
// every sync verb: the typed OPERATION_UNCERTAIN 503 (the effect IS visible)
// publishes the change hint for the requested paths' parent BEFORE the
// refusal renders.
func TestSyncWriteUncertainPublishesFileChanged(t *testing.T) {
	uncertain := errs.E(errs.CodeOperationUncertain,
		"files-write-test: the effect is visible but its durability proof failed")
	cases := []struct {
		name string
		path string
		body map[string]any
		dirs [][2]string
	}{
		{
			name: "mkdir", path: "/api/v1/files/mkdir",
			body: map[string]any{"rootId": "sp1", "path": "docs/new"},
			dirs: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "create", path: "/api/v1/files/create",
			body: map[string]any{"rootId": "sp1", "path": "docs/new.bin"},
			dirs: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "rename", path: "/api/v1/files/rename",
			body: map[string]any{"rootId": "sp1", "src": "docs/f.txt", "dst": "photos/f.txt"},
			dirs: [][2]string{{"sp1", "docs"}, {"sp1", "photos"}},
		},
		{
			name: "delete", path: "/api/v1/files/delete",
			body: map[string]any{"rootId": "sp1", "path": "docs/f.txt"},
			dirs: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "update", path: "/api/v1/files/update",
			body: map[string]any{"rootId": "sp1", "path": "docs/f.txt", "content": []byte("v2")},
			dirs: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "move same-root", path: "/api/v1/files/move",
			body: map[string]any{"rootId": "sp1", "src": "docs/f.txt", "dst": "photos/f.txt"},
			dirs: [][2]string{{"sp1", "docs"}, {"sp1", "photos"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pub := &recordingPublisher{}
			e := newFilesWriteStubEnv(t, filesWriteStubGateway{err: uncertain}, pub)
			rec := e.post(tc.path, tc.body, e.sess())
			if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
				t.Fatalf("%s = %d body=%s, want 503", tc.name, rec.Code, rec.Body.String())
			}
			calls := pub.recorded()
			if len(calls) != len(tc.dirs) {
				t.Fatalf("%s published %v, want %v", tc.name, calls, tc.dirs)
			}
			for i, w := range tc.dirs {
				if calls[i] != w {
					t.Fatalf("%s frame[%d] = %v, want %v", tc.name, i, calls[i], w)
				}
			}
		})
	}
}

// TestSyncWriteNonUncertainRefusalDoesNotPublish pins the refusal leg of
// the same seam: any typed refusal that is NOT the publish window (nothing
// was published) sends no change hint.
func TestSyncWriteNonUncertainRefusalDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesWriteStubEnv(t, filesWriteStubGateway{err: errs.E(errs.CodeAlreadyExists,
		"files-write-test: the target is occupied")}, pub)
	rec := e.post("/api/v1/files/mkdir", map[string]any{"rootId": "sp1", "path": "docs/new"}, e.sess())
	if rec.Code != http.StatusConflict {
		t.Fatalf("stub refusal = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("refusal published %v, want none", calls)
	}
}

// TestUpdatePublishFrameRidesTheObservedPath pins that the update frame
// derives from the effective result path (写后必观察的发布腿), not the raw
// request: the wire response echoes the same path.
func TestUpdatePublishFrameRidesTheObservedPath(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesWriteEnvWithEvents(t, filesWriteAllowAll{}, pub)
	if rec := e.post("/api/v1/files/create", map[string]any{"rootId": "sp1", "path": "a.txt"}, e.sess()); rec.Code != http.StatusOK {
		t.Fatalf("create = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	rec := e.post("/api/v1/files/update", map[string]any{
		"rootId": "sp1", "path": "a.txt", "content": []byte("body"),
	}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	var out struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode update response: %v", err)
	}
	if out.Path != "a.txt" {
		t.Fatalf("update response path = %q", out.Path)
	}
	calls := pub.recorded()
	if len(calls) != 2 || calls[0] != [2]string{"sp1", ""} || calls[1] != [2]string{"sp1", ""} {
		t.Fatalf("update published %v, want create + update frames on the root (\"\")", calls)
	}
}
