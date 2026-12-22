package notify

// Worker:驱动 notifications 状态机(见 doc.go 的状态图)。每一步都是
// 幂等或 CAS 守护的,RunOnce 可安全重复调用;发送发生在任何数据库事务
// 之外——at-least-once 是诚实的:渠道收下与落账之间崩溃,租约到期后
// 同一幂等键重发,消费端按键去重(§11.3 发送失败有界重试)。瞬态错误
// 进入 FAILED 退避,明确的确定性渠道错误直接转 EXPIRED。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// errCrashInjected 从 RunOnce 冒泡,标记"发送成功、落账前崩溃"的测试
// 注入点(Config.CrashAfterSend 命中)。生产缝恒为 nil,永不产生。
var errCrashInjected = errors.New("notify: simulated crash after send, before settlement")

const outcomeUnknownNote = "outcomeUnknown: sending lease expired before the result was recorded"

// RunOnce 执行一次完整 worker pass:回收过期租约 → 重武装到期退避 →
// 驱动全部到期记录(领取 CAS → 事务外发送 → 落账)。now 由调用方提供
// (注入时钟,测试无 sleep)。
func (s *Service) RunOnce(ctx context.Context, now time.Time) (RunStats, error) {
	now = now.UTC()
	nowS := jsonx.FormatTime(now)
	leaseS := jsonx.FormatTime(now.Add(SendingLease))
	var stats RunStats

	// 1. 租约过期回收:SENDING → PENDING。那次尝试的结果不明(渠道可能
	//    已投递也可能没有)——同幂等键重发,结果不明记入 last_error,
	//    绝不把超时解读为"对端没收到"。
	n, err := s.reclaimStaleSending(ctx, nowS)
	if err != nil {
		return stats, err
	}
	stats.Reclaimed = n

	// 2. 退避到期重武装:FAILED → PENDING(next_attempt_at 已到期)。
	//    指数退避封顶 MaxBackoff;超过投递生命周期的行在投递步直接
	//    EXPIRED,不再自动发送(有界重试的界)。
	n, err = s.rearmBackoff(ctx, nowS)
	if err != nil {
		return stats, err
	}
	stats.Rearmed = n

	// 3. 驱动到期记录。
	uids, err := s.scanDue(ctx, nowS)
	if err != nil {
		return stats, err
	}
	for _, uid := range uids {
		crash, err := s.deliverOne(ctx, uid, now, nowS, leaseS, &stats)
		if err != nil {
			return stats, err
		}
		if crash != nil {
			return stats, crash
		}
	}
	return stats, nil
}

// reclaimStaleSending 把租约到期的 SENDING 行重置回 PENDING。批量 CAS,
// 条件即状态机守卫(state='SENDING' AND lease_expires_at<=now),一次
// UPDATE 收敛,无需逐行领取。
func (s *Service) reclaimStaleSending(ctx context.Context, nowS string) (int, error) {
	var n int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		candidates, err := opdb.New(tx).ListStaleSendingNotifications(ctx, nowS)
		if err != nil {
			return err
		}
		n, err = opdb.New(tx).ReclaimStaleNotifications(ctx, opdb.ReclaimStaleNotificationsParams{
			LastError: outcomeUnknownNote, UpdatedAt: nowS, LeaseCutoff: nowS,
		})
		if err != nil {
			return err
		}
		if n != int64(len(candidates)) {
			return errs.E(errs.CodeInternal, "notify: stale lease reclaim count differs from its transactional candidate set", "affected", fmt.Sprint(n), "candidates", fmt.Sprint(len(candidates)))
		}
		for _, candidate := range candidates {
			stored, err := getNotificationTx(ctx, tx, candidate)
			if err != nil {
				return err
			}
			if stored.State != string(StatePending) || stored.LeaseExpiresAt != "" ||
				stored.LastError != outcomeUnknownNote || stored.UpdatedAt != nowS {
				return errs.E(errs.CodeInternal, "notify: reclaimed notification differs from its transactional readback", "uid", candidate)
			}
		}
		return nil
	})
	return int(n), err
}

// rearmBackoff 把退避到期的 FAILED 行重武装为 PENDING(自动重试腿;
// 显式重投腿在 Requeue)。
func (s *Service) rearmBackoff(ctx context.Context, nowS string) (int, error) {
	var n int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		candidates, err := opdb.New(tx).ListDueFailedNotifications(ctx, nowS)
		if err != nil {
			return err
		}
		n, err = opdb.New(tx).RearmBackoffNotifications(ctx, opdb.RearmBackoffNotificationsParams{
			UpdatedAt: nowS, DueAt: nowS,
		})
		if err != nil {
			return err
		}
		if n != int64(len(candidates)) {
			return errs.E(errs.CodeInternal, "notify: backoff rearm count differs from its transactional candidate set", "affected", fmt.Sprint(n), "candidates", fmt.Sprint(len(candidates)))
		}
		for _, candidate := range candidates {
			stored, err := getNotificationTx(ctx, tx, candidate)
			if err != nil {
				return err
			}
			if stored.State != string(StatePending) || stored.UpdatedAt != nowS {
				return errs.E(errs.CodeInternal, "notify: rearmed notification differs from its transactional readback", "uid", candidate)
			}
		}
		return nil
	})
	return int(n), err
}

