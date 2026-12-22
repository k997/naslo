package system

// diskobs_test.go — 磁盘观察面的钉测(纪律 9:词形不凭文档/记忆/想象
// 写,解析直喂真机逐字样本)。样本出处(唯一出处,一个事实一个归属):
//   - testdata/smartctl_health_ok_virtio.json:smartctl 7.4 @ Debian 13
//     VM 节点 nas-a(192.168.79.11,virtio-scsi 盘 /dev/sda,root)的
//     `smartctl --json -H -A /dev/sda` 逐字输出,2026-10-08 捕获;
//   - testdata/smartctl_open_denied.json:smartctl 7.5 @ 开发宿主非
//     root 对 /dev/sda 的同向量逐字输出(exit 2 + messages 信封),
//     2026-10-08 捕获。
// 两台真机、两个版本的词形一致,是本解析的合法性证据。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

const diskTestScanLine = "  /dev/sda -d scsi # /dev/sda, SCSI device\n"

// fakeRunner 是 smart.CommandRunner 的假:按冻结向量的子命令词路由——
// --scan 回 scan 文本,--json -H -A 回钉样 JSON(与真实 smartctl 的
// 双向量形状同构)。
type fakeRunner struct {
	scan   string
	health string
	exit   int
	err    error
}

func (f fakeRunner) Run(_ context.Context, argv []string) ([]byte, int, error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	if len(argv) > 1 && argv[1] == "--scan" {
		return []byte(f.scan), 0, nil
	}
	return []byte(f.health), f.exit, nil
}

func mustFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return string(b)
}

func TestDiskSourceObservePinsRealMachineWordShapes(t *testing.T) {
	// 健康路径:7.4 真机 root 样本——passed=true、温度读数(0)逐字透
	// 传:0 是 virtio 设备自报的读数,绝不折叠成「不可观察」。
	src, err := NewDiskSource("smartctl", fakeRunner{
		scan:   diskTestScanLine,
		health: mustFixture(t, "smartctl_health_ok_virtio.json"),
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(snap.Disks) != 1 {
		t.Fatalf("disks: got %d, want 1", len(snap.Disks))
	}
	d := snap.Disks[0]
	if d.Device != "/dev/sda" {
		t.Fatalf("device: %q", d.Device)
	}
	if d.HealthPassed == nil || !*d.HealthPassed {
		t.Fatalf("healthPassed: %+v, want &true", d.HealthPassed)
	}
	if d.Temperature == nil || *d.Temperature != 0 {
		t.Fatalf("temperature: %+v, want &0 (a REAL device-reported reading, not absence)", d.Temperature)
	}
	if d.Detail != "" {
		t.Fatalf("detail: %q, want empty on a full reading", d.Detail)
	}
}

func TestDiskSourceOpenDeniedIsPerDeviceUnknown(t *testing.T) {
	// 非 root 路径:7.5 真机信封样本——exit 2 + Permission denied 词,
	// 两轴 Unknown,Detail 携带 smartctl 的原话,绝不猜健康。
	src, err := NewDiskSource("smartctl", fakeRunner{
		scan:   diskTestScanLine,
		health: mustFixture(t, "smartctl_open_denied.json"),
		exit:   2,
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(snap.Disks) != 1 {
		t.Fatalf("disks: got %d, want 1", len(snap.Disks))
	}
	d := snap.Disks[0]
	if d.Temperature != nil || d.HealthPassed != nil {
		t.Fatalf("axes must be Unknown (nil) on open-denied: %+v", d)
	}
	if !strings.Contains(d.Detail, "Permission denied") {
		t.Fatalf("detail must carry smartctl's own words verbatim: %q", d.Detail)
	}
}

func TestDiskSourceScanEmptyIsLegalAbsence(t *testing.T) {
	src, err := NewDiskSource("smartctl", fakeRunner{})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(snap.Disks) != 0 {
		t.Fatalf("disks: got %d, want 0 (no disks is a legal absence)", len(snap.Disks))
	}
}

func TestDiskSourceBinaryAbsentIsUnsupported(t *testing.T) {
	// exec.ErrNotFound 链(ExecRunner 的真实形状)→ typed UNSUPPORTED。
	src, err := NewDiskSource("smartctl", fakeRunner{
		err: fmt.Errorf("run smartctl: %w", &exec.Error{Name: "smartctl", Err: exec.ErrNotFound}),
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	_, err = src.Observe(context.Background())
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("binary absent must be typed UNSUPPORTED, got: %v", err)
	}
}

func TestDiskSourceCorruptPayloadFailsTheRound(t *testing.T) {
	// 通道腐败(顶层不是对象):typed 上抛整轮作废,绝不化妆成缺席。
	src, err := NewDiskSource("smartctl", fakeRunner{
		scan:   diskTestScanLine,
		health: "not json at all",
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	_, err = src.Observe(context.Background())
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("corrupt payload must be typed SCHEMA_INVALID, got: %v", err)
	}
}

func TestDiskSourceDeviceMismatchIsChannelCorruption(t *testing.T) {
	src, err := NewDiskSource("smartctl", fakeRunner{
		scan:   diskTestScanLine,
		health: `{"device":{"name":"/dev/sdb"},"smartctl":{"exit_status":0}}`,
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	_, err = src.Observe(context.Background())
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("device mismatch must be typed SCHEMA_INVALID, got: %v", err)
	}
}

func TestDiskSourceUnknownExitCodeIsPerDeviceUnknown(t *testing.T) {
	src, err := NewDiskSource("smartctl", fakeRunner{
		scan:   diskTestScanLine,
		health: `{"device":{"name":"/dev/sda"},"smartctl":{"exit_status":8}}`,
		exit:   8,
	})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	snap, err := src.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	d := snap.Disks[0]
	if d.Temperature != nil || d.HealthPassed != nil {
		t.Fatalf("unclassified exit must leave axes Unknown: %+v", d)
	}
	if !strings.Contains(d.Detail, "unclassified code 8") {
		t.Fatalf("detail must carry the raw code: %q", d.Detail)
	}
}

func TestParseDiskHealthKeyAbsenceIsDetailNotGuess(t *testing.T) {
	// exit 0 但无 smart_status/temperature 键(设备/版本差异的合法缺席
	// 形态):两轴 nil,Detail 说明缺席,不造零值。
	r, err := parseDiskHealth("/dev/sdz", `{"device":{"name":"/dev/sdz"},"smartctl":{"exit_status":0}}`)
	if err != nil {
		t.Fatalf("parseDiskHealth: %v", err)
	}
	if r.Temperature != nil || r.HealthPassed != nil {
		t.Fatalf("absent keys must leave axes nil: %+v", r)
	}
	if r.Detail == "" {
		t.Fatalf("absence must be stated in detail")
	}
}

func TestDiskSourceScanStartFailureIsHostCommandFailed(t *testing.T) {
	src, err := NewDiskSource("smartctl", fakeRunner{err: errors.New("fork failed")})
	if err != nil {
		t.Fatalf("NewDiskSource: %v", err)
	}
	_, err = src.Observe(context.Background())
	if !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("non-NotFound start failure must be HOST_COMMAND_FAILED, got: %v", err)
	}
}
