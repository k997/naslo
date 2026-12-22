package apps

// app.go — App 产品记录(naslo-6xx.2):一行 = 产品身份(UID、显示名)+
// 类别(kind)+ 生命周期(status)+ 外部事实基线(compose 路径与指纹、
// 数据目录)+ 乐观并发版本。依据 architecture.md §7:"应用管理以产品应用
// 为单位,不把每个容器当成应用;Generic/Custom Compose 保留原文件和外部
// 修改"。
//
// 类别词汇(票面三类,kind):
//   - Generic         用户安装的 compose 应用;compose 文件由 NAS 托管布局
//                     落盘(ComposeRoot/<uid>/compose.yaml),内容保留原文,
//                     外部可改(漂移检测呈现,不回写);
//   - Official        Official Integrated App——局部专用集成代码负责其
//                     生命周期/健康/配置(§7);通用安装与通用启停路径
//                     一律 typed 拒绝(能力不完整就拒绝,lessons 原则 7),
//                     首个样例属 naslo-6xx.4;
//   - ExternalCompose 已有 compose 导入,不转换:compose_path 指向用户
//                     原文件,NAS 从不复制/改写;外部变化检测是该类别的
//                     一等公民(验收:导入后 CLI 改动 → 检测)。引擎效应
//                     生命周期动词 typed 拒绝(naslo-yqg5:派生项目名与被
//                     导入实例的真实引擎身份永不相交;观察面走发现/漂移
//                     腿);Uninstall=停止管理,零引擎效应。
//
// 生命周期词汇(status):Active 在册管理;Uninstalled 已停止管理、数据
// 保留(§7"卸载默认保留数据")。没有第三态——运行/停止是 Runtime 读回
// 观察,不落库;数据是否已销毁由 data_destroyed_at 事实列表达。"删除
// 资源≠删除数据"(lessons 原则 8):卸载不触碰盘面(数据目录、compose
// 文件原样),销毁数据是另一个单独确认的操作(DeleteData)。
//
// 名字唯一性只约束 Active 行(partial UNIQUE INDEX):卸载释放名字、重装
// 同名成立——与共享墓碑保名相反,app 名没有协议会话残留,引擎侧 compose
// 项目名从 UID 确定性派生(providers/container/naming.go),名字复用不留
// 引擎身份。Uninstalled 行永久保留(data_dir/compose_path 引用仍在),
// 是"删除数据单独确认"与重装重挂的审计与引用基座。
//
// 纪律与 sharing/storage 域对齐:CRUD 走 Mutate/Read(消费侧 ControlDB,
// 装配注入);写后 RowsAffected 两段式(err 先上抛,n!=1 是 typed 冲突,
// 0 行从不当成功);时间戳 jsonx.FormatTime 定宽 UTC;UID 由 internal/ids
// 铸造(前缀 app-);错误经 internal/errs 类型化;昂贵 I/O(写 compose、
// 建数据目录、哈希)一律在写事务外(fsops.go),事务内只有行级 SQL。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 类别词汇(apps.kind,v017 CHECK 钉死同一集合)。
const (
	KindGeneric         = "Generic"
	KindOfficial        = "Official"
	KindExternalCompose = "ExternalCompose"
)

// 生命周期词汇(apps.status)。
const (
	StatusActive      = "Active"
	StatusUninstalled = "Uninstalled"
)

// 管理词汇(apps.management,naslo-q8s4p;v084 CHECK 钉死同一集合)。
// ” = 未接管:导入实例保持只读登记,引擎效应生命周期动词 typed 拒绝
// (naslo-yqg5 语义原样);ManagementTakenOver = 已接管:显式接管动作
// (TakeOver)的一次 CAS 写入,此后升级/停止/拆除按行的 compose_project
// (原 compose 项目名)驱动。没有第三个词,也没有归还动词——接管是
// 单向的管理升级,解除管理走既有 Uninstall(停止管理)。
const (
	ManagementTakenOver = "TakenOver"
)

