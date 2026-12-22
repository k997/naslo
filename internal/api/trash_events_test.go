//go:build linux

package api

// trash_events_test.go — 回收站面 files.changed 发布钉测(naslo-nro6f):
// submit 发源目录一帧、restore 发恢复落点(目标)目录一帧;隔离区侧
// (.naslo-trash 保留段)不可列举,永不成帧;purge 提交/确认不发(回收站
// 命名空间不可浏览,裁决钉死);typed 拒绝(零效果)零帧。

import (
	"net/http"
	"testing"
	"time"

	"naslo/internal/errs"
)

func newTrashFixtureWithEvents(t *testing.T, pub *recordingPublisher) *trashFixture {
	t.Helper()
	f := &trashFixture{surface: &fakeTrashSurface{}}
	var events ChangePublisher
	if pub != nil {
		events = pub
	}
	svc, err := NewTrashService(TrashDeps{
		Surface:         f.surface,
		Sessions:        fakeTrashSessions{},
		Authorize:       func(SessionPrincipal) error { return nil },
		PolicyAuthorize: func(SessionPrincipal) error { return nil },
		Events:          events,
		Now: func() time.Time {
			n, _ := time.Parse(time.RFC3339Nano, "2026-10-05T12:00:00Z")
			return n
		},
	})
	if err != nil {
		t.Fatalf("trash service: %v", err)
	}
	f.svc = svc
	return f
}

// TestTrashSubmitPublishesSourceDirFrame pins the inbound leg: a successful
// submit (the same-FS atomic rename took effect) publishes exactly one
// frame for the ORIGIN directory — never the quarantine namespace.
func TestTrashSubmitPublishesSourceDirFrame(t *testing.T) {
	pub := &recordingPublisher{}
	f := newTrashFixtureWithEvents(t, pub)

	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/submit",
		`{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`,
		trashTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("submit = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"sp1", "docs"} {
		t.Fatalf("submit published %v, want one frame (sp1, docs)", calls)
	}
}

// TestTrashRestorePublishesTargetDirFrame pins the restore leg: a restored
// entry lands back at OriginRel — the frame names the TARGET directory the
// object re-entered.
func TestTrashRestorePublishesTargetDirFrame(t *testing.T) {
	pub := &recordingPublisher{}
	f := newTrashFixtureWithEvents(t, pub)

	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/tr-1/restore", "",
		trashTestCookies(false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	calls := pub.recorded()
	if len(calls) != 1 || calls[0] != [2]string{"sp1", "docs"} {
		t.Fatalf("restore published %v, want one frame (sp1, docs)", calls)
	}
}

// TestTrashRefusalDoesNotPublish pins the zero-effect leg: refused
// submit/restore publish nothing.
func TestTrashRefusalDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	f := newTrashFixtureWithEvents(t, pub)
	f.surface.submitEntryErr = errs.E(errs.CodeNotFound, "trash-test: the object is gone")
	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/submit",
		`{"folderUid":"fol-1","rootId":"sp1","path":"docs/a.txt"}`,
		trashTestCookies(false), map[string]string{"Content-Type": "application/json"})
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("refused submit = %d, want typed NOT_FOUND", rec.Code)
	}
	f.surface.restoreErr = errs.E(errs.CodeNotFound, "trash-test: the entry is gone")
	rec = f.trashDo(t, http.MethodPost, "/api/v1/files/trash/tr-absent/restore", "",
		trashTestCookies(false), nil)
	if rec.Code != errs.CodeNotFound.HTTPStatus() {
		t.Fatalf("refused restore = %d, want typed NOT_FOUND", rec.Code)
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("refusals published %v, want none", calls)
	}
}

// TestTrashPurgeDoesNotPublish pins the purge exclusion (裁决:回收站命名
// 空间不可浏览):purge submission and confirmation publish no directory
// frame even on success.
func TestTrashPurgeDoesNotPublish(t *testing.T) {
	pub := &recordingPublisher{}
	f := newTrashFixtureWithEvents(t, pub)
	rec := f.trashDo(t, http.MethodPost, "/api/v1/files/trash/purge", "",
		trashTestCookies(false), map[string]string{"Idempotency-Key": "purge-key-1"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("purge submit = %d body=%s, want 202", rec.Code, rec.Body.String())
	}
	if calls := pub.recorded(); len(calls) != 0 {
		t.Fatalf("purge submit published %v, want none", calls)
	}
}
