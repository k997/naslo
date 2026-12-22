package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// backup_test.go — §5.11 备份面的扫描互斥分诊钉测(naslo-9n2z0 腿②):
// 上游 500 体词("Cannot create a backup while a library scan is running",
// 实测逐字)是可行动分诊的事实源,但它不进客户端信封——分诊改读非 wire
// 载体(upstreamError 随错误结构化随行的体片段),不读客户端消息。腿①
// 把体词移出消息后,backup.go 原有的消息子串匹配已失效,本钉测修前红。
func TestCreateBackupScanRunningTriageReadsNonWireCarrier(t *testing.T) {
	identity := clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "dev", Version: "0.1.0"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"` + errScanRunning + `"}`))
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	oldW := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldW)

	e := controlPlane(srv.URL, srv.Client(), identity, "mgmt-key")
	_, err := e.CreateBackup(context.Background())
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("non-typed refusal: %v", err)
	}
	if ee.Code != errs.CodeDependencyBlocked {
		t.Fatalf("code = %s, want DEPENDENCY_BLOCKED", ee.Code)
	}
	// 分诊生效:可行动词在消息里(先等扫描结束),上游逐字句只进服务端日志。
	if !strings.Contains(ee.Message, "library scan") {
		t.Fatalf("scan-mutex triage lost the actionable refusal: %v", err)
	}
	if strings.Contains(ee.Message, errScanRunning) {
		t.Fatalf("client message carries the upstream body sentence: %q", ee.Message)
	}
	for k, v := range ee.Details {
		if strings.Contains(v, errScanRunning) {
			t.Fatalf("client detail %q carries the upstream body sentence: %q", k, v)
		}
	}
	if !strings.Contains(logBuf.String(), errScanRunning) {
		t.Fatalf("server log lost the upstream body: %q", logBuf.String())
	}
}
