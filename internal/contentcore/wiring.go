// Package contentcore 组装独立 Content Core 运行时(cmd/contentd 的装配
// 体,naslo-ujzr Phase 1):身份/会话/首装向导、目录资源登记(root registry)、
// files 读写面、sync、protection/restic、media/photos 集成、内容索引、
// notify/operation/SSE、capabilities 面。
//
// 复用策略(已裁决):域层已解耦(archtest 规则 a 钉死),域构造器
// (files.NewService/protection.NewService/domainsync.NewEngine 等)直接
// import 使用,零修改;装配胶水按「过渡复制」从 cmd/nasd(已退役,naslo-mht4)/wiring.go 裁剪
// 到本包(改包名、按需裁剪),原文件头注释中的纪律说明保留——它们记录
// 安全边界。cmd/nasd 已于 naslo-mht4 退役:裁剪来源退出树后,本包
// 是内容面的存活装配(裁剪出处记录保留,供追溯)。
//
// 与 nasd 装配的差异(缺席即诚实缺席,不是降级):
//   - 零 nas-helper 依赖:storage 管理面(设备扫描/单盘创建/迁移/磁盘初始
//     化)、SMB/NFS/WebDAV/SFTP/S3gateway/Gerbera、native services、
//     sharing 面、network、apps 生命周期、certs、system-logs(journal)、
//     smart/selftest、host-users、support bundle、电源守护全部缺席。
//     管理面前缀在 mux 上是 typed 404(BuildMux 的兜底/未挂载),路由探
//     钉测试钉死。
//   - 目录资源经 root registry 手动登记(POST /api/v1/roots),不走存储
//     导入面;向导的 storage 发现步按 SetupService 契约诚实缺席
//     (Storage=nil:发现答 501,步骤保持可跳过)。
//   - executil 命令类只注册 restic 族(内容面唯一的子进程腿);system/
//     network/native/appnet/docker/s3gateway 类是纯管理腿,缺席。
//   - observe 只有健康缓存(CPU/内存,/proc+/sys 源):磁盘观察(smartctl
//     经 helper)缺席,status 面磁盘轴按既有缺席语义如实呈现。
//   - LAN discovery beacon 保留(客户端发现,discovery.Beacon)。
//
// 组合根纪律(docs/architecture.md §1/§2)继承 cmd/nasd(已退役,naslo-mht4)/wiring.go:本包只
// 组装、只翻译类型,不承载业务流程。
package contentcore

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"naslo/internal/api"
	"naslo/internal/appstream"
	"naslo/internal/assembly"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/discovery"
	"naslo/internal/domain/files"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/bootstrap"
	"naslo/internal/domain/notify"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/executil"
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
	"naslo/internal/jsonx"
	"naslo/internal/observe"
	"naslo/internal/operation"
	"naslo/internal/platform/faccess"
	"naslo/internal/platform/push"
	"naslo/internal/platform/smtpmail"
	"naslo/internal/platform/webhook"
	"naslo/internal/providers/backupscan"
	"naslo/internal/providers/restic"
	"naslo/internal/providers/syncsftp"
	"naslo/internal/sqlite"
)

// 控制面资源在数据目录下的文件名——单一事实来源在 internal/assembly
// (naslo-qko 收敛;安装脚本/nas-recovery/nasd 与本 Core 必须落在同一路
// 径)。组合根专属词汇(PrincipalsFileName 带外通道)归本文件。
const (
	// ControlDBFileName 是 SQLite 控制库(§1:SQLite 是唯一控制面数据库)。
	ControlDBFileName = assembly.ControlDBFileName
	// StateDirName 是首装向导状态文件(api.SetupStateStore)所在子目录。
	StateDirName = assembly.StateDirName
	// PrincipalsFileName mirrors auth.PrincipalsFileName for the boot log
	// line that points the operator at the bootstrap token file (path only,
	// the token itself never appears in a log)。首装 token 带外发放通道:
	// 通道就是本文件本身(与 cmd/nasd 同一词汇)。
	PrincipalsFileName = "principals.json"
	// ViewRootDirName 是 files 批服务的默认视根子目录(数据目录之下,
	// 与 nasd 同一既定落点;content 域 FolderRoots 的解析根)。
	ViewRootDirName = assembly.ViewRootDirName
	// LoginLimiterFileName 是持久化登录限流器的快照文件名(数据目录之下)。
	LoginLimiterFileName = assembly.LoginLimiterFileName
	// TokenKeyFileName 是 files 读面 objectToken 的 HMAC 签名密钥文件名。
	TokenKeyFileName = assembly.TokenKeyFileName
	// AppsComposeDirName 是 compose 托管布局根(数据目录之下;文件系统
	// 约定,非 DB——media/photos 集成按 .env 解析回环基址)。
	AppsComposeDirName = "apps-compose"
	// ScratchDirName 是全尺寸暂存物的 scratch 根子目录(0700,naslo-ty9o):
	// syncsftp 读窗与 RESTORE_DRILL 抽取树落这里,绝不落 /tmp。
	ScratchDirName = "scratch"
)

// 装配适配器与 HTTP 组装面的单一实现在 internal/assembly(naslo-qko
// 收敛):本组合根只保留装配方言的既有名字(类型别名/函数值),复制来的
// 各 wiring 文件(wiring.go 之外的 media/photos/sync/content 等)以
// cmd/nasd 的既有名字消费,零语义漂移;投影与 mux 组装的任何修复自此在
// nasd 与本 Core 两侧同批生效。
type (
	bootstrapIssuerAdapter       = assembly.BootstrapIssuerAdapter
	sessionResolverAdapter       = assembly.SessionResolverAdapter
	sessionRevokerAdapter        = assembly.SessionRevokerAdapter
	adminProvisioner             = assembly.AdminProvisioner
	passwordAuthenticatorAdapter = assembly.PasswordAuthenticatorAdapter
	sessionIssuerAdapter         = assembly.SessionIssuerAdapter
	loginLimiterAdapter          = assembly.LoginLimiterAdapter
	passkeyManagerAdapter        = assembly.PasskeyManagerAdapter
	passkeyLoginAdapter          = assembly.PasskeyLoginAdapter
	fileGateway                  = assembly.FileGateway
	fileHandleAdapter            = assembly.FileHandleAdapter
	uploadGatewayAdapter         = assembly.UploadGatewayAdapter
	storageSpaceSurface          = assembly.StorageSpaceSurface
	route                        = assembly.Route
)

var (
	buildMux           = assembly.BuildMux
	spaHandler         = assembly.SPAHandler
	ensureTokenKeyFile = assembly.EnsureTokenKeyFile
)

// AssemblyConfig 是装配输入。
type AssemblyConfig struct {
	// DataDir 是数据目录(控制库、principals.json、向导状态)。必须已存在
	// ——目录创建是安装动作,不在 serve 运行时发生。
	DataDir string
	// Version 是构建版本(cmd/contentd 注入;media/photos 集成身份与
	// build API 的同一事实,nasd 的 version 常量同位)。
	Version string
	// Backup 是可选的备份仓库接线;nil = 宿主未配置备份仓库 → protection
	// 服务不组装、备份 kinds 不注册(诚实缺席,启动日志留痕)。生产 serve
	// 经 -backup-repository 与 NASLO_RESTIC_PASSWORD 注入;S3 仓库还从
	// NASLO_RESTIC_S3_ACCESS_KEY_ID/NASLO_RESTIC_S3_SECRET_ACCESS_KEY 取得
	// 密钥。测试也可经此注入临时仓库(真 restic 竖切)。
	Backup *BackupWiring
	// Notify 是可选的通知渠道接线(naslo-921);nil = 空注册表。站内事实
	// 源不依赖渠道:记录照常落站内、列表面照常读;规则引用了未注册渠道
	// 的记录由 worker 判 EXPIRED(原因进 last_error,绝不静默丢)。
	Notify *NotifyWiring
	// Sync 是可选的 sync 传输接线。生产恒装配 syncsftp leg(端点注册表从
	// 控制库装载);非 nil 的 Transport 是测试注入的 canned 传输,优先于
	// 生产 leg。
	Sync *SyncWiring
	// WebAuthn 是 passkey 登录面的部署事实;nil = passkey 面不挂载,诚实
	// 缺席(浏览器只在可信 secure origin 上暴露 WebAuthn)。
	WebAuthn *WebAuthnWiring
	// LANDiscovery 是 LAN discovery 公告面的装配输入(§11.2)。零值 =
	// 生产缺省:公告开启——客户端发现面,与管理面 loopback-only 裁决无
	// 关。Disabled 是唯一关断词;Addresses/Port 是测试缝。
	LANDiscovery LANDiscoveryWiring
	// Manager 是可选 NAS Manager 的代理接线(naslo-cztn Phase 2,§1.1);
	// nil = /manager/* 不挂载,capabilities manager 恒 false(诚实缺席)。
	// 生产 serve 经 -manager-url 与 NASLO_MANAGER_TOKEN 注入
	// (ManagerProxyFromFlags 的 arity 门)。
	Manager *ManagerProxyWiring
}

// LANDiscoveryWiring 是 LAN discovery 公告面的装配输入(字段语义见
// AssemblyConfig.LANDiscovery 注释;与 nasd 同形)。
type LANDiscoveryWiring struct {
	Disabled  bool
	Addresses func() ([]net.IP, error)
	Port      int
}

// WebAuthnWiring 是 passkey 面的 WebAuthn 依赖方事实(与 nasd 同形)。
type WebAuthnWiring struct {
	RPID    string
	Origins []string
}

// SyncWiring 是 sync 域的装配输入(与 nasd 同形)。
type SyncWiring struct {
	Transport domainsync.SyncTransport
	Poll      time.Duration
}

// BackupWiring 是一个已配置备份仓库的装配输入(与 nasd 同形:位置=本地
// 绝对路径、sftp: URI 或 s3: URI;密码与 S3 密钥只走 env 白名单,永不进
// argv)。会话开启与资格腿(版本探测+系列锁)在装配期执行:配置了引擎
// 但引擎不合格,启动即拒绝,不带病上线。
type BackupWiring struct {
	Repo restic.Config
	// Timeouts 是批量命令类(backup/restore/dump)的墙钟预算装配旋钮
	// (naslo-w3ed2)。零值 = 裁决默认(三类各 1h,不放大);非零值必须
	// 过 restic.ClassTimeouts.Validate(>0 且不低于下限),否则 Build
	// typed 拒绝——装配不静默纠正配置错误。
	Timeouts restic.ClassTimeouts
}

// 通知渠道的注册名(naslo-921,与 nasd 同词):渠道名是站内记录/订阅规
// 则里的本地连接引用,端点与凭据只住 NotifyWiring,记录永不携带。
const (
	notifyChannelSMTP    = "smtp"
	notifyChannelWebhook = "webhook"
	notifyChannelPush    = "push"
)

// NotifyWiring 是已配置通知渠道的装配输入(与 nasd 同形)。
type NotifyWiring struct {
	SMTP    *smtpmail.Config
	Webhook *webhook.Config
	Push    *push.Config
}

// notifyChannels 按配置构造渠道注册表(注册名 → Notifier)。nil 接线 =
// 空注册表(worker 状态机照常,未注册渠道的记录诚实 EXPIRED);配置了
// 渠道但形状不合格是装配错误,启动即拒绝。devices 为 push 渠道提供
// "收件人 → 设备 token"解析,revoke 提供按 principal 注销失效设备的
// 写动词(Build 在 notifySvc 就绪后绑定);任一缺失都 fail-closed。
func notifyChannels(w *NotifyWiring, devices deviceResolver, revoke deviceRevoker) (map[string]notify.Notifier, error) {
	notifiers := make(map[string]notify.Notifier, 3)
	if w == nil {
		return notifiers, nil
	}
	if w.SMTP != nil {
		sender, err := smtpmail.New(*w.SMTP)
		if err != nil {
			return nil, fmt.Errorf("contentd: smtp notification channel: %w", err)
		}
		notifiers[notifyChannelSMTP] = smtpNotifier{sender: sender}
	}
	if w.Webhook != nil {
		poster, err := webhook.New(*w.Webhook)
		if err != nil {
			return nil, fmt.Errorf("contentd: webhook notification channel: %w", err)
		}
		notifiers[notifyChannelWebhook] = webhookNotifier{poster: poster}
	}
	if w.Push != nil {
		sender, err := push.New(*w.Push)
		if err != nil {
			return nil, fmt.Errorf("contentd: push notification channel: %w", err)
		}
		if devices == nil {
			return nil, fmt.Errorf("contentd: push notification channel: no device resolver wired")
		}
		if revoke == nil {
			return nil, fmt.Errorf("contentd: push notification channel: no device revoker wired")
		}
		notifiers[notifyChannelPush] = pushNotifier{sender: sender, devices: devices, revoke: revoke}
	}
	return notifiers, nil
}

// assemblyCloseStopBudget 给 Close 里的 runner.Stop 一个有期限的 ctx
// (与 nasd 同裁决:naslo-1fba——不遵守协作取消的在途 handler 只能拖满预
// 算,不能把 Close 钉死)。var 是测试缝。
var assemblyCloseStopBudget = 8 * time.Second

// Assembly 是装配完成的 contentd HTTP 面。
type Assembly struct {
	// Handler 是组装后的 HTTP 路由(向导 + GET /healthz)。
	Handler http.Handler
	// Close 释放装配持有的进程级资源(operation runner 在途 handler、控
	// 制库连接池);幂等。Stop 先于关库:handler 还要写终态。
	Close func() error
	// Start 执行启动期装配动作(files BootSweep 孤儿证据清扫 + operation
	// runner 清点与 claim loop)。它需要信号 ctx(runner 的协作取消随它传
	// 播),故与 Build 分离——Build 只组装不启动。
	Start func(ctx context.Context) error

	// 装配出的组件,仅包内可见:验收测试经域表面读取 bootstrap token
	// 与登录会话。token 是 bearer 凭据——不导出、不进 Handler、不进日志。
	store             *auth.Store
	sessions          *auth.SessionStore
	db                *sqlite.DB
	runner            *operation.Runner
	files             *files.Service
	archives          *files.ArchiveService
	health            *observe.Cache[system.HealthSnapshot]
	backup            *protection.Service
	notify            *notify.Service
	bus               *events.Bus
	syncSched         *domainsync.Scheduler
	lanBeacon         *discovery.Beacon
	mediaIntegration  *jellyfinint.Service
	photosIntegration *immichint.Service
	// backupWired 是备份装配事实(capabilities 面消费:不猜)。
	backupWired bool
	// loopsCancel/loopsDone 是 Start 的观察循环组的生命周期(与 nasd 同
	// 形):ctx 从 Start 的信号 ctx 派生,Close 取消并等待。Start 未调用
	// 时两者为零值,Close 必须容忍。
	loopsCancel context.CancelFunc
	loopsDone   chan struct{}
}

// DisablePrincipal 执行用户禁用的传播(§4.3:149/§6.1):身份状态翻转、
// 全会话撤销(OnRevoke 空哈希 → ClosePrincipalStreams 关活动流)、已知
// 后端会话撤销(集成 DisablePrincipal 腿)。Core 无 SMB Provider——协议
// 撤权腿按缺席跳过(本宿主不可能发布过任何 SMB share,缺席不是降级,
// nasd 同款裁决)。
// bootManagerFaceWait 是 boot 清点前对 Manager 面监听的有界等待上限。
const bootManagerFaceWait = 30 * time.Second

