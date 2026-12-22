package storage

// 单盘空间创建执行面钉测(naslo-d3z.1):目标导向创建的执行竖切——
// 闸(四拒)→ 格式化效应端口 → 写后必观察 → 空间+绑定+挂载台账。
// 全链零真盘:设备观察/引用解析/格式化效应/helper 命令面全部注入替身
// (测试纪律:文件级 fake,禁止动真实盘)。
//
// 全链竖切(创建→挂载→导入,含真实 fslocal 导入腿)在
// create_disk_vertical_test.go(package storage_test:fslocal import
// domain/storage,内联测试包 import 它会成环)。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// fakeScanSource 是 FreshScanSource 替身:按序回放扫描(第一次=格式化
// 前观察,第二次=格式化后观察;耗尽后停在最后一笔)。
type fakeScanSource struct {
	scans []*CommittedScan
	calls int
}

func (f *fakeScanSource) FreshScan(context.Context) (*CommittedScan, bool, error) {
	if f.calls >= len(f.scans) {
		f.calls++
		return f.scans[len(f.scans)-1], true, nil
	}
	s := f.scans[f.calls]
	f.calls++
	return s, true, nil
}

// fakeFormatEffect 是格式化效应替身:记录调用(含证据请求),回放收据
// 或错误。
type fakeFormatEffect struct {
	calls    []string
	requests []FormatRequest
	receipt  FormatReceipt
	err      error
}

func (f *fakeFormatEffect) FormatDevice(_ context.Context, req FormatRequest) (FormatReceipt, error) {
	f.calls = append(f.calls, req.DeviceRef+"|"+req.FSType)
	f.requests = append(f.requests, req)
	if f.err != nil {
		return FormatReceipt{}, f.err
	}
	return f.receipt, nil
}

// fakeRefResolver 是设备引用解析替身:ref → major:minor。
type fakeRefResolver struct {
	keys map[string]string
	err  error
}

func (f *fakeRefResolver) ResolveDeviceRef(_ context.Context, ref string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.keys[ref], nil
}

// fakeInvalidator 是 ScanInvalidator 缝的替身:记录调用,回放固定水位线
// (零值 = 从未退休——单步替身测试不承载效应前后的世代语义;缝的生产
// 语义由 create_disk_posteffect_test.go 的真协调器竖切与 devicesweep_test.go
// 钉死)。
type fakeInvalidator struct {
	calls     int
	watermark time.Time
}

func (f *fakeInvalidator) ForceRefresh() time.Time { f.calls++; return f.watermark }

// newTestCreator 组装一套全缝注入的创建器(mountPoint 是真实存在的
// 临时目录:SettleMount 的挂载点 stat 腿走真实 os.Stat)。
func newTestCreator(t *testing.T, scan *CommittedScan, mountPoint string) (*SingleDiskCreator, *fakeScanSource, *fakeFormatEffect, *fakeRefResolver, *recordingCaller) {
	t.Helper()
	return newTestCreatorOnDB(t, mustOpenDB(t), scan, mountPoint,
		&fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}})
}

