package helper

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// testExecutable pins the test binary itself as the "targetcli" stand-in: the
// family only needs an executable file to register; no test spawns it.
func testExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// newTargetcliRegistry builds a registry with the targetcli family registered
// against a temp configfs root and an executable stand-in for the pinned
// targetcli binary (the tests exercise the registered actions' gates, recipes
// and read-back, never the spawn of a real targetcli).
func newTargetcliRegistry(t *testing.T) (*Registry, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "iscsi"), 0o700); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	if _, err := registry.RegisterTargetcliFamily(TargetcliTools{
		ConfigFSRoot:    root,
		DeviceRoots:     []string{root},
		TargetcliTool:   testExecutable(t),
		PersistencePath: filepath.Join(root, "etc", "saveconfig.json"),
	}); err != nil {
		t.Fatal(err)
	}
	return registry, root
}

// seedTargetcliBackstore lays down one storage object exactly as the strace
// fixture (testdata/configfs-recipes-strace.txt, iblock section) leaves it.
func seedTargetcliBackstore(t *testing.T, root, plugin string, index int, name, udev string) string {
	t.Helper()
	hba := filepath.Join(root, "core", plugin+"_"+strconv.Itoa(index))
	bsDir := filepath.Join(hba, name)
	if err := os.MkdirAll(bsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bsDir, "udev_path"), []byte(udev), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bsDir, "enable"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	return bsDir
}

