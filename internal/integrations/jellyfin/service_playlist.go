// service_playlist.go — playlist/collection 写面与下载出口的 session 化
// 编排(naslo-6xx.6.2):每个方法从 naslo session 解析完整上下文(§2.1),
// 不接受请求方携带的后端身份;上游错误 typed 透传(§9),无自动重试。
//
// 会话编排事实(实测钉死,见 playlist.go 头注):playlist 是用户面数据
// (映射用户的 Jellyfin session 动词);collection(BoxSet)是管理动词
// (普通用户上游 403)——本服务按上游真实权限面分流:playlist 走
// sc.user,collection 走控制面(管理 key),与媒体库管理(MediaCreate
// Library)同裁决。上游对越权面的拒绝 typed 透传,绝不换凭据重试。
//
// collection 属主门(naslo-au18):管理 key 请求上游不做属主校验,12.1
// BoxSet 也没有创建者面(对照 Immich album members 的 owner 角色),越
// 权面因此由 naslo 补:CreateCollection 在 naslo 侧登记属主
// (store.CollectionOwnership),delete/add/remove 写动词先断言当前
// session 的映射用户与登记属主一致,不匹配或未登记 = typed
// PERMISSION_DENIED,零上游副作用。
//
// 下载出口(§5.6+§5.8):复用播放资源网关的 ticket 机制——铸一张绑定
// /Items/{id}/Download 的资源 ticket,结论只携带产品资源路由;上游
// EnableContentDownloading=false 的越权 403 在客户端取流时 typed 透传
// (权限真实执行点在上游 UserPolicy,§5.3)。
package jellyfin

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
)

// MediaCreatePlaylist 建 playlist(用户面动词)并读回投影。
func (s *Service) MediaCreatePlaylist(ctx context.Context, auth SessionAuth, name string, itemIDs []string) (MediaItem, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return MediaItem{}, err
	}
	id, err := sc.user.CreatePlaylist(ctx, sc.mapping.BackendUserID, name, itemIDs)
	if err != nil {
		return MediaItem{}, err
	}
	// CreatePlaylist 内部已做类型读回;这里取完整产品投影。
	return sc.user.Item(ctx, sc.mapping.BackendUserID, id)
}

// MediaUpdatePlaylist 改 playlist 名(用户面动词;写后读回在端点内)。
func (s *Service) MediaUpdatePlaylist(ctx context.Context, auth SessionAuth, playlistID, name string) (MediaItem, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return MediaItem{}, err
	}
	if err := sc.user.RenamePlaylist(ctx, sc.mapping.BackendUserID, playlistID, name); err != nil {
		return MediaItem{}, err
	}
	return sc.user.Item(ctx, sc.mapping.BackendUserID, playlistID)
}

// MediaDeletePlaylist 删 playlist(读回缺席在端点内)。
func (s *Service) MediaDeletePlaylist(ctx context.Context, auth SessionAuth, playlistID string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.DeletePlaylist(ctx, sc.mapping.BackendUserID, playlistID)
}

// MediaPlaylistItems 读 playlist 条目面。
func (s *Service) MediaPlaylistItems(ctx context.Context, auth SessionAuth, playlistID string) (itemsPage, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return itemsPage{}, err
	}
	return sc.user.PlaylistItems(ctx, sc.mapping.BackendUserID, playlistID)
}

// MediaAddPlaylistItems / MediaRemovePlaylistItems 增删条目(读回验证在
// 端点内)。
func (s *Service) MediaAddPlaylistItems(ctx context.Context, auth SessionAuth, playlistID string, itemIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.AddPlaylistItems(ctx, sc.mapping.BackendUserID, playlistID, itemIDs)
}

func (s *Service) MediaRemovePlaylistItems(ctx context.Context, auth SessionAuth, playlistID string, itemIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	return sc.user.RemovePlaylistItems(ctx, sc.mapping.BackendUserID, playlistID, itemIDs)
}

// MediaCreateCollection 建收藏合集(管理动词:控制面)并经用户面读回
// 产品投影。属主登记(naslo-au18):上游管理 key 建立的 BoxSet 没有属主
// 面,创建者在此登记进 naslo 侧 collection ownership 表,后续写动词按它
// 断言属主。
func (s *Service) MediaCreateCollection(ctx context.Context, auth SessionAuth, name string, itemIDs []string) (MediaItem, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return MediaItem{}, err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return MediaItem{}, err
	}
	id, err := ctl.CreateCollection(ctx, sc.mapping.BackendUserID, name, itemIDs)
	if err != nil {
		return MediaItem{}, err
	}
	// 属主登记先于一切后续收口:不登记,后续写动词的属主门会把创建者
	// 自己也拒掉。登记失败 = 上游已建而 naslo 未登记的半态:OPERATION_
	// UNCERTAIN(三态纪律,不冒充成功),消息带合集 ID 供处置。
	if _, err := s.store.PutCollectionOwnership(ctx, CollectionOwnership{
		AppInstanceUID: sc.instance.AppInstanceUID,
		CollectionID:   id,
		BackendUserID:  sc.mapping.BackendUserID,
		UpdatedAt:      nowStamp(s.now()),
	}); err != nil {
		return MediaItem{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted collection creation for %q (id %s) but the naslo ownership record did not persist; the collection exists upstream while its write verbs stay refused until it is re-created or the record is repaired",
				name, id),
			"collectionId", id, "backendUserId", sc.mapping.BackendUserID)
	}
	item, err := sc.user.Item(ctx, sc.mapping.BackendUserID, id)
	if err != nil {
		return MediaItem{}, err
	}
	if len(itemIDs) > 0 {
		// Creation can return before ParentId exposes the initial membership.
		// Settle that product-facing state before callers can immediately add
		// more members and accidentally use the transient empty list as base.
		if err := s.settleCollectionMembership(ctx, sc, id, itemIDs); err != nil {
			return MediaItem{}, err
		}
	}
	return item, nil
}

