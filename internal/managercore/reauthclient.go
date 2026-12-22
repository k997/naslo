package managercore

// reauthclient.go — Manager 侧步升守卫(naslo-ipkw7.1):api.ReauthProtector 的
// 跨进程实现。Manager 进程执行的敏感管理写面(FTP/SFTP 协议账号凭据供给/
// 撤回)需要 5 分钟单次步升,但台账、会话存续判定与意图摘要的单点都在
// Core;本层只做三件事:把票与调用方给出的动词事实转发给 Core 的协调验票
// 面(/api/v1/service/reauth/{reserve,settle},servicereauth.go),把 typed
// 应答逐字透传,并在通道失联时给出 UNCERTAIN(绝不当成拒绝或成功)。
//
// 为什么不能像 nasd 形态那样本地验票:manager 进程没有票台账,也不持有
// 会话存储(身份事实归 Core,§1.1)。把台账复制一份到 Manager 会让「一次
// 性」变成两本账,重放窗口重新打开。
//
// 三态纪律(coreclient_identity.go 同款):
//   - reserve 未派发就失败(构造/编码错误)→ typed 拒绝,票未动。
//   - reserve 已派发而通道失联 → OPERATION_UNCERTAIN:票可能已置
//     RESERVED,盲重试会让第二张票也进 RESERVED 而第一张悬空。
//   - settle 已派发而通道失联 → 同样 UNCERTAIN,且调用方不得把写面回执改
//     写成成功(结算失败在上层折成 unknown 是本仓既有语义)。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// 协调验票端点(与 contentcore/servicereauth.go 的路由逐字同源;任一侧
// 漂移由 managercore 的通道钉测与 contentcore 的路由探针双向钉死)。
const (
	coreReauthReservePath = "/api/v1/service/reauth/reserve"
	coreReauthSettlePath  = "/api/v1/service/reauth/settle"
)

// coordinatedStepUpGuard 实现 api.ReauthProtector:证据槽是请求体(票由
// api 面的 handler attach 到请求上下文,见 api.WithBodyReauthTicket)。
type coordinatedStepUpGuard struct{ core *CoreClient }

// 编译期钉:跨进程守卫与本地守卫满足同一接口。
var _ api.ReauthProtector = coordinatedStepUpGuard{}

// ReserveReauth 把票与动词事实交给 Core 的 reserve 腿验票。actor 取门核验
// 后的主体事实(经 Core 代理注入的身份头),不是用户请求里声称的值。
func (g coordinatedStepUpGuard) ReserveReauth(r *http.Request, actor api.SessionPrincipal, operation, target string, intent []byte) (api.ReauthReservation, error) {
	ticket := api.BodyReauthTicket(r)
	if ticket == "" {
		// 头体位在 manager 面上永远到不了(代理剥净 X-Naslo-*);票缺席
		// 就是调用方没做步升,答与本地守卫同词的前置条件拒绝。
		return api.ReauthReservation{}, errs.E(errs.CodePreconditionRequired,
			"reauth: a fresh operation-bound authorization is required")
	}
	var decoded any
	if err := json.Unmarshal(intent, &decoded); err != nil || decoded == nil {
		return api.ReauthReservation{}, errs.E(errs.CodeSchemaInvalid,
			"reauth: mutation intent must be a valid JSON object")
	}
	status, body, err := g.post(r.Context(), coreReauthReservePath, map[string]any{
		"actorUid":  actor.UID,
		"ticket":    ticket,
		"operation": operation,
		"target":    target,
		"intent":    decoded,
	})
	if err != nil {
		// 已派发而通道失联:票可能已置 RESERVED——UNCERTAIN 是唯一诚实
		// 词,调用方观察后再决定,绝不盲重试。
		return api.ReauthReservation{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("reauth coordination: the reserve was dispatched and the channel failed (%v); the ticket may be reserved — observe before re-submitting", err))
	}
	if status != http.StatusOK {
		return api.ReauthReservation{}, coreChannelError("reauth reserve", status, body)
	}
	var doc struct {
		TicketHash string `json:"ticketHash"`
	}
	if err := json.Unmarshal(body, &doc); err != nil || doc.TicketHash == "" {
		return api.ReauthReservation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("reauth coordination: the reserve reply is not the pinned envelope (status %d)", status))
	}
	return api.ReauthReservation{TicketHash: doc.TicketHash}, nil
}

// MarkReauthUncertain 把票挂起等待观察(写面结局不明时的唯一处置)。
func (g coordinatedStepUpGuard) MarkReauthUncertain(ctx context.Context, reservation api.ReauthReservation) error {
	return g.settle(ctx, reservation, "uncertain")
}

// CompleteReauth 消费一次已证明成功的授权。
func (g coordinatedStepUpGuard) CompleteReauth(ctx context.Context, reservation api.ReauthReservation) error {
	return g.settle(ctx, reservation, "success")
}

func (g coordinatedStepUpGuard) settle(ctx context.Context, reservation api.ReauthReservation, outcome string) error {
	status, body, err := g.post(ctx, coreReauthSettlePath, map[string]any{
		"ticketHash": reservation.TicketHash,
		"outcome":    outcome,
	})
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("reauth coordination: the settlement was dispatched and the channel failed (%v); the mutation outcome is uncertain — observe the target before retrying", err))
	}
	if status != http.StatusNoContent {
		return coreChannelError("reauth settle", status, body)
	}
	return nil
}

// post 是协调通道的 POST 腿(coreclient.go 的 Get 同形:服务令牌头、
// 应答体积预算、非 2xx body 原样交回调用方分类)。baseURL/HTTP client 复用
// CoreClient 的连接池与重定向护栏。
func (g coordinatedStepUpGuard) post(ctx context.Context, path string, payload any) (int, []byte, error) {
	if g.core == nil {
		return 0, nil, fmt.Errorf("nas-manager: reauth coordination requires the core channel")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.core.baseURL.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(serviceTokenHeader, g.core.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.core.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxCoreReplyBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(reply) > maxCoreReplyBytes {
		return resp.StatusCode, nil, fmt.Errorf("nas-manager: core reply exceeds the %d byte channel bound", maxCoreReplyBytes)
	}
	return resp.StatusCode, reply, nil
}
