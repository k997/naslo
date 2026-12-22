package managercore

// storagescan.go — 设备扫描台账的装配(naslo-8rsl;cmd/nasd(已退役,naslo-mht4)/storage_scan.go
// 的过渡复制,按本包「过渡复制」裁决改包名裁剪:裁掉 resolveDeviceRefByRdev
// ——它服务于创建/销毁链的挂载引用解析,本竖切该族仍诚实缺席;扫描腿本体
// 逐字保留,原文件纪律说明随码保留)。
//
// storage 域的 DeviceScanCoordinator 需要两个装配注入端口:DeviceScanStore
// (扫描台账)与 DeviceGraphObserver(设备级观察)。本文件给出生产形状:
//
//   - bootScanStore:进程内 per-boot 保序台账。域端口契约明文允许内存
//     形态("实现自由选择持久化或在内存保序",devicesweep.go);扫描的
//     世代语义(new boot 不借旧 COMPLETE 结果)由"每进程一个 coordinator、
//     每 coordinator 一个 bootID"结构性兑现——重启即新进程即新世代,旧
//     行自然不可达,没有第二份状态要清理。
//   - deviceGraphObserver:hw.Real 全机观察(冻结 lsblk 向量 + mountinfo)
//     到 storage.DeviceObservation 的逐字段投影。判定语义(JudgeCandidates)
//     全在域,本适配零复制;覆盖度折叠 hw 的三态(FULL/PARTIAL/FAILED),
//     但控制面设备解析失败时显式降级 PARTIAL 并记源错误——域纪律"未解析
//     的控制面设备永远不能读成无系统盘"(devicegraph.go ControlPlaneDevices
//     契约),装配不供给排除集就不得报 COMPLETE。
//
// 协调器的消费腿(LatestScan/EnsureFresh)是按需的:API 读面触发一次有
// 配额的新鲜化(域 Wait 预算),装配不另起后台扫描循环(没有消费者可观
// 察的副作用就轮询是 invented policy,工程纪律 10;域 SweepPass 维护入口
// 留给未来出现常驻消费者时再接)。
//
// 跨库边界(§1.1):扫描台账是 Manager 本机观察事实(内存,per-boot),
// 不落任何库;space 台账行不在这里产生。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/ids"
	"naslo/internal/platform/hw"
)

// bootScanStore 是 DeviceScanStore 的内存实现:per-boot 保序(按落账顺序),
// LatestScan 返回该 boot 世代的最后一笔(域契约的"世代内单调序"由追加
// 序兑现)。锁护并发落账;进程死亡即台账消失(世代语义,见文件头)。
type bootScanStore struct {
	mu    sync.Mutex
	scans map[string][]storage.CommittedScan
}

func newBootScanStore() *bootScanStore {
	return &bootScanStore{scans: map[string][]storage.CommittedScan{}}
}

// bootScanRetention 是每 boot 世代的台账保留笔数(naslo-uc88):域契约只
// 要求 LatestScan 返回世代内最新一笔,历史无消费方;常驻可用性循环按
// MaxAge 周期重扫,无界追加是慢性内存增长(每笔含 Devices+Judged+Mounts
// 全向量)。保留最近数笔作诊断缓冲,裁剪不改变世代/单调语义。
const bootScanRetention = 8

func (s *bootScanStore) RecordScan(_ context.Context, scan storage.CommittedScan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := append(s.scans[scan.BootID], scan)
	if excess := len(rows) - bootScanRetention; excess > 0 {
		copy(rows, rows[excess:])
		rows = rows[:bootScanRetention]
	}
	s.scans[scan.BootID] = rows
	return nil
}

func (s *bootScanStore) LatestScan(_ context.Context, bootID string) (*storage.CommittedScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.scans[bootID]
	if len(rows) == 0 {
		return nil, nil // 该世代还没有任何扫描(nil,nil 是域契约的诚实缺席)
	}
	out := rows[len(rows)-1]
	return &out, nil
}

// deviceGraphObserver 在 hw.Real 之上实现 storage.DeviceGraphObserver:一次
// 全机观察投影为域判定消费的事实向量。字段逐字搬运(DeviceNode→ObservedDevice
// 是同形投影,判定语义零复制);覆盖度按域契约折叠——控制面设备解析缺席
// 时 COMPLETE 降级 PARTIAL 并记源错误(缺口清单,不是静默收窄)。
type deviceGraphObserver struct {
	real *hw.Real
	// dataDir 是控制面数据目录(Manager 自持库的宿主);其属主文件
	// 系统的 major:minor 就是 ControlPlaneDevices(系统盘排除证据)。每扫
	// 描现解析(一次 lstat 级读),不缓存——数据目录搬家后的第一笔扫描即
	// 见新事实。
	dataDir string
}

