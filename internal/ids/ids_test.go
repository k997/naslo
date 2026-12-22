package ids

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestNewUIDShapeAndUniqueness(t *testing.T) {
	// uid = prefix + 22 char base64url of 16 crypto-random bytes.
	prefixes := []string{"sp-", "sh-", "usr-", "grp-", "app-", "op-", "bkp-", "sync-"}
	seen := make(map[string]bool, len(prefixes)*1000)
	for _, prefix := range prefixes {
		for i := 0; i < 1000; i++ {
			uid := NewUID(prefix)
			if !strings.HasPrefix(uid, prefix) {
				t.Fatalf("uid %q lacks prefix %q", uid, prefix)
			}
			body := uid[len(prefix):]
			if len(body) != 22 {
				t.Fatalf("uid body length = %d, want 22 (16 bytes base64url)", len(body))
			}
			if strings.ContainsAny(body, "+/") {
				t.Fatalf("uid body %q is not raw URL-safe base64", body)
			}
			if seen[uid] {
				t.Fatalf("uid collision %q over %d draws", uid, len(prefixes)*1000)
			}
			seen[uid] = true
		}
	}
}

func TestNewUIDPrefixGuard(t *testing.T) {
	for _, bad := range []string{"", "SP-", "sp", "sp--", "a b-", "空间-"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("NewUID(%q) must panic on an invalid prefix", bad)
				}
			}()
			NewUID(bad)
		}()
	}
}

func TestNewHexShape(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		h := NewHex(16)
		if len(h) != 32 {
			t.Fatalf("NewHex(16) length = %d, want 32 hex chars", len(h))
		}
		if _, err := hex.DecodeString(h); err != nil {
			t.Fatalf("NewHex(16) %q is not hex: %v", h, err)
		}
		if strings.ToLower(h) != h {
			t.Fatalf("NewHex must be lowercase: %q", h)
		}
		if seen[h] {
			t.Fatalf("NewHex collision over 1000 draws: %q", h)
		}
		seen[h] = true
	}
}
