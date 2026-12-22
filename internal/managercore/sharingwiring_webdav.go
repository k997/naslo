package managercore

// sharingwiring_webdav.go — WebDAV 协议面在 Manager 的竖切(naslo-ha7bc;
// docs/architecture.md §1.1/§4.3/§5.2):providers/webdav 是自研进程内协议
// 后端(golang.org/x/net/webdav,Class 1+2;零子进程、零宿主配置文件),
// 旧装配 cmd/nasd/webdavwiring.go 随 nasd 退役(naslo-mht4)删除,本文件
// 把「面」重建在 Manager 进程内:装配 + Basic 凭据核验通道 + 渲染链 +
// WEBDAV binding 腿。装配注入(sharingWiring.webdav 字段、assembleSharing
// 调用、managerSharingHandler 腿表、AssemblyConfig/flag、Build/Close 的
// serving 生命周期)由主会话在合并时做,本文件只导出可注入对象。
//
// ── 架构裁决(主会话 2026-11-12,naslo-ha7bc)────────────────────────────
//
// manager 进程内 serving,专用监听缺省 127.0.0.1(loopback-only 姿势不变),
// LAN 暴露为显式部署 flag(WebDAVConfig.TrustListener,opt-in)——与 sftp
// 监听同款缺省哲学:Core 的 Files API 已是浏览器数据面,manager 进程内
// webdav serving 不引入新的暴露类别;专用监听让暴露面显式可配。provider
// 的渲染器门(naslo-klu ①)保持原样:非回环字面端点携带 mount 必须携带
// Endpoint.Trusted,本装配只透传部署 flag,不发明暴露面。
//
// ── 与 nasd 形态的结构性差异(逐条裁决)────────────────────────────────
//
//  1. Basic 凭据核验:口令事实归 Core(§1.1)。旧装配把 auth.Store 的
//     AuthenticatePassword 直连 Control.Credentials;两进程形态下 manager
//     不装 identity 域,核验经协调通道走 Core 新端点 POST
//     /api/v1/service/identity/webdav-auth(contentcore/servicewebdavauth.go,
//     服务令牌门内)。三态:200 = 正面;401 = 身份域负面裁决(未知主体/
//     坏口令/停用主体同形,反枚举);其余(失联/超时/信封缺席)= typed
//     SERVER_BUSY(503 词族)。webdavCredentialFace 对一切错误拒闭
//     (fail-closed,绝不放行)——通道失效折算成拒证,provider 的
//     authorizedFace 对拒证应答 401 挑战(provider 缝是布尔面,503 词形
//     活在通道分类与日志里,wire 上的拒绝形状归 provider 的反枚举纪律)。
//  2. 渲染输入的宿主路径:Manager 无 storage 台账(space_bindings 归
//     Core 库),路径解析走 Core folder 事实通道(coreFolderFacts:Core
//     资源登记行的 Path ⊕ folder 相对路径;smb/sftp/nfs 同缝)。Core 行
//     不携带宿主路径 = 渲染输入无法兑现共享边界,typed 拒绝。
//  3. 渲染输入的授权行:派生单点在 Core 侧 service sharing 子树
//     (servicecredentials.go 的 protocolAccessRows;naslo-ha7bc 起
//     WEBDAV 词形与 SMB/SFTP 同门放开),Manager 经
//     ListProtocolAccessRowsForFolder(space, folder, "WEBDAV") 取逐
//     folder 投影(naslo-0fohz:文件夹级覆盖逐主体改写空间底座,行
//     access 可为 RW/RO),零授权语义复制。WEBDAV 的 PROTOCOL 臂结构上
//     恒空集(identity 记录面词表只有 SMB),发射集 = USER 臂——与凭据
//     核验面只认登录主体同一主体集。
//  4. 登记面:UID 从登记行读回(本 Provider 没有宿主片段可嵌标记——登记
//     行就是身份的持久载体);指纹 = sha256(端点标签 ⊕ UID)
//     (providers/webdav/instance.go)。端点变更 = 不同监听面 = 新登记,
//     旧行留给实例处置评估显式退场。AttestInstance 在本包如实缺席:进程
//     内形态拿不出「新鲜外部证据」;装配的在场核验是登记行的写后读回
//     (Resolve:provider/指纹逐字一致),不是外部身份证据的伪造。
//
// 其余语义继承 nasd(webdavwiring.go 文件头,逐字保留):管理对象 = 进程
// 内一代 serving plan(Control.Apply/Stop;LiveGeneration 是 L1/L3 的读回
// 缝,ManagedConfigBaseline 的角色是把读回核验过的 plan digest 持久化成
// 确认基线,managed_path = 端点标签);实例串行(§4.3)由
// instance.Coordinator 承载;Enabled WEBDAV binding → 一个 MountSpec
// (Name = ShareName,ReadOnly = folder.ReadOnly,Access = 逐主体行,
// 封闭键表为空);Disabled binding = mount 移出 plan;失败语义 = 域事实
// 已落库后的 Reconcile 失败 typed 上抛,三态回执逐字透传,本层永不回滚
// 已落库的域事实。
//
// 观察面探测凭据(Control.Probe)保持生产未接线(nasd 同款裁决:L2 对
// 携带 mount 的面如实 Unknown,不可观察 ≠ 健康;探测凭据的供给是产品决
// 定,装配不发明)——Apply 回执在未接线 Probe 时如实落 unknown,共同配
// 置版本发布闸照旧只在 serving 结算才发布(不伪造发布)。

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"naslo/internal/assembly"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/webdav"
	"naslo/internal/sqlite"
)

