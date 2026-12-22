// quickconnect.go — §5.4 用户 session:Quick Connect。全部形状按
// 12.1.0 实测钉死:
//
//	GET  /QuickConnect/Enabled            → 公开裸 bool(true/false)
//	POST /QuickConnect/Initiate           → 需要含 DeviceId 的 MediaBrowser
//	                                        头(无 token 也行);响应含
//	                                        {Secret, Code, Authenticated:false}
//	POST /QuickConnect/Authorize?code&userId → 管理凭据(管理 key);200 体词 true
//	POST /Users/AuthenticateWithQuickConnect {Secret} → AuthenticationResult
//
// 凭据与授权纪律(§5.4 逐字):code/secret、目标用户 ID 全部由 nasd
// 内部生成和选择,不接受浏览器指定其他用户;Quick Connect 能力被外部
// 配置关闭时,typed 拒绝(configuration drift),绝不静默回退到管理员
// 会话(原则 5)。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"naslo/internal/errs"
)

// QuickConnectEnabled 报告实例的 Quick Connect 能力(公开端点;裸 bool
// 体词)。这是开通用户 session 的前置事实,也是 drift 检查点。
func (e endpoint) QuickConnectEnabled(ctx context.Context) (bool, error) {
	raw, err := e.callBody(ctx, http.MethodGet, "/QuickConnect/Enabled")
	if err != nil {
		return false, err
	}
	var enabled bool
	if err := json.Unmarshal(raw, &enabled); err != nil {
		return false, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin /QuickConnect/Enabled is not a bool: %v", err))
	}
	return enabled, nil
}

// QuickConnectInitiate 发起一次 Quick Connect(匿名身份 + 本包稳定
// DeviceId;实测:无 DeviceId 头上游 500)。返回 code 与 secret。
func (e endpoint) QuickConnectInitiate(ctx context.Context) (code, secret string, err error) {
	raw, err := e.callBody(ctx, http.MethodPost, "/QuickConnect/Initiate")
	if err != nil {
		return "", "", err
	}
	var out struct {
		Code          string `json:"Code"`
		Secret        string `json:"Secret"`
		Authenticated bool   `json:"Authenticated"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin QuickConnect initiate is not the pinned contract JSON: %v", err))
	}
	if out.Code == "" || out.Secret == "" {
		return "", "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin QuickConnect initiate lacks the pinned fields (Code/Secret)")
	}
	return out.Code, out.Secret, nil
}

// QuickConnectAuthorize 用管理凭据(控制面)批准 code 给指定映射用户。
// 目标 userId 由调用方从映射面取得,不接受请求方指定(§5.4)。
func (e endpoint) QuickConnectAuthorize(ctx context.Context, code, jellyfinUserID string) error {
	raw, err := e.callBody(ctx, http.MethodPost, "/QuickConnect/Authorize",
		"code", code, "userId", jellyfinUserID)
	if err != nil {
		return err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil || !ok {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin QuickConnect authorize did not answer true (body %q)", string(raw)))
	}
	return nil
}

// AuthenticateWithQuickConnect 以 secret 换取映射用户的 AccessToken
// (数据面;实测响应 = AuthenticationResult)。
func (e endpoint) AuthenticateWithQuickConnect(ctx context.Context, secret string) (AuthenticationResult, error) {
	var out AuthenticationResult
	body := []byte(fmt.Sprintf(`{"Secret":%q}`, secret))
	if err := e.call(ctx, http.MethodPost, "/Users/AuthenticateWithQuickConnect", nil, body, &out); err != nil {
		return AuthenticationResult{}, err
	}
	if out.AccessToken == "" || out.User.ID == "" {
		return AuthenticationResult{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin QuickConnect authentication lacks the pinned fields (User.Id/AccessToken)")
	}
	return out, nil
}

// Logout 撤销一个后端 session(用户自己的 token;实测:12.1 的撤销
// 路由是 POST /Sessions/Logout,DELETE /Sessions/{id} 不存在/404)。
// naslo session 退出/禁用面先撤销 naslo session,再调这里(§4.3)。
func (e endpoint) Logout(ctx context.Context) error {
	return e.call(ctx, http.MethodPost, "/Sessions/Logout", nil, nil, nil)
}
