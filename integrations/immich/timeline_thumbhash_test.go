package immich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// timeline_thumbhash_test.go — 缩略图缓存键词在 ref 面的钉测(naslo-p72a,
// 接 naslo-6xx.30):桶面列式应答的 thumbhash 列与记忆面 assets 词。钉的
// 是:列存在(base64 逐字透传)、null 词素→空串(上游词形 nullable,实机
// v3.2.4 逐字 "GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH")、列缺席→诚实缺省空串
// 不拒绝(原则 5:缺席是事实,不是形状漂移)。词只透传不折算,折算语义
// (c=<thumbhash> 缓存键)在 web 消费端。

func TestTimelineBucketThumbhashColumnDecode(t *testing.T) {
	// 列存在 + null 词素:zip 平行数组,null 不挪位(null→空串,逐位对应)。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"id":["a1","a2","a3"],` +
			`"thumbhash":["GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH",null,"TUI="],` +
			`"isTrashed":[false,false,false],"visibility":["timeline","timeline","timeline"]}`))
	}))
	defer srv.Close()

	refs, err := TimelineBucketAssets(context.Background(), srv.Client(), srv.URL, "tok", "2026-10-01")
	if err != nil {
		t.Fatalf("bucket assets: %v", err)
	}
	if len(refs) != 3 {
		t.Fatalf("refs = %+v, want 3", refs)
	}
	if refs[0].ID != "a1" || refs[0].Thumbhash != "GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH" {
		t.Fatalf("present thumbhash word drifted: %+v (base64 词逐字透传)", refs[0])
	}
	if refs[1].ID != "a2" || refs[1].Thumbhash != "" {
		t.Fatalf("null thumbhash must read as the empty string (honest absence): %+v", refs[1])
	}
	if refs[2].ID != "a3" || refs[2].Thumbhash != "TUI=" {
		t.Fatalf("zip drifted (null must not shift later words): %+v", refs[2])
	}

	// 列缺席:诚实缺省空串,不拒绝(上游词表收缩不是形状漂移;id 列缺席
	// 才是——那个钉在 timeline_filter_test.go)。
	bare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":["b1"],"isTrashed":[false],"visibility":["timeline"]}`))
	}))
	defer bare.Close()
	refs, err = TimelineBucketAssets(context.Background(), bare.Client(), bare.URL, "tok", "2026-10-01")
	if err != nil {
		t.Fatalf("bucket without thumbhash column must decode honestly: %v", err)
	}
	if len(refs) != 1 || refs[0].ID != "b1" || refs[0].Thumbhash != "" {
		t.Fatalf("absent column = empty word: %+v err=%v", refs, err)
	}
}

func TestMemoriesAssetsCarryThumbhash(t *testing.T) {
	// 记忆面 assets 是完整资产 DTO(v3.2.4),thumbhash 词 nullable 逐字;
	// 同一链路的 ref 投影(桶面同款词形:null/缺席→空串)。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"m1","data":{"year":2026},"type":"on_this_day",` +
			`"assets":[{"id":"a1","thumbhash":"QUJD"},{"id":"a2","thumbhash":null},{"id":"a3"}]}]`))
	}))
	defer srv.Close()

	memories, err := Memories(context.Background(), srv.Client(), srv.URL, "tok")
	if err != nil || len(memories) != 1 {
		t.Fatalf("memories = %+v err=%v", memories, err)
	}
	assets := memories[0].Assets
	if len(assets) != 3 {
		t.Fatalf("memory assets = %+v, want 3", assets)
	}
	if assets[0].ID != "a1" || assets[0].Thumbhash != "QUJD" {
		t.Fatalf("present thumbhash word drifted: %+v", assets[0])
	}
	if assets[1].ID != "a2" || assets[1].Thumbhash != "" {
		t.Fatalf("null thumbhash must read as the empty string: %+v", assets[1])
	}
	if assets[2].ID != "a3" || assets[2].Thumbhash != "" {
		t.Fatalf("absent thumbhash must read as the empty string: %+v", assets[2])
	}
}
