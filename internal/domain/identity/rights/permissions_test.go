package rights

import (
	"testing"

	"naslo/internal/errs"
)

func TestProductAccessVocabulary(t *testing.T) {
	for _, access := range []string{"RW", "RO", "DENY"} {
		if err := ValidateProductAccess(access); err != nil {
			t.Fatalf("%s refused: %v", access, err)
		}
	}
	if err := ValidateProductAccess("rw"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("lowercase access err = %v, want SCHEMA_INVALID", err)
	}
}

func TestDisplayPermissionVocabulary(t *testing.T) {
	got := []DisplayPermission{DisplayReadWrite, DisplayReadOnly, DisplayNone, DisplayDeny}
	want := []DisplayPermission{"RW", "RO", "NONE", "DENY"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("display word %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestManagementRightsVocabulary(t *testing.T) {
	if RightManageSystem != "system.manage" {
		t.Fatalf("RightManageSystem = %q, want %q", RightManageSystem, "system.manage")
	}
	if RightManageMedia != "media.manage" {
		t.Fatalf("RightManageMedia = %q, want %q", RightManageMedia, "media.manage")
	}
	if RightManagePhotos != "photos.manage" {
		t.Fatalf("RightManagePhotos = %q, want %q", RightManagePhotos, "photos.manage")
	}
	if RightManageSystem == RightManageMedia || RightManageSystem == RightManagePhotos || RightManageMedia == RightManagePhotos {
		t.Fatal("system and app management rights must stay distinct")
	}
}
