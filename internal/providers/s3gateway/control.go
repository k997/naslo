package s3gateway

// S3 网关服务控制(naslo-lim.5;docs/architecture.md §5.2;管线形状照 smb/
// webdav control.go 裁剪:docs/lessons/config-mutation.md §1/§4/§6)。
//
// 管理对象是「一代 plan + 一个网关子进程」。binding 启停 = 一代 plan 的
// 装载与退场:
//
//	Apply  = 渲染(纯函数,输入形状 bug 在触任何宿主状态之前 typed 422)
//	         → 落盘 plan(临时文件 + rename;读回 byte 全等才算落定)
//	         → 旧代退场 → 启动新子进程(命令类;凭据只走白名单 env)
//	         → 就绪等待窗(端口出现,有界)→ Observe 三链 → 三态回执
//	Stop   = 子进程退场;完成证明 = 端口重观察(HOST-010:cancel 返回
//	         不是证明,枚举才是)。子进程已退出是直接内部证据,与端口
//	         佐证相悖时以直接证据裁决并如实记录相悖(webdav 同款)。
//
// 三态裁决词汇(§4 服务控制):serving / provably-dead / unknown。观察
// 不重放(SH-19):unknown 回执只重观察,绝不重发动词。
//
// 授权收敛是独立动词(ApplyAuthorization):把每个 binding 的活体
// bucket policy 收敛到 plan 授权行渲染的文档字节(grant 非空 → put,
// grant 空集 → delete——「无策略」是声明的缺席态);收敛后由 Observe
// 的 L2 字节比对证明,本动词自己不结算成功(写后必观察)。
//
// 形态事实:versitygw 前台进程(无 daemon 旗标,实机 help 缺席)——
// 一代 = 一个 executil.Start 长驻子进程;宿主形态由 cmd/nasd 装配
// (容器形态 = 装配的运行方式,竖切测试以测试期注册的 docker 类驱动
// 真容器,start 注入缝是它的合法接线点)。
import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/instance"
)

// --- 回执形状(smb/webdav 三值合同同构)----------------------------------

// ControlState 是控制动词回执的三态裁决(§4 服务控制词汇)。
type ControlState string

const (
	// StateServing:变更证据链全正(子进程存活 + 协议面逐 bucket 应答且
	// 授权与 plan 一致 + 落盘 plan 重发射全等)。
	StateServing ControlState = "serving"
	// StateProvablyDead:变更确证未生效(子进程退出/端口确证缺席/bucket
	// 确证缺席/授权确证相悖)。
	StateProvablyDead ControlState = "provably-dead"
	// StateUnknown:结局不可观察。调用方只重观察,永不重放动词(SH-19)。
	StateUnknown ControlState = "unknown"
)

// ApplyReceipt 是 Apply 的三值回执。Err 非 nil ⇔ 存在已观察的确定性失败
// 腿;观察驱动的 provably-dead 不设 Err——逐轴成因在 Observation 里。
type ApplyReceipt struct {
	State     ControlState `json:"state"`
	LoadKnown bool         `json:"loadKnown"`
	// Addr 是网关 S3 端点 base URL(未启动时空串)。
	Addr        string      `json:"addr,omitempty"`
	Observation Observation `json:"observation"`
	Err         error       `json:"-"`
	Detail      string      `json:"detail,omitempty"`
}

// ControlReceipt 是 stop 的三值回执:State=unknown ⇔ 证据不足。Goal 态
// (不服务)落 provably-dead。
type ControlReceipt struct {
	Verb   string       `json:"verb"` // "stop"
	State  ControlState `json:"state"`
	Port   PortProbe    `json:"port,omitempty"`
	Err    error        `json:"-"`
	Detail string       `json:"detail,omitempty"`
}

// PortProbe 是一次 TCP 端口证明(webdav 同款)。
type PortProbe struct {
	Outcome PortOutcome `json:"outcome"`
	Detail  string      `json:"detail,omitempty"`
}

// PortOutcome:已建立连接=有监听者;RST=无监听者(正面负证据);其余
// =不可证(unknown)。
type PortOutcome string

const (
	PortServing PortOutcome = "serving"
	PortRefused PortOutcome = "refused"
	PortUnknown PortOutcome = "unknown"
)

