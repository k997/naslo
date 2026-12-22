package ftpsftp

// 真二进制竖切(naslo-lim.4;docs/audit/nexora/reports/adapters-a.md:79
// 形态,照 smb vertical_test.go 裁剪)。全部腿打真实后端与真实客户端:
//
//	渲染 v1 → Apply(备份/读回复核/文件轴全正)→ supervisor 替身拉起
//	sftpgo serve → L1 门面探测全 Served → SFTP/FTP 真连读写(curl,
//	逐字 exit/stderr)→ RO 写拒绝(FTP 553)→ deny 与坏口令同形 530 →
//	逃逸腿(symlink 指外 / ../ 归一)→ 改渲染(FTP 转 explicit TLS)→
//	写盘不重启:运行中实例照旧服务旧代际(RestartPending 的诚实证明,
//	后端无热加载)→ 重启 → FTPS 真连(--ssl-reqd)+ 明文拒绝(421)→
//	pubkey 腿 → 宿主手改 → L3 漂移 → dump all-or-nothing(手写非法记
//	录,后端整份拒载 → 登录拒绝)→ 优雅停机 → 端口 refused。
//
// 零特权:全部腿在本进程用户(euid 非 0 照常)——无 useradd/passdb 家族
// 的特权腿。端口取自由高层端口,目录全部 t.TempDir。
//
// 监督替身:本包没有进程动词(文件头裁决:进程生命周期归宿主服务管理
// 域)。测试用普通 os/exec + 进程组充当「宿主监督进程替身」拉起前台
// serve,注释钉明这不是命令类。后端缺席或起不来的宿主显式 t.Skip 登记
// 原因(requireClass 先例),观察/渲染/控制面在 *_test.go 的 seam 层
// 全量覆盖,不因跳过而缺。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
)

// requireVerticalTools 解析真二进制竖切的外部依赖:sftpgo 后端 + curl
// 客户端。缺席显式跳过(原因登记),不是静默绿。
func requireVerticalTools(t *testing.T) (sftpgo, curl string) {
	t.Helper()
	sftpgo, err := exec.LookPath("sftpgo")
	if err != nil {
		if alt := os.Getenv("NASLO_SFTPGO_BIN"); alt != "" {
			if fi, fierr := os.Stat(alt); fierr == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
				sftpgo = alt
			}
		}
		if sftpgo == "" {
			t.Skipf("sftpgo absent on this host (%v); the vertical legs need the real backend (NASLO_SFTPGO_BIN may pin an absolute path)", err)
		}
	}
	curl, err = exec.LookPath("curl")
	if err != nil {
		t.Skipf("curl absent on this host: %v; the protocol legs need a real client", err)
	}
	return sftpgo, curl
}

// supervisor 是宿主监督进程的测试替身:前台 sftpgo serve + 进程组隔离,
// 清理时整组收掉(读 pid 不必:serve 不 fork,进程组即全部)。
type supervisor struct {
	cmd     *exec.Cmd
	bin     string
	args    []string
	bootLog string
}

func startSupervised(t *testing.T, bin string, root, cfgPath string) *supervisor {
	t.Helper()
	// --config-dir 钉在测试根:宿主密钥缺省自动生成落在配置目录(实测),
	// 不污染仓库工作目录。
	cmd := exec.Command(bin, "serve", "--config-dir", root, "--config-file", cfgPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	logFile, lerr := os.CreateTemp(root, "boot-*.log")
	if lerr != nil {
		t.Fatal(lerr)
	}
	bootLog := logFile.Name()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		// 起不来的典型形态是动态库缺失(镜像抽取的二进制在本机需
		// libxcrypt-compat):登记原因显式跳过,照实不装绿。
		t.Skipf("sftpgo could not start (%v); the vertical legs need a runnable backend", err)
	}
	s := &supervisor{cmd: cmd, bin: bin, args: cmd.Args, bootLog: bootLog}
	t.Cleanup(func() {
		logFile.Close()
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			_, _ = cmd.Process.Wait()
		}
	})
	return s
}