// webdavStateDirName 是 WebDAV 面受控根在数据目录下的子目录名(smb/sftp
// 同款布局)。进程内形态当前零文件产物(plan 常驻内存,基线落库)——目
// 录是本面受控根的落点锚,装配幂等创建,不写入任何文件。
const webdavStateDirName = "webdav"

// webdavDefaultPort 是装配缺省的 webdav 监听端口(架构裁决:缺省回环监
// 听;端口值是装配事实,经 WebDAVConfig.Port 覆写)。
const webdavDefaultPort = 8080

// sharingProtocolWebDAV 是本面声明服务的协议 token(binding.Protocol 落库
// 大写归一的同一字面)。
const sharingProtocolWebDAV = "WEBDAV"

// WebDAVConfig 是 WebDAV 实例的部署事实覆盖(SharingConfig.WebDAV / 主会
// 话的部署 flag;nil = 缺省回环监听 127.0.0.1:8080)。监听 pin 进每一代
// plan(listen 行),改它 = 下一代 Apply 的配置代际变更(同时按指纹判据
// 换登记身份:端点变更 = 不同监听面 = 新登记)。
type WebDAVConfig struct {
	// Address 是监听地址(IP 字面量;"" = 127.0.0.1)。非回环地址是显式
	// 的 LAN 暴露 opt-in(架构裁决),渲染门要求同时显式 TrustListener。
	Address string
	// Port 是监听端口(0 = 8080)。
	Port int
	// TrustListener 是非回环端点的显式可信界面声明(渲染器门要求;回环
	// 地址无需也不受它影响)。
	TrustListener bool
}

// webdavFace 是装配完成的 WebDAV 生产面:控制面(serving plan 生命周期)、
// Core 凭据核验通道、登记身份与协调面的一份组合。组合根内可见(竖切测试
// 经它驱动全链;serving 生命周期挂 Build/Close 由主会话接线:Start 经
// BootReconcile 还原 live 代际,Close 经 Shutdown 退场)。
type webdavFace struct {
	db       *sqlite.DB
	core     *CoreClient
	ctl      *webdav.Control
	coord    *instance.Coordinator
	uid      string
	endpoint webdav.Endpoint
}

