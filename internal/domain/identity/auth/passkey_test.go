package auth

// passkey_test.go — Passkey 面的域钉测(naslo-bnw)。测试内自带一个软件
// authenticator(ES256/P-256 + 手写最小 CBOR):它是测试夹具,不是产品
// 协议实现——产品的协议事实全部来自 github.com/go-webauthn/webauthn(库),
// 软件 authenticator 只是把「真实浏览器会交上来的形状」钉进竖切测试。
//
// 证据组:
//  1. 绑定全链(门槛→begin 观察仪式行→finish 观察凭据行+代次+会话全灭);
//  2. 断言全链(begin→finish 签发输入+计数水位推进→重放拒绝——零计数
//     authenticator 的重放防线就是仪式一次性);
//  3. 克隆怀疑(计数回退)typed 拒绝 + 审计缝事实;
//  4. 设备丢失恢复面:移除不需要设备在场/证明,行删除+代次+1+会话全灭,
//     未知凭据 typed NOT_FOUND;口令门槛(恢复地板)钉死;
//  5. 仪式一次性/词表错位 fail-closed;配置非法构造期红。

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// testRP 是域钉测的依赖方事实(RPID 必须是可注册域——库拒绝 IP 字面量,
// 由 TestPasskeyFaceConfigGate 钉)。
const testRPID = "naslo.test"

var testRPOrigins = []string{"https://127.0.0.1:7431"}

// pkNow 是流程测试的固定时钟。
var pkNow = time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)

// newPasskeyWorld 装配:标准世界(口令在册的 admin)+ WebAuthn 面 +
// 会话店(观察凭据变更吊销)。
type passkeyWorld struct {
	*testWorld
	face      *PasskeyFace
	sessions  *SessionStore
	auditRows []string // SetLoginFailureAudit 记录的 (loginName,reason) 平铺
}

func newPasskeyWorld(t *testing.T) *passkeyWorld {
	t.Helper()
	tw, _ := setupTOTPPrincipal(t)
	w := &passkeyWorld{testWorld: tw}
	face, err := w.s.PasskeyFace(PasskeyConfig{
		RPID: testRPID, RPDisplayName: "Naslo", RPOrigins: testRPOrigins,
	})
	if err != nil {
		t.Fatalf("PasskeyFace: %v", err)
	}
	w.face = face
	ss, err := NewSessionStore(w.s, w.db)
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	w.sessions = ss
	w.s.SetLoginFailureAudit(func(_ context.Context, loginName, reason string) error {
		w.auditRows = append(w.auditRows, loginName+"\x00"+reason)
		return nil
	})
	return w
}

// adminUID 解析世界主体的 uid(口令已设,主体可用)。
func (w *passkeyWorld) adminUID(t *testing.T) string {
	t.Helper()
	p, ok := w.s.Authenticate(w.s.AdminToken())
	if !ok {
		t.Fatal("admin token authentication broke")
	}
	return p.UID
}

// issueSession 铸一枚活会话(观察吊销用),返回 raw token。
func (w *passkeyWorld) issueSession(t *testing.T, uid string) string {
	t.Helper()
	raw, _, err := w.sessions.Issue(w.ctx, uid, readEpoch(t, w, uid), pkNow)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, err := w.sessions.Resolve(w.ctx, raw, pkNow); err != nil {
		t.Fatalf("fresh session did not resolve: %v", err)
	}
	return raw
}

func readEpoch(t *testing.T, w *passkeyWorld, uid string) int64 {
	t.Helper()
	row, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil || !ok {
		t.Fatalf("read credential row: %+v ok=%v err=%v", row, ok, err)
	}
	return row.Epoch
}

// expectSessionDead/Alive 是吊销面的写后必观察。
func (w *passkeyWorld) expectSessionDead(t *testing.T, raw string, when time.Time) {
	t.Helper()
	if _, err := w.sessions.Resolve(w.ctx, raw, when); err == nil {
		t.Fatal("session still resolves; credential-change revocation did not land")
	}
}

