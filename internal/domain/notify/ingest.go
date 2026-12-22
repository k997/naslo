package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// 管理面告警事实摄入(naslo-m4m6 用户裁决:Manager 产生告警,Core 统一
// 通知与推送)。管理面(可选 Manager 与 Core 自身)经本面把告警事实写入
// 通知域:规则订阅照常 fan-out(外部渠道由用户规则决定);零规则时按
// 管理员底线策略落纯站内行(floorRecipients,由装配层以身份域解析的
// 活跃管理员填充)——严重系统告警不因外部渠道未配置而丢失。底线行直接
// SENT 落库(站内记录即送达事实源),不进投递 worker。
//
// 事实只含告警本体:收件人、渠道、已读状态全在 Core 侧(裁决原文
// 「Manager 不必直接传入收件人、邮件地址或通知渠道」)。

// ManagementFact 是一条管理面告警事实的提交形状。
type ManagementFact struct {
	// EventID 是幂等身份:同一事实的稳定键(重复上报接回原行)。
	// 词形 [A-Za-z0-9._:-],8..128 字节。
	EventID string
	// Producer 是生产者词形("manager"/"core";[a-z][a-z-]*,≤32),
	// 进 Title 前缀供收件人分辨来源面。
	Producer string
	// IncidentKey 是合并/恢复身份(ALERT 与对应 RECOVERY 携带同一键),
	// 单行 ≤256。
	IncidentKey string
	// Kind 必须 ∈ {ALERT, RECOVERY}。
	Kind Kind
	// Severity 必须 ∈ 词汇表。
	Severity Severity
	// SubjectRef 是对象引用(词汇前缀:disk-/ups- 等既有订阅词形,≤256)。
	SubjectRef string
	// Reason 是单行短因(1..128,进 Title)。
	Reason string
	// Summary 是正文(≤4096;空 = 用 Reason 兼任)。
	Summary string
}

// 管理面事实的词形边界(逐条可测;越界 = 提交形状错误,typed 拒绝)。
const (
	managementEventIDMaxLen  = 128
	managementProducerMaxLen = 32
	managementReasonMaxLen   = 128
	managementSummaryMaxLen  = 4096
	managementSubjectRefMax  = 256
	managementIncidentMax    = 256
	// floorChannel 是底线行的渠道列值:空 = 无外部投递。列参与合并身份
	// (recipient+channel),底线行彼此按收件人独立合并。
	floorChannel = ""
	// floorRuleUIDPrefix 拼接收件人 UID 构成底线行的规则身份(幂等键 =
	// eventId + "/" + 本前缀 + recipient),重复上报与重放都接回原行。
	floorRuleUIDPrefix = "mgmt-floor/"
)

// ValidateManagementFact 是事实的逐条校验清单(纯函数,返回全部违规
// 理由,空切片 = 合法)。
func ValidateManagementFact(f ManagementFact) []string {
	var problems []string
	if l := len(f.EventID); l < 8 || l > managementEventIDMaxLen || strings.Trim(f.EventID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:-") != "" {
		problems = append(problems, fmt.Sprintf("eventId is %d bytes or has characters outside [A-Za-z0-9._:-] (want 8..%d)", l, managementEventIDMaxLen))
	}
	if l := len(f.Producer); l == 0 || l > managementProducerMaxLen || strings.Trim(f.Producer, "abcdefghijklmnopqrstuvwxyz-") != "" || !lowerStart(f.Producer) {
		problems = append(problems, fmt.Sprintf("producer is %d bytes or outside [a-z][a-z-]* (want 1..%d)", l, managementProducerMaxLen))
	}
	if strings.TrimSpace(f.IncidentKey) == "" {
		problems = append(problems, "incidentKey is required (recovery pairs with the alert via the same key)")
	}
	if len(f.IncidentKey) > managementIncidentMax || containsControl(f.IncidentKey, false) {
		problems = append(problems, fmt.Sprintf("incidentKey is %d bytes or multi-line (max %d, single-line)", len(f.IncidentKey), managementIncidentMax))
	}
	if f.Kind != KindAlert && f.Kind != KindRecovery {
		problems = append(problems, fmt.Sprintf("kind %q is not ALERT/RECOVERY", f.Kind))
	}
	if !severityVocabulary[f.Severity] {
		problems = append(problems, fmt.Sprintf("severity %q is not in the vocabulary", f.Severity))
	}
	if l := len(f.SubjectRef); l == 0 || l > managementSubjectRefMax || containsControl(f.SubjectRef, false) {
		problems = append(problems, fmt.Sprintf("subjectRef is %d bytes or multi-line (1..%d, single-line)", l, managementSubjectRefMax))
	}
	if l := len(f.Reason); l == 0 || l > managementReasonMaxLen || containsControl(f.Reason, false) {
		problems = append(problems, fmt.Sprintf("reason is %d bytes or multi-line (1..%d, single-line)", l, managementReasonMaxLen))
	}
	if l := len(f.Summary); l > managementSummaryMaxLen || containsControl(f.Summary, true) {
		problems = append(problems, fmt.Sprintf("summary is %d bytes or has disallowed control characters (max %d)", l, managementSummaryMaxLen))
	}
	return problems
}

