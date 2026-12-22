package immich

// assets.go — §6.6 资源 / §6.7 上传 / §6.8 结构化搜索 / §6.13 资产写动词
// 的客户端面(naslo-6xx.8 契约测试矩阵的执行面;形状对固定版本 OpenAPI
// v3.2.4 钉定,实机钉死见 apps 的 immich 契约矩阵测试)。
//
// 固定版本 OpenAPI 事实(逐字核对 reference/immich open-api):
//   - POST /assets            multipart(必填 assetData/fileCreatedAt/
//     fileModifiedAt);201 = 新建,200 = 重复(体同形 {id,status});
//     security: bearer | cookie | api_key——数据面走用户 session bearer。
//   - GET  /assets/{id}       AssetResponseDto(宽 DTO,按最小结构解码)。
//   - POST /search/metadata   结构化筛选(体 {originalFileName:...});
//     响应 SearchAssetResponseDto {items,...}——DB 直查,确定性,不依赖
//     ML 索引(§6.8:smart/CLIP 归上游,结构化筛选是契约面)。
//   - GET  /assets/{id}/original | /thumbnail | /video/playback
//     原图/视频支持 Range/206(§6.6 逐字)。
//   - PUT  /assets            AssetBulkUpdateDto{ids*,isFavorite?,
//     visibility?,description?,…} → 204(批量写;naslo-6xx.18,§6.13
//     Favorites/归档的产品词面)。
//   - PUT  /assets/{id}       UpdateAssetDto{isFavorite?,visibility?,
//     description?,…} → 200 AssetResponseDto(单资产写,应答即更新后
//     完整资产——写后观察零成本)。
//   - DELETE /assets          AssetBulkDeleteDto{ids*,force} → 204;
//     force=false = 移入照片垃圾箱(§6.10 Trash;永久清除是
//     /trash/empty 的动词,不在本面)。
//
// 纪律:零持久化、零重试;bearer 是用户 session(数据面,§2.2 凭据分
// 层——管理 key 不读普通用户私有内容);错误消息携带观测事实,凭据
// 永不进错误。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"

	"naslo/internal/errs"
)

// MaxAssetBodyBytes 是资源面读上限(有界数据面;测试素材与缩略图远小
// 于该预算,超界即不是本契约的资源应答)。
const MaxAssetBodyBytes = 64 << 20

// UploadAssetInput 是 §6.7 的一次上传声明。AssetData 是原始字节(真实
// 上传面由调用方持有);Filename 可选(原始文件名);DurationMillis 仅
// 视频需要。
type UploadAssetInput struct {
	AssetData          []byte
	Filename           string
	FileCreatedAt      time.Time
	FileModifiedAt     time.Time
	ContentType        string
	DurationMillis     int64
	DeviceAssetID      string
	DeviceID           string
	ChecksumSHA1Header string // x-immich-checksum(可选,批量去重前置)
}

// UploadedAsset 是上传读回的最小观测(AssetMediaResponseDto:id+status)。
// Status 是上游去重判定词("created"/"duplicate"),如实透传不折算。
type UploadedAsset struct {
	ID     string
	Status string
}