// App 是一条 apps 行。
type App struct {
	UID  string
	Name string
	// Kind ∈ Generic|Official|ExternalCompose(票面三类)。
	Kind string
	// Status ∈ Active|Uninstalled(§7 卸载默认保留数据)。
	Status string
	// ComposePath 是 compose 文件绝对路径(Generic=托管布局内;External
	// Compose=用户原文件,从不转换;Official 为空)。空 = 无 compose 面。
	ComposePath string
	// ComposeFingerprint 是 compose 内容的 sha256 基线(安装/导入/确认
	// 时记录);漂移检测现算指纹与它比对(drift.go)。空 = 从未记录。
	ComposeFingerprint string
	// ComposeProject 是被导入实例的原 compose 项目名(naslo-q8s4p;仅
	// ExternalCompose 经 ImportRunning 现场核验写入,Generic/Official 恒
	// 空)。它是接管的前置锚:接管后引擎寻址词(-p)只从本列取值,绝不
	// 由调用方发明。空 = 无原项目名锚(存量导入行升格前登记),接管
	// typed 拒绝,要求重新发现+重新导入。
	ComposeProject string
	// Management ∈ ''|TakenOver(naslo-q8s4p):接管事实词。'' = 未接管
	// (生命周期动词维持导入拒绝语义);TakenOver = 已接管(生命周期按
	// 原项目名驱动)。唯一写入点是 TakeOver 的 CAS。
	Management string
	// DataDir 是应用自有数据目录绝对路径(''=无);CustomDataDir 标记
	// 该路径是用户选择的已有路径(默认布局可换为已有路径,§7)。
	DataDir       string
	CustomDataDir bool
	// DataDestroyedAt 是数据销毁时刻(零值=保留/无数据目录)。卸载后
	// 由 DeleteData 单独确认写入;二次销毁按确定性冲突拒绝。
	DataDestroyedAt time.Time
	// EntityVersion 是乐观并发计数器,每次可观察变更 +1(初值 1)。
	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// InstallSpec 是安装输入。Kind 必须是 Generic(带 ComposeContent)或
// ExternalCompose(带 ComposePath,已有文件导入不转换);Official 由其
// 集成代码自行落库(naslo-6xx.4),通用路径拒绝。CustomDataDir 可选:
// 用户选择的已有绝对路径,替换默认布局 DataRoot/<uid>(§7)。Params
// 可选(naslo-6xx.3,仅 Generic):安装向导的声明参数值,渲染为 compose
// 同目录的 .env,由 compose 引擎原生插值(不发明模板语言;裁决与准入
// 见 catalog.go——名字语法是 compose 自己的变量文法,值有界、无
// NUL/换行;空 map 不落盘)。
type InstallSpec struct {
	Name           string
	Kind           string
	ComposeContent string            // Generic:compose YAML 原文(放置,不改写)
	ComposePath    string            // ExternalCompose:已有文件的绝对路径
	CustomDataDir  string            // 可选;空 = 默认布局(Generic)或无(ExternalCompose)
	Params         map[string]string // 可选,仅 Generic:向导参数 → compose 原生 .env 插值
	// Volumes 是可选的数据映射声明批(naslo-0g55d,QNA 02 F6=A:Generic
	// 安装时选择 Storage Space/Shared Folder 作为 volume 映射;稳定产品
	// 引用,不是宿主路径)。仅 Generic:导入不转换(ExternalCompose 携带
	// 即 schema 违规;装后经 CRUD 面追加)。映射行与本安装的 apps 行同一
	// 单写事务落定(引用存在性同事务校验,失败整体回滚、盘面补偿归零);
	// 映射绝不改写 compose 声明(逐字节放置纪律不变)。
	Volumes []VolumeSpec
	// ComposeProject 是运行导入(naslo-6xx.15)现场核验过的候选原项目名
	// (naslo-q8s4p:升格为行事实,接管的前置锚)。域内专用:只有
	// ImportRunning 置值(API/catalog 安装面没有这个字段,导入路径直接
	// 文件不携带项目名);Generic 置值是 schema 违规。
	ComposeProject string
	// AcceptSecurityDeviations 是高危安全姿态的显式豁免开关(naslo-41uf1
	// 裁决 C):privileged/cap_add/security_opt/devices/pid|ipc|uts 共享/
	// group_add/userns/sysctls 与宿主敏感树 bind 默认 typed 拒绝;true
	// 只改本次安装的准入裁决,声明逐字保留,接受清单落审计。
	AcceptSecurityDeviations bool
}

type appInstallAudit struct {
	caller  AuditContext
	action  string
	details map[string]string
}

// validate 冻结最小充分性:名字去首尾空白后非空;类别词汇;Generic 与
// ExternalCompose 各自的 compose 输入恰有一;绝对路径形状(无 NUL、不像
// flag、4096 字节封顶——与 providers/container Spec.Validate 同款预算)。
func (s InstallSpec) validate() (InstallSpec, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "app name must not be empty", "field", "name")
	}
	switch s.Kind {
	case KindGeneric:
		if s.ComposePath != "" {
			return s, errs.E(errs.CodeSchemaInvalid,
				"a Generic install takes compose content, not an external path", "field", "composePath")
		}
		if s.ComposeProject != "" {
			return s, errs.E(errs.CodeSchemaInvalid,
				"a compose project anchor is only a running-import fact; a Generic install derives its own project name", "field", "composeProject")
		}
		if s.ComposeContent == "" {
			return s, errs.E(errs.CodeSchemaInvalid, "a Generic install requires its compose content", "field", "composeContent")
		}
		if strings.ContainsRune(s.ComposeContent, 0) {
			return s, errs.E(errs.CodeSchemaInvalid, "compose content must not contain NUL", "field", "composeContent")
		}
		if len(s.ComposeContent) > MaxComposeBytes {
			return s, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("compose content exceeds the %d-byte budget", MaxComposeBytes), "field", "composeContent")
		}
	case KindExternalCompose:
		if s.ComposeContent != "" {
			return s, errs.E(errs.CodeSchemaInvalid,
				"an ExternalCompose import takes an existing file path, not content (导入不转换)", "field", "composeContent")
		}
		if err := validateAbsPath(s.ComposePath, "composePath"); err != nil {
			return s, err
		}
	case KindOfficial:
		return s, errs.E(errs.CodeNotImplemented,
			"official integrated apps are installed by their dedicated integration code (naslo-6xx.4), not the generic path",
			"field", "kind")
	default:
		return s, errs.E(errs.CodeSchemaInvalid, "unknown app kind: "+s.Kind, "field", "kind")
	}
	if s.CustomDataDir != "" {
		if err := validateAbsPath(s.CustomDataDir, "customDataDir"); err != nil {
			return s, err
		}
		s.CustomDataDir = filepath.Clean(s.CustomDataDir)
	}
	if err := validateInstallParams(s.Kind, s.Params); err != nil {
		return s, err
	}
	// 数据映射批(naslo-0g55d):形状逐条过 VolumeSpec.validate(冻结
	// target/refKind/refPath 词形),批内重复 target 即拒(确定性冲突,
	// 不等 UNIQUE),预算封顶;仅 Generic 携带(导入不转换)。
	if len(s.Volumes) > 0 {
		if s.Kind != KindGeneric {
			return s, errs.E(errs.CodeSchemaInvalid,
				"volume mappings are a Generic install parameter (QNA 02 F6); an external compose import takes none (装后经映射面追加)",
				"field", "volumes")
		}
		if len(s.Volumes) > MaxVolumesPerApp {
			return s, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("%d volume mappings declared, budget is %d", len(s.Volumes), MaxVolumesPerApp),
				"field", "volumes")
		}
		seen := make(map[string]struct{}, len(s.Volumes))
		for i := range s.Volumes {
			v, err := s.Volumes[i].validate()
			if err != nil {
				return s, err
			}
			s.Volumes[i] = v
			if _, dup := seen[v.Target]; dup {
				return s, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("volume target %q is declared more than once", v.Target),
					"field", "volumes", "target", v.Target)
			}
			seen[v.Target] = struct{}{}
		}
	}
	return s, nil
}

