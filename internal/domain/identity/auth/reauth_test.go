package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

func TestReauthTicketReserveReplayAndPersistence(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "a")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatalf("create: %v", err)
	}
	binding := reauthTestBinding(ticket)
	if err := store.ReserveReauthTicket(context.Background(), binding, now.Add(time.Second)); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := store.ReserveReauthTicket(context.Background(), binding, now.Add(2*time.Second)); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("replay reserve = %v, want OPERATION_UNCERTAIN", err)
	}
	otherIntent := binding
	otherIntent.TokenHash = strings.Repeat("b", 64)
	otherIntent.IntentDigest = strings.Repeat("d", 64)
	if err := store.CreateReauthTicket(context.Background(), ReauthTicket{
		TokenHash: otherIntent.TokenHash, PrincipalUID: otherIntent.PrincipalUID,
		SessionTokenHash: otherIntent.SessionTokenHash, Operation: otherIntent.Operation,
		Target: otherIntent.Target, IntentDigest: otherIntent.IntentDigest,
		CreatedAt: now, ExpiresAt: now.Add(ReauthTicketTTL),
	}); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create while same target is reserved = %v, want OPERATION_UNCERTAIN", err)
	}
	stillRunning := ticket
	stillRunning.TokenHash = strings.Repeat("6", 64)
	stillRunning.CreatedAt = now.Add(2 * time.Second)
	stillRunning.ExpiresAt = stillRunning.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), stillRunning); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create same intent while operation is still reserved = %v, want OPERATION_UNCERTAIN", err)
	}
	if err := store.MarkReauthTicketUncertain(context.Background(), ticket.TokenHash); err != nil {
		t.Fatalf("mark returned uncertain result: %v", err)
	}
	newSession := ticket
	newSession.TokenHash = strings.Repeat("4", 64)
	newSession.SessionTokenHash = strings.Repeat("5", 64)
	newSession.CreatedAt = now.Add(3 * time.Second)
	newSession.ExpiresAt = newSession.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), newSession); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create same intent from a different session = %v, want OPERATION_UNCERTAIN", err)
	}

	// A fresh reauthentication for the exact same session and intent is the
	// retry path after the caller has re-observed the target. It consumes the
	// old uncertain reservation before issuing the replacement ticket.
	retry := ticket
	retry.TokenHash = strings.Repeat("3", 64)
	retry.CreatedAt = now.Add(4 * time.Second)
	retry.ExpiresAt = retry.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), retry); err != nil {
		t.Fatalf("create same-intent retry after observation: %v", err)
	}
	oldRow, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil || oldRow.State != reauthConsumed {
		t.Fatalf("prior reservation state = %q, err=%v; want CONSUMED", oldRow.State, err)
	}
	retryRow, err := readReauthTicket(context.Background(), db, retry.TokenHash)
	if err != nil || retryRow.State != reauthActive {
		t.Fatalf("retry ticket state = %q, err=%v; want ACTIVE", retryRow.State, err)
	}
	if err := store.ReserveReauthTicket(context.Background(), binding, now.Add(4*time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("reserve consumed ticket = %v, want UNAUTHORIZED", err)
	}
	if err := store.ReserveReauthTicket(context.Background(), reauthTestBinding(retry), now.Add(5*time.Second)); err != nil {
		t.Fatalf("reserve retry ticket: %v", err)
	}
	if err := store.CompleteReauthTicket(context.Background(), retry.TokenHash); err != nil {
		t.Fatalf("complete retry ticket: %v", err)
	}

	// A newly opened store over the same control DB sees the consumed state;
	// process restart cannot revive a ticket or forget an uncertain reservation.
	row, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil || row.State != reauthConsumed {
		t.Fatalf("stored state = %q, err=%v, want CONSUMED", row.State, err)
	}
}

func TestReauthTicketBindingMismatchAndExpiry(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "c")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatal(err)
	}
	wrong := reauthTestBinding(ticket)
	wrong.Operation = "identity.account.state"
	if err := store.ReserveReauthTicket(context.Background(), wrong, now.Add(time.Second)); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("wrong operation = %v, want UNAUTHORIZED", err)
	}
	if err := store.ReserveReauthTicket(context.Background(), reauthTestBinding(ticket), ticket.ExpiresAt); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("expired ticket = %v, want UNAUTHORIZED", err)
	}
	row, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil || row.State != reauthActive {
		t.Fatalf("failed binding changed stored state to %q, err=%v; want ACTIVE", row.State, err)
	}
}

func TestUncertainReauthReservationSurvivesExpiryPruning(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "7")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveReauthTicket(context.Background(), reauthTestBinding(ticket), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkReauthTicketUncertain(context.Background(), ticket.TokenHash); err != nil {
		t.Fatal(err)
	}

	other := reauthTestTicket(now.Add(ReauthTicketTTL+time.Second), "8")
	other.Target = "usr-other"
	other.ExpiresAt = other.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), other); err != nil {
		t.Fatalf("create after old ticket expiry: %v", err)
	}
	row, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil || row.State != reauthUncertain {
		t.Fatalf("uncertain reservation after prune = %q, err=%v; want UNCERTAIN", row.State, err)
	}
}

