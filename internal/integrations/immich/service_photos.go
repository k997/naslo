// service_photos.go — Photos 产品面的 session 化包装(§6.6–§6.12;api
// 层的 PhotosBackend 消费者小接口由 cmd 装配适配器在本面之上投影闭合,
// media.go 同款)。方法分组与 §6.15 路由表一一对应:
//
//	PhotosTimelineBuckets / PhotosTimelineBucket      §6.6 时间线
//	PhotosAsset / ServePhotos{Thumbnail,Original,Video} §6.6 资源
//	PhotosUploadCheck / PhotosUpload                  §6.7 上传
//	PhotosSearch                                      §6.8 搜索
//	PhotosAlbums / Create / Get / Update / Delete     §6.9 相册
//	PhotosPeople / PhotosPerson / PhotosMemories /
//	PhotosMap / PhotosTrashRestore / PhotosTrashEmpty §6.10
//	PhotosUpdateAssets / PhotosUpdateAsset /
//	PhotosTrashAssets                                 §6.13 资产写动词
//	PhotosLibraries / Create / Update / Delete / Scan §6.12(管理面)
//
// 凭据分层(§2.2/§6.5 逐字):照片/相册/搜索/上传等全部用普通用户
// session,而不是管理 API key;libraries 的建库/改库/删库/扫描是控制
// 面(管理 key)。建库 owner 不再是客户端入参:恒取当前会话映射用户
// (§6.9 稳定映射,server 端解析;naslo-6xx.33),禁止跨主体建库——
// §6.12 admin 代建场景需要显式选 owner 时另开管理面路由,不预建。上游 401/403 绝不换管理凭据重试(§8),也绝不透传成
// 客户端 401/403——失效的是本方密封落库的后端凭据,按 photos_error.go
// 折算 DEPENDENCY_BLOCKED + backend_auth_invalid。
//
// 九态词收口(README §9 表 227-237):全部上游调用错误经
// photosUpstreamError / photosLibraryFaceError(后者仅 albums/libraries
// 面)分类,不在方法内散落造词。
package immich

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	immich "naslo/integrations/immich"
	"naslo/internal/errs"
)

// PhotosTimelineBucketView 是一个时间线桶的产品投影(§6.6)。
type PhotosTimelineBucketView struct {
	TimeBucket string
	Count      int64
}

// PhotosAssetView 是一个资产详情的产品投影(§6.11:事实源仍是 Immich;
// OCR 独立端点随详情取回,空 = 上游未产出)。Thumbhash 是上游缩略图版本
// 词(naslo-6xx.30:前端以 c=<thumbhash> 作缩略 URL 缓存键;详情/搜索面
// 携带,空 = 上游 null/缺席的诚实词形——时间线桶/记忆的 ref 面
// (immich.AssetRef)同款携带该词,naslo-p72a:桶面列式解码 + 装配投影
// 已补)。
type PhotosAssetView struct {
	ID               string
	Type             string
	OriginalFileName string
	FileCreatedAt    string
	FileModifiedAt   string
	DurationSeconds  int64
	IsFavorite       bool
	IsArchived       bool
	IsTrashed        bool
	Thumbhash        string
	City             string
	Country          string
	Description      string
	TakenAt          string
	OCR              string
	People           []immich.AssetPersonRef
}

// PhotosAlbumView 是一个相册的产品投影(§6.9)。
type PhotosAlbumView struct {
	ID               string
	Name             string
	Description      string
	AssetCount       int64
	OwnerID          string // Naslo principal UID, never an Immich UUID
	OwnerName        string // filled by cmd adapter from the Naslo identity store
	Shared           bool
	CanManageSharing bool
	Members          []PhotosAlbumMember
}

// PhotosAlbumMember is an upstream album member mapped to a Naslo principal.
type PhotosAlbumMember struct {
	PrincipalUID string
	Role         string
}

// PhotosAlbumAssetResult is one per-asset result; duplicate is preserved.
type PhotosAlbumAssetResult struct {
	AssetID string
	Status  string
	Reason  string
}

// PhotosAlbumShareResult is one per-user share result.
type PhotosAlbumShareResult struct {
	PrincipalUID string
	Role         string
	Status       string
}

// PhotosAlbumShareUser is an eligible Naslo user for a managed share.
type PhotosAlbumShareUser struct {
	PrincipalUID string
	Name         string
}

// PhotosPersonView 是一个人物的产品投影(§6.10;上游无资产计数词,计数
// 缺席是诚实事实——不造数)。
type PhotosPersonView struct {
	ID   string
	Name string
}

// PhotosMemoryView 是一条回忆的产品投影(§6.10;上游无 title 词,标题缺
// 席是诚实事实;year 是 OnThisDay 词)。
type PhotosMemoryView struct {
	ID    string
	Year  int64
	Asset []immich.AssetRef
}

