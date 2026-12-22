// Package protection — Snapshot 与 Backup：快照页面、备份任务与历史恢复
// 入口；与 Sync 保持三种产品语义。
//
// 本包当前拥有 Backup 域层(naslo-lrj.2,architecture.md §8.1):
//
//   - Backup Task 模型(task.go):直接保存 Source、Target、Schedule、
//     Retention;Target 只存仓库位置形状,凭据不进任务行;日程与保留
//     只存能解释的词汇(schedule.go/retention.go)。
//   - 调度数学(schedule.go):slot=UTC 日期;只看最近一个到期 slot,
//     错过最多补 1 次,不回放积压;消费窗口单调 CAS,循环持有界轮询
//     盯下一 slot,绝不 success-ack(operations.md §5,audit sync.md
//     "schedule.go → reuse:唯一 slot/最多补 1 次")。
//   - runKey 确定性幂等(keys.go):scheduled 运行的 runKey =
//     taskUID@slot,pointUID/tag 单向派生——崩溃恢复的判定材料只有
//     "外部读回"和"本地台账"两个(N-0568)。
//   - recovery_points 账本(points.go):只增不删;四轴普通列
//     state/accessibility/integrity/verification,CHECK 钉死词汇;
//     受损点不充数不成为删除候选。
//   - 未锚定引擎快照登记面(orphans.go,protection_orphan_snapshots,
//     naslo-qyrd6):捕获证明 SnapshotID 之后、acceptance 之前先落 OPEN
//     行(事前证据,不是失败后的补写);AcceptCapture/RecordAccepted
//     失败或进程死亡都留下机器可读的孤儿事实。落账成功 settle
//     ANCHORED,保留清理证实移除/缺席 settle RECLAIMED/PROVEN_ABSENT。
//     保留清理的决策集 = 账本候选 ∪ (OPEN 且不在账本上的快照);GC
//     result 的 orphans 块携带这些 id 的登记面归属。
//   - 保留 GC(retention.go + service.go KindBackupGC):keep floor +
//     decided-set 冻结(digest 锚定),执行前重验,漂移即拒;失败或
//     取消不能把仍存在的历史记录为已删除。
//   - GC 显式重提交(gc_resubmit.go KindBackupGCResubmit,naslo-scbx.1):
//     同候选集 FAILED Operation 的自动调度永续终态重放(scbx 取证钉测);
//     用户显式重提交以独立且自身可幂等重放的尝试身份另开 DANGEROUS 新
//     尝试(提交人绑定确认),执行面重推导账本决策集(健康×在场×
//     KeepLast),确认后漂移即拒并要求 re-plan + re-confirm;删除核心与
//     自动腿共用 runDecidedRemoval,执行前重推导门(naslo-7k7x)也在该
//     核心内——两条执行路径过同一道门,过期冻结集不得击穿 KeepLast 地板。
//   - 引擎消费端口(port.go):本域声明自己的窄接口与事实类型,
//     生产装配把 restic.Repo 适配注入;领域永不 import Provider 包
//     (与 sharing/storage 的消费方小接口同族)。引擎结局不可证明
//     (ErrUncertain)→ 运行封存 interrupted 等重观察,永不盲重试。
//   - 历史恢复(restore.go/restore_service.go,naslo-lrj.3):恢复默认
//     隔离(引擎只写 run 私有暂存,发布是域的逐 item 动作)+ 冲突
//     FAIL only(绝不覆盖)+ NAMES_CONTENTS_ONLY + 选集 untrusted
//     再准入 + 执行面 manifest digest 复核(NX-0307)+ 逐 item 发布
//     账本(restore_items,断点续做:已发布跳过未发布重做);
//   - 验证(verify.go,naslo-lrj.3):两级 CONTENT_METADATA(锚定清单
//     重推导)/RESTORE_DRILL(真走 restore 缝 + 逐 item 数据读回),
//     证据按 (point, level) 精确落账——级与点都不继承;drill 失败的
//     具体证据升级 integrity DAMAGED,passed 的 drill 愈合(机制失败
//     不升级)。
//   - Snapshot 产品面(snapshot.go/snapshot_service.go/snapshot_restore.go,
//     naslo-dpt.1,architecture.md §8.1「Storage Space 可选能力,后端原
//     生历史」):能力探测+禁用态(无引擎装配=全员禁用,typed
//     SNAPSHOT_UNSUPPORTED,不伪造入口)、创建(同步原子,读回优先)、
//     非破坏性历史读取、复制恢复(冲突 FAIL only)与覆盖恢复(DANGEROUS
//     停 queued 等 Confirm;冻结占用集 digest 重验,绝不放宽绝不静默收
//     窄;安全快照先于第一次目标写入——不默默丢弃较新历史)。引擎端口
//     可选注入(EnableSnapshots 先于 RegisterKinds);internal/providers
//     尚无快照 Provider 时禁用态链路即合法交付。Sync 属后续票。
//   - 外部仓库登记面(external.go/external_service.go/external_restore.go,
//     naslo-dpt.4,architecture.md §8.1「复用已有仓库和可识别配置,不因
//     为检测到纯 shell 脚本就取得脚本执行授权」、问答 G18):用户已有
//     的 restic 仓库 NAS 不重建只接入——登记(真引擎验证先行:restic
//     snapshots 真跑 + cat config 读回,验证失败不登记)、密码密封引用
//     (SecretSealer 端口,材料只在登记时刻穿越一次)、只读浏览(快照
//     列表/树投影,symlink 等特殊节点计数不投影)、恢复出口(显式目标
//     +暂存隔离+逐 item 发布+暂存/覆盖双射完整性门,没有 overwrite 词
//     ——外部仓库没有"原位置"语义,仓库本体永不写)。登记≠接管钉在
//     类型上:ExternalRepoSession 只有四个读/提取动词(无 capture/
//     forget/prune,反射钉测),登记行词汇无 retention/schedule。引擎
//     词词汇只有 "restic"(borg 本机无二进制,typed 禁用词如实回答);
//     登记簿端口 Port 注入,进程内实现交付,SQLite 落库属装配票。
//   - 外部备份发现面(external_discovery.go/external_discovery_parse.go,
//     naslo-dpt.9,问答 G18「尽量发现/导入 restic/rclone/rsync」):通道
//     (DiscoverySource 端口;生产实现 internal/providers/backupscan:
//     systemd timer/crontab/脚本路径/rclone 在场性,零 spawn)产出原始
//     命令行,域侧保守识别(选项表逐词钉自真实 rsync 3.5.1/restic
//     0.19.1 --help,live 钉测对真二进制+testdata 逐字对账;任何 shell
//     会展开的形状一律 OPAQUE)。发现行是纯读投影,零持久化,不进
//     externalrepo 账本(那是真验证过的仓库)。导入判定表:可理解 ∧
//     满足备份最低契约(引擎词 restic + repo 形态 + 单源任务形状)才可
//     导入 Backup Task;rsync 镜像语义 typed 拒(MIRROR_ONLY);rclone
//     本机缺席未钉词形,词在案恒 OPAQUE(RCLONE_UNPINNED,borg 先例);
//     不可解析只登记外部信息。导入=CreateTask 受理门,零 operation、
//     日程恒手动(crontab 本地时间 vs 内部 UTC 墙钟,不静默换算)、保留
//     恒关闭——脚本执行授权永不取得。
//
// 运行生命周期归 internal/operation 框架(§9);本域注册
// KindBackupRun/KindBackupGC/KindRestoreRun/KindVerifyRun/
// KindSnapshotRestore/KindExternalRestore。
//
// 参见 docs/architecture.md。
package protection
