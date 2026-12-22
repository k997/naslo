package configvault

// age 命令类与加密封装(naslo-lrj.4)。两个编译期命令类钉死 age 的
// argv 形态,白名单外在 spawn 之前 typed 拒绝;加密是 Run 面(密文
// 由 age 直写 -o 文件),解密是 Stream 面(明文管道流入,解密预算
// 在拷贝环上执行——大输出永不整体物化)。
//
// 结局分类:
//   - spawn 前拒绝(argv 出白名单/类未注册):executil 的 typed 码原样
//     上浮——age 缺席的宿主上这是诚实降级的答案;
//   - age 观察到的非零退出按面分词(带有界 stderr 摘要):解密面 typed
//     CONFIG_VAULT_AUTH_FAILED——错 key/篡改/截断在 age 面不可区分,
//     单一公开答案,不枚举失败原因;加密面 typed CONFIG_VAULT_
//     ENCRYPT_FAILED——收件人非法/IO 失败是「请求被拒」,与密文认证
//     无关(naslo-l4nj:错因归因不得跨面混同);
//   - 解密超预算:typed PAYLOAD_TOO_LARGE,部分明文文件删除,子进程
//     经管道关断(EPIPE)终结;
//   - 被杀(cancel-safe 类):executil 的 typed 取消结局——两个类都只
//     产生调用方自有的临时文件(加密的 -o 输出、解密的管道),杀后
//     无不可证明的副作用,调用方清理临时文件即收敛。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 命令类名(wire-stable 注册表键)。
const (
	ClassEncrypt = "config.age.enc"
	ClassDecrypt = "config.age.dec"
)

// commandTimeout 覆盖一次配置库快照(控制库,MB 量级)的加/解密:
// 2 分钟是宽裕上界,超时是 typed EXEC_TIMEOUT(可重观察重试)。
const commandTimeout = 2 * time.Minute

// CodeVaultAuthFailed 是 age 密文认证失败的单一公开答案(解密面):错
// key、被篡改的密文、被截断的密文在 age 面同为解封装失败,不枚举区分
// (单一答案不泄露哪一类攻击者信息)。调用方拿到的部分输出一律删除。
const CodeVaultAuthFailed errs.Code = "CONFIG_VAULT_AUTH_FAILED"

// CodeVaultEncryptFailed 是加密面的拒绝词(naslo-l4nj):age -r 的非零
// 退出是「加密请求被拒」(收件人非法、输入/输出 IO 失败),与密文认证
// 无关——加密面没有密文可认证。fail-closed 不变,仅错因归因分开,
// 排障不再被「认证失败」误导。
const CodeVaultEncryptFailed errs.Code = "CONFIG_VAULT_ENCRYPT_FAILED"

func init() {
	errs.Declare(CodeVaultAuthFailed)
	errs.Define(CodeVaultAuthFailed, http.StatusUnprocessableEntity, errs.Terminal)
	errs.Declare(CodeVaultEncryptFailed)
	errs.Define(CodeVaultEncryptFailed, http.StatusUnprocessableEntity, errs.Terminal)
	// restic/container 先例:包 init 用 LookPath 解析绝对路径;缺席则
	// 类不注册,调用得到 typed EXEC_CLASS_UNREGISTERED。
	bin, err := exec.LookPath("age")
	if err == nil {
		RegisterClasses(bin)
	}
}

// RegisterClasses 登记本包的全部命令类。Bin 必须绝对路径(executil
// 注册期钉死);重复注册由 executil panic(配置 bug 在第一次测试运行
// 炸掉)。init 已在 age 在册的宿主上注册过,显式调用方(测试竖切)
// 先 Lookup 再注册。
func RegisterClasses(bin string) {
	executil.Register(executil.Class{
		Name:       ClassEncrypt,
		Bin:        bin,
		Args:       encryptArgs,
		Timeout:    commandTimeout,
		CancelSafe: true,
	})
	executil.Register(executil.Class{
		Name:       ClassDecrypt,
		Bin:        bin,
		Args:       decryptArgs,
		Timeout:    commandTimeout,
		CancelSafe: true,
	})
}

