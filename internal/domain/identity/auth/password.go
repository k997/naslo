package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"naslo/internal/errs"

	"golang.org/x/crypto/argon2"
)

// Argon2id local-password hashing (docs/lessons/identity-security.md §2,
// architecture.md §12): Argon2id、随机 16-byte salt、32-byte 输出；基线参数
// memory=64 MiB、iterations=3、parallelism=1，登录 hash worker 最多 2 个。
// 参数随 hash 存储。当前未实现升参 rehash 腿：atLeastBaseline 只拒绝低
// 于基线的存量哈希，登录成功后不重哈希落库（AuthenticatePassword 验证通
// 过即返回，见 credential.go）。未来上调基线时必须先按存量参数验证旧口
// 令，验证通过后以新基线参数重哈希落库——该腿实现须另立票，不得静默接
// 受低成本散列。新口令至少 12 个字符、输入不超过 1024 UTF-8 bytes、不含
// ASCII 控制字符（与各验证边 loginFieldWithin 同一 schema，naslo-ju8xx）；
// 未知账号与错误密码采用一致公开响应及有界等成本校验，防止直接枚举。
//
// The algorithm lives in the maintained golang.org/x/crypto library (fixed
// by go.mod); nothing here reimplements crypto. The RFC 9106 §5.3 official
// test vector uses non-empty secret/associated-data parameters, which the
// library's public IDKey API does not expose; password_rfc9106_test.go
// reproduces it through the SAME pinned library's internal deriveKey entry
// point (go:linkname — the bytes are still computed exclusively by the
// maintained library), and validates the public production path against the
// reference-implementation KATs. This package validates the ENCODING and
// the policy around the library alongside those vectors.
const (
	// credentialAlgorithm is the only accepted algorithm string in a stored
	// credential; anything else refuses verification (fail closed).
	credentialAlgorithm = "argon2id"
	// argon2VersionCode is Argon2 1.3 (RFC 9106), the version x/crypto
	// implements.
	argon2VersionCode = 0x13
	// PasswordSaltLen / PasswordKeyLen: random 16-byte salt, 32-byte key.
	PasswordSaltLen = 16
	PasswordKeyLen  = 32
	// Argon2MemoryKiB / Argon2Iterations / Argon2Parallelism: the production
	// DEFAULT baseline parameters (identity-security.md §2), stored inside
	// every encoded hash at default settings. They seed the ACTIVE baseline
	// var (kdfBaseline below); a test process may temporarily move that var
	// via SetTestKDFBaseline, but the consts themselves never change.
	Argon2MemoryKiB   = uint32(64 * 1024)
	Argon2Iterations  = uint32(3)
	Argon2Parallelism = uint8(1)
	// MinPasswordChars: a new password needs at least 12 characters
	// (runes — a 12-rune CJK password is valid even if fewer bytes).
	MinPasswordChars = 12
	// MaxPasswordBytes caps the password INPUT at 1024 UTF-8 bytes. Longer
	// input is a 422-class schema rejection (lessons/identity-security.md
	// §2: 不消耗限速次数、不哈希，避免长度 oracle).
	MaxPasswordBytes = 1024
	// maxHashWorkers bounds concurrent Argon2 invocations ("登录 hash
	// worker 最多 2 个"): logins queue on this semaphore instead of a burst
	// of 64 MiB hashing runs monopolizing the process.
	maxHashWorkers = 2
)

// kdfBaseline is the ACTIVE baseline cost triple (memory KiB, iterations,
// parallelism). It is initialized to — and in production never deviates
// from — the exported Argon2* consts above; it is a var only so a TEST
// PROCESS can install cheaper parameters through SetTestKDFBaseline. Every
// below-baseline check (atLeastBaseline) judges against this same triple,
// so hashes created under an injected baseline verify while it is armed.
var kdfBaseline = PasswordParams{
	Memory:      Argon2MemoryKiB,
	Iterations:  Argon2Iterations,
	Parallelism: Argon2Parallelism,
}

// SetTestKDFBaseline overrides the baseline Argon2id COST parameters
// (memory KiB, iterations, parallelism) for the calling process and returns
// a restore function. PRODUCTION DEFAULTS ARE UNCHANGED: nothing in
// production calls this — it is a test-only seam for gate-heavy HTTP suites
// (transport/cmd login flows) to inject cheap parameters (e.g.
// m=8MiB,t=1,p=1) instead of paying ~64 MiB × 3 per hash under -race.
//
// The parameter discipline is untouched: parameters travel INSIDE every
// encoded hash (PHC string), verification uses the STORED parameters, and
// the below-baseline floor moves with this triple so hashes created under
// the injected baseline still verify. Tests that pin exact parameter bytes
// (the RFC 9106 vectors, the production PHC prefix) pass explicit
// parameters to the library or re-arm the production triple through the
// restore function and are immune. Salt/key lengths are NOT overridable —
// they are not cost drivers.
//
// Call before the tests start (TestMain, before m.Run) so no concurrent
// hash observes the write; the restore function may re-arm the production
// values for suite sections that need them.
func SetTestKDFBaseline(memoryKiB, iterations uint32, parallelism uint8) (restore func()) {
	old := kdfBaseline
	kdfBaseline = PasswordParams{Memory: memoryKiB, Iterations: iterations, Parallelism: parallelism}
	return func() { kdfBaseline = old }
}