// GatewayCredentials 是 Apply 的凭据注入(root 凭据对 + 探测凭据)。root
// 凭据只经命令类的白名单 env 进子进程;探测凭据只进观察客户端。两者都
// 不进任何回执/错误文本/plan 字节。
type GatewayCredentials struct {
	RootAccessKey string
	RootSecretKey string
	// Probe 是 L2 协议探测的凭据(通常 = root 凭据;装配显式注入)。
	Probe ProbeCredentials
}

// --- 运行代际 ------------------------------------------------------------

// generation 是一代网关:一个 plan 落盘体 + 一个长驻子进程。实现
// LoadedFace(观察面的自证源)。
type generation struct {
	cancel context.CancelFunc
	stream *executil.Stream

	baseURL    string
	healthPath string
	planDigest string
	planBody   string

	done    chan struct{}
	once    sync.Once
	waitErr error
}

// drain 收敛子进程的 stdout(证据通道零消费;EOF = 子进程退出),随后
// Wait 收尸并记录结局。取消是 Stop 的显式动词,死亡分类以 executil 的
// typed kill 合同为准——控制面只消费「已退出」事实。
func (g *generation) drain() {
	_, _ = io.Copy(io.Discard, g.stream.Stdout)
	_, g.waitErr = g.stream.Wait()
	g.once.Do(func() { close(g.done) })
}

// Alive implements LoadedFace: the child has not exited.
func (g *generation) Alive() bool {
	select {
	case <-g.done:
		return false
	default:
		return true
	}
}

// ExitErr reports the reaped exit classification once the child is done
// (nil while running).
func (g *generation) ExitErr() error {
	<-g.done
	return g.waitErr
}

// PlanDigest implements LoadedFace.
func (g *generation) PlanDigest() string { return g.planDigest }

// PlanBody implements LoadedFace.
func (g *generation) PlanBody() string { return g.planBody }

// Endpoint implements LoadedFace: the gateway S3 base URL.
func (g *generation) Endpoint() string { return g.baseURL }

// HealthPath implements LoadedFace.
func (g *generation) HealthPath() string { return g.healthPath }

// stop cancels the child and waits (bounded) for the exit fact.
func (g *generation) stop(ctx context.Context, window time.Duration) bool {
	g.cancel()
	deadline := time.Now().Add(window)
	for {
		select {
		case <-g.done:
			return true
		default:
		}
		if time.Now().After(deadline) {
			return false
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			select {
			case <-g.done:
				return true
			default:
				return false
			}
		}
	}
}

// --- Control -------------------------------------------------------------

// Control 是一代 serving plan 的控制动词载体。一个 Control 管一个网关
// 子进程与它的落盘 plan(装配层每 Provider 实例一个)。
type Control struct {
	// PlanPath 是落盘 plan 工件路径(装配注入;渲染→落盘→digest 链的
	// 确认基线锚,§3.2)。空 = Apply typed 拒绝(没有基线锚的落盘不成立)。
	PlanPath string
	// ProofWindow 是 stop 完成证明/启动就绪等待的窗口(有界;HOST-010)。
	ProofWindow time.Duration

	mu   sync.Mutex
	live *generation

	// planIO is the filesystem seam for plan publication and its recovery
	// adjudication. Production uses atomic, synced writes; tests script the
	// ambiguous filesystem outcomes that cannot be induced reliably with chmod.
	planIO planFileIO

	// probe 是 L2 探测凭据与外部可达端点(WireProbe 接线;零值 = L2 如实
	// Unknown,不可观察 ≠ 健康)。
	probeBase string
	probe     ProbeCredentials

	// start 是启动注入缝(生产 = startViaClass;竖切测试接线 docker 类)。
	start func(ctx context.Context, planPath string, art Artifact, in RenderInput, creds GatewayCredentials) (*generation, error)
	// observe 是三链观察注入缝(nil = 生产真实现;测试脚本化)。
	observe func(ctx context.Context, in RenderInput, live LoadedFace) (Observation, error)
	// converge 是授权收敛注入缝(装配层注入,WireConvergence;nil = 收敛腿
	// 未接线——声明了 grant 的 plan 在观察面如实落 drifted,诚实缺席,不是
	// 静默成功)。Apply 在子进程就绪之后、最终观察之前调用它:bucket policy
	// 的 put/delete ACK 不是证据(写后必观察),L2 活体策略字节比对才是,
	// 所以收敛必须发生在观察之前;结局永远由随后的观察裁决,交付失败只进
	// Detail。
	converge func(ctx context.Context, in RenderInput, client *Client) error
}

