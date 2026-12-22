//go:build linux

package files

// trash_ledger.go — 回收站的持久面(迁移 v018 的两张表)。
//
// 写纪律与 ledger.go/upload_ledger.go 同族(docs/lessons/persistence.md
// §2/§3):写事务只含 SQL;状态迁移 = UPDATE ... WHERE uid=? AND state=?
// 的 CAS + RowsAffected 两段式(驱动级读失败上抛,0 行是冲突不是
// 成功);时间列定宽 30 字符 jsonx UTC;插入不用 ON CONFLICT 吞冲突——
// uid/slot 都是新鲜铸造,冲突即不变量破坏,以错误呈现。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// TrashRecord is one file_trash_items row (the trash entry / write-ahead
// intent, by state).
type TrashRecord struct {
	UID       string
	FolderUID string
	// RootID 是原位置所在 Storage 空间 UID(naslo-oivm.3):隔离槽与恢复
	// 目的地都解析在该根下,恢复/清空按它判权(origin 锚)。
	RootID    string
	Principal string
	OriginRel string

	SlotName   string
	SlotIno    int64
	ObjectName string

	// ObjectIdentity is the pinned source anchor: dev+ino name the object,
	// mtime+size witness unmodified content (the recovery arms compare the
	// full anchor on the source side, dev+ino on the slot side).
	ObjectIdentity FileIdentity

	DeletedAt      string
	RetentionUntil string
	State          string
	PurgeUID       string

	ErrorCode   string
	ErrorReason string
	UpdatedAt   string
}

const selectTrash = `SELECT uid, folder_uid, root_id, principal, original_rel,
	slot_name, slot_ino, object_name,
	object_dev, object_ino, object_mtime_ns, object_size,
	deleted_at, retention_until, state, purge_uid, error_code, error_reason, updated_at
	FROM file_trash_items`

func scanTrash(rows interface{ Scan(dest ...any) error }) (TrashRecord, error) {
	var r TrashRecord
	err := rows.Scan(&r.UID, &r.FolderUID, &r.RootID, &r.Principal, &r.OriginRel,
		&r.SlotName, &r.SlotIno, &r.ObjectName,
		&r.ObjectIdentity.Dev, &r.ObjectIdentity.Ino, &r.ObjectIdentity.MtimeNs, &r.ObjectIdentity.Size,
		&r.DeletedAt, &r.RetentionUntil, &r.State, &r.PurgeUID, &r.ErrorCode, &r.ErrorReason, &r.UpdatedAt)
	return r, err
}

// trashRecordFromFields maps the per-query Row structs sqlc emits for the
// file_trash_items selects (GetTrashRow / ListTrashByStateRow /
// ListTrashByPathRow) into the domain record, column by column.
func trashRecordFromFields(uid, folderUid, rootID, principal, originalRel string,
	slotName string, slotIno int64, objectName string,
	objectDev, objectIno, objectMtimeNs, objectSize int64,
	deletedAt, retentionUntil, state, purgeUid, errorCode, errorReason, updatedAt string) TrashRecord {
	return TrashRecord{
		UID: uid, FolderUID: folderUid, RootID: rootID, Principal: principal, OriginRel: originalRel,
		SlotName: slotName, SlotIno: slotIno, ObjectName: objectName,
		ObjectIdentity: FileIdentity{Dev: objectDev, Ino: objectIno, MtimeNs: objectMtimeNs, Size: objectSize},
		DeletedAt:      deletedAt, RetentionUntil: retentionUntil, State: state, PurgeUID: purgeUid,
		ErrorCode: errorCode, ErrorReason: errorReason, UpdatedAt: updatedAt,
	}
}

func trashRecordFromTx(ctx context.Context, tx *sql.Tx, uid string) (TrashRecord, bool, error) {
	row, err := opdb.New(tx).GetTrash(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return TrashRecord{}, false, nil
	}
	if err != nil {
		return TrashRecord{}, false, err
	}
	return trashRecordFromFields(row.Uid, row.FolderUid, row.RootID, row.Principal, row.OriginalRel,
		row.SlotName, row.SlotIno, row.ObjectName,
		row.ObjectDev, row.ObjectIno, row.ObjectMtimeNs, row.ObjectSize,
		row.DeletedAt, row.RetentionUntil, row.State, row.PurgeUid, row.ErrorCode, row.ErrorReason,
		row.UpdatedAt), true, nil
}