// UploadAsset 以用户 session bearer 上传一个 asset 并读回 id
// (§6.7;201=新建、200=重复,两态都算上游受了,status 交调用方判定)。
//
// contract-test surface(naslo-0099):生产链路不经本函数(上传走
// UploadAssetStream/装配面);消费方是真栈契约矩阵
// (internal/domain/apps 的 immich_matrix_test)——保留勿当无主导出删。
func UploadAsset(ctx context.Context, client *http.Client, baseURL, bearer string, in UploadAssetInput) (UploadedAsset, error) {
	switch {
	case bearer == "":
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "asset upload requires the session bearer", "field", "bearer")
	case len(in.AssetData) == 0:
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "asset data is required", "field", "assetData")
	case in.FileCreatedAt.IsZero() || in.FileModifiedAt.IsZero():
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "file timestamps are required", "field", "fileCreatedAt/fileModifiedAt")
	}
	u, err := probeBase(baseURL, "/api/assets")
	if err != nil {
		return UploadedAsset{}, err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if in.Filename != "" {
		fw, ferr := mw.CreateFormFile("assetData", in.Filename)
		if ferr != nil {
			return UploadedAsset{}, errs.E(errs.CodeInternal, "immich: encode asset part")
		}
		if _, ferr = fw.Write(in.AssetData); ferr != nil {
			return UploadedAsset{}, errs.E(errs.CodeInternal, "immich: write asset part")
		}
		// filename 是 AssetMediaCreateDto 的显式属性(原始文件名的事实
		// 源;assetData 部件的 filename 属性不替代它——实机钉死:缺它
		// originalFileName 不落查询面,/search/metadata 按名查不到该
		// asset,见 apps 的 immich 契约矩阵测试)。
		_ = mw.WriteField("filename", in.Filename)
	} else {
		_ = mw.WriteField("assetData", string(in.AssetData))
	}
	_ = mw.WriteField("fileCreatedAt", in.FileCreatedAt.Format(time.RFC3339Nano))
	_ = mw.WriteField("fileModifiedAt", in.FileModifiedAt.Format(time.RFC3339Nano))
	if in.DurationMillis > 0 {
		_ = mw.WriteField("duration", fmt.Sprint(in.DurationMillis))
	}
	if err := mw.Close(); err != nil {
		return UploadedAsset{}, errs.E(errs.CodeInternal, "immich: seal multipart body")
	}

	req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(buf.Bytes()))
	if rerr != nil {
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "immich upload request is not buildable")
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+bearer)
	if in.ChecksumSHA1Header != "" {
		req.Header.Set("x-immich-checksum", in.ChecksumSHA1Header)
	}
	if client == nil {
		client = defaultHTTPClient(60 * time.Second)
	}
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 control.go 信封纪律)。
		log.Printf("immich: asset upload is unreachable: %v", derr)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked, "immich asset upload is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: upload response is unreadable: %v", rerr)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked, "immich upload response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream /api/assets response exceeds the %d-byte budget", MaxProbeBodyBytes)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich upload response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return UploadedAsset{}, upstreamStatusError("/api/assets", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ID == "" {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律);分诊回退措辞族保留。
		log.Printf("immich: upload answered without an asset id: body %q", clipBody(raw))
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked,
			"immich upload answered without an asset id (not the pinned contract shape)")
	}
	return UploadedAsset{ID: out.ID, Status: out.Status}, nil
}

// AssetBrief 是列表/详情读回的最小观测(AssetResponseDto 的最小投影;
// 上游多余字段不进产品层,§7.3)。
type AssetBrief struct {
	ID               string `json:"id"`
	OriginalFileName string `json:"originalFileName"`
	Type             string `json:"type"`
	OwnerID          string `json:"ownerId"`
	MimeType         string `json:"originalMimeType"`
}

// AssetDetail 读回一个 asset 的详情(§6.6;宽 DTO 最小解码,id 缺席 =
// 不是钉定契约形状)。
//
// contract-test surface(naslo-0099):生产链路不经本函数(详情走
// GetAsset);消费方是真栈契约矩阵(internal/domain/apps 的
// immich_matrix_test)——保留勿当无主导出删。
func AssetDetail(ctx context.Context, client *http.Client, baseURL, bearer, assetID string) (AssetBrief, error) {
	var out AssetBrief
	if err := bearerGetJSON(ctx, client, baseURL, "/api/assets/"+url.PathEscape(assetID), bearer, &out); err != nil {
		return AssetBrief{}, err
	}
	if out.ID == "" {
		return AssetBrief{}, errs.E(errs.CodeDependencyBlocked,
			"immich asset detail answered without an id (not the pinned contract shape)")
	}
	return out, nil
}

