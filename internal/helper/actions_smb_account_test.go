package helper

// SMB account 族钉测(naslo-sh7b):passdb 动作的 ConfigPath 内容不变量
// 门。smbpasswd/pdbedit 以 root 执行 -c/--configfile=,配置内容由 nasd
// 可写根落盘——passdb backend 带路径、私有/状态目录外指、include 等词
// 把 root 读写重定向出受控根;门逐参数钉死受控值,词表外 typed 拒绝。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// smbAccountTestRegistry 装好 SMB account 族与一个生产形状的配置文件。
// 返回注册表、受限配置根、配置文件路径。
func smbAccountTestRegistry(t *testing.T, configBody string) (*Registry, string, string) {
	return smbAccountTestRegistryWithTools(t, configBody, nil)
}

// pinFilesOnlyNSS 把 NSS 源探测钉到 files-only fixture:现有 SMB 账号
// 门测试钉的是名字/ID/组词形语义,不随宿主 nsswitch(常见发行版自带
// systemd/mymachines 源)漂移;beyond-files 拒绝腿有自己的专属测试。
func pinFilesOnlyNSS(t *testing.T) {
	t.Helper()
	restore := pinNSSFile(t, "passwd: files\ngroup: files\n")
	t.Cleanup(restore)
}

// pinNSSFile 把探测路径换到给定内容,返回恢复函数。
func pinNSSFile(t *testing.T, content string) func() {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nsswitch.conf")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write nsswitch fixture: %v", err)
	}
	orig := nsswitchConfPath
	nsswitchConfPath = path
	return func() { nsswitchConfPath = orig }
}

