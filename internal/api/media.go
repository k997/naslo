package api

// media.go — Media 产品 API(jellyfin.md §5.12 = 专题总览 §7.1;naslo-6xx.6)。
//
// 契约纪律(逐字):前端只依赖以下 Naslo 路由;Jellyfin DTO 与路径不泄
// 漏到客户端(§7.3:BaseItemDto/UserPolicy/PlaybackInfoResponse 不越过
// integration 边界,本面的 wire DTO 是最小投影的镜像);浏览器不拿
// Jellyfin token,也不直接访问 Jellyfin URL(播放资源只经 ticket 路由)。
//
//	GET    /api/media/home
//	GET    /api/media/libraries
//	POST   /api/media/libraries
//	PATCH  /api/media/libraries/{id}
//	DELETE /api/media/libraries/{id}
//	POST   /api/media/libraries/{id}/scan
//	GET    /api/media/scan
//	GET    /api/media/items
//	GET    /api/media/items/{id}
//	GET    /api/media/search
//	POST   /api/media/items/{id}/favorite
//	DELETE /api/media/items/{id}/favorite
//	POST   /api/media/items/{id}/played
//	DELETE /api/media/items/{id}/played
//	POST   /api/media/playback/{id}/prepare
//	POST   /api/media/playback/{id}/start
//	POST   /api/media/playback/{id}/progress
//	POST   /api/media/playback/{id}/stop
//	GET    /api/media/resources/{ticket}
//
// 二期增量(naslo-6xx.6.2,向后兼容:一期 17 路由与全部既有 wire 字段
// 不动;新面经可选能力面装配,旧适配器零改动即编译):
//
//	POST   /api/media/playlists                 创建(201)
//	PATCH  /api/media/playlists/{id}            改名
//	DELETE /api/media/playlists/{id}            删除(204)
//	GET    /api/media/playlists/{id}/items      条目读面
//	POST   /api/media/playlists/{id}/items      增条目(204)
//	DELETE /api/media/playlists/{id}/items      删条目(204)
//	POST   /api/media/collections               创建(201)
//	DELETE /api/media/collections/{id}          删除(204)
//	POST   /api/media/collections/{id}/items    增条目(204)
//	DELETE /api/media/collections/{id}/items    删条目(204)
//	POST   /api/media/items/{id}/download       下载出口(回 ticket 路由)
//
// 三期增量(naslo-6xx.35,Shows 族读面;可选能力面 MediaShowsBackend,
// 接线纪律同二期:路由恒在册,能力缺席 typed NOT_IMPLEMENTED):
//
//	GET    /api/media/nextup                    ?limit=&seriesId= 追剧面
//	GET    /api/media/items/{id}/similar            相似推荐(页长 12 面内钉死)
//	GET    /api/media/items/{id}/seasons            剧集的季(fields=ItemCounts)
//	GET    /api/media/items/{id}/episodes           ?seasonId= 集清单
//
// 依赖方向(archtest (e),notify.go/status.go 同款):api 是公共设施,
// 不依赖具体集成实现;上游事实经 MediaBackend 消费者小接口进入,装配
// (cmd/nasd)在 internal/integrations/jellyfin.Service 之上实现它并注入。
// wire DTO 是本面私有投影(与集成面 DTO 字段一一对应,时间为零值省略)。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver 既有模式;每个请求解析 naslo session 后把 session 标
// 识与主体 UID 交给后端面——访问主体永远由服务端会话决定,不接受请求
// 方提交的后端用户 ID/token/任意 upstream URL(README §2.1 逐字);
// 资源路由每次请求重新校验 session(README §8.3)。错误一律 errs 信封;
// 上游 401/403 typed 透传,绝不在任何一层换管理凭据重试(README §8)。
//
// 管理授权门(naslo-6xx.11;architecture.md §6.1):建库/删库/PATCH·
// ACL 保存/扫描触发四个管理写动词在会话门之外还要求媒体应用管理权
// (rights.RightManageMedia;当前产品词汇下 = ADMIN 角色主体,与
// audit/bundle 的 admin 门同宽),门经 MediaDeps.Authorize 注入、缺席即
// 构造失败,typed 拒绝逐字透传,且先于形状门调用。读/浏览/播放与个人
// 内容写(favorite/played/playback/playlist/collection/download)不经本
// 门——用户内容权由上游身份与库 ACL 裁决(§5.3:上游 UserPolicy 是真实
// 执行点),不并入 app 管理权。
//
// 应用使用权门(naslo-uw6y;architecture.md §7「nasd 内的应用专用 API 入口
// 在每次请求中复验当前 NAS 会话、用户状态和应用授权」):全部读面(浏览/
// 搜索/库清单/扫描状态/Shows 族/资源流)与个人内容写面(favorite/played/
// 播放四动词/playlist/collection/下载铸票,naslo-33us 收口)在会话门之外
// 还要求媒体应用使用权(rights.RightUseMedia),门经 MediaDeps.
// AuthorizeUse 注入、缺席即构造失败(fail-closed,与 Authorize 同裁决),
// typed 拒绝逐字透传。扫描状态读自 naslo-f6jy 起归本门(只读进度面,非
// 管理动词)。会话与用户状态两项由会话门逐请求复验(SessionResolver),
// 本门补第三项应用授权;内容可见性仍由上游身份与库 ACL 裁决,使用权不
// 是内容权。
//
// 装配交接(cmd 禁碰,主 agent 收口;wiring.go 的 routes 表加一项):
//
//	mediaSvc, err := api.NewMediaService(api.MediaDeps{Backend: <jf 适配器>, Sessions: <既有 sessionResolver 适配器>, Authorize: <媒体管理权判定,持 rights.RightManageMedia 主体>, AuthorizeUse: <媒体使用权判定,持 rights.RightUseMedia 主体>})
//	{patterns: []string{"/api/media", "/api/media/"}, handler: api.CSRFMiddleware(mediaSvc.Handler())}
//
// CSRF 门必须与本面同挂(/api/media 不在 /api/v1 子树内,buildMux 的
// 统一门覆盖不到;unsafe 方法 POST/PATCH/DELETE 都在本面)。

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// MediaAuth 是本面交给后端面的会话事实(naslo session 标识 + 主体;
// 后端面据此解析映射与后端 session,绝不接受更多)。
type MediaAuth struct {
	SessionID    string
	PrincipalUID string
}

