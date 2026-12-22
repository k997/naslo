//go:build linux

package api

// files_preview_test.go — Files 预览/缩略图面钉测(naslo-d9x.8)。钉的形状:
//   - 逐请求授权先于开对象(拒绝 403 不触碰文件;不存在的路径在授权拒绝
//     时答 PERMISSION_DENIED 而不是 NOT_FOUND——顺序即语义);
//   - objectToken 漂移核对与 read 同一比较轴(OBJECT_DRIFTED/OBJECT_GONE);
//   - 能力应答驱动前端入口(视频无能力 → 如实 UNSUPPORTED);
//   - 预览字节流的预算门在第一个字节之前(超限 PAYLOAD_TOO_LARGE,绝不
//     截断冒充);
//   - 缩略图失败 typed 透传(可见失败态,绝不伪装成占位图);
//   - 字节响应 nosniff + inline(用户内容永不以可执行类型出本面)。
//
// 缩略图竖切另有一条真引擎腿(filesPreviewRealEngineSurface 适配
// internal/domain/content 真引擎):api 投影 + 域生成在同一测试里跑通,
// 不 mock 生成语义。

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/domain/content"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
)

// --- stub surface + stub authorizer -------------------------------------------

// filesStubPreview is the scripted PreviewSurface (contract tests run it;
// the real-engine leg runs content.PreviewEngine directly).
type filesStubPreview struct {
	caps         PreviewCapabilities
	kind         PreviewKind
	mime         string
	classifyErr  error
	thumb        []byte
	thumbErr     error
	sample       []byte
	sampleErr    error
	sourcesSeen  int
	thumbnailSrc PreviewSource
}

func newFilesStubPreview() *filesStubPreview {
	return &filesStubPreview{
		caps: PreviewCapabilities{
			Preview:   PreviewKindCaps{Image: true, Text: true, Video: false},
			Thumbnail: ThumbnailKindCaps{Image: true},
			Limits:    PreviewLimits{MaxPreviewBytes: 1 << 20, MaxTextSampleBytes: 256 << 10, MaxThumbnailSourceBytes: 1 << 20},
		},
		kind:   PreviewKindOther,
		sample: []byte("sample head"),
	}
}

func (p *filesStubPreview) Capabilities() PreviewCapabilities { return p.caps }

func (p *filesStubPreview) Classify(_ context.Context, src PreviewSource) (PreviewKind, string, error) {
	p.sourcesSeen++
	if p.classifyErr != nil {
		return "", "", p.classifyErr
	}
	return p.kind, p.mime, nil
}

func (p *filesStubPreview) Thumbnail(_ context.Context, src PreviewSource) ([]byte, error) {
	p.thumbnailSrc = src
	if p.thumbErr != nil {
		return nil, p.thumbErr
	}
	return p.thumb, nil
}

func (p *filesStubPreview) TextSample(_ context.Context, src PreviewSource) ([]byte, error) {
	p.sourcesSeen += 10
	if p.sampleErr != nil {
		return nil, p.sampleErr
	}
	return p.sample, nil
}

// filesStubReadAuth records every judgment (the order pin: authorize runs
// with the session principal, the files.read action and the rootID+rel
// object address — naslo-cqq9 词形带根).
type filesStubReadAuth struct {
	refuse bool
	seen   []string
}

func (a *filesStubReadAuth) Authorize(_ context.Context, principal, action, rootID, rel string) error {
	a.seen = append(a.seen, principal+"|"+action+"|"+rootID+"|"+rel)
	if a.refuse {
		return errs.E(errs.CodePermissionDenied, "files-test: read refused")
	}
	return nil
}

// filesPreviewRealEngineSurface adapts the REAL content engine (the same
// shape the cmd assembly installs) for the vertical thumbnail leg.
type filesPreviewRealEngineSurface struct {
	engine *content.PreviewEngine
}