// waitServing 有界轮询 L1 门面直到全 Served(写后必观察的协议面腿;
// 超时拒绝谎报 serving)。
func waitServing(t *testing.T, cfgIn ConfigInput, window time.Duration, sup *supervisor) []BindingProbe {
	t.Helper()
	deadline := time.Now().Add(window)
	for {
		var probes []BindingProbe
		all := true
		for _, b := range cfgIn.SFTP {
			p, err := ProbeBinding(context.Background(), ProtocolSFTP, b.Address, b.Port)
			if err != nil {
				t.Fatal(err)
			}
			probes = append(probes, p)
			if p.Outcome != ProbeServed {
				all = false
			}
		}
		for _, b := range cfgIn.FTP {
			p, err := ProbeBinding(context.Background(), ProtocolFTP, b.Address, b.Port)
			if err != nil {
				t.Fatal(err)
			}
			probes = append(probes, p)
			if p.Outcome != ProbeServed {
				all = false
			}
		}
		if all {
			return probes
		}
		if time.Now().After(deadline) {
			if sup != nil && sup.bootLog != "" {
				if raw, rerr := os.ReadFile(sup.bootLog); rerr == nil {
					t.Fatalf("bindings never all served within %s: %+v\nbackend boot log:\n%s", window, probes, raw)
				}
			}
			t.Fatalf("bindings never all served within %s: %+v", window, probes)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// curlLeg 跑一条真实客户端腿,逐字返回 exit code 与合并输出(存证纪律:
// 拒绝腿的证据原样可查,不折叠成布尔)。
func curlLeg(t *testing.T, curl string, timeout time.Duration, args ...string) (int, string) {
	t.Helper()
	full := append([]string{"-sS", "--max-time", strconv.Itoa(int(timeout.Seconds()))}, args...)
	cmd := exec.Command(curl, full...)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("curl %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return code, string(out)
}

// verticalInput v1:SFTP(binding)+ 明文 FTP(binding)+ 三态用户面
// (rw/ro/deny)+ 公钥用户。主机密缺省不渲染(后端在配置目录自动生成,
// 实测日志钉死)。
func verticalInput(t *testing.T, root string, sftpPort, ftpPort int, usersDump string) ConfigInput {
	t.Helper()
	return ConfigInput{
		InstanceUID:   testInstanceUID,
		SFTP:          []SFTPBinding{{Address: "127.0.0.1", Port: sftpPort}},
		FTP:           []FTPBinding{{Address: "127.0.0.1", Port: ftpPort, TLSMode: TLSNone}},
		UsersDumpPath: usersDump,
		TemplatesPath: verticalTemplates(t),
	}
}

// smtpEmailTemplates 是后端 SMTP 面启动即装载的邮件模板全集(2.7.6 实测
// 逐个钉死:缺任何一个 = 启动即退;文件存在即可,空模板合法)。
var smtpEmailTemplates = []string{"reset-password.html", "password-expiration.html"}

// verticalTemplates 造后端启动必需的模板目录(实测:templates_path 指向
// 的目录缺模板 = 启动即退,boot 日志逐字进失败信息)。
func verticalTemplates(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "templates")
	if err := os.MkdirAll(filepath.Join(dir, "email"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range smtpEmailTemplates {
		if err := os.WriteFile(filepath.Join(dir, "email", f), []byte("{{.}}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// verticalUsers 是竖切的用户面输入(实腿密码都是简单 ASCII:curl URL
// 解析对 ':' '@' 需要转义,竖切不为存证制造转义噪音)。
func verticalUsers(dir string) UsersInput {
	return UsersInput{
		Dir: dir,
		Users: []UserSpec{
			{Username: "vtrw", SecretHash: "$5$naslovtx$CKRSFkyRT0XC4g.CUSuVJpEm4ekxiHuUVk80.s1IWP8", Access: rights.AccessReadWrite},
			{Username: "vtro", SecretHash: "$5$naslovtx$skK.LUCUnlmeXg3uMMOut9d7MX75aL6dTEnljUKaMm5", Access: rights.AccessReadOnly},
			{Username: "vtdeny", SecretHash: "$5$naslovtx$gT6WKeVMNoTdJ8OagUrmxA/AudlSCQTz0eaFFUDxPG2", Access: rights.AccessDeny},
			{Username: "vtkey", PublicKeys: nil, SecretHash: "$5$naslovtx$VMl45fCwNzJjPGChzE5NYZXVEmSX8eL.XE1dMjaT8R/", Access: rights.AccessReadWrite},
		},
	}
}

const (
	vtRwPassword   = "vtpw-rw-42"
	vtRoPassword   = "vtpw-ro-42"
	vtDenyPassword = "vtpw-deny-42"
	vtKeyPassword  = "vtpw-key-42"
)

func TestVerticalInstance(t *testing.T) {
	sftpgoBin, curl := requireVerticalTools(t)
	if testing.Short() {
		t.Skip("the vertical legs boot real processes; skipped in -short")
	}
	ctx := context.Background()
	root := t.TempDir()
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	hello := filepath.Join(share, "hello.txt")
	if err := os.WriteFile(hello, []byte("hello-from-naslo-vertical\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "sftpgo.json")
	dumpPath := filepath.Join(root, "users-dump.json")
	sftpHeld, ftpHeld := holdPort(t), holdPort(t)
	for sftpHeld.Port() == ftpHeld.Port() {
		ftpHeld = holdPort(t)
	}
	sftpPort, ftpPort := sftpHeld.Port(), ftpHeld.Port()
	cfgIn := verticalInput(t, root, sftpPort, ftpPort, dumpPath)
	usersIn := verticalUsers(share)

	// 1. 渲染 v1 → Apply:备份/读回复核/文件轴全正,回执 applied 且
	//    恒携带 restart-pending(后端无热加载,实测钉死)。
	r, err := Apply(spec0(cfgPath), cfgIn, usersIn, ApplyBaselines{})
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateApplied || !r.RestartPending {
		t.Fatalf("apply = %q/%v (pending=%v), want applied+pending", r.State, r.Err, r.RestartPending)
	}
	if r.Observation.Availability != storage.AvailabilityAvailable {
		t.Fatalf("file axes must fold Available: %+v", r.Observation)
	}

	// 2. supervisor 替身拉起 → L1 门面全 Served。交接:释放占位
	// listener,两个端口随 sftpgo 启动绑定(Apply 只做文件轴观察、不拨
	// 端口——control.go observeFiles 腿,占位期间 L1 探测不会误读
	// held listener;naslo-iqp6)。
	sftpHeld.release()
	ftpHeld.release()
	sup := startSupervised(t, sftpgoBin, root, cfgPath)
	_ = sup
	probes := waitServing(t, cfgIn, 30*time.Second, sup)
	for _, p := range probes {
		if p.Outcome != ProbeServed {
			t.Fatalf("binding probe = %+v, want Served", p)
		}
	}

	// 3. SFTP 真连读写(curl/libssh2;--insecure 只放开宿主密钥校验——
	//    后端自动生成的宿主密钥没有预分发面,属装配职责)。
	code, out := curlLeg(t, curl, 20*time.Second,
		"--insecure", fmt.Sprintf("sftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, sftpPort))
	if code != 0 {
		t.Fatalf("sftp read leg: exit=%d out=%q", code, out)
	}
	if !strings.Contains(out, "hello-from-naslo-vertical") {
		t.Fatalf("sftp read leg returned wrong bytes: %q", out)
	}
	payload := filepath.Join(root, "payload.txt")
	if err := os.WriteFile(payload, []byte("written-via-sftp-vertical\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = curlLeg(t, curl, 20*time.Second, "--insecure", "-T", payload,
		fmt.Sprintf("sftp://vtrw:%s@127.0.0.1:%d/payload.txt", vtRwPassword, sftpPort))
	if code != 0 {
		t.Fatalf("sftp write leg: exit=%d out=%q", code, out)
	}
	if got, rerr := os.ReadFile(filepath.Join(share, "payload.txt")); rerr != nil || !strings.Contains(string(got), "written-via-sftp") {
		t.Fatalf("sftp write must land real bytes: %v/%q", rerr, got)
	}

	// 4. FTP 真连读写(明文;明文风险如实存在——词表 TLSNone)。
	code, out = curlLeg(t, curl, 20*time.Second,
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, ftpPort))
	if code != 0 || !strings.Contains(out, "hello-from-naslo-vertical") {
		t.Fatalf("ftp read leg: exit=%d out=%q", code, out)
	}
	code, out = curlLeg(t, curl, 20*time.Second, "-T", payload,
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/payload-via-ftp.txt", vtRwPassword, ftpPort))
	if code != 0 {
		t.Fatalf("ftp write leg: exit=%d out=%q", code, out)
	}
	if _, rerr := os.Stat(filepath.Join(share, "payload-via-ftp.txt")); rerr != nil {
		t.Fatalf("ftp write must land: %v", rerr)
	}

	// 5. RO 面:读放行,写拒绝(实测 FTP 553 "no upload permission",
	//    curl exit 25)。
	code, out = curlLeg(t, curl, 20*time.Second,
		fmt.Sprintf("ftp://vtro:%s@127.0.0.1:%d/hello.txt", vtRoPassword, ftpPort))
	if code != 0 {
		t.Fatalf("ro read leg: exit=%d out=%q", code, out)
	}
	code, out = curlLeg(t, curl, 20*time.Second, "-T", payload,
		fmt.Sprintf("ftp://vtro:%s@127.0.0.1:%d/ro-upload.txt", vtRoPassword, ftpPort))
	if code != 25 || !strings.Contains(out, "553") {
		t.Fatalf("ro write leg must refuse with 553: exit=%d out=%q", code, out)
	}

	// 6. DENY 与坏口令同形 530(反枚举;区分活在源字节/日志,不在 wire)。
	code, out = curlLeg(t, curl, 20*time.Second,
		fmt.Sprintf("ftp://vtdeny:%s@127.0.0.1:%d/hello.txt", vtDenyPassword, ftpPort))
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("deny leg must be 530: exit=%d out=%q", code, out)
	}
	code, out = curlLeg(t, curl, 20*time.Second,
		fmt.Sprintf("ftp://vtrw:WRONG@127.0.0.1:%d/hello.txt", ftpPort))
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("bad-password leg must be 530: exit=%d out=%q", code, out)
	}

	// 7. 逃逸腿:share 内 symlink 指外 = 后端边界拒绝(SFTP Permission
	//    denied / FTP 不存在);../ 归一化不出 home。
	if err := os.Symlink("/etc/passwd", filepath.Join(share, "escape-link")); err != nil {
		t.Fatal(err)
	}
	code, out = curlLeg(t, curl, 20*time.Second, "--insecure", "-q",
		fmt.Sprintf("sftp://vtrw:%s@127.0.0.1:%d/escape-link", vtRwPassword, sftpPort))
	_ = out
	if code == 0 {
		t.Fatal("the symlink escape must not read host bytes via SFTP")
	}
	code, _ = curlLeg(t, curl, 20*time.Second, "--insecure",
		fmt.Sprintf("sftp://vtrw:%s@127.0.0.1:%d/../../etc/passwd", vtRwPassword, sftpPort))
	if code == 0 {
		t.Fatal("the dot-dot escape must not read host bytes via SFTP")
	}

	// 8. 改渲染(FTP binding 换 explicit TLS + 证书对;新增证书路径)→
	//    写盘但不重启:运行中实例照旧服务旧代际(RestartPending 的诚实
	//    证明:后端无热加载)。FTP 门面(明文问候)继续 Served。
	cert, key := verticalCertificate(t, root)
	cfgIn2 := cfgIn
	cfgIn2.FTP = []FTPBinding{{Address: "127.0.0.1", Port: ftpPort, TLSMode: TLSExplicit, CertificatePath: cert, CertificateKeyPath: key}}
	r2, err := Apply(spec0(cfgPath), cfgIn2, usersIn, ApplyBaselines{ConfigDigest: r.ConfigDigest, UsersDigest: r.UsersDigest})
	if err != nil || r2.State != StateApplied {
		t.Fatalf("apply v2 = %+v/%v", r2, err)
	}
	if r2.ConfigDigest == r.ConfigDigest {
		t.Fatal("v2 must render a different digest")
	}
	p, err := ProbeBinding(ctx, ProtocolFTP, "127.0.0.1", ftpPort)
	if err != nil || p.Outcome != ProbeServed {
		t.Fatalf("the un-restarted instance must still serve the old generation: %+v/%v", p, err)
	}

	// 9. 重启(监督替身的重启 = 旧进程退 + 新进程起)→ FTPS 真连
	//    (--ssl-reqd)+ 明文拒绝(实测 421 "TLS is required")+ 旧代际
	//    消失证明(同一端口:现在是 TLS binding,明文不再获准登录)。
	if err := sup.stop(t); err != nil {
		t.Fatalf("stop leg: %v", err)
	}
	sup2 := startSupervised(t, sftpgoBin, root, cfgPath)
	_ = sup2
	waitServing(t, cfgIn2, 30*time.Second, sup2)
	code, out = curlLeg(t, curl, 30*time.Second, "--ssl-reqd", "--insecure",
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, ftpPort))
	if code != 0 || !strings.Contains(out, "hello-from-naslo-vertical") {
		t.Fatalf("ftps read leg: exit=%d out=%q", code, out)
	}
	code, out = curlLeg(t, curl, 8*time.Second,
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, ftpPort))
	if code == 0 {
		t.Fatalf("plaintext against an explicit-TLS binding must not complete a transfer (out=%q)", out)
	}

	// 10. pubkey 腿:公钥用户无口令真连(渲染面 public_keys 的实腿)。
	keyDir := filepath.Join(root, "keys")
	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	priv, pub := filepath.Join(keyDir, "vt_ed25519"), filepath.Join(keyDir, "vt_ed25519.pub")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-f", priv, "-C", "naslo-vertical", "-q").CombinedOutput(); err != nil {
		t.Skipf("ssh-keygen absent or failed (%v: %s); the pubkey leg needs it", err, out)
	}
	pubLine, err := os.ReadFile(pub)
	if err != nil {
		t.Fatal(err)
	}
	usersKey := verticalUsers(share)
	usersKey.Users[3].PublicKeys = []string{strings.TrimSpace(string(pubLine))}
	if _, err := Apply(spec0(cfgPath), cfgIn2, usersKey, ApplyBaselines{ConfigDigest: r2.ConfigDigest, UsersDigest: r2.UsersDigest}); err != nil {
		t.Fatal(err)
	}
	if err := sup2.stop(t); err != nil {
		t.Fatalf("restart before the pubkey leg: %v", err)
	}
	sup3 := startSupervised(t, sftpgoBin, root, cfgPath)
	_ = sup3
	waitServing(t, cfgIn2, 30*time.Second, sup3)
	code, out = curlLeg(t, curl, 30*time.Second, "--insecure",
		"--key", priv, "--pubkey", pub,
		fmt.Sprintf("sftp://vtkey@127.0.0.1:%d/hello.txt", sftpPort))
	if code != 0 || !strings.Contains(out, "hello-from-naslo-vertical") {
		t.Fatalf("pubkey leg: exit=%d out=%q", code, out)
	}

	// 11. 宿主手改管理值 → L3 漂移(文件级;诊断逐字断言)。
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), strconv.Itoa(sftpPort), strconv.Itoa(sftpPort+1), 1)
	if edited == string(raw) {
		t.Fatal("the hand edit must hit")
	}
	if err := os.WriteFile(cfgPath, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	obs, err := Observe(ctx, cfgIn2, usersKey, []byte(edited), nil)
	if err != nil {
		t.Fatal(err)
	}
	if obs.RenderedConfig.Outcome != BytesDrift ||
		!strings.Contains(obs.RenderedConfig.Diagnosis, "managed values changed") {
		t.Fatalf("hand edit must drift with the value-change diagnosis: %+v", obs.RenderedConfig)
	}
	// 恢复:digest 复现(观察机制可复算)。
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	back, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	l3, err := CompareRenderedConfig(cfgIn2, back)
	if err != nil || l3.Outcome != BytesMatch {
		t.Fatalf("restored config must match: %+v/%v", l3, err)
	}

	// 12. dump all-or-nothing(后端行为钉死,手写非法记录绕开渲染器——
	//     渲染器拒绝这种输入,后端也整份拒载:两层防线同向)。
	dumpRaw, err := os.ReadFile(dumpPath)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(dumpRaw), `"permissions": {`+"\n"+`        "/": [`+"\n"+`          "*"`,
		`"permissions": {`+"\n"+`        "/": []`, 1)
	if bad == string(dumpRaw) {
		t.Fatal("the dump corruption must hit a permissions block")
	}
	if err := os.WriteFile(dumpPath, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	sup3.stop(t)
	sup4 := startSupervised(t, sftpgoBin, root, cfgPath)
	_ = sup4
	waitServing(t, cfgIn2, 30*time.Second, sup4)
	code, out = curlLeg(t, curl, 30*time.Second, "--ssl-reqd", "--insecure",
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, ftpPort))
	if code != 67 || !strings.Contains(out, "530") {
		t.Fatalf("all-or-nothing leg: a rejected dump must leave no users (530): exit=%d out=%q", code, out)
	}
	// 恢复合法 dump → 重启 → rw 用户回来了(观察可复算的收敛)。
	if err := os.WriteFile(dumpPath, dumpRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	sup4.stop(t)
	sup5 := startSupervised(t, sftpgoBin, root, cfgPath)
	_ = sup5
	waitServing(t, cfgIn2, 30*time.Second, sup5)
	code, out = curlLeg(t, curl, 30*time.Second, "--ssl-reqd", "--insecure",
		fmt.Sprintf("ftp://vtrw:%s@127.0.0.1:%d/hello.txt", vtRwPassword, ftpPort))
	if code != 0 {
		t.Fatalf("restored dump leg: exit=%d out=%q", code, out)
	}

	// 13. 停机 → 端口 refused(完成证明=端口重观察,HOST-010 同族)。
	if err := sup5.stop(t); err != nil {
		t.Fatal(err)
	}
	p, err = ProbeBinding(ctx, ProtocolSFTP, "127.0.0.1", sftpPort)
	if err != nil || p.Outcome != ProbeNotServed {
		t.Fatalf("post-stop probe = %+v/%v, want NotServed (refused)", p, err)
	}
}

// spec0 是竖切的文件面 Spec(实例身份=配置文件)。
func spec0(cfgPath string) Spec { return Spec{ConfigPath: cfgPath} }

// stop 优雅停(监督替身:SIGTERM 进程组),有界等待退出。
func (s *supervisor) stop(t *testing.T) error {
	t.Helper()
	if s.cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM); err != nil {
		return err
	}
	const stopWindow = 15 * time.Second
	done := make(chan struct{})
	go func() { _, _ = s.cmd.Process.Wait(); close(done) }()
	select {
	case <-done:
		s.cmd.Process = nil
		return nil
	case <-time.After(stopWindow):
		return fmt.Errorf("the backend did not exit within %s", stopWindow)
	}
}

// heldPort 是被 listener 真占住的回环端口:从 grab 一路持有到 release
// (把端口交接给真正的绑定者)或测试结束(cleanup 兜底)——旧 freePort
// grab-then-close 在释放到 sftpgo 绑定之间隔着整个 Apply 编排期,多包
// 并行竖切时是抢占窗口;现在收窄到 release 与后端 bind 之间一次 exec
// (naslo-iqp6)。
type heldPort struct {
	ln   net.Listener
	port int
}

func holdPort(t *testing.T) *heldPort {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold loopback port: %v", err)
	}
	h := &heldPort{ln: l, port: l.Addr().(*net.TCPAddr).Port}
	t.Cleanup(h.release)
	return h
}

func (h *heldPort) Port() int { return h.port }

// release 关闭占位 listener,把端口交给真正的绑定者(幂等)。
func (h *heldPort) release() {
	if h.ln != nil {
		_ = h.ln.Close()
		h.ln = nil
	}
}

// verticalCertificate 造 self-signed FTPS 证书对(openssl;缺席跳过该腿
// 所在竖切——证书供给归装配,测试只借工具)。
func verticalCertificate(t *testing.T, root string) (cert, key string) {
	t.Helper()
	cert = filepath.Join(root, "ftps-cert.pem")
	key = filepath.Join(root, "ftps-key.pem")
	cmd := exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048",
		"-keyout", key, "-out", cert, "-days", "30", "-nodes",
		"-subj", "/CN=naslo-vertical")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("openssl absent or failed (%v: %s); the ftps leg needs a certificate pair", err, out)
	}
	return cert, key
}
