package helper

import (
	"fmt"

	"naslo/internal/errs"
)

// helper 的 wire 错误码（errs.Declare/Define 纪律：新增码在 init 声明并
// 定义，Call 端可用 errs.Is 跨 wire 分支）。协议形状类拒绝复用公共词表的
// SCHEMA_INVALID；其余为 helper 专属码。
const (
	// CodeHelperConfigInvalid：启动配置拒绝（空 allowlist、相对工具路径、
	// socket 路径超 AF_UNIX 上限等）——boot 拒绝，不猜。
	CodeHelperConfigInvalid errs.Code = "HELPER_CONFIG_INVALID"
	// CodeHelperIdentityRefused：SO_PEERCRED 门拒绝（对端 uid 不在显式
	// allowlist 上；uid 0 无特殊地位）。
	CodeHelperIdentityRefused errs.Code = "HELPER_IDENTITY_REFUSED"
	// CodeActionUnknown：未注册动作——registry 的 Types() 即边界陈述，
	// 缺工具的动作不注册，调用得到本拒绝（不是运行时 PATH 劫持面）。
	CodeActionUnknown errs.Code = "ACTION_UNKNOWN"
	// CodeHelperGateRefused：pre-spawn 门拒绝（路径词形/封闭词表/受限目录
	// 白名单/mount 目标探针）。Details["reason"] 携带稳定 token。
	CodeHelperGateRefused errs.Code = "HELPER_GATE_REFUSED"
	// CodeInvocationFailed：动作已 spawn/执行并观察到失败终态（退出码、
	// 信号或写后复核失败且目标未变）。
	CodeInvocationFailed errs.Code = "INVOCATION_FAILED"
	// CodeInvocationUncertain：结果不明——rename 已提交但读回复核不可达，
	// 或子进程状态不可收割；永不盲重试（三条纪律之三态）。
	CodeInvocationUncertain errs.Code = "INVOCATION_UNCERTAIN"
	// CodeHelperInUse：单实例 flock 拒绝——socket 路径由活进程持有。
	CodeHelperInUse errs.Code = "HELPER_IN_USE"
	// CodeHelperGuardUnavailable：单实例守卫无法建立或 socket 条目无法
	// 证明死亡——fail-closed 拒绝启动，绝不 unlink 未证明死亡的条目。
	CodeHelperGuardUnavailable errs.Code = "HELPER_GUARD_UNAVAILABLE"
)

func init() {
	for _, row := range []struct {
		code   errs.Code
		status int
		retry  errs.RetryClass
	}{
		{CodeHelperConfigInvalid, 500, errs.Terminal},
		{CodeHelperIdentityRefused, 403, errs.Terminal},
		{CodeActionUnknown, 404, errs.Terminal},
		{CodeHelperGateRefused, 422, errs.Terminal},
		{CodeInvocationFailed, 500, errs.Terminal},
		{CodeInvocationUncertain, 503, errs.Uncertain},
		{CodeHelperInUse, 409, errs.Blocked},
		{CodeHelperGuardUnavailable, 500, errs.Terminal},
	} {
		errs.Declare(row.code)
		errs.Define(row.code, row.status, row.retry)
	}
}

// decision 是错误体里的结构化拒绝决策（privilege.md §3：拒绝是决策不是
// 传输错误，refused 响应仍带 decision）。封闭词表，客户端按 token 分支。
const (
	DecisionIdentityRefused     = "IDENTITY_REFUSED"
	DecisionProtocolRefused     = "PROTOCOL_REFUSED"
	DecisionActionUnknown       = "ACTION_UNKNOWN"
	DecisionGateRefused         = "GATE_REFUSED"
	DecisionInvocationFailed    = "INVOCATION_FAILED"
	DecisionInvocationUncertain = "INVOCATION_UNCERTAIN"
	DecisionInternal            = "INTERNAL"
)

// decisionFor 把 wire 错误码映射到 decision 词表；未分类码落到 INTERNAL
// （fail-closed：一个陌生码不能伪装成已知决策）。
func decisionFor(code errs.Code) string {
	switch code {
	case CodeHelperIdentityRefused:
		return DecisionIdentityRefused
	case CodeActionUnknown:
		return DecisionActionUnknown
	case CodeHelperGateRefused:
		return DecisionGateRefused
	case CodeInvocationFailed:
		return DecisionInvocationFailed
	case CodeInvocationUncertain:
		return DecisionInvocationUncertain
	case errs.CodeSchemaInvalid:
		return DecisionProtocolRefused
	default:
		return DecisionInternal
	}
}

// gateRefuse 构造 pre-spawn 门拒绝：reason 是稳定的 token（Details
// ["reason"]），供测试与调用方按机器可读的词表分支。
func gateRefuse(reason, format string, args ...any) error {
	return errs.E(CodeHelperGateRefused, fmt.Sprintf(format, args...), "reason", reason)
}

// schemaRefuse 构造协议形状拒绝（帧长、信封/payload 严格解析失败）。
func schemaRefuse(format string, args ...any) error {
	return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf(format, args...))
}

// errsConfig 构造启动配置拒绝。
func errsConfig(msg string) error {
	return errs.E(CodeHelperConfigInvalid, msg)
}

// errsFailed 构造已执行并观察到失败的拒绝（reason token 进 details）。
func errsFailed(reason, msg string) error {
	return errs.E(CodeInvocationFailed, msg, "reason", reason)
}

// errsUncertain 构造结果不明拒绝（rename 已提交、复核不可达等）。
func errsUncertain(reason, msg string) error {
	return errs.E(CodeInvocationUncertain, msg, "reason", reason)
}
