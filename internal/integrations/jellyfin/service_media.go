// service_media.go — 数据面/库管理/备份的 session 化编排包装:每个方法
// 从 naslo session 解析完整上下文(§2.1),绝不接受请求方携带的后端身
// 份;上游错误 typed 透传(§9),无自动重试。
package jellyfin

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// HomeView 是 Media Home 的聚合读面(§7.1:聚合首页由 nasd 完成;
// 继续观看/最近添加以 Jellyfin 状态为事实来源,§5.9)。
type HomeView struct {
	Libraries []MediaItem `json:"libraries"`
	Resume    []MediaItem `json:"resume"`
	Latest    []MediaItem `json:"latest"`
}

// MediaHome 聚合 §5.6 的三读面。
func (s *Service) MediaHome(ctx context.Context, auth SessionAuth) (HomeView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return HomeView{}, err
	}
	libs, err := sc.user.UserViews(ctx, sc.mapping.BackendUserID)
	if err != nil {
		return HomeView{}, err
	}
	resume, err := sc.user.Resume(ctx, sc.mapping.BackendUserID, 12)
	if err != nil {
		return HomeView{}, err
	}
	latest, err := sc.user.Latest(ctx, sc.mapping.BackendUserID, 12)
	if err != nil {
		return HomeView{}, err
	}
	return HomeView{Libraries: libs, Resume: resume, Latest: latest}, nil
}

// MediaImageTickets 为一次媒体投影批量签发图片 ticket。调用端只能传入
// 从同一 session 可见条目读取到的 ImageTags;sessionContext 在签发前
// 复验主体/实例绑定,每个 ticket 仍由 gateway 在取流时再次校验 session。
func (s *Service) MediaImageTickets(ctx context.Context, auth SessionAuth, images []ImageTicketRequest) ([]string, error) {
	if len(images) == 0 {
		return []string{}, nil
	}
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	urls := make([]string, len(images))
	for i, image := range images {
		urls[i], err = s.gw.IssueImageTicket(sc, image)
		if err != nil {
			return nil, err
		}
	}
	return urls, nil
}

// LibraryView 是库的产品事实(绑定 + 上游观察;drift 在 observed 短缺
// 时如实呈现)。
type LibraryView struct {
	LibraryUID        string   `json:"libraryUid"`
	Name              string   `json:"name"`
	CollectionType    string   `json:"collectionType"`
	MountPath         string   `json:"mountPath"`
	SharedFolders     []string `json:"sharedFolders"`
	AllowedPrincipals []string `json:"allowedPrincipals"`
	UpstreamID        string   `json:"upstreamId"`
	// RefreshStatus 是上游的库刷新状态观察(Idle/Running/...)。
	RefreshStatus string `json:"refreshStatus"`
	// Drift 指上游观察与绑定不一致(库被外部改动)。
	Drift string `json:"drift,omitempty"`
}

// MediaLibraries 列出库绑定并对上游观察(§4.4:观察 → 比对 → 呈现,
// 不自动覆盖)。
func (s *Service) MediaLibraries(ctx context.Context, auth SessionAuth) ([]LibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return nil, err
	}
	bindings, err := s.store.ListLibraryBindings(ctx, sc.binding.AppInstanceUID)
	if err != nil {
		return nil, err
	}
	upstream, err := s.upstreamLibraries(ctx, sc)
	if err != nil {
		return nil, err // 观察失败是 typed 事实,不静默降级(原则 1/5)
	}
	observed := map[string]virtualFolder{}
	for _, vf := range upstream {
		observed[vf.ItemID] = vf
	}

	out := make([]LibraryView, 0, len(bindings))
	for _, b := range bindings {
		lv := LibraryView{
			LibraryUID: b.LibraryUID, Name: b.JellyfinName, CollectionType: b.CollectionType,
			MountPath: b.MountPath, SharedFolders: b.SharedFolders, AllowedPrincipals: b.AllowedPrincipals,
			UpstreamID: b.JellyfinLibraryID,
		}
		if vf, ok := observed[b.JellyfinLibraryID]; ok {
			lv.RefreshStatus = vf.RefreshStatus
			// 漂移比对是全路径集(§5.5 多 SF 挂载:一个库可含多个挂载路
			// 径;只比首路径会把多文件夹库误报成 Changed)。
			if vf.Name != b.JellyfinName || !sameStrings(vf.Locations, b.MountPaths) {
				lv.Drift = "changed"
			}
		} else {
			lv.Drift = "missing"
		}
		out = append(out, lv)
	}
	return out, nil
}

