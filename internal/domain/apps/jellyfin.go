package apps

// jellyfin.go — 首个 Official Integrated App(媒体服务器 Jellyfin)的
// 专用控制面动词(naslo-6xx.4,architecture.md §7)。
//
// # 层位裁决(§7 逐字:"Official Integrated App 使用局部专用集成代码,
// 负责统一界面、生命周期、健康、权限、配置及 App-aware backup……不建设
// 统一 Integration SDK")
//
//   - 策展数据与应用专有知识(集成描述/compose 声明/健康探针契约/存储
//     映射声明)在 naslo/integrations/jellyfin:零持久化、零编排的普通
//     Go 数据与纯函数,是第二个官方集成复制的"结构样板";
//   - 专用动词在本文件(package apps):控制面就是本域既有机械——三段
//     纪律、事务外盘面步骤、补偿、RowsAffected 两段式、CAS、Runtime
//     接缝,全部包内私有;包外复刻等于分叉最易错的部分(lessons 原则
//     2/3)。集成代码"拥有生命周期"指语义归属,不指代码必须在域外。
//
// 两者之间没有任何共享接口/注册表/描述符加载器:一个官方集成 =
// integrations/ 下一个目录 + 本包里一个动词文件。第二个官方集成出现时
// 复制该形状新增代码,不为本样例预建框架(QNA F10)。kind=Official 的
// 通用路径保持 typed 拒绝(app.go Install / lifecycle.go loadActiveApp
// 的既有钉测不动)——官方集成不被"通用路径顺手服务",专用动词是唯一
// 入口(能力不完整就拒绝,原则 7 的正面)。
//
// app.go 对 ComposePath 的"(Official 为空)"注释描述的是通用路径现状;
// 本集成的应用有自己的 compose 面(QNA F3:Official 底层可仍用 Compose,
// 采纳 A),走同一托管布局 ComposeRoot/<uid>/compose.yaml,外部变化检测
// (ObserveCompose)对该面原样适用——用户改配置是呈现事实(QNA F11),
// 基线重置走既有 AcknowledgeCompose。
//
// # OriginSystem 种子处置(6xx.3 交接点)
//
// 本集成不注册 catalog 源:官方集成分发走集成代码 + NAS 升级通道,不是
// compose 目录订阅;Catalog.InstallFromCatalog 产物恒为 Generic,Official
// 不经该路径。OriginSystem 接缝留给"官方 Generic compose 源"的装配事实。
//
// # 升级顺序(策展裁决:先落声明、再证记录、最后收敛)
//
//	place 新 compose/.env(事务外,字节替换) → CAS 前进基线与版本
//	→ compose Up 收敛(引擎重建变更服务;数据面布局不动,配置经
//	/config 绑定跨升级保留)。
//
// naslo-vpve 分叉:跨版本升级(观测代际 != 策展目标代际)在上面的顺序
// 之前先过版本支持矩阵(integrations/jellyfin/upgrade.go)与 journal
// 事务(upgradejournal.go + upgradeofficial.go):拉取 → 放置(备份先
// 证明) → 快照资格 → 停旧 → 起新 → 验证 → 结算,每个故障窗口的相位与
// 恢复资格落库。同版本内的参数重声明没有数据面代际风险,走原路径。
//
// 中断语义诚实:place 后 CAS 前死 = 漂移面呈现 Changed(一次被中断的
// 升级本来就是"文件与基线不一致"的事实),CAS 后 Up 失败 = 记录已是新
// 声明而运行面收敛失败由回执如实上抛——不自动回滚旧声明(QNA F12:不
// 自动恢复官方配置)。升级参数是用户事实的重新声明(端口/容器身份/
// 媒体库),策展事实(镜像/结构)由集成代码自身升级携带——升级规则官方
// 维护(QNA F13),用户控制时机。
//
// # 外部媒体路径预检(naslo-2uf ②,用户裁决:typed 拒绝)
//
// MediaMounts 的宿主源(§5.5 Shared Folder 原目录)必须已存在且为目录:
// Install/Upgrade 在任何 compose 渲染/盘面步骤/引擎 spawn 之前逐条
// os.Stat 预检(fsops.go validateExternalMediaDir),缺席 typed NOT_FOUND、
// 非目录 typed SCHEMA_INVALID,不静默跳过、不预创建(NAS 不预创建媒体
// 源的既有纪律不变)。这条预检同时是"防引擎代建"的防线:缺席路径在
// spawn 前已拒,容器引擎永远看不到缺席 bind 源,"引擎把缺席路径建成空
// 目录"的形态不存在——缺席只能由用户先建好目录解决。语义照域既有路径
// 纪律(os.Stat 跟随符号链接,storage/mountprobe.go 引用先展开同款;
// 悬空链接按缺席拒)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// JellyfinInstallSpec 是 InstallJellyfin 的输入。HostPort 是宿主发布端口
// (必填:探针与连接信息都指向它);User 是容器身份(uid[:gid],必填:
// 实机钉出的权限事实——镜像缺省 root 会把 root 属主文件写进应用自有数据
// 目录,NAS 从此无法删除/备份;身份来源是调用方的显式声明,本域只准入
// 形状,jellyfin.ValidateUser);MediaMounts 是 §5.5 的媒体挂载声明集
// (可选,空 = 不挂媒体面):每个被选择的 Naslo Shared Folder 一张只读
// 挂载,宿主原目录按稳定 ID 挂进容器(容器内路径由 jellyfin.MediaTarget
// 纯派生——库创建的挂载参数与 compose 字节同源,§5.5"稳定、受控的挂
// 路径")。文法与去重在策展渲染处执行(jellyfin.Compose)。
type JellyfinInstallSpec struct {
	Name        string
	HostPort    int
	User        string
	MediaMounts []jellyfin.MediaMount
}

