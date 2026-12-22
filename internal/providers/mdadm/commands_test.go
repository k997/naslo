package mdadm

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

// argv 词形钉测(渲染与白名单镜像校验同形;词形出处见 commands.go 文件头
// 与 testdata/mdadm-effect-*.txt 实机钉死记录)。

func TestCreateArrayArgsRaid1(t *testing.T) {
	args, err := createArrayArgs("/dev/md0", "1", []string{
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1",
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2",
	})
	if err != nil {
		t.Fatalf("createArrayArgs: %v", err)
	}
	want := []string{
		"--create", "/dev/md0", "--run", "--metadata", "1.2",
		"--level", "1", "--raid-devices", "2",
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1",
		"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2",
	}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("raid1 argv = %q, want %q (raid1 carries no chunk)", args, want)
	}
	if err := validateCreateArgs(args); err != nil {
		t.Fatalf("validateCreateArgs rejected its own renderer output: %v", err)
	}
}

func TestCreateArrayArgsRaid0CarriesChunk(t *testing.T) {
	args, err := createArrayArgs("/dev/md1", "0", []string{
		"/dev/disk/by-id/a", "/dev/disk/by-id/b",
	})
	if err != nil {
		t.Fatalf("createArrayArgs: %v", err)
	}
	if strings.Join(args[9:11], " ") != "--chunk 512" {
		t.Fatalf("raid0 argv missing pinned --chunk 512: %q", args)
	}
	if err := validateCreateArgs(args); err != nil {
		t.Fatalf("validateCreateArgs rejected its own renderer output: %v", err)
	}
}

func TestCreateArrayArgsRefusals(t *testing.T) {
	good := []string{"/dev/disk/by-id/a", "/dev/disk/by-id/b"}
	cases := []struct {
		name  string
		node  string
		level string
		mem   []string
	}{
		{"non-by-id member", "/dev/md0", "1", []string{"/dev/sda", "/dev/sdb"}},
		{"loop member (容器腿词形不入产品词表)", "/dev/md0", "1", []string{"/dev/loop0", "/dev/loop1"}},
		{"duplicate members", "/dev/md0", "1", []string{"/dev/disk/by-id/a", "/dev/disk/by-id/a"}},
		{"bad node word", "/dev/md/0", "1", good},
		{"level word outside vocabulary", "/dev/md0", "3", good},
		{"single member", "/dev/md0", "1", []string{"/dev/disk/by-id/a"}},
	}
	for _, tc := range cases {
		if _, err := createArrayArgs(tc.node, tc.level, tc.mem); err == nil {
			t.Fatalf("%s: createArrayArgs accepted", tc.name)
		}
	}
}

func TestValidateCreateArgsForceFlagHasNoPath(t *testing.T) {
	// 零强制旗标渲染路径:-f/--force 无论拼在哪里都被白名单拒绝。
	if err := validateCreateArgs([]string{
		"--create", "/dev/md0", "--run", "--metadata", "1.2",
		"--level", "1", "--raid-devices", "2", "--force",
		"/dev/disk/by-id/a", "/dev/disk/by-id/b",
	}); err == nil {
		t.Fatal("validateCreateArgs accepted a --force form")
	}
	if err := validateCreateArgs([]string{
		"--create", "/dev/md0", "--force", "--run", "--metadata", "1.2",
		"--level", "1", "--raid-devices", "2",
		"/dev/disk/by-id/a", "/dev/disk/by-id/b",
	}); err == nil {
		t.Fatal("validateCreateArgs accepted a misplaced --force form")
	}
}

func TestAssembleArrayArgs(t *testing.T) {
	args, err := assembleArrayArgs("/dev/md2", []string{
		"/dev/disk/by-id/a", "/dev/disk/by-id/b", "/dev/disk/by-id/c",
	})
	if err != nil {
		t.Fatalf("assembleArrayArgs: %v", err)
	}
	want := "--assemble /dev/md2 --run /dev/disk/by-id/a /dev/disk/by-id/b /dev/disk/by-id/c"
	if strings.Join(args, " ") != want {
		t.Fatalf("assemble argv = %q, want %q", args, want)
	}
	if err := validateAssembleArgs(args); err != nil {
		t.Fatalf("validateAssembleArgs rejected its own renderer output: %v", err)
	}
	if err := validateAssembleArgs([]string{"--assemble", "/dev/md2", "--run", "/dev/sda"}); err == nil {
		t.Fatal("validateAssembleArgs accepted a non-by-id member")
	}
}

