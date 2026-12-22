package syncsftp

// 线协议与安全面的单元钉测:编码回路、typed 状态映射、路径安全、指纹
// 钉扎。真实服务器行为(扩展协商、EXCL、posix-rename、EOF 分页、
// 子系统缺席)在 vertical_test.go 以真实 sshd 容器钉死(工程纪律 9)。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"naslo/internal/domain/sync"
	"naslo/internal/errs"
)

func TestAttrsRoundTrip(t *testing.T) {
	// 手工编码一个 v3 attrs:size+uidgid+perms+acmodtime+extended 全开。
	var buf []byte
	put32 := func(v uint32) { var b [4]byte; binary.BigEndian.PutUint32(b[:], v); buf = append(buf, b[:]...) }
	put64 := func(v uint64) { var b [8]byte; binary.BigEndian.PutUint64(b[:], v); buf = append(buf, b[:]...) }
	flags := attrSize | attrUidgid | attrPerms | attrAcmodtime | attrExtended
	put32(flags)
	put64(4096)
	put32(1000)
	put32(1000)
	put32(0o100644)
	put32(1700000000)
	put32(1700000001)
	put32(1) // 一对扩展
	putStr := func(s string) { put32(uint32(len(s))); buf = append(buf, s...) }
	putStr("x@ext")
	putStr("data")

	d := &sfpDec{buf: buf}
	a, err := d.attrs()
	if err != nil {
		t.Fatalf("decode attrs: %v", err)
	}
	if !a.HasSize || a.Size != 4096 {
		t.Fatalf("size round trip: %+v", a)
	}
	if !a.HasPerms || a.Perms != 0o100644 {
		t.Fatalf("perms round trip: %+v", a)
	}
	if !a.isRegular() || a.isDir() || a.isSymlink() {
		t.Fatalf("type classification: %+v", a)
	}
	if d.off != len(buf) {
		t.Fatalf("attrs decode left %d bytes", len(buf)-d.off)
	}

	// 最小 attrs(仅 size)。
	buf = nil
	put32(attrSize)
	put64(7)
	d = &sfpDec{buf: buf}
	a, err = d.attrs()
	if err != nil {
		t.Fatalf("decode minimal attrs: %v", err)
	}
	if a.Size != 7 || a.HasPerms {
		t.Fatalf("minimal attrs: %+v", a)
	}
}

func TestStatusErrMapping(t *testing.T) {
	if err := statusErr(statusNoSuchFile, "gone"); !errors.Is(err, errSFTPNoSuchFile) {
		t.Fatalf("NO_SUCH_FILE must match the sentinel, got %v", err)
	}
	err := statusErr(statusPermDenied, "denied")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodePermissionDenied {
		t.Fatalf("PERMISSION_DENIED must be typed, got %v", err)
	}
	if err := statusErr(statusEOF, "eof"); !errors.Is(err, io.EOF) {
		t.Fatalf("EOF must project io.EOF, got %v", err)
	}
	if err := statusErr(statusOpUnsupp, "op"); !errors.As(err, &e) || e.Code != errs.CodeUnsupported {
		t.Fatalf("OP_UNSUPPORTED must be typed UNSUPPORTED, got %v", err)
	}
	if statusErr(statusOK, "") != nil {
		t.Fatal("OK must be nil")
	}
}

func TestScopePathSafety(t *testing.T) {
	ok, err := scopePath("/srv/data", "docs/sub", "a/b.txt")
	if err != nil || ok != "/srv/data/docs/sub/a/b.txt" {
		t.Fatalf("join: %q %v", ok, err)
	}
	for _, bad := range []string{"../escape", "a/../../b", "a/\x00b"} {
		if _, err := scopePath("/srv", "", bad); err == nil {
			t.Fatalf("path %q must be rejected", bad)
		}
	}
	// transport 暂存物不可寻址(它们不是端点内容)。
	if _, err := scopePath("/srv", "", tempPrefix+"x"); err == nil {
		t.Fatal("staging files must not be addressable")
	}
	// 服务端给的目录名若是暂存前缀,枚举侧也走同一拒绝。
	if _, err := scopePath("/srv", "", "sub/"+tempPrefix+"x"); err == nil {
		t.Fatal("staging prefix under a subdir must be rejected too")
	}
}

