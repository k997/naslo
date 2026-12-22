// contract.go — §5.1 API 契约基线:统一客户端身份、固定版本契约钉、
// typed 错误归一。请求/响应形状全部按 12.1.0 真容器实测钉死(见包注释
// "实测钉死"),不凭记忆或文档转写解析。
//
// 契约标识(supported_contract,README §3 状态模型)是"jellyfin-12.1":
// 实例版本必须落在 12.1 线内;之外一律 typed 拒绝(backend_contract_
// mismatch 词,DEPENDENCY_BLOCKED 码,naslo-6xx.10 映射),健康通过也不
// 得标记兼容(README §10.1 逐字)。
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// SupportedContract 是已验收的上游 API 契约标识(README §3 状态模型
// supported_contract 字段;jellyfin.md §5.1 基线 Jellyfin 12.1)。
const SupportedContract = "jellyfin-12.1"

// 钉兼容版本线的数值坐标(naslo-jd8j):同一 12.1 线内(补丁版差异)可
// 服务;跨线(12.2/12.10/13.x/11.x)= 契约外,typed 拒绝。判定是结构化
// 数值比较(versionWithinContract),不是字符串前缀——前缀无词边界,
// 12.10.0 以 "12.1" 起头且不带 "-" 会被误放行为契约内(真实版本历史
// 10.9→10.10 证明两位数 minor 必然出现)。prerelease 构建(12.1.1-beta.1
// 形状)同样拒绝:契约测试跑在稳定构建上,prerelease 不是已验收契约
// (fail-closed,naslo-6xx.8)。
const (
	supportedVersionMajor = 12
	supportedVersionMinor = 1
)

