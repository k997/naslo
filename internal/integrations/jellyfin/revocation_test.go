package jellyfin

// revocation_test.go — naslo-6xx.9「撤销使用权」与「用户禁用传播」的
// jellyfin 集成腿钉测(README §4.3:146-153、§11.2:308 逐字;§9
// permission_denied)。全部走既有 fixture(真控制库 v025+v036 迁移链 +
// 内存密封面 + fake 上游);真机行为由 matrix_test.go 腿 B 钉死。

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// store 腿:撤权行 roundtrip、重复 Put 覆盖 revoked_at(幂等)、缺席
// NOT_FOUND、按主体列/摘会话绑定(跨主体、跨实例隔离:别人的绑定不动)。
func TestAccessRevocationStoreRoundtrip(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()

	r1, err := fx.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: fx.appUID, PrincipalUID: "principal-1", RevokedAt: nowStamp(testEpoch()),
	})
	if err != nil {
		t.Fatalf("put revocation: %v", err)
	}
	if r1.AppInstanceUID != fx.appUID || r1.PrincipalUID != "principal-1" || len(r1.RevokedAt) != 30 {
		t.Fatalf("revocation roundtrip mismatch: %+v", r1)
	}

	// 撤销不是可重复授予:重复 Put 幂等覆盖 revoked_at,不报错。
	r2, err := fx.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: fx.appUID, PrincipalUID: "principal-1", RevokedAt: nowStamp(testEpoch().Add(time.Minute)),
	})
	if err != nil {
		t.Fatalf("repeat put not idempotent: %v", err)
	}
	if r2.RevokedAt != nowStamp(testEpoch().Add(time.Minute)) {
		t.Fatalf("repeat put did not overwrite revoked_at: %q", r2.RevokedAt)
	}

	// 缺席 = typed NOT_FOUND(未撤销是正常路径)。
	if _, err := fx.store.GetAccessRevocation(ctx, fx.appUID, "principal-2"); !isNotFound(err) {
		t.Fatalf("absent revocation not NOT_FOUND: %v", err)
	}

	// 会话绑定面:同实例两主体 + 另一实例同主体。
	put := func(sessionID, appUID, principal string) {
		t.Helper()
		if _, err := fx.store.PutSessionBinding(ctx, SessionBinding{
			SessionID: sessionID, AppInstanceUID: appUID, PrincipalUID: principal,
			BackendSessionRef: "sec-" + sessionID, UpdatedAt: nowStamp(testEpoch()),
		}); err != nil {
			t.Fatalf("put binding %s: %v", sessionID, err)
		}
	}
	put("s-a1", fx.appUID, "principal-1")
	put("s-a2", fx.appUID, "principal-1")
	put("s-b1", fx.appUID, "principal-2")
	put("s-a1-other", "app-2", "principal-1")

	bindings, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-1")
	if err != nil || len(bindings) != 2 {
		t.Fatalf("list principal bindings = %d, %v", len(bindings), err)
	}
	n, err := fx.store.DeletePrincipalSessionBindings(ctx, fx.appUID, "principal-1")
	if err != nil || n != 2 {
		t.Fatalf("delete principal bindings = %d, %v", n, err)
	}
	// 0 行 = 已缺席,幂等。
	if n, err := fx.store.DeletePrincipalSessionBindings(ctx, fx.appUID, "principal-1"); err != nil || n != 0 {
		t.Fatalf("repeat delete not idempotent: %d, %v", n, err)
	}
	// 跨主体/跨实例隔离:别人的绑定不动。
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-2"); err != nil || len(got) != 1 {
		t.Fatalf("other principal bindings disturbed: %d, %v", len(got), err)
	}
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, "app-2", "principal-1"); err != nil || len(got) != 1 {
		t.Fatalf("other instance bindings disturbed: %d, %v", len(got), err)
	}
}

