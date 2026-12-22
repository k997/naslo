package configvault

// 真二进制竖切(纪律:每个 Provider 的 CLI 形态用真实工具钉死,不凭
// 文档)。age 经 NASLO_TEST_AGE_BIN 环境变量或 exec.LookPath 发现;
// 缺席宿主整组 skip(注记:需安装 age 或设置 NASLO_TEST_AGE_BIN 指向
// 绝对路径)。测试密钥对是固定测试材料(仅测试用,非秘密)。
//
// 五类拒绝中的密文三臂在本包钉死(错 key/篡改/截断在 age 面同为认
// 证失败,单一 typed 码);解密预算化在这里用真 age 钉(超大明文
// typed PAYLOAD_TOO_LARGE,部分明文不留盘)。

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 固定测试密钥对(仅测试):A 是正确身份,B 是错 key 臂。
const (
	testRecipientA = "age1seykgy3uut3pat8r6q3vqthe8w52h0j2hzewz5nlzcar22rp3dzss4m3ux"
	testIdentityA  = "AGE-SECRET-KEY-133Q5WAXGS9453DM7P4EFXWS75JFZSG0VNRQ30FLPT44S253CQ9RS6DAFTF"
	testIdentityB  = "AGE-SECRET-KEY-1ZMTHFSKPNH7LDJ0MVVUC0WVHS8QYTLNFFRNPQGZFX9JWWD3FJD9Q38S5JF"
)

// ageBin 解析真 age 二进制;缺席 skip(带注记)。
func ageBin(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("NASLO_TEST_AGE_BIN"); p != "" {
		abs, err := filepath.Abs(p)
		if err != nil || !filepath.IsAbs(abs) {
			t.Fatalf("NASLO_TEST_AGE_BIN must be absolute, got %q", p)
		}
		if _, err := os.Stat(abs); err != nil {
			t.Fatalf("NASLO_TEST_AGE_BIN %q is not readable: %v", abs, err)
		}
		return abs
	}
	p, err := exec.LookPath("age")
	if err != nil {
		t.Skip("age binary not present on host (install age or set NASLO_TEST_AGE_BIN); real-binary vertical skipped with annotation")
	}
	return p
}

// TestMain 在类缺席时注册真二进制的类(有 PATH age 的宿主上 init 已
// 注册,Lookup 守卫避免重复注册 panic)。
func TestMain(m *testing.M) {
	if _, ok := executil.Lookup(ClassEncrypt); !ok {
		if bin, err := exec.LookPath("age"); err == nil {
			RegisterClasses(bin)
		}
	}
	os.Exit(m.Run())
}

func writeTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return p
}

func writeIdentity(t *testing.T, dir, name, secret string) string {
	t.Helper()
	return writeTestFile(t, dir, name, "# test identity\n"+secret+"\n")
}

func mustNoError(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", what, err)
	}
}

func wantCode(t *testing.T, err error, what string, code errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: want typed %s, got nil error", what, code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("%s: want typed %s, got %v", what, code, err)
	}
}

// TestAgeVerticalRoundTrip 真二进制回环:加密→解密字节一致;argv 走
// 注册类的白名单形态。
func TestAgeVerticalRoundTrip(t *testing.T) {
	bin := ageBin(t)
	if _, ok := executil.Lookup(ClassEncrypt); !ok {
		RegisterClasses(bin)
	}
	dir := t.TempDir()
	plain := writeTestFile(t, dir, "plain.tar", "naslo config archive payload \x00\x01\x02 binary safe")
	archive := filepath.Join(dir, "out.age")
	decrypted := filepath.Join(dir, "dec.tar")
	v := Vault{}
	mustNoError(t, v.Encrypt(context.Background(), testRecipientA, plain, archive), "Encrypt")
	mustNoError(t, v.DecryptFile(context.Background(), writeIdentity(t, dir, "a.key", testIdentityA), archive, decrypted, 1<<20), "DecryptFile")
	got, err := os.ReadFile(decrypted)
	mustNoError(t, err, "read decrypted")
	if !bytes.Equal(got, []byte("naslo config archive payload \x00\x01\x02 binary safe")) {
		t.Fatalf("roundtrip payload mismatch: %d bytes", len(got))
	}
}

// TestAgeVerticalWrongKeyRefused 错 key:另一方身份解密 = typed
// CONFIG_VAULT_AUTH_FAILED,部分明文不留盘。
func TestAgeVerticalWrongKeyRefused(t *testing.T) {
	if _, ok := executil.Lookup(ClassDecrypt); !ok {
		RegisterClasses(ageBin(t))
	}
	dir := t.TempDir()
	plain := writeTestFile(t, dir, "plain.tar", "secret payload")
	archive := filepath.Join(dir, "out.age")
	v := Vault{}
	mustNoError(t, v.Encrypt(context.Background(), testRecipientA, plain, archive), "Encrypt")
	decrypted := filepath.Join(dir, "dec.tar")
	err := v.DecryptFile(context.Background(), writeIdentity(t, dir, "b.key", testIdentityB), archive, decrypted, 1<<20)
	wantCode(t, err, "wrong-key decrypt", CodeVaultAuthFailed)
	if _, statErr := os.Stat(decrypted); statErr == nil {
		t.Fatal("failed decrypt left the partial plaintext on disk")
	}
}

