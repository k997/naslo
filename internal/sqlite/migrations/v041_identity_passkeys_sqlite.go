package migrations

// v41:Passkey(WebAuthn)凭据行与仪式挑战行(naslo-bnw;architecture.md §12
// 「认证包括口令、TOTP、满足可信 secure origin 时的 Passkey…」;用户
// 2026-10-07 裁决:WebAuthn 协议用现成库 github.com/go-webauthn/webauthn,
// 协议实现禁止自研)。
//
// 形状对齐既有凭据面(v034 identity_credentials / TOTP 双槽,auth 包是
// 唯一消费方):
//
//   - identity_passkeys:每枚 passkey 一行(一对多:主体可绑多台设备的
//     凭据,与 TOTP 的单槽位不同——passkey 的产品语义就是多设备)。行是
//     主体自身的属性(与 identity_credentials 同判据,delete_guard.go:
//     「凭据是主体自身的属性,销毁主体即销毁其凭据」),不在删除阻塞清单,
//     无跨表外键(骨架纪律,v016 同款);主体删除后残留死行不可认证——
//     断言解析走 principals 行的每请求权威查证(D-20 缝),不可用主体
//     的凭据 fail-closed。
//     credential_id:WebAuthn credential id 的 base64url(无填充)文本,
//     主键——凭据的全局唯一标识,浏览器 wire 形状原样落库;
//     public_key:COSE 公钥字节(WEB 安全事实:公钥不是秘密,不入
//     secret_blobs——密封纪律针对的是需要保密的材料,密码 PHC/TOTP 种子;
//     把公钥密封只会制造「开封失败拒绝认证」的假故障面,无安全增益);
//     label:用户命名的设备标签;attestation_format/aaguid:展示与审计
//     事实;sign_count:签名计数(克隆检测水位);transports:JSON 字符串
//     数组;backup_eligible/backup_state:BE/BS 旗标(多设备/同步凭据的
//     展示事实);created_at/last_used_at:定宽 30 字符 jsonx UTC。
//
//   - identity_webauthn_ceremonies:WebAuthn 仪式的挑战/会话状态
//     (go-webauthn SessionData 的 JSON)。裁决:挑战状态落服务端控制库
//     (防重放:同一响应只能消费一次;内存 map 在重启后丢失会让进行中的
//     仪式挂死,库行使重启语义干净——重启后仪式行仍在,TTL 到期作废)。
//     challenge 主键:服务端铸的 CSPRNG 挑战,客户端响应原样携带——
//     begin/finish 的关联键就是挑战本身,finish 以一次原子 DELETE 认领
//     (0 行 = 已消费/未知,typed 拒绝);kind 钉 REGISTRATION/ASSERTION
//     两词汇;principal_uid 仅 REGISTRATION 携带(断言是 discoverable
//     登录,主体在 finish 时才由 userHandle 解析);TTL 过期行在插入时
//     顺手修剪(与 sessions 死行修剪同姿态),表体积有界。
//
// 号段:v040 已被 naslo-gdd(sftpgo_accounts)占用,本票核实链尾后取
// v041。
const identityPasskeysSQLiteV41 = `CREATE TABLE identity_passkeys (
	credential_id TEXT PRIMARY KEY,
	principal_uid TEXT NOT NULL,
	label TEXT NOT NULL,
	public_key BLOB NOT NULL,
	attestation_format TEXT NOT NULL,
	aaguid TEXT NOT NULL,
	sign_count INTEGER NOT NULL CHECK (sign_count >= 0),
	transports TEXT NOT NULL,
	backup_eligible INTEGER NOT NULL CHECK (backup_eligible IN (0,1)),
	backup_state INTEGER NOT NULL CHECK (backup_state IN (0,1)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	last_used_at TEXT CHECK (last_used_at IS NULL OR length(last_used_at) = 30)
);
CREATE INDEX identity_passkeys_principal ON identity_passkeys(principal_uid);
CREATE TABLE identity_webauthn_ceremonies (
	challenge TEXT PRIMARY KEY,
	kind TEXT NOT NULL CHECK (kind IN ('REGISTRATION','ASSERTION')),
	principal_uid TEXT,
	session_data TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	expires_at TEXT NOT NULL CHECK (length(expires_at) = 30)
)`

func init() {
	register(Migration{Version: 41, SQL: identityPasskeysSQLiteV41})
}
