package storage

// 格式化/销毁安全核对闸的四条拒绝腿钉测(naslo-d3z.1,architecture.md
// §5.1「格式化和销毁之前重新核对设备身份、系统盘/使用情况和引用,观察
// 不完整不能当成空盘」):
//
//   1. 设备身份不符 → DEVICE_IDENTITY_MISMATCH(身份字段/引用指向/空盘
//      假定不成立);
//   2. 系统盘 → SYSTEM_DEVICE_PROTECTED(SYSTEM 压过一切,两种动词都拒);
//   3. 存在引用 → DEVICE_REFERENCED(绑定/活跃挂载记录/导入记录;
//      不可读的引用 fail closed;销毁豁免本空间自己的行);
//   4. 观察不完整 → OBSERVATION_STALE(nil 扫描/PARTIAL/FAILED——不完整
//      扫描证明不了空盘,纪律 5:诚实降级,拒绝 fail-open)。
//
// 全部钉测走纯函数 CheckDestructiveTarget(结构形变体
// CheckDestructiveTargetVerdict 携带引用命中清单):零 IO,判定只消费
// 注入的扫描与引用事实;真实盘语义零接触(测试纪律:文件级 fake)。

import (
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// gateObsDevice 造一台观察设备节点(major:minor + 可选签名/硬件身份)。
func gateObsDevice(mm, name, uuid, wwn, serial, fstype string, size int64) ObservedDevice {
	return ObservedDevice{
		MajorMinor: mm, Name: name, DeviceType: "disk",
		SizeBytes: size, UUID: uuid, WWN: wwn, Serial: serial, Fstype: fstype,
	}
}

// gateScan 造一笔 COMPLETE(或指定覆盖)扫描台账:devices + mounts 进
// 判定,Judged 由真实 JudgeCandidates 产出,全设备行原样携带(与生产
// commit 同形,naslo-gf3e;测试不重新实现系统盘/占用规则)。
func gateScan(coverage DeviceCoverage, devices []ObservedDevice, mounts []ObservedDeviceMount, controlPlane []string) *CommittedScan {
	obs := &DeviceObservation{
		ScanID:              "devscan-gate",
		Coverage:            coverage,
		StartedAt:           time.Now().Add(-time.Second),
		CollectedAt:         time.Now(),
		Devices:             devices,
		Mounts:              mounts,
		ControlPlaneDevices: controlPlane,
	}
	return &CommittedScan{
		ScanID: obs.ScanID, BootID: "boot-gate", Coverage: coverage,
		Producer: DeviceScanProducer, StartedAt: obs.StartedAt,
		CollectedAt: obs.CollectedAt, CommittedAt: time.Now(),
		Judged:  JudgeCandidates(obs),
		Devices: devices,
		Mounts:  mounts,
	}
}

// blankTank 是标准空白盘:8:16,wwn W-16,serial S-16,1TiB,无签名无挂载。
func blankTank() ObservedDevice {
	return gateObsDevice("8:16", "sdb", "", "W-16", "S-16", "", 1<<40)
}

// formatExpectation 是与 blankTank 逐字匹配的 FORMAT 期望。
func formatExpectation() DeviceExpectation {
	return DeviceExpectation{
		MajorMinor: "8:16", DeviceRef: "/dev/disk/by-id/wwn-W-16",
		WWN: "W-16", Serial: "S-16", SizeBytes: 1 << 40, Blank: true,
	}
}

// emptyRefs 是无引用事实(引用解析键空表)。
func emptyRefs() DeviceReferences {
	return DeviceReferences{ResolvedRefKeys: map[string]string{}}
}

// gateIn 组装 GateInput,并按 refs.ResolvedRefKeys 解析期望引用(与服务
// 腿同样的解析后事实形状)。
func gateIn(verb GateVerb, exp DeviceExpectation, scan *CommittedScan, refs DeviceReferences) GateInput {
	in := GateInput{Verb: verb, Expected: exp, Scan: scan, References: refs}
	if exp.DeviceRef != "" {
		in.ResolvedRefKey = refs.ResolvedRefKeys[exp.DeviceRef]
	}
	return in
}

func TestGateFormatPassesBlankEligibleDevice(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
	refs := emptyRefs()
	refs.ResolvedRefKeys["/dev/disk/by-id/wwn-W-16"] = "8:16"
	if err := CheckDestructiveTarget(gateIn(GateFormat, formatExpectation(), scan, refs)); err != nil {
		t.Fatalf("blank eligible device must pass the format gate: %v", err)
	}
}

// 2026-10-21 设备分类裁决第5条:高级类设备的破坏性创建要求请求级显式
// 授权——缺席 = 428 零效应(ADVANCED_DEVICE_AUTHORIZATION_REQUIRED),携带
// 后放行;分类永不构成 DEVICE_IDENTITY_MISMATCH 一类的安全拒绝。
func TestGateFormatRefusesAdvancedDeviceWithoutAuthorization(t *testing.T) {
	disk := blankTank()
	disk.Transport = "usb"
	disk.DeviceClass = DeviceClassAdvanced
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{disk}, nil, []string{"254:1"})
	err := CheckDestructiveTarget(GateInput{
		Verb: GateFormat, Expected: formatExpectation(), Scan: scan,
		ResolvedRefKey: "8:16", References: emptyRefs(),
	})
	if !errs.Is(err, errs.CodePreconditionRequired) || !hasDetailsReason(err, ReasonGateAdvancedAuthorizationRequired) {
		t.Fatalf("format err = %v, want PRECONDITION_REQUIRED with %s", err, ReasonGateAdvancedAuthorizationRequired)
	}
	authorized := CheckDestructiveTarget(GateInput{
		Verb: GateFormat, Expected: formatExpectation(), Scan: scan,
		ResolvedRefKey: "8:16", References: emptyRefs(),
		Authorization: DeviceAuthorization{Advanced: true},
	})
	if authorized != nil {
		t.Fatalf("format with advanced authorization = %v, want pass", authorized)
	}
}

