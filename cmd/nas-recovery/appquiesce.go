// appquiesce.go — 安全模式的应用面适配(cmd/nas-recovery 组合根):
// 把 internal/domain/apps 的生命周期权威适配成 recovery.AppQuiescer 消费
// 缝。archtest 规则 (a) 禁止域间 import,适配只能住在本组合根(它允许
// import 一切);装配姿势逐字对照 internal/managercore/appswiring.go 的
// 生产链路(apps 是 Manager 域,两进程拓扑 §1.1):
//
//	container.Provider(docker compose 引擎腿,executil 编译期类)
//	  → appsruntime.New(provider)(三值回执适配)
//	  → apps.NewService(db, Config{Runtime})(生命周期门:Active/Official)
//
// 与生产装配的两处差别,都注明缘由:安全模式只 Down 不 Up,不经
// IsolationRuntime(隔离是启动时性质,拒启缝门控的是 Up/Upgrade);
// docker 二进制缺席 = Runtime nil 的诚实缺席——每个 compose 应用的事实
// 落 typed DEPENDENCY_BLOCKED 的 failed,由域内事实表如实呈现,绝不折算
// 成全绿(生产装配同款裁决)。Registry 与 managercore 的 composeSpecRegistry 同款
// 惰性绑定(构造序:provider 需要 registry,registry 的解析面需要 svc)。
package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"

	"naslo/internal/domain/apps"
	"naslo/internal/domain/recovery"
	"naslo/internal/errs"
	"naslo/internal/providers/container"
	"naslo/internal/providers/container/appsruntime"
	"naslo/internal/sqlite"
)

// newAppsQuiescer 装配生产缝:打开控制库(不 bootstrap:缺席/异库/中断
// 都是 sqlite 的 typed RECOVERY_REQUIRED 拒绝——安全模式是已安装系统的
// 动词),经惰性 registry 挂上 docker compose 引擎腿。dockerBin 显式
// 注入(生产=exec.LookPath("docker");测试注入 "" 得到 Runtime nil 的
// 诚实缺席臂,hermetic)。
func newAppsQuiescerFor(dataDir, dockerBin string) (recovery.AppQuiescer, error) {
	db, err := sqlite.Open(sqlite.Config{
		Path: filepath.Join(dataDir, recovery.ControlDBFileName),
	})
	if err != nil {
		return nil, err
	}
	reg := &recoveryAppRegistry{}
	cfg := apps.Config{
		DataRoot:    filepath.Join(dataDir, recovery.AppsDirName),
		ComposeRoot: filepath.Join(dataDir, recovery.AppsComposeDirName),
	}
	if dockerBin != "" {
		container.RegisterClasses(dockerBin)
		provider, err := container.New(container.Config{Bin: dockerBin, Registry: reg})
		if err != nil {
			return nil, fmt.Errorf("nas-recovery: container provider: %w", err)
		}
		cfg.Runtime = appsruntime.New(provider)
	}
	svc, err := apps.NewService(db, cfg)
	if err != nil {
		return nil, err
	}
	reg.bind(svc)
	return &appsQuiescer{svc: svc}, nil
}

// newAppsQuiescer 是生产入口(docker 二进制定位缺席 = "";诚实缺席)。
func newAppsQuiescer(dataDir string) (recovery.AppQuiescer, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		bin = ""
	}
	return newAppsQuiescerFor(dataDir, bin)
}

// recoveryAppRegistry 把 container.Registry 的 appID → compose 文件解析
// 缝到 apps 域的产品记录(managercore 的 composeSpecRegistry 同款惰性绑定;域
// 记录是唯一事实源,不在组合根复制 compose 路径)。
type recoveryAppRegistry struct {
	mu  sync.RWMutex
	svc *apps.Service
}

func (r *recoveryAppRegistry) bind(svc *apps.Service) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.svc != nil {
		panic("nas-recovery assembly: apps compose registry is already bound")
	}
	r.svc = svc
}

// Lookup 实现 container.Registry。无 compose 面的记录与未知 uid 同答
// !ok——provider 据此 typed NOT_FOUND,域层生命周期门在此之前已把关。
// 已接管实例(naslo-q8s4p)携带行上记录的原项目名:寻址词只来自记录
// (managercore composeSpecRegistry 同款)。
func (r *recoveryAppRegistry) Lookup(ctx context.Context, appID string) (container.Spec, bool, error) {
	r.mu.RLock()
	svc := r.svc
	r.mu.RUnlock()
	if svc == nil {
		return container.Spec{}, false, nil
	}
	a, err := svc.GetApp(ctx, appID)
	if err != nil {
		return container.Spec{}, false, err
	}
	if a.ComposePath == "" {
		return container.Spec{}, false, nil
	}
	spec := container.Spec{AppID: appID, ComposeFile: a.ComposePath}
	if a.Management == apps.ManagementTakenOver && a.ComposeProject != "" {
		spec.ProjectOverride = a.ComposeProject
	}
	return spec, true, nil
}

