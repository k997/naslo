package sessionchange

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func TestPublicationAndRevocationRejectStaleBinding(t *testing.T) {
	for _, kind := range []string{"jellyfin", "immich"} {
		t.Run(kind, func(t *testing.T) {
			db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			store := Store{DB: db, Kind: kind}
			ctx := context.Background()
			c := Change{Kind: kind, SessionID: "internal-session-hash", OperationUid: "op-first", AppInstanceUid: "app-1", PrincipalUid: "principal-1", BackendUserID: "backend-user", NewRef: "sealed-first", Phase: "READY", UpdatedAt: "2026-10-14T00:00:00.000000000Z"}
			if err := store.Start(ctx, c); err != nil {
				t.Fatal(err)
			}
			if err := store.Publish(ctx, c); err != nil {
				t.Fatal(err)
			}
			if err := store.Complete(ctx, c); err != nil {
				t.Fatal(err)
			}
			next := c
			next.OperationUid = "op-second"
			next.OldRef = c.NewRef
			next.NewRef = "sealed-second"
			if err := store.Start(ctx, next); err != nil {
				t.Fatal(err)
			}
			if err := store.Publish(ctx, next); err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteBinding(ctx, c.SessionID, c.NewRef); !errs.Is(err, errs.CodeAlreadyExists) {
				t.Fatalf("stale revoke accepted: %v", err)
			}
			if err := store.Publish(ctx, c); !errs.Is(err, errs.CodeAlreadyExists) {
				t.Fatalf("stale publication accepted: %v", err)
			}
			// Retry of an observed publication is idempotent for the same operation.
			if err := store.Publish(ctx, next); err != nil {
				t.Fatal(err)
			}
			revoking, err := store.Phase(ctx, next, "REVOKING")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Phase(ctx, next, "READY"); !errs.Is(err, errs.CodeAlreadyExists) {
				t.Fatalf("stale recovery overwrote revocation phase: %v", err)
			}
			if err := store.Complete(ctx, next); !errs.Is(err, errs.CodeAlreadyExists) {
				t.Fatalf("stale recovery removed revocation intent: %v", err)
			}
			if err := store.Publish(ctx, next); !errs.Is(err, errs.CodeAlreadyExists) {
				t.Fatalf("recovery published through a revocation: %v", err)
			}
			if err := store.DeleteBinding(ctx, next.SessionID, next.NewRef); err != nil {
				t.Fatal(err)
			}
			if err := store.Complete(ctx, revoking); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type uncertainDB struct {
	DB
	afterCommit bool
	readError   bool
}

func (d uncertainDB) Mutate(ctx context.Context, fn func(*sql.Tx) error) error {
	if err := d.DB.Mutate(ctx, fn); err != nil {
		return err
	}
	if d.afterCommit {
		return fmt.Errorf("injected lost write acknowledgement after committed transaction")
	}
	return nil
}
func (d uncertainDB) Read(ctx context.Context, fn func(sqlite.Querier) error) error {
	if d.readError {
		return fmt.Errorf("injected readback unavailable")
	}
	return d.DB.Read(ctx, fn)
}

func TestPublicationReconcilesCommittedWritesByReadback(t *testing.T) {
	for _, kind := range []string{"jellyfin", "immich"} {
		t.Run(kind, func(t *testing.T) {
			db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx := context.Background()
			c := Change{Kind: kind, SessionID: "session-hash", OperationUid: "operation", AppInstanceUid: "app", PrincipalUid: "principal", BackendUserID: "user", NewRef: "sealed-ref", Phase: "READY", UpdatedAt: "2026-10-14T00:00:00.000000000Z"}
			store := Store{DB: uncertainDB{DB: db, afterCommit: true}, Kind: kind}
			if err := store.Start(ctx, c); err != nil {
				t.Fatal(err)
			}
			blocked := Store{DB: uncertainDB{DB: db, readError: true}, Kind: kind}
			if err := blocked.Publish(ctx, c); err == nil {
				t.Fatal("publication reported success without readable state")
			}
			// Restore only observation; the committed new binding and journal are
			// sufficient to reconcile, with no new backend authentication.
			observed, err := (Store{DB: db, Kind: kind}).Get(ctx, c.SessionID)
			if err != nil || observed != c {
				t.Fatalf("pending publication references lost: %+v %v", observed, err)
			}
			if err := store.Publish(ctx, c); err != nil {
				t.Fatal(err)
			}
			if err := store.Complete(ctx, c); err != nil {
				t.Fatal(err)
			}
		})
	}
}
