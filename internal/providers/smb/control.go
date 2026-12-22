package smb

// SMB 服务控制(naslo-f7k.3;docs/architecture.md §5.2;docs/lessons/
// config-mutation.md §1/§4/§6;docs/audit/nexora/reports/adapters-a.md:68
// control_real 流程重写)。
//
// 实例参数化 Spec(裁决:宿主/容器实例由用户选择,§5.2:167 + QNA A8——
// 本包不写死"宿主 smbd"):Spec 携带 ConfigPath(实例身份:一个 NAS 管理
// 配置一个实例)、Address/Port(证据面)、LogBase(宿主形态进程钉)。
// 宿主形态经命令类(smb.control.daemon);容器形态留给未来组合。
//
// 三态裁决词汇(§4 服务控制):serving / provably-dead / unknown。
//
// 与 container receipt.go settle 的语义差异(裁剪说明,naslo-f7k.3 简报
// 要求钉死):container 的命令类是幂等收敛型,unknown 臂可以"重驱同腿"
// (重发 converge);SMB 控制动词不是幂等收敛型——reload 重放=重放写入
// (SH-19:apply 结果不明只观察,已 resolve 的行永不重放),start 重发可能
// 双实例,stop 重发无信息。因此本文件 unknown 一律**不重驱命令**,只做
// 有界重观察,由观察裁决成败;观察也裁不动 → unknown 如实回执。
//
// 证据上限(HOST-006 的双向钉死 + naslo-tll1 最终裁决):
//   - reload ACK、配置可解析、端口应答,没有一个是"变更已生效"的证据;
//   - service-normal 的语义上限 = L1 配置验证/写后读回、L2 Apply/reload
//     与 L3 服务状态/SMB2+ NEGOTIATE 全正。L4 声明访问面实连是可选诊断,
//     不阻断 service-normal;ICMP/testparm/摘要/TCP listener 单独均不足以
//     证明协议服务;
//   - 反向同理:reload 确证失败时,即便文件三链全正也不得声称 serving
//     (内存确定还是旧配置)。
//
// stop 的完成证明=端口重观察(HOST-010:exit 0 不是证明,枚举才是)。
//
// 工具缺席=spawn 之前的 typed EXEC_CLASS_UNREGISTERED 预检(既有机制,
// 不造新机制):Apply 在动文件之前、Start/Stop 在投递之前检查类注册,
// 缺工具的宿主上零副作用拒绝。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
)

// Spec 是一个 SMB 实例的控制面(装配注入;宿主形态)。
type Spec struct {
	// Address 是 L1 探测目标(IP 字面量或主机名,ValidatePingAddress)。
	Address string
	// Port 是 SMB 端口(端口证明的 dial 目标)。
	Port int
	// ConfigPath 是本实例的 NAS 管理配置文件绝对路径。渲染器写它,
	// testparm/smbcontrol 读它——实例身份即配置身份。
	ConfigPath string
	// LogBase 是 smbd -l 的日志基名(宿主形态进程钉;Start 必需)。
	LogBase string
}

// Validate pins the input shapes (fail-closed before any spawn/IO).
func (s Spec) Validate() error {
	switch {
	case s.Address == "" && s.Port == 0 && s.ConfigPath == "" && s.LogBase == "":
		return errs.E(errs.CodeSchemaInvalid, "an smb spec requires its instance identity")
	}
	if err := ValidatePingAddress(s.Address); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("smb spec: %v", err), "address", s.Address)
	}
	if s.Port < 1 || s.Port > 65535 {
		return errs.E(errs.CodeSchemaInvalid, "smb spec: port out of range", "port", strconv.Itoa(s.Port))
	}
	if err := configPathArg(s.ConfigPath); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("smb spec: config path: %v", err), "path", s.ConfigPath)
	}
	return nil
}

// --- 回执形状(照 container receipt.go 三值合同裁剪) --------------------

// ControlState 是控制动词回执的三态裁决(§4 服务控制词汇)。
type ControlState string

const (
	// StateServing:必要的 Apply L1-L3 证据全正。可选 L4 访问诊断是否通过
	// 由 ApplyReceipt.Status/Access 表达;serving 不单独声称共享访问已验证。
	StateServing ControlState = "serving"
	// StateProvablyDead:实例确证不在服务(或 Apply:变更确证未生效)。
	// 端口 RST、观察确证负、reload 确证失败都落这里。
	StateProvablyDead ControlState = "provably-dead"
	// StateUnknown:结局不可观察。known=false;调用方只重观察,永不重放
	// 动词(SH-19)。
	StateUnknown ControlState = "unknown"
)

// ApplyStatus 保留配置 Apply 的五态产品结论。ControlState 继续表达
// 服务控制面的三态词汇;两者维度不同。
type ApplyStatus string

const (
	ApplyStatusServiceNormal             ApplyStatus = "applied-service-normal"
	ApplyStatusAccessVerified            ApplyStatus = "applied-access-verified"
	ApplyStatusServiceVerificationFailed ApplyStatus = "applied-service-verification-failed"
	ApplyStatusVerificationIncomplete    ApplyStatus = "applied-verification-incomplete"
	ApplyStatusFailed                    ApplyStatus = "apply-failed"
)

