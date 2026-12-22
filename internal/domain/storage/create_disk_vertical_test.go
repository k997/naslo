package storage_test

// 单盘空间创建的全链竖切验收(naslo-d3z.1 票面:「创建单盘空间→挂载→
// 导入全链 e2e 可走」,域级竖切):安全闸 → 格式化效应(替身)→ 写后
// 观察 → 空间+绑定 → 挂载意图→fstab 结算 → 导入腿(真实 fslocal
// Provider 在挂载点文件树上走意图→盘点→判定)。
//
// 本文件在 external test 包:fslocal import domain/storage,内联测试包
// 再 import fslocal 会成环。零真盘:设备图/挂载表/fstab/helper 命令面
// 与格式化效应全部注入替身,挂载点是真实临时目录(文件级 fake)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/fslocal"
	"naslo/internal/sqlite"
)

const vtDeviceRef = "/dev/disk/by-id/wwn-W-16"

// vtDB 引导一个全迁移链的临时控制库。
func vtDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      t.TempDir() + "/control.db",
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// vtDisk 造一台观察设备节点。
func vtDisk(majorMinor, name, uuid, wwn, serial, fstype string, size int64) storage.ObservedDevice {
	return storage.ObservedDevice{
		MajorMinor: majorMinor, Name: name, DeviceType: "disk",
		SizeBytes: size, UUID: uuid, WWN: wwn, Serial: serial, Fstype: fstype,
	}
}

// vtScan 把一台观察向量结算成台账扫描(Judged 走真实 JudgeCandidates,
// 与生产同一判定面)。
func vtScan(coverage storage.DeviceCoverage, devices []storage.ObservedDevice,
	mounts []storage.ObservedDeviceMount, controlPlane []string) *storage.CommittedScan {
	obs := &storage.DeviceObservation{
		ScanID: "devscan-vertical", Coverage: coverage,
		Devices: devices, Mounts: mounts, ControlPlaneDevices: controlPlane,
	}
	return &storage.CommittedScan{
		ScanID: obs.ScanID, BootID: "boot-vertical", Coverage: coverage,
		Producer: storage.DeviceScanProducer, Judged: storage.JudgeCandidates(obs),
	}
}

// vtScanSource 是 FreshScanSource 替身:按序回放,耗尽后停在最后一笔。
type vtScanSource struct {
	scans []*storage.CommittedScan
	calls int
}

func (f *vtScanSource) FreshScan(context.Context) (*storage.CommittedScan, bool, error) {
	if f.calls >= len(f.scans) {
		f.calls++
		return f.scans[len(f.scans)-1], true, nil
	}
	s := f.scans[f.calls]
	f.calls++
	return s, true, nil
}

// Last 回放最后一笔(闭环检查用)。
func (f *vtScanSource) Last() *storage.CommittedScan { return f.scans[len(f.scans)-1] }

// vtFormat 是格式化效应替身。
type vtFormat struct {
	calls   int
	Receipt storage.FormatReceipt
	Err     error
}

func (f *vtFormat) FormatDevice(_ context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	f.calls++
	if f.Err != nil {
		return storage.FormatReceipt{}, f.Err
	}
	return f.Receipt, nil
}

// vtRefs 是设备引用解析替身:ref → major:minor。
type vtRefs struct{ keys map[string]string }

func (f vtRefs) ResolveDeviceRef(_ context.Context, ref string) (string, error) {
	return f.keys[ref], nil
}

// vtMountTable 是挂载表替身。
type vtMountTable struct{ content string }

func (f vtMountTable) ReadMountTable(context.Context) (string, error) { return f.content, nil }

// vtNoNestedMounts 是注册链测试的嵌套挂载观察替身:恒空观察(请求根之下
// 无挂载点的世界)。含嵌套挂载的注册链竖切(refuse → NESTED_MOUNTS)钉在
// create_disk_test.go 的 TestCreateSingleDiskRefusesNestedMounts。
var vtNoNestedMounts storage.NestedMountScanner = func(string) ([]string, error) { return nil, nil }

// vtMountFlip 在挂载效应落地后把世界翻到「已挂载」:效应前无挂载证据
// (mount.add 的触发条件),效应后挂载表可见——效应与观察的因果在测试内
// 闭合(与生产 mount(8)→udevd/内核表传播同构,无人为时序)。
type vtMountFlip struct {
	caller *vtCaller
	before string
	after  string
}

