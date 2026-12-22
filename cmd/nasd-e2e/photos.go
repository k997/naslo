//go:build linux

package main

// photos.go — harness 的 Photos 面装配(NASLO_E2E_PHOTOS=1 显式开启;
// media.go/appswiring.go 同款模式开关纪律)。
//
// 为什么是罐头后端:生产装配(cmd/nasd/photos_wiring.go)的 PhotosBackend
// 闭合在 internal/integrations/immich 真集成之上——需要真实 Immich 实例
// (compose .env 的 IMMICH_PORT 回环基址)。e2e 的被测对象是 Naslo 前端
// (photosApp/timelineGrid/uploadQueue/assetViewer)对 wire 契约的真实
// 浏览器行为——时间线虚拟化滚动懒加载、resize×RO relayout(naslo-zto9
// 修复的真浏览器验证腿)、上传排队诚实停/续——不是 Immich 集成本身。
// 罐头后端与 cannedStorageProber 同一信任级别:只属于 e2e 进程的确定性
// 夹具,api 面以下(会话门、CSRF 门、SSE photos.changed 失效提示、wire
// 词汇)全部走产品实现。
//
// 罐头世界形态(域词汇如实,不发明):
//   - 6 个月度桶("2026-01".."2026-06"),每桶 120 个资产(id
//     "ph-<桶>-<序>"),前端虚拟化的窗口恒小于全量(>700 单元格);
//   - "ph-2026-01-0" 标记收藏(favorite=true 搜索腿的服务器事实);
//   - 缩略图恒回同一枚 1x1 PNG(真实可解码字节——失败皮肤
//     data-thumb-state=failed 是另一条产品行为,罐头不给它喂假失败);
//   - 上传:check 全 accept,upload 读尽 body 后铸造 "ph-up-<n>" 落入
//     末桶(随后的时间线重读可见),回 {id, status:"created"} 逐字;
//   - 未实现的方法 typed UNSUPPORTED——罐头缺席是诚实缺席,被命中的
//     路由按 typed 信封逐字上浮,绝不 panic、绝不假成功。
//
// 撤销联动边界(诚实声明):PhotosDeps.Streams/TokenHash 缺席 = 本面未接
// 在途流撤销联动(PhotosDeps 注释的隔离装配词形;在途流撤销腿由生产装
// 配与 cmd/nasd/integration_streams_test.go 持有)。harness 的 OnRevoke
// 观察者只关 SSE 流;媒体面(appswiring/media.go)同款未接流注册表。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/sqlite"
)

// e2ePhotosEnv 与 media/apps 的模式开关同词汇(NASLO_E2E_<FACE>=1)。
const e2ePhotosEnv = "NASLO_E2E_PHOTOS"

func photosModeEnabled() bool { return os.Getenv(e2ePhotosEnv) == "1" }

// 罐头世界的确定性事实:桶名、每桶资产数、收藏资产。资产 id 走
// uuidShape(确定性铸造)——api 面的路径 id 词形门钉死 Immich uuid v4
// (photos.go photosIDShape),罐头 id 必须落同一词形,否则缩略/详情路由
// 在后端面之前就被 422 拒掉,喂不到前端。
var cannedPhotoBuckets = []string{"2026-01", "2026-02", "2026-03", "2026-04", "2026-05", "2026-06"}

const cannedAssetsPerBucket = 120

// cannedFavoriteAsset 是收藏搜索腿的唯一服务器事实(bucket "2026-01" 的
// 第 0 个资产的确定性 uuid)。
var cannedFavoriteAsset = cannedBucketAssetID("2026-01", 0)

// cannedAssetID 按 seed 铸造确定性 uuid-v4-词形 id(sha256 → 8-4-4-4-12,
// 版本位 '4'、变体位 8/9/a/b——词形与 photosIDShape 同构,内容确定,
// 测试可离线重算)。
func cannedAssetID(seed string) string {
	sum := sha256.Sum256([]byte("naslo-e2e-photos:" + seed))
	hex := hex.EncodeToString(sum[:])
	out := []byte(hex[:32])
	out[12] = '4'
	out[16] = "89ab"[int(out[16])%4]
	return string(out[:8]) + "-" + string(out[8:12]) + "-" + string(out[12:16]) + "-" +
		string(out[16:20]) + "-" + string(out[20:32])
}

// cannedBucketAssetID 是桶内第 i 个资产的 id。
func cannedBucketAssetID(timeBucket string, i int) string {
	return cannedAssetID(timeBucket + ":" + strconv.Itoa(i))
}

// cannedUploadID 是第 n 个上传资产的 id。
func (b *cannedPhotosBackend) cannedUploadID(n int) string {
	return cannedAssetID("upload:" + strconv.Itoa(n))
}

