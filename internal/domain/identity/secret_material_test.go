package identity

// master key 文件纪律、AEAD 信封与 ephemeral 区分的验收测试（naslo-ak4；
// docs/lessons/identity-security.md §3 的秘密卫生手法在信封层的落地）。
// 明文永不入库的 DB+WAL 字节扫描断言在 secret_store_test.go。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

func testMasterKey(t *testing.T) *MasterKey {
	t.Helper()
	mk, err := LoadOrCreateMasterKey(filepath.Join(t.TempDir(), MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	return mk
}

// TestMasterKeyFileDiscipline: 0600 O_EXCL fsync 创建、重载同一把、坏文件
// 拒绝（fail-closed，绝不静默重钥）。
func TestMasterKeyFileDiscipline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, MasterKeyFileName)

	mk, err := LoadOrCreateMasterKey(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if mk.Generation() != 1 {
		t.Fatalf("generation = %d, want 1 (rotation unimplemented)", mk.Generation())
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("master key mode = %v, want 0600 restricted file", fi.Mode().Perm())
	}

	// Reload returns the SAME key — a fresh key per boot would orphan every
	// sealed version. Same-keyness is proven through the AEAD, not by
	// comparing bytes: what one seals, the other must open.
	const (
		ref     = "sec-reload0000000000000000"
		purpose = "discipline-test"
	)
	plain := []byte("reload-check")
	sealed, err := mk.Seal(plain, ref, 1, purpose)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	again, err := LoadOrCreateMasterKey(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if opened, err := again.Open(sealed, ref, 1, purpose); err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("reloaded key differs: err=%v equal=%v", err, bytes.Equal(opened, plain))
	}

	// A corrupt (wrong-length) key file stops the caller with the typed
	// refusal instead of silently re-keying.
	if err := os.WriteFile(path, make([]byte, 16), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateMasterKey(path); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("wrong-length key file err = %v, want SECRET_KEY_INVALID", err)
	}

	// A loosened mode refuses too: the restricted-file property is part of
	// the key's meaning. (WriteFile does not re-mode an existing file, so
	// the loosening is an explicit chmod.)
	if err := os.WriteFile(path, make([]byte, KeySize), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateMasterKey(path); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("non-0600 key file err = %v, want SECRET_KEY_INVALID", err)
	}

	// The refusal is honest about the path and carries no key material —
	// the key bytes are 32 random bytes and can only be absent from an error
	// text; assert the message names the file instead.
	_, err = LoadOrCreateMasterKey(path)
	if !bytes.Contains([]byte(err.Error()), []byte(path)) {
		t.Fatalf("refusal %q does not identify the offending file", err)
	}

	// O_EXCL: a pre-existing file is loaded, never clobbered (the file holds
	// the only copy of the wrapping key).
	good := filepath.Join(dir, "existing.key")
	first, err := LoadOrCreateMasterKey(good)
	if err != nil {
		t.Fatalf("create existing: %v", err)
	}
	if second, err := LoadOrCreateMasterKey(good); err != nil {
		t.Fatalf("load existing: %v", err)
	} else if s1, err := first.Seal(plain, ref, 1, purpose); err != nil {
		t.Fatal(err)
	} else if opened, err := second.Open(s1, ref, 1, purpose); err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("pre-existing file was clobbered: err=%v equal=%v", err, bytes.Equal(opened, plain))
	}
}

// TestSealOpenEnvelope: round-trip、信封无明文、绑定逐项生效、新 CSPRNG
// 材料、边界拒绝、malformed 拒绝。
func TestSealOpenEnvelope(t *testing.T) {
	mk := testMasterKey(t)
	const (
		ref     = "sec-envelope000000000000000"
		version = int64(3)
		purpose = "smb-service-credential"
	)
	plain := []byte("correct horse battery staple")

	sealed, err := mk.Seal(plain, ref, version, purpose)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	// (1) The envelope never contains the plaintext bytes.
	if bytes.Contains(sealed, plain) {
		t.Fatal("sealed envelope contains the plaintext bytes")
	}
	// (2) Envelope shape: format tag + framing larger than the plaintext.
	if sealed[0] != envelopeVersion {
		t.Fatalf("envelope tag = %#x, want %#x", sealed[0], envelopeVersion)
	}
	if len(sealed) <= len(plain) {
		t.Fatalf("envelope len = %d, want framing beyond plaintext len %d", len(sealed), len(plain))
	}

	// (3) Round-trip under the exact binding.
	opened, err := mk.Open(sealed, ref, version, purpose)
	if err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("open: err=%v equal=%v", err, bytes.Equal(opened, plain))
	}

	// (4) The binding is load-bearing: any other ref/version/purpose fails
	// closed with the one opaque typed refusal.
	for _, tc := range []struct {
		label   string
		ref     string
		version int64
		purpose string
	}{{"ref", "sec-other00000000000000000", version, purpose},
		{"version", ref, 4, purpose},
		{"purpose", ref, version, "other-purpose"}} {
		if _, err := mk.Open(sealed, tc.ref, tc.version, tc.purpose); !errs.Is(err, CodeSecretKeyInvalid) {
			t.Errorf("open under wrong %s err = %v, want SECRET_KEY_INVALID", tc.label, err)
		}
	}
	wrongKey := testMasterKey(t)
	if _, err := wrongKey.Open(sealed, ref, version, purpose); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Errorf("open under a different master key err = %v, want SECRET_KEY_INVALID", err)
	}

	// (5) Fresh CSPRNG material per seal (禁止复用): two seals of the same
	// plaintext differ.
	second, err := mk.Seal(plain, ref, version, purpose)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(sealed, second) {
		t.Fatal("two seals of one plaintext must differ (fresh key/nonce)")
	}

	// (6) Boundary refusals keep their typed codes.
	if _, err := mk.Seal(nil, ref, version, purpose); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("empty material err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := mk.Seal(make([]byte, 64<<10+1), ref, version, purpose); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Errorf("oversized material err = %v, want PAYLOAD_TOO_LARGE", err)
	}

	// (7) Malformed envelopes refuse: wrong tag, truncated, empty.
	for _, bad := range [][]byte{
		append([]byte{0xFF}, sealed[1:]...), // wrong format tag
		sealed[:wrappedParts-1],             // truncated
		nil,                                 // empty
	} {
		if _, err := mk.Open(bad, ref, version, purpose); !errs.Is(err, CodeSecretKeyInvalid) {
			t.Errorf("malformed envelope err = %v, want SECRET_KEY_INVALID", err)
		}
	}
}