// validateAbsPath pins the stored-path shape: absolute, NUL-free, not
// flag-shaped, bounded (providers/container 同款预算;它是会进入 argv 的
// 形状纪律,在域层准入处先拒绝)。
func validateAbsPath(p, field string) error {
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, "path is required", "field", field)
	case strings.HasPrefix(p, "-"):
		return errs.E(errs.CodeSchemaInvalid, "path must not be flag-shaped", "field", field, "path", p)
	case strings.ContainsRune(p, 0):
		return errs.E(errs.CodeSchemaInvalid, "path must not contain NUL", "field", field)
	case !filepath.IsAbs(p):
		return errs.E(errs.CodeSchemaInvalid, "path must be absolute", "field", field, "path", p)
	case len(p) > MaxPathBytes:
		return errs.E(errs.CodeSchemaInvalid, "path exceeds the 4096-byte budget", "field", field)
	}
	return nil
}

// Install 安装一个应用。三段纪律(lessons 原则 3:昂贵计算不进写事务):
//
//  1. 纯校验(冻结输入形状);
//  2. 事务外 I/O:预检(naslo-bvc:compose 文件层经窄适配层解析,解析
//     失败 typed 拒绝——拒绝发生在任何盘面步骤之前,compose 目录、
//     .env、数据目录一概不产生,拒绝即无副作用;预检结论不落库,引擎
//     读回仍是运行授权的唯一裁决者)。Generic 先落 compose 文件(临时+
//     同目录原子改名+写后观察)再备数据目录;ExternalCompose 先 stat
//     (必须已存在的普通文件,缺席是 typed NOT_FOUND)并哈希基线;
//     UID 事务外铸造;
//  3. 单写事务 INSERT:name 撞 Active 行(partial UNIQUE)是 typed
//     ALREADY_EXISTS;失败后对"本次创建的制品"做尽力补偿(仅限 NAS 托管
//     的 compose 目录与本域创建的默认数据目录;用户原文件与自定义目录
//     绝不动——导入不转换,删除资源≠删除数据)。
func (s *Service) Install(ctx context.Context, spec InstallSpec) (App, error) {
	return s.install(ctx, spec, nil)
}

