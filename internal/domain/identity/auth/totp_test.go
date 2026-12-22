package auth

// totp_test.go — TOTP 第二因子的域钉测(naslo-hm4.2;naslo-avp 迁库)。
// 四组证据:
//  1. RFC 6238 Appendix B 官方 SHA-1 向量逐字钉截断实现(不自证);
//  2. 绑定/确认/轮换/解除全流程,每步写后必观察(重读凭据行与密封记录);
//  3. 判定面四值答案与重放门(水位持久化经重密封观察);
//  4. 双槽材料开封 fail-closed(词汇外记录 typed 拒绝)与 DB 写失败不落半态。
//
// 密码学原语不复用 RFC 向量之外的假设:hotpCode 直接对官方 8 位向量
// 钉死;6 位形状是同一 31 位值的 mod 10^6,由流程测试间接覆盖。

import (
	"context"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// totpNow 是流程测试的固定时钟(UTC,30s 步边界附近但不在边界上)。
var totpNow = time.Date(2026, 10, 5, 12, 0, 17, 0, time.UTC)

// totpCodeFor 按给定时刻计算密钥的当前验证码(测试助手:真实算法与
// 生产同路径,密钥材料在测试内自铸自耗)。
func totpCodeFor(t *testing.T, secretB32 string, at time.Time) string {
	t.Helper()
	raw, err := decodeTOTPSecret(secretB32)
	if err != nil {
		t.Fatalf("decode test secret: %v", err)
	}
	return hotpCode(raw, at.UTC().Unix()/TOTPPeriodSeconds, TOTPDigits)
}

// totpStepOf 返回时刻对应的步号。
func totpStepOf(at time.Time) int64 {
	return at.UTC().Unix() / TOTPPeriodSeconds
}

// setupTOTPPrincipal 铸一个已设口令的主体(第二因子的前置门槛;装置走
// 生产唯一凭据写面,naslo-9i7n)。
func setupTOTPPrincipal(t *testing.T) (*testWorld, string) {
	t.Helper()
	w := newTestWorld(t)
	p, ok := w.s.Authenticate(w.s.AdminToken())
	if !ok {
		t.Fatal("admin token authentication broke")
	}
	w.seedCredential(p.UID, testPassword, totpNow)
	return w, p.UID
}

// mustEnrollActive 走完 绑定→确认,返回在册密钥(材料仅测试内使用)。
func mustEnrollActive(t *testing.T, w *testWorld, uid string) string {
	t.Helper()
	secret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow)
	if err != nil {
		t.Fatalf("BeginTOTPEnrollment: %v", err)
	}
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, secret, totpNow), totpNow.Add(time.Second)); err != nil {
		t.Fatalf("ConfirmTOTPEnrollment: %v", err)
	}
	return secret
}

// dbPendingRecord 开封 pending 槽(写后必观察用)。
func dbPendingRecord(t *testing.T, w *testWorld, uid string) *totpRecord {
	t.Helper()
	row, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil || !ok || row.TOTPPendingRef == "" {
		t.Fatalf("pending slot not set: row=%+v ok=%v err=%v", row, ok, err)
	}
	rec, err := openTOTPRecord(w.ctx, w.db, w.mk, row.TOTPPendingRef, purposeTOTPPending,
		"test", uid, false)
	if err != nil {
		t.Fatalf("open pending record: %v", err)
	}
	return rec
}

// dbActiveRecord 开封在册槽(写后必观察用)。
func dbActiveRecord(t *testing.T, w *testWorld, uid string) *totpRecord {
	t.Helper()
	row, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil || !ok || row.TOTPRef == "" {
		t.Fatalf("active slot not set: row=%+v ok=%v err=%v", row, ok, err)
	}
	rec, err := openTOTPRecord(w.ctx, w.db, w.mk, row.TOTPRef, purposeTOTP,
		"test", uid, true)
	if err != nil {
		t.Fatalf("open active record: %v", err)
	}
	return rec
}

// dbTOTPRefs 读回凭据行的两个槽位引用(空串=无)。
func dbTOTPRefs(t *testing.T, w *testWorld, uid string) (active, pending string) {
	t.Helper()
	row, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil || !ok {
		t.Fatalf("read credential row: %+v ok=%v err=%v", row, ok, err)
	}
	return row.TOTPRef, row.TOTPPendingRef
}

