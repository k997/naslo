// playlist.go — playlist/collection 写面的上游动词(naslo-6xx.6.2)。
//
// 全部端点形状按 12.1.0 真容器实测钉死(证据 = playlist_streams_test.go
// 的逐字断言;不凭记忆/文档转写)。实测钉死的关键事实:
//
//   - POST /Playlists?Name&Ids&UserId → 200 {"Id":"..."}(用户面动词;
//     Ids 逗号连接;200 不是 204,Id 在 body);
//   - GET /Playlists/{id}/Items?userId= → {Items:[],TotalRecordCount}
//     (条目带 PlaylistItemId);
//   - POST /Playlists/{id}/Items?Ids&userId= → 204(实测有效:计数 1→2);
//   - 删条目 = DELETE /Playlists/{id}/Items?entryIds=<PlaylistItemId>。
//     本动词是最危险的静默面:用条目 Id(Ids=)请求上游照样 204 但一个
//     条目都不删——参数不匹配零报错,轮询 8s 不收敛;钉版 OpenAPI
//     12.1.0 同答 entryIds(2026-10-06 实测+钉版双证);
//   - playlist 删除 = DELETE /Items/{playlistId}(通用条目删除;用户面
//     204;专用 DELETE /Playlists/{id} 上游 405——路径不是动词);
//   - playlist 改名 = 用户面 POST /Playlists/{playlistId} 体 {"Name":
//     "..."} → 204 读回生效(用户面 POST /Items/{id} 一律 403,不是动词);
//   - collection(BoxSet)是管理动词:普通用户 POST /Collections 上游
//     403,全部写动词走控制面(管理 key;与媒体库管理同面);
//   - 收藏合集删除 = 控制面 DELETE /Items/{collectionId}(对照死路:
//     DELETE /Collections/{id} 上游 404、DELETE /Collections?Ids= 405);
//   - 空 playlist 创建(无 Ids)上游接受 → 200 {"Id"}。
//
// 写后必观察(原则 1):每个写动词以读回验证收口(条目在场/缺席、类型
// 一致),204/200 都不是证据。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"naslo/internal/errs"
)

// playlistCreateResponse 是 POST /Playlists 与 POST /Collections 响应的
// 实测投影(200 + {"Id":"..."};不是 204 空体)。
type playlistCreateResponse struct {
	Id string `json:"Id"`
}

// CreatePlaylist 建 playlist(用户面)并读回验证。itemIDs 为空时省略
// Ids(实测:上游接受零条目创建;读回仍验证 Type=Playlist)。
func (e endpoint) CreatePlaylist(ctx context.Context, userID, name string, itemIDs []string) (string, error) {
	if userID == "" {
		return "", errs.E(errs.CodeInternal, "jellyfin: playlist verbs require the mapped user id")
	}
	if strings.TrimSpace(name) == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "jellyfin: playlist name is required")
	}
	q := url.Values{"Name": []string{name}, "UserId": []string{userID}}
	if len(itemIDs) > 0 {
		q.Set("Ids", strings.Join(itemIDs, ","))
	}
	var out playlistCreateResponse
	if err := e.call(ctx, http.MethodPost, "/Playlists", q, nil, &out); err != nil {
		return "", err
	}
	if out.Id == "" {
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted playlist creation for %q but the response lacks the playlist Id", name))
	}
	// 写后读回:类型必须是 Playlist(原则 1;上游建错面比失败更糟)。
	it, err := e.Item(ctx, userID, out.Id)
	if err != nil {
		return "", err
	}
	if it.Type != "Playlist" {
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin playlist %q read-back has type %q, want Playlist", name, it.Type))
	}
	return out.Id, nil
}

// PlaylistItems 读一个 playlist 的条目面(实测:GET /Playlists/{id}/Items
// → {Items,TotalRecordCount};playlist 内容不是 ParentId 浏览面)。
func (e endpoint) PlaylistItems(ctx context.Context, userID, playlistID string) (itemsPage, error) {
	if userID == "" {
		return itemsPage{}, errs.E(errs.CodeInternal, "jellyfin: playlist verbs require the mapped user id")
	}
	v := url.Values{"userId": []string{userID}}
	var raw struct {
		Items            []upstreamItem `json:"Items"`
		TotalRecordCount int            `json:"TotalRecordCount"`
	}
	if err := e.call(ctx, http.MethodGet, "/Playlists/"+playlistID+"/Items", v, nil, &raw); err != nil {
		return itemsPage{}, err
	}
	page := itemsPage{TotalRecordCount: raw.TotalRecordCount, Items: make([]MediaItem, 0, len(raw.Items))}
	for _, u := range raw.Items {
		page.Items = append(page.Items, u.project())
	}
	return page, nil
}