// ---- argv 策略(注册表钉死的参数形态;纯校验,不读世界) ----

// encryptArgs 钉死 ["-r", RECIPIENT, "-o", OUT, IN]:age 以 -o 落密文
// 文件,输入是位置参数文件(不走 stdin——stdin 面是 PIPE_BUF 一次性
// 秘密通道,不是数据面)。
func encryptArgs(args []string) error {
	if len(args) != 5 {
		return fmt.Errorf("argv must be [-r RECIPIENT -o OUT IN], got %d args", len(args))
	}
	if args[0] != "-r" || args[2] != "-o" {
		return fmt.Errorf("argv must be [-r RECIPIENT -o OUT IN], got %q", args)
	}
	if err := validRecipient(args[1]); err != nil {
		return err
	}
	if err := validPathArg("OUT", args[3]); err != nil {
		return err
	}
	return validPathArg("IN", args[4])
}

// decryptArgs 钉死 ["-d", "-i", IDENTITY, IN]:明文走 stdout(Stream
// 面),密文是位置参数文件。身份文件以路径进 argv——路径不是秘密,
// 秘密是 0600 的文件内容,从不进 argv/env。
func decryptArgs(args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("argv must be [-d -i IDENTITY IN], got %d args", len(args))
	}
	if args[0] != "-d" || args[1] != "-i" {
		return fmt.Errorf("argv must be [-d -i IDENTITY IN], got %q", args)
	}
	if err := validPathArg("IDENTITY", args[2]); err != nil {
		return err
	}
	return validPathArg("IN", args[3])
}

// validRecipient 校验 age 收件人形状:bech32 的 age1… 公钥或
// "ssh-ed25519 AAAA… comment" 形态。白名单字符集 + 长度界 + 禁控制
// 字符 + 禁前导 '-'(argv 选项伪装,privilege.md §2)。
func validRecipient(recipient string) error {
	if len(recipient) < 20 || len(recipient) > 2000 {
		return fmt.Errorf("recipient must be 20..2000 characters (age1… public key or ssh pubkey line), got %d", len(recipient))
	}
	if strings.HasPrefix(recipient, "-") {
		return fmt.Errorf("recipient must not start with '-'")
	}
	if strings.ContainsFunc(recipient, func(r rune) bool {
		return unicode.IsControl(r) || strings.ContainsRune("\"'`$\\<>|;&", r)
	}) {
		return fmt.Errorf("recipient carries characters outside the recipient alphabet")
	}
	return nil
}

// validPathArg 校验一个绝对路径参数:绝对、干净(无 ./ .. 段)、无
// NUL——三类参数(IDENTITY/IN/OUT)同规。
func validPathArg(what, path string) error {
	if path == "" {
		return fmt.Errorf("%s path must not be empty", what)
	}
	if strings.ContainsRune(path, 0) {
		return fmt.Errorf("%s path carries NUL", what)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s path must be absolute, got %q", what, path)
	}
	if filepath.Clean(path) != path {
		return fmt.Errorf("%s path must be clean (no ./ or .. segments), got %q", what, path)
	}
	return nil
}

// ---- 封装动作面 ----

// Vault 是 protection.ArchiveVault 端口的本包适配实现(装配注入)。
type Vault struct{}

// Encrypt 以 age 公钥加密 inPath 到 outPath(config.age.enc 类)。
// 成功以「exit 0 + 输出文件存在且非空」为准(写后必观察:exit 0 不
// 自证产物在);失败时调用方清理 outPath 临时文件。非零退出是加密
// 请求被拒(CONFIG_VAULT_ENCRYPT_FAILED),不是密文认证失败——那是
// 解密面的词(naslo-l4nj)。
func (Vault) Encrypt(ctx context.Context, recipient, inPath, outPath string) error {
	res, err := executil.Run(ctx, ClassEncrypt,
		[]string{"-r", recipient, "-o", outPath, inPath}, nil)
	if err != nil {
		return err // typed spawn/kill 结局原样上浮,领域不化妆
	}
	if res.ExitCode != 0 {
		return encryptFailed(res.Stderr)
	}
	// 写后必观察:密文产物必须真实在盘且非空。
	info, statErr := os.Stat(outPath)
	if statErr != nil {
		return fmt.Errorf("configvault: age reported success but the ciphertext is unreadable: %w", statErr)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errs.E(CodeVaultEncryptFailed, "configvault: age produced no ciphertext output")
	}
	return nil
}

