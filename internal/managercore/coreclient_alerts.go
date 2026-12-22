package managercore

// coreclient_alerts.go — Manager→Core 告警事实投递动词(naslo-m4m6
// Phase 2):coreclient.go 钉死的通道契约之上的 POST 扩展,对端是 Core
// 的管理面事实摄入端点(contentcore/servicealerts.go,服务令牌门内)。
// 与 Get 同形:状态码与应答体原样返回为数据(typed 错误信封不改写、不
// 猜),2xx/4xx/5xx 的三态裁决权在调用方(alertoutbox.go)——投递成功
// 删行、永久拒绝删行留痕、暂态保留重投的裁决不在传输层。

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// coreAlertsPath 是 Core 的告警事实摄入端点(contentcore/servicealerts.go
// 的挂载路径同词钉住;漂移即 404,由 outbox 的 4xx 分支留痕暴露)。
const coreAlertsPath = "/api/v1/service/alerts"

// coreAlertResponseBodyMax 是投递应答的读取上界(Get 同款:摄入回执是
// 小 JSON,1 MiB 足够,残缺应答不放大为内存事件)。
const coreAlertResponseBodyMax = 1 << 20

// PostAlert 把一条告警事实载荷 POST 到 Core 的 /api/v1/service/alerts,
// 携带服务令牌头。返回状态码与应答体(2xx 的回执与 4xx/5xx 的 typed 错
// 误信封都是数据;本层不分类)。payload 经 encoding/json 序列化(json.
// RawMessage 原样透传——outbox 行的持久载荷就是投递载荷,不重编码)。
func (c *CoreClient) PostAlert(ctx context.Context, payload any) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	u := c.baseURL.JoinPath(coreAlertsPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(serviceTokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, coreAlertResponseBodyMax))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, respBody, nil
}
