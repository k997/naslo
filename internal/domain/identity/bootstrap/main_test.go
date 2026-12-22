package bootstrap

import (
	"os"
	"testing"

	"naslo/internal/domain/identity/auth"
)

// TestMain lowers the KDF baseline for the whole test binary (the auth
// package's TestMain discipline, docs/lessons/identity-security.md §2 测试降参):
// the suite runs m=8MiB,t=1,p=1 instead of the 64 MiB × 3 production cost,
// so -race on the concurrent-claim tests stays fast.
func TestMain(m *testing.M) {
	_ = auth.SetTestKDFBaseline(8*1024, 1, 1)
	os.Exit(m.Run())
}
