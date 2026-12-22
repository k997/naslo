package managercore

// sharingwiring_gerbera.go — DLNA/UPnP 媒体服务(Gerbera)Provider 在 Manager
// 的生产装配(naslo-ipkw7.3;docs/architecture.md §3.2/§4.1/§4.3/§5.2)。
// 面(api.GerberaService)与 Provider 管线(internal/providers/gerbera)在本仓
// 都已完整,缺的是生产调用方:cmd/nasd 退役(naslo-mht4)后 gerberawiring.go
// 随目录删除,Manager 侧没有接回。本文件按 Manager 形态重建那一面(只建
// 装配与投影,零 Provider 复制):登记身份、受控目录、Coordinator 串行、
// plan 基线缝、写后读回、审计发射与容器生命周期。
//
// ── 与 nasd 形态的结构性差异(逐条)───────────────────────────────────
//
//  1. 宿主路径折算:Manager 无 storage 台账(space_bindings 归 Core 库),
//     folderUid → 宿主路径走 Core folder 事实通道:Core 目录资源登记行的
//     Path ⊕ folder 相对路径(与 sharingwiring_smb.go 的渲染输入同缝)。
//     folder 不存在 = Core 的 typed NOT_FOUND 逐字透传;资源行不携带宿主
//     路径 = 渲染输入无法兑现挂载边界,typed SCHEMA_INVALID(零触碰)。
//  2. 登记对象是 NAS 自有管理片段:受控目录 <DataDir>/gerbera 下的
//     plan.json(Provider 的实例身份 = 控制配置存储与铸造 UID 的对应关
//     系,§3.2),由装配上线登记;不发明「探测宿主 Gerbera 即自动纳管」。
//  3. 命令类:providers/gerbera 的 init()(commands.go:56)在包被 import 时
//     自注册 docker/ss 类。Go 的包初始化先于 main/测试体,也先于 Build 调用
//     registerAndSealCommandClasses() 里的 executil.Seal()(wiring.go:140)
//     ——因此本文件 import 该包即完成「Seal 之前注册」的前置条件,本文件不
//     重复注册(重复注册同形状会幂等跳过,但重复调用没有意义)。
//
// 受控目录(0700,装配自建):config/(config.xml + .bak)、data/(容器 home
// 挂载)与 plan.json。内容源只以 Shared Folder 身份进提交面(§3.2「路径
// 只是访问位置」),装配在提交时折算宿主路径落进确认基线;挂载恒 ro(按
// 构造成立,provider 的 DeployArgs 固定 :ro,无谎报面)。
//
// 诚实边界(继承 nasd 与 Provider doc.go):后端无配置热加载——plan 提交
// 的 restartPending 恒 true,运行中容器在重建之前继续服务旧代际;docker
// 缺席/引擎方言不符/声明端口被占 = 生命周期动词 typed 拒绝,观察面照常
// (观察不跑引擎闸;ss/docker 缺席时对应轴按「证据没赚到」呈现,不发明
// 健康也不整体失败)。
//
// 并发与序列化(§4.3):同一实例的全部渲染+Apply+Deploy+Stop+观察走
// instance.Coordinator 的实例互斥(装配注入一份生产单例,纪元底线挂
// managerEpochLedger);读-渲染-写-读回在互斥之内全程。失败语义(诚实
// 三态):身份/基线/输入形状拒绝发生在任何宿主触碰之前(零触碰);Apply
// 的文件面三态回执由调用方按观察处置;deploy 的结算上限 = 容器在跑 +
// 门面已服务,其余 unknown(重观察,永不盲重试)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/jsonx"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// gerberaStateDirName 是 Gerbera 实例受控根在 Manager 数据目录下的子目录
// 名(路径语义单一来源:plan.json、config/、data/ 都在它之下)。
const gerberaStateDirName = "gerbera"

// gerberaFace 是装配完成的 Gerbera 生产面:控制面、登记身份、协调面与
// 容器生命周期的一份组合。组合根内可见(竖切测试经它驱动全链);它实现
// api.GerberaSurface(投影方法在本文件中部)。
type gerberaFace struct {
	db   *sqlite.DB
	core *CoreClient
	uid  string
	// dir 是受控根(实例指纹的定位词);paths 是文件面(plan.json 与
	// config.xml);dataDir 是容器 home 挂载的宿主目录。
	dir     string
	paths   gerbera.Paths
	dataDir string
	coord   *instance.Coordinator
	// life 是容器生命周期(生产形状:executil 类 + container 引擎探测)。
	life gerbera.Lifecycle
}

