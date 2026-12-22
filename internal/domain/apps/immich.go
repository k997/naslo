package apps

// immich.go — 第二个 Official Integrated App(相册 Immich,多服务栈)
// 的专用控制面动词(naslo-6xx.5,docs/integrated-apps/immich.md §6.2/
// §6.3)。
//
// # 层位裁决(与 jellyfin.go 同款,逐字沿用其纪律、不共享其代码)
//
//   - 策展数据与应用专有知识(集成描述/多服务 compose/健康门/存储映
//     射/契约客户端)在 naslo/integrations/immich:零持久化、零编排;
//   - 专用动词在本文件:控制面就是本域既有机械——三段纪律、事务外
//     盘面步骤、补偿、RowsAffected 两段式、CAS、Runtime 接缝,包内
//     私有。一个官方集成 = integrations/ 下一个目录 + 本包一个动词
//     文件,两者之间没有任何共享接口/注册表(QNA F10:不预建框架;
//     第二个官方集成复制形状,不复用 jellyfin 内部实现)。
//
// # 与 jellyfin 的实现差异(契约要求,不是抽象)
//
//   - 多服务栈:一个 compose 工程含 server/machine-learning/redis/
//     database 四服务;Runtime 动词是工程级的,启停/观察天然覆盖全栈
//     ——数据面健康门逐服务钉在策展包(probe+compose healthcheck),
//     领域动词只如实上抛引擎回执(§6.3 健康验收的观察面);
//   - .env 携带数据库口令(凭据):本文件私有 placeImmichEnvFile 以
//     0600 落盘(jellyfin 的 .env 只有端口与身份,共享 placeEnvFile
//     的 0644 即可——凭据的文件面纪律不随共享 helper 折衷);
//   - External Library(§6.2.2)是安装/升级的显式声明参数:宿主原目
//     录只读进容器,升级按同形状重声明(策展渲染排序,声明顺序不是
//     事实)。owner/扫描是 §6.12 library 控制面的职责,不在本文件。
//
// 数据面布局(§6.2.1):dataDir 整体挂 server /data,upload/library/
// thumbs/encoded-video/backups 由 server 首启自建(实机钉死,见
// immich_vertical_test);database/model-cache 两个宿主面由安装动词
// 预创建(bind 源先在场)。该区域不是普通 Shared Folder(§6.2.1 逐
// 字)——Files/SMB 不暴露它,DeleteData 的单独确认是唯一销毁入口。
//
// # 外部媒体路径预检(naslo-2uf ②,用户裁决:typed 拒绝;与 jellyfin
//   同批同词汇)
//
// External Library 的宿主源(§6.2.2 Shared Folder 原目录)必须已存在且
// 为目录:Install/Upgrade 在任何 compose 渲染/盘面步骤/引擎 spawn 之前
// 逐条 os.Stat 预检(fsops.go validateExternalMediaDir),缺席 typed
// NOT_FOUND、非目录 typed SCHEMA_INVALID,不静默跳过、不预创建(NAS
// 不触碰 External 宿主原目录的既有纪律不变)。这条预检同时是"防引擎
// 代建"的防线:缺席路径在 spawn 前已拒,容器引擎永远看不到缺席 bind
// 源,"引擎把缺席路径建成空目录"的形态不存在——缺席只能由用户先建好
// 目录解决。语义照域既有路径纪律(os.Stat 跟随符号链接,
// storage/mountprobe.go 引用先展开同款;悬空链接按缺席拒)。
//
// 升级顺序与中断语义与 jellyfin.go 同款(先落声明、再证记录、最后收
// 敛;不自动回滚官方配置,QNA F12)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ImmichInstallSpec 是 InstallImmich 的输入。HostPort 是宿主发布端口
// (必填:探针与连接信息都指向它);DBPassword 是 Immich 数据库口令
// (必填,唯一注入凭据:高熵随机值由调用方生成并按其生命周期封存,
// 本域只准入形状——A-Za-z0-9,immich.ValidateDBPassword;值落 0600
// .env,永不进 compose 字节、记录或错误);External 是 §6.2.2 的
// External Library 只读挂载声明(可选)。
type ImmichInstallSpec struct {
	Name       string
	HostPort   int
	DBPassword string
	External   []immich.ExternalLibrary
}