// SearchAssetsByOriginalFileName 以原始文件名做结构化筛选(§6.8
// /search/metadata;DB 直查确定性,不依赖 ML 索引)。请求走 v3.2.0+ 的
// 结构化 filter(顶层 originalFileName 过滤器在 v3.2.0 已 deprecated,
// 实机对 v3.2.4 不再命中);响应是 SearchResponseDto{assets:{items}}——
// 嵌套形状按固定版本 OpenAPI 逐字(实机钉死见 apps 的 immich 契约矩
// 阵)。返回的 items 与调用方 session 的可见域一致——他人私有 asset 不
// 出现(§11.1)。
//
// contract-test surface(naslo-0099):生产链路不经本函数;消费方是真栈
// 契约矩阵(internal/domain/apps 的 immich_matrix_test)——保留勿当无
// 主导出删。
func SearchAssetsByOriginalFileName(ctx context.Context, client *http.Client, baseURL, bearer, name string) ([]AssetBrief, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "asset search requires the session bearer", "field", "bearer")
	}
	body, err := json.Marshal(map[string]any{
		"filter": map[string]any{
			"originalFileName": map[string]any{"eq": name},
		},
	})
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "immich: encode metadata search")
	}
	var out struct {
		Assets struct {
			Items []AssetBrief `json:"items"`
		} `json:"assets"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/search/metadata", bearer, json.RawMessage(body), &out); err != nil {
		return nil, err
	}
	return out.Assets.Items, nil
}

// AssetFile 以用户 session bearer 取一个资源面应答(§6.6 original/
// thumbnail/video;extraHdr 携带 Range 等头)。返回状态码、应答头与有界
// 体——Range/206 判定是调用方的矩阵断言,本函数不折算。
//
// contract-test surface(naslo-0099):生产链路不经本函数(资源流走
// StreamAssetFile);消费方是真栈契约矩阵(internal/domain/apps 的
// immich_matrix_test)——保留勿当无主导出删。
func AssetFile(ctx context.Context, client *http.Client, baseURL, bearer, path string, extraHdr http.Header) (int, http.Header, []byte, error) {
	if bearer == "" {
		return 0, nil, nil, errs.E(errs.CodeSchemaInvalid, "asset file fetch requires the session bearer", "field", "bearer")
	}
	target, err := probeBase(baseURL, path)
	if err != nil {
		return 0, nil, nil, err
	}
	if client == nil {
		client = defaultHTTPClient(60 * time.Second)
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if rerr != nil {
		return 0, nil, nil, errs.E(errs.CodeSchemaInvalid, "immich asset request is not buildable")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	for k, vs := range extraHdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", path, derr)
		return 0, nil, nil, errs.E(errs.CodeDependencyBlocked, "immich asset endpoint is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxAssetBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: upstream %s body is unreadable: %v", path, rerr)
		return 0, nil, nil, errs.E(errs.CodeDependencyBlocked, "immich asset body is unreadable")
	}
	if len(raw) > MaxAssetBodyBytes {
		log.Printf("immich: upstream %s body exceeds the %d-byte budget", path, MaxAssetBodyBytes)
		return resp.StatusCode, resp.Header, raw, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich asset body exceeds the %d-byte budget (not the declared endpoint)", MaxAssetBodyBytes))
	}
	return resp.StatusCode, resp.Header, raw, nil
}

// bearerGetJSON 是详情面的公共形状(bearer 必带;非 2xx 观测事实进错误)。
func bearerGetJSON(ctx context.Context, client *http.Client, baseURL, path, bearer string, out any) error {
	target, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(10 * time.Second)
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", path, derr)
		return errs.E(errs.CodeDependencyBlocked, "immich endpoint is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: upstream %s response is unreadable: %v", path, rerr)
		return errs.E(errs.CodeDependencyBlocked, "immich response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s response exceeds the %d-byte budget", path, MaxProbeBodyBytes)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return upstreamStatusError(path, resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		// 形状漂移的观测细节(路由/体片段)只进服务端日志,信封保留分诊
		// 回退措辞族与状态码——上游体词不进 wire 细节(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d with a body outside the pinned contract shape: body %q",
			path, resp.StatusCode, clipBody(raw))
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response is not the pinned contract shape: HTTP %d", resp.StatusCode))
	}
	return nil
}

// AssetPersonRef 是资产详情里的人物引用(AssetResponseDto.people 的最小
// 投影;v3.2.4 PersonResponseDto 无资产计数词,计数缺席是诚实事实)。
type AssetPersonRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AssetRecord 是 AssetResponseDto 的最小投影(§6.11:EXIF/拍摄时间/位置/
// 描述的事实源是 Immich;宽 DTO 不越边界)。DurationSeconds 是上游的整秒
// 词(v3.2.4 逐字);OCR 不在本记录——/assets/{id}/ocr 是独立端点,按需
// 取(见 AssetOCR)。Thumbhash 是上游缩略图版本词(base64 逐字,naslo-
// 6xx.30:官方客户端以 c=<thumbhash> 作缩略 URL 缓存键——上游缩略应答是
// 硬缓存 Cache-Control max-age=86400+SWR,实机 v3.2.4 逐字;本词只透传
// 不折算,null/缺席 = 空串)。
type AssetRecord struct {
	ID               string
	Type             string
	OriginalFileName string
	OwnerID          string
	MimeType         string
	FileCreatedAt    string
	FileModifiedAt   string
	DurationSeconds  int64
	IsFavorite       bool
	IsArchived       bool
	IsTrashed        bool
	Visibility       string
	Checksum         string
	Thumbhash        string
	City             string
	Country          string
	Description      string
	TakenAt          string
	People           []AssetPersonRef
}

// assetRecordRaw 是线上解码形状(AssetResponseDto 逐字词;宽 DTO 多余
// 字段在解码层即弃)。
type assetRecordRaw struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	OriginalFileName string `json:"originalFileName"`
	OwnerID          string `json:"ownerId"`
	OriginalMimeType string `json:"originalMimeType"`
	FileCreatedAt    string `json:"fileCreatedAt"`
	FileModifiedAt   string `json:"fileModifiedAt"`
	Duration         int64  `json:"duration"`
	IsFavorite       bool   `json:"isFavorite"`
	IsArchived       bool   `json:"isArchived"`
	IsTrashed        bool   `json:"isTrashed"`
	Visibility       string `json:"visibility"`
	Checksum         string `json:"checksum"`
	Thumbhash        string `json:"thumbhash"`
	ExifInfo         struct {
		City             string `json:"city"`
		Country          string `json:"country"`
		Description      string `json:"description"`
		DateTimeOriginal string `json:"dateTimeOriginal"`
	} `json:"exifInfo"`
	People []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"people"`
}