// newTestCreatorOnDB 是 newTestCreator 的台账/解析器注入形:同一控制库
// 供创建链与在册引用事实(绑定/挂载记录种子行)共用(naslo-gf3e)。
func newTestCreatorOnDB(t *testing.T, db *sqlite.DB, scan *CommittedScan, mountPoint string, refs *fakeRefResolver) (*SingleDiskCreator, *fakeScanSource, *fakeFormatEffect, *fakeRefResolver, *recordingCaller) {
	t.Helper()
	src := &fakeScanSource{scans: []*CommittedScan{scan}}
	format := &fakeFormatEffect{receipt: FormatReceipt{
		DeviceRef: testDeviceRef, FSType: "ext4", FSUUID: "fresh-fs"}}
	caller := &recordingCaller{}
	opts := MountApplyOptions{
		FSTabPath: "/etc/fstab",
		Reader:    fakeMountReader{content: tankMountTable(mountPoint)},
		// naslo-fe1p:创建面挂载点钉根——竖切仍以真实临时目录作挂载点,
		// 把挂载根注入为其父目录(挂载点严格在根内,真实 os.Stat 腿不变)。
		SpacesMountRoot:    filepath.Dir(mountPoint),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		LstatDevice: func(p string) (os.FileInfo, error) {
			if p == testDeviceRef {
				return fakeBlock("wwn-W-16", 8, 16), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: os.Stat,
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     caller,
		Stale:      &fakeInvalidator{},
	}
	c, err := NewSingleDiskCreator(db, src, format, refs, &fakeInvalidator{}, opts, noNestedMounts)
	if err != nil {
		t.Fatalf("new creator: %v", err)
	}
	return c, src, format, refs, caller
}

// noNestedMounts 是本包注册链测试的嵌套挂载观察替身:恒空观察(请求根
// 之下无挂载点的世界)。含嵌套挂载的注册链竖切钉在
// TestCreateSingleDiskRefusesNestedMounts。
var noNestedMounts NestedMountScanner = func(string) ([]string, error) { return nil, nil }

const testDeviceRef = "/dev/disk/by-id/wwn-W-16"

// tankMountTable 造一张声称 8:16 挂在 mountPoint 的挂载表(控制面根在
// 254:2,与生产 mountinfo 形状一致)。
func tankMountTable(mountPoint string) string {
	return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
		"23 1 8:16 / " + mountPoint + " rw - ext4 /dev/sdb1 rw\n"
}

// blankScan 造一块空白合格盘的 COMPLETE 扫描(控制面在 254:1)。
func blankScan() *CommittedScan {
	return gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
}

// createReq 是与 blankScan 逐字匹配的创建请求。
func createReq(mountPoint string) CreateSingleDiskRequest {
	return CreateSingleDiskRequest{
		Name: "tank", DeviceMajorMinor: "8:16",
		DeviceRef:   testDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		MountPoint: mountPoint, FSType: "ext4",
	}
}

// 四条拒绝腿在执行面上零写:无空间行、无绑定行、无挂载记录,
// 格式化效应零调用(拒绝即不写)。
func TestCreateSingleDiskRefusalLegs(t *testing.T) {
	cases := []struct {
		name       string
		scan       *CommittedScan
		mut        func(*CreateSingleDiskRequest)
		wantErr    errs.Code
		wantReason string
	}{
		{
			// 拒绝腿 4:观察不完整不得当成空盘。
			name:    "incomplete observation",
			scan:    gateScan(DeviceCoveragePartial, []ObservedDevice{blankTank()}, nil, nil),
			wantErr: errs.CodeObservationStale,
		},
		{
			// 拒绝腿 2:系统盘(控制面设备在 8:16)。
			name:    "system disk",
			scan:    gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"8:16"}),
			wantErr: CodeSystemDeviceProtected,
		},
		{
			// 拒绝腿 1:设备身份不符(wwn 变动)。
			name:    "device identity mismatch",
			scan:    blankScan(),
			mut:     func(r *CreateSingleDiskRequest) { r.ExpectedWWN = "W-OTHER" },
			wantErr: CodeDeviceIdentityMismatch,
		},
		{
			// 2026-10-21 设备分类裁决:高级类设备无授权 = typed 428 零效应。
			name: "advanced device without authorization",
			scan: gateScan(DeviceCoverageComplete, []ObservedDevice{{
				MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 1 << 40,
				WWN: "W-16", Serial: "S-16",
				Transport: "usb", DeviceClass: DeviceClassAdvanced,
			}}, nil, []string{"254:1"}),
			wantErr:    errs.CodePreconditionRequired,
			wantReason: ReasonGateAdvancedAuthorizationRequired,
		},
		{
			// 计划假定空盘,观察发现签名(计划以来世界变了)。
			name: "no longer blank",
			scan: gateScan(DeviceCoverageComplete, []ObservedDevice{
				gateObsDevice("8:16", "sdb", "someone-data", "W-16", "S-16", "ext4", 1<<40),
			}, nil, []string{"254:1"}),
			wantErr: CodeDeviceIdentityMismatch,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c2, _, format, _, _ := newTestCreator(t, c.scan, t.TempDir())
			req := createReq(t.TempDir())
			if c.mut != nil {
				c.mut(&req)
			}
			_, err := c2.Create(context.Background(), req)
			if !errs.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %s", err, c.wantErr)
			}
			if c.wantReason != "" && !hasDetailsReason(err, c.wantReason) {
				t.Fatalf("err = %v, want reason %s", err, c.wantReason)
			}
			if len(format.calls) != 0 {
				t.Fatalf("format effect must not run on a refused create: %v", format.calls)
			}
			spaces, err := ListSpaces(context.Background(), c2.db)
			if err != nil || len(spaces) != 0 {
				t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
			}
			mounts, err := ListMountRecords(context.Background(), c2.db)
			if err != nil || len(mounts) != 0 {
				t.Fatalf("mount records = %+v err=%v, want zero rows", mounts, err)
			}
		})
	}

	// 拒绝腿 3:存在引用——设备已被既有绑定引用(数据盘二次创建被挡)。
	t.Run("device referenced", func(t *testing.T) {
		c2, _, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
		db := c2.db
		ctx := context.Background()
		existing, err := CreateSpace(ctx, db, SpaceSpec{Name: "old"})
		if err != nil {
			t.Fatalf("seed space: %v", err)
		}
		if _, err := AdoptSpace(ctx, db, existing.UID, existing.EntityVersion,
			BindingSpec{Provider: ProviderSingleDisk, WWN: "W-16"}); err != nil {
			t.Fatalf("seed binding: %v", err)
		}
		_, err = c2.Create(ctx, createReq(t.TempDir()))
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED", err)
		}
		if len(format.calls) != 0 {
			t.Fatalf("format effect must not run: %v", format.calls)
		}
	})
}

