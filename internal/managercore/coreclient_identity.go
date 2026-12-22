package managercore

// coreclient_identity.go — host-users 协调通道的 Manager 侧客户端
// (naslo-milm 读腿;naslo-xhaq 起 import 写腿同通道):coreclient.go 钉死
// 的通道契约之上,宿主观察/导入建议两读腿与 import 写腿的客户端形状。
// 对端是 Core 侧 /api/v1/service/identity 子树(contentcore/serviceidentity.go
// + serviceface.go 的服务令牌门);身份事实(principals 交叉、导入落库)由
// 对端经 Core 域函数读写 Core 库,Manager 只取投影、转发步升证据,不持第
// 二份身份事实。
//
// import 写腿的通道形状(naslo-xhaq,取代 milm 的缺席裁决):步升证据 =
// 浏览器请求体单向携带的一次性票 token,本客户端经协调请求体转发
// (actorUid 来自门核验的身份头,不是用户请求);验票、落地、一次性结算
// 全在对端,typed 应答逐字透传。会话凭据/cookie 不进通道;票形值不进日
// 志与错误消息。
//
// 三态纪律与 coreclient_storage.go 同款:读动词失败 = 证据通道不可用 →
// typed SERVER_BUSY(RETRY_READ);写动词已派发而通道失联 → UNCERTAIN
// (票可能已消费——观察后决定,不盲重试);对端 typed 错误信封逐字重建
// 透传,裁决权单点在对端域函数。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// Core identity 协调端点(serviceface.go 门内;路径同词钉住,任一侧漂移
// 即红)。
const (
	coreIdentityHostUsersPath   = "/api/v1/service/identity/host-users"
	coreIdentitySuggestionsPath = "/api/v1/service/identity/host-users/import-suggestions"
	coreIdentityImportPath      = "/api/v1/service/identity/host-users/import"
	// coreIdentityPrincipalBindingPath 是单主体 Unix 绑定的窄查询读腿
	// (naslo-u9m6c;对端 contentcore/serviceidentity.go):SMB 账号出射
	// 面的目标资格核验事实源——出射请求自带的 unixName/uid/gid 是调用方
	// 转述,Manager 凭本读腿对台账独立核验,不在本进程复制身份台账。
	coreIdentityPrincipalBindingPath = "/api/v1/service/identity/principal-unix-binding"
)

// identityResponseBodyMax 是协调应答的读取预算(投影文档与 typed 信封都
// 是小文档;coreclient_storage.go 的同档预算)。
const identityResponseBodyMax = 1 << 20

// identityUsersClient 是 host-users 协调腿的客户端(零状态,并发安全;
// 共享既有 CoreClient 的连接池与令牌)。
type identityUsersClient struct {
	core *CoreClient
}

// importWithReauth 把 import 写腿经协调通道转发(naslo-xhaq):请求体携带
// actorUid(门核验的身份头事实)、动词字段与票 token;对端验票+落地+结
// 算。已派发而通道失联 = UNCERTAIN(票可能已消费——对端观察后决定,绝
// 不盲重试);非 2xx 的 typed 信封逐字重建透传;2xx 严格解码投影。
func (c identityUsersClient) importWithReauth(ctx context.Context, actorUID, name, role, ticket string) (api.ImportedPrincipalView, error) {
	var out api.ImportedPrincipalView
	body := map[string]any{
		"actorUid": actorUID,
		"name":     name,
		"reauth":   map[string]any{"ticket": ticket},
	}
	if role != "" {
		body["role"] = role
	}
	payload, err := jsonx.CanonicalJSON(body)
	if err != nil {
		return api.ImportedPrincipalView{}, errs.E(errs.CodeInternal,
			"identity coordination: request encoding failed")
	}
	u := c.core.baseURL.JoinPath(coreIdentityImportPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return api.ImportedPrincipalView{}, errs.E(errs.CodeInternal,
			"identity coordination: request construction failed")
	}
	req.Header.Set(serviceTokenHeader, c.core.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.core.client.Do(req)
	if err != nil {
		// 呼叫已发出而通道失联:验票可能已消费票、导入可能已落地,
		// UNCERTAIN 是唯一诚实词(三态纪律;消费方观察后决定,不盲重试)。
		return api.ImportedPrincipalView{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("identity coordination: the import was dispatched and the channel failed (%v); the ticket may be consumed — observe before re-submitting", err))
	}
	defer func() { _ = resp.Body.Close() }()
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, identityResponseBodyMax))
	if err != nil {
		return api.ImportedPrincipalView{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("identity coordination: the answer was cut off (status %d); the ticket may be consumed — observe before re-submitting", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return api.ImportedPrincipalView{}, coreIdentityResponseError(resp.StatusCode, bodyBytes)
	}
	if err := jsonx.DecodeStrict(bodyBytes, &out); err != nil {
		return api.ImportedPrincipalView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("identity coordination: the core answered an unparseable identity document (status %d)", resp.StatusCode))
	}
	return out, nil
}