// TestZeroedKeysRefuse: bytes 纪律的可见面——Zero 之后的密钥拒绝一切使用。
func TestZeroedKeysRefuse(t *testing.T) {
	mk := testMasterKey(t)
	mk.Zero()
	if _, err := mk.Seal([]byte("x"), "sec-z", 1, "p"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("sealed master key seal err = %v, want SECRET_KEY_INVALID", err)
	}
	if _, err := mk.Open(make([]byte, wrappedParts+8), "sec-z", 1, "p"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("zeroed master key open err = %v, want SECRET_KEY_INVALID", err)
	}

	ek, err := NewEphemeralKey()
	if err != nil {
		t.Fatal(err)
	}
	ek.Zero()
	if _, err := ek.Seal([]byte("x"), "p"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("zeroed ephemeral seal err = %v, want SECRET_KEY_INVALID", err)
	}
	if _, err := ek.Open(make([]byte, ephemeralParts+8), "p"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("zeroed ephemeral open err = %v, want SECRET_KEY_INVALID", err)
	}
}

// TestEphemeralKeyDistinctFromMasterKey: 临时密钥与持久 master key 分开
// 类型与 API（编译期不可互换——MasterKey 只能出自 0600 文件、EphemeralKey
// 只能出自内存铸造，无任何落盘 API）；运行期钉住 ephemeral 的行为面。
func TestEphemeralKeyDistinctFromMasterKey(t *testing.T) {
	ek, err := NewEphemeralKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewEphemeralKey()
	if err != nil {
		t.Fatal(err)
	}
	const purpose = "in-process-token"
	plain := []byte("transient-material")

	sealed, err := ek.Seal(plain, purpose)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if sealed[0] != ephemeralVersion {
		t.Fatalf("ephemeral tag = %#x, want %#x", sealed[0], ephemeralVersion)
	}
	if bytes.Contains(sealed, plain) {
		t.Fatal("ephemeral envelope contains the plaintext bytes")
	}

	// Round-trip under the exact purpose.
	if opened, err := ek.Open(sealed, purpose); err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("open: err=%v equal=%v", err, bytes.Equal(opened, plain))
	}
	// A different ephemeral key refuses (two mints never agree — 每进程铸造).
	if _, err := other.Open(sealed, purpose); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("open under another ephemeral key err = %v, want SECRET_KEY_INVALID", err)
	}
	// A mismatched purpose refuses (AD 绑定).
	if _, err := ek.Open(sealed, "other-purpose"); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("open under wrong purpose err = %v, want SECRET_KEY_INVALID", err)
	}
	// A transient envelope is never parseable as a two-layer secret envelope
	// (different format tags) and vice versa.
	mk := testMasterKey(t)
	if _, err := mk.Open(sealed, "ref", 1, purpose); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("master open of ephemeral envelope err = %v, want SECRET_KEY_INVALID", err)
	}
	if es, err := ek.Seal(plain, purpose); err != nil {
		t.Fatal(err)
	} else if _, err := ek.Open(append([]byte{envelopeVersion}, es[1:]...), purpose); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("ephemeral open of swapped tag err = %v, want SECRET_KEY_INVALID", err)
	}
	// Boundary refusals mirror the master-key path.
	if _, err := ek.Seal(nil, purpose); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty material err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := ek.Seal(plain, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty purpose err = %v, want SCHEMA_INVALID", err)
	}
}

// TestKeyRefusalsAreTyped pins that file-side refusal paths are typed
// SECRET_KEY_INVALID (fail-closed), never a bare error. The crypto/rand
// failure path cannot be forced without injection; it stays a code-review
// discipline (randomFill returns typed INTERNAL).
func TestKeyRefusalsAreTyped(t *testing.T) {
	dir := t.TempDir()
	// Unusable target path → create refuses typed, not bare.
	blocked := filepath.Join(dir, "no-such-dir", MasterKeyFileName)
	if _, err := LoadOrCreateMasterKey(blocked); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("create in missing dir err = %v, want SECRET_KEY_INVALID", err)
	}
}

// TestLoadOrCreateMasterKeyRefusesSymlinkShape — naslo-hzo9z 钉测:主钥
// 文件是符号链接时 typed 拒绝(装载路径 O_NOFOLLOW+Lstat regular 门)——
// 构造期「0600 32 字节」检查此前可被「目录内符号链接指向一个合规文件」
// 满足,链接本身是每次重启都经其读钥的替换面(files_token.go naslo-b69sb
// 同款纪律)。
func TestLoadOrCreateMasterKeyRefusesSymlinkShape(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.key")
	if _, err := LoadOrCreateMasterKey(real); err != nil {
		t.Fatalf("create real key: %v", err)
	}
	link := filepath.Join(dir, "master.key")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateMasterKey(link); !errs.Is(err, CodeSecretKeyInvalid) {
		t.Fatalf("symlink master.key = %v, want typed SECRET_KEY_INVALID", err)
	}
}