// waitForManagerListener 轮询 Manager /healthz 直到任意 HTTP 应答(含
// 404——只回答「面在不在监听」,不消费应答语义)或期限耗尽。清点腿的
// 依赖是「Manager 进程在监听」,不是某个具体路由的语义。
// executableDir 是本进程可执行文件的目录(fclones 独立分发件形态的
// 探测候选;os.Executable 失败返回空——探测退化为 PATH 单候选)。
func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func waitForManagerListener(base *url.URL, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	client := &http.Client{Timeout: 2 * time.Second}
	u := base.ResolveReference(&url.URL{Path: "/healthz"})
	for {
		resp, err := client.Get(u.String())
		if err == nil {
			_ = resp.Body.Close()
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}
func (a *Assembly) DisablePrincipal(ctx context.Context, principalUID string) error {
	if err := identity.SetPrincipalState(ctx, a.db, principalUID, identity.StateDisabled); err != nil {
		return err
	}
	return a.propagateDisabledPrincipal(ctx, principalUID)
}

// propagateDisabledPrincipal 执行主体状态已经提交后的撤权腿(与 nasd
// 同形,SMB 腿缺席)。集成腿失败保留本地隔离并聚合 UNCERTAIN。
func (a *Assembly) propagateDisabledPrincipal(ctx context.Context, principalUID string) error {
	if _, err := a.sessions.RevokePrincipalSessions(ctx, principalUID); err != nil {
		return err
	}
	var failedLegs []string
	var firstErr error
	if a.mediaIntegration != nil {
		if err := a.mediaIntegration.DisablePrincipal(ctx, principalUID); err != nil {
			failedLegs = append(failedLegs, "jellyfin")
			firstErr = err
		}
	}
	if a.photosIntegration != nil {
		if err := a.photosIntegration.DisablePrincipal(ctx, principalUID); err != nil {
			failedLegs = append(failedLegs, "immich")
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if len(failedLegs) > 0 {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("contentd: principal disable: backend session revocation failed (completed isolation is kept, not rolled back): %v", firstErr),
			"principal", principalUID,
			"failedLegs", strings.Join(failedLegs, "/"))
	}
	return nil
}

// sealClassesOnce 钉住命令类注册+Seal 的进程级一次性(与 nasd 同裁决):
// executil 注册表是进程生命周期的编译期表面,同一进程里的重复装配(测试
// 进程多次 Build)不得重复注册(duplicate panic)更不得在 Seal 后注册
// (sealed panic)。
var sealClassesOnce sync.Once

// registerAndSealCommandClasses 注册 restic Provider 的命令类并显式 Seal
// (naslo-ujzr Core 裁决:内容面唯一的子进程腿是 restic——system/network/
// native/appnet/docker/s3gateway 类是纯管理腿,Core 不注册,使用处得到
// typed EXEC_CLASS_UNREGISTERED 诚实缺席)。Seal 时机裁决继承 nasd
// (naslo-1hp):装配完成点显式 Seal,迟到的注册立即 panic,配置 bug 在
// 第一次运行炸掉而不静默漂移。restic 类与本包 import 的 restic 包
// init()(PATH 可解析时自注册)幂等共存(RegisterClasses 按 Lookup 查重);
// 缺 restic 二进制 → 类不注册 → 使用时 typed EXEC_CLASS_UNREGISTERED
// (诚实缺席,不是运行时 PATH 劫持面)。
func registerAndSealCommandClasses(timeouts restic.ClassTimeouts) error {
	var regErr error
	sealClassesOnce.Do(func() {
		resticBin, resticFound := lookPath("restic")
		if resticFound == nil {
			// 首轮注册用装配预算;后续同进程重复装配走下方的预算覆盖
			// (类集合只注册一次:Seal 冻结的是类集合与类形状,预算属
			// 部署事实,后到装配胜出——OverrideClassTimeout 的裁决)。
			if err := restic.RegisterClassesWithTimeouts(resticBin, timeouts); err != nil {
				regErr = err
				return
			}
		}
		executil.Seal()
		// 写后必观察:注册事实回读进日志(类名→绝对 Bin;缺席工具的类
		// 不在其中——日志只陈述在场事实)。
		if resticFound == nil {
			restic.CheckClassShape(resticBin)
		}
		var present []string
		for _, name := range []string{
			restic.ClassVersion, restic.ClassInit, restic.ClassBackup,
			restic.ClassSnapshots, restic.ClassLs, restic.ClassCatConfig,
			restic.ClassRestore, restic.ClassForget, restic.ClassPrune,
			restic.ClassCheck,
		} {
			if c, ok := executil.Lookup(name); ok {
				present = append(present, name+"→"+c.Bin)
			}
		}
		log.Printf("contentd assembly: command classes sealed: %s (management-plane command families are intentionally unregistered in the content core)",
			strings.Join(present, ", "))
	})
	if regErr != nil {
		return regErr
	}
	// 同进程重复装配(测试/复核形态)也要让本次装配的预算生效:类集合与
	// 形状已由 Seal 冻结,预算按部署事实覆盖(naslo-w3ed2)。
	if _, resticFound := lookPath("restic"); resticFound == nil {
		for name, budget := range map[string]time.Duration{
			restic.ClassBackup: timeouts.Backup, restic.ClassRestore: timeouts.Restore,
			restic.ClassDump: timeouts.Dump,
		} {
			if err := executil.OverrideClassTimeout(name, budget); err != nil {
				return err
			}
		}
	}
	return nil
}

// bulkClassTimeouts 解析批量命令类的装配预算(naslo-w3ed2):未配置备份接线
// 或未显式给预算 = 裁决默认;显式配置必须整体合法(部分给值不被静默补齐
// ——那会把配置错误变成默认值)。
func bulkClassTimeouts(backup *BackupWiring) (restic.ClassTimeouts, error) {
	if backup == nil || backup.Timeouts == (restic.ClassTimeouts{}) {
		return restic.DefaultClassTimeouts(), nil
	}
	if err := backup.Timeouts.Validate(); err != nil {
		return restic.ClassTimeouts{}, err
	}
	return backup.Timeouts, nil
}

// Build 组装 contentd 的全部模块(与 nasd newAssembly 同构,裁剪管理面)。
// 任何一步失败都关闭已打开的控制库再上抛——启动失败的进程不留连接池。
func Build(cfg AssemblyConfig) (*Assembly, error) {
	if cfg.DataDir == "" {
		return nil, errs.E(errs.CodeInternal, "contentd: assembly requires a data directory")
	}
	version := cfg.Version
	if version == "" {
		version = "0.0.0-dev"
	}
	// 命令类注册 + 显式 Seal 先于一切组件构造:LockVersion 等装配期子进程
	// 调用必须在注册表封闭、类集合确定之后。子进程 HOME 的钉定注入
	// (naslo-a6ah)同为组合根面:restic 需要可写的 HOME 解析缓存目录,缺省
	// 常量在开发宿主不可写——缓存根是装配事实,随数据目录派生,绝不继承
	// contentd 进程环境。
	executil.SetChildHOME(cfg.DataDir)
	// 批量命令类的预算旋钮(naslo-w3ed2):显式配置先过装配断言(>0 且
	// 不低于下限),非法配置在触碰注册表/建库之前 typed 拒绝;未配置 =
	// 裁决默认(三类各 1h,不放大)。
	bulkTimeouts, err := bulkClassTimeouts(cfg.Backup)
	if err != nil {
		return nil, err
	}
	if err := registerAndSealCommandClasses(bulkTimeouts); err != nil {
		return nil, err
	}
	// Bootstrap=true:首装冷启动的 serve 必须能创建控制库——首装向导就跑
	// 在一台尚未初始化的机器上。完整迁移链(v001-v074)全量跑:管理面表
	// 在 Core-only 部署为空表(已裁决的 DB 兼容方案)。
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(cfg.DataDir, ControlDBFileName),
		Bootstrap: true,
		// 库角色认领(naslo-816pl):Content Core 只能打开 core 角色的库,
		// 首次开旧库时由本进程写入该词;Manager 库被错指到本数据目录是
		// typed RECOVERY_REQUIRED,不是静默迁移别人的世界。
		Role: sqlite.RoleCore,
	})
	if err != nil {
		return nil, fmt.Errorf("contentd: open control database: %w", err)
	}
	closeDB := sync.OnceValue(db.Close)
	// bus 在其构造点赋值;fail 按已构造事实收尾(Bus.Close 置 closed 标
	// 志,幂等)。
	var bus *events.Bus
	fail := func(err error) (*Assembly, error) {
		if bus != nil {
			bus.Close()
		}
		_ = closeDB()
		return nil, err
	}
	// 密封主钥(naslo-avp):凭据材料经 MasterKey/SealSecret 密封落库,装配
	// 先于 auth.Bootstrap 取钥(O_EXCL 幂等,重启复用同一钥)。取钥失败 =
	// 密封面无法上线,fail 收尾。
	authMK, err := identity.LoadOrCreateMasterKey(
		filepath.Join(cfg.DataDir, identity.MasterKeyFileName))
	if err != nil {
		return fail(fmt.Errorf("contentd: identity master key: %w", err))
	}
	store, err := auth.Bootstrap(cfg.DataDir, db, authMK)
	if err != nil {
		return fail(fmt.Errorf("contentd: identity credential store: %w", err))
	}
	sessions, err := auth.NewSessionStore(store, db)
	if err != nil {
		return fail(fmt.Errorf("contentd: session store: %w", err))
	}
	bSvc, err := bootstrap.NewService(store, bootstrap.NewSessionIssuer(sessions), &adminProvisioner{DB: db})
	if err != nil {
		return fail(fmt.Errorf("contentd: bootstrap service: %w", err))
	}
	// Core 语义的向导装配(naslo-ujzr):目录资源经 root registry 手动登
	// 记,不走存储导入面——Storage 探针按 SetupService 契约缺席(nil:发
	// 现答 501,storage 步骤保持可跳过,api/setup.go 的既有诚实缺席形态,
	// 不另造第二语义);Spaces 面照常挂(已登记空间行的观察面)。
	//
	// NoManagerPlane(naslo-7unim):/api/v1/manager/* 命名空间缺席时,向导里
	// 依赖管理面的步骤(网络确认、存储空间快创、本地用户导入)按 §13 如实
	// 裁剪——它们的后端面只挂在 managercore,渲染出来只有必然的 typed 404。
	// 判据与 capabilities 面 manager 行同源(cfg.Manager == nil = 未配置
	// Manager)。
	setupSvc, err := api.NewSetupService(api.SetupDeps{
		Bootstrap:      bootstrapIssuerAdapter{Svc: bSvc},
		Sessions:       sessionResolverAdapter{Sessions: sessions, Creds: store},
		Spaces:         storageSpaceSurface{DB: db},
		NoManagerPlane: cfg.Manager == nil,
		AdminRole: func(ctx context.Context, uid string) (bool, error) {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return false, err
			}
			return ok && role == identity.RoleAdmin, nil
		},
		Dir: filepath.Join(cfg.DataDir, StateDirName),
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: setup wizard: %w", err))
	}
	// files 批服务 + operation runner(naslo-226,与 nasd 同形):组合根只装
	// 配——注册(RegisterKinds)与启动清点(Start 里的 BootSweep/Reconcile)
	// 都走域与框架的既有面。
	viewRoot := filepath.Join(cfg.DataDir, ViewRootDirName)
	if err := os.MkdirAll(viewRoot, 0o700); err != nil {
		return fail(fmt.Errorf("contentd: create files view root: %w", err))
	}
	// 全尺寸暂存物的 scratch 根(naslo-ty9o):数据面路径,0700;boot 清点
	// 在 Assembly.Start 按前缀+属主回收崩溃遗留。
	scratchRoot := filepath.Join(cfg.DataDir, ScratchDirName)
	if err := os.MkdirAll(scratchRoot, 0o700); err != nil {
		return fail(fmt.Errorf("contentd: create scratch root: %w", err))
	}
	tokenKeyFile := filepath.Join(cfg.DataDir, TokenKeyFileName)
	if err := ensureTokenKeyFile(tokenKeyFile); err != nil {
		return fail(err)
	}
	// 写面配额闸(naslo-6d0/vgqt/j00j,从 cmd/nasd(已退役,naslo-mht4)/storage_wiring.go 裁剪):
	// 归因/装载/纯判定/预留 over storage 域配额面,空台账=不限制(Core-only
	// 无配额登记面,闸是 vacuous 直通——语义不变,非缺席)。恢复与 sync 腿
	// 同批接线。
	quotaUsageWake := make(chan string, 16)
	wakeQuotaUsage := func(folderUID string) {
		select {
		case quotaUsageWake <- folderUID:
		default:
		}
	}
	installQuotaGates(db, wakeQuotaUsage)
	filesCfg := files.Config{
		Roots: storageRootsResolver{db: db},
		// 真实授权求值器是构造期硬要求(dv8 fail-open 修复:nil 不再默认
		// 放行),形状与 NewUploadService 的 Gateway/Sessions fail-closed
		// 先例一致。
		Authorizer: filesAuthorizer{db: db, creds: store},
		// 审计发射接缝(naslo-9v42,archtest 规则 (a)):files 域声明
		// TrashAuditEvent 与词表字面量,audit.AppendTx 作为注入实现在
		// audit_wiring.go——同事务形状与词汇校验留在 audit 域。
		Auditor: domainAuditEmitter{},
	}
	// fclones 优先引擎探测(naslo-8youc,裁决 naslo-0eo84):引擎选择是
	// 装配职责——候选 = contentd 可执行相邻目录(独立分发件形态)+ PATH;
	// 探测缺席 = builtin 引擎照常服务(分发软依赖,诚实能力事实)。
	// 探测到但 --version 预检失败 = 构造期 typed 拒:部署声明了引擎但它
	// 坏了,静默回退会把 engine 词形差异藏起来(诚实降级,纪律 5)。
	if fclonesPath := files.DetectFclones(executableDir()); fclonesPath != "" {
		filesCfg.FclonesPath = fclonesPath
	}
	filesSvc, err := files.NewService(db, filesCfg)
	if err != nil {
		return fail(fmt.Errorf("contentd: files batch service: %w", err))
	}
	// 可恢复传输面(naslo-d9x.4):staging 走目标 Storage 的保留命名空间,
	// 生产不注入任何 Hooks(那是 IO-001 测试缝)。
	uploadsSvc, err := files.NewUploadServiceOn(db, files.UploadConfig{
		Roots: storageRootsResolver{db: db}, Authorizer: filesAuthorizer{db: db, creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: upload service: %w", err))
	}
	bus = events.NewBus(events.BusOptions{})
	runner := operation.NewRunner(db, bus)
	publisher, err := api.NewBusPublisher(bus)
	if err != nil {
		return fail(err)
	}
	if err := filesSvc.RegisterKinds(runner); err != nil {
		return fail(fmt.Errorf("contentd: files kinds registration: %w", err))
	}
	// 批量回收站动词(naslo-7wqby,35lga 票B):kind files.trash.batch 与
	// 批 kind/清空 kind 同一 runner;注册方法在域 trash.go(与 RegisterKinds
	// 同一 runner 守卫)。
	if err := filesSvc.RegisterTrashBatchKind(runner); err != nil {
		return fail(fmt.Errorf("contentd: files trash batch kind registration: %w", err))
	}
	// 重复文件查找扫描 kind(naslo-wwap8):files.dupefind.scan 的 handler
	// 注册与批 kind 同一 runner。漏注册时 Submit 照常落 queued 行、claim
	// loop 无 handler 可派,行永远停在 queued 直到重启被 Reconcile 封
	// interrupted——桌面功能整体死在装配层,域测试自注册掩盖此断链。
	if err := filesSvc.RegisterDupefindKind(runner); err != nil {
		return fail(fmt.Errorf("contentd: files dupefind kind registration: %w", err))
	}
	archiveSvc, err := files.NewArchiveService(db, files.ArchiveConfig{
		Roots: storageRootsResolver{db: db}, Authorizer: filesAuthorizer{db: db, creds: store},
		SpoolRoot: filepath.Join(cfg.DataDir, "files-archive-spool"), Changed: publisher,
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: files archive service: %w", err))
	}
	if err := archiveSvc.RegisterKinds(runner); err != nil {
		return fail(fmt.Errorf("contentd: files archive kinds: %w", err))
	}
	appStreams := appstream.NewRegistry()
	// 登录失败审计缝(naslo-226):auth 是文件 store 域,不认识 *sql.Tx;
	// 同事务形状由本组合根的适配器闭合。
	store.SetLoginFailureAudit(loginFailureAuditor{db: db}.record)

	// 通知域(naslo-921):站内事实源无条件装配——列表面/未读计数/已读落
	// 账不依赖任何渠道;渠道按部署配置组装。push 渠道的解析缝后绑定
	// (nasd 同款晚绑定闭包,装配期同步完成)。
	var notifySvc *notify.Service
	pushResolver := deviceResolver(func(ctx context.Context, principal string) ([]notify.Device, error) {
		return notifySvc.ListDevices(ctx, principal)
	})
	pushRevoker := deviceRevoker(func(ctx context.Context, principal, id string) error {
		return notifySvc.DeregisterDevice(ctx, principal, id)
	})
	notifiers, err := notifyChannels(cfg.Notify, pushResolver, pushRevoker)
	if err != nil {
		return fail(err)
	}
	// Bus 接线(naslo-r7kf):通知站内记录落库后向 SSE 发 notify.changed 提
	// 示(载荷恒空,事实源仍是站内记录);§11.3 前台 SSE 裁决的生产落地。
	//
	// 管理类收件人角色门(naslo-rgaty,§11.3「管理告警默认仅面向管理员」
	// 强读法):角色证据与 servicealerts 的底线解析同一事实源——活跃且
	// 持有 admin 角色的主体。域不 import identity,角色观察链在本组合根
	// 闭合;读失败原样上抛(域按 fail-closed 处置,绝不当管理员投递)。
	notifySvc = notify.New(notify.Config{
		DB: db, Notifiers: notifiers, Bus: bus,
		RecipientIsAdmin: func(ctx context.Context, recipient string) (bool, error) {
			p, err := identity.GetPrincipal(ctx, db, recipient)
			if err != nil {
				if errs.Is(err, errs.CodeNotFound) {
					// 未知主体不是可证管理员(反枚举:不因 uid 形态放行)。
					return false, nil
				}
				return false, err
			}
			if p.State != identity.StateActive {
				return false, nil
			}
			role, ok, err := identity.PrincipalRole(ctx, db, recipient)
			if err != nil {
				return false, err
			}
			return ok && role == identity.RoleAdmin, nil
		},
	})
	notificationsAPI, err := api.NewNotificationService(api.NotificationDeps{
		Store:    notificationStoreAdapter{svc: notifySvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		// 显式重投管理动词(naslo-n6fcc):EXPIRED 记录唯一显式恢复路径,
		// 过 admin 角色门(逐次读角色,rules 面同款注入形状)。
		Requeue: notificationRequeueAdapter{svc: notifySvc},
		Authorize: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"notifications: requeue requires the admin role", "principal", uid)
			}
			return nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: notifications api: %w", err))
	}
	// 规则 CRUD 面(naslo-04v):注册表的传输半边。校验/铸造单点在域。
	rulesAPI, err := api.NewRulesService(api.RulesDeps{
		Store:    notificationRuleAdapter{svc: notifySvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		// naslo-pkod:部署级事件投递规则归 NAS Admin;当前角色逐次读。
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"notification rules: rule management requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: notification rules api: %w", err))
	}
	// 推送设备自助面(naslo-uty.10,§11.3):注册表本身无条件装配(与通知域
	// 同族:站内事实不依赖渠道配置)。
	pushDevicesAPI, err := api.NewPushDevicesService(api.PushDevicesDeps{
		Store:    pushDeviceStoreAdapter{svc: notifySvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: push devices api: %w", err))
	}

	// 备份引擎接线(naslo-1hp,lrj.2 交接顺序:NewService → RegisterKinds →
	// runner.Start → svc.Start)。会话资格腿(restic version + 系列锁)在装
	// 配期执行——配置了引擎但引擎不合格,启动即拒绝。
	var backupSvc *protection.Service
	var backupAPISvc *api.BackupService
	var snapshotSvc *api.SnapshotService
	var externalSvc *api.ExternalRepoService
	var discoveryAPISvc *api.ExternalBackupDiscoveryService
	var versionsAPISvc *api.VersionsService
	var overviewAPISvc *api.ProtectionOverviewService
	if cfg.Backup != nil {
		repo, err := restic.New(cfg.Backup.Repo)
		if err != nil {
			return fail(fmt.Errorf("contentd: backup repository session: %w", err))
		}
		if _, err := repo.LockVersion(context.Background()); err != nil {
			return fail(fmt.Errorf("contentd: backup engine qualification: %w", err))
		}
		backupSvc, err = protection.NewService(db, resticEngine{repo: repo}, protection.Config{})
		if err != nil {
			return fail(fmt.Errorf("contentd: protection service: %w", err))
		}
		// 恢复执行面的 Storage root 解析端口(naslo-o6gl;EnableRestoreRoots
		// 必须先于 RegisterKinds——域接线纪律)。
		if err := backupSvc.EnableRestoreRoots(restoreRootResolver{db: db}); err != nil {
			return fail(fmt.Errorf("contentd: restore root resolver wiring: %w", err))
		}
		// RESTORE_DRILL 的 scratch 根(naslo-ty9o;EnableDrillScratch 必须
		// 先于 RegisterKinds——域接线纪律)。
		if err := backupSvc.EnableDrillScratch(scratchRoot); err != nil {
			return fail(fmt.Errorf("contentd: drill scratch wiring: %w", err))
		}
		// Snapshot 产品面接入(naslo-dpt.1;EnableSnapshots 必须先于
		// RegisterKinds——域接线纪律)。快照引擎(naslo-d3z.9):Btrfs
		// subvolume 只读快照,第二真引擎(dpt.1 端口;ZFS 归 0t4.3)。
		if err := backupSvc.EnableSnapshots(newBtrfsSnapshotEngine(db)); err != nil {
			return fail(fmt.Errorf("contentd: snapshot engine wiring: %w", err))
		}
		// 备份一致性读视图(naslo-dpt.8,§8.1)。
		if err := backupSvc.EnableCaptureViews(newBackupViewResolver(db)); err != nil {
			return fail(fmt.Errorf("contentd: backup view resolver wiring: %w", err))
		}
		// 外部仓库登记面接入(naslo-dpt.4;EnableExternalRepos 与
		// EnableSnapshots 同款域接线纪律)。密封腿复用 identity master key
		// (media 装配同词 LoadOrCreateMasterKey,O_EXCL 幂等)。
		externalMK, err := identity.LoadOrCreateMasterKey(
			filepath.Join(cfg.DataDir, identity.MasterKeyFileName))
		if err != nil {
			return fail(fmt.Errorf("contentd: external repo sealing key: %w", err))
		}
		if err := backupSvc.EnableExternalRepos(
			externalResticEngine{},
			externalSealer{db: db, mk: externalMK},
			protection.NewSQLiteExternalRepoStore(db, externalRepoAuditAdapter{})); err != nil {
			return fail(fmt.Errorf("contentd: external repo wiring: %w", err))
		}
		// 外部备份发现面接线(naslo-qipo):四条生产通道(backupscan,零 spawn
		// 零写入零词形判定)一次注入;缺席 = 不调用(域面对一切动词答 typed
		// EXTERNAL_DISCOVERY_NOT_WIRED,fail-closed,不以 nil 通道集表达)。
		cronSystem, cronUser := backupscan.DefaultCrontabLocations()
		if err := backupSvc.EnableExternalDiscovery([]protection.DiscoverySource{
			backupscan.SystemdTimerUnits(backupscan.DefaultSystemdTimerDirs()...),
			backupscan.Crontabs(cronSystem, cronUser),
			backupscan.ScriptFiles(backupscan.DefaultScriptPaths()...),
			backupscan.RcloneConfig(),
		}); err != nil {
			return fail(fmt.Errorf("contentd: external discovery wiring: %w", err))
		}
		// 官方应用编排面接入(naslo-6tvn,§8.1):应用源任务的停写/导出经生
		// 产适配器落地(appsource_wiring.go 组合既有面;apps 表在 Core-only
		// 部署为空——登记面缺席,查询如实空)。
		appSource, err := newAppSourceAssembly(db, cfg.DataDir,
			filepath.Join(cfg.DataDir, AppsComposeDirName), version)
		if err != nil {
			return fail(err)
		}
		if err := backupSvc.EnableAppSources(appSource); err != nil {
			return fail(fmt.Errorf("contentd: app source wiring: %w", err))
		}
		if err := backupSvc.RegisterKinds(runner); err != nil {
			return fail(fmt.Errorf("contentd: protection kinds registration: %w", err))
		}
		// 备份传输面(naslo-z2g,lrz 契约):restore/verify 提交的 (principal,
		// key) record-and-replay 账本在装配;逐请求授权门复用
		// filesAuthorizer(backupAuthorizerGate,构造期 fail-closed)。
		backupAPISvc, err = api.NewBackupService(api.BackupDeps{
			Surface:  backupSurface{db: db, svc: backupSvc, ledger: newBackupSubmitLedger()},
			Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
			Authorizer: backupAuthorizerGate{
				auth: filesAuthorizer{db: db, creds: store},
				db:   db,
			},
			// naslo-y6b1/sfqdy:备份面管理动词(手动运行、孤儿回收、GC
			// 重提交)的 admin 角色门(§2.4——备份任务是部署级事实,手动
			// 运行投入 admin 登记的仓库凭据与捕获根,删除动词授权同一部署
			// 仓库;与 sync 任务写面同一 RBAC 事实)。
			AdminAuthorize: func(p api.SessionPrincipal) error {
				role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
				if err != nil {
					return err
				}
				if !ok || role != identity.RoleAdmin {
					return errs.E(errs.CodePermissionDenied,
						"backup: task manual run requires the admin role", "principal", p.UID)
				}
				return nil
			},
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: backup api: %w", err))
		}
		// 快照产品传输面(naslo-dpt.1;授权门裁决见 snapshot_wiring.go)。
		snapshotGate := snapshotAuthorizerGate{
			auth: filesAuthorizer{db: db, creds: store},
			db:   db,
		}
		snapshotSvc, err = api.NewSnapshotService(api.SnapshotDeps{
			Surface:    snapshotSurface{db: db, svc: backupSvc, ledger: newSnapshotLedger(), authorizer: snapshotGate},
			Sessions:   sessionResolverAdapter{Sessions: sessions, Creds: store},
			Authorizer: snapshotGate,
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: snapshot api: %w", err))
		}
		// 外部仓库传输面(naslo-dpt.4 挂载票;登记簿生命周期管理角色门 =
		// admin 角色,恢复目标另过 files.write 与 Storage 根解析)。
		externalSnapshotGate := externalSnapshotAuthorizerGate{
			auth: filesAuthorizer{db: db, creds: store}, db: db, svc: backupSvc,
		}
		externalSvc, err = api.NewExternalRepoService(api.ExternalRepoDeps{
			Surface:                    externalSurface{svc: backupSvc, ledger: newExternalLedger(), operations: operation.NewStore(db)},
			Sessions:                   sessionResolverAdapter{Sessions: sessions, Creds: store},
			AuthorizeRestoreTarget:     externalRestoreAuthorizerGate{auth: filesAuthorizer{db: db, creds: store}, db: db}.AuthorizeRestoreTarget,
			AuthorizeSnapshotRead:      externalSnapshotGate.AuthorizeSnapshotRead,
			AuthorizeSnapshotPathsRead: externalSnapshotGate.AuthorizeSnapshotPathsRead,
			Authorize: func(p api.SessionPrincipal) error {
				role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
				if err != nil {
					return err
				}
				if !ok || role != identity.RoleAdmin {
					return errs.E(errs.CodePermissionDenied,
						"external repos: repository registration requires the admin role", "principal", p.UID)
				}
				return nil
			},
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: external repos api: %w", err))
		}
		// 外部备份发现/导入传输面(naslo-qipo):适配器在
		// externaldiscoverywiring.go。管理角色门 = admin 角色。
		discoveryAPISvc, err = api.NewExternalBackupDiscoveryService(api.ExternalBackupDiscoveryDeps{
			Surface:  externalDiscoverySurface{svc: backupSvc},
			Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
			Authorize: func(p api.SessionPrincipal) error {
				role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
				if err != nil {
					return err
				}
				if !ok || role != identity.RoleAdmin {
					return errs.E(errs.CodePermissionDenied,
						"external discovery: host backup inventory requires the admin role", "principal", p.UID)
				}
				return nil
			},
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: external discovery api: %w", err))
		}
		// 文件历史统一传输面(naslo-dpt.2):对象寻址/提交幂等账本在装配
		// (versions_wiring.go);目标位授权门复用 filesAuthorizer 写词汇判定
		// 链(§6.3「其他已授权位置」,两目标位同过一门不旁路),缺席即构造
		// 拒绝(fail-closed)。
		versionsAPISvc, err = api.NewVersionsService(api.VersionsDeps{
			Surface: versionsSurface{
				db: db, svc: backupSvc, ledger: newVersionsLedger(),
			},
			Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
			RestoreAuthorizer: versionsRestoreAuthorizerGate{
				auth: filesAuthorizer{db: db, creds: store},
				db:   db,
			},
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: versions api: %w", err))
		}
		// 四分区聚合传输面(naslo-dpt.3,§8.1):纯读聚合,无幂等账本。
		overviewAPISvc, err = api.NewProtectionOverviewService(api.ProtectionOverviewDeps{
			Surface: overviewSurface{
				db: db, svc: backupSvc,
				syncJobs: overviewSyncJobs{db: db},
				taskRead: &backupAuthorizerGate{auth: filesAuthorizer{db: db, creds: store}, db: db},
			},
			Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: protection overview api: %w", err))
		}
	}

	// 健康缓存(naslo-uty.1 形状,naslo-1hp 接生命周期):真实 /proc、/sys
	// 源;UPS 观察通道在 Core 保持缺席(naslo-d6cch 装配裁决)——UPS 观察
	// 与安全关机归 Manager(§1.1:「系统管理可由外部工具替代」/管理面拥有
	// 系统观察与告警判定权),Manager 侧的 HealthSource 已接 NUT 观察源并
	// 装配电源守护;Core 不注册 system.power.* 命令类(内容面无宿主关停
	// 能力),单独接一个只读观察者只会复制归属、不产生任何动作面。因此
	// Core 的 /api/v1/status 的 ups 轴仍按既有缺席语义如实省略(nil =
	// 未配置观察源,合法缺席),管理面的同一轴经 /api/v1/manager/status
	// 由 Manager 提供。
	//
	// 落库历史(uty.1 metric_samples 面,§10 轻量短期历史)随 HealthSource
	// 骑同一节律,读侧 historyReader 经域 ListHistory(重启不丢)。Core 不含
	// 磁盘观察缓存(smartctl 经 helper,缺席——statusReader 按缺席语义如实
	// 呈现)。
	healthStore := system.NewSampleStore(db, system.DefaultRetentionPolicy())
	healthSource := system.NewHealthSource(system.NewCollector(system.Sources{}), nil)
	healthSource.Store = healthStore
	healthCache := system.NewHealthCache(healthSource, observe.Config{}, nil)

	// 登录面(naslo-z2g,aja 交接):三薄适配器 + 持久化限流器(nasd 同形;
	// naslo-hm4.2 第二因子判定与异常登录告警缝;naslo-bnw limiter 共享;
	// naslo-8rqx 登录响应 role 投影)。
	principalAdminRole := func(ctx context.Context, uid string) (bool, error) {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return false, err
		}
		return ok && role == identity.RoleAdmin, nil
	}
	loginLimiter := auth.NewPersistentLoginLimiter(
		filepath.Join(cfg.DataDir, LoginLimiterFileName))
	loginSvc, err := api.NewLoginService(api.LoginDeps{
		Credentials: passwordAuthenticatorAdapter{Store: store},
		Sessions:    sessionIssuerAdapter{Sessions: sessions},
		Limiter:     loginLimiterAdapter{Limiter: loginLimiter},
		AdminRole:   principalAdminRole,
		Factors:     totpJudgeAdapter{store: store},
		// 登录告警走管理员底线兜底(naslo-s1ynj 件3):零通知规则时『失败后
		// 成功登录』的口令穷举信号改投活跃管理员的站内行,不再只留日志。
		Alerts: newLoginAlertSink(loginAlertFloorPublisher(notifySvc, db)),
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: login api: %w", err))
	}

	// passkey 面(naslo-bnw,§12):同一 store 的 WebAuthn 动词面。RP 事实
	// (cfg.WebAuthn)是部署配置:nil = 面不挂载(诚实缺席)。face 获取先于
	// reauth/totp/passkey 服务(naslo-zhop 依赖顺序)。
	var passkeyFace *auth.PasskeyFace
	var reauthPasskeys api.PasskeyLoginVerifier
	if cfg.WebAuthn != nil {
		pkFace, err := store.PasskeyFace(auth.PasskeyConfig{
			RPID:          cfg.WebAuthn.RPID,
			RPDisplayName: "Naslo",
			RPOrigins:     cfg.WebAuthn.Origins,
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: webauthn rp config: %w", err))
		}
		passkeyFace = pkFace
		reauthPasskeys = passkeyLoginAdapter{Face: pkFace}
	}

	identityAdminAuthorize := func(ctx context.Context, uid string) error {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return err
		}
		if !ok || role != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied,
				"identity: sensitive management requires the admin role", "principal", uid)
		}
		return nil
	}
	// 重新认证面(naslo-j5ko + naslo-zhop):口令/管理 passkey 两腿签发五分
	// 钟单次票。CoordinationSessions(naslo-xhaq):协调验票面
	// (/api/v1/service/identity import)的「票绑 actor 活会话」腿——票经
	// 请求体跨进程回 Core 对账时,会话只能按台账行的持久哈希判定存续与
	// 属主,原始会话凭据永不出 Core。
	reauthSvc, err := api.NewReauthService(api.ReauthDeps{
		Ledger:               reauthTicketLedgerAdapter{Store: store},
		Sessions:             sessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize:            identityAdminAuthorize,
		Passwords:            passwordAuthenticatorAdapter{Store: store},
		Factors:              totpJudgeAdapter{store: store},
		Passkeys:             reauthPasskeys,
		Limiter:              loginLimiterAdapter{Limiter: loginLimiter},
		TokenHash:            auth.TokenHashHex,
		CoordinationSessions: reauthCoordinationSessionsAdapter{Sessions: sessions},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: reauthentication api: %w", err))
	}

	// TOTP 管理面(naslo-hm4.2,§12):绑定/确认/解除三端点。构造期强制
	// Judge(工程纪律 7:能 enroll 必有登录判定面)与 Reauth(naslo-zhop)。
	totpSvc, err := api.NewTOTPService(api.TOTPDeps{
		Manager:  totpManagerAdapter{store: store},
		Judge:    totpJudgeAdapter{store: store},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Reauth:   reauthSvc,
		Status:   totpStatusAdapter{store: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: totp api: %w", err))
	}

	var passkeySvc *api.PasskeyService
	if cfg.WebAuthn != nil {
		passkeySvc, err = api.NewPasskeyService(api.PasskeyDeps{
			Manager:   passkeyManagerAdapter{Face: passkeyFace},
			Login:     passkeyLoginAdapter{Face: passkeyFace},
			Sessions:  sessionResolverAdapter{Sessions: sessions, Creds: store},
			Issuer:    sessionIssuerAdapter{Sessions: sessions},
			Limiter:   loginLimiterAdapter{Limiter: loginLimiter},
			Alerts:    newLoginAlertSink(loginAlertFloorPublisher(notifySvc, db)),
			AdminRole: principalAdminRole, // naslo-8rqx:登录响应 role 投影
			Reauth:    reauthSvc,
		})
		if err != nil {
			return fail(fmt.Errorf("contentd: passkey api: %w", err))
		}
		log.Printf("contentd assembly: passkey surface mounted (rpid=%s, origins=%d)",
			cfg.WebAuthn.RPID, len(cfg.WebAuthn.Origins))
	}

	// Operation 读/取消面(naslo-z2g,naslo-can 契约;属主鉴别 naslo-gzhd:
	// Admin 全量、普通会话只见/只能取消自身提交行)。行事实源(operation
	// Store)同时供给批终态逐项证据观察(naslo-nro6f),单一事实源。
	opStore := operation.NewStore(db)
	operationsSvc, err := api.NewOperationsService(api.OperationsDeps{
		Surface: operationsSurface{
			store:  opStore,
			runner: runner,
			ledger: newCancelLedger(),
		},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Admin: func(ctx context.Context, uid string) (bool, error) {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return false, err
			}
			return ok && role == identity.RoleAdmin, nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: operations api: %w", err))
	}

	// 批终态变更提示(naslo-nro6f):runner 的 operation.changed 终态迁移
	// → file_op_items 逐项证据 → 受影响目录去重后逐目录 files.changed
	// (DONE/UNRESOLVED 项;全败无帧;purge 不发)。Run 在 Start 的循环组
	// 启动——终态发布在框架侧,观察者在自有 goroutine 消费,不占总线锁。
	batchEvents, err := api.NewFilesBatchChangeNotifier(api.FilesBatchChangeDeps{
		Bus: bus, Events: publisher,
		Evidence: filesBatchEventEvidence{svc: filesSvc, store: opStore},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: files batch change notifier: %w", err))
	}

	// 回收站面(naslo-z2g,d9x.6 TrashSurface):域入口的调用点装配;purge
	// 提交幂等由 operation.Store.Create 的既有账本兑现。Events 是
	// submit(源目录)/restore(目标目录)生效后的变更提示缝(naslo-nro6f)。
	trashSvc, err := api.NewTrashService(api.TrashDeps{
		Surface:  trashSurface{svc: filesSvc, runner: runner, db: db},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Events:   publisher,
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"trash: purge requires the admin role", "principal", p.UID)
			}
			return nil
		},
		PolicyAuthorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"trash: trash policy management requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: trash api: %w", err))
	}

	// 重复文件查找面(naslo-z5cpk,可选工具形态):域 dupefind 扫描的调用
	// 点装配;提交幂等由 operation.Store.Create 的既有账本兑现。roots 枚举
	// 与 files 读面同一事实源(storageRootsSource,EffectiveStorageRW 投影
	// ——逐主体过滤是装配职责);操作行观察/取消走既有 operations 面,
	// 零新增。
	dupefindSvc, err := api.NewDupefindService(api.DupefindDeps{
		Surface:     dupefindSurface{svc: filesSvc},
		RootsSource: storageRootsSource{db: db},
		Sessions:    sessionResolverAdapter{Sessions: sessions, Creds: store},
		Admin: func(ctx context.Context, uid string) (bool, error) {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return false, err
			}
			return ok && role == identity.RoleAdmin, nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: dupefind api: %w", err))
	}

	// files 读面(naslo-z2g,226 交接;naslo-oivm.2 重锚):gateway 改 Storage
	// 直寻——rootId(spc-*)逐请求 GetBinding → OpenRoot(绑定路径,
	// O_NOFOLLOW+fstat 钉扎);客户端根列表来自 roots 枚举面
	// (storageRootsSource,EffectiveStorageRW 投影)。预览/缩略图竖切
	// (naslo-d9x.8)——域引擎(content 域,资源上限走域缺省)。
	previewEngine, err := newPreviewEngine()
	if err != nil {
		return fail(fmt.Errorf("contentd: preview engine: %w", err))
	}
	// 归档解压写面(naslo-d9x.9,§6.2;oivm.3 重锚):归档源与目标目录分别
	// 归因 Storage(spc-*)各自判权,staging 落目标 Storage 保留段。
	extractSvc, err := files.NewExtractService(storageRootsResolver{db: db},
		filesAuthorizer{db: db, creds: store},
		files.ExtractConfig{})
	if err != nil {
		return fail(fmt.Errorf("contentd: files extract service: %w", err))
	}
	// ONLYOFFICE DS 集成装配(naslo-wsgw7):独立部署实例的连接/编辑
	// 会话事实源(实例行 + 密封密钥;officeconnect.go)。能力报告的
	// office 轴从同一事实源投影。
	ooSvc, err := newOnlyOfficeAssembly(db, cfg.DataDir)
	if err != nil {
		return fail(fmt.Errorf("contentd: onlyoffice assembly: %w", err))
	}
	filesReadSvc, err := api.NewFilesService(api.FilesDeps{
		Gateway:        storageRootsGateway{db: db},
		Sessions:       sessionResolverAdapter{Sessions: sessions, Creds: store},
		RootsSource:    storageRootsSource{db: db},
		TokenKeyFile:   tokenKeyFile,
		Preview:        previewSurface{engine: previewEngine},
		ReadAuthorizer: filesReadAuthorizer{db: db, creds: store},
		ExtractGateway: filesExtractGatewayAdapter{svc: extractSvc},
		ArchiveGateway: filesArchiveGatewayAdapter{svc: archiveSvc},
		// naslo-tijz 写面:同步单对象动词 + 批操作(已受理的异步 Operation)。
		// 与读面共用同一 files.Service(同一套锚定原语/授权端口/operation
		// runner 注册),不建第二套文件引擎。Events 是同步写动词生效后的
		// 变更提示缝(naslo-nro6f;批终态帧走 batchEvents 观察者,同一
		// publisher 实现)。
		WriteGateway: filesWriteGatewayAdapter{svc: filesSvc},
		BatchGateway: filesBatchGatewayAdapter{svc: filesSvc},
		Events:       publisher,
		Streams:      appStreams, TokenHash: auth.TokenHashHex,
		OfficeCaps: officeCapsSurface{svc: ooSvc},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: files read api: %w", err))
	}

	// ONLYOFFICE 编辑会话面(naslo-wsgw7):DS 拿不到浏览器会话,凭据
	// 是会话签发的 ofc1 令牌 + DS 侧共享密钥 JWT(office.go);写授权门
	// 用 filesAuthorizer 的全词表(files.write 在词表内),读门沿用
	// files.read 判定链。
	officeSvc, err := api.NewOfficeService(api.OfficeDeps{
		Gateway:         storageRootsGateway{db: db},
		Sessions:        sessionResolverAdapter{Sessions: sessions, Creds: store},
		RootsSource:     storageRootsSource{db: db},
		ReadAuthorizer:  filesReadAuthorizer{db: db, creds: store},
		WriteAuthorizer: filesAuthorizer{db: db, creds: store},
		WriteGateway:    filesWriteGatewayAdapter{svc: filesSvc},
		Engine:          officeEngineSurface{svc: ooSvc},
		TokenKeyFile:    tokenKeyFile,
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: office api: %w", err))
	}

	// 传输面(naslo-z2g,d9x 契约):域 upload 服务之上的网关 + 总线发布器。
	uploadsRouter, err := api.NewUploadsRouter(api.UploadDeps{
		Gateway:  uploadGatewayAdapter{Svc: uploadsSvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Events:   publisher,
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: uploads router: %w", err))
	}

	// SSE 出口(naslo-53j.3 接线;naslo-gu7l 求值位置拆腿;naslo-g9yb 会话
	// 存续复验缝):files.changed 流只投递 TopicFiles 通道;逐主体可见性门
	// (naslo-x61j)经 EffectiveStorageRW 求值。
	eventsSvc, err := api.NewEventsService(api.EventsDeps{
		Bus:          bus,
		Sessions:     sessionResolverAdapter{Sessions: sessions, Creds: store},
		TokenHash:    auth.TokenHashHex,
		SessionProbe: sseSessionProbe(sessions),
		StorageCoverage: func(ctx context.Context, principal string) (map[string]struct{}, error) {
			return storage.EffectiveStorageRW(ctx, db, principal)
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: events api: %w", err))
	}
	// 会话撤销拆流(architecture.md §7):撤销后旧流收到 RESYNC+关闭。
	sessions.OnRevoke(func(principalUID, tokenHash string) {
		if tokenHash == "" {
			eventsSvc.ClosePrincipalStreams(principalUID)
			return
		}
		eventsSvc.CloseSession(tokenHash)
	})

	// 状态读面(naslo-0t4.2 接线):健康缓存之上的三态投影(Peek 的
	// Known=false 是 Unknown,不是错误,也绝不化妆成健康)。Core 无磁盘观
	// 察缓存——磁盘轴按缺席语义如实呈现(statusReader 的 Core 适配)。
	statusSvc, err := api.NewStatusService(api.StatusDeps{
		Reader:   statusReader{health: healthCache},
		History:  historyReader{db: db},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: status api: %w", err))
	}

	// 构建信息读面(naslo-jaq):version 的同一事实接到 API——单一出处
	// (cmd/contentd 的 version 常量),诚实边界「版本=构建信息」见
	// api/build.go 文件头。
	buildSvc, err := api.NewBuildService(api.BuildDeps{
		Version:   version,
		GoVersion: runtime.Version(),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		Sessions:  sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: build api: %w", err))
	}

	// 宿主主机名读面(naslo-jaq):域 ObserveHostname 之上的两态投影。
	hostSvc, err := api.NewHostService(api.HostDeps{
		Reader:   hostReader{},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: host api: %w", err))
	}

	// 渠道枚举读面(naslo-jaq):notify.Service 渠道注册表的只读读回。
	channelsSvc, err := api.NewNotificationChannelsService(api.NotificationChannelsDeps{
		Registry: notificationChannelAdapter{svc: notifySvc},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: notification channels api: %w", err))
	}

	// 用户/组管理面(naslo-hm4.6,§6.1;删除面 naslo-zgx.1):列表/创建/
	// 角色授予/停用启用/凭据建立 + 组 CRUD。
	//
	// PROTOCOL 供给腿(naslo-7i4z,servicecredentials.go):split 部署
	// (cfg.Manager 在场)注入出射编排适配器——passdb 宿主效应经出射客
	// 户端委派 Manager 的 SMB 账号服务面,供给事实/主体/Unix 绑定归本
	// 库,编排三态与出射安全设计见该文件头。Core-only 部署(Manager 接
	// 线缺席)保持 nil:api 面对 PROTOCOL 动作 typed 拒绝「no configured
	// protocol supply surface」——诚实缺席(没有 Manager 的部署没有
	// passdb 执行体,供给面不存在,fail-closed)。数字 ID 分配器同裁决:
	// 分配器状态归本库(naslo-ecg1 的单调历史),宿主占用证明是 split
	// 部署的 Manager 委派腿。
	var asm *Assembly
	var protocolSurface api.ProtocolAccountAdminSurface
	identityAllocator, err := identity.NewAllocator(context.Background(), db, identity.AllocatorConfig{
		Reserved: []identity.IDRange{{Low: 0, High: 999}},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: identity numeric allocator: %w", err))
	}
	if cfg.Manager != nil {
		protocolSurface = managerProtocolAccounts{
			db:        db,
			allocator: identityAllocator,
			manager:   &managerSMBAccounts{wiring: cfg.Manager},
		}
	}
	identityAdminSvc, err := api.NewIdentityAdminService(api.IdentityAdminDeps{
		Surface: identityAdminLifecycleAdapter{
			UserAdminAdapter: assembly.UserAdminAdapter{DB: db},
			loadAssembly:     func() *Assembly { return asm },
		},
		Protocol:    protocolSurface,
		Credentials: assembly.CredentialAdminAdapter{Store: store},
		Sessions:    sessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize:   identityAdminAuthorize,
		Reauth:      reauthSvc,
		Audit:       assembly.IdentityAuditAdapter{DB: db},
		// 纯 IP 限流键管理清账(naslo-uig20):与登录面同一 limiter 实例闭合。
		LoginLimitClear: loginLimiterAdapter{Limiter: loginLimiter},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: identity admin api: %w", err))
	}

	// sync 面(naslo-z2g,4lo/d2j 交接;naslo-v6y 生产恒装配 syncsftp leg)。
	syncEndpointStore := domainsync.NewEndpointStore(db)
	syncSealerWired := syncSealer{db: db, mk: authMK}
	syncLoaded, err := syncEndpointStore.ListEndpoints(context.Background())
	if err != nil {
		return fail(fmt.Errorf("contentd: sync endpoint registry: %w", err))
	}
	syncRegistry := newSyncEndpointRegistry(syncLoaded)
	// syncsftp 读窗的 scratch 根(naslo-ty9o):transport 构造注入。leg 的
	// db 是本机端点分支的绑定解析源(naslo-bfvli A 半),scratch 只被 SFTP
	// 分支消费(本机适配器的读窗是一个已打开 fd,无 scratch 需求,见
	// providers/syncfslocal 包 doc)。
	syncScratchLeg := syncTransportLeg{db: db, reg: syncRegistry, sealer: syncSealerWired, scratch: scratchRoot}
	var transport domainsync.SyncTransport = syncScratchLeg
	if cfg.Sync != nil && cfg.Sync.Transport != nil {
		transport = cfg.Sync.Transport
	}
	syncEngine := domainsync.NewEngine(domainsync.EngineDeps{DB: db, Transport: transport})
	// naslo-y6b1:手动 Run Now 走公共 operation runner(sync.run kind,
	// RecoveryResume)——与调度器 pollJob 共用同一引擎、同一全局 worker
	// slot 与同一单 run 卫兵,手动与定时触发互斥由域保证。
	if err := syncEngine.RegisterKinds(runner); err != nil {
		return fail(fmt.Errorf("contentd: sync run kinds: %w", err))
	}
	var syncPoll time.Duration
	if cfg.Sync != nil {
		syncPoll = cfg.Sync.Poll
	}
	syncSched, err := domainsync.NewScheduler(db, syncEngine, domainsync.SchedulerConfig{PollInterval: syncPoll})
	if err != nil {
		return fail(fmt.Errorf("contentd: sync scheduler: %w", err))
	}
	syncSvc, err := api.NewSyncService(api.SyncDeps{
		// db 是读面主体可见性过滤的判定材料源(naslo-awqh,
		// EffectiveStorageRW 求值,surfaces.go)。
		Surface: syncSurface{
			store:  domainsync.NewStore(db),
			engine: syncEngine,
			db:     db,
		},
		// 任务写面管理角色门 = admin 角色(naslo-7pn)。
		TaskAuthorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"sync: sync task management requires the admin role", "principal", p.UID)
			}
			return nil
		},
		// 重接纳路由挂载(naslo-jbx 项13,naslo-zyi 接线)。
		Rebaseline: syncRebaselineSurface{engine: syncEngine},
		// 端点管理面(naslo-v6y,syncwiring.go):登记簿 CRUD + 能力三态查询。
		Endpoints: syncEndpointsSurface{
			store:    syncEndpointStore,
			registry: syncRegistry,
			leg:      syncScratchLeg,
		},
		EndpointAuthorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"sync: endpoint registration requires the admin role", "principal", p.UID)
			}
			return nil
		},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: sync api: %w", err))
	}

	// 内容索引/全文搜索面(naslo-d9x.7 接线):content_wiring.go。
	searchSvc, contentSvc, err := newContentAssembly(db, viewRoot, sessions, store)
	if err != nil {
		return fail(fmt.Errorf("contentd: content search api: %w", err))
	}

	// 在途应用流注册表(naslo-hy2a)与 Media/Photos 两条产品面
	// (naslo-6xx.6/6xx.5.1;naslo-6xx.16 供给装饰器,integration_sessions.go)。
	mediaSvc, mediaIntegration, err := mountMediaAssembly(db, cfg.DataDir,
		filepath.Join(cfg.DataDir, AppsComposeDirName), version,
		sessions, store, appStreams)
	if err != nil {
		return fail(fmt.Errorf("contentd: media api: %w", err))
	}

	// Photos 产品面(naslo-6xx.5.1,§6.15):写面 invalidation 用进程 SSE 总线。
	photosPublisher, err := api.NewBusPhotosChangedPublisher(bus)
	if err != nil {
		return fail(fmt.Errorf("contentd: photos event publisher: %w", err))
	}
	photosSvc, photosIntegration, err := mountPhotosAssembly(db, cfg.DataDir,
		filepath.Join(cfg.DataDir, AppsComposeDirName), sessions, store, appStreams, photosPublisher)
	if err != nil {
		return fail(fmt.Errorf("contentd: photos api: %w", err))
	}

	// 官方集成外部实例连接面(naslo-l52m,README §4.1 路径 a):连接用户
	// 已运行实例(不经 Manager、不初始化),admin 门 + 形状门;域动词在两个
	// 集成包内(ConnectExternalInstance),装配投影在
	// integrationsconnect.go。与 Manager 编排的托管安装面
	// (/api/v1/apps/official/{kind}/install)是两条产品路径,互不隐含。
	officialConnectSvc, err := newOfficialConnectService(mediaIntegration, photosIntegration, ooSvc,
		sessionResolverAdapter{Sessions: sessions, Creds: store}, db)
	if err != nil {
		return fail(fmt.Errorf("contentd: official integrations connect api: %w", err))
	}

	// 集成会话撤销级联(naslo-6xx.16):naslo session 撤销 → 对 jellyfin/
	// immich 各自撤销对应后端 session。第二观察者是 I/O 传播,异步执行不
	// 阻塞撤销路径;集成未装配 = 不可能有该后端的会话,按缺席跳过。
	sessions.OnRevoke(func(principalUID, tokenHash string) {
		go func() {
			if mediaIntegration != nil {
				revokeJellyfinBackendSessions(db, mediaIntegration, principalUID, tokenHash)
			}
			if photosIntegration != nil {
				revokeImmichBackendSessions(db, photosIntegration, principalUID, tokenHash)
			}
		}()
	})
	// 在途应用流撤销联动(naslo-hy2a;§7 的第三条腿,与 SSE 关流同款同步
	// 零 I/O)。
	sessions.OnRevoke(streamRevocationObserver(appStreams))

	// capabilities 面(naslo-ujzr):模块清单的诚实投影——构造器注入依赖
	// 事实(各面是否在场),运行时轴(media/photos 上游已登记)经逐请求
	// 探针读集成登记簿,不猜。
	jfStore := jellyfinint.NewStore(db)
	imStore := immichint.NewStore(db)
	probeUpstream := func(list func(ctx context.Context) (int, error)) func(ctx context.Context) (bool, error) {
		return func(ctx context.Context) (bool, error) {
			n, err := list(ctx)
			return n > 0, err
		}
	}
	// manager 模块接线(naslo-cztn Phase 2):installed/enabled = 部署配置
	// 在场(-manager-url + token);available = /healthz 短 TTL 探活(探测
	// 失败折成 false,不炸整份清单——见 managerHealthProbe 的语义注释);
	// permitted = admin(AdminOnly, capabilities 面按主体角色求值)。
	var managerProbe *managerHealthProbe
	managerFact := api.CapabilityReaderFact{Installed: false, Enabled: false, Available: false, AdminOnly: true}
	if cfg.Manager != nil {
		managerProbe = newManagerHealthProbe(cfg.Manager)
		managerFact = api.CapabilityReaderFact{
			Installed: true, Enabled: true,
			ProbeAvailable: managerProbe.probeAvailable, AdminOnly: true,
		}
	}
	capabilitiesSvc, err := api.NewCapabilitiesService(api.CapabilitiesDeps{
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Facts: api.CapabilitiesFacts{
			"files":           {Installed: true, Enabled: true, Available: true},
			"photos":          {Installed: true, Enabled: true, ProbeAvailable: probeUpstream(func(ctx context.Context) (int, error) { rows, err := imStore.ListInstances(ctx); return len(rows), err })},
			"media":           {Installed: true, Enabled: true, ProbeAvailable: probeUpstream(func(ctx context.Context) (int, error) { rows, err := jfStore.ListInstances(ctx); return len(rows), err })},
			"sync":            {Installed: true, Enabled: true, Available: true},
			"backup":          {Installed: backupSvc != nil, Enabled: backupSvc != nil, Available: backupSvc != nil},
			"snapshots":       {Installed: backupSvc != nil, Enabled: backupSvc != nil, Available: backupSvc != nil},
			"external-backup": {Installed: backupSvc != nil, Enabled: backupSvc != nil, Available: backupSvc != nil},
			"search":          {Installed: true, Enabled: true, Available: true},
			"notify":          {Installed: true, Enabled: true, Available: len(notifySvc.Channels()) > 0},
			"manager":         managerFact,
		},
		Admin: func(ctx context.Context, uid string) (bool, error) {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return false, err
			}
			return ok && role == identity.RoleAdmin, nil
		},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: capabilities api: %w", err))
	}

	// root registry 面(naslo-ujzr):目录资源登记(admin 门 + 审计),写入
	// 走 storage 域函数(CreateSpace/AdoptSpace/SetStorageGrant/
	// DeleteStorageGrant/ReleaseSpace,零裸 SQL)。
	rootsSvc, err := api.NewRootsService(api.RootsDeps{
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"roots: directory registration requires the admin role", "principal", p.UID)
			}
			return nil
		},
		Surface: assembly.RootRegistrySurface{DB: db},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: roots api: %w", err))
	}

	// 共享目录事实面(naslo-cztn Phase 2,补 Phase 1 缺口):内容索引/
	// 搜索策略面依赖 shared_folders 行;Core-only 部署没有存储导入/共享协
	// 议面,本面是 folder 行的创建/列表/更新/删除入口(sharing 域函数,见
	// assembly/folders.go——naslo-rmmf 起与 harness 共用的同一投影)。
	// manager 接线随行注入(naslo-nqzj):split 部署的删除路径经它做
	// Manager 台账跨库预检,nil = Core-only(预检腿缺席——无 Manager 即无
	// 台账可查)。
	foldersSvc, err := api.NewRootsFoldersService(api.RootsFoldersDeps{
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"folders: shared folder management requires the admin role", "principal", p.UID)
			}
			return nil
		},
		Surface: assembly.RootFoldersSurface{DB: db, Manager: managerLedgerRefOf(cfg.Manager)},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: root folders api: %w", err))
	}

	logoutSvc, err := api.NewLogoutService(api.LogoutDeps{
		Sessions: sessionRevokerAdapter{Sessions: sessions},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: logout api: %w", err))
	}
	accountSessionsSvc, err := api.NewAccountSessionsService(api.AccountSessionsDeps{
		Sessions:  sessionResolverAdapter{Sessions: sessions, Creds: store},
		Manager:   accountSessionManagerAdapter{sessions: sessions},
		Audit:     sessionRevocationAuditor{db: db},
		TokenHash: auth.TokenHashHex,
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: account sessions api: %w", err))
	}
	// 用户偏好自助面(naslo-6sw6)。
	accountPrefsSvc, err := api.NewAccountPrefsService(api.AccountPrefsDeps{
		Store:    prefsStoreAdapter{db: db},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: store},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: account preferences api: %w", err))
	}
	// 用户自助改密面(naslo-vurw,§6.1)。
	accountPasswordSvc, err := api.NewAccountPasswordService(api.AccountPasswordDeps{
		Passwords: passwordAuthenticatorAdapter{Store: store},
		Rotate:    assembly.AccountPasswordAdapter{Store: store},
		Sessions:  sessionResolverAdapter{Sessions: sessions, Creds: store},
		Limiter:   loginLimiterAdapter{Limiter: loginLimiter},
	})
	if err != nil {
		return fail(fmt.Errorf("contentd: account password api: %w", err))
	}

	// HTTP 面(naslo-z2g):apiMux 挂全部服务子树(route 表即装配的挂载清
	// 单),/api/v1 整体过 CSRF 门;/healthz 与 SPA 在门外。管理面前缀
	// (storage/sharing/network/apps/services/certs/system-logs/
	// identity/host-users/system/selftest/support)不在表内——BuildMux 的
	// 兜底对它们答 typed 404,诚实缺席。
	routes := []route{
		{Patterns: []string{"/api/v1/setup", "/api/v1/setup/"}, Handler: setupSvc.Handler()},
		{Patterns: []string{api.LoginPath}, Handler: loginSvc.Handler()},
		{Patterns: []string{api.LogoutPath}, Handler: logoutSvc.Handler()},
		{Patterns: []string{"/api/v1/account/sessions", "/api/v1/account/sessions/"}, Handler: accountSessionsSvc.Handler()},
		{Patterns: []string{"/api/v1/account/reauth", "/api/v1/account/reauth/"}, Handler: reauthSvc.Handler()},
		{Patterns: []string{"/api/v1/account/preferences", "/api/v1/account/preferences/"}, Handler: accountPrefsSvc.Handler()},
		{Patterns: []string{"/api/v1/account/password", "/api/v1/account/password/"}, Handler: accountPasswordSvc.Handler()},
		{Patterns: []string{"/api/v1/account/totp", "/api/v1/account/totp/"}, Handler: totpSvc.Handler()},
		{Patterns: []string{"/api/v1/notifications", "/api/v1/notifications/"}, Handler: notificationsAPI.Handler()},
		{Patterns: []string{"/api/v1/notification-rules", "/api/v1/notification-rules/"}, Handler: rulesAPI.Handler()},
		{Patterns: []string{"/api/v1/push-devices", "/api/v1/push-devices/"}, Handler: pushDevicesAPI.Handler()},
		{Patterns: []string{"/api/v1/operations", "/api/v1/operations/"}, Handler: operationsSvc.Handler()},
		{Patterns: []string{"/api/v1/files", "/api/v1/files/"}, Handler: filesReadSvc.Handler()},
		// 回收站挂 files 子树之下:长 pattern 优先。
		{Patterns: []string{"/api/v1/files/trash", "/api/v1/files/trash/"}, Handler: trashSvc.Handler()},
		// 重复文件查找挂 files 子树之下(naslo-z5cpk,可选工具)。
		{Patterns: []string{"/api/v1/files/dupefind", "/api/v1/files/dupefind/"}, Handler: dupefindSvc.Handler()},
		{Patterns: []string{"/api/v1/uploads", "/api/v1/uploads/"}, Handler: uploadsRouter},
		{Patterns: []string{"/api/v1/events"}, Handler: eventsSvc.Handler()},
		{Patterns: []string{"/api/v1/status", "/api/v1/status/history"}, Handler: statusSvc.Handler()},
		{Patterns: []string{"/api/v1/build"}, Handler: buildSvc.Handler()},
		{Patterns: []string{"/api/v1/host"}, Handler: hostSvc.Handler()},
		{Patterns: []string{"/api/v1/notification-channels"}, Handler: channelsSvc.Handler()},
		{Patterns: []string{"/api/v1/sync", "/api/v1/sync/"}, Handler: syncSvc.Handler()},
		{Patterns: []string{"/api/v1/search", "/api/v1/search/"}, Handler: searchSvc.Handler()},
		// 用户/组管理面(naslo-6fge,§6.1):/api/v1/identity/accounts 与
		// /api/v1/identity/groups 两棵子树(PROTOCOL 供给腿缺席,api 面即拒)。
		// login-limit 清账动词同挂(naslo-uig20)。
		{Patterns: []string{"/api/v1/identity/accounts", "/api/v1/identity/accounts/",
			"/api/v1/identity/groups", "/api/v1/identity/groups/",
			"/api/v1/identity/login-limit"}, Handler: identityAdminSvc.Handler()},
		// capabilities 面(naslo-ujzr):模块清单。
		{Patterns: []string{"/api/v1/capabilities", "/api/v1/capabilities/"}, Handler: capabilitiesSvc.Handler()},
		// 官方集成外部实例连接面(naslo-l52m,§4.1 路径 a):连接用户已运行
		// 实例的专用 admin 路由(会话门 + admin 角色门 + 形状门;域动词在
		// 两个集成包内)。与 /api/v1/apps/official/{kind}/install(托管安
		// 装,Manager 编排)是两条产品路径。
		{Patterns: []string{"/api/v1/integrations", "/api/v1/integrations/"},
			Handler: officialConnectSvc.Handler()},
		// ONLYOFFICE 编辑会话面(naslo-wsgw7):session 路由走会话门,
		// doc/callback 是 DS 面(ofc1 令牌 + DS JWT;office.go)。挂在
		// CSRF 门内:CSRF 只对 cookie 请求生效,DS 的无 cookie 请求不
		// 受 double-submit 半环约束。
		{Patterns: []string{"/api/v1/office", "/api/v1/office/"}, Handler: officeSvc.Handler()},
		// root registry 面(naslo-ujzr):目录资源登记。
		{Patterns: []string{"/api/v1/roots", "/api/v1/roots/"}, Handler: rootsSvc.Handler()},
		// 共享目录事实面(naslo-cztn Phase 2):挂 roots 子树之下(wildcard
		// 子树 pattern 比 "/api/v1/roots/" 长,外层 mux 最长前缀胜出;服务
		// 自己的 mux 按 method+path 精确分派)。
		{Patterns: []string{"/api/v1/roots/{uid}/folders", "/api/v1/roots/{uid}/folders/"},
			Handler: foldersSvc.Handler()},
	}
	if backupAPISvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/backup", "/api/v1/backup/"},
			Handler:  backupAPISvc.Handler(),
		})
	}
	if snapshotSvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/protection", "/api/v1/protection/"},
			Handler:  snapshotSvc.Handler(),
		})
	}
	// 文件历史面挂 protection 子树之下(naslo-dpt.2)。
	if versionsAPISvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/protection/versions", "/api/v1/protection/versions/"},
			Handler:  versionsAPISvc.Handler(),
		})
	}
	// 四分区聚合面挂 protection 子树之下(naslo-dpt.3)。
	if overviewAPISvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/protection/overview", "/api/v1/protection/overview/"},
			Handler:  overviewAPISvc.Handler(),
		})
	}
	// 外部仓库面挂 protection 子树之下:长 pattern 优先。
	if externalSvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/protection/external", "/api/v1/protection/external/"},
			Handler:  externalSvc.Handler(),
		})
	}
	// 外部备份发现/导入面挂 external 子树之下(naslo-qipo)。
	if discoveryAPISvc != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/protection/external/discoveries", "/api/v1/protection/external/discoveries/"},
			Handler:  discoveryAPISvc.Handler(),
		})
	}
	// 内嵌 Web(naslo-z2g):web.Dist() 缺 index.html(未构建前端)是装配错
	// 误,启动即拒绝——诚实缺席,不是空 SPA。
	spa, err := spaHandler()
	if err != nil {
		return fail(err)
	}
	// Manager 代理挂载(naslo-cztn Phase 2;前缀裁决 naslo-rpjx Phase 3):
	// /api/v1/manager/* 挂进 routes 表(BuildMux 的 /api/v1 CSRF 门内)
	// ——会话 cookie Path=/api 的事实要求管理前缀落在 /api 之下,否则
	// 浏览器请求带不上会话凭据(见 managerproxy.go 文件头)。代理自带
	// 会话门 + 管理角色门 + 头卫生。nil 接线 = 不挂载,
	// /api/v1/manager/* 落 BuildMux 的 /api/v1 兜底 typed 404——管理
	// API 的缺席是诚实的路由缺席,不以 SPA HTML 200 伪装成功。
	if cfg.Manager != nil {
		routes = append(routes, route{
			Patterns: []string{"/api/v1/manager", "/api/v1/manager/"},
			Handler: newManagerProxy(cfg.Manager,
				sessionResolverAdapter{Sessions: sessions, Creds: store},
				func(ctx context.Context, uid string) (string, bool, error) {
					return identity.PrincipalRole(ctx, db, uid)
				},
				time.Now),
		})
	}
	openRoutes := []route{
		{Patterns: []string{"/api/media", "/api/media/"},
			Handler: api.CSRFMiddleware(mediaSvc.Handler())},
		{Patterns: []string{"/api/photos", "/api/photos/"},
			Handler: api.CSRFMiddleware(photosSvc.Handler())},
	}
	// Manager 服务协调面(naslo-8rsl,naslo-pdxc 的落地收口):部署共享
	// 服务令牌在场(cfg.Manager)时挂 /api/v1/service/*——服务令牌门内
	// 的进程协调命名空间(serviceface.go 的通用边缘门,镜像 Manager 侧
	// serviceTokenGate;网络暴露面依赖 loopback-only 监听门,证据链在门
	// 文件头)。消费者按子树前缀分派(newServiceCoordinationFace,naslo-
	// milm 起是多路组合):storage 台账协调子树(storageledger.go)——
	// Manager 的 storage 面按 §1.1 不持 space 台账,经此读行/确认基线/
	// 停止管理;naslo-ca0d 起同子树携带创建/初始化链动词(编排缝:域链
	// 单点在 Core,宿主腿经 Manager 的 storage-host 命名空间回取,
	// storageorchestrate.go 文件头裁决);identity 协调子树
	// (serviceidentity.go)——host-users 观察/建议两读腿 + import 写腿
	// (naslo-xhaq:验票权威 reauthSvc 注入,步升票经请求体跨进程、在写
	// 入点对账,裁决全文见 serviceidentity.go 文件头);support 收集子树
	// (servicesupport.go,naslo-uhpp)——Core 域诊断来源按请求档供给
	// Manager 的 bundle 出口合并。台账写经 Core 自己的域函数落 Core
	// 库,Manager 不直写。挂 openRoutes(会话/CSRF 统一门之外):凭据是
	// 显式令牌头,不是浏览器可携带的环境 cookie,CSRF double-submit 半
	// 环不适用。令牌缺席的部署不挂载,/api/v1/service/* 落 BuildMux 兜
	// 底 typed 404——诚实缺席。链面构造失败即拒绝上线(域构造器端口校
	// 验 fail-closed,不带病上线)。
	// fstab 族挂载意图的 boot 对账器(naslo-bt4m;naslo-vxb3 缝的两进程
	// 接线):创建链 SettleMount 失败/结果不明留下的 PENDING 挂载意图在
	// boot 获得恢复面(已挂载补结算;fstab.add 应答丢失窗按 fstab 读回
	// 事实收口;挂载根内记录的挂载点目录/属主由 ensure 腿自愈)。只在
	// Manager 接线在场时装配(与 storage 链面同条件):没有宿主腿就没有
	// 诚实的观察通道,台账行如实保持(诚实缺席,不假对账)。构造失败
	// 即拒绝上线(域端口校验 fail-closed)。Start 的驱动见 boot 清点段。
	// zfs 台账的 boot 对账器(naslo-rtam;naslo-hrw3 缝的两进程接线)与
	// fstab 腿同条件同命运:池动词/数据集挂载效应经 agg 腿走 nas-helper
	// 既有 storage.agg.zfs.* 受控动作族(封闭类白名单,零新特权路径),
	// 观察经既有宿主腿;Manager 缺席时不装配,台账行如实保持。
	var fstabBootReconciler *storage.FstabBootReconciler
	var zfsBootReconciler *storage.ZFSBootReconciler
	if cfg.Manager != nil {
		storageServiceFace, err := newStorageLedgerFace(db, cfg.Manager, cfg.DataDir)
		if err != nil {
			return nil, err
		}
		fstabBootReconciler, err = newFstabBootReconciler(db, cfg.Manager)
		if err != nil {
			return nil, err
		}
		zfsBootReconciler, err = newZFSBootReconciler(db, cfg.Manager, cfg.DataDir)
		if err != nil {
			return nil, err
		}
		// service sharing 子树叠挂(naslo-7i4z,servicecredentials.go):
		// SMB 渲染授权行的派生读面——Manager 渲染输入的 valid users 事实
		// 源;与 support/storage/identity 协调子树同族包装器形状,最长
		// 前缀胜出,其余 /api/v1/service/* 原样委托内层面。
		// naslo-qm26 起外层再叠 folder/roots 事实投影子树(servicefolders.go):
		// Manager sharing 渲染输入的 folder 事实读腿归服务门(此前误指会话
		// 面的 /api/v1/roots 族,401 DOA 取证见票);roots/folders 前缀归
		// 外层,protocol-access 照旧委托内层 sharing overlay。
		// naslo-hdexl 再外层叠签名路径授权签发面(servicepathauthority.go):
		// Manager 渲染 NFS/SMB 前经本面取当前事实的签名 token 集,helper
		// 验签——Core 私钥签/Helper 公钥验的非对称授权(Manager 无签发能
		// 力)。构造失败 = 装配失败(签发能力缺席时本面必须缺席,不上线恒
		// 拒绝门把故障推迟到第一次渲染)。
		pathAuthorityFace, err := newServicePathAuthorityFace(db, cfg.DataDir)
		if err != nil {
			return nil, err
		}
		openRoutes = append(openRoutes, route{
			Patterns: []string{"/api/v1/service", "/api/v1/service/"},
			Handler: newServiceFace(cfg.Manager.Token, newServicePathAuthorityOverlay(pathAuthorityFace,
				newServiceIntegrationsOverlay(mediaIntegration, photosIntegration,
					newServiceAlertsOverlay(db, notifySvc,
						newServiceWebdavAuthOverlay(store,
							newServiceFoldersOverlay(db,
								newServiceSharingOverlay(db, cfg.Manager,
									newServiceSupportCoordinationFace(
										newCoreSupportBuilder(version, healthCache),
										newServiceCoordinationFace(db, storageServiceFace, nil, reauthSvc),
									)))))))),
		})
	}
	// passkey 挂载(naslo-bnw):面在场才挂载(nasd 同款四 pattern)。
	if passkeySvc != nil {
		routes = append(routes, route{Patterns: []string{
			"/api/v1/account/passkey", "/api/v1/account/passkey/",
			"/api/v1/account/passkeys", "/api/v1/login/passkey/",
		}, Handler: passkeySvc.Handler()})
	}
	asm = &Assembly{
		Handler: buildMux(routes, openRoutes, spa),
		Close: func() error {
			// 逆序收尾(nasd 同裁决):观察循环组先退;sync 自调度循环停;
			// protection 自调度循环停;释放事件总线订阅;再停 runner(在途
			// handler 还要写终态);最后关库——顺序反了会把终态写进已关闭
			// 的库。各 Stop/Close 对未启动/重复关闭幂等。
			if asm.loopsCancel != nil {
				asm.loopsCancel()
				<-asm.loopsDone
			}
			if asm.syncSched != nil {
				asm.syncSched.Stop()
			}
			if asm.backup != nil {
				asm.backup.Stop()
			}
			bus.Close()
			// runner.Stop 的等待以 assemblyCloseStopBudget 为界(naslo-1fba)。
			stopCtx, stopCancel := context.WithTimeout(context.Background(), assemblyCloseStopBudget)
			runner.Stop(stopCtx)
			stopCancel()
			return closeDB()
		},
		Start: func(ctx context.Context) error {
			// 双重启动是装配 bug:第二次 Start 会把第一次的循环组孤儿化。
			// typed 拒绝,不猜意图。
			if asm.loopsCancel != nil {
				return errs.E(errs.CodeInternal, "contentd: assembly is already started")
			}
			// BootSweep 先于 runner 清点:孤儿证据行不属于任何 operation,
			// 先删再清点,账面即实况。清扫数 >0 是启动事实(写后必观察)。
			n, err := filesSvc.BootSweep(ctx)
			if err != nil {
				return fmt.Errorf("contentd: files boot sweep: %w", err)
			}
			if n > 0 {
				log.Printf("contentd serve: files boot sweep pruned %d orphan evidence row(s)", n)
			}
			// 敏感操作重认证票据的崩溃残留清扫(naslo-hm8g)。
			if swept, err := store.RecoverStaleReauthReservations(ctx); err != nil {
				return fmt.Errorf("contentd: reauth reservation sweep: %w", err)
			} else if swept > 0 {
				log.Printf("contentd serve: recovered %d crash-leftover reauth reservation(s) to UNCERTAIN", swept)
			}
			// 传输面启动清点(naslo-z2g,d9x.4)。
			if settled, err := uploadsSvc.Reconcile(ctx); err != nil {
				return fmt.Errorf("contentd: upload reconcile: %w", err)
			} else if settled > 0 {
				log.Printf("contentd serve: upload reconcile settled %d uncertain commit session(s)", settled)
			}
			// 终态上传会话的 staging 残料清点(naslo-pzm1)。
			if cleaned, err := uploadsSvc.SweepTerminalStaging(ctx); err != nil {
				return fmt.Errorf("contentd: upload terminal-staging sweep: %w", err)
			} else if cleaned > 0 {
				log.Printf("contentd serve: upload terminal-staging sweep reclaimed %d leftover staging dir(s)", cleaned)
			}
			// 批 staging 残料清点(naslo-89kj)。
			if cleaned, err := filesSvc.SweepTerminalBatchStaging(ctx); err != nil {
				return fmt.Errorf("contentd: files batch-staging sweep: %w", err)
			} else if cleaned > 0 {
				log.Printf("contentd serve: files batch-staging sweep reclaimed %d leftover batch staging dir(s)", cleaned)
			}
			if err := archiveSvc.PruneExpired(ctx); err != nil {
				return fmt.Errorf("contentd: archive spool recovery: %w", err)
			}
			// 回收站启动恢复(naslo-z2g;RecoverTrash 是 BootSweep 类启动动
			// 词,不落路由)。
			rep, err := filesSvc.RecoverTrash(ctx)
			if err != nil {
				return fmt.Errorf("contentd: trash recovery: %w", err)
			}
			if trashRecoveryFacts(rep) > 0 {
				log.Printf("contentd serve: trash recovery settled %d, restored-equiv %d, intact %d, uncertain %d, orphans %d",
					len(rep.Settled), len(rep.RestoredEquiv), len(rep.Intact), len(rep.Uncertain), len(rep.Orphans))
			}
			// scratch 暂存 boot 清点(naslo-ty9o):SIGKILL 遗留按前缀+属主
			// 回收;清点失败拒绝上线(fail-closed)。
			if n, err := syncsftp.SweepScratchWindows(scratchRoot); err != nil {
				return fmt.Errorf("contentd: sftp window scratch sweep: %w", err)
			} else if n > 0 {
				log.Printf("contentd serve: sftp window scratch sweep reclaimed %d crash-leftover window file(s)", n)
			}
			if n, err := protection.SweepDrillScratch(scratchRoot); err != nil {
				return fmt.Errorf("contentd: drill scratch sweep: %w", err)
			} else if n > 0 {
				log.Printf("contentd serve: drill scratch sweep reclaimed %d crash-leftover drill tree(s)", n)
			}
			// boot 清点依赖 Manager 宿主腿;两进程启动无先后依赖(§1.1),
			// Manager 面监听可晚于 Core——清点与监听竞速时行诚实拒绝但
			// 自愈要等下一次 boot(0o2m VM 轮实机:受管 zfs 空间随机恢复
			// 失败,01:22:18/02:04:31 两轮 journal 逐字)。有界等待把「同
			// 一次 boot 收口」变成常态;期限过后如实继续——Manager 缺席
			// 不拖垮上线,行保持诚实留痕(下次 boot/显式动词再对账)。
			if cfg.Manager != nil && (zfsBootReconciler != nil || fstabBootReconciler != nil) {
				if waitForManagerListener(cfg.Manager.BaseURL, bootManagerFaceWait) {
					log.Printf("contentd serve: boot sweep: manager face is listening")
				} else {
					log.Printf("contentd serve: boot sweep: manager face not reachable within %s; reconciling anyway (rows keep their states until the facts change)", bootManagerFaceWait)
				}
			}
			// zfs 台账的 boot 对账腿(naslo-rtam 接线;§9「重启由各领域
			// 清点自己的未完成工作」——域台账在 Core 库,清点归 Core,旧
			// 合一形态 nasd 曾在同构位置驱动,naslo-hrw3):受管池不进全局
			// zpool.cache、数据集 canmount=noauto——「设备在挂载点上」的
			// 跨重启事实由本腿还原(cachefile 导入→GUID 身份重验→数据集
			// 显式挂载恢复→台账 CAS 对账)。台账读取失败不拒绝上线(记日
			// 志继续,与 fstab 腿同姿态):boot 时刻恰好不可达的宿主腿拖不
			// 垮内容服务;逐行拒绝行保持原态(诚实留痕,下次 boot/显式动词
			// 再对账)。
			if zfsBootReconciler != nil {
				report, err := zfsBootReconciler.Reconcile(ctx)
				if err != nil {
					log.Printf("contentd serve: zfs boot reconcile could not read the ledger (%v); rows keep their states until the facts change", err)
				} else if report.Facts() > 0 {
					for _, row := range report.Rows {
						switch row.Outcome {
						case storage.ZFSBootRowSettled:
							log.Printf("contentd serve: zfs boot reconcile settled %s (pool %s) to MOUNTED at %s",
								row.Record.UID, row.Record.PoolName, row.Record.MountPoint)
						case storage.ZFSBootRowRestored:
							log.Printf("contentd serve: zfs boot reconcile restored the drifted mount of %s (pool %s) at %s; the row keeps MOUNTED",
								row.Record.UID, row.Record.PoolName, row.Record.MountPoint)
						case storage.ZFSBootRowIntact:
							log.Printf("contentd serve: zfs boot reconcile confirmed %s (pool %s) mounted at %s",
								row.Record.UID, row.Record.PoolName, row.Record.MountPoint)
						case storage.ZFSBootRowExportedKept:
							// EXPORTED 行池缺席=暂时下线的正常世界(naslo-rir3):
							// 保持 EXPORTED,零效应;显式 ImportExportedPool 才复活。
							log.Printf("contentd serve: zfs boot reconcile kept %s (pool %s) EXPORTED at %s; the pool is absent as exported — no auto import",
								row.Record.UID, row.Record.PoolName, row.Record.MountPoint)
						case storage.ZFSBootRowConflict:
							log.Printf("contentd serve: zfs boot reconcile conflict on %s (pool %s): %v; the row keeps %s for explicit adjudication",
								row.Record.UID, row.Record.PoolName, row.Err, row.Record.State)
						default: // REFUSED:行保持原态,typed 拒绝逐字留痕。
							log.Printf("contentd serve: zfs boot reconcile refused %s (pool %s, state %s): %v; the row keeps its state until the facts change",
								row.Record.UID, row.Record.PoolName, row.Record.State, row.Err)
						}
					}
				}
			}
			// fstab 族挂载意图的 boot 对账腿(naslo-bt4m 接线;§9「重启由
			// 各领域清点自己的未完成工作」——域台账在 Core 库,清点归
			// Core,旧合一形态 nasd 曾在同构位置驱动):枚举 PENDING 挂载
			// 记录逐行对账——已挂载补结算、活意图结算重试(挂载点目录/
			// 属主由 ensure 腿自愈)、无主 fstab 行撤条、零足迹意图关闭。
			// 台账读取失败不拒绝上线(记日志继续):§1.1 Core 与 Manager
			// 相互独立,boot 时刻恰好不可达的宿主腿拖不垮内容服务;逐行
			// 拒绝行保持 PENDING(诚实留痕,下次 boot/显式重发再对账)。
			if fstabBootReconciler != nil {
				report, err := fstabBootReconciler.Reconcile(ctx)
				if err != nil {
					log.Printf("contentd serve: fstab boot reconcile could not read the ledger (%v); rows keep their states until the facts change", err)
				} else if report.Facts() > 0 {
					for _, row := range report.Rows {
						switch row.Outcome {
						case storage.FstabBootRowSettled:
							log.Printf("contentd serve: fstab boot reconcile settled %s (%s on %s) to APPLIED",
								row.Record.UID, row.Record.Device, row.Record.MountPoint)
						case storage.FstabBootRowRetired:
							log.Printf("contentd serve: fstab boot reconcile withdrew the orphaned fstab line of %s (%s on %s) and closed the intent",
								row.Record.UID, row.Record.Device, row.Record.MountPoint)
						case storage.FstabBootRowAbandoned:
							log.Printf("contentd serve: fstab boot reconcile closed the zero-footprint intent %s (%s on %s): the device is provably absent and fstab carries no entry",
								row.Record.UID, row.Record.Device, row.Record.MountPoint)
						default: // REFUSED:行保持 PENDING,typed 拒绝逐字留痕。
							log.Printf("contentd serve: fstab boot reconcile refused %s (%s on %s): %v; the row keeps its state until the facts change",
								row.Record.UID, row.Record.Device, row.Record.MountPoint, row.Err)
						}
					}
				}
			}
			if err := runner.Start(ctx); err != nil {
				return fmt.Errorf("contentd: operation runner: %w", err)
			}
			// 自调度循环(lrj.2 交接顺序的最后一条:runner.Start 之后
			// svc.Start——准入要提交进已在跑的 runner)。
			if backupSvc != nil {
				if err := backupSvc.Start(ctx); err != nil {
					return fmt.Errorf("contentd: protection scheduler: %w", err)
				}
			}
			// sync 自调度循环(naslo-z2g,beq):传输缺席时 run 由引擎 typed
			// 拒绝——诚实的可观察失败,不是静默不排程。
			if err := syncSched.Start(ctx); err != nil {
				return fmt.Errorf("contentd: sync scheduler: %w", err)
			}
			asm.syncSched = syncSched
			// LAN discovery 公告面(naslo-dz8.3,§11.2):装配缺省开。首轮对账
			// 同步执行:枚举失败拒绝上线;逐地址 bind 失败是 typed 留痕的观
			// 察事实,不拒绝上线。
			if !cfg.LANDiscovery.Disabled {
				port := cfg.LANDiscovery.Port
				if port == 0 {
					port = discovery.AnnouncePort
				}
				source := cfg.LANDiscovery.Addresses
				if source == nil {
					source = discovery.ProductionAddresses
				}
				asm.lanBeacon = discovery.NewBeacon(port, source)
				if err := asm.lanBeacon.Reconcile(); err != nil {
					return fmt.Errorf("contentd: LAN discovery beacon: %w", err)
				}
				// 启动事实(写后必观察的日志面)。
				switch snap := asm.lanBeacon.Snapshot(); {
				case len(snap.Announcing) > 0:
					log.Printf("contentd serve: LAN discovery beacon announcing on %s; %d typed bind failure(s)",
						strings.Join(snap.Announcing, ", "), len(snap.Failures))
				case len(snap.Failures) > 0:
					log.Printf("contentd serve: LAN discovery beacon: no address bound; typed bind failures: %s",
						strings.Join(snap.Failures, "; "))
				default:
					log.Printf("contentd serve: LAN discovery beacon absent (no private IPv4 address on any interface); LAN probes will find nothing")
				}
			} else {
				log.Printf("contentd serve: LAN discovery beacon disabled (assembly config)")
			}
			// 观察循环组(naslo-1hp):健康缓存。ctx 从信号 ctx 派生——
			// SIGTERM 一到,循环经各自的 select ctx.Done 退出;Close 在
			// runner 之前等 loopsDone(逆序收尾)。循环停摆判据继承 nasd
			// (naslo-d1a #18 裁决登记):healthCache.Run 不门控(拉取侧缓存,
			// boot 预热是设计属性);notifyWorkerLoop 门在 HasRules(有副作
			// 用,零规则=零可能工作);uploadSweepLoop/archiveSweepLoop/
			// contentScanLoop/quotaUsageLoop/streamExpirySweepLoop 不门控
			// (扫描本身即廉价工作集探测)。Core 缺席的循环(磁盘观察/SMART
			// 预警/空间可用性)不在此组。
			loopCtx, cancel := context.WithCancel(ctx)
			asm.loopsCancel = cancel
			asm.loopsDone = make(chan struct{})
			go func() {
				defer close(asm.loopsDone)
				var wg sync.WaitGroup
				wg.Add(1)
				go func() { defer wg.Done(); healthCache.Run(loopCtx) }()
				// 通知 worker 生产驱动(naslo-04v)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					notifyWorkerLoop(loopCtx, notifySvc, notifyWorkerInterval)
				}()
				// Manager 可用性看门狗(naslo-m4m6):已配置 Manager 才有
				// 探测与告警;未安装=正常配置状态,零告警(裁决原文)。底线
				// 收件人与 servicealerts 的 HTTP 摄入面同源(每次告警解析
				// 活跃管理员)——零通知规则的部署下这是告警落地的唯一通道。
				if managerProbe != nil {
					wg.Add(1)
					go func() {
						defer wg.Done()
						newManagerWatchdog(managerProbe, notifySvc.IngestManagementFact,
							func(ctx context.Context) ([]string, error) { return activeAdminUIDs(ctx, db) }).loop(loopCtx)
					}()
				}
				// 传输会话 GC 生产驱动(naslo-d1a #4)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					uploadSweepLoop(loopCtx, uploadsSvc, uploadSweepInterval)
				}()
				// Immutable archive spool retention(naslo-6hfq)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					archiveSweepLoop(loopCtx, archiveSvc, archiveSweepInterval)
				}()
				// 内容索引周期扫描生产驱动(naslo-d9x.7 接线)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					contentScanLoop(loopCtx, contentSvc, contentScanInterval)
				}()
				// 配额用量观察生产驱动(naslo-4dt;写后唤醒腿 naslo-j00j)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					quotaUsageLoop(loopCtx, db, quotaUsageScanInterval, quotaUsageWake)
				}()
				// 应用流到期清扫生产驱动(naslo-hy2a)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					streamExpirySweepLoop(loopCtx, sessions, appStreams, streamExpirySweepInterval)
				}()
				// 批终态变更提示消费(naslo-nro6f):runner 的终态迁移 →
				// 逐项证据 → files.changed。证据读在自有 goroutine,不在总
				// 线互斥量内;毒化/关闭后诚实退出(错过的帧由周期扫描兜底)。
				wg.Add(1)
				go func() {
					defer wg.Done()
					batchEvents.Run(loopCtx)
				}()
				// LAN discovery 公告对账生产驱动(naslo-dz8.3 接线)。
				if beacon := asm.lanBeacon; beacon != nil {
					wg.Add(1)
					go func() {
						defer wg.Done()
						beacon.Run(loopCtx, discovery.DefaultReconcileInterval)
					}()
				}
				wg.Wait()
			}()
			// 启动事实(写后必观察的日志面):组件缺席是装配裁决(能力不完
			// 整按组合关闭),留痕不留猜。
			log.Printf("contentd serve: health cache running (ttl %s); backup scheduler %s; notification channels %s; sync scheduler %s",
				healthCache.TTL(), backupState(backupSvc), notifyChannelState(notifiers), syncState(cfg.Sync))
			return nil
		},
		store:             store,
		sessions:          sessions,
		db:                db,
		runner:            runner,
		files:             filesSvc,
		archives:          archiveSvc,
		health:            healthCache,
		backup:            backupSvc,
		notify:            notifySvc,
		bus:               bus,
		backupWired:       backupSvc != nil,
		mediaIntegration:  mediaIntegration,
		photosIntegration: photosIntegration,
	}
	return asm, nil
}

