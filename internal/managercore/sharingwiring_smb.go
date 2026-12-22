package managercore

// sharingwiring_smb.go — SMB 协议面在 Manager 的竖切(naslo-7i4z;
// docs/architecture.md §1.1/§5.2/§6.1):naslo-lxg8 第 4 条裁决的缺席面
// 随本票落地。面/腿/台账复用 internal/providers/smb 的生产管线(渲染/
// 装载/观察/账号供给/撤权终止,零 Provider 复制),装配形状按
// cmd/nasd(已退役,naslo-mht4)/smbwiring.go 同构裁剪(过渡复制纪律;cmd/nasd 只读参照)。
//
// ── 与 nasd 形态的三处结构性差异(逐条裁决)──────────────────────────
//
//  1. 渲染输入的宿主路径:Manager 无 storage 台账(space_bindings 归
//     Core 库),路径解析走 Core folder 事实通道(NFS 先例:Core 资源登
//     记行的 Path ⊕ folder 相对路径)。Core 行不携带宿主路径 = 渲染输入
//     无法兑现共享边界,typed 拒绝(与 NFS 同缝)。
//  2. 渲染输入的授权行(valid users):派生语义是 identity+storage 域
//     事实的组合(principals/roles/storage_grants/group_members/
//     identity_protocol_credentials 全归 Core 库),派生单点留在 Core
//     侧 service sharing 子树(servicecredentials.go),Manager 经通道取
//     投影,零授权语义复制。通道失效 = 证据通道不可用 typed
//     SERVER_BUSY,绝不按「无人被授权」继续(纪律 5)。零授权行的
//     share 由 provider 的 PermFaceFrom 门拒绝(fail-closed 与 nasd
//     同词:渲染一个无准入门的 share 是 fail-open)。
//  3. 账号供给的代次账本(smb_account_gates)落 Manager 自持库:门与
//     宿主效应在同一进程(sqlite 写事务串行「查门→宿主写→记账」窗),
//     跨进程拆窗 = 门语义失效。供给事实(identity_protocol_credentials)
//     仍归 Core 库(§1.1;Manager 零 identity 写,identity_support_
//     absent_test.go 的零行钉保持)。两本账的合流在 Core 侧统一账户视
//     图(servicecredentials.go 的通道读合并),Manager 不持身份投影。
//
// 悬挂台账行的 fail-closed 语义与 NFS 同缝:Enabled SMB binding 引用的
// folder 不在 Core Active 集 → 整份渲染输入 typed 拒绝并点名行(Enabled
// 声明服务而实际不渲染是 fail-open,禁)。
//
// 失败语义继承 nasd(smbwiring.go 文件头):域事实已落库后的 Reconcile
// 失败以 typed 错误上抛,本层永不回滚已落库的域事实;三态回执逐字透传。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/assembly"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/native"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
)

// smbStateDirName 曾是 Manager 数据目录下的受控子目录名;naslo-b26o/x3ko
// 部署拓扑裁决后已废止:六目录+配置根迁出 Manager 写面,树根由
// helper.DefaultSMBRoot 钉死(root 属主 /var/lib/naslo-smb),Manager 对它
// 零属主、零直写,效果动词全部经 helper 受控动作交付。
//
// smbUnitName 是 smbd 的宿主服务管理域单元名(独立 systemd 管理域裁决):
// 进程生命周期归单元(systemd 拉起/重启/开机使能),Manager 只在「已证
// 明单元非活动且配置已落盘」时经既有 svc.unit.start 收敛一次;单元文件
// 由部署(install.sh)安装,名字与 scripts/systemd/naslo-smb.service 由静
// 态钉测互钉。
const (
	smbUnitName = "naslo-smb.service"
	smbRootDir  = helper.DefaultSMBRoot
)

// SMBConfig 是 SMB 实例的部署事实覆盖(AssemblyConfig.SMB;cmd/nasd
// SMBConfig 同形裁剪)。监听 pin 进渲染基线,改它 = 下一次 Apply 的配置
// 代际变更。Root 是实例树根的显式覆盖:生产部署不设置(钉死
// helper.DefaultSMBRoot,root 属主树在业务数据目录之外);只有测试/非标
// 装配显式注入。helper 的 -smb-config-root 必须与本值同值——不同值时
// helper 写回执的落点核对 typed 拒绝(部署一致性兜底)。
type SMBConfig struct {
	// Address 是监听/证明地址(IP 字面量;"" = 127.0.0.1)。
	Address string
	// Port 是 SMB 监听端口(0 = 445)。
	Port int
	// Root 覆盖实例树根(空 = helper.DefaultSMBRoot;生产不设置)。
	Root string
}