// RevokeAccess 全链(§4.3:150):事实落库后入口三处立即关
// (sessionContextOf / resolveSessionToken / EstablishSession,§11.2:308
// 新请求立即失败);全链执行后绑定全没、映射行与实例行仍在、后端策略
// IsDisabled=true(无删用户路径)、重复撤销幂等。
func TestRevokeAccessClosesEntryAndSyncsBackend(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("data plane before revocation: %v", err)
	}
	binding, err := fx.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatalf("binding: %v", err)
	}

	// 事实已提交、绑定未摘的中间窗(RevokeAccess 内部顺序:事实先行):
	// 入口门独立成立——这就是 §11.2「新请求立即失败」的钉点。
	if _, err := fx.store.PutAccessRevocation(ctx, AccessRevocation{
		AppInstanceUID: fx.appUID, PrincipalUID: "principal-1", RevokedAt: nowStamp(testEpoch()),
	}); err != nil {
		t.Fatalf("seed revocation fact: %v", err)
	}
	if _, err := fx.svc.sessionContextOf(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodePermissionDenied) ||
		errDetails(err)["mediaError"] != "permission_denied" {
		t.Fatalf("sessionContextOf after revocation = %v, details %v", err, errDetails(err))
	}
	if _, err := fx.svc.resolveSessionToken(ctx, "naslo-sess-1", "principal-1", fx.appUID); !isCode(err, errs.CodePermissionDenied) ||
		errDetails(err)["mediaError"] != "permission_denied" {
		t.Fatalf("resolveSessionToken after revocation = %v, details %v", err, errDetails(err))
	}
	// 撤销后不得重建立会话(恢复授权是未定义产品面)。
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-2", "principal-1", "Alice"); !isCode(err, errs.CodePermissionDenied) ||
		errDetails(err)["mediaError"] != "permission_denied" {
		t.Fatalf("re-establish after revocation = %v, details %v", err, errDetails(err))
	}

	// 全链(对已撤销对重跑 = 幂等路径):返回 nil。
	if err := fx.svc.RevokeAccess(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("revoke access: %v", err)
	}
	// 写后必观察:绑定全没 + 事实命中 + 进程缓存驱逐。
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-1"); err != nil || len(got) != 0 {
		t.Fatalf("bindings after revocation = %d, %v", len(got), err)
	}
	if _, err := fx.store.GetAccessRevocation(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("revocation fact missing: %v", err)
	}
	fx.svc.tokMu.Lock()
	_, cached := fx.svc.tokens[binding.BackendSessionRef]
	fx.svc.tokMu.Unlock()
	if cached {
		t.Fatal("revoked backend session ref still in the process token cache")
	}
	// §4.3:150 逐字"不等于删除后端用户":映射行、实例行、上游用户都在;
	// 后端策略 IsDisabled=true(fake 上游观察)。
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatalf("mapping row deleted by revocation: %v", err)
	}
	if _, err := fx.store.GetInstance(ctx, fx.appUID); err != nil {
		t.Fatalf("instance row deleted by revocation: %v", err)
	}
	u, ok := fx.up.users[mapping.BackendUserID]
	if !ok {
		t.Fatal("backend user deleted by revocation")
	}
	if u["Policy"].(map[string]any)["IsDisabled"] != true {
		t.Fatalf("backend policy not disabled: %v", u["Policy"])
	}
	// 绑定摘除后,旧 session 的数据面仍拒绝(缺席路径)。
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("revoked session still served after binding deletion: %v", err)
	}
	// 重复 RevokeAccess 幂等 nil。
	if err := fx.svc.RevokeAccess(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("repeat revoke not idempotent: %v", err)
	}
	// 实例/映射缺席照旧 typed NOT_FOUND 上抛(撤销是对既有关系的陈述)。
	if err := fx.svc.RevokeAccess(ctx, "app-absent", "principal-1"); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("revoke on absent instance not NOT_FOUND: %v", err)
	}
	if err := fx.svc.RevokeAccess(ctx, fx.appUID, "principal-absent"); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("revoke on absent mapping not NOT_FOUND: %v", err)
	}
}

// 负向钉(§1:四种独立操作,不互相隐含):单会话退出(RevokeSession
// service.go:493)不写撤权事实、不动后端禁用位。
func TestRevokeSessionDoesNotWriteRevocationFact(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	if err := fx.svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
		t.Fatalf("revoke session: %v", err)
	}
	if _, err := fx.store.GetAccessRevocation(ctx, fx.appUID, "principal-1"); !isNotFound(err) {
		t.Fatalf("session revocation wrote an access revocation fact: %v", err)
	}
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatalf("mapping: %v", err)
	}
	if got := fx.up.users[mapping.BackendUserID]["Policy"].(map[string]any)["IsDisabled"]; got != false {
		t.Fatalf("session revocation flipped the backend disable bit: %v", got)
	}
}

