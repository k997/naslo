package migrations

// 注册表连续性校验(CI 门):版本链 1..N 连续、无缺口、无重复、单调
// 递增。旧仓 v22 撞号重编号的事故类在这里被测试挡下
// (docs/lessons/persistence.md §5)。

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestChainContinuous pins the registry contract: the chain starts at 1,
// ascends strictly by 1 with no gaps, duplicates or renumbered history, and
// every migration carries executable SQL.
func TestChainContinuous(t *testing.T) {
	chain := Chain()
	if len(chain) == 0 {
		t.Fatal("migration chain is empty; v1 baseline must always be registered")
	}
	want := int64(1)
	for i, m := range chain {
		if m.Version != want {
			t.Fatalf("chain[%d].Version = %d, want %d: chain must be 1..N consecutive (no gaps, no duplicates, no renumbering)",
				i, m.Version, want)
		}
		if strings.TrimSpace(m.SQL) == "" {
			t.Fatalf("migration v%d has empty SQL", m.Version)
		}
		want++
	}
	if got := CurrentVersion(); got != chain[len(chain)-1].Version {
		t.Fatalf("CurrentVersion() = %d, want %d (the sorted chain tail)", got, chain[len(chain)-1].Version)
	}
}

// TestChainIsSortedDefensiveCopy: Chain returns versions in ascending order
// regardless of file registration order, and mutating the returned slice
// cannot corrupt the registry.
func TestChainIsSortedDefensiveCopy(t *testing.T) {
	chain := Chain()
	if len(chain) < 2 {
		t.Fatalf("chain has %d entries, want at least 2 (v1 baseline + one append-only step)", len(chain))
	}
	for i := 1; i < len(chain); i++ {
		if chain[i].Version <= chain[i-1].Version {
			t.Fatalf("chain not strictly ascending at index %d: %d then %d",
				i, chain[i-1].Version, chain[i].Version)
		}
	}
	// Mutating the copy must not affect the registry.
	chain[0].Version = -1
	chain[0].SQL = "corrupted"
	fresh := Chain()
	if fresh[0].Version != 1 {
		t.Fatalf("registry leaked through the defensive copy: chain[0].Version = %d, want 1", fresh[0].Version)
	}
	if strings.Contains(fresh[0].SQL, "corrupted") {
		t.Fatal("registry leaked through the defensive copy: chain[0].SQL was overwritten")
	}
}

// TestDuplicateVersionPanics: registering the same version twice must fail
// loudly at registration time, not silently skip a step at bootstrap. The
// registry snapshot is restored afterwards so the test never pollutes the
// real chain.
func TestDuplicateVersionPanics(t *testing.T) {
	prev := all
	t.Cleanup(func() { all = prev })
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("duplicate registration did not panic")
		}
		if !strings.Contains(fmt.Sprint(r), "duplicate version") {
			t.Fatalf("panic = %v, want a duplicate-version panic", r)
		}
	}()
	register(Migration{Version: 99, SQL: "SELECT 1"})
	register(Migration{Version: 99, SQL: "SELECT 2"})
}

func TestV052SchemaSnapshotMatchesMigration(t *testing.T) {
	var migration string
	for _, m := range Chain() {
		if m.Version == 52 {
			migration = m.SQL
			break
		}
	}
	if migration == "" {
		t.Fatal("migration v52 missing from the chain")
	}
	snapshot, err := os.ReadFile("../schema/v052.sql")
	if err != nil {
		t.Fatalf("read v052 schema snapshot: %v", err)
	}
	if got, want := strings.TrimSpace(string(snapshot)), strings.TrimSpace(migration)+";"; got != want {
		t.Fatal("schema/v052.sql does not match the registered v052 migration")
	}
}

func TestV060SchemaSnapshotMatchesMigration(t *testing.T) {
	var migration string
	for _, m := range Chain() {
		if m.Version == 60 {
			migration = m.SQL
			break
		}
	}
	if migration == "" {
		t.Fatal("migration v60 missing from the chain")
	}
	snapshot, err := os.ReadFile("../schema/v060.sql")
	if err != nil {
		t.Fatalf("read v060 schema snapshot: %v", err)
	}
	if got, want := strings.TrimSpace(string(snapshot)), strings.TrimSpace(migration)+";"; got != want {
		t.Fatal("schema/v060.sql does not match the registered v060 migration")
	}
}

func TestV062SchemaSnapshotMatchesMigration(t *testing.T) {
	var migration string
	for _, m := range Chain() {
		if m.Version == 62 {
			migration = m.SQL
			break
		}
	}
	if migration == "" {
		t.Fatal("migration v62 missing from the chain")
	}
	snapshot, err := os.ReadFile("../schema/v062.sql")
	if err != nil {
		t.Fatalf("read v062 schema snapshot: %v", err)
	}
	if got, want := strings.TrimSpace(string(snapshot)), strings.TrimSpace(migration)+";"; got != want {
		t.Fatal("schema/v062.sql does not match the registered v062 migration")
	}
}