// udevSettleTimeout 是观察前 udev 事件队列的排空上限。空队列上的 settle
// 是毫秒级;上限只防 udevd 自身打满,远小于扫描 Timeout 预算。这是调用侧
// 传播屏障预算;子进程本身的注册表面下限在 udevcommands.go 的类预算
// (15s,executil 强制项),正常路径本预算先到期。
const udevSettleTimeout = 5 * time.Second

// udevSettle 是观察通道的传播屏障(可测替身缝;生产实现走 settleUdev)。
var udevSettle = settleUdev

// swapUdevSettleForTest 临时替换传播屏障,返回恢复函数(测试缝:
// contentcore 的 swapManagerProbeTTLForTest 同形;让装配钉测不 exec
// udevadm)。
func swapUdevSettleForTest(f func(ctx context.Context) error) func() {
	prev := udevSettle
	udevSettle = f
	return func() { udevSettle = prev }
}

// settleUdev 在观察前排空 udev 事件队列。为什么必须:naslo-w10 复跑取证
// (mkfs-vertical-20261007-043930.log)——mkfs 落盘后内核在写打开的块设备
// 关闭时发 change uevent,udevd 异步重探并把 fs 身份写进它的数据库,而
// lsblk 的 UUID/FSTYPE 读的正是这份库(uid 999 读不了块设备节点,实测
// EACCES):效应返回后立刻重观察,会拿到约 100ms 传播窗内的旧读数,空盘
// 闸与写后必观察全都裁决在旧世界上。settle 让每笔观察成为「已排队事件
// 全部处理完」的世界读数。udevadm 缺席/失败不中断观察:记源注记如实上屏
// (传播屏障缺席不是覆盖度缺口,正确性由闸对 COMPLETE+新鲜度的裁决承担
// ——最坏情况是诚实 OBSERVATION_STALE,不是 fail-open)。
//
// spawn 通道是 executil 编译期注册类(udevcommands.go,naslo-tke3):二进制
// 由注册表钉死为 init() 解析的绝对路径,参数过 ExactArgs 白名单,子进程只
// 见最小显式环境——argv[0] 裸名的 PATH 解析与父环境全量继承面已关闭。
// 失败语义与旧裸 exec 通道逐字同构:非零退出/缺席/被杀都折成一条错误
// (消息携带合并输出),消费方(SourceErrs)按文本如实上屏,不分类。
func settleUdev(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, udevSettleTimeout)
	defer cancel()
	res, err := executil.Run(ctx, ClassUdevSettle, udevSettleArgs, nil)
	if err != nil {
		return fmt.Errorf("udevadm settle: %v: %s", err, strings.TrimSpace(string(settleOutput(res))))
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("udevadm settle: exit status %d: %s", res.ExitCode, strings.TrimSpace(string(settleOutput(res))))
	}
	return nil
}

// settleOutput 把 executil 的分离捕获折回旧通道 CombinedOutput 的合并
// 输出语义(stdout→stderr 串接;smart.mergedOutput 同形)。
func settleOutput(res executil.Result) []byte {
	out := make([]byte, 0, len(res.Stdout)+len(res.Stderr))
	out = append(out, res.Stdout...)
	out = append(out, res.Stderr...)
	return out
}