// PhotosMapMarkerView 是一个地图标记的产品投影(§6.10;上游 lat/lon 词)。
type PhotosMapMarkerView struct {
	AssetID string
	Lat     float64
	Lng     float64
	City    string
}

// PhotosLibraryView 是一个 External Library 的产品投影(§6.12)。
type PhotosLibraryView struct {
	ID                string
	Name              string
	OwnerID           string // Naslo principal UID, never an Immich UUID(同相册边界词)
	ImportPaths       []string
	ExclusionPatterns []string
	AssetCount        int64
}

// PhotosScanState 是扫描受理回执(§6.12:204 = 已入队;v3.2.4 无每图库
// running/idle 进度词,因此这里仅返回 accepted)。
type PhotosScanState struct {
	Status string
}

// projectAsset 是 AssetRecord(+OCR)→ 产品投影的逐字段映射(零逻辑;
// OCR 多行以换行连接——api wire 词是一个 string,行边界是上游词)。
func projectAsset(rec immich.AssetRecord, ocr []immich.AssetOCRLine) PhotosAssetView {
	texts := make([]string, 0, len(ocr))
	for _, line := range ocr {
		if strings.TrimSpace(line.Text) != "" {
			texts = append(texts, line.Text)
		}
	}
	return PhotosAssetView{
		ID: rec.ID, Type: rec.Type, OriginalFileName: rec.OriginalFileName,
		FileCreatedAt: rec.FileCreatedAt, FileModifiedAt: rec.FileModifiedAt,
		DurationSeconds: rec.DurationSeconds,
		IsFavorite:      rec.IsFavorite, IsArchived: rec.IsArchived, IsTrashed: rec.IsTrashed,
		Thumbhash: rec.Thumbhash,
		City:      rec.City, Country: rec.Country, Description: rec.Description, TakenAt: rec.TakenAt,
		OCR:    strings.Join(texts, "\n"),
		People: rec.People,
	}
}

// PhotosTimelineBuckets 列出时间线桶(§6.6;filters 至多一个,多个是面
// 内 schema 拒绝——可变参只是既有调用面的兼容缝,不是多过滤叠加)。
func (s *Service) PhotosTimelineBuckets(ctx context.Context, auth SessionAuth, filters ...immich.TimelineFilter) ([]PhotosTimelineBucketView, error) {
	f, err := photosTimelineFilter(filters)
	if err != nil {
		return nil, err
	}
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	buckets, err := immich.TimelineBuckets(ctx, sc.client, sc.baseURL, sc.token, f)
	if err != nil {
		return nil, photosUpstreamError(err)
	}
	out := make([]PhotosTimelineBucketView, len(buckets))
	for i, b := range buckets {
		out[i] = PhotosTimelineBucketView{TimeBucket: b.TimeBucket, Count: b.Count}
	}
	return out, nil
}

// photosTimelineFilter 收口可变参过滤词(零个 = 不过滤;多于一个 =
// SCHEMA_INVALID,不猜叠加语义)。
func photosTimelineFilter(filters []immich.TimelineFilter) (immich.TimelineFilter, error) {
	switch len(filters) {
	case 0:
		return immich.TimelineFilter{}, nil
	case 1:
		return filters[0], nil
	default:
		return immich.TimelineFilter{}, errs.E(errs.CodeSchemaInvalid,
			"photos: at most one timeline filter may be declared")
	}
}

// PhotosTimelineBucket 读回一个桶内的资产引用(§6.6;Count = 桶内资产数,
// 以读回为准;filters 收口同 buckets)。
func (s *Service) PhotosTimelineBucket(ctx context.Context, auth SessionAuth, timeBucket string, filters ...immich.TimelineFilter) (PhotosTimelineBucketView, []immich.AssetRef, error) {
	f, err := photosTimelineFilter(filters)
	if err != nil {
		return PhotosTimelineBucketView{}, nil, err
	}
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosTimelineBucketView{}, nil, err
	}
	refs, err := immich.TimelineBucketAssets(ctx, sc.client, sc.baseURL, sc.token, timeBucket, f)
	if err != nil {
		return PhotosTimelineBucketView{}, nil, photosUpstreamError(err)
	}
	return PhotosTimelineBucketView{TimeBucket: timeBucket, Count: int64(len(refs))}, refs, nil
}

// PhotosAsset 读回一个资产的详情投影(§6.6/§6.11;详情 + OCR 两钉定端点)。
func (s *Service) PhotosAsset(ctx context.Context, auth SessionAuth, assetID string) (PhotosAssetView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAssetView{}, err
	}
	rec, err := immich.GetAsset(ctx, sc.client, sc.baseURL, sc.token, assetID)
	if err != nil {
		return PhotosAssetView{}, photosUpstreamError(err)
	}
	ocr, err := immich.AssetOCR(ctx, sc.client, sc.baseURL, sc.token, assetID)
	if err != nil {
		return PhotosAssetView{}, photosUpstreamError(err)
	}
	return projectAsset(rec, ocr), nil
}

