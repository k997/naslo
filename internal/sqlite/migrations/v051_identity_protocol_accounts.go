package migrations

// v51:协议专用账户主体类型与协议凭据供给(naslo-8pdi;architecture.md
// §6.1 身份权限矩阵「协议专用账户」列、§5.1 L180「普通用户/协议专用账户
// 的逐 Storage 授权」)。
//
// 两件事,一个迁移(同一票的原子单元):
//
//  1. principals.type 词汇扩展 PROTOCOL:协议专用账户=无 NASlo Web/Shell
//     登录能力、仅用于受支持文件协议(§6.1:默认 SMB)认证的主体类型。
//     §5.1/§6.1 的能力矩阵早已为该列预留语义(「SMB 文件访问:协议专用
//     账户=已授权 Storage」),storage_grants 的主体校验(v049)按「裸
//     UID 非 GROUP 即可」放行,本扩展打开的是 vocabulary 的最后一道门。
//     登录语义不受影响:密码登录解析只查 source=LOCAL AND type=USER
//     (identity.LookupLoginPrincipal/GetLocalUserByLogin),PROTOCOL 主
//     体结构上就不在登录解析面——「协议账户不能登录 Web」由既有结构
//     表达,本迁移不携带行为。
//
//  2. identity_protocol_credentials 表:协议凭据供给事实,每 (主体,协议)
//     一行。语义与 identity_credentials(登录凭据句柄)分开——登录凭据
//     是 Web 会话面的 epoch 门,协议凭据是文件协议认证的供给前提:
//     行存在 = 该主体在该协议上已有供给事件(宿主供给腿 useradd/
//     smbpasswd 的产品路径负责在供给 ACK 后记账;本表持供给事实,不持
//     凭据材料——材料经宿主供给腿落地,密封存储的裁决归供给产品票)。
//     消费方是协议面授权行派生(naslo-oivm.4 派生单点):「有协议凭据
//     供给的 ACTIVE PROTOCOL 主体」才进入其被授权空间的发射集——无供给
//     不发射(发射集里的账号必须是有望可认证的;供给与授权两条腿)。
//
// 列形状:
//   - principal_uid:主体稳定 uid,逻辑引用 principals.id——骨架纪律不建
//     跨表外键;协议凭据是主体自身属性(与 identity_credentials 同判据,
//     delete_guard.go 文件头),销毁主体即销毁其协议凭据行
//     (deletePrincipalTx 兑现),删除守卫不为它阻塞;
//   - protocol:受支持文件协议词,v003 冻结 CHECK 纪律同款——当前只有
//     SMB(§6.1「默认支持 SMB」),扩展词形走未来迁移;
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4);
//   - 主键 (principal_uid, protocol):一个主体一个协议至多一行——重复
//     供给是覆盖(upsert,updated_at 前进)。
//
// 为什么重建 principals:SQLite 不能原位改 CHECK 约束,唯一途径是建新表
// →拷数据→删旧表→改名(v42 同款)。principals 被 principal_roles
// (CASCADE)与 group_members(RESTRICT)以外键引用,RequiresFKOff 与
// v42 同程序(runner 五步,foreign_key_check 校验为空再恢复)。
//
// 数据映射:逐列原样拷贝(现有行只会是 USER/GROUP/APP;不产生任何
// PROTOCOL 行——协议账户是显式管理动词的产物,迁移从不发明身份)。
//
// 无 down:迁移链是 append-only 的(v001 起),回退 = 整库恢复。
//
// 号段:本步开工前重查链尾为 v050(audit 词汇扩展),取 v051。
const identityProtocolAccountsV51 = `
CREATE TABLE principals_v51 (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL CHECK (source IN ('LOCAL','LINUX_LOCAL','LDAP','AD')),
	type TEXT NOT NULL CHECK (type IN ('USER','GROUP','APP','PROTOCOL')),
	name TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('PROVISIONING','ACTIVE','DISABLED','DELETING','TOMBSTONED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (source, name)
);
INSERT INTO principals_v51 (id, source, type, name, state, created_at, updated_at)
	SELECT id, source, type, name, state, created_at, updated_at FROM principals;
DROP TABLE principals;
ALTER TABLE principals_v51 RENAME TO principals;
CREATE TABLE identity_protocol_credentials (
	principal_uid TEXT NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('SMB')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (principal_uid, protocol)
)`

func init() {
	register(Migration{Version: 51, SQL: identityProtocolAccountsV51, RequiresFKOff: true})
}