func (w *passkeyWorld) expectSessionAlive(t *testing.T, raw string, when time.Time) {
	t.Helper()
	if _, err := w.sessions.Resolve(w.ctx, raw, when); err != nil {
		t.Fatalf("session unexpectedly refused: %v", err)
	}
}

// dbPasskeyRows 读回主体的凭据行(写后必观察)。
func (w *passkeyWorld) dbPasskeyRows(t *testing.T, uid string) []passkeyRow {
	t.Helper()
	rows, err := readPasskeyRows(w.ctx, w.db, uid)
	if err != nil {
		t.Fatalf("readPasskeyRows: %v", err)
	}
	return rows
}

// dbCeremonyCount 数仪式行(观察 put/prune)。
func (w *passkeyWorld) dbCeremonyCount(t *testing.T) int {
	t.Helper()
	n := 0
	err := w.db.Read(w.ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(w.ctx, `SELECT challenge FROM identity_webauthn_ceremonies`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n++
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("count ceremonies: %v", err)
	}
	return n
}

// ——— 软件 authenticator(测试夹具,非产品实现)———————————————

// softwareAuthenticator 铸 ES256 凭据并按 WebAuthn L2 形状产出注册/断言
// 响应。计数器可注入(克隆钉测用)。
type softwareAuthenticator struct {
	priv      *ecdsa.PrivateKey
	credID    []byte
	rpID      string
	origin    string
	signCount uint32
}

func newSoftwareAuthenticator(t *testing.T, rpID, origin string) *softwareAuthenticator {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate P-256 key: %v", err)
	}
	credID := make([]byte, 32)
	if _, err := rand.Read(credID); err != nil {
		t.Fatalf("mint credential id: %v", err)
	}
	return &softwareAuthenticator{priv: priv, credID: credID, rpID: rpID, origin: origin}
}

// ——— 最小 CBOR(只覆盖本夹具产出的固定形状)———————————————

func cborHead(major byte, n uint64) []byte {
	var out []byte
	switch {
	case n < 24:
		out = []byte{major<<5 | byte(n)}
	case n <= 0xff:
		out = []byte{major<<5 | 24, byte(n)}
	case n <= 0xffff:
		out = []byte{major<<5 | 25, byte(n >> 8), byte(n)}
	default:
		out = []byte{major<<5 | 26, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
	return out
}

func cborText(s string) []byte { return append(cborHead(3, uint64(len(s))), s...) }

func cborBytes(b []byte) []byte { return append(cborHead(2, uint64(len(b))), b...) }

func cborMap(pairs ...[]byte) []byte {
	out := cborHead(5, uint64(len(pairs))/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, pairs[i]...)
		out = append(out, pairs[i+1]...)
	}
	return out
}

func cborUint(n uint64) []byte { return cborHead(0, n) }

func cborNint(n uint64) []byte {
	out := cborHead(0, n)
	out[0] |= 0x20
	return out
}

// coseEC2P256Key 编码 COSE 公钥:{1:2 (kty EC2), 3:-7 (alg ES256),
// -1:1 (crv P-256), -2:x, -3:y}。CBOR 负整数编码值 -1-n:标签 -7 用
// n=6,-1 用 n=0,-2 用 n=1,-3 用 n=2。
func (a *softwareAuthenticator) coseKey() []byte {
	x := a.priv.PublicKey.X.FillBytes(make([]byte, 32))
	y := a.priv.PublicKey.Y.FillBytes(make([]byte, 32))
	return cborMap(
		cborUint(1), cborUint(2),
		cborUint(3), cborNint(6),
		cborNint(0), cborUint(1),
		cborNint(1), cborBytes(x),
		cborNint(2), cborBytes(y),
	)
}

func rpIDHash(rpID string) []byte {
	sum := sha256.Sum256([]byte(rpID))
	return sum[:]
}

// clientData 编码客户端数据(type 是 webauthn.create / webauthn.get)。
func (a *softwareAuthenticator) clientData(typ, challenge string) []byte {
	buf, err := json.Marshal(struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}{Type: typ, Challenge: challenge, Origin: a.origin})
	if err != nil {
		panic(err)
	}
	return buf
}

