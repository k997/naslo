package notify

// 站内记录的持久面:发布(fan-out+合并窗+恢复作废)、显式重投(带
// notify.requeue 审计)、已读落账、记录读取。写全部走单事务 Mutate,
// 状态迁移全部 CAS(UPDATE...WHERE state=from)+ RowsAffected 两段式
// (docs/lessons/persistence.md §3)。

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
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// requeueAuditAction 是显式重投的审计词汇。v013 的 audit_events action
// CHECK 已收录它(扩展词汇走 v012 预留的 schema 重建路径);v013_test 把
// 两侧钉成一份词汇,任何漂移即红。
const requeueAuditAction = "notify.requeue"

// Enqueue 在站内落一条通知事实:发布方以 idempotencyKey 标记"同一事实"
// (at-least-once 的幂等地基),内容在 msg。按订阅规则 fan-out:
//
//   - 校验(ValidateMessage)失败 → typed SCHEMA_INVALID,不落任何行;
//   - 无规则命中 → typed NOT_FOUND(发布方显式知道"没人监听",不静默
//     丢弃);
//   - ALERT + incident_key:合并窗纯函数 ShouldAlert 裁决——距上一条
//     活跃告警不足 MergeWindow 时折进既有记录(occurrences+1,不重发);
//   - RECOVERY + incident_key:插入恢复记录,并把同 incident 下尚未
//     发送(state=PENDING)的告警作废为 EXPIRED(恢复优先:未决告警
//     不再打扰,在途 SENDING 无法召回);
//   - 幂等重放:同 (idempotencyKey, rule) 组合的第二次发布命中 UNIQUE,
//     返回既有记录,Created=false,零新副作用(§9 "同请求重试接回原结果")。
func (s *Service) Enqueue(ctx context.Context, idempotencyKey string, msg Message) (EnqueueResult, error) {
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		// 缺失幂等键单独立项(调用方漏填,与填错形状区分——两个修复
		// 动作不同:补键 vs 改格式)。
		return EnqueueResult{}, errs.E(errs.CodeIdempotencyKeyRequired,
			"notify: publish rejected: idempotency key is required: publishers must supply a stable key for the fact they publish")
	}
	if problems := ValidateMessage(key, msg); len(problems) > 0 {
		return EnqueueResult{}, errs.E(errs.CodeSchemaInvalid,
			"notify: publish rejected: "+joinReasons(problems))
	}
	rules, _, err := s.matchedRules(ctx, msg, MessageClassUser)
	if err != nil {
		return EnqueueResult{}, err
	}
	if len(rules) == 0 {
		return EnqueueResult{}, errs.E(errs.CodeNotFound,
			"notify: no active notification rule subscribes this message",
			"severity", string(msg.Severity), "kind", string(msg.Kind), "subjectRef", msg.SubjectRef)
	}
	at := s.clock().UTC()
	var res EnqueueResult
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, r := range rules {
			if err := s.applyRuleTx(ctx, tx, r, key, msg, at, &res); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return EnqueueResult{}, err
	}
	// 发布点在站内记录事务成功提交之后(events.go 文件头:提交后的状态
	// 变化提示,事件是记录的伴生提示,不是独立事实)。仅可观察变化发一词:
	// Created(新记录)/Merged(合并计数递增)/Superseded>0(恢复作废
	// 未决告警);幂等重放(零新副作用接回原行)不发——发提示就是把没
	// 发生的变化谎报给前台。Publish 永不失败也永不阻塞,不影响返回值;
	// 载荷恒空对象,§11.3 敏感清单不进 SSE 出站面。
	if res.Created || res.Merged || res.Superseded > 0 {
		publishRecordChanged(s.bus)
	}
	return res, nil
}

