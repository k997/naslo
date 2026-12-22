package protection

// points.go — recovery_points 账本(naslo-lrj.2)。
//
// 账本纪律:recovery_points 只增不删。一行 = 一个被验收接纳的恢复点;
// 行没有 DELETE 路径——被清理、被外部丢失都只是轴上的新事实:
//
//   - state       ACTIVE|REMOVED      产品生命周期(REMOVED = GC 证实
//                 已不在仓库;账本行本身保留,只增不删);
//   - accessibility PRESENT|MISSING   最近一次仓库重列的观察事实(外部
//                 消失记 MISSING 而不记 REMOVED:REMOVED 是"我们按确认
//                 范围清理"的决定事实,不是观察事实);
//   - integrity   HEALTHY|DAMAGED     仓库校验面(lrj.3 接线)回填的
//                 深度事实;受损点不充数不成为删除候选(§8.1);
//   - verification MANIFEST_DIGEST    验收证明等级:清单重推导 + digest
//                 锚定(§8.1 成功以数据读回复核为准)。账本只收验收过的点,
//                 插入即锚定。
//
// 四轴都是普通列(票面),CHECK 钉死词汇;终态(REMOVED)行的写路径由
// CAS(state='ACTIVE')结构性封死。空闲观察不打自动补写——没有证据
// 不改轴,轴上的每个词都对应一次真实观察。

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Recovery point vocabulary (DDL CHECKs pin the same words).
const (
	PointStateActive          = "ACTIVE"
	PointStateRemoved         = "REMOVED"
	PointAccessibilityPresent = "PRESENT"
	PointAccessibilityMissing = "MISSING"
	PointIntegrityHealthy     = "HEALTHY"
	PointIntegrityDamaged     = "DAMAGED"
	PointVerificationManifest = "MANIFEST_DIGEST"
)

// MaxReceiptJSON bounds the stored capture-receipt document: it is one
// engine summary, never a log.
const MaxReceiptJSON = 65536

// RecoveryPoint is one recovery_points ledger row: an accepted, anchored
// recovery point of one task.
type RecoveryPoint struct {
	UID            string // bpt-… (derived from RunKey)
	TaskUID        string
	RunKey         string
	Slot           string // '' = manual run
	Tag            string // naslo:point:<uid> — the engine-side re-read name
	SnapshotID     string // full 64-hex engine snapshot id
	ManifestRoot   string // the capture root the manifest derives over
	ManifestDigest string // 64-hex acceptance anchor
	ReceiptJSON    string // capture summary facts (verbatim, canonical JSON)
	State          string
	Accessibility  string
	Integrity      string
	Verification   string
	Revision       int64
	CapturedAt     string
	UpdatedAt      string
}

// AcceptedPoint is the acceptance input of RecordAccepted — every field is
// a read-back-proven fact (the handler assembles it from the engine's own
// re-observation, never from a quiet receipt).
type AcceptedPoint struct {
	TaskUID        string
	RunKey         string
	Slot           string
	SnapshotID     string
	ManifestRoot   string
	ManifestDigest string
	ReceiptJSON    string
	CapturedAt     time.Time
}

