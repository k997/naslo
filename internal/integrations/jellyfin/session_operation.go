package jellyfin

import (
	"fmt"
	"sync"

	"naslo/internal/errs"
)

// Credential mutation for one session must reject an overlapping rebind or
// revoke. This gate is process-local; the durable transition journal and binding
// compare-and-swap retain correctness across service reconstruction.

// sessionOperationOverlapReason 是重叠拒绝的固定 reason 词:这是一次确定的
// 零副作用冲突拒绝(第二个操作从未开始),不是结果不明;§12 词汇
// OPERATION_UNCERTAIN 仅用于副作用已进入执行而效果无法证明的场景。
const sessionOperationOverlapReason = "SESSION_CREDENTIAL_OPERATION_IN_PROGRESS"

var sessionOperationGate = struct {
	sync.Mutex
	active map[string]bool
}{active: make(map[string]bool)}

func (s *Service) beginSessionOperation(sessionID string) (func(), error) {
	key := fmt.Sprintf("%p/%s", s.cfg.DB, sessionID)
	sessionOperationGate.Lock()
	defer sessionOperationGate.Unlock()
	if sessionOperationGate.active[key] {
		return nil, errs.E(errs.CodeOperationInProgress, "a jellyfin session credential operation is already in progress", "reason", sessionOperationOverlapReason)
	}
	sessionOperationGate.active[key] = true
	return func() {
		sessionOperationGate.Lock()
		delete(sessionOperationGate.active, key)
		sessionOperationGate.Unlock()
	}, nil
}

// naslo-ykch:账号供给(EnsureUser 的恢复路径含上游口令轮换)同样必须
// 拒绝同一 (实例,主体) 的重叠执行——并发的「建号+映射」与「探测+口令
// 轮换+映射」交错会使映射指向不确定的上游用户(第二写者覆盖映射行、第
// 一写者的用户成孤儿,或反之)。与 sessionOperationGate 同形、各自独立:
// 键域与生命周期不同,不共享注册表(immich naslo-c4yr 同款)。
const userProvisioningOverlapReason = "USER_PROVISIONING_IN_PROGRESS"

var userProvisioningGate = struct {
	sync.Mutex
	active map[string]bool
}{active: make(map[string]bool)}

// beginUserProvisioning 占用一次 (实例,主体) 的供给飞行位;重叠 = 确定
// 的零副作用拒绝(第二个供给从未开始,不是结果不明)。进程内门;跨进程
// 由调用面(单守护进程装配)与上游重名拒绝(12.1.0 实钉 HTTP 400,见
// vertical_test.go)兜底。
func (s *Service) beginUserProvisioning(appInstanceUID, principalUID string) (func(), error) {
	key := fmt.Sprintf("%p/%s/%s", s.cfg.DB, appInstanceUID, principalUID)
	userProvisioningGate.Lock()
	defer userProvisioningGate.Unlock()
	if userProvisioningGate.active[key] {
		return nil, errs.E(errs.CodeOperationInProgress, "a jellyfin user provisioning operation is already in progress", "reason", userProvisioningOverlapReason)
	}
	userProvisioningGate.active[key] = true
	return func() {
		userProvisioningGate.Lock()
		delete(userProvisioningGate.active, key)
		userProvisioningGate.Unlock()
	}, nil
}
