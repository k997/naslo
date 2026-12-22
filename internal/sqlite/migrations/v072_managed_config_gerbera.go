package migrations

// v72:managed_config_baselines.provider 词汇扩展 'gerbera'(naslo-csu9)。
// Gerbera 的管理对象是受控状态目录下的 plan.json + config.xml 双文件,
// managed_path 携带 plan.json 绝对路径(实例身份锚),指纹 = 读回核验后
// 的双 digest 拼接("plan=<digest>;config=<digest>",与共同配置版本指纹
// 同一事实)。基线的角色与 smb/sftpgo/nfs/webdav 相同——把 Naslo 确认过
// 的字节身份持久化,重启后可对照(§3.2 确认基线锚;出处:bd naslo-mwtp
// 用户裁决的通则 + naslo-bv87 的词表扩展先例)。
//
// 为什么重建表:SQLite 不能原位改 CHECK 约束,唯一途径是建新表→拷数据
// →删旧表→改名(v042/v069 同款;本表无外键引用,不需要 RequiresFKOff)。
//
// 数据映射:逐列原样拷贝——存量行只有 smb/sftpgo/nfs/webdav 四词,不产生
// 任何 gerbera 行(首条 gerbera 基线由装配在读回核验后写入,迁移从不发明
// 指纹)。

const managedConfigGerberaV72 = `
CREATE TABLE managed_config_baselines_v72 (
    provider TEXT NOT NULL CHECK (provider IN ('smb','sftpgo','nfs','webdav','gerbera')),
    managed_path TEXT NOT NULL CHECK (length(managed_path) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (provider, managed_path)
) WITHOUT ROWID;
INSERT INTO managed_config_baselines_v72 (provider, managed_path, fingerprint, updated_at)
    SELECT provider, managed_path, fingerprint, updated_at FROM managed_config_baselines;
DROP TABLE managed_config_baselines;
ALTER TABLE managed_config_baselines_v72 RENAME TO managed_config_baselines`

func init() {
	register(Migration{Version: 72, SQL: managedConfigGerberaV72,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name = 'managed_config_baselines' AND sql LIKE '%gerbera%')`})
}
