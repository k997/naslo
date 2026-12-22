package apps

// lifecycle.go — 生命周期动词(naslo-6xx.2):启停/观察(Start/Stop/
// ObserveRuntime)、卸载(Uninstall,默认保留数据)、删除数据(DeleteData,
// 单独确认)。architecture.md §7:"NAS 只管理安装/导入、启停、日志、端口、
// 数据映射和基本状态""卸载默认保留数据,删除数据单独确认"。
//
// 引擎效应动词(Start/Stop/ObserveRuntime/AppLogs/Upgrade)服务 Generic,
// 以及显式接管(naslo-q8s4p,TakeOver)后的导入 ExternalCompose——接管前
// 导入实例 typed 拒绝(naslo-yqg5 语义:引擎缝按派生项目名寻址,与被导入
// 实例的真实引擎身份永不相交),接管后引擎寻址词改用行上记录的原项目名。
// 未接管导入实例的观察面走发现/漂移腿。Uninstall 对两类都服务:Generic
// 与已接管实例拿可证拆除(Down 读回),未接管导入应用零引擎效应(Down
// 腿跳过,见 Uninstall 注释)。
//
// 事务与外部 I/O 的边界:Runtime 调用与盘面销毁都是外部世界的长动作,
// 一律在写事务之外;事务内只有一次行级 CAS(Active→Uninstalled / 记录
// data_destroyed_at)。不可证的 runtime 结局(Known=false,腿已 park)
// 让卸载 typed 拒绝、行保持 Active——先解决不确定性,再动产品记录
// (三态结果,原则 4;不盲写)。卸载从不触碰盘面:数据目录与 compose
// 文件(含 ExternalCompose 的用户原文件)原样保留,由盘面钉测断言;
// DeleteData 是独立的、要求显式确认的销毁动作,只删记录在案的
// data_dir 本体,volume 映射指向的 Storage Space/SharedFolder 数据不是
// 应用自有数据,不在其删除范围内(原则 8)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// lifecycle 动词(Receipt.Command 的域词汇,与 provider 的腿名一致)。
const (
	verbUp      = "up"
	verbDown    = "down"
	verbPs      = "ps"
	verbLogs    = "logs"
	verbUpgrade = "upgrade"

	// LogTail{Min,Max} 是日志回看的有界预算(provider 的 tailRe 同一钉:
	// 1..10000 行——无界"全部历史"读取不在有界采集执行器里)。域层引用
	// 同一区间做 API 入口前的形状拒绝;数字与 providers/container 的
	// tailRe 漂移时,provider 的 typed SCHEMA_INVALID 仍兜底。
	LogTailMin = 1
	LogTailMax = 10000
)

// verbLocks 是 per-uid 的生命周期动词互斥(§9 冲突动作串行;见
// Service.verbs 注释)。Lock 返回解锁函数;同一 uid 的动词整体串行,
// 不同 uid 互不阻塞。
type verbLocks struct {
	mu    sync.Mutex
	locks map[string]*uidVerbLock
}

// uidVerbLock 是单个 uid 的动词互斥。waiting 是白盒同步原语
// (observe.Cache attempt.waiters 同款先例,naslo-8fft1):当前阻塞在
// Lock 上的调用方数——包内钉测以「后来者已停在锁上」为确定性
// interleaving 证据(lifecycle_serialization_test.go),生产代码不读。
type uidVerbLock struct {
	mu      sync.Mutex
	waiting atomic.Int64
}

func (v *verbLocks) lock(uid string) func() {
	v.mu.Lock()
	if v.locks == nil {
		v.locks = map[string]*uidVerbLock{}
	}
	l, ok := v.locks[uid]
	if !ok {
		l = &uidVerbLock{}
		v.locks[uid] = l
	}
	v.mu.Unlock()
	l.waiting.Add(1)
	l.mu.Lock()
	l.waiting.Add(-1)
	return l.mu.Unlock
}

// waiters 报告此刻阻塞在该 uid 动词锁上的调用方数(白盒;测试用)。
// 持锁者自身的瞬时计数在获锁瞬间即清零;读数 ≥1 意味着确有后来者
// 停在锁上等待。
func (v *verbLocks) waiters(uid string) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	l, ok := v.locks[uid]
	if !ok {
		return 0
	}
	return l.waiting.Load()
}

// loadActiveApp 加载一个 Active 的非 Official 应用,供生命周期面:
// 不存在是 NOT_FOUND;已卸载是 DEPENDENCY_BLOCKED(生命周期动词不再服务
// 已停止管理的应用);Official 的生命周期归其专用集成代码(§7),通用
// 路径 typed 拒绝(能力不完整就拒绝,原则 7)。
func (s *Service) loadActiveApp(ctx context.Context, uid string) (App, error) {
	var a App
	if err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		a, err = getApp(ctx, q, uid)
		return err
	}); err != nil {
		return App{}, err
	}
	if a.Status != StatusActive {
		return App{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s is %s; lifecycle verbs require an Active app", uid, a.Status),
			"uid", uid, "status", a.Status)
	}
	if a.Kind == KindOfficial {
		return App{}, errs.E(errs.CodeNotImplemented,
			"official integrated app lifecycle is owned by its dedicated integration code (naslo-6xx.4)",
			"uid", uid, "kind", a.Kind)
	}
	return a, nil
}