// versionWithinContract 观测版本是否落在钉死的契约线内(fail-closed 纯
// 函数,README §10.1:未知版本不得仅因健康端点成功就标记兼容)。词形必
// 须是 major.minor.patch 三段纯数字且不带 prerelease 段,major/minor 与
// 钉死坐标数值相等才通过;patch 线内自由(12.1.0 与 12.1.3 同线)。任何
// 不可解析形状 = 未知版本,拒绝。与 immich JudgeContract(major/minor
// 数值精确相等 + prerelease 段缺席)同判定形状,包独立实现,不共享代码。
func versionWithinContract(v string) bool {
	base, _, hasPrerelease := strings.Cut(v, "-")
	if hasPrerelease {
		return false
	}
	parts := strings.Split(base, ".")
	if len(parts) != 3 {
		return false
	}
	nums := [3]int{}
	for i, p := range parts {
		if !allDigits(p) {
			return false
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		nums[i] = n
	}
	return nums[0] == supportedVersionMajor && nums[1] == supportedVersionMinor
}

// allDigits 钉单段词形:非空、全 ASCII 数字(Atoi 的 "+12" 宽容面不进
// 契约判定——版本段不是带符号整数)。
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// 请求体/响应体的预算(有界数据面:JSON 契约载荷不是媒体,超界即不是
// 本契约的端点)。
const (
	MaxJSONBodyBytes = 16 << 20 // 上游 DTO(条目列表/会话表)的读上限
	MaxRequestBytes  = 4 << 20  // 本集成发出的最大请求体(PlaybackInfo profile)
)

// ErrCodeKind 是 README §9「错误和状态规范」九态表(227-237 行)在本
// 集成面上的落点:九个状态词是产品词汇,走 typed error 的 Details 键
// mediaError(api 信封 {"error":{code,message,details}} 原样透传,
// api/setup.go writeError);errs 码只承载传输语义,一律用既有码,不新
// Declare(naslo-6xx.10 裁决)。映射表:
//
//	backend_unavailable       → DEPENDENCY_BLOCKED(传输失败/5xx/健康失败)
//	backend_auth_invalid      → DEPENDENCY_BLOCKED(上游 401/403 凭据失效;
//	                            401 不得透传成客户端 401——客户端 naslo 会话本身是好的)
//	mapping_missing           → NOT_FOUND(404)
//	permission_denied         → PERMISSION_DENIED(403;Naslo 或后端明确拒绝)
//	library_unavailable       → NOT_FOUND(绑定库缺席)
//	backend_contract_mismatch → DEPENDENCY_BLOCKED(版本/响应形态契约外)
//	operation_uncertain       → OPERATION_UNCERTAIN(结果不明,不盲重试)
//	resource_expired          → NOT_FOUND(ticket 过期/未知)
//	configuration_drift       → DEPENDENCY_BLOCKED(实际设置偏离基线)
//
// 发射点收口:上游传输/状态/形态故障集中在 endpoint.call/callBody 与
// upstreamError 三个咽喉(全部控制面/数据面动词经它们出
// 入),状态词经 mediaErr 统一附加。无吞态:会话/数据路径上的上游故障
// 不收敛成裸 INTERNAL;上游 404(资源缺席)保持无词 NOT_FOUND——它不
// 是九态之一,强行归态(如 mapping_missing)是不诚实归因。

// 九态词(README §9 表 227-237 行逐字;单一出处,发射点与测试共用)。
const (
	stateBackendUnavailable      = "backend_unavailable"
	stateBackendAuthInvalid      = "backend_auth_invalid"
	stateMappingMissing          = "mapping_missing"
	statePermissionDenied        = "permission_denied"
	stateLibraryUnavailable      = "library_unavailable"
	stateBackendContractMismatch = "backend_contract_mismatch"
	stateOperationUncertain      = "operation_uncertain"
	stateResourceExpired         = "resource_expired"
	stateConfigurationDrift      = "configuration_drift"
)

// mediaErr 把一次上游故障按九态归一为 typed 错误:code 承载传输语义
// (errs 既有词表),state 进 Details["mediaError"](产品词汇,api 信封
// 透传)。details 是追加的 key/value 对。
func mediaErr(code errs.Code, state, msg string, details ...string) *errs.Error {
	return errs.E(code, msg, append([]string{"mediaError", state}, details...)...)
}

// mediaState 读回 err 携带的九态词(未归态的裸错误 = "")。
func mediaState(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return e.Details["mediaError"]
	}
	return ""
}

// httpClient 是出站调用的形状(测试注入;nil 时 New 取带超时缺省)。
// 缺省不跟随重定向(§5.8:后端重定向不得成为绕过 naslo 的路径;上游
// 3xx 按 typed 意外如实上抛)。
func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// authHeader 组装 §5.1 的统一客户端身份头。token 为空 = 匿名(初始化
// 期/Quick Connect 起手);DeviceId 恒在场——12.1 实测:缺 DeviceId 的
// 请求上游直接 ArgumentNullException。
func authHeader(client, device, deviceID, version, token string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `MediaBrowser Client=%q, Device=%q, DeviceId=%q, Version=%q`,
		client, device, deviceID, version)
	if token != "" {
		fmt.Fprintf(&b, `, Token=%q`, token)
	}
	return b.String()
}

// endpoint 是一个已命名的上游调用面:controlPlane(管理 key)或
// userSession(映射普通用户 token)。凭据隔离是类型事实(包注释"凭据
// 分层"):内容方法只接受 userSession。
type endpoint struct {
	baseURL  string
	auth     string // 完整 Authorization 头值
	client   *http.Client
	identity clientIdentity
}

