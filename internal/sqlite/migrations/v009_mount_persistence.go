package migrations

// v9:挂载持久化台账(naslo-te0,docs/architecture.md §3.2 状态分层
// "创建归属"轴;docs/lessons/storage.md §8 fstab 局部写教训)。
//
// 为什么是 v009 新表而不是复用 v005 storage 表列:§3.2 五层中
// storage_spaces/space_bindings 承载产品身份、后端绑定与观察基线,
// mount_records 承载的是"NAS 在宿主 fstab 里写了哪条、原件备份在
// 哪里"的创建归属——§3.2 明确创建归属"与 Managed 分开"、独立记录
// "NAS 创建了什么,供卸载和显式 cleanup 判断"。塞进 v005 会把生命周期
// 状态机(PENDING/APPLIED/REMOVED)和 fstab 落点混进产品身份行,
// 违反分层;且一个设备-挂载点映射与空间身份多对多(换绑定、换路径),
// 列表达不了。v005 无合适列,新表成立。
//
// mount_records 是挂载意图→fstab 落盘的台账(意图先行,效应后置):
//   - space_id:关联的产品空间 id(裸列引用,单表纪律:无跨表外键,
//     与 v5 space_bindings/v7 import_records 同形——解绑/销毁各自
//     独立);允许空串(挂载可先于空间绑定存在);
//   - device:设备引用(绝对路径;产品约定 /dev/disk/by-id/* 稳定
//     引用,sdX 跨重启位移);CHECK 钉死非空——设备引用是 fstab
//     字段一,没有它没有局部写目标;
//   - mount_point:挂载点(绝对路径;fstab 字段二,局部编辑的匹配键);
//   - fs_type:文件系统类型(落盘前置:域侧 SettleMount 校验在
//     helper 的 fstab 封闭词表内,盲挂词表类型落不到这里);
//   - options:逗号分隔选项串(空 = "defaults" 的归一形态;逐 token
//     过 fstab 封闭词表);
//   - state:OPEN 语义三态 PENDING(意图已登记、fstab 效应未落)|
//     APPLIED(fstab 条目已落,backup_path 回填)|REMOVED(终态:
//     意图被无效应放弃,或条目已撤)。与 import_intents 同构,
//     CHECK 钉死封闭词表;
//   - backup_path:fstab 动作族落盘时写入的备份文件路径(创建归属
//     的实体证据;PENDING 为空串——还没写就没有备份,APPLIED/REMOVED
//     在 Settle/Remove 时由命令面回执回填);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC 时间戳
//     (docs/lessons/persistence.md §4)。
//
// 部分唯一索引 mount_records_active:同一 (device, mount_point) 至多
// 一条 PENDING/APPLIED 记录(partial UNIQUE 把"活跃意图占用映射键"
// 钉进 schema,竞态输家收 UNIQUE → typed ALREADY_EXISTS;REMOVED
// 终态释放键,允许历史台账上重新登记——与 import_intents_open_path
// 同一落库形态)。
const mountV9 = `CREATE TABLE mount_records (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL DEFAULT '',
	device TEXT NOT NULL CHECK (device <> ''),
	mount_point TEXT NOT NULL CHECK (mount_point <> ''),
	fs_type TEXT NOT NULL CHECK (fs_type <> ''),
	options TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN ('PENDING','APPLIED','REMOVED')),
	backup_path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX mount_records_active ON mount_records(device, mount_point) WHERE state IN ('PENDING','APPLIED')`

func init() {
	register(Migration{Version: 9, SQL: mountV9})
}