// serveAssetFile 是三条资源路由的公共流面(§6.6;Range/206 由
// StreamAssetFile 直穿,§11.4 不整文件缓冲)。
func (s *Service) serveAssetFile(ctx context.Context, auth SessionAuth, w http.ResponseWriter, r *http.Request,
	assetID, suffix string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	// assetID 逐字 PathEscape(naslo-9bbv):集成层不再依赖上层 api 的
	// photosIDShape 词形门——本层被其他调用方复用时,/ 与 .. 注入面在
	// 这里关闭(集成层其余路径同姿势,integrations/immich/assets.go)。
	if err := immich.StreamAssetFile(ctx, streamClient(sc.client), sc.baseURL, sc.token,
		"/api/assets/"+url.PathEscape(assetID)+suffix, r.Header, w); err != nil {
		// 流未开始前的上游失败照常分类(含上游 401 → backend_auth_invalid,
		// 不透传成客户端 401);流已开始的 io 失败由 net/http 关断连接。
		return photosUpstreamError(err)
	}
	return nil
}

// ServePhotosThumbnail 流式缩略图(§6.6)。size 词表门在本层重复(naslo-
// kpsd0,assetID 的 PathEscape 同款姿势):上层 api 的词表准入不再是被
// 复用时的唯一防线,词表外的 size(携带 query 元字符的注入形)在本层
// typed 拒绝,不拼进上游 query。
func (s *Service) ServePhotosThumbnail(ctx context.Context, auth SessionAuth,
	w http.ResponseWriter, r *http.Request, assetID, size string) error {
	if size != "thumbnail" && size != "preview" {
		return errs.E(errs.CodeSchemaInvalid,
			"immich thumbnail size is outside the integration-layer vocabulary (thumbnail|preview)",
			"size", size)
	}
	return s.serveAssetFile(ctx, auth, w, r, assetID, "/thumbnail?size="+size)
}

// ServePhotosOriginal 流式原图(§6.6;Range/206 支持)。
func (s *Service) ServePhotosOriginal(ctx context.Context, auth SessionAuth,
	w http.ResponseWriter, r *http.Request, assetID string) error {
	return s.serveAssetFile(ctx, auth, w, r, assetID, "/original")
}

// ServePhotosVideo 流式视频(§6.6;上游 video/playback 面)。
func (s *Service) ServePhotosVideo(ctx context.Context, auth SessionAuth,
	w http.ResponseWriter, r *http.Request, assetID string) error {
	return s.serveAssetFile(ctx, auth, w, r, assetID, "/video/playback")
}

// PhotosUploadCheck 转发批量去重检查(§6.7;Duplicate 词义映射在调用方)。
func (s *Service) PhotosUploadCheck(ctx context.Context, auth SessionAuth,
	items []immich.UploadCheckItem) ([]immich.UploadCheckResult, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	results, err := immich.BulkUploadCheck(ctx, sc.client, sc.baseURL, sc.token, items)
	if err != nil {
		return nil, photosUpstreamError(err)
	}
	return results, nil
}

// PhotosUpload 流式上传一个 asset(§6.7/§11.4:multipart 流式直穿;应答
// 携带上游去重判定词 status(created|duplicate),如实透传给装配层折算——
// naslo-6xx.20:丢弃 status 会把重复上传呈现成"成功")。
func (s *Service) PhotosUpload(ctx context.Context, auth SessionAuth, meta immich.UploadMeta,
	checksum, contentType string, body io.Reader) (immich.UploadedAsset, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return immich.UploadedAsset{}, err
	}
	up, err := immich.UploadAssetStream(ctx, streamClient(sc.client), sc.baseURL, sc.token, meta, checksum, contentType, body)
	if err != nil {
		return immich.UploadedAsset{}, photosUpstreamError(err)
	}
	return up, nil
}

// PhotosSearchResult 是一次搜索的产品应答(naslo-6xx.38)。NextCursor 是
// 上游 assets.nextCursor 的逐字词形:非空 = 还有下一页(原样作为下一请求
// 的 cursor 词回传),空 = 到底(上游 null/缺席;语义面恒空——上游 smart
// filter 面单页,无续页词,如实缺席)。
type PhotosSearchResult struct {
	Assets     []PhotosAssetView
	NextCursor string
}

// PhotosSearch 执行一次搜索(§6.8;词表见 search.go;翻页词 cursor 只在
// 结构化面存在,透传由集成层钉测钉定)。
func (s *Service) PhotosSearch(ctx context.Context, auth SessionAuth, in immich.SearchInput) (PhotosSearchResult, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosSearchResult{}, err
	}
	hits, err := immich.SearchAssets(ctx, sc.client, sc.baseURL, sc.token, in)
	if err != nil {
		return PhotosSearchResult{}, photosUpstreamError(err)
	}
	out := make([]PhotosAssetView, len(hits.Items))
	for i, h := range hits.Items {
		out[i] = projectAsset(h, nil)
	}
	return PhotosSearchResult{Assets: out, NextCursor: hits.NextCursor}, nil
}

