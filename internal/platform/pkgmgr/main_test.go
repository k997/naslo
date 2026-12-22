package pkgmgr

// Test harness (container/restic 同规): pure legs (argv policies, parsers,
// state machine, RunFunc-seamed driver) always run on every host; the REAL
// binary legs are gated on the host's tools (this Arch host exercises the
// pacman family for real; apt/dnf/zypper legs skip with a recorded reason).
//
// 确定性保证:TestMain 把六个工具全部注册——真机存在的用真绝对路径,缺席的
// 用绝对但不存在路径的 fake(假 bin 永不经 RunFunc 缝 spawn;唯一经真实
// spawn 的腿恰恰要用"bin 不存在 → EXEC_START_FAILED"这个事实)。这样
// ExecDriver 的类路由在每台宿主上都走得到 fake 脚本,测试不随宿主漂移。

import (
	"context"
	"os"
	"testing"

	"naslo/internal/executil"
)

// fakeBinPrefix is the absolute (and deliberately nonexistent) prefix for
// fake-registered binaries. Registration requires absolute paths; the
// RunFunc seam never spawns them.
const fakeBinPrefix = "/nonexistent/naslo-pkgmgr-fake"

var (
	realBins Bins
	haveReal = map[Family]bool{}
)

func TestMain(m *testing.M) {
	realBins = DefaultBins()
	// Idempotent with the package init(): a no-op for classes init() already
	// registered with the same real bins.
	RegisterClasses(realBins)
	CheckClassShape(realBins)

	// Fill the gaps with deterministic fakes so all twelve classes exist in
	// the test registry regardless of host.
	miss := Bins{
		AptGet:    fakeBin(realBins.AptGet, "apt-get"),
		DpkgQuery: fakeBin(realBins.DpkgQuery, "dpkg-query"),
		Dnf:       fakeBin(realBins.Dnf, "dnf"),
		Pacman:    fakeBin(realBins.Pacman, "pacman"),
		Zypper:    fakeBin(realBins.Zypper, "zypper"),
		Rpm:       fakeBin(realBins.Rpm, "rpm"),
	}
	RegisterClasses(miss)

	haveReal[Apt] = realBins.AptGet != ""
	haveReal[Dnf] = realBins.Dnf != ""
	haveReal[Pacman] = realBins.Pacman != ""
	haveReal[Zypper] = realBins.Zypper != ""
	os.Exit(m.Run())
}

// fakeBin returns the real path when present, else a fake absolute path.
func fakeBin(real string, name string) string {
	if real != "" {
		return real
	}
	return fakeBinPrefix + "/" + name
}

// needRealFamily skips the REAL-binary legs of one family.
func needRealFamily(t *testing.T, f Family) {
	t.Helper()
	if !haveReal[f] {
		t.Skipf("%s binary not available on this host (fake-driven legs cover the logic)", f)
	}
}

// realBin returns the registered REAL absolute binary of one family's probe
// class ("" when absent).
func realBin(f Family) string {
	switch f {
	case Apt:
		return realBins.AptGet
	case Dnf:
		return realBins.Dnf
	case Pacman:
		return realBins.Pacman
	case Zypper:
		return realBins.Zypper
	}
	return ""
}

// fakeRunner is the RunFunc-seam fake: scripted (Result, error) sequences
// per class, with a full call record (argv + env assertions ride on it).
type fakeRunner struct {
	byClass map[string][]scripted
	calls   []recordedCall
}

type scripted struct {
	res executil.Result
	err error
}

type recordedCall struct {
	class string
	args  []string
	env   []string
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{byClass: map[string][]scripted{}}
}

func (f *fakeRunner) add(class string, s ...scripted) *fakeRunner {
	f.byClass[class] = append(f.byClass[class], s...)
	return f
}

// runExec implements the RunFunc seam.
func (f *fakeRunner) runExec(_ context.Context, class string, args, env []string) (executil.Result, error) {
	f.calls = append(f.calls, recordedCall{class: class, args: append([]string(nil), args...), env: env})
	seq := f.byClass[class]
	if len(seq) == 0 {
		return executil.Result{ExitCode: 125, Stderr: []byte("fakeRunner: unexpected call to " + class)}, nil
	}
	s := seq[0]
	f.byClass[class] = seq[1:]
	return s.res, s.err
}
