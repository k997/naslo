package system

// selftest.go — SMART 自检执行域面(naslo-uty.8,architecture.md §10
// 「System 提供……SMART/自检」「自检(smartctl)执行与调度」)。
//
// 触发是写动作,三态纪律(lessons 纪律 4)贯穿:
//   - SUCCEEDED:smartctl 退出 0 = 设备接受了触发(命令面证据;自检本体
//     在盘上异步跑,nasd 不跟踪盘内进度)。写后必观察(纪律 1):触发被
//     接受后立即重读 -l selftest 取证;重读失败不否定触发事实,如实记
//     Readback=nil——结构化「已在跑」判定需要真盘金样本(纪律 9:非 root
//     观察不到输出形状,不凭文档发明解析),VM 竖切落地前本面不解析,
//     只携带原始输出。
//   - FAILED:smartctl 退出 1(CLI 层拒绝)/2(设备 open 被拒)——命令
//     跑到了设备面前被拒,自检确定没有开始,typed HOST_COMMAND_FAILED
//     (观察到了失败的结局,重观察后可重试;失败触发不做读回——读到的
//     只会是旧日志,冒充不了"触发后观察")。
//   - UNCERTAIN:未实测的退出码(platform/smart OutcomeUnknown)——
//     是否已触发不明,typed OPERATION_UNCERTAIN(先观察,绝不盲重试)。
//     双触发的设备层语义(拒绝/顶替)同样属 VM 金样本事实,本面不发明;
//     HTTP 面因此不设幂等账本,调用方以 Results 读回观察实况。
//
// smartctl 缺席 = 能力缺席(§10「运行能力探测决定功能可用性」):
// spawn 通道是 platform/smart 的 executil 注册类(naslo-mbi7),二进制由
// 注册表在 init() 从进程原始 PATH 解析钉死;注册缺席的 typed
// EXEC_CLASS_UNREGISTERED 由 ExecRunner 折回 seam 既定的 exec.ErrNotFound
// 词汇,本面照常 typed UNSUPPORTED;其他启动失败(瞬态)typed
// HOST_COMMAND_FAILED。
//
// 与 platform/smart 的依赖裁决:域直接 import 该薄适配(archtest 静态
// 规则无 domain→platform 禁令;该包是本面的专属命令面,测试 seam 在
// CommandRunner 层,无第二消费者,不另造端口——工程纪律 10)。日程
// 持久化不另造表:SELFTEST 任务直接落 v027 maintenance_tasks(uty.9
// 宿主裁决「调度持久化复用该宿主」),自检结果不落库——自检日志的
// 事实源是盘上 selftest log,读回即观察(§9:具体领域只保存自身确有
// 需要的记录)。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/platform/smart"
)

// Selftest run 的三态词汇(lessons 纪律 4;wire 侧由 errs 码表达:
// SUCCEEDED→200 / FAILED→HOST_COMMAND_FAILED / UNCERTAIN→
// OPERATION_UNCERTAIN,见 Trigger)。
const (
	SelftestSucceeded = "SUCCEEDED"
	SelftestFailed    = "FAILED"
	SelftestUncertain = "UNCERTAIN"
	// SelftestUnsupported 是日程 pass 的第四个状态标签:smartctl 缺席
	// 是确定性能力缺席,pass 消费窗口但不烧重试(NO_HANDLER 同族)。
	SelftestUnsupported = "UNSUPPORTED"
)

// SelftestLog 是一次 `-l selftest` 读回的原始观察。Output 不解析:
// 结构化判定以 VM 真盘金样本为前置(纪律 9),落地前文本即 v1 呈现形状。
type SelftestLog struct {
	// Device 是读回的设备路径。
	Device string
	// Output 是 smartctl 合并输出原文。
	Output string
	// ExitCode 是进程原始退出码。
	ExitCode int
	// ObservedAt 是读回时刻(服务端时钟)。
	ObservedAt time.Time
}

