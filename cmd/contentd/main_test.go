package main

// main_test.go — contentd 入口的配置解析与监听门钉测(naslo-ujzr;cmd/
// nasd 的 TestValidatePlainListenAddr/配置 arity 钉测的对应面)。

import (
	"testing"
	"time"

	"naslo/internal/contentcore"
	"naslo/internal/providers/restic"
)

func TestValidatePlainListenAddr(t *testing.T) {
	ok := []string{"127.0.0.1:8091", "[::1]:8091", "127.0.0.1:1"}
	for _, addr := range ok {
		if err := contentcore.ValidatePlainListenAddr(addr); err != nil {
			t.Errorf("ValidatePlainListenAddr(%q) = %v, want nil", addr, err)
		}
	}
	bad := map[string]bool{
		"0.0.0.0:8091":         true, // 通配明文:PLT-01 钉死拒绝
		"localhost:8091":       true, // 主机名不是裸 IP
		"192.168.1.5:8091":     true, // 非 loopback
		"127.0.0.1":            true, // 缺端口
		"127.0.0.1:notaport":   true,
		"127.0.0.1:0":          true,
		"127.0.0.1:65536":      true,
		"[fe80::1%eth0]:8091":  true,
		"nas.example.org:8091": true,
		"127.0.0.1:-1":         true,
		"127.0.0.1:8091:extra": true,
	}
	for addr := range bad {
		if err := contentcore.ValidatePlainListenAddr(addr); err == nil {
			t.Errorf("ValidatePlainListenAddr(%q) = nil, want typed refusal", addr)
		}
	}
}

func TestBackupEngineWiringArity(t *testing.T) {
	if w, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{}, "", "", ""); err != nil || w != nil {
		t.Fatalf("empty inputs: %v %v, want nil,nil (honest absence)", w, err)
	}
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{Repository: "/tmp/repo"}, "", "", ""); err == nil {
		t.Fatal("repository without password must refuse")
	}
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{}, "pw", "", ""); err == nil {
		t.Fatal("password without repository must refuse")
	}
	w, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{Repository: "/tmp/repo"}, "pw", "", "")
	if err != nil || w == nil || w.Repo.Location != "/tmp/repo" || w.Repo.Password != "pw" {
		t.Fatalf("local repo wiring: %v %v", w, err)
	}
	// s3 位置必须配齐 S3 密钥;非 s3 位置不得旁置 S3 密钥。
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{Repository: "s3:https://x.example/bucket"}, "pw", "", ""); err == nil {
		t.Fatal("s3 repository without S3 keys must refuse")
	}
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{Repository: "/tmp/repo"}, "pw", "ak", "sk"); err == nil {
		t.Fatal("s3 credentials beside a local repository must refuse")
	}
}

// TestBackupBulkTimeoutWiring 钉 naslo-w3ed2 的部署旋钮 arity:
//   - 未配置 = 默认预算(三类各 1h,裁决不放大);
//   - 显式值透传到装配接线(三个批量类同值);
//   - 预算单给而无仓库是启动拒绝(静默忽略会让操作员以为旋钮生效);
//   - 低于下限的值 typed 拒绝。
func TestBackupBulkTimeoutWiring(t *testing.T) {
	w, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{Repository: "/tmp/repo"}, "pw", "", "")
	if err != nil || w == nil {
		t.Fatalf("default wiring: %v %v", w, err)
	}
	if w.Timeouts != (restic.ClassTimeouts{}) {
		t.Fatalf("unconfigured timeouts = %+v, want the zero value (assembly resolves the 1h default)", w.Timeouts)
	}
	w, err = contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{
		Repository: "/tmp/repo", BulkTimeout: 3 * time.Hour,
	}, "pw", "", "")
	if err != nil || w == nil {
		t.Fatalf("explicit timeout wiring: %v %v", w, err)
	}
	want := restic.ClassTimeouts{Backup: 3 * time.Hour, Restore: 3 * time.Hour, Dump: 3 * time.Hour}
	if w.Timeouts != want {
		t.Fatalf("timeouts = %+v, want %+v", w.Timeouts, want)
	}
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{BulkTimeout: 3 * time.Hour}, "pw", "", ""); err == nil {
		t.Fatal("a bulk timeout without a repository must refuse (silently ignoring the knob is a lie)")
	}
	if _, err := contentcore.BackupEngineWiring(contentcore.BackupEngineFlags{
		Repository: "/tmp/repo", BulkTimeout: time.Second,
	}, "pw", "", ""); err == nil {
		t.Fatal("a below-floor bulk timeout must refuse")
	}
}

func TestNotifyChannelWiringArity(t *testing.T) {
	if w, err := contentcore.NotifyChannelWiring(contentcore.NotifyChannelFlags{}, ""); err != nil || w != nil {
		t.Fatalf("empty inputs: %v %v, want nil,nil", w, err)
	}
	flags := contentcore.NotifyChannelFlags{SMTPHost: "relay.example", SMTPPort: 587, SMTPFrom: "nas@example"}
	if _, err := contentcore.NotifyChannelWiring(contentcore.NotifyChannelFlags{SMTPHost: "relay.example"}, ""); err == nil {
		t.Fatal("partial SMTP flags must refuse (host given, port/from missing)")
	}
	if _, err := contentcore.NotifyChannelWiring(contentcore.NotifyChannelFlags{}, "smtp-password"); err == nil {
		t.Fatal("SMTP password env beside absent channel flags must refuse")
	}
	w, err := contentcore.NotifyChannelWiring(flags, "smtp-password")
	if err != nil || w == nil || w.SMTP == nil || w.SMTP.Password != "smtp-password" {
		t.Fatalf("smtp wiring: %v %v", w, err)
	}
	w, err = contentcore.NotifyChannelWiring(contentcore.NotifyChannelFlags{WebhookEndpoint: "https://hook.example/x"}, "")
	if err != nil || w == nil || w.Webhook == nil || w.SMTP != nil {
		t.Fatalf("webhook wiring: %v %v", w, err)
	}
}

func TestPushChannelWiringArity(t *testing.T) {
	if w, err := contentcore.PushChannelWiring(contentcore.PushChannelFlags{}, "", ""); err != nil || w != nil {
		t.Fatalf("empty inputs: %v %v, want nil,nil", w, err)
	}
	if _, err := contentcore.PushChannelWiring(contentcore.PushChannelFlags{Provider: "fcm"}, "", ""); err == nil {
		t.Fatal("fcm without service account must refuse")
	}
	if _, err := contentcore.PushChannelWiring(contentcore.PushChannelFlags{Provider: "apns"}, "", "key"); err == nil {
		t.Fatal("apns without complete topic identifiers must refuse")
	}
	if _, err := contentcore.PushChannelWiring(contentcore.PushChannelFlags{}, "{}", ""); err == nil {
		t.Fatal("orphan fcm credentials without provider must refuse")
	}
}
