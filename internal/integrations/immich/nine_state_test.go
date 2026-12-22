package immich

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

// nine_state_test.go — 九态契约注册表(naslo-6xx.10;README §9「错误和
// 状态规范」)。表即注册表:每行 {状态词, errs 码, 注入函数或缺席依
// 据},注入一律经真实生产路径(生命周期:开通 → 建立会话 → 数据/控制
// 面调用;撤销腿走既有 RevokeAccess 契约),断言三件事一致:
//
//	errs.Is(err, 行.码)  &&  err.Details["photosError"] == 行.词  &&
//	err.Code.HTTPStatus() == 行.固定状态
//
// 码一律既有 errs 词表(naslo-6xx.10 裁决:状态词是产品词汇,走 Details;
// 不 Declare 新码)。测试里词与码用字面量对照,不用包内常量——钉测独立
// 于被钉对象,常量拼错在这里红。

// nineStateRow 是九态表的一行。basis 非空 = 契约缺席行(不得携带注入)。
type nineStateRow struct {
	word   string    // README §9 状态词(Details["photosError"])
	code   errs.Code // 传输码(既有词表)
	status int       // errs 固定 HTTP 状态(与码绑定,不随调用点漂移)
	basis  string    // 契约缺席依据(逐字,可回查)
	inject func(t *testing.T, svc *Service, up *upstreamStub) error
}

// lifecycle 开通映射并建立 naslo session(全部经真实生产路径)。
func lifecycle(t *testing.T, svc *Service, sessionID string) {
	t.Helper()
	if _, err := svc.EnsureUser(context.Background(), "prn-1", "Principal"); err != nil {
		t.Fatalf("ensure user: %v", err)
	}
	if err := svc.EstablishSession(context.Background(), sessionID, "prn-1"); err != nil {
		t.Fatalf("establish session: %v", err)
	}
}

