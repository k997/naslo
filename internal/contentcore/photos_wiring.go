package contentcore

// photos_wiring.go — Immich 深度集成的装配(naslo-6xx.5.1,internal/api/
// photos.go 的 PhotosBackend 消费者小接口在本组合根闭合;media_wiring.go
// 同款布局)。
//
// 装配三件事:
//   - 密封面:immichSealer 是 jfSealer 的别名转用——两者都是 identity
//     secret store(SealSecret/OpenSecret,purpose 进信封 AD)之上的零逻
//     辑转调,ref/purpose 语义逐字透传,密封机制与密钥材料绝不离开
//     identity 域类型;集成各自的 purpose 词(integrations 各自 sealer.go)
//     保证凭据层永不互换打开。
//   - BaseURL 解析:应用实例 compose 目录的 .env(IMMICH_PORT,compose
//     原生插值参数,integrations/immich.EnvHostPort 同名)→
//     http://127.0.0.1:<port>。实例缺席/端口未记录 = typed NOT_FOUND
//     (jellyfinBaseURLResolver 同款语义;envValue 复用同包只读查找)。
//   - photosBackendAdapter:immichint.Service ↔ api.Photos* DTO 的逐字段
//     投影(零逻辑;上游 DTO 不越集成边界)。少量词义映射在上游词表内
//     有钉定依据,见方法注(archived↔visibility、map lon→Lng、duration
//     整秒词字符串化)。
//
// 挂载交接:wiring.go 的 openRoutes 表加一项(形状与 media 面同款,见
// internal/api/photos.go 文件头交接注记)——
//
//	photosSvc, _, err := newPhotosAssembly(db, cfg.DataDir, composeRoot, sessions, creds)
//	{patterns: []string{"/api/photos", "/api/photos/"}, handler: api.CSRFMiddleware(photosSvc.Handler())}
//
// CSRF 门必须与本面同挂(/api/photos 不在 /api/v1 子树内;unsafe 方法
// POST/PUT/PATCH/DELETE 都在本面——PUT 是 naslo-6xx.18 的资产写动词面)。

import (
	"context"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	immichclient "naslo/integrations/immich"
	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	"naslo/internal/sqlite"
)

// immichSealer 是 identity secret store 之上的密封面(jfSealer 同构转调;
// 别名即注记:密封机制集成无关,purpose 词分层是集成的)。
type immichSealer = jfSealer

// photosUpstreamTimeout 是对上游 Immich(本机回环)单请求的墙钟预算
// (mediaUpstreamTimeout 同档;ctx 取消更早生效,流式面在客户端不设墙钟)。
const photosUpstreamTimeout = 60 * time.Second

// photosBaseURLResolver 返回 ServiceConfig.BaseURL:读应用实例 compose
// 目录 .env 的 IMMICH_PORT,回答回环基址(缺席/非法 = typed 拒绝,不猜
// 默认端口;语义与 jellyfinBaseURLResolver 逐字一致)。
func photosBaseURLResolver(composeRoot string) func(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
	return func(_ context.Context, appInstanceUID string) (string, *http.Client, error) {
		if strings.TrimSpace(appInstanceUID) == "" {
			return "", nil, errs.E(errs.CodeInternal, "nasd: immich base url requires an app instance uid")
		}
		envPath := composeRoot + "/" + appInstanceUID + "/.env"
		raw, err := os.ReadFile(envPath)
		if os.IsNotExist(err) {
			return "", nil, errs.E(errs.CodeNotFound,
				"immich instance is not installed (no compose env); install the app first",
				"appInstanceUID", appInstanceUID)
		} else if err != nil {
			return "", nil, errs.E(errs.CodeInternal, "nasd: read immich compose env: "+err.Error())
		}
		port, ok := envValue(raw, "IMMICH_PORT")
		if !ok {
			return "", nil, errs.E(errs.CodeNotFound,
				"immich compose env does not record IMMICH_PORT; reinstall the app to restore its env",
				"appInstanceUID", appInstanceUID)
		}
		n, perr := strconv.Atoi(port)
		if perr != nil || n < 1 || n > 65535 {
			return "", nil, errs.E(errs.CodeSchemaInvalid,
				"immich compose env IMMICH_PORT is not a port number",
				"appInstanceUID", appInstanceUID, "port", port)
		}
		return "http://127.0.0.1:" + strconv.Itoa(n), &http.Client{
			Timeout: photosUpstreamTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}, nil
	}
}

