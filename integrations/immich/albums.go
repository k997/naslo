package immich

// albums.go — §6.9 相册客户端面。固定版本 OpenAPI(v3.2.4):
//
//	GET    /api/albums          → AlbumResponseDto[]
//	POST   /api/albums          → 201(CreateAlbumDto:albumName*)
//	GET    /api/albums/{id}     → AlbumResponseDto
//	PATCH  /api/albums/{id}     → 200(UpdateAlbumDto;产品 PATCH 语义与
//	    上游同形,§6.12 的"上游 PUT 细节"只是 libraries 的差异,相册无此
//	    折算)
//	DELETE /api/albums/{id}     → 204
//
// 相册成员(PUT/DELETE /albums/{id}/assets)与分享(PUT /albums/{id}/users,
// DELETE /albums/{id}/user/{userId})经 Photos API 扩面接入。相册角色词
// editor|owner|viewer 逐字取自固定 OpenAPI；Naslo 分享操作只授 editor
// 或 viewer，owner 仅为上游相册所有者角色。
//
// bearer 是用户 session(数据面):列表/详情随 session 可见域返回
// (shared=true 的他人相册按上游 ACL 出现)。owner 是 albumUsers 里
// role=="owner" 的成员(AlbumUserRole 词表:editor|owner|viewer)。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"

	"naslo/internal/errs"
)

// AlbumUser 是相册成员的最小观测。
type AlbumUser struct {
	Role string `json:"role"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AlbumRecord 是 AlbumResponseDto 的最小投影(上游多余字段不越边界,
// §7.3)。
type AlbumRecord struct {
	ID          string      `json:"id"`
	Name        string      `json:"albumName"`
	Description string      `json:"description"`
	AssetCount  int64       `json:"assetCount"`
	Shared      bool        `json:"shared"`
	OwnerName   string      `json:"-"`
	OwnerID     string      `json:"-"`
	AlbumUsers  []AlbumUser `json:"-"`
	CreatedAt   string      `json:"createdAt"`
	UpdatedAt   string      `json:"updatedAt"`
}

// AlbumAssetMutation 是上游 BulkIdResponseDto 的受控投影。Error 是上游
// 固定词表，调用方逐 asset 映射，特别保留 duplicate。
type AlbumAssetMutation struct {
	ID           string
	Success      bool
	Error        string
	ErrorMessage string
}

// AlbumUserAdd 是上游 AlbumUserAddDto 的最小请求。
type AlbumUserAdd struct {
	UserID string
	Role   string
}

var albumUUIDv4 = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func albumIDPath(albumID string) (string, error) {
	if !albumUUIDv4.MatchString(albumID) {
		return "", errs.E(errs.CodeSchemaInvalid, "album id must be an Immich v3.2.4 UUID", "field", "albumId")
	}
	return "/api/albums/" + url.PathEscape(albumID), nil
}

func albumAssetIDs(ids []string) error {
	if len(ids) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "album asset ids are required", "field", "assetIds")
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !albumUUIDv4.MatchString(id) {
			return errs.E(errs.CodeSchemaInvalid, "album asset id must be an Immich v3.2.4 UUID", "field", "assetIds")
		}
		if _, exists := seen[id]; exists {
			return errs.E(errs.CodeSchemaInvalid, "album asset ids must be unique", "field", "assetIds")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func albumUserID(userID string) error {
	if !albumUUIDv4.MatchString(userID) {
		return errs.E(errs.CodeSchemaInvalid, "album user id must be an Immich v3.2.4 UUID", "field", "userId")
	}
	return nil
}

func albumRole(role string) bool {
	return role == "editor" || role == "owner" || role == "viewer"
}

func albumJSON(ctx context.Context, client *http.Client, baseURL, method, path, bearer string, in, out any, status int) error {
	target, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	var body *bytes.Reader
	if in == nil {
		body = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(in)
		if err != nil {
			return errs.E(errs.CodeInternal, "immich album request is not encodable")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich album request is not buildable")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return doExpectStatusDecoded(ctx, client, req, func(got int) bool { return got == status }, out)
}

func validAlbumBulkError(word string) bool {
	switch word {
	case "duplicate", "no_permission", "not_found", "unknown", "validation":
		return true
	default:
		return false
	}
}

func albumBulkMutation(ctx context.Context, client *http.Client, baseURL, bearer, albumID, method string,
	body any, ids []string) ([]AlbumAssetMutation, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "album asset mutation requires the session bearer", "field", "bearer")
	}
	path, err := albumIDPath(albumID)
	if err != nil {
		return nil, err
	}
	if err := albumAssetIDs(ids); err != nil {
		return nil, err
	}
	var raw []struct {
		ID           string `json:"id"`
		Success      bool   `json:"success"`
		Error        string `json:"error"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := albumJSON(ctx, client, baseURL, method, path+"/assets", bearer, body, &raw, http.StatusOK); err != nil {
		return nil, err
	}
	byID := make(map[string]AlbumAssetMutation, len(raw))
	for _, item := range raw {
		if item.ID == "" || !albumUUIDv4.MatchString(item.ID) {
			return nil, errs.E(errs.CodeDependencyBlocked, "immich album asset mutation answered without a valid id")
		}
		if item.Success {
			if item.Error != "" || item.ErrorMessage != "" {
				return nil, errs.E(errs.CodeDependencyBlocked, "immich album asset mutation mixed success and error fields")
			}
		} else if !validAlbumBulkError(item.Error) {
			return nil, errs.E(errs.CodeDependencyBlocked, "immich album asset mutation answered with an unknown error word")
		}
		if _, exists := byID[item.ID]; exists {
			return nil, errs.E(errs.CodeDependencyBlocked, "immich album asset mutation returned a duplicate id")
		}
		byID[item.ID] = AlbumAssetMutation{ID: item.ID, Success: item.Success, Error: item.Error, ErrorMessage: item.ErrorMessage}
	}
	if len(byID) != len(ids) {
		return nil, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("immich album asset mutation returned %d results for %d ids", len(byID), len(ids)))
	}
	out := make([]AlbumAssetMutation, len(ids))
	for i, id := range ids {
		item, ok := byID[id]
		if !ok {
			return nil, errs.E(errs.CodeDependencyBlocked, "immich album asset mutation omitted a requested id")
		}
		out[i] = item
	}
	return out, nil
}

