//go:build linux

package files

// dupefind_ledger.go — 重复文件查找结果的持久面(v085 两张表,naslo-z5cpk)。
//
// 写纪律与 trash_ledger.go 同族(docs/lessons/persistence.md §2/§3):写事务
// 只含 SQL;插入不用 ON CONFLICT 吞冲突——组/成员身份都是新鲜铸造,
// (scan_uid, seq) 唯一占用被撞即不变量破坏,以错误呈现;时间列定宽
// jsonx UTC。
//
// 保留期(naslo-zplfk 裁决):同 subject 新 submit 在受理事务内清扫其
// 终态旧结果 + 老龄兜底(sweepAged);不引入后台 GC 作业。在途
// (queued/running/interrupted)扫描的行不清扫——占用纪律:结果不明保留
// 占用,它自己的 resume 腿(clearScan)在 handler 重入时清自己的行。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// DupefindGroupRecord is one dupefind_groups row (a duplicate-content group
// of one finished scan): the group key IS the content digest, members are
// addressed by (rootID, relPath).
type DupefindGroupRecord struct {
	UID         string
	ScanUID     string
	Seq         int64
	Digest      string
	Size        int64
	Count       int64
	WastedBytes int64
	KeepSeq     int64
	CreatedAt   string
}

// DupefindMemberRecord is one dupefind_members row: one member file's
// addressing and its scan-time observed facts (mtimeNs feeds the keepSeq
// suggestion; the report is a scan-time observation, not a frozen world).
type DupefindMemberRecord struct {
	ScanUID  string
	GroupSeq int64
	Seq      int64
	RootID   string
	RelPath  string
	Size     int64
	MtimeNs  int64
	Ino      int64
}

// dupefindLedger is the durable face of dupefind_groups / dupefind_members.
type dupefindLedger struct {
	db writeFace
}

func newDupefindLedger(db writeFace) *dupefindLedger {
	return &dupefindLedger{db: db}
}

// insertGroup persists one completed group with its members in ONE
// transaction (增量落库:大扫描随组完成落库,不留全内存组集). Rows are
// fresh-minted per scan (the handler clears its own rows before rescanning),
// so a UNIQUE hit is an invariant break, never a swallowed conflict.
func (l *dupefindLedger) insertGroup(ctx context.Context, g DupefindGroupRecord, members []DupefindMemberRecord) error {
	if g.Count != int64(len(members)) {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("dupefind: group %s declares %d members, carries %d rows", g.UID, g.Count, len(members)))
	}
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.InsertDupefindGroup(ctx, opdb.InsertDupefindGroupParams{
			Uid: g.UID, ScanUid: g.ScanUID, Seq: g.Seq, Digest: g.Digest,
			Size: g.Size, Count: g.Count, WastedBytes: g.WastedBytes,
			KeepSeq: g.KeepSeq, CreatedAt: g.CreatedAt,
		})
		if err != nil {
			return fmt.Errorf("dupefind: insert group: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("dupefind: insert group affected %d row(s), expected 1", n))
		}
		for _, m := range members {
			mn, err := q.InsertDupefindMember(ctx, opdb.InsertDupefindMemberParams{
				ScanUid: m.ScanUID, GroupSeq: m.GroupSeq, Seq: m.Seq,
				RootID: m.RootID, RelPath: m.RelPath,
				Size: m.Size, MtimeNs: m.MtimeNs, Ino: m.Ino,
			})
			if err != nil {
				return fmt.Errorf("dupefind: insert member %s/%s: %w", m.RootID, m.RelPath, err)
			}
			if mn != 1 {
				return errs.E(errs.CodeVersionConflict,
					fmt.Sprintf("dupefind: insert member %s/%s affected %d row(s), expected 1", m.RootID, m.RelPath, mn))
			}
		}
		return nil
	})
}

// sweepSubject deletes every TERMINAL scan's result rows of one subject
// (the submit-transaction retention leg). Queued/running/interrupted scans
// keep their rows (占用纪律); the target fence serializes non-terminal scans
// of this kind, so a racing sweep cannot touch the scan being submitted.
func (l *dupefindLedger) sweepSubject(ctx context.Context, subject string) error {
	if subject == "" {
		return errs.E(errs.CodeInternal, "dupefind: sweep requires a subject")
	}
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		uids, err := opdb.New(tx).DeleteDupefindSubjectScanUIDs(ctx, subject)
		if err != nil {
			return fmt.Errorf("dupefind: list subject scan uids: %w", err)
		}
		return deleteDupefindScanRowsTx(ctx, tx, uids)
	})
}

