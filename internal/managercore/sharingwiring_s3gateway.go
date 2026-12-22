package managercore

// sharingwiring_s3gateway.go — S3 网关 Provider 在 Manager 的生产装配
// (naslo-ipkw7.3;docs/architecture.md §3.2/§4.1/§4.3/§5.2/§5.3)。产品面
// (api.S3GatewayService)与 Provider 管线(internal/providers/s3gateway)在
// 本仓都已完整且测试齐全,缺的是生产调用方:cmd/nasd 退役(naslo-mht4)后
// s3wiring.go 随目录删除。本文件按 Manager 形态重建该面(只建装配与投影,
// 零 Provider 复制):登记身份、受控目录、Coordinator 串行、plan 基线缝、
// 写后读回、审计发射与观察面。面是 plan-only——deploy/stop 不是本面的
// 动词(网关子进程由 Provider 的 Apply 换代管理,Stop 动词不在提交面)。
//
// ── 命令类先于 executil.Seal 的前置条件(必读)─────────────────────
//
// versitygw 的三条命令类(version/gateway start/admin list-users)由
// s3gateway.RegisterClasses 注册,而 executil.Register 在 Seal 之后 panic。
// Manager 的 Seal 在 Build 的 registerAndSealCommandClasses()(wiring.go:
// 140)内,早于本文件的装配函数被调用——所以注册**不能**放在
// assembleS3GatewayFace 里。本文件用包级 init() 调用
// registerS3GatewayCommandClasses():Go 的包初始化先于 main/Build/测试体,
// 因此注册恒发生在 Seal 之前(与 providers/nfs、providers/smb 的 import
// 期 init 自注册同一姿势)。注册顺序违反时的后果是启动即 panic(编译期
// 注册表纪律),不是运行期漂移。
//
// versitygw 缺席 = 类不注册 = 生命周期动词在 spawn 之前 typed
// EXEC_CLASS_UNREGISTERED(lifecycle 面诚实禁用);观察面照常服务(观察
// 不跑命令类注册闸,落盘 plan 的文件面/三链证据仍可读)。
//
// ── 与 nasd 形态的结构性差异(逐条)────────────────────────────────
//
//  1. 受控目录:<DataDir>/s3gateway。plan.json 是落盘 plan(确认基线锚与
//     身份锚),gwroot/ 是网关根(bucket = 其一级子目录,实机定律),iam/
//     是 IAM 持久状态目录(网关自己写 users.json——NAS 不往里塞标记)。
//     装配自建目录,实例永不触碰宿主任意路径。
//  2. 监听事实(Address/Port/AdminEndpoint)是提交面声明:Manager 本轮
//     不做部署配置域,提交体原样进渲染门(非回环端点必须显式 Trusted,
//     渲染器可信界面门;admin 地址/端口同样由提交体声明)。
//  3. 审计:s3gateway 的 plan_apply 审计行(sharing.s3gateway.plan_apply)
//     由本面落账(atns 的四个状态各自独立:config/generation/serving/
//     load_known),词汇单点在 domain/audit。
//
// 并发与序列化(§4.3):同一实例的渲染+Apply+观察走 instance.Coordinator
// 的实例互斥(纪元底线挂 managerEpochLedger)。失败语义(诚实三态):授权/
// 身份/基线拒绝发生在任何宿主触碰之前(零触碰);Apply 的三态回执由调用
// 方按观察处置;本层永不回滚已落盘的事实。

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

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/s3gateway"
	"naslo/internal/sqlite"
)

// s3GatewayStateDirName 是 S3 网关实例受控根在 Manager 数据目录下的子目录
// 名(gateway 根、IAM 目录与落盘 plan 都在它之下)。
const s3GatewayStateDirName = "s3gateway"