// naslo-fe1p 红测:创建链效应前的词形拒绝腿——穿越名与根外挂载点都
// 必须在任何观察消费/破坏性效应之前 typed SCHEMA_INVALID(零效应、
// 零台账;API 直调不得绕过前端 ar8u 的 UI 面)。
func TestCreateSingleDiskRejectsTraversalNameAndOutsideRootMount(t *testing.T) {
	c, _, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	req := createReq("/srv/spaces/tank")
	req.Name = "../foo"
	if _, err := c.Create(context.Background(), req); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("traversal name err = %v, want SCHEMA_INVALID", err)
	}
	if len(format.calls) != 0 {
		t.Fatalf("format effect must not run on a word-shape refusal: %v", format.calls)
	}

	c2, _, format2, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	req2 := createReq("/srv/spaces/../escape")
	if _, err := c2.Create(context.Background(), req2); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("outside-root mount point err = %v, want SCHEMA_INVALID", err)
	}
	if len(format2.calls) != 0 {
		t.Fatalf("format effect must not run on an outside-root refusal: %v", format2.calls)
	}
}

// 写后必观察:格式化效应已发生而重观察证明不了新文件系统身份时,
// 台账零行、typed OBSERVATION_STALE——绝不把"可能格式化了一半"的盘
// 结算成已创建空间(三态纪律:结果不明先观察,永不盲结算)。
func TestCreateRefusesWhenPostFormatObservationDisagrees(t *testing.T) {
	c, src, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	// 格式化后的观察仍是空盘(收据身份未出现)——观察与效应互斥。
	src.scans = append(src.scans, blankScan())
	_, err := c.Create(context.Background(), createReq(t.TempDir()))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if len(format.calls) != 1 {
		t.Fatalf("the format effect did happen and must be reported honestly: %v", format.calls)
	}
	spaces, err := ListSpaces(context.Background(), c.db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero ledger rows", spaces, err)
	}
}