// AddPlaylistItems 增条目并读回验证在场(204 不是证据;在场经
// waitForSettled 稳定收敛,见其注)。
func (e endpoint) AddPlaylistItems(ctx context.Context, userID, playlistID string, itemIDs []string) error {
	if err := e.mutatePlaylistItems(ctx, http.MethodPost, userID, playlistID, itemIDs); err != nil {
		return err
	}
	return waitForSettled(ctx, fmt.Sprintf("adding items to playlist %s (items %s)", playlistID, strings.Join(itemIDs, ",")),
		func() (bool, error) {
			present, err := e.listedPlaylistItems(ctx, userID, playlistID)
			if err != nil {
				return false, err
			}
			for _, id := range itemIDs {
				if !present[id] {
					return false, nil
				}
			}
			return true, nil
		})
}

// listedPlaylistItems 读 playlist 条目在场集合(增删动词读回的共享读面)。
func (e endpoint) listedPlaylistItems(ctx context.Context, userID, playlistID string) (map[string]bool, error) {
	page, err := e.PlaylistItems(ctx, userID, playlistID)
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(page.Items))
	for _, it := range page.Items {
		present[it.ID] = true
	}
	return present, nil
}

// RemovePlaylistItems 删条目并读回验证缺席(缺席经 waitForSettled 稳定
// 收敛)。
//
// 参数形状是本动词最危险的静默面(实测钉死,2026-10-06 12.1.0):删除
// 动词取 entryIds = 条目的 PlaylistItemId,不是条目 Id——用 Ids 请求
// 上游照样答 204 但一个条目都不删(参数不匹配零报错,轮询 8s 不收敛;
// 钉版 OpenAPI 12.1.0 同答 entryIds)。所以先读条目把 item id 解析成
// entry id,再删,再读回;三段缺一不可。
func (e endpoint) RemovePlaylistItems(ctx context.Context, userID, playlistID string, itemIDs []string) error {
	entries, err := e.playlistEntries(ctx, userID, playlistID)
	if err != nil {
		return err
	}
	want := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		want[id] = true
	}
	entryIDs := make([]string, 0, len(itemIDs))
	for _, en := range entries {
		if want[en.Id] {
			entryIDs = append(entryIDs, en.PlaylistItemId)
		}
	}
	if len(entryIDs) > 0 {
		q := url.Values{"entryIds": []string{strings.Join(entryIDs, ",")}}
		if err := e.call(ctx, http.MethodDelete, "/Playlists/"+playlistID+"/Items", q, nil, nil); err != nil {
			return err
		}
	}
	// 读回验证缺席(204 不是证据——本次红测就是 204 撒谎钉出来的)。
	return waitForSettled(ctx, fmt.Sprintf("removing items from playlist %s (items %s)", playlistID, strings.Join(itemIDs, ",")),
		func() (bool, error) {
			present, err := e.listedPlaylistItems(ctx, userID, playlistID)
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

// playlistEntry 是 playlist 条目的删除解析面(条目 Id → PlaylistItemId;
// 二者只在简单 playlist 上巧合相等,不假设)。
type playlistEntry struct {
	Id             string `json:"Id"`
	PlaylistItemId string `json:"PlaylistItemId"`
}

// playlistEntries 读条目双 Id(删除解析的"读"半)。
func (e endpoint) playlistEntries(ctx context.Context, userID, playlistID string) ([]playlistEntry, error) {
	if userID == "" {
		return nil, errs.E(errs.CodeInternal, "jellyfin: playlist verbs require the mapped user id")
	}
	v := url.Values{"userId": []string{userID}}
	var raw struct {
		Items []playlistEntry `json:"Items"`
	}
	if err := e.call(ctx, http.MethodGet, "/Playlists/"+playlistID+"/Items", v, nil, &raw); err != nil {
		return nil, err
	}
	return raw.Items, nil
}

func (e endpoint) mutatePlaylistItems(ctx context.Context, method string, userID, playlistID string, itemIDs []string) error {
	if userID == "" {
		return errs.E(errs.CodeInternal, "jellyfin: playlist verbs require the mapped user id")
	}
	if len(itemIDs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "jellyfin: playlist item mutation requires at least one item id")
	}
	q := url.Values{"Ids": []string{strings.Join(itemIDs, ",")}, "userId": []string{userID}}
	return e.call(ctx, method, "/Playlists/"+playlistID+"/Items", q, nil, nil)
}

// DeletePlaylist 删 playlist:实测动词是通用条目删除 DELETE /Items/{id}
// (用户面 204;专用 DELETE /Playlists/{id} 上游 405)。读回缺席经
// waitForSettled 有界稳定收敛(见其注)。
func (e endpoint) DeletePlaylist(ctx context.Context, userID, playlistID string) error {
	if userID == "" {
		return errs.E(errs.CodeInternal, "jellyfin: playlist verbs require the mapped user id")
	}
	if err := e.call(ctx, http.MethodDelete, "/Items/"+playlistID, nil, nil, nil); err != nil {
		return err
	}
	return waitForSettled(ctx, "deletion of playlist "+playlistID,
		func() (bool, error) {
			_, err := e.Item(ctx, userID, playlistID)
			return itemAbsent(err)
		})
}

// waitForSettled 是写动词读回收口的统一姿势:轮询 settled 谓词直到它
// 连续两次为真(间隔 250ms)才结算。12.1.0 实测(2026-10-06 诊断腿+
// 插桩轮,真容器):控制面/用户面写动词返回后,用户面视图(/Users/
// {uid}/Items/{id} 与 ParentId 浏览列表)的传播是抖动式异步——单次
// 观察到目标状态后,紧邻的读仍可能撞回旧状态(playlist_streams_test
// 集合删除腿与条目移除腿先后逐字红过多轮),故读回条件必须"稳定":
// 首次成立后再确认一次仍成立;实测单次观察 36~49ms 传播,预算给 10s;
// 超时 = 结果不明(OPERATION_UNCERTAIN,三态纪律),不是失败也不是
// 成功。settled 的其他 typed 错误原样上抛(读不出来的状态不是可证明
// 的状态)。合集成员资格单独使用 collectionMembershipSettleWindow:
// 确定性注入读面在 10.5s 才收敛时,旧的 10s 窗已红;真容器四实例压载
// 也曾在合集初始成员收口处报不确定。15s 窗给出有界的 4.5s 余量,
// 不改变其他动词的预算。
func waitForSettled(ctx context.Context, what string, settled func() (bool, error)) error {
	return waitForSettledWithWindow(ctx, what, 10*time.Second, settled)
}

// collectionMembershipSettleWindow 是合集成员资格的收口窗(量级依据见
// 上文 waitForSettled 注)。var 是测试缝:playlist_settle_test.go 注入
// 秒级小窗把条件收敛钉测压到秒级(contentcore
// swapManagerProxyResponseHeaderBudgetForTest 同款先例;注入腿非
// t.Parallel 且 return 前恢复,并行腿恢复之后才恢复运行,生产路径
// 恒见 15s 默认)。
var collectionMembershipSettleWindow = 15 * time.Second

// swapCollectionMembershipSettleWindowForTest 临时改写合集成员资格收口
// 窗,返回恢复函数(测试缝;仅测试进程内使用)。
func swapCollectionMembershipSettleWindowForTest(d time.Duration) func() {
	prev := collectionMembershipSettleWindow
	collectionMembershipSettleWindow = d
	return func() { collectionMembershipSettleWindow = prev }
}

func waitForSettledWithWindow(ctx context.Context, what string, window time.Duration, settled func() (bool, error)) error {
	deadline := time.Now().Add(window)
	streak := 0
	for {
		ok, err := settled()
		if err != nil {
			return err
		}
		if ok {
			streak++
			if streak >= 2 {
				return nil
			}
		} else {
			streak = 0
		}
		if time.Now().After(deadline) {
			return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
				fmt.Sprintf("jellyfin accepted %s but the read-back did not settle within %s", what, window))
		}
		select {
		case <-ctx.Done():
			return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
				fmt.Sprintf("jellyfin accepted %s but the read-back could not be confirmed before cancellation", what))
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// RenamePlaylist 改名:实测动词是用户面 POST /Playlists/{playlistId},
// 体 {"Name":"..."} → 204,读回新名生效(12.1.0 逐字钉死;对照死路:
// 用户面 POST /Items/{id} 一律 403,控制面全量 RMW 400)。读回验证新名。
func (e endpoint) RenamePlaylist(ctx context.Context, userID, playlistID, name string) error {
	if strings.TrimSpace(name) == "" {
		return errs.E(errs.CodeSchemaInvalid, "jellyfin: playlist name is required")
	}
	body, err := json.Marshal(map[string]any{"Name": name})
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode rename: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Playlists/"+playlistID, nil, body, nil); err != nil {
		return err
	}
	return waitForSettled(ctx, fmt.Sprintf("rename of playlist %s to %q", playlistID, name),
		func() (bool, error) {
			it, err := e.Item(ctx, userID, playlistID)
			if err != nil {
				return false, err
			}
			return it.Name == name, nil
		})
}

// CreateCollection 建收藏合集(控制面;实测普通用户 POST /Collections
// 上游 403——管理动词,与媒体库管理同面)。读回验证 Type=BoxSet(GET
// /Items/{id} 必带 userId——缺失上游 400,browse.go 同一批实测钉出)。
func (e endpoint) CreateCollection(ctx context.Context, userID, name string, itemIDs []string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "jellyfin: collection name is required")
	}
	q := url.Values{"Name": []string{name}}
	if len(itemIDs) > 0 {
		q.Set("Ids", strings.Join(itemIDs, ","))
	}
	var out playlistCreateResponse
	if err := e.call(ctx, http.MethodPost, "/Collections", q, nil, &out); err != nil {
		return "", err
	}
	if out.Id == "" {
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted collection creation for %q but the response lacks the collection Id", name))
	}
	var it upstreamItem
	v := url.Values{"userId": []string{userID}}
	if err := e.call(ctx, http.MethodGet, "/Items/"+out.Id, v, nil, &it); err != nil {
		return "", err
	}
	if it.Type != "BoxSet" {
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin collection %q read-back has type %q, want BoxSet", name, it.Type))
	}
	return out.Id, nil
}

