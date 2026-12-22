package migrations

// v31:Immich 官方集成深度集成的协调状态(naslo-6xx.5.1;immich.md
// §6.3–§6.5;README §3 固定状态模型的集成子集)。本轮的持久消费方是
// internal/integrations/immich/store.go(按 v25 的 jellyfin 同款布局:
// 协调状态消费面在深度集成包,不在策展样例包)。
//
// 为什么是三张独立表、不进既有表(与 v25 同一论证形态):
//   - 不进 v017 apps:那是应用实例的产品行(kind/status/compose 面);
//     本状态是"集成协调面"(上游身份、凭据密封引用、主体映射、会话
//     绑定),生命周期随集成开通/撤销,不随应用行;
//   - 不进 v003 principals / v004 secret_blobs:身份与密封 blob 各归其
//     域;这里只存密封引用(ref 字符串),不是密封材料本身;
//   - 不建 library 绑定表:§6.12 External Library 的 owner/路径声明是
//     该节的控制面,客户端(§6.6–§6.14)与产品语义落地后随票落表——
//     不为未落地面预建列。
//
// 表契约:
//   - immich_instances:app_instance_uid(= apps 行的 uid,裸列引用不
//     FK——跨域无外键是骨架纪律)主键;backend_instance_id 是策展契约
//     探针观测的实例身份指纹(README §3:实例身份不连续时暂停旧映射,
//     禁止同名自动认领);supported_contract 是已验收契约标识;
//     management_secret_ref 是 §6.3 scoped 管理 key 的密封引用;
//     bootstrap_secret_ref 是初始化管理员密码的密封引用(recovery
//     secret);allow_setup_baseline 是 §6.3 的 IMMICH_ALLOW_SETUP 配置
//     基线词表(初始化完成即 closed;受控恢复临时 open,完成必须回到
//     closed 并读回);config_fingerprint 是最后确认基线(drift 比对)。
//   - immich_user_mappings:(app_instance_uid, principal_uid) 主键,
//     backend_user_id 是 Immich user UUID;backend_email 是 §6.4 的内
//     部登录标识(naslo-<principal>@users.invalid 形状,仅满足上游唯
//     一登录,不是 Naslo 人类身份主键);password_secret_ref 是该用户
//     随机密码的密封引用(§6.5 用户 session 靠密码登录,与 Jellyfin 的
//     Quick Connect 不同,这是本映射表必须带凭据引用的原因);backend_
//     name 仅诊断呈现,不是关联键(README §3 逐字)。
//   - immich_session_bindings:session_id(naslo session 标识)主键 →
//     backend_session_ref 是密封引用(§6.5 accessToken,不是明文,
//     README §8.1);撤销 = 删行(先撤销上游,再摘绑定)。
//
// 时间列:定宽 30 字符 jsonx UTC(docs/lessons/persistence.md §4,全库
// 规范形态);词表类列 CHECK 钉死,外部手改进不来(v24/v25 同形)。
//
// 号段:本票两次核实链尾后取号——首次核实 v029 为尾取 v030,与并行票
// 相撞(migrations/ 出现两份 v030,引擎 register 拒重复号);改取 v031。
// 这是号段分配的实况记录,不回改历史结论。
const immichIntegrationV31 = `
CREATE TABLE immich_instances (
	app_instance_uid      TEXT PRIMARY KEY,
	backend_instance_id   TEXT NOT NULL,
	backend_version       TEXT NOT NULL,
	supported_contract    TEXT NOT NULL,
	management_secret_ref TEXT NOT NULL,
	bootstrap_secret_ref  TEXT NOT NULL,
	allow_setup_baseline  TEXT NOT NULL CHECK (allow_setup_baseline IN ('open','closed')),
	config_fingerprint    TEXT NOT NULL,
	created_at            TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at            TEXT NOT NULL CHECK (length(updated_at) = 30)
)
` + `;CREATE TABLE immich_user_mappings (
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_user_id     TEXT NOT NULL,
	backend_email       TEXT NOT NULL,
	backend_name        TEXT NOT NULL,
	password_secret_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
` + `;CREATE TABLE immich_session_bindings (
	session_id          TEXT PRIMARY KEY,
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_session_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 31, SQL: immichIntegrationV31})
}