// 格式化效应的请求必须携带闸核验过的目标证据(取闸运行所依据的最新
// 观察)——helper 作为独立 root 进程按这组事实做执行前二次核验
// (naslo-1pq)。证据缺位 = 盲格式化,适配层拒绝。
func TestCreateForwardsGateVerifiedEvidenceToFormatEffect(t *testing.T) {
	c, src, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	src.scans = append(src.scans, blankScan()) // 重观察仍是空盘 → OBSERVATION_STALE
	_, err := c.Create(context.Background(), createReq(t.TempDir()))
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
	if len(format.requests) != 1 {
		t.Fatalf("format ran %d times, want exactly one", len(format.requests))
	}
	req := format.requests[0]
	if req.DeviceRef != testDeviceRef || req.FSType != "ext4" {
		t.Fatalf("format request ref/fs = %s/%s, want %s/ext4", req.DeviceRef, req.FSType, testDeviceRef)
	}
	if req.MajorMinor != "8:16" || req.Serial != "S-16" || req.SizeBytes != 1<<40 {
		t.Fatalf("format request evidence = %+v, want the scan-verified facts (8:16/S-16/1TiB)", req)
	}
}

// 格式化效应报错:零台账行,错误逐字上抛(FAILED/UNCERTAIN 由效应
// 端口自己的 typed 错误承载,执行面不吞、不重试)。
func TestCreatePropagatesFormatEffectFailure(t *testing.T) {
	c, _, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	format.err = errs.E(errs.CodeOperationUncertain, "mkfs outcome unknowable")
	_, err := c.Create(context.Background(), createReq(t.TempDir()))
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("err = %v, want the effect's typed uncertainty verbatim", err)
	}
	spaces, _ := ListSpaces(context.Background(), c.db)
	if len(spaces) != 0 {
		t.Fatalf("spaces = %+v, want zero rows", spaces)
	}
}

// 收据自证:效应端口没有观察并报告新文件系统身份的收据 = 效应不完整,
// typed INTERNAL(执行面不以无身份收据落绑定——绑定需要强字段)。
func TestCreateRefusesReceiptWithoutFSUUID(t *testing.T) {
	c, _, format, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	format.receipt.FSUUID = ""
	_, err := c.Create(context.Background(), createReq(t.TempDir()))
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want INTERNAL (receipt must self-observe)", err)
	}
}

// 词形闸:请求形状、fstab 封闭词表、盲挂词表。
func TestCreateRequestValidation(t *testing.T) {
	base := blankScan()
	cases := []struct {
		name string
		mut  func(*CreateSingleDiskRequest)
	}{
		{"blank name", func(r *CreateSingleDiskRequest) { r.Name = " " }},
		{"bad maj:min", func(r *CreateSingleDiskRequest) { r.DeviceMajorMinor = "sdb" }},
		{"relative device ref", func(r *CreateSingleDiskRequest) { r.DeviceRef = "dev/sdb" }},
		{"relative mount point", func(r *CreateSingleDiskRequest) { r.MountPoint = "mnt/tank" }},
		{"blind-mount fstype", func(r *CreateSingleDiskRequest) { r.FSType = "zfs" }},
		{"unknown fstype", func(r *CreateSingleDiskRequest) { r.FSType = "ufsWithoutFstab" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c2, _, format, _, _ := newTestCreator(t, base, t.TempDir())
			req := createReq(t.TempDir())
			c.mut(&req)
			if _, err := c2.Create(context.Background(), req); !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("err = %v, want SCHEMA_INVALID", err)
			}
			if len(format.calls) != 0 {
				t.Fatalf("format must not run: %v", format.calls)
			}
		})
	}
}

