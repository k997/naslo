package managercore

// alertoutbox.go — manager 告警事实的持久 outbox(naslo-m4m6 Phase 2,
// 用户裁决「Manager 产生告警,Core 统一通知与推送」的 Manager 半程):
// 「先持久后投递」——事实先落 manager.db 的 alert_outbox 表(v078),再
// 经 coreclient_alerts.go 的 POST 投到 Core 的 /api/v1/service/alerts 摄入
// 面。裁决原文「失败入本地待投递(manager.db,非第二通知库),恢复重试」
// 的兑现面:投递失败不丢事实,行留在本库,后台节律与启动轮重投。
//
// 投递语义(at-least-once 且重放安全):Core 摄入按 eventId 幂等(重复
// 上报接回原行,不重生成),恢复事实同 incident 作废未决告警,乱序不覆
// 盖——所以网络/5xx 保留行重投是安全的,不需要 UNCERTAIN 折叠(与
// storage 台账的 CAS 写不同:那条通道的效应不可重放才诚实不确定)。
//
// 三态结案规则(每行独立):
//   - 2xx:投递成功,删行;
//   - 4xx:永久拒绝(模式错误重试不自愈;含 typed NOT_FOUND——无规则订
//     阅且无底线管理员是装配事实,留痕结案不重试),删行 + 日志留痕;
//   - 网络/5xx:Core 暂不可达或暂态,保留行待下一轮。
//
// 节律:Append 落行即刻唤醒投递(发布缝也在 Append 后立即 Flush,成功
// 即删,失败留行等节律);后台每 alertOutboxFlushInterval 一拍重投积压
// (每 60s 或每批 64 条的上界,满批连续排空);启动先投一轮——上一进程
// 留下的行恢复重试。
//
// 事务纪律:队列的全部读写经 manager.db 的正规事务边界(Mutate 写、
// Read 快照读);HTTP 投递在事务外(mutate.go 纪律:外部 I/O 不进写事
// 务)——先读行,投递,再开事务结案,单行结案各自成事务。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"naslo/internal/domain/notify"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 装配常量:投递节律与单批上界。批次上界同时是「每 N 条」的 N——满批
// 连续排空,队列积压不因批界滞留。
const (
	// alertOutboxFlushInterval 是后台重投节律(慢变量:积压只在 Core
	// 不可达时产生,恢复后的首轮即清)。
	alertOutboxFlushInterval = 60 * time.Second
	// alertOutboxBatchLimit 是 ListAlertOutbox 的 LIMIT 实参。
	alertOutboxBatchLimit = 64
	// alertOutboxIDPrefix 是 outbox 行的 UID 前缀(ids 域词汇,ao-=
	// alert outbox 行,与 v078 DDL 的 GLOB 'ao-*' 钉死同词)。
	alertOutboxIDPrefix = "ao-"
	// managerAlertProducer 是管理面事实的生产者词形(Core 摄入面把同一
	// 词形铸进通知标题前缀;notify.ManagementFact 词形校验 [a-z][a-z-]*)。
	managerAlertProducer = "manager"
)

// alertFactPayload 是 outbox 行的持久载荷,也是 POST Core
// /api/v1/service/alerts 的请求体:与对端 contentcore/servicealerts.go 的
// serviceAlertPayload 同词形(json 标签逐字对齐,producer 不上 wire——
// Core 摄入面按部署事实固定 manager;Summary 缺省时 Core 以 Reason 兼任
// 正文)。持久载荷就是投递载荷:行 JSON 原样回放,不重编码。
type alertFactPayload struct {
	EventID     string `json:"eventId"`
	IncidentKey string `json:"incidentKey"`
	Kind        string `json:"kind"`
	Severity    string `json:"severity"`
	SubjectRef  string `json:"subjectRef"`
	Reason      string `json:"reason"`
	Summary     string `json:"summary"`
}

// alertOutbox 是 manager 库的告警待投递队列(先持久后投递)。Flush 被
// mu 序列化:发布缝的内联投递与后台节律互斥,同轮不会重复投同一行;
// kick 是容量 1 的唤醒信号(Append 落新行后即刻投递,不空等节律)。
type alertOutbox struct {
	db   *sqlite.DB
	core *CoreClient

	mu   sync.Mutex
	kick chan struct{}
}

