package migrations

// v25:Jellyfin 官方集成深度集成的协调状态(naslo-6xx.6;README §3
// 固定状态模型的集成子集;internal/integrations/jellyfin/store.go 是
// 唯一消费方)。
//
// 为什么是四张独立表、不进既有表(与 v009/v020/v023/v024 同一论证形
// 态):
//   - 不进 v017 apps:那是应用实例的产品行(kind/status/compose 面);
//     本状态是"集成协调面"(上游身份、凭据密封引用、主体映射、会话
//     绑定、资源绑定),生命周期随集成开通/撤销,不随应用行;
//   - 不进 v003 principals / v004 secret_blobs:身份与密封 blob 各归其
//     域;这里只存密封引用(ref 字符串),不是密封材料本身;
//   - 资源网关的短命 ticket 不落库(内存,过期即弃——nasd 重启后客户
//     端重新 prepare 播放;把短命票据写成持久表 = 第二控制面,README
//     §3 不要求)。
//
// 表契约:
//   - jellyfin_instances:app_instance_uid(= apps 行的 uid,裸列引用不
//     FK——应用行的生命周期归属 apps 域,跨域无外键是骨架纪律)主键;
//     backend_instance_id 是 Jellyfin ServerId(实例身份指纹,README §3:
//     实例身份不连续时暂停旧映射,禁止同名自动认领);supported_contract
//     是已验收契约标识;management_secret_ref / bootstrap_secret_ref 是
//     密封引用(v004 secret_blobs.secret_uid 的裸列引用);config_finger
//     print 是最后确认基线(drift 比对)。
//   - jellyfin_user_mappings:(app_instance_uid, principal_uid) 主键,
//     backend_user_id 是 Jellyfin User.Id;名字列仅诊断呈现,不是关联键
//     (README §3"用户名、显示名、email 都不是稳定关联键"逐字)。
//   - jellyfin_session_bindings:session_id(naslo session 标识)主键 →
//     backend_session_ref 是密封引用(不是 token 明文,README §8.1);
//     撤销 = 删行(先撤销上游,再摘绑定)。
//   - jellyfin_library_bindings:(app_instance_uid, library_uid) 主键 →
//     上游 CollectionFolder ItemId + 受控挂载路径 + Shared Folder 与主
//     体集的 canonical JSON 数组(§5.5.1 主体集是授权判定事实源)。
//
// 时间列:定宽 30 字符 jsonx UTC(docs/lessons/persistence.md §4,全库
// 规范形态);词表类列 CHECK 钉死,外部手改进不来(v024 同形)。
//
// 号段:v024 已被 naslo-eo2(smb_account_gates)占用,本票核实链尾
// (migrations/ 目录 v024 为最后一份)后取 v025。
const jellyfinIntegrationV25 = `
CREATE TABLE jellyfin_instances (
	app_instance_uid     TEXT PRIMARY KEY,
	backend_instance_id  TEXT NOT NULL,
	backend_version      TEXT NOT NULL,
	supported_contract   TEXT NOT NULL,
	management_secret_ref TEXT NOT NULL,
	bootstrap_secret_ref TEXT NOT NULL,
	config_fingerprint   TEXT NOT NULL,
	created_at           TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at           TEXT NOT NULL CHECK (length(updated_at) = 30)
)
` + `;CREATE TABLE jellyfin_user_mappings (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	backend_user_id  TEXT NOT NULL,
	backend_name     TEXT NOT NULL,
	updated_at       TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
` + `;CREATE TABLE jellyfin_session_bindings (
	session_id          TEXT PRIMARY KEY,
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_session_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30)
)
` + `;CREATE TABLE jellyfin_library_bindings (
	app_instance_uid    TEXT NOT NULL,
	library_uid         TEXT NOT NULL,
	jellyfin_library_id TEXT NOT NULL,
	jellyfin_name       TEXT NOT NULL,
	collection_type     TEXT NOT NULL,
	mount_path          TEXT NOT NULL,
	shared_folders      TEXT NOT NULL,
	allowed_principals  TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, library_uid)
)`

func init() {
	register(Migration{Version: 25, SQL: jellyfinIntegrationV25})
}