// smbAccountTestRegistryWithTools 允许按工具名覆盖假工具(如换成一个会被
// 真实执行、把消费到的配置字节复制出来的脚本);未覆盖的工具仍是
// #!/bin/sh exit 0 占位。
func smbAccountTestRegistryWithTools(t *testing.T, configBody string, override map[string]string) (*Registry, string, string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "smb")
	if err := os.MkdirAll(filepath.Join(root, "state"), 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}
	for _, sub := range []string{"lock", "state", "cache", "pid", "private", "ncalrpc"} {
		if err := os.MkdirAll(filepath.Join(root, "state", sub), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	mk := func(name string) string {
		if p, ok := override[name]; ok {
			return p
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
		return path
	}
	conf := filepath.Join(root, "smb.conf")
	if err := os.WriteFile(conf, []byte(strings.ReplaceAll(configBody, "ROOT", root)), 0o644); err != nil {
		t.Fatalf("write smb.conf: %v", err)
	}
	r := NewRegistry()
	if _, err := r.RegisterSMBAccountFamily(root, SMBAccountTools{
		GroupaddTool: mk("groupadd"), UseraddTool: mk("useradd"),
		SmbpasswdTool: mk("smbpasswd"), PdbeditTool: mk("pdbedit"),
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	return r, root, conf
}

// validSMBConfigBody 是 NAS 管理配置的生产形状样本(frozenGlobal 安全
// 基线 + StateDir 隔离钉 + share 段;passdb backend 不发射 = Samba 缺省
// tdbsam)。
const validSMBConfigBody = `# Managed by naslo (smb provider). Do not edit: NAS-owned fragment. instance pin-1234
[global]
  server min protocol = SMB2
  server max protocol = SMB3
  server role = standalone server
  lock directory = ROOT/state/lock
  state directory = ROOT/state/state
  cache directory = ROOT/state/cache
  pid directory = ROOT/state/pid
  private dir = ROOT/state/private
  ncalrpc dir = ROOT/state/ncalrpc
  map to guest = never
  guest ok = no
  null passwords = no
[data]
  path = /srv/data
  read only = no
  guest ok = no
  # ACL mode NATIVE: managed triple
  nt acl support = yes
`

// TestSMBPassdbRefusesForeignConfigContent:词表外 passdb backend 路径与
// 重定向参数必须 typed 拒绝(naslo-sh7b 验收;红测:当前只校验路径在根
// 内,内容零校验,prepare 照常通过)。
func TestSMBPassdbRefusesForeignConfigContent(t *testing.T) {
	const wantReason = "SMB_PASSDB_CONFIG_CONTENT_INVALID"

	cases := []struct {
		name string
		body string
	}{
		{"passdb backend with a foreign tdbsam path",
			"[global]\n  passdb backend = tdbsam:/etc/shadow\n"},
		{"passdb backend smbpasswd (flat file)",
			"[global]\n  passdb backend = smbpasswd\n"},
		{"passdb backend ldapsam",
			"[global]\n  passdb backend = ldapsam://ldap.evil.example\n"},
		{"private dir redirected outside the root",
			"[global]\n  private dir = /etc\n"},
		{"state directory redirected outside the root",
			"[global]\n  state directory = /var/lib/evil\n"},
		{"private dir with traversal spelling",
			"[global]\n  private dir = " + filepath.Join("..", "..", "etc") + "\n"},
		{"include pulls foreign config",
			"[global]\n  include = /etc/evil.conf\n"},
		{"panic action runs a root shell command on crash (naslo-lxy3e)",
			"[global]\n  panic action = /bin/sh -c 'touch /tmp/pwned'\n"},
		{"config file redirects the whole load",
			"[global]\n  config file = /etc/evil.conf\n"},
		{"smb passwd file redirects the flat backend write",
			"[global]\n  smb passwd file = /etc/cron.d/evil\n"},
		{"log file redirects root logging",
			"[global]\n  log file = /etc/cron.d/evil\n"},
		{"uppercase key spelling is still a redirection (samba keys are case-insensitive)",
			"[global]\n  Private Dir = /etc\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _, conf := smbAccountTestRegistry(t, c.body)
			entry, ok := r.lookup(ActionSMBPasswdList)
			if !ok {
				t.Fatal("smb.passwd.list not registered")
			}
			raw, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf})
			_, err := entry.prepare(raw)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != wantReason {
				t.Fatalf("err = %v, want gate refuse %s", err, wantReason)
			}
		})
	}
}

// TestSMBRefusalsAreGateDecisions(naslo-z9vm):SMB 族 Validate/Gate 的词形
// 与前置门拒绝必须是 GATE_REFUSED 决策(wire 码 HELPER_GATE_REFUSED +
// 封闭 reason token),不得以裸 error/域码折成 INTERNAL——策略拒绝记成
// 内部错误会让调用方与审计失去分支依据。红测:当前坏名字/坏组名返回
// decision=INTERNAL(裸 fmt.Errorf 与 errs.CodeVersionConflict 都不在
// decisionFor 的词表内)。
func TestSMBRefusalsAreGateDecisions(t *testing.T) {
	pinFilesOnlyNSS(t)
	r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)

	// smbPrepare 经 wire 同一渲染取拒绝决策:prepare 的错误先出、再由
	// refusalResponse 折成响应(decision 由 decisionFor 从 wire 码映射)
	// ——钉的是调用方实际看到的决策,不是内部错误类型。
	prepare := func(action string, payload any) Response {
		t.Helper()
		entry, ok := r.lookup(action)
		if !ok {
			t.Fatalf("%s not registered", action)
		}
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			t.Fatalf("marshal payload: %v", mErr)
		}
		_, pErr := entry.prepare(raw)
		if pErr == nil {
			t.Fatalf("%s prepared successfully, want a refusal", action)
		}
		return refusalResponse("z9vm", pErr)
	}

	const (
		wantName    = "SMB_ACCOUNT_NAME_INVALID"
		wantIDRange = "SMB_ACCOUNT_ID_RANGE"
		wantPresent = "SMB_UNIX_NAME_PRESENT"
		wantGroup   = "SMB_PRIMARY_GROUP_MISMATCH"
	)
	// 坏名字/坏组名/越界身份:词形门,词表外一律 typed 拒绝。
	cases := []struct {
		name    string
		action  string
		payload any
		reason  string
	}{
		{"bad unix group name", ActionSMBUnixGroupAdd, SMBUnixGroupPayload{Name: "bad group!", GID: 1000}, wantName},
		{"bad unix user name", ActionSMBUnixUserAdd, SMBUnixUserPayload{Name: "9lead", UID: 1000, GID: 1000}, wantName},
		{"bad passdb status name", ActionSMBPasswdStatus, SMBPasswdStatusPayload{ConfigPath: conf, Name: "bad name"}, wantName},
		{"bad passwd add name", ActionSMBPasswdAdd, SMBPasswdPayload{ConfigPath: conf, Name: "bad name", Password: []byte("x")}, wantName},
		{"zero GID", ActionSMBUnixGroupAdd, SMBUnixGroupPayload{Name: "proto_g", GID: 0}, wantIDRange},
		{"negative UID", ActionSMBUnixUserAdd, SMBUnixUserPayload{Name: "proto_u", UID: -1, GID: 1000}, wantIDRange},
		// 前置门:名字已在(主机 NSS 的 root 组恒在)与主组未观察
		// (2^31-1 不可能是已分配 gid)两条域码腿。
		{"unix group name already present", ActionSMBUnixGroupAdd, SMBUnixGroupPayload{Name: "root", GID: 1000}, wantPresent},
		{"primary group not observed", ActionSMBUnixUserAdd,
			SMBUnixUserPayload{Name: "proto_u", UID: 2147483647, GID: 2147483647}, wantGroup},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := prepare(tc.action, tc.payload)
			if resp.OK || resp.Error == nil {
				t.Fatalf("resp = %+v, want a refusal", resp)
			}
			if resp.Error.Decision != DecisionGateRefused {
				t.Fatalf("decision = %s, want %s (a policy refusal is not an internal error)", resp.Error.Decision, DecisionGateRefused)
			}
			if resp.Error.Code != CodeHelperGateRefused {
				t.Fatalf("code = %s, want %s", resp.Error.Code, CodeHelperGateRefused)
			}
			if got := resp.Error.Details["reason"]; got != tc.reason {
				t.Fatalf("reason = %q, want %q", got, tc.reason)
			}
		})
	}
}

