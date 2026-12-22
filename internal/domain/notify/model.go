package notify

// 词汇与常量:与 v013 DDL 的 CHECK 逐字一致(TestV014VocabularyMatchesGo
// 钉死两侧,任何一侧漂移测试即红——docs/lessons/failures.md D-20/D-21
// 词汇分裂事故族)。

import (
	"context"
	"time"
)

// Severity 是通知严重级别(§11.3 "Core 保存通知内容、严重级别…")。
type Severity string

const (
	SeverityInfo     Severity = "INFO"
	SeverityWarning  Severity = "WARNING"
	SeverityError    Severity = "ERROR"
	SeverityCritical Severity = "CRITICAL"
)

var severityVocabulary = map[Severity]bool{
	SeverityInfo:     true,
	SeverityWarning:  true,
	SeverityError:    true,
	SeverityCritical: true,
}

// Kind 是通知类别。ALERT=故障告警(参与合并窗);RECOVERY=明确恢复事实
// (不合并、不受退避限制、投递优先,并作废同 incident 未决告警)。
type Kind string

const (
	KindAlert    Kind = "ALERT"
	KindRecovery Kind = "RECOVERY"
)

var kindVocabulary = map[Kind]bool{
	KindAlert:    true,
	KindRecovery: true,
}

// State 是站内投递记录的状态(v013 DDL CHECK 钉死五词)。
type State string

const (
	// StatePending 已持久化待发送;next_attempt_at 到此刻才可领取
	// (退避与重武装都表达为未来到期)。
	StatePending State = "PENDING"
	// StateSending 已领取、租约中;发送发生在事务外(at-least-once)。
	StateSending State = "SENDING"
	// StateSent 发送成功且落账。终态:已送达永不复活(at-least-once)。
	StateSent State = "SENT"
	// StateFailed 发送失败;attempts 记账,next_attempt_at=now+退避;
	// 退避到期由 Worker 重武装回 PENDING,显式重投也从此态出发。
	StateFailed State = "FAILED"
	// StateExpired 终态:投递生命周期耗尽,或被同 incident 的恢复通知
	// 作废;last_error 记录是哪一种。显式重投(Requeue)是唯一出路。
	StateExpired State = "EXPIRED"
)

var stateVocabulary = map[State]bool{
	StatePending: true, StateSending: true, StateSent: true, StateFailed: true, StateExpired: true,
}

// 退避、租约与合并窗常量(docs/architecture.md §11.3 "相同故障合并并
// 控制发送频率,发送失败有界重试";数值沿用旧仓 telemetry-design §3 的
// 已验证参数)。
const (
	// MergeWindow 是 incident 合并窗:同键告警距上一条 ALERT 记录不足
	// 此值时合并计数不重发。
	MergeWindow = 5 * time.Minute
	// BaseBackoff 是首次失败后的退避;之后指数翻倍。
	BaseBackoff = 10 * time.Second
	// MaxBackoff 是退避封顶(有界重试的界,docs/lessons/concurrency.md)。
	MaxBackoff = time.Hour
	// SendingLease 是 SENDING 领取租约:到期未落账视为结果不明,回收
	// 重发同幂等键。
	SendingLease = 5 * time.Minute
	// DeliveryLifetime 是投递生命周期:到期后自动通道永不再发
	// (EXPIRED),显式重投是唯一出路——有界,不无限重试。
	DeliveryLifetime = 24 * time.Hour
	// maxDueBatch 限定单次 RunOnce 的领取扫描——有界轮,不无限积压
	// (§10 "不回放无限积压")。
	maxDueBatch = 100
)

// BackoffFor 返回第 n 次尝试失败后的退避时长:10s 起指数翻倍,封顶
// MaxBackoff(attempts 1→10s, 2→20s, ..., 10+→1h)。纯函数,可测。
func BackoffFor(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := BaseBackoff
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= MaxBackoff {
			return MaxBackoff
		}
	}
	return d
}

// ShouldAlert 是合并窗的纯函数裁决:距上一条 ALERT 记录 lastAlertAt
// 到达 at 时刻,应发新告警吗?
//
//   - lastAlertAt 零值 = 无历史 → true(首次告警);
//   - at 不晚于 lastAlertAt(时钟回拨)→ true:后于上次告警是事实,
//     不静默丢弃(旧实现用 `>= window || at.Before(last)` 表达,这里
//     拆开让边界 5:00 归"发"钉死);
//   - 窗口内(< window)→ false:折进现有记录,计数递增,不重发;
//   - 恰好达到 window(4:59 < 5:00 ≤ 5:01 的边界:4:59 合并,5:00 起
//     发新告警)→ true:持续故障每窗重告一次。
func ShouldAlert(lastAlertAt, at time.Time, window time.Duration) bool {
	if lastAlertAt.IsZero() {
		return true
	}
	if !at.After(lastAlertAt) {
		return true
	}
	return at.Sub(lastAlertAt) >= window
}

