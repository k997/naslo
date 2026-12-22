package immich

// control.go — 管理面(x-api-key)JSON 客户端原语(§6.12 External
// Library 与 §6.14 数据库备份的控制面;轮 1 实钉:scoped key 的线上形态
// 是 x-api-key 头,同一 secret 走 Authorization: Bearer 是 401)。
//
// 纪律与 init.go 的 bearer postJSON 同款:非 2xx 观测事实 typed 上抛,
// 凭据永不进错误;零重试(确定性失败不重试,lessons 原则 6);空接受集
// 由调用方钉(204 面用 noContent 变体,不用宽松 2xx 吞形状漂移)。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// apiKeyDoJSON 是管理面 JSON 请求的公共形状(方法/体/接受谓词由调用方
// 钉)。
func apiKeyDoJSON(ctx context.Context, client *http.Client, baseURL, method, path, apiKey string,
	in any, accepted func(int) bool, out any) error {
	u, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	var body io.Reader
	if in != nil {
		raw, merr := json.Marshal(in)
		if merr != nil {
			return errs.E(errs.CodeInternal, "immich control-plane request is not encodable")
		}
		body = bytes.NewReader(raw)
	}
	req, rerr := http.NewRequestWithContext(ctx, method, u, body)
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich control-plane request is not buildable")
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(APIKeyHeaderName, apiKey)
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),路由不进信封
		// (README §7)——两者只进服务端日志(naslo-9n2z0 腿②);分诊
		// 措辞族 "is unreachable" 保留(backend_unavailable 回退轨)。
		log.Printf("immich: upstream %s is unreachable: %v", path, derr)
		return errs.E(errs.CodeDependencyBlocked, "immich control plane is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: upstream %s response is unreadable: %v", path, rerr)
		return errs.E(errs.CodeDependencyBlocked, "immich control-plane response is unreadable")
	}
	// 有界数据面(与 probeGet 同形):超预算 = 不是本契约的端点,显式
	// typed 拒绝——截断不得落进解码错误被误报成契约形状漂移(naslo-l60k)。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s response exceeds the %d-byte budget", path, MaxProbeBodyBytes)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if !accepted(resp.StatusCode) {
		return upstreamStatusError(path, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		// 形状漂移的观测细节(路由/体片段/解码错)只进服务端日志,信封
		// 保留分诊回退措辞族与状态码——上游体词不进 wire 细节(naslo-9n2z0,
		// 同 upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d with a body outside the pinned contract shape: body %q decode %v",
			path, resp.StatusCode, clipBody(raw), err)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response is not the pinned contract shape: HTTP %d", resp.StatusCode))
	}
	return nil
}

// ok2xx 是"任何 2xx 且有 JSON 体"的接受集(观测面宽容在上游声明宽松时
// 才用;形状仍按钉定结构解码)。
func ok2xx(code int) bool { return code >= 200 && code <= 299 }

// exact 是逐码接受谓词(204/200 等钉定语义面;不把 200 折算 204,原则 1)。
func exact(codes ...int) func(int) bool {
	set := make(map[int]bool, len(codes))
	for _, c := range codes {
		set[c] = true
	}
	return func(code int) bool { return set[code] }
}

// upstreamStatusError 是观测状态到 typed 错误的统一映射(doc.go 错误纪
// 律逐字:401 → UNAUTHORIZED;403 → PERMISSION_DENIED;404 → NOT_FOUND;
// 413 → PAYLOAD_TOO_LARGE(naslo-6xx.20:上游存储配额超限的独立观测词,
// 折叠成 DEPENDENCY_BLOCKED 会把"配额满"说成"依赖坏了";照 errs 既有
// PAYLOAD_TOO_LARGE 先例,413 进 413 出);其余传输/5xx →
// DEPENDENCY_BLOCKED)。消息携带观测状态码,凭据永不进错误;上游路由与
// 体片段不进客户端信封(naslo-9n2z0;integrated-apps README §7「后端具
// 体 Jellyfin/Immich DTO 和路径不泄漏到客户端」,architecture.md §12:
// 被妥协的上游不得有客户端可见文本通道),只进服务端日志保留运维可观测
// 性——与 revocation.go「响应体不进 wire 细节」同一规则推广到通用面。
// photos 九态分诊不受影响:dependencyWord 按码折算 401/403/404/413,
// DEPENDENCY_BLOCKED 的 5xx 族本就无词,分诊从不读消息里的上游体词
// (internal/integrations/immich/photos_error.go)。
func upstreamStatusError(path string, status int, body []byte) error {
	if clipped := clipBody(body); clipped != "" {
		log.Printf("immich: upstream %s answered HTTP %d: body %q", path, status, clipped)
	} else {
		log.Printf("immich: upstream %s answered HTTP %d (empty body)", path, status)
	}
	msg := fmt.Sprintf("immich refused the request: HTTP %d", status)
	switch status {
	case http.StatusUnauthorized:
		return errs.E(errs.CodeUnauthorized, msg)
	case http.StatusForbidden:
		return errs.E(errs.CodePermissionDenied, msg)
	case http.StatusNotFound:
		return errs.E(errs.CodeNotFound, msg)
	case http.StatusRequestEntityTooLarge:
		return errs.E(errs.CodePayloadTooLarge, msg)
	default:
		return errs.E(errs.CodeDependencyBlocked, msg)
	}
}

// patchJSON 是 bearer PATCH 的 JSON 形状(§6.9 相册改面;上游部分更新)。
func patchJSON(ctx context.Context, client *http.Client, baseURL, path, bearer string, in, out any) error {
	u, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	raw, merr := json.Marshal(in)
	if merr != nil {
		return errs.E(errs.CodeInternal, "immich request is not encodable")
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodPatch, u, bytes.NewReader(raw))
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	return doExpectStatusDecoded(ctx, client, req, ok2xx, out)
}

// doExpectStatus 执行一个已构建的请求并钉定唯一合法状态码(204/200 逐码
// 面;其余状态 = 观测事实 typed 上抛)。
func doExpectStatus(ctx context.Context, client *http.Client, req *http.Request, want int) error {
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	resp, err := client.Do(req)
	if err != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", req.URL.Path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich request is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if err != nil {
		log.Printf("immich: upstream %s response is unreadable: %v", req.URL.Path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s response exceeds the %d-byte budget", req.URL.Path, MaxProbeBodyBytes)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if resp.StatusCode != want {
		return upstreamStatusError(req.URL.Path, resp.StatusCode, raw)
	}
	return nil
}

// doExpectStatusDecoded 执行一个已构建的请求,按接受集校验状态并解码体。
func doExpectStatusDecoded(ctx context.Context, client *http.Client, req *http.Request,
	accepted func(int) bool, out any) error {
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	resp, err := client.Do(req)
	if err != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", req.URL.Path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich request is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if err != nil {
		log.Printf("immich: upstream %s response is unreadable: %v", req.URL.Path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s response exceeds the %d-byte budget", req.URL.Path, MaxProbeBodyBytes)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if !accepted(resp.StatusCode) {
		return upstreamStatusError(req.URL.Path, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		// 形状漂移的观测细节(路由/体片段/解码错)只进服务端日志,信封
		// 保留分诊回退措辞族与状态码——上游体词不进 wire 细节(naslo-9n2z0,
		// 同 upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d with a body outside the pinned contract shape: body %q decode %v",
			req.URL.Path, resp.StatusCode, clipBody(raw), err)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response is not the pinned contract shape: HTTP %d", resp.StatusCode))
	}
	return nil
}
