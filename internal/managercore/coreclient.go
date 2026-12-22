package managercore

// coreclient.go — Manager→Core 的服务认证 HTTP 客户端(naslo-cztn
// Phase 2,§1.1 的窄协调通道):Manager 侧模块需要 Core 库的事实时(如
// sharing 协议面要读 folder 事实),经它访问 Core 的服务令牌门内 API 面
// (/api/v1/service/* 协调子树,8rsl 起落地;qm26 订正:协调读面全部归服
// 务门,不在会话面),认证 = X-Naslo-Service-Token(Core 侧核验后按
// Core 自己的授权语义处理)。本文件只承载契约的实现;契约钉测在
// coreclient_test.go(httptest 对端竖切):Get 注入 serviceTokenHeader
// (值=共享令牌)、非 2xx 状态码与 body 原样透传、ctx 取消透传、
// coreClientTimeout 预算白盒钉值、NewCoreClient 构造校验。Core 侧对端
// (serviceTokenGate)另见 identity_test.go。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// coreClientTimeout 是协调通道的单请求预算(Core 与 Manager 同宿主
// loopback;秒级预算只挡挂死)。
const coreClientTimeout = 10 * time.Second

// CoreClient 是服务认证的 Core API 客户端(零状态,并发安全)。
type CoreClient struct {
	baseURL url.URL
	token   string
	client  *http.Client
}

// NewCoreClient 构造协调通道。baseURL 是 Core 的 loopback 基址,token
// 是部署共享的服务令牌(与 serviceTokenGate 同值)。
func NewCoreClient(baseURL, token string) (*CoreClient, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("nas-manager: core base URL must be an absolute http(s) URL, got %q", baseURL)
	}
	if token == "" {
		return nil, fmt.Errorf("nas-manager: core client requires the shared service token")
	}
	return &CoreClient{
		baseURL: *base,
		token:   token,
		client: &http.Client{
			Timeout: coreClientTimeout,
			// 重定向逐跳重验(naslo-k57e6):net/http 跨源重定向只剥
			// Authorization/Cookie 等标准敏感头,自定义 X-Naslo-Service-
			// Token 恒随转发——对端(或能向 loopback 注入 3xx 应答的主体)
			// 可把持令牌的协调请求导向任意外部端点。domain/apps 的 catalog
			// 客户端同款裁决在此落地(「重定向不得绕过准入」):目标 origin
			// 必须等于钉死的 Core 基址;跨源 3xx 停在应答本身(调用方按
			// 非 2xx 信封纪律处理,令牌不出信任域)。
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Host != base.Host || req.URL.Scheme != base.Scheme {
					return http.ErrUseLastResponse
				}
				if len(via) >= 10 {
					return fmt.Errorf("nas-manager: core client stopped after 10 redirects")
				}
				return nil
			},
		},
	}, nil
}

// maxCoreReplyBytes 是 Core 协调信封的单应答体积上限(进程间通道的
// 资源预算;正常信封远小于此)。
const maxCoreReplyBytes = 1 << 20

// Get 对 Core 的绝对路径(如 /api/v1/service/sharing/roots,可带 ?query)
// 发 GET,携带服务令牌头。返回状态码与应答体(调用方按 Core 的既有信封
// 词汇处理;本层不猜)。非 2xx 时 body 也原样返回——typed 错误信封的裁
// 决权在调用方。
func (c *CoreClient) Get(ctx context.Context, path string) (int, []byte, error) {
	// 查询纪律:JoinPath 把整串当路径段转义("?" 会变成 %3F),查询部分
	// 必须拆出来走 RawQuery——路径与查询两个轴不互相污染。
	pathPart, rawQuery, hasQuery := strings.Cut(path, "?")
	u := c.baseURL.JoinPath(pathPart)
	if hasQuery {
		u.RawQuery = rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(serviceTokenHeader, c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	// 读 cap+1 字节区分「恰好在上限内」与「超限被截断」:静默截断的
	// 应答体在调用方折成 INTERNAL "reply is not the pinned envelope",
	// 把体积问题误诊成契约漂移(naslo-907pf)。超限是 typed 事实,原样
	// 上抛给调用方处置。
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCoreReplyBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(body) > maxCoreReplyBytes {
		return resp.StatusCode, nil, fmt.Errorf("nas-manager: core reply exceeds the %d byte channel bound; the envelope was not inspected", maxCoreReplyBytes)
	}
	return resp.StatusCode, body, nil
}