// NewControl builds the production control face.
func NewControl(planPath string) *Control {
	return &Control{
		PlanPath:    planPath,
		ProofWindow: 10 * time.Second,
		start:       startViaClass,
		planIO:      productionPlanFileIO(),
	}
}

// WireProbe 接线观察面的探测凭据与端点(装配层注入;端点可以是外部可达
// 地址——容器映射端口等场景由装配给出,不逼观察面信运行代际的自报)。
func (c *Control) WireProbe(base string, probe ProbeCredentials) {
	c.probeBase = base
	c.probe = probe
}

func (c *Control) validatePlanImpact(in RenderInput) error {
	affected := make([]string, 0, len(in.Buckets)+3)
	for _, b := range in.Buckets {
		affected = append(affected, "bucket "+b.Name)
	}
	affected = append(affected,
		fmt.Sprintf("serving plan (endpoint %s:%d, root %s, region %s)", in.Endpoint.Address, in.Endpoint.Port, in.RootPath, in.Region),
		"the running gateway child (stopped and relaunched by the generation swap)",
		"shared fields (TLS, metadata mode, readonly, bucketlinks)")
	return (instance.Impact{
		InstanceUID: in.InstanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionConfigApply,
		Affected:    affected,
		Reason:      "one apply rewrites the whole serving plan and replaces the running gateway child with a new generation",
	}).Validate()
}

// --- Apply ---------------------------------------------------------------