// assembleSMBFace 实例化 SMB 生产面(Manager 形态,naslo-b26o 部署拓扑
// 裁决):受管树是 root 属主(helper.DefaultSMBRoot),装配零宿主落笔——
// 树由部署/树建动作保障, smb.conf 在首次 Apply 才经 helper 落盘;任何一
// 步失败都上抛——装配失败不留半个事实。账号供给与效果动词的 privileged
// helper 通道是同一条(helper 是宿主级单例;Manager 允许构造 helper 客户
// 端——§1.1 特权动作族归 Manager)。观察通道(配置读回/testparm/ping/
// NEGOTIATE/smbclient)保持本进程:配置 0640 root:naslo 组可读,六目录
// 0700 root:root 与本进程零交集。
func assembleSMBFace(ctx context.Context, db *sqlite.DB, dataDir string, cfg *SMBConfig, caller smb.SMBPrivilegedCaller, authority PathAuthoritySource) (*smbFace, error) {
	root := smbRootDir
	if cfg != nil && cfg.Root != "" {
		root = cfg.Root
	}
	stateDir := filepath.Join(root, "state")
	spec := smb.Spec{
		Address:    "127.0.0.1",
		Port:       445,
		ConfigPath: filepath.Join(root, "smb.conf"),
		LogBase:    filepath.Join(root, "log"),
	}
	if cfg != nil {
		if cfg.Address != "" {
			spec.Address = cfg.Address
		}
		if cfg.Port != 0 {
			spec.Port = cfg.Port
		}
	}
	if err := spec.Validate(); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nas-manager: smb assembly: instance spec: %v", err))
	}
	if caller == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: smb assembly requires the privileged SMB account helper")
	}
	ctl := smb.NewControlWithEffects(smbHelperEffectRun(caller, spec), smbHelperConfigWrite(caller, spec, authority), smbHelperParseConfig(caller, spec))
	accounts := smb.NewSyncWithHelper(smb.NewAccountLedger(db), caller)
	// 登记面(naslo-lim.2 判据,naslo-myw74 修订):UID 从在场片段的 managed
	// 标记读回(同一部署跨重启同一身份,同路径重建携带不同 UID 强制重新
	// 登记);首落盘(片段不在场)时从 <DataDir>/instances/ 下的身份标记读回
	// 预铸身份——同一锚点的重启复用同一 UID,不再是每次 MintUID。指纹 =
	// sha256(绝对路径 ⊕ UID)。在场但无标记 = 装配 typed 拒绝(naslo-vhgcy:
	// 外来内容不能默认为 Naslo 状态,静默铸新 UID 只会给旧登记留 Confirmed
	// 脏行)。
	uid, err := resolveInstanceUID(instanceIdentityRequest{
		DataDir:         dataDir,
		Provider:        smb.ProviderKind,
		ManagedPath:     spec.ConfigPath,
		IdentityAnchor:  spec.ConfigPath,
		Scene:           "nas-manager: smb assembly",
		Noun:            "managed config",
		PathField:       "path",
		ParseManagedUID: smb.ManagedUID,
	})
	if err != nil {
		return nil, err
	}
	fp, err := smb.InstanceFingerprint(spec.ConfigPath, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        smb.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  spec.ConfigPath,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: smb assembly: instance registration: %w", err)
	}
	// 开机身份核验(尽力而为的观察,写闸才是强制点;naslo-k7mu:片段存在
	// 性观察不了 = typed 拒绝,不是静默跳过)。
	present, err := managedSMBFragmentPresent(spec.ConfigPath)
	if err != nil {
		return nil, err
	}
	if present {
		ev, aerr := smb.AttestInstance(spec)
		switch {
		case aerr != nil:
			log.Printf("nas-manager assembly: smb instance %s identity evidence unavailable (%v); management writes stay refused until re-registration", rec.UID, aerr)
		default:
			if _, verr := instance.VerifyIdentity(ctx, db, rec.UID, ev); verr != nil {
				log.Printf("nas-manager assembly: smb instance %s identity verification failed (%v); the dispute is on record and management writes stay refused", rec.UID, verr)
			}
		}
	}
	log.Printf("nas-manager assembly: smb instance %s registered (%s) at %s (listener %s:%d; management role checked at the manager API boundary)",
		rec.UID, outcome, spec.ConfigPath, spec.Address, spec.Port)
	// 共同配置版本纪元的持久底线(naslo-tper 同款;NFS 面的 coordinator
	// 与本面各自持一份进程内纪元,实例互斥按实例 UID 分离——nasd 两家
	// Provider 的同款装配形状)。
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: smb assembly: %w", err)
	}
	face := &smbFace{
		db: db, ctl: ctl, accounts: accounts, caller: caller,
		spec: spec, uid: rec.UID, coord: coord, stateDir: stateDir,
	}
	// 真实收敛腿绑进缝(测试可整腿替换——ctl/caller 同族注入面)。
	face.unitRunning = func(ctx context.Context) (bool, error) { return face.ensureSMBUnitRunning(ctx) }
	return face, nil
}

// managedSMBFragmentPresent 观察受管片段的在场性并区分错误类(naslo-k7mu
// 同款裁剪):NotExist 是合法空态;其余 Stat 错误是「观察不了」不是
// 「不在场」——fail-closed typed 上抛,绝不静默当作缺席跳过身份闸。
func managedSMBFragmentPresent(path string) (bool, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return false, nil
		}
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb managed fragment %s cannot be inspected (%v); the identity gate refuses closed instead of treating the unobservable fragment as absent", path, statErr))
	}
	return true, nil
}

// smbFace 是装配完成的 SMB 生产面:控制面、账号供给、登记身份与协调面
// 的一份组合(nasd smbWiring 同构裁剪;组合根内可见,竖切测试经它驱动
// 全链)。caller 是 helper 效果通道(账号供给与建树/单元收敛共此一缝)。
// 账号供给的 verifyCreds 缝恒 nil:NAS 不保留 SMB 密码(账本秘密卫生;
// 服务状态由无凭据 L1-L3 自动验证)。
type smbFace struct {
	db       *sqlite.DB
	ctl      *smb.Control
	accounts *smb.Sync
	caller   smb.SMBPrivilegedCaller
	spec     smb.Spec
	uid      string
	coord    *instance.Coordinator
	stateDir string
	// unitRunning 是宿主服务域收敛腿(naslo-b26o)。装配绑定真实实现
	// ensureSMBUnitRunning(executil is-active 观察 + helper start);字段
	// 化与 ctl/caller 同缝(naslo-66xcy:二跳基线门的钉测需要确定性注入
	// 「单元被拉起」这一世界事实,宿主单元状态在单测进程不可注入)。
	unitRunning func(ctx context.Context) (bool, error)
}