// Message 是发布方提供的一条通知内容事实。
type Message struct {
	// Title 是单行短标题(1..200 字节,控制字符拒绝)。
	Title string
	// Body 是正文(≤4096 字节,允许换行,其余控制字符拒绝)。
	Body string
	// Severity 必须 ∈ 词汇表。
	Severity Severity
	// Kind 必须 ∈ {ALERT, RECOVERY}。
	Kind Kind
	// SubjectRef 是对象引用(产品对象 UID/路径,单行 ≤256)。
	SubjectRef string
	// IncidentKey 是合并窗身份(同一故障的稳定键,单行 ≤256)。
	// ALERT 携带它才参与合并;空 = 每事件独立不合并。
	IncidentKey string
}

// Notification 是交给 Notifier 渠道的一行渲染载荷(发送时从记录读取,
// 不预存进投递行)。IdempotencyKey 是消费端 at-least-once 去重键。
type Notification struct {
	UID            string
	IdempotencyKey string
	Kind           Kind
	IncidentKey    string
	Title          string
	Body           string
	Severity       Severity
	SubjectRef     string
	Recipient      string
	Channel        string
	Attempts       int
	Occurrences    int
}

// Record 是一条站内通知记录的完整读形。
type Record struct {
	Seq            int64
	UID            string
	IdempotencyKey string
	Kind           Kind
	IncidentKey    string
	Title          string
	Body           string
	Severity       Severity
	SubjectRef     string
	Recipient      string
	Channel        string
	State          State
	Attempts       int
	Occurrences    int
	LastAlertAt    time.Time
	NextAttemptAt  time.Time
	LeaseExpires   time.Time
	LastError      string
	ReadAt         time.Time
	SentAt         time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Notification renders this record as a channel payload.
func (r Record) Notification() Notification {
	return Notification{
		UID:            r.UID,
		IdempotencyKey: r.IdempotencyKey,
		Kind:           r.Kind,
		IncidentKey:    r.IncidentKey,
		Title:          r.Title,
		Body:           r.Body,
		Severity:       r.Severity,
		SubjectRef:     r.SubjectRef,
		Recipient:      r.Recipient,
		Channel:        r.Channel,
		Attempts:       r.Attempts,
		Occurrences:    r.Occurrences,
	}
}

// Notifier 是一条薄发送渠道。实现由组装层注入(email/webhook/push
// 等;测试用 fake 记录调用)。Send 收到稳定 IdempotencyKey:渠道若支持
// 幂等,应据此去重——同一键的第二次 Send 是 at-least-once 重发,不是新
// 通知。返回 nil 表示渠道接受;普通 error 进入 FAILED+退避,实现
// PermanentSendFailure 且 Permanent()=true 的 error 直接终态 EXPIRED。
type Notifier interface {
	Send(ctx context.Context, n Notification) error
}

// PermanentSendFailure is implemented by a channel error that another
// automatic attempt cannot repair. Worker records it as terminal EXPIRED;
// channels must not use it for network, timeout or provider 5xx failures.
type PermanentSendFailure interface {
	error
	Permanent() bool
}

// PermanentSendError is the composition-root form of a deterministic channel
// failure whose provider details must not be retained in the notification row.
type PermanentSendError struct {
	Reason string
}

func (e *PermanentSendError) Error() string {
	if e == nil || e.Reason == "" {
		return "notify: permanent channel failure"
	}
	return "notify: permanent channel failure: " + e.Reason
}

func (e *PermanentSendError) Permanent() bool { return e != nil }

// EnqueueResult 汇总一次发布的效果。
type EnqueueResult struct {
	// UIDs 是匹配规则 fan-out 出的记录 uid(幂等重放时返回既有行)。
	UIDs []string
	// Created=true 表示本次调用创建了新记录;false=幂等重放/全部合并。
	Created bool
	// Merged=true 表示至少一次落进了合并窗内的既有告警(计数递增,
	// 未重发)。
	Merged bool
	// Superseded 是恢复通知作废的未决告警数。
	Superseded int
	// Suppressed 是管理类消息因收件人不是可证管理员而跳过的命中规则数
	// (naslo-rgaty 强读法,§11.3):计数是「按角色收紧」的可断言留痕——
	// 跳过不是静默丢弃,调用面/审计能看到少投了哪几条。用户面消息恒 0。
	Suppressed int
}

// RunStats 汇总一次 Worker pass(测试/运维观测面)。
type RunStats struct {
	// Reclaimed:租约过期、从 SENDING 重置回 PENDING 的行数。
	Reclaimed int
	// Rearmed:退避到期、从 FAILED 重武装回 PENDING 的行数。
	Rearmed int
	// Sent:渠道接受且落账成功的行数。
	Sent int
	// Failed:渠道拒绝、转入 FAILED+退避的行数。
	Failed int
	// Expired:生命周期耗尽、渠道未注册或确定性渠道拒绝而转 EXPIRED 的行数。
	Expired int
	// Skipped:领取 CAS 输给并发者的行数。
	Skipped int
}
