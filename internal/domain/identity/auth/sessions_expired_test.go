package auth

// sessions_expired_test.go — ExpiredSessionHashes 的域钉测(naslo-hy2a:
// 装配侧到期清扫的数据源)。钉四件事:
//   - 判定边界与 Resolve 同式:now ≥ 截止(idle 或 absolute)即过期,
//     now < 截止不出现;恰在截止点 = 过期(Resolve 的 !now.Before 同式);
//   - 只取 ACTIVE 行:REVOKED 即使时间已过也不出现(死行不拆流);
//   - 只读:查询前后行状态不变(EXPIRED 的持久化仍归 Resolve 惰性路径);
//   - 返回的是持久化 token 哈希(OnRevoke/注册表同词,非原始 token)。
//
// SessionAlive(naslo-g9yb,SSE 流会话存续复验的权威面)同文件钉:
//   - 判定边界与 Resolve 同式(恰在截止点 = 不再存活),死亡形全拒绝
//     (行缺失/REVOKED/EXPIRED/过任一截止);
//   - 只读:不推进滑动 idle 窗(复验不是续命),不标终态(惰性路径归
//     Resolve)——查询后行照旧 ACTIVE、idle 截止原样。

import (
	"context"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

func TestExpiredSessionHashesBoundaryAndStates(t *testing.T) {
	_, ss, uid := newSessionFixture(t)
	ctx := context.Background()

	// alpha:在 t0 签发,absolute 截止 = t0+12h,idle 截止 = t0+30m。
	rawAlpha, sessAlpha, err := ss.Issue(ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue alpha: %v", err)
	}
	// beta:在 t0+20m 签发,idle 截止 = t0+50m。
	rawBeta, _, err := ss.Issue(ctx, uid, 1, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("Issue beta: %v", err)
	}
	alphaHash := TokenHashHex(rawAlpha)

	// 截止前:两个都不出现。
	got, err := ss.ExpiredSessionHashes(ctx, t0.Add(29*time.Minute))
	if err != nil {
		t.Fatalf("ExpiredSessionHashes pre-expiry: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("pre-expiry returned %v, want empty", got)
	}

	// t0+30m 恰在 alpha 的 idle 截止点:alpha 出现(与 Resolve 的
	// !now.Before 同式),beta 未到。
	got, err = ss.ExpiredSessionHashes(ctx, t0.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("ExpiredSessionHashes at boundary: %v", err)
	}
	if len(got) != 1 || got[0] != alphaHash {
		t.Fatalf("at boundary returned %v, want [alphaHash]", got)
	}

	// 撤销 alpha 后:REVOKED 行即使时间已过也不出现(死行不拆流)。
	if _, err := ss.Revoke(ctx, rawAlpha); err != nil {
		t.Fatalf("Revoke alpha: %v", err)
	}
	got, err = ss.ExpiredSessionHashes(ctx, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("ExpiredSessionHashes after revoke: %v", err)
	}
	for _, h := range got {
		if h == alphaHash {
			t.Fatalf("revoked session returned as expired: %v", got)
		}
	}

	// 绝对寿命边界:beta 在 t0+20m+12h 恰到 absolute 截止,出现。
	betaHash := TokenHashHex(rawBeta)
	got, err = ss.ExpiredSessionHashes(ctx, t0.Add(20*time.Minute).Add(12*time.Hour))
	if err != nil {
		t.Fatalf("ExpiredSessionHashes absolute boundary: %v", err)
	}
	if len(got) != 1 || got[0] != betaHash {
		t.Fatalf("absolute boundary returned %v, want [betaHash]", got)
	}

	// 只读:查询后 beta 行仍 ACTIVE(EXPIRED 的持久化归 Resolve 惰性路径),
	// 且 Resolve 仍能凭原始 token 走到惰性标记。
	rec, ok, err := readSessionRow(ctx, ss.db, betaHash)
	if err != nil || !ok {
		t.Fatalf("read beta row: ok=%v err=%v", ok, err)
	}
	if rec.State != sessionStateActive {
		t.Fatalf("beta state = %s after read-only sweep query, want ACTIVE", rec.State)
	}
	if _, err := ss.Resolve(ctx, rawBeta, t0.Add(20*time.Minute).Add(12*time.Hour).Add(time.Second)); err == nil {
		t.Fatal("Resolve accepted an expired session; lifetime gate broken")
	}

	// 哈希形态:64 hex 持久化词(注册表/OnRevoke 同词,非原始 token)。
	if len(alphaHash) != 64 || alphaHash == rawAlpha {
		t.Fatalf("expired hash is not the persisted token-hash form: %q", alphaHash)
	}
	_ = sessAlpha
}

// TestSessionAliveBoundaryStatesAndReadOnly 钉 SSE 会话存续复验的权威面
// (naslo-g9yb):死亡形全 false、存活形 true、复验只读(不滑 idle 窗、
// 不标终态——流探针不得成为续命源,惰性终态归 Resolve)。
func TestSessionAliveBoundaryStatesAndReadOnly(t *testing.T) {
	_, ss, uid := newSessionFixture(t)
	ctx := context.Background()

	// alpha:t0 签发(idle 截止 t0+30m,absolute 截止 t0+12h)。
	rawAlpha, _, err := ss.Issue(ctx, uid, 1, t0)
	if err != nil {
		t.Fatalf("Issue alpha: %v", err)
	}
	// beta:t0+20m 签发(idle 截止 t0+50m)。
	rawBeta, _, err := ss.Issue(ctx, uid, 1, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("Issue beta: %v", err)
	}
	alphaHash, betaHash := TokenHashHex(rawAlpha), TokenHashHex(rawBeta)

	// 空哈希与未知哈希:决定性不存活(无会话可骑)。
	if alive, err := ss.SessionAlive(ctx, "", t0); err != nil || alive {
		t.Fatalf("SessionAlive(empty) = %v %v, want false nil", alive, err)
	}
	if alive, err := ss.SessionAlive(ctx, strings.Repeat("a", 64), t0); err != nil || alive {
		t.Fatalf("SessionAlive(unknown) = %v %v, want false nil", alive, err)
	}

	// 截止前:存活;恰在 idle 截止点:不再存活(!now.Before 同式)。
	if alive, err := ss.SessionAlive(ctx, alphaHash, t0.Add(29*time.Minute)); err != nil || !alive {
		t.Fatalf("SessionAlive pre-expiry = %v %v, want true nil", alive, err)
	}
	if alive, err := ss.SessionAlive(ctx, alphaHash, t0.Add(30*time.Minute)); err != nil || alive {
		t.Fatalf("SessionAlive at idle boundary = %v %v, want false nil", alive, err)
	}
	// 绝对寿命边界同式:beta 恰到 absolute 截止 = 不再存活。
	if alive, err := ss.SessionAlive(ctx, betaHash, t0.Add(20*time.Minute).Add(12*time.Hour)); err != nil || alive {
		t.Fatalf("SessionAlive at absolute boundary = %v %v, want false nil", alive, err)
	}

	// 只读:存活判定不推进 alpha 的滑动 idle 窗(alpha 已过 idle 截止,
	// SessionAlive 不像 Resolve 会滑窗续命——行照旧 ACTIVE 且截止原样),
	// 也不标终态(EXPIRED 持久化归 Resolve 惰性路径)。
	if _, err := ss.SessionAlive(ctx, alphaHash, t0.Add(31*time.Minute)); err != nil {
		t.Fatalf("SessionAlive read-only leg: %v", err)
	}
	rec, ok, err := readSessionRow(ctx, ss.db, alphaHash)
	if err != nil || !ok {
		t.Fatalf("read alpha row: ok=%v err=%v", ok, err)
	}
	if rec.State != sessionStateActive || rec.IdleExpiresAt != jsonx.FormatTime(t0.Add(SessionIdleTTL)) {
		t.Fatalf("alpha row mutated by the probe: state=%s idle=%s (want ACTIVE, original deadline)", rec.State, rec.IdleExpiresAt)
	}

	// REVOKED 死亡形:撤销后即时点也不存活(拆流权威面与撤销腿同词)。
	if _, err := ss.Revoke(ctx, rawBeta); err != nil {
		t.Fatalf("Revoke beta: %v", err)
	}
	if alive, err := ss.SessionAlive(ctx, betaHash, t0.Add(21*time.Minute)); err != nil || alive {
		t.Fatalf("SessionAlive(revoked) = %v %v, want false nil", alive, err)
	}
}