func TestMemberVerbArgs(t *testing.T) {
	args, err := memberVerbArgs("/dev/md0", "add", "/dev/disk/by-id/spare")
	if err != nil {
		t.Fatalf("memberVerbArgs: %v", err)
	}
	if strings.Join(args, " ") != "/dev/md0 --add /dev/disk/by-id/spare" {
		t.Fatalf("member verb argv = %q", args)
	}
	if err := validateMemberVerbArgs("add")(args); err != nil {
		t.Fatalf("policy rejected its own renderer output: %v", err)
	}
	if err := validateMemberVerbArgs("add")([]string{"/dev/md0", "--fail", "/dev/disk/by-id/spare"}); err == nil {
		t.Fatal("add policy accepted a --fail verb form")
	}
}

func TestValidArrayNode(t *testing.T) {
	for good := range map[string]bool{"/dev/md0": true, "/dev/md12": true, "/dev/md255": true} {
		if !validArrayNode(good) {
			t.Fatalf("validArrayNode(%q) = false", good)
		}
	}
	for _, bad := range []string{"/dev/md", "/dev/md/0", "/dev/md0p1", "/dev/mdX", "/dev/md99999", "/dev/sda"} {
		if validArrayNode(bad) {
			t.Fatalf("validArrayNode(%q) = true", bad)
		}
	}
}

func TestRegisterClasses(t *testing.T) {
	// 注册幂等:包 init 已按 DefaultTools 注册(宿主在册),再次注册
	// 返回空且不重复;全类经 Lookup 可达。工具缺席 = 诚实缺席(注册
	// 返回空,类不进注册表——由 mergerfs 包的同构钉测覆盖路径形态)。
	registered := RegisterClasses(Tools{MDadm: "/usr/sbin/mdadm"})
	for _, name := range registered {
		if _, ok := executil.Lookup(name); !ok {
			t.Fatalf("RegisterClasses returned %q but the registry does not carry it", name)
		}
	}
	// CancelSafe 契约:只读检视类 true,效应类 false(命令面钉死)。
	for name, cancelSafe := range map[string]bool{
		ClassDetailRead: true, ClassExamineRead: true,
		ClassCreate: false, ClassAssemble: false, ClassStop: false,
		ClassMemberFail:   false,
		ClassMemberRemove: false, ClassMemberAdd: false,
	} {
		cls, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %q not in registry", name)
		}
		if cls.CancelSafe != cancelSafe {
			t.Fatalf("class %q CancelSafe = %v, want %v", name, cls.CancelSafe, cancelSafe)
		}
	}
	if empty := RegisterClasses(Tools{}); len(empty) != 0 {
		t.Fatalf("tool-absent registration returned %v, want empty", empty)
	}
	if _, ok := executil.Lookup("mdadm.grow.array"); ok {
		t.Fatal("mdadm grow class is registered without a safe capacity/backup-file contract")
	}
}

// TestClassBudgetMirrorsRegisteredSpecs 钉预算单源(naslo-0o2m):类预算表
// 与 executil 注册的同一批类规格一致——跨进程装配的通道侧按 ClassBudget
// 给投递呼叫定预算,漂移即通道预算与执行端超时失配。
func TestClassBudgetMirrorsRegisteredSpecs(t *testing.T) {
	RegisterClasses(DefaultTools())
	for _, name := range []string{ClassDetailRead, ClassExamineRead, ClassCreate, ClassAssemble, ClassStop} {
		budget, ok := ClassBudget(name)
		if !ok {
			t.Fatalf("class %q carries no budget", name)
		}
		cls, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %q not in registry", name)
		}
		if budget != cls.Timeout {
			t.Fatalf("class %q budget %v != registered timeout %v", name, budget, cls.Timeout)
		}
	}
	if _, ok := ClassBudget("mdadm.not.a.class"); ok {
		t.Fatal("out-of-vocabulary class carries a budget; ClassBudget must refuse")
	}
}