// MediaItemView 是一个条目的 wire 投影(最小字段;上游 BaseItemDto 不
// 出集成边界)。
type MediaItemView struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	MediaType        string   `json:"mediaType,omitempty"`
	ParentID         string   `json:"parentId,omitempty"`
	Year             *int     `json:"year,omitempty"`
	RuntimeTicks     *int64   `json:"runtimeTicks,omitempty"`
	Container        string   `json:"container,omitempty"`
	IsFolder         bool     `json:"isFolder"`
	Played           bool     `json:"played"`
	IsFavorite       bool     `json:"isFavorite"`
	PlaybackPosition *int64   `json:"playbackPositionTicks,omitempty"`
	PlayedPercentage *float64 `json:"playedPercentage,omitempty"`
	// 图片 URL 是媒体资源网关的 opaque ticket 路由,不会暴露 Jellyfin
	// 基址、token 或原始上游路径;tag query 保留 Jellyfin 的缓存键语义。
	PosterURL    string   `json:"posterUrl,omitempty"`
	BackdropURLs []string `json:"backdropUrls,omitempty"`
	// Streams 是音轨/字幕/视频流清单(naslo-6xx.6.2 向后兼容增量:字段位
	// omitempty——缺席时 wire 与一期逐字节同形;仅 item 详情面携带,列表
	// 面不请求上游 MediaStreams,载荷有界)。上游形态实测钉死(12.1.0,
	// GET /Items/{id}?fields=MediaStreams):每流含 Index/Type/Codec/
	// Language/DisplayTitle/IsDefault/IsExternal,音频另有 Channels/Title。
	Streams []MediaStreamView `json:"streams,omitempty"`
	// MediaSources 是多版本条目的版本清单(naslo-w2uw 向后兼容增量:字段
	// 位 omitempty 同款纪律;仅 item 详情面携带,列表/首页不请求上游
	// MediaSources)。id 是播放准备 mediaSourceId 的取值域,name 是版本名
	// (上游 MediaSourceInfo.Name)。
	MediaSources []MediaSourceView `json:"mediaSources,omitempty"`
	// Shows 族词汇(naslo-6xx.35,全部 omitempty 向后兼容:缺席 = 上游
	// 未携带,一字节不占):seriesId/seriesName 把集条目挂回所属剧
	// (连播下一集的查询键/NextUp 行的剧名标签);indexNumber 是集序号;
	// childCount 是季的集数(fields=ItemCounts);unplayedItemCount 是
	// 季的未看集数(UserData 投影)。全部是上游 BaseItemDto/UserItemDataDto
	// 在册字段的镜像,不发明。
	SeriesID          string `json:"seriesId,omitempty"`
	SeriesName        string `json:"seriesName,omitempty"`
	IndexNumber       *int   `json:"indexNumber,omitempty"`
	ChildCount        *int   `json:"childCount,omitempty"`
	UnplayedItemCount *int   `json:"unplayedItemCount,omitempty"`
}

// MediaSourceView 是一个版本源的最小 wire 投影(上游 MediaSourceInfo 不
// 出集成边界):id 是 MediaPlaybackRequest.mediaSourceId 的取值域,name
// 是版本名——版本选择器的清单词汇。
type MediaSourceView struct {
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	Container    string `json:"container,omitempty"`
	RuntimeTicks *int64 `json:"runtimeTicks,omitempty"`
}

