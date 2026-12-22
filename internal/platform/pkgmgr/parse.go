package pkgmgr

// 输出解析(逐家钉真实格式;fixtures 与真机竖切腿互证,lessons:后端行为
// 差异实机钉死,不凭文档想象)。每个解析器只回答两个纯问题:
//
//	parseProbe — 这段 --version 输出里有没有可解释的版本?(ok=false = 不可
//	            解释,驱动层据此给 probe unknown,绝不冒充 available)
//	parseQuery — 这段查询输出能否决定"已装/未装"?(ok=false = 不可解释,
//	            驱动层给 typed 观察错误,绝不折叠成未安装)
//
// 约定:被截断的采集(Truncated)不是证据——驱动层先拒截断,解析器只看完整
// 输出。exit≠0 的"未安装"判定靠 notFoundMarker 的 stderr/stdout 标记词,
// 逐家字面钉死(各家真实措辞见各 marker)。

import (
	"fmt"
	"regexp"
	"strings"
)

// --- probe parsing ---------------------------------------------------------

var (
	// apt-get --version: "apt 2.6.1 (amd64)" (first line).
	aptVersionRe = regexp.MustCompile(`(?m)^apt (\S+)`)
	// dnf --version: Rocky/RHEL dnf4 prints a bare version followed by its
	// Installed dnf package row; dnf5 uses `dnf5 version ...`. Other output
	// shapes stay UNKNOWN until captured from a supported real binary.
	dnf4InstalledVersionRe = regexp.MustCompile(`(?m)^(\d+(?:\.\d+)+)\n[ \t]+Installed:[ \t]+dnf-0:`)
	dnf5VersionRe          = regexp.MustCompile(`(?m)^dnf5 version (\S+)`)
	// pacman --version (ASCII-art banner):
	//   " .--.                  Pacman v6.0.2 - libalpm v13.0.2"
	pacmanVersionRe = regexp.MustCompile(`Pacman v(\S+)`)
	// zypper --version: "zypper 1.14.65".
	zypperVersionRe = regexp.MustCompile(`(?m)^zypper (\S+)`)
)

// parseProbe extracts the manager version from one family's --version
// stdout. ok=false means the output carries no interpretable version line —
// an existing-but-foreign/unparseable binary is an honest UNKNOWN, never a
// fabricated "available".
func parseProbe(f Family, stdout []byte) (version string, ok bool) {
	if len(stdout) == 0 {
		return "", false
	}
	pick := func(re *regexp.Regexp) (string, bool) {
		m := re.FindSubmatch(stdout)
		if m == nil {
			return "", false
		}
		return strings.TrimPrefix(string(m[1]), "v"), true
	}
	switch f {
	case Apt:
		return pick(aptVersionRe)
	case Dnf:
		if v, ok := pick(dnf4InstalledVersionRe); ok {
			return v, true
		}
		return pick(dnf5VersionRe)
	case Pacman:
		return pick(pacmanVersionRe)
	case Zypper:
		return pick(zypperVersionRe)
	default:
		return "", false
	}
}

// --- query parsing ---------------------------------------------------------

// notFoundMarker is the family's pinned "not installed" wording (exit 1):
//   - apt  (dpkg-query): "dpkg-query: no packages found matching <name>"
//   - dnf:               "Error: No matching Packages to list"  (dnf4)
//   - pacman:            "error: package '<name>' was not found"
//   - zypper (rpm -q):   "package <name> is not installed"
func notFoundMarker(f Family, name string) string {
	switch f {
	case Apt:
		return "no packages found matching"
	case Dnf:
		return "No matching Packages to list"
	case Pacman:
		return fmt.Sprintf("error: package '%s' was not found", name)
	case Zypper:
		return fmt.Sprintf("package %s is not installed", name)
	default:
		return ""
	}
}

// dnf5NotFoundMarker is dnf5's real not-found wording: lowercase "packages",
// pinned from Fedora 44 / dnf5 5.4.3.0 (`dnf list installed <absent>`, exact
// production argv; byte-level capture 2026-10-17). With repository files
// hidden in the isolated capture environment, the command exits 1, writes
// this marker after its repository prelude to STDERR, and leaves stdout empty.
// dnf4 wrote the capital-P form pinned above; dnf5 does not carry the "Error: "
// prefix. Both spellings are accepted (naslo-d1a 项10):
// without the dnf5 form the real host's honest "not installed" observation
// fell to the default OBSERVATION_STALE branch.
const dnf5NotFoundMarker = "No matching packages to list"

// looksNotFound reports whether an exit-1 run carries the family's pinned
// not-found wording on either stream. A name-specific marker is preferred
// (pacman/rpm name the package); the generic markers (apt/dnf) are accepted
// on the combined streams because those tools name nothing on refusal.
func looksNotFound(f Family, name string, stdout, stderr []byte) bool {
	combined := string(stdout) + "\n" + string(stderr)
	if f == Dnf && strings.Contains(combined, dnf5NotFoundMarker) {
		return true
	}
	return strings.Contains(combined, notFoundMarker(f, name))
}

// parseQuery decides "installed?" from one family's exit-0 query stdout.
// ok=false = uninterpretable output (the driver must NOT fold that into
// "not installed" — an unexplained observation is a typed error, never a
// negative answer).
func parseQuery(f Family, name string, stdout []byte) (installed bool, ok bool) {
	if len(stdout) == 0 {
		return false, false
	}
	switch f {
	case Apt:
		// dpkg-query -f='${Status} ${Version}' prints exactly one line for
		// one name: "<want> ok <status> <version>".
		//   installed:       "install ok installed 7:6.0-7"  → true
		//   removed, config: "deinstall ok config-files 7:5.1" → false
		//   half-installed:  "install ok half-installed 1.0"  → ok=false
		//     (a broken half-state is NOT "not installed" — honest unknown)
		fields := strings.Fields(string(stdout))
		if len(fields) < 4 || fields[1] != "ok" {
			return false, false
		}
		switch fields[2] {
		case "installed":
			return true, true
		case "config-files", "not-installed":
			return false, true
		default:
			return false, false
		}
	case Dnf:
		// dnf list installed <name>:
		//   Installed Packages
		//   ffmpeg.x86_64         7:6.0-7.fc40      @fedora
		// The nevra column is "<name>.<arch>" (or exactly <name> for noarch
		// faces); a matching first column decides, the rest is columns.
		for _, line := range strings.Split(string(stdout), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "Installed Packages") {
				continue
			}
			first := strings.Fields(line)[0]
			if first == name || strings.HasPrefix(first, name+".") {
				return true, true
			}
		}
		return false, false
	case Pacman:
		// pacman -Q <name>: "<name> <version>" (version may carry an epoch
		// "2:6.0-8"); the first field must ECHO the queried name.
		fields := strings.Fields(string(stdout))
		if len(fields) < 2 || fields[0] != name {
			return false, false
		}
		return true, true
	case Zypper:
		// rpm -q <name>: one line "<name>-<version>-<release>.<arch>"; the
		// boundary is the first '-' AFTER the full name (a prefix collision
		// like name="lib" vs package "libfoo" must not match). A bare
		// "<name>" line is not the default rpm -q format and stays
		// uninterpreted (fail-closed: accept less, never more).
		for _, line := range strings.Split(strings.TrimSpace(string(stdout)), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), name+"-") {
				return true, true
			}
		}
		return false, false
	default:
		return false, false
	}
}
