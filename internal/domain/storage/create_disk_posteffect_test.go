package storage_test

// 效应后重观察的竖切钉测(naslo-w10):单盘创建链的扫描源必须是生产形状
// 的真扫描源——DeviceScanCoordinator(与 cmd/nasd 装配同一类型同一语义:
// boot 世代台账 + MaxAge 新鲜度 + 单飞配额),不再用「按序回放、永远自称
// 新鲜」的替身自证。钉两条(VM 缺陷②的两个面,2026-10-07
// mkfs-vertical-20261007-035100.log 逐字在案):
//
//   ① format 效应落盘后,「写后必观察」必须拿到效应后的重观察(见到新
//      fs 身份)——纯年龄新鲜度会把效应前的 COMPLETE 原样复用,create
//      全链在真实后端永远无法结算(OBSERVATION_STALE does not confirm
//      fs …);
//   ② 同世代同盘二次 create 的空盘闸绝不能拿到效应前观察——陈旧的空白
//      观察会让闸放行第二次格式化,把已带签名的盘再覆盖一遍(空盘保证
//      被击穿)。
//
// 设备观察者在 hw 边界外用可变 fixture 世界替代(单元测试没有真盘;真机
// 端到端归 tests/vm/scenarios/mkfs-vertical.sh),格式化效应替身真实地改
// 变这个世界——效应与观察之间的因果在测试内闭合。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
)

// poWorld 是可变设备世界:格式化效应落盘改变它,观察者每次现读(与
// hw.Real 的冻结向量同姿势:一次观察一个快照)。mounts 是当前用途证据
// (mountinfo 投影);blindLeft 是 udev/blkid 身份传播窗夹具——置 N 后的
// 接下来 N 次观察对签名身份列失明(刚落盘的 fs 尚未在 udev 库可解析,
// naslo-26k 重试窗钉测用),与生产 settle+重读之间的真实时序同构。
type poWorld struct {
	mu            sync.Mutex
	devices       []storage.ObservedDevice
	mounts        []storage.ObservedDeviceMount
	scans         int
	blindLeft     int
	blindOnFormat int // formatLands 落地时启用的盲窗宽度(传播窗夹具)
}

func (w *poWorld) ObserveDeviceGraph(context.Context) (*storage.DeviceObservation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.scans++
	now := time.Now()
	devices := append([]storage.ObservedDevice(nil), w.devices...)
	if w.blindLeft > 0 {
		w.blindLeft--
		for i := range devices {
			devices[i].UUID = ""
			devices[i].Fstype = ""
		}
	}
	return &storage.DeviceObservation{
		ScanID:              fmt.Sprintf("devscan-po-%d", w.scans),
		Coverage:            storage.DeviceCoverageComplete,
		StartedAt:           now,
		CollectedAt:         now,
		ControlPlaneDevices: []string{"254:1"},
		Devices:             devices,
		Mounts:              append([]storage.ObservedDeviceMount(nil), w.mounts...),
	}, nil
}

func (w *poWorld) formatLands(majorMinor, uuid, fstype string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.blindOnFormat > 0 {
		w.blindLeft = w.blindOnFormat
		w.blindOnFormat = 0
	}
	for i := range w.devices {
		if w.devices[i].MajorMinor == majorMinor {
			w.devices[i].UUID = uuid
			w.devices[i].Fstype = fstype
		}
	}
}

// mountLands/unmounts/wipeLands 是挂载/卸载/擦除效应的世界侧落地(mount
// (8)/umount(8)/wipefs(8) 的内核事实;udevd 传播不在单元夹具内)。
func (w *poWorld) mountLands(majorMinor, mountPoint, fstype string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range w.mounts {
		if m.Device == majorMinor && m.MountPoint == mountPoint {
			return
		}
	}
	w.mounts = append(w.mounts, storage.ObservedDeviceMount{
		Device: majorMinor, MountPoint: mountPoint, Fstype: fstype})
}

func (w *poWorld) unmounts(majorMinor, mountPoint string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.mounts[:0]
	for _, m := range w.mounts {
		if m.Device == majorMinor && m.MountPoint == mountPoint {
			continue
		}
		kept = append(kept, m)
	}
	w.mounts = kept
}

func (w *poWorld) wipeLands(majorMinor string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.devices {
		if w.devices[i].MajorMinor == majorMinor {
			w.devices[i].UUID = ""
			w.devices[i].Fstype = ""
		}
	}
}