// RegistrationResponse 产出 §7.1 形状的注册响应(fmt none,UP|UV|AT,
// 计数 0)。
func (a *softwareAuthenticator) RegistrationResponse(challenge string) []byte {
	cd := a.clientData("webauthn.create", challenge)
	cdHash := sha256.Sum256(cd)
	authData := append([]byte{}, rpIDHash(a.rpID)...)
	authData = append(authData, 0x45) // UP|UV|AT
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], 0)
	authData = append(authData, count[:]...)
	authData = append(authData, make([]byte, 16)...) // aaguid 零值
	authData = append(authData, byte(len(a.credID)>>8), byte(len(a.credID)))
	authData = append(authData, a.credID...)
	authData = append(authData, a.coseKey()...)
	attObj := cborMap(
		cborText("fmt"), cborText("none"),
		cborText("attStmt"), cborMap(),
		cborText("authData"), cborBytes(authData),
	)
	id := base64RawURL(a.credID)
	buf, err := json.Marshal(map[string]any{
		"id":    id,
		"rawId": id,
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64RawURL(cd),
			"attestationObject": base64RawURL(attObj),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults": map[string]any{},
	})
	if err != nil {
		panic(err)
	}
	_ = cdHash
	return buf
}

// AssertionResponse 产出 §7.2 形状的断言响应(UP|UV,可注入计数)。
func (a *softwareAuthenticator) AssertionResponse(challenge string, userHandle []byte) []byte {
	cd := a.clientData("webauthn.get", challenge)
	cdHash := sha256.Sum256(cd)
	authData := append([]byte{}, rpIDHash(a.rpID)...)
	authData = append(authData, 0x05) // UP|UV
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], a.signCount)
	authData = append(authData, count[:]...)
	digest := sha256.Sum256(append(append([]byte{}, authData...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.priv, digest[:])
	if err != nil {
		panic(err)
	}
	id := base64RawURL(a.credID)
	buf, err := json.Marshal(map[string]any{
		"id":    id,
		"rawId": id,
		"type":  "public-key",
		"response": map[string]any{
			"authenticatorData": base64RawURL(authData),
			"clientDataJSON":    base64RawURL(cd),
			"signature":         base64RawURL(sig),
			"userHandle":        base64RawURL(userHandle),
		},
		"clientExtensionResults": map[string]any{},
	})
	if err != nil {
		panic(err)
	}
	return buf
}

func base64RawURL(b []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], b[i:])
		v := uint32(chunk[0])<<16 | uint32(chunk[1])<<8 | uint32(chunk[2])
		out.WriteByte(alphabet[v>>18&0x3f])
		out.WriteByte(alphabet[v>>12&0x3f])
		if n > 1 {
			out.WriteByte(alphabet[v>>6&0x3f])
		}
		if n > 2 {
			out.WriteByte(alphabet[v&0x3f])
		}
	}
	return out.String()
}

// optionsChallenge 从 begin 的 wire JSON 抽挑战(测试侧的关联读回)。
func optionsChallenge(t *testing.T, options json.RawMessage) string {
	t.Helper()
	var wire struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &wire); err != nil || wire.PublicKey.Challenge == "" {
		t.Fatalf("options carry no challenge: %s (%v)", options, err)
	}
	return wire.PublicKey.Challenge
}

// mustEnroll 走完 绑定→确认,返回凭据 id(材料仅测试内使用)。
func (w *passkeyWorld) mustEnroll(t *testing.T, uid string, authn *softwareAuthenticator) string {
	t.Helper()
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	id, epoch, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "test key",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow)
	if err != nil {
		t.Fatalf("FinishPasskeyRegistration: %v", err)
	}
	if id == "" || epoch == 0 {
		t.Fatalf("enrollment returned id=%q epoch=%d", id, epoch)
	}
	return id
}

// ——— 钉测 ————————————————————————————————————————————