// TestCreateSingleDiskRefusesNestedMounts — naslo-7nt0 注册链竖切:请求根
// 之下已有挂载点(嵌套挂载观察替身如实回报)→ typed NESTED_MOUNTS,零效应
// 零台账;挂载表读不出 → OBSERVATION_STALE(观察不完整,不是「没有嵌套
// 挂载」,纪律 5)。§5.2「纳管前识别危险链接/嵌套挂载」只有在注册链真实
// 接线才算防线(旧仓 NX-0533 教训:代码存在+单测绿 ≠ 生产路径经过它)。
func TestCreateSingleDiskRefusesNestedMounts(t *testing.T) {
	mountPoint := t.TempDir()
	c, _, format, _, _ := newTestCreator(t, blankScan(), mountPoint)
	c.nested = func(root string) ([]string, error) {
		return []string{root + "/vol", root + "/docs"}, nil
	}
	_, err := c.Create(context.Background(), createReq(mountPoint))
	if !errs.Is(err, CodeNestedMounts) {
		t.Fatalf("err = %v, want typed NESTED_MOUNTS", err)
	}
	if len(format.calls) != 0 {
		t.Fatalf("format effect must not run on a refused create: %v", format.calls)
	}
	spaces, err := ListSpaces(context.Background(), c.db)
	if err != nil || len(spaces) != 0 {
		t.Fatalf("spaces = %+v err=%v, want zero rows (拒绝即不写)", spaces, err)
	}

	// 挂载表读不出 = 证据通道失效:typed OBSERVATION_STALE(刷新重试),
	// 绝不是「没有嵌套挂载」的放行。
	c2, _, format2, _, _ := newTestCreator(t, blankScan(), mountPoint)
	c2.nested = func(string) ([]string, error) { return nil, fs.ErrPermission }
	if _, err := c2.Create(context.Background(), createReq(mountPoint)); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE (an unreadable mount table is not an empty one)", err)
	}
	if len(format2.calls) != 0 {
		t.Fatalf("format effect must not run: %v", format2.calls)
	}
}

// 端口缺一即拒(纪律 7:能力不完整就拒绝,不静默降级)。
func TestNewSingleDiskCreatorFailsClosed(t *testing.T) {
	src := &fakeScanSource{scans: []*CommittedScan{blankScan()}}
	format := &fakeFormatEffect{}
	refs := &fakeRefResolver{keys: map[string]string{}}
	stale := &fakeInvalidator{}
	opts, _ := settleOpts(testFstab)
	db := mustOpenDB(t)
	negatives := []struct {
		name string
		new  func() (*SingleDiskCreator, error)
	}{
		{"nil db", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(nil, src, format, refs, stale, opts, noNestedMounts)
		}},
		{"nil scans", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(db, nil, format, refs, stale, opts, noNestedMounts)
		}},
		{"nil format", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(db, src, nil, refs, stale, opts, noNestedMounts)
		}},
		{"nil refs", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(db, src, format, nil, stale, opts, noNestedMounts)
		}},
		{"nil scan invalidator", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(db, src, format, refs, nil, opts, noNestedMounts)
		}},
		{"nil nested mount scanner", func() (*SingleDiskCreator, error) {
			return NewSingleDiskCreator(db, src, format, refs, stale, opts, nil)
		}},
		{"mount opts without caller", func() (*SingleDiskCreator, error) {
			bad := opts
			bad.Caller = nil
			return NewSingleDiskCreator(db, src, format, refs, stale, bad, noNestedMounts)
		}},
		{"mount opts without scan invalidator", func() (*SingleDiskCreator, error) {
			bad := opts
			bad.Stale = nil
			return NewSingleDiskCreator(db, src, format, refs, stale, bad, noNestedMounts)
		}},
	}
	for _, c := range negatives {
		if _, err := c.new(); !errs.Is(err, errs.CodeInternal) && !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want a typed construction refusal", c.name, err)
		}
	}
}

