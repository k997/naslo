package jsonx

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestCanonicalJSONDeterministic(t *testing.T) {
	v := map[string]any{
		"b": 2,
		"a": map[string]any{"y": "<a>&\"quote\"", "x": []any{int64(1), 2.5, true, nil}},
		"c": json.RawMessage(`{ "z" : 1 }`),
	}
	first, err := CanonicalJSON(v)
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	for i := 0; i < 5; i++ {
		again, err := CanonicalJSON(v)
		if err != nil {
			t.Fatalf("CanonicalJSON repeat: %v", err)
		}
		if !bytes.Equal(first, again) {
			t.Fatalf("not deterministic:\n%s\n%s", first, again)
		}
	}
	// Sorted keys: "a" before "b" before "c"; nested "x" before "y".
	if !bytes.HasPrefix(first, []byte(`{"a":{"x":[1,2.5,true,null],"y":`)) {
		t.Errorf("key order/number format wrong: %s", first)
	}
	// No HTML escaping: '<', '>' and '&' stay literal inside JSON strings
	// (the double quote itself is still JSON-escaped as \").
	if !bytes.Contains(first, []byte(`<a>&\"quote\"`)) {
		t.Errorf("string content not preserved unescaped: %s", first)
	}
	if bytes.Contains(first, []byte(`\u003c`)) || bytes.Contains(first, []byte(`\u003e`)) || bytes.Contains(first, []byte(`\u0026`)) {
		t.Errorf("HTML escaping must be disabled: %s", first)
	}
	// Key order of the input map must not matter.
	swapped := map[string]any{"c": v["c"], "a": v["a"], "b": v["b"]}
	other, err := CanonicalJSON(swapped)
	if err != nil {
		t.Fatalf("CanonicalJSON swapped: %v", err)
	}
	if !bytes.Equal(first, other) {
		t.Error("map iteration order must not affect canonical output")
	}
	// Nested RawMessage is compacted (whitespace removed).
	if !bytes.Contains(first, []byte(`"c":{"z":1}`)) {
		t.Errorf("nested RawMessage not compacted: %s", first)
	}
}

// TestCanonicalJSONNumberWordForms pins naslo-g22d: json.Number is reduced
// to one exact decimal word form, so mathematically equal documents have
// byte-equal canonical encodings — the promised semantic-equality surface of
// the operation idempotency replay (semantically equal bodies hash equal,
// internal/operation/store.go canonicalJSONText). 1e2 ≡ 100, 1.0 ≡ 1.00 ≡ 1,
// -0 ≡ 0, and super-sized integers keep every digit (no float rounding).
func TestCanonicalJSONNumberWordForms(t *testing.T) {
	decode := func(doc string) any {
		dec := json.NewDecoder(strings.NewReader(doc))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("decode %s: %v", doc, err)
		}
		return v
	}
	pairs := [][2]string{
		{`{"size":1.0}`, `{"size":1.00}`},
		{`{"size":1.0}`, `{"size":1}`},
		{`{"n":1e2}`, `{"n":100}`},
		{`{"n":1E+2}`, `{"n":1e02}`},
		{`{"n":-0}`, `{"n":0}`},
		{`{"n":0.0}`, `{"n":0e0}`},
		{`{"n":1.50}`, `{"n":1.5}`},
		{`{"n":12e-1}`, `{"n":1.2}`},
		{`{"a":[1.0,{"b":1e2}]}`, `{"a":[1,{"b":100}]}`},
		// Same 30-digit integer via its exponent word form: exact, no
		// float64 rounding anywhere in the pipeline.
		{`{"n":123456789012345678901234567890}`, `{"n":1.23456789012345678901234567890e29}`},
	}
	for _, p := range pairs {
		a, err := CanonicalJSON(decode(p[0]))
		if err != nil {
			t.Fatalf("CanonicalJSON(%s): %v", p[0], err)
		}
		b, err := CanonicalJSON(decode(p[1]))
		if err != nil {
			t.Fatalf("CanonicalJSON(%s): %v", p[1], err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("mathematically equal word forms diverge:\n %s -> %s\n %s -> %s", p[0], a, p[1], b)
		}
	}

	// The canonical representative itself is a persisted-format contract
	// (params_json stores it; request hashes must stay stable across builds):
	// plain exact decimal — no exponent, no trailing fraction zeros, unsigned
	// zero, every integer digit kept.
	for _, tc := range [][2]string{
		{`{"size":1.0}`, `{"size":1}`},
		{`{"n":1e2}`, `{"n":100}`},
		{`{"n":-0}`, `{"n":0}`},
		{`{"n":1.50}`, `{"n":1.5}`},
		{`{"n":1e-3}`, `{"n":0.001}`},
		{`{"n":123456789012345678901234567890}`, `{"n":123456789012345678901234567890}`},
		{`{"n":-1.2e-1}`, `{"n":-0.12}`},
		// All-zero mantissas with an exponent floor left to strip.
		{`{"n":0e-5}`, `{"n":0}`},
		{`{"n":0.000e5}`, `{"n":0}`},
	} {
		got, err := CanonicalJSON(decode(tc[0]))
		if err != nil {
			t.Fatalf("CanonicalJSON(%s): %v", tc[0], err)
		}
		if !bytes.Equal(got, []byte(tc[1])) {
			t.Errorf("canonical form of %s = %s, want %s", tc[0], got, tc[1])
		}
	}

	// Refusals (fail-closed, never laundered): non-literal number shapes and
	// pathological expansions beyond the canonical digit budget.
	for _, bad := range []json.Number{"1/2", "0x10", "", " 1", "1 ", "nan", "1e999999999", "1e-999999999", "1e99999999999999999999"} {
		if _, err := CanonicalJSON(map[string]any{"n": bad}); err == nil {
			t.Errorf("CanonicalJSON(number %q) succeeded, want refusal", bad)
		}
	}
}