// jellyfinEnvParams 是本集成唯一的插值参数集(宿主端口 + 容器身份;策展
// 声明不兜底默认值,.env 必在)。
func jellyfinEnvParams(hostPort int, user string) map[string]string {
	return map[string]string{
		jellyfin.EnvHostPort: strconv.Itoa(hostPort),
		jellyfin.EnvUser:     user,
	}
}

// validateJellyfinPort pins the port shape before anything touches disk.
func validateJellyfinPort(port int) error {
	if port < 1 || port > 65535 {
		return errs.E(errs.CodeSchemaInvalid, "host port must be 1..65535", "field", "hostPort")
	}
	return nil
}

// validateMediaMounts 是 §5.5 挂载集的 naslo-2uf ② 预检(逐条宿主源必须
// 已存在且为目录;机制与依据见文件头"外部媒体路径预检")。Install/
// Upgrade 在 jellyfin.Compose 渲染之前调用——compose 渲染本身仍是纯
// 文法检查(策展包零盘面访问),真实存在性由本域动词在此处裁决。
func validateMediaMounts(media []jellyfin.MediaMount) error {
	for i, m := range media {
		if err := validateExternalMediaDir("media", i, m.HostPath); err != nil {
			return err
		}
	}
	return nil
}

// InstallJellyfin 安装首个官方集成应用:三段纪律与 Install 同款(lessons
// 原则 3)——纯校验 → 事务外盘面步骤(声明放置、.env 放置、数据目录与
// config/cache 子目录)→ 单写事务落 Official 行。数据目录恒为默认布局
// DataRoot/<uid>(应用自有数据面;无 CustomDataDir:官方集成的配置面由
// NAS 托管,§7 的"换已有路径"是 Generic 向导参数,不是本样例的面)。
// 失败补偿只摘本次创建的制品(托管 compose 目录 + 默认数据目录),绝不
// 触碰用户路径。
func (s *Service) InstallJellyfin(ctx context.Context, spec JellyfinInstallSpec, callers ...AuditContext) (app App, err error) {
	spec.Name = strings.TrimSpace(spec.Name)
	switch {
	case spec.Name == "":
		return App{}, errs.E(errs.CodeSchemaInvalid, "app name must not be empty", "field", "name")
	case len(spec.Name) > MaxSourceNameBytes:
		return App{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("app name exceeds the %d-byte budget", MaxSourceNameBytes), "field", "name")
	}
	if err := validateJellyfinPort(spec.HostPort); err != nil {
		return App{}, err
	}
	if err := jellyfin.ValidateUser(spec.User); err != nil {
		return App{}, err
	}
	// naslo-2uf ②:媒体宿主源先在场(typed 预检在任何渲染/盘面/spawn
	// 之前;防引擎代建的防线,见文件头)。
	if err := validateMediaMounts(spec.MediaMounts); err != nil {
		return App{}, err
	}

	uid := ids.NewUID("app-")
	dataDir := filepath.Join(s.dataRoot, uid)
	compose, err := jellyfin.Compose(dataDir, spec.MediaMounts)
	if err != nil {
		return App{}, err
	}
	now := time.Now()
	app = App{
		UID:                uid,
		Name:               spec.Name,
		Kind:               KindOfficial,
		Status:             StatusActive,
		ComposePath:        filepath.Join(s.composeRoot, uid, composeFileName),
		ComposeFingerprint: hashContent(compose),
		DataDir:            dataDir,
		EntityVersion:      1,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	installAudit := appInstallAudit{
		caller: appsAuditCaller(callers),
		action: auditActionAppInstall,
		details: map[string]string{
			"source_ref": "official:jellyfin",
			"app_kind":   KindOfficial,
		},
	}
	if version := versionFromImageRef(jellyfin.Image); version != "" {
		installAudit.details["target_version"] = version
	}
	authorized := false
	completed := false
	defer func() {
		if err == nil || !authorized || completed {
			return
		}
		details := cloneAppAuditDetails(installAudit.details)
		details["phase"] = "completed"
		details["reason"] = auditReason(err)
		if auditErr := s.recordAppAudit(ctx, installAudit.caller, installAudit.action, app.UID, auditResultFailed, details); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("apps: failed to persist jellyfin install failure audit: %w", auditErr))
		}
	}()

	if err = s.authorizeAppInstall(ctx, installAudit, app.UID); err != nil {
		return App{}, err
	}
	authorized = true

	var managedComposeDir, createdDefaultDataDir string
	defer func() {
		if err == nil {
			return
		}
		if managedComposeDir != "" {
			_ = removeDirTree(managedComposeDir)
		}
		if createdDefaultDataDir != "" {
			_ = removeDirTree(filepath.Join(dataDir, "config"))
			_ = removeDirTree(filepath.Join(dataDir, "cache"))
			_ = removeDirIfEmpty(dataDir)
		}
	}()

	composePath, ferr := s.placeComposeFile(uid, compose)
	if ferr != nil {
		return App{}, ferr
	}
	managedComposeDir = filepath.Dir(composePath)
	if perr := s.placeEnvFile(uid, jellyfinEnvParams(spec.HostPort, spec.User)); perr != nil {
		return App{}, perr
	}
	if derr := prepareDataDir(dataDir); derr != nil {
		return App{}, derr
	}
	createdDefaultDataDir = dataDir
	// config/cache 子目录是存储映射声明的落地面(compose 字节里的绑定指
	// 到这两个路径;bind 源先在场,不赌引擎代建目录的语义)。媒体挂载的
	// 宿主源是 Shared Folder 的既有原目录,不在应用自有数据面内,NAS 不
	// 预创建也不触碰(immich External Library 同款先例)。
	for _, m := range jellyfin.Mappings() {
		if derr := prepareDataDir(filepath.Join(dataDir, m.Name)); derr != nil {
			return App{}, derr
		}
	}
	if err = s.insertApp(ctx, app, nil, &installAudit); err != nil {
		return App{}, err
	}
	completed = true
	return app, nil
}

