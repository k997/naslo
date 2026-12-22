package executil

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
)

// Stream is one STARTED subprocess whose stdout is consumed WHILE the child
// runs — the bounded data plane (旧仓 NX-0469: large outputs are never
// materialized whole). Stdout rides an os.Pipe: the consumer reads it to EOF
// (the child's exit delivers EOF on its own — the parent holds no write-end
// copy), then calls Wait to reap the child, fold the exit into the same
// typed outcome face as Run (the shared classify contract), and release the
// read-end fd. A consumer that abandons early must Close Stdout itself.
// Wait is idempotent; the Result carries the bounded stderr capture and the
// observed exit code, not stdout.
type Stream struct {
	Stdout io.ReadCloser
	out    *os.File
	mu     sync.Mutex
	waited bool
	res    Result
	werr   error
	finish func() (Result, error)
}

// Wait reaps the child, classifies the exit exactly as Run does, and closes
// the read end of the stdout pipe. Call it after draining Stdout (EOF) or
// after closing Stdout to abandon; a second call answers the first reaping's
// result. The close lives HERE — in the consumer's goroutine, strictly after
// the consumer's last Read on Stdout — never in the reaper goroutine:
// closing the os.File concurrently with a blocked Read wakes that Read with
// "file already closed" instead of the EOF the child's exit already
// guarantees (the read-close race, naslo-99h).
func (s *Stream) Wait() (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.waited {
		s.res, s.werr = s.finish()
		// Abandon (Stdout already closed) answers a no-op error here;
		// os.File.Close is safe to call twice.
		_ = s.out.Close()
		s.waited = true
	}
	return s.res, s.werr
}

// Start launches one registered command class with its stdout available as a
// live pipe. Same discipline as Run: argv whitelist, minimal explicit
// environment, per-class timeout + WaitDelay, the typed kill contract on
// Wait. The kernel-level os.Pipe (not io.Pipe) is the point: closing the
// read end makes the producer die on EPIPE (docs/lessons/concurrency.md §2,
// NX-0466) — an abandoned stream never hangs the child.
func Start(ctx context.Context, className string, args []string, env []string) (*Stream, error) {
	c, err := lookupClass(className)
	if err != nil {
		return nil, err
	}
	if err := c.Args(args); err != nil {
		return nil, argvRejected(c, err)
	}
	childEnv, err := c.buildEnv(env)
	if err != nil {
		return nil, err
	}
	timeout := c.timeout()
	runCtx, cancel := context.WithTimeout(ctx, timeout)

	cmd := exec.CommandContext(runCtx, c.Bin, args...)
	cmd.Env = childEnv
	setChildProcAttr(cmd)
	cmd.WaitDelay = c.waitDelay()
	stderr := &boundedBuffer{limit: c.stderrLimit()}
	cmd.Stderr = stderr

	pr, pw, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, startFailed(c, err)
	}
	cmd.Stdout = pw

	type reaped struct {
		res Result
		err error
	}
	started := make(chan error, 1)
	done := make(chan reaped, 1)
	go func() {
		// The spawning thread stays locked for the child's WHOLE life:
		// Pdeathsig fires on spawning-thread death, so the lock makes the
		// signal mean "the process died", never a runtime thread exit.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			// The child never existed: no consumer ever gets the Stream,
			// so both pipe ends can be closed here without racing a reader.
			pw.Close()
			pr.Close()
			started <- err
			close(done)
			return
		}
		// The parent keeps no write-end copy: the read side sees EOF exactly
		// when the child is done — the kernel delivers it to a consumer
		// parked in Read, so nothing here needs to close the read end.
		pw.Close()
		started <- nil
		werr := cmd.Wait()
		// The read end is NOT closed here: closing it concurrently with the
		// consumer's in-flight Read makes that Read wake with "file already
		// closed" instead of EOF (the read-close race, naslo-99h). The
		// consumer's goroutine releases it in Wait, strictly after its last
		// Read (drain-then-Wait is the contract).
		res := Result{Stderr: stderr.buf.Bytes(), Truncated: stderr.overflow}
		out, outErr := classify(ctx, runCtx, timeout, c, res, werr)
		done <- reaped{out, outErr}
	}()
	if err := <-started; err != nil {
		cancel()
		return nil, spawnRefusal(c, ctx, runCtx, timeout, err)
	}
	s := &Stream{Stdout: pr, out: pr}
	s.finish = func() (Result, error) {
		r := <-done
		cancel() // release the timeout child-context once the child is reaped
		return r.res, r.err
	}
	return s, nil
}
