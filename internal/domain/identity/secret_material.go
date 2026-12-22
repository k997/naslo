package identity

// Secrets 信封加密（naslo-ak4；docs/architecture.md §12 凭据按用途密封保
// 存、密钥与密封数据分离保存；docs/lessons/identity-security.md §3 是实现
// 蓝本，docs/reusable-code.md #5 是旧仓候选）。信封形状：
//
//	plaintext ── AES-256-GCM(dataKey, nonce) ──┐
//	                                           ├─ envelope
//	dataKey ──── AES-256-GCM(masterKey, wnonce)┘
//
// 每次密封都从 crypto/rand 铸新 dataKey 与两个 nonce（禁止复用）；master
// key 只包装 data key，两级 AD 都绑定 ref/version/purpose，因此一条密封
// blob 换任何一个 ref、version 或声明的 purpose 都解不开。AEAD 实现是
// crypto/cipher 的 NewGCM（标准库维护的实现）——本包只加信封框架与密钥
// 纪律，不做密码学。
//
// 两类密钥在类型与 API 上分开（lessons §3：master key 损坏=拒启无降级；
// ephemeral key 坏则可再生——两类要区分）：
//
//   - MasterKey：持久 master key，只经 LoadOrCreateMasterKey 从 0600 受限
//     文件加载/创建（0600、O_EXCL、fsync）。坏 master key 一律 typed 拒绝
//     （fail-closed）——静默重钥会孤儿所有密封版本。
//   - EphemeralKey：临时用途密钥，每进程 NewEphemeralKey 铸造，只存在于
//     内存，本类型不存在任何落盘 API；用于进程内的临时密封（如内存令牌）。
//
// bytes 纪律：dataKey 用后立即清零（密封与解密两条路径都是）；密钥材料
// 永不进日志、错误消息或审计记录——错误只带路径、ref、代次等元数据。

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"

	"naslo/internal/errs"
)

// CodeSecretKeyInvalid extends the wire error vocabulary: secret key
// material or a sealed envelope this binary refuses to use — a bad master
// key file (fail-closed 拒启，绝不静默重钥), an envelope that fails AEAD
// authentication under the declared binding, or a generation mismatch.
// AEAD 失败原因彼此不可区分（wrong key / wrong purpose / 损坏字节都走同一
// 条拒绝），因此全部归入同一码，不给调用方任何区分信号。
const CodeSecretKeyInvalid errs.Code = "SECRET_KEY_INVALID"

func init() {
	errs.Declare(CodeSecretKeyInvalid)
	errs.Define(CodeSecretKeyInvalid, 500, errs.Terminal)
}

// KeySize is the AES-256 key size in bytes, for both key classes.
const KeySize = 32

// MasterKeyFileName is the conventional file name of the secret master key
// inside its directory (密钥与密封数据分离保存：密钥在受限文件，密封数据在
// 控制库——两个存储面互不依赖).
const MasterKeyFileName = "secret-master.key"

// maxSecretMaterial is the plaintext budget per sealed secret. A private key
// or recovery phrase fits far below this; a larger "secret" is a misuse of
// the field, not a bigger one.
const maxSecretMaterial = 64 << 10

// envelopeVersion is the one-byte format tag of the sealed (two-layer)
// envelope; ephemeralVersion tags the single-layer transient envelope. The
// tags differ so one kind of envelope can never be parsed as the other.
const (
	envelopeVersion  byte = 0x01
	ephemeralVersion byte = 0x02
)

// AD domain strings: which envelope layer the associated data belongs to.
// 换层即拒绝——wrapped key 与密文不能互换绑定。
const (
	adSecretMaterial = "naslo/secret-material-v1"
	adSecretKeyWrap  = "naslo/secret-keywrap-v1"
	adEphemeral      = "naslo/ephemeral-v1"
)

// Envelope framing sizes (two-layer): version(1) + wrap nonce(12) + wrapped
// key(48 = 32 key + 16 tag) + data nonce(12) + ciphertext+tag(≥16).
const (
	nonceSize    = 12
	wrappedParts = 1 + nonceSize + KeySize + 16 + nonceSize
	// single-layer transient: version(1) + nonce(12) + ciphertext+tag(≥16).
	ephemeralParts = 1 + nonceSize + 16
)

// MasterKey is the persistent secret master key (AES-256). The raw bytes
// never leave the type: sealing and unwrapping are methods, so key material
// can neither enter a log accidentally nor be passed where an ephemeral key
// belongs. generation is the master-key 轮换代次 stamped into the sealed
// store records; rotation is deliberately NOT implemented (reusable-code.md
// #5 登记) — the field is the slot that keeps every record answering "which
// generation wrapped me" so a future rotation can refuse-or-migrate honestly.
type MasterKey struct {
	b          [KeySize]byte
	generation int64
	zeroed     atomic.Bool
}

