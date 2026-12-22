package protection

// viewlease.go — 临时快照视图的恢复证据与死亡回收(naslo-vk0m,P2:
// 进程被杀时临时快照视图泄漏且不可回收)。
//
// 缺陷:captureview.go 的释放腿只覆盖进程内退出路径——CreateSnapshot
// 成功到释放完成之间 SIGKILL,视图名只在内存里,boot 清点无重观察入口,
// 残留临时快照永久留存(§8.1「任何退出路径都过释放腿」在崩溃路径不成立)。
//
// 修复形状(票面逐字):创建成功后先把 (运行身份,视图名) 写入恢复证据
// (protection_view_leases,OPEN 行);boot 清点与运行续跑对 OPEN 行尝试
// ReleaseSnapshot 并证实缺席。
//
// 三态结算纪律(结局必须可观察):
//
//	RELEASED 释放已证实缺席(引擎事后重列)——行落词,终态;
//	RESIDUAL 确定性拒绝——真实残留事实,note 携带原因,行落词,不重试
//	          (discipline 6:确定性失败不重试);
//	结局不可证明(ErrUncertain)不落词:行保持 OPEN——它就是下一次
//	boot 清点/运行续跑的重观察入口(被杀的释放可能已生效,重观察裁决)。
//
// 回收入口(两个,共享同一结算核):
//
//	运行续跑腿:handleRun 顶部对本 op 的 OPEN 行结算(handler 从自己的
//	  持久证据恢复——RecoveryResume 重排后的第一件事,先于任何新的
//	  世界触碰,续跑新铸视图前旧视图已回收);
//	boot 清点腿:Service.Start 对全库 OPEN 行结算——运行续跑腿覆盖不到的
//	  残留(interrupted 封存后无人 Settle 的运行、结算写失败的尾巴)。
//
// 幂等:ReleaseSnapshot 对已缺席的名字证实缺席(端口契约);结算 CAS
// 从 OPEN 出发,并发结算先落者赢,输者只是观察到同一事实。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// View lease row vocabulary (DDL CHECKs pin the same words).
const (
	// ViewLeaseOpen: the view may still exist (created, release not yet
	// proven) — the recovery re-observation entry.
	ViewLeaseOpen = "OPEN"
	// ViewLeaseReleased: the release proved the absence (engine re-list).
	ViewLeaseReleased = "RELEASED"
	// ViewLeaseResidual: the release was deterministically refused — a real
	// residual fact (note carries why); deterministic failures are not retried.
	ViewLeaseResidual = "RESIDUAL"
)

// MaxViewLeaseNote bounds the settle note (失败投影有界,同 boundedNote)。
const MaxViewLeaseNote = 512

// viewLeaseUIDPrefix/length pin the bvl- identity shape (bpt- 同族).
const (
	viewLeaseUIDPrefix   = "bvl-"
	viewLeaseHexChars    = 24
	viewLeaseUIDLength   = len(viewLeaseUIDPrefix) + viewLeaseHexChars
	viewLeasePrefixLen   = len(viewLeaseUIDPrefix)
	viewLeaseNameMaxLen  = 256
	viewLeaseSpaceMaxLen = 256
	viewLeaseOpIDMaxLen  = 128
)

// viewLeaseDerivationDomain pins the lease uid derivation input (the same
// discipline as pointUIDDerivationDomain: historical rows must stay addressable).
const viewLeaseDerivationDomain = "naslo:view-lease:v1:"

// ViewLease is one protection_view_leases row: the recoverable evidence of
// one temp view creation (op + snapshot name; the boot sweep's input).
type ViewLease struct {
	UID          string
	OpID         string
	RunKey       string
	SpaceUID     string
	SnapshotName string
	State        string
	OutcomeNote  string
	CreatedAt    string
	SettledAt    string
}