// loadLifecycleApp loads the Active app one engine-effect lifecycle verb
// (Start/Stop/ObserveRuntime/AppLogs/Upgrade) may drive. On top of
// loadActiveApp it typed-refuses a KindExternalCompose row that has NOT
// been taken over (naslo-yqg5): the runtime seam addresses the derived
// project name nas-<hash>, which never matches the imported instance's real
// engine identity — up would rebuild a parallel stack over the user's compose
// file while the original keeps running (same volumes double-writable), and
// down/ps/logs would be zero-effect on the real stack yet settle Known=true.
// A TAKEN OVER imported instance (naslo-q8s4p, Management=TakenOver) passes:
// the engine addressing word rides the row's recorded compose_project
// (原项目名,导入时现场核验;provider 缝只从记录取值,绝不由调用方发明),
// so the verbs drive the user's real stack — the takeover's explicit
// confirmation is the authority for that. 能力不完整就拒绝(原则 7);
// 未接管实例的观察面走发现/漂移腿。
func (s *Service) loadLifecycleApp(ctx context.Context, uid string) (App, error) {
	a, err := s.loadActiveApp(ctx, uid)
	if err != nil {
		return App{}, err
	}
	if a.Kind == KindExternalCompose && a.Management != ManagementTakenOver {
		return App{}, errs.E(errs.CodeNotImplemented,
			"imported external compose apps do not support lifecycle verbs before an explicit takeover (management by discovery/observe only; the verbs would address the derived project name, which never matches the imported instance)",
			"uid", uid, "kind", a.Kind, "management", a.Management)
	}
	return a, nil
}

// drive runs one compose lifecycle leg behind the common gates. The
// receipt is passed through honestly (三值不折算); a nil Runtime is a
// typed refusal — the assembly that serves compose-backed apps must wire
// it (fail-closed,原则 5)。
func (s *Service) drive(ctx context.Context, uid, verb string) (RuntimeReceipt, error) {
	unlock := s.verbs.lock(uid)
	defer unlock()
	if _, err := s.loadLifecycleApp(ctx, uid); err != nil {
		return RuntimeReceipt{}, err
	}
	if s.runtime == nil {
		return RuntimeReceipt{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the compose lifecycle cannot be served for this app",
			"uid", uid, "verb", verb)
	}
	var r RuntimeReceipt
	switch verb {
	case verbUp:
		r = s.runtime.Up(ctx, uid)
	case verbDown:
		r = s.runtime.Down(ctx, uid)
	case verbPs:
		r = s.runtime.Ps(ctx, uid)
	default:
		return RuntimeReceipt{}, errsInternal(fmt.Sprintf("apps: unknown lifecycle verb %q", verb))
	}
	if !r.Known && r.Err == nil {
		// Port contract defense: a Known=false receipt without its typed
		// degradation is a misbehaving adapter — never an all-clear.
		return r, errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verb))
	}
	return r, r.Err
}

// Start converges one app's compose project to its declared state. The
// receipt IS the observation (provider settles on the ps read-back); no
// product state word changes — running is an observed fact, not a stored
// one.
func (s *Service) Start(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveManaged(ctx, uid, verbUp, auditActionAppStart, "running", callers)
}

// Stop removes one app's compose project (idempotent at the provider: an
// already-absent project is a clean Known=true).
func (s *Service) Stop(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveManaged(ctx, uid, verbDown, auditActionAppStop, "stopped", callers)
}

func (s *Service) driveManaged(ctx context.Context, uid, verb, action, desired string, callers []AuditContext) (RuntimeReceipt, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()
	if _, err := s.loadLifecycleApp(ctx, uid); err != nil {
		return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, action, uid, err,
			map[string]string{"desired_state": desired}))
	}
	if s.runtime == nil {
		err := errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the compose lifecycle cannot be served for this app",
			"uid", uid, "verb", verb)
		return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, action, uid, err,
			map[string]string{"desired_state": desired}))
	}
	authorized := map[string]string{"phase": "authorized", "desired_state": desired}
	if err := s.recordAppAudit(ctx, caller, action, uid, auditResultOK, authorized); err != nil {
		return RuntimeReceipt{}, fmt.Errorf("apps: %s audit authorization failed before runtime dispatch: %w", action, err)
	}
	var receipt RuntimeReceipt
	if verb == verbUp {
		receipt = s.runtime.Up(ctx, uid)
	} else {
		receipt = s.runtime.Down(ctx, uid)
	}
	if !receipt.Known && receipt.Err == nil {
		receipt.Err = errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verb))
	}
	result := auditResultOK
	details := map[string]string{"phase": "completed", "desired_state": desired}
	if receipt.Known {
		if state := observedRuntimeState(receipt.Services); state != "" {
			details["observed_state"] = state
		}
	}
	if receipt.Err != nil {
		result = auditResultFailed
		if !receipt.Known {
			result = auditResultUncertain
		}
		details["reason"] = auditReason(receipt.Err)
	}
	if err := s.recordAppAudit(context.WithoutCancel(ctx), caller, action, uid, result, details); err != nil {
		return receipt, fmt.Errorf("apps: runtime result was settled (known=%t); completion audit failed: %w", receipt.Known, err)
	}
	return receipt, receipt.Err
}

