//go:build linux

package main

// harness.go — e2e 真后端装配(naslo-53j.3 B 流)。
//
// 形态(naslo-mht4,nasd 退役):本进程是 contentd 形态的单进程替身——
// 内容面在生产词汇的原生前缀上(setup/login/files/uploads/events/
// identity accounts 等,与 contentcore.Build 的 routes 表同源),管理
// 面只以 /api/v1/manager/* 前缀存在(两进程部署里浏览器经 contentd 的
// 同源代理到达 Manager 的唯一形状)。进程内没有别名折回腿:nasd 的
// managerPrefixAlias 随合一装配退役,管理面前缀不再是第二入口。
//
// 与真两进程的分工(按既有结构裁决):真 cmd/contentd + 真 cmd/nas-
// manager 的浏览器级腿(同源代理、Manager 停 → typed 503、台账跨库协
// 调)由 web/e2e 的 manager-split 项目钉死(manager-split-supervisor.sh
// 拉起生产二进制,naslo-ousq);本 harness 的 /api/v1/manager/* 下挂的
// 是罐头管理面(sharing/storage 观察 + apps 生命周期,e2e 专属装配),
// 服务于桌面管理 UI 腿的确定性驱动——它们模拟的是「管理面在场」的部
// 署,不是 Manager 进程本身。
//
// 组装清单(全部真实领域实现,唯一例外是向导存储步的罐头设备与 -faults
// 注入面):
//
//	sqlite.Open(Bootstrap) 控制库 → auth.Bootstrap/NewSessionStore 身份
//	→ bootstrap.NewService(+AdminProvisioner)→ api.NewLoginService(密码
//	登录 naslo-3oc,持久限流账本;naslo-ousq 起注入 AdminRole 投影登录
//	role)→ api.NewSetupService(罐头 prober)→ api.NewIdentityAdminService
//	(naslo-ousq,用户/组管理面——普通用户腿的第二会话由此造出)→
//	events.Bus → files.OpenRoot 真 fd 视根 → api.NewFilesService(真
//	datapath 适配器)→ files.NewUploadServiceOn 真 upload 服务 →
//	api.NewUploadsRouter(真网关适配器 + 总线发布器;tus + adjudicate
//	单面终态,旧私有协议词 404,naslo-gwd3)→ api.NewEventsService(SSE
//	出口)→ SPA。
//
// 身份侧与 files/uploads 的类型投影适配器(bootstrapIssuer/sessionResolver/
// adminProvisioner/passwordAuthenticator/sessionIssuer/loginLimiter/
// fileGateway/uploadGateway/passkey)与生产装配同源:单一实现在
// internal/assembly(naslo-qko 收敛,原 naslo-uww/naslo-3oc/naslo-226/
// naslo-bnw 各自的 harness 复制全部摘除),投影纪律一致:typed 拒绝逐字
// 透传,ObjectHandle.Identity 取自打开 fd 的 fstat(NX-0446 比较轴),
// domain 不被 api 认识(archtest (b):api 不 import domain,装配层做类型
// 投影)。本进程专属的形态(罐头 prober、-faults 注入状态与 files 故障
// 注入门 faultFileGateway、媒体/apps 容器装配、自签 TLS)留在 e2e。

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"naslo/internal/api"
	"naslo/internal/appstream"
	"naslo/internal/assembly"
	"naslo/internal/domain/files"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/bootstrap"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/operation"
	"naslo/internal/platform/hw"
	"naslo/internal/sqlite"
)

// 控制面资源在数据目录下的文件名——单一事实来源在 internal/assembly
// (naslo-qko 收敛:与 cmd/nasd 生产装配同一套落点词汇);harness 只保留
// 自己的两个专属词。
const (
	// stagingSegment 与 domain files.stagingNamespace 同值——域不导出该
	// 常量,harness 只在故障注入的路径分类里用(见 faults.go)。
	stagingSegment = ".naslo-staging"
	// e2eRootID 是唯一注册的文件根 id(files 事件与上传提示都用它)。
	e2eRootID = "spc-e2e"
)

// HarnessConfig 是装配输入。
type HarnessConfig struct {
	// DataDir 是数据目录(控制库、身份 store、向导状态、files 视根)。
	DataDir string
	// Faults 挂载 /e2e/faults 故障注入端点(仅测试进程)。
	Faults bool
	// NoManager 是 Core-only 部署形态(naslo-rpjx Phase 3;naslo-mht4 起
	// 语义 = 不携带管理面):/api/v1/manager/* 命名空间不挂载——单进程
	// 替身对「不起 nas-manager」的表达,capabilities 不报 manager 行,
	// 管理前缀落 BuildMux 的 /api/v1 兜底 typed 404。web e2e 对同一
	// dist 钉「无管理入口、不加载管理模块、管理前缀 404」的腿。
	NoManager bool
	// WebAuthnRPID/WebAuthnOrigins 是 passkey 面(naslo-bnw)的依赖方
	// 事实:RPID 必须是可注册域(库拒绝 IP 字面量——127.0.0.1 不能作
	// RPID,浏览器腿走 https://localhost:<port>);origins 是浏览器
	// 实际使用的 origin 集合,逐字匹配。由 main.go 从 -addr 导出。
	WebAuthnRPID    string
	WebAuthnOrigins []string
}

// Harness 是装配完成的 e2e 后端。
type Harness struct {
	// Handler 是组装后的 HTTP 路由(向导 + files + uploads + events +
	// SPA + GET /healthz,及可选 /e2e/faults)。
	Handler http.Handler
	// Close 释放装配持有的进程级资源(files Root fd、控制库连接池、总线
	// 订阅);幂等。
	Close func() error

	store    *auth.Store
	sessions *auth.SessionStore
	bus      *events.Bus
	root     *files.Root
	db       *sqlite.DB
	faults   *faultState
	apps     *appsAssembly // nil = apps 模式未开启(NASLO_E2E_APPS!=1)
}

// BootstrapToken 返回 auth store 的首装 bootstrap token(64 hex)。它是
// bearer 凭据:只经 main.go 的启动事实出口呈现,不进 Handler、不进日志。
func (h *Harness) BootstrapToken() string { return h.store.AdminToken() }

