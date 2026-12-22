package migrations

// v40:sftpgo_accounts 表——SFTPGo 实例账号供给的持久化(naslo-gdd;
// architecture.md §4.1「共享用户/目录映射」+ §5.2)。
//
// 裁决(用户供给语义,qna 无显式回答,按 operator 显式最小诚实形态落地,
// 报告带裁决请求):SFTPGo 的账号面是 NAS 渲染的确定性 dump(memory
// driver,每次 Apply/重启从 NAS 文件收敛),宿主没有独立账号供给腿——
// 与 smb 的「宿主 useradd/smbpasswd 供给」不同,sftpgo 侧的供给 =
// 凭据材料(口令哈希/SSH 公钥)经运行时账号供给端点显式落库,下一次
// Apply 把它渲染进 dump。没有这张表,凭据材料就无处持久(每次 Apply 都
// 从控制库事实重渲染,dump-only 状态必然丢失)。
//
// 列形状:
//   - instance_uid:provider_instances.id 同形的稳定实例 ID(CHECK 钉
//     pin-* + 26 字符;账号面绑定实例身份,与授权行同判据);
//   - username:渲染入口保守字母表的账号名(≤64 字节;词表单点在
//     providers/ftpsftp validateUsername,DDL 只钉长度上界);
//   - secret_hash:SFTPGo 接受的口令哈希形态($ 前缀家族;明文永不落库,
//     渲染入口 typed 拒绝明文)。空串 = 无口令凭据;
//   - public_keys:SSH 公钥行的 canonical JSON 数组文本(空数组 = 无公钥
//     凭据);两样都空记录不可达(供给端点拒绝,渲染端也拒绝);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 主键 (instance_uid, username):一个实例一个账号至多一行——供给是
// upsert(换密码/换钥匙 = 覆盖),撤供给 = 行删除(记录随之退出下一次
// 渲染的 dump,门关闭)。
//
// 无跨表外键(骨架纪律,v016 同款):实例退场(Retire)不靠 DB 级
// cascade 清账号——账号面是 NAS 管理事实,退场清理归卸载流程(与
// smb.conf/用户 dump 同一形状);孤儿账号行不可被任何动作到达——供给面
// 前置登记存在性(Resolve NOT_FOUND),fail-closed。
//
// 无 down:迁移链是 append-only 的(v001 起),回退 = 整库恢复,不是
// 反向 DDL。
//
// 号段:本步开工前重查链尾为 v039(instance_scope_grants),取 v040。
const sftpgoAccountsV40 = `
CREATE TABLE sftpgo_accounts (
	instance_uid TEXT NOT NULL CHECK (instance_uid GLOB 'pin-*' AND length(instance_uid) = 26),
	username     TEXT NOT NULL CHECK (length(username) BETWEEN 1 AND 64),
	secret_hash  TEXT NOT NULL DEFAULT '' CHECK (length(secret_hash) <= 256),
	public_keys  TEXT NOT NULL DEFAULT '[]',
	created_at   TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at   TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (instance_uid, username)
)`

func init() {
	register(Migration{Version: 40, SQL: sftpgoAccountsV40})
}
