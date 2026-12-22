// init.go — §5.2 新实例初始化:Startup 流程 → 管理员 session → 长期
// 管理 key("naslo"),全部形状按 12.1.0 实测钉死(证据:本机真容器
// 逐字存证;竖切持续守护)。
//
// 纪律(§4.1 + 原则 1/4):
//   - 只有确认 naslo 新建且未初始化(StartupWizardCompleted == false)
//     的实例才执行初始化写入;已初始化实例 typed 拒绝(外部导入实例不
//     得执行初始化写入);
//   - 每个写步(204)之后读回观察,204 不是证据;
//   - 管理 key 幂等:先 GET /Auth/Keys 找 AppName=="naslo",没有才
//     POST;创建后重新列表读回取 AccessToken(创建响应不含 key 值)。
package jellyfin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"naslo/internal/errs"
)

// startupUser 是 GET/POST /Startup/User 的实测投影(POST 后读回返回
// {"Name":"naslo-admin"})。
type startupUser struct {
	Name string `json:"Name"`
}

// InitializeInstance 对未初始化实例执行 §5.2 全流程,返回长期管理 key
// 与 bootstrap 管理密码(调用方负责经 Sealer 密封保存;bootstrap 密码
// 属 recovery secret,README §2.2)。adminName 是内部管理员名。
//
// 流程(实测:各步 204,写后读回):
//
//	GET  /Startup/User           → 确认未初始化态
//	POST /Startup/User           → 管理员名 + 高熵随机密码
//	POST /Startup/Configuration  → 元数据语言面(缺省 en-US)
//	POST /Startup/RemoteAccess   → 远程访问与自动端口映射默认关闭(§5.2)
//	POST /Startup/Complete
//
// 之后 AuthenticateByName 取临时 session,再落 "naslo" 管理 key。
func (e endpoint) InitializeInstance(ctx context.Context, adminName, adminPassword string) error {
	var su startupUser
	if err := e.call(ctx, http.MethodGet, "/Startup/User", nil, nil, &su); err != nil {
		return err
	}

	info, err := ProbeInstance(ctx, e.client, e.baseURL, clientIdentity{
		Client: clientName, Device: deviceName, DeviceID: deviceIDOf(e), Version: versionOf(e)})
	if err != nil {
		return err
	}
	if info.StartupWizardCompleted {
		return errs.E(errs.CodeDependencyBlocked,
			"jellyfin instance is already initialized; naslo does not run startup writes on an initialized instance")
	}

	body, err := json.Marshal(struct {
		Name     string `json:"Name"`
		Password string `json:"Password"`
	}{adminName, adminPassword})
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode startup user: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Startup/User", nil, body, nil); err != nil {
		return err
	}
	if err := e.call(ctx, http.MethodGet, "/Startup/User", nil, nil, &su); err != nil {
		return err
	}
	if su.Name != adminName {
		// 原则 1:204 不是证据,读回的名字才是。
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin startup user read-back %q does not match the written %q", su.Name, adminName))
	}

	if err := e.call(ctx, http.MethodPost, "/Startup/Configuration", nil,
		[]byte(`{"UICulture":"en-US","MetadataCountryCode":"US","PreferredMetadataLanguage":"en"}`), nil); err != nil {
		return err
	}
	// §5.2:远程访问与自动端口映射默认关闭,外部访问由 naslo 的网络路径
	// 负责;读回观察在 InspectConfiguration 面完成(安装编排步骤)。
	if err := e.call(ctx, http.MethodPost, "/Startup/RemoteAccess", nil,
		[]byte(`{"EnableRemoteAccess":false,"EnableAutomaticPortMapping":false}`), nil); err != nil {
		return err
	}
	return e.call(ctx, http.MethodPost, "/Startup/Complete", nil, nil, nil)
}

// AuthenticationResult 是 AuthenticateByName / AuthenticateWithQuickConnect
// 的实测投影(上游 AuthenticationResult;只取集成需要的字段)。
type AuthenticationResult struct {
	User struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	} `json:"User"`
	AccessToken string `json:"AccessToken"`
	ServerID    string `json:"ServerId"`
}

// AuthenticateByName 是 §5.2 的临时管理员 session 获取(实测:响应含
// User/AccessToken/ServerId)。
func (e endpoint) AuthenticateByName(ctx context.Context, name, password string) (AuthenticationResult, error) {
	var out AuthenticationResult
	body, err := json.Marshal(struct {
		Username string `json:"Username"`
		Pw       string `json:"Pw"`
	}{name, password})
	if err != nil {
		return AuthenticationResult{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode credentials: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Users/AuthenticateByName", nil, body, &out); err != nil {
		return AuthenticationResult{}, err
	}
	if out.AccessToken == "" || out.User.ID == "" {
		return AuthenticationResult{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin authentication response lacks the pinned fields (User.Id/AccessToken)")
	}
	return out, nil
}

// authKey 是 GET /Auth/Keys 行的实测投影。
type authKey struct {
	AccessToken string `json:"AccessToken"`
	AppName     string `json:"AppName"`
}

// EnsureManagementKey 取得(或创建)AppName=="naslo" 的长期管理 key
// (§5.2:找到 AppName=="naslo" 的 key,保存其 AccessToken,日常控制面
// 不再依赖管理员密码)。幂等:已有 naslo key 直接复用。
func (e endpoint) EnsureManagementKey(ctx context.Context) (string, error) {
	if key, err := findManagementKey(ctx, e); err != nil {
		return "", err
	} else if key != "" {
		return key, nil
	}
	q := url.Values{"app": []string{clientName}}
	if err := e.call(ctx, http.MethodPost, "/Auth/Keys", q, nil, nil); err != nil {
		return "", err
	}
	key, err := findManagementKey(ctx, e)
	if err != nil {
		return "", err
	}
	if key == "" {
		// 原则 1:创建 204 之后列表读不到 = 结果如实上抛,不装成功。
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin accepted the management key creation but no naslo key is listed afterwards")
	}
	return key, nil
}

func findManagementKey(ctx context.Context, e endpoint) (string, error) {
	var out struct {
		Items []authKey `json:"Items"`
	}
	if err := e.call(ctx, http.MethodGet, "/Auth/Keys", nil, nil, &out); err != nil {
		return "", err
	}
	for _, k := range out.Items {
		if k.AppName == clientName && k.AccessToken != "" {
			return k.AccessToken, nil
		}
	}
	return "", nil
}

// RandomSecret 是高熵随机口令/key 材料(32 字节 hex;初始化面自用)。
func RandomSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: random secret: %v", err))
	}
	return hex.EncodeToString(raw), nil
}
