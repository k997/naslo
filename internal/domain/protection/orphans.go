package protection

// orphans.go — 未锚定引擎快照的登记面(naslo-qyrd6)。
//
// 缺陷:handleRun 的捕获腿成功(快照带 naslo:point:<uid> tag 落仓库)之后,
// 接纳读回(AcceptCapture)或账本落行(RecordAccepted)失败会把 operation
// 落 FAILED 终态;同 runKey 幂等重放返回失败不重驱,新 runKey 用新 tag。
// 快照因此留在仓库而 recovery_points 没有行:DecideGCCandidates 只对账本
// 行决策,PresentSnapshots 只用于冻结集过滤——孤儿快照永不进 forget 决策,
// 恢复 UI 也看不见(仓库空间无界泄漏 +「备份已落地但没人知道」)。
//
// 修复形状(与 protection_view_leases 同一先证后结算纪律,naslo-vk0m):
//
//	登记(OpenOrphanSnapshot)= 捕获证明 SnapshotID 之后、acceptance 之前
//	  先写一行 OPEN。它是事前证据而不是失败后的补写:此后任何失败腿
//	  (AcceptCapture 失败、receipt 组合失败、RecordAccepted 失败)以及
//	  SIGKILL 都留下机器可读的孤儿事实,消费方(保留清理的决策集、
//	  运维读面)可以按行提出清理候选。
//	结算(SettleOrphanSnapshot)= 事实落地后 CAS 从 OPEN 出发:
//	  ANCHORED      acceptance/落账成功,该快照已进 recovery_points;
//	  RECLAIMED     保留清理按确认范围 forget 并证实移除(引擎回执);
//	  PROVEN_ABSENT 引擎重列已证缺席(外部 disappeared / 已被清理)。
//
// 只有 OPEN 行进清理决策:ANCHORED 是账本的镜像(账本自己决策)、
// RECLAIMED/PROVEN_ABSENT 是已结算事实(留痕,不重放)。
//
// 三态纪律:结算写失败不翻转已观察到的引擎事实——行保持 OPEN,下一趟
// 重观察(幂等:对已证实缺席的快照再 forget 收敛到同一答案)。行无删路。
//
// 回收面:保留清理(KindBackupGC/GCResubmit)把 OPEN 孤儿并入决策集;
// retention 关闭的任务上 SubmitGC typed 拒绝,该形态由显式孤儿回收动词
// 覆盖(KindBackupOrphanReclaim,orphan_reclaim.go,naslo-vmbh1)——语义
// 窄:只处理 OPEN+账本无行的孤儿,绝不触碰账本已锚定快照。操作员读面
// (任务详情投影 OPEN 数量/发现时间/处置状态,读取复用恢复点授权链)是
// OrphanSnapshotsAuditByTask + backup 面的 GET .../orphans(naslo-y7nqz);
// 健康告警仍未决残余(naslo-vmbh1 notes 如实登记)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"sort"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Orphan snapshot row vocabulary (the DDL CHECK pins the same words).
const (
	// OrphanSnapshotOpen: the snapshot landed but no ledger row exists yet
	// (or the landing failed) — the cleanup candidate / re-observation entry.
	OrphanSnapshotOpen = "OPEN"
	// OrphanSnapshotAnchored: the ledger row landed; the snapshot is no
	// longer an orphan (this row is the settlement receipt).
	OrphanSnapshotAnchored = "ANCHORED"
	// OrphanSnapshotReclaimed: retention cleanup forgot it and the engine
	// receipt proved the removal.
	OrphanSnapshotReclaimed = "RECLAIMED"
	// OrphanSnapshotProvenAbsent: the engine's own re-list proved it absent
	// (external disappearance or an earlier cleanup).
	OrphanSnapshotProvenAbsent = "PROVEN_ABSENT"
)

// MaxOrphanSnapshotNote bounds the settle note (view lease 同一档位).
const MaxOrphanSnapshotNote = 512

