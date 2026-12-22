package backupscan

// scan_test.go — 通道竖切(纪律 9):真实 systemd unit 词形
// (testdata/units-real,宿主逐字节拷贝)+ 真实格式词合成的 fixture
// (Unit= 字段路由、ExecStart 续行;本宿主无真实样本,PROVENANCE 如实
// 登记合成事实)。rclone 通道与宿主真值(LookPath)一致性钉死:缺席
// 如实 BINARY_ABSENT,在场如实 PARSER_UNPINNED,两种状态都零行。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/protection"
)

// 编译期端口断言:通道形状必须逐字满足域的 DiscoverySource 端口
// (装配注入的正是这些值;域永不 import 本包,方向只此一条)。
var (
	_ protection.DiscoverySource = systemdTimerSource{}
	_ protection.DiscoverySource = crontabSource{}
	_ protection.DiscoverySource = scriptFilesSource{}
	_ protection.DiscoverySource = rcloneSource{}
)

func statusOf(t *testing.T, src protection.DiscoverySource) ([]protection.DiscoveredLine, protection.DiscoveryStatus) {
	t.Helper()
	lines, st, err := src.Scan(context.Background())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return lines, st
}

// copyRealUnits stages the byte-identical real unit samples into the tree.
func copyRealUnits(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir("testdata/units-real")
	if err != nil {
		t.Fatalf("read testdata/units-real: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join("testdata/units-real", e.Name()))
		if err != nil {
			t.Fatalf("read real unit: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o644); err != nil {
			t.Fatalf("stage real unit: %v", err)
		}
	}
}

// writeFixtureUnit writes a synthesized unit (real format words, clearly
// fixture-named — see testdata/units-real/PROVENANCE).
func writeFixtureUnit(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture unit %s: %v", name, err)
	}
}

const fixtureRsyncTimer = `[Unit]
Description=fixture: nightly rsync mirror (synthesized from real unit format words)

[Timer]
OnCalendar=*-*-* 02:30:00
Unit=naslo-fixture-rsync-target.service

[Install]
WantedBy=timers.target
`

const fixtureRsyncService = `[Unit]
Description=fixture: rsync mirror target (synthesized; the continuation backslash is the real systemd word form)

[Service]
Type=oneshot
ExecStart=/usr/bin/rsync -a --exclude='*.tmp' \
    /srv/data /backup/data
`

const fixtureResticTimer = `[Unit]
Description=fixture: nightly restic backup (synthesized)

[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
`

const fixtureResticService = `[Unit]
Description=fixture: restic backup (synthesized)

[Service]
Type=oneshot
ExecStart=RESTIC_PASSWORD_FILE=/etc/naslo-fixture.pw /usr/local/bin/restic -r /srv/restic-repo backup /etc
`

func TestSystemdTimerChannelRealUnits(t *testing.T) {
	tree := t.TempDir()
	vendor := filepath.Join(tree, "usr", "lib", "systemd", "system")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatal(err)
	}
	copyRealUnits(t, vendor)

	// Override the channel dirs to the staged tree (byte-identical real units).
	lines, st := statusOf(t, SystemdTimerUnits(vendor))

	if !st.OK || st.Reason != protection.DiscoveryStatusAvailable {
		t.Fatalf("status = %+v, want AVAILABLE", st)
	}
	byOrigin := map[string][]string{}
	for _, l := range lines {
		byOrigin[filepath.Base(l.Origin)] = append(byOrigin[filepath.Base(l.Origin)], l.Line)
	}
	// Real paccache.service: the $VAR face must cross VERBATIM (the channel
	// never interprets; the domain marks it opaque).
	paccache := byOrigin["paccache.service"]
	if len(paccache) != 1 || paccache[0] != "/usr/bin/paccache -r $PACCACHE_ARGS" {
		t.Fatalf("paccache ExecStart = %#v, want the verbatim $PACCACHE_ARGS word form", paccache)
	}
	// Real archlinux-keyring: timer carries no Unit= → same-basename routing.
	wkd := byOrigin["archlinux-keyring-wkd-sync.service"]
	if len(wkd) != 1 || wkd[0] != "/usr/bin/archlinux-keyring-wkd-sync" {
		t.Fatalf("wkd ExecStart = %#v", wkd)
	}
	// Real fstrim: multi-flag long line crosses verbatim.
	fstrim := byOrigin["fstrim.service"]
	if len(fstrim) != 1 || !strings.HasPrefix(fstrim[0], "/usr/bin/fstrim --listed-in /etc/fstab:/proc/self/mountinfo") {
		t.Fatalf("fstrim ExecStart = %#v", fstrim)
	}
}

