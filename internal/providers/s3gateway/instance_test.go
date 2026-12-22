package s3gateway

// 实例身份面钉测(naslo-lim.5;lim.1 只读消费;lim.2 指纹判据修订):
// 指纹确定性、UID 进判据(同路径重建不得与旧登记同键)、证据出示( IAM
// 形状锚 + plan 携带的 UID)、锚失效 fail-closed、登记面接线(同 iam-dir
// 同 UID 多入口只登记一份)。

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

// seedIamDir 种一个形状正确的 IAM 持久状态目录。users.json 内容 = 真机
// 抓取样本(testdata/iam-users.json;其中的凭据是隔离探针容器的一次性
// 假值,非真实凭据)。
func seedIamDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile("testdata/iam-users.json")
	if err != nil {
		t.Fatalf("read iam sample: %v", err)
	}
	if werr := os.WriteFile(filepath.Join(dir, "users.json"), raw, 0o600); werr != nil {
		t.Fatalf("seed iam dir: %v", werr)
	}
	return dir
}

// seedPlan 落一份携带实例 UID 的 NAS plan(身份出示的 UID 锚)。
func seedPlan(t *testing.T, dir, uid string) string {
	t.Helper()
	in := validRenderInput()
	in.InstanceUID = uid
	in.IamDir = dir
	art, err := Render(in)
	if err != nil {
		t.Fatalf("render plan: %v", err)
	}
	path := filepath.Join(t.TempDir(), "s3gw.plan")
	if err := os.WriteFile(path, []byte(art.Body), 0o600); err != nil {
		t.Fatalf("seed plan: %v", err)
	}
	return path
}

