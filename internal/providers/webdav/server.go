package webdav

// 进程内 serving face(naslo-0t4.4;docs/architecture.md §5.2)。形态裁决
// 见 doc.go:自研专用协议后端 = golang.org/x/net/webdav 标准(Class 1+2)
// 实现以进程内监听器承载,直接打开宿主文件(协议服务直接打开文件,不经
// nasd 路径检查——§5.2 逐字;数据面边界由 boundedFS 落实,boundary.go)。
//
// 本文件的四个职责:
//
//   - readOnlyFace:只读 mount 的诚实线面。x/net 的 OPTIONS 把 DAV 头
//     钉死为 "1, 2"(Class 2 = locking,写族语义)且 Allow 列满写动词
//     ——只读 mount 直接复用就是线面撒谎。包装层:写族方法
//     (PUT/MKCOL/DELETE/MOVE/COPY/PROPPATCH/LOCK/UNLOCK/POST,渲染器
//     钉死的词汇)在任何文件系统触达之前 403;OPTIONS 自行应答,只
//     宣告 Class 1、只列读动词,且先 Stat(根不在时如实 404,不谎报
//     存在)。
//   - authorizedFace:逐主体授权门(naslo-klu)。Basic 解析 → 凭据核验
//     (CredentialFace,装配层缝)→ 授权行匹配;401 挑战与 403 的语义
//     分配、反枚举的统一挑战形状、「未授权 vs deny」的 wire 同形注释,
//     见 authorizedFace。它是最外层:任何 fs 触达先过认证与授权。
//   - generation/Server:一代 serving plan 的编译与监听生命周期。
//     Render 的产物(digest+body)是这代 plan 的身份,Server 自证它
//     装载的就是这一代(L1/L3 观察腿的证据源);bind/serve/stop 全部
//     进程内,无子进程,无 executil 注册面(与 smb.*/nfs.* 命名空间
//     天然不相交——多协议并存的隔离下限)。
//   - Stop 的诚实边界:Shutdown/close 返回不是证明(HOST-010 同族);
//     serving 与否由观察面(端口/HTTP)裁决,control.go 承担。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// writeMethods 是写族方法的钉死词汇(与 renderer.go MountSpec.ReadOnly 的
// 文档同一张表)。只读面在触达文件系统之前整族 403。
var writeMethods = map[string]bool{
	"PUT": true, "MKCOL": true, "DELETE": true, "MOVE": true, "COPY": true,
	"PROPPATCH": true, "LOCK": true, "UNLOCK": true, "POST": true,
}

// readOnlyAllow 是只读面 OPTIONS/403 响应的 Allow 头(只列读动词;诚实
// 宣告这个面接受什么)。
const readOnlyAllow = "OPTIONS, GET, HEAD, PROPFIND"

// wwwAuthenticateBasic 是 401 挑战头。realm 是常量:realm 里不放 mount 名
// ——认证之前任何 mount 形状都不得泄露(反枚举纪律:未认证响应携带的
// 信息面越小越好)。
const wwwAuthenticateBasic = `Basic realm="naslo", charset="UTF-8"`