// assembleGerberaFace 实例化生产 Gerbera 面:受控目录、登记与(plan 在场
// 时的)开机身份连续性核验、协调面。任何一步失败都上抛——装配失败不留
// 半个事实。装配本身零宿主落笔(config/data 目录是 NAS 自己的管理目录,
// 不是对后端的触碰;plan.json 只在首次 Apply 落盘)。
func assembleGerberaFace(ctx context.Context, db *sqlite.DB, core *CoreClient, dataDir string) (*gerberaFace, error) {
	if db == nil || core == nil {
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: gerbera assembly requires the control database and the core folder-fact channel")
	}
	dir := filepath.Join(dataDir, gerberaStateDirName)
	configDir := filepath.Join(dir, "config")
	dataSub := filepath.Join(dir, "data")
	for _, d := range []string{dir, configDir, dataSub} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: gerbera assembly: create controlled instance directory %s: %v", d, err))
		}
	}
	paths := gerbera.Paths{
		PlanPath:   filepath.Join(dir, "plan.json"),
		ConfigPath: filepath.Join(configDir, "config.xml"),
	}
	if err := paths.Validate(); err != nil {
		return nil, err
	}

	// 登记面(naslo-lim.2 判据;naslo-myw74 修订):UID 从在场 plan 的 managed
	// 标记读回(同一部署跨重启同一身份);首落盘(plan 不在场)时从
	// <DataDir>/instances/ 下的身份标记读回预铸身份(同一受控目录的重启复用
	// 同一 UID)。指纹 = sha256(受控目录 ⊕ UID)——同路径重建(换了 UID)不
	// 再与旧登记同键,被替换的旧登记经 instance.Retire 显式退场。在场但无
	// 标记 = 装配 typed 拒绝(naslo-vhgcy 同批:外来内容不能默认为 Naslo
	// 状态)。
	uid, err := resolveInstanceUID(instanceIdentityRequest{
		DataDir:         dataDir,
		Provider:        gerbera.ProviderKind,
		ManagedPath:     paths.PlanPath,
		IdentityAnchor:  dir,
		Scene:           "nas-manager: gerbera assembly",
		Noun:            "managed plan",
		PathField:       "planPath",
		ParseManagedUID: gerbera.ManagedUID,
	})
	if err != nil {
		return nil, err
	}
	fp, err := gerbera.InstanceFingerprint(dir, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        gerbera.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  paths.PlanPath,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: gerbera assembly: instance registration: %w", err)
	}
	// 开机身份核验(尽力而为的观察,写闸才是强制点;形状照
	// sharingwiring_smb.go:149-165):plan 在场时出示新鲜证据核对登记身份;
	// 出示不了或与登记不符都如实留痕,实例级写入随后由 AuthorizeWrite
	// fail-closed 拒绝,装配本身不因身份事实拒绝上线。
	present, err := gerberaManagedPlanPresent(paths.PlanPath)
	if err != nil {
		return nil, err
	}
	if present {
		ev, aerr := gerbera.AttestInstance(paths.PlanPath)
		switch {
		case aerr != nil:
			log.Printf("nas-manager assembly: gerbera instance %s identity evidence unavailable (%v); management writes stay refused until re-registration", rec.UID, aerr)
		default:
			if _, verr := instance.VerifyIdentity(ctx, db, rec.UID, ev); verr != nil {
				log.Printf("nas-manager assembly: gerbera instance %s identity verification failed (%v); the dispute is on record and management writes stay refused", rec.UID, verr)
			}
		}
	}
	// 共同配置版本纪元的持久底线(managerEpochLedger 复用;实例互斥按实例
	// UID 分离,与 NFS/SMB 面各自持一份进程内纪元的形状一致)。
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: gerbera assembly: %w", err)
	}
	log.Printf("nas-manager assembly: gerbera instance %s registered (%s) at %s (plan %s, config %s, data %s; docker class registered=%v, ss class registered=%v)",
		rec.UID, outcome, dir, paths.PlanPath, paths.ConfigPath, dataSub,
		classRegistered(gerbera.ClassDeploy), classRegistered(gerbera.ClassSSUDP))
	return &gerberaFace{
		db: db, core: core, uid: rec.UID,
		dir: dir, paths: paths, dataDir: dataSub,
		coord: coord, life: gerbera.NewLifecycle(),
	}, nil
}

// classRegistered 是装配日志/诊断的只读在场查询(Lookup 不触碰 Seal)。
func classRegistered(name string) bool {
	_, ok := executil.Lookup(name)
	return ok
}

// gerberaManagedPlanPresent 观察受管 plan 的在场性并区分错误类(naslo-k7mu
// 同款裁剪):NotExist 是合法空态;其余 Stat 错误是「观察不了」不是「不
// 在场」——fail-closed typed 上抛,绝不静默当作缺席跳过身份闸。
func gerberaManagedPlanPresent(path string) (bool, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return false, nil
		}
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera managed plan %s cannot be inspected (%v); the identity gate refuses closed instead of treating the unobservable plan as absent", path, statErr))
	}
	return true, nil
}

// resolveOwn 核对 instanceUID 是本装配登记的那份 gerbera 实例(存在性单点
// 在登记面;未知 UID/别家 Provider 的登记一律 typed NOT_FOUND——本面只
// 服务自己的实例,反枚举)。
func (f *gerberaFace) resolveOwn(ctx context.Context, instanceUID string) error {
	rec, err := instance.Resolve(ctx, f.db, instanceUID)
	if err != nil {
		return err
	}
	if rec.Provider != gerbera.ProviderKind || rec.UID != f.uid {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("no gerbera instance %s is registered for this face", instanceUID),
			"instanceUid", instanceUID)
	}
	return nil
}

// identityGate 是实例级写入的身份闸(§3.2「无法重验时拒绝管理写入」;
// plan 缺席 = 首落盘,无身份可验,放行到 Apply 的基线缝——首落盘的文件
// 必须不在场)。登记态不是 Confirmed(身份争执未销案)一律 typed 拒绝。
func (f *gerberaFace) identityGate(ctx context.Context) error {
	rec, err := instance.Resolve(ctx, f.db, f.uid)
	if err != nil {
		return err
	}
	if rec.IdentityState != instance.StateConfirmed {
		return errs.E(instance.CodeIdentityDisputed, "gerbera: the registered instance identity is not confirmed")
	}
	if _, statErr := os.Stat(f.paths.PlanPath); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil
		}
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera: stat %s: %v", f.paths.PlanPath, statErr))
	}
	ev, err := gerbera.AttestInstance(f.paths.PlanPath)
	if err != nil {
		return err
	}
	_, err = instance.AuthorizeWrite(ctx, f.db, f.uid, ev)
	return err
}