func (r assetRecordRaw) project() AssetRecord {
	out := AssetRecord{
		ID: r.ID, Type: r.Type, OriginalFileName: r.OriginalFileName, OwnerID: r.OwnerID,
		MimeType: r.OriginalMimeType, FileCreatedAt: r.FileCreatedAt, FileModifiedAt: r.FileModifiedAt,
		DurationSeconds: r.Duration, IsFavorite: r.IsFavorite,
		IsArchived: r.IsArchived, IsTrashed: r.IsTrashed,
		Visibility: r.Visibility, Checksum: r.Checksum, Thumbhash: r.Thumbhash,
		City: r.ExifInfo.City, Country: r.ExifInfo.Country,
		Description: r.ExifInfo.Description, TakenAt: r.ExifInfo.DateTimeOriginal,
	}
	for _, p := range r.People {
		out.People = append(out.People, AssetPersonRef{ID: p.ID, Name: p.Name})
	}
	return out
}

// GetAsset 读回一个资产的完整详情投影(§6.6/§6.11;id 缺席 = 不是钉定
// 契约形状)。
func GetAsset(ctx context.Context, client *http.Client, baseURL, bearer, assetID string) (AssetRecord, error) {
	var raw assetRecordRaw
	if err := bearerGetJSON(ctx, client, baseURL, "/api/assets/"+url.PathEscape(assetID), bearer, &raw); err != nil {
		return AssetRecord{}, err
	}
	if raw.ID == "" {
		return AssetRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich asset detail answered without an id (not the pinned contract shape)")
	}
	return raw.project(), nil
}