func TestFingerprintPinning(t *testing.T) {
	key := []byte("test-host-key-material")
	sum := sha256.Sum256(key)
	fp := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])

	norm, err := normalizeFingerprint(fp)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	// 标准 padding 形态同样接受,并归一到同一拼写。
	padded := "SHA256:" + base64.StdEncoding.EncodeToString(sum[:])
	norm2, err := normalizeFingerprint(padded)
	if err != nil || norm2 != norm {
		t.Fatalf("padded form must normalize to the same fingerprint: %q vs %q", norm2, norm)
	}

	pinned, err := pinnedFingerprint(fp)
	if err != nil {
		t.Fatalf("pin: %v", err)
	}
	// 匹配用真实 ssh.PublicKey 形状:构造最小 wire 形状足矣——
	// fingerprintMatches 只取 Marshal() 字节做摘要。
	if !fingerprintMatches(pinned, fakePublicKey(key)) {
		t.Fatal("pinned fingerprint must match the same key")
	}
	if fingerprintMatches(pinned, fakePublicKey([]byte("other-key"))) {
		t.Fatal("pinned fingerprint must reject a different key")
	}

	for _, bad := range []string{"", "MD5:abcd", "SHA256:!!!", "SHA256:"} {
		if _, err := normalizeFingerprint(bad); err == nil {
			t.Fatalf("fingerprint %q must be rejected", bad)
		}
	}
}

// fakePublicKey 是 fingerprintMatches 输入形状的最小替身。
type fakePublicKey []byte

func (f fakePublicKey) Marshal() []byte                     { return f }
func (f fakePublicKey) Type() string                        { return "fake" }
func (f fakePublicKey) Verify([]byte, *ssh.Signature) error { return nil }

func TestVersionTokenRoundTrip(t *testing.T) {
	tok := versionToken("abc123")
	if digestOfToken(tok) != "abc123" {
		t.Fatalf("round trip: %q", tok)
	}
	if digestOfToken("not-a-token") != "" {
		t.Fatal("foreign tokens must not yield a digest")
	}
}

func TestCapabilityUnsupportedWrapsDomainSentinel(t *testing.T) {
	err := capabilityUnsupported("subsystem missing")
	if !errors.Is(err, sync.ErrCapabilityUnsupported) {
		t.Fatalf("capabilityUnsupported must wrap the domain sentinel, got %v", err)
	}
	if !strings.Contains(err.Error(), "subsystem missing") {
		t.Fatalf("detail must ride the wrap: %v", err)
	}
}

func TestStagedWindowLifecycle(t *testing.T) {
	// 窗口三定律:EOF 自关闭、Close 幂等、放弃(Close)后读取答 EOF
	// (NX-0471 放弃协议的形状)。
	f, err := os.CreateTemp("", "naslo-sftp-window-test-")
	if err != nil {
		t.Fatalf("temp: %v", err)
	}
	if _, err := f.Write([]byte("hello")); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("seek: %v", err)
	}
	name := f.Name()
	w := &stagedWindow{file: f}

	buf := make([]byte, 8)
	n, err := w.Read(buf)
	if err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("read: %d %v", n, err)
	}
	// 整窗耗尽:EOF 自关闭(暂存文件必须已经被确定性删除)。
	if _, err := w.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("EOF expected, got %v", err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("EOF self-close must remove the staging file, stat err=%v", err)
	}
	// Close 幂等,与 EOF 自关闭可组合。
	if err := w.Close(); err != nil {
		t.Fatalf("close after EOF self-close must stay idempotent: %v", err)
	}
	if _, err := w.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("read after abandon must answer EOF, got %v", err)
	}
}

// TestDialSFTPConsumesKeyPassphrase 钉住加密私钥的口令消费腿
// (naslo-jp03):签名器构造先于网络拨号——错口令在零网络下即得到
// 『client key is not usable』的 typed UNAUTHORIZED;正确口令则越过
// 签名器阶段、死在拨号 refused(不是 key 错误)。固定件是测试专用
// 的一次性 ed25519 密钥(口令 treasure),无任何价值。
func TestDialSFTPConsumesKeyPassphrase(t *testing.T) {
	pem, err := os.ReadFile("testdata/encrypted_ed25519.pem")
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	mk := func(pass string) Endpoint {
		return Endpoint{
			Host: "127.0.0.1", Port: 1, User: "nobody",
			HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			PrivateKeyPEM:      pem, KeyPassphrase: pass,
		}
	}
	_, _, wrongErr := dialSFTP(mk("not-the-passphrase"))
	if !errs.Is(wrongErr, errs.CodeUnauthorized) || !strings.Contains(wrongErr.Error(), "client key is not usable") {
		t.Fatalf("wrong passphrase = %v, want typed UNAUTHORIZED key error (signer stage, zero network)", wrongErr)
	}
	_, _, rightErr := dialSFTP(mk("treasure"))
	if rightErr == nil || strings.Contains(rightErr.Error(), "client key is not usable") {
		t.Fatalf("right passphrase = %v, want the signer stage to pass (failure must be the dial, not the key)", rightErr)
	}
}
