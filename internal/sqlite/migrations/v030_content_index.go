package migrations

// v30:内容索引与全文搜索(naslo-d9x.7,architecture.md §6.3)。号段说明:
// v027(maintenance)/v028(provider instances)/v029(quota)已由并行流占用,
// 本表取 v030。
//
// 三张表都是 content 域自管的索引台账。索引是可重建的派生内容(§6.3:
// 保存可重建的派生内容;丢失可重建)——本迁移的全部对象都可以在任意时刻
// 删空后由文件系统重扫重建,不含任何独立事实。
//
// FTS5 裁决(naslo-d9x.7 实测):modernc.org/sqlite v1.60.1 纯 Go 驱动下
// FTS5 可用(go run 探针:CREATE VIRTUAL TABLE … USING fts5 / MATCH /
// snippet / rank / DELETE 全部通过),无需 LIKE+候选词退路。本迁移的
// CREATE VIRTUAL TABLE 语句同时是可用性闸:一个没有 FTS5 的构建会在
// Open 的迁移步 typed 失败(fail-closed,拒开不降级),绝不静默退化成
// 半个搜索引擎(旧仓 NX-0246 教训:空激活门槛;这里 migration 即激活)。
//
// content_index_policies —— 按 SharedFolder 的启用开关(§6.3:索引按目录
// 开启;02-requirements §6:Shared Folder 可独立配置内容索引/全文搜索)。
// 形状沿用 file_trash_policies(v018)先例:落在 content 域自管表而非
// sharing 的 folder 行(folder 是薄模型,f7k.1 spec 不含选项列);
// folder_uid 作不透明引用,不建外键;space_uid/anchor_rel 在启用时记录
// 归属参照(anchor 改变需重新启用)。无策略行或 enabled=0 = 未启用
// (fail-closed)。禁用不保留派生行:索引是可重建派生内容,禁用即删空
// 该 folder 的索引行(查询侧不再有可命中面),文件本体不动——与回收站
// 「停用保留条目」不同:条目是独立事实,索引不是。
//
// content_index_docs —— 已索引文档清单(派生):每条一行的路径 + 内容
// 见证(mtime_ns+size,files 域 FileIdentity 同一见证形状)。
//   - rowid(隐式 INTEGER PRIMARY KEY)是 FTS 行的连接键:
//     content_index_fts.rowid == content_index_docs.rowid,doc 行与 FTS
//     行永远在同一个写事务里成对落/成对删(旧仓 searchindex 蓝本:
//     doc+FTS 同事务,永不出现"FTS 有、清单无"的混合视图);
//   - UNIQUE (folder_uid, rel) 钉死一个 folder 内一路径一行,upsert 的
//     幂等把手;
//   - updated_at:定宽 30 字符 jsonx UTC。
//
// content_index_fts —— FTS5 全文表:仅 body 列入索引,unicode61 分词
// (remove_diacritics 2),路径/主体/权限列一律不进 FTS——查询侧的
// folder 过滤与逐结果授权在 docs 清单上做(NX-0507⑦:过滤先于 LIMIT;
// 授权过滤永不在索引快照上收窄)。
const contentIndexV30 = `
CREATE TABLE content_index_policies (
	folder_uid TEXT PRIMARY KEY,
	space_uid TEXT NOT NULL DEFAULT '',
	anchor_rel TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);

CREATE TABLE content_index_docs (
	rowid_pk INTEGER PRIMARY KEY,
	folder_uid TEXT NOT NULL CHECK (folder_uid <> ''),
	rel TEXT NOT NULL CHECK (rel <> ''),
	mtime_ns INTEGER NOT NULL DEFAULT 0,
	size INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (folder_uid, rel)
);
CREATE INDEX idx_content_index_docs_folder ON content_index_docs (folder_uid, rowid_pk);

CREATE VIRTUAL TABLE content_index_fts USING fts5(body, tokenize = 'unicode61 remove_diacritics 2')`

func init() {
	register(Migration{Version: 30, SQL: contentIndexV30})
}