// orphanSnapshotUIDPrefix/length pin the bos- identity shape (bvl-/bpt- 同族).
const (
	orphanSnapshotUIDPrefix   = "bos-"
	orphanSnapshotHexChars    = 24
	orphanSnapshotUIDLength   = len(orphanSnapshotUIDPrefix) + orphanSnapshotHexChars
	orphanSnapshotPrefixLen   = len(orphanSnapshotUIDPrefix)
	orphanSnapshotDerivDomain = "naslo:orphan-snapshot:v1:"
)

// OrphanSnapshot is one protection_orphan_snapshots row: the recoverable
// evidence of one engine snapshot that landed without (or before) its
// ledger row.
type OrphanSnapshot struct {
	UID          string
	TaskUID      string
	RunKey       string
	Slot         string
	Tag          string
	SnapshotID   string
	State        string
	OutcomeNote  string
	DiscoveredAt string
	SettledAt    string
}

// orphanSnapshotUIDFor derives the row uid from (run key, snapshot id): the
// same fact always converges on the same row (pure, one-way).
func orphanSnapshotUIDFor(runKey, snapshotID string) string {
	sum := sha256.Sum256([]byte(orphanSnapshotDerivDomain + runKey + "|" + snapshotID))
	return orphanSnapshotUIDPrefix + hex.EncodeToString(sum[:])[:orphanSnapshotHexChars]
}

// OpenOrphanSnapshot records the recoverable evidence of one landed engine
// snapshot (state OPEN). Called right after Capture proved the snapshot id
// and BEFORE acceptance — a failed acceptance/recording leg or a SIGKILL
// from here on leaves a machine-readable orphan instead of an unnamed leak.
//
// 同一 (runKey, snapshotId) 幂等收敛到同一行:重复登记(a resume 重观察
// 走到同一事实)返回既有行,不是错误;已结算的行原样返回(事实已定)。
func OpenOrphanSnapshot(ctx context.Context, db *sqlite.DB, taskUID, runKey, slot, tag, snapshotID string) (OrphanSnapshot, error) {
	if !taskUIDWellFormed(taskUID) {
		return OrphanSnapshot{}, errs.E(errs.CodeSchemaInvalid,
			"orphan snapshot requires a well-formed task uid", "taskUid", taskUID)
	}
	if runKey == "" || len(runKey) > 512 {
		return OrphanSnapshot{}, errs.E(errs.CodeSchemaInvalid, "orphan snapshot requires a run key")
	}
	if slot != "" && !slotIsWellFormed(slot) {
		return OrphanSnapshot{}, errs.E(errs.CodeSchemaInvalid, "orphan snapshot slot is malformed", "slot", slot)
	}
	const tagPrefix = "naslo:point:"
	if len(tag) <= len(tagPrefix) || len(tag) > 128 || tag[:len(tagPrefix)] != tagPrefix {
		return OrphanSnapshot{}, errs.E(errs.CodeSchemaInvalid,
			"orphan snapshot requires the point tag", "tag", tag)
	}
	if len(snapshotID) != 64 {
		return OrphanSnapshot{}, errs.E(errs.CodeSchemaInvalid,
			"orphan snapshot requires the full 64-hex engine snapshot id", "snapshotId", snapshotID)
	}
	row := OrphanSnapshot{
		UID:          orphanSnapshotUIDFor(runKey, snapshotID),
		TaskUID:      taskUID,
		RunKey:       runKey,
		Slot:         slot,
		Tag:          tag,
		SnapshotID:   snapshotID,
		State:        OrphanSnapshotOpen,
		DiscoveredAt: jsonx.FormatTime(time.Now()),
	}
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		expected := row
		n, err := opdb.New(tx).InsertOrphanSnapshot(ctx, opdb.InsertOrphanSnapshotParams{
			Uid: row.UID, TaskUid: row.TaskUID, RunKey: row.RunKey, Slot: row.Slot,
			Tag: row.Tag, SnapshotID: row.SnapshotID, DiscoveredAt: row.DiscoveredAt,
		})
		if err != nil {
			return sqlite.MapUnique(err, "orphan snapshot already recorded for this run key and snapshot id")
		}
		if n == 0 {
			return errs.E(errs.CodeInternal, "protection: orphan snapshot insert affected no rows")
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: orphan snapshot insert affected more than one row")
		}
		// 写后必观察: re-read the persisted row in the same transaction.
		stored, err := opdb.New(tx).GetOrphanSnapshotByUID(ctx, row.UID)
		if err != nil {
			return err
		}
		row = orphanSnapshotFromRow(stored)
		if row != expected {
			return errs.E(errs.CodeInternal,
				"protection: orphan snapshot insert read-back disagrees with the recorded values; refusing",
				"uid", row.UID)
		}
		return nil
	})
	if err != nil {
		if errs.Is(err, errs.CodeAlreadyExists) {
			// 幂等登记:同一事实已经记过。返回既有行(它可能是 OPEN,也
			// 可能已由另一次结算落词——调用方读 State 决定下一步)。
			existing, found, gerr := GetOrphanSnapshot(ctx, db, orphanSnapshotUIDFor(runKey, snapshotID))
			if gerr != nil {
				return OrphanSnapshot{}, gerr
			}
			if found {
				return existing, nil
			}
			return OrphanSnapshot{}, err
		}
		return OrphanSnapshot{}, err
	}
	return row, nil
}

