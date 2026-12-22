//go:build linux

package main

// identity_leg_test.go — harness 用户/组管理面竖切(naslo-ousq):普通用户
// 腿的服务端半边。浏览器级 e2e(web/e2e/normal-user.spec.ts)依赖本竖切
// 钉住的装配事实:管理员经 reauth 票创建 USER 并建立本地口令,普通用户
// 密码登录拿到 USER 角色,管理面对普通会话 typed 拒绝。生产适配器全链
// (assembly.UserAdminAdapter 域写面 + 同事务审计、CredentialAdminAdapter
// D-12 两步、reauth 逐票重认证)——零测试后门,与 web e2e 走同一条 wire。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// TestHarnessIdentityAccountsLeg 钉 harness 的第二会话能力:创建 → 凭据
// → 登录 → 角色投影 → 管理面 typed 拒绝。
func TestHarnessIdentityAccountsLeg(t *testing.T) {
	h, srv, _ := newTestHarness(t, false)
	admin := establishSession(t, srv, h.BootstrapToken())

	// reauthTicket 走取票面签发一张管理动词票(naslo-zhop;passkey.spec
	// 的浏览器腿同款意图形状:intent = 动词自己的请求体)。
	reauthTicket := func(t *testing.T, operation, target string, intent string) string {
		t.Helper()
		body := fmt.Sprintf(`{"operation":%q,"target":%q,"intent":%s,"password":%q}`,
			operation, target, intent, harnessPassword)
		resp, raw := harnessRequest(t, srv, "POST", "/api/v1/account/reauth", body, admin)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("reauth %s: status = %d (body %s)", operation, resp.StatusCode, raw)
		}
		var issued struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal([]byte(raw), &issued); err != nil || len(issued.Ticket) != 64 {
			t.Fatalf("reauth %s: ticket shape = %q (err %v), want 64 hex", operation, issued.Ticket, err)
		}
		return issued.Ticket
	}

	const userName = "alice"
	const userPassword = "alice-e2e-password"

	// (1) 创建 USER(角色随建授予):票 + 请求体同意图。
	createBody := fmt.Sprintf(`{"type":"USER","name":%q,"role":"USER"}`, userName)
	ticket := reauthTicket(t, "identity.account.create", userName, createBody)
	created := harnessJSONH(t, srv, "POST", "/api/v1/identity/accounts", createBody, admin,
		map[string]string{api.ReauthHeader: ticket}, http.StatusOK)
	uid, _ := created["uid"].(string)
	if uid == "" {
		t.Fatalf("create user body = %v, want uid projection", created)
	}
	if created["type"] != "USER" || created["source"] != "LOCAL" {
		t.Fatalf("create user body = %v, want USER/LOCAL projection", created)
	}

	// (2) 票据一次性:同一张票重放创建动词 = typed 拒绝(RESERVE 段拒绝,
	// 不产生第二个账户)。
	replayResp, replayRaw := harnessRequestH(t, srv, "POST", "/api/v1/identity/accounts", createBody, admin,
		map[string]string{api.ReauthHeader: ticket})
	if replayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ticket replay: status = %d (body %s), want typed unauthorized", replayResp.StatusCode, replayRaw)
	}

	// (3) 建立本地口令(credential.set):独立取票(票是逐动词的)。
	credBody := fmt.Sprintf(`{"password":%q}`, userPassword)
	credTicket := reauthTicket(t, "identity.account.credential_reset", uid, credBody)
	harnessJSONH(t, srv, "POST", "/api/v1/identity/accounts/"+url.PathEscape(uid)+"/credential",
		credBody, admin, map[string]string{api.ReauthHeader: credTicket}, http.StatusOK)

	// 写后必观察:列表读回答凭据在场 + 角色行。
	listResp, listRaw := harnessRequest(t, srv, "GET", "/api/v1/identity/accounts", "", admin)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list accounts: status = %d (body %s)", listResp.StatusCode, listRaw)
	}
	var list struct {
		Accounts []struct {
			UID                   string `json:"uid"`
			Name                  string `json:"name"`
			Role                  string `json:"role"`
			CredentialEstablished bool   `json:"credentialEstablished"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(listRaw), &list); err != nil {
		t.Fatalf("list accounts body not JSON: %q", listRaw)
	}
	var row *struct {
		UID                   string `json:"uid"`
		Name                  string `json:"name"`
		Role                  string `json:"role"`
		CredentialEstablished bool   `json:"credentialEstablished"`
	}
	for i := range list.Accounts {
		if list.Accounts[i].UID == uid {
			row = &list.Accounts[i]
			break
		}
	}
	if row == nil || row.Name != userName || row.Role != "USER" || !row.CredentialEstablished {
		t.Fatalf("accounts list row for %s = %+v (all %d rows), want USER role + established credential",
			uid, row, len(list.Accounts))
	}

	// (4) 普通用户密码登录:200 + role USER + 双 cookie;登录名按
	// loginName 词汇(identity 域创建时的登录名)。
	resp, raw := harnessRequest(t, srv, "POST", api.LoginPath,
		fmt.Sprintf(`{"loginName":%q,"password":%q}`, userName, userPassword), harnessCreds{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("user login: status = %d (body %s)", resp.StatusCode, raw)
	}
	var login struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := json.Unmarshal([]byte(raw), &login); err != nil || login.Role != "USER" || login.UID != uid {
		t.Fatalf("user login body = %s (err %v), want uid %s + role USER", raw, err, uid)
	}
	var userCreds harnessCreds
	for _, c := range resp.Cookies() {
		switch c.Name {
		case api.SessionCookieName:
			userCreds.session = c.Value
		case api.CSRFCookieName:
			userCreds.csrf = c.Value
		}
	}
	if userCreds.session == "" || userCreds.csrf == "" {
		t.Fatalf("user login cookies = %+v, want session + csrf (f10)", resp.Cookies())
	}

	// (5) 管理面对普通会话 typed 拒绝(逐次角色门,非 401):identity
	// 管理面 403 PERMISSION_DENIED;内容面(files list)照常 200——拒绝
	// 是管理面的,不是会话的。
	deniedResp, deniedRaw := harnessRequest(t, srv, "GET", "/api/v1/identity/accounts", "", userCreds)
	if deniedResp.StatusCode != http.StatusForbidden {
		t.Fatalf("identity list as user: status = %d (body %s), want 403", deniedResp.StatusCode, deniedRaw)
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal([]byte(deniedRaw), &env); err != nil || env.Error.Code != errs.CodePermissionDenied {
		t.Fatalf("identity list as user: envelope = %s (err %v), want verbatim PERMISSION_DENIED", deniedRaw, err)
	}
	if !strings.Contains(env.Error.Message, "admin role") {
		t.Fatalf("identity list as user: message = %q, want the admin-role refusal words", env.Error.Message)
	}
	harnessJSON(t, srv, "POST", "/api/v1/files/list", `{"rootId":"spc-e2e","path":""}`, userCreds, http.StatusOK)
}
