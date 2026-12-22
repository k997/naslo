package immich

// timeline.go — §6.6 时间线客户端面。固定版本 OpenAPI(v3.2.4):
//
//	GET /api/timeline/buckets → TimeBucketsResponseDto[]
//	    [{timeBucket: "YYYY-MM-DD"(桶首日), count}]
//	GET /api/timeline/bucket?timeBucket=… → TimeBucketAssetResponseDto
//	    (列式对象:id/isTrashed/visibility/… 各为平行数组——v3.2.4 钉定
//	    形状,实机逐字核对见 assets_mutation_vertical_test.go)
//
// 两端点的查询过滤词逐字(固定版本 OpenAPI):isTrashed、visibility
// (AssetVisibility:archive|timeline|hidden|locked)、isFavorite、
// personId、albumId、order(AssetOrder:asc|desc)。§6.13 的
// Favorites/Trash/归档视图靠过滤词下推实现,naslo-6xx.18 起透传——
// 零值字段不进 URL,上游缺省语义由真 docker 竖切实钉,本面不猜
// (lessons 原则 9)。
//
// bearer 是用户 session(数据面):桶与桶内资产随调用方 session 的可见
// 域(他人私有资产不出现在应答,§11.1)。前端按桶虚拟化时间线,Naslo
// 不再建照片索引(§6.6 逐字);桶词(YYYY-MM-DD)如实透传,不折算时区。

import (
	"context"
	"net/http"
	"net/url"

	"naslo/internal/errs"
)

// AssetRef 是一个资产的稳定引用(时间线桶/回忆/上传读回共用的最小形状)。
// Thumbhash 是上游缩略图版本词(base64 逐字,naslo-p72a 接 naslo-6xx.30:
// 官方客户端以 c=<thumbhash> 作缩略 URL 缓存键——上游缩略应答是硬缓存,
// 实机 v3.2.4 逐字;本词只透传不折算,null/缺席 = 空串)。
type AssetRef struct {
	ID        string `json:"id"`
	Thumbhash string `json:"thumbhash,omitempty"`
}

// TimelineBucket 是一个时间线桶的最小观测(§6.6)。
type TimelineBucket struct {
	TimeBucket string `json:"timeBucket"`
	Count      int64  `json:"count"`
}

// TimelineFilter 是时间线过滤词(§6.13 视图面的客户端形状;字段词是上
// 游查询词的镜像,零值 = 不声明该过滤,不猜上游缺省)。
type TimelineFilter struct {
	IsTrashed  *bool
	Visibility string // AssetVisibility 词:archive|timeline|hidden|locked
	IsFavorite *bool
	PersonID   string
	AlbumID    string
	Order      string // AssetOrder 词:asc|desc
}

// query 把过滤词折成钉定查询词(词表外 visibility/order 面内 schema 拒
// 绝,不打上游;bool 指针如实序列化,false 也是声明)。
func (f TimelineFilter) query() (url.Values, error) {
	v := url.Values{}
	if f.Visibility != "" && !assetVisibilityWord(f.Visibility) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"timeline visibility must be one of archive|timeline|hidden|locked", "field", "visibility")
	}
	switch f.Order {
	case "", "asc", "desc":
	default:
		return nil, errs.E(errs.CodeSchemaInvalid,
			"timeline order must be asc or desc", "field", "order")
	}
	if f.IsTrashed != nil {
		v.Set("isTrashed", boolWord(*f.IsTrashed))
	}
	if f.Visibility != "" {
		v.Set("visibility", f.Visibility)
	}
	if f.IsFavorite != nil {
		v.Set("isFavorite", boolWord(*f.IsFavorite))
	}
	if f.PersonID != "" {
		v.Set("personId", f.PersonID)
	}
	if f.AlbumID != "" {
		v.Set("albumId", f.AlbumID)
	}
	if f.Order != "" {
		v.Set("order", f.Order)
	}
	return v, nil
}

// boolWord 是查询词的 bool 词法(上游查询面小写词)。
func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// timelinePath 把钉定路径与过滤词拼成目标(query 空时保持裸路径)。
func timelinePath(base string, f TimelineFilter) (string, error) {
	q, err := f.query()
	if err != nil {
		return "", err
	}
	if enc := q.Encode(); enc != "" {
		return base + "?" + enc, nil
	}
	return base, nil
}

