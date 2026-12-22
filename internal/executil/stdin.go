package executil

// 有界 stdin 写面(naslo-f7k.3)。这是 smbpasswd「秘密只走 stdin」的支撑面,
// 不是通用管道(docs/audit/nexora/reports/adapters-a.md:76/133:凭据写=秘密
// 只进 stdin,绝不进 argv——process list 不是秘密仓库;docs/lessons/
// identity-security.md §3:stdin 逐字节断言 + argv 负断言)。
//
// 面的最小性:类形状密封它接受的一切输入通道,stdin 与 argv 白名单同族——
// StdinMax=0 的类给非空秘密 = spawn 之前 typed 拒绝;正上限封顶在
// maxStdinWrite(Linux PIPE_BUF),写面因此是"单发、不阻塞、无中间态"的:
//   - 不阻塞:读端存活时 ≤PIPE_BUF 的 write 整体进内核管道缓冲即返回;
//   - 无中间态:读端已死则立即 EPIPE——不存在"写了一半卡住"的第三态,
//     交付事实二值化进 Result.StdinComplete。
//
// 秘密卫生(本文件的三条硬规则):
//   1. 秘密是调用方递入的 []byte,Run 前后任何出口都原位清零(一次性);
//      本包从不复制它(写入直接引用调用方切片的窗口,无中间副本)。
//   2. 秘密绝不进 argv、env、错误消息、日志——它只有一个出口:管道。
//   3. 分类链不因 stdin 改动(execClass 的裁决注释):写失败不掩盖已观察
//      到的退出结局。

import (
	"context"
	"fmt"
	"io"

	"naslo/internal/errs"
)

// maxStdinWrite is the hard registration cap for Class.StdinMax: 4096 bytes
// = Linux PIPE_BUF. A write at or under PIPE_BUF to a pipe with an open read
// end is atomic with respect to other writers and never blocks on buffer
// space at this size — the two properties the one-shot secret face relies on.
// (Non-Linux builds keep the same conservative bound; the bounded one-shot
// face is the security property, kernel atomicity the performance one.)
const maxStdinWrite = 4096

// RunWithStdin executes one registered command class with a ONE-SHOT stdin
// payload: the class's pinned argv/env face is unchanged (argv whitelist,
// minimal explicit environment), the secret rides the pipe and NOTHING else.
//
// The secret contract:
//   - 一次性:secret is zeroed in place on EVERY return path (success, typed
//     refusal, kill) — the caller must not reuse the slice after the call;
//   - 形状密封:a class with StdinMax == 0 refuses any non-empty secret
//     pre-spawn (EXEC_ARGV_REJECTED — zero side effects, the child never
//     existed); a secret over the class's StdinMax refuses the same way;
//   - 不旁漏:the secret never appears in argv, env, error text or logs —
//     its only outlet is the pipe, and the delivery fact surfaces as
//     Result.StdinComplete (see execClass for the failure classification).
//
// Consumers must still treat the command's ACK as unproven (exit 0 +
// StdinComplete is an ACK, not evidence of effect — 写后必观察,
// docs/lessons/config-mutation.md §1).
func RunWithStdin(ctx context.Context, className string, args, env []string, secret []byte) (Result, error) {
	// 任何出口(含 pre-spawn 拒绝与类查找失败)后缓冲区清零。
	defer zeroSlice(secret)
	c, err := lookupClass(className)
	if err != nil {
		return Result{}, err
	}
	if len(secret) > 0 {
		switch {
		case c.StdinMax <= 0:
			return Result{}, errs.E(CodeArgvRejected,
				fmt.Sprintf("executil: class %q does not accept stdin (StdinMax=0); the one-shot payload was refused pre-spawn and zeroed", c.Name),
				"class", c.Name)
		case len(secret) > c.StdinMax:
			return Result{}, errs.E(CodeArgvRejected,
				fmt.Sprintf("executil: class %q stdin budget is %d bytes, payload is %d bytes; refused pre-spawn and zeroed", c.Name, c.StdinMax, len(secret)),
				"class", c.Name)
		}
	}
	return execClass(ctx, c, args, env, secret)
}

// deliverStdin performs the one-shot delivery and folds write+close into the
// single boolean delivery fact the Result carries. Deterministic unit
// coverage: a closed pipe read end (the child exited or closed stdin first)
// fails the write — false; a live reader accepts the whole ≤PIPE_BUF payload
// — true. The payload bytes are never named in any error.
func deliverStdin(w io.WriteCloser, p []byte) bool {
	werr := writeAllStdin(w, p)
	cerr := w.Close()
	return werr == nil && cerr == nil
}

// writeAllStdin drains the whole payload into the pipe, passing through
// short-write accounting. It NEVER names the payload in an error: pipe
// failures are kernel facts (EPIPE/EBADF), the bytes are not evidence.
func writeAllStdin(w io.Writer, p []byte) error {
	written := 0
	for written < len(p) {
		n, err := w.Write(p[written:])
		written += n
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// zeroSlice clears the buffer in place. The slice is the single copy (this
// package never duplicates the payload), so this is the whole cleanup story;
// the caller's own buffers beyond this slice are its responsibility.
func zeroSlice(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
