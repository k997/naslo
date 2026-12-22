package contentcore

// media_wiring.go — Jellyfin 深度集成的装配(naslo-6xx.6,internal/api/
// media.go 的 MediaBackend 消费者小接口在本组合根闭合)。
//
// 装配四件事:
//   - 密封面:identity master key(0600 持久文件,MasterKeyFileName 词汇)
//     之上的 jfSealer 适配——密封机制是 identity 域的 secret store
//     (SealSecret/OpenSecret,purpose 进信封 AD),jellyfin 包不 import
//     业务域,适配在本组合根闭合(集成包 sealer.go 交接注记)。
//   - 客户端身份:§5.1 四元组经 jellyfin.NewIdentity 注入;DeviceID 装机
//     稳定——首装铸造 32 hex 随机字落地 dataDir(media_device_id,0600),
//     重启复用(上游以 DeviceId 关联设备,漂移会让上游活动列表裂成两台
//     设备;与 token.key 同一"首生成后复用"纪律)。
//     管理面使用此 ID;普通用户 session 由 Service 派生独立稳定 ID。
//   - BaseURL 解析:应用实例 compose 目录的 .env(JELLYFIN_PORT,compose
//     原生插值参数,integrations/jellyfin.EnvHostPort 同名)→
//     http://127.0.0.1:<port>。实例缺席/端口未记录 = typed NOT_FOUND——
//     "还没装"是诚实缺席,不是错误也不是回环占位。客户端带超时(上游是
//     本机回环;ctx 取消随请求传播)。
//   - mediaBackendAdapter:jellyfin.Service ↔ api.Media* DTO 的逐字段投影
//     (零逻辑;上游 DTO 不越集成边界,api 视图是最小投影的镜像——
//     media.go 头注)。会话事实只投影 SessionID/PrincipalUID,访问主体
//     永远由服务端会话决定(media.go guard 契约)。

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	jellyfinint "naslo/internal/integrations/jellyfin"
	"naslo/internal/sqlite"
)

// mediaDeviceIDFileName 是媒体集成客户端身份(DeviceId)的持久文件名
// (数据目录之下,0600;首装铸造 32 hex 字符,重启复用)。
const mediaDeviceIDFileName = "media_device_id"

// mediaUpstreamTimeout 是对上游 Jellyfin(本机回环)单请求的墙钟预算:
// 覆盖转码探测与库管理的慢请求;ctx 取消更早生效。
const mediaUpstreamTimeout = 60 * time.Second

// jfSealer 实现 jellyfinint.CredentialSealer:identity secret store 之上
// 的转调适配(ref/purpose 语义逐字透传;密封机制与密钥材料绝不离开
// identity 域类型)。
type jfSealer struct {
	db identity.ControlDB
	mk *identity.MasterKey
}

func (s jfSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s jfSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}

// ensureMediaDeviceID 保证装机稳定的客户端 DeviceId:已存在则复用,缺席
// 则铸造 16 个 crypto/rand 字节的 hex(32 字符)落地 0600。并发创建撞车
// 时复用对方已写值(O_EXCL 语义)。
func ensureMediaDeviceID(dataDir string) (string, error) {
	path := filepath.Join(dataDir, mediaDeviceIDFileName)
	if raw, err := os.ReadFile(path); err == nil {
		id := strings.TrimSpace(string(raw))
		if id != "" {
			return id, nil
		}
		return "", errs.E(errs.CodeInternal,
			"nasd: media device id file is empty; refusing to re-key a wiped identity",
			"path", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("nasd: read media device id: %w", err)
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("nasd: generate media device id: %w", err)
	}
	id := hex.EncodeToString(raw)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			// 并发创建:读回对方的值(首生成后复用)。
			return ensureMediaDeviceID(dataDir)
		}
		return "", fmt.Errorf("nasd: create media device id: %w", err)
	}
	if _, err := f.WriteString(id); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("nasd: write media device id: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("nasd: sync media device id: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("nasd: close media device id: %w", err)
	}
	return id, nil
}