// foldSources 把内容源声明折算成渲染输入行:folderUid → Core folder 事实
// → 目录资源宿主访问根 ⊕ folder 相对路径(路径只是访问位置,§3.2;与
// smb 渲染输入同一解析)。诚实边界:
//   - folder 不存在/已墓碑:Core 通道 typed NOT_FOUND 逐字透传;
//   - 资源行不携带宿主路径:渲染输入无法兑现挂载边界,typed 拒绝。
func (f *gerberaFace) foldSources(ctx context.Context, sources []api.GerberaSourceSpec) ([]gerbera.Source, error) {
	if len(sources) == 0 {
		return []gerbera.Source{}, nil
	}
	roots, err := f.core.ListRoots(ctx)
	if err != nil {
		return nil, err
	}
	rootPaths := make(map[string]string, len(roots))
	for _, r := range roots {
		rootPaths[r.UID] = strings.TrimSpace(r.Path)
	}
	out := make([]gerbera.Source, 0, len(sources))
	for _, s := range sources {
		cf, err := f.core.GetFolder(ctx, s.FolderUID)
		if err != nil {
			return nil, err
		}
		root, ok := rootPaths[cf.RootUID]
		if !ok || root == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("gerbera render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is mounted", cf.UID, cf.RootUID),
				"folderUid", cf.UID, "rootUid", cf.RootUID)
		}
		out = append(out, gerbera.Source{
			FolderUID: cf.UID,
			Name:      s.Name,
			HostPath:  filepath.Join(root, cf.Path),
		})
	}
	return out, nil
}

// renderInput 把提交体折叠成渲染输入(装配自有事实:InstanceUID;内容源
// 路径折算)。渲染门先跑(纯函数,形状 bug 在触任何宿主状态之前 422)。
func (f *gerberaFace) renderInput(ctx context.Context, req api.GerberaPlanRequest) (gerbera.ConfigInput, error) {
	srcs, err := f.foldSources(ctx, req.Sources)
	if err != nil {
		return gerbera.ConfigInput{}, err
	}
	in := gerbera.ConfigInput{
		InstanceUID:  f.uid,
		FriendlyName: req.FriendlyName,
		Port:         req.Port,
		IP:           req.IP,
		Image:        req.Image,
		Sources:      srcs,
	}
	if _, err := gerbera.RenderPlan(in); err != nil {
		return gerbera.ConfigInput{}, err
	}
	return in, nil
}

// ApplyPlan 是 plan 提交的生产执行体(§4.3 全程):实例互斥 → 身份闸 →
// 渲染门(纯函数,零触碰)→ plan 基线缝(ExpectedPlanDigest 重验,漂移
// typed RESOURCE_VERSION_CONFLICT 且宿主零触碰)→ Provider Apply(渲染/
// 原子写/读回复核/文件面观察)→ 写后读回 digest → 审计发射 → 回执。
// actor 是会话主体 UID(sharing.gerbera.plan_apply 审计行的 actor;空 =
// 无主体的内部调用,不落账)。
func (f *gerberaFace) ApplyPlan(ctx context.Context, instanceUID string, req api.GerberaPlanRequest, actor string) (api.GerberaPlanReceiptView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.GerberaPlanReceiptView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.GerberaPlanReceiptView{}, err
	}
	defer unlock()
	if err := f.identityGate(ctx); err != nil {
		return api.GerberaPlanReceiptView{}, err
	}
	in, err := f.renderInput(ctx, req)
	if err != nil {
		return api.GerberaPlanReceiptView{}, err
	}

	// plan 基线缝:调用方 ExpectedPlanDigest 钉住上一代落盘 plan(空 = 首
	// 落盘,文件必须不在场);不符 = 外部漂移,typed 拒绝,任何写入(含
	// 备份)之前。
	priorPlanDigest := managerAuditDigestAbsent
	currentPlan, err := os.ReadFile(f.paths.PlanPath)
	switch {
	case err == nil:
		priorPlanDigest = gerbera.Digest(string(currentPlan))
		if priorPlanDigest != req.ExpectedPlanDigest {
			return api.GerberaPlanReceiptView{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("gerbera apply: the persisted plan at %q changed outside this submission (expected baseline %s, observed %s); the stale submission is refused — re-observe and resubmit on the current generation",
					f.paths.PlanPath, gerberaBaselineWord(req.ExpectedPlanDigest), priorPlanDigest),
				"path", f.paths.PlanPath, "observedDigest", priorPlanDigest)
		}
	case errors.Is(err, fs.ErrNotExist):
		if req.ExpectedPlanDigest != "" {
			return api.GerberaPlanReceiptView{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("gerbera apply: the persisted plan at %q is gone since the caller's baseline %s; the stale submission is refused — re-observe and resubmit",
					f.paths.PlanPath, req.ExpectedPlanDigest),
				"path", f.paths.PlanPath, "observedDigest", "")
		}
	default:
		return api.GerberaPlanReceiptView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera apply: the persisted plan %s is unreadable: %v", f.paths.PlanPath, err))
	}
	// config 半的期望基线:plan 基线非空时取当前落盘字节(两份产物总是
	// 一起写,同代际缝);首落盘必须为空(Provider Apply 钉死文件不在场)。
	priorConfigDigest := gerberaConfigBaseline(f.paths.ConfigPath, req.ExpectedPlanDigest)
	// 持久确认基线对照(nasd 同缝,naslo-csu9):ExpectedPlanDigest 只钉住
	// plan 半与提交窗口的竞态;跨重启的外部漂移由控制库的确认指纹拒绝,
	// 外部修改不会被静默覆盖。
	if err := f.checkManagedConfigBaseline(ctx, in, currentPlan); err != nil {
		return api.GerberaPlanReceiptView{}, err
	}

	receipt, err := gerbera.Apply(f.paths, in, gerbera.ApplyBaselines{
		PlanDigest:   req.ExpectedPlanDigest,
		ConfigDigest: priorConfigDigest,
	})
	if err != nil && receipt.PlanDigest == "" {
		// 零触碰 typed 拒绝(身份/授权/基线/渲染/备份读):无宿主效果,
		// typed 拒绝即记录,不落账。
		return api.GerberaPlanReceiptView{}, err
	}
	// 写腿已过基线缝:落盘事实以真实读回为证(失败腿也一样——读不出 =
	// 如实缺席,绝不拿渲染输入冒充观察)。同一次读回参与审计发射。
	observed := f.observedGerberaDigests()
	view := api.GerberaPlanReceiptView{
		State:          string(receipt.State),
		RestartPending: true,
		Detail:         receipt.Detail,
		Observation:    gerberaObservationView(instanceUID, receipt.Observation, true, "", false),
	}
	if observed.plan.ok {
		view.PlanDigest = observed.plan.digest
	}
	if observed.config.ok {
		view.ConfigDigest = observed.config.digest
	}
	f.recordGerberaPlanApplyAudit(ctx, actor, instanceUID, in,
		priorPlanDigest, priorConfigDigest, receipt, observed, err)
	if err != nil {
		return api.GerberaPlanReceiptView{}, err
	}
	if receipt.Err != nil {
		view.Detail = joinManagerDetail(view.Detail, "failure on record: "+receipt.Err.Error())
	}
	// 共同版本发布腿(nasd naslo-rjqp 同缝):只有写后读回复核的落盘事实
	// 成立才发布——发布闸钉文件事实,部署三态留在回执(容器轴不参与)。
	if perr := f.publishConfirmedGeneration(ctx, receipt, observed); perr != nil {
		return api.GerberaPlanReceiptView{}, perr
	}
	return view, nil
}

