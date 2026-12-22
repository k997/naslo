package executil

// The bounded-memory acceptance leg (旧仓 NX-0469/IDP-11 场景 41): a 1.5 GiB
// subprocess output (dd streams zero bytes out of /dev/zero) consumed through
// the STREAM face must not materialize the data — the consumer counts bytes
// as they pass, and the process heap stays bounded no matter how large the
// stream is. The assertion is an explicit heap-growth bound (64 MiB) around
// a 1536 MiB transfer, so a regression to buffering (a whole-buffer capture,
// an io.Pipe that parks data in Go memory) fails the gate.

import (
	"context"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// streamBytes is the measured output volume: 1536 MiB = 1.5 GiB (≥ 1 GiB per
// the acceptance criterion), produced by the pinned dd argv.
const streamBytes = int64(1536) << 20

// heapGrowthBound is the explicit memory bound: streaming 1.5 GiB through
// the kernel pipe must grow the Go heap by well under this (the copy buffer
// is 32 KiB; per-chunk allocations are GC'd in flight).
const heapGrowthBound = int64(64) << 20

func TestStreamBoundedMemory15GiB(t *testing.T) {
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	beforeHWM := readVmHWMKiB(t)

	s, err := Start(context.Background(), "test.stream-dd", ddArgs(), nil)
	if err != nil {
		t.Fatalf("stream start: %v", err)
	}

	// The consumer counts bytes AT THE STREAM FRONT — nothing is retained.
	n, cerr := io.Copy(io.Discard, s.Stdout)
	res, werr := s.Wait()

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	afterHWM := readVmHWMKiB(t)

	if cerr != nil {
		t.Fatalf("streamed copy: %v", cerr)
	}
	if n != streamBytes {
		t.Fatalf("streamed %d bytes, want the full %d (the consumer must see every byte)", n, streamBytes)
	}
	if werr != nil || res.ExitCode != 0 {
		t.Fatalf("dd must self-exit 0: res %+v err %v", res, werr)
	}

	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if growth < 0 {
		growth = 0 // a GC settling the baseline below it is not growth
	}
	t.Logf("1.5 GiB streamed: Go heap %d KiB -> %d KiB (+%d KiB), VmHWM %d KiB -> %d KiB (+%.1f MiB)",
		before.HeapAlloc>>10, after.HeapAlloc>>10, growth>>10,
		beforeHWM, afterHWM, float64(afterHWM-beforeHWM)/1024)
	if growth > heapGrowthBound {
		t.Fatalf("heap grew %d KiB for a %d MiB stream — over the %d MiB bound: the stream is materializing in Go memory",
			growth>>10, streamBytes>>20, heapGrowthBound>>20)
	}
	// RSS-side evidence (best-effort: VmHWM is monotonic per process).
	if beforeHWM > 0 && afterHWM-beforeHWM > (heapGrowthBound>>10) {
		t.Fatalf("VmHWM grew %d KiB for a %d MiB stream — over the %d MiB bound",
			afterHWM-beforeHWM, streamBytes>>20, heapGrowthBound>>20)
	}
}

// readVmHWMKiB reads /proc/self/status VmHWM (peak RSS) as supplementary
// evidence; (0, false)-shape returns on hosts without procfs.
func readVmHWMKiB(t *testing.T) int64 {
	t.Helper()
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			fields := strings.Fields(rest)
			if len(fields) >= 1 {
				v, err := strconv.ParseInt(fields[0], 10, 64)
				if err == nil {
					return v
				}
			}
			break
		}
	}
	return 0
}
