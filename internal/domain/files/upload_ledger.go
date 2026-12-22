//go:build linux

package files

// upload_ledger.go — 传输会话的持久面(迁移 v014 的三张表)。
//
// 写纪律(与 ledger.go 同族,docs/lessons/persistence.md §2/§3):
//   - 写事务只含 SQL:一切文件 I/O 在 upload_service.go 事务外完成;
//   - 状态迁移 = `UPDATE ... WHERE uid=? AND state IN (...)` 的 CAS +
//     RowsAffected 两段式(驱动级读失败上抛,0 行是冲突不是成功);
//   - 字节配额与预留/消耗/释放落在同一 Mutate:会话状态推进和配额账
//     变更原子可见(任务 §5);
//   - 时间列定宽 30 字符 jsonx UTC;
//   - chunk 插入不用 ON CONFLICT DO NOTHING:frontier 处出现既有行是
//     不变量破坏(行存在 ⟺ 已 ACK,而 ACK 必推进 frontier),唯一冲突
//     以 typed CHUNK_OFFSET_CONFLICT 呈现,不静默吞。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"

	sqlite3 "modernc.org/sqlite/lib"
)

// uploadLedger is the durable face of upload_sessions / upload_chunks /
// upload_quota_accounts.
type uploadLedger struct {
	db writeFace
}

func newUploadLedger(db writeFace) *uploadLedger { return &uploadLedger{db: db} }

func uploadSessionFromFields(uid, principal, rootID, destRel string, totalSize int64, digest, state string,
	frontier int64, stagingRel string, stagingDev, stagingIno, stagingBtime, reservedBytes, publishIntent int64,
	targetDev, targetIno int64, lastCode, lastReason string, revision int64, createdAt, updatedAt string) UploadSession {
	return UploadSession{
		UID: uid, Principal: principal, RootID: rootID, DestRel: destRel, TotalSize: totalSize,
		DeclaredDigest: digest, State: state, Frontier: frontier, StagingRel: stagingRel,
		StagingDev: stagingDev, StagingIno: stagingIno, StagingBtimeNs: stagingBtime,
		ReservedBytes:     reservedBytes,
		PublishIntent:     publishIntent != 0,
		TargetIdentity:    FileIdentity{Dev: targetDev, Ino: targetIno},
		HasTargetIdentity: targetDev != 0 || targetIno != 0,
		LastCode:          lastCode, LastReason: lastReason, Revision: revision,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
}

func loadSessionQuery(ctx context.Context, q *opdb.Queries, uid string) (UploadSession, bool, error) {
	row, err := q.UploadGetSession(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return UploadSession{}, false, nil
	}
	if err != nil {
		return UploadSession{}, false, err
	}
	return uploadSessionFromFields(row.Uid, row.Principal, row.RootID, row.DestRel, row.TotalSize,
		row.DeclaredDigest, row.State, row.NextOffset, row.StagingRel, row.StagingDev, row.StagingIno,
		row.StagingBtime, row.ReservedBytes, row.PublishIntent, row.TargetDev, row.TargetIno, row.LastCode,
		row.LastReason, row.Revision, row.CreatedAt, row.UpdatedAt), true, nil
}

type uploadQuotaState struct {
	Account   QuotaAccount
	UpdatedAt string
}

func quotaStateFromRow(row opdb.UploadQuotaAccount) uploadQuotaState {
	return uploadQuotaState{
		Account: QuotaAccount{Principal: row.Principal, CapacityBytes: row.CapacityBytes,
			UsedBytes: row.UsedBytes, ReservedBytes: row.ReservedBytes},
		UpdatedAt: row.UpdatedAt,
	}
}

func loadQuotaState(ctx context.Context, q *opdb.Queries, principal string) (uploadQuotaState, bool, error) {
	row, err := q.UploadGetQuotaAccount(ctx, principal)
	if errors.Is(err, sql.ErrNoRows) {
		return uploadQuotaState{}, false, nil
	}
	if err != nil {
		return uploadQuotaState{}, false, err
	}
	return quotaStateFromRow(row), true, nil
}

func requireUploadOneRow(n int64, operation string) error {
	if n != 1 {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("files: %s affected %d rows, want 1", operation, n))
	}
	return nil
}

