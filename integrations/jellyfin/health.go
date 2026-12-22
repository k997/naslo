package jellyfin

// health.go — 数据面直连健康探针(§7 QNA G:NAS Core 不做无意义数据代理,
// 应用专有 API 直接对话;本探针零凭据——Jellyfin /health 无需认证,凭据
// 隔离天然成立,§7"NAS 登录凭据不能直接转交应用")。
//
// 契约实机钉死(lessons 原则 9,本机真容器观测,见包注释):HTTP 200 且
// 体词恰为 "Healthy" 才是健康;启动期同一端点回 200 + "Degraded" 或
// "Jellyfin Server is loading. Please try again shortly." ——同码不同义,
// 只看状态码会把启动期折算成健康。非 200 / 传输失败 = 不可达,同 typed
// 码(DEPENDENCY_BLOCKED)但消息逐字带观测事实,不折叠。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"naslo/internal/errs"
)

// MaxHealthBodyBytes caps the probe's body read (bounded data plane: the
// contract body is a word; anything bigger is not the declared endpoint).
const MaxHealthBodyBytes = 4 << 10

// CheckHealth 对一个已安装实例做一次数据面直连健康探测。baseURL 是实例
// 的访问入口(scheme://host:port,由调用方/传输面用连接信息组装,本包
// 不猜主机名)。client 可注入测试;nil 用 5s 超时缺省(探针是短促问询,
// 不等长超时)。
//
// 返回 nil = 健康(200 + "Healthy");其余一律 typed
// DEPENDENCY_BLOCKED,消息携带观测到的状态码/体词(启动期未就绪与不可达
// 同为"此刻不健康"的诚实呈现,重试与否由调用方决定,本函数不重试)。
func CheckHealth(ctx context.Context, client *http.Client, baseURL string) error {
	u, err := url.Parse(baseURL)
	switch {
	case err != nil:
		return errs.E(errs.CodeSchemaInvalid, "jellyfin base url is not parseable")
	case u.Scheme != "http" && u.Scheme != "https":
		return errs.E(errs.CodeSchemaInvalid, "jellyfin base url must be http or https")
	case u.Host == "":
		return errs.E(errs.CodeSchemaInvalid, "jellyfin base url must name a host")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(baseURL, "/")+HealthPath, nil)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "jellyfin health request is not buildable")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("jellyfin data plane is unreachable: %v", err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxHealthBodyBytes+1))
	if err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("jellyfin health body is unreadable: %v", err))
	}
	observed := strings.TrimSpace(string(body))
	if len(observed) > MaxHealthBodyBytes {
		observed = observed[:MaxHealthBodyBytes] // 超界截断仅为消息呈现,判定已失败
	}
	if resp.StatusCode != http.StatusOK || observed != HealthOK {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("jellyfin is not healthy yet: HTTP %d, body %q (want %d + %q)",
				resp.StatusCode, observed, http.StatusOK, HealthOK))
	}
	return nil
}