func (f *vtMountFlip) ReadMountTable(_ context.Context) (string, error) {
	for _, a := range f.caller.actions {
		if a == helper.ActionMount {
			return f.after, nil
		}
	}
	return f.before, nil
}

// vtLstat 造块设备 lstat 缝:ref → 指定 major:minor 的块设备。
func vtLstat(keys map[string]string) func(string) (os.FileInfo, error) {
	return func(p string) (os.FileInfo, error) {
		mm, ok := keys[p]
		if !ok {
			return nil, fs.ErrNotExist
		}
		var major, minor int64
		for i := 0; i < len(mm); i++ {
			if mm[i] == ':' {
				minor = 0
				for j := i + 1; j < len(mm); j++ {
					minor = minor*10 + int64(mm[j]-'0')
				}
				break
			}
			major = major*10 + int64(mm[i]-'0')
		}
		return vtFileInfo{mode: fs.ModeDevice | 0o660,
			sys: &syscall.Stat_t{Rdev: uint64(major)<<8 | uint64(minor)}}, nil
	}
}

// vtFileInfo 是 os.FileInfo 替身(块设备:ModeDevice 无 ModeCharDevice)。
type vtFileInfo struct {
	mode fs.FileMode
	sys  *syscall.Stat_t
}

func (f vtFileInfo) Name() string       { return "vt" }
func (f vtFileInfo) Size() int64        { return 0 }
func (f vtFileInfo) Mode() fs.FileMode  { return f.mode }
func (f vtFileInfo) ModTime() time.Time { return time.Time{} }
func (f vtFileInfo) IsDir() bool        { return false }
func (f vtFileInfo) Sys() any           { return f.sys }

// vtFstab 是 fstab 读取缝替身。
func vtFstab(content string) func(string) ([]byte, error) {
	return func(string) ([]byte, error) { return []byte(content), nil }
}

// vtCaller 是 helper 命令面替身(记录动作,回放 fstab.add 收据形状;
// mountpoint.ensure 按生产 helper 词形从 payload 合成读回收据——
// naslo-bt4m 的链内挂载点腿)。
type vtCaller struct{ actions []string }

func (c *vtCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	c.actions = append(c.actions, action)
	if action == helper.ActionMountpointEnsure {
		return synthesizeMountpointReceipt(payload)
	}
	return json.RawMessage(`{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-vt.bak","changed":true}`), nil
}

// synthesizeMountpointReceipt 把 ensure payload 渲染成生产 helper 形状的
// 读回收据(目标/属主/位形;替身侧不判事实,形状即契约)。
func synthesizeMountpointReceipt(payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var p helper.MountpointPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return json.Marshal(helper.MountpointResult{
		Target: p.Target, UID: p.UID, GID: p.GID, Mode: 0o755, Created: true})
}

