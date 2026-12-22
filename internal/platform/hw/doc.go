// Package hw — 硬件 Adapter：CPU/内存/温度/SMART/磁盘/UPS 状态探测，主动控制仅在已验证支持时提供。
//
// 当前落地的是主机硬件观察器（M2 naslo-4at；复用旧仓 host/real.go +
// devicegraph.go 与 smb prober + legacyobserve 的可复用件，docs/reusable-code.md
// #43/#39）。一次 Observe 采集主机存储与服务监听的真实状态：
//
//   - lsblk 拓扑：唯一外部命令是冻结参数向量 frozenLSBLK（--json --bytes）；
//     SIZE 列 flexSize 双形兼容（JSON number 与 humanized string，D-7/D-9 回归）；
//   - mountinfo：/proc/self/mountinfo 解析，路径字段 \040 八进制反转义，
//     huge dev_t（st_dev 大位宽 major:minor 解码）；
//   - statfs：每挂载点的容量/inode 事实（含 f_bavail 服务实际可用）；
//   - sysfs：块设备 I/O 错误计数（ioerr_cnt）与 ext4 errors_count；
//     ENOENT = 合法缺席（不是错误），计数缺席保持 Unknown（nil，不填零）；
//   - /proc/net/tcp(6) 监听套接字解析（按端口与全表两副面孔）与 TCP 端口
//     bind 探测（EADDRINUSE = 本地已有套接字持有者）。
//
// Coverage 三态（FULL/PARTIAL/FAILED）如实报告：部分观察源失败不假装完整，
// 缺哪项可查（SourceErrs 逐源记录）；全部主源失败才是 FAILED，它不是空集。
//
// 边界纪律：
//
//   - 观察结果用本包自己的结构体表达——platform 不得 import domain
//     （archtest 规则 d），身份判定/五级判定等领域裁决在上层；
//   - 一切只读：不写任何系统状态；bind 探测立即关闭，不持有任何套接字；
//   - 观察时间由调用方注入（Real.Now），本包不把 time.Now 焊死进结果；
//   - 错误模型走 naslo/internal/errs，新码在包 init Declare/Define。
//
// 参见 docs/architecture.md §3.2、§4.2、§10。
package hw