func TestCreateReauthTicketEnforcesFiveMinuteExpiryAndReadBack(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "e")
	ticket.ExpiresAt = now.Add(ReauthTicketTTL + time.Nanosecond)
	if err := store.CreateReauthTicket(context.Background(), ticket); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("overlong expiry = %v, want SCHEMA_INVALID", err)
	}
	ticket = reauthTestTicket(now, "f")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatalf("valid expiry = %v", err)
	}
	row, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil {
		t.Fatal(err)
	}
	if row.TokenHash != ticket.TokenHash || row.SessionTokenHash != ticket.SessionTokenHash ||
		row.IntentDigest != ticket.IntentDigest || row.State != reauthActive ||
		row.CreatedAt != jsonx.FormatTime(ticket.CreatedAt) || row.ExpiresAt != jsonx.FormatTime(ticket.ExpiresAt) {
		t.Fatalf("persisted ticket = %+v, want hash-only ACTIVE binding", row)
	}
}

func readReauthTicket(ctx context.Context, db *sqlite.DB, tokenHash string) (opdb.IdentityReauthTicket, error) {
	var row opdb.IdentityReauthTicket
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		row, err = opdb.New(sqlite.ReadOnly{Querier: q}).AuthGetReauthTicket(ctx, tokenHash)
		return err
	})
	return row, err
}

func reauthTestTicket(now time.Time, tokenPrefix string) ReauthTicket {
	return ReauthTicket{
		TokenHash: strings.Repeat(tokenPrefix, 64), PrincipalUID: "usr-reauth",
		SessionTokenHash: strings.Repeat("1", 64), Operation: "identity.account.role",
		Target: "usr-target", IntentDigest: strings.Repeat("2", 64),
		CreatedAt: now, ExpiresAt: now.Add(ReauthTicketTTL),
	}
}

func reauthTestBinding(ticket ReauthTicket) ReauthTicketBinding {
	return ReauthTicketBinding{
		TokenHash: ticket.TokenHash, PrincipalUID: ticket.PrincipalUID,
		SessionTokenHash: ticket.SessionTokenHash, Operation: ticket.Operation,
		Target: ticket.Target, IntentDigest: ticket.IntentDigest,
	}
}

// TestUncertainReauthReservationExpiresAfterRecoveryTTL 钉住 UNCERTAIN 票据
// 的有限恢复窗(naslo-hm8g):跨会话拒绝是既有钉死语义(观察-后-重试绑定
// 原会话),但绑定会话消亡(idle/absolute TTL/凭据代次全灭)后该
// (操作,目标) 必须有生命周期出口——超过恢复 TTL 的 UNCERTAIN 行由取票
// 事务回收,新会话重新取票不再被永久阻塞(手工改库不是产品出口)。
func TestUncertainReauthReservationExpiresAfterRecoveryTTL(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "e")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveReauthTicket(context.Background(), reauthTestBinding(ticket), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkReauthTicketUncertain(context.Background(), ticket.TokenHash); err != nil {
		t.Fatal(err)
	}

	// TTL 窗内:新会话取票仍被拒(既有跨会话语义不回退)。
	early := ticket
	early.TokenHash = strings.Repeat("f", 64)
	early.SessionTokenHash = strings.Repeat("9", 64)
	early.CreatedAt = now.Add(time.Hour)
	early.ExpiresAt = early.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), early); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create within recovery window from a new session = %v, want OPERATION_UNCERTAIN", err)
	}

	// 超过恢复 TTL:旧行被同事务回收,新会话取票成功。
	fresh := ticket
	fresh.TokenHash = strings.Repeat("d", 64)
	fresh.SessionTokenHash = strings.Repeat("8", 64)
	fresh.CreatedAt = now.Add(ReauthUncertainRecoveryTTL + time.Hour)
	fresh.ExpiresAt = fresh.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), fresh); err != nil {
		t.Fatalf("create after recovery TTL from a new session = %v, want the stale reservation reclaimed", err)
	}
}

// TestRecoverStaleReauthReservations 钉住崩溃残留 RESERVED 票据的启动清扫
// (naslo-hm8g):结算前进程死亡留下 RESERVED——错误文案『still in progress』
// 在重启后为假,且该 (操作,目标) 被无条件拒绝连原会话也被堵死。单持有者
// flock 保证装配期无在途 mutation,启动清扫把它们改为诚实的 UNCERTAIN
// (观察-后-重试语义保留:同会话同意图重试取代)。
func TestRecoverStaleReauthReservations(t *testing.T) {
	db := openTestControlDB(t)
	defer db.Close()
	store := &Store{db: db}
	now := time.Date(2026, 10, 13, 4, 0, 0, 0, time.UTC)
	ticket := reauthTestTicket(now, "b")
	if err := store.CreateReauthTicket(context.Background(), ticket); err != nil {
		t.Fatal(err)
	}
	if err := store.ReserveReauthTicket(context.Background(), reauthTestBinding(ticket), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// 崩溃残留:RESERVED 行让一切重取票被拒(含原会话)。
	if err := store.CreateReauthTicket(context.Background(), ticket); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("create while crash-leftover RESERVED = %v, want OPERATION_UNCERTAIN", err)
	}

	swept, err := store.RecoverStaleReauthReservations(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if swept != 1 {
		t.Fatalf("swept = %d, want 1", swept)
	}
	row, err := readReauthTicket(context.Background(), db, ticket.TokenHash)
	if err != nil || row.State != reauthUncertain {
		t.Fatalf("swept row state = %q err=%v, want UNCERTAIN", row.State, err)
	}
	// 原会话同意图重试恢复取代路径。
	retry := ticket
	retry.TokenHash = strings.Repeat("3", 64)
	retry.CreatedAt = now.Add(2 * time.Second)
	retry.ExpiresAt = retry.CreatedAt.Add(ReauthTicketTTL)
	if err := store.CreateReauthTicket(context.Background(), retry); err != nil {
		t.Fatalf("same-session retry after sweep: %v", err)
	}
}
