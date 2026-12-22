package auth

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

const (
	ReauthTicketTTL = 5 * time.Minute
	// ReauthUncertainRecoveryTTL 是 UNCERTAIN 票据的有限恢复窗
	// (naslo-hm8g):跨会话拒绝(观察-后-重试绑定原会话)在绑定会话
	// 消亡后必须有生命周期出口——超过本窗的 UNCERTAIN 行由取票事务
	// 回收,新会话(完整重新认证)可重新取票。
	ReauthUncertainRecoveryTTL = 24 * time.Hour
	reauthActive               = "ACTIVE"
	reauthReserved             = "RESERVED"
	reauthUncertain            = "UNCERTAIN"
	reauthConsumed             = "CONSUMED"
)

// ReauthTicket is the durable portion of a one-time management authorization.
// The raw ticket, password, factor code, and request body are never stored.
type ReauthTicket struct {
	TokenHash        string
	PrincipalUID     string
	SessionTokenHash string
	Operation        string
	Target           string
	IntentDigest     string
	CreatedAt        time.Time
	ExpiresAt        time.Time
}

// ReauthTicketBinding is the complete request binding checked before an
// authorization is reserved for a mutation.
type ReauthTicketBinding struct {
	TokenHash        string
	PrincipalUID     string
	SessionTokenHash string
	Operation        string
	Target           string
	IntentDigest     string
}