// upstreamLibraries 经控制面读上游库清单(观察面,控制面凭据)。
func (s *Service) upstreamLibraries(ctx context.Context, sc sessionContext) ([]virtualFolder, error) {
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return nil, err
	}
	return ctl.ListLibraries(ctx)
}

// CreateLibraryInput 是产品建库请求(§5.5;§5.5.1 一致性在 Plan 步执
// 行——单一 spec 内多文件夹主体集必须一致)。
type CreateLibraryInput struct {
	Name           string
	CollectionType string
	Folders        []SharedFolderRef
}

// MediaCreateLibrary 建库:Plan(§5.5.1)→ 上游创建(写读回)→ 绑定
// 落库(读回)→ 全部映射用户策略同步(EnabledFolders 授权真实写入)。
func (s *Service) MediaCreateLibrary(ctx context.Context, auth SessionAuth, in CreateLibraryInput) (LibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return LibraryView{}, err
	}
	planned, err := PlanLibraries([]LibrarySpec{{Name: in.Name, CollectionType: in.CollectionType, Folders: in.Folders}})
	if err != nil {
		return LibraryView{}, err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return LibraryView{}, err
	}
	vf, err := ctl.CreateLibrary(ctx, planned[0])
	if err != nil {
		return LibraryView{}, err
	}

	principals := append([]string(nil), in.Folders[0].AllowedPrincipals...)
	paths := make([]string, 0, len(in.Folders))
	for _, f := range in.Folders {
		paths = append(paths, f.MountPath)
	}
	b, err := s.store.PutLibraryBinding(ctx, LibraryBinding{
		AppInstanceUID:    sc.binding.AppInstanceUID,
		LibraryUID:        ids.NewUID("lib-"),
		JellyfinLibraryID: vf.ItemID,
		JellyfinName:      vf.Name,
		CollectionType:    vf.CollectionType,
		MountPath:         paths[0],
		MountPaths:        paths,
		SharedFolders:     sharedFolderIDs(in.Folders),
		AllowedPrincipals: principals,
		UpdatedAt:         nowStamp(s.now()),
	})
	if err != nil {
		return LibraryView{}, err
	}
	if err := s.SyncAllPolicies(ctx, sc.binding.AppInstanceUID); err != nil {
		return LibraryView{}, err
	}
	return LibraryView{
		LibraryUID: b.LibraryUID, Name: b.JellyfinName, CollectionType: b.CollectionType,
		MountPath: b.MountPath, SharedFolders: b.SharedFolders, AllowedPrincipals: b.AllowedPrincipals,
		UpstreamID: b.JellyfinLibraryID, RefreshStatus: vf.RefreshStatus,
	}, nil
}

// MediaUpdateLibraryACL 更新一个库的主体授权(§5.5.1:绑定行的
// AllowedPrincipals 是授权事实源;UserPolicy.EnabledFolders 随后真实写
// 入——改的是绑定行,策略同步让上游与它一致,不直接改上游)。返回更新
// 后读回的库视图(写后必观察)。
func (s *Service) MediaUpdateLibraryACL(ctx context.Context, auth SessionAuth, libraryUID string, allowedPrincipals []string) (LibraryView, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return LibraryView{}, err
	}
	b, err := s.store.GetLibraryBinding(ctx, sc.binding.AppInstanceUID, libraryUID)
	if err != nil {
		return LibraryView{}, err
	}
	b.AllowedPrincipals = append([]string(nil), allowedPrincipals...)
	nb, err := s.store.PutLibraryBinding(ctx, b)
	if err != nil {
		return LibraryView{}, err
	}
	if err := s.SyncAllPolicies(ctx, sc.binding.AppInstanceUID); err != nil {
		return LibraryView{}, err
	}
	return LibraryView{
		LibraryUID: nb.LibraryUID, Name: nb.JellyfinName, CollectionType: nb.CollectionType,
		MountPath: nb.MountPath, SharedFolders: nb.SharedFolders, AllowedPrincipals: nb.AllowedPrincipals,
		UpstreamID: nb.JellyfinLibraryID,
	}, nil
}

