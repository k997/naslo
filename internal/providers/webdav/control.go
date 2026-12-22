package webdav

// WebDAV 服务控制(naslo-0t4.4;docs/architecture.md §5.2;管线形状照 smb
// control.go 裁剪:docs/lessons/config-mutation.md §1/§4/§6)。
//
// 形态裁决(§5.2 逐字「WebDAV 使用专用协议后端……不因此引入 Core
// reverse proxy」;票面「自研或反代」):管理对象是进程内一代 serving
// plan(Server,server.go)。binding 启停 = 一代 plan 的装载与退场
// (Apply/Stop);没有外部服务进程、没有配置文件中介——渲染产物就是
// 装载物本身,digest 是确认基线(§3.2)锚。
//
// 实例参数化:plan 自带端点(RenderInput.Endpoint),Spec 无对应物——
// smb 的 ConfigPath/LogBase/端口钉在这里没有宿主进程载体,如实缺省,
// 不发明空壳结构。
//
// 三态裁决词汇(§4 服务控制):serving / provably-dead / unknown。
//
// 与 smb/nfs 的证据差异(裁剪说明,钉死):本形态没有子进程,装载腿
// 没有可杀性——「结局不明」的唯一来源是观察面本身(HTTP 探测不可判
// 定)。因此 Apply 的 unknown 臂 = 观察面 Unknown;装载腿总是可判定
// (bind 失败是确证失败)。观察不重放(SH-19)照旧:unknown 回执只
// 重观察,绝不重发动词。
//
// stop 的完成证明 = 端口重观察(HOST-010:close 返回不是证明,枚举
// 才是);进程内 Serve 循环退出(done 关闭)是直接内部证据,端口探测
// 是外部佐证——两者相悖时以直接证据裁决并如实记录相悖(诚实归属,
// 不把第三方监听者应答成本 binding)。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"syscall"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// --- 回执形状(照 smb control.go 三值合同裁剪) --------------------------

// ControlState 是控制动词回执的三态裁决(§4 服务控制词汇)。
type ControlState string

const (
	// StateServing:变更证据链全正(代际自证 + 协议面逐 mount 应答且写
	// 轴与 plan 一致 + 装载 plan 重发射全等)。
	StateServing ControlState = "serving"
	// StateProvablyDead:变更确证未生效(bind 确证失败/协议面确证缺席/
	// 代际身份确证相悖)。
	StateProvablyDead ControlState = "provably-dead"
	// StateUnknown:结局不可观察。调用方只重观察,永不重放动词(SH-19)。
	StateUnknown ControlState = "unknown"
)

// ApplyReceipt 是 Apply 的三值回执。LoadKnown 在本形态恒真(装载腿无子
// 进程,bind 成败即可判定;字段为回执形状与 smb/nfs 同构而留——三值
// 合同的消费者不必为 Provider 形态差异改读取逻辑)。Err 非 nil ⇔ 存在
// 已观察的确定性失败腿;观察驱动的 provably-dead 不设 Err——逐轴成因在
// Observation 里,比任何单码更富。
type ApplyReceipt struct {
	State     ControlState `json:"state"`
	LoadKnown bool         `json:"loadKnown"`
	// Addr 是实际绑定的监听地址(未绑定时空串)。
	Addr        string      `json:"addr,omitempty"`
	Observation Observation `json:"observation"`
	Err         error       `json:"-"`
	Detail      string      `json:"detail,omitempty"`
}

// ControlReceipt 是 stop 的三值回执:State=unknown ⇔ 证据不足。Goal 态
// (不服务)落 provably-dead——与 smb 同一词汇方向。
type ControlReceipt struct {
	Verb  string       `json:"verb"` // "stop"
	State ControlState `json:"state"`
	// Port 是完成证明的端口证据(HOST-010;无监听代际可证时缺席)。
	Port   PortProbe `json:"port,omitempty"`
	Err    error     `json:"-"`
	Detail string    `json:"detail,omitempty"`
}

// PortProbe 是一次 TCP 端口证明。
type PortProbe struct {
	Outcome PortOutcome `json:"outcome"`
	Detail  string      `json:"detail,omitempty"`
}

// PortOutcome:已建立连接=有监听者;RST=无监听者(正面负证据);其余
// (超时/不可达/取消)=不可证(unknown)。第三方复用端口的归属歧义在
// Stop 的裁决分支里如实记录。
type PortOutcome string

const (
	PortServing PortOutcome = "serving"
	PortRefused PortOutcome = "refused"
	PortUnknown PortOutcome = "unknown"
)

// --- Control -------------------------------------------------------------

