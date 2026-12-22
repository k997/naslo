package contentcore

// dupefind_wiring_test.go — naslo-wwap8 钉测:dupefind 扫描 kind
// (files.dupefind.scan)必须经生产装配注册到 operation runner。域测试
// (internal/domain/files/dupefind_test.go)自行调用 RegisterDupefindKind,
// 域绿不证明生产 wiring 注册过——漏注册时 runner.Submit 照常落 queued 行,
// claim loop 按「queued + unregistered kind → interrupted(永不能执行)」
// 封存(internal/operation/runner.go),桌面功能整体死在装配层。本测试走
// 真实 Build + 真实 HTTP:提交扫描 → 轮询操作面到终态 → 必须是 succeeded
// 且产出真实分组(两个同字节文件成一组),interrupted 即红。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
)

// pollOperationTerminal 轮询 /api/v1/operations/{uid} 直到终态,返回终态
// state 词汇。超时返回空串(调用方按失败处理)。
func pollOperationTerminal(t *testing.T, h http.Handler, cookies []*http.Cookie, uid string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		rec := doCore(t, h, http.MethodGet, "/api/v1/operations/"+uid, "", cookies)
		if rec.Code != http.StatusOK {
			t.Fatalf("operations get %s: status %d body %s", uid, rec.Code, rec.Body.String())
		}
		var view struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatalf("decode operation view: %v (%s)", err, rec.Body.String())
		}
		switch view.State {
		case "succeeded", "failed", "cancelled", "interrupted":
			return view.State
		}
		time.Sleep(50 * time.Millisecond)
	}
	return ""
}

func TestDupefindScanWiredThroughProductionAssembly(t *testing.T) {
	// 自建装配而非复用 assembleCore:本测试要 Start(claim loop 真跑),
	// LAN beacon 会真绑 8090——显式关断,不与宿主/并行测试抢单播端口。
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir: dir, Version: "test-core",
		LANDiscovery: LANDiscoveryWiring{Disabled: true},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	// Start 启动 operation runner 的 claim loop(Build 只组装)。不 Start
	// 的话提交的扫描行永远停在 queued——那测的是装配缺口之外的另一件
	// 事(测试基建),不是生产形态。
	serveCtx, serveCancel := context.WithCancel(context.Background())
	defer serveCancel()
	if err := asm.Start(serveCtx); err != nil {
		t.Fatalf("assembly start: %v", err)
	}
	h := asm.Handler
	cookies := coreWizard(t, asm)

	// 登记根并放置两个同字节文件 + 一个独一文件:扫描真执行才有可断言的
	// 分组事实(写后必观察——不拿空根的平凡成功充当接线证明)。
	rootDir := filepath.Join(dir, "dupe")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("duplicate payload\n")
	if err := os.WriteFile(filepath.Join(rootDir, "a.bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "b copy.bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "unique.bin"), []byte("different bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootUID := registerRoot(t, h, cookies, "dupe-root", rootDir)

	// 提交扫描(生产幂等键门:必填)。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/dupefind/scans",
		strings.NewReader(fmt.Sprintf(`{"rootIds":[%q]}`, rootUID)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderIdempotencyKey, "wiring-dupefind-1")
	for _, c := range cookies {
		req.AddCookie(c)
		if c.Name == api.CSRFCookieName {
			req.Header.Set(api.CSRFHeaderName, c.Value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("dupefind submit: status %d body %s", rec.Code, rec.Body.String())
	}
	var submitted struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &submitted); err != nil || submitted.UID == "" {
		t.Fatalf("dupefind submit body: %v (%s)", err, rec.Body.String())
	}

	// 终态必须 succeeded:未注册 kind 的装配缺陷在此呈现为 interrupted。
	state := pollOperationTerminal(t, h, cookies, submitted.UID)
	if state != "succeeded" {
		t.Fatalf("dupefind scan terminal state = %q, want succeeded (interrupted = production wiring never registered files.dupefind.scan)", state)
	}

	// 分组读面:恰好一组、两个成员(接线+扫描语义双证明)。
	recGroups := doCore(t, h, http.MethodGet, "/api/v1/files/dupefind/scans/"+submitted.UID+"/groups", "", cookies)
	if recGroups.Code != http.StatusOK {
		t.Fatalf("dupefind groups: status %d body %s", recGroups.Code, recGroups.Body.String())
	}
	var groups struct {
		Groups []struct {
			Seq   int64 `json:"seq"`
			Count int64 `json:"count"`
		} `json:"groups"`
		Complete bool `json:"complete"`
	}
	if err := json.Unmarshal(recGroups.Body.Bytes(), &groups); err != nil {
		t.Fatalf("decode groups: %v (%s)", err, recGroups.Body.String())
	}
	if !groups.Complete || len(groups.Groups) != 1 || groups.Groups[0].Count != 2 {
		t.Fatalf("dupefind groups = %+v, want exactly one group of two members", groups)
	}
}
