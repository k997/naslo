package auth

import (
	"os"
	"testing"
)

// TestMain lowers the KDF baseline for the whole test binary BEFORE any
// test runs (docs/lessons/identity-security.md §2 测试降参: the suite runs
// m=8MiB,t=1 instead of the 64 MiB × 3 production cost, so CI and -race are
// not slowed by hundreds of full-cost derivations). The two tests that pin
// production-parameter BYTES re-arm the production triple through the
// restore function for their own duration; the RFC 9106 vectors pass
// explicit parameters and are immune. Salt/key lengths are not affected.
func TestMain(m *testing.M) {
	_ = SetTestKDFBaseline(8*1024, 1, 1)
	os.Exit(m.Run())
}