// TimelineBuckets 读回 bearer 用户按过滤词圈定的时间线桶(§6.6;前端按
// 桶再取资产,本面不做二次聚合)。filters 至多一个,零个 = 不过滤(上游
// 缺省),多个是面内 schema 拒绝——可变参保持零过滤调用面稳定,不是多
// 过滤叠加。
func TimelineBuckets(ctx context.Context, client *http.Client, baseURL, bearer string, filters ...TimelineFilter) ([]TimelineBucket, error) {
	f, err := timelineFilter(filters)
	if err != nil {
		return nil, err
	}
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "timeline buckets require the session bearer", "field", "bearer")
	}
	target, err := timelinePath("/api/timeline/buckets", f)
	if err != nil {
		return nil, err
	}
	var out []TimelineBucket
	if err := bearerGetJSON(ctx, client, baseURL, target, bearer, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// timelineFilter 收口可变参过滤词(与 service 面同裁决:零个 = 不过滤,
// 多于一个 = 面内拒绝)。
func timelineFilter(filters []TimelineFilter) (TimelineFilter, error) {
	switch len(filters) {
	case 0:
		return TimelineFilter{}, nil
	case 1:
		return filters[0], nil
	default:
		return TimelineFilter{}, errs.E(errs.CodeSchemaInvalid,
			"immich: at most one timeline filter may be declared")
	}
}

// TimelineBucketAssets 读回一个桶内按过滤词圈定的资产(§6.6;filters 收
// 口同 buckets)。应答形状对固定版本 OpenAPI 逐字:TimeBucketAssetResponseDto
// 是列式对象(id/isFavorite/isTrashed/visibility/thumbhash/… 各为平行数
// 组),不是 DTO 数组——实机钉死(v3.2.4 容器应答体逐字见
// assets_mutation_vertical_test.go 竖切日志;修前红:按数组解码在真上游
// 上恒 "not the pinned contract shape",旧数组形状从未对过真栈)。宽 DTO
// 按最小结构解码取 id/thumbhash 两列;thumbhash 词 nullable 逐字
// (naslo-p72a 实机:"GKUFHwx4d3iAeHiHeHiId4iIdwiHh4AH"),null→空串,
// 列缺席→诚实缺省空串不拒绝(缺席是事实;id 列缺席 = 形状漂移 typed 拒
// 绝,空桶 = 空列)。两列按位 zip,词素错位 = 形状漂移 typed 拒绝。
func TimelineBucketAssets(ctx context.Context, client *http.Client, baseURL, bearer, timeBucket string, filters ...TimelineFilter) ([]AssetRef, error) {
	f, err := timelineFilter(filters)
	if err != nil {
		return nil, err
	}
	switch {
	case bearer == "":
		return nil, errs.E(errs.CodeSchemaInvalid, "timeline bucket requires the session bearer", "field", "bearer")
	case timeBucket == "":
		return nil, errs.E(errs.CodeSchemaInvalid, "timeline bucket requires a timeBucket word", "field", "timeBucket")
	}
	q, err := f.query()
	if err != nil {
		return nil, err
	}
	q.Set("timeBucket", timeBucket)
	target := "/api/timeline/bucket?" + q.Encode()
	var raw struct {
		ID        []string  `json:"id"`
		Thumbhash []*string `json:"thumbhash"`
	}
	if err := bearerGetJSON(ctx, client, baseURL, target, bearer, &raw); err != nil {
		return nil, err
	}
	if raw.ID == nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"immich timeline bucket answered without the pinned columnar id array (not the pinned contract shape)")
	}
	if raw.Thumbhash != nil && len(raw.Thumbhash) != len(raw.ID) {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"immich timeline bucket answered a thumbhash column misaligned with the id column (not the pinned contract shape)")
	}
	out := make([]AssetRef, 0, len(raw.ID))
	for i, id := range raw.ID {
		if id == "" {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"immich timeline bucket answered an asset without an id (not the pinned contract shape)")
		}
		var thumbhash string
		if raw.Thumbhash != nil && raw.Thumbhash[i] != nil {
			thumbhash = *raw.Thumbhash[i]
		}
		out = append(out, AssetRef{ID: id, Thumbhash: thumbhash})
	}
	return out, nil
}