// loadJellyfin 载入一个 Active 的 Official 应用供专用动词:不存在 NOT_FOUND;
// 已卸载 DEPENDENCY_BLOCKED(生命周期动词不服务已停止管理的应用);非
// Official 是调用方拿错动词类(SCHEMA_INVALID)。应用与集成的鉴别在只有
// 一个官方集成的今天是 kind 本身;第二个官方集成出现时,鉴别列是那时的
// 显式需求,不预建注册表(QNA F10)。
func (s *Service) loadJellyfin(ctx context.Context, uid string) (App, error) {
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
			fmt.Sprintf("app %s is %s; jellyfin verbs require an Active app", uid, a.Status),
			"uid", uid, "status", a.Status)
	}
	if a.Kind != KindOfficial {
		return App{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("app %s is %s, not an Official integrated app; the jellyfin verbs serve Official apps only", uid, a.Kind),
			"uid", uid, "kind", a.Kind)
	}
	return a, nil
}

// driveJellyfin 是专用启停的公共门(Runtime 接缝 + 三值回执如实上抛;
// 与通用 drive 同纪律,但不经 loadActiveApp——那对 Official typed 拒)。
func (s *Service) driveJellyfin(ctx context.Context, uid, verb string, callers ...AuditContext) (RuntimeReceipt, error) {
	caller := appsAuditCaller(callers)
	action, desired := "", ""
	switch verb {
	case verbUp:
		action, desired = auditActionAppStart, "running"
	case verbDown:
		action, desired = auditActionAppStop, "stopped"
	}
	// 官方启停/观察动词与通用动词同一把 per-uid 串行锁(naslo-pah⑤):
	// 证明与记录 CAS 之间的交错窗口正是锁裁决点名的形状——无锁时
	// Uninstall×Start 可把「基于过期拆除证明的记录」写成事实(孤儿
	// 运行项目)。
	unlock := s.verbs.lock(uid)
	defer unlock()
	if _, err := s.loadJellyfin(ctx, uid); err != nil {
		if action != "" {
			return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, action, uid, err, map[string]string{"desired_state": desired}))
		}
		return RuntimeReceipt{}, err
	}
	if s.runtime == nil {
		var err error = errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the jellyfin lifecycle cannot be served",
			"uid", uid, "verb", verb)
		if action != "" {
			err = errors.Join(err, s.recordAppsPreflight(ctx, caller, action, uid, err, map[string]string{"desired_state": desired}))
		}
		return RuntimeReceipt{}, err
	}
	if action != "" {
		if err := s.recordAppAudit(ctx, caller, action, uid, auditResultOK,
			map[string]string{"phase": "authorized", "desired_state": desired}); err != nil {
			return RuntimeReceipt{}, fmt.Errorf("apps: %s audit authorization failed before runtime dispatch: %w", action, err)
		}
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
		return RuntimeReceipt{}, errsInternal(fmt.Sprintf("apps: unknown jellyfin verb %q", verb))
	}
	if !r.Known && r.Err == nil {
		r.Err = errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verb))
	}
	if action != "" {
		result := auditResultOK
		details := map[string]string{"phase": "completed", "desired_state": desired}
		if r.Known {
			if state := observedRuntimeState(r.Services); state != "" {
				details["observed_state"] = state
			}
		}
		if r.Err != nil {
			result = auditResultFailed
			if !r.Known {
				result = auditResultUncertain
			}
			details["reason"] = auditReason(r.Err)
		}
		if err := s.recordAppAudit(context.WithoutCancel(ctx), caller, action, uid, result, details); err != nil {
			return r, fmt.Errorf("apps: runtime result was settled (known=%t); completion audit failed: %w", r.Known, err)
		}
	}
	return r, r.Err
}