func newAlertOutbox(db *sqlite.DB, core *CoreClient) *alertOutbox {
	return &alertOutbox{db: db, core: core, kick: make(chan struct{}, 1)}
}

// Append 把一条管理面事实持久进队列(「先持久」半程):域校验失败的事
// 实 typed 拒绝入队(明知不可投递的事实不进队列腐烂,由调用方按永久
// 失败处理);同一 EventID 重放是幂等空操作(DO NOTHING,行保留原载荷
// ——第一个持久的事实是投递事实源,重放不改写)。
func (o *alertOutbox) Append(ctx context.Context, fact notify.ManagementFact) error {
	if problems := notify.ValidateManagementFact(fact); len(problems) > 0 {
		return errs.E(errs.CodeSchemaInvalid,
			"alert outbox: management fact rejected: "+strings.Join(problems, "; "))
	}
	payload, err := json.Marshal(alertFactPayload{
		EventID:     fact.EventID,
		IncidentKey: fact.IncidentKey,
		Kind:        string(fact.Kind),
		Severity:    string(fact.Severity),
		SubjectRef:  fact.SubjectRef,
		Reason:      fact.Reason,
		Summary:     fact.Summary,
	})
	if err != nil {
		return errs.E(errs.CodeInternal, "alert outbox: payload encoding failed")
	}
	at := jsonx.FormatTime(time.Now())
	var inserted bool
	if err := o.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertAlertOutboxDoNothing(ctx, opdb.InsertAlertOutboxDoNothingParams{
			ID:        ids.NewUID(alertOutboxIDPrefix),
			EventID:   fact.EventID,
			Payload:   string(payload),
			CreatedAt: at,
		})
		if err != nil {
			return err
		}
		if n == 1 {
			inserted = true
		} else if n != 0 {
			return errs.E(errs.CodeInternal, "alert outbox: insert affected an unexpected row count",
				"eventId", fact.EventID, "affected", fmt.Sprint(n))
		}
		return nil
	}); err != nil {
		return err
	}
	// kick 在 Mutate 返回 nil 之后发送(事务回调只做库写):事务回滚
	// (提交失败等)不留唤醒信号——唤醒只对已提交的新行生效,回滚后的
	// Flush 不会空转一轮(naslo-semx1 腿②)。
	if inserted {
		select {
		case o.kick <- struct{}{}:
		default: // 已有待处理的唤醒信号:本拍投递会看到新行
		}
	}
	return nil
}

// Flush 把队列里的事实按 created_at 升序逐条投递(「后投递」半程):
// 2xx 删行,4xx 删行留痕,网络/5xx 保留并停止本轮(通道不可用时的诚实
// 让位,后面的行保持队列序下轮再投)。单批 alertOutboxBatchLimit 条,
// 满批全部投出后继续排空。返回 nil = 队列已无暂态失败的事实(含空队
// 列);返回错误 = 本轮遇到的第一个暂态失败(行已保留,调用方挂起或等
// 下一节律)。
func (o *alertOutbox) Flush(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var firstErr error
	for {
		var batch []opdb.AlertOutbox
		if err := o.db.Read(ctx, func(q sqlite.Querier) error {
			rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAlertOutbox(ctx, alertOutboxBatchLimit)
			if err != nil {
				return err
			}
			batch = rows
			return nil
		}); err != nil {
			if firstErr == nil {
				return err
			}
			return firstErr
		}
		if len(batch) == 0 {
			return firstErr
		}
		stalled := false
		for _, row := range batch {
			if err := o.deliverOne(ctx, row); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				stalled = true
				break
			}
		}
		if stalled || len(batch) < alertOutboxBatchLimit {
			return firstErr
		}
	}
}

// deliverOne 投递一行(持久载荷原样回放)并按三态规则结案。
func (o *alertOutbox) deliverOne(ctx context.Context, row opdb.AlertOutbox) error {
	status, body, err := o.core.PostAlert(ctx, json.RawMessage(row.Payload))
	switch {
	case err != nil:
		// 网络/传输失败:行保留,下轮重投(Core 按 eventId 幂等接回原行)。
		return err
	case status >= 200 && status < 300:
		return o.settleRow(ctx, row.EventID, "")
	case status >= 400 && status < 500:
		// 永久拒绝:模式错误重试不自愈(含「无订阅且无底线管理员」的
		// typed NOT_FOUND——装配事实,不是故障),删行留痕。
		log.Printf("manager alert outbox: core permanently rejected event %s (status %d, answer %.512s); row dropped, not retried",
			row.EventID, status, body)
		return o.settleRow(ctx, row.EventID, fmt.Sprintf("permanently rejected (status %d)", status))
	default:
		return fmt.Errorf("alert outbox: core did not accept event %s (status %d, answer %.512s)",
			row.EventID, status, body)
	}
}

