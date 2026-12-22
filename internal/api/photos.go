package api

// photos.go — Photos 产品 API(immich.md §6.15 = 专题总览 §7.2;
// naslo-6xx.5.1)。
//
// 契约纪律(逐字):前端只依赖以下 Naslo 路由;Immich DTO 与路径不泄
// 漏到客户端(本面的 wire DTO 是最小投影的镜像);浏览器不拿 Immich
// accessToken,也不直接访问 Immich URL(资源只经本面流式路由,§6.6
// asset ID + 固定资源类型,不另发资源 ticket);上传元数据走
// Naslo 词表(X-Photos-Checksum + 查询参数),Immich multipart 字段词
// 汇由适配器对钉,不出本面。
//
//	GET    /api/photos/timeline/buckets
//	GET    /api/photos/timeline/bucket
//	GET    /api/photos/assets/{id}
//	GET    /api/photos/assets/{id}/thumbnail
//	GET    /api/photos/assets/{id}/original
//	GET    /api/photos/assets/{id}/video
//	PUT    /api/photos/assets
//	PUT    /api/photos/assets/{id}
//	DELETE /api/photos/assets
//	POST   /api/photos/uploads/check
//	POST   /api/photos/uploads
//	GET    /api/photos/albums
//	POST   /api/photos/albums
//	GET    /api/photos/albums/{id}
//	PATCH  /api/photos/albums/{id}
//	DELETE /api/photos/albums/{id}
//	POST   /api/photos/search
//	GET    /api/photos/people
//	GET    /api/photos/people/{id}
//	GET    /api/photos/memories
//	GET    /api/photos/map
//	GET    /api/photos/libraries
//	POST   /api/photos/libraries
//	PATCH  /api/photos/libraries/{id}
//	DELETE /api/photos/libraries/{id}
//	POST   /api/photos/libraries/{id}/scan
//	POST   /api/photos/trash/restore
//	POST   /api/photos/trash/empty
//
// 资产写动词(PUT/DELETE /api/photos/assets*)的契约依据是 §6.13:用户
// 界面模块清单逐字含 Favorites 与 Trash,资产写闭环(收藏/归档/删除入
// 回收站/描述)是该模块的业务面——§6.15 路由表钉于 6xx.5.1 轮,本表随
// naslo-6xx.18 扩面,不预建 §6.15 之外的动词(纪律 10)。全部是用户内
// 容词:收藏/归档/删除由上游身份与库 ACL 裁决,不经管理门。
// 依赖方向(archtest (e),media.go 同款):api 是公共设施,不依赖具体
// 集成实现;上游事实经 PhotosBackend 消费者小接口进入,装配(cmd/nasd)
// 在 internal/integrations/immich 的服务面之上实现它并注入(适配器随
// §6.6–§6.14 客户端面落地的票收口)。wire DTO 是本面私有投影。
//
// 面内纪律(identity-security.md §4,media.go 同款):会话门复用
// SessionCookieName + SessionResolver 既有模式;每个请求解析 naslo
// session 后把 session 标识与主体 UID 交给后端面——访问主体永远由服务
// 端会话决定,不接受请求方提交的后端用户 ID/token/任意 upstream URL
// (README §2.1 逐字);资源路由每次请求重新校验 session(§8.3)。
// 错误一律 errs 信封;上游 401/403 typed 透传,绝不在任何一层换管理凭
// 据重试(README §8)。上传/原图/视频不整文件缓冲(§11.4):本面不解
// 析 multipart,字节流直交后端面。
//
// 应用使用权门(naslo-uw6y;architecture.md §7「nasd 内的应用专用 API 入口
// 在每次请求中复验当前 NAS 会话、用户状态和应用授权」):全部读/浏览/流
// 面与用户内容写面(assets 更新/删除、uploads、albums CRUD、专辑分享、
// 回收站动词,naslo-33us 收口)在会话门之外还要求相册应用使用权
// (rights.RightUsePhotos),门经 PhotosDeps.AuthorizeUse 注入、缺席即
// 构造失败(fail-closed,Authorize 同裁决);会话与用户状态两项由会话门
// 逐请求复验,本门补第三项应用授权。内容可见性仍由上游身份与库 ACL
// 裁决,使用权不是内容权。
//
// External Library 纪律(§6.2.2/§6.12):客户端只声明 Shared Folder 稳
// 定 ID(folderID),容器内挂载路径由策展面派生(/naslo/photos/external/
// <id>);本面不接受任意 importPaths——挂载面是策展事实,不是参数。建库
// owner 同理不在 wire 面:恒为当前会话映射用户(server 端按 §6.9 稳定
// 映射解析,禁止跨主体建库;naslo-6xx.33)。
//
// 装配交接(cmd 禁碰,主 agent 收口;wiring.go 的 routes 表加一项,与
// media.go 同款):
//
//	photosSvc, err := api.NewPhotosService(api.PhotosDeps{Backend: <immich 适配器>, Sessions: <既有 sessionResolver 适配器>, Authorize: <相册管理权判定,持 rights.RightManagePhotos 主体>, AuthorizeUse: <相册使用权判定,持 rights.RightUsePhotos 主体>})
//	{patterns: []string{"/api/photos", "/api/photos/"}, handler: api.CSRFMiddleware(photosSvc.Handler())}
//
// CSRF 门必须与本面同挂(/api/photos 不在 /api/v1 子树内;unsafe 方法
// POST/PUT/PATCH/DELETE 都在本面——PUT 是 naslo-6xx.18 的资产写动词面,
// csrfUnsafeMethods 已含 PUT)。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/appstream"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// PhotosAuth 是本面交给后端面的会话事实(naslo session 标识 + 主体;
// 后端面据此解析映射与用户 session,绝不接受更多)。
type PhotosAuth struct {
	SessionID    string
	PrincipalUID string
}

// PhotosAssetRef 是一个资产的稳定引用(时间线桶与记忆里的最小形状)。
// Thumbhash(naslo-p72a)是上游缩略图版本词(base64 逐字,桶面列式解码/
// 记忆面资产词随行),官方客户端以 c=<thumbhash> 作缩略 URL 缓存键;空值
// omitempty = 上游缺席的诚实词形。
type PhotosAssetRef struct {
	ID        string `json:"id"`
	Thumbhash string `json:"thumbhash,omitempty"`
}

// PhotosPersonRef 是一个人物的稳定引用(资产详情投影内)。
type PhotosPersonRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// PhotosTimelineBucketView 是一个时间线桶(§6.6:buckets 读法返回计数,
// bucket 读法返回桶内资产;前端按桶虚拟化,Naslo 不再建照片索引)。
type PhotosTimelineBucketView struct {
	TimeBucket string           `json:"timeBucket"`
	Count      int64            `json:"count"`
	Assets     []PhotosAssetRef `json:"assets,omitempty"`
}

