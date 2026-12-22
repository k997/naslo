//go:build linux

package main

// events_visibility_test.go — SSE 逐主体可见性集成竖切(naslo-w0ll,naslo-x61j
// 验收腿的领域面钉测)。
//
// 票面验收(naslo-w0ll):两个会话(有权/无权)挂 SSE → 撤销一方 Storage
// 授权 → 断言后续 files.changed 仅投有权主体;禁用用户后断言其事件流关
// 闭(撤销即断)。internal/api/events_test.go 的既有钉测全部注入 stub 可见
// 性门——它们钉 api 层门的机制,钉不住生产装配链:组合根接的是
// storage.EffectiveStorageRW(域求值单点;naslo-gu7l 起逐发布锁外重读),
// 撤销授权必须在下一帧翻转投递判定。本竖切经真实装配钉住整条链:
//
//	harness 真装配(harness.go 的 StorageCoverage 闭包 = 生产
//	wiring.go 同一判定链)→ 域真写面 SetStorageGrant/DeleteStorageGrant
//	→ files.changed 帧经生产发布词汇(NewBusPublisher)入总线 → SSE 出口。
//
// 断言面(按纪律顺序,全部走同一对活动流):
//  1. 无权即不可见:未授权主体的流收不到该 rootId 的 files.changed
//     (投递前丢弃,不是延迟——随后的通道直通帧按发布序到达);
//  2. 授权即投(零缓存正向对照):SetStorageGrant 之后同一帧形立刻可达;
//  3. 撤销即停投:DeleteStorageGrant 之后授权面回翻,仅剩有权主体收帧;
//  4. 禁用拆流:身份腿(identity.SetPrincipalState)+ 会话传播腿
//     (SessionStore.RevokePrincipalSessions,cmd/nasd/wiring.go
//     DisablePrincipal:564-567 的同序两腿)提交后,该主体的活动流收到
//     终止 resync 并结束——OnRevoke(空哈希)→ ClosePrincipalStreams 的
//     生产观察者链(harness.go:349 与生产装配同形状);admin 流不受影响,
//     继续收帧(反过度关闭对照)。
//
// harness 边界的诚实声明:罐头世界对 e2eRootID 豁免域求值(roots 解析同
// 一信任级别),故本竖切的 files.changed 一律携带种子空间 vault 的真实
// space UID(harnessRootResolver 之外的 rootID 走真 EffectiveStorageRW;
// vault 带 fslocal 绑定行,种子即产品写入路径)。身份管理 HTTP 面不在
// harness 挂载,第二主体的创建/凭据/禁用直接走域写面——与生产装配
// (identity admin 面 → identity 域)落同一批域函数,不是测试后门。
// 总线发布是同步扇出(Publish 返回时帧已入每个订阅者队列),读侧靠
// scanner 阻塞取帧,零 sleep。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/storage"
)

// sseSecondUserPassword 满足新密码策略(auth: ≥12 runes)。
const sseSecondUserPassword = "sse-observer-password"

// loginCreds 走真实密码登录面拿双 cookie 凭据(会话 token + CSRF 回显值,
// naslo-f10)。与 establishSession 的 bootstrap 路径相对,这是第二主体的
// 既有登录路径,不是测试后门。
func loginCreds(t *testing.T, srv *httptest.Server, loginName, password string) harnessCreds {
	t.Helper()
	resp, raw := harnessRequest(t, srv, "POST", "/api/v1/login",
		fmt.Sprintf(`{"loginName":%q,"password":%q}`, loginName, password), harnessCreds{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %q status = %d (body %s)", loginName, resp.StatusCode, raw)
	}
	var creds harnessCreds
	for _, c := range resp.Cookies() {
		switch c.Name {
		case api.SessionCookieName:
			creds.session = c.Value
		case api.CSRFCookieName:
			creds.csrf = c.Value
		}
	}
	if creds.session == "" {
		t.Fatalf("login %q answered without a %s cookie", loginName, api.SessionCookieName)
	}
	if creds.csrf == "" {
		t.Fatalf("login %q answered without a %s cookie (naslo-f10)", loginName, api.CSRFCookieName)
	}
	return creds
}

// subscribeEvents 挂一条 SSE 订阅并吃掉 hello 帧;返回帧 scanner。30s ctx
// 兜底:断流/卡死以明确失败收场而不是挂死。hello 帧到 = 订阅已在总线
// 注册,此后的 Publish 扇出对它确定性可见。
func subscribeEvents(t *testing.T, srv *httptest.Server, sessionCookie string) *bufio.Scanner {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", api.SessionCookieName+"="+sessionCookie)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("events content-type = %q, want text/event-stream", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	if fr, ok := readSSEFrame(t, sc); !ok || fr.event != "hello" {
		t.Fatalf("first frame = %+v ok=%v, want hello", fr, ok)
	}
	return sc
}

