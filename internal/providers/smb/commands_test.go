package smb

// 命令类注册与 argv 白名单测试(注册姿势与 restic/system 同规:
// builder/policy 互钉,一切越形在 spawn 之前 typed 拒绝)。

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/executil"
)

func TestRegisterClassesIdempotent(t *testing.T) {
	// init 已按 PATH 解析注册过;重复注册(空 bin 跳过、已注册名跳过)
	// 不得 panic,注册表保持原状。
	beforePing, pingOK := executil.Lookup(ClassPing)
	beforeTP, tpOK := executil.Lookup(ClassTestparm)
	if registered := RegisterClasses(Tools{}); len(registered) != 0 {
		t.Fatalf("empty Tools registered %v", registered)
	}
	afterPing, _ := executil.Lookup(ClassPing)
	afterTP, _ := executil.Lookup(ClassTestparm)
	if pingOK && beforePing.Bin != afterPing.Bin {
		t.Error("ping class bin changed across re-registration")
	}
	if tpOK && beforeTP.Bin != afterTP.Bin {
		t.Error("testparm class bin changed across re-registration")
	}
}

func TestRegisterClassesRejectsDifferentBinary(t *testing.T) {
	current, ok := executil.Lookup(ClassPing)
	if !ok {
		RegisterClasses(Tools{Ping: filepath.Join(t.TempDir(), "ping-first")})
		current, ok = executil.Lookup(ClassPing)
	}
	if !ok {
		t.Fatal("first ping registration is missing")
	}
	other := filepath.Join(t.TempDir(), "ping-second")
	if current.Bin == other {
		t.Fatal("test requires a different binary path")
	}
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(fmt.Sprint(r), "already registered for binary") {
			t.Fatalf("different-binary registration panic = %v, want explicit binary conflict", r)
		}
	}()
	RegisterClasses(Tools{Ping: other})
}

func TestCheckClassShapePasses(t *testing.T) {
	CheckClassShape() // panics on builder/policy drift
}

func TestClientRWArgvPolicyAllowsOnlyGeneratedOperations(t *testing.T) {
	c, ok := executil.Lookup(ClassClientRW)
	if !ok {
		t.Skip("smb.client.read-write not registered (no smbclient binary on this host)")
	}
	if c.CancelSafe {
		t.Fatal("read/write probe class must not be cancel-safe because a killed upload can leave remote state")
	}
	remote := "naslo-verify-0123456789abcdef0123456789abcdef"
	accepted := [][]string{
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "put", "/tmp/naslo-smb-probe-a1", remote),
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "get", "/tmp/naslo-smb-probe-a1", remote),
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "del", "", remote),
	}
	for _, argv := range accepted {
		if err := c.Args(argv); err != nil {
			t.Errorf("accepted generated operation rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "put", "/tmp/a;reboot", remote),
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "put", "/tmp/a", "../../smb.conf"),
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "put", "/tmp/a", remote+"; del important"),
		ClientRWArgs("127.0.0.1", 445, "/tmp/smb.conf", "documents", "nasuser", "mget", "/tmp/a", remote),
	}
	for _, argv := range rejected {
		if err := c.Args(argv); err == nil {
			t.Errorf("rejected operation accepted %q", argv)
		}
	}
}