// trashRecoveryFacts 数一份恢复报告携带的事实总数(0 = 无事发生的安静
// boot,不刷日志)。
func trashRecoveryFacts(rep files.TrashRecoveryReport) int {
	return len(rep.Settled) + len(rep.RestoredEquiv) + len(rep.Intact) +
		len(rep.Uncertain) + len(rep.Orphans)
}

// backupState 把可选组件的装配裁决渲染进启动日志:缺席必须带原因(诚实
// 降级,拒绝 fail-open——"没接"和"坏了"不能混)。
func backupState(s *protection.Service) string {
	if s == nil {
		return "not wired (no backup repository configured)"
	}
	return "running"
}

// syncState 把 sync 传输适配的装配裁决渲染进启动日志(nasd 同形)。
func syncState(w *SyncWiring) string {
	if w != nil && w.Transport == nil {
		return "running (no transport wired: runs fail closed)"
	}
	return "running"
}

// notifyChannelState 把通知渠道的装配裁决渲染进启动日志:缺席必须带原因。
func notifyChannelState(m map[string]notify.Notifier) string {
	if len(m) == 0 {
		return "not wired (no channel configuration)"
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// lookPath 是 exec.LookPath 的窄转发(注册函数可测试化的缝)。
var lookPath = exec.LookPath

// validatePlainListenAddr 是建 socket 之前的监听门(cmd/nasd wiring.go
// 同款逐字复制——PLT-01,identity-security.md §4:明文面仅裸 loopback
// IP,旧仓 0.0.0.0 明文曾静默 boot 成功)。Core 的监听就是明文面:主机
// 名、通配地址一律 typed 拒绝。
func validatePlainListenAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("contentd: listen address %q must be host:port", addr))
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errs.E(errs.CodeSchemaInvalid,
			"contentd: plaintext listen must bind a bare loopback IP (e.g. 127.0.0.1 or ::1)",
			"address", addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("contentd: listen port %q is not a number in 1-65535", port))
	}
	return nil
}

