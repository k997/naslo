package executil

import (
	"net/http"

	"naslo/internal/errs"
)

// The executil wire vocabulary (architecture.md §12 五类分辨 + 子进程特有
// 结局): pre-spawn refusals are decidable facts (argv/env outside the class
// whitelist, unknown class, start failure), kills are typed by cause
// (cancel/timeout/external signal), and a kill of a non-cancel-safe class is
// the one outcome the process layer can never observe — 结果不明, 禁止盲重试。
const (
	// CodeClassUnregistered: no command class carries this name (the request
	// named something the compile-time registry never declared).
	CodeClassUnregistered errs.Code = "EXEC_CLASS_UNREGISTERED"
	// CodeArgvRejected: argv outside the class's pinned shape. Pre-spawn,
	// provably zero subprocess side effects.
	CodeArgvRejected errs.Code = "EXEC_ARGV_REJECTED"
	// CodeEnvRejected: an environment key outside the class's whitelist
	// (per-class extensions; PATH/HOME are pinned constants). Pre-spawn,
	// provably zero effect.
	CodeEnvRejected errs.Code = "EXEC_ENV_REJECTED"
	// CodeStartFailed: the child process never existed (ENOENT/EACCES/pipe
	// setup): a configuration fact, provably no side effects.
	CodeStartFailed errs.Code = "EXEC_START_FAILED"
	// CodeCancelled: a KILLED cancel-safe class on caller cancellation — no
	// outcome observed, no side effects to reconcile.
	CodeCancelled errs.Code = "EXEC_CANCELLED"
	// CodeTimeout: a killed cancel-safe class at its per-class deadline.
	CodeTimeout errs.Code = "EXEC_TIMEOUT"
	// CodeKilled: a killed cancel-safe class by an EXTERNAL signal (OOM
	// killer, operator kill) — no outcome observed, nothing to reconcile.
	CodeKilled errs.Code = "EXEC_KILLED"
	// CodeUncertain: a killed NON-cancel-safe class (any cause): the side
	// effect extent is unprovable — re-observe, never blind-retry
	// (docs/lessons/concurrency.md §1/§3).
	CodeUncertain errs.Code = "EXEC_UNCERTAIN"
)

func init() {
	table := []struct {
		code   errs.Code
		status int
		retry  errs.RetryClass
	}{
		{CodeClassUnregistered, http.StatusInternalServerError, errs.Terminal},
		{CodeArgvRejected, http.StatusUnprocessableEntity, errs.Terminal},
		{CodeEnvRejected, http.StatusUnprocessableEntity, errs.Terminal},
		{CodeStartFailed, http.StatusInternalServerError, errs.Terminal},
		// A user-cancelled subprocess run is terminal for THIS attempt: the
		// requester re-issues deliberately, nothing auto-retries a cancellation.
		{CodeCancelled, http.StatusServiceUnavailable, errs.Terminal},
		// Timeouts and external kills of read-only classes are transient:
		// re-observation (re-run) is the defined recovery.
		{CodeTimeout, http.StatusGatewayTimeout, errs.RetryRead},
		{CodeKilled, http.StatusServiceUnavailable, errs.RetryRead},
		{CodeUncertain, http.StatusServiceUnavailable, errs.Uncertain},
	}
	for _, e := range table {
		errs.Declare(e.code)
		errs.Define(e.code, e.status, e.retry)
	}
}
