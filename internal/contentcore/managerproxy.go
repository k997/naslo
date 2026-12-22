package contentcore

// managerproxy.go — Core 侧代理协调面(naslo-cztn Phase 2):可选 NAS
// Manager 经同源路由 /api/v1/manager/* 对外(docs/architecture.md §1.1 部署形
// 态裁决;前缀裁决 naslo-rpjx Phase 3,证据:会话 cookie Path=/api,
// internal/api/setup.go —— 任何 /api 之外的管理前缀在真实浏览器里带不
// 上会话凭据)。Core 核验用户会话与管理角色后,剥净客户端伪造的
// X-Naslo-* 头,注入经核实的身份头 + 服务令牌,再转发给 loopback 上的
// Manager;Manager 侧逐请求独立鉴权(managercore 的服务令牌门)。
//
// 身份契约(architecture.md §1.1,方向恒 Core → Manager):
//   - X-Naslo-Service-Token:部署共享秘密(Core 与 Manager 同值;env
//     NASLO_MANAGER_TOKEN)。Manager 恒时间比较校验,缺失/不匹配 401。
//   - X-Naslo-Actor-UID / X-Naslo-Actor-Role:Core 会话核验后的主体事
//     实。Role 词形 = identity 域产品角色词(ADMIN/USER)。
//
// 防伪造腿(本文件的核心职责):转发前逐头剥掉客户端请求携带的一切
// X-Naslo-* 头——客户端无论直接给 Manager 塞什么身份头,都到不了
// Manager(到达的只有本代理核验后重新注入的值)。Cookie 头同样剥净:
// Manager 的身份事实只来自注入头,Core 会话 cookie( bearer 凭据)不出
// Core 进程边界。
//
// 路由映射:/api/v1/manager/{rest} → Manager /api/v1/{rest}(管理前缀
// 剥除,Manager 复用既有 API 路径零改写;rest 以 / 开头,/api/v1/manager
// 精确路径折到 Manager /api/v1 根)。挂载点在 BuildMux 的 /api/v1 CSRF
// 门内(routes 表):浏览器对 /api/v1/manager/* 的请求天然携带 Path=/api
// 的会话 cookie 与 double-submit 半环——这是前缀裁决的动因。
//
// Manager 不可达:typed SERVER_BUSY(503,RETRY_READ——「稍后再试」,
// 与 UNCERTAIN 的「结果不明勿重发」语义相反,拒绝词是既有码表里最贴近
// 「上游暂不可用」的一词;NOT_FOUND 会让客户端把部署缺席当成事实)。
// 但不可达词只对未派发腿(连接拒绝/死闲连接)诚实;已派发后预算耗尽或
// 连接断开(Manager 重启/被杀)按派发证据答 OPERATION_UNCERTAIN——效果
// 可能已落地,勿盲重发(naslo-0umt/naslo-snpdg;折叠腿见
// answerManagerProxyTimeout / answerManagerProxyTransportFailure)。
//
// CSRF:代理自带 CSRFMiddleware(独立构造时同样闭合 double-submit 半
// 环;挂在 /api/v1 门内时外层门先答,内层为同事实的二次校验)——Core
// 会话是 cookie 认证,unsafe 方法同 /api/v1 一样过 double-submit 门;
// manager-ui 与主 UI 同源,同一半环(client.ts 的回显约定不变)。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ManagerProxyWiring 是 Manager 代理的装配输入(纯函数
// ManagerProxyFromFlags 的产物)。
type ManagerProxyWiring struct {
	// BaseURL 是 Manager 的 loopback 基址(如 http://127.0.0.1:8092)。
	BaseURL *url.URL
	// Token 是部署共享的服务令牌(env NASLO_MANAGER_TOKEN;永不进 argv)。
	Token string
}

// managerLedgerRefOf 把代理接线折算成装配层的 Manager 台账预检对端寻址
// (naslo-rmmf:roots/folders 面提升到 internal/assembly 后,其跨库预检腿
// 以 assembly.ManagerLedgerRef 寻址 Manager——同一事实(BaseURL + 服务
// 令牌),装配层自持形状避免反向依赖)。nil = Core-only(预检腿缺席)。
func managerLedgerRefOf(m *ManagerProxyWiring) *assembly.ManagerLedgerRef {
	if m == nil {
		return nil
	}
	return &assembly.ManagerLedgerRef{BaseURL: m.BaseURL, Token: m.Token}
}