func observedRuntimeState(services []ServiceState) string {
	if len(services) == 0 {
		return "absent"
	}
	seen := make(map[string]bool, len(services))
	states := make([]string, 0, len(services))
	for _, service := range services {
		if service.State == "" || seen[service.State] {
			continue
		}
		seen[service.State] = true
		states = append(states, service.State)
	}
	sort.Strings(states)
	return strings.Join(states, ",")
}

func (s *Service) recordAppsPreflight(ctx context.Context, caller AuditContext, action, target string, cause error, specific map[string]string) error {
	details := cloneAppAuditDetails(specific)
	details["phase"] = "preflight"
	details["reason"] = auditReason(cause)
	return s.recordAppAudit(ctx, caller, action, target, auditResultDenied, details)
}

// ObserveRuntime presents one app's observed service states (§7 基本状态
// 靠观察呈现;无 desired-state 自动回写)。
func (s *Service) ObserveRuntime(ctx context.Context, uid string) (RuntimeReceipt, error) {
	return s.drive(ctx, uid, verbPs)
}

// AppLogs reads one bounded recent log tail (§7 逐字:「NAS 只管理安装/
// 导入、启停、日志、端口、数据映射和基本状态」): tail 行(1..10000,
// provider 的 pinned 预算)的全部服务或单个具名服务回看。有界回看不是
// 长连流——流式日志如裁决需要,另行开票(naslo-4kl 范围裁决)。
//
// 门序(loadLifecycleApp 先于 runtime 门,与 drive 一致):不存在 NOT_FOUND /
// 已卸载 DEPENDENCY_BLOCKED(生命周期动词不服务停止管理的应用)/
// Official 与导入 ExternalCompose NOT_IMPLEMENTED(前者归专用集成代码的
// 日志面;后者的引擎身份不由派生项目名可达,naslo-yqg5)/ Runtime 未接线
// DEPENDENCY_BLOCKED;service 词形与 tail 区间由 provider 的 pinned 语法
// 拒绝(SCHEMA_INVALID 逐字上抛)。读动词不取 per-uid 动词锁:日志不写
// 记录、不产外部证明,与启停/升级没有可交错的"证明—CAS"窗口(verbLocks
// 的裁决范围);引擎侧 compose logs 与 up/down 并发安全。
func (s *Service) AppLogs(ctx context.Context, uid, service string, tail int) (RuntimeReceipt, error) {
	if _, err := s.loadLifecycleApp(ctx, uid); err != nil {
		return RuntimeReceipt{}, err
	}
	if s.runtime == nil {
		return RuntimeReceipt{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the compose logs cannot be served for this app",
			"uid", uid, "verb", verbLogs)
	}
	r := s.runtime.Logs(ctx, uid, service, tail)
	if !r.Known && r.Err == nil {
		// Port contract defense: a Known=false receipt without its typed
		// degradation is a misbehaving adapter — never an all-clear.
		return r, errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verbLogs))
	}
	return r, r.Err
}