// 裁决第8条:共享访问类设备另要求归属确认——系统不声称已排除其他主机
// 并发写;确认携带后放行。
func TestGateFormatRefusesSharedDeviceWithoutOwnershipConfirmation(t *testing.T) {
	disk := blankTank()
	disk.Transport = "iscsi"
	disk.DeviceClass = DeviceClassAdvanced
	disk.SharedAccess = true
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{disk}, nil, []string{"254:1"})
	err := CheckDestructiveTarget(GateInput{
		Verb: GateFormat, Expected: formatExpectation(), Scan: scan,
		ResolvedRefKey: "8:16", References: emptyRefs(),
		Authorization: DeviceAuthorization{Advanced: true},
	})
	if !errs.Is(err, errs.CodePreconditionRequired) || !hasDetailsReason(err, ReasonGateSharedOwnershipUnconfirmed) {
		t.Fatalf("format err = %v, want PRECONDITION_REQUIRED with %s", err, ReasonGateSharedOwnershipUnconfirmed)
	}
	confirmed := CheckDestructiveTarget(GateInput{
		Verb: GateFormat, Expected: formatExpectation(), Scan: scan,
		ResolvedRefKey: "8:16", References: emptyRefs(),
		Authorization: DeviceAuthorization{Advanced: true, SharedOwnershipConfirmed: true},
	})
	if confirmed != nil {
		t.Fatalf("format with ownership confirmation = %v, want pass", confirmed)
	}
}

// 裁决第9条:标准类设备不要求任何授权——零值 GateInput 放行。
func TestGateFormatStandardDeviceNeedsNoAuthorization(t *testing.T) {
	disk := blankTank()
	disk.Transport = "sata"
	disk.DeviceClass = DeviceClassStandard
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{disk}, nil, []string{"254:1"})
	err := CheckDestructiveTarget(GateInput{
		Verb: GateFormat, Expected: formatExpectation(), Scan: scan,
		ResolvedRefKey: "8:16", References: emptyRefs(),
	})
	if err != nil {
		t.Fatalf("format err = %v, want pass without authorization", err)
	}
}

// 拒绝腿 4:观察不完整不得当成空盘(nil 扫描/PARTIAL/FAILED)。
func TestGateFormatRefusesIncompleteObservation(t *testing.T) {
	cases := []struct {
		name string
		scan *CommittedScan
	}{
		{"nil scan", nil},
		{"partial scan", gateScan(DeviceCoveragePartial, []ObservedDevice{blankTank()}, nil, nil)},
		{"failed scan", gateScan(DeviceCoverageFailed, nil, nil, nil)},
	}
	for _, c := range cases {
		err := CheckDestructiveTarget(gateIn(GateFormat, formatExpectation(), c.scan, emptyRefs()))
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("%s: err = %v, want OBSERVATION_STALE", c.name, err)
		}
		if !hasDetailsReason(err, ReasonGateObservationIncomplete) {
			t.Fatalf("%s: err missing reason %s: %v", c.name, ReasonGateObservationIncomplete, err)
		}
	}
}

