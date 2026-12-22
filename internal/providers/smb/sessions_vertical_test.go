package smb

// 撤权会话终止的真二进制竖切(naslo-hm4.5 验收;vertical_test.go 先例:
// 隔离临时 smbd + 真 smbclient + 真命令类)。
//
// 两条腿按 euid 分工,同一测试:
//
//	root(VM golden 以 sudo 运行,smb-vertical.sh 先例):
//	  枚举基线(share 零连接)→ 建立真 SMB3 会话(保活 smbclient)→
//	  枚举可见(写后必观察:已建立会话进表)→ DrainShare → drained
//	  (After 枚举零连接——票面验收"权限变更后已建立会话被终止"的
//	  枚举级证明)→ 撤权规则(移出 valid users)+ 真 reload → 重连
//	  NT_STATUS_ACCESS_DENIED(终止不复活:重连按新规则重新求值)。
//	  root 侧逐字记录真实 smbstatus 枚举行(D-47 形状取证)。
//	非 root(本机;Samba 4.25 实测 smbstatus root-only,stderr 固定
//	短语,-f 不豁免):
//	  同样建立真会话 → DrainShare 交付 close-share(ACK)→ 枚举腿
//	  如实 Known=false → 回执必须 State=unknown 且不谎报 drained——
//	  票面验收另一半("无法证明失效时返回带范围的如实状态")在真机
//	  上的钉死。服务器侧观察=实例日志两行(本机 4.25 实测钉死):
//	    建立:`check_ntlm_password: authentication for user [<u>] … succeeded`
//	    终止:`conn_force_tdis: Forcing close of share '<share>'`
//	  wire 级收尾同 root 腿:撤权+reload 后重连被拒。
//
// 账号供给随 euid:root 用真账号链(useradd 不带 --system + smbpasswd -a
// 播种,acceptance_test.go 的 VM 实机钉死模式;root 自身 uid<1000 过不了
// Samba min domain uid);非 root 用平面 passdb(smbpasswdEntry,uid≥1000
// 门,verticalperm_test.go 先例)。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/executil"
)

const drainShareName = "drainshare"