// ManagerProxyFromFlags 把 serve 部署输入翻译成代理装配(纯函数:serve
// 只做 os.Getenv 与传参)。零 URL + 零 token = nil(诚实缺席:/manager/*
// 不挂载,capabilities manager 恒 false);配了 URL 必须配 token(能力不
// 完整即拒绝——无令牌的代理会把「已配置」变成假成功,Manager 侧一切
// 请求恒 401);token 在场而 URL 缺席同拒绝(凭据不悄悄旁置,
// NotifyChannelWiring 同裁决)。
func ManagerProxyFromFlags(managerURL, token string) (*ManagerProxyWiring, error) {
	if managerURL == "" && token == "" {
		return nil, nil
	}
	if managerURL == "" {
		return nil, fmt.Errorf("contentd: %s is set but -manager-url is missing", EnvManagerToken)
	}
	if token == "" {
		return nil, fmt.Errorf("contentd: -manager-url requires %s", EnvManagerToken)
	}
	base, err := url.Parse(managerURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("contentd: -manager-url must be an absolute http(s) base URL, got %q", managerURL)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, fmt.Errorf("contentd: -manager-url scheme must be http or https, got %q", managerURL)
	}
	// 裁决(§1.1):Manager 仅监听 loopback,仅经 Core 对外。基址指到非
	// loopback 主机不是「允许」的问题,是配置事实与部署裁决矛盾——启动
	// 即拒,不静默漂移成绕过同源路由的隧道。
	host := base.Hostname()
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return nil, fmt.Errorf("contentd: -manager-url must address the loopback manager (127.0.0.1/[::1]/localhost), got %q", host)
	}
	return &ManagerProxyWiring{BaseURL: base, Token: token}, nil
}

// managerProxyPathPrefix 是本面的挂载前缀(管理段剥除后以 /api/v1 补
// 头转发;前缀裁决见文件头)。
const managerProxyPathPrefix = "/api/v1/manager"

// managerIdentityHeaderPrefix 是身份契约头的命名空间:转发前全剥,注入
// 只发生在门后(managercore 侧同词)。
const managerIdentityHeaderPrefix = "X-Naslo-"

// managerCoordinationNamespaceSegment 是 Manager 侧进程协调命名空间的
// 路径段(managercore 的 /api/v1/service/* 子树,storagehost.go 等;Core
// 侧镜像命名空间在 serviceface.go)。它是进程对进程通道:设计前提是
// 「调用方是持有部署秘密的进程,不是终端用户——腿只认证不授权,业务闸
// 全在 Core 侧域链内」(storagehost.go 文件头)。经本代理转发会让持有
// admin 会话的终端用户直达这些原始效应/观察腿,绕过 Core 侧全部域闸
// (naslo-lnddf)——协调腿的合法路径是 Core 编排器持部署秘密直连 Manager
// (storageorchestrate.go),与浏览器同源路由无关。
const managerCoordinationNamespaceSegment = "/service"

// Manager identity headers(core 注入、manager 校验;managercore 同词钉)。
const (
	ManagerServiceTokenHeader = "X-Naslo-Service-Token"
	ManagerActorUIDHeader     = "X-Naslo-Actor-UID"
	ManagerActorRoleHeader    = "X-Naslo-Actor-Role"
)

// handleManagerNamespaceAbsent 已随 /manager 命名空间移除(naslo-rpjx
// Phase 3 前缀裁决):管理面统一挂 /api/v1/manager/*,未接线部署对该
// 前缀的回答由 BuildMux 的 /api/v1 兜底(handleAPIV1NotFound typed 404)
// 承担——管理 API 的缺席仍是 typed JSON,不落 SPA HTML。

// managerProxyDialBudget 是代理对 Manager 的 TCP 拨号窗(naslo-la9x 改名:
// 旧名 managerProxyDialTimeout 曾把这份预算误赋给 ResponseHeaderTimeout
// ——那个旋钮约束的是请求写完后等待响应头的全部服务端处理时间,于是
// Manager 同步处理 >3s 的管理动作被一律误切)。Manager 与 Core 同宿主
// loopback,拨号瞬时完成,秒级预算只挡拨号挂死,不做产品级超时语义。
const managerProxyDialBudget = 3 * time.Second