// MediaDeleteLibrary 删库:上游删除(读回缺席)→ 摘绑定 → 策略同步。
// 不触碰媒体文件(§5.5:删除资源 ≠ 删除数据;挂载只读)。
func (s *Service) MediaDeleteLibrary(ctx context.Context, auth SessionAuth, libraryUID string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	b, err := s.store.GetLibraryBinding(ctx, sc.binding.AppInstanceUID, libraryUID)
	if err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return err
	}
	if err := ctl.DeleteLibrary(ctx, b.JellyfinName); err != nil {
		return err
	}
	if err := s.store.DeleteLibraryBinding(ctx, sc.binding.AppInstanceUID, libraryUID); err != nil {
		return err
	}
	return s.SyncAllPolicies(ctx, sc.binding.AppInstanceUID)
}

// MediaScanLibrary 启动一次扫描并立刻观察任务状态(§5.5:204 不是完
// 成;返回观察到的任务事实)。
func (s *Service) MediaScanLibrary(ctx context.Context, auth SessionAuth) (ScanState, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return ScanState{}, err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return ScanState{}, err
	}
	if err := ctl.RefreshLibrary(ctx); err != nil {
		return ScanState{}, err
	}
	return ctl.ScanStatus(ctx)
}

// MediaScanStatus observes the instance-wide "Scan Media Library" task
// without enqueueing another scan. Jellyfin 12.1.0 exposes no per-library
// scan status endpoint.
func (s *Service) MediaScanStatus(ctx context.Context, auth SessionAuth) (ScanState, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return ScanState{}, err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return ScanState{}, err
	}
	return ctl.ScanStatus(ctx)
}

// SyncAllPolicies 同步实例内全部映射用户的 §5.3 策略(库变化后的授权
// 一致性;用户媒体权限必须真正写入 UserPolicy,§5.3 逐字)。
func (s *Service) SyncAllPolicies(ctx context.Context, appInstanceUID string) error {
	mappings, err := s.store.ListUserMappings(ctx, appInstanceUID)
	if err != nil {
		return err
	}
	for _, m := range mappings {
		if err := s.SyncUserPolicy(ctx, appInstanceUID, m.PrincipalUID); err != nil {
			return err
		}
	}
	return nil
}

func sharedFolderIDs(folders []SharedFolderRef) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		out = append(out, f.ID)
	}
	return out
}

// MediaItems 列表/筛选(§5.6 映射面;上游 DTO 已在包边界内投影)。
func (s *Service) MediaItems(ctx context.Context, auth SessionAuth, q ItemsQuery) (itemsPage, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return itemsPage{}, err
	}
	// The Media Home exposes Naslo's stable library UID, while Jellyfin's
	// /Items ParentId requires its upstream CollectionFolder UUID. Resolve
	// only the product library ID here; child folder/item IDs remain upstream
	// IDs and pass through unchanged.
	if strings.HasPrefix(q.ParentID, "lib-") {
		binding, err := s.store.GetLibraryBinding(ctx, sc.binding.AppInstanceUID, q.ParentID)
		if err != nil {
			return itemsPage{}, err
		}
		q.ParentID = binding.JellyfinLibraryID
	}
	return sc.user.Items(ctx, sc.mapping.BackendUserID, q)
}

// MediaItem 单项详情。
func (s *Service) MediaItem(ctx context.Context, auth SessionAuth, itemID string) (MediaItem, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return MediaItem{}, err
	}
	return sc.user.Item(ctx, sc.mapping.BackendUserID, itemID)
}

// MediaSearch 搜索(§5.6 searchTerm)。
func (s *Service) MediaSearch(ctx context.Context, auth SessionAuth, term string) ([]MediaItem, error) {
	page, err := s.MediaItems(ctx, auth, ItemsQuery{Recursive: true, SearchTerm: term, Limit: intp(20)})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// MediaSetFavorite / MediaSetPlayed 收藏与已看(读回验证在客户端方法
// 内;不一致 typed 上抛)。
func (s *Service) MediaSetFavorite(ctx context.Context, auth SessionAuth, itemID string, on bool) (bool, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return false, err
	}
	return sc.user.SetFavorite(ctx, sc.mapping.BackendUserID, itemID, on)
}

func (s *Service) MediaSetPlayed(ctx context.Context, auth SessionAuth, itemID string, on bool) (bool, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return false, err
	}
	return sc.user.SetPlayed(ctx, sc.mapping.BackendUserID, itemID, on)
}

// PlaybackPlan 是播放准备的产品结论(客户端只见 ticket URL;§5.8:
// 浏览器不拿 Jellyfin token,也不直接访问 Jellyfin URL)。
type PlaybackPlan struct {
	PlaySessionID string `json:"playSessionId"`
	Method        string `json:"method"`
	// ResourceURL 是产品资源路由(根播放资源/播放清单),不是上游 URL。
	ResourceURL  string `json:"resourceUrl"`
	Container    string `json:"container,omitempty"`
	RunTimeTicks *int64 `json:"runtimeTicks,omitempty"`
}