// LoadSession reads one session row. present=false answers a genuinely
// absent uid (a store failure is a typed error, never masked as absence —
// NX-0503 discipline).
func (l *uploadLedger) LoadSession(ctx context.Context, uid string) (UploadSession, bool, error) {
	var u UploadSession
	var found bool
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		s, ok, err := loadSessionQuery(ctx, opdb.New(sqlite.ReadOnly{Querier: q}), uid)
		if err != nil {
			return fmt.Errorf("files: load upload session: %w", err)
		}
		u, found = s, ok
		return nil
	})
	if err != nil {
		return UploadSession{}, false, err
	}
	return u, found, nil
}

// chunkRow is one confirmed chunk evidence row.
type chunkRow struct {
	Offset int64
	Length int64
	Digest string
}

// CreateSession inserts the session row and reserves its quota in ONE
// Mutate (task §5: 预留与账目同事务). The capacity check rides the UPDATE's
// WHERE — on the single write connection the reservation is atomic.
func (l *uploadLedger) CreateSession(ctx context.Context, u UploadSession, now string) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		seeded, err := queries.UploadCreateQuotaAccount(ctx, opdb.UploadCreateQuotaAccountParams{
			Principal: u.Principal, UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("files: seed quota account: %w", err)
		}
		if seeded < 0 || seeded > 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: seed quota account affected %d rows, want at most 1", seeded))
		}
		quotaBefore, found, err := loadQuotaState(ctx, queries, u.Principal)
		if err != nil {
			return fmt.Errorf("files: observe seeded quota account: %w", err)
		}
		if !found {
			return errs.E(errs.CodeInternal, "files: seeded quota account is missing on readback")
		}
		if seeded == 1 && quotaBefore != (uploadQuotaState{
			Account: QuotaAccount{Principal: u.Principal}, UpdatedAt: now,
		}) {
			return errs.E(errs.CodeInternal, "files: seeded quota account did not read back as initialized")
		}
		n, err := queries.UploadReserveQuota(ctx, opdb.UploadReserveQuotaParams{
			ReservedBytes: u.ReservedBytes, UpdatedAt: now, Principal: u.Principal,
		})
		if err != nil {
			return fmt.Errorf("files: reserve upload quota: %w", err)
		}
		if n == 0 {
			return errs.E(CodeQuotaExceeded,
				"upload: declared size exceeds the principal's quota capacity",
				"principal", u.Principal, "bytes", fmt.Sprint(u.ReservedBytes))
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("files: reserve upload quota affected %d rows, want 1", n))
		}
		quotaAfter, found, err := loadQuotaState(ctx, queries, u.Principal)
		if err != nil {
			return fmt.Errorf("files: read back upload quota reservation: %w", err)
		}
		quotaExpected := quotaBefore
		quotaExpected.Account.ReservedBytes += u.ReservedBytes
		quotaExpected.UpdatedAt = now
		if !found || quotaAfter != quotaExpected {
			return errs.E(errs.CodeInternal, "files: upload quota reservation did not read back as written")
		}

		n, err = queries.UploadInsertSession(ctx, opdb.UploadInsertSessionParams{
			Uid: u.UID, Principal: u.Principal, RootID: u.RootID, DestRel: u.DestRel,
			TotalSize: u.TotalSize, DeclaredDigest: u.DeclaredDigest,
			StagingDev: u.StagingDev, StagingIno: u.StagingIno, StagingBtime: u.StagingBtimeNs,
			ReservedBytes: u.ReservedBytes,
			CreatedAt:     now, UpdatedAt: now,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return errs.E(errs.CodeAlreadyExists, "upload: session uid already exists", "uid", u.UID)
			}
			return fmt.Errorf("files: insert upload session: %w", err)
		}
		if err := requireUploadOneRow(n, "insert upload session"); err != nil {
			return err
		}
		stored, found, err := loadSessionQuery(ctx, queries, u.UID)
		if err != nil {
			return fmt.Errorf("files: read back inserted upload session: %w", err)
		}
		expected := UploadSession{
			UID: u.UID, Principal: u.Principal, RootID: u.RootID, DestRel: u.DestRel,
			TotalSize: u.TotalSize, DeclaredDigest: u.DeclaredDigest, State: UploadStatePending,
			StagingDev: u.StagingDev, StagingIno: u.StagingIno, StagingBtimeNs: u.StagingBtimeNs,
			ReservedBytes:  u.ReservedBytes,
			TargetIdentity: FileIdentity{}, Revision: 1, CreatedAt: now, UpdatedAt: now,
		}
		expected.HasTargetIdentity = false
		if !found || stored != expected {
			return errs.E(errs.CodeInternal, "files: inserted upload session did not read back as written")
		}
		return nil
	})
}

