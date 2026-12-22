package notify

// query.go — 站内记录的查询面(naslo-9ip)。§11.3 "站内持久记录是事实
// 源":事实源必须可读,否则不是完整的事实源——本文件补的正是
// mobile.go 覆盖审计表"站内通知/告警列表"缺口行对应的域半边。
//
// 纪律:只读。本文件不改状态机任何语义(worker/service 的写面零触碰),
// 全部走 db.Read 快照读,复用 store.go 的 mapNotificationRecord(同一份行映射,含
// "不可解析时间 = typed INTERNAL"的损坏事实纪律)与既有的 typed 词汇。
//
// 分页裁决(keyset on seq,注释即裁决记录):seq 是 INTEGER PRIMARY KEY
// AUTOINCREMENT(v013 DDL),单调且永不回烧;notifications 在本域无
// DELETE(只有 INSERT/UPDATE),行的 seq 永不改变——"上一页最后一条的
// seq"因此是稳定的续页锚。不用 created_at 做键:时间列虽定宽,同刻多行
// (一次 fan-out 多规则、批量发布)会让时间键集跳行;seq 唯一且与到达序
// 一致。ORDER BY seq DESC 即 rowid 逆序,零排序成本。
//
// 过滤参数的词汇校验在本域做(不在调用方):state/severity 词汇与 v013
// DDL CHECK 是同一份(vocabulary 钉测守护),越界值是 typed
// SCHEMA_INVALID,不静默当"无此行"。

