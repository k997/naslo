package migrations

// v47:user_preferences.theme 保留词排除——'system' 永不合法(naslo-yzw3)。
//
// 背景:v045 把 theme 钉死为 IN ('light','dark');v046(naslo-2fsu,用户
// 2026-10-09 指示)放开为主题 id 形状校验(^[a-z][a-z0-9-]{0,31}$ 的 GLOB
// 编码),服务端不拥有主题目录、只校验形状。但 "system" 恰好满足该形状,
// transport(accountPrefsThemePattern,同为纯形状)与 DDL CHECK 双双放行
// ——prefs_wiring_test.go 的 DDL 词汇钉测(期望拒绝 system)自 v046 起红
// (bd naslo-yzw3)。
//
// 裁决依据:architecture.md §11.1 主题段——「无系统跟随:用户显式选择是
// 唯一权威;『system』三态与用户自定义主题编辑面未裁决,不预置」。"system"
// 不是主题目录成员,而是三态语义未裁决前的永久保留词;排除它与「服务端
// 不裁决目录成员」不冲突:目录成员资格归前端 registry,保留词是 schema
// 层自己的词汇边界(与 locale 的 IN ('en','zh') 同层,不是目录裁决)。
//
// 为什么重建表:v045/v046 同款程序——SQLite 不能原位修改 CHECK,唯一途径
// 是建新表→拷数据→删旧表→改名。user_preferences 不被任何表以外键引用
// (v045 起的先例),不涉外键重解析,无需 RequiresFKOff。
//
// 数据映射:既有行逐列原样搬运,唯一例外 theme='system' → 'light'(产品
// 默认值,与 internal/api defaultAccountPrefs 同源)。v046 起库中可能已
// 存在 'system' 行——这正是本票修复的放行窗口,直接拷贝会被新 CHECK
// 拒绝、整个升级步骤回滚、boot 进恢复:为一个外观废值把整机挡在门外
// 不成比例。前端对未知 id 的既定渲染就是浅色基调且存储 id 保留(theme.ts:
// unknown id → light base),故重映射到 'light' 与前端语义一致,不是凭空
// 改写;其余 id(目录外合法形状如 ocean-dark)逐字保留。
//
// CHECK 形状部分沿用 v046 的 GLOB 编码(语义在真实驱动 modernc.org/sqlite
// 上实测钉死,见 v046 文件头与 migrate_v046_test.go):
//   - length(theme) <= 32:总长上限 32;
//   - theme GLOB '[a-z]*':首字符小写字母,空串不匹配;
//   - theme NOT GLOB '*[^a-z0-9-]*':全串字符 ∈ [a-z0-9-];
//   - theme <> 'system':保留词排除(本迁移新增;形状四段合取,'system'
//     满足前三段、被末段拒绝)。

const userPreferencesThemeReservedV47 = `
CREATE TABLE user_preferences_theme_v47 (
	principal TEXT PRIMARY KEY CHECK (principal <> ''),
	locale TEXT NOT NULL CHECK (locale IN ('en','zh')),
	theme TEXT NOT NULL CHECK (length(theme) <= 32 AND theme GLOB '[a-z]*' AND theme NOT GLOB '*[^a-z0-9-]*' AND theme <> 'system'),
	shortcuts_enabled INTEGER NOT NULL CHECK (shortcuts_enabled IN (0,1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
INSERT INTO user_preferences_theme_v47 (principal, locale, theme, shortcuts_enabled, updated_at)
	SELECT principal, locale,
	       CASE WHEN theme = 'system' THEN 'light' ELSE theme END,
	       shortcuts_enabled, updated_at
	FROM user_preferences;
DROP TABLE user_preferences;
ALTER TABLE user_preferences_theme_v47 RENAME TO user_preferences`

func init() {
	register(Migration{Version: 47, SQL: userPreferencesThemeReservedV47})
}
