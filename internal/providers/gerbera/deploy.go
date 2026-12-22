package gerbera

// deploy.go — 容器生命周期(naslo-lim.7:启停动词;naslo-tp9 引擎方言
// 裁决的落地腿)。deploy = docker run -d(当前 plan 代际的 config/data/
// 内容源挂载);stop = docker rm -f(幂等缺席由调用方结算);state =
// docker inspect(观察轴)。
//
// 闸序(任何容器触碰之前,零触碰拒绝):
//   1. API 入口核验 NAS Admin，实例生命周期不消费 Process scope。
//   2. 引擎方言闸(EngineGate):真 docker 放行;podman 判别 → typed
//      CONTAINER_ENGINE_UNSUPPORTED(latch,确定性事实);探测失败 →
//      typed CONTAINER_RUNTIME_UNAVAILABLE(可能自愈,不 latch)——复用
//      providers/container 的 EngineIdentity 探测(只读消费,不修改)。
//   3. 占用闸(Occupancy.DeployBlock):声明端口被外部监听 = typed
//      RESOURCE_CONFLICT(libupnp 静默漂移端口的实测语义);UDP 1900
//      占用不是冲突(doc.go 实测段)。
//
// 诚实三态:deploy 的结算上限 = 「容器在跑且声明端口上门面已服务
// (face probe)」——写后必观察;docker run 的 exit 0 与容器对象存在都
// 不是结算证据。stop 的结算 = 容器缺席(inspect 404 形状)+ 端口拒绝
// 由下一次观察呈现(HOST-010 同族:完成证明在观察)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/container"
	"naslo/internal/providers/instance"
)

// EngineGate 是引擎方言闸:返回 nil(真 docker)、typed podman 拒绝
// (latch 由探测语义承担)或 typed 探测失败。prober 是执行缝(生产 =
// container.ProbeEngineIdentity;测试脚本化)。
type EngineGate func(ctx context.Context) error

// ProductionEngineGate 是引擎闸的生产形状:经 providers/container 的
// 一次性两腿探测(docker 类由 container 包在 PATH 解析时自注册;本包
// 不重复注册它的类)。
func ProductionEngineGate(ctx context.Context) error {
	id, err := container.ProbeEngineIdentity(ctx, "docker", nil)
	switch id {
	case container.EngineDocker:
		return nil
	case container.EnginePodman:
		// probeEngine 已返回带证据的 typed 拒绝(err 携带 banner/方言
		// 判别的可回查证据);原样透传,不复制词表。
		return err
	default:
		if err != nil {
			return err
		}
		return container.RuntimeUnavailable("container engine identity probe did not answer a latching fact")
	}
}

// ContainerState 是容器轴的观察事实(docker inspect 的投影)。
type ContainerState struct {
	Known    bool   `json:"-"`
	Executed bool   `json:"-"`
	Outcome  string `json:"-"`
	// Status 是 docker 的原生状态词(running/exited/created/…)。
	Status  string `json:"status"`
	Running bool   `json:"running"`
	// Present=false = 按名字找不到容器(未部署/已移除——缺席是事实,
	// 不是错误)。
	Present bool   `json:"present"`
	Detail  string `json:"detail,omitempty"`
}

// DeployReceipt 是 deploy 的三态回执。
type DeployReceipt struct {
	Executed bool   `json:"-"`
	Outcome  string `json:"-"`
	// State:deployed(容器在跑 + 门面已服务)/ unknown(容器对象存在
	// 但门面未证/观察通道失败)。provably-dead 的形状由 ContainerState
	// 如实呈现,不设第四个词。
	State       string         `json:"state"`
	Occupancy   Occupancy      `json:"occupancy"`
	Container   ContainerState `json:"container"`
	Face        *FaceProbe     `json:"face,omitempty"`
	RestartDone bool           `json:"restartDone"`
	Detail      string         `json:"detail,omitempty"`
}