// applyRuleTx fans one message out through one rule inside the caller's
// transaction: 幂等先行 → 合并窗裁决(按规则定向)→ INSERT(UNIQUE 幂等)
// → 恢复作废。
func (s *Service) applyRuleTx(ctx context.Context, tx *sql.Tx, r Rule, key string, msg Message, at time.Time, res *EnqueueResult) error {
	idemKey := key + "/" + r.UID
	atS := jsonx.FormatTime(at)
	// 幂等先行(naslo-04v 审查 R1):同 (idempotencyKey, rule) 的重放是
	// 同一事实的再次到达——接回原行,零新副作用(§9)。判定必须先于合并窗:
	// 重放落在合并窗内时,先走合并分支会把原行 occurrences 虚增、把幂等
	// 重放谎报成 Merged,接回语义被吞。
	replayUID, err := opdb.New(tx).GetNotificationUIDByIdempotencyKey(ctx, idemKey)
	if err == nil {
		res.UIDs = append(res.UIDs, replayUID)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("notify: idempotency probe: %w", err)
	}
	// 合并窗:仅 ALERT 且携带 incident_key(生产 Enqueue 恒有幂等键)。
	// 合并按规则定向(naslo-04v 审查 R2):fan-out 下同一 incident 每
	// 条规则各有自己的记录,合并只递增本规则(recipient+channel 即规则
	// 的投递身份)的最新行;不过滤会把计数落在别的规则的记录上。
	if msg.Kind == KindAlert && msg.IncidentKey != "" {
		found, err := opdb.New(tx).GetLatestMergeAlert(ctx, opdb.GetLatestMergeAlertParams{
			IncidentKey: msg.IncidentKey, Recipient: r.Recipient, Channel: r.Channel,
		})
		switch {
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("notify: look up incident: %w", err)
		case err == nil:
			last, perr := jsonx.ParseTime(found.LastAlertAt)
			if perr != nil {
				return errs.E(errs.CodeInternal,
					"notify: stored last_alert_at is undecodable", "uid", found.Uid)
			}
			if !ShouldAlert(last, at, MergeWindow) {
				// 窗口内:计数递增,不重发。锚 = 上一条 ALERT 的
				// last_alert_at(合并不再后移锚点:持续故障每窗
				// 重告一次,不被自我续期)。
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
				// n==0:活跃告警在读写之间被作废(恢复到达)——本次
				// occurrence 是新事实,落新记录,绝不静默丢。
			}
		}
	}
	uid := ids.NewUID("nt-")
	n, err := opdb.New(tx).InsertNotificationDoNothing(ctx, opdb.InsertNotificationDoNothingParams{
		Uid: uid, IdempotencyKey: idemKey, Kind: string(msg.Kind),
		IncidentKey: msg.IncidentKey, Title: msg.Title, Body: msg.Body,
		Severity: string(msg.Severity), SubjectRef: msg.SubjectRef, Recipient: r.Recipient,
		Channel: r.Channel, LastAlertAt: atS, NextAttemptAt: atS, CreatedAt: atS, UpdatedAt: atS,
	})
	if err != nil {
		return err
	}
	if n == 1 {
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.UID != uid || stored.IdempotencyKey != idemKey || stored.Kind != string(msg.Kind) ||
			stored.IncidentKey != msg.IncidentKey || stored.Title != msg.Title || stored.Body != msg.Body ||
			stored.Severity != string(msg.Severity) || stored.SubjectRef != msg.SubjectRef ||
			stored.Recipient != r.Recipient || stored.Channel != r.Channel ||
			stored.State != string(StatePending) || stored.Attempts != 0 || stored.Occurrences != 1 ||
			stored.LastAlertAt != atS || stored.NextAttemptAt != atS ||
			stored.CreatedAt != atS || stored.UpdatedAt != atS {
			return errs.E(errs.CodeInternal, "notify: inserted notification differs from its transactional readback", "uid", uid)
		}
		res.Created = true
		res.UIDs = append(res.UIDs, uid)
	} else if n == 0 {
		// 幂等重放:接回既有行,不造第二条副作用(§9)。
		var existing string
		if existing, err = opdb.New(tx).GetNotificationUIDByIdempotencyKey(ctx, idemKey); err != nil {
			return fmt.Errorf("notify: replay lookup: %w", err)
		}
		res.UIDs = append(res.UIDs, existing)
	} else {
		return errs.E(errs.CodeInternal, "notify: notification insert affected an unexpected row count", "affected", fmt.Sprint(n))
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

const supersedeByRecovery = "superseded by recovery"

// supersedeAlertsTx 作废同 incident 下尚未发送(PENDING)的告警:恢复
// 到达 → 未决告警不再打扰(验收:恢复优先于未决告警)。已在途 SENDING
// 的不召回——at-least-once 不假装能撤回已派发。CAS + RowsAffected 两段式。
func supersedeAlertsTx(ctx context.Context, tx *sql.Tx, incidentKey, atS string) (int, error) {
	candidates, err := opdb.New(tx).ListPendingAlertsByIncident(ctx, incidentKey)
	if err != nil {
		return 0, err
	}
	n, err := opdb.New(tx).SupersedePendingAlertsByRecovery(ctx, opdb.SupersedePendingAlertsByRecoveryParams{
		LastError: supersedeByRecovery, UpdatedAt: atS, IncidentKey: incidentKey,
	})
	if err != nil {
		return 0, err
	}
	if n != int64(len(candidates)) {
		return 0, errs.E(errs.CodeInternal, "notify: recovery supersede count differs from its transactional candidate set", "incidentKey", incidentKey, "affected", fmt.Sprint(n), "candidates", fmt.Sprint(len(candidates)))
	}
	for _, candidate := range candidates {
		stored, err := getNotificationTx(ctx, tx, candidate)
		if err != nil {
			return 0, err
		}
		if stored.State != string(StateExpired) || stored.LastError != supersedeByRecovery || stored.UpdatedAt != atS {
			return 0, errs.E(errs.CodeInternal, "notify: superseded alert differs from its transactional readback", "uid", candidate)
		}
	}
	return int(n), nil
}

// Requeue 显式重投一条 FAILED 或 EXPIRED 记录(验收:FAILED→PENDING;
// EXPIRED 入口 = 旧仓 24h 生命周期后显式重投场景的移植——自动通道已停,
// 显式重投是唯一出路)。PENDING/SENDING 是活工作,SENT 是终态(at-least-once:
// 已送达永不复活),三者 Requeue 均 typed LIFECYCLE_CONFLICT。
//
// 重投保留同一幂等键(渠道端据此去重),next_attempt_at 与 created_at
// 一并重置为当下——重投重开 24h 投递生命周期(移植旧仓 Redeliver 语义:
// 显式重投 = 重新投递,不是让超期记录立刻再超期)。同一 Mutate 内落一条
// notify.requeue 审计:审计失败 → 重投随事务回滚(同事务形状)。
func (s *Service) Requeue(ctx context.Context, uid, actor, reason string) error {
	if err := validateSingleLineField("actor", actor, 128); err != nil {
		return err
	}
	if err := validateSingleLineField("reason", reason, 256); err != nil {
		return err
	}
	nowS := jsonx.FormatTime(s.clock().UTC())
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		state, err := opdb.New(tx).GetNotificationState(ctx, uid)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return errs.E(errs.CodeNotFound, "notify: notification not found", "uid", uid)
		case err != nil:
			return err
		case state != string(StateFailed) && state != string(StateExpired):
			return errs.E(CodeLifecycleConflict,
				"notify: only a FAILED or EXPIRED notification can be requeued",
				"uid", uid, "state", state)
		}
		n, err := opdb.New(tx).RequeueNotificationCAS(ctx, opdb.RequeueNotificationCASParams{
			NextAttemptAt: nowS, CreatedAt: nowS, UpdatedAt: nowS, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			// 并发者已改变状态:重读后由调用方重决,绝不静默覆盖。
			return errs.E(CodeLifecycleConflict,
				"notify: requeue lost the state race", "uid", uid)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: requeue CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.State != string(StatePending) || stored.NextAttemptAt != nowS ||
			stored.CreatedAt != nowS || stored.UpdatedAt != nowS ||
			stored.LeaseExpiresAt != "" || stored.LastError != "" {
			return errs.E(errs.CodeInternal, "notify: requeued notification differs from its transactional readback", "uid", uid)
		}
		return appendRequeueAuditTx(ctx, tx, actor, uid, reason, nowS)
	})
}

// appendRequeueAuditTx 在重投事务内落一条审计行(§12 审计同事务形状)。
// actor_id 空串写 NULL(没有身份就没有身份,不伪造 actor);details 以
// canonical JSON 落库,键序确定。
func appendRequeueAuditTx(ctx context.Context, tx *sql.Tx, actor, target, reason, atS string) error {
	details := "{}"
	if reason != "" {
		b, err := jsonx.CanonicalJSON(map[string]string{"reason": reason})
		if err != nil {
			return fmt.Errorf("notify: encode audit details: %w", err)
		}
		details = string(b)
	}
	// RowsAffected 两段式(纪律 2,与同表 appendNotifyAuditTx /
	// audit.insertEvent 同款):err 先上抛;审计行是单行 INSERT,n!=1 的
	// 落库不是成功——审计是取证面,半态宁可 typed 失败(naslo-h3cee④)。
	n, err := opdb.New(tx).InsertNotifyRequeueAudit(ctx, opdb.InsertNotifyRequeueAuditParams{
		ID: ids.NewUID("ae-"), At: atS, ActorID: sql.NullString{String: actor, Valid: actor != ""}, Target: target,
		DetailsJson: details, CreatedAt: jsonx.FormatTime(time.Now()),
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("notify: requeue audit insert affected %d rows, want 1", n))
	}
	return nil
}

// MarkRead 落站内已读时刻(§11.3 "已读状态" 是 NAS 持久状态;个人面
// naslo-smuz/pkod 裁决:按会话主体范围)。幂等:已读记录重放 no-op,
// 绝不覆盖首读时刻;记录不存在或属于他人 → NOT_FOUND(同形答案,不泄
// 露他人记录的存在性)。
func (s *Service) MarkRead(ctx context.Context, uid, recipient string, at time.Time) error {
	atS := jsonx.FormatTime(at.UTC())
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).MarkNotificationReadCAS(ctx, opdb.MarkNotificationReadCASParams{
			ReadAt: atS, UpdatedAt: atS, Uid: uid, Recipient: recipient,
		})
		if err != nil {
			return err
		}
		if n == 1 {
			stored, err := getNotificationTx(ctx, tx, uid)
			if err != nil {
				return err
			}
			if stored.ReadAt != atS || stored.UpdatedAt != atS {
				return errs.E(errs.CodeInternal, "notify: read marker differs from its transactional readback", "uid", uid)
			}
			return nil
		}
		if n != 0 {
			return errs.E(errs.CodeInternal, "notify: read marker CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		// 0 行 = 未知 uid / 他人记录 / 已读三者之一。按本人范围复查:
		// 本人已读 → 幂等 no-op;查无此行(含他人记录)→ NOT_FOUND。
		readAt, err := opdb.New(tx).GetNotificationReadStateForRecipient(ctx, opdb.GetNotificationReadStateForRecipientParams{
			Uid: uid, Recipient: recipient,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "notify: notification not found", "uid", uid)
		}
		if err != nil {
			return err
		}
		if readAt == "" {
			// CAS 0 行但本人记录仍未读:读写之间被并发改写且不再满足
			// CAS 前置(read_at 非空)——按幂等路径处理前先证实已读。
			return errs.E(errs.CodeInternal, "notify: read marker CAS missed an unread row it owns", "uid", uid)
		}
		return nil // 已读:重放 no-op
	})
}