// nineStateTable 是 immich/photos 的九态注册表(与 jellyfin 的 mediaError
// 同形不同码不共享,README §12)。
var nineStateTable = []nineStateRow{
	{
		// 数据/控制面拨号失败:上游httptest 关停后真实数据面调用
		// 拨号拒 → 策展面 "…is unreachable" 族 → DEPENDENCY_BLOCKED + 词。
		word:   "backend_unavailable",
		code:   errs.CodeDependencyBlocked,
		status: 409,
		inject: func(t *testing.T, svc *Service, up *upstreamStub) error {
			lifecycle(t, svc, "naslo-sess-1")
			up.srv.Close() // 上游下线:此后数据面拨号必拒
			_, err := svc.PhotosTimelineBuckets(context.Background(), sessAuth("naslo-sess-1"))
			return err
		},
	},
	{
		// 上游 401(数据面 bearer 与管理面 x-api-key 同拒):失效的是本方
		// 密封落库的后端凭据 → DEPENDENCY_BLOCKED + 词,不透传成客户端
		// 401(status 断言 409 即钉死这一点,README §8)。
		word:   "backend_auth_invalid",
		code:   errs.CodeDependencyBlocked,
		status: 409,
		inject: func(t *testing.T, svc *Service, up *upstreamStub) error {
			ctx := context.Background()
			lifecycle(t, svc, "naslo-sess-1")
			up.setFailAuth(true)
			// 数据面(用户 bearer)先钉:
			if _, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1")); !isAuthInvalid(t, err) {
				t.Fatalf("data-plane 401 passthrough = %v, want DEPENDENCY_BLOCKED + backend_auth_invalid", err)
			}
			// 控制面(管理 key)后钉,返回给表断言:
			_, err := svc.PhotosLibraries(ctx, sessAuth("naslo-sess-1"))
			return err
		},
	},
	{
		// 无绑定的 naslo session = "还没有照片后端 session"的诚实缺席。
		word:   "mapping_missing",
		code:   errs.CodeNotFound,
		status: 404,
		inject: func(t *testing.T, svc *Service, _ *upstreamStub) error {
			_, err := svc.PhotosTimelineBuckets(context.Background(), sessAuth("naslo-sess-unbound"))
			return err
		},
	},
	{
		// 撤销使用权门(README §4.3:150):撤销事实已写、绑定尚存的可达
		// 态 → typed PERMISSION_DENIED + 词(入口关闭)。
		word:   "permission_denied",
		code:   errs.CodePermissionDenied,
		status: 403,
		inject: func(t *testing.T, svc *Service, _ *upstreamStub) error {
			ctx := context.Background()
			lifecycle(t, svc, "naslo-sess-1")
			if _, err := svc.store.PutAccessRevocation(ctx, AccessRevocation{
				AppInstanceUID: "app-1",
				PrincipalUID:   "prn-1",
				RevokedAt:      nowStamp(svc.now()),
			}); err != nil {
				t.Fatalf("put revocation fact: %v", err)
			}
			_, err := svc.PhotosTimelineBuckets(ctx, sessAuth("naslo-sess-1"))
			return err
		},
	},
	{
		// albums/libraries 面被点名资源缺席(上游 404)→ NOT_FOUND + 词。
		word:   "library_unavailable",
		code:   errs.CodeNotFound,
		status: 404,
		inject: func(t *testing.T, svc *Service, _ *upstreamStub) error {
			lifecycle(t, svc, "naslo-sess-1")
			_, err := svc.PhotosAlbum(context.Background(), sessAuth("naslo-sess-1"), "alb-missing")
			return err
		},
	},
	{
		// 契约形状漂移:上游 200 但体非钉定形状(对象冒充数组)→ 策展面
		// "not the pinned contract shape" 族 → DEPENDENCY_BLOCKED + 词。
		word:   "backend_contract_mismatch",
		code:   errs.CodeDependencyBlocked,
		status: 409,
		inject: func(t *testing.T, svc *Service, up *upstreamStub) error {
			lifecycle(t, svc, "naslo-sess-1")
			up.setFailShape(true)
			_, err := svc.PhotosTimelineBuckets(context.Background(), sessAuth("naslo-sess-1"))
			return err
		},
	},
	{
		// 撤销后端腿不可确认(README §4.3:153):naslo 侧隔离成立、后端
		// 撤全部 session 上游 500 → typed OPERATION_UNCERTAIN + 词。
		word:   "operation_uncertain",
		code:   errs.CodeOperationUncertain,
		status: 503,
		inject: func(t *testing.T, svc *Service, up *upstreamStub) error {
			lifecycle(t, svc, "naslo-sess-1")
			up.setFailRevokeAll(true)
			return svc.RevokeAccess(context.Background(), "app-1", "prn-1")
		},
	},
	{
		// naslo-x547 删除无生产消费者的 Photos ticket 路由;通用九态
		// 客户端兼容词保留(README §9/QNA 07 I.2),不再伪造生产注入。
		word:   "resource_expired",
		code:   errs.CodeNotFound,
		status: 404,
		basis:  "naslo-x547;immich.md §6.6/§6.15:Photos 按 asset ID 与固定资源类型取流,无资源 ticket;README §9 保留客户端九态兼容识别",
	},
	{
		// §6.3 基线运行时比对(naslo-6xx.13):实测初始化门(无凭据契约
		// 探针,ObserveServerConfig)与登记 setup 基线在 EstablishSession
		// 门上裁决(baseline.go SetupGateDrift)——closed 登记基线下实测
		// 门重开(实例被重置/换库/指向别一实例)→ typed DEPENDENCY_
		// BLOCKED + 词(README §4.4:drift 破坏认证前提即拒绝,不折算成
		// backend_auth_invalid;与 jellyfin EstablishSession 能力门/
		// VerifyInstance 身份不连续的 drift 词同语义,各自实现)。
		word:   "configuration_drift",
		code:   errs.CodeDependencyBlocked,
		status: 409,
		inject: func(t *testing.T, svc *Service, up *upstreamStub) error {
			ctx := context.Background()
			lifecycle(t, svc, "naslo-sess-1") // 已映射主体,重建立走真实生产路径
			up.setSetupGate(false)            // 实测门回归:isInitialized=false vs closed
			return svc.EstablishSession(ctx, "naslo-sess-drift", "prn-1")
		},
	},
}

// isAuthInvalid 钉 backend_auth_invalid 的折算形状(码 + 词)。
func isAuthInvalid(t *testing.T, err error) bool {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return errs.Is(err, errs.CodeDependencyBlocked) && e.Details["photosError"] == "backend_auth_invalid"
}

// TestImmichNineStateContract 是九态注册表的契约测试:每行经真实生产路
// 径注入,断言码、词、固定 HTTP 状态三者一致;缺席行只登记依据。
func TestImmichNineStateContract(t *testing.T) {
	for _, row := range nineStateTable {
		row := row
		t.Run(row.word, func(t *testing.T) {
			if row.basis != "" {
				if row.inject != nil {
					t.Fatalf("nine-state row %s carries an injection but claims contract absence", row.word)
				}
				t.Logf("契约缺席(不造假路径):%s", row.basis)
				return
			}
			svc, up, _ := newTestService(t)
			err := row.inject(t, svc, up)
			var e *errs.Error
			if !errors.As(err, &e) {
				t.Fatalf("injection error is not typed: %v", err)
			}
			if !errs.Is(err, row.code) {
				t.Fatalf("photosError=%s: code = %s, want %s", row.word, e.Code, row.code)
			}
			if got := e.Details["photosError"]; got != row.word {
				t.Fatalf("Details[photosError] = %q, want %q", got, row.word)
			}
			if got := e.Code.HTTPStatus(); got != row.status {
				t.Fatalf("photosError=%s: HTTP status = %d, want %d (固定映射漂移)", row.word, got, row.status)
			}
		})
	}
}

