package helper

// mount 目标探针回归（验收：mount 目标探针拒绝遮蔽）：遮蔽矩阵逐一钉死
// ——缺席/空目录放行；符号链接、非目录、已挂载、占位内容、读不到的状态
// 一律 typed 拒绝。已挂载判定经注入的 mountinfo 表覆盖（含八进制转义）。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
	"naslo/internal/errs"
)

// mustRefuseReason 断言 err 是带 reason token 的 GATE_REFUSED 拒绝。
func mustRefuseReason(t *testing.T, err error, wantReason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("gate passed, want a refusal with reason %s", wantReason)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
		t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
	}
	if e.Details["reason"] != wantReason {
		t.Fatalf("reason = %q, want %q", e.Details["reason"], wantReason)
	}
}

func TestGateMountTargetShadowMatrix(t *testing.T) {
	dir := t.TempDir()

	t.Run("absent target passes (nothing to shadow)", func(t *testing.T) {
		if err := gateMountTarget(filepath.Join(dir, "does-not-exist")); err != nil {
			t.Fatalf("absent target refused: %v", err)
		}
	})

	t.Run("empty directory passes", func(t *testing.T) {
		empty := filepath.Join(dir, "empty")
		if err := os.MkdirAll(empty, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := gateMountTarget(empty); err != nil {
			t.Fatalf("empty target refused: %v", err)
		}
	})

	t.Run("symlink target refuses MOUNT_TARGET_SYMLINK", func(t *testing.T) {
		real := filepath.Join(dir, "real-dir")
		if err := os.MkdirAll(real, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		err := gateMountTarget(link)
		mustRefuseReason(t, err, ReasonTargetSymlink)
	})

	t.Run("non-directory target refuses MOUNT_TARGET_NOT_DIRECTORY", func(t *testing.T) {
		file := filepath.Join(dir, "a-file")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateMountTarget(file), ReasonTargetNotDirectory)
	})

	t.Run("content-holding target refuses MOUNT_TARGET_SHADOWS_CONTENT", func(t *testing.T) {
		holder := filepath.Join(dir, "holder")
		if err := os.MkdirAll(holder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(holder, "placeholder"), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateMountTarget(holder), ReasonTargetShadowsContent)
	})

	t.Run("already-mounted target refuses MOUNT_TARGET_SHADOWED_MOUNT", func(t *testing.T) {
		mounted := filepath.Join(dir, "mounted")
		if err := os.MkdirAll(mounted, 0o755); err != nil {
			t.Fatal(err)
		}
		restoreTable(t, fmt.Sprintf("36 35 0:34 / /proc rw,relatime - proc proc rw\n"+
			"64 2 8:1 / / ext4 rw,relatime - ext4 /dev/sda1 rw\n"+
			"91 64 8:17 / %s ext4 rw - ext4 /dev/sdb1 rw\n",
			mountinfoEscape(mounted)))
		mustRefuseReason(t, gateMountTarget(mounted), ReasonTargetShadowedMount)
	})

	t.Run("octal-escaped mountinfo paths still match", func(t *testing.T) {
		weird := filepath.Join(dir, "with space")
		if err := os.MkdirAll(weird, 0o755); err != nil {
			t.Fatal(err)
		}
		// 这个目标含空格，词形门会先拒它；这里直接钉探针的转义解码。
		st, err := probeMountTarget(weird)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if !st.exists || !st.isDir || !st.empty {
			t.Fatalf("probe state = %+v", st)
		}
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			fmt.Sprintf("2 1 254:1 / %s btrfs rw - btrfs /dev/root rw\n", mountinfoEscape(weird)))
		mounted, err := pathIsMountpoint(weird)
		if err != nil || !mounted {
			t.Fatalf("escaped mountinfo path not matched (mounted=%v, err=%v)", mounted, err)
		}
	})

	t.Run("unreadable probe state refuses fail-closed", func(t *testing.T) {
		// 表读不到时，只有"已存在的目录目标"会走到挂载判定——用它钉
		// fail-closed；缺席目标在 Lstat 就返回，够不到表。
		present := filepath.Join(dir, "present")
		if err := os.MkdirAll(present, 0o755); err != nil {
			t.Fatal(err)
		}
		restoreTableError(t, errors.New("permission denied reading the mount table"))
		mustRefuseReason(t, gateMountTarget(present), ReasonStateUnreadable)
		// 真实文件系统的同型失败：超长路径让 Lstat 自身失败（ENAMETOOLONG）。
		restoreTable(t, "")
		long := "/" + strings.Repeat("d", 5000)
		mustRefuseReason(t, gateMountTarget(long), ReasonStateUnreadable)
	})

	t.Run("umount gate refuses a target outside the managed roots", func(t *testing.T) {
		// naslo-fb5q：围栏先行——根外目标连挂载表都不用读。
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:2 / /boot rw - ext4 /dev/sda1 rw\n"))
		mustRefuseReason(t, gateUmountTarget("/boot", []string{"/srv/spaces"}), ReasonTargetNotManaged)
	})

	t.Run("umount gate refuses a target that is not mounted", func(t *testing.T) {
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n")
		plain := filepath.Join(dir, "plain")
		if err := os.MkdirAll(plain, 0o755); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateUmountTarget(plain, []string{dir}), ReasonTargetNotMounted)
	})

	t.Run("umount gate passes an active mountpoint inside a managed root", func(t *testing.T) {
		active := filepath.Join(dir, "active")
		if err := os.MkdirAll(active, 0o755); err != nil {
			t.Fatal(err)
		}
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:2 / %s btrfs rw - btrfs /dev/root rw\n", mountinfoEscape(active)))
		if err := gateUmountTarget(active, []string{dir}); err != nil {
			t.Fatalf("active mountpoint refused: %v", err)
		}
	})

	t.Run("managed-root wordforms: traversal, root itself, relative roots fenced", func(t *testing.T) {
		// ../ 穿越按 Clean 后词形判定;等于根本身不算「严格在内」。
		active := filepath.Join(dir, "active")
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:2 / %s btrfs rw - btrfs /dev/root rw\n", mountinfoEscape(active)))
		mustRefuseReason(t, gateUmountTarget(dir+"/../escape", []string{dir}), ReasonTargetNotManaged)
		mustRefuseReason(t, gateUmountTarget(dir, []string{dir}), ReasonTargetNotManaged)
		// 多根时任一根命中即放行(先观察一个真实存在的活动挂载点词形)。
		if err := gateUmountTarget(active, []string{"/srv/spaces", dir}); err != nil {
			t.Fatalf("second managed root must admit the target: %v", err)
		}
	})
}

