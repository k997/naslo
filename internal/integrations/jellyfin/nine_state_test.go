package jellyfin

// nine_state_test.go — README §9「错误和状态规范」九态表(227-237 行)的
// 注册表钉测(naslo-6xx.10)。表即注册表:九行 = 九个产品状态词 × errs
// 既有传输码 × 真实生产路径注入函数;任何状态没有可达注入路径就如实
// FAIL(不许造假路径)。每行断言三件套:
//
//	errs.Is(err, 码)                      — 码在 errs 既有的词表内(裁决:禁止 Declare 新码)
//	err.Details["mediaError"] == 状态词   — 九态词经 typed Details 透传(api 信封)
//	err.Code.HTTPStatus() == errs 词表固定值 — 码到 HTTP 状态的映射与词表一致,不逐点漂移
//
// 注入全部走生产路径(fakeUpstream 行为编排 / 关停上游 / 播种撤权事实 /
// 网关票过期),不经测试捷径;无吞态判据:每个注入命中的错误都必须带
// 状态词,裸错误(无 mediaError)在本表里视为吞态。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// establishedFixture 造"已初始化 + 已建立后端 session"的真实生产面
// (九态注入的公共前置:全部经 Service 公共动词,不走测试捷径)。
func establishedFixture(t *testing.T) *serviceFixture {
	t.Helper()
	fx := newServiceFixture(t)
	if _, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(context.Background(), "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	return fx
}

// initializedFixture 只初始化(无 session 建立需求的状态用)。
func initializedFixture(t *testing.T) *serviceFixture {
	t.Helper()
	fx := newServiceFixture(t)
	if _, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	return fx
}

// nineStates 是 §9 表 227-237 行的九个状态词(注册表的封闭词表)。
var nineStates = []string{
	stateBackendUnavailable,
	stateBackendAuthInvalid,
	stateMappingMissing,
	statePermissionDenied,
	stateLibraryUnavailable,
	stateBackendContractMismatch,
	stateOperationUncertain,
	stateResourceExpired,
	stateConfigurationDrift,
}

// TestJellyfinNineStateContract 是九态表的唯一注册表:新增第九态之外的
// 状态词,或删掉任一状态的可达注入路径,都在这里红。
func TestJellyfinNineStateContract(t *testing.T) {
	rows := []struct {
		state  string // §9 表状态词(注册表键)
		code   errs.Code
		status int // errs 词表对该码的固定 HTTP 状态
		why    string
		inject func(t *testing.T) error
	}{
		{
			state:  stateBackendUnavailable,
			code:   errs.CodeDependencyBlocked,
			status: http.StatusConflict,
			why:    "上游关停(连接拒绝)→ 数据面 UserViews 经 endpoint.call 拨号失败",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				fx.up.srv.Close() // 上游不可达(§9:后端不可达)
				_, err := fx.svc.MediaHome(context.Background(), sessAuth("naslo-sess-1"))
				return err
			},
		},
		{
			state:  stateBackendAuthInvalid,
			code:   errs.CodeDependencyBlocked,
			status: http.StatusConflict,
			why:    "上游对用户 token 应 401(真实机制 = 矩阵腿 B 禁用即 401,实测)→ upstreamError 归态;401 绝不透传成客户端 401",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/UserViews" {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					fx.up.serve(w, r)
				})
				_, err := fx.svc.MediaHome(context.Background(), sessAuth("naslo-sess-1"))
				return err
			},
		},
		{
			state:  stateMappingMissing,
			code:   errs.CodeNotFound,
			status: http.StatusNotFound,
			why:    "naslo session 无后端会话绑定 → store.GetSessionBinding 缺席(§2.1 解析链)",
			inject: func(t *testing.T) error {
				fx := initializedFixture(t)
				_, err := fx.svc.MediaHome(context.Background(), sessAuth("naslo-sess-absent"))
				return err
			},
		},
		{
			state:  statePermissionDenied,
			code:   errs.CodePermissionDenied,
			status: http.StatusForbidden,
			why:    "撤权事实在场 → sessionContextOf 的 revokedAccessGate(§4.3:150 入口关闭)",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				if _, err := fx.store.PutAccessRevocation(context.Background(), AccessRevocation{
					AppInstanceUID: fx.appUID, PrincipalUID: "principal-1", RevokedAt: nowStamp(testEpoch()),
				}); err != nil {
					t.Fatalf("seed revocation fact: %v", err)
				}
				_, err := fx.svc.MediaHome(context.Background(), sessAuth("naslo-sess-1"))
				return err
			},
		},
		{
			state:  stateLibraryUnavailable,
			code:   errs.CodeNotFound,
			status: http.StatusNotFound,
			why:    "库绑定缺席 → store.GetLibraryBinding(§5.5.1 绑定行是授权事实源)",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				_, err := fx.svc.MediaUpdateLibraryACL(context.Background(), sessAuth("naslo-sess-1"), "lib-absent", []string{"principal-1"})
				return err
			},
		},
		{
			state:  stateBackendContractMismatch,
			code:   errs.CodeDependencyBlocked,
			status: http.StatusConflict,
			why:    "上游报契约外版本 13.0.0 → ProbeInstance 版本契约钉(README §10.1 逐字;健康通过也不得标记兼容)",
			inject: func(t *testing.T) error {
				fx := newServiceFixture(t)
				fx.up.setProbeVersion("13.0.0")
				_, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, "")
				return err
			},
		},
		{
			state:  stateOperationUncertain,
			code:   errs.CodeOperationUncertain,
			status: http.StatusServiceUnavailable,
			why:    "后端策略写 500 → syncDisabled 三态 UNCERTAIN(§4.3:153 隔离保持,不盲重试)",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				if _, err := fx.store.GetUserMapping(context.Background(), fx.appUID, "principal-1"); err != nil {
					t.Fatalf("mapping: %v", err)
				}
				fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/Policy") {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					fx.up.serve(w, r)
				})
				return fx.svc.RevokeAccess(context.Background(), fx.appUID, "principal-1")
			},
		},
		{
			state:  stateResourceExpired,
			code:   errs.CodeNotFound,
			status: http.StatusNotFound,
			why:    "网关 ticket 过期 → Gateway.lookup 缺席(§5.8 ticket 短期有效;时钟推进注入)",
			inject: func(t *testing.T) error {
				fx := establishedFixture(t)
				gw := fx.svc.Gateway()
				id, err := gw.IssueTicket(PlaybackDecision{
					Method: "DirectPlay", UpstreamPath: "/Videos/x/stream", PlaySessionID: "ps-1",
				}, "naslo-sess-1", "principal-1", fx.appUID, "ref-1")
				if err != nil {
					t.Fatalf("issue ticket: %v", err)
				}
				gw.now = func() time.Time { return time.Now().Add(2 * ticketTTL) } // 过期
				req := httptest.NewRequest(http.MethodGet, gw.prefix+id, nil)
				return gw.ServeResource(context.Background(), httptest.NewRecorder(), req, "naslo-sess-1", "principal-1")
			},
		},
		{
			state:  stateConfigurationDrift,
			code:   errs.CodeDependencyBlocked,
			status: http.StatusConflict,
			why:    "Quick Connect 被外部关闭 → EstablishSession typed drift 拒绝(矩阵腿 A 同判据;绝不回退管理员会话)",
			inject: func(t *testing.T) error {
				fx := initializedFixture(t) // fakeUpstream 缺省 qcEnabled=false = 外部关闭态
				return fx.svc.EstablishSession(context.Background(), "naslo-sess-1", "principal-1", "Alice")
			},
		},
	}

	// 注册表完整性:恰好覆盖九个状态词,无缺、无重、无表外词。
	if len(rows) != len(nineStates) {
		t.Fatalf("nine-state registry has %d rows, want %d", len(rows), len(nineStates))
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.state] {
			t.Fatalf("state %s registered twice", row.state)
		}
		seen[row.state] = true
	}
	for _, want := range nineStates {
		if !seen[want] {
			t.Fatalf("state %s has no row in the registry (README §9 表 227-237)", want)
		}
	}

	for _, row := range rows {
		row := row
		t.Run(row.state, func(t *testing.T) {
			err := row.inject(t)
			if err == nil {
				t.Fatalf("state %s has no reachable injection path (表即注册表,如实 FAIL)", row.state)
			}
			if !errs.Is(err, row.code) {
				t.Fatalf("state %s: code = %v, want %s (errs 既有词表)", row.state, err, row.code)
			}
			if got := mediaState(err); got != row.state {
				t.Fatalf("state %s: Details[mediaError] = %q, want the state word (无状态词 = 吞态)", row.state, got)
			}
			var e *errs.Error
			if !errors.As(err, &e) {
				t.Fatalf("state %s: not a typed error: %T", row.state, err)
			}
			if got := e.Code.HTTPStatus(); got != row.status {
				t.Fatalf("state %s: HTTP status = %d, want %d (errs 词表固定映射)", row.state, got, row.status)
			}
			// backend_auth_invalid 的专项红线:客户端 naslo 会话本身是好
			// 的,上游凭据失效绝不能以 401 浮出。
			if row.state == stateBackendAuthInvalid && e.Code.HTTPStatus() == http.StatusUnauthorized {
				t.Fatalf("state %s: upstream auth failure leaked as client 401", row.state)
			}
		})
	}
}