// TestPasskeyFaceConfigGate:配置缺项/非法(IP 字面量 RPID——库按域校验
// 拒绝)构造期红。
func TestPasskeyFaceConfigGate(t *testing.T) {
	s := newTestStore(t)
	for _, cfg := range []PasskeyConfig{
		{},
		{RPID: "naslo.test"},
		{RPID: "naslo.test", RPDisplayName: "Naslo"},
		{RPID: "naslo.test", RPDisplayName: "Naslo", RPOrigins: []string{}},
		// 库拒绝 IP 字面量作 RPID(webauthn 只接受可注册域)。
		{RPID: "127.0.0.1", RPDisplayName: "Naslo", RPOrigins: testRPOrigins},
	} {
		if _, err := s.PasskeyFace(cfg); err == nil {
			t.Fatalf("PasskeyFace(%+v) assembled without error", cfg)
		}
	}
	if _, err := s.PasskeyFace(PasskeyConfig{
		RPID: testRPID, RPDisplayName: "Naslo", RPOrigins: testRPOrigins,
	}); err != nil {
		t.Fatalf("valid config refused: %v", err)
	}
}

// TestPasskeyRegistrationLifecycle:门槛(begin 前必须有口令凭据)→
// begin 观察仪式行 → finish 观察凭据行/代次/会话全灭 → 重复 finish 按
// 仪式已消费拒绝 → 重复注册同一凭据 typed ALREADY_EXISTS。
func TestPasskeyRegistrationLifecycle(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)

	// 门槛:未设口令的主体(新铸)在 begin 就被拒——口令是恢复地板。
	fresh := newTestWorld(t)
	freshUID := func() string {
		p, ok := fresh.s.Authenticate(fresh.s.AdminToken())
		if !ok {
			t.Fatal("fresh admin token authentication broke")
		}
		return p.UID
	}()
	face2, err := fresh.s.PasskeyFace(PasskeyConfig{RPID: testRPID, RPDisplayName: "Naslo", RPOrigins: testRPOrigins})
	if err != nil {
		t.Fatalf("face2: %v", err)
	}
	if _, err := face2.BeginPasskeyRegistration(fresh.ctx, freshUID, pkNow); !errsIsSchemaInvalid(err) {
		t.Fatalf("begin without password credential = %v, want SCHEMA_INVALID", err)
	}

	raw := w.issueSession(t, uid)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])

	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyRegistration: %v", err)
	}
	// 写后必观察:仪式行在册(1 行),挑战与 options 逐字一致。
	if n := w.dbCeremonyCount(t); n != 1 {
		t.Fatalf("ceremony rows = %d, want 1", n)
	}
	challenge := optionsChallenge(t, options)
	var kind, principal string
	err = w.db.Read(w.ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(w.ctx,
			`SELECT kind, principal_uid FROM identity_webauthn_ceremonies WHERE challenge = ?`,
			challenge).Scan(&kind, &principal)
	})
	if err != nil || kind != ceremonyRegistration || principal != uid {
		t.Fatalf("ceremony row = kind %q principal %q (err %v)", kind, principal, err)
	}

	label := "test key"
	id, epoch, err := w.face.FinishPasskeyRegistration(w.ctx, uid, label,
		authn.RegistrationResponse(challenge), pkNow)
	if err != nil {
		t.Fatalf("FinishPasskeyRegistration: %v", err)
	}
	if epoch != 2 {
		t.Fatalf("epoch = %d, want 2 (password establishment = 1)", epoch)
	}
	// 写后必观察:凭据行在库,形状逐项。
	rows := w.dbPasskeyRows(t, uid)
	if len(rows) != 1 || rows[0].CredentialID != id || rows[0].Label != label {
		t.Fatalf("passkey rows = %+v, want one %q", rows, id)
	}
	if rows[0].SignCount != 0 || rows[0].BackupEligible || rows[0].BackupState || !rows[0].LastUsedAt.IsZero() {
		t.Fatalf("fresh row flags = %+v (signCount 0, last_used NULL expected)", rows[0])
	}
	if len(rows[0].PublicKey) == 0 || rows[0].AttestationFormat != "none" {
		t.Fatalf("fresh row material = format %q key %d bytes", rows[0].AttestationFormat, len(rows[0].PublicKey))
	}
	// 仪式行已消费。
	if n := w.dbCeremonyCount(t); n != 0 {
		t.Fatalf("ceremony rows after finish = %d, want 0", n)
	}
	// 绑定是凭据变更:既有会话全灭(包括发起绑定的这枚)。
	w.expectSessionDead(t, raw, pkNow)

	// 重复 finish(同一挑战):仪式已消费,typed UNAUTHORIZED。
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, label,
		authn.RegistrationResponse(challenge), pkNow); !errsIsUnauthorized(err) {
		t.Fatalf("double finish = %v, want UNAUTHORIZED ceremony consumed", err)
	}
	// 重复注册同一 authenticator 凭据(新仪式):typed ALREADY_EXISTS。
	options, err = w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("re-begin: %v", err)
	}
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, label+" 2",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow); !errsIsAlreadyExists(err) {
		t.Fatalf("duplicate credential = %v, want ALREADY_EXISTS", err)
	}
	// 形状错:标签空白。
	options, _ = w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "  ",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow); !errsIsSchemaInvalid(err) {
		t.Fatalf("blank label = %v, want SCHEMA_INVALID", err)
	}
}

