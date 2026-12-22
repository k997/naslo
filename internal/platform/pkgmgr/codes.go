package pkgmgr

import (
	"net/http"

	"naslo/internal/errs"
)

// The pkgmgr wire vocabulary (architecture.md §12 五类分辨). 只新增本包
// 独有的一个结局；其余复用共享词汇：
//
//   - 依赖名/替代引用形状非法 → errs.CodeSchemaInvalid (422, Terminal)；
//   - 无可用宿主管理器且无替代 → errs.CodeDependencyBlocked (409, Blocked)；
//   - 查询输出不可解析（观察无法解释）→ errs.CodeObservationStale
//     (409, RETRY_READ: 重观察是定义的恢复)；
//   - 子进程结局（EXEC_* 码）属 executil 词汇；install 类被杀时注册表的
//     cancel-safety 折叠已给出 EXEC_UNCERTAIN（效果范围不可证明）。
const (
	// CodeConfirmationRequired: 安装在未经用户确认的状态被请求。architecture.md
	// §13「缺依赖时明确说明并经用户确认安装」的 typed 面：确认流状态机里
	// Confirm 是 Installing 的唯一入口，任何绕行在此被拒。409 + Blocked：
	// 唤醒条件是用户决定，不是自动重试。
	CodeConfirmationRequired errs.Code = "PKG_CONFIRMATION_REQUIRED"
)

func init() {
	errs.Declare(CodeConfirmationRequired)
	errs.Define(CodeConfirmationRequired, http.StatusConflict, errs.Blocked)
}