// jellyfinBaseURLResolver 返回 ServiceConfig.BaseURL:读应用实例 compose
// 目录的 .env 里的 JELLYFIN_PORT(compose 原生插值参数),回答回环基址。
// .env 缺席 = 实例尚未安装(typed NOT_FOUND);端口缺记/非法 = typed
// 拒绝(装配事实缺损,不猜默认端口——compose 声明不兜底默认值是安装域
// 的既定裁决)。
func jellyfinBaseURLResolver(composeRoot string) func(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
	return func(_ context.Context, appInstanceUID string) (string, *http.Client, error) {
		if strings.TrimSpace(appInstanceUID) == "" {
			return "", nil, errs.E(errs.CodeInternal, "nasd: jellyfin base url requires an app instance uid")
		}
		envPath := filepath.Join(composeRoot, appInstanceUID, ".env")
		raw, err := os.ReadFile(envPath)
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, errs.E(errs.CodeNotFound,
				"jellyfin instance is not installed (no compose env); install the app first",
				"appInstanceUID", appInstanceUID)
		} else if err != nil {
			return "", nil, fmt.Errorf("nasd: read jellyfin compose env: %w", err)
		}
		port, ok := envValue(raw, "JELLYFIN_PORT")
		if !ok {
			return "", nil, errs.E(errs.CodeNotFound,
				"jellyfin compose env does not record JELLYFIN_PORT; reinstall the app to restore its env",
				"appInstanceUID", appInstanceUID)
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", nil, errs.E(errs.CodeSchemaInvalid,
				"jellyfin compose env JELLYFIN_PORT is not a port number",
				"appInstanceUID", appInstanceUID, "port", port)
		}
		return fmt.Sprintf("http://127.0.0.1:%d", n), &http.Client{
			Timeout: mediaUpstreamTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}, nil
	}
}

// envValue 在 .env 字节(KEY=VALUE 行,# 注释)里取一个键的值(去引号与
// 首尾空白)。compose 原生插值参数集是小定形(EnvHostPort/EnvUser),这
// 个只读查找不做通用 dotenv 方言(工程纪律 10)。
func envValue(raw []byte, key string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		return v, true
	}
	return "", false
}

// newMediaAssembly 构造 Jellyfin 集成服务与其 api 面(6xx.6 装配序:域
// 服务 → mediaBackendAdapter → api.NewMediaService;会话门复用既有
// sessionResolverAdapter)。第二返回值是集成服务本体(naslo-6xx.9):
// 用户禁用传播的后端腿(Assembly.DisablePrincipal)直接调集成的
// DisablePrincipal——后端会话撤销是生命周期传播的内部事实,不是产品
// 动词,不过 api 投影面。
func newMediaAssembly(db *sqlite.DB, dataDir, composeRoot, ver string,
	sessions *auth.SessionStore, creds *auth.Store) (*api.MediaService, *jellyfinint.Service, error) {
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dataDir, identity.MasterKeyFileName))
	if err != nil {
		return nil, nil, fmt.Errorf("nasd: identity master key: %w", err)
	}
	deviceID, err := ensureMediaDeviceID(dataDir)
	if err != nil {
		return nil, nil, err
	}
	jfSvc, err := jellyfinint.NewService(jellyfinint.ServiceConfig{
		DB:       db,
		Sealer:   jfSealer{db: db, mk: mk},
		Identity: jellyfinint.NewIdentity("Naslo", "nasd", deviceID, ver),
		BaseURL:  jellyfinBaseURLResolver(composeRoot),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("nasd: jellyfin service: %w", err)
	}
	mediaSvc, err := api.NewMediaService(api.MediaDeps{
		Backend:  mediaBackendAdapter{jf: jfSvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: creds},
		// 管理授权门(naslo-6xx.11;architecture.md §6.1:官方应用的管理权
		// 与用户内容权分开授权,登录会话本身不够)。装配 identity 权利事实:
		// 当前产品词汇下持 rights.RightManageMedia(media.manage)的主体 =
		// ADMIN 角色,与 audit/bundle 的 admin 门同宽(角色逐次读
		// principal_roles,不缓存);拒绝 typed PERMISSION_DENIED 带 principal。
		Authorize: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"media: managing the media app requires the admin role ("+rights.RightManageMedia+")",
					"principal", uid)
			}
			return nil
		},
		// 使用权门(naslo-uw6y;integration_sessions.go mediaUsageAuthorizer
		// 同词同形,本文件历史装配副本纪律同 manage 门):读面的逐请求
		// 应用授权复验。
		AuthorizeUse: mediaUsageAuthorizer(db),
	})
	if err != nil {
		return nil, nil, err
	}
	return mediaSvc, jfSvc, nil
}