// PhotosTimelineFilter 是时间线视图词(§6.13 Favorites/Trash/归档视图的
// 产品词表;指针 nil = 不声明该过滤,零值全空 = 上游缺省,本面不替前端
// 猜默认视图)。order 是 asc|desc 词(排序方向,通用词)。
type PhotosTimelineFilter struct {
	Favorite *bool
	Trashed  *bool
	Archived *bool
	PersonID string
	AlbumID  string
	Order    string
}

// PhotosAssetView 是一个资产的 wire 投影(§6.11:EXIF/拍摄时间/位置/
// OCR/人物/收藏/描述的事实源仍是 Immich;上游 AssetResponseDto 不越过
// 集成边界)。isTrashed/isArchived/takenAt 是回收站/归档/拍摄时间事实
// (naslo-6xx.18:前端须能区分资产是否在回收箱/归档)。
//
// Thumbhash(naslo-6xx.30)是上游缩略图版本词(base64 逐字),官方客户端
// 以 c=<thumbhash> 作缩略 URL 缓存键——上游缩略应答是硬缓存(实机
// v3.2.4 逐字:Cache-Control "private, max-age=86400, no-transform,
// stale-while-revalidate=2592000, stale-if-error=2592000",ETag/
// Last-Modified 虽在,协商缓存 24h 内不发生,兜不了底),资产替换/编辑/
// 缩略重生成后同 URL 命中旧缓存,只有换缓存键能救。空值 omitempty = 上
// 游缺席的诚实词形。时间线桶/记忆的 ref 面(PhotosAssetRef)同款携带
// (naslo-p72a:桶面列式解码与装配投影两跳已补),ref 面缩略 URL 在词在
// 时附 c=。
type PhotosAssetView struct {
	ID               string            `json:"id"`
	Type             string            `json:"type"`
	OriginalFileName string            `json:"originalFileName,omitempty"`
	FileCreatedAt    string            `json:"fileCreatedAt,omitempty"`
	FileModifiedAt   string            `json:"fileModifiedAt,omitempty"`
	Duration         string            `json:"duration,omitempty"`
	IsFavorite       bool              `json:"isFavorite"`
	IsTrashed        bool              `json:"isTrashed"`
	IsArchived       bool              `json:"isArchived"`
	Thumbhash        string            `json:"thumbhash,omitempty"`
	TakenAt          string            `json:"takenAt,omitempty"`
	City             string            `json:"city,omitempty"`
	Country          string            `json:"country,omitempty"`
	Description      string            `json:"description,omitempty"`
	OCR              string            `json:"ocr,omitempty"`
	People           []PhotosPersonRef `json:"people,omitempty"`
}

// PhotosAlbumView 是一个相册的 wire 投影。
type PhotosAlbumView struct {
	ID               string                  `json:"id"`
	Name             string                  `json:"name"`
	Description      string                  `json:"description,omitempty"`
	AssetCount       int64                   `json:"assetCount"`
	OwnerID          string                  `json:"ownerId,omitempty"`
	OwnerName        string                  `json:"ownerName,omitempty"`
	Shared           bool                    `json:"shared"`
	CanManageSharing bool                    `json:"canManageSharing"`
	Members          []PhotosAlbumMemberView `json:"members"`
}

// PhotosAlbumMemberView contains only the Naslo identity mapped from an
// Immich user UUID; backend names and email addresses never cross this DTO.
type PhotosAlbumMemberView struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Role   string `json:"role"`
}

// PhotosAlbumShareUserView is an eligible Naslo user, addressed by stable UID.
type PhotosAlbumShareUserView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PhotosAlbumAssetResultView struct {
	AssetID string `json:"assetId"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

// PhotosPersonView 是一个人物的 wire 投影(§6.10;合并/改名等上游控制
// 面不在本表,§6.15 逐字)。
type PhotosPersonView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	AssetCount int64  `json:"assetCount"`
}

// PhotosMemoryView 是一条回忆的 wire 投影(§6.10)。
type PhotosMemoryView struct {
	ID     string           `json:"id"`
	Title  string           `json:"title,omitempty"`
	Assets []PhotosAssetRef `json:"assets"`
}

// PhotosMapMarkerView 是一个地图标记的 wire 投影(§6.10)。
type PhotosMapMarkerView struct {
	AssetID string  `json:"assetId"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	City    string  `json:"city,omitempty"`
}

// PhotosLibraryView 是一个 External Library 的 wire 投影(§6.12:路径
// 与排除规则是可观察事实;owner 是映射反查的 Naslo principal UID,上游
// Immich 用户 UUID 不出 wire,与文件 ACL 无关)。
type PhotosLibraryView struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	OwnerID           string   `json:"ownerId"`
	ImportPaths       []string `json:"importPaths"`
	ExclusionPatterns []string `json:"exclusionPatterns,omitempty"`
	AssetCount        int64    `json:"assetCount"`
}

// PhotosLibraryCreate 是建库请求。owner 不在 wire 面:恒为当前会话映射
// 用户(server 端按 §6.9 稳定映射解析,禁止跨主体建库,naslo-6xx.33)——
// 请求体出现 ownerId 即未知字段,按本面严格解码纪律 422;§6.12 admin 代
// 建场景需要显式选 owner 时另开管理面路由,本面不预建列表面。来源只收
// Shared Folder 稳定 ID(挂载路径策展派生,见文件头纪律)。
type PhotosLibraryCreate struct {
	Name              string   `json:"name"`
	FolderID          string   `json:"folderId"`
	ExclusionPatterns []string `json:"exclusionPatterns,omitempty"`
}

// PhotosLibraryUpdate 是改库请求(PATCH 语义;上游 PUT 细节不外泄,
// §6.12 逐字)。
type PhotosLibraryUpdate struct {
	Name              *string   `json:"name,omitempty"`
	ExclusionPatterns *[]string `json:"exclusionPatterns,omitempty"`
}

// PhotosScanState 对应 Immich scan endpoint 的受理回执。上游 204 仅
// 表示已受理入队，v3.2.4 不提供每库 running/idle 观察。
type PhotosScanStatus string

const (
	PhotosScanAccepted PhotosScanStatus = "accepted"
	PhotosScanRunning  PhotosScanStatus = "running"
	PhotosScanIdle     PhotosScanStatus = "idle"
)

type PhotosScanState struct {
	Status PhotosScanStatus `json:"status"`
}

// PhotosUploadCheckRequest 是上传前批量去重检查体(§6.7:客户端算
// SHA-1,server 转发检查)。
type PhotosUploadCheckRequest struct {
	Assets []PhotosUploadCheckAsset `json:"assets"`
}

// PhotosUploadCheckAsset 是检查清单里的一项。
type PhotosUploadCheckAsset struct {
	ID       string `json:"id"`
	Checksum string `json:"checksum"`
}

// PhotosUploadCheckResult 是去重检查结论(逐资产 accept/duplicate;
// 上游决策的照实投影,不在本面二次推断)。
type PhotosUploadCheckResult struct {
	Results []PhotosUploadCheckEntry `json:"results"`
}

