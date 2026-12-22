//go:build linux

package api

// files_extract_events_test.go — 解压面 files.changed 发布钉测(naslo-nro6f
// 勘误补齐:源票把 archive_service.go notifySaved 误标为「解压输出」已发布
// 事实,extract 实际无发布点;本批补齐)。钉的形状:
//
//	SUCCEEDED → destDir 顶层一帧(成员落地子树,destDir 列举必变)
//	FAILED    → 照发一帧(域三态语义:FAILED 可留下部分产物——部分成员
//	            落地,或失败成员的锚定父目录链残留;结果无逐条目目标路径,
//	            调用方无法区分零产物形状,诚实 hint 优先于节省)
//	UNCERTAIN → 照发一帧(发布窗口,upload UNCERTAIN 腿同裁决)
//	空归档(Total==0,域无最小条目门,真实可达)→ 零落地零变化,不发
//	预检/配额 typed 拒绝(零值结果,树零效果)→ 零帧
//	执行腿中断带部分结果(res.Done>0 + typed 拒绝)→ 先发帧再呈现拒绝
//	nil 缝    → 零发布零 panic(提示绝不反客为主)
//
// 帧词形:{destRootId, destDir}——变化目录是 destDir 本身,不是父目录;
// 粒度沿 notifySaved「已证实的最深可枚举目录」先例。真 zip 走真域
// ExtractService(与 files_extract_test.go 同款竖切),UNCERTAIN/中断腿用
// 桩网关(fsync 持久性腿无钩不可从真实 fs 强制)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
)

// newFilesExtractEnvWithEvents 是带变更提示接缝的解压环境变体
// (pub nil = 不接线,发布缝缺席合法)。
func newFilesExtractEnvWithEvents(t *testing.T, pub *recordingPublisher) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	domain, err := files.NewExtractService(filesExtractRoots{"sp1": e.dir}, filesExtractAllowAll{}, files.ExtractConfig{})
	if err != nil {
		t.Fatalf("files.NewExtractService: %v", err)
	}
	var events ChangePublisher
	if pub != nil {
		events = pub
	}
	filesSvc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        e.preview,
		ReadAuthorizer: e.auth,
		ExtractGateway: filesExtractGatewayAdapter{svc: domain},
		Events:         events,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = filesSvc, filesSvc.Handler()
	return e
}

// filesExtractStubGateway 是三态/中断腿的桩网关(真 fs 无 fsync 失败钩,
// UNCERTAIN 与「带部分结果的 typed 拒绝」从桩腿钉传输面的发布决策)。
type filesExtractStubGateway struct {
	res FilesExtractResult
	err error
}

func (s filesExtractStubGateway) Extract(context.Context, string, string, string, string, string) (FilesExtractResult, error) {
	return s.res, s.err
}

// newFilesExtractStubEnv 构造解压桩环境(会话门/根门/读门照常,仅解压
// 网关换桩)。
func newFilesExtractStubEnv(t *testing.T, gw FilesExtractGateway, pub *recordingPublisher) *filesEnv {
	t.Helper()
	e := newFilesEnv(t)
	var events ChangePublisher
	if pub != nil {
		events = pub
	}
	filesSvc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        e.preview,
		ReadAuthorizer: e.auth,
		ExtractGateway: gw,
		Events:         events,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = filesSvc, filesSvc.Handler()
	return e
}

// extractBody decodes the 200 envelope's FilesExtractResult.
func extractBody(t *testing.T, rec *httptest.ResponseRecorder) FilesExtractResult {
	t.Helper()
	var out FilesExtractResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode extract response %q: %v", rec.Body.String(), err)
	}
	return out
}

// expectExtractFrame asserts the seam published exactly one (sp1, destDir)
// frame.
func expectExtractFrame(t *testing.T, pub *recordingPublisher, destDir string) {
	t.Helper()
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"sp1", destDir} {
		t.Fatalf("published %v, want exactly one frame (sp1, %q)", calls, destDir)
	}
}

// TestExtractPublishesDestDirFrameOnSuccess pins the success leg with the
// REAL domain pass: nested members land under destDir — one top-level frame
// for destDir itself (not its parent; the changed directory IS destDir).
func TestExtractPublishesDestDirFrameOnSuccess(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesExtractEnvWithEvents(t, pub)
	e.writeZip(t, "src.zip", map[string]string{
		"sub/a.txt": "alpha",
		"b.txt":     "beta",
	})
	e.write(t, "dest/seed.txt", "seed") // 目标目录必须是真实存在的目录(域契约)
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if res := extractBody(t, rec); res.State != "SUCCEEDED" || res.Done != 2 {
		t.Fatalf("extract result = %+v, want SUCCEEDED with both members done", res)
	}
	expectExtractFrame(t, pub, "dest")
}

// TestExtractPublishesFrameOnPartialFailure pins the FAILED-with-artifacts
// leg with the REAL domain pass: one member's destination is occupied
// (refused, nothing lands for it), the other lands — State=FAILED with
// Done>0 — and the frame still publishes.
func TestExtractPublishesFrameOnPartialFailure(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesExtractEnvWithEvents(t, pub)
	e.writeZip(t, "src.zip", map[string]string{
		"occupied.bin": "old",
		"fresh.txt":    "new",
	})
	e.write(t, "dest/occupied.bin", "do-not-replace")
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	res := extractBody(t, rec)
	if res.State != "FAILED" || res.Done != 1 || res.Failed != 1 {
		t.Fatalf("extract result = %+v, want FAILED with one landed and one refused member", res)
	}
	expectExtractFrame(t, pub, "dest")
}