// TestHOTPCodeRFC6238Vectors 逐字钉 RFC 6238 Appendix B 的 SHA-1 官方
// 向量(8 位;同密钥 ASCII "12345678901234567890")。实现偏离即红。
func TestHOTPCodeRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "94287082"},
		{1111111109, "07081804"},
		{1111111111, "14050471"},
		{1234567890, "89005924"},
		{2000000000, "69279037"},
		{20000000000, "65353130"},
	}
	for _, v := range vectors {
		if got := hotpCode(secret, v.unix/30, 8); got != v.code {
			t.Fatalf("hotpCode(T=%d) = %q, want RFC vector %q", v.unix, got, v.code)
		}
	}
}

// TestVerifyTOTPWindowAndShape:±1 步窗边界、非数字/错长不命中、
// 重放门(匹配步 ≤ lastUsed 即拒绝)。
func TestVerifyTOTPWindowAndShape(t *testing.T) {
	secret, err := MintTOTPSecret()
	if err != nil {
		t.Fatalf("MintTOTPSecret: %v", err)
	}
	code := totpCodeFor(t, secret, totpNow)
	step := totpStepOf(totpNow)

	// 窗内命中:当前步、±1 步边界(29s/31s 后仍是相邻步)。
	for _, at := range []time.Time{
		totpNow,
		totpNow.Add(29 * time.Second),
		totpNow.Add(31 * time.Second),
		totpNow.Add(-1 * time.Second),
	} {
		if got, ok := VerifyTOTP(secret, code, at, 0); !ok || got != step {
			t.Fatalf("VerifyTOTP at %s = (%d,%v), want (%d,true)", at, got, ok, step)
		}
	}
	// 窗外:62s 后窗已滑过该步。
	if _, ok := VerifyTOTP(secret, code, totpNow.Add(62*time.Second), 0); ok {
		t.Fatal("code verified 62s later, want window miss")
	}
	// 未来一步的码在当前时刻可用(窗 +1)。
	future := totpCodeFor(t, secret, totpNow.Add(TOTPPeriodSeconds*time.Second))
	if got, ok := VerifyTOTP(secret, future, totpNow, 0); !ok || got != step+1 {
		t.Fatalf("future-step code = (%d,%v), want (%d,true)", got, ok, step+1)
	}
	// 重放门:lastUsed ≥ 命中步 → 不通过。
	if _, ok := VerifyTOTP(secret, code, totpNow, step); ok {
		t.Fatal("replayed step accepted, want replay-gate refusal")
	}
	// 形状:非数字、错长、空串、空白。
	for _, bad := range []string{"12a456", "12345", "1234567", "", "      "} {
		if _, ok := VerifyTOTP(secret, bad, totpNow, 0); ok {
			t.Fatalf("malformed code %q verified, want refusal", bad)
		}
	}
	if _, ok := VerifyTOTP("!!!not-base32!!!", code, totpNow, 0); ok {
		t.Fatal("undecodable secret verified, want refusal")
	}
}

// TestTOTPEnrollmentConfirmFlow:绑定→确认全流程,每步写后必观察
// (重读凭据行与开封密封记录);确认即凭据变更(代次提升 + 吊销钩子);
// 密封落库形状(行存在、purpose 绑定)逐步钉。
func TestTOTPEnrollmentConfirmFlow(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	revoked := 0
	w.s.SetSessionRevoker(func(string) { revoked++ })

	secret, uri, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow)
	if err != nil {
		t.Fatalf("BeginTOTPEnrollment: %v", err)
	}
	if secret == "" || uri == "" {
		t.Fatal("begin returned empty material")
	}
	if want := "otpauth://totp/Naslo:admin?"; len(uri) < len(want) || uri[:len(want)] != want {
		t.Fatalf("otpauth uri = %q, want prefix %q", uri, want)
	}
	// 写后必观察:pending 槽落库(密封行存在 + 行引用),在册槽为空。
	pending := dbPendingRecord(t, w, uid)
	if pending.State != totpStatePending || pending.Secret != secret {
		t.Fatalf("pending record = %+v, want the minted secret in PENDING", pending)
	}
	active, pendingRef := dbTOTPRefs(t, w, uid)
	if active != "" || pendingRef == "" {
		t.Fatalf("slot refs after begin: active=%q pending=%q", active, pendingRef)
	}
	if n := w.dbSecretBlobCount(pendingRef); n != 1 {
		t.Fatalf("pending blob rows = %d, want 1", n)
	}
	if revoked != 0 {
		t.Fatalf("begin must not revoke sessions, revoked=%d", revoked)
	}

	// 错误码:typed UNAUTHORIZED,状态不变。
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, "000000", totpNow.Add(time.Second)); err == nil {
		t.Fatal("wrong-code confirm succeeded")
	} else {
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeUnauthorized {
			t.Fatalf("wrong-code confirm err = %v, want typed UNAUTHORIZED", err)
		}
	}

	// 正确码:确认成功,代次 1→2,吊销钩子恰好一发。
	epoch, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, secret, totpNow), totpNow.Add(time.Second))
	if err != nil {
		t.Fatalf("ConfirmTOTPEnrollment: %v", err)
	}
	if epoch != 2 {
		t.Fatalf("confirm epoch = %d, want 2", epoch)
	}
	if revoked != 1 {
		t.Fatalf("confirm revocations = %d, want 1", revoked)
	}
	// 写后必观察:在册槽 ACTIVE 带激活时刻与消费步号,pending 清空。
	a := dbActiveRecord(t, w, uid)
	if a.State != totpStateActive || a.Secret != secret {
		t.Fatalf("active record = %+v, want promoted secret in ACTIVE state", a)
	}
	if stamp, ok := parseStoreTime(a.ActivatedAt); !ok || stamp.IsZero() {
		t.Fatalf("activation stamp unparsable: %q", a.ActivatedAt)
	}
	if a.LastUsedStep != totpStepOf(totpNow) {
		t.Fatalf("lastUsedStep = %d, want confirmed step %d", a.LastUsedStep, totpStepOf(totpNow))
	}
	if _, pendingRef := dbTOTPRefs(t, w, uid); pendingRef != "" {
		t.Fatalf("pending slot not cleared by confirm: %q", pendingRef)
	}
	if !w.s.HasActiveTOTP(w.ctx, uid) {
		t.Fatal("HasActiveTOTP false after confirm")
	}
}