// assembleWebDAVFace 实例化生产 WebDAV 面:受控目录、端点折叠、登记复认
// (UID 读回/Mint + InstanceFingerprint + Register + 登记行写后读回)与协
// 调面、Control 的凭据核验缝(经 Core 通道)。装配除受控目录外零宿主落笔
// (plan 常驻内存,监听在首次 Apply 才绑定);任何一步失败都上抛——装配
// 失败不留半个事实。core 缺席 = 没有凭据核验通道,面无法认证任何人
// (fail-closed 的诚实形状是不服务),装配期拒绝。
func assembleWebDAVFace(ctx context.Context, db *sqlite.DB, core *CoreClient, dataDir string, cfg *WebDAVConfig) (*webdavFace, error) {
	if db == nil || core == nil {
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: webdav assembly requires the control database and the core credential channel (the Basic face refuses to serve without a verifier)")
	}
	if strings.TrimSpace(dataDir) == "" {
		return nil, errs.E(errs.CodeInternal, "nas-manager: webdav assembly requires the manager data directory")
	}
	dir := filepath.Join(dataDir, webdavStateDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav assembly: create controlled instance directory %s: %v", dir, err))
	}
	endpoint := webdav.Endpoint{Address: "127.0.0.1", Port: webdavDefaultPort}
	if cfg != nil {
		if cfg.Address != "" {
			endpoint.Address = cfg.Address
		}
		if cfg.Port != 0 {
			endpoint.Port = cfg.Port
		}
		endpoint.Trusted = cfg.TrustListener
	}
	// 登记面:UID 从登记行读回(文件头:登记行就是本形态的持久身份载体;
	// 端点未变 = 同一监听面,复认同一身份)。登记行缺席时(naslo-myw74:本
	// 形态没有宿主文件,原实现每次 MintUID)从 <DataDir>/instances/ 下的
	// webdav 身份标记读回预铸身份:同一端点锚点的重启复用同一 UID,端点变更
	// 才铸新身份。
	// 读回判据经 InstanceFingerprint 顺带钉死端点形状(畸形端点装配期红,
	// 不带病上线)。
	uid, err := registeredWebDAVUID(ctx, db, endpoint)
	if err != nil {
		return nil, err
	}
	if uid == "" {
		uid, err = resolveInstanceUID(instanceIdentityRequest{
			DataDir:        dataDir,
			Provider:       webdav.ProviderKind,
			IdentityAnchor: webdavEndpointLabel(endpoint),
			Scene:          "nas-manager: webdav assembly",
		})
		if err != nil {
			return nil, err
		}
	}
	fp, err := webdav.InstanceFingerprint(endpoint.Address, endpoint.Port, uid)
	if err != nil {
		return nil, err
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{
		UID:             uid,
		Provider:        webdav.ProviderKind,
		BackendIdentity: fp,
		Creation:        instance.CreationNASCreated,
		CreationMarker:  webdavEndpointLabel(endpoint),
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: webdav assembly: instance registration: %w", err)
	}
	// 在场核验 = 登记行的写后读回(原则 1):provider 类别词与指纹逐字一致
	// 才复认。本形态没有宿主片段可出示新鲜外部证据(AttestInstance 如实缺
	// 席),登记行就是身份事实——读不回或对不上是装配不变量破坏,拒绝上线。
	got, err := instance.Resolve(ctx, db, rec.UID)
	if err != nil {
		return nil, fmt.Errorf("nas-manager: webdav assembly: instance registration read-back: %w", err)
	}
	if got.Provider != webdav.ProviderKind || got.BackendIdentity != fp {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav assembly: instance %s did not read back as the registered webdav face (provider %s, identity %s)",
				rec.UID, got.Provider, got.BackendIdentity))
	}
	coord, err := instance.NewCoordinatorWithLedger(ctx, managerEpochLedger{db: db})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: webdav assembly: %w", err)
	}
	ctl := webdav.NewControl()
	ctl.Credentials = webdavCredentialFace{core: core}
	log.Printf("nas-manager assembly: webdav instance %s registered (%s) for face %s (listener %s; basic credentials verify through the core identity channel; management role checked at the manager API boundary)",
		rec.UID, outcome, webdavEndpointLabel(endpoint), webdavEndpointLabel(endpoint))
	return &webdavFace{db: db, core: core, ctl: ctl, coord: coord, uid: rec.UID, endpoint: endpoint}, nil
}

// registeredWebDAVUID 从登记行读回 webdav 实例 UID:行内指纹与「当前端点
// ⊕ 该行 UID」重算的指纹全等 = 端点未变的同一监听面,复认该身份;无全等
// 行(首启动/端点变更)返回空串——调用方经 resolveInstanceUID 从待落盘
// 身份标记复认或铸新(naslo-myw74:本形态没有宿主受管文件,登记行缺席
// 时直接 MintUID 会让每次重启都换身份;端点变更仍需新登记,旧行留给实例
// 处置评估显式退场,装配不代答)。List 的确定性序(类别词、实例 ID)使首
// 个全等行唯一可复现。
func registeredWebDAVUID(ctx context.Context, db *sqlite.DB, endpoint webdav.Endpoint) (string, error) {
	recs, err := instance.List(ctx, db)
	if err != nil {
		return "", err
	}
	for _, rec := range recs {
		if rec.Provider != webdav.ProviderKind {
			continue
		}
		fp, err := webdav.InstanceFingerprint(endpoint.Address, endpoint.Port, rec.UID)
		if err != nil {
			return "", err
		}
		if rec.BackendIdentity == fp {
			return rec.UID, nil
		}
	}
	return "", nil
}

// webdavEndpointLabel 是监听面的稳定标签("address:port"):登记
// CreationMarker 与 ManagedConfigBaseline 的 managed_path 共用同一标签
// (本 Provider 的管理对象是端点上的 serving face,不是宿主文件)。
func webdavEndpointLabel(e webdav.Endpoint) string {
	return net.JoinHostPort(e.Address, strconv.Itoa(e.Port))
}

// webdavCredentialFace 把 Core 凭据核验通道折算成 webdav.CredentialFace
// (plan 字节零口令物;auth.go 的装配缝的通道形态)。裁决三态:通道正面
// 放行;身份域负面(401)拒证;通道失效(typed SERVER_BUSY 等)同样拒证
// ——fail-closed,绝不放行(纪律 5)。对 provider 的 authorizedFace 而言
// 两种拒绝同形(布尔缝),区别活在日志与通道分类里。ctx 走脱离请求生命
// 周期的 Background + 通道预算:核验必须跑完等成本工作,不随请求取消半
// 途而废。主体/口令零落日志(反枚举与凭据卫生;通道层已不携带)。
type webdavCredentialFace struct{ core *CoreClient }

