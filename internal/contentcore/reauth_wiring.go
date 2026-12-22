package contentcore

import (
	"context"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity/auth"
)

// reauthTicketLedgerAdapter narrows the durable auth ticket ledger for API
// issuance, one-time reservation, and the coordination reserve's read leg
// (naslo-xhaq:验票面按台账行自验证——行内持久会话哈希是意图摘要重算的
// 唯一钥料,行缺席折叠进与六字段失配同词的 typed 拒绝).
type reauthTicketLedgerAdapter struct{ Store *auth.Store }

func (a reauthTicketLedgerAdapter) CreateReauthTicket(ctx context.Context, record api.ReauthTicketRecord) error {
	return a.Store.CreateReauthTicket(ctx, auth.ReauthTicket{
		TokenHash: record.TicketHash, PrincipalUID: record.PrincipalUID,
		SessionTokenHash: record.SessionTokenHash, Operation: record.Operation,
		Target: record.Target, IntentDigest: record.IntentDigest,
		CreatedAt: record.CreatedAt, ExpiresAt: record.ExpiresAt,
	})
}

func (a reauthTicketLedgerAdapter) ReadReauthTicket(ctx context.Context, ticketHash string) (api.ReauthTicketRecord, bool, error) {
	row, found, err := a.Store.GetReauthTicket(ctx, ticketHash)
	if err != nil || !found {
		return api.ReauthTicketRecord{}, found, err
	}
	return api.ReauthTicketRecord{
		TicketHash: row.TokenHash, PrincipalUID: row.PrincipalUID,
		SessionTokenHash: row.SessionTokenHash, Operation: row.Operation,
		Target: row.Target, IntentDigest: row.IntentDigest,
		CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}, true, nil
}

func (a reauthTicketLedgerAdapter) ReserveReauthTicket(ctx context.Context, record api.ReauthTicketRecord, now time.Time) error {
	return a.Store.ReserveReauthTicket(ctx, auth.ReauthTicketBinding{
		TokenHash: record.TicketHash, PrincipalUID: record.PrincipalUID,
		SessionTokenHash: record.SessionTokenHash, Operation: record.Operation,
		Target: record.Target, IntentDigest: record.IntentDigest,
	}, now)
}

func (a reauthTicketLedgerAdapter) MarkReauthTicketUncertain(ctx context.Context, ticketHash string) error {
	return a.Store.MarkReauthTicketUncertain(ctx, ticketHash)
}

func (a reauthTicketLedgerAdapter) CompleteReauthTicket(ctx context.Context, ticketHash string) error {
	return a.Store.CompleteReauthTicket(ctx, ticketHash)
}

// reauthCoordinationSessionsAdapter 把域会话店的属主绑定存续判定收窄成
// api 协调验票的会话腿(naslo-xhaq):票的会话按台账行的持久哈希对账,
// 属主必须是协调请求携带的 actor——原始会话凭据永不出 Core。
type reauthCoordinationSessionsAdapter struct{ Sessions *auth.SessionStore }

func (a reauthCoordinationSessionsAdapter) ReauthSessionAlive(ctx context.Context, sessionTokenHash, principalUID string, now time.Time) (bool, error) {
	return a.Sessions.SessionAliveForPrincipal(ctx, sessionTokenHash, principalUID, now)
}