// --- 类型投影适配器(wiring.go 的内容面子集,纪律说明随码保留) ---------------

// loginFailureAuditor 实现 auth.LoginFailureAudit(naslo-226):一次 sqlite
// Mutate 内调 audit.RecordLoginFailureTx——该 Mutate 就是登录失败路径自己
// 的事务,审计行与它原子共存亡。Source 钉 WEB。
type loginFailureAuditor struct {
	db *sqlite.DB
}

func (a loginFailureAuditor) record(ctx context.Context, loginName, reason string) error {
	return a.db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.RecordLoginFailureTx(ctx, tx, audit.LoginFailure{
			Source:    audit.SourceWeb,
			LoginName: loginName,
			Reason:    reason,
		})
	})
}

// filesAuthorizer 实现 files.Authorizer(OP-015 形状:授权判定在域、装配在
// 组合根;批操作恢复续做按当前授权重验)。naslo-oivm.3 重锚为 Storage 判
// 权缝:判定链 = 词汇 → 主体 → rootId(EffectiveStorageRW)→ 内核腿,逐级
// fail-closed(nasd wiring.go 同款,纪律说明保留):
//
//  1. action 在授权词汇内(filesActions:批操作恢复重验 + 回收站入口 +
//     解压源读,缺词恒 PERMISSION_DENIED);
//  2. 主体能从 auth 文件 store 解析(读失败与未命中同样 fail-closed),
//     控制面 principals 行存在且 ACTIVE(§6.1 生命周期权威,逐次读);
//  3. rootId 归属 Storage 的有效授权(storage.AuthorizeStorageRW:非空间
//     id typed NOT_FOUND 不泄露存在性,未覆盖 typed PERMISSION_DENIED;
//     admin 全局权利、直接/组授权与父级继承在域求值内,零缓存逐请求读,
//     §5.1「Files 与 SMB 使用同一 Storage 有效授权计算结果」);
//  4. faccessat 内核腿(naslo-zg2 遗产,f7k.4 交接):对「读意图且对象必须
//     存在」的动作(files.copy 源读取、files.trash 入站、files.read),以
//     绑定路径+rel 取绝对路径问内核一次(faccess 三值:ProvenYes 放行,
//     ProvenNo 拒绝,Unknown 证据通道没产结果 fail-closed 携 errno)。
//     写/删/移族不问内核,仍由 1–3 把关。
type filesAuthorizer struct {
	db    *sqlite.DB
	creds *auth.Store
}