// isUniqueViolation recognizes the driver's CONSTRAINT_UNIQUE result code
// (MapUnique discipline — never prose matching).
func isUniqueViolation(err error) bool {
	var se interface{ Code() int32 }
	// modernc driver errors expose Code() int32; accept via interface to
	// avoid importing the concrete type here.
	if errors.As(err, &se) {
		code := se.Code()
		return code == int32(sqlite3.SQLITE_CONSTRAINT_UNIQUE) || code == int32(sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
	}
	return false
}

// GetChunk reads one confirmed chunk row (the replay/identity source for
// idempotency). found=false = no confirmed chunk at that offset.
func (l *uploadLedger) GetChunk(ctx context.Context, uid string, offset int64) (chunkRow, bool, error) {
	var c chunkRow
	var found bool
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).UploadGetChunk(ctx,
			opdb.UploadGetChunkParams{SessionUid: uid, Offset: offset})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("files: load upload chunk: %w", err)
		}
		c = chunkRow{Offset: row.Offset, Length: row.Length, Digest: row.Digest}
		found = true
		return nil
	})
	if err != nil {
		return chunkRow{}, false, err
	}
	return c, found, nil
}

// RecordChunk is the chunk ACK (task §2): the ONLY durable event that
// confirms bytes. It runs after the caller has written and fsynced the
// data: INSERT the chunk row and CAS-advance the frontier from the
// expected offset. A lost CAS (frontier moved under us) is false, not an
// error — the caller maps it to CHUNK_OFFSET_CONFLICT.
func (l *uploadLedger) RecordChunk(ctx context.Context, uid string, expectedOffset int64, c chunkRow, dev, ino, btime int64, now string) (bool, error) {
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe upload session before chunk ACK: %w", err)
		}
		if !found || (before.State != UploadStatePending && before.State != UploadStateActive) ||
			before.Frontier != expectedOffset {
			return errOffsetRowPresent
		}
		// The chunk row IS the confirmation: insert first (a UNIQUE clash
		// means a row was confirmed at this offset — impossible while the
		// frontier is still at it), then CAS-advance.
		inserted, err := queries.UploadInsertChunk(ctx, opdb.UploadInsertChunkParams{
			SessionUid: uid, Offset: c.Offset, Length: c.Length, Digest: c.Digest, RecordedAt: now,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return errOffsetRowPresent
			}
			return fmt.Errorf("files: insert upload chunk: %w", err)
		}
		if err := requireUploadOneRow(inserted, "insert upload chunk"); err != nil {
			return err
		}
		n, err := queries.UploadAdvanceFrontierCAS(ctx, opdb.UploadAdvanceFrontierCASParams{
			NextOffset: c.Offset + c.Length, StagingRel: uid, StagingDev: dev, StagingIno: ino,
			StagingBtime: btime, UpdatedAt: now, Uid: uid, ExpectedOffset: expectedOffset,
		})
		if err != nil {
			// Undo the insert on CAS loss is implicit: the Mutate rolls
			// the whole transaction back below.
			return fmt.Errorf("files: advance upload frontier: %w", err)
		}
		if n == 0 {
			return errOffsetRowPresent
		}
		if err := requireUploadOneRow(n, "advance upload frontier"); err != nil {
			return err
		}
		stored, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back upload frontier: %w", err)
		}
		expected := before
		expected.Frontier = c.Offset + c.Length
		if expected.StagingRel == "" {
			expected.StagingRel = uid
		}
		if expected.StagingDev == 0 {
			expected.StagingDev = dev
		}
		if expected.StagingIno == 0 {
			expected.StagingIno = ino
		}
		if expected.StagingBtimeNs == 0 {
			expected.StagingBtimeNs = btime
		}
		if expected.State == UploadStatePending {
			expected.State = UploadStateActive
		}
		expected.Revision++
		expected.UpdatedAt = now
		chunk, err := queries.UploadGetChunk(ctx,
			opdb.UploadGetChunkParams{SessionUid: uid, Offset: c.Offset})
		if err != nil {
			return fmt.Errorf("files: read back upload chunk: %w", err)
		}
		if !found || stored != expected || chunk.SessionUid != uid ||
			chunk.Offset != c.Offset || chunk.Length != c.Length || chunk.Digest != c.Digest || chunk.RecordedAt != now {
			return errs.E(errs.CodeInternal, "files: chunk ACK did not read back as written")
		}
		won = true
		return nil
	})
	return won, err
}