// ApplyReceipt 是 Apply 回执:State=unknown ⇔ Known=false。Err 非 nil
// ⇔ 存在已观察的确定性失败腿(reload 腿的 typed 结局、IO 失败);观察驱动
// 的 provably-dead 不设 Err——逐轴成因在 Observation 里,比任何单码更富。
type ApplyReceipt struct {
	State  ControlState `json:"state"`
	Status ApplyStatus  `json:"status"`
	// ReloadKnown: reload 腿产出了可观察结局(ACK 或确证失败)。ACK 只是
	// serving 判定的必要非充分条件(HOST-006)。
	ReloadKnown bool `json:"reloadKnown"`
	// Observation 是 reload 后的三链证据(尽力而为;观察通道失败时为零值,
	// 成因进 Detail/Err)。
	Observation Observation `json:"observation"`
	// Protocol 是 L3 的必要运行时协议行为证据:真 SMB2+ NEGOTIATE。
	// ICMP/testparm/摘要/TCP listener 单独都不算。
	// 未跑到(前置臂已定案)时为零值。
	Protocol ProtocolResult `json:"protocol"`
	// Access 是 L4 可选的声明访问面诊断。凭据缺失时为 NotRequested,
	// 不影响 L1-L3 的服务结论。
	Access AccessResult `json:"access"`
	Err    error        `json:"-"`
	Detail string       `json:"detail,omitempty"`
}

// ControlReceipt 是 start/stop 的三值回执:State=unknown ⇔ Known=false。
type ControlReceipt struct {
	Verb   string       `json:"verb"` // "start" | "stop"
	State  ControlState `json:"state"`
	Port   PortProbe    `json:"port"` // 完成证明的端口证据(HOST-010)
	Err    error        `json:"-"`
	Detail string       `json:"detail,omitempty"`
}

// PortProbe 是一次 TCP 端口证明(§4:"stop 不是证明,枚举才是"的端口形态)。
type PortProbe struct {
	Outcome PortOutcome `json:"outcome"`
	Detail  string      `json:"detail,omitempty"`
}

// PortOutcome:已建立连接=有监听者(serving);RST=无监听者(refused,
// 正面负证据);其余(超时/不可达/取消)=不可证(unknown)。
// 通配/双栈竞争者的跨族配对探测属未来 prober 移植,不进本票。
type PortOutcome string

const (
	PortServing PortOutcome = "serving"
	PortRefused PortOutcome = "refused"
	PortUnknown PortOutcome = "unknown"
)

// --- 注入缝(测试脚本化;生产默认真实现) --------------------------------

// Control 是服务控制动词的载体;seam 字段与 container.Provider 的注入腿
// 同姿势(生产用 NewControl,测试注入脚本)。
type Control struct {
	// run 是 executil.Run 注入缝。
	run func(ctx context.Context, class string, args, env []string) (executil.Result, error)
	// observeLoaded 是三链观察注入缝(生产 = observeLoaded:读回文件字节
	// → Observe 三链)。
	observeLoaded func(ctx context.Context, spec Spec, in RenderInput) (Observation, error)
	// classRegistered 是工具缺席预检注入缝(生产 = executil.Lookup)。
	classRegistered func(class string) bool
	// readFile 是读取理解/读回复核/恢复裁决注入缝(生产 = os.ReadFile)。
	readFile func(path string) ([]byte, error)
	// writeFile 是备份/原子写/恢复写注入缝(生产 = writeFileAtomic)。
	writeFile func(path string, data []byte) error
	// ProofWindow 是 start/stop 完成证明的重观察窗口(有界;HOST-010)。
	ProofWindow time.Duration
	// DialTimeout 是单次端口探测预算。
	DialTimeout time.Duration
	// negotiate 是 L3 协议行为探测注入缝(naslo-tll1;生产 = Negotiate:
	// 真 SMB2 NEGOTIATE + MS-SMB2 应答裁决;err 仅输入形状非法)。
	negotiate func(ctx context.Context, address string, port int) (ProtocolResult, error)
	// probeShares 是 L4 可选声明访问面诊断注入缝(naslo-tll1;生产 =
	// smbclient inventory/tree-connect + 临时文件写入、读回、删除确认)。
	probeShares func(ctx context.Context, spec Spec, in RenderInput, creds *AccessCredentials) AccessResult
	// parseConfig 是 L2 配置可解析腿的调用缝(生产 = 进程内 testparm;
	// Manager 形态 = helper 以 root 交付——非 root testparm 对 root 属主
	// 六目录报 does not exist,VM 实钉)。
	parseConfig ParseConfigFunc
	now         func() time.Time
}

// NewControl builds the production control face.
func NewControl() *Control {
	c := &Control{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			return executil.Run(ctx, class, args, env)
		},
		observeLoaded:   observeLoaded,
		classRegistered: func(class string) bool { _, ok := executil.Lookup(class); return ok },
		readFile:        os.ReadFile,
		writeFile:       writeFileAtomic,
		negotiate:       Negotiate,
		probeShares:     probeShares,
		parseConfig:     ParseConfigFile,
		ProofWindow:     10 * time.Second,
		DialTimeout:     time.Second,
		now:             time.Now,
	}
	return c
}

// ExecFunc 是效果通道的注入形状(run seam;与 executil.Run 同形)。
type ExecFunc func(ctx context.Context, class string, args, env []string) (executil.Result, error)

// WriteFunc 是受控文件写通道的注入形状(writeFile seam)。
type WriteFunc func(path string, data []byte) error