// MediaStreamView 是一条媒体流(音轨/字幕/视频轨)的 wire 投影——音轨/
// 字幕选择器的清单词汇。字段是上游 MediaStreams 实测形态的最小投影
// (Index 是播放器 audioStreamIndex/subtitleStreamIndex 的取值来源)。
type MediaStreamView struct {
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

// MediaLibraryView 是一个媒体库的 wire 投影(绑定 + drift 观察)。
type MediaLibraryView struct {
	LibraryUID        string   `json:"libraryUid"`
	Name              string   `json:"name"`
	CollectionType    string   `json:"collectionType"`
	MountPath         string   `json:"mountPath"`
	SharedFolders     []string `json:"sharedFolders"`
	AllowedPrincipals []string `json:"allowedPrincipals"`
	RefreshStatus     string   `json:"refreshStatus"`
	Drift             string   `json:"drift,omitempty"`
}

// MediaItemsPage 是列表读面(钉穷尽边界:total 是上游计数的照实投影)。
type MediaItemsPage struct {
	Items []MediaItemView `json:"items"`
	Total int             `json:"total"`
}

// MediaHomeView 是 Media Home 聚合(继续观看/最近添加以 Jellyfin 状态
// 为事实来源,§5.9)。
type MediaHomeView struct {
	Libraries []MediaItemView `json:"libraries"`
	Resume    []MediaItemView `json:"resume"`
	Latest    []MediaItemView `json:"latest"`
}

// MediaItemsFilter 是列表查询参数的传输形状。Jellyfin 集成面按固定
// 12.1.0 OpenAPI 词表校验 sortBy/sortOrder/filters，并为缺省 limit
// 设定有界页大小(见 integrations/jellyfin/browse.go)。
type MediaItemsFilter struct {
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
	Filters          string
}

// MediaPlaybackRequest 是播放准备请求(§5.7:播放器上报客户端能力,
// server 侧构造 DeviceProfile——客户端不接触上游 profile 词表)。
type MediaPlaybackRequest struct {
	Containers       []string `json:"containers"`
	VideoCodecs      []string `json:"videoCodecs"`
	AudioCodecs      []string `json:"audioCodecs"`
	HLS              bool     `json:"hls"`
	SubtitleFormats  []string `json:"subtitleFormats"`
	MaxWidth         int      `json:"maxWidth"`
	MaxHeight        int      `json:"maxHeight"`
	MaxBitrate       int64    `json:"maxBitrate"`
	MaxAudioChannels int      `json:"maxAudioChannels"`
	StartTimeTicks   int64    `json:"startTimeTicks"`
	// 版本/轨道选择(naslo-w2uw 可选增量,缺省零值 = 历史行为逐字节
	// 保持):mediaSourceId 是多版本条目的版本选择(MediaSourceView.id);
	// 轨道索引取值域是 MediaStreamView.index(字幕 -1 = 上游"关"词汇)。
	// 本面只逐字搬运;选中源缺席/索引越界的 typed 拒绝在集成面裁决。
	MediaSourceID       string `json:"mediaSourceId,omitempty"`
	AudioStreamIndex    *int   `json:"audioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"subtitleStreamIndex,omitempty"`
}

// MediaPlaybackPlan 是播放准备结论(资源只经 ticket 路由;§5.8)。
type MediaPlaybackPlan struct {
	PlaySessionID string `json:"playSessionId"`
	Method        string `json:"method"`
	ResourceURL   string `json:"resourceUrl"`
	Container     string `json:"container,omitempty"`
	RuntimeTicks  *int64 `json:"runtimeTicks,omitempty"`
}

// MediaPlaybackReport 是播放状态上报体(§5.9 字段表的投影)。
type MediaPlaybackReport struct {
	PlaySessionID       string `json:"playSessionId"`
	PositionTicks       *int64 `json:"positionTicks,omitempty"`
	IsPaused            *bool  `json:"isPaused,omitempty"`
	VolumeLevel         *int   `json:"volumeLevel,omitempty"`
	AudioStreamIndex    *int   `json:"audioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"subtitleStreamIndex,omitempty"`
	PlayMethod          string `json:"playMethod,omitempty"`
}

// MediaScanState 是 Jellyfin 实例全局扫描观察(12.1.0 只有
// POST /Library/Refresh + GET /ScheduledTasks;无 per-library scan API)。
type MediaScanState struct {
	Running            bool     `json:"running"`
	ProgressPercentage *float64 `json:"progressPercentage,omitempty"`
}

// MediaBackend 是集成实现的消费面(装配在 internal/integrations/jellyfin
// .Service 之上闭合;typed 拒绝逐字透传)。方法分组与 jellyfin.md §5.5–
// §5.9/§5.12 一一对应。
type MediaBackend interface {
	MediaHome(ctx context.Context, auth MediaAuth) (MediaHomeView, error)
	MediaLibraries(ctx context.Context, auth MediaAuth) ([]MediaLibraryView, error)
	MediaCreateLibrary(ctx context.Context, auth MediaAuth, name, collectionType string, folders []MediaLibraryFolder) (MediaLibraryView, error)
	MediaUpdateLibraryACL(ctx context.Context, auth MediaAuth, libraryUID string, allowedPrincipals []string) (MediaLibraryView, error)
	MediaDeleteLibrary(ctx context.Context, auth MediaAuth, libraryUID string) error
	MediaScanLibrary(ctx context.Context, auth MediaAuth, libraryUID string) (MediaScanState, error)
	MediaScanStatus(ctx context.Context, auth MediaAuth) (MediaScanState, error)
	MediaItems(ctx context.Context, auth MediaAuth, f MediaItemsFilter) (MediaItemsPage, error)
	MediaItem(ctx context.Context, auth MediaAuth, itemID string) (MediaItemView, error)
	MediaSearch(ctx context.Context, auth MediaAuth, term string) ([]MediaItemView, error)
	MediaSetFavorite(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error)
	MediaSetPlayed(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error)
	MediaPreparePlayback(ctx context.Context, auth MediaAuth, itemID string, req MediaPlaybackRequest) (MediaPlaybackPlan, error)
	MediaStartPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error
	MediaPlaybackProgress(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error
	MediaStopPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error
	ServeMediaResource(w http.ResponseWriter, r *http.Request, auth MediaAuth, ticket string) error
}

// MediaCollectionsBackend 是 playlist/collection 写面的可选能力面
// (naslo-6xx.6.2;真实需求 = 该票四缺口之「playlist 写路由」)。二期
// 增量必须向后兼容:一期装配(cmd/nasd mediaBackendAdapter)不实现本
// 接口也编译、基线路由行为不变;实现它的装配经 NewMediaService 的类型
// 断言自动开通,缺席时二期路由 typed NOT_IMPLEMENTED 拒绝(诚实缺席,
// 不 404 不静默——能力不完整就拒绝,工程纪律 5/7)。
//
// 上游事实(12.1.0 实测钉死,见 integrations/jellyfin 竖切):playlist
// 是用户面数据(用户 session 动词);collection(BoxSet)是管理动词
// (普通用户 POST /Collections 上游 403)——实现面走控制面/用户面是
// 集成的会话编排事实,本面只投影会话与形状。
type MediaCollectionsBackend interface {
	MediaCreatePlaylist(ctx context.Context, auth MediaAuth, name string, itemIDs []string) (MediaItemView, error)
	MediaUpdatePlaylist(ctx context.Context, auth MediaAuth, playlistID, name string) (MediaItemView, error)
	MediaDeletePlaylist(ctx context.Context, auth MediaAuth, playlistID string) error
	MediaPlaylistItems(ctx context.Context, auth MediaAuth, playlistID string) (MediaItemsPage, error)
	MediaAddPlaylistItems(ctx context.Context, auth MediaAuth, playlistID string, itemIDs []string) error
	MediaRemovePlaylistItems(ctx context.Context, auth MediaAuth, playlistID string, itemIDs []string) error
	MediaCreateCollection(ctx context.Context, auth MediaAuth, name string, itemIDs []string) (MediaItemView, error)
	MediaDeleteCollection(ctx context.Context, auth MediaAuth, collectionID string) error
	MediaAddCollectionItems(ctx context.Context, auth MediaAuth, collectionID string, itemIDs []string) error
	MediaRemoveCollectionItems(ctx context.Context, auth MediaAuth, collectionID string, itemIDs []string) error
}

// MediaEgressBackend 是下载出口的可选能力面(naslo-6xx.6.2;§7.3:Path
// 有意不进视图,上游 URL 不出网关——下载复用 §5.8 播放网关的 ticket
// 机制:铸票→客户端 GET /api/media/resources/{ticket},每次请求重新校
// 验会话。上游 EnableContentDownloading=false 的越权 403 typed 透传,
// 权限真实执行点在上游 UserPolicy,§5.3)。
type MediaEgressBackend interface {
	MediaPrepareDownload(ctx context.Context, auth MediaAuth, itemID string) (MediaDownloadPlan, error)
}

// MediaShowsBackend 是 Shows 族读面的可选能力面(naslo-6xx.35;6xx.6.2
// 二期能力面同款接线纪律:真实需求 = 票面三缺口 NextUp/相似/季集导航)。
// 实现它的装配经 NewMediaService 的类型断言自动开通,缺席时四条路由
// typed NOT_IMPLEMENTED 拒绝(诚实缺席,不 404 不静默——工程纪律 5/7)。
// 全部是用户内容读面:上游身份与库 ACL 裁决可见性(§5.3),不经管理门。
type MediaShowsBackend interface {
	// MediaNextUp 追剧面。产品规则(面内钉死,client 不接触上游参数词):
	// SeriesID 非空 = "这一部剧的下一集"(播放收尾连播的查询),集成面
	// 据此排除 resumable——自然看完的一集不得作为它自己的下一集回来
	// (误连播比不连播更伤用户);空 = 全库 NextUp 行,resumable 语义归
	// 上游默认。
	MediaNextUp(ctx context.Context, auth MediaAuth, f MediaNextUpFilter) (MediaItemsPage, error)
	// MediaSimilar 相似推荐(页长由集成面钉死,面内词越少越好)。
	MediaSimilar(ctx context.Context, auth MediaAuth, itemID string) (MediaItemsPage, error)
	// MediaSeasons 剧集的季清单(集数/未看数随投影如实携带)。
	MediaSeasons(ctx context.Context, auth MediaAuth, seriesID string) (MediaItemsPage, error)
	// MediaEpisodes 剧集的集清单(seasonID 空 = 全季)。
	MediaEpisodes(ctx context.Context, auth MediaAuth, seriesID, seasonID string) (MediaItemsPage, error)
}

// MediaNextUpFilter 是追剧面查询的产品形状(limit nil = 面内缺省 12)。
type MediaNextUpFilter struct {
	SeriesID string
	Limit    *int
}

// MediaNextUpDefaultLimit 是 /api/media/nextup 缺省页长(首页一行的
// 量级;显式 limit 必须 >= 1)。
const MediaNextUpDefaultLimit = 12

// MaxMediaListLimit 是 media 面页大上限(与 files 面 MaxListLimit 同款
// 裁决,naslo-0nr3q):limit 逐字透传上游查询,无上限的页大词让任一持媒
// 体使用权的会话对家庭 Jellyfin 施加内存/CPU 放大;越界 422,不放大。
const MaxMediaListLimit = 500

// MediaItemsInput 是 playlist/collection 条目增删请求体。
type MediaItemsInput struct {
	ItemIDs []string `json:"itemIds"`
}

// MediaDownloadPlan 是一次下载出口的结论:id + 产品资源路由(ticket)。
// resourceUrl 是 /api/media/resources/{ticket}——绝不携带上游 URL 或
// 凭据(§5.8 同款)。
type MediaDownloadPlan struct {
	ID          string `json:"id"`
	ResourceURL string `json:"resourceUrl"`
}

// MediaLibraryFolder 是建库请求里的一个媒体源(Shared Folder 稳定引用
// + 容器内挂载路径 + §5.5.1 主体集)。
type MediaLibraryFolder struct {
	ID                string   `json:"id"`
	MountPath         string   `json:"mountPath"`
	AllowedPrincipals []string `json:"allowedPrincipals"`
}

// MediaDeps 是装配注入面(构造期 fail-closed)。
type MediaDeps struct {
	Backend  MediaBackend
	Sessions SessionResolver
	// Authorize 是媒体应用管理写动词的授权门(naslo-6xx.11;
	// architecture.md §6.1:官方应用的管理权与用户内容权分开授权,登录
	// 会话本身不够)。只作用于库管理路由(建库/删库/PATCH·ACL 保存/扫描
	// 触发);读/浏览/播放与个人内容写面不经过本门。装配接 identity 权利
	// 事实(持 rights.RightManageMedia 的主体;当前产品词汇下 = ADMIN 角色
	// 主体,与 audit/bundle 的 admin 门同宽),typed 拒绝逐字透传。必填:
	// 缺席是装配错误,绝不默认放行(fail-open 禁止;缺门的面拒绝存在——
	// audit/bundle 同裁决)。
	Authorize func(ctx context.Context, uid string) error
	// AuthorizeUse 是媒体应用使用权的逐请求授权门(naslo-uw6y;
	// architecture.md §7:应用专用 API 入口逐请求复验「会话、用户状态和
	// 应用授权」——会话与用户状态由 Sessions 复验,本门补应用授权)。
	// 作用于读/浏览/流面(扫描状态读亦归本门,naslo-f6jy)与个人内容写
	// 面(favorite/played/播放四动词/playlist/collection/下载铸票,
	// naslo-33us 起收进本门,不再维持会话门裸行——per-app usage grants
	// 落地日不得留绕过点);管理写动词仍归 Authorize。装配接 identity
	// 权利事实(rights.RightUseMedia 的主体;当前产品词汇下 = 持产品角色
	// 的 NAS 用户主体,协议账户无角色 typed 拒绝),typed 拒绝逐字透传。
	// 必填:缺席是装配错误,绝不默认放行(fail-open 禁止;Authorize 同
	// 裁决)。
	AuthorizeUse func(ctx context.Context, uid string) error
	Now          func() time.Time // nil → time.Now
	// Streams 是在途字节流的活动注册表(naslo-hy2a;architecture.md §7
	// 「NAS 会话失效、退出或用户禁用时……关闭对应活动流」):流式路由
	// (resources/{ticket})在进入字节拷贝前登记请求的派生 context 取消,
	// 会话撤销/主体全撤/会话到期凭它取消匹配的在途流。与 TokenHash 成对:
	// 缺席 = 本面未接撤销联动(隔离 handler 测试可如此,行为与逐请求会
	// 话门一致);给了 Streams 不给 TokenHash = 流登记了也拆不到(登记键
	// 是持久化哈希,OnRevoke 事件载荷同词),构造期拒绝(fail-open 禁止,
	// events.go TokenHash 同裁决)。生产装配恒成对注入(wiring 测试钉死)。
	Streams *appstream.Registry
	// TokenHash 把原始会话 cookie 值哈希为持久化形态(auth.TokenHashHex,
	// 组合根注入——api 是公共设施不 import 域,archtest 规则 (e));在途
	// 流凭它在注册表打标,SessionStore.OnRevoke 的哈希分支凭同一词拆流。
	TokenHash func(raw string) string
}

// MediaService 服务 §5.12 的全部路由(含二期可选能力面)。
type MediaService struct {
	backend      MediaBackend
	sessions     SessionResolver
	authorize    func(ctx context.Context, uid string) error
	authorizeUse func(ctx context.Context, uid string) error
	now          func() time.Time
	// 在途流撤销联动(naslo-hy2a;nil = 面未接,见 MediaDeps.Streams)。
	streams   *appstream.Registry
	tokenHash func(string) string
	// 二期能力面(可选;nil = 相应路由 typed NOT_IMPLEMENTED)。
	collections MediaCollectionsBackend
	egress      MediaEgressBackend
	// 三期能力面(naslo-6xx.35 Shows 族读面;同款可选纪律)。
	shows MediaShowsBackend
}

// NewMediaService 接线 Media 面。二期能力面经类型断言探测(向后兼容:
// 只实现基线 MediaBackend 的装配照常组装)。
func NewMediaService(deps MediaDeps) (*MediaService, error) {
	if deps.Backend == nil {
		return nil, errs.E(errs.CodeInternal, "api: media requires a backend")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: media requires a session resolver")
	}
	// 管理授权门必填(naslo-6xx.11:当前实现缺少媒体管理授权门时必须
	// 拒绝管理写入,不得把会话门默认为授权)。
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: media requires a media management authorizer")
	}
	// 使用权门必填(naslo-uw6y:读面的逐请求应用授权复验缺门 = 会话门
	// 默认为授权的 fail-open,拒绝存在)。
	if deps.AuthorizeUse == nil {
		return nil, errs.E(errs.CodeInternal, "api: media requires a media usage authorizer")
	}
	// 在途流撤销联动的成对门(naslo-hy2a):注册表在场而哈希函数缺席 =
	// 流打不了标、撤销拆不到,拒绝装配(fail-closed)。
	if deps.Streams != nil && deps.TokenHash == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: media stream teardown registry requires a session token-hash (fail-closed; untagged streams could not be closed on revocation)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	s := &MediaService{backend: deps.Backend, sessions: deps.Sessions, authorize: deps.Authorize,
		authorizeUse: deps.AuthorizeUse, now: now,
		streams: deps.Streams, tokenHash: deps.TokenHash}
	if cb, ok := deps.Backend.(MediaCollectionsBackend); ok {
		s.collections = cb
	}
	if eb, ok := deps.Backend.(MediaEgressBackend); ok {
		s.egress = eb
	}
	if sb, ok := deps.Backend.(MediaShowsBackend); ok {
		s.shows = sb
	}
	return s, nil
}

// Handler builds the routing。方法+路径模式由 ServeMux 分派(405 免费得
// 到);resources 是流式路由,单独接。
func (s *MediaService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "media").withFallbackFace("")
	// 读/浏览/流面与个人内容写面逐请求复验应用授权(naslo-uw6y 起读面,
	// naslo-33us 起写面同门;g.usage = 会话门 + AuthorizeUse 门,typed 拒
	// 绝逐字透传);管理写动词归 g.admin。
	mux.Handle("GET /api/media/home", g.usage(contextAdmin(s.authorizeUse), s.serveHome))
	mux.Handle("GET /api/media/libraries", g.usage(contextAdmin(s.authorizeUse), s.serveLibrariesList))
	mux.Handle("POST /api/media/libraries", g.admin(contextAdmin(s.authorize), s.serveLibrariesCreate))
	mux.Handle("PATCH /api/media/libraries/{id}", g.admin(contextAdmin(s.authorize), s.serveLibraryPatch))
	mux.Handle("DELETE /api/media/libraries/{id}", g.admin(contextAdmin(s.authorize), s.serveLibraryDelete))
	mux.Handle("POST /api/media/libraries/{id}/scan", g.admin(contextAdmin(s.authorize), s.serveLibraryScan))
	// 扫描状态读(naslo-f6jy):只读进度面,是「使用媒体」的伴随事实
	// (扫描的是用户可见的媒体库),归使用权门、与读/浏览/流面同门;
	// 触发扫描的写动词(上一行)仍归管理门。
	mux.Handle("GET /api/media/scan", g.usage(contextAdmin(s.authorizeUse), s.serveMediaScanStatus))
	mux.Handle("GET /api/media/items", g.usage(contextAdmin(s.authorizeUse), s.serveItems))
	mux.Handle("GET /api/media/items/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveItem))
	mux.Handle("GET /api/media/search", g.usage(contextAdmin(s.authorizeUse), s.serveSearch))
	mux.Handle("POST /api/media/items/{id}/favorite", g.usage(contextAdmin(s.authorizeUse), s.favorite(true)))
	mux.Handle("DELETE /api/media/items/{id}/favorite", g.usage(contextAdmin(s.authorizeUse), s.favorite(false)))
	mux.Handle("POST /api/media/items/{id}/played", g.usage(contextAdmin(s.authorizeUse), s.played(true)))
	mux.Handle("DELETE /api/media/items/{id}/played", g.usage(contextAdmin(s.authorizeUse), s.played(false)))
	mux.Handle("POST /api/media/playback/{id}/prepare", g.usage(contextAdmin(s.authorizeUse), s.servePlaybackPrepare))
	mux.Handle("POST /api/media/playback/{id}/start", g.usage(contextAdmin(s.authorizeUse), s.servePlaybackStart))
	mux.Handle("POST /api/media/playback/{id}/progress", g.usage(contextAdmin(s.authorizeUse), s.servePlaybackProgress))
	mux.Handle("POST /api/media/playback/{id}/stop", g.usage(contextAdmin(s.authorizeUse), s.servePlaybackStop))
	mux.Handle("GET /api/media/resources/{ticket}", g.usage(contextAdmin(s.authorizeUse), s.serveResource))
	// 二期(6xx.6.2):playlist/collection 写面 + 下载出口。个人内容写面
	// 自 naslo-33us 起与读面同挂使用权门(§7 每请求复验应用授权——下载
	// 铸票面尤其如此,per-app usage grants 落地日不得留绕过点);内容归属
	// 仍由上游身份与库 ACL 裁决,使用权不是内容权。
	mux.Handle("POST /api/media/playlists", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistCreate))
	mux.Handle("PATCH /api/media/playlists/{id}", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistPatch))
	mux.Handle("DELETE /api/media/playlists/{id}", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistDelete))
	mux.Handle("GET /api/media/playlists/{id}/items", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistItems))
	mux.Handle("POST /api/media/playlists/{id}/items", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistItemsAdd))
	mux.Handle("DELETE /api/media/playlists/{id}/items", g.usage(contextAdmin(s.authorizeUse), s.servePlaylistItemsRemove))
	mux.Handle("POST /api/media/collections", g.usage(contextAdmin(s.authorizeUse), s.serveCollectionCreate))
	mux.Handle("DELETE /api/media/collections/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveCollectionDelete))
	mux.Handle("POST /api/media/collections/{id}/items", g.usage(contextAdmin(s.authorizeUse), s.serveCollectionItemsAdd))
	mux.Handle("DELETE /api/media/collections/{id}/items", g.usage(contextAdmin(s.authorizeUse), s.serveCollectionItemsRemove))
	mux.Handle("POST /api/media/items/{id}/download", g.usage(contextAdmin(s.authorizeUse), s.serveDownload))
	// 三期(naslo-6xx.35):Shows 族读面(能力面缺席 = 路由在,501)。
	mux.Handle("GET /api/media/nextup", g.usage(contextAdmin(s.authorizeUse), s.serveNextUp))
	mux.Handle("GET /api/media/items/{id}/similar", g.usage(contextAdmin(s.authorizeUse), s.serveSimilar))
	mux.Handle("GET /api/media/items/{id}/seasons", g.usage(contextAdmin(s.authorizeUse), s.serveSeasons))
	mux.Handle("GET /api/media/items/{id}/episodes", g.usage(contextAdmin(s.authorizeUse), s.serveEpisodes))
	return mux
}