// checkManagedConfigBaseline 对照控制库的持久确认基线(nasd 同缝,
// naslo-csu9;出处 bd naslo-mwtp 用户裁决通则——「不得把外部状态自动重基为
// 新基线,也不得静默覆盖」):
//   - 观察指纹(plan⊕config 双 digest 拼接)≠ 确认指纹 = 外部漂移,typed
//     RESOURCE_VERSION_CONFLICT,外部字节保留;
//   - 双文件在场而没有持久基线 = 按冲突拒绝(不能把首次观察到的内容默认
//     为 Naslo 状态),操作者备份移出后再显式重渲染;
//   - 自伤半代际(一次 Apply 物理上两次 rename,崩溃落在两次写之间;一半是
//     本次渲染、另一半等于确认基线)可证时放行,由本次提交补完整代。
func (f *gerberaFace) checkManagedConfigBaseline(ctx context.Context, in gerbera.ConfigInput, currentPlan []byte) error {
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigGerbera, f.paths.PlanPath)
	if err != nil {
		return err
	}
	observedPlan := ""
	if len(currentPlan) > 0 {
		observedPlan = gerbera.Digest(string(currentPlan))
	}
	observedConfig := ""
	if raw, rerr := os.ReadFile(f.paths.ConfigPath); rerr == nil {
		observedConfig = gerbera.Digest(string(raw))
	} else if !errors.Is(rerr, fs.ErrNotExist) {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera apply: the managed config %s is unreadable (fail closed): %v", f.paths.ConfigPath, rerr))
	}
	observedFp := gerberaManagedFingerprint(observedPlan, observedConfig)
	if !ok {
		if observedPlan == "" && observedConfig == "" {
			return nil // 首落盘合法空态(双文件缺席)。
		}
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: gerbera managed files at %s and %s exist without a persisted confirmed baseline; back them up and move them out of the managed paths before explicitly requesting a fresh render", f.paths.PlanPath, f.paths.ConfigPath),
			"planPath", f.paths.PlanPath, "configPath", f.paths.ConfigPath,
			"observedFingerprint", observedFp)
	}
	if baseline == observedFp {
		return nil
	}
	if f.halfGenerationResidue(baseline, observedPlan, observedConfig, in) {
		log.Printf("nas-manager: gerbera instance %s self-inflicted half-generation residue identified (confirmed %q, observed %q: one managed file holds Naslo's interrupted render, the other holds the confirmed baseline); the apply completes the whole generation from this submission's render", f.uid, baseline, observedFp)
		return nil
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("nas-manager: gerbera managed files changed outside Naslo (confirmed %q, observed %q); review the external edit and resolve it before resubmitting the plan", baseline, observedFp),
		"planPath", f.paths.PlanPath, "configPath", f.paths.ConfigPath,
		"expectedFingerprint", baseline, "observedFingerprint", observedFp)
}

// gerberaManagedFingerprint 是双文件确认指纹的确定性拼接(与 nasd 同词形:
// "plan=<digest>;config=<digest>"——不发明第二套拼接)。
func gerberaManagedFingerprint(planDigest, configDigest string) string {
	return "plan=" + planDigest + ";config=" + configDigest
}

// parseGerberaManagedFingerprint 把拼接形态拆回两份 digest;形状不符或任一
// 半为空 = false,不猜。
func parseGerberaManagedFingerprint(fp string) (planDigest, configDigest string, ok bool) {
	rest, ok := strings.CutPrefix(fp, "plan=")
	if !ok {
		return "", "", false
	}
	plan, config, ok := strings.Cut(rest, ";config=")
	if !ok || plan == "" || config == "" {
		return "", "", false
	}
	return plan, config, true
}