// newPhotosAssembly 构造 Immich 集成服务与其 api 面(6xx.5.1 装配序:域
// 服务 → photosBackendAdapter → api.NewPhotosService;会话门复用既有
// sessionResolverAdapter)。第二返回值是集成服务本体(naslo-6xx.9):
// 用户禁用传播的后端腿(Assembly.DisablePrincipal)直接调集成的
// DisablePrincipal——后端会话撤销是生命周期传播的内部事实,不是产品
// 动词,不过 api 投影面。
func newPhotosAssembly(db *sqlite.DB, dataDir, composeRoot string,
	sessions *auth.SessionStore, creds *auth.Store) (*api.PhotosService, *immichint.Service, error) {
	mk, err := identity.LoadOrCreateMasterKey(dataDir + "/" + identity.MasterKeyFileName)
	if err != nil {
		return nil, nil, err
	}
	svc, err := immichint.NewService(immichint.ServiceConfig{
		DB:      db,
		Sealer:  immichSealer{db: db, mk: mk},
		BaseURL: photosBaseURLResolver(composeRoot),
	})
	if err != nil {
		return nil, nil, err
	}
	photosSvc, err := api.NewPhotosService(api.PhotosDeps{
		Backend:  photosBackendAdapter{svc: svc, db: db},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: creds},
		// 管理授权门(architecture.md §6.1:官方应用的管理权与用户内容权
		// 分开授权,登录会话本身不够;media_wiring.go 同款裁决)。装配
		// identity 权利事实:当前产品词汇下持 rights.RightManagePhotos
		// (photos.manage)的主体 = ADMIN 角色,与 media 的管理门同宽(角色
		// 逐次读 principal_roles,不缓存);拒绝 typed PERMISSION_DENIED
		// 带 principal。
		Authorize: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"photos: managing the photos app requires the admin role ("+rights.RightManagePhotos+")",
					"principal", uid)
			}
			return nil
		},
		// 使用权门(naslo-uw6y;integration_sessions.go photosUsageAuthorizer
		// 同词同形):读面的逐请求应用授权复验。
		AuthorizeUse: photosUsageAuthorizer(db),
	})
	if err != nil {
		return nil, nil, err
	}
	return photosSvc, svc, nil
}

// photosBackendAdapter 在 immichint.Service 之上实现 api.PhotosBackend:
// 逐字段投影,typed 拒绝逐字透传(上游 401/403/404 原样上浮,任何一层
// 都不换管理凭据重试——photos.go 头注)。会话事实只投影
// SessionID/PrincipalUID,访问主体永远由服务端会话决定。
type photosBackendAdapter struct {
	svc *immichint.Service
	db  *sqlite.DB
}

// 编译面钉住接口闭合(缺任一方法在构建期暴露,而非运行期)。
var _ api.PhotosBackend = photosBackendAdapter{}

// photosSess 投影 API 层会话事实给 immich 数据面(naslo-b7nf:PrincipalUID
// 参与 sessionContextOf 的绑定行主体交叉校验)。
func photosSess(a api.PhotosAuth) immichint.SessionAuth {
	return immichint.SessionAuth{SessionID: a.SessionID, PrincipalUID: a.PrincipalUID}
}

