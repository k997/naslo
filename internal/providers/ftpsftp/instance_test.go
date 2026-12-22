package ftpsftp

// 实例身份面钉测:指纹稳定性、UID 进判据、锚出示/拒绝(§3.2;lim.1 登记
// 面只读消费;lim.2 指纹判据修订——同路径重建不得与旧登记同键)。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

func TestInstanceFingerprintStable(t *testing.T) {
	a, err := InstanceFingerprint("/var/lib/naslo/sftpgo.json", testInstanceUID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := InstanceFingerprint("/var/lib/naslo/../naslo/sftpgo.json", testInstanceUID)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("fingerprint must normalize the path: %s vs %s", a, b)
	}
	if !strings.HasPrefix(a, "sftpgo-cfg-v2:") || len(a) != len("sftpgo-cfg-v2:")+64 {
		t.Fatalf("fingerprint shape: %s", a)
	}
	if _, err := InstanceFingerprint("rel.json", testInstanceUID); err == nil {
		t.Fatal("relative path must refuse")
	}
	if _, err := InstanceFingerprint("/var/lib/naslo/sftpgo.json", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty uid: err = %v, want typed SCHEMA_INVALID (the uid is part of the judgment, naslo-lim.2)", err)
	}
	if _, err := InstanceFingerprint("/var/lib/naslo/sftpgo.json", "shb-not-an-instance"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-instance uid: err = %v, want typed SCHEMA_INVALID", err)
	}
}

// TestInstanceFingerprintUIDChangesIdentity 钉死 lim.2 的判据修订:同一路
// 径、不同铸造 UID = 不同指纹(同路径重建不再与旧登记同键);同路径同
// UID = 同一指纹(多入口只登记一份,§3.2)。
func TestInstanceFingerprintUIDChangesIdentity(t *testing.T) {
	path := "/var/lib/naslo/sftpgo.json"
	a, err := InstanceFingerprint(path, "pin-aaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	b, err := InstanceFingerprint(path, "pin-bbbbbbbbbbbbbbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("the same path under two minted uids must not share a fingerprint: a same-path rebuild must never silently inherit the old registration (naslo-lim.2, §3.2)")
	}
	again, err := InstanceFingerprint(path, "pin-aaaaaaaaaaaaaaaaaaaaaa")
	if err != nil || again != a {
		t.Fatalf("the same path under the same uid must stay one fingerprint: %s vs %s (%v)", again, a, err)
	}
}

func TestAttestInstance(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "sftpgo.json")
	spec, cfgIn, usersIn := testSpec(t)
	if spec.ConfigPath != cfg {
		cfg = spec.ConfigPath
	}
	if _, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{}); err != nil {
		t.Fatal(err)
	}

	// 在场且带锚(含实例 UID):出示证据,Provider 词与指纹稳定,且等于
	// (路径, 标记 UID)的指纹。
	ev, err := AttestInstance(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint == "" {
		t.Fatalf("evidence = %+v", ev)
	}
	want, err := InstanceFingerprint(cfg, testInstanceUID)
	if err != nil || ev.Fingerprint != want {
		t.Fatalf("evidence fingerprint %q != %q (%v)", ev.Fingerprint, want, err)
	}

	// 锚被宿主抹掉:拒绝出示(IDENTITY_UNVERIFIED),绝不静默续管。
	tampered := []byte("{}")
	if err := os.WriteFile(cfg, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(cfg); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("markerless config: err = %v, want IDENTITY_UNVERIFIED", err)
	}
	// 锚损坏(不是 managed=true):同样拒绝。
	damaged := []byte(`{"naslo": {"managed": false}}`)
	if err := os.WriteFile(cfg, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(cfg); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("damaged marker: err = %v, want IDENTITY_UNVERIFIED", err)
	}
	// 锚在场但不携带实例 UID(v1 时代产物):现行判据出示不了证据——
	// 旧登记不得静默延续,重新登记 + 显式退场(naslo-lim.2)。
	legacy := []byte(`{"naslo": {"managed": true}}`)
	if err := os.WriteFile(cfg, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(cfg); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("legacy marker without uid: err = %v, want IDENTITY_UNVERIFIED", err)
	}
	// 标记携带别的铸造 UID(同路径重建出的另一实例):出示的是那个 UID
	// 的指纹——与旧登记同路径不同键,IDENTITY_CHANGED 争执/重新登记两条
	// typed 路,绝不静默续管。
	rebuilt := []byte(`{"naslo": {"managed": true, "instance": "pin-rebuild000000000000aaa"}}`)
	if err := os.WriteFile(cfg, rebuilt, 0o600); err != nil {
		t.Fatal(err)
	}
	evRebuilt, err := AttestInstance(cfg)
	if err != nil {
		t.Fatal(err)
	}
	wantRebuilt, err := InstanceFingerprint(cfg, "pin-rebuild000000000000aaa")
	if err != nil || evRebuilt.Fingerprint != wantRebuilt {
		t.Fatalf("rebuilt evidence %q != %q (%v)", evRebuilt.Fingerprint, wantRebuilt, err)
	}
	if evRebuilt.Fingerprint == want {
		t.Fatal("a same-path rebuild must present a different fingerprint from the original registration")
	}
	// 文件不在场:拒绝出示。
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(cfg); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("missing config: err = %v, want IDENTITY_UNVERIFIED", err)
	}
}