// managerProxyResponseHeaderBudget 是读面(GET/HEAD/OPTIONS)等待 Manager
// 响应头的上限(挂死防护,不是产品级超时语义)。量级依据(naslo-la9x):
// Manager 同步管理动作可远超拨号窗——应用安装含镜像拉取同步走本代理、
// SMB 收敛类动作的出射预算 smbAccountsCallTimeout=60s
// (servicecredentials.go);Manager 侧 HTTP 服务刻意不设 WriteTimeout
// (cmd/nas-manager/main.go:长动作自持生命周期),超时兜底只能落在代理。
// 180s = 60s 同档的 3 倍余量(≥票面 120s 档):覆盖慢链路镜像拉取,同时
// 给挂死的 Manager 一个有界上限。var 是测试缝(注入短预算钉应答,不真等
// 180s)。
var managerProxyResponseHeaderBudget = 180 * time.Second

// managerProxyOperationHeaderBudget 是操作面(unsafe 方法:POST/PUT/
// PATCH/DELETE,与 api.CSRFMiddleware 的 csrfUnsafeMethods 同词)等待
// Manager 响应头的上限(naslo-0umt 长链预算裁决:维持同步链,操作类动
// 作给更宽的应答头预算)。真盘冗余创建链(md/lvm/zfs mirror)单链
// 30-60s+,整链跨盘可到分钟级;读面的 180s 档对慢盘上的整链不宽数——
// 预算耗尽的应答虽已是 UNCERTAIN 语境,但客户端仍要经观察面收口,更宽
// 的预算让「代理先放弃」尽量少发生。600s = 分钟级链的 3 倍余量;仍是同
// 一个 ResponseHeaderTimeout 旋钮按请求类取值,不是第二套超时系统。var
// 是测试缝。
var managerProxyOperationHeaderBudget = 600 * time.Second

// swapManagerProxyResponseHeaderBudgetForTest 临时改写读面响应头预算,返
// 回恢复函数(测试缝;swapManagerProbeTTLForTest 同款)。
func swapManagerProxyResponseHeaderBudgetForTest(d time.Duration) func() {
	prev := managerProxyResponseHeaderBudget
	managerProxyResponseHeaderBudget = d
	return func() { managerProxyResponseHeaderBudget = prev }
}

// swapManagerProxyOperationHeaderBudgetForTest 临时改写操作面响应头预算,
// 返回恢复函数(测试缝)。
func swapManagerProxyOperationHeaderBudgetForTest(d time.Duration) func() {
	prev := managerProxyOperationHeaderBudget
	managerProxyOperationHeaderBudget = d
	return func() { managerProxyOperationHeaderBudget = prev }
}

// managerProxyUnsafeMethods 是操作类方法集合(与 csrfUnsafeMethods 同词
// ——同一「会改状态」的请求类):它们经代理派发到 Manager 后可能产生
// 不可自动回滚的副作用,超时语境按已派发未证明处理。
var managerProxyUnsafeMethods = map[string]bool{
	http.MethodPost:   true,
	http.MethodPut:    true,
	http.MethodPatch:  true,
	http.MethodDelete: true,
}

// newManagerProxyTransport 构造一份代理出站 transport:拨号预算恒定,响
// 应头预算按面取值(读面/操作面两份实例,同一旋钮两档值——避免逐请求改
// 写共享 transport 字段的数据竞争)。
func newManagerProxyTransport(headerBudget time.Duration) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	// 拨号预算落 DialContext 的真拨号窗(naslo-la9x:此前误赋给
	// ResponseHeaderTimeout,把 >3s 的同步管理动作误切成不可达)。
	t.DialContext = (&net.Dialer{
		Timeout:   managerProxyDialBudget,
		KeepAlive: 30 * time.Second,
	}).DialContext
	t.ResponseHeaderTimeout = headerBudget
	return t
}

// managerProxyRoundTripper 按请求类选择出站 transport:unsafe 方法走操作
// 面预算,其余走读面预算(预算值见上两常量注)。
type managerProxyRoundTripper struct {
	read, operation http.RoundTripper
}

func (t *managerProxyRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	if managerProxyUnsafeMethods[r.Method] {
		return t.operation.RoundTrip(r)
	}
	return t.read.RoundTrip(r)
}