// authorizedFace 是逐主体授权门(naslo-klu ③):Basic 解析 → 凭据核验
// (CredentialFace)→ 授权行匹配,包裹 mount 的数据面(只读包装或标准
// handler)。它是最外层:认证与授权在一切文件系统触达之前裁决。
//
// 401 vs 403 的语义分配(RFC 9110 §11.6.1/§11.6.2;反枚举纪律):
//
//   - 401 + WWW-Authenticate: Basic = 认证边界。缺凭据、坏 base64、未知
//     主体、坏口令全部走同一条代码路径、同一挑战形状——用户名/口令探测
//     在这条边界上必须彼此不可区分(否则 Basic 用户名可被枚举)。
//   - 403 = 授权拒绝,只属于已通过认证的主体:DENY 行、NONE 行、无行、
//     或对只读授权行请求写族方法。要看到 403,攻击者必须已持有有效口令
//     ——它不泄露持有效凭据者之外的任何信息。
//
// 「未授权 vs deny」在 wire 上同为 403(webdav 单进程无法在 HTTP 语义里
// 区分三者:DENY/NONE/无行);区分活在 plan 源字节(DENY 行/NONE 行/无行)
// 与产品层四态投影,由 renderer/observer 的 golden 钉测与
// TestVerticalPrincipalAuthorizationFace 钉住——不虚构 wire 级区分。
//
// 失败节流(naslo-s5y20;auththrottle.go)在核验面一侧:本面把 socket 对端
// 交给实现了 PeerCredentialFace 的核验面,节流拒绝与坏口令/未知主体走同一
// 401 出口;本面自己不记账(一个能力一个归属:协议门负责解析与形状,核验面
// 负责凭据事实与其节流)。
type authorizedFace struct {
	inner http.Handler
	// rows 是 AuthzFaceFrom 的产物(每主体一行;渲染器保证无重复)。
	rows  map[string]rights.DisplayPermission
	creds CredentialFace
}

// verify 调核验面:携带 PeerCredentialFace 时走带 peer 的入口(节流键
// 才是真实的 (principal, 来源) 二元组),否则退回 CredentialFace 的最小
// 合同(未节流的实现自行承担合同违反——见 CredentialFace 注释)。
func (f authorizedFace) verify(principal, password, peer string) bool {
	if peerFace, ok := f.creds.(PeerCredentialFace); ok {
		return peerFace.VerifyBasicFromPeer(principal, password, peer)
	}
	return f.creds.VerifyBasic(principal, password)
}

// throttlePeerOf 是请求的 socket 对端(host 部分;RemoteAddr 无端口时
// 原样返回)。永不读 X-Forwarded-For 一类可转发 header:来源事实只有
// socket 对端一个。
func throttlePeerOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (f authorizedFace) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	principal, password, ok := r.BasicAuth()
	// 认证边界:缺凭据/坏形状/未知主体/坏口令/节流拒绝同一出口同一形状
	// (反枚举)。节流入口(naslo-s5y20):核验面携带 PeerCredentialFace
	// 时把 socket 对端一并交给它——失败节流按 principal+peer 记账;对端
	// 只取 RemoteAddr,永不读可转发 header(来源事实只有一个)。
	if !ok || !f.verify(principal, password, throttlePeerOf(r)) {
		w.Header().Set("WWW-Authenticate", wwwAuthenticateBasic)
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	switch f.rows[principal] {
	case rights.DisplayReadWrite:
		// 读写行:放行,写轴由内层裁决(ro 轴上的 RW 行有效权限折叠为
		// RO——readOnlyFace 在触达 fs 之前 403;authz.go 映射语义)。
	case rights.DisplayReadOnly:
		if writeMethods[r.Method] {
			w.Header().Set("Allow", readOnlyAllow)
			http.Error(w, "the principal is not authorized to write", http.StatusForbidden)
			return
		}
	case rights.DisplayDeny, rights.DisplayNone:
		// 显式 deny 与未授权同形 403;区分活在源字节(见类型注释)。
		http.Error(w, "the principal is not authorized on this mount", http.StatusForbidden)
		return
	default:
		// 无行(fail-closed 缺省):已认证但不在这张授权面上。
		http.Error(w, "the principal is not authorized on this mount", http.StatusForbidden)
		return
	}
	f.inner.ServeHTTP(w, r)
}

// readOnlyFace 是只读 mount 的 HTTP 包装:写族 403(先于一切 fs 触达),
// OPTIONS 自行应答(Class 1、读动词;根不在时如实 404),其余转交标准
// handler(GET/HEAD/PROPFIND 的读路径)。
type readOnlyFace struct {
	dav *webdav.Handler
}