// newHarness 组装 e2e 后端全部模块。任何一步失败都关闭已打开的资源再
// 上抛——启动失败的进程不留连接池(wiring.go 同纪律)。
func newHarness(cfg HarnessConfig) (*Harness, error) {
	dir := cfg.DataDir
	if dir == "" {
		return nil, errs.E(errs.CodeInternal, "nasd-e2e: harness requires a data directory")
	}
	faults := newFaultState()

	// appnet 隔离腿类注册+Seal(naslo-b6o,cmd/nasd registerAndSealCommandClasses
	// 同款姿势):podman + /run/user/<uid> + nft 三事实齐备才注册,缺一 =
	// 诚实缺席(使用时 typed EXEC_CLASS_UNREGISTERED)。harness 当前没有
	// apps.Runtime 装配(与生产同欠,激活条件见 cmd/nasd/wiring.go 挂点
	// 注释)——注册是装配事实,让 harness 进程与生产同批持有这条缝,后续
	// apps 装配落地时零域改动。
	registerAppnetIsolationClass()

	// Bootstrap=true:e2e 冷启动必须能创建控制库(与生产 serve 首装同型)。
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(dir, assembly.ControlDBFileName),
		Bootstrap: true,
	})
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: open control database: %w", err)
	}
	closeDB := sync.OnceValue(db.Close)
	fail := func(err error) (*Harness, error) {
		_ = closeDB()
		return nil, err
	}

	// 确定性空间种子(naslo-53j.4 e2e 前置):vault(Managed,drift)+
	// archive(External)。复用运行中 harness 时库非空,自动跳过。
	// vault 的 ledger uid 回传给根寻址(naslo-5ms8):files 与共享文件夹
	// 面必须寻址同一空间,回收站策略才有锚。
	vaultUID, err := seedStorageSpaces(db, filepath.Join(dir, assembly.ViewRootDirName))
	if err != nil {
		return fail(err)
	}

	// 共享实例登记种子(见 storage_seed.go seedSharingInstances):罐头
	// manager 面下 provider_instances 为空会让共享绑定表单停在诚实空态,
	// 「导入→开 SMB/NFS」的 UI 全链腿无从起步。
	if err := seedSharingInstances(db, dir); err != nil {
		return fail(err)
	}

	// 密封主钥(naslo-avp):凭据材料经 MasterKey/SealSecret 密封落库,
	// 装配先于 auth.Bootstrap 取钥(与生产 wiring.go 同款落点词汇与失败
	// 收尾;O_EXCL 幂等,重启复用同一钥)。
	authMK, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		return fail(fmt.Errorf("nasd-e2e: identity master key: %w", err))
	}
	store, err := auth.Bootstrap(dir, db, authMK)
	if err != nil {
		return fail(fmt.Errorf("nasd-e2e: identity credential store: %w", err))
	}
	sessions, err := auth.NewSessionStore(store, db)
	if err != nil {
		return fail(fmt.Errorf("nasd-e2e: session store: %w", err))
	}
	bSvc, err := bootstrap.NewService(store, bootstrap.NewSessionIssuer(sessions), &assembly.AdminProvisioner{DB: db})
	if err != nil {
		return fail(fmt.Errorf("nasd-e2e: bootstrap service: %w", err))
	}

	// Media 装配(naslo-6xx.6.2):NASLO_E2E_MEDIA=1 显式开启——harness 内
	// 起真 jellyfin 容器并挂 /api/media(媒体装配细节与诚实边界见 media.go
	// 文件头);未开启 = 不挂载,web/e2e 的媒体腿以 404 门自行跳过。开启时
	// 装配 fail-closed(容器/镜像/ffmpeg 缺一即红)。授予钩子让登录/首装
	// 的每个新 session 同步建立媒体会话(罐头供给决策,全真上游写)。
	var media *mediaAssembly
	var loginIssuer api.LoginSessionIssuer = assembly.SessionIssuerAdapter{Sessions: sessions}
	var bootstrapIssuer api.BootstrapIssuer = assembly.BootstrapIssuerAdapter{Svc: bSvc}
	if mediaModeEnabled() {
		media, err = newMediaAssembly(db, dir, sessions, store)
		if err != nil {
			return fail(err)
		}
		hook := grantHook(media.grantSession)
		loginIssuer = mediaSessionIssuer{inner: loginIssuer, grant: hook}
		bootstrapIssuer = mediaBootstrapIssuer{inner: bootstrapIssuer, grant: hook}
	}

	// 密码登录面(naslo-3oc,装配交接见 internal/api/auth.go 文件头):
	// 复用 bootstrap 流已构造的同一 auth store/session store,持久限流
	// 账本落 dataDir/login_limits.json;三个域类型经薄适配器满足
	// api.LoginDeps,缺一即拒组装(NewLoginService 启动期红)。limiter
	// 实例提升为局部变量:passkey 登录腿(naslo-bnw)共享同一账本——
	// 两面的失败记同一把 (loginName, peerIP) 键。
	limiter := auth.NewPersistentLoginLimiter(filepath.Join(dir, assembly.LoginLimiterFileName))
	// 主体产品角色事实(naslo-8rqx,cmd/nasd principalAdminRole 同形闭包):
	// 登录响应与向导状态面的 role 投影共源,逐次读不缓存。普通用户腿
	// (naslo-ousq)的浏览器级验证消费这个词——UI 据它裁管理入口。
	principalAdminRole := func(ctx context.Context, uid string) (bool, error) {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return false, err
		}
		return ok && role == identity.RoleAdmin, nil
	}
	loginSvc, err := api.NewLoginService(api.LoginDeps{
		Credentials: assembly.PasswordAuthenticatorAdapter{Store: store},
		Sessions:    loginIssuer,
		Limiter:     assembly.LoginLimiterAdapter{Limiter: limiter},
		AdminRole:   principalAdminRole,
		// TOTP 登录判定(naslo-hm4.2):与 TOTP 管理面同一 store——「能
		// enroll 必有判定面」;此前缺席使绑定的因子在登录面不可见。
		Factors: harnessTOTPJudge{Store: store},
	})
	if err != nil {
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: login surface: %w", err))
	}

	// 身份管理授权门(naslo-ousq,cmd/nasd wiring.go identityAdminAuthorize
	// 同形):reauth 管理族取票与 identity 管理面共用的 admin 角色闭包,
	// principal_roles 行逐次读不缓存。此前 harness 未装配 identity 管理
	// 面时这里是恒拒 fail-closed(naslo-zhop 诚实缺席裁决);管理面自此
	// 装配,门换成生产同款角色判定——缺席的理由消失,假门不保留。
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

	// 重新认证面(naslo-zhop,生产 wiring.go 同款装配的最小 e2e 腿):
	// 口令腿 + 管理 passkey 腿(有 passkey face 时)签发五分钟单次票,
	// 自助凭据族(account.passkey.setup/remove)对普通会话开放。
	// passkey face 先取(依赖顺序 face → reauth → passkey 面,生产
	// wiring.go 同款)。Authorize 与生产同源(上面的角色门):管理族取票
	// (identity.account.* 等)过 admin 角色,自助族按词表绑定会话主体。
	// TOTP 判定与 ledger 是 store 之上的薄投影(与 cmd/nasd
	// surfaces.go/reauth_wiring.go 同形)。
	var passkeyFace *auth.PasskeyFace
	var reauthPasskeys api.PasskeyLoginVerifier
	if cfg.WebAuthnRPID != "" && len(cfg.WebAuthnOrigins) > 0 {
		pkFace, err := store.PasskeyFace(auth.PasskeyConfig{
			RPID: cfg.WebAuthnRPID, RPDisplayName: "Naslo", RPOrigins: cfg.WebAuthnOrigins,
		})
		if err != nil {
			if media != nil {
				_ = media.cleanup()
			}
			return fail(fmt.Errorf("nasd-e2e: passkey face: %w", err))
		}
		passkeyFace = pkFace
		reauthPasskeys = assembly.PasskeyLoginAdapter{Face: pkFace}
	}
	reauthSvc, err := api.NewReauthService(api.ReauthDeps{
		Ledger:    harnessReauthLedger{Store: store},
		Sessions:  assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize: identityAdminAuthorize,
		Passwords: assembly.PasswordAuthenticatorAdapter{Store: store},
		Factors:   harnessTOTPJudge{Store: store},
		Passkeys:  reauthPasskeys,
		Limiter:   assembly.LoginLimiterAdapter{Limiter: limiter},
		TokenHash: auth.TokenHashHex,
	})
	if err != nil {
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: reauthentication surface: %w", err))
	}

	// TOTP 管理面(naslo-hm4.2,生产 wiring.go 同款装配的最小 e2e 腿):
	// 绑定/确认/解除 + 状态读。构造期强制 Judge 与 Reauth(工程纪律 7);
	// Judge 与登录面同一 store——「能 enroll 必有判定面」。
	totpSvc, err := api.NewTOTPService(api.TOTPDeps{
		Manager:  harnessTOTPManager{Store: store},
		Judge:    harnessTOTPJudge{Store: store},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Reauth:   reauthSvc,
		Status:   harnessTOTPStatus{Store: store},
	})
	if err != nil {
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: totp surface: %w", err))
	}

	// 自助改密面(naslo-vurw,生产 wiring.go 同款装配的最小 e2e 腿):
	// naslo-k1f1 的改密旅程在此打真实端点(限流账本与登录面共享)。
	accountPasswordSvc, err := api.NewAccountPasswordService(api.AccountPasswordDeps{
		Passwords: assembly.PasswordAuthenticatorAdapter{Store: store},
		Rotate:    assembly.AccountPasswordAdapter{Store: store},
		Sessions:  assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Limiter:   assembly.LoginLimiterAdapter{Limiter: limiter},
	})
	if err != nil {
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: account password surface: %w", err))
	}

	// passkey 面(naslo-bnw,装配交接见 internal/api/passkey.go 文件头):
	// 同一 store 上的 WebAuthn 动词面 + 同一 limiter(失败记账共享键)+
	// Alerts 静默(harness 未装配 notify 发布器;告警缝的形状与复用由
	// internal/api/passkey_test.go 钉测)。Reauth 消费上面的 reauth 票
	// (naslo-zhop:setup/remove 的步升门)。RPID/origins 缺席时诚实缺席
	// (不挂载;测试进程的装配事实由 main.go 从 -addr 导出)。
	var passkeyHandler http.Handler
	if reauthPasskeys != nil {
		pkSvc, err := api.NewPasskeyService(api.PasskeyDeps{
			Manager:  assembly.PasskeyManagerAdapter{Face: passkeyFace},
			Login:    assembly.PasskeyLoginAdapter{Face: passkeyFace},
			Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
			Issuer:   loginIssuer,
			Limiter:  assembly.LoginLimiterAdapter{Limiter: limiter},
			Reauth:   reauthSvc,
		})
		if err != nil {
			if media != nil {
				_ = media.cleanup()
			}
			return fail(fmt.Errorf("nasd-e2e: passkey surface: %w", err))
		}
		passkeyHandler = pkSvc.Handler()
	}

	// 事件总线:upload 变更提示的发布面与 SSE 出口共用一个实例。
	bus := events.NewBus(events.BusOptions{})

	// files 视根:e2e 数据目录之下的 data/,启动即建;Root 打开并钉扎
	// (O_NOFOLLOW + fstat 锚),保持到进程结束(Close 释放锚)。
	viewRoot := filepath.Join(dir, assembly.ViewRootDirName)
	// files 根寻址的双 id 罐头(naslo-5ms8,files_preview_adapters.go):
	// e2eRootID(窗口默认根,既有 spec 次序契约)+ vault ledger uid(回收
	// 策略锚)——同一视根路径。
	harnessFileRoots := harnessRootResolver{
		rootIDs: map[string]struct{}{e2eRootID: {}, vaultUID: {}},
		path:    viewRoot,
	}
	if err := os.MkdirAll(viewRoot, 0o700); err != nil {
		return fail(fmt.Errorf("nasd-e2e: create view root: %w", err))
	}
	root, err := files.OpenRoot(viewRoot)
	if err != nil {
		return fail(fmt.Errorf("nasd-e2e: open files root: %w", err))
	}
	tokenKeyFile := filepath.Join(dir, assembly.TokenKeyFileName)
	if err := assembly.EnsureTokenKeyFile(tokenKeyFile); err != nil {
		_ = root.Close()
		return fail(err)
	}

	setupSvc, err := api.NewSetupService(api.SetupDeps{
		Bootstrap: bootstrapIssuer,
		Sessions:  assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Storage:   cannedStorageProber{},
		// NoManager 的同一个配置事实(naslo-7unim):-no-manager 形态下
		// /api/v1/manager/* 不挂载,向导据此裁掉依赖管理面的步骤,与生产
		// 装配(contentcore wiring.go 的 cfg.Manager == nil)逐字同源。
		NoManagerPlane: cfg.NoManager,
		// naslo-w1n3:非 admin 会话的向导状态回答剥除管理员身份(生产装配
		// 同款闭包:principal_roles 逐次读,读失败 typed 上抛 fail-closed)。
		AdminRole: principalAdminRole,
		Dir:       filepath.Join(dir, assembly.StateDirName),
	})
	if err != nil {
		_ = root.Close()
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: setup wizard: %w", err))
	}
	engine, err := newHarnessPreviewEngine()
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: files preview engine: %w", err))
	}
	// 归档链路装配(naslo-unoi,naslo-ndr9(a) Playwright 真后端腿):真
	// operation.Runner + 真 files.ArchiveService(与 cmd/nasd wiring.go 同
	// 落点词汇:SpoolRoot 在数据目录之下、发布器走同一事件总线)。runner
	// 的生命周期归 harness:Start 在装配成功后、Close 首位 Stop(等待在途
	// handler 落终态——停靠中的 handler 由 runCtx 取消协作退出,不悬挂
	// 收尾)。SpoolRoot 必须绝对路径(域构造拒绝相对路径),-data-dir 按
	// 相对词形传入时先 absolutize。
	publisher, err := api.NewBusPublisher(bus)
	if err != nil {
		_ = root.Close()
		return fail(err)
	}
	spoolRoot, err := filepath.Abs(filepath.Join(dir, "files-archive-spool"))
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: archive spool root: %w", err))
	}
	runner := operation.NewRunner(db, bus)
	archiveSvc, err := files.NewArchiveService(db, files.ArchiveConfig{
		Roots:      harnessFileRoots,
		Authorizer: harnessArchiveAuthorizer{faults: faults},
		SpoolRoot:  spoolRoot,
		Changed:    publisher,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: archive service: %w", err))
	}
	if err := archiveSvc.RegisterKinds(runner); err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: archive kinds: %w", err))
	}
	// 写面补线(naslo-kid8):同步写动词 + 条件覆盖写 + 批操作。域
	// Service 与读/归档/上传共库,经 RegisterKinds 向既有 runner 注册
	// 批 kind(与 archiveSvc.RegisterKinds 同一 runner,kind 不冲突)。
	writeSvc, err := files.NewService(db, files.Config{
		Roots:       harnessFileRoots,
		Authorizer:  harnessWriteAuthorizer{rootIDs: harnessFileRoots.rootIDs},
		Auditor:     harnessAuditEmitter{},
		YieldWindow: files.DefaultYieldWindow,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: files write service: %w", err))
	}
	if err := writeSvc.RegisterKinds(runner); err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: files write kinds: %w", err))
	}
	// 批量回收站动词(naslo-7wqby):与生产 wiring.go 同款注册。
	if err := writeSvc.RegisterTrashBatchKind(runner); err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: files trash batch kind: %w", err))
	}
	// 回收站面(naslo-5ms8,生产 wiring.go 同款装配的最小 e2e 腿):
	// 列表/入站/恢复/两段清空;purge 两步的 admin 门与内容面 admin 同源。
	trashSvc, err := api.NewTrashService(api.TrashDeps{
		Surface:  trashSurfaceAdapter{svc: writeSvc, db: db, runner: runner},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, rerr := identity.PrincipalRole(context.Background(), db, p.UID)
			if rerr != nil {
				return rerr
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"trash: the purge faces require the admin role", "principal", p.UID)
			}
			return nil
		},
		PolicyAuthorize: func(p api.SessionPrincipal) error {
			role, ok, rerr := identity.PrincipalRole(context.Background(), db, p.UID)
			if rerr != nil {
				return rerr
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"trash: the policy faces require the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: trash surface: %w", err))
	}

	filesSvc, err := api.NewFilesService(api.FilesDeps{
		Gateway: dualRootFileGateway{
			from: vaultUID,
			inner: faultFileGateway{
				// -faults 的 files 故障注入门(e2e 专属缝;生产装配裸用
				// assembly.FileGateway,PreCheck 恒 nil 直通)。作用域判定需要
				// 每次调用的路径标签,而 PreCheck func() error 无 root/path 上
				// 下文(naslo-lme7:全局 once 消费被 6 workers 下任意 files 调
				// 用盗走),故经 faultFileGateway 折算「视根 + rel」再判定。
				inner:  assembly.FileGateway{Root: root, RootID: e2eRootID},
				faults: faults,
				root:   viewRoot,
			},
		},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		RootsSource: harnessRootsSource{entries: []api.FilesRootEntry{
			{ID: e2eRootID, Name: e2eRootID},
			// vault 的产品名即种子名(storage_seed.go;spec 按名字取 uid)。
			{ID: vaultUID, Name: "vault"},
		}},
		TokenKeyFile:   tokenKeyFile,
		Preview:        harnessPreviewSurface{engine: engine},
		ReadAuthorizer: harnessReadAuthorizer{},
		// 归档面(naslo-unoi):download 模式的字节流经会话可撤销的
		// appstream 注册表(cmd/nasd wiring.go 同款 Streams/TokenHash 对)。
		ArchiveGateway: harnessArchiveGateway{svc: archiveSvc},
		// 写面(naslo-kid8):此前 WriteGateway/BatchGateway 缺席,写路由
		// 整族不存在——文档面保存与写动词 e2e 全被 404 挡住。
		WriteGateway: harnessFilesWriteGateway{svc: writeSvc},
		BatchGateway: harnessFilesBatchGateway{svc: writeSvc},
		Streams:      appstream.NewRegistry(),
		TokenHash:    auth.TokenHashHex,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: files surface: %w", err))
	}
	uploads, err := files.NewUploadServiceOn(db, files.UploadConfig{
		// 根寻址缝(e2e 罐头):e2eRootID → 视根路径(vault 种子绑定同一路
		// 径,storage_seed.go)。生产缝是 storageRootsResolver(绑定行)。
		Roots:      harnessFileRoots,
		Authorizer: harnessUploadAuthorizer{},
		// 故障注入经 domain 的真实 UploadHooks 缝(faults.go);-faults 关
		// 闭时 faultState 永不就绪,hooks 恒直通。
		Hooks: uploadFaultHooks(faults),
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: upload service: %w", err))
	}
	// 传输面(与 cmd/nasd wiring.go 同款 api.NewUploadsRouter):tus 词
	// (POST /api/v1/uploads/ 创建 + OPTIONS/HEAD/PATCH/DELETE)进 tus 桥,
	// UNCERTAIN 结算走 POST /{uid}/adjudicate;旧私有协议词(create/chunk/
	// commit/abort、GET 状态)已随 naslo-gwd3 退役,路由器折 typed 404。
	uploadsRouter, err := api.NewUploadsRouter(api.UploadDeps{
		Gateway:  assembly.UploadGatewayAdapter{Svc: uploads},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Events:   publisher,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: uploads surface: %w", err))
	}
	logoutSvc, err := api.NewLogoutService(api.LogoutDeps{
		Sessions: assembly.SessionRevokerAdapter{Sessions: sessions},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: logout surface: %w", err))
	}
	// 操作读/取消面(naslo-unoi):web 归档取消腿(cancelOperation)与
	// 终态观察(getOperation)的真实依赖;与 cmd/nasd wiring.go 同形状
	// (读直连域查询面、取消经绑定账本,适配器在 archive.go)。属主
	// 鉴别(naslo-gzhd)同判:Admin 谓词逐次读 principal_roles
	// (setup 面的 AdminRole 同姿势),读失败 typed 上抛 fail-closed。
	operationsSvc, err := api.NewOperationsService(api.OperationsDeps{
		Surface: harnessOperationsSurface{
			store:  operation.NewStore(db),
			runner: runner,
			ledger: newHarnessCancelLedger(),
		},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Admin:    principalAdminRole,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: operations surface: %w", err))
	}
	// 逐主体可见性门(naslo-x61j,与 cmd/nasd 生产装配同一判定链;
	// naslo-gu7l 起为覆盖集形状,求值拆在总线互斥量之外):
	// files.changed 的 rootId 落在主体有效 RW 覆盖集内才投递,域求值
	// (storage.EffectiveStorageRW)单点。罐头世界豁免:e2eRootID
	// 是 harnessRootResolver 的罐头视根,没有 space_bindings 行——域语义
	// 「无绑定空间对任何主体不可达」会把全部 files.changed 帧判不可见,
	// SSE 重列永不触发;罐头根对已认证会话世界可见(与罐头 roots 解析同
	// 一信任级别),其余 rootID 仍走域求值。
	eventsSvc, err := api.NewEventsService(api.EventsDeps{
		Bus:       bus,
		Sessions:  assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		TokenHash: auth.TokenHashHex,
		// 会话存续复验缝(naslo-g9yb,与 cmd/nasd 生产装配同形状——生产
		// 闭包是 cmd/nasd 的 sseSessionProbe,本组合根不能 import 它,同
		// 形内联):SessionAlive 哈希行只读判定,读失败留流下一拍重验。
		SessionProbe: func(sessionID string) error {
			alive, err := sessions.SessionAlive(context.Background(), sessionID, time.Now())
			if err != nil {
				return nil // 行读失败不是已验证的会话消亡;下一拍重验(生产同裁决)
			}
			if !alive {
				return errs.E(errs.CodeUnauthorized,
					"nasd-e2e: the session riding this event stream is no longer alive")
			}
			return nil
		},
		StorageCoverage: func(ctx context.Context, principal string) (map[string]struct{}, error) {
			covered, err := storage.EffectiveStorageRW(ctx, db, principal)
			if err != nil {
				return nil, err
			}
			if principal != "" {
				if _, ok := covered[e2eRootID]; !ok {
					covered[e2eRootID] = struct{}{}
				}
			}
			return covered, nil
		},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: events surface: %w", err))
	}
	// 会话撤销拆流(与 cmd/nasd 生产装配同形状):空哈希 = 该主体全部
	// 会话消亡的全量传播(auth OnRevoke 契约:禁用/恢复世界;naslo-6xx.9),
	// 逐会话哈希在撤销后已不可枚举,活动流按主体维度关
	// ClosePrincipalStreams;非空哈希照旧逐会话关 CloseSession。
	sessions.OnRevoke(func(principalUID, tokenHash string) {
		if tokenHash == "" {
			eventsSvc.ClosePrincipalStreams(principalUID)
			return
		}
		eventsSvc.CloseSession(tokenHash)
	})
	// 共享目录/存储观察面(naslo-axg):与 cmd/nasd 生产装配同源的投影
	// 适配(internal/assembly)。磁盘观察走真实协调器(按需新鲜化,e2e
	// 只在场景命中时才触发扫描;协调器装配是本组合根自建,见
	// storage_sharing_adapters.go——生产腿带 udev 屏障,harness 刻意零 exec)。
	sharingSvc, err := api.NewSharingService(api.SharingDeps{
		Surface:  assembly.SharingSurface{DB: db},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		// 实例读面罐头(见 sharing_instances.go):登记清单 + 影响预检的
		// 静态面。缺席 = 实例级路由不挂载,共享绑定表单落诚实空态。
		Instances: harnessSharingInstances{db: db},
		// 角色门与生产装配同判(naslo-t80):写族与实例范围授权 admin-only;
		// principal_roles 行逐次读不缓存。
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"sharing: shared folder management requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: sharing surface: %w", err))
	}
	storageSvc, err := api.NewStorageService(api.StorageDeps{
		Spaces:   assembly.StorageSpaceSurface{DB: db},
		Disks:    assembly.StorageDiskSurface{Coord: newDeviceScanCoordinator(&hw.Real{}, dir)},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		// naslo-pkod:与生产同款空间基线管理角色门,逐次读取当前角色。
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"storage: baseline confirmation requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: storage surface: %w", err))
	}
	// 目录资源登记面 + 共享目录事实面(naslo-rmmf,GAP-02):Core
	// /api/v1/roots* 族的权威写面——生产 contentd 的同款装配(assembly
	// 面提升后与本罐头进程共用同一投影,单进程 harness 不再是「只有罐头
	// 管理面」的形状)。manager = nil(单进程无 Manager 台账可查,删除的
	// 跨库预检腿缺席是可证明的部署事实)。admin 角色门与生产同判。
	rootsSvc, err := api.NewRootsService(api.RootsDeps{
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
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
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: roots surface: %w", err))
	}
	foldersSvc, err := api.NewRootsFoldersService(api.RootsFoldersDeps{
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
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
		Surface: assembly.RootFoldersSurface{DB: db},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: root folders surface: %w", err))
	}
	// 用户/组管理面(naslo-ousq):harness 挂 identity accounts/groups 两
	// 棵子树(PROTOCOL 供给腿缺席,api 面即拒——与 cmd/contentd 同形),
	// 普通用户腿的 e2e 由此造出第二会话:管理员经 reauth 票创建 USER、
	// 建立本地口令,普通用户走密码登录。生产适配器直接复用
	// (internal/assembly,cmd/nasd 同一批):域写面 + 同事务审计 +
	// D-12 凭据建立,零测试后门。会话门 + 上面的 admin 角色门;
	// reauth 消费共享的 reauthSvc(管理动词逐票重认证,生产同契约)。
	identityAdminSvc, err := api.NewIdentityAdminService(api.IdentityAdminDeps{
		Surface:     assembly.UserAdminAdapter{DB: db},
		Credentials: assembly.CredentialAdminAdapter{Store: store},
		Sessions:    assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Authorize:   identityAdminAuthorize,
		Reauth:      reauthSvc,
		Audit:       assembly.IdentityAuditAdapter{DB: db},
		// 纯 IP 限流键管理清账(naslo-uig20):登录面同一 limiter 实例。
		LoginLimitClear: assembly.LoginLimiterAdapter{Limiter: limiter},
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: identity admin surface: %w", err))
	}
	// Apps 面装配(naslo-ufl):NASLO_E2E_APPS=1 显式开启——harness 内
	// 起 container.Provider + 隔离门控 Runtime(生产同形状,appswiring.go
	// 文件头);未开启 = 不挂载,apps 腿以 404 门自行跳过。开启时装配
	// fail-closed(docker 缺席即红,media 同款硬前提)。
	var appsAsm *appsAssembly
	if appsModeEnabled() {
		appsAsm, err = newAppsAssembly(db, dir, assembly.SessionResolverAdapter{Sessions: sessions, Creds: store})
		if err != nil {
			_ = root.Close()
			return fail(err)
		}
	}
	// Photos 面装配(naslo-imqf):NASLO_E2E_PHOTOS=1 显式开启——harness
	// 挂 canned PhotosBackend 的 /api/photos(photos.go 文件头;api 面以下
	// 全产品实现:会话门/CSRF 外挂/photos.changed 失效提示)。未开启 =
	// 不挂载,web/e2e 的 photos 腿以既有 404 门自行跳过(photos.spec.ts
	// 的 gated skip 词汇)。开启时装配 fail-closed。
	var photosSvc *api.PhotosService
	if photosModeEnabled() {
		photosSvc, err = newPhotosAssembly(db, sessions, store, bus)
		if err != nil {
			_ = root.Close()
			return fail(err)
		}
	}
	spa, err := assembly.SPAHandler()
	if err != nil {
		_ = root.Close()
		return fail(err)
	}
	// 模块能力清单面(naslo-rpjx Phase 3;naslo-mht4 起 contentd 形态语
	// 义):manager 行是管理面前缀的装配事实——harness 挂载
	// /api/v1/manager/*(罐头管理面,见 routes)才报 installed/enabled
	// =true;NoManager 模式不挂前缀,行照报而 installed=false——与
	// contentd 缺省装配逐字同形(contentcore wiring.go 的 manager 模块
	// 接线:cfg.Manager==nil 时行的事实就是 Installed:false,不是缺席)。
	// naslo-e5td 起前端要区分「本部署没有 manager」(行在场
	// installed=false → Core-only 存储入口可见)与「能力不可读」(行缺席
	// → fail-closed),harness 若在 NoManager 模式省行,该区分在 e2e 上
	// 永假——罐头面与生产形状分叉。内容面行对齐 contentcore 的报告词汇
	// (files/search/sync;photos/media 等可选面按装配事实缺席,不在罐头
	// 世界谎报)。nasd 的合一过渡行(storage/sharing/identity 恒在场 +
	// manager 合一全 true)随退役移除——两进程形态里管理面模块由
	// manager 行代表。前端据 manager 轴决定是否加载管理模块的懒 chunk
	// (呈现轴;admin 门全在各 API 面)。
	capFacts := api.CapabilitiesFacts{
		"files":   {Installed: true, Enabled: true, Available: true},
		"search":  {Installed: true, Enabled: true, Available: true},
		"sync":    {Installed: true, Enabled: true, Available: true},
		"manager": {Installed: !cfg.NoManager, Enabled: !cfg.NoManager, Available: !cfg.NoManager, AdminOnly: true},
	}
	capabilitiesSvc, err := api.NewCapabilitiesService(api.CapabilitiesDeps{
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: store},
		Facts:    capFacts,
		Admin:    principalAdminRole,
	})
	if err != nil {
		_ = root.Close()
		return fail(fmt.Errorf("nasd-e2e: capabilities surface: %w", err))
	}
	var faultsHandler http.Handler
	if cfg.Faults {
		faultsHandler = &faultServer{state: faults}
	}

	var mediaHandler http.Handler
	if media != nil {
		mediaHandler = media.handler
	}

	var appsHandler http.Handler
	if appsAsm != nil {
		appsHandler = appsAsm.handler
	}

	// 路由表(mux 组装同源 internal/assembly.BuildMux):门内 apiMux 子树
	// 与门外挂载(openRoutes:media 面的 CSRF 门已在 media.go 路由项上包
	// 好;/e2e/faults 仅 -faults 测试进程挂载,生产装配绝不挂载)。
	routes := []assembly.Route{
		{Patterns: []string{"/api/v1/setup", "/api/v1/setup/"}, Handler: setupSvc.Handler()},
		// 密码登录(naslo-3oc):login 自身无会话 cookie → CSRF 门天然放行
		// (会话建立必须可行);登录成功签发的会话之后,所有 unsafe 调用
		// 必须回显 naslo_csrf(auth.go 文件头 CSRF 语义)。
		{Patterns: []string{api.LoginPath}, Handler: loginSvc.Handler()},
		// 自助登出(naslo-0t4.5.1):与会话面同树,unsafe 方法过同一层门。
		{Patterns: []string{api.LogoutPath}, Handler: logoutSvc.Handler()},
		{Patterns: []string{"/api/v1/files", "/api/v1/files/"}, Handler: filesSvc.Handler()},
		{Patterns: []string{"/api/v1/uploads", "/api/v1/uploads/"}, Handler: uploadsRouter},
		{Patterns: []string{"/api/v1/operations", "/api/v1/operations/"}, Handler: operationsSvc.Handler()},
		{Patterns: []string{"/api/v1/events"}, Handler: eventsSvc.Handler()},
		// 模块能力清单面(naslo-rpjx Phase 3):前端能力发现的数据源。
		{Patterns: []string{"/api/v1/capabilities"}, Handler: capabilitiesSvc.Handler()},
		// 重新认证取票面(naslo-zhop):与生产 routes 表同款前缀挂载;
		// passkey 管理面的绑定/移除要票,e2e 流程必须能取到票。
		{Patterns: []string{"/api/v1/account/reauth", "/api/v1/account/reauth/"}, Handler: reauthSvc.Handler()},
		// TOTP 管理面(naslo-hm4.2,naslo-k1f1 web 安全自助 e2e 腿):
		// 绑定/确认/解除/状态读,与生产 routes 表同款前缀挂载。
		{Patterns: []string{"/api/v1/account/totp", "/api/v1/account/totp/"}, Handler: totpSvc.Handler()},
		// 自助改密面(naslo-vurw,k1f1 e2e 腿):与生产 routes 表同款前缀。
		{Patterns: []string{"/api/v1/account/password", "/api/v1/account/password/"}, Handler: accountPasswordSvc.Handler()},
		// 回收站面(naslo-5ms8 e2e 腿):与生产 routes 表同款前缀。
		{Patterns: []string{"/api/v1/files/trash", "/api/v1/files/trash/"}, Handler: trashSvc.Handler()},
		{Patterns: []string{"/api/v1/roots", "/api/v1/roots/"}, Handler: rootsSvc.Handler()},
		{Patterns: []string{"/api/v1/roots/{uid}/folders", "/api/v1/roots/{uid}/folders/"}, Handler: foldersSvc.Handler()},
		// 用户/组管理面(naslo-ousq):/api/v1/identity/accounts 与
		// /api/v1/identity/groups 两棵子树(cmd/nasd routes 表同款词——
		// /api/v1/identity/host-users 发现面不挂,harness 无宿主账户腿)。
		// login-limit 清账动词同挂(naslo-uig20,cmd/contentd 同形)。
		{Patterns: []string{"/api/v1/identity/accounts", "/api/v1/identity/accounts/",
			"/api/v1/identity/groups", "/api/v1/identity/groups/",
			"/api/v1/identity/login-limit"}, Handler: identityAdminSvc.Handler()},
	}
	// passkey 面(naslo-bnw):管理前缀(/api/v1/account/passkey 与列表
	// passkeys)与登录前缀(/api/v1/login/passkey)挂同一 Handler(内部
	// mux 按完整路径分派,前缀挂载不截断);nil = 诚实缺席(RP 事实未
	// 导出)。verify 腿无会话 cookie,CSRF 门天然放行(登录语义)。
	if passkeyHandler != nil {
		routes = append(routes, assembly.Route{Patterns: []string{
			"/api/v1/account/passkey", "/api/v1/account/passkey/",
			"/api/v1/account/passkeys", "/api/v1/login/passkey/",
		}, Handler: passkeyHandler})
	}
	// 应用生命周期面(naslo-ufl;naslo-mht4 起归管理面命名空间——两进程
	// 形态里 apps 是管理面):显式长 pattern 挂载;未开启(NASLO_E2E_
	// APPS!=1)或 NoManager 时其余 apps 路径落命名空间兜底 typed 404
	// ——诚实缺席。
	// 管理面前缀(naslo-mht4,contentd 形态):罐头 sharing/storage 观察
	// 面与可选 apps 面只以 /api/v1/manager/* 前缀对外——两进程部署里
	// 浏览器到达管理面的唯一形状。命名空间 handler 的路由映射与 contentd
	// 代理同款(managerproxy.go):剥管理段、以 /api/v1 补头,交命名空间
	// 自己的 mux(面的原生 /api/v1/* 路径词汇)。与退役的 nasd 别名腿
	// (managerPrefixAlias)不同:剥段只服务本命名空间这一跳,替身面在
	// 根 mux 没有原生前缀的第二入口——合一形态的「同一面两个前缀」语义
	// 不复存在。会话门由 BuildMux 的 /api/v1 门承担(与代理的会话+admin
	// 门同级;面上自带 admin 角色门),CSRF 门同层覆盖。命名空间内缺席
	// 面答 APIV1NotFound 兜底(与根 mux 同词形);NoManager 模式整个前
	// 缀不挂载,落 BuildMux 的 /api/v1 兜底 typed 404,web e2e 钉管理
	// API 缺席腿。
	if !cfg.NoManager {
		managerMux := http.NewServeMux()
		managerMux.Handle("/api/v1/sharing", sharingSvc.Handler())
		managerMux.Handle("/api/v1/sharing/", sharingSvc.Handler())
		managerMux.Handle("/api/v1/storage", storageSvc.Handler())
		managerMux.Handle("/api/v1/storage/", storageSvc.Handler())
		if appsHandler != nil {
			for _, p := range appsLifecycleMountPatterns {
				managerMux.Handle(p, appsHandler)
			}
		}
		managerMux.Handle("/", assembly.APIV1NotFound)
		routes = append(routes, assembly.Route{
			Patterns: []string{"/api/v1/manager", "/api/v1/manager/"},
			Handler:  managerPrefixStrip{next: managerMux},
		})
	}
	var openRoutes []assembly.Route
	if mediaHandler != nil {
		// Media 产品面(naslo-6xx.6.2):不在 /api/v1 门内,路由项上同挂
		// CSRF 门(media.go 文件头装配交接);nil = 未开启媒体模式。
		openRoutes = append(openRoutes, assembly.Route{
			Patterns: []string{"/api/media", "/api/media/"}, Handler: mediaHandler})
	}
	if photosSvc != nil {
		// Photos 产品面:与生产 routes 表同款挂载(cmd/nasd/wiring.go
		// openRoutes 表 + api.CSRFMiddleware 逐面包裹,photos_wiring.go
		// 文件头交接注记)。
		openRoutes = append(openRoutes, assembly.Route{
			Patterns: []string{"/api/photos", "/api/photos/"},
			Handler:  api.CSRFMiddleware(photosSvc.Handler())})
	}
	if faultsHandler != nil {
		openRoutes = append(openRoutes, assembly.Route{
			Patterns: []string{"/e2e/faults"}, Handler: faultsHandler})
		// btime 诊断端点(naslo-6tbiy):410 注入腿的 runner 侧实测观察,
		// 与 -faults 同族仅测试进程挂载。
		openRoutes = append(openRoutes, assembly.Route{
			Patterns: []string{"/e2e/debug-dir-btime"}, Handler: debugDirBtime(dir)})
	}
	// 归档操作 runner 最后启动:此前全部装配成功,Start 的启动清点
	// (Reconcile:中断行恢复/清点)只会见到本数据目录自己的行。失败时
	// Start 内部已自停,这里只需释放既有资源。
	if err := runner.Start(context.Background()); err != nil {
		_ = root.Close()
		if media != nil {
			_ = media.cleanup()
		}
		return fail(fmt.Errorf("nasd-e2e: operation runner: %w", err))
	}

	rootHandler := assembly.BuildMux(routes, openRoutes, spa)
	return &Harness{
		Handler: rootHandler,
		Close: func() error {
			// 释放顺序:先停操作 runner(等待在途 handler 落终态——终态写
			// 走分离 ctx,但依赖库连接池存活,必须先于 closeDB;停靠中的
			// handler 由 runCtx 取消协作退出),再断领域资源,再关库(SSE
			// 流随 server.Shutdown 排空,总线 Close 只是摘除订阅——Publish
			// 之后仍安全);media 容器最后收尾(独立于库生命周期,失败不吞
			// 库错误)。
			runner.Stop(context.Background())
			rootErr := root.Close()
			bus.Close()
			dbErr := closeDB()
			if media != nil {
				_ = media.cleanup()
			}
			if rootErr != nil {
				return rootErr
			}
			return dbErr
		},
		store: store, sessions: sessions, bus: bus, root: root, db: db, faults: faults, apps: appsAsm,
	}, nil
}

// harness 原有的 buildMux/handleHealthz/spaHandler/ensureTokenKeyFile 与
// 全部身份侧类型投影适配器已收敛进 internal/assembly(naslo-qko),按
// assembly.BuildMux/SPAHandler/EnsureTokenKeyFile 与 assembly 各适配器
// 直接消费;测试专属形态(罐头 prober、-faults 注入)仍在本文件。

// cannedStorageProber 返回两个固定设备,让向导存储步在 e2e 里确定性驱动
// (生产装配用 storageProberAdapter→hw.Real,naslo-226)。ID 沿用
// major:minor 词汇(观察器纪律:Name 是呈现化妆品,从不是身份)。
type cannedStorageProber struct{}

func (cannedStorageProber) DiscoverStorage(context.Context) ([]api.StorageDevice, error) {
	return []api.StorageDevice{
		{ID: "254:1", Name: "vda", Type: "disk", SizeBytes: 8 << 30},
		{ID: "254:2", Name: "vdb", Type: "disk", SizeBytes: 8 << 30},
	}, nil
}

// harnessTOTPJudge 实现 api.LoginFactorJudge(域 JudgeTOTPLogin 的四值
// 判定逐值映射;cmd/nasd surfaces.go totpJudgeAdapter 的同形投影——
// cmd 包 main 不可 import,e2e 自持一份)。
type harnessTOTPJudge struct{ Store *auth.Store }

func (a harnessTOTPJudge) JudgeLoginFactor(uid, code string, now time.Time) api.LoginFactor {
	switch a.Store.JudgeTOTPLogin(context.Background(), uid, code, now) {
	case auth.TOTPFactorOK:
		return api.FactorOK
	case auth.TOTPFactorRequired:
		return api.FactorRequired
	case auth.TOTPFactorInvalid:
		return api.FactorInvalid
	default:
		return api.FactorNone
	}
}

// harnessTOTPManager 实现 api.TOTPCredentialManager(域 Store 直投;
// contentcore totpManagerAdapter 的同形投影,cmd 包 main 不可 import)。
type harnessTOTPManager struct{ Store *auth.Store }

func (a harnessTOTPManager) BeginTOTPEnrollment(uid string, now time.Time) (string, string, error) {
	return a.Store.BeginTOTPEnrollment(context.Background(), uid, now)
}

func (a harnessTOTPManager) ConfirmTOTPEnrollment(uid, code string, now time.Time) (int64, error) {
	return a.Store.ConfirmTOTPEnrollment(context.Background(), uid, code, now)
}

func (a harnessTOTPManager) DisableTOTP(uid, code string, now time.Time) (int64, error) {
	return a.Store.DisableTOTP(context.Background(), uid, code, now)
}

// harnessTOTPStatus 实现 api.TOTPStatusReader(域 HasActiveTOTP 直投;
// PENDING 种子不算在册)。
type harnessTOTPStatus struct{ Store *auth.Store }

func (a harnessTOTPStatus) TOTPActive(uid string) bool {
	return a.Store.HasActiveTOTP(context.Background(), uid)
}

// harnessReauthLedger 是 reauth 票账本在 auth.Store 之上的薄投影
// (cmd/nasd reauth_wiring.go reauthTicketLedgerAdapter 的同形副本)。
type harnessReauthLedger struct{ Store *auth.Store }

func (a harnessReauthLedger) CreateReauthTicket(ctx context.Context, record api.ReauthTicketRecord) error {
	return a.Store.CreateReauthTicket(ctx, auth.ReauthTicket{
		TokenHash: record.TicketHash, PrincipalUID: record.PrincipalUID,
		SessionTokenHash: record.SessionTokenHash, Operation: record.Operation,
		Target: record.Target, IntentDigest: record.IntentDigest,
		CreatedAt: record.CreatedAt, ExpiresAt: record.ExpiresAt,
	})
}

func (a harnessReauthLedger) ReadReauthTicket(ctx context.Context, ticketHash string) (api.ReauthTicketRecord, bool, error) {
	row, found, err := a.Store.GetReauthTicket(ctx, ticketHash)
	if err != nil || !found {
		return api.ReauthTicketRecord{}, found, err
	}
	return api.ReauthTicketRecord{
		TicketHash: row.TokenHash, PrincipalUID: row.PrincipalUID,
		SessionTokenHash: row.SessionTokenHash, Operation: row.Operation,
		Target: row.Target, IntentDigest: row.IntentDigest,
		CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}, true, nil
}

func (a harnessReauthLedger) ReserveReauthTicket(ctx context.Context, record api.ReauthTicketRecord, now time.Time) error {
	return a.Store.ReserveReauthTicket(ctx, auth.ReauthTicketBinding{
		TokenHash: record.TicketHash, PrincipalUID: record.PrincipalUID,
		SessionTokenHash: record.SessionTokenHash, Operation: record.Operation,
		Target: record.Target, IntentDigest: record.IntentDigest,
	}, now)
}

func (a harnessReauthLedger) MarkReauthTicketUncertain(ctx context.Context, ticketHash string) error {
	return a.Store.MarkReauthTicketUncertain(ctx, ticketHash)
}

func (a harnessReauthLedger) CompleteReauthTicket(ctx context.Context, ticketHash string) error {
	return a.Store.CompleteReauthTicket(ctx, ticketHash)
}

// managerPrefixStrip 是 manager 命名空间的挂载适配:剥除 /api/v1/manager
// 管理段、以 /api/v1 补头后交命名空间自己的 mux(罐头面的原生路径词汇;
// contentd 代理同款路由映射,managerproxy.go 的 rest 折算)。与退役的
// nasd 别名腿(managerPrefixAlias)的本质区别:适配只发生在本命名空间
// 的挂载项内,根 mux 里不存在这些面的原生前缀第二入口——折回的不是
// 「同一个 mux 的另一条腿」,是替身管理面唯一的到达路径。
type managerPrefixStrip struct {
	next http.Handler
}

func (s managerPrefixStrip) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/manager")
	if !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	rewritten := r.Clone(r.Context())
	rewritten.URL.Path = "/api/v1" + rest
	s.next.ServeHTTP(w, rewritten)
}