// seedTargetcliTarget lays down one target exactly as the strace fixture
// (testdata/configfs-recipes-strace.txt, target and lun sections) leaves it:
// enabled TPG, one lun_0 linking the backstore, one ACL with its mapped lun.
func seedTargetcliTarget(t *testing.T, root, iqn, backstoreDir string) string {
	t.Helper()
	tpg := filepath.Join(root, "iscsi", iqn, targetcliTPG)
	for _, dir := range []string{
		filepath.Join(tpg, "attrib"),
		filepath.Join(tpg, "lun", "lun_0"),
		filepath.Join(tpg, "acls", "iqn.1998-10.org.naslo.test:host1"),
		filepath.Join(tpg, "np"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tpg, "enable"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tpg, "attrib", "generate_node_acls"), []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(backstoreDir, filepath.Join(tpg, "lun", "lun_0", "naslo-vol-test")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tpg, "np", "0.0.0.0:3260"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	return tpg
}

func TestTargetcliFamilyRequiresExplicitBackingAllowlist(t *testing.T) {
	registry := NewRegistry()
	_, err := registry.RegisterTargetcliFamily(TargetcliTools{TargetcliTool: "/usr/bin/targetcli"})
	if !errs.Is(err, CodeHelperConfigInvalid) {
		t.Fatalf("RegisterTargetcliFamily without roots = %v, want HELPER_CONFIG_INVALID", err)
	}
}

func TestTargetcliFamilyOmitsActionsWhenPinnedCLIIsAbsent(t *testing.T) {
	root := t.TempDir()
	registry := NewRegistry()
	registered, err := registry.RegisterTargetcliFamily(TargetcliTools{
		ConfigFSRoot:    filepath.Join(root, "configfs", "target"),
		DeviceRoots:     []string{root},
		TargetcliTool:   filepath.Join(root, "missing-targetcli"),
		PersistencePath: filepath.Join(root, "etc", "saveconfig.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(registered) != 0 || len(registry.Types()) != 0 {
		t.Fatalf("missing pinned targetcli registered actions %v / types %v", registered, registry.Types())
	}
}

func TestTargetcliIQNIsPassedAsAnExactSafeConfigfsToken(t *testing.T) {
	const valid = "iqn.2026-01.org.naslo.host:disk-1"
	if err := validateTargetcliIQN(valid); err != nil {
		t.Fatalf("valid IQN rejected: %v", err)
	}
	if err := validateTargetcliIQN("iqn.2026-01.org.naslo/../../etc"); err == nil {
		t.Fatal("path traversal in IQN accepted")
	}
	if err := validateTargetcliIQN("nqn.2014-08.org.naslo:host"); err == nil {
		t.Fatal("NQN accepted as IQN")
	}
}

func TestTargetcliBackstoreNameVocabulary(t *testing.T) {
	if err := validateTargetcliBackstoreName("naslo-vol-test"); err != nil {
		t.Fatalf("valid backstore name rejected: %v", err)
	}
	if err := validateTargetcliBackstoreName("vol-test"); err == nil {
		t.Fatal("name without naslo- prefix accepted")
	}
	if err := validateTargetcliBackstoreName("naslo-../etc"); err == nil {
		t.Fatal("path traversal in backstore name accepted")
	}
	if err := validateTargetcliBackstoreName("naslo-" + strings.Repeat("x", 64)); err == nil {
		t.Fatal("over-long backstore name accepted")
	}
}

func TestTargetcliReadFactsPinsConfigfsWordForms(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core", "iblock_0", "naslo-vol-test", "wwn"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "iscsi", "discovery_auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	// iscsi fabric 层的真实噪声词形（实测空态钉死）：portal/lun 扫描必须跳过。
	for _, noise := range []string{"cpus_allowed_list", "lio_version"} {
		if err := os.WriteFile(filepath.Join(root, "iscsi", noise), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1")
	iqn := "iqn.2026-01.org.naslo.test:disk"
	tpg := seedTargetcliTarget(t, root, iqn, bsDir)

	// ACL 的映射目录（rtslib 不变量：每个 ACL 映射每条 TPG LUN）。
	aclLun := filepath.Join(tpg, "acls", "iqn.1998-10.org.naslo.test:host1", "lun_0")
	if err := os.MkdirAll(aclLun, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tpg, "lun", "lun_0"), filepath.Join(aclLun, "lun_0-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aclLun, "write_protect"), []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("absent_target_is_a_fact", func(t *testing.T) {
		facts, err := readTargetcliTargetFacts(root, "iqn.2026-01.org.naslo.test:absent")
		if err != nil {
			t.Fatal(err)
		}
		if facts.Present {
			t.Fatalf("absent target facts = %+v, want Present=false", facts)
		}
	})

	t.Run("populated_target_readback", func(t *testing.T) {
		facts, err := readTargetcliTargetFacts(root, iqn)
		if err != nil {
			t.Fatal(err)
		}
		if !facts.Present || facts.IQN != iqn {
			t.Fatalf("facts = %+v, want present %s", facts, iqn)
		}
		if len(facts.LUNs) != 1 || facts.LUNs[0].LUN != 0 || facts.LUNs[0].Backing != "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1" {
			t.Fatalf("LUN facts = %+v, want lun 0 on the seeded device", facts.LUNs)
		}
		if len(facts.ACLs) != 1 || facts.ACLs[0] != "iqn.1998-10.org.naslo.test:host1" {
			t.Fatalf("ACL facts = %v, want the seeded initiator", facts.ACLs)
		}
	})

	t.Run("kernel_relative_symlinks_resolve", func(t *testing.T) {
		// configfs 把 symlink 规范成相对路径（strace/实测钉死）；把 TPG lun 的
		// 链接换成相对形，读回必须照常解析。
		link := filepath.Join(tpg, "lun", "lun_0", "naslo-vol-test")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		// kernel 存的是 6 级相对路径（…/lun_0 → …/target 上溯 6 级再进 target/core）。
		if err := os.Symlink("../../../../../core/iblock_0/naslo-vol-test", link); err != nil {
			t.Fatal(err)
		}
		facts, err := readTargetcliTargetFacts(root, iqn)
		if err != nil {
			t.Fatal(err)
		}
		if len(facts.LUNs) != 1 {
			t.Fatalf("relative link broke read-back: %+v", facts)
		}
	})

	t.Run("disabled_tpg_is_uncertain", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(tpg, "enable"), []byte("0"), 0o600); err != nil {
			t.Fatal(err)
		}
		defer os.WriteFile(filepath.Join(tpg, "enable"), []byte("1"), 0o600)
		if _, err := readTargetcliTargetFacts(root, iqn); !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("disabled TPG = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("odd_lun_dir_name_is_uncertain", func(t *testing.T) {
		if err := os.Mkdir(filepath.Join(tpg, "lun", "weird"), 0o700); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(filepath.Join(tpg, "lun", "weird"))
		if _, err := readTargetcliTargetFacts(root, iqn); !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("odd lun dir = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("lun_with_two_links_is_uncertain", func(t *testing.T) {
		if err := os.Symlink(bsDir, filepath.Join(tpg, "lun", "lun_0", "naslo-second")); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(filepath.Join(tpg, "lun", "lun_0", "naslo-second"))
		if _, err := readTargetcliTargetFacts(root, iqn); !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("two-link lun = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("lun_link_outside_core_is_uncertain", func(t *testing.T) {
		outside := filepath.Join(root, "outside")
		if err := os.MkdirAll(outside, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(tpg, "lun", "lun_0", "naslo-vol-test")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(link)
		if _, err := readTargetcliTargetFacts(root, iqn); !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("outside-core link = %v, want INVOCATION_UNCERTAIN", err)
		}
	})
}

func TestTargetcliHBAIndexSelectionAndBackstoreLookup(t *testing.T) {
	root := t.TempDir()
	core := filepath.Join(root, "core")
	if err := os.MkdirAll(filepath.Join(core, "iblock_0", "naslo-a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(core, "iblock_2", "naslo-b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(core, "fileio_0", "naslo-f"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(core, "alua"), 0o700); err != nil {
		t.Fatal(err)
	}
	index, err := nextFreeHBAIndex(core, "iblock")
	if err != nil {
		t.Fatal(err)
	}
	if index != 1 {
		t.Fatalf("next iblock index = %d, want 1 (smallest free gap)", index)
	}
	dir, plugin, err := findTargetcliBackstore(root, "naslo-f")
	if err != nil || dir == "" || plugin != "fileio" {
		t.Fatalf("findTargetcliBackstore(fileio object) = (%q, %q, %v)", dir, plugin, err)
	}
	dir, plugin, err = findTargetcliBackstore(root, "naslo-a")
	if err != nil || plugin != "iblock" || !strings.HasSuffix(dir, "iblock_0/naslo-a") {
		t.Fatalf("findTargetcliBackstore(iblock object) = (%q, %q, %v)", dir, plugin, err)
	}
	if dir, plugin, err = findTargetcliBackstore(root, "naslo-absent"); err != nil || dir != "" || plugin != "" {
		t.Fatalf("absent object = (%q, %q, %v), want empty", dir, plugin, err)
	}
}

// seedTargetcliObjectAttrs pre-creates the attribute files configfs
// auto-provisions when a storage object dir is mkdir-ed (a plain tmpfs fake
// must supply them for the recipe writes to land).
func seedTargetcliObjectAttrs(t *testing.T, bsDir string) {
	t.Helper()
	for _, dir := range []string{filepath.Join(bsDir, "wwn"), filepath.Join(bsDir, "attrib")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(bsDir, "udev_path"),
		filepath.Join(bsDir, "control"),
		filepath.Join(bsDir, "enable"),
		filepath.Join(bsDir, "wwn", "vpd_unit_serial"),
		filepath.Join(bsDir, "attrib", "emulate_model_alias"),
		filepath.Join(bsDir, "attrib", "emulate_write_cache"),
	} {
		if err := os.WriteFile(file, []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTargetcliBackstoreRecipesPinsRTSLibWords(t *testing.T) {
	root := t.TempDir()
	bsDir := filepath.Join(root, "core", "iblock_0", "naslo-vol-test")
	seedTargetcliObjectAttrs(t, bsDir)
	dev := "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"

	if err := writeTargetcliBlockBackstoreRecipe(bsDir, dev); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(bsDir, "udev_path"):                     dev,
		filepath.Join(bsDir, "control"):                       "readonly=0",
		filepath.Join(bsDir, "attrib", "emulate_model_alias"): "",
	} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(got)) != want {
			t.Fatalf("%s = %q, want %q (recipe drift against testdata/configfs-recipes-strace.txt)", path, got, want)
		}
	}

	img := filepath.Join(root, "lun.img")
	if err := os.WriteFile(img, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeTargetcliFileBackstoreRecipe(bsDir, img, 4096); err != nil {
		t.Fatal(err)
	}
	control, err := os.ReadFile(filepath.Join(bsDir, "control"))
	if err != nil {
		t.Fatal(err)
	}
	if string(control) != "fd_buffered_io=0" {
		t.Fatalf("fileio control tail = %q, want the write-through recipe", control)
	}
	cache, err := os.ReadFile(filepath.Join(bsDir, "attrib", "emulate_write_cache"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(cache)) != "0" {
		t.Fatalf("emulate_write_cache = %q, want 0 (write-through product default)", cache)
	}
	udev, err := os.ReadFile(filepath.Join(bsDir, "udev_path"))
	if err != nil || strings.TrimSpace(string(udev)) != img {
		t.Fatalf("fileio udev_path = (%q, %v), want %q", udev, err, img)
	}
}

func TestTargetcliEnsureBackstoreReuseAndConflicts(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core", "alua"), 0o700); err != nil {
		t.Fatal(err)
	}
	backingA := filepath.Join(root, "backing-a.img")
	if err := os.WriteFile(backingA, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	backingB := filepath.Join(root, "backing-b.img")
	if err := os.WriteFile(backingB, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", backingA)

	t.Run("same_name_same_backing_is_reused", func(t *testing.T) {
		got, err := ensureTargetcliBackstore(root, "naslo-vol-test", backingA, "block-device")
		if err != nil {
			t.Fatal(err)
		}
		if got != bsDir {
			t.Fatalf("reuse = %s, want %s", got, bsDir)
		}
	})

	t.Run("same_name_different_backing_is_typed_conflict", func(t *testing.T) {
		_, err := ensureTargetcliBackstore(root, "naslo-vol-test", backingB, "block-device")
		var typed *errs.Error
		if !errors.As(err, &typed) || typed.Details["reason"] != ReasonTargetcliBackingOccupied {
			t.Fatalf("name collision = %v, want TARGETCLI_BACKING_OCCUPIED", err)
		}
	})

	t.Run("disabled_object_from_interrupted_sequence_is_reenabled", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(bsDir, "enable"), []byte("0"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ensureTargetcliBackstore(root, "naslo-vol-test", backingA, "block-device")
		if err != nil {
			t.Fatal(err)
		}
		if got != bsDir {
			t.Fatalf("re-enable = %s, want %s", got, bsDir)
		}
		enabled, err := os.ReadFile(filepath.Join(bsDir, "enable"))
		if err != nil || strings.TrimSpace(string(enabled)) != "1" {
			t.Fatalf("enable after re-enable = (%q, %v)", enabled, err)
		}
	})
}

func TestTargetcliBackstoreRetiredOnlyWhenOrphaned(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "iscsi"), 0o700); err != nil {
		t.Fatal(err)
	}
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", "/dev/naslo-test")
	iqn := "iqn.2026-01.org.naslo.test:disk"
	tpg := seedTargetcliTarget(t, root, iqn, bsDir)

	// 仍被映射的 backstore 是合法共享：unmap 他处引用时保留。
	if err := destroyTargetcliBackstoreIfOrphaned(root, bsDir); err != nil {
		t.Fatalf("mapped backstore retirement refused to keep sharing: %v", err)
	}
	if _, err := os.Lstat(bsDir); err != nil {
		t.Fatalf("shared backstore was removed: %v", err)
	}

	// 最后一条引用摘除后：对象与 HBA 目录一并清掉（零残留；targetcli 自身
	// 会残留 HBA 目录，helper 不留）。真实 configfs 的 rmdir 会自动清 default
	// 属性文件；tmpfs 假树需先手动模拟这一 kernel 行为。
	if err := unmapTargetcliLunDirs(root, iqn, 0); err != nil {
		t.Fatal(err)
	}
	for _, attr := range []string{"udev_path", "enable"} {
		if err := os.Remove(filepath.Join(bsDir, attr)); err != nil {
			t.Fatal(err)
		}
	}
	if err := destroyTargetcliBackstoreIfOrphaned(root, bsDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(bsDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("orphaned backstore survived: %v", err)
	}
	if _, err := os.Lstat(filepath.Dir(bsDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("hba dir survived: %v", err)
	}
	_ = tpg
}

func TestTargetcliACLMappingRecipes(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "iscsi"), 0o700); err != nil {
		t.Fatal(err)
	}
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", "/dev/naslo-test")
	iqn := "iqn.2026-01.org.naslo.test:disk"
	tpg := seedTargetcliTarget(t, root, iqn, bsDir)
	aclRoot := filepath.Join(tpg, "acls")
	initiator := "iqn.1998-10.org.naslo.test:host2"

	// 授权：mkdir ACL + 为每条既有 LUN 建映射（rtslib 不变量）。假树需预置
	// configfs 会自动建的 write_protect 属性文件。
	if err := os.Mkdir(filepath.Join(aclRoot, initiator), 0o700); err != nil {
		t.Fatal(err)
	}
	aclLun := filepath.Join(aclRoot, initiator, "lun_0")
	if err := os.Mkdir(aclLun, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aclLun, "write_protect"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := linkTargetcliAclLunMapping(aclLun, filepath.Join(tpg, "lun", "lun_0")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(aclLun, "lun_0-link")); err != nil {
		t.Fatalf("ACL mapping link missing: %v", err)
	}
	wp, err := os.ReadFile(filepath.Join(aclLun, "write_protect"))
	if err != nil || strings.TrimSpace(string(wp)) != "0" {
		t.Fatalf("write_protect = (%q, %v), want 0", wp, err)
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || !targetcliFactsHaveACL(facts, initiator) {
		t.Fatalf("ACL grant read-back = (%+v, %v)", facts, err)
	}

	// 撤权顺序（strace 钉死）：先摘映射再摘 ACL 本身。真实 configfs 的
	// rmdir 自动清 default 属性文件；tmpfs 假树手动模拟。
	if err := removeTargetcliDirTreeLinks(aclLun); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(aclLun, "write_protect")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(aclLun); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(aclRoot, initiator)); err != nil {
		t.Fatal(err)
	}
	facts, err = readTargetcliTargetFacts(root, iqn)
	if err != nil || targetcliFactsHaveACL(facts, initiator) {
		t.Fatalf("ACL revoke read-back = (%+v, %v)", facts, err)
	}
}

func TestTargetcliPortalScanPinsWordForms(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "iscsi", "iqn.2026-01.org.naslo.test:disk", targetcliTPG, "np"), 0o700); err != nil {
		t.Fatal(err)
	}
	np := filepath.Join(root, "iscsi", "iqn.2026-01.org.naslo.test:disk", targetcliTPG, "np")
	touch := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(np, name), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(np, name)); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("exact_address_is_shared_not_occupied", func(t *testing.T) {
		touch("0.0.0.0:3260")
		defer remove("0.0.0.0:3260")
		occupied, detail, err := targetcliPortOccupied(root, "0.0.0.0")
		if err != nil || occupied {
			t.Fatalf("exact np = (%v, %q, %v), want shared/free", occupied, detail, err)
		}
	})

	t.Run("same_port_different_address_is_occupied", func(t *testing.T) {
		touch("192.168.79.11:3260")
		defer remove("192.168.79.11:3260")
		occupied, detail, err := targetcliPortOccupied(root, "0.0.0.0")
		if err != nil || !occupied {
			t.Fatalf("conflicting np = (%v, %q, %v), want occupied", occupied, detail, err)
		}
	})

	// naslo-4y00：外来套接字不再 bind 试探（竞窗 + 探测自身短暂占 3260），
	// 判定改读内核监听表——假表经缝注入。
	t.Run("foreign_socket_is_occupied", func(t *testing.T) {
		stubProcNetTable(t, map[string][]byte{
			"/proc/net/tcp": procNetTableBytes(procNetListenRow("0100007F", "0CBC")),
		})
		occupied, detail, err := targetcliPortOccupied(root, "127.0.0.1")
		if err != nil || !occupied {
			t.Fatalf("foreign socket = (%v, %q, %v), want occupied", occupied, detail, err)
		}
	})

	t.Run("wildcard_listener_occupies", func(t *testing.T) {
		stubProcNetTable(t, map[string][]byte{
			"/proc/net/tcp": procNetTableBytes(procNetListenRow("00000000", "0CBC")),
		})
		occupied, _, err := targetcliPortOccupied(root, "192.168.79.11")
		if err != nil || !occupied {
			t.Fatalf("wildcard listener = (%v, %v), want occupied", occupied, err)
		}
	})

	t.Run("listener_on_another_address_is_free", func(t *testing.T) {
		stubProcNetTable(t, map[string][]byte{
			"/proc/net/tcp": procNetTableBytes(procNetListenRow("0100007F", "0CBC")),
		})
		occupied, _, err := targetcliPortOccupied(root, "192.168.79.11")
		if err != nil || occupied {
			t.Fatalf("other-address listener = (%v, %v), want free", occupied, err)
		}
	})

	t.Run("unreadable_listen_tables_are_uncertain_never_free", func(t *testing.T) {
		stubProcNetTableError(t, errors.New("procfs denied"))
		occupied, _, err := targetcliPortOccupied(root, "127.0.0.1")
		if err == nil || occupied {
			t.Fatalf("unreadable tables = (%v, %v), want typed uncertain refusal", occupied, err)
		}
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("unreadable tables = %v, want INVOCATION_UNCERTAIN", err)
		}
	})

	t.Run("live_kernel_tables_decide_without_error", func(t *testing.T) {
		if _, err := os.ReadFile("/proc/net/tcp"); err != nil {
			t.Skipf("procfs listen tables unreadable on this host: %v", err)
		}
		saved := procNetTable
		procNetTable = os.ReadFile
		t.Cleanup(func() { procNetTable = saved })
		stubObserveWithHW(t, os.ReadFile)
		if _, _, err := targetcliPortOccupied(root, "127.0.0.1"); err != nil {
			t.Fatalf("live listen-table decision = %v", err)
		}
	})

	t.Run("word_form_drift_is_uncertain", func(t *testing.T) {
		touch("not-a-portal")
		defer remove("not-a-portal")
		if _, _, err := targetcliPortOccupied(root, "0.0.0.0"); !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("portal drift = %v, want INVOCATION_UNCERTAIN", err)
		}
	})
}

func TestTargetcliLunMapRejectsOutOfRangeIDsAtTheGate(t *testing.T) {
	registry, _ := newTargetcliRegistry(t)
	entry, ok := registry.lookup(ActionTargetcliLunMap)
	if !ok {
		t.Fatal("lun map action was not registered")
	}
	payload, err := json.Marshal(TargetcliLunPayload{
		IQN: "iqn.2026-01.org.naslo.test:disk", LUN: 16384,
		Backing: "/dev/naslo-test", Kind: "block-device", Name: "naslo-vol-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.prepare(payload); !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("lun 16384 = %v, want gate refusal", err)
	}
	badName, err := json.Marshal(TargetcliLunPayload{
		IQN: "iqn.2026-01.org.naslo.test:disk", LUN: 0,
		Backing: "/dev/naslo-test", Kind: "block-device", Name: "vol-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.prepare(badName); !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("foreign backstore name = %v, want gate refusal", err)
	}
}
