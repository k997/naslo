package migrations

// v38:sync 端点注册表(naslo-v6y;naslo-dpt.7 的装配面收口)。一行 = 一台
// 远端 NAS 的 SFTP 连接事实(uid → host/port/user/凭据密封引用/钉扎指纹/
// 根路径),是 syncsftp.Registry 的持久化权威:
//
//   - 凭据只有密封引用(credential_ref → secret_blobs,purpose
//     "sync/sftp/credential" 绑进信封 AD);明文经 identity 密封设施进
//     内存即开封,永不落本表、永不进日志/argv(凭据卫生与 jfSealer/
//     externalSealer 同裁决)。行删除不回删密封 blob:孤儿信封没有行内
//     ref 即不可寻址,v1 不加第二套垃圾账本(登记待办)。
//   - host_key_fingerprint 是 TOFU 的落库事实:登记即操作员首连观察的
//     钉扎(SHA256: 形态,CHECK 钉词形);此后任何连接的宿主钥不匹配都是
//     transport 侧确定性 SFTP_HOST_KEY_MISMATCH 拒绝,行内指纹绝不因
//     连接改写。换宿主 = 删除 + 重登记(引擎按身份摘要判基线漂移)。
//   - 无 name 唯一约束:任务经 uid 引用端点,重名是产品呈现问题,不是
//     引用完整性问题(不过度约束,工程纪律 10)。
//   - 无跨表外键(骨架纪律,v016 同款);删除被任务引用的端点不 cascde
//     ——引擎在端点解析处 typed SCHEMA_INVALID fail-closed,绝不空树。
//
// 号段:本步开工前重查链尾为 v037(share_folder_grants),取 v038。
const syncEndpointsV38 = `
CREATE TABLE sync_endpoints (
	uid                  TEXT NOT NULL PRIMARY KEY,
	name                 TEXT NOT NULL CHECK (name <> ''),
	host                 TEXT NOT NULL CHECK (host <> ''),
	port                 INTEGER NOT NULL CHECK (port >= 1 AND port <= 65535),
	username             TEXT NOT NULL CHECK (username <> ''),
	auth_method          TEXT NOT NULL CHECK (auth_method IN ('PASSWORD','PRIVATE_KEY')),
	credential_ref       TEXT NOT NULL CHECK (credential_ref <> ''),
	host_key_fingerprint TEXT NOT NULL CHECK (host_key_fingerprint LIKE 'SHA256:%'),
	root                 TEXT NOT NULL DEFAULT '',
	created_at           TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at           TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 38, SQL: syncEndpointsV38})
}
