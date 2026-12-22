package managercore

// coreclient_webdav.go — CoreClient 之上的 WebDAV Basic 凭据核验通道
// (naslo-ha7bc):Manager 进程内的 WebDAV serving 面逐请求经本通道把
// {username,password} 交给 Core 的服务端点(/api/v1/service/identity/
// webdav-auth,contentcore/servicewebdavauth.go)核验——口令事实归 Core
// (§1.1),plan 字节与授权行零口令物(smb passdb 外置同一纪律的通道形态)。
//
// 应答三态(对端文件头的通道契约,两侧同词钉住):
//   - 200 {"authenticated":true}   → 核验正面 (true, nil)
//   - 401 UNAUTHORIZED typed 信封  → 核验负面 (false, nil)——这是身份域
//     给出的裁决(未知主体/坏口令/停用主体同形,反枚举),不是通道失败
//   - 其余一切(失联/超时/其他状态码/信封缺席)→ typed SERVER_BUSY
//     (503 词族,RETRY_READ)fail-closed 拒绝——通道失效不是「凭据错误」,
//     更不是「凭据成立」,调用方(webdavCredentialFace)对一切错误拒闭
//     (纪律 5,绝不放行)
//
// 已知诚实限制:Core 的服务令牌门(缺/错令牌)与本端点的核验负面同答
// 401 UNAUTHORIZED 信封——令牌配置错误的部署会把每次核验折叠成均匀的负
// 面(fail-closed 方向不变,绝不放行;同一误配置在其他通道腿上以
// SERVER_BUSY 大声发作,可观察性由那些腿承担)。本通道不为区分两者发明
// 第二套门词汇。
//
// 凭据卫生:请求体携带明文口令;错误文本只携带状态码与路径,从不携带请
// 求体或应答体字节(servicecredentials.go 出射通道的同款裁决——应答原文
// 可能是凭据的回显面);本层不落日志,裁决与拒绝归属调用方。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// coreWebdavAuthPath 是 Core 侧 WebDAV Basic 凭据核验端点的挂载词
// (contentcore/servicewebdavauth.go 的 serviceWebdavAuthPath 同词钉住;
// 任一侧漂移即契约破坏)。
const coreWebdavAuthPath = "/api/v1/service/identity/webdav-auth"

// VerifyWebDAVBasic 经协调通道核验一对 WebDAV Basic 凭据。true = Core 的
// identity 口令面裁决正面;false 携带 typed 错误 = 通道失效(核验无法裁
// 决,fail-closed);false 无错误 = 身份域裁决负面。调用方对两种 false 都
// 必须拒绝放行——区别只留给日志与诊断,不留给放行决定。
func (c *CoreClient) VerifyWebDAVBasic(ctx context.Context, username, password string) (bool, error) {
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav credential channel: encode the %s request: %v", coreWebdavAuthPath, err))
	}
	u := c.baseURL.JoinPath(coreWebdavAuthPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(string(body)))
	if err != nil {
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav credential channel: build the %s request: %v", coreWebdavAuthPath, err))
	}
	req.Header.Set(serviceTokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return false, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: webdav credential channel: the core is unreachable (%s %s)", http.MethodPost, coreWebdavAuthPath))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCoreReplyBytes+1))
	if err != nil {
		return false, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: webdav credential channel: read the %s reply: %v", coreWebdavAuthPath, err))
	}
	if len(raw) > maxCoreReplyBytes {
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav credential channel: the %s reply exceeds the channel bound", coreWebdavAuthPath))
	}
	switch resp.StatusCode {
	case http.StatusOK:
		var doc struct {
			Authenticated bool `json:"authenticated"`
		}
		if err := jsonx.DecodeStrict(raw, &doc); err != nil || !doc.Authenticated {
			return false, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: webdav credential channel: the %s reply is not the pinned envelope (status %d)", coreWebdavAuthPath, resp.StatusCode))
		}
		return true, nil
	case http.StatusUnauthorized:
		// 核验负面是身份域的 typed 裁决:信封逐字核对(UNAUTHORIZED 才是
		// 负面词形),信封缺席/漂移按通道失效折算——不猜。
		var env errs.Envelope
		if jerr := json.Unmarshal(raw, &env); jerr == nil && errs.Code(env.Error.Code) == errs.CodeUnauthorized {
			return false, nil
		}
		return false, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: webdav credential channel: %s answered %d with an unpinned body", coreWebdavAuthPath, resp.StatusCode))
	default:
		return false, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: webdav credential channel: %s answered %d (the verification outcome stays undecidable; fail-closed)", coreWebdavAuthPath, resp.StatusCode))
	}
}