// Reconcile 是渲染路径的生产执行体(nasd 同链):实例互斥 → 身份闸 →
// 建树/观察(root 属主树,幂等)→ 渲染输入(Core folder 事实 × Core 授权
// 行投影 × Manager 台账)→ ExpectedDigest → 基线重验 → Apply → 写后读
// 回落盘基线 → 宿主服务域收敛 → 共同配置版本发布闸(只有三态结算为
// serving 才发布)。
func (f *smbFace) Reconcile(ctx context.Context, in smb.RenderInput) (smb.ApplyReceipt, error) {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return smb.ApplyReceipt{}, err
	}
	defer unlock()
	present, err := managedSMBFragmentPresent(f.spec.ConfigPath)
	if err != nil {
		return smb.ApplyReceipt{}, err
	}
	if present {
		ev, aerr := smb.AttestInstance(f.spec)
		if aerr != nil {
			return smb.ApplyReceipt{}, aerr
		}
		if _, aerr := instance.AuthorizeWrite(ctx, f.db, f.uid, ev); aerr != nil {
			return smb.ApplyReceipt{}, aerr
		}
	}
	// root 属主实例树:建树/核对(幂等;漂移 typed 拒绝)。在任何写腿之
	// 前——内容门的六目录 EvalSymlinks 前提与「写后必观察」的树事实都在
	// 这里建立。
	if err := f.ensureStateTree(ctx); err != nil {
		return smb.ApplyReceipt{}, err
	}
	expected, err := f.currentManagedDigest()
	if err != nil {
		return smb.ApplyReceipt{}, err
	}
	if err := f.checkManagedConfigBaseline(ctx, expected); err != nil {
		return smb.ApplyReceipt{}, err
	}
	receipt, persisted, err := f.applyAndPublish(ctx, in, expected)
	if err != nil {
		return receipt, err
	}
	// 宿主服务管理域收敛(naslo-b26o 裁决):进程生命周期归单元,本面不
	// spawn smbd。只有「配置已确证落盘为本代」且「单元被证明先前非活动、
	// start 成功改变了世界」时才做一次全新收敛(新提交、新基线重验——
	// 不是对未知结局动词的重放,SH-19 不适用:世界已可证变化)。单元已
	// 活动/状态观察不了/start 失败时,首次回执如实返回。
	if receipt.State == smb.StateServing {
		return receipt, nil
	}
	if receipt.Observation.Rendered.Outcome != smb.RenderedMatch {
		return receipt, nil
	}
	started, err := f.unitRunning(ctx)
	if err != nil {
		receipt.Detail = joinManagerDetail(receipt.Detail,
			fmt.Sprintf("host service start leg failed (%v); the instance state stands as observed", err))
		return receipt, nil
	}
	if !started {
		return receipt, nil
	}
	// 二跳基线门(naslo-66xcy):expected 是首跳已确证落库的基线 digest,
	// 绝不重新读盘——重新读盘会把「首跳基线落库→二跳写盘」窗口内的外部
	// 改写字节当 expected 喂回 Apply 的基线重验(observed==expected 同义
	// 反复恒过),漂移被静默覆盖、DB 基线被推进,typed 冲突永不浮出。
	// 用首跳落库值,窗口内漂移由 Provider 的基线重验 typed
	// RESOURCE_VERSION_CONFLICT 拒绝(零写入);persisted 为空说明首跳没
	// 有可用的已落库基线,收敛腿拒绝盲跑(fail-closed)。
	if persisted == "" {
		return receipt, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb instance %s rendered a match but recorded no durable baseline digest; the unit convergence leg is refused on an unproven baseline", f.uid))
	}
	receipt2, _, err := f.applyAndPublish(ctx, in, persisted)
	return receipt2, err
}

// applyAndPublish 驱动一次 Apply 及其写后基线/版本发布(Reconcile 的收
// 敛核;首次与单元上线后的收敛共用)。返回本次调用确证落库的基线 digest
// (naslo-66xcy:RenderedMatch 腿 persistManagedConfigBaseline 的观察值,
// 二跳以它为权威 expected,不再读盘;未落库 = 空串,调用方不得把它当
// 基线用)。
func (f *smbFace) applyAndPublish(ctx context.Context, in smb.RenderInput, expected string) (smb.ApplyReceipt, string, error) {
	receipt, err := f.ctl.Apply(ctx, f.spec, in, expected, nil)
	// 确证失败腿(写入/读回/reload 确证失败)按 Provider 契约返回
	// (receipt, typedErr) 双件套:回执 Detail 携带 §4.3 恢复裁决(restored/
	// kept-drift + 两份 digest)。保留回执再判 err(NFS 面同形,naslo-f8j4)
	// ——证据不上零,调用方看得到备份是否已恢复/文件是否保留漂移。
	if err != nil {
		log.Printf("nas-manager: smb instance %s apply failed (%v); receipt state %s / status %s; %s",
			f.uid, err, receipt.State, receipt.Status, receipt.Detail)
		return receipt, "", err
	}
	// 文件所有权基线与运行时配置版本是两种证据(nasd 同裁决):L3 写后
	// 读回复核本次文件字节后即记录文件指纹;共同配置版本仍只有
	// StateServing 才发布。
	rendered := receipt.Observation.Rendered
	persisted := ""
	if rendered.Outcome == smb.RenderedMatch {
		fp, err := f.persistManagedConfigBaseline(ctx, rendered.ExpectedDigest)
		if err != nil {
			return receipt, "", err
		}
		persisted = fp
	}
	if receipt.State != smb.StateServing {
		log.Printf("nas-manager: smb instance %s apply settled status %s / service state %s (%s); common config version publication withheld because required verification did not pass",
			f.uid, receipt.Status, receipt.State, receipt.Detail)
		obs := receipt.Observation
		log.Printf("nas-manager: smb instance %s observation axes: availability=%s network=%s config=%s rendered=%s protocol=%s reloadKnown=%v",
			f.uid, obs.Availability, obs.Network.Outcome, obs.Config.Outcome, obs.Rendered.Outcome, receipt.Protocol.Outcome, receipt.ReloadKnown)
		return receipt, persisted, nil
	}
	if rendered.Outcome != smb.RenderedMatch {
		return receipt, persisted, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb instance %s is serving but its rendered config was not confirmed as an exact match", f.uid))
	}
	if err := f.publishConfigVersion(ctx, rendered.ExpectedDigest); err != nil {
		return receipt, persisted, err
	}
	return receipt, persisted, nil
}

