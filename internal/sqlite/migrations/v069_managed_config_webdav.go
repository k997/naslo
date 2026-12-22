package migrations

// v69:managed_config_baselines.provider 词汇扩展 'webdav'(naslo-bv87
// 装配)。webdav Provider 的管理对象不是宿主文件而是进程内一代 serving
// plan:managed_path 携带监听面的端点标签,指纹是读回核验(L1 代际自证
// + L3 重发射全等)后的 plan digest。基线的角色与 smb/sftpgo/nfs 相同
// ——把 Naslo 确认过的字节身份持久化,重启后可对照(§3.2 确认基线锚)。
//
// 为什么重建表:SQLite 不能原位改 CHECK 约束,唯一途径是建新表→拷数据
// →删旧表→改名(v042 同款;本表无外键引用,不需要 RequiresFKOff)。
//
// 数据映射:逐列原样拷贝——存量行只有 smb/sftpgo/nfs 三词,不产生任何
// webdav 行(首条 webdav 基线由装配在读回核验后写入,迁移从不发明指纹)。

const managedConfigWebDAVV69 = `
CREATE TABLE managed_config_baselines_v69 (
    provider TEXT NOT NULL CHECK (provider IN ('smb','sftpgo','nfs','webdav')),
    managed_path TEXT NOT NULL CHECK (length(managed_path) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (provider, managed_path)
) WITHOUT ROWID;
INSERT INTO managed_config_baselines_v69 (provider, managed_path, fingerprint, updated_at)
    SELECT provider, managed_path, fingerprint, updated_at FROM managed_config_baselines;
DROP TABLE managed_config_baselines;
ALTER TABLE managed_config_baselines_v69 RENAME TO managed_config_baselines`

func init() {
	// VerifySQL 精确判形(naslo-semx1 腿④,同批迁移 v064/v065/v070/v075/
	// v078 的 pragma/sqlite_master 断言同款):provider 列在
	// pragma_table_info 有名,且 sqlite_master 的建表 DDL 里 'webdav'
	// 只认 provider CHECK 的 IN 词表内部——锚定到约束表达式本身,不是
	// 旧形 LIKE '%webdav%' 那种 DDL 任意位置的裸子串(列名/别的词撞上
	// 'webdav' 也算过)。词表不做逐字全钉:v072 会合法地继续扩词表
	// ('gerbera'),Open 以最终 schema 验证全部已提交迁移的后置条件,
	// 全文本钉会被后续扩词击穿。
	register(Migration{Version: 69, SQL: managedConfigWebDAVV69,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('managed_config_baselines') WHERE name = 'provider')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'managed_config_baselines'
AND sql LIKE '%CHECK (provider IN (%webdav%)%')`})
}
