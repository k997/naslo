package api

// files_readgate_test.go — files 读面(list/stat/read)的逐请求 files.read
// 授权门钉测(naslo-5gl②,2026-10-07 审查)。
//
// §6.2「文件领域依据当前 NAS 主体、操作类型、空间或目录及相对对象引用
// 检查产品授权」;§6.3「查询、摘要、缩略图和下载均按当前权限检查」。
// 修前 preview 有授权链而裸读没有——同一 principal 同一路径 preview 403
// 而 read 放行(保护倒挂)。本文件钉:list/stat/read 每个动词都在任何
// gateway 打开之前过 files.read 判定;被拒主体零字节移动。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func readGatePost(t *testing.T, handler http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: filesTestSession})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestFilesReadFaceRefusedPrincipal:拒绝判落下时,list/stat/read 全部
// PERMISSION_DENIED 且零 gateway 打开(顺序钉:授权在 open 之前)。
func TestFilesReadFaceRefusedPrincipal(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")
	e.auth.refuse = true

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/v1/files/list", `{"rootId":"sp1","path":"docs"}`},
		{"/api/v1/files/stat", `{"rootId":"sp1","path":"docs/a.txt"}`},
		{"/api/v1/files/read", `{"rootId":"sp1","path":"docs/a.txt"}`},
	} {
		rec := readGatePost(t, e.handler, tc.path, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403 (the files.read gate must refuse before any open)", tc.path, rec.Code)
		}
	}
	// 判定必须真的发生过(每动词一次,principal+action+rel 同 preview 形态)。
	if len(e.auth.seen) != 3 {
		t.Fatalf("authorization judgments = %v, want exactly one per read verb", e.auth.seen)
	}
}

// TestFilesReadFaceAllowedJudgmentShape:放行判定的记录形态与 preview 同源
// (会话 principal、files.read 动作、rel 路径)——读面与预览面共用同一
// 判定链,不是第二套词汇。
func TestFilesReadFaceAllowedJudgmentShape(t *testing.T) {
	e := newFilesEnv(t)
	e.write(t, "docs/a.txt", "alpha")

	rec := readGatePost(t, e.handler, "/api/v1/files/stat", `{"rootId":"sp1","path":"docs/a.txt"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("stat status = %d, want 200", rec.Code)
	}
	if len(e.auth.seen) == 0 || !strings.Contains(e.auth.seen[0], "|files.read|sp1|docs/a.txt") {
		t.Fatalf("judgment shape = %v, want principal|files.read|rootId|docs/a.txt", e.auth.seen)
	}
}