// NewControlWithEffects 构造 Manager 形态的控制面(naslo-b26o/x3ko 部署
// 拓扑裁决):受管树是 root 属主,配置写腿与消息总线/会话枚举类经注入
// 通道(nas-helper 受控动作)交付;观察通道保持本进程(配置组可读,
// L1/L2/L3 与 SMB2+ 协商零 helper 依赖)。run/writeFile 的路由与拒绝词
// 形由装配层定义——本构造只换缝,不定义策略。
func NewControlWithEffects(run ExecFunc, writeFile WriteFunc, parseConfig ParseConfigFunc) *Control {
	c := NewControl()
	c.run = run
	c.writeFile = writeFile
	if parseConfig != nil {
		c.parseConfig = parseConfig
		c.observeLoaded = func(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
			return observeLoadedVia(ctx, spec, in, parseConfig)
		}
	}
	return c
}

// validateConfigImpact retains the complete affected-resource declaration.
func (c *Control) validateConfigImpact(in RenderInput) error {
	affected := make([]string, 0, len(in.Shares)+1)
	for _, s := range in.Shares {
		affected = append(affected, "share "+s.Name)
	}
	affected = append(affected, "[global] baseline (protocol floor, guest off, listener pin)")
	return (instance.Impact{
		InstanceUID: in.InstanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionConfigApply,
		Affected:    affected,
		Reason:      "the whole managed smb.conf fragment (every share section and the [global] baseline) is rewritten by one apply",
	}).Validate()
}

// baselineOf 是拒绝文案里的基线呈现:空基线显示为 first-landing 词,
// 不裸显空串。
func baselineOf(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

// observeLoaded 读回当前配置文件字节并跑三链(Observe)。读回失败 = 读回
// 复核失败(config-mutation §6:每次从外部读回信任根都要对照锚),typed
// 上抛,不构造证据。
func observeLoaded(ctx context.Context, spec Spec, in RenderInput) (Observation, error) {
	fragment, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		return Observation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("smb observe: read-back of %q failed: %v", spec.ConfigPath, err), "path", spec.ConfigPath)
	}
	return Observe(ctx, spec.Address, spec.ConfigPath, fragment, in)
}

// observeLoadedVia 读回配置字节并经注入的 parse 腿跑三链(Manager 形态:
// L2 经 helper 以 root 交付;读回与 L1/L3 不变)。
func observeLoadedVia(ctx context.Context, spec Spec, in RenderInput, parse ParseConfigFunc) (Observation, error) {
	fragment, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		return Observation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("smb observe: read-back of %q failed: %v", spec.ConfigPath, err), "path", spec.ConfigPath)
	}
	return observeChain(ctx, spec.Address, spec.ConfigPath, fragment, in, parse)
}

// unobservableLeg reports the executil kill outcomes — the child died before
// any exit status could be observed. On these the verb NEVER advances by
// itself (与 container receipt.go 的 Known=false 集合一致)。
func unobservableLeg(err error) bool {
	for _, code := range []errs.Code{
		executil.CodeTimeout,           // 本类 deadline
		executil.CodeCancelled,         // 调用方取消
		executil.CodeKilled,            // 外部信号
		executil.CodeUncertain,         // 非 cancel-safe 类被杀(本文件全部命令类)
		helper.CodeInvocationUncertain, // nas-helper effect was issued without a settled result
	} {
		if errs.Is(err, code) {
			return true
		}
	}
	return false
}

// legDefiniteFailure folds one leg's observed outcome into a typed definite
// failure: a typed error passes through verbatim (pre-spawn refusal / other
// typed fact); an observed non-zero exit folds into a typed wrap with the
// bounded stderr excerpt.
func legDefiniteFailure(class string, res executil.Result, err error) error {
	if err != nil {
		return err
	}
	stderr := firstLine(res.Stderr)
	if stderr == "" {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("smb: class %q exited %d (no stderr)", class, res.ExitCode), "class", class)
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("smb: class %q exited %d: %s", class, res.ExitCode, stderr), "class", class)
}

// classAbsent builds the typed precheck refusal (工具缺席 = 类型化拒绝,
// config-mutation §4;既有 EXEC_CLASS_UNREGISTERED 机制,不造新码)。
func classAbsent(class string) error {
	return errs.E(executil.CodeClassUnregistered,
		fmt.Sprintf("smb: command class %q is not registered on this host (tooling absent) — the verb is refused before any effect", class),
		"class", class)
}

// --- Apply ---------------------------------------------------------------

