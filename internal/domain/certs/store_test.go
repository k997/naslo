package certs

// store_test.go — 代际面钉测：锚纪律（铸造一次永不静默重铸、半 present
// 与损坏锚 fail-closed、指针单步原子切换）、轮换 fail-closed（新代未就绪
// 不切）、导入准入拒绝表（零副作用）、回滚永不把锚指进损坏状态、权限
// 钉测（0600/0644/0700，82f2b8b credentials 先例）与 fsync 持久性缝。
//
// 失败注入不碰时钟也不用 sleep：staging 失败以"gens 被预置为普通文件"
// 制造（任何用户下 MkdirAll 都确定性失败），损坏以字节覆写制造。

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// newTestStore 建临时目录上的 store；返回 store 与目录路径。
func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tls")
	s, err := NewStore(dir, nil)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s, dir
}

// mustEnsure 确保 initial 存在并返回身份。
func mustEnsure(t *testing.T, s *Store) Identity {
	t.Helper()
	id, err := s.Ensure()
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	return id
}

// codeOf 断言 err 携带期望的 typed 码并返回 error 链。
func codeOf(t *testing.T, err error, want errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error %s, got nil", want)
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("want typed errs.Error, got %v", err)
	}
	if e.Code != want {
		t.Fatalf("error code = %s, want %s (msg: %s)", e.Code, want, e.Message)
	}
}

// makeCandidate 按旋钮铸造候选材料（测试自己的签名器，不借生产铸造路径）。
type candidateOpts struct {
	notBefore  time.Time
	notAfter   time.Time
	serverAuth bool
	dnsSANs    []string
	ipSANs     []net.IP
	keyUsage   x509.KeyUsage // 0 = 扩展缺席
	cn         string
}