// newManagerProxy 构造 /manager/* 的反向代理(会话门 + 管理角色门 + 头
// 卫生 + 前缀剥除转发)。sessions/db 必填(门的事实源)。
func newManagerProxy(wiring *ManagerProxyWiring, resolve api.SessionResolver, roleOf func(ctx context.Context, uid string) (string, bool, error), now func() time.Time) http.Handler {
	transport := &managerProxyRoundTripper{
		read:      newManagerProxyTransport(managerProxyResponseHeaderBudget),
		operation: newManagerProxyTransport(managerProxyOperationHeaderBudget),
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			// 管理段剥除:/api/v1/manager/storage/spaces → Manager
			// /api/v1/storage/spaces(Manager 复用既有路径零改写;剥除后
			// 恒以 /api/v1 补头——精确挂载路径折到 /api/v1 根)。
			pr.Out.URL.Scheme = wiring.BaseURL.Scheme
			pr.Out.URL.Host = wiring.BaseURL.Host
			rest := strings.TrimPrefix(pr.In.URL.Path, managerProxyPathPrefix)
			switch {
			case rest == "":
				pr.Out.URL.Path = "/api/v1"
			case strings.HasPrefix(rest, "/"):
				pr.Out.URL.Path = "/api/v1" + rest
			default:
				pr.Out.URL.Path = "/api/v1/" + rest
			}
			// 头卫生:客户端携带的一切 X-Naslo-* 与 Cookie 都不出 Core;
			// 身份事实只经下面重新注入的值流动。
			for name := range pr.Out.Header {
				if strings.HasPrefix(name, managerIdentityHeaderPrefix) {
					pr.Out.Header.Del(name)
				}
			}
			pr.Out.Header.Del("Cookie")
			// 注入经核实的身份(actor 由门解析,闭包内拿到;Rewrite 里重读
			// 是零成本的——actor 已在请求 ctx)。
			actor := managerActorFromContext(pr.In.Context())
			pr.Out.Header.Set(ManagerServiceTokenHeader, wiring.Token)
			pr.Out.Header.Set(ManagerActorUIDHeader, actor.UID)
			pr.Out.Header.Set(ManagerActorRoleHeader, actor.Role)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// 客户端放弃 ≠ Manager 不可达(naslo-0umt):断连/服务关停取
			// 消在飞请求的 ctx,出站请求随之中止,但已派发的动作 Manager
			// 可能仍在处理并结算(孤儿链意图保留)。context.Canceled 不实
			// 现 net.Error,会漏过下面的 Timeout() 分支——命运未知仍是
			// UNCERTAIN(TIMEOUT)语境,不可达词只留给真连接拒绝。api 轮
			// 审查钉过该行为,保持不动。
			if errors.Is(err, context.Canceled) {
				log.Printf("contentd manager proxy: %s %s abandoned (client went away; the manager may still be processing): %v", r.Method, r.URL.Path, err)
				writeManagerProxyError(w, errs.E(errs.CodeTimeout,
					"manager: the request was abandoned before the NAS manager answered (it may still be processing; check the resulting state before resubmitting)",
					"method", r.Method, "path", r.URL.Path))
				return
			}
			// 超时 ≠ 不可达(naslo-la9x/0umt):拨号或响应头超时被放弃时,
			// 按派发事实分腿折叠(见 answerManagerProxyTimeout)。其余传输
			// 失败(连接拒绝/在途断连)同样按派发证据分腿折叠,不是一律
			// 不可达(naslo-snpdg;不吞、不猜、不 404)。
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				answerManagerProxyTimeout(w, r, err)
				return
			}
			answerManagerProxyTransportFailure(w, r, err)
		},
		Transport: transport,
	}
	// 进程协调命名空间不出代理(naslo-lnddf):剥除管理前缀后 rest 落在
	// /service 子树的请求在本面 typed 404——对浏览器而言与未接线同形
	// (路由缺席,不以 Manager 的应答伪装存在);上游(Manager)观察不
	// 到任何此类请求。
	proxied := refuseManagerCoordinationNamespace(rp)
	gate := &managerProxyGate{resolve: resolve, roleOf: roleOf, now: now, next: proxied}
	return api.CSRFMiddleware(gate)
}