// TestSamePathRebuildForcesReconfirmation 是 lim.2 的端到端钉测(登记面
// 消费侧):同一路径的重建以新 UID 出示证据 → 对旧登记是 IDENTITY_CHANGED
// 争执(原授权暂停,复确认或退场),绝不是静默 Reused 续管。
func TestSamePathRebuildForcesReconfirmation(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "sftpgo.json")
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	// 首登:铸造 UID,指纹 = (路径, UID),落库。
	uid := instance.MintUID()
	fp, err := InstanceFingerprint(cfg, uid)
	if err != nil {
		t.Fatal(err)
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{UID: uid, Provider: ProviderKind, BackendIdentity: fp, Creation: instance.CreationNASCreated, CreationMarker: "cfg:" + cfg})
	if err != nil || outcome != instance.OutcomeRegistered || rec.UID != uid {
		t.Fatalf("first registration = %s/%v/%v", rec.UID, outcome, err)
	}

	// 同路径重建:宿主在同一 ConfigPath 部署了新实例,渲染标记携带新铸造
	// 的 UID。对旧登记出示新证据 → 争执落库(登记身份永不改写),闸以
	// IDENTITY_DISPUTED 拒绝——「你观察到的正是待确认的争执,去再确认」
	// (continuity.go 的分诊钉测归 instance 包;这里钉的是消费侧契约:
	// 原授权暂停,绝不静默续管)。
	rebuiltUID := instance.MintUID()
	rebuiltBody := `{"naslo": {"managed": true, "instance": "` + rebuiltUID + `"}}`
	if err := os.WriteFile(cfg, []byte(rebuiltBody), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, err := AttestInstance(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := instance.AuthorizeWrite(ctx, db, uid, ev); !errs.Is(err, instance.CodeIdentityDisputed) {
		t.Fatalf("authorize the old registration with the rebuild's evidence: err = %v, want IDENTITY_DISPUTED (dispute recorded, original authorization paused — never silent continuation)", err)
	}
	disputed, err := instance.Resolve(ctx, db, uid)
	if err != nil || disputed.IdentityState != instance.StateDisputed || disputed.ObservedIdentity != ev.Fingerprint {
		t.Fatalf("dispute state = %+v/%v, want Disputed carrying the rebuild's observation", disputed, err)
	}

	// cleanup 路径:被替换的旧登记显式退场(§4.1 停止管理;同路径重建的
	// 另一条 typed 路是重新登记 + Retire,不是静默继承)。
	retired, err := instance.Retire(ctx, db, uid)
	if err != nil {
		t.Fatalf("retire the superseded registration: %v", err)
	}
	if retired.UID != uid {
		t.Fatalf("retire returned %s, want %s", retired.UID, uid)
	}
	if _, err := instance.Resolve(ctx, db, uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("resolve after retire: err = %v, want NOT_FOUND", err)
	}
	if _, err := instance.Retire(ctx, db, uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("double retire: err = %v, want NOT_FOUND", err)
	}

	// 新 UID 重新登记:同路径、新指纹,正常落库(不与旧登记同键)。
	rec2, outcome2, err := instance.Register(ctx, db, instance.Spec{UID: rebuiltUID, Provider: ProviderKind, BackendIdentity: ev.Fingerprint})
	if err != nil || outcome2 != instance.OutcomeRegistered || rec2.UID != rebuiltUID {
		t.Fatalf("re-registration after rebuild = %s/%v/%v", rec2.UID, outcome2, err)
	}
}