// TestPasskeyAssertionLifecycleAndReplay:断言成功签发输入+计数推进;
// 同一响应重放按仪式已消费拒绝(零计数 authenticator 的重放防线)。
func TestPasskeyAssertionLifecycleAndReplay(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	w.mustEnroll(t, uid, authn)
	epochBefore := readEpoch(t, w, uid)

	options, err := w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("BeginPasskeyLogin: %v", err)
	}
	if n := w.dbCeremonyCount(t); n != 1 {
		t.Fatalf("assertion ceremony rows = %d, want 1", n)
	}
	creds, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte(uid)), pkNow)
	if err != nil || !ok {
		t.Fatalf("FinishPasskeyLogin = (%+v, %v, %v)", creds, ok, err)
	}
	if creds.UID != uid || creds.Name != "admin" || creds.CredentialEpoch != epochBefore {
		t.Fatalf("resolved identity = %+v, want uid %s epoch %d", creds, uid, epochBefore)
	}
	// 计数水位:零计数 authenticator 保持 0,但 last_used_at 已盖章,
	// 且盖章时刻就是动词注入的时钟(包纪律:每个动词携带 now,回写不得
	// 直呼 time.Now——naslo-ju8xx②)。
	rows := w.dbPasskeyRows(t, uid)
	if len(rows) != 1 || rows[0].SignCount != 0 || !rows[0].LastUsedAt.Equal(pkNow) {
		t.Fatalf("row after assertion = %+v (last_used %v, want the injected %v)", rows[0], rows[0].LastUsedAt, pkNow)
	}
	// 断言不是凭据变更:代次不动。
	if got := readEpoch(t, w, uid); got != epochBefore {
		t.Fatalf("epoch moved on assertion: %d → %d", epochBefore, got)
	}

	// 重放同一响应:仪式已消费(原子 DELETE 认领),typed UNAUTHORIZED。
	if _, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte(uid)), pkNow); ok || !errsIsUnauthorized(err) {
		t.Fatalf("replay = (%v, %v), want UNAUTHORIZED", ok, err)
	}

	// 未知句柄的断言:typed UNAUTHORIZED(公开答案单一),无身份记账。
	options, err = w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("re-begin login: %v", err)
	}
	if _, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte("usr-unknown")), pkNow); ok || !errsIsUnauthorized(err) {
		t.Fatalf("unknown handle = (%v, %v), want UNAUTHORIZED", ok, err)
	}

	// 形状垃圾:typed UNAUTHORIZED(不认领任何仪式行)。
	options, _ = w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if _, ok, err := w.face.FinishPasskeyLogin(w.ctx, []byte(`{"nope":1}`), pkNow); ok || !errsIsUnauthorized(err) {
		t.Fatalf("garbage response = (%v, %v), want UNAUTHORIZED", ok, err)
	}
}

