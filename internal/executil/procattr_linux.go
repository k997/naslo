//go:build linux

package executil

import (
	"os/exec"
	"syscall"
)

// setChildProcAttr installs the SysProcAttr every child starts with:
// Pdeathsig SIGKILL — the child (and its fork descendants) can never
// outlive this process by more than the kernel's delivery; no supervisor-less
// orphan keeps serving after the parent died. The spawn+wait window runs on
// a locked OS thread (see Run/Start), so the signal means "this process
// died", never a random runtime thread exit.
func setChildProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Pdeathsig: syscall.SIGKILL,
	}
}

// signalOf names the signal behind an ExitError's wait status (the typed
// kill message; "signal" when the status is not a Unix wait status).
func signalOf(err *exec.ExitError) string {
	if ws, ok := err.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return ws.Signal().String()
	}
	return "signal"
}