// mediaBackendAdapter 在 jellyfin.Service 之上实现 api.MediaBackend:逐
// 字段投影,typed 拒绝逐字透传(上游 401/403/404 原样上浮,任何一层都不
// 换管理凭据重试——media.go 头注)。会话事实只投影 SessionID/PrincipalUID。
//
// 同一适配器还实现二期能力面 MediaCollectionsBackend/MediaEgressBackend
// (naslo-6xx.6.2,naslo-zyi 接线):NewMediaService 对 Backend 做类型断言,
// 方法在场即自动开通 playlist/collection 写面与下载出口路由(缺席时那些
// 路由 typed NOT_IMPLEMENTED)。playlist 是用户面动词、collection 是管理
// 动词的会话编排分流在集成层(service_playlist.go 头注),本投影不复制。
type mediaBackendAdapter struct {
	jf *jellyfinint.Service
}

// 编译期钉:能力面由生产类型结构性满足——若端口改形,编译即红而
// 不是路由静默退回 501(media.go 的类型断言开通语义)。
var (
	_ api.MediaCollectionsBackend = mediaBackendAdapter{}
	_ api.MediaEgressBackend      = mediaBackendAdapter{}
	_ api.MediaShowsBackend       = mediaBackendAdapter{}
)

// jfSess 投影 API 层会话事实给 jellyfin 数据面(naslo-b7nf:PrincipalUID
// 参与 sessionContextOf 的绑定行主体交叉校验)。
func jfSess(a api.MediaAuth) jellyfinint.SessionAuth {
	return jellyfinint.SessionAuth{SessionID: a.SessionID, PrincipalUID: a.PrincipalUID}
}

func (a mediaBackendAdapter) MediaHome(ctx context.Context, auth api.MediaAuth) (api.MediaHomeView, error) {
	home, err := a.jf.MediaHome(ctx, jfSess(auth))
	if err != nil {
		return api.MediaHomeView{}, err
	}
	resume, err := a.projectMediaItemsWithImages(ctx, auth, home.Resume, false)
	if err != nil {
		return api.MediaHomeView{}, err
	}
	latest, err := a.projectMediaItemsWithImages(ctx, auth, home.Latest, false)
	if err != nil {
		return api.MediaHomeView{}, err
	}
	return api.MediaHomeView{
		Libraries: projectMediaItems(home.Libraries),
		Resume:    resume,
		Latest:    latest,
	}, nil
}

func (a mediaBackendAdapter) MediaLibraries(ctx context.Context, auth api.MediaAuth) ([]api.MediaLibraryView, error) {
	libs, err := a.jf.MediaLibraries(ctx, jfSess(auth))
	if err != nil {
		return nil, err
	}
	out := make([]api.MediaLibraryView, len(libs))
	for i, l := range libs {
		out[i] = projectMediaLibrary(l)
	}
	return out, nil
}

func (a mediaBackendAdapter) MediaCreateLibrary(ctx context.Context, auth api.MediaAuth, name, collectionType string, folders []api.MediaLibraryFolder) (api.MediaLibraryView, error) {
	in := jellyfinint.CreateLibraryInput{Name: name, CollectionType: collectionType}
	for _, f := range folders {
		in.Folders = append(in.Folders, jellyfinint.SharedFolderRef{
			ID: f.ID, MountPath: f.MountPath, AllowedPrincipals: f.AllowedPrincipals,
		})
	}
	lv, err := a.jf.MediaCreateLibrary(ctx, jfSess(auth), in)
	if err != nil {
		return api.MediaLibraryView{}, err
	}
	return projectMediaLibrary(lv), nil
}

func (a mediaBackendAdapter) MediaUpdateLibraryACL(ctx context.Context, auth api.MediaAuth, libraryUID string, allowedPrincipals []string) (api.MediaLibraryView, error) {
	lv, err := a.jf.MediaUpdateLibraryACL(ctx, jfSess(auth), libraryUID, allowedPrincipals)
	if err != nil {
		return api.MediaLibraryView{}, err
	}
	return projectMediaLibrary(lv), nil
}

