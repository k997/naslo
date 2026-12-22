package webhook

// HTTP POST 渠道的发送面:构造期校验端点,Send 一次一请求。凭据不进
// URL、重定向拒绝、失败原因如实上抛(裁决与细节见 doc.go)。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 渠道局部常数。
const (
	// DefaultTimeout 是单次投递的 HTTP 时限(有界等待:慢接收端不能
	// 吊死 worker 的 SENDING 租约预算)。
	DefaultTimeout = 10 * time.Second
	// maxPayloadLen 是请求体的渠道局部上限(域正文 ≤4096,JSON 外壳
	// 加上字段开销仍远小于此;挡注定发不出去的载荷)。
	maxPayloadLen = 64 << 10
	// maxKeyLen 是幂等键上限(与域 ValidateMessage 对齐)。
	maxKeyLen = 256
	// maxErrBodySnippet 是非 2xx 时进入错误文本的响应体前缀长度:原因
	// 要如实(接收端说什么),但响应体是远端内容,不整段搬运。
	maxErrBodySnippet = 200
)

// Config 是装配层注入的渠道配置。
type Config struct {
	// Endpoint 是接收方 URL(scheme 必须是 http 或 https,host 必填;
	// userinfo 形状构造期 typed 拒绝——凭据不进 URL)。
	Endpoint string
	// Timeout 是单次投递时限;0 = DefaultTimeout,负值构造期拒绝。
	Timeout time.Duration
	// Client 可选注入(测试替身/装配特例);nil = 包构建的缺省客户端,
	// 带出站反 SSRF 目的校验(Send 期拨号前全量 A/AAAA 核验 + 拨号期
	// Dialer.Control 复核,禁环境代理;见 destination.go)。注入即完全
	// 接管传输:目的校验不再作用——该 seam 只经 Go 代码可达(配置文件
	// 无法表达 *http.Client),生产装配必须传 nil。注入客户端的
	// CheckRedirect 仍会被本包覆盖为拒绝重定向(钉死的端点不悄悄改道)。
	Client *http.Client
}

// Poster 是配置好的 webhook 渠道。值语义,可并发复用。
type Poster struct {
	endpoint *url.URL
	client   *http.Client
	// trustedClient 标记注入替身传输(Config.Client != nil):目的校验
	// 随缺省传输面走,替身路径不做出站目的校验(seam 契约,见
	// Config.Client)。
	trustedClient bool
}

// Payload 是一条待投递的通知(本包自己的载荷形状;组装层把
// notify.Notification 投影到它)。只携带非敏感提示内容本身——发布方
// 经订阅规则选择放进站内记录的字段,没有会话、凭据或宿主数据
// (§11.3「通知只携带非敏感提示」)。
type Payload struct {
	IdempotencyKey string `json:"idempotencyKey"`
	Kind           string `json:"kind"`
	IncidentKey    string `json:"incidentKey,omitempty"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	Severity       string `json:"severity"`
	SubjectRef     string `json:"subjectRef,omitempty"`
	Recipient      string `json:"recipient"`
	Occurrences    int    `json:"occurrences"`
}

// New 校验端点并构造 Poster。形状违规是装配错误 → typed
// SCHEMA_INVALID,启动期暴露,不留给第一次发送。
func New(cfg Config) (*Poster, error) {
	if cfg.Timeout < 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "webhook: timeout must not be negative")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webhook: endpoint %q is not a valid URL: %v", cfg.Endpoint, err))
	}
	switch u.Scheme {
	case "http", "https":
	default:
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webhook: endpoint scheme %q is not http/https", u.Scheme))
	}
	if u.Host == "" {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webhook: endpoint %q has no host", cfg.Endpoint))
	}
	if u.User != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"webhook: endpoint must not carry userinfo; credentials do not belong in URLs")
	}
	client := cfg.Client
	trustedClient := client != nil
	if client == nil {
		client = newValidatingClient(cfg.Timeout)
	}
	// 重定向拒绝是渠道属性不是调用方口味:注入客户端也一律覆盖。
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Poster{endpoint: u, client: client, trustedClient: trustedClient}, nil
}

// Send 投递一条通知:恰好一次 HTTP 请求。缺省客户端先做出站目的校验
// (拨号前解析端点主机全部 A/AAAA 逐个核验,高危段 typed 拒绝;见
// destination.go),再走恰好一次的 HTTP 请求。2xx = 渠道接受;其余一切
// (非 2xx、超时、传输失败)以携带原因的 error 返回——超时不是"对端
// 没收到"(结果不明语义归 notify worker 的租约与 at-least-once 重发)。
func (p *Poster) Send(ctx context.Context, pl Payload) error {
	if err := validatePayload(pl); err != nil {
		return err
	}
	if !p.trustedClient {
		if err := checkDestination(ctx, p.endpoint); err != nil {
			return err
		}
	}
	body, err := jsonx.CanonicalJSON(pl)
	if err != nil {
		return fmt.Errorf("webhook: encode payload: %w", err)
	}
	if len(body) > maxPayloadLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webhook: payload is %d bytes, max %d", len(body), maxPayloadLen))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint.String(), strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("webhook: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Naslo-Idempotency-Key", pl.IdempotencyKey)
	resp, err := p.client.Do(req)
	if err != nil {
		// 拨号期 Control 复核拒绝(DNS rebinding 换出内网地址)以 typed
		// 形态原样上抛;其余传输失败如实上抛:错误文本携带端点 host 与
		// 底层原因。
		var refused *DestinationRefused
		if errors.As(err, &refused) {
			return refused
		}
		return fmt.Errorf("webhook: POST %s: %w", p.endpoint.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		// 重定向一律拒绝:钉死的端点不悄悄改道(改道即另一个接收方,
		// fail-open)。ErrUseLastResponse 让客户端停在原地,3xx 以失败上抛。
		return fmt.Errorf("webhook: POST %s: endpoint redirected (%s); redirects are refused",
			p.endpoint.Host, resp.Status)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("webhook: POST %s: endpoint returned %s with %s",
			p.endpoint.Host, resp.Status, snippet(resp.Body))
	}
	_, _ = io.Copy(io.Discard, resp.Body) // 排干以便连接复用;内容不关心
	return nil
}

// validatePayload 钉请求前的形状门:幂等键必填单行(头注入拒绝),
// 标题必填——渠道不重复域的全部校验,只挡注定走不出去或能走私头的。
func validatePayload(pl Payload) error {
	if pl.IdempotencyKey == "" || len(pl.IdempotencyKey) > maxKeyLen ||
		strings.ContainsAny(pl.IdempotencyKey, "\r\n") {
		return errs.E(errs.CodeSchemaInvalid,
			"webhook: idempotency key must be 1..256 bytes, single-line")
	}
	if pl.Title == "" {
		return errs.E(errs.CodeSchemaInvalid, "webhook: title is required")
	}
	return nil
}

// snippet 读响应体前缀进错误文本(最多 maxErrBodySnippet 字节):接收端
// 的失败说明是"渠道不可用时显示原因"的证据,但远端内容不整段搬运。
func snippet(r io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(r, maxErrBodySnippet+1))
	s := strings.TrimSpace(string(raw))
	if len(s) > maxErrBodySnippet {
		s = s[:maxErrBodySnippet]
	}
	if s == "" {
		return "empty body"
	}
	// 单行化:响应体进 last_error(站内单行错误列),换行折叠成空格。
	return strings.Join(strings.Fields(s), " ")
}
