package api

// login_alert.go — 异常登录告警的事实缝(naslo-hm4.2,architecture.md
// §12「…会话查看/撤销和告警」;02-requirements-summary.md §19 登录安全
// 「告警」行)。本文件只有消费者小接口与事实 DTO——发布半边(notify
// Enqueue 形状)是装配层的事,api 不 import domain(archtest (e))。
//
// 事实裁决(工程纪律 10:不发明节律,只发布真实边沿):本仓可诚实判
// 定的"异常登录"是「一次成功登录,其 (loginName, peerIP) 限流键在滚动
// 窗内携有失败」——失败后成功是口令/验证码被穷举到的那一类事件的真实
// 边沿,由 api 登录链在成功路径上观察(limiter 失败账清账前读数,见
// auth.go 顺序裁决 (6))。单纯的失败不在这里发布:失败事实已有两条
// 既有通道(登录失败审计缝 + 限流退避),告警面再发一份是重复事实。
// 每次无失败的正常登录不发布——告警噪音本身就是安全信号失效。
//
// notify 接线形状(cmd 装配适配器的交接契约,照 naslo-4md
// power_notify.go 先例,cmd 禁碰故只在此钉形状):
//
//   - 实现把 LoginAlertFact 翻译成 notify.Message{Severity: WARNING,
//     Kind: ALERT, SubjectRef: <PrincipalUID>, IncidentKey: "login-alert/<LoginName>/<PeerIP>"},
//     标题稳定单行,正文携带可回查证据(登录名、主体、对端 IP、窗口
//     内失败次数、时刻);
//   - 幂等键是「一次异常登录事实」的身份:每个事实铸造一枚新键
//     (ids.NewUID("lwa-"),episode 幂等键形态——恒定键会让第二次异常
//     登录被域幂等接回第一episode的旧行,重演告警哑掉);
//   - 瞬态失败按同一键重试同一条消息(at-least-once,同键重放被域
//     接回原行);typed NOT_FOUND(无规则订阅)不是终态(naslo-s1ynj
//     件3):发布器改走管理面兜底形态 notify.Service.EnqueueWithAdminFloor
//     ——同一事实以管理面事实提交,零规则时对装配层解析的活跃管理员
//     落站内行(SENT 直落)。『失败后成功登录』是口令被穷举到的真实
//     边沿,零通知规则部署下不允许只留一行日志。兜底自身返回 NOT_FOUND
//     (无规则订阅且无管理员在册)才是装配终态:接受并停止重试,留一行
//     日志;
//   - 渠道:站内 uty 渠道由 notify 规则面(Selector Severity/Kind/
//     SubjectPrefix)路由,发布方不挑渠道。
//
// 失败语义:Sink 的错误只被观察与记日志,绝不影响已成功的登录——
// 告警是登录的旁观者,不是它的参与方(loginFailureAudit/OnWarn 同一
// 纪律:正确性不挂在可选钩子上)。

import (
	"context"
	"time"
)

// LoginAlertFact 是一次异常登录事实(成功登录且其限流键窗口内有失败)。
// 字段全是可回查证据,不含凭据材料;LoginName 是被尝试的登录名(与
// 登录失败审计同一口径:攻击者乱试的名字也是事实,原样上交)。
type LoginAlertFact struct {
	LoginName     string
	PrincipalUID  string
	PrincipalName string
	PeerIP        string
	// FailureCount 是该限流键在滚动窗内的失败次数(清账前的读数)。
	FailureCount int
	// At 是登录成功时刻。
	At time.Time
}

// LoginAlertSink 是异常登录告警的消费者缝。实现由组合根装配(生产
// 装配必须安装;nil = 静默跳过,与登录失败审计缝同一姿态)。契约:
//   - 快速返回(实现内部自行决定异步/重试;不得阻塞登录响应);
//   - 错误上抛仅用于观察记录(auth.go 调用方记日志),登录结果不受
//     影响;typed NOT_FOUND 经管理面兜底(EnqueueWithAdminFloor + 装配
//     解析的活跃管理员)后仍无收件对象的,才是可观察的终态;
//   - ctx 用 Background:事实是登录路径的旁路发射,不经手请求作用域。
type LoginAlertSink interface {
	LoginAlert(fact LoginAlertFact) error
}

// LoginAlertSinkFunc 让函数形状的发布器(装配层闭包)满足接口。
type LoginAlertSinkFunc func(ctx context.Context, fact LoginAlertFact) error

// LoginAlert 实现接口。
func (f LoginAlertSinkFunc) LoginAlert(fact LoginAlertFact) error {
	return f(context.Background(), fact)
}

// LoginFailureCounter 是限流键窗口失败计数的只读视图(域
// LoginLimiter.FailuresInWindow 收窄)。它是可选能力:LoginService 在
// 构造期对注入的 Limiter 做接口升级断言(NewSessionStore 的
// authority.(*Store) 先例)——计数器缺席时告警面静默关闭(没有失败
// 计数,"异常"无从判定,宁缺不噪),装配验收钉在 cmd/nasd。
type LoginFailureCounter interface {
	LoginFailuresInWindow(loginName, peerIP string, now time.Time) int
}