// Upgrade is the user-triggered app update (§7 逐字:「Generic App 更新由
// 用户触发」): provider 先 pull 新镜像(按 compose 文件现状,外部修改
// 生效)再收敛项目,结局以 ps 读回证明。破坏性面的门(DeleteData/
// recovery ApplyUpgrade 同款形态):
//
//   - confirmUpgrade 是显式确认门(false = typed PRECONDITION_REQUIRED,
//     零效应;「预览」半边是既有读面——调用方先 GET 记录与观察,确认时
//     以读到的 entityVersion 作 If-Match 锚,锚漂移 RESOURCE_VERSION_
//     CONFLICT 重读重确认,绝不自动重试);
//   - 三态结局逐字上抛:pull/up 的确定性失败(镜像不可解、registry 不可
//     达)是已观察确定失败,Known=false 是不可证(腿已 park)——域层不
//     翻译、不折算、不重试;
//   - 记录零写入:升级不动 compose 文件与指纹(外部修改保留,基线仍指
//     用户确认的内容),不动数据目录(volume/bind mount 不在两腿范围内,
//     原则 8);升级后的启动过隔离缝(IsolationRuntime.Upgrade 同一
//     ensure——isolation.go 推导第 4 步「升级后的启动都过同一缝」);
//   - Official NOT_IMPLEMENTED(升级规则归其专用集成代码,§7);导入
//     ExternalCompose NOT_IMPLEMENTED(naslo-yqg5:引擎身份不由派生项目
//     名可达,pull/upgrade 会以派生命名空间重建平行栈)。
func (s *Service) Upgrade(ctx context.Context, uid string, expectedVersion int64, confirmUpgrade bool, callers ...AuditContext) (RuntimeReceipt, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()
	if !confirmUpgrade {
		err := errs.E(errs.CodePreconditionRequired,
			"upgrading an application replaces its containers and requires the explicit confirmation",
			"uid", uid, "confirmUpgrade", "false")
		return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	a, err := s.loadLifecycleApp(ctx, uid)
	if err != nil {
		return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	if a.EntityVersion != expectedVersion {
		// 确认锚漂移:调用方确认的世界已被移动(基线重认等)——报当前
		// 事实,拒绝旧提交(classifyAppVersionConflict 同型;§4.3)。
		var conflict error
		if rerr := s.db.Read(ctx, func(q sqlite.Querier) error {
			conflict = classifyAppVersionConflict(ctx, q, uid, expectedVersion)
			return nil
		}); rerr != nil {
			return RuntimeReceipt{}, rerr
		}
		return RuntimeReceipt{}, errors.Join(conflict, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, conflict, nil))
	}
	if s.runtime == nil {
		err := errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the upgrade cannot be served for this app",
			"uid", uid, "verb", verbUpgrade)
		return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err, nil))
	}
	prior := s.runtime.Ps(ctx, uid)
	details := map[string]string{"phase": "authorized"}
	if prior.Known {
		if version := observedRuntimeVersion(prior.Services); version != "" {
			details["prior_version"] = version
		}
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, details); err != nil {
		return RuntimeReceipt{}, fmt.Errorf("apps: upgrade audit authorization failed before runtime dispatch: %w", err)
	}
	r := s.runtime.Upgrade(ctx, uid)
	if !r.Known && r.Err == nil {
		r.Err = errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verbUpgrade))
	}
	completed := map[string]string{"phase": "completed"}
	if r.Known {
		if state := observedRuntimeState(r.Services); state != "" {
			completed["observed_state"] = state
		}
		if version := observedRuntimeVersion(r.Services); version != "" {
			completed["observed_version"] = version
		}
	}
	result := auditResultOK
	if r.Err != nil {
		result = auditResultFailed
		if !r.Known {
			result = auditResultUncertain
		}
		completed["reason"] = auditReason(r.Err)
	}
	if err := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, result, completed); err != nil {
		return r, fmt.Errorf("apps: upgrade result was settled (known=%t); completion audit failed: %w", r.Known, err)
	}
	return r, r.Err
}

func observedRuntimeVersion(services []ServiceState) string {
	if len(services) == 0 {
		return ""
	}
	version := ""
	for _, service := range services {
		current := versionFromImageRef(service.Image)
		if current == "" || (version != "" && version != current) {
			return ""
		}
		version = current
	}
	return version
}

