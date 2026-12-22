package pkgmgr

// 解析钉测:每家 probe ≥3 例、query ≥4 例,fixtures 逐字采用各家真实 CLI
// 的输出形状(lessons:后端行为差异实机钉死;真机竖切腿在装了对应工具的
// 宿主上与这些 fixtures 互证)。解析器只有两个纯回答:版本可解释/不可解释,
// 已装/未装/不可解释——"不可解释"绝不折叠成否定答案。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProbePerFamily(t *testing.T) {
	cases := []struct {
		f       Family
		stdout  string
		want    string
		wantOK  bool
		because string
	}{
		// --- apt (apt-get --version) ---
		{Apt, "apt 2.6.1 (amd64)\nSupported modules:\n*Verbatim module keeping", "2.6.1", true, "Debian 12 形状"},
		{Apt, "apt 3.0.1 (amd64)\nSupported modules:\n", "3.0.1", true, "Ubuntu 24.04+ 形状"},
		{Apt, "E: Invalid operation --version\n", "", false, "意外输出不可解释"},
		{Apt, "", "", false, "空输出不可解释"},

		// --- dnf (真实 Rocky dnf4 与 Fedora dnf5 字节见下方 fixture 钉测) ---
		{Dnf, "dnf5 version 5.1.0\n", "5.1.0", true, "dnf5 形状"},
		{Dnf, "usage: dnf [options] COMMAND\n\nList of Main Commands:\n", "", false, "usage 文本不可解释"},
		{Dnf, "", "", false, "空输出不可解释"},

		// --- pacman (ASCII-art 横幅) ---
		{Pacman, "\n .--.                  Pacman v6.0.2 - libalpm v13.0.2\n/ _.-' .-.  .-.  .-.   Copyright (C) 2006-2023 Pacman Development Team\n", "6.0.2", true, "pacman 6 横幅形状"},
		{Pacman, "\n .--.                  Pacman v7.0.0 - libalpm v15.0.0\n", "7.0.0", true, "pacman 7 横幅形状"},
		{Pacman, "error: unrecognized arguments: --version\n", "", false, "意外输出不可解释"},
		{Pacman, "", "", false, "空输出不可解释"},

		// --- zypper ---
		{Zypper, "zypper 1.14.65\n", "1.14.65", true, "openSUSE Leap 形状"},
		{Zypper, "zypper 1.9.16\n", "1.9.16", true, "老 openSUSE 形状"},
		{Zypper, "If you need help, type 'zypper help'.\n", "", false, "帮助文本不可解释"},
		{Zypper, "", "", false, "空输出不可解释"},
	}
	for _, tc := range cases {
		got, ok := parseProbe(tc.f, []byte(tc.stdout))
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("parseProbe(%s, %q) = (%q, %v), want (%q, %v) — %s",
				tc.f, tc.stdout, got, ok, tc.want, tc.wantOK, tc.because)
		}
	}
}

func TestParseQueryPerFamily(t *testing.T) {
	cases := []struct {
		f           Family
		name        string
		stdout      string
		wantInstall bool
		wantOK      bool
		because     string
	}{
		// --- apt (dpkg-query -f='${Status} ${Version}') ---
		{Apt, "ffmpeg", "install ok installed 7:6.0-7\n", true, true, "已装(带 epoch)"},
		{Apt, "ffmpeg", "deinstall ok config-files 7:5.1.6-5\n", false, true, "已卸载残留配置 = 未装"},
		{Apt, "ffmpeg", "install ok half-installed 1.0\n", false, false, "半装状态不可解释(诚实未知)"},
		{Apt, "libc6", "hold ok installed 2.36-9\n", true, true, "hold 但已装 = 已装"},
		{Apt, "ffmpeg", "wtf\n", false, false, "意外状态三元组不可解释"},

		// --- dnf (dnf list installed <name>) ---
		{Dnf, "ffmpeg", "Installed Packages\nffmpeg.x86_64            7:6.0-7.fc40         @fedora\n", true, true, "已装(nvra 列)"},
		{Dnf, "glibc", "Installed Packages\nglibc.x86_64            2.39-9.fc40          @fedora\nglibc-common.x86_64      2.39-9.fc40          @fedora\n", true, true, "已装(多行取匹配行)"},
		{Dnf, "ffmpeg", "Installed Packages\nffmpeg2.x86_64          5.1-1.fc40           @fedora\n", false, false, "名字前缀碰撞不匹配(ffmpeg2≠ffmpeg)"},
		{Dnf, "ffmpeg", "Installed Packages\n", false, false, "只有表头不可解释"},

		// --- pacman (pacman -Q <name>) ---
		{Pacman, "ffmpeg", "ffmpeg 2:6.0-8\n", true, true, "已装(带 epoch)"},
		{Pacman, "glibc", "glibc 2.39-1\n", true, true, "已装(普通版本)"},
		{Pacman, "ffmpeg", "ffmpeg2 1.0-1\n", false, false, "名字必须回显被查询名"},
		{Pacman, "ffmpeg", "ffmpeg\n", false, false, "缺版本列不可解释"},

		// --- zypper (rpm -q <name>) ---
		{Zypper, "ffmpeg", "ffmpeg-6.0-8.fc40.x86_64\n", true, true, "已装(nvra 单行)"},
		{Zypper, "glibc", "glibc-2.31-5.1.x86_64\n", true, true, "已装(openSUSE 形状)"},
		{Zypper, "lib", "libfoo-1.0-1.noarch\n", false, false, "名字边界钉死:lib 不匹配 libfoo-"},
		{Zypper, "ffmpeg", "ffmpeg\n", false, false, "无 -release 形状不可解释"},
	}
	for _, tc := range cases {
		got, ok := parseQuery(tc.f, tc.name, []byte(tc.stdout))
		if ok != tc.wantOK || got != tc.wantInstall {
			t.Errorf("parseQuery(%s, %q, %q) = (%v, %v), want (%v, %v) — %s",
				tc.f, tc.name, tc.stdout, got, ok, tc.wantInstall, tc.wantOK, tc.because)
		}
	}
}

