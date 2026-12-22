package files

// 逐 item 证据台账(迁移 v011 的 file_op_items 表)。证据列每 item 一行:
// 状态 PENDING/STAGED/DEST_DURABLE/DELETE_PENDING/DONE/FAILED/UNRESOLVED,
// 路径 + inode 锚(dev/ino/mtime/size)+ digest + staged 位置 + 目的端身份
// 回执。崩溃恢复按列逐项判定(architecture.md §9 恢复表),终态行经
// UPDATE ... WHERE state=<from> 的 CAS + RowsAffected 两段式保持不可变
// (docs/lessons/persistence.md §3)。写事务只含 SQL:一切文件 I/O 在
// executor.go 事务外完成,这里只落事实。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Ledger is the durable face of the file_op_items evidence column.
type Ledger struct {
	db writeFace
}

func newLedger(db writeFace) *Ledger { return &Ledger{db: db} }

// ItemRecord is one evidence row (the domain shape of file_op_items).
type ItemRecord struct {
	BatchUID  string
	Seq       int
	OpKind    string
	Principal string
	SrcRel    string
	DstRel    string
	// SrcRootID/DstRootID 是本 item 的源/目标根(spc-* Storage 空间 UID,
	// naslo-oivm.3):受理时冻结,恢复沿证据行重解析根——绝不重推寻址。
	SrcRootID string
	DstRootID string
	State     string

	SrcIdentity    FileIdentity
	HasSrcIdentity bool

	Digest      string
	StagingDir  string
	StagingFile string

	DestIdentity    FileIdentity
	HasDestIdentity bool

	ErrorCode   string
	ErrorReason string
	UpdatedAt   string

	// BookedBytes 是本条落地写入向 USER 层台账结算的字节数(内存态,不
	// 持久化):文件腿 = 源文件尺寸;目录树腿 = 受理/暂存期遍历收集的整树
	// 内容尺寸(目录 inode 尺寸不是内容增长,拿它记账即永久欠账,
	// naslo-tijz)。仅本趟 pass 内落 DONE 的条目会携带它进记账腿。
	BookedBytes int64
}

// bookedBytes is the write-face usage this item books on DONE: the tree
// total when a tree leg recorded it, the source file's size otherwise.
func (it *ItemRecord) bookedBytes() int64 {
	if it.BookedBytes != 0 {
		return it.BookedBytes
	}
	return it.SrcIdentity.Size
}

func itemFromValues(batchUID string, seq int64, opKind, principal, srcRel, dstRel, srcRoot, dstRoot, state string,
	srcDev, srcIno, srcMtime, srcSize int64, digest, stagingDir, stagingFile string,
	destDev, destIno int64, errorCode, errorReason, updatedAt string) (ItemRecord, error) {
	if seq < 0 || int64(int(seq)) != seq {
		return ItemRecord{}, errs.E(errs.CodeInternal, "files: ledger item has an invalid sequence")
	}
	it := ItemRecord{
		BatchUID: batchUID, Seq: int(seq), OpKind: opKind, Principal: principal,
		SrcRel: srcRel, DstRel: dstRel, SrcRootID: srcRoot, DstRootID: dstRoot, State: state,
		SrcIdentity:    FileIdentity{Dev: srcDev, Ino: srcIno, MtimeNs: srcMtime, Size: srcSize},
		HasSrcIdentity: srcDev != 0 || srcIno != 0,
		Digest:         digest, StagingDir: stagingDir, StagingFile: stagingFile,
		DestIdentity: FileIdentity{Dev: destDev, Ino: destIno}, HasDestIdentity: destDev != 0 || destIno != 0,
		ErrorCode: errorCode, ErrorReason: errorReason, UpdatedAt: updatedAt,
	}
	return it, nil
}

