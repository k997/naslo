package pkgmgr

// Fake 驱动测试(RunFunc 缝):脚本化各家真实格式的输出/退出码/typed kill,
// 驱动 ExecDriver 全链(argv 构造 → 类路由 → 解析 → 三态分类)。四家各有
// probe 三态、query 三态、install 三态的钉例;apt 的非交互 env 契约与
// 「未知结局绝不折叠」的负例在此钉死。真实二进制的竖切腿在 commands_test.go
// / flow_test.go 里按 LookPath 门控。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// typedKill builds the typed kill error shapes the registry hands out.
func typedKill(code errs.Code, class string) error {
	return errs.E(code,
		"executil: class "+class+" killed before exit (timeout after 15s): cancel-safe class, no side effects to reconcile",
		"class", class, "cause", "timeout after 15s")
}

// TestProbeTriStatePerFamily drives one family's probe through each verdict.
func TestProbeTriStatePerFamily(t *testing.T) {
	out := map[Family]string{ // the family's real --version fixture
		Apt:    "apt 2.6.1 (amd64)\n",
		Dnf:    "dnf5 version 5.4.3.0\n",
		Pacman: "Pacman v6.0.2 - libalpm v13.0.2\n",
		Zypper: "zypper 1.14.65\n",
	}
	for _, f := range familyOrder {
		f := f
		class := probeClass(f)
		t.Run(string(f)+"/available", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte(out[f])}})
			d := NewExecDriver(r.runExec)
			probes := d.Probe(t.Context())
			got := probes[indexOfFamily(probes, f)]
			if got.Status != ProbeAvailable || got.Version == "" || got.Note != "" {
				t.Errorf("probe = %+v, want available with version", got)
			}
		})
		t.Run(string(f)+"/unavailable-nonzero-exit", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 100, Stderr: []byte("broken toolchain\n")}})
			d := NewExecDriver(r.runExec)
			probes := d.Probe(t.Context())
			got := probes[indexOfFamily(probes, f)]
			if got.Status != ProbeUnavailable || !strings.Contains(got.Note, "100") {
				t.Errorf("probe = %+v, want unavailable with exit note", got)
			}
		})
		t.Run(string(f)+"/unknown-typed-kill", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{err: typedKill(executil.CodeTimeout, class)})
			d := NewExecDriver(r.runExec)
			probes := d.Probe(t.Context())
			got := probes[indexOfFamily(probes, f)]
			if got.Status != ProbeUnknown {
				t.Errorf("typed kill must be UNKNOWN (never folded into unavailable), got %+v", got)
			}
		})
		t.Run(string(f)+"/unknown-unparseable", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("hello world\n")}})
			d := NewExecDriver(r.runExec)
			probes := d.Probe(t.Context())
			got := probes[indexOfFamily(probes, f)]
			if got.Status != ProbeUnknown || !strings.Contains(got.Note, "unparseable") {
				t.Errorf("unparseable exit-0 output must be UNKNOWN, got %+v", got)
			}
		})
		t.Run(string(f)+"/unknown-truncated", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte(out[f]), Truncated: true}})
			d := NewExecDriver(r.runExec)
			probes := d.Probe(t.Context())
			got := probes[indexOfFamily(probes, f)]
			if got.Status != ProbeUnknown {
				t.Errorf("truncated capture must be UNKNOWN (无完整证据不下结论), got %+v", got)
			}
		})
	}
}

func indexOfFamily(ps []ProbeResult, f Family) int {
	for i := range ps {
		if ps[i].Family == f {
			return i
		}
	}
	return -1
}

// TestProbeEnumeratesCanonicalOrder: the probe table is always the four
// families in canonical order (the deterministic selection order rides on
// this).
func TestProbeEnumeratesCanonicalOrder(t *testing.T) {
	d := NewExecDriver(newFakeRunner().runExec)
	probes := d.Probe(t.Context())
	if len(probes) != len(familyOrder) {
		t.Fatalf("probe returned %d rows, want %d", len(probes), len(familyOrder))
	}
	for i, f := range familyOrder {
		if probes[i].Family != f {
			t.Errorf("probe row %d = %s, want %s (canonical order)", i, probes[i].Family, f)
		}
	}
}