func (s filesPreviewRealEngineSurface) Capabilities() PreviewCapabilities {
	c := s.engine.Capabilities()
	return PreviewCapabilities{
		Preview:   PreviewKindCaps{Image: c.ImagePreview, Text: c.TextPreview, Video: c.VideoPreview},
		Thumbnail: ThumbnailKindCaps{Image: c.ImageThumbnail},
		Limits: PreviewLimits{
			MaxPreviewBytes: c.MaxPreviewBytes, MaxTextSampleBytes: c.MaxTextSampleBytes,
			MaxThumbnailSourceBytes: c.MaxThumbnailSourceBytes,
		},
	}
}

func (s filesPreviewRealEngineSurface) Classify(ctx context.Context, src PreviewSource) (PreviewKind, string, error) {
	kind, mime, err := s.engine.Classify(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
	if err != nil {
		return "", "", err
	}
	return PreviewKind(kind), mime, nil
}

func (s filesPreviewRealEngineSurface) Thumbnail(ctx context.Context, src PreviewSource) ([]byte, error) {
	return s.engine.Thumbnail(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

func (s filesPreviewRealEngineSurface) TextSample(ctx context.Context, src PreviewSource) ([]byte, error) {
	return s.engine.TextSample(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

// --- construction gates --------------------------------------------------------

func TestFilesServiceRequiresPreviewDeps(t *testing.T) {
	gw := filesStubGateway{roots: map[string]*files.Root{}}
	key := writeKeyFile(t, 0o600)
	if _, err := NewFilesService(FilesDeps{Gateway: gw, Sessions: filesStubSessions{},
		TokenKeyFile: key, ReadAuthorizer: &filesStubReadAuth{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil preview accepted: %v", err)
	}
	if _, err := NewFilesService(FilesDeps{Gateway: gw, Sessions: filesStubSessions{},
		TokenKeyFile: key, Preview: newFilesStubPreview()}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil read authorizer accepted: %v", err)
	}
}

// --- capabilities ---------------------------------------------------------------

func TestPreviewCapabilitiesEndpoint(t *testing.T) {
	e := newFilesEnv(t)
	e.preview.caps.Preview.Video = true
	rec := e.post("/api/v1/files/preview/capabilities", map[string]any{}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities = %d", rec.Code)
	}
	var out PreviewCapabilities
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Preview.Image || !out.Preview.Text || !out.Preview.Video || !out.Thumbnail.Image {
		t.Fatalf("capabilities did not echo the surface answer: %+v", out)
	}
	if out.Limits.MaxPreviewBytes != 1<<20 {
		t.Fatalf("limits did not echo: %+v", out.Limits)
	}
	// Anonymous: 401 like every other files route.
	rec = e.post("/api/v1/files/preview/capabilities", map[string]any{}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous capabilities = %d", rec.Code)
	}
}

// --- preview ---------------------------------------------------------------------

func TestPreviewImageStreamsVerbatimWithInertHeaders(t *testing.T) {
	e := newFilesEnv(t)
	body := mkPreviewPNG(t, 32, 16)
	e.write(t, "pics/a.png", string(body))
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "pics/a.png"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("nosniff missing: %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "inline" {
		t.Fatalf("disposition = %q", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("preview bytes are not the object's bytes")
	}
	// 逐请求授权 ran on the session principal with the files.read action
	// and the root-qualified object address.
	if len(e.auth.seen) != 1 || e.auth.seen[0] != "u-admin|"+FilesReadAction+"|sp1|pics/a.png" {
		t.Fatalf("authorization judgments = %v", e.auth.seen)
	}
}

func TestPreviewTextSampleServedAsPlainText(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "notes/readme.txt", "hello")
	e.preview.kind, e.preview.mime = PreviewKindText, "text/plain; charset=utf-8"

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "notes/readme.txt"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("text preview = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatal("text preview must carry nosniff")
	}
	if string(rec.Body.Bytes()) != "sample head" {
		t.Fatalf("sample = %q", rec.Body.String())
	}
}

func TestPreviewVideoHonestUnsupportedWithoutCapability(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "clip.mp4", string([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p'}))
	e.preview.kind, e.preview.mime = PreviewKindVideo, "video/mp4"

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "clip.mp4"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeUnsupported {
		t.Fatalf("video preview without capability = %d %v, want 422 UNSUPPORTED",
			rec.Code, decodeEnvelope(t, rec))
	}
	// The capability seam lands as a config bit: the same request streams.
	e.preview.caps.Preview.Video = true
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "clip.mp4"}, e.sess())
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("video preview with capability = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestPreviewSizeBudgetRefusedBeforeFirstByte(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "big.bin", strings.Repeat("x", 4096))
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"
	e.preview.caps.Limits.MaxPreviewBytes = 1024

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "big.bin"}, e.sess())
	env := decodeEnvelope(t, rec)
	if rec.Code != http.StatusRequestEntityTooLarge || env.Code != errs.CodePayloadTooLarge {
		t.Fatalf("oversize preview = %d %v, want 413 PAYLOAD_TOO_LARGE", rec.Code, env)
	}
	if strings.Contains(rec.Body.String(), "xxxx") {
		t.Fatal("a truncated stream must never masquerade as a refusal body")
	}
}

func TestPreviewUnknownKindRefused(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "data.bin", "junk")
	e.preview.kind, e.preview.mime = PreviewKindOther, ""

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "data.bin"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeUnsupported {
		t.Fatalf("other-kind preview = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

// --- authorization ordering ---------------------------------------------------------

// Authorization runs BEFORE the open: a refused principal is 403 even when
// the path does not exist (the refusal never turns into an existence leak).
func TestPreviewAuthorizationRefusedBeforeAnyOpen(t *testing.T) {
	e := newFilesEnv(t)
	e.auth.refuse = true
	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "ghost.png"}, e.sess())
	env := decodeEnvelope(t, rec)
	if rec.Code != http.StatusForbidden || env.Code != errs.CodePermissionDenied {
		t.Fatalf("refused preview = %d %v, want 403", rec.Code, env)
	}
	// Allowed authorizer + absent object: NOW the 404 surfaces (open ran).
	e.auth.refuse = false
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "ghost.png"}, e.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("allowed preview of absent object = %d, want 404", rec.Code)
	}
	// Schema refusals stay ahead of the authorization gate (nothing to
	// authorize): a traversal path is 422 and records no NEW judgment.
	e.auth.refuse = true
	judgments := len(e.auth.seen)
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "../escape"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("traversal preview = %d", rec.Code)
	}
	if len(e.auth.seen) != judgments {
		t.Fatalf("authorization ran for a malformed path: %v", e.auth.seen)
	}
	// Empty path keeps its read-face shape.
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": ""}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty path preview = %d", rec.Code)
	}
	// Unaddressable root (naslo-oivm.2: no registration table at the api
	// layer): the refusing gate answers 403 FIRST (authorization precedes
	// every gateway open); with the gate open, the gateway's unaddressable
	// 404 word shape surfaces.
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "ghost", "path": "a"}, e.sess())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("ghost root preview under refusing gate = %d, want 403", rec.Code)
	}
	e.auth.refuse = false
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "ghost", "path": "a"}, e.sess())
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost root preview under open gate = %d, want 404", rec.Code)
	}
}

