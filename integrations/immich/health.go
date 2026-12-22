package immich

// health.go — 数据面直连健康探针(§7 QNA G:应用专有 API 直接对话;
// 本探针零凭据——/api/server/ping 在固定版本 OpenAPI(v3.2.4)不设
// security,凭据隔离天然成立,§7"NAS 登录凭据不能直接转交应用")。
//
// 契约钉法(固定版本 OpenAPI ServerPingResponse = {res: "pong"} + 本机
// 真栈观测,apps 的 immich_vertical_test 在案):HTTP 200 且体 JSON 的
// res 恰为 "pong" 才是健康。非 200 / 传输失败 / 体不是该形状 = 不可用,
// 同 typed 码(DEPENDENCY_BLOCKED)但消息逐字带观测事实,不折叠——
// Immich 无 Jellyfin 式"同码不同义"启动期体词,但未就绪的 server 会
// 拒连/超时,同为"此刻不健康"的诚实呈现,重试与否由调用方决定,本
// 函数不重试。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"naslo/internal/errs"
)

// MaxProbeBodyBytes caps a probe's body read (bounded data plane: the
// declared bodies are small JSON objects; anything bigger is not the
// declared endpoint).
const MaxProbeBodyBytes = 4 << 10

// pingResponse 是 ServerPingResponse 的最小 DTO(固定版本 OpenAPI 逐字:
// res 必填)。
type pingResponse struct {
	Res string `json:"res"`
}

// CheckHealth 对一个已安装实例做一次数据面直连健康探测。baseURL 是
// server 的访问入口(scheme://host:port,由调用方/传输面用连接信息组装,
// 本包不猜主机名)。client 可注入测试;nil 用 5s 超时缺省(探针是短促
// 问询,不等长超时)。
//
// 返回 nil = 健康(200 + res "pong");其余一律 typed
// DEPENDENCY_BLOCKED,消息携带观测到的状态码(体词只进服务端日志,
// naslo-9n2z0)。
func CheckHealth(ctx context.Context, client *http.Client, baseURL string) error {
	resp, body, err := probeGet(ctx, client, baseURL, PingPath)
	if err != nil {
		return err
	}
	var ping pingResponse
	if err := json.Unmarshal(body, &ping); err != nil {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律);分诊回退措辞族保留。
		log.Printf("immich: ping body outside the pinned shape: HTTP %d, body %q",
			resp.StatusCode, clipBody(body))
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich ping body is not the pinned shape: HTTP %d", resp.StatusCode))
	}
	if resp.StatusCode != http.StatusOK || ping.Res != PingOK {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich is not healthy yet: HTTP %d, res %q (want %d + %q)",
				resp.StatusCode, ping.Res, http.StatusOK, PingOK))
	}
	return nil
}

// probeGet 是探针/契约面的公共问询:URL 形状准入(http/https + 主机名),
// 有界体读,观测事实进错误消息(原则 1:读到的才是一句)。
func probeGet(ctx context.Context, client *http.Client, baseURL, path string) (*http.Response, []byte, error) {
	target, err := probeBase(baseURL, path)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		client = defaultHTTPClient(5 * time.Second)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, errs.E(errs.CodeSchemaInvalid, "immich probe request is not buildable")
	}
	resp, err := client.Do(req)
	if err != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 control.go 信封纪律)。
		log.Printf("immich: data plane is unreachable: %v", err)
		return nil, nil, errs.E(errs.CodeDependencyBlocked, "immich data plane is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if err != nil {
		log.Printf("immich: probe body is unreadable: %v", err)
		return nil, nil, errs.E(errs.CodeDependencyBlocked, "immich probe body is unreadable")
	}
	if len(body) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s body exceeds the %d-byte budget", path, MaxProbeBodyBytes)
		return resp, body, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich probe body exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	return resp, body, nil
}

// probeBase 是全部出站调用的 URL 形状准入(探针/契约/控制面同一文法):
// base 可解析、http/https、有主机名;返回拼接了全局 /api 路径的目标。
func probeBase(baseURL, path string) (string, error) {
	u, err := url.Parse(baseURL)
	switch {
	case err != nil:
		return "", errs.E(errs.CodeSchemaInvalid, "immich base url is not parseable")
	case u.Scheme != "http" && u.Scheme != "https":
		return "", errs.E(errs.CodeSchemaInvalid, "immich base url must be http or https")
	case u.Host == "":
		return "", errs.E(errs.CodeSchemaInvalid, "immich base url must name a host")
	}
	return strings.TrimRight(baseURL, "/") + path, nil
}

// clipBody 截断观测体仅为服务端日志呈现(naslo-9n2z0:体词不进客户端
// 信封),判定已在调用处失败。
func clipBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 256 {
		s = s[:256]
	}
	return s
}
