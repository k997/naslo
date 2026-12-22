package helper

// nasd 侧客户端：每次调用一条短连接（单连接单在途），帧收发与服务端同
// 一严格纪律。拒绝是决策不是传输错误：写失败时拒绝帧可能已在对端排队
// （EPIPE drain，NX-0430）——带 deadline drain 一帧，能解出类型化拒绝则
// 返回之；只有解不出的写失败才按传输错误上抛。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 客户端缺省预算：无 ctx deadline 时的兜底（调用方用 ctx 收紧）。
// defaultCallTimeout 必须 ≥ 全部动作族声明的子进程预算上界
// （naslo-aqs0）：慢效应（mkfs/wipefs 分钟级）的 INVOCATION_UNCERTAIN
// 拒绝帧要在预算内能被读到，否则超预算的 format/wipe 在默认装配下
// 必然在客户端先折 OPERATION_UNCERTAIN，家族声明预算形同虚设。不变量
// 由 budget_invariant_test.go 逐族钉死。
const (
	defaultDialTimeout = 5 * time.Second
	defaultCallTimeout = 20 * time.Minute
	// drainTimeout 是写失败后回收排队拒绝帧的窗口。
	drainTimeout = 2 * time.Second
)

// Client 调用 nas-helper。零配置可共享；并发安全（无共享可变状态）。
type Client struct {
	socketPath string
}

// NewClient 构造指向 helper socket 的客户端。装配层持有；业务授权在
// 领域，这里只传话。
func NewClient(socketPath string) *Client {
	return &Client{socketPath: socketPath}
}

// Call 执行一个动作：编码 payload、发帧、收帧；成功返回 result 原文，
// 拒绝返回携带 wire 码与 decision 的 *errs.Error（Details["decision"]，
// 亦可用 decisionOf 取）。
func (c *Client) Call(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	if action == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "action is required")
	}
	payloadRaw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	defer clear(payloadRaw)
	id, err := newCallID()
	if err != nil {
		return nil, err
	}
	v := ProtocolVersion
	reqRaw, err := json.Marshal(Request{V: &v, ID: id, Action: action, Payload: payloadRaw})
	if err != nil {
		return nil, err
	}
	defer clear(reqRaw)
	if ctx == nil {
		ctx = context.Background()
	}
	dialer := net.Dialer{Timeout: defaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "unix", c.socketPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	deadline := callDeadline(ctx)
	_ = conn.SetWriteDeadline(deadline)
	if err := writeRawFrame(conn, reqRaw); err != nil {
		return nil, drainRefusal(conn, err)
	}
	_ = conn.SetReadDeadline(deadline)
	respRaw, err := readFrame(conn, MaxResponseFrameBytes)
	if err != nil {
		return nil, fmt.Errorf("helper: read response: %w", err)
	}
	resp, err := decodeResponse(respRaw)
	if err != nil {
		return nil, fmt.Errorf("helper: malformed response: %w", err)
	}
	// 关联校验：请求级响应必须原样回显 id。空 id 的拒绝是连接级决策
	// （accept 时的身份门——还没有请求可回显），按决策处理；非空 id
	// 错配是协议破坏。
	if resp.ID != "" && resp.ID != id {
		return nil, fmt.Errorf("helper: response id %q does not echo request id %q", resp.ID, id)
	}
	if !resp.OK {
		if resp.Error == nil {
			return nil, fmt.Errorf("helper: response is neither ok nor carries an error body")
		}
		return nil, refusalError(resp.Error)
	}
	return resp.Result, nil
}

// Types 查询 helper 已注册动作集的机器可查陈述（registry.types；只读
// 零效应）。工具缺席的动作在 helper 侧根本不注册，因此不在集合里——
// 方案面能力签字经它与 helper 实际注册同源（naslo-98hg），不再凭静态
// 词表冒充可用。
func (c *Client) Types(ctx context.Context) ([]string, error) {
	raw, err := c.Call(ctx, ActionRegistryTypes, struct{}{})
	if err != nil {
		return nil, err
	}
	var out RegistryTypesResult
	if err := jsonx.DecodeStrict(raw, &out); err != nil {
		return nil, fmt.Errorf("helper: malformed types result: %w", err)
	}
	return out.Actions, nil
}

// callDeadline 取 ctx deadline，缺省给调用兜底上限。
func callDeadline(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(defaultCallTimeout)
}

// responseView 是客户端的响应解码目标（与服务端信封同一封闭字段集；
// 未知字段在这里同样拒绝——两端的严格性对等）。
type responseView struct {
	V      int             `json:"v"`
	ID     string          `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ErrorBody      `json:"error,omitempty"`
}

func decodeResponse(raw []byte) (responseView, error) {
	var resp responseView
	if err := jsonx.DecodeStrict(raw, &resp); err != nil {
		return responseView{}, err
	}
	if resp.V != ProtocolVersion {
		return responseView{}, fmt.Errorf("protocol version %d (want %d)", resp.V, ProtocolVersion)
	}
	return resp, nil
}

// refusalError 把 wire 错误体重建成 typed *errs.Error：code 原样、decision
// 进 Details（"拒绝是决策不是传输错误"）。errs.Is 由此跨 wire 存活。
func refusalError(b *ErrorBody) error {
	details := make(map[string]string, len(b.Details)+1)
	for k, v := range b.Details {
		details[k] = v
	}
	details["decision"] = b.Decision
	pairs := make([]string, 0, 2*len(details))
	for _, k := range sortedKeys(details) {
		pairs = append(pairs, k, details[k])
	}
	return errs.E(b.Code, b.Message, pairs...)
}

// decisionOf 取拒绝的 decision token；非拒绝错误返回 ("", false)
// (2026-10-06 cleanup:un导出——外部零消费者,测试在包内)。
func decisionOf(err error) (string, bool) {
	var e *errs.Error
	if errors.As(err, &e) {
		d, ok := e.Details["decision"]
		return d, ok
	}
	return "", false
}

// drainRefusal（NX-0430）：身份门在 accept 时即拒绝并关闭连接——负载下
// 客户端写会输给对端关闭（EPIPE），而拒绝帧已排队可读。带 deadline
// drain 一帧：能解出 ok=false 的拒绝则返回该决策；否则原样上抛写错误
// （只收窄错误词表，绝不放宽门）。
func drainRefusal(conn net.Conn, writeErr error) error {
	_ = conn.SetReadDeadline(time.Now().Add(drainTimeout))
	respRaw, err := readFrame(conn, MaxResponseFrameBytes)
	if err != nil {
		return writeErr
	}
	resp, err := decodeResponse(respRaw)
	if err != nil || resp.OK || resp.Error == nil {
		return writeErr
	}
	return refusalError(resp.Error)
}

// newCallID 生成一次调用的关联 id（随机十六进制；仅为回显关联，无安全
// 属性要求）。
func newCallID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// sortedKeys 排序 map 键，拒绝体重建的 details 顺序确定。
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
