package instance

// 身份连续性闸契约测试(naslo-lim.1 验收:身份变更触发再确认而非静默
// 重绑,§3.2 + naslo-az6 裁决):
//   - 新鲜证据与登记身份不符 → typed IDENTITY_CHANGED,登记身份永不
//     改写,行落 Disputed 并携带争执观察;
//   - 争执未销案期间原授权暂停(IDENTITY_DISPUTED);
//   - 「又观察到登记身份」不自动销案——销案只有显式 Reconfirm 一条路,
//     且认领的必须是当下争执现场的指纹;
//   - 无新鲜证据 → IDENTITY_UNVERIFIED,状态不动。

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func mustRegister(t *testing.T, db DB, spec Spec) Record {
	t.Helper()
	rec, outcome, err := Register(context.Background(), db, spec)
	if err != nil {
		t.Fatalf("register %+v: %v", spec, err)
	}
	if outcome != OutcomeRegistered {
		t.Fatalf("register outcome = %q, want Registered", outcome)
	}
	return rec
}

func mustFindRecord(t *testing.T, db DB, uid string) Record {
	t.Helper()
	rec, err := Resolve(context.Background(), db, uid)
	if err != nil {
		t.Fatalf("resolve %s: %v", uid, err)
	}
	return rec
}

func TestIdentityChangeRequiresReconfirmation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	rec := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-original", Creation: CreationNASCreated, CreationMarker: "mk"})

	// 1) 身份变更:新鲜证据 fp-rebuilt ≠ 登记 fp-original。
	_, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-rebuilt"})
	if !errs.Is(err, CodeIdentityChanged) {
		t.Fatalf("VerifyIdentity on changed identity: err = %v, want typed IDENTITY_CHANGED (silent rebinding is forbidden, architecture.md §3.2)", err)
	}
	// 2) 登记身份不得被改写;争执现场落库。
	got := mustFindRecord(t, db, rec.UID)
	if got.BackendIdentity != "fp-original" {
		t.Fatalf("registered identity was silently rebound to %q: the registered identity must never change outside explicit reconfirmation", got.BackendIdentity)
	}
	if got.IdentityState != StateDisputed {
		t.Fatalf("identity state = %q, want Disputed", got.IdentityState)
	}
	if got.ObservedIdentity != "fp-rebuilt" || got.DisputeReason != "IDENTITY_CHANGED" {
		t.Fatalf("dispute site = %q/%q, want fp-rebuilt/IDENTITY_CHANGED", got.ObservedIdentity, got.DisputeReason)
	}
	// 3) 争执未销案:原授权暂停——即使出示的仍是「新」证据。
	if _, err := AuthorizeWrite(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-rebuilt"}); !errs.Is(err, CodeIdentityDisputed) {
		t.Fatalf("AuthorizeWrite during dispute: err = %v, want typed IDENTITY_DISPUTED (original authorization paused)", err)
	}
	// 4) 面又回到登记身份:争执不自动销案(重新确认是显式动作)。
	if _, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-original"}); err != nil {
		t.Fatalf("VerifyIdentity matching the registered identity: %v", err)
	}
	if got := mustFindRecord(t, db, rec.UID); got.IdentityState != StateDisputed {
		t.Fatalf("identity state = %q after re-observing the registered identity: a dispute clears only via explicit Reconfirm", got.IdentityState)
	}
	if _, err := AuthorizeWrite(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-original"}); !errs.Is(err, CodeIdentityDisputed) {
		t.Fatalf("AuthorizeWrite after auto-re-observation: err = %v, want typed IDENTITY_DISPUTED", err)
	}
	// 5) 显式再确认:以争执观察指纹认领延续——唯一改写身份的路径。
	confirmed, err := Reconfirm(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-rebuilt"})
	if err != nil {
		t.Fatalf("Reconfirm: %v", err)
	}
	if confirmed.BackendIdentity != "fp-rebuilt" || confirmed.IdentityState != StateConfirmed ||
		confirmed.ObservedIdentity != "" || confirmed.DisputeReason != "" {
		t.Fatalf("reconfirmed record = %+v, want fp-rebuilt/Confirmed with cleared dispute site", confirmed)
	}
	// 6) 销案后原授权恢复。
	if _, err := AuthorizeWrite(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-rebuilt"}); err != nil {
		t.Fatalf("AuthorizeWrite after reconfirmation: %v", err)
	}
	// 7) 创建归属不随再确认漂移。
	if got := mustFindRecord(t, db, rec.UID); got.Creation != CreationNASCreated || got.CreationMarker != "mk" {
		t.Fatalf("creation attribution drifted: %+v", got)
	}
}

func TestAuthorizeWriteWithoutFreshEvidence(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRegister(t, db, Spec{Provider: "nfs", BackendIdentity: "fp-nfs"})

	if _, err := AuthorizeWrite(ctx, db, rec.UID, Evidence{Provider: "nfs", Fingerprint: "  "}); !errs.Is(err, CodeIdentityUnverified) {
		t.Fatalf("AuthorizeWrite without evidence: err = %v, want typed IDENTITY_UNVERIFIED (management writes refused when identity cannot be re-verified)", err)
	}
	got := mustFindRecord(t, db, rec.UID)
	if got.IdentityState != StateConfirmed || got.BackendIdentity != "fp-nfs" {
		t.Fatalf("state drifted on unverified write: %+v", got)
	}
}