// TestUnescapeMountinfoPinsKernelOctalEscapes：内核转义表逐字钉死。
func TestUnescapeMountinfoPinsKernelOctalEscapes(t *testing.T) {
	cases := map[string]string{
		`/plain`:                      "/plain",
		`/with\040space`:              "/with space",
		`/with\011tab`:                "/with\ttab",
		`/with\012newline`:            "/with\nnewline",
		`/with\134backslash`:          "/with\\backslash",
		`/mix\040and\134\040combined`: "/mix and\\ combined",
		`/short\04`:                   "/short\\04", // 非法转义原样保留
	}
	for in, want := range cases {
		if got := unescapeMountinfo(in); got != want {
			t.Fatalf("unescapeMountinfo(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestRealMountTableSeesProc：真表冒烟——/proc 是每个 Linux 都挂的。
func TestRealMountTableSeesProc(t *testing.T) {
	mounted, err := pathIsMountpoint("/proc")
	if err != nil {
		t.Fatalf("read real mount table: %v", err)
	}
	if !mounted {
		t.Fatalf("/proc not recognized as a mountpoint in the real table")
	}
}

// restoreTable 注入假 mountinfo 表，测试结束恢复。
func restoreTable(t *testing.T, content string) {
	t.Helper()
	prev := mountTable
	mountTable = func() ([]byte, error) { return []byte(content), nil }
	t.Cleanup(func() { mountTable = prev })
}

// restoreTableError 注入一个读表失败，测试结束恢复。
func restoreTableError(t *testing.T, err error) {
	t.Helper()
	prev := mountTable
	mountTable = func() ([]byte, error) { return nil, err }
	t.Cleanup(func() { mountTable = prev })
}

// restoreTableAlternating 注入一张两相位假 mountinfo 表（naslo-yp2s 读回
// 腿测试用）：第奇数次读返回 first、第偶数次读返回 second——模拟「门
// 观察时目标尚未挂载、mount(8) 效应之后已是挂载点」的两相位世界（一次
// mount.add 对表恰读两次：遮蔽门一次、效应后读回一次，串行执行下相位
// 交替与执行次序对齐）。测试结束恢复。
func restoreTableAlternating(t *testing.T, first, second string) {
	t.Helper()
	prev := mountTable
	reads := 0
	mountTable = func() ([]byte, error) {
		reads++
		if reads%2 == 1 {
			return []byte(first), nil
		}
		return []byte(second), nil
	}
	t.Cleanup(func() { mountTable = prev })
}

// restoreTableThenError 注入一张第一相位可读、其后读失败的假表（naslo-
// 2h61k 的 mount.remove 读回矩阵用：门读到「目标已挂载」、效应后读回时
// 表不可读——效应已发生而证据拿不到的两相位世界）。测试结束恢复。
func restoreTableThenError(t *testing.T, first string, secondErr error) {
	t.Helper()
	prev := mountTable
	reads := 0
	mountTable = func() ([]byte, error) {
		reads++
		if reads == 1 {
			return []byte(first), nil
		}
		return nil, secondErr
	}
	t.Cleanup(func() { mountTable = prev })
}

// mountinfoEscape 按 mountinfo 的转义规则编码路径（测试注入用）。
func mountinfoEscape(s string) string {
	r := strings.NewReplacer(
		"\\", `\134`,
		" ", `\040`,
		"\t", `\011`,
		"\n", `\012`,
	)
	return r.Replace(s)
}

// kernelDeviceWordform 读出实际承载 path 的设备号（mountinfo 字段 3 词形
// 的 maj:min）——「表记录与观察世界一致」的 fixture 用。
func kernelDeviceWordform(t *testing.T, path string) string {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fmt.Sprintf("%d:%d", unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev)))
}

// siblingDeviceWordform 返回一个与实际承载 path 的设备必不相同的设备词形
// （minor+1 恒为另一设备号）——「表记录与观察世界不一致」的 fixture 用
// （假表条目不能碰巧与临时目录同设备号，否则分歧不可判）。
func siblingDeviceWordform(t *testing.T, path string) string {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fmt.Sprintf("%d:%d", unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))+1)
}