// SelftestRun 是一次自检触发的记录:状态 + 证据链。
type SelftestRun struct {
	// Device 是目标设备路径。
	Device string
	// Kind 是 short|long(smart 包词汇的单点)。
	Kind string
	// State 是三态标签;FAILED/UNCERTAIN 同时以 typed error 上抛,
	// 字段与 error 携带同一分类,消费方按需取用。
	State string
	// ExitCode 是触发命令的原始退出码。
	ExitCode int
	// TriggerOutput 是触发命令的合并输出原文(证据链)。
	TriggerOutput string
	// Readback 是触发被接受后的 -l selftest 重读(写后必观察);
	// nil = 触发未被接受或重读失败(两者都如实不冒充观察成功)。
	Readback *SelftestLog
	// ObservedAt 是触发时刻(服务端时钟)。
	ObservedAt time.Time
}

// SelftestFacade 是 SMART 自检的域能力面:触发/读回/设备枚举 + 日程
// pass handler。值持有 smart.Client(值语义),可并发复用。
type SelftestFacade struct {
	smart *smart.Client
	now   func() time.Time
}

// NewSelftestFacade 构造自检面。bin 是 smartctl 的向量头词(空 = 缺接线,
// typed SCHEMA_INVALID;生产恒 "smartctl"——spawn 的二进制由 platform/smart
// 的 executil 注册类钉死,本词只是冻结向量的形状头),缺席在使用时 typed
// UNSUPPORTED——§10 运行能力探测,不在装配期探测;runner 必填
// (测试注入 fake);now nil → time.Now。
func NewSelftestFacade(bin string, runner smart.CommandRunner, now func() time.Time) (*SelftestFacade, error) {
	client, err := smart.New(bin, runner)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	return &SelftestFacade{smart: client, now: now}, nil
}

// Devices 枚举 smartctl --scan 观察到的设备(smart.ScanDevice 即设备
// 词汇:Path/Type/Description 已是产品中性形状,不重复投影)。
func (f *SelftestFacade) Devices(ctx context.Context) ([]smart.ScanDevice, error) {
	devices, err := f.smart.Scan(ctx)
	if err != nil {
		return nil, classifyStartError(err)
	}
	return devices, nil
}

// Trigger 向设备发出短/长自检(写动作)。三态语义见文件头;返回值与
// error 的搭配:SUCCEEDED → (run, nil);FAILED → (run, HOST_COMMAND_
// FAILED 或实捕设备不支持时 UNSUPPORTED);UNCERTAIN → (run,
// OPERATION_UNCERTAIN)——run 恒携带证据链。
func (f *SelftestFacade) Trigger(ctx context.Context, device, kind string) (SelftestRun, error) {
	res, err := f.smart.StartSelftest(ctx, device, kind)
	if err != nil {
		// 命令构造前的域词汇/设备门(platform/smart)是 typed 拒绝,
		// 逐字透传;只有启动失败(非 typed)按能力缺席/宿主失败分类。
		var e *errs.Error
		if errors.As(err, &e) {
			return SelftestRun{}, err
		}
		return SelftestRun{}, classifyStartError(err)
	}
	run := SelftestRun{
		Device:        device,
		Kind:          kind,
		ExitCode:      res.ExitCode,
		TriggerOutput: res.Output,
		ObservedAt:    f.now(),
	}
	if res.ExitCode == 4 {
		verdict, verr := smart.SelftestTriggerVerdictOf(res.Output)
		if verr == nil && verdict == smart.SelftestTriggerDeviceUnsupported {
			run.State = SelftestFailed
			return run, errs.E(errs.CodeUnsupported,
				"device does not support SMART self-tests",
				"device", device, "kind", kind, "exitCode", "4",
				"reason", "selftest_capability_absent")
		}
	}
	switch res.Outcome {
	case smart.OutcomeOK:
		run.State = SelftestSucceeded
		// 写后必观察:触发被接受,重读 selftest 日志取证。重读失败
		// 不否定触发事实(触发已 exit 0),Readback 如实 nil。
		lb, lbErr := f.smart.SelftestResults(ctx, device)
		if lbErr != nil || lb.Outcome != smart.OutcomeOK {
			log.Printf("system: selftest %s %s accepted (exit 0) but log readback unavailable: %v",
				device, kind, lbErr)
			return run, nil
		}
		run.Readback = &SelftestLog{
			Device:     device,
			Output:     lb.Output,
			ExitCode:   lb.ExitCode,
			ObservedAt: f.now(),
		}
		return run, nil
	case smart.OutcomeCLIFailure, smart.OutcomeOpenDenied:
		run.State = SelftestFailed
		return run, errs.E(CodeHostCommandFailed,
			"smartctl refused the self-test request: "+firstNonEmptyLine(res.Output),
			"device", device, "kind", kind,
			"exitCode", fmt.Sprint(res.ExitCode),
			"outcome", outcomeWord(res.Outcome))
	default:
		// 未实测退出码:是否已触发不明(纪律 4),不读回、不重试,
		// 原始码如实携带。
		run.State = SelftestUncertain
		return run, errs.E(errs.CodeOperationUncertain,
			"smartctl exited with an unclassified code; self-test state unknown",
			"device", device, "kind", kind,
			"exitCode", fmt.Sprint(res.ExitCode))
	}
}