// registerS3GatewayCommandClasses 在包初始化期注册 versitygw 命令类(缺工具
// 的类不注册)。Lookup 查重让重复调用成为无操作(RegisterClasses 自身不做
// 去重,重复注册同名类会 panic——本函数是进程内唯一的注册入口)。
func registerS3GatewayCommandClasses() {
	if _, ok := executil.Lookup(s3gateway.ClassVersion); ok {
		return
	}
	s3gateway.RegisterClasses(s3gateway.DefaultTools())
}

// init 钉住「注册先于 executil.Seal」的时序事实(见文件头):包初始化早于
// Manager Build 的 registerAndSealCommandClasses,晚于任何运行期装配。
func init() {
	registerS3GatewayCommandClasses()
}

// s3GatewayFace 是装配完成的 S3 网关生产面:控制面、登记身份、协调面与
// 受控目录的一份组合。组合根内可见(竖切测试经它驱动全链);它实现
// api.S3GatewaySurface(两个投影方法在本文件中部)。
//
// 为什么没有 core 字段:本轮提交面(api.S3GatewayPlanRequest)以 bucket 名
// 寻址,不携带 Shared Folder 身份,因而没有「folderUid → 宿主路径」的折算
// 消费点。装配前置条件仍要求 Core 通道在场(Manager 的唯一 folder 事实来
// 源,foldSources 同缝),但把一份没有消费者的通道留在面里会暗示不存在的
// 接线;§5.3 的「S3 binding 引用 Shared Folder」折算等提交面表达该引用时
// 在此接上(原则 10:抽象随真实需求落地)。
type s3GatewayFace struct {
	db  *sqlite.DB
	uid string
	ctl *s3gateway.Control
	// dir 是受控根;root 是网关根(gwroot;bucket = 一级子目录);iam 是
	// IAM 持久状态目录;planPath 是落盘 plan 工件(确认基线锚)。
	dir      string
	root     string
	iam      string
	planPath string
	coord    *instance.Coordinator
}

// assembleS3GatewayFace 实例化生产 S3 网关面:受控目录、控制面(授权收敛
// 腿接线)、登记与(plan 在场时的)开机身份连续性核验、协调面。任何一步
// 失败都上抛——装配失败不留半个事实。
func assembleS3GatewayFace(ctx context.Context, db *sqlite.DB, core *CoreClient, dataDir string) (*s3GatewayFace, error) {
	if db == nil || core == nil {
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: s3gateway assembly requires the control database and the core folder-fact channel")
	}
	dir := filepath.Join(dataDir, s3GatewayStateDirName)
	root := filepath.Join(dir, "gwroot")
	iam := filepath.Join(dir, "iam")
	planPath := filepath.Join(dir, "plan.json")
	for _, d := range []string{dir, root, iam} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: s3gateway assembly: create controlled instance directory %s: %v", d, err))
		}
	}
	ctl := s3gateway.NewControl(planPath)
	// 授权收敛腿(生产 = ApplyAuthorization):子进程就绪之后、最终观察之前
	// 把逐 bucket 的活体策略收敛到 plan 授权行字节;put/delete ACK 不是证据,
	// 结局由 L2 活体策略字节比对裁决。
	ctl.WireConvergence(func(ctx context.Context, in s3gateway.RenderInput, client *s3gateway.Client) error {
		return s3gateway.ApplyAuthorization(ctx, client, in)
	})

	// 登记面(naslo-lim.2 判据;naslo-myw74 修订):UID 从在场 plan 的 managed
	// header 读回(同一部署跨重启同一身份);首落盘(plan 不在场)时从
	// <DataDir>/instances/ 下的身份标记读回预铸身份(同一 IAM 目录的重启
	// 复用同一 UID)。指纹 = sha256(IAM 目录 ⊕ UID)——同路径重建(换了 IAM
	// 存储或换了 UID)不再与旧登记同键,被替换的旧登记经 instance.Retire 显
	// 式退场。在场但无标记 = 装配 typed 拒绝(naslo-vhgcy 同批:外来内容不
	// 能默认为 Naslo 状态)。
	uid, err := resolveInstanceUID(instanceIdentityRequest{
		DataDir:         dataDir,
		Provider:        s3gateway.ProviderKind,
		ManagedPath:     planPath,
		IdentityAnchor:  iam,
		Scene:           "nas-manager: s3gateway assembly",
		Noun:            "managed plan",
		PathField:       "planPath",
		ParseManagedUID: s3gateway.ManagedUID,
	})
	if err != nil {
		return nil, err
	}
	fp, err := s3gateway.InstanceFingerprint(iam, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        s3gateway.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  planPath,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: s3gateway assembly: instance registration: %w", err)
	}
	// 开机身份核验(尽力而为的观察,写闸才是强制点;形状照
	// sharingwiring_smb.go:149-165):plan 在场时尝试出示新鲜证据(plan
	// header UID + IAM 形状双锚);出示不了或与登记不符都如实留痕,实例级
	// 写入随后 fail-closed,装配本身不因身份事实拒绝上线。
	present, err := s3GatewayManagedPlanPresent(planPath)
	if err != nil {
		return nil, err
	}
	if present {
		ev, aerr := s3gateway.AttestInstance(iam, planPath)
		switch {
		case aerr != nil:
			log.Printf("nas-manager assembly: s3gateway instance %s identity evidence unavailable (%v); management writes stay refused until re-registration", rec.UID, aerr)
		default:
			if _, verr := instance.VerifyIdentity(ctx, db, rec.UID, ev); verr != nil {
				log.Printf("nas-manager assembly: s3gateway instance %s identity verification failed (%v); the dispute is on record and management writes stay refused", rec.UID, verr)
			}
		}
	}
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: s3gateway assembly: %w", err)
	}
	log.Printf("nas-manager assembly: s3gateway instance %s registered (%s) at %s (root %s, iam %s; versitygw classes registered: version=%v start=%v)",
		rec.UID, outcome, planPath, root, iam,
		classRegistered(s3gateway.ClassVersion), classRegistered(s3gateway.ClassGatewayStart))
	return &s3GatewayFace{
		db: db, uid: rec.UID, ctl: ctl,
		dir: dir, root: root, iam: iam, planPath: planPath, coord: coord,
	}, nil
}