// Lifecycle 是容器生命周期的导出面(装配注入生产形状,测试注入脚本化)。
type Lifecycle interface {
	// Deploy 部署当前 plan 代际的容器并按门面结算。
	Deploy(ctx context.Context, name string, in ConfigInput, paths Paths, dataDir string, port int) (DeployReceipt, error)
	// Stop 移除容器(幂等缺席)。
	Stop(ctx context.Context, name string) (ContainerState, error)
	// State 读容器轴(观察面;缺席是事实不是错误)。
	State(ctx context.Context, name string) (ContainerState, error)
}

// DeployImpact 申报一次部署的影响面(§4.1:ActionProcessStart;容器名/
// 镜像钉版/声明端口如实列全)。仅 NAS Admin 管理，无实例 scope 需求。
func DeployImpact(name string, in ConfigInput) instance.Impact {
	return instance.Impact{
		InstanceUID: in.InstanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionProcessStart,
		Affected: []string{
			"container " + name,
			fmt.Sprintf("the deployed generation (image pin %s, port %d, %d content source(s) mounted read-only)", in.Image, in.Port, len(in.Sources)),
		},
		Reason: "one deploy recreates the container serving the confirmed plan generation",
	}
}

// StopImpact 申报一次停止的影响面(§4.1:ActionProcessStop)。
func StopImpact(name, instanceUID string) instance.Impact {
	return instance.Impact{
		InstanceUID: instanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionProcessStop,
		Affected:    []string{"container " + name},
		Reason:      "one stop removes the container; the managed files are untouched",
	}
}

// runner 是容器命令的执行缝(生产 = executil.Run;测试脚本化)。
type runner func(ctx context.Context, class string, args []string) (executil.Result, error)

// lifecycle 是容器生命周期的命令面；NAS Admin 角色由 API 入口核验。
type lifecycle struct {
	run    runner
	engine EngineGate
}

