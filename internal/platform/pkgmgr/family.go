package pkgmgr

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// Family is one supported host package-manager family. The four families
// are the ticket's declared surface; anything else is not a silent
// extension but a new decision.
type Family string

const (
	Apt    Family = "apt"    // Debian/Ubuntu: apt-get (install/probe), dpkg-query (query)
	Dnf    Family = "dnf"    // Fedora/RHEL: dnf
	Pacman Family = "pacman" // Arch: pacman
	Zypper Family = "zypper" // openSUSE: zypper (install/probe), rpm (query)
)

// familyOrder is the canonical enumeration AND the deterministic selection
// order: when several managers are available the first one in this order is
// the selected manager, and the choice is surfaced in the prompt (the user
// sees which manager will run — no silent anything). The order is fixed
// package precedence and does not infer a manager from the host distro.
var familyOrder = []Family{Apt, Dnf, Pacman, Zypper}

// validFamily reports whether f is one of the four declared families.
func validFamily(f Family) bool {
	for _, want := range familyOrder {
		if f == want {
			return true
		}
	}
	return false
}

// packageNamePattern is the conservative package-name alphabet shared by all
// four families' argv policies: an alphanumeric first byte, then letters,
// digits and [._+-], at most 128 bytes. It refuses leading '-' (flag-shaped),
// whitespace, NUL, shell metacharacters and '~' (a version rune, never a
// name rune). The four managers' real alphabets differ; the whitelist takes
// the conservative intersection — a name outside it is refused pre-spawn,
// never passed through.
var packageNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)

// ValidatePackageName is the pure shape check behind every package-name slot
// in this package (argv policies and the flow's dependency declarations; no
// filesystem, no environment — the ArgvPolicy contract).
func ValidatePackageName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("package name must not be empty")
	case len(name) > 128:
		return fmt.Errorf("package name exceeds 128 bytes")
	case strings.ContainsRune(name, 0):
		return fmt.Errorf("package name must not contain NUL")
	case !packageNamePattern.MatchString(name):
		return fmt.Errorf("package name %q is outside the pinned alphabet ([A-Za-z0-9] then [A-Za-z0-9._+-])", name)
	}
	return nil
}

// Bins is the absolute-path set the command classes bind to (assembly
// resolves it; an empty field = the tool is absent and its classes simply do
// not register — uses answer the typed EXEC_CLASS_UNREGISTERED).
type Bins struct {
	AptGet    string // apt.probe / apt.install
	DpkgQuery string // apt.query
	Dnf       string // dnf.probe / dnf.query / dnf.install
	Pacman    string // pacman.probe / pacman.query / pacman.install
	Zypper    string // zypper.probe / zypper.install
	Rpm       string // zypper.query
}

// DefaultBins resolves the six tools to absolute paths with exec.LookPath.
// An unresolved tool stays "" (not an error): the absence of a manager on
// this host is an observation the probe reports honestly, never a failure.
func DefaultBins() Bins {
	look := func(name string) string {
		p, err := exec.LookPath(name)
		if err != nil {
			return ""
		}
		return p
	}
	return Bins{
		AptGet:    look("apt-get"),
		DpkgQuery: look("dpkg-query"),
		Dnf:       look("dnf"),
		Pacman:    look("pacman"),
		Zypper:    look("zypper"),
		Rpm:       look("rpm"),
	}
}
