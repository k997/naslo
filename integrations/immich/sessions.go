package immich

// sessions.go — §6.5 session 撤销面的"全设备"半边。固定版本 OpenAPI:
// DELETE /api/sessions(bearer)= "Delete all sessions"。
//
// 实机钉死(lessons 原则 9,修前红存证 naslo-6xx.5.1):上游
// deleteAllSessions 保留发起调用的当前 session——撤后同一 token 的
// /users/me 仍 200。§6.5 逐字要求"先撤销其他 Immich sessions,再注销
// 当前 session,并读回确认",故本原语按该顺序两步走:DELETE
// /api/sessions(其他)→ POST /api/auth/logout(当前)。
//
// 这是 Naslo 用户禁用的后端腿(§6.5 逐字:"Immich 当前契约没有适合代替
// Naslo 用户禁用的非删除用户状态。Naslo 用户禁用时先从 Naslo 入口完全
// 隔离,并撤销 Immich sessions;禁止用删除 Immich 用户实现停用")——
// 入口隔离是 Naslo 身份域的事实,本包只提供撤销原语。

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// RevokeAllSessions 撤销 bearer 用户的全部 Immich session(§6.5"退出所
// 有设备"/用户禁用的后端腿):先 DELETE /api/sessions 撤销其他 session,
// 再 POST /api/auth/logout 注销当前 session。两步任一失败即 typed 上抛
// (部分撤销是诚实观测,不折算成全撤);读回确认(旧 token 一律 401)
// 是调用方职责(原则 1)。
func RevokeAllSessions(ctx context.Context, client *http.Client, baseURL, bearer string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "session revocation requires the session bearer", "field", "bearer")
	}
	// 第一步:撤销其他 sessions(上游 deleteAll 保留当前,实机钉死)。
	target, err := probeBase(baseURL, "/api/sessions")
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(10 * time.Second)
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if rerr != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 control.go 信封纪律)。
		log.Printf("immich: session revocation is unreachable: %v", derr)
		return errs.E(errs.CodeDependencyBlocked, "immich session revocation is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律)。
		log.Printf("immich: all-device session revocation answered HTTP %d: body %q",
			resp.StatusCode, clipBody(raw))
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich refused the all-device session revocation: HTTP %d", resp.StatusCode))
	}
	// 第二步:注销当前 session(§6.5 逐字;Logout 的读回确认同上)。
	return Logout(ctx, client, baseURL, bearer)
}
