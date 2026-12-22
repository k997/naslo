package main

// nas-helper 的生产 Runner：Runner 窄缝的 os/exec 实现。本文件是唯一的
// 进程 spawn 面——internal/helper 不 import os/exec（internal/archtest
// 钉住），组装层之外不存在执行机制。
//
// 子进程纪律（privilege.md §2）：argv 数组永不 shell；env 用 helper 传入
// 的 SpawnEnv（字面空）原样；Pdeathsig=SIGKILL + runtime.LockOSThread
// （pdeathsig 绑 spawning thread，spawn+wait 窗口钉线程）+ Setpgid（超时
// 杀整组）；stderr 有界尾巴；WaitDelay 处理杀后 pipe 挂起的孤儿孙进程。

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"

	"naslo/internal/helper"
)

// execRunner 是生产 Runner。
type execRunner struct{}

// Run 执行一次 spawn 并上报三事实（退出码/信号/是否到终态）。err 非 nil
// 仅表示"未能启动，无任何副作用"；已启动的进程状态一律经 Invocation
// 上报，收割不出来则报 Uncertain（结果不明，调用方先观察）。
func (execRunner) Run(ctx context.Context, plan helper.SpawnPlan) (helper.Invocation, error) {
	// 一次性 stdin 的清零时机(naslo-ppry):自有 io.Pipe + copy goroutine +
	// WaitGroup——Wait(或失败的 Start)返回后先关读端唤醒自有 copy
	// goroutine(写端 Write 返回 ErrClosedPipe),等它退出(WaitGroup.Wait)
	// 再清零:此刻 plan.Stdin 的全部读者已退出,清零不与任何消费并发,
	// 时点在本函数内可证,不依赖 os/exec 对内置 copy goroutine 的内部
	// join 纪律。exec 侧 goroutine(读端→子进程)即便仍在,也只触管道
	// 读端,不触 plan.Stdin。
	var stdinCopyDone sync.WaitGroup
	var stdinRead *io.PipeReader
	defer func() {
		if stdinRead != nil {
			_ = stdinRead.Close()
		}
		stdinCopyDone.Wait()
		for i := range plan.Stdin {
			plan.Stdin[i] = 0
		}
	}()
	if plan.Timeout <= 0 {
		plan.Timeout = time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, plan.Timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, plan.Tool, plan.Args...)
	cmd.Env = plan.Env
	if len(plan.Stdin) != 0 {
		pr, pw := io.Pipe()
		stdinRead = pr
		cmd.Stdin = pr
		stdinCopyDone.Add(1)
		go func() {
			defer stdinCopyDone.Done()
			// 一次性整写:全部被子进程消费,或读端被关断(ErrClosedPipe)
			// 即退——两条路都走到 Done,清零侧的 Wait 才会放行。
			_, _ = pw.Write(plan.Stdin)
			_ = pw.Close()
		}()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Pdeathsig: syscall.SIGKILL,
		Setpgid:   true,
	}
	// 超时取消：杀整个进程组（Setpgid 的组，而非仅直接子进程）。
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	// 杀后等待窗口：孤儿孙进程持有 pipe 时不能挂死 Wait。
	cmd.WaitDelay = 2 * time.Second

	// pdeathsig 绑 spawning thread：spawn+wait 窗口钉住线程。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	stderr := &tailBuffer{max: 64 << 10}
	cmd.Stderr = stderr
	// stdout 只在计划声明时捕获（写后必观察 probe 的事实载体）；默认
	// 不设 cmd.Stdout = /dev/null，普通动作不产生被读取的标准输出。
	var stdout *tailBuffer
	if plan.CaptureStdout {
		stdout = &tailBuffer{max: 64 << 10}
		cmd.Stdout = stdout
	}

	if err := cmd.Start(); err != nil {
		// 启动失败：exec 从未发生，无副作用——确定性失败。
		return helper.Invocation{}, err
	}
	waitErr := cmd.Wait()
	inv := helper.Invocation{StderrTail: stderr.tail()}
	if stdout != nil {
		inv.StdoutTail = stdout.tail()
	}
	if ps := cmd.ProcessState; ps != nil {
		if ws, ok := ps.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				inv.Signaled = true
				inv.Signal = ws.Signal().String()
			} else {
				inv.ExitCode = ws.ExitStatus()
			}
		}
	}
	if runCtx.Err() == context.DeadlineExceeded {
		inv.Killed = true
	}
	if waitErr != nil && !inv.Signaled && inv.ExitCode == 0 {
		// Wait 报错但终态不可收割（WaitDelay 触发、wait4 异常）：结果
		// 不明——不猜成功，也不盲报失败。
		inv.Uncertain = true
		inv.UncertainReason = fmt.Sprintf("process state could not be reaped: %v", waitErr)
	}
	return inv, nil
}

// tailBuffer 是有界 stderr 尾巴：总量封顶，溢出丢头部、保末段。
type tailBuffer struct {
	buf       []byte
	max       int
	truncated bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		drop := len(b.buf) - b.max
		b.buf = b.buf[drop:]
		b.truncated = true
	}
	return len(p), nil
}

func (b *tailBuffer) tail() string {
	out := string(b.buf)
	if b.truncated {
		// 截断前缀是 helper 侧只读捕获的契约（StdoutTruncatedMark）：
		// journal.read 族据它把页如实标 partial——拼写单点在 helper。
		out = helper.StdoutTruncatedMark + out
	}
	return out
}
