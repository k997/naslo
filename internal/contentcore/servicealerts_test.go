package contentcore

// servicealerts_test.go — 管理面告警事实摄入子树验收(naslo-m4m6):
// 服务令牌门(缺失/错值 typed 401)、提交形状越界 400、合法事实 202 且
// 管理员底线行可被该管理员经通知列表读回、同 EventID 重放幂等。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/notify"
	"naslo/internal/sqlite"
)

func alertsFixture(t *testing.T) (*sqlite.DB, *notify.Service, http.Handler, string) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/alerts.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin, err := identity.CreateUser(t.Context(), db, identity.UserCreateSpec{Name: "admin", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	svc := notify.New(notify.Config{DB: db})
	mux := newServiceFace("test-shared-token", newServiceAlertsOverlay(db, svc, http.NotFoundHandler()))
	return db, svc, mux, admin.UID
}

func postAlert(t *testing.T, mux http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/service/alerts", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ManagerServiceTokenHeader, token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestServiceAlertsTokenGate(t *testing.T) {
	_, _, mux, _ := alertsFixture(t)
	body := `{"eventId":"evt-token-0001","incidentKey":"manager:smart:disk-01","kind":"ALERT","severity":"WARNING","subjectRef":"disk-01","reason":"degraded"}`
	if rec := postAlert(t, mux, "", body); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token = %d, want 401", rec.Code)
	}
	if rec := postAlert(t, mux, "wrong-token", body); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", rec.Code)
	}
}

func TestServiceAlertsSchemaGate(t *testing.T) {
	_, _, mux, _ := alertsFixture(t)
	rec := postAlert(t, mux, "test-shared-token", `{"eventId":"x"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("shape-violating fact = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if rec := postAlert(t, mux, "test-shared-token", `{not-json`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("undecodable body = %d, want 422", rec.Code)
	}
}

func TestServiceAlertsIngestAndIdempotentReplay(t *testing.T) {
	db, svc, mux, adminUID := alertsFixture(t)
	body := `{"eventId":"evt-ok-00000001","incidentKey":"manager:smart:disk-01","kind":"ALERT","severity":"WARNING","subjectRef":"disk-01","reason":"SMART health degraded","summary":"attributes degraded"}`
	rec := postAlert(t, mux, "test-shared-token", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("happy path = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Accepted bool `json:"accepted"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if !resp.Accepted {
		t.Fatalf("accepted flag false: %s", rec.Body.String())
	}
	page, err := svc.List(t.Context(), notify.ListQuery{Recipient: adminUID})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Records) != 1 {
		t.Fatalf("admin floor rows = %d, want 1", len(page.Records))
	}
	if page.Records[0].State != notify.StateSent || page.Records[0].Channel != "" {
		t.Fatalf("floor row = %+v, want SENT with empty channel", page.Records[0])
	}
	// 重放幂等:同 EventID 再投,列表仍恰一行。
	if rec := postAlert(t, mux, "test-shared-token", body); rec.Code != http.StatusAccepted {
		t.Fatalf("replay = %d, want 202", rec.Code)
	}
	page, _ = svc.List(t.Context(), notify.ListQuery{Recipient: adminUID})
	if len(page.Records) != 1 {
		t.Fatalf("replay created a second row (%d)", len(page.Records))
	}
	_ = db
}
