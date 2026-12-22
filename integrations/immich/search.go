package immich

// search.go — §6.8 搜索客户端面。固定版本 OpenAPI(v3.2.4):
//
//	POST /api/search/metadata(MetadataSearchDto)→ SearchAssetResponseDto
//	POST /api/search/smart   (SmartSearchDto)     → SearchAssetResponseDto
//
// 职责分界(§6.8 逐字):自然语言/语义 → /search/smart(query);日期、
// 类型、收藏、人物、位置、相册等结构化筛选 → /search/metadata。CLIP/
// vector 索引不复制,事实源是上游已有索引。
//
// 词表钉定(v3.2.0 起):顶层过滤字段(albumIds/city/country/takenAfter/
// originalFileName/type/isFavorite…)全部 DEPRECATED,活面是结构化
// filter(SearchFilter):{originalFileName:{eq}}, {personIds:{any:[…]}},
// {type:{eq:"IMAGE"|"VIDEO"|"AUDIO"|"OTHER"}}, {city:{eq}}, {country:{eq}},
// {takenAt:{gte,lte}}, {isFavorite:{eq}}, {visibility:{ne:"archive"}}。
// (assets.go 的文件名钉测与 apps 的 immich 契约矩阵已对 filter 形状实机
// 钉死。)
//
// 普通用户搜索显式排除 locked,避免 v3.2.4 把可能命中 locked 的过滤
// 视为需要 elevated permission。WithArchived=false 还排除 archive;
// WithArchived=true 保留 archive。响应
// 是 {assets:{items,…}} 嵌套形状;withExif=true 让详情词(城市/国家/描述)
// 随行,免二次往返。
//
// 分页词(naslo-6xx.38,v3.2.4 实机钉定,词形与票面假设不同,见下):本
// 集成恒带 filter(isNewShapeRequest 恒真),上游把 metadata 路由进 V3
// cursor 面——翻页词是 cursor(请求,上游 opaque token)与
// assets.nextCursor(应答,string|null,null=到底),默认 size=250(实测
// 首页 250 items + nextCursor="eyJvZmZzZXQiOjI1MH0",cursor 步进到 null
// 收口)。票面假设的 page/nextPage 是 legacy 面词:page 与 filter 同发
// 被上游 400 逐字拒绝("Deprecated field page cannot be combined with
// filter"),官方 web 客户端只在无 filter 的 legacy 面用它们;本集成不送
// page。smart filter 面(searchSmartV3)上游单页,无任何续页词(nextPage/
// nextCursor 恒 null)——NextCursor 恒空 = 上游无续页能力,如实缺席。

import (
	"context"
	"encoding/json"
	"net/http"

	"naslo/internal/errs"
)

// SearchInput 是一次搜索的集成侧声明(产品面过滤词的镜像;Term 非空走
// 语义面,其余字段进结构化 filter,两类可同带)。
type SearchInput struct {
	Term         string
	PersonID     string
	AlbumID      string
	Type         string // AssetTypeEnum 词表:IMAGE|VIDEO|AUDIO|OTHER
	City         string
	Country      string
	TakenAfter   string // RFC3339(DateFilter 词法)
	TakenBefore  string
	Favorite     *bool
	WithArchived bool
	Limit        int    // 0 = 上游缺省(size 不送;上游默认 250,最大 1000)
	Cursor       string // 上游 V3 cursor token(结构化面翻页;空 = 首页;与 Term 同带是契约错误)
}

// SearchResult 是一次搜索的应答投影。NextCursor 是上游 assets.nextCursor
// 的逐字词形(空 = 上游 null/缺席 = 到底;语义面恒空——上游 smart filter
// 面单页,无续页词)。
type SearchResult struct {
	Items      []AssetRecord
	NextCursor string
}

// searchFilter 按钉定词表构建 SearchFilter(只送非零字段;空 = 不过滤)。
func (in SearchInput) searchFilter() map[string]any {
	f := map[string]any{}
	if in.PersonID != "" {
		f["personIds"] = map[string]any{"any": []string{in.PersonID}}
	}
	if in.AlbumID != "" {
		f["albumIds"] = map[string]any{"any": []string{in.AlbumID}}
	}
	if in.Type != "" {
		f["type"] = map[string]any{"eq": in.Type}
	}
	if in.City != "" {
		f["city"] = map[string]any{"eq": in.City}
	}
	if in.Country != "" {
		f["country"] = map[string]any{"eq": in.Country}
	}
	if in.TakenAfter != "" || in.TakenBefore != "" {
		d := map[string]any{}
		if in.TakenAfter != "" {
			d["gte"] = in.TakenAfter
		}
		if in.TakenBefore != "" {
			d["lte"] = in.TakenBefore
		}
		f["takenAt"] = d
	}
	if in.Favorite != nil {
		f["isFavorite"] = map[string]any{"eq": *in.Favorite}
	}
	visibility := []string{"locked"}
	if !in.WithArchived {
		visibility = append(visibility, "archive")
	}
	f["visibility"] = map[string]any{"notIn": visibility}
	return f
}

// SearchAssets 执行一次搜索并返回最小资产投影(结构化面或语义面由 Term
// 决定;两面的响应同形,续页词只存在于结构化面)。结果随 bearer session
// 的可见域(§11.1)。
func SearchAssets(ctx context.Context, client *http.Client, baseURL, bearer string, in SearchInput) (SearchResult, error) {
	if bearer == "" {
		return SearchResult{}, errs.E(errs.CodeSchemaInvalid, "asset search requires the session bearer", "field", "bearer")
	}
	if in.Term != "" && in.Cursor != "" {
		return SearchResult{}, errs.E(errs.CodeSchemaInvalid,
			"immich: the smart search face answers a single page upstream and takes no cursor", "field", "cursor")
	}
	body := map[string]any{
		"filter":   in.searchFilter(),
		"withExif": true,
	}
	if in.Limit > 0 {
		body["size"] = in.Limit
	}
	path := "/api/search/metadata"
	if in.Term != "" {
		body["query"] = in.Term
		path = "/api/search/smart"
	} else if in.Cursor != "" {
		body["cursor"] = in.Cursor
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return SearchResult{}, errs.E(errs.CodeInternal, "immich: encode search body")
	}
	var out struct {
		Assets struct {
			Items      []assetRecordRaw `json:"items"`
			NextCursor string           `json:"nextCursor"`
		} `json:"assets"`
	}
	if err := postJSON(ctx, client, baseURL, path, bearer, json.RawMessage(raw), &out); err != nil {
		return SearchResult{}, err
	}
	items := make([]AssetRecord, len(out.Assets.Items))
	for i, it := range out.Assets.Items {
		items[i] = it.project()
	}
	return SearchResult{Items: items, NextCursor: out.Assets.NextCursor}, nil
}