// TestTOTPRotationKeepsActiveDuringEnrollment:轮换期间旧因子继续
// 可用,确认那一刻才换;pending 密钥与旧因子互不串位。步梯:t0(确认
// A,消费步 S)→ t1(开始换 B,旧因子在 t1 仍可用,确认 B)→ t2(只
// 认 B)。
func TestTOTPRotationKeepsActiveDuringEnrollment(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	oldSecret := mustEnrollActive(t, w, uid)
	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)
	t2 := t1.Add(TOTPPeriodSeconds * time.Second)

	newSecret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, t1)
	if err != nil {
		t.Fatalf("re-begin: %v", err)
	}
	if newSecret == oldSecret {
		t.Fatal("rotation minted the same secret")
	}
	// 轮换中:旧因子在 t1(下一步)照常判定,在册记录未动。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, oldSecret, t1), t1); got != TOTPFactorOK {
		t.Fatalf("old factor during rotation = %v, want TOTPFactorOK", got)
	}
	// 旧因子的码确认不了新绑定(pending 是新密钥)。
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, oldSecret, t1), t1); err == nil {
		t.Fatal("old-factor code confirmed the new enrollment")
	}
	epoch, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, newSecret, t1), t1)
	if err != nil {
		t.Fatalf("confirm rotation: %v", err)
	}
	if epoch < 3 {
		t.Fatalf("rotation epoch = %d, want monotonic growth", epoch)
	}
	// 换钥生效:旧码失效,新码通过。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, oldSecret, t2), t2); got != TOTPFactorInvalid {
		t.Fatalf("old code after rotation = %v, want TOTPFactorInvalid", got)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, newSecret, t2), t2); got != TOTPFactorOK {
		t.Fatalf("new code after rotation = %v, want TOTPFactorOK", got)
	}
}

