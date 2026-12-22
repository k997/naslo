package immich

// search_test.go — §6.8 搜索分页词的钉测(naslo-6xx.38)。词形按 v3.2.4
// 实机钉定(2026-10-09,遗留 e2e 栈 nas-fe5b640c8ad9dcc3,ghcr
// immich-server:v3.2.4,IMMICH_SOURCE_COMMIT=db355f79d,容器已停回原状):
//
//   - filter 面(本集成恒走的活面,isNewShapeRequest 因 filter 恒真)是
//     V3 cursor 翻页:请求词 cursor(上游 opaque token,首页缺席),应答词
//     assets.nextCursor(string|null,null=到底)。实测:无 size 首页
//     items=250 且 nextCursor="eyJvZmZzZXQiOjI1MH0"(默认 size=250);
//     cursor 步进到 nextCursor=null 收口(256 匹配集走 250+6 两页)。
//   - 顶层 page 是 DEPRECATED FLAT 词,与 filter 同发被上游 400 逐字拒绝:
//     "Deprecated field page cannot be combined with filter"——page 词
//     不得进入本集成请求体(官方 web 客户端 +page.svelte 走无 filter 的
//     legacy 面才用 page/nextPage;词形是 string "(page+1)"|null)。
//   - smart filter 面(searchSmartV3)单页:search.service.js 只 take 无
//     skip/offset,mapResponse 缺省 page → nextPage/nextCursor 恒 null。
//     本环境 ML 模型离线不可得(clip 模型下载 connection reset),smart
//     面行为以钉定镜像内编译产物 + 官方客户端源码为证据。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchAssetsCursorPaginationWords(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"assets":{"items":[{"id":"a1","type":"IMAGE"}],"nextCursor":"eyJvZmZzZXQiOjUwMH0"}}`))
	}))
	defer srv.Close()

	// 翻页词 cursor 逐字透传(仅 metadata 结构化面);应答 nextCursor
	// 逐字投影,非空 = 还有下一页。
	res, err := SearchAssets(context.Background(), srv.Client(), srv.URL, "tok", SearchInput{
		Type: "IMAGE", Cursor: "eyJvZmZzZXQiOjI1MH0",
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotBody["cursor"] != "eyJvZmZzZXQiOjI1MH0" {
		t.Fatalf("cursor word = %v, want verbatim passthrough", gotBody["cursor"])
	}
	if res.NextCursor != "eyJvZmZzZXQiOjUwMH0" {
		t.Fatalf("NextCursor = %q, want upstream word verbatim", res.NextCursor)
	}
	if len(res.Items) != 1 || res.Items[0].ID != "a1" {
		t.Fatalf("items projection = %+v", res.Items)
	}

	// 首页缺省:cursor 空 → 请求体不得出现 cursor 词(默认行为不变)。
	if _, err := SearchAssets(context.Background(), srv.Client(), srv.URL, "tok", SearchInput{Type: "IMAGE"}); err != nil {
		t.Fatal(err)
	}
	if _, present := gotBody["cursor"]; present {
		t.Fatalf("first page must not send cursor: %v", gotBody)
	}

	// 到底:上游 nextCursor null/缺席 → NextCursor 空串(诚实缺席)。
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"assets":{"items":[],"nextCursor":null}}`))
	}))
	defer srv2.Close()
	res2, err := SearchAssets(context.Background(), srv2.Client(), srv2.URL, "tok", SearchInput{Cursor: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if res2.NextCursor != "" {
		t.Fatalf("NextCursor = %q, want empty when upstream answers null", res2.NextCursor)
	}

	// 语义面(smart filter 面)上游无续页词:cursor 与 Term 同带是调用方
	// 契约错误,typed 拒绝(不静默丢弃词,也不把无意义的 cursor 打上游)。
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("smart face with cursor must be rejected before any upstream call")
	}))
	defer srv3.Close()
	if _, err := SearchAssets(context.Background(), srv3.Client(), srv3.URL, "tok", SearchInput{
		Term: "sunset", Cursor: "tok",
	}); err == nil {
		t.Fatal("cursor+term must be a typed rejection (smart face has no continuation word)")
	}
}