// Apply 是配置变更的完整管线(config-mutation §1 修改管线 + §4.3 组合根
// 纪律:读取理解→准备→重验→备份→执行→读回复核→reload→重新观察):
//
//	影响面验证（目标、动作、全部受影响资源）；角色授权在 NAS Admin 管理入口
//	→ 基线重验(§4.3「重验版本」:expectedDigest 空 = 首落盘——文件必须
//	  不在场;否则当前字节 digest 必须等于调用方最后确认的基线;不符 =
//	  typed RESOURCE_VERSION_CONFLICT 携带当前观察 digest,重观察后基于
//	  新版重提交,绝不静默覆盖外部漂移)
//	→ 备份(<path>.bak,同目录 temp+fsync+rename)
//	→ 备份后再核对:重读当前配置,基线必须仍然成立(首落盘也必须仍然
//	  不在场;不符 = 备份期间外部写入已确认,typed 拒绝零覆盖——
//	  s3gateway 手法 naslo-1toy,naslo-mpfl 对齐)
//	→ 原子写渲染产物(0600,§2 全套)
//	→ 读回复核:digest 必须等于渲染 digest,否则拒绝 reload(未核实的
//	  文件不许送进 reload)
//	→ reload(smbcontrol;ACK 不是证据,HOST-006)
//	→ ObserveLoaded 三链 → 必要服务验证(SMB2+ NEGOTIATE) → 可选 L4
//	  声明访问面诊断 → 三态服务回执 + 五态 ApplyStatus
//
// service-normal 的结算上限(naslo-tll1 最终裁决):L1 配置验证/写后读回、
// L2 Apply/reload 结局、L3 服务状态与 SMB2+ NEGOTIATE 全正即可结算
// StateServing,无需 SMB 用户凭据。L4 指定共享访问验证是可选诊断;未执行、
// 匿名受限或访问失败都保留在 Access 证据中,不改变服务状态。必要证据为
// 负时结算 service-verification-failed;必要证据不可用时结算
// verification-incomplete;配置写入/读回复核失败结算 apply-failed。摘要
// (digest)只是写入与恢复证据,不作生效证据。
//
// creds 是可选 L4 验证材料(一次一用;nil = 不执行访问诊断)。本 Provider
// 不保留任何 SMB 密码,凭据由调用方按产品语义供给。
//
// 失败恢复(§4.3,naslo-i2w 横切验收;nfs control.go 同款语义):确证失败
// 的腿(写入失败/读回不过关/reload 确证失败)之后,仅当确认配置未被外部
// 继续修改(当前字节仍等于本次写入)时自动恢复本次备份,恢复后读回必须
// 逐字复现旧配置;窗口内外部落笔已确认或不可判读时绝不自动覆盖,保留实
// 际状态,写入/观察两份 digest 在回执 Detail 可见。reload 结局不明
// (unknown)不恢复——三态纪律:先观察,绝不盲恢复;观察驱动的
// provably-dead(ACK 后效果轴为负)也不恢复——那是后端效果事实,不是配
// 置写入失败。
//
// 观察不重放(SH-19):reload 结局不明时只观察,绝不重发 reload;观察
// 全正也不得声称 serving(交付不可证 → 内存是否更新不可证)。
//
// 输入形状错误与授权/基线拒绝以 (zero, typedErr) 返回(宿主零触碰);
// 确证失败腿(写入失败/读回不过关/reload 确证失败)返回 (receipt,
// typedErr)——回执携带恢复裁决(restored/kept-drift 等,§4.3),消费者
// 先看 receipt.State/Err;其余结局(成功/不可观察)以 (receipt, nil)
// 返回。备份是
// NAS 管理痕迹:单份滚动,ownership 清理属卸载流程(本票不含)。
func (c *Control) Apply(ctx context.Context, spec Spec, in RenderInput, expectedDigest string, creds *AccessCredentials) (ApplyReceipt, error) {
	if err := spec.Validate(); err != nil {
		return ApplyReceipt{}, err
	}
	if err := c.validateConfigImpact(in); err != nil {
		return ApplyReceipt{}, err
	}
	if !c.classRegistered(ClassReload) {
		return ApplyReceipt{}, classAbsent(ClassReload)
	}
	// 准备:纯渲染。渲染失败 = 输入形状 bug(422),宿主零触碰。
	art, err := Render(in)
	if err != nil {
		return ApplyReceipt{}, err
	}
	// 基线重验 + 读取理解 + 备份:当前字节原样保存为 <path>.bak(字节
	// 留存,确证失败腿的恢复物料);首落盘(文件不存在)仅当调用方申报空
	// 基线;基线不符 = 外部漂移,typed 拒绝,零写入(§4.3:拒绝旧提交,
	// 返回当前状态;不静默覆盖)。其它读失败 = 理解不了现状 → 不写
	// (config-mutation §1:无法保证不破坏时拒绝写入)。
	var backup []byte
	current, rerr := c.readFile(spec.ConfigPath)
	switch {
	case rerr == nil:
		if observed := digestOf(string(current)); observed != expectedDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("smb apply: the managed config at %q changed outside this submission (expected baseline %q, observed %q); the stale submission is refused — re-observe and resubmit on the current generation", spec.ConfigPath, baselineOf(expectedDigest), observed),
				"path", spec.ConfigPath, "observedDigest", observed)
		}
		backup = current
		if berr := c.writeFile(spec.ConfigPath+".bak", current); berr != nil {
			return ApplyReceipt{State: StateUnknown, Status: ApplyStatusFailed,
				Detail: "backup failed before the write; the managed file was not modified",
			}, errs.E(errs.CodeInternal, fmt.Sprintf("smb apply: backup of %q failed: %v", spec.ConfigPath, berr))
		}
	case errors.Is(rerr, fs.ErrNotExist):
		if expectedDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("smb apply: the managed config at %q is gone since the caller's baseline %q; the stale submission is refused — re-observe and resubmit", spec.ConfigPath, expectedDigest),
				"path", spec.ConfigPath, "observedDigest", "")
		}
		// 首落盘。
	default:
		return ApplyReceipt{State: StateUnknown, Status: ApplyStatusFailed,
			Detail: "the current config could not be read; nothing was written (fail closed)",
		}, errs.E(errs.CodeInternal, fmt.Sprintf("smb apply: %q is unreadable: %v", spec.ConfigPath, rerr))
	}
	// 备份落定后重读当前配置再核对一次基线(s3gateway 手法 naslo-1toy,
	// naslo-mpfl 对齐):防把基线检查与备份期间发生的外部写入覆盖掉。首
	// 落盘也必须仍然不在场。不符 = 外部漂移已确认,typed 拒绝——此时本
	// 管线对管理文件零写入(仅落了 .bak 管理痕迹),与基线重验拒绝同一
	// 形状:重观察后基于新版重提交,绝不静默覆盖。
	latest, lerr := c.readFile(spec.ConfigPath)
	switch {
	case lerr == nil:
		observed := digestOf(string(latest))
		if backup == nil || observed != expectedDigest {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("smb apply: the managed config at %q changed while its backup was being prepared (expected baseline %q, observed %q); the write is refused", spec.ConfigPath, baselineOf(expectedDigest), observed),
				"path", spec.ConfigPath, "observedDigest", observed)
		}
	case errors.Is(lerr, fs.ErrNotExist):
		if backup != nil || expectedDigest != "" {
			return ApplyReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("smb apply: the managed config at %q disappeared while its backup was being prepared; the write is refused", spec.ConfigPath),
				"path", spec.ConfigPath, "observedDigest", "")
		}
	default:
		return ApplyReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("smb apply: the managed config at %q became unreadable while its backup was being prepared; the write is refused (fail closed): %v", spec.ConfigPath, lerr))
	}
	// 执行:原子写渲染产物。确证失败 → §4.3 恢复裁决。
	if werr := c.writeFile(spec.ConfigPath, []byte(art.Body)); werr != nil {
		return c.writeFailureReceipt(spec.ConfigPath, art, backup, werr)
	}
	// 读回复核(§6):写完的文件必须 digest 复现渲染产物,否则拒绝
	// reload——一个未核实的配置绝不送进服务。不过关 → §4.3 恢复裁决。
	written, verr := c.readFile(spec.ConfigPath)
	if verr != nil || digestOf(string(written)) != art.Digest {
		return c.readbackFailureReceipt(spec.ConfigPath, art, backup, verr)
	}

	receipt := ApplyReceipt{}
	res, lerr := c.run(ctx, ClassReload, SmbcontrolReloadArgs(spec.ConfigPath), nil)
	switch {
	case lerr == nil && res.ExitCode == 0:
		// ACK——必要非充分(HOST-006)。
		receipt.ReloadKnown = true
	case unobservableLeg(lerr):
		// 结局不明:不重放(SH-19),也不恢复(§4.3:恢复只属于确证失败;
		// 未证结局先观察)。观察仍做(诊断),但 serving 判定需要
		// ReloadKnown=true。
		receipt.Detail = fmt.Sprintf("reload outcome unobservable (%s); re-observe, never replay the reload; no restore is attempted on an unproven outcome", causeCode(lerr))
	default:
		// 确证失败(非零退出或 pre-spawn typed 拒绝):reload 确定未送达,
		// 内存确定还是旧配置——变更确证未生效,观察全正也不得 serving。
		// §4.3 恢复裁决:确认文件仍是本次写入时自动恢复备份。
		receipt.ReloadKnown = true
		receipt.Err = legDefiniteFailure(ClassReload, res, lerr)
		receipt.Detail = joinDetail(receipt.Detail, c.restoreAfterDefiniteFailure(spec.ConfigPath, art, backup))
	}
	// 重新观察(尽力而为)。
	obs, oerr := c.observeLoaded(ctx, spec, in)
	if oerr != nil {
		receipt.State = StateUnknown
		if receipt.Err != nil {
			receipt.Status = ApplyStatusServiceVerificationFailed
		} else {
			receipt.Status = ApplyStatusVerificationIncomplete
		}
		receipt.Detail = joinDetail(receipt.Detail, "post-reload observation failed; the reload outcome stays unproven")
		if receipt.Err == nil {
			receipt.Err = oerr
		}
		return receipt, nil
	}
	receipt.Observation = obs
	if receipt.Err != nil {
		receipt.State = StateProvablyDead
		receipt.Status = ApplyStatusServiceVerificationFailed
		return receipt, nil
	}
	if !receipt.ReloadKnown {
		// reload 结局不明:三链全正也不得声称 serving(交付不可证)。
		receipt.State = StateUnknown
		receipt.Status = ApplyStatusVerificationIncomplete
		return receipt, nil
	}
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		// ACK + 配置三链全正只是必要条件:还须服务状态和 SMB2+ NEGOTIATE
		// 的运行时证据。访问效果由后续可选 L4 诊断单独报告。
	case storage.AvailabilityUnavailable:
		receipt.State = StateProvablyDead
		if obs.Config.Outcome == ConfigInvalid || obs.Rendered.Outcome == RenderedDrift {
			receipt.Status = ApplyStatusFailed
		} else {
			receipt.Status = ApplyStatusServiceVerificationFailed
		}
		return receipt, nil
	default:
		receipt.State = StateUnknown
		receipt.Status = ApplyStatusVerificationIncomplete
		return receipt, nil
	}
	// L3:服务状态与协议行为(真 SMB2+ NEGOTIATE;无需凭据)。
	proto, perr := c.negotiate(ctx, spec.Address, spec.Port)
	if perr != nil {
		// 输入形状非法是 typed 422(探测通道自身没跑到);探测失败 =
		// 证据没赚到,结算待验证,成因如实上抛给 Detail(不折算健康)。
		receipt.State = StateUnknown
		receipt.Status = ApplyStatusVerificationIncomplete
		receipt.Detail = joinDetail(receipt.Detail, "protocol probe channel refused ("+causeCode(perr)+"); the apply settles pending verification")
		return receipt, nil
	}
	receipt.Protocol = proto
	switch proto.Outcome {
	case ProtocolServed:
		// 协议行为得到运行时证明:继续访问面验证。
	case ProtocolNotServed:
		// 确证负(无监听者/非 SMB 应答/协商被拒):变更确证未在协议面
		// 生效——provably-dead,成因在 Protocol.Detail。
		receipt.State = StateProvablyDead
		receipt.Status = ApplyStatusServiceVerificationFailed
		receipt.Detail = joinDetail(receipt.Detail,
			"runtime protocol verification is negative ("+proto.Detail+"); the change is not in effect on the wire")
		return receipt, nil
	default:
		// 沉默/截断/通道不决:待验证(StateUnknown,不更新确认基线)。
		receipt.State = StateUnknown
		receipt.Status = ApplyStatusVerificationIncomplete
		receipt.Detail = joinDetail(receipt.Detail,
			"runtime protocol verification could not decide ("+proto.Detail+"); the apply settles pending verification")
		return receipt, nil
	}
	// L4:可选声明访问面诊断。没有凭据时明确记录未执行,服务结论仍
	// 由已完成的必要证据决定。
	if creds == nil {
		receipt.Access = AccessResult{Outcome: AccessNotRequested,
			Detail: "optional access verification was not requested; service status is based on the required L1-L3 evidence"}
		receipt.State = StateServing
		receipt.Status = ApplyStatusServiceNormal
		receipt.Detail = "reload delivered (ACK), config and service evidence is positive, and SMB2+ NEGOTIATE succeeded; " + receipt.Access.Detail
		return receipt, nil
	}
	access := c.probeShares(ctx, spec, in, creds)
	receipt.Access = access
	switch access.Outcome {
	case AccessVerified:
		receipt.State = StateServing
		receipt.Status = ApplyStatusAccessVerified
		receipt.Detail = "reload delivered (ACK), the three evidence axes are positive, and runtime verification passed: " +
			proto.Detail + "; " + access.Detail
	default:
		// L4 是可选诊断。确证访问失败、凭据无效、工具缺席或通道失败都
		// 保留证据,不降级 L1-L3 的服务结论。
		receipt.State = StateServing
		receipt.Status = ApplyStatusServiceNormal
		receipt.Detail = "config and service evidence is positive and SMB2+ NEGOTIATE succeeded; optional access diagnostic: " + string(access.Outcome) + ": " + access.Detail
	}
	return receipt, nil
}

