package api

// reauth_coordination_test.go — 协调验票族(naslo-xhaq)的钉测:split 形态
// 的步升票经协调请求体回 Core 对账,呈现方是服务令牌对端进程(无会话
// 凭据)。钉:
//   - 行自验证:ReserveCoordinatedReauth 以行内持久会话哈希重算意图摘要,
//     六字段 ACTIVE→RESERVED 与 nasd 面同款(拒绝分支逐条钉);
//   - 会话腿:票会话必须 ACTIVE 且属主 = 协调 actor(活会话判定缝注入);
//   - 一次性:RESERVED 后重放 typed 拒绝;
//   - 结算族:成功 CONSUMED;可证无效应的 typed 拒绝 CONSUMED;其余 UNCERTAIN
//     留观;
//   - 能力位缺席(CoordinationSessions nil)typed 拒绝,不放行。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// coordinationLivenessFake 是 ReauthSessionLiveness 的测试替身:键 =
// 会话哈希 + 0x00 + 主体 uid。
type coordinationLivenessFake struct {
	alive map[string]bool
	err   error
}

func (f *coordinationLivenessFake) ReauthSessionAlive(_ context.Context, sessionTokenHash, principalUID string, _ time.Time) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.alive[sessionTokenHash+"\x00"+principalUID], nil
}

func (f *coordinationLivenessFake) grant(sessionHash, uid string) {
	f.alive[sessionHash+"\x00"+uid] = true
}

func newCoordinationServiceForTest(t *testing.T, ledger ReauthTicketLedger, liveness ReauthSessionLiveness) *ReauthService {
	t.Helper()
	svc, err := NewReauthService(ReauthDeps{
		Ledger: ledger, Sessions: fakeTOTPSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Passwords: fakeCreds{}, Factors: fakeFactorJudge{answer: func(string, string) LoginFactor { return FactorNone }},
		Limiter: &countingLimiter{}, TokenHash: reauthTestHash,
		CoordinationSessions: liveness,
		Now:                  func() time.Time { return reauthTestNow },
	})
	if err != nil {
		t.Fatalf("NewReauthService: %v", err)
	}
	return svc
}

// mintCoordinationTicket 直接向台账落一行 ACTIVE 票(绕过签发面——协调
// 验票的输入就是这一行;摘要按签发同款函数计算)。票值 = 64 位小写十六
// 进制(与取票面词形同形),测试内不打印原值。
func mintCoordinationTicket(t *testing.T, ledger *reauthTestLedger, sessionHash, uid, operation, target string, intent []byte) string {
	t.Helper()
	digest, err := reauthIntentDigest(sessionHash, uid, operation, target, intent)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	coordinationTicketSeq++
	ticket := fmt.Sprintf("%064x", coordinationTicketSeq)
	err = ledger.CreateReauthTicket(context.Background(), ReauthTicketRecord{
		TicketHash: reauthTestHash(ticket), PrincipalUID: uid,
		SessionTokenHash: sessionHash, Operation: operation,
		Target: target, IntentDigest: digest,
		CreatedAt: reauthTestNow, ExpiresAt: reauthTestNow.Add(ReauthTicketTTL),
	})
	if err != nil {
		t.Fatalf("CreateReauthTicket: %v", err)
	}
	return ticket
}

var coordinationTicketSeq = 0

func TestReserveCoordinatedReauthVerifiesTheDurableRowWithoutSessionCredential(t *testing.T) {
	sessionHash := reauthTestHash("raw-session-token")
	const actorUID = "usr-1"
	intent := []byte(`{"name":"alice","role":"USER"}`)

	ledger := newReauthTestLedger()
	liveness := &coordinationLivenessFake{alive: map[string]bool{}}
	liveness.grant(sessionHash, actorUID)
	svc := newCoordinationServiceForTest(t, ledger, liveness)

	ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
	reservation, err := svc.ReserveCoordinatedReauth(context.Background(), actorUID, ticket,
		ReauthOpIdentityAccountImport, "alice", intent)
	if err != nil {
		t.Fatalf("exact coordination reservation = %v", err)
	}
	if reservation.TicketHash != reauthTestHash(ticket) {
		t.Fatalf("reservation handle = %q, want the ticket hash", reservation.TicketHash)
	}
	if row, ok := ledger.row(reauthTestHash(ticket)); !ok || row.state != "RESERVED" {
		t.Fatalf("row state = %+v, want RESERVED", row)
	}
	// 一次性:已预订的票重放 typed 拒绝(不消耗第二次)。
	if _, err := svc.ReserveCoordinatedReauth(context.Background(), actorUID, ticket,
		ReauthOpIdentityAccountImport, "alice", intent); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("replay reservation = %v, want OPERATION_UNCERTAIN", err)
	}
}