// CreateReauthTicket persists a fresh ticket after the caller has verified
// the actor's current authentication factors. It prunes expired non-reserved
// tickets. A still-running reservation blocks reissue. An operation that has
// returned an uncertain result can only be superseded by a fresh ticket with
// the same session and exact intent, after the caller has re-observed the
// target. Every write is read back in this transaction.
func (s *Store) CreateReauthTicket(ctx context.Context, ticket ReauthTicket) error {
	if err := validateReauthTicket(ticket); err != nil {
		return err
	}
	createdAt := jsonx.FormatTime(ticket.CreatedAt.UTC())
	expiresAt := jsonx.FormatTime(ticket.ExpiresAt.UTC())
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		before, err := q.AuthCountExpiredReauthTickets(ctx, createdAt)
		if err != nil {
			return fmt.Errorf("auth: count expired reauth tickets before prune: %w", err)
		}
		deleted, err := q.AuthDeleteExpiredReauthTickets(ctx, createdAt)
		if err != nil {
			return fmt.Errorf("auth: prune expired reauth tickets: %w", err)
		}
		if deleted != before {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: expired reauth prune deleted %d rows, observed %d expired rows", deleted, before))
		}
		after, err := q.AuthCountExpiredReauthTickets(ctx, createdAt)
		if err != nil {
			return fmt.Errorf("auth: read back expired reauth tickets after prune: %w", err)
		}
		if after != 0 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: expired reauth prune left %d non-reserved expired tickets", after))
		}

		// UNCERTAIN 行的有限恢复窗回收(naslo-hm8g):跨会话拒绝绑定原会话,
		// 绑定会话消亡(idle/absolute TTL/凭据代次全灭)后必须有生命周期
		// 出口——超过 ReauthUncertainRecoveryTTL 的行在本事务删除(两段式:
		// 计数、删除、读回全零),新会话(完整重新认证)即可重新取票。
		// TTL 窗内的跨会话拒绝语义不变。
		uncertainCutoff := jsonx.FormatTime(ticket.CreatedAt.Add(-ReauthUncertainRecoveryTTL).UTC())
		staleUncertain, err := q.AuthCountExpiredUncertainReauthTickets(ctx, uncertainCutoff)
		if err != nil {
			return fmt.Errorf("auth: count recovery-expired uncertain reauth tickets: %w", err)
		}
		if staleUncertain > 0 {
			deletedUncertain, err := q.AuthDeleteExpiredUncertainReauthTickets(ctx, uncertainCutoff)
			if err != nil {
				return fmt.Errorf("auth: reclaim recovery-expired uncertain reauth tickets: %w", err)
			}
			if deletedUncertain != staleUncertain {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("auth: uncertain reauth reclaim deleted %d rows, observed %d stale rows", deletedUncertain, staleUncertain))
			}
			remaining, err := q.AuthCountExpiredUncertainReauthTickets(ctx, uncertainCutoff)
			if err != nil {
				return fmt.Errorf("auth: read back uncertain reauth reclaim: %w", err)
			}
			if remaining != 0 {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("auth: uncertain reauth reclaim left %d stale rows", remaining))
			}
		}

		unresolved, err := q.AuthGetUnresolvedReauthTarget(ctx, opdb.AuthGetUnresolvedReauthTargetParams{
			PrincipalUid: ticket.PrincipalUID,
			Operation:    ticket.Operation,
			Target:       ticket.Target,
		})
		if err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("auth: inspect unresolved reauth reservation: %w", err)
		}
		if err == nil {
			if unresolved.State == reauthReserved {
				return errs.E(errs.CodeOperationUncertain,
					"auth: the sensitive operation is still in progress; observe its outcome before authorizing another attempt",
					"operation", ticket.Operation, "target", ticket.Target)
			}
			if unresolved.State != reauthUncertain {
				return errs.E(errs.CodeInternal, "auth: unresolved reauth query returned an invalid state")
			}
			if unresolved.SessionTokenHash != ticket.SessionTokenHash || unresolved.IntentDigest != ticket.IntentDigest {
				return errs.E(errs.CodeOperationUncertain,
					"auth: a prior sensitive operation for this target is reserved; observe its outcome before authorizing another intent",
					"operation", ticket.Operation, "target", ticket.Target)
			}
			n, completeErr := q.AuthCompleteReauthTicket(ctx, unresolved.TokenHash)
			if completeErr != nil {
				return fmt.Errorf("auth: supersede observed reauth reservation: %w", completeErr)
			}
			if n != 1 {
				return errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("auth: superseding prior reauth reservation affected %d rows, want 1", n),
					"operation", ticket.Operation, "target", ticket.Target)
			}
			stored, readErr := q.AuthGetReauthTicket(ctx, unresolved.TokenHash)
			if readErr != nil {
				return fmt.Errorf("auth: read back superseded reauth reservation: %w", readErr)
			}
			if stored.State != reauthConsumed {
				return errs.E(errs.CodeInternal, "auth: superseded reauth reservation read-back did not confirm consumption")
			}
		}
		n, err := q.AuthInsertReauthTicket(ctx, opdb.AuthInsertReauthTicketParams{
			TokenHash:        ticket.TokenHash,
			PrincipalUid:     ticket.PrincipalUID,
			SessionTokenHash: ticket.SessionTokenHash,
			Operation:        ticket.Operation,
			Target:           ticket.Target,
			IntentDigest:     ticket.IntentDigest,
			State:            reauthActive,
			CreatedAt:        createdAt,
			ExpiresAt:        expiresAt,
		})
		if err != nil {
			return fmt.Errorf("auth: insert reauth ticket: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: insert reauth ticket affected %d rows, want 1", n))
		}
		stored, err := q.AuthGetReauthTicket(ctx, ticket.TokenHash)
		if err != nil {
			return fmt.Errorf("auth: read back reauth ticket: %w", err)
		}
		if !reauthRowMatches(stored, ticket) || stored.State != reauthActive {
			return errs.E(errs.CodeInternal, "auth: reauth ticket read-back disagrees with the issued binding")
		}
		return nil
	})
}

// GetReauthTicket returns the durable ticket row by hash — the coordination
// reserve's read leg (naslo-xhaq): the row's SessionTokenHash is the key
// material the intent-digest recompute needs, and the row's existence is
// folded into the same typed refusal word as the ledger's own six-field
// mismatch. ok=false is the decisive no-such-row answer; a corrupted
// timestamp refuses typed INTERNAL instead of zeroing facts.
func (s *Store) GetReauthTicket(ctx context.Context, tokenHash string) (ReauthTicket, bool, error) {
	if !validReauthHash(tokenHash) {
		return ReauthTicket{}, false, errs.E(errs.CodeSchemaInvalid, "auth: malformed reauth ticket hash")
	}
	var out ReauthTicket
	found := false
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).AuthGetReauthTicket(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("auth: read reauth ticket: %w", err)
		}
		createdAt, err := jsonx.ParseTime(row.CreatedAt)
		if err != nil {
			return errs.E(errs.CodeInternal, "auth: reauth ticket row has a corrupted created_at")
		}
		expiresAt, err := jsonx.ParseTime(row.ExpiresAt)
		if err != nil {
			return errs.E(errs.CodeInternal, "auth: reauth ticket row has a corrupted expires_at")
		}
		found = true
		out = ReauthTicket{
			TokenHash: row.TokenHash, PrincipalUID: row.PrincipalUid,
			SessionTokenHash: row.SessionTokenHash, Operation: row.Operation,
			Target: row.Target, IntentDigest: row.IntentDigest,
			CreatedAt: createdAt, ExpiresAt: expiresAt,
		}
		return nil
	})
	if err != nil {
		return ReauthTicket{}, false, err
	}
	return out, found, nil
}