func (s *MediaService) serveHome(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	view, err := s.backend.MediaHome(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *MediaService) serveLibrariesList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	libs, err := s.backend.MediaLibraries(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	// 管理形态字段按主体裁剪(naslo-qom4):列表本身是使用权伴随事实
	// (home 视图 join collectionType),但 MountPath/SharedFolders/
	// AllowedPrincipals 是管理配置——对非管理主体它们是完整存储拓扑与
	// 授权主体清单的侦察面(§11.1 授权先决定可见集合)。管理判定复用
	// 管理写动词的同一 Authorize 事实;判定面失败按非管理收口(fail
	// closed)。
	admin := s.authorize(r.Context(), principal.UID) == nil
	if !admin {
		for i := range libs {
			libs[i].MountPath = ""
			libs[i].SharedFolders = nil
			libs[i].AllowedPrincipals = nil
		}
	}
	if libs == nil {
		libs = []MediaLibraryView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Libraries []MediaLibraryView `json:"libraries"`
	}{libs})
}

func (s *MediaService) serveLibrariesCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		Name           string               `json:"name"`
		CollectionType string               `json:"collectionType"`
		Folders        []MediaLibraryFolder `json:"folders"`
	}
	if !mediaDecode(w, r, &body) {
		return
	}
	switch {
	case strings.TrimSpace(body.Name) == "":
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: library name is required", "field", "name"))
		return
	case body.CollectionType == "":
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: collection type is required", "field", "collectionType"))
		return
	case len(body.Folders) == 0:
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: at least one shared folder is required", "field", "folders"))
		return
	}
	lv, err := s.backend.MediaCreateLibrary(r.Context(), auth, body.Name, body.CollectionType, body.Folders)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusCreated, lv)
}

