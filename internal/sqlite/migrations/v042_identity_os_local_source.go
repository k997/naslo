package migrations

// v42:principals.source 词汇扩展 LINUX_LOCAL(naslo-hm4.4;architecture.md
// §6.1「外部账号只发现,由用户导入」、02-requirements §7 身份来源词汇
// 「NAS-managed;Linux local」两个并列来源族)。
//
// 为什么扩展 source:CLI 创建的 OS 用户被发现后由用户显式导入为外部身份,
// 它与 NAS-managed(LOCAL)是两个来源——(source,name) 是唯一键,同名
// 不合并(requirements §7「同名不同来源身份使用独立稳定 ID,不按名称自动
// 合并」):NAS-managed 的 alice 与 OS 的 alice 必须是两行。复用 LOCAL 会
// 把两个来源压成一个键位,直接违反模型;LDAP/AD 是外部目录保留词汇
// (principal.go),Linux 本机账户也不是目录账户。
//
// 登录语义不受影响:登录链身份解析只查 source=LOCAL(identity.LookupLogin
// Principal),LINUX_LOCAL 主体从一开始就不在密码登录的解析面上;且导入
// 永不写凭据行(identity_credentials 缺席 = AuthenticatePassword 的
// loginFailNoCredential)。「导入的外部身份不能密码登录」由这两条既有
// 结构表达,本迁移不携带行为。
//
// 为什么重建表:SQLite 不能原位改 CHECK 约束,唯一途径是建新表→拷数据→
// 删旧表→改名(v3 同款)。principals 现在被 principal_roles(CASCADE)与
// group_members(RESTRICT)以外键引用,故本迁移是全链第一个 RequiresFKOff
// 步骤:runner 按 SQLite 文档五步程序(先关 foreign_keys 再 BEGIN,提交
// 后 PRAGMA foreign_key_check 校验为空再恢复)执行,引用名在 rename 后
// 重新解析到新表,校验失败进恢复、绝不半启用。
//
// 数据映射:逐列原样拷贝(source 原值保留——现有行只会是 LOCAL;不产生
// 任何 LINUX_LOCAL 行,导入是显式用户动词,迁移从不发明身份)。

const principalsSourceLinuxLocalV42 = `
CREATE TABLE principals_v42 (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL CHECK (source IN ('LOCAL','LINUX_LOCAL','LDAP','AD')),
	type TEXT NOT NULL CHECK (type IN ('USER','GROUP','APP')),
	name TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('PROVISIONING','ACTIVE','DISABLED','DELETING','TOMBSTONED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (source, name)
);
INSERT INTO principals_v42 (id, source, type, name, state, created_at, updated_at)
	SELECT id, source, type, name, state, created_at, updated_at FROM principals;
DROP TABLE principals;
ALTER TABLE principals_v42 RENAME TO principals`

func init() {
	register(Migration{Version: 42, SQL: principalsSourceLinuxLocalV42, RequiresFKOff: true})
}
