package audit

// read.go — 审计读取面(naslo-uty.7,architecture.md §10/§12:系统设置
// 内在线查看 NAS 日志)。写面只有 *sql.Tx 入口(audit.go,同事务形状),
// 读面是独立的纯查询:无缓存、无游标状态,分页按 (at, id) keyset 在时间线
// 上正序前进——at 是定宽 30 字符 jsonx UTC,字典序即时间序(persistence.md
// §4),id 补严格全序。

import (
	"context"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 分页默认与上限(有界化纪律:无上限的列表读是 invented policy)。
const (
	DefaultQueryLimit = 50
	MaxQueryLimit     = 200
)

// ActionLegacyRecord 是 v012 迁移落点:骨架期迁入行,读侧词汇合法、
// 写侧白名单外(auditableActions 不含它,AppendTx 依旧拒绝)。
const ActionLegacyRecord = "legacy.record"

// readableActions 是读侧 filter 合法集:写侧白名单 + 窄入口 + 骨架落点
// ——读者必须能筛出全部 21 个 DDL 词汇,否则过滤面比存储面窄,是缺陷。
var readableActions = func() map[Action]bool {
	m := make(map[Action]bool, len(auditableActions)+2)
	for a := range auditableActions {
		m[a] = true
	}
	m[ActionAuthLoginFailure] = true
	m[Action(ActionLegacyRecord)] = true
	return m
}()

// Query 是一次审计列表请求。零值 = 全量正序首页。时间界是定宽 30 字符
// jsonx UTC(from 含、to 含);Action/Source/Result 是精确词汇过滤,
// 空 = 不限。AfterAt/AfterID 是 keyset 游标,必须成对(半对是客户端形状
// 错误,typed 拒绝)。
type Query struct {
	From    string
	To      string
	Action  string
	Source  string
	Result  string
	AfterAt string
	AfterID string
	Limit   int // 0 = DefaultQueryLimit;负值或 > MaxQueryLimit typed 拒绝
}

// Record 是一条审计事实的读侧投影。ActorID 空 = 不可识别(存储为 NULL,
// 呈现为 "",缺席纪律同 notify 时间列——绝不化妆成 "unknown" 字符串,
// 那是呈现层的词汇,不是存储事实)。
type Record struct {
	ID        string
	At        string
	Source    string
	ActorID   string
	Action    string
	Target    string
	Result    string
	Details   map[string]string
	CreatedAt string
}

// mapAuditEventRow transfers every generated column into the domain shape.
// The explicit mapping pins NULL collapse and details_json decoding at the
// store boundary instead of exposing sqlc models to callers.
func mapAuditEventRow(row opdb.ListAuditEventsRow) (Record, error) {
	var details map[string]string
	if err := json.Unmarshal([]byte(row.DetailsJson), &details); err != nil {
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("audit: audit_events row %s carries undecodable details_json: %v", row.ID, err),
			"id", row.ID)
	}
	return Record{
		ID: row.ID, At: row.At, Source: row.Source, ActorID: row.ActorID,
		Action: row.Action, Target: row.Target, Result: row.Result,
		Details: details, CreatedAt: row.CreatedAt,
	}, nil
}

// List 按 (at, id) 正序返回一页审计事件;hasMore=true 表示游标之后
// 还有行。词汇/形状违规在查询下发前 typed 拒绝(SCHEMA_INVALID),
// 数据库错误原样上抛;details_json 解码失败=存储事实损坏,typed
// INTERNAL(同 notify scanRecord 纪律,坏行不化妆)。
func List(ctx context.Context, db *sqlite.DB, q Query) ([]Record, bool, error) {
	limit := q.Limit
	if limit == 0 {
		limit = DefaultQueryLimit
	}
	if limit < 0 || limit > MaxQueryLimit {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("audit: query limit %d out of bounds [1,%d]", limit, MaxQueryLimit),
			"limit", fmt.Sprint(limit))
	}
	if (q.AfterAt == "") != (q.AfterID == "") {
		return nil, false, errs.E(errs.CodeSchemaInvalid,
			"audit: the keyset cursor requires afterAt and afterID as a pair")
	}
	for _, s := range []struct{ label, v string }{
		{"from", q.From}, {"to", q.To}, {"afterAt", q.AfterAt},
	} {
		if s.v == "" {
			continue
		}
		if _, err := jsonx.ParseTime(s.v); err != nil {
			return nil, false, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("audit: %s is not a canonical UTC timestamp: %v", s.label, err),
				s.label, s.v)
		}
	}
	if q.Action != "" && !readableActions[Action(q.Action)] {
		return nil, false, vocabErr("action", q.Action, "not an auditable action")
	}
	if q.Source != "" && !sourceVocabulary[Source(q.Source)] {
		return nil, false, vocabErr("source", q.Source, "not a known source type")
	}
	if q.Result != "" && !resultVocabulary[Result(q.Result)] {
		return nil, false, vocabErr("result", q.Result, "not a known result")
	}

	var out []Record
	var hasMore bool
	err := db.Read(ctx, func(qz sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: qz}).ListAuditEvents(ctx, opdb.ListAuditEventsParams{
			FromAt: q.From, ToAt: q.To, Action: q.Action, Source: q.Source,
			Result: q.Result, AfterAt: q.AfterAt, AfterID: q.AfterID,
			PageLimit: int64(limit + 1),
		})
		if err != nil {
			return fmt.Errorf("audit: query audit_events: %w", err)
		}
		for _, row := range rows {
			r, err := mapAuditEventRow(row)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		if len(out) > limit {
			out = out[:limit]
			hasMore = true
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, hasMore, nil
}