func (s *MediaService) serveLibraryPatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !mediaRequireID(w, "library", r.PathValue("id")) {
		return
	}
	var body struct {
		AllowedPrincipals []string `json:"allowedPrincipals"`
	}
	if !mediaDecode(w, r, &body) {
		return
	}
	lv, err := s.backend.MediaUpdateLibraryACL(r.Context(), auth, r.PathValue("id"), body.AllowedPrincipals)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, lv)
}

func (s *MediaService) serveLibraryDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !mediaRequireID(w, "library", r.PathValue("id")) {
		return
	}
	if err := s.backend.MediaDeleteLibrary(r.Context(), auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *MediaService) serveLibraryScan(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !mediaRequireID(w, "library", r.PathValue("id")) {
		return
	}
	st, err := s.backend.MediaScanLibrary(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *MediaService) serveMediaScanStatus(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	st, err := s.backend.MediaScanStatus(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *MediaService) serveItems(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	q := r.URL.Query()
	f := MediaItemsFilter{
		ParentID:         q.Get("parentId"),
		Recursive:        q.Get("recursive") == "true",
		IncludeItemTypes: q.Get("types"),
		SortBy:           q.Get("sortBy"),
		SortOrder:        q.Get("sortOrder"),
		SearchTerm:       q.Get("searchTerm"),
		Genres:           q["genre"],
		Years:            q["year"],
		Filters:          q.Get("filters"),
	}
	if v := q.Get("startIndex"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: startIndex must be a non-negative integer", "field", "startIndex"))
			return
		}
		f.StartIndex = &n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxMediaListLimit {
			writeError(w, "", errs.E(errs.CodeSchemaInvalid,
				"media: limit must be between 1 and "+strconv.Itoa(MaxMediaListLimit),
				"field", "limit", "max", strconv.Itoa(MaxMediaListLimit)))
			return
		}
		f.Limit = &n
	}
	page, err := s.backend.MediaItems(r.Context(), auth, f)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *MediaService) serveItem(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	item, err := s.backend.MediaItem(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *MediaService) serveSearch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: search term q is required", "field", "q"))
		return
	}
	items, err := s.backend.MediaSearch(r.Context(), auth, term)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if items == nil {
		items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Items []MediaItemView `json:"items"`
	}{items})
}

