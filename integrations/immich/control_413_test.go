package immich

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

// control_413_test.go — 上游 413(配额超限)的 typed 词钉测(naslo-6xx.20)。
// 上游存储配额打满时 POST /api/assets 回 413;折叠成无差别
// DEPENDENCY_BLOCKED 409 会把"配额满"说成"依赖坏了"——按 errs 既有
// PAYLOAD_TOO_LARGE 先例独立成词(413 进 413 出,观测即语义)。
func TestUpstream413TypedAsPayloadTooLarge(t *testing.T) {
	full := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte(`{"message":"Error: encountered error while creating asset: new row violates check parameter"}`))
	}))
	defer full.Close()

	_, err := UploadAsset(context.Background(), full.Client(), full.URL, "user-token", UploadAssetInput{
		AssetData:      []byte("png-bytes"),
		Filename:       "shot.png",
		FileCreatedAt:  time.Date(2026, 10, 8, 8, 0, 0, 0, time.UTC),
		FileModifiedAt: time.Date(2026, 10, 8, 8, 0, 0, 0, time.UTC),
	})
	if err == nil {
		t.Fatal("quota-full upload accepted")
	}
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("upstream 413 folded into %v, want typed PAYLOAD_TOO_LARGE (naslo-6xx.20 修前红:配额超限是无差别 DEPENDENCY_BLOCKED)", err)
	}

	// 流式上传面同词:同一上游事实,两条上传路径不得分叉。
	_, err = UploadAssetStream(context.Background(), full.Client(), full.URL, "user-token",
		UploadMeta{Filename: "shot.png", FileCreatedAt: "2026-10-08T08:00:00Z", FileModifiedAt: "2026-10-08T08:00:00Z"},
		"", "image/png", bytes.NewReader([]byte("png-bytes")))
	if err == nil {
		t.Fatal("quota-full stream upload accepted")
	}
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("stream upload upstream 413 folded into %v, want typed PAYLOAD_TOO_LARGE", err)
	}
}
