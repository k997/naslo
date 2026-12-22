package zfs

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

// argv 负空间钉测:白名单外的旗标与拓扑在 spawn 之前 typed 拒绝——
// -a、-F 及一切回卷/强制/递归形态没有渲染路径;词表外组词(裸多盘条带/
// raidz/raidz3/draid/spare/log/cache)两道闸(构建器 + argv 策略)都拒。

func byID(n int) string {
	return "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK" + string(rune('0'+n))
}

func TestNameGrammar(t *testing.T) {
	good := []string{"tank", "tank/leaf0", "pool-1/x_y.z:9", "a/b/c"}
	for _, n := range good {
		if !validZFSName(n) {
			t.Fatalf("validZFSName(%q) = false; want true", n)
		}
	}
	bad := []string{"", "-lead", "a//b", "a/../b", "./x", "a b", "sp ace", strings.Repeat("x", 129)}
	for _, n := range bad {
		if validZFSName(n) {
			t.Fatalf("validZFSName(%q) = true; want false", n)
		}
	}
}

func TestSnapshotTargetGrammar(t *testing.T) {
	if !validSnapshotTarget("tank/leaf0@bak1") {
		t.Fatal("valid snapshot target refused")
	}
	for _, s := range []string{"tank@/abs", "tank@", "@snap", "tank/a@b@c", "tank/leaf@ "} {
		if validSnapshotTarget(s) {
			t.Fatalf("validSnapshotTarget(%q) = true; want false", s)
		}
	}
}

func TestMemberPathAndImportNode(t *testing.T) {
	if !validMemberPath(byID(1)) || !validMemberPath("/dev/disk/by-path/pci-0000:00:17.0") {
		t.Fatal("stable member identity refused")
	}
	for _, p := range []string{"/dev/sda", "sda", "/dev/disk/by-id/ with space", ""} {
		if validMemberPath(p) {
			t.Fatalf("validMemberPath(%q) = true; want false", p)
		}
	}
	// 整盘 → 标签分区节点;已带 -part 的原样。
	if got := importMemberNode(byID(1)); got != byID(1)+"-part1" {
		t.Fatalf("importMemberNode(whole disk) = %q", got)
	}
	if got := importMemberNode(byID(1) + "-part1"); got != byID(1)+"-part1" {
		t.Fatalf("importMemberNode(partitioned) = %q", got)
	}
}

func TestQuotaValueGrammar(t *testing.T) {
	for _, v := range []string{"1", "1073741824", "none"} {
		if !validQuotaValue(v) {
			t.Fatalf("validQuotaValue(%q) = false; want true", v)
		}
	}
	for _, v := range []string{"", "0", "-5", "10G", "0x10", "1 2"} {
		if validQuotaValue(v) {
			t.Fatalf("validQuotaValue(%q) = true; want false", v)
		}
	}
}

func TestPoolCreateArgsSingleAndWhitelist(t *testing.T) {
	args, err := poolCreateArgs("tank", "/var/lib/nasd/zfs/cachefile", []string{byID(1)})
	if err != nil {
		t.Fatalf("poolCreateArgs: %v", err)
	}
	want := []string{"create", "-o", "autoexpand=off", "-o", "autoreplace=off", "-o", "autotrim=off",
		"-o", "cachefile=/var/lib/nasd/zfs/cachefile",
		"-O", "canmount=off", "-O", "mountpoint=none", "tank", byID(1)}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("create argv = %v; want %v", args, want)
	}
	// 无 cachefile = 拒绝(系统全局缓存永不接收受管池)。
	if _, err := poolCreateArgs("tank", "", []string{byID(1)}); err == nil {
		t.Fatal("create without controlled cachefile must refuse")
	}
	if _, err := poolCreateArgs("tank", "/var/lib/nasd/zfs/cachefile", []string{"/dev/sda"}); err == nil {
		t.Fatal("create with a bare /dev/sdX member must refuse (一切盘引用用 by-id)")
	}
}