// StartJellyfin / StopJellyfin / ObserveJellyfin 是官方集成的启停与观察
// 面:回执三值如实(结局以引擎读回证明),运行状态不落库。
func (s *Service) StartJellyfin(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveJellyfin(ctx, uid, verbUp, callers...)
}

func (s *Service) StopJellyfin(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveJellyfin(ctx, uid, verbDown, callers...)
}

func (s *Service) ObserveJellyfin(ctx context.Context, uid string) (RuntimeReceipt, error) {
	return s.driveJellyfin(ctx, uid, verbPs)
}

// JellyfinUpgradeSpec 是用户事实的重新声明(端口/容器身份/媒体挂载);
// 策展事实由集成代码自身升级携带(见文件头"升级顺序")。MediaMounts
// 语义与 JellyfinInstallSpec.MediaMounts 相同(§5.5 逐 SF 只读挂载)。
type JellyfinUpgradeSpec struct {
	HostPort    int
	User        string
	MediaMounts []jellyfin.MediaMount
	// AcceptNoRollbackGuarantee 是跨版本升级的独立确认(cqi3 窗口 5):
	// 应用无法证明一致性数据快照时,自动回退保证被拒绝——调用方显式
	// 接受"升级可能不可逆"才继续,否则升级被阻断。
	AcceptNoRollbackGuarantee bool
}

