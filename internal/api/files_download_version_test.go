//go:build linux

package api

// files_download_version_test.go — 下载主读面版本钉扎钉测(naslo-hgxs)。
//
// §6.2「下载与预览流式返回并支持适当的续传,文件改变时重新开始而非拼接
// 不同版本」的主读面落地:objectToken 绑定从身份粒度(dev/ino)升级为版本
// 粒度(dev/ino/mtime/size),read 应答铸造强 ETag 并处理 If-Range,流式
// 拷贝以 Observe() 复检、版本漂移即截断(短于 Content-Length,客户端按
// 截断重开,绝不把两个版本拼成一个 200/206)。
//
// 场景构造纪律:同 inode 原地改写用「同尺寸改写 + os.Chtimes 显式前移
// mtime」或「改尺寸」制造确定性版本变化——内核粗粒度时钟下两次快速写入
// 可能落在同一 mtime tick,显式 utimensat 的时间戳是精确值,测试不依赖
// 睡眠跨越 tick(不造 flaky)。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rewriteInPlace truncates-and-rewrites rel THROUGH THE SAME INODE (the
// SMB-style in-place edit the bug stitches across) and pins mtime strictly
// later via utimensat: the version change is deterministic regardless of the
// kernel's coarse timestamp clock.
func rewriteInPlace(t *testing.T, e *filesEnv, rel, content string, mtime time.Time) {
	t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// mtimeAfter returns a timestamp strictly after the file's current mtime
// (explicit utimensat values are exact, so any +1ns bound is deterministic).
func mtimeAfter(t *testing.T, e *filesEnv, rel string) time.Time {
	t.Helper()
	fi, err := os.Stat(filepath.Join(e.dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime().Add(time.Second)
}

// Same-inode in-place rewrite between two Range legs of one download: the
// OLD token's continuation must refuse (410 OBJECT_DRIFTED — the observation
// quotes a version that no longer holds), never serve the new bytes at the
// old offsets. Both the mtime axis (same-size rewrite) and the size axis
// (length change) refuse; a FRESH stat re-observes and streams the new
// version. Tokens minted by list are version-bound the same way.
func TestHGXSTokenRangeContinuationRefusedAfterInPlaceRewrite(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.bin", "AAAA-v1--") // 9 bytes
	tok := statTokenOf(t, e, "docs/a.bin")

	// Leg 1 of the download: bytes [0,4] of v1.
	rec := readWith(t, e, "docs/a.bin", tok, "bytes=0-4")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "AAAA-" {
		t.Fatalf("first range leg = %d %q", rec.Code, rec.Body.String())
	}

	// Same-inode rewrite, SAME SIZE (only mtime moves — explicit Chtimes).
	rewriteInPlace(t, e, "docs/a.bin", "BBBB-v2--", mtimeAfter(t, e, "docs/a.bin"))

	// Leg 2 with the OLD token: the stitched answer would be "AAAA-" +
	// "v2--"; the pinned answer is a typed refusal.
	rec = readWith(t, e, "docs/a.bin", tok, "bytes=5-")
	if rec.Code != http.StatusGone {
		t.Fatalf("same-size rewrite + old token continuation = %d %q, want 410", rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != CodeObjectDrifted {
		t.Fatalf("same-size rewrite code = %v, want OBJECT_DRIFTED", env.Code)
	}
	if strings.Contains(rec.Body.String(), "v2--") {
		t.Fatalf("refused continuation leaked new-version bytes: %q", rec.Body.String())
	}

	// A fresh observation rebinds and streams the NEW version in full.
	fresh := statTokenOf(t, e, "docs/a.bin")
	rec = readWith(t, e, "docs/a.bin", fresh, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "BBBB-v2--" {
		t.Fatalf("fresh token after rewrite = %d %q", rec.Code, rec.Body.String())
	}

	// Size axis: a length-changing in-place rewrite refuses the old token
	// even on a full (non-range) read.
	oldTok := statTokenOf(t, e, "docs/a.bin")
	rewriteInPlace(t, e, "docs/a.bin", "CCCC-v3-longer", mtimeAfter(t, e, "docs/a.bin"))
	rec = readWith(t, e, "docs/a.bin", oldTok, "")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectDrifted {
		t.Fatalf("size-changing rewrite + old token = %d %v, want 410 OBJECT_DRIFTED",
			rec.Code, decodeEnvelope(t, rec))
	}

	// Tokens minted by LIST carry the same version pin.
	e.write(t, "docs/c.bin", "list-v1")
	listTok := listEntryToken(t, e, "docs", "c.bin")
	rewriteInPlace(t, e, "docs/c.bin", "list-v2", mtimeAfter(t, e, "docs/c.bin"))
	rec = readWith(t, e, "docs/c.bin", listTok, "bytes=0-3")
	if rec.Code != http.StatusGone || decodeEnvelope(t, rec).Code != CodeObjectDrifted {
		t.Fatalf("list-minted token after rewrite = %d %v, want 410 OBJECT_DRIFTED",
			rec.Code, decodeEnvelope(t, rec))
	}
}

// listEntryToken fetches one entry's objectToken from a list page.
func listEntryToken(t *testing.T, e *filesEnv, dir, name string) string {
	t.Helper()
	rec := e.post("/api/v1/files/list", map[string]any{"rootId": "sp1", "path": dir}, e.sess())
	if rec.Code != http.StatusOK {
		t.Fatalf("list %q = %d: %s", dir, rec.Code, rec.Body.String())
	}
	var out struct {
		Entries []struct {
			Name        string `json:"name"`
			ObjectToken string `json:"objectToken"`
		} `json:"entries"`
	}
	decodeBody(t, rec, &out)
	for _, en := range out.Entries {
		if en.Name == name {
			if en.ObjectToken == "" {
				t.Fatalf("entry %q carries no objectToken", name)
			}
			return en.ObjectToken
		}
	}
	t.Fatalf("entry %q not listed", name)
	return ""
}

// readWithIfRange is readWith plus the ifRange field (the JSON mirror of the
// If-Range header, the same way "range" mirrors Range).
func readWithIfRange(t *testing.T, e *filesEnv, path, token, rng, ifRange string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"rootId": "sp1", "path": path}
	if token != "" {
		body["objectToken"] = token
	}
	if rng != "" {
		body["range"] = rng
	}
	if ifRange != "" {
		body["ifRange"] = ifRange
	}
	return e.post("/api/v1/files/read", body, e.sess())
}

// The read face mints a STRONG ETag off the opened handle's version and
// honors If-Range: a continuation whose If-Range no longer matches restarts
// from byte 0 (full 200 — the HTTP "serve the whole thing" answer), a
// matching If-Range keeps the 206, and a non-matching (or weak) validator
// never stitches.
func TestHGXSIfRangeRestartOnVersionChange(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.bin", "AAAA-v1----") // 11 bytes

	rec := readWith(t, e, "docs/a.bin", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("full read = %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) || strings.HasPrefix(etag, "W/") {
		t.Fatalf("read must mint a strong quoted ETag, got %q", etag)
	}

	// Matching If-Range: the range is honored (206 partial).
	rec = readWithIfRange(t, e, "docs/a.bin", "", "bytes=0-3", etag)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "AAAA" {
		t.Fatalf("matching ifRange = %d %q, want 206 partial", rec.Code, rec.Body.String())
	}

	// Same-inode rewrite: the old ETag no longer matches → the range is
	// IGNORED and the whole new version streams (restart, not stitch).
	rewriteInPlace(t, e, "docs/a.bin", "BBBB-v2----", mtimeAfter(t, e, "docs/a.bin"))
	rec = readWithIfRange(t, e, "docs/a.bin", "", "bytes=4-", etag)
	if rec.Code != http.StatusOK {
		t.Fatalf("stale ifRange continuation = %d %q, want 200 full restart", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "BBBB-v2----" {
		t.Fatalf("stale ifRange body = %q, want the whole new version", rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Fatalf("restart must not carry Content-Range, got %q", cr)
	}

	// The new version carries a DIFFERENT strong ETag, and it re-enables
	// the range (206).
	rec = readWith(t, e, "docs/a.bin", "", "")
	newEtag := rec.Header().Get("ETag")
	if newEtag == "" || newEtag == etag {
		t.Fatalf("rewritten file must mint a different ETag: old %q new %q", etag, newEtag)
	}
	rec = readWithIfRange(t, e, "docs/a.bin", "", "bytes=4-", newEtag)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "-v2----" {
		t.Fatalf("matching new ifRange = %d %q, want 206", rec.Code, rec.Body.String())
	}

	// A weak or garbage If-Range never matches ours → full restart.
	for _, bad := range []string{`W/` + etag, `"bogus"`} {
		rec = readWithIfRange(t, e, "docs/a.bin", "", "bytes=0-3", bad)
		if rec.Code != http.StatusOK || rec.Body.String() != "BBBB-v2----" {
			t.Fatalf("ifRange %q = %d %q, want 200 full restart", bad, rec.Code, rec.Body.String())
		}
	}
}

// rewriteOnFirstWriteRecorder fires rewrite once the handler flushes its
// first stream chunk, simulating an SMB in-place edit landing MID-STREAM.
type rewriteOnFirstWriteRecorder struct {
	*httptest.ResponseRecorder
	rewrite func()
	fired   bool
}

func (r *rewriteOnFirstWriteRecorder) Write(p []byte) (int, error) {
	if !r.fired {
		r.fired = true
		r.rewrite()
	}
	return r.ResponseRecorder.Write(p)
}

// A rewrite that lands WHILE one response is streaming must truncate that
// response (short of Content-Length) — the client sees an incomplete body
// and restarts; the server never completes a 200/206 whose bytes straddle
// two versions. The rewrite keeps the SAME total size and bumps mtime
// explicitly, so only the version pin (not EOF/size effects) can catch it.
func TestHGXSMidStreamInPlaceRewriteTruncates(t *testing.T) {
	e := newFilesEnv(t)
	chunk := 128 << 10 // streamBufferSize: one Write per chunk
	v1 := strings.Repeat("A", 3*chunk)
	e.write(t, "big.bin", v1)

	path := filepath.Join(e.dir, "big.bin")
	rec := &rewriteOnFirstWriteRecorder{ResponseRecorder: httptest.NewRecorder()}
	rec.rewrite = func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		// Same length, different bytes: only the version pin sees this.
		if _, err := f.WriteString(strings.Repeat("B", 3*chunk)); err != nil {
			return
		}
		if err := f.Close(); err != nil {
			return
		}
		fi, err := os.Stat(path)
		if err != nil {
			return
		}
		_ = os.Chtimes(path, fi.ModTime().Add(time.Second), fi.ModTime().Add(time.Second))
	}
	req := httptest.NewRequest("POST", "/api/v1/files/read",
		strings.NewReader(`{"rootId":"sp1","path":"big.bin"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: e.sess()})
	e.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("mid-stream read = %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Len(); int64(got) >= int64(len(v1)) {
		t.Fatalf("stream completed across an in-place rewrite: %d bytes served of %d — version-mixed body must truncate",
			got, len(v1))
	}
}
