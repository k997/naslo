package managercore

// coreclient_integrations.go — Manager→Core 的官方集成登记动词(naslo-
// 27se,GAP-01):安装编排的最后一跳。Manager 的专用 admin 路由完成
// Install*(域动词,apps 行进 Manager 库)与 Start*(域动词,容器起来)
// 之后,经本通道把「登记实例行」交给 Core(实例行归 Core 库——全部读者
// 在 Core,InitializeInstance 的 Service 在 contentd 装配,两库不互写,
// architecture.md:22)。对端是 Core 服务令牌门内的
// /api/v1/service/integrations/{kind}/initialize(contentcore/
// serviceintegrations.go)。
//
// 为什么必须经通道:Manager 安装的官方应用其 compose env 在 Manager
// 数据目录(生产 /var/lib/naslo-manager),Core 的 BaseURL 解析器读
// Core DataDir/apps-compose 看不见——发布端口只能由 Manager 经请求体
// 带过去,实例行登记该基址(v079 base_url 列)。
//
// 信封契约(与 coreclient_sharing.go 同钉法):应答体 = Core 的
// writeLedgerJSON 形状({"instance":{…}},字段与 api.OfficialInstanceView
// 逐字段镜像);错误体 = {"error":{"code","message"}} 信封,非 2xx 时
// 解码已知 typed code 逐字透传(已登记 = ALREADY_EXISTS:install 与
// register 之间崩溃的重试由 Manager 侧 resume-by-name 兜住),解码不了
// 的按 INTERNAL 结算并携带状态码与原文——通道层不猜语义(fail-closed,
// 纪律 5)。传输失联 = typed SERVER_BUSY(与 coreclient_sharing.go 的读
// 腿同词同因:证据通道失效不是「登记失败」的确定事实)。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"naslo/internal/errs"
)

// Core 侧登记端点的挂载路径(serviceintegrations.go 同词钉住;漂移即
// 404,由调用方的 typed 上抛暴露)。
const (
	coreIntegrationJellyfinInitializePath = "/api/v1/service/integrations/jellyfin/initialize"
	coreIntegrationImmichInitializePath   = "/api/v1/service/integrations/immich/initialize"
	coreIntegrationJellyfinDeregisterPath = "/api/v1/service/integrations/jellyfin/deregister"
	coreIntegrationImmichDeregisterPath   = "/api/v1/service/integrations/immich/deregister"
)

// coreIntegrationResponseBodyMax 是登记应答的读取上界(Get/PostAlert
// 同款:实例投影是小 JSON,1 MiB 足够)。
const coreIntegrationResponseBodyMax = 1 << 20

// CoreIntegrationInstance 是登记应答的通道镜像(字段与 Core 侧
// serviceIntegrationInstanceView 一一对应;BaseURL 是实例行登记的
// 可达基址——Manager 数据目录里的发布端口经本通道落库的事实)。
type CoreIntegrationInstance struct {
	AppInstanceUID    string `json:"appInstanceUid"`
	BaseURL           string `json:"baseUrl"`
	BackendVersion    string `json:"backendVersion"`
	SupportedContract string `json:"supportedContract"`
}

// RegisterJellyfinInstance 登记一个 Jellyfin 集成实例(POST
// /api/v1/service/integrations/jellyfin/initialize)。Core 的 typed 拒绝
// (ALREADY_EXISTS/SCHEMA_INVALID/SERVER_BUSY)逐字透传。
func (c *CoreClient) RegisterJellyfinInstance(ctx context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error) {
	return c.registerIntegrationInstance(ctx, coreIntegrationJellyfinInitializePath,
		"register jellyfin instance", appInstanceUID, baseURL)
}

// RegisterImmichInstance 登记一个 Immich 集成实例(POST
// /api/v1/service/integrations/immich/initialize)。同 RegisterJellyfin-
// Instance 的信封与三态纪律。
func (c *CoreClient) RegisterImmichInstance(ctx context.Context, appInstanceUID, baseURL string) (CoreIntegrationInstance, error) {
	return c.registerIntegrationInstance(ctx, coreIntegrationImmichInitializePath,
		"register immich instance", appInstanceUID, baseURL)
}