// AssetPatch 是资产写动词的声明词表(naslo-6xx.18;§6.13 契约内:收藏/
// 归档/描述;指针词 nil = 不改)。Visibility 是 AssetVisibility 词
// (archive|timeline|hidden|locked);"归档/取消归档"的产品词义折算在装
// 配层(archived → visibility archive/timeline),本面只钉上游词。
type AssetPatch struct {
	IsFavorite  *bool
	Visibility  string
	Description *string
}

// assetVisibilityWord 钉 AssetVisibility 词表(固定版本 OpenAPI 逐字;
// 词表外输入是面内 schema 拒绝,不打上游)。
func assetVisibilityWord(w string) bool {
	switch w {
	case "archive", "timeline", "hidden", "locked":
		return true
	}
	return false
}

// validateAssetPatch 是写动词的公共准入:bearer、至少一个变更词、词表。
func validateAssetPatch(bearer string, patch AssetPatch) error {
	switch {
	case bearer == "":
		return errs.E(errs.CodeSchemaInvalid, "asset update requires the session bearer", "field", "bearer")
	case patch.Visibility != "" && !assetVisibilityWord(patch.Visibility):
		return errs.E(errs.CodeSchemaInvalid,
			"asset visibility must be one of archive|timeline|hidden|locked", "field", "visibility")
	case patch.IsFavorite == nil && patch.Visibility == "" && patch.Description == nil:
		return errs.E(errs.CodeSchemaInvalid, "asset patch changes nothing")
	}
	return nil
}

// UpdateAssets 批量写资产词(PUT /api/assets;AssetBulkUpdateDto 最小词:
// ids* + isFavorite/visibility/description;上游 204 无体——写后观察由
// 调用方按需读回,本面不假装知道上游写完的样子)。
func UpdateAssets(ctx context.Context, client *http.Client, baseURL, bearer string, ids []string, patch AssetPatch) error {
	if len(ids) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "asset update needs at least one asset id", "field", "ids")
	}
	if err := validateAssetPatch(bearer, patch); err != nil {
		return err
	}
	body := struct {
		IDs         []string `json:"ids"`
		IsFavorite  *bool    `json:"isFavorite,omitempty"`
		Visibility  string   `json:"visibility,omitempty"`
		Description *string  `json:"description,omitempty"`
	}{IDs: ids, IsFavorite: patch.IsFavorite, Visibility: patch.Visibility, Description: patch.Description}
	return bearerWriteJSON(ctx, client, baseURL, http.MethodPut, "/api/assets", bearer, body, exact(http.StatusNoContent), nil)
}

// UpdateAsset 单资产写并读回(PUT /api/assets/{id};UpdateAssetDto 最小词;
// 上游 200 应答更新后完整 AssetResponseDto——按详情同款最小结构解码,
// 读回即观察,原则 1)。
func UpdateAsset(ctx context.Context, client *http.Client, baseURL, bearer, assetID string, patch AssetPatch) (AssetRecord, error) {
	if err := validateAssetPatch(bearer, patch); err != nil {
		return AssetRecord{}, err
	}
	body := struct {
		IsFavorite  *bool   `json:"isFavorite,omitempty"`
		Visibility  string  `json:"visibility,omitempty"`
		Description *string `json:"description,omitempty"`
	}{IsFavorite: patch.IsFavorite, Visibility: patch.Visibility, Description: patch.Description}
	var raw assetRecordRaw
	if err := bearerWriteJSON(ctx, client, baseURL, http.MethodPut,
		"/api/assets/"+url.PathEscape(assetID), bearer, body, ok2xx, &raw); err != nil {
		return AssetRecord{}, err
	}
	if raw.ID == "" {
		return AssetRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich asset update answered without an id (not the pinned contract shape)")
	}
	return raw.project(), nil
}