func (f readOnlyFace) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "OPTIONS":
		if _, err := f.dav.FileSystem.Stat(r.Context(), "/"); err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Allow", readOnlyAllow)
		// RFC 4918 §10.1:Class 2 = locking。LOCK 在写族词汇里,只读面
		// 拒绝它,所以只宣告 Class 1——线面与执行面一致,不虚标能力。
		w.Header().Set("DAV", "1")
		w.Header().Set("MS-Author-Via", "DAV")
		w.WriteHeader(http.StatusOK)
	case writeMethods[r.Method]:
		w.Header().Set("Allow", readOnlyAllow)
		http.Error(w, "the mount is read-only", http.StatusForbidden)
	default:
		f.dav.ServeHTTP(w, r)
	}
}

// compileGeneration 渲染一代 plan(typed 422 在触任何宿主状态之前)并
// 编译出它的 HTTP 面:每个 mount 一个 boundedFS + 独立 LockSystem 的
// 标准 handler,只读 mount 包 readOnlyFace。mount 之间互不共享
// LockSystem(锁域不跨 mount——锁是写面状态,与目录边界同界)。
//
// 授权面装配(naslo-klu):plan 携带 mount 就必须携带凭据核验缝——
// 渲染器保证每个 mount 都有授权行,而授权行没有核验缝就是无主承诺
// (原则 7:能力不完整就拒绝;fail-closed)。creds 为 nil 且 plan 非空
// 是装配错误,typed 拒绝,不产生半个 Server。
//
// 失败节流(naslo-s5y20)是编译期强制而不是装配礼让:核验缝没有携带
// 按 (principal, peer) 的节流能力时,这里补一层 ThrottledCredentialFace
// ——否则任何装配都能悄悄退回无限 401 的在线爆破面(CredentialFace 合同
// 的实现侧义务,但合同由 Provider 兜底)。已携带的核验面原样使用,不
// 双重包装(双重退避会让同一失败阶梯翻倍)。节流状态归这一代 plan:
// 换代 = 新的攻击状态桶(攻击态不是权威,换代后从零记账是接受的)。
func compileGeneration(in RenderInput, creds CredentialFace) (*Server, error) {
	art, err := Render(in)
	if err != nil {
		return nil, err
	}
	if len(in.Mounts) > 0 && creds == nil {
		return nil, errs.E(errs.CodePreconditionRequired,
			"the plan carries mounts but no credential verifier is wired (Control.Credentials): an authorization face without a credential face must not serve")
	}
	if creds != nil {
		if _, ok := creds.(PeerCredentialFace); !ok {
			creds = NewThrottledCredentialFace(creds)
		}
	}
	mounts := make([]managedMount, 0, len(in.Mounts))
	for _, m := range in.Mounts {
		rows, err := AuthzFaceFrom(m.Access)
		if err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mount %q: %v", m.Name, err), "nameKey", m.Name)
		}
		mounts = append(mounts, managedMount{Name: m.Name, Path: m.Path, ReadOnly: m.ReadOnly, Access: rows})
	}
	sortMounts(mounts)

	mux := http.NewServeMux()
	for _, m := range mounts {
		// 构造期失败接线(naslo-uvhn):mount 根无法钉扎(缺失/symlink/
		// 无权限)或内核无 openat2 → 这一代 plan typed 拒绝,不产出半
		// 个 Server(fail-closed;boundary.go 文件头)。%w 保留 typed
		// 码,装配日志如实携带成因。已构造 mount 的锚 fd 由 *os.File
		// 承载,编译失败后随不可达由 finalizer 收回(见 boundedFS 注释)。
		bfs, err := newBoundedFS(m.Path)
		if err != nil {
			return nil, fmt.Errorf("webdav: mount %q: %w", m.Name, err)
		}
		dav := &webdav.Handler{
			FileSystem: bfs,
			LockSystem: webdav.NewMemLS(),
			Prefix:     "/" + m.Name,
		}
		var face http.Handler = dav
		if m.ReadOnly {
			face = readOnlyFace{dav: dav}
		}
		// 授权门是最外层(naslo-klu ③):认证/授权在任何 fs 触达与只读
		// 线面之前裁决;rows 从 plan 的授权行编译(渲染器保证无重复)。
		rows := make(map[string]rights.DisplayPermission, len(m.Access))
		for _, row := range m.Access {
			rows[row.Principal] = row.Access
		}
		face = authorizedFace{inner: face, rows: rows, creds: creds}
		// 精确段 + 子树两个模式都注册:/"name" 精确命中(strip 后为根),
		// /"name"/ 子树命中;不存在 "/name"→"/name/" 的隐式重定向歧义。
		mux.Handle("/"+m.Name, face)
		mux.Handle("/"+m.Name+"/", face)
	}
	return &Server{
		artifact: art,
		mounts:   mounts,
		endpoint: in.Endpoint,
		handler:  mux,
	}, nil
}