// 拒绝腿 2:系统盘拒绝(root 挂载/控制面设备在闭包内)。
func TestGateFormatRefusesSystemDisk(t *testing.T) {
	sysDisk := gateObsDevice("254:1", "sda", "", "W-1", "S-1", "", 1<<40)
	partition := ObservedDevice{MajorMinor: "254:2", Name: "sda1", ParentMajorMinor: "254:1",
		DeviceType: "part", SizeBytes: 1 << 40, Fstype: "ext4", UUID: "sys-fs"}
	mounts := []ObservedDeviceMount{{Device: "254:2", MountPoint: "/", Fstype: "ext4"}}
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{sysDisk, partition}, mounts, []string{})

	exp := DeviceExpectation{MajorMinor: "254:1", WWN: "W-1", Serial: "S-1",
		SizeBytes: 1 << 40, Blank: true}
	err := CheckDestructiveTarget(gateIn(GateFormat, exp, scan, emptyRefs()))
	if !errs.Is(err, CodeSystemDeviceProtected) {
		t.Fatalf("root-device disk: err = %v, want SYSTEM_DEVICE_PROTECTED", err)
	}
	if !hasDetailsReason(err, ReasonSystemRootDevice) {
		t.Fatalf("root-device disk: err must carry the judgement reason verbatim: %v", err)
	}

	// 控制面设备(装配层解析的控制 DB 载体)同样拒绝。
	cpScan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"8:16"})
	err = CheckDestructiveTarget(gateIn(GateFormat, formatExpectation(), cpScan, emptyRefs()))
	if !errs.Is(err, CodeSystemDeviceProtected) {
		t.Fatalf("control-plane device: err = %v, want SYSTEM_DEVICE_PROTECTED", err)
	}
	if !hasDetailsReason(err, ReasonSystemControlPlane) {
		t.Fatalf("control-plane device: err missing %s: %v", ReasonSystemControlPlane, err)
	}
}

// 拒绝腿 1:设备身份不符(wwn/serial/容量字段变动;引用指向别处)。
func TestGateFormatRefusesIdentityMismatch(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
	cases := []struct {
		name string
		exp  DeviceExpectation
		ref  string // ResolvedRefKey 覆盖("" = 目标自身)
	}{
		{name: "wwn changed",
			exp: DeviceExpectation{MajorMinor: "8:16", WWN: "W-DIFFERENT", Serial: "S-16", SizeBytes: 1 << 40, Blank: true}},
		{name: "serial changed",
			exp: DeviceExpectation{MajorMinor: "8:16", WWN: "W-16", Serial: "S-DIFFERENT", SizeBytes: 1 << 40, Blank: true}},
		{name: "size changed",
			exp: DeviceExpectation{MajorMinor: "8:16", WWN: "W-16", Serial: "S-16", SizeBytes: 2 << 40, Blank: true}},
		{name: "device ref resolves elsewhere",
			exp: formatExpectation(), ref: "8:32"},
	}
	for _, c := range cases {
		refs := emptyRefs()
		in := gateIn(GateFormat, c.exp, scan, refs)
		if c.ref != "" {
			in.ResolvedRefKey = c.ref
		}
		err := CheckDestructiveTarget(in)
		if !errs.Is(err, CodeDeviceIdentityMismatch) {
			t.Fatalf("%s: err = %v, want DEVICE_IDENTITY_MISMATCH", c.name, err)
		}
		want := ReasonGateIdentityFieldsChanged
		if c.ref != "" {
			want = ReasonGateRefPointsElsewhere
		}
		if !hasDetailsReason(err, want) {
			t.Fatalf("%s: want reason %s: %v", c.name, want, err)
		}
	}
}