// appsQuiescer 是 recovery.AppQuiescer 的生产实现:对全部 Active 应用
// 逐一处置并产出诚实事实。一个应用的失败不塌整轮(逐应用三态);列举
// 本身的硬错误(库拒载)原样上抛——进入零写入,拒绝即无副作用。
type appsQuiescer struct {
	svc *apps.Service
}

func (q *appsQuiescer) QuiesceSafeMode(ctx context.Context) ([]recovery.SafeModeAppFact, error) {
	list, err := q.svc.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]recovery.SafeModeAppFact, 0, len(list))
	for _, a := range list {
		fact := recovery.SafeModeAppFact{UID: a.UID, Name: a.Name, Kind: a.Kind}
		switch a.Kind {
		case apps.KindOfficial:
			// Official 的生命周期归其专用集成代码(naslo-6xx.4):通用
			// 路径诚实 withheld,不冒充停止(域内不变量同此钉)。
			fact.Outcome = recovery.AppStopWithheld
			fact.Detail = "official integrated app lifecycle is owned by its dedicated integration code"
		case apps.KindExternalCompose:
			// naslo-q8s4p 接管重裁,两类分别处置:
			fact.AutonomousStartRemains = true
			if a.Management != apps.ManagementTakenOver {
				// 未接管:通用路径无停止权威(域 lifecycle 门 typed 拒绝,
				// naslo-yqg5 语义)——withheld 是诚实词(有权面之外,不
				// 冒充停止;Official 同词),不再调用注定被拒的 Stop 伪造
				// 一次「失败的尝试」。compose restart 策略仍在用户原文件
				// 的事实照旧如实登记(自主自启未被禁用)。
				fact.Outcome = recovery.AppStopWithheld
				fact.Detail = "lifecycle verbs require the explicit takeover; management is by discovery/observe only"
				out = append(out, fact)
				continue
			}
			// 已接管:可被安全模式停(down 按行上记录的原项目名驱动)。
			// 停下的是实例,不是该应用的自启能力——compose restart 策略
			// 仍在用户原文件里,诚实登记 AutostartPrevented=false 且
			// AutonomousStartRemains=true(域内不变量钉死;不冒充禁用)。
			fact.TakenOver = true
			r, err := q.svc.Stop(ctx, a.UID)
			switch {
			case err != nil:
				// 确定性 typed 拒绝(Runtime 缺席的诚实降级、生命周期
				// 门):能力如实缺席,不是全绿,也不是「结果不明」。
				fact.Outcome = recovery.AppStopFailed
				fact.Detail = err.Error()
			case r.Known && r.Err != nil:
				// 已观察的确定失败(引擎报错)。
				fact.Outcome = recovery.AppStopFailed
				fact.Detail = r.Err.Error()
			case r.Known:
				// 引擎读回证明已停(原项目 down:已缺席项目是干净的
				// Known=true)。
				fact.Outcome = recovery.AppStopStopped
				fact.Stopped = true
			default:
				// 不可证(腿已 park):结果不明,先观察,绝不折成失败
				// 或成功(原则 3/4)。
				fact.Outcome = recovery.AppStopUncertain
				fact.Detail = fmt.Sprintf("container teardown is unprovable (parked=%v)", r.Parked)
			}
		case apps.KindGeneric:
			r, err := q.svc.Stop(ctx, a.UID)
			switch {
			case err != nil:
				// 确定性 typed 拒绝(Runtime 缺席的诚实降级、生命周期
				// 门):能力如实缺席,不是全绿,也不是「结果不明」。
				fact.Outcome = recovery.AppStopFailed
				fact.Detail = err.Error()
			case r.Known && r.Err != nil:
				// 已观察的确定失败(引擎报错)。
				fact.Outcome = recovery.AppStopFailed
				fact.Detail = r.Err.Error()
			case r.Known:
				// 引擎读回证明已停(compose down:已缺席项目是干净的
				// Known=true)。Generic 停机即禁自启(down 移除了引擎
				// 可重启的容器,模式 marker 持久化)。
				fact.Outcome = recovery.AppStopStopped
				fact.Stopped = true
				fact.AutostartPrevented = true
			default:
				// 不可证(腿已 park):结果不明,先观察,绝不折成失败
				// 或成功(原则 3/4)。
				fact.Outcome = recovery.AppStopUncertain
				fact.Detail = fmt.Sprintf("container teardown is unprovable (parked=%v)", r.Parked)
			}
		default:
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("apps row %s carries kind %q outside the vocabulary", a.UID, a.Kind))
		}
		out = append(out, fact)
	}
	return out, nil
}
