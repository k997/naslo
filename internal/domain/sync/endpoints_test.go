package sync

// endpoints_test.go — 端点注册域面钉测(naslo-v6y):形状门单一权威
// (认证方式词汇/凭据二选一/指纹词形/主机端口边界)、密封纪律(行内只有
// 密封引用,明文不落行)、写后必观察(登记返回的是重读行)、CAS 删除、
// NOT_FOUND 逐字。真实控制库(testutil 基线克隆,fake sealer 只计数——
// 密封机制本身是 identity 域的事)。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// countingSealer 是密封端口的计数 fake:明文只过帧,存密封形态(测试里
// 以反转字节模拟信封;域面永不触碰形态)。
type countingSealer struct {
	mu     sync.Mutex
	vault  map[string][]byte
	calls  int
	opens  int
	secret []byte
}

func newCountingSealer(plaintext []byte) *countingSealer {
	return &countingSealer{vault: map[string][]byte{}, secret: plaintext}
}

func (s *countingSealer) Seal(_ context.Context, ref, _ string, plaintext []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	b := append([]byte(nil), plaintext...)
	for i := range b {
		b[i] ^= 0xFF
	}
	s.vault[ref] = b
	return nil
}

func (s *countingSealer) Open(_ context.Context, ref, _ string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opens++
	b, ok := s.vault[ref]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "no sealed secret under this ref")
	}
	out := append([]byte(nil), b...)
	for i := range out {
		out[i] ^= 0xFF
	}
	return out, nil
}

func endpointTestSpec() EndpointSpec {
	return EndpointSpec{
		Name: "nas-b", Host: "nas-b.local", Port: 22, Username: "ops",
		AuthMethod: EndpointAuthPassword, Password: "s3cret-material",
		HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}
}

// TestCreateEndpointSealsAndRereads:登记 = 密封 + 落库 + 重读;行内只有
// 密封引用;返回行与库行一致(写后必观察)。
func TestCreateEndpointSealsAndRereads(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("s3cret-material"))

	rec, err := store.CreateEndpoint(context.Background(), sealer, endpointTestSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(rec.UID, "sep-") || !strings.HasPrefix(rec.CredentialRef, "sec-") {
		t.Fatalf("server-minted ids missing: uid=%s ref=%s", rec.UID, rec.CredentialRef)
	}
	// 重读对照:返回行 = 库行(写后必观察)。
	got, err := store.GetEndpoint(context.Background(), rec.UID)
	if err != nil {
		t.Fatalf("get after create: %v", err)
	}
	if got != rec {
		t.Fatalf("re-read mismatch: %+v vs %+v", got, rec)
	}
	if got.HostKeyFingerprint != "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("fingerprint must be stored in canonical raw-b64 form, got %q", got.HostKeyFingerprint)
	}
	if sealer.calls != 1 {
		t.Fatalf("seal calls = %d, want 1", sealer.calls)
	}
}