// s3GatewayManagedPlanPresent 观察受管 plan 的在场性并区分错误类(NotExist 是
// 合法空态;其余 Stat 错误是「观察不了」不是「不在场」——fail-closed typed
// 上抛,绝不静默当作缺席跳过身份闸)。
func s3GatewayManagedPlanPresent(path string) (bool, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return false, nil
		}
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: s3gateway managed plan %s cannot be inspected (%v); the identity gate refuses closed instead of treating the unobservable plan as absent", path, statErr))
	}
	return true, nil
}

// resolveOwn 核对 instanceUID 是本装配登记的那份 s3gateway 实例(存在性单点
// 在登记面;未知 UID/别家 Provider 的登记一律 typed NOT_FOUND——本面只服务
// 自己的实例,反枚举)。
func (f *s3GatewayFace) resolveOwn(ctx context.Context, instanceUID string) error {
	rec, err := instance.Resolve(ctx, f.db, instanceUID)
	if err != nil {
		return err
	}
	if rec.Provider != s3gateway.ProviderKind || rec.UID != f.uid {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("no s3gateway instance %s is registered for this face", instanceUID),
			"instanceUid", instanceUID)
	}
	return nil
}

// identityGate 是实例级写入的身份闸(§3.2;plan 缺席 = 首落盘,无身份可验,
// 放行到 Apply 的基线缝——首落盘的文件必须不在场)。登记态不是 Confirmed
// (身份争执未销案)一律 typed 拒绝。
func (f *s3GatewayFace) identityGate(ctx context.Context) error {
	rec, err := instance.Resolve(ctx, f.db, f.uid)
	if err != nil {
		return err
	}
	if rec.IdentityState != instance.StateConfirmed {
		return errs.E(instance.CodeIdentityDisputed, "s3gateway: the registered instance identity is not confirmed")
	}
	present, err := s3GatewayManagedPlanPresent(f.planPath)
	if err != nil {
		return err
	}
	if !present {
		return nil
	}
	ev, err := s3gateway.AttestInstance(f.iam, f.planPath)
	if err != nil {
		return err
	}
	_, err = instance.AuthorizeWrite(ctx, f.db, f.uid, ev)
	return err
}

