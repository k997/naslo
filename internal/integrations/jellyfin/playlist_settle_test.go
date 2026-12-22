package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestWaitForSettledInjectedSlowReadbackEventuallySettles(t *testing.T) {
	// 收口窗注入 2s(生产默认 15s;playlist.go 测试缝):钉测语义不变
	// ——注入读面在窗内才收敛,收口必须等到稳定收敛而不是早退——只是
	// 时间量级从 10.5s/15s 压到 0.8s/2s(naslo-keig)。
	restore := swapCollectionMembershipSettleWindowForTest(2 * time.Second)
	defer restore()
	visibleAt := time.Now().Add(800 * time.Millisecond)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []map[string]string{{"Id": "second"}}
		if !time.Now().Before(visibleAt) {
			items = []map[string]string{{"Id": "feature"}, {"Id": "second"}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": len(items)})
	}))
	defer server.Close()
	sc := sessionContext{
		mapping: UserMapping{BackendUserID: "u1"},
		user:    endpoint{baseURL: server.URL, auth: `MediaBrowser Token="test-user"`, client: server.Client()},
	}
	service := &Service{}
	err := service.settleCollectionMembership(context.Background(), sc, "coll-probe", []string{"feature", "second"})
	if err != nil {
		if remaining := time.Until(visibleAt); remaining > 0 {
			time.Sleep(remaining)
		}
		observed, observeErr := sc.user.Items(context.Background(), sc.mapping.BackendUserID, ItemsQuery{ParentID: "coll-probe"})
		visible := observeErr == nil && observed.TotalRecordCount == 2
		stack := make([]byte, 1<<20)
		n := runtime.Stack(stack, true)
		t.Fatalf("FAIL: delayed user-face membership eventually settled but operation returned early: visible=%t observeErr=%v err=%v\ngoroutine dump:\n%s",
			visible, observeErr, err, stack[:n])
	}
}

// TestWaitForSettledInjectedHoldBeyondWindowIsUncertain — naslo-e1tr 窗外钉:
// 用户面读回被钉在收敛前形态超过收口窗(collectionMembershipSettleWindow
// +500ms;并行压载把上游用户面传播拉伸超窗的确定性等价物)时,收口在
// 窗耗尽处诚实报 OPERATION_UNCERTAIN 并携带窗口词形(场红签名
// "read-back did not settle within 15s",生产默认窗 15s),预算全部花在
// 观察上(elapsed ≥ 窗),不早退、不谎报成功。窗口词形断言引用的是
// collectionMembershipSettleWindow 本身,与本钉注入的小窗(playlist.go
// 测试缝,2s;naslo-keig)自动一致。与上一钉(窗内 0.8s 收敛 → 绿)合成
// 窗口语义钉对:场内再见此签名 = 传播超窗(环境预算事实),不是收口
// 逻辑缺陷;修前红逐字见 testdata/naslo-e1tr-injected-red.log。
func TestWaitForSettledInjectedHoldBeyondWindowIsUncertain(t *testing.T) {
	restore := swapCollectionMembershipSettleWindowForTest(2 * time.Second)
	defer restore()
	visibleAt := time.Now().Add(collectionMembershipSettleWindow + 500*time.Millisecond)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []map[string]string{} // 收敛前:初始成员资格在用户面缺席
		if !time.Now().Before(visibleAt) {
			items = []map[string]string{{"Id": "feature"}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": len(items)})
	}))
	defer server.Close()
	sc := sessionContext{
		mapping: UserMapping{BackendUserID: "u1"},
		user:    endpoint{baseURL: server.URL, auth: `MediaBrowser Token="test-user"`, client: server.Client()},
	}
	service := &Service{}
	t0 := time.Now()
	err := service.settleCollectionMembership(context.Background(), sc, "coll-e1tr", []string{"feature"})
	elapsed := time.Since(t0)
	if !isCode(err, errs.CodeOperationUncertain) {
		t.Fatalf("hold beyond the window: err=%v, want typed OPERATION_UNCERTAIN", err)
	}
	if want := fmt.Sprintf("read-back did not settle within %s", collectionMembershipSettleWindow); !strings.Contains(err.Error(), want) {
		t.Fatalf("uncertain message lost the window signature %q: %v", want, err)
	}
	if elapsed < collectionMembershipSettleWindow {
		t.Fatalf("settle gave up at %v, before the %s observation budget was spent", elapsed, collectionMembershipSettleWindow)
	}
}

// TestWaitForSettledUpstreamDeathIsTypedAndImmediate 钉死读回轮询的 typed
// 分型(naslo-8hp5;85y0 同族语义在 jellyfin 面的 tripwire):窗口内读回
// 撞上确定性环境死亡(拒连)时,按 transport 错误立即 typed 上抛
// (DEPENDENCY_BLOCKED/backend_unavailable),不得当作"尚未收敛"烧满窗、
// 更不得折成 OPERATION_UNCERTAIN(那是"上游存活但慢"的专属词形)。慢而
// 活 → 窗口到期 UNCERTAIN(上一钉);死 → 立即报环境死亡(本钉)。两钉
// 合起来锁住 waitForSettledWithWindow 的三态诚实分型,回归即红。
func TestWaitForSettledUpstreamDeathIsTypedAndImmediate(t *testing.T) {
	// 占位后立刻关闭:地址存在但永拒连 = 容器退场后的确定性死形。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	sc := sessionContext{
		mapping: UserMapping{BackendUserID: "u1"},
		user: endpoint{baseURL: "http://" + addr, auth: `MediaBrowser Token="test-user"`,
			client: &http.Client{Timeout: 2 * time.Second}},
	}
	service := &Service{}
	t0 := time.Now()
	err = service.settleCollectionMembership(context.Background(), sc, "coll-dead", []string{"feature"})
	elapsed := time.Since(t0)
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendUnavailable {
		t.Fatalf("dead upstream during member-set read-back: err=%v state=%s, want typed %s/%s",
			err, mediaState(err), errs.CodeDependencyBlocked, stateBackendUnavailable)
	}
	if errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("dead upstream misreported as OPERATION_UNCERTAIN: %v", err)
	}
	if elapsed >= 5*time.Second {
		t.Fatalf("dead upstream read-back burned the settle window for %v; want immediate typed report", elapsed)
	}
}
