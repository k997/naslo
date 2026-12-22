package protection

// external_discovery_parse_test.go — 发现行识别词形的钉测(naslo-dpt.9)。
// 选项表本身由 live 钉测对真二进制与 testdata 逐字对账;本文件钉的是
// 保守识别语义:可解析出源/目标的才 PARSED,任何 shell 会展开/重解释
// 的形状一律 OPAQUE(纯登记外部信息),宁可登记不可误parse。

import (
	"reflect"
	"testing"
)

func TestParseScriptLineRsyncWordForms(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		engine  string
		parsed  bool
		sources []string
		target  string
	}{
		{
			name: "plain mirror invocation", line: "rsync -a /srv/data /backup/data",
			engine: "rsync", parsed: true, sources: []string{"/srv/data"}, target: "/backup/data",
		},
		{
			name:   "absolute argv0 and clustered flags with quoted bound value",
			line:   "/usr/bin/rsync -avz --exclude='*.tmp' /a /b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "/b",
		},
		{
			name: "long option with separate value consumes it", line: "rsync --rsh ssh -a /a /b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "/b",
		},
		{
			name: "value-taking short in cluster consumes next word", line: "rsync -ae ssh /a /b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "/b",
		},
		{
			name: "remote destination word recorded verbatim", line: "rsync -a /a backup@nas:/vol/b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "backup@nas:/vol/b",
		},
		{
			name: "quoted path byte with space stays one word", line: "rsync -a '/data/my docs' /b",
			engine: "rsync", parsed: true, sources: []string{"/data/my docs"}, target: "/b",
		},
		{
			name: "leading shell assignment is transparent", line: "BW=5000 rsync -a /a /b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "/b",
		},
		{
			name: "unknown long with bound value keeps argv deterministic", line: "rsync --future-flag=1 -a /a /b",
			engine: "rsync", parsed: true, sources: []string{"/a"}, target: "/b",
		},
		{
			name: "single positional is outside rsync usage", line: "rsync --list-only /srv/data",
			engine: "rsync", parsed: false,
		},
		{
			name: "unquoted variable expansion is unknowable", line: "rsync -a $SRC /b",
			engine: "", parsed: false,
		},
		{
			name: "command substitution anywhere poisons the line", line: "rsync -a /a `mktemp -d`",
			engine: "", parsed: false,
		},
		{
			name: "redirection is not a plain invocation", line: "rsync -a /a /b >> /var/log/rsync.log",
			engine: "", parsed: false,
		},
		{
			name: "unquoted glob positional is unknowable", line: "rsync -a /srv/*.log /b",
			engine: "rsync", parsed: false,
		},
		{
			name: "unquoted glob option value is unknowable", line: "rsync -a --exclude /srv/*.log /a /b",
			engine: "rsync", parsed: false,
		},
		{
			name: "unknown long without bound value is ambiguous", line: "rsync --mystery /a /b",
			engine: "rsync", parsed: false,
		},
		{
			name: "unknown short flag is outside the pinned table", line: "rsync -Z -a /a /b",
			engine: "rsync", parsed: false,
		},
		{
			name: "value-taking short as last missing token is ambiguous", line: "rsync -a -e /a /b",
			engine: "rsync", parsed: false,
		},
		{
			name: "unbalanced quote is unknowable", line: "rsync -a '/data /b",
			engine: "", parsed: false,
		},
		{
			name: "trailing backslash means the line continues elsewhere", line: "rsync -a /a /b \\",
			engine: "", parsed: false,
		},
		{
			name: "wrapper commands are not transparent", line: "sudo rsync -a /a /b",
			engine: "", parsed: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := parseScriptLine(tc.line)
			if f.engine != tc.engine || f.parsed != tc.parsed {
				t.Fatalf("parse(%q) = engine=%q parsed=%v, want engine=%q parsed=%v",
					tc.line, f.engine, f.parsed, tc.engine, tc.parsed)
			}
			if tc.parsed && (!reflect.DeepEqual(f.sources, tc.sources) || f.target != tc.target) {
				t.Fatalf("parse(%q) sources=%#v target=%q, want %#v/%q",
					tc.line, f.sources, f.target, tc.sources, tc.target)
			}
		})
	}
}

