// Package executil — 子进程执行器：所有子进程 Provider 的单一执行面
// （旧仓 restic_runner + rclone_runner 的合并纪律，docs/reusable-code.md #40/#41）。
//
// 命令类在编译期注册：每个类钉死可执行文件绝对路径、argv 形态（白名单）、
// 可透传的 env 键、per-class timeout、WaitDelay、有界采集上限与 cancel-safety。
// Run/Start 只接受类名；白名单外的 argv 与 env 键在 spawn 之前被 typed 拒绝
// （零副作用可证）。装配在 init 里 Register，启动时 Seal 冻结注册表。
//
// 进程环境是最小显式集：子进程从不继承宿主环境——PATH/HOME 钉定为受控
// 常量（naslo-a6ah：调用方环境不进子进程），请求只可携带类白名单键
// （canary 注入测试钉死）。
//
// kill 分类顺序是契约（docs/lessons/concurrency.md §3）：先判 ctx 事实
// （调用方取消 / per-class 超时），再判 ExitError；ExitCode<0 = 被信号杀
// （外部 SIGKILL/OOM——两个 context 都活着时 wait status 才说话）。自行退出
// 任何退出码都是观察到的结果（Result.ExitCode, nil error）——错误通道只留给
// “没有观察到任何结局”（被杀、起进程失败）。被杀的 cancel-safe 类回答
// typed cancellation；被杀的非 cancel-safe 类回答 EXEC_UNCERTAIN——效果范围
// 不可证明，禁止盲重试，必须重新观察。
//
// Pdeathsig(SIGKILL)+LockOSThread：子进程（及其 fork 后代）绝不晚于本进程
// 死亡，不留孤儿。流式面走 os.Pipe（内核级关闭语义：consumer 关读端 →
// producer EPIPE 收口，§2/NX-0466），大输出从不整体驻留内存。
//
// 参见 docs/architecture.md、docs/lessons/concurrency.md §2/§3。
package executil
