package migrations

// v45:user_preferences 表——per-user 外观偏好持久化(naslo-6sw6)。
//
// 为什么是 SQLite 表:语言/主题/快捷键总开关此前只活在浏览器
// localStorage(theme.ts/shortcuts.ts/i18n.ts 各自的 naslo.* 键),
// 换设备/重装/清存储即丢;「跨设备跟随登录主体」的服务端事实源是
// 控制面 SQLite(与 push_devices v026 同族:per-user 配置事实入
// SQLite,单控制面)。一行 = 一个主体的当前偏好,读改写经
// GET/PUT /api/v1/account/preferences(internal/api/account_prefs.go;
// 无落库记录时端点答产品默认值,不补行——行只在首次 PUT 落地)。
//
// 列形状:
//   - principal:PRIMARY KEY,一主体一行(upsert 冲突路径)。是身份
//     引用(usr-*,会话 UID),域层不建外键:§12 审计先例——偏好是
//     look-and-feel 事实,不随主体删除而阻塞(主体删除后残留行无
//     会话可达,无害);
//   - locale:词汇 CHECK 钉死 en/zh(qna/07 §I.1 语言集裁决;扩展
//     语言集 = 未来迁移重建词汇,不走 silently 宽松);
//   - theme:词汇 CHECK 钉死 light/dark(theme.ts 钉死的「无系统
//     跟随」两态决策;三态属待裁决新要求,不预落 schema);
//   - shortcuts_enabled:INTEGER 0/1(v006 frozen 先例的布尔形状),
//     1 = 快捷键启用(缺省方向:功能可用是安全默认,与前端
//     parseShortcutsEnabled 一致);
//   - updated_at:定宽 30 字符 jsonx UTC(persistence.md §4)。
//
// 读形:principal 点查(PK)→ 无需附加索引。

const userPreferencesV45 = `CREATE TABLE user_preferences (
	principal TEXT PRIMARY KEY CHECK (principal <> ''),
	locale TEXT NOT NULL CHECK (locale IN ('en','zh')),
	theme TEXT NOT NULL CHECK (theme IN ('light','dark')),
	shortcuts_enabled INTEGER NOT NULL CHECK (shortcuts_enabled IN (0,1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 45, SQL: userPreferencesV45})
}