import (
	"context"
	"strconv"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 列表页大小纪律(与 internal/api files.list 同档:默认 100、上限 500
// ——单页响应体有界,不回放无限积压,§10)。
const (
	// ListDefaultLimit 是 Limit=0(未指定)时的页大小。
	ListDefaultLimit = 100
	// ListMaxLimit 是单页上限;越界 typed SCHEMA_INVALID(不悄悄钳制:
	// 调用方写错了就该知道)。
	ListMaxLimit = 500
)

// ListQuery 是一次列表查询的参数。零值 = "全部状态、全部级别、从最新
// 起、默认页大小"。Recipient 必填(个人面,naslo-smuz/pkod 裁决:站内
// 通知按会话主体范围读取,没有"全部主体"的列表面)。
type ListQuery struct {
	// Recipient 是读取主体(产品主体 UID):只返回投递给该主体的记录。
	// 空值是 typed SCHEMA_INVALID——读面没有绕过个人范围的合法入口。
	Recipient string
	// State 过滤投递状态;"" = 全部。非空必须 ∈ 状态词汇
	// (PENDING/SENDING/SENT/FAILED/EXPIRED,与 v013 DDL CHECK 同源)。
	State State
	// Severity 过滤严重级别;"" = 全部。非空必须 ∈ 级别词汇
	// (INFO/WARNING/ERROR/CRITICAL)。
	Severity Severity
	// AfterSeq 是 keyset 游标:只返回 seq < AfterSeq 的行;0 = 从最新起。
	// 语义是" strictly older than":续页传上一页最后一行的 Seq。
	AfterSeq int64
	// Limit 是页大小;0 = ListDefaultLimit;越出 1..ListMaxLimit 是
	// typed SCHEMA_INVALID。
	Limit int
}

// ListPage 是一页结果。Complete=true 表示已穷尽(此后再续页是空页);
// Complete=false 时 NextAfterSeq 是下一页的续页锚(本页最后一行的 seq)。
type ListPage struct {
	Records      []Record
	NextAfterSeq int64
	Complete     bool
}

// List 按到达序新→旧返回一页站内记录。过滤词谓、页大小、游标全部在
// 这里校验(typed SCHEMA_INVALID),调用方不需要复制任何词汇知识。
// occurrences 照实列出:合并窗吸收的计数是记录的事实,呈现面不折叠。
func (s *Service) List(ctx context.Context, q ListQuery) (ListPage, error) {
	if q.Recipient == "" {
		return ListPage{}, errs.E(errs.CodeSchemaInvalid,
			"notify: list requires the reading principal", "field", "recipient")
	}
	if q.State != "" && !stateVocabulary[q.State] {
		return ListPage{}, errs.E(errs.CodeSchemaInvalid,
			"notify: unknown state filter", "field", "state", "value", string(q.State))
	}
	if q.Severity != "" && !severityVocabulary[q.Severity] {
		return ListPage{}, errs.E(errs.CodeSchemaInvalid,
			"notify: unknown severity filter", "field", "severity", "value", string(q.Severity))
	}
	if q.AfterSeq < 0 {
		return ListPage{}, errs.E(errs.CodeSchemaInvalid,
			"notify: cursor must not be negative", "field", "cursor")
	}
	limit := q.Limit
	if limit == 0 {
		limit = ListDefaultLimit
	}
	if limit < 1 || limit > ListMaxLimit {
		return ListPage{}, errs.E(errs.CodeSchemaInvalid,
			"notify: limit must be between 1 and 500",
			"field", "limit", "max", strconv.Itoa(ListMaxLimit))
	}

	var page ListPage
	err := s.db.Read(ctx, func(qq sqlite.Querier) error {
		hasState, hasSeverity, hasAfterSeq := int64(0), int64(0), int64(0)
		if q.State != "" {
			hasState = 1
		}
		if q.Severity != "" {
			hasSeverity = 1
		}
		if q.AfterSeq > 0 {
			hasAfterSeq = 1
		}
		rows, err := opdb.New(sqlite.ReadOnly{Querier: qq}).ListNotifications(ctx, opdb.ListNotificationsParams{
			HasState: hasState, FilterState: string(q.State),
			HasSeverity: hasSeverity, FilterSeverity: string(q.Severity),
			HasAfterSeq: hasAfterSeq, CursorSeq: q.AfterSeq, Recipient: q.Recipient,
			Limit: int64(limit + 1),
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			rec, err := mapNotificationRecord(notificationStoredRow{
				Seq: row.Seq, UID: row.Uid, IdempotencyKey: row.IdempotencyKey,
				Kind: row.Kind, IncidentKey: row.IncidentKey, Title: row.Title, Body: row.Body,
				Severity: row.Severity, SubjectRef: row.SubjectRef, Recipient: row.Recipient,
				Channel: row.Channel, State: row.State, Attempts: row.Attempts, Occurrences: row.Occurrences,
				LastAlertAt: row.LastAlertAt, NextAttemptAt: row.NextAttemptAt,
				LeaseExpiresAt: row.LeaseExpiresAt, LastError: row.LastError, ReadAt: row.ReadAt,
				SentAt: row.SentAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			})
			if err != nil {
				return err
			}
			page.Records = append(page.Records, rec)
		}
		return nil
	})
	if err != nil {
		return ListPage{}, err
	}
	if page.Records == nil {
		page.Records = []Record{}
	}
	if len(page.Records) > limit {
		page.Records = page.Records[:limit]
		page.NextAfterSeq = page.Records[len(page.Records)-1].Seq
	} else {
		page.Complete = true
	}
	return page, nil
}

// CountUnread 返回该主体的未读记录数(read_at 为空,§11.3 已读状态是
// 持久状态,未读就是它的缺席)。徽标轮询的便宜读面:一个 count,不拖
// 记录内容。recipient 必填(个人面,同 List)。
func (s *Service) CountUnread(ctx context.Context, recipient string) (int, error) {
	if recipient == "" {
		return 0, errs.E(errs.CodeSchemaInvalid,
			"notify: unread count requires the reading principal", "field", "recipient")
	}
	var count int64
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		count, err = opdb.New(sqlite.ReadOnly{Querier: q}).CountUnreadNotifications(ctx, recipient)
		return err
	})
	if err != nil {
		return 0, err
	}
	n := int(count)
	if int64(n) != count {
		return 0, errs.E(errs.CodeInternal, "notify: unread notification count exceeds the platform integer range")
	}
	return n, nil
}
