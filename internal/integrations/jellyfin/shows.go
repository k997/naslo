// shows.go — Shows 族专门读面(naslo-6xx.35):NextUp 追剧/连播、
// Season 季导航、Episode 集导航。参数与响应形状全部实钉 12.1.0 OpenAPI
// (reference/openapi/jellyfin-openapi-12.1.0.json):四个端点的响应
// 都是 BaseItemDtoQueryResult({Items,TotalRecordCount}),解码走
// upstreamItem 再投影(BaseItemDto 不越包边界——browse.go 头注纪律)。
//
// 参数子集裁决:NextUp 只接 userId/Limit/SeriesId/EnableResumable/
// EnableRewatching(票面点名的子集;nextUpDateCutoff/startIndex/
// fields/enableTotalRecordCount 等其余 GetNextUp 参数在本产品无消费方,
// 不引入——工程纪律 10)。未设的指针参数一个都不上 wire,上游默认词
// 生效(EnableResumable 默认 true,EnableRewatching 默认 false,12.1.0
// OpenAPI 实钉)。
package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"naslo/internal/errs"
)

// NextUpQuery 是 GET /Shows/NextUp 的参数子集载体(nil = 不发送,上游
// 默认词生效)。EnableResumable=false 的产品语义:自然看完的一集不得
// 作为它自己的"下一集"回来(误连播比不连播更伤用户)。
type NextUpQuery struct {
	SeriesID         string
	Limit            *int
	EnableResumable  *bool
	EnableRewatching *bool
}

// NextUp 追剧面(§5.6 词汇;上游:下一批该看的一集)。响应投影与列表
// 族同形(itemsPage)。
func (e endpoint) NextUp(ctx context.Context, userID string, q NextUpQuery) (itemsPage, error) {
	if q.Limit != nil && *q.Limit < 1 {
		return itemsPage{}, errs.E(errs.CodeSchemaInvalid,
			"jellyfin: limit must be a positive integer", "field", "limit")
	}
	v := url.Values{"userId": []string{userID}}
	if q.SeriesID != "" {
		v.Set("seriesId", q.SeriesID)
	}
	if q.Limit != nil {
		v.Set("limit", fmt.Sprint(*q.Limit))
	}
	if q.EnableResumable != nil {
		v.Set("enableResumable", fmt.Sprint(*q.EnableResumable))
	}
	if q.EnableRewatching != nil {
		v.Set("enableRewatching", fmt.Sprint(*q.EnableRewatching))
	}
	return e.showsQuery(ctx, "/Shows/NextUp", v)
}

// Seasons 列出剧集的季(fields=ItemCounts:ItemFields 在册词,季条目
// 携带 ChildCount = 集数;UserData.UnplayedItemCount 随 userId 默认
// 携带 = 未看数)。
func (e endpoint) Seasons(ctx context.Context, userID, seriesID string) (itemsPage, error) {
	v := url.Values{
		"userId": []string{userID},
		"fields": []string{"ItemCounts"},
	}
	return e.showsQuery(ctx, "/Shows/"+seriesID+"/Seasons", v)
}

// Episodes 列出剧集的集(seasonID 非空时收窄到该季;空 = 全季)。
func (e endpoint) Episodes(ctx context.Context, userID, seriesID, seasonID string) (itemsPage, error) {
	v := url.Values{"userId": []string{userID}}
	if seasonID != "" {
		v.Set("seasonId", seasonID)
	}
	return e.showsQuery(ctx, "/Shows/"+seriesID+"/Episodes", v)
}

// showsQuery 是 Shows 族共用解码:BaseItemDtoQueryResult → itemsPage
// (逐条 upstreamItem.project,UserData 不静默丢空——browse.go Resume
// 同款纪律)。
func (e endpoint) showsQuery(ctx context.Context, path string, v url.Values) (itemsPage, error) {
	var raw struct {
		Items            []upstreamItem `json:"Items"`
		TotalRecordCount int            `json:"TotalRecordCount"`
	}
	if err := e.call(ctx, http.MethodGet, path, v, nil, &raw); err != nil {
		return itemsPage{}, err
	}
	page := itemsPage{TotalRecordCount: raw.TotalRecordCount, Items: make([]MediaItem, 0, len(raw.Items))}
	for _, u := range raw.Items {
		page.Items = append(page.Items, u.project())
	}
	return page, nil
}

// MediaSimilarLimit 是相似推荐的产品页长(naslo-6xx.35 票面钉死
// limit 12)。api 面不暴露页长参数——面内词越少越好。
const MediaSimilarLimit = 12

// MediaNextUp / MediaSimilar / MediaSeasons / MediaEpisodes 是 Shows 族
// 的 session 化编排(每个方法从 naslo session 解析完整上下文,绝不接受
// 请求方携带的后端身份;上游错误 typed 透传——service_media.go 头注)。
// Similar 复用 browse.go 既有客户端方法(死代码转正,解码形状见
// shows_test.go 钉测)。

func (s *Service) MediaNextUp(ctx context.Context, auth SessionAuth, q NextUpQuery) (itemsPage, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return itemsPage{}, err
	}
	return sc.user.NextUp(ctx, sc.mapping.BackendUserID, q)
}

func (s *Service) MediaSimilar(ctx context.Context, auth SessionAuth, itemID string) ([]MediaItem, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	return sc.user.Similar(ctx, sc.mapping.BackendUserID, itemID, MediaSimilarLimit)
}

func (s *Service) MediaSeasons(ctx context.Context, auth SessionAuth, seriesID string) (itemsPage, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return itemsPage{}, err
	}
	return sc.user.Seasons(ctx, sc.mapping.BackendUserID, seriesID)
}

func (s *Service) MediaEpisodes(ctx context.Context, auth SessionAuth, seriesID, seasonID string) (itemsPage, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return itemsPage{}, err
	}
	return sc.user.Episodes(ctx, sc.mapping.BackendUserID, seriesID, seasonID)
}