// errOffsetRowPresent is the internal marker of a lost chunk CAS (frontier
// moved concurrently, or a confirmed row already occupies the offset).
var errOffsetRowPresent = errors.New("files: upload chunk offset already confirmed by a concurrent write")

// SetStagingIdentity records the staging file's inode receipt: a one-shot
// CAS that only fills the empty slot, never overwrites a recorded identity.
// Two callers share the same gate: the exclusive creation leg records the
// freshly created object's identity BEFORE any byte lands (naslo-0tik — the
// fsync-failed retry reopens its own object through this receipt), and the
// commit leg backfills sessions whose chunks predate the receipt column
// ("缺失先补记"). 0 行更新不是成功也不是失败:意味着会话已迁移/已被
// 并发提交,或身份已被并发补记——区分这两者没有必要,紧随的
// BeginPublish revision CAS 是本路径的结算权威(0 行的两种成因在那里
// 都输了 CAS),此处不重复结算。
func (l *uploadLedger) SetStagingIdentity(ctx context.Context, uid string, dev, ino, btime int64, now string) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe staging session: %w", err)
		}
		n, err := queries.UploadRecordStagingIdentityCAS(ctx, opdb.UploadRecordStagingIdentityCASParams{
			StagingDev: dev, StagingIno: ino, StagingBtime: btime, UpdatedAt: now, Uid: uid,
		})
		if err != nil {
			return fmt.Errorf("files: record staging identity: %w", err)
		}
		if n == 0 {
			after, stillFound, err := loadSessionQuery(ctx, queries, uid)
			if err != nil {
				return fmt.Errorf("files: observe staging identity no-op: %w", err)
			}
			if !stillFound || after.State != UploadStatePending && after.State != UploadStateActive || after.StagingIno != 0 {
				return nil
			}
			return errs.E(errs.CodeInternal,
				"files: staging identity CAS affected no rows but the session remains eligible")
		}
		if err := requireUploadOneRow(n, "record staging identity"); err != nil {
			return err
		}
		if !found {
			return errs.E(errs.CodeInternal, "files: staging identity update had no prior session")
		}
		stored, storedFound, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back staging identity: %w", err)
		}
		expected := before
		expected.StagingDev, expected.StagingIno, expected.StagingBtimeNs, expected.UpdatedAt = dev, ino, btime, now
		if !storedFound || stored != expected {
			return errs.E(errs.CodeInternal, "files: staging identity did not read back as written")
		}
		return nil
	})
}

// beginPublish CAS-records the durable publish intent BEFORE the rename
// (高风险回执先落盘再执行): state stays ACTIVE, publish_intent flips to 1
// under a revision guard so a concurrent commit on the same session loses.
func (l *uploadLedger) BeginPublish(ctx context.Context, uid string, revision int64, now string) (UploadSession, bool, error) {
	var won bool
	var updated UploadSession
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe session before publish intent: %w", err)
		}
		if !found || (before.State != UploadStatePending && before.State != UploadStateActive) || before.Revision != revision {
			return nil
		}
		n, err := queries.UploadBeginPublishCAS(ctx, opdb.UploadBeginPublishCASParams{
			UpdatedAt: now, Uid: uid, ExpectedRevision: revision,
		})
		if err != nil {
			return fmt.Errorf("files: record publish intent: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := requireUploadOneRow(n, "record publish intent"); err != nil {
			return err
		}
		s, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back publish-intent session: %w", err)
		}
		expected := before
		expected.PublishIntent = true
		expected.Revision++
		expected.UpdatedAt = now
		if !found || s != expected {
			return errs.E(errs.CodeInternal, "files: publish intent did not read back as written")
		}
		won = true
		updated = s
		return nil
	})
	return updated, won, err
}

