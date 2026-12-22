package pkgmgr

// 命令类钉测:builder 的 argv 形状逐类黄金钉死;policy 拒绝一切越形
// (flag 形名字、空名、超量、尾随参数);类名派生与常量互钉;注册幂等。
// TestMain 保证十二个类在测试注册表里全部存在(真机 bin 或 fake 绝对路径),
// 所以 policy 全部经 executil.Lookup(class).Args 真面校验。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func TestValidatePackageName(t *testing.T) {
	good := []string{"a", "ffmpeg", "glibc", "libstdc++6", "g++", "python3-pip", "7zip", "lib.X.Y-1_2+z"}
	for _, n := range good {
		if err := ValidatePackageName(n); err != nil {
			t.Errorf("ValidatePackageName(%q) = %v, want nil", n, err)
		}
	}
	bad := []string{
		"",                       // empty
		"-flag-shaped",           // reads as a flag
		"pkg with space",         // whitespace is never a name byte
		"pkg\n",                  // newline
		"1.0~bpo",                // '~' is a version rune, never a name rune
		"pkg;rm",                 // shell metacharacter
		strings.Repeat("a", 129), // over the 128-byte budget
	}
	for _, n := range bad {
		if err := ValidatePackageName(n); err == nil {
			t.Errorf("ValidatePackageName(%q) = nil, want refusal", n)
		}
	}
}

// TestClassNamesDerived pins the class-name derivation against the declared
// constants (a rename here or there must fail loudly, not silently split).
func TestClassNamesDerived(t *testing.T) {
	for _, f := range familyOrder {
		var p, q, i string
		switch f {
		case Apt:
			p, q, i = ClassAptProbe, ClassAptQuery, ClassAptInstall
		case Dnf:
			p, q, i = ClassDnfProbe, ClassDnfQuery, ClassDnfInstall
		case Pacman:
			p, q, i = ClassPacmanProbe, ClassPacmanQuery, ClassPacmanInstall
		case Zypper:
			p, q, i = ClassZypProbe, ClassZypQuery, ClassZypInstall
		}
		if got := probeClass(f); got != p {
			t.Errorf("probeClass(%s) = %q, want %q", f, got, p)
		}
		if got := queryClass(f); got != q {
			t.Errorf("queryClass(%s) = %q, want %q", f, got, q)
		}
		if got := installClass(f); got != i {
			t.Errorf("installClass(%s) = %q, want %q", f, got, i)
		}
		if _, ok := executil.Lookup(probeClass(f)); !ok {
			t.Errorf("class %q not registered (TestMain must register every family)", probeClass(f))
		}
		if _, ok := executil.Lookup(queryClass(f)); !ok {
			t.Errorf("class %q not registered (TestMain must register every family)", queryClass(f))
		}
		if _, ok := executil.Lookup(installClass(f)); !ok {
			t.Errorf("class %q not registered (TestMain must register every family)", installClass(f))
		}
	}
}

// TestProbeArgs pins the one invocation all four CLIs share.
func TestProbeArgs(t *testing.T) {
	for _, f := range familyOrder {
		argv, err := ProbeArgs(f)
		if err != nil {
			t.Fatalf("ProbeArgs(%s): %v", f, err)
		}
		if len(argv) != 1 || argv[0] != "--version" {
			t.Errorf("ProbeArgs(%s) = %q, want [\"--version\"]", f, argv)
		}
	}
	if _, err := ProbeArgs(Family("emerge")); err == nil {
		t.Error("ProbeArgs(unknown family) must be refused")
	}
}

// TestQueryArgsGolden pins each family's is-installed argv verbatim.
func TestQueryArgsGolden(t *testing.T) {
	cases := map[Family][]string{
		Apt:    {"-W", "-f=${Status} ${Version}", "ffmpeg"},
		Dnf:    {"list", "installed", "ffmpeg"},
		Pacman: {"-Q", "ffmpeg"},
		Zypper: {"-q", "ffmpeg"},
	}
	for f, want := range cases {
		argv, err := QueryArgs(f, "ffmpeg")
		if err != nil {
			t.Fatalf("QueryArgs(%s): %v", f, err)
		}
		if len(argv) != len(want) {
			t.Fatalf("QueryArgs(%s) = %q, want %q", f, argv, want)
		}
		for i := range want {
			if argv[i] != want[i] {
				t.Fatalf("QueryArgs(%s) = %q, want %q", f, argv, want)
			}
		}
	}
	if _, err := QueryArgs(Apt, "-flag"); err == nil {
		t.Error("QueryArgs must refuse a flag-shaped name")
	}
}