// Control 是一代 serving plan 的控制动词载体(进程内生命周期 + 观察面)。
// 一个 Control 管一个监听面(装配层每 Provider 实例一个);Apply 换代时
// 先让旧代退场再装载新代(同端点互斥是 bind 语义给的硬保证)。
//
// 装配缝(naslo-klu;照 smb 的 passdb 外置纪律,plan 字节零口令物):
//   - Credentials 是 Basic 认证的凭据核验面——plan 携带 mount 时必接线,
//     编译期 typed 拒绝空缝(fail-closed);
//   - Probe 是 L2 协议面探测的凭据(ProbeCredential 合同)——不接线时
//     探测如实 Unknown(不可观察 ≠ 健康),绝不虚标 served。
type Control struct {
	mu   sync.Mutex
	live *Server

	// Credentials 是 Basic 认证的凭据核验面(装配层接线;见 CredentialFace)。
	// 失败节流是合同义务(naslo-s5y20):未携带 PeerCredentialFace 的实现
	// 由 compileGeneration 补一层 ThrottledCredentialFace,装配零改字。
	Credentials CredentialFace
	// Probe 是 L2 协议探测的凭据对(装配层接线;见 ProbeCredential)。
	Probe ProbeCredential

	// compile 是渲染+编译注入缝(生产 = compileGeneration)。
	compile func(in RenderInput, creds CredentialFace) (*Server, error)
	// observe 是三链观察注入缝(nil = 生产真实现;测试脚本化)。
	observe func(ctx context.Context, in RenderInput) (Observation, error)
	// bind 是一代 plan 的装载注入缝(生产 = (*Server).Start;失败恢复腿
	// 钉测脚本化)。
	bind func(*Server) error
	// client 是 L2 HTTP 探测注入缝(生产 = DefaultProbeClient)。
	client *http.Client
	// ProofWindow 是 stop 完成证明的重观察窗口(有界;HOST-010)。
	ProofWindow time.Duration
	// DialTimeout 是单次端口探测预算。
	DialTimeout time.Duration
	// lastInput 是当前 live 代际的渲染输入(换代失败的恢复依据)。§4.3
	// 「保存轻量备份」的进程内形态:本形态没有外部配置文件可备份——备份
	// 就是上一代 plan 本身(渲染产物可由确认基线输入确定性复现;退场但
	// 未销毁的 Server 可再 Start,Start 置 nil 的 ln 由生产 bind 重建)。
	lastInput RenderInput
	now       func() time.Time
}

// NewControl builds the production control face.
func NewControl() *Control {
	return &Control{
		compile:     compileGeneration,
		bind:        (*Server).Start,
		client:      DefaultProbeClient(),
		ProofWindow: 5 * time.Second,
		DialTimeout: time.Second,
		now:         time.Now,
	}
}

// --- Apply ---------------------------------------------------------------

// Apply 是 serving plan 变更的完整管线(config-mutation §1 的进程内形态):
//
//	渲染+编译(纯函数,输入形状 bug 在触任何宿主状态之前 typed 422)
//	→ 旧代退场(如有;优雅,有界,窗口耗尽强制)
//	→ bind + serve
//	→ Observe 三链 → 三态回执
//
// 失败恢复(§4.3,naslo-i2w):新代 bind 确证失败且本次 Apply 为换代让路
// 退掉了旧代时,自动恢复旧代(再 Start)并以重观察验证——观察全正 =
// 恢复已验证;重启失败(典型:端点已被第三方监听者占据 = 外部干扰已
// 确认)或观察不给正面 = 保留实际状态,新旧两代 digest 在 Detail 可见
// (差异可见)。首落盘 bind 失败没有可恢复的前身,维持确证失败回执。
// 恢复不改变本次变更的裁决:回执恒 provably-dead(本次变更确证未生效;
// 恢复的是旧代,不是本次变更)。观察驱动的 provably-dead(新代已装载但
// 效果轴为负,如 mount 根缺失)不恢复——回滚 plan 换不回数据面事实,
// 逐轴成因在 Observation 里如实呈现。
//
// 观察不重放(SH-19):观察面 Unknown 时只观察,绝不重发;观察全正才得
// serving。bind 失败(端口被占/无权限)是确证失败——回执 provably-dead
// 带 Err;若为换代让路已停掉旧代,Detail 如实携带恢复/保留的结局。
//
// 输入形状错误以 (zero, typedErr) 返回;其余结局一律 (receipt, nil)。
func (c *Control) Apply(ctx context.Context, in RenderInput) (ApplyReceipt, error) {
	// 准备:渲染+编译。失败 = 输入形状/装配缝 bug(typed),宿主零触碰。
	srv, err := c.compile(in, c.Credentials)
	if err != nil {
		return ApplyReceipt{}, err
	}
	// 换代:旧代退场(bind 语义要求端口先空)。退场失败不阻断装载
	// 尝试——bind 会给出确凿事实;但代价记入 Detail。
	c.mu.Lock()
	old := c.live
	prevIn := c.lastInput
	c.live = nil
	c.mu.Unlock()
	swapNote := ""
	if old != nil {
		if old.Alive() {
			if serr := old.Stop(ctx); serr != nil {
				swapNote = "; the previous generation had to be force-closed to make room"
			} else {
				swapNote = "; the previous generation was stopped to make room"
			}
		} else {
			swapNote = "; the previous generation's serve loop had already exited"
		}
	}
	// 执行:bind + serve。bind 失败 = 确证失败(不是 unknown)。
	if serr := c.bind(srv); serr != nil {
		r := ApplyReceipt{State: StateProvablyDead, LoadKnown: true,
			Err:    serr,
			Detail: "the new generation failed to bind" + swapNote,
		}
		if old != nil {
			c.restorePreviousGeneration(ctx, old, prevIn, srv, &r)
			r.Addr = old.Addr()
		}
		return r, nil
	}
	c.mu.Lock()
	c.live = srv
	c.lastInput = in
	c.mu.Unlock()
	// 重新观察(尽力而为;观察面失败 = 结局未证,不冒充 serving)。
	addr := srv.Addr()
	obs, oerr := c.Observe(ctx, in)
	if oerr != nil {
		return ApplyReceipt{State: StateUnknown, LoadKnown: true, Addr: addr,
			Detail: "post-start observation failed; the load outcome stays unproven",
			Err:    oerr,
		}, nil
	}
	r := ApplyReceipt{LoadKnown: true, Addr: addr, Observation: obs}
	if swapNote != "" {
		r.Detail = "generation swap: " + trimNote(swapNote)
	}
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		r.State = StateServing
		r.Detail = joinDetail(r.Detail, "the generation is anchored and the protocol face answers with the plan's mounts and axes")
	case storage.AvailabilityUnavailable:
		r.State = StateProvablyDead
	case storage.AvailabilityUnknown:
		r.State = StateUnknown
	default:
		r.State = StateUnknown
	}
	return r, nil
}

