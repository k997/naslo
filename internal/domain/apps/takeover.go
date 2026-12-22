package apps

// takeover.go — 导入 ExternalCompose 实例的显式生命周期接管(naslo-q8s4p,
// 2026-11-16 用户裁决):导入实例保持只读登记,生命周期经显式「接管」动作
// 解禁;接管后升级/停止/拆除按行的 compose_project(导入时现场核验过的原
// compose 项目名)驱动,接管事实落审计与实例状态。
//
// # 为什么是显式动作而不是导入即接管(naslo-yqg5 的教训)
//
// 导入的契约是「不转换不改写」:NAS 从不复制/改写用户原文件,登记是纯
// 观察面的起点。接管把一个用户自管栈的启停/升级/拆除权交给 NAS——那是对
// 用户运行中实例的权威动作(up 会按文件现状重建容器、down 会拆除原栈),
// 必须是用户显式确认的一次决定,永不随导入静默发生。
//
// # 门序(每一步 typed,零效应可重试)
//
//	confirm 布尔门 → Active 加载(Official 已拒,Generic 无义)→ If-Match
//	版本锚 → 未接管前置 + 原项目名锚在行 → observer 现场重验(项目仍在跑
//	+ 声明证据逐容器与登记路径一致)→ 用户文件现解析过网络边界门 →
//	安全姿态门(41uf1,豁免开关同导入形状)→ 授权审计 → 单写事务 CAS
//	(management='TakenOver' + 版本前进,审计同行落库)→ 写后必观察。
//
// # 漂移语义(naslo-yqg5 裁决「防同名继承」的接管侧镜像)
//
// 导入时的身份锚是容器 ID 全集,但导入不落库容器 ID(接管时无法按 ID
// 全集重验)。接管的现场重验用两个可证事实:项目仍在跑(运行容器集合
// 携带该 project 锚,非空)且声明证据逐容器与登记的 compose 路径一致。
// 两者任一失守 = 该项目在导入后被删建/换代/改声明——typed
// DEPENDENCY_BLOCKED,要求重新发现并重新导入确认,绝不带着漂移的事实
// 接管引擎权威(原则 4:结果不明先观察,不盲写)。
//
// # 边界默认(裁决词面内的最小竖切,实现注释钉明)
//
//   - 接管实例的升级走 Generic 档(provider pull+收敛,无 upgrade journal、
//     不享 naslo-vpve 的跨版本恢复保证);该范围注记由 UI 呈现,域层不改
//     Upgrade 的形状。
//   - 接管时复核一次网络/姿态门(用户文件可能被外部改动;漂移检测是异步
//     面,权威动作前的现解析是同步面)。
//   - 不提供归还(untakeover)动词:解除管理走既有 Uninstall(停止管理,
//     拆除按原项目名可证),接管没有逆动词。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// TakeOver 显式接管一个导入实例的生命周期。expectedVersion 是调用方读到
// 的 entity_version(If-Match 锚,锚漂移 RESOURCE_VERSION_CONFLICT 重读
// 重确认,绝不自动重试);confirmTakeover 是显式确认门(false = typed
// PRECONDITION_REQUIRED,零效应);acceptSecurityDeviations 是高危安全
// 姿态的显式豁免开关(41uf1 同款形状:默认拒绝,显式接受方可接管,接受
// 清单落审计)。
func (s *Service) TakeOver(ctx context.Context, uid string, expectedVersion int64,
	confirmTakeover, acceptSecurityDeviations bool, callers ...AuditContext) (App, error) {
	caller := appsAuditCaller(callers)
	unlock := s.verbs.lock(uid)
	defer unlock()

	// 确认布尔门(Upgrade 的 confirmUpgrade 同形):接管是在用户自管栈上
	// 行使权威的动作,零效应拒绝先行于一切观察。
	if !confirmTakeover {
		err := errs.E(errs.CodePreconditionRequired,
			"taking over an imported compose app grants NAS authority to start, stop, upgrade and tear down the user's running stack; it requires the explicit confirmation",
			"uid", uid, "confirmTakeover", "false")
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}

	a, err := s.loadActiveApp(ctx, uid)
	if err != nil {
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}
	// 接管只对导入实例有意义:Generic 的引擎身份本就是派生命名(无接管
	// 一说),Official 的生命周期归其专用集成代码(loadActiveApp 已拒,
	// 此处是词面防御)。
	if a.Kind != KindExternalCompose {
		err := errs.E(errs.CodeNotImplemented,
			fmt.Sprintf("lifecycle takeover is an imported-compose verb; app %s is %s and its lifecycle is already owned by its own path", uid, a.Kind),
			"uid", uid, "kind", a.Kind)
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}
	if a.EntityVersion != expectedVersion {
		// If-Match 锚漂移:调用方确认的世界已被移动——报当前事实,拒绝旧
		// 提交(Upgrade/classifyAppVersionConflict 同型;§4.3)。
		var conflict error
		if rerr := s.db.Read(ctx, func(q sqlite.Querier) error {
			conflict = classifyAppVersionConflict(ctx, q, uid, expectedVersion)
			return nil
		}); rerr != nil {
			return App{}, rerr
		}
		return App{}, errors.Join(conflict, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, conflict, nil))
	}
	if a.Management == ManagementTakenOver {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s is already taken over; its lifecycle verbs are served at the recorded compose project %q", uid, a.ComposeProject),
			"uid", uid, "management", a.Management)
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}
	// 原项目名锚前置:锚空 = 存量导入行(升格前登记,只在审计 detail 里
	// 带过项目名)。没有锚就没有寻址词,接管无从谈起——重新发现并重新
	// 导入(ImportRunning 会写下锚)是唯一路径。
	if a.ComposeProject == "" {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s has no recorded compose project anchor; re-run discovery and import the running instance again to record it, then take over", uid),
			"uid", uid, "composeProject", "")
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}

	// 现场重验(观察缝接线门;nil 是诚实缺席,不伪装重验通过)。
	if s.observer == nil {
		err := errs.E(errs.CodeDependencyBlocked,
			"no container engine observer is wired; the takeover cannot re-verify the running instance",
			"uid", uid)
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}
	r := s.observer.EngineContainers(ctx)
	if !r.Known {
		if r.Err == nil {
			// Port contract defense: an unprovable listing without its typed
			// degradation is a misbehaving adapter — never an all-clear.
			err := errsInternal("apps: engine observer returned an unprovable listing with no error")
			return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
		}
		return App{}, errors.Join(r.Err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, r.Err, nil))
	}
	// 项目仍在跑 + 声明证据逐容器一致(两事实,见文件头漂移语义)。
	var live []EngineContainer
	for _, c := range r.Containers {
		if c.Project == a.ComposeProject {
			live = append(live, c)
		}
	}
	if len(live) == 0 {
		err := errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("no running container carries compose project %s; the imported instance moved under the caller — re-run discovery and re-confirm (re-import)", a.ComposeProject),
			"uid", uid, "project", a.ComposeProject)
		return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
	}
	for _, c := range live {
		if c.MultiFileCompose {
			err := errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("container %s records multiple compose config files; the single registered declaration cannot be proven", c.ID),
				"uid", uid, "containerId", c.ID)
			return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
		}
		if c.ComposePath != a.ComposePath {
			err := errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("container %s runs from compose file %q, not the registered %q; the declaration evidence disagrees — re-run discovery and re-confirm (re-import)",
					c.ID, c.ComposePath, a.ComposePath),
				"uid", uid, "containerId", c.ID, "evidence", c.ComposePath, "registered", a.ComposePath)
			return App{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, err, nil))
		}
	}

	// 用户文件现解析(文件可能被外部改动;漂移检测是异步呈现面,权威
	// 动作前的同步门是这里):网络边界门 + 安全姿态门(41uf1,ownRoots =
	// 用户原文件所在目录——接管后的引擎动作仍以该文件为声明,姿态随文件
	// 走,与导入同一裁决)。
	model, perr := s.precheck().Precheck(ctx, ComposeInput{Path: a.ComposePath})
	if perr != nil {
		return App{}, errors.Join(perr, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, perr, nil))
	}
	if nerr := refuseCrossBoundaryNetworks(model); nerr != nil {
		return App{}, errors.Join(nerr, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, nerr, nil))
	}
	ownRoots := []string{filepath.Dir(a.ComposePath)}
	deviations, derr := refuseUnadmittedSecurityPosture(model, ownRoots, acceptSecurityDeviations)
	if derr != nil {
		return App{}, errors.Join(derr, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, derr, nil))
	}
	digest, derr := composeDeclarationDigest(model)
	if derr != nil {
		return App{}, errors.Join(derr, s.recordAppsPreflight(ctx, caller, auditActionAppComposeTakeover, uid, derr, nil))
	}

	// 授权审计(权威动作分派前的事实登记)。
	authorized := map[string]string{
		"phase": "authorized", "project": a.ComposeProject, "compose_path": a.ComposePath,
		"declaration_digest": digest,
	}
	if len(deviations) > 0 {
		authorized["security_deviations"] = strings.Join(deviations, ";")
	}
	if caller.ActorID != "" {
		authorized["confirmed_by"] = caller.ActorID
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppComposeTakeover, uid, auditResultOK, authorized); err != nil {
		return App{}, fmt.Errorf("apps: takeover audit authorization failed before the record write: %w", err)
	}

	// 单写事务:CAS(management='TakenOver' + 版本前进;WHERE 再钉行内全部
	// 前置,竞态免疫)+ 审计完成腿同行落库(审计失败回滚整写)。
	now := time.Now()
	var updated App
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).TakeOverAppCAS(ctx, opdb.TakeOverAppCASParams{
			UpdatedAt: jsonx.FormatTime(now), ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: takeover app affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.Management = ManagementTakenOver
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "take over app")
		if err != nil {
			return err
		}
		updated = observed
		details := map[string]string{
			"phase": "completed", "project": a.ComposeProject, "compose_path": a.ComposePath,
			"declaration_digest": digest,
		}
		if len(deviations) > 0 {
			details["security_deviations"] = strings.Join(deviations, ";")
		}
		if caller.ActorID != "" {
			details["confirmed_by"] = caller.ActorID
		}
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppComposeTakeover, uid, auditResultOK, details)
	})
	if err != nil {
		// CAS 未命中(锚漂移)时归因到当前事实;完成腿审计失败随错误上抛,
		// 不把写失败说成成功。
		details := map[string]string{
			"phase": "completed", "reason": auditReason(err),
			"project": a.ComposeProject, "compose_path": a.ComposePath,
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppComposeTakeover, uid, auditResultFailed, details); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("apps: persist takeover failure audit: %w", auditErr))
		}
		return App{}, err
	}
	return updated, nil
}
