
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
ALTER TABLE user_preferences_theme_v46 RENAME TO user_preferences;
