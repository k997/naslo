// browse.go — §5.6 影音浏览。全部方法只存在于用户 session 调用面
// (数据面,包注释"凭据分层");上游 BaseItemDto 不越过本包边界——
// 这里只投影产品实际需要的最小字段(jellyfin.md §5.6 逐字:"产品层
// 不直接暴露 BaseItemDto;只转换界面实际需要的字段")。
//
// 实测钉死的路由事实(证据见包注释):
//   - GET /Items/{itemId} 必须带 userId 查询参数(缺失上游 400);
//   - 列表形端点(Items/UserViews/Latest/Resume)都是 {Items:[],TotalRecordCount}
//     或裸数组(Latest);
//   - 收藏/已看是 POST/DELETE + userId 查询参数,响应为 UserItemDataDto;
//   - EnableContentDownloading=false 时 Download 被上游 403(权限真实
//     写进 UserPolicy,§5.3;UI 隐藏不是授权控制)。
package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"naslo/internal/errs"
)

// DefaultItemsPageSize follows the fixed Jellyfin Web 12.1.0 library page
// default (reference/jellyfin-web/src/hooks/useUserSettings.tsx) and Naslo's
// browser PAGE_SIZE. The upstream client sends this as /Items?Limit=100.
const DefaultItemsPageSize = 100

var itemSortByValues = enumValues(
	"Default", "AiredEpisodeOrder", "Album", "AlbumArtist", "Artist", "DateCreated",
	"OfficialRating", "DatePlayed", "PremiereDate", "StartDate", "SortName", "Name",
	"Random", "Runtime", "CommunityRating", "ProductionYear", "PlayCount", "CriticRating",
	"IsFolder", "IsUnplayed", "IsPlayed", "SeriesSortName", "VideoBitRate", "AirTime",
	"Studio", "IsFavoriteOrLiked", "DateLastContentAdded", "SeriesDatePlayed",
	"ParentIndexNumber", "IndexNumber",
)

var itemSortOrderValues = enumValues("Ascending", "Descending")

var itemFilterValues = enumValues(
	"IsFolder", "IsNotFolder", "IsUnplayed", "IsPlayed", "IsFavorite",
	"IsResumable", "Likes", "Dislikes", "IsFavoriteOrLikes",
)

func enumValues(values ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		out[value] = struct{}{}
	}
	return out
}

func validateEnumList(field, raw string, allowed map[string]struct{}) error {
	if raw == "" {
		return nil
	}
	for _, value := range strings.Split(raw, ",") {
		if _, ok := allowed[value]; !ok {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("jellyfin: %s contains a value outside the pinned 12.1 vocabulary", field),
				"field", field, "value", value)
		}
	}
	return nil
}

