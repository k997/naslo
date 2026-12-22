package migrations

// v46:user_preferences.theme 词汇放开——从两态枚举改为主题 id 形状校验
// (依据用户 2026-10-09 指示,bd naslo-2fsu,qna/07 §J)。
//
// 契约:theme id 形状 ^[a-z][a-z0-9-]{0,31}$(小写字母开头,后接小写
// 字母/数字/连字符,总长 1..32)。"light"/"dark" 仍然合法,产品默认值
// 仍是 "light"(internal/api/account_prefs.go defaultAccountPrefs 不变)。
// 服务端不拥有主题目录(目录在前端主题 registry),只校验形状:目录外
// 的合法形状 id(如 "ocean-dark")照常存储,未知 id 由前端诚实回退到
// light 基调渲染;「无系统跟随」是前端产品裁决,transport/schema 层
// 不据此拒绝任何合法形状 id。
//
// 为什么重建表:v045 把 theme 钉死为 CHECK (theme IN ('light','dark'))。
// SQLite 不能原位修改 CHECK 约束,唯一途径是建新表→拷数据→删旧表→
// 改名(v42 同款程序)。user_preferences 没有被任何表以外键引用
// (v045:偏好是 look-and-feel 事实,不随主体删除而阻塞),不涉外键
// 重解析,故无需 RequiresFKOff。
//
// 数据映射:逐列原样拷贝,v045 全部行搬运。既有行 theme 只会是
// light/dark,均满足新 CHECK,拷贝路径不会拒绝任何行。
//
// 形状 CHECK 的 GLOB 编码(SQLite 无内建正则;语义按「后端行为差异
// 实机钉死」原则在真实 sqlite 与生产驱动 modernc.org/sqlite 上实测,
// migrate_v046_test.go 双向钉死):
//   - length(theme) <= 32:总长上限 32;
//   - theme GLOB '[a-z]*':首字符小写字母;GLOB 字符类至少消费 1 字符,
//     空串不匹配,无需再写 theme <> '';
//   - theme NOT GLOB '*[^a-z0-9-]*':全串字符 ∈ [a-z0-9-];方括号内
//     末尾 '-' 后随 ']' 是字面量。
//   不能写成单个 theme GLOB '[a-z][a-z0-9-]*':GLOB 的裸尾随 * 匹配
//   任意余串(实测 'has space' 可过——两个前置字符类只约束前两字符),
//   且两个前置字符类要求至少 2 字符(实测 'a' 被拒),与正则
//   ^[a-z][a-z0-9-]{0,31}$ 不等价。

const userPreferencesThemeIDV46 = `
CREATE TABLE user_preferences_theme_v46 (
	principal TEXT PRIMARY KEY CHECK (principal <> ''),
	locale TEXT NOT NULL CHECK (locale IN ('en','zh')),
	theme TEXT NOT NULL CHECK (length(theme) <= 32 AND theme GLOB '[a-z]*' AND theme NOT GLOB '*[^a-z0-9-]*'),
	shortcuts_enabled INTEGER NOT NULL CHECK (shortcuts_enabled IN (0,1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
INSERT INTO user_preferences_theme_v46 (principal, locale, theme, shortcuts_enabled, updated_at)
	SELECT principal, locale, theme, shortcuts_enabled, updated_at FROM user_preferences;
DROP TABLE user_preferences;
ALTER TABLE user_preferences_theme_v46 RENAME TO user_preferences`

func init() {
	register(Migration{Version: 46, SQL: userPreferencesThemeIDV46})
}