// requireCollectionOwnership 是 collection 写动词的属主门(naslo-au18):
// 上游 BoxSet 写动词走管理 key,上游不做属主校验、也没有创建者面可比
// 对——属主事实由 naslo 在 CreateCollection 时登记(store.
// CollectionOwnership),写动词在此先断言当前 session 的映射用户再放行
// 控制面写。非属主与未登记(未经 naslo 创建)一律 typed PERMISSION_
// DENIED(fail-closed:库内可见 ≠ 可写;上游原生 BoxSet 不是 naslo 的
// 写面)。拒绝发生在任何上游写之前——零副作用。
func (s *Service) requireCollectionOwnership(ctx context.Context, sc sessionContext, collectionID string) error {
	own, err := s.store.GetCollectionOwnership(ctx, sc.instance.AppInstanceUID, collectionID)
	if isNotFound(err) {
		return mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"jellyfin collection has no naslo-registered owner; write verbs are refused (collections are owned by creating them through naslo)",
			"collectionId", collectionID)
	}
	if err != nil {
		return err
	}
	if own.BackendUserID != sc.mapping.BackendUserID {
		return mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"jellyfin collection belongs to another user; refused",
			"collectionId", collectionID)
	}
	return nil
}

// MediaDeleteCollection 删收藏合集(管理动词:控制面写;端点内做管理面
// 读回收口)。产品承诺的"删了就不可再浏览"在用户面核验:12.1.0 用户面
// 传播是抖动式异步(playlist.go waitForSettled 注),故用户面缺席经
// 有界稳定收敛;超时 = OPERATION_UNCERTAIN,不结算为成功。属主门在前
// (naslo-au18);已验证删除后属主登记随删(幂等),行滞留无授权面
// (上游合集 GUID 不复用),但摘除失败按写后必观察如实上抛。
func (s *Service) MediaDeleteCollection(ctx context.Context, auth SessionAuth, collectionID string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	if err := s.requireCollectionOwnership(ctx, sc, collectionID); err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return err
	}
	if err := ctl.DeleteCollection(ctx, collectionID); err != nil {
		return err
	}
	if err := waitForSettled(ctx, "deletion of collection "+collectionID,
		func() (bool, error) {
			_, err := sc.user.Item(ctx, sc.mapping.BackendUserID, collectionID)
			return itemAbsent(err)
		}); err != nil {
		return err
	}
	return s.store.DeleteCollectionOwnership(ctx, sc.instance.AppInstanceUID, collectionID)
}

// itemAbsent translates a single-item read's outcome into the absence
// predicate: NOT_FOUND is the settled answer (not an error to propagate),
// a successful read means still present, and other typed errors go up as-is.
func itemAbsent(err error) (bool, error) {
	switch {
	case errs.Is(err, errs.CodeNotFound):
		return true, nil
	case err == nil:
		return false, nil
	default:
		return false, err
	}
}

// MediaAddCollectionItems / MediaRemoveCollectionItems 增删合集条目
// (控制面写;收口读走用户面 ParentId 浏览面——产品读面本身,授权真实
// 执行。naslo-mfe2:12.1.0 用户面在 add 后会经过「内容=仅新增项」的
// 中间态再收敛到并集(mfe2 双面探针逐拍在案:结算返回后用户面 2.5s
// 全拍 count=1),收口必须钉完整目标成员资格——新增腿 = 写前读 ∪ 新增,
// 移除腿 = 写前读 \\ 移除——只验证动作条目本身会被中间态骗过。连续两次
// 稳定收敛语义与 MediaDeleteCollection 同;超时 = OPERATION_UNCERTAIN
// 不结算为成功)。
func (s *Service) MediaAddCollectionItems(ctx context.Context, auth SessionAuth, collectionID string, itemIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	// 属主门在前(naslo-au18):先断言再读再写,拒绝零上游副作用。
	if err := s.requireCollectionOwnership(ctx, sc, collectionID); err != nil {
		return err
	}
	// 写前读:目标成员资格 = 既有成员 ∪ 新增(诚实收口的基线;上游无
	// 「读取当前成员」面,ParentId 浏览面即产品读面)。
	before, err := userFaceCollectionPresent(ctx, sc, collectionID)
	if err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return err
	}
	if err := ctl.AddCollectionItems(ctx, sc.mapping.BackendUserID, collectionID, itemIDs); err != nil {
		return err
	}
	expected := make([]string, 0, len(before)+len(itemIDs))
	for id := range before {
		expected = append(expected, id)
	}
	expected = append(expected, itemIDs...)
	return s.settleCollectionMembership(ctx, sc, collectionID, expected)
}