// FORMAT 特有:计划假定空盘,观察发现签名/占用(自计划以来世界变了)。
func TestGateFormatRefusesNoLongerBlank(t *testing.T) {
	used := blankTank()
	used.UUID = "someone-data"
	used.Fstype = "ext4"
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{used}, nil, []string{"254:1"})
	refs := emptyRefs()
	refs.ResolvedRefKeys["/dev/disk/by-id/wwn-W-16"] = "8:16"
	err := CheckDestructiveTarget(gateIn(GateFormat, formatExpectation(), scan, refs))
	if !errs.Is(err, CodeDeviceIdentityMismatch) {
		t.Fatalf("err = %v, want DEVICE_IDENTITY_MISMATCH", err)
	}
	if !hasDetailsReason(err, ReasonGateDeviceNoLongerBlank) {
		t.Fatalf("want reason %s: %v", ReasonGateDeviceNoLongerBlank, err)
	}
}

// 拒绝腿 3:存在引用(绑定强字段/活跃挂载记录/导入记录;不可读引用
// fail closed;REMOVED 死信不是引用)。
func TestGateFormatRefusesReferences(t *testing.T) {
	// 期望侧显式声明目标非空(重格式化类动词):签名/占用状态腿放行,
	// 引用腿独立可达。
	exp := DeviceExpectation{MajorMinor: "8:16", WWN: "W-16", Serial: "S-16",
		SizeBytes: 1 << 40, Blank: false}
	bound := blankTank()
	bound.UUID = "data-fs"
	bound.Fstype = "ext4"
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{bound},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/old", Fstype: "ext4"}}, []string{"254:1"})

	cases := []struct {
		name     string
		refs     DeviceReferences
		wantKind string
		wantUID  string
	}{
		{
			name: "space binding carries the fs uuid",
			refs: DeviceReferences{
				Bindings:        []Binding{{UID: "sbnd-1", SpaceUID: "spc-1", FsUUID: "data-fs"}},
				ResolvedRefKeys: map[string]string{},
			},
			wantKind: RefKindSpaceBinding, wantUID: "sbnd-1",
		},
		{
			name: "space binding carries the wwn",
			refs: DeviceReferences{
				Bindings:        []Binding{{UID: "sbnd-2", SpaceUID: "spc-2", WWN: "W-16"}},
				ResolvedRefKeys: map[string]string{},
			},
			wantKind: RefKindSpaceBinding, wantUID: "sbnd-2",
		},
		{
			name: "active mount record resolves onto the device",
			refs: DeviceReferences{
				Mounts:          []MountRecord{{UID: "mnt-1", SpaceID: "spc-3", Device: "/dev/disk/by-id/wwn-W-16", State: MountStateApplied}},
				ResolvedRefKeys: map[string]string{"/dev/disk/by-id/wwn-W-16": "8:16"},
			},
			wantKind: RefKindMountRecord, wantUID: "mnt-1",
		},
		{
			name: "removed mount records are dead letters",
			refs: DeviceReferences{
				Mounts:          []MountRecord{{UID: "mnt-dead", SpaceID: "spc-4", Device: "/dev/sdb1", State: MountStateRemoved}},
				ResolvedRefKeys: map[string]string{"/dev/sdb1": "8:16"},
			},
		},
		{
			name: "import record on the device",
			refs: DeviceReferences{
				Imports:         []ImportRecord{{UID: "impr-1", SpaceUID: "spc-5", Device: "8:16", Inode: 2}},
				ResolvedRefKeys: map[string]string{},
			},
			wantKind: RefKindImportRecord, wantUID: "impr-1",
		},
		{
			name: "unreadable mount reference fails closed",
			refs: DeviceReferences{
				Mounts:              []MountRecord{{UID: "mnt-2", SpaceID: "spc-6", Device: "/dev/disk/by-id/x", State: MountStatePending}},
				ResolvedRefKeys:     map[string]string{},
				UnreadableMountRefs: []string{"mnt-2"},
			},
			wantKind: RefKindMountRecord, wantUID: "mnt-2",
		},
	}
	for _, c := range cases {
		v, err := CheckDestructiveTargetVerdict(gateIn(GateFormat, exp, scan, c.refs))
		if c.wantUID == "" {
			if err != nil {
				t.Fatalf("%s: dead references must not block the gate: %v", c.name, err)
			}
			continue
		}
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("%s: err = %v, want DEVICE_REFERENCED", c.name, err)
		}
		if len(v.Hits) != 1 || v.Hits[0].Kind != c.wantKind || v.Hits[0].UID != c.wantUID {
			t.Fatalf("%s: hits = %+v, want one %s hit %s", c.name, v.Hits, c.wantKind, c.wantUID)
		}
	}
}

