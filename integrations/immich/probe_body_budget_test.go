package immich

// probe_body_budget_test.go — naslo-l60k:有界数据面(MaxProbeBodyBytes)
// 上的小 JSON 应答读一律带超界显式 typed 拒绝,与 probeGet(health.go)
// 同形。截断体不得被误报成「契约形状漂移」——观测事实是「体超预算,
// 不是本契约的端点」,不是「形状不对」。逐传输原语钉(经公共入面):
// postJSON(Login)、apiKeyDoJSON(Libraries)、bearerGetJSON(AssetDetail)、
// doExpectStatusDecoded(UpdateAssets)、doExpectStatus(DeleteAlbum)、
// UploadAsset / UploadAssetStream(上传应答面)。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// oversizeJSONBody 造一个「合法 JSON 但超出 MaxProbeBodyBytes」的应答体
// (字符串字段填充——证明拒绝理由是预算超界,不是形状不可解析)。
func oversizeJSONBody(head, tail string) string {
	return head + strings.Repeat("x", MaxProbeBodyBytes+64) + tail
}

// requireBudgetRejection 钉三件事:typed DEPENDENCY_BLOCKED、消息携带
// 预算超界观测、不出现契约形状漂移词。
func requireBudgetRejection(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: oversized body accepted", what)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("%s: oversized body not typed DEPENDENCY_BLOCKED: %v", what, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "exceeds") || !strings.Contains(msg, "budget") {
		t.Fatalf("%s: oversized body not rejected as a budget breach: %v", what, err)
	}
	if strings.Contains(msg, "pinned contract shape") {
		t.Fatalf("%s: budget breach misreported as contract shape drift: %v", what, err)
	}
}

func TestSmallJSONFacesRejectOversizedBodies(t *testing.T) {
	t.Run("postJSON via Login", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(oversizeJSONBody(`{"accessToken":"`, `","userId":"u-1","isAdmin":false}`)))
		}))
		defer srv.Close()
		_, err := Login(context.Background(), srv.Client(), srv.URL, "user@x", "pw")
		requireBudgetRejection(t, "login", err)
	})

	t.Run("apiKeyDoJSON via Libraries", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(oversizeJSONBody(`[{"id":"lib-1","name":"`, `"}]`)))
		}))
		defer srv.Close()
		_, err := Libraries(context.Background(), srv.Client(), srv.URL, "mgmt-key")
		requireBudgetRejection(t, "libraries", err)
	})

	t.Run("bearerGetJSON via AssetDetail", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(oversizeJSONBody(`{"id":"asset-1","originalFileName":"`, `"}`)))
		}))
		defer srv.Close()
		_, err := AssetDetail(context.Background(), srv.Client(), srv.URL, "tok", "asset-1")
		requireBudgetRejection(t, "asset detail", err)
	})

	t.Run("doExpectStatusDecoded via UpdateAssets", func(t *testing.T) {
		// 超界 stimulus 用 200+大体:204 的响应体被 net/http 丢弃,送不到
		// 客户端;预算检查钉在状态接受之前——任何状态的超界体都是"不是本
		// 契约的端点"。
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/assets" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(oversizeJSONBody(`{"pad":"`, `"}`)))
		}))
		defer srv.Close()
		fav := true
		err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "tok", []string{"asset-1"}, AssetPatch{IsFavorite: &fav})
		requireBudgetRejection(t, "asset bulk update", err)
	})

	t.Run("doExpectStatus via DeleteAlbum", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(oversizeJSONBody(`{"pad":"`, `"}`)))
		}))
		defer srv.Close()
		err := DeleteAlbum(context.Background(), srv.Client(), srv.URL, "tok", "9f0e6f65-2f4a-4a17-9a12-3b6c8d90e001")
		requireBudgetRejection(t, "album delete", err)
	})

	t.Run("UploadAsset response face", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(oversizeJSONBody(`{"id":"asset-1","status":"`, `"}`)))
		}))
		defer srv.Close()
		_, err := UploadAsset(context.Background(), srv.Client(), srv.URL, "tok", UploadAssetInput{
			AssetData: []byte("bytes"), Filename: "a.png",
			FileCreatedAt:  time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC),
			FileModifiedAt: time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC),
		})
		requireBudgetRejection(t, "upload", err)
	})

	t.Run("UploadAssetStream response face", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			_ = r.Body.Close()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(oversizeJSONBody(`{"id":"asset-1","status":"`, `"}`)))
		}))
		defer srv.Close()
		_, err := UploadAssetStream(context.Background(), srv.Client(), srv.URL, "tok",
			UploadMeta{Filename: "a.png", FileCreatedAt: "2026-10-06T00:00:00Z", FileModifiedAt: "2026-10-06T00:00:00Z"},
			"", "image/png", strings.NewReader("bytes"))
		requireBudgetRejection(t, "stream upload", err)
	})
}
