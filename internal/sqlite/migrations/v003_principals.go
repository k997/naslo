package migrations

// v3 身份域 principals 正式表(naslo-7e8):把 v2 骨架的 principals 演进为
// 多来源模型,并引入产品角色关联与组成员关系。演进纪律:改写骨架是本迁移
// 的职责,v2 文件原样保留;数据带拷,不丢行。
//
// 为什么重建 principals:v2 的 name 列约束是 UNIQUE(name),而多来源模型
// 下"同名不同源两行合法"(architecture.md §6.1:User/Group/App Identity
// 使用稳定 ID 与来源区分,同名不合并)——唯一键必须换成 UNIQUE(source,
// name)。SQLite 不能原位改唯一约束,唯一途径是建新表→拷数据→删旧表→
// 改名。不需要 RequiresFKOff:该程序只为"被其他表以外键引用的表重建"
// 而设,v2 骨架刻意不建跨表外键,v2 的 sessions.principal 只是裸列。
//
// 词汇表(frozen CHECK,扩展 vocabulary 走未来的 schema 重建):
//   - source:LOCAL(本机管理)/LDAP/AD(外部目录,模型可接入,导入由
//     用户触发——外部账号只发现,由用户导入);
//   - type:USER/GROUP/APP(User、Group、App Identity 三类主体);
//   - state:与 auth 包 principals.json 的生命周期词汇一致
//     (PROVISIONING/ACTIVE/DISABLED/DELETING/TOMBSTONED),两个存储讲
//     同一种生命周期语言;
//   - role(关联表):ADMIN/USER——产品角色两值(NAS Admin/Normal User),
//     决定产品管理权限,不自动等同文件读写。
//
// 数据映射:v2 行只有 id/name/created_at,全部按 LOCAL/USER/ACTIVE 拷入
// (v2 期没有写入方,唯一预期行是首装 admin,正是这个形状);updated_at
// 以 created_at 为初值——没有更真实的事实可用。
//
// 本迁移引入的跨表关系由本迁移负责建外键(骨架纪律):
//   - principal_roles.principal_id → principals.id ON DELETE CASCADE:
//     产品角色是主体自身的属性,不是外部引用——主体删除时角色行随行,
//     不构成删除阻塞项;
//   - group_members 的两个方向 → principals.id(默认 NO ACTION,等同
//     RESTRICT):组成员关系是授权事实,主体删除必须先显式处理,禁止
//     静默级联清除(删除用户先处理文件 ownership 和权限/任务引用;
//     组的成员表变更本身是授权面)。删除守卫(identity 域)按"表.列"
//     清单在这些行存在时 typed 阻塞,外键是兜底而不是报错通道。

const principalsV3 = `
CREATE TABLE principals_v3 (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL CHECK (source IN ('LOCAL','LDAP','AD')),
	type TEXT NOT NULL CHECK (type IN ('USER','GROUP','APP')),
	name TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('PROVISIONING','ACTIVE','DISABLED','DELETING','TOMBSTONED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (source, name)
);
INSERT INTO principals_v3 (id, source, type, name, state, created_at, updated_at)
	SELECT id, 'LOCAL', 'USER', name, 'ACTIVE', created_at, created_at FROM principals;
DROP TABLE principals;
ALTER TABLE principals_v3 RENAME TO principals;
CREATE TABLE principal_roles (
	principal_id TEXT PRIMARY KEY REFERENCES principals(id) ON DELETE CASCADE,
	role TEXT NOT NULL CHECK (role IN ('ADMIN','USER')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE group_members (
	group_id TEXT NOT NULL REFERENCES principals(id),
	member_id TEXT NOT NULL REFERENCES principals(id),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	PRIMARY KEY (group_id, member_id),
	CHECK (group_id <> member_id)
)`

func init() {
	register(Migration{Version: 3, SQL: principalsV3})
}
