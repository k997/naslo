package contentcore

// servicereauth_test.go — 协调验票面(/api/v1/service/reauth)的验收钉测
// (naslo-ipkw7.1)。面存在的原因是 Manager 进程执行的敏感写面需要 Core
// 的票权威:因此这里钉的是「验票权威不在场时拒绝」「票只能一次性消费」
// 「意图必须逐字节匹配」三条,而不是重测 reauth 台账本身(那是
// api/reauth_test.go 的职责)。
//
// 全部走真实域函数 + 真实 sqlite(完整迁移链),取票面与服务端点挂同一
// mux——与生产组合路径同形。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/sqlite"
)

// assembleServiceReauthFace 构造带真实验票权威的协调验票子树。
func assembleServiceReauthFace(t *testing.T) (http.Handler, *identityImportFace, api.ReauthProtector) {
	t.Helper()
	face := assembleIdentityImportFace(t, cannedHostUserSource{})
	// 复用 import face 已装好的 mux:它挂了取票面与验票端点(同一个
	// reauthSvc),协调验票子树的验收因此与生产同一组合。
	return face.h, face, nil
}

// postServiceReauth 驱动协调验票端点(服务令牌头 + JSON 体)。
func postServiceReauth(t *testing.T, h http.Handler, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestServiceReauthReserveAndSettleConsumeOnce 是全链成功路径:取票 →
// reserve 得 ticketHash → settle(success) → 同一张票再 reserve 必失败
// (一次性语义),证明「两本账」没有悄悄出现。
func TestServiceReauthReserveAndSettleConsumeOnce(t *testing.T) {
	h, face, _ := assembleServiceReauthFace(t)

	const operation = api.ReauthOpFTPSFTPCredentialSupply
	const target = "pin-a/alu"
	intent := `{"instanceOperation":"credential_supply","username":"alu","password":"pw","publicKeys":[]}`
	ticket := face.mintImportTicket(t, operation, target, intent)

	reserveBody := fmt.Sprintf(`{"actorUid":%q,"ticket":%q,"operation":%q,"target":%q,"intent":%s}`,
		face.uid, ticket, operation, target, intent)
	rec := postServiceReauth(t, h, "/api/v1/service/reauth/reserve", "test-shared-token", reserveBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: %d %s", rec.Code, rec.Body.String())
	}
	var reserved struct {
		TicketHash string `json:"ticketHash"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reserved); err != nil || reserved.TicketHash == "" {
		t.Fatalf("reserve body: %v %s", err, rec.Body.String())
	}

	// settle(success) 消费票。
	settleBody := fmt.Sprintf(`{"actorUid":%q,"ticketHash":%q,"outcome":"success"}`, face.uid, reserved.TicketHash)
	rec = postServiceReauth(t, h, "/api/v1/service/reauth/settle", "test-shared-token", settleBody)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("settle success: %d %s", rec.Code, rec.Body.String())
	}

	// 同一张票再 reserve:一次性语义成立(台账行已 CONSUMED)。
	rec = postServiceReauth(t, h, "/api/v1/service/reauth/reserve", "test-shared-token", reserveBody)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed reserve: %d %s, want typed 401 (the ticket is one-time)", rec.Code, rec.Body.String())
	}
}

// TestServiceReauthReserveRejectsWrongIntent:票绑的是「这次具体变更」;
// 意图差一个字节就该拒,即使主体/操作/目标全对。
func TestServiceReauthReserveRejectsWrongIntent(t *testing.T) {
	h, face, _ := assembleServiceReauthFace(t)

	const operation = api.ReauthOpFTPSFTPCredentialSupply
	const target = "pin-a/alu"
	signed := `{"instanceOperation":"credential_supply","username":"alu","password":"pw","publicKeys":[]}`
	ticket := face.mintImportTicket(t, operation, target, signed)

	other := `{"instanceOperation":"credential_supply","username":"alu","password":"DIFFERENT","publicKeys":[]}`
	body := fmt.Sprintf(`{"actorUid":%q,"ticket":%q,"operation":%q,"target":%q,"intent":%s}`,
		face.uid, ticket, operation, target, other)
	rec := postServiceReauth(t, h, "/api/v1/service/reauth/reserve", "test-shared-token", body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("mismatched intent: %d %s, want typed 401 (the authorization is bound to the exact mutation)", rec.Code, rec.Body.String())
	}
}

// TestServiceReauthReserveRequiresAuthority:验票权威缺席(re-auth svc 为
// nil)时两端点都 typed 拒绝——绝不静默放行一张无人核验的票。
func TestServiceReauthRequiresAuthority(t *testing.T) {
	_, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	h := newServiceFace("test-shared-token", newServiceReauthFace(nil))
	for _, path := range []string{"/api/v1/service/reauth/reserve", "/api/v1/service/reauth/settle"} {
		rec := postServiceReauth(t, h, path, "test-shared-token", `{}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s without authority: %d %s, want typed INTERNAL (fail-closed)", path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"INTERNAL"`) {
			t.Fatalf("%s refusal must be the typed INTERNAL envelope, got %s", path, rec.Body.String())
		}
	}
}