func TestVerticalSessionDrain(t *testing.T) {
	requireClass(t, ClassDaemon)
	requireClass(t, ClassReload)
	requireClass(t, ClassCloseShare)
	smbclient := lookSbin("smbclient")
	if smbclient == "" {
		t.Skip("smbclient absent on this host: the wire-level session proof needs a real client")
	}

	v := newIsolatedSmbd(t)
	// 服务器侧观察行(auth succeeded / conn_force_tdis)在 level 2 才稳定
	// 入日志(本机 4.25 实测);把 plumbing 的日志级别提到 2。
	if !strings.Contains(v.plumbing, "  log level = 1\n") {
		t.Fatal("vertical plumbing no longer carries the log level line; update the drain test")
	}
	v.plumbing = strings.Replace(v.plumbing, "  log level = 1\n", "  log level = 2\n", 1)

	shareDir := filepath.Join(v.root, drainShareName)
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(shareDir, "a.txt")
	if err := os.WriteFile(marker, []byte("drain probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second
	logPath := filepath.Join(v.root, "log", "log.smbd")

	// 账号与口令(随 euid 分工);先落一份占位配置供 smbpasswd 定位
	// passdb(private dir 由配置划界)。
	password := "drain-竖切-密码-42!"
	var username string
	root := os.Geteuid() == 0
	if root {
		// VM/root:t.TempDir 的两层(os.MkdirTemp 链)恒 0700 root——连接
		// 主体(uid≥1000)无法穿越,任何文件访问都在 POSIX 层 ACCESS_DENIED,
		// 与 SMB 面无关(NATIVE ACL 语义:内核权限是权威,§6.1;先例
		// acceptance_test.go newAcceptanceChain 同款处置)。0711 放行穿越、
		// 不放行列目录(兄弟子树互不可见)。
		if err := os.Chmod(filepath.Dir(v.root), 0o711); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(v.root, 0o711); err != nil {
			t.Fatal(err)
		}
	}
	v.write(t, drainInput(drainShareName, shareDir, v.spec.Port, v.root, "placeholder-account"))
	if root {
		// 账号供给走 acceptance_test.go 的 VM 实机钉死模式:useradd 不带
		// --system(--system 段 uid<1000 被 Samba min domain uid 拒认证);
		// smbpasswd -a -s 播种首条目(生产 argv 无 -a 对 fresh passdb 必败,
		// VM 实机钉过)。executil 的钉面 argv 属生产供给链(sync.go),本
		// 竖切的 root 分支与该链解耦。
		useradd, smbpasswd := lookSbin("useradd"), lookSbin("smbpasswd")
		if useradd == "" || smbpasswd == "" {
			t.Skip("useradd/smbpasswd absent on this host: the root-branch account fixture needs the real tools")
		}
		username = "naslo-drain-" + randomSuffix(t)
		t.Cleanup(func() { removeUser(t, username) })
		if out, uerr := exec.Command(useradd, "--no-create-home", "--shell", "/usr/sbin/nologin", username).CombinedOutput(); uerr != nil {
			t.Fatalf("useradd %s: %v: %s", username, uerr, out)
		}
		if out, serr := runStdinTool(smbpasswd, []string{"-c", v.confPath, "-a", "-s", username}, []byte(password)); serr != nil {
			t.Fatalf("smbpasswd -a %s: %v: %s", username, serr, out)
		}
	} else {
		me, err := user.Current()
		if err != nil {
			t.Fatalf("resolve current user: %v", err)
		}
		if uid, err := strconv.Atoi(me.Uid); err != nil || uid < 1000 {
			t.Skipf("current uid %s is below Samba's min domain uid: the flat-passdb auth leg would fail for a non-account reason", me.Uid)
		}
		username = me.Username
		passdb := filepath.Join(v.root, "smbpasswd")
		if err := os.WriteFile(passdb, []byte(smbpasswdEntry(me.Username, me.Uid, []byte(password))), 0o600); err != nil {
			t.Fatal(err)
		}
		v.withPassdbFile(passdb)
	}
	authFile := filepath.Join(v.root, "authfile")
	if err := os.WriteFile(authFile, []byte(fmt.Sprintf("username = %s\npassword = %s\n", username, password)), 0o600); err != nil {
		t.Fatal(err)
	}

	// 渲染 v1(valid users=账号)→ 落盘 → 启动(真 daemon 类)。
	v.write(t, drainInput(drainShareName, shareDir, v.spec.Port, v.root, username))
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing {
		t.Fatalf("start receipt = %+v, want serving", start)
	}

	// 基线:一次性连接证明账号+share 准入可用(会话建立的先决)。
	if out, err := runDrainSmbClient(ctx, smbclient, v.confPath, v.spec.Port, drainShareName, authFile, "ls"); err != nil {
		t.Fatalf("baseline connect refused (rules v1 must admit the account): %v: %s", err, out)
	}

	// root 腿前置:枚举通道可用 + 空闲实例 share 零连接。
	if root {
		base, berr := ctl.EnumerateSessions(ctx, v.spec)
		if berr != nil || !base.Known {
			t.Fatalf("root enumeration must be a usable evidence channel: known=%v err=%v detail=%s", base.Known, berr, base.Detail)
		}
		if got := base.onShare(drainShareName); len(got) != 0 {
			t.Fatalf("the idle instance must show no connections on the share: %+v", got)
		}
		t.Logf("verbatim smbstatus baseline: %d enumerated row(s) on the idle instance", len(base.Sessions))
	}

	// 建立保活真会话:喂一条 "ls" 建树连接;建立证明 = 服务器日志的认证
	// 成功行(有界窗口;smbclient 对管道 stdout 全缓冲,输出不可当观察
	// 面)。认证成功后短静置一次,让同一条命令流上的树连接落定——这是
	// 排序,不是失败重试预算。
	held := startHeldSession(t, smbclient, v.confPath, v.spec.Port, drainShareName, authFile)
	defer held.stop(t)
	if !waitForLogLine(t, logPath,
		fmt.Sprintf("authentication for user [%s]", username), "succeeded", 20*time.Second) {
		t.Fatalf("the held session never established (no auth-success line in %s)", logPath)
	}
	time.Sleep(2 * time.Second)

	// root:已建立会话必须可枚举(写后必观察;逐字记录真实枚举行)。
	if root {
		before, berr := ctl.EnumerateSessions(ctx, v.spec)
		if berr != nil || !before.Known {
			t.Fatalf("post-establish enumeration: known=%v err=%v detail=%s", before.Known, berr, before.Detail)
		}
		rows := before.onShare(drainShareName)
		if len(rows) != 1 || rows[0].Username != username {
			t.Fatalf("the established session must appear in the enumeration: %+v (want one row for %s)", rows, username)
		}
		t.Logf("verbatim established-session row: session_id=%s share=%s pid=%s client=%s connected_at=%s",
			rows[0].SessionID, rows[0].Share, rows[0].PID, rows[0].Client, rows[0].ConnectedAt)
	}

	// DrainShare(交付 + 重观察裁决)。
	drain, err := ctl.DrainShare(ctx, v.spec, drainShareName)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	switch {
	case root:
		// 枚举级证明:已建立会话被终止(票面验收主腿)。
		if drain.State != DrainDrained || !drain.Known() || !drain.DeliveryKnown {
			t.Fatalf("drain receipt = %+v, want drained with delivery known", drain)
		}
		if got := drain.onShareAfter(drainShareName); len(got) != 0 {
			t.Fatalf("the drained share must carry zero enumerated connections: %+v", got)
		}
		if len(drain.onShareBefore(drainShareName)) == 0 {
			t.Fatalf("the before-table must ride the receipt as scope evidence: %+v", drain.Before)
		}
		if !strings.Contains(drain.Detail, "tree connections of the named share only") {
			t.Fatalf("the scope statement must be carried: %q", drain.Detail)
		}
	default:
		// 非 root:枚举腿 root-only → 如实 unknown(诚实降级钉死)。
		if drain.State != DrainUnknown || drain.Known() {
			t.Fatalf("drain receipt = %+v, want honest unknown on a non-root host (Samba 4.25 smbstatus is root-only)", drain)
		}
		if !drain.DeliveryKnown {
			t.Fatalf("the close-share delivery ACK must still be reported: %+v", drain)
		}
		if !strings.Contains(drain.Detail, statusRootRefusal) || !strings.Contains(drain.Detail, strconv.Quote(drainShareName)) {
			t.Fatalf("the unknown receipt must carry the cause AND the scope: %q", drain.Detail)
		}
		// 服务器侧观察:实例日志必须记录强断(有界窗口)。
		if !waitForLogLine(t, logPath,
			"conn_force_tdis", "Forcing close of share '"+drainShareName+"'", 15*time.Second) {
			t.Fatalf("the smbd log must record the forced disconnect of the established share connection: %s", logPath)
		}
		t.Logf("verbatim server-side close evidence: conn_force_tdis for %s observed in the instance log", drainShareName)
	}

	// wire 级收尾(两腿同):撤权规则(valid users 换成永不来连的他人)
	// → 真 reload → 重连被拒——被终止的连接不复活,重连按新规则求值。
	other := "naslo-absent"
	v.write(t, drainInput(drainShareName, shareDir, v.spec.Port, v.root, other))
	res, lerr := executil.Run(ctx, ClassReload, SmbcontrolReloadArgs(v.confPath), nil)
	if lerr != nil || res.ExitCode != 0 {
		t.Fatalf("reload: %v (%s)", lerr, res.Stderr)
	}
	out, cerr := runDrainSmbClient(ctx, smbclient, v.confPath, v.spec.Port, drainShareName, authFile, "ls")
	if cerr == nil {
		t.Fatalf("the revoked account must be refused after the rules change (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("revoked reconnect must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
	}
}

// drainInput 渲染单 share 输入:唯一授权行(或撤权后的"他人")。
// InstanceUID 是 lim.2 登记面铸造形状(pin-* 前缀 26 字符);竖切不经过
// 登记面,铸造一个同形的固定测试 UID。stateDir 是实例隔离块的状态根
// (naslo-lzw 起归管理切片渲染)。
func drainInput(shareName, sharePath string, port int, stateDir, username string) RenderInput {
	return RenderInput{
		// InstanceUID 是 lim.2 登记面铸造形状(pin- 前缀 26 字符);竖切
		// 不经过登记面,铸造一个同形的固定测试 UID。
		InstanceUID: "pin-drainverticaltest00000",
		Shares: []ShareSpec{{Name: shareName, Path: sharePath, Visible: true, ACLMode: ACLNative,
			Access: []PrincipalAccess{{Username: username, Access: rights.AccessReadWrite}}}},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: port}},
		RequireEncryption: true,
		StateDir:          stateDir,
	}
}

// heldSession 是一条保活的真 smbclient 会话(stdin 管道保持打开)。
type heldSession struct {
	cmd   *exec.Cmd
	stdin *os.File
	pipeR *os.File
}

// startHeldSession 启动 smbclient 并投递一条 "ls"(建树连接);建立的
// 证明由调用方以服务器日志的认证成功行裁决(本函数只负责投递)。
func startHeldSession(t *testing.T, smbclient, confPath string, port int, share, authFile string) *heldSession {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	h := &heldSession{stdin: pw, pipeR: pr}
	h.cmd = exec.Command(smbclient, "//127.0.0.1/"+share,
		"-p", strconv.Itoa(port),
		"-A", authFile,
		"-m", "SMB3",
		"--configfile="+confPath)
	h.cmd.Stdin = pr
	h.cmd.Stdout = nil
	h.cmd.Stderr = nil
	if err := h.cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pw.Close()
		_ = pr.Close()
		if h.cmd.Process != nil {
			_ = h.cmd.Process.Kill()
			_, _ = h.cmd.Process.Wait()
		}
	})
	// ls 在 smbclient 就绪后经管道送达(管道先缓冲),建立会话与树连接。
	if _, werr := pw.Write([]byte("ls\n")); werr != nil {
		_ = pr.Close()
		_ = pw.Close()
		t.Fatalf("the held smbclient died before establishing: %v", werr)
	}
	return h
}

