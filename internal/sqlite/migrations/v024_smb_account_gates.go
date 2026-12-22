package migrations

// v24:SMB 账号凭据门台账(naslo-eo2;NX-0048 的持久面,docs/audit/nexora/
// reports/adapters-a.md:76/124/134)。
//
// 为什么从 JSON 文件迁进控制库:旧账本(internal/providers/smb/
// account_ledger.go 旧版)是独立 JSON 文件 + 自带原子写/读改写协议——
// 架构 §1「SQLite 是唯一控制面数据库」与 §9「控制面不分库」下的第二
// 控制面持久态;文件锁 + 代次 CAS 双协议与单库事务纪律并存,凭空多出
// 一套要维护的持久化机制。迁入后:并发模型由「包内互斥 + 原子发布文件」
// 收敛为单一 BEGIN IMMEDIATE 读改写事务,崩溃一致性与备份归 sqlite
// (§9:必要恢复证据随库备份,不散落文件面)。产品未发布,存量 JSON
// 不导入(裁决记录在本票 notes:naslo-eo2——无生产实例,导入代码是没有
// 需求的抽象,工程纪律 10)。
//
// 为什么是独立表、不进既有表(与 v009 mount_records 同一论证形态):
//   - 不进 v003 principals:那是 identity 域的产品身份行;凭据门的键是
//     OS uid,账号在 principal 绑定之前/之外就存在(占位供给先于任何
//     身份关联),生命周期归 provider 的供给纪律,不是身份生命周期;
//   - 不进 v004 operations:那是长任务台账,凭据写腿不是 operation;
//   - 不进 v005 storage:空间/挂载域,不相干;
//   - 塞进任何既有表都会把 provider 的凭据门状态混进别域的行,违反
//     分层(§3.2 状态分层:创建归属与产品身份分开记录)。
//
// 表契约(smb 包 account_ledger.go 是唯一消费方,语义逐条对齐旧 JSON 面):
//   - uid:NAS 数字身份,主键(一个账号一行门记录;数字键稳定,名字可
//     改可撞)。CHECK uid > 0 钉正整数(AccountSpec.Validate 同形);
//   - state:封闭三值 placeholder(占位供给写入过,随机凭据无人知道)|
//     established(显式建立写入过)| uncertain(凭据写结局不可证,
//     fail-closed:可能已建立而未证明的凭据挡住占位覆盖——宁拒勿毁);
//     CHECK 钉死词表,外部手改进不来;
//   - generation:代次,每次被记账的写腿 +1,单调永不回退;Record 的
//     prevGen 失配 = typed RESOURCE_VERSION_CONFLICT,绝不盲写;
//   - updated_at:定宽 30 字符 jsonx UTC(docs/lessons/persistence.md §4;
//     旧面是 RFC3339 秒级,迁库统一到全库规范形态——门语义不读时间戳,
//     只有诊断面消费它)。
//
// 单表、无跨表外键(骨架纪律,同 v009/v020/v023):uid 是裸列引用 NAS
// 数字身份,不 FK principals——账号可先于 principal 存在,解绑/销毁
// 各自独立。
//
// 号段:v023 已被 naslo-6p6(app_catalog_installs)占用,本票核实链尾
// 后取 v024。
const smbAccountGatesV24 = `CREATE TABLE smb_account_gates (
	uid INTEGER PRIMARY KEY CHECK (uid > 0),
	state TEXT NOT NULL CHECK (state IN ('placeholder','established','uncertain')),
	generation INTEGER NOT NULL CHECK (generation > 0),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 24, SQL: smbAccountGatesV24})
}