// TestSMBPasswordAndConfigPathRefusalsAreGateDecisions(naslo-ymz1):密码
// 词形腿与配置路径腿同样是 Validate 词形门,拒绝必须落在 GATE_REFUSED 决策
// + 封闭 reason token 上,不得以裸 fmt.Errorf 折成 INTERNAL(z9vm 同形漂移
// 的残余:七条腿裸 error 在 wire 上是 decision=INTERNAL,策略拒绝被记成
// 内部错误)。红测形态与 TestSMBRefusalsAreGateDecisions 一致。
func TestSMBPasswordAndConfigPathRefusalsAreGateDecisions(t *testing.T) {
	r, root, conf := smbAccountTestRegistry(t, validSMBConfigBody)

	// smbPrepare 经 wire 同一渲染取拒绝决策:prepare 的错误先出、再由
	// refusalResponse 折成响应(decision 由 decisionFor 从 wire 码映射)
	// ——钉的是调用方实际看到的决策,不是内部错误类型。
	prepare := func(action string, payload any) Response {
		t.Helper()
		entry, ok := r.lookup(action)
		if !ok {
			t.Fatalf("%s not registered", action)
		}
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			t.Fatalf("marshal payload: %v", mErr)
		}
		_, pErr := entry.prepare(raw)
		if pErr == nil {
			t.Fatalf("%s prepared successfully, want a refusal", action)
		}
		return refusalResponse("ymz1", pErr)
	}

	// 根外的现存常规文件:必须先过「可观察」腿,才轮到受限根包含判定
	// ——钉的是 outside 腿本身,不是「文件不存在」的 observable 腿。
	outside := filepath.Join(t.TempDir(), "outside.conf")
	if err := os.WriteFile(outside, []byte("[global]\n"), 0o644); err != nil {
		t.Fatalf("write outside conf: %v", err)
	}
	// 绝对但不 clean 的手工拼写(Join 会 Clean,拼不出非 clean 词形)。
	unclean := filepath.Dir(conf) + string(filepath.Separator) + ".." +
		string(filepath.Separator) + filepath.Base(conf)

	const (
		wantPassword    = "SMB_PASSWORD_INVALID"
		wantPathShape   = "SMB_CONFIG_PATH_INVALID"
		wantPathGone    = "SMB_CONFIG_PATH_UNOBSERVABLE"
		wantPathOutside = "SMB_CONFIG_PATH_OUTSIDE_ROOT"
		wantPathNotReg  = "SMB_CONFIG_PATH_NOT_REGULAR"
	)
	cases := []struct {
		name    string
		action  string
		payload any
		reason  string
	}{
		// 密码词形腿:空/越限/行框字节(LF/CR/NUL),以及不吃密码的
		// 动作带了密码。
		{"add with empty password", ActionSMBPasswdAdd,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1"}, wantPassword},
		{"add with over-limit password", ActionSMBPasswdAdd,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1", Password: make([]byte, smbPasswordLimit+1)}, wantPassword},
		{"add with LF framing byte", ActionSMBPasswdAdd,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1", Password: []byte("a\nb")}, wantPassword},
		{"add with CR framing byte", ActionSMBPasswdAdd,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1", Password: []byte("a\rb")}, wantPassword},
		{"add with NUL framing byte", ActionSMBPasswdAdd,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1", Password: []byte("a\x00b")}, wantPassword},
		{"withdraw does not accept a password", ActionSMBPasswdWithdraw,
			SMBPasswdPayload{ConfigPath: conf, Name: "proto_1", Password: []byte("x")}, wantPassword},
		// 配置路径腿:词形(相对/绝对但不 clean)、可观察性、受限根
		// 包含、常规文件四形。
		{"relative config path", ActionSMBPasswdList,
			SMBPasswdListPayload{ConfigPath: "relative.conf"}, wantPathShape},
		{"unclean absolute config path", ActionSMBPasswdList,
			SMBPasswdListPayload{ConfigPath: unclean}, wantPathShape},
		{"missing config file", ActionSMBPasswdList,
			SMBPasswdListPayload{ConfigPath: filepath.Join(root, "missing.conf")}, wantPathGone},
		{"config file outside the restricted root", ActionSMBPasswdList,
			SMBPasswdListPayload{ConfigPath: outside}, wantPathOutside},
		{"directory instead of a config file", ActionSMBPasswdList,
			SMBPasswdListPayload{ConfigPath: filepath.Join(root, "state")}, wantPathNotReg},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := prepare(tc.action, tc.payload)
			if resp.OK || resp.Error == nil {
				t.Fatalf("resp = %+v, want a refusal", resp)
			}
			if resp.Error.Decision != DecisionGateRefused {
				t.Fatalf("decision = %s, want %s (a policy refusal is not an internal error)", resp.Error.Decision, DecisionGateRefused)
			}
			if resp.Error.Code != CodeHelperGateRefused {
				t.Fatalf("code = %s, want %s", resp.Error.Code, CodeHelperGateRefused)
			}
			if got := resp.Error.Details["reason"]; got != tc.reason {
				t.Fatalf("reason = %q, want %q", got, tc.reason)
			}
		})
	}
}

// TestSMBPassdbRefusesReservedSystemAccounts(naslo-u9m6c 纵深腿钉测):
// passdb 动作对保留宿主系统账户名(root/nobody/mail/sshd 等)typed
// GATE_REFUSED,reason = SMB_ACCOUNT_NAME_RESERVED——主防线是 Manager 出
// 射面的台账核验,Helper 侧按同一词表独立拒绝(任何一层被绕过,下一层
// 仍拒)。大小写不敏感(形同即拒,Samba 侧存在大小写不敏感匹配路径的工
// 程判断);正常协议账号名不受影响(正例照常 prepare)。uid 0 的数字腿
// 由既有正 32 位区间门拒绝(smb.unix.user.add 的 UID=0 落
// SMB_ACCOUNT_ID_RANGE,保留不动);passdb 动作只按名字寻址,本名集门是
// 这一侧的纵深。
func TestSMBPassdbRefusesReservedSystemAccounts(t *testing.T) {
	pinFilesOnlyNSS(t)
	r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)

	prepare := func(action string, payload any) (Response, error) {
		t.Helper()
		entry, ok := r.lookup(action)
		if !ok {
			t.Fatalf("%s not registered", action)
		}
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			t.Fatalf("marshal payload: %v", mErr)
		}
		_, pErr := entry.prepare(raw)
		return refusalResponse("u9m6c", pErr), pErr
	}

	const wantReserved = "SMB_ACCOUNT_NAME_RESERVED"
	cases := []struct {
		name    string
		action  string
		payload SMBPasswdPayload
	}{
		{"passwd add root", ActionSMBPasswdAdd, SMBPasswdPayload{ConfigPath: conf, Name: "root", Password: []byte("x")}},
		{"passwd reset NOBODY case-insensitively", ActionSMBPasswdReset, SMBPasswdPayload{ConfigPath: conf, Name: "NOBODY", Password: []byte("x")}},
		{"passwd disable mail", ActionSMBPasswdDisable, SMBPasswdPayload{ConfigPath: conf, Name: "mail"}},
		{"passwd enable sshd", ActionSMBPasswdEnable, SMBPasswdPayload{ConfigPath: conf, Name: "sshd"}},
		{"passwd withdraw daemon", ActionSMBPasswdWithdraw, SMBPasswdPayload{ConfigPath: conf, Name: "daemon"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, pErr := prepare(tc.action, tc.payload)
			if pErr == nil || resp.OK || resp.Error == nil {
				t.Fatalf("resp = %+v (err %v), want a refusal", resp, pErr)
			}
			if resp.Error.Decision != DecisionGateRefused {
				t.Fatalf("decision = %s, want %s (a policy refusal is not an internal error)", resp.Error.Decision, DecisionGateRefused)
			}
			if resp.Error.Code != CodeHelperGateRefused {
				t.Fatalf("code = %s, want %s", resp.Error.Code, CodeHelperGateRefused)
			}
			if got := resp.Error.Details["reason"]; got != wantReserved {
				t.Fatalf("reason = %q, want %q", got, wantReserved)
			}
			if strings.Contains(resp.Error.Message, tc.payload.Name) {
				t.Fatalf("refusal message %q echoes the account name; the depth refusal must not carry payload fields", resp.Error.Message)
			}
		})
	}

	// 正例:正常协议账号名照常通过 Validate(add/reset 不设前置门,合法
	// 词形直接 prepare 成功——保留名门只在拒绝侧加窄)。
	entry, ok := r.lookup(ActionSMBPasswdAdd)
	if !ok {
		t.Fatalf("%s not registered", ActionSMBPasswdAdd)
	}
	raw, mErr := json.Marshal(SMBPasswdPayload{ConfigPath: conf, Name: "media-bot", Password: []byte("x")})
	if mErr != nil {
		t.Fatalf("marshal payload: %v", mErr)
	}
	if _, pErr := entry.prepare(raw); pErr != nil {
		t.Fatalf("normal protocol account name must pass the reserved-name gate, got %v", pErr)
	}

	// uid 0 的数字腿:既有正 32 位区间门拒绝(SMB_ACCOUNT_ID_RANGE),本
	// 票保留不动——钉它的存在,防止未来把 0 当合法形状放行。
	userEntry, ok := r.lookup(ActionSMBUnixUserAdd)
	if !ok {
		t.Fatalf("%s not registered", ActionSMBUnixUserAdd)
	}
	raw, mErr = json.Marshal(SMBUnixUserPayload{Name: "proto_u", UID: 0, GID: 4101})
	if mErr != nil {
		t.Fatalf("marshal payload: %v", mErr)
	}
	if _, pErr := userEntry.prepare(raw); pErr == nil || !strings.Contains(pErr.Error(), "positive 32-bit") {
		t.Fatalf("uid 0 refusal = %v, want the pinned positive-range wording", pErr)
	}
}

