// Package managercore 组装独立 NAS Manager 运行时(cmd/nas-manager 的装
// 配体,naslo-cztn Phase 2,split/content-core):可选管理组件——系统/磁
// 盘观察、原生服务、运行日志、SMART 自检、网络配置、证书管理、应用生
// 命周期/目录。Helper(特权动作族)归 Manager。
//
// 复用策略(与 Phase 1 contentcore 同裁决):域层已解耦(archtest 规则
// a 钉死),域构造器与 api 传输面直接 import 使用,零修改;装配胶水按
// 「过渡复制」从 cmd/nasd 对应 wiring 文件裁剪到本包(改包名、按需裁
// 剪),原文件头注释中的纪律说明保留——它们记录安全边界。cmd/nasd 已
// 于 naslo-mht4 退役:本包是管理面的存活装配(裁剪出处记录保留,供追
// 溯)。
//
// 身份契约(§1.1,本 Phase 核心,identity.go):Manager 不装 identity
// 域、不持有用户库;请求认证 = 服务令牌 + Core 注入的身份头。既有
// api.XxxService 的 .session/.admin 注册腿经门铸造的合成 cookie 原样工
// 作,授权缝读门核验的角色事实。
//
// 库契约(§1.1):Manager 自持独立库 <DataDir>/naslo-manager.db,跑完整
// 迁移链 v001-v074(内容面表为空表);Core 独占 naslo.db,两库不互写。
// storage_spaces/space_bindings/storage_grants/shared_folders 归 Core 库
// ——Manager 不在自己的库写这些表(验收测试钉死)。space 台账的读写经
// Core 协调通道(naslo-8rsl:face_storage.go + coreclient_storage.go;对
// 端是 Core 侧 /api/v1/service/storage 子树,contentcore/serviceface.go
// 的服务令牌门 + storageledger.go 的台账面——Core 侧扩面,台账写经 Core
// 自己的域函数落 Core 库,无双写)。
//
// 缺席清单(诚实缺席,不是降级;优先级 3 模块见 follow-up beads):
//   - storage 创建/销毁/迁移/配额/授权行:创建(单盘)/磁盘初始化链与
//     拓扑读已随 naslo-ca0d 编排缝挂载(域链在 Core、宿主腿在 Manager,
//     storageforward.go/storagehost.go);其余族(销毁/冗余/zfs/迁移/配
//     额/授权行)需要第二批链动词(意图保留/恢复判定/卸载撤条腿)或独
//     立的台账归属裁决——缺席清单与理由钉在 face_storage.go 文件头与
//     face_storage_test.go;
//   - sharing 协议面缺席协议(smb/webdav/s3/gerbera/sftp/ftp):六协议
//     裁决与腿归属见 sharingwiring.go 文件头(naslo-lxg8)。NFS 面已随
//     本票收尾挂载(Build 装配:folder 事实经 Core 服务令牌通道只读读
//     取,复用 storage 台账通道的同一 core 客户端;binding 台账归
//     Manager 自持库的 share_bindings 表),缺席协议的挂接/启停动词按
//     腿表缺席 typed UNSUPPORTED 拒绝;SMB identity 凭据供给腿裁掉
//     (裁决第 3 条,随 SMB 面重新裁决);
//   - host-users import / protocol accounts:naslo-milm 起缺席收窄——
//     host-users 的观察/建议两读腿已随 identity 协调通道挂载
//     (face_identity.go);import 写腿缺席(reauth 步升证据绑 Core 会
//     话,跨不了代理契约,挂载态下 fail-closed 守卫 typed 拒绝)、
//     PROTOCOL 供给腿缺席(无 SMB 面即无消费者;凭据出射/编排缝自成票)
//     ——裁决全文见 face_identity.go 与 contentcore/serviceidentity.go
//     文件头,缺席钉测在 identity_support_absent_test.go。support
//     bundle 跨域收集自 naslo-uhpp 起挂载(servicesupport.go:档位经
//     SourceFunc 契约跨通道,出口合并在 Build;Core 不可达 typed
//     SERVER_BUSY 诚实拒绝,不降级成单域包);
//   - 外部发现 appsource(protection 的腿,归 Core);
//   - notify(通知归 Core;自检 pass 结局经日志面留痕)。
//
// 组合根纪律(docs/architecture.md §1/§2)继承 cmd/nasd(已退役,naslo-mht4)/wiring.go:本包
// 只组装、只翻译类型,不承载业务流程。
package managercore

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/certs"
	"naslo/internal/domain/logs"
	"naslo/internal/domain/network"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/observe"
	"naslo/internal/platform/appnet"
	"naslo/internal/platform/hw"
	"naslo/internal/platform/smart"
	"naslo/internal/providers/container"
	"naslo/internal/providers/native"
	"naslo/internal/providers/nfs"
	"naslo/internal/sqlite"
)

// helperSocketPath 是 nas-helper 的受控 socket(与 nasd/storage_wiring.go
// 的装配常量同值:helper 是宿主级单例,Core 与 Manager 连同一个)。
const helperSocketPath = "/run/naslo/helper.sock"

// 数据目录下的装配落点常量(与 nasd 同词:跨部署的文件系统约定)。
const (
	// appsDataDirName 是 apps 域数据根子目录名。
	appsDataDirName = "apps"
	// appsComposeDirName 是 compose 托管布局根子目录名。
	appsComposeDirName = "apps-compose"
	// certsStateDirName 是 TLS 证书代际存储目录名。
	certsStateDirName = "tls"
)

// diskObservationTTL 是磁盘观察缓存的 TTL(慢变量;smartctl 逐台 spawn
// 是真实命令成本,nasd 同值)。
const diskObservationTTL = 5 * time.Minute

// defaultUPSAddr 是缺省 NUT 服务器地址(naslo-d6cch):本机 upsd 的标准
// 端口 3493。部署侧接真正的 UPS 配置域之前,这是唯一有意义的缺省——NAS
// 与 UPS 的 NUT 服务器同机是产品拓扑的常态;读数不可达时 Guard 得到
// typed UNKNOWN 而不是假 ONLINE(§10 fail-closed)。
const defaultUPSAddr = "127.0.0.1:3493"

// powerGuardStopBudget 给守护 critical 的宿主关停一个预算(nasd 同值:
// shutdown 向 systemd 投递终局事务即返回,预算只约束等待,不重试)。
const powerGuardStopBudget = 45 * time.Second