// Results 读回设备的自检日志(读动作)。OK → (log, nil);CLI/open
// 拒绝 → (log, HOST_COMMAND_FAILED);未实测码 → (log, OPERATION_
// UNCERTAIN);smartctl 缺席 → UNSUPPORTED。log 恒携带原始证据。
func (f *SelftestFacade) Results(ctx context.Context, device string) (SelftestLog, error) {
	res, err := f.smart.SelftestResults(ctx, device)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return SelftestLog{}, err
		}
		return SelftestLog{}, classifyStartError(err)
	}
	entry := SelftestLog{
		Device:     device,
		Output:     res.Output,
		ExitCode:   res.ExitCode,
		ObservedAt: f.now(),
	}
	switch res.Outcome {
	case smart.OutcomeOK:
		return entry, nil
	case smart.OutcomeCLIFailure, smart.OutcomeOpenDenied:
		return entry, errs.E(CodeHostCommandFailed,
			"smartctl refused the self-test log read: "+firstNonEmptyLine(res.Output),
			"device", device,
			"exitCode", fmt.Sprint(res.ExitCode),
			"outcome", outcomeWord(res.Outcome))
	default:
		return entry, errs.E(errs.CodeOperationUncertain,
			"smartctl exited with an unclassified code; self-test log state unknown",
			"device", device,
			"exitCode", fmt.Sprint(res.ExitCode))
	}
}

// SelftestPassOutcome 是日程 pass 中单台设备的触发结局(naslo-uty.12
// 预警发布面的证据链)。State 用 Selftest* 词汇单点;At 是该台触发观察
// 时刻(run.ObservedAt 原样);Detail 是触发被拒时的原话首行(FAILED/
// UNCERTAIN 时的可回查证据,SUCCEEDED 为空)。
type SelftestPassOutcome struct {
	Device string
	State  string
	At     time.Time
	Detail string
}

// SelftestPassHandler 是挂进 uty.9 日程宿主注册表的 SELFTEST 任务入口
// (maintenance.TaskHandler 形状):对 smartctl --scan 发现的全部设备
// 触发一轮短自检。
//
// 裁决(注释即出处):
//   - pass 固定 short:长自检单盘可达数小时,日程 pass 取最小干扰缺省
//     (§10 资源错峰同族);长自检走手动触发面(Trigger 带 kind)。
//   - 逐台顺序触发:设备间无共享自检资源,-t 立即返回(盘内异步执行),
//     顺序只为确定性,不做并发编排(无真实需求的抽象,纪律 10)。
//   - 聚合三态:任一台 UNCERTAIN → UNCERTAIN(优先级最高:有结果不明
//     就不许假成功);否则任一台 FAILED → FAILED;否则 SUCCEEDED。
//     单台失败不中断 pass(其余盘照常触发),逐台记日志。
//   - 窗口语义:scan UNSUPPORTED = 确定性能力缺席 → 返回 (UNSUPPORTED,
//     nil) 消费窗口(NX-0424:确定性失败重试不自愈,不烧轮询预算);
//     scan 瞬态失败 → 返回 error(宿主保持窗口,下一轮重试)。触发
//     结果(含失败)不影响窗口消费——pass 已派发,§10「同一槽至多
//     提交一次」由宿主的窗口 CAS 兑现,绝不 success-ack。
func (f *SelftestFacade) SelftestPassHandler() TaskHandler {
	return f.SelftestPassHandlerReported(nil)
}