// TestHarnessSSEStorageRevocationStopsDelivery 是 naslo-w0ll 的验收竖切:
// 撤销 Storage 授权后 files.changed 停投该主体;禁用用户后其事件流关闭。
func TestHarnessSSEStorageRevocationStopsDelivery(t *testing.T) {
	h, srv, _ := newTestHarness(t, false)
	ctx := context.Background()

	// (0) 主体与授权事实(域写面,生产装配同批函数):
	//   - admin:establishSession 的 bootstrap 主体(ADMIN 角色 → 全部有
	//     绑定空间可达,EffectiveStorageRW 的 admin 全局权利腿);
	//   - observer:普通 USER,无角色无授权——可见性只随授权行走。
	credsAdmin := establishSession(t, srv, h.BootstrapToken())
	// admin uid 走 wire 读回(GET /api/v1/setup 的 adminUid 字段,admin
	// 会话可见),不碰 store 内部词。
	st := harnessJSON(t, srv, "GET", "/api/v1/setup", "", credsAdmin, http.StatusOK)
	adminUID, _ := st["adminUid"].(string)
	if adminUID == "" {
		t.Fatalf("setup state carries no adminUid: %v", st)
	}

	observer, err := identity.CreateUser(ctx, h.db, identity.UserCreateSpec{Name: "sse-observer"})
	if err != nil {
		t.Fatalf("create observer: %v", err)
	}
	// D-12 两步走生产唯一凭据写面(naslo-9i7n 起非审计导出族已删):预派生
	// 在写事务外,EstablishDerivedCredentialAudited 落密封材料 + epoch + 同
	// 事务审计行(actor=admin,与 CredentialAdminAdapter 生产形状一致)。
	observerCred, err := auth.DeriveCredential(sseSecondUserPassword)
	if err != nil {
		t.Fatalf("derive observer credential: %v", err)
	}
	if _, _, err := h.store.EstablishDerivedCredentialAudited(ctx, observer.UID, observerCred, time.Now(), adminUID); err != nil {
		t.Fatalf("establish observer credential: %v", err)
	}
	credsObserver := loginCreds(t, srv, "sse-observer", sseSecondUserPassword)

	// 种子空间 vault(带 fslocal 绑定行):求值宇宙里的可寻址空间。
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	var vaultUID string
	for _, sp := range spaces {
		if sp.Name == seedSpaceVault {
			vaultUID = sp.UID
		}
	}
	if vaultUID == "" {
		t.Fatalf("seed space %q missing from %+v", seedSpaceVault, spaces)
	}

	// (1) 两条活动流先挂好(hello 帧到 = 订阅已注册),发布才是确定性的。
	admin := subscribeEvents(t, srv, credsAdmin.session)
	observerStream := subscribeEvents(t, srv, credsObserver.session)

	pub, err := api.NewBusPublisher(h.bus)
	if err != nil {
		t.Fatal(err)
	}
	photosPub, err := api.NewBusPhotosChangedPublisher(h.bus)
	if err != nil {
		t.Fatal(err)
	}
	wantPayload := func(fr sseFrame, path string) {
		t.Helper()
		var ev struct {
			RootID string `json:"rootId"`
			Path   string `json:"path"`
		}
		if err := json.Unmarshal([]byte(fr.data), &ev); err != nil {
			t.Fatalf("files.changed data %q is not JSON: %v", fr.data, err)
		}
		if ev.RootID != vaultUID || ev.Path != path {
			t.Fatalf("files.changed payload = %+v, want {%s %s}", ev, vaultUID, path)
		}
	}

	// (2) 无权即不可见:授权行尚未存在,observer 的流收不到帧——下一条
	// 是通道直通的 photos.changed(投递前丢弃,不是延迟)。admin 流照常
	// 收帧,直通帧按发布序排在 files.changed 之后(两流各读两帧清队列)。
	pub.PublishFileChanged(vaultUID, "before-grant")
	photosPub.PublishPhotosChanged()
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "files.changed" {
		t.Fatalf("admin frame = %+v ok=%v, want files.changed", fr, ok)
	} else {
		wantPayload(fr, "before-grant")
	}
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "photos.changed" {
		t.Fatalf("admin pass-through frame = %+v ok=%v, want photos.changed", fr, ok)
	}
	if fr, ok := readSSEFrame(t, observerStream); !ok || fr.event != "photos.changed" {
		t.Fatalf("observer frame = %+v ok=%v, want photos.changed (the unauthorized files.changed must be dropped before delivery, not delayed)", fr, ok)
	}

	// (3) 授权即投(零缓存正向对照):SetStorageGrant 提交后同一帧形立刻
	// 可达——可见性判定逐事件求值,没有会话级快照。
	if _, err := storage.SetStorageGrant(ctx, h.db, vaultUID, observer.UID, adminUID); err != nil {
		t.Fatalf("set grant: %v", err)
	}
	pub.PublishFileChanged(vaultUID, "granted")
	for _, sc := range []*bufio.Scanner{admin, observerStream} {
		fr, ok := readSSEFrame(t, sc)
		if !ok || fr.event != "files.changed" {
			t.Fatalf("post-grant frame = %+v ok=%v, want files.changed on both authorized streams", fr, ok)
		}
		wantPayload(fr, "granted")
	}

	// (4) 撤销即停投(票面核心):DeleteStorageGrant 之后 observer 的流
	// 收不到后续 files.changed,admin 的流照常;observer 的下一条是通道
	// 直通帧(丢弃在投递前,流本身还活着)。
	if err := storage.DeleteStorageGrant(ctx, h.db, vaultUID, observer.UID, adminUID); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	pub.PublishFileChanged(vaultUID, "revoked")
	photosPub.PublishPhotosChanged()
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "files.changed" {
		t.Fatalf("admin frame after revoke = %+v ok=%v, want files.changed (only the authorized principal keeps receiving)", fr, ok)
	} else {
		wantPayload(fr, "revoked")
	}
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "photos.changed" {
		t.Fatalf("admin pass-through frame = %+v ok=%v, want photos.changed", fr, ok)
	}
	if fr, ok := readSSEFrame(t, observerStream); !ok || fr.event != "photos.changed" {
		t.Fatalf("observer frame after revoke = %+v ok=%v, want photos.changed (the revoked files.changed must stop being delivered)", fr, ok)
	}

	// (5) 禁用拆流(撤销即断):身份腿 + 会话传播腿与生产 DisablePrincipal
	// (cmd/nasd/wiring.go)同序两腿;RevokePrincipalSessions 提交后同步
	// 触发 OnRevoke(空哈希)→ ClosePrincipalStreams——observer 的活动流
	// 收到终止 resync 并结束。
	if err := identity.SetPrincipalState(ctx, h.db, observer.UID, identity.StateDisabled); err != nil {
		t.Fatalf("disable observer (identity leg): %v", err)
	}
	n, err := h.sessions.RevokePrincipalSessions(ctx, observer.UID)
	if err != nil {
		t.Fatalf("revoke observer sessions (propagation leg): %v", err)
	}
	if n < 1 {
		t.Fatalf("RevokePrincipalSessions = %d, want >= 1 (the login session must die with the principal)", n)
	}
	if fr, ok := readSSEFrame(t, observerStream); !ok || fr.event != "resync" {
		t.Fatalf("disabled principal terminal frame = %+v ok=%v, want resync", fr, ok)
	}
	if _, ok := readSSEFrame(t, observerStream); ok {
		t.Fatal("disabled principal's stream delivered beyond the terminal resync")
	}

	// (6) 反过度关闭对照:禁用只拆该主体的流,admin 流继续收帧。
	pub.PublishFileChanged(vaultUID, "after-disable")
	if fr, ok := readSSEFrame(t, admin); !ok || fr.event != "files.changed" {
		t.Fatalf("admin frame after observer disable = %+v ok=%v, want files.changed (the disable must not over-close other principals' streams)", fr, ok)
	} else {
		wantPayload(fr, "after-disable")
	}
}