func (a photosBackendAdapter) PhotosTimelineBuckets(ctx context.Context, auth api.PhotosAuth, f api.PhotosTimelineFilter) ([]api.PhotosTimelineBucketView, error) {
	buckets, err := a.svc.PhotosTimelineBuckets(ctx, photosSess(auth), photosMutTimelineFilter(f))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosTimelineBucketView, len(buckets))
	for i, b := range buckets {
		out[i] = api.PhotosTimelineBucketView{TimeBucket: b.TimeBucket, Count: b.Count}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosTimelineBucket(ctx context.Context, auth api.PhotosAuth, timeBucket string, f api.PhotosTimelineFilter) (api.PhotosTimelineBucketView, error) {
	view, refs, err := a.svc.PhotosTimelineBucket(ctx, photosSess(auth), timeBucket, photosMutTimelineFilter(f))
	if err != nil {
		return api.PhotosTimelineBucketView{}, err
	}
	out := api.PhotosTimelineBucketView{TimeBucket: view.TimeBucket, Count: view.Count}
	if refs != nil {
		out.Assets = make([]api.PhotosAssetRef, len(refs))
		for i, r := range refs {
			out.Assets[i] = photosAssetRefProjection(r)
		}
	}
	return out, nil
}

// photosMutTimelineFilter 是时间线视图词的投影(§6.13;archived 是产品
// 词,折成上游 visibility archive|timeline——上游主时间线同款词义;
// favorite/trashed/personId/albumId/order 逐字透传)。
func photosMutTimelineFilter(f api.PhotosTimelineFilter) immichclient.TimelineFilter {
	out := immichclient.TimelineFilter{
		PersonID: f.PersonID,
		AlbumID:  f.AlbumID,
		Order:    f.Order,
	}
	if f.Archived != nil {
		if *f.Archived {
			out.Visibility = "archive"
		} else {
			out.Visibility = "timeline"
		}
	}
	out.IsFavorite = f.Favorite
	out.IsTrashed = f.Trashed
	return out
}

func (a photosBackendAdapter) PhotosAsset(ctx context.Context, auth api.PhotosAuth, assetID string) (api.PhotosAssetView, error) {
	asset, err := a.svc.PhotosAsset(ctx, photosSess(auth), assetID)
	if err != nil {
		return api.PhotosAssetView{}, err
	}
	return projectPhotosAsset(asset), nil
}

func (a photosBackendAdapter) ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, auth api.PhotosAuth, assetID, size string) error {
	return a.svc.ServePhotosThumbnail(r.Context(), photosSess(auth), w, r, assetID, size)
}

func (a photosBackendAdapter) ServePhotosOriginal(w http.ResponseWriter, r *http.Request, auth api.PhotosAuth, assetID string) error {
	return a.svc.ServePhotosOriginal(r.Context(), photosSess(auth), w, r, assetID)
}

func (a photosBackendAdapter) ServePhotosVideo(w http.ResponseWriter, r *http.Request, auth api.PhotosAuth, assetID string) error {
	return a.svc.ServePhotosVideo(r.Context(), photosSess(auth), w, r, assetID)
}

func (a photosBackendAdapter) PhotosUpdateAssets(ctx context.Context, auth api.PhotosAuth, assetIDs []string, u api.PhotosAssetUpdate) error {
	return a.svc.PhotosUpdateAssets(ctx, photosSess(auth), assetIDs, photosMutAssetPatch(u))
}

func (a photosBackendAdapter) PhotosUpdateAsset(ctx context.Context, auth api.PhotosAuth, assetID string, u api.PhotosAssetUpdate) (api.PhotosAssetView, error) {
	asset, err := a.svc.PhotosUpdateAsset(ctx, photosSess(auth), assetID, photosMutAssetPatch(u))
	if err != nil {
		return api.PhotosAssetView{}, err
	}
	return projectPhotosAsset(asset), nil
}

func (a photosBackendAdapter) PhotosTrashAssets(ctx context.Context, auth api.PhotosAuth, assetIDs []string) error {
	return a.svc.PhotosTrashAssets(ctx, photosSess(auth), assetIDs)
}

// photosMutAssetPatch 是资产写词的投影(archived 产品词 → 上游
// visibility 词;isFavorite/description 逐字)。唯一折算点,api 层不识
// 上游词表。
func photosMutAssetPatch(u api.PhotosAssetUpdate) immichclient.AssetPatch {
	patch := immichclient.AssetPatch{IsFavorite: u.IsFavorite, Description: u.Description}
	if u.Archived != nil {
		if *u.Archived {
			patch.Visibility = "archive"
		} else {
			patch.Visibility = "timeline"
		}
	}
	return patch
}

