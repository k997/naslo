// Package sessionchange stores the concrete Jellyfin/Immich credential change
// journal required by naslo-j0ev. Backend authentication stays in each integration.
package sessionchange

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

type DB interface {
	Read(context.Context, func(sqlite.Querier) error) error
	Mutate(context.Context, func(*sql.Tx) error) error
}

type Change = opdb.IntegrationSessionChange
type Store struct {
	DB   DB
	Kind string
}

func (s Store) List(ctx context.Context, app, principal string) ([]Change, error) {
	var changes []Change
	err := s.DB.Read(ctx, func(q sqlite.Querier) error {
		var err error
		changes, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListIntegrationSessionChangesOfPrincipal(ctx, opdb.ListIntegrationSessionChangesOfPrincipalParams{Kind: s.Kind, AppInstanceUid: app, PrincipalUid: principal})
		return err
	})
	return changes, err
}

func (s Store) Get(ctx context.Context, session string) (Change, error) {
	var c Change
	err := s.DB.Read(ctx, func(q sqlite.Querier) error {
		var err error
		c, err = opdb.New(sqlite.ReadOnly{Querier: q}).GetIntegrationSessionChange(ctx, opdb.GetIntegrationSessionChangeParams{Kind: s.Kind, SessionID: session})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c, errs.E(errs.CodeNotFound, "no pending session credential change")
	}
	return c, err
}

func (s Store) Start(ctx context.Context, c Change) error {
	if c.Kind != s.Kind || (s.Kind != "jellyfin" && s.Kind != "immich") {
		return errs.E(errs.CodeInternal, "invalid session credential journal kind")
	}
	err := s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).StartIntegrationSessionChange(ctx, opdb.StartIntegrationSessionChangeParams{Kind: c.Kind, SessionID: c.SessionID, OperationUid: c.OperationUid, AppInstanceUid: c.AppInstanceUid, PrincipalUid: c.PrincipalUid, BackendUserID: c.BackendUserID, OldRef: c.OldRef, NewRef: c.NewRef, Phase: c.Phase, UpdatedAt: c.UpdatedAt})
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict("journal creation", n)
		}
		return nil
	})
	observed, readErr := s.Get(ctx, c.SessionID)
	if readErr == nil && observed == c {
		return nil
	}
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	return conflict("journal creation readback", 0)
}

func (s Store) Phase(ctx context.Context, c Change, phase string) (Change, error) {
	err := s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SetIntegrationSessionChangePhase(ctx, opdb.SetIntegrationSessionChangePhaseParams{Phase: phase, UpdatedAt: c.UpdatedAt, Kind: s.Kind, SessionID: c.SessionID, OperationUid: c.OperationUid, ExpectedPhase: c.Phase})
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict("journal phase", n)
		}
		return nil
	})
	observed, readErr := s.Get(ctx, c.SessionID)
	c.Phase = phase
	if readErr == nil && observed == c {
		return observed, nil
	}
	if err != nil {
		return c, err
	}
	if readErr != nil {
		return c, readErr
	}
	return c, conflict("journal phase readback", 0)
}

func (s Store) Complete(ctx context.Context, c Change) error {
	err := s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteIntegrationSessionChange(ctx, opdb.DeleteIntegrationSessionChangeParams{Kind: s.Kind, SessionID: c.SessionID, OperationUid: c.OperationUid, ExpectedPhase: c.Phase})
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict("journal deletion", n)
		}
		return nil
	})
	_, readErr := s.Get(ctx, c.SessionID)
	if errs.Is(readErr, errs.CodeNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	return conflict("journal deletion readback", 0)
}

func bindingRef(ctx context.Context, q sqlite.Querier, kind, session string) (string, error) {
	if kind == "jellyfin" {
		b, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetJellyfinSessionBinding(ctx, session)
		return b.BackendSessionRef, err
	}
	if kind == "immich" {
		b, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImmichSessionBinding(ctx, session)
		return b.BackendSessionRef, err
	}
	return "", errs.E(errs.CodeInternal, "invalid session binding kind")
}