// --- token discipline ------------------------------------------------------------------

func TestPreviewTokenDriftAndGone(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.png", string(mkPreviewPNG(t, 8, 8)))
	tok := statTokenOf(t, e, "docs/a.png")
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"

	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "docs/a.png", "objectToken": tok}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh token preview = %d", rec.Code)
	}
	// Replace the object with a NEW inode (rename aside, create fresh):
	// the stale token refuses with drift.
	if err := os.Rename(filepath.Join(e.dir, "docs", "a.png"), filepath.Join(e.dir, "docs", "a.png.old")); err != nil {
		t.Fatal(err)
	}
	e.write(t, "docs/a.png", string(mkPreviewPNG(t, 16, 16)))
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "docs/a.png", "objectToken": tok}, e.sess())
	env := decodeEnvelope(t, rec)
	if rec.Code != http.StatusGone || env.Code != CodeObjectDrifted {
		t.Fatalf("stale token preview = %d %v, want 410 OBJECT_DRIFTED", rec.Code, env)
	}
	// Remove the object: the token's observation is gone (distinct axis).
	if err := os.Remove(filepath.Join(e.dir, "docs", "a.png")); err != nil {
		t.Fatal(err)
	}
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "docs/a.png", "objectToken": tok}, e.sess())
	env = decodeEnvelope(t, rec)
	if rec.Code != http.StatusGone || env.Code != CodeObjectGone {
		t.Fatalf("gone token preview = %d %v, want 410 OBJECT_GONE", rec.Code, env)
	}
}