func TestPoolCreateLayoutArgs(t *testing.T) {
	args, err := poolCreateLayoutArgs("tank", "/var/lib/nasd/zfs/cachefile", "mirror", []string{byID(1), byID(2)})
	if err != nil {
		t.Fatalf("mirror create: %v", err)
	}
	if args[13] != "tank" || args[14] != "mirror" || len(args) != 17 {
		t.Fatalf("mirror create argv tail = %v", args[13:])
	}
	// 拓扑白名单:成员数下界与组词封闭。
	if _, err := poolCreateLayoutArgs("tank", "/var/lib/nasd/zfs/cachefile", "mirror", []string{byID(1)}); err == nil {
		t.Fatal("one-member mirror must refuse")
	}
	if _, err := poolCreateLayoutArgs("tank", "/var/lib/nasd/zfs/cachefile", "raidz1", []string{byID(1), byID(2), byID(3)}); err == nil {
		t.Fatal("raidz1 must refuse (outside the admitted whitelist)")
	}
	if _, err := poolCreateLayoutArgs("tank", "/var/lib/nasd/zfs/cachefile", "raidz2", []string{byID(1), byID(2), byID(3)}); err == nil {
		t.Fatal("three-member raidz2 must refuse")
	}
}

func TestPoolImportArgsNoAllNoRewind(t *testing.T) {
	args, err := poolImportArgs("tank", "/var/lib/nasd/zfs/cachefile", []string{byID(1), byID(2)})
	if err != nil {
		t.Fatalf("poolImportArgs: %v", err)
	}
	want := []string{"import", "-N", "-o", "cachefile=/var/lib/nasd/zfs/cachefile",
		"-d", byID(1) + "-part1", "-d", byID(2) + "-part1", "tank"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("import argv = %v; want %v (the -N no-mount fence and the -part1 label nodes are the contract)", args, want)
	}
	for _, banned := range []string{"-a", "-f", "-F", "-X", "-m", "-s"} {
		for _, a := range args {
			if a == banned {
				t.Fatalf("import argv renders banned flag %q: %v", banned, args)
			}
		}
	}
	if _, err := poolImportArgs("tank", "/var/lib/nasd/zfs/cachefile", nil); err == nil {
		t.Fatal("import without the device allowlist must refuse (never -a)")
	}
}

// TestPoolCreateArgvPolicyShortArgvRefusesNotPanics 钉策略闸自身的健壮
// 性(naslo-ppcm):纯策略直呼(不经注册表、不依赖 zpool 二进制在 PATH
// ——工具缺席环境照测,补齐 TestClassArgvPolicies 的 skip 空窗),空/短
// argv 一律 typed 拒绝、绝不越界 panic——修前循环直取 args[i],短于固定
// 前缀即 index-out-of-range。完整合法 argv 照放(不因前置过拒)。
func TestPoolCreateArgvPolicyShortArgvRefusesNotPanics(t *testing.T) {
	short := [][]string{
		nil,
		{},
		{"create"},
		{"create", "-o"},
		{"create", "-o", "autoexpand=off"},
		{"create", "-o", "autoexpand=off", "-o", "autoreplace=off", "-o", "autotrim=off"}, // 恰缺 cachefile 起
	}
	for _, argv := range short {
		if err := poolCreateArgvPolicy(argv); err == nil {
			t.Fatalf("short create argv %q must be refused, got nil", argv)
		}
	}
	// 首词漂移的足长 argv:拒绝且错误信息不再切片越界。
	drifted := []string{"destroy", "-o", "autoexpand=off", "-o", "autoreplace=off",
		"-o", "autotrim=off", "-o", "cachefile=/var/lib/nasd/zfs/cachefile",
		"-O", "canmount=off", "-O", "mountpoint=none", "tank", byID(1)}
	if err := poolCreateArgvPolicy(drifted); err == nil {
		t.Fatal("drifted create argv must be refused")
	}
	// 完整单盘 argv照放:前置检查不引入过拒。
	good := []string{"create", "-o", "autoexpand=off", "-o", "autoreplace=off", "-o", "autotrim=off",
		"-o", "cachefile=/var/lib/nasd/zfs/cachefile",
		"-O", "canmount=off", "-O", "mountpoint=none", "tank", byID(1)}
	if err := poolCreateArgvPolicy(good); err != nil {
		t.Fatalf("well-formed create argv refused: %v", err)
	}
}

