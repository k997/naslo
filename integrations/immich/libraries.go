package immich

// libraries.go — §6.12 External Library 客户端面(管理面:x-api-key)。
// 固定版本 OpenAPI(v3.2.4):
//
//	POST   /api/libraries            → 201(CreateLibraryDto:ownerId*)
//	GET    /api/libraries            → LibraryResponseDto[]
//	PUT    /api/libraries/{id}       → 200(UpdateLibraryDto——上游 3.2.4
//	    的公开 controller 契约以 PUT 为准,§6.12 逐字;Naslo 产品 API 的
//	    PATCH 语义由装配适配器折算,上游细节不外泄)
//	DELETE /api/libraries/{id}       → 204
//	POST   /libraries/{id}/scan      → 204(入队;扫描无同步完成语义)
//	POST   /libraries/{id}/validate  → 200(ValidateLibraryDto)
//	GET    /libraries/{id}/statistics→ LibraryStatsResponseDto
//
// 面内裁决:External Library 的 owner 显式选择(§6.2.2 逐字)是管理面
// 事实——为本产品的授权模型代持选 owner,凭据层走管理 key(§2.2),不
// 用映射用户 session。挂载路径(/naslo/photos/external/<folderID>)由策
// 面派生(immich.go ExternalRoot;容器内只读 ro 挂载),本面只收派生后
// 的 importPaths,不接受任意路径。
//
// 删除语义(§6.12 逐字):删除 External Library 只解除 Immich 对该图库
// 的索引关系,不删 Shared Folder 原文件。validate(固定版本契约的
// POST /libraries/{id}/validate 需已存在的图库 id,没有"建库前"问询形)
// 与 statistics 在本产品面无消费方,按工程纪律 10 不预建——客户端面随
// 其消费面同落(naslo-0099:无接线的 Library/ValidateLibraryImport 已删)。

import (
	"context"
	"net/http"
	"net/url"
	"path"

	"naslo/internal/errs"
)

// libraryIDPath 钉 library id 进路径的词形门(naslo-l60k;albumIDPath
// 同款:同一 v3.2.4 UUID 文法,复用 albums.go 的 albumUUIDv4 词形)。词形
// 外的 id(含路径分隔符/上跳段)是面内 schema 拒绝,一次上游请求都不发
// 生——api 层 UUID 门之后,本面是这条路径唯一的纵深防御腿;词形内再
// PathEscape 兜底。
func libraryIDPath(libraryID string) (string, error) {
	if !albumUUIDv4.MatchString(libraryID) {
		return "", errs.E(errs.CodeSchemaInvalid, "library id must be an Immich v3.2.4 UUID", "field", "libraryId")
	}
	return "/api/libraries/" + url.PathEscape(libraryID), nil
}

// LibraryRecord 是 LibraryResponseDto 的最小投影。
type LibraryRecord struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	OwnerID           string   `json:"ownerId"`
	ImportPaths       []string `json:"importPaths"`
	ExclusionPatterns []string `json:"exclusionPatterns"`
	AssetCount        int64    `json:"assetCount"`
	CreatedAt         string   `json:"createdAt"`
	UpdatedAt         string   `json:"updatedAt"`
}

// ExternalImportPath 由 Shared Folder 稳定 ID 派生容器内挂载路径(§6.2.2
// 策展事实;folderID 文法由调用方的策展面准入,这里只做词拼接)。
func ExternalImportPath(folderID string) string {
	return path.Join(ExternalRoot, folderID)
}

// Libraries 列出实例的全部图库(§6.12;管理面观测)。
func Libraries(ctx context.Context, client *http.Client, baseURL, apiKey string) ([]LibraryRecord, error) {
	if apiKey == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "library listing requires the management key", "field", "apiKey")
	}
	var out []LibraryRecord
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodGet, "/api/libraries", apiKey, nil, ok2xx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// LibraryCreateInput 是建库声明(§6.12 body 逐字:ownerId 必填;
// importPaths 是策展派生路径;exclusionPatterns 透传)。
type LibraryCreateInput struct {
	OwnerID           string
	Name              string
	ImportPaths       []string
	ExclusionPatterns []string
}