// TestAgeVerticalTamperRefused 篡改:密文一个字节翻转 = 认证失败。
func TestAgeVerticalTamperRefused(t *testing.T) {
	if _, ok := executil.Lookup(ClassDecrypt); !ok {
		RegisterClasses(ageBin(t))
	}
	dir := t.TempDir()
	plain := writeTestFile(t, dir, "plain.tar", "payload that is long enough to have interior bytes")
	archive := filepath.Join(dir, "out.age")
	v := Vault{}
	mustNoError(t, v.Encrypt(context.Background(), testRecipientA, plain, archive), "Encrypt")
	// 翻转密文中部一个字节(stomp 落在数据块内,而非头部)。
	raw, err := os.ReadFile(archive)
	mustNoError(t, err, "read archive")
	mid := len(raw) / 2
	raw[mid] ^= 0xFF
	tampered := filepath.Join(dir, "tampered.age")
	mustNoError(t, os.WriteFile(tampered, raw, 0o600), "write tampered")
	decrypted := filepath.Join(dir, "dec.tar")
	err = v.DecryptFile(context.Background(), writeIdentity(t, dir, "a.key", testIdentityA), tampered, decrypted, 1<<20)
	wantCode(t, err, "tampered decrypt", CodeVaultAuthFailed)
	if _, statErr := os.Stat(decrypted); statErr == nil {
		t.Fatal("failed decrypt left the partial plaintext on disk")
	}
}

// TestAgeVerticalTruncatedRefused 截断:密文切尾 = 认证失败(STREAM
// 认证标签缺位)。
func TestAgeVerticalTruncatedRefused(t *testing.T) {
	if _, ok := executil.Lookup(ClassDecrypt); !ok {
		RegisterClasses(ageBin(t))
	}
	dir := t.TempDir()
	plain := writeTestFile(t, dir, "plain.tar", "payload long enough that truncation cuts authenticated bytes")
	archive := filepath.Join(dir, "out.age")
	v := Vault{}
	mustNoError(t, v.Encrypt(context.Background(), testRecipientA, plain, archive), "Encrypt")
	raw, err := os.ReadFile(archive)
	mustNoError(t, err, "read archive")
	if len(raw) < 16 {
		t.Fatalf("archive unexpectedly tiny: %d bytes", len(raw))
	}
	truncated := filepath.Join(dir, "truncated.age")
	mustNoError(t, os.WriteFile(truncated, raw[:len(raw)-12], 0o600), "write truncated")
	decrypted := filepath.Join(dir, "dec.tar")
	err = v.DecryptFile(context.Background(), writeIdentity(t, dir, "a.key", testIdentityA), truncated, decrypted, 1<<20)
	wantCode(t, err, "truncated decrypt", CodeVaultAuthFailed)
}

// TestAgeVerticalDecryptBudget 超大明文 typed 拒:预算在拷贝环上执行,
// 子进程被关断,部分明文不留盘。
func TestAgeVerticalDecryptBudget(t *testing.T) {
	if _, ok := executil.Lookup(ClassDecrypt); !ok {
		RegisterClasses(ageBin(t))
	}
	dir := t.TempDir()
	big := filepath.Join(dir, "big.bin")
	payload := bytes.Repeat([]byte("naslo-budget-probe-\x00"), 1<<20) // ~20 MiB
	mustNoError(t, os.WriteFile(big, payload, 0o600), "write big plaintext")
	archive := filepath.Join(dir, "big.age")
	v := Vault{}
	mustNoError(t, v.Encrypt(context.Background(), testRecipientA, big, archive), "Encrypt")
	decrypted := filepath.Join(dir, "dec.bin")
	const budget = 1 << 20
	err := v.DecryptFile(context.Background(), writeIdentity(t, dir, "a.key", testIdentityA), archive, decrypted, budget)
	wantCode(t, err, "over-budget decrypt", errs.CodePayloadTooLarge)
	if _, statErr := os.Stat(decrypted); statErr == nil {
		t.Fatal("over-budget decrypt left the partial plaintext on disk")
	}
}