// halfGenerationResidue 识别自伤半代际(nasd rbxh 同款判据):一次 Apply 物理
// 上两次 rename,崩溃落在两次写之间留下「一个文件 = 本方中断渲染、另一个 =
// 确认基线」。渲染对同一 ConfigInput 确定,在场文件 digest 逐字等于重渲染
// digest 即证明该半是本方产物。两副形状:plan=新渲染/config=基线,或镜像
// plan=基线/config=新渲染。识别不成立 = 真外部漂移;渲染失败 = 无法自证,
// 一律按未识别返回 false(fail closed)。
func (f *gerberaFace) halfGenerationResidue(baseline, observedPlan, observedConfig string, in gerbera.ConfigInput) bool {
	basePlan, baseConfig, ok := parseGerberaManagedFingerprint(baseline)
	if !ok {
		return false
	}
	artPlan, err := gerbera.RenderPlan(in)
	if err != nil {
		return false
	}
	artConfig, err := gerbera.RenderConfig(in)
	if err != nil {
		return false
	}
	switch {
	case observedPlan == artPlan.Digest && observedConfig == baseConfig:
		return true
	case observedPlan == basePlan && observedConfig == artConfig.Digest:
		return true
	}
	return false
}

// publishConfirmedGeneration 是写后读回的确认腿:两个管理文件的真实读回
// 必须逐字复现本次渲染代际(receipt 的 Plan/ConfigDigest)才
//  1. 把双 digest 指纹落进 managed_config_baselines(跨重启漂移锚),并
//  2. 经实例 Coordinator 发布共同配置版本(同指纹折叠为同一版本)。
//
// 证据缺席(读不出/digest 不符/回执未 applied)如实不发布,不伪造;基线
// 落库失败 typed 上抛(基线缺席会让下次提交按「在场无基线」冲突拒绝,静默
// 吞掉等于把拒绝搬到更晚且更难归因的位置)。
func (f *gerberaFace) publishConfirmedGeneration(ctx context.Context, receipt gerbera.ApplyReceipt, observed gerberaObservedFiles) error {
	if receipt.State != gerbera.StateApplied || receipt.PlanDigest == "" || receipt.ConfigDigest == "" {
		return nil // 渲染代际缺席或未结算 = 无可发布。
	}
	if !observed.plan.ok || !observed.config.ok ||
		observed.plan.digest != receipt.PlanDigest || observed.config.digest != receipt.ConfigDigest {
		return nil // 落盘不复现本次渲染代际 = 发布证据缺席,不冒充已验证。
	}
	fp := gerberaManagedFingerprint(observed.plan.digest, observed.config.digest)
	if err := f.db.SaveManagedConfigBaseline(ctx, sqlite.ManagedConfigGerbera, f.paths.PlanPath, fp); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera apply succeeded but the durable confirmed baseline for %s could not be saved: %v", f.paths.PlanPath, err))
	}
	prev, had := f.coord.InstanceConfig(f.uid)
	v, changed, err := f.coord.PublishConfig(ctx, f.uid, fp)
	if err != nil {
		log.Printf("nas-manager: gerbera instance %s common config version publication failed: %v", f.uid, err)
		return nil
	}
	switch {
	case !had:
		log.Printf("nas-manager: gerbera instance %s published common config version epoch=%d (fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(v.Fingerprint))
	case changed:
		log.Printf("nas-manager: gerbera instance %s common config version advanced to epoch=%d (new generation; previous fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(prev.Fingerprint))
	default:
		// 同指纹折叠:重复提交不推进纪元。
	}
	return nil
}

// gerberaConfigBaseline 推导 config 半的期望基线:plan 基线与 config 基线是
// 同一代际缝的两半(装配总是一起写)——plan 基线非空时取当前落盘字节;
// 首落盘(plan 基线空)= 空(Provider Apply 钉死 config 不在场)。读失败按
// 缺席处理,真正的不一致由 Apply 的基线重验拒绝。
func gerberaConfigBaseline(configPath, planBaseline string) string {
	if planBaseline == "" {
		return ""
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	return gerbera.Digest(string(raw))
}

// gerberaObservedDigest 是一次文件读回的 digest 事实(ok=false = 读不出,
// 如实缺席)。
type gerberaObservedDigest struct {
	digest string
	ok     bool
}

type gerberaObservedFiles struct {
	plan   gerberaObservedDigest
	config gerberaObservedDigest
}

// observedGerberaDigests 是提交结算后对两个管理文件的真实读回(审计与回执
// 共用的观察事实;读失败 = 证据缺席,不冒充)。
func (f *gerberaFace) observedGerberaDigests() gerberaObservedFiles {
	var out gerberaObservedFiles
	if body, err := os.ReadFile(f.paths.PlanPath); err == nil {
		out.plan = gerberaObservedDigest{digest: gerbera.Digest(string(body)), ok: true}
	}
	if body, err := os.ReadFile(f.paths.ConfigPath); err == nil {
		out.config = gerberaObservedDigest{digest: gerbera.Digest(string(body)), ok: true}
	}
	return out
}

// Deploy 是容器部署/重建的生产执行体:实例互斥 → 存在性/类别核对 → 身份
// 闸 → plan 在场核对(无 plan 无可部署,typed 拒绝——「部署什么」必须先
// 有确认基线)→ Provider 生命周期(引擎方言闸 → 占用闸 → 移除旧容器 →
// run -d → 门面结算)。actor 是会话主体 UID;审计按真实执行与观察事实
// 独立结算。
func (f *gerberaFace) Deploy(ctx context.Context, instanceUID string, actor string) (view api.GerberaDeployReceiptView, resultErr error) {
	var facts gerbera.DeployReceipt
	defer func() {
		f.auditLifecycle(ctx, actor, instanceUID, audit.ActionSharingGerberaDeploy,
			facts.Executed, facts.Outcome, facts.Container, facts.Face, resultErr)
	}()
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	defer unlock()
	if err := f.identityGate(ctx); err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	raw, err := os.ReadFile(f.paths.PlanPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return api.GerberaDeployReceiptView{}, errs.E(errs.CodeSchemaInvalid,
				"gerbera deploy: no plan is persisted for this instance (first landing); submit a plan before deploying",
				"path", f.paths.PlanPath)
		}
		return api.GerberaDeployReceiptView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera deploy: the persisted plan %s is unreadable: %v", f.paths.PlanPath, err))
	}
	in, err := gerbera.PlanInputOf(string(raw))
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	name, err := gerbera.ContainerName(f.uid)
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	receipt, err := f.life.Deploy(ctx, name, in, f.paths, f.dataDir, in.Port)
	facts = receipt
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	return gerberaDeployView(receipt), nil
}

// Stop 是容器移除的生产执行体:实例互斥 → 存在性/类别核对 → 身份闸 →
// Provider 生命周期(引擎闸 → rm -f → 状态结算)。actor 同 Deploy 的主体
// 缝。plan 不需要在场:移除一个容器不消费「部署什么」。
func (f *gerberaFace) Stop(ctx context.Context, instanceUID string, actor string) (view api.GerberaDeployReceiptView, resultErr error) {
	var facts gerbera.ContainerState
	defer func() {
		f.auditLifecycle(ctx, actor, instanceUID, audit.ActionSharingGerberaStop,
			facts.Executed, facts.Outcome, facts, nil, resultErr)
	}()
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	defer unlock()
	if err := f.identityGate(ctx); err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	name, err := gerbera.ContainerName(f.uid)
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	st, err := f.life.Stop(ctx, name)
	facts = st
	if err != nil {
		return api.GerberaDeployReceiptView{}, err
	}
	return api.GerberaDeployReceiptView{
		State:     "stopped",
		Container: gerberaContainerView(st),
		Detail:    "the container is absent after the remove leg; the port refusal is shown by the next observation",
	}, nil
}

// Observation 是观察端点的生产执行体:实例互斥内的完整观察(门面/文件/
// 容器/占用轴)。plan 缺席(首落盘前)= 不发明观察(planPersisted:false
// + Detail);plan 在场 → PlanInputOf 重建输入 → 文件轴 + 容器轴 + 占用轴
// + 门面轴。观察是读面:不跑身份闸、不做授权核对——身份/授权的事实问题
// 正是观察要暴露的。
//
// 工具缺席的诚实边界:docker/ss 类缺席时对应轴按「证据没赚到」呈现(容器
// 轴进 Detail,占用轴整体省略并记 Detail),观察整体仍然可读——禁用的是
// 生命周期管理面,不是观察面。
func (f *gerberaFace) Observation(ctx context.Context, instanceUID string) (api.GerberaObservationView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.GerberaObservationView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.GerberaObservationView{}, err
	}
	defer unlock()
	raw, rerr := os.ReadFile(f.paths.PlanPath)
	if rerr != nil {
		if errors.Is(rerr, fs.ErrNotExist) {
			return api.GerberaObservationView{
				InstanceUID:   instanceUID,
				PlanPersisted: false,
				Detail:        "no plan is persisted for this instance (first landing); nothing has been rendered, deployed or observed",
			}, nil
		}
		return api.GerberaObservationView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: gerbera observation: the persisted plan %s is unreadable: %v", f.paths.PlanPath, rerr))
	}
	in, err := gerbera.PlanInputOf(string(raw))
	if err != nil {
		return api.GerberaObservationView{}, err
	}
	obs, occupancyKnown, detail, err := f.observe(ctx, in)
	if err != nil {
		return api.GerberaObservationView{}, err
	}
	view := gerberaObservationView(instanceUID, obs, true, detail, occupancyKnown)
	view.PlanDigest = gerbera.Digest(string(raw))
	return *view, nil
}

