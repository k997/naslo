// Package smb — Samba Provider：共享 binding 的发现、配置与验证，保持 Samba 已有运行方式。
//
// 已落地（naslo-f7k.2）：
//   - renderer.go：smb.conf 管理片段纯渲染器——结构化输入（share 定义：
//     路径/可见性/guest 开关/权限语义，词汇对齐 sharing domain）→
//     确定性字节 + SHA-256 digest；结构字符（`[`/`]`/换行/CR/NUL/`%`/
//     `;`/`#`/控制字符）一律 typed 拒绝，不做转义绕过；
//   - observer.go：三级证据链（L1 网络可达 ping / L2 配置可解析
//     testparm -s -v / L3 渲染重发射 digest 比对），各自 typed、互不
//     冒充（§5.2：配置可解析、reload 成功、服务可用是三种证据）；
//     汇总落存储域既有 availability 词汇（Available/Unavailable/
//     Unknown），Unknown 优先——不可观察≠健康。
//
// 已落地（naslo-f7k.3）：
//   - commands.go：全部命令类（观察探测 smb.ping/smb.testparm +
//     控制 smb.control.reload/shutdown/daemon + 账号 smb.passwd.set/
//     smb.user.add），executil 编译期注册表，argv 白名单钉死；控制与
//     账号类 CancelSafe=false（效果发出型，被杀=EXEC_UNCERTAIN）；
//   - control.go：Apply（写片段+备份→读回复核→reload→ObserveLoaded
//     三态回执；观察不重放，SH-19）与 Start/Stop（完成证明=端口重
//     观察，HOST-010）；实例参数化 Spec，宿主/容器形态由用户选择
//     （§5.2，不写死宿主 smbd）；
//   - sync.go + account_ledger.go：账号供给两条路径（显式建立/占位
//     供给）+ 每账号互斥 + 代次门（NX-0048：占位永不覆盖已建立凭据，
//     uncertain fail-closed）；门持久化在控制库 v024 smb_account_gates
//     台账（naslo-eo2：独立 JSON 文件是第二控制面持久态，迁库收敛为
//     单一写事务）；密码只走 stdin（executil.RunWithStdin
//     一次性契约），D-42 quirk（smbpasswd 只认 -c、smbcontrol 认
//     --configfile=）钉死在 argv 白名单与竖切测试。
//
// 后续任务（naslo-f7k.4+）：权限 binding/有效权限；f7k.5 纵向切片
// 验收：导入→共享→SMB 读写（协议级"已加载"证明落在那）。
//
// 会话枚举与撤权终止（naslo-hm4.5，architecture.md §6.1"协议权限变更…
// 在支持时结束相关会话；不能证明旧连接失效时报告范围与状态"）：
//   - sessions.go：smb.status（smbstatus --json 枚举，D-47 id-keyed 形状）
//     与 smb.session.close-share（smbcontrol 总线姿势的 share 级强断）；
//     交付与证明互不冒充——close-share 的 ACK 不是证据（沉默投递，实测
//     未知 share 也 rc=0），完成判定只认撤权后重枚举；枚举腿缺席
//     （Samba 4.25 smbstatus root-only，实测 -f 不豁免）时回执如实
//     unknown 带范围，绝不谎报 drained；
//   - sessions_vertical_test.go：真二进制竖切（非 root 诚实降级腿 +
//     root 枚举级终止腿，VM 场景 tests/vm/scenarios/smb-drain-vertical.sh）。
//
// 部署拓扑（naslo-b26o/x3ko 裁决，替代 nasd 时代「进程内拉起同 uid
// smbd、六目录与配置同居 nasd 属主树」形态）：smbd 生命周期归宿主服务
// 管理域（systemd 单元 naslo-smb.service / OpenRC / runit 同族模板），
// 以 root 常驻（标准 Samba 多系统用户 per-connection uid 语义）；六目录
// 与受管配置迁出 Manager 写面至 root 属主树 helper.DefaultSMBRoot。
// 本包在 Manager 形态的取法（NewControlWithEffects）：
//   - 配置写/备份腿经 helper 受控动作（内容词表门 + fd 锚定原子写；
//     Manager 对 root 属主树零直写）；
//   - reload/close-share/status 腿经 helper 的 pinned argv 动作（本包
//     构建器与 helper 的 argv 构建器逐字同形，外部测试对照钉死）；
//   - smbd 生命周期类（daemon/shutdown）在 Manager 形态 typed 拒绝
//     （UNSUPPORTED）——启停归宿主服务管理域；
//   - 观察腿（ping/testparm/渲染读回/NEGOTIATE/smbclient）保持本进程
//     （配置 0640 root:naslo 组可读）。
//
// 同 uid 不可分离与文件级符号链接零竞窗的取证（naslo-m7aa/x3ko）随本
// 拓扑关闭：六目录 0700 root:root，业务 uid 零属主零遍历。
//
// 参见 docs/architecture.md §5.2。
package smb