func TestSystemdTimerChannelFixtureUnitRefAndContinuation(t *testing.T) {
	tree := t.TempDir()
	etc := filepath.Join(tree, "etc", "systemd", "system")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureUnit(t, etc, "naslo-fixture-rsync.timer", fixtureRsyncTimer)
	writeFixtureUnit(t, etc, "naslo-fixture-rsync-target.service", fixtureRsyncService)
	writeFixtureUnit(t, etc, "naslo-fixture-restic.timer", fixtureResticTimer)
	writeFixtureUnit(t, etc, "naslo-fixture-restic.service", fixtureResticService)
	// A timer whose service is absent: honestly noted, not invented.
	writeFixtureUnit(t, etc, "naslo-fixture-orphan.timer", fixtureResticTimer)

	lines, st := statusOf(t, SystemdTimerUnits(etc))
	if st.Reason != protection.DiscoveryStatusTruncated {
		t.Fatalf("status = %+v, want TRUNCATED (orphan note)", st)
	}
	if !strings.Contains(st.Detail, "naslo-fixture-orphan") {
		t.Fatalf("status detail = %q, want the orphan timer noted", st.Detail)
	}
	joined := map[string][]string{}
	for _, l := range lines {
		joined[filepath.Base(l.Origin)] = append(joined[filepath.Base(l.Origin)], l.Line)
	}
	eqWords := func(a, b string) bool {
		return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
	}
	// Unit= field routing + continuation join (real systemd word forms);
	// whitespace folding is systemd's, so the assertion compares words.
	want := "/usr/bin/rsync -a --exclude='*.tmp' /srv/data /backup/data"
	if got := strings.Join(joined["naslo-fixture-rsync-target.service"], "\n"); !eqWords(got, want) {
		t.Fatalf("rsync ExecStart = %q, want words of %q (Unit= routed, continuation joined)", got, want)
	}
	if got := strings.Join(joined["naslo-fixture-restic.service"], "\n"); got != fixtureResticServiceLine {
		t.Fatalf("restic ExecStart = %q, want %q", got, fixtureResticServiceLine)
	}
}

const fixtureResticServiceLine = "RESTIC_PASSWORD_FILE=/etc/naslo-fixture.pw /usr/local/bin/restic -r /srv/restic-repo backup /etc"

