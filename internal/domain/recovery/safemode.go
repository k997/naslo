package recovery

// safemode.go — 安全模式(naslo-i3gp):architecture.md §13 :514 逐字——
//
//	「安全模式禁止 NAS 管理的第三方应用自动启动,并可明确停止有权管理
//	 的实例;External App 自主启动不能假装已被禁用。」
//
// # 语义设计(三条逐句对照)
//
//  1. 「禁止 NAS 管理的第三方应用自动启动」——NAS 管理的应用(Generic)
//     的自启有两个来源:引擎按 compose restart 策略重启已存在的容器,与
//     NAS 侧未来的任何自动启动路径。本域的执法面是双重的:进入时经缝
//     对有权管理的实例执行停止(compose down 移除容器——引擎重启策略
//     对不存在的容器无话可说),并把模式写成**持久 marker**(数据目录内
//     recovery/safe-mode.json,0600,重启后仍在):LoadSafeMode 是唯一的
//     读面,也是开机路径(nasd)在自动启动任何 NAS 管理应用前必须先问的
//     机器可读事实。安全模式期间,恢复域自身永不调用任何 Up。
//  2. 「可明确停止有权管理的实例」——进入语义自带停止:缝对全部 Active
//     非 Official 应用逐一执行停止(有权管理 = apps 通用生命周期门所辖;
//     Official 的生命周期归其专用集成代码,诚实 withheld 不冒充)。
//     停止是进入的伴生动作,不需要单独动词;失败/不可证逐应用三态如实
//     (stopped/failed/uncertain/withheld),绝不折算成全绿。
//  3. 「External App 自主启动不能假装已被禁用」——ExternalCompose 的
//     compose 文件是用户原文件(NAS 从不改写),其自主自启能力不受本
//     模式结构约束。域内不变量钉死(naslo-q8s4p 接管重裁,两类分别钉):
//     Kind=ExternalCompose 的事实必须 AutonomousStartRemains=true 且
//     AutostartPrevented=false;未接管实例另钉 withheld-class(通用路径
//     无停止权威),已接管实例可被停(stopped/failed/uncertain)但停的
//     是实例、不是自启能力——缝谎报即 typed INTERNAL,「假装已禁用」的
//     回执在结构上出不了本域。
//
// # 进入/退出/持久化(架构未钉处,保守裁决,注释钉明)
//
//   - 进入显式:Confirm=false 是 typed PRECONDITION_REQUIRED,零效应
//     (缝一次都不被调);进入语义幂等收敛——已在模式中重跑(带确认)
//     保留最初 enteredAt、重驱缝、更新事实,中断的进入由重跑修复
//     (marker 先行纪律不需要:停止可逆、Down 幂等,崩溃窗口由重跑
//     收敛;marker 的事实只反映一次已完成的 quiesce)。
//   - 退出显式:Confirm=false 拒绝;非活动拒绝;退出只摘 marker,绝不
//     重启任何应用——应用恢复由模式解除后的显式用户动作承担。
//   - 永不自动退出:没有 TTL、没有跟随 NAS 启动的自动解除;模式存续
//     以 marker 文件为唯一事实(进程重启后重读即恢复语义)。
//   - 替库进行中(commit marker 在场/不明)进入是 typed
//     RECOVERY_REQUIRED 拒绝:先收完恢复窗,再谈安全模式。
//
// # 域间方向
//
// archtest 规则 (a):domain 互不 import。apps 词汇(Generic/Official/
// ExternalCompose)在此 redeclare(出处 internal/domain/apps/app.go,
// 漂移由 cmd/nas-recovery 适配钉测对齐,layout.go 同款姿势);应用面的
// 消费经 AppQuiescer 消费侧缝,由 cmd/nas-recovery 装配适配(apps.Service
// 的 ListApps/Stop + 容器引擎腿),nil 缝 = typed INTERNAL,不静默降级。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// SafeModeFileName 是安全模式 marker 相对数据目录的路径(wire 契约,
// 与 commit marker 同住恢复工作目录)。
const SafeModeFileName = RecoveryDirName + "/safe-mode.json"