// Uninstall 停止管理一个应用:Active → Uninstalled(CAS 墓碑式记录,数据
// 保留)。§7 逐字:"卸载默认保留数据,删除数据单独确认"。
//
//   - Generic 的 compose 项目由 NAS 派生命名拥有:先经 Runtime Down 拿到
//     可证的拆除结局(引擎读回证明项目缺席);不可证/确定失败都 typed
//     拒绝,行保持 Active——绝不把"结果不明"写成"已卸载"(原则 4)。
//     Runtime 未接线同样拒绝:无法证明拆除就不改记录(fail-closed,原则 5)。
//   - 未接管的导入 ExternalCompose 零引擎效应(naslo-yqg5):被导入实例
//     是用户的原项目,NAS 尚未接管其生命周期——停止管理不是拆除授权
//     (删除资源≠删除数据,原则 8),Down 腿显式跳过,审计如实登记
//     teardown_state=skipped(不是"absent"的假证明);无需 Runtime 接线。
//     已接管的导入实例(naslo-q8s4p)相反:接管授予按行上原项目名的
//     可证拆除权,Down 在真实栈上跑,teardown_state 落真实读回。
//   - 盘面零触碰:数据目录、compose 文件(含用户原文件)原样保留;
//   - Official 由其集成代码自行拆除,通用路径拒绝(naslo-6xx.4);
//   - expectedVersion 是调用方读到的 entity_version;零行退出由
//     classifyAppVersionConflict 归因(已卸载=DEPENDENCY_BLOCKED:重复
//     卸载不是可重复授予)。
func (s *Service) Uninstall(ctx context.Context, uid string, expectedVersion int64, callers ...AuditContext) (App, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()
	a, err := s.loadActiveApp(ctx, uid)
	if err != nil {
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppUninstall, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if a.EntityVersion != expectedVersion {
		conflict := errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app %s changed after the uninstall confirmation was read: expected entity_version %d, current %d",
				uid, expectedVersion, a.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(a.EntityVersion))
		return App{}, errors.Join(conflict, s.recordAppsPreflight(ctx, caller, auditActionAppUninstall, uid, conflict,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	// engineTeardown 报告卸载是否需要引擎拆除证明:Generic 的项目由 NAS
	// 派生命名拥有;已接管的导入实例(naslo-q8s4p)按行上记录的原项目名
	// 拥有可证的拆除权——Down 在真实栈上拿读回证明,teardown_state 落
	// 真实读回(不再是 skipped)。未接管的导入实例零引擎效应(Official
	// 已在 loadActiveApp 拒绝,防御性保留其分支)。
	engineTeardown := a.Kind == KindGeneric ||
		(a.Kind == KindExternalCompose && a.Management == ManagementTakenOver)
	if engineTeardown && s.runtime == nil {
		cause := errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; uninstall cannot prove the compose project is torn down",
			"uid", uid)
		return App{}, errors.Join(cause, s.recordAppsPreflight(ctx, caller, auditActionAppUninstall, uid, cause,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUninstall, uid, auditResultOK,
		map[string]string{"phase": "authorized", "expected_version": fmt.Sprint(expectedVersion)}); err != nil {
		return App{}, fmt.Errorf("apps: uninstall audit authorization failed before teardown: %w", err)
	}
	var teardown RuntimeReceipt
	if engineTeardown {
		teardown = s.runtime.Down(ctx, uid)
		if !teardown.Known || teardown.Err != nil {
			cause := teardown.Err
			result := auditResultFailed
			if cause == nil {
				cause = errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("container teardown for app %s is unprovable; the app stays Active", uid),
					"uid", uid, "verb", verbDown, "parked", fmt.Sprint(teardown.Parked))
				result = auditResultUncertain
			}
			details := map[string]string{
				"phase": "completed", "reason": auditReason(cause),
				"expected_version": fmt.Sprint(expectedVersion), "data_preserved": "true",
			}
			if teardown.Known {
				if state := observedRuntimeState(teardown.Services); state != "" {
					details["teardown_state"] = state
				}
			}
			if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUninstall, uid, result, details); auditErr != nil {
				cause = errors.Join(cause, fmt.Errorf("apps: persist uninstall result audit: %w", auditErr))
			}
			return App{}, cause
		}
	}

	now := time.Now()
	var updated App
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UninstallActiveAppCAS(ctx, opdb.UninstallActiveAppCASParams{
			UpdatedAt: jsonx.FormatTime(now), ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: uninstall app affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.Status = StatusUninstalled
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "uninstall app")
		if err != nil {
			return err
		}
		updated = observed
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"observed_version": fmt.Sprint(updated.EntityVersion), "data_preserved": "true",
		}
		if a.Kind == KindExternalCompose && a.Management != ManagementTakenOver {
			// 未接管的导入应用拆除腿被显式跳过:skipped 是"未跑引擎腿"的
			// 如实登记,不得落成 observedRuntimeState 的 "absent"(那是
			// Down 读回证明过的缺席,此处没有该证明)。已接管实例走真实
			// Down 读回(engineTeardown=true),不落此词。
			details["teardown_state"] = "skipped"
		} else if state := observedRuntimeState(teardown.Services); state != "" {
			details["teardown_state"] = state
		}
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppUninstall, uid, auditResultOK, details)
	})
	if err != nil {
		details := map[string]string{
			"phase": "completed", "reason": auditReason(err),
			"expected_version": fmt.Sprint(expectedVersion), "data_preserved": "true",
		}
		switch {
		case a.Kind == KindExternalCompose && a.Management != ManagementTakenOver:
			details["teardown_state"] = "skipped"
		case a.Kind == KindOfficial:
			details["teardown_state"] = "not_applicable"
		default:
			if teardown.Known {
				if state := observedRuntimeState(teardown.Services); state != "" {
					details["teardown_state"] = state
				}
			}
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUninstall, uid, auditResultFailed, details); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("apps: persist uninstall failure audit: %w", auditErr))
		}
		return App{}, err
	}
	return updated, nil
}