func (f webdavCredentialFace) VerifyBasic(principal, password string) bool {
	if f.core == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreClientTimeout)
	defer cancel()
	ok, err := f.core.VerifyWebDAVBasic(ctx, principal, password)
	if err != nil {
		log.Printf("nas-manager: webdav basic credential channel refused a verification (fail-closed): %v", err)
		return false
	}
	return ok
}

// ── 渲染链 ──────────────────────────────────────────────────────────

// Reconcile 是渲染路径的生产执行体(§4.3 全程;nasd webdavwiring.go 同链
// 裁剪):实例互斥 → 控制库事实 → webdav.RenderInput → 基线核对(live
// 代际与持久确认基线同代)→ Apply(渲染+编译→旧代退场→bind→serve→三链
// 观察都在 Provider 缝内)→ 读回核验(L1+L3 全正)后持久化 plan digest
// 基线 → serving 门控的共同配置版本发布。输入形状/基线拒绝以 typed 错误
// 上抛(零触碰);Apply 三态回执逐字透传——本层永不回滚已落库的域事实。
func (f *webdavFace) Reconcile(ctx context.Context) (webdav.ApplyReceipt, error) {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return webdav.ApplyReceipt{}, err
	}
	defer unlock()
	in, err := f.renderInput(ctx)
	if err != nil {
		return webdav.ApplyReceipt{}, err
	}
	if err := f.checkPlanBaseline(ctx); err != nil {
		return webdav.ApplyReceipt{}, err
	}
	receipt, err := f.ctl.Apply(ctx, in)
	if err != nil {
		return webdav.ApplyReceipt{}, err
	}
	// 指纹更新时机 = 读回核验后(smbwiring 同款纪律的进程内形态):L1
	// (live 代际自证装载这一代)且 L3(装载 plan 重发射全等)全正才落
	// 基线。落盘指纹不冒充协议面生效证据——发布闸只认 serving。
	if receipt.Observation.Loaded.Outcome == webdav.GenerationLoaded &&
		receipt.Observation.Plan.Outcome == webdav.PlanMatch {
		if _, perr := f.persistPlanBaseline(ctx, receipt.Observation.Plan.ExpectedDigest); perr != nil {
			return receipt, perr
		}
	}
	// 发布闸(§4.3;naslo-tll1 裁决同款):只有三态结算为 serving(代际
	// 自证 + 协议面逐 mount 应答 + 重发射全等)才发布新的共同配置版本;
	// 必要验证不完整时不发布,InstanceConfig 维持原状,装配日志如实留痕
	// (不伪造发布)。
	if receipt.State != webdav.StateServing {
		log.Printf("nas-manager: webdav instance %s apply settled service state %s (%s); common config version publication withheld because the serving verdict did not pass",
			f.uid, receipt.State, receipt.Detail)
		return receipt, nil
	}
	if receipt.Observation.Plan.Outcome != webdav.PlanMatch {
		return receipt, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: webdav instance %s is serving but its loaded plan was not confirmed as an exact match", f.uid))
	}
	if err := f.publishConfigVersion(ctx, receipt.Observation.Plan.ExpectedDigest); err != nil {
		return receipt, err
	}
	return receipt, nil
}

// BootReconcile 是进程内形态的开机恢复腿:服务进程就是 nas-manager 自己,
// 没有宿主监督者替它拉起(smb 的 smbd/sftp 的 sftpgo 由部署配方重启,本
// Provider 的监听面随 manager 进程退出消失)——Start 时重放一次渲染+装载,
// 把控制库事实还原成 live 代际。结局如实留痕(unknown 不冒充 serving;
// typed 拒绝照实陈述成因);面失败不拔整台 NAS——启动拒绝只留给理解不
// 了现状的装配事实,协议面的三态是运行事实。
func (f *webdavFace) BootReconcile(ctx context.Context) {
	receipt, err := f.Reconcile(ctx)
	switch {
	case err != nil:
		log.Printf("nas-manager serve: webdav instance %s boot restore refused (%v); the face stays down until the facts change",
			f.uid, err)
	case receipt.State != webdav.StateServing:
		log.Printf("nas-manager serve: webdav instance %s boot restore settled %s (%s); re-observe, never blind re-apply",
			f.uid, receipt.State, receipt.Detail)
	default:
		log.Printf("nas-manager serve: webdav instance %s boot restore serving at %s", f.uid, receipt.Addr)
	}
}