// EphemeralKey is a per-process transient key for temporary sealing (内存
// 令牌、进程内凭证). It has no load/save API by construction — 不落盘 — and
// dies with the process; whatever it sealed is unreadable after restart, by
// design. Distinct type from MasterKey: the two are not interchangeable at
// compile time.
type EphemeralKey struct {
	b      [KeySize]byte
	zeroed atomic.Bool
}

// syncDir fsyncs the directory that contains path, making the directory
// ENTRY durable: an fsynced file whose name was just created in the
// directory can still vanish on power loss if the directory entry was not
// fsynced (the entry, not the file data, is what makes the name visible
// after a crash).
// Package-level var is the durability seam (naslo-d1a #1): tests observe
// that the create path fsyncs the containing directory, not just the file.
var syncDir = func(path string) error {
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

// LoadOrCreateMasterKey loads the system secret master key from path,
// creating it on first use: 32 crypto/rand bytes written O_CREATE|O_EXCL at
// mode 0600 and fsynced (the auth store's restricted-file discipline). An
// existing file must be a regular 0600 32-byte key; anything else is a typed
// SECRET_KEY_INVALID refusal that stops the caller rather than silently
// re-keying (a re-key would orphan every sealed version). The key material
// is held only inside the returned MasterKey — it never enters a log, error
// message, or audit record.
func LoadOrCreateMasterKey(path string) (*MasterKey, error) {
	for attempt := 0; attempt < 2; attempt++ {
		// O_NOFOLLOW(naslo-hzo9z):主钥是本仓最高价值密封材料(包裹
		// 密码 PHC/TOTP 种子/外接仓库凭据),装载路径此前 os.ReadFile
		// 跟随符号链接——构造期「0600 32 字节」检查可被「目录内符号
		// 链接指向一个合规文件」满足,密钥随后可经链接名替换;与全仓
		// O_NOFOLLOW 纪律(files_token.go naslo-b69sb 同款裁决)对齐,
		// 符号链接形态的 master.key typed 拒绝(ELOOP 折 NOT_EXIST 之外
		// 的读错误)。
		loadF, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err == nil {
			data, rerr := io.ReadAll(loadF)
			loadF.Close()
			if rerr != nil {
				return nil, errs.E(CodeSecretKeyInvalid,
					fmt.Sprintf("identity: read master key file %s: %v", path, rerr),
					"path", path)
			}
			return parseMasterKeyFile(path, data)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: read master key file %s: %v", path, err),
				"path", path)
		}
		mk := &MasterKey{generation: 1}
		if err := randomFill(mk.b[:]); err != nil {
			return nil, err
		}
		// O_EXCL: a concurrently created key file must not be clobbered —
		// it holds the only copy of the wrapping key.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				// A concurrent creator won the race: load the winner's key
				// instead of failing the boot.
				continue
			}
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: create master key file %s: %v", path, err),
				"path", path)
		}
		if _, err := f.Write(mk.b[:]); err != nil {
			_ = f.Close()
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: write master key file %s: %v", path, err),
				"path", path)
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: sync master key file %s: %v", path, err),
				"path", path)
		}
		if err := f.Close(); err != nil {
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: close master key file %s: %v", path, err),
				"path", path)
		}
		// The key file is durable only once its DIRECTORY ENTRY is: on a
		// fresh install the key (the only copy, sealing every version) can
		// vanish on power loss without this fsync.
		if err := syncDir(path); err != nil {
			return nil, errs.E(CodeSecretKeyInvalid,
				fmt.Sprintf("identity: sync dir for master key file %s: %v", path, err),
				"path", path)
		}
		return mk, nil
	}
	// 第二次仍 ErrExist：并发创建者竞态极端形态，按拒绝处理（fail-closed）。
	return nil, errs.E(CodeSecretKeyInvalid,
		fmt.Sprintf("identity: master key file %s could neither be loaded nor created", path),
		"path", path)
}