// settleRow 结案一行(投递成功或永久拒绝后的删行)。删行的 affected 0
// 是「行已被先前一轮投出」的幂等终态(行缺席即结案成立),留痕不当错
// 误;affected 1 是常规结案。cause 非空时是永久拒绝的结案留痕。
func (o *alertOutbox) settleRow(ctx context.Context, eventID, cause string) error {
	return o.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteAlertOutboxByEventID(ctx, eventID)
		if err != nil {
			return err
		}
		if n == 0 {
			log.Printf("manager alert outbox: event %s row already settled by an earlier pass (cause %q)",
				eventID, cause)
		} else if cause != "" {
			log.Printf("manager alert outbox: event %s settled: %s", eventID, cause)
		}
		return nil
	})
}

// Run 是 outbox 的后台投递节律(装配在 Start 的 loopCtx 组):启动先投
// 一轮(上一进程留下的行恢复重试),之后每 alertOutboxFlushInterval 一
// 拍;kick 唤醒即刻投递。每拍失败只留痕(行保留),节律不停摆;ctx 取
// 消即退(随 Close 的循环组收尾)。
func (o *alertOutbox) Run(ctx context.Context) {
	o.flushLogged(ctx)
	tk := time.NewTicker(alertOutboxFlushInterval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-o.kick:
			o.flushLogged(ctx)
		case <-tk.C:
			o.flushLogged(ctx)
		}
	}
}

func (o *alertOutbox) flushLogged(ctx context.Context) {
	if err := o.Flush(ctx); err != nil {
		log.Printf("manager alert outbox: flush left rows queued, retrying on the next tick: %v", err)
	}
}

// publishFact 是 SMART 预警发布器的 publish 缝实装(newSmartWarnPublisher
// 的装配绑定,smartnotify.go):发布键原样作 EventID(dwa-/dwr- 前缀,
// 域幂等身份);消息按事实词形投影(Reason=去 producer 前缀的标题,
// Summary=正文,其余轴逐字);先持久后立即投递——成功即删行,瞬态失败
// 留行(发布器同键挂起重试 + 后台节律兜底,双保险同源不冲突:同
// EventID 在 Core 侧幂等接回原行)。返回的 EnqueueResult 恒零值:发布器
// 只读错误与否(已投递映射;发布效果词形归 Core 的摄入回执,本缝不复
// 制)。
func (o *alertOutbox) publishFact(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error) {
	fact := notify.ManagementFact{
		EventID:     key,
		Producer:    managerAlertProducer,
		IncidentKey: msg.IncidentKey,
		Kind:        msg.Kind,
		Severity:    msg.Severity,
		SubjectRef:  msg.SubjectRef,
		Reason:      factReasonFromTitle(msg.Title),
		Summary:     msg.Body,
	}
	if err := o.Append(ctx, fact); err != nil {
		if errs.Is(err, errs.CodeSchemaInvalid) {
			// 不可投递的事实(词形越界)是编程错误:重试永不自愈(纪律
			// 6),留痕结案——不进发布器挂起,不堵塞后续事实。
			log.Printf("manager alert outbox: undeliverable fact dropped (incident %s): %v",
				msg.IncidentKey, err)
			return notify.EnqueueResult{}, nil
		}
		return notify.EnqueueResult{}, err
	}
	return notify.EnqueueResult{}, o.Flush(ctx)
}

// factReasonFromTitle 把消息标题投影成事实的单行短因:管理事实的 wire
// 标题是 producer + ": " + reason(ingest.go 的 Message 投影),标题原样
// 回投会在 Core 侧叠出 "manager: manager: ..." 双前缀——单一 producer
// 前缀剥去,无前缀的标题(SMART 族的稳定证据标题)逐字保留。
func factReasonFromTitle(title string) string {
	return strings.TrimPrefix(title, managerAlertProducer+": ")
}
