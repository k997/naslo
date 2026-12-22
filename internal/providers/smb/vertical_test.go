package smb

// 真二进制竖切(naslo-f7k.3 验收;docs/audit/nexora/reports/adapters-a.md:79
// control_real_live_test 形态——隔离临时 smbd 实例:自有 lock/state/cache/
// pid/private/ncalrpc/log 目录 + 高端口 + -l 配置前日志)。全部腿打真命令类:
// 渲染 → smbd 启动 → 端口证明 → testparm 三链 → 管理切片 digest 全等 →
// reload → digest 不变 → 改配置 → reload → digest 全等(新)→ 宿主手改 →
// 漂移 → 优雅停机 → 端口 refused。
//
// 隔离事实(本机 Samba 4.25 实测钉死,探测记录见票面简报):
//   - ncalrpc dir 必须隔离:缺它 smbd 撞宿主 /run/samba/ncalrpc(宿主
//     smbd 已占用,非 root 报 "Failed to create pipe directory");
//   - 渲染器的 interfaces = addr/port 形态是真实 Samba 语法
//     (testparm: server smb transports = <port>);
//   - smbcontrol 投递只认该配置的总线:--configfile= 指向隔离配置,
//     "smbd" 目的地只达本实例(宿主 /run/samba 总线不可见)。
//
// 账号腿(useradd + smbpasswd <username>)是 root 专属工具(Samba 4.25
// 实测:非 root 递用户名 → 打印 usage 退出 1;useradd → "Permission
// denied")。euid != 0 的宿主上该腿显式 t.Skip 登记原因——不是工具缺席,
// 是工具自身的 euid 门槛;门的 typed 语义与 stdin/argv/账本卫生在
// sync_test.go 的 seam 层全量覆盖,不因跳过而缺。
//
// 二进制缺席的宿主(无 samba)沿用 observer_test.go 的 requireClass 先例
// 显式跳过。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/sqlite"
)

// isolatedSmbd 是一个隔离实例的全部素材。
type isolatedSmbd struct {
	root     string
	spec     Spec   // ConfigPath/Address/Port/LogBase 已钉
	confPath string // spec.ConfigPath 的别名
	plumbing string // [global] 宿主管道前奏(隔离所需,非管理切片)
}

// newIsolatedSmbd builds the directories, a free high port, and the plumbing
// prelude. The caller appends the rendered artifact and starts the daemon.
func newIsolatedSmbd(t *testing.T) *isolatedSmbd {
	t.Helper()
	// Samba's messaging socket lives below private/msg.sock. t.TempDir
	// embeds the full test name, overflowing sockaddr_un under long TMPDIRs.
	root, err := os.MkdirTemp("", "smb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove isolated smbd directory: %v", err)
		}
	})
	for _, dir := range []string{"lock", "state", "cache", "pid", "private", "ncalrpc", "log"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	port := freePort(t)
	spec := Spec{
		Address:    "127.0.0.1",
		Port:       port,
		ConfigPath: filepath.Join(root, "smb.conf"),
		LogBase:    filepath.Join(root, "log"),
	}
	v := &isolatedSmbd{root: root, spec: spec, confPath: spec.ConfigPath}
	// 隔离目录钉(naslo-lzw 起归管理切片):role 与六目录经
	// RenderInput.StateDir 由渲染器发射(managedGlobal 的实例隔离块),
	// 管道前奏只保留非管理键——testparm 合并转储里这些键的值因此来源
	// 唯一(管理块),L3 重发射 digest 按构造可比。
	v.plumbing = fmt.Sprintf(`[global]
  log file = %[1]s/log/log.%%m
  log level = 1
  passdb backend = tdbsam
  smb ports = %[2]d
`, root, port)
	// 停机保险:测试失败路径上也把残留 smbd 收掉(读 pid 文件,TERM)。
	t.Cleanup(v.killLeftover)
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		t.Logf("isolated smbd: euid=%d argv=%q", os.Geteuid(), SmbdStartArgs(v.confPath, v.spec.LogBase))
		_ = filepath.WalkDir(filepath.Join(root, "log"), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				t.Logf("smbd log %s: %v", path, err)
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			body, readErr := os.ReadFile(path)
			t.Logf("smbd log %s: %s (read error: %v)", path, body, readErr)
			return nil
		})
	})
	return v
}