// TestTOTPJudgeOutcomes:判定面四值答案 + 重放门 + PENDING 不强制 +
// 读失败折叠 Invalid。步梯:t0 走完确认(消费步 S),判定全部在
// t1(S+1)/t2(S+2) 上做。
func TestTOTPJudgeOutcomes(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)
	t2 := t1.Add(TOTPPeriodSeconds * time.Second)

	// 无因子/未知主体:None。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, "", totpNow); got != TOTPFactorNone {
		t.Fatalf("no-factor judge = %v, want TOTPFactorNone", got)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, "usr-does-not-exist", "123456", totpNow); got != TOTPFactorNone {
		t.Fatalf("unknown-uid judge = %v, want TOTPFactorNone", got)
	}
	// 仅 PENDING(开始未确认):不强制。
	if _, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, "", totpNow); got != TOTPFactorNone {
		t.Fatalf("pending-only judge = %v, want TOTPFactorNone (pending never enforces)", got)
	}

	secret := mustEnrollActive(t, w, uid)

	// Required:因子在册、码缺席(不消费步号)。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, "", t1); got != TOTPFactorRequired {
		t.Fatalf("empty-code judge = %v, want TOTPFactorRequired", got)
	}
	// Invalid:错码。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, "000000", t1); got != TOTPFactorInvalid {
		t.Fatalf("wrong-code judge = %v, want TOTPFactorInvalid", got)
	}
	// OK:t1 的正确码;同码第二次即重放。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, secret, t1), t1); got != TOTPFactorOK {
		t.Fatalf("valid-code judge = %v, want TOTPFactorOK", got)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, secret, t1), t1.Add(time.Second)); got != TOTPFactorInvalid {
		t.Fatalf("replayed judge = %v, want TOTPFactorInvalid", got)
	}
	// 写后必观察:消费步号已推进到 t1(水位=同 ref 重密封,开封可见)。
	if got := dbActiveRecord(t, w, uid).LastUsedStep; got != totpStepOf(t1) {
		t.Fatalf("watermark = %d, want %d", got, totpStepOf(t1))
	}
	// 回写时刻必须是动词注入的时钟(包纪律:每个动词携带 now;blob 行
	// 的 updated_at 不得取墙钟——naslo-ju8xx②)。
	ref, _ := dbTOTPRefs(t, w, uid)
	if got := w.dbSecretUpdatedAt(ref); got != jsonx.FormatTime(t1.UTC()) {
		t.Fatalf("blob updated_at = %q, want the injected %q", got, jsonx.FormatTime(t1.UTC()))
	}
	// 下一块(t2)的码仍可用(步号推进),水位随之再推进。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, secret, t2), t2); got != TOTPFactorOK {
		t.Fatalf("next-step judge = %v, want TOTPFactorOK", got)
	}
	if got := dbActiveRecord(t, w, uid).LastUsedStep; got != totpStepOf(t2) {
		t.Fatalf("watermark after next step = %d, want %d", got, totpStepOf(t2))
	}
	// 重密封是版本替换:同 ref 只有一行 blob。
	if ref, _ := dbTOTPRefs(t, w, uid); w.dbSecretBlobCount(ref) != 1 {
		t.Fatal("active blob rows != 1 (re-seal must replace)")
	}
}

// TestTOTPDisableFlow:解除语义与确认同构(码验证 + 代次提升 + 双槽
// 清空 + 吊销钩子);无因子解除是状态错。解除码用确认后下一块(t1)。
func TestTOTPDisableFlow(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	revoked := 0
	w.s.SetSessionRevoker(func(string) { revoked++ })
	secret := mustEnrollActive(t, w, uid)
	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)

	if _, err := w.s.DisableTOTP(w.ctx, uid, "000000", t1); err == nil {
		t.Fatal("wrong-code disable succeeded")
	}
	// 弃置轮换(挂起 pending)后用在册因子的当前码解除:双槽全清。
	if _, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow); err != nil {
		t.Fatalf("begin rotation: %v", err)
	}
	epoch, err := w.s.DisableTOTP(w.ctx, uid, totpCodeFor(t, secret, t1), t1)
	if err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}
	if epoch < 3 {
		t.Fatalf("disable epoch = %d, want growth", epoch)
	}
	if revoked < 1 {
		t.Fatal("disable did not fire the revocation hook")
	}
	if active, pending := dbTOTPRefs(t, w, uid); active != "" || pending != "" {
		t.Fatalf("slots after disable: active=%q pending=%q, want both empty", active, pending)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, "", t1); got != TOTPFactorNone {
		t.Fatalf("judge after disable = %v, want TOTPFactorNone", got)
	}
	if _, err := w.s.DisableTOTP(w.ctx, uid, totpCodeFor(t, secret, t1), t1); err == nil {
		t.Fatal("second disable succeeded, want state refusal")
	}
}

// TestTOTPGatesRefusals:前置门槛(无口令凭据、未知主体)与状态拒绝。
func TestTOTPGatesRefusals(t *testing.T) {
	w := newTestWorld(t)
	s := w.s
	p, ok := s.Authenticate(s.AdminToken())
	if !ok {
		t.Fatal("admin token authentication broke")
	}
	// 无本地口令凭据:开始绑定即拒(口令→TOTP 的链序门槛)。
	if _, _, err := s.BeginTOTPEnrollment(w.ctx, p.UID, totpNow); err == nil {
		t.Fatal("begin without password credential succeeded")
	}
	// 未知主体:NOT_FOUND。
	if _, _, err := s.BeginTOTPEnrollment(w.ctx, "usr-does-not-exist", totpNow); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("begin for unknown uid err = %v, want NOT_FOUND", err)
	}
	// 无 pending 确认 / 无 active 解除:状态错。
	if _, err := s.ConfirmTOTPEnrollment(w.ctx, p.UID, "123456", totpNow); err == nil {
		t.Fatal("confirm without pending succeeded")
	}
	if _, err := s.DisableTOTP(w.ctx, p.UID, "123456", totpNow); err == nil {
		t.Fatal("disable without active succeeded")
	}
}