// immichEnvParams 是本集成唯一的插值参数集(宿主端口 + 数据库口令;
// 策展声明不兜底默认值,.env 必在,缺它 up 必不成)。
func immichEnvParams(hostPort int, dbPassword string) map[string]string {
	return map[string]string{
		immich.EnvHostPort:   strconv.Itoa(hostPort),
		immich.EnvDBPassword: dbPassword,
	}
}

// validateImmichPort pins the port shape before anything touches disk.
func validateImmichPort(port int) error {
	if port < 1 || port > 65535 {
		return errs.E(errs.CodeSchemaInvalid, "host port must be 1..65535", "field", "hostPort")
	}
	return nil
}

// validateExternalLibraries 是 §6.2.2 挂载集的 naslo-2uf ② 预检(逐条
// 宿主源必须已存在且为目录;词汇与行为与 jellyfin validateMediaMounts
// 同批同款,同一用户裁决;机制见文件头"外部媒体路径预检")。Install/
// Upgrade 在 immich.Compose 渲染之前调用。
func validateExternalLibraries(external []immich.ExternalLibrary) error {
	for i, e := range external {
		if err := validateExternalMediaDir("external", i, e.HostDir); err != nil {
			return err
		}
	}
	return nil
}

// immichMappingHost 是一张策展存储映射的宿主落点:data 面就是数据目录
// 本身(§6.2.1 区域整体),其余映射落其下同名子目录。
func immichMappingHost(dataDir string, m immich.Mapping) string {
	if m.Name == "data" {
		return dataDir
	}
	return filepath.Join(dataDir, m.Name)
}

// InstallImmich 安装 Immich 官方集成:三段纪律(lessons 原则 3)——纯
// 校验 → 事务外盘面步骤(声明放置、0600 .env、数据目录与 database/
// model-cache 宿主面)→ 单写事务落 Official 行。数据目录恒为默认布局
// DataRoot/<uid>(应用自有数据面;§6.2.1 的 app-private 区域整体住在
// 这里)。失败补偿只摘本次创建的制品,绝不触碰 External Library 声明
// 的用户原目录(只读挂载,盘面零写入)。
func (s *Service) InstallImmich(ctx context.Context, spec ImmichInstallSpec, callers ...AuditContext) (app App, err error) {
	spec.Name = strings.TrimSpace(spec.Name)
	switch {
	case spec.Name == "":
		return App{}, errs.E(errs.CodeSchemaInvalid, "app name must not be empty", "field", "name")
	case len(spec.Name) > MaxSourceNameBytes:
		return App{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("app name exceeds the %d-byte budget", MaxSourceNameBytes), "field", "name")
	}
	if err := validateImmichPort(spec.HostPort); err != nil {
		return App{}, err
	}
	if err := immich.ValidateDBPassword(spec.DBPassword); err != nil {
		return App{}, err
	}
	// naslo-2uf ②:External 宿主源先在场(typed 预检在任何渲染/盘面/
	// spawn 之前;防引擎代建的防线,见文件头)。
	if err := validateExternalLibraries(spec.External); err != nil {
		return App{}, err
	}

	uid := ids.NewUID("app-")
	dataDir := filepath.Join(s.dataRoot, uid)
	compose, err := immich.Compose(dataDir, spec.External)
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
			"source_ref": "official:immich",
			"app_kind":   KindOfficial,
		},
	}
	if version := versionFromImageRef(immich.Image); version != "" {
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
			err = errors.Join(err, fmt.Errorf("apps: failed to persist immich install failure audit: %w", auditErr))
		}
	}()

	var managedComposeDir, createdDefaultDataDir bool
	defer func() {
		if err == nil {
			return
		}
		if managedComposeDir {
			_ = removeDirTree(filepath.Join(s.composeRoot, uid))
		}
		if createdDefaultDataDir {
			for _, m := range immich.Mappings() {
				if host := immichMappingHost(dataDir, m); host != dataDir {
					_ = removeDirIfEmpty(host)
				}
			}
			_ = removeDirIfEmpty(dataDir)
		}
	}()
	if err = s.authorizeAppInstall(ctx, installAudit, app.UID); err != nil {
		return App{}, err
	}
	authorized = true

	if _, ferr := s.placeComposeFile(uid, compose); ferr != nil {
		return App{}, ferr
	}
	managedComposeDir = true
	if perr := s.placeImmichEnvFile(uid, immichEnvParams(spec.HostPort, spec.DBPassword)); perr != nil {
		return App{}, perr
	}
	if derr := prepareDataDir(dataDir); derr != nil {
		return App{}, derr
	}
	createdDefaultDataDir = true
	// 数据库与 ML 缓存宿主面先在场(compose 字节里的 bind 源;不赌引
	// 擎代建目录的语义)。§6.2.1 的五个布局子目录由 server 首启自建,
	// Naslo 不预创建、不代管(实机钉死,见 immich_vertical_test)。
	for _, m := range immich.Mappings() {
		if host := immichMappingHost(dataDir, m); host != dataDir {
			if derr := prepareDataDir(host); derr != nil {
				return App{}, derr
			}
		}
	}

	if err = s.insertApp(ctx, app, nil, &installAudit); err != nil {
		return App{}, err
	}
	completed = true
	return app, nil
}