// withPassdbFile swaps the plumbing's passdb backend for the flat smbpasswd
// file backend rooted at path (f7k.4 权限面竖切的 fixture:非 root 无法经
// smbpasswd/pdbedit 播种 tdbsam——两者都是 root 专属工具;平面文件后端让
// 认证腿在本进程用户的 uid 上成立,不为测试造特权要求)。整行替换、不追
// 加重复参数(smb.conf 同名参数后写覆盖,赌覆盖次序是形状撒谎)。
func (v *isolatedSmbd) withPassdbFile(path string) *isolatedSmbd {
	if !strings.Contains(v.plumbing, "  passdb backend = tdbsam\n") {
		panic("vertical plumbing no longer carries the tdbsam line; update withPassdbFile")
	}
	v.plumbing = strings.Replace(v.plumbing,
		"  passdb backend = tdbsam\n",
		"  passdb backend = smbpasswd\n  smb passwd file = "+path+"\n", 1)
	return v
}

// write renders in and publishes plumbing+artifact as the instance config.
// 管理切片在文件后段:parseConfig/testparm 都不关心节序,观察侧只重发射
// 管理切片(管道参数不进 digest)。
func (v *isolatedSmbd) write(t *testing.T, in RenderInput) Artifact {
	t.Helper()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(v.confPath, []byte(v.plumbing+art.Body), 0o644); err != nil {
		t.Fatal(err)
	}
	return art
}

// observeDigest runs the L2 probe on the real config and re-emits the
// managed slice through the renderer core — 渲染 digest 与观察解析 digest
// 的全等断言就发生在这里(HOST-006:这一层证明的是文件身份;内存级
// "已加载"证明属协议行为,f7k.5)。
func (v *isolatedSmbd) observeDigest(t *testing.T) string {
	t.Helper()
	l2, err := ParseConfigFile(context.Background(), v.confPath)
	if err != nil {
		t.Fatalf("L2 probe channel: %v", err)
	}
	if l2.Outcome != ConfigParsable {
		t.Fatalf("L2 = %s (%s), want Parsable", l2.Outcome, l2.Detail)
	}
	return digestOf(observedManagedBody(*l2.Parsed, testInstanceUID))
}

// killLeftover reads the pid directory and terminates any surviving daemon.
func (v *isolatedSmbd) killLeftover() {
	entries, err := os.ReadDir(filepath.Join(v.root, "pid"))
	if err != nil {
		return
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(v.root, "pid", e.Name()))
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || pid <= 1 {
			continue
		}
		syscall.Kill(pid, syscall.SIGTERM)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// verticalInput builds the render input for one share on the isolated port.
// f7k.4 起每个管理 share 必带授权行(渲染器拒绝无准入门的 share);本
// 竖切的主题是渲染/reload/观察链,行集给一个词汇内的固定主体即可。
// stateDir 携带隔离实例的状态根(实例隔离块归管理切片,见
// newIsolatedSmbd 的 plumbing 注)。
func verticalInput(shareName, sharePath string, port int, stateDir string) RenderInput {
	return RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{{Name: shareName, Path: sharePath, Visible: true, ACLMode: ACLNative,
			Access: []PrincipalAccess{{Username: "naslo-vertical", Access: rights.AccessReadWrite}}}},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: port}},
		RequireEncryption: true,
		StateDir:          stateDir,
	}
}