// viewLeaseUIDFor derives the lease uid from (op id, snapshot name): the
// same pair always converges on the same row (pure, one-way).
func viewLeaseUIDFor(opID, snapshotName string) string {
	sum := sha256.Sum256([]byte(viewLeaseDerivationDomain + opID + "|" + snapshotName))
	return viewLeaseUIDPrefix + hex.EncodeToString(sum[:])[:viewLeaseHexChars]
}

// OpenViewLease records the recoverable evidence of one temp view creation
// (state OPEN). Called after CreateSnapshot succeeded and BEFORE any further
// step of the run — a SIGKILL from here on leaves a machine-readable
// re-observation entry instead of an unnamed leak.
func OpenViewLease(ctx context.Context, db *sqlite.DB, opID, runKey, spaceUID, snapshotName string) (ViewLease, error) {
	if opID == "" || len(opID) > viewLeaseOpIDMaxLen {
		return ViewLease{}, errs.E(errs.CodeSchemaInvalid, "view lease requires the owning operation id")
	}
	if runKey == "" || len(runKey) > 512 {
		return ViewLease{}, errs.E(errs.CodeSchemaInvalid, "view lease requires a run key")
	}
	if spaceUID == "" || len(spaceUID) > viewLeaseSpaceMaxLen {
		return ViewLease{}, errs.E(errs.CodeSchemaInvalid, "view lease requires a space uid")
	}
	if snapshotName == "" || len(snapshotName) > viewLeaseNameMaxLen {
		return ViewLease{}, errs.E(errs.CodeSchemaInvalid, "view lease requires the snapshot name")
	}
	lease := ViewLease{
		UID:          viewLeaseUIDFor(opID, snapshotName),
		OpID:         opID,
		RunKey:       runKey,
		SpaceUID:     spaceUID,
		SnapshotName: snapshotName,
		State:        ViewLeaseOpen,
		CreatedAt:    jsonx.FormatTime(time.Now()),
	}
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		expected := lease
		n, err := opdb.New(tx).InsertViewLease(ctx, opdb.InsertViewLeaseParams{
			Uid: lease.UID, OpID: lease.OpID, RunKey: lease.RunKey, SpaceUid: lease.SpaceUID,
			SnapshotName: lease.SnapshotName, CreatedAt: lease.CreatedAt,
		})
		if err != nil {
			return sqlite.MapUnique(err, "view lease already recorded for this operation and snapshot name")
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: view lease insert affected rows != 1")
		}
		// 写后必观察: re-read the persisted row in the same transaction.
		stored, err := opdb.New(tx).GetViewLeaseByUID(ctx, lease.UID)
		if err != nil {
			return err
		}
		lease = viewLeaseFromRow(stored)
		if lease != expected {
			return errs.E(errs.CodeInternal,
				"protection: view lease insert read-back disagrees with the recorded values; refusing",
				"uid", lease.UID)
		}
		return nil
	})
	if err != nil {
		return ViewLease{}, err
	}
	return lease, nil
}