// installTxExt 是安装单写事务的附加写面(naslo-wcp1f):apps 行落定后、
// 事务提交前执行,失败即整体回滚(安装零残留)。可变参为空 = 无附加写面
// (直装/导入路径不变)。消费方:catalog 幂等账本行——apps 行与账本行
// 原子提交,消灭「安装提交后、账本前」的 crash 窗口。
type installTxExt func(app App, tx *sql.Tx) error

func (s *Service) installWithAudit(ctx context.Context, spec InstallSpec, audit appInstallAudit, txExt ...installTxExt) (App, error) {
	return s.install(ctx, spec, &audit, txExt...)
}

func (s *Service) install(ctx context.Context, spec InstallSpec, audit *appInstallAudit, txExt ...installTxExt) (app App, err error) {
	spec, err = spec.validate()
	if err != nil {
		return App{}, err
	}
	uid := ids.NewUID("app-")
	now := time.Now()

	app = App{
		UID:           uid,
		Name:          spec.Name,
		Kind:          spec.Kind,
		Status:        StatusActive,
		EntityVersion: 1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if audit != nil && audit.action == "" {
		audit.action = auditActionAppInstall
	}
	preflightFailure := func(cause error) error {
		if audit == nil {
			return cause
		}
		return errors.Join(cause, s.recordAppsPreflight(ctx, audit.caller, audit.action, app.UID, cause, audit.details))
	}
	authorized := false
	completed := false
	defer func() {
		if err == nil || audit == nil || !authorized || completed {
			return
		}
		details := cloneAppAuditDetails(audit.details)
		details["phase"] = "completed"
		details["reason"] = auditReason(err)
		if auditErr := s.recordAppAudit(ctx, audit.caller, audit.action, app.UID, auditResultFailed, details); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("apps: failed to persist install failure audit: %w", auditErr))
		}
	}()
	// created artifacts — only ever NAS-managed ones; the compensation in
	// the defer never touches user-owned paths (external compose files,
	// custom data dirs). 唯一例外是本次安装对 customDataDir 属主标记的
	// 改动(naslo-ogxt9):新建的标记被摘除、改写前的属主被还原——目录内
	// 用户内容零触碰(目录本身只在本次新建且仍空时摘除)。
	var managedComposeDir, createdDefaultDataDir, createdCustomDataDir string
	var ownership installClaim
	defer func() {
		if err == nil {
			return
		}
		if managedComposeDir != "" {
			_ = removeDirTree(managedComposeDir)
		}
		if createdDefaultDataDir != "" {
			_ = removeDirIfEmpty(createdDefaultDataDir)
		}
		ownership.compensate()
		if createdCustomDataDir != "" {
			_ = removeDirIfEmpty(createdCustomDataDir)
		}
	}()

	switch spec.Kind {
	case KindGeneric:
		// 预检先于一切盘面步骤(composecheck.go;解析失败 typed 拒绝,
		// 拒绝即无副作用):内容 + 参数插值(参数将被落成 .env,插值词典
		// 与引擎子进程同源——naslo-r5mr,适配层 mergeEnv 钉测)。
		// 自有根(compose 目录与数据目录)先算后传:纯字符串运算零盘面
		// 副作用,bind 源豁免判定据此放行应用自身数据面。
		genericDataDir := spec.CustomDataDir
		if genericDataDir == "" {
			genericDataDir = filepath.Join(s.dataRoot, app.UID)
		}
		ownRoots := []string{filepath.Join(s.composeRoot, app.UID), genericDataDir}
		deviations, perr := s.precheckInstall(ctx, spec.Kind, ComposeInput{
			Content: spec.ComposeContent,
			Env:     spec.Params,
		}, ownRoots, spec.AcceptSecurityDeviations)
		if perr != nil {
			return App{}, preflightFailure(perr)
		}
		if audit != nil && len(deviations) > 0 {
			if audit.details == nil {
				audit.details = map[string]string{}
			}
			audit.details["security_deviations"] = strings.Join(deviations, ";")
		}
		if audit != nil {
			if err = s.authorizeAppInstall(ctx, *audit, app.UID); err != nil {
				return App{}, err
			}
			authorized = true
		}
		composePath, ferr := s.placeComposeFile(uid, spec.ComposeContent)
		if ferr != nil {
			return App{}, ferr
		}
		managedComposeDir = filepath.Dir(composePath)
		app.ComposePath = composePath
		app.ComposeFingerprint = hashContent(spec.ComposeContent)
		// 向导参数 → compose 同目录 .env(naslo-6xx.3;compose 原生插值,
		// 裁决见 catalog.go)。空参数不落盘。失败沿既有补偿:目录是本次
		// 创建的托管 compose 目录,行未写,整目录随 defer 摘除。
		if perr := s.placeEnvFile(uid, spec.Params); perr != nil {
			return App{}, perr
		}
		dataDir := spec.CustomDataDir
		if dataDir == "" {
			dataDir = filepath.Join(s.dataRoot, uid)
			createdDefaultDataDir = dataDir
		}
		// 属主事实先于创建(naslo-ogxt9):安装前路径是否已存在决定它是
		// pre-existing 用户目录(不落标记,DeleteData 将拒绝销毁)还是本次
		// NAS 创建(落标记,销毁授权成立)。
		existed, xerr := false, error(nil)
		if spec.CustomDataDir != "" {
			existed, xerr = dirExists(dataDir)
			if xerr != nil {
				return App{}, xerr
			}
		}
		if derr := prepareDataDir(dataDir); derr != nil {
			return App{}, derr
		}
		if spec.CustomDataDir != "" {
			claim, cerr := claimInstallDataDir(dataDir, uid, existed)
			if cerr != nil {
				return App{}, cerr
			}
			ownership = claim
			if !existed {
				// 目录也是本次新建:补偿只摘空目录(MkdirAll 之前不存在,
				// 用户内容只可能是安装期间由本流程写入的)。
				createdCustomDataDir = dataDir
			}
		}
		app.DataDir = dataDir
		app.CustomDataDir = spec.CustomDataDir != ""
	case KindExternalCompose:
		info, serr := statFile(spec.ComposePath)
		if serr != nil {
			return App{}, preflightFailure(serr)
		}
		if !info.Mode().IsRegular() {
			cause := errs.E(errs.CodeSchemaInvalid,
				"compose path is not a regular file", "field", "composePath", "path", spec.ComposePath)
			return App{}, preflightFailure(cause)
		}
		// 预检在 stat(缺席 NOT_FOUND 已各归其位)之后、哈希基线之前:
		// 解析失败 typed 拒绝,用户原文件只读不动,零副作用。
		model, perr := s.precheck().Precheck(ctx, ComposeInput{Path: spec.ComposePath})
		if perr != nil {
			return App{}, preflightFailure(perr)
		}
		// 网络面准入门(naslo-imgm):导入与 Generic 安装同门——model 已在
		// 手,直接判跨边界直连,不重复解析。拒绝走 preflightFailure:仍处
		// 预检段(先于哈希与任何库写),用户原文件只读不动、零盘面副作用。
		// 此前该分支只取 model 算摘要从不过网络门,发现-导入路径
		// (import.go)同样汇入此无门分支——host/external 网络可安装并留下
		// 「拒启不拆」直连窗口。
		if nerr := refuseCrossBoundaryNetworks(model); nerr != nil {
			return App{}, preflightFailure(nerr)
		}
		// 安全姿态准入门(naslo-41uf1):与 Generic 同门。自有根 = 用户
		// 原文件的所在目录(相对 bind 在此解析)与可选的自定义数据目录。
		externalOwnRoots := []string{filepath.Dir(spec.ComposePath)}
		if spec.CustomDataDir != "" {
			externalOwnRoots = append(externalOwnRoots, spec.CustomDataDir)
		}
		deviations, derr := refuseUnadmittedSecurityPosture(model, externalOwnRoots, spec.AcceptSecurityDeviations)
		if derr != nil {
			return App{}, preflightFailure(derr)
		}
		if audit != nil && len(deviations) > 0 {
			if audit.details == nil {
				audit.details = map[string]string{}
			}
			audit.details["security_deviations"] = strings.Join(deviations, ";")
		}
		if audit != nil && audit.action == auditActionAppComposeImport {
			digest, derr := composeDeclarationDigest(model)
			if derr != nil {
				return App{}, preflightFailure(derr)
			}
			audit.details["declaration_digest"] = digest
		}
		fp, herr := hashFile(spec.ComposePath)
		if herr != nil {
			return App{}, preflightFailure(herr)
		}
		app.ComposePath = spec.ComposePath
		app.ComposeFingerprint = fp
		// 原项目名锚(naslo-q8s4p):只有运行导入携带(现场核验过的候选
		// 项目名);直接文件导入为空。形状已由 ImportRunning 的 validate
		// 冻结(非空、无 NUL、≤255 字节),此处照录。
		app.ComposeProject = spec.ComposeProject
		if audit != nil {
			if err = s.authorizeAppInstall(ctx, *audit, app.UID); err != nil {
				return App{}, err
			}
			authorized = true
		}
		if spec.CustomDataDir != "" {
			existed, xerr := dirExists(spec.CustomDataDir)
			if xerr != nil {
				return App{}, xerr
			}
			if derr := prepareDataDir(spec.CustomDataDir); derr != nil {
				return App{}, derr
			}
			claim, cerr := claimInstallDataDir(spec.CustomDataDir, uid, existed)
			if cerr != nil {
				return App{}, cerr
			}
			ownership = claim
			if !existed {
				createdCustomDataDir = spec.CustomDataDir
			}
			app.DataDir = spec.CustomDataDir
			app.CustomDataDir = true
		}
	}

	if err = s.insertApp(ctx, app, spec.Volumes, audit, txExt...); err != nil {
		return App{}, err
	}
	completed = true
	return app, nil
}

