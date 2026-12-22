package notify

// Service 是通知域的装配面:双池控制库、注入时钟、注入渠道注册表;
// 订阅规则持久在 notify_rules 表(v022,见 rules_store.go——内存注册表
// 已退役,重启后规则与发布链同活)。

import (
	"context"
	"sort"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/sqlite"
)

// CodeLifecycleConflict 是状态机准入的专用 wire 码:对不处于可重投态
// (FAILED/EXPIRED)的记录调用 Requeue、或对不存在的记录做状态迁移。
// 409 + REPLAN:调用方重读当前状态再决定,绝不盲重试(与
// RESOURCE_VERSION_CONFLICT 同族,单独立项以免冒充资源版本冲突)。
const CodeLifecycleConflict errs.Code = "LIFECYCLE_CONFLICT"

func init() {
	errs.Declare(CodeLifecycleConflict)
	errs.Define(CodeLifecycleConflict, 409, errs.Replan)
}

// Config wires a Service.
type Config struct {
	// DB 是已打开的控制库(迁移链到 v13)。必填。
	DB *sqlite.DB
	// Clock 提供时间;nil = time.Now。测试全程注入。
	Clock func() time.Time
	// Notifiers 按渠道名注册发送实现(规则.channel → Notifier)。
	// 未注册渠道的记录由 Worker 判 EXPIRED(配置错误,重试不会自愈)。
	Notifiers map[string]Notifier
	// CrashAfterSend 是测试专用注入缝:渠道 Send 成功之后、落账之前
	// 调用;返回 true 时本次 pass 以 ErrCrashInjected 中断,模拟
	// "发送成功、落账前崩溃"——at-least-once 的验收注入点。
	CrashAfterSend func(rec Record) bool
	// Bus 是前台 SSE 提示的事件总线(nil = 诚实缺席,既有装配零改动,
	// events.go 文件头):站内记录事务成功提交后按可观察变化发一词
	// notify.changed。SSE 只是前台提示面,不代替后台系统 Push——渠道
	// 投递链路不经过它(architecture.md §11.3)。
	Bus *events.Bus
	// RecipientIsAdmin 是管理类告警收件人角色门的证据缝(naslo-rgaty,
	// §11.3「管理告警默认仅面向管理员」强读法):装配注入 = 按主体 UID
	// 求值「活跃且持有 admin 角色」;域不 import identity,角色词汇与
	// 观察链在装配闭合(与 servicealerts 的 activeAdminUIDs 同一事实源)。
	// nil = 角色证据不可得——管理类消息的规则命中一律 typed 拒绝
	// (fail-closed:不知道收件人角色绝不当管理员投递)。
	RecipientIsAdmin func(ctx context.Context, recipient string) (bool, error)
}

// Service 是通知域的进程内门面。
type Service struct {
	db             *sqlite.DB
	clock          func() time.Time
	notifiers      map[string]Notifier
	crashSend      func(rec Record) bool
	bus            *events.Bus
	recipientAdmin func(ctx context.Context, recipient string) (bool, error)
}

// New 装配 Service。cfg.DB 为 nil 是编程错误,直接 panic(没有"无库
// 的 Service"这种合法形状)。
func New(cfg Config) *Service {
	if cfg.DB == nil {
		panic("notify: Config.DB is required")
	}
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	notifiers := make(map[string]Notifier, len(cfg.Notifiers))
	for name, nb := range cfg.Notifiers {
		notifiers[name] = nb
	}
	return &Service{
		db:             cfg.DB,
		clock:          cfg.Clock,
		notifiers:      notifiers,
		crashSend:      cfg.CrashAfterSend,
		bus:            cfg.Bus,
		recipientAdmin: cfg.RecipientIsAdmin,
	}
}

// Channels 读回渠道注册表的注册名(升序副本;写后必观察的读法:问
// Service 自己注册了什么,不让调用方复述装配期的 map)。注册表构造后
// 只读,无需加锁。空注册表返回空切片(合法缺席:未配置任何渠道,
// §11.3 站内事实源不依赖渠道)。名字是唯一注册事实;当前装配的注册
// 名即传输类型词(smtp/webhook/push 封闭集),本方法不发明注册表里
// 不存在的"类型"字段,凭据永远不过此面。
func (s *Service) Channels() []string {
	out := make([]string, 0, len(s.notifiers))
	for name := range s.notifiers {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func joinReasons(reasons []string) string {
	out := ""
	for i, r := range reasons {
		if i > 0 {
			out += "; "
		}
		out += r
	}
	return out
}
