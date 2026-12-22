//go:build linux

package main

// storage_sharing_adapters.go — 设备扫描台账的 harness 装配(naslo-axg;
// naslo-qko 收敛后本文件只剩扫描协调器装配:共享/存储面的域 → api 投影
// 已同源 internal/assembly,生产与 harness 唯一实现)。
//
// 扫描协调器装配两侧各留组合根自建(有意分叉,不是漏收敛):生产腿
// (cmd/nasd/storage_scan.go)在观察前带 udevadm settle 传播屏障
// (naslo-w10 取证:效应落盘后 udevd 异步刷新 fs 身份库,约 100ms 窗内
// 的旧读数会裁决在旧世界上)并留白盒缝供钉测;harness 只做按需读取
// (场景命中才触发扫描,无 mkfs 类效应),刻意保持测试环境零 exec——
// 共享这一份会给 e2e 引入 udevadm 副作用,超出纯结构重构的边界。
// 磁盘/空间行的 api 投影面(StorageDiskSurface/StorageSpaceSurface)仍
// 是同源的,漂移风险只在协调器装配这一小截,由本注记钉住。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"naslo/internal/domain/storage"
	"naslo/internal/ids"
	"naslo/internal/platform/hw"
)

// bootScanStore 是 DeviceScanStore 的内存实现:per-boot 保序(按落账顺序)。
type bootScanStore struct {
	mu    sync.Mutex
	scans map[string][]storage.CommittedScan
}

func newBootScanStore() *bootScanStore {
	return &bootScanStore{scans: map[string][]storage.CommittedScan{}}
}

func (s *bootScanStore) RecordScan(_ context.Context, scan storage.CommittedScan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scans[scan.BootID] = append(s.scans[scan.BootID], scan)
	return nil
}

func (s *bootScanStore) LatestScan(_ context.Context, bootID string) (*storage.CommittedScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.scans[bootID]
	if len(rows) == 0 {
		return nil, nil
	}
	out := rows[len(rows)-1]
	return &out, nil
}

// deviceGraphObserver 在 hw.Real 之上实现 storage.DeviceGraphObserver;
// 控制面设备解析缺席时 COMPLETE 降级 PARTIAL 并记源错误。
type deviceGraphObserver struct {
	real    *hw.Real
	dataDir string
}

func (o deviceGraphObserver) ObserveDeviceGraph(ctx context.Context) (*storage.DeviceObservation, error) {
	obs, err := o.real.Observe(ctx)
	if err != nil {
		return nil, fmt.Errorf("nasd-e2e: device graph observation: %w", err)
	}
	out := &storage.DeviceObservation{
		ScanID:    ids.NewUID("hwobs-"),
		Coverage:  projectDeviceCoverage(obs.Coverage),
		StartedAt: obs.StartedAt,
	}
	if obs.CompletedAt.After(out.StartedAt) {
		out.CollectedAt = obs.CompletedAt
	} else {
		out.CollectedAt = obs.StartedAt
	}
	for _, se := range obs.SourceErrs {
		out.SourceErrs = append(out.SourceErrs, se.Source+": "+se.Err)
	}
	for _, n := range obs.Nodes {
		out.Devices = append(out.Devices, storage.ObservedDevice{
			MajorMinor: n.MajorMinor, Name: n.Name, ParentMajorMinor: n.ParentMajorMinor,
			DeviceType: n.Type, SizeBytes: n.SizeBytes, ReadOnly: n.ReadOnly,
			Fstype: n.Fstype, UUID: n.UUID, Label: n.Label,
			WWN: n.WWN, Serial: n.Serial, IOErrCount: n.IOErrCount,
		})
	}
	for _, m := range obs.Mounts {
		out.Mounts = append(out.Mounts, storage.ObservedDeviceMount{
			Device: m.Device, MountPoint: m.MountPoint,
			Fstype: m.Fstype, ReadOnly: m.ReadOnly,
		})
	}
	cp, err := hw.DeviceOfPath(o.dataDir)
	switch {
	case err == nil:
		out.ControlPlaneDevices = []string{cp}
	case errors.Is(err, fs.ErrNotExist):
		out.SourceErrs = append(out.SourceErrs,
			"control-plane: data directory is absent: "+o.dataDir)
	default:
		out.SourceErrs = append(out.SourceErrs,
			"control-plane: data directory device unresolved: "+err.Error())
	}
	if len(out.ControlPlaneDevices) == 0 && out.Coverage == storage.DeviceCoverageComplete {
		out.Coverage = storage.DeviceCoveragePartial
	}
	return out, nil
}

func projectDeviceCoverage(c hw.Coverage) storage.DeviceCoverage {
	switch c {
	case hw.CoverageFull:
		return storage.DeviceCoverageComplete
	case hw.CoverageFailed:
		return storage.DeviceCoverageFailed
	default:
		return storage.DeviceCoveragePartial
	}
}

// newDeviceScanCoordinator 构造 harness 的扫描协调器(每进程一个,重启即
// 新世代;预算走域缺省)。
func newDeviceScanCoordinator(real *hw.Real, dataDir string) *storage.DeviceScanCoordinator {
	return storage.NewDeviceScanCoordinator(
		newBootScanStore(),
		deviceGraphObserver{real: real, dataDir: dataDir},
		ids.NewUID("boot-"),
		storage.DeviceObserverBudgets{},
		nil)
}