// wipefsExternally 是世界的外部变更(操作员手擦):签名与挂载一起退场,
// 但 NAS 的观察退休缝毫不知情——stale 拒钉测的世界前提。
func (w *poWorld) wipefsExternally(majorMinor string) {
	w.wipeLands(majorMinor)
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.mounts[:0]
	for _, m := range w.mounts {
		if m.Device == majorMinor {
			continue
		}
		kept = append(kept, m)
	}
	w.mounts = kept
}

// holdsFS 报告设备当前是否携带着请求点名的文件系统身份(helper 证据门的
// 世界侧事实)。
func (w *poWorld) holdsFS(majorMinor, uuid string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, d := range w.devices {
		if d.MajorMinor == majorMinor {
			return uuid != "" && d.UUID == uuid
		}
	}
	return false
}

// unmountsAt 按挂载点卸载(umount payload 只携带目标)。
func (w *poWorld) unmountsAt(mountPoint string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.mounts[:0]
	for _, m := range w.mounts {
		if m.MountPoint == mountPoint {
			continue
		}
		kept = append(kept, m)
	}
	w.mounts = kept
}

// blindIdentityAfterFormat 使格式化效应落地后的接下来 n 次观察对签名
// 身份列失明(udev 传播窗夹具;闸前的那笔观察不受影响)。
func (w *poWorld) blindIdentityAfterFormat(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.blindOnFormat = n
}

func (w *poWorld) scanCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.scans
}

// mountTable 把世界渲染成 mountinfo 文本(探针读侧;字段形与生产
// /proc/self/mountinfo 的测试夹具惯例一致)。
func (w *poWorld) mountTable() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := "22 1 254:2 / / rw - ext4 /dev/root rw\n"
	for _, m := range w.mounts {
		out += fmt.Sprintf("23 1 %s / %s rw - %s /dev/sd%s1 rw\n",
			m.Device, m.MountPoint, m.Fstype, m.Device)
	}
	return out
}

// poMountTable 是世界驱动的挂载表读取替身:mount.add/umount 效应改世界,
// 探针现读——效应与观察的因果在测试内闭合(vtMountFlip 的世界版)。
type poMountTable struct{ world *poWorld }

func (t poMountTable) ReadMountTable(ctx context.Context) (string, error) {
	return t.world.mountTable(), nil
}

// poCaller 是 helper 命令面替身:mount.add/mount.remove 真实改变世界
// (与生产 mount(8) 同构),fstab 动作只记录。
type poCaller struct {
	world   *poWorld
	refToMM map[string]string // 设备引用 → major:minor
	actions []string
}

func (c *poCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	c.actions = append(c.actions, action)
	switch action {
	case helper.ActionMount:
		if p, ok := payload.(helper.MountPayload); ok {
			c.world.mountLands(c.refToMM[p.Source], p.Target, p.FSType)
		}
	case helper.ActionUmount:
		if p, ok := payload.(helper.UmountPayload); ok {
			c.world.unmountsAt(p.Target)
		}
	case helper.ActionMountpointEnsure:
		// 挂载点 ensure 腿(naslo-bt4m):按生产 helper 词形从 payload
		// 合成读回收据(替身侧不判事实,形状即契约)。
		return synthesizeMountpointReceipt(payload)
	}
	return json.RawMessage(`{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-po.bak","changed":true}`), nil
}

// poForeign 是外域引用端口替身:恒无命中(跨域事实缺席的诚实回答)。
type poForeign struct{}

func (poForeign) ReferencesOnSpace(context.Context, string) ([]storage.ReferenceHit, error) {
	return nil, nil
}

// poWipe 是擦除效应替身,带 helper 门语义:请求点名的 FSUUID 必须仍在盘上
// (helper 以本机只读事实二次复核);世界已无此签名 = typed 拒绝零效应
// (外部 wipefs 的 stale 拒路径)。放行时真实清空世界签名并回执。
type poWipe struct {
	world  *poWorld
	calls  int
	refuse bool
}

func (w *poWipe) WipeDevice(_ context.Context, req storage.DestroyRequest) (storage.DestroyReceipt, error) {
	w.calls++
	if w.refuse || !w.world.holdsFS(req.MajorMinor, req.FSUUID) {
		return storage.DestroyReceipt{}, errs.E(errs.CodeOperationUncertain,
			"helper evidence gate: the bound filesystem is not on the device")
	}
	w.world.wipeLands(req.MajorMinor)
	return storage.DestroyReceipt{DeviceRef: "/dev/block/" + req.MajorMinor, Cleared: true}, nil
}

