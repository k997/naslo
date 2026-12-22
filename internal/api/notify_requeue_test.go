package api

// notify_requeue_test.go — 显式重投管理动词的传输面门测(naslo-n6fcc):
// POST /api/v1/notifications/{uid}/requeue(会话门+admin 角色门)。域
// Requeue 的域级钉测已存在(recovery_test.go);本文件钉传输半边——门次
// 序(401→403→放行,门拒绝时零域效果)、actor/reason 转发、域 typed 拒
// 绝逐字透传(404/409 LIFECYCLE_CONFLICT)、可选体形状 422、路由 405、
// 构造期 fail-closed。stub 独立命名,不与其他测试文件共享符号。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"naslo/internal/domain/notify"
	"naslo/internal/errs"
)

// fakeNotifyRequeueSurface 记录转发事实,回放预置错误。
type fakeNotifyRequeueSurface struct {
	mu       sync.Mutex
	uid      string
	actorUID string
	reason   string
	calls    int
	err      error
}

func (f *fakeNotifyRequeueSurface) RequeueNotification(_ context.Context, uid, actorUID, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.uid, f.actorUID, f.reason = uid, actorUID, reason
	return f.err
}

func (f *fakeNotifyRequeueSurface) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// notifyRequeueEnv 组装带重投面的通知服务(门注入,桩会话按既有
// fakeNotifySessions 词汇:notifyTestSession=usr-admin)。
func notifyRequeueEnv(t *testing.T, requeue NotificationRequeueSurface, authorize func(context.Context, string) error) (*NotificationService, *fakeNotifyRequeueSurface) {
	t.Helper()
	if requeue == nil {
		requeue = &fakeNotifyRequeueSurface{}
	}
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	svc, err := NewNotificationService(NotificationDeps{
		Store:     &fakeNotifyStore{},
		Sessions:  fakeNotifySessions{},
		Requeue:   requeue,
		Authorize: authorize,
	})
	if err != nil {
		t.Fatalf("NewNotificationService: %v", err)
	}
	spy, _ := requeue.(*fakeNotifyRequeueSurface)
	return svc, spy
}

func requeuePost(t *testing.T, svc *NotificationService, uid, body, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	return doH(t, svc.Handler(), http.MethodPost, "/api/v1/notifications/"+uid+"/requeue", body,
		cookieHeaderForNotify(cookie), nil)
}

// cookieHeaderForNotify 按既有 notify 测试词汇组会话 cookie。
func cookieHeaderForNotify(token string) []*http.Cookie {
	if token == "" {
		return nil
	}
	return []*http.Cookie{{Name: SessionCookieName, Value: token}}
}

// TestNotifyRequeueConstructionFailClosed 重投面与 admin 门缺席拒绝组装
// (缺席的恢复路径与管理路由不得存在,构造期红)。
func TestNotifyRequeueConstructionFailClosed(t *testing.T) {
	surface := &fakeNotifyRequeueSurface{}
	authorize := func(context.Context, string) error { return nil }
	base := NotificationDeps{Store: &fakeNotifyStore{}, Sessions: fakeNotifySessions{}}
	for name, deps := range map[string]NotificationDeps{
		"no requeue":   {Store: base.Store, Sessions: base.Sessions, Authorize: authorize},
		"no authorize": {Store: base.Store, Sessions: base.Sessions, Requeue: surface},
	} {
		if _, err := NewNotificationService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", name, err)
		}
	}
}