// Deploy 部署当前 plan 代际的容器并结算:引擎方言闸 → 占用闸
// (self/foreign 分诊)→ 移除同名的旧容器(重建 = 换代的唯一形态,§4.3
// 的实例级串行由装配的 Coordinator 临界区承担)→ 占用复核 → run -d →
// 读回状态 → 门面探测 → 回执。
// configPath/dataDir 是装配的受控路径(deploy argv 的挂载声明)。
//
// 占用闸的 self/foreign 分诊(占用表不归属——容器进程对宿主 ss 不可归
// 属,实测):声明端口已被监听时,持有者最可能是本实例自己的旧容器(重
// 建场景)。容器在跑 → 持有者按 self 处理,先移除再复核(移除后仍被占
// = foreign,typed 拒绝,如实说明旧容器已停);容器缺席/已退出 → 持有
// 者必是 foreign,零触碰 typed 拒绝。UDP 1900 的占用永远只是观察事实
// (协作共存合法且不可区分,结算在门面)。
func (l *lifecycle) Deploy(ctx context.Context, name string, in ConfigInput, paths Paths, dataDir string, port int) (receipt DeployReceipt, resultErr error) {
	var entered bool
	defer func() {
		receipt.Executed = entered
		if !entered {
			return
		}
		if !receipt.Container.Known {
			st, err := l.State(context.WithoutCancel(ctx), name)
			if err == nil {
				receipt.Container = st
			}
		}
		switch {
		case receipt.State == "deployed" && receipt.Container.Known && receipt.Container.Present && receipt.Container.Running && receipt.Face != nil && receipt.Face.Outcome == FaceServed:
			receipt.Outcome = "succeeded"
		case receipt.Container.Known && (!receipt.Container.Present || receipt.Container.Status == "exited" || receipt.Container.Status == "dead"):
			receipt.Outcome = "failed"
		default:
			receipt.Outcome = "uncertain"
		}
	}()
	if err := l.engine(ctx); err != nil {
		return DeployReceipt{}, err
	}
	// 占用闸第一眼:任何容器触碰之前。
	occ, err := ObserveOccupancy(ctx, l.ssRun(), port)
	if err != nil {
		return DeployReceipt{}, err
	}
	if occ.TCPOccupied {
		st, serr := l.State(ctx, name)
		if serr != nil {
			return DeployReceipt{}, fmt.Errorf("gerbera deploy: the declared port is held and the container axis could not be read to attribute the holder: %v", serr)
		}
		if !(st.Present && st.Running) {
			// 容器缺席/已退出:持有者必是外部进程,零触碰拒绝。
			return DeployReceipt{}, occ.DeployBlock()
		}
		// self 分诊:旧容器在跑,持有者按自身处理——先移除再复核。
	}
	runArgs, err := DeployArgs(name, in, paths.ConfigPath, dataDir)
	if err != nil {
		return DeployReceipt{}, err
	}
	// 重建:同名的旧容器先移除(缺席 = 幂等;rm 失败 = 理解不了现状,
	// 不继续)。
	if _, err := l.run(ctx, ClassStop, mustStopArgs(name)); err != nil {
		entered = executionEntered(err)
		var ee *errs.Error
		if !errors.As(err, &ee) || ee.Code != executil.CodeUncertain {
			return DeployReceipt{}, fmt.Errorf("gerbera deploy: remove of the previous container did not answer: %w", err)
		}
		// EXEC_UNCERTAIN:rm 被杀,容器是否存在不明——停在这里重观察,
		// 永不盲重试(部署会在不明状态上叠加第二个副作用)。
		return DeployReceipt{State: "unknown",
			Detail: "the remove of the previous container ended uncertain; re-observe (docker state) before another deploy",
		}, nil
	}
	entered = true
	// The remove acknowledgement is insufficient: prove absence before creating
	// another generation or attributing the remaining listener to a foreign process.
	removedState, observeErr := l.State(ctx, name)
	if observeErr != nil {
		return DeployReceipt{State: "unknown"}, observeErr
	}
	if removedState.Present {
		return DeployReceipt{State: "unknown", Container: removedState}, errs.E(errs.CodeOperationUncertain, "gerbera deploy: the previous container remains after removal; re-observe before another deployment")
	}
	// 占用复核:旧容器已移除,此刻声明端口仍被监听 = foreign(旧容器
	// 的监听随容器消失)。拒绝如实说明旧容器已停——服务的暂时中断是
	// 这次拒绝的已知代价,不是隐瞒面。
	if occ2, oerr := ObserveOccupancy(ctx, l.ssRun(), port); oerr != nil {
		return DeployReceipt{}, oerr
	} else if occ2.TCPOccupied {
		return DeployReceipt{State: "unknown", Occupancy: occ2,
			Detail: "the previous container was removed (its port listener is gone with it) and the declared port is STILL held by a foreign listener; nothing was deployed — free the port or declare another one, then deploy again",
		}, occ2.DeployBlock()
	} else {
		occ = occ2
	}
	if _, err := l.run(ctx, ClassDeploy, runArgs); err != nil {
		var ee *errs.Error
		if errors.As(err, &ee) && ee.Code == executil.CodeUncertain {
			return DeployReceipt{State: "unknown",
				Detail: "the container run ended uncertain (killed mid-spawn); the container may or may not exist — re-observe before another deploy",
			}, nil
		}
		return DeployReceipt{}, fmt.Errorf("gerbera deploy: the run leg failed: %w", err)
	}
	return l.settle(ctx, name, in, port, occ, "the container was created; ")
}