func TestParseScriptLineResticWordForms(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		engine  string
		sub     string
		parsed  bool
		sources []string
		target  string
	}{
		{
			name: "repo flag before subcommand", line: "restic -r /srv/repo backup /etc",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/etc"}, target: "/srv/repo",
		},
		{
			name: "repo long flag after subcommand", line: "restic backup --repo /srv/repo /data",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data"}, target: "/srv/repo",
		},
		{
			name:   "bound repo value and backup-only short option",
			line:   "restic backup -e '*.cache' --repo=/srv/repo /data /var",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data", "/var"}, target: "/srv/repo",
		},
		{
			name: "global value flag before backup", line: "restic --password-file /etc/pw backup -r /repo /data",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data"}, target: "/repo",
		},
		{
			name: "backup-only no-value flag", line: "restic -r /repo backup --exclude-caches /data",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data"}, target: "/repo",
		},
		{
			name: "env-repo face: repo word absent from the line", line: "restic backup /data",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data"}, target: "",
		},
		{
			name: "non-backup subcommand is understood as an observation", line: "restic snapshots -r /repo",
			engine: "restic", sub: "snapshots", parsed: true, target: "/repo",
		},
		{
			name: "unknown subcommand word is opaque", line: "restic timetravel /data",
			engine: "restic", parsed: false,
		},
		{
			// The subcommand word is already recognized when the bad flag
			// follows it: the row carries engine+sub with State OPAQUE.
			name: "unknown backup short flag is opaque", line: "restic backup -Z /data",
			engine: "restic", sub: "backup", parsed: false,
		},
		{
			name: "bare restic has no task shape", line: "restic --help",
			engine: "restic", parsed: false,
		},
		{
			name: "leading assignment is transparent", line: "RESTIC_PASSWORD_FILE=/etc/pw restic -r /repo backup /data",
			engine: "restic", sub: "backup", parsed: true, sources: []string{"/data"}, target: "/repo",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := parseScriptLine(tc.line)
			if f.engine != tc.engine || f.sub != tc.sub || f.parsed != tc.parsed {
				t.Fatalf("parse(%q) = engine=%q sub=%q parsed=%v, want engine=%q sub=%q parsed=%v",
					tc.line, f.engine, f.sub, f.parsed, tc.engine, tc.sub, tc.parsed)
			}
			if tc.parsed && (!reflect.DeepEqual(f.sources, tc.sources) || f.target != tc.target) {
				t.Fatalf("parse(%q) sources=%#v target=%q, want %#v/%q",
					tc.line, f.sources, f.target, tc.sources, tc.target)
			}
		})
	}
}

func TestParseScriptLineRcloneWordIsRecognizedNeverParsed(t *testing.T) {
	// 本机无 rclone(2026-10-08 如实):词在案,词形未钉——永不解析,
	// 永不冒充其他工具(borg 先例,纪律 7/9)。
	f := parseScriptLine("rclone sync /a remote:b")
	if f.engine != DiscoveryEngineRclone || f.parsed {
		t.Fatalf("rclone line = engine=%q parsed=%v, want recognized and opaque", f.engine, f.parsed)
	}
	f = parseScriptLine("/usr/bin/rclone serve webdav /data")
	if f.engine != DiscoveryEngineRclone || f.parsed {
		t.Fatalf("rclone serve line = engine=%q parsed=%v", f.engine, f.parsed)
	}
}

func TestParseScriptLineUnrelatedCommandsAreNotRows(t *testing.T) {
	for _, line := range []string{
		"/usr/bin/paccache -r $PACCACHE_ARGS", // 宿主真实 unit 词形(testdata/units-real)
		"tar -czf /backup/etc.tgz /etc",
		"curl -s https://example.invalid/ping",
	} {
		if f := parseScriptLine(line); f.engine != "" {
			t.Fatalf("parse(%q) engine=%q, want no row (counted only)", line, f.engine)
		}
	}
}

func TestSplitCrontabLine(t *testing.T) {
	cases := []struct {
		name       string
		line       string
		userColumn bool
		schedule   string
		command    string
		ok         bool
	}{
		{"five fields plain", "0 2 * * * rsync -a /a /b", false, "0 2 * * *", "rsync -a /a /b", true},
		{"system flavor consumes the user column", "30 3 * * * root restic -r /r backup /d", true, "30 3 * * *", "restic -r /r backup /d", true},
		{"shortcut word", "@daily rsync -a /home/me /backup/me", false, "@daily", "rsync -a /home/me /backup/me", true},
		{"names steps and ranges", "0 */2 1-5 jan,dec mon rsync -a /a /b", false, "0 */2 1-5 jan,dec mon", "rsync -a /a /b", true},
		{"control character breaks the prefix into opaque", "0 2 * * *; rm -rf / rsync -a /a /b", false, "", "", false},
		{"no command is not a task line", "0 2 * * *", false, "", "", false},
		{"user column with no command is not a task line", "0 2 * * * root", true, "", "", false},
		{"empty line", "   ", false, "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			schedule, command, ok := splitCrontabLine(tc.line, tc.userColumn)
			if ok != tc.ok || schedule != tc.schedule || (ok && command != tc.command) {
				t.Fatalf("split(%q, userColumn=%v) = (%q, %q, %v), want (%q, %q, %v)",
					tc.line, tc.userColumn, schedule, command, ok, tc.schedule, tc.command, tc.ok)
			}
		})
	}
}