// AddAssetsToAlbum 是 PUT /api/albums/{id}/assets，使用 BulkIdsDto.ids。
func AddAssetsToAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID string, assetIDs []string) ([]AlbumAssetMutation, error) {
	body := struct {
		IDs []string `json:"ids"`
	}{assetIDs}
	return albumBulkMutation(ctx, client, baseURL, bearer, albumID, http.MethodPut, body, assetIDs)
}

// RemoveAssetsFromAlbum 是 DELETE /api/albums/{id}/assets，body 使用
// BulkIdsDto.ids。
func RemoveAssetsFromAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID string, assetIDs []string) ([]AlbumAssetMutation, error) {
	body := struct {
		IDs []string `json:"ids"`
	}{assetIDs}
	return albumBulkMutation(ctx, client, baseURL, bearer, albumID, http.MethodDelete, body, assetIDs)
}

// AlbumAssetMembership 在写后用结构化搜索精确读回指定资产与相册关系。
// filter.id.eq 与 filter.albumIds.any 均为固定 OpenAPI v3.2.4 SearchFilter。
func AlbumAssetMembership(ctx context.Context, client *http.Client, baseURL, bearer, albumID string, assetIDs []string) (map[string]bool, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "album membership readback requires the session bearer", "field", "bearer")
	}
	if _, err := albumIDPath(albumID); err != nil {
		return nil, err
	}
	if err := albumAssetIDs(assetIDs); err != nil {
		return nil, err
	}
	branches := make([]map[string]any, len(assetIDs))
	for i, id := range assetIDs {
		branches[i] = map[string]any{"id": map[string]string{"eq": id}}
	}
	body := map[string]any{
		"filter": map[string]any{
			"albumIds": map[string][]string{"any": {albumID}},
			"or":       branches,
		},
		"size": len(assetIDs),
	}
	var out struct {
		Assets struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"assets"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/search/metadata", bearer, body, &out); err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(assetIDs))
	for _, id := range assetIDs {
		wanted[id] = struct{}{}
	}
	got := make(map[string]bool, len(out.Assets.Items))
	for _, item := range out.Assets.Items {
		if _, ok := wanted[item.ID]; !ok || item.ID == "" || got[item.ID] {
			return nil, errs.E(errs.CodeDependencyBlocked, "immich album membership readback returned an unexpected id")
		}
		got[item.ID] = true
	}
	return got, nil
}

