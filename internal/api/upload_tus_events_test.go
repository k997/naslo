//go:build linux

package api

// upload_tus_events_test.go — tus 面变更提示接缝钉测(naslo-d7jh)。
//
// 网关与发布器都是 stub:钉的是 tus 传输面自己的合同——发布位与发布
// 效果可见点逐位对齐:
//
//	PATCH 最后一块内联 commit 成功 → 发一次(父目录;根下目标 "")
//	PATCH 最后一块 UNCERTAIN(效果已可见)→ 先于 503 呈现发一次
//	PATCH 中间块 / creation(非零字节)→ 不发(staging 不可见)
//	commit 非 UNCERTAIN 拒绝 → 不发(什么都没发布)
//	零字节 creation 内联 commit 成功 / UNCERTAIN → 同位各发一次
//	成功结果缺 rootId → 不猜根、不发事件
//	NewUploadsRouter 必须把 UploadDeps.Events 透传进 tus 面(本票缺口)

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// recordingPublisher 是变更提示接缝的记录桩(原宿 upload_events_test.go,
// 旧私有上传面退役后由本文件持有)。mu 覆盖 published 的全部读写:
// 通知类发布者在产品自有 goroutine 上回调本桩(files_batch_events 观察者、
// 批终态竖切的 notifier.Run),测试断言的 recorded() 读与之并发——无锁即
// CI race lane 的 DATA RACE(naslo-6tbiy,run 50846741386)。桩只加锁,
// 不弱化任何断言。
type recordingPublisher struct {
	mu        sync.Mutex
	published [][2]string
}

func (p *recordingPublisher) PublishFileChanged(rootID, dirRel string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.published = append(p.published, [2]string{rootID, dirRel})
}

func (p *recordingPublisher) recorded() [][2]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][2]string(nil), p.published...)
}

// TestTusPatchPublishesFileChangedOnCommit pins the success leg: the final
// PATCH publishes exactly once with the target's parent directory, a
// root-level target maps to "", and a mid-stream PATCH publishes nothing.
func TestTusPatchPublishesFileChangedOnCommit(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-ev", State: "ACTIVE", TotalSize: 8, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-ev", State: "COMMITTED", RootID: "spc-tus", PublishedPath: "docs/a.bin", Revision: 2,
		},
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-ev", "12345678", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("final PATCH = %d body=%s, want 204", rec.Code, rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"spc-tus", "docs"} {
		t.Fatalf("final PATCH published %v, want one (spc-tus, docs)", calls)
	}

	// 根下目标:dirRel 约定 ""(根目录本身可再列举)。
	gw2 := &tusFakeGateway{
		session: UploadSessionView{UID: "up-root", State: "ACTIVE", TotalSize: 4, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-root", State: "COMMITTED", RootID: "spc-tus", PublishedPath: "root.bin", Revision: 2,
		},
	}
	pub2 := &recordingPublisher{}
	h2 := tusHarnessWithEvents(t, gw2, pub2)
	rec = tusReq(t, h2, http.MethodPatch, "/api/v1/uploads/up-root", "abcd", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("root-level PATCH = %d, want 204", rec.Code)
	}
	if calls := pub2.recorded(); len(calls) != 1 || calls[0] != [2]string{"spc-tus", ""} {
		t.Fatalf("root-level PATCH published %v, want one (spc-tus, \"\")", calls)
	}

	// 中间块不发布(staging 不可见,与旧面 Create/Chunk 同语义)。
	gw3 := &tusFakeGateway{
		session: UploadSessionView{UID: "up-mid", State: "ACTIVE", TotalSize: 100, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-mid", State: "COMMITTED", RootID: "spc-tus", PublishedPath: "docs/mid.bin", Revision: 2,
		},
	}
	pub3 := &recordingPublisher{}
	h3 := tusHarnessWithEvents(t, gw3, pub3)
	rec = tusReq(t, h3, http.MethodPatch, "/api/v1/uploads/up-mid", "part", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("mid PATCH = %d, want 204", rec.Code)
	}
	if calls := pub3.recorded(); len(calls) != 0 {
		t.Fatalf("mid PATCH published %v, want none (staging is invisible)", calls)
	}
}

// TestTusPatchUncertainPublishesFileChanged pins the publish-window leg: a
// typed OPERATION_UNCERTAIN commit (the effect IS visible) publishes the
// change hint exactly once, before the 503 answer.
func TestTusPatchUncertainPublishesFileChanged(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-unc", State: "ACTIVE", TotalSize: 4, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-unc", State: "COMMIT_UNCERTAIN", RootID: "spc-tus",
			PublishedPath: "p/bin.bin", Revision: 2, Uncertain: true,
		},
		commitErr: errs.E(errs.CodeOperationUncertain,
			"upload: the destination is visible but its directory entry is not provably durable"),
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-unc", "abcd", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
		t.Fatalf("uncertain PATCH = %d body=%s, want 503", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "COMMIT_UNCERTAIN") {
		t.Fatalf("uncertain body lacks the adjudication word: %s", rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"spc-tus", "p"} {
		t.Fatalf("uncertain PATCH published %v, want one (spc-tus, p)", calls)
	}
}