func itemFromGetRow(row opdb.GetFileOpItemRow) (ItemRecord, error) {
	return itemFromValues(row.BatchUid, row.Seq, row.OpKind, row.Principal, row.SrcRel, row.DstRel,
		row.SrcRoot, row.DstRoot, row.State, row.SrcDev, row.SrcIno, row.SrcMtimeNs, row.SrcSize,
		row.Digest, row.StagingDir, row.StagingFile, row.DestDev, row.DestIno,
		row.ErrorCode, row.ErrorReason, row.UpdatedAt)
}

func getItemTx(ctx context.Context, q *opdb.Queries, batchUID string, seq int) (ItemRecord, error) {
	row, err := q.GetFileOpItem(ctx, opdb.GetFileOpItemParams{BatchUid: batchUID, Seq: int64(seq)})
	if errors.Is(err, sql.ErrNoRows) {
		return ItemRecord{}, errs.E(errs.CodeNotFound, "file operation item not found")
	}
	if err != nil {
		return ItemRecord{}, fmt.Errorf("files: load item %s/%d: %w", batchUID, seq, err)
	}
	return itemFromGetRow(row)
}

func sameItem(want, got ItemRecord) bool {
	return sameItemPlan(want, got) && want.State == got.State &&
		want.SrcIdentity.equal(got.SrcIdentity) && want.HasSrcIdentity == got.HasSrcIdentity && want.Digest == got.Digest &&
		want.StagingDir == got.StagingDir && want.StagingFile == got.StagingFile &&
		want.DestIdentity.Dev == got.DestIdentity.Dev && want.DestIdentity.Ino == got.DestIdentity.Ino &&
		want.HasDestIdentity == got.HasDestIdentity && want.ErrorCode == got.ErrorCode &&
		want.ErrorReason == got.ErrorReason && want.UpdatedAt == got.UpdatedAt
}

func sameItemPlan(want, got ItemRecord) bool {
	return want.BatchUID == got.BatchUID && want.Seq == got.Seq && want.OpKind == got.OpKind &&
		want.Principal == got.Principal && want.SrcRel == got.SrcRel && want.DstRel == got.DstRel &&
		want.SrcRootID == got.SrcRootID && want.DstRootID == got.DstRootID &&
		want.HasSrcIdentity == got.HasSrcIdentity &&
		want.SrcIdentity.equal(got.SrcIdentity)
}

// InsertItems persists the frozen plan: one evidence row per accepted item,
// state PENDING, source anchor recorded at acceptance. INSERT ... ON CONFLICT
// DO NOTHING makes a replayed submission (same idempotency key → deterministic
// batch uid) a no-op (persistence.md §3 幂等插入).
func (l *Ledger) InsertItems(ctx context.Context, batchUID string, items []ItemRecord) error {
	if batchUID == "" {
		return errs.E(errs.CodeInternal, "files: ledger insert requires a batch uid")
	}
	for i := range items {
		it := &items[i]
		it.BatchUID = batchUID
		it.Seq = i
		it.UpdatedAt = jsonx.FormatTime(time.Now())
	}
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		for _, it := range items {
			if !validKind(it.OpKind) {
				return errs.E(errs.CodeSchemaInvalid, "files: item operation kind "+it.OpKind+" is not a batch kind")
			}
			if it.SrcRel == "" {
				return errs.E(errs.CodeSchemaInvalid, "files: item requires a source path")
			}
			if it.OpKind == KindDelete != (it.DstRel == "") {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("files: item %s: delete takes no destination, copy/move require one", it.SrcRel))
			}
			n, err := queries.InsertFileOpItem(ctx, opdb.InsertFileOpItemParams{
				BatchUid: it.BatchUID, Seq: int64(it.Seq), OpKind: it.OpKind, Principal: it.Principal,
				SrcRel: it.SrcRel, DstRel: it.DstRel, SrcRoot: it.SrcRootID, DstRoot: it.DstRootID,
				State: it.State, SrcDev: it.SrcIdentity.Dev, SrcIno: it.SrcIdentity.Ino,
				SrcMtimeNs: it.SrcIdentity.MtimeNs, SrcSize: it.SrcIdentity.Size, Digest: it.Digest,
				StagingDir: it.StagingDir, StagingFile: it.StagingFile,
				DestDev: it.DestIdentity.Dev, DestIno: it.DestIdentity.Ino,
				ErrorCode: it.ErrorCode, ErrorReason: it.ErrorReason, UpdatedAt: it.UpdatedAt,
			})
			if err != nil {
				return fmt.Errorf("files: insert item %s/%d: %w", batchUID, it.Seq, err)
			}
			if n != 0 && n != 1 {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("files: insert item %s/%d affected %d rows, want 0 or 1", batchUID, it.Seq, n))
			}
			persisted, err := getItemTx(ctx, queries, batchUID, it.Seq)
			if err != nil {
				return fmt.Errorf("files: observe inserted item %s/%d: %w", batchUID, it.Seq, err)
			}
			if n == 1 {
				if !sameItem(it, persisted) {
					return errs.E(errs.CodeInternal,
						fmt.Sprintf("files: inserted item %s/%d did not persist the accepted values", batchUID, it.Seq))
				}
			} else if !sameItemPlan(it, persisted) {
				return errs.E(errs.CodeIdempotencyKeyReused,
					fmt.Sprintf("files: batch %s item %d conflicts with previously accepted evidence", batchUID, it.Seq),
					"batchUid", batchUID, "seq", fmt.Sprint(it.Seq))
			}
		}
		return nil
	})
}