// insertApp is the single write transaction of Install: the partial UNIQUE
// index on Active names is the authority (TOCTOU-proof; 撞活名是 typed
// ALREADY_EXISTS),never a pre-read check. ExternalCompose rows carry one
// more in-tx guard (naslo-6xx.15,§3.2「同一真实实例……复用一份登记」):
// an Active app already registered for the same compose file refuses the
// import inside the same transaction — two registrations over one
// declaration can never interleave past the guard. 安装时数据映射批
// (naslo-0g55d)在同一事务落行:引用存在性同事务校验(裸列/墓碑 typed
// NOT_FOUND),任何一条失败整体回滚、盘面补偿由 install 的 defer 归零。
// 部署级引用权威缝(naslo-afde3)在场时,存在性改在事务外经缝校验
// (两进程拓扑下引用行在 Core 库,本库同名校恒空行;§9 网络不进写事务),
// 事务内的同库校验跳过;缝 typed 拒绝时零写入、盘面零效应。
func (s *Service) insertApp(ctx context.Context, app App, volumes []VolumeSpec, installAudit *appInstallAudit, txExt ...installTxExt) error {
	for _, spec := range volumes {
		if err := s.checkVolumeRef(ctx, spec); err != nil {
			return err
		}
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		if app.Kind == KindExternalCompose && app.ComposePath != "" {
			other, err := queries.GetActiveAppByComposePath(ctx, app.ComposePath)
			if err == nil {
				return errs.E(errs.CodeAlreadyExists,
					fmt.Sprintf("compose file %s is already imported by Active app %s", app.ComposePath, other),
					"composePath", app.ComposePath, "uid", other)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("apps: insert app: compose-path guard: %w", err)
			}
		}
		n, err := queries.InsertApp(ctx, opdb.InsertAppParams{
			ID: app.UID, Name: app.Name, Kind: app.Kind, Status: app.Status,
			ComposePath: app.ComposePath, ComposeFingerprint: app.ComposeFingerprint,
			ComposeProject: app.ComposeProject,
			DataDir:        app.DataDir, CustomDataDir: boolToInt(app.CustomDataDir),
			CreatedAt: jsonx.FormatTime(app.CreatedAt), UpdatedAt: jsonx.FormatTime(app.UpdatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("app name %q is already in use by an Active app", app.Name))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("apps: insert app affected %d rows, want 1", n))
		}
		if _, err := observeAppWrite(ctx, tx, app, "insert app"); err != nil {
			return err
		}
		// 安装时映射批(与 apps 行原子;准入顺序:引用存在性在写前核验
		// ——同库拓扑在同事务内校验,权威缝拓扑(naslo-afde3)已在事务
		// 外经缝校验、此处跳过——写入走与 AddVolume 同一条
		// insert-with-observation 腿)。
		for _, spec := range volumes {
			if s.volumeRefs == nil {
				if err := validateVolumeRefTx(ctx, tx, spec); err != nil {
					return err
				}
			}
			if _, err := insertVolumeTx(ctx, tx, app.UID, spec, app.CreatedAt); err != nil {
				return err
			}
		}
		if installAudit != nil {
			details := cloneAppAuditDetails(installAudit.details)
			details["phase"] = "completed"
			if err := appendAppsAuditTx(ctx, tx, installAudit.caller, installAudit.action, app.UID, auditResultOK, details); err != nil {
				return err
			}
		}
		for _, ext := range txExt {
			if err := ext(app, tx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) authorizeAppInstall(ctx context.Context, audit appInstallAudit, uid string) error {
	details := cloneAppAuditDetails(audit.details)
	details["phase"] = "authorized"
	return s.recordAppAudit(ctx, audit.caller, audit.action, uid, auditResultOK, details)
}

func (s *Service) recordAppAudit(ctx context.Context, caller AuditContext, action, target, result string, details map[string]string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		return appendAppsAuditTx(ctx, tx, caller, action, target, result, details)
	})
}

func cloneAppAuditDetails(src map[string]string) map[string]string {
	out := make(map[string]string, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	return out
}

// GetApp loads one app by stable UID; a missing row is typed NOT_FOUND.
// Uninstalled rows stay readable by design——"删除数据单独确认"与审计
// 需要数据引用(哪个 UID 占着哪份数据)。
func (s *Service) GetApp(ctx context.Context, uid string) (App, error) {
	var a App
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		a, err = getApp(ctx, q, uid)
		return err
	})
	return a, err
}

