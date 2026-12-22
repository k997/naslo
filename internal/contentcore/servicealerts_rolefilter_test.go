package contentcore

// servicealerts_rolefilter_test.go — naslo-rgaty 装配级钉测(2026-11-18
// 代裁决强读法):管理面告警事实的规则 fan-out 按收件人角色收紧。
//
// 钉测走真实装配(Build)与真实摄入面(newServiceAlertsOverlay,服务令牌
// 门内),角色证据走装配注入的 identity 观察链(RecipientIsAdmin):
//   - admin 建 recipient=普通用户、severities=[ERROR] 的规则后,SMART
//     故障类管理事实不投给该普通用户(修前红:该用户收到 1 条记录);
//   - 同一事实仍投给可证管理员命中的规则;
//   - 回执携带 suppressed 计数(按角色收紧的留痕可断言);
//   - 无命中规则的管理事实按管理员底线落行。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/notify"
)

// alertsRoleFixture 在真实装配之上叠挂告警摄入面(与生产装配同一
// overlay 形态:服务令牌门 + notify.Service),并造一个普通用户。
func alertsRoleFixture(t *testing.T) (asm *Assembly, mux http.Handler, svc *notify.Service, adminUID, userUID string) {
	t.Helper()
	asm, _ = buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core"})
	svc = asm.notify
	mux = newServiceFace("test-shared-token", newServiceAlertsOverlay(asm.db, svc, http.NotFoundHandler()))

	admin := coreWizard(t, asm)
	adminUID = corePrincipalUID(t, asm, "admin")
	// 普通用户走生产 reauth 票面创建(admin 会话驱动)。
	userUID, _ = createCoreUser(t, asm.Handler, admin, "normal")
	return asm, mux, svc, adminUID, userUID
}

// corePrincipalUID 按登录名读主体 UID(装配验收的既成事实)。
func corePrincipalUID(t *testing.T, asm *Assembly, name string) string {
	t.Helper()
	p, err := identity.FindPrincipal(context.Background(), asm.db, identity.SourceLocal, name)
	if err != nil {
		t.Fatalf("find principal %q: %v", name, err)
	}
	return p.UID
}

// postManagementAlert 经服务令牌门提交一条管理面告警事实。
func postManagementAlert(t *testing.T, mux http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/service/alerts", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ManagerServiceTokenHeader, "test-shared-token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// TestManagementAlertRoleFilterAssembly 是票面运维形状:普通用户订阅
// ERROR 级规则,SMART 故障事实不得落进该用户的站内记录。
func TestManagementAlertRoleFilterAssembly(t *testing.T) {
	_, mux, svc, adminUID, userUID := alertsRoleFixture(t)
	ctx := context.Background()

	if _, err := svc.AddRule(ctx, notify.Rule{
		Name: "smart-to-user", Recipient: userUID, Channel: "webhook",
		Selector: notify.Selector{Severities: []string{string(notify.SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	rec := postManagementAlert(t, mux, fmt.Sprintf(
		`{"eventId":"evt-role-asm-1","incidentKey":"manager:smart:disk-01","kind":"ALERT","severity":"ERROR","subjectRef":"disk-/dev/sda","reason":"SMART health degraded"}`))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ingest = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	var receipt struct {
		Accepted   bool `json:"accepted"`
		Suppressed int  `json:"suppressed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode receipt: %v (%s)", err, rec.Body.String())
	}
	if !receipt.Accepted || receipt.Suppressed != 1 {
		t.Fatalf("receipt = %+v, want accepted with suppressed=1 (the non-admin rule must be counted)", receipt)
	}

	userPage, err := svc.List(ctx, notify.ListQuery{Recipient: userUID})
	if err != nil {
		t.Fatalf("list normal user: %v", err)
	}
	if len(userPage.Records) != 0 {
		t.Fatalf("normal user received %d management record(s): %+v (管理告警默认仅面向管理员)", len(userPage.Records), userPage.Records)
	}
	// 管理员底线兜底:规则全被跳空后事实落在可证管理员站内记录。
	adminPage, err := svc.List(ctx, notify.ListQuery{Recipient: adminUID})
	if err != nil {
		t.Fatalf("list admin: %v", err)
	}
	if len(adminPage.Records) != 1 || adminPage.Records[0].Recipient != adminUID {
		t.Fatalf("admin floor rows = %+v, want one floor row for %s", adminPage.Records, adminUID)
	}
}

// TestManagementAlertAdminRuleStillFansOut:管理员的命中规则照常投递
// (渠道行而非底线行)——强读法不把管理员规则也挡掉。
func TestManagementAlertAdminRuleStillFansOut(t *testing.T) {
	_, mux, svc, adminUID, _ := alertsRoleFixture(t)
	ctx := context.Background()
	if _, err := svc.AddRule(ctx, notify.Rule{
		Name: "smart-to-admin", Recipient: adminUID, Channel: "webhook",
		Selector: notify.Selector{Severities: []string{string(notify.SeverityError)}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	rec := postManagementAlert(t, mux,
		`{"eventId":"evt-role-asm-2","incidentKey":"manager:smart:disk-02","kind":"ALERT","severity":"ERROR","subjectRef":"disk-/dev/sdb","reason":"SMART health degraded"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ingest = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	var receipt struct {
		Suppressed int `json:"suppressed"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &receipt)
	if receipt.Suppressed != 0 {
		t.Fatalf("suppressed = %d, want 0 (an admin rule must fan out)", receipt.Suppressed)
	}
	page, err := svc.List(ctx, notify.ListQuery{Recipient: adminUID})
	if err != nil {
		t.Fatalf("list admin: %v", err)
	}
	if len(page.Records) != 1 || page.Records[0].Channel != "webhook" {
		t.Fatalf("admin rows = %+v, want the rule row via the webhook channel", page.Records)
	}
}