// PhotosUploadCheckEntry 是一个资产的检查结论(上游
// AssetBulkUploadCheckResult 的照实投影:naslo-6xx.20 起 action/reason/
// existingAssetId/isTrashed 如实透传,不在本面二次推断;id 是客户端回
// 声键,duplicate 是 reason=="duplicate" 的既存词,保留兼容)。
type PhotosUploadCheckEntry struct {
	ID              string `json:"id"`
	Action          string `json:"action"`
	Duplicate       bool   `json:"duplicate"`
	ExistingAssetID string `json:"existingAssetId,omitempty"`
	IsTrashed       bool   `json:"isTrashed,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// PhotosUploadResult 是一次上传的读回(上游 AssetMediaResponseDto 镜像:
// status created|duplicate 是上游去重判定词,如实透传不折算——重复上传
// 必须可被客户端感知,naslo-6xx.20)。
type PhotosUploadResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// PhotosAssetUpdate 是资产写词(§6.13:收藏/归档/描述;指针 nil = 不改;
// archived 是产品词,上游 visibility archive/timeline 的折算在后端面)。
type PhotosAssetUpdate struct {
	IsFavorite  *bool   `json:"isFavorite,omitempty"`
	Archived    *bool   `json:"archived,omitempty"`
	Description *string `json:"description,omitempty"`
}

// photosTimelineVisibility 把归档布尔折成上游 visibility 词(上游主时间
// 线同款词义:archived=false → timeline,归档视图 → archive;true/false
// 都是显式声明,nil = 不声明)。
func photosTimelineVisibilityArchived(f PhotosTimelineFilter) (string, bool) {
	if f.Archived == nil {
		return "", false
	}
	if *f.Archived {
		return "archive", true
	}
	return "timeline", true
}

// PhotosUploadMeta 是一次上传的声明元数据(Naslo 词表:查询参数 +
// X-Photos-Checksum 头;Immich multipart 字段词汇由适配器映射)。
type PhotosUploadMeta struct {
	Filename       string
	FileCreatedAt  string
	FileModifiedAt string
	Duration       string
	IsFavorite     bool
	Checksum       string // SHA-1 hex(40 位),可空
}

// PhotosSearchFilter 是搜索体(§6.8:语义/结构化两类的词表投影;CLIP/
// vector 索引不复制,事实源是 Immich 已有索引)。Cursor 是续页的 opaque
// token(§6.8 翻页词,naslo-6xx.38:首源首查缺席;wire 逐字透传不解读,
// 语义面无续页能力由集成层 typed 拒绝)。
type PhotosSearchFilter struct {
	Term         string
	PersonID     string
	AlbumID      string
	Type         string
	City         string
	Country      string
	TakenAfter   string
	TakenBefore  string
	Favorite     *bool
	WithArchived bool
	Limit        *int
	Cursor       string
}

// PhotosSearchResult 是一次搜索的 wire 应答(naslo-6xx.38)。NextCursor 是
// 后端面的续页信号:非空 = 还有下一页(原样作为下一请求的 cursor 回传),
// 空 = 到底(wire omitempty = 诚实缺席——语义面上游单页,无续页词)。
type PhotosSearchResult struct {
	Assets     []PhotosAssetView
	NextCursor string
}

// PhotosBackend 是集成实现的消费面(装配在 internal/integrations/immich
// 服务面之上闭合;typed 拒绝逐字透传)。方法分组与 immich.md §6.6–
// §6.12/§6.15 一一对应;流式方法(Serve 前缀)在流开始前渲染 typed 错
// 误信封,流开始后的写侧错误由后端面处理(响应已提交)。
type PhotosBackend interface {
	PhotosTimelineBuckets(ctx context.Context, auth PhotosAuth, f PhotosTimelineFilter) ([]PhotosTimelineBucketView, error)
	PhotosTimelineBucket(ctx context.Context, auth PhotosAuth, timeBucket string, f PhotosTimelineFilter) (PhotosTimelineBucketView, error)
	PhotosAsset(ctx context.Context, auth PhotosAuth, assetID string) (PhotosAssetView, error)
	ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID, size string) error
	ServePhotosOriginal(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error
	ServePhotosVideo(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error
	PhotosUpdateAssets(ctx context.Context, auth PhotosAuth, assetIDs []string, u PhotosAssetUpdate) error
	PhotosUpdateAsset(ctx context.Context, auth PhotosAuth, assetID string, u PhotosAssetUpdate) (PhotosAssetView, error)
	PhotosTrashAssets(ctx context.Context, auth PhotosAuth, assetIDs []string) error
	PhotosUploadCheck(ctx context.Context, auth PhotosAuth, req PhotosUploadCheckRequest) (PhotosUploadCheckResult, error)
	PhotosUpload(ctx context.Context, auth PhotosAuth, meta PhotosUploadMeta, contentType string, body io.Reader) (PhotosUploadResult, error)
	PhotosAlbums(ctx context.Context, auth PhotosAuth) ([]PhotosAlbumView, error)
	PhotosCreateAlbum(ctx context.Context, auth PhotosAuth, name, description string) (PhotosAlbumView, error)
	PhotosAlbum(ctx context.Context, auth PhotosAuth, albumID string) (PhotosAlbumView, error)
	PhotosUpdateAlbum(ctx context.Context, auth PhotosAuth, albumID string, name, description *string) (PhotosAlbumView, error)
	PhotosDeleteAlbum(ctx context.Context, auth PhotosAuth, albumID string) error
	PhotosAddAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error)
	PhotosRemoveAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error)
	PhotosAlbumShareUsers(ctx context.Context, auth PhotosAuth, albumID string) ([]PhotosAlbumShareUserView, error)
	PhotosShareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID, role string) (PhotosAlbumView, string, error)
	PhotosUnshareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID string) (PhotosAlbumView, string, error)
	PhotosSearch(ctx context.Context, auth PhotosAuth, f PhotosSearchFilter) (PhotosSearchResult, error)
	PhotosPeople(ctx context.Context, auth PhotosAuth) ([]PhotosPersonView, error)
	PhotosPerson(ctx context.Context, auth PhotosAuth, personID string) (PhotosPersonView, error)
	PhotosMemories(ctx context.Context, auth PhotosAuth) ([]PhotosMemoryView, error)
	PhotosMap(ctx context.Context, auth PhotosAuth) ([]PhotosMapMarkerView, error)
	PhotosLibraries(ctx context.Context, auth PhotosAuth) ([]PhotosLibraryView, error)
	PhotosCreateLibrary(ctx context.Context, auth PhotosAuth, req PhotosLibraryCreate) (PhotosLibraryView, error)
	PhotosUpdateLibrary(ctx context.Context, auth PhotosAuth, libraryID string, req PhotosLibraryUpdate) (PhotosLibraryView, error)
	PhotosDeleteLibrary(ctx context.Context, auth PhotosAuth, libraryID string) error
	PhotosScanLibrary(ctx context.Context, auth PhotosAuth, libraryID string) (PhotosScanState, error)
	PhotosTrashRestore(ctx context.Context, auth PhotosAuth, assetIDs []string) error
	PhotosTrashEmpty(ctx context.Context, auth PhotosAuth) error
}

// PhotosChangePublisher publishes one invalidation hint after a Photos write
// has returned a determinate success. The event carries no asset facts.
type PhotosChangePublisher interface {
	PublishPhotosChanged()
}

// PhotosDeps 是装配注入面(构造期 fail-closed)。
type PhotosDeps struct {
	Backend  PhotosBackend
	Sessions SessionResolver
	// Events is the process-wide SSE bus publisher. Production wiring supplies
	// it; nil leaves the service usable in isolated handler tests.
	Events PhotosChangePublisher
	// Authorize 是相册应用管理写动词的授权门(architecture.md §6.1:
	// 官方应用的管理权与用户内容权分开授权,登录会话本身不够)。只作用于
	// 库管理路由(建库/删库/PATCH 配置/扫描触发)——这些动词在后端面走
	// 服务端密封的管理凭据,必须先有 NAS 侧 app 级管理权;读/浏览/时间线/
	// 相册/上传/回收站是用户内容权,由上游身份与库 ACL 裁决,不经过本门
	// (media.go Authorize 同裁决)。装配接 identity 权利事实(持
	// rights.RightManagePhotos 的主体;当前产品词汇下 = ADMIN 角色主体),
	// typed 拒绝逐字透传。必填:缺席是装配错误,绝不默认放行(fail-open
	// 禁止;缺门的面拒绝存在——media.go/audit/bundle 同裁决)。
	Authorize func(ctx context.Context, uid string) error
	// AuthorizeUse 是相册应用使用权的逐请求授权门(naslo-uw6y;
	// architecture.md §7:应用专用 API 入口逐请求复验「会话、用户状态和
	// 应用授权」——会话与用户状态由 Sessions 复验,本门补应用授权)。
	// 作用于读/浏览/流面与用户内容写面(assets 更新/删除、uploads、
	// albums CRUD、专辑分享、回收站动词,naslo-33us 起收进本门,不再维
	// 持会话门裸行——per-app usage grants 落地日不得留绕过点);库管理
	// 写动词仍归 Authorize。装配接 identity 权利事实(rights.
	// RightUsePhotos 的主体;当前产品词汇下 = 持产品角色的 NAS 用户主
	// 体,协议账户无角色 typed 拒绝),typed 拒绝逐字透传。必填:缺席是
	// 装配错误,绝不默认放行(fail-open 禁止;Authorize 同裁决)。
	AuthorizeUse func(ctx context.Context, uid string) error
	Now          func() time.Time // nil → time.Now
	// Streams 是在途字节流的活动注册表(naslo-hy2a;architecture.md §7
	// 「NAS 会话失效、退出或用户禁用时……关闭对应活动流」):流式路由
	// (thumbnail/original/video)在进入字节拷贝前登记请求的派生 context
	// 取消,会话撤销/主体全撤/会话到期凭它取消匹配的在途流。与 TokenHash
	// 成对:缺席 = 本面未接撤销联动(隔离 handler 测试可如此,行为与逐
	// 请求会话门一致);给了 Streams 不给 TokenHash = 流登记了也拆不到
	// (登记键是持久化哈希,OnRevoke 事件载荷同词),构造期拒绝(fail-open
	// 禁止;media.go Streams 同裁决)。生产装配恒成对注入(wiring 测试钉死)。
	Streams *appstream.Registry
	// TokenHash 把原始会话 cookie 值哈希为持久化形态(auth.TokenHashHex,
	// 组合根注入——api 是公共设施不 import 域,archtest 规则 (e));在途
	// 流凭它在注册表打标,SessionStore.OnRevoke 的哈希分支凭同一词拆流。
	TokenHash func(raw string) string
}

// PhotosService 服务 §6.15 的全部路由。
type PhotosService struct {
	backend      PhotosBackend
	sessions     SessionResolver
	events       PhotosChangePublisher
	authorize    func(ctx context.Context, uid string) error
	authorizeUse func(ctx context.Context, uid string) error
	now          func() time.Time
	// 在途流撤销联动(naslo-hy2a;nil = 面未接,见 PhotosDeps.Streams)。
	streams   *appstream.Registry
	tokenHash func(string) string
	// maxUploadBytes 是上传面读侧预算(naslo-ecpcn ③;零值 = 产品上限
	// MaxPhotosAssetBytes)。单测把同一读取路径的预算收小以触顶——4 GiB
	// 的触顶不可在单测内真实发送。
	maxUploadBytes int64
}

// NewPhotosService 接线 Photos 面。
func NewPhotosService(deps PhotosDeps) (*PhotosService, error) {
	switch {
	case deps.Backend == nil:
		return nil, errs.E(errs.CodeInternal, "api: photos requires a backend")
	case deps.Sessions == nil:
		return nil, errs.E(errs.CodeInternal, "api: photos requires a session resolver")
	case deps.Authorize == nil:
		return nil, errs.E(errs.CodeInternal, "api: photos requires a management authorize gate (fail-closed; a face without the gate refuses to exist)")
	case deps.AuthorizeUse == nil:
		// 使用权门必填(naslo-uw6y:读面的逐请求应用授权复验缺门 = 会话
		// 门默认为授权的 fail-open,拒绝存在)。
		return nil, errs.E(errs.CodeInternal, "api: photos requires a usage authorize gate (fail-closed; a face without the gate refuses to exist)")
	case deps.Streams != nil && deps.TokenHash == nil:
		// 在途流撤销联动的成对门(naslo-hy2a):注册表在场而哈希函数缺席
		// = 流打不了标、撤销拆不到,拒绝装配(fail-closed)。
		return nil, errs.E(errs.CodeInternal,
			"api: photos stream teardown registry requires a session token-hash (fail-closed; untagged streams could not be closed on revocation)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &PhotosService{backend: deps.Backend, sessions: deps.Sessions, events: deps.Events,
		authorize: deps.Authorize, authorizeUse: deps.AuthorizeUse, now: now,
		streams: deps.Streams, tokenHash: deps.TokenHash}, nil
}

// Handler builds the routing。方法+路径模式由 ServeMux 分派(405 免费
// 得到);缩略图/原图/视频是流式路由,单独接。
func (s *PhotosService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "photos").withFallbackFace("")
	// 读/浏览/流面与用户内容写面逐请求复验应用授权(naslo-uw6y 起读面,
	// naslo-33us 起写面同门;g.usage = 会话门 + AuthorizeUse 门,typed 拒
	// 绝逐字透传);库管理写动词归 g.admin。
	mux.Handle("GET /api/photos/timeline/buckets", g.usage(contextAdmin(s.authorizeUse), s.serveTimelineBuckets))
	mux.Handle("GET /api/photos/timeline/bucket", g.usage(contextAdmin(s.authorizeUse), s.serveTimelineBucket))
	mux.Handle("GET /api/photos/assets/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveAsset))
	mux.Handle("GET /api/photos/assets/{id}/thumbnail", g.usage(contextAdmin(s.authorizeUse), s.serveThumbnail))
	mux.Handle("GET /api/photos/assets/{id}/original", g.usage(contextAdmin(s.authorizeUse), s.serveOriginal))
	mux.Handle("GET /api/photos/assets/{id}/video", g.usage(contextAdmin(s.authorizeUse), s.serveVideo))
	mux.Handle("PUT /api/photos/assets", g.usage(contextAdmin(s.authorizeUse), s.serveAssetsUpdate))
	mux.Handle("PUT /api/photos/assets/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveAssetUpdate))
	mux.Handle("DELETE /api/photos/assets", g.usage(contextAdmin(s.authorizeUse), s.serveAssetsTrash))
	mux.Handle("POST /api/photos/uploads/check", g.usage(contextAdmin(s.authorizeUse), s.serveUploadCheck))
	mux.Handle("POST /api/photos/uploads", g.usage(contextAdmin(s.authorizeUse), s.serveUpload))
	mux.Handle("GET /api/photos/albums", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumsList))
	mux.Handle("POST /api/photos/albums", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumsCreate))
	mux.Handle("GET /api/photos/albums/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveAlbum))
	mux.Handle("PATCH /api/photos/albums/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumPatch))
	mux.Handle("DELETE /api/photos/albums/{id}", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumDelete))
	mux.Handle("PUT /api/photos/albums/{id}/assets", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumAssetsAdd))
	mux.Handle("DELETE /api/photos/albums/{id}/assets", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumAssetsRemove))
	mux.Handle("GET /api/photos/albums/{id}/share-users", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumShareUsers))
	mux.Handle("PUT /api/photos/albums/{id}/users", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumShare))
	mux.Handle("DELETE /api/photos/albums/{id}/users/{userId}", g.usage(contextAdmin(s.authorizeUse), s.serveAlbumUnshare))
	mux.Handle("POST /api/photos/search", g.usage(contextAdmin(s.authorizeUse), s.serveSearch))
	mux.Handle("GET /api/photos/people", g.usage(contextAdmin(s.authorizeUse), s.servePeopleList))
	mux.Handle("GET /api/photos/people/{id}", g.usage(contextAdmin(s.authorizeUse), s.servePerson))
	mux.Handle("GET /api/photos/memories", g.usage(contextAdmin(s.authorizeUse), s.serveMemories))
	mux.Handle("GET /api/photos/map", g.usage(contextAdmin(s.authorizeUse), s.serveMap))
	mux.Handle("GET /api/photos/libraries", g.usage(contextAdmin(s.authorizeUse), s.serveLibrariesList))
	mux.Handle("POST /api/photos/libraries", g.admin(contextAdmin(s.authorize), s.serveLibrariesCreate))
	mux.Handle("PATCH /api/photos/libraries/{id}", g.admin(contextAdmin(s.authorize), s.serveLibraryPatch))
	mux.Handle("DELETE /api/photos/libraries/{id}", g.admin(contextAdmin(s.authorize), s.serveLibraryDelete))
	mux.Handle("POST /api/photos/libraries/{id}/scan", g.admin(contextAdmin(s.authorize), s.serveLibraryScan))
	// 回收站动词(naslo-33us 同票收口:票面行区间外的同类个人内容写面,
	// §7 每请求复验应用授权不留豁免)。
	mux.Handle("POST /api/photos/trash/restore", g.usage(contextAdmin(s.authorizeUse), s.serveTrashRestore))
	mux.Handle("POST /api/photos/trash/empty", g.usage(contextAdmin(s.authorizeUse), s.serveTrashEmpty))
	return mux
}

// guard 解析 naslo session(media.go guard 同型的本面副本);成功把
// auth 存进请求上下文。
// publishChanged emits one invalidation hint only after the backend write has
// returned determinate success. Errors, including uncertain outcomes, do not
// publish; clients still treat the event as a hint and re-read authorized state.
func (s *PhotosService) publishChanged() {
	if s.events != nil {
		s.events.PublishPhotosChanged()
	}
}

// managementGate 是相册应用管理写动词的授权门(media.go
// managementGate 同型):只服务库管理路由(建库/删库/PATCH 配置/扫描
// 触发),且在形状门之前调用——授权先于解码裁决;门返回的 typed 拒绝
// 逐字透传。读/浏览/时间线/相册/上传/回收站不经过本门:用户内容权由
// 上游身份与库 ACL 裁决,那是另一条线。
// photosTimelineFilterOf 是时间线视图词的查询面准入(§6.13 词表;bool
// 词严格 true/false,order 词严格 asc|desc;词表外一律 422,不猜词义)。
func photosTimelineFilterOf(r *http.Request) (PhotosTimelineFilter, error) {
	q := r.URL.Query()
	f := PhotosTimelineFilter{
		PersonID: strings.TrimSpace(q.Get("personId")),
		AlbumID:  strings.TrimSpace(q.Get("albumId")),
		Order:    strings.TrimSpace(q.Get("order")),
	}
	strictBool := func(name string) (*bool, error) {
		switch strings.TrimSpace(q.Get(name)) {
		case "":
			return nil, nil
		case "true":
			b := true
			return &b, nil
		case "false":
			b := false
			return &b, nil
		default:
			return nil, errs.E(errs.CodeSchemaInvalid,
				"photos: "+name+" must be true or false", "field", name)
		}
	}
	var err error
	if f.Favorite, err = strictBool("favorite"); err != nil {
		return PhotosTimelineFilter{}, err
	}
	if f.Trashed, err = strictBool("trashed"); err != nil {
		return PhotosTimelineFilter{}, err
	}
	if f.Archived, err = strictBool("archived"); err != nil {
		return PhotosTimelineFilter{}, err
	}
	switch f.Order {
	case "", "asc", "desc":
	default:
		return PhotosTimelineFilter{}, errs.E(errs.CodeSchemaInvalid,
			"photos: order must be asc or desc", "field", "order")
	}
	return f, nil
}

func (s *PhotosService) serveTimelineBuckets(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	f, err := photosTimelineFilterOf(r)
	if err != nil {
		writeError(w, "", err)
		return
	}
	buckets, err := s.backend.PhotosTimelineBuckets(r.Context(), auth, f)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if buckets == nil {
		buckets = []PhotosTimelineBucketView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Buckets []PhotosTimelineBucketView `json:"buckets"`
	}{buckets})
}

func (s *PhotosService) serveTimelineBucket(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	tb := strings.TrimSpace(r.URL.Query().Get("timeBucket"))
	if tb == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: timeBucket is required", "field", "timeBucket"))
		return
	}
	f, err := photosTimelineFilterOf(r)
	if err != nil {
		writeError(w, "", err)
		return
	}
	bucket, err := s.backend.PhotosTimelineBucket(r.Context(), auth, tb, f)
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, bucket)
}

func (s *PhotosService) serveAsset(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "asset", r.PathValue("id")) {
		return
	}
	asset, err := s.backend.PhotosAsset(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, asset)
}

// thumbnailSize 词表(§6.6:thumbnail|preview;缺省 thumbnail)。URL 上的
// c=<thumbhash> 缓存键(naslo-6xx.30)是浏览器面词:本面不读不校验也不向
// 上游转发——上游对 c 的取值不敏感(实机 v3.2.4:带/不带 c 应答逐字节同
// 键),它只参与浏览器缓存键,由流面应答头白名单原样透传的缓存策略配合。
func (s *PhotosService) serveThumbnail(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "asset", r.PathValue("id")) {
		return
	}
	size := r.URL.Query().Get("size")
	switch size {
	case "", "thumbnail", "preview":
	default:
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: size must be thumbnail or preview", "field", "size"))
		return
	}
	if size == "" {
		size = "thumbnail"
	}
	r, done, err := s.trackStream(r, auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	defer done()
	if err := s.backend.ServePhotosThumbnail(w, r, auth, r.PathValue("id"), size); err != nil {
		writeError(w, "", err)
	}
}

func (s *PhotosService) serveOriginal(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "asset", r.PathValue("id")) {
		return
	}
	r, done, err := s.trackStream(r, auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	defer done()
	if err := s.backend.ServePhotosOriginal(w, r, auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
	}
}

func (s *PhotosService) serveVideo(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "asset", r.PathValue("id")) {
		return
	}
	r, done, err := s.trackStream(r, auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	defer done()
	if err := s.backend.ServePhotosVideo(w, r, auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
	}
}

// trackStream 是在途流撤销联动的本面登记缝(naslo-hy2a;appstream.go 的
// trackRequestStream 借面内错误渲染器收口):字节拷贝开始前登记本请求,
// 上游请求与 io.Copy 全程由派生 context 驱动——单会话撤销/主体全撤/
// 会话到期取消匹配登记即断流;流结束(自然完成或被取消)defer 注销。
// 登记失败 = guard 之后的不变式破坏,在写出任何字节前 typed 拒绝。
func (s *PhotosService) trackStream(r *http.Request, auth PhotosAuth) (*http.Request, func(), error) {
	return trackRequestStream(r, s.streams, s.tokenHash, auth.SessionID, auth.PrincipalUID)
}

// assetsUpdateChanged 报告批量写体是否至少声明了一个变更词(批量面只收
// 收藏/归档——描述是单资产动词,§6.13 词面)。
func assetsUpdateChanged(u PhotosAssetUpdate) bool {
	return u.IsFavorite != nil || u.Archived != nil
}

// serveAssetsUpdate 是批量资产写路由(§6.13:收藏/归档;上游 PUT /assets
// 的 204 面照实呈现——批量写不回资产体,状态由读回/过滤词观察)。
func (s *PhotosService) serveAssetsUpdate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		IDs        []string `json:"ids"`
		IsFavorite *bool    `json:"isFavorite,omitempty"`
		Archived   *bool    `json:"archived,omitempty"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset id is required", "field", "ids"))
		return
	}
	u := PhotosAssetUpdate{IsFavorite: body.IsFavorite, Archived: body.Archived}
	if !assetsUpdateChanged(u) {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: update changes nothing", "field", "isFavorite"))
		return
	}
	if err := s.backend.PhotosUpdateAssets(r.Context(), auth, body.IDs, u); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

