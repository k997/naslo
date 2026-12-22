// Package logs 是 NAS 运行日志（journal 类）的在线查看域（naslo-uty.11，
// qna/03 §B4「System Logs → NAS 自身 + 已纳管 Provider/Managed App 关键
// 日志，必要时高级查看宿主日志」；uty.7 的关票交付是 audit-events 审计
// 读面，NAS 自身运行日志在线查看在本包落点）。
//
// 分层（§B4 口径，本票的诚实边界）：
//
//   - scope=nas —— NAS 自身：nasd/nas-helper 等部署自持 unit 的 journal
//     合并流（unit 集是部署事实，装配注入）。nasd 内部子进程（ftpsftp/
//     syncsftp 服务端、restic 引擎等 executil 子进程）的输出随 nasd 进
//     程进 nasd.service 的 journal，天然落在本范围内。
//   - scope=managed —— 已纳管服务：经登记面注册的原生宿主服务
//     （providers/native 记录的 unit）。可读集 = 当下在册的托管 unit，
//     经 ManagedUnits 端口逐次取（不缓存）；不在册的 unit 是 NOT_FOUND，
//     绝不放行——否则本 scope 就是「任意宿主 unit 日志」的后门。
//   - 宿主全量日志（任意 unit / 全局流）归 §B4「高级查看」：能力门未
//     裁决，不入本票词表。词表没有的后门不存在。
//
// 通道：journal 访问要特权，经 nas-helper 的 journal.read 动作族
// （journalctl json 行，argv 红线与词形门在 helper）读取。本包持有业务
// 授权（scope/unit/level/时间窗的裁决与分页预算），helper 持有系统目标
// 安全（architecture.md §12）。
//
// 读面纪律（uty.7 audit-events 读面同款）：预算（行数/时间窗）钉死、
// 倒序（最新在前）、游标分页、typed 词表拒绝。游标是定宽 canonical UTC
// 时间戳（jsonx 布局，persistence.md §4 字典序即时间序）；journal 是
// 微秒精度，边界推进自减 1µs 保证页间不重不漏——同一微秒内多条记录跨
// 页边界时整组同进退，极端并发下可能跳过 1 条（微秒碰撞是 journal 的
// 分辨率极限，读面如实声明此界，不假装有 entry 级游标）。
package logs
