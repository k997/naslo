package smb

// 权限面真连竖切(naslo-f7k.4 验收:rw/ro/deny 三态在 smb 生效,smbclient
// 实读验证)。
//
// 形态:隔离临时 smbd(同 vertical_test.go 先例:自有目录树 + 高端口)+
// 平面文件 passdb(见 withPassdbFile:非 root 可行的最小认证 fixture)+
// 渲染器的四个权限面 share,真 smbclient 以本进程 OS 用户逐面实连:
//
//	perm-rw   valid users=<user>  write list=<user>   → ls 放行、put 放行、
//	                                                  文件真落盘(写后必观察)
//	perm-ro   valid users=<user>(无 write list)      → ls 放行、put
//	                                                  NT_STATUS_ACCESS_DENIED、
//	                                                  文件确实不存在
//	perm-deny invalid users=<user>(另有他人 valid)     → 树连接拒绝
//	perm-none valid users=<他人>(<user> 不在表内)      → 树连接拒绝(未授权)
//
// 诚实注记:deny 与 none 在协议线上同是树连接拒绝——SMB wire 无法区分
// "显式 deny"与"未授权";区分活在 smb.conf 源字节(invalid-users 行 vs
// valid-users 缺席)与产品层四态投影,分别由 smbperm_test 与
// rights.EvalDecision.Display 钉住。本竖切证明的是"两面在真实数据面都
// 真拒绝"(§5.2:Provider 必须在真实数据面落实共享边界、权限)。
//
// 证据链:渲染 → smbd 真启动(端口证明)→ 真 testparm 解析 → 管理切片
// 重发射 digest 全等(权限面参数过真解析不漂移)→ 逐面 smbclient 实连。
//
// 环境门(显式 skip,登记原因;不是假绿):
//   - smbd 缺席(requireClass 先例);
//   - smbclient 缺席;
//   - 本进程 uid < 1000(Samba min domain uid 拒绝低 uid 认证)。
// 非 root 可行性已在本机 Samba 4.25 实机钉死:平面 passdb + 本 uid setuid
// 自身成功,四态全按上述矩阵表现(探测记录见票面简报)。

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/md4"

	"naslo/internal/domain/identity/rights"
)

