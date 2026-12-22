package instance

// 登记契约测试(naslo-lim.1 验收):
//   - 同一真实实例经多入口发现只登记一次(§3.2):同 Provider 同指纹的
//     二次 Register 必须 Reused 且同 ID;
//   - 实例级操作作用于唯一实体:Resolve 按稳定 ID 寻址唯一行;
//   - 创建归属随首登钉住,后续入口的归属声明不改写既有行。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestRegisterDedupesSameInstanceAcrossEntrances(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// 两个发现入口(装配注入的两份 Spec)指向同一真实实例:同 Provider
	// 同指纹。指纹相等是 Provider 的出示责任;登记面只认「同 Provider
	// 同指纹 = 同一登记」。
	entranceA := Spec{Provider: "smb", BackendIdentity: "smb-cfg-v1:aaaa", Creation: CreationNASCreated, CreationMarker: "marker-1"}
	entranceB := entranceA // 另一入口,同一实例证据。

	recA, outcomeA, err := Register(ctx, db, entranceA)
	if err != nil {
		t.Fatalf("register via entrance A: %v", err)
	}
	if outcomeA != OutcomeRegistered {
		t.Fatalf("first registration outcome = %q, want Registered", outcomeA)
	}
	recB, outcomeB, err := Register(ctx, db, entranceB)
	if err != nil {
		t.Fatalf("register via entrance B (same real instance): %v", err)
	}
	if outcomeB != OutcomeReused {
		t.Fatalf("second entrance outcome = %q, want Reused: the same real instance discovered through another entrance must reuse one registration (architecture.md §3.2)", outcomeB)
	}
	if recB.UID != recA.UID {
		t.Fatalf("second entrance minted a different instance id %s, want the registered %s", recB.UID, recA.UID)
	}
	rows, err := List(ctx, db)
	if err != nil {
		t.Fatalf("list registrations: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("List returned %d registrations, want 1: one real instance, one registration", len(rows))
	}
	// 唯一实体:稳定 ID 寻址到的就是那一行。
	got, err := Resolve(ctx, db, recA.UID)
	if err != nil {
		t.Fatalf("resolve %s: %v", recA.UID, err)
	}
	if got.BackendIdentity != entranceA.BackendIdentity || got.Provider != "smb" {
		t.Fatalf("resolved record = %+v, want the registered identity", got)
	}
}

func TestRegisterAttributionStickyAcrossEntrances(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	first := Spec{Provider: "smb", BackendIdentity: "fp-1", Creation: CreationExternal}
	rec, _, err := Register(ctx, db, first)
	if err != nil {
		t.Fatalf("register external: %v", err)
	}
	// 后续入口声称同一实例是 NAS-created:归属不改写——改归属不是发现
	// 的副产物(§3.2:导入不自动写入标识)。
	_, outcome, err := Register(ctx, db, Spec{Provider: "smb", BackendIdentity: "fp-1", Creation: CreationNASCreated, CreationMarker: "m"})
	if err != nil {
		t.Fatalf("re-register with different attribution: %v", err)
	}
	if outcome != OutcomeReused {
		t.Fatalf("outcome = %q, want Reused", outcome)
	}
	got, err := Resolve(ctx, db, rec.UID)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.Creation != CreationExternal || got.CreationMarker != "" {
		t.Fatalf("attribution drifted to %s/%q: first registration must stay sticky", got.Creation, got.CreationMarker)
	}
}

func TestRegisterValidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	cases := []struct {
		name string
		spec Spec
	}{
		{"empty provider", Spec{Provider: "", BackendIdentity: "fp"}},
		{"uppercase provider", Spec{Provider: "SMB", BackendIdentity: "fp"}},
		{"provider with punctuation", Spec{Provider: "smb/dev", BackendIdentity: "fp"}},
		{"empty fingerprint", Spec{Provider: "smb", BackendIdentity: "  "}},
		{"oversize fingerprint", Spec{Provider: "smb", BackendIdentity: strings.Repeat("x", 257)}},
		{"external with creation marker", Spec{Provider: "smb", BackendIdentity: "fp", Creation: CreationExternal, CreationMarker: "m"}},
		{"unknown creation", Spec{Provider: "smb", BackendIdentity: "fp", Creation: Creation("Imported")}},
		{"oversize marker", Spec{Provider: "smb", BackendIdentity: "fp", Creation: CreationNASCreated, CreationMarker: strings.Repeat("m", 257)}},
	}
	for _, tc := range cases {
		_, _, err := Register(ctx, db, tc.spec)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
	// NASCreated 允许空标识(标识可选)。
	if _, _, err := Register(ctx, db, Spec{Provider: "smb", BackendIdentity: "fp-ok", Creation: CreationNASCreated}); err != nil {
		t.Fatalf("NASCreated without marker: %v", err)
	}
}

func TestResolveUnknownInstance(t *testing.T) {
	db := mustOpenDB(t)
	if _, err := Resolve(context.Background(), db, "pin-notreal"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("resolve unknown: err = %v, want typed NOT_FOUND", err)
	}
}

func TestListDeterministicOrder(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	for _, s := range []Spec{
		{Provider: "smb", BackendIdentity: "fp-b"},
		{Provider: "nfs", BackendIdentity: "fp-a"},
		{Provider: "smb", BackendIdentity: "fp-a"},
	} {
		if _, _, err := Register(ctx, db, s); err != nil {
			t.Fatalf("register %+v: %v", s, err)
		}
	}
	rows, err := List(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("list returned %d rows, want 3", len(rows))
	}
	// 确定性 = 两次调用逐行相等(序按 provider, id 稳定),且集合正确。
	again, err := List(ctx, db)
	if err != nil {
		t.Fatalf("list again: %v", err)
	}
	seen := map[string]bool{}
	for i := range rows {
		if rows[i].UID != again[i].UID {
			t.Fatalf("row %d drifted between calls: %s vs %s (order must be deterministic)", i, rows[i].UID, again[i].UID)
		}
		seen[rows[i].Provider+":"+rows[i].BackendIdentity] = true
	}
	for _, w := range []string{"nfs:fp-a", "smb:fp-a", "smb:fp-b"} {
		if !seen[w] {
			t.Fatalf("list is missing %q", w)
		}
	}
}

func TestMigrationDDLPinsVocabulary(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	const thirtyChars = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" // CHECK 只钉定宽 30
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO provider_instances
			 (id, provider, backend_identity, creation, creation_marker,
			  identity_state, observed_identity, dispute_reason, created_at, updated_at)
			 VALUES ('pin-ddlviol', 'smb', 'fp', 'Imported', '',
			         'Confirmed', '', '', ?, ?)`, thirtyChars, thirtyChars)
		return err
	})
	if err == nil {
		t.Fatal("creation vocabulary violation accepted by DDL: the closed word list must be pinned in the schema")
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO provider_instances
			 (id, provider, backend_identity, creation, creation_marker,
			  identity_state, observed_identity, dispute_reason, created_at, updated_at)
			 VALUES ('pin-ddlvio2', 'smb', 'fp', 'External', 'm',
			         'Confirmed', '', '', ?, ?)`, thirtyChars, thirtyChars)
		return err
	})
	if err == nil {
		t.Fatal("external instance carrying a creation marker accepted by DDL: import never writes creation marks (architecture.md §3.2)")
	}
}
