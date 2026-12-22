//go:build linux

package protection

import (
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

func TestRestoreMountIDUnavailableFailsClosed(t *testing.T) {
	if id, err := statxMountID(0, 0, nil); !errs.Is(err, errs.CodeUnsupported) || id != 0 {
		t.Fatalf("missing STATX_MNT_ID = (%d, %v), want typed UNSUPPORTED", id, err)
	} else if typed, ok := err.(*errs.Error); !ok || typed.Details["reason"] != "RESTORE_MOUNT_ID_UNAVAILABLE" {
		t.Fatalf("missing STATX_MNT_ID error = %#v, want reason RESTORE_MOUNT_ID_UNAVAILABLE", err)
	}
	if id, err := statxMountID(unix.STATX_MNT_ID, 42, nil); err != nil || id != 42 {
		t.Fatalf("reported STATX_MNT_ID = (%d, %v), want (42, nil)", id, err)
	}
}

func TestRestoreRejectsMountBoundary(t *testing.T) {
	if err := checkRestoreMountID(42, 42, "same-mount"); err != nil {
		t.Fatalf("same mount = %v, want nil", err)
	}
	if err := checkRestoreMountID(42, 43, "nested-mount"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("different mount = %v, want typed DEPENDENCY_BLOCKED", err)
	}
}