// TestVerticalPermissionFaceSmbclient 是 f7k.4 的验收竖切(文件头矩阵)。
func TestVerticalPermissionFaceSmbclient(t *testing.T) {
	requireClass(t, ClassDaemon)

	smbclient := lookSbin("smbclient")
	if smbclient == "" {
		t.Skip("smbclient absent on this host: the wire-level three-state proof needs a real client")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatalf("resolve current user: %v", err)
	}
	if uid, err := strconv.Atoi(me.Uid); err != nil || uid < 1000 {
		t.Skipf("current uid %s is below Samba's min domain uid (1000): the flat-passdb auth leg would fail for a non-account reason", me.Uid)
	}

	v := newIsolatedSmbd(t)
	passdbPath := filepath.Join(v.root, "smbpasswd")
	v.withPassdbFile(passdbPath)
	// 每面独立目录:四 share 指向同一目录会让 rw 腿的文件在 ro 面"已存在",
	// 稀释否定断言(ro 腿要证明的是"没写进来",不是"文件在不在")。
	dirs := make(map[string]string, 4)
	for _, name := range []string{"perm-rw", "perm-ro", "perm-deny", "perm-none"} {
		dir := filepath.Join(v.root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs[name] = dir
	}
	password := []byte("perm-面-竖切-密码-42!")
	if err := os.WriteFile(passdbPath, []byte(smbpasswdEntry(me.Username, me.Uid, password)), 0o600); err != nil {
		t.Fatal(err)
	}

	// 四个权限面(文件头矩阵);deny/none 面的"他人"是按名匹配的占位
	// 主体——它永不来连,作用是让面合法(每面至少一个 valid 主体)。
	const other = "naslo-absent"
	rwUser := PrincipalAccess{Username: me.Username, Access: rights.AccessReadWrite}
	roUser := PrincipalAccess{Username: me.Username, Access: rights.AccessReadOnly}
	denyUser := PrincipalAccess{Username: me.Username, Access: rights.AccessDeny}
	otherRO := PrincipalAccess{Username: other, Access: rights.AccessReadOnly}
	in := RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{
			{Name: "perm-rw", Path: dirs["perm-rw"], Visible: true, ACLMode: ACLNative, Access: []PrincipalAccess{rwUser}},
			{Name: "perm-ro", Path: dirs["perm-ro"], Visible: true, ACLMode: ACLNative, Access: []PrincipalAccess{roUser}},
			{Name: "perm-deny", Path: dirs["perm-deny"], Visible: true, ACLMode: ACLNative, Access: []PrincipalAccess{otherRO, denyUser}},
			{Name: "perm-none", Path: dirs["perm-none"], Visible: true, ACLMode: ACLNative, Access: []PrincipalAccess{otherRO}},
		},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: v.spec.Port}},
		RequireEncryption: true,
		StateDir:          v.root,
	}
	art := v.write(t, in)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing || start.Port.Outcome != PortServing {
		t.Fatalf("start receipt = %+v, want serving via port proof", start)
	}

	// 权限面参数过真 testparm 解析不漂移:L2 解析 → 管理切片重发射 →
	// digest 与渲染产物全等(空间连接的列表形状与 testparm 规范化一致)。
	if got := v.observeDigest(t); got != art.Digest {
		t.Fatalf("observed managed digest %s != rendered %s (the permission face did not survive the real parse)", got, art.Digest)
	}

	// 认证 fixture:smbclient -A authfile(密码不进 argv),0600。
	authFile := filepath.Join(v.root, "authfile")
	if err := os.WriteFile(authFile, []byte(fmt.Sprintf("username = %s\npassword = %s\n", me.Username, password)), 0o600); err != nil {
		t.Fatal(err)
	}

	connect := func(share string) (string, error) {
		return runSmbClient(ctx, t, smbclient, v.confPath, v.spec.Port, share, authFile, "ls")
	}

	// --- perm-rw:ls 放行;put 放行且文件真落盘 ---------------------------
	if out, err := connect("perm-rw"); err != nil {
		t.Fatalf("rw share ls refused: %v: %s", err, out)
	}
	local := filepath.Join(v.root, "probe-src")
	if err := os.WriteFile(local, []byte("perm-face-probe"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runSmbClient(ctx, t, smbclient, v.confPath, v.spec.Port, "perm-rw", authFile,
		fmt.Sprintf("put %s probe.txt", local))
	if err != nil {
		t.Fatalf("rw share put refused: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dirs["perm-rw"], "probe.txt")); err != nil {
		t.Fatalf("put ACKed but the file is not on the data plane (写后必观察): %v", err)
	}

	// --- perm-ro:ls 放行;put NT_STATUS_ACCESS_DENIED 且文件不存在 ------
	if out, err := connect("perm-ro"); err != nil {
		t.Fatalf("ro share ls refused: %v: %s", err, out)
	}
	out, err = runSmbClient(ctx, t, smbclient, v.confPath, v.spec.Port, "perm-ro", authFile,
		fmt.Sprintf("put %s probe.txt", local))
	if err == nil {
		t.Fatalf("ro share accepted a put (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("ro put must be refused with NT_STATUS_ACCESS_DENIED, got: %s", out)
	}
	if _, statErr := os.Stat(filepath.Join(dirs["perm-ro"], "probe.txt")); statErr == nil {
		t.Fatal("ro share wrote to the data plane despite the refusal")
	}

	// --- perm-deny:树连接拒绝(显式 deny 的 wire 事实) ------------------
	out, err = connect("perm-deny")
	if err == nil {
		t.Fatalf("deny share admitted the denied user (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("deny connect must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
	}

	// --- perm-none:树连接拒绝(未授权 = 不在 valid users) ---------------
	out, err = connect("perm-none")
	if err == nil {
		t.Fatalf("unlisted user admitted (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("unlisted connect must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
	}
}

// smbpasswdEntry 渲染平面 passdb 的单行条目(LM 位以 32 个 X 占位:SMB2/3
// NTLMv2 认证只用 NT hash;account flag U = 普通用户;LCT 占位)。格式由
// 本机 Samba 4.25 实机钉死(pdbedit -L 可枚举、smbclient 认证通过)。
func smbpasswdEntry(username, uid string, password []byte) string {
	buf := make([]byte, 0, len(password)*2)
	for _, r := range string(password) {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], uint16(r))
		buf = append(buf, b[:]...)
	}
	h := md4.New()
	h.Write(buf)
	nt := strings.ToUpper(hex.EncodeToString(h.Sum(nil)))
	lm := strings.Repeat("X", 32)
	return fmt.Sprintf("%s:%s:%s:%s:[U          ]:LCT-00000001:\n", username, uid, lm, nt)
}

// runSmbClient runs one real smbclient command batch against the isolated
// instance. Combined output is returned verbatim (it carries the
// NT_STATUS_* evidence the assertions read).
func runSmbClient(ctx context.Context, t *testing.T, bin, confPath string, port int, share, authFile, cmds string) (string, error) {
	t.Helper()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmdArgs := []string{
		"//127.0.0.1/" + share,
		"-p", fmt.Sprint(port),
		"-A", authFile,
		"-m", "SMB3",
		"--configfile=" + confPath,
		"-c", cmds,
	}
	cmd := exec.CommandContext(cctx, bin, cmdArgs...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
