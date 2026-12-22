package executil

// The STREAMING face pins (ported shape-for-shape from 旧仓
// rclone_runner_test.go, the NX-0469/IDP-12/NX-0463 suite): the SAME typed
// kill contract through Wait, real children, real kernel pipes.

import (
	"bufio"
	"context"
	"io"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestStreamObservedExitPassesThrough(t *testing.T) {
	s, err := Start(context.Background(), "test.sh-c",
		[]string{"-c", "printf streamed-bytes; exit 3"}, nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	b, rerr := io.ReadAll(s.Stdout)
	if rerr != nil || string(b) != "streamed-bytes" {
		t.Fatalf("streamed stdout = %q err %v", b, rerr)
	}
	res, err := s.Wait()
	if err != nil {
		t.Fatalf("a self-exited child must answer a nil error, got %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("the observed exit code must pass through, got %+v", res)
	}
}

func TestStreamTimeoutKillIsTyped(t *testing.T) {
	s, err := Start(context.Background(), "test.slow-300ms", slowArgs(), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	// The kill closes the pipe: the read drains to EOF either way; the
	// classification happens at Wait.
	if _, rerr := io.ReadAll(s.Stdout); rerr != nil {
		t.Fatalf("streamed read after a kill must drain cleanly, got %v", rerr)
	}
	res, err := s.Wait()
	if !errs.Is(err, CodeTimeout) {
		t.Fatalf("a timeout kill must answer EXEC_TIMEOUT on Wait, got %+v / %v", res, err)
	}
	if !strings.Contains(err.Error(), "timeout after 300ms") {
		t.Fatalf("the timeout cause is missing from the typed error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a killed run must not carry an observed exit code, got %d", res.ExitCode)
	}
}

func TestStreamCallerCancelIsTyped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	defer cancel()
	s, err := Start(ctx, "test.slow-60s", slowArgs(), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	_, _ = io.ReadAll(s.Stdout)
	res, err := s.Wait()
	if !errs.Is(err, CodeCancelled) {
		t.Fatalf("a caller-cancel kill must answer EXEC_CANCELLED on Wait, got %+v / %v", res, err)
	}
	if !strings.Contains(err.Error(), "caller cancelled") {
		t.Fatalf("the cancel cause is missing from the typed error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a killed run must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestStreamExternalSignalKillIsTyped: the child publishes its pid on the
// stream, an external SIGKILL lands while both contexts are alive, and the
// shared contract answers EXEC_KILLED (ported:
// TestRealRunnerStreamExternalSignalKillIsTypedCancellation).
func TestStreamExternalSignalKillIsTyped(t *testing.T) {
	s, err := Start(context.Background(), "test.sh-c",
		[]string{"-c", "printf '%d\\n' $$; exec sleep 30"}, nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	line, rerr := bufio.NewReader(s.Stdout).ReadString('\n')
	if rerr != nil {
		t.Fatalf("read the child pid: %v", rerr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(line))
	if pid <= 0 {
		t.Fatalf("unparseable child pid %q", line)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatalf("external kill: %v", err)
	}
	if _, rerr := io.ReadAll(s.Stdout); rerr != nil {
		t.Fatalf("streamed read after an external kill must drain cleanly, got %v", rerr)
	}
	res, err := s.Wait()
	if !errs.Is(err, CodeKilled) {
		t.Fatalf("the external signal kill must answer EXEC_KILLED, got %+v / %v", res, err)
	}
	if !strings.Contains(err.Error(), "signaled externally") {
		t.Fatalf("the signal cause is missing from the typed error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("a signal death must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestStreamAbandonReapsTheChild: closing the read end early must not leak
// the child — the producer (yes) dies on EPIPE/SIGPIPE (the kernel-level
// close semantics of os.Pipe; docs/lessons/concurrency.md §2) and Wait
// reaps it promptly. (Ported: TestRealRunnerStreamAbandonReapsTheChild.)
func TestStreamAbandonReapsTheChild(t *testing.T) {
	s, err := Start(context.Background(), "test.yes", nil, nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := s.Stdout.Close(); err != nil {
		t.Fatalf("abandon close: %v", err)
	}
	done := make(chan struct{})
	var res Result
	var werr error
	go func() {
		res, werr = s.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Wait after an abandonment did not reap the child within 10s")
	}
	// yes dies on SIGPIPE: the signal death answers the typed kill contract,
	// proving the closed pipe reached the producer.
	if !errs.Is(werr, CodeKilled) {
		t.Fatalf("an abandoned stream's producer must die on the closed pipe and answer EXEC_KILLED, got %+v / %v", res, werr)
	}
}

// TestStreamMinimalExplicitEnv: the streaming face carries the SAME minimal
// explicit environment as Run — a canary planted in the parent never reaches
// the child. (Ported: TestRealRunnerStreamMinimalEnv.)
func TestStreamMinimalExplicitEnv(t *testing.T) {
	t.Setenv("FOO", "leaked")
	s, err := Start(context.Background(), "test.env-print-foo", shScript(`printf '%s' "[$FOO]"`), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	b, rerr := io.ReadAll(s.Stdout)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if string(b) != "[]" {
		t.Fatalf("the child saw env beyond the pinned explicit set: %q", b)
	}
	if _, err := s.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
}

// TestStreamSelfSIGKILLKeepsStreamedBytesAndBoundedStderr: the stream face
// delivers the child's pre-death stdout (live) and its bounded stderr
// (captured) alongside the typed kill.
func TestStreamSelfSIGKILLKeepsStreamedBytesAndBoundedStderr(t *testing.T) {
	s, err := Start(context.Background(), "test.self-kill-unsafe-echo", shScript("printf out; printf err 1>&2; kill -9 $$"), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	var streamed []byte
	buf := make([]byte, 4)
	for {
		n, rerr := s.Stdout.Read(buf)
		streamed = append(streamed, buf[:n]...)
		if rerr != nil {
			break
		}
	}
	res, err := s.Wait()
	if !errs.Is(err, CodeKilled) {
		t.Fatalf("the self-SIGKILL must answer EXEC_KILLED on the stream face, got %v", err)
	}
	if string(streamed) != "out" {
		t.Fatalf("streamed stdout = %q, want %q", streamed, "out")
	}
	if string(res.Stderr) != "err" {
		t.Fatalf("captured stderr = %q, want %q", res.Stderr, "err")
	}
	if res.ExitCode != 0 {
		t.Fatalf("a signal death must not carry an observed exit code, got %d", res.ExitCode)
	}
}

// TestStreamReadEndOutlivesTheDrain pins the read-close race (naslo-99h):
// the reaper goroutine must never close the pipe read end — its old
// unconditional close after cmd.Wait raced the consumer's Read and woke it
// with "file already closed" instead of EOF, losing the buffered tail. Here
// the child has fully exited (so the old reaper close has already fired)
// BEFORE the drain starts: the read must still deliver the whole payload and
// a clean EOF, because the read end's release belongs to the consumer's own
// Wait, strictly after its last Read.
func TestStreamReadEndOutlivesTheDrain(t *testing.T) {
	payload := strings.Repeat("naslo", 1024) // 5KiB: one write, inside the pipe buffer
	s, err := Start(context.Background(), "test.sh-c",
		shScript("printf '%s' '"+payload+"'"), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	// The child exits on its own within milliseconds; give the reaper that
	// window so the interleaving "reaped before the drain" is fixed, not
	// raced — the pre-fix code closed the read end exactly there.
	time.Sleep(100 * time.Millisecond)
	got, rerr := io.ReadAll(s.Stdout)
	if rerr != nil {
		t.Fatalf("a drain that starts after the child's exit must reach a clean EOF, got %v", rerr)
	}
	if string(got) != payload {
		t.Fatalf("drained %d bytes, want %d — the pipe tail was lost", len(got), len(payload))
	}
	if _, err := s.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
}

// TestStreamWaitIsIdempotent: a second Wait answers the first reaping's
// result (the reaper channel is consumed exactly once).
func TestStreamWaitIsIdempotent(t *testing.T) {
	s, err := Start(context.Background(), "test.exit3", shScript("exit 3"), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}
	_, _ = io.ReadAll(s.Stdout)
	first, err1 := s.Wait()
	second, err2 := s.Wait()
	if err1 != nil || err2 != nil {
		t.Fatalf("observed exit must be nil-error: %v / %v", err1, err2)
	}
	if first.ExitCode != 3 || second.ExitCode != 3 {
		t.Fatalf("Wait is idempotent: got %+v / %+v", first, second)
	}
}
