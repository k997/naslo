package smart

// 真实字节钉测(naslo-13e0,纪律 9):解析层吃本包 testdata/ 的真机捕获
// ——2026-10-13,VM nas-b,smartctl 7.4,QEMU virtio-scsi 数据盘 /dev/sda
// (serial NASDISK1),sudo -n /usr/sbin/smartctl 经 ./vm exec 场景同款
// 通道;出处/退出码/采集命令与 VM 边界逐字见 testdata/README.md。全部
// 为纯逻辑测试,恒跑(无二进制环境的真实命令腿仍按 smart_test.go 的
// realBinary 门 skip,语义不变)。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func mustCapture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("capture %s: %v", name, err)
	}
	return string(raw)
}

// TestParseDeviceInfoRealCapture 钉 `-i` 实得 info 面(QEMU scsi-hd,
// exit 0):全字段逐字,SMART 能力线为实捕 Unavailable 词形。
func TestParseDeviceInfoRealCapture(t *testing.T) {
	info, err := ParseDeviceInfo(mustCapture(t, "smartctl-info-scsi.txt"))
	if err != nil {
		t.Fatalf("real info face: %v", err)
	}
	if info.Vendor != "QEMU" || info.Product != "QEMU HARDDISK" || info.Revision != "2.5+" {
		t.Fatalf("identity = %s/%s/%s, want QEMU/QEMU HARDDISK/2.5+", info.Vendor, info.Product, info.Revision)
	}
	if info.SerialNumber != "NASDISK1" {
		t.Fatalf("serial = %q, want NASDISK1", info.SerialNumber)
	}
	if info.UserCapacityBytes != 8_589_934_592 {
		t.Fatalf("capacity = %d, want 8,589,934,592 (real bytes)", info.UserCapacityBytes)
	}
	if info.SmartSupport != SmartSupportUnavailable {
		t.Fatalf("smart support = %v, want the pinned Unavailable face", info.SmartSupport)
	}
}

// TestParseDeviceInfoRefusesUnpinnedFaces 钉两类实捕拒绝形:virtio-blk
// 的 CLI 拒绝面(exit 1,"Unable to detect device type")不是 info 节;
// 以及词形篡改(SMART 能力线换措辞)必须 typed 拒绝——解析器不猜。
func TestParseDeviceInfoRefusesUnpinnedFaces(t *testing.T) {
	if _, err := ParseDeviceInfo(mustCapture(t, "smartctl-info-virtioblk.txt")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("virtio-blk CLI-refusal face must refuse typed, got %v", err)
	}
	tampered := strings.Replace(mustCapture(t, "smartctl-info-scsi.txt"),
		smartSupportWord, "Enabled - whatever a future dialect says", 1)
	if _, err := ParseDeviceInfo(tampered); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unpinned SMART-support wording must refuse typed, got %v", err)
	}
	// 必需键缺席(逐行摘除 Serial number 行,不依赖列宽字面):
	var kept []string
	for _, line := range strings.Split(mustCapture(t, "smartctl-info-scsi.txt"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Serial number:") {
			continue
		}
		kept = append(kept, line)
	}
	if _, err := ParseDeviceInfo(strings.Join(kept, "\n")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing required key must refuse typed, got %v", err)
	}
}

// TestParseSelftestLogRealCapture 钉 `-l selftest` 实得面:exit 4 的
// capability-absent 词形是确定性观察(设备不具备自检日志能力);表行形
// 出现即 typed 拒绝(词形未钉,后置裁决见 testdata/README.md)。
func TestParseSelftestLogRealCapture(t *testing.T) {
	log, err := ParseSelftestLog(mustCapture(t, "smartctl-selftestlog-unsupported.txt"))
	if err != nil {
		t.Fatalf("real selftest-log face: %v", err)
	}
	if log.Capability != SelftestCapabilityAbsent {
		t.Fatalf("capability = %v, want the pinned absent face", log.Capability)
	}
	// 表词形(未钉)出现即拒绝——真实盘捕获落地前不发明行形。
	if _, err := ParseSelftestLog("=== START OF READ SMART DATA SECTION ===\n# 1 Short offline Completed 00% 1234 -\n"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unpinned table line must refuse typed, got %v", err)
	}
	if _, err := ParseSelftestLog(""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty output must refuse typed, got %v", err)
	}
}