// TestInstallArgsGolden pins each family's non-interactive install argv.
func TestInstallArgsGolden(t *testing.T) {
	cases := []struct {
		f     Family
		names []string
		want  []string
	}{
		{Apt, []string{"libc6", "libssl3"}, []string{"install", "-y", "libc6", "libssl3"}},
		{Dnf, []string{"glibc"}, []string{"install", "-y", "glibc"}},
		{Pacman, []string{"glibc"}, []string{"-S", "--noconfirm", "glibc"}},
		{Zypper, []string{"glibc"}, []string{"--non-interactive", "install", "--auto-agree-with-licenses", "glibc"}},
	}
	for _, tc := range cases {
		argv, err := InstallArgs(tc.f, tc.names)
		if err != nil {
			t.Fatalf("InstallArgs(%s): %v", tc.f, err)
		}
		if len(argv) != len(tc.want) {
			t.Fatalf("InstallArgs(%s) = %q, want %q", tc.f, argv, tc.want)
		}
		for i := range tc.want {
			if argv[i] != tc.want[i] {
				t.Fatalf("InstallArgs(%s) = %q, want %q", tc.f, argv, tc.want)
			}
		}
	}
	if _, err := InstallArgs(Apt, nil); err == nil {
		t.Error("InstallArgs must refuse an empty batch")
	}
	if _, err := InstallArgs(Dnf, []string{"glibc", "-flag"}); err == nil {
		t.Error("InstallArgs must refuse a flag-shaped name")
	}
}

// TestInstallClassPolicyRefusals drives every registered install class's own
// whitelist through the executil face (the pre-spawn refusal contract).
func TestInstallClassPolicyRefusals(t *testing.T) {
	prefix := map[Family][]string{
		Apt:    {"install", "-y"},
		Dnf:    {"install", "-y"},
		Pacman: {"-S", "--noconfirm"},
		Zypper: {"--non-interactive", "install", "--auto-agree-with-licenses"},
	}
	wrongPrefix := []string{"install", "--yes"} // some other family's shape
	for name, class := range map[Family]string{
		Apt:    ClassAptInstall,
		Dnf:    ClassDnfInstall,
		Pacman: ClassPacmanInstall,
		Zypper: ClassZypInstall,
	} {
		c, ok := executil.Lookup(class)
		if !ok {
			t.Fatalf("install class %q unregistered (TestMain must register every family)", class)
		}
		// The family's own canonical argv passes.
		argv, err := InstallArgs(name, []string{"glibc", "ffmpeg"})
		if err != nil {
			t.Fatalf("InstallArgs(%s): %v", name, err)
		}
		if err := c.Args(argv); err != nil {
			t.Errorf("class %s rejected its own builder output: %v", class, err)
		}
		// Every refusal shape is refused pre-spawn, with the family's OWN
		// prefix (so the refusal under test is the tail/shape, not the
		// prefix) plus one wrong-prefix case.
		pre := prefix[name]
		bad := map[string][]string{
			"missing name":  pre,
			"flag name":     append(append([]string(nil), pre...), "-y"),
			"spaced name":   append(append([]string(nil), pre...), "pkg space"),
			"empty name":    append(append([]string(nil), pre...), ""),
			"over budget":   append(append([]string(nil), pre...), ones(installMaxPkgs+1)...),
			"drifted shape": append(append([]string(nil), wrongPrefix...), "glibc"),
		}
		for what, args := range bad {
			if err := c.Args(args); err == nil {
				t.Errorf("class %s accepted %s argv %q", class, what, args)
			}
		}
	}
}