func trashRowsAffected(operation string, affected, expected int64) error {
	if affected != expected {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("trash: %s affected %d row(s), expected %d", operation, affected, expected),
			"operation", operation, "affected", fmt.Sprint(affected), "expected", fmt.Sprint(expected))
	}
	return nil
}

func trashRecordConflict(operation, uid string) error {
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("trash: %s readback did not match the expected values", operation),
		"operation", operation, "uid", uid)
}

// trashLedger is the durable face of file_trash_items / file_trash_policies.
type trashLedger struct {
	db writeFace
	// audit is the injected audit emission seam (naslo-9v42, archtest rule
	// (a)): the audit-domain writer arrives via Config.Auditor.
	audit AuditEmitter
}

func newTrashLedger(db writeFace, audit AuditEmitter) *trashLedger {
	return &trashLedger{db: db, audit: audit}
}

// ---------------------------------------------------------------------------
// Policies (SharedFolder enablement, §6.3).
// ---------------------------------------------------------------------------

// SetTrashPolicy upserts one folder's enablement row (the admission fact:
// 无策略行 = 未启用, fail-closed).
func (l *trashLedger) SetTrashPolicy(ctx context.Context, folderUID, spaceUID, anchorRel string, enabled bool, actor ...string) error {
	if folderUID == "" {
		return errs.E(errs.CodeInternal, "trash: policy requires a folder uid")
	}
	caller, err := trashAuditContext(actor)
	if err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	on := 0
	if enabled {
		on = 1
	}
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before := false
		prior, err := queries.GetTrashPolicy(ctx, folderUID)
		if err == nil {
			before = prior.Enabled == 1
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("trash: read prior policy %s: %w", folderUID, err)
		}
		affected, err := queries.SetTrashPolicy(ctx, opdb.SetTrashPolicyParams{
			FolderUid: folderUID, SpaceUid: spaceUID, AnchorRel: anchorRel, Enabled: int64(on), UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("trash: set policy %s: %w", folderUID, err)
		}
		if err := trashRowsAffected("set policy", affected, 1); err != nil {
			return err
		}
		got, err := queries.GetTrashPolicy(ctx, folderUID)
		if err != nil {
			return fmt.Errorf("trash: read back policy %s: %w", folderUID, err)
		}
		if got.SpaceUid != spaceUID || got.AnchorRel != anchorRel || got.Enabled != int64(on) || got.UpdatedAt != now {
			return trashRecordConflict("set policy", folderUID)
		}
		details := map[string]string{
			"enabled_before": strconv.FormatBool(before),
			"enabled_after":  strconv.FormatBool(enabled),
		}
		if !enabled {
			details["entries_preserved"] = "true"
		}
		return l.audit.AppendTrashAuditTx(ctx, tx, TrashAuditEvent{
			Source: caller.source, ActorID: caller.actor, Action: auditActionTrashPolicySet,
			Target: folderUID, Result: auditResultOK, Details: details,
		})
	})
}

// TrashPolicy reads one folder's enablement row. found=false answers a
// genuinely absent row (a store failure is a typed error, never masked as
// absence — NX-0503 discipline).
func (l *trashLedger) TrashPolicy(ctx context.Context, folderUID string) (spaceUID, anchorRel string, enabled, found bool, err error) {
	err = l.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetTrashPolicy(ctx, folderUID)
		switch {
		case err == nil:
			spaceUID, anchorRel = row.SpaceUid, row.AnchorRel
			enabled, found = row.Enabled == 1, true
			return nil
		case errors.Is(err, sql.ErrNoRows):
			return nil
		default:
			return fmt.Errorf("trash: load policy %s: %w", folderUID, err)
		}
	})
	return spaceUID, anchorRel, enabled, found, err
}

