// Command nas-manager 是可选 NAS Manager 运行时(naslo-cztn Phase 2):
// 系统状态/磁盘观察、原生服务、运行日志、SMART 自检、网络配置、证书管
// 理、应用生命周期/目录等管理面。自持独立库 naslo-manager.db;身份契约
// = 服务令牌 + Core 注入的身份头(assembly 在 internal/managercore);
// 仅监听裸 loopback,仅经 Core 同源路由 /manager/* 对外。本文件是组合根
// 入口:只组装模块,不承载业务流程。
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
	"syscall"
	"time"

	"naslo/internal/errs"
	"naslo/internal/managercore"
)

// gracefulShutdownTimeout bounds the drain of in-flight requests after the
// exit signal arrives(cmd/nasd 同款)。
const gracefulShutdownTimeout = 10 * time.Second

const version = "0.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "nas-manager:", err)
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
		fmt.Println("nas-manager", version)
		return nil
	case "help", "-h", "--help":
		usage(os.Stdout)
		return nil
	default:
		fmt.Fprintf(os.Stderr, "nas-manager: 未知子命令 %q\n\n", args[0])
		usage(os.Stderr)
		return fmt.Errorf("未知子命令")
	}
}

func usage(w *os.File) {
	fmt.Fprintf(w, `nas-manager %s — naslo 可选 NAS Manager 运行时

用法:
  nas-manager <子命令> [参数]

子命令:
  serve     启动 NAS Manager（管理面模块；自持 naslo-manager.db）
  version   打印版本
  help      显示本帮助

serve flags:
  -addr <host:port>
            API 监听地址（仅接受裸 loopback 字面量 127.0.0.1 或 [::1]，
            缺省 127.0.0.1:8092；Manager 仅经 Core 的 /manager/* 同源
            路由对外，不直接暴露）
  -core-url <url>
            Core 的 loopback 基址（缺省 http://127.0.0.1:8091；storage
            空间台账经 Core 的 /api/v1/service/* 协调通道读写——§1.1
            台账归 Core 库，Manager 不直写）
  -data-dir <path>
            数据目录（自持控制库 naslo-manager.db、受控记录、apps 布局、
            证书代际，缺省 /var/lib/naslo-manager）

服务令牌经 env %s 提供（与 Core 侧同值共享；空令牌拒绝启动——
fail-closed）。凭据永不进 argv。
`, version, managercore.EnvManagerToken)
}