// guardStopAction 是 Guards 的停止腿装配:测试注入优先,否则生产绑定 =
// system.PowerOff(§10「通知、尽量结束相关写入并关机」的关机半程)。
//
// 结算审计跟在停止腿之后:停止动作返回后再落一条 completed 行(结局
// 事实)。审计写失败只留痕,绝不影响已经发生的停止,也不重发停止。
//
// 投递失败只记日志、不回头重试:PowerOff 的命令类是非 cancel-safe 的
// 效应发出型动作,结果不可证明时盲重试会重复下达关机(lessons 原则 4:
// UNCERTAIN 先观察,不盲重试)。critical 判定本身已是一次显式确认
// (confirm=true 是判定的翻译,不是第二次人工确认)。
func guardStopAction(db *sqlite.DB, override func(system.Observation, string)) func(system.Observation, string) {
	stop := override
	if stop == nil {
		stop = func(obs system.Observation, reason string) {
			ctx, cancel := context.WithTimeout(context.Background(), powerGuardStopBudget)
			defer cancel()
			log.Printf("nas-manager: UPS critical stop (%s ups=%s raw=%q): delivering host poweroff (%s)",
				obs.Condition, obs.UpsName, obs.RawStatus, reason)
			if err := system.PowerOff(ctx, true); err != nil {
				log.Printf("nas-manager: UPS critical stop: host poweroff did not land: %v (no blind retry: the effect is unprovable)", err)
			}
		}
	}
	return func(obs system.Observation, reason string) {
		stop(obs, reason)
		appendPowerStopSettlement(db, obs, reason)
	}
}

// appendPowerGuardAudit 落一条电源守护的 critical 决策审计(naslo-d6cch):
// authorized 行含条件/原始读数/理由,由 Guard 在停止前调用。返回的错误由
// Guard 记日志后继续停止——本实现也自己记录失败,因为审计行缺失不改变
// 「本机安全动作优先」(§10)。
//
// 实现细节:审计骑 manager.db 的 audit_events(system.power 词元,§12 既有
// 词汇,零迁移),Source=SYSTEM(进程内安全动作,没有请求主体)。
func appendPowerGuardAudit(ctx context.Context, db *sqlite.DB, obs system.Observation, reason string) error {
	details := map[string]string{
		"phase": "authorized", "condition": string(obs.Condition), "reason": reason,
	}
	if obs.OnBattery {
		details["on_battery"] = "true"
	}
	if obs.UpsName != "" {
		details["ups_name"] = obs.UpsName
	}
	if obs.RawStatus != "" {
		details["raw_status"] = obs.RawStatus
	}
	// 调用方 ctx 可能已随循环取消——已观察到的 critical 事实不得被取消
	// 抹掉(lifecycleaudit.go 同款)。
	auditCtx := context.WithoutCancel(ctx)
	if err := db.Mutate(auditCtx, func(tx *sql.Tx) error {
		return audit.AppendTx(auditCtx, tx, audit.Event{
			Source: audit.SourceSystem, Action: audit.ActionSystemPower,
			Target: "host", Result: audit.ResultOK, Details: details,
		})
	}); err != nil {
		log.Printf("nas-manager: UPS critical audit write failed (the stop still proceeds): %v", err)
		return err
	}
	return nil
}

// appendPowerStopSettlement 落停止腿的结局事实(completed)。它跑在停止
// 动作之后,所以成功写入时 statement 的内容是真事实;写入失败只留痕——
// 停止已经发生,审计缺席不回滚任何东西(§10)。
func appendPowerStopSettlement(db *sqlite.DB, obs system.Observation, reason string) {
	details := map[string]string{
		"phase": "completed", "reason": reason, "condition": string(obs.Condition),
	}
	ctx := context.WithoutCancel(context.Background())
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source: audit.SourceSystem, Action: audit.ActionSystemPower,
			Target: "host", Result: audit.ResultOK, Details: details,
		})
	}); err != nil {
		log.Printf("nas-manager: UPS stop settlement audit write failed (the stop already landed): %v", err)
	}
}

// managerLookPath 是命令类解析缝(nasd 的 exec.LookPath 同职;测试可注
// 入替身)。
var managerLookPath = exec.LookPath

// sealClassesOnce 钉住命令类注册+Seal 的进程级一次性(与 nasd 同裁决:
// 测试进程多次 Build 不得重复注册,更不得在 Seal 后注册)。
var sealClassesOnce sync.Once

// registerAndSealCommandClasses 注册 Manager 管理面的命令类并显式 Seal
// (nasd wiring.go:743 的裁剪:去掉 restic/protection 腿与 s3gateway 共
// 享腿——那些是内容面/协议面,归 Core 或缺席)。Seal 时机裁决继承
// nasd:装配完成点显式 Seal,迟到的注册立即 panic。
func registerAndSealCommandClasses() {
	sealClassesOnce.Do(func() {
		appnetRegistered := false
		registered := system.RegisterCommandClasses(system.DefaultTools())
		// 网络观察类:只读 `ip` 查询,缺工具的类不注册。
		networkRegistered := network.RegisterCommandClasses(network.DefaultTools())
		// appnet 隔离腿:podman + 引擎用户 runtime 目录 + nft 三事实齐备才
		// 注册(注册是装配事实,不是激活;激活点在 apps Runtime 装配)。
		//
		// 受控死重(naslo-f57y4):产品容器引擎裁决只支持 rootful Docker
		// (tp9),生产 apps.Runtime 不接入 appnet——Podman shim 经
		// container provider 的 engineGate typed 拒绝,所以本注册在生产
		// 没有消费方。它保留是为了 integrations/ 的 network_isolation
		// 竖切(独立契约测试直接调用 appnet.Ensure)与未来 Podman 裁决
		// 预留:撤掉它会让那条竖切失去受控执行类,而不产生任何收益。
		// 与 appnet/doc.go 的自述逐字对齐——「生产不接入」与「注册在案」
		// 是同一条事实的两面,不是矛盾。
		if podmanBin, err := managerLookPath("podman"); err == nil && os.Getuid() > 0 {
			if ok, rerr := appnet.RegisterExecClass(podmanBin, fmt.Sprintf("/run/user/%d", os.Getuid()), ""); rerr != nil {
				panic(fmt.Sprintf("nas-manager assembly: appnet isolation class registration: %v", rerr))
			} else if ok {
				appnetRegistered = true
			}
		}
		// docker compose 类(apps.Runtime 装配的引擎腿)。
		dockerBin := resolveDockerBin()
		registerContainerClasses(dockerBin)
		// 原生服务观察类:只读 systemctl 查询。
		nativeRegistered := native.RegisterClasses(native.DefaultTools())
		executil.Seal()
		// 写后必观察:注册事实回读进日志(类名→绝对 Bin;缺席工具的类
		// 不在其中——日志只陈述在场事实)。nfs 协议面的命令类经
		// providers/nfs 的 import 期 init 注册(sharingwiring.go,naslo-
		// lxg8);sharing 面本体由 Build 挂载(本文件装配区的 sharing
		// 块),类的在场是腿的执行能力事实。
		checkContainerClassShape(dockerBin)
		native.CheckClassShape()
		var present []string
		present = append(present, registered...)
		present = append(present, networkRegistered...)
		if appnetRegistered {
			if c, ok := executil.Lookup(appnet.ClassNft); ok {
				present = append(present, appnet.ClassNft+"→"+c.Bin)
			}
		}
		if c, ok := executil.Lookup(container.ClassComposeUp); ok {
			present = append(present, c.Name+"→"+c.Bin)
		}
		present = append(present, nativeRegistered...)
		// nfs + smb 协议面的命令类:providers 两包的 import 期 init 注册
		// (缺席工具的类不在其中——在场是腿的执行能力事实,如实回读)。
		for _, cls := range append(
			[]string{nfs.ClassExportfsList, nfs.ClassExportfsReload, nfs.ClassShowmountQuery},
			smbClassObservationNames()...) {
			if c, ok := executil.Lookup(cls); ok {
				present = append(present, cls+"→"+c.Bin)
			}
		}
		log.Printf("nas-manager assembly: command classes sealed: %s (content-plane command families are intentionally unregistered in the manager; the nfs/smb classes back the sharing face assembled by Build)",
			strings.Join(present, ", "))
	})
}

