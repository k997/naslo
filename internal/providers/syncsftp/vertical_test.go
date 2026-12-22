package syncsftp

// 真实容器竖切(naslo-dpt.7;工程纪律 9:协议行为差异一律真二进制钉测)。
// 远端端点 = docker 里跑真实 OpenSSH sshd 的 alpine 容器(另一台 NAS 的
// 替身:真实 SSH 握手、真实宿主钥、真实 internal-sftp 子系统、真实
// posix-rename/fsync 扩展协商)。全部腿打真实服务器:
//
//	探针(能力=真实扩展协商+真实枚举)→ 身份(钉扎指纹+realpath)→
//	真实种子文件扫描(内容摘要=本地 sha256 对照)→ 引擎全量同步 →
//	独立通道观察(docker exec cat,写后必观察不走 transport 自己的眼)
//	→ 幂等重跑 → 源漂移条件替换 → 围栏拒绝(错误期望/占用/漂移)→
//	条件删除(漂移拒绝+执行+缺席观察)→ 能力门控三态实机:
//	无子系统端口=确定性 ENDPOINT_CAPABILITY_UNSUPPORTED(零写入)、
//	非 SSH banner=确定性 UNSUPPORTED、关闭端口=瞬态 ENDPOINT_UNAVAILABLE
//	→ 宿主钥不匹配 typed 拒绝 → 认证失败无能力裁决 → MIRROR_MIRROR
//	全栈删除传播。
//
// 容器用后即清(t.Cleanup rm -f);docker 缺席或 apk 网络失败显式跳过
// (原因登记),观察/协议在 wire_test.go 的 seam 层全量覆盖。
//
// 预算形态(naslo-wnrf):三条竖切腿各自起独立容器(名字、宿主端口、
// 数据目录互不相通),以 t.Parallel() 并行——慢源是每容器一次的
// `apk add openssh` 网络供给(alpine CDN 慢时单容器分钟级,naslo-yjua
// 实测三腿串行 ≈13.3min 超 go test 默认 10m 包超时),并行把包墙钟从
// 三腿之和压到单腿之最,默认 `go test ./internal/...` 的包级 10m 预算
// 在慢供给下也成立。供给耗时如实计入,不用 sleep/timeout 掩盖;隔离
// 入口见 Makefile test-vertical-syncsftp(只跑本包真实服务器腿)。

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/testutil"
)

const (
	vtUser     = "vtuser"
	vtPassword = "vt-verification-password"
	vtRoot     = "/srv/data"
)

// vtContainerSeq 给竖切容器名字加进程内单调序号:三条腿并行(naslo-wnrf)
// 各自起容器,序号保证名字在进程内确定性唯一,时间戳段保留跨进程唯一性。
var vtContainerSeq atomic.Int64

func requireVerticalDocker(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("the vertical legs boot real containers; skipped in -short")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker absent on this host (%v); the vertical legs need a real sshd endpoint", err)
	}
	out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput()
	if err != nil {
		t.Skipf("docker daemon unreachable (%v: %s); the vertical legs need a real sshd endpoint", err, strings.TrimSpace(string(out)))
	}
}

// dockerExec 在竖切容器里执行命令,返回 stdout+stderr。
func dockerExec(t *testing.T, name, script string) (string, error) {
	t.Helper()
	out, err := exec.Command("docker", "exec", name, "sh", "-c", script).CombinedOutput()
	return string(out), err
}

// vtServer 是竖切的真实 sshd 端点。
type vtServer struct {
	name        string
	sftpPort    int // 带 internal-sftp 子系统的 sshd
	nosubPort   int // 无 Subsystem 行的 sshd(确定性不支持的实机)
	junkPort    int // 非 SSH banner 的监听(协议类缺席的实机)
	fingerprint string
}

