package migrations

// v82:identity_protocol_credentials.protocol 词汇扩展 SFTP(naslo-rfi4y;
// architecture.md §6.1 协议专用账户列、ipkw7.2 起的 SFTPGo 协议面)。
//
// 缺口:SFTP 协议面的派生读面(contentcore/servicecredentials.go 的
// protocolAccessRows PROTOCOL 臂)查 identity.ListProtocolAccounts(ctx,
// db, protocol)——但 v051 的 CHECK 与记录词汇(recordableProtocolVocabulary)
// 只有 SMB,PROTOCOL 主体无法持有 SFTP 供给事实,SFTP 的 PROTOCOL 臂结构性
// 空集:创建了协议专用账户也无法在 SFTP 面供给记账、不发射。
//
// 本步照 v051 手法重建该表扩 CHECK:SQLite 不能原位改 CHECK 约束,唯一途
// 径是建新表→拷数据→删旧表→改名(v051 同款)。表未被任何外键引用(骨架
// 纪律不建跨表外键,v051 列形状注释同证),无需 RequiresFKOff。
//
// 数据映射:逐列原样拷贝——只扩词形,不改既有行(既有 SMB 供给事实的字节
// 零变化,升级钉测 migrate_v082_test.go 直刺)。
//
// 供给语义不变:行存在 = 该主体在该协议上已有供给事件;SFTP 行由 Manager
// 的 SFTPGo 账号供给面(sftpFace.SetUser 落 sftpgo_accounts 后)经 Core
// 服务通道记账,两条腿的分工与 SMB 链同构(宿主效应先落,记账随后)。
//
// 无 down:迁移链是 append-only 的(v001 起),回退 = 整库恢复。
//
// 号段:本步开工前重查链尾为 v081(onlyoffice_instances),取 v082。
const identityProtocolCredentialsSFTPV82 = `
CREATE TABLE identity_protocol_credentials_v82 (
	principal_uid TEXT NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('SMB','SFTP')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (principal_uid, protocol)
);
INSERT INTO identity_protocol_credentials_v82 (principal_uid, protocol, created_at, updated_at)
	SELECT principal_uid, protocol, created_at, updated_at FROM identity_protocol_credentials;
DROP TABLE identity_protocol_credentials;
ALTER TABLE identity_protocol_credentials_v82 RENAME TO identity_protocol_credentials
`

func init() {
	register(Migration{Version: 82, SQL: identityProtocolCredentialsSFTPV82})
}