// Shutdown 请求监听面退场(Close 收尾腿):Stop 的完成证明 = 端口重观察
// (HOST-010),三态结局如实留痕;进程退出本身也会关掉监听,本腿让 Close
// 之后的端口状态可证(测试与同进程重装配的卫生),不因面失败阻断收尾。
func (f *webdavFace) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		log.Printf("nas-manager close: webdav instance %s shutdown could not take the instance lock: %v", f.uid, err)
		return
	}
	defer unlock()
	r, err := f.ctl.Stop(ctx)
	switch {
	case err != nil:
		log.Printf("nas-manager close: webdav instance %s shutdown refused: %v", f.uid, err)
	default:
		log.Printf("nas-manager close: webdav instance %s shutdown settled %s (%s)", f.uid, r.State, r.Detail)
	}
}

// PreflightBindingMutation refuses an unexplained generation before the
// binding CAS is committed (smb/nfs 同款前置位:基线缝在改行之前重验,这
// 里核对 live 代际与持久确认基线同代)。Reconcile repeats this check while
// holding the instance lock.
func (f *webdavFace) PreflightBindingMutation(ctx context.Context) error {
	unlock, err := f.coord.Lock(f.uid)
	if err != nil {
		return err
	}
	defer unlock()
	return f.checkPlanBaseline(ctx)
}

// checkPlanBaseline 核对 live 代际与持久确认基线:基线在场且 live 代际装
// 载的不是基线这一代 = 出现了从未确认过的代际——typed 拒绝,先重观察/
// 重放 Reconcile 收敛,不带疑问改 binding 事实。基线缺席(首代)或
// live 缺席(进程重启后首次 Reconcile 前)都是合法空态:前者没有可核对
// 的历史,后者的 Apply 就是要装载的新代。
func (f *webdavFace) checkPlanBaseline(ctx context.Context) error {
	baseline, ok, err := f.db.ManagedConfigBaseline(ctx, sqlite.ManagedConfigWebDAV, webdavEndpointLabel(f.endpoint))
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	live := f.ctl.LiveGeneration()
	if live == nil {
		return nil
	}
	if live.LoadedDigest() == baseline {
		return nil
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("nas-manager: webdav face %s carries a live generation (%s) that was never read-back confirmed (confirmed %q); re-observe and reconcile before mutating binding facts",
			webdavEndpointLabel(f.endpoint), live.LoadedDigest(), baseline),
		"endpoint", webdavEndpointLabel(f.endpoint), "expectedDigest", baseline, "observedDigest", live.LoadedDigest())
}

// persistPlanBaseline 把读回核验过的 plan digest 持久化成确认基线
// (ManagedConfigBaseline 的进程内形态:管理对象是端点上的 serving face,
// 不是宿主文件)。落库前再读一次 live 代际核验同代(写后必观察的观察
// 半边;smb 再读文件字节的对应物)。
func (f *webdavFace) persistPlanBaseline(ctx context.Context, digest string) (string, error) {
	if digest == "" {
		return "", errs.E(errs.CodeInternal, "nas-manager: webdav apply receipt carries no plan digest for its baseline")
	}
	live := f.ctl.LiveGeneration()
	if live == nil || !live.Alive() || live.LoadedDigest() != digest {
		return "", errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("nas-manager: webdav face %s no longer attests the confirmed digest (confirmed %q); durable baseline was not saved",
				webdavEndpointLabel(f.endpoint), digest),
			"endpoint", webdavEndpointLabel(f.endpoint), "expectedDigest", digest)
	}
	if err := f.db.SaveManagedConfigBaseline(ctx, sqlite.ManagedConfigWebDAV, webdavEndpointLabel(f.endpoint), digest); err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: verified webdav plan fingerprint for %s could not be persisted: %v", webdavEndpointLabel(f.endpoint), err))
	}
	return digest, nil
}

// publishConfigVersion 发布共同运行时配置版本,仅在服务验证结算为
// serving 后调用。指纹仅消费同代际的读回核验事实;plan digest 本身不证
// 明协议面正在应答。
func (f *webdavFace) publishConfigVersion(ctx context.Context, fp string) error {
	_, had := f.coord.InstanceConfig(f.uid)
	v, changed, err := f.coord.PublishConfig(ctx, f.uid, fp)
	if err != nil {
		return fmt.Errorf("nas-manager: webdav instance %s in-process common config version publication after durable baseline: %w", f.uid, err)
	}
	switch {
	case !had:
		log.Printf("nas-manager: webdav instance %s published common config version epoch=%d (fingerprint %s)", f.uid, v.Epoch, clipManagerFingerprint(v.Fingerprint))
	case changed:
		log.Printf("nas-manager: webdav instance %s common config version advanced to epoch=%d (new generation)", f.uid, v.Epoch)
	default:
		// 同指纹折叠(§4.3):重复应用不推进纪元,各 binding 视角继续读
		// 回同一版本。零新事实。
	}
	return nil
}