// Apply 是 serving plan 变更的完整管线(config-mutation §1 的外部进程
// 形态):影响面验证 → 渲染 → 基线重验 → 落盘 → 读回复核 → 换代 → 启动 →
// 就绪 → 观察 → 三态。
//
// 管理入口要求 NAS Admin；本缝验证完整影响面。基线重验(§4.3):expectedPlanDigest 是调用方最后确认的落盘 plan 基线;空 =
// 首落盘(旧 plan 必须不在场);不符 = 外部漂移,typed
// RESOURCE_VERSION_CONFLICT 携带当前观察 digest——拒绝旧提交,重观察后
// 基于新版重提交,绝不静默覆盖。
//
// 观察不重放(SH-19):观察面 Unknown 时只观察,绝不重发;观察全正才得
// serving。旧代退出不明时保留句柄并拒绝启动新代;新代启动/就绪失败
// 只有在端点也被证明无人监听时才结算 provably-dead。
//
// 输入形状错误与影响面/基线拒绝以 (zero, typedErr) 返回(宿主零触碰);
// 其余结局一律 (receipt, nil)。
func (c *Control) Apply(ctx context.Context, in RenderInput, creds GatewayCredentials, expectedPlanDigest string) (ApplyReceipt, error) {
	// 影响面验证:先于渲染与任何落盘/子进程动作(§4.1)。
	if err := c.validatePlanImpact(in); err != nil {
		return ApplyReceipt{}, err
	}
	// 准备:渲染 + 凭据形状 + 基线锚。失败 = 输入形状/装配缝 bug(typed),
	// 宿主零触碰。
	art, err := Render(in)
	if err != nil {
		return ApplyReceipt{}, err
	}
	if creds.RootAccessKey == "" || creds.RootSecretKey == "" {
		return ApplyReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway apply requires the gateway root credential pair (an unadministrable gateway is not a launchable shape)")
	}
	if c.PlanPath == "" {
		return ApplyReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway apply requires the plan artifact path (the confirmation baseline anchor; assembly-injected)")
	}
	// 最新凭据随最新 Apply 进入观察面(探测凭据与 root 凭据一起轮换)。
	c.mu.Lock()
	c.probe = creds.Probe
	c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.PlanPath), 0o755); err != nil {
		return ApplyReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway apply: plan directory: %v", err))
	}
	files := c.planFiles()

	// 基线重验(§4.3):先于任何落盘——漂移拒绝零触碰(旧子进程也不动)。
	var prior []byte
	hasPrior := false
	if current, perr := files.readFile(c.PlanPath); perr == nil {
		prior = current
		hasPrior = true
		observed := digestOfBytes(current)
		if observed != expectedPlanDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q changed outside this submission (expected baseline %q, observed %q); the stale submission is refused — re-observe and resubmit on the current generation", c.PlanPath, baselineOf(expectedPlanDigest), observed),
				"path", c.PlanPath, "observedDigest", observed)
		}
	} else if os.IsNotExist(perr) {
		if expectedPlanDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q is gone since the caller's baseline %q; the stale submission is refused — re-observe and resubmit", c.PlanPath, expectedPlanDigest),
				"path", c.PlanPath, "observedDigest", "")
		}
	} else {
		return ApplyReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway apply: the persisted plan at %q is unreadable (fail closed): %v", c.PlanPath, perr))
	}

	// 备份旧 plan,并读回确认备份工件确实逐字落定。首落盘没有旧字节
	// 可备份;备份腿失败时当前 plan 与服务代都尚未触碰。
	var backup []byte
	if hasPrior {
		if werr := files.writeFile(c.PlanPath+".bak", prior, 0o600); werr != nil {
			return ApplyReceipt{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("s3gateway apply: backup of %q failed; the serving plan was not modified: %v", c.PlanPath, werr))
		}
		back, berr := files.readFile(c.PlanPath + ".bak")
		if berr != nil {
			return ApplyReceipt{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("s3gateway apply: backup of %q could not be read back; the serving plan was not modified: %v", c.PlanPath, berr))
		}
		if !bytes.Equal(back, prior) {
			return ApplyReceipt{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("s3gateway apply: backup of %q did not read back byte-for-byte (expected %q, observed %q); the serving plan was not modified", c.PlanPath, digestOfBytes(prior), digestOfBytes(back)))
		}
		backup = append([]byte(nil), prior...)
	}

	// 备份发布后再核对一次当前 plan,避免把基线检查期间发生的外部写入
	// 覆盖掉。首落盘也必须仍然不存在。
	latest, lerr := files.readFile(c.PlanPath)
	if lerr == nil {
		observed := digestOfBytes(latest)
		if !hasPrior || observed != expectedPlanDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q changed while its backup was being prepared (expected baseline %q, observed %q); the write is refused", c.PlanPath, baselineOf(expectedPlanDigest), observed),
				"path", c.PlanPath, "observedDigest", observed)
		}
	} else if os.IsNotExist(lerr) {
		if hasPrior || expectedPlanDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q disappeared while its backup was being prepared; the write is refused", c.PlanPath),
				"path", c.PlanPath, "observedDigest", "")
		}
	} else {
		return ApplyReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway apply: the persisted plan at %q became unreadable while its backup was being prepared; the write is refused: %v", c.PlanPath, lerr))
	}

	// 落盘:同目录临时文件 + fsync(file) + rename + fsync(dir)。写入或
	// 读回复核失败都按当前实读字节裁决,只在确认仍是本次产物时恢复备份。
	if werr := files.writeFile(c.PlanPath, []byte(art.Body), 0o640); werr != nil {
		return c.planWriteFailure(files, art, backup, hasPrior,
			errs.E(errs.CodeInternal, fmt.Sprintf("s3gateway apply: persist plan failed: %v", werr)),
			"plan publication failed")
	}
	readBack, rerr := files.readFile(c.PlanPath)
	if rerr != nil || !bytes.Equal(readBack, []byte(art.Body)) {
		cause := errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway apply: plan read-back does not reproduce the rendered bytes (read error: %v)", rerr))
		return c.planWriteFailure(files, art, backup, hasPrior, cause,
			"the plan read-back did not reproduce the rendered bytes")
	}

	// 换代:旧代必须先被直接证明退出。停止结果未知时保留旧代句柄并
	// 不启动新代;plan 留在盘上供重观察/恢复,服务结局如实为 unknown。
	c.mu.Lock()
	old := c.live
	c.mu.Unlock()
	swapNote := ""
	if old != nil {
		if !old.stop(ctx, c.ProofWindow) {
			return ApplyReceipt{State: StateUnknown,
				Detail: "the new plan was read-back verified, but the previous generation's exit was not proven; the new generation was not started and the previous generation handle is retained — re-observe, never blind-start"}, nil
		}
		c.mu.Lock()
		if c.live == old {
			c.live = nil
		}
		c.mu.Unlock()
		swapNote = "; the previous generation was stopped to make room"
	}

	// 执行:启动新代(注入缝;生产 = 命令类长驻子进程)。
	gen, serr := c.start(ctx, c.PlanPath, art, in, creds)
	if serr != nil {
		if gen != nil {
			c.mu.Lock()
			c.live = gen
			c.mu.Unlock()
		}
		port := c.probePort(ctx, hostPortOf(baseURLOf(in)))
		state := StateUnknown
		if (gen == nil || !gen.Alive()) && port.Outcome == PortRefused {
			state = StateProvablyDead
		}
		return ApplyReceipt{State: state, LoadKnown: true,
			Err:    serr,
			Detail: "the new gateway generation failed to start" + swapNote + "; endpoint completion proof: " + port.Detail,
		}, nil
	}
	c.mu.Lock()
	c.live = gen
	c.mu.Unlock()

	// 就绪等待窗:网关监听需要亚秒级;立即观察会把启动竞速误读成
	// provably-dead。轮询 TCP 直到可判定或窗口耗尽(有界;子进程中途
	// 退出 = 直接确证失败,携带退出分类)。
	ready := c.awaitReady(ctx, gen)
	if !gen.Alive() {
		port := c.probePort(ctx, hostPortOf(gen.baseURL))
		state := StateUnknown
		if port.Outcome == PortRefused {
			state = StateProvablyDead
		}
		return ApplyReceipt{State: state, LoadKnown: true,
			Addr:   gen.baseURL,
			Err:    fmt.Errorf("s3gateway apply: the gateway child exited during the readiness window: %v", gen.ExitErr()),
			Detail: "the gateway child died before answering during the readiness window" + swapNote + "; endpoint completion proof: " + port.Detail,
		}, nil
	}
	if !ready {
		return ApplyReceipt{State: StateUnknown, LoadKnown: true,
			Addr:   gen.baseURL,
			Detail: "the gateway did not answer within the readiness window; the load outcome stays unproven — re-observe, never re-launch" + swapNote,
		}, nil
	}

	// 授权收敛腿(装配接线;就绪之后、最终观察之前):把每个 binding 的
	// 活体 bucket policy 收敛到 plan 授权行渲染的文档字节。收敛 ACK 不是
	// 证据——交付失败不在此结算结局(写后必观察),Detail 如实携带交付
	// 事实,结局由紧随其后的观察裁决(SH-19:观察是唯一裁定者)。
	convNote := ""
	if c.converge != nil {
		c.mu.Lock()
		probe := c.probe
		probeBase := c.probeBase
		c.mu.Unlock()
		base := probeBase
		if base == "" {
			base = gen.baseURL
		}
		client := NewClient(base, probe.AccessKey, probe.SecretKey, in.Region, probe.TLSInsecure)
		if cerr := c.converge(ctx, in, client); cerr != nil {
			convNote = "authorization convergence delivery failed (" + cerr.Error() + "); the outcome is decided by the re-observation, never by the delivery ack"
		}
	}

	// 重新观察(尽力而为;观察面失败 = 结局未证,不冒充 serving)。
	obs, oerr := c.Observe(ctx, in)
	if oerr != nil {
		return ApplyReceipt{State: StateUnknown, LoadKnown: true, Addr: gen.baseURL,
			Detail: joinDetail("post-start observation failed; the load outcome stays unproven", convNote),
			Err:    oerr,
		}, nil
	}
	r := ApplyReceipt{LoadKnown: true, Addr: gen.baseURL, Observation: obs}
	if swapNote != "" {
		r.Detail = "generation swap: " + trimNote(swapNote)
	}
	r.Detail = joinDetail(r.Detail, convNote)
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		r.State = StateServing
		r.Detail = joinDetail(r.Detail, "the generation is anchored on the persisted plan and the S3 face answers with the plan's buckets and grants")
	case storage.AvailabilityUnavailable:
		r.State = StateProvablyDead
	default:
		r.State = StateUnknown
	}
	return r, nil
}