// ViewLeasesByOp returns one operation's OPEN leases (the resumed run's
// recovery input, oldest first).
func ViewLeasesByOp(ctx context.Context, db *sqlite.DB, opID string) ([]ViewLease, error) {
	var out []ViewLease
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListOpenViewLeasesByOp(ctx, opID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, viewLeaseFromRow(row))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// OpenViewLeases returns every OPEN lease (the boot sweep's input, oldest first).
func OpenViewLeases(ctx context.Context, db *sqlite.DB) ([]ViewLease, error) {
	var out []ViewLease
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListOpenViewLeases(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, viewLeaseFromRow(row))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetViewLease loads one lease row by uid (found=false is an ordinary answer).
func GetViewLease(ctx context.Context, db *sqlite.DB, uid string) (lease ViewLease, found bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetViewLeaseByUID(ctx, uid)
		if err != nil {
			return err
		}
		lease = viewLeaseFromRow(row)
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ViewLease{}, false, nil
	}
	if err != nil {
		return ViewLease{}, false, err
	}
	return lease, true, nil
}

// SettleViewLease CAS-settles one OPEN lease to RELEASED/RESIDUAL with the
// observed outcome note (写后必观察: the settled row is re-read in the same
// transaction). won=false means the row was settled concurrently — the
// caller merely observed the same world fact.
func SettleViewLease(ctx context.Context, db *sqlite.DB, uid, state, note string) (won bool, err error) {
	if state != ViewLeaseReleased && state != ViewLeaseResidual {
		return false, errs.E(errs.CodeSchemaInvalid,
			"view lease settle vocabulary is RELEASED/RESIDUAL only (unproven outcomes stay OPEN)", "state", state)
	}
	if len(note) > MaxViewLeaseNote {
		return false, errs.E(errs.CodeSchemaInvalid, "view lease settle note exceeds the byte budget")
	}
	now := jsonx.FormatTime(time.Now())
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SettleViewLease(ctx, opdb.SettleViewLeaseParams{
			State: state, OutcomeNote: note, SettledAt: now, Uid: uid,
		})
		if err != nil {
			return err
		}
		if n > 1 {
			return errs.E(errs.CodeInternal, "protection: view lease settle affected more than one row", "uid", uid)
		}
		if n == 0 {
			return nil // already settled (or never OPEN): first settle wins
		}
		// 写后必观察: the settled row must carry exactly what was written.
		stored, err := opdb.New(tx).GetViewLeaseByUID(ctx, uid)
		if err != nil {
			return err
		}
		if stored.State != state || stored.OutcomeNote != note || stored.SettledAt != now {
			return errs.E(errs.CodeInternal,
				"protection: view lease settle read-back disagrees with the observed outcome; refusing", "uid", uid)
		}
		won = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return won, nil
}

func viewLeaseFromRow(row opdb.ProtectionViewLease) ViewLease {
	return ViewLease{
		UID: row.Uid, OpID: row.OpID, RunKey: row.RunKey, SpaceUID: row.SpaceUid,
		SnapshotName: row.SnapshotName, State: row.State, OutcomeNote: row.OutcomeNote,
		CreatedAt: row.CreatedAt, SettledAt: row.SettledAt,
	}
}

// ---- the recovery core ---------------------------------------------------

// viewReleaserOf returns the engine's release extension when wired (nil =
// this assembly cannot release; the sweep records that structural fact).
func (s *Service) viewReleaserOf() SnapshotViewRelease {
	if engine := s.snapshotEngineOf(); engine != nil {
		if releaser, ok := engine.(SnapshotViewRelease); ok {
			return releaser
		}
	}
	return nil
}

// releaseLeasedView releases one leased view through the engine and lands
// the observed outcome on the lease row (the ONE settle path — in-run legs
// and sweeps share it):
//
//	proven absence          → RELEASED (settled);
//	deterministic refusal   → RESIDUAL + note (settled — a fact, no retry);
//	unprovable (ErrUncertain) → stays OPEN (the re-observation entry).
//
// A settle WRITE failure never flips the observed engine fact: it is logged
// and the row stays OPEN — the next sweep re-observes (release of a proven
// absence converges to the same answer; 幂等).
func (s *Service) releaseLeasedView(ctx context.Context, releaser SnapshotViewRelease, spaceUID, snapshotName, leaseUID string) (outcome, note string) {
	// 释放腿不随运行 ctx 取消而中途夭折(naslo-650p,与 sealInterrupted
	// 同款):取消触发的 context.Canceled 属瞬态条件,default 分支却会把它
	// 钉成终态 RESIDUAL,且结算写在死 ctx 上必然失败——临时快照永久
	// 泄漏且账本声称已结清。结算核全程用不可取消 ctx。
	ctx = context.WithoutCancel(ctx)
	switch {
	case releaser == nil:
		outcome, note = ViewLeaseResidual, boundedNote("view release capability is not wired in this assembly")
	default:
		err := releaser.ReleaseSnapshot(ctx, spaceUID, snapshotName)
		switch {
		case err == nil:
			outcome, note = ViewLeaseReleased, ""
		case errors.Is(err, ErrUncertain):
			outcome, note = "", boundedNote("view release outcome cannot be proven; the temp snapshot may remain: "+err.Error())
		default:
			outcome, note = ViewLeaseResidual, boundedNote("view release refused: "+err.Error())
		}
	}
	if outcome == ViewLeaseReleased || outcome == ViewLeaseResidual {
		won, serr := SettleViewLease(ctx, s.db, leaseUID, outcome, note)
		switch {
		case serr != nil:
			log.Printf("protection: view lease settle %s: %v", leaseUID, serr)
		case !won:
			log.Printf("protection: view lease %s was settled concurrently; outcome observed twice", leaseUID)
		}
	} else {
		log.Printf("protection: view lease %s release outcome cannot be proven; the row stays OPEN for re-observation: %s",
			leaseUID, note)
	}
	return outcome, note
}

// recoverViewLeases sweeps a batch of OPEN leases: each gets one
// release-and-settle pass. Outcomes are facts (logged + recorded), never a
// sweep failure — the re-observation entry survives for the next pass.
func (s *Service) recoverViewLeases(ctx context.Context, leases []ViewLease) {
	releaser := s.viewReleaserOf()
	for _, lease := range leases {
		outcome, note := s.releaseLeasedView(ctx, releaser, lease.SpaceUID, lease.SnapshotName, lease.UID)
		switch outcome {
		case ViewLeaseReleased:
			log.Printf("protection: residual view lease %s (op %s, run %s, snapshot %s) recovered: released and proven absent",
				lease.UID, lease.OpID, lease.RunKey, lease.SnapshotName)
		case ViewLeaseResidual:
			log.Printf("protection: residual view lease %s (op %s, run %s, snapshot %s) left a residual fact: %s",
				lease.UID, lease.OpID, lease.RunKey, lease.SnapshotName, note)
		default:
			log.Printf("protection: residual view lease %s (op %s, run %s, snapshot %s) outcome unproven; staying OPEN: %s",
				lease.UID, lease.OpID, lease.RunKey, lease.SnapshotName, note)
		}
	}
}

// recoverRunViewLeases is the resumed run's recovery leg: settle THIS
// operation's OPEN leases before the run touches the world again (the
// re-queued handler's first world-facing action — a new view is minted only
// after the previous life's view was recovered). Only mechanism (DB) failure
// is an error; recovery outcomes are recorded facts.
func (s *Service) recoverRunViewLeases(ctx context.Context, opID string) error {
	leases, err := ViewLeasesByOp(ctx, s.db, opID)
	if err != nil {
		return fmt.Errorf("protection: read residual view leases of the run: %w", err)
	}
	if len(leases) == 0 {
		return nil
	}
	s.recoverViewLeases(ctx, leases)
	return nil
}

// RecoverResidualViewLeases is the boot 清点 leg (naslo-vk0m): settle every
// OPEN lease — the leftover views of runs that died between creation and
// release. Called from Start before the scheduling loop. DB mechanism failure
// fails the boot (fail-closed: a control plane that cannot read its own
// recovery evidence must not start manufacturing more views); individual
// outcomes are recorded facts and never fail the sweep.
func (s *Service) RecoverResidualViewLeases(ctx context.Context) (int, error) {
	leases, err := OpenViewLeases(ctx, s.db)
	if err != nil {
		return 0, fmt.Errorf("protection: boot sweep of residual view leases: %w", err)
	}
	if len(leases) == 0 {
		return 0, nil
	}
	log.Printf("protection: boot sweep found %d open view lease(s); recovering", len(leases))
	s.recoverViewLeases(ctx, leases)
	return len(leases), nil
}