// TestArgvPoliciesRefuseShapes argv 白名单在 spawn 前拒绝形态外参数
// (相对路径/错位 flag/控制字符收件人)。
func TestArgvPoliciesRefuseShapes(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		pol  func([]string) error
	}{
		{"encrypt relative out", []string{"-r", testRecipientA, "-o", "rel.age", filepath.Join(dir, "in")}, encryptArgs},
		{"encrypt wrong flag order", []string{"-o", filepath.Join(dir, "o"), "-r", testRecipientA, filepath.Join(dir, "in")}, encryptArgs},
		{"encrypt traversal path", []string{"-r", testRecipientA, "-o", dir + "/../o.age", filepath.Join(dir, "in")}, encryptArgs},
		{"encrypt control recipient", []string{"-r", "age1bad\nkey-000000000000000", "-o", filepath.Join(dir, "o"), filepath.Join(dir, "in")}, encryptArgs},
		{"decrypt relative identity", []string{"-d", "-i", "key.txt", filepath.Join(dir, "in")}, decryptArgs},
		{"decrypt extra arg", []string{"-d", "-i", filepath.Join(dir, "k"), filepath.Join(dir, "in"), "extra"}, decryptArgs},
	}
	for _, tc := range cases {
		if err := tc.pol(tc.args); err == nil {
			t.Fatalf("%s: want argv refusal, got nil", tc.name)
		}
	}
	// 合法形态双臂对照。
	mustNoError(t, encryptArgs([]string{"-r", testRecipientA, "-o", filepath.Join(dir, "o.age"), filepath.Join(dir, "in.tar")}), "valid encrypt argv")
	mustNoError(t, decryptArgs([]string{"-d", "-i", filepath.Join(dir, "a.key"), filepath.Join(dir, "in.age")}), "valid decrypt argv")
}

// TestAbsentAgeIsTypedRefusal age 缺席的宿主上(类未注册)调用得到
// typed EXEC_CLASS_UNREGISTERED——诚实降级,不是 PATH 劫持面。在册
// 宿主上没有未注册态可造,跳过。
func TestAbsentAgeIsTypedRefusal(t *testing.T) {
	if _, ok := executil.Lookup(ClassEncrypt); ok {
		t.Skip("age is present on this host; the unregistered-class refusal is covered by executil's own pins")
	}
	_, err := executil.Run(context.Background(), ClassEncrypt,
		[]string{"-r", testRecipientA, "-o", filepath.Join(t.TempDir(), "o"), filepath.Join(t.TempDir(), "i")}, nil)
	wantCode(t, err, "absent age", executil.CodeClassUnregistered)
	if !strings.Contains(err.Error(), ClassEncrypt) {
		t.Fatalf("refusal should name the class: %v", err)
	}
}

// TestEncryptFailureWordIsNotCiphertextAuthentication(naslo-l4nj 红→绿
// 钉):Encrypt 的非零退出不得归因「密文认证失败」——加密面没有密文可
// 认证(age -r 收件人非法、输出 IO 失败都是请求被拒);CONFIG_VAULT_
// AUTH_FAILED 与其文案是解密面的单一答案。age 在册宿主用真二进制拒绝
// 非法收件人(argv 形态合法、bech32 解析失败)走全链;缺席宿主(类未
// 注册,又不能再钉 stub 类——首个 Run 已 Seal 注册表)钉词面翻译腿。
func TestEncryptFailureWordIsNotCiphertextAuthentication(t *testing.T) {
	if _, ok := executil.Lookup(ClassEncrypt); ok {
		dir := t.TempDir()
		in := writeTestFile(t, dir, "in.tar", "payload")
		out := filepath.Join(dir, "out.age")
		err := Vault{}.Encrypt(context.Background(), "age1"+strings.Repeat("x", 40), in, out)
		if err == nil {
			t.Fatal("Encrypt over a malformed recipient must refuse, got nil")
		}
		if errs.Is(err, CodeVaultAuthFailed) || strings.Contains(err.Error(), "ciphertext") {
			t.Fatalf("Encrypt failure is misattributed as ciphertext authentication: %v", err)
		}
		if !errs.Is(err, CodeVaultEncryptFailed) {
			t.Fatalf("Encrypt failure = %v, want typed %s (加密面独立词面)", err, CodeVaultEncryptFailed)
		}
	} else {
		t.Log("age binary absent: the observed-exit routing is pinned by the word-face legs below")
	}
	// 词面翻译腿(恒跑):加密拒绝词与解密认证词分开,stderr 摘要有界。
	got := encryptFailed(nil)
	if errs.Is(got, CodeVaultAuthFailed) || strings.Contains(got.Error(), "ciphertext") || !errs.Is(got, CodeVaultEncryptFailed) {
		t.Fatalf("encryptFailed word = %v, want the encryption-request refusal", got)
	}
	got = encryptFailed([]byte("age: no identity matched\nsecond line never crosses"))
	if !errs.Is(got, CodeVaultEncryptFailed) {
		t.Fatalf("encryptFailed detail arm = %v, want %s", got, CodeVaultEncryptFailed)
	}
	var typed *errs.Error
	if !errors.As(got, &typed) || typed.Details["detail"] != "age: no identity matched" {
		t.Fatalf("encryptFailed detail = %+v, want the bounded first stderr line", got)
	}
	if got := authFailed(nil); !errs.Is(got, CodeVaultAuthFailed) || !strings.Contains(got.Error(), "ciphertext") {
		t.Fatalf("decrypt-side single answer drifted: %v", got)
	}
}