// serveAssetUpdate 是单资产写路由(§6.13:收藏/归档/描述;上游 200 应答
// 更新后完整资产——照实返回,客户端直接 patch 本地状态)。
func (s *PhotosService) serveAssetUpdate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "asset", r.PathValue("id")) {
		return
	}
	var body PhotosAssetUpdate
	if !photosDecode(w, r, &body) {
		return
	}
	if !assetsUpdateChanged(body) && body.Description == nil {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: update changes nothing", "field", "isFavorite"))
		return
	}
	asset, err := s.backend.PhotosUpdateAsset(r.Context(), auth, r.PathValue("id"), body)
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusOK, asset)
}

// serveAssetsTrash 是删除入回收站路由(§6.10/§6.13:上游 DELETE /assets
// force=false 的产品词面;永久清除是 trash/empty 的动词,不在本面)。
func (s *PhotosService) serveAssetsTrash(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		IDs []string `json:"ids"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset id is required", "field", "ids"))
		return
	}
	if err := s.backend.PhotosTrashAssets(r.Context(), auth, body.IDs); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

// photosIDShape 是 §7「asset ID 和固定资源类型」(naslo-x547)在 api 面
// 的词形门:immich 资产/相册/人物/库 id 由钉死版本(v3.2.4 契约;契约夹
// 具 integrations/immich/albums_test.go 同款字面)铸为小写 UUID v4(8-4-
// 4-4-12 小写十六进制,版本位 4、变体位 89ab)。Go 1.22 mux 的 {id} 按
// 转义路径逐段匹配、PathValue 返回解码值,%2F 编码斜杠可令 id 携带 / 与
// .. 进入上游路径拼接链(assets 流面直拼、albums/libraries 裸拼)。本门
// 只裁决词形:合格逐字放行(不改写、不规范化),不合格 typed 422。
func photosIDShape(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := id[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		case 14: // UUID 版本位
			if c != '4' {
				return false
			}
		case 19: // UUID 变体位(RFC 4122)
			if c != '8' && c != '9' && c != 'a' && c != 'b' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}

// photosRequireID 是路径 id 词形门的统一写出口:kind 是产品词(asset|
// album|person|library),不合格写 typed 422 信封并返回 false。
func photosRequireID(w http.ResponseWriter, kind, id string) bool {
	if photosIDShape(id) {
		return true
	}
	writeError(w, "", errs.E(errs.CodeSchemaInvalid,
		"photos: "+kind+" id must be an immich uuid v4", "field", "id"))
	return false
}

// checksumShape 是 §6.7 的 SHA-1 hex 文法(客户端算好送来;形状在本面
// 准入,语义在上游)。
func checksumShape(v string) bool {
	if len(v) != 40 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (s *PhotosService) serveUploadCheck(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body PhotosUploadCheckRequest
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.Assets) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset is required", "field", "assets"))
		return
	}
	for i, a := range body.Assets {
		switch {
		case strings.TrimSpace(a.ID) == "":
			writeError(w, "", errs.E(errs.CodeSchemaInvalid,
				"photos: asset id is required", "field", "assets", "index", strconv.Itoa(i)))
			return
		case !checksumShape(a.Checksum):
			writeError(w, "", errs.E(errs.CodeSchemaInvalid,
				"photos: checksum must be a SHA-1 hex digest", "field", "assets", "index", strconv.Itoa(i)))
			return
		}
	}
	result, err := s.backend.PhotosUploadCheck(r.Context(), auth, body)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if result.Results == nil {
		result.Results = []PhotosUploadCheckEntry{}
	}
	writeJSON(w, http.StatusOK, result)
}

// MaxPhotosAssetBytes 是 photos 上传面的传输层字节上限(naslo-utgzi ②):
// 本面不缓冲整文件(§11.4,字节直通上游),大小语义的权威在上游
// (Immich 的超限 413 折算 typed PAYLOAD_TOO_LARGE,photos_error.go);
// 传输层只加一个宽松天花板(4 GiB,远高于任何相机产物),把无界流式
// 滥用的面上限钉在本地——合法上传永不触及。
const MaxPhotosAssetBytes = 4 << 30

// uploadBudgetReader 把上传体的读侧触顶变成 API 层的确定性事实
// (naslo-ecpcn ③):*http.MaxBytesError 置 tooLarge,后端面耗尽读取后本
// 面据此本地答 413,而不是依赖集成层把写侧读错折成 DEPENDENCY_BLOCKED。
// 字节不被缓冲——只做透传与触顶判定(§11.4)。
type uploadBudgetReader struct {
	r        io.Reader
	tooLarge bool
}

func (b *uploadBudgetReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			b.tooLarge = true
		}
	}
	return n, err
}

// serveUpload 是上传路由(§6.7):本面不解析 multipart、不缓冲整文件
// (§11.4),元数据取 Naslo 词表的查询参数 + X-Photos-Checksum 头,字
// 节流直交后端面。
func (s *PhotosService) serveUpload(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	limit := s.maxUploadBytes
	if limit <= 0 {
		limit = MaxPhotosAssetBytes
	}
	// naslo-ecpcn ③:触顶判定落在本面读侧(与 tus 桥同款纪律)。此前
	// MaxBytesReader 直通后端面,触顶读错发生在集成层的 multipart 写侧
	// goroutine,被折成「upload is unreachable」→ 409 DEPENDENCY_BLOCKED;
	// net/http 只置 closeAfterReply,不会自动写 413。现在字节经一个记录
	// 触顶的读取器直交后端面(不缓冲),后端的 err 若源自触顶即本地答
	// typed 413。
	budget := &uploadBudgetReader{r: http.MaxBytesReader(w, r.Body, limit)}
	q := r.URL.Query()
	meta := PhotosUploadMeta{
		Filename:       q.Get("filename"),
		FileCreatedAt:  q.Get("fileCreatedAt"),
		FileModifiedAt: q.Get("fileModifiedAt"),
		Duration:       q.Get("duration"),
		IsFavorite:     q.Get("isFavorite") == "true",
		Checksum:       r.Header.Get("X-Photos-Checksum"),
	}
	switch {
	case strings.TrimSpace(meta.Filename) == "":
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: filename is required", "field", "filename"))
		return
	case meta.Checksum != "" && !checksumShape(meta.Checksum):
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: checksum must be a SHA-1 hex digest", "field", "checksum"))
		return
	}
	res, err := s.backend.PhotosUpload(r.Context(), auth, meta, r.Header.Get("Content-Type"), budget)
	if err != nil {
		// 读侧触顶的本地答案优先于集成层的折叠(上游可能已看到半截体
		// 而拒答;触顶是本次请求的确定性事实)。
		if budget.tooLarge {
			writeError(w, "", errs.E(errs.CodePayloadTooLarge,
				"photos: upload body exceeds the transport ceiling"))
			return
		}
		writeError(w, "", err)
		return
	}
	// 上游去重判定词折算应答码(naslo-6xx.20:201 = created,200 =
	// duplicate——重复上传必须可被客户端感知,不再恒 201 假装成功);
	// 词表外状态是依赖的契约漂移,typed 如实上抛。
	switch res.Status {
	case "created":
		s.publishChanged()
		writeJSON(w, http.StatusCreated, res)
	case "duplicate":
		writeJSON(w, http.StatusOK, res)
	default:
		writeError(w, "", errs.E(errs.CodeDependencyBlocked,
			"photos: upstream upload answered without the pinned status word (created|duplicate)"))
	}
}

func (s *PhotosService) serveAlbumsList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	albums, err := s.backend.PhotosAlbums(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if albums == nil {
		albums = []PhotosAlbumView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Albums []PhotosAlbumView `json:"albums"`
	}{albums})
}

func (s *PhotosService) serveAlbumsCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: album name is required", "field", "name"))
		return
	}
	album, err := s.backend.PhotosCreateAlbum(r.Context(), auth, body.Name, body.Description)
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusCreated, album)
}

func (s *PhotosService) serveAlbum(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	album, err := s.backend.PhotosAlbum(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, album)
}

func (s *PhotosService) serveAlbumPatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if body.Name == nil && body.Description == nil {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: patch changes nothing", "field", "name"))
		return
	}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	album, err := s.backend.PhotosUpdateAlbum(r.Context(), auth, r.PathValue("id"), body.Name, body.Description)
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusOK, album)
}

func (s *PhotosService) serveAlbumDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	if err := s.backend.PhotosDeleteAlbum(r.Context(), auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

func (s *PhotosService) serveAlbumAssetsAdd(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		AssetIDs []string `json:"assetIds"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.AssetIDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset id is required", "field", "assetIds"))
		return
	}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	album, results, err := s.backend.PhotosAddAlbumAssets(r.Context(), auth, r.PathValue("id"), body.AssetIDs)
	if err != nil {
		writeError(w, "", err)
		return
	}
	changed := false
	for _, result := range results {
		changed = changed || result.Status == "success"
	}
	if changed {
		s.publishChanged()
	}
	writeJSON(w, http.StatusOK, struct {
		Album   PhotosAlbumView              `json:"album"`
		Results []PhotosAlbumAssetResultView `json:"results"`
	}{album, results})
}

