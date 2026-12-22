package system

// commands_readback_test.go — 设置动词的写后必观察钉测(纪律 1:「reload
// ACK、exit 0、保存成功都不是证据」):假工具报 set 成功(exit 0)但读回
// 值不符时,Set* 必须失败 typed INTERNAL,不得把 exit 0 当成功交付。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// fakeStateFiles 是假工具的全部状态/标记文件(reset 的全集)。
var fakeStateFiles = []string{
	"hostname.state", "hostname.sabotage",
	"tz.state", "tz.sabotage",
	"ntp.state", "ntp.sabotage",
	"ntpsync.state",
}

// resetFakeState 清空假工具状态与 sabotage 标记(测试自定起态;完成后
// 再清一次,测试间不串扰)。
func resetFakeState(t *testing.T) {
	t.Helper()
	for _, f := range fakeStateFiles {
		if err := os.Remove(filepath.Join(fakeToolsDir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("reset fake state %s: %v", f, err)
		}
	}
	t.Cleanup(func() {
		for _, f := range fakeStateFiles {
			_ = os.Remove(filepath.Join(fakeToolsDir, f))
		}
	})
}

// writeFakeState 写一个假工具状态文件(内容原样成为 show 应答)。
func writeFakeState(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(fakeToolsDir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write fake state %s: %v", name, err)
	}
}

// lieFakeState 铺「命令说谎」的世界:状态停在 body,set 动词报成功但不
// 落状态(sabotage 标记),读回因此与 set 值不符。
func lieFakeState(t *testing.T, key, body string) {
	t.Helper()
	writeFakeState(t, key+".state", body)
	writeFakeState(t, key+".sabotage", "")
}

// TestSetHostnameReadsBackWrittenState:set 成功后必须读回静态 hostname
// 比对;假工具报成功但世界没变 → typed INTERNAL,不交付 exit 0。
func TestSetHostnameReadsBackWrittenState(t *testing.T) {
	resetFakeState(t)
	if err := SetHostname(context.Background(), "nas-01"); err != nil {
		t.Fatalf("SetHostname honest leg: %v", err)
	}
	lieFakeState(t, "hostname", "old-host\n")
	if err := SetHostname(context.Background(), "nas-02"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("SetHostname with a lying tool = %v, want typed INTERNAL (read-back mismatch)", err)
	}
}

// TestSetTimezoneReadsBackWrittenState:时区 set 成功后读回 Timezone 属性
// 比对;读回不符 → typed INTERNAL。
func TestSetTimezoneReadsBackWrittenState(t *testing.T) {
	resetFakeState(t)
	if err := SetTimezone(context.Background(), "Asia/Shanghai"); err != nil {
		t.Fatalf("SetTimezone honest leg: %v", err)
	}
	lieFakeState(t, "tz", "Timezone=UTC\n")
	if err := SetTimezone(context.Background(), "Asia/Tokyo"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("SetTimezone with a lying tool = %v, want typed INTERNAL (read-back mismatch)", err)
	}
}

// TestSetNTPReadsBackEnabledState:NTP 开关 set 成功后读回 enabled 态
// (set-ntp 写的开关事实,与 NTPSynchronized 的同步观察分家)比对;
// 读回不符 → typed INTERNAL。
func TestSetNTPReadsBackEnabledState(t *testing.T) {
	resetFakeState(t)
	if err := SetNTP(context.Background(), true); err != nil {
		t.Fatalf("SetNTP honest leg: %v", err)
	}
	lieFakeState(t, "ntp", "NTP=no\n")
	if err := SetNTP(context.Background(), true); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("SetNTP with a lying tool = %v, want typed INTERNAL (read-back mismatch)", err)
	}
}