func (s *Service) MediaRemoveCollectionItems(ctx context.Context, auth SessionAuth, collectionID string, itemIDs []string) error {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return err
	}
	// 属主门在前(naslo-au18)。
	if err := s.requireCollectionOwnership(ctx, sc, collectionID); err != nil {
		return err
	}
	before, err := userFaceCollectionPresent(ctx, sc, collectionID)
	if err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, sc.instance)
	if err != nil {
		return err
	}
	if err := ctl.RemoveCollectionItems(ctx, sc.mapping.BackendUserID, collectionID, itemIDs); err != nil {
		return err
	}
	removed := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		removed[id] = true
	}
	expected := make([]string, 0, len(before))
	for id := range before {
		if !removed[id] {
			expected = append(expected, id)
		}
	}
	if err := s.settleCollectionMembership(ctx, sc, collectionID, expected); err != nil {
		return err
	}
	// 移除腿的另一半:动作条目本身必须缺席(不在 expected 里,单独结)。
	return waitForSettled(ctx, fmt.Sprintf("removal from collection %s (items %s)", collectionID, strings.Join(itemIDs, ",")),
		func() (bool, error) {
			present, err := userFaceCollectionPresent(ctx, sc, collectionID)
			if err != nil {
				return false, err
			}
			for _, id := range itemIDs {
				if present[id] {
					return false, nil
				}
			}
			return true, nil
		})
}

// settleCollectionMembership 以用户面浏览面(产品读面)结算完整目标
// 成员资格:expected 全部在场,连续两次稳定收敛。
func (s *Service) settleCollectionMembership(ctx context.Context, sc sessionContext, collectionID string, expected []string) error {
	return waitForSettledWithWindow(ctx,
		fmt.Sprintf("member set of collection %s (items %s)", collectionID, strings.Join(expected, ",")),
		collectionMembershipSettleWindow,
		func() (bool, error) {
			present, err := userFaceCollectionPresent(ctx, sc, collectionID)
			if err != nil {
				return false, err
			}
			for _, id := range expected {
				if !present[id] {
					return false, nil
				}
			}
			return true, nil
		})
}

// userFaceCollectionPresent 读用户面合集条目在场集合(ParentId 浏览面
// 翻页收全;与 playlist.go listedCollectionItems 同分页形,异面凭据)。
func userFaceCollectionPresent(ctx context.Context, sc sessionContext, collectionID string) (map[string]bool, error) {
	present := make(map[string]bool)
	start := 0
	for {
		page, err := sc.user.Items(ctx, sc.mapping.BackendUserID, ItemsQuery{
			ParentID:   collectionID,
			StartIndex: intp(start),
			Limit:      intp(DefaultItemsPageSize),
		})
		if err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			present[it.ID] = true
		}
		if len(page.Items) == 0 {
			break
		}
		start += len(page.Items)
		if page.TotalRecordCount > 0 {
			if start >= page.TotalRecordCount {
				break
			}
			continue
		}
		if len(page.Items) < DefaultItemsPageSize {
			break
		}
	}
	return present, nil
}

// DownloadTicket 是一次下载出口的结论(§5.8 同款:客户端只见 ticket 路
// 由,不见上游 URL 与凭据)。
type DownloadTicket struct {
	ItemID      string `json:"itemId"`
	ResourceURL string `json:"resourceUrl"`
}

// MediaPrepareDownload 铸一张绑定 /Items/{id}/Download 的资源 ticket
// (§5.8 网关同机制)。资源面的越权 403(EnableContentDownloading=false)
// 在 GET resources 时 typed 透传——本方法不预检权限,上游是真实执行点。
func (s *Service) MediaPrepareDownload(ctx context.Context, auth SessionAuth, itemID string) (DownloadTicket, error) {
	sc, err := s.sessionContextOf(ctx, auth)
	if err != nil {
		return DownloadTicket{}, err
	}
	ticket, err := s.gw.IssueDownloadTicket(auth.SessionID, sc.binding.PrincipalUID,
		sc.binding.AppInstanceUID, sc.binding.BackendSessionRef, itemID)
	if err != nil {
		return DownloadTicket{}, err
	}
	return DownloadTicket{ItemID: itemID, ResourceURL: s.gw.prefix + ticket}, nil
}