// serve 装配 NAS Manager:模块组装在 internal/managercore(Build),本函
// 数只做 flag 校验、进程生命周期(信号 → 优雅关停)与日志——组合根不承
// 载业务。
func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:8092",
		"API 监听地址（仅接受裸 loopback 字面量 127.0.0.1 或 [::1]）")
	coreURL := fs.String("core-url", "http://127.0.0.1:8091",
		"Core 的 loopback 基址（空间台账协调通道对端）")
	dataDir := fs.String("data-dir", "/var/lib/naslo-manager",
		"数据目录（自持控制库、受控记录、apps 布局、证书代际）")
	// SFTP/FTP 监听部署事实(naslo-0dpkd):缺省回环 SFTP 2022、FTP 关。
	// 监听 pin 进渲染基线——改 flag = 下一次 Apply 的配置代际变更。
	sftpAddr := fs.String("sftp-address", "",
		"SFTP 监听地址（缺省 127.0.0.1）")
	sftpPort := fs.Int("sftp-port", 0,
		"SFTP 监听端口（0 = 2022，后端缺省）")
	ftpPort := fs.Int("ftp-port", 0,
		"FTP 监听端口（0 = 本部署不暴露 FTP）")
	ftpTLS := fs.String("ftp-tls-mode", "",
		"FTP 传输安全（空/plain = 明文；explicit/implicit 需 -ftp-cert 与 -ftp-key）")
	ftpCert := fs.String("ftp-cert", "",
		"FTP TLS 证书 PEM 路径（与 -ftp-key 成对）")
	ftpKey := fs.String("ftp-key", "",
		"FTP TLS 私钥 PEM 路径（与 -ftp-cert 成对）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sftpCfg, err := managercore.SFTPConfigFromFlags(*sftpAddr, *sftpPort, *ftpPort, *ftpTLS, *ftpCert, *ftpKey)
	if err != nil {
		return err
	}
	// 服务令牌是启动必填(fail-closed:空令牌 = 恒放行门,不存在这种部
	// 署)。令牌只走 env 白名单,永不进 argv。
	token := os.Getenv(managercore.EnvManagerToken)
	if token == "" {
		return fmt.Errorf("nas-manager: serve requires a service token via env %s (empty token refused: it would be an always-open gate)",
			managercore.EnvManagerToken)
	}
	// 错误词表完整性是启动前置条件:声明而未定义的码不能上线。
	if err := errs.Validate(); err != nil {
		return err
	}
	// 监听门先于建 socket:Manager 只接受裸 loopback 字面量(contentd/
	// nasd 的收紧版——Manager 面是服务令牌认证,任何非 loopback 监听都
	// 等于把弱认证面暴露到网络)。
	if err := managercore.ValidateLoopbackListenAddr(*addr); err != nil {
		return err
	}
	// 数据目录是安装动作的落点,目录不存在则创建(0700,与受控记录的目
	// 录纪律一致)。
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("nas-manager: create data directory: %w", err)
	}

	asm, err := managercore.Build(managercore.AssemblyConfig{
		DataDir: *dataDir, Version: version, ServiceToken: token,
		CoreURL: *coreURL, SFTP: sftpCfg,
	})
	if err != nil {
		return err
	}
	defer func() { _ = asm.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 启动期装配动作:观察循环组(健康/磁盘观察)+ 自检日程宿主。失败
	// 即拒绝上线(装配未完成不监听)。
	if err := asm.Start(ctx); err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           asm.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
		// WriteTimeout 刻意不设:长轮询/流式响应自持生命周期(nasd 同款
		// 分层超时姿态)。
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
	log.Printf("nas-manager serve: 已组装（%s），HTTP 监听 %s（GET /healthz 免令牌探针；/api/v1 管理面 = 服务令牌门 + Core 注入身份头）；自持库 %s；Core 协调通道 %s（storage 台账经 /api/v1/service/storage 协调，创建/初始化/冗余/销毁链经 /api/v1/service/storage/chains 编排）；宿主腿 /api/v1/service/storage-host（Core 编排器的观察/效应腿）；已挂载：storage 观察/台账/创建/初始化链/冗余创建/销毁族、sharing 协议面（NFS+SMB+SFTP+FTP 渲染腿与 binding 台账、SFTPGo 观察/账号供给面（凭据供给走 Core 验票的 5 分钟单次步升）、Gerbera DLNA 与 S3 网关 plan/生命周期面、实例影响面预检；SMB 账号供给的 Manager 执行端——凭据出射面在 Core 侧）、host-users 观察/建议、support bundle 出口合并；缺席模块：storage 迁移/zfs export-import/配额/授权行（独立批复，缺席清单见 face_storage.go）、identity 账户管理面（§1.1：身份事实归 Core 库，PROTOCOL 供给编排与凭据出射面在 Core 侧,contentcore/servicecredentials.go）、host-users import 写腿（reauth 步升证据跨不了代理契约）、webdav 协议腿（六协议裁决,sharingwiring.go 文件头）",
		version, *addr, *dataDir, *coreURL)

	select {
	case err := <-serveErr:
		return fmt.Errorf("nas-manager serve: HTTP 服务: %w", err)
	case <-ctx.Done():
		log.Println("nas-manager serve: 收到退出信号，开始优雅关停")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), gracefulShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("nas-manager serve: 优雅关停: %w", err)
	}
	log.Println("nas-manager serve: 已退出")
	return nil
}