// ── 渲染输入(Core folder 事实 × Manager 台账 × Core 授权行投影)──────

// webdavMountSpec 把一条 WEBDAV binding 折算成渲染 mount 规格(renderInput
// 与创建/启用预检的共享单点,naslo-fns7:预检消费与全量渲染逐字同一条折
// 算链)。封闭键表为空:本装配没有 webdav 逐 binding 配置键可承诺,非空
// 配置 typed 拒绝(smb/nfs 键表纪律的空表形态)。mountPath 由调用方按
// Core folder 事实解析(空间访问根 ⊕ folder 相对路径)。
func webdavMountSpec(b sharing.Binding, mountPath string, readOnly bool, rows []webdav.PrincipalAccess) (webdav.MountSpec, error) {
	if cfg := strings.TrimSpace(b.ConfigJSON); cfg != "" {
		return webdav.MountSpec{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav render input: binding %s carries configuration outside the (empty) closed key table: this assembly wires no per-binding webdav keys", b.UID),
			"binding", b.UID)
	}
	return webdav.MountSpec{
		Name:     b.ShareName,
		Path:     mountPath,
		ReadOnly: readOnly,
		Access:   rows,
	}, nil
}

// joinHostPath 把空间访问根与 folder 相对路径拼成宿主绝对路径(smb/nfs
// 的 filepath.Join 同款;独立小函数仅为锚定「装配层完成内部视图根到宿主
// 路径的解析」这一契约点)。
func joinHostPath(root, rel string) string {
	return filepath.Join(root, rel)
}

// renderInput 把 Core folder 事实与 Manager 台账组装成渲染输入:Core
// Active folder × Enabled WEBDAV binding × Core 目录资源宿主路径 × 逐文
// 件夹缓存的授权行投影(naslo-0fohz:文件夹级覆盖逐主体改写空间底座)。
// 三条 fail-closed 缝:
//   - 悬挂台账行:Manager 台账的 Enabled WEBDAV binding 引用的 folder 不
//     在 Core Active 集(Core 侧已删除而 split 守卫缝隙让台账行残留)→
//     typed 拒绝并点名行,不静默跳过(Enabled 声明服务而实际不渲染是
//     fail-open,禁;解决路径 = 删除该悬挂 binding,行移除不受阻)。
//   - 资源无宿主路径:folder 所属目录资源在 Core 登记行不携带宿主路径
//     → 渲染输入无法兑现共享边界,typed 拒绝。
//   - 授权行投影失效(通道不可达/对端拒绝)typed 上抛——通道失效不是
//     「无人被授权」(纪律 5)。
func (f *webdavFace) renderInput(ctx context.Context) (webdav.RenderInput, error) {
	folders, roots, err := f.coreFolderFacts(ctx)
	if err != nil {
		return webdav.RenderInput{}, err
	}
	active := make(map[string]bool, len(folders))
	for _, cf := range folders {
		active[cf.UID] = true
	}
	var mounts []webdav.MountSpec
	rowsByFolder := map[string][]webdav.PrincipalAccess{}
	for _, cf := range folders {
		bindings, err := sharing.ListBindings(ctx, f.db, cf.UID)
		if err != nil {
			return webdav.RenderInput{}, err
		}
		var webdavBindings []sharing.Binding
		for _, b := range bindings {
			if b.Protocol == sharingProtocolWebDAV && b.Status == sharing.BindingEnabled {
				webdavBindings = append(webdavBindings, b)
			}
		}
		if len(webdavBindings) == 0 {
			continue
		}
		root := strings.TrimSpace(roots[cf.RootUID])
		if root == "" {
			return webdav.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("webdav render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", cf.UID, cf.RootUID),
				"folderUid", cf.UID, "rootUid", cf.RootUID)
		}
		rows, ok := rowsByFolder[cf.UID]
		if !ok {
			rows, err = f.accessRows(ctx, cf.RootUID, cf.UID)
			if err != nil {
				return webdav.RenderInput{}, err
			}
			rowsByFolder[cf.UID] = rows
		}
		mountPath := joinHostPath(root, cf.Path)
		for _, b := range webdavBindings {
			mount, err := webdavMountSpec(b, mountPath, cf.ReadOnly, rows)
			if err != nil {
				return webdav.RenderInput{}, err
			}
			mounts = append(mounts, mount)
		}
	}
	// 悬挂台账行核验(全表 Enabled WEBDAV 行 × Core Active 集;只读两列,
	// 归 Manager 自有台账表——与 NFS/SFTP 同缝)。
	var dangling []string
	err = f.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT id, folder_id FROM share_bindings WHERE protocol = ? AND status = ?",
			sharingProtocolWebDAV, sharing.BindingEnabled)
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
		return webdav.RenderInput{}, fmt.Errorf("nas-manager: webdav render input: scan the binding ledger for dangling rows: %w", err)
	}
	if len(dangling) > 0 {
		return webdav.RenderInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav render input: the manager binding ledger holds enabled webdav bindings whose folders are no longer active in the core registry (%s); the render was refused fail-closed — delete the stale bindings to resolve", strings.Join(dangling, ", ")))
	}
	return webdav.RenderInput{Mounts: mounts, Endpoint: f.endpoint}, nil
}

