package contentcore

// serviceprotocolcredential_test.go — 协议凭据供给事实记账端点
// (/api/v1/service/sharing/protocol-credential)的验收钉测(naslo-rfi4y)。
// 面存在的理由是 Manager 进程执行的 SFTP 账号供给需要把供给事实记回
// Core 的 identity_protocol_credentials(PROTOCOL 臂发射门的事实源):
// 这里钉「PROTOCOL 名记账、USER 名/缺席名如实无事可记」「协议词门(SMB
// 不开通道记账)」「服务令牌门」四条,记账域语义本身由 identity 域测试
// (protocol_test.go)钉。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
)

// postProtocolCredential 驱动记账端点(服务令牌头 + JSON 体)。
func postProtocolCredential(t *testing.T, h http.Handler, path, token, body string) *httptest.ResponseRecorder {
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

// recordedFlag 读记账应答的 recorded 投影。
func recordedFlag(t *testing.T, rec *httptest.ResponseRecorder) bool {
	t.Helper()
	var doc struct {
		Recorded bool `json:"recorded"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("recorded reply %q is not the pinned envelope: %v", rec.Body.String(), err)
	}
	return doc.Recorded
}

// TestServiceProtocolCredentialRecordsSFTPAccount:PROTOCOL 主体按名记账
// ——recorded=true,行经 identity 发射门可读;重复记账幂等(每 (主体,
// 协议) 至多一行,upsert 覆盖)。
func TestServiceProtocolCredentialRecordsSFTPAccount(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	bot := mustProtocolAccount(t, db, "sftp-bot", 4201, 4201)

	h := newServiceFace("test-shared-token", newServiceProtocolCredentialFace(db))
	body := `{"protocol":"SFTP","name":"sftp-bot"}`
	rec := postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", "test-shared-token", body)
	if rec.Code != http.StatusOK || !recordedFlag(t, rec) {
		t.Fatalf("record: %d %s, want 200 recorded=true", rec.Code, rec.Body.String())
	}
	accounts, err := identity.ListProtocolAccounts(ctx, db, identity.ProtocolSFTP)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 || accounts[0].UID != bot.UID {
		t.Fatalf("sftp protocol accounts = %+v, want exactly %s", accounts, bot.UID)
	}
	// 重复记账:幂等覆盖,不产生第二行。
	rec = postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", "test-shared-token", body)
	if rec.Code != http.StatusOK || !recordedFlag(t, rec) {
		t.Fatalf("re-record: %d %s, want 200 recorded=true", rec.Code, rec.Body.String())
	}
	accounts, err = identity.ListProtocolAccounts(ctx, db, identity.ProtocolSFTP)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 {
		t.Fatalf("sftp protocol accounts after re-record = %+v, want exactly one row (upsert)", accounts)
	}
}

// TestServiceProtocolCredentialNothingToRecord:USER 名与缺席名都是决定性
// 「无事可记」(recorded=false,200)——USER 臂的发射不需要供给事实,缺
// 席名不可能出现在授权行派生集;两者都不产生行。
func TestServiceProtocolCredentialNothingToRecord(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	mustUser(t, db, "alice")

	h := newServiceFace("test-shared-token", newServiceProtocolCredentialFace(db))
	for _, name := range []string{"alice", "no-such-name"} {
		rec := postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", "test-shared-token",
			fmt.Sprintf(`{"protocol":"SFTP","name":%q}`, name))
		if rec.Code != http.StatusOK {
			t.Fatalf("record %q: %d %s, want 200", name, rec.Code, rec.Body.String())
		}
		if recordedFlag(t, rec) {
			t.Fatalf("record %q: recorded=true, want the decisive nothing-to-record answer", name)
		}
	}
	accounts, err := identity.ListProtocolAccounts(ctx, db, identity.ProtocolSFTP)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 0 {
		t.Fatalf("sftp protocol accounts = %+v, want empty (nothing was recorded)", accounts)
	}
}

// TestServiceProtocolCredentialProtocolWordGate:协议词门——SMB 的记账在
// Core 编排链内直调,不经本通道;给 SMB 开通道记账 = 无宿主效应的第二写
// 入口。词表外词形同理 fail-closed。
func TestServiceProtocolCredentialProtocolWordGate(t *testing.T) {
	db := mustOpenCoreDB(t)
	mustProtocolAccount(t, db, "smb-bot", 4202, 4202)

	h := newServiceFace("test-shared-token", newServiceProtocolCredentialFace(db))
	for _, protocol := range []string{"SMB", "WEBDAV", "FTP"} {
		rec := postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", "test-shared-token",
			fmt.Sprintf(`{"protocol":%q,"name":"smb-bot"}`, protocol))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "SCHEMA_INVALID") {
			t.Fatalf("record %s: %d %s, want the typed protocol-word refusal", protocol, rec.Code, rec.Body.String())
		}
	}
	accounts, err := identity.ListProtocolAccounts(t.Context(), db, identity.ProtocolSMB)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 0 {
		t.Fatalf("smb protocol accounts = %+v, want empty (the channel must not record SMB)", accounts)
	}
}

// TestServiceProtocolCredentialRefusals:名字缺席与畸形体的形状拒绝。
func TestServiceProtocolCredentialRefusals(t *testing.T) {
	db := mustOpenCoreDB(t)
	h := newServiceFace("test-shared-token", newServiceProtocolCredentialFace(db))
	for name, body := range map[string]string{
		"empty name":   `{"protocol":"SFTP","name":"  "}`,
		"missing name": `{"protocol":"SFTP"}`,
		"bad json":     `{"protocol":`,
	} {
		rec := postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", "test-shared-token", body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), string(errs.CodeSchemaInvalid)) {
			t.Fatalf("%s: %d %s, want typed 422", name, rec.Code, rec.Body.String())
		}
	}
}

// TestServiceProtocolCredentialTokenGate:记账端点同样在服务令牌门内——
// 缺/错令牌 401,对令牌才进端点。
func TestServiceProtocolCredentialTokenGate(t *testing.T) {
	db := mustOpenCoreDB(t)
	h := newServiceFace("test-shared-token", newServiceProtocolCredentialFace(db))
	for _, token := range []string{"", "wrong-token"} {
		rec := postProtocolCredential(t, h, "/api/v1/service/sharing/protocol-credential", token,
			`{"protocol":"SFTP","name":"sftp-bot"}`)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: %d %s, want 401 at the service gate", token, rec.Code, rec.Body.String())
		}
	}
}