func ones(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "p" + string(rune('a'+i%26)) + string(rune('0'+i/26))
	}
	return out
}

// TestQueryClassPolicyRefusals pins the query classes' shapes.
func TestQueryClassPolicyRefusals(t *testing.T) {
	for _, tc := range []struct {
		class string
		good  []string
		bad   []string
	}{
		{ClassAptQuery, []string{"-W", "-f=${Status} ${Version}", "libc6"}, []string{"-W", "-f=x", "libc6"}},
		{ClassDnfQuery, []string{"list", "installed", "glibc"}, []string{"list", "available", "glibc"}},
		{ClassPacmanQuery, []string{"-Q", "glibc"}, []string{"-Qi", "glibc"}},
		{ClassZypQuery, []string{"-q", "glibc"}, []string{"-qa", "glibc"}},
	} {
		c, ok := executil.Lookup(tc.class)
		if !ok {
			t.Fatalf("class %q unregistered", tc.class)
		}
		if err := c.Args(tc.good); err != nil {
			t.Errorf("class %s rejected its own shape %q: %v", tc.class, tc.good, err)
		}
		if err := c.Args(tc.bad); err == nil {
			t.Errorf("class %s accepted drifted shape %q", tc.class, tc.bad)
		}
		if err := c.Args(append(tc.good, "extra")); err == nil {
			t.Errorf("class %s accepted trailing arguments", tc.class)
		}
		if err := c.Args(tc.good[:len(tc.good)-1]); err == nil {
			t.Errorf("class %s accepted a missing name slot", tc.class)
		}
	}
}

// TestProbeClassExact pins every probe class to exactly ["--version"].
func TestProbeClassExact(t *testing.T) {
	for _, f := range familyOrder {
		c, ok := executil.Lookup(probeClass(f))
		if !ok {
			t.Fatalf("probe class of %s unregistered", f)
		}
		if err := c.Args([]string{"--version"}); err != nil {
			t.Errorf("probe class of %s rejected [\"--version\"]: %v", f, err)
		}
		if err := c.Args([]string{"--version", "extra"}); err == nil {
			t.Errorf("probe class of %s accepted trailing arguments", f)
		}
		if err := c.Args([]string{"-V"}); err == nil {
			t.Errorf("probe class of %s accepted [-V] — the shape is [--version] only", f)
		}
	}
}

// TestRegisterClassesIdempotent: re-registration is a no-op returning no new
// names (the init/assembly coexistence contract).
func TestRegisterClassesIdempotent(t *testing.T) {
	again := RegisterClasses(DefaultBins())
	if len(again) != 0 {
		t.Errorf("re-registration must be a no-op, got newly registered %q", again)
	}
}

// TestConfirmationCodeDeclared pins the package's own wire vocabulary.
func TestConfirmationCodeDeclared(t *testing.T) {
	if got := CodeConfirmationRequired.HTTPStatus(); got != 409 {
		t.Errorf("PKG_CONFIRMATION_REQUIRED must map to 409, got %d", got)
	}
	if got := CodeConfirmationRequired.RetryClass(); got != errs.Blocked {
		t.Errorf("PKG_CONFIRMATION_REQUIRED must be BLOCKED (a user decision wakes it), got %s", got)
	}
}

// TestRealBinaryProbe is the real-binary leg: on a host with the tool, the
// probe class runs the actual --version and the parser reads the REAL
// output (lessons: 实机钉死). Skips where absent.
func TestRealBinaryProbe(t *testing.T) {
	for _, f := range familyOrder {
		f := f
		t.Run(string(f), func(t *testing.T) {
			needRealFamily(t, f)
			d := NewExecDriver(nil)
			probes := d.Probe(t.Context())
			var found *ProbeResult
			for i := range probes {
				if probes[i].Family == f {
					found = &probes[i]
				}
			}
			if found == nil || found.Status != ProbeAvailable || found.Version == "" {
				t.Fatalf("real %s probe = %+v, want available with a version", f, found)
			}
			if found.Bin != realBin(f) {
				t.Errorf("probe bin = %q, want the real resolved %q", found.Bin, realBin(f))
			}
		})
	}
}