// AssemblyConfig 是装配输入。
type AssemblyConfig struct {
	// DataDir 是数据目录(自持库、受控记录、apps 布局、证书代际)。必须
	// 已存在——目录创建是安装动作,不在 serve 运行时发生。
	DataDir string
	// Version 是构建版本(cmd/nas-manager 注入)。
	Version string
	// ServiceToken 是与 Core 共享的服务令牌(env NASLO_MANAGER_TOKEN 经
	// serve 注入;空令牌拒绝启动——fail-closed,唯一入口门不能是空门)。
	ServiceToken string
	// CoreURL 是 Core 的 loopback 基址(如 http://127.0.0.1:8091;台账
	// 协调通道的对端)。必填:Manager 的唯一入口是 Core 的同源代理,
	// 没有 Core 的 Manager 不是可部署形态(fail-closed,启动期校验)。
	CoreURL string
	// NFS 是 NFS 渲染缝的部署事实覆盖(naslo-lxg8 挂载轮;cmd/nasd
	// AssemblyConfig.NFS 同形同词:片段路径 pin 进基线缝,改它 = 下一次
	// Apply 的配置代际变更)。nil = 缺省片段路径 /etc/exports.d/naslo.exports
	// + 回环 showmount 目标;生产 serve 与 nasd 同裁决不注入(文件系统约
	// 定),测试经它注入临时片段路径。
	NFS *NFSConfig
	// SMB 是 SMB 实例的部署事实覆盖(naslo-7i4z 挂载轮;cmd/nasd
	// AssemblyConfig.SMB 同形同词:监听 pin 进渲染基线,改它 = 下一次
	// Apply 的配置代际变更)。nil = 缺省回环监听 127.0.0.1:445;生产
	// serve 与 nasd 同裁决不注入,测试经它注入临时受控目录(data dir
	// 隔离)与回环监听。
	SMB *SMBConfig
	// SFTP 是 SFTPGo 实例的部署事实覆盖(naslo-0dpkd;nil = 缺省回环
	// SFTP 监听 127.0.0.1:2022、无 FTP)。serve 经 flags 组装;监听 pin 进
	// 渲染基线,改它 = 下一次 Apply 的配置代际变更。
	SFTP *SFTPConfig
	// WebDAV 是 WebDAV serving 面的部署事实覆盖(naslo-ha7bc;nil = 缺省
	// 回环监听 127.0.0.1:8080;LAN 暴露为显式 opt-in)。serve 经 flag 组装。
	WebDAV *WebDAVConfig
	// Observer 是设备观察源注入缝(nasd AssemblyConfig.Observer 同形;
	// nil = 生产 hw.Real)。
	Observer *hw.Real
	// SmartWarnTempC 是磁盘温度预警阈值(摄氏,naslo-m4m6 挂载 uty.12
	// 的装配输入):设备自报读数 ≥ 阈值判超温。≤0 不是合法配置(0°C 是
	// virtio 真机钉样的合法自报读数)——一律回落缺省
	// system.DefaultWarnTempC,归一化单点 system.DiskWarnThresholds.
	// EffectiveTempC。零值 = 缺省;生产 serve 不注入,测试/部署经它显式
	// 配置。
	SmartWarnTempC float64
	// UPS 是 UPS 观察源(naslo-d6cch;§10「UPS 安全关机通过现有 UPS 后端
	// 获取可信状态」的生产接线半程)。nil = 未注入:装配回落到缺省 NUT
	// 观察源(system.NewClient(DefaultUPSAddr, ""),即 127.0.0.1:3493 的
	// 本机 upsd,自动发现唯一 UPS)——守护照常装配,读数按 NUT 不可达
	// 呈现 typed UNKNOWN(status 的 ups 轴如实显示不可观察,绝不省略)。
	// 测试经它注入脚本观察者;部署侧未来接配置域时同样的口注入。
	UPS system.Observer
	// OnGuardStop 覆写 Guard critical 的停止动作(测试注入记录器;nil 用
	// 生产绑定:system.PowerOff 关停宿主)。critical 判定本身就是显式
	// 确认——confirm=true 是该判定的翻译,不是第二次人工确认。
	OnGuardStop func(obs system.Observation, reason string)
}