// TestWalkMountTargetIdentity：no-follow 走链的身份事实——同一目录两次
// 走链身份相等（锚定可比的前提），不同目录身份不同，根词形按词形如实
// 返回（遮蔽门会先拒绝根，走链不特判放行形状）。
func TestWalkMountTargetIdentity(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	idA, err := walkMountTargetIdentity(a)
	if err != nil || idA == nil {
		t.Fatalf("walk %s: id=%v err=%v", a, idA, err)
	}
	again, err := walkMountTargetIdentity(a)
	if err != nil || again == nil || *again != *idA {
		t.Fatalf("two walks of %s disagree: %+v vs %+v (err=%v)", a, idA, again, err)
	}
	idB, err := walkMountTargetIdentity(b)
	if err != nil || idB == nil || *idB == *idA {
		t.Fatalf("walks of %s and %s must not share an identity: %+v vs %+v", a, b, idA, idB)
	}
	root, err := walkMountTargetIdentity("/")
	if err != nil || root == nil || *root == *idA {
		t.Fatalf("walk of the root wordform: id=%v err=%v (want the root's own identity)", root, err)
	}
}

// TestAnchorMountTargetClassification：mount.add 门期锚定的分类矩阵
// （naslo-yp2s）——缺席 = (nil, nil) 放行（门语义不动）；在场目录 =
// 走链身份；门观察之后出现的符号链接组件 = TOCTOU 形状 typed 拒绝
// （PATH_COMPONENT_SYMLINK，filewrite 族同词形）；走不动的目标 =
// fail-closed（STATE_UNREADABLE——helper 走不动的目标是它不得遮蔽的）。
func TestAnchorMountTargetClassification(t *testing.T) {
	dir := t.TempDir()

	t.Run("absent target anchors nothing and keeps the gate's pass", func(t *testing.T) {
		id, err := anchorMountTarget(filepath.Join(dir, "absent"))
		if err != nil || id != nil {
			t.Fatalf("absent target: id=%v err=%v, want (nil, nil)", id, err)
		}
	})

	t.Run("present directory anchors its walk identity", func(t *testing.T) {
		leaf := filepath.Join(dir, "leaf")
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		id, err := anchorMountTarget(leaf)
		if err != nil || id == nil {
			t.Fatalf("present directory: id=%v err=%v", id, err)
		}
		direct, err := walkMountTargetIdentity(leaf)
		if err != nil || direct == nil || *direct != *id {
			t.Fatalf("anchor disagrees with a direct walk: %+v vs %+v", id, direct)
		}
	})

	t.Run("final symlink component refuses as PATH_COMPONENT_SYMLINK", func(t *testing.T) {
		real := filepath.Join(dir, "real")
		if err := os.MkdirAll(real, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		_, err := anchorMountTarget(link)
		mustRefuseReason(t, err, ReasonPathSymlink)
	})

	t.Run("intermediate symlink component refuses", func(t *testing.T) {
		real := filepath.Join(dir, "real2")
		if err := os.MkdirAll(filepath.Join(real, "leaf"), 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link2")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		_, err := anchorMountTarget(filepath.Join(link, "leaf"))
		mustRefuseReason(t, err, ReasonPathSymlink)
	})

	t.Run("unwalkable target fails closed as STATE_UNREADABLE", func(t *testing.T) {
		file := filepath.Join(dir, "a-file")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := anchorMountTarget(filepath.Join(file, "leaf"))
		mustRefuseReason(t, err, ReasonStateUnreadable)
	})
}

// TestVerifyMountedTargetDivergenceMatrix：mount.add 效应后读回的分歧
// 矩阵（naslo-yp2s）。真挂载不在测试面（非 root、无 VM）——表经假 seam
// 注入、身份经真临时目录，四个判定词形逐一钉死：未变世界凭锚定身份认
// 账；走链落点设备与表记录相符凭设备对应认账（真挂载覆盖词形路径的
// 生产主链走这条腿）；替身与记录矛盾、链路出现符号链接、词形缺席、表
// 不可读一律不认账（execute 折 UNCERTAIN）。
func TestVerifyMountedTargetDivergenceMatrix(t *testing.T) {
	dir := t.TempDir()
	leaf := filepath.Join(dir, "leaf")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	anchor, err := walkMountTargetIdentity(leaf)
	if err != nil || anchor == nil {
		t.Fatalf("anchor: %v", err)
	}
	other := filepath.Join(dir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := siblingDeviceWordform(t, leaf)
	lineWithDev := func(dev string) string {
		return fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 %s / %s rw - ext4 /dev/sdb1 rw\n", dev, mountinfoEscape(leaf))
	}
	remakeLeaf := func(t *testing.T) {
		t.Helper()
		if err := os.RemoveAll(leaf); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("unchanged world settles via the gated identity even with a foreign record device", func(t *testing.T) {
		restoreTable(t, lineWithDev(foreign))
		if err := verifyMountedTarget(leaf, anchor); err != nil {
			t.Fatalf("unchanged world must vouch through the gated identity: %v", err)
		}
	})

	t.Run("walk landing in the recorded filesystem settles via the device match", func(t *testing.T) {
		remakeLeaf(t) // 同型替换：路径仍在、身份已换——记录与落点同设备时按记录认账
		restoreTable(t, lineWithDev(kernelDeviceWordform(t, leaf)))
		if err := verifyMountedTarget(leaf, anchor); err != nil {
			t.Fatalf("a walk landing in the recorded filesystem must vouch: %v", err)
		}
	})

	t.Run("replacement inconsistent with the record is UNCERTAIN", func(t *testing.T) {
		remakeLeaf(t)
		restoreTable(t, lineWithDev(foreign))
		if err := verifyMountedTarget(leaf, anchor); err == nil {
			t.Fatal("a replaced leaf with an inconsistent record must not vouch")
		}
	})

	t.Run("symlinked wordform refuses to vouch even when the table carries it", func(t *testing.T) {
		// 合成形状（真内核下换靶符号链接的挂载记录的是解析落点，词形不
		// 会在表中）——钉走链腿：表带着词形也不能让符号链接词形认账。
		if err := os.RemoveAll(leaf); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, leaf); err != nil {
			t.Fatal(err)
		}
		restoreTable(t, lineWithDev(foreign))
		if err := verifyMountedTarget(leaf, anchor); err == nil {
			t.Fatal("a symlinked wordform must not vouch, recorded entry or not")
		}
	})

	t.Run("absent wordform is UNCERTAIN", func(t *testing.T) {
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n")
		if err := verifyMountedTarget(leaf, anchor); err == nil {
			t.Fatal("a wordform absent from the table must not vouch")
		}
	})

	t.Run("unreadable table is UNCERTAIN", func(t *testing.T) {
		restoreTableError(t, errors.New("mountinfo vanished"))
		if err := verifyMountedTarget(leaf, anchor); err == nil {
			t.Fatal("an unreadable table must not vouch")
		}
	})

	t.Run("absent-target anchor keeps the string-match-only semantics", func(t *testing.T) {
		restoreTable(t, lineWithDev(foreign))
		if err := verifyMountedTarget(leaf, nil); err != nil {
			t.Fatalf("an unanchored target keeps the gate's pass: %v", err)
		}
	})

	t.Run("malformed device field in the matched entry fails closed", func(t *testing.T) {
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 notadev / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(leaf)))
		if err := verifyMountedTarget(leaf, nil); err == nil {
			t.Fatal("an entry the helper cannot fully read must not vouch")
		}
	})
}

// TestVerifyUnmountedTargetPhases：mount.remove 效应后读回的相位矩阵
// （naslo-2h61k）——已证明缺席是成功终态；仍挂载与表不可读不认账；
// 词形比对经 Clean 归一。本腿只读表，目标词形无需在真实文件系统在场。
func TestVerifyUnmountedTargetPhases(t *testing.T) {
	target := "/srv/spaces/vault-01"
	mountedLine := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
		"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(target))

	t.Run("proven absence settles OK", func(t *testing.T) {
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n")
		if err := verifyUnmountedTarget(target); err != nil {
			t.Fatalf("proven absence is the unmount's success terminal: %v", err)
		}
	})

	t.Run("still-mounted wordform refuses to vouch", func(t *testing.T) {
		restoreTable(t, mountedLine)
		if err := verifyUnmountedTarget(target); err == nil {
			t.Fatal("exit 0 with the table still recording the mount must not vouch")
		}
	})

	t.Run("unreadable table is UNCERTAIN", func(t *testing.T) {
		restoreTableError(t, errors.New("mountinfo vanished"))
		if err := verifyUnmountedTarget(target); err == nil {
			t.Fatal("an unreadable table must not vouch")
		}
	})

	t.Run("trailing-slash wordform still matches the canonical entry", func(t *testing.T) {
		restoreTable(t, mountedLine)
		if err := verifyUnmountedTarget(target + "/"); err == nil {
			t.Fatal("the Clean'd wordform must match the kernel's canonical entry")
		}
	})
}