// accessRows 把 folder 归属的授权行投影折算成 webdav 面授权行(派生单点
// 在 Core 侧 service sharing 子树,Manager 零授权语义复制;naslo-ha7bc
// 起 WEBDAV 词形与 SMB/SFTP 同门)。WEBDAV 的 PROTOCOL 臂结构上恒空集
// (identity 记录面词表只有 SMB),发射集 = USER 臂:admin 无条件 RW,其余
// ACTIVE USER 按维度判定——空间级 EffectiveStorageRW,文件夹级
// EffectiveFolderAccess(naslo-0fohz:覆盖逐主体改写空间底座)。派生行
// 词汇:空间级恒 RW;文件夹级 RW/RO 随覆盖。RO 行映射到 webdav 面既有的
// 逐主体只读执行点——authorizedFace(server.go)对 DisplayReadOnly 主体
// 在触达文件系统之前 403 全部写族方法(PUT/MKCOL/DELETE/MOVE/COPY/
// PROPPATCH/LOCK/UNLOCK/POST),OPTIONS 只宣告 Class 1;这是逐主体轴,
// 与 mount 级只读臂(MountSpec.ReadOnly → readOnlyFace)独立并行,合取
// 语义在 authz.go 头注钉死。映射走显式折算,词汇外值 typed 拒绝
// (fail-closed,不猜)。
func (f *webdavFace) accessRows(ctx context.Context, spaceUID, folderUID string) ([]webdav.PrincipalAccess, error) {
	coreRows, err := f.core.ListProtocolAccessRowsForFolder(ctx, spaceUID, folderUID, sharingProtocolWebDAV)
	if err != nil {
		return nil, err
	}
	out := make([]webdav.PrincipalAccess, 0, len(coreRows))
	for _, r := range coreRows {
		switch rights.ProductAccess(r.Access) {
		case rights.AccessReadWrite:
			out = append(out, webdav.PrincipalAccess{Principal: r.Username, Access: rights.DisplayReadWrite})
		case rights.AccessReadOnly:
			out = append(out, webdav.PrincipalAccess{Principal: r.Username, Access: rights.DisplayReadOnly})
		default:
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("webdav render input: derived access level %q for %s is outside the RW/RO derivation vocabulary", r.Access, r.Username),
				"account", r.Username, "access", r.Access)
		}
	}
	return out, nil
}

// coreFolderFacts 读取 Core folder 事实全集与「目录资源 → 宿主访问根」
// 映射(1 + N 次通道调用;sharingwiring.go 既有腿共用同一读路,零第二套
// 通道)。任一腿失败 typed 上抛——通道失效不是「没有 folder」。
func (f *webdavFace) coreFolderFacts(ctx context.Context) ([]CoreFolder, map[string]string, error) {
	roots, err := f.core.ListRoots(ctx)
	if err != nil {
		return nil, nil, err
	}
	paths := make(map[string]string, len(roots))
	var folders []CoreFolder
	for _, r := range roots {
		paths[r.UID] = strings.TrimSpace(r.Path)
		fs, err := f.core.ListRootFolders(ctx, r.UID)
		if err != nil {
			return nil, nil, err
		}
		folders = append(folders, fs...)
	}
	return folders, paths, nil
}

// coreRootPaths 读 Core 目录资源 → 宿主访问根映射(单 folder 预检的路径
// 解析;通道失败 typed 上抛)。
func (f *webdavFace) coreRootPaths(ctx context.Context) (map[string]string, error) {
	_, roots, err := f.coreFolderFacts(ctx)
	return roots, err
}