// poScanSource 是生产形状的扫描源:协调器 EnsureFresh 的直接投影(与
// cmd/nasd/storage_wiring.go 的 freshScanSource 同形)。
type poScanSource struct {
	coord *storage.DeviceScanCoordinator
}

func (s poScanSource) FreshScan(ctx context.Context) (*storage.CommittedScan, bool, error) {
	return s.coord.EnsureFresh(ctx)
}

// poFormat 是格式化效应替身:每次调用在世界里真实落一个新签名(mkfs
// 语义:重试 = 二次覆盖,uuid 每次不同)并记录全部调用。
type poFormat struct {
	world *poWorld
	calls int
}

func (f *poFormat) FormatDevice(_ context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	f.calls++
	uuid := fmt.Sprintf("po-fs-uuid-%d", f.calls)
	f.world.formatLands(req.MajorMinor, uuid, req.FSType)
	return storage.FormatReceipt{DeviceRef: req.DeviceRef, FSType: req.FSType, FSUUID: uuid}, nil
}

// poMemStore 是 DeviceScanStore 的内存实现(域契约的最小诚实形,与生产
// bootScanStore 同语义:per-boot 保序,最新一笔作答)。
type poMemStore struct {
	mu    sync.Mutex
	scans map[string][]storage.CommittedScan
}

func (s *poMemStore) RecordScan(_ context.Context, scan storage.CommittedScan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scans == nil {
		s.scans = map[string][]storage.CommittedScan{}
	}
	s.scans[scan.BootID] = append(s.scans[scan.BootID], scan)
	return nil
}

func (s *poMemStore) LatestScan(_ context.Context, bootID string) (*storage.CommittedScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.scans[bootID]
	if len(rows) == 0 {
		return nil, nil
	}
	out := rows[len(rows)-1]
	return &out, nil
}

// vtInvalidator 是 ScanInvalidator 的回放替身(供按序回放式替身测试用):
// 记录调用,回放零值水位线——回放式测试不承载效应前后的世代语义;缝的
// 生产语义由本文件的真协调器竖切钉死。
type vtInvalidator struct{ calls int }

func (f *vtInvalidator) ForceRefresh() time.Time { f.calls++; return time.Time{} }

// TestPostFormatCreateSettlesOnRealScanSource:效应后同世代 create 可结算
// ——重观察见新 fs(缺陷②正面)。
func TestPostFormatCreateSettlesOnRealScanSource(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-po",
		storage.DeviceObserverBudgets{}, nil)
	format := &poFormat{world: world}
	mountPoint := t.TempDir()
	creator, err := storage.NewSingleDiskCreator(db, poScanSource{coord: coord}, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		coord, // ScanInvalidator:与扫描源同一协调器(生产装配形状)
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: vtMountTable{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
				"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             &vtCaller{},
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}

	out, err := creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("create on a production-shaped scan source must settle, got: %v", err)
	}
	if out.Binding.FsUUID != "po-fs-uuid-1" {
		t.Fatalf("binding fs = %q, want the receipt identity", out.Binding.FsUUID)
	}
	if format.calls != 1 {
		t.Fatalf("format calls = %d, want exactly one", format.calls)
	}
	// 重观察真的发生了:效应前+效应后各一次(不是复用效应前的 COMPLETE)。
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want 2 (pre-format + forced post-format re-observation)", got)
	}
}

// TestSecondCreateAfterEffectNeverReformats:同世代同盘二次 create 被空盘
// 闸拒绝且绝不二次格式化(负向钉:陈旧观察击穿路径必须不存在)。
func TestSecondCreateAfterEffectNeverReformats(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-po",
		storage.DeviceObserverBudgets{}, nil)
	format := &poFormat{world: world}
	mountPoint := t.TempDir()
	creator, err := storage.NewSingleDiskCreator(db, poScanSource{coord: coord}, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		coord, // ScanInvalidator:与扫描源同一协调器(生产装配形状)
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" + "23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab(""),
			Caller:             &vtCaller{},
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	req := storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	}
	if _, err := creator.Create(ctx, req); err != nil {
		t.Fatalf("first create must settle: %v", err)
	}

	// 二次 create:盘已带 ext4 签名(效应落盘的世界),空盘闸必须拒。
	again := req
	again.Name = "tank-again"
	again.MountPoint = t.TempDir()
	_, err = creator.Create(ctx, again)
	if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("second create err = %v, want DEVICE_IDENTITY_MISMATCH", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != "DEVICE_NO_LONGER_BLANK" {
		t.Fatalf("second create reason = %v, want DEVICE_NO_LONGER_BLANK", e)
	}
	if format.calls != 1 {
		t.Fatalf("second create reformatted a signed disk: %d format calls, want 1", format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces = %+v err=%v, want exactly the first create's row", spaces, err)
	}
	// 闸消费的是台账里的新鲜观察(效应后那份),不需要第三次观察。
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want still 2 (the gate consumes the fresh ledger row)", got)
	}
}