// EnabledTrashPolicy is one enabled-enablement row of the enumeration read
// (folder_uid order — the ledger's stable order discipline). Disabled rows
// (enabled=0) are genuinely absent from this list: 停用保留条目,但停用的
// folder 不再是合法入站面.
type EnabledTrashPolicy struct {
	FolderUID string
	SpaceUID  string
	AnchorRel string
}

// ListEnabledTrashPolicies enumerates every ENABLED enablement row (the
// naslo-atbqu subject-scoped trash/folders face's enumeration seam; the
// per-subject authorization filter stays an assembly duty). A store failure
// is a typed error up the stack, never an empty list (纪律 5).
func (l *trashLedger) ListEnabledTrashPolicies(ctx context.Context) ([]EnabledTrashPolicy, error) {
	var out []EnabledTrashPolicy
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListEnabledTrashPolicies(ctx)
		if err != nil {
			return fmt.Errorf("trash: list enabled policies: %w", err)
		}
		for _, row := range rows {
			out = append(out, EnabledTrashPolicy{
				FolderUID: row.FolderUid, SpaceUID: row.SpaceUid, AnchorRel: row.AnchorRel,
			})
		}
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Trash rows.
// ---------------------------------------------------------------------------

// InsertTrash persists one row verbatim. The uid and slot_name are freshly
// cast per call (UNIQUE slot), so an insert conflict is an invariant break,
// never a replay to swallow silently.
func (l *trashLedger) InsertTrash(ctx context.Context, r TrashRecord) error {
	if r.UID == "" || r.SlotName == "" || r.OriginRel == "" || r.RootID == "" {
		return errs.E(errs.CodeInternal, "trash: insert requires uid, slot, root and original path")
	}
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		affected, err := queries.InsertTrash(ctx, opdb.InsertTrashParams{
			Uid: r.UID, FolderUid: r.FolderUID, RootID: r.RootID, Principal: r.Principal, OriginalRel: r.OriginRel,
			SlotName: r.SlotName, SlotIno: r.SlotIno, ObjectName: r.ObjectName,
			ObjectDev: r.ObjectIdentity.Dev, ObjectIno: r.ObjectIdentity.Ino, ObjectMtimeNs: r.ObjectIdentity.MtimeNs, ObjectSize: r.ObjectIdentity.Size,
			DeletedAt: r.DeletedAt, RetentionUntil: r.RetentionUntil, State: r.State, PurgeUid: r.PurgeUID,
			ErrorCode: r.ErrorCode, ErrorReason: r.ErrorReason, UpdatedAt: r.UpdatedAt,
		})
		if err != nil {
			return fmt.Errorf("trash: insert %s: %w", r.UID, err)
		}
		if err := trashRowsAffected("insert", affected, 1); err != nil {
			return err
		}
		got, found, err := trashRecordFromTx(ctx, tx, r.UID)
		if err != nil {
			return fmt.Errorf("trash: read back inserted row %s: %w", r.UID, err)
		}
		if !found || got != r {
			return trashRecordConflict("insert", r.UID)
		}
		return nil
	})
}

// GetTrash loads one row. found=false answers a genuinely absent uid.
func (l *trashLedger) GetTrash(ctx context.Context, uid string) (TrashRecord, bool, error) {
	var r TrashRecord
	var found bool
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetTrash(ctx, uid)
		switch {
		case err == nil:
			r = trashRecordFromFields(row.Uid, row.FolderUid, row.RootID, row.Principal, row.OriginalRel,
				row.SlotName, row.SlotIno, row.ObjectName,
				row.ObjectDev, row.ObjectIno, row.ObjectMtimeNs, row.ObjectSize,
				row.DeletedAt, row.RetentionUntil, row.State, row.PurgeUid, row.ErrorCode, row.ErrorReason,
				row.UpdatedAt)
			found = true
			return nil
		case errors.Is(err, sql.ErrNoRows):
			return nil
		default:
			return fmt.Errorf("trash: load %s: %w", uid, err)
		}
	})
	return r, found, err
}