// ListApps returns every Active app in deterministic order. Uninstalled 行
// 不进产品列表(GetApp 按 UID 审计)。
func (s *Service) ListApps(ctx context.Context) ([]App, error) {
	var out []App
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListActiveApps(ctx)
		if err != nil {
			return fmt.Errorf("apps: list apps: %w", err)
		}
		for _, row := range rows {
			a, err := appFromDBRow(row)
			if err != nil {
				return err
			}
			out = append(out, a)
		}
		return nil
	})
	return out, err
}

func getApp(ctx context.Context, q sqlite.Querier, uid string) (App, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetAppByID(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, errs.E(errs.CodeNotFound, "app not found")
	}
	if err != nil {
		return App{}, fmt.Errorf("apps: load app: %w", err)
	}
	return appFromDBRow(row)
}

// appFromDBRow explicitly maps the generated SQL row into the domain model;
// stored timestamps are parsed here so corrupt facts fail closed.
func appFromDBRow(row opdb.App) (App, error) {
	a := App{
		UID: row.ID, Name: row.Name, Kind: row.Kind, Status: row.Status,
		ComposePath: row.ComposePath, ComposeFingerprint: row.ComposeFingerprint,
		ComposeProject: row.ComposeProject, Management: row.Management,
		DataDir: row.DataDir, CustomDataDir: row.CustomDataDir == 1,
		EntityVersion: row.EntityVersion,
	}
	// management 词表外的存量/越形值是坏事实:fail-closed(词表封闭是
	// v084 CHECK 与本映射的双钉;漂移即库面被绕过域写路径改写)。
	switch a.Management {
	case "", ManagementTakenOver:
	default:
		return App{}, errsInternal(fmt.Sprintf("apps: app %s carries management %q outside the vocabulary", a.UID, a.Management))
	}
	var err error
	if row.DataDestroyedAt != "" {
		if a.DataDestroyedAt, err = jsonx.ParseTime(row.DataDestroyedAt); err != nil {
			return App{}, errsInternal(fmt.Sprintf("apps: app %s has corrupt data_destroyed_at %q", a.UID, row.DataDestroyedAt))
		}
	}
	if a.CreatedAt, err = jsonx.ParseTime(row.CreatedAt); err != nil {
		return App{}, errsInternal(fmt.Sprintf("apps: app %s has corrupt created_at %q", a.UID, row.CreatedAt))
	}
	if a.UpdatedAt, err = jsonx.ParseTime(row.UpdatedAt); err != nil {
		return App{}, errsInternal(fmt.Sprintf("apps: app %s has corrupt updated_at %q", a.UID, row.UpdatedAt))
	}
	return a, nil
}

