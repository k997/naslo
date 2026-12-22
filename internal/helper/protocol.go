package helper

// 线协议（privilege.md §1/§3）：4B 大端长度前缀 + UTF-8 JSON；请求 1 MiB、
// 响应 8 MiB 分开限。请求/响应信封都是封闭字段集，经 internal/jsonx 的
// 严格解析（重复 key / 未知字段 / 超深嵌套 / 尾随数据全拒）。messageID
// 关联：请求带 id 则一切响应（含拒绝）原样回显。

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	// ProtocolVersion 是帧信封版本；method/字段集变更必须升版。
	ProtocolVersion = 1

	// MaxRequestFrameBytes 单请求帧上限（payload ≤ ~1 MiB——受控文件写
	// 的内容也在这条预算内）。
	MaxRequestFrameBytes = 1 << 20

	// MaxResponseFrameBytes 单响应帧上限（结果/诊断面比请求宽）。
	MaxResponseFrameBytes = 8 << 20

	// afUnixPathMax 是 AF_UNIX 路径字节上限：状态目录深度从设计起约束。
	afUnixPathMax = 108
)

// Request 是请求信封。V 是指针：缺失或错型的版本成员被显式拒绝，而不是
// 静默取零值。
type Request struct {
	V       *int            `json:"v"`
	ID      string          `json:"id,omitempty"`
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
}

// ActionRegistryTypes 是协议级只读内省动作名（wire-stable）：应答本机
// Registry 已注册动作名的排序全集——安全边界的机器可查陈述，与未知动作
// 拒绝体里的 registered 词表同一来源。它不是效应：零 spawn、零门，由服务
// 面直接从注册表应答，不进注册表（注册表只登记效应动作）；调用方拿它做
// 方案面能力签字（naslo-98hg），探测事实与执行端注册天然同源。
const ActionRegistryTypes = "registry.types"

// RegistryTypesResult 是 registry.types 的结果信封：Actions 是已注册
// 动作名全集（排序；恒非 nil）。
type RegistryTypesResult struct {
	Actions []string `json:"actions"`
}

// ErrorBody 是错误体：code 是 errs wire 码，decision 是结构化拒绝决策
// （封闭词表），details 携带小而无密钥的上下文（reason token、退出码等）。
type ErrorBody struct {
	Code     errs.Code         `json:"code"`
	Message  string            `json:"message"`
	Decision string            `json:"decision"`
	Details  map[string]string `json:"details,omitempty"`
}

// Response 是响应信封：id 回显关联，ok 携带结果或带 decision 的错误体。
type Response struct {
	V      int             `json:"v"`
	ID     string          `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ErrorBody      `json:"error,omitempty"`
}

// decodeRequestFrame 严格解码并校验一个请求信封（版本、动作名、payload
// 必备）。任何失败都是协议形状拒绝。
func decodeRequestFrame(raw []byte) (Request, error) {
	var req Request
	if err := jsonx.DecodeStrict(raw, &req); err != nil {
		return Request{}, err
	}
	if req.V == nil || *req.V != ProtocolVersion {
		return Request{}, schemaRefuse("protocol version mismatch (want v%d)", ProtocolVersion)
	}
	if req.Action == "" {
		return Request{}, schemaRefuse("action is required")
	}
	if len(req.Payload) == 0 {
		return Request{}, schemaRefuse("payload is required")
	}
	return req, nil
}

// refusalResponse 把一个错误渲染成响应信封；id 原样回显（含空）。
func refusalResponse(id string, err error) Response {
	var e *errs.Error
	if !errors.As(err, &e) {
		e = errs.E(errs.CodeInternal, err.Error())
	}
	return Response{
		V:     ProtocolVersion,
		ID:    id,
		OK:    false,
		Error: &ErrorBody{Code: e.Code, Message: e.Message, Decision: decisionFor(e.Code), Details: e.Details},
	}
}

// resultResponse 渲染一个成功响应。
func resultResponse(id string, result any) Response {
	raw, err := json.Marshal(result)
	if err != nil {
		return refusalResponse(id, err)
	}
	return Response{V: ProtocolVersion, ID: id, OK: true, Result: raw}
}

// readFrame 读一个长度前缀帧。帧间干净 EOF 原样上抛（连接正常收尾）；
// 长度越界是协议形状拒绝。
func readFrame(r io.Reader, limit int) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || int(n) > limit {
		return nil, schemaRefuse("frame length %d out of bounds (1..%d)", n, limit)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// writeFrame 编码并写出一个长度前缀帧。
func writeFrame(conn net.Conn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeRawFrame(conn, raw)
}

// writeRawFrame 写出一个已编码帧：4B 大端长度前缀 + 原文，单次写出。
func writeRawFrame(conn net.Conn, raw []byte) error {
	buf := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(raw)))
	copy(buf[4:], raw)
	_, err := conn.Write(buf)
	return err
}
