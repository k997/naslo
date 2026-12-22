// Package jsonx 是 JSON 与 wire 契约的公共约定：canonical JSON、严格解码、
// 与定宽纳秒 UTC 时间戳，供 API 契约输出与幂等记录复用。
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// maxCanonicalNumberDigits bounds one number's canonical decimal expansion
// (digits on either side of the point). Legitimate parameter magnitudes
// (sizes, counts, quotas — uint64 tops out at 20 digits, float64 at 309) sit
// orders of magnitude below it, while a dozen input bytes like "1e999999"
// would otherwise buy a megabyte of persisted canonical text; beyond the
// bound the canonicalization refuses (fail-closed), never expands.
const maxCanonicalNumberDigits = 4096

// CanonicalJSON renders v as the canonical JSON encoding: MAP keys sorted
// (struct fields stay in declaration order — the output is deterministic
// within one binary; cross-build field-reorder stability is NOT claimed),
// no HTML escaping, deterministic number formatting and no insignificant
// whitespace. json.Number values — the leaves of a UseNumber-decoded
// document — are first normalized to one exact decimal word form, so
// mathematically equal documents have byte-equal canonical encodings
// (1e2 ≡ 100, 1.0 ≡ 1.00 ≡ 1, -0 ≡ 0; super-sized integers keep every
// digit). That number-word-form equality is the promised semantic-equality
// surface of the operation idempotency replay: semantically equal request
// bodies hash equal (internal/operation/store.go canonicalJSONText,
// naslo-g22d). Two documents compare equal only if their canonical encodings
// are byte-equal.
func CanonicalJSON(v any) ([]byte, error) {
	nv, err := normalizeNumbers(v)
	if err != nil {
		return nil, fmt.Errorf("canonical json: %w", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(nv); err != nil {
		return nil, fmt.Errorf("canonical json: %w", err)
	}
	b := buf.Bytes()
	// Encoder.Encode appends exactly one '\n'; drop it for byte-stable output.
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
	}
	return b, nil
}

// normalizeNumbers rebuilds the any-tree with every json.Number leaf in
// canonical decimal form. Only the container shapes a decoded document is
// made of (map[string]any / []any / json.Number) are walked: typed values
// (structs, named slices and maps, float64, int64, ...) pass through
// untouched — encoding/json already renders those deterministically — and
// json.RawMessage stays verbatim by design (its content is the caller's
// canonicalization duty). Mutating the caller's tree is not part of the
// deal, so containers are rebuilt rather than edited in place.
func normalizeNumbers(v any) (any, error) {
	switch x := v.(type) {
	case json.Number:
		n, err := canonicalNumber(x)
		if err != nil {
			return nil, err
		}
		return n, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			nv, err := normalizeNumbers(val)
			if err != nil {
				return nil, err
			}
			out[k] = nv
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			nv, err := normalizeNumbers(val)
			if err != nil {
				return nil, err
			}
			out[i] = nv
		}
		return out, nil
	default:
		return v, nil
	}
}

// canonicalNumber reduces one JSON number literal to its canonical exact
// decimal form: sign, minimal digits, no exponent, no trailing fraction
// zeros, and "0" for every zero (naslo-g22d). Mathematically equal word
// forms reduce to the same bytes with no precision loss — the mantissa is
// carried by math/big, not by a float (a *big.Rat normalization arrives at
// the same reduced decimal; the direct mantissa/scale arithmetic is used
// instead because big.Rat.SetString also admits non-JSON shapes like "1/2"
// or "0x10" and eagerly expands huge exponents, while the direct form only
// ever touches the digits the literal actually wrote). Non-literal shapes
// and expansions beyond maxCanonicalNumberDigits are refused.
func canonicalNumber(n json.Number) (json.Number, error) {
	neg, digits, scale, err := splitNumber(n)
	if err != nil {
		return "", err
	}
	// Strip trailing zeros the point can absorb: 1.50 → 1.5, 100e-2 → 1.
	// Never strip the last digit ("0e-5" keeps its "0"; an all-zero mantissa
	// is the value zero either way).
	for scale > 0 && len(digits) > 1 && strings.HasSuffix(digits, "0") {
		digits = digits[:len(digits)-1]
		scale--
	}
	num, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return "", fmt.Errorf("number %q is not a decimal mantissa", n)
	}
	if num.Sign() == 0 {
		return "0", nil // -0, 0.0, 0e0 all reduce to the unsigned zero
	}
	ds := num.String() // canonical digit string (leading zeros gone)
	sign := ""
	if neg {
		sign = "-"
	}
	if scale <= 0 {
		// Integer form: append the exponent's zeros (bounded).
		zeros := -scale
		if int64(len(ds))+zeros > maxCanonicalNumberDigits {
			return "", fmt.Errorf("number %q expands beyond the %d-digit canonical limit", n, maxCanonicalNumberDigits)
		}
		return json.Number(sign + ds + strings.Repeat("0", int(zeros))), nil
	}
	// Fraction form: the point sits scale digits from the right.
	if pad := scale - int64(len(ds)) + 1; pad > 0 {
		// 0.00…d: leading zeros after the point (bounded).
		if 1+scale > maxCanonicalNumberDigits {
			return "", fmt.Errorf("number %q expands beyond the %d-digit canonical limit", n, maxCanonicalNumberDigits)
		}
		return json.Number(sign + "0." + strings.Repeat("0", int(pad)-1) + ds), nil
	}
	cut := int64(len(ds)) - scale
	return json.Number(sign + ds[:cut] + "." + ds[cut:]), nil
}

// splitNumber parses one JSON number literal under the JSON grammar (exactly
// the shapes encoding/json's number encoder admits) into the sign, the
// mantissa's digit characters and a decimal scale: value = ±digits ×
// 10^-scale. Anything else — "1/2", "0x10", "", surrounding whitespace, a
// truncated exponent — is refused; a non-literal must fail the
// canonicalization, never be laundered into a valid number. Exponents that
// overflow int64 are refused rather than wrapped.
func splitNumber(n json.Number) (neg bool, digits string, scale int64, err error) {
	s := string(n)
	i := 0
	if i < len(s) && s[i] == '-' {
		neg, i = true, i+1
	}
	start := i
	if i < len(s) && s[i] == '0' {
		i++
	} else {
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	if i == start {
		return false, "", 0, fmt.Errorf("number %q is not a JSON number literal", n)
	}
	intPart := s[start:i]
	fracPart := ""
	if i < len(s) && s[i] == '.' {
		i++
		start = i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == start {
			return false, "", 0, fmt.Errorf("number %q has an empty fraction", n)
		}
		fracPart = s[start:i]
	}
	var exp int64
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		expNeg := false
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			expNeg = s[i] == '-'
			i++
		}
		start = i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == start {
			return false, "", 0, fmt.Errorf("number %q has an empty exponent", n)
		}
		for _, c := range s[start:i] {
			if exp > (1<<62)/10 {
				return false, "", 0, fmt.Errorf("number %q has an exponent out of range", n)
			}
			exp = exp*10 + int64(c-'0')
		}
		if expNeg {
			exp = -exp
		}
	}
	if i != len(s) {
		return false, "", 0, fmt.Errorf("number %q is not a JSON number literal", n)
	}
	return neg, intPart + fracPart, int64(len(fracPart)) - exp, nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