func (a mediaBackendAdapter) MediaDeleteLibrary(ctx context.Context, auth api.MediaAuth, libraryUID string) error {
	return a.jf.MediaDeleteLibrary(ctx, jfSess(auth), libraryUID)
}

func (a mediaBackendAdapter) MediaScanLibrary(ctx context.Context, auth api.MediaAuth, libraryUID string) (api.MediaScanState, error) {
	st, err := a.jf.MediaScanLibrary(ctx, jfSess(auth))
	if err != nil {
		return api.MediaScanState{}, err
	}
	return api.MediaScanState{Running: st.Running, ProgressPercentage: st.ProgressPercentage}, nil
}

func (a mediaBackendAdapter) MediaItems(ctx context.Context, auth api.MediaAuth, f api.MediaItemsFilter) (api.MediaItemsPage, error) {
	page, err := a.jf.MediaItems(ctx, jfSess(auth), jellyfinint.ItemsQuery{
		ParentID:         f.ParentID,
		Recursive:        f.Recursive,
		IncludeItemTypes: f.IncludeItemTypes,
		SortBy:           f.SortBy,
		SortOrder:        f.SortOrder,
		StartIndex:       f.StartIndex,
		Limit:            f.Limit,
		SearchTerm:       f.SearchTerm,
		Genres:           f.Genres,
		Years:            f.Years,
		Filters:          f.Filters,
	})
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	items, err := a.projectMediaItemsWithImages(ctx, auth, page.Items, false)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: items, Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaItem(ctx context.Context, auth api.MediaAuth, itemID string) (api.MediaItemView, error) {
	it, err := a.jf.MediaItem(ctx, jfSess(auth), itemID)
	if err != nil {
		return api.MediaItemView{}, err
	}
	views, err := a.projectMediaItemsWithImages(ctx, auth, []jellyfinint.MediaItem{it}, true)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return views[0], nil
}

func (a mediaBackendAdapter) MediaSearch(ctx context.Context, auth api.MediaAuth, term string) ([]api.MediaItemView, error) {
	items, err := a.jf.MediaSearch(ctx, jfSess(auth), term)
	if err != nil {
		return nil, err
	}
	return a.projectMediaItemsWithImages(ctx, auth, items, false)
}

func (a mediaBackendAdapter) MediaSetFavorite(ctx context.Context, auth api.MediaAuth, itemID string, on bool) (bool, error) {
	return a.jf.MediaSetFavorite(ctx, jfSess(auth), itemID, on)
}

func (a mediaBackendAdapter) MediaSetPlayed(ctx context.Context, auth api.MediaAuth, itemID string, on bool) (bool, error) {
	return a.jf.MediaSetPlayed(ctx, jfSess(auth), itemID, on)
}

func (a mediaBackendAdapter) MediaPreparePlayback(ctx context.Context, auth api.MediaAuth, itemID string, req api.MediaPlaybackRequest) (api.MediaPlaybackPlan, error) {
	plan, err := a.jf.MediaPreparePlayback(ctx, jfSess(auth), itemID, projectPlaybackCapabilities(req), req.StartTimeTicks)
	if err != nil {
		return api.MediaPlaybackPlan{}, err
	}
	return api.MediaPlaybackPlan{
		PlaySessionID: plan.PlaySessionID,
		Method:        plan.Method,
		ResourceURL:   plan.ResourceURL,
		Container:     plan.Container,
		RuntimeTicks:  plan.RunTimeTicks,
	}, nil
}

// projectPlaybackCapabilities 是 api.MediaPlaybackRequest →
// jellyfinint.PlaybackCapabilities 的逐字段投影(naslo-w2uw:版本/轨道
// 选择参数逐字搬运;缺省零值同形——mediaSourceId 空串/索引 nil 指针,
// 集成面据此保持历史请求形状)。
func projectPlaybackCapabilities(req api.MediaPlaybackRequest) jellyfinint.PlaybackCapabilities {
	return jellyfinint.PlaybackCapabilities{
		Containers:          req.Containers,
		VideoCodecs:         req.VideoCodecs,
		AudioCodecs:         req.AudioCodecs,
		HLS:                 req.HLS,
		SubtitleFormats:     req.SubtitleFormats,
		MaxWidth:            req.MaxWidth,
		MaxHeight:           req.MaxHeight,
		MaxBitrate:          req.MaxBitrate,
		MaxAudioChannels:    req.MaxAudioChannels,
		MediaSourceID:       req.MediaSourceID,
		AudioStreamIndex:    req.AudioStreamIndex,
		SubtitleStreamIndex: req.SubtitleStreamIndex,
	}
}

func (a mediaBackendAdapter) MediaStartPlayback(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	return a.jf.MediaStartPlayback(ctx, jfSess(auth), projectPlayReport(itemID, r))
}

func (a mediaBackendAdapter) MediaPlaybackProgress(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	return a.jf.MediaPlaybackProgress(ctx, jfSess(auth), projectPlayReport(itemID, r))
}

func (a mediaBackendAdapter) MediaStopPlayback(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	return a.jf.MediaStopPlayback(ctx, jfSess(auth), projectPlayReport(itemID, r))
}

// ServeMediaResource 流式资源路由:网关每次请求重新校验会话绑定(§8.3),
// ticket 与上游路径都来自播放决策,本投影只递会话事实。
func (a mediaBackendAdapter) ServeMediaResource(w http.ResponseWriter, r *http.Request, auth api.MediaAuth, ticket string) error {
	return a.jf.Gateway().ServeResource(r.Context(), w, r, auth.SessionID, auth.PrincipalUID)
}

// --- 二期能力面投影(naslo-6xx.6.2):playlist/collection 写面与下载出口。
// 形状与基线投影同纪律:逐字段搬运,typed 拒绝逐字透传,零逻辑。

func (a mediaBackendAdapter) MediaCreatePlaylist(ctx context.Context, auth api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	it, err := a.jf.MediaCreatePlaylist(ctx, jfSess(auth), name, itemIDs)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaUpdatePlaylist(ctx context.Context, auth api.MediaAuth, playlistID, name string) (api.MediaItemView, error) {
	it, err := a.jf.MediaUpdatePlaylist(ctx, jfSess(auth), playlistID, name)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaDeletePlaylist(ctx context.Context, auth api.MediaAuth, playlistID string) error {
	return a.jf.MediaDeletePlaylist(ctx, jfSess(auth), playlistID)
}

func (a mediaBackendAdapter) MediaPlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string) (api.MediaItemsPage, error) {
	page, err := a.jf.MediaPlaylistItems(ctx, jfSess(auth), playlistID)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	items, err := a.projectMediaItemsWithImages(ctx, auth, page.Items, false)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: items, Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaAddPlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string, itemIDs []string) error {
	return a.jf.MediaAddPlaylistItems(ctx, jfSess(auth), playlistID, itemIDs)
}

func (a mediaBackendAdapter) MediaRemovePlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string, itemIDs []string) error {
	return a.jf.MediaRemovePlaylistItems(ctx, jfSess(auth), playlistID, itemIDs)
}

func (a mediaBackendAdapter) MediaCreateCollection(ctx context.Context, auth api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	it, err := a.jf.MediaCreateCollection(ctx, jfSess(auth), name, itemIDs)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaDeleteCollection(ctx context.Context, auth api.MediaAuth, collectionID string) error {
	return a.jf.MediaDeleteCollection(ctx, jfSess(auth), collectionID)
}

func (a mediaBackendAdapter) MediaAddCollectionItems(ctx context.Context, auth api.MediaAuth, collectionID string, itemIDs []string) error {
	return a.jf.MediaAddCollectionItems(ctx, jfSess(auth), collectionID, itemIDs)
}

func (a mediaBackendAdapter) MediaRemoveCollectionItems(ctx context.Context, auth api.MediaAuth, collectionID string, itemIDs []string) error {
	return a.jf.MediaRemoveCollectionItems(ctx, jfSess(auth), collectionID, itemIDs)
}

// MediaPrepareDownload 铸下载资源 ticket(§5.8 网关同机制):结论只携带
// 产品资源路由(/api/media/resources/{ticket}),上游 URL 与凭据不出网关
// ——域 DownloadTicket 逐字段搬运,越权 403 在取流时 typed 透传。
func (a mediaBackendAdapter) MediaPrepareDownload(ctx context.Context, auth api.MediaAuth, itemID string) (api.MediaDownloadPlan, error) {
	t, err := a.jf.MediaPrepareDownload(ctx, jfSess(auth), itemID)
	if err != nil {
		return api.MediaDownloadPlan{}, err
	}
	return api.MediaDownloadPlan{ID: t.ItemID, ResourceURL: t.ResourceURL}, nil
}

// --- Shows 族读面投影(naslo-6xx.35;playlist 二期能力面同款纪律:
// 逐字段搬运,typed 拒绝逐字透传,零逻辑)。---

// nextUpQueryFromFilter 是 api.MediaNextUpFilter → jellyfinint.NextUpQuery
// 的产品规则映射(面内钉死):seriesId 在场 = "这一部剧的下一集"(播放
// 收尾连播的查询),集成面据此排除 resumable——自然看完的一集不得作为
// 它自己的下一集回来(误连播比不连播更伤用户);全库 NextUp 行保持上游
// 默认(resumable 含,enableRewatching 默认 false)。
func nextUpQueryFromFilter(f api.MediaNextUpFilter) jellyfinint.NextUpQuery {
	q := jellyfinint.NextUpQuery{SeriesID: f.SeriesID, Limit: f.Limit}
	if f.SeriesID != "" {
		excludeResumable := false
		q.EnableResumable = &excludeResumable
	}
	return q
}

func (a mediaBackendAdapter) MediaNextUp(ctx context.Context, auth api.MediaAuth, f api.MediaNextUpFilter) (api.MediaItemsPage, error) {
	page, err := a.jf.MediaNextUp(ctx, jfSess(auth), nextUpQueryFromFilter(f))
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	items, err := a.projectMediaItemsWithImages(ctx, auth, page.Items, false)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: items, Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaSimilar(ctx context.Context, auth api.MediaAuth, itemID string) (api.MediaItemsPage, error) {
	items, err := a.jf.MediaSimilar(ctx, jfSess(auth), itemID)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	views, err := a.projectMediaItemsWithImages(ctx, auth, items, false)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: views, Total: len(views)}, nil
}

func (a mediaBackendAdapter) MediaSeasons(ctx context.Context, auth api.MediaAuth, seriesID string) (api.MediaItemsPage, error) {
	page, err := a.jf.MediaSeasons(ctx, jfSess(auth), seriesID)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	// 季行是文本行(名称/集数/未看数/进度),不签图片 ticket。
	return api.MediaItemsPage{Items: projectMediaItems(page.Items), Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaEpisodes(ctx context.Context, auth api.MediaAuth, seriesID, seasonID string) (api.MediaItemsPage, error) {
	page, err := a.jf.MediaEpisodes(ctx, jfSess(auth), seriesID, seasonID)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: projectMediaItems(page.Items), Total: page.TotalRecordCount}, nil
}

// projectPlayReport 是 api.MediaPlaybackReport → jellyfinint.PlayReport 的
// 逐字段投影(itemID 由路由提供,不在 wire 上)。
func projectPlayReport(itemID string, r api.MediaPlaybackReport) jellyfinint.PlayReport {
	return jellyfinint.PlayReport{
		ItemID:              itemID,
		PlaySessionID:       r.PlaySessionID,
		PositionTicks:       r.PositionTicks,
		IsPaused:            r.IsPaused,
		VolumeLevel:         r.VolumeLevel,
		AudioStreamIndex:    r.AudioStreamIndex,
		SubtitleStreamIndex: r.SubtitleStreamIndex,
		PlayMethod:          r.PlayMethod,
	}
}

// projectMediaItems 是批量条目投影(nil 保 nil,api 面 [] 化)。
func projectMediaItems(items []jellyfinint.MediaItem) []api.MediaItemView {
	if items == nil {
		return nil
	}
	out := make([]api.MediaItemView, len(items))
	for i, it := range items {
		out[i] = projectMediaItem(it)
	}
	return out
}

type mediaImageAssignment struct {
	itemIndex     int
	backdropIndex int // -1 = poster
}

// projectMediaItemsWithImages 把上游 ImageTags 映射为 Naslo 资源网关
// ticket。列表仅签 poster;详情额外签所有 Backdrop 索引。ImageTags 为空
// 时不创建 URL,避免无缓存键的陈旧浏览器缓存。
func (a mediaBackendAdapter) projectMediaItemsWithImages(ctx context.Context, auth api.MediaAuth, items []jellyfinint.MediaItem, includeBackdrops bool) ([]api.MediaItemView, error) {
	views := projectMediaItems(items)
	if len(items) == 0 {
		return views, nil
	}
	refs := make([]jellyfinint.ImageTicketRequest, 0, len(items))
	assignments := make([]mediaImageAssignment, 0, len(items))
	for itemIndex, item := range items {
		if ref, ok := mediaPosterImage(item); ok {
			refs = append(refs, ref)
			assignments = append(assignments, mediaImageAssignment{itemIndex: itemIndex, backdropIndex: -1})
		}
		if !includeBackdrops {
			continue
		}
		backdrops := item.BackdropImageTags
		backdropItemID := item.ID
		if !hasTaggedImage(backdrops) {
			backdrops = item.ParentBackdropImageTags
			backdropItemID = item.ParentBackdropItemID
		}
		outputIndex := 0
		for index, tag := range backdrops {
			if tag == "" || backdropItemID == "" {
				continue
			}
			imageIndex := index
			refs = append(refs, jellyfinint.ImageTicketRequest{ItemID: backdropItemID, Type: "Backdrop", Index: &imageIndex, Tag: tag})
			assignments = append(assignments, mediaImageAssignment{itemIndex: itemIndex, backdropIndex: outputIndex})
			outputIndex++
		}
	}
	if len(refs) == 0 {
		return views, nil
	}
	urls, err := a.jf.MediaImageTickets(ctx, jfSess(auth), refs)
	if err != nil {
		return nil, err
	}
	if len(urls) != len(assignments) {
		return nil, fmt.Errorf("jellyfin image ticket projection returned %d urls for %d images", len(urls), len(assignments))
	}
	for i, assignment := range assignments {
		if assignment.backdropIndex < 0 {
			views[assignment.itemIndex].PosterURL = urls[i]
			continue
		}
		for len(views[assignment.itemIndex].BackdropURLs) <= assignment.backdropIndex {
			views[assignment.itemIndex].BackdropURLs = append(views[assignment.itemIndex].BackdropURLs, "")
		}
		views[assignment.itemIndex].BackdropURLs[assignment.backdropIndex] = urls[i]
	}
	return views, nil
}

func hasTaggedImage(tags []string) bool {
	for _, tag := range tags {
		if tag != "" {
			return true
		}
	}
	return false
}

// mediaPosterImage follows the pinned Jellyfin Web 12.1 card fallback
// vocabulary: item Thumb, Banner/Disc/Logo, inherited Thumb, Primary, then
// Backdrop. Every branch requires the image tag supplied by that item DTO.
func mediaPosterImage(item jellyfinint.MediaItem) (jellyfinint.ImageTicketRequest, bool) {
	if item.ImageTags != nil {
		for _, imageType := range []string{"Thumb", "Banner", "Disc", "Logo"} {
			if tag := item.ImageTags[imageType]; tag != "" {
				return jellyfinint.ImageTicketRequest{ItemID: item.ID, Type: imageType, Tag: tag}, true
			}
		}
	}
	if item.ParentLogoItemID != "" && item.ParentLogoImageTag != "" {
		return jellyfinint.ImageTicketRequest{ItemID: item.ParentLogoItemID, Type: "Logo", Tag: item.ParentLogoImageTag}, true
	}
	if item.SeriesThumbImageTag != "" && item.SeriesID != "" {
		return jellyfinint.ImageTicketRequest{ItemID: item.SeriesID, Type: "Thumb", Tag: item.SeriesThumbImageTag}, true
	}
	if item.ParentThumbItemID != "" && item.ParentThumbImageTag != "" && item.MediaType != "Photo" {
		return jellyfinint.ImageTicketRequest{ItemID: item.ParentThumbItemID, Type: "Thumb", Tag: item.ParentThumbImageTag}, true
	}
	if item.ImageTags != nil && item.ImageTags["Primary"] != "" {
		return jellyfinint.ImageTicketRequest{ItemID: item.ID, Type: "Primary", Tag: item.ImageTags["Primary"]}, true
	}
	if item.SeriesPrimaryImageTag != "" && item.SeriesID != "" {
		return jellyfinint.ImageTicketRequest{ItemID: item.SeriesID, Type: "Primary", Tag: item.SeriesPrimaryImageTag}, true
	}
	if item.PrimaryImageTag != "" {
		itemID := item.PrimaryImageItemID
		if itemID == "" {
			itemID = item.ID
		}
		return jellyfinint.ImageTicketRequest{ItemID: itemID, Type: "Primary", Tag: item.PrimaryImageTag}, true
	}
	if item.ParentPrimaryImageTag != "" && item.ParentPrimaryImageItemID != "" {
		return jellyfinint.ImageTicketRequest{ItemID: item.ParentPrimaryImageItemID, Type: "Primary", Tag: item.ParentPrimaryImageTag}, true
	}
	for index, tag := range item.BackdropImageTags {
		if tag != "" {
			imageIndex := index
			return jellyfinint.ImageTicketRequest{ItemID: item.ID, Type: "Backdrop", Index: &imageIndex, Tag: tag}, true
		}
	}
	if item.ParentBackdropItemID != "" {
		for index, tag := range item.ParentBackdropImageTags {
			if tag != "" {
				imageIndex := index
				return jellyfinint.ImageTicketRequest{ItemID: item.ParentBackdropItemID, Type: "Backdrop", Index: &imageIndex, Tag: tag}, true
			}
		}
	}
	return jellyfinint.ImageTicketRequest{}, false
}

// projectMediaItem 是 jellyfinint.MediaItem → api.MediaItemView 的逐字段
// 投影(Path 是容器内管理面事实,不进客户端视图——api DTO 无该字段位)。
func projectMediaItem(it jellyfinint.MediaItem) api.MediaItemView {
	var streams []api.MediaStreamView
	for _, s := range it.Streams {
		streams = append(streams, api.MediaStreamView{
			Index:        s.Index,
			Type:         s.Type,
			Codec:        s.Codec,
			Language:     s.Language,
			DisplayTitle: s.DisplayTitle,
			Title:        s.Title,
			IsDefault:    s.IsDefault,
			IsExternal:   s.IsExternal,
			Channels:     s.Channels,
		})
	}
	// 版本清单(naslo-w2uw):缺席(nil)保持 nil——视图字段位 omitempty,
	// wire 与既有形状逐字节同形。
	var sources []api.MediaSourceView
	for _, src := range it.MediaSources {
		sources = append(sources, api.MediaSourceView{
			ID:           src.ID,
			Name:         src.Name,
			Container:    src.Container,
			RuntimeTicks: src.RunTimeTicks,
		})
	}
	return api.MediaItemView{
		ID:               it.ID,
		Name:             it.Name,
		Type:             it.Type,
		MediaType:        it.MediaType,
		ParentID:         it.ParentID,
		Year:             it.Year,
		RuntimeTicks:     it.RuntimeTicks,
		Container:        it.Container,
		IsFolder:         it.IsFolder,
		Played:           it.Played,
		IsFavorite:       it.IsFavorite,
		PlaybackPosition: it.PlaybackPosition,
		PlayedPercentage: it.PlayedPercentage,
		Streams:          streams,
		MediaSources:     sources,
		// Shows 族词汇(naslo-6xx.35;零值/nil 逐字透传——上游缺席的字段
		// 位在 wire 上省略,既有消费方零变化)。
		SeriesID:          it.SeriesID,
		SeriesName:        it.SeriesName,
		IndexNumber:       it.IndexNumber,
		ChildCount:        it.ChildCount,
		UnplayedItemCount: it.UnplayedItemCount,
	}
}

// projectMediaLibrary 是 jellyfinint.LibraryView → api.MediaLibraryView 的
// 逐字段投影(UpstreamID 是上游库 ItemId,不越集成边界)。
func projectMediaLibrary(l jellyfinint.LibraryView) api.MediaLibraryView {
	return api.MediaLibraryView{
		LibraryUID:        l.LibraryUID,
		Name:              l.Name,
		CollectionType:    l.CollectionType,
		MountPath:         l.MountPath,
		SharedFolders:     l.SharedFolders,
		AllowedPrincipals: l.AllowedPrincipals,
		RefreshStatus:     l.RefreshStatus,
		Drift:             l.Drift,
	}
}