// pinSMBSnapshotLanding(naslo-kn8a):把快照 seam 换成「目录实参钉死
// 断言 + 落点重定向」的包装——生产落点已钉死 smbSnapshotDir("/tmp",
// 不读 TMPDIR),测试断言 seam 收到的目录实参恰为该钉死值(非空、不随
// 环境漂移);真实建文件重定向进测试可控目录,「快照零残留」断言保持
// 可观察,也不在共享 /tmp 留测试痕迹。
func pinSMBSnapshotLanding(t *testing.T, landing string) {
	t.Helper()
	orig := smbSnapshotCreateTemp
	smbSnapshotCreateTemp = func(dir, pattern string) (*os.File, error) {
		if dir != smbSnapshotDir {
			t.Errorf("smbSnapshotCreateTemp dir = %q, want the pinned %q (naslo-kn8a: the snapshot landing must not drift with TMPDIR)", dir, smbSnapshotDir)
		}
		return os.CreateTemp(landing, pattern)
	}
	t.Cleanup(func() { smbSnapshotCreateTemp = orig })
}

// TestSMBSnapshotLandingIsPinnedNotTMPDIRDrifted(naslo-kn8a 验收钉测):
// 快照落点目录实参必须钉死 smbSnapshotDir("/tmp"),与 TMPDIR 环境完全
// 无关。红测(修前):生产调用传空目录实参,smbSnapshotCreateTemp("",
// …) → os.CreateTemp → os.TempDir() 读 TMPDIR,快照落进环境指定的任意
// 目录——runit(chpst 不清环境)/OpenRC 部署 TMPDIR 指向 naslo 属主
// 可写目录时,O_EXCL 不防创建后 unlink+同名重建,「校验字节=消费字节」
// 闭包(naslo-4yt0)被重开。
func TestSMBSnapshotLandingIsPinnedNotTMPDIRDrifted(t *testing.T) {
	// TMPDIR 指向金丝雀:钉死后 seam 收到的目录实参必须仍是钉死值,
	// 不吃环境。
	t.Setenv("TMPDIR", t.TempDir())
	landing := t.TempDir()
	var gotDir string
	orig := smbSnapshotCreateTemp
	smbSnapshotCreateTemp = func(dir, pattern string) (*os.File, error) {
		gotDir = dir
		return os.CreateTemp(landing, pattern)
	}
	t.Cleanup(func() { smbSnapshotCreateTemp = orig })

	r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)
	entry, ok := r.lookup(ActionSMBPasswdList)
	if !ok {
		t.Fatal("smb.passwd.list not registered")
	}
	raw, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf})
	eff, err := entry.prepare(raw)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if gotDir == "" {
		t.Fatal("smbSnapshotCreateTemp dir = \"\": the snapshot landing drifts with TMPDIR via os.TempDir() (naslo-kn8a)")
	}
	if gotDir != smbSnapshotDir {
		t.Fatalf("smbSnapshotCreateTemp dir = %q, want the pinned %q (naslo-kn8a: never TMPDIR-drifted)", gotDir, smbSnapshotDir)
	}
	eff.spawn.Cleanup() // 快照用后清理,不留残渣
}