// ReserveReauthTicket atomically verifies every bound field and expiry before
// changing ACTIVE to RESERVED. A reservation is unique per actor, operation,
// and target, so a crash or uncertain result cannot be blindly retried.
func (s *Store) ReserveReauthTicket(ctx context.Context, binding ReauthTicketBinding, now time.Time) error {
	if err := validateReauthBinding(binding); err != nil {
		return err
	}
	nowText := jsonx.FormatTime(now.UTC())
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.AuthReserveReauthTicket(ctx, opdb.AuthReserveReauthTicketParams{
			TokenHash:        binding.TokenHash,
			PrincipalUid:     binding.PrincipalUID,
			SessionTokenHash: binding.SessionTokenHash,
			Operation:        binding.Operation,
			Target:           binding.Target,
			IntentDigest:     binding.IntentDigest,
			Now:              nowText,
		})
		if err != nil {
			return fmt.Errorf("auth: reserve reauth ticket: %w", err)
		}
		if n != 1 {
			stored, readErr := q.AuthGetReauthTicket(ctx, binding.TokenHash)
			if readErr == nil && (stored.State == reauthReserved || stored.State == reauthUncertain) &&
				stored.PrincipalUid == binding.PrincipalUID && stored.Operation == binding.Operation && stored.Target == binding.Target {
				return errs.E(errs.CodeOperationUncertain,
					"auth: this sensitive operation already has an unresolved reauth reservation",
					"operation", binding.Operation, "target", binding.Target)
			}
			return errs.E(errs.CodeUnauthorized, "auth: invalid or expired reauth authorization")
		}
		stored, err := q.AuthGetReauthTicket(ctx, binding.TokenHash)
		if err != nil {
			return fmt.Errorf("auth: read back reserved reauth ticket: %w", err)
		}
		if !reauthRowMatchesBinding(stored, binding) || stored.State != reauthReserved || stored.ExpiresAt <= nowText {
			return errs.E(errs.CodeInternal, "auth: reauth reservation read-back disagrees with the accepted binding")
		}
		return nil
	})
}

// MarkReauthTicketUncertain records that the mutation surface returned while
// its external effect remained unknown. RESERVED continues to represent a
// handler that may still be running; UNCERTAIN permits only the observed,
// same-session/same-intent reauthentication path.
func (s *Store) MarkReauthTicketUncertain(ctx context.Context, tokenHash string) error {
	if !validReauthHash(tokenHash) {
		return errs.E(errs.CodeSchemaInvalid, "auth: malformed reauth ticket hash")
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.AuthMarkReauthTicketUncertain(ctx, tokenHash)
		if err != nil {
			return fmt.Errorf("auth: mark reauth ticket uncertain: %w", err)
		}
		if n != 1 {
			stored, readErr := q.AuthGetReauthTicket(ctx, tokenHash)
			if readErr != nil {
				return fmt.Errorf("auth: inspect reauth ticket after uncertain mark: %w", readErr)
			}
			if stored.State == reauthUncertain {
				return nil
			}
			return errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("auth: marking reauth ticket uncertain affected %d rows; stored state is %s", n, stored.State))
		}
		stored, err := q.AuthGetReauthTicket(ctx, tokenHash)
		if err != nil {
			return fmt.Errorf("auth: read back uncertain reauth ticket: %w", err)
		}
		if stored.State != reauthUncertain {
			return errs.E(errs.CodeInternal, "auth: uncertain reauth ticket read-back disagrees with the accepted transition")
		}
		return nil
	})
}