// startVerticalSSHDEndpoint 起容器、装 openssh、配双 sshd、取指纹与宿主
// 端口、等 banner。任何环境性失败(网络/apk)显式跳过并登记原因。
func startVerticalSSHDEndpoint(t *testing.T) *vtServer {
	t.Helper()
	name := fmt.Sprintf("naslo-dpt7-vt-%d-%s",
		vtContainerSeq.Add(1), strconv.FormatInt(time.Now().UnixNano()%1_000_000_000, 36))
	out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name,
		"-p", "127.0.0.1::22", "-p", "127.0.0.1::2222", "-p", "127.0.0.1::3333",
		"alpine:3.20", "sleep", "900").CombinedOutput()
	if err != nil {
		t.Skipf("could not start the alpine container (%v: %s); the vertical legs need a runnable endpoint", err, strings.TrimSpace(string(out)))
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })

	vtInstallOpenSSH(t, name)

	script := fmt.Sprintf(`
set -e
adduser -D -s /bin/sh %[1]s
echo "%[1]s:%[2]s" | chpasswd
mkdir -p %[3]s/src/nested %[3]s/dst
printf 'alpha-bytes' > %[3]s/src/a.txt
printf 'beta-bytes' > %[3]s/src/nested/b.txt
chown -R %[1]s %[3]s
ssh-keygen -A > /dev/null
printf 'Port 22\nListenAddress 0.0.0.0\nPasswordAuthentication yes\nKbdInteractiveAuthentication no\nPermitRootLogin no\nSubsystem sftp internal-sftp\nAllowTcpForwarding no\n' > /etc/ssh/sshd_config_vt
printf 'Port 2222\nListenAddress 0.0.0.0\nPasswordAuthentication yes\nKbdInteractiveAuthentication no\nPermitRootLogin no\nAllowTcpForwarding no\n' > /etc/ssh/sshd_config_nosub
/usr/sbin/sshd -e -f /etc/ssh/sshd_config_vt
/usr/sbin/sshd -e -f /etc/ssh/sshd_config_nosub
`, vtUser, vtPassword, vtRoot)
	if out, err := dockerExec(t, name, script); err != nil {
		t.Skipf("sshd setup failed inside the container (%v: %s); the vertical legs need a runnable server", err, strings.TrimSpace(out))
	}
	// 非 SSH banner 监听:busybox nc 无 -k,循环重听;写入后 sleep 保持
	// 连接(busybox nc 在 stdin EOF 会立即关闭,banner 会丢——真实钉出
	// 的行为差异),让 SSH 客户端确定性读到非 SSH 版本串。
	_, _ = dockerExec(t, name,
		`nohup sh -c 'while true; do { printf "HTTP/1.1 400 Bad Request\r\n\r\n"; sleep 5; } | nc -l -p 3333 >/dev/null; done' >/dev/null 2>&1 &`)

	pub, err := dockerExec(t, name, "cat /etc/ssh/ssh_host_ed25519_key.pub")
	if err != nil {
		t.Fatalf("read host key: %v", err)
	}
	fields := strings.Fields(pub)
	if len(fields) < 2 {
		t.Fatalf("unexpected host key line: %q", pub)
	}
	raw, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		t.Fatalf("decode host key: %v", err)
	}
	sum := sha256.Sum256(raw)
	s := &vtServer{name: name, fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])}
	s.sftpPort = s.mappedPort(t, 22)
	s.nosubPort = s.mappedPort(t, 2222)
	s.junkPort = s.mappedPort(t, 3333)
	waitForSSHBanner(t, s.sftpPort)
	waitForSSHBanner(t, s.nosubPort)
	t.Logf("vertical endpoint ready: sftpPort=%d nosubPort=%d junkPort=%d fingerprint=%s",
		s.sftpPort, s.nosubPort, s.junkPort, s.fingerprint)
	return s
}

// vtAPKMirrorEnv 是竖切容器 apk 镜像源的环境变量杠杆(naslo-yjua):
// alpine 官方 CDN 慢/不可达时,本地开发者可把它指到国内可达镜像(如
// https://mirrors.tuna.tsinghua.edu.cn/alpine),包源在 apk 之前整体切换。
// unset = 官方 CDN 在先(缺省语义不变;CI runner 走 CDN 快路)。
const vtAPKMirrorEnv = "NASLO_VT_APK_MIRROR"

// vtAPKFallbackMirrors 是官方 CDN 硬失败时的镜像救援链(顺序尝试;全部
// 失败维持既有诚实跳过)。只换包源供给路径,不改被测语义:仍是官方
// alpine:3.20 + 真实 openssh(sshd 行为钉测的根基),不加超时掩盖。
var vtAPKFallbackMirrors = []string{
	"https://mirrors.tuna.tsinghua.edu.cn/alpine",
	"https://mirrors.ustc.edu.cn/alpine",
}

// vtInstallOpenSSH 在竖切容器里装 openssh(naslo-yjua):环境变量钉镜像在
// 先(钉死即不走官方源,失败诚实跳过);官方 CDN 失败按镜像链重试;全部
// 失败维持既有「apk 网络失败显式跳过(原因登记)」纪律。
func vtInstallOpenSSH(t *testing.T, name string) {
	t.Helper()
	if mirror := strings.TrimSpace(os.Getenv(vtAPKMirrorEnv)); mirror != "" {
		if !vtAPKMirrorShape(mirror) {
			t.Skipf("%s=%q is not a plain https mirror root (expected https://host/... path); refusing to splice it into the container's apk repositories", vtAPKMirrorEnv, mirror)
		}
		out, err := dockerExec(t, name, vtSwitchMirrorScript(mirror)+` && apk add --no-cache openssh`)
		if err != nil {
			t.Skipf("apk add openssh failed inside the container (mirror %s pinned via %s: %v: %s); the vertical legs need the real server",
				mirror, vtAPKMirrorEnv, err, strings.TrimSpace(out))
		}
		return
	}
	out, err := dockerExec(t, name, "apk add --no-cache openssh")
	if err == nil {
		return
	}
	for _, mirror := range vtAPKFallbackMirrors {
		if _, retryErr := dockerExec(t, name, vtSwitchMirrorScript(mirror)+` && apk add --no-cache openssh`); retryErr == nil {
			return
		}
	}
	t.Skipf("apk add openssh failed inside the container (%v: %s; mirror fallbacks exhausted); the vertical legs need the real server",
		err, strings.TrimSpace(out))
}

// vtAPKMirrorShape 收紧环境变量镜像源的形状(只放行 https:// 加主机/路径
// 安全字母表):镜像串会被拼进容器内 shell 脚本,注入面一律拒绝。
func vtAPKMirrorShape(mirror string) bool {
	const prefix = "https://"
	if !strings.HasPrefix(mirror, prefix) || len(mirror) > 256 {
		return false
	}
	return !strings.ContainsFunc(mirror[len(prefix):], func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '.' || r == '-' || r == '_' || r == '/' || r == ':')
	})
}

// vtSwitchMirrorScript 把 /etc/apk/repositories 的官方 Alpine 仓库根整体
// 替换为镜像根(# 作 sed 分隔符规避转义;alpine 3.20 的 repositories
// 全部以 dl-cdn.alpinelinux.org/alpine 开头)。
func vtSwitchMirrorScript(mirror string) string {
	return fmt.Sprintf(`sed -i "s#https://dl-cdn.alpinelinux.org/alpine#%s#g" /etc/apk/repositories`, mirror)
}

