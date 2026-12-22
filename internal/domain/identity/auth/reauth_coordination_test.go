package auth

// reauth_coordination_test.go — 协调验票面的两个域腿钉测(naslo-xhaq):
//   - GetReauthTicket:台账行的读腿(协调验票按行自验证——行内持久会话哈
//     希是意图摘要重算的钥料;行缺席是决定性答案;损坏时间戳 typed 拒绝,
//     不折成零值);
//   - SessionAliveForPrincipal:属主绑定的活会话判定(协调腿替代 nasd 面
//     的「解析呈现 cookie」——行缺失/REVOKED/过期/属主不符都答 false;
//     只读,不推进 idle 窗)。

import (
	"context"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

func TestGetReauthTicketReturnsTheDurableRow(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "c")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatalf("create: %v", err)
	}
	row, found, err := store.GetReauthTicket(context.Background(), ticket.TokenHash)
	if err != nil || !found {
		t.Fatalf("read = %+v found=%v err=%v, want the stored row", row, found, err)
	}
	if row.SessionTokenHash != ticket.SessionTokenHash || row.Operation != ticket.Operation ||
		row.Target != ticket.Target || row.IntentDigest != ticket.IntentDigest ||
		row.PrincipalUID != ticket.PrincipalUID || !row.CreatedAt.Equal(now) || !row.ExpiresAt.Equal(ticket.ExpiresAt) {
		t.Fatalf("row = %+v, want the stored binding field-for-field", row)
	}
	if _, found, err := store.GetReauthTicket(context.Background(), strings.Repeat("f", 64)); found || err != nil {
		t.Fatalf("absent row read: found=%v err=%v, want (false, nil)", found, err)
	}
	if _, _, err := store.GetReauthTicket(context.Background(), "not-a-hash"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("malformed hash read = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestSessionAliveForPrincipalBindsOwnerAndLifetime(t *testing.T) {
	_, ss, uid := newSessionFixture(t)
	t0 := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	raw, sess, err := ss.Issue(context.Background(), uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	ctx := context.Background()
	alive, err := ss.SessionAliveForPrincipal(ctx, sess.TokenHash, uid, t0.Add(time.Minute))
	if err != nil || !alive {
		t.Fatalf("live own session = (%v,%v), want (true,nil)", alive, err)
	}
	// 属主不符:票会话属于别人时,即使会话活着也不是 actor 的活会话。
	alive, err = ss.SessionAliveForPrincipal(ctx, sess.TokenHash, "usr-other", t0.Add(time.Minute))
	if err != nil || alive {
		t.Fatalf("foreign principal = (%v,%v), want (false,nil)", alive, err)
	}
	// 空输入不进存储。
	if alive, err := ss.SessionAliveForPrincipal(ctx, "", uid, t0); alive || err != nil {
		t.Fatalf("empty hash = (%v,%v), want (false,nil)", alive, err)
	}
	// 过期(idle 窗之后)判死;撤销后判死。
	if alive, err := ss.SessionAliveForPrincipal(ctx, sess.TokenHash, uid, t0.Add(SessionIdleTTL+time.Minute)); err != nil || alive {
		t.Fatalf("idle-expired session = (%v,%v), want (false,nil)", alive, err)
	}
	if _, err := ss.Revoke(ctx, raw); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if alive, err := ss.SessionAliveForPrincipal(ctx, sess.TokenHash, uid, t0.Add(time.Minute)); err != nil || alive {
		t.Fatalf("revoked session = (%v,%v), want (false,nil)", alive, err)
	}
	// 只读:判定不推进 idle 窗(活会话判定后,原 idle 截止不变)。
	row, ok, err := readSessionRow(ctx, ss.db, sess.TokenHash)
	if err != nil || !ok {
		t.Fatalf("read session row: ok=%v err=%v", ok, err)
	}
	if row.IdleExpiresAt != jsonx.FormatTime(t0.Add(SessionIdleTTL)) {
		t.Fatalf("idle window moved under a liveness probe: %s", row.IdleExpiresAt)
	}
}