// renderInput 把一次 plan 提交折叠成渲染输入:提交面字段逐项搬运 + 装配
// 自有事实(InstanceUID/gateway root/IAM 目录)。bucket 名就是根下条目名
// (后端定律,无别名)——DirName 由装配按名字兑现映射。返回渲染产物的
// digest(审计与发布闸的期望代际)。
func (f *s3GatewayFace) renderInput(req api.S3GatewayPlanRequest) (s3gateway.RenderInput, string, error) {
	in := s3gateway.RenderInput{
		InstanceUID:   f.uid,
		Endpoint:      s3gateway.Endpoint{Address: req.Endpoint.Address, Port: req.Endpoint.Port, Trusted: req.Endpoint.Trusted},
		Region:        req.Region,
		RootPath:      f.root,
		IamDir:        f.iam,
		HealthPath:    req.HealthPath,
		Metadata:      s3gateway.MetadataMode(req.Metadata),
		SidecarDir:    req.SidecarDir,
		ReadOnly:      req.ReadOnly,
		BucketLinks:   req.BucketLinks,
		VersioningDir: req.VersioningDir,
		TLS:           s3gateway.TLS{CertPath: req.TLS.CertPath, KeyPath: req.TLS.KeyPath},
	}
	if req.AdminEndpoint != nil {
		in.AdminEndpoint = &s3gateway.Endpoint{
			Address: req.AdminEndpoint.Address, Port: req.AdminEndpoint.Port, Trusted: req.AdminEndpoint.Trusted,
		}
	}
	for _, b := range req.Buckets {
		grants := make([]s3gateway.Grant, 0, len(b.Grants))
		for _, g := range b.Grants {
			grants = append(grants, s3gateway.Grant{Account: g.Account, Actions: g.Actions})
		}
		in.Buckets = append(in.Buckets, s3gateway.BucketSpec{Name: b.Name, DirName: b.Name, Grants: grants})
	}
	// 渲染门先跑(纯函数,形状 bug 在触任何宿主状态之前 typed 422;装配
	// 自有事实的形状同门)。
	art, err := s3gateway.Render(in)
	if err != nil {
		return s3gateway.RenderInput{}, "", err
	}
	return in, art.Digest, nil
}

// materializeBuckets 让网关根下存在与 plan 声明同名的条目(渲染器事实:
// bucket 名 = 网关根下一级子目录,实机定律)。幂等加目录;从 plan 撤声明的
// 条目绝不删除(「删除资源 ≠ 删除数据」——目录里的真实数据不是本动词的
// 授权范围)。名字已过渲染门(strict S3 命名:无分隔符、无「..」),MkdirAll
// 拼接无逃逸面。
func (f *s3GatewayFace) materializeBuckets(in s3gateway.RenderInput) error {
	for _, b := range in.Buckets {
		if err := os.MkdirAll(filepath.Join(f.root, b.Name), 0o755); err != nil {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: s3gateway apply: materialize bucket entry %s: %v", b.Name, err))
		}
	}
	return nil
}