// GetOrphanSnapshot loads one row by uid (found=false is an ordinary answer).
func GetOrphanSnapshot(ctx context.Context, db *sqlite.DB, uid string) (row OrphanSnapshot, found bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		stored, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOrphanSnapshotByUID(ctx, uid)
		if err != nil {
			return err
		}
		row = orphanSnapshotFromRow(stored)
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return OrphanSnapshot{}, false, nil
	}
	if err != nil {
		return OrphanSnapshot{}, false, err
	}
	return row, true, nil
}

// OrphanSnapshotsByTask returns one task's rows in the requested state
// (oldest first; the retention decision reads OPEN).
func OrphanSnapshotsByTask(ctx context.Context, db *sqlite.DB, taskUID, state string) ([]OrphanSnapshot, error) {
	var out []OrphanSnapshot
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListOrphanSnapshotsByTask(ctx,
			opdb.ListOrphanSnapshotsByTaskParams{TaskUid: taskUID, State: state})
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, orphanSnapshotFromRow(row))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OrphanSnapshotsAuditByTask returns one task's rows for the operator read
// face (naslo-y7nqz 任务详情投影段):OPEN rows are the live leak (the
// cleanup candidates), RECLAIMED/PROVEN_ABSENT rows are the settled audit
// history — 含终态全量更利于审计(裁决未禁止历史行,择一并写明)。
// ANCHORED rows are the ledger mirror — those snapshots ARE recovery points
// (visible on the points face), so an orphan face that listed them would
// report leaks the ledger already resolved; they never enter this answer.
// Oldest discovery first (discovered_at, uid).
func OrphanSnapshotsAuditByTask(ctx context.Context, db *sqlite.DB, taskUID string) ([]OrphanSnapshot, error) {
	var out []OrphanSnapshot
	for _, state := range []string{OrphanSnapshotOpen, OrphanSnapshotReclaimed, OrphanSnapshotProvenAbsent} {
		rows, err := OrphanSnapshotsByTask(ctx, db, taskUID, state)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DiscoveredAt != out[j].DiscoveredAt {
			return out[i].DiscoveredAt < out[j].DiscoveredAt
		}
		return out[i].UID < out[j].UID
	})
	return out, nil
}