func (a photosBackendAdapter) PhotosUploadCheck(ctx context.Context, auth api.PhotosAuth, req api.PhotosUploadCheckRequest) (api.PhotosUploadCheckResult, error) {
	items := make([]immichclient.UploadCheckItem, len(req.Assets))
	for i, it := range req.Assets {
		items[i] = immichclient.UploadCheckItem{ID: it.ID, Checksum: it.Checksum}
	}
	results, err := a.svc.PhotosUploadCheck(ctx, photosSess(auth), items)
	if err != nil {
		return api.PhotosUploadCheckResult{}, err
	}
	out := api.PhotosUploadCheckResult{Results: make([]api.PhotosUploadCheckEntry, len(results))}
	for i, r := range results {
		// 上游检查结论逐字透传(naslo-6xx.20:id 是客户端回声键,action/
		// reason/existingAssetId/isTrashed 如实投影;duplicate 是
		// reason=="duplicate" 的既存词,保留兼容)。
		out.Results[i] = api.PhotosUploadCheckEntry{
			ID:              r.ID,
			Action:          r.Action,
			Duplicate:       r.Reason == "duplicate",
			ExistingAssetID: r.AssetID,
			IsTrashed:       r.IsTrashed,
			Reason:          r.Reason,
		}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosUpload(ctx context.Context, auth api.PhotosAuth,
	meta api.PhotosUploadMeta, contentType string, body io.Reader) (api.PhotosUploadResult, error) {
	up, err := a.svc.PhotosUpload(ctx, photosSess(auth), immichclient.UploadMeta{
		Filename:       meta.Filename,
		FileCreatedAt:  meta.FileCreatedAt,
		FileModifiedAt: meta.FileModifiedAt,
		Duration:       meta.Duration,
		IsFavorite:     meta.IsFavorite,
	}, meta.Checksum, contentType, body)
	if err != nil {
		return api.PhotosUploadResult{}, err
	}
	// 上游去重判定词如实透传(naslo-6xx.20;api 层按词折算 201/200)。
	return api.PhotosUploadResult{ID: up.ID, Status: up.Status}, nil
}

func (a photosBackendAdapter) PhotosAlbums(ctx context.Context, auth api.PhotosAuth) ([]api.PhotosAlbumView, error) {
	albums, err := a.svc.PhotosAlbums(ctx, photosSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosAlbumView, len(albums))
	for i, al := range albums {
		out[i], err = a.projectPhotosAlbum(ctx, al)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosCreateAlbum(ctx context.Context, auth api.PhotosAuth, name, description string) (api.PhotosAlbumView, error) {
	al, err := a.svc.PhotosCreateAlbum(ctx, photosSess(auth), name, description)
	if err != nil {
		return api.PhotosAlbumView{}, err
	}
	return a.projectPhotosAlbum(ctx, al)
}

func (a photosBackendAdapter) PhotosAlbum(ctx context.Context, auth api.PhotosAuth, albumID string) (api.PhotosAlbumView, error) {
	al, err := a.svc.PhotosAlbum(ctx, photosSess(auth), albumID)
	if err != nil {
		return api.PhotosAlbumView{}, err
	}
	return a.projectPhotosAlbum(ctx, al)
}

func (a photosBackendAdapter) PhotosUpdateAlbum(ctx context.Context, auth api.PhotosAuth, albumID string, name, description *string) (api.PhotosAlbumView, error) {
	al, err := a.svc.PhotosUpdateAlbum(ctx, photosSess(auth), albumID, name, description)
	if err != nil {
		return api.PhotosAlbumView{}, err
	}
	return a.projectPhotosAlbum(ctx, al)
}

func (a photosBackendAdapter) PhotosDeleteAlbum(ctx context.Context, auth api.PhotosAuth, albumID string) error {
	return a.svc.PhotosDeleteAlbum(ctx, photosSess(auth), albumID)
}

func (a photosBackendAdapter) PhotosAddAlbumAssets(ctx context.Context, auth api.PhotosAuth, albumID string, assetIDs []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	al, results, err := a.svc.PhotosAddAlbumAssets(ctx, photosSess(auth), albumID, assetIDs)
	if err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	view, err := a.projectPhotosAlbum(ctx, al)
	if err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	out := make([]api.PhotosAlbumAssetResultView, len(results))
	for i, result := range results {
		out[i] = api.PhotosAlbumAssetResultView{AssetID: result.AssetID, Status: result.Status, Reason: result.Reason}
	}
	return view, out, nil
}

func (a photosBackendAdapter) PhotosRemoveAlbumAssets(ctx context.Context, auth api.PhotosAuth, albumID string, assetIDs []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	al, results, err := a.svc.PhotosRemoveAlbumAssets(ctx, photosSess(auth), albumID, assetIDs)
	if err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	view, err := a.projectPhotosAlbum(ctx, al)
	if err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	out := make([]api.PhotosAlbumAssetResultView, len(results))
	for i, result := range results {
		out[i] = api.PhotosAlbumAssetResultView{AssetID: result.AssetID, Status: result.Status, Reason: result.Reason}
	}
	return view, out, nil
}

func (a photosBackendAdapter) PhotosAlbumShareUsers(ctx context.Context, auth api.PhotosAuth, albumID string) ([]api.PhotosAlbumShareUserView, error) {
	al, err := a.svc.PhotosAlbum(ctx, photosSess(auth), albumID)
	if err != nil {
		return nil, err
	}
	if !al.CanManageSharing {
		return nil, errs.E(errs.CodePermissionDenied, "photos: only the album owner can manage sharing")
	}
	principals, err := identity.ListPrincipals(ctx, a.db)
	if err != nil {
		return nil, err
	}
	shared := make(map[string]struct{}, len(al.Members))
	for _, member := range al.Members {
		shared[member.PrincipalUID] = struct{}{}
	}
	out := make([]api.PhotosAlbumShareUserView, 0, len(principals))
	for _, principal := range principals {
		if principal.Type != identity.TypeUser || principal.State != identity.StateActive || principal.UID == auth.PrincipalUID {
			continue
		}
		if _, alreadyShared := shared[principal.UID]; alreadyShared {
			continue
		}
		// 使用权资格过滤(naslo-syks5):无 photos 使用权的主体进不了数据
		// 面,分享对其是永久死信;share-users 也不向相册 owner 枚举无使
		// 用权的 NAS 用户。同源事实:photosUsageAuthorizer 的判定核
		// (photosUseRightHeld),两处判定不漂移。
		held, herr := photosUseRightHeld(ctx, a.db, principal.UID)
		if herr != nil {
			return nil, herr
		}
		if !held {
			continue
		}
		out = append(out, api.PhotosAlbumShareUserView{ID: principal.UID, Name: principal.Name})
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosShareAlbum(ctx context.Context, auth api.PhotosAuth, albumID, userID, role string) (api.PhotosAlbumView, string, error) {
	principal, err := identity.GetPrincipal(ctx, a.db, userID)
	if err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	if principal.Type != identity.TypeUser || principal.State != identity.StateActive {
		return api.PhotosAlbumView{}, "", errs.E(errs.CodeNotFound, "photos: share target is not an active Naslo user", "userId", userID)
	}
	// 使用权资格核对(naslo-syks5):目标主体必须持 photos 使用权——无使
	// 用权(active 但从未授权)的主体进不了数据面,EnsureUser 铸上游账
	// 号 + 共享行对其是永久死信,后端账号无序扩张。同源事实
	// photosUseRightHeld;typed 拒绝发生在触上游之前(零供给)。
	held, herr := photosUseRightHeld(ctx, a.db, principal.UID)
	if herr != nil {
		return api.PhotosAlbumView{}, "", herr
	}
	if !held {
		return api.PhotosAlbumView{}, "", errs.E(errs.CodePermissionDenied,
			"photos: sharing an album requires the target to hold the app usage right ("+rights.RightUsePhotos+")",
			"userId", principal.UID)
	}
	al, result, err := a.svc.PhotosShareAlbum(ctx, photosSess(auth), principal.UID, principal.Name, albumID, role)
	if err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	view, err := a.projectPhotosAlbum(ctx, al)
	if err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	return view, result.Status, nil
}

func (a photosBackendAdapter) PhotosUnshareAlbum(ctx context.Context, auth api.PhotosAuth, albumID, userID string) (api.PhotosAlbumView, string, error) {
	al, result, err := a.svc.PhotosUnshareAlbum(ctx, photosSess(auth), userID, albumID)
	if err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	view, err := a.projectPhotosAlbum(ctx, al)
	if err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	return view, result.Status, nil
}

func (a photosBackendAdapter) PhotosSearch(ctx context.Context, auth api.PhotosAuth, f api.PhotosSearchFilter) (api.PhotosSearchResult, error) {
	in := immichclient.SearchInput{
		Term: f.Term, PersonID: f.PersonID, AlbumID: f.AlbumID, Type: f.Type,
		City: f.City, Country: f.Country, TakenAfter: f.TakenAfter, TakenBefore: f.TakenBefore,
		Favorite: f.Favorite, WithArchived: f.WithArchived,
	}
	if f.Limit != nil {
		in.Limit = *f.Limit
	}
	in.Cursor = f.Cursor
	res, err := a.svc.PhotosSearch(ctx, photosSess(auth), in)
	if err != nil {
		return api.PhotosSearchResult{}, err
	}
	out := make([]api.PhotosAssetView, len(res.Assets))
	for i, h := range res.Assets {
		out[i] = projectPhotosAsset(h)
	}
	return api.PhotosSearchResult{Assets: out, NextCursor: res.NextCursor}, nil
}

func (a photosBackendAdapter) PhotosPeople(ctx context.Context, auth api.PhotosAuth) ([]api.PhotosPersonView, error) {
	people, err := a.svc.PhotosPeople(ctx, photosSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosPersonView, len(people))
	for i, p := range people {
		out[i] = api.PhotosPersonView{ID: p.ID, Name: p.Name}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosPerson(ctx context.Context, auth api.PhotosAuth, personID string) (api.PhotosPersonView, error) {
	p, err := a.svc.PhotosPerson(ctx, photosSess(auth), personID)
	if err != nil {
		return api.PhotosPersonView{}, err
	}
	return api.PhotosPersonView{ID: p.ID, Name: p.Name}, nil
}

func (a photosBackendAdapter) PhotosMemories(ctx context.Context, auth api.PhotosAuth) ([]api.PhotosMemoryView, error) {
	memories, err := a.svc.PhotosMemories(ctx, photosSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosMemoryView, len(memories))
	for i, m := range memories {
		assets := make([]api.PhotosAssetRef, len(m.Asset))
		for j, r := range m.Asset {
			assets[j] = photosAssetRefProjection(r)
		}
		// 上游 MemoryResponseDto 无 title 词(§6.10 逐字),Title 保持
		// 缺席;year 是 OnThisDay 的上游词,产品词表未收,不入投影。
		out[i] = api.PhotosMemoryView{ID: m.ID, Assets: assets}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosMap(ctx context.Context, auth api.PhotosAuth) ([]api.PhotosMapMarkerView, error) {
	markers, err := a.svc.PhotosMap(ctx, photosSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosMapMarkerView, len(markers))
	for i, m := range markers {
		out[i] = api.PhotosMapMarkerView{AssetID: m.AssetID, Lat: m.Lat, Lng: m.Lng, City: m.City}
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosLibraries(ctx context.Context, auth api.PhotosAuth) ([]api.PhotosLibraryView, error) {
	libs, err := a.svc.PhotosLibraries(ctx, photosSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.PhotosLibraryView, len(libs))
	for i, l := range libs {
		out[i] = projectPhotosLibrary(l)
	}
	return out, nil
}

func (a photosBackendAdapter) PhotosCreateLibrary(ctx context.Context, auth api.PhotosAuth, req api.PhotosLibraryCreate) (api.PhotosLibraryView, error) {
	lv, err := a.svc.PhotosCreateLibrary(ctx, photosSess(auth), immichint.PhotosCreateLibraryInput{
		Name: req.Name, FolderID: req.FolderID,
		ExclusionPatterns: req.ExclusionPatterns,
	})
	if err != nil {
		return api.PhotosLibraryView{}, err
	}
	return projectPhotosLibrary(lv), nil
}

func (a photosBackendAdapter) PhotosUpdateLibrary(ctx context.Context, auth api.PhotosAuth, libraryID string, req api.PhotosLibraryUpdate) (api.PhotosLibraryView, error) {
	lv, err := a.svc.PhotosUpdateLibrary(ctx, photosSess(auth), libraryID, req.Name, req.ExclusionPatterns)
	if err != nil {
		return api.PhotosLibraryView{}, err
	}
	return projectPhotosLibrary(lv), nil
}

func (a photosBackendAdapter) PhotosDeleteLibrary(ctx context.Context, auth api.PhotosAuth, libraryID string) error {
	return a.svc.PhotosDeleteLibrary(ctx, photosSess(auth), libraryID)
}

func (a photosBackendAdapter) PhotosTrashRestore(ctx context.Context, auth api.PhotosAuth, assetIDs []string) error {
	return a.svc.PhotosTrashRestore(ctx, photosSess(auth), assetIDs)
}

func (a photosBackendAdapter) PhotosTrashEmpty(ctx context.Context, auth api.PhotosAuth) error {
	return a.svc.PhotosTrashEmpty(ctx, photosSess(auth))
}

// photosAssetRefProjection 是 immichint.AssetRef → api.PhotosAssetRef 的
// 逐字段投影(时间线桶与记忆共用的 ref 面;零逻辑)。Thumbhash 是缩略图
// 缓存键词,逐字透传(naslo-p72a;空词保持空串,wire omitempty = 诚实缺
// 席——ref 面缩略 URL 是否附 c= 由 web 消费端按词裁决)。
func photosAssetRefProjection(r immichclient.AssetRef) api.PhotosAssetRef {
	return api.PhotosAssetRef{ID: r.ID, Thumbhash: r.Thumbhash}
}

// projectPhotosAsset 是 immichint.PhotosAssetView → api.PhotosAssetView
// 的逐字段投影(Duration 是上游整秒词的十进制字符串,§6.11 事实源在上
// 游;isTrashed/isArchived/takenAt 是回收站/归档/拍摄时间事实——前端须
// 能区分资产状态,naslo-6xx.18;People 引用随行;Thumbhash 缓存键词逐字
// 透传,naslo-p72a 接 naslo-6xx.30)。
func projectPhotosAsset(a immichint.PhotosAssetView) api.PhotosAssetView {
	out := api.PhotosAssetView{
		ID:               a.ID,
		Type:             a.Type,
		OriginalFileName: a.OriginalFileName,
		FileCreatedAt:    a.FileCreatedAt,
		FileModifiedAt:   a.FileModifiedAt,
		Duration:         strconv.FormatInt(a.DurationSeconds, 10),
		IsFavorite:       a.IsFavorite,
		IsTrashed:        a.IsTrashed,
		IsArchived:       a.IsArchived,
		Thumbhash:        a.Thumbhash,
		TakenAt:          a.TakenAt,
		City:             a.City,
		Country:          a.Country,
		Description:      a.Description,
		OCR:              a.OCR,
	}
	for _, p := range a.People {
		out.People = append(out.People, api.PhotosPersonRef{ID: p.ID, Name: p.Name})
	}
	return out
}

// projectPhotosAlbum maps every upstream user id through the stable Naslo
// identity table. Immich names, emails, and UUIDs never reach the API.
func (a photosBackendAdapter) projectPhotosAlbum(ctx context.Context, al immichint.PhotosAlbumView) (api.PhotosAlbumView, error) {
	if a.db == nil {
		return api.PhotosAlbumView{}, errs.E(errs.CodeInternal, "nasd: Photos album projection requires the identity store")
	}
	out := api.PhotosAlbumView{
		ID: al.ID, Name: al.Name, Description: al.Description,
		AssetCount: al.AssetCount, OwnerID: al.OwnerID, Shared: al.Shared,
		CanManageSharing: al.CanManageSharing, Members: make([]api.PhotosAlbumMemberView, 0, len(al.Members)),
	}
	for _, member := range al.Members {
		principal, err := identity.GetPrincipal(ctx, a.db, member.PrincipalUID)
		if err != nil {
			return api.PhotosAlbumView{}, errs.E(errs.CodeDependencyBlocked, "nasd: album member identity mapping cannot be read")
		}
		out.Members = append(out.Members, api.PhotosAlbumMemberView{UserID: principal.UID, Name: principal.Name, Role: member.Role})
		if member.Role == "owner" {
			out.OwnerName = principal.Name
		}
	}
	return out, nil
}

// projectPhotosLibrary 是 External Library 的逐字段投影。
func projectPhotosLibrary(l immichint.PhotosLibraryView) api.PhotosLibraryView {
	return api.PhotosLibraryView{
		ID: l.ID, Name: l.Name, OwnerID: l.OwnerID,
		ImportPaths: l.ImportPaths, ExclusionPatterns: l.ExclusionPatterns,
		AssetCount: l.AssetCount,
	}
}