// MediaItem 是条目的最小产品投影(§5.6:只转界面需要的字段;上游
// BaseItemDto 不出包)。
type MediaItem struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`      // Movie|Series|Episode|MusicAlbum|CollectionFolder|...
	MediaType        string   `json:"mediaType"` // Video|Audio|... (空 = 容器)
	ParentID         string   `json:"parentId,omitempty"`
	Year             *int     `json:"year,omitempty"`
	RuntimeTicks     *int64   `json:"runtimeTicks,omitempty"`
	Container        string   `json:"container,omitempty"`
	Path             string   `json:"path,omitempty"` // 容器内路径(管理面用;客户端面由 api 裁剪)
	IsFolder         bool     `json:"isFolder"`
	Played           bool     `json:"played"`
	IsFavorite       bool     `json:"isFavorite"`
	PlaybackPosition *int64   `json:"playbackPositionTicks,omitempty"`
	PlayedPercentage *float64 `json:"playedPercentage,omitempty"`
	// ImageTags 与父级图片字段仅作为图片 ticket 的来源;tag 是
	// Jellyfin 12.1 的图片缓存键,无 tag 时绝不铸造图片 URL。
	ImageTags                map[string]string `json:"imageTags,omitempty"`
	BackdropImageTags        []string          `json:"backdropImageTags,omitempty"`
	ParentThumbItemID        string            `json:"parentThumbItemId,omitempty"`
	ParentThumbImageTag      string            `json:"parentThumbImageTag,omitempty"`
	SeriesID                 string            `json:"seriesId,omitempty"`
	SeriesName               string            `json:"seriesName,omitempty"`
	SeriesThumbImageTag      string            `json:"seriesThumbImageTag,omitempty"`
	SeriesPrimaryImageTag    string            `json:"seriesPrimaryImageTag,omitempty"`
	ParentLogoItemID         string            `json:"parentLogoItemId,omitempty"`
	ParentLogoImageTag       string            `json:"parentLogoImageTag,omitempty"`
	PrimaryImageTag          string            `json:"primaryImageTag,omitempty"`
	PrimaryImageItemID       string            `json:"primaryImageItemId,omitempty"`
	ParentPrimaryImageTag    string            `json:"parentPrimaryImageTag,omitempty"`
	ParentPrimaryImageItemID string            `json:"parentPrimaryImageItemId,omitempty"`
	ParentBackdropItemID     string            `json:"parentBackdropItemId,omitempty"`
	ParentBackdropImageTags  []string          `json:"parentBackdropImageTags,omitempty"`
	// Streams 是音轨/字幕/视频流清单(naslo-6xx.6.2)。只在单项详情面
	// 请求上游 fields=MediaStreams 时非空;列表面零成本(nil 不编码)。
	Streams []MediaStream `json:"streams,omitempty"`
	// MediaSources 是多版本条目的版本清单(naslo-w2uw)。只在单项详情面
	// 请求上游 fields=MediaSources 时非空(12.1.0 OpenAPI 实钉:ItemFields
	// 词表含 MediaSources);最小版本词汇,MediaSourceInfo.Name 是版本名。
	MediaSources []MediaSource `json:"mediaSources,omitempty"`
	// Shows 族词汇(naslo-6xx.35;全部是 12.1.0 OpenAPI BaseItemDto/
	// UserItemDataDto 在册字段,不发明):IndexNumber 是集序号(集列表
	// 标签),ChildCount 是子条目数(fields=ItemCounts 时季的集数),
	// UnplayedItemCount 是 UserData 的未看数(季的未看集数)。缺席(nil/
	// 空)= 上游未携带,呈现层如实省略。
	IndexNumber       *int `json:"indexNumber,omitempty"`
	ChildCount        *int `json:"childCount,omitempty"`
	UnplayedItemCount *int `json:"unplayedItemCount,omitempty"`
}

// MediaSource 是一个版本源的最小产品投影(上游 MediaSourceInfo 不出包):
// Id 是播放准备 mediaSourceId 的取值域,Name 是版本名,jellyfin.md §5.6
// 的"只转界面需要的字段"同纪律。
type MediaSource struct {
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	Container    string `json:"container,omitempty"`
	RunTimeTicks *int64 `json:"runtimeTicks,omitempty"`
}

// MediaStream 是一条媒体流的实测投影。上游形态逐字钉死(12.1.0 真容器,
// GET /Items/{id}?fields=MediaStreams;样本见 playlist_streams_test.go):
// 每流携带 Index/Type/Codec/Language/DisplayTitle/IsDefault/IsExternal,
// 音频另有 Channels/Title;Index 是播放器上报 audioStreamIndex/
// subtitleStreamIndex 的取值域(§5.9 词汇一致)。
type MediaStream struct {
	Index        int    `json:"index"`
	Type         string `json:"type"` // Video|Audio|Subtitle
	Codec        string `json:"codec"`
	Language     string `json:"language,omitempty"`
	DisplayTitle string `json:"displayTitle,omitempty"`
	Title        string `json:"title,omitempty"`
	IsDefault    bool   `json:"isDefault"`
	IsExternal   bool   `json:"isExternal"`
	Channels     *int   `json:"channels,omitempty"`
}

// ItemsQuery 是 Naslo 查询参数到 §5.6 正式字段的映射载体(本集成是唯
// 一映射点:parentId、recursive、includeItemTypes、sortBy、sortOrder、
// startIndex、limit、searchTerm、genres、years、filters)。
type ItemsQuery struct {
	ParentID         string
	Recursive        bool
	IncludeItemTypes string
	SortBy           string
	SortOrder        string
	StartIndex       *int
	Limit            *int
	SearchTerm       string
	Genres           []string
	Years            []string
	Filters          string // e.g. "IsPlayed,IsUnPlayed,IsFavorite"
}

// itemsPage 是上游列表信封的实测投影。
type itemsPage struct {
	Items            []MediaItem `json:"Items"`
	TotalRecordCount int         `json:"TotalRecordCount"`
}

// projectItem 把上游条目投影为最小产品 DTO(不扩散 BaseItemDto)。
type upstreamItem struct {
	ID                       string            `json:"Id"`
	Name                     string            `json:"Name"`
	Type                     string            `json:"Type"`
	MediaType                string            `json:"MediaType"`
	ParentID                 string            `json:"ParentId"`
	ProductionYear           *int              `json:"ProductionYear"`
	RunTimeTicks             *int64            `json:"RunTimeTicks"`
	Container                string            `json:"Container"`
	Path                     string            `json:"Path"`
	IsFolder                 bool              `json:"IsFolder"`
	ImageTags                map[string]string `json:"ImageTags"`
	BackdropImageTags        []string          `json:"BackdropImageTags"`
	ParentThumbItemID        string            `json:"ParentThumbItemId"`
	ParentThumbImageTag      string            `json:"ParentThumbImageTag"`
	SeriesID                 string            `json:"SeriesId"`
	SeriesName               string            `json:"SeriesName"`
	SeriesThumbImageTag      string            `json:"SeriesThumbImageTag"`
	SeriesPrimaryImageTag    string            `json:"SeriesPrimaryImageTag"`
	ParentLogoItemID         string            `json:"ParentLogoItemId"`
	ParentLogoImageTag       string            `json:"ParentLogoImageTag"`
	PrimaryImageTag          string            `json:"PrimaryImageTag"`
	PrimaryImageItemID       string            `json:"PrimaryImageItemId"`
	ParentPrimaryImageTag    string            `json:"ParentPrimaryImageTag"`
	ParentPrimaryImageItemID string            `json:"ParentPrimaryImageItemId"`
	ParentBackdropItemID     string            `json:"ParentBackdropItemId"`
	ParentBackdropImageTags  []string          `json:"ParentBackdropImageTags"`
	MediaStreams             []struct {
		Index        int    `json:"Index"`
		Type         string `json:"Type"`
		Codec        string `json:"Codec"`
		Language     string `json:"Language"`
		DisplayTitle string `json:"DisplayTitle"`
		Title        string `json:"Title"`
		IsDefault    bool   `json:"IsDefault"`
		IsExternal   bool   `json:"IsExternal"`
		Channels     *int   `json:"Channels"`
	} `json:"MediaStreams"`
	MediaSources []struct {
		ID           string `json:"Id"`
		Name         string `json:"Name"`
		Container    string `json:"Container"`
		RunTimeTicks *int64 `json:"RunTimeTicks"`
	} `json:"MediaSources"`
	// Shows 族词汇(naslo-6xx.35):字段名逐字对照 12.1.0 OpenAPI
	// BaseItemDto(ChildCount 随 fields=ItemCounts 携带;IndexNumber 是
	// 集序号;SeriesName 随集条目携带)。
	IndexNumber *int `json:"IndexNumber"`
	ChildCount  *int `json:"ChildCount"`
	UserData    *struct {
		Played            bool     `json:"Played"`
		IsFavorite        bool     `json:"IsFavorite"`
		PlaybackPosition  *int64   `json:"PlaybackPositionTicks"`
		PlayedPercentage  *float64 `json:"PlayedPercentage"`
		UnplayedItemCount *int     `json:"UnplayedItemCount"`
	} `json:"UserData"`
}

func (u upstreamItem) project() MediaItem {
	it := MediaItem{
		ID: u.ID, Name: u.Name, Type: u.Type, MediaType: u.MediaType,
		ParentID: u.ParentID, Year: u.ProductionYear, RuntimeTicks: u.RunTimeTicks,
		Container: u.Container, Path: u.Path, IsFolder: u.IsFolder,
		ImageTags: u.ImageTags, BackdropImageTags: u.BackdropImageTags,
		ParentThumbItemID: u.ParentThumbItemID, ParentThumbImageTag: u.ParentThumbImageTag,
		SeriesID: u.SeriesID, SeriesName: u.SeriesName, SeriesThumbImageTag: u.SeriesThumbImageTag,
		SeriesPrimaryImageTag: u.SeriesPrimaryImageTag,
		ParentLogoItemID:      u.ParentLogoItemID, ParentLogoImageTag: u.ParentLogoImageTag,
		PrimaryImageTag: u.PrimaryImageTag, PrimaryImageItemID: u.PrimaryImageItemID,
		ParentPrimaryImageTag: u.ParentPrimaryImageTag, ParentPrimaryImageItemID: u.ParentPrimaryImageItemID,
		ParentBackdropItemID: u.ParentBackdropItemID, ParentBackdropImageTags: u.ParentBackdropImageTags,
		IndexNumber: u.IndexNumber, ChildCount: u.ChildCount,
	}
	if len(u.MediaStreams) > 0 {
		it.Streams = make([]MediaStream, 0, len(u.MediaStreams))
		for _, ms := range u.MediaStreams {
			it.Streams = append(it.Streams, MediaStream{
				Index: ms.Index, Type: ms.Type, Codec: ms.Codec, Language: ms.Language,
				DisplayTitle: ms.DisplayTitle, Title: ms.Title,
				IsDefault: ms.IsDefault, IsExternal: ms.IsExternal, Channels: ms.Channels,
			})
		}
	}
	// 版本清单(naslo-w2uw):详情面 fields 携带 MediaSources 时投影为
	// 最小版本词汇;缺席(nil)= 字段位省略,既有消费方零变化。
	if len(u.MediaSources) > 0 {
		it.MediaSources = make([]MediaSource, 0, len(u.MediaSources))
		for _, src := range u.MediaSources {
			it.MediaSources = append(it.MediaSources, MediaSource{
				ID: src.ID, Name: src.Name, Container: src.Container, RunTimeTicks: src.RunTimeTicks,
			})
		}
	}
	if u.UserData != nil {
		it.Played = u.UserData.Played
		it.IsFavorite = u.UserData.IsFavorite
		it.PlaybackPosition = u.UserData.PlaybackPosition
		it.PlayedPercentage = u.UserData.PlayedPercentage
		it.UnplayedItemCount = u.UserData.UnplayedItemCount
	}
	return it
}

// UserViews 列出用户可见的媒体库(§5.6:授权由 UserPolicy.EnabledFolders
// 真实执行,§5.3)。解码走 upstreamItem 再投影:上游把用户数据嵌在
// UserData 对象里(实测),直接解进 MediaItem 会把 Played/位置静默丢空。
func (e endpoint) UserViews(ctx context.Context, userID string) ([]MediaItem, error) {
	if userID == "" {
		return nil, errs.E(errs.CodeInternal, "jellyfin: user views require the mapped user id")
	}
	q := url.Values{"userId": []string{userID}}
	var raw struct {
		Items []upstreamItem `json:"Items"`
	}
	if err := e.call(ctx, http.MethodGet, "/UserViews", q, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]MediaItem, 0, len(raw.Items))
	for _, u := range raw.Items {
		out = append(out, u.project())
	}
	return out, nil
}

// Items 列表/筛选/搜索(§5.6:按固定 12.1.0 OpenAPI 词表校验枚举，
// 缺省 Limit=100，其余参数映射到上游正式字段)。
func (e endpoint) Items(ctx context.Context, userID string, q ItemsQuery) (itemsPage, error) {
	if err := validateEnumList("sortBy", q.SortBy, itemSortByValues); err != nil {
		return itemsPage{}, err
	}
	if err := validateEnumList("sortOrder", q.SortOrder, itemSortOrderValues); err != nil {
		return itemsPage{}, err
	}
	if err := validateEnumList("filters", q.Filters, itemFilterValues); err != nil {
		return itemsPage{}, err
	}
	limit := q.Limit
	if limit == nil {
		limit = intp(DefaultItemsPageSize)
	}
	if *limit < 1 {
		return itemsPage{}, errs.E(errs.CodeSchemaInvalid,
			"jellyfin: limit must be a positive integer", "field", "limit")
	}
	q.Limit = limit

	v := url.Values{"userId": []string{userID}}
	if q.ParentID != "" {
		v.Set("ParentId", q.ParentID)
	}
	if q.Recursive {
		v.Set("Recursive", "true")
	}
	if q.IncludeItemTypes != "" {
		v.Set("IncludeItemTypes", q.IncludeItemTypes)
	}
	if q.SortBy != "" {
		v.Set("SortBy", q.SortBy)
	}
	if q.SortOrder != "" {
		v.Set("SortOrder", q.SortOrder)
	}
	if q.StartIndex != nil {
		v.Set("StartIndex", fmt.Sprint(*q.StartIndex))
	}
	if q.Limit != nil {
		v.Set("Limit", fmt.Sprint(*q.Limit))
	}
	if q.SearchTerm != "" {
		v.Set("SearchTerm", q.SearchTerm)
	}
	for _, g := range q.Genres {
		v.Add("Genres", g)
	}
	for _, y := range q.Years {
		v.Add("Years", y)
	}
	if q.Filters != "" {
		v.Set("Filters", q.Filters)
	}
	var raw struct {
		Items            []upstreamItem `json:"Items"`
		TotalRecordCount int            `json:"TotalRecordCount"`
	}
	if err := e.call(ctx, http.MethodGet, "/Items", v, nil, &raw); err != nil {
		return itemsPage{}, err
	}
	page := itemsPage{TotalRecordCount: raw.TotalRecordCount, Items: make([]MediaItem, 0, len(raw.Items))}
	for _, u := range raw.Items {
		page.Items = append(page.Items, u.project())
	}
	return page, nil
}

// Item 单项详情(实测:必须携带 userId)。详情面附带 fields=MediaStreams
// (naslo-6xx.6.2 实测:该 fields 产生顶层 MediaStreams 数组)与
// fields=MediaSources(naslo-w2uw 实钉:ItemFields 词表含 MediaSources,
// 产生顶层 MediaSources 版本清单);列表 faces 不请求,载荷有界。
func (e endpoint) Item(ctx context.Context, userID, itemID string) (MediaItem, error) {
	v := url.Values{"userId": []string{userID}, "fields": []string{"MediaStreams,MediaSources"}}
	var u upstreamItem
	if err := e.call(ctx, http.MethodGet, "/Items/"+itemID, v, nil, &u); err != nil {
		return MediaItem{}, err
	}
	return u.project(), nil
}

// Latest 最近添加(§5.6;实测响应是裸数组)。
func (e endpoint) Latest(ctx context.Context, userID string, limit int) ([]MediaItem, error) {
	v := url.Values{"userId": []string{userID}, "Limit": []string{fmt.Sprint(limit)}}
	var raw []upstreamItem
	if err := e.call(ctx, http.MethodGet, "/Items/Latest", v, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]MediaItem, 0, len(raw))
	for _, u := range raw {
		out = append(out, u.project())
	}
	return out, nil
}

// Resume 继续观看(§5.6:GET /UserItems/Resume;状态以 Jellyfin 为事
// 实来源,§5.9)。解码走 upstreamItem 再投影(实测:上游把位置/已看
// 嵌在 UserData 对象里;直接解进 MediaItem 会静默丢空——竖切 §5.9 腿
// 钉出的真实缺陷,修前红七轮复现)。
func (e endpoint) Resume(ctx context.Context, userID string, limit int) ([]MediaItem, error) {
	v := url.Values{"userId": []string{userID}, "Limit": []string{fmt.Sprint(limit)}}
	var raw struct {
		Items []upstreamItem `json:"Items"`
	}
	if err := e.call(ctx, http.MethodGet, "/UserItems/Resume", v, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]MediaItem, 0, len(raw.Items))
	for _, u := range raw.Items {
		out = append(out, u.project())
	}
	return out, nil
}

// SetFavorite 收藏开/关(实测:POST/DELETE /UserFavoriteItems/{id}?userId=)。
func (e endpoint) SetFavorite(ctx context.Context, userID, itemID string, on bool) (bool, error) {
	method := http.MethodDelete
	if on {
		method = http.MethodPost
	}
	v := url.Values{"userId": []string{userID}}
	var out struct {
		IsFavorite bool `json:"IsFavorite"`
	}
	if err := e.call(ctx, method, "/UserFavoriteItems/"+itemID, v, nil, &out); err != nil {
		return false, err
	}
	if out.IsFavorite != on {
		return out.IsFavorite, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin favorite read-back is %v after a %v request for item %s", out.IsFavorite, on, itemID))
	}
	return out.IsFavorite, nil
}

// SetPlayed 已观看开/关(实测:POST/DELETE /UserPlayedItems/{id}?userId=)。
func (e endpoint) SetPlayed(ctx context.Context, userID, itemID string, on bool) (bool, error) {
	method := http.MethodDelete
	if on {
		method = http.MethodPost
	}
	v := url.Values{"userId": []string{userID}}
	var out struct {
		Played bool `json:"Played"`
	}
	if err := e.call(ctx, method, "/UserPlayedItems/"+itemID, v, nil, &out); err != nil {
		return false, err
	}
	if out.Played != on {
		return out.Played, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin played read-back is %v after a %v request for item %s", out.Played, on, itemID))
	}
	return out.Played, nil
}

// Similar 相似内容(§5.6:GET /Items/{itemId}/Similar)。
func (e endpoint) Similar(ctx context.Context, userID, itemID string, limit int) ([]MediaItem, error) {
	v := url.Values{"userId": []string{userID}, "limit": []string{fmt.Sprint(limit)}}
	var raw struct {
		Items []upstreamItem `json:"Items"`
	}
	if err := e.call(ctx, http.MethodGet, "/Items/"+itemID+"/Similar", v, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]MediaItem, 0, len(raw.Items))
	for _, u := range raw.Items {
		out = append(out, u.project())
	}
	return out, nil
}

// DownloadURL 返回"下载原文件"的上游路径与查询(§5.6:仅在产品权限
// 允许时暴露;权限真实执行在 UserPolicy.EnableContentDownloading,上游
// 对越权 403,本集成如实上抛不换凭据)。
func DownloadURL(itemID string) (string, url.Values) {
	return "/Items/" + itemID + "/Download", url.Values{}
}

// ImageURL 返回海报/背景图的上游路径(§5.6:GET /Items/{itemId}/Images/
// {imageType};资源一律经网关 ticket 化,客户端不直连上游)。路径只接受
// Jellyfin 12.1 ImageType 词表和单段 item id,不允许借此构造任意上游路由。
func ImageURL(itemID, imageType string) (string, url.Values) {
	if !validImageItemID(itemID) || !validImageType(imageType) {
		return "", nil
	}
	return "/Items/" + url.PathEscape(itemID) + "/Images/" + imageType, url.Values{}
}

// ImageURLAtIndex 是多张 Backdrop 图的 12.1 正式形态:索引通过
// imageIndex query 参数传递,tag 由对应 ImageTags 数组提供。
func ImageURLAtIndex(itemID, imageType string, index int) (string, url.Values) {
	path, query := ImageURL(itemID, imageType)
	if path == "" || index < 0 {
		return "", nil
	}
	query.Set("imageIndex", fmt.Sprint(index))
	return path, query
}

func validImageType(imageType string) bool {
	switch imageType {
	case "Primary", "Art", "Backdrop", "Banner", "Logo", "Thumb", "Disc", "Box", "Screenshot", "Menu", "Chapter", "BoxRear", "Profile":
		return true
	default:
		return false
	}
}

func validImageItemID(itemID string) bool {
	if itemID == "" {
		return false
	}
	for _, c := range itemID {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}
