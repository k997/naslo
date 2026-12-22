// Package content — 内容派生：索引、全文检索、缩略图与预览等可重建内容；索引记录不授予文件访问权。
//
// 参见 docs/architecture.md。
//
// # 内容索引与全文搜索(naslo-d9x.7)
//
// 契约:architecture.md §6.3「索引按目录开启,保存可重建的派生内容。
// 事件提示加周期扫描修复漏项,全文检索与预览有资源上限。查询、摘要、
// 缩略图和下载均按当前权限检查;索引记录不授予文件访问权」;
// 02-requirements-summary.md §6(Shared Folder 可独立配置内容索引/全文
// 搜索)与 §17(全局搜索的「已索引文件」入口)。53j.2 的全局搜索只做
// App/设置发现,本域不与其重叠(它不查文件内容)。
//
// 五条域裁决:
//
//  1. 按 SharedFolder 独立开启(content_index_policies,v030;无策略行或
//     enabled=0 = fail-closed)。禁用删空该 folder 的派生行——索引是可
//     重建派生内容,不是独立事实(与回收站「停用保留条目」相反:条目是
//     事实,索引不是;原则 8 的边界在「删除资源 ≠ 删除数据」,而索引
//     从来不是数据本体)。
//  2. 可重建:content_index_docs + content_index_fts 的每一行都能从
//     文件系统重扫复原(Reindex 清空后单 folder 全量重扫);没有任何
//     只存在于索引里的事实。
//  3. 漏项修复:files 域没有事件发布面(域内零 events 引用;发布缝在
//     api 层,自 naslo-nro6f 起覆盖全部写动词——同步动词、回收站入站/
//     恢复、批 Operation 终态,upload 与解压/归档输出早已发布)→ 形态
//     是周期扫描(RunPass,增量 upsert + 名序断点
//     续走游标下的范围界定删除清腿:naslo-shoo0——每拍只处理游标标记
//     之后的走查段,清腿只判该段内已证明的缺席,整拍走完则游标回绕,
//     轮转覆盖全树;任何规模的 folder 每 pass 必有进度),由 cmd 装配
//     的有界轮询循环驱动(notifyWorkerLoop 同款纪律:有界间隔、typed
//     失败记日志不停摆)。事件只做「提前醒来的提示」,
//     周期扫描仍是漏项的权威修复腿。
//  4. 资源上限(Config 钉死、构造期归一、测试钉死):单文件正文上限
//     (超限跳过,绝不整读)、每次 pass 每 folder 扫描窗口、ingest 批
//     大小、查询词数/词长/结果数/候选预算、删除清腿清单预算。
//  5. 查询按当前权限过滤:FTS 只做词匹配,每条候选在查询侧逐条过注入
//     的 Authorizer(OP-015 形状,授权判定在域、装配在 cmd),被拒候选
//     丢弃并计数;snippet 在授权过滤之后才生成(旧仓 searchindex 蓝本
//     纪律:「授权过滤先于 snippet 生成」,docs/audit/nexora/reports/
//     adapters-b.md)。索引快照永远不替代当前授权,索引记录不授予
//     文件访问权。
//
// 诚实边界:索引是异步派生面,结果可能过时(滞后窗口 = 扫描间隔 +
// 扫描时长)。查询应答不声称新鲜,只如实返回索引现状;文件的当前
// 可读性由逐条授权与后续下载路径负责,不经由本域背书。
//
// FTS5 裁决(2026-10-05 实测):modernc.org/sqlite v1.60.1 纯 Go 驱动下
// FTS5 可用(go run 探针:CREATE VIRTUAL TABLE/MATCH/snippet/bm25/
// DELETE 全部通过),不需要 LIKE+候选词退路。迁移 v030 的
// CREATE VIRTUAL TABLE 同时是可用性闸:无 FTS5 的构建在 Open 时 typed
// 失败,拒开不降级(旧仓 NX-0246 教训:FTS5 缺失=拒开不降级)。
//
// 单库裁决(docs/audit/nexora/reports/apps.md #10):索引住在控制库
// (v030 三表),不做独立 search SQLite;generation 双代切换对 naslo
// 过度,简化为「清空 + 重扫」(reusable-code.md §2)。查询字符串永不
// 进 SQL:query.go 把原始查询解析成字面词、引号转义进 MATCH(NX-0507
// 纪律),folder 过滤在 SQL WHERE 里先于 LIMIT(adapters-b NX-0507⑦)。
//
// 依赖方向(archtest 规则 (a)):本域不 import files/sharing/storage。
// 授权经 Authorizer port;folder → 真实目录的解析经 FolderRoots port
// (cmd 装配用 sharing/storage 事实实现);持久化经 ControlDB 小接口
// (naslo/internal/sqlite.DB 满足)。
package content
