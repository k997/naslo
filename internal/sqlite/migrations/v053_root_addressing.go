package migrations

// v53:根寻址三列的补列迁移(naslo-7lnn)——oivm.3(6781a38)原地修订了
// 已应用的 v011/v014/v018(file_op_items.src_root/dst_root、
// upload_sessions.root_id、file_trash_items.root_id),版本号已越过这三版
// 的存量库永不重跑修订后的 DDL,缺列使 opdb 查询在 prepare 阶段即报
// "no such column"(nas-a 实库:boot upload reconcile crash 循环,
// 2026-10-12 journal)。本迁移把这些列作为新版本追加给所有库:
//
//	ALTER TABLE upload_sessions   ADD COLUMN root_id  TEXT NOT NULL DEFAULT '';
//	ALTER TABLE file_op_items     ADD COLUMN src_root TEXT NOT NULL DEFAULT '';
//	ALTER TABLE file_op_items     ADD COLUMN dst_root TEXT NOT NULL DEFAULT '';
//	ALTER TABLE file_trash_items  ADD COLUMN root_id  TEXT NOT NULL DEFAULT '';
//
// 配套裁决(提交信息为准):已应用迁移禁止原地修订,必须追加新迁移。
// 因此 6781a38 对 v011/v014/v018 的原地修订在本批回退为已发布的原形,
// 形状改动整体移入本迁移——保留修订版再加 ALTER 会让 oivm.3 之后
// bootstrap 的库在 v53 撞 "duplicate column name"。回退后所有库
// (存量/全新)在 v53 时刻的入参形状一致,一条静态 SQL 通吃两条升级线。
//
// 形状:TEXT NOT NULL DEFAULT ”(v021/v035 补列先例,v043 注同款引用)。
// ALTER 追加列排在表尾;oivm.3 意图里的中位列序不作数——opdb 查询按列
// 名取值,列序无语义。
//
// 为什么不携带列级 CHECK (root_id <> ”):SQLite 对 ALTER ADD COLUMN 的
// 新约束逐存量行按缺省值校验,存量行回填 ” 恰是该 CHECK 拒绝的值——
// 带 CHECK 的迁移在最需要它的存量库上必然失败(且 CHECK 是 oivm.3 修订
// 的一部分,随原地修订一并回退,不属于任何已发布形状)。「root 非空」
// 的强制点在域验收门,与库级回垫不冲突:
//   - 上传 Submit:rootId 缺失 typed SCHEMA_INVALID
//     (upload_service.go "upload: destination root is required");
//   - 批受理 Accept:delete 无 dst、非 delete 源/目标根必备
//     (service.go "files: batch requires a source root" 等);
//   - 回收站 Isolate:"trash: root id is required"(trash.go)。
//
// 库保底 = NOT NULL + 常量缺省:读取端永远扫得到值,不会因 NULL 中毒。
//
// 回填语义:” 是「此行先于根寻址存在」的哨兵。旧行生于 view-root 时代
// (dest_rel 相对旧视图根,staging 以 staging_dev/staging_ino 记锚),旧
// 世界没有 spc-* Storage 空间 UID,也没有可推导的映射(视图根→空间是
// 产品重铸,不是数据事实)——不虚构根,如实在值里留"未知"。查询端对
// ” 的行为(全部先解析根、解析失败 typed 化,绝不 crash):
//   - boot upload reconcile(wiring.go Start):Roots.RootPath(”) 命中
//     端口契约「无绑定行返回 typed NOT_FOUND」→ annotateQuiet 标
//     OPERATION_UNCERTAIN("the destination storage is not addressable;
//     the publish window stays open"),发布窗口保持打开,由人裁决;
//   - RecoverTrash(wiring.go Start):同一先解析形状 → AnnotateTrash
//     COMMIT_UNCERTAIN("the origin storage is not addressable"),intent
//     不结算、不判 DONE、不清理隔离槽;
//   - 恢复/续传/发布:根解析先失败,typed 拒,绝不会向未知根发布;
//   - GC sweep 按更新时间正常列出并过期这些行(sweep 查询只读列,不按
//     root_id 过滤)。
//
// 索引:file_trash_items 的 idx_file_trash_items_path 按 oivm.3 意图重建
// 为 (folder_uid, root_id, original_rel, state)——origin 锚
// (root_id, original_rel) 的寻址查询(ListTrashByPath)走索引。旧索引先
// DROP 再建,同名,全库形状收敛一致。
//
// 三表并入一个版本:缺陷单元是一个提交的三处原地修订,补丁是它的逆;
// 三张表都在启动/恢复路径上被读取(wiring.go Start 的 BootSweep 之外的
// uploads.Reconcile 与 RecoverTrash;批执行的 INSERT/Get/List),漏补任
// 一张,存量库仍然起不来或一执行就炸。
const rootAddressingV53 = `
ALTER TABLE upload_sessions ADD COLUMN root_id TEXT NOT NULL DEFAULT '';
ALTER TABLE file_op_items ADD COLUMN src_root TEXT NOT NULL DEFAULT '';
ALTER TABLE file_op_items ADD COLUMN dst_root TEXT NOT NULL DEFAULT '';
ALTER TABLE file_trash_items ADD COLUMN root_id TEXT NOT NULL DEFAULT '';
DROP INDEX idx_file_trash_items_path;
CREATE INDEX idx_file_trash_items_path ON file_trash_items (folder_uid, root_id, original_rel, state)`

func init() {
	register(Migration{Version: 53, SQL: rootAddressingV53})
}