// answerManagerProxyTimeout 把一次 net.Error.Timeout() 形态的代理放弃折叠
// 成应答。折叠按「是否已派发」的事实分腿,不是一律不可达(naslo-0umt):
//
//   - 拨号超时(*net.OpError{Op:"dial"}):TCP 连接未建立,请求字节从未
//     出 Core——Manager 侧没有任何已派发动作,重试安全,维持 TIMEOUT
//     (504)与「未派发」文案。
//   - 响应头预算耗尽(其余 Timeout() 形态):请求已完整写出、Manager 正
//     在处理——副作用可能已落地,命运未知。操作类方法(unsafe)答 typed
//     UNCERTAIN(errs.CodeOperationUncertain,Uncertain 类 = poll, never
//     re-dispatch),文案携带「效果可能已落地,先经管理面/Manager 观察
//     结果再决定」的收口语义;读面(GET/HEAD/OPTIONS)无副作用,维持
//     TIMEOUT(504)——读重试安全,结果不明语义不适用。
//
// 形态判别依据 stdlib:响应头超时是 http.timeoutError(Timeout()=true,
// 无 OpError 包裹,transport.go errTimeout);拨号失败恒为 *net.OpError
// (net.Dialer 契约)。https 接线下的 TLS 握手超时(tlsHandshakeTimeoutError,
// 同样无 OpError)是派发前失败,会落入操作腿——loopback http 部署
// (§1.1,TLS 终止在 Core)到不了该形态;真到时 UNCERTAIN 是保守侧的
// 多答(先观察),不产生二次效应风险。
func answerManagerProxyTimeout(w http.ResponseWriter, r *http.Request, err error) {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		log.Printf("contentd manager proxy: %s %s dial timed out (the request was not dispatched): %v", r.Method, r.URL.Path, err)
		writeManagerProxyError(w, errs.E(errs.CodeTimeout,
			"manager: the dial to the NAS manager timed out (the request was not dispatched; nothing was started on the manager)",
			"method", r.Method, "path", r.URL.Path))
		return
	}
	if managerProxyUnsafeMethods[r.Method] {
		log.Printf("contentd manager proxy: %s %s operation budget exhausted (the manager may still be processing; the effect may have landed): %v", r.Method, r.URL.Path, err)
		writeManagerProxyError(w, errs.E(errs.CodeOperationUncertain,
			"manager: the NAS manager did not answer within the proxy budget (the effect may have landed; observe the resulting state through the management surface or the manager before resubmitting)",
			"method", r.Method, "path", r.URL.Path))
		return
	}
	log.Printf("contentd manager proxy: %s %s timed out: %v", r.Method, r.URL.Path, err)
	writeManagerProxyError(w, errs.E(errs.CodeTimeout,
		"manager: the NAS manager did not answer in time (it may still be processing; check the resulting state before resubmitting)",
		"method", r.Method, "path", r.URL.Path))
}

// answerManagerProxyTransportFailure 把非超时、非客户端放弃的出站传输失败
// 折叠成应答。折叠按「请求字节是否已出 Core」的派发证据分腿,不是一律不可
// 达(naslo-snpdg——adafcd9 的 Timeout 腿同裁决的连接重置/EOF 形态):
//
//   - 已派发后连接断开(EOF/在途 reset/写破,判别见
//     managerProxyConnectionBrokeAfterDispatch):Manager 进程重启/被杀的
//     典型形态——请求字节已被 Manager 收到,效果可能已落地、命运未知。
//     操作类方法(unsafe)答 typed OPERATION_UNCERTAIN(与 adafcd9 预算耗
//     尽腿同词:Uncertain 类 = poll, never re-dispatch),文案携带「效果
//     可能已落地,经理面/操作面观察收口」;读面(GET/HEAD/OPTIONS)无副
//     作用,维持 SERVER_BUSY——读可安全重试,结果不明语义不适用(裁决记
//     录:维持现状只动 unsafe 方法腿,与 adafcd9 的方法分类一致)。
//   - 其余形态(连接拒绝等):维持 SERVER_BUSY(503)不可达词——「未派
//     发」语境下诚实;errServerClosedIdle(死闲连接)也落此腿,维持现状。
func answerManagerProxyTransportFailure(w http.ResponseWriter, r *http.Request, err error) {
	if managerProxyUnsafeMethods[r.Method] && managerProxyConnectionBrokeAfterDispatch(err) {
		log.Printf("contentd manager proxy: %s %s dispatched operation lost its connection (the manager may have processed it; the effect may have landed): %v", r.Method, r.URL.Path, err)
		writeManagerProxyError(w, errs.E(errs.CodeOperationUncertain,
			"manager: the connection to the NAS manager broke while the request was in flight (the effect may have landed; observe the resulting state through the management surface or the manager before resubmitting)",
			"method", r.Method, "path", r.URL.Path))
		return
	}
	log.Printf("contentd manager proxy: %s %s unreachable: %v", r.Method, r.URL.Path, err)
	writeManagerProxyError(w, errs.E(errs.CodeServerBusy,
		"manager: the NAS manager is unreachable (it may be stopped; core content services are unaffected)",
		"method", r.Method, "path", r.URL.Path))
}