// photosThumbPNG 是一枚 1x1 灰色 PNG(最小合法可解码字节)。
// 字节必须是「严格解码器也能解」的真 PNG:Chromium/PIL 对坏 CRC 宽容,
// 但 Skia(Flutter Image.memory)会以 "Codec failed to produce an image"
// 拒绝——旧字节的 IDAT zlib 流与 CRC 损坏,移动端照片时间线的每个单元格
// 都会掉进 errorBuilder 的破图图标(web 端因浏览器宽容看不出来)。
// 构造:IHDR(1x1, 8bit, colortype 2) + IDAT(zlib([0x00, 0xC0, 0xC0, 0xC0]))
// + IEND,CRC 逐块重算。
var photosThumbPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x0c, 0x49, 0x44, 0x41, 0x54, 0x78, 0xda, 0x63, 0x38, 0x70, 0xe0, 0x00,
	0x00, 0x04, 0x84, 0x02, 0x41, 0xdf, 0x70, 0x7c, 0x8b, 0x00, 0x00, 0x00,
	0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

// cannedPhotosBackend 实现 api.PhotosBackend 的时间线/缩略/上传/搜索腿;
// 其余方法 typed UNSUPPORTED(诚实缺席)。
type cannedPhotosBackend struct {
	mu      sync.Mutex
	uploads int // 已铸造的上传资产计数(ph-up-<n> 的 n)
}

// 编译面钉住接口闭合(缺任一方法在构建期暴露)。
var _ api.PhotosBackend = (*cannedPhotosBackend)(nil)

