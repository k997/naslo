package api

// trash_batch_test.go — 批量回收站端点钉测(naslo-7wqby,35lga 裁决票 B):
// POST /api/v1/files/trash/batch 的会话门 401 逐字、幂等键纪律(缺席 428
// 域面零接触、超长 422)、形状门(rootId/items/逐项 path)、202 信封逐字
// (NORMAL Operation 行;kind files.trash.batch)、转发逐字(principal/
// folderUid/rootId/paths/key)、域 typed 拒绝逐字透传、路由 405。

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
)

// SubmitBatch 以最小 Operation 行形状实现(装配适配器的测试替身;转发
// 参数逐字可钉)。
func (f *fakeTrashSurface) SubmitBatch(_ context.Context, principal, folderUID, rootID string, paths []string, key string) (TrashPurgeView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchCalls++
	f.lastBatchPrincipal, f.lastBatchFolder, f.lastBatchRoot = principal, folderUID, rootID
	f.lastBatchPaths, f.lastBatchKey = paths, key
	if f.batchErr != nil {
		return TrashPurgeView{}, f.batchErr
	}
	return TrashPurgeView{
		UID:     "op-batch",
		Kind:    "files.trash.batch",
		Target:  "files/trash/batch",
		State:   "queued",
		Danger:  "NORMAL",
		Confirm: "NOT_REQUIRED",
	}, nil
}

func TestTrashBatchRequiresSession(t *testing.T) {
	f := newTrashFixture(t)
	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch",
		`{"folderUid":"fol-1","rootId":"sp1","items":[{"path":"a.txt"}]}`, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-session status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
	}
	env := trashTestEnvelope(t, rec)
	if env.Code != errs.CodeUnauthorized || env.Message != "trash: session required" {
		t.Fatalf("envelope = %v/%v, want UNAUTHORIZED verbatim", env.Code, env.Message)
	}
	if f.surface.batchCalls != 0 {
		t.Fatal("the session gate must run before the surface")
	}
}

func TestTrashBatchSubmitContract(t *testing.T) {
	f := newTrashFixture(t)
	body := `{"folderUid":"fol-1","rootId":"sp1","items":[{"path":"docs/a.txt"},{"path":"docs/sub"}]}`

	// 幂等键缺席:428,域面零接触(purge 提交同一纪律)。
	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch", body,
		[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}}, nil)
	if rec.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing key status = %d, want 428 (body %s)", rec.Code, rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Code != errs.CodePreconditionRequired {
		t.Fatalf("envelope code = %v, want PRECONDITION_REQUIRED", env.Code)
	}
	if f.surface.batchCalls != 0 {
		t.Fatal("a keyless submission must not reach the surface")
	}

	// 幂等键超长:422。
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch", body,
		[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}},
		map[string]string{HeaderIdempotencyKey: strings.Repeat("k", 201)})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("overlong key status = %d, want 422", rec.Code)
	}
	if f.surface.batchCalls != 0 {
		t.Fatal("an overlong key must not reach the surface")
	}

	// 形状门:rootId 缺席 / 空 items / 空 item path。
	for name, b := range map[string]string{
		"no rootId":    `{"folderUid":"fol-1","items":[{"path":"a.txt"}]}`,
		"empty items":  `{"folderUid":"fol-1","rootId":"sp1","items":[]}`,
		"empty path":   `{"folderUid":"fol-1","rootId":"sp1","items":[{"path":""}]}`,
		"missing path": `{"folderUid":"fol-1","rootId":"sp1","items":[{"src":"a.txt"}]}`,
	} {
		rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch", b,
			[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}},
			map[string]string{HeaderIdempotencyKey: "k-batch"})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422 (body %s)", name, rec.Code, rec.Body.String())
		}
	}
	if f.surface.batchCalls != 0 {
		t.Fatal("shape-refused submissions must not reach the surface")
	}

	// 受理:202 + 操作行信封逐字(NORMAL Operation,无确认门)。
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch", body,
		[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}},
		map[string]string{HeaderIdempotencyKey: "k-batch"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	want := `{"uid":"op-batch","kind":"files.trash.batch","target":"files/trash/batch","state":"queued","danger":"NORMAL","confirm":"NOT_REQUIRED"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("submit body =\n%s\nwant\n%s", got, want)
	}
	if f.surface.lastBatchPrincipal != "usr-admin" || f.surface.lastBatchFolder != "fol-1" ||
		f.surface.lastBatchRoot != "sp1" || f.surface.lastBatchKey != "k-batch" {
		t.Fatalf("forwarded = %v/%v/%v key %v", f.surface.lastBatchPrincipal, f.surface.lastBatchFolder, f.surface.lastBatchRoot, f.surface.lastBatchKey)
	}
	if len(f.surface.lastBatchPaths) != 2 || f.surface.lastBatchPaths[0] != "docs/a.txt" || f.surface.lastBatchPaths[1] != "docs/sub" {
		t.Fatalf("forwarded paths = %v", f.surface.lastBatchPaths)
	}

	// 域 typed 拒绝逐字透传(TRASH_DISABLED 的固定 409/BLOCKED 映射)。
	f2 := newTrashFixture(t)
	f2.surface.batchErr = errs.E(files.CodeTrashDisabled, "trash-test: the folder does not have the trash enabled")
	rec = f2.trashDo(t, http.MethodPost, "/api/v1/files/trash/batch", body,
		[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}},
		map[string]string{HeaderIdempotencyKey: "k-batch"})
	if rec.Code != errs.Code(files.CodeTrashDisabled).HTTPStatus() {
		t.Fatalf("typed refusal status = %d, want %d (body %s)", rec.Code, errs.Code(files.CodeTrashDisabled).HTTPStatus(), rec.Body.String())
	}
	if env := trashTestEnvelope(t, rec); env.Code != files.CodeTrashDisabled {
		t.Fatalf("refusal envelope code = %v, want TRASH_DISABLED verbatim", env.Code)
	}
}

func TestTrashBatchMethodNotAllowed(t *testing.T) {
	f := newTrashFixture(t)
	rec := f.trashDo(t, http.MethodGet, "/api/v1/files/trash/batch", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: trashTestSession}}, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}
}
