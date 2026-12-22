package restic

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

// TestArgvPoliciesPinTheShape: the argv whitelist refuses everything
// outside the pinned shape (纯逻辑腿,真二进制无关——N-0568 族)。
func TestArgvPoliciesPinTheShape(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct {
		name  string
		args  []string
		valid bool
	}{
		{"version exact", []string{"version"}, true},
		{"version with flag", []string{"version", "--json"}, false},
		{"version bare", []string{}, false},

		{"init canonical", []string{"--repo", "/srv/repo", "init", "--json"}, true},
		{"init no json", []string{"--repo", "/srv/repo", "init"}, false},
		{"init no repo", []string{"init", "--json"}, false},
		{"init relative repo", []string{"--repo", "srv/repo", "init", "--json"}, false},
		{"init flag-shaped repo", []string{"--repo", "-x", "init", "--json"}, false},

		{"backup canonical", []string{"--repo", "/srv/repo", "backup", "--json",
			"--tag", "naslo:point:u1", "--tag", "naslo:host:nas1", "/srv/src"}, true},
		{"backup cache-dir + option", []string{"-o", "sftp.command=ssh -F '/c' 'h' -s sftp",
			"--cache-dir", "/var/cache/restic", "--repo", "/srv/repo", "backup", "--json", "/srv/src"}, true},
		{"backup relative source", []string{"--repo", "/srv/repo", "backup", "--json", "src"}, false},
		{"backup flag-shaped source", []string{"--repo", "/srv/repo", "backup", "--json", "-x"}, false},
		{"backup empty tag", []string{"--repo", "/srv/repo", "backup", "--json", "--tag", "", "/s"}, false},
		{"backup spaced tag", []string{"--repo", "/srv/repo", "backup", "--json", "--tag", "a b", "/s"}, false},
		{"backup flag-shaped tag", []string{"--repo", "/srv/repo", "backup", "--json", "--tag", "-x", "/s"}, false},
		{"backup missing source", []string{"--repo", "/srv/repo", "backup", "--json"}, false},
		{"backup trailing junk", []string{"--repo", "/srv/repo", "backup", "--json", "/s", "junk"}, false},
		{"backup before repo", []string{"backup", "--json", "--repo", "/srv/repo", "/s"}, false},

		{"snapshots canonical", []string{"--repo", "/srv/repo", "snapshots", "--json"}, true},
		{"snapshots tagged", []string{"--repo", "/srv/repo", "snapshots", "--json", "--tag", "naslo:point:u1"}, true},
		{"snapshots no json", []string{"--repo", "/srv/repo", "snapshots"}, false},

		{"ls canonical", []string{"--repo", "/srv/repo", "ls", "--json", id}, true},
		{"ls prefix id", []string{"--repo", "/srv/repo", "ls", "--json", "abc123"}, false},
		{"ls uppercase id", []string{"--repo", "/srv/repo", "ls", "--json", strings.ToUpper(id)}, false},

		{"cat config", []string{"--repo", "/srv/repo", "cat", "config"}, true},
		{"cat config reordered", []string{"--repo", "/srv/repo", "config", "cat"}, false},

		{"restore canonical", []string{"--repo", "/srv/repo", "restore", id,
			"--target", "/srv/target", "--include", "/srv/src/a.txt", "--json"}, true},
		{"restore relative target", []string{"--repo", "/srv/repo", "restore", id,
			"--target", "target", "--json"}, false},
		{"restore no json", []string{"--repo", "/srv/repo", "restore", id, "--target", "/t"}, false},
		{"restore flag target", []string{"--repo", "/srv/repo", "restore", id, "--target", "-x", "--json"}, false},

		{"dump canonical", []string{"--repo", "/srv/repo", "dump", "--archive", "tar", id, "/srv/src"}, true},
		{"dump non-tar archive", []string{"--repo", "/srv/repo", "dump", "--archive", "zip", id, "/srv/src"}, false},
		{"dump prefix id", []string{"--repo", "/srv/repo", "dump", "--archive", "tar", "abc", "/srv/src"}, false},

		{"forget canonical", []string{"--repo", "/srv/repo", "forget", id}, true},
		{"forget many", []string{"--repo", "/srv/repo", "forget", id, id}, true},
		{"forget empty selection", []string{"--repo", "/srv/repo", "forget"}, false},
		{"forget prefix id", []string{"--repo", "/srv/repo", "forget", "abc"}, false},
		{"forget policy flags", []string{"--repo", "/srv/repo", "forget", "--keep-daily", "7"}, false},

		{"prune canonical", []string{"--repo", "/srv/repo", "prune"}, true},
		{"prune with flags", []string{"--repo", "/srv/repo", "prune", "--read-data"}, false},

		{"check canonical", []string{"--repo", "/srv/repo", "check", "--json"}, true},
		{"check read-data", []string{"--repo", "/srv/repo", "check", "--json", "--read-data"}, true},
		{"check repair", []string{"--repo", "/srv/repo", "check", "--json", "--read-data", "--check-unused"}, false},

		{"check option missing value", []string{"-o", "--repo", "/srv/repo", "check", "--json"}, false},
		{"check option not key=value", []string{"-o", "notaoption", "--repo", "/srv/repo", "check", "--json"}, false},
		{"check cache-dir relative", []string{"--cache-dir", "cache", "--repo", "/srv/repo", "check", "--json"}, false},
		{"snapshots sftp location", []string{"-o", "sftp.command=ssh -F '/c' 'h' -s sftp",
			"--repo", "sftp:user@host.example:/" + "srv/repo", "snapshots", "--json"}, true},
	}
	policies := map[string]executil.ArgvPolicy{
		"version":   executil.ExactArgs("version"),
		"init":      classSpecs("/bin/true")[indexOf(ClassInit)].Args,
		"backup":    classSpecs("/bin/true")[indexOf(ClassBackup)].Args,
		"snapshots": classSpecs("/bin/true")[indexOf(ClassSnapshots)].Args,
		"ls":        classSpecs("/bin/true")[indexOf(ClassLs)].Args,
		"cat":       classSpecs("/bin/true")[indexOf(ClassCatConfig)].Args,
		"restore":   classSpecs("/bin/true")[indexOf(ClassRestore)].Args,
		"dump":      classSpecs("/bin/true")[indexOf(ClassDump)].Args,
		"forget":    classSpecs("/bin/true")[indexOf(ClassForget)].Args,
		"prune":     classSpecs("/bin/true")[indexOf(ClassPrune)].Args,
		"check":     classSpecs("/bin/true")[indexOf(ClassCheck)].Args,
	}
	for _, tc := range cases {
		p, ok := policies[tc.name[:strings.Index(tc.name, " ")]]
		if !ok {
			t.Fatalf("case %q maps to no policy", tc.name)
		}
		err := p(tc.args)
		if tc.valid && err != nil {
			t.Errorf("canonical argv %q must pass: %v", tc.args, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("argv %q must be refused", tc.args)
		}
	}
}

// TestRegisterClassesRefusesBinMismatch 钉住 naslo-d1a 项9:同类名、不同
// bin 的重复注册必须 panic,不得静默沿用旧 bin——init() 的 PATH 解析与
// 装配侧显式注册两条姿势并存时,静默沿用会让注册表实际指向哪个二进制
// 无从知晓(实机行为差异钉死纪律的注册表面)。选 panic 不选 typed 拒绝:
// 调用面在 init()/TestMain,错误返回无从上浮;与 executil.Register、
// CheckClassShape 的装配期 panic 姿势同规(装配错误第一次测试运行即暴露)。
func TestRegisterClassesRefusesBinMismatch(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	// 幂等半环:同一 bin 的重登记是无操作(不 panic、不换 bin)。
	RegisterClasses(resticBin)
	defer func() {
		if recover() == nil {
			t.Fatal("RegisterClasses with the same class names and a different bin must panic, not silently keep the old registration")
		}
	}()
	RegisterClasses("/naslo-restic-mismatch-probe")
}

func indexOf(class string) int {
	for i, c := range classSpecs("/bin/true") {
		if c.Name == class {
			return i
		}
	}
	panic("classSpecs lost a class: " + class)
}

// TestBuildersSatisfyTheirPolicies: every argv builder's canonical
// output passes its own class's pinned whitelist (the builder/policy
// dual-pin, mirroring CheckClassShape for the registered registry).
func TestBuildersSatisfyTheirPolicies(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	CheckClassShape(resticBin)
}

// TestPasswordNeverReachesArgv (canary): the repository password value
// appears in NO argv element of ANY builder — argv is world-readable in
// /proc/<pid>/cmdline, so the password crosses ONLY the env whitelist.
func TestPasswordNeverReachesArgv(t *testing.T) {
	const pw = "CANARY-SECRET-9x7q"
	r, err := New(Config{Location: "/srv/repo", Password: pw, CacheDir: "/srv/cache"})
	if err != nil {
		t.Fatal(err)
	}
	if r.cfg.Password != pw {
		t.Fatal("config password wiring lost")
	}
	argvs := [][]string{
		VersionArgs(),
		InitArgs("/srv/repo", "/srv/cache"),
		BackupArgs("/srv/repo", "/srv/cache", []string{"naslo:point:u1"}, "/srv/src"),
		SnapshotsArgs("/srv/repo", "/srv/cache", []string{"naslo:point:u1"}),
		LsArgs("/srv/repo", "", fullID('a')),
		CatConfigArgs("/srv/repo", "/srv/cache"),
		RestoreArgs("/srv/repo", "", fullID('b'), "/srv/target", []string{"/srv/src/a.txt"}),
		DumpArgs("/srv/repo", "", fullID('b'), "/srv/src/a.txt"),
		ForgetArgs("/srv/repo", "", []string{fullID('c')}),
		PruneArgs("/srv/repo", ""),
		CheckArgs("/srv/repo", "", true),
	}
	for i, argv := range argvs {
		for _, el := range argv {
			if strings.Contains(el, pw) {
				t.Fatalf("builder %d leaks the password into argv element %q", i, el)
			}
		}
	}
}

// TestEnvWhitelistCarriesPasswordOnly: the provider's env face is the
// single whitelisted key RESTIC_PASSWORD, and the REAL child sees the
// password via env while host-process variables (the canary) never
// cross (旧仓 NX-0355 最小显式环境 + 注入腿).
func TestEnvWhitelistCarriesPasswordOnly(t *testing.T) {
	t.Setenv("RESTIC_HOST_CANARY", "must-not-inherit")
	t.Setenv("HOME", "/home/naslo-fixture")
	t.Setenv("PATH", "/usr/bin:/bin")
	res, err := executil.Run(t.Context(), "test.restic-env", nil,
		[]string{envPasswordKey + "=pw-via-env"})
	if err != nil {
		t.Fatal(err)
	}
	child := map[string]string{}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k != "" {
			child[k] = v
		}
	}
	if child[envPasswordKey] != "pw-via-env" {
		t.Fatalf("RESTIC_PASSWORD must cross via the env whitelist, child env: %v", child)
	}
	if _, leaked := child["RESTIC_HOST_CANARY"]; leaked {
		t.Fatal("host-process canary variable leaked into the certified child")
	}
	// naslo-a6ah: the base env is pinned — PATH/HOME are exactly the
	// controlled constants, whatever the parent process carries.
	if child["PATH"] != executil.DefaultChildPATH {
		t.Fatalf("child PATH must be the pinned DefaultChildPATH: %v", child)
	}
	if child["HOME"] != executil.ChildHOME() {
		t.Fatalf("child HOME must be the process-pinned value: %v", child)
	}
	// An env key outside the whitelist is refused pre-spawn.
	if _, err := executil.Run(t.Context(), "test.restic-env", nil,
		[]string{"SOME_SECRET=value"}); err == nil {
		t.Fatal("unwhitelisted env key must be refused")
	}
}

// TestClassEnvKeysDeclarePassword: the registered restic classes carry
// RESTIC_PASSWORD in their env whitelist (the registration contract).
func TestClassEnvKeysDeclarePassword(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	for _, name := range []string{ClassInit, ClassBackup, ClassSnapshots, ClassLs,
		ClassCatConfig, ClassRestore, ClassDump, ClassForget, ClassPrune, ClassCheck} {
		c, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %q is not registered", name)
		}
		found := false
		for _, k := range c.EnvKeys {
			if k == envPasswordKey {
				found = true
			}
		}
		if !found {
			t.Fatalf("class %q must whitelist %s, got %v", name, envPasswordKey, c.EnvKeys)
		}
		if c.Bin != resticBin {
			t.Fatalf("class %q pinned bin %q, want %q", name, c.Bin, resticBin)
		}
	}
}

// fullID builds a deterministic 64-hex id from a seed byte.
func fullID(seed byte) string {
	b := []byte{}
	for i := 0; i < 32; i++ {
		b = append(b, seed, seed)
	}
	const hexDigits = "0123456789abcdef"
	s := make([]byte, 64)
	for i, v := range b {
		s[i] = hexDigits[v%16]
	}
	return string(s)
}