// TestTOTPDBWriteFailureLeavesNoHalfState:DB 写失败不落半态(文件店时代
// 的「持久化失败回滚内存」对应物——内存即库,库没写就是没发生)。注入:
// 关库后 Begin 必败;重开同一库,槽位与代次保持原状。
func TestTOTPDBWriteFailureLeavesNoHalfState(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret := mustEnrollActive(t, w, uid)
	epochBefore := w.dbCredentialEpoch(uid)

	// 注入:关库,DB 半边失效。
	_ = w.db.Close()
	if _, _, err := w.s.BeginTOTPEnrollment(context.Background(), uid, totpNow); err == nil {
		t.Fatal("begin succeeded with a dead control DB")
	}
	if _, err := w.s.ConfirmTOTPEnrollment(context.Background(), uid, "123456", totpNow); err == nil {
		t.Fatal("confirm succeeded with a dead control DB")
	}
	// 重开同一库观察盘上真相:无 pending,在册记录与代次原状。
	db2 := openTestControlDBAtNoMigrate(t, w.dbPath)
	w.db = db2
	if _, pending := dbTOTPRefs(t, w, uid); pending != "" {
		t.Fatalf("pending slot written despite the failed begin: %q", pending)
	}
	if got := dbActiveRecord(t, w, uid); got.Secret != secret {
		t.Fatalf("active record diverged: %+v", got)
	}
	if got := w.dbCredentialEpoch(uid); got != epochBefore {
		t.Fatalf("epoch moved by failed writes: %d -> %d", epochBefore, got)
	}
}

// TestTOTPRotationRowWriteFailureLeavesActiveIntact:轮换确认的半态窗口
// (naslo-pwtn)。totpRef(uid) 与既有 ACTIVE 记录共享确定性 ref,密封是按
// ref 的版本替换——确认路径若把 ACTIVE 重密封与晋升行写拆成两个事务,
// 行写失败时 blob 已是新密钥而行保持旧 epoch:旧 authenticator 全失效、
// 未确认的新因子在『确认失败』应答下已生效、代次未提升。注入仅行写腿
// 失败(identity_credentials UPDATE 一律 ABORT,secret_blobs 写不受影
// 响),断言:按行引用开封得到的仍是旧记录(Secret/LastUsedStep 不变)、
// 行原样(epoch/pending)、旧码照常判定而新码拒绝;注入解除后同一确认
// 原样成功,新因子这才生效。
func TestTOTPRotationRowWriteFailureLeavesActiveIntact(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	oldSecret := mustEnrollActive(t, w, uid)
	oldStep := totpStepOf(totpNow)
	epochBefore := w.dbCredentialEpoch(uid)

	t1 := totpNow.Add(TOTPPeriodSeconds * time.Second)
	t2 := t1.Add(TOTPPeriodSeconds * time.Second)
	newSecret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, t1)
	if err != nil {
		t.Fatalf("begin rotation: %v", err)
	}

	injectCredentialRowWriteFailure(t, w)
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, newSecret, t1), t1); err == nil {
		t.Fatal("confirm succeeded despite the injected credential-row write failure")
	}
	// 按行引用开封:必须仍是旧记录。
	if got := dbActiveRecord(t, w, uid); got.Secret != oldSecret || got.LastUsedStep != oldStep {
		t.Fatalf("active record after failed confirm = secret %q lastUsedStep %d, want the OLD record (secret %q lastUsedStep %d)",
			got.Secret, got.LastUsedStep, oldSecret, oldStep)
	}
	// 行原样:epoch 未动,双槽引用保持。
	if got := w.dbCredentialEpoch(uid); got != epochBefore {
		t.Fatalf("epoch moved by the failed confirm: %d -> %d", epochBefore, got)
	}
	if activeRef, pendingRef := dbTOTPRefs(t, w, uid); activeRef != totpRef(uid) || pendingRef != totpPendingRef(uid) {
		t.Fatalf("slot refs after failed confirm: active=%q pending=%q, want both unchanged",
			activeRef, pendingRef)
	}
	// 判定面:旧码照常 OK、新码拒绝——『确认失败』不得换钥。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, oldSecret, t2), t2); got != TOTPFactorOK {
		t.Fatalf("old factor after failed confirm = %v, want TOTPFactorOK", got)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, newSecret, t2), t2); got != TOTPFactorInvalid {
		t.Fatalf("new factor after failed confirm = %v, want TOTPFactorInvalid", got)
	}

	// 注入解除:同一确认原样成功,新因子这才换进在册槽(确认消费 t2 步,
	// 判定用下一块——确认码自身不可重放)。
	t3 := t2.Add(TOTPPeriodSeconds * time.Second)
	liftCredentialRowWriteFailure(t, w)
	if _, err := w.s.ConfirmTOTPEnrollment(w.ctx, uid, totpCodeFor(t, newSecret, t2), t2); err != nil {
		t.Fatalf("confirm after lifting the injection: %v", err)
	}
	if got := dbActiveRecord(t, w, uid); got.Secret != newSecret {
		t.Fatalf("active record after recovery = %q, want the rotated secret", got.Secret)
	}
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, totpCodeFor(t, newSecret, t3), t3); got != TOTPFactorOK {
		t.Fatalf("rotated factor after recovery = %v, want TOTPFactorOK", got)
	}
}