func lowerStart(s string) bool {
	c := s[0]
	return 'a' <= c && c <= 'z'
}

// Message 把事实投影成通知域消息(Title = producer: reason;Summary 缺席
// 时以 Reason 兼任正文)。
func (f ManagementFact) Message() Message {
	body := f.Summary
	if strings.TrimSpace(body) == "" {
		body = f.Reason
	}
	return Message{
		Title:       f.Producer + ": " + f.Reason,
		Body:        body,
		Severity:    f.Severity,
		Kind:        f.Kind,
		SubjectRef:  f.SubjectRef,
		IncidentKey: f.IncidentKey,
	}
}

// IngestManagementFact 摄入一条管理面告警事实:规则订阅照常 fan-out
// (渠道由用户规则决定);零规则命中时按管理员底线策略对
// floorRecipients(装配层解析的活跃管理员)落纯站内行——与规则 fan-out
// 互补,不重复:规则命中时走规则行,底线只在零规则时兜底。幂等(同一
// EventID 重放接回原行)、合并窗(ALERT 同 incident 每收件人每窗一告)
// 与恢复作废全部沿用域既有语义。floorRecipients 为空且零规则时返回
// typed NOT_FOUND(诚实:没有可投递对象;调用层保证管理员在册)。
func (s *Service) IngestManagementFact(ctx context.Context, fact ManagementFact, floorRecipients []string) (EnqueueResult, error) {
	if problems := ValidateManagementFact(fact); len(problems) > 0 {
		return EnqueueResult{}, errs.E(errs.CodeSchemaInvalid,
			"notify: management fact rejected: "+joinReasons(problems))
	}
	msg := fact.Message()
	key := "mgmt/" + fact.EventID
	if problems := ValidateMessage(key, msg); len(problems) > 0 {
		return EnqueueResult{}, errs.E(errs.CodeSchemaInvalid,
			"notify: management fact rejected: "+joinReasons(problems))
	}
	rules, suppressed, err := s.matchedRules(ctx, msg, MessageClassManagement)
	if err != nil {
		return EnqueueResult{}, err
	}
	at := s.clock().UTC()
	var res EnqueueResult
	res.Suppressed = suppressed
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, r := range rules {
			if err := s.applyRuleTx(ctx, tx, r, key, msg, at, &res); err != nil {
				return err
			}
		}
		// 无(存活)规则命中时管理员底线兜底。被角色门跳空的命中规则与
		// 「没有规则」同处置:管理事实必须有管理员收件人,不因规则都指向
		// 普通用户而丢失(§11.3 管理告警默认仅面向管理员)。
		if len(rules) == 0 {
			for _, recipient := range floorRecipients {
				if strings.TrimSpace(recipient) == "" {
					continue
				}
				if err := s.applyFloorTx(ctx, tx, fact, msg, key, recipient, at, &res); err != nil {
					return err
				}
			}
			if len(res.UIDs) == 0 {
				return errs.E(errs.CodeNotFound,
					"notify: management fact has no subscriber and no admin floor recipient",
					"severity", string(msg.Severity), "kind", string(msg.Kind), "subjectRef", msg.SubjectRef)
			}
		}
		return nil
	})
	if err != nil {
		return EnqueueResult{}, err
	}
	if res.Created || res.Merged || res.Superseded > 0 {
		publishRecordChanged(s.bus)
	}
	return res, nil
}

// managementProducerCore 是 Core 自身作为生产者的词形(ingest.go 文件头:
// Producer ∈ {"manager","core"})。登录告警等 Core 侧旁路事实经
// EnqueueWithAdminFloor 兜底进管理面形态时,生产者就是 Core。
const managementProducerCore = "core"

// EnqueueWithAdminFloor 是「用户类规则优先、零规则时管理员底线兜底」的
// 发布形态(naslo-s1ynj 件3):先按 Enqueue 的用户类规则 fan-out——规则
// 命中路径与裸 Enqueue 逐字同形,行为不变;typed NOT_FOUND(无规则订阅)
// 不是终态,改走管理面兜底形态:同一事实以 ManagementFact 提交
// (IngestManagementFact,幂等键空间 mgmt/<eventId> 与规则键空间不相交),
// 零管理规则命中时按管理员底线策略对 floorRecipients(装配层以身份域
// 解析的活跃管理员)落站内行——严重事实(如『失败后成功登录』的口令
// 穷举信号)不因外部渠道/规则未配置而只留日志。兜底自身返回 NOT_FOUND
// (无规则订阅且无管理员在册)才是诚实终态,由调用层观察记录。
//
// Message → ManagementFact 投影:Title/Body 携带进 Reason/Summary,标题
// 在管理面形态下带生产者前缀(producer: reason);EventID 沿用发布方幂等
// 键(同键重放跨兜底路径仍接回原行)。形状违规(键词形、标题超长等)
// typed SCHEMA_INVALID——诚实拒绝,不静默丢事实。
func (s *Service) EnqueueWithAdminFloor(ctx context.Context, idempotencyKey string, msg Message, floorRecipients []string) (EnqueueResult, error) {
	res, err := s.Enqueue(ctx, idempotencyKey, msg)
	if err == nil || !errs.Is(err, errs.CodeNotFound) {
		return res, err
	}
	fact := ManagementFact{
		EventID:     strings.TrimSpace(idempotencyKey),
		Producer:    managementProducerCore,
		IncidentKey: msg.IncidentKey,
		Kind:        msg.Kind,
		Severity:    msg.Severity,
		SubjectRef:  msg.SubjectRef,
		Reason:      msg.Title,
		Summary:     msg.Body,
	}
	return s.IngestManagementFact(ctx, fact, floorRecipients)
}