// ensureStateTree 经 helper 建树/核对 root 属主实例树(幂等;目录事实随
// 回执落装配日志——写后必观察,Manager 对六目录自身无观察通道)。
func (f *smbFace) ensureStateTree(ctx context.Context) error {
	raw, err := f.caller.Call(ctx, helper.ActionSMBStateInit, helper.SMBStateInitPayload{})
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb state tree could not be ensured: %v", err))
	}
	var res helper.SMBStateInitResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb state tree result is unreadable: %v", err))
	}
	if len(res.Dirs) == 0 {
		return errs.E(errs.CodeInternal,
			"nas-manager: smb state tree action returned no directory facts; the tree state is unproven")
	}
	log.Printf("nas-manager: smb state tree verified (%d directories under %s)", len(res.Dirs), smbRootDir)
	return nil
}

// ensureSMBUnitRunning 是宿主服务域的收敛腿(naslo-b26o):先以进程内只读
// is-active 观察单元状态词(nativesvc.is-active,与 native 服务观察面同一
// executil 类;systemctl is-active 无需特权),仅当单元被证明处于非活动词
// (inactive/failed,词形已知)时经 helper 的 svc.unit.start 收敛一次。返回
// started=true 当且仅当本调用确实发出了 start 且成功(世界可证变化:单元
// 从非活动被拉起);活动/迁移中/词表外/观察通道失败 = false,零动作——不
// 对已活动单元重发启动,也不在观察不了时盲动。
func (f *smbFace) ensureSMBUnitRunning(ctx context.Context) (bool, error) {
	res, rerr := executil.Run(ctx, native.ClassIsActive, native.IsActiveArgs(smbUnitName), nil)
	word := strings.TrimSpace(string(res.Stdout))
	if word == "" {
		// 通道失败(类未注册/预检拒绝/命令没跑成):观察不了,零动作。
		_ = rerr
		return false, nil
	}
	switch word {
	case "active", "reloading", "activating", "deactivating":
		return false, nil
	case "inactive", "failed":
		// 非活动词:经 helper 受控启动收敛。
	default:
		// 词表外(含 unknown):不猜,零动作。
		return false, nil
	}
	if _, err := f.caller.Call(ctx, helper.ActionSvcUnitStart, helper.UnitPayload{Unit: smbUnitName}); err != nil {
		return false, fmt.Errorf("unit start: %w", err)
	}
	log.Printf("nas-manager: smb instance %s started the host service unit %s (observed %s before the start leg)", f.uid, smbUnitName, word)
	return true, nil
}

// smbHelperEffectRun 是 Manager 形态的效果路由(naslo-b26o 裁决的 helper
// 通道):消息总线与枚举类经 helper 受控动作交付——argv 与钉定构建器
// 逐字互钉后转发(词形漂移 = 总线路径漂移,装配期拒绝);smbd 生命周期
// 类(宿主形态 daemon/shutdown)typed UNSUPPORTED 拒绝——独立 systemd
// 管理域下本进程不 spawn 也不背后刺杀 smbd。观察类(ping/testparm/
// client 族)不经本缝(observer/probe 直走 executil)。
func smbHelperEffectRun(caller smb.SMBPrivilegedCaller, spec smb.Spec) smb.ExecFunc {
	refuse := func(class string, args []string) error {
		return errs.E(errs.CodeUnsupported,
			fmt.Sprintf("smb class %q argv %q does not match the pinned builder shape for the managed config %s; the manager form delivers only helper-vetted argv",
				class, args, spec.ConfigPath))
	}
	return func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
		switch class {
		case smb.ClassReload:
			if !smbArgsEqual(args, smb.SmbcontrolReloadArgs(spec.ConfigPath)) {
				return executil.Result{}, refuse(class, args)
			}
			return smbHelperDeliver(ctx, caller, helper.ActionSMBReload, helper.SMBStateInitPayload{})
		case smb.ClassCloseShare:
			// share 是 argv[2](SmbcontrolCloseShareArgs 的唯一自由位):
			// 先按自由位重建期望 argv 再互钉,拒绝词形外的任何注入。
			if len(args) != 4 || args[3] != "--configfile="+spec.ConfigPath {
				return executil.Result{}, refuse(class, args)
			}
			share := args[2]
			if !smbArgsEqual(args, smb.SmbcontrolCloseShareArgs(spec.ConfigPath, share)) {
				return executil.Result{}, refuse(class, args)
			}
			return smbHelperDeliver(ctx, caller, helper.ActionSMBShareClose, helper.SMBShareClosePayload{Share: share})
		case smb.ClassStatus:
			if !smbArgsEqual(args, smb.SmbstatusJSONArgs(spec.ConfigPath)) {
				return executil.Result{}, refuse(class, args)
			}
			raw, err := caller.Call(ctx, helper.ActionSMBStatus, helper.SMBStateInitPayload{})
			if err != nil {
				return executil.Result{}, err
			}
			var res helper.SMBStatusResult
			if err := json.Unmarshal(raw, &res); err != nil {
				return executil.Result{}, errs.E(errs.CodeInternal,
					fmt.Sprintf("smb status helper result is unreadable: %v", err))
			}
			return executil.Result{Stdout: []byte(res.Output)}, nil
		default:
			return executil.Result{}, errs.E(errs.CodeUnsupported,
				fmt.Sprintf("smb class %q is not deliverable by the manager form: the smbd lifecycle is owned by the host service management domain (%s) and only reload/close-share/status ride the helper channel", class, smbUnitName))
		}
	}
}