func TestIdentityGateRejectsCrossProviderEvidence(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-smb"})

	if _, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "webdav", Fingerprint: "fp-smb"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("cross-provider evidence: err = %v, want typed SCHEMA_INVALID", err)
	}
	got := mustFindRecord(t, db, rec.UID)
	if got.IdentityState != StateConfirmed {
		t.Fatalf("cross-provider evidence moved state: %+v", got)
	}
}

func TestIdentityGateUnknownInstance(t *testing.T) {
	db := mustOpenDB(t)
	if _, err := AuthorizeWrite(context.Background(), db, "pin-missing", Evidence{Provider: "smb", Fingerprint: "fp"}); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("authorize unknown instance: err = %v, want typed NOT_FOUND", err)
	}
}

func TestReconfirmGuards(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-1"})

	// 未争执:再确认无处安放。
	if _, err := Reconfirm(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-2"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Reconfirm without dispute: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 落争执后,认领过期/异指纹观察被拒,争执保持。
	if _, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-2"}); !errs.Is(err, CodeIdentityChanged) {
		t.Fatalf("seed dispute: %v", err)
	}
	if _, err := Reconfirm(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-3"}); !errs.Is(err, CodeIdentityDisputed) {
		t.Fatalf("Reconfirm with stale fingerprint: err = %v, want typed IDENTITY_DISPUTED", err)
	}
	got := mustFindRecord(t, db, rec.UID)
	if got.BackendIdentity != "fp-1" || got.IdentityState != StateDisputed || got.ObservedIdentity != "fp-2" {
		t.Fatalf("dispute drifted after refused reconfirmation: %+v", got)
	}
	// 跨 Provider 证据不认领。
	if _, err := Reconfirm(ctx, db, rec.UID, Evidence{Provider: "ftp", Fingerprint: "fp-2"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("cross-provider reconfirm: err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestReconfirmUniqueCollisionKeepsDispute(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	a := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-a"})
	b := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-z"})

	// A 的面变成了 Z,而 Z 已是 B 的登记身份:两份登记不合并。
	if _, err := VerifyIdentity(ctx, db, a.UID, Evidence{Provider: "smb", Fingerprint: "fp-z"}); !errs.Is(err, CodeIdentityChanged) {
		t.Fatalf("seed dispute: %v", err)
	}
	if _, err := Reconfirm(ctx, db, a.UID, Evidence{Provider: "smb", Fingerprint: "fp-z"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("Reconfirm onto an occupied identity: err = %v, want typed ALREADY_EXISTS", err)
	}
	got := mustFindRecord(t, db, a.UID)
	if got.BackendIdentity != "fp-a" || got.IdentityState != StateDisputed {
		t.Fatalf("collision must leave the dispute intact: %+v", got)
	}
	if got := mustFindRecord(t, db, b.UID); got.BackendIdentity != "fp-z" || got.IdentityState != StateConfirmed {
		t.Fatalf("collision must not disturb the other registration: %+v", got)
	}
}

func TestDisputePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control-persist.db")
	open := func(bootstrap bool) *sqlite.DB {
		t.Helper()
		db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: bootstrap})
		if err != nil {
			t.Fatalf("open %s (bootstrap=%v): %v", path, bootstrap, err)
		}
		return db
	}
	db := open(true)
	ctx := context.Background()
	rec := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp-live"})
	if _, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: "fp-gone"}); !errs.Is(err, CodeIdentityChanged) {
		t.Fatalf("seed dispute: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// 重开同一控制库:争执事实持久,登记身份未被改写。
	db2 := open(false)
	t.Cleanup(func() { _ = db2.Close() })
	got, err := Resolve(ctx, db2, rec.UID)
	if err != nil {
		t.Fatalf("resolve after reopen: %v", err)
	}
	if got.IdentityState != StateDisputed || got.ObservedIdentity != "fp-gone" || got.BackendIdentity != "fp-live" {
		t.Fatalf("dispute did not persist across reopen: %+v", got)
	}
}

func TestEvidenceFingerprintBounded(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	rec := mustRegister(t, db, Spec{Provider: "smb", BackendIdentity: "fp"})
	oversize := strings.Repeat("y", 257)
	// 证据指纹超长:不是登记身份的合法形状,也不得把状态搅成 Disputed。
	if _, err := VerifyIdentity(ctx, db, rec.UID, Evidence{Provider: "smb", Fingerprint: oversize}); err == nil {
		t.Fatal("oversize evidence fingerprint accepted")
	}
	got := mustFindRecord(t, db, rec.UID)
	if got.IdentityState != StateConfirmed || got.ObservedIdentity != "" {
		t.Fatalf("oversize evidence disturbed the record: %+v", got)
	}
}