// notificationReadback is deliberately a raw storage shape. Write verification
// only compares the columns touched by a statement and must not parse unrelated
// timestamps: a corrupt neighboring field should not turn a successful worker
// transition into a batch-wide failure.
type notificationReadback struct {
	UID, IdempotencyKey, Kind, IncidentKey, Title, Body string
	Severity, SubjectRef, Recipient, Channel, State     string
	Attempts, Occurrences                               int64
	LastAlertAt, NextAttemptAt, LeaseExpiresAt          string
	LastError, ReadAt, SentAt, CreatedAt, UpdatedAt     string
}

func getNotificationTx(ctx context.Context, tx *sql.Tx, uid string) (notificationReadback, error) {
	row, err := opdb.New(tx).GetNotificationByUID(ctx, uid)
	if err != nil {
		return notificationReadback{}, err
	}
	return notificationReadback{
		UID: row.Uid, IdempotencyKey: row.IdempotencyKey,
		Kind: row.Kind, IncidentKey: row.IncidentKey, Title: row.Title, Body: row.Body,
		Severity: row.Severity, SubjectRef: row.SubjectRef, Recipient: row.Recipient,
		Channel: row.Channel, State: row.State, Attempts: row.Attempts, Occurrences: row.Occurrences,
		LastAlertAt: row.LastAlertAt, NextAttemptAt: row.NextAttemptAt,
		LeaseExpiresAt: row.LeaseExpiresAt, LastError: row.LastError, ReadAt: row.ReadAt,
		SentAt: row.SentAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

// Get 读取一条记录的完整读形。
func (s *Service) Get(ctx context.Context, uid string) (Record, error) {
	var rec Record
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNotificationByUID(ctx, uid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound, "notify: notification not found")
			}
			return err
		}
		rec, err = mapNotificationRecord(notificationStoredRow{
			Seq: row.Seq, UID: row.Uid, IdempotencyKey: row.IdempotencyKey,
			Kind: row.Kind, IncidentKey: row.IncidentKey, Title: row.Title, Body: row.Body,
			Severity: row.Severity, SubjectRef: row.SubjectRef, Recipient: row.Recipient,
			Channel: row.Channel, State: row.State, Attempts: row.Attempts, Occurrences: row.Occurrences,
			LastAlertAt: row.LastAlertAt, NextAttemptAt: row.NextAttemptAt,
			LeaseExpiresAt: row.LeaseExpiresAt, LastError: row.LastError, ReadAt: row.ReadAt,
			SentAt: row.SentAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
		return err
	})
	if err != nil {
		return Record{}, err
	}
	return rec, nil
}

