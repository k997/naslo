// Command contentd 是独立 Content Core 运行时(naslo-ujzr Phase 1):身份/
// 会话、目录资源登记、Files、Sync、Protection/Restic、Immich/Jellyfin、
// content 索引、notify/operation/SSE、capabilities。零 nas-helper 依赖;
// 管理面 API 不存在(mux 兜底 typed 404,路由面探针测试钉死)。本文件是
// 组合根入口:只组装模块(装配在 internal/contentcore),不承载业务流程。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"naslo/internal/contentcore"
	"naslo/internal/errs"
)

// gracefulShutdownTimeout bounds the drain of in-flight requests after the
// exit signal arrives(cmd/nasd 同款)。
const gracefulShutdownTimeout = 10 * time.Second

const version = "0.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "contentd:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage(os.Stderr)
		return fmt.Errorf("缺少子命令")
	}
	switch args[0] {
	case "serve":
		return serve(args[1:])
	case "version":
		fmt.Println("contentd", version)
		return nil
	case "help", "-h", "--help":
		usage(os.Stdout)
		return nil
	default:
		fmt.Fprintf(os.Stderr, "contentd: 未知子命令 %q\n\n", args[0])
		usage(os.Stderr)
		return fmt.Errorf("未知子命令")
	}
}

func usage(w *os.File) {
	fmt.Fprintf(w, `contentd %s — naslo 独立 Content Core 运行时

用法:
  contentd <子命令> [参数]

子命令:
  serve     启动 Content Core(内容面模块;管理面 API 不存在)
  version   打印版本
  help      显示本帮助

serve flags:
  -addr <host:port>
            API 监听地址（明文面仅接受裸 loopback IP，缺省 127.0.0.1:8091）
  -data-dir <path>
            数据目录（控制库、身份凭据 store、向导状态，缺省 /var/lib/naslo-content）
  -backup-repository <location>
            restic 仓库位置（绝对本地路径、sftp: URI 或 s3: URI；缺省 =
            protection/backup/external 能力诚实缺席）
            仓库密码经 env NASLO_RESTIC_PASSWORD 提供，永不进入 argv。
            s3: 仓库另需 NASLO_RESTIC_S3_ACCESS_KEY_ID 与
            NASLO_RESTIC_S3_SECRET_ACCESS_KEY 两个环境变量。
  -webauthn-rpid <domain>
            Passkey(WebAuthn) RP ID（可注册域；与 -webauthn-origins 同给，
            缺省 = passkey 面诚实缺席）
  -webauthn-origins <o1,o2>
            Passkey 可信 origin 集合（逗号分隔完整 origin，须为 https 可信
            上下文；浏览器只在 secure origin 上暴露 WebAuthn）
  -notify-smtp-host <host>
            SMTP 中继主机（与 -notify-smtp-port/-notify-smtp-from 同给；
            缺省 = SMTP 渠道缺席）
  -notify-smtp-port <port>
            SMTP 中继端口（1-65535，常见 25/465/587）
  -notify-smtp-relay-ips <ip1,ip2>
            hostname 中继的精确 IP 允许列表（逗号分隔，不接受 CIDR）
  -notify-smtp-from <addr>
            SMTP 信封与 From: 头的发件地址
  -notify-smtp-username <user>
            SMTP AUTH 用户名（可选；缺省 = 匿名中继）。密码不走命令行：
            经 env NASLO_SMTP_PASSWORD 提供（凭据永不进 argv）
  -notify-smtp-allow-plaintext
            允许不宣告 STARTTLS 的中继（回环中继的显式特例）
  -notify-webhook-endpoint <url>
            webhook 渠道接收端 URL（http/https；缺省 = webhook 渠道缺席）
  -notify-push-provider <fcm|apns>
            NAS 侧原生推送 provider（缺省 = push 渠道缺席；每台 NAS 选一个）
            FCM 服务账号 JSON 经 env NASLO_FCM_SERVICE_ACCOUNT_JSON 提供。
  -notify-push-apns-team-id <id>
            APNs Team ID（provider=apns 时与 key-id、bundle-id 同给）
  -notify-push-apns-key-id <id>
            APNs .p8 Key ID
  -notify-push-apns-bundle-id <id>
            APNs topic / iOS bundle ID
  -notify-push-apns-sandbox
            发送到 APNs sandbox（开发签名设备）；缺省使用 production
            APNs .p8 私钥经 env NASLO_APNS_PRIVATE_KEY 提供。
  -manager-url <url>
            可选 NAS Manager 的 loopback 基址（http://127.0.0.1:8092；
            缺省 = 管理面缺席，/manager/* 答 typed 404）。
            与 env NASLO_MANAGER_TOKEN 同给：Core 核验会话与管理角色后
            经同源路由 /manager/* 代理转发；令牌永不进 argv。
`, version)
}