// Items loads the evidence column of one batch in frozen order.
func (l *Ledger) Items(ctx context.Context, batchUID string) ([]ItemRecord, error) {
	var out []ItemRecord
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListFileOpItems(ctx, batchUID)
		if err != nil {
			return fmt.Errorf("files: load items: %w", err)
		}
		for _, row := range rows {
			it, err := itemFromValues(row.BatchUid, row.Seq, row.OpKind, row.Principal, row.SrcRel, row.DstRel,
				row.SrcRoot, row.DstRoot, row.State, row.SrcDev, row.SrcIno, row.SrcMtimeNs, row.SrcSize,
				row.Digest, row.StagingDir, row.StagingFile, row.DestDev, row.DestIno,
				row.ErrorCode, row.ErrorReason, row.UpdatedAt)
			if err != nil {
				return fmt.Errorf("files: scan item: %w", err)
			}
			out = append(out, it)
		}
		return nil
	})
	return out, err
}

// Evidence carries the durable receipt facts written on a state transition.
// Zero values mean "leave the column untouched" (the evidence columns are
// append-only facts: a transition records new receipts, never erases proven
// ones — 已发生的部分不清零, architecture.md §9).
type Evidence struct {
	Digest      string // staged content digest (64-char hex)
	StagingDir  string
	StagingFile string
	DestDev     int64
	DestIno     int64
}