// CollectReferenceHits 的确定性:命中按 (Kind, UID) 排序,同输入恒同输出。
func TestCollectReferenceHitsDeterministic(t *testing.T) {
	dev := blankTank()
	dev.UUID = "data-fs"
	refs := DeviceReferences{
		Bindings: []Binding{
			{UID: "sbnd-b", SpaceUID: "spc-b", WWN: "W-16"},
			{UID: "sbnd-a", SpaceUID: "spc-a", FsUUID: "data-fs"},
		},
		Mounts: []MountRecord{
			{UID: "mnt-a", SpaceID: "spc-c", Device: "/dev/sdb1", State: MountStateApplied},
		},
		Imports: []ImportRecord{
			{UID: "impr-a", SpaceUID: "spc-d", Device: "8:16", Inode: 2},
		},
		ResolvedRefKeys: map[string]string{"/dev/sdb1": "8:16"},
	}
	hits := CollectReferenceHits(dev, []string{"8:16"}, nil, refs)
	if len(hits) != 4 {
		t.Fatalf("hits = %+v, want 4", hits)
	}
	for i := 1; i < len(hits); i++ {
		if hits[i-1].Kind+hits[i-1].UID > hits[i].Kind+hits[i].UID {
			t.Fatalf("hits not sorted: %+v", hits)
		}
	}
}

// DESTROY 动词:目标是挂载中的已绑定数据盘(IN_USE 是预期状态);
// 身份经绑定强字段重核;本空间自己的行豁免。
func TestGateDestroyPassesBoundDataDisk(t *testing.T) {
	bound := blankTank()
	bound.UUID = "pool-fs"
	bound.Fstype = "ext4"
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{bound},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})
	refs := DeviceReferences{
		ExcludeSpaceUID: "spc-mine",
		Bindings:        []Binding{{UID: "sbnd-own", SpaceUID: "spc-mine", FsUUID: "pool-fs", Path: "/mnt/tank"}},
		Mounts:          []MountRecord{{UID: "mnt-own", SpaceID: "spc-mine", Device: "/dev/sdb1", State: MountStateApplied}},
		Imports:         []ImportRecord{{UID: "impr-own", SpaceUID: "spc-mine", Device: "8:16", Inode: 2}},
		ResolvedRefKeys: map[string]string{"/dev/sdb1": "8:16"},
	}
	exp := DeviceExpectation{MajorMinor: "8:16", FSUUID: "pool-fs",
		WWN: "W-16", Serial: "S-16", SizeBytes: 1 << 40, Path: "/mnt/tank"}
	if err := CheckDestructiveTarget(gateIn(GateDestroy, exp, scan, refs)); err != nil {
		t.Fatalf("bound data disk must pass the destroy gate: %v", err)
	}
}