// DisablePrincipal(§4.3:149):目标主体绑定全没、另一主体不动、后端
// IsDisabled=true、**无 revocation 事实**(禁用 ≠ 撤销使用权)、映射行
// 不动(不删后端用户);缺席实例/映射 = 空成功。
func TestDisablePrincipalPropagatesWithoutRevocationFact(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()

	// 没有已登记实例:没有已知可撤,空成功。
	if err := fx.svc.DisablePrincipal(ctx, "principal-1"); err != nil {
		t.Fatalf("disable with no instance not an empty success: %v", err)
	}
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	// 有实例、无映射:同样空成功。
	if err := fx.svc.DisablePrincipal(ctx, "principal-never"); err != nil {
		t.Fatalf("disable with no mapping not an empty success: %v", err)
	}

	fx.up.qcEnabled = true
	for _, tc := range []struct{ session, principal, name string }{
		{"naslo-sess-a1", "principal-a", "Alice"},
		{"naslo-sess-a2", "principal-a", "Alice"},
		{"naslo-sess-b1", "principal-b", "Bob"},
	} {
		if err := fx.svc.EstablishSession(ctx, tc.session, tc.principal, tc.name); err != nil {
			t.Fatalf("establish %s: %v", tc.session, err)
		}
		if _, err := fx.svc.MediaHome(ctx, sessAuth(tc.session, tc.principal)); err != nil {
			t.Fatalf("data plane %s: %v", tc.session, err)
		}
	}
	refA1, err := fx.store.GetSessionBinding(ctx, "naslo-sess-a1")
	if err != nil {
		t.Fatalf("binding a1: %v", err)
	}
	refB1, err := fx.store.GetSessionBinding(ctx, "naslo-sess-b1")
	if err != nil {
		t.Fatalf("binding b1: %v", err)
	}

	if err := fx.svc.DisablePrincipal(ctx, "principal-a"); err != nil {
		t.Fatalf("disable principal-a: %v", err)
	}
	// 目标主体绑定全没;另一主体不动。
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-a"); err != nil || len(got) != 0 {
		t.Fatalf("target principal bindings after disable = %d, %v", len(got), err)
	}
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-b"); err != nil || len(got) != 1 {
		t.Fatalf("other principal bindings disturbed: %d, %v", len(got), err)
	}
	// 无 revocation 事实(禁用 ≠ 撤销使用权,负向钉)。
	if _, err := fx.store.GetAccessRevocation(ctx, fx.appUID, "principal-a"); !isNotFound(err) {
		t.Fatalf("disable wrote an access revocation fact: %v", err)
	}
	// 映射行不动(不删后端用户),后端策略 IsDisabled=true;另一主体
	// 策略不动。
	mappingA, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-a")
	if err != nil {
		t.Fatalf("mapping row deleted by disable: %v", err)
	}
	if fx.up.users[mappingA.BackendUserID]["Policy"].(map[string]any)["IsDisabled"] != true {
		t.Fatalf("backend policy not disabled for target: %v", fx.up.users[mappingA.BackendUserID]["Policy"])
	}
	mappingB, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-b")
	if err != nil {
		t.Fatalf("mapping b: %v", err)
	}
	if fx.up.users[mappingB.BackendUserID]["Policy"].(map[string]any)["IsDisabled"] != false {
		t.Fatalf("other principal's backend policy disturbed: %v", fx.up.users[mappingB.BackendUserID]["Policy"])
	}
	// 进程缓存:目标主体引用驱逐,另一主体引用仍在。
	fx.svc.tokMu.Lock()
	_, aGone := fx.svc.tokens[refA1.BackendSessionRef]
	_, bKept := fx.svc.tokens[refB1.BackendSessionRef]
	fx.svc.tokMu.Unlock()
	if aGone {
		t.Fatal("disabled principal's ref still in the process token cache")
	}
	if !bKept {
		t.Fatal("other principal's ref evicted from the process token cache")
	}
}

// UNCERTAIN 腿(§4.3:153 逐字"后端撤销结果无法确认时维持 naslo 侧隔离
// 并记录 UNCERTAIN"):后端策略写失败 → UNCERTAIN 上抛,已提交的隔离
// (事实 + 绑定摘除)不回滚。
func TestRevokeAccessUncertainKeepsIsolation(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	mapping, err := fx.store.GetUserMapping(ctx, fx.appUID, "principal-1")
	if err != nil {
		t.Fatalf("mapping: %v", err)
	}

	// 令后端策略写失败(500)。
	fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/Policy") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fx.up.serve(w, r)
	})

	err = fx.svc.RevokeAccess(ctx, fx.appUID, "principal-1")
	if !isCode(err, errs.CodeOperationUncertain) {
		t.Fatalf("backend failure not UNCERTAIN: %v", err)
	}
	if !strings.Contains(err.Error(), "policy sync failed") {
		t.Fatalf("uncertain error does not wrap the cause: %v", err)
	}
	// 隔离保持:事实仍在、绑定仍没、入口仍拒;后端策略未被改写。
	if _, err := fx.store.GetAccessRevocation(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("isolation not kept (fact): %v", err)
	}
	if got, err := fx.store.ListSessionBindingsOfPrincipal(ctx, fx.appUID, "principal-1"); err != nil || len(got) != 0 {
		t.Fatalf("isolation not kept (bindings = %d): %v", len(got), err)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err == nil {
		t.Fatal("entry still open after uncertain revocation")
	}
	if got := fx.up.users[mapping.BackendUserID]["Policy"].(map[string]any)["IsDisabled"]; got != false {
		t.Fatalf("failed backend write unexpectedly took effect: %v", got)
	}
}