// smbHelperParseConfig 是 Manager 形态的 L2 配置可解析腿(naslo-b26o):
// testparm 经 helper 以 root 交付——VM 实钉非 root testparm 对 0700
// root:root 六目录报 does not exist 退出 1,进程内腿在该拓扑下恒 Invalid。
// 退出码/双捕获原样折回 smb.ParseTestparmOutput(结论不随交付路径漂移)。
func smbHelperParseConfig(caller smb.SMBPrivilegedCaller, spec smb.Spec) smb.ParseConfigFunc {
	return func(ctx context.Context, configPath string) (smb.L2Result, error) {
		if configPath != spec.ConfigPath {
			// 部署一致性兜底:helper 的 testparm 只认它注册期钉死的受管
			// 配置路径;观察腿拿到别的路径 = 树根不一致,证据不成立。
			return smb.L2Result{Outcome: smb.ConfigUnknown,
				Detail: fmt.Sprintf("L2 leg path %q is not the pinned managed config %q", configPath, spec.ConfigPath)}, nil
		}
		raw, err := caller.Call(ctx, helper.ActionSMBTestparm, helper.SMBStateInitPayload{})
		if err != nil {
			return smb.L2Result{Outcome: smb.ConfigUnknown,
				Detail: fmt.Sprintf("probe channel failed: %v", err)}, nil
		}
		var res helper.AggResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return smb.L2Result{Outcome: smb.ConfigUnknown,
				Detail: fmt.Sprintf("helper testparm result is unreadable: %v", err)}, nil
		}
		return smb.ParseTestparmOutput(res.ExitCode, []byte(res.Stdout), []byte(res.Stderr))
	}
}

// smbHelperDeliver 交付一个效果发出型 helper 动作:helper 的 AggResult
// (观察到的退出码/双捕获)折回 executil.Result 形状,Control 的既有腿语
// 义(exit 0/非 0/UNCERTAIN)零漂移;helper 的 UNCERTAIN 码(死于信号/
// 击杀)原样上抛——unobservableLeg 已认账。
func smbHelperDeliver(ctx context.Context, caller smb.SMBPrivilegedCaller, action string, payload any) (executil.Result, error) {
	raw, err := caller.Call(ctx, action, payload)
	if err != nil {
		return executil.Result{}, err
	}
	var res helper.AggResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return executil.Result{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("smb helper action %s result is unreadable: %v", action, err))
	}
	return executil.Result{ExitCode: res.ExitCode, Stdout: []byte(res.Stdout), Stderr: []byte(res.Stderr)}, nil
}

// smbHelperConfigWrite 是 Manager 形态的配置写通道:受管配置与备份两个
// 钉死落点经 helper 受控动作(内容词表门/fd 锚定原子写)交付;词表外路
// 径 typed 拒绝(本进程对 root 属主树零直写)。回执按两段式核对:err 之
// 后路径与字节数必须读回成立,helper 声称的落盘与本次载荷不符即 typed
// 拒绝——「写了」不是成功,回执对得上才是。authority 是签名路径授权围
// 栏的取词缝(naslo-hdexl):配置写前取 Core 当前事实的 smb.share token 集
// 随 payload 透传(helper 验签验窗验范围验 nonce 验真实路径);备份不消费
// 授权材料(内容身份门只认落盘现状),取词失败 typed 逐字上抛。
func smbHelperConfigWrite(caller smb.SMBPrivilegedCaller, spec smb.Spec, authority PathAuthoritySource) smb.WriteFunc {
	return func(path string, data []byte) error {
		var action string
		switch path {
		case spec.ConfigPath:
			action = helper.ActionSMBConfigWrite
		case spec.ConfigPath + ".bak":
			action = helper.ActionSMBConfigBackup
		default:
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("smb: write path %q is neither the managed config nor its backup; the manager form has no direct write face on the root-owned tree", path))
		}
		var tokens []string
		if action == helper.ActionSMBConfigWrite {
			fetched, err := authority(context.Background(), helper.SharingScopeSMBShare)
			if err != nil {
				return err
			}
			tokens = fetched
		}
		raw, err := caller.Call(context.Background(), action, helper.SMBConfigPayload{Content: data, AuthorityTokens: tokens})
		if err != nil {
			return err
		}
		var res helper.SMBConfigWriteResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("smb: helper write result for %s is unreadable: %v", path, err))
		}
		if res.Path != path {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("smb: helper write landed at %q, want %q; the tree state is unproven and the write is refused as unverifiable", res.Path, path))
		}
		if res.Bytes != len(data) {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("smb: helper write of %s reports %d bytes, payload carried %d; the write is refused as unverifiable", path, res.Bytes, len(data)))
		}
		return nil
	}
}

// smbArgsEqual 是 argv 逐字相等(词形互钉;构建器输出是唯一期望源)。
func smbArgsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// PreflightBindingMutation 在 binding CAS 提交前拒绝已知的外部漂移;
// Reconcile 在实例锁内重验同一比较。
func (f *smbFace) PreflightBindingMutation(ctx context.Context) error {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return err
	}
	defer unlock()
	observed, err := f.currentManagedDigest()
	if err != nil {
		return err
	}
	return f.checkManagedConfigBaseline(ctx, observed)
}

func (f *smbFace) currentManagedDigest() (string, error) {
	current, err := os.ReadFile(f.spec.ConfigPath)
	switch {
	case err == nil:
		return smb.FragmentDigest(string(current)), nil
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	default:
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb reconcile: the managed fragment %s is unreadable: %v", f.spec.ConfigPath, err))
	}
}

func (f *smbFace) checkManagedConfigBaseline(ctx context.Context, observed string) error {
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigSMB, f.spec.ConfigPath)
	if err != nil {
		return err
	}
	if !ok {
		if observed == "" {
			return nil
		}
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: smb managed config %s exists without a persisted confirmed baseline; back it up and move it out of the managed path before explicitly requesting a fresh render", f.spec.ConfigPath),
			"path", f.spec.ConfigPath, "observedDigest", observed)
	}
	if baseline == observed {
		return nil
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("nas-manager: smb managed config %s changed outside Naslo (confirmed %q, observed %q); the binding change was refused before its database update; review the external edit and resolve it before resubmitting", f.spec.ConfigPath, baseline, observed),
		"path", f.spec.ConfigPath, "expectedDigest", baseline, "observedDigest", observed)
}