// TestNotifyRequeueGates 门次序:无会话 401 → 非管理 403(零域效果)→
// 管理员放行,actor=会话主体 UID、reason 逐字转发。
func TestNotifyRequeueGates(t *testing.T) {
	const uid = "nt-requeue-target-001"

	t.Run("no session 401", func(t *testing.T) {
		svc, spy := notifyRequeueEnv(t, nil, nil)
		rec := requeuePost(t, svc, uid, "", "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("no session: status = %d, want 401", rec.Code)
		}
		if spy.count() != 0 {
			t.Fatalf("gate refused but the requeue surface ran %d times", spy.count())
		}
	})
	t.Run("non-admin 403", func(t *testing.T) {
		noAdmin := func(context.Context, string) error {
			return errs.E(errs.CodePermissionDenied, "notifications: requeue requires the admin role")
		}
		svc, spy := notifyRequeueEnv(t, nil, noAdmin)
		rec := requeuePost(t, svc, uid, "", notifyTestSession)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin: status = %d, want 403", rec.Code)
		}
		if spy.count() != 0 {
			t.Fatalf("gate refused but the requeue surface ran %d times", spy.count())
		}
	})
	t.Run("admin requeues with reason", func(t *testing.T) {
		svc, spy := notifyRequeueEnv(t, nil, nil)
		rec := requeuePost(t, svc, uid, `{"reason":"channel misconfigured during the incident"}`, notifyTestSession)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("admin requeue: status = %d (body %s), want 204", rec.Code, rec.Body.String())
		}
		if spy.count() != 1 || spy.uid != uid || spy.actorUID != "usr-admin" ||
			spy.reason != "channel misconfigured during the incident" {
			t.Fatalf("forwarded facts: calls=%d uid=%q actor=%q reason=%q", spy.count(), spy.uid, spy.actorUID, spy.reason)
		}
	})
	t.Run("admin requeues without body", func(t *testing.T) {
		svc, spy := notifyRequeueEnv(t, nil, nil)
		rec := requeuePost(t, svc, uid, "", notifyTestSession)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("admin requeue (no body): status = %d, want 204", rec.Code)
		}
		if spy.count() != 1 || spy.reason != "" {
			t.Fatalf("no-body requeue: calls=%d reason=%q, want 1/empty", spy.count(), spy.reason)
		}
	})
}

// TestNotifyRequeueTypedRefusalsPassThrough 域状态约束逐字透传:未知 uid
// 404;非 FAILED/EXPIRED 态 409 LIFECYCLE_CONFLICT(PENDING/SENDING 是
// 活工作,SENT 是终态——已送达永不复活)。
func TestNotifyRequeueTypedRefusalsPassThrough(t *testing.T) {
	const uid = "nt-requeue-target-002"
	cases := []struct {
		name   string
		err    error
		status int
		code   errs.Code
	}{
		{
			name:   "unknown uid 404",
			err:    errs.E(errs.CodeNotFound, "notify: notification not found", "uid", uid),
			status: http.StatusNotFound,
			code:   errs.CodeNotFound,
		},
		{
			name:   "SENT is terminal 409",
			err:    errs.E(notify.CodeLifecycleConflict, "notify: only a FAILED or EXPIRED notification can be requeued", "uid", uid, "state", "SENT"),
			status: http.StatusConflict,
			code:   notify.CodeLifecycleConflict,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := notifyRequeueEnv(t, &fakeNotifyRequeueSurface{err: tc.err}, nil)
			rec := requeuePost(t, svc, uid, "", notifyTestSession)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.status, rec.Body.String())
			}
			env := decodeEnvelope(t, rec)
			if env.Code != tc.code {
				t.Fatalf("code = %q, want %q", env.Code, tc.code)
			}
		})
	}
}

// TestNotifyRequeueBodyShape 可选体形状:未知字段/坏 JSON 422(严格解码,
// 不静默丢弃)。
func TestNotifyRequeueBodyShape(t *testing.T) {
	svc, spy := notifyRequeueEnv(t, nil, nil)
	for name, body := range map[string]string{
		"unknown field": `{"reason":"x","extra":1}`,
		"not json":      `reason without quotes`,
	} {
		rec := requeuePost(t, svc, "nt-x", body, notifyTestSession)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422 (body %s)", name, rec.Code, rec.Body.String())
		}
	}
	if spy.count() != 0 {
		t.Fatalf("shape refusals reached the domain surface %d times", spy.count())
	}
}

// TestNotifyRequeueWrongMethod 路由方法钉:GET 重投端点 405(方法语义在
// mux,不在业务)。
func TestNotifyRequeueWrongMethod(t *testing.T) {
	svc, spy := notifyRequeueEnv(t, nil, nil)
	rec := doH(t, svc.Handler(), http.MethodGet, "/api/v1/notifications/nt-x/requeue", "", cookieHeaderForNotify(notifyTestSession), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET requeue: status = %d, want 405", rec.Code)
	}
	if spy.count() != 0 {
		t.Fatalf("405 reached the domain surface %d times", spy.count())
	}
}