// nested builds an object document nested n levels deep: {"a":{"a": ... 1 ... }}.
func nested(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(`{"a":`)
	}
	b.WriteString("1")
	for i := 0; i < n; i++ {
		b.WriteByte('}')
	}
	return b.String()
}

func TestDecodeStrictNestingDepth(t *testing.T) {
	var v any
	if err := DecodeStrict([]byte(nested(MaxNestingDepth)), &v); err != nil {
		t.Errorf("depth %d must be accepted, got %v", MaxNestingDepth, err)
	}
	if err := DecodeStrict([]byte(nested(MaxNestingDepth+1)), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("depth %d: err = %v, want SCHEMA_INVALID", MaxNestingDepth+1, err)
	}
	// Arrays count toward the same budget.
	mixed := `{"a":[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]}` // 15 arrays under 1 object = depth 16
	if err := DecodeStrict([]byte(mixed), &v); err != nil {
		t.Errorf("mixed depth 16 must be accepted, got %v", err)
	}
	mixedDeep := `{"a":[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]}` // 16 arrays under 1 object = depth 17
	if err := DecodeStrict([]byte(mixedDeep), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("mixed depth 17: err = %v, want SCHEMA_INVALID", err)
	}
}

func TestDecodeStrictDiscipline(t *testing.T) {
	type doc struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	var v doc
	if err := DecodeStrict([]byte(`{"name":"a","n":1}`), &v); err != nil {
		t.Fatalf("valid document: %v", err)
	}
	if v.Name != "a" || v.N != 1 {
		t.Errorf("decoded = %+v", v)
	}
	// Duplicate object keys are invisible to a plain struct decode —
	// the shape walk must reject them.
	for _, bad := range []string{
		`{"name":"a","name":"b","n":1}`,
	} {
		if err := DecodeStrict([]byte(bad), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("DecodeStrict(%s) = %v, want SCHEMA_INVALID", bad, err)
		}
	}
	// Unknown fields must not be silently dropped.
	if err := DecodeStrict([]byte(`{"name":"a","n":1,"extra":true}`), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("unknown field: err = %v, want SCHEMA_INVALID", err)
	}
	// Trailing data must not be silently ignored.
	if err := DecodeStrict([]byte(`{"name":"a","n":1} {"x":1}`), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("trailing data: err = %v, want SCHEMA_INVALID", err)
	}
	// Empty input is rejected.
	if err := DecodeStrict([]byte("  \n"), &v); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("empty input: err = %v, want SCHEMA_INVALID", err)
	}
}

func TestTimeLayoutFixedWidth(t *testing.T) {
	ts := time.Date(2026, 10, 4, 12, 34, 56, 789101112, time.UTC)
	s := FormatTime(ts)
	if s != "2026-10-04T12:34:56.789101112Z" {
		t.Fatalf("FormatTime = %q", s)
	}
	// Fixed width: earlier sub-second timestamps still sort lexicographically.
	earlier := FormatTime(ts.Add(-time.Microsecond))
	if strings.Compare(earlier, s) >= 0 {
		t.Errorf("lexicographic order broken: %q vs %q", earlier, s)
	}
	back, err := ParseTime(s)
	if err != nil {
		t.Fatalf("ParseTime: %v", err)
	}
	if !back.Equal(ts) {
		t.Errorf("round trip = %v, want %v", back, ts)
	}
}

// TestParseTimeRejectsNonCanonicalLayouts pins the deliberate strictness
// (do not "loosen it later"): ParseTime accepts ONLY the canonical
// fixed-width layout. Plain RFC3339 values other tooling might write —
// second precision, or any fraction other than exactly 9 digits — are
// refused. Canonical-form timestamps double as cursor anchors whose order
// is lexicographic on the fixed-width layout; admitting a parsing-but-
// non-canonical form would let unordered anchors in.
func TestParseTimeRejectsNonCanonicalLayouts(t *testing.T) {
	for _, s := range []string{
		"2026-10-04T12:34:56Z",            // RFC3339 second precision (no fraction)
		"2026-10-04T12:34:56.789Z",        // millisecond fraction
		"2026-10-04T12:34:56.78910111Z",   // 8-digit fraction
		"2026-10-04T12:34:56.7891011125Z", // 10-digit fraction
	} {
		if _, err := ParseTime(s); err == nil {
			t.Errorf("ParseTime(%q) = nil error, want refusal (non-canonical layout)", s)
		}
	}
	if _, err := ParseTime("2026-10-04T12:34:56.789101112Z"); err != nil {
		t.Fatalf("ParseTime(canonical 9-digit fraction) = %v, want ok", err)
	}
}