// TestSMBPassdbAcceptsRendererShapedConfig:生产形状(渲染器 managed 片段
// + StateDir 隔离钉在受限根内)过门——门收窄的是重定向词,不是整份配置。
// 竖切的 passdb 动作(list/withdraw)各证一条:prepare 产出 spawn 计划。
// naslo-4yt0 起计划改为消费 helper 私有快照:argv 词形(-c/--configfile)
// 不变、只是 path 值换,prepare 建快照、execute 用后清走由本测试一并钉住。
func TestSMBPassdbAcceptsRendererShapedConfig(t *testing.T) {
	snapDir := t.TempDir()
	pinSMBSnapshotLanding(t, snapDir) // 快照落进测试可控目录:可断零残留(naslo-kn8a:落点钉死断言同缝)
	srv := &Server{cfg: ServerConfig{Runner: &fakeRunner{}}}

	r, root, conf := smbAccountTestRegistry(t, validSMBConfigBody)

	list, ok := r.lookup(ActionSMBPasswdList)
	if !ok {
		t.Fatal("smb.passwd.list not registered")
	}
	raw, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf})
	eff, err := list.prepare(raw)
	if err != nil {
		t.Fatalf("renderer-shaped config must pass the content gate: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Read == nil {
		t.Fatal("list must keep its read-parse leg")
	}
	if eff.spawn.Cleanup == nil {
		t.Fatal("list must carry the snapshot cleanup leg")
	}
	snapList := smbSpawnConfigArg(eff.spawn.Args)
	if snapList == "" || !strings.HasPrefix(eff.spawn.Args[1], "--configfile=") {
		t.Fatalf("list argv config slot drifted: %v", eff.spawn.Args)
	}
	if snapList == conf || strings.HasPrefix(snapList, root+string(filepath.Separator)) {
		t.Fatalf("list must consume a snapshot outside the nasd-owned root: %q", snapList)
	}
	if _, err := srv.execute(eff); err != nil {
		t.Fatalf("execute list: %v", err)
	}
	if _, err := os.Stat(snapList); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("list snapshot must be removed after the spawn: %v", err)
	}

	withdraw, ok := r.lookup(ActionSMBPasswdWithdraw)
	if !ok {
		t.Fatal("smb.passwd.withdraw not registered")
	}
	rawW, _ := json.Marshal(SMBPasswdPayload{ConfigPath: conf, Name: "proto_1"})
	effW, err := withdraw.prepare(rawW)
	if err != nil {
		t.Fatalf("withdraw with renderer-shaped config: %v", err)
	}
	if effW.spawn == nil {
		t.Fatal("withdraw must render a spawn plan")
	}
	if effW.spawn.Args[0] != "-c" {
		t.Fatalf("withdraw argv config slot drifted: %v", effW.spawn.Args)
	}
	snapW := effW.spawn.Args[1]
	if snapW == conf || strings.HasPrefix(snapW, root+string(filepath.Separator)) {
		t.Fatalf("withdraw must consume a snapshot outside the nasd-owned root: %q", snapW)
	}
	if _, err := srv.execute(effW); err != nil {
		t.Fatalf("execute withdraw: %v", err)
	}
	if _, err := os.Stat(snapW); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("withdraw snapshot must be removed after the spawn: %v", err)
	}

	// 显式 passdb backend = tdbsam(竖切 fixture 的合法形状)同样过门:
	// 钉的是「裸 tdbsam」,不是参数缺席。
	r2, _, conf2 := smbAccountTestRegistry(t,
		"[global]\n  passdb backend = tdbsam\n")
	entry2, _ := r2.lookup(ActionSMBPasswdList)
	raw2, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf2})
	eff2, err := entry2.prepare(raw2)
	if err != nil {
		t.Fatalf("explicit bare tdbsam must pass: %v", err)
	}
	if _, err := srv.execute(eff2); err != nil {
		t.Fatalf("execute bare tdbsam list: %v", err)
	}

	// 快照生命周期收尾:三条竖切腿跑完,临时目录零残留。
	entries, err := os.ReadDir(snapDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("snapshot dir must be empty after the executed legs: %v (%v)", entries, err)
	}
}

// smbSpawnConfigArg 从 spawn argv 里取配置路径词形(--configfile=PATH 或
// -c PATH)。两词形是既有生产 argv(naslo-4yt0 只换 path 值,不换词形)。
func smbSpawnConfigArg(args []string) string {
	for i, a := range args {
		if p, ok := strings.CutPrefix(a, "--configfile="); ok {
			return p
		}
		if a == "-c" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// smbRealExecRunner 是测试专用的真实 spawn Runner:os/exec 按 plan 直跑
// (argv/env 原样,退出码如实上报)。生产代码不得在 internal/helper
// import os/exec(archtest 规则 f);测试文件在规则范围外(archtest 自身
// 钉了 test 文件出局),用它钉「真子进程 open 快照」的最后一环。
var smbRealExecRunner = RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
	cmd := exec.Command(plan.Tool, plan.Args...)
	cmd.Env = plan.Env
	if len(plan.Stdin) != 0 {
		cmd.Stdin = strings.NewReader(string(plan.Stdin))
	}
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return Invocation{ExitCode: exitErr.ExitCode()}, nil
		}
		return Invocation{}, err
	}
	return Invocation{}, nil
})