// TestCreateEndpointValidationGates:形状门单一权威逐腿(域拒绝,API 面
// 零复制的前提)。
func TestCreateEndpointValidationGates(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("x"))

	legs := []struct {
		name  string
		mutfn func(*EndpointSpec)
		field string
	}{
		{"empty name", func(s *EndpointSpec) { s.Name = " " }, "name"},
		{"empty host", func(s *EndpointSpec) { s.Host = "" }, "host"},
		{"host with space", func(s *EndpointSpec) { s.Host = "nas b.local" }, "host"},
		{"port zero", func(s *EndpointSpec) { s.Port = 0 }, "port"},
		{"port too big", func(s *EndpointSpec) { s.Port = 65536 }, "port"},
		{"empty username", func(s *EndpointSpec) { s.Username = "" }, "username"},
		{"unknown auth method", func(s *EndpointSpec) { s.AuthMethod = "KERBEROS" }, "authMethod"},
		{"password auth without password", func(s *EndpointSpec) { s.Password = "" }, "password"},
		{"password auth carrying key", func(s *EndpointSpec) { s.PrivateKeyPEM = []byte("pem") }, "authMethod"},
		{"key auth without pem", func(s *EndpointSpec) {
			s.AuthMethod, s.Password = EndpointAuthPrivateKey, ""
		}, "privateKeyPem"},
		{"key auth carrying password", func(s *EndpointSpec) {
			s.AuthMethod, s.PrivateKeyPEM = EndpointAuthPrivateKey, []byte("pem")
			s.Password = "also-a-password"
		}, "authMethod"},
		{"empty fingerprint", func(s *EndpointSpec) { s.HostKeyFingerprint = " " }, "hostKeyFingerprint"},
		{"non-sha256 fingerprint", func(s *EndpointSpec) { s.HostKeyFingerprint = "MD5:AAAA" }, "hostKeyFingerprint"},
		{"undecodable fingerprint", func(s *EndpointSpec) { s.HostKeyFingerprint = "SHA256:!!!" }, "hostKeyFingerprint"},
		{"short digest fingerprint", func(s *EndpointSpec) { s.HostKeyFingerprint = "SHA256:AAAA" }, "hostKeyFingerprint"},
	}
	for _, leg := range legs {
		spec := endpointTestSpec()
		leg.mutfn(&spec)
		_, err := store.CreateEndpoint(context.Background(), sealer, spec)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("%s: want typed SCHEMA_INVALID, got %v", leg.name, err)
		}
		if field := e.Details["field"]; field != leg.field {
			t.Fatalf("%s: refusal field = %q, want %q (envelope %v)", leg.name, field, leg.field, e.Details)
		}
	}
	// 指纹规范化接受标准与无 padding 两种形态,产出同一规范事实。
	spec := endpointTestSpec()
	spec.HostKeyFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	one, err := store.CreateEndpoint(context.Background(), sealer, spec)
	if err != nil {
		t.Fatalf("padded fingerprint refused: %v", err)
	}
	spec2 := endpointTestSpec()
	spec2.HostKeyFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	two, err := store.CreateEndpoint(context.Background(), sealer, spec2)
	if err != nil {
		t.Fatalf("unpadded fingerprint refused: %v", err)
	}
	if one.HostKeyFingerprint != two.HostKeyFingerprint {
		t.Fatalf("fingerprint canonicalization drift: %q vs %q", one.HostKeyFingerprint, two.HostKeyFingerprint)
	}
}