func (s Store) Publish(ctx context.Context, c Change) error {
	err := s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		current, err := opdb.New(tx).GetIntegrationSessionChange(ctx, opdb.GetIntegrationSessionChangeParams{Kind: s.Kind, SessionID: c.SessionID})
		if err != nil {
			return err
		}
		if current.OperationUid != c.OperationUid || current.Phase != "READY" {
			return conflict("journal publication ownership", 0)
		}
		ref, err := bindingRef(ctx, tx, s.Kind, c.SessionID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && ref == c.NewRef {
			return nil
		}
		if (err == nil && ref != c.OldRef) || (errors.Is(err, sql.ErrNoRows) && c.OldRef != "") {
			return conflict("binding publication version", 0)
		}
		var n int64
		if errors.Is(err, sql.ErrNoRows) && s.Kind == "jellyfin" {
			n, err = opdb.New(tx).PutJellyfinSessionBinding(ctx, opdb.PutJellyfinSessionBindingParams{SessionID: c.SessionID, AppInstanceUid: c.AppInstanceUid, PrincipalUid: c.PrincipalUid, BackendSessionRef: c.NewRef, UpdatedAt: c.UpdatedAt})
		} else if errors.Is(err, sql.ErrNoRows) && s.Kind == "immich" {
			n, err = opdb.New(tx).PutImmichSessionBinding(ctx, opdb.PutImmichSessionBindingParams{SessionID: c.SessionID, AppInstanceUid: c.AppInstanceUid, PrincipalUid: c.PrincipalUid, BackendSessionRef: c.NewRef, UpdatedAt: c.UpdatedAt})
		} else if s.Kind == "jellyfin" {
			n, err = opdb.New(tx).PublishJellyfinSessionBinding(ctx, opdb.PublishJellyfinSessionBindingParams{SessionID: c.SessionID, AppInstanceUid: c.AppInstanceUid, PrincipalUid: c.PrincipalUid, BackendSessionRef: c.NewRef, UpdatedAt: c.UpdatedAt, ExpectedRef: c.OldRef})
		} else {
			n, err = opdb.New(tx).PublishImmichSessionBinding(ctx, opdb.PublishImmichSessionBindingParams{SessionID: c.SessionID, AppInstanceUid: c.AppInstanceUid, PrincipalUid: c.PrincipalUid, BackendSessionRef: c.NewRef, UpdatedAt: c.UpdatedAt, ExpectedRef: c.OldRef})
		}
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict("binding publication", n)
		}
		ref, err = bindingRef(ctx, tx, s.Kind, c.SessionID)
		if err != nil {
			return err
		}
		if ref != c.NewRef {
			return conflict("binding publication readback", 0)
		}
		return nil
	})
	var observed string
	readErr := s.DB.Read(ctx, func(q sqlite.Querier) error {
		var e error
		observed, e = bindingRef(ctx, q, s.Kind, c.SessionID)
		return e
	})
	if readErr == nil && observed == c.NewRef {
		current, journalErr := s.Get(ctx, c.SessionID)
		if journalErr == nil && current.OperationUid == c.OperationUid && current.Phase == "READY" {
			return nil
		}
		return conflict("binding publication journal ownership readback", 0)
	}
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	return conflict("binding publication readback", 0)
}

// DeleteBinding refuses stale revocation instead of deleting a replacement.
func (s Store) DeleteBinding(ctx context.Context, session, expectedRef string) error {
	err := s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		ref, err := bindingRef(ctx, tx, s.Kind, session)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if ref != expectedRef {
			return conflict("binding revocation version", 0)
		}
		var n int64
		if s.Kind == "jellyfin" {
			n, err = opdb.New(tx).DeleteJellyfinSessionBindingIfRef(ctx, opdb.DeleteJellyfinSessionBindingIfRefParams{SessionID: session, BackendSessionRef: expectedRef})
		} else {
			n, err = opdb.New(tx).DeleteImmichSessionBindingIfRef(ctx, opdb.DeleteImmichSessionBindingIfRefParams{SessionID: session, BackendSessionRef: expectedRef})
		}
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict("binding revocation", n)
		}
		return nil
	})
	readErr := s.DB.Read(ctx, func(q sqlite.Querier) error { _, e := bindingRef(ctx, q, s.Kind, session); return e })
	if errors.Is(readErr, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	return conflict("binding revocation readback", 0)
}

func conflict(what string, n int64) error {
	return errs.E(errs.CodeAlreadyExists, fmt.Sprintf("%s did not affect exactly one accepted row", what), "rows", fmt.Sprint(n))
}