func (s *Service) photoAlbumMappings(ctx context.Context, sc sessionContext) ([]UserMapping, error) {
	mappings, err := s.store.ListUserMappings(ctx, sc.instance.AppInstanceUID)
	if err != nil {
		return nil, err
	}
	if mappings == nil {
		return nil, errs.E(errs.CodeInternal, "immich: user mapping list returned nil")
	}
	return mappings, nil
}

func projectPhotosAlbum(a immich.AlbumRecord, mappings []UserMapping, currentBackendUserID string) (PhotosAlbumView, error) {
	byBackendID := make(map[string]UserMapping, len(mappings))
	for _, mapping := range mappings {
		if mapping.BackendUserID == "" || mapping.PrincipalUID == "" {
			return PhotosAlbumView{}, errs.E(errs.CodeInternal, "immich: incomplete stable user mapping")
		}
		byBackendID[mapping.BackendUserID] = mapping
	}
	out := PhotosAlbumView{
		ID: a.ID, Name: a.Name, Description: a.Description, AssetCount: a.AssetCount,
		Shared: a.Shared, Members: make([]PhotosAlbumMember, 0, len(a.AlbumUsers)),
	}
	ownerFound := false
	unmapped := 0
	for _, member := range a.AlbumUsers {
		if member.ID == "" || (member.Role != "editor" && member.Role != "owner" && member.Role != "viewer") {
			return PhotosAlbumView{}, errs.E(errs.CodeDependencyBlocked, "immich album answered with a member outside the pinned contract shape")
		}
		if _, ok := byBackendID[member.ID]; !ok {
			unmapped++
		}
	}
	if unmapped > 0 {
		return PhotosAlbumView{}, errs.E(errs.CodeNotFound,
			"album is hidden because it contains members without stable Naslo user mappings",
			photosErrorKey, photosMappingMissing,
			"reason", "album_unmapped_members", "unmappedMemberCount", strconv.Itoa(unmapped))
	}
	for _, member := range a.AlbumUsers {
		mapping := byBackendID[member.ID]
		out.Members = append(out.Members, PhotosAlbumMember{PrincipalUID: mapping.PrincipalUID, Role: member.Role})
		if member.Role == "owner" {
			if ownerFound {
				return PhotosAlbumView{}, errs.E(errs.CodeDependencyBlocked, "immich album answered with more than one owner")
			}
			ownerFound = true
			out.OwnerID = mapping.PrincipalUID
		}
		if member.ID == currentBackendUserID && member.Role == "owner" {
			out.CanManageSharing = true
		}
	}
	if !ownerFound {
		return PhotosAlbumView{}, errs.E(errs.CodeDependencyBlocked, "immich album answered without its required owner member")
	}
	return out, nil
}

func (s *Service) readPhotosAlbum(ctx context.Context, sc sessionContext, albumID string) (PhotosAlbumView, error) {
	record, err := immich.Album(ctx, sc.client, sc.baseURL, sc.token, albumID)
	if err != nil {
		return PhotosAlbumView{}, photosLibraryFaceError(err)
	}
	mappings, err := s.photoAlbumMappings(ctx, sc)
	if err != nil {
		return PhotosAlbumView{}, err
	}
	view, err := projectPhotosAlbum(record, mappings, sc.mapping.BackendUserID)
	if err != nil {
		return PhotosAlbumView{}, err
	}
	return view, nil
}

// PhotosAlbums 列出相册并将上游用户 UUID 反查为稳定 Naslo principal。
func (s *Service) PhotosAlbums(ctx context.Context, auth SessionAuth) ([]PhotosAlbumView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	albums, err := immich.Albums(ctx, sc.client, sc.baseURL, sc.token)
	if err != nil {
		return nil, photosLibraryFaceError(err)
	}
	mappings, err := s.photoAlbumMappings(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := make([]PhotosAlbumView, len(albums))
	for i, a := range albums {
		out[i], err = projectPhotosAlbum(a, mappings, sc.mapping.BackendUserID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PhotosCreateAlbum 建相册并读回(§6.9)。
func (s *Service) PhotosCreateAlbum(ctx context.Context, auth SessionAuth, name, description string) (PhotosAlbumView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, err
	}
	created, err := immich.CreateAlbum(ctx, sc.client, sc.baseURL, sc.token, name, description)
	if err != nil {
		return PhotosAlbumView{}, photosLibraryFaceError(err)
	}
	if created.ID == "" {
		return PhotosAlbumView{}, errs.E(errs.CodeDependencyBlocked, "immich album creation answered without an id")
	}
	return s.readPhotosAlbum(ctx, sc, created.ID)
}

// PhotosAlbum 读回一个相册(§6.9)。
func (s *Service) PhotosAlbum(ctx context.Context, auth SessionAuth, albumID string) (PhotosAlbumView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, err
	}
	return s.readPhotosAlbum(ctx, sc, albumID)
}

// PhotosUpdateAlbum 改相册(nil = 不改;§6.9 PATCH 同形)。
func (s *Service) PhotosUpdateAlbum(ctx context.Context, auth SessionAuth, albumID string,
	name, description *string) (PhotosAlbumView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, err
	}
	if _, err := immich.UpdateAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID,
		immich.AlbumUpdate{Name: name, Description: description}); err != nil {
		return PhotosAlbumView{}, photosLibraryFaceError(err)
	}
	return s.readPhotosAlbum(ctx, sc, albumID)
}

