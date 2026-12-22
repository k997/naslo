//go:build !linux

package executil

import "os/exec"

// setChildProcAttr: the no-op stub keeps cross-compilation honest. The
// Pdeathsig posture is Linux-only (the project's execution target); the
// kill classification (ExitCode < 0 = signaled) and the typed codes are
// platform-independent.
func setChildProcAttr(cmd *exec.Cmd) {}

// signalOf has no Unix wait status to read on this platform.
func signalOf(err *exec.ExitError) string { return "signal" }
