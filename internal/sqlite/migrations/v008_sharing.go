package migrations

// v8:共享域 Shared Folder 与协议 binding(naslo-f7k.1,architecture.md §5.2、
// docs/lessons/sharing-apps.md §1)。两张表逐列对应 §5.2 的分离:
//
// shared_folders 是薄模型——"某个 Storage Space 中的真实目录 + NAS 元数据"
// (docs/02-requirements-summary.md §6),不含 active/published 字段(发布是
// 后续任务,lessons §1:薄模型是对的):
//   - id:NAS 稳定产品身份(带前缀 UID,服务端生成、从不复用),与空间/后端
//     身份分离(§3.2);
//   - name:共享目录显示名,UNIQUE——配合 status='Deleted' 的墓碑行,删除后
//     名字仍在表里,重建同名撞 UNIQUE(typed ALREADY_EXISTS)。墓碑语义:
//     名字复用需证明旧能力已结束(lessons §1,SMB 会话残留重连),恢复名字
//     复用走后续显式清理路径;
//   - space_id:所属 Storage Space 的裸列引用(v005 storage_spaces.id)。
//     单表纪律:不建跨表外键——"一个共享不跨多个空间"由领域写入校验,
//     空间销毁不经由本表级联(§4.1 发现≠导入≠管理≠销毁;删除资源≠删除
//     数据,lessons 原则 8);
//   - path:空间视图根内的规范化相对路径(领域 NormalizePath 落库,
//     canonical "a/b/c";路径是位置,参与重叠判定,不是身份);
//   - read_only:产品级收窄位,持久化为 0/1(旧仓 spec 的 readOnly 字段,
//     永不被底层策略放大);
//   - status:Active|Deleted。Deleted 行是墓碑,不参与重叠判定(路径在
//     删除后释放复用,名字不释放);
//   - entity_version:乐观并发计数器(§4.3),初值 1,CAS 前进;
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(lessons §4)。
//
// share_bindings 是协议 binding 层(§5.2:各 binding 独立保存协议名称、
// 配置、管理授权和实际状态;一个协议失败不阻断其他协议或目录本身):
//   - folder_id:所属 Shared Folder 的裸列引用(无跨表 FK);
//   - protocol:协议标识(领域词汇归一为大写 token:SMB/NFS/WEBDAV…;
//     协议 Provider 实现与配置 schema 属 f7k.2+,本表只落绑定事实);
//   - share_name:该协议的公开名称(同一 folder 各协议可不同,§5.2);
//   - access_semantics:该 binding 的权限语义 NATIVE|POSIX_PORTABLE|
//     WINDOWS_ACL。语义不一致时领域产出冲突警告、不强行统一(§5.2),
//     词汇对齐 identity/rights 的 Semantics 常量并扩展 WINDOWS_ACL
//     (SMB NT ACL 是真实存在的第三语义,架构 §6.1"不能无损映射的 ACL
//     展示高级/自定义");
//   - config_json:协议特有配置(仅约束为合法 JSON 对象,键表归各协议
//     Provider;空串=未记录);
//   - status:Enabled|Disabled 初始 Enabled(启停由协议 Provider 维护);
//   - UNIQUE(folder_id, protocol):一个 folder 每协议至多一条 binding,
//     重复挂接是确定性冲突(typed ALREADY_EXISTS,不重试);
//   - entity_version/created_at/updated_at:同 storage 域行风格。
//
// 两表都不建跨表外键(骨架 v2 纪律:单表、生命周期由领域自管);binding
// 行随 folder 删除在同一事务内移除——协议 binding 是 folder 的附件,不是
// 独立资源;folder 与 space 的关系由领域写路径校验存在性。
const sharingV8 = `CREATE TABLE shared_folders (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	space_id TEXT NOT NULL,
	path TEXT NOT NULL,
	read_only INTEGER NOT NULL CHECK (read_only IN (0,1)),
	status TEXT NOT NULL CHECK (status IN ('Active','Deleted')),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE TABLE share_bindings (
	id TEXT PRIMARY KEY,
	folder_id TEXT NOT NULL,
	protocol TEXT NOT NULL,
	share_name TEXT NOT NULL,
	access_semantics TEXT NOT NULL CHECK (access_semantics IN ('NATIVE','POSIX_PORTABLE','WINDOWS_ACL')),
	config_json TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK (status IN ('Enabled','Disabled')),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (folder_id, protocol)
)`

func init() {
	register(Migration{Version: 8, SQL: sharingV8})
}