// 扫描源答"不新鲜"(EnsureFresh 预算耗尽的如实回答):执行面不得拿
// 陈旧观察放行破坏性动词——OBSERVATION_STALE。
func TestCreateRefusesNotFreshScan(t *testing.T) {
	c, _, _, _, _ := newTestCreator(t, blankScan(), t.TempDir())
	c.scans = notFreshSource{inner: c.scans}
	if _, err := c.Create(context.Background(), createReq(t.TempDir())); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("err = %v, want OBSERVATION_STALE", err)
	}
}

type notFreshSource struct{ inner FreshScanSource }

func (n notFreshSource) FreshScan(ctx context.Context) (*CommittedScan, bool, error) {
	_, _, _ = n.inner.FreshScan(ctx)
	return nil, false, nil
}

// 悬空引用(设备已拔出,lstat NotExist)证明不指目标:不是引用命中;
// 不可读(权限/IO)证明不了:fail closed 归类。
func TestMountRefResolutionClassification(t *testing.T) {
	resolver := &fakeRefResolver{keys: map[string]string{}}
	rec := MountRecord{UID: "mnt-x", Device: "/dev/disk/by-id/gone", State: MountStateApplied}
	resolver.err = fs.ErrNotExist
	key, class, err := resolveMountRef(context.Background(), resolver, rec)
	if err != nil || key != "" || class != mountRefAbsent {
		t.Fatalf("absent ref: key=%q class=%d err=%v", key, class, err)
	}
	resolver.err = errors.New("lstat: permission denied")
	_, class, err = resolveMountRef(context.Background(), resolver, rec)
	if err == nil || class != mountRefUnreadable {
		t.Fatalf("unreadable ref: class=%d err=%v, want fail-closed classification", class, err)
	}
}

// 销毁预检(销毁动词的闸,装配面入口):绑定强字段定位设备并 VERIFIED;
// 外域引用命中 → DEVICE_REFERENCED;身份漂移 → DEVICE_IDENTITY_MISMATCH;
// External 空间不是销毁对象。
func TestDestroyPrecheckVertical(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	space := mustCreateSpace(t, db, "tank")
	if _, err := AdoptSpace(ctx, db, space.UID, space.EntityVersion,
		BindingSpec{Provider: ProviderSingleDisk, FsUUID: "pool-fs", WWN: "W-16", Serial: "S-16", Path: "/mnt/tank"}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := RecordMount(ctx, db, RecordMountSpec{SpaceID: space.UID,
		Device: testDeviceRef, MountPoint: "/mnt/tank", FSType: "ext4"}); err != nil {
		t.Fatalf("seed mount: %v", err)
	}
	bound := blankTank()
	bound.UUID = "pool-fs"
	bound.Fstype = "ext4"
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{bound},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})

	pre, err := NewDestroyPrechecker(db, &fakeScanSource{scans: []*CommittedScan{scan}},
		&fakeRefResolver{keys: map[string]string{testDeviceRef: "8:16"}}, testForeignSource{})
	if err != nil {
		t.Fatalf("assemble prechecker: %v", err)
	}
	out, err := pre.Precheck(ctx, space.UID)
	if err != nil {
		t.Fatalf("precheck: %v", err)
	}
	if out.Space.UID != space.UID || out.Binding.FsUUID != "pool-fs" {
		t.Fatalf("precheck facts = space %s binding %+v", out.Space.UID, out.Binding)
	}
	if out.Identity.Decision != IdentityVerified || out.Device.MajorMinor != "8:16" {
		t.Fatalf("identity/device = %s/%s, want VERIFIED on 8:16", out.Identity.Decision, out.Device.MajorMinor)
	}
	if out.Judgement != DeviceInUse {
		t.Fatalf("judgement = %s, want IN_USE (挂载中的数据盘是销毁对象的预期状态)", out.Judgement)
	}

	// 外域引用(shared folder 等跨域事实经装配端口供给)→ DEVICE_REFERENCED。
	pre2, _ := NewDestroyPrechecker(db, &fakeScanSource{scans: []*CommittedScan{scan}},
		&fakeRefResolver{keys: map[string]string{}},
		testForeignSource{hits: []ReferenceHit{{Kind: RefKindForeign, UID: "folder-9"}}})
	_, err = pre2.Precheck(ctx, space.UID)
	if !errs.Is(err, CodeDeviceReferenced) {
		t.Fatalf("foreign refs: err = %v, want DEVICE_REFERENCED", err)
	}

	// 绑定身份对不上盘的两个真实形状:同一 fs uuid 出现在两条独立候选
	// (克隆,预检定位腿在全候选上裁决)→ CLONE_CONFLICT →
	// DEVICE_IDENTITY_MISMATCH;绑定文件系统的缺席已确证(重格式化,
	// COMPLETE 覆盖)→ NOT_FOUND。
	twinA := blankTank()
	twinA.UUID = "pool-fs"
	twinA.Fstype = "ext4"
	twinB := twinA
	twinB.MajorMinor = "8:32"
	twinB.Name = "sdc"
	twinB.WWN = "W-32"
	twinB.Serial = "S-32"
	clone := gateScan(DeviceCoverageComplete, []ObservedDevice{twinA, twinB},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})
	pre3, _ := NewDestroyPrechecker(db, &fakeScanSource{scans: []*CommittedScan{clone}},
		&fakeRefResolver{keys: map[string]string{}}, testForeignSource{})
	if _, err := pre3.Precheck(ctx, space.UID); !errs.Is(err, CodeDeviceIdentityMismatch) {
		t.Fatalf("clone identity: err = %v, want DEVICE_IDENTITY_MISMATCH", err)
	}
	refmt := blankTank()
	refmt.UUID = "someone-elses-fs"
	refmt.Fstype = "ext4"
	wiped := gateScan(DeviceCoverageComplete, []ObservedDevice{refmt},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})
	pre4, _ := NewDestroyPrechecker(db, &fakeScanSource{scans: []*CommittedScan{wiped}},
		&fakeRefResolver{keys: map[string]string{}}, testForeignSource{})
	if _, err := pre4.Precheck(ctx, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("reformatted fs: err = %v, want NOT_FOUND (absence proven)", err)
	}

	// External 空间(无绑定)不是销毁对象:SPACE_NOT_MANAGED。
	external := mustCreateSpace(t, db, "imported")
	if _, err := pre.Precheck(ctx, external.UID); !errs.Is(err, CodeSpaceNotManaged) {
		t.Fatalf("external space: err = %v, want SPACE_NOT_MANAGED", err)
	}
}