// DeleteAssets 把资产移入照片垃圾箱(DELETE /api/assets;
// AssetBulkDeleteDto{ids*,force};force=false = 回收站语义,§6.10 Trash;
// 永久清除是 /trash/empty 的动词,不在这里)。
func DeleteAssets(ctx context.Context, client *http.Client, baseURL, bearer string, ids []string) error {
	switch {
	case bearer == "":
		return errs.E(errs.CodeSchemaInvalid, "asset delete requires the session bearer", "field", "bearer")
	case len(ids) == 0:
		return errs.E(errs.CodeSchemaInvalid, "asset delete needs at least one asset id", "field", "ids")
	}
	body := struct {
		IDs   []string `json:"ids"`
		Force bool     `json:"force"`
	}{IDs: ids}
	return bearerWriteJSON(ctx, client, baseURL, http.MethodDelete, "/api/assets", bearer, body, exact(http.StatusNoContent), nil)
}

// bearerWriteJSON 是资产写动词的公共形状(bearer PUT/DELETE;体 JSON;逐
// 码接受集由调用方钉;out 非 nil 时按钉定结构解码)。与 control.go 的
// patchJSON 同构——PATCH 面已在那里收口,这里不复用不扩散(patchJSON
// 钉死 MethodPATCH;写集纪律:本文件自足,不改 control.go 形状)。
func bearerWriteJSON(ctx context.Context, client *http.Client, baseURL, method, path, bearer string,
	in any, accepted func(int) bool, out any) error {
	u, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	raw, merr := json.Marshal(in)
	if merr != nil {
		return errs.E(errs.CodeInternal, "immich request is not encodable")
	}
	req, rerr := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(raw))
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	return doExpectStatusDecoded(ctx, client, req, accepted, out)
}

// AssetOCRLine 是一条 OCR 观测(AssetOcrResponseDto 的最小投影)。
type AssetOCRLine struct {
	Text string `json:"text"`
}

