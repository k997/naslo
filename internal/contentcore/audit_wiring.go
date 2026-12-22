package contentcore

// audit_wiring.go — 审计发射注入(naslo-9v42)。files/content 两域各自声明
// 自己的审计发射小接口(archtest 规则 (a):域互不 import,跨域事实经小接口
// 由 cmd/nasd 装配),本文件是两个接缝的唯一生产实现:逐字段投影成
// audit.Event 后调用 audit.AppendTx——同事务形状、词汇校验与 typed 拒绝
// 全部保留在 audit 域,拒绝即回滚调用方的业务写,行为与接缝前逐字一致
// (i7ou.2 的发射点改为注入形态,事件词表/details 零变化)。
//
// 词汇纪律:域内 action/source/result 字面量由各域自己的测试对 audit 域
// 常量逐字钉死(files/trash_audit_test.go、content/audit_tx_test.go),两侧
// 漂移测试即红;本适配器不做二次翻译。

import (
	"context"
	"database/sql"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/content"
	"naslo/internal/domain/files"
)

// domainAuditEmitter 是 files/content 两个审计发射接缝的生产实现。同一场
// 适配器满足两个域各自的接口——接口在消费者侧各自声明,不共享跨域接口。
type domainAuditEmitter struct{}

// 编译期端口钉:任一域的接缝改形,编译即红而不是装配静默漂移
// (content_wiring.go 同款纪律)。
var (
	_ files.AuditEmitter   = domainAuditEmitter{}
	_ content.AuditEmitter = domainAuditEmitter{}
)

// AppendTrashAuditTx 投影 files 域的回收站审计事实(§12 trash.policy.set /
// trash.purge)到 audit.Event,在调用方事务内落行。
func (domainAuditEmitter) AppendTrashAuditTx(ctx context.Context, tx *sql.Tx, ev files.TrashAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(ev.Source), ActorID: ev.ActorID, Action: audit.Action(ev.Action),
		Target: ev.Target, Result: audit.Result(ev.Result), Details: ev.Details,
	})
}

// AppendSearchAuditTx 投影 content 域的搜索审计事实(§12 search.policy.set /
// search.reindex)到 audit.Event,在调用方事务内落行。
func (domainAuditEmitter) AppendSearchAuditTx(ctx context.Context, tx *sql.Tx, ev content.SearchAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(ev.Source), ActorID: ev.ActorID, Action: audit.Action(ev.Action),
		Target: ev.Target, Result: audit.Result(ev.Result), Details: ev.Details,
	})
}