// DESTROY 拒绝腿:身份不符(绑定的 fs uuid 不在盘上)/系统盘/他人引用/
// 观察不完整/缺席确证——与 FORMAT 同闸。
func TestGateDestroyRefusalLegs(t *testing.T) {
	bound := blankTank()
	bound.UUID = "pool-fs"
	bound.Fstype = "ext4"
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{bound},
		[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})
	expectation := DeviceExpectation{MajorMinor: "8:16", FSUUID: "pool-fs",
		WWN: "W-16", Serial: "S-16", SizeBytes: 1 << 40, Path: "/mnt/tank"}

	t.Run("identity mismatch", func(t *testing.T) {
		// 强字段命中但批准访问位置被挪走(同一对象、位置移动 = CHANGED):
		// 销毁闸拒绝,按新基线重核后才能继续,不猜。
		elsewhere := bound
		moved := gateScan(DeviceCoverageComplete, []ObservedDevice{elsewhere},
			[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/elsewhere", Fstype: "ext4"}}, []string{"254:1"})
		err := CheckDestructiveTarget(gateIn(GateDestroy, expectation, moved,
			DeviceReferences{ExcludeSpaceUID: "spc-mine", ResolvedRefKeys: map[string]string{}}))
		if !errs.Is(err, CodeDeviceIdentityMismatch) {
			t.Fatalf("err = %v, want DEVICE_IDENTITY_MISMATCH", err)
		}
		// 同硬件身份但 fs uuid 对不上(重格式化过的盘): COMPLETE 覆盖下
		// 绑定文件系统的缺席已确证 → NOT_FOUND(闸的多候选歧义在预检的
		// 定位腿裁决,见 create_disk_test.go TestDestroyPrecheckVertical)。
		refmt := bound
		refmt.UUID = "someone-elses-fs"
		wiped := gateScan(DeviceCoverageComplete, []ObservedDevice{refmt},
			[]ObservedDeviceMount{{Device: "8:16", MountPoint: "/mnt/tank", Fstype: "ext4"}}, []string{"254:1"})
		err = CheckDestructiveTarget(gateIn(GateDestroy, expectation, wiped,
			DeviceReferences{ExcludeSpaceUID: "spc-mine", ResolvedRefKeys: map[string]string{}}))
		if !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("reformatted fs: err = %v, want NOT_FOUND (absence proven)", err)
		}
		if !hasDetailsReason(err, ReasonGateDeviceAbsent) {
			t.Fatalf("want reason %s: %v", ReasonGateDeviceAbsent, err)
		}
	})

	t.Run("system disk", func(t *testing.T) {
		sysDisk := gateObsDevice("254:1", "sda", "", "W-1", "S-1", "", 1<<40)
		partition := ObservedDevice{MajorMinor: "254:2", Name: "sda1", ParentMajorMinor: "254:1",
			DeviceType: "part", SizeBytes: 1 << 40, Fstype: "ext4", UUID: "sys-fs"}
		sysScan := gateScan(DeviceCoverageComplete, []ObservedDevice{sysDisk, partition},
			[]ObservedDeviceMount{{Device: "254:2", MountPoint: "/", Fstype: "ext4"}}, []string{})
		exp := DeviceExpectation{MajorMinor: "254:1", FSUUID: "sys-fs",
			WWN: "W-1", Serial: "S-1", SizeBytes: 1 << 40}
		err := CheckDestructiveTarget(gateIn(GateDestroy, exp, sysScan,
			DeviceReferences{ResolvedRefKeys: map[string]string{}}))
		if !errs.Is(err, CodeSystemDeviceProtected) {
			t.Fatalf("err = %v, want SYSTEM_DEVICE_PROTECTED", err)
		}
	})

	t.Run("foreign references", func(t *testing.T) {
		v, err := CheckDestructiveTargetVerdict(gateIn(GateDestroy, expectation, scan,
			DeviceReferences{
				ExcludeSpaceUID: "spc-mine",
				Foreign:         []ReferenceHit{{Kind: RefKindForeign, UID: "folder-9"}},
				ResolvedRefKeys: map[string]string{},
			}))
		if !errs.Is(err, CodeDeviceReferenced) {
			t.Fatalf("err = %v, want DEVICE_REFERENCED", err)
		}
		if len(v.Hits) != 1 || v.Hits[0].Kind != RefKindForeign || v.Hits[0].UID != "folder-9" {
			t.Fatalf("hits = %+v, want the foreign hit verbatim", v.Hits)
		}
		if !hasDetailsReason(err, ReasonGateForeignReferences) {
			t.Fatalf("want reason %s: %v", ReasonGateForeignReferences, err)
		}
	})

	t.Run("incomplete observation", func(t *testing.T) {
		partial := gateScan(DeviceCoveragePartial, []ObservedDevice{bound}, nil, nil)
		err := CheckDestructiveTarget(gateIn(GateDestroy, expectation, partial,
			DeviceReferences{ExcludeSpaceUID: "spc-mine", ResolvedRefKeys: map[string]string{}}))
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("err = %v, want OBSERVATION_STALE", err)
		}
	})

	t.Run("device absent from complete scan", func(t *testing.T) {
		empty := gateScan(DeviceCoverageComplete, nil, nil, nil)
		err := CheckDestructiveTarget(gateIn(GateDestroy, expectation, empty,
			DeviceReferences{ExcludeSpaceUID: "spc-mine", ResolvedRefKeys: map[string]string{}}))
		if !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("err = %v, want NOT_FOUND (absence proven under complete coverage)", err)
		}
		if !hasDetailsReason(err, ReasonGateDeviceAbsent) {
			t.Fatalf("want reason %s: %v", ReasonGateDeviceAbsent, err)
		}
	})
}