// AddUsersToAlbum 是 PUT /api/albums/{id}/users。role 词表逐字钉在固定
// OpenAPI AlbumUserRole enum。
func AddUsersToAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID string, users []AlbumUserAdd) (AlbumRecord, error) {
	if bearer == "" {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album sharing requires the session bearer", "field", "bearer")
	}
	path, err := albumIDPath(albumID)
	if err != nil {
		return AlbumRecord{}, err
	}
	if len(users) == 0 {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album users are required", "field", "albumUsers")
	}
	seen := make(map[string]struct{}, len(users))
	items := make([]struct {
		UserID string `json:"userId"`
		Role   string `json:"role"`
	}, len(users))
	for i, user := range users {
		if err := albumUserID(user.UserID); err != nil {
			return AlbumRecord{}, err
		}
		if _, ok := seen[user.UserID]; ok {
			return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album user ids must be unique", "field", "albumUsers")
		}
		seen[user.UserID] = struct{}{}
		if !albumRole(user.Role) {
			return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album role is not in the Immich v3.2.4 vocabulary", "field", "role")
		}
		items[i] = struct {
			UserID string `json:"userId"`
			Role   string `json:"role"`
		}{user.UserID, user.Role}
	}
	var raw albumRaw
	if err := albumJSON(ctx, client, baseURL, http.MethodPut, path+"/users", bearer,
		struct {
			AlbumUsers any `json:"albumUsers"`
		}{items}, &raw, http.StatusOK); err != nil {
		return AlbumRecord{}, err
	}
	if raw.ID != albumID {
		return AlbumRecord{}, errs.E(errs.CodeDependencyBlocked, "immich album sharing answered for a different album")
	}
	return raw.project(), nil
}

// UpdateAlbumUserRole 是 PUT /api/albums/{id}/user/{userId} (204)。
func UpdateAlbumUserRole(ctx context.Context, client *http.Client, baseURL, bearer, albumID, userID, role string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "album role update requires the session bearer", "field", "bearer")
	}
	path, err := albumIDPath(albumID)
	if err != nil {
		return err
	}
	if err := albumUserID(userID); err != nil {
		return err
	}
	if !albumRole(role) {
		return errs.E(errs.CodeSchemaInvalid, "album role is not in the Immich v3.2.4 vocabulary", "field", "role")
	}
	return albumJSON(ctx, client, baseURL, http.MethodPut, path+"/user/"+url.PathEscape(userID), bearer,
		struct {
			Role string `json:"role"`
		}{role}, nil, http.StatusNoContent)
}

// RemoveUserFromAlbum 是 DELETE /api/albums/{id}/user/{userId} (204)。
func RemoveUserFromAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID, userID string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "album unsharing requires the session bearer", "field", "bearer")
	}
	path, err := albumIDPath(albumID)
	if err != nil {
		return err
	}
	if err := albumUserID(userID); err != nil {
		return err
	}
	return albumJSON(ctx, client, baseURL, http.MethodDelete, path+"/user/"+url.PathEscape(userID), bearer, nil, nil, http.StatusNoContent)
}

