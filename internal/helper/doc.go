// Package helper 是 nas-helper 的通信与执行边界（docs/architecture.md §1、
// §12）：本机私有通信验证调用方，只接收结构化、有限范围的系统动作；拒绝
// 任意命令、任意路径和不受限后端控制入口。业务授权在领域，系统目标安全在
// helper。
//
// 形态（docs/lessons/privilege.md §1/§3 的被验证内核）：
//
//   - 本机 unix socket（目录 0750 root:naslo、socket 0660 root:naslo；
//     生产组 naslo 由 nas-helper 单元 Group= 给出，进程内只钉权限位），
//     SO_PEERCRED 读对端真实 uid；默认拒绝 allowlist 之外的 uid（uid 0
//     也不例外），显式 AllowUIDs 才放行——部署姿态声明，不接受"任何人"。
//     0750/0660 是授权调用方 nasd（运行身份 naslo:naslo）可达的最小放宽：
//     0700 root:root 时代 allow-uid 放行的 uid 物理不可达，uid 门形同虚设
//     （naslo-9fu VM 实证 2026-10-07，naslo-69j 三方收敛）。
//   - 4B 大端长度前缀 JSON 帧（请求 1 MiB / 响应 8 MiB 分开限）；严格解析：
//     重复 key、未知字段、超深嵌套、尾随数据全拒（internal/jsonx）。
//   - 编译期 typed action registry：动作 = 类型名 + 绝对二进制路径 +
//     typed payload → argv 渲染；Types() 枚举即安全边界的机器可查陈述。
//     没有 Exec/Shell/任意路径写；本包不 import os/exec（internal/archtest
//     钉住），进程 spawn 由 cmd/nas-helper 注入 Runner 接口。
//   - pre-spawn 全门：未知动作/参数校验/封闭词表/路径检查/mount 目标探针
//     /目标盘二次核验（format 与 wipe 两族同一道门）全部先于任何子进程
//     spawn；动作只开放八族 mount/umount（mount.add 门期锚定目标身份，
//     效应后按 mountinfo 词形 + no-follow 身份重走双重读回，可观察分歧
//     一律结果不明——naslo-yp2s；mount.remove 效应后按 mountinfo 读回
//     目标词形确已缺席——naslo-2h61k）、受控文件写、fstab 持久化、
//     disk.format（真实 mkfs，payload 携带领域闸核验过的受控盘证据，
//     helper 按本机只读事实独立复核，写后 blkid 读回认账——naslo-1pq）、
//     disk.wipe（真实 wipefs 签名擦除，同门同证据纪律，写后 blkid 缺席
//     读回认账——naslo-eh4；secure erase 裁决不入族，见 actions_wipe.go
//     族头注）、network.addr/route（iproute2 精确 argv，naslo-dz8.1）、
//     network.link（add/del/master/nomaster/primary 五动作，iproute2
//     精确 argv，Bond/VLAN/Bridge 创建/删除/收编/脱离/主成员，
//     naslo-dz8.1 续作腿+primary 执行轴）、svc.unit.start/stop
//     （systemctl unit 启停，unit 名词形门，结算归调用方 is-active
//     重观察——naslo-lim.6）、journal.read（宿主 journal 只读取数，
//     journalctl json 行 + 行数/时间窗/优先级封闭词表，非零退出=观察
//     到的读失败——naslo-uty.11）、storage.agg.<class>（聚合创建链的
//     特权受控执行通道，naslo-tr4p：mdadm/btrfs/lvm 命令类以 root 执行
//     的结局交付型动作——类规格（工具/argv 白名单/预算/读写性）从
//     executil 编译期注册表单源取用，效应类成员盘二次核验门与 format/
//     wipe 同一道 gateBlockTarget，观察到的任意退出码按结果交付、三态
//     折叠归调用方 provider 效应面）。
//   - flock 单实例（<socket>.owner 锁文件不删）；错误体携带结构化 decision
//     （拒绝是决策不是传输错误）；客户端 EPIPE drain 解出排队中的拒绝帧。
//   - 逐动作审计（naslo-ykml）：服务面每个请求帧恰一行、身份拒绝与帧级
//     违规各一行——uid + 动作名 + 封闭词表 decision/code/reason token 的
//     单行 key=value，payload 不入行；落点为组合根注入的审计缝（生产 =
//     stdlib log → stderr → journald，防篡改与轮转由 journald 承担：
//     root-only、按其轮转/封存策略），取证面独立于 nasd 与 DB。
package helper