// observe 是一次完整观察(装配缝:文件读回 + 容器 + 占用 + 门面)。返回
// 占用轴是否赚到证据(缺席不投影零值占用表——「没看见」不是「没有」)
// 与装配层的事实补充。
func (f *gerberaFace) observe(ctx context.Context, in gerbera.ConfigInput) (gerbera.Observation, bool, string, error) {
	planBytes, configBytes, err := gerbera.ReadManagedFiles(f.paths)
	if err != nil {
		return gerbera.Observation{}, false, "", err
	}
	obs, err := gerbera.ObserveFiles(in, planBytes, configBytes)
	if err != nil {
		return gerbera.Observation{}, false, "", err
	}
	detail := ""
	// 容器轴(缺席是事实不是错误;引擎/类缺席 = 轴证据没赚到,如实记
	// Detail——观察不冒充健康,也不整体失败)。
	name, err := gerbera.ContainerName(f.uid)
	if err != nil {
		return gerbera.Observation{}, false, "", err
	}
	if st, serr := f.life.State(ctx, name); serr == nil {
		obs.Container = st
	} else {
		obs.Container = gerbera.ContainerState{Detail: "the container axis could not be read: " + serr.Error()}
		detail = joinManagerDetail(detail, "the container axis could not be read: "+serr.Error())
	}
	// 占用轴:ss 缺席/失败 = 证据没赚到,不投影零值(那会谎报「无占用」)。
	occupancyKnown := false
	if occ, oerr := gerbera.ObserveOccupancy(ctx, gerbera.ProductionSS, in.Port); oerr == nil {
		obs.Occupancy = occ
		occupancyKnown = true
	} else {
		detail = joinManagerDetail(detail, "the occupancy axis could not be read: "+oerr.Error())
	}
	// 门面轴(声明端点;IP 空 = 通配 → 回环/主接口最短证据,边界在
	// Detail)。
	udn, err := gerbera.UDN(in.InstanceUID)
	if err != nil {
		return gerbera.Observation{}, false, "", err
	}
	face, err := gerbera.ProbeFace(ctx, in.IP, in.Port, in.FriendlyName, udn)
	if err != nil {
		return gerbera.Observation{}, false, "", err
	}
	obs.Face = &face
	obs.Availability = gerbera.FoldObservation(obs)
	return obs, occupancyKnown, detail, nil
}

// ── api.GerberaSurface 投影(逐字段搬运;不折叠、不改写)───────────────