func (f *smbFace) persistManagedConfigBaseline(ctx context.Context, rendered string) (string, error) {
	if rendered == "" {
		return "", errs.E(errs.CodeInternal, "nas-manager: smb apply receipt has no rendered digest for its managed config baseline")
	}
	raw, err := os.ReadFile(f.spec.ConfigPath)
	if err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: smb managed config %s cannot be read back for durable baseline persistence: %v", f.spec.ConfigPath, err))
	}
	fp := smb.FragmentDigest(string(raw))
	if fp != rendered {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: smb config %s changed after its file read-back evidence (rendered %q, observed %q); durable baseline was not saved", f.spec.ConfigPath, rendered, fp),
			"path", f.spec.ConfigPath, "expectedDigest", rendered, "observedDigest", fp)
	}
	if err := f.db.SaveManagedConfigBaseline(ctx, sqlite.ManagedConfigSMB, f.spec.ConfigPath, fp); err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: verified SMB config fingerprint for %s could not be persisted: %v", f.spec.ConfigPath, err))
	}
	return fp, nil
}

func (f *smbFace) publishConfigVersion(ctx context.Context, fp string) error {
	_, had := f.coord.InstanceConfig(f.uid)
	v, changed, err := f.coord.PublishConfig(ctx, f.uid, fp)
	if err != nil {
		return fmt.Errorf("nas-manager: smb instance %s in-process common config version publication after durable baseline: %w", f.uid, err)
	}
	switch {
	case !had:
		log.Printf("nas-manager: smb instance %s published common config version epoch=%d (fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(v.Fingerprint))
	case changed:
		log.Printf("nas-manager: smb instance %s common config version advanced to epoch=%d (new generation)", f.uid, v.Epoch)
	}
	return nil
}

// ── SMB 渲染输入:Core folder 事实 × Core 授权行投影 × Manager 台账 ──

// smbBindingConfig 是 SMB binding ConfigJSON 的封闭键表(nasd 同款:guest、
// browseable)。键表外即「本装配承诺不了的配置」——严格解码 typed 拒绝,
// 绝不静默丢弃未知键渲染一个缩水的 share。
type smbBindingConfig struct {
	Guest      *bool `json:"guest"`
	Browseable *bool `json:"browseable"`
}

// smbShareSpec 把一条 SMB binding + folder 事实折算成渲染 share 规格
// (nasd smbShareSpec 同一折算链;渲染与预检的共享单点,naslo-1jq9)。
func smbManagerShareSpec(f sharing.Folder, b sharing.Binding, path string, rows []smb.PrincipalAccess) (smb.ShareSpec, error) {
	var keys smbBindingConfig
	if cfg := strings.TrimSpace(b.ConfigJSON); cfg != "" {
		if err := jsonx.DecodeStrict([]byte(cfg), &keys); err != nil {
			return smb.ShareSpec{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("smb render input: binding %s carries configuration outside the closed key table (guest, browseable): %v", b.UID, err),
				"binding", b.UID)
		}
	}
	return smb.ShareSpec{
		Name: b.ShareName,
		Path: path,
		// 隐藏两维的协议腿(naslo-e55):folder 级 ProtocolHidden 置位时本
		// share 的可解析词固定 browseable=no(网络不可见是产品事实,不由
		// 逐 binding 配置翻回);UIHidden 只约束产品列表,永不进入协议渲染。
		Visible:  !f.ProtocolHidden && keys.Browseable != nil && *keys.Browseable,
		GuestOK:  keys.Guest != nil && *keys.Guest,
		ReadOnly: f.ReadOnly,
		ACLMode:  smb.ACLMode(b.AccessSemantics),
		Access:   rows,
		// 启停事实的协议面投影:Disabled binding 的段保留、available = no
		// (定义不是删除,§5.2 停用腿)。
		Disabled: b.Status == sharing.BindingDisabled,
	}, nil
}

// renderInputSMB 把 Core folder 事实 × Core 授权行投影 × Manager 台账组装
// 成 SMB 渲染输入:Core folder(Active 集)× SMB binding(Enabled 与
// Disabled——后者渲染 available=no)× Core 资源宿主路径 ⊕ folder 相对路
// 径 × 封闭键表折算。授权行按 folder 一次通道读取(naslo-0fohz:文件夹级
// 覆盖逐主体改写空间底座,行 access 可为 RW/RO;同 folder 多 binding 复
// 用)。fail-closed 缝:悬挂台账行点名拒绝;资源无宿主路径拒绝;跨
// folder 重名共享行点名两条拒绝(naslo-jtcco——渲染器的 duplicate 门只
// 含共享名,台账行走补 binding 身份)。
func (s *sharingWiring) renderInputSMB(ctx context.Context) (smb.RenderInput, error) {
	folders, roots, err := s.coreFolderFacts(ctx)
	if err != nil {
		return smb.RenderInput{}, err
	}
	active := make(map[string]bool, len(folders))
	for _, f := range folders {
		active[f.UID] = true
	}
	var shares []smb.ShareSpec
	// shareHolders:小写共享名 → 持有行(binding UID + folder UID)。跨
	// folder 的重名行让渲染器 typed 拒绝,但渲染输入不带 binding 身份、
	// 拒绝词只含共享名——台账行走在这里点名两条行(naslo-jtcco,与悬挂
	// 行核验同缝:操作员要的是「删哪条」,不是「有个重名」)。
	shareHolders := map[string]string{}
	rowsByFolder := map[string][]smb.PrincipalAccess{}
	for _, f := range folders {
		bindings, err := sharing.ListBindings(ctx, s.db, f.UID)
		if err != nil {
			return smb.RenderInput{}, err
		}
		var smbBindings []sharing.Binding
		for _, b := range bindings {
			if b.Protocol == sharingProtocolSMB {
				smbBindings = append(smbBindings, b)
			}
		}
		if len(smbBindings) == 0 {
			continue
		}
		root := roots[f.RootUID]
		if root == "" {
			return smb.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("smb render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", f.UID, f.RootUID),
				"folderUid", f.UID, "rootUid", f.RootUID)
		}
		path := filepath.Join(root, f.Path)
		rows, ok := rowsByFolder[f.UID]
		if !ok {
			coreRows, err := s.core.ListProtocolAccessRowsForFolder(ctx, f.RootUID, f.UID, sharingProtocolSMB)
			if err != nil {
				return smb.RenderInput{}, err
			}
			rows = make([]smb.PrincipalAccess, 0, len(coreRows))
			for _, r := range coreRows {
				rows = append(rows, smb.PrincipalAccess{Username: r.Username, Access: rights.ProductAccess(r.Access)})
			}
			rowsByFolder[f.UID] = rows
		}
		for _, b := range smbBindings {
			spec, err := smbManagerShareSpec(projectCoreToDomainFolder(f), b, path, rows)
			if err != nil {
				return smb.RenderInput{}, err
			}
			key := strings.ToLower(spec.Name)
			if prev, dup := shareHolders[key]; dup {
				holder := fmt.Sprintf("%s (folder %s)", b.UID, f.UID)
				return smb.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("smb render input: two smb bindings hold the same share name %q (case-insensitive): %s and %s; the render was refused fail-closed — rename or delete one of the bindings to resolve (a disabled binding still renders its share as available=no, so disabling does not clear the collision)",
						spec.Name, prev, holder),
					"shareName", spec.Name, "heldBy", prev, "binding", b.UID, "folderUid", f.UID)
			}
			shareHolders[key] = fmt.Sprintf("%s (folder %s)", b.UID, f.UID)
			shares = append(shares, spec)
		}
	}
	// 悬挂台账行核验(全表 Enabled SMB 行 × Core Active 集;只读两列,
	// 归 Manager 自有台账表——与 NFS 同缝:Core 侧已删而 split 守卫缝隙
	// 让台账行残留时,点名行 typed 拒绝,不静默跳过)。
	var dangling []string
	err = s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT id, folder_id FROM share_bindings WHERE protocol = ? AND status = ?",
			sharingProtocolSMB, sharing.BindingEnabled)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, folderID string
			if err := rows.Scan(&id, &folderID); err != nil {
				return err
			}
			if !active[folderID] {
				dangling = append(dangling, fmt.Sprintf("%s (folder %s)", id, folderID))
			}
		}
		return rows.Err()
	})
	if err != nil {
		return smb.RenderInput{}, fmt.Errorf("nas-manager: smb render input: scan the binding ledger for dangling rows: %w", err)
	}
	if len(dangling) > 0 {
		return smb.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb render input: the manager binding ledger holds enabled smb bindings whose folders are no longer active in the core registry (%s); the render was refused fail-closed — delete the stale bindings to resolve", strings.Join(dangling, ", ")))
	}
	return smb.RenderInput{
		InstanceUID:       s.smb.uid,
		Shares:            shares,
		Endpoints:         []smb.Endpoint{{Address: s.smb.spec.Address, Port: s.smb.spec.Port}},
		RequireEncryption: true,
		StateDir:          s.smb.stateDir,
	}, nil
}