// --- §4.3 失败恢复(确证失败腿的恢复裁决;nfs control.go 同款语义)--------

// adjudicate 是失败恢复裁决的核心(§4.3「变更失败后仅在确认未被外部继
// 续修改时自动恢复本次备份;否则保留实际状态和差异供用户处理」):变更
// 确证失败后读配置当前字节并与两份已知字节比对——
//
//   - 仍等于本次写入的字节 → 确认窗口内外部零落笔 → 自动恢复备份,恢复
//     后读回必须逐字复现旧配置(写后必观察同样适用于恢复本身);恢复写
//     失败或读回不逐字 = 恢复未成立,保留实际状态并如实记录;
//   - 等于备份字节(旧配置)→ 本次变更确证未落盘,实际状态已是旧配置,
//     无需恢复;
//   - 首落盘(无备份)且文件仍是本次写入 → 没有可恢复的前身,保留现场
//     供检查(诚实:不发明"删掉了就算恢复");
//   - 两者皆非 → 窗口内外部落笔已确认 → 绝不自动覆盖,保留实际状态,
//     本次写入与实际观察两份 digest 入 Detail(差异可见);
//   - 现状读失败 → 无法确认 → 同上保留(unknown)。
//
// 返回 (verdict, detail);verdict ∈ restored / unchanged-old /
// kept-no-backup / kept-drift / kept-unreadable / restore-failed。
func (c *Control) adjudicate(path string, art Artifact, backup []byte) (string, string) {
	current, rerr := c.readFile(path)
	if rerr != nil {
		return "kept-unreadable", fmt.Sprintf(
			"the current config could not be read for the restore adjudication (%v); the actual state is kept — re-observe, never blind-restore", rerr)
	}
	observed := digestOf(string(current))
	switch {
	case observed == art.Digest:
		if backup == nil {
			return "kept-no-backup", fmt.Sprintf(
				"the config holds this attempt's bytes (observed %q) and there is no pre-change backup (first landing); the failed generation stays on disk for inspection", observed)
		}
		if werr := c.writeFile(path, backup); werr != nil {
			return "restore-failed", fmt.Sprintf(
				"the restore of the previous config failed (%v); the file keeps this attempt's bytes (observed %q) — re-observe, never blind-retry", werr, observed)
		}
		if back, berr := c.readFile(path); berr != nil || !bytesEqual(back, backup) {
			return "restore-failed", fmt.Sprintf(
				"the restored config does not read back as the previous bytes (read error: %v); the file state is unproven — re-observe", berr)
		}
		return "restored", fmt.Sprintf(
			"the previous config was restored (read-back verified byte-for-byte, digest %q); the running daemon was never touched by this attempt", digestOf(string(backup)))
	case backup != nil && bytesEqual(current, backup):
		return "unchanged-old", fmt.Sprintf(
			"the config still holds the previous bytes (observed %q); the change provably never landed", observed)
	default:
		return "kept-drift", fmt.Sprintf(
			"the config changed outside this attempt (this submission %q, observed %q); the actual state is kept with the difference visible — no automatic overwrite", art.Digest, observed)
	}
}

