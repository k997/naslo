package restic

// 版本探测 + 锁大版本(architecture.md §8.1 备份 Provider 资格)。
//
// 旧仓 PS-002 把参考引擎钉在 restic 0.19.x"精确补丁+构建来源"上;
// naslo 契约按 §8.1 收敛为"锁大版本":`restic version` 探测 → 系列
// 判定 → 不兼容 typed 拒绝。"大版本"的兼容单位:
//
//   - 0.x 系列(restic 现状):磁盘仓库格式版本随 minor 走,minor 即
//     兼容系列——"同系列不是兼容保证,跨系列绝不隐式兼容"(旧仓措辞);
//   - 1.x 及以上:major 即系列。
//
// 解析与判定都是纯函数,不依赖真二进制,可完整单测(N-0568 纯逻辑腿)。

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// PinnedSeries 是 M8 认证并锁定的引擎系列(旧仓 0.19 参考引擎的延续;
// 换绑属装配层,不改本常量即换契约)。
const PinnedSeries = "0.19"

// Version is one parsed restic release triple.
type Version struct {
	Major int
	Minor int
	Patch int
}

// String renders the canonical dotted form.
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Series names the compatibility series the version belongs to: "0.MINOR"
// for the 0.x line (minor carries the on-disk repo format — the legacy
// 0.19.x pin's compatibility unit), "MAJOR" from 1.0 up.
func (v Version) Series() string {
	if v.Major == 0 {
		return fmt.Sprintf("0.%d", v.Minor)
	}
	return strconv.Itoa(v.Major)
}

// versionWord matches the release triple on the second word of the
// `restic version` banner ("restic 0.19.1 compiled with go1.27.1 on
// linux/amd64").
var versionWord = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// ParseVersionOutput parses the `restic version` stdout. The banner shape
// is pinned: first word "restic", second word a bare x.y.z triple;
// anything else is a typed refusal (a binary that does not speak the
// banner is not the certified engine).
func ParseVersionOutput(out []byte) (Version, error) {
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[0] != "restic" {
		return Version{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("restic version: unparsable banner %q", strings.TrimSpace(string(out))))
	}
	m := versionWord.FindStringSubmatch(fields[1])
	if m == nil {
		return Version{}, errs.E(errs.CodeSchemaInvalid,
			"restic version: version word is not a bare x.y.z release", "version", fields[1])
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return Version{}, errs.E(errs.CodeSchemaInvalid,
			"restic version: numeric overflow in version word", "version", fields[1])
	}
	return Version{Major: major, Minor: minor, Patch: patch}, nil
}

// LockSeries decides the major-version lock: the probe must answer the
// pinned compatibility series, and a binary that does not is refused
// typed (UNSUPPORTED, Terminal) — never silently served, never a bare
// Go error.
func LockSeries(got Version, pinned string) error {
	if got.Series() != pinned {
		return errs.E(errs.CodeUnsupported,
			"the restic binary answers a version outside the certified series; refusing to serve it",
			"got", got.String(), "gotSeries", got.Series(), "certifiedSeries", pinned)
	}
	return nil
}
