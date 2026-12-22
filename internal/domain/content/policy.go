package content

// policy.go — 启用登记面(content_index_policies,v030)。按 SharedFolder
// 独立开启(architecture.md §6.3;02-requirements §6)。folder_uid 是不
// 透明引用,不建外键;无策略行/enabled=0 = 未启用(fail-closed)。
// 读面只有本域内部用的 policy/enabledPolicies;产品读面不在此发明
// (trash 先例:域没有导出策略读就不投影)。

import (
	"context"
	"database/sql"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// folderPolicy is one policy row's domain shape; found distinguishes
// "no row" (never enabled) from a disabled row.
type folderPolicy struct {
	FolderUID string
	SpaceUID  string
	AnchorRel string
	enabled   bool
	found     bool
}

// policy loads one row by folder uid; a missing row is (policy{}, nil) —
// absence is a fact the callers classify, not an error.
func (s *Service) policy(ctx context.Context, folderUID string) (folderPolicy, error) {
	var p folderPolicy
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetContentIndexPolicy(ctx, folderUID)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return fmt.Errorf("content: load policy: %w", err)
		}
		p.FolderUID = row.FolderUid
		p.SpaceUID = row.SpaceUid
		p.AnchorRel = row.AnchorRel
		p.enabled = row.Enabled == 1
		p.found = true
		return nil
	})
	return p, err
}

// enabledPolicies lists every enabled row in deterministic order (the pass
// registry; an empty list is zero folders of work, not an error).
func (s *Service) enabledPolicies(ctx context.Context) ([]folderPolicy, error) {
	var out []folderPolicy
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListEnabledContentIndexPolicies(ctx)
		if err != nil {
			return fmt.Errorf("content: list enabled policies: %w", err)
		}
		for _, row := range rows {
			out = append(out, folderPolicy{
				FolderUID: row.FolderUid,
				SpaceUID:  row.SpaceUid,
				AnchorRel: row.AnchorRel,
				enabled:   true,
				found:     true,
			})
		}
		return nil
	})
	return out, err
}

// observePolicyTx reads back a policy write before its transaction commits.
func observePolicyTx(ctx context.Context, tx *sql.Tx, want folderPolicy) error {
	row, err := opdb.New(tx).GetContentIndexPolicy(ctx, want.FolderUID)
	if err == sql.ErrNoRows {
		return errs.E(errs.CodeInternal, fmt.Sprintf("content: policy %s disappeared inside its write transaction", want.FolderUID))
	}
	if err != nil {
		return fmt.Errorf("content: observe policy %s in transaction: %w", want.FolderUID, err)
	}
	if row.Enabled != boolInt(want.enabled) || (want.enabled && (row.SpaceUid != want.SpaceUID || row.AnchorRel != want.AnchorRel)) {
		return errs.E(errs.CodeInternal, fmt.Sprintf("content: policy %s did not persist in transaction with the requested values", want.FolderUID))
	}
	return nil
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