// 词形闸:动词封闭词表、major:minor 形态。
func TestGateInputValidation(t *testing.T) {
	scan := gateScan(DeviceCoverageComplete, []ObservedDevice{blankTank()}, nil, []string{"254:1"})
	if err := CheckDestructiveTarget(gateIn("SCRUB", formatExpectation(), scan, emptyRefs())); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown verb: err = %v, want SCHEMA_INVALID", err)
	}
	bad := formatExpectation()
	bad.MajorMinor = "sdb"
	if err := CheckDestructiveTarget(gateIn(GateFormat, bad, scan, emptyRefs())); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non maj:min target: err = %v, want SCHEMA_INVALID", err)
	}
}

// --- 钉测断言助手 ---

// hasDetailsReason 报告 typed 错误的 details 是否携带 reason token:
// details["reason"] 直配,或 details["reasons"](判定 reasons 的定宽串)
// 的逗号 token 含它。
func hasDetailsReason(err error, reason string) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	if e.Details["reason"] == reason {
		return true
	}
	for _, tok := range strings.Split(e.Details["reasons"], ",") {
		if tok == reason {
			return true
		}
	}
	return false
}

// 在途迁移行进入引用腿(naslo-pn43):三类命中——被销毁空间自己的在途
// 行(绑定腿被 ExcludeSpaceUID 豁免,迁移行不豁免)、迁移目标踩在目标
// 闭包上、其空间绑定已命中目标的其他空间在途行;无关空间的在途行不
// 命中。
func TestGateDestroyBlocksOpenMigrationRows(t *testing.T) {
	dev := blankTank()
	dev.UUID = "data-fs"
	dev.MajorMinor = "8:16"

	// ① 被销毁空间自己的在途行:排除豁免不适用于迁移行。
	refsOwn := DeviceReferences{
		ExcludeSpaceUID: "spc-x",
		OpenMigrations: []SpaceMigration{
			{UID: "smig-own", SpaceUID: "spc-x", Phase: "COPY", Outcome: "RUNNING", TargetMajorMinor: "8:48"},
		},
	}
	hits := CollectReferenceHits(dev, nil, nil, refsOwn)
	if len(hits) != 1 || hits[0].Kind != RefKindMigrationRow || hits[0].UID != "smig-own" {
		t.Fatalf("own-space open migration hits = %+v, want exactly MIGRATION_ROW smig-own", hits)
	}

	// ② 迁移目标正踩在目标盘(闭包键命中);源空间与目标无关。
	refsTarget := DeviceReferences{
		OpenMigrations: []SpaceMigration{
			{UID: "smig-tgt", SpaceUID: "spc-other", Phase: "PREPARE", Outcome: "RUNNING", TargetMajorMinor: "8:16"},
		},
	}
	hits = CollectReferenceHits(dev, []string{"8:16"}, nil, refsTarget)
	if len(hits) != 1 || hits[0].UID != "smig-tgt" {
		t.Fatalf("target-closure migration hits = %+v, want smig-tgt", hits)
	}

	// ③ 其他空间的在途行,其空间绑定命中目标盘(源基座被销毁)。
	refsBound := DeviceReferences{
		Bindings: []Binding{{UID: "sbnd-o", SpaceUID: "spc-o", FsUUID: "data-fs"}},
		OpenMigrations: []SpaceMigration{
			{UID: "smig-b", SpaceUID: "spc-o", Phase: "VERIFY", Outcome: "UNCERTAIN", TargetMajorMinor: "8:48"},
		},
	}
	hits = CollectReferenceHits(dev, nil, nil, refsBound)
	if len(hits) != 2 {
		t.Fatalf("bound-space migration hits = %+v, want binding + migration row", hits)
	}
	var sawBinding, sawMigration bool
	for _, h := range hits {
		sawBinding = sawBinding || h.Kind == RefKindSpaceBinding
		sawMigration = sawMigration || h.Kind == RefKindMigrationRow
	}
	if !sawBinding || !sawMigration {
		t.Fatalf("hits = %+v, want both SPACE_BINDING and MIGRATION_ROW", hits)
	}

	// ④ 无关空间的在途行(绑定不在目标、迁移目标不在闭包):零命中。
	refsUnrelated := DeviceReferences{
		Bindings: []Binding{{UID: "sbnd-z", SpaceUID: "spc-z", FsUUID: "elsewhere-fs"}},
		OpenMigrations: []SpaceMigration{
			{UID: "smig-u", SpaceUID: "spc-u", Phase: "COPY", Outcome: "RUNNING", TargetMajorMinor: "8:240"},
		},
	}
	if hits := CollectReferenceHits(dev, nil, nil, refsUnrelated); len(hits) != 0 {
		t.Fatalf("unrelated migration hits = %+v, want none", hits)
	}
}