// scanDue 取有界一批到期记录:恢复优先于普通告警(§11.3 合并语义的
// 投递序落法),同级按到期时刻与到达序。
func (s *Service) scanDue(ctx context.Context, nowS string) ([]string, error) {
	var uids []string
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListDueNotifications(ctx, opdb.ListDueNotificationsParams{
			DueAt: nowS, Limit: maxDueBatch,
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			uids = append(uids, row)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return uids, nil
}

// deliverOne 驱动单条到期记录:重读(发送时取当前内容)→ 生命周期
// 判定 → 渠道解析 → 领取 CAS → 事务外发送 → 落账 CAS。
func (s *Service) deliverOne(ctx context.Context, uid string, now time.Time, nowS, leaseS string, stats *RunStats) (crash error, err error) {
	rec, err := s.Get(ctx, uid)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return nil, nil // 行已被并发清理:跳过,不伪造投递
		}
		if errs.Is(err, errs.CodeInternal) {
			// 坏行(naslo-04v 审查 R3):存储事实不可解码是确定性失败,
			// 本拍重试永不自愈;中止整批会饿死其后所有到期行。跳过并
			// 计数:记录保留证据原样落库,绝不改写、绝不当作已投递。
			stats.Skipped++
			return nil, nil
		}
		return nil, err
	}
	if rec.State != StatePending {
		return nil, nil // 已非可领取态(并发者动了它):跳过,不伪造投递
	}
	// 投递生命周期耗尽:EXPIRED,自动通道永不再发——显式 Requeue 是
	// 唯一出路(发送失败有界重试的"界");该动词的传输面是管理 API
	// POST /api/v1/notifications/{uid}/requeue(naslo-n6fcc,admin 角色门)。
	if now.Sub(rec.CreatedAt) >= DeliveryLifetime {
		return nil, s.expirePending(ctx, uid, "delivery lifetime exceeded", nowS, stats)
	}
	nb, ok := s.notifierFor(rec.Channel)
	if !ok {
		// 渠道未注册:配置错误,重试永不自愈 → 直接 EXPIRED(有界,
		// 不无限重试一条永远发不出去的记录)。
		return nil, s.expirePending(ctx, uid,
			"no notifier registered for channel "+rec.Channel, nowS, stats)
	}
	// 领取 CAS:PENDING→SENDING(条件含 next_attempt_at,退避天然被
	// 尊重)。RowsAffected 两段式:0 行 = 输给了并发者,本轮跳过。
	claimed, err := s.claim(ctx, uid, leaseS, nowS)
	if err != nil {
		return nil, err
	}
	if !claimed {
		stats.Skipped++
		return nil, nil
	}
	// 发送在事务外(at-least-once 交接点)。
	sendErr := nb.Send(ctx, rec.Notification())
	if s.crashSend != nil && s.crashSend(rec) {
		// 测试注入:渠道已接受,落账写未发生——状态留在 SENDING,
		// 租约到期后同幂等键重发。
		return errCrashInjected, nil
	}
	if sendErr != nil {
		var permanent PermanentSendFailure
		if errors.As(sendErr, &permanent) && permanent.Permanent() {
			applied, err := s.expireSending(ctx, uid, truncateErr(sendErr), nowS)
			if err != nil {
				return nil, err
			}
			if applied {
				stats.Expired++
			} else {
				stats.Skipped++
			}
			return nil, nil
		}
		// 失败:FAILED + 指数退避(attempts 已在领取 CAS 中递增)。
		next := now.Add(BackoffFor(rec.Attempts + 1))
		applied, err := s.failBackoff(ctx, uid, jsonx.FormatTime(next), truncateErr(sendErr), nowS)
		if err != nil {
			return nil, err
		}
		if applied {
			stats.Failed++
		} else {
			stats.Skipped++
		}
		return nil, nil
	}
	applied, err := s.settleSent(ctx, uid, nowS)
	if err != nil {
		return nil, err
	}
	if applied {
		stats.Sent++
	} else {
		// 落账 CAS 0 行:租约被并发回收,新状态归回收者,不覆盖。
		stats.Skipped++
	}
	return nil, nil
}

// expireSending:SENDING→EXPIRED。provider 明确拒绝无效请求或令牌时
// 不进入退避链;CAS 与事务内读回保护并发 lease 回收者。
func (s *Service) expireSending(ctx context.Context, uid, reason, nowS string) (bool, error) {
	applied := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).ExpireSendingNotificationCAS(ctx, opdb.ExpireSendingNotificationCASParams{
			LastError: reason, UpdatedAt: nowS, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: permanent expiration CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.State != string(StateExpired) || stored.LastError != reason ||
			stored.LeaseExpiresAt != "" || stored.UpdatedAt != nowS {
			return errs.E(errs.CodeInternal, "notify: permanently expired notification differs from its transactional readback", "uid", uid)
		}
		applied = true
		return nil
	})
	return applied, err
}

