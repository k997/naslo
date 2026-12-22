package restic

// Test harness: the N-0568 family pins REAL child processes wherever the
// classification is what is under test (docs/lessons/concurrency.md §3:
// fake injection cannot expose classification errors). The real-binary
// legs are gated on exec.LookPath("restic"); the pure-logic legs
// (version lock, argv policies, manifest derivation, classification
// folding) always run.

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"naslo/internal/executil"
)

// resticBin is the resolved absolute restic binary ("" when absent —
// every real-restic leg skips then; pure legs are unaffected).
var resticBin string

// needRestic skips the real-restic legs when the binary is not provisioned.
func needRestic(t *testing.T) {
	t.Helper()
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
}

func TestMain(m *testing.M) {
	if p, err := exec.LookPath("restic"); err == nil {
		resticBin = p
		// Idempotent (Lookup-guarded): a no-op when the package init()
		// already registered.
		RegisterClasses(p)
	}
	registerTestClasses()
	os.Exit(m.Run())
}

func registerTestClasses() {
	sh, err := exec.LookPath("sh")
	if err != nil {
		fmt.Fprintf(os.Stderr, "restic tests: required binary sh not found: %v\n", err)
		os.Exit(1)
	}
	envBin, err := exec.LookPath("env")
	if err != nil {
		fmt.Fprintf(os.Stderr, "restic tests: required binary env not found: %v\n", err)
		os.Exit(1)
	}
	// N-0568 SIGKILL legs: real self-SIGKILL children (the 旧仓
	// `sh -c "kill -9 $$"` injection shape), one per cancel-safety
	// class — the provider's kill folding is driven end-to-end, never
	// faked.
	executil.Register(executil.Class{
		Name: "test.restic-selfkill-safe", Bin: sh,
		Args:    executil.ExactArgs("-c", "kill -9 $$"),
		Timeout: 30 * time.Second, CancelSafe: true,
	})
	executil.Register(executil.Class{
		Name: "test.restic-selfkill-unsafe", Bin: sh,
		Args:    executil.ExactArgs("-c", "kill -9 $$"),
		Timeout: 30 * time.Second, CancelSafe: false,
	})
	// Env canary face: prints the child environment (the minimal
	// explicit env + whitelist proof; RESTIC_PASSWORD is the provider
	// env key under test).
	executil.Register(executil.Class{
		Name: "test.restic-env", Bin: envBin, Args: executil.ExactArgs(),
		EnvKeys: []string{envPasswordKey}, Timeout: 30 * time.Second, CancelSafe: true,
	})
	// S3 env canary face (naslo-dpt.5): the object-storage credential
	// channels — the resolved access/secret pair rides the same minimal
	// explicit environment, never argv.
	executil.Register(executil.Class{
		Name: "test.restic-env-s3", Bin: envBin, Args: executil.ExactArgs(),
		EnvKeys: []string{envPasswordKey, envS3AccessKeyID, envS3SecretAccessKey},
		Timeout: 30 * time.Second, CancelSafe: true,
	})
	// 500-typed leg: a class whose binary cannot exist (the
	// engine-unavailable shape — the child never existed, provably
	// zero side effects, fixed 500).
	executil.Register(executil.Class{
		Name: "test.restic-missing-bin", Bin: "/nonexistent/restic-0568",
		Args: executil.ExactArgs("version"), Timeout: 30 * time.Second, CancelSafe: true,
	})
	// Timeout leg: the real restic version probe under a nanosecond
	// deadline — deterministic timeout classification (the deadline
	// always fires before execve), no race.
	if resticBin != "" {
		executil.Register(executil.Class{
			Name: "test.restic-version-tiny", Bin: resticBin,
			Args: executil.ExactArgs("version"), Timeout: time.Nanosecond, CancelSafe: true,
		})
	}
}