// TestCollectReferenceHitsNestedSpaceBinding — naslo-qj995 钉测:目录登记
// 的嵌套空间(绑定身份 dir:<dev>:<ino>,与承载磁盘强字段无交集)按路径
// 寄生在目标空间树内时,销毁引用腿必须命中——修前该形状零命中,物理
// 擦除后嵌套空间数据随宿主文件系统一并失效而销毁确认面无预告。
func TestCollectReferenceHitsNestedSpaceBinding(t *testing.T) {
	dev := blankTank()
	dev.UUID = "host-fs"
	refs := DeviceReferences{
		ExcludeSpaceUID: "spc-host",
		Bindings: []Binding{
			// 被销毁空间自己的绑定(挂载根 = 锚)。
			{UID: "sbnd-host", SpaceUID: "spc-host", FsUUID: "host-fs", Path: "/srv/spaces/host"},
			// 嵌套目录空间:绑定路径严格位于锚内,强字段(dir: 身份)与
			// 目标无交集——路径寄生腿是唯一能看见它的地方。
			{UID: "sbnd-nested", SpaceUID: "spc-nested", FsUUID: "dir:8:16:991", Path: "/srv/spaces/host/sub"},
			// 同长兄弟/前缀巧合/外部路径不命中。
			{UID: "sbnd-sibling", SpaceUID: "spc-sibling", FsUUID: "dir:8:16:992", Path: "/srv/spaces/host-other"},
			{UID: "sbnd-outside", SpaceUID: "spc-outside", FsUUID: "dir:8:16:993", Path: "/etc"},
		},
		ResolvedRefKeys: map[string]string{},
		// 装载面解析结果(naslo-ukf44 腿③:祖先关系按解析后真实路径裁决
		// ——闸保持零 IO 纯判定;测试世界绑定路径可解析,逐字映射自身)。
		ResolvedBindingPaths: map[string]string{
			"spc-host":    "/srv/spaces/host",
			"spc-nested":  "/srv/spaces/host/sub",
			"spc-sibling": "/srv/spaces/host-other",
			"spc-outside": "/etc",
			// 相等腿的对照绑定(字面=锚字面,真实=锚真实):相等不算嵌套。
			"spc-other": "/srv/spaces/host",
		},
	}
	hits := CollectReferenceHits(dev, nil, nil, refs)
	var nested int
	for _, h := range hits {
		if h.Kind == RefKindNestedSpaceBinding && h.UID == "sbnd-nested" {
			nested++
		}
	}
	if nested != 1 {
		t.Fatalf("nested binding hit = %d, want exactly 1 (hits: %+v)", nested, hits)
	}
	for _, h := range hits {
		if h.UID == "sbnd-sibling" || h.UID == "sbnd-outside" {
			t.Fatalf("non-nested binding produced a hit: %+v", h)
		}
	}
	// 豁免缺席(FORMAT 形态)时无锚可依,本腿不活跃——嵌套空间仍由
	// 强字段腿独立判定。
	noExclude := refs
	noExclude.ExcludeSpaceUID = ""
	hits = CollectReferenceHits(dev, nil, nil, noExclude)
	for _, h := range hits {
		if h.Kind == RefKindNestedSpaceBinding {
			t.Fatalf("path leg must stay inert without an excluded anchor space: %+v", h)
		}
	}
	// 相等不算:同路径绑定不是嵌套(词面相等即同位置,由豁免/强字段管)。
	equal := refs
	equal.Bindings = []Binding{
		{UID: "sbnd-host", SpaceUID: "spc-host", FsUUID: "host-fs", Path: "/srv/spaces/host"},
		{UID: "sbnd-equal", SpaceUID: "spc-other", FsUUID: "dir:8:16:994", Path: "/srv/spaces/host"},
	}
	hits = CollectReferenceHits(dev, nil, nil, equal)
	for _, h := range hits {
		if h.Kind == RefKindNestedSpaceBinding {
			t.Fatalf("equal path must not count as nested: %+v", h)
		}
	}
}