// SettleOrphanSnapshot CAS-settles one OPEN row to ANCHORED / RECLAIMED /
// PROVEN_ABSENT with the observed outcome note (写后必观察: settled row
// re-read in the same transaction). won=false means another leg settled the
// row first — both legs observed the same world fact.
//
// OPEN is deliberately not an accepted settle target here (an unproven
// outcome leaves the row OPEN; there is nothing to write).
func SettleOrphanSnapshot(ctx context.Context, db *sqlite.DB, uid, state, note string) (won bool, err error) {
	switch state {
	case OrphanSnapshotAnchored, OrphanSnapshotReclaimed, OrphanSnapshotProvenAbsent:
	default:
		return false, errs.E(errs.CodeSchemaInvalid,
			"orphan snapshot settle vocabulary is ANCHORED/RECLAIMED/PROVEN_ABSENT only (unproven outcomes stay OPEN)",
			"state", state)
	}
	if len(note) > MaxOrphanSnapshotNote {
		return false, errs.E(errs.CodeSchemaInvalid, "orphan snapshot settle note exceeds the byte budget")
	}
	now := jsonx.FormatTime(time.Now())
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SettleOrphanSnapshot(ctx, opdb.SettleOrphanSnapshotParams{
			State: state, OutcomeNote: note, SettledAt: now, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n > 1 {
			return errs.E(errs.CodeInternal, "protection: orphan snapshot settle affected more than one row", "uid", uid)
		}
		if n == 0 {
			return nil // already settled (or unknown): first settle wins
		}
		stored, err := opdb.New(tx).GetOrphanSnapshotByUID(ctx, uid)
		if err != nil {
			return err
		}
		if stored.State != state || stored.OutcomeNote != note || stored.SettledAt != now {
			return errs.E(errs.CodeInternal,
				"protection: orphan snapshot settle read-back disagrees with the observed outcome; refusing", "uid", uid)
		}
		won = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return won, nil
}

// registerOrphanSnapshot is the capture-side registration leg: called right
// after Capture proved a snapshot id and BEFORE any further step of the run
// (an app composition failure, the acceptance read-back, the receipt, or a
// SIGKILL all leave the OPEN row behind). The registration write never
// fails the run: the ledger path is authoritative and the acceptance-
// failure leg retries the registration once before naming the snapshot id
// in the error. Failures are logged, not folded.
func (s *Service) registerOrphanSnapshot(ctx context.Context, taskUID, runKey, slot, tag, snapshotID string) {
	if _, err := OpenOrphanSnapshot(ctx, s.db, taskUID, runKey, slot, tag, snapshotID); err != nil {
		log.Printf("protection: orphan snapshot registration for run %s snapshot %s: %v", runKey, snapshotID, err)
	}
}

// settleAnchoredOrphan is the acceptance-success leg: the ledger row for
// this snapshot landed, so the orphan registration is settled ANCHORED.
// A settle failure never fails the run: the snapshot itself is anchored in
// the ledger and the OPEN row merely re-offers it to the cleanup decision
// (the decision subtracts ledger snapshot ids, so a stale OPEN row for an
// anchored snapshot cannot become a deletion candidate — but it is still
// reported, and the next settle converges). The failure is logged.
func (s *Service) settleAnchoredOrphan(ctx context.Context, taskUID, runKey, snapshotID string) {
	uid := orphanSnapshotUIDFor(runKey, snapshotID)
	won, err := SettleOrphanSnapshot(ctx, s.db, uid, OrphanSnapshotAnchored, "")
	switch {
	case err != nil:
		log.Printf("protection: orphan snapshot %s settle ANCHORED: %v (the ledger row is anchored; the OPEN registration stays for the next observation)", uid, err)
	case !won:
		// Already settled by a concurrent leg (or never registered): both
		// legs observed the same world fact.
	}
}

func orphanSnapshotFromRow(row opdb.ProtectionOrphanSnapshot) OrphanSnapshot {
	return OrphanSnapshot{
		UID: row.Uid, TaskUID: row.TaskUid, RunKey: row.RunKey, Slot: row.Slot,
		Tag: row.Tag, SnapshotID: row.SnapshotID, State: row.State,
		OutcomeNote: row.OutcomeNote, DiscoveredAt: row.DiscoveredAt, SettledAt: row.SettledAt,
	}
}