// PhotosDeleteAlbum 删除相册(§6.9;只解除归属,不删资产)。
func (s *Service) PhotosDeleteAlbum(ctx context.Context, auth SessionAuth, albumID string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return photosLibraryFaceError(immich.DeleteAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID))
}

func photosAlbumAssetStatus(result immich.AlbumAssetMutation) PhotosAlbumAssetResult {
	out := PhotosAlbumAssetResult{AssetID: result.ID, Reason: result.Error}
	if result.Success {
		out.Status = "success"
		return out
	}
	switch result.Error {
	case "duplicate":
		out.Status = "duplicate"
	case "no_permission":
		out.Status = "permission_denied"
	case "not_found":
		out.Status = "not_found"
	case "validation":
		out.Status = "invalid"
	default:
		out.Status = "failed"
	}
	return out
}

func membershipUncertain(message string) error {
	return errs.E(errs.CodeDependencyBlocked, message, photosErrorKey, photosOperationUncertain)
}

// PhotosAddAlbumAssets 批量加入资产，保留每个 duplicate 结果并逐 ID 搜索
// album+asset 关系读回；最后再返回相册详情供 UI 刷新事实。
func (s *Service) PhotosAddAlbumAssets(ctx context.Context, auth SessionAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResult, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, nil, err
	}
	mutations, err := immich.AddAssetsToAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID, assetIDs)
	if err != nil {
		return PhotosAlbumView{}, nil, photosLibraryFaceError(err)
	}
	out := make([]PhotosAlbumAssetResult, len(mutations))
	readbackIDs := make([]string, 0, len(mutations))
	for i, result := range mutations {
		out[i] = photosAlbumAssetStatus(result)
		if result.Success || result.Error == "duplicate" {
			readbackIDs = append(readbackIDs, result.ID)
		}
	}
	if len(readbackIDs) > 0 {
		membership, err := immich.AlbumAssetMembership(ctx, sc.client, sc.baseURL, sc.token, albumID, readbackIDs)
		if err != nil {
			return PhotosAlbumView{}, nil, photosUpstreamError(err)
		}
		for _, id := range readbackIDs {
			if !membership[id] {
				return PhotosAlbumView{}, nil, membershipUncertain("immich accepted an album asset add but membership readback did not contain the asset")
			}
		}
	}
	album, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, nil, err
	}
	return album, out, nil
}

// PhotosRemoveAlbumAssets 批量移除资产并逐 ID 读回关系缺席。
func (s *Service) PhotosRemoveAlbumAssets(ctx context.Context, auth SessionAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResult, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, nil, err
	}
	mutations, err := immich.RemoveAssetsFromAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID, assetIDs)
	if err != nil {
		return PhotosAlbumView{}, nil, photosLibraryFaceError(err)
	}
	out := make([]PhotosAlbumAssetResult, len(mutations))
	readbackIDs := make([]string, 0, len(mutations))
	for i, result := range mutations {
		out[i] = photosAlbumAssetStatus(result)
		if result.Success || result.Error == "duplicate" {
			readbackIDs = append(readbackIDs, result.ID)
		}
	}
	if len(readbackIDs) > 0 {
		membership, err := immich.AlbumAssetMembership(ctx, sc.client, sc.baseURL, sc.token, albumID, readbackIDs)
		if err != nil {
			return PhotosAlbumView{}, nil, photosUpstreamError(err)
		}
		for _, id := range readbackIDs {
			if membership[id] {
				return PhotosAlbumView{}, nil, membershipUncertain("immich accepted an album asset removal but membership readback still contained the asset")
			}
		}
	}
	album, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, nil, err
	}
	return album, out, nil
}

func albumMemberForPrincipal(album PhotosAlbumView, principalUID string) (PhotosAlbumMember, bool) {
	for _, member := range album.Members {
		if member.PrincipalUID == principalUID {
			return member, true
		}
	}
	return PhotosAlbumMember{}, false
}

func requireAlbumOwner(album PhotosAlbumView) error {
	if !album.CanManageSharing {
		return errs.E(errs.CodePermissionDenied, "only the Naslo-mapped album owner can manage sharing", photosErrorKey, photosPermissionDenied)
	}
	return nil
}