// hashWorkers is the package-level Argon2 worker semaphore. Package-level
// because the cost bound is a property of the process, not of one store.
var hashWorkers = make(chan struct{}, maxHashWorkers)

// PasswordParams mirrors the parameters encoded in a PHC hash string. They
// are stored WITH the hash so future upgrades can verify old credentials
// and rehash on success without guessing.
type PasswordParams struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
	SaltLen     int
	KeyLen      int
}

// BaselinePasswordParams is the project baseline (identity-security.md §2):
// the active kdfBaseline triple (the production consts unless a test
// process injected cheaper parameters) plus the fixed salt/key lengths.
func BaselinePasswordParams() PasswordParams {
	return PasswordParams{
		Memory:      kdfBaseline.Memory,
		Iterations:  kdfBaseline.Iterations,
		Parallelism: kdfBaseline.Parallelism,
		SaltLen:     PasswordSaltLen,
		KeyLen:      PasswordKeyLen,
	}
}

// atLeastBaseline refuses parameters BELOW the baseline: 不从未知旧参数静默
// 接受低成本散列 — a stored hash may carry stronger parameters (an earlier
// upgrade) but never weaker ones. The cost fields judge against the active
// kdfBaseline triple (moved only by SetTestKDFBaseline in test processes);
// the salt/key floors stay at the production consts.
func (p PasswordParams) atLeastBaseline() error {
	switch {
	case p.Memory < kdfBaseline.Memory:
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash memory %d KiB is below the %d KiB baseline", p.Memory, kdfBaseline.Memory))
	case p.Iterations < kdfBaseline.Iterations:
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash iterations %d below baseline %d", p.Iterations, kdfBaseline.Iterations))
	case p.Parallelism < kdfBaseline.Parallelism:
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash parallelism %d below baseline %d", p.Parallelism, kdfBaseline.Parallelism))
	case p.SaltLen < PasswordSaltLen:
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash salt %d bytes below baseline %d", p.SaltLen, PasswordSaltLen))
	case p.KeyLen < PasswordKeyLen:
		return errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash key %d bytes below baseline %d", p.KeyLen, PasswordKeyLen))
	}
	return nil
}

// ValidateNewPassword enforces the policy for NEW credentials: at least 12
// characters (runes), at most 1024 UTF-8 bytes, valid UTF-8, and no ASCII
// control characters. Violations are typed SCHEMA_INVALID — the 422-class
// public rejection. The control-character leg is the SAME byte schema as
// every verification edge (api/auth.go loginFieldWithin: any byte <0x20 or
// 0x7f refuses BEFORE verification) — 首装若放行控制字节,口令建立成功却
// 永远无法呈现给系统自己的验证器(422 恒锁,只能宿主级恢复;
// identity-security.md §2,naslo-ju8xx)。
func ValidateNewPassword(password string) error {
	if !utf8.ValidString(password) {
		return errs.E(errs.CodeSchemaInvalid, "auth: password is not valid UTF-8")
	}
	if len(password) > MaxPasswordBytes {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: password exceeds %d UTF-8 bytes", MaxPasswordBytes))
	}
	if utf8.RuneCountInString(password) < MinPasswordChars {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("auth: password must contain at least %d characters", MinPasswordChars))
	}
	for i := 0; i < len(password); i++ {
		if password[i] < 0x20 || password[i] == 0x7f {
			// 拒绝词只说明类别,不携带违规字节本身(含十六进制转写):
			// 被拒候选也是口令材料,拒绝词会进 wire 细节与服务端日志。
			return errs.E(errs.CodeSchemaInvalid, "auth: password contains an ASCII control character")
		}
	}
	return nil
}

// HashPassword validates the new-password policy and returns the PHC-encoded
// Argon2id hash:
//
//	$argon2id$v=19$m=65536,t=3,p=1$<b64(salt)>$<b64(key)>
//
// with a fresh 16-byte CSPRNG salt every call. It counts against the global
// 2-worker hash budget.
func HashPassword(password string) (string, error) {
	if err := ValidateNewPassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, PasswordSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: crypto/rand salt: %w", err)
	}
	key, err := deriveKey([]byte(password), salt, BaselinePasswordParams())
	if err != nil {
		return "", err
	}
	return encodePasswordHash(BaselinePasswordParams(), salt, key), nil
}

