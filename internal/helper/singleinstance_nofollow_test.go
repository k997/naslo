package helper

import (
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// TestSingleInstanceLockRefusesSymlinkShape(naslo-sk8o6)——锁文件按
// O_NOFOLLOW 打开:目录内符号链接指向合规文件也拒绝(ELOOP →
// GUARD_UNAVAILABLE fail-closed),锁文件不可经链接名替换。
func TestSingleInstanceLockRefusesSymlinkShape(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real-owner")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(dir, "helper.sock")
	if err := os.Symlink(target, socketPath+".owner"); err != nil {
		t.Fatal(err)
	}
	_, err := acquireSingleInstance(socketPath)
	if err == nil {
		t.Fatal("a symlink-shaped lock file must be refused (O_NOFOLLOW), not followed")
	}
	if !errs.Is(err, CodeHelperGuardUnavailable) {
		t.Fatalf("err = %v, want GUARD_UNAVAILABLE", err)
	}
}
