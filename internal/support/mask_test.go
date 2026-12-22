package support

// mask_test.go — choke 点正则 mask 钉测(identity-security.md §5 第 3
// 条):路径/IPv4/IPv6 各至少 3 例,含「内嵌点分段被 IP 规则肢解」的
// 反例(证明路径先跑),与「时间戳不被误伤」的负例。

import "testing"

func TestMaskErrorTextPaths(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"absolute path", "open /home/alice/secret/notes.txt: permission denied",
			"open <path>: permission denied"},
		{"var path", "stat /var/lib/naslo/control.db failed: no such file",
			"stat <path> failed: no such file"},
		{"relative path", "walk var/log/journal: read error",
			"walk <path>: read error"},
		// 反例(路径先跑的存证):IP 形态嵌在路径中。路径先跑 → 整段
		// 路径一次消失;若 IP 先跑会肢解成 /mnt/pool/<ip>/snap.conf。
		{"dotted segments inside path", "open /mnt/pool/10.0.0.9/snap.conf: no such file",
			"open <path>: no such file"},
	}
	for _, c := range cases {
		if got := MaskErrorText(c.in); got != c.want {
			t.Errorf("%s: MaskErrorText(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestMaskErrorTextIPv4(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"dial with port", "dial tcp 192.168.10.57:9100: connect: connection refused",
			"dial tcp <ip>:9100: connect: connection refused"},
		{"bare address", "upstream 10.0.0.1 unreachable", "upstream <ip> unreachable"},
		{"two addresses", "route 172.16.4.9 via 172.16.4.1", "route <ip> via <ip>"},
	}
	for _, c := range cases {
		if got := MaskErrorText(c.in); got != c.want {
			t.Errorf("%s: MaskErrorText(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
	// 负例:三段点分(语义版本)不是 IPv4,不得误伤。
	if got := MaskErrorText("version 1.2.3 built 20260504"); got != "version 1.2.3 built 20260504" {
		t.Errorf("semver must not be masked, got %q", got)
	}
}

func TestMaskErrorTextIPv6(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"full form", "dial tcp [2001:db8:0:0:0:0:0:1]:9100: refused",
			"dial tcp [<ip>]:9100: refused"},
		{"four segments", "peer fd00:1234:5678:9abc::1 offline", // ::1 尾段不完整,但前 4 段成词法命中
			"peer <ip>::1 offline"},
	}
	for _, c := range cases {
		if got := MaskErrorText(c.in); got != c.want {
			t.Errorf("%s: MaskErrorText(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
	// 负例(刻意 4+ 段的下界):三段时间戳放过。
	if got := MaskErrorText("retry at 12:34:56"); got != "retry at 12:34:56" {
		t.Errorf("timestamp must not be masked, got %q", got)
	}
}

func TestMaskedOutputNeverRetriggerRawFact(t *testing.T) {
	// mask 与 lint 共用同一组正则:mask 的输出必须不再带 raw 形态,
	// 否则 choke 点自己就会喂出整包拒绝。
	inputs := []string{
		"open /home/alice/secret/notes.txt: permission denied",
		"dial tcp 192.168.10.57:9100: connect: connection refused",
		"dial tcp [2001:db8:0:0:0:0:0:1]:9100: refused",
		"walk var/log/journal: read error",
	}
	for _, in := range inputs {
		masked := MaskErrorText(in)
		if rule := rawErrorFact(masked); rule != "" {
			t.Errorf("masked output still carries raw %s form: %q", rule, masked)
		}
	}
}