// 时间戳:canonical 用 jsonx 定宽布局;activeRFC 用 RFC3339 钉
// 外来工具回退接受(parseStoreTime 同一纪律)。
const (
	totpStampCanonical = "2026-10-05T00:00:00.000000000Z"
	totpStampRFC       = "2026-10-05T00:01:00Z"
)

// seedActiveRecord 把任意记录密封进在册槽并接好行引用(开封校验钉的
// 施加动作:绕过域写面,直造存量/损坏形态)。
func seedActiveRecord(t *testing.T, w *testWorld, uid string, rec *totpRecord) {
	t.Helper()
	ref := totpRef(uid)
	if err := sealTOTPRecord(w.ctx, w.db, w.mk, ref, purposeTOTP, rec); err != nil {
		t.Fatalf("seed sealed record: %v", err)
	}
	if err := setActiveTOTPRefFixture(w, uid, ref); err != nil {
		t.Fatalf("seed totp_ref: %v", err)
	}
}

// TestTOTPOpenedRecordRefusals:开封 fail-closed——词汇外算法/参数、
// 短密钥、槽位错位、ACTIVE 无激活时刻、未知 JSON 字段,一律 typed
// CREDENTIAL_INVALID 拒绝;合法记录的 canonical 与 RFC3339 激活时刻都
// 接受。这些形态文件店时代在装载面拒绝,迁库后在开封面拒绝(同形校验)。
func TestTOTPOpenedRecordRefusals(t *testing.T) {
	validSecret := base32NoPadEncode(make([]byte, totpSecretBytes))
	shortSecret := base32NoPadEncode(make([]byte, 8))

	cases := []struct {
		name string
		rec  *totpRecord
		want bool // true = 必须拒绝
	}{
		{"valid canonical stamp", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStateActive, CreatedAt: totpStampCanonical, ActivatedAt: totpStampCanonical}, false},
		{"rfc3339 activation stamp", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStateActive, CreatedAt: totpStampCanonical, ActivatedAt: totpStampRFC}, false},
		{"bad algorithm", &totpRecord{Secret: validSecret, Algorithm: "SHA256", Digits: 6, Period: 30, State: totpStateActive, ActivatedAt: totpStampCanonical}, true},
		{"bad digits", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 8, Period: 30, State: totpStateActive, ActivatedAt: totpStampCanonical}, true},
		{"bad period", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 60, State: totpStateActive, ActivatedAt: totpStampCanonical}, true},
		{"short secret", &totpRecord{Secret: shortSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStateActive, ActivatedAt: totpStampCanonical}, true},
		{"empty secret", &totpRecord{Secret: "", Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStateActive, ActivatedAt: totpStampCanonical}, true},
		{"wrong slot state", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStatePending}, true},
		{"active without stamp", &totpRecord{Secret: validSecret, Algorithm: TOTPAlgorithmSHA1, Digits: 6, Period: 30, State: totpStateActive, CreatedAt: totpStampCanonical}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, uid := setupTOTPPrincipal(t)
			seedActiveRecord(t, w, uid, tc.rec)
			// Disable 走在册槽开封:typed 拒绝面(判定面把错误折叠为
			// Invalid——四值答案没有 error 位,那里已由 TestTOTPJudgeOutcomes
			// 钉住不通过)。
			_, err := w.s.DisableTOTP(w.ctx, uid, "123456", totpNow)
			if tc.want {
				if err == nil {
					t.Fatal("a record outside the frozen TOTP vocabulary was accepted")
				}
				var e *errs.Error
				if !errors.As(err, &e) || e.Code != CodeCredentialInvalid {
					t.Fatalf("refusal err = %v, want typed CREDENTIAL_INVALID", err)
				}
				return
			}
			if err != nil && !errs.Is(err, errs.CodeUnauthorized) {
				// 合法记录开封必须成功;此处的 UNAUTHORIZED 是「码不对」——
				// 恰恰证明开封过了。
				t.Fatalf("valid record refused at open: %v", err)
			}
		})
	}
}

