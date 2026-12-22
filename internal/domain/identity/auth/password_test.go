package auth

import (
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
)

// Baseline hashing is intentionally expensive (64 MiB × 3): keep the number
// of full derivations in this file small and reuse hashes. The whole binary
// runs under the reduced test baseline (main_test.go); the two tests below
// that pin production-parameter bytes re-arm the production triple for
// their duration via the documented restore seam.

// TestHashPasswordEncodesBaselineParams pins the production PHC shape:
// the encoded hash carries the EXACT production baseline parameters and the
// algorithm/version fields of the PHC string.
func TestHashPasswordEncodesBaselineParams(t *testing.T) {
	restore := SetTestKDFBaseline(Argon2MemoryKiB, Argon2Iterations, Argon2Parallelism)
	defer restore()

	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	params, salt, key, err := decodePasswordHash(encoded)
	if err != nil {
		t.Fatalf("decodePasswordHash: %v", err)
	}
	want := BaselinePasswordParams()
	if params != want {
		t.Fatalf("params = %+v, want %+v", params, want)
	}
	if len(salt) != PasswordSaltLen {
		t.Fatalf("salt len = %d, want %d", len(salt), PasswordSaltLen)
	}
	if len(key) != PasswordKeyLen {
		t.Fatalf("key len = %d, want %d", len(key), PasswordKeyLen)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatalf("encoded prefix missing: %q", encoded)
	}
}

func TestHashPasswordFreshSaltPerCall(t *testing.T) {
	a, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("first hash: %v", err)
	}
	b, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("second hash: %v", err)
	}
	if a == b {
		t.Fatal("two hashes of the same password are identical: salt reuse")
	}
}

func TestVerifyPasswordAcceptsCorrectRejectsWrong(t *testing.T) {
	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	ok, err := VerifyPassword(encoded, "correct horse battery staple")
	if err != nil || !ok {
		t.Fatalf("correct password: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword(encoded, "correct horse battery staplE")
	if err != nil || ok {
		t.Fatalf("wrong password: ok=%v err=%v", ok, err)
	}
}

// TestDecodeHashRefusesBelowBaselineAndForeignParams judges the below-
// baseline floor at the PRODUCTION parameters (the mutations below rewrite
// the production-encoded cost fields), so the production triple is re-armed
// for the derivation.
func TestDecodeHashRefusesBelowBaselineAndForeignParams(t *testing.T) {
	restore := SetTestKDFBaseline(Argon2MemoryKiB, Argon2Iterations, Argon2Parallelism)
	defer restore()

	valid, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(string) string
	}{
		{"weak memory", func(s string) string { return strings.Replace(s, "m=65536", "m=1024", 1) }},
		{"weak iterations", func(s string) string { return strings.Replace(s, "t=3", "t=1", 1) }},
		{"foreign algorithm", func(s string) string { return strings.Replace(s, "argon2id", "argon2i", 1) }},
		{"bad version", func(s string) string { return strings.Replace(s, "v=19", "v=16", 1) }},
		{"garbage", func(string) string { return "not-a-hash" }},
		{"truncated", func(s string) string { return s[:len(s)/2] }},
	}
	for _, tc := range cases {
		if _, _, _, err := decodePasswordHash(tc.mutate(valid)); err == nil {
			t.Fatalf("%s: decode accepted a hash it must refuse", tc.name)
		}
		// And verification must fail closed as well — never treat an
		// unusable hash as a password mismatch silently.
		if _, err := VerifyPassword(tc.mutate(valid), "correct horse battery staple"); err == nil {
			t.Fatalf("%s: VerifyPassword accepted an unusable hash", tc.name)
		}
		// The refusal is the typed CREDENTIAL_INVALID (fail-closed
		// credential material), never an unwrapped plain error.
		if _, _, _, err := decodePasswordHash(tc.mutate(valid)); !errs.Is(err, CodeCredentialInvalid) {
			t.Fatalf("%s: decode err = %v, want CREDENTIAL_INVALID", tc.name, err)
		}
	}
}

func TestValidateNewPasswordPolicy(t *testing.T) {
	good := []string{
		"abcdefghijkl",           // exactly 12 ASCII chars
		"一二三四五六七八九十百千",           // exactly 12 multi-byte runes
		strings.Repeat("x", 128), // long ASCII
		strings.Repeat("パ", 341), // 1023 bytes of 2-byte runes
	}
	for _, p := range good {
		if err := ValidateNewPassword(p); err != nil {
			t.Fatalf("ValidateNewPassword(%q…) = %v, want nil", p, err)
		}
	}
	bad := []string{
		"short12char", // 11 chars
		"",            // empty
		strings.Repeat("x", 513) + strings.Repeat("パ", 256) + "x", // > 1024 bytes
		string([]byte{0xff, 0xfe}),                                // invalid UTF-8
		// 控制字符与验证边同一 schema(naslo-ju8xx,identity-security.md §2):
		// login/auth.go 的 loginFieldWithin 对任何 <0x20/0x7f 字节先拒——
		// 域策略若放行,首装会铸出系统自己永远无法验证的口令(422 恒锁)。
		"a\x00bcdefghijk",  // NUL
		"abc\ndefghijkl",   // LF(杂散换行:脚本/API 客户端最常见形态)
		"abcd\tefghijkl",   // TAB
		"abcdefghijkl\x7f", // DEL
	}
	for _, p := range bad {
		if err := ValidateNewPassword(p); err == nil {
			t.Fatalf("ValidateNewPassword(%q…) accepted, want refusal", p)
		}
		// The policy refusal is the 422-class SCHEMA_INVALID.
		if err := ValidateNewPassword(p); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("ValidateNewPassword(%q…) err = %v, want SCHEMA_INVALID", p, err)
		}
	}
}

// TestValidateNewPasswordRefusalCarriesNoPasswordBytes 钉拒绝词的口令纪律
// (naslo-ju8xx):被拒候选也是口令材料——拒绝词进 wire 细节与服务端日志,
// 不得携带候选的任何字节(含十六进制转写:「第几个字节是什么」同样是口令
// 事实)。拒绝理由只说明类别(含 ASCII 控制字符),足够操作员修正输入。
func TestValidateNewPasswordRefusalCarriesNoPasswordBytes(t *testing.T) {
	for _, tc := range []struct{ password, needle string }{
		{"abcd\tefghijkl", "0x09"},
		{"abc\ndefghijkl", "0x0a"},
		{"abcdefghijkl\x7f", "0x7f"},
		{"a\x00bcdefghijk", "0x00"},
	} {
		err := ValidateNewPassword(tc.password)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("ValidateNewPassword(%q…) err = %v, want SCHEMA_INVALID", tc.password, err)
		}
		if strings.Contains(err.Error(), tc.needle) || strings.Contains(err.Error(), "byte") {
			t.Fatalf("refusal carries password material %q: %q", tc.needle, err.Error())
		}
		if !strings.Contains(err.Error(), "ASCII control character") {
			t.Fatalf("refusal lost its category: %q", err.Error())
		}
	}
}

func TestHashWorkerSemaphoreBoundsConcurrency(t *testing.T) {
	// Eight concurrent derivations must complete (the semaphore queues them
	// instead of deadlocking) — the ≤2 bound is structural (channel
	// capacity), this proves the queue path works.
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = HashPassword("correct horse battery staple")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
}

func TestEqualCostVerifyRunsDecoyWork(t *testing.T) {
	// The decoy hash must exist and verification against it must run.
	EqualCostVerify("whatever-attacker-typed")
	if _, err := dummyHash(); err != nil {
		t.Fatalf("dummyHash: %v", err)
	}
}