// TestPasskeyCloneDetection:计数回退(克隆怀疑)typed 拒绝,审计缝
// 携带 passkey_clone_suspected,会话不签发,水位不推进。
func TestPasskeyCloneDetection(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	w.mustEnroll(t, uid, authn)

	// 第一枚断言把计数推进到 5(注册水位 0 → 5)。
	authn.signCount = 5
	options, err := w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("begin login: %v", err)
	}
	if _, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte(uid)), pkNow); err != nil || !ok {
		t.Fatalf("first assertion with count 5 = (%v, %v)", ok, err)
	}
	if rows := w.dbPasskeyRows(t, uid); rows[0].SignCount != 5 {
		t.Fatalf("watermark = %d, want 5", rows[0].SignCount)
	}

	// 第二份「克隆」以同计数(未推进)断言:typed UNAUTHORIZED + 审计事实。
	options, err = w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("begin login: %v", err)
	}
	creds, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte(uid)), pkNow)
	if ok || !errsIsUnauthorized(err) {
		t.Fatalf("clone assertion = (%+v, %v, %v), want UNAUTHORIZED refusal", creds, ok, err)
	}
	if creds.UID == "" {
		t.Fatal("clone refusal lost the resolved identity (limiter keying broken)")
	}
	found := false
	for _, row := range w.auditRows {
		if row == "admin\x00"+loginFailPasskeyClone {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit rows = %v, want %s fact", w.auditRows, loginFailPasskeyClone)
	}
	if rows := w.dbPasskeyRows(t, uid); rows[0].SignCount != 5 {
		t.Fatalf("watermark moved on clone refusal: %d, want 5", rows[0].SignCount)
	}
}

// TestPasskeyDeviceLossRecovery:移除不需要设备在场/证明;行删除+代次+1+
// 会话全灭;未知凭据 typed NOT_FOUND;移除后断言(窃取的旧凭据)不再
// 解析。
func TestPasskeyDeviceLossRecovery(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	id := w.mustEnroll(t, uid, authn)
	epoch := readEpoch(t, w, uid)

	// 「另一台设备」的会话在册;移除丢失设备后它必须死。
	raw := w.issueSession(t, uid)
	newEpoch, err := w.face.RemovePasskey(w.ctx, uid, id, pkNow)
	if err != nil {
		t.Fatalf("RemovePasskey: %v", err)
	}
	if newEpoch != epoch+1 {
		t.Fatalf("remove epoch = %d, want %d", newEpoch, epoch+1)
	}
	if rows := w.dbPasskeyRows(t, uid); len(rows) != 0 {
		t.Fatalf("rows after removal = %+v, want none", rows)
	}
	w.expectSessionDead(t, raw, pkNow)

	// 移除不存在的凭据:typed NOT_FOUND(状态错,不吞)。
	if _, err := w.face.RemovePasskey(w.ctx, uid, id, pkNow); !errsIsNotFound(err) {
		t.Fatalf("re-remove = %v, want NOT_FOUND", err)
	}
	if _, err := w.face.RemovePasskey(w.ctx, uid, "", pkNow); !errsIsSchemaInvalid(err) {
		t.Fatalf("empty id = %v, want SCHEMA_INVALID", err)
	}

	// 旧凭据(丢失设备若被窃)断言:凭据已不在册,typed UNAUTHORIZED。
	options, err := w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("begin login: %v", err)
	}
	if _, ok, err := w.face.FinishPasskeyLogin(w.ctx,
		authn.AssertionResponse(optionsChallenge(t, options), []byte(uid)), pkNow); ok || !errsIsUnauthorized(err) {
		t.Fatalf("removed credential still authenticates: (%v, %v)", ok, err)
	}
}

// TestPasskeyListProjection:列表投影逐字段(无凭据材料出门)。
func TestPasskeyListProjection(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	w.mustEnroll(t, uid, authn)
	list, err := w.face.ListPasskeys(w.ctx, uid)
	if err != nil {
		t.Fatalf("ListPasskeys: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list = %+v, want 1 entry", list)
	}
	info := list[0]
	if info.Label != "test key" || info.AAGUID != "00000000-0000-0000-0000-000000000000" ||
		info.CreatedAt.IsZero() || !info.LastUsedAt.IsZero() || info.BackupEligible || info.BackupState {
		t.Fatalf("projection = %+v", info)
	}
	// 未知主体走生命周期门(NOT_FOUND)。
	if _, err := w.face.ListPasskeys(w.ctx, "usr-absent"); err == nil {
		t.Fatal("unknown principal listed")
	}
}