// CreateLibrary 建一个 External Library 并读回(§6.12;201)。
func CreateLibrary(ctx context.Context, client *http.Client, baseURL, apiKey string, in LibraryCreateInput) (LibraryRecord, error) {
	switch {
	case apiKey == "":
		return LibraryRecord{}, errs.E(errs.CodeSchemaInvalid, "library creation requires the management key", "field", "apiKey")
	case in.OwnerID == "":
		return LibraryRecord{}, errs.E(errs.CodeSchemaInvalid, "library owner is required", "field", "ownerId")
	}
	var out LibraryRecord
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodPost, "/api/libraries", apiKey, struct {
		OwnerID           string   `json:"ownerId"`
		Name              string   `json:"name,omitempty"`
		ImportPaths       []string `json:"importPaths,omitempty"`
		ExclusionPatterns []string `json:"exclusionPatterns,omitempty"`
	}{in.OwnerID, in.Name, in.ImportPaths, in.ExclusionPatterns}, exact(http.StatusCreated), &out); err != nil {
		return LibraryRecord{}, err
	}
	if out.ID == "" {
		return LibraryRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich library creation answered without an id (not the pinned contract shape)")
	}
	return out, nil
}

// LibraryUpdate 是改库声明(nil = 不改;UpdateLibraryDto 词:name/
// importPaths/exclusionPatterns)。
type LibraryUpdate struct {
	Name              *string
	ImportPaths       *[]string
	ExclusionPatterns *[]string
}

// UpdateLibrary 改库(§6.12 PUT;nil 字段不进请求体)。
func UpdateLibrary(ctx context.Context, client *http.Client, baseURL, apiKey, libraryID string, in LibraryUpdate) (LibraryRecord, error) {
	if apiKey == "" {
		return LibraryRecord{}, errs.E(errs.CodeSchemaInvalid, "library update requires the management key", "field", "apiKey")
	}
	if in.Name == nil && in.ImportPaths == nil && in.ExclusionPatterns == nil {
		return LibraryRecord{}, errs.E(errs.CodeSchemaInvalid, "library update changes nothing", "field", "name")
	}
	body := map[string]any{}
	if in.Name != nil {
		body["name"] = *in.Name
	}
	if in.ImportPaths != nil {
		body["importPaths"] = *in.ImportPaths
	}
	if in.ExclusionPatterns != nil {
		body["exclusionPatterns"] = *in.ExclusionPatterns
	}
	var out LibraryRecord
	p, err := libraryIDPath(libraryID)
	if err != nil {
		return LibraryRecord{}, err
	}
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodPut, p, apiKey, body, ok2xx, &out); err != nil {
		return LibraryRecord{}, err
	}
	if out.ID == "" {
		return LibraryRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich library update answered without an id (not the pinned contract shape)")
	}
	return out, nil
}

// DeleteLibrary 删除一个图库(§6.12;204。只解除索引关系,不删 Shared
// Folder 原文件——上游语义,调用方如实呈现)。
func DeleteLibrary(ctx context.Context, client *http.Client, baseURL, apiKey, libraryID string) error {
	if apiKey == "" {
		return errs.E(errs.CodeSchemaInvalid, "library deletion requires the management key", "field", "apiKey")
	}
	p, err := libraryIDPath(libraryID)
	if err != nil {
		return err
	}
	return apiKeyDoJSON(ctx, client, baseURL, http.MethodDelete, p, apiKey, nil, exact(http.StatusNoContent), nil)
}

// ScanLibrary 入队一次图库扫描(§6.12;204 = 已入队。v3.2.4 钉定契约无
// 每图库扫描进度词,"已入队"就是本面的全部诚实观测——进度折算是下游
// 裁决,不是本面编造)。
func ScanLibrary(ctx context.Context, client *http.Client, baseURL, apiKey, libraryID string) error {
	if apiKey == "" {
		return errs.E(errs.CodeSchemaInvalid, "library scan requires the management key", "field", "apiKey")
	}
	base, err := libraryIDPath(libraryID)
	if err != nil {
		return err
	}
	return apiKeyDoJSON(ctx, client, baseURL, http.MethodPost, base+"/scan", apiKey, nil, exact(http.StatusNoContent), nil)
}