// ClearIntent rolls back the publish receipt when the rename never
// happened (rename/fsync failure legs): the session stays ACTIVE with its
// staging intact; last_code/last_reason record the refusal.
//
// RowsAffected 两段式的 n==0 在这里是可证明的幂等而不是 UNCERTAIN:WHERE
// 守卫是 compare-and-clear(publish_intent = 1 AND state IN …),n==0 说明
// 后件(publish_intent 已为 0)已经成立——要么失败腿重放(第一次 clear 已
// 落库),要么会话已进终态(终态行的 intent 由 AckCommit/Abort 自带清除)。
// 两种形状都满足"回滚完成",不伪造新事实。
func (l *uploadLedger) ClearIntent(ctx context.Context, uid string, code, reason string, now string) error {
	return l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe session before clearing publish intent: %w", err)
		}
		n, err := queries.UploadClearPublishIntent(ctx, opdb.UploadClearPublishIntentParams{
			Code: code, Reason: reason, UpdatedAt: now, Uid: uid,
		})
		if err != nil {
			return fmt.Errorf("files: clear publish intent: %w", err)
		}
		if n == 0 {
			after, afterFound, err := loadSessionQuery(ctx, queries, uid)
			if err != nil {
				return fmt.Errorf("files: observe cleared publish intent: %w", err)
			}
			if afterFound && after.PublishIntent {
				return errs.E(errs.CodeInternal, "files: publish-intent clear affected no rows but intent remains set")
			}
			return nil
		}
		if err := requireUploadOneRow(n, "clear publish intent"); err != nil {
			return err
		}
		if !found {
			return errs.E(errs.CodeInternal, "files: publish-intent clear had no prior session")
		}
		after, afterFound, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back cleared publish intent: %w", err)
		}
		expected := before
		expected.PublishIntent = false
		if expected.LastCode == "" {
			expected.LastCode, expected.LastReason = code, reason
		}
		expected.Revision++
		expected.UpdatedAt = now
		if !afterFound || after != expected {
			return errs.E(errs.CodeInternal, "files: cleared publish intent did not read back as written")
		}
		return nil
	})
}

// AckCommit is the durable COMMITTED ack + quota consumption in ONE Mutate
// (task §5): the reserved bytes move to used_bytes in the same transaction
// that closes the session.
func (l *uploadLedger) AckCommit(ctx context.Context, uid string, targetDev, targetIno, reserved int64, now string) (UploadSession, bool, error) {
	var won bool
	var updated UploadSession
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe session before commit ack: %w", err)
		}
		if !found || (before.State != UploadStatePending && before.State != UploadStateActive) || !before.PublishIntent {
			return nil
		}
		if before.ReservedBytes != reserved {
			return errs.E(errs.CodeInternal,
				"upload: commit ack reservation differs from the durable session reservation")
		}
		n, err := queries.UploadAckCommitCAS(ctx, opdb.UploadAckCommitCASParams{
			TargetDev: targetDev, TargetIno: targetIno, UpdatedAt: now, Uid: uid,
		})
		if err != nil {
			return fmt.Errorf("files: ack upload commit: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := requireUploadOneRow(n, "ack upload commit"); err != nil {
			return err
		}
		if reserved > 0 {
			quotaBefore, quotaFound, err := loadQuotaState(ctx, queries, before.Principal)
			if err != nil {
				return fmt.Errorf("files: observe quota before commit ack: %w", err)
			}
			if !quotaFound {
				return errs.E(errs.CodeInternal, "upload: quota account missing for a committed session")
			}
			qn, err := queries.UploadConsumeQuota(ctx, opdb.UploadConsumeQuotaParams{
				ReservedBytes: reserved, UpdatedAt: now, Uid: uid,
			})
			if err != nil {
				return fmt.Errorf("files: consume upload quota: %w", err)
			}
			if qn != 1 {
				return errs.E(errs.CodeInternal,
					"upload: quota account missing for a committed session (account invariant broken)")
			}
			quotaAfter, quotaFound, err := loadQuotaState(ctx, queries, before.Principal)
			if err != nil {
				return fmt.Errorf("files: read back consumed upload quota: %w", err)
			}
			quotaExpected := quotaBefore
			quotaExpected.Account.UsedBytes += reserved
			quotaExpected.Account.ReservedBytes -= reserved
			quotaExpected.UpdatedAt = now
			if !quotaFound || quotaAfter != quotaExpected {
				return errs.E(errs.CodeInternal, "files: consumed upload quota did not read back as written")
			}
		}
		s, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back committed session: %w", err)
		}
		expected := before
		expected.State, expected.PublishIntent = UploadStateCommitted, false
		expected.TargetIdentity = FileIdentity{Dev: targetDev, Ino: targetIno}
		expected.HasTargetIdentity = targetDev != 0 || targetIno != 0
		expected.ReservedBytes = 0
		expected.Revision++
		expected.UpdatedAt = now
		if !found || s != expected {
			return errs.E(errs.CodeInternal, "files: committed upload session did not read back as written")
		}
		won = true
		updated = s
		return nil
	})
	return updated, won, err
}