// PreflightBindingRenderSMB 是创建/启用面的零副作用可渲染性 dry-run
// (naslo-1jq9 同款):renderInputSMB(当前事实集)→ 注入 prospective
// binding 的 share 规格 → smb.Render 纯函数。SMB 的渲染输入含全部 SMB
// binding(Enabled 与 Disabled),已在册的 binding(enable/幂等 enable)
// 已在输入中——enable 只翻 available 位,不重复注入。在册与否按 binding
// 身份(Status 在册词形)判定,不按共享名相等(naslo-jtcco):渲染输入
// 含全部 folder 的全部 SMB binding,跨 folder 的 create 与既有 binding
// 同名时共享名相等成立而行不在册——按共享名判定会把重名 create 冒充幂等
// enable 放行,行落库后渲染输入恒含两个同名 share,一切 SMB 渲染 typed
// 拒绝且 disable 不解卡;create 恒按 prospective 事实注入,重名由渲染器
// 的 duplicate 门暴露(NFS 侧同形守卫:PreflightBindingRender 的
// b.Status 门)。
func (s *sharingWiring) PreflightBindingRenderSMB(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	in, err := s.renderInputSMB(ctx)
	if err != nil {
		return err
	}
	if b.Status == sharing.BindingEnabled || b.Status == sharing.BindingDisabled {
		// 行已在渲染输入中(enable/幂等 enable):当前事实集过一遍纯渲染。
		_, err := smb.Render(in)
		return err
	}
	roots, err := s.coreRootPaths(ctx)
	if err != nil {
		return err
	}
	root := roots[folder.SpaceUID]
	if root == "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", folder.UID, folder.SpaceUID),
			"folderUid", folder.UID, "rootUid", folder.SpaceUID)
	}
	rows, err := s.core.ListProtocolAccessRowsForFolder(ctx, folder.SpaceUID, folder.UID, sharingProtocolSMB)
	if err != nil {
		return err
	}
	access := make([]smb.PrincipalAccess, 0, len(rows))
	for _, r := range rows {
		access = append(access, smb.PrincipalAccess{Username: r.Username, Access: rights.ProductAccess(r.Access)})
	}
	spec, err := smbManagerShareSpec(folder, b, filepath.Join(root, folder.Path), access)
	if err != nil {
		return err
	}
	in.Shares = append(in.Shares, spec)
	_, err = smb.Render(in)
	return err
}

// ── SMB binding 渲染腿(nasd sharingbindlegs_wiring.go 同构裁剪)──────

// smbBindingLeg 是 SMB 腿:启停后重渲染 smb.conf 片段 + 装载 + 写后观察
// (smbFace.Reconcile 全链),回执按字面对齐投影。
type smbBindingLeg struct{ s *sharingWiring }

// Protocol 钉本腿的协议 token(binding.Protocol 落库大写归一的同一字面)。
func (l smbBindingLeg) Protocol() string { return sharingProtocolSMB }

func (l smbBindingLeg) PreflightBindingMutation(ctx context.Context) error {
	return l.s.smb.PreflightBindingMutation(ctx)
}

// PreflightBindingRender 投影创建/启用面的可渲染性 dry-run(零副作用):
// typed 拒绝逐字透传,装配层一字不改。
func (l smbBindingLeg) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	return l.s.PreflightBindingRenderSMB(ctx, folder, b)
}

