package system

import (
	"net/http"

	"naslo/internal/errs"
)

// system 域新增 wire 错误码(architecture.md §12:只读无权、未知观察、
// 不支持、结果不明分别表达;底层错误不泄露凭据或宿主敏感信息)。
const (
	// CodeSettingInvalid 是主机设置参数的形状拒绝:hostname/timezone/NTP
	// 参数在 spawn 之前被纯校验拒绝(argv 白名单的领域侧预检)。pre-spawn
	// 可判定事实,零副作用。
	CodeSettingInvalid errs.Code = "SETTING_INVALID"
	// CodeHostCommandFailed 是宿主工具观察到的失败结局:命令跑到退出
	// (exit code 非零),效果以退出码陈述;调用方可在重观察后重试。
	// 与 EXEC_* 类区分:EXEC_* 是"没观察到结局"(被杀/起不来),这里是
	// "观察到了失败的结局"(docs/lessons/concurrency.md §3)。
	CodeHostCommandFailed errs.Code = "HOST_COMMAND_FAILED"
)

func init() {
	errs.Declare(CodeSettingInvalid)
	errs.Define(CodeSettingInvalid, http.StatusUnprocessableEntity, errs.Terminal)
	errs.Declare(CodeHostCommandFailed)
	errs.Define(CodeHostCommandFailed, http.StatusBadGateway, errs.RetryRead)
}