// restorePreviousGeneration 是 §4.3 的失败恢复(进程内形态):新代装载
// 确证失败后,重启为本次 Apply 让路退掉的旧代并重观察验证。恢复的读回
// 证据 = 旧代装载体对旧 plan 的观察全正(GenerationLoaded + PlanMatch);
// 重启失败或验证不给正面时保留实际状态并如实记录——新旧两代 digest 进
// Detail(差异可见)。回执 State 由调用方钉死 provably-dead(本次变更
// 确证未生效),本函数只补恢复事实。
func (c *Control) restorePreviousGeneration(ctx context.Context, old *Server, prevIn RenderInput, failed *Server, r *ApplyReceipt) {
	if serr := c.bind(old); serr != nil {
		r.Detail = joinDetail(r.Detail, fmt.Sprintf(
			"restore adjudication (kept-unrestorable): the previous generation (%s) could not be re-listened (%v) — the endpoint is likely held by another listener (external interference confirmed); the actual state is kept, previous %q vs this submission %q",
			old.LoadedDigest(), serr, old.LoadedDigest(), failed.LoadedDigest()))
		return
	}
	c.mu.Lock()
	c.live = old
	c.mu.Unlock()
	obs, oerr := c.Observe(ctx, prevIn)
	switch {
	case oerr != nil:
		r.Detail = joinDetail(r.Detail, fmt.Sprintf(
			"restore adjudication (kept-unverified): the previous generation (%s) was re-listened but the verification observation failed (%v); treat the restore as unverified — re-observe",
			old.LoadedDigest(), oerr))
	case obs.Availability == storage.AvailabilityAvailable:
		r.Detail = joinDetail(r.Detail, fmt.Sprintf(
			"restore adjudication (restored): the previous generation (%s) was re-listened and re-verified — the live plan re-emits the previous bytes; this submission (%s) never served",
			old.LoadedDigest(), failed.LoadedDigest()))
	default:
		r.Detail = joinDetail(r.Detail, fmt.Sprintf(
			"restore adjudication (kept-unverified): the previous generation (%s) was re-listened but the verification observation is not positive (%s); treat the restore as unverified — re-observe",
			old.LoadedDigest(), obs.Availability))
	}
}

// --- Observe / Stop ------------------------------------------------------

// Observe 是独立重观察入口(写后必观察的观察腿;SH-19 的裁定者)。
// 输入形状错误 typed 422 上抛;其余结局进 Observation。
func (c *Control) Observe(ctx context.Context, in RenderInput) (Observation, error) {
	if c.observe != nil {
		return c.observe(ctx, in)
	}
	c.mu.Lock()
	live := c.live
	c.mu.Unlock()
	return Observe(ctx, c.client, liveFaceOf(live), in, c.Probe)
}

