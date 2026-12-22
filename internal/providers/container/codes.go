package container

import (
	"net/http"

	"naslo/internal/errs"
)

// The container provider wire vocabulary (architecture.md §12 五类分辨).
// 只新增本 Provider 独有的一个结局;其余复用共享词汇:
//
//   - 输入形态非法(appID/compose 文件/服务名/日志尾长)→
//     errs.CodeSchemaInvalid(422, Terminal);
//   - 未装配注册表(Up 无 compose 文件可解析)→ errs.CodeDependencyBlocked
//     (409, Blocked:条件变化唤醒);
//   - 子进程结局(EXEC_* 码)属 executil 词汇;观察到的非零退出由
//     provider-local *ExitError 承载(receipt.go);
//   - 不可证腿由 settle 降级为 CodeRuntimeUnavailable——诚实降级,绝不
//     把未观察的结局谎报成成功或失败(receipt.go 三臂合同的第三臂)。
const (
	// CodeRuntimeUnavailable: the leg's outcome stayed unobservable after
	// the 同腿 re-drive and the authoritative re-read — the provider
	// asserts NOTHING about the app (不谎报), and the leg is parked for
	// later-observation closure. 503 + RETRY_READ: re-observation
	// (re-drive, scheduled sweep, or human closure) is the defined
	// recovery — the same honest-Unknown posture the旧仓 runtime drive
	// gave RuntimeUnavailable.
	CodeRuntimeUnavailable errs.Code = "CONTAINER_RUNTIME_UNAVAILABLE"
	// CodeEngineUnsupported: the one-time engine identity probe (engine.go,
	// naslo-tp9) identified the engine behind Config.Bin as the podman
	// docker-emulation shim — the podman compatibility layer is NOT a
	// supported container runtime (its wire dialect cannot feed the pinned
	// docker NDJSON/template parse faces; kok probe evidence naslo-tp9).
	// 422 + TERMINAL: the refusal is a deterministic fact about the binary,
	// latched — no retry can turn podman into docker, and the honest answer
	// names the cause instead of a generic absence. Distinct from
	// CodeRuntimeUnavailable (probe FAILED = may self-heal; podman
	// IDENTIFIED = never heals) — the two facts never share a word.
	CodeEngineUnsupported errs.Code = "CONTAINER_ENGINE_UNSUPPORTED"
)

func init() {
	errs.Declare(CodeRuntimeUnavailable)
	errs.Define(CodeRuntimeUnavailable, http.StatusServiceUnavailable, errs.RetryRead)
	errs.Declare(CodeEngineUnsupported)
	errs.Define(CodeEngineUnsupported, http.StatusUnprocessableEntity, errs.Terminal)
}