// observe 取完整宿主观察(含系统账户;列表过滤是 Manager api 面的呈现规
// 则)。typed 拒绝(观察通道失效 = INTERNAL)逐字透传。
func (c identityUsersClient) observe(ctx context.Context) ([]api.HostUserView, error) {
	var doc struct {
		Users []api.HostUserView `json:"users"`
	}
	if err := c.get(ctx, coreIdentityHostUsersPath, &doc); err != nil {
		return nil, err
	}
	return doc.Users, nil
}

// suggestions 取导入建议(域交叉结果的投影;已导入标注随行)。
func (c identityUsersClient) suggestions(ctx context.Context) ([]api.ImportSuggestionView, error) {
	var doc struct {
		Suggestions []api.ImportSuggestionView `json:"suggestions"`
	}
	if err := c.get(ctx, coreIdentitySuggestionsPath, &doc); err != nil {
		return nil, err
	}
	return doc.Suggestions, nil
}

// corePrincipalUnixBinding 是台账 Unix 绑定窄查询的投影文档(naslo-u9m6c;
// 对端 contentcore/serviceidentity.go 同词形)。
type corePrincipalUnixBinding struct {
	PrincipalUID string `json:"principalUid"`
	UnixName     string `json:"unixName"`
	UnixUID      int64  `json:"unixUid"`
	UnixGID      int64  `json:"unixGid"`
}

// principalUnixBinding 按主体 UID 取台账 Unix 绑定(SMB 账号出射面的目标
// 资格核验读腿):对端缺席/无绑定行 typed NOT_FOUND 逐字透传(无台账行
// = 无铸凭据资格,调用方拒绝);通道不可用 typed SERVER_BUSY——查询失败
// 与缺席都不折成放行(fail-closed,纪律 5)。uid 走查询串转义,路径与查
// 询两轴不互相污染(CoreClient.Get 的既定拆分)。
func (c identityUsersClient) principalUnixBinding(ctx context.Context, principalUID string) (corePrincipalUnixBinding, error) {
	var out corePrincipalUnixBinding
	path := coreIdentityPrincipalBindingPath + "?principal=" + url.QueryEscape(principalUID)
	if err := c.get(ctx, path, &out); err != nil {
		return corePrincipalUnixBinding{}, err
	}
	return out, nil
}

// get 通过既有 GET 通道取投影文档并严格解码(与 spaceLedgerClient.get 同
// 一三态折叠;本文件自带错误词形——"identity coordination",不复用
// storage 族的错误消息)。
func (c identityUsersClient) get(ctx context.Context, path string, out any) error {
	status, body, err := c.core.Get(ctx, path)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("identity coordination: the core is unreachable (%v)", err))
	}
	if status < 200 || status >= 300 {
		return coreIdentityResponseError(status, body)
	}
	if err := jsonx.DecodeStrict(body, out); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("identity coordination: the core answered an unparseable identity document (status %d)", status))
	}
	return nil
}

// coreIdentityResponseError 把对端错误应答折叠回 typed 错误:可解析的信封
// 逐字重建(typed 透传);解不出的应答是证据损坏,typed INTERNAL,不猜。
func coreIdentityResponseError(status int, body []byte) error {
	var env errs.Envelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Code != "" {
		return &errs.Error{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("identity coordination: the core answered status %d with an untyped body", status))
}