// TestClassArgvPolicies 是命令类 argv 策略的负空间钉测:注册表形态下
// (fixture 路径),白名单外的 argv 在 spawn 之前被策略 typed 拒绝。
func TestClassArgvPolicies(t *testing.T) {
	t.Run("import policy refuses -a and rewind flags structurally", func(t *testing.T) {
		cls, ok := executil.Lookup(ClassPoolImport)
		if !ok {
			t.Skip("zpool not on PATH; class not registered in this environment")
		}
		banned := [][]string{
			{"import", "-a"},
			{"import", "-F", "-N"},
			{"import", "-f", "-N"},
			{"import", "-N", "-o", "cachefile=/tmp/x"},
			{"import", "-N", "-o", "cachefile=/tmp/x", "-d", "/dev/sda", "tank"},
			{"import", "-N", "-o", "cachefile=/tmp/x", "-d", byID(1) + "-part1", "-d", byID(1) + "-part1", "tank"},
			{"import", "-N", "-o", "cachefile=/tmp/x", "-d", byID(1) + "-part1", "tank", "extra"},
		}
		for _, argv := range banned {
			if err := cls.Args(argv); err == nil {
				t.Fatalf("import policy accepted %v", argv)
			}
		}
		good := []string{"import", "-N", "-o", "cachefile=/var/lib/nasd/zfs/cachefile",
			"-d", byID(1) + "-part1", "tank"}
		if err := cls.Args(good); err != nil {
			t.Fatalf("import policy refused %v: %v", good, err)
		}
	})
	t.Run("create policy refuses whitelist-external topologies", func(t *testing.T) {
		cls, ok := executil.Lookup(ClassPoolCreate)
		if !ok {
			t.Skip("zpool not on PATH; class not registered in this environment")
		}
		knob := func(spec ...string) []string {
			out := []string{"create", "-o", "autoexpand=off", "-o", "autoreplace=off", "-o", "autotrim=off",
				"-o", "cachefile=/var/lib/nasd/zfs/cachefile", "-O", "canmount=off", "-O", "mountpoint=none", "tank"}
			return append(out, spec...)
		}
		banned := [][]string{
			knob(byID(1), byID(2)),          // 裸多盘 = 内核默认条带(白名单外)
			knob("raidz", byID(1), byID(2)), // raidz1 词表外
			knob("raidz3", byID(1), byID(2), byID(3), byID(4)),
			knob("draid", byID(1), byID(2), byID(3), byID(4)),
			knob("mirror", byID(1)),
			knob("raidz2", byID(1), byID(2), byID(3)),
			{"create", "-f", "-o", "autoexpand=off", "-o", "autoreplace=off", "-o", "autotrim=off",
				"-o", "cachefile=/var/lib/nasd/zfs/cachefile", "-O", "canmount=off", "-O", "mountpoint=none", "tank", byID(1)},
		}
		for _, argv := range banned {
			if err := cls.Args(argv); err == nil {
				t.Fatalf("create policy accepted %v", argv)
			}
		}
		if err := cls.Args(knob(byID(1))); err != nil {
			t.Fatalf("single-disk create refused: %v", err)
		}
		if err := cls.Args(knob("mirror", byID(1), byID(2))); err != nil {
			t.Fatalf("mirror create refused: %v", err)
		}
	})
	t.Run("mutation classes are not cancel-safe", func(t *testing.T) {
		for _, name := range []string{ClassPoolCreate, ClassPoolImport, ClassPoolDestroy,
			ClassScrubStart, ClassScrubStop, ClassDatasetCreate, ClassQuotaSet} {
			cls, ok := executil.Lookup(name)
			if !ok {
				t.Skipf("%s not registered in this environment", name)
			}
			if cls.CancelSafe {
				t.Fatalf("%s must keep the mutation kill posture (CancelSafe=false)", name)
			}
		}
		reads := []string{ClassPoolStatus, ClassPoolGet, ClassPoolList, ClassDatasetGet, ClassDatasetList}
		for _, name := range reads {
			cls, ok := executil.Lookup(name)
			if !ok {
				t.Skipf("%s not registered in this environment", name)
			}
			if !cls.CancelSafe {
				t.Fatalf("%s is a pure read and must be cancel-safe", name)
			}
		}
	})
}
