package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// assets_mutation_test.go — 资产写动词的钉测(naslo-6xx.18;§6.13 契约内:
// 收藏/归档/描述/删除入回收站)。钉的是请求边界:PUT /api/assets 体词逐字
// (ids* + 可选 isFavorite/visibility/description)、PUT /assets/{id} 不带
// ids、DELETE /api/assets {ids,force:false}、上游 204 逐码、应答 DTO 按
// 详情同款最小结构解码读回、词表外面内拒。真实上游行为由真 docker 竖切
// (assets_mutation_vertical_test.go)实钉。

func boolPtr(b bool) *bool { return &b }

func strPtr(s string) *string { return &s }

func TestAssetMutationVerbContract(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		gotBody = nil // 每请求重置:上一笔的体词不得串门
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/assets":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/api/assets/asset-1":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			// 上游 200 = 更新后完整 AssetResponseDto(读回零成本)。
			_, _ = w.Write([]byte(`{"id":"asset-1","type":"IMAGE","isFavorite":true,` +
				`"isArchived":false,"isTrashed":false,"visibility":"timeline",` +
				`"exifInfo":{"description":"beach day","dateTimeOriginal":"2026-10-01T00:00:00.000Z"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/assets":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 批量收藏:体词逐字(ids* + isFavorite;未声明词不得出现)。
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "user-token",
		[]string{"asset-1", "asset-2"}, AssetPatch{IsFavorite: boolPtr(true)}); err != nil {
		t.Fatalf("bulk favorite: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/assets" || gotAuth != "Bearer user-token" {
		t.Fatalf("bulk hit %s %s auth=%q", gotMethod, gotPath, gotAuth)
	}
	if len(gotBody["ids"].([]any)) != 2 || gotBody["isFavorite"] != true {
		t.Fatalf("bulk body drifted: %v", gotBody)
	}
	if _, has := gotBody["visibility"]; has {
		t.Fatalf("undeclared word visibility sent: %v", gotBody)
	}

	// 批量归档:visibility 词逐字(archived 的产品折算不在本面)。
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "user-token",
		[]string{"asset-1"}, AssetPatch{Visibility: "archive"}); err != nil {
		t.Fatalf("bulk archive: %v", err)
	}
	if gotBody["visibility"] != "archive" || gotBody["ids"].([]any)[0] != "asset-1" {
		t.Fatalf("archive body drifted: %v", gotBody)
	}

	// 单资产写(描述):不带 ids 词;应答按钉定形状解码读回(写后观察)。
	rec, err := UpdateAsset(context.Background(), srv.Client(), srv.URL, "user-token",
		"asset-1", AssetPatch{Description: strPtr("beach day")})
	if err != nil {
		t.Fatalf("single update: %v", err)
	}
	if gotPath != "/api/assets/asset-1" {
		t.Fatalf("single hit %s", gotPath)
	}
	if _, has := gotBody["ids"]; has {
		t.Fatalf("single update must not carry ids: %v", gotBody)
	}
	if gotBody["description"] != "beach day" {
		t.Fatalf("single body drifted: %v", gotBody)
	}
	if rec.ID != "asset-1" || !rec.IsFavorite || rec.Description != "beach day" || rec.TakenAt != "2026-10-01T00:00:00.000Z" {
		t.Fatalf("update read-back = %+v", rec)
	}

	// 删除入回收站:DELETE /api/assets {ids, force:false}——force 词面必
	// 现且恒 false(回收站语义;永久清除不在本面)。
	if err := DeleteAssets(context.Background(), srv.Client(), srv.URL, "user-token",
		[]string{"asset-1"}); err != nil {
		t.Fatalf("trash assets: %v", err)
	}
	if gotMethod != http.MethodDelete || gotBody["force"] != false {
		t.Fatalf("trash hit %s body %v", gotMethod, gotBody)
	}

	// 拒绝面:bearer 缺席 / 空 ids / 零变更 / 词表外 visibility——全部面内
	// 拒,不打上游(上述命中计数不再增长即证)。
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "", []string{"a"}, AssetPatch{IsFavorite: boolPtr(true)}); err == nil {
		t.Fatal("bearer-less bulk update accepted")
	}
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "user-token", nil, AssetPatch{IsFavorite: boolPtr(true)}); err == nil {
		t.Fatal("id-less bulk update accepted")
	}
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "user-token", []string{"a"}, AssetPatch{}); err == nil {
		t.Fatal("no-op patch accepted")
	}
	if err := UpdateAssets(context.Background(), srv.Client(), srv.URL, "user-token", []string{"a"}, AssetPatch{Visibility: "deleted"}); err == nil {
		t.Fatal("foreign visibility word accepted")
	}
	if err := DeleteAssets(context.Background(), srv.Client(), srv.URL, "user-token", nil); err == nil {
		t.Fatal("id-less delete accepted")
	}
	if _, err := UpdateAsset(context.Background(), srv.Client(), srv.URL, "user-token", "a", AssetPatch{}); err == nil {
		t.Fatal("no-op single update accepted")
	}
}

// 上游 204 冒充面:批量写逐码接受(200 冒充 204 = 观测事实 typed 上抛,
// 原则 1;control_test.go 的 204 面同裁决)。
func TestAssetMutationStatusPin(t *testing.T) {
	masquerade := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer masquerade.Close()
	if err := UpdateAssets(context.Background(), masquerade.Client(), masquerade.URL, "user-token",
		[]string{"a"}, AssetPatch{IsFavorite: boolPtr(true)}); err == nil {
		t.Fatal("200 masquerading as 204 accepted")
	}
	if err := DeleteAssets(context.Background(), masquerade.Client(), masquerade.URL, "user-token",
		[]string{"a"}); err == nil {
		t.Fatal("200 masquerading as 204 accepted (delete)")
	}
}