// TestVerticalIsolatedInstanceRenderReloadDigest:核心验收——隔离 smbd 实例
// 上 渲染→启动→reload→观察 的 digest 全等,与 reload 生效的文件级证据
// (v1→v2 digest 跟随)。
func TestVerticalIsolatedInstanceRenderReloadDigest(t *testing.T) {
	requireClass(t, ClassTestparm)
	requireClass(t, ClassDaemon)
	requireClass(t, ClassReload)
	requireClass(t, ClassShutdown)

	v := newIsolatedSmbd(t)
	shareDir := filepath.Join(v.root, "share")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second

	// 1. 渲染 v1 → 落盘(管道前奏+管理片段)→ 启动隔离实例(真 daemon 类)。
	in1 := verticalInput("vertical 验收", shareDir, v.spec.Port, v.root)
	art1 := v.write(t, in1)
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing {
		t.Fatalf("start state = %q (%s; err=%v), want serving", start.State, start.Detail, start.Err)
	}
	if start.Port.Outcome != PortServing {
		t.Fatalf("port proof = %s (%s), want serving", start.Port.Outcome, start.Port.Detail)
	}
	// 完成证明是端口证据,不是 exit 0:receipt 上两者分离可读。
	if start.Detail == "" || !strings.Contains(start.Detail, "port proof") {
		t.Fatalf("the serving receipt must name its proof: %q", start.Detail)
	}

	// 2. 观察三链:管理切片 digest == 渲染 digest(全等断言 #1)。
	if got := v.observeDigest(t); got != art1.Digest {
		t.Fatalf("observed managed digest %s != rendered digest %s", got, art1.Digest)
	}

	// 3. reload(真 smbcontrol 类,D-42 形态):digest 不变。
	res, err := executil.Run(ctx, ClassReload, SmbcontrolReloadArgs(v.confPath), nil)
	if err != nil {
		t.Fatalf("reload leg: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("reload exited %d: %s", res.ExitCode, res.Stderr)
	}
	if got := v.observeDigest(t); got != art1.Digest {
		t.Fatalf("digest moved across a no-op reload: %s != %s", got, art1.Digest)
	}

	// 4. 改配置(v2:share 改名+改只读)→ 落盘 → reload → digest == v2。
	in2 := verticalInput("vertical 验收2", shareDir, v.spec.Port, v.root)
	in2.Shares[0].Visible = false
	art2 := v.write(t, in2)
	if art2.Digest == art1.Digest {
		t.Fatal("v2 must render a different digest")
	}
	res, err = executil.Run(ctx, ClassReload, SmbcontrolReloadArgs(v.confPath), nil)
	if err != nil {
		t.Fatalf("reload leg: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("reload exited %d: %s", res.ExitCode, res.Stderr)
	}
	// reload ACK 不是证据(HOST-006);digest 跟随 v1→v2 才是本票内的
	// 文件级生效证据。
	if got := v.observeDigest(t); got != art2.Digest {
		t.Fatalf("after v2+reload: observed %s != rendered %s (the reload pipeline is broken)", got, art2.Digest)
	}

	// 5. 宿主手改管理值(路径值改一个字符)→ 观察漂移(与 L3 同款机制)。
	handEdited := strings.Replace(v.plumbing+art2.Body, shareDir, shareDir+"X", 1)
	if err := os.WriteFile(v.confPath, []byte(handEdited), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := v.observeDigest(t); got == art2.Digest {
		t.Fatal("a hand-edited managed value must drift the observed digest")
	}
	// 诚实收尾:把文件写回 v2,digest 复现(观察机制可复算)。
	if err := os.WriteFile(v.confPath, []byte(v.plumbing+art2.Body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := v.observeDigest(t); got != art2.Digest {
		t.Fatalf("restored config must reproduce the digest: %s != %s", got, art2.Digest)
	}

	// 6. 优雅停机(真 shutdown 类):完成证明=端口 refused(HOST-010)。
	stop, err := ctl.Stop(ctx, v.spec)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if stop.State != StateProvablyDead || stop.Port.Outcome != PortRefused {
		t.Fatalf("stop receipt = %+v, want provably-dead via port refusal", stop)
	}
}

// TestVerticalAccountLifecycle 是账号腿的真二进制竖切:euid 0 时真跑
// useradd + smbpasswd + pdbedit 枚举观察;非 root 显式跳过(原因登记,
// 见文件头)。占位不覆盖已建立凭据的 typed 负例在这里与 seam 层双重钉死。
func TestVerticalAccountLifecycle(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("the live establish leg needs euid 0: useradd and smbpasswd <username> are root-only tools (pinned live on this host: useradd exits 'Permission denied', smbpasswd with a username argument prints usage and exits 1); the typed gate and secret-hygiene coverage runs in sync_test.go regardless")
	}
	requireClass(t, ClassUserAdd)
	requireClass(t, ClassPasswdSet)

	v := newIsolatedSmbd(t)
	// 账号腿不需要活实例:smbpasswd 只用配置定位隔离 passdb(private dir)。
	art := v.write(t, verticalInput("账号 竖切", filepath.Join(v.root, "share"), v.spec.Port, v.root))
	_ = art

	uid := freeUID(t)
	username := "naslo-vt-" + randomSuffix(t)
	t.Cleanup(func() { removeUser(t, username) })

	// 门台账(naslo-eo2)在真实控制库上(v024 smb_account_gates;隔离
	// 实例根下的临时库,bootstrap 全链迁移)。
	gateDB, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(v.root, "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open gate control db: %v", err)
	}
	t.Cleanup(func() { _ = gateDB.Close() })
	ledger := NewAccountLedger(gateDB)
	sync := NewSync(ledger)
	gid := freeUID(t)
	spec := AccountSpec{UID: int64(uid), GID: int64(gid), Username: username, ConfigPath: v.confPath}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. 占位供给:useradd 受限形态 + smbpasswd 随机 32B(真二进制)。
	r1, err := sync.ProvisionPlaceholder(ctx, spec)
	if err != nil {
		t.Fatalf("placeholder: %v", err)
	}
	if r1.State != AccountPlaceholder || !r1.Acked || r1.Generation != 1 {
		t.Fatalf("placeholder receipt = %+v, want placeholder/acked/gen 1", r1)
	}
	if _, err := user.LookupId(strconv.Itoa(uid)); err != nil {
		t.Fatalf("the OS user must exist after provisioning: %v", err)
	}
	if !pdbeditLists(t, v.confPath, username) {
		t.Fatal("pdbedit must enumerate the provisioned account (写后必观察)")
	}

	// 2. 显式建立(真实密码,经 stdin 一次交付)→ 升级 established。
	pw1 := []byte("vertical-电池-staple-42!")
	r2, err := sync.Establish(ctx, spec, pw1)
	if err != nil {
		t.Fatalf("establish: %v", err)
	}
	if r2.State != AccountEstablished || !r2.Acked || r2.Generation != 2 {
		t.Fatalf("establish receipt = %+v, want established/acked/gen 2", r2)
	}
	if !pdbeditLists(t, v.confPath, username) {
		t.Fatal("pdbedit must still enumerate the account after establish")
	}

	// 3. 占位负例(NX-0048):typed 拒绝,账号与账本原状。
	r3, err := sync.ProvisionPlaceholder(ctx, spec)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("placeholder over established: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if r3.State != "" {
		t.Fatalf("a refused placeholder records nothing: %+v", r3)
	}
	if !pdbeditLists(t, v.confPath, username) {
		t.Fatal("the account must survive a refused placeholder untouched")
	}
	if st, gen, _, _ := ledger.Lookup(ctx, spec.UID); st != AccountEstablished || gen != 2 {
		t.Fatalf("gate after refusal = %q/%d, want established/2", st, gen)
	}

	// 4. 再建立(密码轮换):established→established,代次 +1。
	pw2 := []byte("rotation-#2-密码-九-8")
	r4, err := sync.Establish(ctx, spec, pw2)
	if err != nil || r4.State != AccountEstablished || r4.Generation != 3 {
		t.Fatalf("rotation = %+v/%v, want established/gen 3", r4, err)
	}

	// 5. 秘密卫生:账本表内容与隔离 passdb 的字节扫描(带阳性对照)。
	raw := ledgerTableBytes(t, ledger)
	passdb, err := os.ReadFile(filepath.Join(v.root, "private", "passdb.tdb"))
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range [][]byte{pw1, pw2, []byte("vertical-电池"), []byte("rotation-#2")} {
		if bytes.Contains(raw, probe) {
			t.Fatalf("the ledger leaks credential material: %q", probe)
		}
		if bytes.Contains(passdb, probe) {
			t.Fatalf("passdb.tdb stores the plaintext password: %q", probe)
		}
	}
	// 阳性对照:同一扫描器必须能命中(证明扫描器没有失效)。
	control := filepath.Join(v.root, "positive-control")
	if err := os.WriteFile(control, pw1, 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(control)
	controlBytes, err := os.ReadFile(control)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(controlBytes, pw1) {
		t.Fatal("the scanner is broken: the positive control must hit")
	}
}

// freeUID picks the first unused uid from a test range (≥1000: NAS-managed
// accounts never squat the reserved system band).
func freeUID(t *testing.T) int {
	t.Helper()
	for uid := 12000; uid < 12100; uid++ {
		if _, err := user.LookupId(strconv.Itoa(uid)); err != nil {
			return uid
		}
	}
	t.Fatal("no free uid in the test range")
	return 0
}

// randomSuffix builds an unpredictable username tail (the alphabet is the
// account name one).
func randomSuffix(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(raw)
}

// pdbeditLists enumerates the isolated passdb (写后必观察的枚举面;真
// pdbedit,-L --configfile=)。
func pdbeditLists(t *testing.T, confPath, username string) bool {
	t.Helper()
	bin, err := exec.LookPath("pdbedit")
	if err != nil {
		t.Skipf("pdbedit absent on this host: %v", err)
	}
	out, err := exec.Command(bin, "-L", "--configfile="+confPath).CombinedOutput()
	if err != nil {
		t.Fatalf("pdbedit -L: %v: %s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, username+":") || strings.HasPrefix(line, username+" ") || line == username {
			return true
		}
	}
	return false
}

// removeUser undoes the OS-user side effect (root-gated; best effort — the
// cleanup pattern stays, but absence and failure are both registered in the
// visible log: the root leg's real useradd leaves a real host account that
// silently lingers when userdel is missing or fails, and an unregistered
// residue is invisible, naslo-iqp6).
func removeUser(t *testing.T, username string) {
	t.Helper()
	bin, err := exec.LookPath("userdel")
	if err != nil {
		t.Logf("cleanup ledger: userdel absent on this host (%v) — the OS account %q created by the root leg really stays on the host", err, username)
		return
	}
	if out, err := exec.Command(bin, username).CombinedOutput(); err != nil {
		t.Logf("cleanup ledger: userdel %s failed: %v: %s — the OS account stays on the host", username, err, out)
	}
}