// TestQueryTriStatePerFamily: yes / pinned-marker no / undecidable stays a
// typed error (never a silent negative).
func TestQueryTriStatePerFamily(t *testing.T) {
	yesOut := map[Family]string{
		Apt:    "install ok installed 7:6.0-7\n",
		Dnf:    "Installed Packages\nffmpeg.x86_64    7:6.0-7.fc40    @fedora\n",
		Pacman: "ffmpeg 2:6.0-8\n",
		Zypper: "ffmpeg-6.0-8.fc40.x86_64\n",
	}
	markerErr := map[Family]string{
		Apt:    "dpkg-query: no packages found matching ffmpeg\n",
		Dnf:    "Error: No matching Packages to list\n",
		Pacman: "error: package 'ffmpeg' was not found\n",
		Zypper: "package ffmpeg is not installed\n",
	}
	for _, f := range familyOrder {
		f := f
		class := queryClass(f)
		t.Run(string(f)+"/installed", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte(yesOut[f])}})
			d := NewExecDriver(r.runExec)
			ok, err := d.QueryInstalled(t.Context(), f, "ffmpeg")
			if err != nil || !ok {
				t.Errorf("QueryInstalled = (%v, %v), want (true, nil)", ok, err)
			}
		})
		t.Run(string(f)+"/absent-by-marker", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 1, Stderr: []byte(markerErr[f])}})
			d := NewExecDriver(r.runExec)
			ok, err := d.QueryInstalled(t.Context(), f, "ffmpeg")
			if err != nil || ok {
				t.Errorf("marked exit-1 must read (false, nil), got (%v, %v)", ok, err)
			}
		})
		t.Run(string(f)+"/exit1-without-marker-is-typed-error", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 1, Stderr: []byte("lock held by another process\n")}})
			d := NewExecDriver(r.runExec)
			ok, err := d.QueryInstalled(t.Context(), f, "ffmpeg")
			if ok || !errs.Is(err, errs.CodeObservationStale) {
				t.Errorf("unexplained exit-1 must be a typed observation error (never a negative), got (%v, %v)", ok, err)
			}
		})
		t.Run(string(f)+"/exit0-unparseable-is-typed-error", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("???")}})
			d := NewExecDriver(r.runExec)
			ok, err := d.QueryInstalled(t.Context(), f, "ffmpeg")
			if ok || !errs.Is(err, errs.CodeObservationStale) {
				t.Errorf("unparseable exit-0 must be a typed observation error, got (%v, %v)", ok, err)
			}
		})
		t.Run(string(f)+"/typed-kill-passthrough", func(t *testing.T) {
			r := newFakeRunner().add(class, scripted{err: typedKill(executil.CodeCancelled, class)})
			d := NewExecDriver(r.runExec)
			ok, err := d.QueryInstalled(t.Context(), f, "ffmpeg")
			if ok || !errs.Is(err, executil.CodeCancelled) {
				t.Errorf("typed kill must pass through untouched, got (%v, %v)", ok, err)
			}
		})
	}
}

// TestAptQueryRemovedButConfigured: the dpkg tri-state vocabulary —
// "deinstall ok config-files" is an honest NO (the package is not
// installed), never an error, never a yes.
func TestAptQueryRemovedButConfigured(t *testing.T) {
	r := newFakeRunner().add(ClassAptQuery,
		scripted{res: executil.Result{ExitCode: 0, Stdout: []byte("deinstall ok config-files 7:5.1.6-5\n")}})
	d := NewExecDriver(r.runExec)
	ok, err := d.QueryInstalled(t.Context(), Apt, "ffmpeg")
	if err != nil || ok {
		t.Errorf("config-files residue must read (false, nil), got (%v, %v)", ok, err)
	}
}

