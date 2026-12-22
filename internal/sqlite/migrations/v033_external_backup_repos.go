package migrations

// v33:external_backup_repos——外部备份仓库登记簿(naslo-dpt.4 持久化补齐;
// architecture.md §8.1「复用已有仓库和可识别配置」,域裁决见
// internal/domain/protection/external.go 文件头)。
//
// 登记 ≠ 接管:本表是登记簿,不是所有权台账。一行 = 一台 NAS 承认
// 「可理解并可用」的用户外部仓库(登记必须先通过真实引擎验证,
// probe-then-register);保留策略、维护(prune/check)与其余快照的
// 生命周期全部归用户,NAS 永不动——本表没有 retention/schedule/
// enabled 词,停止管理(DeleteExternalRepo)只摘本表一行,用户仓库
// 本体与密封 blob 都不在本表的授权内。列形状逐字镜像域
// ExternalRepoEntry(external.go,读形以域类型为准):
//
//   - uid:ids.NewUID("xrp-") 铸的登记 ID(4 字符前缀 + 22 base64 =
//     26);对外寻址只用它;PRIMARY KEY 即「按 UID 替换」(验证刷新)
//     的机制点;
//   - engine:引擎词(restic/borg,…)。词汇归域服务面的引擎词表自持
//     (今天只有 "restic",borg typed 拒绝),存储面不 CHECK IN(…)——
//     词汇演进不迁表;去重键的组成部分,原样保存;
//   - location:仓库位置(绝对本地路径或 sftp: URI,域形状门
//     validateExternalLocation 钉 4096 字节预算);CHECK 只钉存储预算,
//     词形归域;
//   - secret_ref:仓库密码的密封引用(身份域 secret_blobs 的
//     caller-minted ref,装配以 ids.NewUID("sec-") 铸)。密封引用 ≠
//     材料:材料只活在 secret_blobs 的信封里,永不进本表(凭据卫生
//     canary 钉测在域面);
//   - repo_id/format_version/engine_series/engine_version/
//     snapshot_count:observed 快照的平铺列。ExternalRepoIdentity 是
//     五个标量字段的定形结构(无文档语义),平铺列优于 JSON 列——每
//     个事实各自 typed、可查询、CHECK 可钉;域已钉 repo_id 非空
//     (无身份的验证读回不登记),存储面 CHECK 同步钉死;
//   - registered_at/last_verified_at:定宽 30 字符 jsonx UTC
//     (persistence.md §4);登记本身就是第一次验证,两值同写非零。
//
// 去重语义:UNIQUE(engine, location) 全量唯一索引——「同一真实仓库
// 只登记一份」,对齐域面 RegisterExternalRepo 的 ALREADY_EXISTS 判定
// (List 扫描 Engine+Location 精确相等)与登记簿端口的 (Engine,
// Location) 唯一契约;同一 UID 携同键重放 = 验证刷新(Put 替换),不触
// 索引。并发竞争由索引兜底 typed ALREADY_EXISTS(MapUnique)。
//
// 不建跨表外键(骨架 v2 纪律);secret_ref 与 secret_blobs 的关联是
// 引用不是外键——身份域没有密封删除面,停止管理后密封 blob 成为孤儿
// 是已报告的诚实边界(naslo-dpt.4),不是本表的缺陷。

const externalBackupReposV33 = `CREATE TABLE external_backup_repos (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'xrp-*' AND length(uid) = 26),
	engine TEXT NOT NULL CHECK (length(engine) BETWEEN 1 AND 64),
	location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 4096),
	secret_ref TEXT NOT NULL CHECK (length(secret_ref) BETWEEN 1 AND 256),
	repo_id TEXT NOT NULL CHECK (length(repo_id) BETWEEN 1 AND 256),
	format_version INTEGER NOT NULL CHECK (format_version >= 0),
	engine_series TEXT NOT NULL DEFAULT '',
	engine_version TEXT NOT NULL DEFAULT '',
	snapshot_count INTEGER NOT NULL CHECK (snapshot_count >= 0),
	registered_at TEXT NOT NULL CHECK (length(registered_at) = 30),
	last_verified_at TEXT NOT NULL CHECK (length(last_verified_at) = 30)
);
CREATE UNIQUE INDEX idx_external_backup_repos_engine_location
	ON external_backup_repos (engine, location)`

func init() {
	register(Migration{Version: 33, SQL: externalBackupReposV33})
}