// deriveKey runs one Argon2id derivation under the worker semaphore. Every
// password verification path goes through here, so unknown-account dummy
// work and real verification have the same bounded cost shape.
func deriveKey(password, salt []byte, p PasswordParams) ([]byte, error) {
	hashWorkers <- struct{}{}
	defer func() { <-hashWorkers }()
	// x/crypto's IDKey hardcodes version 0x13 (Argon2 1.3).
	return argon2.IDKey(password, salt, p.Iterations, p.Memory, p.Parallelism, uint32(p.KeyLen)), nil
}

// encodePasswordHash renders the PHC string. base64 raw-std (no padding) is
// the PHC convention.
func encodePasswordHash(p PasswordParams, salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s",
		credentialAlgorithm, argon2VersionCode,
		p.Memory, p.Iterations, p.Parallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// decodePasswordHash parses a PHC string produced by encodePasswordHash and
// validates the parameters against the baseline. Unknown algorithm or
// version, unparsable fields or below-baseline parameters all refuse
// verification (the caller must NOT silently accept weak hashes). Refusals
// are typed CREDENTIAL_INVALID.
func decodePasswordHash(encoded string) (PasswordParams, []byte, []byte, error) {
	var p PasswordParams
	parts := strings.Split(encoded, "$")
	// "", "argon2id", "v=19", "m=…,t=…,p=…", salt, key
	if len(parts) != 6 || parts[0] != "" {
		return p, nil, nil, errs.E(CodeCredentialInvalid, "auth: hash is not a valid PHC string")
	}
	if parts[1] != credentialAlgorithm {
		return p, nil, nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash algorithm %q is not %q", parts[1], credentialAlgorithm))
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2VersionCode {
		return p, nil, nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash version field %q is not v=%d", parts[2], argon2VersionCode))
	}
	var mem, iter uint32
	var par uint8
	n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &par)
	if err != nil || n != 3 {
		return p, nil, nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash parameter fields: %v", err))
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return p, nil, nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash salt: %v", err))
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil {
		return p, nil, nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: hash key: %v", err))
	}
	p = PasswordParams{Memory: mem, Iterations: iter, Parallelism: par, SaltLen: len(salt), KeyLen: len(key)}
	if err := p.atLeastBaseline(); err != nil {
		return p, nil, nil, err
	}
	return p, salt, key, nil
}

// VerifyPassword checks password against an encoded hash with the STORED
// parameters (so parameter upgrades never invalidate old credentials) and a
// constant-time tag comparison. Decoding failures report an error — the
// caller decides the public response, but the failure is never silently
// treated as a mismatch.
func VerifyPassword(encoded, password string) (bool, error) {
	p, salt, want, err := decodePasswordHash(encoded)
	if err != nil {
		return false, err
	}
	got, err := deriveKey([]byte(password), salt, p)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHashOnce lazily derives the decoy hash used to keep unknown-account
// verifications at the same cost as real ones (equal-cost enumeration
// defense). The decoy password is random per process, so the dummy work is
// not a fixed precomputation an attacker could shortcut.
var (
	dummyOnce    sync.Once
	dummyEncoded string
	dummyErr     error
)

func dummyHash() (string, error) {
	dummyOnce.Do(func() {
		pw := make([]byte, 32)
		if _, err := rand.Read(pw); err != nil {
			dummyErr = fmt.Errorf("auth: crypto/rand dummy password: %w", err)
			return
		}
		// Random bytes are rarely valid UTF-8, so the decoy hash is built
		// directly (bypassing ValidateNewPassword, which is a POLICY for
		// human-chosen strings, not a property of decoy work).
		salt := make([]byte, PasswordSaltLen)
		if _, err := rand.Read(salt); err != nil {
			dummyErr = fmt.Errorf("auth: crypto/rand dummy salt: %w", err)
			return
		}
		key, err := deriveKey(pw, salt, BaselinePasswordParams())
		if err != nil {
			dummyErr = err
			return
		}
		dummyEncoded = encodePasswordHash(BaselinePasswordParams(), salt, key)
	})
	return dummyEncoded, dummyErr
}

// EqualCostVerify runs a full-cost verification against the decoy hash. It
// is used when the account is unknown or holds no password credential: the
// caller answers the SAME public "invalid credentials" either way, and the
// response time shape is bounded and equal (identity-security.md §2 等成本
// 防枚举).
func EqualCostVerify(password string) {
	if encoded, err := dummyHash(); err == nil {
		// The comparison result is irrelevant; the work is the point.
		_, _ = VerifyPassword(encoded, password)
	}
}