// AssetOCR 读回一个资产的 OCR 数据(§6.11 GET /assets/{id}/ocr;空数组
// = 上游未产出 OCR,诚实缺席不是错误)。
func AssetOCR(ctx context.Context, client *http.Client, baseURL, bearer, assetID string) ([]AssetOCRLine, error) {
	var out []AssetOCRLine
	if err := bearerGetJSON(ctx, client, baseURL, "/api/assets/"+url.PathEscape(assetID)+"/ocr", bearer, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UploadCheckItem 是上传前去重检查清单里的一项(AssetBulkUploadCheckItem:
// checksum 是客户端算好的 SHA-1,hex 或 base64 词法;id 是客户端回声键)。
type UploadCheckItem struct {
	ID       string
	Checksum string
}

// UploadCheckResult 是一项检查结论(AssetBulkUploadCheckResult 逐字:
// action accept|reject;reject 时 reason duplicate|unsupported-format;
// assetId/isTrashed 是命中重复时的既有资产事实)。Duplicate 的词义映射
// 在调用方(本面如实透传,不二次推断)。
type UploadCheckResult struct {
	ID        string
	AssetID   string
	Action    string
	Reason    string
	IsTrashed bool
}

// BulkUploadCheck 转发批量去重检查(§6.7 逐字:客户端算 SHA-1,server
// 转发 POST /assets/bulk-upload-check;空清单在面内拒绝)。
func BulkUploadCheck(ctx context.Context, client *http.Client, baseURL, bearer string, items []UploadCheckItem) ([]UploadCheckResult, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "upload check requires the session bearer", "field", "bearer")
	}
	if len(items) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "upload check needs at least one asset", "field", "assets")
	}
	payload := struct {
		Assets []struct {
			ID       string `json:"id"`
			Checksum string `json:"checksum"`
		} `json:"assets"`
	}{Assets: make([]struct {
		ID       string `json:"id"`
		Checksum string `json:"checksum"`
	}, len(items))}
	for i, it := range items {
		if it.ID == "" || it.Checksum == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"upload check items need both id and checksum", "field", "assets", "index", fmt.Sprint(i))
		}
		payload.Assets[i].ID, payload.Assets[i].Checksum = it.ID, it.Checksum
	}
	var out struct {
		Results []struct {
			ID        string `json:"id"`
			AssetID   string `json:"assetId"`
			Action    string `json:"action"`
			Reason    string `json:"reason"`
			IsTrashed bool   `json:"isTrashed"`
		} `json:"results"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/assets/bulk-upload-check", bearer, payload, &out); err != nil {
		return nil, err
	}
	results := make([]UploadCheckResult, len(out.Results))
	for i, r := range out.Results {
		results[i] = UploadCheckResult{ID: r.ID, AssetID: r.AssetID, Action: r.Action, Reason: r.Reason, IsTrashed: r.IsTrashed}
	}
	return results, nil
}

// UploadMeta 是流式上传的声明元数据(§6.7 词表;时间词是调用方已定宽的
// 上游词法,本面透传不折算)。
type UploadMeta struct {
	Filename       string
	FileCreatedAt  string
	FileModifiedAt string
	Duration       string
	IsFavorite     bool
}

// UploadAssetStream 以流式 multipart 上传一个 asset(§6.7/§11.4:字节流
// 直穿,不整文件缓冲)。边界固定的 multipart 经 io.Pipe 边写边发;上游
// 提前应答(4xx)时写侧管道断裂,应答照常读回 typed 上抛。201 = 新建,
// 200 = 重复,两态都算上游受了(status 交调用方判定)。
func UploadAssetStream(ctx context.Context, client *http.Client, baseURL, bearer string,
	meta UploadMeta, checksum, _contentType string, src io.Reader) (UploadedAsset, error) {
	switch {
	case bearer == "":
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "asset upload requires the session bearer", "field", "bearer")
	case meta.Filename == "":
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "asset filename is required", "field", "filename")
	case meta.FileCreatedAt == "" || meta.FileModifiedAt == "":
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "file timestamps are required", "field", "fileCreatedAt/fileModifiedAt")
	case src == nil:
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "asset body is required", "field", "assetData")
	}
	u, err := probeBase(baseURL, "/api/assets")
	if err != nil {
		return UploadedAsset{}, err
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	// 写侧:表单词逐字(与 UploadAsset 的钉定面同源);边界在
	// FormDataContentType 里已定,主协程先行取词再启动写侧。
	ct := mw.FormDataContentType()
	if client == nil {
		client = defaultHTTPClient(0) // 流面不设墙钟:ctx 取消传播
	}
	// 先建请求,后启动写侧(naslo-zsiw):构建失败时 goroutine 根本不
	// 启动,不存在无人消费的 pipe 写侧;一旦启动,其后所有路径都直达
	// client.Do——Do 失败或上游提前应答由 transport 关断 body 解阻写
	// 侧,管道生命周期再无泄漏窗口。
	req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, u, pr)
	if rerr != nil {
		return UploadedAsset{}, errs.E(errs.CodeSchemaInvalid, "immich upload request is not buildable")
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+bearer)
	if checksum != "" {
		req.Header.Set("x-immich-checksum", checksum)
	}
	go func() {
		if ferr := writeAssetMetaFields(mw, meta); ferr != nil {
			_ = pw.CloseWithError(ferr)
			return
		}
		fw, ferr := mw.CreateFormFile("assetData", meta.Filename)
		if ferr != nil {
			_ = pw.CloseWithError(ferr)
			return
		}
		if _, cerr := io.Copy(fw, src); cerr != nil {
			_ = pw.CloseWithError(cerr)
			return
		}
		_ = pw.CloseWithError(mw.Close())
	}()
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 control.go 信封纪律)。
		log.Printf("immich: asset upload is unreachable: %v", derr)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked, "immich asset upload is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: upload response is unreadable: %v", rerr)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked, "immich upload response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream /api/assets response exceeds the %d-byte budget", MaxProbeBodyBytes)
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich upload response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return UploadedAsset{}, upstreamStatusError("/api/assets", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ID == "" {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律);分诊回退措辞族保留。
		log.Printf("immich: upload answered without an asset id: body %q", clipBody(raw))
		return UploadedAsset{}, errs.E(errs.CodeDependencyBlocked,
			"immich upload answered without an asset id (not the pinned contract shape)")
	}
	return UploadedAsset{ID: out.ID, Status: out.Status}, nil
}

// writeAssetMetaFields 写上传的声明词(§6.7:filename 是原始文件名事实
// 源,assetData 部件的 filename 属性不替代它——实机钉死,见 apps 契约
// 矩阵;isFavorite 恒送,确定性好过缺省歧义)。
func writeAssetMetaFields(mw *multipart.Writer, meta UploadMeta) error {
	for _, f := range []struct{ k, v string }{
		{"filename", meta.Filename},
		{"fileCreatedAt", meta.FileCreatedAt},
		{"fileModifiedAt", meta.FileModifiedAt},
	} {
		if err := mw.WriteField(f.k, f.v); err != nil {
			return err
		}
	}
	fav := "false"
	if meta.IsFavorite {
		fav = "true"
	}
	if err := mw.WriteField("isFavorite", fav); err != nil {
		return err
	}
	if meta.Duration != "" {
		return mw.WriteField("duration", meta.Duration)
	}
	return nil
}

// streamHeaders 是流式应答只保留的合法头(§8;jellyfin gateway 同款清单:
// Range/206 面的 Content-Range/Accept-Ranges 必须原样到达浏览器)。
// Cache-Control 在册(naslo-ecpcn ①):缩略图的上游应答是 24h 硬缓存
// (实机 v3.2.4 固定词形,见 AssetRecord.Thumbhash 注),白名单丢掉它
// 会让浏览器退启发式缓存、放大回源流量——photos.go 注释宣称「缓存策略
// 由流面应答头白名单原样透传」只有列进本表才成立。
// 透传上游 Content-Type 之外,字节响应一律补 X-Content-Type-Options:
// nosniff(internal/api/files_preview.go 同款响应面纪律,naslo-zp23):
// naslo_csrf cookie 因双提交回显非 HttpOnly、Path=/,上游若以 text/html
// 类应答(被妥协实例或损坏资产)在 NAS 同源渲染即是类型混淆面——nosniff
// 让浏览器只按声明的 Content-Type 处理字节。
var streamHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Cache-Control"}

// StreamAssetFile 以用户 session bearer 取一个资源并把字节流式写回 w
// (§6.6 original/thumbnail/video/backup 文件;Range/If-Range 透传,
// 206/200 如实转发)。错误一律在写响应头之前 typed 上抛;流一旦开始
// (2xx 已写头),写侧失败由 net/http 关断连接。3xx 不跟随(redirect
// 不得成为绕过路径);4xx/5xx typed 上抛,凭据永不进错误。
func StreamAssetFile(ctx context.Context, client *http.Client, baseURL, bearer, path string,
	extraHdr http.Header, w http.ResponseWriter) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "asset stream requires the session bearer", "field", "bearer")
	}
	target, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(0) // 流面不设墙钟:ctx 取消传播
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich asset request is not buildable")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	for _, h := range []string{"Range", "If-Range"} {
		if v := extraHdr.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", path, derr)
		return errs.E(errs.CodeDependencyBlocked, "immich asset endpoint is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich %s answered with an unexpected redirect %d; not followed", path, resp.StatusCode))
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
		return upstreamStatusError(path, resp.StatusCode, raw)
	}
	for _, h := range streamHeaders {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	// naslo-zp23:字节响应一律 nosniff(写头纪律见 streamHeaders 注释)。
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return nil
}