func TestSingleDiskCreateMountImportVerticalChain(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)

	// 挂载点:真实临时目录(导入腿在它上面走真实文件树遍历)。
	mountPoint := t.TempDir()
	if err := os.WriteFile(mountPoint+"/seed.txt", []byte("hello tank"), 0o644); err != nil {
		t.Fatal(err)
	}

	scans := &vtScanSource{scans: []*storage.CommittedScan{
		// 格式化前:空白合格盘(控制面设备 254:1)。
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 1<<40),
		}, nil, []string{"254:1"}),
		// 格式化后:同一设备带上新文件系统身份(写后必观察消费它)。
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "fresh-fs", "W-16", "S-16", "ext4", 1<<40),
		}, nil, []string{"254:1"}),
	}}

	format := &vtFormat{Receipt: storage.FormatReceipt{
		DeviceRef: vtDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	caller := &vtCaller{}
	stale := &vtInvalidator{}
	creator, err := storage.NewSingleDiskCreator(db, scans, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		stale,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: &vtMountFlip{
				caller: caller,
				before: "22 1 254:2 / / rw - ext4 /dev/root rw\n",
				after: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
					"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n",
			},
			// naslo-fe1p:创建面挂载点钉根——导入腿需要真实文件树,把挂载
			// 根注入为临时父目录(挂载点严格在根内,seed.txt 语义不变)。
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             caller,
			Stale:              stale,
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
		t.Fatalf("create single-disk space: %v", err)
	}

	// 创建腿:Managed 空间 + 绑定(强字段=格式化收据身份)。
	if out.Space.Management != storage.ManagementManaged {
		t.Fatalf("space management = %s, want Managed", out.Space.Management)
	}
	if out.Binding.FsUUID != "fresh-fs" || out.Binding.Path != mountPoint {
		t.Fatalf("binding = %+v", out.Binding)
	}
	if got, err := storage.GetSpace(ctx, db, out.Space.UID); err != nil || got.Name != "tank" {
		t.Fatalf("space row: %+v err=%v", got, err)
	}

	// 挂载腿:意图→挂载点 ensure(目录半边)→挂载效应(mount.add)→探针→
	// ensure(属主半边)→fstab.add→APPLIED(naslo-bt4m:挂载根内记录的
	// 挂载点目录/属主由结算腿链内建立)。
	if out.Mount.State != storage.MountStateApplied {
		t.Fatalf("mount record state = %s, want APPLIED", out.Mount.State)
	}
	want := []string{helper.ActionMountpointEnsure, helper.ActionMount, helper.ActionMountpointEnsure, "fstab.add"}
	if len(caller.actions) != len(want) {
		t.Fatalf("mount leg actions = %v, want %v", caller.actions, want)
	}
	for i := range want {
		if caller.actions[i] != want[i] {
			t.Fatalf("mount leg actions = %v, want %v", caller.actions, want)
		}
	}
	if out.FstabBackupPath == "" {
		t.Fatalf("fstab leg: backup=%q actions=%v", out.FstabBackupPath, caller.actions)
	}

	// 导入腿:真实 fslocal Provider 在挂载点上走 意图→Prepare→Judge。
	provider := fslocal.New(db)
	record, imported, err := provider.Import(ctx, "tank-tree", mountPoint)
	if err != nil {
		t.Fatalf("import leg: %v", err)
	}
	if imported.UID == "" || record.SpaceUID != imported.UID {
		t.Fatalf("import = record %+v space %+v", record, imported)
	}
	if record.TotalBytes != int64(len("hello tank")) {
		t.Fatalf("inventory bytes = %d, want the seeded tree", record.TotalBytes)
	}
	// 导入不移动数据:种子文件仍在原位、字节原样。
	raw, err := os.ReadFile(mountPoint + "/seed.txt")
	if err != nil || string(raw) != "hello tank" {
		t.Fatalf("seed file moved or changed: %q err=%v", raw, err)
	}

	// 方案面闭环:创建完成后,最后观察世代不再把这块盘当作空白盘候选
	// (它已带签名——IN_USE),「方案展示只呈报实际可用的」成立。格式化
	// 动作族声明健康(naslo-98hg):缺席签字是能力腿的事,本钉测钉的是
	// ELIGIBLE 过滤。
	plan, err := storage.PlanCreation(storage.GoalSingleDisk,
		storage.BackendCapabilities{HostFSSingleDisk: true, DirectoryImport: true,
			HostFSFormats: []string{storage.DefaultSingleDiskFSType}}, scans.Last())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Options) != 0 {
		t.Fatalf("formatted disk must not be offered as a blank-disk option: %+v", plan.Options)
	}
}

type failNthMutateDB struct {
	inner      *sqlite.DB
	failAt     int
	mutateCall int
}

func (db *failNthMutateDB) Mutate(ctx context.Context, fn func(*sql.Tx) error) error {
	db.mutateCall++
	if db.mutateCall == db.failAt {
		return errors.New("injected mount settlement ledger failure")
	}
	return db.inner.Mutate(ctx, fn)
}

func (db *failNthMutateDB) Read(ctx context.Context, fn func(sqlite.Querier) error) error {
	return db.inner.Read(ctx, fn)
}