// filesActions 是批操作 handler 恢复重验与回收站入口使用的 action 词汇
// (internal/domain/files/executor.go 与 trash.go 的调用点逐字)。
var filesActions = map[string]bool{
	"files.read":    true, // 归档解压源读(extract.go ExtractReadAction 逐字)
	"files.copy":    true, // copy 读源(executor runCopyPending/stageVerifiedPublish 逐字)
	"files.write":   true, // copy 落目的 / move 写目的
	"files.move":    true, // move 改名源与目的
	"files.delete":  true, // delete 删源(含 purge 逐行重验)
	"files.trash":   true, // 入站:对象删除进回收站(trash.go SubmitTrash 逐字)
	"files.restore": true, // 恢复一条 ACTIVE 条目回原位(trash.go RestoreTrash 逐字)
}

// filesKernelAsk 返回动作的内核问询强度:ok=true 时按 mode 对路径做一次
// faccessat 三值问询(仅读意图且对象必须存在的动作;理由见 filesAuthorizer
// 头注)。其余词汇动作不问内核。
func filesKernelAsk(action string) (faccess.Mode, bool) {
	switch action {
	case "files.read", "files.copy", "files.trash":
		return faccess.ModeRead, true
	}
	return 0, false
}

func (a filesAuthorizer) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	if err := a.authorizeRootChain(ctx, principal, action, rootID); err != nil {
		return err
	}
	if mode, ask := filesKernelAsk(action); ask && rel != "" {
		// 内核腿的解析根是 rootId 的绑定路径(逐请求读库;无绑定/空路径
		// 的空间在有效授权求值里本就不可达——对 admin 也不例外——此处
		// 再验一次是纵深:解析失败按证据缺席拒绝,绝不拼出野路径问询)。
		binding, berr := storage.GetBinding(ctx, a.db, rootID)
		if berr != nil {
			return errs.E(errs.CodePermissionDenied,
				"contentd: files authorization could not resolve the root binding (fail-closed)",
				"action", action, "rootId", rootID)
		}
		host := strings.TrimSpace(binding.Path)
		if host == "" {
			return errs.E(errs.CodePermissionDenied,
				"contentd: files authorization could not resolve the root binding (fail-closed)",
				"action", action, "rootId", rootID)
		}
		abs := filepath.Join(host, filepath.FromSlash(rel))
		verdict, detail := faccess.Access(abs, mode)
		switch verdict {
		case faccess.ProvenYes:
			// 内核以本进程有效凭据实测放行(有,具证)。
		case faccess.ProvenNo:
			return errs.E(errs.CodePermissionDenied,
				"contentd: files authorization refused (the kernel denies the access)",
				"action", action, "path", rel)
		default:
			// Unknown:证据通道没产结果(ENOENT/ELOOP/EIO…),整层不判
			// 定——fail-closed 拒绝,errno 文本进 detail(三态不互相冒充)。
			return errs.E(errs.CodePermissionDenied,
				"contentd: files authorization could not obtain a kernel verdict (fail-closed)",
				"action", action, "path", rel, "detail", detail)
		}
	}
	return nil
}

