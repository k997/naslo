package migrations

// v12:审计事件表(naslo-uty.3,architecture.md §12 "审计直接记录关键管理
// 与安全事实;外部修改能识别则记录 unknown/external")。
//
// 为什么重建 audit_events 而不沿用 v2 骨架形状:逐列比对 v2,骨架与领域
// 模型有四处硬缺口——(1) 无 result 列:审计必须区分 OK/DENIED/FAILED,
// "被拒绝的决定"与"做成了"是两个不同事实,合成一列必然丢一边;(2) 无
// source 列:§12 要求 actor 不可靠时"记录真实来源类型"(web/api/service/
// external…),骨架只有一列裸 actor,承载不了"来源真、身份缺"的组合;
// (3) actor NOT NULL:登录失败发生在认证之前,没有 actor 可填——窄入口
// 结构上写不进骨架表;(4) action/result 无词汇 CHECK:§12 的审计薄边界
// (只记高危/管理事件)要在 schema 层钉死,骨架是全自由文本。
// 缺口 (3)(4) 用 ALTER 无法原位表达(SQLite 不能改列的 NOT NULL,也不能
// 给既有列追加 CHECK),因此走 v3 为 principals 定下的骨架演进先例:
// 建新表 → 拷数据 → 删旧表 → RENAME 回正式名 audit_events。表名保持
// 不变,消费方(delete_guard 文档、未来 audit.view)对骨架名的一切引用
// 继续有效。v2 骨架无任何生产写入方(同 v3 注释对 principals 的认定),
// 拷贝是纯保险:若库中存在骨架期直插行,逐行带进新表,一行不丢。
//
// 列语义与词汇(CHECK 在 DDL 层钉死,扩展词汇走未来 schema 重建):
//   - id:TEXT 主键,装 internal/ids.NewUID("ae-") 铸的带前缀 UID;
//   - at:事件发生时刻,定宽 30 字符 jsonx UTC(persistence.md §4,TEXT
//     字典序即时间序),created_at 为落库时刻(诊断用,同 v10 纪律);
//   - source:请求/动作来源类型——WEB/API/CLI(对外请求面)、SERVICE/
//     SYSTEM/SCHEDULER(进程内执行体)、EXTERNAL(宿主上 NAS 外部的修改,
//     §12"外部修改能识别则记录")、UNKNOWN(来源本身不可知)。actor 解析
//     失败时 source 仍记真实来源,actor_id 留 NULL——actor 不可靠从不
//     阻塞审计落库(lessons/failures.md:双事实源必漂移,这里连"谁"的
//     猜测都不留,只留可证的来源类型);
//   - actor_id:解析出的行为主体身份(principal "usr-…" / service 名),
//     可空——NULL=无法识别,读侧统一呈现 "unknown"/"external";
//   - action:高危/管理事件词汇(破坏性 storage/space/snapshot/share、
//     权限 principal/role/group/session、凭据 credential/auth、系统控制
//     network/system/config)。'legacy.record' 是 v2 骨架行迁不进白名单的
//     形状的专用落点,只由本迁移的 SELECT 产生,Go 写入面永不接受——
//     词汇集在 migrations 与 domain/audit 两侧由测试钉一致;
//   - result:事件结果 OK/DENIED/FAILED。
//
// 索引按真实读形:按时间窗查询与有界保留清理(at)、"谁干了什么"取证
// 回查(actor_id)、按事件类别扫描(action)。审计表是 append-only 事实
// 流,三个索引换全表扫描不值得。骨架期无索引,v2→v12 的拷贝在此补上。
//
// 无 RequiresFKOff:v2 骨架刻意零跨表外键,新表也不引用任何表(审计是
// 历史事实,不随主体删除——delete_guard 已钉死"审计从不阻塞删除,也从
// 不因删除改写")。

const auditV12 = `CREATE TABLE audit_events_v12 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','session.revoke',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'role.grant','role.revoke','group.member_add','group.member_remove',
		'storage.destroy','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v12 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, 'UNKNOWN', actor,
		CASE WHEN action IN (
			'auth.login_failure',
			'credential.set','credential.reset','session.revoke',
			'principal.create','principal.delete','principal.disable','principal.enable',
			'role.grant','role.revoke','group.member_add','group.member_remove',
			'storage.destroy','space.destroy','snapshot.destroy','share.delete',
			'network.apply','system.power','system.update','config.restore'
		) THEN action ELSE 'legacy.record' END,
		'OK', COALESCE(target, ''), details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v12 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 12, SQL: auditV12})
}