// ===== 同世代 create→destroy 全链(naslo-26k 竖切钉测)=====
//
// VM 取证(2026-10-07,mkfs-vertical-20261007-101000/-102314/-140123.log
// 逐字在案):create(mkfs+挂载结算)→destroy 同进程同一 bootID 世代内,
// destroy-precheck 恒 404 NOT_FOUND DEVICE_ABSENT_FROM_COMPLETE_SCAN
// (LOCATION_UNOBSERVED),30×2s 轮询不收敛;nasd 重启(新世代)即愈。
// 根因:创建链的挂载效应(mount.add)改变了 mountinfo——设备扫描两主源
// 之一——但扫描台账未退休,预检的 EnsureFresh 在 MaxAge 窗口内原样复读
// 「挂载前」的那笔 COMPLETE(挂载证据缺席 → LOCATION_UNOBSERVED)。
// 钉测:效应与观察的因果在可变世界内闭合(挂载效应真改世界,观察者现读),
// 同世代 create→destroy 不经重启全链走通(含 200 结算)。

// poChain 是创建→销毁全链的世界与端口束(生产装配形状:扫描源与
// ScanInvalidator 是同一协调器实例;挂载表与 helper 命令面以同一世界为
// 事实源)。
type poChain struct {
	world      *poWorld
	coord      *storage.DeviceScanCoordinator
	db         *sqlite.DB
	src        poScanSource
	format     *poFormat
	caller     *poCaller
	wipe       *poWipe
	creator    *storage.SingleDiskCreator
	prechecker *storage.DestroyPrechecker
	destroyer  *storage.SpaceDestroyer
}

func poChainAssemble(t *testing.T) *poChain {
	t.Helper()
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-cd",
		storage.DeviceObserverBudgets{}, nil)
	src := poScanSource{coord: coord}
	format := &poFormat{world: world}
	caller := &poCaller{world: world, refToMM: map[string]string{vtDeviceRef: "8:16"}}
	wipe := &poWipe{world: world}
	opts := storage.MountApplyOptions{
		FSTabPath: "/etc/fstab",
		Reader:    poMountTable{world: world},
		// naslo-fe1p:创建面挂载点钉根——创建请求用 t.TempDir() 作挂载点,
		// 注入临时父目录为根(每次调用同父,严格在根内)。
		SpacesMountRoot:    filepath.Dir(t.TempDir()),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
		StatTarget:         os.Stat,
		ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
		Caller:             caller,
		Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
	}
	db := vtDB(t)
	creator, err := storage.NewSingleDiskCreator(db, src, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		coord, // ScanInvalidator:与扫描源同一协调器(生产装配形状)
		opts, vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	prechecker, err := storage.NewDestroyPrechecker(db, src,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}}, poForeign{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	destroyer, err := storage.NewSpaceDestroyer(db, src, wipe, coord, prechecker, opts)
	if err != nil {
		t.Fatalf("assemble destroyer: %v", err)
	}
	return &poChain{world: world, coord: coord, db: db, src: src, format: format,
		caller: caller, wipe: wipe, creator: creator,
		prechecker: prechecker, destroyer: destroyer}
}

func (ch *poChain) create(t *testing.T) storage.SingleDiskOutcome {
	t.Helper()
	out, err := ch.creator.Create(context.Background(), storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: t.TempDir(), FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("create must settle: %v", err)
	}
	if out.Mount.State != storage.MountStateApplied {
		t.Fatalf("mount state = %s, want APPLIED", out.Mount.State)
	}
	for _, a := range []string{helper.ActionMount, helper.ActionFstabAdd} {
		if actionIndexStr(ch.caller.actions, a) < 0 {
			t.Fatalf("create actions = %v, want the mount effect to have landed (%s)", ch.caller.actions, a)
		}
	}
	return out
}