// RecordAccepted inserts one accepted recovery point. The UNIQUE(run_key)
// constraint is the adopt race's referee: a concurrent acceptance of the
// same run lands CodeAlreadyExists and the loser re-reads the winner's row.
func RecordAccepted(ctx context.Context, db *sqlite.DB, in AcceptedPoint) (RecoveryPoint, error) {
	if !taskUIDWellFormed(in.TaskUID) {
		return RecoveryPoint{}, errs.E(errs.CodeSchemaInvalid, "recovery point requires a well-formed task uid", "taskUid", in.TaskUID)
	}
	if in.RunKey == "" || len(in.RunKey) > 512 {
		return RecoveryPoint{}, errs.E(errs.CodeSchemaInvalid, "recovery point requires a run key")
	}
	uid := PointUIDFor(in.RunKey)
	point := RecoveryPoint{
		UID:            uid,
		TaskUID:        in.TaskUID,
		RunKey:         in.RunKey,
		Slot:           in.Slot,
		Tag:            TagFor(uid),
		SnapshotID:     in.SnapshotID,
		ManifestRoot:   in.ManifestRoot,
		ManifestDigest: in.ManifestDigest,
		ReceiptJSON:    in.ReceiptJSON,
		State:          PointStateActive,
		Accessibility:  PointAccessibilityPresent,
		Integrity:      PointIntegrityHealthy,
		Verification:   PointVerificationManifest,
		Revision:       1,
		CapturedAt:     jsonx.FormatTime(in.CapturedAt),
	}
	point.UpdatedAt = point.CapturedAt
	if !pointUIDWellFormed(uid) || len(in.SnapshotID) != 64 || len(in.ManifestDigest) != 64 {
		return RecoveryPoint{}, errs.E(errs.CodeSchemaInvalid,
			"recovery point identity facts are malformed (snapshot id and manifest digest must be 64-hex)")
	}
	if in.ReceiptJSON == "" || len(in.ReceiptJSON) > MaxReceiptJSON {
		return RecoveryPoint{}, errs.E(errs.CodeSchemaInvalid, "recovery point requires the capture receipt facts")
	}
	if in.Slot != "" && !slotIsWellFormed(in.Slot) {
		return RecoveryPoint{}, errs.E(errs.CodeSchemaInvalid, "recovery point slot is malformed", "slot", in.Slot)
	}
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		expected := point
		n, err := opdb.New(tx).InsertRecoveryPoint(ctx, opdb.InsertRecoveryPointParams{
			Uid: point.UID, TaskUid: point.TaskUID, RunKey: point.RunKey, Slot: point.Slot,
			Tag: point.Tag, SnapshotID: point.SnapshotID, ManifestRoot: point.ManifestRoot,
			ManifestDigest: point.ManifestDigest, ReceiptJson: point.ReceiptJSON,
			State: point.State, Accessibility: point.Accessibility, Integrity: point.Integrity,
			Verification: point.Verification, CapturedAt: point.CapturedAt, UpdatedAt: point.UpdatedAt,
		})
		if err != nil {
			return sqlite.MapUnique(err, "recovery point already accepted for run key "+in.RunKey)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: recovery point insert affected rows != 1")
		}
		// 写后必观察: re-read the persisted row in the same transaction.
		stored, err := opdb.New(tx).GetRecoveryPointByUID(ctx, point.UID)
		if err != nil {
			return err
		}
		point = recoveryPointFromValues(stored.Uid, stored.TaskUid, stored.RunKey, stored.Slot,
			stored.Tag, stored.SnapshotID, stored.ManifestRoot, stored.ManifestDigest,
			stored.ReceiptJson, stored.State, stored.Accessibility, stored.Integrity,
			stored.Verification, stored.Revision, stored.CapturedAt, stored.UpdatedAt)
		if point != expected {
			return errs.E(errs.CodeInternal,
				"protection: recovery point insert read-back disagrees with accepted values; refusing",
				"uid", point.UID)
		}
		return nil
	})
	if err != nil {
		return RecoveryPoint{}, err
	}
	return point, nil
}

// PointByRunKey loads the ledger row of one run (the adopt/resume tree's
// leg-one read). found=false is an ordinary outcome, not an error.
func PointByRunKey(ctx context.Context, db *sqlite.DB, runKey string) (point RecoveryPoint, found bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetRecoveryPointByRunKey(ctx, runKey)
		if err != nil {
			return err
		}
		point = recoveryPointFromValues(row.Uid, row.TaskUid, row.RunKey, row.Slot, row.Tag,
			row.SnapshotID, row.ManifestRoot, row.ManifestDigest, row.ReceiptJson, row.State,
			row.Accessibility, row.Integrity, row.Verification, row.Revision, row.CapturedAt, row.UpdatedAt)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return RecoveryPoint{}, false, nil
	}
	if err != nil {
		return RecoveryPoint{}, false, err
	}
	return point, true, nil
}