func gerberaContainerView(st gerbera.ContainerState) *api.GerberaContainerView {
	return &api.GerberaContainerView{Present: st.Present, Running: st.Running, Status: st.Status, Detail: st.Detail}
}

func gerberaOccupancyView(occ gerbera.Occupancy) *api.GerberaOccupancyView {
	return &api.GerberaOccupancyView{
		UDPOccupied: occ.UDPOccupied, UDPHolders: occ.UDPHolders,
		TCPOccupied: occ.TCPOccupied, TCPHolders: occ.TCPHolders,
		UnreadableRows: occ.UnreadableRows,
	}
}

func gerberaFaceProbeView(fp *gerbera.FaceProbe) *api.GerberaFaceProbeView {
	if fp == nil {
		return nil
	}
	return &api.GerberaFaceProbeView{
		Outcome: string(fp.Outcome), Detail: fp.Detail,
		ObservedFriendlyName: fp.ObservedFriendlyName, ObservedUDN: fp.ObservedUDN,
	}
}

func gerberaL2View(r gerbera.L2Result) *api.GerberaL2View {
	return &api.GerberaL2View{Outcome: string(r.Outcome), Detail: r.Detail}
}

func gerberaL3View(r gerbera.L3Result) *api.GerberaL3View {
	return &api.GerberaL3View{Outcome: string(r.Outcome), Diagnosis: r.Diagnosis,
		ExpectedDigest: r.ExpectedDigest, ObservedDigest: r.ObservedDigest}
}

// gerberaObservationView 把 Provider 观察投影成 wire 视图(逐字段搬运)。
// persisted=false 时返回首落盘前形状。两条缺席纪律:
//   - occupancyKnown=false 时不投影占用指针(证据没赚到,不拿零值冒充
//     「无占用」);
//   - 容器轴只在真实读过(Known)或带有「读不出」的说明时才投影(Apply
//     回执的观察是文件面折叠,容器轴结构上没有被观察——不投影 present:false
//     冒充「已确认未部署」)。
func gerberaObservationView(instanceUID string, obs gerbera.Observation, persisted bool, detail string, occupancyKnown bool) *api.GerberaObservationView {
	view := &api.GerberaObservationView{
		InstanceUID:    instanceUID,
		PlanPersisted:  persisted,
		Availability:   obs.Availability,
		Face:           gerberaFaceProbeView(obs.Face),
		Plan:           gerberaL2View(obs.Plan),
		Config:         gerberaL2View(obs.Config),
		RenderedPlan:   gerberaL3View(obs.RenderedPlan),
		RenderedConfig: gerberaL3View(obs.RenderedConfig),
		Detail:         detail,
	}
	if obs.Container.Known || obs.Container.Detail != "" {
		view.Container = gerberaContainerView(obs.Container)
	}
	if occupancyKnown {
		view.Occupancy = gerberaOccupancyView(obs.Occupancy)
	}
	return view
}

func gerberaDeployView(r gerbera.DeployReceipt) api.GerberaDeployReceiptView {
	return api.GerberaDeployReceiptView{
		State:     r.State,
		Container: gerberaContainerView(r.Container),
		Face:      gerberaFaceProbeView(r.Face),
		Occupancy: gerberaOccupancyView(r.Occupancy),
		Detail:    r.Detail,
	}
}

// gerberaBaselineWord 是拒绝文案里的基线呈现(空 = 首落盘)。
func gerberaBaselineWord(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

// ── sharing.gerbera.plan_apply 审计发射缝(naslo-i7ou.7,§12)─────────────

// managerAuditDigestAbsent 是「提交前文件不在场(首次落盘)」的 prior
// digest 词(缺席是确定事实,用词标记;真未知按缺席纪律省略键)。
const managerAuditDigestAbsent = "none"

// recordGerberaPlanApplyAudit 在独立事务内落一条
// sharing.gerbera.plan_apply 审计行(§12;动作词汇经 audit.AppendTx 白名单
// 回底——装配层直接 import audit 域,词汇单点在域)。审计骑不了业务事务:
// apply 链没有控制库事务,台账是 plan.json/config.xml 本身,落账是事后
// 事实缝。
//
// 诚实边界:OK 只证明两个文件读回复核为新代际(restart_pending 恒 true,
// 容器是否已服务该代际不可证);确证失败腿 = FAILED;回执不结算 =
// UNCERTAIN(只重观察,永不盲重写)。actor 空 = 无主体不发射;审计写失败
// loudly 记日志,不吞也不伪装动作失败。
func (f *gerberaFace) recordGerberaPlanApplyAudit(ctx context.Context, actor, instanceUID string,
	in gerbera.ConfigInput, priorPlanDigest, priorConfigDigest string,
	receipt gerbera.ApplyReceipt, observed gerberaObservedFiles, applyErr error) {
	if actor == "" {
		return // 无主体无账。
	}
	details := map[string]string{
		"phase":               "completed",
		"scopes":              "SharedConfig",
		"affected_digest":     gerberaAffectedDigest(in),
		"affected_count":      fmt.Sprint(len(in.Sources) + 3),
		"prior_plan_digest":   managerPriorDigestWord(priorPlanDigest),
		"prior_config_digest": managerPriorDigestWord(priorConfigDigest),
		"config_state":        gerberaApplyStateWord(receipt.State),
		"restart_pending":     fmt.Sprint(receipt.RestartPending),
	}
	result := audit.ResultOK
	var cause error
	switch {
	case applyErr != nil:
		result, cause = audit.ResultFailed, applyErr
	case receipt.State == gerbera.StateApplied:
		// OK 只证明两个文件读回复核为新代际;容器是否已服务该代际不可证。
	default:
		result, cause = audit.ResultUncertain, receipt.Err
	}
	if observed.plan.ok {
		details["plan_digest"] = observed.plan.digest
	}
	if observed.config.ok {
		details["config_digest"] = observed.config.digest
	}
	if result != audit.ResultOK {
		details["reason"] = planApplyAuditReason(cause, "UNSETTLED_OUTCOME")
	}
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source: audit.SourceAPI, ActorID: actor,
			Action: audit.ActionSharingGerberaPlanApply,
			Target: instanceUID, Result: result, Details: details,
		})
	}); err != nil {
		log.Printf("nas-manager: gerbera plan_apply audit write failed (instance=%s actor=%s action-result=%s): %v",
			instanceUID, actor, result, err)
	}
}

