package helper

// actions_smb_instance_test.go — SMB 实例面受控动作族的钉测(naslo-b26o/
// x3ko 部署拓扑裁决):树建/观察、配置写/备份的内容门与落盘、消息总线
// argv 词形、share 名词形门。spawn 效果(真实 smbcontrol/smbstatus)的执
// 行腿归 VM 竖切,这里只钉 prepare 产出的 effect 词形与 direct 腿的文件
// 事实;他人属主树的拒绝腿同样归 VM(测试侧无特权铸不出异属主目录)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// smbInstanceTestTree 建一棵与部署同词形的临时实例树(子目录 0700,属主
// = 测试身份;root 自身按 0750 词形建——组可达通道的形状)。
func smbInstanceTestTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "smb")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	for _, sub := range smbInstanceSubdirs {
		if err := os.MkdirAll(filepath.Join(root, smbStateSubdirName, sub), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, smbLogSubdirName), 0o700); err != nil {
		t.Fatalf("mkdir log: %v", err)
	}
	return root
}

// smbInstanceTestRegistry 注册实例面动作族(假工具:reload/close-share/
// status 的 argv 词形在 prepare 层钉,不进执行层)。naslo-hdexl 起写动作
// 过签名路径授权围栏:夹具带真实签发器(真 ed25519 + 钉定公钥;share 段
// path 的绿腿由 sharingauth_test.go 的夹具为真实目录铸 token——既有用例
// 的 [global]-only/拒绝腿零 share 路径,不受覆盖判定影响)。
func smbInstanceTestRegistry(t *testing.T, root string) *Registry {
	t.Helper()
	dir := t.TempDir()
	fake := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
		return p
	}
	fixture := newAuthorityFixture(t)
	r := NewRegistry()
	if _, err := r.RegisterSMBInstanceFamily(root, SMBInstanceTools{
		SmbcontrolTool: fake("smbcontrol"),
		SmbstatusTool:  fake("smbstatus"),
		Authority:      fixture.authority(),
	}); err != nil {
		t.Fatalf("register instance family: %v", err)
	}
	return r
}

// smbInstancePrepare 经 prepare 取 effect(词形钉的读取点)。
func smbInstancePrepare(t *testing.T, r *Registry, action string, payload string) effect {
	t.Helper()
	entry, ok := r.lookup(action)
	if !ok {
		t.Fatalf("action %q not registered", action)
	}
	eff, err := entry.prepare([]byte(payload))
	if err != nil {
		t.Fatalf("prepare %s: %v", action, err)
	}
	return eff
}

// TestSMBInstanceFamilyRegisters:六动作在工具在场时全部注册;工具全缺席
// 时 direct 两动作(config 写/备份)仍注册(spawn 类诚实缺席);root 缺席
// = 整族不注册。
func TestSMBInstanceFamilyRegisters(t *testing.T) {
	root := smbInstanceTestTree(t)
	r := smbInstanceTestRegistry(t, root)
	for _, a := range []string{
		ActionSMBStateInit, ActionSMBConfigWrite, ActionSMBConfigBackup,
		ActionSMBReload, ActionSMBShareClose, ActionSMBStatus,
	} {
		if _, ok := r.lookup(a); !ok {
			t.Fatalf("action %q must be registered with tooling present", a)
		}
	}
	noTools := NewRegistry()
	if _, err := noTools.RegisterSMBInstanceFamily(root, SMBInstanceTools{}); err != nil {
		t.Fatalf("register without tools: %v", err)
	}
	for _, a := range []string{ActionSMBStateInit, ActionSMBConfigWrite, ActionSMBConfigBackup} {
		if _, ok := noTools.lookup(a); !ok {
			t.Fatalf("direct action %q must register even without spawn tooling", a)
		}
	}
	for _, a := range []string{ActionSMBReload, ActionSMBShareClose, ActionSMBStatus} {
		if _, ok := noTools.lookup(a); ok {
			t.Fatalf("spawn action %q must not register without its tool", a)
		}
	}
	absent := NewRegistry()
	registered, err := absent.RegisterSMBInstanceFamily(filepath.Join(t.TempDir(), "absent"), SMBInstanceTools{
		SmbcontrolTool: "/usr/bin/smbcontrol", SmbstatusTool: "/usr/bin/smbstatus",
	})
	if err != nil {
		t.Fatalf("register with absent root: %v", err)
	}
	if len(registered) != 0 {
		t.Fatalf("absent root must register nothing, got %v", registered)
	}
}