// actionIndexStr 返回动作首现下标(缺席 = -1;storage_test 侧的本地形)。
func actionIndexStr(actions []string, action string) int {
	for i, a := range actions {
		if a == action {
			return i
		}
	}
	return -1
}

// TestCreateDestroySameGenerationFullChain:同世代 create→destroy 不经
// 重启全链走通(含 200 结算)——销毁预检必须观察到创建落盘的挂载
// (naslo-26k 缺陷的正面钉;VM 逐字日志在案:预检恒 404,重启才愈)。
func TestCreateDestroySameGenerationFullChain(t *testing.T) {
	ctx := context.Background()
	ch := poChainAssemble(t)
	out := ch.create(t)

	// 缺陷缝:挂载效应落盘后,销毁预检的 EnsureFresh 必须产出「挂载后」
	// 的 COMPLETE(而不是复读创建链格式化后、挂载前的那笔)。VM 上的
	// 症状是 404 NOT_FOUND DEVICE_ABSENT_FROM_COMPLETE_SCAN(30×2s 不收敛)。
	pre, err := ch.prechecker.Precheck(ctx, out.Space.UID)
	if err != nil {
		t.Fatalf("destroy precheck in the same generation must observe the mount, got: %v", err)
	}
	if pre.Identity.Decision != storage.IdentityVerified {
		t.Fatalf("identity = %s (%v), want VERIFIED", pre.Identity.Decision, pre.Identity.Reasons)
	}
	if pre.Device.MajorMinor != "8:16" || pre.Judgement != storage.DeviceInUse {
		t.Fatalf("device = %s judgement = %s, want the mounted 8:16 IN_USE", pre.Device.MajorMinor, pre.Judgement)
	}
	plan, err := ch.destroyer.Preview(ctx, out.Space.UID)
	if err != nil || len(plan.Anchor) != 64 {
		t.Fatalf("preview = %v anchor len = %d, want a 64-hex anchor (err=%v)", plan, len(plan.Anchor), err)
	}
	final, err := ch.destroyer.Destroy(ctx, storage.DestroySpaceRequest{
		SpaceUID: out.Space.UID, Anchor: plan.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("same-generation destroy must settle (200), got: %v", err)
	}
	if ch.wipe.calls != 1 || !final.Receipt.Cleared || final.ClearedFSUUID != out.Binding.FsUUID {
		t.Fatalf("wipe calls=%d receipt=%+v cleared fs=%s, want exactly one wipe confirming %s",
			ch.wipe.calls, final.Receipt, final.ClearedFSUUID, out.Binding.FsUUID)
	}
	if final.Space.Management != storage.ManagementExternal {
		t.Fatalf("space management = %s, want External (200 settlement)", final.Space.Management)
	}
	if _, err := storage.GetBinding(ctx, ch.db, out.Space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding err = %v, want NOT_FOUND (released)", err)
	}
	rec, err := storage.GetMountRecord(ctx, ch.db, out.Mount.UID)
	if err != nil || rec.State != storage.MountStateRemoved {
		t.Fatalf("mount record = %+v err=%v, want REMOVED", rec, err)
	}
	if d := ch.world.devices[0]; d.UUID != "" || d.Fstype != "" {
		t.Fatalf("wiped device = %+v, want the signature gone", d)
	}
	if len(ch.world.mounts) != 0 {
		t.Fatalf("mounts = %+v, want empty after the destroy", ch.world.mounts)
	}
	// 观察计数:闸前 1 + 效应后 2 + 预检的挂载后重观察 3 + 擦除后 4——
	// 预检真的重新观察了,不是复读挂载前的那笔 COMPLETE。
	if got := ch.world.scanCount(); got != 4 {
		t.Fatalf("device observations = %d, want 4 (gate, post-format, post-mount precheck, post-wipe)", got)
	}
}

// TestExternalWipefsKeepsStaleRefusal:外部 wipefs(操作员手擦,退休缝
// 不知情)后,销毁绝不结算、绝不 falsely settle(naslo-26k 验收项:
// stale 拒维持)。两条拒臂按外部擦除与首次效应后观察的先后都钉住:
//   - 擦除先于一切效应后观察:预检的重观察如实见到无签名的世界——缺席
//     未确证(盘上还有 wwn/serial 的辅助匹配),typed OBSERVATION_STALE、
//     零效应(挂载记录原样,连卸载腿都未启动);
//   - 擦除晚于一次效应后观察:台账握着完好世界的那笔 COMPLETE,预检在
//     它之上放行——fail-closed 落在台账之外的第二观察面(helper 证据门
//     按本机只读事实拒绝)。
//
// 两臂同收:空间仍在管、绑定在册(拒绝即零台账结算)。
func TestExternalWipefsKeepsStaleRefusal(t *testing.T) {
	ctx := context.Background()

	t.Run("wipe before the first post-effect observation", func(t *testing.T) {
		ch := poChainAssemble(t)
		out := ch.create(t)
		ch.world.wipefsExternally("8:16")
		// 挂载效应退休了台账:这次预检的重观察读到的是被手擦过的世界。
		_, err := ch.destroyer.Preview(ctx, out.Space.UID)
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE (the wiped world cannot prove the absence)", err)
		}
		if ch.wipe.calls != 0 {
			t.Fatalf("wipe calls = %d, want 0 (the refusal precedes every effect)", ch.wipe.calls)
		}
		space, err := storage.GetSpace(ctx, ch.db, out.Space.UID)
		if err != nil || space.Management != storage.ManagementManaged {
			t.Fatalf("space = %+v err=%v, want the untouched managed row", space, err)
		}
		if _, err := storage.GetBinding(ctx, ch.db, out.Space.UID); err != nil {
			t.Fatalf("binding must survive the refused destroy: %v", err)
		}
		rec, err := storage.GetMountRecord(ctx, ch.db, out.Mount.UID)
		if err != nil || rec.State != storage.MountStateApplied {
			t.Fatalf("mount record = %+v err=%v, want untouched APPLIED (zero effect)", rec, err)
		}
	})

	t.Run("wipe after a post-effect observation", func(t *testing.T) {
		ch := poChainAssemble(t)
		out := ch.create(t)
		// 先让台账握住「完好世界」的挂载后观察,再外部手擦:退休缝不知情,
		// 台账继续把这笔 COMPLETE 当新鲜作答(外部变更不触发退休缝)。
		if _, fresh, err := ch.src.FreshScan(ctx); err != nil || !fresh {
			t.Fatalf("post-create scan fresh=%v err=%v, want fresh", fresh, err)
		}
		ch.world.wipefsExternally("8:16")
		plan, err := ch.destroyer.Preview(ctx, out.Space.UID)
		if err != nil || len(plan.Anchor) != 64 {
			t.Fatalf("preview on the still-fresh ledger row may pass (the world lies only to the ledger): anchor=%d err=%v", len(plan.Anchor), err)
		}
		_, err = ch.destroyer.Destroy(ctx, storage.DestroySpaceRequest{
			SpaceUID: out.Space.UID, Anchor: plan.Anchor, Confirm: true})
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("err = %v, want the helper evidence gate's typed refusal (the bound fs is not on the device)", err)
		}
		if ch.wipe.calls != 1 {
			t.Fatalf("wipe calls = %d, want exactly one attempted-and-refused call", ch.wipe.calls)
		}
		// 空间仍在管、绑定在册:拒绝即零台账结算(挂载记录的退役是销毁的
		// 准备腿,与本文件 destroy_disk_test.go 的 refused-wipe 钉同形)。
		space, err := storage.GetSpace(ctx, ch.db, out.Space.UID)
		if err != nil || space.Management != storage.ManagementManaged {
			t.Fatalf("space = %+v err=%v, want the untouched managed row", space, err)
		}
		if _, err := storage.GetBinding(ctx, ch.db, out.Space.UID); err != nil {
			t.Fatalf("binding must survive the refused destroy: %v", err)
		}
		rec, err := storage.GetMountRecord(ctx, ch.db, out.Mount.UID)
		if err != nil || rec.State != storage.MountStateRemoved {
			t.Fatalf("mount record = %+v err=%v, want REMOVED (the detach prep leg ran before the refusal)", rec, err)
		}
	})
}