// awaitReady polls the gateway endpoint until a listener accepts (bounded
// by ProofWindow; ctx cancel = the honest end of the wait). A TLS-declared
// gateway (baseURL scheme https) is ready only after a completed TLS
// handshake on the probe channel's explicit skip-verify semantics — the
// vertical pinned that the listener accepts TCP before the handshake service
// answers, and a bare TCP accept would read as ready too early.
func (c *Control) awaitReady(ctx context.Context, gen *generation) bool {
	deadline := time.Now().Add(c.ProofWindow)
	addr := hostPortOf(gen.baseURL)
	tlsDeclared := strings.HasPrefix(gen.baseURL, "https://")
	for {
		if !gen.Alive() {
			return false
		}
		d := net.Dialer{Timeout: time.Second}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			if !tlsDeclared {
				conn.Close()
				return true
			}
			tconn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
			herr := tconn.HandshakeContext(ctx)
			if herr == nil {
				tconn.Close()
				return true
			}
			tconn.Close()
		}
		if time.Now().After(deadline) {
			return false
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return false
		}
	}
}

// --- 授权收敛 ------------------------------------------------------------

// ApplyAuthorization 把每个 binding 的活体 bucket policy 收敛到 plan 授权
// 行渲染的文档字节。grant 非空 → PutBucketPolicy;grant 空集 →
// DeleteBucketPolicy(「无策略」是声明的缺席态,缺席参数不回填;已缺席
// = 幂等缺席)。收敛自身不结算成功:调用方以 Observe 的 L2 字节比对作
// 写后读证据(本动词的 put/delete ACK 只是「效果已发出」,不是「效果已
// 成立」,§5.2)。
func ApplyAuthorization(ctx context.Context, client *Client, in RenderInput) error {
	for _, b := range in.Buckets {
		grants, err := grantsFace(b.Grants)
		if err != nil {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("bucket %q: %v", b.Name, err), "nameKey", b.Name)
		}
		doc := policyDocument(b.Name, grants)
		if doc == "" {
			if derr := client.DeleteBucketPolicy(ctx, b.Name); derr != nil {
				var s3err *S3Error
				if asS3Error(derr, &s3err) && s3err.Code == "NoSuchBucketPolicy" {
					continue
				}
				return fmt.Errorf("delete policy for bucket %s: %w", b.Name, derr)
			}
			continue
		}
		if perr := client.PutBucketPolicy(ctx, b.Name, doc); perr != nil {
			return fmt.Errorf("put policy for bucket %s: %w", b.Name, perr)
		}
	}
	return nil
}