// TestSMBStateInitCreatesAndObserves:树建腿建出与部署同词形的树(state+
// 六目录+log,0700),读回事实含全部目录且属主 = helper 身份;幂等。
func TestSMBStateInitCreatesAndObserves(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "smb")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	r := smbInstanceTestRegistry(t, root)
	eff := smbInstancePrepare(t, r, ActionSMBStateInit, `{}`)
	if eff.direct == nil {
		t.Fatal("smb.state.init must be a direct effect")
	}
	res, err := eff.direct(context.Background())
	if err != nil {
		t.Fatalf("state init: %v", err)
	}
	out, ok := res.(SMBStateInitResult)
	if !ok {
		t.Fatalf("state init result type %T, want SMBStateInitResult", res)
	}
	want := map[string]bool{
		root:                                    false,
		filepath.Join(root, smbStateSubdirName): false,
		filepath.Join(root, smbLogSubdirName):   false,
	}
	for _, sub := range smbInstanceSubdirs {
		want[filepath.Join(root, smbStateSubdirName, sub)] = false
	}
	if len(out.Dirs) != len(want) {
		t.Fatalf("state init observed %d dirs, want %d", len(out.Dirs), len(want))
	}
	for _, d := range out.Dirs {
		if _, tracked := want[d.Path]; !tracked {
			t.Fatalf("state init observed an untracked directory %s", d.Path)
		}
		want[d.Path] = true
		if int(d.UID) != os.Geteuid() {
			t.Fatalf("directory %s observed uid %d, want the helper identity %d", d.Path, d.UID, os.Geteuid())
		}
	}
	for p, seen := range want {
		if !seen {
			t.Fatalf("state init did not read back %s", p)
		}
	}
	// 子目录词形:0700。
	for _, sub := range smbInstanceSubdirs {
		fi, err := os.Stat(filepath.Join(root, smbStateSubdirName, sub))
		if err != nil {
			t.Fatalf("stat %s: %v", sub, err)
		}
		if fi.Mode().Perm() != 0o700 {
			t.Fatalf("%s mode %04o, want 0700", sub, fi.Mode().Perm())
		}
	}
	// 幂等:再来一次同样成立。
	if _, err := eff.direct(context.Background()); err != nil {
		t.Fatalf("state init (idempotent): %v", err)
	}
}

// TestSMBStateInitCreatesAbsentRoot:root 自身缺席时建树腿一并创建
// (0750 + 组词形解析);组解析失败 = typed 拒绝(部署词形残缺,不猜)。
func TestSMBStateInitCreatesAbsentRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "absent-root")
	restore := lookupGroupGID
	lookupGroupGID = func(string) (uint32, error) { return uint32(os.Getegid()), nil }
	t.Cleanup(func() { lookupGroupGID = restore })
	if _, err := smbStateInit(root); err != nil {
		t.Fatalf("state init with absent root: %v", err)
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		t.Fatalf("absent root was not created: %v", err)
	}
	// 组词形解析失败:拒绝。
	lookupGroupGID = func(string) (uint32, error) { return 0, errors.New("group naslo is not resolvable") }
	root2 := filepath.Join(base, "absent-root-2")
	if _, err := smbStateInit(root2); err == nil {
		t.Fatal("state init must refuse when the pinned group cannot be resolved")
	}
}