// SettleItem CAS-moves one item from→to through the state machine, recording
// evidence and the typed code/reason. It reports won=false when the row moved
// concurrently (the first committed transition wins; callers never overwrite).
func (l *Ledger) SettleItem(ctx context.Context, batchUID string, seq int, from, to, code, reason string, ev Evidence) (bool, error) {
	if from == to {
		return false, errs.E(errs.CodeInternal, "files: settle from==to is a programming error")
	}
	if code != "" && to != StateFailed && to != StateUnresolved {
		return false, errs.E(errs.CodeInternal, "files: evidence codes belong to terminal verdicts")
	}
	now := jsonx.FormatTime(time.Now())
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		current, readErr := getItemTx(ctx, queries, batchUID, seq)
		exists := readErr == nil
		if readErr != nil && !errs.Is(readErr, errs.CodeNotFound) {
			return readErr
		}
		n, err := queries.SettleFileOpItemCAS(ctx, opdb.SettleFileOpItemCASParams{
			State: to, Digest: ev.Digest, StagingDir: ev.StagingDir, StagingFile: ev.StagingFile,
			DestDev: ev.DestDev, DestIno: ev.DestIno, ErrorCode: code, ErrorReason: reason,
			UpdatedAt: now, BatchUid: batchUID, Seq: int64(seq), FromState: from,
		})
		if err != nil {
			return fmt.Errorf("files: settle item %s/%d: %w", batchUID, seq, err)
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: settle item %s/%d affected %d rows, want at most 1", batchUID, seq, n))
		}
		if !exists {
			return errs.E(errs.CodeInternal, fmt.Sprintf("files: settled item %s/%d was absent before the CAS", batchUID, seq))
		}
		current.State = to
		if ev.Digest != "" {
			current.Digest = ev.Digest
		}
		if ev.StagingDir != "" {
			current.StagingDir = ev.StagingDir
		}
		if ev.StagingFile != "" {
			current.StagingFile = ev.StagingFile
		}
		if ev.DestDev != 0 {
			current.DestIdentity.Dev = ev.DestDev
			current.HasDestIdentity = current.DestIdentity.Dev != 0 || current.DestIdentity.Ino != 0
		}
		if ev.DestIno != 0 {
			current.DestIdentity.Ino = ev.DestIno
			current.HasDestIdentity = current.DestIdentity.Dev != 0 || current.DestIdentity.Ino != 0
		}
		if code != "" {
			current.ErrorCode = code
		}
		if reason != "" {
			current.ErrorReason = reason
		}
		current.UpdatedAt = now
		persisted, err := getItemTx(ctx, queries, batchUID, seq)
		if err != nil {
			return fmt.Errorf("files: observe settled item %s/%d: %w", batchUID, seq, err)
		}
		if !sameItem(current, persisted) {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: settled item %s/%d did not persist the accepted values", batchUID, seq))
		}
		won = true
		return nil
	})
	return won, err
}

// AnnotateItem records a verdict code+reason on a non-terminal item without
// moving its state (the authorization-refused shape: 恢复未获准, item 保持
// PENDING 且未决原因持久可追溯). Terminal rows are immutable.
func (l *Ledger) AnnotateItem(ctx context.Context, batchUID string, seq int, code, reason string) (bool, error) {
	if code == "" {
		return false, errs.E(errs.CodeInternal, "files: annotate requires a code")
	}
	now := jsonx.FormatTime(time.Now())
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		current, readErr := getItemTx(ctx, queries, batchUID, seq)
		exists := readErr == nil
		if readErr != nil && !errs.Is(readErr, errs.CodeNotFound) {
			return readErr
		}
		n, err := queries.AnnotateFileOpItemCAS(ctx, opdb.AnnotateFileOpItemCASParams{
			Code: code, Reason: reason, UpdatedAt: now, BatchUid: batchUID, Seq: int64(seq),
		})
		if err != nil {
			return fmt.Errorf("files: annotate item %s/%d: %w", batchUID, seq, err)
		}
		if n == 0 {
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: annotate item %s/%d affected %d rows, want at most 1", batchUID, seq, n))
		}
		if !exists {
			return errs.E(errs.CodeInternal, fmt.Sprintf("files: annotated item %s/%d was absent before the update", batchUID, seq))
		}
		if current.ErrorCode == "" {
			current.ErrorCode = code
			current.ErrorReason = reason
		}
		current.UpdatedAt = now
		persisted, err := getItemTx(ctx, queries, batchUID, seq)
		if err != nil {
			return fmt.Errorf("files: observe annotated item %s/%d: %w", batchUID, seq, err)
		}
		if !sameItem(current, persisted) {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: annotated item %s/%d did not persist the accepted values", batchUID, seq))
		}
		won = true
		return nil
	})
	return won, err
}