// MarkUncertain CASes PENDING/ACTIVE→COMMIT_UNCERTAIN with the target identity
// receipt: the publish effect is visible, durability is unproven. This is the
// honest 一等呈现 transition (never a silent COMMITTED). The PENDING source
// is the zero-byte publish window (naslo-ni9m): a TotalSize==0 session never
// receives a chunk, so it never leaves PENDING before its commit — its crash
// window is PENDING+intent.
func (l *uploadLedger) MarkUncertain(ctx context.Context, uid string, targetDev, targetIno int64, reason, now string) (UploadSession, bool, error) {
	return l.settleState(ctx, uid, []string{UploadStatePending, UploadStateActive}, "COMMIT_UNCERTAIN", "COMMIT_UNCERTAIN", reason, targetDev, targetIno, false, 0, quotaNone, now)
}

// AckCommitFromUncertain re-issues the lost ack for a COMMIT_UNCERTAIN
// session (adjudication CONFIRM): the CAS source is the uncertain state
// itself, the quota reservation is CONSUMED in the same Mutate, and the
// reason is appended to the evidence trail.
func (l *uploadLedger) AckCommitFromUncertain(ctx context.Context, uid string, targetDev, targetIno, reserved int64, reason, now string) (UploadSession, bool, error) {
	return l.settleState(ctx, uid, []string{"COMMIT_UNCERTAIN"}, "COMMITTED", "COMMIT_UNCERTAIN", reason,
		targetDev, targetIno, true, reserved, quotaConsume, now)
}

// AnnotateLast records a verdict code+reason on a non-decided session
// without moving its state (VERIFY_FAILED, refused-CONFIRM evidence).
func (l *uploadLedger) AnnotateLast(ctx context.Context, uid, code, reason, now string) (bool, error) {
	var won bool
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe session before annotation: %w", err)
		}
		if !found || before.State == UploadStateCommitted || before.State == UploadStateAborted {
			return nil
		}
		n, err := queries.UploadAnnotateLast(ctx, opdb.UploadAnnotateLastParams{
			Code: code, Reason: reason, UpdatedAt: now, Uid: uid,
		})
		if err != nil {
			return fmt.Errorf("files: annotate upload session: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := requireUploadOneRow(n, "annotate upload session"); err != nil {
			return err
		}
		after, afterFound, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back annotated session: %w", err)
		}
		expected := before
		if expected.LastCode == "" {
			expected.LastCode, expected.LastReason = code, reason
		}
		expected.UpdatedAt = now
		if !afterFound || after != expected {
			return errs.E(errs.CodeInternal, "files: annotation did not read back as written")
		}
		won = true
		return nil
	})
	return won, err
}

// Quota modes for settleState: how the session's reservation moves in
// the SAME Mutate as the state transition (task §5: 预留与账目同事务).
const (
	quotaNone    = 0 // leave the account untouched
	quotaRelease = 1 // ABORTED leg: reserved_bytes -= r
	quotaConsume = 2 // COMMITTED leg: used += r, reserved -= r
)

// SettleState CAS-moves a session between states with evidence updates.
// from must be one of the finite open/uncertain source-state sets handled
// below; each accepted transition maps to a named static CAS query. A lost
// CAS reports won=false.
func (l *uploadLedger) SettleState(ctx context.Context, uid string, from []string, to, code, reason string,
	targetDev, targetIno int64, keepTarget bool, reserved int64, mode int, now string) (UploadSession, bool, error) {
	return l.settleState(ctx, uid, from, to, code, reason, targetDev, targetIno, keepTarget, reserved, mode, now)
}

