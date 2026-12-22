// Package files — 文件：浏览/操作、上传下载、回收站、预览/索引入口、文件历史入口。
//
// 参见 docs/architecture.md。
//
// # 递归/批量文件操作(naslo-d9x.5)
//
// copy/move/delete 以 Operation 承载:Service 把三个 kind(files.copy /
// files.move / files.delete)注册进 operation runner(RecoveryResume —
// handler 从自己的持久证据续做),提交即落 operations 行并触发进程内执行。
//
// 逐 item 证据列(file_op_items,迁移 v011):每 item 一行,状态词汇
// PENDING/STAGED/DEST_DURABLE/DELETE_PENDING/DONE/FAILED/UNRESOLVED,
// 携带路径 + inode 锚(dev/ino/mtime/size)+ staged 摘要 + 目的端身份
// 回执。崩溃恢复按列逐项判定(architecture.md §9 恢复表,移植自旧仓
// NX-0376 的 21 个场景形状,见 recovery_nx0376_test.go 的逐场景映射):
//
//	补记:目标存在且 digest/身份匹配 → 只记证据,零文件变更
//	部分:可证部分(如目的端已发布而源不可证) → 记录 PARTIAL 事实,绝不提升 DONE
//	续做:可证未执行(锚定源仍在、目的端空闲) → 按冻结顺序从断点继续
//	未决:不可判 → UNRESOLVED + COMMIT_UNCERTAIN,保留占用,永不自动猜
//
// 三条硬纪律:
//   - 跨 FS move 条件删源(§6.2):目标 durable 落定后,删除源前做 inode
//     锚 + 写前重证——重 stat 源,dev/ino/mtime/size 与证据记录一致才删;
//     不能证 → 保留源 + UNRESOLVED,绝不盲删(executor.deleteSource)。
//   - 批间让出写连接(§9 批量工作让出公共持久化资源):每批(有界
//     Config.BatchSize)结束在批边界显式空闲写路径 Config.YieldWindow,
//     防止逐 item 短事务背靠背占死唯一写连接饿死控制面写;计数经
//     Stats() 可观测(yield_test.go 红绿对照)。
//   - D-13 零 item 守卫:空批在受理时 typed 拒绝(SCHEMA_INVALID),
//     绝不进 queued(被受理的计划必须有步骤可跑)。
//
// # 回收站(naslo-d9x.6)
//
// 回收站按 SharedFolder 可选启用(启用开关存 Files 域自管的
// file_trash_policies,folder UID 作不透明引用;无策略行 = 未启用,
// fail-closed)。入站是单次同 FS 原子 rename(§6.2:同步完成,不进
// Operation),写序为 MF-009 裁决的「锚定源 → 独占 slot → 落 PREPARED
// intent → rename → 双端目录 fsync → CAS ACTIVE」;rename 失败 = 权威
// ABANDONED(什么都没动);崩溃窗口由 RecoverTrash 沿 intent 双端核对
// (inode 锚)结算。条目六状态 PREPARED/ACTIVE/RETIRING/RESTORED/PURGED/
// ABANDONED(迁移 v018 CHECK 钉死);到期只形成候选(ExpiryCandidates,
// 永不自动删);清空 = 独立确认 Operation(kind files.trash.purge,
// DANGEROUS):确认冻结决策集 digest,执行重导比对,漂移 typed
// TRASH_DRIFT 拒且一个不删;逐条 ACTIVE→RETIRING 的 CAS 是与 restore 的
// 串行点。隔离区在保留命名空间 .naslo-trash 下,读写两个面都不可见。
//
// 文件 I/O 全部在写事务外(persistence.md §2):ledger 只落 CAS 事实,
// fsync/rename/copy 在 executor 的纯文件系统函数里完成。域间零 import:
// 授权经注入的 Authorizer port,路径只接受 view root 相对路径(只访问
// 已导入空间),装配在 cmd/nasd。
package files