// settle 是 deploy 的写后必观察腿:读回容器状态 + 门面探测(声明端口;
// 有界重试等就绪——容器启动与扫描是秒级,预算覆盖)。
func (l *lifecycle) settle(ctx context.Context, name string, in ConfigInput, port int, occ Occupancy, prefix string) (DeployReceipt, error) {
	// State 词表是 deployed/unknown(deploy.go:81-84);零值 "" 不在词表内
	// ——任何早退路径(观察通道失败等)都必须携带词表内的状态,wire 上
	// 的二分消费者对 "" 行为未定义。
	receipt := DeployReceipt{Occupancy: occ, State: "unknown"}
	deadline := time.Now().Add(45 * time.Second)
	for {
		st, serr := l.State(ctx, name)
		if serr == nil {
			receipt.Container = st
		} else {
			receipt.Detail = joinDetail(receipt.Detail, "container state unreadable: "+serr.Error())
			return receipt, nil
		}
		if st.Present && st.Running {
			face, ferr := ProbeFace(ctx, in.IP, port, in.FriendlyName, mustUDN(in.InstanceUID))
			if ferr != nil {
				return DeployReceipt{}, ferr
			}
			receipt.Face = &face
			switch face.Outcome {
			case FaceServed:
				receipt.State = "deployed"
				receipt.RestartDone = true
				receipt.Detail = prefix + "the container is running and the face serves the declared generation"
				return receipt, nil
			case FaceNotServed:
				// 面未上线的常见形态:SSDP 组播被非协作占用者阻塞
				// (UPNP_E_SOCKET_BIND 重试循环)——后端还在重试,观察
				// 如实呈现,不盲判死亡。
				if time.Now().After(deadline) {
					receipt.State = "unknown"
					receipt.Detail = prefix + "the container is running but the face did not come up within the readiness window: " + face.Detail
					return receipt, nil
				}
				time.Sleep(500 * time.Millisecond)
				continue
			case FaceUnknown:
				if time.Now().After(deadline) {
					receipt.State = "unknown"
					receipt.Detail = prefix + "the container is running but the face could not be probed: " + face.Detail
					return receipt, nil
				}
				time.Sleep(500 * time.Millisecond)
				continue
			}
		}
		if time.Now().After(deadline) || (st.Present && !st.Running) {
			receipt.State = "unknown"
			receipt.Detail = prefix + fmt.Sprintf("the container is present=%v running=%v (status %q); the face was never proven", st.Present, st.Running, st.Status)
			return receipt, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// State 读容器轴(观察面;缺席是事实不是错误)。
func (l *lifecycle) State(ctx context.Context, name string) (ContainerState, error) {
	res, err := l.run(ctx, ClassState, mustStateArgs(name))
	if err != nil {
		var ee *errs.Error
		if errors.As(err, &ee) && ee.Code == executil.CodeClassUnregistered {
			return ContainerState{}, err
		}
		return ContainerState{}, fmt.Errorf("gerbera state: the inspect leg failed: %w", err)
	}
	// inspect 对不存在的容器以非零退出回答(缺席是事实;executil 契约:
	// 被观察的非零退出是 nil-error Result,裁决在调用方语义)。stderr
	// 逐字本机钉死(2026-10-07,docker 29.2.1):「error: no such object:
	// naslo-gerbera-pin-…」——大小写跨 docker 版本漂移(旧版 "Error: No
	// such object"),判读按不区分大小写的固定短语,不按整行。
	if res.ExitCode != 0 {
		if strings.Contains(strings.ToLower(string(res.Stderr)), "no such object") {
			return ContainerState{Known: true, Present: false, Detail: "no container carries the instance name (not deployed or removed)"}, nil
		}
		return ContainerState{}, fmt.Errorf("gerbera state: the inspect leg exited %d: %s",
			res.ExitCode, truncateInspectErr(res.Stderr))
	}
	var raw struct {
		Status   string `json:"Status"`
		Running  bool   `json:"Running"`
		ExitCode int    `json:"ExitCode"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(res.Stdout))), &raw); err != nil {
		return ContainerState{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera state: the inspect answer does not decode: %v", err))
	}
	// inspect 的回答存在 = 容器对象在场(缺席走上面的 "No such object"
	// 臂)。
	return ContainerState{Known: true, Present: true, Status: raw.Status, Running: raw.Running,
		Detail: "exit code " + strconv.Itoa(raw.ExitCode)}, nil
}

// Stop 移除容器(幂等缺席):结算 = 移除后的状态读回(缺席 = 完成;
// 仍在 = 结果不明,绝不结算成功)。
func (l *lifecycle) Stop(ctx context.Context, name string) (state ContainerState, resultErr error) {
	var entered bool
	var terminalFailure bool
	defer func() {
		if entered && !state.Known {
			if st, err := l.State(context.WithoutCancel(ctx), name); err == nil {
				state = st
			}
		}
		state.Executed = entered
		if !entered {
			return
		}
		switch {
		case state.Known && !state.Present:
			state.Outcome = "succeeded"
		case state.Known && state.Present && terminalFailure:
			state.Outcome = "failed"
		default:
			state.Outcome = "uncertain"
		}
	}()
	if err := l.engine(ctx); err != nil {
		return ContainerState{}, err
	}
	result, err := l.run(ctx, ClassStop, mustStopArgs(name))
	if err != nil {
		entered = executionEntered(err)
		var ee *errs.Error
		if errors.As(err, &ee) && ee.Code == executil.CodeUncertain {
			return ContainerState{}, errs.E(errs.CodeOperationUncertain,
				"gerbera stop: the remove leg ended uncertain (killed mid-spawn); re-observe before judging")
		}
		return ContainerState{}, fmt.Errorf("gerbera stop: the remove leg failed: %w", err)
	}
	entered = true
	terminalFailure = result.ExitCode != 0
	st, err := l.State(ctx, name)
	if err != nil {
		return ContainerState{}, err
	}
	if st.Present && terminalFailure {
		return st, errs.E(errs.CodeDependencyBlocked, "gerbera stop: removal exited unsuccessfully and the target remains present")
	}
	if st.Present {
		return st, errs.E(errs.CodeOperationUncertain,
			"gerbera stop: the container is still present after the remove leg answered; the outcome is unknown — re-observe, never re-run blindly")
	}
	return st, nil
}

func (l *lifecycle) ssRun() ssRunner {
	return func(ctx context.Context, args []string) (string, error) {
		res, err := l.run(ctx, ssClassFor(args), args)
		if err != nil {
			return "", err
		}
		return string(res.Stdout), nil
	}
}

// ssClassFor 按 argv 分派 ss 类(与 commands.go 的类形状互钉)。
func ssClassFor(args []string) string {
	if len(args) > 0 && args[0] == "-lunp" {
		return ClassSSUDP
	}
	return ClassSSTCP
}

// truncateInspectErr 是 inspect 失败腿的证据摘录(完整字节是现场)。
func truncateInspectErr(stderr []byte) string {
	s := strings.TrimSpace(string(stderr))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func mustStopArgs(name string) []string {
	args, err := StopArgs(name)
	if err != nil {
		panic(fmt.Sprintf("gerbera: stop args for a name that passed the caller's shape gate cannot fail: %v", err))
	}
	return args
}

func mustStateArgs(name string) []string {
	args, err := StateArgs(name)
	if err != nil {
		panic(fmt.Sprintf("gerbera: state args for a name that passed the caller's shape gate cannot fail: %v", err))
	}
	return args
}

func mustUDN(uid string) string {
	udn, err := UDN(uid)
	if err != nil {
		panic(fmt.Sprintf("gerbera: udn for a registry-minted uid cannot fail: %v", err))
	}
	return udn
}

// NewLifecycle 是装配注入的生产形状(executil 类 + container 引擎探测 +
// classes 未注册的动词在 spawn 前 typed EXEC_CLASS_UNREGISTERED。
func NewLifecycle() Lifecycle {
	return &lifecycle{
		run: func(ctx context.Context, class string, args []string) (executil.Result, error) {
			return executil.Run(ctx, class, args, nil)
		},
		engine: ProductionEngineGate,
	}
}

// instanceUIDOfName 从容器名还原实例 UID(名字 = "naslo-gerbera-" + UID;
// 派生规则的单点在 ContainerName,这里只做逆拆——StopImpact 的申报键)。
func instanceUIDOfName(name string) string {
	return strings.TrimPrefix(name, "naslo-gerbera-")
}

// executionEntered recognizes only executil refusals proven to occur before spawn.
func executionEntered(err error) bool {
	for _, code := range []errs.Code{executil.CodeClassUnregistered, executil.CodeArgvRejected, executil.CodeEnvRejected, executil.CodeStartFailed} {
		if errs.Is(err, code) {
			return false
		}
	}
	return true
}