// parseMasterKeyFile validates an existing master key file: exactly 32 bytes
// at mode 0600. A wrong-length file or a loosened mode refuses the same way
// — the restricted-file property is part of the key's meaning.
func parseMasterKeyFile(path string, data []byte) (*MasterKey, error) {
	if len(data) != KeySize {
		return nil, errs.E(CodeSecretKeyInvalid,
			fmt.Sprintf("identity: master key file %s carries %d bytes, want %d; refusing to re-key", path, len(data), KeySize),
			"path", path)
	}
	if fi, err := os.Lstat(path); err != nil {
		return nil, errs.E(CodeSecretKeyInvalid,
			fmt.Sprintf("identity: stat master key file %s: %v", path, err),
			"path", path)
	} else if !fi.Mode().IsRegular() {
		// Lstat:naslo-hzo9z——符号链接/设备节点/管道形态的主钥文件
		// 拒绝(Stat 的 0600 检查作用在链接目标上,链接本身是替换面)。
		return nil, errs.E(CodeSecretKeyInvalid,
			fmt.Sprintf("identity: master key file %s is not a regular file; refusing a replaceable link shape", path),
			"path", path)
	} else if fi.Mode().Perm() != 0o600 {
		return nil, errs.E(CodeSecretKeyInvalid,
			fmt.Sprintf("identity: master key file %s is not 0600; fix its permissions before use", path),
			"path", path)
	}
	mk := &MasterKey{generation: 1}
	copy(mk.b[:], data)
	return mk, nil
}

// Generation reports the master-key 轮换代次 this key belongs to (today
// always 1 — rotation is registered as undone, see MasterKey).
func (k *MasterKey) Generation() int64 { return k.generation }

// Zero wipes the master key bytes (bytes 纪律：进程收尾或测试收尾调用)。
// Afterwards every use refuses — a zeroed key must never seal or unwrap.
// Not concurrency-safe with in-flight uses by design: call it only when no
// goroutine is sealing or opening.
func (k *MasterKey) Zero() {
	k.zeroed.Store(true)
	clear(k.b[:])
}

// Zero wipes the ephemeral key bytes; same discipline and caveats as
// MasterKey.Zero.
func (k *EphemeralKey) Zero() {
	k.zeroed.Store(true)
	clear(k.b[:])
}

// usable refuses a zeroed master key (fail-closed after Zero).
func (k *MasterKey) usable() error {
	if k.zeroed.Load() {
		return errs.E(CodeSecretKeyInvalid, "identity: master key has been zeroed and cannot be used")
	}
	return nil
}

// usable refuses a zeroed ephemeral key.
func (k *EphemeralKey) usable() error {
	if k.zeroed.Load() {
		return errs.E(CodeSecretKeyInvalid, "identity: ephemeral key has been zeroed and cannot be used")
	}
	return nil
}

// NewEphemeralKey mints a fresh per-process ephemeral key from crypto/rand.
// There is deliberately no load-or-create counterpart: an ephemeral key
// never persists, so a boot always mints a new one.
func NewEphemeralKey() (*EphemeralKey, error) {
	k := &EphemeralKey{}
	if err := randomFill(k.b[:]); err != nil {
		return nil, err
	}
	return k, nil
}

// sealAD renders the associated data binding an envelope to its ref, version
// and declared purpose. Binding is load-bearing: any mismatch on open fails
// AEAD authentication, and the failure cannot be distinguished from a wrong
// key (deliberately — one opaque refusal).
func sealAD(domain, ref string, version int64, purpose string) []byte {
	var v [8]byte
	binary.BigEndian.PutUint64(v[:], uint64(version))
	out := make([]byte, 0, len(domain)+1+len(ref)+1+8+1+len(purpose))
	out = append(out, domain...)
	out = append(out, 0x00)
	out = append(out, ref...)
	out = append(out, 0x00)
	out = append(out, v[:]...)
	out = append(out, 0x00)
	out = append(out, purpose...)
	return out
}

// ephemeralAD binds a transient envelope to its purpose only: an ephemeral
// envelope has no persistent identity to bind.
func ephemeralAD(purpose string) []byte {
	out := make([]byte, 0, len(adEphemeral)+1+len(purpose))
	out = append(out, adEphemeral...)
	out = append(out, 0x00)
	out = append(out, purpose...)
	return out
}

// gcm builds the AES-256-GCM AEAD over key.
func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("identity: aes init: %v", err))
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("identity: gcm init: %v", err))
	}
	return aead, nil
}

// randomFill fills every slice from crypto/rand; a broken random source is
// fatal to sealing, never a downgrade (nonce 和 key 由 CSPRNG 生成).
func randomFill(slices ...[]byte) error {
	for _, s := range slices {
		if _, err := rand.Read(s); err != nil {
			return errs.E(errs.CodeInternal, fmt.Sprintf("identity: crypto/rand unavailable: %v", err))
		}
	}
	return nil
}

// checkMaterial applies the shared plaintext rules (non-empty, within
// budget) to every sealing path.
func checkMaterial(plaintext []byte) error {
	if len(plaintext) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "identity: secret material must not be empty")
	}
	if len(plaintext) > maxSecretMaterial {
		return errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("identity: secret material exceeds the %d KiB budget", maxSecretMaterial>>10))
	}
	return nil
}