// TestMountEffectRetiresScanLedger:挂载效应(mount.add)落地即退休扫描
// 台账——下一次 EnsureFresh 必须真重新观察并见到挂载(naslo-26k 根因缝
// 的直接钉;缺陷形态是台账在 MaxAge 窗口内原样复读挂载前的 COMPLETE)。
func TestMountEffectRetiresScanLedger(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, UUID: "pool-fs", Fstype: "ext4"},
	}}
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-mt",
		storage.DeviceObserverBudgets{}, nil)
	src := poScanSource{coord: coord}
	if _, fresh, err := src.FreshScan(ctx); err != nil || !fresh {
		t.Fatalf("first scan fresh=%v err=%v, want a fresh complete row", fresh, err)
	}
	mountPoint := t.TempDir()
	caller := &poCaller{world: world, refToMM: map[string]string{vtDeviceRef: "8:16"}}
	rec, err := storage.RecordMount(ctx, db, storage.RecordMountSpec{
		SpaceID: "spc-po", Device: vtDeviceRef, MountPoint: mountPoint, FSType: "ext4"})
	if err != nil {
		t.Fatalf("record mount: %v", err)
	}
	opts := storage.MountApplyOptions{
		FSTabPath:   "/etc/fstab",
		Reader:      poMountTable{world: world},
		LstatDevice: vtLstat(map[string]string{vtDeviceRef: "8:16"}),
		StatTarget:  os.Stat,
		ReadFstab:   vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
		Caller:      caller,
		Stale:       coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
	}
	settled, _, err := storage.SettleMount(ctx, db, rec.UID, opts)
	if err != nil || settled.State != storage.MountStateApplied {
		t.Fatalf("settle = %+v err=%v, want APPLIED", settled, err)
	}
	scan, fresh, err := src.FreshScan(ctx)
	if err != nil || !fresh {
		t.Fatalf("post-mount scan fresh=%v err=%v, want a fresh row", fresh, err)
	}
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want 2 (the pre-mount row must not answer after the mount effect)", got)
	}
	mounted := false
	for _, m := range scan.Mounts {
		if m.Device == "8:16" && m.MountPoint == mountPoint {
			mounted = true
		}
	}
	if !mounted {
		t.Fatalf("post-mount scan mounts = %+v, want the landed mount on 8:16", scan.Mounts)
	}
}