// TestSelftestTriggerRealCapture 钉 `-t short` 实得回执面:设备以
// unsupported opcode 当场拒绝——确定性失败,重试无意义(纪律 6)。
func TestSelftestTriggerRealCapture(t *testing.T) {
	verdict, err := SelftestTriggerVerdictOf(mustCapture(t, "smartctl-selftest-trigger-unsupported.txt"))
	if err != nil {
		t.Fatalf("real trigger face: %v", err)
	}
	if verdict != SelftestTriggerDeviceUnsupported {
		t.Fatalf("verdict = %v, want the pinned device-unsupported face", verdict)
	}
	// 未钉词形 typed 拒绝(accepted 面的措辞要等真盘捕获)。
	if _, err := SelftestTriggerVerdictOf("Please wait 1 minutes for test to complete.\n"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unpinned accepted-face wording must refuse typed, got %v", err)
	}
	// Long 触发同词尾(措辞按实捕后缀钉,kind 词不参与匹配)。
	verdict, err = SelftestTriggerVerdictOf("Long offline self test failed [unsupported scsi opcode]\n")
	if err != nil || verdict != SelftestTriggerDeviceUnsupported {
		t.Fatalf("long trigger = %v %v, want the same device-unsupported verdict", verdict, err)
	}
}

// TestAttributesFaceBoundaryCaptured 钉 VM 边界的字节事实:`-A` 属性面
// 在 QEMU 盘上实得为空节(exit 0,表头之外零行)——属性行解析因此后置
// (testdata/README.md),这两个文件是边界证据,不是可解析词形。
func TestAttributesFaceBoundaryCaptured(t *testing.T) {
	text := mustCapture(t, "smartctl-attributes-empty.txt")
	if !strings.Contains(text, "=== START OF READ SMART DATA SECTION ===") {
		t.Fatalf("attribute capture lacks the section header: %q", text)
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" ||
			strings.HasPrefix(line, "smartctl ") ||
			strings.HasPrefix(line, "Copyright (C)") ||
			strings.HasPrefix(line, "===") {
			continue
		}
		t.Fatalf("attribute capture grew rows (device dialect changed?): %q", line)
	}

	// json 面:exit_status 0,信封无任何属性键。
	var envelope struct {
		Smartctl struct {
			ExitStatus int `json:"exit_status"`
		} `json:"smartctl"`
	}
	if err := json.Unmarshal([]byte(mustCapture(t, "smartctl-attributes-empty.json")), &envelope); err != nil {
		t.Fatalf("attributes json envelope: %v", err)
	}
	if envelope.Smartctl.ExitStatus != 0 {
		t.Fatalf("attributes json exit_status = %d, want 0", envelope.Smartctl.ExitStatus)
	}
	if strings.Contains(mustCapture(t, "smartctl-attributes-empty.json"), "ata_smart_attributes") {
		t.Fatal("empty-face capture unexpectedly carries attribute keys")
	}
}

// TestSelftestLogJSONFaceEnvelope 钉 `-l selftest` 的 json 词形面:
// exit_status 4,信封无 selftest 键(设备不支持在 json 面同样成立)。
func TestSelftestLogJSONFaceEnvelope(t *testing.T) {
	raw := mustCapture(t, "smartctl-selftestlog-unsupported.json")
	var envelope struct {
		Smartctl struct {
			ExitStatus int `json:"exit_status"`
		} `json:"smartctl"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("selftest-log json envelope: %v", err)
	}
	if envelope.Smartctl.ExitStatus != 4 {
		t.Fatalf("selftest-log json exit_status = %d, want 4 (bit 2, other smartctl error)", envelope.Smartctl.ExitStatus)
	}
	if strings.Contains(raw, "scsi_self_test_log") || strings.Contains(raw, "ata_smart_self_test_log") {
		t.Fatal("capability-absent capture unexpectedly carries selftest keys")
	}
}
