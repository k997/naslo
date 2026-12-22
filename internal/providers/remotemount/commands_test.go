package remotemount

// 命令面单测:builder 与 argv 白名单互钉(builder 的规范输出必须过自己的
// 策略;策略外的形状在 spawn 之前拒绝)。类注册姿势与缺工具降级同验。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestRegisterClassesIdempotent(t *testing.T) {
	// 空工具集注册零个类;重复注册(含 init 已注册的类名)必须幂等不炸。
	if registered := RegisterClasses(Tools{}); len(registered) != 0 {
		t.Fatalf("empty tools must register nothing, got %v", registered)
	}
	if registered := RegisterClasses(DefaultTools()); len(registered) == 0 {
		t.Log("no remote-mount tools on this host: classes intentionally unregistered")
	}
	// init 已注册的类再注册一遍:Lookup 短路,零注册零 panic。
	if again := RegisterClasses(DefaultTools()); len(again) != 0 {
		t.Fatalf("re-registration must skip existing classes, got %v", again)
	}
}

func TestDefaultToolsAreAbsoluteExecutables(t *testing.T) {
	tools := DefaultTools()
	for name, p := range map[string]string{
		"mount.nfs":  tools.MountNFS,
		"umount.nfs": tools.UmountNFS,
		"mount.cifs": tools.MountCIFS,
		"umount":     tools.UmountBin,
		"stat":       tools.StatBin,
	} {
		if p == "" {
			continue // 缺工具 = 该类不注册,typed EXEC_CLASS_UNREGISTERED
		}
		if !filepath.IsAbs(p) {
			t.Fatalf("%s resolved to non-absolute %q", name, p)
		}
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().IsRegular() && fi.Mode()&0o111 == 0 {
			t.Fatalf("%s resolved to %q (stat=%v)", name, p, err)
		}
	}
}

func TestMountArgsBuilderMatchesPolicy(t *testing.T) {
	full := Intent{Protocol: ProtocolNFS, Server: "srv", Export: "/exp",
		MountPoint: "/mnt/x", Options: []string{"ro", "vers=3"}}
	argv, err := NFSMountArgs(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := mountArgsPolicy(argv); err != nil {
		t.Fatalf("builder output fails its own policy: %v (%v)", err, argv)
	}
	bare, err := NFSMountArgs(nfsIntent())
	if err != nil {
		t.Fatal(err)
	}
	if len(bare) != 2 {
		t.Fatalf("no-options mount must drop -o entirely, got %v", bare)
	}
	if err := mountArgsPolicy(bare); err != nil {
		t.Fatalf("builder output fails its own policy: %v", err)
	}
}

func TestCIFSMountArgsBuilderMatchesPolicy(t *testing.T) {
	argv, err := CIFSMountArgs(cifsIntent())
	if err != nil {
		t.Fatal(err)
	}
	if err := cifsMountArgsPolicy(argv); err != nil {
		t.Fatalf("builder output fails its own policy: %v (%v)", err, argv)
	}
	if !strings.Contains(strings.Join(argv, " "), "user=naslo") {
		t.Fatalf("cifs builder must inject user=, got %v", argv)
	}
}

func TestUmountAndProbeBuildersMatchPolicies(t *testing.T) {
	argv, err := UmountArgs("/mnt/x")
	if err != nil {
		t.Fatal(err)
	}
	if err := umountArgsPolicy(argv); err != nil {
		t.Fatalf("umount builder vs policy: %v", err)
	}
	pargv, err := ProbeArgs("/mnt/x")
	if err != nil {
		t.Fatal(err)
	}
	if err := probeArgsPolicy(pargv); err != nil {
		t.Fatalf("probe builder vs policy: %v", err)
	}
}

func TestArgvPoliciesReject(t *testing.T) {
	cases := map[string]struct {
		policy func([]string) error
		args   []string
	}{
		"mount one arg":         {mountArgsPolicy, []string{"/mnt/x"}},
		"mount three args":      {mountArgsPolicy, []string{"-o", "ro", "/src"}},
		"mount five args":       {mountArgsPolicy, []string{"-o", "ro", "s", "/t", "extra"}},
		"mount wrong flag":      {mountArgsPolicy, []string{"-v", "ro", "s", "/t"}},
		"mount opts whitespace": {mountArgsPolicy, []string{"-o", "ro hard", "s", "/t"}},
		"mount relative target": {mountArgsPolicy, []string{"s", "mnt/x"}},
		"mount flag source":     {mountArgsPolicy, []string{"--bind", "/t"}},
		"mount empty source":    {mountArgsPolicy, []string{"", "/t"}},
		"umount two args":       {umountArgsPolicy, []string{"/a", "/b"}},
		"umount relative":       {umountArgsPolicy, []string{"mnt/x"}},
		"probe wrong flag":      {probeArgsPolicy, []string{"-c", "/mnt/x"}},
		"probe one arg":         {probeArgsPolicy, []string{"/mnt/x"}},
		"probe relative":        {probeArgsPolicy, []string{"-f", "mnt/x"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if err := c.policy(c.args); err == nil {
				t.Fatalf("%s accepted by the whitelist", name)
			}
		})
	}
}

func TestCIFSPolicyRejectsSecretOptions(t *testing.T) {
	for _, opt := range []string{"pass=x", "cred=/tmp/creds", "ro,pass=x"} {
		args := []string{"-o", opt, "//srv/share", "/mnt/x"}
		if err := cifsMountArgsPolicy(args); err == nil {
			t.Fatalf("secret option %q passed the cifs whitelist", opt)
		}
	}
}

func TestBuildersAreClassBound(t *testing.T) {
	if _, err := NFSMountArgs(cifsIntent()); err == nil {
		t.Fatal("nfs builder must refuse a cifs intent")
	}
	if _, err := CIFSMountArgs(nfsIntent()); err == nil {
		t.Fatal("cifs builder must refuse an nfs intent")
	}
}

// TestBuilderRefusalsAreTypedSchemaInvalid:意图错配的 builder 拒绝按
// 注释折成 typed SCHEMA_INVALID(errsSchema 的契约),不是裸 fmt.Errorf
// 让消费方再包成 INTERNAL。
func TestBuilderRefusalsAreTypedSchemaInvalid(t *testing.T) {
	if _, err := NFSMountArgs(cifsIntent()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nfs builder refusal = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := CIFSMountArgs(nfsIntent()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("cifs builder refusal = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestCheckClassShapeHolds(t *testing.T) {
	// 装配期自检:builder 的规范输出必须过自己类的 argv 白名单;违例
	// panic。工具在位的宿主上这里全绿;缺工具的类被跳过。
	CheckClassShape()
}