// jellyfinPathShapeOK 是上游路径的本层词形门(naslo-kpsd0,immich
// naslo-9bbv 的同姿势):路径只由 '/' 分隔的 ASCII 段构成,段字符限
// [A-Za-z0-9._-],空段与 "."/".." 段拒绝——路径参数是本包拼接的上游
// REST 词与对象 id,不是任意 URL。携带 URL 元字符("?"/"#"/"%"/空白/
// 控制)或遍历段(".."、"."、空段)的路径在请求构建前拒绝;防注入此前
// 完全依赖 api 层词形门,本包被其他调用方复用时注入面在集成层关闭。
// 边界:'/' 进单个 id 产生另一条形状合法的上游路由(段级注入),由各
// 调用点的 id 形状门钉(api 层 media_id_shape_test),本门不重复。
func jellyfinPathShapeOK(p string) bool {
	if !strings.HasPrefix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		for _, r := range seg {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			case r == '-' || r == '_' || r == '.':
			default:
				return false
			}
		}
	}
	return true
}

// call 执行一次有界 JSON 往返。into 可为 nil(204/no-content 调用)。
// 错误归一化见包注释:不折叠、不重试,typed 码与九态词照旧;上游路由与
// 传输错文本不进信封(naslo-9n2z0 腿②:路由是 README §7 的泄漏类,传输
// 错 %v 可携带上游 host:port 是 §12 宿主敏感信息)——两者经服务端日志
// 保留运维可观测性。
func (e endpoint) call(ctx context.Context, method, path string, query url.Values, body []byte, into any) error {
	if !jellyfinPathShapeOK(path) {
		log.Printf("jellyfin: request path outside the integration-layer vocabulary: %q", path)
		return errs.E(errs.CodeSchemaInvalid,
			"jellyfin request path is outside the integration-layer vocabulary (ASCII REST words and object ids only)")
	}
	u := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rdr io.Reader
	if body != nil {
		if len(body) > MaxRequestBytes {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("jellyfin request body exceeds the %d-byte budget", MaxRequestBytes))
		}
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		log.Printf("jellyfin: upstream %s request is not buildable: %v", path, err)
		return errs.E(errs.CodeSchemaInvalid, "jellyfin request is not buildable")
	}
	req.Header.Set("Authorization", e.auth)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		// 拨号/超时/连接重置:上游不可达(§9 backend_unavailable)。
		log.Printf("jellyfin: upstream %s is unreachable: %v", path, err)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"jellyfin is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return upstreamError(path, resp)
	}
	if into == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxJSONBodyBytes+1))
	if err != nil {
		log.Printf("jellyfin: upstream %s response is unreadable: %v", path, err)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"jellyfin response is unreadable")
	}
	if len(raw) > MaxJSONBodyBytes {
		log.Printf("jellyfin: upstream %s response exceeds the %d-byte budget", path, MaxJSONBodyBytes)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin response exceeds the %d-byte budget", MaxJSONBodyBytes))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		log.Printf("jellyfin: upstream %s answered HTTP %d with an empty body", path, resp.StatusCode)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin answered %d with an empty body where JSON was required", resp.StatusCode))
	}
	if err := json.Unmarshal(raw, into); err != nil {
		log.Printf("jellyfin: upstream %s response is not the pinned contract JSON: %v", path, err)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin response is not the pinned contract JSON: %v", err))
	}
	return nil
}

// callBody 是裸体词面的入口(QuickConnect Enabled/Authorize 等非对象
// JSON 响应):返回原始 body 字节,解析责任在调用方。信封纪律与 call
// 同形(naslo-9n2z0 腿②:路由与传输错文本不进信封,只进服务端日志)。
func (e endpoint) callBody(ctx context.Context, method, path string, queryKV ...string) ([]byte, error) {
	u := strings.TrimRight(e.baseURL, "/") + path
	if len(queryKV) > 0 {
		if len(queryKV)%2 != 0 {
			return nil, errs.E(errs.CodeInternal, "jellyfin: query kv pairs must be even")
		}
		q := url.Values{}
		for i := 0; i < len(queryKV); i += 2 {
			q.Set(queryKV[i], queryKV[i+1])
		}
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		log.Printf("jellyfin: upstream %s request is not buildable: %v", path, err)
		return nil, errs.E(errs.CodeSchemaInvalid, "jellyfin request is not buildable")
	}
	req.Header.Set("Authorization", e.auth)
	resp, err := e.client.Do(req)
	if err != nil {
		log.Printf("jellyfin: upstream %s is unreachable: %v", path, err)
		return nil, mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"jellyfin is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, upstreamError(path, resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxJSONBodyBytes+1))
	if err != nil {
		log.Printf("jellyfin: upstream %s response is unreadable: %v", path, err)
		return nil, mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"jellyfin response is unreadable")
	}
	if len(raw) > MaxJSONBodyBytes {
		log.Printf("jellyfin: upstream %s response exceeds the %d-byte budget", path, MaxJSONBodyBytes)
		return nil, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin response exceeds the %d-byte budget", MaxJSONBodyBytes))
	}
	return raw, nil
}