// DeleteData 销毁一个已卸载应用的自有数据目录。§7 逐字:"删除数据单独
// 确认"——confirmDataLoss 就是那次显式确认(false 是 typed
// PRECONDITION_REQUIRED,绝不默认)。约束:
//
//   - 只服务 Uninstalled 应用(Active 应用先卸载;销毁永不对在册应用
//     运行);数据已销毁过是确定性冲突(重复销毁不是可重复授予);
//   - 无记录数据目录是 NOT_FOUND(没有可销毁之物,如实报告);
//   - 范围守卫:拒绝 "/、布局根或其祖先(checkDestroyScope,确认也绝不
//     扩大波及面);
//   - 盘面销毁在事务外(RemoveAll + 缺席观察);事务内只 CAS 记录
//     data_destroyed_at。compose 文件与 volume 映射引用的外部数据不在
//     销毁范围(原则 8)。
//
// # 残余如实登记腿(naslo-mcod)
//
// compose named volumes 的应用数据住在引擎卷里,down(无 -v)与 data_dir
// 销毁都不触碰它们——审计若照写 data_absent=true 就是虚报。因此结算时
// 经 Runtime.ProjectVolumes 读回项目派生命名卷(nas-<hex> 前缀;标签归属
// 是引擎事实,不从声明转抄),三条臂:
//
//   - 读回证明无卷:结算与既有形状逐字一致(data_absent=true,无残余
//     字段)——「无卷时行为与现状一致」的验收钉;
//   - 读回证明卷在场:data_absent 不得虚报为 true(该字段是「应用自有
//     数据全量缺席」的复合断言),审计登记 residual_volumes(卷名清单,
//     有界)+ residual_volume_count(精确总数),应答 DeleteDataResult.
//     ResidualVolumes 携带全量清单;删除行为本身不变——自动删卷是破坏
//     性动作,需产品决策另票(本票票面裁决);
//   - 读回不可证(引擎不可达/解析失败,含 Runtime 未接线):读不了就不
//     能说没有(fail-closed,原则 5)——不落 data_destroyed_at、审计
//     UNCERTAIN 登记 residual_volumes=unknown,typed 失败上抛;盘面已
//     销毁的事实与记录未结算的事实各自如实,重试在引擎可读后完成结算
//     (destroyDataDir 对已缺席路径幂等,重驱干净)。
//
// data_scope_digest 不变:它仍是「本次销毁范围」(data_dir 布局)的指纹;
// 残余卷显式不在销毁范围,由残余字段单独登记,不混入销毁范围指纹。
func (s *Service) DeleteData(ctx context.Context, uid string, expectedVersion int64, confirmDataLoss bool, callers ...AuditContext) (DeleteDataResult, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()
	if !confirmDataLoss {
		err := errs.E(errs.CodePreconditionRequired,
			"deleting application data requires the explicit separate confirmation",
			"uid", uid, "confirmDataLoss", "false")
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	var a App
	if err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		a, err = getApp(ctx, q, uid)
		return err
	}); err != nil {
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if a.Status != StatusUninstalled {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s is %s: uninstall it first; data deletion never runs against an Active app", uid, a.Status),
			"uid", uid, "status", a.Status)
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if a.EntityVersion != expectedVersion {
		conflict := errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app %s changed after the data deletion confirmation was read: expected entity_version %d, current %d",
				uid, expectedVersion, a.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(a.EntityVersion))
		return DeleteDataResult{}, errors.Join(conflict, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, conflict,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if !a.DataDestroyedAt.IsZero() {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("data of app %s was already destroyed at %s; deletion is not a repeatable grant",
				uid, jsonx.FormatTime(a.DataDestroyedAt)),
			"uid", uid)
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	// 数据目录前置(naslo-q8s4p 边界):未接管的导入实例与一切无
	// data_dir 记录维持现状 NOT_FOUND(没有可销毁之物,如实报告)。已
	// 接管的导入实例从不携带 data_dir(导入登记零自有目录),其「自有
	// 数据」就是引擎命名卷:销毁范围为空、结算读回按接管时的原项目名
	// 过滤(provider 寻址词),卷残余如实登记——自动删卷仍是需产品决策
	// 的破坏性动作(原则 8),不在本动词内。
	takenOver := a.Kind == KindExternalCompose && a.Management == ManagementTakenOver
	if a.DataDir == "" && !takenOver {
		err := errs.E(errs.CodeNotFound,
			"no app-owned data directory is recorded for this app; nothing to delete", "uid", uid)
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	if a.DataDir != "" {
		if err := s.checkDestroyScope(a.DataDir); err != nil {
			return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
				map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
		}
		// 销毁形态门(naslo-3tnw6):盘面腿之前 os.Lstat 根,不读穿。根是
		// 符号链接 = 不可证销毁形态——destroyDataDir 的 os.RemoveAll 只摘
		// 链接,链接目标原地存活,而下方缺席观察会把「链接缺席」误证为
		// 「数据缺席」,data_absent=true 虚报落账。typed 拒(独立原因词
		// symlink_root),链接与目标零触碰;custom 与默认布局同过此门。
		// 目录缺席(上次尝试已完成销毁)不拦:幂等补结算的既有形状。
		root, lerr := os.Lstat(a.DataDir)
		if lerr != nil && !errors.Is(lerr, fs.ErrNotExist) {
			lerr = fmt.Errorf("apps: lstat data dir %s for the destruction gate: %w", a.DataDir, lerr)
			return DeleteDataResult{}, errors.Join(lerr, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, lerr,
				map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
		}
		if root != nil && root.Mode()&os.ModeSymlink != 0 {
			serr := refuseSymlinkDataDir(a.DataDir)
			return DeleteDataResult{}, errors.Join(serr, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, serr,
				map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
		}
		// 属主门(naslo-ogxt9):customDataDir 是用户填的任意绝对路径,可以
		// 指向 pre-existing 宿主目录——「应用自有数据」的销毁语义对它不
		// 成立。只有安装时落过属主标记(.naslo-app-data,属主=本 app)的
		// 自定义目录才是可销毁范围;无标记或属主易主一律 typed 拒绝,
		// os.RemoveAll 永不触达用户原有内容。默认布局(DataRoot/<uid>)不
		// 在用户输入面,由范围守卫保护,不需要标记。
		if a.CustomDataDir {
			if err := requireOwnedCustomDataDir(a.DataDir, uid); err != nil {
				return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
					map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
			}
		}
	}
	// 引擎读回接线门(naslo-mcod,Uninstall 的 nil-Runtime 门同款纪律):
	// 结算要读回项目命名卷,没有引擎面就读不了——读不了就不能说没有,
	// typed 拒绝先于任何盘面销毁(fail-closed,原则 5;零效应可重试)。
	if s.runtime == nil {
		err := errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; data deletion cannot read back the engine's project volumes, so its settlement cannot honestly claim the data absent",
			"uid", uid)
		return DeleteDataResult{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppDataDelete, uid, err,
			map[string]string{"expected_version": fmt.Sprint(expectedVersion)}))
	}
	digest := appDataScopeDigest(a)
	authorizedDetails := map[string]string{
		"phase": "authorized", "expected_version": fmt.Sprint(expectedVersion),
		"data_scope_digest": digest,
	}
	if caller.ActorID != "" {
		authorizedDetails["confirmed_by"] = caller.ActorID
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppDataDelete, uid, auditResultOK, authorizedDetails); err != nil {
		return DeleteDataResult{}, fmt.Errorf("apps: data delete audit authorization failed before filesystem deletion: %w", err)
	}

	// 盘面销毁:事务外长动作 + 缺席观察(原则 1/3)。接管实例的销毁范围
	// 为空(无 data_dir 记录),盘面腿不存在——结算读回是整个动词。
	destroyErr := error(nil)
	if a.DataDir != "" {
		destroyErr = destroyDataDir(a.DataDir)
	}
	if destroyErr != nil {
		_, observeErr := os.Lstat(a.DataDir)
		result := auditResultFailed
		details := map[string]string{
			"phase": "completed", "reason": auditReason(destroyErr),
			"expected_version": fmt.Sprint(expectedVersion), "data_scope_digest": digest,
		}
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		if os.IsNotExist(observeErr) {
			// Removal reported an error after the directory was already absent;
			// the filesystem read-back proves the requested effect; continue to
			// the metadata CAS below so the read-back and product record settle.
		} else if observeErr == nil {
			details["data_absent"] = "false"
		} else {
			result = auditResultUncertain
			details["reason"] = string(errs.CodeOperationUncertain)
		}
		if !os.IsNotExist(observeErr) {
			if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppDataDelete, uid, result, details); auditErr != nil {
				destroyErr = errors.Join(destroyErr, fmt.Errorf("apps: persist data deletion result audit: %w", auditErr))
			}
			return DeleteDataResult{}, destroyErr
		}
	}

	// 结算读回(naslo-mcod):项目派生命名卷。此刻 data_dir 的缺席已由
	// 读回证明,引擎卷是否残留只能问引擎(它们不在本次销毁范围,但
	// 「数据已不在」的断言必须把它们算进来)。已接管实例(naslo-q8s4p)
	// 的卷读回按行上原项目名过滤(provider 寻址词跟行事实走),派生命名
	// 过滤恒空的问题不复存在。
	vr := s.runtime.ProjectVolumes(ctx, uid)
	if !vr.Known || vr.Err != nil {
		// 读回不可证:读不了就不能说没有——记录不结算(data_destroyed_at
		// 不写),审计如实登记盘面已销毁 + 卷残余 UNKNOWN + typed 原因;
		// 引擎可读后同一确认重试即完成结算(destroyDataDir 幂等)。
		cause := vr.Err
		if cause == nil {
			// Port contract defense: an unprovable receipt without its typed
			// degradation is a misbehaving adapter — never an all-clear.
			cause = errsInternal(fmt.Sprintf("apps: runtime returned an unprovable volume read-back with no error (app %s)", uid))
		}
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"data_scope_digest": digest, "residual_volumes": "unknown",
			"reason": auditReason(cause),
		}
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppDataDelete, uid, auditResultUncertain, details); auditErr != nil {
			cause = errors.Join(cause, fmt.Errorf("apps: persist data deletion uncertainty audit: %w", auditErr))
		}
		return DeleteDataResult{}, cause
	}
	residuals, residualErr := registerableVolumeNames(vr.Volumes)
	if residualErr != nil {
		// 端口防御:名字越出引擎文法的读回不可登记(审计值预算与诚实清
		// 单都依赖文法有界)——按不可证臂处理,不写审计垃圾。
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"data_scope_digest": digest, "residual_volumes": "unknown", "reason": auditReason(residualErr),
		}
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppDataDelete, uid, auditResultUncertain, details); auditErr != nil {
			residualErr = errors.Join(residualErr, fmt.Errorf("apps: persist data deletion uncertainty audit: %w", auditErr))
		}
		return DeleteDataResult{}, residualErr
	}

	now := time.Now()
	var updated App
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DestroyUninstalledAppDataCAS(ctx, opdb.DestroyUninstalledAppDataCASParams{
			DataDestroyedAt: jsonx.FormatTime(now), UpdatedAt: jsonx.FormatTime(now),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: delete app data affected %d rows, want 1", n))
			}
			// The disk destruction already happened; the record CAS can only
			// miss on a concurrent version move (status cannot leave
			// Uninstalled). Report the current facts — 盘面与记录的差异如实
			// 上抛,绝不把记录改写失败说成成功。
			cur, err := getApp(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("apps: reload app %s: %w", uid, err)
			}
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("app %s changed under the caller after its data was destroyed: expected entity_version %d, current %d",
					uid, expectedVersion, cur.EntityVersion),
				"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(cur.EntityVersion))
		}
		expected := a
		expected.DataDestroyedAt = now
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "delete app data")
		if err != nil {
			return err
		}
		updated = observed
		// data_absent 是「应用自有数据全量缺席」的复合断言(naslo-mcod):
		// data_dir 缺席已证明,卷残余在场时全量缺席不成立——false + 残余
		// 清单;无残余时 true(与既有形状逐字一致)。
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"data_scope_digest": digest,
			"data_absent":       fmt.Sprint(len(residuals) == 0),
			"observed_version":  fmt.Sprint(updated.EntityVersion),
		}
		residualAuditDetails(details, residuals)
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppDataDelete, uid, auditResultOK, details)
	})
	if err != nil {
		// The filesystem read-back already proved absence. If the metadata CAS
		// failed, persist that independent fact without pretending the row moved.
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"data_scope_digest": digest,
			"data_absent":       fmt.Sprint(len(residuals) == 0),
		}
		residualAuditDetails(details, residuals)
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppDataDelete, uid, auditResultOK, details); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("apps: persist proven data deletion audit: %w", auditErr))
		}
		return DeleteDataResult{}, fmt.Errorf("apps: app data is absent but app record update failed: %w", err)
	}
	return DeleteDataResult{App: updated, ResidualVolumes: residuals}, nil
}

