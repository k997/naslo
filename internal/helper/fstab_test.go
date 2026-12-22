package helper

// fstab 纯编辑器验收(naslo-te0):局部写保留未知行(注释/未知选项/
// 未知文件系统行逐字节保留)、目标行只改被声明的字段(dump/pass 与
// 行位置保留)、歧义目标拒绝、幂等零改动、转义往返纪律。fixture 场景
// 移植旧仓 mounttarget/fstab 编辑经验(docs/lessons/storage.md §8:
// fstab 局部修改+备份+保留未知行)。

import (
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fstabFixture 是验收 fixture:头注释、带尾随空白的注释、空行、
// 未知选项行(compress=zstd)、非标准 pass 值、字段数异常行、
// tab 分隔行、八进制转义设备名,以及目标行(LABEL=tank → /srv/nas/data)。
// 全部非目标行必须逐字节存活。
const fstabFixture = `# /etc/fstab: static file system information (user-authored header)
# a comment with trailing spaces   
UUID=1111-2222 /boot vfat defaults 0 1

LABEL=tank /srv/nas/data xfs uid=1000,umask=0027 0 0
/dev/sdb1 /srv/nas/extra btrfs compress=zstd,defaults 0 0
/dev/sdc1 /srv/nas/weird btrfs defaults 0 7
/dev/sdd1 /srv/nas/short xfs defaults
/dev/sde1	/srv/nas/tabs	xfs	defaults	0	0
tmpfs /tmp tmpfs defaults,nosuid,nodev,noexec 0 0
\134weird /esc ext4 defaults 0 0
/dev/sdg1 /srv/my\040nas vfat defaults 0 0
`

func TestFstabAddPreservesUnknownLinesFixture(t *testing.T) {
	entry := FstabEntry{
		Device:     "/dev/disk/by-id/ata-T5000_partitions_p1",
		MountPoint: "/srv/nas/data",
		FSType:     "ext4",
		Options:    []string{"noatime", "nosuid"},
	}
	got, changed, err := FstabAdd(fstabFixture, entry)
	if err != nil {
		t.Fatalf("FstabAdd: %v", err)
	}
	if !changed {
		t.Fatal("changed=false, want a real edit")
	}
	want := strings.Split(fstabFixture, "\n")
	gotLines := strings.Split(got, "\n")
	if len(gotLines) != len(want) {
		t.Fatalf("line count %d, want %d", len(gotLines), len(want))
	}
	// 逐行断言:非目标行逐字节保留(注释、尾随空白、空行、未知选项、
	// 非标准 pass、字段数异常、tab 形态、转义形态)。
	targetLine := 4 // LABEL=tank 行(从 0 数:注释0/注释1/UUID行2/空3/目标4)
	for i := range want {
		if i == targetLine {
			continue
		}
		if gotLines[i] != want[i] {
			t.Fatalf("line %d mutated:\n got %q\nwant %q", i, gotLines[i], want[i])
		}
	}
	// 目标行:device/fsType/options 被声明字段替换;dump/pass("0 0")
	// 与行位置保留。
	wantTarget := "/dev/disk/by-id/ata-T5000_partitions_p1 /srv/nas/data ext4 noatime,nosuid 0 0"
	if gotLines[targetLine] != wantTarget {
		t.Fatalf("target line:\n got %q\nwant %q", gotLines[targetLine], wantTarget)
	}
	// 幂等:对结果重放同一编辑 → 零改动。
	again, changed2, err := FstabAdd(got, entry)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if changed2 {
		t.Fatalf("replay changed=true, want idempotent no-op")
	}
	if again != got {
		t.Fatal("idempotent replay altered content")
	}
}

func TestFstabAddPreservesExistingDumpPass(t *testing.T) {
	// 目标行 dump=0 pass=2(非平凡值):add 只动 device/fsType/options,
	// pass=2 保留——"只修改理解的部分"。
	content := "/dev/sda1 /data ext4 defaults 0 2\n"
	entry := FstabEntry{Device: "/dev/disk/by-id/x", MountPoint: "/data", FSType: "xfs", Options: []string{"defaults"}}
	got, changed, err := FstabAdd(content, entry)
	if err != nil {
		t.Fatalf("FstabAdd: %v", err)
	}
	if !changed {
		t.Fatal("changed=false")
	}
	want := "/dev/disk/by-id/x /data xfs defaults 0 2\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFstabAddAppendsWhenTargetAbsent(t *testing.T) {
	content := "# header\n\nUUID=abc /boot vfat defaults 0 1\n"
	entry := FstabEntry{Device: "/dev/sdb1", MountPoint: "/srv/nas/tank", FSType: "ext4", Options: []string{"defaults"}}
	got, changed, err := FstabAdd(content, entry)
	if err != nil {
		t.Fatalf("FstabAdd: %v", err)
	}
	if !changed {
		t.Fatal("append must report a change")
	}
	want := content + "/dev/sdb1 /srv/nas/tank ext4 defaults 0 0\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// 空内容:追加成规范单行(不产前导空行)。
	got, changed, err = FstabAdd("", entry)
	if err != nil || !changed {
		t.Fatalf("append into empty: changed=%v err=%v", changed, err)
	}
	if got != "/dev/sdb1 /srv/nas/tank ext4 defaults 0 0\n" {
		t.Fatalf("empty-content append rendered %q", got)
	}
}

func TestFstabAddAmbiguousTargetRefuses(t *testing.T) {
	content := "/dev/sda1 /data ext4 defaults 0 0\n/dev/sdb1 /data xfs defaults 0 0\n"
	entry := FstabEntry{Device: "/dev/sdc1", MountPoint: "/data", FSType: "ext4", Options: []string{"defaults"}}
	got, changed, err := FstabAdd(content, entry)
	if changed || got != "" {
		t.Fatalf("ambiguous target must refuse: changed=%v content=%q", changed, got)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonFstabTargetAmbiguous {
		t.Fatalf("err = %v, want gate refusal %s", err, ReasonFstabTargetAmbiguous)
	}
}

func TestFstabRemoveExactMatchOnly(t *testing.T) {
	// 目标对 (device, mountpoint) 双字段精确匹配;同 mountpoint 不同
	// device 的行、同 device 不同 mountpoint 的行都不动。
	content := `/dev/sdb1 /srv/nas/extra btrfs defaults 0 0
/dev/sdb1 /srv/nas/other btrfs defaults 0 0
/dev/sdc1 /srv/nas/extra btrfs defaults 0 0
# keep me
`
	got, changed, err := FstabRemove(content, "/dev/sdb1", "/srv/nas/extra")
	if err != nil {
		t.Fatalf("FstabRemove: %v", err)
	}
	if !changed {
		t.Fatal("changed=false, want removal")
	}
	want := "/dev/sdb1 /srv/nas/other btrfs defaults 0 0\n/dev/sdc1 /srv/nas/extra btrfs defaults 0 0\n# keep me\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// 幂等:同参数再删一次 → 零改动。
	again, changed2, err := FstabRemove(got, "/dev/sdb1", "/srv/nas/extra")
	if err != nil || changed2 || again != got {
		t.Fatalf("replay: changed=%v content=%q err=%v", changed2, again, err)
	}
	// 只给一半条件(仅 mountpoint 相同)不删任何东西。
	_, changed3, err := FstabRemove(content, "/dev/sdz9", "/srv/nas/extra")
	if err != nil || changed3 {
		t.Fatalf("non-matching device removed lines: changed=%v err=%v", changed3, err)
	}
}

func TestFstabRemovePreservesUnknownLines(t *testing.T) {
	// 目标行选择 managed 行(含未知选项 compress=zstd 的行是 opaque,
	// 不可删除——编辑面只作用于理解行)。
	got, changed, err := FstabRemove(fstabFixture, "/dev/sdc1", "/srv/nas/weird")
	if err != nil || !changed {
		t.Fatalf("remove from fixture: changed=%v err=%v", changed, err)
	}
	// 逐字节断言:除被删行外全部保留(含 tab 行、转义行、尾随空白注释)。
	lines := strings.Split(fstabFixture, "\n")
	out := strings.Split(got, "\n")
	if len(out) != len(lines)-1 {
		t.Fatalf("removed %d lines, want 1", len(lines)-len(out))
	}
	j := 0
	for i, line := range lines {
		if line == "/dev/sdc1 /srv/nas/weird btrfs defaults 0 7" {
			continue
		}
		if out[j] != line {
			t.Fatalf("line %d (orig %d) mutated: %q vs %q", j, i, out[j], line)
		}
		j++
	}
}

func TestFstabOptionVocabulary(t *testing.T) {
	allowed := []string{"defaults", "ro", "noatime", "nosuid", "nofail", "uid=1000", "gid=0", "umask=0027", "file_mode=0664", "vers=4.2", "proto=tcp", "iocharset=utf8"}
	for _, opt := range allowed {
		if !FstabOptionAllowed(opt) {
			t.Errorf("option %q rejected, want allowed", opt)
		}
	}
	rejected := []string{"", " ", "credentials=/root/.smb", "username=bob", "compress=zstd", "nfsvers=9", "uid=-1", "umask=9999", "-o", "--help", "rw,ro", "uid=1=2", "x-systemd.automount", "ro\n"}
	for _, opt := range rejected {
		if FstabOptionAllowed(opt) {
			t.Errorf("option %q accepted, want outside vocabulary", opt)
		}
	}
}

// TestFstabMergerfsOptionVocabulary 是 fuse.mergerfs 聚合挂载产品词形的
// 词表钉测(naslo-bene):allow_other/default_permissions 裸旗标与
// fsname=<产品身份> 键值(值词形与 providers/mergerfs ValidFSName 同源
// 独立拼写)经 fstab 装载实机验证,必须是词表内的合法选项;词形外的
// 身份值(大写/空白/符号/越界)拒绝。
func TestFstabMergerfsOptionVocabulary(t *testing.T) {
	allowed := []string{
		"allow_other", "default_permissions",
		"fsname=mfs-0123456789abcdef",       // 产品恒 "mfs-"+16 hex
		"fsname=agg-00000000",               // 词形内的一般词(小写+连字符)
		"fsname=0123456789ab",               // 数字开头合法
		"fsname=" + strings.Repeat("a", 64), // 上界 64 字节
	}
	for _, opt := range allowed {
		if !FstabOptionAllowed(opt) {
			t.Errorf("option %q rejected, want allowed", opt)
		}
	}
	rejected := []string{
		"fsname=",                           // 空值
		"fsname=short",                      // < 8 字节
		"fsname=" + strings.Repeat("a", 65), // > 64 字节
		"fsname=MFS-0123456789",             // 大写不入词表
		"fsname=mfs 0123456789",             // 空白敌意
		"fsname=mfs_0123456789",             // 下划线不入词表
		"fsname=-mfs-0123456",               // '-' 开头(argv 伪装)
		"fsname=mfs=0123456789",             // 第二个 '=' 注入
		"fsname=/srv/b0",                    // 路径符不入词表
		"otherkey=value",                    // 键表封闭
	}
	for _, opt := range rejected {
		if FstabOptionAllowed(opt) {
			t.Errorf("option %q accepted, want outside vocabulary", opt)
		}
	}
	// 组合词形整体落盘往返:fuse.mergerfs 行(分支表 + 产品选项)是
	// managed 行(逐字节往返),fstab.add 消费它零拒。
	entry := FstabEntry{
		Device: "/srv/b0:/srv/b1", MountPoint: "/srv/spaces/agg",
		FSType:  "fuse.mergerfs",
		Options: []string{"allow_other", "default_permissions", "fsname=mfs-0123456789abcdef"},
		Dump:    "0", Pass: "0",
	}
	if err := ValidateFstabEntry(entry); err != nil {
		t.Fatalf("product mergerfs entry refused: %v", err)
	}
}

func TestFstabEntryValidation(t *testing.T) {
	base := FstabEntry{Device: "/dev/sda1", MountPoint: "/srv/nas/data", FSType: "ext4", Options: []string{"defaults"}}
	if err := ValidateFstabEntry(base); err != nil {
		t.Fatalf("valid entry refused: %v", err)
	}
	negative := []struct {
		name   string
		mutate func(*FstabEntry)
		reason string
	}{
		{"relative device", func(e *FstabEntry) { e.Device = "dev/sda1" }, ReasonPathNotAbsolute},
		{"relative mountpoint", func(e *FstabEntry) { e.MountPoint = "srv/nas" }, ReasonPathNotAbsolute},
		{"device with space", func(e *FstabEntry) { e.Device = "/dev/disk 1" }, ReasonPathForbiddenChars},
		{"newline in mountpoint", func(e *FstabEntry) { e.MountPoint = "/a\nb" }, ReasonPathForbiddenChars},
		{"zfs is blind-mount forbidden", func(e *FstabEntry) { e.FSType = "zfs" }, ReasonBlindMountForbidden},
		{"unknown fsType", func(e *FstabEntry) { e.FSType = "reiserfs" }, ReasonFstabFSTypeUnknown},
		{"empty fsType", func(e *FstabEntry) { e.FSType = "" }, ReasonFstabFSTypeUnknown},
		{"no options", func(e *FstabEntry) { e.Options = nil }, ReasonFstabOptionUnknown},
		{"option outside vocabulary", func(e *FstabEntry) { e.Options = []string{"credentials=/x"} }, ReasonFstabOptionUnknown},
		{"non-numeric pass", func(e *FstabEntry) { e.Pass = "x" }, ReasonFstabFieldUnsafe},
		{"non-numeric dump", func(e *FstabEntry) { e.Dump = "-1" }, ReasonFstabFieldUnsafe},
	}
	for _, c := range negative {
		t.Run(c.name, func(t *testing.T) {
			e := base
			c.mutate(&e)
			err := ValidateFstabEntry(e)
			var ge *errs.Error
			if !errors.As(err, &ge) || ge.Code != CodeHelperGateRefused {
				t.Fatalf("err = %v, want gate refusal", err)
			}
			if ge.Details["reason"] != c.reason {
				t.Fatalf("reason = %q, want %q", ge.Details["reason"], c.reason)
			}
		})
	}
}

func TestFstabEscapeRoundTrip(t *testing.T) {
	// 八进制转义字段与渲染器互逆:解析出的值重新渲染必须逐字节还原。
	cases := map[string]string{
		"/srv/my\\040nas": "/srv/my nas",
		"\\134weird":      `\weird`,
		"plain":           "plain",
	}
	for token, want := range cases {
		if got := unescapeMountinfo(token); got != want {
			t.Fatalf("unescape(%q) = %q, want %q", token, got, want)
		}
		if got := escapeFstabField(want); got != token {
			t.Fatalf("escape(%q) = %q, want %q", want, got, token)
		}
	}
	// 含转义空格 mountpoint 的行是 managed 且可被自身往返;它不因
	// add 其它目标而被改写(逐字节保留)。
	content := "/dev/sdg1 /srv/my\\040nas vfat defaults 0 0\n"
	lines, _ := parseFstab(content)
	if !lines[0].managed {
		t.Fatal("escaped-space line must be managed (round-trips)")
	}
	got, changed, err := FstabAdd(content, FstabEntry{Device: "/dev/sdz", MountPoint: "/other", FSType: "ext4", Options: []string{"defaults"}})
	if err != nil {
		t.Fatal(err)
	}
	if !changed || strings.Split(got, "\n")[0] != strings.Split(content, "\n")[0] {
		t.Fatalf("escaped line mutated: %q", got)
	}
}

func TestFstabHash(t *testing.T) {
	h1 := FstabHash(fstabFixture)
	if len(h1) != 64 || !hashPattern.MatchString(h1) {
		t.Fatalf("hash shape: %q", h1)
	}
	if FstabHash(fstabFixture) != h1 {
		t.Fatal("hash must be deterministic")
	}
	if FstabHash(fstabFixture+"x\n") == h1 {
		t.Fatal("hash collision on altered content")
	}
}

func TestFstabParseManagedClassification(t *testing.T) {
	// 逐行钉住 managed/opaque 判定:未知行永远 opaque(编辑面碰不到)。
	lines, _ := parseFstab(fstabFixture)
	wantManaged := map[int]bool{2: true, 4: true, 5: false, 6: true, 7: false, 8: false, 9: true, 10: true, 11: true}
	for i, l := range lines {
		if i >= 2 && i <= 11 && l.managed != wantManaged[i] {
			t.Fatalf("line %d (%q): managed=%v, want %v", i, l.raw, l.managed, wantManaged[i])
		}
	}
}

func TestFstabEntriesReadFace(t *testing.T) {
	// 只读投影(naslo-so9.4 cleanup 盘点消费):只返回 managed 行,
	// 文件顺序保留,opaque 行(注释/未知形态)不出现;转义字段解码。
	entries := FstabEntries(fstabFixture)
	var got []string
	for _, e := range entries {
		got = append(got, e.Device+"|"+e.MountPoint+"|"+e.FSType)
	}
	want := []string{
		"UUID=1111-2222|/boot|vfat",
		"LABEL=tank|/srv/nas/data|xfs",
		"/dev/sdc1|/srv/nas/weird|btrfs", // pass=7 是合法十进制:managed
		"tmpfs|/tmp|tmpfs",
		"\\weird|/esc|ext4", // \134 解码回字面反斜杠(escapeFstabField 的逆)
		"/dev/sdg1|/srv/my nas|vfat",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("FstabEntries mismatch:\n got: %q\nwant: %q", got, want)
	}
	if FstabEntries("# only a comment\n") != nil {
		t.Fatal("opaque-only content must yield no entries")
	}
}