// sortMounts 按 mount 名字节序排(与渲染器的确定性序同一把尺)。
func sortMounts(ms []managedMount) {
	sort.Slice(ms, func(i, j int) bool { return ms[i].Name < ms[j].Name })
}

// --- Server:一代 plan 的监听生命周期 -------------------------------------

// Server 是一代 serving plan 的进程内监听器。它同时是 LoadedFace(观察
// 面的自证源):它装载的 plan 字节与 digest 就是 L1/L3 证据。
type Server struct {
	artifact Artifact
	mounts   []managedMount
	endpoint Endpoint
	handler  http.Handler

	mu   sync.Mutex
	ln   net.Listener
	srv  *http.Server
	done chan struct{} // Serve 循环退出时关闭(内部面的直接观察)
}

// Start 绑定 plan 声明的端点并开始服务。bind 失败(端口被占/无权限)是
// 确证失败(typed),调用方拿到的是确凿事实,不是 unknown。
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return errs.E(errs.CodeInternal, "webdav: this generation is already serving", "endpoint", s.endpointLabel())
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(s.endpoint.Address, strconv.Itoa(s.endpoint.Port)))
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("webdav: bind %s failed: %v", s.endpointLabel(), err),
			"endpoint", s.endpointLabel())
	}
	s.ln = ln
	// http.Server 以局部变量进 goroutine:Stop 并发清空 s.srv 时,
	// Serve 循环持有的引用不受影响(读 s.srv 不加锁是数据竞争)。
	hs := &http.Server{Handler: s.handler, ReadHeaderTimeout: 10 * time.Second}
	s.srv = hs
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		_ = hs.Serve(ln)
	}()
	return nil
}

// Stop 请求优雅停止:先关监听,再等在途请求(有界;窗口耗尽强制关闭)。
// 停止的完成证明不在本方法——返回 nil 只证明停止已投递,证据由观察面
// 产出(control.go 的端口重观察,HOST-010 同族)。
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	if s.ln == nil {
		s.mu.Unlock()
		return nil
	}
	srv := s.srv
	s.ln, s.srv = nil, nil
	s.mu.Unlock()

	if err := srv.Shutdown(ctx); err != nil {
		// 优雅窗口耗尽仍有在途请求:强制关闭剩余连接(数据面一致性由
		// 文件系统原子性兜底;挂起的写请求以对应 HTTP 错误收场)。
		_ = srv.Close()
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("webdav: graceful shutdown did not drain within its window (%v); remaining connections were force-closed", err))
	}
	return nil
}

// Alive 报告 Serve 循环是否仍在(内部面的直接观察;不是协议面证据——
// 协议面证据在 observer.go 的 HTTP 探测)。
func (s *Server) Alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// Addr 返回实际绑定的地址(端口探测与 HTTP 探测的目标);未启动时空串。
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// LoadedDigest / LoadedBody 是这一代 plan 的自证身份(渲染产物原样)。
func (s *Server) LoadedDigest() string { return s.artifact.Digest }
func (s *Server) LoadedBody() string   { return s.artifact.Body }

// Mounts 返回这一代 plan 的 mount 集(观察面的探测清单;确定性序)。
func (s *Server) Mounts() []managedMount {
	out := make([]managedMount, len(s.mounts))
	copy(out, s.mounts)
	return out
}

func (s *Server) endpointLabel() string {
	return net.JoinHostPort(s.endpoint.Address, strconv.Itoa(s.endpoint.Port))
}
