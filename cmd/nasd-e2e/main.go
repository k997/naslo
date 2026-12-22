//go:build linux

// Command nasd-e2e 是 Playwright 真后端 e2e 的测试专用装配进程
// (naslo-53j.3 B 流):把生产 api 面(setup/files/uploads/events)与真实
// 领域实现(auth 文件 store、sqlite 控制库、files 真 fd datapath、真
// upload 服务)组装成一个独立进程,供 web/e2e 的 Playwright 冒烟与验收
// 竖切驱动。它不是生产组件:
//
//   - 存储观察用罐头设备(向导存储步确定性驱动;生产走 hw.Real,naslo-226);
//   - -faults 打开的 /e2e/faults 故障注入面在生产装配中绝不挂载(faults.go);
//   - bootstrap token 直接写进 info-file 与 stdout,供测试领取(生产是
//     带外发放,不进任何日志)。
//
// 装配模式与生产组合根同构(类型投影适配器 + 组合根只组装不承载业务),
// 部署形状是 contentd 形态的单进程替身(见 harness.go 文件头);
// files/uploads 的生产接线是 naslo-226,收敛共享在那张票做。
//
// 本文件只做 flag 校验、监听/TLS、进程生命周期与启动事实输出;模块组装在
// harness.go,故障注入在 faults.go。
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "nasd-e2e:", err)
		os.Exit(1)
	}
}

// startupInfo 是启动完成后的机器可读事实(stdout 一行 + info-file 一行,
// 同一字节)。bootstrapToken 是 64 hex 的一次性首装凭据:只进这两个出口,
// 不进日志正文。
type startupInfo struct {
	Listening      string `json:"listening"`
	BootstrapToken string `json:"bootstrapToken"`
	DataDir        string `json:"dataDir"`
	RootID         string `json:"rootId"`
	// BtimeAvailable 报告数据目录文件系统是否交付 statx 诞生时间
	// (naslo-6tbiy):依赖「目录替换可观察」的测试腿(410 RESCAN 注入
	// 等)在不报 btime 的文件系统上按诚实缺席 typed skip,不假红。
	BtimeAvailable bool `json:"btimeAvailable"`
}

// dirBtimeAvailable 探测数据目录文件系统是否交付 statx 诞生时间
// (naslo-6tbiy):不报 STATX_BTIME 的文件系统(tmpfs/部分 overlay 等)
// 上「目录替换可观察」类测试腿(410 RESCAN 注入等)按诚实缺席 skip。
// 三通道任一交付即可(fd 直读 / fd 经 /proc 回退 / path 直读),与服务端
// btimeOfFd 的自愈顺序一致。
func dirBtimeAvailable(dir string) bool {
	for _, probe := range []func() bool{
		func() bool { return statxBtimeMask(probe(dir, 0, unix.AT_EMPTY_PATH)) },
		func() bool { return statxBtimeMask(probe(dir, 0, 0)) },
	} {
		if probe() {
			return true
		}
	}
	return false
}

func probe(dir string, dirfd int, flags int) unix.Statx_t {
	var sx unix.Statx_t
	_ = unix.Statx(dirfd, dir, flags, unix.STATX_BTIME, &sx)
	return sx
}

func statxBtimeMask(sx unix.Statx_t) bool {
	return sx.Mask&unix.STATX_BTIME != 0
}