// restoreAfterDefiniteFailure 为 reload 确证失败腿追加恢复裁决 Detail
// (回执的 Err/State 已由调用方钉死;本函数只补 §4.3 的恢复事实)。
func (c *Control) restoreAfterDefiniteFailure(path string, art Artifact, backup []byte) string {
	verdict, detail := c.adjudicate(path, art, backup)
	return "restore adjudication (" + verdict + "): " + detail
}

// writeFailureReceipt 结算写入确证失败腿:裁决后可定案的(未落盘/已恢复)
// 折叠 provably-dead——reload 腿从未尝试,变更确证未生效;不可定案的(外部
// 漂移/不可读/恢复失败)保留 unknown。两种结局都携带 typed 写失败事实。
func (c *Control) writeFailureReceipt(path string, art Artifact, backup []byte, werr error) (ApplyReceipt, error) {
	verdict, detail := c.adjudicate(path, art, backup)
	typed := errs.E(errs.CodeInternal, fmt.Sprintf("smb apply: write of %q failed: %v", path, werr))
	switch verdict {
	case "restored", "unchanged-old", "kept-no-backup":
		return ApplyReceipt{State: StateProvablyDead, Status: ApplyStatusFailed, Detail: "write failed; " + detail}, typed
	default:
		return ApplyReceipt{State: StateUnknown, Status: ApplyStatusFailed, Detail: "write failed; " + detail}, typed
	}
}

