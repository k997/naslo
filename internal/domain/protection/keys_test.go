package protection

import (
	"strings"
	"testing"
)

func TestRunKeyAndPointUIDDeterminism(t *testing.T) {
	task := "bkt-abcdefghijklmnopqrstuv"
	runKey := RunKeyForSlot(task, "20261005")
	if runKey != task+"@20261005" {
		t.Fatalf("RunKeyForSlot = %s", runKey)
	}
	uid1 := PointUIDFor(runKey)
	uid2 := PointUIDFor(runKey)
	if uid1 != uid2 {
		t.Fatal("PointUIDFor is not deterministic")
	}
	if !pointUIDWellFormed(uid1) {
		t.Fatalf("point uid %s is malformed (want bpt-+24 hex)", uid1)
	}
	if PointUIDFor(task+"@20261006") == uid1 {
		t.Fatal("different slots derived the same point uid")
	}
	tag := TagFor(uid1)
	if !strings.HasPrefix(tag, "naslo:point:"+pointUIDPrefix) {
		t.Fatalf("tag %s is outside the product tag vocabulary", tag)
	}
	// The engine tag grammar (providers/restic tagValue) allows ':', '@',
	// '-', '.', '_', alphanumerics — the derived tag stays inside it.
	for _, c := range tag {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == ':' || c == '-' || c == '_' || c == '.' || c == '@' || c == '+':
		default:
			t.Fatalf("tag %s carries byte %q outside the tag grammar", tag, c)
		}
	}
}

func TestManualRunKeyUniqueness(t *testing.T) {
	task := "bkt-abcdefghijklmnopqrstuv"
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		k := NewManualRunKey(task)
		if seen[k] {
			t.Fatalf("manual run key %s repeated", k)
		}
		seen[k] = true
		if !strings.HasPrefix(k, task+"@manual-") {
			t.Fatalf("manual run key %s is outside its shape", k)
		}
	}
}

func TestTaskUIDShape(t *testing.T) {
	uid := NewTaskUID()
	if !taskUIDWellFormed(uid) {
		t.Fatalf("task uid %s is malformed", uid)
	}
	for _, bad := range []string{"", "bkt-", "bkt-short", "xyz-abcdefghijklmnopqrstuv", "bkt-abcdefghijklmnopqrstuvw"} {
		if taskUIDWellFormed(bad) {
			t.Errorf("taskUIDWellFormed(%q) = true, want false", bad)
		}
	}
}

func TestPointUIDWellFormedGate(t *testing.T) {
	for _, bad := range []string{"", "bpt-", "bpt-00", "BPT-" + strings.Repeat("0", 24), "bpt-" + strings.Repeat("g", 24)} {
		if pointUIDWellFormed(bad) {
			t.Errorf("pointUIDWellFormed(%q) = true, want false", bad)
		}
	}
}

func TestBackupDomain(t *testing.T) {
	// hierarchical ancestor matching (internal/operation) keeps run and GC
	// of one task mutually exclusive while different tasks stay independent;
	// here only the shape is pinned.
	if BackupDomain("bkt-a") != "protection.backup.bkt-a" {
		t.Fatal("unexpected domain shape")
	}
}