func run(args []string) error {
	fs := flag.NewFlagSet("nasd-e2e", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:7431", "HTTPS 监听地址(测试进程,绑 loopback)")
	dataDir := fs.String("data-dir", "", "数据目录(空 → 自动临时目录)")
	faults := fs.Bool("faults", false, "挂载 /e2e/faults 故障注入端点(仅测试)")
	noManager := fs.Bool("no-manager", false, "Core-only 部署形态(naslo-rpjx):不携带管理面——/api/v1/manager 命名空间不挂载(单进程替身对「不起 nas-manager」的表达),capabilities 不报 manager 行")
	infoFile := fs.String("info-file", "", "启动事实 JSON 落盘路径(含 bootstrap token,0600)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// 错误词表完整性是启动前置条件(与 cmd/nasd 同纪律)。
	if err := errs.Validate(); err != nil {
		return err
	}
	dir := *dataDir
	if dir == "" {
		d, err := os.MkdirTemp("", "naslo-e2e-")
		if err != nil {
			return fmt.Errorf("nasd-e2e: create temp data dir: %w", err)
		}
		dir = d
	} else if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("nasd-e2e: create data directory: %w", err)
	}
	// 数据目录收绝对规范形(naslo-552w):采纳入口(AdoptSpace)按规范形
	// 门 typed 拒非绝对/非 Clean 绑定路径(space_bindings validate),而
	// playwright webServer 以 cwd 相对形 -data-dir .e2e-data 启动 harness
	// ——seed 的 vault 绑定即红(SCHEMA_INVALID)。绑定路径是文件系统位置
	// 记录,进程 cwd 不属于该事实。MkdirTemp 分支天然绝对;Abs 含 Clean,
	// 显式分支在此一次收口。
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("nasd-e2e: resolve data dir: %w", err)
	}
	dir = abs

	// 终止触发面在装配之前就位(naslo-ngm6):media 容器在 newHarness 内
	// 创建,若信号 handler 等到 Serve 之后才装,装配窗口(样本生成/容器
	// 健康等待/供给,分钟级)内的退出触发会直接杀死进程,Close 钩子无从
	// 执行。两道触发:① SIGINT/SIGTERM(playwright gracefulShutdown、
	// Ctrl-C);② 父进程死亡(watchParent——wrapper 被单独 kill、runner
	// 崩溃等信号抵达不了的孤儿形态)。装配完成后主 select 在同一触发上
	// 走优雅收尾;装配窗口内由终止协程急清理容器后退出。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// stdout/stderr 是 playwright runner 持有的管道:runner 死亡(崩溃/
	// SIGKILL)后读端关闭,Go 运行时对 fd 1/2 的断管写会触发 SIGPIPE 直接
	// 杀死进程——清理还没跑就没了(正是父死看门狗要救的形态)。测试进程
	// 明确忽略 SIGPIPE:此后断管写退化为 EPIPE 错误,收尾路径不受日志影响。
	signal.Ignore(syscall.SIGPIPE)
	watchStop := make(chan struct{})
	defer close(watchStop)
	parentGone := watchParent(watchStop)
	var assembled atomic.Bool
	go func() {
		var reason string
		select {
		case <-ctx.Done():
			reason = "signal received"
		case <-parentGone:
			reason = "parent process died"
		case <-watchStop:
			return
		}
		if assembled.Load() {
			// 主 select 已在同一触发上走优雅收尾(srv.Shutdown + Close),
			// 这里不抢道;关闭的 channel 主流程必然观察到。
			return
		}
		fmt.Fprintf(os.Stderr, "nasd-e2e: %s during assembly; releasing containers and exiting\n", reason)
		runEmergencyCleans()
		os.Exit(1)
	}()

	// passkey 面(naslo-bnw)的依赖方事实从 -addr 导出:RPID 必须是可
	// 注册域(库与 WebAuthn 规范都拒绝 IP 字面量),浏览器腿因此固定走
	// https://localhost:<端口>;origins 同时接受 127.0.0.1 形态(证书两
	// 个 SAN 都有,页面可达即可断言)。
	_, port, err := net.SplitHostPort(*addr)
	if err != nil {
		return fmt.Errorf("nasd-e2e: -addr %q: %w", *addr, err)
	}
	h, err := newHarness(HarnessConfig{
		DataDir: dir, Faults: *faults, NoManager: *noManager,
		WebAuthnRPID:    "localhost",
		WebAuthnOrigins: []string{"https://localhost:" + port, "https://127.0.0.1:" + port},
	})
	if err != nil {
		return err
	}
	defer func() {
		if err := h.Close(); err != nil {
			// Close 释放 media 容器(files Root、控制库)——失败必须大声,
			// 不吞(收尾失败 = 宿主残留,观察者要能看见原因)。
			fmt.Fprintf(os.Stderr, "nasd-e2e: close harness: %v\n", err)
		}
	}()
	// 装配完成:此后的终止触发走主 select 的优雅收尾;装配窗口内的触发
	// 由上面的终止协程接管(见 emergencyCleans)。
	assembled.Store(true)

	// HTTPS:会话 cookie 带 Secure 属性,明文 http 浏览器会拒收——监听套
	// 一层内存自签证书(IP SAN 127.0.0.1,24h 有效)。仅测试进程;生产
	// nasd 的证书来自部署面,不走这里。
	cert, err := selfSignedCert()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("nasd-e2e: listen: %w", err)
	}
	defer ln.Close()
	tlsLn := tls.NewListener(ln, &tls.Config{
		Certificates: []tls.Certificate{*cert},
		MinVersion:   tls.VersionTLS12,
	})

	srv := &http.Server{
		Handler:           h.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// WriteTimeout 刻意不设:SSE 长连接自持生命周期(与 cmd/nasd 同姿态)。
	}
	serveErr := make(chan error, 1)
	startServe := func() {
		go func() {
			if err := srv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serveErr <- err
			}
		}()
	}

	info := startupInfo{
		Listening:      "https://" + tlsLn.Addr().String(),
		BootstrapToken: h.BootstrapToken(),
		DataDir:        dir,
		RootID:         e2eRootID,
		BtimeAvailable: dirBtimeAvailable(dir),
	}
	line, err := json.Marshal(info)
	if err != nil {
		return fmt.Errorf("nasd-e2e: encode startup info: %w", err)
	}
	if err := publishInfoBeforeServe(*infoFile, line, writeInfoFile, startServe); err != nil {
		return err
	}
	fmt.Println(string(line))

	select {
	case err := <-serveErr:
		return fmt.Errorf("nasd-e2e: HTTP serve: %w", err)
	case <-ctx.Done():
		// 收到退出信号:关监听、排空在途请求,再由 defer 释放 Root 与控制库。
	case <-parentGone:
		// 父进程死亡(watchParent):走与信号同一的优雅收尾路径,Close
		// 照常释放 media 容器与库。
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("nasd-e2e: graceful shutdown: %w", err)
	}
	return nil
}