// readbackFailureReceipt 结算读回复核不过关腿:reload 从未尝试(未核实的
// 配置绝不送进服务)。裁决同 writeFailureReceipt。
func (c *Control) readbackFailureReceipt(path string, art Artifact, backup []byte, verr error) (ApplyReceipt, error) {
	verdict, detail := c.adjudicate(path, art, backup)
	typed := errs.E(errs.CodeInternal,
		fmt.Sprintf("smb apply: read-back of %q does not reproduce the rendered digest (read error: %v)", path, verr))
	switch verdict {
	case "restored", "unchanged-old", "kept-no-backup":
		return ApplyReceipt{State: StateProvablyDead, Status: ApplyStatusFailed,
			Detail: "the written config could not be verified by read-back; reload was not attempted; " + detail,
		}, typed
	default:
		return ApplyReceipt{State: StateUnknown, Status: ApplyStatusFailed,
			Detail: "the written config could not be verified by read-back; reload was not attempted; " + detail,
		}, typed
	}
}

// bytesEqual 是 []byte 逐字相等(恢复读回复核用;语义 = 旧配置逐字)。
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- Start / Stop ---------------------------------------------------------

// Start 启动宿主形态实例(smb.control.daemon)。完成证明=端口重观察
// (HOST-010):-D 父进程 exit 0 只证明 fork 发生;有界窗口内轮询端口,
// serving→确认,窗口耗尽仍 refused→provably-dead(整整一个窗口的机会,
// 监听没来=确证没起),unknown→unknown(不重发:盲重发可能双实例)。
// start 不是幂等收敛动词:调用方需要幂等语义时先观察再决定。
func (c *Control) Start(ctx context.Context, spec Spec) (ControlReceipt, error) {
	if err := spec.Validate(); err != nil {
		return ControlReceipt{}, err
	}
	if spec.LogBase == "" {
		return ControlReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"smb start: the host daemon form requires its log base (smbd -l pre-config log pin)", "path", spec.ConfigPath)
	}
	if !c.classRegistered(ClassDaemon) {
		return ControlReceipt{}, classAbsent(ClassDaemon)
	}
	res, lerr := c.run(ctx, ClassDaemon, SmbdStartArgs(spec.ConfigPath, spec.LogBase), nil)
	r := ControlReceipt{Verb: "start"}
	switch {
	case lerr == nil && res.ExitCode == 0:
		return c.proveServing(ctx, spec, r, "smbd daemonized; the exit is not the completion proof")
	case unobservableLeg(lerr):
		// 启动中的 smbd 被杀(EXEC_UNCERTAIN,非 cancel-safe):监听是否
		// 建立不可证——重观察裁决,不重发。
		return c.proveServing(ctx, spec, r, "daemon start outcome unobservable ("+causeCode(lerr)+"); adjudicating by re-observation")
	case lerr != nil:
		// pre-spawn typed 拒绝:子进程从未存在,本动词零副作用确证。
		r.State = StateProvablyDead
		r.Err = lerr
		r.Detail = "daemon start refused before any effect; the managed instance provably did not start"
		return r, nil
	default:
		// 观察到的非零退出:smbd 启动确证失败(配置拒绝/端口占用)。
		r.State = StateProvablyDead
		r.Err = legDefiniteFailure(ClassDaemon, res, nil)
		r.Detail = "smbd exited non-zero before serving"
		return r, nil
	}
}