// DeleteUnownedBatch removes a batch's evidence rows ONLY if no operation
// claims the uid (submission rollback). A refused submission under a reused
// idempotency key (IDEMPOTENCY_KEY_REUSED) must NOT delete the rows: the
// batch uid is deterministic from the key, so the rows a rejected submission
// just (re-)wrote belong to the FIRST operation — evidence of live work.
// Deleting them would destroy the in-flight operation's durable evidence.
// When json1 is unavailable the sweep is skipped: orphan rows are pruned at
// boot, and the safe failure mode is leaving evidence in place.
func (l *Ledger) DeleteUnownedBatch(ctx context.Context, batchUID string) (int64, error) {
	var deleted int64
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		n, err := queries.DeleteUnownedFileOpItems(ctx, batchUID)
		if err != nil {
			if isJSONUnsupported(err) {
				return nil
			}
			return fmt.Errorf("files: delete unowned batch evidence: %w", err)
		}
		if n < 0 {
			return errs.E(errs.CodeInternal, "files: delete unowned batch evidence returned a negative row count")
		}
		remaining, err := queries.CountUnownedFileOpItems(ctx, batchUID)
		if err != nil {
			return fmt.Errorf("files: verify unowned batch evidence deletion: %w", err)
		}
		if remaining != 0 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: unowned batch %s still has %d evidence rows after deletion", batchUID, remaining))
		}
		deleted = n
		return nil
	})
	return deleted, err
}

// PruneOrphans deletes evidence rows that no operation references (the boot
// sweep of the Files ledger: Submit writes the ledger before the operation
// row, so a crash between the two leaves rows naming a batch uid that never
// became an operation). Evidence without an owning operation is garbage —
// there is no task to attribute it to.
func (l *Ledger) PruneOrphans(ctx context.Context) (int64, error) {
	var deleted int64
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		n, err := queries.PruneOrphanFileOpItems(ctx)
		if err != nil {
			if isJSONUnsupported(err) {
				return nil // json1 not compiled in: skip the sweep (best-effort GC)
			}
			return fmt.Errorf("files: prune orphan evidence: %w", err)
		}
		if n < 0 {
			return errs.E(errs.CodeInternal, "files: prune orphan evidence returned a negative row count")
		}
		remaining, err := queries.CountOrphanFileOpItems(ctx)
		if err != nil {
			return fmt.Errorf("files: verify orphan evidence deletion: %w", err)
		}
		if remaining != 0 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: %d orphan evidence rows remain after pruning", remaining))
		}
		deleted = n
		return nil
	})
	return deleted, err
}

// isJSONUnsupported recognizes the missing-json-extension driver error class
// — pinned to the json1 function family this package's queries actually
// use (json_extract in files_ledger.sql / trash SQL). A DIFFERENT missing
// function (schema drift, a typo'd query) must fail loudly, never be
// swallowed into "boot prune skipped" (naslo-dfyv).
func isJSONUnsupported(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "no such function: json_")
}

// BatchOperationStates loads the owning operation state of every files batch
// uid — the same params_json $.batchUid linkage the ownership guards
// (DeleteUnownedBatch / PruneOrphans) use, read once as a map for the boot
// staging sweep's directory cross-check (naslo-89kj). A batch uid maps to at
// most one operation by construction (random uids are unique; deterministic
// uids are 1:1 with the idempotency key's unique row); every matching row is
// returned anyway and the caller decides conservatively. When json1 is
// unavailable the map reads empty (nothing gets deleted on missing evidence
// — the PruneOrphans posture).
func (l *Ledger) BatchOperationStates(ctx context.Context) (map[string][]string, error) {
	out := make(map[string][]string)
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListFileBatchOperationStates(ctx)
		if err != nil {
			if isJSONUnsupported(err) {
				return nil // json1 not compiled in: no ownership evidence, keep everything
			}
			return fmt.Errorf("files: load batch operation states: %w", err)
		}
		for _, r := range rows {
			uid, ok := r.BatchUid.(string)
			if !ok || uid == "" {
				continue // not a textual batch uid: it can never name a batch staging dir
			}
			out[uid] = append(out[uid], r.State)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