func (h *heldSession) stop(t *testing.T) {
	t.Helper()
	_, _ = h.stdin.Write([]byte("quit\n"))
	time.Sleep(300 * time.Millisecond)
	_ = h.stdin.Close()
	_ = h.pipeR.Close()
	if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
	}
}

// runDrainSmbClient 是一次性真客户端(verticalperm_test.go 的 runSmbClient
// 同形独立副本:跨测试文件共享 helper 是并行编辑面,不共享)。
func runDrainSmbClient(ctx context.Context, bin, confPath string, port int, share, authFile, cmds string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin,
		"//127.0.0.1/"+share,
		"-p", strconv.Itoa(port),
		"-A", authFile,
		"-m", "SMB3",
		"--configfile="+confPath,
		"-c", cmds)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// waitForLogLine 有界轮询实例日志直到同时出现两个子串(写后必观察的
// 日志形态;超窗=false)。
func waitForLogLine(t *testing.T, path, contains1, contains2 string, window time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(window)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), contains1) && strings.Contains(string(raw), contains2) {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

// onShareBefore/onShareAfter 是回执范围面的小读取器(消费者同用)。
func (r DrainReceipt) onShareBefore(share string) []SessionRecord {
	return (SessionEnumeration{Sessions: r.Before}).onShare(share)
}

func (r DrainReceipt) onShareAfter(share string) []SessionRecord {
	return (SessionEnumeration{Sessions: r.After}).onShare(share)
}