// TestPasskeyCeremonyKindMismatch:断言响应对注册仪式(kind 错位)按
// 手势不匹配拒绝,注册仪式行不被误烧成可用状态之外的事实。
func TestPasskeyCeremonyKindMismatch(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	// 只 begin 登录仪式,却交注册形状的响应(clientData type=webauthn.create):
	// 挑战能在断言行上定位到,但注册仪式不存在 → 消费拒绝。
	options, err := w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("begin login: %v", err)
	}
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	regBody := authn.RegistrationResponse(optionsChallenge(t, options))
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "k", regBody, pkNow); !errsIsUnauthorized(err) {
		t.Fatalf("registration against assertion ceremony = %v, want UNAUTHORIZED", err)
	}
	// 仪式行已烧(一次性),同一响应再来仍拒。
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "k", regBody, pkNow); !errsIsUnauthorized(err) {
		t.Fatalf("second attempt = %v, want UNAUTHORIZED", err)
	}
}

// TestPasskeyCeremonyTTLExpired:过期仪式按已消费拒绝(认领时的 TTL 门)。
func TestPasskeyCeremonyTTLExpired(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])
	body := authn.RegistrationResponse(optionsChallenge(t, options))
	// TTL(5min)刚过:拒绝。
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "k", body,
		pkNow.Add(PasskeyCeremonyTTL+time.Second)); !errsIsUnauthorized(err) {
		t.Fatalf("expired ceremony = %v, want UNAUTHORIZED", err)
	}
	// TTL 边界内照常完成(另起仪式)。
	options, err = w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("re-begin: %v", err)
	}
	if _, _, err := w.face.FinishPasskeyRegistration(w.ctx, uid, "k",
		authn.RegistrationResponse(optionsChallenge(t, options)), pkNow.Add(PasskeyCeremonyTTL-time.Second)); err != nil {
		t.Fatalf("in-TTL ceremony refused: %v", err)
	}
}