// TestSMBStateInitRefusesForeignShapes:符号链接/宽位目录一律 typed 拒
// 绝(x3ko 攻击形状的建树侧镜像;他人属主腿归 VM——测试侧无特权)。
func TestSMBStateInitRefusesForeignShapes(t *testing.T) {
	base := t.TempDir()
	t.Run("symlinked state dir", func(t *testing.T) {
		root := smbInstanceTestTree(t)
		if err := os.Remove(filepath.Join(root, smbStateSubdirName, "private")); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(base, "outside")
		if err := os.MkdirAll(outside, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, smbStateSubdirName, "private")); err != nil {
			t.Fatal(err)
		}
		r := smbInstanceTestRegistry(t, root)
		eff := smbInstancePrepare(t, r, ActionSMBStateInit, `{}`)
		if _, err := eff.direct(context.Background()); err == nil {
			t.Fatal("state init must refuse a symlinked state directory")
		} else if !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("refusal = %v, want the symlink reason", err)
		}
	})
	t.Run("group-readable state dir", func(t *testing.T) {
		root := smbInstanceTestTree(t)
		if err := os.Chmod(filepath.Join(root, smbStateSubdirName, "private"), 0o750); err != nil {
			t.Fatal(err)
		}
		r := smbInstanceTestRegistry(t, root)
		eff := smbInstancePrepare(t, r, ActionSMBStateInit, `{}`)
		if _, err := eff.direct(context.Background()); err == nil {
			t.Fatal("state init must refuse a state directory wider than 0700")
		}
	})
	t.Run("group-writable root", func(t *testing.T) {
		root := smbInstanceTestTree(t)
		if err := os.Chmod(root, 0o770); err != nil {
			t.Fatal(err)
		}
		r := smbInstanceTestRegistry(t, root)
		eff := smbInstancePrepare(t, r, ActionSMBStateInit, `{}`)
		if _, err := eff.direct(context.Background()); err == nil {
			t.Fatal("state init must refuse a group/world-writable root")
		}
	})
}

// TestSMBConfigWriteGate:内容词表门(naslo-sh7b 同源)在写动作上照常执
// 行;通过门的内容落盘 0640 并读回。
func TestSMBConfigWriteGate(t *testing.T) {
	root := smbInstanceTestTree(t)
	r := smbInstanceTestRegistry(t, root)
	entry, ok := r.lookup(ActionSMBConfigWrite)
	if !ok {
		t.Fatal("smb.config.write not registered")
	}
	bad := []struct{ name, body string }{
		{"passdb backend with a path", "[global]\n  passdb backend = tdbsam:/etc/shadow\n"},
		{"include", "[global]\n  include = /etc/evil.conf\n"},
		{"log file", "[global]\n  log file = /etc/cron.d/evil\n"},
		{"state dir outside the root", "[global]\n  state directory = /etc\n"},
	}
	for _, c := range bad {
		if _, err := entry.prepare([]byte(string(mustJSON(t, SMBConfigPayload{Content: []byte(c.body)})))); err == nil {
			t.Fatalf("%s: config write must refuse the redirection", c.name)
		}
	}
	good := "[global]\n  server role = standalone server\n  lock directory = " +
		filepath.Join(root, "state", "lock") + "\n"
	eff, err := entry.prepare([]byte(string(mustJSON(t, SMBConfigPayload{Content: []byte(good)}))))
	if err != nil {
		t.Fatalf("clean config refused: %v", err)
	}
	res, err := eff.direct(context.Background())
	if err != nil {
		t.Fatalf("config write: %v", err)
	}
	out, ok := res.(SMBConfigWriteResult)
	if !ok {
		t.Fatalf("result type %T", res)
	}
	if out.Bytes != len(good) {
		t.Fatalf("wrote %d bytes, want %d", out.Bytes, len(good))
	}
	fi, err := os.Stat(filepath.Join(root, smbManagedConfigName))
	if err != nil {
		t.Fatalf("stat landed config: %v", err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("landed config mode %04o, want 0640", fi.Mode().Perm())
	}
	back, err := os.ReadFile(filepath.Join(root, smbManagedConfigName))
	if err != nil || string(back) != good {
		t.Fatalf("read-back mismatch: %v", err)
	}
}

// TestSMBConfigWriteRefusesCommandExecutionKeys(naslo-lx95,红先行):配
// 置字节的消费者是 root smbd——Samba 公开的命令执行参数(root preexec/
// preexec/root postexec/postexec/panic action)不在 passdb 黑名单词表内,
// 被攻破的 Manager 可借 root smbd 执行树连接路径上的任意脚本。实例族内
// 容门必须是渲染器发射键集的白名单:词表外一律 typed 拒绝,大小写不敏感
// (Samba 参数名不区分大小写)。
func TestSMBConfigWriteRefusesCommandExecutionKeys(t *testing.T) {
	root := smbInstanceTestTree(t)
	r := smbInstanceTestRegistry(t, root)
	entry, ok := r.lookup(ActionSMBConfigWrite)
	if !ok {
		t.Fatal("smb.config.write not registered")
	}
	cases := []struct{ name, body string }{
		{"root preexec in a share section", "[media]\n  path = /srv/media\n  root preexec = /tmp/x.sh\n"},
		{"root preexec in the global section", "[global]\n  root preexec = /tmp/x.sh\n"},
		{"preexec", "[media]\n  path = /srv/media\n  preexec = /tmp/x.sh\n"},
		{"root postexec", "[media]\n  path = /srv/media\n  root postexec = /tmp/x.sh\n"},
		{"postexec", "[media]\n  path = /srv/media\n  postexec = /tmp/x.sh\n"},
		{"panic action", "[global]\n  panic action = /tmp/x.sh\n"},
		{"uppercase spelling is the same parameter", "[media]\n  ROOT PREEXEC = /tmp/x.sh\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := mustJSON(t, SMBConfigPayload{Content: []byte(c.body)})
			_, err := entry.prepare(raw)
			if err == nil {
				t.Fatalf("smb.config.write must refuse the command execution parameter (the consumer is root smbd): %q", c.body)
			}
			assertGateReason(t, err, ReasonSMBInstanceConfigContentInvalid)
		})
	}
}