// CompleteReauthTicket consumes a reservation only after the operation's
// outcome is known. Callers leave an uncertain effect RESERVED.
func (s *Store) CompleteReauthTicket(ctx context.Context, tokenHash string) error {
	if !validReauthHash(tokenHash) {
		return errs.E(errs.CodeSchemaInvalid, "auth: malformed reauth ticket hash")
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.AuthCompleteReauthTicket(ctx, tokenHash)
		if err != nil {
			return fmt.Errorf("auth: consume reauth ticket: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("auth: consuming reauth ticket affected %d rows, want 1", n))
		}
		stored, err := q.AuthGetReauthTicket(ctx, tokenHash)
		if err != nil {
			return fmt.Errorf("auth: read back consumed reauth ticket: %w", err)
		}
		if stored.State != reauthConsumed {
			return errs.E(errs.CodeInternal, "auth: reauth ticket read-back did not confirm consumption")
		}
		return nil
	})
}

func validateReauthTicket(ticket ReauthTicket) error {
	binding := ReauthTicketBinding{
		TokenHash:        ticket.TokenHash,
		PrincipalUID:     ticket.PrincipalUID,
		SessionTokenHash: ticket.SessionTokenHash,
		Operation:        ticket.Operation,
		Target:           ticket.Target,
		IntentDigest:     ticket.IntentDigest,
	}
	if err := validateReauthBinding(binding); err != nil {
		return err
	}
	if ticket.CreatedAt.IsZero() || !ticket.ExpiresAt.After(ticket.CreatedAt) || ticket.ExpiresAt.Sub(ticket.CreatedAt) > ReauthTicketTTL {
		return errs.E(errs.CodeSchemaInvalid, "auth: reauth ticket expiry must be within five minutes")
	}
	return nil
}

func validateReauthBinding(binding ReauthTicketBinding) error {
	switch {
	case !validReauthHash(binding.TokenHash), !validReauthHash(binding.SessionTokenHash), !validReauthHash(binding.IntentDigest):
		return errs.E(errs.CodeSchemaInvalid, "auth: malformed reauth ticket binding hash")
	case strings.TrimSpace(binding.PrincipalUID) == "":
		return errs.E(errs.CodeSchemaInvalid, "auth: reauth ticket principal is required")
	case len(binding.Operation) == 0 || len(binding.Operation) > 128:
		return errs.E(errs.CodeSchemaInvalid, "auth: reauth ticket operation length is invalid")
	case len(binding.Target) == 0 || len(binding.Target) > 512:
		return errs.E(errs.CodeSchemaInvalid, "auth: reauth ticket target length is invalid")
	}
	return nil
}

func validReauthHash(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func reauthRowMatches(row opdb.IdentityReauthTicket, ticket ReauthTicket) bool {
	return row.TokenHash == ticket.TokenHash && row.PrincipalUid == ticket.PrincipalUID &&
		row.SessionTokenHash == ticket.SessionTokenHash && row.Operation == ticket.Operation &&
		row.Target == ticket.Target && row.IntentDigest == ticket.IntentDigest &&
		row.CreatedAt == jsonx.FormatTime(ticket.CreatedAt.UTC()) && row.ExpiresAt == jsonx.FormatTime(ticket.ExpiresAt.UTC())
}

func reauthRowMatchesBinding(row opdb.IdentityReauthTicket, binding ReauthTicketBinding) bool {
	return row.TokenHash == binding.TokenHash && row.PrincipalUid == binding.PrincipalUID &&
		row.SessionTokenHash == binding.SessionTokenHash && row.Operation == binding.Operation &&
		row.Target == binding.Target && row.IntentDigest == binding.IntentDigest
}

// RecoverStaleReauthReservations is the boot-time crash sweep (naslo-hm8g):
// a RESERVED row means a sensitive mutation had consumed its ticket and the
// process died before settling. The control DB's single-holder flock
// guarantees no mutation of this process is in flight at assembly time, so
// every surviving RESERVED row is definitionally stale and its outcome is
// unknown — it is marked UNCERTAIN (the honest state), which keeps the
// observe-before-retry discipline intact while unblocking the same-session
// supersede path. Read-back: no RESERVED row may remain.
func (s *Store) RecoverStaleReauthReservations(ctx context.Context) (int, error) {
	var swept int64
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.AuthSweepStaleReauthReservations(ctx)
		if err != nil {
			return fmt.Errorf("auth: sweep stale reauth reservations: %w", err)
		}
		swept = n
		remaining, err := q.AuthCountStaleReauthReservations(ctx)
		if err != nil {
			return fmt.Errorf("auth: read back stale reauth reservation sweep: %w", err)
		}
		if remaining != 0 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: stale reauth sweep left %d RESERVED row(s)", remaining))
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(swept), nil
}