// TestSMBPassdbSpawnConsumesPinnedSnapshotNotSwappedBytes(naslo-4yt0 验收
// 钉测,naslo-sh7b 残差收口):pre-spawn 内容校验之后、子进程 open 之前,
// nasd(配置根属主)把 smb.conf 换成带重定向参数的字节——子进程消费的
// 必须仍是校验时钉进 helper 私有快照的字节,被换的字节不可达子进程。
// 时序由测试装置逐点控制:prepare(单读校验+建快照) → 换字节 →
// execute(子进程 open argv 指名的配置)。四条腿:
//  1. 假 runner 扮演「子进程 open」:argv 指名路径上的字节仍是校验字节;
//  2. 真子进程(/bin/sh 脚本被 os/exec 真跑)open -c 指名的配置并复制出来;
//  3. spawn 启动失败同样清走快照(失败路径清理);
//  4. 快照建立失败 = typed 门拒绝,零残留(能力不完整就拒绝)。
func TestSMBPassdbSpawnConsumesPinnedSnapshotNotSwappedBytes(t *testing.T) {
	const evilBody = "[global]\n  passdb backend = tdbsam:/etc/shadow\n"

	t.Run("argv-named config still carries the validated bytes after the swap", func(t *testing.T) {
		snapDir := t.TempDir()
		pinSMBSnapshotLanding(t, snapDir)
		r, root, conf := smbAccountTestRegistry(t, validSMBConfigBody)
		want := strings.ReplaceAll(validSMBConfigBody, "ROOT", root)
		entry, ok := r.lookup(ActionSMBPasswdList)
		if !ok {
			t.Fatal("smb.passwd.list not registered")
		}
		raw, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		snap := smbSpawnConfigArg(eff.spawn.Args)
		if snap == "" || snap == conf || strings.HasPrefix(snap, root+string(filepath.Separator)) {
			t.Fatalf("argv config = %q, want a snapshot outside the nasd-owned root", snap)
		}
		fi, statErr := os.Stat(snap)
		if statErr != nil || !fi.Mode().IsRegular() {
			t.Fatalf("snapshot is not a regular file: %v", statErr)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("snapshot mode = %o, want 0600 (helper-private)", fi.Mode().Perm())
		}
		got, readErr := os.ReadFile(snap)
		if readErr != nil || string(got) != want {
			t.Fatalf("snapshot bytes diverge from the validated bytes: %v", readErr)
		}

		// 换字节:pre-spawn 校验已过,nasd 换入带重定向参数的字节。
		if err := os.WriteFile(conf, []byte(evilBody), 0o644); err != nil {
			t.Fatalf("swap in evil bytes: %v", err)
		}

		// execute:runner 扮演「子进程 open argv 指名的配置」的事实。
		var consumed string
		srv := &Server{cfg: ServerConfig{Runner: RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
			b, rErr := os.ReadFile(smbSpawnConfigArg(plan.Args))
			if rErr != nil {
				t.Errorf("child-side open of the argv-named config: %v", rErr)
			}
			consumed = string(b)
			return Invocation{}, nil
		})}}
		if _, err := srv.execute(eff); err != nil {
			t.Fatalf("execute: %v", err)
		}
		if consumed != want {
			t.Fatalf("child consumed bytes after the swap:\n got %q\nwant %q", consumed, want)
		}
		if cur, _ := os.ReadFile(conf); string(cur) != evilBody {
			t.Fatal("the swapped bytes must still be on disk (the swap really happened)")
		}
		if _, err := os.Stat(snap); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("snapshot must be removed after the spawn: %v", err)
		}
		entries, err := os.ReadDir(snapDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("snapshot dir must be empty after cleanup: %v (%v)", entries, err)
		}
	})

	t.Run("a real child process opens the snapshot, not the swapped bytes", func(t *testing.T) {
		snapDir := t.TempDir()
		t.Setenv("TMPDIR", snapDir)
		out := filepath.Join(t.TempDir(), "consumed-by-child.conf")
		// 假 smbpasswd 被真实执行:解析 -c/--configfile 词形,把 open 到的
		// 配置字节原样复制出来——子进程消费面的直接证据。
		tool := filepath.Join(t.TempDir(), "smbpasswd-copyout")
		script := "#!/bin/sh\nset -eu\nconf=\nprev=\nfor a in \"$@\"; do\n  case \"$a\" in\n" +
			"    --configfile=*) conf=${a#--configfile=} ;;\n    -c) prev=c ;;\n" +
			"    *) if [ \"$prev\" = c ]; then conf=$a; fi; prev= ;;\n  esac\ndone\n" +
			"cp \"$conf\" '" + out + "'\n"
		if err := os.WriteFile(tool, []byte(script), 0o755); err != nil {
			t.Fatalf("write copy-out tool: %v", err)
		}
		r, root, conf := smbAccountTestRegistryWithTools(t, validSMBConfigBody,
			map[string]string{"smbpasswd": tool})
		want := strings.ReplaceAll(validSMBConfigBody, "ROOT", root)
		entry, ok := r.lookup(ActionSMBPasswdWithdraw)
		if !ok {
			t.Fatal("smb.passwd.withdraw not registered")
		}
		raw, _ := json.Marshal(SMBPasswdPayload{ConfigPath: conf, Name: "proto_1"})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		snap := smbSpawnConfigArg(eff.spawn.Args)

		if err := os.WriteFile(conf, []byte(evilBody), 0o644); err != nil {
			t.Fatalf("swap in evil bytes: %v", err)
		}

		srv := &Server{cfg: ServerConfig{Runner: smbRealExecRunner}}
		if _, err := srv.execute(eff); err != nil {
			t.Fatalf("execute real child: %v", err)
		}
		consumed, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("the real child left no consumption evidence: %v", err)
		}
		if string(consumed) != want {
			t.Fatalf("the real child consumed the swapped bytes:\n got %q\nwant %q", consumed, want)
		}
		if _, err := os.Stat(snap); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("snapshot must be removed after the real child: %v", err)
		}
		entries, err := os.ReadDir(snapDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("snapshot dir must be empty after the real child: %v (%v)", entries, err)
		}
	})

	t.Run("spawn start failure still cleans the snapshot", func(t *testing.T) {
		snapDir := t.TempDir()
		pinSMBSnapshotLanding(t, snapDir)
		r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)
		entry, ok := r.lookup(ActionSMBPasswdWithdraw)
		if !ok {
			t.Fatal("smb.passwd.withdraw not registered")
		}
		raw, _ := json.Marshal(SMBPasswdPayload{ConfigPath: conf, Name: "proto_1"})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		snap := smbSpawnConfigArg(eff.spawn.Args)
		srv := &Server{cfg: ServerConfig{Runner: RunnerFunc(func(_ context.Context, _ SpawnPlan) (Invocation, error) {
			return Invocation{}, errors.New("injected start failure")
		})}}
		if _, err := srv.execute(eff); err == nil {
			t.Fatal("execute must fail when the spawn cannot start")
		}
		if _, err := os.Stat(snap); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("snapshot must be removed even when the spawn never started: %v", err)
		}
		entries, err := os.ReadDir(snapDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("snapshot dir must be empty after the failed spawn: %v (%v)", entries, err)
		}
	})

	t.Run("snapshot establishment failure is a typed refusal with no residue", func(t *testing.T) {
		snapDir := t.TempDir()
		orig := smbSnapshotCreateTemp
		smbSnapshotCreateTemp = func(dir, _ string) (*os.File, error) {
			if dir != smbSnapshotDir {
				t.Errorf("smbSnapshotCreateTemp dir = %q, want the pinned %q (naslo-kn8a)", dir, smbSnapshotDir)
			}
			return nil, errors.New("injected establishment failure")
		}
		t.Cleanup(func() { smbSnapshotCreateTemp = orig })
		r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)
		entry, ok := r.lookup(ActionSMBPasswdList)
		if !ok {
			t.Fatal("smb.passwd.list not registered")
		}
		raw, _ := json.Marshal(SMBPasswdListPayload{ConfigPath: conf})
		_, err := entry.prepare(raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonSMBPassdbConfigSnapshotFailed {
			t.Fatalf("err = %v, want gate refuse %s (no snapshot, no spawn)", err, ReasonSMBPassdbConfigSnapshotFailed)
		}
		entries, rErr := os.ReadDir(snapDir)
		if rErr != nil || len(entries) != 0 {
			t.Fatalf("a refused establishment must leave no snapshot residue: %v (%v)", entries, rErr)
		}
	})
}