func TestReserveCoordinatedReauthRefusesEveryMismatchBranch(t *testing.T) {
	sessionHash := reauthTestHash("raw-session-token")
	const actorUID = "usr-1"
	intent := []byte(`{"name":"alice","role":"USER"}`)
	ctx := context.Background()

	newEnv := func(t *testing.T) (*reauthTestLedger, *coordinationLivenessFake, *ReauthService) {
		t.Helper()
		ledger := newReauthTestLedger()
		liveness := &coordinationLivenessFake{alive: map[string]bool{}}
		liveness.grant(sessionHash, actorUID)
		return ledger, liveness, newCoordinationServiceForTest(t, ledger, liveness)
	}

	t.Run("missing ticket shape answers the nasd word", func(t *testing.T) {
		_, _, svc := newEnv(t)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, "not-a-ticket",
			ReauthOpIdentityAccountImport, "alice", intent)
		if !errs.Is(err, errs.CodePreconditionRequired) ||
			!strings.Contains(err.Error(), "a fresh operation-bound authorization is required") {
			t.Fatalf("bad shape = %v, want PRECONDITION_REQUIRED (nasd word)", err)
		}
	})
	t.Run("unknown ticket answers the ledger word", func(t *testing.T) {
		_, _, svc := newEnv(t)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, fmt.Sprintf("%064x", 999),
			ReauthOpIdentityAccountImport, "alice", intent)
		if !errs.Is(err, errs.CodeUnauthorized) ||
			!strings.Contains(err.Error(), "invalid or expired reauth authorization") {
			t.Fatalf("unknown ticket = %v, want UNAUTHORIZED (nasd ledger word)", err)
		}
	})
	t.Run("dead session refuses", func(t *testing.T) {
		ledger, liveness, svc := newEnv(t)
		delete(liveness.alive, sessionHash+"\x00"+actorUID) // 会话被销/过期
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", intent)
		if !errs.Is(err, errs.CodeUnauthorized) ||
			!strings.Contains(err.Error(), "session is no longer active") {
			t.Fatalf("dead session = %v, want UNAUTHORIZED (session leg)", err)
		}
	})
	t.Run("wrong actor refuses", func(t *testing.T) {
		ledger, liveness, svc := newEnv(t)
		liveness.grant(sessionHash, "usr-2") // 票会话属主是 usr-2,协调请求声称 usr-1
		ticket := mintCoordinationTicket(t, ledger, sessionHash, "usr-2", ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", intent)
		if !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("wrong actor = %v, want UNAUTHORIZED (binding leg)", err)
		}
	})
	t.Run("session read failure is a typed refusal, never a liveness verdict", func(t *testing.T) {
		ledger := newReauthTestLedger()
		liveness := &coordinationLivenessFake{alive: map[string]bool{},
			err: errs.E(errs.CodeInternal, "test: session ledger unreadable")}
		svc := newCoordinationServiceForTest(t, ledger, liveness)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", intent)
		if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("session read failure = %v, want typed INTERNAL", err)
		}
	})
	t.Run("intent mismatch refuses", func(t *testing.T) {
		ledger, _, svc := newEnv(t)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", []byte(`{"name":"alice","role":"ADMIN"}`))
		if !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("intent mismatch = %v, want UNAUTHORIZED (digest leg)", err)
		}
	})
	t.Run("operation mismatch refuses", func(t *testing.T) {
		ledger, _, svc := newEnv(t)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountCreate, "alice", intent)
		if !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("operation mismatch = %v, want UNAUTHORIZED", err)
		}
	})
	t.Run("malformed intent refuses with the nasd word", func(t *testing.T) {
		ledger, _, svc := newEnv(t)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		_, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", []byte(`not json`))
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("malformed intent = %v, want SCHEMA_INVALID", err)
		}
	})
	t.Run("absent liveness capability refuses, never passes", func(t *testing.T) {
		ledger := newReauthTestLedger()
		svc := newCoordinationServiceForTest(t, ledger, nil)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		if _, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", intent); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("absent liveness = %v, want typed INTERNAL", err)
		}
	})
}

func TestCoordinatedSettlementConsumesOrHoldsPerOutcome(t *testing.T) {
	sessionHash := reauthTestHash("raw-session-token")
	const actorUID = "usr-1"
	intent := []byte(`{"name":"alice"}`)
	ctx := context.Background()

	settle := func(t *testing.T, settleErr error) string {
		t.Helper()
		ledger := newReauthTestLedger()
		liveness := &coordinationLivenessFake{alive: map[string]bool{}}
		liveness.grant(sessionHash, actorUID)
		svc := newCoordinationServiceForTest(t, ledger, liveness)
		ticket := mintCoordinationTicket(t, ledger, sessionHash, actorUID, ReauthOpIdentityAccountImport, "alice", intent)
		reservation, err := svc.ReserveCoordinatedReauth(ctx, actorUID, ticket,
			ReauthOpIdentityAccountImport, "alice", intent)
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if settleErr != nil {
			if err := svc.SettleCoordinatedError(ctx, reservation, settleErr); err != nil {
				t.Fatalf("SettleCoordinatedError relayed an error: %v", err)
			}
		} else {
			if err := svc.SettleCoordinatedSuccess(ctx, reservation); err != nil {
				t.Fatalf("SettleCoordinatedSuccess: %v", err)
			}
		}
		row, _ := ledger.row(reauthTestHash(ticket))
		return row.state
	}

	if state := settle(t, nil); state != "CONSUMED" {
		t.Fatalf("success settlement state = %q, want CONSUMED", state)
	}
	// typed 可证无效应拒绝(域 NOT_FOUND/UNSUPPORTED/ALREADY_EXISTS 族):
	// 拒绝消费票——nasd writeSensitiveMutationError 同款。
	if state := settle(t, errs.E(errs.CodeNotFound, "identity: host user absent")); state != "CONSUMED" {
		t.Fatalf("proven-no-effect settlement state = %q, want CONSUMED", state)
	}
	// 其余失败(存储/未知/INTERNAL):UNCERTAIN 留观,observe-before-retry。
	if state := settle(t, errs.E(errs.CodeInternal, "identity: observation unavailable")); state != "UNCERTAIN" {
		t.Fatalf("unproven settlement state = %q, want UNCERTAIN", state)
	}
}