// UpgradeJellyfin 升级一个官方集成应用到当前策展声明:place → CAS →
// converge(文件头"升级顺序")。数据面布局从记录的 data_dir 取——升级
// 绝不改存储映射的落点(应用自有数据跨升级保留,§7"升级前确认数据恢
// 复办法"的机制面就是这条不变量 + DeleteData 单独确认)。expectedVersion
// 是调用方读到的 entity_version;零行退出按版本冲突归因(拒绝旧提交、
// 回传现状,不盲重试)。nil Runtime 在任何盘面步骤之前 typed 拒绝:
// 无法收敛就不动声明(fail-closed,原则 5)。
func (s *Service) UpgradeJellyfin(ctx context.Context, uid string, expectedVersion int64, spec JellyfinUpgradeSpec, callers ...AuditContext) (updated App, receipt RuntimeReceipt, retErr error) {
	caller := appsAuditCaller(callers)
	authorized, auditFailed, runtimeCalled := false, false, false
	defer func() {
		if auditFailed || retErr == nil && !authorized {
			return
		}
		if !authorized {
			if auditErr := s.recordAppsPreflight(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, retErr, nil); auditErr != nil {
				retErr = errors.Join(retErr, auditErr)
			}
			return
		}
		result := auditResultOK
		details := map[string]string{"phase": "completed"}
		if receipt.Known {
			if state := observedRuntimeState(receipt.Services); state != "" {
				details["observed_state"] = state
			}
			if version := observedRuntimeVersion(receipt.Services); version != "" {
				details["observed_version"] = version
			}
		}
		if retErr != nil {
			result = auditResultFailed
			if runtimeCalled && !receipt.Known || errs.Is(retErr, errs.CodeOperationUncertain) {
				result = auditResultUncertain
			}
			details["reason"] = auditReason(retErr)
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, result, details); auditErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("apps: persist jellyfin upgrade result audit: %w", auditErr))
		}
	}()
	unlock := s.verbs.lock(uid)
	defer unlock()
	a, err := s.loadJellyfin(ctx, uid)
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// 事前版本锚(naslo-doa37,与 UninstallJellyfin 同形):expectedVersion
	// 在 load 后、任何盘面写之前先对齐。版本已移动 = typed VERSION_CONFLICT,
	// place 零执行——compose 与 .env 字节逐字节原样(修前 place 先行、CAS
	// 后至,读取与执行之间外部版本移动会让失败的升级把新声明字节与 .env
	// 落盘,行不动而漂移面呈 Changed)。读-执行窗口内仍可发生版本移动,
	// 下方 Mutate 内的事后 CAS 保留不动。
	if a.EntityVersion != expectedVersion {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app %s changed after the upgrade was read: expected entity_version %d, current %d", uid, expectedVersion, a.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(a.EntityVersion))
	}
	if s.runtime == nil {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the jellyfin upgrade cannot converge after the declaration moves",
			"uid", uid)
	}
	if a.ComposePath == "" {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeNotFound,
			"the app records no compose declaration; the jellyfin upgrade has nothing to move", "uid", uid)
	}
	if err := validateJellyfinPort(spec.HostPort); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	if err := jellyfin.ValidateUser(spec.User); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// naslo-2uf ②:重声明的媒体宿主源先在场(在任何渲染/盘面步骤之前;
	// 拒绝不部分生效——place 未执行,声明与 .env 原样)。
	if err := validateMediaMounts(spec.MediaMounts); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	compose, err := jellyfin.Compose(a.DataDir, spec.MediaMounts)
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// naslo-vpve:跨版本升级(观测到的声明代际 != 策展目标代际)走 journal
	// 事务——镜像拉取先于放置、备份先于停旧、数据快照资格显式、恢复资格
	// 四态落库。同版本内的声明更新(端口/身份/媒体)没有数据面代际风险,
	// 走下方原有 place → CAS → Up 路径。
	observed, oerr := declarationGeneration(filepath.Join(s.composeRoot, uid, composeFileName))
	if oerr != nil {
		return App{}, RuntimeReceipt{}, oerr
	}
	if observed != "" && observed != jellyfin.TargetVersion() {
		return s.upgradeJellyfinCrossVersion(ctx, caller, uid, a, expectedVersion, spec, compose, observed)
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{"phase": "authorized"}); err != nil {
		auditFailed = true
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: jellyfin upgrade audit authorization failed before declaration write: %w", err)
	}
	authorized = true

	// 事务外盘面步骤(原则 3):字节替换声明与 .env。place 后 CAS 前死 =
	// 漂移面呈现 Changed(诚实:文件确实不再匹配基线)。
	if _, ferr := s.placeComposeFile(uid, compose); ferr != nil {
		return App{}, RuntimeReceipt{}, ferr
	}
	if perr := s.placeEnvFile(uid, jellyfinEnvParams(spec.HostPort, spec.User)); perr != nil {
		return App{}, RuntimeReceipt{}, perr
	}

	// 基线取盘面字节而非内存意图(2026-10-05 审查裁决,原则 1 写后必
	// 观察):place 与 CAS 之间盘面可能被并发动词/外部改动写过,落库
	// 指纹必须是放置面真实可读回的字节——从未被观察的基线会让 drift
	// 面(与盘面比对)永远误报。
	placedDigest, derr := hashFile(filepath.Join(s.composeRoot, uid, composeFileName))
	if derr != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: upgrade jellyfin: placed compose read-back: %w", derr)
	}
	now := time.Now()
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UpdateActiveAppComposeCAS(ctx, opdb.UpdateActiveAppComposeCASParams{
			ComposeFingerprint: placedDigest, UpdatedAt: jsonx.FormatTime(now),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: upgrade jellyfin affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.ComposeFingerprint = placedDigest
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "upgrade jellyfin")
		if err != nil {
			return err
		}
		updated = observed
		return nil
	})
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}

	r := s.runtime.Up(ctx, uid)
	runtimeCalled = true
	if !r.Known && r.Err == nil {
		r.Err = errsInternal(fmt.Sprintf("apps: runtime returned an unprovable receipt with no error (app %s, verb %s)", uid, verbUp))
	}
	return updated, r, r.Err
}

