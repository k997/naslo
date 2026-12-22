package migrations

// v34:身份凭据与会话迁入 SQLite(naslo-avp;architecture.md §9 裁决控制
// 库保存会话与密封凭据;事故类别 docs/audit/nexora/reports/identity-2.md
// D-20 幽灵登录 / D-21 数字身份重发——双事实源漂移,lessons/failures.md
// 同族)。
//
// 为什么从 JSON 文件迁进控制库:迁移前凭据/会话的事实权威是 auth 域的
// principals.json/sessions.json 文件 store,v003 principals 表是生命周期
// 权威——两个持久面各持一份身份事实,漂移窗口正是 D-20(文件店仍认已删
// 主体 → 幽灵登录)/D-21(numericId 各自发号 → 身份重发)的事故形态。
// 迁入后控制库=唯一权威:凭据材料(密码 PHC、TOTP 双槽整记录)与会话行
// 落本库(材料经已接线的 MasterKey/SealSecret 密封,逐条落 v004
// secret_blobs,确定性 ref:auth/password/<uid>、auth/totp/<uid>、
// auth/totpPending/<uid>;purpose auth.password/auth.totp/auth.totpPending
// ——密封先于行写,本两表只持引用,永不持材料);principals.json 收缩为
// 纯 bootstrap 窗口文件(uid/name/loginName/token/numericId/tokenIssuedAt/
// bootstrapClaimed),state/rights/credential/totp 字段从文件记录死亡。
//
// 存量不导入(v024 先例,工程纪律 10):产品未发布,无生产实例;存量 dev
// 装置删 principals.json/sessions.json 重新首装。导入代码是没有需求的
// 抽象,裁决记录在本票(naslo-avp)。
//
// 为什么 DROP TABLE sessions 而不是改列:v2 骨架 sessions(id/principal/
// created_at)自 v2 起无生产写入方——会话一直住 auth 的 sessions.json,
// 骨架行只有测试 fixture,无行可保,直接删表重建,不做 v003 式数据带拷
// (v003 principals / v012 audit_events 重建先例)。无表以外键引用
// sessions(v2 骨架零跨表外键,后续迁移也未补引),无 RequiresFKOff。
//
// 表契约(auth 包是唯一消费方,语义对齐其文件店):
//   - identity_credentials:每主体一行凭据句柄。
//     principal_uid 主体稳定 uid,主键;逻辑引用 principals.id——骨架
//     纪律不建跨表外键(引用与删除阻塞的裁决归 identity 域删除守卫,
//     见 sessions 段);
//     credential_epoch 凭据代次,>=1(首次写入凭据即 1),改密/改 TOTP
//     单调 +1,在途会话按 epoch 门失效(D-20 缝:旧代次会话不再可用);
//     password_ref 密码材料的密封引用,NOT NULL——无本地密码的主体没有
//     本表行(行存在即有可认证材料);totp_ref/totp_pending_ref 可空:
//     TOTP 是可选第二因子,pending 槽只在 enroll 窗口存在;
//     updated_at 定宽 30 字符 jsonx UTC(persistence.md §4)。
//   - sessions:token 会话表。
//     token_hash 会话令牌的 SHA-256 哈希,主键——token 明文永不落库,
//     只存哈希(文件店纪律逐字继承);
//     principal_uid 逻辑引用 principals.id,不建外键;删除守卫收窄:
//     只有 state='ACTIVE' 的行算引用,REVOKED/EXPIRED 死行不是引用,
//     由 SessionStore 在终态标记的同一写事务内按全局保留上限修剪;
//     credential_epoch 签发时的凭据代次,>=0;会话解析按权威 epoch 门
//     拒旧代次行(改密吊销的懒自愈半边);
//     issued_at/idle_expires_at/absolute_expires_at 定宽 30 字符
//     jsonx UTC,TEXT 字典序即时间序(v2 纪律);滑动过期=改写
//     idle_expires_at,不触 issued_at;
//     state 封闭三值 ACTIVE/REVOKED/EXPIRED,CHECK 钉死词表;终态懒标
//     (发现过期顺手落 EXPIRED,尽力语义,失败下次重试)。
//
// sessions_principal_state 撑起删除守卫与按主体列会话的两个读面
// (principal_uid, state) 等值查询。
//
// 号段:v033 已被 naslo-dpt.4(external_backup_repos)占用,本票核实
// 链尾后取 v034。
const identityAuthSQLiteV34 = `CREATE TABLE identity_credentials (
	principal_uid TEXT PRIMARY KEY,
	credential_epoch INTEGER NOT NULL CHECK (credential_epoch >= 1),
	password_ref TEXT NOT NULL,
	totp_ref TEXT,
	totp_pending_ref TEXT,
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
DROP TABLE sessions;
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	principal_uid TEXT NOT NULL,
	credential_epoch INTEGER NOT NULL CHECK (credential_epoch >= 0),
	issued_at TEXT NOT NULL CHECK (length(issued_at) = 30),
	idle_expires_at TEXT NOT NULL CHECK (length(idle_expires_at) = 30),
	absolute_expires_at TEXT NOT NULL CHECK (length(absolute_expires_at) = 30),
	state TEXT NOT NULL CHECK (state IN ('ACTIVE','REVOKED','EXPIRED'))
);
CREATE INDEX sessions_principal_state ON sessions(principal_uid, state)`

func init() {
	register(Migration{Version: 34, SQL: identityAuthSQLiteV34})
}