// TestTusPatchCommitRefusalDoesNotPublish pins that a commit refusal other
// than OPERATION_UNCERTAIN (nothing was published) sends no change hint.
func TestTusPatchCommitRefusalDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session:   UploadSessionView{UID: "up-ref", State: "ACTIVE", TotalSize: 4, Frontier: 0},
		commitErr: errs.E(errs.CodeVersionConflict, "upload: revision mismatch — re-read the session"),
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-ref", "abcd", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("refused PATCH = %d, want %d", rec.Code, errs.CodeVersionConflict.HTTPStatus())
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("refused PATCH published %v, want none", calls)
	}
}

// TestTusZeroByteCreationPublishesFileChanged pins the zero-byte leg: the
// inline creation-time commit publishes exactly once before the 201 answer.
func TestTusZeroByteCreationPublishesFileChanged(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-zero", State: "PENDING", Revision: 1},
		commitRes: UploadCommitResult{
			UID: "up-zero", State: "COMMITTED", RootID: "spc-tus", PublishedPath: "root.bin", Revision: 2,
		},
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "0", "Upload-Metadata": "rootId c3BjLXR1cw==",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("zero-byte creation = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"spc-tus", ""} {
		t.Fatalf("zero-byte creation published %v, want one (spc-tus, \"\")", calls)
	}
}

// TestTusZeroByteUncertainPublishesFileChanged pins the zero-byte UNCERTAIN
// leg: the publish-window hint fires alongside the 503 creation answer (the
// resource Location contract is unchanged).
func TestTusZeroByteUncertainPublishesFileChanged(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-zero", State: "PENDING", Revision: 1},
		commitRes: UploadCommitResult{
			UID: "up-zero", State: "COMMIT_UNCERTAIN", RootID: "spc-tus",
			PublishedPath: "docs/z.bin", Revision: 2, Uncertain: true,
		},
		commitErr: errs.E(errs.CodeOperationUncertain, "upload: publish effect is visible but unproven"),
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "0", "Upload-Metadata": "rootId c3BjLXR1cw==",
	})
	if rec.Code != errs.CodeOperationUncertain.HTTPStatus() {
		t.Fatalf("zero-byte uncertain creation = %d body=%s, want 503", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != TusUploadsBasePath+"up-zero" {
		t.Fatalf("uncertain creation Location = %q, want %q", got, TusUploadsBasePath+"up-zero")
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"spc-tus", "docs"} {
		t.Fatalf("zero-byte uncertain creation published %v, want one (spc-tus, docs)", calls)
	}
}

// TestTusCommitWithoutRootIDDoesNotPublish pins the fail-closed event
// contract: a committed response without a Storage address cannot invalidate
// an unrelated Files root.
func TestTusCommitWithoutRootIDDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-noroot", State: "ACTIVE", TotalSize: 4, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-noroot", State: "COMMITTED", PublishedPath: "docs/report.pdf", Revision: 3,
		},
	}
	h := tusHarnessWithEvents(t, gw, pub)

	rec := tusReq(t, h, http.MethodPatch, "/api/v1/uploads/up-noroot", "abcd", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH without rootId = %d, want 204", rec.Code)
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("PATCH without rootId published %v, want none", calls)
	}
}

// TestUploadsRouterWiresEventsIntoTusFace is the vertical pin of the
// production bug (naslo-d7jh): NewUploadsRouter used to construct the tus
// face with TusDeps{Gateway} only — the Events seam wired into UploadDeps
// never reached the tus store, so web-UI tus uploads emitted no
// files.changed and the list never refreshed. The router must hand the
// publisher through: a full tus creation+PATCH through the dual-face router
// publishes exactly once.
func TestUploadsRouterWiresEventsIntoTusFace(t *testing.T) {
	pub := &recordingPublisher{}
	gw := &tusFakeGateway{
		session: UploadSessionView{UID: "up-router", State: "ACTIVE", TotalSize: 8, Frontier: 0},
		commitRes: UploadCommitResult{
			UID: "up-router", State: "COMMITTED", RootID: "spc-router", PublishedPath: "r.bin", Revision: 2,
		},
	}
	router, err := NewUploadsRouter(UploadDeps{
		Gateway:  gw,
		Sessions: pinResolver{allow: true},
		Events:   pub,
		Now:      func() time.Time { return time.Unix(0, 0) },
	})
	if err != nil {
		t.Fatalf("router: %v", err)
	}

	rec := tusReq(t, router, http.MethodPost, "/api/v1/uploads/", "", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": "8", "Upload-Metadata": "rootId c3BjLXJvdXRlcg==",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("tus creation via router = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("creation published %v, want none (staging is invisible)", calls)
	}
	rec = tusReq(t, router, http.MethodPatch, "/api/v1/uploads/up-router", "12345678", map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("tus PATCH via router = %d body=%s, want 204", rec.Code, rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"spc-router", ""} {
		t.Fatalf("router-wired tus face published %v, want one (spc-router, \"\")", calls)
	}
}