// claim:PENDING→SENDING。CAS 守护使两个 worker(或重放的 pass)
// 永不双领取同一行——at-least-once 的"至多一次在途"半边。
func (s *Service) claim(ctx context.Context, uid, leaseS, nowS string) (bool, error) {
	claimed := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, err := getNotificationTx(ctx, tx, uid)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if before.State != string(StatePending) {
			return nil
		}
		n, err := opdb.New(tx).ClaimNotificationCAS(ctx, opdb.ClaimNotificationCASParams{
			LeaseExpiresAt: leaseS, UpdatedAt: nowS, Uid: uid, DueAt: nowS,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: claim CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if before.Attempts == int64(^uint(0)>>1) {
			return errs.E(errs.CodeInternal, "notify: attempt counter exceeded the platform integer range before claim", "uid", uid)
		}
		if stored.State != string(StateSending) || stored.LeaseExpiresAt != leaseS ||
			stored.Attempts != before.Attempts+1 || stored.UpdatedAt != nowS {
			return errs.E(errs.CodeInternal, "notify: claimed notification differs from its transactional readback", "uid", uid)
		}
		claimed = true
		return nil
	})
	return claimed, err
}

// settleSent:SENDING→SENT,记录 sent_at 并清租约/错误。落账 CAS 守护
// SENDING→SENT 的唯一合法来源(自己的领取)。
func (s *Service) settleSent(ctx context.Context, uid, sentS string) (bool, error) {
	applied := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SettleSentNotificationCAS(ctx, opdb.SettleSentNotificationCASParams{
			SentAt: sentS, UpdatedAt: sentS, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: settlement CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.State != string(StateSent) || stored.SentAt != sentS ||
			stored.LeaseExpiresAt != "" || stored.LastError != "" || stored.UpdatedAt != sentS {
			return errs.E(errs.CodeInternal, "notify: sent notification differs from its transactional readback", "uid", uid)
		}
		applied = true
		return nil
	})
	return applied, err
}

// failBackoff:SENDING→FAILED,写入退避到期时刻与失败原因。
func (s *Service) failBackoff(ctx context.Context, uid, nextS, lastErr, nowS string) (bool, error) {
	applied := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).FailNotificationBackoffCAS(ctx, opdb.FailNotificationBackoffCASParams{
			NextAttemptAt: nextS, LastError: lastErr, UpdatedAt: nowS, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: failure CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.State != string(StateFailed) || stored.NextAttemptAt != nextS ||
			stored.LeaseExpiresAt != "" || stored.LastError != lastErr || stored.UpdatedAt != nowS {
			return errs.E(errs.CodeInternal, "notify: failed notification differs from its transactional readback", "uid", uid)
		}
		applied = true
		return nil
	})
	return applied, err
}

// expirePending:PENDING→EXPIRED(生命周期耗尽/渠道未注册),记原因。
func (s *Service) expirePending(ctx context.Context, uid, reason, nowS string, stats *RunStats) error {
	applied := false
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).ExpirePendingNotificationCAS(ctx, opdb.ExpirePendingNotificationCASParams{
			LastError: reason, UpdatedAt: nowS, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: expiration CAS affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(n))
		}
		stored, err := getNotificationTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		if stored.State != string(StateExpired) || stored.LastError != reason || stored.UpdatedAt != nowS {
			return errs.E(errs.CodeInternal, "notify: expired notification differs from its transactional readback", "uid", uid)
		}
		applied = true
		return nil
	})
	if err != nil {
		return err
	}
	if applied {
		stats.Expired++
	}
	return nil
}

func (s *Service) notifierFor(channel string) (Notifier, bool) {
	nb, ok := s.notifiers[channel]
	return nb, ok
}

// truncateErr 把渠道错误文本压进 last_error 的容量(512 字节,按 rune
// 边界截断,不产生半个 UTF-8 序列)。截断只做容量纪律,不改写内容:
// 结果是原文的字节前缀。
func truncateErr(err error) string {
	const max = 512
	msg := err.Error()
	if len(msg) <= max {
		return msg
	}
	cut := msg[:max]
	// 回看尾部 rune 的首字节(至多 3 字节):从它起解码失败 = 恰好切在
	// 多字节 rune 中间 → 把残缺序列整段剥掉,落回完整 rune 边界。
	for i := 1; i <= utf8.UTFMax-1 && i <= len(cut); i++ {
		b := cut[len(cut)-i]
		if b&0xC0 == 0x80 {
			continue // 连续字节:再往前找首字节
		}
		if r, size := utf8.DecodeRuneInString(cut[len(cut)-i:]); r == utf8.RuneError && size == 1 {
			cut = cut[:len(cut)-i]
		}
		break
	}
	return cut
}