// observeAppWrite reads the persisted app in the same transaction and checks
// every stored field against the accepted write state.
func observeAppWrite(ctx context.Context, q sqlite.Querier, expected App, operation string) (App, error) {
	actual, err := getApp(ctx, q, expected.UID)
	if err != nil {
		return App{}, errsInternal(fmt.Sprintf("apps: %s: app %s read-back failed after the write: %v", operation, expected.UID, err))
	}
	if actual.UID != expected.UID || actual.Name != expected.Name || actual.Kind != expected.Kind ||
		actual.Status != expected.Status || actual.ComposePath != expected.ComposePath ||
		actual.ComposeFingerprint != expected.ComposeFingerprint ||
		actual.ComposeProject != expected.ComposeProject ||
		actual.Management != expected.Management ||
		actual.DataDir != expected.DataDir ||
		actual.CustomDataDir != expected.CustomDataDir || actual.EntityVersion != expected.EntityVersion ||
		!storedTimeEqual(actual.DataDestroyedAt, expected.DataDestroyedAt) ||
		jsonx.FormatTime(actual.CreatedAt) != jsonx.FormatTime(expected.CreatedAt) ||
		jsonx.FormatTime(actual.UpdatedAt) != jsonx.FormatTime(expected.UpdatedAt) {
		return App{}, errsInternal(fmt.Sprintf("apps: %s: app %s read-back differs from the accepted write state", operation, expected.UID))
	}
	return actual, nil
}

func storedTimeEqual(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() == b.IsZero()
	}
	return jsonx.FormatTime(a) == jsonx.FormatTime(b)
}

// classifyAppVersionConflict 把一次 CAS 零行退出归因到具体 typed 冲突
// (sharing/storage 域同款):行不存在是 NOT_FOUND;已卸载是
// DEPENDENCY_BLOCKED(重复卸载不是可重复授予);版本相符而 CAS 未命中是
// 并发变更,按 RESOURCE_VERSION_CONFLICT 报告当前事实(§4.3:拒绝旧提交、
// 回传现状,调用方基于新基线重读,不盲重试)。
func classifyAppVersionConflict(ctx context.Context, q sqlite.Querier, uid string, expected int64) error {
	cur, err := getApp(ctx, q, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("apps: reload app %s: %w", uid, err)
	}
	if cur.Status == StatusUninstalled && cur.EntityVersion == expected {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("app %s is already uninstalled: data retained at %q pending separate deletion confirmation", uid, cur.DataDir),
			"uid", uid, "status", cur.Status)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("app %s changed under the caller: expected entity_version %d, current %d",
			uid, expected, cur.EntityVersion),
		"uid", uid, "expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
