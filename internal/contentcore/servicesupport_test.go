package contentcore

// servicesupport_test.go — support 收集协调子树(/api/v1/service/support,
// naslo-uhpp)的验收钉测:
//   - 门契约:与 storage/identity 子树同门——未接线部署 typed 404,接线
//     后缺头/错头 401,对头放行;
//   - 档位通道:level 走路径词进入收集;本域来源(version/health)按请
//     求档收集,条目 wire 形 = support.CollectedEntry 的 JSON 投影;
//     RedactedField 来源的 content 在收集侧定格为请求档的形态——通道上
//     只有最终形态(高敏形态低档不出现的钉用 RedactedField 的既有钉法
//     词形),RedactedField 本体不跨界;
//   - 出口合并的对端语义(Manager 侧钉测在 managercore):本面只回答
//     本域条目,绝不伪装整包。
//
// 全部走真实 builder + 真实 Collect 线(与 Build 同一条收集/三态/渲染
// 线)——协调面业务零复制,钉的是面与 wire。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/system"
	"naslo/internal/observe"
	"naslo/internal/sqlite"
	"naslo/internal/support"
)

// assembleSupportFace 构造挂进门后的完整服务面(与生产同一组合路径):
// 版本词给罐头,健康缓存给真缓存(无 Run 即无新鲜观察,health 来源如实
// 回 known=false——缺席词汇钉);storage/identity 前缀照常挂真实组合(本
// 文件不打它们)。extra 非空时 support 收集面改用注入 builder(档位通道
// 钉用)。
func assembleSupportFace(t *testing.T, extra *support.Builder) (*support.Builder, http.Handler) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	health := observe.NewCache[system.HealthSnapshot](
		system.NewHealthSource(system.NewCollector(system.Sources{}), nil), observe.Config{}, nil)
	builder := extra
	if builder == nil {
		builder = newCoreSupportBuilder("test-contentd", health)
	}
	gated := newServiceFace("test-shared-token", newServiceSupportCoordinationFace(builder,
		newServiceCoordinationFace(db, http.NotFoundHandler(), nil, nil)))
	return builder, gated
}