// PreflightBindingRender 是创建/启用面的零副作用可渲染性 dry-run(nasd
// naslo-fns7 同款,assembly.BindingRenderPreflighter):renderInput(当前
// 控制库事实)→ 注入 prospective binding 的 mount 规格 → webdav.Render
// 纯函数。必然被渲染器拒绝的输入(空键表外的 ConfigJSON/渲染器必然拒绝
// 的 mount 名/空间无绑定路径/零授权行/重名)在落库前 typed 拒绝;协议面
// 已被其他 Enabled binding 拖死时同样拒绝(fail-closed 带现损成因)。零
// 宿主触碰:全链是控制库读 + 纯渲染(不 bind 监听)。WEBDAV 渲染输入只
// 含 Enabled binding(nfs 同款成员资格):已 Enabled 的行(幂等 enable)
// 已在输入中,不重复注入(重名会被纯渲染误拒);create(Status 空)与
// Disabled→enable 的行缺席,按 prospective Enabled 事实注入。mount 身份
// = URL 段(Name 精确相等,Render 重名判据同词)。
func (f *webdavFace) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	in, err := f.renderInput(ctx)
	if err != nil {
		return err
	}
	roots, err := f.coreRootPaths(ctx)
	if err != nil {
		return err
	}
	root := strings.TrimSpace(roots[folder.SpaceUID])
	if root == "" {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav render input: shared folder %s resolves to directory resource %s which records no host access path; the host path cannot be resolved and nothing is exported", folder.UID, folder.SpaceUID),
			"folderUid", folder.UID, "rootUid", folder.SpaceUID)
	}
	mountPath := joinHostPath(root, folder.Path)
	if b.Status == sharing.BindingEnabled {
		for _, m := range in.Mounts {
			if m.Name == b.ShareName {
				// 行已在渲染输入中(幂等 enable):当前事实集过一遍纯
				// 渲染即可。
				_, err := webdav.Render(in)
				return err
			}
		}
	}
	rows, err := f.accessRows(ctx, folder.SpaceUID, folder.UID)
	if err != nil {
		return err
	}
	mount, err := webdavMountSpec(b, mountPath, folder.ReadOnly, rows)
	if err != nil {
		return err
	}
	in.Mounts = append(in.Mounts, mount)
	_, err = webdav.Render(in)
	return err
}

// ── WEBDAV binding 渲染腿(nasd sharingbindlegs_wiring.go 同构裁剪)───

// webdavBindingLeg 是 WEBDAV 腿:启停后重渲染进程内 serving plan 的整代
// (webdavFace.Reconcile 全链),回执按字面对齐投影。腿直接持有面(naslo-
// ha7bc:sharingWiring.webdav 字段随主会话的装配注入落地,腿表成员 =
// webdavBindingLeg{f: sharingFace.webdav}——与 ftpsftpBindingLeg 持
// sharingWiring 的形状等义,不预引用尚不存在的字段)。
type webdavBindingLeg struct{ f *webdavFace }

// Protocol 钉本腿的协议 token(binding.Protocol 落库大写归一的同一字面)。
func (l webdavBindingLeg) Protocol() string { return sharingProtocolWebDAV }

func (l webdavBindingLeg) PreflightBindingMutation(ctx context.Context) error {
	return l.f.PreflightBindingMutation(ctx)
}

// PreflightBindingRender 投影创建/启用面的可渲染性 dry-run(零副作用):
// typed 拒绝逐字透传,装配层一字不改。
func (l webdavBindingLeg) PreflightBindingRender(ctx context.Context, folder sharing.Folder, b sharing.Binding) error {
	return l.f.PreflightBindingRender(ctx, folder, b)
}

// Reconcile 组装渲染输入并驱动生产渲染链(实例锁/基线缝在链内)。
func (l webdavBindingLeg) Reconcile(ctx context.Context) (assembly.BindingApplyReceipt, error) {
	r, err := l.f.Reconcile(ctx)
	if err != nil {
		return assembly.BindingApplyReceipt{}, err
	}
	return projectWebDAVApplyReceipt(r), nil
}

// projectWebDAVApplyReceipt 是 webdav.ApplyReceipt → 归一回执的纯函数投影
// (钉测直喂)。StateServing/StateProvablyDead/StateUnknown 字面对齐;
// 词汇外状态降格 unknown(fail-closed)并携带成因。进程内形态无滞后轴
// (装载即服务,Apply 的 bind 是同步事实),Lagged 恒 false。
func projectWebDAVApplyReceipt(r webdav.ApplyReceipt) assembly.BindingApplyReceipt {
	out := assembly.BindingApplyReceipt{Detail: r.Detail, Err: r.Err}
	switch r.State {
	case webdav.StateServing:
		out.State = assembly.ApplyServed
	case webdav.StateProvablyDead:
		out.State = assembly.ApplyFailed
	case webdav.StateUnknown:
		out.State = assembly.ApplyUnknown
	default:
		out.State = assembly.ApplyUnknown
		out.Detail = joinManagerDetail(out.Detail,
			fmt.Sprintf("the webdav apply leg reported state %q outside the aligned vocabulary; degraded to unknown (fail-closed)", string(r.State)))
	}
	return out
}

// ── 编译期钉 ─────────────────────────────────────────────────────────

var (
	_ assembly.BindingApplier             = webdavBindingLeg{}
	_ assembly.BindingMutationPreflighter = webdavBindingLeg{}
	_ assembly.BindingRenderPreflighter   = webdavBindingLeg{}
	_ managerProtocolLeg                  = webdavBindingLeg{}
)
