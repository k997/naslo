package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

func TestManagedConfigBaselinePersistsAcrossDatabaseReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.db")
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ctx := context.Background()
	managedPath := filepath.Join(dir, "smb.conf")

	if _, found, err := db.ManagedConfigBaseline(ctx, ManagedConfigSMB, managedPath); err != nil || found {
		t.Fatalf("initial baseline = (found=%t, err=%v), want absent", found, err)
	}
	if err := db.SaveManagedConfigBaseline(ctx, ManagedConfigSMB, managedPath, "sha256:first"); err != nil {
		t.Fatalf("save initial baseline: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(Config{Path: path})
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got, found, err := reopened.ManagedConfigBaseline(ctx, ManagedConfigSMB, managedPath); err != nil || !found || got != "sha256:first" {
		t.Fatalf("reopened baseline = (%q, found=%t, err=%v), want persisted sha256:first", got, found, err)
	}
	if err := reopened.SaveManagedConfigBaseline(ctx, ManagedConfigSMB, managedPath, "sha256:second"); err != nil {
		t.Fatalf("advance baseline: %v", err)
	}
	if got, found, err := reopened.ManagedConfigBaseline(ctx, ManagedConfigSMB, managedPath); err != nil || !found || got != "sha256:second" {
		t.Fatalf("updated baseline = (%q, found=%t, err=%v), want sha256:second", got, found, err)
	}
}

func TestManagedConfigBaselineRejectsInvalidKeys(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	for _, tc := range []struct {
		provider string
		path     string
	}{
		{provider: "unknown", path: "/etc/naslo.conf"},
		{provider: ManagedConfigSMB, path: "  "},
	} {
		if err := db.SaveManagedConfigBaseline(ctx, tc.provider, tc.path, "sha256:valid"); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("save invalid key (%q,%q) = %v, want SCHEMA_INVALID", tc.provider, tc.path, err)
		}
	}
	if err := db.SaveManagedConfigBaseline(ctx, ManagedConfigSMB, "/etc/naslo.conf", " "); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("save empty fingerprint = %v, want SCHEMA_INVALID", err)
	}
}