// TestInstallTriStateAndContracts: the install leg's full classification.
func TestInstallTriStateAndContracts(t *testing.T) {
	t.Run("succeeded-exit0", func(t *testing.T) {
		r := newFakeRunner().add(ClassAptInstall, scripted{res: executil.Result{ExitCode: 0}})
		d := NewExecDriver(r.runExec)
		out := d.Install(t.Context(), Apt, []string{"libc6"})
		if out.Phase != InstallSucceeded {
			t.Errorf("exit 0 = succeeded, got %+v", out)
		}
		// The apt non-interactive env contract rides the ONE whitelisted key.
		if len(r.calls) != 1 || len(r.calls[0].env) != 1 || r.calls[0].env[0] != "DEBIAN_FRONTEND=noninteractive" {
			t.Errorf("apt install env = %+v, want [DEBIAN_FRONTEND=noninteractive]", r.calls)
		}
		if want, _ := InstallArgs(Apt, []string{"libc6"}); !equalArgs(r.calls[0].args, want) {
			t.Errorf("apt install argv = %q, want %q", r.calls[0].args, want)
		}
	})
	t.Run("other-families-carry-no-env", func(t *testing.T) {
		for _, f := range []Family{Dnf, Pacman, Zypper} {
			r := newFakeRunner().add(installClass(f), scripted{res: executil.Result{ExitCode: 0}})
			d := NewExecDriver(r.runExec)
			if out := d.Install(t.Context(), f, []string{"glibc"}); out.Phase != InstallSucceeded {
				t.Fatalf("%s: %+v", f, out)
			}
			if len(r.calls[0].env) != 0 {
				t.Errorf("%s install env = %q, want none", f, r.calls[0].env)
			}
		}
	})
	t.Run("failed-nonzero-exit", func(t *testing.T) {
		r := newFakeRunner().add(ClassDnfInstall,
			scripted{res: executil.Result{ExitCode: 3, Stderr: []byte("GPG check FAILED\n")}})
		d := NewExecDriver(r.runExec)
		out := d.Install(t.Context(), Dnf, []string{"glibc"})
		if out.Phase != InstallFailed || !strings.Contains(out.Note, "GPG") {
			t.Errorf("exit 3 = failed with excerpt, got %+v", out)
		}
	})
	t.Run("uncertain-typed-kill", func(t *testing.T) {
		// The non-cancel-safe contract: a kill arrives as EXEC_UNCERTAIN and
		// lands UNCERTAIN — the only honest verdict for an interrupted
		// effect-emitting command.
		r := newFakeRunner().add(ClassPacmanInstall,
			scripted{err: errs.E(executil.CodeUncertain,
				"executil: class \"pkg.pacman.install\" killed before exit (caller cancelled): the class is not cancel-safe — side-effect extent is unproven, re-observe, never blind-retry",
				"class", ClassPacmanInstall)})
		d := NewExecDriver(r.runExec)
		out := d.Install(t.Context(), Pacman, []string{"glibc"})
		if out.Phase != InstallUncertain || !errs.Is(out.Err, executil.CodeUncertain) {
			t.Errorf("killed install must be UNCERTAIN with the typed cause, got %+v", out)
		}
	})
	t.Run("failed-start", func(t *testing.T) {
		r := newFakeRunner().add(ClassZypInstall,
			scripted{err: errs.E(executil.CodeStartFailed,
				"executil: class \"pkg.zypper.install\": executable could not be started", "class", ClassZypInstall)})
		d := NewExecDriver(r.runExec)
		out := d.Install(t.Context(), Zypper, []string{"glibc"})
		if out.Phase != InstallFailed || !errs.Is(out.Err, executil.CodeStartFailed) {
			t.Errorf("start failure = failed (provably zero effects), got %+v", out)
		}
	})
	t.Run("invalid-names-refused-prespaawn", func(t *testing.T) {
		r := newFakeRunner()
		d := NewExecDriver(r.runExec)
		out := d.Install(t.Context(), Apt, []string{"-flag-shaped"})
		if out.Phase != InstallFailed || !errs.Is(out.Err, errs.CodeSchemaInvalid) {
			t.Errorf("flag-shaped name must be a schema refusal, got %+v", out)
		}
		out = d.Install(t.Context(), Apt, nil)
		if out.Phase != InstallFailed || !errs.Is(out.Err, errs.CodeSchemaInvalid) {
			t.Errorf("empty batch must be a schema refusal, got %+v", out)
		}
		if len(r.calls) != 0 {
			t.Errorf("a pre-spawn refusal must reach the executor zero times, got %d calls", len(r.calls))
		}
	})
}

// TestExecDriverRealSpawnStartFailed is the ONE real-spawn fake leg: the
// fake bin path does not exist, so the real executor answers
// EXEC_START_FAILED and the driver folds it into a failed install — proving
// the seam end-to-end without touching any package state. Skips on hosts
// where the real tool exists (the class then carries the REAL binary).
func TestExecDriverRealSpawnStartFailed(t *testing.T) {
	if haveReal[Apt] {
		t.Skip("apt-get exists on this host; the ENOENT leg needs the fake bin class")
	}
	d := NewExecDriver(nil) // the REAL executor
	out := d.Install(context.Background(), Apt, []string{"libc6"})
	if out.Phase != InstallFailed || !errs.Is(out.Err, executil.CodeStartFailed) {
		t.Errorf("ENOENT spawn = failed start, got %+v", out)
	}
	var e *errs.Error
	if !errors.As(out.Err, &e) || e.Code != executil.CodeStartFailed {
		t.Errorf("expected EXEC_START_FAILED, got %v", out.Err)
	}
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