// TestUmountEffectRetiresScanLedger:卸载效应(umount)落地即退休扫描
// 台账——挂载证据的退场与登场对称(消费方不读到「还在挂载」的旧世界)。
func TestUmountEffectRetiresScanLedger(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	mountPoint := t.TempDir()
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, UUID: "pool-fs", Fstype: "ext4"},
	}}
	world.mountLands("8:16", mountPoint, "ext4")
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-um",
		storage.DeviceObserverBudgets{}, nil)
	src := poScanSource{coord: coord}
	if _, fresh, err := src.FreshScan(ctx); err != nil || !fresh {
		t.Fatalf("first scan fresh=%v err=%v, want a fresh complete row", fresh, err)
	}
	caller := &poCaller{world: world, refToMM: map[string]string{vtDeviceRef: "8:16"}}
	opts := storage.MountApplyOptions{
		FSTabPath:   "/etc/fstab",
		Reader:      poMountTable{world: world},
		LstatDevice: vtLstat(map[string]string{vtDeviceRef: "8:16"}),
		StatTarget:  os.Stat,
		ReadFstab:   vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
		Caller:      caller,
		Stale:       coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
	}
	rec, err := storage.RecordMount(ctx, db, storage.RecordMountSpec{
		SpaceID: "spc-po", Device: vtDeviceRef, MountPoint: mountPoint, FSType: "ext4"})
	if err != nil {
		t.Fatalf("record mount: %v", err)
	}
	if settled, _, err := storage.SettleMount(ctx, db, rec.UID, opts); err != nil ||
		settled.State != storage.MountStateApplied {
		t.Fatalf("settle = %+v err=%v, want APPLIED (the mount is already in the world)", settled, err)
	}
	if actionIndexStr(caller.actions, helper.ActionMount) >= 0 {
		t.Fatalf("an already-mounted target must not be mounted again: %v", caller.actions)
	}
	removed, err := storage.DetachMount(ctx, db, rec.UID, opts)
	if err != nil || removed.State != storage.MountStateRemoved {
		t.Fatalf("detach = %+v err=%v, want REMOVED", removed, err)
	}
	if actionIndexStr(caller.actions, helper.ActionUmount) < 0 {
		t.Fatalf("detach actions = %v, want the umount effect", caller.actions)
	}
	scan, fresh, err := src.FreshScan(ctx)
	if err != nil || !fresh {
		t.Fatalf("post-umount scan fresh=%v err=%v, want a fresh row", fresh, err)
	}
	if got := world.scanCount(); got != 2 {
		t.Fatalf("device observations = %d, want 2 (the mounted row must not answer after the umount effect)", got)
	}
	for _, m := range scan.Mounts {
		if m.Device == "8:16" {
			t.Fatalf("post-umount scan still shows the mount: %+v", scan.Mounts)
		}
	}
}