// UninstallJellyfin 卸载官方集成应用:先证拆除(Runtime Down 的引擎读回
// 证明项目缺席;不可证 = OPERATION_UNCERTAIN,行保持 Active,绝不把
// "结果不明"写成"已卸载",原则 4)→ CAS Active→Uninstalled。盘面零
// 触碰:数据目录与 compose 声明原样保留(§7"卸载默认保留数据"),数据
// 销毁走既有 DeleteData(对 Official 原样适用,单独确认 + 范围守卫)。
func (s *Service) UninstallJellyfin(ctx context.Context, uid string, expectedVersion int64, callers ...AuditContext) (updated App, retErr error) {
	caller := appsAuditCaller(callers)
	var teardown RuntimeReceipt
	authorized, auditFailed, auditCompleted := false, false, false
	defer func() {
		if auditFailed || retErr == nil && !authorized {
			return
		}
		if !authorized {
			if auditErr := s.recordAppsPreflight(context.WithoutCancel(ctx), caller, auditActionAppUninstall, uid, retErr,
				map[string]string{"expected_version": fmt.Sprint(expectedVersion)}); auditErr != nil {
				retErr = errors.Join(retErr, auditErr)
			}
			return
		}
		if auditCompleted {
			return
		}
		result := auditResultFailed
		if !teardown.Known {
			result = auditResultUncertain
		}
		details := map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion), "data_preserved": "true",
		}
		if teardown.Known {
			if state := observedRuntimeState(teardown.Services); state != "" {
				details["teardown_state"] = state
			}
		}
		if retErr != nil {
			details["reason"] = auditReason(retErr)
		}
		if auditErr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUninstall, uid, result, details); auditErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("apps: persist jellyfin uninstall result audit: %w", auditErr))
		}
	}()
	// 与启停动词同一把 per-uid 串行锁(naslo-pah⑤):拆除证明(Down
	// 读回)与记录 CAS 之间不得被并发生命周期动词交错。
	unlock := s.verbs.lock(uid)
	defer unlock()
	a, err := s.loadJellyfin(ctx, uid)
	if err != nil {
		return App{}, err
	}
	if a.EntityVersion != expectedVersion {
		return App{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app %s changed after uninstall confirmation: expected entity_version %d, current %d", uid, expectedVersion, a.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(a.EntityVersion))
	}
	if s.runtime == nil {
		return App{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; uninstall cannot prove the compose project is torn down",
			"uid", uid)
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUninstall, uid, auditResultOK,
		map[string]string{"phase": "authorized", "expected_version": fmt.Sprint(expectedVersion)}); err != nil {
		auditFailed = true
		return App{}, fmt.Errorf("apps: jellyfin uninstall audit authorization failed before teardown: %w", err)
	}
	authorized = true
	teardown = s.runtime.Down(ctx, uid)
	if !teardown.Known || teardown.Err != nil {
		if teardown.Err == nil {
			retErr = errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("container teardown for app %s is unprovable; the app stays Active", uid),
				"uid", uid, "verb", verbDown, "parked", fmt.Sprint(teardown.Parked))
			return App{}, retErr
		}
		return App{}, teardown.Err
	}

	now := time.Now()
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UninstallActiveAppCAS(ctx, opdb.UninstallActiveAppCASParams{
			UpdatedAt: jsonx.FormatTime(now), ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: uninstall jellyfin affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.Status = StatusUninstalled
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "uninstall jellyfin")
		if err != nil {
			return err
		}
		updated = observed
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppUninstall, uid, auditResultOK, map[string]string{
			"phase": "completed", "expected_version": fmt.Sprint(expectedVersion),
			"observed_version": fmt.Sprint(updated.EntityVersion), "data_preserved": "true",
			"teardown_state": observedRuntimeState(teardown.Services),
		})
	})
	if err != nil {
		return App{}, err
	}
	auditCompleted = true
	return updated, nil
}

