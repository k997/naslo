package executil

import (
	"errors"
	"testing"
	"time"

	"naslo/internal/errs"
)

// TestExactArgsPinsTheVector: the strictest argv shape is element-for-element
// equality — one extra argument, a changed argument, a missing argument all
// refuse.
func TestExactArgsPinsTheVector(t *testing.T) {
	p := ExactArgs("-c", "exit 3")
	if err := p([]string{"-c", "exit 3"}); err != nil {
		t.Fatalf("exact match must pass: %v", err)
	}
	for _, bad := range [][]string{
		{},
		{"-c"},
		{"-c", "exit 3", "extra"},
		{"-c", "exit 4"},
		{"-x", "exit 3"},
	} {
		if err := p(bad); err == nil {
			t.Errorf("argv %q must be refused", bad)
		}
	}
}

// TestParameterizedShape: the sh-c harness class accepts exactly
// ["-c", <script>] — a shape the generic ExactArgs family cannot express,
// proving the policy is per-class, not global.
func TestParameterizedShape(t *testing.T) {
	if err := shScriptArgv([]string{"-c", "echo hi"}); err != nil {
		t.Fatalf("canonical shape must pass: %v", err)
	}
	for _, bad := range [][]string{
		{"-c"},
		{"-c", ""},
		{"-c", "echo", "hi"},
		{"-e", "x"},
	} {
		if err := shScriptArgv(bad); err == nil {
			t.Errorf("argv %q must be refused", bad)
		}
	}
}

// TestRegisterRejectsBadSpecs: a malformed class registration is a
// programmer error caught at init — every shape fails loudly.
func TestRegisterRejectsBadSpecs(t *testing.T) {
	base := func() Class {
		return Class{Name: "test.bad", Bin: "/bin/sh", Args: ExactArgs(), Timeout: time.Minute}
	}
	cases := []struct {
		name string
		mut  func(c *Class)
	}{
		{"empty name", func(c *Class) { c.Name = "" }},
		{"relative bin", func(c *Class) { c.Bin = "sh" }},
		{"nil argv policy", func(c *Class) { c.Args = nil }},
		{"zero timeout", func(c *Class) { c.Timeout = 0 }},
		{"negative timeout", func(c *Class) { c.Timeout = -time.Second }},
		{"negative waitdelay", func(c *Class) { c.WaitDelay = -1 }},
		{"negative stdout limit", func(c *Class) { c.StdoutLimit = -1 }},
		{"empty env key", func(c *Class) { c.EnvKeys = []string{""} }},
		{"env key with equals", func(c *Class) { c.EnvKeys = []string{"A=B"} }},
		{"env key starting with digit", func(c *Class) { c.EnvKeys = []string{"9A"} }},
		{"unrequestable PATH entry", func(c *Class) { c.EnvKeys = []string{"PATH"} }},
		{"unrequestable HOME entry", func(c *Class) { c.EnvKeys = []string{"HOME"} }},
		{"duplicate env key", func(c *Class) { c.EnvKeys = []string{"X", "X"} }},
		{"negative stdin budget", func(c *Class) { c.StdinMax = -1 }},
		{"stdin budget over PIPE_BUF", func(c *Class) { c.StdinMax = maxStdinWrite + 1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			c.Name = "test.bad." + tc.name
			tc.mut(&c)
			defer func() {
				if recover() == nil {
					t.Errorf("Register must panic for %s", tc.name)
				}
			}()
			Register(c)
		})
	}
}

// TestRegisterPanicsOnDuplicate: the registry vocabulary is unique (the
// errs.Declare posture).
func TestRegisterPanicsOnDuplicate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Register of a duplicate class name must panic")
		}
	}()
	Register(Class{Name: "test.env", Bin: "/bin/sh", Args: ExactArgs(), Timeout: time.Minute})
}

// TestRegisterAfterSealPanics: the registry is a compile-time surface —
// registration on the request path is impossible.
func TestRegisterAfterSealPanics(t *testing.T) {
	Seal() // idempotent; the first Run/Start also seals
	defer func() {
		if recover() == nil {
			t.Fatal("Register after Seal must panic")
		}
	}()
	Register(Class{Name: "test.too-late", Bin: "/bin/sh", Args: ExactArgs(), Timeout: time.Minute})
}

// TestLookupIsReadOnlyInspection: providers self-check their classes in init;
// Lookup must not seal the registry.
func TestLookupIsReadOnlyInspection(t *testing.T) {
	c, ok := Lookup("test.env")
	if !ok || c.Bin == "" {
		t.Fatalf("Lookup(test.env) = %+v, %v", c, ok)
	}
	if _, ok := Lookup("test.nope"); ok {
		t.Fatal("Lookup of an unregistered class must report false")
	}
}

// TestErrorCodesRegistered: every executil code carries its fixed status and
// retry class, and the shared vocabulary passes startup validation.
func TestErrorCodesRegistered(t *testing.T) {
	if err := errs.Validate(); err != nil {
		t.Fatalf("errs.Validate: %v", err)
	}
	cases := []struct {
		code   errs.Code
		status int
		retry  errs.RetryClass
	}{
		{CodeClassUnregistered, 500, errs.Terminal},
		{CodeArgvRejected, 422, errs.Terminal},
		{CodeEnvRejected, 422, errs.Terminal},
		{CodeStartFailed, 500, errs.Terminal},
		{CodeCancelled, 503, errs.Terminal},
		{CodeTimeout, 504, errs.RetryRead},
		{CodeKilled, 503, errs.RetryRead},
		{CodeUncertain, 503, errs.Uncertain},
	}
	for _, tc := range cases {
		if got := tc.code.HTTPStatus(); got != tc.status {
			t.Errorf("%s HTTPStatus = %d, want %d", tc.code, got, tc.status)
		}
		if got := tc.code.RetryClass(); got != tc.retry {
			t.Errorf("%s RetryClass = %q, want %q", tc.code, got, tc.retry)
		}
	}
}

// TestTypedErrorsAreCarriers: kill errors reach callers as *errs.Error so
// the API layer can map status/retry without string matching.
func TestTypedErrorsAreCarriers(t *testing.T) {
	_, err := Run(t.Context(), "test.no-such-class", nil, nil)
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("Run error must be a *errs.Error, got %T: %v", err, err)
	}
	if e.Code != CodeClassUnregistered {
		t.Fatalf("code = %s, want %s", e.Code, CodeClassUnregistered)
	}
}