// TestExtractPublishesFrameWhenAllMembersFail pins the honest-hint leg: an
// all-failed top-level extract is zero-artifact in THIS shape, but the
// domain's FAILED family also covers chain-artifact shapes (failed file
// members leave their anchored parent chain; the result carries no
// per-entry destination facts, so the caller cannot distinguish) — the
// frame publishes uniformly (a harmless re-list beats a stale listing).
func TestExtractPublishesFrameWhenAllMembersFail(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesExtractEnvWithEvents(t, pub)
	e.writeZip(t, "src.zip", map[string]string{"a.bin": "x"})
	e.write(t, "dest/a.bin", "do-not-replace")
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	res := extractBody(t, rec)
	if res.State != "FAILED" || res.Done != 0 || res.Failed != 1 {
		t.Fatalf("extract result = %+v, want FAILED with the single member refused", res)
	}
	expectExtractFrame(t, pub, "dest")
}

// TestExtractEmptyArchiveDoesNotPublish pins the zero-effect carve-out: an
// empty archive (zero members — the domain has no min-entry gate) settles
// SUCCEEDED with Total==0 and NOTHING changed — no frame.
func TestExtractEmptyArchiveDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesExtractEnvWithEvents(t, pub)
	e.writeZip(t, "src.zip", map[string]string{})
	e.write(t, "dest/seed.txt", "seed") // 目标目录必须是真实存在的目录(域契约)
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	res := extractBody(t, rec)
	if res.State != "SUCCEEDED" || res.Total != 0 {
		t.Fatalf("extract result = %+v, want SUCCEEDED with zero members", res)
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("empty archive published %v, want none (zero effect)", calls)
	}
}

// TestExtractPreflightRefusalDoesNotPublish pins the zero-effect refusal
// legs with the REAL domain: a zip-slip member is refused in preflight
// (tree untouched), a missing destination refuses before any effect — no
// frames.
func TestExtractPreflightRefusalDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	e := newFilesExtractEnvWithEvents(t, pub)
	e.writeZip(t, "evil.zip", map[string]string{"../escape.txt": "x"})
	e.write(t, "dest/seed.txt", "seed") // 目标目录必须是真实存在的目录(域契约)
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "evil.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != files.CodeArchiveEscape.HTTPStatus() {
		t.Fatalf("zip-slip extract = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	rec = e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "absent.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("absent archive = %d, want 404", rec.Code)
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("preflight refusals published %v, want none", calls)
	}
}

// TestExtractStubStateMatrixPublishes pins the transport-side publish
// decision per result shape (the fsync durability leg has no real-fs hook):
// SUCCEEDED/UNCERTAIN/FAILED(Total>0) publish; Total==0 does not; an
// interrupted leg carrying landed members publishes before the typed
// refusal renders; a zero-value refusal result publishes nothing.
func TestExtractStubStateMatrixPublishes(t *testing.T) {
	cases := []struct {
		name   string
		res    FilesExtractResult
		err    error
		want   [][2]string
		status int
	}{
		{
			name:   "succeeded publishes",
			res:    FilesExtractResult{State: "SUCCEEDED", Total: 3, Done: 3},
			want:   [][2]string{{"sp1", "dest"}},
			status: http.StatusOK,
		},
		{
			name:   "uncertain publishes (publish window)",
			res:    FilesExtractResult{State: "UNCERTAIN", Total: 3, Done: 2, Unresolved: 1},
			want:   [][2]string{{"sp1", "dest"}},
			status: http.StatusOK,
		},
		{
			name:   "failed publishes (honest hint)",
			res:    FilesExtractResult{State: "FAILED", Total: 2, Done: 0, Failed: 2},
			want:   [][2]string{{"sp1", "dest"}},
			status: http.StatusOK,
		},
		{
			name:   "empty archive publishes nothing",
			res:    FilesExtractResult{State: "SUCCEEDED", Total: 0},
			want:   [][2]string{},
			status: http.StatusOK,
		},
		{
			name:   "interrupted leg with landed members publishes before the refusal",
			res:    FilesExtractResult{State: "UNCERTAIN", Total: 4, Done: 2, Unresolved: 1, Failed: 1},
			err:    errs.E(errs.CodeInternal, "extract: create staging directory: boom"),
			want:   [][2]string{{"sp1", "dest"}},
			status: errs.CodeInternal.HTTPStatus(),
		},
		{
			name:   "zero-value refusal result publishes nothing",
			err:    errs.E(errs.CodePayloadTooLarge, "extract: the archive exceeds the source size budget"),
			want:   [][2]string{},
			status: errs.CodePayloadTooLarge.HTTPStatus(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pub := &recordingPublisher{}
			e := newFilesExtractStubEnv(t, filesExtractStubGateway{res: tc.res, err: tc.err}, pub)
			rec := e.post("/api/v1/files/extract",
				map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
			if rec.Code != tc.status {
				t.Fatalf("extract = %d body=%s, want %d", rec.Code, rec.Body.String(), tc.status)
			}
			calls := pub.recorded()
			if len(calls) != len(tc.want) {
				t.Fatalf("published %v, want %v", calls, tc.want)
			}
			for i, w := range tc.want {
				if calls[i] != w {
					t.Fatalf("frame[%d] = %v, want %v", i, calls[i], w)
				}
			}
		})
	}
}

// TestExtractNilEventsDoesNotPublish pins the nil seam: an unwired Events
// face is a legal composition — the extract succeeds and nothing panics,
// nothing publishes (提示绝不反客为主).
func TestExtractNilEventsDoesNotPublish(t *testing.T) {
	e := newFilesExtractStubEnv(t, filesExtractStubGateway{
		res: FilesExtractResult{State: "SUCCEEDED", Total: 1, Done: 1},
	}, nil)
	rec := e.post("/api/v1/files/extract",
		map[string]any{"rootId": "sp1", "path": "src.zip", "destRootId": "sp1", "destDir": "dest"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("extract = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
}