// TestTOTPUnknownFieldRecordRefused:开封的严格解码(DisallowUnknownFields
// 同形纪律)——未知字段的记录拒绝(与文件店装载纪律一致)。
func TestTOTPUnknownFieldRecordRefused(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	// 直落一个带未知字段的 blob 并接上引用。
	ref := totpRef(uid)
	blob := []byte(`{"secret":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","algorithm":"SHA1","digits":6,"period":30,"state":"ACTIVE","createdAt":"` + totpStampCanonical + `","activatedAt":"` + totpStampCanonical + `","futureField":1}`)
	if _, err := identity.SealSecret(w.ctx, w.db, w.mk, ref, purposeTOTP, blob); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := setActiveTOTPRefFixture(w, uid, ref); err != nil {
		t.Fatalf("seed ref: %v", err)
	}
	if _, err := w.s.DisableTOTP(w.ctx, uid, "123456", totpNow); !errs.Is(err, CodeCredentialInvalid) {
		t.Fatalf("unknown-field record err = %v, want typed CREDENTIAL_INVALID", err)
	}
}

func setActiveTOTPRefFixture(w *testWorld, uid, ref string) error {
	return w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(w.ctx,
			`UPDATE identity_credentials SET totp_ref = ? WHERE principal_uid = ?`, ref, uid)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("test fixture set active TOTP reference affected %d rows", n)
		}
		return nil
	})
}

// base32NoPadEncode 是测试密钥材料的铸形(与生产 base32 无填充同形)。
func base32NoPadEncode(raw []byte) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
}

// TestTOTPCredentialEpochCASConflict(naslo-mh2j 修前红):同一主体两个凭据
// 变更并发,顺序模拟「两事务外读到同 prev」——操作 A(口令重置,真实动词)
// 先提交(prev → prev+1),操作 B(TOTP 槽位写半)携带 A 之前的决策视图。
// 改前:AuthPromoteTOTP/AuthClearTOTP 的 UPDATE 无期望值护栏,B 静默把代次
// 写回 prev+1,两次变更坍缩为一次代次提升;改后:CAS 命中 0 行,typed 版本
// 冲突上抛,B 整支回滚(一胜一 typed 冲突)。
func TestTOTPCredentialEpochCASConflict(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)

	t.Run("confirm enrollment carries a stale view", func(t *testing.T) {
		secret, _, err := w.s.BeginTOTPEnrollment(w.ctx, uid, totpNow)
		if err != nil {
			t.Fatalf("BeginTOTPEnrollment: %v", err)
		}
		row, ok, err := readCredentialRow(w.ctx, w.db, uid)
		if err != nil || !ok {
			t.Fatalf("read credential row: ok=%v err=%v", ok, err)
		}
		prev := row.Epoch
		// 操作 A:并发的口令重置先赢(prev → prev+1)。
		w.seedCredential(uid, testPassword, totpNow)
		if got := w.dbCredentialEpoch(uid); got != prev+1 {
			t.Fatalf("competing credential change did not land: epoch = %d, want %d", got, prev+1)
		}
		// 操作 B:携带决策时视图的晋升写半(ConfirmTOTPEnrollment 的槽位
		// 翻转腿;期望值是 A 提交前读到的 prev)。
		_, err = promoteTOTP(w.ctx, w.db, w.mk, uid, prev, totpRef(uid), totpNow.Add(time.Second), &totpRecord{
			Secret:      secret,
			Algorithm:   TOTPAlgorithmSHA1,
			Digits:      TOTPDigits,
			Period:      TOTPPeriodSeconds,
			State:       totpStateActive,
			CreatedAt:   jsonx.FormatTime(totpNow),
			ActivatedAt: jsonx.FormatTime(totpNow.Add(time.Second)),
		})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("stale-view TOTP promotion err = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		// B 整支回滚:代次停在 A 的 prev+1,槽位不动(pending 仍在、active 仍空)。
		if got := w.dbCredentialEpoch(uid); got != prev+1 {
			t.Fatalf("epoch after refused write = %d, want %d (no collapse, no regression)", got, prev+1)
		}
		active, pending := dbTOTPRefs(t, w, uid)
		if active != "" || pending == "" {
			t.Fatalf("refused promotion must roll back the slot flip: active=%q pending=%q", active, pending)
		}
	})

	t.Run("disable carries a stale view", func(t *testing.T) {
		secret := mustEnrollActive(t, w, uid)
		_ = secret
		prev := w.dbCredentialEpoch(uid)
		w.seedCredential(uid, testPassword, totpNow)
		if got := w.dbCredentialEpoch(uid); got != prev+1 {
			t.Fatalf("competing credential change did not land: epoch = %d, want %d", got, prev+1)
		}
		// 操作 B:携带决策时视图的解绑写半(DisableTOTP 的槽位清空腿;
		// 期望值是 A 提交前读到的 prev)。
		if _, err := clearTOTP(w.ctx, w.db, uid, prev, totpNow); !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("stale-view TOTP removal err = %v, want RESOURCE_VERSION_CONFLICT", err)
		}
		if got := w.dbCredentialEpoch(uid); got != prev+1 {
			t.Fatalf("epoch after refused write = %d, want %d (no collapse, no regression)", got, prev+1)
		}
		active, _ := dbTOTPRefs(t, w, uid)
		if active == "" {
			t.Fatal("refused removal must roll back the slot clear")
		}
	})
}