// TestDependencyWordPrefersStructuredTriageKey 钉 naslo-semx1 ⑤的两轨
// 分类契约:结构化分诊键(Details[photosErrorKey] 随错误结构化随行的九
// 态词)优先于观测消息子串族,子串族保留为尚无键的存量发射(策展客户
// 端 control.go/init.go 措辞族)的兼容回退——键轨上线后策展面措辞漂移
// 不再能改变分类。
func TestDependencyWordPrefersStructuredTriageKey(t *testing.T) {
	// 键轨:消息不含任何子串族,分诊键照折——键轨存在的意义。
	keyed := errs.E(errs.CodeDependencyBlocked, "immich probe answered off the recorded baseline",
		photosErrorKey, photosBackendUnavailable)
	if got := dependencyWord(keyed); got != photosBackendUnavailable {
		t.Fatalf("keyed triage = %q, want backend_unavailable (key must classify without message substrings)", got)
	}
	keyedShape := errs.E(errs.CodeDependencyBlocked, "immich probe answered off the recorded baseline",
		photosErrorKey, photosBackendContractMismatch)
	if got := dependencyWord(keyedShape); got != photosBackendContractMismatch {
		t.Fatalf("keyed triage = %q, want backend_contract_mismatch", got)
	}
	// 键优先于消息:键与消息子串同时在场且指向不同词,键赢(分诊键是发
	// 射点的结构化陈述,消息只是观测叙述)。
	disagree := errs.E(errs.CodeDependencyBlocked, "immich /api/x is unreachable: dial tcp refused",
		photosErrorKey, photosBackendContractMismatch)
	if got := dependencyWord(disagree); got != photosBackendContractMismatch {
		t.Fatalf("key must outrank the message family: got %q", got)
	}
	// 依赖域之外的键词不由本折算面采信(码域不匹配的键词是发射点 bug,
	// 不在这里洗白)。
	foreignDomain := errs.E(errs.CodeDependencyBlocked, "immich probe answered off the recorded baseline",
		photosErrorKey, photosPermissionDenied)
	if got := dependencyWord(foreignDomain); got != "" {
		t.Fatalf("non-dependency keyed word = %q, want wordless", got)
	}
	// 回退轨:无键错误仍按消息子串族折算(存量发射;措辞漂移在上方九态
	// 注入用例经真实生产路径红)。
	if got := dependencyWord(errs.E(errs.CodeDependencyBlocked,
		"immich /api/x is unreachable: dial tcp refused")); got != photosBackendUnavailable {
		t.Fatalf("substring fallback broken: %q", got)
	}
	if got := dependencyWord(errs.E(errs.CodeDependencyBlocked,
		`immich /api/x response is not the pinned contract shape: HTTP 200, body "[]"`)); got != photosBackendContractMismatch {
		t.Fatalf("substring fallback broken: %q", got)
	}
	// 键词词表外 + 无子串消息 = 无词(裸码如实上抛,与 5xx 族同形)。
	if got := dependencyWord(errs.E(errs.CodeDependencyBlocked, "immich refused /api/x: HTTP 502",
		photosErrorKey, "wide-open")); got != "" {
		t.Fatalf("foreign keyed word without family message must stay wordless: %q", got)
	}
	// 键词词表外 + 有子串消息 = 回退轨照折(键不采信不阻断回退)。
	junk := errs.E(errs.CodeDependencyBlocked, "immich /api/x is unreachable: dial tcp refused",
		photosErrorKey, "wide-open")
	if got := dependencyWord(junk); got != photosBackendUnavailable {
		t.Fatalf("junk key must fall through to the message family: %q", got)
	}
}

// TestImmichNineStateTableIsComplete 钉死"表即注册表":九词各恰一行,
// 无遗漏、无重复、无吞态行(README §9 表 227-237 逐字对照)。
func TestImmichNineStateTableIsComplete(t *testing.T) {
	nine := []string{
		"backend_unavailable",
		"backend_auth_invalid",
		"mapping_missing",
		"permission_denied",
		"library_unavailable",
		"backend_contract_mismatch",
		"operation_uncertain",
		"resource_expired",
		"configuration_drift",
	}
	seen := make(map[string]int, len(nineStateTable))
	for _, row := range nineStateTable {
		seen[row.word]++
	}
	for _, w := range nine {
		switch seen[w] {
		case 0:
			t.Fatalf("nine-state table misses %q (README §9 表 227-237)", w)
		case 1:
			// 恰一行,注册表完整。
		default:
			t.Fatalf("nine-state table repeats %q %d times", w, seen[w])
		}
	}
	for w, n := range seen {
		if n != 1 {
			t.Fatalf("nine-state table carries unknown word %q (×%d)", w, n)
		}
	}
}
