package gerbera

// 实例身份面的钉测(naslo-lim.7;§3.2 判据:状态目录 ⊕ 铸造 UID)。

import (
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

func writeFileForTest(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o600)
}

const testUID = "pin-abcdefghijklmnopqrstuv"

func TestInstanceFingerprintJudgment(t *testing.T) {
	dir := t.TempDir()
	fp1, err := InstanceFingerprint(dir, testUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	fp2, err := InstanceFingerprint(dir, testUID)
	if err != nil || fp1 != fp2 {
		t.Fatal("the same dir and uid must fingerprint identically")
	}
	// 同路径不同 UID:永不与旧登记同键(lim.2 判据)。
	fp3, err := InstanceFingerprint(dir, "pin-zzzzzzzzzzzzzzzzzzzzzz")
	if err != nil || fp3 == fp1 {
		t.Fatal("the same path with a different uid must not share the key")
	}
	// 相对路径归一(同一目录,不同字面)。
	fp4, err := InstanceFingerprint(filepath.Join(dir, "."), testUID)
	if err != nil {
		t.Fatalf("fingerprint relative: %v", err)
	}
	abs, _ := filepath.Abs(filepath.Join(dir, "."))
	fp5, _ := InstanceFingerprint(abs, testUID)
	if fp4 != fp5 {
		t.Fatal("relative and absolute forms of one dir must share the fingerprint")
	}
	if instance.ValidUID(testUID) != nil {
		t.Fatal("test setup: the test uid must be the registry-minted shape")
	}
	if fp1[:len(fingerprintScheme)] != fingerprintScheme {
		t.Fatalf("the fingerprint must carry the scheme prefix, got %q", fp1)
	}
	// 形状拒绝。
	if _, err := InstanceFingerprint("relative/path", testUID); err == nil {
		t.Fatal("a relative dir must be refused")
	}
	if _, err := InstanceFingerprint(dir, "wrong"); err == nil {
		t.Fatal("a non-minted uid must be refused")
	}
}

func TestAttestInstanceArms(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "plan.json")

	// 缺席:出示不了证据(IDENTITY_UNVERIFIED,409 BLOCKED——不是 5xx)。
	_, err := AttestInstance(planPath)
	if !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("a missing plan must answer IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚不在场(无标记的宿主内容):拒绝出示,绝不猜测归属。
	if err := writeFileForTest(planPath, `{"something":"else"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(planPath); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("a plan without the marker must answer IDENTITY_UNVERIFIED, got %v", err)
	}

	// 标记损坏(instance 不是铸造形状):拒绝出示。
	if err := writeFileForTest(planPath, `{"naslo":{"managed":true,"instance":"nope"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := AttestInstance(planPath); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("a damaged marker must answer IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚在场:出示与指纹判据一致的证据。
	in := testInput()
	in.InstanceUID = testUID
	art, err := RenderPlan(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := writeFileForTest(planPath, art.Body); err != nil {
		t.Fatal(err)
	}
	ev, err := AttestInstance(planPath)
	if err != nil {
		t.Fatalf("attest: %v", err)
	}
	if ev.Provider != ProviderKind {
		t.Fatalf("the evidence provider must be %q, got %q", ProviderKind, ev.Provider)
	}
	want, err := InstanceFingerprint(dir, testUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if ev.Fingerprint != want {
		t.Fatalf("the evidence fingerprint must equal the judgment: %q vs %q", ev.Fingerprint, want)
	}
}

func TestManagedUIDArms(t *testing.T) {
	in := testInput()
	art, _ := RenderPlan(in)
	uid, ok := ManagedUID(art.Body)
	if !ok || uid != in.InstanceUID {
		t.Fatalf("managed uid = %q %v, want %q", uid, ok, in.InstanceUID)
	}
	if _, ok := ManagedUID(`{"naslo":{"managed":false}}`); ok {
		t.Fatal("managed=false is not an anchor")
	}
	if _, ok := ManagedUID("not json"); ok {
		t.Fatal("unparseable body has no anchor")
	}
}
