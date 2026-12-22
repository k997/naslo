package immich

// people.go — §6.10 人物客户端面。固定版本 OpenAPI(v3.2.4):
//
//	GET /api/people        → PeopleResponseDto{people,total,hasNextPage,hidden}
//	    (page/size 分页参数)
//	GET /api/people/{id}   → PersonResponseDto
//
// 词表事实(v3.2.4 逐字):PersonResponseDto 无资产计数词( birthDate/
// color/id/isFavorite/isHidden/name/thumbnailPath/updatedAt)——计数缺席
// 是诚实事实,本面不为呈现面造数(原则 5;前端模块如需计数再以结构化
// 搜索按人过滤取回,那是产品面的裁决)。合并/改名/缩略图(PUT /people/
// {id}、POST /people/merge、GET /people/{id}/thumbnail)在 §6.15 产品路
// 由表未钉,按工程纪律 10 不预建。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"naslo/internal/errs"
)

// personPageSize 是人物分页的单页预算(上游 page/size 词;顺序遍历至
// hasNextPage=false,不并发打上游)。
const personPageSize = 500

// PersonRecord 是一个人的最小观测。
type PersonRecord struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsHidden bool   `json:"isHidden"`
}

// People 读回 bearer 可见的全部人物(§6.10;顺序翻页,hasNextPage 词钉
// 定于 PeopleResponseDto)。
func People(ctx context.Context, client *http.Client, baseURL, bearer string) ([]PersonRecord, error) {
	if bearer == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "people listing requires the session bearer", "field", "bearer")
	}
	var out []PersonRecord
	for page := 1; ; page++ {
		var raw struct {
			People      []PersonRecord `json:"people"`
			HasNextPage bool           `json:"hasNextPage"`
			Total       int64          `json:"total"`
		}
		target := fmt.Sprintf("/api/people?page=%d&size=%d", page, personPageSize)
		if err := bearerGetJSON(ctx, client, baseURL, target, bearer, &raw); err != nil {
			return nil, err
		}
		out = append(out, raw.People...)
		if !raw.HasNextPage {
			return out, nil
		}
	}
}

// Person 读回一个人物(§6.10;id 缺席 = 不是钉定契约形状)。
func Person(ctx context.Context, client *http.Client, baseURL, bearer, personID string) (PersonRecord, error) {
	if bearer == "" {
		return PersonRecord{}, errs.E(errs.CodeSchemaInvalid, "person detail requires the session bearer", "field", "bearer")
	}
	var out PersonRecord
	if err := bearerGetJSON(ctx, client, baseURL, "/api/people/"+url.PathEscape(personID), bearer, &out); err != nil {
		return PersonRecord{}, err
	}
	if out.ID == "" {
		return PersonRecord{}, errs.E(errs.CodeDependencyBlocked,
			"immich person detail answered without an id (not the pinned contract shape)")
	}
	return out, nil
}