func TestCreateSettlementFailureLeavesRetryableManagedLedger(t *testing.T) {
	ctx := context.Background()
	rawDB := vtDB(t)
	db := &failNthMutateDB{inner: rawDB, failAt: 2}
	mountPoint := t.TempDir()
	scans := &vtScanSource{scans: []*storage.CommittedScan{
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 1<<40),
		}, nil, []string{"254:1"}),
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "fresh-fs", "W-16", "S-16", "ext4", 1<<40),
		}, nil, []string{"254:1"}),
	}}
	format := &vtFormat{Receipt: storage.FormatReceipt{DeviceRef: vtDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	caller := &vtCaller{}
	stale := &vtInvalidator{}
	mountOpts := storage.MountApplyOptions{
		FSTabPath: "/etc/fstab",
		Reader: vtMountTable{content: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"},
		SpacesMountRoot:    filepath.Dir(mountPoint),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
		StatTarget:         os.Stat,
		ReadFstab:          vtFstab("# user row\n"),
		Caller:             caller,
		Stale:              stale,
	}
	creator, err := storage.NewSingleDiskCreator(db, scans, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}}, stale, mountOpts, vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}
	_, err = creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "recoverable", DeviceMajorMinor: "8:16", DeviceRef: vtDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	})
	if err == nil || err.Error() != "injected mount settlement ledger failure" {
		t.Fatalf("create error = %v, want injected final settlement CAS failure", err)
	}
	if db.mutateCall != 2 {
		t.Fatalf("database mutate calls = %d, want one aggregate ledger transaction and one failed settle CAS", db.mutateCall)
	}

	spaces, err := storage.ListSpaces(ctx, rawDB)
	if err != nil || len(spaces) != 1 || spaces[0].Management != storage.ManagementManaged {
		t.Fatalf("spaces after uncertain settlement = %+v err=%v, want one Managed space", spaces, err)
	}
	bindings, err := storage.ListBindings(ctx, rawDB)
	if err != nil || len(bindings) != 1 || bindings[0].SpaceUID != spaces[0].UID {
		t.Fatalf("bindings after uncertain settlement = %+v err=%v, want binding for the managed space", bindings, err)
	}
	mounts, err := storage.ListMountRecords(ctx, rawDB)
	if err != nil || len(mounts) != 1 || mounts[0].SpaceID != spaces[0].UID || mounts[0].State != storage.MountStatePending {
		t.Fatalf("mount intents after uncertain settlement = %+v err=%v, want one retryable PENDING intent", mounts, err)
	}

	settled, backup, err := storage.SettleMount(ctx, rawDB, mounts[0].UID, mountOpts)
	if err != nil || settled.State != storage.MountStateApplied || backup == "" {
		t.Fatalf("retry settlement = %+v backup=%q err=%v, want successful APPLIED recovery", settled, backup, err)
	}
}

// 绑定强字段=已核验身份(naslo-7glo):单盘创建的绑定行 WWN/Serial 从
// 闸所依据的观察行(create 链 target)取值,不取请求期望——闸的身份
// 比对只在两侧都有记录时进行(identityFieldMismatch),设备侧无
// WWN/serial 时不比对,API 直调提交的任意期望值若原样落库即成未经
// 观察证实的绑定强字段。正反两腿:
//   - 正腿(修前红):设备侧无 WWN/serial + 请求假 WWN/serial → 创建
//     成功,绑定行不得落请求值(观察侧缺席 = 空串);
//   - 反腿(既有行为):设备侧带真 WWN + 请求异值 WWN → 闸身份腿在
//     效应前 typed 拒绝、零效应。
func TestSingleDiskBindingStrongFieldsComeFromObservationNotRequest(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	mountPoint := t.TempDir()

	scans := &vtScanSource{scans: []*storage.CommittedScan{
		// 格式化前:空白合格盘,观察侧不带 WWN/serial。
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "", "", "", 1<<40),
		}, nil, []string{"254:1"}),
		// 格式化后:同一设备带新文件系统身份,WWN/serial 依旧缺席。
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "fresh-fs", "", "", "ext4", 1<<40),
		}, nil, []string{"254:1"}),
	}}
	format := &vtFormat{Receipt: storage.FormatReceipt{
		DeviceRef: vtDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	caller := &vtCaller{}
	stale := &vtInvalidator{}
	creator, err := storage.NewSingleDiskCreator(db, scans, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		stale,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader: &vtMountFlip{
				caller: caller,
				before: "22 1 254:2 / / rw - ext4 /dev/root rw\n",
				after: "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
					"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n",
			},
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice:        vtLstat(map[string]string{vtDeviceRef: "8:16"}),
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab(""),
			Caller:             caller,
			Stale:              stale,
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble creator: %v", err)
	}

	// 请求携带方案面从来自带过的假身份(API 直调形状):闸对单侧缺席
	// 字段不比对,创建链放行——绑定行必须仍然只承载观察证实过的身份。
	out, err := creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "anon", DeviceMajorMinor: "8:16", DeviceRef: vtDeviceRef,
		ExpectedWWN: "FAKE-WWN", ExpectedSerial: "FAKE-SER", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("create with an unverifiable identity expectation: %v", err)
	}
	if out.Binding.WWN != "" || out.Binding.Serial != "" {
		t.Fatalf("binding strong fields = WWN %q serial %q, want the observed (absent) identity, not the unverified request values", out.Binding.WWN, out.Binding.Serial)
	}
	persisted, err := storage.GetBinding(ctx, db, out.Space.UID)
	if err != nil {
		t.Fatalf("get binding: %v", err)
	}
	if persisted.WWN != "" || persisted.Serial != "" {
		t.Fatalf("persisted binding strong fields = WWN %q serial %q, want empty (observed side carries none)", persisted.WWN, persisted.Serial)
	}
	if persisted.FsUUID != "fresh-fs" {
		t.Fatalf("binding fs uuid = %q, want the receipt identity", persisted.FsUUID)
	}
}

