package api

// respond.go — 全 api 包共享的响应/解码管道(naslo-ru62 样板收敛)。
//
// 收敛前,每个服务面持有 writeJSON/writeError 的本面私有副本(34 份)与
// 解码腿副本(22 份),形状逐字相同、仅拒绝消息的「面词」不同;本文件是
// 它们的唯一正身。现网客户端可见面逐字不变(wire_shape_pin_test.go 的
// 字节矩阵是机械证明):
//
//   - writeJSON:CanonicalJSON 渲染;渲染失败答稳定 500(信封字面量,
//     text/plain)——服务端 bug 不产出截断的 body。
//   - writeError:typed 错误按码的固定状态与信封逐字透传;非 typed 错误
//     折叠成稳定 INTERNAL。fallback 消息是 "<face>: internal error"——
//     face 是各面前收敛副本所印的历史词,作为调用点数据逐字保留
//     (catalog 沿用 "apps"、bundle 用 "support"、media/photos 无前缀、
//     auth/audit/logs/account_sessions/identity_*/logout/csrf/events
//     沿用历史上共享的 setup 渲染器词 "setup");typed 路径与 face 无关。
//   - decodeJSON/decodeJSONOptional:请求体解码纪律单点——Content-Type
//     门(415)、预算门(io.LimitReader 预读 budget+1 → 413 + limitBytes)、
//     jsonx.DecodeStrict(422,消息只描述形状违规,可安全回显)。

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// writeJSON emits v through the canonical encoder. A response the encoder
// cannot render is a server bug: report 500, never a truncated body.
func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := jsonx.CanonicalJSON(v)
	if err != nil {
		http.Error(w, `{"error":{"code":"INTERNAL","message":"response encoding failed"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeError renders the standard envelope with the code's fixed status.
// Non-typed errors never leak: they collapse to a stable INTERNAL whose
// message names the face (see the file header for the face-word ledger).
func writeError(w http.ResponseWriter, face string, err error) {
	var e *errs.Error
	if errors.As(err, &e) {
		writeJSON(w, e.Code.HTTPStatus(), e.Envelope())
		return
	}
	writeErrorFallback(w, face)
}

// writeErrorFallback 渲染非 typed 错误的稳定 INTERNAL(face 词进消息;
// media/photos 的历史词为空 → 无前缀的 "internal error")。
func writeErrorFallback(w http.ResponseWriter, face string) {
	msg := "internal error"
	if face != "" {
		msg = face + ": internal error"
	}
	writeJSON(w, errs.CodeInternal.HTTPStatus(), errs.E(errs.CodeInternal, msg).Envelope())
}

// decodeJSON enforces the shared body discipline: Content-Type gate, the
// caller's byte budget, strict JSON decoding. Every refusal is a typed
// envelope whose message names the face. ok=false means the answer (always)
// is already written.
func decodeJSON(w http.ResponseWriter, r *http.Request, face string, v any, budget int) bool {
	_, ok := decodeJSONCapture(w, r, face, v, budget)
	return ok
}

// decodeJSONCapture is decodeJSON with the bounded, strictly-validated raw
// request bytes returned to callers that bind an operation authorization to
// the complete mutation intent. The bytes are caller-owned and must not be
// logged or persisted.
func decodeJSONCapture(w http.ResponseWriter, r *http.Request, face string, v any, budget int) ([]byte, bool) {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		writeError(w, face, errs.E(errs.CodeUnsupportedMediaType,
			face+": request body must be application/json"))
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(budget)+1))
	if err != nil {
		writeError(w, face, errs.E(errs.CodeMalformedBody, face+": request body unreadable"))
		return nil, false
	}
	if len(body) > budget {
		writeError(w, face, errs.E(errs.CodePayloadTooLarge,
			face+": request body exceeds the limit",
			"limitBytes", strconv.Itoa(budget)))
		return nil, false
	}
	if err := jsonx.DecodeStrict(body, v); err != nil {
		// DecodeStrict's message describes the SHAPE violation (unknown
		// field, duplicate key, trailing data, depth) and carries no
		// user data; it is safe to echo.
		writeError(w, face, err)
		return nil, false
	}
	return body, true
}
