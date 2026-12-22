package auth

// RFC 9106 known-answer tests for the Argon2id implementation behind the
// local password credential (docs/lessons/identity-security.md §2: 采用
// RFC 9106 测试向量验证库行为). Two independent vector sets run here:
//
//  1. The OFFICIAL RFC 9106 §5.3 Argon2id vector — password 0x01×32,
//     salt 0x02×16, secret 0x03×8, associated data 0x04×12, t=3, m=32,
//     p=4, tag length 32. Reproducing it needs the secret/associated-data
//     parameters, which the maintained library's PUBLIC IDKey API does not
//     expose (it passes nil/nil); the test reaches the SAME pinned library's
//     internal deriveKey entry point via go:linkname. Nothing here
//     reimplements crypto — the bytes are computed exclusively by
//     golang.org/x/crypto/argon2 at the exact version go.mod pins, and a
//     library upgrade that moved the internal entry point fails THIS test
//     loudly instead of silently skipping verification.
//
//  2. The reference-implementation CLI known-answer tags with EMPTY
//     secret/associated data (the same table the library's own test suite
//     validates against, "Generated with the CLI of
//     https://github.com/P-H-C/phc-winner-argon2"). These run through the
//     PUBLIC argon2.IDKey entry point — the exact call production
//     deriveKey makes — across the parallelism/threading matrix, so the
//     shipped code path (not just the library) is vector-checked.

import (
	"bytes"
	"encoding/hex"
	"testing"

	_ "unsafe" // for go:linkname
)

// argon2DeriveKey mirrors golang.org/x/crypto/argon2's unexported deriveKey
// (mode, password, salt, secret, data, time, memory, threads, keyLen) — the
// full RFC parameter surface the public API hides. Mode 2 is the internal
// argon2id constant.
//
//go:linkname argon2DeriveKey golang.org/x/crypto/argon2.deriveKey
func argon2DeriveKey(mode int, password, salt, secret, data []byte, time, memory uint32, threads uint8, keyLen uint32) []byte

// TestRFC9106Argon2idOfficialVector checks the pinned library against the
// official RFC 9106 §5.3 Argon2id test vector.
func TestRFC9106Argon2idOfficialVector(t *testing.T) {
	password := bytes.Repeat([]byte{0x01}, 32)
	salt := bytes.Repeat([]byte{0x02}, 16)
	secret := bytes.Repeat([]byte{0x03}, 8)
	assocData := bytes.Repeat([]byte{0x04}, 12)
	want, _ := hex.DecodeString(
		"0d640df58d78766c08c037a34a8b53c9d01ef0452d75b65eb52520e96b01e659")
	got := argon2DeriveKey(2 /* argon2id */, password, salt, secret, assocData,
		3 /* t */, 32 /* m KiB */, 4 /* p */, 32 /* tagLen */)
	if !bytes.Equal(got, want) {
		t.Fatalf("RFC 9106 §5.3 Argon2id vector mismatch: got %s want %s",
			hex.EncodeToString(got), hex.EncodeToString(want))
	}
}

// TestRFC9106ReferenceVectorsPublicAPI checks the PUBLIC IDKey path
// (production deriveKey calls exactly this) against the Argon2id rows of the
// reference-implementation KAT table with empty secret/associated data.
func TestRFC9106ReferenceVectorsPublicAPI(t *testing.T) {
	password, salt := []byte("password"), []byte("somesalt")
	for _, v := range []struct {
		time, memory uint32
		threads      uint8
		hash         string
	}{
		{1, 64, 1, "655ad15eac652dc59f7170a7332bf49b8469be1fdb9c28bb"},
		{2, 64, 1, "068d62b26455936aa6ebe60060b0a65870dbfa3ddf8d41f7"},
		{2, 64, 2, "350ac37222f436ccb5c0972f1ebd3bf6b958bf2071841362"},
		{2, 64, 3, "4a15b31aec7c2590b87d1f520be7d96f56658172deaa3079"},
		{3, 256, 2, "4668d30ac4187e6878eedeacf0fd83c5a0a30db2cc16ef0b"},
		{4, 1024, 8, "8dafa8e004f8ea96bf7c0f93eecf67a6047476143d15577f"},
		{4, 4096, 4, "145db9733a9f4ee43edf33c509be96b934d505a4efb33c5a"},
	} {
		want, _ := hex.DecodeString(v.hash)
		got, err := deriveKey(password, salt, PasswordParams{
			Iterations:  v.time,
			Memory:      v.memory,
			Parallelism: v.threads,
			KeyLen:      len(want),
		})
		if err != nil {
			t.Fatalf("argon2id(t=%d,m=%d,p=%d): deriveKey: %v", v.time, v.memory, v.threads, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("argon2id(t=%d,m=%d,p=%d): got %s want %s",
				v.time, v.memory, v.threads, hex.EncodeToString(got), v.hash)
		}
	}
}