// publishInfoBeforeServe coordinates the readiness contract: consumers may
// treat the listener as ready only after the startup facts are on disk.
func publishInfoBeforeServe(infoPath string, line []byte, writeInfo func(string, []byte) error, startServe func()) error {
	if infoPath != "" {
		if err := writeInfo(infoPath, line); err != nil {
			return err
		}
	}
	startServe()
	return nil
}

// writeInfoFile 把启动事实写到 info-file(0600:内容含一次性 bootstrap
// token;写前确保父目录存在)。
func writeInfoFile(path string, line []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("nasd-e2e: create info-file directory: %w", err)
	}
	if err := os.WriteFile(path, append(line, '\n'), 0o600); err != nil {
		return fmt.Errorf("nasd-e2e: write info-file: %w", err)
	}
	return nil
}

// watchParent 看护父进程存活(信号兜底,naslo-ngm6 第二道):ppid 在父
// 进程存活期间是不变量,父进程死亡后子进程被 reparent,ppid 必然改变——
// 按秒轮询该不变量,变化即向 gone 投递,主 select 据此走与 SIGTERM 同一
// 的优雅收尾(Close 照常 docker rm -f)。覆盖信号抵达不了的孤儿形态:
// wrapper(shell/go run)被单独 kill、runner 崩溃、会话断裂。不用 prctl
// PDEATHSIG:它钉在创建线程上,父进程内该线程(而非进程)死亡会误报,
// arming 前的父死竞态还需另行补偿;ppid 轮询无这两类假阳性,秒级延迟对
// 清理语义无影响。stop 关闭时看护退出,不泄漏 goroutine。
func watchParent(stop <-chan struct{}) <-chan struct{} {
	gone := make(chan struct{})
	go func() {
		ppid := os.Getppid()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if os.Getppid() != ppid {
					fmt.Fprintf(os.Stderr,
						"nasd-e2e: parent process (ppid=%d) died without a signal; shutting down\n", ppid)
					close(gone)
					return
				}
			}
		}
	}()
	return gone
}

// emergencyCleans 是组装期容器的急清理注册表(naslo-ngm6):media 容器在
// newHarness 内创建,彼时 harness.Close 尚未装配,装配窗口内的终止触发
// 由终止协程据此释放容器,不留 docker 资源。动作必须幂等——与 Close 的
// 常规清理可能双发(docker rm -f 对已删容器报错,双方都忽略)。
var (
	emergencyMu     sync.Mutex
	emergencyCleans []func()
)

// registerEmergencyClean 在容器创建成功后立即注册其释放动作。
func registerEmergencyClean(fn func()) {
	emergencyMu.Lock()
	defer emergencyMu.Unlock()
	emergencyCleans = append(emergencyCleans, fn)
}

// runEmergencyCleans 执行全部已注册急清理(仅终止协程的装配窗口路径调用)。
func runEmergencyCleans() {
	emergencyMu.Lock()
	defer emergencyMu.Unlock()
	for _, fn := range emergencyCleans {
		fn()
	}
}

// selfSignedCert 铸一张内存自签证书:ECDSA P-256,IP SAN 127.0.0.1/::1 加
// localhost,NotAfter 24h。每次启动新铸——harness 的监听地址本来就是
// 一次性测试事实,不落盘。
func selfSignedCert() (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: generate serial: %w", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "nasd-e2e"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: create certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: marshal key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: load key pair: %w", err)
	}
	return &pair, nil
}