// TestSMBConfigBackupIdentityGate 钉 naslo-semx1 ①的内容身份门:备份的
// 语义是「留存被替换前的现状」——payload 必须逐字节等于受控配置根内当前
// 落盘的 smb.conf(helper 当场自读核对),长度上限与写门同表
// (maxSMBConfigBytes)。任意其他字节——超长、空载、与落盘现状不符的一
// 切内容——typed 拒绝零效应:被攻破的调用方不能把本动作当 root 属主树
// (0600 root 属主文件)的数据投放面;现状读不出 fail-closed 拒绝。红测
// 证据(修复前):任意字节(含词表外内容与超长载)经 1MiB 帧直达
// writeFileAtomicSecure 落 .bak——纯数据投放面。
func TestSMBConfigBackupIdentityGate(t *testing.T) {
	root := smbInstanceTestTree(t)
	configPath := filepath.Join(root, smbManagedConfigName)
	current := "[global]\n  server string = naslo\n"
	if err := os.WriteFile(configPath, []byte(current), 0o640); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	r := smbInstanceTestRegistry(t, root)
	entry, ok := r.lookup(ActionSMBConfigBackup)
	if !ok {
		t.Fatal("smb.config.backup not registered")
	}
	assertBackupRefused := func(t *testing.T, payload SMBConfigPayload, reason string) {
		t.Helper()
		_, err := entry.prepare(mustJSON(t, payload))
		if err == nil {
			t.Fatalf("backup payload of %d bytes must be refused before any effect (the backup face is not a data-dropping surface)", len(payload.Content))
		}
		if reason != "" {
			assertGateReason(t, err, reason)
		}
	}
	t.Run("a payload over the length budget is refused", func(t *testing.T) {
		assertBackupRefused(t, SMBConfigPayload{Content: make([]byte, maxSMBConfigBytes+1)}, ReasonSMBConfigBackupMismatch)
	})
	t.Run("bytes that are not the on-disk config are refused", func(t *testing.T) {
		assertBackupRefused(t, SMBConfigPayload{Content: []byte("[global]\n  include = /etc/whatever\n")}, ReasonSMBConfigBackupMismatch)
	})
	t.Run("an empty payload is refused", func(t *testing.T) {
		assertBackupRefused(t, SMBConfigPayload{}, ReasonSMBConfigBackupMismatch)
	})
	t.Run("the on-disk bytes pass and the .bak equals them", func(t *testing.T) {
		eff := smbInstancePrepare(t, r, ActionSMBConfigBackup, string(mustJSON(t, SMBConfigPayload{Content: []byte(current)})))
		if eff.direct == nil {
			t.Fatal("backup must be a direct effect")
		}
		if _, err := eff.direct(context.Background()); err != nil {
			t.Fatalf("backup: %v", err)
		}
		landed, err := os.ReadFile(filepath.Join(root, smbManagedConfigName+".bak"))
		if err != nil {
			t.Fatalf("read backup: %v", err)
		}
		if string(landed) != current {
			t.Fatal(".bak bytes must equal the on-disk config at backup time")
		}
		fi, err := os.Stat(filepath.Join(root, smbManagedConfigName+".bak"))
		if err != nil {
			t.Fatalf("stat backup: %v", err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("backup mode %04o, want 0600", fi.Mode().Perm())
		}
	})
	t.Run("an unreadable current config is refused (fail-closed)", func(t *testing.T) {
		// 配置缺席:备份一个读不到的现状是无从核对的投放。
		otherRoot := smbInstanceTestTree(t)
		r2 := smbInstanceTestRegistry(t, otherRoot)
		entry2, ok := r2.lookup(ActionSMBConfigBackup)
		if !ok {
			t.Fatal("backup not registered")
		}
		_, err := entry2.prepare(mustJSON(t, SMBConfigPayload{Content: []byte(current)}))
		if err == nil {
			t.Fatal("backing up over an unreadable current config must be refused (fail closed)")
		}
		assertGateReason(t, err, ReasonSMBConfigBackupUnprovable)
	})
}

// TestSMBControlArgvPinned:reload/close-share/status 的 spawn argv 词形
// 在注册期钉死(与 providers/smb 的 executil 构建器逐字同形由外部测试包
// 对照,这里钉本族自身的稳定性)。
func TestSMBControlArgvPinned(t *testing.T) {
	root := smbInstanceTestTree(t)
	configPath := filepath.Join(root, smbManagedConfigName)
	r := smbInstanceTestRegistry(t, root)

	eff := smbInstancePrepare(t, r, ActionSMBReload, `{}`)
	want := []string{"smbd", "reload-config", "--configfile=" + configPath}
	if eff.spawn == nil || !equalStrings(eff.spawn.Args, want) {
		t.Fatalf("reload argv = %v, want %v", eff.spawn, want)
	}
	if eff.spawn.Deliver == nil || !eff.spawn.Deliver.UncertainOnSignal {
		t.Fatal("reload must deliver observed exit codes and fold signal deaths as UNCERTAIN")
	}

	eff = smbInstancePrepare(t, r, ActionSMBShareClose, string(mustJSON(t, SMBShareClosePayload{Share: "documents"})))
	want = []string{"smbd", "close-share", "documents", "--configfile=" + configPath}
	if eff.spawn == nil || !equalStrings(eff.spawn.Args, want) {
		t.Fatalf("close-share argv = %v, want %v", eff.spawn, want)
	}
	if eff.spawn.Deliver == nil || !eff.spawn.Deliver.UncertainOnSignal {
		t.Fatal("close-share must deliver observed exit codes and fold signal deaths as UNCERTAIN")
	}

	eff = smbInstancePrepare(t, r, ActionSMBStatus, `{}`)
	want = []string{"--json", "--configfile=" + configPath}
	if eff.spawn == nil || !equalStrings(eff.spawn.Args, want) {
		t.Fatalf("status argv = %v, want %v", eff.spawn, want)
	}
	if eff.spawn.Read == nil {
		t.Fatal("status must be a read action")
	}
}

// TestSMBShareCloseNameGate:share 名词形门与 argv 不可注入性(flag 拼
// 写/分隔符/控制字节全部拒绝,不靠转义)。
func TestSMBShareCloseNameGate(t *testing.T) {
	root := smbInstanceTestTree(t)
	r := smbInstanceTestRegistry(t, root)
	entry, ok := r.lookup(ActionSMBShareClose)
	if !ok {
		t.Fatal("smb.close-share not registered")
	}
	for _, name := range []string{"", "-x", "a/b", "a\nb", strings.Repeat("s", 81), "ok-share --configfile=/etc/evil"} {
		if _, err := entry.prepare([]byte(string(mustJSON(t, SMBShareClosePayload{Share: name})))); err == nil {
			t.Fatalf("close-share share name %q must be refused", name)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSMBConfigWriteRefusesMalformedSharePath 钉 naslo-uakee ①机械层:
// share 段 path 值必须过 renderer 同款形状谓词——path=/ 逐字过键表门会把
// 宿主全文件系统交给 root smbd(读+写)。修复前:除键表外 path 值无任何
// 值门(六目录键反而有 smbStateDirInsideRoot 围栏)。
func TestSMBConfigWriteRefusesMalformedSharePath(t *testing.T) {
	root := t.TempDir()
	bad := []struct {
		name string
		val  string
	}{
		{"the filesystem root", "/"},
		{"relative path", "srv/media"},
		{"dot-dot traversal", "/srv/../etc"},
		{"unclean double slash", "//srv//media"},
		{"Samba macro expansion", "/srv/%U/media"},
		{"comment structure", "/srv/media#x"},
		{"section boundary", "/srv/media[x]"},
		{"line structure (interior tab)", "/srv/med\tia"},
	}
	for _, tc := range bad {
		if err := ValidateSMBInstanceConfigContent(root, []byte("[media]\n  path = "+tc.val+"\n")); err == nil {
			t.Fatalf("%s: path %q passed the content gate", tc.name, tc.val)
		}
	}
	// 渲染器形状的合法路径照常过门(零合法成本)。
	ok := "[media]\n  path = /srv/spaces/media\n  read only = no\n"
	if err := ValidateSMBInstanceConfigContent(root, []byte(ok)); err != nil {
		t.Fatalf("renderer-shaped share path refused: %v", err)
	}
}

// TestSMBRootWriteOverlapRefused 钉 naslo-pd0yf:写根覆盖 SMB 实例配置根
// = 启动配置错误(通用写面绕过内容白名单门直接落 smb.conf 字节)。
// 两个登记方向都拒,与注册顺序无关。
func TestSMBRootWriteOverlapRefused(t *testing.T) {
	newReg := func(t *testing.T) (*Registry, string) {
		t.Helper()
		smbRoot := filepath.Join(t.TempDir(), "smb")
		if err := os.MkdirAll(smbRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		return NewRegistry(), smbRoot
	}
	tools := SMBInstanceTools{SmbcontrolTool: "/nonexistent", SmbstatusTool: "/nonexistent", TestparmTool: "/nonexistent"}
	t.Run("smb registered first, write root covers it", func(t *testing.T) {
		r, smbRoot := newReg(t)
		if _, err := r.RegisterSMBInstanceFamily(smbRoot, tools); err != nil {
			t.Fatalf("register smb family: %v", err)
		}
		_, err := r.RegisterFileWriteFamily([]string{filepath.Dir(smbRoot)})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("write root registered first, smb root inside it", func(t *testing.T) {
		r, smbRoot := newReg(t)
		if _, err := r.RegisterFileWriteFamily([]string{filepath.Dir(smbRoot)}); err != nil {
			t.Fatalf("register write family: %v", err)
		}
		_, err := r.RegisterSMBInstanceFamily(smbRoot, tools)
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("disjoint roots register in both orders", func(t *testing.T) {
		r, smbRoot := newReg(t)
		writeRoot := t.TempDir()
		if _, err := r.RegisterFileWriteFamily([]string{writeRoot}); err != nil {
			t.Fatalf("register write family: %v", err)
		}
		if _, err := r.RegisterSMBInstanceFamily(smbRoot, tools); err != nil {
			t.Fatalf("register smb family: %v", err)
		}
	})
}
