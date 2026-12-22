package smart

// helperrunner.go — CommandRunner 的 nas-helper 传输适配（naslo-9qzj，
// architecture.md §12「特权动作必须走 helper 受控动作族」）：冻结词表内
// 的设备调用面（smartctl 直开 /dev/sdX 需要 root，非 root nasd 恒
// open denied）转发到 nas-helper 的 smart 受控动作族（root 执行）；设
// 备词形以外的观察向量（--scan/--version/-i 等非特权面）原样回落 base。
// 生产装配只需把构造处的 ExecRunner 换成本适配器：
//
//	smart.NewHelperRunner(helper.NewClient(socketPath), smart.ExecRunner{})
//
// 错误映射（三态纪律）：helper 的 INVOCATION_FAILED 携带 exitCode /
// stderrTail details——那是观察到的进程终态（smartctl 退出 1=CLI 拒/
// 2=open 拒），折回 (output, exitCode) 让本包的退出码分类与域三态照旧
// 运行；UNCERTAIN、门拒绝与传输错误 typed 原样上抛，绝不改写（结果不
// 明不折成失败，拒绝不化妆成观察）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 动作名与 helper 侧常量同字面（wire-stable；platform 生产代码不 import
// internal/helper——通道经窄接口注入，词表由两侧钉测对齐，mountvocab/
// fwRuleMarker 先例）。
const (
	wireActionHealth        = "smart.health"
	wireActionSelftestLog   = "smart.selftest.log"
	wireActionSelftestStart = "smart.selftest.start"

	// wireCodeInvocationFailed 是 helper INVOCATION_FAILED 的 wire 码字面
	// （internal/helper.CodeInvocationFailed 同字面，钉测对齐）：携带
	// exitCode detail 的失败终态要折回退出码交给本包分类，不能化妆成
	// 通道错误。
	wireCodeInvocationFailed errs.Code = "INVOCATION_FAILED"
)

// HelperActionCaller 是 helper 命令面的消费方窄接口（*helper.Client 结
// 构性满足；测试注入替身）。签名与 helper.Client.Call 一致。
type HelperActionCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// HelperRunner 满足 CommandRunner：把 Client 冻结方法构造的设备向量转
// 发到 helper smart 动作族，其余向量回落 base。零值不可用（构造期
// fail-closed）。
type HelperRunner struct {
	caller HelperActionCaller
	base   CommandRunner
}

// NewHelperRunner 构造适配器。caller 与 base 必填：没有 helper 通道或
// 没有回落面的 SMART 适配是接线错误。
func NewHelperRunner(caller HelperActionCaller, base CommandRunner) (*HelperRunner, error) {
	if caller == nil {
		return nil, errs.E(errs.CodeInternal, "smart: helper caller is required")
	}
	if base == nil {
		return nil, errs.E(errs.CodeInternal, "smart: fallback runner is required")
	}
	return &HelperRunner{caller: caller, base: base}, nil
}

// Run 实现 CommandRunner。argv 由本包 Client 的冻结方法构造；向量匹配
// 是逐字相等（词表冻结的机器陈述）——健康读的平台向量本就带 --json，
// 自检日志/触发的平台向量（-l selftest / -t kind）映射到 helper 的冻
// 结词形（helper 侧统一 --json 渲染，票面钉死）；设备词形由 helper 词
// 形门权威校验——词表外的向量一律原样回落 base，绝不猜测重写。
func (r *HelperRunner) Run(ctx context.Context, argv []string) ([]byte, int, error) {
	if len(argv) == 0 {
		return nil, 0, fmt.Errorf("smart: empty argv")
	}
	args := argv[1:]
	switch {
	case len(args) == 4 && args[0] == "--json" && args[1] == "-H" && args[2] == "-A":
		return r.callRead(ctx, wireActionHealth, devicePayload{Device: args[3]})
	case len(args) == 3 && args[0] == "-l" && args[1] == "selftest":
		return r.callRead(ctx, wireActionSelftestLog, devicePayload{Device: args[2]})
	case len(args) == 3 && args[0] == "-t" && validSelftest(args[1]):
		return r.callStart(ctx, selftestPayload{Device: args[2], Kind: args[1]})
	default:
		return r.base.Run(ctx, argv)
	}
}

// devicePayload / selftestPayload 是 helper smart 动作族的 wire payload
// （与 internal/helper 同字段集、同 json 词形——封闭字段集，未知字段被
// helper 严格解码拒绝；两侧钉测对齐）。
type devicePayload struct {
	Device string `json:"device"`
}

type selftestPayload struct {
	Device string `json:"device"`
	Kind   string `json:"kind"`
}

// smartReadWire 是 smart.health / smart.selftest.log 结果的解码目标
// （helper 渲染的 SmartReadResult 同形，严格解码）。
type smartReadWire struct {
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
}

// callRead 调 helper 只读动作：helper 已按观察事实位掩码认账非零退出，
// 退出码随结果交付——原样折回 (output, exitCode) 交给本包分类。
func (r *HelperRunner) callRead(ctx context.Context, action string, payload devicePayload) ([]byte, int, error) {
	raw, err := r.caller.Call(ctx, action, payload)
	if err != nil {
		return nil, 0, err
	}
	var res smartReadWire
	if err := jsonx.DecodeStrict(raw, &res); err != nil {
		return nil, 0, fmt.Errorf("smart: helper %s result: %w", action, err)
	}
	return []byte(res.Output), res.ExitCode, nil
}

// callStart 调 helper 的自检启动动作（效应动作）：helper 的
// INVOCATION_FAILED 携带观察到的进程终态（exitCode/stderrTail details），
// 折成 (stderrTail, exitCode, nil) 让退出码分类（1=CLI 拒/2=open 拒/
// 其余=未分类）照旧；exitCode detail 缺席（信号死亡等无法陈述终态）或
// 其余错误类型 typed 原样上抛——UNCERTAIN 绝不折成失败。
func (r *HelperRunner) callStart(ctx context.Context, payload selftestPayload) ([]byte, int, error) {
	_, err := r.caller.Call(ctx, wireActionSelftestStart, payload)
	if err == nil {
		return nil, 0, nil
	}
	var e *errs.Error
	if errors.As(err, &e) && e.Code == wireCodeInvocationFailed {
		if code, ok := exitCodeDetail(e); ok {
			return []byte(e.Details["stderrTail"]), code, nil
		}
	}
	return nil, 0, err
}

// exitCodeDetail 取 helper 失败终态的 exitCode detail（十进制；缺席、
// 非数字或负值 = 无法陈述，不改写）。
func exitCodeDetail(e *errs.Error) (int, bool) {
	n, err := strconv.Atoi(e.Details["exitCode"])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
