//go:build linux

package main

// media_adapter.go — jellyfinint.Service ↔ api.Media* DTO 的逐字段投影
// (naslo-6xx.6.2;形状 = cmd/nasd/media_wiring.go 的 mediaBackendAdapter
// 同款 + 二期能力面。包 main 不可 import,harness 侧重写;零逻辑投影,
// typed 拒绝逐字透传,上游 DTO 不越集成边界——api/media.go 头注)。
//
// 与生产适配器的两个有意差异:harness 实现二期能力面(MediaCollections
// Backend + MediaEgressBackend)——本票就是这些面的落票,生产装配的接线
// 属 cmd/nasd 收口票(能力面缺席时 api 层 typed NOT_IMPLEMENTED,见
// media.go 装配交接);以及绑定键折算在适配器入口就地完成(下注)。
//
// 绑定键折算(naslo-30m5 词形纪律,naslo-9inv 收口):集成绑定表主键
// session_id 只存哈希形态 auth.TokenHashHex(原始 naslo session token),
// 原始 token 从不落库。生产侧折算点在供给装饰器方法边界
// (cmd/nasd/integration_sessions.go integSessKeyedMediaAuth);e2e 走裸
// 装配不经装饰器,api 门把 cookie 原值放进 MediaAuth.SessionID
// (internal/api/media.go guard),故折算点 = 本适配器的每个**入口方法**
// ——mediaKeyedAuth 就地折算后整条下探链(adapter→service→store)只见
// 哈希形态,与供给腿(media.go grantSession,同折)落库的哈希键同词。
// 折算每值恰好一次:入口折一次,沿途不重折(重折 = 哈希的哈希,查找
// 永远漏配)。参数名 auth 遮蔽 auth 包,故经包级 helper 而非就地调用。

import (
	"context"
	"net/http"

	"naslo/internal/api"
	"naslo/internal/domain/identity/auth"
	jellyfinint "naslo/internal/integrations/jellyfin"
)

// mediaBackendAdapter 在 jellyfinint.Service 之上实现基线面 + 二期能力面。
type mediaBackendAdapter struct {
	jf *jellyfinint.Service
}

// mediaKeyedAuth 把 guard 递来的原始会话 cookie 值就地折算为绑定链持久
// 化键:SessionID ← auth.TokenHashHex(SessionID)(与生产
// integSessKeyedMediaAuth 同形、各自实现——包 main 不可 import;生产侧
// media/photos 各持一份折算器、不共享抽象,同款裁决)。
func mediaKeyedAuth(ma *api.MediaAuth) {
	ma.SessionID = auth.TokenHashHex(ma.SessionID)
}

// --- 基线 MediaBackend(与生产 media_wiring.go 逐字段同形)--------------

// e2eMediaSess 把(已折算绑定键的)会话事实投影给 jellyfin 数据面
// (naslo-b7nf:PrincipalUID 参与绑定行主体交叉校验)。
func e2eMediaSess(auth api.MediaAuth) jellyfinint.SessionAuth {
	return jellyfinint.SessionAuth{SessionID: auth.SessionID, PrincipalUID: auth.PrincipalUID}
}

// e2eProvisionSess 是供给腿自建会话的会话事实(绑定行由上方
// EstablishSession 以同主体写入)。
func e2eProvisionSess() jellyfinint.SessionAuth {
	return jellyfinint.SessionAuth{SessionID: e2eProvisionSession, PrincipalUID: e2eProvisionPrincipal}
}

func (a mediaBackendAdapter) MediaHome(ctx context.Context, auth api.MediaAuth) (api.MediaHomeView, error) {
	mediaKeyedAuth(&auth)
	home, err := a.jf.MediaHome(ctx, e2eMediaSess(auth))
	if err != nil {
		return api.MediaHomeView{}, err
	}
	return api.MediaHomeView{
		Libraries: projectMediaItems(home.Libraries),
		Resume:    projectMediaItems(home.Resume),
		Latest:    projectMediaItems(home.Latest),
	}, nil
}

func (a mediaBackendAdapter) MediaLibraries(ctx context.Context, auth api.MediaAuth) ([]api.MediaLibraryView, error) {
	mediaKeyedAuth(&auth)
	libs, err := a.jf.MediaLibraries(ctx, e2eMediaSess(auth))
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
	mediaKeyedAuth(&auth)
	in := jellyfinint.CreateLibraryInput{Name: name, CollectionType: collectionType}
	for _, f := range folders {
		in.Folders = append(in.Folders, jellyfinint.SharedFolderRef{
			ID: f.ID, MountPath: f.MountPath, AllowedPrincipals: f.AllowedPrincipals,
		})
	}
	lv, err := a.jf.MediaCreateLibrary(ctx, e2eMediaSess(auth), in)
	if err != nil {
		return api.MediaLibraryView{}, err
	}
	return projectMediaLibrary(lv), nil
}