// --- Observe / Stop ------------------------------------------------------

// Observe 是独立重观察入口(写后必观察的观察腿;SH-19 的裁定者)。
// 输入形状错误 typed 422 上抛;其余结局进 Observation。
func (c *Control) Observe(ctx context.Context, in RenderInput) (Observation, error) {
	c.mu.Lock()
	live := c.live
	probe, probeBase := c.probe, c.probeBase
	c.mu.Unlock()
	if c.observe != nil {
		return c.observe(ctx, in, liveFaceOf(live))
	}
	base := probeBase
	if base == "" && live != nil {
		base = live.Endpoint()
	}
	client := NewClient(base, probe.AccessKey, probe.SecretKey, in.Region, probe.TLSInsecure)
	return Observe(ctx, client, liveFaceOf(live), in, probe)
}

func liveFaceOf(g *generation) LoadedFace {
	if g == nil {
		return nil
	}
	return g
}

// Stop 请求本 Control 的网关子进程退场。完成证明 = 端口重观察(HOST-010):
// refused → 停成(provably-dead = 目标态);窗口耗尽仍在服务 → serving +
// Err(确证未停);不可判定但子进程已退出 → 以直接证据裁决(webdav 同款);
// 没有存活代际时目标态直接成立(Detail 说明)。
func (c *Control) Stop(ctx context.Context) (ControlReceipt, error) {
	c.mu.Lock()
	live := c.live
	c.live = nil
	c.mu.Unlock()

	r := ControlReceipt{Verb: "stop"}
	if live == nil {
		r.State = StateProvablyDead
		r.Detail = "no NAS-managed gateway generation is live in this process; the goal state (not serving) already holds"
		return r, nil
	}
	addr := hostPortOf(live.baseURL)
	exited := live.stop(ctx, c.ProofWindow)
	r.Port = c.probePort(ctx, addr)
	switch {
	case exited:
		switch r.Port.Outcome {
		case PortRefused:
			r.State = StateProvablyDead
			r.Detail = "the gateway child exited and the port proof shows no listener — the stop is proven by re-observation"
		case PortServing:
			r.State = StateProvablyDead
			r.Detail = "the gateway child exited (direct evidence); a listener still answers at the port — that is not this gateway (third-party reuse recorded, not attributed)"
		default:
			r.State = StateProvablyDead
			r.Detail = "the gateway child exited (direct evidence); the external port proof could not decide"
		}
	case r.Port.Outcome == PortServing:
		r.State = StateServing
		r.Err = errs.E(errs.CodeInternal,
			"s3gateway stop: the gateway still serves after the proof window — the stop did not take effect; re-observe, never blind re-stop",
			"addr", addr)
		r.Detail = "the child is still up and the port answers — the stop did not take effect"
	default:
		r.State = StateUnknown
		r.Detail = "the stop outcome could not be decided within the window — re-observe, never re-send"
	}
	return r, nil
}