// Assembly 是装配完成的 nas-manager HTTP 面。
type Assembly struct {
	// Handler 是组装后的 HTTP 路由(GET /healthz + 令牌门内的管理 API
	// 面)。
	Handler http.Handler
	// Close 释放装配持有的进程级资源(观察循环组、日程宿主、控制库连
	// 接池);幂等。
	Close func() error
	// Start 执行启动期装配动作(观察循环组 + 自检日程宿主)。它需要信号
	// ctx,故与 Build 分离——Build 只组装不启动。
	Start func(ctx context.Context) error

	// 装配出的组件,仅包内可见(验收测试经域表面读取事实)。
	db        *sqlite.DB
	health    *observe.Cache[system.HealthSnapshot]
	disks     *observe.Cache[system.DiskSnapshot]
	selftest  *selftestMount
	nativeCtl *nativeWiring
	// apps 是 apps 域服务(naslo-qwbcp 装配级验收经它安装真实 Generic
	// 应用——HTTP 面无直装路由,安装向导/catalog 需要回源;域动词是
	// 同一条生产链的入口)。
	apps *apps.Service
	// guard 是 UPS 安全关机守护(naslo-d6cch):恒装配(观察源缺省回落到
	// NUT 客户端),由 Start 的观察循环组驱动;nil 只在 Build 失败路径
	// (装配未完成)出现。
	guard *system.Guard
	// loopsCancel/loopsDone 是 Start 的观察循环组生命周期:ctx 从 Start
	// 的信号 ctx 派生,Close 取消并等待。Start 未调用时两者为零值,Close
	// 必须容忍。
	loopsCancel context.CancelFunc
	loopsDone   chan struct{}
}