// placeImmichEnvFile 是 placeEnvFile 的 0600 形状(.env 携带数据库口令
// ——凭据的文件面纪律:0600 受限,与 secret store 的密钥文件同姿态)。
// 同目录 temp + 原子改名 + 写后观察(原则 1);渲染复用 buildEnvFile
// 的单引号字面量文法(值不被 compose dotenv 语义改写)。
func (s *Service) placeImmichEnvFile(uid string, params map[string]string) error {
	content, err := buildEnvFile(params)
	if err != nil {
		return err
	}
	if content == "" {
		return nil
	}
	dir := filepath.Join(s.composeRoot, uid)
	final := filepath.Join(dir, envFileName)
	tmp := final + ".tmp-" + ids.NewHex(8)
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("apps: write immich env temp file %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("apps: bound immich env file %s to 0600: %w", tmp, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("apps: publish immich env file %s: %w", final, err)
	}
	info, err := os.Stat(final)
	if err != nil {
		return fmt.Errorf("apps: immich env file %s not observable after publish: %w", final, err)
	}
	// 写后必观察的最后一腿:0600 是凭据面的事实,不是写入时的意图。
	if info.Mode().Perm() != 0o600 {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("apps: immich env file %s is %o after publish, want 600", final, info.Mode().Perm()))
	}
	return nil
}

// loadImmich 载入一个 Active 的 Official 应用供专用动词(与 loadJellyfin
// 同纪律):不存在 NOT_FOUND;已卸载 DEPENDENCY_BLOCKED;非 Official 是
// 调用方拿错动词类(SCHEMA_INVALID)。
func (s *Service) loadImmich(ctx context.Context, uid string) (App, error) {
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
			fmt.Sprintf("app %s is %s; immich verbs require an Active app", uid, a.Status),
			"uid", uid, "status", a.Status)
	}
	if a.Kind != KindOfficial {
		return App{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("app %s is %s, not an Official integrated app; the immich verbs serve Official apps only", uid, a.Kind),
			"uid", uid, "kind", a.Kind)
	}
	return a, nil
}