// PhotosShareAlbum shares to one already validated Naslo principal. It
// provisions that principal's stable mapping if necessary, writes through the
// ordinary session bearer, and verifies the resulting role with a fresh GET.
func (s *Service) PhotosShareAlbum(ctx context.Context, auth SessionAuth, principalUID, displayName, albumID, role string) (PhotosAlbumView, PhotosAlbumShareResult, error) {
	if principalUID == "" || displayName == "" {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodeSchemaInvalid, "Naslo user id and display name are required", "field", "userId")
	}
	if role != "editor" && role != "viewer" {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodeSchemaInvalid, "Naslo album sharing role must be editor or viewer", "field", "role")
	}
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if principalUID == sc.mapping.PrincipalUID {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodeSchemaInvalid, "an album cannot be shared with its current owner", "field", "userId")
	}
	current, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if err := requireAlbumOwner(current); err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if member, exists := albumMemberForPrincipal(current, principalUID); exists {
		if member.Role == "owner" {
			return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodePermissionDenied, "the album owner cannot be reassigned as a shared member", photosErrorKey, photosPermissionDenied)
		}
		if member.Role == role {
			return current, PhotosAlbumShareResult{PrincipalUID: principalUID, Role: role, Status: "duplicate"}, nil
		}
		mapping, err := s.store.GetUserMapping(ctx, sc.instance.AppInstanceUID, principalUID)
		if err != nil {
			return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
		}
		if err := immich.UpdateAlbumUserRole(ctx, sc.client, sc.baseURL, sc.token, albumID, mapping.BackendUserID, role); err != nil {
			return PhotosAlbumView{}, PhotosAlbumShareResult{}, photosLibraryFaceError(err)
		}
	} else {
		mapping, err := s.EnsureUser(ctx, principalUID, displayName)
		if err != nil {
			return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
		}
		if _, err := immich.AddUsersToAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID,
			[]immich.AlbumUserAdd{{UserID: mapping.BackendUserID, Role: role}}); err != nil {
			return PhotosAlbumView{}, PhotosAlbumShareResult{}, photosLibraryFaceError(err)
		}
	}
	readback, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	member, exists := albumMemberForPrincipal(readback, principalUID)
	if !exists || member.Role != role {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, membershipUncertain("immich accepted an album share but the Naslo-mapped member role did not read back")
	}
	return readback, PhotosAlbumShareResult{PrincipalUID: principalUID, Role: role, Status: "success"}, nil
}

// PhotosUnshareAlbum removes only a mapped non-owner principal, then reads the
// album back and confirms that membership disappeared.
func (s *Service) PhotosUnshareAlbum(ctx context.Context, auth SessionAuth, principalUID, albumID string) (PhotosAlbumView, PhotosAlbumShareResult, error) {
	if principalUID == "" {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodeSchemaInvalid, "Naslo user id is required", "field", "userId")
	}
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	current, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if err := requireAlbumOwner(current); err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	member, exists := albumMemberForPrincipal(current, principalUID)
	if !exists {
		return current, PhotosAlbumShareResult{PrincipalUID: principalUID, Status: "not_shared"}, nil
	}
	if member.Role == "owner" {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, errs.E(errs.CodePermissionDenied, "the album owner cannot be removed from their album", photosErrorKey, photosPermissionDenied)
	}
	mapping, err := s.store.GetUserMapping(ctx, sc.instance.AppInstanceUID, principalUID)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if err := immich.RemoveUserFromAlbum(ctx, sc.client, sc.baseURL, sc.token, albumID, mapping.BackendUserID); err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, photosLibraryFaceError(err)
	}
	readback, err := s.readPhotosAlbum(ctx, sc, albumID)
	if err != nil {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, err
	}
	if _, stillShared := albumMemberForPrincipal(readback, principalUID); stillShared {
		return PhotosAlbumView{}, PhotosAlbumShareResult{}, membershipUncertain("immich accepted album unsharing but the Naslo-mapped member remained after readback")
	}
	return readback, PhotosAlbumShareResult{PrincipalUID: principalUID, Role: member.Role, Status: "success"}, nil
}

// PhotosPeople 列出人物(§6.10)。
func (s *Service) PhotosPeople(ctx context.Context, auth SessionAuth) ([]PhotosPersonView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	people, err := immich.People(ctx, sc.client, sc.baseURL, sc.token)
	if err != nil {
		return nil, photosUpstreamError(err)
	}
	out := make([]PhotosPersonView, len(people))
	for i, p := range people {
		out[i] = PhotosPersonView{ID: p.ID, Name: p.Name}
	}
	return out, nil
}

// PhotosPerson 读回一个人物(§6.10)。
func (s *Service) PhotosPerson(ctx context.Context, auth SessionAuth, personID string) (PhotosPersonView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosPersonView{}, err
	}
	p, err := immich.Person(ctx, sc.client, sc.baseURL, sc.token, personID)
	if err != nil {
		return PhotosPersonView{}, photosUpstreamError(err)
	}
	return PhotosPersonView{ID: p.ID, Name: p.Name}, nil
}