// upstreamBodyCarrier 是上游响应体片段的非 wire 载体(腿②裁决):体词
// 不进 message/details,但服务端分诊仍需可读——backup.go 的扫描互斥判定
// (实测上游 500 体词逐字)经 upstreamBodyFragmentOf 读此载体,不读客户
// 端消息。Error/Unwrap 委托内层 typed 错误:信封逐字不变(api writeError、
// mediaState 等的 errors.As 穿透载体照常匹配 *errs.Error)。
type upstreamBodyCarrier struct {
	base *errs.Error
	body string
}

func (u *upstreamBodyCarrier) Error() string { return u.base.Error() }

// Unwrap 让 *errs.Error 的 As/Is 消费方穿透载体照常工作。
func (u *upstreamBodyCarrier) Unwrap() error { return u.base }

// upstreamBodyFragmentOf 读回上游响应体片段(非 wire 载体;无载体 = 空)。
func upstreamBodyFragmentOf(err error) (string, bool) {
	var c *upstreamBodyCarrier
	if !errors.As(err, &c) {
		return "", false
	}
	return c.body, true
}

// upstreamError 把非 2xx 折成 typed 拒绝并按九态归一(README §9 表):
// 401 = 上游凭据失效(backend_auth_invalid;码取 DEPENDENCY_BLOCKED——
// 客户端 naslo 会话本身是好的,401 绝不透传成客户端 401);403 = 后端
// 明确拒绝(permission_denied);404 = 上游资源缺席(九态外,诚实
// NOT_FOUND,不带词);5xx/其余 = 健康失败(backend_unavailable)。
// 绝不改用管理凭据重试(README §8,原则 5)。
//
// 上游路由与响应体片段不进客户端信封(naslo-9n2z0;integrated-apps
// README §7「后端具体 Jellyfin/Immich DTO 和路径不泄漏到客户端」,
// architecture.md §12:被妥协的上游不得有客户端可见文本通道)——观测事
// 实只保留状态码与固定措辞,路由 + ≤512 字节体经服务端日志保留运维
// 可观测性;与 revocation.go「响应体不进 wire 细节」同一规则推广到通用
// 面。九态词与 typed 码照旧(mediaErr/errs.E 载体不变)。
func upstreamError(path string, resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	fragment := strings.TrimSpace(string(raw))
	if fragment != "" {
		log.Printf("jellyfin: upstream %s answered HTTP %d: body %q", path, resp.StatusCode, fragment)
	} else {
		log.Printf("jellyfin: upstream %s answered HTTP %d (empty body)", path, resp.StatusCode)
	}
	var base *errs.Error
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		base = mediaErr(errs.CodeDependencyBlocked, stateBackendAuthInvalid,
			"jellyfin rejected the credential")
	case http.StatusForbidden:
		base = mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"jellyfin denied the request")
	case http.StatusNotFound:
		base = errs.E(errs.CodeNotFound, "jellyfin has no such resource")
	default:
		base = mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			fmt.Sprintf("jellyfin answered HTTP %d", resp.StatusCode))
	}
	// 体词随错误结构化随行(非 wire 载体),服务端分诊可读、信封不变。
	if fragment != "" {
		return &upstreamBodyCarrier{base: base, body: fragment}
	}
	return base
}

