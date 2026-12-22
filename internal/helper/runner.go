package helper

// 进程 spawn 的窄缝。internal/helper 不 import os/exec（internal/archtest
// 钉住）：注册表渲染 argv、跑全部门，spawn 机制由 cmd/nas-helper 注入
// Runner 实现。这样"无通用 exec"是可静态判定的陈述——helper 包内只存在
// 封闭动作名的绝对路径工具调用，不存在任意命令面。

import (
	"context"
	"time"
)

// SpawnPlan 是一次已过门的 spawn 计划：绝对路径工具、不含 argv[0] 的
// 参数、精确环境与声明的超时。env 永远由 SpawnPolicy 决定，wire payload
// 无任何环境携带面。
type SpawnPlan struct {
	Tool    string
	Args    []string
	Env     []string
	Timeout time.Duration
	// Stdin carries a narrowly allowlisted one-shot payload to the child. Only
	// the SMB passdb password action populates it; the runner must clear these
	// bytes after the spawn completes and must never log or persist them.
	Stdin []byte
	// CaptureStdout 声明捕获子进程 stdout（有界尾巴进 Invocation 的
	// StdoutTail）。声明即契约：默认不捕获（stdout 落 /dev/null），
	// 只有写后必观察 probe 置位——普通动作不产生被读取的标准输出。
	CaptureStdout bool
}

// Invocation 是一次 spawn 的三事实上报（退出码 / 信号 / 是否到终态；
// privilege.md §4：推断归调用方）。
type Invocation struct {
	// ExitCode 在 Signaled=false 时有效。
	ExitCode int
	// Signaled 表示子进程死于信号。
	Signaled bool
	// Signal 是信号名（如 "killed"）。
	Signal string
	// Killed 表示本 helper 主动击杀（超时杀整组）。
	Killed bool
	// StderrTail 是有界的诊断尾巴（保留末段）。
	StderrTail string
	// StdoutTail 是有界的 stdout 尾巴（保留末段）；仅当计划声明
	// CaptureStdout 时被填充（写后必观察 probe 的事实载体）。
	StdoutTail string
	// Uncertain 表示无法上报终态（收割失败等）——结果不明，调用方必须
	// 先观察，绝不当作失败盲重试。
	Uncertain       bool
	UncertainReason string
}

// Succeeded 报告观察到的成功终态：退出 0 且未死于信号且非结果不明。
func (inv Invocation) Succeeded() bool {
	return !inv.Uncertain && !inv.Signaled && inv.ExitCode == 0
}

// SpawnEnv 是每个 spawn 的精确环境：字面空（privilege.md §2——注入面为
// 零；canary 环境变量测试钉此纪律）。工具由绝对路径启动，无 PATH 需求。
var SpawnEnv = []string{}

// Runner 是 spawn 缝。实现必须：不经 shell、argv 数组直传、env 用
// plan.Env 原样、超时后杀进程组并上报 Killed。生产实现见
// cmd/nas-helper（os/exec）；测试用假 runner。
type Runner interface {
	Run(ctx context.Context, plan SpawnPlan) (Invocation, error)
}

// RunnerFunc 适配函数为 Runner。
type RunnerFunc func(ctx context.Context, plan SpawnPlan) (Invocation, error)

// Run 实现 Runner。
func (f RunnerFunc) Run(ctx context.Context, plan SpawnPlan) (Invocation, error) {
	return f(ctx, plan)
}