// PointsByTask returns one task's ledger rows, oldest capture first (the
// retention floor reads the tail).
func PointsByTask(ctx context.Context, db *sqlite.DB, taskUID string) ([]RecoveryPoint, error) {
	var out []RecoveryPoint
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListRecoveryPointsByTask(ctx, taskUID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, recoveryPointFromValues(row.Uid, row.TaskUid, row.RunKey,
				row.Slot, row.Tag, row.SnapshotID, row.ManifestRoot, row.ManifestDigest,
				row.ReceiptJson, row.State, row.Accessibility, row.Integrity, row.Verification,
				row.Revision, row.CapturedAt, row.UpdatedAt))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// MarkRemoved records the GC's proven removal for one task's snapshot ids:
// state ACTIVE→REMOVED and accessibility PRESENT→MISSING in one CAS per
// id. Returns the number of rows actually transitioned; 0 for an id means
// it was already removed or is unknown to the ledger (an idempotent
// replay of the same proof, never folded silently — the count travels).
func MarkRemoved(ctx context.Context, db *sqlite.DB, taskUID string, snapshotIDs []string) (int, error) {
	changed := 0
	now := jsonx.FormatTime(time.Now())
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		for _, id := range snapshotIDs {
			n, err := queries.MarkRecoveryPointsRemoved(ctx, opdb.MarkRecoveryPointsRemovedParams{
				State: PointStateRemoved, Accessibility: PointAccessibilityMissing,
				UpdatedAt: now, TaskUid: taskUID, SnapshotID: id, FromState: PointStateActive,
			})
			if err != nil {
				return err
			}
			if n > 1 {
				return errs.E(errs.CodeInternal,
					"protection: recovery point removal affected more than one row",
					"taskUid", taskUID, "snapshotId", id, "rows", strconv.FormatInt(n, 10))
			}
			if n == 1 {
				stored, err := queries.ListRecoveryPointsByTaskSnapshot(ctx,
					opdb.ListRecoveryPointsByTaskSnapshotParams{TaskUid: taskUID, SnapshotID: id})
				if err != nil {
					return err
				}
				foundRemoved := false
				for _, row := range stored {
					if row.State == PointStateActive {
						return errs.E(errs.CodeInternal,
							"protection: recovery point removal read-back found an active matching row; refusing",
							"taskUid", taskUID, "snapshotId", id)
					}
					if row.State == PointStateRemoved && row.Accessibility == PointAccessibilityMissing {
						foundRemoved = true
					}
				}
				if !foundRemoved {
					return errs.E(errs.CodeInternal,
						"protection: recovery point removal read-back disagrees with the removal fact; refusing",
						"taskUid", taskUID, "snapshotId", id)
				}
			}
			changed += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// MarkIntegrity lands a repository-check fact on one point's integrity
// axis (lrj.3's check flow calls this; the GC's floor and candidate
// decisions consume the axis). Returns whether the axis moved.
func MarkIntegrity(ctx context.Context, db *sqlite.DB, taskUID, snapshotID, integrity string) (bool, error) {
	if integrity != PointIntegrityHealthy && integrity != PointIntegrityDamaged {
		return false, errs.E(errs.CodeSchemaInvalid, "integrity word is outside the ledger vocabulary", "integrity", integrity)
	}
	changed := false
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).MarkRecoveryPointIntegrity(ctx, opdb.MarkRecoveryPointIntegrityParams{
			Integrity: integrity, UpdatedAt: jsonx.FormatTime(time.Now()),
			TaskUid: taskUID, SnapshotID: snapshotID,
		})
		if err != nil {
			return err
		}
		if n > 1 {
			return errs.E(errs.CodeInternal,
				"protection: recovery point integrity update affected more than one row",
				"taskUid", taskUID, "snapshotId", snapshotID, "rows", strconv.FormatInt(n, 10))
		}
		changed = n == 1
		if changed {
			stored, err := opdb.New(tx).ListRecoveryPointsByTaskSnapshot(ctx,
				opdb.ListRecoveryPointsByTaskSnapshotParams{TaskUid: taskUID, SnapshotID: snapshotID})
			if err != nil {
				return err
			}
			if len(stored) == 0 {
				return errs.E(errs.CodeInternal,
					"protection: recovery point integrity read-back returned no matching rows; refusing",
					"taskUid", taskUID, "snapshotId", snapshotID)
			}
			for _, row := range stored {
				if row.Integrity == integrity {
					continue
				}
				return errs.E(errs.CodeInternal,
					"protection: recovery point integrity read-back disagrees with the observed fact; refusing",
					"taskUid", taskUID, "snapshotId", snapshotID, "integrity", integrity)
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// MarkMissing records a re-list observation proving the point's snapshot
// is gone from the repository WITHOUT this task's GC having removed it
// (external mutation). REMOVED is never implied: it stays a decision fact.
func MarkMissing(ctx context.Context, db *sqlite.DB, taskUID, snapshotID string) (bool, error) {
	changed := false
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).MarkRecoveryPointMissing(ctx, opdb.MarkRecoveryPointMissingParams{
			Accessibility: PointAccessibilityMissing, UpdatedAt: jsonx.FormatTime(time.Now()),
			TaskUid: taskUID, SnapshotID: snapshotID, FromAccessibility: PointAccessibilityPresent,
			State: PointStateActive,
		})
		if err != nil {
			return err
		}
		if n > 1 {
			return errs.E(errs.CodeInternal,
				"protection: recovery point missing update affected more than one row",
				"taskUid", taskUID, "snapshotId", snapshotID, "rows", strconv.FormatInt(n, 10))
		}
		changed = n == 1
		if changed {
			stored, err := opdb.New(tx).ListRecoveryPointsByTaskSnapshot(ctx,
				opdb.ListRecoveryPointsByTaskSnapshotParams{TaskUid: taskUID, SnapshotID: snapshotID})
			if err != nil {
				return err
			}
			foundMissing := false
			for _, row := range stored {
				if row.State == PointStateActive && row.Accessibility == PointAccessibilityPresent {
					return errs.E(errs.CodeInternal,
						"protection: recovery point missing read-back found an accessible matching row; refusing",
						"taskUid", taskUID, "snapshotId", snapshotID)
				}
				if row.State == PointStateActive && row.Accessibility == PointAccessibilityMissing {
					foundMissing = true
				}
			}
			if !foundMissing {
				return errs.E(errs.CodeInternal,
					"protection: recovery point missing read-back disagrees with the observation; refusing",
					"taskUid", taskUID, "snapshotId", snapshotID)
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

func recoveryPointFromValues(uid, taskUID, runKey, slot, tag, snapshotID, manifestRoot,
	manifestDigest, receiptJSON, state, accessibility, integrity, verification string,
	revision int64, capturedAt, updatedAt string) RecoveryPoint {
	return RecoveryPoint{
		UID: uid, TaskUID: taskUID, RunKey: runKey, Slot: slot, Tag: tag,
		SnapshotID: snapshotID, ManifestRoot: manifestRoot, ManifestDigest: manifestDigest,
		ReceiptJSON: receiptJSON, State: state, Accessibility: accessibility,
		Integrity: integrity, Verification: verification, Revision: revision,
		CapturedAt: capturedAt, UpdatedAt: updatedAt,
	}
}