func makeCandidate(t *testing.T, o candidateOpts) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("candidate key: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("candidate serial: %v", err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: o.cn, Organization: []string{"test"}},
		Issuer:                pkix.Name{CommonName: "test-root-ca", Organization: []string{"test"}},
		NotBefore:             o.notBefore,
		NotAfter:              o.notAfter,
		KeyUsage:              o.keyUsage,
		BasicConstraintsValid: true,
		DNSNames:              o.dnsSANs,
		IPAddresses:           o.ipSANs,
	}
	if o.serverAuth {
		tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("candidate certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("candidate key marshal: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func validCandidate(t *testing.T, cn string) ([]byte, []byte) {
	t.Helper()
	now := time.Now()
	return makeCandidate(t, candidateOpts{
		notBefore:  now.Add(-time.Hour),
		notAfter:   now.Add(90 * 24 * time.Hour),
		serverAuth: true,
		dnsSANs:    []string{"nas.example.internal"},
		keyUsage:   x509.KeyUsageDigitalSignature,
		cn:         cn,
	})
}

func mustRotate(t *testing.T, s *Store) Identity {
	t.Helper()
	id, err := s.RotateSelfSigned()
	if err != nil {
		t.Fatalf("RotateSelfSigned: %v", err)
	}
	return id
}

// containsPath 报告 paths 里是否恰好出现过 p（fsync 缝断言用）。
func containsPath(paths []string, p string) bool {
	for _, got := range paths {
		if got == p {
			return true
		}
	}
	return false
}

// --- 锚纪律：铸造一次、永不静默重铸 ---------------------------------------

func TestEnsureMintsInitialOnceAndPinsPermissions(t *testing.T) {
	orig := syncDir
	var synced []string
	syncDir = func(p string) error {
		synced = append(synced, p)
		return orig(p)
	}
	t.Cleanup(func() { syncDir = orig })

	s, dir := newTestStore(t)
	first := mustEnsure(t, s)

	if first.Source != SourceSelfSigned || first.Generation != "" {
		t.Fatalf("initial identity source/generation = %s/%q, want self-signed/\"\"", first.Source, first.Generation)
	}
	if !first.SelfSigned {
		t.Fatalf("minted identity reports SelfSigned=false")
	}
	if !strings.HasPrefix(first.Fingerprint, "sha256:") || len(first.Fingerprint) != len("sha256:")+64 {
		t.Fatalf("fingerprint shape = %q", first.Fingerprint)
	}
	found := false
	for _, san := range first.DNSNames {
		if san == "localhost" {
			found = true
		}
	}
	if !found || len(first.IPAddresses) != 2 {
		t.Fatalf("minted SANs = %v / %v, want localhost + two loopback IPs", first.DNSNames, first.IPAddresses)
	}

	// 权限钉测：私钥 0600、证书 0644、目录 0700（私钥是凭据，82f2b8b 先例）。
	if fi, err := os.Stat(filepath.Join(dir, initialKeyName)); err != nil {
		t.Fatalf("initial key missing: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("initial key mode = %v, want 0600", fi.Mode().Perm())
	}
	if fi, err := os.Stat(filepath.Join(dir, initialCertName)); err != nil {
		t.Fatalf("initial cert missing: %v", err)
	} else if fi.Mode().Perm() != 0o644 {
		t.Fatalf("initial cert mode = %v, want 0644", fi.Mode().Perm())
	}
	if fi, err := os.Stat(dir); err != nil {
		t.Fatalf("store dir missing: %v", err)
	} else if fi.Mode().Perm() != 0o700 {
		t.Fatalf("store dir mode = %v, want 0700", fi.Mode().Perm())
	}
	if len(synced) != 1 || synced[0] != dir {
		t.Fatalf("mint fsync calls = %v, want exactly the store dir", synced)
	}

	// 第二次 Ensure：加载同一身份，绝不重铸（内容逐字节不变、无新增
	// 目录 fsync）。
	certBefore, err := os.ReadFile(filepath.Join(dir, initialCertName))
	if err != nil {
		t.Fatalf("read initial cert: %v", err)
	}
	keyBefore, err := os.ReadFile(filepath.Join(dir, initialKeyName))
	if err != nil {
		t.Fatalf("read initial key: %v", err)
	}
	synced = nil
	second := mustEnsure(t, s)
	if second.Fingerprint != first.Fingerprint {
		t.Fatalf("reloaded fingerprint = %s, want stable %s", second.Fingerprint, first.Fingerprint)
	}
	certAfter, _ := os.ReadFile(filepath.Join(dir, initialCertName))
	keyAfter, _ := os.ReadFile(filepath.Join(dir, initialKeyName))
	if string(certBefore) != string(certAfter) || string(keyBefore) != string(keyAfter) {
		t.Fatalf("second Ensure rewrote the anchor material")
	}
	if len(synced) != 0 {
		t.Fatalf("reload fsync calls = %v, want none", synced)
	}
}

func TestEnsureHalfPresentRefusesAndNeverHeals(t *testing.T) {
	s, dir := newTestStore(t)
	mustEnsure(t, s)
	if err := os.Remove(filepath.Join(dir, initialKeyName)); err != nil {
		t.Fatalf("remove key: %v", err)
	}
	_, err := s.Ensure()
	codeOf(t, err, CodeCertAnchorDamaged)
	// 无愈合：key 不被静默补铸。
	if _, err := os.Stat(filepath.Join(dir, initialKeyName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("half-present anchor was healed, key exists: %v", err)
	}
	// Inspect 同样拒绝：损坏不折叠成"缺席"。
	_, err = s.Inspect()
	codeOf(t, err, CodeCertAnchorDamaged)
}

func TestPointerDamageIsFailClosed(t *testing.T) {
	s, dir := newTestStore(t)
	mustEnsure(t, s)
	gen := mustRotate(t, s)

	// 损坏 ACTIVE 代际的私钥。
	keyPath := filepath.Join(dir, generationsName, gen.Generation, genKeyName)
	if err := os.WriteFile(keyPath, []byte("garbage"), 0o600); err != nil {
		t.Fatalf("corrupt generation key: %v", err)
	}
	_, err := s.Ensure()
	codeOf(t, err, CodeCertAnchorDamaged)
	_, err = s.Inspect()
	codeOf(t, err, CodeCertAnchorDamaged)
	// 不回退：初始对仍在盘上，但绝不因 ACTIVE 损坏而被复活成锚。
	if _, err := os.Stat(filepath.Join(dir, initialCertName)); err != nil {
		t.Fatalf("initial pair should stay retained on disk: %v", err)
	}
}

func TestPointerGarbageIsFailClosed(t *testing.T) {
	s, dir := newTestStore(t)
	mustEnsure(t, s)
	if err := os.WriteFile(filepath.Join(dir, pointerName), []byte("../escape\n"), 0o644); err != nil {
		t.Fatalf("write pointer: %v", err)
	}
	_, err := s.Ensure()
	codeOf(t, err, CodeCertAnchorDamaged)
	_, err = s.Inspect()
	codeOf(t, err, CodeCertAnchorDamaged)
}

func TestInspectAbsentIsHonestAbsence(t *testing.T) {
	s, _ := newTestStore(t)
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect on empty store: %v", err)
	}
	if st.Present || st.Active != nil || st.ViaPointer {
		t.Fatalf("absent store inspected as present: %+v", st)
	}
	if len(st.Retained) != 0 {
		t.Fatalf("retained = %v, want empty", st.Retained)
	}
}

// --- 导入：准入拒绝表（零副作用）与晋升 -----------------------------------

func TestImportPromotesAndKeepsProvenance(t *testing.T) {
	orig := syncDir
	var synced []string
	syncDir = func(p string) error {
		synced = append(synced, p)
		return orig(p)
	}
	t.Cleanup(func() { syncDir = orig })

	s, dir := newTestStore(t)
	initial := mustEnsure(t, s)

	certPEM, keyPEM := validCandidate(t, "imported-nas")
	id, err := s.Import(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	// 来源是晋升记录（origin 文件），不凭叶子形状猜：叶子虽自签，
	// 导入路径的来源是 imported。
	if id.Source != SourceImported {
		t.Fatalf("imported identity source = %s, want imported", id.Source)
	}
	if id.Generation == "" || id.Generation == initial.Generation {
		t.Fatalf("imported generation = %q, want a fresh generation id", id.Generation)
	}
	if id.Fingerprint == initial.Fingerprint {
		t.Fatalf("imported fingerprint equals initial")
	}

	// 权限钉测：代际目录 0700、key 0600、cert/origin 0644、指针 0644。
	genDir := filepath.Join(dir, generationsName, id.Generation)
	if fi, err := os.Stat(genDir); err != nil {
		t.Fatalf("gen dir missing: %v", err)
	} else if fi.Mode().Perm() != 0o700 {
		t.Fatalf("gen dir mode = %v, want 0700", fi.Mode().Perm())
	}
	if fi, err := os.Stat(filepath.Join(genDir, genKeyName)); err != nil {
		t.Fatalf("gen key missing: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("gen key mode = %v, want 0600", fi.Mode().Perm())
	}
	for _, name := range []string{genCertName, originName, pointerName} {
		p := filepath.Join(genDir, name)
		if name == pointerName {
			p = filepath.Join(dir, pointerName)
		}
		if fi, err := os.Stat(p); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		} else if fi.Mode().Perm() != 0o644 {
			t.Fatalf("%s mode = %v, want 0644", name, fi.Mode().Perm())
		}
	}
	// 持久性缝：genDir 与 store 目录都被 fsync（掉电后指针与代际仍在）。
	if !containsPath(synced, genDir) || !containsPath(synced, dir) {
		t.Fatalf("promote fsync calls = %v, want genDir and store dir", synced)
	}

	// 写后必观察：Inspect 读回的 ACTIVE 与晋升应答一致；初始对保留在盘。
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !st.ViaPointer || st.Active == nil || st.Active.Fingerprint != id.Fingerprint {
		t.Fatalf("post-promote inspect = %+v, want pointer-anchored imported identity", st)
	}
	if _, err := os.Stat(filepath.Join(dir, initialCertName)); err != nil {
		t.Fatalf("initial pair should stay retained after import: %v", err)
	}
	if len(st.Retained) != 1 || st.Retained[0].ID != id.Generation {
		t.Fatalf("retained = %+v, want exactly the promoted generation", st.Retained)
	}
}

func TestImportAdmissionRefusalsAreSideEffectFree(t *testing.T) {
	s, _ := newTestStore(t)
	initial := mustEnsure(t, s)

	now := time.Now()
	// 每个拒绝用例的材料自铸一对（cert/key 同钥匙），拒绝原因来自旋钮。
	pairs := []struct {
		name string
		opts candidateOpts
	}{
		{"expired", candidateOpts{notBefore: now.Add(-48 * time.Hour), notAfter: now.Add(-time.Hour), serverAuth: true, dnsSANs: []string{"x.test"}, keyUsage: x509.KeyUsageDigitalSignature, cn: "expired"}},
		{"not-yet-valid", candidateOpts{notBefore: now.Add(time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: true, dnsSANs: []string{"x.test"}, keyUsage: x509.KeyUsageDigitalSignature, cn: "future"}},
		{"no-serverauth", candidateOpts{notBefore: now.Add(-time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: false, dnsSANs: []string{"x.test"}, keyUsage: x509.KeyUsageDigitalSignature, cn: "noeku"}},
		{"no-san", candidateOpts{notBefore: now.Add(-time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: true, keyUsage: x509.KeyUsageDigitalSignature, cn: "nosan"}},
		{"keyusage-without-digital-signature", candidateOpts{notBefore: now.Add(-time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: true, dnsSANs: []string{"x.test"}, keyUsage: x509.KeyUsageKeyEncipherment, cn: "ku"}},
	}
	type refusalCase struct {
		name    string
		certPEM []byte
		keyPEM  []byte
	}
	refusals := make([]refusalCase, 0, len(pairs)+2)
	for _, tc := range pairs {
		certPEM, keyPEM := makeCandidate(t, tc.opts)
		refusals = append(refusals, refusalCase{name: tc.name, certPEM: certPEM, keyPEM: keyPEM})
	}
	// mismatched-pair：cert 与 key 来自两次独立铸造（两把不同钥匙）。
	certA, _ := makeCandidate(t, candidateOpts{notBefore: now.Add(-time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: true, dnsSANs: []string{"a.test"}, keyUsage: x509.KeyUsageDigitalSignature, cn: "a"})
	_, keyB := makeCandidate(t, candidateOpts{notBefore: now.Add(-time.Hour), notAfter: now.Add(24 * time.Hour), serverAuth: true, dnsSANs: []string{"b.test"}, keyUsage: x509.KeyUsageDigitalSignature, cn: "b"})
	refusals = append(refusals,
		refusalCase{name: "mismatched-pair", certPEM: certA, keyPEM: keyB},
		refusalCase{name: "garbage-pem", certPEM: []byte("not a pem"), keyPEM: []byte("not a pem")},
	)

	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Import(tc.certPEM, tc.keyPEM)
			codeOf(t, err, CodeCertMaterialInvalid)
			// 零副作用：ACTIVE 身份原样（指针未动、旧身份继续有效）。
			st, err := s.Inspect()
			if err != nil {
				t.Fatalf("Inspect after refusal: %v", err)
			}
			if st.Active == nil || st.Active.Fingerprint != initial.Fingerprint || st.ViaPointer {
				t.Fatalf("refusal had side effects: %+v", st)
			}
		})
	}
}

// --- 轮换：fail-closed（新代未就绪不切） ----------------------------------

func TestRotatePromotesFreshSelfSigned(t *testing.T) {
	s, _ := newTestStore(t)
	initial := mustEnsure(t, s)
	gen1 := mustRotate(t, s)

	if gen1.Source != SourceSelfSigned || gen1.Generation == "" {
		t.Fatalf("rotated identity = %s/%q, want self-signed generation", gen1.Source, gen1.Generation)
	}
	if gen1.Fingerprint == initial.Fingerprint {
		t.Fatalf("rotation produced the same fingerprint")
	}
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !st.ViaPointer || st.Active.Fingerprint != gen1.Fingerprint {
		t.Fatalf("post-rotate inspect = %+v", st)
	}
}

func TestRotateFailClosedWhenStagingUnavailable(t *testing.T) {
	s, dir := newTestStore(t)
	initial := mustEnsure(t, s)
	// gens 被预置为普通文件：MkdirAll 在任何用户下确定性失败。
	if err := os.WriteFile(filepath.Join(dir, generationsName), []byte("not a dir"), 0o644); err != nil {
		t.Fatalf("precreate gens file: %v", err)
	}
	_, err := s.RotateSelfSigned()
	if err == nil {
		t.Fatalf("rotation must fail when staging is unavailable")
	}
	// fail-closed：锚不动，旧身份继续有效，store 仍可观察。
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect after failed rotation: %v", err)
	}
	if st.Active == nil || st.Active.Fingerprint != initial.Fingerprint || st.ViaPointer {
		t.Fatalf("failed rotation changed the anchor: %+v", st)
	}
}

// --- 回滚：显式、可验证、绝不指进损坏状态 ---------------------------------

func TestRollbackFlow(t *testing.T) {
	s, dir := newTestStore(t)
	initial := mustEnsure(t, s)
	gen1 := mustRotate(t, s)
	gen2 := mustRotate(t, s)
	if gen1.Generation == gen2.Generation || gen1.Fingerprint == gen2.Fingerprint {
		t.Fatalf("successive rotations produced identical identities")
	}

	// 回滚到 gen1。
	id, err := s.Rollback(gen1.Generation)
	if err != nil {
		t.Fatalf("Rollback(gen1): %v", err)
	}
	if id.Fingerprint != gen1.Fingerprint {
		t.Fatalf("rollback identity = %s, want %s", id.Fingerprint, gen1.Fingerprint)
	}
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !st.ViaPointer || st.Active.Fingerprint != gen1.Fingerprint {
		t.Fatalf("post-rollback inspect = %+v", st)
	}

	// 回滚到 initial：指针撤除，锚回到初始对。
	id, err = s.Rollback(TargetInitial)
	if err != nil {
		t.Fatalf("Rollback(initial): %v", err)
	}
	if id.Fingerprint != initial.Fingerprint || id.Generation != "" {
		t.Fatalf("rollback-to-initial identity = %s/%q", id.Fingerprint, id.Generation)
	}
	if _, err := os.Stat(filepath.Join(dir, pointerName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pointer should be gone after rollback to initial: %v", err)
	}

	// 无指针时再回滚 initial = 拒绝（无op谎称改变）。
	_, err = s.Rollback(TargetInitial)
	codeOf(t, err, errs.CodeSchemaInvalid)
	// 无指针时回滚到代际 = 拒绝（那是轮换/导入，不是回滚）。
	_, err = s.Rollback(gen1.Generation)
	codeOf(t, err, errs.CodeSchemaInvalid)

	// 未知目标 = NOT_FOUND；目标形态非法 = SCHEMA_INVALID。
	_, err = s.Rollback("gen-does-not-exist")
	codeOf(t, err, errs.CodeNotFound)
	for _, bad := range []string{"", "../escape", "a/b", strings.Repeat("x", 200)} {
		_, lerr := s.Rollback(bad)
		var e *errs.Error
		if !errors.As(lerr, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("Rollback(%q) = %v, want SCHEMA_INVALID", bad, lerr)
		}
	}
}

func TestRollbackRefusesBrokenTarget(t *testing.T) {
	s, dir := newTestStore(t)
	mustEnsure(t, s)
	gen1 := mustRotate(t, s)
	gen2 := mustRotate(t, s)

	// 损坏非 ACTIVE 的 gen1。
	keyPath := filepath.Join(dir, generationsName, gen1.Generation, genKeyName)
	if err := os.WriteFile(keyPath, []byte("garbage"), 0o600); err != nil {
		t.Fatalf("corrupt gen1 key: %v", err)
	}
	_, err := s.Rollback(gen1.Generation)
	codeOf(t, err, CodeCertMaterialInvalid)
	// 锚不动：ACTIVE 仍是 gen2。
	st, err := s.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if st.Active == nil || st.Active.Fingerprint != gen2.Fingerprint {
		t.Fatalf("refused rollback changed the anchor: %+v", st)
	}
	// gen2 的损坏在 retained 列表里诚实呈现 Problem 行（此处 gen1）。
	found := false
	for _, g := range st.Retained {
		if g.ID == gen1.Generation && g.Problem != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("retained list hides the broken generation: %+v", st.Retained)
	}
}

func TestRollbackToAlreadyActiveRefuses(t *testing.T) {
	s, _ := newTestStore(t)
	mustEnsure(t, s)
	gen1 := mustRotate(t, s)
	_, err := s.Rollback(gen1.Generation)
	codeOf(t, err, errs.CodeSchemaInvalid)
}

// --- 事实面 ---------------------------------------------------------------

func TestSelfSignedFactIsLeafEvidence(t *testing.T) {
	s, _ := newTestStore(t)
	// 铸造的身份：SelfSigned=true。
	id := mustEnsure(t, s)
	if !id.SelfSigned {
		t.Fatalf("minted identity SelfSigned=false")
	}
	// 非自签形状的候选（issuer != subject，签名来自另一把"CA"钥匙）导入后
	// SelfSigned=false；来源仍是 imported。
	now := time.Now()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ca key: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("serial: %v", err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "leaf", Organization: []string{"test"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"nas.test"},
	}
	issuer := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "external-ca", Organization: []string{"test"}},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, issuer, &key.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	imported, err := s.Import(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if imported.SelfSigned {
		t.Fatalf("externally-shaped leaf reported SelfSigned=true")
	}
	if imported.Source != SourceImported {
		t.Fatalf("source = %s, want imported", imported.Source)
	}
	if imported.Expired(now) || !imported.Expired(now.Add(25*time.Hour)) {
		t.Fatalf("Expired window wrong: %v/%v", imported.Expired(now), imported.Expired(now.Add(25*time.Hour)))
	}
}

func TestNewStoreRejectsEmptyDir(t *testing.T) {
	_, err := NewStore("", nil)
	codeOf(t, err, errs.CodeInternal)
}