// managerNamespaceNotFound 是未挂载命名空间的兜底:typed 404(assembly
// mux 的 handleNamespaceNotFound 同形;缺席不以 HTML 伪装成功)。
func managerNamespaceNotFound(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"nas-manager: no route is mounted under this prefix"}}`))
}

// Build 组装 nas-manager 的全部管理模块。任何一步失败都关闭已打开的控
// 制库再上抛——启动失败的进程不留连接池。
func Build(cfg AssemblyConfig) (*Assembly, error) {
	if cfg.DataDir == "" {
		return nil, errs.E(errs.CodeInternal, "nas-manager: assembly requires a data directory")
	}
	// 空令牌拒绝启动(fail-closed):令牌门是 Manager 的唯一入口门,空
	// 令牌 = 恒放行门,不存在这种部署。
	if cfg.ServiceToken == "" {
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: assembly requires a service token (env "+EnvManagerToken+"); an empty token would be an always-open gate")
	}
	version := cfg.Version
	if version == "" {
		version = "0.0.0-dev"
	}
	// 命令类注册 + 显式 Seal 先于一切组件构造。子进程 HOME 的钉定注入
	// 同为组合根面(缓存根随数据目录派生,绝不继承进程环境)。
	executil.SetChildHOME(cfg.DataDir)
	registerAndSealCommandClasses()
	// 自持独立库(§1.1):Bootstrap=true 跑完整迁移链——内容面表(files/
	// protection/sync 等)在 Manager 部署为空表,本进程的任何装配不写它
	// 们(验收测试钉死);sharing 族例外:share_bindings 是 Manager 自有
	// 台账表(naslo-lxg8 挂载起可写,零行钉相应移列),shared_folders/
	// share_folder_grants 仍恒零(folder/grant 事实归 Core)。反向同形:
	// alert_outbox(v078,manager 告警待投递队列)在 Core 库是一张未用
	// 表——共享链不分支,Manager 库是唯一写者(alertoutbox.go)。
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(cfg.DataDir, ManagerDBFileName),
		Bootstrap: true,
		// 库角色认领(naslo-816pl):管理器只认领 manager 角色的自持库;
		// Core 库被错指进本数据目录是 typed RECOVERY_REQUIRED。
		Role: sqlite.RoleManager,
	})
	if err != nil {
		return nil, fmt.Errorf("nas-manager: open manager database: %w", err)
	}
	closeDB := sync.OnceValue(db.Close)
	fail := func(err error) (*Assembly, error) {
		_ = closeDB()
		return nil, err
	}

	// 身份契约(identity.go):门 + 解析器;既有 api 服务的 Sessions 全
	// 部接本解析器。
	resolver := &actorSessionResolver{token: []byte(cfg.ServiceToken)}

	// Core 协调通道(coreclient.go 的契约;CoreURL 必填,启动期校验——
	// 台账协调通道的形状校验是装配前置条件,不是首次请求才发作)。通道
	// 自己的错误词形(plain error)是 client 契约;装配边界统一收口为
	// typed INTERNAL。
	core, err := NewCoreClient(cfg.CoreURL, cfg.ServiceToken)
	if err != nil {
		return fail(errs.E(errs.CodeInternal, fmt.Sprintf("nas-manager: core coordination channel: %v", err)))
	}

	// UPS 观察源(naslo-d6cch,§10「UPS 安全关机通过现有 UPS 后端获取可
	// 信状态」):注入缝优先(测试/未来配置域),nil 回落到缺省 NUT 客户端
	// ——本机 upsd(127.0.0.1:3493)自动发现唯一上报的 UPS。观察源在场
	// 不等于读数可信:NUT 不可达是一轮的 typed UNKNOWN(§10 fail-closed
	// 的观察形态),不阻止装配、不产生假告警。
	upsObserver := cfg.UPS
	if upsObserver == nil {
		upsObserver = system.NewClient(defaultUPSAddr, "")
	}

	// 健康缓存(nasd 同形):真实 /proc、/sys 源 + UPS 轴；落库历史随
	// HealthSource 骑同一节律(Manager 自持库的 metric_samples 面)。
	// UPS 观察进快照后 GET /api/v1/status 的 ups 轴才有事实来源(naslo-
	// d6cch:此前 nil 装配使该轴恒缺席)。
	healthStore := system.NewSampleStore(db, system.DefaultRetentionPolicy())
	healthSource := system.NewHealthSource(system.NewCollector(system.Sources{}), upsObserver)
	healthSource.Store = healthStore
	healthCache := system.NewHealthCache(healthSource, observe.Config{}, nil)

	// 电源守护(naslo-d6cch,§10 安全关机的生产装配):决策真值表在
	// system.Decide,本处只做装配——观察源在上,停止腿接宿主关停、审计
	// 骑 manager.db 的 audit_events。
	//
	// §10 硬要求「数据库写入失败不能阻止已明确必要的本机安全动作」的两个
	// 落点:①Guard.Audit 返回错误只记日志且停止照常执行(域内契约);
	// ②这里的 Audit 实现同样吞掉自己的写入失败、只留痕——审计是证据
	// 腿,不是停止的闸门。决策行与结算行分两条(先 authorized 后
	// completed),与 lifecycleaudit.go 的两阶段形状同款。
	guard := &system.Guard{Observer: upsObserver}
	guard.Audit = func(ctx context.Context, obs system.Observation, reason string) error {
		return appendPowerGuardAudit(ctx, db, obs, reason)
	}
	guard.OnStop = guardStopAction(db, cfg.OnGuardStop)

	// 磁盘健康/温度观察缓存(nasd 同形):smartctl 经 helper 受控动作族
	// (helper 侧 SpawnEnv 恒空字面环境;包内 ExecRunner 通道则走 executil
	// 注册类,naslo-mbi7);TTL 刻意慢于健康快照。
	smartRunner, err := smart.NewHelperRunner(helper.NewClient(helperSocketPath), smart.ExecRunner{})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: smart helper runner: %w", err))
	}
	diskObservationSource, err := system.NewDiskSource(selftestSmartctlBin, smartRunner)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: disk observation source: %w", err))
	}
	diskCache := observe.NewCache[system.DiskSnapshot](
		diskObservationSource,
		observe.Config{TTL: diskObservationTTL}, nil)

	// SMART 磁盘预警生产者(naslo-m4m6 Phase 2,smartnotify.go):发布缝
	// = alert outbox 先持久后投递(事实先落 manager.db 的 alert_outbox,
	// 再 POST Core 的 /api/v1/service/alerts;失败留行,后台节律与启动轮
	// 重投)。阈值经 AssemblyConfig.SmartWarnTempC(≤0 回落缺省,uty.12)。
	alertOutbox := newAlertOutbox(db, core)
	diskWarnPub := newSmartWarnPublisher(alertOutbox.publishFact,
		system.DiskWarnThresholds{TempC: cfg.SmartWarnTempC})

	// 状态读面:健康缓存 + 磁盘观察缓存 + 落库历史。三读面补独立
	// admin 角色门(naslo-7z3y0:§1.1「Manager 每个 API 仍独立鉴权」——
	// 服务令牌门与代理 admin 门之外的纵深腿;角色事实 = 门铸造的合成
	// cookie 里经解析器验签的角色词)。
	statusSvc, err := api.NewStatusService(api.StatusDeps{
		Reader:    statusReader{health: healthCache, disks: diskCache},
		History:   historyReader{db: db},
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("status"),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: status api: %w", err))
	}
	// 构建信息读面(version 子命令的同一事实接到 API)。
	buildSvc, err := api.NewBuildService(api.BuildDeps{
		Version:   version,
		GoVersion: runtime.Version(),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("build"),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: build api: %w", err))
	}
	// 宿主主机名读面。
	hostSvc, err := api.NewHostService(api.HostDeps{
		Reader:    hostReader{},
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("host"),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: host api: %w", err))
	}

	// 原生服务面(nativewiring.go):受控记录目录 + 登记重建 + helper 启
	// 停腿。
	nativeCtl, err := assembleNative(context.Background(), db, cfg.DataDir, helper.NewClient(helperSocketPath))
	if err != nil {
		return fail(err)
	}
	nativeSvc, err := api.NewNativeServicesService(api.NativeServicesDeps{
		AuditLifecycleRejection: managerLifecycleRejectionAuditor(db),
		Surface:                 nativeSurface{w: nativeCtl},
		Sessions:                resolver,
		Authorize:               api.NativeServiceAuthorizer(managerPrincipalAdmin("native services")),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: native services api: %w", err))
	}

	// 运行日志面(nasd 同形):scope=nas 自持 unit 集 = nas-manager +
	// nas-helper 两服务;scope=managed 经 native.ListRecords 逐次投影。
	logsReader, err := logs.NewReader(logs.ReaderDeps{
		Caller: helper.NewClient(helperSocketPath),
		Units:  []string{"nas-manager.service", "nas-helper.service"},
		Managed: func(ctx context.Context) ([]string, error) {
			records, err := native.ListRecords(filepath.Join(cfg.DataDir, nativeStateDirName))
			if err != nil {
				return nil, errs.E(errs.CodeInternal,
					fmt.Sprintf("nas-manager: system logs: read native records: %v", err))
			}
			units := make([]string, 0, len(records))
			for _, rec := range records {
				units = append(units, rec.Unit)
			}
			return units, nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: logs reader: %w", err))
	}
	logsSvc, err := api.NewSystemLogsService(api.SystemLogsDeps{
		Store:     logsStoreAdapter{reader: logsReader},
		Sessions:  resolver,
		Authorize: managerContextAdmin("logs"),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: system logs api: %w", err))
	}

	// 审计在线查看面(naslo-lbion,uty.7 的拆分回归修复):cmd/nasd 退役时
	// 挂载点丢失,manager 自持库的 lifecycle/power/network 审计词只写不
	// 读。读面挂管理树(contentcore routeprobe 的 404 钉与归属注释同款
	// 裁决),词汇/时间窗/分页单点在 audit 域,admin 门照 logs 面。
	auditSvc, err := api.NewAuditService(api.AuditDeps{
		Store:     auditStoreAdapter{db: db},
		Sessions:  resolver,
		Authorize: managerContextAdmin("audit"),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: audit api: %w", err))
	}

	// SMART 自检面(selftestwiring.go):通知发布腿缺席(通知归 Core,
	// 文件头裁决)。
	selftestMount, err := mountSelftestWiring(db, resolver, smartRunner)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: selftest wiring: %w", err))
	}

	// 网络观察/变更面(networkwiring.go):远程修改安全流程(预览 →
	// 限时回退 → 应用)+ network.apply 审计落账(Manager 自持库)。
	netFacade, err := newNetworkFacade(cfg.DataDir, db)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: network remote change: %w", err))
	}
	networkSvc, err := api.NewNetworkService(api.NetworkDeps{
		Facade:   netFacade,
		Sessions: resolver,
		Authorize: func(p api.SessionPrincipal) error {
			return managerPrincipalAdmin("network")(p)
		},
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: network api: %w", err))
	}

	// 证书管理面(nasd 同形):域代际 Store 之上的投影;装配期 Ensure
	// (尚无材料时铸造初始自签对——指纹锚跨重启恒定)。本轮只挂证书管
	// 理路由,不切 TLS 监听器(nasd 同裁决)。
	certStore, err := certs.NewStore(filepath.Join(cfg.DataDir, certsStateDirName), nil)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: certs store: %w", err))
	}
	if anchor, err := certStore.Ensure(); err != nil {
		return fail(fmt.Errorf("nas-manager: certs bootstrap: %w", err))
	} else {
		log.Printf("nas-manager serve: TLS material active (fingerprint %s, source %s); HTTPS listener not wired yet",
			anchor.Fingerprint, anchor.Source)
	}
	// cert.* 审计发射(nasd 同形):管理写动词经域 AuditedStore 在真实
	// 持久化边界落 authorized+completed 两阶段;审计写失败 loudly 记日志。
	auditedCerts, err := certs.NewAuditedStore(certStore, db, func(err error) {
		log.Printf("nas-manager: cert audit write failed (effect already settled): %v", err)
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: certs audited store: %w", err))
	}
	certSvc, err := api.NewCertService(api.CertDeps{
		Store:     certStoreAdapter{store: certStore, audited: auditedCerts},
		Sessions:  resolver,
		Authorize: managerPrincipalAdmin("certs"),
		// cert.rotate/import/rollback 的步升守卫(naslo-s1ynj 件2):票台账
		// 与验票权威归 Core,本进程经协调通道转发(sharingwiring FTPSFTPReauth
		// 同款;换 TLS 身份与凭据变更族同敏感级)。
		Reauth: coordinatedStepUpGuard{core: core},
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: certs api: %w", err))
	}

	// apps 面(appswiring.go):Runtime 装配 + 域 Service + catalog。
	// appsource(protection 的停写/导出腿)不装——归 Core(§1.1)。
	composeRegistry := &composeSpecRegistry{}
	appsRuntime, appsObserver, err := newAppsRuntime(composeRegistry, resolveDockerBin())
	if err != nil {
		return fail(err)
	}
	appsSvc, err := apps.NewService(db, apps.Config{
		DataRoot:    filepath.Join(cfg.DataDir, appsDataDirName),
		ComposeRoot: filepath.Join(cfg.DataDir, appsComposeDirName),
		Runtime:     appsRuntime,
		Observer:    appsObserver,
		// 数据映射引用存在性经 Core 协调通道(naslo-afde3):Space/Folder
		// 行归 Core 库,本库同名表契约恒零行,域内同库校验在两进程拓扑
		// 下读不到事实。通道失联 typed 拒绝(fail-closed),检查在写事
		// 务外执行。
		VolumeRefCheck: coreVolumeRefCheck(core),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: apps service: %w", err))
	}
	composeRegistry.bind(appsSvc)
	appsCatalog, err := apps.NewCatalog(apps.CatalogDeps{Service: appsSvc})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: apps catalog: %w", err))
	}
	catalogAdapter := catalogSurface{catalog: appsCatalog, svc: appsSvc}
	appsAdminAuthorize := managerPrincipalAdmin("apps")
	catalogSvc, err := api.NewCatalogService(api.CatalogDeps{
		Catalog:   catalogAdapter,
		Apps:      catalogAdapter,
		Sessions:  resolver,
		Authorize: api.CatalogAuthorizer(appsAdminAuthorize),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: catalog api: %w", err))
	}
	appsLifecycleSvc, err := api.NewAppsService(api.AppsDeps{
		Lifecycle: appsSurface{svc: appsSvc},
		Discovery: appsSurface{svc: appsSvc},
		Sessions:  resolver,
		Authorize: api.AppsAuthorizer(appsAdminAuthorize),
	})
	if err != nil {
		return fail(fmt.Errorf("nas-manager: apps lifecycle api: %w", err))
	}

	// 官方集成安装编排面(face_officialapps.go,naslo-27se,GAP-01):专用
	// admin 路由 /api/v1/apps/official/{kind}/install——resume-by-name →
	// Install*(域动词)→ Start*(域动词)→ 经 Core 服务令牌窄面登记实例行
	// (实例行归 Core 库,apps 行归 Manager 库,两库不互写,§1.1)。
	officialSvc, err := assembleOfficialAppsFace(resolver, core, appsSvc,
		filepath.Join(cfg.DataDir, appsComposeDirName))
	if err != nil {
		return fail(fmt.Errorf("nas-manager: official apps api: %w", err))
	}

	// storage 观察面(face_storage.go,naslo-8rsl):设备扫描腿(本机 hw
	// 观察 + per-boot 扫描台账)+ 磁盘读面;space 台账面经 Core 协调通道
	// 读写(§1.1:space/bindings/grants 归 Core 库,Manager 不在自己的库
	// 写这些行)。naslo-ca0d 起创建/初始化族经编排缝挂载(storageforward.go
	// 转发 + storagehost.go 宿主腿);销毁/迁移/拓扑/配额/授权行仍诚实
	// 缺席(face_storage.go 文件头缺席清单;face_storage_test 钉测)。
	scanCoord, err := newDeviceScanCoordinator(defaultScanObserver(cfg.Observer), cfg.DataDir)
	if err != nil {
		return fail(err)
	}
	// 宿主腿面(storagehost.go,naslo-ca0d):Core 编排器的观察/效应腿
	// 命名空间(服务令牌门内;腿只携带宿主事实与 helper 特权效应,零台账
	// 零业务闸)。构造失败即拒绝上线(没有观察源的观察腿只能谎报)。
	storageHost, err := newStorageHostFace(scanCoord, helper.NewClient(helperSocketPath))
	if err != nil {
		return fail(err)
	}
	storageSvc, spacesSvc, err := assembleStorageFace(resolver, core, scanCoord)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: storage api: %w", err))
	}

	// sharing 协议面(sharingwiring.go,naslo-lxg8 收尾挂载;文件头裁决
	// 第 1 条):NFS 渲染腿 + Manager binding 台账(share_bindings,自持
	// 库)+ Core folder 事实通道——复用上面已构造的同一 core 客户端(读
	// 失败 typed SERVER_BUSY 词族,对端 typed 信封逐字透传,不缓存不降级
	// 成空集)。缺席协议(smb/webdav/s3/gerbera/sftp/ftp)的挂接/启停动词
	// 按腿表缺席 typed UNSUPPORTED 拒绝(六协议裁决);装配零宿主落笔
	// (片段在首次 Apply 才落盘),Core 不可达不阻塞装配(通道在请求时
	// 才拨号,失败如实上抛)。
	// NFS 受控通道(naslo-6om78):片段写与 exportfs 装载经 nas-helper 交付
	// ——生产 Manager 非特权,/etc/exports.d 与 exportfs 属 root,直做必然
	// EACCES。片段路径是两侧同源常量(nfsFragmentPathDefault):helper 的
	// -nfs-exports-path 必须与之一致,不一致时写回执的落点核对 typed 拒绝。
	sharingCaller := helper.NewClient(helperSocketPath)
	nfsFragment := nfsFragmentPathDefault
	if cfg.NFS != nil && cfg.NFS.FragmentPath != "" {
		nfsFragment = cfg.NFS.FragmentPath
	}
	sharingFace, err := assembleSharing(context.Background(), db, core, cfg.DataDir,
		&SharingConfig{
			NFS: cfg.NFS, SMB: cfg.SMB, SFTP: cfg.SFTP, WebDAV: cfg.WebDAV,
			NFSSeams: nfsHelperSeams(sharingCaller, nfsFragment, core.GetPathAuthority),
		},
		sharingCaller)
	if err != nil {
		return fail(err)
	}
	sharingSvc, err := managerSharingHandler(sharingFace, resolver, managerPrincipalAdmin("sharing"))
	if err != nil {
		return fail(fmt.Errorf("nas-manager: sharing api: %w", err))
	}

	// host-users 管理面(face_identity.go,naslo-milm):观察/建议两读腿
	// 经 identity 协调通道(Core 侧 /api/v1/service/identity 子树)挂载;
	// import 动词缺席(步升守卫无法跨进程保真,挂载态下由 fail-closed 守
	// 卫 typed 拒绝——裁决全文见 face_identity.go 文件头)。§1.1:身份事
	// 实归 Core 库,本进程零 principals 行、零身份写。
	identityUsersSvc, err := assembleIdentityUsersFace(resolver, core)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: identity users api: %w", err))
	}

	// support bundle 面(servicesupport.go,naslo-uhpp):Manager 本域来
	// 源(version/health)+ Core 域经 support 协调通道按请求档收集
	// (coreclient_support.go;对端 contentcore/servicesupport.go),出口
	// 合并在 support.Builder.Build(唯一合成点)。Core 不可达 = 域收集
	// typed SERVER_BUSY,Build 诚实拒绝整包——绝不降级成单域包伪装完
	// 整。grant store 落自持数据目录 support/ 子目录(落文件不落库,
	// 无双写钉测延续);admin 门(角色事实 = Core 注入的身份头)。
	bundleSvc, err := assembleSupportBundleFace(resolver, core, cfg.DataDir, version, healthCache)
	if err != nil {
		return fail(fmt.Errorf("nas-manager: support bundle api: %w", err))
	}

	// apiMux 挂全部管理面子树(Manager 自建 mux:与 nasd 的 BuildMux 不
	// 同,不挂 CSRF 门——Manager 的认证凭据是显式服务令牌头,不是环境
	// cookie,浏览器无法跨站携带;不挂 SPA——UI 是 Phase 3;兜底 typed
	// 404)。服务自己的 mux 做 method+path 精确分派。
	apiMux := http.NewServeMux()
	apiMux.Handle("/api/v1/status", statusSvc.Handler())
	apiMux.Handle("/api/v1/status/", statusSvc.Handler())
	apiMux.Handle("/api/v1/build", buildSvc.Handler())
	apiMux.Handle("/api/v1/host", hostSvc.Handler())
	apiMux.Handle("/api/v1/services", nativeSvc.Handler())
	apiMux.Handle("/api/v1/services/", nativeSvc.Handler())
	apiMux.Handle("/api/v1/system-logs", logsSvc.Handler())
	// 审计在线查看(naslo-lbion):admin 门读面,挂管理树。
	apiMux.Handle("/api/v1/audit-events", auditSvc.Handler())
	apiMux.Handle("/api/v1/system/selftest", selftestMount.svc.Handler())
	apiMux.Handle("/api/v1/system/selftest/", selftestMount.svc.Handler())
	apiMux.Handle("/api/v1/network", networkSvc.Handler())
	apiMux.Handle("/api/v1/network/", networkSvc.Handler())
	apiMux.Handle("/api/v1/certs", certSvc.Handler())
	apiMux.Handle("/api/v1/certs/", certSvc.Handler())
	apiMux.Handle("/api/v1/apps", catalogSvc.Handler())
	apiMux.Handle("/api/v1/apps/", appsLifecycleSvc.Handler())
	// 官方集成安装子树(face_officialapps.go,naslo-27se):更长前缀覆盖
	// /api/v1/apps/ 的生命周期面,Go mux 最长匹配胜出(/api/v1/apps/
	// official 族归本面,其余 apps 路径归生命周期面)。
	apiMux.Handle("/api/v1/apps/official", officialSvc.Handler())
	apiMux.Handle("/api/v1/apps/official/", officialSvc.Handler())
	apiMux.Handle("/api/v1/storage", storageSvc.Handler())
	apiMux.Handle("/api/v1/storage/", storageSvc.Handler())
	apiMux.Handle("/api/v1/sharing", sharingSvc)
	apiMux.Handle("/api/v1/sharing/", sharingSvc)
	// SMB 账号服务面(naslo-7i4z:PROTOCOL 供给腿的 Manager 执行端——
	// Core 侧凭据出射的对端;passdb 宿主动作 + 代次账本 + 授权行消费方的
	// 协调动词,文件头裁决见 sharingsmbaccounts.go)。更长前缀覆盖
	// /api/v1/sharing/ 的 sharing 面,Go mux 最长匹配胜出。
	smbAccountsSvc, err := assembleSMBAccountsFace(db, sharingFace, resolver)
	if err != nil {
		return fail(err)
	}
	apiMux.Handle("/api/v1/sharing/smb", smbAccountsSvc.Handler())
	apiMux.Handle("/api/v1/sharing/smb/", smbAccountsSvc.Handler())
	// DLNA(Gerbera)与 S3 网关面(naslo-ipkw7.3):两面都挂在 sharing 子树
	// 下的更长前缀(与 smb 账号面同姿势,Go mux 最长前缀胜出)。面的
	// Surface 与角色门在各自的构造器内闭合;脚本缺工具时生命周期动词
	// typed 拒绝而观察面照常。
	gerberaSvc, err := newGerberaHandler(sharingFace.gerbera, resolver, managerPrincipalAdmin("gerbera"))
	if err != nil {
		return fail(fmt.Errorf("nas-manager: gerbera api: %w", err))
	}
	apiMux.Handle("/api/v1/sharing/gerbera", gerberaSvc)
	apiMux.Handle("/api/v1/sharing/gerbera/", gerberaSvc)
	s3GatewaySvc, err := newS3GatewayHandler(sharingFace.s3gateway, resolver, managerPrincipalAdmin("s3gateway"))
	if err != nil {
		return fail(fmt.Errorf("nas-manager: s3gateway api: %w", err))
	}
	apiMux.Handle("/api/v1/sharing/s3gateway", s3GatewaySvc)
	apiMux.Handle("/api/v1/sharing/s3gateway/", s3GatewaySvc)
	// host-users 子树精确挂载:accounts/groups 不在本面前缀内——它们的
	// 缺席仍是 apiMux 兜底的 typed 404(identity_support_absent_test.go
	// 的缺席钉保持;support bundle 自 naslo-uhpp 起挂自己的 /api/v1/
	// support 前缀)。
	apiMux.Handle("/api/v1/identity/host-users", identityUsersSvc.Handler())
	apiMux.Handle("/api/v1/identity/host-users/", identityUsersSvc.Handler())
	// storage 宿主腿面(storagehost.go,naslo-ca0d):Core 编排器的观察/
	// 效应腿,服务令牌门内。与产品路由同 mux,路径空间不相交。
	apiMux.Handle("/api/v1/service/storage-host", storageHost.Handler())
	apiMux.Handle("/api/v1/service/storage-host/", storageHost.Handler())
	// 创建/初始化族面(face_storage.go,naslo-ca0d):显式路径 pattern 比
	// storage 观察子树更具体,ServeMux 最长 pattern 胜出(nasd 的路由表同
	// 姿势——plan/create-disk 与销毁/迁移/配额族归本 handler,其余 storage
	// 路径归观察面/台账面:baseline/release/空间读的词形在 StorageService
	// 的 mux 里,粗前缀会把它抢走)。Migration/Topology/Quota/Grants 依赖
	// 未注入:对应路径也归本 handler,它的 mux 答 typed 404——缺席词形由
	// 面内如实回答(face_storage_test 钉测)。
	apiMux.Handle("/api/v1/storage/spaces/plan", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/create-disk", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/create-redundant", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/destroy-precheck", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/destroy-plan", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/destroy", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/export", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/import-exported", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/migrate", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/migrations", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/migrations/{migrationUid}", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/migrations/{migrationUid}/adjudicate", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/topology", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/quotas", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/quotas/{layer}/{scopeUid}", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/quotas/{layer}/{scopeUid}/{subjectUid}", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/grants", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/spaces/{uid}/grants/{subject}", spacesSvc.Handler())
	apiMux.Handle("/api/v1/storage/disks/init", spacesSvc.Handler())
	apiMux.Handle("/api/v1/support", bundleSvc.Handler())
	apiMux.Handle("/api/v1/support/", bundleSvc.Handler())
	apiMux.HandleFunc("/", managerNamespaceNotFound)

	gate := &serviceTokenGate{token: cfg.ServiceToken, resolver: resolver, next: apiMux}
	mux := http.NewServeMux()
	// GET /healthz:服务令牌豁免(Core 探活面;liveness 只回答「进程活着
	// 并能应答 HTTP」,不读库、不观察宿主)。非 GET 答 405。
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.Handle("/api/v1", gate)
	mux.Handle("/api/v1/", gate)
	mux.HandleFunc("/", managerNamespaceNotFound)

	var asm *Assembly
	asm = &Assembly{
		Handler: mux,
		guard:   guard,
		apps:    appsSvc,
		Close: func() error {
			// 逆序收尾:观察循环组先退(含自检日程宿主);WebDAV serving
			// 停止(关库前——它还持有受控目录状态);再关库。
			if asm.loopsCancel != nil {
				asm.loopsCancel()
				<-asm.loopsDone
			}
			sharingFace.webdav.Shutdown()
			return closeDB()
		},
		Start: func(ctx context.Context) error {
			// 双重启动是装配 bug:typed 拒绝,不猜意图。
			if asm.loopsCancel != nil {
				return errs.E(errs.CodeInternal, "nas-manager: assembly is already started")
			}
			// 自检日程宿主循环先于观察循环组启动(失败拒绝上线)。
			if err := selftestMount.start(ctx); err != nil {
				return fmt.Errorf("nas-manager: selftest scheduler: %w", err)
			}
			loopCtx, cancel := context.WithCancel(ctx)
			asm.loopsCancel = func() {
				cancel()
				selftestMount.stop()
			}
			asm.loopsDone = make(chan struct{})
			go func() {
				defer close(asm.loopsDone)
				var wg sync.WaitGroup
				wg.Add(1)
				go func() { defer wg.Done(); healthCache.Run(loopCtx) }()
				wg.Add(1)
				go func() { defer wg.Done(); diskCache.Run(loopCtx) }()
				// UPS 安全关机守护(naslo-d6cch,§10):决策真值表在域内,
				// 本循环只是它的节律。Guard.Run 在 critical 触发后自行结束
				// ——停止已在途中,不再观察。
				wg.Add(1)
				go func() { defer wg.Done(); guard.Run(loopCtx) }()
				// SMART 预警生产者(naslo-m4m6):磁盘观察缓存的新鲜投影
				// 是唯一触发源(diskWarnLoop 以观察 TTL 同节律读,boot 即
				// 判一轮);outbox 的启动轮先于第一个预警拍——上一进程留
				// 下的待投递行恢复重试,再开新事实。
				wg.Add(1)
				go func() { defer wg.Done(); alertOutbox.Run(loopCtx) }()
				wg.Add(1)
				go func() {
					defer wg.Done()
					diskWarnLoop(loopCtx, diskCache, diskWarnPub, diskObservationTTL)
				}()
				// WebDAV serving 还原(naslo-ha7bc):开机重放渲染+装载,
				// 恢复上一进程的 live 代际;通道失效 fail-closed,循环退
				// 出随 loopCtx。
				wg.Add(1)
				go func() {
					defer wg.Done()
					sharingFace.webdav.BootReconcile(loopCtx)
				}()
				wg.Wait()
			}()
			log.Printf("nas-manager serve: health cache running (ttl %s); disk observation running (ttl %s); selftest scheduler started; alert outbox flush interval %s; disk warn interval %s",
				healthCache.TTL(), diskCache.TTL(), alertOutboxFlushInterval, diskObservationTTL)
			return nil
		},
		db:        db,
		health:    healthCache,
		disks:     diskCache,
		selftest:  selftestMount,
		nativeCtl: nativeCtl,
	}
	return asm, nil
}