// 反腿:设备侧携带真 WWN 而请求期望异值——闸身份腿(两侧都有记录才
// 比对,此处两侧俱全)在效应前 typed 拒绝,零效应零台账。
func TestCreateRefusesFakeIdentityExpectationWhenDeviceCarriesWWN(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	scans := &vtScanSource{scans: []*storage.CommittedScan{
		vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 1<<40),
		}, nil, []string{"254:1"}),
	}}
	format := &vtFormat{}
	stale := &vtInvalidator{}
	creator, err := storage.NewSingleDiskCreator(db, scans, format,
		vtRefs{keys: map[string]string{vtDeviceRef: "8:16"}},
		stale,
		storage.MountApplyOptions{
			FSTabPath:          "/etc/fstab",
			Reader:             vtMountTable{content: ""},
			SpacesMountRoot:    filepath.Dir(t.TempDir()),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			StatTarget: func(string) (os.FileInfo, error) {
				return nil, fs.ErrNotExist
			},
			ReadFstab: vtFstab(""),
			Caller:    &vtCaller{},
			Stale:     stale,
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatal(err)
	}
	_, err = creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16", DeviceRef: vtDeviceRef,
		ExpectedWWN: "FAKE-WWN", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: t.TempDir(), FSType: "ext4",
	})
	if !errs.Is(err, storage.CodeDeviceIdentityMismatch) {
		t.Fatalf("err = %v, want typed DEVICE_IDENTITY_MISMATCH (identity leg, both sides present)", err)
	}
	if format.calls != 0 {
		t.Fatalf("format effect ran on a refused create: %d calls", format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}
}

// 闸拒绝腿在全链形状下同样成立:观察不完整 → OBSERVATION_STALE,
// 格式化效应零调用、台账零行(拒绝即不写)。
func TestVerticalCreateRejectsOnIncompleteObservation(t *testing.T) {
	ctx := context.Background()
	db := vtDB(t)
	scans := &vtScanSource{scans: []*storage.CommittedScan{
		vtScan(storage.DeviceCoveragePartial, []storage.ObservedDevice{
			vtDisk("8:16", "sdb", "", "W-16", "S-16", "", 1<<40),
		}, nil, nil),
	}}
	format := &vtFormat{}
	stale := &vtInvalidator{}
	creator, err := storage.NewSingleDiskCreator(db, scans, format,
		vtRefs{keys: map[string]string{}},
		stale,
		storage.MountApplyOptions{
			FSTabPath: "/etc/fstab",
			Reader:    vtMountTable{content: ""},
			// naslo-fe1p:挂载点钉根在新鲜观察腿之前(词形先于观察消费);
			// 注入临时父目录为根,让本用例仍然钉「观察不完整」腿。
			SpacesMountRoot:    filepath.Dir(t.TempDir()),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			StatTarget: func(string) (os.FileInfo, error) {
				return nil, fs.ErrNotExist
			},
			ReadFstab: vtFstab(""),
			Caller:    &vtCaller{},
			Stale:     stale,
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatal(err)
	}
	_, err = creator.Create(ctx, storage.CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:  vtDeviceRef,
		MountPoint: t.TempDir(), FSType: "ext4",
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if format.calls != 0 {
		t.Fatalf("format effect ran on a refused create: %d calls", format.calls)
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}
}