// ApplyPlan 是 plan 提交的生产执行体(§4.3 全程):实例互斥 → 渲染门(纯
// 函数)→ 基线缝(ExpectedPlanDigest 重验,漂移 typed RESOURCE_VERSION_
// CONFLICT 且宿主零触碰)→ 身份闸(plan 在场时出示新鲜证据)→ bucket 条目
// 兑现 → Provider Apply(落盘/读回/换代/收敛/三链观察)→ 写后读回 digest
// → 审计发射 → 三态回执 + 证据投影。actor 是会话主体 UID(审计行的
// actor;空 = 无主体的内部调用,不落账)。
func (f *s3GatewayFace) ApplyPlan(ctx context.Context, instanceUID string, req api.S3GatewayPlanRequest, actor string) (api.S3GatewayPlanReceiptView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	defer unlock()
	in, rendered, err := f.renderInput(req)
	if err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	// 基线读回(§4.3 重验版本):expected = 当前落盘 digest(缺席 = 首落盘)。
	// 漂移在身份闸与任何宿主触碰之前拒绝(Provider Apply 复核同一判据)。
	expected := ""
	current, rerr := os.ReadFile(f.planPath)
	switch {
	case rerr == nil:
		expected = s3gateway.DigestOfBody(string(current))
		if expected != req.ExpectedPlanDigest {
			return api.S3GatewayPlanReceiptView{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q changed outside this submission (expected baseline %s, observed %s); the stale submission is refused — re-observe and resubmit on the current generation",
					f.planPath, s3GatewayBaselineWord(req.ExpectedPlanDigest), expected),
				"path", f.planPath, "observedDigest", expected)
		}
	case errors.Is(rerr, fs.ErrNotExist):
		if req.ExpectedPlanDigest != "" {
			return api.S3GatewayPlanReceiptView{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway apply: the persisted plan at %q is gone since the caller's baseline %s; the stale submission is refused — re-observe and resubmit",
					f.planPath, req.ExpectedPlanDigest),
				"path", f.planPath, "observedDigest", "")
		}
	default:
		return api.S3GatewayPlanReceiptView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: s3gateway apply: the persisted plan %s is unreadable: %v", f.planPath, rerr))
	}
	if err := f.identityGate(ctx); err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	// 影响面预检(零触碰;Provider Apply 复核同一申报)。
	if err := (instance.Impact{
		InstanceUID: in.InstanceUID,
		Provider:    s3gateway.ProviderKind,
		Action:      instance.ActionConfigApply,
		Affected:    s3GatewayImpactFacts(in),
		Reason:      "one plan submission rewrites the whole serving plan and replaces the running gateway child with a new generation",
	}).Validate(); err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	// bucket 条目兑现是第一个宿主触碰,发生在基线/身份/影响面闸之后。
	if err := f.materializeBuckets(in); err != nil {
		return api.S3GatewayPlanReceiptView{}, err
	}
	receipt, err := f.ctl.Apply(ctx, in, s3gateway.GatewayCredentials{
		RootAccessKey: req.RootAccessKey,
		RootSecretKey: req.RootSecretKey,
		Probe: s3gateway.ProbeCredentials{
			AccessKey:   req.RootAccessKey,
			SecretKey:   req.RootSecretKey,
			TLSInsecure: req.ProbeTLSInsecure,
		},
	}, expected)
	if err != nil {
		// 零触碰 typed 拒绝(授权/基线/渲染/凭据形状):无落盘/换代效果,
		// typed 拒绝即记录,不落账。
		return api.S3GatewayPlanReceiptView{}, err
	}
	// 写后读回落盘 digest(调用方的下一个基线;读失败如实缺席——它不是
	// 回执的裁决,三态在 State 里)。同一次读回参与审计发射的 config_state
	// 事实。
	view := api.S3GatewayPlanReceiptView{
		State:     string(receipt.State),
		LoadKnown: receipt.LoadKnown,
		Addr:      receipt.Addr,
		Detail:    receipt.Detail,
		Evidence:  s3GatewayEvidenceView(receipt.Observation),
	}
	observedPlan := ""
	if body, rerr := os.ReadFile(f.planPath); rerr == nil {
		observedPlan = s3gateway.DigestOfBody(string(body))
		view.PlanDigest = observedPlan
	}
	f.recordS3GatewayPlanApplyAudit(ctx, actor, in, expected, rendered, receipt, observedPlan)
	if receipt.Err != nil {
		view.Detail = joinManagerDetail(view.Detail, "failure on record: "+receipt.Err.Error())
	}
	return view, nil
}