// settleState dispatches the finite state/target/quota shapes to named
// static CAS queries. keepTarget preserves the existing target identity
// receipt; the quota mode moves the reservation in the same transaction.
func (l *uploadLedger) settleState(ctx context.Context, uid string, from []string, to, code, reason string,
	targetDev, targetIno int64, keepTarget bool, reserved int64, mode int, now string) (UploadSession, bool, error) {
	type transition int
	const (
		transitionMarkUncertain transition = iota + 1
		transitionCommitUncertain
		transitionAbortOpen
		transitionAbortUncertain
	)
	var kind transition
	switch {
	case equalStateSet(from, UploadStatePending, UploadStateActive) && to == UploadStateCommitUncertain &&
		code == UploadStateCommitUncertain && !keepTarget && reserved == 0 && mode == quotaNone:
		kind = transitionMarkUncertain
	case equalStateSet(from, UploadStateCommitUncertain) && to == UploadStateCommitted &&
		code == UploadStateCommitUncertain && keepTarget && mode == quotaConsume:
		kind = transitionCommitUncertain
	case equalStateSet(from, UploadStatePending, UploadStateActive) && to == UploadStateAborted &&
		code == "" && keepTarget && mode == quotaRelease:
		kind = transitionAbortOpen
	case equalStateSet(from, UploadStateCommitUncertain) && to == UploadStateAborted &&
		code == "" && keepTarget && mode == quotaRelease:
		kind = transitionAbortUncertain
	default:
		return UploadSession{}, false, errs.E(errs.CodeSchemaInvalid,
			"upload: unsupported session settlement shape")
	}
	if reserved < 0 {
		return UploadSession{}, false, errs.E(errs.CodeSchemaInvalid, "upload: settlement reservation must not be negative")
	}
	var won bool
	var updated UploadSession
	err := l.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: observe session before settlement: %w", err)
		}
		if !found || !containsState(from, before.State) {
			return nil
		}
		if mode != quotaNone && before.ReservedBytes != reserved {
			return errs.E(errs.CodeInternal,
				"upload: settlement reservation differs from the durable session reservation")
		}
		var n int64
		switch kind {
		case transitionMarkUncertain:
			n, err = queries.UploadMarkCommitUncertainCAS(ctx, opdb.UploadMarkCommitUncertainCASParams{
				Reason: reason, UpdatedAt: now, TargetDev: targetDev, TargetIno: targetIno, Uid: uid,
			})
		case transitionCommitUncertain:
			n, err = queries.UploadCommitFromUncertainCAS(ctx, opdb.UploadCommitFromUncertainCASParams{
				Reason: reason, UpdatedAt: now, Uid: uid,
			})
		case transitionAbortOpen:
			n, err = queries.UploadAbortOpenCAS(ctx, opdb.UploadAbortOpenCASParams{
				Reason: reason, UpdatedAt: now, Uid: uid,
			})
		case transitionAbortUncertain:
			n, err = queries.UploadAbortUncertainCAS(ctx, opdb.UploadAbortUncertainCASParams{
				Reason: reason, UpdatedAt: now, Uid: uid,
			})
		}
		if err != nil {
			return fmt.Errorf("files: settle upload session: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := requireUploadOneRow(n, "settle upload session"); err != nil {
			return err
		}
		if mode != quotaNone && reserved > 0 {
			quotaBefore, quotaFound, err := loadQuotaState(ctx, queries, before.Principal)
			if err != nil {
				return fmt.Errorf("files: observe quota before settlement: %w", err)
			}
			if !quotaFound {
				return errs.E(errs.CodeInternal, "upload: quota account missing while settling a session")
			}
			var qn int64
			if mode == quotaConsume {
				qn, err = queries.UploadConsumeQuota(ctx, opdb.UploadConsumeQuotaParams{
					ReservedBytes: reserved, UpdatedAt: now, Uid: uid,
				})
			} else {
				qn, err = queries.UploadReleaseQuota(ctx, opdb.UploadReleaseQuotaParams{
					ReservedBytes: reserved, UpdatedAt: now, Uid: uid,
				})
			}
			if err != nil {
				return fmt.Errorf("files: settle upload quota (mode %d): %w", mode, err)
			}
			if qn != 1 {
				return errs.E(errs.CodeInternal,
					"upload: quota account missing while settling a session (account invariant broken)")
			}
			quotaAfter, quotaFound, err := loadQuotaState(ctx, queries, before.Principal)
			if err != nil {
				return fmt.Errorf("files: read back settled upload quota: %w", err)
			}
			quotaExpected := quotaBefore
			if mode == quotaConsume {
				quotaExpected.Account.UsedBytes += reserved
			}
			quotaExpected.Account.ReservedBytes -= reserved
			quotaExpected.UpdatedAt = now
			if !quotaFound || quotaAfter != quotaExpected {
				return errs.E(errs.CodeInternal, "files: settled upload quota did not read back as written")
			}
		}
		s, found, err := loadSessionQuery(ctx, queries, uid)
		if err != nil {
			return fmt.Errorf("files: read back settled session: %w", err)
		}
		expected := before
		expected.State = to
		expected.PublishIntent = false
		if expected.LastCode == "" {
			expected.LastCode, expected.LastReason = code, reason
		}
		if mode == quotaRelease || mode == quotaConsume {
			expected.ReservedBytes = 0
		}
		if !keepTarget {
			expected.TargetIdentity = FileIdentity{Dev: targetDev, Ino: targetIno}
			expected.HasTargetIdentity = targetDev != 0 || targetIno != 0
		}
		expected.Revision++
		expected.UpdatedAt = now
		if !found || s != expected {
			return errs.E(errs.CodeInternal, "files: settled upload session did not read back as written")
		}
		won = true
		updated = s
		return nil
	})
	return updated, won, err
}