// TestServiceReauthNamespaceGate:验票子树同样在服务令牌门内——缺/错令牌
// 401,对令牌才进端点。
func TestServiceReauthNamespaceGate(t *testing.T) {
	h, face, _ := assembleServiceReauthFace(t)
	body := fmt.Sprintf(`{"actorUid":%q,"ticket":%q,"operation":%q,"target":%q,"intent":{}}`,
		face.uid, strings.Repeat("a", 64), api.ReauthOpFTPSFTPCredentialSupply, "pin-a/alu")
	for _, token := range []string{"", "wrong-token"} {
		rec := postServiceReauth(t, h, "/api/v1/service/reauth/reserve", token, body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: %d %s, want 401 at the service gate", token, rec.Code, rec.Body.String())
		}
	}
}

// TestServiceReauthSettleUnknownOutcomeLeavesTicketOpen:outcome=uncertain
// 把票挂起——它不能再被 reserve(行已 UNCERTAIN),也不会被消费;这正是
// 「写面结局不明时不许重放」的机制点。
func TestServiceReauthSettleUnknownOutcomeLeavesTicketOpen(t *testing.T) {
	h, face, _ := assembleServiceReauthFace(t)

	const operation = api.ReauthOpFTPSFTPCredentialWithdraw
	const target = "pin-a/alu"
	intent := `{"instanceOperation":"credential_withdraw"}`
	ticket := face.mintImportTicket(t, operation, target, intent)
	reserveBody := fmt.Sprintf(`{"actorUid":%q,"ticket":%q,"operation":%q,"target":%q,"intent":%s}`,
		face.uid, ticket, operation, target, intent)
	rec := postServiceReauth(t, h, "/api/v1/service/reauth/reserve", "test-shared-token", reserveBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: %d %s", rec.Code, rec.Body.String())
	}
	var reserved struct {
		TicketHash string `json:"ticketHash"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reserved); err != nil {
		t.Fatal(err)
	}
	rec = postServiceReauth(t, h, "/api/v1/service/reauth/settle", "test-shared-token",
		fmt.Sprintf(`{"actorUid":%q,"ticketHash":%q,"outcome":"uncertain"}`, face.uid, reserved.TicketHash))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("settle uncertain: %d %s", rec.Code, rec.Body.String())
	}
	// 挂起后不可重放。台账比「行不在 ACTIVE」更强:同一 operation/target
	// 存在未解预留时直接答 OPERATION_UNCERTAIN(503),把「先去观察」写成
	// 服务端答案而不是客户端须知。
	rec = postServiceReauth(t, h, "/api/v1/service/reauth/reserve", "test-shared-token", reserveBody)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "OPERATION_UNCERTAIN") {
		t.Fatalf("replay after uncertain: %d %s, want the typed OPERATION_UNCERTAIN refusal", rec.Code, rec.Body.String())
	}
}

// TestServiceReauthSettleRejectsUnknownOutcomeWord:词表外的 outcome 不得
// 被解释成任何一种结算——形状拒绝。
func TestServiceReauthSettleRejectsUnknownOutcomeWord(t *testing.T) {
	h, face, _ := assembleServiceReauthFace(t)
	rec := postServiceReauth(t, h, "/api/v1/service/reauth/settle", "test-shared-token",
		fmt.Sprintf(`{"actorUid":%q,"ticketHash":%q,"outcome":"maybe"}`, face.uid, strings.Repeat("a", 64)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown outcome word: %d %s, want 422", rec.Code, rec.Body.String())
	}
}