// Seal seals one secret: fresh CSPRNG data key and nonces per call (禁止
// 复用), data key wrapped under this master key, both layers bound to
// ref/version/purpose. The plaintext slice is never retained.
func (k *MasterKey) Seal(plaintext []byte, ref string, version int64, purpose string) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	if err := checkMaterial(plaintext); err != nil {
		return nil, err
	}
	dataKey := make([]byte, KeySize)
	nonce := make([]byte, nonceSize)
	wrapNonce := make([]byte, nonceSize)
	if err := randomFill(dataKey, nonce, wrapNonce); err != nil {
		return nil, err
	}
	dataAEAD, err := gcm(dataKey)
	if err != nil {
		clear(dataKey)
		return nil, err
	}
	sealed := dataAEAD.Seal(nil, nonce, plaintext, sealAD(adSecretMaterial, ref, version, purpose))
	masterAEAD, err := gcm(k.b[:])
	if err != nil {
		clear(dataKey)
		return nil, err
	}
	wrapped := masterAEAD.Seal(nil, wrapNonce, dataKey, sealAD(adSecretKeyWrap, ref, version, purpose))
	// dataKey 用后清零：wrapped 已成型，明文密钥立即作废。
	clear(dataKey)
	out := make([]byte, 0, wrappedParts+len(sealed))
	out = append(out, envelopeVersion)
	out = append(out, wrapNonce...)
	out = append(out, wrapped...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Open unwraps a sealed envelope produced by Seal. A mismatched ref, version
// or purpose, a different master key, or corrupt bytes all fail AEAD and
// surface as the same typed SECRET_KEY_INVALID refusal — never a partial
// plaintext, never a distinguishing signal.
func (k *MasterKey) Open(envelope []byte, ref string, version int64, purpose string) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	if len(envelope) < wrappedParts || envelope[0] != envelopeVersion {
		return nil, errs.E(CodeSecretKeyInvalid, "identity: sealed secret envelope is malformed")
	}
	p := 1
	wrapNonce := envelope[p : p+nonceSize]
	p += nonceSize
	wrapped := envelope[p : p+KeySize+16]
	p += KeySize + 16
	nonce := envelope[p : p+nonceSize]
	p += nonceSize
	sealed := envelope[p:]
	masterAEAD, err := gcm(k.b[:])
	if err != nil {
		return nil, err
	}
	dataKey, err := masterAEAD.Open(nil, wrapNonce, wrapped, sealAD(adSecretKeyWrap, ref, version, purpose))
	if err != nil {
		return nil, errs.E(CodeSecretKeyInvalid,
			"identity: sealed secret cannot be unwrapped under this master key and binding")
	}
	dataAEAD, err := gcm(dataKey)
	clear(dataKey)
	if err != nil {
		return nil, err
	}
	plain, err := dataAEAD.Open(nil, nonce, sealed, sealAD(adSecretMaterial, ref, version, purpose))
	if err != nil {
		return nil, errs.E(CodeSecretKeyInvalid,
			"identity: sealed secret material failed authentication")
	}
	return plain, nil
}

// Seal seals plaintext under this ephemeral key for an in-process transient
// purpose (single-layer AES-256-GCM, purpose-bound AD). The envelope exists
// only in memory — there is no persistence API on this type by construction.
func (k *EphemeralKey) Seal(plaintext []byte, purpose string) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	if err := checkMaterial(plaintext); err != nil {
		return nil, err
	}
	if purpose == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "identity: ephemeral seal requires a purpose", "field", "purpose")
	}
	nonce := make([]byte, nonceSize)
	if err := randomFill(nonce); err != nil {
		return nil, err
	}
	aead, err := gcm(k.b[:])
	if err != nil {
		return nil, err
	}
	sealed := aead.Seal(nil, nonce, plaintext, ephemeralAD(purpose))
	out := make([]byte, 0, 1+nonceSize+len(sealed))
	out = append(out, ephemeralVersion)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Open opens a transient envelope produced by EphemeralKey.Seal. A mismatched
// purpose, a different ephemeral key (including one minted after a restart)
// or corrupt bytes all surface as the same typed refusal.
func (k *EphemeralKey) Open(envelope []byte, purpose string) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	if len(envelope) < ephemeralParts || envelope[0] != ephemeralVersion {
		return nil, errs.E(CodeSecretKeyInvalid, "identity: ephemeral envelope is malformed")
	}
	aead, err := gcm(k.b[:])
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, envelope[1:1+nonceSize], envelope[1+nonceSize:], ephemeralAD(purpose))
	if err != nil {
		return nil, errs.E(CodeSecretKeyInvalid,
			"identity: ephemeral material failed authentication")
	}
	return plain, nil
}