// albumRaw 是线上解码形状(AlbumResponseDto 逐字词)。
type albumRaw struct {
	ID          string `json:"id"`
	Name        string `json:"albumName"`
	Description string `json:"description"`
	AssetCount  int64  `json:"assetCount"`
	Shared      bool   `json:"shared"`
	AlbumUsers  []struct {
		Role string `json:"role"`
		User struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"user"`
	} `json:"albumUsers"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func (r albumRaw) project() AlbumRecord {
	out := AlbumRecord{
		ID: r.ID, Name: r.Name, Description: r.Description,
		AssetCount: r.AssetCount, Shared: r.Shared,
		AlbumUsers: make([]AlbumUser, 0, len(r.AlbumUsers)),
		CreatedAt:  r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	for _, u := range r.AlbumUsers {
		out.AlbumUsers = append(out.AlbumUsers, AlbumUser{Role: u.Role, ID: u.User.ID, Name: u.User.Name})
		if u.Role == "owner" {
			out.OwnerName, out.OwnerID = u.User.Name, u.User.ID
		}
	}
	return out
}

// Albums 列出 bearer 可见的相册(§6.9)。
func Albums(ctx context.Context, client *http.Client, baseURL, bearer string) ([]AlbumRecord, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "album listing requires the session bearer", "field", "bearer")
	}
	var raw []albumRaw
	if err := bearerGetJSON(ctx, client, baseURL, "/api/albums", bearer, &raw); err != nil {
		return nil, err
	}
	out := make([]AlbumRecord, len(raw))
	for i, r := range raw {
		out[i] = r.project()
	}
	return out, nil
}

// Album 读回一个相册(§6.9;id 缺席 = 不是钉定契约形状)。
func Album(ctx context.Context, client *http.Client, baseURL, bearer, albumID string) (AlbumRecord, error) {
	if bearer == "" {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album detail requires the session bearer", "field", "bearer")
	}
	var raw albumRaw
	if err := bearerGetJSON(ctx, client, baseURL, "/api/albums/"+albumID, bearer, &raw); err != nil {
		return AlbumRecord{}, err
	}
	if raw.ID == "" {
		return AlbumRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich album detail answered without an id (not the pinned contract shape)")
	}
	return raw.project(), nil
}

// CreateAlbum 建一个空相册并读回(§6.9;assetIds 不在创建时声明——成员
// 面未入 §6.15 产品路由,见文件头)。
func CreateAlbum(ctx context.Context, client *http.Client, baseURL, bearer, name, description string) (AlbumRecord, error) {
	if bearer == "" {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album creation requires the session bearer", "field", "bearer")
	}
	if name == "" {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album name is required", "field", "albumName")
	}
	var raw albumRaw
	if err := postJSON(ctx, client, baseURL, "/api/albums", bearer, struct {
		Name        string `json:"albumName"`
		Description string `json:"description,omitempty"`
	}{name, description}, &raw); err != nil {
		return AlbumRecord{}, err
	}
	if raw.ID == "" {
		return AlbumRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich album creation answered without an id (not the pinned contract shape)")
	}
	return raw.project(), nil
}

// AlbumUpdate 是相册的改面声明(nil = 不改;UpdateAlbumDto 的词)。
type AlbumUpdate struct {
	Name        *string
	Description *string
}

// UpdateAlbum 改相册(§6.9 PATCH;nil 字段不进请求体,上游部分更新)。
func UpdateAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID string, in AlbumUpdate) (AlbumRecord, error) {
	if bearer == "" {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album update requires the session bearer", "field", "bearer")
	}
	if in.Name == nil && in.Description == nil {
		return AlbumRecord{}, errs.E(errs.CodeSchemaInvalid, "album update changes nothing", "field", "albumName")
	}
	body := map[string]any{}
	if in.Name != nil {
		body["albumName"] = *in.Name
	}
	if in.Description != nil {
		body["description"] = *in.Description
	}
	var raw albumRaw
	if err := patchJSON(ctx, client, baseURL, "/api/albums/"+albumID, bearer, body, &raw); err != nil {
		return AlbumRecord{}, err
	}
	if raw.ID == "" {
		return AlbumRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich album update answered without an id (not the pinned contract shape)")
	}
	return raw.project(), nil
}

// DeleteAlbum 删除一个相册(§6.9;上游 204。相册删除只解除资产的相册
// 归属,不删资产本体——上游语义,调用方如实呈现)。
func DeleteAlbum(ctx context.Context, client *http.Client, baseURL, bearer, albumID string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "album deletion requires the session bearer", "field", "bearer")
	}
	target, err := probeBase(baseURL, "/api/albums/"+albumID)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	return doExpectStatus(ctx, client, req, http.StatusNoContent)
}
