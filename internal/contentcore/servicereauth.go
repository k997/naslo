package contentcore

// servicereauth.go — Core 侧协调验票面(naslo-ipkw7.1):Manager 进程执行的
// 敏感管理写面(当前唯一消费者 = FTP/SFTP 协议账号的凭据供给/撤回)需要
// 5 分钟单次步升,而票的验票权威归 Core(台账、会话存续判定与意图摘要
// 重算的单点)。
//
// 为什么是两条独立端点而不是复用 identity import 的那条:identity import
// 把「验票 + 身份域写 + 结算」封在同一个对端动词里(落地事实在 Core);本
// 面相反——落地事实(账号供给与协议面 Apply)在 **Manager**,Core 只持有
// 票的权威。因此拆成 reserve(验票并把票置 RESERVED)与 settle(按结局
// 消费或挂起),verdict 词形与 api 面的 settleSensitiveEffect 同源。
//
// 安全边界:
//   - 两个端点都在 /api/v1/service/* 的服务令牌门内(serviceface.go),
//     调用方是持有部署共享秘密的 Manager 进程,不是终端用户。
//   - actor 由 Manager 从经 Core 代理注入并核验的身份头取值后携带(客户端
//     无法伪造);本面不读浏览器 cookie,也没有 cookie 可读。
//   - 票 token 只单向经过请求体:不进日志、不进错误消息、不落库(台账只
//     存哈希)。intent 由调用方给出**规范化 JSON**,reserve 重算摘要——客户
//     端声称的摘要不是可验输入。
//   - 结算语义沿用 api.ReauthService 的单点实现(SettleCoordinated*):确定性
//     拒绝可消费票,结局不明必须挂起为 UNCERTAIN 等观察,绝不盲重试。

import (
	"net/http"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// serviceReauthBodyBytes 是两端点的请求体预算(票 64 hex + 目标与意图;
// 意图与 identity import 同档的 64 KiB 上限,这里取同一常量级)。
const serviceReauthBodyBytes = api.MaxReauthBodyBytes

// serviceReauthReserveRequest 是 reserve 的请求体。Intent 是规范化 JSON 的
// 原文字节(以 JSON 对象承载,本面用 json.RawMessage 接收后再规范化——
// 二次规范化的结果必须与取票侧逐字节一致,否则摘要不匹配)。
type serviceReauthReserveRequest struct {
	ActorUID  string `json:"actorUid"`
	Ticket    string `json:"ticket"`
	Operation string `json:"operation"`
	Target    string `json:"target"`
	Intent    any    `json:"intent"`
}

type serviceReauthReserveResponse struct {
	TicketHash string `json:"ticketHash"`
}

// serviceReauthSettleRequest 是 settle 的请求体。Outcome 只有两个词:
// "success"(写面已确证成功,消费票)与 "uncertain"(结局不明,挂起)。
// 确定性失败的消费走 Core 侧的 reauthErrorProvesNoEffect 判定,不经本面——
// 本面拿不到 Manager 域的错误对象,把判定权留给调用方并由它显式说
// "uncertain" 是唯一诚实的形态(不能用一个 bool 假装看懂了对方的错误)。
type serviceReauthSettleRequest struct {
	ActorUID   string `json:"actorUid"`
	TicketHash string `json:"ticketHash"`
	Outcome    string `json:"outcome"`
}

// newServiceReauthFace 构造协调验票子树。reauth 为 nil = 本部署没有验票
// 权威,两端点都必须 typed 拒绝而不是静默接受(fail-closed)。
func newServiceReauthFace(reauth *api.ReauthService) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/service/reauth/reserve", func(w http.ResponseWriter, r *http.Request) {
		if reauth == nil {
			writeManagerProxyError(w, errs.E(errs.CodeInternal,
				"reauth coordination: the core has no reauth authority mounted (mounting bug)"))
			return
		}
		var req serviceReauthReserveRequest
		if !decodeServiceJSON(w, r, &req, serviceReauthBodyBytes) {
			return
		}
		intent, err := api.CanonicalReauthIntent(req.Intent)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		reservation, err := reauth.ReserveCoordinatedReauth(r.Context(), req.ActorUID, req.Ticket, req.Operation, req.Target, intent)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, serviceReauthReserveResponse{TicketHash: reservation.TicketHash})
	})
	mux.HandleFunc("POST /api/v1/service/reauth/settle", func(w http.ResponseWriter, r *http.Request) {
		if reauth == nil {
			writeManagerProxyError(w, errs.E(errs.CodeInternal,
				"reauth coordination: the core has no reauth authority mounted (mounting bug)"))
			return
		}
		var req serviceReauthSettleRequest
		if !decodeServiceJSON(w, r, &req, serviceReauthBodyBytes) {
			return
		}
		reservation := api.ReauthReservation{TicketHash: req.TicketHash}
		switch req.Outcome {
		case "success":
			if err := reauth.SettleCoordinatedSuccess(r.Context(), reservation); err != nil {
				writeManagerProxyError(w, asTypedErr(err))
				return
			}
		case "uncertain":
			if err := reauth.MarkReauthUncertain(r.Context(), reservation); err != nil {
				writeManagerProxyError(w, asTypedErr(err))
				return
			}
		default:
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"reauth coordination: outcome must be success or uncertain", "field", "outcome"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