func (s *vtServer) mappedPort(t *testing.T, containerPort int) int {
	t.Helper()
	out, err := exec.Command("docker", "port", s.name, strconv.Itoa(containerPort)).CombinedOutput()
	if err != nil {
		t.Fatalf("docker port %d: %v: %s", containerPort, err, strings.TrimSpace(string(out)))
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	idx := strings.LastIndex(line, ":")
	if idx < 0 {
		t.Fatalf("cannot parse docker port output: %q", line)
	}
	p, err := strconv.Atoi(strings.TrimSpace(line[idx+1:]))
	if err != nil {
		t.Fatalf("cannot parse port from %q: %v", line, err)
	}
	return p
}

func waitForSSHBanner(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			buf := make([]byte, 32)
			n, rerr := conn.Read(buf)
			conn.Close()
			if rerr == nil && strings.HasPrefix(string(buf[:n]), "SSH-") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("sshd on port %d never produced an SSH banner", port)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// endpointFor 造一个注册端点。
func (s *vtServer) endpoint(uid, root string, port int) Endpoint {
	return Endpoint{
		Host: "127.0.0.1", Port: port, User: vtUser, Password: vtPassword,
		HostKeyFingerprint: s.fingerprint, Root: root,
	}
}

// remoteState 经独立通道(docker exec)读远端文件字节——写后必观察
// 不走 transport 自己的眼。
func (s *vtServer) remoteFile(t *testing.T, path string) (string, bool) {
	t.Helper()
	out, err := dockerExec(t, s.name, "cat "+path)
	if err != nil {
		return "", false
	}
	return out, true
}

func (s *vtServer) remoteCount(t *testing.T, root string) int {
	t.Helper()
	out, err := dockerExec(t, s.name, "find "+root+" -type f | wc -l")
	if err != nil {
		t.Fatalf("count remote files: %v: %s", err, out)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("parse remote count %q: %v", out, err)
	}
	return n
}

func (s *vtServer) remoteSeed(t *testing.T, path, content string) {
	t.Helper()
	if out, err := dockerExec(t, s.name, fmt.Sprintf("printf '%%s' '%s' > %s", content, path)); err != nil {
		t.Fatalf("seed %s: %v: %s", path, err, out)
	}
}

// runSyncWithRetry 只重试 typed SERVER_BUSY(共享写面瞬态;与域 fixture
// 同纪律),其余错误原样返回。
func runSyncWithRetry(ctx context.Context, eng *domainsync.Engine, jobUID string) (domainsync.RunResult, error) {
	var res domainsync.RunResult
	var err error
	for i := 0; i < 5; i++ {
		res, err = eng.RunSync(ctx, jobUID)
		if err == nil || !errs.Is(err, errs.CodeServerBusy) {
			return res, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return res, err
}

// ---------------------------------------------------------------------------
// 竖切主体
// ---------------------------------------------------------------------------

func TestVerticalSFTPRemoteEndpoint(t *testing.T) {
	requireVerticalDocker(t)
	// 三条竖切腿容器互不相通,并行收总时长(naslo-wnrf;预算形态见文件头)。
	t.Parallel()
	srv := startVerticalSSHDEndpoint(t)
	ctx := context.Background()

	// --- 腿 0:能力探针(真实扩展协商 + 真实枚举)------------------------
	{
		c, cleanup, err := dialSFTP(srv.endpoint("probe", vtRoot, srv.sftpPort))
		if err != nil {
			t.Fatalf("probe dial: %v", err)
		}
		t.Logf("REAL SERVER advertisement: sftp v%d with %d extensions", c.version, len(c.extensions))
		for name, data := range c.extensions {
			t.Logf("  extension %s=%s", name, data)
		}
		cleanup()
	}
	transport := NewTransport(Registry{
		"vt-src":   srv.endpoint("vt-src", vtRoot+"/src", srv.sftpPort),
		"vt-dst":   srv.endpoint("vt-dst", vtRoot+"/dst", srv.sftpPort),
		"vt-nosub": srv.endpoint("vt-nosub", vtRoot+"/dst", srv.nosubPort),
		"vt-junk":  srv.endpoint("vt-junk", vtRoot+"/dst", srv.junkPort),
		"vt-dead":  srv.endpoint("vt-dead", vtRoot+"/dst", 1), // 127.0.0.1:1 拒连
		"vt-badkey": func() Endpoint {
			e := srv.endpoint("vt-badkey", vtRoot, srv.sftpPort)
			sum := sha256.Sum256([]byte("not-the-real-host-key"))
			e.HostKeyFingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
			return e
		}(),
		"vt-badpass": func() Endpoint {
			e := srv.endpoint("vt-badpass", vtRoot, srv.sftpPort)
			e.Password = "definitely-wrong-password"
			return e
		}(),
	}, t.TempDir()) // scratch 根(naslo-ty9o):读窗落数据面暂存,不落 /tmp

	// --- 腿 1:探针能力全在 ----------------------------------------------
	srcCaps, err := transport.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: "vt-src"})
	if err != nil {
		t.Fatalf("probe vt-src: %v", err)
	}
	t.Logf("REAL PROBE vt-src: %+v", srcCaps)
	if !srcCaps.Enumeration || !srcCaps.FencedWrite || !srcCaps.ContentIdentity || !srcCaps.ConditionalDeletion {
		t.Fatalf("real sshd must expose full capabilities, got %+v", srcCaps)
	}

	// --- 腿 2:身份(可验证、稳定、scope 绑定)----------------------------
	id1, err := transport.Identity(ctx, domainsync.EndpointSelector{StorageUID: "vt-src"})
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	id2, err := transport.Identity(ctx, domainsync.EndpointSelector{StorageUID: "vt-src"})
	if err != nil {
		t.Fatalf("identity again: %v", err)
	}
	t.Logf("REAL IDENTITY: %s (incarnation %d)", id1.IdentityDigest, id1.Incarnation)
	if id1.IdentityDigest == "" || id1.IdentityDigest != id2.IdentityDigest {
		t.Fatalf("identity must be stable across dials: %q vs %q", id1.IdentityDigest, id2.IdentityDigest)
	}
	idScope, err := transport.Identity(ctx, domainsync.EndpointSelector{StorageUID: "vt-src", Scope: "nested"})
	if err != nil {
		t.Fatalf("identity scoped: %v", err)
	}
	if idScope.IdentityDigest == id1.IdentityDigest {
		t.Fatal("identity must bind the scope (path repoint = identity drift)")
	}

	// --- 腿 3:扫描真实种子文件(摘要与本地 sha256 对照)-------------------
	scan, err := transport.Scan(ctx, domainsync.EndpointSelector{StorageUID: "vt-src"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if !scan.Complete || len(scan.Entries) != 2 {
		t.Fatalf("scan must be complete with 2 seeded files, got complete=%v n=%d", scan.Complete, len(scan.Entries))
	}
	wantAlpha := sha256.Sum256([]byte("alpha-bytes"))
	wantBeta := sha256.Sum256([]byte("beta-bytes"))
	byRel := map[string]syncFileEntry{}
	for _, e := range scan.Entries {
		byRel[e.Rel] = e
		t.Logf("REAL SCAN %s size=%d version=%s", e.Rel, e.Size, e.Version)
	}
	alpha, ok := byRel["a.txt"]
	if !ok || alpha.Version != "sha256:"+fmt.Sprintf("%x", wantAlpha) {
		t.Fatalf("a.txt version must be the real content digest: %+v", alpha)
	}
	if b, ok := byRel["nested/b.txt"]; !ok || b.Version != "sha256:"+fmt.Sprintf("%x", wantBeta) {
		t.Fatalf("nested/b.txt missing or wrong digest: %+v", b)
	}

	// --- 腿 4:引擎全量同步(legacy Profile;独立通道观察)----------------
	db := testutil.OpenControlClone(t)
	store := domainsync.NewStore(db)
	job, err := store.CreateJob(ctx, "vt-sync-job", domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: "vt-src"},
		Destination:    domainsync.EndpointRef{StorageUID: "vt-dst"},
		Direction:      domainsync.DirectionONE_WAY,
		ConflictPolicy: domainsync.ConflictFAIL,
		DeletePolicy:   domainsync.DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	eng := domainsync.NewEngine(domainsync.EngineDeps{DB: db, Transport: transport})
	res, err := runSyncWithRetry(ctx, eng, job.UID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.State != domainsync.RunCompleted {
		t.Fatalf("first run must complete: %+v (%s)", res, res.BlockedReason)
	}
	t.Logf("REAL RUN 1: state=%s created=%d updated=%d keptRemote=%d",
		res.State, res.Coverage.Created, res.Coverage.Updated, res.Coverage.KeptRemote)
	// 独立通道观察:字节与种子内容逐一对照(不走 transport 自己的眼)。
	for rel, wantContent := range map[string]string{
		vtRoot + "/dst/a.txt":        "alpha-bytes",
		vtRoot + "/dst/nested/b.txt": "beta-bytes",
	} {
		got, ok := srv.remoteFile(t, rel)
		if !ok || got != wantContent {
			t.Fatalf("independent observation of %s: got %q exists=%v want %q", rel, got, ok, wantContent)
		}
	}

	// --- 腿 5:幂等重跑(内容身份基线;零重写)----------------------------
	res2, err := runSyncWithRetry(ctx, eng, job.UID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if res2.State != domainsync.RunCompleted || res2.Coverage.Created != 0 || res2.Coverage.Updated != 0 {
		t.Fatalf("idempotent rerun must not rewrite: %+v", res2.Coverage)
	}
	t.Logf("REAL RUN 2 (idempotent): created=%d updated=%d", res2.Coverage.Created, res2.Coverage.Updated)

	// --- 腿 6:源漂移 → 条件替换(围栏内的真实更新)----------------------
	srv.remoteSeed(t, vtRoot+"/src/a.txt", "alpha-bytes-v2")
	res3, err := runSyncWithRetry(ctx, eng, job.UID)
	if err != nil {
		t.Fatalf("drift run: %v", err)
	}
	if res3.State != domainsync.RunCompleted || res3.Coverage.Updated != 1 {
		t.Fatalf("drift run must conditionally replace once: %+v", res3.Coverage)
	}
	if got, _ := srv.remoteFile(t, vtRoot+"/dst/a.txt"); got != "alpha-bytes-v2" {
		t.Fatalf("independent observation after update: %q", got)
	}
	t.Logf("REAL RUN 3 (drift): updated=%d", res3.Coverage.Updated)

	// --- 腿 7:围栏拒绝三连(错误期望/占用/条件删除漂移)-----------------
	win, err := transport.Read(ctx, domainsync.EndpointSelector{StorageUID: "vt-src"}, "a.txt")
	if err != nil {
		t.Fatalf("read window: %v", err)
	}
	defer abandonTestWindow(win)
	// 7a. no-replace 创建已存在的目的地。
	if _, err := transport.WriteNoReplace(ctx, domainsync.EndpointSelector{StorageUID: "vt-dst"}, "a.txt", win); !errors.Is(err, domainsync.ErrDestinationOccupied) {
		t.Fatalf("WriteNoReplace on existing must refuse with ErrDestinationOccupied, got %v", err)
	}
	// 7b. 条件替换输给错误期望版本。
	if _, err := transport.WriteConditionalReplace(ctx, domainsync.EndpointSelector{StorageUID: "vt-dst"},
		"a.txt", "sha256:"+"0000000000000000000000000000000000000000000000000000000000000000", win); !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("conditional replace with wrong expected must refuse, got %v", err)
	}
	if got, _ := srv.remoteFile(t, vtRoot+"/dst/a.txt"); got != "alpha-bytes-v2" {
		t.Fatalf("refused writes must leave remote untouched, got %q", got)
	}
	// 7c. 条件删除:漂移拒绝,正确版本执行,独立通道证实缺席。
	if err := transport.DeleteConditional(ctx, domainsync.EndpointSelector{StorageUID: "vt-dst"},
		"a.txt", "sha256:"+"deadbeef"); !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("drifted delete must refuse, got %v", err)
	}
	observed, err := transport.Verify(ctx, domainsync.EndpointSelector{StorageUID: "vt-dst"}, "a.txt")
	if err != nil {
		t.Fatalf("verify for delete pin: %v", err)
	}
	if err := transport.DeleteConditional(ctx, domainsync.EndpointSelector{StorageUID: "vt-dst"}, "a.txt", observed.Version); err != nil {
		t.Fatalf("fenced delete: %v", err)
	}
	if _, ok := srv.remoteFile(t, vtRoot+"/dst/a.txt"); ok {
		t.Fatal("deleted object must be absent at independent observation")
	}
	t.Log("REAL FENCE LEGS: occupied / drifted-replace / drifted-delete all refused; fenced delete executed and observed absent")

	// --- 腿 8:能力门控三态(实机)---------------------------------------
	// 8a. 无子系统端口:可达,确定性不支持。
	_, err = transport.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: "vt-nosub"})
	if !errors.Is(err, domainsync.ErrCapabilityUnsupported) {
		t.Fatalf("sshd without sftp subsystem must be a deterministic capability verdict, got %v", err)
	}
	t.Logf("REAL GATE (no subsystem): %v", err)
	// 8b. 非 SSH banner:协议类缺席。
	_, err = transport.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: "vt-junk"})
	if !errors.Is(err, domainsync.ErrCapabilityUnsupported) {
		t.Fatalf("non-SSH banner must be a deterministic capability verdict, got %v", err)
	}
	t.Logf("REAL GATE (non-SSH banner): %v", err)
	// 8c. 关闭端口:瞬态不可达,没有能力裁决。
	_, err = transport.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: "vt-dead"})
	if err == nil || errors.Is(err, domainsync.ErrCapabilityUnsupported) {
		t.Fatalf("closed port must NOT be a capability verdict, got %v", err)
	}
	t.Logf("REAL GATE (closed port, transient): %v", err)

	// 8d. 引擎实机:模式禁用不降级硬跑。dst 指向无子系统端口——引擎必须
	// 在扫描前 BLOCKED,远端零字节写入。
	gateJob, err := store.CreateJob(ctx, "vt-gate-job", domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: "vt-src"},
		Destination:    domainsync.EndpointRef{StorageUID: "vt-nosub"},
		Direction:      domainsync.DirectionONE_WAY,
		ConflictPolicy: domainsync.ConflictFAIL,
		DeletePolicy:   domainsync.DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create gate job: %v", err)
	}
	before := srv.remoteCount(t, vtRoot+"/dst")
	gateRes, err := runSyncWithRetry(ctx, eng, gateJob.UID)
	if err != nil {
		t.Fatalf("gate run: %v", err)
	}
	if gateRes.State != domainsync.RunBlocked || gateRes.BlockedReason != domainsync.BlockedCapabilityEndpointUnsupported {
		t.Fatalf("gate run must be BLOCKED(%s), got %+v", domainsync.BlockedCapabilityEndpointUnsupported, gateRes)
	}
	if after := srv.remoteCount(t, vtRoot+"/dst"); after != before {
		t.Fatalf("capability-blocked run must not touch the endpoint: %d -> %d files", before, after)
	}
	t.Logf("REAL GATE RUN: BLOCKED(%s), remote file count unchanged at %d", gateRes.BlockedReason, before)

	// 8e. 瞬态不可达的引擎面:ENDPOINT_UNAVAILABLE,非能力词。
	deadJob, err := store.CreateJob(ctx, "vt-dead-job", domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: "vt-src"},
		Destination:    domainsync.EndpointRef{StorageUID: "vt-dead"},
		Direction:      domainsync.DirectionONE_WAY,
		ConflictPolicy: domainsync.ConflictFAIL,
		DeletePolicy:   domainsync.DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create dead job: %v", err)
	}
	deadRes, err := runSyncWithRetry(ctx, eng, deadJob.UID)
	if err != nil {
		t.Fatalf("dead run: %v", err)
	}
	if deadRes.State != domainsync.RunBlocked || deadRes.BlockedReason != domainsync.BlockedEndpointUnavailable {
		t.Fatalf("dead run must be BLOCKED(%s), got %+v", domainsync.BlockedEndpointUnavailable, deadRes)
	}

	// --- 腿 9:宿主钥不匹配(确定性安全拒绝)与认证失败(无裁决)--------
	_, err = transport.Identity(ctx, domainsync.EndpointSelector{StorageUID: "vt-badkey"})
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != CodeSFTPHostKeyMismatch {
		t.Fatalf("host key mismatch must be typed %s, got %v", CodeSFTPHostKeyMismatch, err)
	}
	t.Logf("REAL HOSTKEY MISMATCH: %v", err)
	_, err = transport.Identity(ctx, domainsync.EndpointSelector{StorageUID: "vt-badpass"})
	if err == nil || errors.Is(err, domainsync.ErrCapabilityUnsupported) {
		t.Fatalf("auth failure must not be a capability verdict, got %v", err)
	}
	t.Logf("REAL AUTH FAILURE: %v", err)

	// --- 腿 10:MIRROR_MIRROR 全栈删除传播(显式授权)--------------------
	srv.remoteSeed(t, vtRoot+"/dst/orphan.txt", "orphan-bytes")
	mmJob, err := store.CreateJob(ctx, "vt-mirror-job", domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: "vt-src"},
		Destination:    domainsync.EndpointRef{StorageUID: "vt-dst"},
		Direction:      domainsync.DirectionONE_WAY,
		Mode:           domainsync.ModeMirrorMirror,
		DeletePolicy:   domainsync.DeleteMIRROR,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create mirror job: %v", err)
	}
	if _, err := eng.AuthorizeMirrorDeletion(ctx, mmJob.UID); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	// 源补一个文件,目的端有 orphan:本轮应 CREATE 它 + DELETE orphan。
	srv.remoteSeed(t, vtRoot+"/src/new.txt", "new-bytes")
	mmRes, err := runSyncWithRetry(ctx, eng, mmJob.UID)
	if err != nil {
		t.Fatalf("mirror run: %v", err)
	}
	if mmRes.State != domainsync.RunCompleted || mmRes.Coverage.DeletionsExecuted != 1 || mmRes.Coverage.DeletionsPlanned != 1 {
		t.Fatalf("mirror run must execute exactly the orphan deletion: %+v", mmRes)
	}
	if _, ok := srv.remoteFile(t, vtRoot+"/dst/orphan.txt"); ok {
		t.Fatal("orphan must be gone at independent observation")
	}
	if got, _ := srv.remoteFile(t, vtRoot+"/dst/new.txt"); got != "new-bytes" {
		t.Fatalf("new file must be propagated: %q", got)
	}
	t.Logf("REAL MIRROR RUN: deletions executed=%d (orphan gone at independent observation), created=%d",
		mmRes.Coverage.DeletionsExecuted, mmRes.Coverage.Created)
}

