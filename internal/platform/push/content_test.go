package push

// content_test.go — 推送文案敏感内容出站门钉测(naslo-0t4.6)。
// 清单的唯一事实源是客户端 mobile/lib/src/push/push_content_policy.dart
// (naslo-0t4.5.8 验收二),这里的命中/放行向量与其
// push_content_policy_test.dart 一字不差地镜像——同一契约两半,
// 任一侧单方改清单都会让本文件红出来(防漂移绊线)。
// 语义:命中 = typed SCHEMA_INVALID、载荷零字节上线(发送侧拒绝,
// 与客户端 encodePayload 的 PushContentRefusal 同判;渲染侧坍缩归
// 客户端 draftFromRecord,不在本包)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

func contentTestSender(t *testing.T, endpoint string) *Sender {
	t.Helper()
	key, _ := testAPNsKey(t)
	sender, err := New(Config{
		Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
		APNSBundleID: testAPNSTopic, APNSPrivateKey: key, apnsEndpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("New APNs sender: %v", err)
	}
	return sender
}

// TestInspectContentMirrorsClientPins 镜像客户端钉测的全部命中向量,
// 逐类钉死(类别也要对:不是"反正拒了"而是"因为这一类拒了")。
func TestInspectContentMirrorsClientPins(t *testing.T) {
	cases := []struct {
		text  string
		class sensitiveClass
	}{
		// (1) 凭据材料。
		{"naslo_session=MTc1ODY; Path=/api", sensitiveCredential},
		{"naslo_csrf=abc123", sensitiveCredential},
		{"Authorization: Bearer eyJhbGciOi", sensitiveCredential},
		{"Set-Cookie: naslo_session=x; Secure", sensitiveCredential},
		// (2) 服务端观察令牌。
		{"tok:docs/report.pdf:17", sensitiveObservation},
		{"object tok:photos/a.jpg:3 expired", sensitiveObservation},
		// (3) 文件路径与文件名。
		{"/data/private/税表2026.pdf", sensitiveFilePath},
		{"照片 holiday.jpg 已同步", sensitiveFilePath},
		{"/mnt/volume1/backup/bundle.tar.gz", sensitiveFilePath},
		{"weekly-snapshot.zip 生成完毕", sensitiveFilePath},
	}
	for _, tc := range cases {
		class, hit := inspectContent(tc.text)
		if !hit {
			t.Errorf("inspectContent(%q) = clean, want %s", tc.text, tc.class)
			continue
		}
		if class != tc.class {
			t.Errorf("inspectContent(%q) = %s, want %s", tc.text, class, tc.class)
		}
	}
}

// TestInspectContentPassesGenericCopy 镜像客户端放行向量:普通运维散文
// (含斜杠但非路径、含点但非列名扩展)不得误伤。
func TestInspectContentPassesGenericCopy(t *testing.T) {
	for _, text := range []string{
		"备份任务失败",
		"昨夜的计划备份没有完成,请查看任务中心。",
		"同步完成;无冲突",
		"CPU 温度 71°C",
		"和/或 规则冲突",
		"storage pool degraded",
		"RAID6 lost a second device",
	} {
		if class, hit := inspectContent(text); hit {
			t.Errorf("inspectContent(%q) = %s, want clean", text, class)
		}
	}
}

// TestSendRefusesSensitiveCopyEndToEnd:标题或正文命中(两类字段都
// 查)= typed SCHEMA_INVALID,且 provider 一个请求都收不到(发送侧拒绝,
// 不是渲染侧坍缩)。
func TestSendRefusesSensitiveCopyEndToEnd(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := contentTestSender(t, srv.URL)
	cases := []struct {
		name string
		mut  func(*Payload)
	}{
		{"sensitive title", func(pl *Payload) { pl.Title = "备份异常:/data/private/税表2026.pdf" }},
		{"sensitive body", func(pl *Payload) { pl.Body = "对象 tok:docs/report.pdf:9 已过期" }},
		{"session cookie in body", func(pl *Payload) { pl.Body = "retry with naslo_session=MTc1ODY" }},
		{"bearer shape in title", func(pl *Payload) { pl.Title = "token Bearer eyJhbGciOi.x.y" }},
		{"file name in body", func(pl *Payload) { pl.Body = "照片 holiday.jpg 已同步" }},
	}
	for _, tc := range cases {
		pl := testPayload()
		tc.mut(&pl)
		err := s.Send(context.Background(), "device-token", pl)
		if err == nil {
			t.Errorf("%s: Send must refuse sensitive copy", tc.name)
			continue
		}
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
	if got := n.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0 (content refusals never hit the wire)", got)
	}
}

// TestSendDeliversCleanCopy:放行向量照常上线(门只挡清单,不挡通知)。
func TestSendDeliversCleanCopy(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := contentTestSender(t, srv.URL)
	pl := testPayload()
	pl.Title = "备份任务失败"
	pl.Body = "昨夜的计划备份没有完成,请查看任务中心。"
	if err := s.Send(context.Background(), "device-token", pl); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1 (clean copy is delivered verbatim)", got)
	}
}
