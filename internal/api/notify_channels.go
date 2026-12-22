package api

// notify_channels.go — 通知渠道注册表只读列举面(naslo-jaq;53j.6 登记
// 的缺口⑤:规则面不投影渠道注册表,notificationsView 只能从规则派生
// 渠道清单)。渠道 = 规则上的连接引用;注册表是发布链的真实事实——
// 规则引用了未注册渠道,投递时判 EXPIRED(worker 的配置错误裁决),
// 枚举面让这个差距在配置时可见。
//
// 投影纪律:渠道的注册事实是注册名(域 notify.Service.Channels 的读
// 回);本面不发明注册表里不存在的「类型」字段——当前装配的注册名即
// 传输类型词(smtp/webhook/push 封闭集,见 cmd/nasd notifyChannels),
// 呈现方按名字渲染。凭据(SMTP 口令/webhook URL/push 密钥)永远不过
// 此面:名字是唯一的过线事实。
//
// 空注册表回 [](合法缺席:未配置任何渠道,§11.3 站内事实源不依赖渠
// 道)。会话门复用既有模式;GET only;errs 信封;读写管道是本面私有
// 副本(build.go 同款)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// NotificationChannelsView 是渠道注册表的一次读回。Channels 升序,空
// 注册表为 [](nil 不上 wire)。
type NotificationChannelsView struct {
	Channels []string `json:"channels"`
}

// NotificationChannelRegistry 是渠道枚举面的消费者小接口(装配在
// notify.Service.Channels 之上适配;typed 拒绝逐字透传)。
type NotificationChannelRegistry interface {
	ListChannels(ctx context.Context) ([]string, error)
}

// NotificationChannelsDeps 是装配注入面。Registry 与 Sessions 必填。
type NotificationChannelsDeps struct {
	Registry NotificationChannelRegistry
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
}

// NotificationChannelsService serves GET /api/v1/notification-channels.
type NotificationChannelsService struct {
	registry NotificationChannelRegistry
	sessions SessionResolver
	now      func() time.Time
}

// NewNotificationChannelsService 接线渠道枚举面。
func NewNotificationChannelsService(deps NotificationChannelsDeps) (*NotificationChannelsService, error) {
	if deps.Registry == nil {
		return nil, errs.E(errs.CodeInternal, "api: notification channels requires a registry")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: notification channels requires a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &NotificationChannelsService{registry: deps.Registry, sessions: deps.Sessions, now: now}, nil
}

// Handler builds the routing. GET only; Go's method+path pattern answers
// wrong-method requests with 405.
func (s *NotificationChannelsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "notification channels")
	mux.Handle("GET /api/v1/notification-channels", g.session(s.serveChannels))
	return mux
}

func (s *NotificationChannelsService) serveChannels(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	names, err := s.registry.ListChannels(r.Context())
	if err != nil {
		writeError(w, "notification channels", err)
		return
	}
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, NotificationChannelsView{Channels: names})
}