// TestPreviewTokenVersionDriftSameInodeRewrite (naslo-cj52):预览面漂移核对
// 与读面同一比较轴(naslo-hgxs 版本四元组,不只 dev/ino)。同 inode 原地
// 改写是不同版本:mtime 轴(同尺寸改写 + 显式 utimensat 前移,读面
// files_download_version_test.go 的确定性机制)与尺寸轴都必须拒旧 token
// (OBJECT_DRIFTED),新观察重新绑定。修前本腿红:旧 token 预览 200 并
// 流出新版本字节。
func TestPreviewTokenVersionDriftSameInodeRewrite(t *testing.T) {
	e := newFilesEnv(t)
	body := mkPreviewPNG(t, 8, 8)
	e.write(t, "pics/a.png", string(body))
	tok := statTokenOf(t, e, "pics/a.png")
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"

	// 新鲜 token 的预览照常(基线)。
	rec := e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "pics/a.png", "objectToken": tok}, e.sess())
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("fresh token preview = %d (len %d), want 200 with the object bytes", rec.Code, rec.Body.Len())
	}

	// mtime 轴:同 inode、同尺寸原地改写,显式前移 mtime——只动版本
	// 四元组的 mtime 腿。旧 token 必须拒。
	rewriteInPlace(t, e, "pics/a.png", string(body), mtimeAfter(t, e, "pics/a.png"))
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "pics/a.png", "objectToken": tok}, e.sess())
	if env := decodeEnvelope(t, rec); rec.Code != http.StatusGone || env.Code != CodeObjectDrifted {
		t.Fatalf("mtime-only rewrite + old token preview = %d %v, want 410 OBJECT_DRIFTED", rec.Code, env)
	}

	// 新观察重新绑定到改写后的对象。
	fresh := statTokenOf(t, e, "pics/a.png")
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "pics/a.png", "objectToken": fresh}, e.sess())
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("fresh token after rewrite = %d, want 200 rebinding the new version", rec.Code)
	}

	// 尺寸轴:同 inode、不同长度的原地改写,旧 token 同拒。
	oldTok := statTokenOf(t, e, "pics/a.png")
	rewriteInPlace(t, e, "pics/a.png", string(mkPreviewPNG(t, 16, 16)), mtimeAfter(t, e, "pics/a.png"))
	rec = e.post("/api/v1/files/preview", map[string]any{"rootId": "sp1", "path": "pics/a.png", "objectToken": oldTok}, e.sess())
	if env := decodeEnvelope(t, rec); rec.Code != http.StatusGone || env.Code != CodeObjectDrifted {
		t.Fatalf("size-changing rewrite + old token preview = %d %v, want 410 OBJECT_DRIFTED", rec.Code, env)
	}
}

// --- thumbnails -------------------------------------------------------------------------