// authorizeRootChain 是授权链的根粒度段(动作词表 + 主体存在性 + Storage
// 有效授权),Authorize 与 AuthorizeRoot 共用同一条链——一次求值一处实现,
// 词形与拒绝词逐字一致(naslo-df5ix 拆缝的同一把尺)。
func (a filesAuthorizer) authorizeRootChain(ctx context.Context, principal, action, rootID string) error {
	if principal == "" || !filesActions[action] {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files authorization refused", "action", action)
	}
	// naslo-avp:LookupUID 是 DB 触达读,三返——读失败与未命中同样
	// fail-closed 拒绝(证据通道失效不是「没有这个人」,也不是放行理由)。
	if _, ok, err := a.creds.LookupUID(ctx, principal); err != nil || !ok {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files authorization refused", "principal", principal)
	}
	p, err := identity.GetPrincipal(ctx, a.db, principal)
	if err != nil || p.State != identity.StateActive {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files authorization refused", "principal", principal)
	}
	if err := storage.AuthorizeStorageRW(ctx, a.db, principal, rootID); err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return errs.E(errs.CodePermissionDenied,
				"contentd: files authorization refused (Storage root is not accessible)", "action", action)
		}
		return err
	}
	return nil
}

// AuthorizeRoot 是根粒度的每请求求值(naslo-df5ix):归档等单根多成员的
// 面以 (principal, action, rootID) 求值一次 DB 判定,成员不再逐个重评
// 恒等的根段。内核路径腿不在其中——路径粒度只属于逐路径内核问询,归档
// 构建在自己钉扎的根上逐成员执行(domain/files kernelAsk),安全不削。
func (a filesAuthorizer) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	return a.authorizeRootChain(ctx, principal, action, rootID)
}