// Stop 请求实例优雅停止(smb.control.shutdown)。完成证明=端口重观察
// (HOST-010):ACK 之后有界窗口内 refused→停成(provably-dead = 目标态);
// 窗口耗尽仍 serving→确证未停(Err);交付腿确证失败(非零退出/拒绝)时
// 同样以端口重观察裁决——交付失败 + 端口 refused = 目标态已成立(非本次
// 动词之功,Detail 说明),交付失败 + 仍 serving = 确证未停。
func (c *Control) Stop(ctx context.Context, spec Spec) (ControlReceipt, error) {
	if err := spec.Validate(); err != nil {
		return ControlReceipt{}, err
	}
	if !c.classRegistered(ClassShutdown) {
		return ControlReceipt{}, classAbsent(ClassShutdown)
	}
	res, lerr := c.run(ctx, ClassShutdown, SmbcontrolShutdownArgs(spec.ConfigPath), nil)
	r := ControlReceipt{Verb: "stop"}
	switch {
	case lerr == nil && res.ExitCode == 0:
		return c.proveStopped(ctx, spec, r, "shutdown ACKed; the ACK is not the completion proof")
	case unobservableLeg(lerr):
		// shutdown 是否送达不可证(EXEC_UNCERTAIN)——重观察裁决:
		// refused 则 UNCERTAIN 由观察解决(停成),serving 耗尽窗口则未停。
		return c.proveStopped(ctx, spec, r, "shutdown delivery outcome unobservable ("+causeCode(lerr)+"); adjudicating by re-observation")
	default:
		// 交付腿确证失败(非零退出或 pre-spawn 拒绝):什么都没送达。
		probe := c.probePort(ctx, spec)
		r.Port = probe
		switch probe.Outcome {
		case PortRefused:
			r.State = StateProvablyDead
			r.Detail = "shutdown delivery failed (" + causeCode(legDefiniteFailure(ClassShutdown, res, lerr)) + "); the port proof shows no listener — the goal state holds"
		case PortServing:
			r.State = StateServing
			r.Err = legDefiniteFailure(ClassShutdown, res, lerr)
			r.Detail = "shutdown delivery failed; the port proof shows a live listener — the stop did not take effect"
		default:
			r.State = StateUnknown
			r.Err = legDefiniteFailure(ClassShutdown, res, lerr)
			r.Detail = "shutdown delivery failed and the port proof could not decide"
		}
		return r, nil
	}
}

// proveServing 是 start 的完成证明臂:有界窗口轮询端口,首个 serving 即
// 确认;窗口耗尽 refused → provably-dead(Err:目标确证未达成),unknown →
// unknown(不重发)。
func (c *Control) proveServing(ctx context.Context, spec Spec, r ControlReceipt, note string) (ControlReceipt, error) {
	deadline := c.now().Add(c.ProofWindow)
	var last PortProbe
	for {
		last = c.probePort(ctx, spec)
		r.Port = last
		if last.Outcome == PortServing {
			r.State = StateServing
			r.Detail = note + "; the port proof shows a listener"
			return r, nil
		}
		if !c.sleep(ctx, deadline) {
			break
		}
	}
	switch last.Outcome {
	case PortRefused:
		r.State = StateProvablyDead
		r.Err = errs.E(errs.CodeInternal,
			"smb start: no listener appeared within the proof window — the instance provably does not serve",
			"port", strconv.Itoa(spec.Port))
		r.Detail = note + "; no listener after the full proof window"
	default:
		r.State = StateUnknown
		r.Detail = note + "; the port proof could not decide within the window — re-observe, never re-send"
	}
	return r, nil
}

// proveStopped 是 stop 的完成证明臂:有界窗口轮询端口,首个 refused 即停成
// (目标态);窗口耗尽 serving → 确证未停(Err);unknown → unknown。优雅
// 停止期间端口短暂仍开,所以 serving 不立即判负,窗口耗尽才判。
func (c *Control) proveStopped(ctx context.Context, spec Spec, r ControlReceipt, note string) (ControlReceipt, error) {
	deadline := c.now().Add(c.ProofWindow)
	var last PortProbe
	for {
		last = c.probePort(ctx, spec)
		r.Port = last
		if last.Outcome == PortRefused {
			r.State = StateProvablyDead
			r.Detail = note + "; no listener — the stop is proven by port re-observation"
			return r, nil
		}
		if !c.sleep(ctx, deadline) {
			break
		}
	}
	switch last.Outcome {
	case PortServing:
		r.State = StateServing
		r.Err = errs.E(errs.CodeInternal,
			"smb stop: the port still serves after the proof window — the stop did not take effect; re-observe, never blind re-stop",
			"port", strconv.Itoa(spec.Port))
		r.Detail = note + "; still serving after the full proof window"
	default:
		r.State = StateUnknown
		r.Detail = note + "; the port proof could not decide within the window — re-observe, never blind re-stop"
	}
	return r, nil
}

// probePort 是一次 TCP 完成证明探测。已建立连接=有监听者;ECONNREFUSED=
// 无监听者(正面负证据);其余=不可证(unknown,超时/不可达/取消都不
// 折算成负证据)。跨族通配竞争者证据属未来 prober 移植(文件头)。
func (c *Control) probePort(ctx context.Context, spec Spec) PortProbe {
	addr := net.JoinHostPort(spec.Address, strconv.Itoa(spec.Port))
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

// sleep waits until the deadline in bounded steps; false = the window is
// over (or the caller cancelled — the honest end of the proof attempt).
func (c *Control) sleep(ctx context.Context, deadline time.Time) bool {
	if c.now().After(deadline) {
		return false
	}
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// --- 证据面的辅助 ---------------------------------------------------------

func causeCode(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return "untyped"
}

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// writeFileAtomic 原子发布一个文件(config-mutation §2 全套):同目录
// temp → 0600 → write → fsync → close → rename → fsync(dir)。两个 fsync
// 缺一不可(前者防撕裂文档,后者防 rename 本身丢);temp 每次以 0600
// 新建,rename 同时收紧历史宽 mode 文件;失败路径清理 temp。被并发读的
// 文件必须这样发布(NX-0133:os.WriteFile 是 O_TRUNC open + write 两段
// syscall,轮询读者会读到空文件)。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
