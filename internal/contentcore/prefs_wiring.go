package contentcore

// prefs_wiring.go — 用户偏好存储适配(naslo-6sw6):在 SQLite
// user_preferences 表(v045)之上实现 api.AccountPrefsStore,供
// /api/v1/account/preferences 自助面(internal/api/account_prefs.go)
// 消费。装配在 wiring.go 的 account sessions 块旁(一行业务接线),
// SQL 主体隔离在本文件——与并行改动文件零共享符号。
//
// 纪律(push_devices 的 notify 域实现同款):
//   - upsert 经 INSERT ... ON CONFLICT ... RETURNING,响应即落库行
//     (写后必观察:返回的是存储事实,不是请求假设);
//   - 时间定宽 30 字符 jsonx UTC;读回 updated_at 时逐字解析钉形态;
//   - Preferences 的 found=false 是「无记录」(端点答产品默认值),
//     sql.ErrNoRows 不是错误;
//   - shortcuts_enabled 以 INTEGER 0/1 落库(v006 frozen 先例),
//     适配层换算成 bool 投影。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// prefsStoreAdapter 实现 api.AccountPrefsStore(装配在控制面 DB 上)。
type prefsStoreAdapter struct {
	db *sqlite.DB
}

func (a prefsStoreAdapter) Preferences(ctx context.Context, principal string) (api.AccountPrefs, bool, error) {
	var out api.AccountPrefs
	var shortcuts int64
	found := false
	err := a.db.Read(ctx, func(q sqlite.Querier) error {
		found = false
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasdUserPreferences(ctx, principal)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("nasd: query user preferences: %w", err)
		}
		out.Locale, out.Theme, shortcuts = row.Locale, row.Theme, row.ShortcutsEnabled
		found = true
		return nil
	})
	if err != nil {
		return api.AccountPrefs{}, false, err
	}
	if !found {
		return api.AccountPrefs{}, false, nil
	}
	if shortcuts != 0 && shortcuts != 1 {
		// DDL CHECK 钉死 0/1;非此即装配/数据破损,typed 拒绝。
		return api.AccountPrefs{}, false, errsPrefsCorrupt(shortcuts)
	}
	out.ShortcutsEnabled = shortcuts == 1
	return out, true, nil
}

func (a prefsStoreAdapter) PutPreferences(ctx context.Context, principal string, p api.AccountPrefs, at time.Time) (api.AccountPrefs, error) {
	var out api.AccountPrefs
	shortcuts := int64(0)
	if p.ShortcutsEnabled {
		shortcuts = 1
	}
	err := a.db.Mutate(ctx, func(tx *sql.Tx) error {
		var updated string
		row, err := opdb.New(tx).UpsertNasdUserPreferences(ctx, opdb.UpsertNasdUserPreferencesParams{
			Principal: principal, Locale: p.Locale, Theme: p.Theme,
			ShortcutsEnabled: shortcuts, UpdatedAt: jsonx.FormatTime(at.UTC()),
		})
		if err != nil {
			return fmt.Errorf("nasd: upsert user preferences: %w", err)
		}
		out.Locale, out.Theme = row.Locale, row.Theme
		shortcuts, updated = row.ShortcutsEnabled, row.UpdatedAt
		if _, err := jsonx.ParseTime(updated); err != nil {
			return fmt.Errorf("nasd: parse user preferences updated_at %q: %w", updated, err)
		}
		return nil
	})
	if err != nil {
		return api.AccountPrefs{}, err
	}
	if shortcuts != 0 && shortcuts != 1 {
		return api.AccountPrefs{}, errsPrefsCorrupt(shortcuts)
	}
	out.ShortcutsEnabled = shortcuts == 1
	return out, nil
}

// errsPrefsCorrupt 是非法落库值的 typed 拒绝(INTERNAL:出现即装配
// 或存储破损,不静默投影)。
func errsPrefsCorrupt(shortcuts int64) error {
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("nasd: user preferences shortcuts_enabled = %d violates the 0/1 vocabulary", shortcuts))
}