// SelftestPassHandlerReported 是 SelftestPassHandler 的同轮触发变体:
// 触发循环单实现零复制(selftestPass),额外把逐台结局同步交给 report
// (uty.12 预警的触发源=日程 pass 边沿,不是任何轮询)。report 非nil 时
// 每台触发完成后调用一次(在宿主 pass goroutine 上同步执行;发布面自管
// 发布预算与重试挂起,回调不改变聚合三态);nil 回调 = SelftestPassHandler
// 本身。
func (f *SelftestFacade) SelftestPassHandlerReported(report func(SelftestPassOutcome)) TaskHandler {
	return func(ctx context.Context, task Task) (string, error) {
		return f.selftestPass(ctx, task, report)
	}
}

// selftestPass 是 SELFTEST 日程 pass 的唯一实现(聚合三态与逐台报告)。
func (f *SelftestFacade) selftestPass(ctx context.Context, task Task, report func(SelftestPassOutcome)) (string, error) {
	devices, err := f.Devices(ctx)
	if err != nil {
		if errs.Is(err, errs.CodeUnsupported) {
			log.Printf("system: selftest pass %s: smartctl unavailable, window consumed (deterministic capability gap)", task.ID)
			return SelftestUnsupported, nil
		}
		return "", fmt.Errorf("system: selftest pass %s scan: %w", task.ID, err)
	}
	state := SelftestSucceeded
	for _, d := range devices {
		run, tErr := f.Trigger(ctx, d.Path, smart.SelftestShort)
		if report != nil {
			report(selftestOutcome(run, tErr))
		}
		switch {
		case tErr == nil:
			// 该台已触发,写后观察证据在 run.Readback。
		case errs.Is(tErr, errs.CodeOperationUncertain):
			log.Printf("system: selftest pass %s: %s trigger uncertain (exit %d)", task.ID, d.Path, run.ExitCode)
			state = SelftestUncertain
		default:
			log.Printf("system: selftest pass %s: %s trigger failed: %v", task.ID, d.Path, tErr)
			if state != SelftestUncertain {
				state = SelftestFailed
			}
		}
	}
	if len(devices) == 0 {
		log.Printf("system: selftest pass %s: no devices observed by smartctl --scan", task.ID)
	}
	return state, nil
}

// selftestOutcome 把单台触发结果折成 pass 结局词汇:三态标签与 typed
// error 携带同一分类(Trigger 契约),Detail 取拒绝原话首行(证据链;
// 触发被接受时为空)。
func selftestOutcome(run SelftestRun, tErr error) SelftestPassOutcome {
	o := SelftestPassOutcome{Device: run.Device, State: run.State, At: run.ObservedAt}
	if tErr != nil {
		o.Detail = firstNonEmptyLine(run.TriggerOutput)
	}
	return o
}

// classifyStartError 把命令启动失败翻译成 typed 词汇:二进制缺席 =
// 能力缺席(UNSUPPORTED);其余启动失败 = 宿主命令失败(可重观察
// 重试)。exec.Error 的 %w 链经 platform 包装仍可 errors.Is。
func classifyStartError(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return errs.E(errs.CodeUnsupported,
			"smartctl is not available on this host")
	}
	return errs.E(CodeHostCommandFailed,
		"smartctl did not start: "+err.Error())
}

// outcomeWord 是 smart.Outcome 的日志/详情词汇(不暴露平台枚举类型
// 越过域面,只用词)。
func outcomeWord(o smart.Outcome) string {
	switch o {
	case smart.OutcomeOK:
		return "OK"
	case smart.OutcomeCLIFailure:
		return "CLI_FAILURE"
	case smart.OutcomeOpenDenied:
		return "OPEN_DENIED"
	default:
		return "UNKNOWN"
	}
}

// firstNonEmptyLine 取输出的首个非空行(smartctl 的拒绝原因在首行;
// 空输出回退常量,信封 message 不为空)。
func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			return line
		}
	}
	return "no diagnostics emitted"
}