// DeregisterJellyfinInstance 注销一个 Jellyfin 集成实例(POST
// /api/v1/service/integrations/jellyfin/deregister,naslo-z7qd):官方应用
// 卸载编排的第一跳——先停止对外声明,再卸载 apps 行。Core 的 typed 拒绝
// (行缺席 = NOT_FOUND;Manager 侧按目标态已达成收敛)逐字透传;传输失联 =
// typed SERVER_BUSY(证据通道失效,不是"已注销"的确定事实)。
func (c *CoreClient) DeregisterJellyfinInstance(ctx context.Context, appInstanceUID string) error {
	return c.deregisterIntegrationInstance(ctx, coreIntegrationJellyfinDeregisterPath,
		"deregister jellyfin instance", appInstanceUID)
}

// DeregisterImmichInstance 注销一个 Immich 集成实例(POST
// /api/v1/service/integrations/immich/deregister)。同 DeregisterJellyfin-
// Instance 的信封与三态纪律。
func (c *CoreClient) DeregisterImmichInstance(ctx context.Context, appInstanceUID string) error {
	return c.deregisterIntegrationInstance(ctx, coreIntegrationImmichDeregisterPath,
		"deregister immich instance", appInstanceUID)
}

// deregisterIntegrationInstance 是两个集成共用的注销 POST(与登记 POST
// 同族:服务令牌头 + 严格 JSON 载荷;应答信封只回声 appInstanceUid,通道
// 层按 200 结算——注销的效果以 Core 侧的行缺席为准,写后必观察由 Core
// 自己的读回钉住)。
func (c *CoreClient) deregisterIntegrationInstance(ctx context.Context, path, what, appInstanceUID string) error {
	payload, err := json.Marshal(map[string]string{"appInstanceUid": appInstanceUID})
	if err != nil {
		return err
	}
	u := c.baseURL.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set(serviceTokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core integration channel: %s: the core is unreachable (%v)", what, err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, coreIntegrationResponseBodyMax))
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core integration channel: %s: the core reply is unreadable (%v)", what, err))
	}
	if resp.StatusCode != http.StatusOK {
		return coreIntegrationChannelError(what, resp.StatusCode, body)
	}
	return nil
}

// registerIntegrationInstance 是两个集成共用的登记 POST(通道形状同
// PostAlert:状态码与应答体原样返回为数据, typed 裁决在折叠处)。
func (c *CoreClient) registerIntegrationInstance(ctx context.Context, path, what, appInstanceUID, baseURL string) (CoreIntegrationInstance, error) {
	payload, err := json.Marshal(map[string]string{
		"appInstanceUid": appInstanceUID,
		"baseUrl":        baseURL,
	})
	if err != nil {
		return CoreIntegrationInstance{}, err
	}
	u := c.baseURL.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return CoreIntegrationInstance{}, err
	}
	req.Header.Set(serviceTokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return CoreIntegrationInstance{}, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core integration channel: %s: the core is unreachable (%v)", what, err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, coreIntegrationResponseBodyMax))
	if err != nil {
		return CoreIntegrationInstance{}, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core integration channel: %s: the core reply is unreadable (%v)", what, err))
	}
	if resp.StatusCode != http.StatusOK {
		return CoreIntegrationInstance{}, coreIntegrationChannelError(what, resp.StatusCode, body)
	}
	var doc struct {
		Instance CoreIntegrationInstance `json:"instance"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return CoreIntegrationInstance{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core integration channel: %s: reply is not the pinned envelope (status %d): %v",
				what, resp.StatusCode, err))
	}
	return doc.Instance, nil
}

// coreIntegrationChannelError 把 Core 的非 200 应答折算成 typed 错误
// (coreChannelError 同裁决):信封里的 code 是 Core 侧已裁决的 typed 词汇
// (ALREADY_EXISTS 等),逐字透传;信封缺席/解码失败按 INTERNAL 结算并携
// 带状态码与原文——不猜、不吞。
func coreIntegrationChannelError(what string, status int, body []byte) error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && strings.TrimSpace(env.Error.Code) != "" {
		return errs.E(errs.Code(env.Error.Code),
			fmt.Sprintf("nas-manager: core integration channel: %s answered %d: %s", what, status, env.Error.Message))
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("nas-manager: core integration channel: %s answered %d with an unpinned body: %s",
			what, status, strings.TrimSpace(string(body))))
}