// upgradeJellyfinCrossVersion 是 naslo-vpve 的跨版本升级路径:版本支持
// 矩阵先拒绝未验收的源/目标(cqi3 窗口 1),再驱动 journal 事务,成功后按
// 既有 CAS 两段式移动基线。事务失败/uncertain 时 apps 行不动——世界事
// 实在 journal 里,由恢复入口(Recover/Rollback)按观察结算。
func (s *Service) upgradeJellyfinCrossVersion(ctx context.Context, caller AuditContext, uid string, a App, expectedVersion int64, spec JellyfinUpgradeSpec, compose, observed string) (updated App, receipt RuntimeReceipt, retErr error) {
	support, err := jellyfin.ResolveUpgrade(observed, jellyfin.TargetVersion())
	if err != nil {
		return App{}, RuntimeReceipt{}, errors.Join(err,
			s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err,
				map[string]string{"observed_version": observed, "target_version": jellyfin.TargetVersion()}))
	}
	// 授权审计先于任何盘面/引擎步骤(窗口 1 的拒绝面在此前)。
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{
		"phase": "authorized", "observed_version": observed, "target_version": support.ToVersion,
		"layout_generation": support.LayoutGeneration, "contract_line": support.ContractLine,
	}); err != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: jellyfin cross-version upgrade audit authorization failed: %w", err)
	}
	out, err := s.runOfficialUpgrade(ctx, uid, officialUpgradePlan{
		FromGeneration: observed,
		ToGeneration:   support.ToVersion,
		Compose:        compose,
		EnvParams:      jellyfinEnvParams(spec.HostPort, spec.User),
		// Jellyfin 的数据面(自有库 + 设置)在启动期自行迁移,运行中不存在
		// 可证明一致的热快照——自动回退保证在此拒绝,需调用方独立确认
		// (cqi3 窗口 5)。
		RollbackGuaranteeAccepted: spec.AcceptNoRollbackGuarantee,
		// 目标镜像的固定 digest(矩阵核对事实):注册表拒绝时以此证明目标
		// 镜像在盘面(naslo-vpve 拉取腿的本地核对)。
		TargetImageDigests: map[string]string{support.ToImage: support.ToImageDigest},
	}, jellyfinUpgradeHooks(s, uid, spec), UpgradeOptions{
		RollbackGuaranteeAccepted: spec.AcceptNoRollbackGuarantee,
	})
	if err != nil {
		// 事务结算事实(相位/资格)进审计:失败与 uncertain 都是结局,
		// 不是静默重试的入口。
		details := map[string]string{"phase": "completed", "reason": auditReason(err),
			"journal_id": out.Journal.ID, "journal_phase": string(out.Journal.Phase),
			"recovery_eligibility": string(out.Journal.RecoveryEligibility),
			"settled_outcome":      string(out.Journal.SettledOutcome)}
		result := auditResultFailed
		if errs.Is(err, errs.CodeOperationUncertain) {
			result = auditResultUncertain
		}
		if aerr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, result, details); aerr != nil {
			return App{}, RuntimeReceipt{}, errors.Join(err,
				fmt.Errorf("apps: persist jellyfin cross-version upgrade result audit: %w", aerr))
		}
		return App{}, RuntimeReceipt{}, err
	}
	// 成功:基线取盘面字节(写后必观察),CAS 两段式推进。
	placedDigest, derr := hashFile(filepath.Join(s.composeRoot, uid, composeFileName))
	if derr != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: upgrade jellyfin: placed compose read-back: %w", derr)
	}
	now := time.Now()
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UpdateActiveAppComposeCAS(ctx, opdb.UpdateActiveAppComposeCASParams{
			ComposeFingerprint: placedDigest, UpdatedAt: jsonx.FormatTime(now),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: upgrade jellyfin affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.ComposeFingerprint = placedDigest
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observedApp, err := observeAppWrite(ctx, tx, expected, "upgrade jellyfin")
		if err != nil {
			return err
		}
		updated = observedApp
		return nil
	})
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	if aerr := s.recordAppAudit(context.WithoutCancel(ctx), caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{
		"phase": "completed", "journal_id": out.Journal.ID,
		"target_version": support.ToVersion, "layout_generation": support.LayoutGeneration,
	}); aerr != nil {
		return updated, out.Receipt, fmt.Errorf("apps: persist jellyfin cross-version upgrade success audit: %w", aerr)
	}
	return updated, out.Receipt, nil
}

