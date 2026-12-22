package operation

// query.go — 操作行的只读查询动词(naslo-z2g;契约文本:internal/api/
// operations.go 的 OperationsSurface.ListOperations 注释)。只读,全部走
// db.Read 快照读,不触任何状态机写路径。
//
// SQL 来源(naslo-3ny):分页查询由 sqlc 生成
// (internal/sqlite/queries/operations.sql 的 ListOperationPage,唯一手写
// SQL 源)。原"条件子句逐个拼"的动态 SQL 由可选参数习惯形收进一条静态
// 查询:(?n = '' OR col = ?n)——空串语义上表示"不过滤",kind/state 词
// 与创建路径共用同一词汇校验(Create 拒绝空 kind;state 走
// isValidState),数据侧这些列不出现空串,判定无歧义。生成签名的参数
// 经此处的显式转换进入(sqlc 对该习惯形推断为 interface{},见验收报告)。
//
// 纪律与 notify.List(naslo-9ip)同源:
//   - 词汇/形状校验单点在本域(state 六态、limit 界、keyset 锚形状),
//     调用方零复制——越界一律 typed SCHEMA_INVALID,绝不静默当"无此行";
//   - 分页是 keyset on (created_at, id) 降序:created_at 是 jsonx 定宽
//     布局(TEXT 字典序 == 时间序),id(ids.NewUID)只作同刻行决胜;
//     锚谓词是"严格更旧"((created_at,id) 二元组字典序小于锚),不跳行、
//     不重放;
//   - 多取一行探测 hasMore(应答页恰好 limit 行且有探测行 = 还有更旧的
//     行);探测行不进结果。

import (
	"context"
	"strconv"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 列表页大小纪律(notify.List 同档:默认 100、上限 500——单页响应体
// 有界,不回放无限积压)。
const (
	// ListDefaultLimit 是 Limit=0(未指定)时的页大小。
	ListDefaultLimit = 100
	// ListMaxLimit 是单页上限;越界 typed SCHEMA_INVALID(不悄悄钳制)。
	ListMaxLimit = 500
)

// ListQuery 是一次操作行列表查询的参数。零值 = "全部 kind、全部状态、
// 从最新起、默认页大小"。
type ListQuery struct {
	// Kind 过滤操作类型;"" = 全部。kind 词汇按注册面判定(runner 持有
	// 注册表),查询面不做 kind 白名单——未知 kind 的诚实答案是空页,
	// 不是拒绝。
	Kind string
	// State 过滤六态词汇之一;"" = 全部。越界词是 typed SCHEMA_INVALID。
	State State
	// Limit 是页大小;0 = ListDefaultLimit;越出 1..ListMaxLimit 是
	// typed SCHEMA_INVALID。
	Limit int
	// AfterCreatedAt/AfterID 是 keyset 锚:只返回 (created_at,id) 严格
	// 更旧的行。二者必须同空或同非空(单边锚是形状违规);AfterCreatedAt
	// 必须能按 jsonx 定宽布局解析。
	AfterCreatedAt string
	AfterID        string
	// Subject 过滤提交主体(naslo-gzhd 属主鉴别);"" = 全部(Admin
	// 全量腿)。主体 UID 与 SYSTEM 词表互斥(ids 前缀铸造),判定无
	// 歧义;属主腿传请求会话主体 UID——SYSTEM 行只随全量腿可见。
	Subject string
}

// ListOperations 按 (created_at,id) 新→旧返回一页操作行,并报告是否还有
// 更旧的行(hasMore=true 时续页锚 = 本页最后一行的 (CreatedAt,ID))。
func (s *Store) ListOperations(ctx context.Context, q ListQuery) (ops []Operation, hasMore bool, err error) {
	if q.State != "" && !isValidState(q.State) {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"operation: unknown state filter", "field", "state", "value", string(q.State))
	}
	limit := q.Limit
	if limit == 0 {
		limit = ListDefaultLimit
	}
	if limit < 1 || limit > ListMaxLimit {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"operation: limit must be between 1 and "+strconv.Itoa(ListMaxLimit),
			"field", "limit", "max", strconv.Itoa(ListMaxLimit))
	}
	switch {
	case q.AfterCreatedAt == "" && q.AfterID == "":
		// 从最新起。
	case q.AfterCreatedAt != "" && q.AfterID != "":
		if _, err := jsonx.ParseTime(q.AfterCreatedAt); err != nil {
			return nil, false, errs.E(errs.CodeSchemaInvalid,
				"operation: cursor anchor must carry a canonical created_at", "field", "cursor")
		}
	default:
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"operation: cursor anchor carries exactly one of (created_at, id)", "field", "cursor")
	}

	// 多取一行探测 hasMore(探测行不进结果)。
	err = s.db.Read(ctx, func(qq sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: qq}).ListOperationPage(ctx,
			opdb.ListOperationPageParams{
				Kind:           q.Kind,
				State:          string(q.State),
				Subject:        q.Subject,
				AfterCreatedAt: q.AfterCreatedAt,
				AfterID:        q.AfterID,
				PageLimit:      int64(limit + 1),
			})
		if err != nil {
			return err
		}
		for _, r := range rows {
			op, err := mapRow(r)
			if err != nil {
				return err
			}
			ops = append(ops, op)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if len(ops) > limit {
		ops = ops[:limit]
		hasMore = true
	}
	return ops, hasMore, nil
}

// isValidState 报告 s 是否六态词汇之一(与 v004 DDL CHECK 同源;查询面
// 的过滤词校验单点)。
func isValidState(s State) bool {
	if s.Terminal() {
		return true
	}
	switch s {
	case StateQueued, StateRunning, StateInterrupted:
		return true
	}
	return false
}