// driveImmich 是专用启停的公共门(Runtime 接缝 + 三值回执如实上抛;
// 工程级动词天然覆盖四服务栈)。
func (s *Service) driveImmich(ctx context.Context, uid, verb string, callers ...AuditContext) (RuntimeReceipt, error) {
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
	if _, err := s.loadImmich(ctx, uid); err != nil {
		if action != "" {
			return RuntimeReceipt{}, errors.Join(err, s.recordAppsPreflight(ctx, caller, action, uid, err, map[string]string{"desired_state": desired}))
		}
		return RuntimeReceipt{}, err
	}
	if s.runtime == nil {
		var err error = errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the immich lifecycle cannot be served",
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
		return RuntimeReceipt{}, errsInternal(fmt.Sprintf("apps: unknown immich verb %q", verb))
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

// StartImmich / StopImmich / ObserveImmich 是官方集成的启停与观察面:
// 回执三值如实(结局以引擎读回证明),运行状态不落库。
func (s *Service) StartImmich(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveImmich(ctx, uid, verbUp, callers...)
}

func (s *Service) StopImmich(ctx context.Context, uid string, callers ...AuditContext) (RuntimeReceipt, error) {
	return s.driveImmich(ctx, uid, verbDown, callers...)
}

func (s *Service) ObserveImmich(ctx context.Context, uid string) (RuntimeReceipt, error) {
	return s.driveImmich(ctx, uid, verbPs)
}

// ImmichUpgradeSpec 是用户事实的重新声明(端口/数据库口令/External
// Library);策展事实(镜像/结构)由集成代码自身升级携带。
type ImmichUpgradeSpec struct {
	HostPort   int
	DBPassword string
	External   []immich.ExternalLibrary
	// AcceptNoRollbackGuarantee 是跨版本升级的独立确认(cqi3 窗口 5):
	// Immich server 启动即跑数据库迁移,运行中不存在可证明一致的全量
	// 数据快照——自动回退保证被拒绝,调用方显式接受才继续。
	AcceptNoRollbackGuarantee bool
}

// UpgradeImmich 升级一个 Immich 官方集成到当前策展声明:place → CAS →
// converge(与 UpgradeJellyfin 同序同中断语义)。数据面布局从记录的
// data_dir 取——升级绝不改存储映射的落点;External Library 按重声明
// 渲染(同集合同字节,声明顺序不是事实)。nil Runtime 在任何盘面步骤
// 之前 typed 拒绝(fail-closed,原则 5)。
func (s *Service) UpgradeImmich(ctx context.Context, uid string, expectedVersion int64, spec ImmichUpgradeSpec, callers ...AuditContext) (updated App, receipt RuntimeReceipt, retErr error) {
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
			retErr = errors.Join(retErr, fmt.Errorf("apps: persist immich upgrade result audit: %w", auditErr))
		}
	}()
	unlock := s.verbs.lock(uid)
	defer unlock()
	a, err := s.loadImmich(ctx, uid)
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// 事前版本锚(naslo-doa37,与 UninstallImmich 同形):expectedVersion
	// 在 load 后、任何盘面写之前先对齐。版本已移动 = typed VERSION_CONFLICT,
	// place 零执行——compose 与 .env(含 DBPassword)字节逐字节原样(修
	// 前 place 先行、CAS 后至,读取与执行之间外部版本移动会让失败的升级
	// 把新声明字节与含口令的 .env 落盘,行不动而漂移面呈 Changed)。读-
	// 执行窗口内仍可发生版本移动,下方 Mutate 内的事后 CAS 保留不动。
	if a.EntityVersion != expectedVersion {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app %s changed after the upgrade was read: expected entity_version %d, current %d", uid, expectedVersion, a.EntityVersion),
			"uid", uid, "expectedVersion", fmt.Sprint(expectedVersion), "currentVersion", fmt.Sprint(a.EntityVersion))
	}
	if s.runtime == nil {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the immich upgrade cannot converge after the declaration moves",
			"uid", uid)
	}
	if a.ComposePath == "" {
		return App{}, RuntimeReceipt{}, errs.E(errs.CodeNotFound,
			"the app records no compose declaration; the immich upgrade has nothing to move", "uid", uid)
	}
	if err := validateImmichPort(spec.HostPort); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	if err := immich.ValidateDBPassword(spec.DBPassword); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// naslo-2uf ②:重声明的 External 宿主源先在场(在任何渲染/盘面步骤
	// 之前;拒绝不部分生效——place 未执行,声明与 .env 原样)。
	if err := validateExternalLibraries(spec.External); err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	compose, err := immich.Compose(a.DataDir, spec.External)
	if err != nil {
		return App{}, RuntimeReceipt{}, err
	}
	// naslo-vpve:跨版本升级(观测代际 != 策展目标代际)走 journal 事务
	// (与 UpgradeJellyfin 同型同纪律);同版本内的参数重声明走原路径。
	observed, oerr := declarationGeneration(filepath.Join(s.composeRoot, uid, composeFileName))
	if oerr != nil {
		return App{}, RuntimeReceipt{}, oerr
	}
	if observed != "" && observed != immich.TargetVersion() {
		return s.upgradeImmichCrossVersion(ctx, caller, uid, a, expectedVersion, spec, compose, observed)
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{"phase": "authorized"}); err != nil {
		auditFailed = true
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: immich upgrade audit authorization failed before declaration write: %w", err)
	}
	authorized = true

	// 事务外盘面步骤(原则 3):字节替换声明与 0600 .env。
	if _, ferr := s.placeComposeFile(uid, compose); ferr != nil {
		return App{}, RuntimeReceipt{}, ferr
	}
	if perr := s.placeImmichEnvFile(uid, immichEnvParams(spec.HostPort, spec.DBPassword)); perr != nil {
		return App{}, RuntimeReceipt{}, perr
	}

	// 基线取盘面字节而非内存意图(2026-10-05 审查裁决,原则 1):
	// place 与 CAS 之间盘面可能被并发动词/外部改动写过,落库指纹必须
	// 是放置面真实可读回的字节。
	placedDigest, derr := hashFile(filepath.Join(s.composeRoot, uid, composeFileName))
	if derr != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: upgrade immich: placed compose read-back: %w", derr)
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
				return errsInternal(fmt.Sprintf("apps: upgrade immich affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.ComposeFingerprint = placedDigest
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "upgrade immich")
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

// UninstallImmich 卸载 Immich 官方集成:先证拆除(引擎读回;不可证 =
// OPERATION_UNCERTAIN,行保持 Active)→ CAS Active→Uninstalled。盘面
// 零触碰:数据目录(§6.2.1 区域 + database/model-cache)与 compose 声
// 明原样保留(§7"卸载默认保留数据"),数据销毁走既有 DeleteData。
// External Library 的宿主原目录从来不在本域盘面内(只读挂载,删除资
// 源≠删除数据,原则 8)。
func (s *Service) UninstallImmich(ctx context.Context, uid string, expectedVersion int64, callers ...AuditContext) (updated App, retErr error) {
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
			retErr = errors.Join(retErr, fmt.Errorf("apps: persist immich uninstall result audit: %w", auditErr))
		}
	}()
	// 与启停动词同一把 per-uid 串行锁(naslo-pah⑤):拆除证明(Down
	// 读回)与记录 CAS 之间不得被并发生命周期动词交错。
	unlock := s.verbs.lock(uid)
	defer unlock()
	a, err := s.loadImmich(ctx, uid)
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
		return App{}, fmt.Errorf("apps: immich uninstall audit authorization failed before teardown: %w", err)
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
				return errsInternal(fmt.Sprintf("apps: uninstall immich affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.Status = StatusUninstalled
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "uninstall immich")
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

// upgradeImmichCrossVersion 是 naslo-vpve 的 Immich 跨版本升级路径
// (矩阵拒绝 → journal 事务 → CAS 前进;与 jellyfin 同型同纪律)。
func (s *Service) upgradeImmichCrossVersion(ctx context.Context, caller AuditContext, uid string, a App, expectedVersion int64, spec ImmichUpgradeSpec, compose, observed string) (updated App, receipt RuntimeReceipt, retErr error) {
	support, err := immich.ResolveUpgrade(observed, immich.TargetVersion())
	if err != nil {
		return App{}, RuntimeReceipt{}, errors.Join(err,
			s.recordAppsPreflight(ctx, caller, auditActionAppUpgrade, uid, err,
				map[string]string{"observed_version": observed, "target_version": immich.TargetVersion()}))
	}
	if err := s.recordAppAudit(ctx, caller, auditActionAppUpgrade, uid, auditResultOK, map[string]string{
		"phase": "authorized", "observed_version": observed, "target_version": support.ToVersion,
		"layout_generation": support.LayoutGeneration, "contract_line": support.ContractLine,
	}); err != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: immich cross-version upgrade audit authorization failed: %w", err)
	}
	out, err := s.runOfficialUpgrade(ctx, uid, officialUpgradePlan{
		FromGeneration: observed,
		ToGeneration:   support.ToVersion,
		Compose:        compose,
		EnvParams:      immichEnvParams(spec.HostPort, spec.DBPassword),
		// Immich 的数据库迁移发生在 server 启动期:升级前可取的 pg_dump
		// 只覆盖数据库,上传文件树(§6.2.1 的 upload/library/thumbs 等)在
		// 运行中没有一致性边界——全量一致快照不可证明,自动回退保证拒绝。
		RollbackGuaranteeAccepted: spec.AcceptNoRollbackGuarantee,
		// 四服务目标镜像的固定 digest(矩阵核对事实;数据库/缓存镜像同一
		// 世代不变,与 server/ML 同表核对)。
		TargetImageDigests: map[string]string{
			support.ServerImage:   support.ServerDigest,
			support.MLImage:       support.MLDigest,
			support.DatabaseImage: support.DatabaseDigest,
			support.RedisImage:    support.RedisDigest,
		},
	}, immichUpgradeHooks(s, uid, spec), UpgradeOptions{
		RollbackGuaranteeAccepted: spec.AcceptNoRollbackGuarantee,
	})
	if err != nil {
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
				fmt.Errorf("apps: persist immich cross-version upgrade result audit: %w", aerr))
		}
		return App{}, RuntimeReceipt{}, err
	}
	placedDigest, derr := hashFile(filepath.Join(s.composeRoot, uid, composeFileName))
	if derr != nil {
		return App{}, RuntimeReceipt{}, fmt.Errorf("apps: upgrade immich: placed compose read-back: %w", derr)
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
				return errsInternal(fmt.Sprintf("apps: upgrade immich affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.ComposeFingerprint = placedDigest
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observedApp, err := observeAppWrite(ctx, tx, expected, "upgrade immich")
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
		return updated, out.Receipt, fmt.Errorf("apps: persist immich cross-version upgrade success audit: %w", aerr)
	}
	return updated, out.Receipt, nil
}

// immichUpgradeHooks 是 Immich 专有的三个腿(探针契约用本包策展常量:
// /api/server/ping 的体词、/api/server/version 的自报版本)。
func immichUpgradeHooks(s *Service, uid string, spec ImmichUpgradeSpec) officialUpgradeHooks {
	return officialUpgradeHooks{
		SnapshotData: func(context.Context) (bool, error) {
			// 数据库可 dump、上传文件树没有运行中一致性边界:全量一致
			// 快照不可证明(如实返回,不把 pg_dump 伪装成全量资格)。
			return false, nil
		},
		VerifyNew: func(ctx context.Context) (string, error) {
			base := fmt.Sprintf("http://127.0.0.1:%d", spec.HostPort)
			// 契约 1:ping 必须逐字 pong(零凭据端点,health.go 同款)。启动
			// 期数据库迁移窗口是诚实的未就绪(连接层 EOF/拒绝同理),轮询至
			// 预算耗尽;契约词不符即确定性拒绝(不重试,纪律 6)。
			if err := pollProbe(ctx, func(ctx context.Context) (bool, bool, error) {
				body, err := httpProbe(ctx, base+immich.PingPath)
				if err != nil {
					// 3xx typed 拒绝是确定性契约拒绝(重定向不是契约
					// 端点,naslo-ukzbs),立即失败不重试(纪律 6);
					// 其余(连接层/迁移窗口)是启动期未就绪,继续等。
					if errs.Is(err, errs.CodeDependencyBlocked) {
						return false, false, err
					}
					return false, true, nil
				}
				var ping struct {
					Res string `json:"res"`
				}
				if jerr := json.Unmarshal(body, &ping); jerr != nil {
					return false, true, nil
				}
				if ping.Res != immich.PingOK {
					return false, false, errs.E(errs.CodeDependencyBlocked,
						"immich ping is not the contract word after the upgrade",
						"uid", uid, "res", ping.Res)
				}
				return true, false, nil
			}); err != nil {
				return "", err
			}
			// 契约 2:数据面自报版本必须等于目标代际。
			var reported string
			if err := pollProbe(ctx, func(ctx context.Context) (bool, bool, error) {
				vbody, err := httpProbe(ctx, base+immich.VersionPath)
				if err != nil {
					// 3xx typed 拒绝 = 确定性契约拒绝,立即失败(naslo-ukzbs)。
					if errs.Is(err, errs.CodeDependencyBlocked) {
						return false, false, err
					}
					return false, true, nil
				}
				var version struct {
					Major int `json:"major"`
					Minor int `json:"minor"`
					Patch int `json:"patch"`
				}
				if jerr := json.Unmarshal(vbody, &version); jerr != nil {
					return false, true, nil
				}
				reported = fmt.Sprintf("v%d.%d.%d", version.Major, version.Minor, version.Patch)
				if reported != immich.TargetVersion() {
					return false, false, errs.E(errs.CodeDependencyBlocked,
						"immich reports a version outside the target generation",
						"uid", uid, "observed", reported, "target", immich.TargetVersion())
				}
				return true, false, nil
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("immich verified: ping=%s version=%s", immich.PingOK, reported), nil
		},
		RollbackOld: func(context.Context) (bool, error) {
			// 操作员回退入口(naslo-1m6iy)结算 pre-start-rollback journal
			// 时走 restoreDeclarationFromBackup + 观察回执,不经过本钩子
			// (jellyfin 钩子同款注释)。完整恢复腿(旧镜像重启 + 旧代际
			// 服务证明)尚未接线,如实拒绝。
			return false, errs.E(errs.CodeDependencyBlocked,
				"immich rollback requires the operator-facing recovery entry; the journal records the eligibility",
				"uid", uid)
		},
	}
}