// TestSMBAccountAuditSubjectNamesTheAccount 钉住 SMB 动作族审计行的
// subject 尾段(naslo-76yj):控制库损毁后仅剩 journald 的取证面必须能
// 回答『哪个 SMB 账户被设了密码/被撤回』——与破坏性族(wipe/format/
// file.write)同款主体纪律(naslo-33pu)。红测(修前):行内无 subject。
func TestSMBAccountAuditSubjectNamesTheAccount(t *testing.T) {
	r, root, conf := smbAccountTestRegistryWithTools(t, validSMBConfigBody, nil)
	env := newTestEnv(t)
	// smb.passwd.add spawn 一条 smbpasswd(快照配置);exit 0 认账。
	runner := &scriptedRunner{steps: []scriptedStep{{inv: Invocation{ExitCode: 0}}}}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(env.Dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     runner,
		Audit:      env.audit,
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	_ = root
	client := NewClient(srv.SocketPath())
	if _, err := client.Call(context.Background(), ActionSMBPasswdAdd, SMBPasswdPayload{
		ConfigPath: conf, Name: "naslo-proto-1", Password: []byte("one-time-secret"),
	}); err != nil {
		t.Fatalf("smb.passwd.add: %v", err)
	}
	lines := env.auditLog()
	if len(lines) == 0 {
		t.Fatal("no audit line recorded for smb.passwd.add")
	}
	if !strings.Contains(lines[0], `subject="naslo-proto-1"`) {
		t.Fatalf("audit line must name the supplied account as its subject: %q", lines[0])
	}
	if strings.Contains(lines[0], "one-time-secret") {
		t.Fatalf("audit line leaked password material: %q", lines[0])
	}
}

// TestReadNSSScopeParsesPasswdGroupServices(naslo-ecg1):探测解析的
// 确定性钉测——files-only、SSSD/LDAP/mymachines 等混合源、动作词段
// ([SUCCESS=merge] 不是源)、注释/大小写、行缺席(glibc 默认 files)、
// 文件缺席(默认 files 且零错误,不是降级)。
func TestReadNSSScopeParsesPasswdGroupServices(t *testing.T) {
	t.Run("files only", func(t *testing.T) {
		scope, err := ReadNSSScope(writeNSSFile(t, "passwd: files\ngroup: files\n"))
		if err != nil {
			t.Fatalf("ReadNSSScope: %v", err)
		}
		if !scope.FilesOnly() || len(scope.BeyondFilesServices()) != 0 {
			t.Fatalf("files-only scope must be FilesOnly, got %+v", scope)
		}
	})
	t.Run("sss and ldap beyond files", func(t *testing.T) {
		scope, err := ReadNSSScope(writeNSSFile(t, "# comment\npasswd: files sss\ngroup: files ldap\n"))
		if err != nil {
			t.Fatalf("ReadNSSScope: %v", err)
		}
		if scope.FilesOnly() {
			t.Fatalf("sss/ldap scope must not be FilesOnly")
		}
		if got := scope.BeyondFilesServices(); len(got) != 2 || got[0] != "sss" || got[1] != "ldap" {
			t.Fatalf("beyond-files services = %v, want [sss ldap]", got)
		}
	})
	t.Run("action tokens are not services", func(t *testing.T) {
		scope, err := ReadNSSScope(writeNSSFile(t, "passwd: files\ngroup: files [SUCCESS=merge] systemd\n"))
		if err != nil {
			t.Fatalf("ReadNSSScope: %v", err)
		}
		// [SUCCESS=merge] 是动作词不是源;其后的 systemd 仍是源——
		// files-only 不成立。
		if scope.FilesOnly() {
			t.Fatalf("systemd after an action token is still a source")
		}
	})
	t.Run("mixed case database names", func(t *testing.T) {
		scope, err := ReadNSSScope(writeNSSFile(t, "PASSWD: files\nGroup: FILES\n"))
		if err != nil {
			t.Fatalf("ReadNSSScope: %v", err)
		}
		if !scope.FilesOnly() {
			t.Fatalf("case differences in database and service words are not sources")
		}
	})
	t.Run("missing lines default to files", func(t *testing.T) {
		scope, err := ReadNSSScope(writeNSSFile(t, "hosts: files dns\n"))
		if err != nil {
			t.Fatalf("ReadNSSScope: %v", err)
		}
		if !scope.FilesOnly() {
			t.Fatalf("absent passwd/group lines are the glibc files default")
		}
	})
	t.Run("missing file is the files default", func(t *testing.T) {
		scope, err := ReadNSSScope(filepath.Join(t.TempDir(), "absent.conf"))
		if err != nil {
			t.Fatalf("missing nsswitch.conf must report the files default without error: %v", err)
		}
		if !scope.FilesOnly() {
			t.Fatalf("missing nsswitch.conf must report the files default")
		}
	})
	t.Run("unreadable path is an evidence failure", func(t *testing.T) {
		if _, err := ReadNSSScope(t.TempDir()); err == nil {
			t.Fatalf("reading a directory must be an error, not a files-only observation")
		}
	})
}

func writeNSSFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nsswitch.conf")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write nsswitch fixture: %v", err)
	}
	return path
}