// notificationStoredRow is the explicit query-row transfer shape shared by
// generated :one and :many notification reads.
type notificationStoredRow struct {
	Seq                                                                   int64
	UID, IdempotencyKey, Kind, IncidentKey, Title, Body                   string
	Severity, SubjectRef, Recipient, Channel, State                       string
	Attempts, Occurrences                                                 int64
	LastAlertAt, NextAttemptAt, LeaseExpiresAt, LastError, ReadAt, SentAt string
	CreatedAt, UpdatedAt                                                  string
}

// mapNotificationRecord transfers every selected field, then parses the
// required and optional time facts with the existing fail-closed behavior.
func mapNotificationRecord(row notificationStoredRow) (Record, error) {
	if int64(int(row.Attempts)) != row.Attempts || int64(int(row.Occurrences)) != row.Occurrences {
		return Record{}, errs.E(errs.CodeInternal, "notify: stored notification counters exceed the platform integer range", "uid", row.UID)
	}
	rec := Record{
		Seq: row.Seq, UID: row.UID, IdempotencyKey: row.IdempotencyKey,
		Kind: Kind(row.Kind), IncidentKey: row.IncidentKey, Title: row.Title, Body: row.Body,
		Severity: Severity(row.Severity), SubjectRef: row.SubjectRef, Recipient: row.Recipient,
		Channel: row.Channel, State: State(row.State), Attempts: int(row.Attempts), Occurrences: int(row.Occurrences),
		LastError: row.LastError,
	}
	for _, c := range []struct {
		label string
		raw   string
		dst   *time.Time
	}{
		{"last_alert_at", row.LastAlertAt, &rec.LastAlertAt},
		{"next_attempt_at", row.NextAttemptAt, &rec.NextAttemptAt},
		{"created_at", row.CreatedAt, &rec.CreatedAt},
		{"updated_at", row.UpdatedAt, &rec.UpdatedAt},
	} {
		t, err := jsonx.ParseTime(c.raw)
		if err != nil {
			return Record{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("notify: stored %s is undecodable", c.label), "uid", rec.UID)
		}
		*c.dst = t
	}
	for _, c := range []struct {
		label string
		raw   string
		dst   *time.Time
	}{
		{"lease_expires_at", row.LeaseExpiresAt, &rec.LeaseExpires},
		{"read_at", row.ReadAt, &rec.ReadAt},
		{"sent_at", row.SentAt, &rec.SentAt},
	} {
		if c.raw == "" {
			continue // '' = 无租约/未读:合法缺席,非损坏
		}
		t, err := jsonx.ParseTime(c.raw)
		if err != nil {
			return Record{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("notify: stored %s is undecodable", c.label), "uid", rec.UID)
		}
		*c.dst = t
	}
	return rec, nil
}

func validateSingleLineField(label, v string, maxLen int) error {
	if len(v) > maxLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("notify: %s is %d bytes, max %d", label, len(v), maxLen))
	}
	if containsControl(v, false) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("notify: %s contains control characters", label))
	}
	return nil
}