func equalStateSet(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func containsState(states []string, state string) bool {
	for _, candidate := range states {
		if candidate == state {
			return true
		}
	}
	return false
}

// SessionsWithIntent lists PENDING/ACTIVE sessions carrying a publish
// receipt — the boot reconcile's work set (the crash-window population).
// PENDING+intent is the zero-byte publish window (naslo-ni9m): no chunk ever
// lands, so the session never leaves PENDING before its commit; any other
// session reaches the window only after chunks ACTIVATEd it.
func (l *uploadLedger) SessionsWithIntent(ctx context.Context) ([]UploadSession, error) {
	var out []UploadSession
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).UploadSessionsWithIntent(ctx)
		if err != nil {
			return fmt.Errorf("files: list publish-window sessions: %w", err)
		}
		for _, row := range rows {
			out = append(out, uploadSessionFromFields(row.Uid, row.Principal, row.RootID, row.DestRel,
				row.TotalSize, row.DeclaredDigest, row.State, row.NextOffset, row.StagingRel,
				row.StagingDev, row.StagingIno, row.StagingBtime, row.ReservedBytes, row.PublishIntent,
				row.TargetDev, row.TargetIno, row.LastCode, row.LastReason, row.Revision, row.CreatedAt,
				row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// StaleOpenSessions lists PENDING/ACTIVE sessions whose last durable
// activity (updated_at) is older than the cutoff — the GC sweep's work
// set (d1a #4). Publish-window sessions (publish_intent = 1) are excluded:
// they belong to Reconcile/Adjudicate, never to the sweeper. Timestamps
// are fixed-width UTC strings, so lexicographic order IS chronological
// order (persistence.md §4).
func (l *uploadLedger) StaleOpenSessions(ctx context.Context, cutoff string) ([]UploadSession, error) {
	var out []UploadSession
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).UploadStaleOpenSessions(ctx, cutoff)
		if err != nil {
			return fmt.Errorf("files: list stale open sessions: %w", err)
		}
		for _, row := range rows {
			out = append(out, uploadSessionFromFields(row.Uid, row.Principal, row.RootID, row.DestRel,
				row.TotalSize, row.DeclaredDigest, row.State, row.NextOffset, row.StagingRel,
				row.StagingDev, row.StagingIno, row.StagingBtime, row.ReservedBytes, row.PublishIntent,
				row.TargetDev, row.TargetIno, row.LastCode, row.LastReason, row.Revision, row.CreatedAt,
				row.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// chunksThrough lists a session's confirmed chunk rows with offset < cap,
// in offset order (the final-chunk lookup of the re-derivation leg).
func (l *uploadLedger) chunksThrough(ctx context.Context, uid string, cap int64) ([]chunkRow, error) {
	var out []chunkRow
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).UploadChunksThrough(ctx,
			opdb.UploadChunksThroughParams{SessionUid: uid, Cap: cap})
		if err != nil {
			return fmt.Errorf("files: list upload chunks: %w", err)
		}
		for _, row := range rows {
			out = append(out, chunkRow{Offset: row.Offset, Length: row.Length, Digest: row.Digest})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// QuotaAccount projects one quota row (observable face for tests/assembly).
type QuotaAccount struct {
	Principal     string
	CapacityBytes int64
	UsedBytes     int64
	ReservedBytes int64
}

func (l *uploadLedger) Quota(ctx context.Context, principal string) (QuotaAccount, bool, error) {
	var a QuotaAccount
	var found bool
	err := l.db.Read(ctx, func(q sqlite.Querier) error {
		state, ok, err := loadQuotaState(ctx, opdb.New(sqlite.ReadOnly{Querier: q}), principal)
		if err != nil {
			return fmt.Errorf("files: load quota account: %w", err)
		}
		a, found = state.Account, ok
		return nil
	})
	if err != nil {
		return QuotaAccount{}, false, err
	}
	return a, found, nil
}