// DecryptFile 解密 archivePath 到 outPath(config.age.dec 类,Stream
// 面),明文预算 maxPlaintext 在拷贝环上执行:LIMIT+1 读出超界即
// typed PAYLOAD_TOO_LARGE,关断管道(EPIPE 终结子进程),删除部分
// 明文。任何失败结局都不留下部分明文——失败产物不是产物。
func (Vault) DecryptFile(ctx context.Context, identityPath, archivePath, outPath string, maxPlaintext int64) error {
	if maxPlaintext <= 0 {
		return errs.E(errs.CodeInternal, "configvault: decrypt budget must be positive")
	}
	st, err := executil.Start(ctx, ClassDecrypt,
		[]string{"-d", "-i", identityPath, archivePath}, nil)
	if err != nil {
		return err
	}
	keepPlaintext := false
	defer func() {
		if !keepPlaintext {
			_ = os.Remove(outPath)
		}
	}()
	f, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		_ = st.Stdout.Close()
		_, _ = st.Wait()
		return fmt.Errorf("configvault: create plaintext file: %w", err)
	}
	// LIMIT+1:第 maxPlaintext+1 个字节的到达本身就是超界证据。
	n, copyErr := io.Copy(f, io.LimitReader(st.Stdout, maxPlaintext+1))
	if copyErr == nil && n > maxPlaintext {
		copyErr = errs.E(errs.CodePayloadTooLarge,
			"configvault: decrypted plaintext exceeds the budget",
			"budget", fmt.Sprint(maxPlaintext))
		// 关断读端:子进程在下一个写入上死于 EPIPE(有界数据面纪律)。
		_ = st.Stdout.Close()
	}
	closeErr := f.Close()
	// 无论结局如何都要收割子进程;结局以已分类的 copyErr 优先。
	_, _ = st.Wait()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return fmt.Errorf("configvault: close plaintext file: %w", closeErr)
	}
	// EOF 干净到达后,exit 码才是密文认证的裁决:非零 = 认证失败
	// (错 key/篡改/截断,单一答案),部分明文已由 defer 删除。
	res, err := st.Wait()
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return authFailed(res.Stderr)
	}
	keepPlaintext = true
	return nil
}

// boundedStderrDetail 取 age 诊断行的有界首行摘要(不含密钥材料——
// age 的诊断行只有失败类别),加密/解密两个词面共用。
func boundedStderrDetail(stderr []byte) string {
	detail := strings.TrimSpace(string(stderr))
	if i := strings.IndexByte(detail, '\n'); i >= 0 {
		detail = detail[:i]
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	return detail
}

// authFailed 把解密面 age 的非零退出折成单一 typed 认证失败(错 key/
// 篡改/截断不枚举区分)。
func authFailed(stderr []byte) error {
	const word = "configvault: age rejected the ciphertext (authentication failed)"
	if detail := boundedStderrDetail(stderr); detail != "" {
		return errs.E(CodeVaultAuthFailed, word, "detail", detail)
	}
	return errs.E(CodeVaultAuthFailed, word)
}

// encryptFailed 把加密面 age 的非零退出折成「加密请求被拒」
// (naslo-l4nj):收件人非法、输入/输出 IO 失败——与密文认证无关,
// 词面与解密面分开,排障不错因归因。
func encryptFailed(stderr []byte) error {
	const word = "configvault: age rejected the encryption request (recipient or IO failure)"
	if detail := boundedStderrDetail(stderr); detail != "" {
		return errs.E(CodeVaultEncryptFailed, word, "detail", detail)
	}
	return errs.E(CodeVaultEncryptFailed, word)
}