// s3GatewayImpactFacts 是影响面申报的资源清单(bucket 名 + serving 面 +
// 换代 + 公共轴;不含宿主路径)。
func s3GatewayImpactFacts(in s3gateway.RenderInput) []string {
	affected := make([]string, 0, len(in.Buckets)+3)
	for _, b := range in.Buckets {
		affected = append(affected, "bucket "+b.Name)
	}
	affected = append(affected,
		fmt.Sprintf("serving plan (endpoint %s:%d, region %s)", in.Endpoint.Address, in.Endpoint.Port, in.Region),
		"the running gateway child (stopped and relaunched by the generation swap)",
		"shared fields (TLS, metadata mode, readonly, bucketlinks)")
	return affected
}

// Observation 是观察端点的生产执行体:实例互斥内的三链证据观察。落盘
// plan 缺席(首落盘前)= 不发明观察(planPersisted:false + Detail);plan
// 在场 → 落盘字节读回重建渲染输入(PlanInputOf)→ Provider Observe 三链。
// 观察是读面:不跑身份闸、不做授权核对——身份/授权的事实问题正是观察要
// 暴露的。versitygw 的类缺席不影响本面(观察不消费启动类;无本进程代际
// = 面确证非本进程服务,如实 Unknown/Unreachable)。
func (f *s3GatewayFace) Observation(ctx context.Context, instanceUID string) (api.S3GatewayObservationView, error) {
	if err := f.resolveOwn(ctx, instanceUID); err != nil {
		return api.S3GatewayObservationView{}, err
	}
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return api.S3GatewayObservationView{}, err
	}
	defer unlock()
	raw, rerr := os.ReadFile(f.planPath)
	if rerr != nil {
		if errors.Is(rerr, fs.ErrNotExist) {
			return api.S3GatewayObservationView{
				InstanceUID:   instanceUID,
				PlanPersisted: false,
				Evidence:      nil,
				Detail:        "no serving plan is persisted for this instance (first landing); nothing has been rendered, launched or observed",
			}, nil
		}
		return api.S3GatewayObservationView{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: s3gateway observation: the persisted plan %s is unreadable: %v", f.planPath, rerr))
	}
	in, err := s3gateway.PlanInputOf(string(raw))
	if err != nil {
		return api.S3GatewayObservationView{}, err
	}
	obs, err := f.ctl.Observe(ctx, in)
	if err != nil {
		return api.S3GatewayObservationView{}, err
	}
	return api.S3GatewayObservationView{
		InstanceUID:   instanceUID,
		PlanPersisted: true,
		PlanDigest:    s3gateway.DigestOfBody(string(raw)),
		Evidence:      s3GatewayEvidenceView(obs),
	}, nil
}

// ── api.S3GatewaySurface 投影(逐字段搬运)────────────────────────────

// s3GatewayEvidenceView 把 Provider 的三链观察投影成 wire 视图(逐字段
// 搬运;零观察 = nil,不发明空轴)。
func s3GatewayEvidenceView(obs s3gateway.Observation) *api.S3GatewayEvidenceView {
	if obs.Availability == "" && obs.Reachability.Outcome == "" && obs.Face.Outcome == "" && obs.Plan.Outcome == "" {
		return nil
	}
	out := &api.S3GatewayEvidenceView{
		Availability: obs.Availability,
		Reachability: &api.S3GatewayL1View{Outcome: string(obs.Reachability.Outcome), Detail: obs.Reachability.Detail},
		Face: &api.S3GatewayL2View{
			Outcome: string(obs.Face.Outcome),
			Detail:  obs.Face.Detail,
		},
		Plan: &api.S3GatewayL3View{
			Outcome:        string(obs.Plan.Outcome),
			Diagnosis:      obs.Plan.Diagnosis,
			ExpectedDigest: obs.Plan.ExpectedDigest,
			ObservedDigest: obs.Plan.ObservedDigest,
		},
	}
	for _, p := range obs.Face.Probes {
		out.Face.Probes = append(out.Face.Probes, api.S3GatewayBucketProbeView{
			Bucket:      p.Bucket,
			Verdict:     string(p.Verdict),
			Present:     p.Present,
			PolicyMatch: p.PolicyMatch,
			Detail:      p.Detail,
		})
	}
	return out
}