// accountSessionManagerAdapter 实现 api.SessionManager(会话查看/单撤的域
// 投影,naslo-0t4.5.5;无 ctx 消费者面挂 detached Background)。
type accountSessionManagerAdapter struct {
	sessions *auth.SessionStore
}

func (a accountSessionManagerAdapter) ListSessions(principalUID string) ([]api.SessionView, error) {
	rows, err := a.sessions.ListSessions(context.Background(), principalUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.SessionView, 0, len(rows))
	for _, sess := range rows {
		out = append(out, api.SessionView{
			TokenHash:         sess.TokenHash,
			IssuedAt:          sess.IssuedAt,
			IdleExpiresAt:     sess.IdleExpiresAt,
			AbsoluteExpiresAt: sess.AbsoluteExpiresAt,
		})
	}
	return out, nil
}

func (a accountSessionManagerAdapter) RevokeSessionByID(principalUID, idPrefix string) (bool, error) {
	return a.sessions.RevokeByHashPrefix(context.Background(), principalUID, idPrefix)
}

// sessionRevocationAuditor 落 audit_events 的 ActionSessionRevoke
// (naslo-0t4.5.5 验收:审计记录结果)。撤销已在域面持久化完成,审计是
// 事后事实落账——写失败只记日志 loudly,不回滚也不吞撤销。
type sessionRevocationAuditor struct {
	db *sqlite.DB
}

func (u sessionRevocationAuditor) RecordSessionRevocation(ctx context.Context, actorUID, sessionID string, ok bool, at time.Time) {
	result := audit.ResultOK
	details := map[string]string(nil)
	if !ok {
		result = audit.ResultFailed
		// session.revoke 登记 §12 作用域键集后(naslo-mfc5),非 OK 结果
		// 必须带 typed reason;ok=false 的已知成因是活跃会话无匹配。
		details = map[string]string{"reason": "session_not_found"}
	}
	err := u.db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source:  audit.SourceAPI,
			ActorID: actorUID,
			Action:  audit.ActionSessionRevoke,
			Target:  sessionID,
			Result:  result,
			Details: details,
			At:      at,
		})
	})
	if err != nil {
		log.Printf("contentd: session revocation audit write failed (actor=%s session=%s): %v", actorUID, sessionID, err)
	}
}

// notificationStoreAdapter 实现 api.NotificationStore(naslo-921,archtest
// 规则 (e):api 不 import 域,域查询面经消费者小接口进入,装配在
// notify.Service 之上投影)。域 typed 拒绝逐字透传。
type notificationStoreAdapter struct {
	svc *notify.Service
}

func (a notificationStoreAdapter) ListNotifications(ctx context.Context, recipient string, q api.NotificationListQuery) ([]api.NotificationRecord, bool, error) {
	page, err := a.svc.List(ctx, notify.ListQuery{
		Recipient: recipient,
		State:     notify.State(q.State),
		Severity:  notify.Severity(q.Severity),
		AfterSeq:  q.AfterSeq,
		Limit:     q.Limit,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]api.NotificationRecord, len(page.Records))
	for i, rec := range page.Records {
		out[i] = projectNotificationRecord(rec)
	}
	return out, !page.Complete, nil
}

func (a notificationStoreAdapter) CountUnreadNotifications(ctx context.Context, recipient string) (int, error) {
	return a.svc.CountUnread(ctx, recipient)
}

// notificationRequeueAdapter 实现 api.NotificationRequeueSurface
// (naslo-n6fcc):域 notify.Service.Requeue 的逐字透传——actor=会话主体
// UID 落 notify.requeue 审计行,typed 拒绝(NOT_FOUND/
// LIFECYCLE_CONFLICT)原样上抛给传输面。
type notificationRequeueAdapter struct {
	svc *notify.Service
}

func (a notificationRequeueAdapter) RequeueNotification(ctx context.Context, uid, actorUID, reason string) error {
	return a.svc.Requeue(ctx, uid, actorUID, reason)
}

// notificationChannelAdapter 实现 api.NotificationChannelRegistry
// (naslo-jaq):渠道注册表的只读读回——问 Service 自己注册了什么,不让装
// 配期 map 的意图冒充注册表事实。空注册表返回空集(api 面归一 [])。
type notificationChannelAdapter struct {
	svc *notify.Service
}

func (a notificationChannelAdapter) ListChannels(_ context.Context) ([]string, error) {
	return a.svc.Channels(), nil
}

func (a notificationStoreAdapter) MarkNotificationRead(ctx context.Context, uid, recipient string, at time.Time) error {
	return a.svc.MarkRead(ctx, uid, recipient, at)
}

// projectNotificationRecord 是域 Record → api DTO 的逐字段投影(纯函数,
// 钉测直喂)。呈现纪律(uty.6/dup):lastError 逐字透传、occurrences 照实
// 列出、ReadAt/SentAt 零值 = 事实缺席落空串——绝不造零值冒充。
func projectNotificationRecord(rec notify.Record) api.NotificationRecord {
	return api.NotificationRecord{
		Seq:         rec.Seq,
		UID:         rec.UID,
		Kind:        string(rec.Kind),
		IncidentKey: rec.IncidentKey,
		Title:       rec.Title,
		Body:        rec.Body,
		Severity:    string(rec.Severity),
		SubjectRef:  rec.SubjectRef,
		Recipient:   rec.Recipient,
		Channel:     rec.Channel,
		State:       string(rec.State),
		Attempts:    rec.Attempts,
		Occurrences: rec.Occurrences,
		LastError:   rec.LastError,
		ReadAt:      notifyAbsentTime(rec.ReadAt),
		SentAt:      notifyAbsentTime(rec.SentAt),
		CreatedAt:   jsonx.FormatTime(rec.CreatedAt),
		UpdatedAt:   jsonx.FormatTime(rec.UpdatedAt),
	}
}

// notifyAbsentTime 渲染可缺席的时间列:零值 = 事实缺席(未读/未发送),
// 落空串,不做零值化妆。
func notifyAbsentTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return jsonx.FormatTime(t)
}

// notifyWorkerInterval 是通知 worker 驱动循环的有界轮询间隔(naslo-04v;
// 投递延迟上界与轮询成本的保守平衡,与 healthCache 的 30s TTL 同量级)。
const notifyWorkerInterval = 30 * time.Second

// notifyWorkerLoop 是通知 worker 的生产驱动(naslo-04v)。每 tick 先过
// HasRules 门:空注册表 = 无发布→投递链,空转轮询是 invented policy(工程
// 纪律 10),不投递。typed 失败记日志留痕、不吞、不因此停摆。ctx 取消即
// 退(循环组纪律:Close 在 runner 之前等 loopsDone)。
func notifyWorkerLoop(ctx context.Context, svc *notify.Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// 闸门只省空转的 scanDue,不关闭结算腿(naslo-ijxu0):规则是唯一
		// 的 PENDING 产生入口,但删除最后一条规则不清理既有在途行
		// (RemoveRule 裁决:既有投递记录是已落事实)——!has 时直接
		// continue 会把 RunOnce 的租约回收、退避重武装与 24h 生命周期
		// EXPIRED 结算一并冻结,FAILED/SENDING 行永不过期。零规则时的
		// RunOnce 只是一次廉价空扫(无 due 行即返回),换来结算腿常开。
		has, err := svc.HasRules(ctx)
		if err != nil {
			log.Printf("contentd notify worker: rule probe failed, running the settlement pass anyway: %v", err)
		} else if !has {
			if _, err := svc.RunOnce(ctx, time.Now()); err != nil {
				log.Printf("contentd notify worker: settlement pass failed: %v", err)
			}
			continue
		}
		if _, err := svc.RunOnce(ctx, time.Now()); err != nil {
			log.Printf("contentd notify worker: delivery pass failed: %v", err)
		}
	}
}

// uploadSweepInterval 是传输会话 GC 的有界轮询间隔(naslo-d1a #4)。
const uploadSweepInterval = time.Hour

// archiveSweepInterval bounds how long an expired immutable archive may
// retain disk space after its last request(naslo-6hfq)。
const archiveSweepInterval = time.Minute

// uploadSweepLoop 是废弃上传会话 GC 的生产驱动(naslo-d1a #4)。
func uploadSweepLoop(ctx context.Context, svc *files.UploadService, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if n, err := svc.SweepAbandoned(ctx, time.Now()); err != nil {
			log.Printf("contentd upload GC: sweep pass failed: %v", err)
		} else if n > 0 {
			log.Printf("contentd upload GC: swept %d abandoned upload session(s)", n)
		}
		if n, err := svc.SweepTerminalStaging(ctx); err != nil {
			log.Printf("contentd upload GC: terminal staging sweep failed: %v", err)
		} else if n > 0 {
			log.Printf("contentd upload GC: reclaimed staging leftover(s) of %d terminal session(s)", n)
		}
	}
}

func archiveSweepLoop(ctx context.Context, svc *files.ArchiveService, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := svc.PruneExpired(ctx); err != nil {
			log.Printf("contentd archive GC: sweep pass failed: %v", err)
		}
	}
}

// streamExpirySweepInterval 是应用流到期清扫的有界轮询节律(naslo-hy2a)。
const streamExpirySweepInterval = 30 * time.Second

// streamExpirySweepLoop 是应用流到期清扫的生产驱动(naslo-hy2a)。
func streamExpirySweepLoop(ctx context.Context, sessions *auth.SessionStore, streams *appstream.Registry, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if n := sweepExpiredStreams(ctx, sessions, streams, time.Now()); n > 0 {
			log.Printf("contentd appstream: closed %d in-flight stream(s) of expired session(s)", n)
		}
	}
}

// quotaUsageScanInterval 是配额 du 观察的有界轮询节律(naslo-4dt;耦合契
// 约见 quota_wiring.go 的 quotaFreshnessBudget)。
const quotaUsageScanInterval = 5 * time.Minute

// quotaUsageObserveScope 是写后唤醒腿的单 scope 观察缝(生产 =
// storage.ObserveFolderUsage;测试注入替身钉「写请求不等待走树」)。
var quotaUsageObserveScope = func(ctx context.Context, db *sqlite.DB, folderUID string) (*storage.UsageObservation, *storage.UsageSkip, error) {
	return storage.ObserveFolderUsage(ctx, db, folderUID)
}

// quotaUsageLoop 是配额 du 台账的生产驱动(quota_wiring.go 头注契约的时
// 机半边;走树与落账在域面,本循环只管节律与留痕;写后唤醒腿 naslo-j00j
// 的合并在途 scope 后确定序逐个观察)。ctx 取消即退(循环组纪律)。
func quotaUsageLoop(ctx context.Context, db *sqlite.DB, interval time.Duration, wake <-chan string) {
	observe := func() {
		rep, err := storage.ObserveQuotaUsage(ctx, db)
		if err != nil {
			log.Printf("contentd quota usage: observation pass failed: %v", err)
			return
		}
		for _, s := range rep.Skipped {
			log.Printf("contentd quota usage: %s %s (scope %s) skipped: %s: %s",
				s.Layer, s.SubjectUID, s.ScopeUID, s.Reason, s.Detail)
		}
		if len(rep.Observed) > 0 {
			log.Printf("contentd quota usage: observed %d scope(s)", len(rep.Observed))
		}
	}
	observeScope := func(folderUID string) {
		obs, skip, err := quotaUsageObserveScope(ctx, db, folderUID)
		switch {
		case err != nil:
			log.Printf("contentd quota usage: wake observation of %s failed: %v", folderUID, err)
		case skip != nil:
			log.Printf("contentd quota usage: %s %s (scope %s) skipped on wake: %s: %s",
				skip.Layer, skip.SubjectUID, skip.ScopeUID, skip.Reason, skip.Detail)
		default:
			log.Printf("contentd quota usage: wake observed %s %s (scope %s) = %d bytes at %s",
				obs.Layer, obs.SubjectUID, obs.ScopeUID, obs.Bytes, obs.Dir)
		}
	}
	observe() // 首轮立即:台账在 boot 即就绪,闸的消费方不留证据真空
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			observe()
		case uid := <-wake:
			uids := []string{uid}
			seen := map[string]bool{uid: true}
		drain:
			for {
				select {
				case more := <-wake:
					if !seen[more] {
						seen[more] = true
						uids = append(uids, more)
					}
				default:
					break drain
				}
			}
			sort.Strings(uids) // 确定序:同轮唤醒的观察次序不随到达顺序漂移
			for _, u := range uids {
				if ctx.Err() != nil {
					return
				}
				observeScope(u)
			}
		}
	}
}

// storageRootsResolver 实现 files.RootResolver(naslo-oivm.3 写面根寻址事
// 实源):rootId(spc-*)→ 绑定宿主路径,与读面 storageRootsGateway.open
// 同一事实源(storage.GetBinding)同一词形——绑定缺席/空路径 typed
// NOT_FOUND(不可寻址,不泄露目录存在性)。
type storageRootsResolver struct {
	db *sqlite.DB
}

var _ files.RootResolver = storageRootsResolver{}

// 身份半边恒在(naslo-m3p0i):生产寻址源必须能回答「账本登记的根对象是
// 谁」——files 域钉扎后据此核对,同路径替身根 typed 拒绝。断言钉住:将来
// 换寻址源而漏掉身份半边时这里编译即红,不靠「测试替身也不实现」蒙混。
var _ files.RootAnchorResolver = storageRootsResolver{}

// dirAnchorOf 把绑定的目录身份词解析成 Files 根锚。dir: 前缀钉住身份来源
// 是目录观察(assembly/roots.go observeRootDir 铸造「dir:<dev>:<ino>」,与
// 协议面 servicepathauthority.go 同一词汇);非 dir: 词(托管空间的 fs UUID
// 等)= 无目录锚可比,ok=false;dir: 词而形不对 = 存储完整性事实(typed
// INTERNAL,不当作无锚放行——纪律 5)。
func dirAnchorOf(fsUUID, rootID string) (files.RootAnchor, bool, error) {
	rest, ok := strings.CutPrefix(fsUUID, "dir:")
	if !ok {
		return files.RootAnchor{}, false, nil
	}
	devS, inoS, ok := strings.Cut(rest, ":")
	dev, derr := strconv.ParseInt(devS, 10, 64)
	ino, ierr := strconv.ParseInt(inoS, 10, 64)
	if !ok || derr != nil || ierr != nil || strings.Contains(inoS, ":") {
		return files.RootAnchor{}, false, errs.E(errs.CodeInternal,
			"files: the registered root identity is malformed", "rootId", rootID)
	}
	return files.RootAnchor{Dev: dev, Ino: ino}, true, nil
}

// RootAnchor 实现 files.RootAnchorResolver:写面钉扎后的根身份核对消费
// (与 RootPath 同一事实源同一词形——不可寻址根 typed NOT_FOUND)。
func (r storageRootsResolver) RootAnchor(ctx context.Context, rootID string) (files.RootAnchor, bool, error) {
	binding, err := storage.GetBinding(ctx, r.db, rootID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return files.RootAnchor{}, false, errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
		}
		return files.RootAnchor{}, false, err
	}
	return dirAnchorOf(binding.FsUUID, rootID)
}