func (a mediaBackendAdapter) MediaUpdateLibraryACL(ctx context.Context, auth api.MediaAuth, libraryUID string, allowedPrincipals []string) (api.MediaLibraryView, error) {
	mediaKeyedAuth(&auth)
	lv, err := a.jf.MediaUpdateLibraryACL(ctx, e2eMediaSess(auth), libraryUID, allowedPrincipals)
	if err != nil {
		return api.MediaLibraryView{}, err
	}
	return projectMediaLibrary(lv), nil
}

func (a mediaBackendAdapter) MediaDeleteLibrary(ctx context.Context, auth api.MediaAuth, libraryUID string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaDeleteLibrary(ctx, e2eMediaSess(auth), libraryUID)
}

func (a mediaBackendAdapter) MediaScanLibrary(ctx context.Context, auth api.MediaAuth, libraryUID string) (api.MediaScanState, error) {
	mediaKeyedAuth(&auth)
	st, err := a.jf.MediaScanLibrary(ctx, e2eMediaSess(auth))
	if err != nil {
		return api.MediaScanState{}, err
	}
	return api.MediaScanState{Running: st.Running, ProgressPercentage: st.ProgressPercentage}, nil
}

func (a mediaBackendAdapter) MediaScanStatus(ctx context.Context, auth api.MediaAuth) (api.MediaScanState, error) {
	mediaKeyedAuth(&auth)
	st, err := a.jf.MediaScanStatus(ctx, e2eMediaSess(auth))
	if err != nil {
		return api.MediaScanState{}, err
	}
	return api.MediaScanState{Running: st.Running, ProgressPercentage: st.ProgressPercentage}, nil
}

