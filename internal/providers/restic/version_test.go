package restic

import (
	"errors"
	"net/http"
	"testing"

	"naslo/internal/errs"
)

// TestParseVersionOutput: banner shape pinned (旧场景移植,纯逻辑腿)。
func TestParseVersionOutput(t *testing.T) {
	v, err := ParseVersionOutput([]byte("restic 0.19.1 compiled with go1.27.1-X:nodwarf5 on linux/amd64\n"))
	if err != nil {
		t.Fatal(err)
	}
	if v != (Version{Major: 0, Minor: 19, Patch: 1}) {
		t.Fatalf("parsed %+v", v)
	}
	for _, bad := range []string{
		"",
		"restic",
		"rcs 0.19.1 compiled",
		"restic 0.19 compiled with",         // bare minor: not a triple
		"restic v0.19.1rc1 compiled with",   // prerelease tag: not bare
		"restic 0.19.1.2 compiled with",     // four components
		"restic 99999999999999999999.0.0 x", // numeric overflow
	} {
		if _, err := ParseVersionOutput([]byte(bad)); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("banner %q must be refused typed, got %v", bad, err)
		}
	}
}

// TestLockMajorVersion: the 0.x compatibility series is 0.MINOR; a
// binary answering outside the certified series is refused typed
// (旧仓"同系列不是兼容保证"的场景,移植为系列判定)。探测面按生产姿势
// 组合:ParseVersionOutput → LockSeries(Repo.LockVersion 同链)。
func TestLockMajorVersion(t *testing.T) {
	if s := (Version{Major: 0, Minor: 19, Patch: 1}).Series(); s != "0.19" {
		t.Fatalf("0.x series = %q, want 0.19", s)
	}
	if s := (Version{Major: 0, Minor: 18, Patch: 0}).Series(); s != "0.18" {
		t.Fatalf("0.x series = %q, want 0.18", s)
	}
	if s := (Version{Major: 1, Minor: 0, Patch: 0}).Series(); s != "1" {
		t.Fatalf("1.x series = %q, want 1", s)
	}
	v, err := ParseVersionOutput([]byte("restic 0.19.1 compiled with go1.27.1 on linux/amd64"))
	if err != nil {
		t.Fatal(err)
	}
	if err := LockSeries(v, PinnedSeries); err != nil || v.Minor != 19 {
		t.Fatalf("certified patch must lock: %v %+v", err, v)
	}
	// 跨系列:旧 minor 与未来 major 都不被隐式接受。
	for _, bad := range []string{
		"restic 0.18.0 compiled with go1.21 on linux/amd64",
		"restic 1.0.0 compiled with go1.21 on linux/amd64",
	} {
		v, perr := ParseVersionOutput([]byte(bad))
		if perr != nil {
			t.Fatalf("banner %q must parse before the lock leg: %v", bad, perr)
		}
		err := LockSeries(v, PinnedSeries)
		if !errs.Is(err, errs.CodeUnsupported) {
			t.Fatalf("version %q must be refused typed UNSUPPORTED, got %v", bad, err)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Code.HTTPStatus() != http.StatusUnprocessableEntity {
			t.Fatalf("the version refusal must carry 422, got %v", err)
		}
	}
}