// cannedAssetExists 报告 id 是否罐头世界的既有资产(桶内或已上传)。
func (b *cannedPhotosBackend) cannedAssetExists(id string) bool {
	for _, tb := range cannedPhotoBuckets {
		for i := 0; i < cannedAssetsPerBucket; i++ {
			if id == cannedBucketAssetID(tb, i) {
				return true
			}
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := 1; i <= b.uploads; i++ {
		if id == b.cannedUploadID(i) {
			return true
		}
	}
	return false
}

func (b *cannedPhotosBackend) PhotosTimelineBuckets(_ context.Context, _ api.PhotosAuth, _ api.PhotosTimelineFilter) ([]api.PhotosTimelineBucketView, error) {
	out := make([]api.PhotosTimelineBucketView, 0, len(cannedPhotoBuckets))
	for _, tb := range cannedPhotoBuckets {
		out = append(out, api.PhotosTimelineBucketView{TimeBucket: tb, Count: cannedAssetsPerBucket})
	}
	return out, nil
}

func (b *cannedPhotosBackend) PhotosTimelineBucket(_ context.Context, _ api.PhotosAuth, timeBucket string, _ api.PhotosTimelineFilter) (api.PhotosTimelineBucketView, error) {
	for _, tb := range cannedPhotoBuckets {
		if tb == timeBucket {
			assets := make([]api.PhotosAssetRef, 0, cannedAssetsPerBucket)
			for i := 0; i < cannedAssetsPerBucket; i++ {
				assets = append(assets, api.PhotosAssetRef{ID: cannedBucketAssetID(tb, i)})
			}
			return api.PhotosTimelineBucketView{TimeBucket: tb, Count: cannedAssetsPerBucket, Assets: assets}, nil
		}
	}
	return api.PhotosTimelineBucketView{}, errs.E(errs.CodeNotFound, "canned photos: unknown time bucket", "timeBucket", timeBucket)
}

func (b *cannedPhotosBackend) PhotosAsset(_ context.Context, _ api.PhotosAuth, assetID string) (api.PhotosAssetView, error) {
	if !b.cannedAssetExists(assetID) {
		return api.PhotosAssetView{}, errs.E(errs.CodeNotFound, "canned photos: unknown asset", "id", assetID)
	}
	return api.PhotosAssetView{
		ID:               assetID,
		Type:             "IMAGE",
		OriginalFileName: assetID + ".jpg",
		FileCreatedAt:    "2026-01-01T00:00:00Z",
		FileModifiedAt:   "2026-01-01T00:00:00Z",
		IsFavorite:       assetID == cannedFavoriteAsset,
	}, nil
}

func (b *cannedPhotosBackend) ServePhotosThumbnail(w http.ResponseWriter, _ *http.Request, _ api.PhotosAuth, assetID, _ string) error {
	if !b.cannedAssetExists(assetID) {
		return errs.E(errs.CodeNotFound, "canned photos: unknown asset", "id", assetID)
	}
	// 上游缩略应答的硬缓存词形(实机 v3.2.4 逐字,photos.go 文件头注):
	// 前端以缓存键词钉替换可见性,罐头如实回同一词形。
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400, no-transform, stale-while-revalidate=2592000, stale-if-error=2592000")
	_, _ = w.Write(photosThumbPNG)
	return nil
}

func (b *cannedPhotosBackend) ServePhotosOriginal(w http.ResponseWriter, _ *http.Request, _ api.PhotosAuth, assetID string) error {
	if !b.cannedAssetExists(assetID) {
		return errs.E(errs.CodeNotFound, "canned photos: unknown asset", "id", assetID)
	}
	// 罐头"原图" = 同一枚可解码 PNG:viewer 链路的被测对象是前端打开/
	// 导航/关闭行为,不是上游字节。
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(photosThumbPNG)
	return nil
}

func (b *cannedPhotosBackend) ServePhotosVideo(_ http.ResponseWriter, _ *http.Request, _ api.PhotosAuth, _ string) error {
	return errs.E(errs.CodeUnsupported, "canned photos: video streaming is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosUpdateAssets(_ context.Context, _ api.PhotosAuth, _ []string, _ api.PhotosAssetUpdate) error {
	return errs.E(errs.CodeUnsupported, "canned photos: bulk asset update is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosUpdateAsset(_ context.Context, _ api.PhotosAuth, _ string, _ api.PhotosAssetUpdate) (api.PhotosAssetView, error) {
	return api.PhotosAssetView{}, errs.E(errs.CodeUnsupported, "canned photos: asset update is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosTrashAssets(_ context.Context, _ api.PhotosAuth, _ []string) error {
	return errs.E(errs.CodeUnsupported, "canned photos: trash is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosUploadCheck(_ context.Context, _ api.PhotosAuth, req api.PhotosUploadCheckRequest) (api.PhotosUploadCheckResult, error) {
	results := make([]api.PhotosUploadCheckEntry, 0, len(req.Assets))
	for _, a := range req.Assets {
		results = append(results, api.PhotosUploadCheckEntry{ID: a.ID, Action: "accept"})
	}
	return api.PhotosUploadCheckResult{Results: results}, nil
}

func (b *cannedPhotosBackend) PhotosUpload(_ context.Context, _ api.PhotosAuth, _ api.PhotosUploadMeta, _ string, body io.Reader) (api.PhotosUploadResult, error) {
	// 读尽 body:上传面的原子单元是整个请求,半读即回成功是假绿。
	if _, err := io.Copy(io.Discard, body); err != nil {
		return api.PhotosUploadResult{}, errs.E(errs.CodeInternal, "canned photos: upload body unreadable")
	}
	b.mu.Lock()
	b.uploads += 1
	id := b.cannedUploadID(b.uploads)
	b.mu.Unlock()
	return api.PhotosUploadResult{ID: id, Status: "created"}, nil
}

func (b *cannedPhotosBackend) PhotosAlbums(_ context.Context, _ api.PhotosAuth) ([]api.PhotosAlbumView, error) {
	return []api.PhotosAlbumView{}, nil
}

func (b *cannedPhotosBackend) PhotosSearch(_ context.Context, _ api.PhotosAuth, f api.PhotosSearchFilter) (api.PhotosSearchResult, error) {
	// favorite=true 是 Favorites 视图的服务器事实源;罐头世界的收藏集 =
	// cannedFavoriteAsset 一个。其余过滤词 honest 空结果。
	if f.Favorite != nil && *f.Favorite {
		return api.PhotosSearchResult{Assets: []api.PhotosAssetView{{
			ID: cannedFavoriteAsset, Type: "IMAGE", IsFavorite: true,
			OriginalFileName: cannedFavoriteAsset + ".jpg",
		}}}, nil
	}
	return api.PhotosSearchResult{Assets: []api.PhotosAssetView{}}, nil
}

func (b *cannedPhotosBackend) PhotosPeople(_ context.Context, _ api.PhotosAuth) ([]api.PhotosPersonView, error) {
	return []api.PhotosPersonView{}, nil
}

func (b *cannedPhotosBackend) PhotosPerson(_ context.Context, _ api.PhotosAuth, _ string) (api.PhotosPersonView, error) {
	return api.PhotosPersonView{}, errs.E(errs.CodeNotFound, "canned photos: no people in the fixture")
}

func (b *cannedPhotosBackend) PhotosMemories(_ context.Context, _ api.PhotosAuth) ([]api.PhotosMemoryView, error) {
	return []api.PhotosMemoryView{}, nil
}

func (b *cannedPhotosBackend) PhotosMap(_ context.Context, _ api.PhotosAuth) ([]api.PhotosMapMarkerView, error) {
	return []api.PhotosMapMarkerView{}, nil
}

func (b *cannedPhotosBackend) PhotosLibraries(_ context.Context, _ api.PhotosAuth) ([]api.PhotosLibraryView, error) {
	return []api.PhotosLibraryView{}, nil
}

func (b *cannedPhotosBackend) PhotosCreateAlbum(_ context.Context, _ api.PhotosAuth, _, _ string) (api.PhotosAlbumView, error) {
	return api.PhotosAlbumView{}, errs.E(errs.CodeUnsupported, "canned photos: album create is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosAlbum(_ context.Context, _ api.PhotosAuth, _ string) (api.PhotosAlbumView, error) {
	return api.PhotosAlbumView{}, errs.E(errs.CodeNotFound, "canned photos: no albums in the fixture")
}

func (b *cannedPhotosBackend) PhotosUpdateAlbum(_ context.Context, _ api.PhotosAuth, _ string, _, _ *string) (api.PhotosAlbumView, error) {
	return api.PhotosAlbumView{}, errs.E(errs.CodeUnsupported, "canned photos: album update is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosDeleteAlbum(_ context.Context, _ api.PhotosAuth, _ string) error {
	return errs.E(errs.CodeUnsupported, "canned photos: album delete is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosAddAlbumAssets(_ context.Context, _ api.PhotosAuth, _ string, _ []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	return api.PhotosAlbumView{}, nil, errs.E(errs.CodeUnsupported, "canned photos: album assets add is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosRemoveAlbumAssets(_ context.Context, _ api.PhotosAuth, _ string, _ []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	return api.PhotosAlbumView{}, nil, errs.E(errs.CodeUnsupported, "canned photos: album assets remove is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosAlbumShareUsers(_ context.Context, _ api.PhotosAuth, _ string) ([]api.PhotosAlbumShareUserView, error) {
	return []api.PhotosAlbumShareUserView{}, nil
}

func (b *cannedPhotosBackend) PhotosShareAlbum(_ context.Context, _ api.PhotosAuth, _, _, _ string) (api.PhotosAlbumView, string, error) {
	return api.PhotosAlbumView{}, "", errs.E(errs.CodeUnsupported, "canned photos: album share is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosUnshareAlbum(_ context.Context, _ api.PhotosAuth, _, _ string) (api.PhotosAlbumView, string, error) {
	return api.PhotosAlbumView{}, "", errs.E(errs.CodeUnsupported, "canned photos: album unshare is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosCreateLibrary(_ context.Context, _ api.PhotosAuth, _ api.PhotosLibraryCreate) (api.PhotosLibraryView, error) {
	return api.PhotosLibraryView{}, errs.E(errs.CodeUnsupported, "canned photos: library create is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosUpdateLibrary(_ context.Context, _ api.PhotosAuth, _ string, _ api.PhotosLibraryUpdate) (api.PhotosLibraryView, error) {
	return api.PhotosLibraryView{}, errs.E(errs.CodeUnsupported, "canned photos: library update is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosDeleteLibrary(_ context.Context, _ api.PhotosAuth, _ string) error {
	return errs.E(errs.CodeUnsupported, "canned photos: library delete is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosScanLibrary(_ context.Context, _ api.PhotosAuth, _ string) (api.PhotosScanState, error) {
	return api.PhotosScanState{}, errs.E(errs.CodeUnsupported, "canned photos: library scan is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosTrashRestore(_ context.Context, _ api.PhotosAuth, _ []string) error {
	return errs.E(errs.CodeUnsupported, "canned photos: trash restore is not part of the fixture")
}

func (b *cannedPhotosBackend) PhotosTrashEmpty(_ context.Context, _ api.PhotosAuth) error {
	return errs.E(errs.CodeUnsupported, "canned photos: trash empty is not part of the fixture")
}

// newPhotosAssembly 构造 Photos api 面(canned 后端 + 产品会话门/CSRF 外
// 挂/SSE 失效提示发布器;管理动词门与 sharing/storage 的 harness 角色门
// 同判,principal_roles 逐次读)。生产装配序见 cmd/nasd/photos_wiring.go。
func newPhotosAssembly(db *sqlite.DB, sessions *auth.SessionStore, store *auth.Store, bus *events.Bus) (*api.PhotosService, error) {
	publisher, err := api.NewBusPhotosChangedPublisher(bus)
	if err != nil {
		return nil, err
	}
	return api.NewPhotosService(api.PhotosDeps{
		Backend:  &cannedPhotosBackend{},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Events:   publisher,
		Authorize: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"photos: managing the photos app requires the admin role", "principal", uid)
			}
			return nil
		},
		// 使用权门(naslo-uw6y):与生产同词同形(photos.use)。
		AuthorizeUse: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || (role != identity.RoleAdmin && role != identity.RoleUser) {
				return errs.E(errs.CodePermissionDenied,
					"photos: using the photos app requires the app usage right ("+rights.RightUsePhotos+")",
					"principal", uid)
			}
			return nil
		},
	})
}