func (s *PhotosService) serveAlbumAssetsRemove(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		AssetIDs []string `json:"assetIds"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.AssetIDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset id is required", "field", "assetIds"))
		return
	}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	album, results, err := s.backend.PhotosRemoveAlbumAssets(r.Context(), auth, r.PathValue("id"), body.AssetIDs)
	if err != nil {
		writeError(w, "", err)
		return
	}
	changed := false
	for _, result := range results {
		changed = changed || result.Status == "success"
	}
	if changed {
		s.publishChanged()
	}
	writeJSON(w, http.StatusOK, struct {
		Album   PhotosAlbumView              `json:"album"`
		Results []PhotosAlbumAssetResultView `json:"results"`
	}{album, results})
}

func (s *PhotosService) serveAlbumShareUsers(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	users, err := s.backend.PhotosAlbumShareUsers(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	if users == nil {
		users = []PhotosAlbumShareUserView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Users []PhotosAlbumShareUserView `json:"users"`
	}{users})
}

func (s *PhotosService) serveAlbumShare(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		UserID string `json:"userId"`
		Role   string `json:"role"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.UserID) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: Naslo user id is required", "field", "userId"))
		return
	}
	if body.Role != "editor" && body.Role != "viewer" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: album sharing role must be editor or viewer", "field", "role"))
		return
	}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	album, status, err := s.backend.PhotosShareAlbum(r.Context(), auth, r.PathValue("id"), body.UserID, body.Role)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if status == "success" {
		s.publishChanged()
	}
	writeJSON(w, http.StatusOK, struct {
		Album  PhotosAlbumView `json:"album"`
		Status string          `json:"status"`
	}{album, status})
}