// TestParseAptRealCaptures(naslo-9bh3,纪律 9):apt 族的 probe/query/
// not-found 真实字节钉测,样本为本包 testdata/ 的逐字节捕获——2026-10-13
// VM 节点 nas-b(Debian 13 trixie),apt 3.0.3 / dpkg-query 1.22.22,
// naslab 用户经 ./vm exec 场景同款通道;出处逐字见 testdata/README.md。
// 合成形状矩阵(上方两家四族)保持不变,真实字节与它互证。
func TestParseAptRealCaptures(t *testing.T) {
	readFixture := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("fixture %s: %v", name, err)
		}
		return raw
	}

	// probe:trixie 3.x 横幅(Supported modules 块,行尾无换行)。
	if v, ok := parseProbe(Apt, readFixture("apt-version.txt")); !ok || v != "3.0.3" {
		t.Fatalf("parseProbe(Apt, real apt-get --version) = (%q, %v), want (3.0.3, true)", v, ok)
	}

	// query 已装:dpkg-query 逐字行尾无换行,Fields 切词照常决定。
	got, ok := parseQuery(Apt, "smartmontools", readFixture("dpkg-query-installed.txt"))
	if !ok || !got {
		t.Fatalf("parseQuery(Apt, smartmontools, real stdout) = (%v, %v), want (true, true)", got, ok)
	}

	// not-found:stdout 为空(exit 1),措辞整行在 stderr。空 stdout 对
	// parseQuery 是不可解释——绝不折叠成"未安装";否定判定只能走
	// looksNotFound 的 marker 词。
	notFoundOut := readFixture("dpkg-query-notfound.out")
	if len(notFoundOut) != 0 {
		t.Fatalf("real not-found stdout = %q, want empty (the wording rides stderr)", notFoundOut)
	}
	if got, ok := parseQuery(Apt, "naslo-drill-absent-package", notFoundOut); ok || got {
		t.Fatalf("parseQuery on empty stdout = (%v, %v), want uninterpretable (false, false)", got, ok)
	}
	notFoundErr := readFixture("dpkg-query-notfound.err")
	if !looksNotFound(Apt, "naslo-drill-absent-package", notFoundOut, notFoundErr) {
		t.Fatalf("real dpkg-query stderr %q must read as not-found", notFoundErr)
	}
}

func readPkgCapture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return raw
}

func TestParseDnf4RealCaptures(t *testing.T) {
	if version, ok := parseProbe(Dnf, readPkgCapture(t, "dnf4-version.txt")); !ok || version != "4.14.0" {
		t.Fatalf("parseProbe(Dnf, real Rocky dnf4) = (%q, %v), want (4.14.0, true)", version, ok)
	}
	if installed, ok := parseQuery(Dnf, "dnf", readPkgCapture(t, "dnf4-installed.txt")); !ok || !installed {
		t.Fatalf("parseQuery(Dnf, dnf, real Rocky output) = (%v, %v), want (true, true)", installed, ok)
	}
	if stdout := readPkgCapture(t, "dnf4-notfound.stdout"); len(stdout) != 0 {
		t.Fatalf("real dnf4 not-found stdout = %q, want empty", stdout)
	}
	if !looksNotFound(Dnf, "naslo-vertical-absent-package", nil, readPkgCapture(t, "dnf4-notfound.stderr")) {
		t.Fatalf("real dnf4 not-found stderr was not recognized: %q", readPkgCapture(t, "dnf4-notfound.stderr"))
	}
}