// gerberaApplyStateWord 是回执文件面裁决的审计词(applied/unknown;空裁决
// 也是 unknown——不结算就是不结算,不发明第三词)。
func gerberaApplyStateWord(state gerbera.ApplyState) string {
	if state == gerbera.StateApplied {
		return string(gerbera.StateApplied)
	}
	return string(gerbera.StateUnknown)
}

// managerPriorDigestWord 把 prior digest 事实投进审计词:空 = 提交前不在场
// (首次落盘,确定事实记 none);非空 = 已核验的前代 digest。
func managerPriorDigestWord(prior string) string {
	if prior == "" {
		return managerAuditDigestAbsent
	}
	return prior
}

// gerberaAffectedProjection 是影响面的非秘密业务引用投影(§12:影响项为
// 稳定业务引用——folder UID 与容器内挂载名,不含折算宿主路径;服务面字段
// 与镜像钉版是声明本身)。sha256(canonical JSON) 进 affected_digest,投影
// 字节永不直接入审计。
type gerberaAffectedProjection struct {
	Action       string                  `json:"action"`
	Provider     string                  `json:"provider"`
	Instance     string                  `json:"instance"`
	FriendlyName string                  `json:"friendly_name"`
	Port         string                  `json:"port"`
	IP           string                  `json:"ip,omitempty"`
	Image        string                  `json:"image"`
	Sources      []gerberaAffectedSource `json:"sources"`
}

type gerberaAffectedSource struct {
	Folder string `json:"folder"`
	Name   string `json:"name"`
}

// gerberaAffectedDigest 计算 affected 投影的确定性摘要(sources 按挂载名
// 序,与渲染器同序;同申报恒同摘要)。
func gerberaAffectedDigest(in gerbera.ConfigInput) string {
	p := gerberaAffectedProjection{
		Action:       string(instance.ActionConfigApply),
		Provider:     gerbera.ProviderKind,
		Instance:     in.InstanceUID,
		FriendlyName: in.FriendlyName,
		Port:         fmt.Sprint(in.Port),
		IP:           in.IP,
		Image:        in.Image,
		Sources:      []gerberaAffectedSource{},
	}
	srcs := make([]gerberaAffectedSource, 0, len(in.Sources))
	for _, s := range in.Sources {
		srcs = append(srcs, gerberaAffectedSource{Folder: s.FolderUID, Name: s.Name})
	}
	sort.Slice(srcs, func(i, j int) bool { return srcs[i].Name < srcs[j].Name })
	p.Sources = srcs
	encoded, err := jsonx.CanonicalJSON(p)
	if err != nil {
		// 封闭形状的投影编码不会失败;真失败时审计不得携带未投影的影响面。
		return "unprojectable"
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// auditLifecycle 是 deploy/stop 的生命周期审计发射缝:宿主效果已经发生
// 之后,结局事实单独落 audit_events(lifecycleaudit.go 的公共缝;失败
// loudly 记日志,不吞也不伪装动作失败)。
func (f *gerberaFace) auditLifecycle(ctx context.Context, actor, target string, action audit.Action, entered bool, outcome string, container gerbera.ContainerState, face *gerbera.FaceProbe, cause error) {
	desired := "deployed"
	if action == audit.ActionSharingGerberaStop {
		desired = "absent"
	}
	details := map[string]string{"desired_state": desired}
	if container.Known {
		if !container.Present {
			details["container_state"] = "absent"
		} else if container.Status != "" {
			details["container_state"] = gerberaContainerStateWord(container.Status)
		}
	}
	if face != nil {
		details["face_state"] = string(face.Outcome)
	}
	result := audit.ResultUncertain
	switch outcome {
	case "succeeded":
		result = audit.ResultOK
	case "failed":
		result = audit.ResultFailed
	}
	appendLifecycleAudit(ctx, f.db, actor, target, action, entered, result, details, cause)
}

// gerberaContainerStateWord 把 docker 原生状态词投进审计词表(docker 词汇
// 外的值记 Unknown,不发明)。
func gerberaContainerStateWord(status string) string {
	switch status {
	case "created", "restarting", "running", "removing", "paused", "exited", "dead":
		return status
	default:
		return "Unknown"
	}
}

// newGerberaHandler 把装配面 + 会话门通道 + 管理角色门组成 http.Handler
// (消费轮的三步接线之一;主会话据此挂 apiMux 的 /api/v1/sharing/gerbera
// 最长前缀)。拒绝审计腿必填(api.NewGerberaService 构造期 fail-closed)。
func newGerberaHandler(s *gerberaFace, resolver api.SessionResolver, authorize api.GerberaAuthorizer) (http.Handler, error) {
	if s == nil || s.db == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: gerbera handler requires an assembled gerbera face")
	}
	svc, err := api.NewGerberaService(api.GerberaDeps{
		AuditLifecycleRejection: managerLifecycleRejectionAuditor(s.db),
		Surface:                 s,
		Sessions:                resolver,
		Authorize:               authorize,
	})
	if err != nil {
		return nil, err
	}
	return svc.Handler(), nil
}

// 编译期钉:装配面必须满足 api.GerberaSurface(缝改形编译即红)。
var _ api.GerberaSurface = (*gerberaFace)(nil)