// s3GatewayBaselineWord 是拒绝文案里的基线呈现(空 = 首落盘)。
func s3GatewayBaselineWord(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

// ── sharing.s3gateway.plan_apply 审计发射缝(naslo-i7ou.7,§12)──────────

// recordS3GatewayPlanApplyAudit 在独立事务内落一条
// sharing.s3gateway.plan_apply 审计行(§12;动作词汇经 audit.AppendTx 白名单
// 回底)。四个状态各自独立、各有个的来源(§12:分别记录,未知 = unknown
// 标记,绝不 false/0 占位):
//   - config_state:提交后的真实文件读回是否复现本次渲染代际;
//   - generation_state:回执的换代裁决词;
//   - serving_state:三链观察的折叠词(观察没赚到证据 = unknown);
//   - load_known:回执的 load-known 事实逐字保留。
//
// result:serving = OK;provably-dead = FAILED;unknown = UNCERTAIN(只重
// 观察,永不重发动词)。actor 空 = 无主体不发射;审计写失败 loudly 记日志。
func (f *s3GatewayFace) recordS3GatewayPlanApplyAudit(ctx context.Context, actor string,
	in s3gateway.RenderInput, priorPlanDigest, rendered string,
	receipt s3gateway.ApplyReceipt, observedPlan string) {
	if actor == "" {
		return // 无主体无账。
	}
	state := receipt.State
	if state == "" {
		state = s3gateway.StateUnknown
	}
	details := map[string]string{
		"phase":             "completed",
		"scopes":            "SharedConfig,Process",
		"affected_digest":   s3GatewayAffectedDigest(in),
		"affected_count":    fmt.Sprint(len(in.Buckets) + 3),
		"prior_plan_digest": managerPriorDigestWord(priorPlanDigest),
		"config_state":      s3GatewayConfigStateWord(observedPlan, rendered),
		"generation_state":  string(state),
		"serving_state":     s3GatewayServingStateWord(receipt.Observation),
		"load_known":        fmt.Sprint(receipt.LoadKnown),
	}
	result := audit.ResultOK
	var cause error
	switch state {
	case s3gateway.StateServing:
		// OK = 换代证据链全正。
	case s3gateway.StateProvablyDead:
		result, cause = audit.ResultFailed, receipt.Err
	default:
		result, cause = audit.ResultUncertain, receipt.Err
	}
	if observedPlan != "" {
		details["plan_digest"] = observedPlan
	}
	if result != audit.ResultOK {
		details["reason"] = planApplyAuditReason(cause, s3GatewayFallbackReason(state))
	}
	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source: audit.SourceAPI, ActorID: actor,
			Action: audit.ActionSharingS3GatewayPlanApply,
			Target: in.InstanceUID, Result: result, Details: details,
		})
	}); err != nil {
		log.Printf("nas-manager: s3gateway plan_apply audit write failed (instance=%s actor=%s action-result=%s): %v",
			in.InstanceUID, actor, result, err)
	}
}

// s3GatewayFallbackReason 是非 OK 事件在回执无 typed 成因时的稳定词(确证负
// 与不结算是两个不同的失败语义,不同词)。
func s3GatewayFallbackReason(state s3gateway.ControlState) string {
	if state == s3gateway.StateProvablyDead {
		return "CONFIRMED_NOT_SERVING"
	}
	return "UNSETTLED_OUTCOME"
}

// s3GatewayConfigStateWord 是 config 轴的审计词:提交后的真实读回复现本次
// 渲染代际 = applied;读失败或不复现 = unknown(不结算就是不结算)。
func s3GatewayConfigStateWord(observedPlan, rendered string) string {
	if observedPlan != "" && observedPlan == rendered {
		return "applied"
	}
	return "unknown"
}