func (a mediaBackendAdapter) MediaItems(ctx context.Context, auth api.MediaAuth, f api.MediaItemsFilter) (api.MediaItemsPage, error) {
	mediaKeyedAuth(&auth)
	page, err := a.jf.MediaItems(ctx, e2eMediaSess(auth), jellyfinint.ItemsQuery{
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
	return api.MediaItemsPage{Items: projectMediaItems(page.Items), Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaItem(ctx context.Context, auth api.MediaAuth, itemID string) (api.MediaItemView, error) {
	mediaKeyedAuth(&auth)
	it, err := a.jf.MediaItem(ctx, e2eMediaSess(auth), itemID)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaSearch(ctx context.Context, auth api.MediaAuth, term string) ([]api.MediaItemView, error) {
	mediaKeyedAuth(&auth)
	items, err := a.jf.MediaSearch(ctx, e2eMediaSess(auth), term)
	if err != nil {
		return nil, err
	}
	return projectMediaItems(items), nil
}

func (a mediaBackendAdapter) MediaSetFavorite(ctx context.Context, auth api.MediaAuth, itemID string, on bool) (bool, error) {
	mediaKeyedAuth(&auth)
	return a.jf.MediaSetFavorite(ctx, e2eMediaSess(auth), itemID, on)
}

func (a mediaBackendAdapter) MediaSetPlayed(ctx context.Context, auth api.MediaAuth, itemID string, on bool) (bool, error) {
	mediaKeyedAuth(&auth)
	return a.jf.MediaSetPlayed(ctx, e2eMediaSess(auth), itemID, on)
}

func (a mediaBackendAdapter) MediaPreparePlayback(ctx context.Context, auth api.MediaAuth, itemID string, req api.MediaPlaybackRequest) (api.MediaPlaybackPlan, error) {
	mediaKeyedAuth(&auth)
	plan, err := a.jf.MediaPreparePlayback(ctx, e2eMediaSess(auth), itemID, jellyfinint.PlaybackCapabilities{
		Containers:       req.Containers,
		VideoCodecs:      req.VideoCodecs,
		AudioCodecs:      req.AudioCodecs,
		HLS:              req.HLS,
		SubtitleFormats:  req.SubtitleFormats,
		MaxWidth:         req.MaxWidth,
		MaxHeight:        req.MaxHeight,
		MaxBitrate:       req.MaxBitrate,
		MaxAudioChannels: req.MaxAudioChannels,
	}, req.StartTimeTicks)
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

func (a mediaBackendAdapter) MediaStartPlayback(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaStartPlayback(ctx, e2eMediaSess(auth), projectPlayReport(itemID, r))
}

func (a mediaBackendAdapter) MediaPlaybackProgress(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaPlaybackProgress(ctx, e2eMediaSess(auth), projectPlayReport(itemID, r))
}

func (a mediaBackendAdapter) MediaStopPlayback(ctx context.Context, auth api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaStopPlayback(ctx, e2eMediaSess(auth), projectPlayReport(itemID, r))
}

// ServeMediaResource 流式资源路由:网关每次请求重新校验会话绑定(§8.3)。
func (a mediaBackendAdapter) ServeMediaResource(w http.ResponseWriter, r *http.Request, auth api.MediaAuth, ticket string) error {
	mediaKeyedAuth(&auth)
	return a.jf.Gateway().ServeResource(r.Context(), w, r, auth.SessionID, auth.PrincipalUID)
}

// --- 二期能力面(naslo-6xx.6.2)------------------------------------------

// MediaCreatePlaylist 建 playlist(用户面动词;上游权限真实执行)。
func (a mediaBackendAdapter) MediaCreatePlaylist(ctx context.Context, auth api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	mediaKeyedAuth(&auth)
	it, err := a.jf.MediaCreatePlaylist(ctx, e2eMediaSess(auth), name, itemIDs)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaUpdatePlaylist(ctx context.Context, auth api.MediaAuth, playlistID, name string) (api.MediaItemView, error) {
	mediaKeyedAuth(&auth)
	it, err := a.jf.MediaUpdatePlaylist(ctx, e2eMediaSess(auth), playlistID, name)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaDeletePlaylist(ctx context.Context, auth api.MediaAuth, playlistID string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaDeletePlaylist(ctx, e2eMediaSess(auth), playlistID)
}

func (a mediaBackendAdapter) MediaPlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string) (api.MediaItemsPage, error) {
	mediaKeyedAuth(&auth)
	page, err := a.jf.MediaPlaylistItems(ctx, e2eMediaSess(auth), playlistID)
	if err != nil {
		return api.MediaItemsPage{}, err
	}
	return api.MediaItemsPage{Items: projectMediaItems(page.Items), Total: page.TotalRecordCount}, nil
}

func (a mediaBackendAdapter) MediaAddPlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string, itemIDs []string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaAddPlaylistItems(ctx, e2eMediaSess(auth), playlistID, itemIDs)
}

func (a mediaBackendAdapter) MediaRemovePlaylistItems(ctx context.Context, auth api.MediaAuth, playlistID string, itemIDs []string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaRemovePlaylistItems(ctx, e2eMediaSess(auth), playlistID, itemIDs)
}

// MediaCreateCollection 建合集(上游是管理动词——控制面编排事实在集成
// 面内,本投影不区分)。
func (a mediaBackendAdapter) MediaCreateCollection(ctx context.Context, auth api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	mediaKeyedAuth(&auth)
	it, err := a.jf.MediaCreateCollection(ctx, e2eMediaSess(auth), name, itemIDs)
	if err != nil {
		return api.MediaItemView{}, err
	}
	return projectMediaItem(it), nil
}

func (a mediaBackendAdapter) MediaDeleteCollection(ctx context.Context, auth api.MediaAuth, collectionID string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaDeleteCollection(ctx, e2eMediaSess(auth), collectionID)
}

func (a mediaBackendAdapter) MediaAddCollectionItems(ctx context.Context, auth api.MediaAuth, collectionID string, itemIDs []string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaAddCollectionItems(ctx, e2eMediaSess(auth), collectionID, itemIDs)
}

func (a mediaBackendAdapter) MediaRemoveCollectionItems(ctx context.Context, auth api.MediaAuth, collectionID string, itemIDs []string) error {
	mediaKeyedAuth(&auth)
	return a.jf.MediaRemoveCollectionItems(ctx, e2eMediaSess(auth), collectionID, itemIDs)
}

// MediaPrepareDownload 下载出口:铸 §5.8 同机制 ticket;结论只携带产品
// 资源路由(上游 URL 与凭据永不出现在结论里)。
func (a mediaBackendAdapter) MediaPrepareDownload(ctx context.Context, auth api.MediaAuth, itemID string) (api.MediaDownloadPlan, error) {
	mediaKeyedAuth(&auth)
	tk, err := a.jf.MediaPrepareDownload(ctx, e2eMediaSess(auth), itemID)
	if err != nil {
		return api.MediaDownloadPlan{}, err
	}
	return api.MediaDownloadPlan{ID: tk.ItemID, ResourceURL: tk.ResourceURL}, nil
}

// --- 投影(与生产 media_wiring.go 同形;Streams 是二期增量字段)---------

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
	// Path 是容器内管理面事实,不进客户端视图(api DTO 无该字段位)。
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
	}
}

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
