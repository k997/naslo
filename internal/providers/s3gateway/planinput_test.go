package s3gateway

// planinput_test.go — 落盘 plan 读回面的钉测(naslo-ppx):渲染 → PlanInputOf
// → 重渲染 digest 全等(读回的就是这一代);Trusted 按持久声明重建;失去
// NAS 标记的 plan typed 拒绝(IDENTITY_UNVERIFIED);语法垃圾 typed 拒绝。

import (
	"strings"
	"testing"
)

func TestPlanInputOfRoundtripsDigest(t *testing.T) {
	in := observeInput()
	in.Endpoint = Endpoint{Address: "192.168.1.10", Port: 7480, Trusted: true}
	in.AdminEndpoint = &Endpoint{Address: "127.0.0.1", Port: 7481, Trusted: false}
	in.TLS = TLS{CertPath: "/srv/naslo/s3gw/tls/cert.pem", KeyPath: "/srv/naslo/s3gw/tls/key.pem"}
	in.VersioningDir = "/srv/naslo/s3gw/versioning"
	in.SidecarDir = ""
	art, err := Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	got, err := PlanInputOf(art.Body)
	if err != nil {
		t.Fatalf("plan input: %v", err)
	}
	// 读回面重渲染 digest 全等:读回的就是这一代(Observe 内部走同一链)。
	art2, err := Render(got)
	if err != nil {
		t.Fatalf("re-render: %v", err)
	}
	if art2.Digest != art.Digest || art2.Body != art.Body {
		t.Fatalf("round-trip drifted:\n--- applied ---\n%s\n--- read back ---\n%s", art.Body, art2.Body)
	}
	if got.InstanceUID != testInstanceUID {
		t.Fatalf("instance uid = %q, want %q", got.InstanceUID, testInstanceUID)
	}
	// Trusted 按持久声明重建:落盘 plan 本身就是装配可信界面声明的持久
	// 事实(渲染门在首落盘时已验),读回面对两个端点都按声明重建、不再
	// 重走第二次声明。
	if !got.Endpoint.Trusted || got.Endpoint.Address != "192.168.1.10" {
		t.Fatalf("endpoint trust declaration lost on read-back: %+v", got.Endpoint)
	}
	if got.AdminEndpoint == nil || got.AdminEndpoint.Port != 7481 || !got.AdminEndpoint.Trusted {
		t.Fatalf("admin endpoint drifted on read-back: %+v", got.AdminEndpoint)
	}
	if got.TLS.CertPath == "" || got.VersioningDir == "" {
		t.Fatalf("tls/versioning declarations lost on read-back: %+v", got)
	}
	if len(got.Buckets) != 2 || got.Buckets[0].Name != "docs" || len(got.Buckets[1].Grants) != 1 {
		t.Fatalf("bucket mappings drifted on read-back: %+v", got.Buckets)
	}
}

func TestPlanInputOfRefusesUnmarkedAndGarbage(t *testing.T) {
	art, err := Render(observeInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	// 失去 NAS 标记的首行替换成宿主注释:出示不了证据,typed 拒绝
	// (IDENTITY_UNVERIFIED;重新登记,不猜归属)。
	body := strings.Replace(art.Body, managedHeaderPrefix, "# someone else's file. instance ", 1)
	if _, err := PlanInputOf(body); err == nil || !strings.Contains(err.Error(), "IDENTITY_UNVERIFIED") {
		t.Fatalf("unmarked plan err = %v, want IDENTITY_UNVERIFIED", err)
	}
	// 语法垃圾(缺必需行):typed 拒绝,不猜默认值。
	if _, err := PlanInputOf(managedHeaderFor(testInstanceUID) + "gateway 127.0.0.1:7480\n"); err == nil {
		t.Fatal("a truncated plan must be refused (absence is drift, not a default)")
	}
}