func TestPingArgvPolicy(t *testing.T) {
	c, ok := executil.Lookup(ClassPing)
	if !ok {
		t.Skip("smb.ping not registered (no ping binary on this host)")
	}
	accepted := [][]string{
		{"-c", "1", "-W", "3", "127.0.0.1"},
		{"-c", "1", "-W", "3", "192.168.77.11"},
		{"-c", "1", "-W", "3", "::1"},
		{"-c", "1", "-W", "3", "nas.example"},
		{"-c", "1", "-W", "3", "2001:db8::42"},
	}
	for _, argv := range accepted {
		if err := c.Args(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"-c", "2", "-W", "3", "127.0.0.1"},
		{"-c", "1", "-W", "9", "127.0.0.1"},
		{"-c", "1", "-W", "3", "-c"},
		{"-c", "1", "-W", "3", "-W"},
		{"-c", "1", "-W", "3", ""},
		{"-c", "1", "-W", "3", "127.0.0.1 0.0.0.0"},
		{"-c", "1", "-W", "3", "127.0.0.1; rm -rf /"},
		{"-c", "1", "-W", "3", "$(reboot)"},
		{"-c", "1", "-W", "3", "10.0.0.0/8"},
		{"-c", "1", "-W", "3", "127.0.0.1\n"},
		{"-c", "1", "-W", "3", strings.Repeat("a", 300)},
		{"-c", "1", "-W", "3", "addr\x00with\x00nul"},
		{"-c", "1", "-W", "3", "127.0.0.1", "-c", "1"},
		{"ping", "-c", "1", "127.0.0.1"},
	}
	for _, argv := range rejected {
		if err := c.Args(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

func TestTestparmArgvPolicy(t *testing.T) {
	c, ok := executil.Lookup(ClassTestparm)
	if !ok {
		t.Skip("smb.testparm not registered (no testparm binary on this host)")
	}
	accepted := [][]string{
		{"-s", "-v", "/etc/samba/smb.conf"},
		{"-s", "-v", "/srv/nas/smb/nas-managed.conf"},
		{"-s", "-v", "/srv/nas/团队 文档.conf"}, // spaces are legal path bytes
	}
	for _, argv := range accepted {
		if err := c.Args(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"-s", "-v"},
		{"-s", "-v", "etc/samba/smb.conf"},        // relative path refused
		{"-s", "-v", "-s"},                        // flag-shaped value
		{"-s", "-v", ""},                          // empty value
		{"-s", "-v", "/etc\x00samba"},             // NUL
		{"-s", "-v", strings.Repeat("p", 5000)},   // over the 4096-byte budget
		{"-v", "-s", "/etc/samba/smb.conf"},       // order pinned
		{"-s", "-v", "/etc/samba/smb.conf", "-l"}, // trailing arg outside the shape
	}
	for _, argv := range rejected {
		if err := c.Args(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

// --- f7k.3:控制与账号类的 argv 白名单 -------------------------------------

// policyOf looks up a registered class (skipping explicitly when the tool is
// absent from this host).
func policyOf(t *testing.T, class string) executil.ArgvPolicy {
	t.Helper()
	c, ok := executil.Lookup(class)
	if !ok {
		t.Skipf("command class %q is not registered (binary absent on this host)", class)
	}
	return c.Args
}

// TestReloadShutdownArgvPolicy: smbcontrol 类的形状——目的地钉 "smbd"(该
// 配置消息总线)、消息词钉死、--configfile= 长选项 D-42 钉死(短选项与
// 缺省都不认)。
func TestReloadShutdownArgvPolicy(t *testing.T) {
	for _, tc := range []struct {
		class string
		msg   string
	}{
		{ClassReload, "reload-config"},
		{ClassShutdown, "shutdown"},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			p := policyOf(t, tc.class)
			accepted := [][]string{
				{"smbd", tc.msg, "--configfile=/etc/samba/smb.conf"},
				{"smbd", tc.msg, "--configfile=/srv/nas/smb/nas-managed.conf"},
			}
			for _, argv := range accepted {
				if err := p(argv); err != nil {
					t.Errorf("accepted shape rejected %q: %v", argv, err)
				}
			}
			rejected := [][]string{
				{},
				{"smbd", tc.msg},                        // missing the configfile
				{"smbd", tc.msg, "/etc/samba/smb.conf"}, // bare path
				{"smbd", tc.msg, "-c", "/etc/samba/smb.conf"},       // D-42: smbcontrol 钉 --configfile= 长选项
				{"smbd", tc.msg, "-s", "/etc/samba/smb.conf"},       // short form refused by shape
				{"all", tc.msg, "--configfile=/etc/samba/smb.conf"}, // destination pinned to smbd
				{"nmbd", tc.msg, "--configfile=/etc/samba/smb.conf"},
				{"1234", tc.msg, "--configfile=/etc/samba/smb.conf"}, // pid 目的地不在本类形状
				{"smbd", "ping", "--configfile=/etc/samba/smb.conf"}, // message pinned
				{"smbd", tc.msg, "--configfile=etc/samba/smb.conf"},  // relative path
				{"smbd", tc.msg, "--configfile="},                    // empty path
				{"smbd", tc.msg, "--configfile=/etc\x00samba"},       // NUL
			}
			for _, argv := range rejected {
				if err := p(argv); err == nil {
					t.Errorf("rejected shape accepted %q", argv)
				}
			}
		})
	}
}

// TestDaemonArgvPolicy: smbd 启动类——[-D --configfile=<path> -l <logbase>]。
func TestDaemonArgvPolicy(t *testing.T) {
	p := policyOf(t, ClassDaemon)
	accepted := [][]string{
		{"-D", "--configfile=/etc/samba/smb.conf", "-l", "/var/log/samba"},
		{"-D", "--configfile=/srv/nas/smb/nas-managed.conf", "-l", "/srv/nas/smb/log"},
	}
	for _, argv := range accepted {
		if err := p(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"--configfile=/etc/samba/smb.conf", "-l", "/var/log/samba"},                             // -D missing
		{"-F", "--configfile=/etc/samba/smb.conf", "-l", "/var/log/samba"},                       // foreground refused
		{"-D", "-s", "/etc/samba/smb.conf", "-l", "/var/log/samba"},                              // short configfile form
		{"-D", "--configfile=/etc/samba/smb.conf"},                                               // log base missing
		{"-D", "--configfile=etc/samba/smb.conf", "-l", "/var/log/samba"},                        // relative path
		{"-D", "--configfile=/etc/samba/smb.conf", "-l", "var/log"},                              // relative log base
		{"-D", "--configfile=/etc/samba/smb.conf", "-l", "/var/log/samba", "--no-process-group"}, // trailing arg
		{"-l", "/var/log/samba", "-D", "--configfile=/etc/samba/smb.conf"},                       // order pinned
	}
	for _, argv := range rejected {
		if err := p(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

// TestPasswdSetArgvPolicy: smbpasswd class pins fresh add (-a) and reset
// (without -a) argv separately.
// D-42 钉死:--configfile= 长选项(Samba 4.22+ 被拒,4.25 实测同样拒绝)
// 任何出现形态都在白名单外;密码绝不进 argv——argv 里根本没有密码槽位。
func TestPasswdSetArgvPolicy(t *testing.T) {
	p := policyOf(t, ClassPasswdSet)
	accepted := [][]string{
		{"-c", "/etc/samba/smb.conf", "-s", "nasuser"},
		{"-c", "/etc/samba/smb.conf", "-a", "-s", "nasuser"},
		{"-c", "/srv/nas/smb/nas-managed.conf", "-s", "user_2.name-x"},
	}
	for _, argv := range accepted {
		if err := p(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"-c", "/etc/samba/smb.conf", "-s"}, // username missing
		{"-c", "/etc/samba/smb.conf", "-s", "nasuser", "-a"},              // trailing flag
		{"-c", "/etc/samba/smb.conf", "-x", "-s", "nasuser"},              // wrong add flag
		{"--configfile=/etc/samba/smb.conf", "-s", "nasuser"},             // D-42: long option refused
		{"-c", "/etc/samba/smb.conf", "-s", "nasuser", "--configfile=/x"}, // D-42 anywhere
		{"-s", "nasuser", "-c", "/etc/samba/smb.conf"},                    // order pinned
		{"-c", "etc/samba/smb.conf", "-s", "nasuser"},                     // relative path
		{"-c", "/etc/samba/smb.conf", "-s", "-nasuser"},                   // flag-shaped name
		{"-c", "/etc/samba/smb.conf", "-s", "nas user"},                   // whitespace outside the alphabet
		{"-c", "/etc/samba/smb.conf", "-s", "nas;user"},                   // structural character
		{"-c", "/etc/samba/smb.conf", "-s", "na$ur"},                      // '$' outside the alphabet
		{"-c", "/etc/samba/smb.conf", "-s", strings.Repeat("a", 33)},      // over the 32-byte budget
		{"-c", "/etc/samba/smb.conf", "-s", ""},                           // empty name
	}
	for _, argv := range rejected {
		if err := p(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

// TestUseraddArgvPolicy pins system account creation and its durable numeric
// UID/GID; shell and home policy remain class constants.
func TestUseraddArgvPolicy(t *testing.T) {
	p := policyOf(t, ClassUserAdd)
	accepted := [][]string{
		{"--system", "--uid", "2000", "--gid", "2001", "--no-create-home", "--shell", "/usr/sbin/nologin", "nasuser"},
		{"--system", "--uid", "2147483647", "--gid", "1001", "--no-create-home", "--shell", "/usr/sbin/nologin", "user_2.name-x"},
	}
	for _, argv := range accepted {
		if err := p(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"--system", "--uid", "0", "--gid", "2001", "--no-create-home", "--shell", "/usr/sbin/nologin", "nasuser"},
		{"--system", "--uid", "2000", "--gid", "-1", "--no-create-home", "--shell", "/usr/sbin/nologin", "nasuser"},
		{"--system", "--uid", "2000", "--gid", "2001", "--no-create-home", "--shell", "/bin/bash", "nasuser"},
		{"--system", "--gid", "2001", "--uid", "2000", "--no-create-home", "--shell", "/usr/sbin/nologin", "nasuser"},
		{"--system", "--uid", "2000", "--gid", "2001", "--no-create-home", "--shell", "/usr/sbin/nologin", "-nasuser"},
		{"--system", "--uid", "2000", "--gid", "2001", "--no-create-home", "--shell", "/usr/sbin/nologin", strings.Repeat("a", 33)},
		{"-r", "-u", "2000", "-g", "2001", "-M", "-s", "/usr/sbin/nologin", "nasuser"},
	}
	for _, argv := range rejected {
		if err := p(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

func TestGroupaddArgvPolicy(t *testing.T) {
	p := policyOf(t, ClassGroupAdd)
	if err := p(GroupaddArgs("nasuser", 2001)); err != nil {
		t.Fatalf("GroupaddArgs rejected: %v", err)
	}
	for _, argv := range [][]string{
		{},
		{"--system", "--gid", "0", "nasuser"},
		{"--system", "--gid", "2001", "-nasuser"},
		{"--gid", "2001", "--system", "nasuser"},
	} {
		if err := p(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}

func TestPdbeditListArgvPolicy(t *testing.T) {
	p := policyOf(t, ClassPasswdList)
	if err := p(PdbeditListArgs("/srv/nas/smb/smb.conf")); err != nil {
		t.Fatalf("PdbeditListArgs rejected: %v", err)
	}
	for _, argv := range [][]string{{}, {"-L", "--configfile=relative.conf"}, {"-L", "--configfile=/x", "extra"}} {
		if err := p(argv); err == nil {
			t.Errorf("rejected shape accepted %q", argv)
		}
	}
}