// ListTrashByState loads every row in the requested state (uid order — a
// stable order the recovery and purge passes rely on). Production callers
// request one state at a time, so the query binds a scalar rather than a slice.
func (l *trashLedger) ListTrashByState(ctx context.Context, states ...string) ([]TrashRecord, error) {
	if len(states) == 0 {
		return nil, errs.E(errs.CodeInternal, "trash: list requires at least one state")
	}
	if len(states) != 1 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"trash: the sqlc state lookup accepts one state per call", "field", "states")
	}
	var out []TrashRecord
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListTrashByState(ctx, states[0])
		if err != nil {
			return fmt.Errorf("trash: list by state %s: %w", states[0], err)
		}
		for _, row := range rows {
			out = append(out, trashRecordFromFields(row.Uid, row.FolderUid, row.RootID, row.Principal, row.OriginalRel,
				row.SlotName, row.SlotIno, row.ObjectName,
				row.ObjectDev, row.ObjectIno, row.ObjectMtimeNs, row.ObjectSize,
				row.DeletedAt, row.RetentionUntil, row.State, row.PurgeUid, row.ErrorCode, row.ErrorReason,
				row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// ListTrashByPath loads every row recorded for one (folder, root, path)
// triple — the adoption probe of a re-submitted trash request (origin 锚
// (root_id, original_rel) 是寻址的一半,folder 策略键是另一半)。
func (l *trashLedger) ListTrashByPath(ctx context.Context, folderUID, rootID, rel string) ([]TrashRecord, error) {
	var out []TrashRecord
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListTrashByPath(ctx, opdb.ListTrashByPathParams{
			FolderUid: folderUID, RootID: rootID, OriginalRel: rel,
		})
		if err != nil {
			return fmt.Errorf("trash: list by path: %w", err)
		}
		for _, row := range rows {
			out = append(out, trashRecordFromFields(row.Uid, row.FolderUid, row.RootID, row.Principal, row.OriginalRel,
				row.SlotName, row.SlotIno, row.ObjectName,
				row.ObjectDev, row.ObjectIno, row.ObjectMtimeNs, row.ObjectSize,
				row.DeletedAt, row.RetentionUntil, row.State, row.PurgeUid, row.ErrorCode, row.ErrorReason,
				row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// ListTrashByUIDs loads the named rows (uid order). Absent uids are simply
// not returned — the purge drift gate treats a missing uid as drift.
func (l *trashLedger) ListTrashByUIDs(ctx context.Context, uids []string) ([]TrashRecord, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	// Local exception: the purge operation re-reads its exact, confirmed UID
	// set in one SQLite statement so every row is observed from one snapshot.
	// sqlc/SQLite do not bind a Go slice to one IN parameter, and splitting the
	// frozen set across statements would weaken that snapshot; values remain
	// bound parameters, never interpolated SQL. Very large sets can still hit
	// the SQLite bind-variable limit, in which case this read fails closed.
	ph := strings.TrimSuffix(strings.Repeat("?,", len(uids)), ",")
	args := make([]any, len(uids))
	for i, u := range uids {
		args[i] = u
	}
	var out []TrashRecord
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx, selectTrash+` WHERE uid IN (`+ph+`) ORDER BY uid`, args...)
		if err != nil {
			return fmt.Errorf("trash: list by uids: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanTrash(rows)
			if err != nil {
				return fmt.Errorf("trash: scan row: %w", err)
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ListTrashSlots returns every slot name ever recorded (the orphan scan's
// ledger side).
func (l *trashLedger) ListTrashSlots(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListTrashSlots(ctx)
		if err != nil {
			return fmt.Errorf("trash: list slots: %w", err)
		}
		for _, name := range rows {
			out[name] = true
		}
		return nil
	})
	return out, err
}

// TrashCAS moves one row from one of fromStates to `to`, recording an
// optional purge uid and verdict code/reason. won=false reports a row that
// moved concurrently (the first committed transition wins; callers never
// overwrite — persistence.md §3). Code/reason are recorded only when the
// row carries none yet (append-only facts: a transition never erases a
// proven verdict — architecture.md §9).
func (l *trashLedger) TrashCAS(ctx context.Context, uid string, fromStates []string, to, purgeUID, code, reason string) (bool, error) {
	if len(fromStates) == 0 {
		return false, errs.E(errs.CodeInternal, "trash: CAS requires at least one from-state")
	}
	now := jsonx.FormatTime(time.Now())
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, found, err := trashRecordFromTx(ctx, tx, uid)
		if err != nil {
			return fmt.Errorf("trash: read before cas %s: %w", uid, err)
		}
		if !found {
			return nil
		}
		fromStateMatches := false
		for _, state := range fromStates {
			if state == before.State {
				fromStateMatches = true
				break
			}
		}
		if !fromStateMatches {
			return nil
		}
		queries := opdb.New(tx)
		n, err := queries.TrashCAS(ctx, opdb.TrashCASParams{
			ToState: to, PurgeUid: purgeUID, ErrorCode: code, ErrorReason: reason,
			UpdatedAt: now, Uid: uid, FromState: before.State,
		})
		if err != nil {
			return fmt.Errorf("trash: cas %s: %w", uid, err)
		}
		if n == 0 {
			after, exists, err := trashRecordFromTx(ctx, tx, uid)
			if err != nil {
				return fmt.Errorf("trash: read after lost cas %s: %w", uid, err)
			}
			if !exists || after.State != before.State {
				return nil
			}
			return trashRecordConflict("cas zero-row", uid)
		}
		if err := trashRowsAffected("cas", n, 1); err != nil {
			return err
		}
		expected := before
		expected.State = to
		if purgeUID != "" {
			expected.PurgeUID = purgeUID
		}
		if before.ErrorCode == "" {
			expected.ErrorCode = code
			expected.ErrorReason = reason
		}
		expected.UpdatedAt = now
		after, exists, err := trashRecordFromTx(ctx, tx, uid)
		if err != nil {
			return fmt.Errorf("trash: read back cas %s: %w", uid, err)
		}
		if !exists || after != expected {
			return trashRecordConflict("cas", uid)
		}
		won = true
		return nil
	})
	return won, err
}

// AnnotateTrash records a verdict on a non-terminal row without moving its
// state (the PERMISSION_DENIED refusal shape: 恢复续做未获准, 原因持久可
// 追溯). Terminal rows are immutable.
func (l *trashLedger) AnnotateTrash(ctx context.Context, uid, code, reason string) (bool, error) {
	if code == "" {
		return false, errs.E(errs.CodeInternal, "trash: annotate requires a code")
	}
	now := jsonx.FormatTime(time.Now())
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		before, found, err := trashRecordFromTx(ctx, tx, uid)
		if err != nil {
			return fmt.Errorf("trash: read before annotate %s: %w", uid, err)
		}
		if !found {
			return nil
		}
		switch before.State {
		case TrashRestored, TrashPurged, TrashAbandoned:
			return nil
		}
		n, err := opdb.New(tx).AnnotateTrash(ctx, opdb.AnnotateTrashParams{
			ErrorCode: code, ErrorReason: reason, UpdatedAt: now, Uid: uid,
		})
		if err != nil {
			return fmt.Errorf("trash: annotate %s: %w", uid, err)
		}
		if n == 0 {
			after, exists, err := trashRecordFromTx(ctx, tx, uid)
			if err != nil {
				return fmt.Errorf("trash: read after lost annotate %s: %w", uid, err)
			}
			if !exists || after.State == TrashRestored || after.State == TrashPurged || after.State == TrashAbandoned {
				return nil
			}
			return trashRecordConflict("annotate zero-row", uid)
		}
		if err := trashRowsAffected("annotate", n, 1); err != nil {
			return err
		}
		expected := before
		if before.ErrorCode == "" {
			expected.ErrorCode = code
			expected.ErrorReason = reason
		}
		expected.UpdatedAt = now
		after, exists, err := trashRecordFromTx(ctx, tx, uid)
		if err != nil {
			return fmt.Errorf("trash: read back annotate %s: %w", uid, err)
		}
		if !exists || after != expected {
			return trashRecordConflict("annotate", uid)
		}
		won = true
		return nil
	})
	return won, err
}