// MediaPreparePlayback 执行 §5.7 + §5.8:PlaybackInfo(server 侧
// DeviceProfile)→ 决策 → 网关根 ticket。上游 URL 与用户 token 永不出
// 现在结论里。
func (s *Service) MediaPreparePlayback(ctx context.Context, auth SessionAuth, itemID string, caps PlaybackCapabilities, startTimeTicks int64) (PlaybackPlan, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return PlaybackPlan{}, err
	}
	dec, err := sc.user.PreparePlayback(ctx, sc.mapping.BackendUserID, itemID, caps, startTimeTicks)
	if err != nil {
		return PlaybackPlan{}, err
	}
	ticket, err := s.gw.IssueTicket(dec, auth.SessionID, sc.binding.PrincipalUID, sc.binding.AppInstanceUID, sc.binding.BackendSessionRef)
	if err != nil {
		return PlaybackPlan{}, err
	}
	return PlaybackPlan{
		PlaySessionID: dec.PlaySessionID,
		Method:        dec.Method,
		ResourceURL:   s.gw.prefix + ticket,
		Container:     dec.Container,
		RunTimeTicks:  dec.RunTimeTicks,
	}, nil
}

// MediaStartPlayback / MediaPlaybackProgress / MediaStopPlayback 是
// §5.9 三事件(该 session 的后端 session 上报)。
func (s *Service) MediaStartPlayback(ctx context.Context, auth SessionAuth, r PlayReport) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.ReportPlaybackStart(ctx, r)
}

func (s *Service) MediaPlaybackProgress(ctx context.Context, auth SessionAuth, r PlayReport) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.ReportPlaybackProgress(ctx, r)
}

func (s *Service) MediaStopPlayback(ctx context.Context, auth SessionAuth, r PlayReport) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.ReportPlaybackStopped(ctx, r)
}

// BackupCreate / BackupList / BackupManifest / BackupRestore 是 §5.11
// 的控制面动词(管理 key;产品路由面属管理界面的后续接线,§5.12 的
// 路由清单不含备份——本面供 apps/管理装配消费)。
func (s *Service) BackupCreate(ctx context.Context, auth SessionAuth) (BackupEntry, error) {
	ctl, _, err := s.controlEndpointFor(ctx)
	if err != nil {
		return BackupEntry{}, err
	}
	return ctl.CreateBackup(ctx)
}

func (s *Service) BackupList(ctx context.Context, auth SessionAuth) ([]BackupEntry, error) {
	ctl, _, err := s.controlEndpointFor(ctx)
	if err != nil {
		return nil, err
	}
	return ctl.ListBackups(ctx)
}

func (s *Service) BackupManifest(ctx context.Context, auth SessionAuth, path string) (BackupEntry, error) {
	ctl, _, err := s.controlEndpointFor(ctx)
	if err != nil {
		return BackupEntry{}, err
	}
	return ctl.BackupManifest(ctx, path)
}

// BackupRestore 触发应用级恢复(§5.11:上游接受后服务端重启;恢复结
// 局的证据是恢复后重验,不是这里的响应)。返回重验结果或 typed 的
// "重启中"事实。备份文件名从 path 尾段取(实测 Restore 收
// ArchiveFileName)。
func (s *Service) BackupRestore(ctx context.Context, auth SessionAuth, path string) (InstanceState, error) {
	ctl, st, err := s.controlEndpointFor(ctx)
	if err != nil {
		return InstanceState{}, err
	}
	archive := path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		archive = path[i+1:]
	}
	if err := ctl.RestoreBackup(ctx, archive); err != nil {
		return InstanceState{}, err
	}
	// 恢复会使上游重启:立刻重验,重验失败 = "已接受,待实例回来后重
	// 验"(OPERATION_UNCERTAIN + operation_uncertain 词,三态纪律;调用
	// 方轮询 VerifyInstance,不盲重试)。
	if _, err := s.VerifyInstance(ctx, st.AppInstanceUID); err != nil {
		return InstanceState{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted the restore and is restarting; re-verification pending: %v", err),
			"appInstanceUID", st.AppInstanceUID)
	}
	return s.store.GetInstance(ctx, st.AppInstanceUID)
}

func intp(n int) *int { return &n }
