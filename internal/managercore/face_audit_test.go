package managercore

// face_audit_test.go — naslo-lbion 钉测:uty.7 的审计在线查看面(拆分时
// 从 cmd/nasd 丢失挂载点)必须在 nas-manager 上真实可达。判别腿用带令牌
// 的 admin 形状(无令牌的 present 探针先撞令牌门 401,判别不了内层 mux
// 的 404);读写回腿写一行 manager 自持库的真实审计行,经 HTTP 读回必须
// 逐字段一致——写面存在读面 404 就是本票的缺陷形态。

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
)

// TestAuditEventsFaceServesManagerRows:admin 令牌形状下 GET /api/v1/audit-events
// 读回本库真实审计行;USER 形状被 admin 门拒(403)。未挂载时内层 mux 答
// typed 404(令牌已过)——即红。
func TestAuditEventsFaceServesManagerRows(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler

	// 写一行 manager 自持库的真实审计词(与 wiring.go 电源守护腿同一词形)。
	if err := asm.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return audit.AppendTx(context.Background(), tx, audit.Event{
			Source: audit.SourceSystem, ActorID: "usr-admin123", Target: "host",
			Action: audit.ActionSystemPower, Result: audit.ResultOK,
			Details: map[string]string{"phase": "completed"},
		})
	}); err != nil {
		t.Fatalf("seed audit row: %v", err)
	}

	rec := doManager(t, h, http.MethodGet, "/api/v1/audit-events?limit=10", "", adminHeaders(), "")
	if rec.Code == http.StatusNotFound {
		t.Fatalf("GET /api/v1/audit-events → typed 404 behind the token gate (body %s): the audit read face is not mounted — naslo-lbion", rec.Body.String())
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audit-events: status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "system.power") {
		t.Fatalf("audit page does not carry the seeded system.power row: %s", rec.Body.String())
	}
	var page struct {
		Events []struct {
			Action  string            `json:"action"`
			Source  string            `json:"source"`
			ActorID string            `json:"actorId"`
			Target  string            `json:"target"`
			Result  string            `json:"result"`
			Details map[string]string `json:"details"`
		} `json:"events"`
		HasMore bool `json:"hasMore"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode audit page: %v (%s)", err, rec.Body.String())
	}
	found := false
	for _, ev := range page.Events {
		if ev.Action == "system.power" && ev.Source == "SYSTEM" && ev.ActorID == "usr-admin123" &&
			ev.Target == "host" && ev.Result == "OK" && ev.Details["phase"] == "completed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("seeded audit row not projected verbatim: %+v", page.Events)
	}

	// USER 形状被 admin 门拒(审计行含登录名等安全事实,uty.7 裁决)。
	recUser := doManager(t, h, http.MethodGet, "/api/v1/audit-events", "", userHeaders(), "")
	if recUser.Code == http.StatusNotFound {
		t.Fatalf("user probe hit 404 — face missing for the wrong reason")
	}
	if recUser.Code != http.StatusForbidden || !strings.Contains(recUser.Body.String(), "PERMISSION_DENIED") {
		t.Fatalf("user shape: status %d body %s, want 403 PERMISSION_DENIED", recUser.Code, recUser.Body.String())
	}
}