// 销毁预检构造闸:端口缺一即拒。
func TestNewDestroyPrecheckerFailsClosed(t *testing.T) {
	src := &fakeScanSource{}
	refs := &fakeRefResolver{keys: map[string]string{}}
	db := mustOpenDB(t)
	if _, err := NewDestroyPrechecker(db, src, refs, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil foreign port: err = %v, want INTERNAL", err)
	}
	if _, err := NewDestroyPrechecker(nil, src, refs, testForeignSource{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil db: err = %v, want INTERNAL", err)
	}
	if _, err := NewDestroyPrechecker(db, nil, refs, testForeignSource{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil scans: err = %v, want INTERNAL", err)
	}
	if _, err := NewDestroyPrechecker(db, src, nil, testForeignSource{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil refs: err = %v, want INTERNAL", err)
	}
}

// testForeignSource 是 ForeignReferenceSource 的固定替身。
type testForeignSource struct{ hits []ReferenceHit }

func (f testForeignSource) ReferencesOnSpace(context.Context, string) ([]ReferenceHit, error) {
	return f.hits, nil
}

// 编译期钉:执行面消费的端口形状(装配层实现这些口)。
var (
	_ FreshScanSource        = (*fakeScanSource)(nil)
	_ FormatEffect           = (*fakeFormatEffect)(nil)
	_ DeviceRefResolver      = (*fakeRefResolver)(nil)
	_ ForeignReferenceSource = testForeignSource{}
	_ ScanInvalidator        = (*fakeInvalidator)(nil)
)
