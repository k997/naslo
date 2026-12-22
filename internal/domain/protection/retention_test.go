package protection

import (
	"strings"
	"testing"
	"time"
)

func TestParseRetentionVocabulary(t *testing.T) {
	valid := map[string]Retention{
		`{}`:              {},
		`{"keepLast":1}`:  {KeepLast: 1},
		`{"keepLast":30}`: {KeepLast: 30},
	}
	for raw, want := range valid {
		got, err := ParseRetention([]byte(raw))
		if err != nil {
			t.Errorf("ParseRetention(%s) = %v, want nil", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseRetention(%s) = %+v, want %+v", raw, got, want)
		}
	}
	invalid := []string{
		``,
		`null`,
		`{"keepLast":-1}`,
		`{"maxAgeDays":7}`,            // unexplainable word
		`{"keepLast":1,"keepLast":2}`, // duplicate keys
		`{"keepLast":"3"}`,            // type drift
	}
	for _, raw := range invalid {
		if _, err := ParseRetention([]byte(raw)); err == nil {
			t.Errorf("ParseRetention(%s) accepted", raw)
		}
	}
}

func TestRetentionEnabled(t *testing.T) {
	if (Retention{}).Enabled() {
		t.Error("zero retention reported enabled")
	}
	if !(Retention{KeepLast: 1}).Enabled() {
		t.Error("keepLast=1 reported disabled")
	}
}

// pointFactory builds ledger-shaped rows for the pure decision tests.
func pointFactory(state, accessibility, integrity string) func(at time.Time, id string) RecoveryPoint {
	return func(at time.Time, id string) RecoveryPoint {
		return RecoveryPoint{
			UID:           "bpt-" + strings.Repeat("0", 20) + id,
			SnapshotID:    id,
			State:         state,
			Accessibility: accessibility,
			Integrity:     integrity,
			CapturedAt:    at.Format(time.RFC3339Nano),
		}
	}
}

// TestDecideGCCandidatesDamagedExcluded is acceptance leg three (票面):
// 受损点不充数不成为删除候选.
func TestDecideGCCandidatesDamagedExcluded(t *testing.T) {
	healthy := pointFactory(PointStateActive, PointAccessibilityPresent, PointIntegrityHealthy)
	damaged := pointFactory(PointStateActive, PointAccessibilityPresent, PointIntegrityDamaged)
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	id := func(i int) string { return strings.Repeat("a", 63) + string(rune('a'+i)) }

	t.Run("damaged does not fill the floor", func(t *testing.T) {
		points := []RecoveryPoint{
			healthy(base.Add(1*time.Hour), id(0)),
			damaged(base.Add(2*time.Hour), id(1)), // newest, but damaged
			healthy(base.Add(3*time.Hour), id(2)),
		}
		// keepLast=2: only ONE healthy point is eligible; the damaged
		// newest must not push the older healthy point out of the floor.
		got := DecideGCCandidates(points, 2)
		if len(got) != 0 {
			t.Fatalf("damaged point filled the floor: candidates = %+v", got)
		}
	})

	t.Run("damaged never becomes a candidate", func(t *testing.T) {
		points := []RecoveryPoint{
			damaged(base.Add(1*time.Hour), id(0)),
			healthy(base.Add(2*time.Hour), id(1)),
			healthy(base.Add(3*time.Hour), id(2)),
			healthy(base.Add(4*time.Hour), id(3)),
		}
		got := DecideGCCandidates(points, 1)
		if len(got) != 2 {
			t.Fatalf("candidates = %d, want 2 (the two older healthy points)", len(got))
		}
		for _, p := range got {
			if p.Integrity == PointIntegrityDamaged {
				t.Fatalf("damaged point %s became a deletion candidate", p.SnapshotID)
			}
		}
		if got[0].SnapshotID != id(1) || got[1].SnapshotID != id(2) {
			t.Fatalf("candidates = [%s,%s], want [%s,%s] (oldest healthy first)",
				got[0].SnapshotID, got[1].SnapshotID, id(1), id(2))
		}
	})

	t.Run("missing and removed points are invisible to the decision", func(t *testing.T) {
		missing := pointFactory(PointStateActive, PointAccessibilityMissing, PointIntegrityHealthy)
		removed := pointFactory(PointStateRemoved, PointAccessibilityMissing, PointIntegrityHealthy)
		points := []RecoveryPoint{
			missing(base.Add(1*time.Hour), id(0)),
			removed(base.Add(2*time.Hour), id(1)),
			healthy(base.Add(3*time.Hour), id(2)),
		}
		if got := DecideGCCandidates(points, 1); len(got) != 0 {
			t.Fatalf("missing/removed points entered the decision: %+v", got)
		}
	})

	t.Run("floor satisfied yields no candidates", func(t *testing.T) {
		points := []RecoveryPoint{
			healthy(base.Add(1*time.Hour), id(0)),
			healthy(base.Add(2*time.Hour), id(1)),
		}
		if got := DecideGCCandidates(points, 2); len(got) != 0 {
			t.Fatalf("floor not exceeded but candidates formed: %+v", got)
		}
		if got := DecideGCCandidates(points, 0); len(got) != 0 {
			t.Fatal("disabled retention formed candidates")
		}
	})
}

func TestDecidedSetDigest(t *testing.T) {
	ids := []string{"c1", "a1", "b1"}
	d1, err := DecidedSetDigest(ids)
	if err != nil {
		t.Fatal(err)
	}
	// order-insensitive (semantic equality, never byte order)
	d2, err := DecidedSetDigest([]string{"b1", "c1", "a1"})
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 || len(d1) != 64 {
		t.Fatalf("digest not order-insensitive: %s vs %s", d1, d2)
	}
	if d3, _ := DecidedSetDigest([]string{"a1", "b1"}); d3 == d1 {
		t.Fatal("different sets produced the same digest")
	}
	if d, err := DecidedSetDigest(nil); err != nil || len(d) != 64 {
		t.Fatalf("empty set digest: %q, %v", d, err)
	}
}