// LiveGeneration 返回当前 live 代际的观察面(nil = 本进程没有运行中代际;
// 装配层的基线读回缝,naslo-bv87 装配——preflight 用它核对 live 代际与
// 持久化确认基线是否同一代,与 smb/nfs 读回管理文件字节同一纪律)。
func (c *Control) LiveGeneration() LoadedFace {
	c.mu.Lock()
	live := c.live
	c.mu.Unlock()
	return liveFaceOf(live)
}

// liveFaceOf narrows *Server to the observation seam (nil-safe).
func liveFaceOf(s *Server) LoadedFace {
	if s == nil {
		return nil
	}
	return s
}

// Stop 请求本 Control 的监听面退场。完成证明 = 端口重观察(HOST-010):
// refused → 停成(provably-dead = 目标态);窗口耗尽仍在服务 →
// serving + Err(确证未停);不可判定 → unknown。进程内 Serve 循环退出
// 是直接内部证据:已退出时无论端口探测给出什么,本 binding 都确证不在
// 服务(端口上的应答者不是本 binding——第三方复用如实记录,不冒充)。
// 没有存活代际时目标态直接成立(无端点可证,Detail 说明)。
func (c *Control) Stop(ctx context.Context) (ControlReceipt, error) {
	c.mu.Lock()
	live := c.live
	c.live = nil
	c.mu.Unlock()

	r := ControlReceipt{Verb: "stop"}
	if live == nil {
		r.State = StateProvablyDead
		r.Detail = "no NAS-managed WebDAV generation is live in this process; the goal state (not serving) already holds"
		return r, nil
	}
	addr := live.Addr()
	stopErr := live.Stop(ctx)
	// 等 Serve 循环收尾(有界;Shutdown 先关监听,Serve 退出紧随)。
	if !c.awaitExit(ctx, live) {
		r.Detail = "the serve loop did not exit within the proof window"
	}
	r.Port = c.probePort(ctx, addr)
	switch {
	case !live.Alive():
		switch r.Port.Outcome {
		case PortRefused:
			r.State = StateProvablyDead
			r.Detail = joinDetail(r.Detail, "the serve loop exited and the port proof shows no listener — the stop is proven by re-observation")
		case PortServing:
			r.State = StateProvablyDead
			r.Detail = joinDetail(r.Detail, "the serve loop exited (direct evidence); a listener still answers at the port — that is not this binding (third-party reuse recorded, not attributed)")
		default:
			r.State = StateProvablyDead
			r.Detail = joinDetail(r.Detail, "the serve loop exited (direct evidence); the external port proof could not decide")
		}
	case r.Port.Outcome == PortServing:
		r.State = StateServing
		r.Err = errs.E(errs.CodeInternal,
			"webdav stop: the face still serves after the proof window — the stop did not take effect; re-observe, never blind re-stop",
			"addr", addr)
		r.Detail = joinDetail(r.Detail, "the serve loop is still up and the port answers — the stop did not take effect")
	default:
		r.State = StateUnknown
		r.Detail = joinDetail(r.Detail, "the stop outcome could not be decided within the window — re-observe, never re-send")
	}
	if stopErr != nil {
		r.Detail = joinDetail(r.Detail, "graceful shutdown reported: "+stopErr.Error())
	}
	return r, nil
}

// awaitExit waits (bounded) for the serve loop to exit; false = the window
// is over (or the caller cancelled — the honest end of the wait).
func (c *Control) awaitExit(ctx context.Context, s *Server) bool {
	deadline := c.now().Add(c.ProofWindow)
	for {
		if !s.Alive() {
			return true
		}
		if c.now().After(deadline) {
			return false
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return !s.Alive()
		}
	}
}

// probePort is one TCP completion-proof probe: an established connection =
// a listener (serving); ECONNREFUSED = none (positive negative); everything
// else is undecided (timeouts/unreachable/cancellation never fold into a
// negative verdict).
func (c *Control) probePort(ctx context.Context, addr string) PortProbe {
	if addr == "" {
		return PortProbe{Outcome: PortUnknown, Detail: "no bound address is known; the port proof has no target"}
	}
	d := net.Dialer{Timeout: c.DialTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		conn.Close()
		return PortProbe{Outcome: PortServing,
			Detail: "TCP connection established (a listener accepts at " + addr + ")"}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return PortProbe{Outcome: PortRefused,
			Detail: "connection refused (no listener at " + addr + ")"}
	}
	return PortProbe{Outcome: PortUnknown,
		Detail: fmt.Sprintf("dial %s did not decide: %v", addr, err)}
}

// --- 证据面的辅助 ---------------------------------------------------------

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// trimNote drops the leading "; " from a swap note fragment.
func trimNote(s string) string {
	if len(s) > 2 && s[:2] == "; " {
		return s[2:]
	}
	return s
}
