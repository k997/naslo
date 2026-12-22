package nfs

// 命令类注册与 argv 白名单测试(naslo-0t4.4;注册姿势与 smb 同规:
// builder/policy 互钉,一切越形在 spawn 之前 typed 拒绝)。

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

func TestRegisterClassesIdempotent(t *testing.T) {
	// init 已按 PATH 解析注册过;重复注册(空 bin 跳过、已注册名跳过)
	// 不得 panic,注册表保持原状。
	beforeReload, reloadOK := executil.Lookup(ClassExportfsReload)
	beforeProbe, probeOK := executil.Lookup(ClassShowmountQuery)
	if registered := RegisterClasses(Tools{}); len(registered) != 0 {
		t.Fatalf("empty Tools registered %v", registered)
	}
	afterReload, _ := executil.Lookup(ClassExportfsReload)
	afterProbe, _ := executil.Lookup(ClassShowmountQuery)
	if reloadOK && beforeReload.Bin != afterReload.Bin {
		t.Error("exportfs class bin changed across re-registration")
	}
	if probeOK && beforeProbe.Bin != afterProbe.Bin {
		t.Error("showmount class bin changed across re-registration")
	}
}

func TestCheckClassShapePasses(t *testing.T) {
	CheckClassShape() // panics on builder/policy drift
}

func TestExportfsReloadArgvPolicy(t *testing.T) {
	c, ok := executil.Lookup(ClassExportfsReload)
	if !ok {
		t.Skip("nfs.exportfs.reload not registered (no exportfs binary on this host)")
	}
	if err := c.Args(ExportfsReloadArgs()); err != nil {
		t.Errorf("canonical argv rejected: %v", err)
	}
	rejected := [][]string{
		{},
		{"-r"},
		{"-a"},
		{"-ra", "-v"},
		{"-v"},
		{"-ra;", "rm -rf /"},
		{""},
	}
	for _, argv := range rejected {
		if err := c.Args(argv); err == nil {
			t.Errorf("argv %q must be rejected", argv)
		}
	}
}

func TestShowmountArgvPolicy(t *testing.T) {
	c, ok := executil.Lookup(ClassShowmountQuery)
	if !ok {
		t.Skip("nfs.showmount.query not registered (no showmount binary on this host)")
	}
	accepted := [][]string{
		ShowmountArgs("127.0.0.1"),
		ShowmountArgs("192.168.77.11"),
		ShowmountArgs("nas.example"),
		ShowmountArgs("::1"),
		ShowmountArgs("2001:db8::42"),
	}
	for _, argv := range accepted {
		if err := c.Args(argv); err != nil {
			t.Errorf("accepted shape rejected %q: %v", argv, err)
		}
	}
	rejected := [][]string{
		{},
		{"-e"},
		{"-e", ""},
		{"-e", "nas.example; showmount -e victim"},
		{"-e", "nas.example -a"},
		{"-e", "-e"},
		{"-a", "nas.example"},
		{"-e", "192.168.1.0/24"},
		{"-e", "[::1]"},
		{"-e", "nas.example ", "extra"},
		{"--all", "nas.example"},
	}
	for _, argv := range rejected {
		if err := c.Args(argv); err == nil {
			t.Errorf("argv %q must be rejected", argv)
		}
	}
}

func TestValidateProbeAddressMatrix(t *testing.T) {
	accepted := []string{"127.0.0.1", "192.168.77.11", "nas.example", "::1", "2001:db8::42", "nas-1.example"}
	for _, a := range accepted {
		if err := ValidateProbeAddress(a); err != nil {
			t.Errorf("address %q must be accepted: %v", a, err)
		}
	}
	rejected := []string{"", "nas example", "-nas", "nas;rm", "nas/24", "[::1]", strings.Repeat("a", 254)}
	for _, a := range rejected {
		if err := ValidateProbeAddress(a); err == nil {
			t.Errorf("address %q must be rejected", a)
		}
	}
}

func TestFragmentPathArgMatrix(t *testing.T) {
	accepted := []string{"/etc/exports.d/naslo.exports", "/tmp/nas test/naslo.exports"}
	for _, p := range accepted {
		if err := fragmentPathArg(p); err != nil {
			t.Errorf("path %q must be accepted: %v", p, err)
		}
	}
	rejected := []string{"", "relative/naslo.exports", "-/naslo.exports", "/tmp/x\x00y"}
	for _, p := range rejected {
		if err := fragmentPathArg(p); err == nil {
			t.Errorf("path %q must be rejected", p)
		}
	}
}