// jellyfinUpgradeHooks 是 Jellyfin 专有的三个腿(域不 import 实例层:
// 探针契约用本包策展常量 + 标准 HTTP,数据读回用盘面标记文件)。
func jellyfinUpgradeHooks(s *Service, uid string, spec JellyfinUpgradeSpec) officialUpgradeHooks {
	return officialUpgradeHooks{
		SnapshotData: func(context.Context) (bool, error) {
			// Jellyfin 无数据库:数据面是运行中持续写入的文件树,不存在
			// 可证明一致的热快照(如实返回,不伪装文件备份为数据资格)。
			return false, nil
		},
		VerifyNew: func(ctx context.Context) (string, error) {
			base := fmt.Sprintf("http://127.0.0.1:%d", spec.HostPort)
			// 契约 1:健康端点必须逐字 Healthy。启动期体词(Degraded /
			// "Jellyfin Server is loading…" / 连接层重置)是诚实的未就绪,
			// 轮询至预算耗尽;其余体词与非 2xx 是确定性拒绝(不重试,
			// 纪律 6——启动词表是实机钉死的契约,health.go 同款)。
			if err := pollProbe(ctx, func(ctx context.Context) (bool, bool, error) {
				body, err := httpProbe(ctx, base+jellyfin.HealthPath)
				if err != nil {
					// 3xx typed 拒绝是确定性契约拒绝(重定向不是契约
					// 端点,naslo-ukzbs),立即失败不重试(纪律 6);
					// 其余(连接层)是启动期未就绪,继续等。
					if errs.Is(err, errs.CodeDependencyBlocked) {
						return false, false, err
					}
					return false, true, nil
				}
				observed := strings.TrimSpace(string(body))
				if observed == jellyfin.HealthOK {
					return true, false, nil
				}
				if jellyfinStarting(observed) {
					return false, true, nil
				}
				return false, false, errs.E(errs.CodeDependencyBlocked,
					"jellyfin health is not the contract word after the upgrade",
					"uid", uid, "body", observed)
			}); err != nil {
				return "", err
			}
			// 契约 2:数据面自报版本必须落在目标代际(不支持只换镜像宣称
			// 升级成功)。
			var reported string
			if err := pollProbe(ctx, func(ctx context.Context) (bool, bool, error) {
				info, err := httpProbe(ctx, base+"/System/Info/Public")
				if err != nil {
					// 3xx typed 拒绝 = 确定性契约拒绝,立即失败(naslo-ukzbs)。
					if errs.Is(err, errs.CodeDependencyBlocked) {
						return false, false, err
					}
					return false, true, nil
				}
				var doc struct {
					Version string `json:"Version"`
				}
				if jerr := json.Unmarshal(info, &doc); jerr != nil || doc.Version == "" {
					return false, true, nil
				}
				reported = doc.Version
				// 精确判等(naslo-doa37;immich.go 同款形状):数据面自报版本
				// 必须逐字等于策展目标 tag——镜像按 tag 钉死,任何其他词形
				// (含以目标串为前缀的 12.1.0.9 / 12.1.0-rc1)都证明运行的不是
				// 目标镜像。前缀判等无词边界(naslo-jd8j 裁决:10.11 会匹配
				// 10.1),不复用;internal/integrations/jellyfin 的三段数值比较
				// 判的是 12.1 契约线(线内 patch 自由),与「到达钉死目标」
				// 语义不同,两者不混用。
				if doc.Version != jellyfin.TargetVersion() {
					return false, false, errs.E(errs.CodeDependencyBlocked,
						"jellyfin reports a version outside the target generation",
						"uid", uid, "observed", doc.Version, "target", jellyfin.TargetVersion())
				}
				return true, false, nil
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("jellyfin verified: health=%s version=%s", jellyfin.HealthOK, reported), nil
		},
		RollbackOld: func(context.Context) (bool, error) {
			// 操作员回退入口(naslo-1m6iy)结算 pre-start-rollback journal
			// 时走 restoreDeclarationFromBackup + 观察回执,不经过本钩子。
			// 本钩子是完整恢复腿(旧声明 + 旧镜像重启 + 旧代际服务证明,
			// 窗口 12 的 tx.Rollback 契约)的注入位;该腿(restore-required
			// /manual 形态的自动恢复)尚未接线,如实拒绝。
			return false, errs.E(errs.CodeDependencyBlocked,
				"jellyfin rollback requires the operator-facing recovery entry; the journal records the eligibility",
				"uid", uid)
		},
	}
}