// TestTOTPConcurrentSameCodeConsumedOnce — naslo-si38s 钉测:同一验证码的
// 并发判定恰一次 OK(RFC 6238 §5.2「同一 OTP 不得接受第二次成功验证」
// 含并发形态)。修前:两个判定都读到消费前快照水位,推进事务只复核
// 密钥一致性——先行者提交后后来者重读记录同密钥,同一水位重写一遍,
// 双双 OK 并各自签发会话。修后:推进事务内复核 LastUsedStep >= step,
// 并发同码折为 superseded,后来者按已消费拒。
func TestTOTPConcurrentSameCodeConsumedOnce(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret := mustEnrollActive(t, w, uid)
	// 确认激活已消费当前步的水位;竞测用下一时间步的码(未被消费)。
	raceAt := totpNow.Add(TOTPPeriodSeconds * time.Second)
	code := totpCodeFor(t, secret, raceAt)

	const racers = 8
	start := make(chan struct{})
	results := make(chan TOTPLoginFactor, racers)
	for i := 0; i < racers; i++ {
		go func() {
			<-start
			results <- w.s.JudgeTOTPLogin(w.ctx, uid, code, raceAt)
		}()
	}
	close(start)
	ok, invalid := 0, 0
	for i := 0; i < racers; i++ {
		switch <-results {
		case TOTPFactorOK:
			ok++
		case TOTPFactorInvalid:
			invalid++
		default:
			t.Fatal("unexpected factor verdict for a valid code")
		}
	}
	if ok != 1 || invalid != racers-1 {
		t.Fatalf("concurrent same-code verdicts = %d OK / %d invalid, want exactly 1 OK (naslo-si38s)", ok, invalid)
	}
}

// TestTOTPWatermarkSameStepAdvanceRefused — naslo-si38s 确定性腿:同一
// step 的第二次水位推进必须折为已消费(返回 false)——并发同码的两次
// 判定都读到消费前快照,推进事务经 BEGIN IMMEDIATE 串行化后,后来者
// 在新鲜水位上重放同一步。修前:守卫只复核密钥一致性,同 step 重写
// 恒过(双 OK);修后:LastUsedStep >= step 折 superseded。
func TestTOTPWatermarkSameStepAdvanceRefused(t *testing.T) {
	w, uid := setupTOTPPrincipal(t)
	secret := mustEnrollActive(t, w, uid)
	raceAt := totpNow.Add(TOTPPeriodSeconds * time.Second)
	code := totpCodeFor(t, secret, raceAt)

	// 第一次:合法消费,水位推进,判定 OK。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, code, raceAt); got != TOTPFactorOK {
		t.Fatalf("first consumption = %v, want OK", got)
	}
	row, ok, err := readCredentialRow(w.ctx, w.db, uid)
	if err != nil || !ok || row.TOTPRef == "" {
		t.Fatalf("credential row unreadable: %v %v", ok, err)
	}
	// 并发同码的后来者形状:判定面持有消费前快照(step 仍按快照有效),
	// 推进在先行者提交后的新鲜水位上重放——必须被拒。
	if w.s.advanceTOTPWatermark(w.ctx, uid, row.TOTPRef, secret, raceAt.Unix()/TOTPPeriodSeconds, raceAt) {
		t.Fatal("a second advance of the same step must be refused as consumed (naslo-si38s)")
	}
	// 拒绝不得污染水位:先行者的消费仍然成立,同码串行重放照旧拒绝。
	if got := w.s.JudgeTOTPLogin(w.ctx, uid, code, raceAt); got != TOTPFactorInvalid {
		t.Fatalf("post-race serial replay = %v, want invalid", got)
	}
}