// PhotosMemories 列出回忆(§6.10)。
func (s *Service) PhotosMemories(ctx context.Context, auth SessionAuth) ([]PhotosMemoryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	memories, err := immich.Memories(ctx, sc.client, sc.baseURL, sc.token)
	if err != nil {
		return nil, photosUpstreamError(err)
	}
	out := make([]PhotosMemoryView, len(memories))
	for i, m := range memories {
		out[i] = PhotosMemoryView{ID: m.ID, Year: m.Year, Asset: m.Assets}
	}
	return out, nil
}

// PhotosMap 列出地图标记(§6.10;上游 lon 词折算产品 Lng)。
func (s *Service) PhotosMap(ctx context.Context, auth SessionAuth) ([]PhotosMapMarkerView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	markers, err := immich.MapMarkers(ctx, sc.client, sc.baseURL, sc.token)
	if err != nil {
		return nil, photosUpstreamError(err)
	}
	out := make([]PhotosMapMarkerView, len(markers))
	for i, m := range markers {
		out[i] = PhotosMapMarkerView{AssetID: m.AssetID, Lat: m.Lat, Lng: m.Lon, City: m.City}
	}
	return out, nil
}

// PhotosUpdateAssets 批量写资产词(§6.13;收藏/归档面。上游 204 无体——
// 批量写不做整体读回,状态变化由客户端按资产读回/时间线过滤词观察)。
func (s *Service) PhotosUpdateAssets(ctx context.Context, auth SessionAuth, assetIDs []string, patch immich.AssetPatch) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return photosUpstreamError(immich.UpdateAssets(ctx, sc.client, sc.baseURL, sc.token, assetIDs, patch))
}

// PhotosUpdateAsset 单资产写并读回(§6.13;上游 200 应答更新后完整资产
// DTO,按详情同款投影返回。OCR 不在更新应答的钉定形状里——详情面的
// OCR 独立端点不在写路径上,投影如实缺席,不回填旧值)。
func (s *Service) PhotosUpdateAsset(ctx context.Context, auth SessionAuth, assetID string, patch immich.AssetPatch) (PhotosAssetView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosAssetView{}, err
	}
	rec, err := immich.UpdateAsset(ctx, sc.client, sc.baseURL, sc.token, assetID, patch)
	if err != nil {
		return PhotosAssetView{}, photosUpstreamError(err)
	}
	return projectAsset(rec, nil), nil
}

// PhotosTrashAssets 删除资产入照片垃圾箱(§6.10;force=false 的产品词面
// ——上游 Trash;与 Files recycle bin 是不同业务对象,不合并语义)。
func (s *Service) PhotosTrashAssets(ctx context.Context, auth SessionAuth, assetIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return photosUpstreamError(immich.DeleteAssets(ctx, sc.client, sc.baseURL, sc.token, assetIDs))
}

// PhotosTrashRestore 恢复照片垃圾箱资产(§6.10;与 Files recycle bin 是
// 不同业务对象,不合并语义)。
func (s *Service) PhotosTrashRestore(ctx context.Context, auth SessionAuth, assetIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return photosUpstreamError(immich.TrashRestoreAssets(ctx, sc.client, sc.baseURL, sc.token, assetIDs))
}

// PhotosTrashEmpty 清空照片垃圾箱(§6.10)。
func (s *Service) PhotosTrashEmpty(ctx context.Context, auth SessionAuth) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return photosUpstreamError(immich.TrashEmpty(ctx, sc.client, sc.baseURL, sc.token))
}

// projectLibrary 把一个 External Library 投影为产品视图:上游 owner UUID
// 经用户映射反查为稳定 Naslo principal UID(相册 projectPhotosAlbum 同款
// 先例与边界词:never an Immich UUID,naslo-sfk96)。映射缺席按相册
// album_unmapped_members 先例折算:该库对请求方隐藏,typed NOT_FOUND +
// mapping_missing + library_unmapped_owner。
func projectLibrary(l immich.LibraryRecord, mappings []UserMapping) (PhotosLibraryView, error) {
	byBackendID := make(map[string]UserMapping, len(mappings))
	for _, mapping := range mappings {
		if mapping.BackendUserID == "" || mapping.PrincipalUID == "" {
			return PhotosLibraryView{}, errs.E(errs.CodeInternal, "immich: incomplete stable user mapping")
		}
		byBackendID[mapping.BackendUserID] = mapping
	}
	owner, ok := byBackendID[l.OwnerID]
	if !ok {
		return PhotosLibraryView{}, errs.E(errs.CodeNotFound,
			"library is hidden because its owner has no stable Naslo user mapping",
			photosErrorKey, photosMappingMissing,
			"reason", "library_unmapped_owner")
	}
	return PhotosLibraryView{ID: l.ID, Name: l.Name, OwnerID: owner.PrincipalUID,
		ImportPaths: l.ImportPaths, ExclusionPatterns: l.ExclusionPatterns, AssetCount: l.AssetCount}, nil
}

