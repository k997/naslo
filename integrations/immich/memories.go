package immich

// memories.go / map.go / trash.go 同族 §6.10 面:回忆(On this day)、
// 地图标记、垃圾箱恢复。固定版本 OpenAPI(v3.2.4):
//
//	GET  /api/memories           → MemoryResponseDto[]
//	GET  /api/map/markers        → MapMarkerResponseDto[]
//	POST /api/trash/restore/assets(BulkIdsDto {ids})→ TrashResponseDto
//	POST /api/trash/empty        → TrashResponseDto{count}
//
// 词表事实(v3.2.4 逐字):MemoryResponseDto 无 title 词(id/createdAt/
// data{year}/assets/type/isSaved/showAt/hideAt/seenAt)——标题缺席是诚实
// 事实,不造展示词(原则 5)。地图标记的经纬是 lat/lon 词;产品投影的
// 字段名折算在装配适配器。Photos Trash 与 Files recycle bin 是不同业务
// 对象(§6.10 逐字),本面只动上游照片垃圾箱。

import (
	"context"
	"net/http"

	"naslo/internal/errs"
)

// MemoryRecord 是一条回忆的最小观测。
type MemoryRecord struct {
	ID     string
	Year   int64 // data.year(OnThisDayDto;上游当前唯一回忆类型)
	Assets []AssetRef
}

// Memories 读回 bearer 的回忆(§6.10;宽 DTO 按最小结构解码,assets 只取
// 引用;thumbhash 词逐字随行——naslo-p72a 记忆 ref 缩略 URL 的缓存键,
// nullable,null/缺席 = 空串,桶面同款词形)。
func Memories(ctx context.Context, client *http.Client, baseURL, bearer string) ([]MemoryRecord, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "memories listing requires the session bearer", "field", "bearer")
	}
	var raw []struct {
		ID   string `json:"id"`
		Data struct {
			Year int64 `json:"year"`
		} `json:"data"`
		Assets []struct {
			ID        string  `json:"id"`
			Thumbhash *string `json:"thumbhash"`
		} `json:"assets"`
	}
	if err := bearerGetJSON(ctx, client, baseURL, "/api/memories", bearer, &raw); err != nil {
		return nil, err
	}
	out := make([]MemoryRecord, len(raw))
	for i, m := range raw {
		refs := make([]AssetRef, len(m.Assets))
		for j, a := range m.Assets {
			var thumbhash string
			if a.Thumbhash != nil {
				thumbhash = *a.Thumbhash
			}
			refs[j] = AssetRef{ID: a.ID, Thumbhash: thumbhash}
		}
		out[i] = MemoryRecord{ID: m.ID, Year: m.Data.Year, Assets: refs}
	}
	return out, nil
}

// MapMarker 是一个地图标记的最小观测(MapMarkerResponseDto 逐字)。
type MapMarker struct {
	AssetID string  `json:"id"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	City    string  `json:"city"`
	Country string  `json:"country"`
}

// MapMarkers 读回 bearer 的地图标记(§6.10)。
func MapMarkers(ctx context.Context, client *http.Client, baseURL, bearer string) ([]MapMarker, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "map markers require the session bearer", "field", "bearer")
	}
	var out []MapMarker
	if err := bearerGetJSON(ctx, client, baseURL, "/api/map/markers", bearer, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// TrashRestoreAssets 把资产从照片垃圾箱恢复(§6.10 POST
// /trash/restore/assets;不是 /trash/restore——后者无体恢复全部,不在产
// 品路由词表)。上游回 TrashResponseDto{count},如实弃用(调用方以 204
// 呈现)。
func TrashRestoreAssets(ctx context.Context, client *http.Client, baseURL, bearer string, assetIDs []string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "trash restore requires the session bearer", "field", "bearer")
	}
	if len(assetIDs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "trash restore needs at least one asset id", "field", "assetIds")
	}
	return postJSON(ctx, client, baseURL, "/api/trash/restore/assets", bearer,
		map[string]any{"ids": assetIDs}, nil)
}

// TrashEmpty 清空 bearer 的照片垃圾箱(§6.10 POST /trash/empty)。
func TrashEmpty(ctx context.Context, client *http.Client, baseURL, bearer string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "trash empty requires the session bearer", "field", "bearer")
	}
	return postJSON(ctx, client, baseURL, "/api/trash/empty", bearer, nil, nil)
}