// TestDnf5DialectIsPinnedFromRealBinary 钉住 naslo-d1a 项10 的 dnf5 方言,
// 证据为固定 Fedora 镜像摘要中的真实二进制(dnf5 5.4.3.0 / Fedora 44,
// /usr/bin/dnf -> dnf5,2026-10-17;准确使用生产 argv):
//   - `dnf list installed <缺席包>` exit 1,仓库提示与 not-found 措辞均在
//     STDERR,最后一行为小写 "No matching packages to list"(stdout 为空);
//     dnf4 的大写 "Packages" 形态不出现。方言未收时该形态落到 default
//     分支的 OBSERVATION_STALE——诚实但把"未安装"变成不可判。
//   - exit-0 正路径 stdout 首行是 "Installed packages"(小写 p;dnf4 为
//     大写 "Packages"):表头行不参与判定,nevra 列匹配照常决定。
func TestDnf5DialectIsPinnedFromRealBinary(t *testing.T) {
	if version, ok := parseProbe(Dnf, readPkgCapture(t, "dnf5-version.txt")); !ok || version != "5.4.3.0" {
		t.Fatalf("parseProbe(Dnf, real Fedora dnf5) = (%q, %v), want (5.4.3.0, true)", version, ok)
	}
	if looksNotFound(Dnf, "naslo-vertical-absent-package", readPkgCapture(t, "dnf5-notfound.stdout"),
		readPkgCapture(t, "dnf5-notfound.stderr")) == false {
		t.Errorf("dnf5 not-found dialect (real dnf5 stderr) must read as not-found; the unpinned form falls to OBSERVATION_STALE")
	}
	if looksNotFound(Dnf, "naslo-nonexistent-pkg-xyz",
		[]byte("some unrelated failure"), []byte("exit 1 for another reason")) {
		t.Errorf("unrelated dnf failure must NOT read as not-found via the dnf5 dialect")
	}
	installed, ok := parseQuery(Dnf, "dnf5", readPkgCapture(t, "dnf5-installed.txt"))
	if !ok || !installed {
		t.Errorf("parseQuery(Dnf, dnf5, real dnf5 stdout) = (%v, %v), want (true, true)", installed, ok)
	}
}

func TestParseZypperRealCaptures(t *testing.T) {
	if version, ok := parseProbe(Zypper, readPkgCapture(t, "zypper-version.txt")); !ok || version != "1.14.94" {
		t.Fatalf("parseProbe(Zypper, real openSUSE output) = (%q, %v), want (1.14.94, true)", version, ok)
	}
	if installed, ok := parseQuery(Zypper, "glibc", readPkgCapture(t, "zypper-installed.txt")); !ok || !installed {
		t.Fatalf("parseQuery(Zypper, glibc, real rpm output) = (%v, %v), want (true, true)", installed, ok)
	}
	if stdout := readPkgCapture(t, "zypper-notfound.stdout"); !strings.Contains(string(stdout), "package naslo-vertical-absent-package is not installed") {
		t.Fatalf("real rpm not-found stdout = %q", stdout)
	}
	if len(readPkgCapture(t, "zypper-notfound.stderr")) != 0 {
		t.Fatalf("real rpm not-found stderr must be empty, got %q", readPkgCapture(t, "zypper-notfound.stderr"))
	}
}

func TestNotFoundMarkersPerFamily(t *testing.T) {
	// 逐家钉"未安装"的标记词(各家真实措辞),looksNotFound 读合并流。
	markers := map[Family]string{
		Apt:    "dpkg-query: no packages found matching ffmpeg",
		Dnf:    "Error: No matching Packages to list",
		Pacman: "error: package 'ffmpeg' was not found",
		Zypper: "package ffmpeg is not installed",
	}
	for f, marker := range markers {
		if got := notFoundMarker(f, "ffmpeg"); got == "" || marker == "" {
			t.Fatalf("family %s must declare a not-found marker", f)
		}
		if !looksNotFound(f, "ffmpeg", nil, []byte(marker)) {
			t.Errorf("family %s: marker %q on stderr must read as not-found", f, marker)
		}
		if !looksNotFound(f, "ffmpeg", []byte("noise\n"+marker), nil) {
			t.Errorf("family %s: marker %q on stdout must read as not-found (combined streams)", f, marker)
		}
		if looksNotFound(f, "ffmpeg", []byte("some other failure"), []byte("exit 1 for another reason")) {
			t.Errorf("family %s: unrelated failure must NOT read as not-found", f)
		}
	}
}