// TestEndpointCredentialsNeverTouchRows:凭据卫生钉——登记后全行扫描,
// 明文不出现在任何列(行的唯一凭据形态是密封引用)。
func TestEndpointCredentialsNeverTouchRows(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("s3cret-material"))

	rec, err := store.CreateEndpoint(context.Background(), sealer, endpointTestSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	rows, err := store.ListEndpoints(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	for _, col := range []string{rows[0].UID, rows[0].Name, rows[0].Host, rows[0].Username,
		rows[0].AuthMethod, rows[0].CredentialRef, rows[0].HostKeyFingerprint, rows[0].Root} {
		if strings.Contains(col, "s3cret-material") {
			t.Fatalf("plaintext material leaked into row column %q", col)
		}
	}
	// 开封经同一密封引用往返;错用途 fail-closed(实现方语义,这里钉
	// 域面只传 purpose 常量)。
	if _, err := sealer.Open(context.Background(), rec.CredentialRef, PurposeSFTPCredential); err != nil {
		t.Fatalf("open under the registered purpose must succeed: %v", err)
	}
}

// TestDeleteEndpointCAS:删除是 CAS——存在行删成,未知 uid typed
// NOT_FOUND(调用方视图已过期不静默成功)。
func TestDeleteEndpointCAS(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("x"))

	rec, err := store.CreateEndpoint(context.Background(), sealer, endpointTestSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := store.DeleteEndpoint(context.Background(), rec.UID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.DeleteEndpoint(context.Background(), rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("second delete must be typed NOT_FOUND, got %v", err)
	}
	if _, err := store.GetEndpoint(context.Background(), rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get after delete must be typed NOT_FOUND, got %v", err)
	}
}

// TestDeleteEndpointRefusedWhileJobsReferenceIt(naslo-19a4n):端点行与
// 密封凭据同事务销毁不可逆——仍引用该端点(端点 UID 即 EndpointRef 的
// StorageUID 寻址键)的 job 必须使删除 typed 拒绝并列出引用,不静默把
// N 个任务废成每轮 SCHEMA_INVALID「no registration」的永久 BLOCKED。
func TestDeleteEndpointRefusedWhileJobsReferenceIt(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("x"))
	rec, err := store.CreateEndpoint(context.Background(), sealer, endpointTestSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	jstore := NewStore(db)
	srcJob, err := jstore.CreateJob(context.Background(), "job-srcref", Spec{
		Source:      EndpointRef{StorageUID: rec.UID, Scope: "data"},
		Destination: EndpointRef{StorageUID: "fs-elsewhere", Scope: "data"},
		Direction:   DirectionTWO_WAY, ConflictPolicy: ConflictFAIL,
		DeletePolicy: DeleteKEEP_REMOTE, FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create src-ref job: %v", err)
	}
	dstJob, err := jstore.CreateJob(context.Background(), "job-dstref", Spec{
		Source:      EndpointRef{StorageUID: "fs-elsewhere", Scope: "data"},
		Destination: EndpointRef{StorageUID: rec.UID, Scope: "data"},
		Direction:   DirectionTWO_WAY, ConflictPolicy: ConflictFAIL,
		DeletePolicy: DeleteKEEP_REMOTE, FilterRevision: 1,
	})
	if err != nil {
		t.Fatalf("create dst-ref job: %v", err)
	}

	err = store.DeleteEndpoint(context.Background(), rec.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete with live references = %v, want DEPENDENCY_BLOCKED", err)
	}
	var e *errs.Error
	want := dstJob.UID + "," + srcJob.UID // 字典序:job-dstref < job-srcref
	if !errors.As(err, &e) || e.Details["referencedBy"] != want {
		t.Fatalf("referencedBy = %v, want %q (both job uids, sorted)", e.Details["referencedBy"], want)
	}
	// 拒绝是零效应:行与凭据照旧在场。
	if _, err := store.GetEndpoint(context.Background(), rec.UID); err != nil {
		t.Fatalf("endpoint must survive the refused delete: %v", err)
	}
}

// TestPrivateKeyPassphraseTravelsInTheSealedMaterial 钉住加密私钥的口令
// 密封往返(naslo-jp03):拨号面真实消费 ParsePrivateKeyWithPassphrase,
// 域层准入也接受 PRIVATE_KEY+口令——口令不进密封材料就是『登记成功、
// 每次拨号必败、错误暗示口令错』的静默丢弃。材料词形:PEM(NUL-free
// ASCII)+ 0x00 分隔 + 口令;无口令的既有密封 blob 无 NUL,天然兼容。
func TestPrivateKeyPassphraseTravelsInTheSealedMaterial(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	pem := []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nb64body\n-----END OPENSSH PRIVATE KEY-----\n")

	sealed := map[string][]byte{}
	sealer := captureSealer{inner: newCountingSealer(nil), sealed: sealed}
	spec := EndpointSpec{
		Name: "nas-key", Host: "nas-b.local", Port: 22, Username: "ops",
		AuthMethod: EndpointAuthPrivateKey, PrivateKeyPEM: pem, KeyPassphrase: "treasure",
		HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}
	if _, err := store.CreateEndpoint(context.Background(), sealer, spec); err != nil {
		t.Fatalf("create encrypted-key endpoint: %v", err)
	}
	var got []byte
	for _, m := range sealed {
		got = m
	}
	gotPEM, gotPass := SplitPrivateKeyMaterial(got)
	if string(gotPEM) != string(pem) {
		t.Fatalf("PEM did not round-trip: %q", gotPEM)
	}
	if gotPass != "treasure" {
		t.Fatalf("passphrase was dropped from the sealed material (got %q) — registration accepts it, dialing needs it", gotPass)
	}
	// 无口令词形:材料就是裸 PEM(无 NUL),legacy 密封 blob 兼容。
	bare := spec
	bare.KeyPassphrase = ""
	bareSealed := map[string][]byte{}
	sealer2 := captureSealer{inner: newCountingSealer(nil), sealed: bareSealed}
	if _, err := store.CreateEndpoint(context.Background(), sealer2, bare); err != nil {
		t.Fatalf("create bare-key endpoint: %v", err)
	}
	for _, m := range bareSealed {
		if p, pass := SplitPrivateKeyMaterial(m); pass != "" || strings.Contains(string(m), "\x00") {
			t.Fatalf("bare key material must stay raw PEM: pem=%q pass=%q", p, pass)
		}
	}
}

// captureSealer 捕获 Seal 的明文入参(测试只验词形,不落任何存储)。
type captureSealer struct {
	inner  CredentialSealer
	sealed map[string][]byte
}

func (c captureSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	if err := c.inner.Seal(ctx, ref, purpose, plaintext); err != nil {
		return err
	}
	c.sealed[ref] = plaintext
	return nil
}

func (c captureSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return c.inner.Open(ctx, ref, purpose)
}