// Reconcile 组装渲染输入并驱动生产渲染链(实例锁/身份闸/基线缝在链内)。
func (l smbBindingLeg) Reconcile(ctx context.Context) (assembly.BindingApplyReceipt, error) {
	in, err := l.s.renderInputSMB(ctx)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	r, err := l.s.smb.Reconcile(ctx, in)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	return projectSMBApplyReceipt(r), nil
}

// projectSMBApplyReceipt 是 smb.ApplyReceipt → 归一回执的纯函数投影(nasd
// 同款钉测直喂)。StateServing/StateProvablyDead/StateUnknown 字面对齐;
// 词汇外状态降格 unknown(fail-closed)并携带成因。结算语义(naslo-tll1):
// serving 上游判据是必要 L1-L3 全正;L4 访问验证作为可选诊断保存在
// detail,不降级服务结论。
func projectSMBApplyReceipt(r smb.ApplyReceipt) assembly.BindingApplyReceipt {
	out := assembly.BindingApplyReceipt{Detail: r.Detail, Err: r.Err}
	switch r.State {
	case smb.StateServing:
		out.State = assembly.ApplyServed
	case smb.StateProvablyDead:
		out.State = assembly.ApplyFailed
	case smb.StateUnknown:
		out.State = assembly.ApplyUnknown
	default:
		out.State = assembly.ApplyUnknown
		out.Detail = joinManagerDetail(out.Detail,
			fmt.Sprintf("the smb apply leg reported state %q outside the aligned vocabulary; degraded to unknown (fail-closed)", string(r.State)))
	}
	return out
}

// ── SMB 撤权终止腿(nasd smbShareDrainer 同构裁剪)────────────────────

// smbManagerShareDrainer 实现 sharing.ShareDrainer:SMB 协议腿,终止面是
// smb.Control.DrainShare(交付腿 close-share + 证明腿 smbstatus 有界重
// 观察)。作用范围是 share 树连接(Samba close-share 按设计不影响其他
// share 的连接)——不把 tdis 夸大成会话销毁。
type smbManagerShareDrainer struct {
	control *smb.Control
	spec    smb.Spec
}

// Protocol 钉本腿的协议 token。
func (d smbManagerShareDrainer) Protocol() string { return sharingProtocolSMB }

// DrainBindingShare 对一条 SMB binding 的实例 share 执行撤权终止。
func (d smbManagerShareDrainer) DrainBindingShare(ctx context.Context, b sharing.Binding) (sharing.ShareDrainReceipt, error) {
	r, err := d.control.DrainShare(ctx, d.spec, b.ShareName)
	if err != nil {
		return sharing.ShareDrainReceipt{}, err
	}
	out := sharing.ShareDrainReceipt{Share: r.Share, Detail: r.Detail}
	if out.Share == "" {
		out.Share = b.ShareName
	}
	switch r.State {
	case smb.DrainDrained:
		out.State = sharing.DrainDrained
	case smb.DrainStillConnected:
		out.State = sharing.DrainStillConnected
		if r.Err != nil {
			out.Detail = joinManagerDetail(out.Detail, r.Err.Error())
		}
	default:
		out.State = sharing.DrainUnknown
		if r.State != smb.DrainUnknown {
			out.Detail = joinManagerDetail(out.Detail,
				fmt.Sprintf("the drain leg reported state %q outside the aligned vocabulary; degraded to unknown (fail-closed)", string(r.State)))
		}
	}
	return out, nil
}

// smbDrainLeg 生产撤权终止腿的装配裁决(nasd smbDrainLeg 同款):close-
// share 命令类在场(smbcontrol 可用)才注入——腿缺席 = 本宿主上 SMB
// Provider 从未有能力发布任何实例会话,协议腿按缺席跳过(诚实缺席,不
// 是降级);类在场则协议腿从缺席跳过变为可达。
func smbDrainLegFor(f *smbFace) sharing.ShareDrainer {
	if f == nil {
		return nil
	}
	if _, ok := executil.Lookup(smb.ClassCloseShare); !ok {
		return nil
	}
	return smbManagerShareDrainer{control: f.ctl, spec: f.spec}
}

// managerLedgerSMBBindings 枚举 Manager 台账上的全部 SMB binding 行(撤
// 权终止的枚举基础;不做启停过滤——停用 binding 的段仍在片段里
// (available=no),其上的存量树连接同属终止面,nasd drainPrincipalProtocolShares
// 同语义。folder 归属不参与:close-share 只按 share 名寻址)。行缺列或
// 读失败 typed 上抛——枚举失败 = 撤权范围不可证。
func managerLedgerSMBBindings(ctx context.Context, db *sqlite.DB) ([]sharing.Binding, error) {
	var out []sharing.Binding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT id, folder_id, share_name FROM share_bindings WHERE protocol = ?", sharingProtocolSMB)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, folderID, shareName string
			if err := rows.Scan(&id, &folderID, &shareName); err != nil {
				return err
			}
			out = append(out, sharing.Binding{UID: id, FolderUID: folderID, Protocol: sharingProtocolSMB, ShareName: shareName})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: smb drain: enumerate the smb binding ledger: %w", err)
	}
	return out, nil
}

// sharingProtocolSMB 是本腿声明服务的协议 token(binding.Protocol 落库
// 大写归一的同一字面)。
const sharingProtocolSMB = "SMB"

// smbClassObservationNames 是装配日志回读的 SMB 命令类名集(注册是装配
// 事实:缺席工具的类不在日志里——在场事实如实陈述,不发明在场)。
func smbClassObservationNames() []string {
	return []string{
		smb.ClassPing, smb.ClassTestparm, smb.ClassReload, smb.ClassShutdown,
		smb.ClassDaemon, smb.ClassPasswdSet, smb.ClassPasswdList,
		smb.ClassUserAdd, smb.ClassGroupAdd, smb.ClassCloseShare,
	}
}