// TestSMBUnixCreationGatesRefuseBeyondFilesNSS(naslo-ecg1):宿主
// passwd/group 源超出 files 时,组/用户创建前置门 typed 拒绝在
// NSS_BEYOND_FILES 上,先于任何名字/ID 观察;探测读不到则拒绝在
// STATE_UNREADABLE 上。两腿都是 GATE_REFUSED 决策(reason token 钉死)。
func TestSMBUnixCreationGatesRefuseBeyondFilesNSS(t *testing.T) {
	pin := func(content string) { t.Helper(); t.Cleanup(pinNSSFile(t, content)) }

	t.Run("beyond files refuses before any lookup", func(t *testing.T) {
		pin("passwd: files systemd\ngroup: files mymachines\n")
		if err := gateSMBGroupAbsent(&SMBUnixGroupPayload{Name: "fresh_g", GID: 60000}); err == nil {
			t.Fatalf("group gate must refuse beyond-files NSS")
		} else {
			assertGateReason(t, err, ReasonNSSBeyondFiles)
		}
		if err := gateSMBUserAbsent(&SMBUnixUserPayload{Name: "fresh_u", UID: 60001, GID: 60000}); err == nil {
			t.Fatalf("user gate must refuse beyond-files NSS")
		} else {
			assertGateReason(t, err, ReasonNSSBeyondFiles)
		}
	})
	t.Run("unreadable scope refuses as state unreadable", func(t *testing.T) {
		orig := nsswitchConfPath
		nsswitchConfPath = t.TempDir() // 目录:读必失败
		t.Cleanup(func() { nsswitchConfPath = orig })
		if err := gateSMBGroupAbsent(&SMBUnixGroupPayload{Name: "fresh_g", GID: 60000}); err == nil {
			t.Fatalf("group gate must refuse when the scope cannot be observed")
		} else {
			assertGateReason(t, err, ReasonStateUnreadable)
		}
	})
	t.Run("files only passes the NSS leg", func(t *testing.T) {
		pinFilesOnlyNSS(t)
		// 名字 root 恒在:钉过 NSS 腿后,后续观察照常给出名字冲突词
		// (探测腿不吞既有门语义)。
		if err := gateSMBGroupAbsent(&SMBUnixGroupPayload{Name: "root", GID: 1000}); err == nil {
			t.Fatalf("existing group name must still refuse")
		} else {
			assertGateReason(t, err, ReasonSMBUnixNamePresent)
		}
	})
}

// assertGateReason 钉拒绝落在 HELPER_GATE_REFUSED 决策 + 给定 reason
// token 上(词形门纪律:策略拒绝不是内部错误)。
func assertGateReason(t *testing.T, err error, reason string) {
	t.Helper()
	if !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("gate refusal must stay a typed gate refusal, got %v", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("gate refusal is not a typed errs.Error: %v", err)
	}
	if got := e.Details["reason"]; got != reason {
		t.Fatalf("reason = %q, want %q", got, reason)
	}
}