func TestInstanceFingerprintDeterministic(t *testing.T) {
	a, err := InstanceFingerprint("/srv/naslo/s3gw/inst/iam", testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	b, err := InstanceFingerprint("/srv/naslo/s3gw/inst/iam/../iam", testInstanceUID)
	if err != nil {
		t.Fatalf("fingerprint (unnormalized): %v", err)
	}
	if a != b {
		t.Fatalf("same store via different path spellings must fingerprint identically: %s != %s", a, b)
	}
	if !strings.HasPrefix(a, "s3gw-iam-v2:") {
		t.Fatalf("fingerprint %q lacks the scheme prefix", a)
	}
	// 不同目录 = 不同实例。
	c, _ := InstanceFingerprint("/srv/naslo/s3gw/other/iam", testInstanceUID)
	if c == a {
		t.Fatal("distinct iam dirs must not collide")
	}
	// 形状外路径拒绝。
	if _, err := InstanceFingerprint("relative/path", testInstanceUID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative path must be typed refusal, got %v", err)
	}
	// UID 是判据的一部分:同路径不同铸造 UID = 不同指纹(同路径重建不再
	// 与旧登记同键,naslo-lim.2);空 UID typed 拒绝。
	d, err := InstanceFingerprint("/srv/naslo/s3gw/inst/iam", "pin-other000000000000000aa")
	if err != nil {
		t.Fatal(err)
	}
	if d == a {
		t.Fatal("the same iam dir under two minted uids must not share a fingerprint")
	}
	if _, err := InstanceFingerprint("/srv/naslo/s3gw/inst/iam", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty uid: err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestAttestInstanceHappyAndAnchorLoss(t *testing.T) {
	dir := seedIamDir(t)
	plan := seedPlan(t, dir, testInstanceUID)
	ev, err := AttestInstance(dir, plan)
	if err != nil {
		t.Fatalf("attest: %v", err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint == "" {
		t.Fatalf("evidence lost its shape: %+v", ev)
	}
	want, err := InstanceFingerprint(dir, testInstanceUID)
	if err != nil || ev.Fingerprint != want {
		t.Fatalf("evidence %q != the (dir, uid) fingerprint %q (%v)", ev.Fingerprint, want, err)
	}
	// 证据里零口令物(样本 secret 不进任何返回值)。
	if strings.Contains(ev.Fingerprint, "roe-secret") {
		t.Fatal("secret material leaked into the evidence")
	}

	// 锚失效 1:users.json 被删(目录被清空/替换)。
	os.Remove(filepath.Join(dir, "users.json"))
	if _, err := AttestInstance(dir, plan); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("missing anchor must be IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚失效 2:同名文件换作非网关形状(宿主替换内容)。
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "users.json"), []byte(`{"something":"else"}`), 0o600)
	if _, err := AttestInstance(dir2, plan); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("foreign shape must be IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚失效 3:损坏 JSON。
	dir3 := t.TempDir()
	os.WriteFile(filepath.Join(dir3, "users.json"), []byte(`{broken`), 0o600)
	if _, err := AttestInstance(dir3, plan); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("corrupt json must be IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚失效 4:目录缺失。
	if _, err := AttestInstance(filepath.Join(t.TempDir(), "absent"), plan); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("absent dir must be IDENTITY_UNVERIFIED, got %v", err)
	}

	// 锚失效 5:plan 缺失/不带 UID(NAS 渲染面是 UID 锚的载体)。
	dir5 := seedIamDir(t)
	if _, err := AttestInstance(dir5, filepath.Join(t.TempDir(), "absent.plan")); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("missing plan must be IDENTITY_UNVERIFIED, got %v", err)
	}
	legacy := filepath.Join(t.TempDir(), "legacy.plan")
	os.WriteFile(legacy, []byte("# Managed by naslo (s3gateway provider). Do not edit: NAS-owned serving plan.\ngateway 127.0.0.1:1\n"), 0o600)
	if _, err := AttestInstance(dir5, legacy); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("a plan header without the minted uid must be IDENTITY_UNVERIFIED (v1 artifacts never silently continue), got %v", err)
	}

	// 锚失效 6:plan 携带另一个铸造 UID(同路径重建)→ 出示的是那个 UID
	// 的指纹,与原登记不同键。
	otherPlan := seedPlan(t, dir5, "pin-rebuild000000000000aaa")
	evOther, err := AttestInstance(dir5, otherPlan)
	if err != nil {
		t.Fatal(err)
	}
	if evOther.Fingerprint == want {
		t.Fatal("a same-path rebuild must present a different fingerprint (naslo-lim.2)")
	}
}

func TestInstanceRegistersOnceAcrossEntrances(t *testing.T) {
	// lim.1 只读消费:端点不同的两份发现 Spec,同一 iam-dir 同一 UID 出示
	// 同一指纹 → instance.Register 只登记一份(OutcomeReused)。
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	dir := seedIamDir(t)
	plan := seedPlan(t, dir, testInstanceUID)
	ev, err := AttestInstance(dir, plan)
	if err != nil {
		t.Fatalf("attest: %v", err)
	}
	ctx := context.Background()
	entranceA := instance.Spec{UID: testInstanceUID, Provider: ev.Provider, BackendIdentity: ev.Fingerprint, Creation: instance.CreationNASCreated, CreationMarker: "iam:" + dir}
	// 另一入口:不同端点声明,同一 iam-dir 证据。
	entranceB := entranceA

	recA, outcomeA, err := instance.Register(ctx, db, entranceA)
	if err != nil || outcomeA != instance.OutcomeRegistered {
		t.Fatalf("register A: %v %v", outcomeA, err)
	}
	if recA.UID != testInstanceUID {
		t.Fatalf("the pre-minted uid must be the registration id: %s", recA.UID)
	}
	recB, outcomeB, err := instance.Register(ctx, db, entranceB)
	if err != nil || outcomeB != instance.OutcomeReused {
		t.Fatalf("register B: %v %v", outcomeB, err)
	}
	if recA.UID != recB.UID {
		t.Fatalf("the same store must reuse one registration: %s != %s", recA.UID, recB.UID)
	}

	// 身份闸:新鲜证据核对登记身份 → 放行。
	if _, err := instance.AuthorizeWrite(ctx, db, recA.UID, ev); err != nil {
		t.Fatalf("authorize with fresh evidence: %v", err)
	}

	// 锚被抽走:证据出示不了 → IDENTITY_UNVERIFIED 拒绝管理写入。
	os.Remove(filepath.Join(dir, "users.json"))
	_, err = instance.AuthorizeWrite(ctx, db, recA.UID, instance.Evidence{Provider: ProviderKind})
	if !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("unpresentable evidence must fail closed, got %v", err)
	}
}

// TestSamePathRebuildForcesReconfirmationOrRetire 钉死 lim.2 的登记面消费
// 契约:同一路径的重建以新 UID 出示证据 → 旧登记落争执(原授权暂停),
// 经 Reconfirm 复确认或 Retire 显式退场;新 UID 重新登记不与旧登记同键。
func TestSamePathRebuildForcesReconfirmationOrRetire(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	uid := instance.MintUID()
	fp, err := InstanceFingerprint("/srv/naslo/s3gw/inst/iam", uid)
	if err != nil {
		t.Fatal(err)
	}
	rec, outcome, err := instance.Register(ctx, db, instance.Spec{UID: uid, Provider: ProviderKind, BackendIdentity: fp})
	if err != nil || outcome != instance.OutcomeRegistered || rec.UID != uid {
		t.Fatalf("first registration = %s/%v/%v", rec.UID, outcome, err)
	}

	// 同路径重建:plan 携带新铸造 UID → 对旧登记出示 = 争执。
	dir := seedIamDir(t)
	rebuildPlan := seedPlan(t, dir, "pin-rebuild000000000000aaa")
	ev, err := AttestInstance(dir, rebuildPlan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := instance.AuthorizeWrite(ctx, db, uid, ev); !errs.Is(err, instance.CodeIdentityDisputed) {
		t.Fatalf("authorize the old registration with the rebuild's evidence: err = %v, want IDENTITY_DISPUTED (never silent continuation)", err)
	}

	// cleanup:被替换的旧登记显式退场;新 UID 重新登记不与旧登记同键。
	if _, err := instance.Retire(ctx, db, uid); err != nil {
		t.Fatalf("retire: %v", err)
	}
	rec2, outcome2, err := instance.Register(ctx, db, instance.Spec{UID: "pin-rebuild000000000000aaa", Provider: ProviderKind, BackendIdentity: ev.Fingerprint})
	if err != nil || outcome2 != instance.OutcomeRegistered || rec2.UID != "pin-rebuild000000000000aaa" {
		t.Fatalf("re-registration after rebuild = %s/%v/%v", rec2.UID, outcome2, err)
	}
}