// 控制面的固定客户端身份词(§5.1:Client="Naslo";Device 是面向上游的
// 稳定身份词,区分控制面与数据面会话,便于上游活动列表呈现)。
const (
	clientName = "Naslo"
	deviceName = "nasd"
)

// controlPlane 是管理 key 调用面(控制面专用,包注释"凭据分层")。
func controlPlane(baseURL string, client *http.Client, identity clientIdentity, key string) endpoint {
	return endpoint{
		baseURL:  baseURL,
		auth:     authHeader(identity.Client, identity.Device, identity.DeviceID, identity.Version, key),
		client:   client,
		identity: identity,
	}
}

// userSession 是映射普通用户 token 调用面(数据面专用)。
func userSession(baseURL string, client *http.Client, identity clientIdentity, token string) endpoint {
	return endpoint{
		baseURL:  baseURL,
		auth:     authHeader(identity.Client, identity.Device, identity.DeviceID, identity.Version, token),
		client:   client,
		identity: identity,
	}
}

// deviceIDOf / versionOf 是 endpoint 的身份投影(初始化/探测面自用)。
func deviceIDOf(e endpoint) string { return e.identity.DeviceID }

func versionOf(e endpoint) string { return e.identity.Version }

// clientIdentity 是 §5.1 统一客户端身份(稳定 DeviceId 由装配注入;
// Version 是 naslo 自身版本,不是上游版本)。
type clientIdentity struct {
	Client   string
	Device   string
	DeviceID string
	Version  string
}

// NewIdentity 铸造装配侧的统一客户端身份(§5.1;cmd/nasd 装配交接——
// clientIdentity 是包私有的投影类型,装配经本构造器注入四元组,零逻辑
// 逐字搬运)。DeviceID 必须装机稳定(装配持久化),上游以它关联设备。
func NewIdentity(client, device, deviceID, version string) clientIdentity {
	return clientIdentity{Client: client, Device: device, DeviceID: deviceID, Version: version}
}

// SystemInfoPublic 是 GET /System/Info/Public 的实测投影(§5.2 先读;
// 只取产品需要的字段,上游多余字段不进产品层)。
type SystemInfoPublic struct {
	ServerName             string `json:"ServerName"`
	Version                string `json:"Version"`
	ID                     string `json:"Id"`
	StartupWizardCompleted bool   `json:"StartupWizardCompleted"`
}

// ProbeInstance 对一个候选实例做 §5.2 的先读:确认实例身份与版本,并
// 钉契约(版本不在 12.1 线内 → DEPENDENCY_BLOCKED + backend_contract_
// mismatch,naslo-6xx.10 裁决映射;健康通过也不得标记兼容,README §10.1
// 逐字)。这是安装面与恢复后面(§5.11 "恢复后必须重新验证实例身份、
// 后端版本")的共用判定。
func ProbeInstance(ctx context.Context, client *http.Client, baseURL string, identity clientIdentity) (SystemInfoPublic, error) {
	e := userSession(baseURL, client, identity, "")
	var info SystemInfoPublic
	if err := e.call(ctx, http.MethodGet, "/System/Info/Public", nil, nil, &info); err != nil {
		return SystemInfoPublic{}, err
	}
	if !versionWithinContract(info.Version) {
		return SystemInfoPublic{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin instance reports version %s, outside the accepted %s contract",
				info.Version, SupportedContract),
			"observedVersion", info.Version, "supportedContract", SupportedContract)
	}
	return info, nil
}

// curated 镜像/端口事实的编译期引用(防止本包与策展面漂移:竖切用
// curated.Image 起容器,compose 归 apps 动词)。
var _ = curated.ContainerHTTPPort