// TestPostFormatIdentityResolvesWithinBoundedWindow:刚诞生的文件系统身份
// 经 udev 传播窗才可解析(udevadm settle 只保证已排队事件处理完,存在
// 事件尚未入队的传播窗,naslo-26k 修复方向)——效应后确认重观察在有界
// 窗口内重试(每次都是真实的 settle+重读,不是 sleep),第二笔确认即结算。
func TestPostFormatIdentityResolvesWithinBoundedWindow(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	world.blindIdentityAfterFormat(1) // 效应后第一笔观察对身份列失明(传播窗)
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-rw",
		storage.DeviceObserverBudgets{}, nil)
	format := &poFormat{world: world}
	caller := &poCaller{world: world, refToMM: map[string]string{vtDeviceRef: "8:16"}}
	creator, err := storage.NewSingleDiskCreator(db, poScanSource{coord: coord}, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}}, coord,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    poMountTable{world: world},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根(创建请求
			// 的 t.TempDir() 与本次调用同父,严格在根内)。
			SpacesMountRoot:    filepath.Dir(t.TempDir()),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             caller,
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	out, err := creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: t.TempDir(), FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("create must settle once the freshly-born identity resolves, got: %v", err)
	}
	if out.Binding.FsUUID != "po-fs-uuid-1" || format.calls != 1 {
		t.Fatalf("binding fs=%s format calls=%d, want the receipt identity with exactly one effect",
			out.Binding.FsUUID, format.calls)
	}
	// 闸前 1 + 失明的第一笔 2 + 窗口内确认的第二笔 3。
	if got := world.scanCount(); got != 3 {
		t.Fatalf("device observations = %d, want 3 (the window re-observed once)", got)
	}
}

// TestPostEffectIdentityWindowFailClosed:传播窗耗尽(身份始终不可解析)
// = 结果不明,typed OBSERVATION_STALE、效应恰好一次、台账零行;且最后一
// 笔不认账的观察被退休——它描述不了效应后的世界,不得再以 COMPLETE+新鲜
// 的身份端给空盘闸(诚实降级,不 fail-open)。
func TestPostEffectIdentityWindowFailClosed(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	world := &poWorld{devices: []storage.ObservedDevice{
		{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk",
			SizeBytes: 1 << 40, WWN: "W-16", Serial: "S-16"},
	}}
	world.blindIdentityAfterFormat(99) // 传播窗永不闭合(udevd 失灵的世界)
	coord := storage.NewDeviceScanCoordinator(&poMemStore{}, world, "boot-fc",
		storage.DeviceObserverBudgets{}, nil)
	format := &poFormat{world: world}
	caller := &poCaller{world: world, refToMM: map[string]string{vtDeviceRef: "8:16"}}
	creator, err := storage.NewSingleDiskCreator(db, poScanSource{coord: coord}, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}}, coord,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    poMountTable{world: world},
			// naslo-fe1p:创建面挂载点钉根——注入临时父目录为根(创建请求
			// 的 t.TempDir() 与本次调用同父,严格在根内)。
			SpacesMountRoot:    filepath.Dir(t.TempDir()),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             caller,
			Stale:              coord, // 挂载效应的退休缝:与扫描源同一协调器(naslo-26k)
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	_, err = creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: t.TempDir(), FSType: "ext4",
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE (an unconfirmed effect never settles)", err)
	}
	if format.calls != 1 {
		t.Fatalf("format calls = %d, want exactly one (the window never retries the effect)", format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}
	// 闸前 1 + 窗口内 3 笔(每笔都真实重观察)= 4。
	if got := world.scanCount(); got != 4 {
		t.Fatalf("device observations = %d, want 4 (gate + the bounded window)", got)
	}
	// 最后那笔不认账的观察已退休:下一次 FreshScan 必须真重新观察——
	// 身份失明的 COMPLETE 不得以新鲜身份被端给后续消费方。
	if _, fresh, err := (poScanSource{coord: coord}).FreshScan(ctx); err != nil || !fresh {
		t.Fatalf("fresh=%v err=%v, want a fresh post-window observation", fresh, err)
	}
	if got := world.scanCount(); got != 5 {
		t.Fatalf("device observations = %d, want 5 (the unconfirming row was retired, not served)", got)
	}
}