func (s *MediaService) favorite(on bool) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
		auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
		if !mediaRequireID(w, "item", r.PathValue("id")) {
			return
		}
		state, err := s.backend.MediaSetFavorite(r.Context(), auth, r.PathValue("id"), on)
		if err != nil {
			writeError(w, "", err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			ID         string `json:"id"`
			IsFavorite bool   `json:"isFavorite"`
		}{r.PathValue("id"), state})
	}
}

func (s *MediaService) played(on bool) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
		auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
		if !mediaRequireID(w, "item", r.PathValue("id")) {
			return
		}
		state, err := s.backend.MediaSetPlayed(r.Context(), auth, r.PathValue("id"), on)
		if err != nil {
			writeError(w, "", err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			ID     string `json:"id"`
			Played bool   `json:"played"`
		}{r.PathValue("id"), state})
	}
}

func (s *MediaService) servePlaybackPrepare(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	var body MediaPlaybackRequest
	if !mediaDecode(w, r, &body) {
		return
	}
	plan, err := s.backend.MediaPreparePlayback(r.Context(), auth, r.PathValue("id"), body)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// playbackEvent 是 §5.9 三事件的公共壳(item id 在路由;报告体在 body)。
func (s *MediaService) playbackEvent(verb string) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
		auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
		if !mediaRequireID(w, "item", r.PathValue("id")) {
			return
		}
		var body MediaPlaybackReport
		if !mediaDecode(w, r, &body) {
			return
		}
		if body.PlaySessionID == "" {
			writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: playSessionId is required", "field", "playSessionId"))
			return
		}
		var err error
		switch verb {
		case "start":
			err = s.backend.MediaStartPlayback(r.Context(), auth, r.PathValue("id"), body)
		case "progress":
			err = s.backend.MediaPlaybackProgress(r.Context(), auth, r.PathValue("id"), body)
		case "stop":
			err = s.backend.MediaStopPlayback(r.Context(), auth, r.PathValue("id"), body)
		}
		if err != nil {
			writeError(w, "", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *MediaService) servePlaybackStart(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	s.playbackEvent("start")(w, r, p)
}

func (s *MediaService) servePlaybackProgress(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	s.playbackEvent("progress")(w, r, p)
}

func (s *MediaService) servePlaybackStop(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	s.playbackEvent("stop")(w, r, p)
}

// serveResource 是流式资源路由:每次请求重新校验 session(§8.3),把
// ticket 与会话事实交网关;网关 typed 错误在流开始前渲染信封,流开始
// 后的错误由网关写侧处理(响应已提交,不再改写)。
//
// 在途流撤销联动(naslo-hy2a):字节拷贝开始前把本请求登记进活动流注
// 册表(键 = 持久化 token 哈希 + 主体 UID),网关的上游请求与 io.Copy
// 全程由派生 context 驱动——单会话撤销/主体全撤/会话到期取消匹配登记
// 即断流;流结束(自然完成或被取消)defer 注销。登记失败 = guard 之后的
// 不变式破坏,在写出任何字节前 typed 拒绝(不放行拆不到的流)。
func (s *MediaService) serveResource(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	r, done, err := trackRequestStream(r, s.streams, s.tokenHash, auth.SessionID, auth.PrincipalUID)
	if err != nil {
		writeError(w, "", err)
		return
	}
	defer done()
	if err := s.backend.ServeMediaResource(w, r, auth, r.PathValue("ticket")); err != nil {
		writeError(w, "", err)
		return
	}
}

// ===== 二期路由(6xx.6.2):playlist/collection 写面 + 下载出口。=====

// collectionsOf 是能力面守卫:缺席 = typed NOT_IMPLEMENTED(路由在,
// 装配未实现该能力面;诚实缺席,绝不 404/静默)。
func (s *MediaService) collectionsOf(w http.ResponseWriter) (MediaCollectionsBackend, bool) {
	if s.collections == nil {
		writeError(w, "", errs.E(errs.CodeNotImplemented,
			"media playlist/collection management is not wired into this assembly"))
		return nil, false
	}
	return s.collections, true
}

// requireItemIDs 是条目增删的形状门(空清单 = 无意义调用,422)。
func (s *MediaService) requireItemIDs(w http.ResponseWriter, in MediaItemsInput) ([]string, bool) {
	if len(in.ItemIDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: itemIds must carry at least one item", "field", "itemIds"))
		return nil, false
	}
	return in.ItemIDs, true
}

func (s *MediaService) servePlaylistCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	var body struct {
		Name    string   `json:"name"`
		ItemIDs []string `json:"itemIds"`
	}
	if !mediaDecode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: playlist name is required", "field", "name"))
		return
	}
	view, err := cb.MediaCreatePlaylist(r.Context(), auth, body.Name, body.ItemIDs)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *MediaService) servePlaylistPatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "playlist", r.PathValue("id")) {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !mediaDecode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: playlist name is required", "field", "name"))
		return
	}
	view, err := cb.MediaUpdatePlaylist(r.Context(), auth, r.PathValue("id"), body.Name)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *MediaService) servePlaylistDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "playlist", r.PathValue("id")) {
		return
	}
	if err := cb.MediaDeletePlaylist(r.Context(), auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *MediaService) servePlaylistItems(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "playlist", r.PathValue("id")) {
		return
	}
	page, err := cb.MediaPlaylistItems(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *MediaService) servePlaylistItemsAdd(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	s.playlistItemsVerb(w, r, func(cb MediaCollectionsBackend, ctx context.Context, auth MediaAuth, id string, ids []string) error {
		return cb.MediaAddPlaylistItems(ctx, auth, id, ids)
	}, principal)
}