func (s *PhotosService) serveAlbumUnshare(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "album", r.PathValue("id")) {
		return
	}
	userID := r.PathValue("userId")
	if strings.TrimSpace(userID) == "" {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: Naslo user id is required", "field", "userId"))
		return
	}
	album, status, err := s.backend.PhotosUnshareAlbum(r.Context(), auth, r.PathValue("id"), userID)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if status == "success" {
		s.publishChanged()
	}
	writeJSON(w, http.StatusOK, struct {
		Album  PhotosAlbumView `json:"album"`
		Status string          `json:"status"`
	}{album, status})
}

func (s *PhotosService) serveSearch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		Term         string `json:"term"`
		PersonID     string `json:"personId"`
		AlbumID      string `json:"albumId"`
		Type         string `json:"type"`
		City         string `json:"city"`
		Country      string `json:"country"`
		TakenAfter   string `json:"takenAfter"`
		TakenBefore  string `json:"takenBefore"`
		Favorite     *bool  `json:"favorite,omitempty"`
		WithArchived bool   `json:"withArchived"`
		Limit        *int   `json:"limit,omitempty"`
		Cursor       string `json:"cursor,omitempty"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	switch {
	case strings.TrimSpace(body.Term) == "" && body.PersonID == "" && body.AlbumID == "" &&
		body.Type == "" && body.City == "" && body.Country == "" &&
		body.TakenAfter == "" && body.TakenBefore == "" && body.Favorite == nil:
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: search needs at least one criterion", "field", "term"))
		return
	case body.Limit != nil && *body.Limit < 1:
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: limit must be a positive integer", "field", "limit"))
		return
	}
	f := PhotosSearchFilter{
		Term: body.Term, PersonID: body.PersonID, AlbumID: body.AlbumID, Type: body.Type,
		City: body.City, Country: body.Country, TakenAfter: body.TakenAfter,
		TakenBefore: body.TakenBefore, Favorite: body.Favorite,
		WithArchived: body.WithArchived, Limit: body.Limit, Cursor: body.Cursor,
	}
	result, err := s.backend.PhotosSearch(r.Context(), auth, f)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if result.Assets == nil {
		result.Assets = []PhotosAssetView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Assets     []PhotosAssetView `json:"assets"`
		NextCursor string            `json:"nextCursor,omitempty"`
	}{result.Assets, result.NextCursor})
}

func (s *PhotosService) servePeopleList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	people, err := s.backend.PhotosPeople(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if people == nil {
		people = []PhotosPersonView{}
	}
	writeJSON(w, http.StatusOK, struct {
		People []PhotosPersonView `json:"people"`
	}{people})
}

func (s *PhotosService) servePerson(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "person", r.PathValue("id")) {
		return
	}
	person, err := s.backend.PhotosPerson(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	writeJSON(w, http.StatusOK, person)
}

func (s *PhotosService) serveMemories(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	memories, err := s.backend.PhotosMemories(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if memories == nil {
		memories = []PhotosMemoryView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Memories []PhotosMemoryView `json:"memories"`
	}{memories})
}

func (s *PhotosService) serveMap(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	markers, err := s.backend.PhotosMap(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if markers == nil {
		markers = []PhotosMapMarkerView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Markers []PhotosMapMarkerView `json:"markers"`
	}{markers})
}

// serveLibrariesList 是 External Library 的读面(§6.12)。路由挂使用权
// 门,但库行携带的是管理事实(OwnerID/ImportPaths/资产计数)——非管理
// 主体只能看到自己 owner 的库(naslo-ecpcn ②;media 面 naslo-qom4
// 「授权先决定可见集合」同裁决)。管理判定复用管理写动词的同一
// Authorize 事实;判定失败按非管理收口(fail-closed)。
func (s *PhotosService) serveLibrariesList(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	libs, err := s.backend.PhotosLibraries(r.Context(), auth)
	if err != nil {
		writeError(w, "", err)
		return
	}
	if s.authorize(r.Context(), principal.UID) != nil {
		own := make([]PhotosLibraryView, 0, len(libs))
		for _, lib := range libs {
			if lib.OwnerID == principal.UID {
				own = append(own, lib)
			}
		}
		libs = own
	}
	if libs == nil {
		libs = []PhotosLibraryView{}
	}
	writeJSON(w, http.StatusOK, struct {
		Libraries []PhotosLibraryView `json:"libraries"`
	}{libs})
}

func (s *PhotosService) serveLibrariesCreate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body PhotosLibraryCreate
	if !photosDecode(w, r, &body) {
		return
	}
	switch {
	case strings.TrimSpace(body.Name) == "":
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: library name is required", "field", "name"))
		return
	case strings.TrimSpace(body.FolderID) == "":
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: library source must be a shared folder id (挂载路径由策展面派生,不接受任意路径)", "field", "folderId"))
		return
	}
	lv, err := s.backend.PhotosCreateLibrary(r.Context(), auth, body)
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusCreated, lv)
}

func (s *PhotosService) serveLibraryPatch(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "library", r.PathValue("id")) {
		return
	}
	var body PhotosLibraryUpdate
	if !photosDecode(w, r, &body) {
		return
	}
	if body.Name == nil && body.ExclusionPatterns == nil {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: patch changes nothing", "field", "name"))
		return
	}
	lv, err := s.backend.PhotosUpdateLibrary(r.Context(), auth, r.PathValue("id"), body)
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusOK, lv)
}

func (s *PhotosService) serveLibraryDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "library", r.PathValue("id")) {
		return
	}
	if err := s.backend.PhotosDeleteLibrary(r.Context(), auth, r.PathValue("id")); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

func (s *PhotosService) serveLibraryScan(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if !photosRequireID(w, "library", r.PathValue("id")) {
		return
	}
	st, err := s.backend.PhotosScanLibrary(r.Context(), auth, r.PathValue("id"))
	if err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	writeJSON(w, http.StatusOK, st)
}

func (s *PhotosService) serveTrashRestore(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	var body struct {
		AssetIDs []string `json:"assetIds"`
	}
	if !photosDecode(w, r, &body) {
		return
	}
	if len(body.AssetIDs) == 0 {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: at least one asset id is required", "field", "assetIds"))
		return
	}
	if err := s.backend.PhotosTrashRestore(r.Context(), auth, body.AssetIDs); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

func (s *PhotosService) serveTrashEmpty(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	auth := PhotosAuth{SessionID: sessionToken(r), PrincipalUID: principal.UID}
	if err := s.backend.PhotosTrashEmpty(r.Context(), auth); err != nil {
		writeError(w, "", err)
		return
	}
	s.publishChanged()
	w.WriteHeader(http.StatusNoContent)
}

// photosDecode 是本面私有的严格解码(64 KiB 通用 body 预算,未知字段/
// 重复键 = 422;media.go 同档,面内私有副本纪律)。上传路由不走这里
// (multipart 直交后端面)。
func photosDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, "", errs.E(errs.CodePayloadTooLarge, "photos: request body exceeds the budget"))
		return false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return true // 空体 = 全缺省(PATCH/扫描面允许)
	}
	if err := jsonx.DecodeStrict(raw, v); err != nil {
		writeError(w, "", errs.E(errs.CodeSchemaInvalid, "photos: request body is not the pinned schema"))
		return false
	}
	return true
}