// abandonTestWindow 是竖切里窗口的确定性放弃(NX-0471 消费者纪律)。
func abandonTestWindow(w domainsync.SourceContent) {
	if c, ok := w.Content.(io.Closer); ok {
		_ = c.Close()
	}
}

// localWindow 构造一个本地字节窗口(不经网络;竖切交错腿的源替身)。
func localWindow(t *testing.T, content string) domainsync.SourceContent {
	t.Helper()
	tmp, err := os.CreateTemp("", "naslo-vt-window-")
	if err != nil {
		t.Fatalf("temp: %v", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		t.Fatalf("seed window: %v", err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("seek: %v", err)
	}
	sum := sha256.Sum256([]byte(content))
	digest := hex.EncodeToString(sum[:])
	return domainsync.SourceContent{
		Version: "sha256:" + digest,
		Digest:  digest,
		Size:    int64(len(content)),
		Content: &stagedWindow{file: tmp},
	}
}

// ---------------------------------------------------------------------------
// naslo-1hh:no-replace 发布的并发交错竖切
// ---------------------------------------------------------------------------

// TestVerticalSFTPNoReplaceFenceRace 钉死「围栏后并发创建者」的确定性
// 交错:独立通道在 stat 围栏之后、发布之前于远端创建同名对象。no-replace
// 发布必须拒绝(ErrDestinationOccupied)且绝不替换并发对象(§8.2;写后
// 必观察走 docker exec 的独立通道,不走 transport 自己的眼)。
func TestVerticalSFTPNoReplaceFenceRace(t *testing.T) {
	requireVerticalDocker(t)
	t.Parallel()
	srv := startVerticalSSHDEndpoint(t)
	ctx := context.Background()
	transport := NewTransport(Registry{
		"vt-race": srv.endpoint("vt-race", vtRoot+"/dst", srv.sftpPort),
	}, t.TempDir()) // scratch 根(naslo-ty9o)
	src := localWindow(t, "winner-bytes")

	// 并发创建者:恰好落在围栏之后、发布之前的远端创建(独立通道)。
	// 钩子挂在 transport 实例上(naslo-wnrf):并行腿互不触发对方的缝。
	transport.raceHook = func() {
		srv.remoteSeed(t, vtRoot+"/dst/race.txt", "intruder-bytes")
	}

	_, err := transport.WriteNoReplace(ctx,
		domainsync.EndpointSelector{StorageUID: "vt-race"}, "race.txt", src)
	if err == nil {
		// 修前红:posix-rename(rename(2) 覆盖语义)静默替换并发对象且
		// 冒充成功——本腿必须拦住这个形状。
		t.Fatal("raced no-replace publish returned success: the fence-to-publish window silently replaced a concurrent object")
	}
	if !errors.Is(err, domainsync.ErrDestinationOccupied) {
		t.Fatalf("raced no-replace publish must refuse with ErrDestinationOccupied, got %v", err)
	}
	// 独立通道观察:并发对象的字节必须原样存活(同尺寸替换也算替换)。
	if got, ok := srv.remoteFile(t, vtRoot+"/dst/race.txt"); !ok || got != "intruder-bytes" {
		t.Fatalf("intruder object must survive the refused publish: got %q exists=%v", got, ok)
	}
	// 拒绝面不得遗留 transport 暂存物。
	if out, err := dockerExec(t, srv.name, "ls -A "+vtRoot+"/dst"); err != nil || strings.TrimSpace(out) != "race.txt" {
		t.Fatalf("refused publish must clean its staging files, dst listing: %q (err=%v)", out, err)
	}
	t.Logf("REAL NO-REPLACE RACE: refused with %v; intruder bytes intact, staging clean", err)
}

// TestVerticalSFTPRenameSemantics 钉死经典 SSH_FXP_RENAME(type 18)在
// 真实 OpenSSH 上的行为(naslo-1hh 选型证据,工程纪律 9):已存在目标
// 确定性失败且目标字节原样存活(WriteNoReplace 的 no-replace 背书);
// 缺席目标正常改名;缺席源 NO_SUCH_FILE;posix-rename 同路径对照组
// 有意覆盖成功——两个动词是语义互补,不是彼此的替代。
func TestVerticalSFTPRenameSemantics(t *testing.T) {
	requireVerticalDocker(t)
	t.Parallel()
	srv := startVerticalSSHDEndpoint(t)
	c, cleanup, err := dialSFTP(srv.endpoint("vt-ren", vtRoot+"/dst", srv.sftpPort))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer cleanup()

	// 腿 1:缺席目标 → 正常改名(源离开,目标=源字节)。
	srv.remoteSeed(t, vtRoot+"/dst/ren-src.txt", "rename-me")
	if err := c.rename(vtRoot+"/dst/ren-src.txt", vtRoot+"/dst/ren-dst.txt"); err != nil {
		t.Fatalf("rename to an absent target must succeed: %v", err)
	}
	if _, ok := srv.remoteFile(t, vtRoot+"/dst/ren-src.txt"); ok {
		t.Fatal("rename must move the source away")
	}
	if got, ok := srv.remoteFile(t, vtRoot+"/dst/ren-dst.txt"); !ok || got != "rename-me" {
		t.Fatalf("renamed object bytes: %q exists=%v", got, ok)
	}

	// 腿 2:已存在目标 → 确定性失败,目标字节原样存活。
	srv.remoteSeed(t, vtRoot+"/dst/occupant.txt", "occupant-bytes")
	err = c.rename(vtRoot+"/dst/ren-dst.txt", vtRoot+"/dst/occupant.txt")
	if err == nil {
		t.Fatal("classic RENAME must fail on an existing target (OpenSSH race-free link-based rename)")
	}
	if got, ok := srv.remoteFile(t, vtRoot+"/dst/occupant.txt"); !ok || got != "occupant-bytes" {
		t.Fatalf("failed rename must leave the target intact: got %q exists=%v", got, ok)
	}
	t.Logf("REAL RENAME on existing target: %v (occupant bytes intact)", err)

	// 腿 3:缺席源 → NO_SUCH_FILE sentinel(确定性缺失词)。
	if err := c.rename(vtRoot+"/dst/definitely-absent.txt", vtRoot+"/dst/whatever.txt"); !errors.Is(err, errSFTPNoSuchFile) {
		t.Fatalf("renaming an absent source must map NO_SUCH_FILE, got %v", err)
	}

	// 腿 4:posix-rename 对照组——同路径,扩展语义有意覆盖成功。
	if err := c.posixRename(vtRoot+"/dst/ren-dst.txt", vtRoot+"/dst/occupant.txt"); err != nil {
		t.Fatalf("posix-rename must overwrite by design (the contrast leg): %v", err)
	}
	if got, ok := srv.remoteFile(t, vtRoot+"/dst/occupant.txt"); !ok || got != "rename-me" {
		t.Fatalf("posix-rename must replace the occupant: got %q exists=%v", got, ok)
	}
	t.Log("REAL VERBS: classic RENAME refuses existing targets; posix-rename overwrites — semantic complements")
}

// TestVerticalSFTPDeleteFenceRace 钉死「围栏后并发改写者」在条件删除上的
// 真机时序(naslo-yl43):独立通道在路径面围栏之后、捕获改名之前于远端
// 置换目的端内容。收窄后的删除必须拒绝(ErrDestinationChanged)且并发新
// 内容原样存活(§8.2「一侧删除,另一侧已修改 → 保留修改内容」);写后
// 必观察走 docker exec 的独立通道,不走 transport 自己的眼。修前形状
// (fence→remove 的 check-then-act 删掉并发新内容并冒充成功)的确定性
// 红在 delete_race_test.go 的 wire 层钉测复现。
func TestVerticalSFTPDeleteFenceRace(t *testing.T) {
	requireVerticalDocker(t)
	t.Parallel()
	srv := startVerticalSSHDEndpoint(t)
	ctx := context.Background()
	transport := NewTransport(Registry{
		"vt-delrace": srv.endpoint("vt-delrace", vtRoot+"/dst", srv.sftpPort),
	}, t.TempDir()) // scratch 根(naslo-ty9o)
	selector := domainsync.EndpointSelector{StorageUID: "vt-delrace"}

	// 种子目的端对象,经 Verify 取其真实版本 token(围栏期望)。
	srv.remoteSeed(t, vtRoot+"/dst/race.txt", "authorized-bytes")
	observed, err := transport.Verify(ctx, selector, "race.txt")
	if err != nil {
		t.Fatalf("verify seed: %v", err)
	}

	// 并发改写者:恰好落在路径面围栏之后、捕获改名之前的远端置换
	// (独立通道注入;钩子挂在本实例上,生产恒 nil)。
	transport.raceHook = func() {
		srv.remoteSeed(t, vtRoot+"/dst/race.txt", "newer-bytes")
	}

	delErr := transport.DeleteConditional(ctx, selector, "race.txt", observed.Version)
	if !errors.Is(delErr, domainsync.ErrDestinationChanged) {
		t.Fatalf("raced delete must refuse with ErrDestinationChanged, got %v", delErr)
	}
	// 独立通道观察:并发置换的字节必须原样存活(删除被拒,不是删错对象)。
	if got, ok := srv.remoteFile(t, vtRoot+"/dst/race.txt"); !ok || got != "newer-bytes" {
		t.Fatalf("the concurrent replacement must survive the refused delete: got %q exists=%v", got, ok)
	}
	// 拒绝面不得遗留 transport 暂存物(捕获物已经 no-replace 放回消费)。
	if out, lerr := dockerExec(t, srv.name, "ls -A "+vtRoot+"/dst"); lerr != nil || strings.TrimSpace(out) != "race.txt" {
		t.Fatalf("refused delete must leave no staging leftovers, dst listing: %q (err=%v)", out, lerr)
	}
	t.Logf("REAL DELETE RACE: refused with %v; replacement bytes intact, staging clean", delErr)
}

// syncFileEntry 是 Scan 条目的本地投影(避免与域名冲突的别名)。
type syncFileEntry = domainsync.FileEntry

// ---------------------------------------------------------------------------
// naslo-twpdy:寻址面「链接不映射」围栏的真机竖切
// ---------------------------------------------------------------------------

// TestVerticalSFTPSymlinkFence 钉死新原语(LSTAT/READLINK)在真实 OpenSSH
// 上的围栏语义(工程纪律 9:客户端对服务端行为的一切假设真机钉测):
// 远端经独立通道(docker exec ln -s)把已同步文件换成指向 scope 外的
// 符号链接后——①Scan 仍跳 symlink 不映射(枚举面不回归);②Read/
// Verify/DeleteConditional 全部在 lstat+regular+readlink 围栏 typed 拒绝,
// scope 外字节零离开端点;③围栏腿消费的正是真机的 LSTAT/READLINK 应答
// (脚本服务器只钉词汇表与客户端实现,真机钉原语语义)。
func TestVerticalSFTPSymlinkFence(t *testing.T) {
	requireVerticalDocker(t)
	t.Parallel()
	srv := startVerticalSSHDEndpoint(t)
	ctx := context.Background()
	transport := NewTransport(Registry{
		"vt-link": srv.endpoint("vt-link", vtRoot+"/dst", srv.sftpPort),
	}, t.TempDir())
	sel := domainsync.EndpointSelector{StorageUID: "vt-link"}

	// Scan 观察的常规文件事实(换靶前的枚举面)。
	srv.remoteSeed(t, vtRoot+"/dst/victim.txt", "regular-synced-bytes")
	scan, err := transport.Scan(ctx, sel)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if !scan.Complete || len(scan.Entries) != 1 {
		t.Fatalf("pre-swap scan = complete=%v entries=%d", scan.Complete, len(scan.Entries))
	}

	// 独立通道换靶:victim.txt → 指向 scope 外(/etc)的符号链接。
	if out, err := dockerExec(t, srv.name,
		fmt.Sprintf("rm %s/dst/victim.txt && ln -s /etc/hostname %s/dst/victim.txt", vtRoot, vtRoot)); err != nil {
		t.Fatalf("swap to symlink: %v: %s", err, strings.TrimSpace(out))
	}

	// ①枚举面不回归:符号链接是有意识的不映射,不进条目。
	scan2, err := transport.Scan(ctx, sel)
	if err != nil {
		t.Fatalf("post-swap scan: %v", err)
	}
	if !scan2.Complete || len(scan2.Entries) != 0 {
		t.Fatalf("post-swap scan must skip the symlink: complete=%v entries=%+v", scan2.Complete, scan2.Entries)
	}

	// ②寻址面围栏:三个动词全部 typed 拒绝,scope 外字节(/etc/hostname)
	// 零离开端点。
	_, err = transport.Read(ctx, sel, "victim.txt")
	if err == nil {
		t.Fatal("REAL RED (naslo-twpdy): Read served a version window over a dereferenced out-of-scope symlink target")
	}
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeNotFound {
		t.Fatalf("Read must refuse the symlink typed NOT_FOUND, got %v", err)
	}
	_, err = transport.Verify(ctx, sel, "victim.txt")
	if !errors.As(err, &typed) || typed.Code != errs.CodeNotFound {
		t.Fatalf("Verify must refuse the symlink typed NOT_FOUND, got %v", err)
	}
	err = transport.DeleteConditional(ctx, sel, "victim.txt", scan.Entries[0].Version)
	if !errors.As(err, &typed) || typed.Code != errs.CodeNotFound {
		t.Fatalf("DeleteConditional must refuse the symlink typed NOT_FOUND, got %v", err)
	}
	// 独立通道观察:链接本体仍在(删除被围栏拒绝,零扰动)。
	if out, ok := srv.remoteFile(t, vtRoot+"/dst/victim.txt"); !ok {
		t.Fatalf("the symlink must survive the refused delete (ls said %q)", out)
	}
	t.Logf("REAL SYMLINK FENCE: scan skips the link; Read/Verify/Delete all refuse typed NOT_FOUND on a real OpenSSH LSTAT/READLINK answer")
}