// sweepAged is the age-based fallback leg (same submit transaction): result
// rows of terminal scans whose finished_at predates the retention horizon
// go, regardless of subject.
func (l *dupefindLedger) sweepAged(ctx context.Context, before string) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		uids, err := opdb.New(tx).DeleteDupefindAgedScanUIDs(ctx, sql.NullString{String: before, Valid: true})
		if err != nil {
			return fmt.Errorf("dupefind: list aged scan uids: %w", err)
		}
		return deleteDupefindScanRowsTx(ctx, tx, uids)
	})
}

// clearScan deletes one scan's own result rows (the RecoveryResume re-entry
// leg: the handler clears its previous pass before rescanning, making the
// re-run idempotent against the (scan_uid, seq) UNIQUE occupancy).
func (l *dupefindLedger) clearScan(ctx context.Context, scanUID string) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		return deleteDupefindScanRowsTx(ctx, tx, []string{scanUID})
	})
}

func deleteDupefindScanRowsTx(ctx context.Context, tx *sql.Tx, scanUIDs []string) error {
	q := opdb.New(tx)
	for _, uid := range scanUIDs {
		if uid == "" {
			continue
		}
		if _, err := q.DeleteDupefindScanResults(ctx, uid); err != nil {
			return fmt.Errorf("dupefind: sweep groups of %s: %w", uid, err)
		}
		if _, err := q.DeleteDupefindScanMembers(ctx, uid); err != nil {
			return fmt.Errorf("dupefind: sweep members of %s: %w", uid, err)
		}
	}
	return nil
}

// groupCount is the test/counting probe: how many groups a scan has on file.
func (l *dupefindLedger) groupCount(ctx context.Context, scanUID string) (int64, error) {
	var n int64
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		n, err = opdb.New(sqlite.ReadOnly{Querier: q}).CountDupefindGroupsOfScan(ctx, scanUID)
		return err
	})
	return n, err
}

// listGroups pages one scan's groups by (scan_uid, seq) keyset, seq
// ascending (the completion order the handler assigned). hasMore = a
// (limit+1)-th row exists.
func (l *dupefindLedger) listGroups(ctx context.Context, scanUID string, afterSeq, limit int64) ([]DupefindGroupRecord, bool, error) {
	var rows []opdb.DupefindGroup
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListDupefindGroupsOfScan(ctx,
			opdb.ListDupefindGroupsOfScanParams{ScanUid: scanUID, AfterSeq: afterSeq, Limit: limit + 1})
		return err
	})
	if err != nil {
		return nil, false, err
	}
	hasMore := int64(len(rows)) > limit
	if hasMore {
		rows = rows[:limit]
	}
	out := make([]DupefindGroupRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, DupefindGroupRecord{
			UID: r.Uid, ScanUID: r.ScanUid, Seq: r.Seq, Digest: r.Digest,
			Size: r.Size, Count: r.Count, WastedBytes: r.WastedBytes,
			KeepSeq: r.KeepSeq, CreatedAt: r.CreatedAt,
		})
	}
	return out, hasMore, nil
}

// listMembers pages one group's members by (scan_uid, group_seq, seq)
// keyset, seq ascending (the (root_id, rel_path) stable order the handler
// assigned).
func (l *dupefindLedger) listMembers(ctx context.Context, scanUID string, groupSeq, afterSeq, limit int64) ([]DupefindMemberRecord, bool, error) {
	var rows []opdb.DupefindMember
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListDupefindMembersOfGroup(ctx,
			opdb.ListDupefindMembersOfGroupParams{
				ScanUid: scanUID, GroupSeq: groupSeq, AfterSeq: afterSeq, Limit: limit + 1,
			})
		return err
	})
	if err != nil {
		return nil, false, err
	}
	hasMore := int64(len(rows)) > limit
	if hasMore {
		rows = rows[:limit]
	}
	out := make([]DupefindMemberRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, DupefindMemberRecord{
			ScanUID: r.ScanUid, GroupSeq: r.GroupSeq, Seq: r.Seq,
			RootID: r.RootID, RelPath: r.RelPath,
			Size: r.Size, MtimeNs: r.MtimeNs, Ino: r.Ino,
		})
	}
	return out, hasMore, nil
}

// dupefindScanVisible is the read-face ownership gate (naslo-gzhd 同词形):
// unknown uid / non-dupefind kind / foreign subject (non-admin) all answer
// the ONE typed NOT_FOUND — no second answer shape to enumerate against.
func (s *Service) dupefindScanVisible(ctx context.Context, principal string, admin bool, scanUID string) error {
	var subject, kind string
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOperationByID(ctx, scanUID)
		if err != nil {
			return err
		}
		subject, kind = row.Subject, row.Kind
		return nil
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil || kind != KindDupefindScan || (!admin && subject != principal) {
		return errs.E(errs.CodeNotFound, "files: dupefind scan is not addressable")
	}
	return nil
}
