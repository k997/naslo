package auth

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/identity"
)

// D-12 pin (docs/audit/nexora/reports/identity-1.md; naslo rule: 贵计算事务外,
// docs/lessons/identity-security.md §2): the write half of a credential
// change receives a credential derived BEFORE the write and stores it
// verbatim. HashPassword draws a fresh 16-byte CSPRNG salt on every call,
// so the sealed material being EXACTLY the pre-derived PHC string is the
// strict-equality proof that no second derivation ran inside the write half
// — a re-derivation could never reproduce another call's salt, hence never
// its hash bytes.
func TestEstablishDerivedCredentialAuditedWritesPreDerivedHashWithoutRederiving(t *testing.T) {
	w := newTestWorld(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p, _ := w.s.Authenticate(w.s.AdminToken())

	// The derivation the caller owes: OUTSIDE the write transaction —
	// pure CPU, no store lock, no I/O.
	prepared, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive outside the transaction: %v", err)
	}

	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, prepared, now, seedAuditActor); err != nil {
		t.Fatalf("audited establish: %v", err)
	}
	// 写后必观察:开封读到的是派生时那串 PHC(逐字节)——写半边没有再派生。
	stored := sealedHashOf(t, w, p.UID)
	if stored != prepared.Hash() {
		t.Fatalf("store hash was re-derived inside the write half:\n got  %q\n want %q (the pre-derived PHC)",
			stored, prepared.Hash())
	}
	// Functional: the pre-derived credential is the one in force.
	if got, epoch, ok := w.s.AuthenticatePassword(w.ctx, "admin", testPassword); !ok || got.UID != p.UID || epoch != 1 {
		t.Fatalf("login with the pre-derived credential failed (p=%+v epoch=%d ok=%v)", got, epoch, ok)
	}
}

// TestCredentialMaterialNeverWrittenToFile is the naslo-avp 材料死亡钉:
// after a password set/reset, the principals.json file content contains NO
// credential material (no PHC substring, no credential field) — the material
// lives only in the sealed DB blob.
func TestCredentialMaterialNeverWrittenToFile(t *testing.T) {
	w := newTestWorld(t)
	p, _ := w.s.Authenticate(w.s.AdminToken())
	prepared, err := DeriveCredential(testPassword)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, prepared, time.Now(), seedAuditActor); err != nil {
		t.Fatalf("audited establish: %v", err)
	}
	// 再改一次密:文件重写后依然不含新 PHC。
	second, err := DeriveCredential("another fine password indeed")
	if err != nil {
		t.Fatalf("derive 2: %v", err)
	}
	if _, _, err := w.s.EstablishDerivedCredentialAudited(w.ctx, p.UID, second, time.Now(), seedAuditActor); err != nil {
		t.Fatalf("audited reset: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(w.dir, PrincipalsFileName))
	if err != nil {
		t.Fatalf("read principals file: %v", err)
	}
	doc := string(raw)
	for _, banned := range []string{prepared.Hash(), second.Hash(), `"credential"`, `"totp"`, `"rights"`, `"state"`} {
		if strings.Contains(doc, banned) {
			t.Fatalf("principals.json carries material %q after the migration:\n%s", banned, doc)
		}
	}
}

// sealedHashOf opens the sealed password material for uid — the persisted
// fact, not the in-memory copy.
func sealedHashOf(t *testing.T, w *testWorld, uid string) string {
	t.Helper()
	phc, err := identity.OpenSecret(context.Background(), w.db, w.mk, passwordRef(uid), purposePassword)
	if err != nil {
		t.Fatalf("open sealed material of %s: %v", uid, err)
	}
	return string(phc)
}