// DeleteDataResult is DeleteData's honest settlement answer (naslo-mcod):
// the updated product row plus the engine named-volume residue the
// settlement read-back proved OUTSIDE the destruction scope. The residue is
// registration, not failure — deleting engine volumes needs its own explicit
// product decision (票面:自动删卷不做), so the answer names what remains
// instead of an all-clear.
type DeleteDataResult struct {
	App App
	// ResidualVolumes are the project-derived engine named volumes proven
	// present after the data-dir destruction (each typically the derived
	// <project>_<key> name, sorted). nil/empty = none proven present. A
	// settlement whose read-back was unprovable never reaches this value —
	// it fails typed instead (读不了就不能说没有).
	ResidualVolumes []string
}

// engineVolumeNameRe bounds the volume names the port may carry into audit
// details and answers: the engine's own volume-name grammar (providers/
// container 的解析面钉同一文法)。A name outside it is a misbehaving adapter
// — typed INTERNAL, never an audit write with unbounded bytes.
var engineVolumeNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,254}$`)

// registerableVolumeNames admits a port-supplied listing for audit/answer
// registration: every name must ride the engine grammar (fail-closed on a
// misbehaving adapter, drive 的 Known=false 无错防御同款姿态)。
func registerableVolumeNames(names []string) ([]string, error) {
	for _, name := range names {
		if !engineVolumeNameRe.MatchString(name) {
			return nil, errsInternal(fmt.Sprintf("apps: volume read-back carried name %q outside the engine volume-name grammar", name))
		}
	}
	return names, nil
}

// residualAuditDetails registers the proven engine-volume residue into one
// audit details map (naslo-mcod). A proven-empty listing registers nothing —
// the no-residue settlement stays byte-identical to the pre-mcod shape. The
// name list is bounded by the audit detail value budget (512 bytes); the
// exact total rides residual_volume_count, so a truncated list never loses
// the residue fact.
func residualAuditDetails(details map[string]string, names []string) {
	if len(names) == 0 {
		return
	}
	details["residual_volume_count"] = strconv.Itoa(len(names))
	joined := strings.Join(names, ",")
	if len(joined) <= 512 {
		details["residual_volumes"] = joined
		return
	}
	const nameBudget = 448 // leave the truncation marker room inside 512
	bounded := make([]string, 0, len(names))
	used := 0
	for _, name := range names {
		if used+len(name)+1 > nameBudget {
			break
		}
		bounded = append(bounded, name)
		used += len(name) + 1
	}
	details["residual_volumes"] = strings.Join(bounded, ",") +
		fmt.Sprintf(",(+%d more; residual_volume_count carries the exact total)", len(names)-len(bounded))
}
