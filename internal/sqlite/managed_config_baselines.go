package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	ManagedConfigSMB    = "smb"
	ManagedConfigSFTPGo = "sftpgo"
	ManagedConfigNFS    = "nfs"
	// ManagedConfigWebDAV 的管理对象不是宿主文件而是进程内一代 serving
	// plan(naslo-bv87 装配):managed_path 携带该监听面的端点标签,指纹
	// 是读回核验(L1 代际自证 + L3 重发射全等)后的 plan digest。
	ManagedConfigWebDAV = "webdav"
	// ManagedConfigGerbera 的管理对象是受控状态目录下的 plan.json +
	// config.xml 双文件(naslo-csu9):managed_path 携带 plan.json 绝对路
	// 径(实例身份锚),指纹是读回核验后的双 digest 拼接(plan=<digest>;
	// config=<digest>)。基线角色与 smb/sftpgo/nfs/webdav 相同(出处:
	// bd naslo-mwtp 用户裁决通则 + naslo-bv87 词表扩展先例)。
	ManagedConfigGerbera = "gerbera"
)

// ManagedConfigBaseline reads the last provider-confirmed fingerprint for a
// managed file. A missing row is distinct from an empty fingerprint: callers
// may accept a missing file, but must reject an existing file with no known
// confirmed baseline.
func (db *DB) ManagedConfigBaseline(ctx context.Context, provider, managedPath string) (string, bool, error) {
	if err := validateManagedConfigKey(provider, managedPath); err != nil {
		return "", false, err
	}
	var fingerprint string
	found := false
	err := db.Read(ctx, func(q Querier) error {
		err := q.QueryRowContext(ctx,
			`SELECT fingerprint FROM managed_config_baselines WHERE provider = ? AND managed_path = ?`,
			provider, managedPath,
		).Scan(&fingerprint)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return "", false, errs.E(errs.CodeInternal,
			fmt.Sprintf("sqlite: read confirmed managed config baseline for %s %s: %v", provider, managedPath, err))
	}
	return fingerprint, found, nil
}

// SaveManagedConfigBaseline stores a fingerprint only after its caller has
// observed the provider's required post-write evidence. UPSERT affects exactly
// one row; any other count is a typed conflict, never a successful save.
func (db *DB) SaveManagedConfigBaseline(ctx context.Context, provider, managedPath, fingerprint string) error {
	if err := validateManagedConfigKey(provider, managedPath); err != nil {
		return err
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" || len(fingerprint) > 256 {
		return errs.E(errs.CodeSchemaInvalid,
			"confirmed managed config fingerprint must contain 1 to 256 characters",
			"provider", provider, "path", managedPath)
	}
	updatedAt := jsonx.FormatTime(time.Now())
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
INSERT INTO managed_config_baselines (provider, managed_path, fingerprint, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (provider, managed_path) DO UPDATE SET
    fingerprint = excluded.fingerprint,
    updated_at = excluded.updated_at`,
			provider, managedPath, fingerprint, updatedAt)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("confirmed managed config baseline save affected %d rows, want 1", n),
				"provider", provider, "path", managedPath)
		}
		return nil
	})
}

func validateManagedConfigKey(provider, managedPath string) error {
	switch provider {
	case ManagedConfigSMB, ManagedConfigSFTPGo, ManagedConfigNFS, ManagedConfigWebDAV, ManagedConfigGerbera:
	default:
		return errs.E(errs.CodeSchemaInvalid,
			"managed config baseline provider is outside the supported vocabulary",
			"provider", provider)
	}
	if strings.TrimSpace(managedPath) == "" || len(managedPath) > 4096 || managedPath != strings.TrimSpace(managedPath) {
		return errs.E(errs.CodeSchemaInvalid,
			"managed config baseline path must contain 1 to 4096 unpadded characters",
			"provider", provider)
	}
	return nil
}