func (s *MediaService) servePlaylistItemsRemove(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	s.playlistItemsVerb(w, r, func(cb MediaCollectionsBackend, ctx context.Context, auth MediaAuth, id string, ids []string) error {
		return cb.MediaRemovePlaylistItems(ctx, auth, id, ids)
	}, principal)
}

// playlistItemsVerb 是增/删条目的公共壳(verb 只在集成调用选择)。
func (s *MediaService) playlistItemsVerb(w http.ResponseWriter, r *http.Request,
	verb func(MediaCollectionsBackend, context.Context, MediaAuth, string, []string) error, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "playlist", r.PathValue("id")) {
		return
	}
	var in MediaItemsInput
	if !mediaDecode(w, r, &in) {
		return
	}
	ids, ok := s.requireItemIDs(w, in)
	if !ok {
		return
	}
	if err := verb(cb, r.Context(), auth, r.PathValue("id"), ids); err != nil {
		writeError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *MediaService) serveCollectionCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	var body struct {
		Name    string   `json:"name"`
		ItemIDs []string `json:"itemIds"`
	}
	if !mediaDecode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: collection name is required", "field", "name"))
		return
	}
	view, err := cb.MediaCreateCollection(r.Context(), auth, body.Name, body.ItemIDs)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *MediaService) serveCollectionDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "collection", r.PathValue("id")) {
		return
	}
	if err := cb.MediaDeleteCollection(r.Context(), auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *MediaService) serveCollectionItemsAdd(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	s.collectionItemsVerb(w, r, func(cb MediaCollectionsBackend, ctx context.Context, auth MediaAuth, id string, ids []string) error {
		return cb.MediaAddCollectionItems(ctx, auth, id, ids)
	}, principal)
}