// managerProxyConnectionBrokeAfterDispatch 判别「请求字节已出 Core、连接
// 随后断开」的错误形态(naslo-snpdg 判别依据:Go http client 的错误形状,
// 实测钉于 TestManagerProxyDispatchedOperationConnectionBrokeAnswers
// Uncertain):
//
//   - 裸 io.EOF / io.ErrUnexpectedEOF:远端在读完请求后关闭连接不回包——
//     Manager 进程重启/被杀的干净关闭形态(请求字节已完整写出 = 已派发;
//     stdlib 在 Transport.roundTrip 出口剥掉 transportReadFromServerError
//     包装,裸 EOF 直达 ErrorHandler)。
//   - *net.OpError{Op 非 "dial"}(典型 Op:"read" 包 ECONNRESET、Op:"write"
//     包 EPIPE):连接已建立(拨号已成功)后在途被重置/写破——请求至少
//     处于在途。write 形态的零写/半写从外部不可区分(stdlib 的
//     nothingWrittenError 包装同样在出口被剥),按保守侧折叠:UNCERTAIN
//     的多余一次观察无害,SERVER_BUSY 的盲重发有害(部分写出时有二次效
//     应风险)。
//
// 拨号腿(Op:"dial",典型 ECONNREFUSED)恒不在列:连接未建立、请求字节
// 从未出 Core,是「未派发」的可观察事实,SERVER_BUSY 不可达词诚实。
func managerProxyConnectionBrokeAfterDispatch(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op != "dial" {
		return true
	}
	return false
}

