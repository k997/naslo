package migrations

// v5:存储域 Storage Space 与后端绑定(naslo-i7z)。列集直接落
// docs/architecture.md §3.2 状态分层,逐列对应:
//   - id:NAS 稳定产品身份(带前缀 UID,服务端生成、从不复用);与后端
//     身份分开——路径、共享名、设备名相同不证明是同一对象;
//   - name:产品显示名,UNIQUE(展示与引用入口;产品重名冲突由 API 层
//     先行拒绝,DDL 兜底);
//   - management:管理类别 External|Managed(§3.2"纳管是明确授予修改权")。
//     External=只观察不动后端;Managed=NAS 有权做安全变更。Unknown 不是
//     第三种管理关系(§3.2 明确),词汇 CHECK 钉死;
//   - availability:可用性 Available|Unavailable|Unknown(§3.2:可用性
//     与管理关系、变化分别表达;Unknown 是观察缺失或过期,不是健康);
//   - confirmed_revision:最后确认基线——用户最后接受、或 NAS 已验证成功
//     的管理字段所对应的观察 revision(§3.2"最后确认基线…用于解释变化");
//   - observed_revision:最近一次观察落账的 revision(观察结果的版本)。
//     两 revision 独立推进;"managed 且 confirmed != observed" 即呈现变化
//     (drift),由领域纯函数 SpaceDrift 判定,不落库成第三个状态;
//   - entity_version:乐观并发计数器(§4.3:检查产品版本,拒绝旧提交)。
//     每次可观察变更以 CAS 前进(+1,WHERE 携带调用方声明的当前值);
//     初值 1,CHECK >= 1 钉死下界;
//   - created_at/updated_at:定宽 30 字符 jsonx UTC 时间戳,TEXT 字典序
//     即时间序(docs/lessons/persistence.md §4)。
//
// space_bindings 是空间的"后端绑定"层(§3.2:保存具体 Provider 实例、
// 后端身份、管理授权;路径只是访问位置):
//   - space_id UNIQUE:一个空间同一时刻至多一条绑定(绑定换人是显式
//     rebind 决策,不是观察副产物;旧仓 storage_bindings 的
//     "每逻辑存储一条 approved binding"纪律,按 naslo 词汇重命名);
//   - provider:Provider 实例身份(哪个后端实现承载本空间);
//   - fs_uuid/wwn/serial:后端身份强字段(文件系统 UUID / 盘 WWN / 序列
//     号)。CHECK 钉死"至少一个强字段非空"——没有强字段就没有可核验的
//     身份,绑定无从建立(identity.go 的强字段比对依赖它们);
//   - path:访问位置(挂载路径/子路径)。它被记录、被比对(挪动呈现
//     CHANGED),但从不参与"是否同一对象"的判定(§3.2);
//   - created_at:定宽 30 字符 jsonx UTC。
//
// 单表纪律(骨架 v2 沿用):不建跨表外键——space_bindings.space_id 是裸
// 列引用,生命周期由 storage 域自管(停止管理删除绑定行不触碰空间行,
// 空间销毁走后续显式路径);这样"解绑"与"销毁"是两个独立操作,解绑永远
// 不级联出资源删除(docs/lessons/storage.md §3:发现≠导入≠管理≠销毁)。
const storageV5 = `CREATE TABLE storage_spaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	management TEXT NOT NULL CHECK (management IN ('External','Managed')),
	availability TEXT NOT NULL CHECK (availability IN ('Available','Unavailable','Unknown')),
	confirmed_revision INTEGER NOT NULL CHECK (confirmed_revision >= 0),
	observed_revision INTEGER NOT NULL CHECK (observed_revision >= 0),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE TABLE space_bindings (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL UNIQUE,
	provider TEXT NOT NULL,
	fs_uuid TEXT NOT NULL DEFAULT '',
	wwn TEXT NOT NULL DEFAULT '',
	serial TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	CHECK (fs_uuid <> '' OR wwn <> '' OR serial <> '')
)`

func init() {
	register(Migration{Version: 5, SQL: storageV5})
}