// TestPasskeyOptionsWireShape:begin 的 wire 形状钉死({"publicKey":{...}},
// 浏览器 API 直接送);注册 options 携带排除列表与 UV=required。
func TestPasskeyOptionsWireShape(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	options, err := w.face.BeginPasskeyRegistration(w.ctx, uid, pkNow)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	var creation struct {
		PublicKey struct {
			RP struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"rp"`
			User struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"user"`
			Challenge string `json:"challenge"`
			Selection struct {
				ResidentKey      string `json:"residentKey"`
				UserVerification string `json:"userVerification"`
			} `json:"authenticatorSelection"`
			Attestation string `json:"attestation"`
			Exclude     []any  `json:"excludeCredentials"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &creation); err != nil {
		t.Fatalf("decode creation options: %v", err)
	}
	if creation.PublicKey.RP.ID != testRPID || creation.PublicKey.RP.Name != "Naslo" {
		t.Fatalf("rp entity = %+v", creation.PublicKey.RP)
	}
	// 用户句柄 = uid(域裁决):wire 上逐字可见且可解码回 uid。
	if got, err := decodeBase64RawURL(creation.PublicKey.User.ID); err != nil || got != uid {
		t.Fatalf("user handle = %q (%v), want uid %s", creation.PublicKey.User.ID, err, uid)
	}
	if creation.PublicKey.Selection.ResidentKey != string(protocol.ResidentKeyRequirementRequired) ||
		creation.PublicKey.Selection.UserVerification != string(protocol.VerificationRequired) {
		t.Fatalf("selection = %+v", creation.PublicKey.Selection)
	}
	if creation.PublicKey.Attestation != string(protocol.PreferNoAttestation) {
		t.Fatalf("attestation preference = %q", creation.PublicKey.Attestation)
	}

	assertion, err := w.face.BeginPasskeyLogin(w.ctx, pkNow)
	if err != nil {
		t.Fatalf("begin login: %v", err)
	}
	var req struct {
		PublicKey struct {
			Challenge        string `json:"challenge"`
			UserVerification string `json:"userVerification"`
			AllowList        []any  `json:"allowCredentials"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(assertion, &req); err != nil {
		t.Fatalf("decode assertion options: %v", err)
	}
	if req.PublicKey.UserVerification != string(protocol.VerificationRequired) {
		t.Fatalf("assertion UV = %q, want required", req.PublicKey.UserVerification)
	}
	if len(req.PublicKey.AllowList) != 0 {
		t.Fatalf("discoverable login must send an empty allow list, got %+v", req.PublicKey.AllowList)
	}
}

// TestPasskeyCredentialEpochCASConflict(naslo-mh2j 修前红):同一主体两个
// 凭据变更并发,顺序模拟「两事务外读到同 prev」——操作 A(口令重置,真实
// 动词)先提交(prev → prev+1),操作 B(passkey 写半)携带 A 之前的决策
// 视图。改前:epoch UPDATE 无期望值护栏,B 静默把代次写回 prev+1,两次
// 变更坍缩为一次代次提升;改后:CAS 命中 0 行,typed 版本冲突上抛,B 整支
// 回滚(一胜一 typed 冲突,不坍缩、不回退)。
func TestPasskeyCredentialEpochCASConflict(t *testing.T) {
	w := newPasskeyWorld(t)
	uid := w.adminUID(t)
	authn := newSoftwareAuthenticator(t, testRPID, testRPOrigins[0])

	t.Run("remove passkey carries a stale view", func(t *testing.T) {
		credID := w.mustEnroll(t, uid, authn)
		prev := readEpoch(t, w, uid)
		// 操作 A:并发的口令重置先赢(prev → prev+1)。
		w.seedCredential(uid, testPassword, pkNow)
		if got := readEpoch(t, w, uid); got != prev+1 {
			t.Fatalf("competing credential change did not land: epoch = %d, want %d", got, prev+1)
		}
		// 操作 B:携带决策时视图的移除写半(顺序模拟并发双变更的第二个
		// 提交者;期望值是 A 提交前读到的 prev)。
		_, err := removePasskeyRow(w.ctx, w.db, uid, credID, prev, pkNow)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("stale-view passkey removal err = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		// B 整支回滚:代次停在 A 的 prev+1,凭据行仍在。
		if got := readEpoch(t, w, uid); got != prev+1 {
			t.Fatalf("epoch after refused write = %d, want %d (no collapse, no regression)", got, prev+1)
		}
		if len(w.dbPasskeyRows(t, uid)) != 1 {
			t.Fatal("refused removal must roll back the row deletion")
		}
	})

	t.Run("register passkey carries a stale view", func(t *testing.T) {
		prev := readEpoch(t, w, uid)
		w.seedCredential(uid, testPassword, pkNow)
		if got := readEpoch(t, w, uid); got != prev+1 {
			t.Fatalf("competing credential change did not land: epoch = %d, want %d", got, prev+1)
		}
		_, err := insertPasskeyRow(w.ctx, w.db, passkeyRow{
			CredentialID: "cred-cas-stale-view", PrincipalUID: uid, Label: "cas",
			PublicKey: []byte{0x04, 0x01}, AttestationFormat: "none",
			Transports: []string{"internal"}, CreatedAt: pkNow.UTC(),
		}, prev, pkNow)
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("stale-view passkey registration err = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		if got := readEpoch(t, w, uid); got != prev+1 {
			t.Fatalf("epoch after refused write = %d, want %d (no collapse, no regression)", got, prev+1)
		}
		for _, r := range w.dbPasskeyRows(t, uid) {
			if r.CredentialID == "cred-cas-stale-view" {
				t.Fatal("refused registration must roll back the row insert")
			}
		}
	})
}

// ——— 小助手 ————————————————————————————————————————————

func errsIsUnauthorized(err error) bool  { return errs.Is(err, errs.CodeUnauthorized) }
func errsIsSchemaInvalid(err error) bool { return errs.Is(err, errs.CodeSchemaInvalid) }
func errsIsNotFound(err error) bool      { return errs.Is(err, errs.CodeNotFound) }
func errsIsAlreadyExists(err error) bool { return errs.Is(err, errs.CodeAlreadyExists) }

func decodeBase64RawURL(s string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return string(b), err
}