// AddCollectionItems 增条目(控制面)并经 ParentId 浏览面读回验证在场
// (实测:GET /Items?ParentId={collId} 是合集内容的读面;
// GET /Items/{collId}/Items 上游 404,不是动词;在场经 waitForSettled
// 稳定收敛)。
func (e endpoint) AddCollectionItems(ctx context.Context, userID, collectionID string, itemIDs []string) error {
	if err := e.mutateCollectionItems(ctx, http.MethodPost, collectionID, itemIDs); err != nil {
		return err
	}
	return waitForSettled(ctx, fmt.Sprintf("adding items to collection %s (items %s)", collectionID, strings.Join(itemIDs, ",")),
		func() (bool, error) {
			present, err := e.listedCollectionItems(ctx, userID, collectionID)
			if err != nil {
				return false, err
			}
			for _, id := range itemIDs {
				if !present[id] {
					return false, nil
				}
			}
			return true, nil
		})
}

// listedCollectionItems 读合集条目在场集合(ParentId 浏览面;增删动词
// 读回的共享读面)。
func (e endpoint) listedCollectionItems(ctx context.Context, userID, collectionID string) (map[string]bool, error) {
	present := make(map[string]bool)
	start := 0
	for {
		page, err := e.Items(ctx, userID, ItemsQuery{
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

// RemoveCollectionItems 删条目(控制面)并读回验证缺席(waitForSettled
// 稳定收敛)。
func (e endpoint) RemoveCollectionItems(ctx context.Context, userID, collectionID string, itemIDs []string) error {
	if err := e.mutateCollectionItems(ctx, http.MethodDelete, collectionID, itemIDs); err != nil {
		return err
	}
	return waitForSettled(ctx, fmt.Sprintf("removing items from collection %s (items %s)", collectionID, strings.Join(itemIDs, ",")),
		func() (bool, error) {
			present, err := e.listedCollectionItems(ctx, userID, collectionID)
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

func (e endpoint) mutateCollectionItems(ctx context.Context, method string, collectionID string, itemIDs []string) error {
	if len(itemIDs) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "jellyfin: collection item mutation requires at least one item id")
	}
	q := url.Values{"Ids": []string{strings.Join(itemIDs, ",")}}
	return e.call(ctx, method, "/Collections/"+collectionID+"/Items", q, nil, nil)
}

// DeleteCollection 删收藏合集(控制面):实测动词是通用条目删除
// DELETE /Items/{id}(对照死路:DELETE /Collections/{id} 上游 404、
// DELETE /Collections?Ids= 上游 405)。控制面读回收口(上游接受且管理
// 面缺席);用户面视图的稳定收敛验证在服务面 MediaDeleteCollection
// (waitForSettled,见其注——12.1.0 用户面传播是抖动式异步)。
func (e endpoint) DeleteCollection(ctx context.Context, collectionID string) error {
	if err := e.call(ctx, http.MethodDelete, "/Items/"+collectionID, nil, nil, nil); err != nil {
		return err
	}
	var it upstreamItem
	if err := e.call(ctx, http.MethodGet, "/Items/"+collectionID, nil, nil, &it); err == nil {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted collection deletion for %s but it is still readable afterwards", collectionID))
	}
	return nil
}