// probePort is one TCP completion-proof probe(webdav 同款:连接建立 =
// 有监听者;ECONNREFUSED = 无(正面负证据);其余不可判定)。
func (c *Control) probePort(ctx context.Context, addr string) PortProbe {
	if addr == "" {
		return PortProbe{Outcome: PortUnknown, Detail: "no endpoint is known; the port proof has no target"}
	}
	d := net.Dialer{Timeout: time.Second}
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

// --- 生产启动缝 -----------------------------------------------------------

// startViaClass is the production start seam: the pinned command class with
// the minimal explicit environment (root credentials only; never argv).
func startViaClass(ctx context.Context, planPath string, art Artifact, in RenderInput, creds GatewayCredentials) (*generation, error) {
	args, err := GatewayArgs(in)
	if err != nil {
		return nil, err
	}
	// 服务生命不挂在调用方的 Apply ctx 上:显式 Stop 是唯一退场动词。
	gctx, cancel := context.WithCancel(context.Background())
	stream, serr := executil.Start(gctx, ClassGatewayStart, args, []string{
		"ROOT_ACCESS_KEY_ID=" + creds.RootAccessKey,
		"ROOT_SECRET_ACCESS_KEY=" + creds.RootSecretKey,
	})
	if serr != nil {
		cancel()
		return nil, serr
	}
	gen := &generation{
		cancel:     cancel,
		stream:     stream,
		baseURL:    baseURLOf(in),
		healthPath: in.HealthPath,
		planDigest: art.Digest,
		done:       make(chan struct{}),
	}
	// planBody 是基线锚的实读字节(落盘读回,不重渲染);读失败 = 基线
	// 缺失,planBody 留空——观察 L3 如实 Unknown(证据缺失,不编造)。
	if body, rerr := os.ReadFile(planPath); rerr == nil {
		gen.planBody = string(body)
	}
	go gen.drain()
	return gen, nil
}

// baseURLOf renders the gateway S3 base URL from the plan endpoint.
func baseURLOf(in RenderInput) string {
	scheme := "http"
	if in.TLS.CertPath != "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, in.Endpoint.Address, in.Endpoint.Port)
}

// --- 证据面的辅助 ---------------------------------------------------------

// digestOfBytes 是落盘 plan 的 digest(与 observer.digestOf 同一 SHA-256
// hex 编码;基线重验的对照词)。
func digestOfBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// baselineOf 是拒绝文案里的基线呈现:空基线显示为 first-landing 词,
// 不裸显空串。
func baselineOf(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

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

// WireConvergence 接线授权收敛腿(装配层注入;生产 = ApplyAuthorization)。
// nil = 未接线:声明了 grant 的 plan 在观察面如实落 drifted(L2 字节比对),
// 绝不冒充收敛成功。
func (c *Control) WireConvergence(f func(ctx context.Context, in RenderInput, client *Client) error) {
	c.converge = f
}
