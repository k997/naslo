package managercore

// storagescan_test.go — 设备扫描腿的装配钉测(naslo-8rsl;cmd/nasd 的
// storage_scan_test.go 同域钉测的 Manager 侧移植,只钉装配事实,不复制
// 域判定测试):台账的 per-boot 世代契约、观察投影的覆盖度契约。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/platform/hw"
)

// cannedLSBLK 是 hw.CommandRunner 的罐头实现(两盘拓扑:一带 ext4 分区
// 的系统盘形态 + 一块空白盘),让扫描腿在测试机上有确定答案。
type cannedManagerLSBLK struct{ stdout string }

func (c cannedManagerLSBLK) Run(ctx context.Context, argv []string) ([]byte, error) {
	return []byte(c.stdout), nil
}

const twoDiskManagerLSBLK = `{"blockdevices":[
	{"name":"sda","maj:min":"8:0","type":"disk","size":8589934592,"ro":false,
	 "children":[{"name":"sda1","maj:min":"8:1","type":"part","size":6442450944,"fstype":"ext4","uuid":"u-root","label":"rootfs"}]},
	{"name":"sdb","maj:min":"8:16","type":"disk","size":8589934592,"ro":false}
]}`

// TestManagerBootScanStoreGenerational 钉台账的世代契约:同 boot 追加内
// LatestScan 取最新一笔;新 boot 不借旧世代的结果(重启即新世代);未知
// 世代是 (nil,nil) 的诚实缺席,不是错误。
func TestManagerBootScanStoreGenerational(t *testing.T) {
	store := newBootScanStore()
	first := storage.CommittedScan{ScanID: "scan-1", BootID: "boot-a", Coverage: storage.DeviceCoverageComplete}
	second := storage.CommittedScan{ScanID: "scan-2", BootID: "boot-a", Coverage: storage.DeviceCoverageComplete}
	otherBoot := storage.CommittedScan{ScanID: "scan-3", BootID: "boot-b", Coverage: storage.DeviceCoveragePartial}
	for _, s := range []storage.CommittedScan{first, second, otherBoot} {
		if err := store.RecordScan(context.Background(), s); err != nil {
			t.Fatalf("RecordScan: %v", err)
		}
	}
	got, err := store.LatestScan(context.Background(), "boot-a")
	if err != nil || got == nil || got.ScanID != "scan-2" {
		t.Fatalf("LatestScan(boot-a) = %+v, %v; want scan-2 (generation-internal latest)", got, err)
	}
	got, err = store.LatestScan(context.Background(), "boot-b")
	if err != nil || got == nil || got.ScanID != "scan-3" {
		t.Fatalf("LatestScan(boot-b) = %+v, %v; want scan-3 (cross-boot isolation)", got, err)
	}
	got, err = store.LatestScan(context.Background(), "boot-unknown")
	if err != nil || got != nil {
		t.Fatalf("LatestScan(unknown boot) = %+v, %v; want (nil, nil) — honest absence", got, err)
	}
}

// TestManagerScanObserverProjectsHardware 钉观察投影:罐头 lsblk + 真实
// 控制面解析(dataDir 在场)→ 判定输入携带两盘行与控制面排除集。覆盖度
// 不钉绝对值(辅助源 statfs 的可达性是宿主环境事实,nasd 同钉),只钉投
// 影事实;观察时间戳是现取事实(collected ≥ started)。
func TestManagerScanObserverProjectsHardware(t *testing.T) {
	dir := t.TempDir()
	restore := swapUdevSettleForTest(func(ctx context.Context) error { return nil })
	defer restore()
	obs := deviceGraphObserver{real: &hw.Real{Runner: cannedManagerLSBLK{stdout: twoDiskManagerLSBLK}}, dataDir: dir}
	out, err := obs.ObserveDeviceGraph(context.Background())
	if err != nil {
		t.Fatalf("ObserveDeviceGraph: %v", err)
	}
	if len(out.ControlPlaneDevices) != 1 || out.ControlPlaneDevices[0] == "" {
		t.Fatalf("control-plane devices = %v, want the data dir's device", out.ControlPlaneDevices)
	}
	var sawDisk, sawBlank int
	for _, d := range out.Devices {
		if d.MajorMinor == "8:0" {
			sawDisk++
		}
		if d.MajorMinor == "8:16" {
			sawBlank++
		}
	}
	if sawDisk != 1 || sawBlank != 1 {
		t.Fatalf("projected devices = %+v, want 8:0 and 8:16 exactly once each", out.Devices)
	}
	if out.CollectedAt.Before(out.StartedAt) {
		t.Fatalf("collected %s before started %s — timestamps are observed facts", out.CollectedAt, out.StartedAt)
	}
}

// TestManagerScanObserverCoverageDegradesHonestly 钉覆盖度降级:控制面数
// 据目录缺席时覆盖度永远不得是 COMPLETE 并记源错误——「未解析的控制面
// 设备永远不能读成无系统盘」。(控制面缺席对 COMPLETE 的降级在装配投影
// 单列;环境自身 PARTIAL 的宿主上本钉仍成立——COMPLETE 是被禁词形。)
func TestManagerScanObserverCoverageDegradesHonestly(t *testing.T) {
	restore := swapUdevSettleForTest(func(ctx context.Context) error { return nil })
	defer restore()
	obs := deviceGraphObserver{real: &hw.Real{Runner: cannedManagerLSBLK{stdout: twoDiskManagerLSBLK}}, dataDir: "/nonexistent/naslo-manager-test-dir"}
	out, err := obs.ObserveDeviceGraph(context.Background())
	if err != nil {
		t.Fatalf("ObserveDeviceGraph: %v", err)
	}
	if out.Coverage == storage.DeviceCoverageComplete {
		t.Fatalf("coverage = COMPLETE with an unresolved control-plane directory — a coverage gap must not read as completeness")
	}
	if len(out.ControlPlaneDevices) != 0 {
		t.Fatalf("control-plane devices = %v, want empty (the directory does not exist)", out.ControlPlaneDevices)
	}
	var noted bool
	for _, se := range out.SourceErrs {
		if strings.Contains(se, "control-plane") {
			noted = true
		}
	}
	if !noted {
		t.Fatalf("source errors %v carry no control-plane note — the gap list must name its gap", out.SourceErrs)
	}
}
