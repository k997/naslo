// Package recovery 是 nas-recovery 的域面:本机恢复入口的离线能力
// (architecture.md §13「nas-recovery 在本机完成安装检查、版本回滚、
// 数据库/配置恢复、管理员恢复、诊断/日志导出和安全模式」;nasd 停服
// 的前提下运行,不依赖正常业务启动成功)。
//
// 票面(naslo-so9.1)六件事按阶段落地,加上 naslo-i3gp 的两个后续动词,
// 本包当前是八个动词的家族:
//
//	check   安装检查+数据目录权威态盘点(库存在性分类;零写入的
//	        dry-run 盘点)——inventory.go
//	restore 数据库/配置恢复(离线形态:age 配置归档 → 四道闸验证 →
//	        晋升前撤销候选会话 → 崩溃窗口排序替库 → 写后必观察)——
//	        restore.go + archive.go
//	rollback 平文件回滚(替库留下的回滚产物按三件套纪律放回)——
//	         rollback.go
//	cleanup 卸载面的 NAS 创建资源盘点与逐项确认清理(ownership 判定;
//	        保留用户数据与外部配置)——cleanup.go
//	reset   配置重置(naslo-so9.5;预览失去的引用与保留项 → 决策锚 →
//	        确认换出控制面;保留 Storage Space 用户数据与外部配置,
//	        不格式化、不清理目录、不重写外部配置;重置后经既有
//	        bootstrap 路径建立新管理员凭据)——reset.go
//	upgrade NAS 自升级(naslo-so9.2;验包→A/B 版本目录+指针单次
//	        rename 切换→health check→失败自动回滚;schema 迁移前
//	        backup 恢复点;离线升级包 manifest+哈希+ed25519 签名;
//	        升级中断三窗口重跑幂等收敛;迁移失败经常驻 marker+
//	        恢复点显式回滚)——upgrade.go
//	diagnose 诊断/日志导出(naslo-i3gp;注册来源闭集(binary/install/
//	        recovery-state)经 internal/support 的收集器+两级脱敏+lint
//	        整包门落成本地导出产物;敏感清单三类在最终字节上出站执法,
//	        命中即 typed 拒绝、磁盘零字节)——diagnose.go
//	safe-mode 安全模式(naslo-i3gp;architecture.md §13 三腿:进入时经
//	        AppQuiescer 缝停止有权管理的实例并阻止 NAS 管理应用的自动
//	        启动,模式持久化于 recovery/safe-mode.json(LoadSafeMode 是
//	        开机路径的机器可读门),External App 的自主自启恒诚实呈现为
//	        未禁用、缝谎报即 typed INTERNAL;进入显式、退出显式、永不
//	        自动退出)——safemode.go
//
// 阶段裁决修订(naslo-i3gp,2026-10-09):原「admin-reset / diagnose /
// safe-mode 属后续阶段」中的 diagnose 与 safe-mode 已按上列落地;仍属
// 后续阶段的只剩 admin-reset(在票与会话报告中记录)。
//
// 纪律(逐条对应实现):
//   - 恢复路径绝不破坏源数据:归档与身份文件只读;数据目录内的一切
//     置换都先留产物(.pre-restore 回滚产物 / .pre-rollback 弃置产物),
//     从不 os.Remove 权威态文件;
//   - fail-closed:验证不过=拒绝(宁拒不毁);marker 不明禁止自动
//     二选一(typed RECOVERY_REQUIRED);装配缺件(nil vault)=typed
//     INTERNAL,不静默降级;
//   - 先灭后换(DB 等价物,naslo-avp:会话是控制库 sessions 表的行):
//     确认门、归档验证、决策锚全部通过之后,每一条晋升路径在被晋升者
//     还在原名时整体撤销其 ACTIVE 会话行(restore 的候选、rollback 的
//     产物,同一 helper);恢复/回滚出来的库都不得带活旧会话
//     (architecture.md §13「凭据恢复后撤销旧会话,不能复活旧登录」;
//     docs/lessons/identity-security.md §2;protection.configimport
//     同一裁决的在线等价);
//   - 崩溃窗口排序(docs/audit/nexora/reports/recovery.md §4/§5.9,
//     Nexora reality.go 移植):marker 先落盘;活库主文件先于其
//     -wal/-shm 改名(先改 wal 会孤儿化已提交帧);提升前清 stale
//     side file;目录 fsync;每个中间态都可由重跑幂等修复;
//   - SQLite 三件套是同一个单元:主文件与 -wal/-shm 一起改名、一起
//     保留、一起提升;
//   - 写后必观察:替库后重新打开实际状态验证(schema/化身/完整性/
//     外键),不过即 typed OPERATION_UNCERTAIN,绝不折成伪终态。
//
// wire 契约(落盘形状,不随手改名):数据目录布局常量(layout.go)、
// 恢复产物与 commit marker 名、配置归档读面词汇(唯一出处 internal/
// configarchive,archive.go 保留域 API 别名)。布局常量与 cmd/nasd(已退役,naslo-mht4)/
// wiring.go(组合根自认的「安装脚本/nas-recovery 与 nasd 必须落在同一
// 路径」的单一事实来源)逐字对齐;package main 不可 import,重declare
// 的漂移由 cmd/nas-recovery 的钉测与真实导出器往返钉测对齐。
package recovery