func (o deviceGraphObserver) ObserveDeviceGraph(ctx context.Context) (*storage.DeviceObservation, error) {
	var settleErr error
	if err := udevSettle(ctx); err != nil {
		settleErr = err // 如实记录,不中断观察(见 settleUdev 注)
	}
	obs, err := o.real.Observe(ctx)
	if err != nil {
		return nil, fmt.Errorf("nas-manager: device graph observation: %w", err)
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
	if settleErr != nil {
		out.SourceErrs = append(out.SourceErrs, "udev-settle: "+settleErr.Error())
	}
	for _, se := range obs.SourceErrs {
		out.SourceErrs = append(out.SourceErrs, se.Source+": "+se.Err)
	}
	for _, n := range obs.Nodes {
		class, shared := storage.DeviceClassification(n.Transport)
		out.Devices = append(out.Devices, storage.ObservedDevice{
			MajorMinor:       n.MajorMinor,
			Name:             n.Name,
			ParentMajorMinor: n.ParentMajorMinor,
			DeviceType:       n.Type,
			SizeBytes:        n.SizeBytes,
			ReadOnly:         n.ReadOnly,
			Fstype:           n.Fstype,
			UUID:             n.UUID,
			Label:            n.Label,
			WWN:              n.WWN,
			Serial:           n.Serial,
			Transport:        n.Transport,
			DeviceClass:      class,
			SharedAccess:     shared,
			IOErrCount:       n.IOErrCount,
		})
	}
	for _, m := range obs.Mounts {
		out.Mounts = append(out.Mounts, storage.ObservedDeviceMount{
			Device:     m.Device,
			MountPoint: m.MountPoint,
			Fstype:     m.Fstype,
			ReadOnly:   m.ReadOnly,
			// statfs 双轴投影(naslo-6jw:ObservedMountSpace 的生产腿)。
			// 两通道独立缺席:statfs 失败但错误计数可读时仍携带 IOErrors
			//(确证 I/O 错误不因容量通道失灵而丢失);两通道全缺席保持
			// nil——Unknown,不填零。
			Space: projectMountSpace(m),
		})
	}
	// 控制面排除集(域契约:缺席 = 覆盖缺口,不得判 COMPLETE)。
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

// projectDeviceCoverage 折叠 hw 覆盖三态到域三态:FULL(两主源全成)→
// COMPLETE,PARTIAL → PARTIAL,FAILED → FAILED。hw 无 COMPLETE 词汇,
// "主证据全在场"即完整覆盖——控制面排除集的降级在调用点单列(证据不混)。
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

// projectMountSpace 把 hw.Mount 的 statfs 事实映射到 capacity.go 的判定
// 输入(naslo-6jw;capacity.go 头注预告的装配投影:字节轴取 BytesAvail
// =f_bavail 服务实际可用,不是 f_bfree;IOErrors 原样携带 nil 语义)。
// statfs 与错误计数两通道独立缺席:任一在场即产出投影,全缺席才是 nil。
func projectMountSpace(m hw.Mount) *storage.ObservedMountSpace {
	if m.Space == nil && m.IOErrors == nil {
		return nil
	}
	out := &storage.ObservedMountSpace{IOErrors: m.IOErrors}
	if m.Space != nil {
		out.BytesAvail = m.Space.BytesAvail
		out.BytesTotal = m.Space.BytesTotal
		out.InodesFree = m.Space.InodesFree
		out.InodesTotal = m.Space.InodesTotal
	}
	return out
}

// newDeviceScanCoordinator 构造本进程的设备扫描协调器:内存台账 + 观察者
// + 本进程世代 bootID(重启即新世代,域裁决)。预算走域缺省(保守占位,
// 与 observe.Config 同姿态);clock nil = time.Now。
//
// observer 变参是观察器注入缝(naslo-iphh;SpacesMountRoot 缝同款——装配
// 入口可注入、测试传确定性替身;变参形状与 NewSingleDiskCreator 的 gate
// 同规):不传 = 生产观察者 deviceGraphObserver,真实 hw 观察(mountinfo/
// lsblk/statfs)投影为域判定输入,生产语义一字不动;显式传入 = 注入替身
// ——宿主挂载表的 statfs 可达性是环境事实(docker overlay2/netns 挂载对
// uid 1000 permission denied 时 Real 观察如实把辅助源失败折成 PARTIAL,
// latestFresh 恒判不新鲜),依赖「COMPLETE 新鲜扫描」的装配腿测试(创建/
// 销毁链)在该类宿主结构性不可达,替身让它们经生产装配路径真实可达;显
// 式 nil 是装配错误,fail-closed 拒绝,不静默回落。注入替身时 real 不参
// 与观察(nil 合法);不注入时 real 必须非 nil——生产观察源缺席是装配事故。
func newDeviceScanCoordinator(real *hw.Real, dataDir string, observer ...storage.DeviceGraphObserver) (*storage.DeviceScanCoordinator, error) {
	obs := storage.DeviceGraphObserver(deviceGraphObserver{real: real, dataDir: dataDir})
	switch {
	case len(observer) == 0 && real == nil:
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: device scan coordinator requires a hardware observation source; a nil hw.Real without an injected observer cannot observe")
	case len(observer) > 0 && observer[0] == nil:
		return nil, errs.E(errs.CodeInternal,
			"nas-manager: device scan coordinator requires a non-nil injected observer; passing nil must not silently fall back to the production observer")
	case len(observer) > 0:
		obs = observer[0]
	}
	return storage.NewDeviceScanCoordinator(
		newBootScanStore(),
		obs,
		ids.NewUID("boot-"),
		storage.DeviceObserverBudgets{},
		nil), nil
}