// refuseManagerCoordinationNamespace 拦下进程协调命名空间(/service 与
// /service/**):这些腿在 Manager 侧零授权(设计前提见上常量注),不能
// 对经代理抵达的终端用户请求应答。
func refuseManagerCoordinationNamespace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, managerProxyPathPrefix)
		if rest == managerCoordinationNamespaceSegment ||
			strings.HasPrefix(rest, managerCoordinationNamespaceSegment+"/") {
			writeManagerProxyError(w, errs.E(errs.CodeNotFound,
				"manager: the process coordination namespace is not part of the user-facing management plane",
				"path", r.URL.Path))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeManagerProxyError 渲染 typed 错误信封(contentcore 不能用 api 包的
// 私有 writeJSON;信封形状与 internal/api/respond.go 同形)。
func writeManagerProxyError(w http.ResponseWriter, e *errs.Error) {
	data, err := jsonx.CanonicalJSON(e.Envelope())
	if err != nil {
		http.Error(w, `{"error":{"code":"INTERNAL","message":"response encoding failed"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Code.HTTPStatus())
	_, _ = w.Write(data)
}

// managerActor 是门核验后的主体事实(注入腿的数据形状)。
type managerActor struct {
	UID  string
	Role string
}

type managerActorContextKey struct{}

// managerActorFromContext 读门解析的主体(门后恒在场;缺席是装配 bug,
// 拒绝而不是空主体继续)。
func managerActorFromContext(ctx context.Context) managerActor {
	actor, _ := ctx.Value(managerActorContextKey{}).(managerActor)
	return actor
}

// managerProxyGate 是代理面的共享门:会话解析(401)→ 管理角色(403)→
// 主体进 ctx 交 Rewrite 注入。次序即语义(admin_gate_test 全族钉测的次
// 序:先认证后授权)。
//
// 一刀切裁决记录(naslo-ptcm B):整个 /api/v1/manager/* 统一收 admin,
// 不按路径白名单放行 t80 家族的「登录会话可读」Manager 读面(应用详情/
// Compose/runtime/日志/目录与源列表)。更严方向;当前 UI 只给 admin 管理
// 导航,普通用户零体验损失。依据 §1.1 逐字「Core 逐请求验证用户会话与
// 管理角色」字面执行;若未来要放行读面(普通用户可读 Manager 观察事实),
// 须重裁——不是本文件的自由裁量。
type managerProxyGate struct {
	resolve api.SessionResolver
	roleOf  func(ctx context.Context, uid string) (string, bool, error)
	now     func() time.Time
	next    http.Handler
}

func (g *managerProxyGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(api.SessionCookieName)
	if err != nil || c.Value == "" {
		writeManagerProxyError(w, errs.E(errs.CodeUnauthorized, "manager: session required"))
		return
	}
	p, err := g.resolve.ResolveSession(c.Value, g.now())
	if err != nil {
		var typed *errs.Error
		if errors.As(err, &typed) {
			writeManagerProxyError(w, typed)
			return
		}
		writeManagerProxyError(w, errs.E(errs.CodeUnauthorized,
			"manager: session could not be resolved"))
		return
	}
	role, ok, err := g.roleOf(r.Context(), p.UID)
	if err != nil {
		var typed *errs.Error
		if errors.As(err, &typed) {
			writeManagerProxyError(w, typed)
			return
		}
		writeManagerProxyError(w, errs.E(errs.CodeInternal,
			"manager: the role authority could not be read"))
		return
	}
	if !ok || role != identity.RoleAdmin {
		writeManagerProxyError(w, errs.E(errs.CodePermissionDenied,
			"manager: the NAS management plane requires the admin role", "principal", p.UID))
		return
	}
	ctx := context.WithValue(r.Context(), managerActorContextKey{}, managerActor{UID: p.UID, Role: role})
	g.next.ServeHTTP(w, r.WithContext(ctx))
}

// --- capabilities 的 manager 探测腿 ------------------------------------------

// managerProbeTTL 是探活结果的短缓存窗:逐请求拨号没有收益,逐请求拨号
// 也撑不住 UI 轮询;3s 让「Manager 停了」在 capabilities 面上有界可见。
// var 是测试缝(缩窗钉缓存翻转,不真等 3s)。
var managerProbeTTL = 3 * time.Second

// swapManagerProbeTTLForTest 临时改写探活缓存窗,返回恢复函数(测试缝)。
func swapManagerProbeTTLForTest(d time.Duration) func() {
	prev := managerProbeTTL
	managerProbeTTL = d
	return func() { managerProbeTTL = prev }
}

// managerProbeTimeout 是单次 /healthz 探测的预算(短:探测失败即答不可
// 用,不拖整个 capabilities 面)。
const managerProbeTimeout = 1200 * time.Millisecond

// managerHealthProbe 是 capabilities 的 manager.available 探针(带短 TTL
// 缓存)。探测失败(拨号错/超时/非 200)→ (false, nil):不可达是回答,
// 不是错误——capabilities 的其余模块照常呈现(探针错误上抛会让整份清
// 单 fail-closed,那是对「证据通道坏」的语义,不是「上游停机」)。
type managerHealthProbe struct {
	baseURL url.URL
	client  *http.Client

	mu        sync.Mutex
	cachedAt  time.Time
	cachedOK  bool
	hasCached bool
	timeNow   func() time.Time
}

func newManagerHealthProbe(wiring *ManagerProxyWiring) *managerHealthProbe {
	return &managerHealthProbe{
		baseURL: *wiring.BaseURL,
		client:  &http.Client{Timeout: managerProbeTimeout},
		timeNow: time.Now,
	}
}

func (p *managerHealthProbe) probeAvailable(ctx context.Context) (bool, error) {
	p.mu.Lock()
	if p.hasCached && p.timeNow().Sub(p.cachedAt) < managerProbeTTL {
		ok := p.cachedOK
		p.mu.Unlock()
		return ok, nil
	}
	p.mu.Unlock()

	probeURL := p.baseURL.JoinPath("/healthz")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL.String(), nil)
	if err != nil {
		return false, nil
	}
	resp, err := p.client.Do(req)
	if err != nil {
		p.store(false)
		return false, nil
	}
	defer func() { _ = resp.Body.Close() }()
	// 探活只认 200;body 不读(healthz 是常量体,.Manager 侧免令牌)。
	ok := resp.StatusCode == http.StatusOK
	p.store(ok)
	return ok, nil
}

func (p *managerHealthProbe) store(ok bool) {
	p.mu.Lock()
	p.cachedOK, p.cachedAt, p.hasCached = ok, p.timeNow(), true
	p.mu.Unlock()
}