func TestCrontabChannelFlavors(t *testing.T) {
	sysDir := filepath.Join(t.TempDir(), "cron.d")
	usrDir := filepath.Join(t.TempDir(), "cron")
	for _, d := range []string{sysDir, usrDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sysFile := filepath.Join(sysDir, "naslo-fixture")
	usrFile := filepath.Join(usrDir, "root")
	sysBody := `# fixture crontab (system flavor)
MAILTO=root
30 3 * * * root /usr/local/bin/restic -r /srv/repo backup /etc
`
	usrBody := `# fixture crontab (user flavor)
@daily rsync -a /home/me /backup/me
`
	if err := os.WriteFile(sysFile, []byte(sysBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usrFile, []byte(usrBody), 0o644); err != nil {
		t.Fatal(err)
	}

	sys, user := DefaultCrontabLocations()
	if len(sys) == 0 || len(user) == 0 {
		t.Fatalf("default crontab locations are empty: %v / %v", sys, user)
	}
	lines, st := statusOf(t, Crontabs([]string{sysDir}, []string{usrDir}))
	if st.Reason != protection.DiscoveryStatusAvailable {
		t.Fatalf("status = %+v", st)
	}
	if len(lines) != 2 {
		t.Fatalf("lines = %#v, want exactly the two command lines", lines)
	}
	// The channel yields the RAW crontab lines verbatim; the schedule
	// prefix (and the user column) is the DOMAIN's split, not the channel's.
	if !lines[0].UserColumn || lines[0].Line != "30 3 * * * root /usr/local/bin/restic -r /srv/repo backup /etc" {
		t.Fatalf("system line = %+v", lines[0])
	}
	if lines[1].UserColumn || lines[1].Line != "@daily rsync -a /home/me /backup/me" {
		t.Fatalf("user line = %+v", lines[1])
	}

	// Absent inventory is an honest NO_FILES, not an error.
	lines, st = statusOf(t, Crontabs([]string{filepath.Join(t.TempDir(), "absent")}, nil))
	if len(lines) != 0 || st.OK || st.Reason != protection.DiscoveryStatusNoFiles {
		t.Fatalf("absent crontab: lines=%d status=%+v", len(lines), st)
	}

	// 空文件是零行事实,不是读错误(契约轮 2026-11):/etc/cron.d 下的空
	// 占位文件常见,修前 readCapped 把 (0, io.EOF) 当读错误上抛,整通道
	// 从 AVAILABLE 被降级为 TRUNCATED 并带 EOF note——覆盖度呈报失真。
	if err := os.WriteFile(filepath.Join(sysDir, "empty-placeholder"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	lines, st = statusOf(t, Crontabs([]string{sysDir}, nil))
	if len(lines) != 1 || !st.OK || st.Reason != protection.DiscoveryStatusAvailable {
		t.Fatalf("empty crontab file degraded the channel: lines=%d status=%+v (want the one real line, AVAILABLE)", len(lines), st)
	}
}

func TestScriptFilesChannel(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "backup.sh")
	if err := os.WriteFile(script, []byte("rsync -a /a /b\n/usr/bin/restic snapshots -r /repo\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "tool")
	if err := os.WriteFile(bin, []byte("ELF\x00binary..."), 0o755); err != nil {
		t.Fatal(err)
	}

	lines, st := statusOf(t, ScriptFiles(dir))
	if st.Reason != protection.DiscoveryStatusAvailable {
		t.Fatalf("status = %+v", st)
	}
	if !strings.Contains(st.Detail, "skipped-binary-files:1") {
		t.Fatalf("status detail = %q, want the binary skip counted", st.Detail)
	}
	if len(lines) != 2 {
		t.Fatalf("lines = %#v", lines)
	}

	// Empty inventory is an honest NO_FILES.
	lines, st = statusOf(t, ScriptFiles(filepath.Join(t.TempDir(), "absent")))
	if len(lines) != 0 || st.OK || st.Reason != protection.DiscoveryStatusNoFiles {
		t.Fatalf("absent scripts: lines=%d status=%+v", len(lines), st)
	}
}

// naslo-3pkb 红→绿钉:>cap 文件不得静默截断——readCapped 的截断信号
// 必须计入通道 notes → Status.Detail(与既有 TRUNCATED 语义合流),
// 行集仍是可读头部(发现面只登记不执行,尾巴丢弃要登记)。修前:
// 512KiB fixture 只产出前 256KiB 的行,Detail 空、Reason 仍 available。
func TestScriptFilesReadCapTruncationIsReported(t *testing.T) {
	dir := t.TempDir()
	const total = 512 << 10 // 512KiB,两倍于 maxFileBytes
	line := []byte("# filler line for the read-cap fixture\n")
	buf := make([]byte, 0, total)
	for len(buf) < total {
		buf = append(buf, line...)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.sh"), buf[:total], 0o755); err != nil {
		t.Fatal(err)
	}

	lines, st := statusOf(t, ScriptFiles(dir))
	if len(lines) == 0 {
		t.Fatal("the capped file must still register its readable head")
	}
	if !strings.Contains(st.Detail, filepath.Join(dir, "big.sh")+": truncated at 256KiB") {
		t.Fatalf("status detail = %q; want the per-file read-cap record", st.Detail)
	}
	if st.Reason != protection.DiscoveryStatusTruncated {
		t.Fatalf("status reason = %q; want TRUNCATED", st.Reason)
	}
}

// naslo-stbv 红→绿钉:单文件读错误(权限拒绝的 crontab/脚本被跳过)
// 不得让通道继续声明「盘点完整」(AVAILABLE)——外部备份发现面的诚实性
// 要求与 timer 通道对齐:读错误置降级状态(TRUNCATED),Detail 登记出错
// 文件。修前:err 分支只 append note,状态组装后仍 OK:true/AVAILABLE,
// 漏掉 cron 里的 restic 任务 → 不被发现。
func TestUnreadableFileDegradesChannelStatus(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads through 0000 modes; the permission-denied leg needs a non-root euid")
	}
	t.Run("crontab", func(t *testing.T) {
		sysDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(sysDir, "readable"), []byte("30 3 * * * root /usr/bin/true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		denied := filepath.Join(sysDir, "denied")
		if err := os.WriteFile(denied, []byte("30 4 * * * root /usr/local/bin/restic backup /etc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(denied, 0o000); err != nil {
			t.Fatal(err)
		}

		lines, st := statusOf(t, Crontabs([]string{sysDir}, nil))
		if st.Reason != protection.DiscoveryStatusTruncated {
			t.Fatalf("crontab status = %+v, want TRUNCATED (权限拒绝的文件被跳过,盘点不完整)", st)
		}
		if !strings.Contains(st.Detail, denied) {
			t.Fatalf("status detail = %q, want the unreadable file named", st.Detail)
		}
		if len(lines) != 1 {
			t.Fatalf("lines = %#v, want the readable file's line only", lines)
		}
	})
	t.Run("script", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "readable.sh"), []byte("/usr/bin/true\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		denied := filepath.Join(dir, "denied.sh")
		if err := os.WriteFile(denied, []byte("/usr/local/bin/restic snapshots\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(denied, 0o000); err != nil {
			t.Fatal(err)
		}

		lines, st := statusOf(t, ScriptFiles(dir))
		if st.Reason != protection.DiscoveryStatusTruncated {
			t.Fatalf("script status = %+v, want TRUNCATED (权限拒绝的文件被跳过,盘点不完整)", st)
		}
		if !strings.Contains(st.Detail, denied) {
			t.Fatalf("status detail = %q, want the unreadable file named", st.Detail)
		}
		if len(lines) != 1 {
			t.Fatalf("lines = %#v, want the readable file's line only", lines)
		}
	})
}

func TestRcloneChannelMatchesHostTruth(t *testing.T) {
	_, lookErr := exec.LookPath("rclone")
	lines, st := statusOf(t, RcloneConfig())
	if len(lines) != 0 {
		t.Fatalf("rclone channel must never invent rows, got %#v", lines)
	}
	if lookErr != nil {
		// 实机缺席如实登记(2026-10-08 本机无 rclone):BINARY_ABSENT。
		if st.OK || st.Reason != protection.DiscoveryStatusBinaryAbsent {
			t.Fatalf("rclone absent: status = %+v, want BINARY_ABSENT", st)
		}
	} else {
		if st.OK || st.Reason != protection.DiscoveryStatusParserUnpinned {
			t.Fatalf("rclone present: status = %+v, want PARSER_UNPINNED", st)
		}
	}
	t.Logf("rclone channel status: reason=%s detail=%s", st.Reason, st.Detail)
}
