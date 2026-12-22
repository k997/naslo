package errs

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodeHTTPStatus(t *testing.T) {
	cases := map[Code]int{
		CodePreconditionRequired:   428,
		CodeVersionConflict:        409,
		CodeDependencyBlocked:      409,
		CodeOperationInProgress:    409,
		CodeIdempotencyKeyReused:   409,
		CodeIdempotencyKeyRequired: 400,
		CodeAlreadyExists:          409,
		CodeNotFound:               404,
		CodePermissionDenied:       403,
		CodeSchemaInvalid:          422,
		CodeUnsupported:            422,
		CodeNotImplemented:         501,
		CodeObservationStale:       409,
		CodeOperationUncertain:     503,
		CodePayloadTooLarge:        413,
		CodeMalformedBody:          400,
		CodeUnauthorized:           401,
		CodeUnsupportedMediaType:   415,
		CodeTimeout:                504,
		CodeServerBusy:             503,
		CodeInternal:               500,
	}
	for code, want := range cases {
		if got := code.HTTPStatus(); got != want {
			t.Errorf("HTTPStatus(%s) = %d, want %d", code, got, want)
		}
	}
}

// An unknown code must answer 500 (never a success-class status) and TERMINAL
// (never an invitation to automatic retry).
func TestUnknownCodeDefaults(t *testing.T) {
	const weird Code = "TOTALLY_UNKNOWN"
	if got := weird.HTTPStatus(); got != 500 {
		t.Errorf("HTTPStatus(unknown) = %d, want 500", got)
	}
	if got := weird.RetryClass(); got != Terminal {
		t.Errorf("RetryClass(unknown) = %q, want TERMINAL", got)
	}
}

func TestCodeRetryClasses(t *testing.T) {
	cases := map[Code]RetryClass{
		CodeOperationUncertain:     Uncertain,
		CodeVersionConflict:        Replan,
		CodeIdempotencyKeyReused:   Replan,
		CodeDependencyBlocked:      Blocked,
		CodePermissionDenied:       Blocked,
		CodeOperationInProgress:    Blocked,
		CodeServerBusy:             RetryRead,
		CodeTimeout:                RetryRead,
		CodeObservationStale:       RetryRead,
		CodeNotFound:               Terminal,
		CodeIdempotencyKeyRequired: Terminal,
	}
	for code, want := range cases {
		if got := code.RetryClass(); got != want {
			t.Errorf("RetryClass(%s) = %q, want %q", code, got, want)
		}
	}
}

func TestErrorConstructAndIs(t *testing.T) {
	err := E(CodeNotFound, "no such resource", "uid", "sh-abc", "kind", "Share", "dangling")
	if err.Error() != "NOT_FOUND: no such resource" {
		t.Errorf("Error() = %q", err.Error())
	}
	if err.Details["uid"] != "sh-abc" || err.Details["kind"] != "Share" {
		t.Errorf("Details = %v", err.Details)
	}
	if _, ok := err.Details["dangling"]; ok {
		t.Error("trailing detail key without value must be ignored")
	}
	wrapped := fmt.Errorf("handling request: %w", err)
	if !Is(wrapped, CodeNotFound) {
		t.Error("Is must unwrap wrapped typed errors")
	}
	if Is(wrapped, CodeServerBusy) {
		t.Error("Is must match the exact code only")
	}
	if Is(nil, CodeNotFound) {
		t.Error("nil error must not match")
	}
	if Is(errors.New("plain"), CodeNotFound) {
		t.Error("plain error must not match")
	}
}

func TestEnvelopeShape(t *testing.T) {
	env := E(CodeVersionConflict, "rv moved", "uid", "sh-1").Envelope()
	if env.Error.Code != CodeVersionConflict || env.Error.Message != "rv moved" {
		t.Errorf("envelope = %+v", env)
	}
	if env.Error.Details["uid"] != "sh-1" {
		t.Errorf("envelope details = %v", env.Error.Details)
	}
}

// TestValidateReportsUndefinedCode pins the startup guard: a declared code
// without a definition must fail Validate, and defining it must clear the
// failure — so a vocabulary row dropped in a merge refuses to boot.
func TestValidateReportsUndefinedCode(t *testing.T) {
	const fresh Code = "TEST_ONLY_UNDEFINED"
	Declare(fresh)
	if err := Validate(); err == nil {
		t.Fatal("Validate must fail while a declared code lacks its definition")
	}
	Define(fresh, 418, Terminal)
	if err := Validate(); err != nil {
		t.Fatalf("Validate after Define: %v", err)
	}
	if got := fresh.HTTPStatus(); got != 418 {
		t.Errorf("HTTPStatus(%s) = %d, want 418", fresh, got)
	}
}

func TestDefineGuards(t *testing.T) {
	mustPanic(t, func() { Declare(CodeNotFound) }, "duplicate Declare must panic")
	mustPanic(t, func() { Define(Code("TEST_NEVER_DECLARED"), 400, Terminal) }, "Define of undeclared code must panic")
}

func mustPanic(t *testing.T, fn func(), msg string) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error(msg)
		}
	}()
	fn()
}