// serve 装配 Content Core:模块组装在 internal/contentcore(Build),本函数
// 只做 flag 校验、进程生命周期(信号 → 优雅关停)与日志——组合根不承载
// 业务。
func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:8091",
		"API 监听地址（明文面仅接受裸 loopback IP）")
	dataDir := fs.String("data-dir", "/var/lib/naslo-content",
		"数据目录（控制库、身份凭据 store、向导状态）")
	backupRepository := fs.String("backup-repository", "",
		"restic 仓库位置（绝对本地路径、sftp: URI 或 s3: URI；缺省 = backup 能力诚实缺席）")
	backupBulkTimeout := fs.Duration("backup-bulk-timeout", 0,
		"backup/restore/dump 单次运行的墙钟预算（如 3h；缺省 = 1h，大数据集首量备份需放宽）")
	webauthnRPID := fs.String("webauthn-rpid", "",
		"Passkey(WebAuthn) RP ID（可注册域；缺省 = passkey 面诚实缺席）")
	webauthnOrigins := fs.String("webauthn-origins", "",
		"Passkey 可信 origin 集合（逗号分隔完整 origin；须与 -webauthn-rpid 同给）")
	// 通知渠道的部署配置面(nasd 同款 flags):端点/主机类事实走 flags,
	// 凭据走 env 白名单。
	notifySMTPHost := fs.String("notify-smtp-host", "", "SMTP 中继主机")
	notifySMTPPort := fs.Int("notify-smtp-port", 0, "SMTP 中继端口（1-65535）")
	notifySMTPRelayIPs := fs.String("notify-smtp-relay-ips", "", "SMTP hostname 精确 relay IP 允许列表")
	notifySMTPFrom := fs.String("notify-smtp-from", "", "SMTP 发件地址")
	notifySMTPUsername := fs.String("notify-smtp-username", "", "SMTP AUTH 用户名（可选）")
	notifySMTPAllowPlaintext := fs.Bool("notify-smtp-allow-plaintext", false, "允许明文中继（回环特例）")
	notifyWebhook := fs.String("notify-webhook-endpoint", "", "webhook 渠道接收端 URL")
	notifyPushProvider := fs.String("notify-push-provider", "", "NAS 侧推送 provider（fcm 或 apns）")
	notifyPushAPNSTeamID := fs.String("notify-push-apns-team-id", "", "APNs Team ID")
	notifyPushAPNSKeyID := fs.String("notify-push-apns-key-id", "", "APNs .p8 Key ID")
	notifyPushAPNSBundleID := fs.String("notify-push-apns-bundle-id", "", "APNs topic / iOS bundle ID")
	notifyPushAPNSSandbox := fs.Bool("notify-push-apns-sandbox", false, "发送到 APNs sandbox")
	managerURL := fs.String("manager-url", "",
		"可选 NAS Manager 的 loopback 基址（缺省 = 管理面缺席）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// Manager 代理接线(naslo-cztn Phase 2):URL 与服务令牌(env 白名单)
	// 成对仲裁;配了 URL 没配令牌是启动拒绝(能力不完整即拒绝)。
	managerWiring, err := contentcore.ManagerProxyFromFlags(*managerURL,
		os.Getenv(contentcore.EnvManagerToken))
	if err != nil {
		return err
	}
	backupWiring, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{
		Repository:  *backupRepository,
		BulkTimeout: *backupBulkTimeout,
	},
		os.Getenv(contentcore.EnvResticPassword),
		os.Getenv(contentcore.EnvResticS3AccessKeyID),
		os.Getenv(contentcore.EnvResticS3SecretAccessKey))
	if err != nil {
		return err
	}
	// passkey RP 事实是成对部署配置(nasd 同款):只给一半没法构成可信
	// 依赖方(能力不完整即拒绝,不猜另一半)。
	if (*webauthnRPID == "") != (*webauthnOrigins == "") {
		return fmt.Errorf("contentd: -webauthn-rpid 与 -webauthn-origins 必须同给或缺省")
	}
	var webauthn *contentcore.WebAuthnWiring
	if *webauthnRPID != "" {
		origins := strings.Split(*webauthnOrigins, ",")
		for i := range origins {
			origins[i] = strings.TrimSpace(origins[i])
		}
		webauthn = &contentcore.WebAuthnWiring{RPID: *webauthnRPID, Origins: origins}
	}
	notifyWiring, err := contentcore.NotifyChannelWiring(contentcore.NotifyChannelFlags{
		SMTPHost:           *notifySMTPHost,
		SMTPRelayIPs:       *notifySMTPRelayIPs,
		SMTPPort:           *notifySMTPPort,
		SMTPFrom:           *notifySMTPFrom,
		SMTPUsername:       *notifySMTPUsername,
		SMTPAllowPlaintext: *notifySMTPAllowPlaintext,
		WebhookEndpoint:    *notifyWebhook,
	}, os.Getenv(contentcore.EnvSMTPPassword))
	if err != nil {
		return err
	}
	pushWiring, err := contentcore.PushChannelWiring(contentcore.PushChannelFlags{
		Provider: *notifyPushProvider, APNSTeamID: *notifyPushAPNSTeamID,
		APNSKeyID: *notifyPushAPNSKeyID, APNSBundleID: *notifyPushAPNSBundleID,
		APNSSandbox: *notifyPushAPNSSandbox,
	}, os.Getenv(contentcore.EnvFCMServiceAccountJSON), os.Getenv(contentcore.EnvAPNsPrivateKey))
	if err != nil {
		return err
	}
	if pushWiring != nil {
		if notifyWiring == nil {
			notifyWiring = &contentcore.NotifyWiring{}
		}
		notifyWiring.Push = pushWiring
	}
	// 错误词表完整性是启动前置条件:声明而未定义的码不能上线。
	if err := errs.Validate(); err != nil {
		return err
	}
	// 监听门先于建 socket(identity-security.md §4 PLT-01):明文面只接受
	// 裸 loopback IP,地址非法不 boot。
	if err := contentcore.ValidatePlainListenAddr(*addr); err != nil {
		return err
	}
	// 数据目录是安装动作的落点:冷启动首台机器上 serve 必须能开始服务首装
	// 向导,目录不存在则创建(0700,与身份 store 的目录纪律一致)。
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("contentd: create data directory: %w", err)
	}

	asm, err := contentcore.Build(contentcore.AssemblyConfig{
		DataDir: *dataDir, Version: version,
		Backup: backupWiring, WebAuthn: webauthn, Notify: notifyWiring,
		Manager: managerWiring,
	})
	if err != nil {
		return err
	}
	defer func() { _ = asm.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 启动期装配动作:files BootSweep 孤儿证据清扫 + operation runner 启动
	// 清点与 claim loop。失败即拒绝上线(装配未完成不监听)。
	if err := asm.Start(ctx); err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           asm.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
		// WriteTimeout 刻意不设:SSE/流式响应自持生命周期(identity-
		// security.md §4 分层超时姿态)。
		// BaseContext 把信号 ctx 接到请求上:SIGTERM 一到,在途请求的 ctx
		// 同步取消,Shutdown 排空后进程退出。
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	backupOpsState := "protection 批操作未注册（备份仓库未配置）"
	if backupWiring != nil {
		backupOpsState = "protection 批操作已注册"
	}
	managerState := "管理面代理缺席（-manager-url 未配置）"
	if managerWiring != nil {
		managerState = fmt.Sprintf("管理面代理已挂载（/manager/* → %s，会话门+admin 角色+身份头注入）", managerWiring.BaseURL.Host)
	}
	log.Printf("contentd serve: 已组装（%s），HTTP 监听 %s（GET /healthz 存活探针、/api/v1 API 面、内嵌 Web）；%s；"+
		"operation runner 已启动（files 批操作已注册；%s；BootSweep/传输与回收站清点完成）；数据目录 %s；"+
		"首装 bootstrap token 见 %s（0600，仅 root 可读，带外发放，不进日志）",
		version, *addr, managerState, backupOpsState, *dataDir, filepath.Join(*dataDir, "principals.json"))

	select {
	case err := <-serveErr:
		return fmt.Errorf("contentd serve: HTTP 服务: %w", err)
	case <-ctx.Done():
		log.Println("contentd serve: 收到退出信号，开始优雅关停")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), gracefulShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("contentd serve: 优雅关停: %w", err)
	}
	log.Println("contentd serve: 已退出")
	return nil
}