func (r storageRootsResolver) RootPath(ctx context.Context, rootID string) (string, error) {
	binding, err := storage.GetBinding(ctx, r.db, rootID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
		}
		return "", err
	}
	host := strings.TrimSpace(binding.Path)
	if host == "" {
		return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	return host, nil
}

func (r storageRootsResolver) RootPaths(ctx context.Context) (map[string]string, error) {
	bindings, err := storage.ListBindings(ctx, r.db)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(bindings))
	for _, b := range bindings {
		if host := strings.TrimSpace(b.Path); host != "" {
			out[b.SpaceUID] = host
		}
	}
	return out, nil
}

// storageRootsGateway 把 api.FileGateway 的 rootID 判定接到 Storage 直寻
// 上(naslo-oivm.2,§5.1「每次访问重新核对 Storage 根身份、绑定、挂载状态
// 和底层权限」):rootId(spc-*)逐请求 storage.GetBinding → 绑定路径
// OpenRoot(O_NOFOLLOW+fstat 钉扎,符号链接根 typed 拒)→ 账本目录身份锚
// 核对(naslo-m3p0i:钉扎到的必须是登记的那个对象,替身根 typed 拒绝,
// 与协议面同判)→ assembly 既有 FileGateway 投影应答,请求结束即释放锚。
// 装配不持注册根集合。绑定缺席/空路径按未寻址 404 词形拒绝——不泄露
// 目录存在性。
var _ api.FileGateway = storageRootsGateway{}

type storageRootsGateway struct {
	db *sqlite.DB
}

// open 解析、钉扎并核对一根:空间绑定行 → 真实宿主路径 → 逐请求根锚 →
// 账本身份锚比对(比对取自钉扎 fd 的 fstat)。返回的 release 释放本请求
// 的锚(调用方 defer);替身根释放锚后 typed 拒绝,零读取。
func (g storageRootsGateway) open(ctx context.Context, rootID string) (fileGateway, func() error, error) {
	binding, err := storage.GetBinding(ctx, g.db, rootID)
	if err != nil {
		return fileGateway{}, nil, errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	hostRoot := strings.TrimSpace(binding.Path)
	if hostRoot == "" {
		return fileGateway{}, nil, errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	root, err := files.OpenRoot(hostRoot)
	if err != nil {
		return fileGateway{}, nil, err
	}
	if verr := verifyOpenedRootAnchor(binding, rootID, root); verr != nil {
		_ = root.Close()
		return fileGateway{}, nil, verr
	}
	return fileGateway{Root: root, RootID: rootID}, root.Close, nil
}

// verifyOpenedRootAnchor 核对已钉扎的根就是绑定行登记的那个目录(比对
// 取自钉扎 fd 的 fstat;读面 open 之外的两个直开点——恢复目标校验、文件
// 历史寻址——消费同一判定,三处与写面、协议面同词)。无目录锚的托管空间
// 无可比对象,原样通过。
func verifyOpenedRootAnchor(binding storage.Binding, rootID string, root *files.Root) error {
	anchor, anchored, err := dirAnchorOf(binding.FsUUID, rootID)
	if err != nil {
		return err
	}
	if anchored && !root.Identity().SameObject(files.FileIdentity{Dev: anchor.Dev, Ino: anchor.Ino}) {
		return files.RootIdentityDriftError(rootID)
	}
	return nil
}

func (g storageRootsGateway) StatObject(ctx context.Context, rootID, rel string) (api.ObjectInfo, api.ObjectIdentity, error) {
	gw, release, err := g.open(ctx, rootID)
	if err != nil {
		return api.ObjectInfo{}, api.ObjectIdentity{}, err
	}
	defer func() { _ = release() }()
	return gw.StatObject(ctx, rootID, rel)
}

func (g storageRootsGateway) OpenObject(ctx context.Context, rootID, rel string) (api.ObjectHandle, error) {
	gw, release, err := g.open(ctx, rootID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = release() }()
	return gw.OpenObject(ctx, rootID, rel)
}

func (g storageRootsGateway) ListDir(ctx context.Context, rootID, rel, after string, limit int) (
	[]api.DirEntry, string, bool, api.ObjectIdentity, error) {
	gw, release, err := g.open(ctx, rootID)
	if err != nil {
		return nil, "", false, api.ObjectIdentity{}, err
	}
	defer func() { _ = release() }()
	return gw.ListDir(ctx, rootID, rel, after, limit)
}

// ListDirOrdered 实现 api.FileListSorter(naslo-nub6p):绑定钉扎后投影到
// assembly 既有 adapter(排序键/方向词形由域再校验),请求结束释放锚。
func (g storageRootsGateway) ListDirOrdered(ctx context.Context, rootID, rel, after string, afterValue int64, limit int, sort, order string) (
	[]api.DirEntry, string, int64, bool, api.ObjectIdentity, error) {
	gw, release, err := g.open(ctx, rootID)
	if err != nil {
		return nil, "", 0, false, api.ObjectIdentity{}, err
	}
	defer func() { _ = release() }()
	return gw.ListDirOrdered(ctx, rootID, rel, after, afterValue, limit, sort, order)
}

var _ api.FileListSorter = storageRootsGateway{}

// storageRootsSource 实现 api.FilesRootsSource(naslo-oivm.2,§6.2「Files
// …显示当前主体有效读写授权覆盖的全部 Storage,并标注父子嵌套关系」):
// EffectiveStorageRW 的诚实投影——admin 全部有绑定空间,普通主体直接
// 授权 ∪ 组授权 ∪ 继承(域求值,本面零复制);嵌套标注按绑定路径前缀
// (段边界,相等不算后代——与域继承判定同一纪律)取「可见集内」的最长
// 前缀父。空集是诚实空态(无任何 Storage),绝不造默认根。条目按
// (名称, uid) 字典序,确定性。
type storageRootsSource struct {
	db *sqlite.DB
}

var _ api.FilesRootsSource = storageRootsSource{}

func (s storageRootsSource) ListRoots(ctx context.Context, principal string) ([]api.FilesRootEntry, error) {
	covered, err := storage.EffectiveStorageRW(ctx, s.db, principal)
	if err != nil {
		return nil, err
	}
	if len(covered) == 0 {
		return []api.FilesRootEntry{}, nil
	}
	spaces, err := storage.ListSpaces(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("contentd: files roots source: list spaces: %w", err)
	}
	names := make(map[string]string, len(spaces))
	for _, sp := range spaces {
		names[sp.UID] = sp.Name
	}
	bindings, err := storage.ListBindings(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("contentd: files roots source: list bindings: %w", err)
	}
	paths := make(map[string]string, len(bindings))
	for _, b := range bindings {
		if p := strings.TrimSpace(b.Path); p != "" {
			paths[b.SpaceUID] = filepath.Clean(p)
		}
	}
	// 真实路径每请求解析一次(naslo-ukf44 腿③接线):祖先判定只认 storage
	// 域的单点裁决;逐对解析会在 n 个空间上退化成 n² 次 EvalSymlinks,
	// ListRoots 是 Files 每次列目录都走的路径。
	real := storage.ResolveBindingPaths(paths)
	out := make([]api.FilesRootEntry, 0, len(covered))
	for uid := range covered {
		out = append(out, api.FilesRootEntry{
			ID:          uid,
			Name:        names[uid],
			NestedUnder: longestCoveredPrefix(uid, real, covered),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Name < b.Name || (a.Name == b.Name && a.ID < b.ID)
	})
	return out, nil
}

// longestCoveredPrefix 返回 uid 在可见集内的父空间 id:其真实路径是本空间
// 真实路径的严格段边界前缀(相等不算后代)且父自身也被覆盖;平局取最深,
// 同深按 id 定序。真实路径由 storage.ResolveBindingPaths 每请求解析一次
// 后传入(naslo-ukf44 腿③接线:祖先关系只有 storage 域一个裁判——授权继
// 承、拓扑投影、销毁预检与本标注同一判定)。任一侧真实路径不可证(未装
// 载/解析失败,real 中缺席)= 祖先关系不可证 → 不参与,不落字面前缀回退
// (与 EffectiveStorageRW「解析失败不继承」同一纪律)。
func longestCoveredPrefix(uid string, real map[string]string, covered map[string]struct{}) string {
	own, ok := real[uid]
	if !ok {
		return ""
	}
	bestID, bestReal := "", ""
	for candidate := range covered {
		if candidate == uid {
			continue
		}
		p, ok := real[candidate]
		if !ok || !storage.RealUnderAncestor(own, p) {
			continue
		}
		if bestReal == "" || len(p) > len(bestReal) || (len(p) == len(bestReal) && candidate < bestID) {
			bestID, bestReal = candidate, p
		}
	}
	return bestID
}

// filesReadAuthorizer 是 files 读面 API 的逐请求授权门(naslo-oivm.2 重锚;
// 判定链与 nasd wiring.go 同款,纪律说明保留):
//
//	词汇门(仅 files.read)
//	→ 主体门(auth 文件 store 可解析,DB 触达,读失败与未命中同样 fail-closed)
//	→ 行门(principals 行 ACTIVE,§6.1 生命周期权威逐次读)
//	→ Storage 门(storage.AuthorizeStorageRW:rootId 必须是空间——非空间
//	  id typed NOT_FOUND,不泄露目录存在性;主体有效授权未覆盖 typed
//	  PERMISSION_DENIED。§5.1「Files 与 SMB 使用同一 Storage 有效授权计算
//	  结果」——admin 全局权利、直接授权、组授权与父级继承全部在域求值内,
//	  零缓存逐请求读库)
//
// 判定对象是 Storage(rootId),rel 是对象轴不参与授权(Storage 授权覆盖
// 完整 Storage 范围,§6.2 不提供逐文件授权)。本面的内核强制在逐请求钉
// 扎根数据面(OpenRoot O_NOFOLLOW+fstat + 逐段 openat + 子项 dev 复验)。
type filesReadAuthorizer struct {
	db    *sqlite.DB
	creds *auth.Store
}

var _ api.FilesReadAuthorizer = filesReadAuthorizer{}

func (a filesReadAuthorizer) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	if principal == "" || action != api.FilesReadAction {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files read authorization refused", "action", action)
	}
	if _, ok, err := a.creds.LookupUID(ctx, principal); err != nil || !ok {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files read authorization refused", "principal", principal)
	}
	p, err := identity.GetPrincipal(ctx, a.db, principal)
	if err != nil || p.State != identity.StateActive {
		return errs.E(errs.CodePermissionDenied,
			"contentd: files read authorization refused", "principal", principal)
	}
	return storage.AuthorizeStorageRW(ctx, a.db, principal, rootID)
}

// notificationRuleAdapter 实现 api.RuleStore(naslo-04v;域规则动词经消费
// 者小接口进入,装配逐字段投影;principal 逐字下沉为 notify.AuditContext)。
type notificationRuleAdapter struct {
	svc *notify.Service
}

func (a notificationRuleAdapter) ListNotificationRules(ctx context.Context) ([]api.NotificationRule, error) {
	rules, err := a.svc.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.NotificationRule, len(rules))
	for i, r := range rules {
		out[i] = projectNotifyRule(r)
	}
	return out, nil
}

func (a notificationRuleAdapter) AddNotificationRule(ctx context.Context, principal string, spec api.NotificationRuleSpec) (api.NotificationRule, error) {
	r, err := a.svc.AddRule(ctx, notify.Rule{
		Name:      spec.Name,
		Recipient: spec.Recipient,
		Channel:   spec.Channel,
		Selector: notify.Selector{
			Severities:    spec.Selector.Severities,
			Kinds:         spec.Selector.Kinds,
			SubjectPrefix: spec.Selector.SubjectPrefix,
		},
	}, notify.AuditContext{Source: notify.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.NotificationRule{}, err
	}
	return projectNotifyRule(r), nil
}

func (a notificationRuleAdapter) RemoveNotificationRule(ctx context.Context, principal, uid string) error {
	return a.svc.RemoveRule(ctx, uid, notify.AuditContext{Source: notify.AuditSourceAPI, ActorID: principal})
}

// projectNotifyRule 是域 Rule → api DTO 的逐字段投影(纯函数,钉测直喂)。
func projectNotifyRule(r notify.Rule) api.NotificationRule {
	return api.NotificationRule{
		UID:       r.UID,
		Name:      r.Name,
		Recipient: r.Recipient,
		Channel:   r.Channel,
		Selector: api.NotificationRuleSelector{
			Severities:    r.Selector.Severities,
			Kinds:         r.Selector.Kinds,
			SubjectPrefix: r.Selector.SubjectPrefix,
		},
		CreatedAt: notifyAbsentTime(r.CreatedAt),
		UpdatedAt: notifyAbsentTime(r.UpdatedAt),
	}
}

// smtpNotifier 实现 notify.Notifier(archtest 规则 (d):platform 不 import
// domain,消费者侧小接口的投影缝在本组合根闭合)。
type smtpNotifier struct {
	sender *smtpmail.Sender
}

func (n smtpNotifier) Send(ctx context.Context, ntf notify.Notification) error {
	return n.sender.Send(ctx, smtpMessageFromNotification(ntf))
}

// smtpMessageFromNotification 是域载荷 → SMTP 消息的逐字段投影(纯函数,
// 钉测直喂):幂等键是 at-least-once 去重的合同文本,渠道端按键识别重发。
func smtpMessageFromNotification(ntf notify.Notification) smtpmail.Message {
	return smtpmail.Message{
		To:             ntf.Recipient,
		Subject:        ntf.Title,
		Body:           ntf.Body,
		IdempotencyKey: ntf.IdempotencyKey,
	}
}

// webhookNotifier 实现 notify.Notifier:域载荷逐字段投影为 webhook.Payload
// (§11.3「通知只携带非敏感提示」——载荷形状即裁决)。
type webhookNotifier struct {
	poster *webhook.Poster
}

func (n webhookNotifier) Send(ctx context.Context, ntf notify.Notification) error {
	return n.poster.Send(ctx, webhookPayloadFromNotification(ntf))
}

// webhookPayloadFromNotification 是域载荷 → webhook 载荷的逐字段投影。
func webhookPayloadFromNotification(ntf notify.Notification) webhook.Payload {
	return webhook.Payload{
		IdempotencyKey: ntf.IdempotencyKey,
		Kind:           string(ntf.Kind),
		IncidentKey:    ntf.IncidentKey,
		Title:          ntf.Title,
		Body:           ntf.Body,
		Severity:       string(ntf.Severity),
		SubjectRef:     ntf.SubjectRef,
		Recipient:      ntf.Recipient,
		Occurrences:    ntf.Occurrences,
	}
}

// deviceResolver 把站内收件人解析为其已登记的推送设备(naslo-uty.10)。
type deviceResolver func(ctx context.Context, principal string) ([]notify.Device, error)

// deviceRevoker 用 provider 的设备失效结果撤销当前 principal 的关联行。
type deviceRevoker func(ctx context.Context, principal, deviceID string) error

// pushNotifier 实现 notify.Notifier(naslo-tyca):Send 时按 principal 解析
// 设备,向配置好的 provider 逐台发送严格五键 data-only payload。空设备集
// 合成功;provider 明确报告令牌注销时先按 principal 删除设备关联。
type pushNotifier struct {
	sender  *push.Sender
	devices deviceResolver
	revoke  deviceRevoker
}

func (n pushNotifier) Send(ctx context.Context, ntf notify.Notification) error {
	devices, err := n.devices(ctx, ntf.Recipient)
	if err != nil {
		return fmt.Errorf("contentd: push: resolve devices for %q: %w", ntf.Recipient, err)
	}
	for _, d := range devices {
		if err := n.sender.Send(ctx, d.Token, pushPayloadFromNotification(ntf)); err != nil {
			if push.IsUnregistered(err) {
				if revokeErr := n.revoke(ctx, ntf.Recipient, d.ID); revokeErr != nil && !errs.Is(revokeErr, errs.CodeNotFound) {
					return &notify.PermanentSendError{Reason: "push device removal after provider rejection failed"}
				}
				continue
			}
			return fmt.Errorf("contentd: push: %w", err)
		}
	}
	return nil
}

// pushPayloadFromNotification 将站内记录收窄为 provider data-only 契约。
// 设备 token 只传到 provider 的路由字段,不进入自定义 payload。
func pushPayloadFromNotification(ntf notify.Notification) push.Payload {
	return push.Payload{
		UID: ntf.UID, Kind: string(ntf.Kind), Severity: string(ntf.Severity),
		Title: ntf.Title, Body: ntf.Body,
	}
}

// pushDeviceStoreAdapter 实现 api.PushDeviceStore(naslo-uty.10,archtest
// 规则 (e):api 不 import 域,投影在组合根)。principal 由 api 面从会话取
// (自助面),逐字交给域动词;typed 拒绝逐字透传。
type pushDeviceStoreAdapter struct {
	svc *notify.Service
}

func (a pushDeviceStoreAdapter) ListPushDevices(ctx context.Context, principal string) ([]api.PushDevice, error) {
	devices, err := a.svc.ListDevices(ctx, principal)
	if err != nil {
		return nil, err
	}
	out := make([]api.PushDevice, len(devices))
	for i, d := range devices {
		out[i] = projectPushDevice(d)
	}
	return out, nil
}

func (a pushDeviceStoreAdapter) RegisterPushDevice(ctx context.Context, principal string, spec api.PushDeviceSpec) (api.PushDevice, error) {
	d, err := a.svc.RegisterDevice(ctx, principal, spec.Token, spec.Label)
	if err != nil {
		return api.PushDevice{}, err
	}
	return projectPushDevice(d), nil
}

func (a pushDeviceStoreAdapter) DeregisterPushDevice(ctx context.Context, principal, id string) error {
	return a.svc.DeregisterDevice(ctx, principal, id)
}

// projectPushDevice 是域 Device → api DTO 的逐字段投影(纯函数,钉测直
// 喂):时间渲染 jsonx.FormatTime,零值落空串(notifyAbsentTime 同款纪律)。
func projectPushDevice(d notify.Device) api.PushDevice {
	return api.PushDevice{
		ID:        d.ID,
		Principal: d.Principal,
		Token:     d.Token,
		Label:     d.Label,
		CreatedAt: notifyAbsentTime(d.CreatedAt),
		UpdatedAt: notifyAbsentTime(d.UpdatedAt),
	}
}

// ValidatePlainListenAddr 导出监听门给 cmd/contentd 的 serve(纯校验,零
// 副作用)。
func ValidatePlainListenAddr(addr string) error {
	return validatePlainListenAddr(addr)
}