func (s *MediaService) serveCollectionItemsRemove(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	s.collectionItemsVerb(w, r, func(cb MediaCollectionsBackend, ctx context.Context, auth MediaAuth, id string, ids []string) error {
		return cb.MediaRemoveCollectionItems(ctx, auth, id, ids)
	}, principal)
}

func (s *MediaService) collectionItemsVerb(w http.ResponseWriter, r *http.Request,
	verb func(MediaCollectionsBackend, context.Context, MediaAuth, string, []string) error, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	cb, ok := s.collectionsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "collection", r.PathValue("id")) {
		return
	}
	var in MediaItemsInput
	if !mediaDecode(w, r, &in) {
		return
	}
	ids, ok := s.requireItemIDs(w, in)
	if !ok {
		return
	}
	if err := verb(cb, r.Context(), auth, r.PathValue("id"), ids); err != nil {
		writeError(w, "", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// serveDownload 是下载出口:铸 §5.8 同机制的资源 ticket,结论只携带产
// 品资源路由。上游权限(EnableContentDownloading)是真实执行点,越权
// 403 typed 透传(§5.3;UI 可见性不是授权控制)。
func (s *MediaService) serveDownload(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if s.egress == nil {
		writeError(w, "", errs.E(errs.CodeNotImplemented,
			"media download is not wired into this assembly"))
		return
	}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	plan, err := s.egress.MediaPrepareDownload(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// ===== 三期路由(naslo-6xx.35):Shows 族读面。=====

// showsOf 是能力面守卫(6xx.6.2 collectionsOf 同款):缺席 = typed
// NOT_IMPLEMENTED——路由在册而装配未实现该能力面,诚实缺席。
func (s *MediaService) showsOf(w http.ResponseWriter) (MediaShowsBackend, bool) {
	if s.shows == nil {
		writeError(w, "", errs.E(errs.CodeNotImplemented,
			"media next-up/similar/seasons faces are not wired into this assembly"))
		return nil, false
	}
	return s.shows, true
}

// serveNextUp 是追剧面(首页 NextUp 行与播放收尾"下一集"共用):limit
// 缺省 12、非正整数/非数字 typed 422;seriesId 透传给能力面(其存在即
// "这一部剧的下一集"产品语义,见 MediaShowsBackend.MediaNextUp)。
func (s *MediaService) serveNextUp(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	sb, ok := s.showsOf(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := MediaNextUpFilter{SeriesID: q.Get("seriesId")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxMediaListLimit {
			writeError(w, "", errs.E(errs.CodeSchemaInvalid,
				"media: limit must be between 1 and "+strconv.Itoa(MaxMediaListLimit),
				"field", "limit", "max", strconv.Itoa(MaxMediaListLimit)))
			return
		}
		f.Limit = &n
	} else {
		def := MediaNextUpDefaultLimit
		f.Limit = &def
	}
	page, err := sb.MediaNextUp(r.Context(), auth, f)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

// serveSimilar 是相似推荐行(页长钉在集成面;条目 id 从路由来)。
func (s *MediaService) serveSimilar(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	sb, ok := s.showsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	page, err := sb.MediaSimilar(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

// serveSeasons 是剧集的季清单(集数/未看数/进度随条目投影如实携带,
// 上游缺席的字段位省略,呈现层不发明)。
func (s *MediaService) serveSeasons(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	sb, ok := s.showsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	page, err := sb.MediaSeasons(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

// serveEpisodes 是剧集的集清单(seasonId 可选:缺席 = 全季)。
func (s *MediaService) serveEpisodes(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := MediaAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	sb, ok := s.showsOf(w)
	if !ok {
		return
	}
	if !mediaRequireID(w, "item", r.PathValue("id")) {
		return
	}
	page, err := sb.MediaEpisodes(r.Context(), auth, r.PathValue("id"), r.URL.Query().Get("seasonId"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	if page.Items == nil {
		page.Items = []MediaItemView{}
	}
	writeJSON(w, http.StatusOK, page)
}

// mediaIDShape 是 §7「不接受客户端提供任意上游目标」(naslo-p26v)在
// media 面的路径 id 词形门:Go 1.22 mux 的 {id} 按转义路径逐段匹配、
// PathValue 返回解码值,%2F、编码点段、%3F、%23 可令 id 携带 /、../、
// ?、# 进入后端合同层的裸 baseURL+path 拼接(jellyfin contract.go
// endpoint.call / playback.go / gateway.go 的 "/Items/"+id 直拼),改写
// 上游路由。photos 面已把该机制钉为威胁并加词形门(photosIDShape,
// naslo-x547);media 面同裁决。文法与集成面 validImageItemID
// (jellyfin/browse.go)同词:[A-Za-z0-9_-]+ 非空——Jellyfin item id 词
// 域,天然排除 /、?、#、空格与控制字符。本门只裁决词形:合格逐字放行
// (不改写、不规范化),不合格 typed 422。resources/{ticket} 不经本门:
// ticket 是网关自铸的 opaque 随机词,形状由铸票侧裁决(§5.8)。
func mediaIDShape(id string) bool {
	if id == "" {
		return false
	}
	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_':
		default:
			return false
		}
	}
	return true
}

// mediaRequireID 是路径 id 词形门的统一写出口(photosRequireID 同型):
// kind 是产品词(item|library|playlist|collection),不合格写 typed 422
// 信封并返回 false。
func mediaRequireID(w http.ResponseWriter, kind, id string) bool {
	if mediaIDShape(id) {
		return true
	}
	writeError(w, "", errs.E(errs.CodeSchemaInvalid,
		"media: "+kind+" id must match [A-Za-z0-9_-]+", "field", "id"))
	return false
}

// mediaDecode 是本面私有的严格解码(64 KiB 通用 body 预算,未知字段/
// 重复键 = 422;setup.go 同档,面内私有副本纪律)。
func mediaDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, "", errs.E(errs.CodePayloadTooLarge, "media: request body exceeds the budget"))
		return false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return true // 空体 = 全缺省(PATCH/播放面允许)
	}
	if err := jsonx.DecodeStrict(raw, v); err != nil {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "media: request body is not the pinned schema"))
		return false
	}
	return true
}