// applyFloorTx 把一条底线行放进调用方事务,顺序与规则行同律:幂等先行
// (同 EventID 重放接回原行)→ 合并窗裁决(ALERT 同 incident 每收件人每窗
// 一告,窗内计数递增不新行)→ SENT 直落 → 恢复作废(同 incident 未决告
// 警)。行状态恒 SENT:站内记录即送达事实源,worker 的渠道投递与本行无关。
func (s *Service) applyFloorTx(ctx context.Context, tx *sql.Tx, fact ManagementFact, msg Message, key, recipient string, at time.Time, res *EnqueueResult) error {
	idemKey := key + "/" + floorRuleUIDPrefix + recipient
	atS := jsonx.FormatTime(at)
	replayUID, err := opdb.New(tx).GetNotificationUIDByIdempotencyKey(ctx, idemKey)
	if err == nil {
		res.UIDs = append(res.UIDs, replayUID)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("notify: management floor idempotency probe: %w", err)
	}
	if msg.Kind == KindAlert && msg.IncidentKey != "" {
		found, err := opdb.New(tx).GetLatestMergeAlert(ctx, opdb.GetLatestMergeAlertParams{
			IncidentKey: msg.IncidentKey, Recipient: recipient, Channel: floorChannel,
		})
		switch {
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("notify: management floor look up incident: %w", err)
		case err == nil:
			last, perr := jsonx.ParseTime(found.LastAlertAt)
			if perr != nil {
				return errs.E(errs.CodeInternal, "notify: stored last_alert_at is undecodable", "uid", found.Uid)
			}
			if !ShouldAlert(last, at, MergeWindow) {
				n, err := opdb.New(tx).IncrementNotificationOccurrenceCAS(ctx, opdb.IncrementNotificationOccurrenceCASParams{
					UpdatedAt: atS, Seq: found.Seq,
				})
				if err != nil {
					return err
				}
				if n == 1 {
					stored, err := getNotificationTx(ctx, tx, found.Uid)
					if err != nil {
						return err
					}
					if stored.Occurrences != found.Occurrences+1 ||
						stored.UpdatedAt != atS || stored.LastAlertAt != found.LastAlertAt {
						return errs.E(errs.CodeInternal, "notify: merged notification differs from its transactional readback", "uid", found.Uid)
					}
					res.UIDs = append(res.UIDs, found.Uid)
					res.Merged = true
					return nil
				}
				if n != 0 {
					return errs.E(errs.CodeInternal, "notify: occurrence CAS affected an unexpected row count", "uid", found.Uid, "affected", fmt.Sprint(n))
				}
				// n==0:活跃告警在读写之间被作废(恢复到达)——落到下方
				// SENT 直插,事实不丢。
			}
		}
	}
	uid := ids.NewUID("nt-")
	sentAt := atS
	n, err := opdb.New(tx).InsertNotificationFloorSentDoNothing(ctx, opdb.InsertNotificationFloorSentDoNothingParams{
		Uid: uid, IdempotencyKey: idemKey, Kind: string(msg.Kind),
		IncidentKey: msg.IncidentKey, Title: msg.Title, Body: msg.Body,
		Severity: string(msg.Severity), SubjectRef: msg.SubjectRef, Recipient: recipient,
		LastAlertAt: atS, NextAttemptAt: atS, SentAt: sentAt, CreatedAt: atS, UpdatedAt: atS,
	})
	if err != nil {
		return err
	}
	if n == 1 {
		res.Created = true
		res.UIDs = append(res.UIDs, uid)
	} else if n == 0 {
		var existing string
		if existing, err = opdb.New(tx).GetNotificationUIDByIdempotencyKey(ctx, idemKey); err != nil {
			return fmt.Errorf("notify: management floor replay lookup: %w", err)
		}
		res.UIDs = append(res.UIDs, existing)
	} else {
		return errs.E(errs.CodeInternal, "notify: management floor insert affected an unexpected row count", "affected", fmt.Sprint(n))
	}
	if msg.Kind == KindRecovery && msg.IncidentKey != "" {
		n, err := supersedeAlertsTx(ctx, tx, msg.IncidentKey, atS)
		if err != nil {
			return err
		}
		res.Superseded += n
	}
	return nil
}