func TestThumbnailContract(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "pics/a.png", "png-bytes")
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"
	e.preview.thumb = []byte{0x89, 'P', 'N', 'G'}

	rec := e.post("/api/v1/files/thumbnail", map[string]any{"rootId": "sp1", "path": "pics/a.png"}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("thumbnail = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("thumbnail content type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatal("thumbnail must carry nosniff")
	}
	if !bytes.Equal(rec.Body.Bytes(), e.preview.thumb) {
		t.Fatal("thumbnail bytes are not the surface's answer")
	}
	if e.preview.thumbnailSrc.Size == 0 {
		t.Fatal("thumbnail surface did not receive the opened source")
	}
	// Non-image kinds are an honest refusal (never a fabricated image).
	e.preview.kind, e.preview.mime = PreviewKindText, "text/plain; charset=utf-8"
	rec = e.post("/api/v1/files/thumbnail", map[string]any{"rootId": "sp1", "path": "pics/a.png"}, e.sess())
	if rec.Code != http.StatusUnprocessableEntity || decodeEnvelope(t, rec).Code != errs.CodeUnsupported {
		t.Fatalf("text thumbnail = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
	// The engine's typed failures forward verbatim (SERVER_BUSY stays 503).
	e.preview.kind, e.preview.mime = PreviewKindImage, "image/png"
	e.preview.thumbErr = errs.E(errs.CodeServerBusy, "content: budget in use")
	rec = e.post("/api/v1/files/thumbnail", map[string]any{"rootId": "sp1", "path": "pics/a.png"}, e.sess())
	if rec.Code != http.StatusServiceUnavailable || decodeEnvelope(t, rec).Code != errs.CodeServerBusy {
		t.Fatalf("busy thumbnail = %d %v", rec.Code, decodeEnvelope(t, rec))
	}
}

// TestThumbnailVerticalRealEngine runs the true vertical slice: a real PNG
// on the real domain datapath, the real content engine behind the api
// projection — the answer is a decodable PNG within the bounding box.
func TestThumbnailVerticalRealEngine(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "pics/real.png", string(mkPreviewPNG(t, 800, 400)))
	engine, err := content.NewPreviewEngine(content.PreviewConfig{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := files.OpenRoot(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	svc, err := NewFilesService(FilesDeps{
		Gateway:        filesStubGateway{roots: map[string]*files.Root{"sp1": root}},
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        filesPreviewRealEngineSurface{engine: engine},
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	data, err := json.Marshal(map[string]any{"rootId": "sp1", "path": "pics/real.png"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/files/thumbnail", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("vertical thumbnail = %d %s", rec.Code, rec.Body.String())
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("vertical thumbnail is not a decodable PNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 256 || b.Dy() != 128 {
		t.Fatalf("vertical thumbnail dims = %dx%d, want 256x128", b.Dx(), b.Dy())
	}
	// The thumbnail of a gradient keeps gradient structure (a real average,
	// not a blank): corners differ along the encoded gradient axis.
	c0 := rgbaKeyAt(img, 0, 0)
	c1 := rgbaKeyAt(img, b.Dx()-1, b.Dy()-1)
	if c0 == c1 {
		t.Fatal("thumbnail flattened all structure — not a real downscale")
	}
}

// TestPreviewVerticalTextSample runs the real text-sample leg end to end:
// multibyte content truncated mid-rune is served rune-aligned.
func TestPreviewVerticalTextSample(t *testing.T) {
	e := newFilesEnv(t)
	full := strings.Repeat("汉", 100)
	e.write(t, "docs/cjk.txt", full)
	engine, err := content.NewPreviewEngine(content.PreviewConfig{MaxTextSampleBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	root, err := files.OpenRoot(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	svc, err := NewFilesService(FilesDeps{
		Gateway:        filesStubGateway{roots: map[string]*files.Root{"sp1": root}},
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        filesPreviewRealEngineSurface{engine: engine},
		ReadAuthorizer: &filesStubReadAuth{},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	data, err := json.Marshal(map[string]any{"rootId": "sp1", "path": "docs/cjk.txt"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/files/preview", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("vertical text sample = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("sample content type = %q", got)
	}
	body := rec.Body.Bytes()
	if len(body) > 100 || len(body)%3 != 0 || string(body) != full[:len(body)] {
		t.Fatalf("sample = %d bytes, not a rune-aligned head", len(body))
	}
}

// --- small helpers -------------------------------------------------------------------

func mkPreviewPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 255 / max(1, w-1)), G: uint8(y * 255 / max(1, h-1)), B: 0x30, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func rgbaKeyAt(img image.Image, x, y int) [4]uint32 {
	r, g, b, a := img.At(x, y).RGBA()
	return [4]uint32{r, g, b, a}
}

// naslo-nyvk:preview 字节流接入会话撤销拆流缝——image/video 预览的逐块拷贝
// 在写出第一块前登记进活动流注册表,单会话撤销(键 = 持久化 token 哈希)
// 即中断拷贝(read/archive 面钉测同形状;§6.1 撤销即时生效)。
func TestPreviewStreamIsRegisteredForSessionRevocation(t *testing.T) {
	streams := appstream.NewRegistry()
	e := newFilesStreamTestEnv(t, streams)
	e.preview.kind = PreviewKindImage
	e.preview.mime = "image/png"
	e.write(t, "pic.bin", strings.Repeat("a", streamBufferSize+32))
	body, err := json.Marshal(map[string]any{"rootId": "sp1", "path": "pic.bin"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/preview", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	writer := &archiveBlockingWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan struct{})
	go func() { e.handler.ServeHTTP(writer, req); close(done) }()
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview stream did not start")
	}
	if n := streams.CancelSession("hash:" + filesTestSession); n != 1 {
		t.Fatalf("active stream registrations=%d, want 1", n)
	}
	close(writer.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked preview stream did not stop")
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

// TestPreviewStreamTruncatesOnMidStreamVersionDrift(naslo-v1hij):流式预览
// 的逐块版本复检——原地改写在流中落地(observe 报出与开桶 pinned 不同
// 的版本四元组)时,该块起截断为诚实短体,绝不拼接不同版本;观察不可得
// 同样截断(fail closed,read 面 copyVersionedRange 同款)。
func TestPreviewStreamTruncatesOnMidStreamVersionDrift(t *testing.T) {
	pinned := ObjectVersion{Dev: 1, Ino: 2, MtimeNs: 100, Size: 4096}
	drifted := pinned
	drifted.MtimeNs = 200 // same-inode in-place rewrite is a different version

	// 第一块后版本漂移:只应送出第一块。
	calls := 0
	observeDrift := func() (ObjectVersion, bool) {
		calls++
		if calls > 1 {
			return drifted, true
		}
		return pinned, true
	}
	payload := bytes.Repeat([]byte("x"), streamBufferSize*3)
	var out bytes.Buffer
	buf := make([]byte, streamBufferSize)
	copyPreviewRange(context.Background(), &out, bytes.NewReader(payload), buf, pinned, observeDrift)
	if out.Len() != streamBufferSize {
		t.Fatalf("drifted stream delivered %d bytes, want exactly the first chunk (%d)", out.Len(), streamBufferSize)
	}

	// 观察不可得:fail closed,零字节送出。
	observeBroken := func() (ObjectVersion, bool) { return ObjectVersion{}, false }
	var out2 bytes.Buffer
	copyPreviewRange(context.Background(), &out2, bytes.NewReader(payload), buf, pinned, observeBroken)
	if out2.Len() != 0 {
		t.Fatalf("unobservable version delivered %d bytes, want 0 (fail closed)", out2.Len())
	}

	// 版本全程一致:全量送达(回归腿)。
	observeStable := func() (ObjectVersion, bool) { return pinned, true }
	var out3 bytes.Buffer
	copyPreviewRange(context.Background(), &out3, bytes.NewReader(payload), buf, pinned, observeStable)
	if !bytes.Equal(out3.Bytes(), payload) {
		t.Fatalf("stable stream delivered %d bytes, want the full %d", out3.Len(), len(payload))
	}
}
