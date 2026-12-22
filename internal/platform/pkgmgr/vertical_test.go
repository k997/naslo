package pkgmgr

// REAL-binary vertical legs (container vertical_test 同规): the family's
// actual CLI is driven through the registered classes wherever the host has
// the tool — probe (already in commands_test), QUERY (read-only: the
// package-manager binary queries itself, always present when the binary
// exists), and the argv whitelist's PRE-SPAWN rejection (provably zero side
// effects). NO leg here ever installs anything.

import (
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// TestRealBinaryQuery drives the real query class twice: a package that
// must exist on the selected family reads installed; a package that
// cannot exist reads honestly absent via the family's pinned marker.
func TestRealBinaryQuery(t *testing.T) {
	for _, tc := range []struct {
		f         Family
		selfQuery bool // the manager queries itself
	}{
		// apt: the query class is dpkg-query; dpkg itself is always present
		// wherever dpkg-query is.
		{Apt, true},
		{Dnf, true},
		{Pacman, true},
		{Zypper, true}, // rpm -q glibc: glibc is always present where rpm is
	} {
		tc := tc
		t.Run(string(tc.f), func(t *testing.T) {
			needRealFamily(t, tc.f)
			d := NewExecDriver(nil)
			self := map[Family]string{Apt: "dpkg", Dnf: "rpm", Pacman: "pacman", Zypper: "glibc"}[tc.f]
			ok, err := d.QueryInstalled(t.Context(), tc.f, self)
			if err != nil || !ok {
				t.Fatalf("QueryInstalled(%s, %s) = (%v, %v), want (true, nil) — the tool queries itself", tc.f, self, ok, err)
			}
			const absent = "naslo-vertical-absent-package"
			ok, err = d.QueryInstalled(t.Context(), tc.f, absent)
			if err != nil || ok {
				t.Fatalf("QueryInstalled(%s, %s) = (%v, %v), want (false, nil) via the family not-found marker", tc.f, absent, ok, err)
			}
		})
	}
}

// TestRealBinaryArgvRejectedPreSpawn drives a REAL executil.Run with a
// flag-shaped name against the registered install class: the whitelist must
// refuse before spawn (EXEC_ARGV_REJECTED) — provably zero package-system
// contact, the negative half of the builder/policy dual-pin on a real face.
func TestRealBinaryArgvRejectedPreSpawn(t *testing.T) {
	for _, f := range familyOrder {
		f := f
		t.Run(string(f), func(t *testing.T) {
			needRealFamily(t, f)
			var prefix []string
			switch f {
			case Apt, Dnf:
				prefix = []string{"install", "-y"}
			case Pacman:
				prefix = []string{"-S", "--noconfirm"}
			case Zypper:
				prefix = []string{"--non-interactive", "install", "--auto-agree-with-licenses"}
			}
			_, err := executil.Run(t.Context(), installClass(f), append(prefix, "-flag-shaped-name"), nil)
			if !errs.Is(err, executil.CodeArgvRejected) {
				t.Fatalf("flag-shaped name must be rejected pre-spawn, got %v", err)
			}
		})
	}
}