// doSupportService 是 support 子树的 HTTP 驱动(显式令牌头)。
func doSupportService(t *testing.T, h http.Handler, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set(ManagerServiceTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestServiceSupportNamespaceGate 钉门契约:未接线部署对 support 子树答
// BuildMux 兜底 typed 404;接线后缺头/错头 401(与 storage/identity 同门
// 同词),对头放行。
func TestServiceSupportNamespaceGate(t *testing.T) {
	unwired, _ := assembleCore(t)
	rec := doCore(t, unwired.Handler, http.MethodGet, "/api/v1/service/support/entries/basic", "", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("unwired support subtree → %d (body %s), want typed 404", rec.Code, rec.Body.String())
	}

	_, gated := assembleSupportFace(t, nil)
	recNoToken := doSupportService(t, gated, "/api/v1/service/support/entries/basic", "")
	if recNoToken.Code != http.StatusUnauthorized || !strings.Contains(recNoToken.Body.String(), `"UNAUTHORIZED"`) {
		t.Fatalf("no token → %d (body %s), want typed 401", recNoToken.Code, recNoToken.Body.String())
	}
	recBadToken := doSupportService(t, gated, "/api/v1/service/support/entries/basic", "wrong-token")
	if recBadToken.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token → %d, want 401 (the gate must not leak which part failed)", recBadToken.Code)
	}
	recUnknown := doSupportService(t, gated, "/api/v1/service/support/elsewhere", "test-shared-token")
	if recUnknown.Code != http.StatusNotFound {
		t.Fatalf("unknown coordination path → %d, want 404", recUnknown.Code)
	}
}

// TestServiceSupportEntriesWireShape 钉本域收集词形:条目名/三态/内容逐
// 字(版本词进 content;health 无新鲜观察如实 known=false——缺席词汇,
// 不造零值读数);档位词表外的路径答 typed 422。
func TestServiceSupportEntriesWireShape(t *testing.T) {
	_, gated := assembleSupportFace(t, nil)
	rec := doSupportService(t, gated, "/api/v1/service/support/entries/basic", "test-shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("entries basic: %d (body %s)", rec.Code, rec.Body.String())
	}
	var wire struct {
		Level   string `json:"level"`
		Entries []struct {
			Name    string         `json:"name"`
			Status  string         `json:"status"`
			Content map[string]any `json:"content"`
			Error   string         `json:"error"`
			Reason  string         `json:"reason"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode entries doc %q: %v", rec.Body.String(), err)
	}
	if wire.Level != "basic" {
		t.Fatalf("doc level = %q, want the requested level echoed", wire.Level)
	}
	if len(wire.Entries) != 2 {
		t.Fatalf("entries = %d, want version+health", len(wire.Entries))
	}
	byName := map[string]map[string]any{}
	for _, e := range wire.Entries {
		if e.Status != "ok" {
			t.Fatalf("entry %s status = %q, want ok", e.Name, e.Status)
		}
		byName[e.Name] = e.Content
	}
	if byName["version"]["version"] != "test-contentd" {
		t.Fatalf("version content = %+v, want the build version word", byName["version"])
	}
	if byName["health"]["known"] != false {
		t.Fatalf("health content = %+v, want the absent-vocabulary known=false", byName["health"])
	}

	recBad := doSupportService(t, gated, "/api/v1/service/support/entries/verbose", "test-shared-token")
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), `"SCHEMA_INVALID"`) {
		t.Fatalf("out-of-vocabulary level → %d (body %s), want typed 422", recBad.Code, recBad.Body.String())
	}
}

// TestServiceSupportEntriesRenderPerLevel 钉档位通道的脱敏 choke:含
// RedactedField 的来源在收集侧按请求档定格——basic 只有全隐形态,admin
// 见子网/basename 形态;RedactedField 本体不出现在任何档位的通道字节里
// (RedactedField 的既有钉法:形态词形逐字比对)。
func TestServiceSupportEntriesRenderPerLevel(t *testing.T) {
	extra := support.NewBuilder()
	extra.Register("hostfacts", func(context.Context, support.Level) (support.Content, error) {
		return support.Content{
			"stateDir": support.RedactPath("/var/lib/naslo/control.db"),
			"peer":     support.RedactIP("192.168.10.57"),
		}, nil
	})
	_, gated := assembleSupportFace(t, extra)

	recBasic := doSupportService(t, gated, "/api/v1/service/support/entries/basic", "test-shared-token")
	if recBasic.Code != http.StatusOK {
		t.Fatalf("entries basic: %d (body %s)", recBasic.Code, recBasic.Body.String())
	}
	basic := recBasic.Body.String()
	if !strings.Contains(basic, `"stateDir":"<path>"`) || !strings.Contains(basic, `"peer":"<ip>"`) {
		t.Fatalf("basic channel lacks the fully redacted forms:\n%s", basic)
	}
	for _, raw := range []string{"control.db", "192.168.10.57"} {
		if strings.Contains(basic, raw) {
			t.Fatalf("basic channel carries the admin-form fact %q", raw)
		}
	}

	recAdmin := doSupportService(t, gated, "/api/v1/service/support/entries/admin", "test-shared-token")
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("entries admin: %d (body %s)", recAdmin.Code, recAdmin.Body.String())
	}
	admin := recAdmin.Body.String()
	if !strings.Contains(admin, `"stateDir":"control.db"`) || !strings.Contains(admin, `"peer":"192.168.10.0/24"`) {
		t.Fatalf("admin channel lacks the finer forms:\n%s", admin)
	}
	if strings.Contains(admin, "/var/lib/naslo") {
		t.Fatalf("admin channel carries a raw path (only constructor forms may cross):\n%s", admin)
	}
}