// PhotosLibraries 列出 External Library(§6.12;管理面;owner 反查为
// Naslo principal,上游 UUID 不出 wire)。
func (s *Service) PhotosLibraries(ctx context.Context, auth SessionAuth) ([]PhotosLibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return nil, err
	}
	libs, err := immich.Libraries(ctx, client, baseURL, apiKey)
	if err != nil {
		return nil, photosLibraryFaceError(err)
	}
	mappings, err := s.photoAlbumMappings(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := make([]PhotosLibraryView, len(libs))
	for i, l := range libs {
		out[i], err = projectLibrary(l, mappings)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PhotosCreateLibraryInput 是建库声明。owner 不在入参:恒取当前会话映
// 射用户(§6.9 稳定映射,PhotosCreateLibrary server 端解析;naslo-6xx.33);
// 来源只收 Shared Folder 稳定 ID,挂载路径策展派生。
type PhotosCreateLibraryInput struct {
	Name              string
	FolderID          string
	ExclusionPatterns []string
}

// PhotosCreateLibrary 建一个 External Library(§6.12;owner 恒为当前会话
// 映射的 Immich 用户——禁止跨主体建库;importPaths 由 FolderID 策展派生,
// 文法门与 compose 声明面同一词表(ValidateFolderID),不接受任意路径——
// photos.go 头注逐字)。
func (s *Service) PhotosCreateLibrary(ctx context.Context, auth SessionAuth, in PhotosCreateLibraryInput) (PhotosLibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	// owner 是会话映射用户(§6.9);映射行残缺(有行无 UUID)是数据完整
	// 性故障,typed 拒绝(projectPhotosAlbum 同裁决),不拿空 owner 打上游
	// ——正常生命周期到不了这里(EstablishSession 钉登录 UUID = 映射
	// UUID),本门是纵深防御。
	if sc.mapping.BackendUserID == "" {
		return PhotosLibraryView{}, errs.E(errs.CodeInternal, "immich: incomplete stable user mapping")
	}
	if err := immich.ValidateFolderID(in.FolderID); err != nil {
		return PhotosLibraryView{}, err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	l, err := immich.CreateLibrary(ctx, client, baseURL, apiKey, immich.LibraryCreateInput{
		OwnerID:           sc.mapping.BackendUserID,
		Name:              in.Name,
		ImportPaths:       []string{immich.ExternalImportPath(in.FolderID)},
		ExclusionPatterns: in.ExclusionPatterns,
	})
	if err != nil {
		return PhotosLibraryView{}, photosLibraryFaceError(err)
	}
	// 读回投影走映射反查:上游回显的 ownerId 必须能反查回 principal,
	// 否则按映射缺席折算(写后必观察,不把请求侧的 owner 声明当作上游
	// 回执的事实,naslo-sfk96)。
	mappings, err := s.photoAlbumMappings(ctx, sc)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	return projectLibrary(l, mappings)
}

// PhotosUpdateLibrary 改库(PATCH 语义;上游 PUT 细节由客户端面折算,
// §6.12 逐字;读回 owner 经映射反查,naslo-sfk96)。
func (s *Service) PhotosUpdateLibrary(ctx context.Context, auth SessionAuth, libraryID string,
	name *string, exclusionPatterns *[]string) (PhotosLibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	l, err := immich.UpdateLibrary(ctx, client, baseURL, apiKey, libraryID, immich.LibraryUpdate{
		Name: name, ExclusionPatterns: exclusionPatterns,
	})
	if err != nil {
		return PhotosLibraryView{}, photosLibraryFaceError(err)
	}
	mappings, err := s.photoAlbumMappings(ctx, sc)
	if err != nil {
		return PhotosLibraryView{}, err
	}
	return projectLibrary(l, mappings)
}

// PhotosDeleteLibrary 删除 External Library(§6.12;只解除索引关系,不删
// Shared Folder 原文件)。
func (s *Service) PhotosDeleteLibrary(ctx context.Context, auth SessionAuth, libraryID string) error {
	if _, err := s.sessionContextOf(ctx, auth); err != nil {
		return err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return err
	}
	return photosLibraryFaceError(immich.DeleteLibrary(ctx, client, baseURL, apiKey, libraryID))
}

// PhotosScanLibrary 入队一次图库扫描(§6.12;204 = 已入队)。
func (s *Service) PhotosScanLibrary(ctx context.Context, auth SessionAuth, libraryID string) (PhotosScanState, error) {
	if _, err := s.sessionContextOf(ctx, auth); err != nil {
		return PhotosScanState{}, err
	}
	baseURL, client, apiKey, err := s.managementEndpoint(ctx)
	if err != nil {
		return PhotosScanState{}, err
	}
	if err := immich.ScanLibrary(ctx, client, baseURL, apiKey, libraryID); err != nil {
		return PhotosScanState{}, photosLibraryFaceError(err)
	}
	return PhotosScanState{Status: "accepted"}, nil
}