// safeModeSchemaVersion 守 marker 文档格式(格式漂移=typed 拒绝,不猜)。
const safeModeSchemaVersion = 1

// 应用类别词汇(redeclare,出处 internal/domain/apps/app.go;archtest
// 规则 (a) 禁止域间 import,域间词汇经装配钉测对齐)。
const (
	safeModeKindGeneric         = "Generic"
	safeModeKindOfficial        = "Official"
	safeModeKindExternalCompose = "ExternalCompose"
)

// 逐应用停止结局的封闭词表(三态结果,原则 3;withheld 是「有权面之外」
// 的诚实第四态——Official 的生命周期不经通用路径)。
const (
	AppStopStopped   = "stopped"   // 引擎读回证明已停;Generic 附带禁自启
	AppStopFailed    = "failed"    // 已观察的确定失败
	AppStopUncertain = "uncertain" // 不可证(腿已 park):结果不明,先观察
	AppStopWithheld  = "withheld"  // 有权面之外(Official),不冒充停止
)

// SafeModeAppFact 是一个应用在安全模式进入时的诚实事实。
type SafeModeAppFact struct {
	UID     string `json:"uid"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Outcome string `json:"outcome"`
	// Stopped:实例已停止(引擎读回证明)。与 Outcome 一致性由域内
	// 不变量钉死(Stopped == (Outcome == AppStopStopped))。
	Stopped bool `json:"stopped"`
	// AutostartPrevented:自动启动已被阻止(Generic 停止即成立:容器
	// 已移除 + 模式 marker 持久化)。
	AutostartPrevented bool `json:"autostartPrevented"`
	// AutonomousStartRemains:External App 的自主自启仍在——诚实呈现
	// 的载体;域内不变量钉死 ExternalCompose(接管与否)恒为 true 且
	// AutostartPrevented 恒为 false(架构 :514 第三腿)。
	AutonomousStartRemains bool `json:"autonomousStartRemains"`
	// TakenOver 是该导入实例的接管事实(naslo-q8s4p,apps.management 的
	// 投影;词汇在域内 redeclare,漂移由 cmd/nas-recovery 适配钉测对齐)。
	// 未接管:通用路径无停止权威(withheld-class,同 Official 的诚实词);
	// 已接管:可被安全模式停,但 compose restart 策略仍在用户原文件——
	// 停下的是实例,不是该应用的自启能力,如实登记(不冒充禁用)。
	TakenOver bool `json:"takenOver,omitempty"`
	// Detail 是失败/不可证/withheld 的原因短语(词句,不含值内容)。
	Detail string `json:"detail,omitempty"`
}

// AppQuiescer 是安全模式对应用面的消费侧缝(接口声明在消费域,实现由
// cmd/nas-recovery 装配适配;apps.Service 的 ListApps/Stop 是生产实现)。
// 返回的每一事实必须过域内不变量(见 validateSafeModeFacts);硬错误
// (列举不可能,如控制库拒载)原样上抛——进入零写入,拒绝即无副作用。
type AppQuiescer interface {
	QuiesceSafeMode(ctx context.Context) ([]SafeModeAppFact, error)
}

// SafeModeState 是安全模式的持久事实(marker 文档形态 = 读回形态)。
// marker 在场 = 活动态;LoadSafeMode 返回 nil = 非活动。
type SafeModeState struct {
	SchemaVersion int               `json:"schemaVersion"`
	EnteredAt     string            `json:"enteredAt"`
	UpdatedAt     string            `json:"updatedAt"`
	Reason        string            `json:"reason,omitempty"`
	Apps          []SafeModeAppFact `json:"apps"`
}

// SafeModeOptions 是进入输入。
type SafeModeOptions struct {
	// Confirm 是显式确认门(false = typed PRECONDITION_REQUIRED,零效应)。
	Confirm bool
	// Reason 是操作员留下的进入缘由(原样入 marker,本机 0600 文件)。
	Reason string
	// Apps 是应用面消费缝;nil = typed INTERNAL(装配缺件不静默降级)。
	Apps AppQuiescer
}

// SafeModeExitOptions 是退出输入。
type SafeModeExitOptions struct {
	Confirm bool
}

// safeModePath 是 marker 在数据目录下的路径。
func safeModePath(dataDir string) string {
	return filepath.Join(dataDir, filepath.FromSlash(SafeModeFileName))
}

// LoadSafeMode 读安全模式持久事实;(nil, nil)=非活动。解不开、schema
// 不认识、时间戳坏 = typed RECOVERY_REQUIRED——marker 面的未知与库面
// 的未知同权,绝不猜;这也是开机路径消费本状态的 fail-closed 语义。
func LoadSafeMode(dataDir string) (*SafeModeState, error) {
	raw, err := os.ReadFile(safeModePath(dataDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("recovery: read safe-mode marker: %w", err)
	}
	var m SafeModeState
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, recoveryRequired(
			"safe-mode marker does not decode; refusing to act on this data directory",
			"cause", err.Error())
	}
	if m.SchemaVersion != safeModeSchemaVersion {
		return nil, recoveryRequired(
			"safe-mode marker schemaVersion is not supported",
			"schemaVersion", fmt.Sprint(m.SchemaVersion))
	}
	if _, err := jsonx.ParseTime(m.EnteredAt); err != nil {
		return nil, recoveryRequired("safe-mode marker carries a corrupt enteredAt")
	}
	if _, err := jsonx.ParseTime(m.UpdatedAt); err != nil {
		return nil, recoveryRequired("safe-mode marker carries a corrupt updatedAt")
	}
	if err := validateSafeModeFacts(m.Apps); err != nil {
		return nil, err
	}
	return &m, nil
}

// EnterSafeMode 进入安全模式:确认门 → 恢复窗检查 → 缝停止有权管理的
// 实例并收集诚实事实 → marker 落盘(0600、原子写、属主对齐)→ 写后必
// 观察。已在模式中:幂等收敛(保留最初 enteredAt,重驱缝)。永不自动
// 退出;退出见 ExitSafeMode。
func EnterSafeMode(ctx context.Context, dataDir string, opts SafeModeOptions) (SafeModeState, error) {
	if !opts.Confirm {
		return SafeModeState{}, errs.E(errs.CodePreconditionRequired,
			"entering safe mode stops managed app instances and requires the explicit confirmation",
			"confirm", "false")
	}
	if opts.Apps == nil {
		return SafeModeState{}, errs.E(errs.CodeInternal,
			"safe mode requires the app quiesce seam; the assembly wired none (refusing to pretend apps are stopped)")
	}
	// 恢复窗:替库进行中/不明一律拒绝(先收完恢复窗)。
	if m, err := LoadCommitMarker(dataDir); err != nil {
		return SafeModeState{}, err
	} else if m != nil {
		return SafeModeState{}, recoveryRequired(
			"a database restore is pending (commit marker present); finish or roll it back before entering safe mode")
	}

	existing, err := LoadSafeMode(dataDir)
	if err != nil {
		return SafeModeState{}, err
	}

	// 停止与事实收集:缝的硬错误原样上抛(此刻零写入,拒绝即无副作用;
	// 逐应用的三态失败不是硬错误,由事实表如实携带)。
	facts, err := opts.Apps.QuiesceSafeMode(ctx)
	if err != nil {
		return SafeModeState{}, err
	}
	if err := validateSafeModeFacts(facts); err != nil {
		return SafeModeState{}, err
	}

	entered := jsonx.FormatTime(time.Now())
	if existing != nil {
		entered = existing.EnteredAt // 收敛语义:模式始于第一次进入
	}
	state := SafeModeState{
		SchemaVersion: safeModeSchemaVersion,
		EnteredAt:     entered,
		UpdatedAt:     jsonx.FormatTime(time.Now()),
		Reason:        opts.Reason,
		Apps:          facts,
	}
	if existing != nil && state.Reason == "" {
		state.Reason = existing.Reason
	}
	if err := writeSafeModeMarker(dataDir, state); err != nil {
		return SafeModeState{}, err
	}
	// 写后必观察:重读磁盘事实与回执对账,不过即 UNCERTAIN,绝不折成
	// 伪终态。
	disk, err := LoadSafeMode(dataDir)
	if err != nil {
		return SafeModeState{}, err
	}
	if disk == nil || disk.EnteredAt != state.EnteredAt || disk.UpdatedAt != state.UpdatedAt ||
		len(disk.Apps) != len(state.Apps) {
		return SafeModeState{}, errs.E(errs.CodeOperationUncertain,
			"safe-mode marker did not read back as written; verify the marker by hand before trusting the state",
			"path", SafeModeFileName)
	}
	return state, nil
}

// ExitSafeMode 退出安全模式:确认门 → 活动态检查 → 摘 marker(目录
// fsync)→ 写后必观察(重读=nil)。退出绝不重启任何应用;应用恢复由
// 模式解除后的显式用户动作承担。
func ExitSafeMode(ctx context.Context, dataDir string, opts SafeModeExitOptions) (SafeModeState, error) {
	if !opts.Confirm {
		return SafeModeState{}, errs.E(errs.CodePreconditionRequired,
			"exiting safe mode lifts the autostart prohibition and requires the explicit confirmation",
			"confirm", "false")
	}
	existing, err := LoadSafeMode(dataDir)
	if err != nil {
		return SafeModeState{}, err
	}
	if existing == nil {
		return SafeModeState{}, errs.E(errs.CodeDependencyBlocked,
			"safe mode is not active; there is nothing to exit")
	}
	if err := os.Remove(safeModePath(dataDir)); err != nil && !os.IsNotExist(err) {
		return SafeModeState{}, fmt.Errorf("recovery: remove safe-mode marker: %w", err)
	}
	if err := syncDir(filepath.Dir(safeModePath(dataDir))); err != nil {
		return SafeModeState{}, err
	}
	// 写后必观察:marker 必须真的不在了。
	if m, err := LoadSafeMode(dataDir); err != nil {
		return SafeModeState{}, err
	} else if m != nil {
		return SafeModeState{}, errs.E(errs.CodeOperationUncertain,
			"safe-mode marker still readable after exit; verify the marker by hand before trusting the state",
			"path", SafeModeFileName)
	}
	return *existing, nil
}

// writeSafeModeMarker 以恢复面统一文件纪律落 marker(临时文件+0600+
// fsync+原子改名+属主对齐+父目录 fsync,marker.go 同款)。
func writeSafeModeMarker(dataDir string, m SafeModeState) error {
	p := safeModePath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return fmt.Errorf("recovery: create safe-mode marker dir: %w", err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("recovery: encode safe-mode marker: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeFileSync(p, raw, 0o600); err != nil {
		return err
	}
	if err := alignOwnership(p, dataDir); err != nil {
		return err
	}
	return syncDir(filepath.Dir(p))
}

// validateSafeModeFacts 是缝事实的域内不变量(架构 :514 的执法点):
// 词表封闭、一致性钉死、External 的自主自启永不被假装禁用。违规 =
// typed INTERNAL(缝在撒谎),整次进入拒绝、零写入。
func validateSafeModeFacts(facts []SafeModeAppFact) error {
	for i := range facts {
		f := &facts[i]
		switch {
		case f.UID == "":
			return errs.E(errs.CodeInternal, "safe-mode fact carries an empty app uid", "index", fmt.Sprint(i))
		case f.Kind != safeModeKindGeneric && f.Kind != safeModeKindOfficial && f.Kind != safeModeKindExternalCompose:
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("safe-mode fact carries app kind %q outside the vocabulary", f.Kind),
				"uid", f.UID, "kind", f.Kind)
		}
		switch f.Outcome {
		case AppStopStopped, AppStopFailed, AppStopUncertain, AppStopWithheld:
		default:
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("safe-mode fact carries outcome %q outside the vocabulary", f.Outcome),
				"uid", f.UID, "outcome", f.Outcome)
		}
		if f.Stopped != (f.Outcome == AppStopStopped) {
			return errs.E(errs.CodeInternal,
				"safe-mode fact stopped flag disagrees with its outcome",
				"uid", f.UID, "outcome", f.Outcome, "stopped", fmt.Sprint(f.Stopped))
		}
		switch f.Kind {
		case safeModeKindOfficial:
			// Official 的生命周期归专用集成代码:通用路径只能 withheld。
			if f.Outcome != AppStopWithheld {
				return errs.E(errs.CodeInternal,
					"an official integrated app was not stopped via the generic path; withheld is the only honest outcome",
					"uid", f.UID, "outcome", f.Outcome)
			}
		case safeModeKindGeneric:
			// 腿一:NAS 管理的第三方应用——停止即禁自启,两者同真同假。
			if f.Outcome == AppStopWithheld {
				return errs.E(errs.CodeInternal,
					"a Generic app is inside the managed lifecycle; it cannot be withheld",
					"uid", f.UID)
			}
			if f.AutostartPrevented != f.Stopped {
				return errs.E(errs.CodeInternal,
					"a Generic app's autostart prevention must equal its stopped fact (down removes the containers the engine could restart)",
					"uid", f.UID, "stopped", fmt.Sprint(f.Stopped), "autostartPrevented", fmt.Sprint(f.AutostartPrevented))
			}
			if f.AutonomousStartRemains {
				return errs.E(errs.CodeInternal,
					"a Generic app has no autonomous start of its own outside the managed lifecycle",
					"uid", f.UID)
			}
		case safeModeKindExternalCompose:
			// 腿三(naslo-q8s4p 重裁,两类分别钉):诚实呈现——External 的
			// 自主自启不被假装禁用。
			if !f.TakenOver {
				// 未接管:通用路径对它无停止权威(lifecycle 门 typed 拒绝,
				// naslo-yqg5 语义)——withheld 是诚实词(有权面之外,不冒充
				// 停止);failed 是历史 marker 词形(v084 前的适配产物,兼容
				// 旧安全模式标记的读回)。两类词都不冒充「停过」。
				if f.Outcome != AppStopWithheld && f.Outcome != AppStopFailed {
					return errs.E(errs.CodeInternal,
						"an imported ExternalCompose app that has not been taken over is outside the generic stop authority; withheld is the only honest outcome",
						"uid", f.UID, "outcome", f.Outcome)
				}
				if f.AutostartPrevented {
					return errs.E(errs.CodeInternal,
						"an ExternalCompose app's own restart policy is outside NAS authority; claiming its autostart disabled is the pretended-disable the architecture forbids",
						"uid", f.UID)
				}
				if !f.AutonomousStartRemains {
					return errs.E(errs.CodeInternal,
						"an ExternalCompose app keeps its autonomous start; the fact must say so",
						"uid", f.UID)
				}
				return nil
			}
			// 已接管:通用路径有停止权威(down 按行上原项目名可证)——
			// stopped/failed/uncertain 是真实结局,withheld 反而是谎报。
			if f.Outcome == AppStopWithheld {
				return errs.E(errs.CodeInternal,
					"a taken-over imported app is inside the managed stop authority; it cannot be withheld",
					"uid", f.UID)
			}
			if f.AutostartPrevented {
				return errs.E(errs.CodeInternal,
					"a taken-over imported app's compose restart policy still rides the user's own declaration; stopping the instance does not disable the app's own autostart, and claiming it disabled is the pretended-disable the architecture forbids",
					"uid", f.UID)
			}
			if !f.AutonomousStartRemains {
				return errs.E(errs.CodeInternal,
					"a taken-over imported app keeps its autonomous start; the fact must say so",
					"uid", f.UID)
			}
		}
	}
	return nil
}
