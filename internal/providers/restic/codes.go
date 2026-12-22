package restic

import (
	"net/http"

	"naslo/internal/errs"
)

// The restic provider wire vocabulary (architecture.md §12:五个分辨面)。
// 只新增 Provider 独有的两个结局;其余复用共享词汇:
//
//   - 输入形态非法 → errs.CodeSchemaInvalid(422,Terminal);
//   - 版本不在认证系列 → errs.CodeUnsupported(422,Terminal);
//   - 仓库不可打开/不可读(会话打不开)→ errs.CodeDependencyBlocked
//     (409,Blocked:条件变化唤醒,绝不落 untyped 500 泄漏,旧仓
//     N-0568 R2 "raw engine-open failure" 腿);
//   - 已初始化仓库上的 init → errs.CodeAlreadyExists(409,Terminal);
//   - 子进程结局(EXEC_* 码、500 的 EXEC_START_FAILED)属 executil 词汇。
const (
	// CodeHistoryUnknown:读回验收不成立——tag 重读缺席/歧义、清单
	// 逃逸出快照根、digest 与锚点漂移。它是"观察缺失/过期"类事实:
	// 409 + RETRY_READ(重新观察仓库),不是执行失败。
	CodeHistoryUnknown errs.Code = "RESTIC_HISTORY_UNKNOWN"
	// CodeSourceErrors:restic exit 3 双事实——快照已建 + 部分源
	// 不可读。回执有效,读取错误是真实捕获事实(§8.1 失败项不能
	// 默默漏过);422 Terminal:重观察不修复源权限,消费者自行决定。
	CodeSourceErrors errs.Code = "RESTIC_SOURCE_ERRORS"
)

func init() {
	errs.Declare(CodeHistoryUnknown)
	errs.Define(CodeHistoryUnknown, http.StatusConflict, errs.RetryRead)
	errs.Declare(CodeSourceErrors)
	errs.Define(CodeSourceErrors, http.StatusUnprocessableEntity, errs.Terminal)
}
