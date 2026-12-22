package contentcore

// login_alert_wiring.go — 异常登录告警的发布适配(naslo-hm4.2,internal/api/
// login_alert.go 的 LoginAlertSink 消费缝在本组合根闭合)。
//
// 发布形状(照 naslo-4md power_notify.go 先例,login_alert.go 交接契约逐字):
//   - 事实 = 「一次成功登录,其限流键滚动窗内携有失败」(api 登录链在成功
//     路径上观察的边沿,不是任何定时假触发);单纯的失败不在这里发布——
//     失败已有登录失败审计缝与限流退避两条通道,告警面再发是重复事实。
//   - notify.Message:Severity WARNING / Kind ALERT / SubjectRef=主体 UID /
//     IncidentKey "login-alert/<LoginName>/<PeerIP>"(同一故障的稳定合并
//     身份:同一登录名+对端的后续事实折进既有记录);标题稳定单行,正文
//     携带可回查证据(登录名、主体、对端 IP、窗口内失败次数、时刻)。
//   - 幂等键是「一次异常登录事实」的身份:每事实铸新键 ids.NewUID("lwa-")
//     (episode 形态——恒定键会让第二次异常登录被域幂等接回旧行,告警哑掉)。
//   - 瞬态失败上抛由调用方观察记日志;typed NOT_FOUND(无规则订阅)是装
//     配事实不是故障:接受并停止,留一行日志。错误绝不影响已成功的登录
//     (告警是登录的旁观者,不是参与方)。

import (
	"context"
	"fmt"
	"log"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/notify"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/sqlite"
)

// loginAlertKeyPrefix 是异常登录事实的幂等键前缀(ids.NewUID 域前缀词汇,
// 单 token+连字符):发布方身份在键里可回查。
const loginAlertKeyPrefix = "lwa-"

// loginAlertPublisher 把 api 登录链的异常登录事实发布为 notify 域消息。
// publish 是 notify.Service.Enqueue 的消费者侧投影(装配绑定;测试注入
// fake)。无状态:每个事实独立发布,episode 折叠与恢复作废语义归域
// (IncidentKey 相同的事实由域合并计数)。
type loginAlertPublisher struct {
	publish func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error)
}

func newLoginAlertPublisher(publish func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error)) *loginAlertPublisher {
	return &loginAlertPublisher{publish: publish}
}

// loginAlertFloorPublisher 把 notify.Service 的发布投影为「规则优先、零规
// 则时管理员底线兜底」的形态(naslo-s1ynj 件3):同一登录告警事实先走用户
// 类规则 fan-out;typed NOT_FOUND 改投活跃管理员的站内底线行——『失败后
// 成功登录』的口令穷举信号不因外部渠道/规则未配置而只留日志。
// floorRecipients 逐请求经身份域解析(servicealerts.go activeAdminUIDs),
// 读失败 typed 上抛 fail-closed,绝不静默按空管理员继续。
func loginAlertFloorPublisher(notifySvc *notify.Service, db *sqlite.DB) func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error) {
	return func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error) {
		admins, err := activeAdminUIDs(ctx, db)
		if err != nil {
			return notify.EnqueueResult{}, err
		}
		return notifySvc.EnqueueWithAdminFloor(ctx, key, msg, admins)
	}
}

// loginAlert 实现 api.LoginAlertSink。ctx 用 Background:事实是登录路径的
// 旁路发射,不经手请求作用域(login_alert.go 契约);发布是本地库写,快
// 速返回,不阻塞登录的应答路径之外太久。
func (p *loginAlertPublisher) loginAlert(fact api.LoginAlertFact) error {
	if fact.PrincipalUID == "" {
		// 事实缺主体不是可发布事实(反枚举:未知登录名的失败根本走不到
		// 登录成功的边沿;缺主体是装配破坏的不变量,不猜)。
		return errs.E(errs.CodeInternal, "nasd: login alert fact carries no principal uid")
	}
	msg := notify.Message{
		Title: "Security alert: successful login after repeated failures",
		Body: fmt.Sprintf("A login for %q succeeded after %d failed attempt(s) in the rate-limit window (principal %s %q, peer %s, at %s). Verify this was you; the failed attempts are also in the audit log.",
			fact.LoginName, fact.FailureCount, fact.PrincipalUID, fact.PrincipalName,
			fact.PeerIP, fact.At.UTC().Format(time.RFC3339)),
		Severity:    notify.SeverityWarning,
		Kind:        notify.KindAlert,
		SubjectRef:  fact.PrincipalUID,
		IncidentKey: fmt.Sprintf("login-alert/%s/%s", fact.LoginName, fact.PeerIP),
	}
	_, err := p.publish(context.Background(), ids.NewUID(loginAlertKeyPrefix), msg)
	if errs.Is(err, errs.CodeNotFound) {
		// 没人监听是装配事实(发布面显式回答,不静默丢弃):留痕并结案。
		log.Printf("nasd login alert: no notification rule subscribes the login-alert fact (incident %s); not retried",
			msg.IncidentKey)
		return nil
	}
	return err
}

// newLoginAlertSink 把发布器包成 api 登录面的 Sink(错误上抛仅用于观察
// 记录,登录结果不受影响——api/auth.go 调用方纪律)。
func newLoginAlertSink(publish func(ctx context.Context, key string, msg notify.Message) (notify.EnqueueResult, error)) api.LoginAlertSink {
	p := newLoginAlertPublisher(publish)
	return api.LoginAlertSinkFunc(func(_ context.Context, fact api.LoginAlertFact) error {
		return p.loginAlert(fact)
	})
}