// s3GatewayServingStateWord 是 serving 轴的审计词,来源是三链观察的折叠词:
// Available = serving,Unavailable = not-serving(确证负),其余 = unknown
// (观察没赚到证据——不可观察 ≠ 不在服务,§5.2 词汇纪律)。
func s3GatewayServingStateWord(obs s3gateway.Observation) string {
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		return "serving"
	case storage.AvailabilityUnavailable:
		return "not-serving"
	default:
		return "unknown"
	}
}

// s3GatewayAffectedProjection 是影响面的非秘密业务引用投影(§12:bucket 名
// 与 grant 的账户/动作引用;端点与 region 是声明本身)。不含 gateway root/
// IAM 目录等宿主路径,不含任何凭据;sha256(canonical JSON) 进
// affected_digest,投影字节永不直接入审计。
type s3GatewayAffectedProjection struct {
	Action   string                    `json:"action"`
	Provider string                    `json:"provider"`
	Instance string                    `json:"instance"`
	Endpoint string                    `json:"endpoint"`
	Region   string                    `json:"region"`
	Buckets  []s3GatewayAffectedBucket `json:"buckets"`
}

type s3GatewayAffectedBucket struct {
	Name   string                   `json:"name"`
	Grants []s3GatewayAffectedGrant `json:"grants"`
}

type s3GatewayAffectedGrant struct {
	Account string   `json:"account"`
	Actions []string `json:"actions"`
}

// s3GatewayAffectedDigest 计算 affected 投影的确定性摘要(buckets 按 name
// 序、grants 按 account 序、actions 字典序;同申报恒同摘要)。
func s3GatewayAffectedDigest(in s3gateway.RenderInput) string {
	p := s3GatewayAffectedProjection{
		Action:   string(instance.ActionConfigApply),
		Provider: s3gateway.ProviderKind,
		Instance: in.InstanceUID,
		Endpoint: fmt.Sprintf("%s:%d", in.Endpoint.Address, in.Endpoint.Port),
		Region:   in.Region,
		Buckets:  []s3GatewayAffectedBucket{},
	}
	buckets := make([]s3GatewayAffectedBucket, 0, len(in.Buckets))
	for _, b := range in.Buckets {
		ab := s3GatewayAffectedBucket{Name: b.Name, Grants: []s3GatewayAffectedGrant{}}
		for _, g := range b.Grants {
			actions := append([]string(nil), g.Actions...)
			sort.Strings(actions)
			ab.Grants = append(ab.Grants, s3GatewayAffectedGrant{Account: g.Account, Actions: actions})
		}
		sort.Slice(ab.Grants, func(i, j int) bool { return ab.Grants[i].Account < ab.Grants[j].Account })
		buckets = append(buckets, ab)
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Name < buckets[j].Name })
	p.Buckets = buckets
	encoded, err := jsonx.CanonicalJSON(p)
	if err != nil {
		return "unprojectable"
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// newS3GatewayHandler 把装配面 + 会话门 + 管理角色门组成 http.Handler(消费
// 轮的三步接线之一;主会话据此挂 apiMux 的 /api/v1/sharing/s3gateway 最长
// 前缀)。
func newS3GatewayHandler(s *s3GatewayFace, resolver api.SessionResolver, authorize api.S3GatewayAuthorizer) (http.Handler, error) {
	if s == nil || s.db == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: s3gateway handler requires an assembled s3gateway face")
	}
	svc, err := api.NewS3GatewayService(api.S3GatewayDeps{
		Surface:   s,
		Sessions:  resolver,
		Authorize: authorize,
	})
	if err != nil {
		return nil, err
	}
	return svc.Handler(), nil
}

// 编译期钉:装配面必须满足 api.S3GatewaySurface(缝改形编译即红)。
var _ api.S3GatewaySurface = (*s3GatewayFace)(nil)
