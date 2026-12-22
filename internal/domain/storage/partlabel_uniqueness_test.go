package storage

// partlabel_uniqueness_test.go — naslo-0cbx 验收钉测(先红后修,红输出
// 逐字存档于 issue):GPT 初始化的 PARTLABEL 曾是固定族常量 naslo-p1,
// 跨盘碰撞——第二块盘 init 的破坏性效应全部落地后,登记腿才发现
// by-partlabel/naslo-p1 解析到第一块盘的分区(DEVICE_REF_POINTS_ELSEWHERE,
// 盘已清空、零台账);两个分区同 label 后 udev by-partlabel 符号链接跨
// 重启可翻转。
//
// 修复裁决:分区名按链现铸唯一词形(naslo-<16hex>),产品路径结构性
// 排除「两个同 label 分区」的存在。
//
//	① 两盘连续 init+register 全链:两链登记全部成功、稳定引用互异——
//	   现状两链同词形,第二链效应落地后被拒(零台账)。
//	② 分区名互异 = 重复 label 场景被结构性排除(解析稳定性钉测:同名
//	   label 从此不可能由产品路径产生)。

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/sqlite"
)

// fakeHostPartlabels 模拟宿主 by-partlabel 词形 → 分区内核身份:label 在
// mkpart 效应落地时登记(效应落地 = udev 词形出现);first-wins——同一
// 词形已被另一分区占用时,解析继续指向第一个(udev 符号链接的既有指派
// 事实,正是 0cbx 缺陷链的放大器)。查无此词形 = fs.ErrNotExist。
type fakeHostPartlabels struct {
	mu    sync.Mutex
	byRef map[string]string
}

func newFakeHostPartlabels() *fakeHostPartlabels {
	return &fakeHostPartlabels{byRef: map[string]string{}}
}

func (h *fakeHostPartlabels) learn(ref, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, held := h.byRef[ref]; !held {
		h.byRef[ref] = key
	}
}

func (h *fakeHostPartlabels) resolve(ref string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if key, ok := h.byRef[ref]; ok {
		return key, nil
	}
	return "", fs.ErrNotExist
}

// partlabelLearningEffect 包装分区表效应替身:mkpart 效应落地即向宿主
// 模型登记本链分区名 → 分区身份(前修复世界:请求不带分区名,词形是
// 固定族常量 naslo-p1——这正是缺陷本体)。
type partlabelLearningEffect struct {
	inner *fakePartitionEffect
	host  *fakeHostPartlabels
}

func (f *partlabelLearningEffect) MakeLabel(ctx context.Context, req MakeLabelRequest) (PartitionLabelReceipt, error) {
	return f.inner.MakeLabel(ctx, req)
}

func (f *partlabelLearningEffect) MakePart(ctx context.Context, req MakePartRequest) (PartitionReceipt, error) {
	rec, err := f.inner.MakePart(ctx, req)
	if err == nil {
		// 效应落地 = 本链分区名的 udev 词形出现:登记 分区名 → 分区身份。
		f.host.learn(GPTStableDeviceRef(req.PartitionName), rec.MajorMinor)
	}
	return rec, err
}

// diskSecond 是第二块盘(8:32)的观察样板:wwn/serial 互异于 blankTank。
func diskSecond() ObservedDevice {
	return gateObsDevice("8:32", "sdc", "", "W-32", "S-32", "", 1<<40)
}

// secondDiskScans 是第二块盘初始化链的观察世代:空白 → 建分区后 → 格式
// 化后(判定行事实面提升携带 ext4)。
func secondDiskScans() []*CommittedScan {
	return []*CommittedScan{
		gateScan(DeviceCoverageComplete, []ObservedDevice{diskSecond()}, nil, []string{"254:1"}),
		gateScan(DeviceCoverageComplete, []ObservedDevice{diskSecond()}, nil, []string{"254:1"}),
		gateScan(DeviceCoverageComplete, []ObservedDevice{
			gateObsDevice("8:32", "sdc", "", "W-32", "S-32", "ext4", 1<<40),
		}, nil, []string{"254:1"}),
	}
}

// newSecondDiskInit 手工装配第二块盘的初始化链(8:32,分区 8:33):与
// newTestInit 同一替身族,证据/挂载表/解析按第二块盘参数化;引用解析的
// by-partlabel 腿交给宿主模型(词形 → 创建它的分区)。
func newSecondDiskInit(t *testing.T, db *sqlite.DB, host *fakeHostPartlabels, mountPoint string, gate ...*CreateSerialGate) (*DiskInitializer, *partlabelLearningEffect) {
	t.Helper()
	partReceipt := PartitionReceipt{
		DeviceRef: "/dev/disk/by-id/wwn-W-32", NodePath: "/dev/sdc1", Number: 1,
		Label: "gpt", MajorMinor: "8:33", SizeBytes: (1 << 40) - 1024*1024,
	}
	formatReceipt := FormatReceipt{DeviceRef: "/dev/sdc1", FSType: "ext4", FSUUID: "part-fs-uuid-2"}
	part := &partlabelLearningEffect{
		inner: &fakePartitionEffect{receipt: partReceipt},
		host:  host,
	}
	format := &fakePartitionFormat{receipt: formatReceipt}
	src := &fakeScanSource{scans: secondDiskScans()}
	stale := &fakeInvalidator{}
	caller := &recordingCaller{result: `{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-init2.bak","changed":true}`}
	opts := MountApplyOptions{
		FSTabPath:          "/etc/fstab",
		Reader:             fakeMountReader{content: tankMountTable(mountPoint) + "25 1 8:33 / " + mountPoint + " rw - ext4 /dev/sdc1 rw\n"},
		SpacesMountRoot:    filepath.Dir(mountPoint),
		MountpointOwnerUID: &testMountpointOwnerUID,
		MountpointOwnerGID: &testMountpointOwnerGID,
		LstatDevice: func(p string) (os.FileInfo, error) {
			switch {
			case p == "/dev/disk/by-id/wwn-W-32":
				return fakeBlock("wwn-W-32", 8, 32), nil
			case strings.HasPrefix(p, gptStableRefPrefix):
				return fakeBlock("partlabel", 8, 33), nil
			}
			return nil, fs.ErrNotExist
		},
		StatTarget: os.Stat,
		ReadFstab:  fakeFstabReader(testFstab),
		Caller:     caller,
		Stale:      stale,
	}
	resolver := funcResolver{func(ref string) (string, error) {
		switch ref {
		case "/dev/disk/by-id/wwn-W-32":
			return "8:32", nil
		}
		if strings.HasPrefix(ref, gptStableRefPrefix) {
			return host.resolve(ref)
		}
		return "", fs.ErrNotExist
	}}
	init, err := NewDiskInitializer(db, src, part, format, resolver, stale, opts, noNestedMounts, gate...)
	if err != nil {
		t.Fatalf("new second disk initializer: %v", err)
	}
	return init, part
}

// ① 域钉测:两块盘连续 init+register 全链(同一宿主、同一台账)——两链
// 登记全部成功、稳定引用互异。现状固定词形:第二链 mkpart/格式化效应落
// 地后,登记腿发现 by-partlabel/naslo-p1 解析到第一块盘分区,typed 拒绝
// ——盘已清空、台账零行,正是 0cbx 缺陷链。
func TestDiskInitTwoDisksRegisterSequentially(t *testing.T) {
	db := mustOpenDB(t)
	root := t.TempDir()
	host := newFakeHostPartlabels()

	// 第一块盘:8:16 → 分区 8:17(newTestInitOnDB 的样板世界;解析腿的
	// by-partlabel 部分换宿主模型)。
	mountPoint1 := filepath.Join(root, "tank-a")
	if err := os.MkdirAll(mountPoint1, 0o755); err != nil {
		t.Fatal(err)
	}
	partReceipt, _ := initReceipts()
	formatReceipt := FormatReceipt{DeviceRef: "/dev/sdb1", FSType: "ext4", FSUUID: "part-fs-uuid"}
	part1 := &partlabelLearningEffect{
		inner: &fakePartitionEffect{receipt: partReceipt},
		host:  host,
	}
	init1, err := NewDiskInitializer(db, &fakeScanSource{scans: initScans()}, part1,
		&fakePartitionFormat{receipt: formatReceipt},
		funcResolver{func(ref string) (string, error) {
			if ref == testDeviceRef {
				return "8:16", nil
			}
			if strings.HasPrefix(ref, gptStableRefPrefix) {
				return host.resolve(ref)
			}
			return "", fs.ErrNotExist
		}},
		&fakeInvalidator{},
		MountApplyOptions{
			FSTabPath:          "/etc/fstab",
			Reader:             fakeMountReader{content: tankMountTable(mountPoint1) + "24 1 8:17 / " + mountPoint1 + " rw - ext4 /dev/sdb1 rw\n"},
			SpacesMountRoot:    filepath.Dir(mountPoint1),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			LstatDevice: func(p string) (os.FileInfo, error) {
				switch {
				case p == testDeviceRef:
					return fakeBlock("wwn-W-16", 8, 16), nil
				case strings.HasPrefix(p, gptStableRefPrefix):
					return fakeBlock("partlabel", 8, 17), nil
				}
				return nil, fs.ErrNotExist
			},
			StatTarget: os.Stat,
			ReadFstab:  fakeFstabReader(testFstab),
			Caller:     &recordingCaller{result: `{"path":"/etc/fstab","backupPath":"/etc/fstab.naslo-init1.bak","changed":true}`},
			Stale:      &fakeInvalidator{},
		}, noNestedMounts)
	if err != nil {
		t.Fatalf("new first disk initializer: %v", err)
	}
	req1 := initReq()
	req1.RegisterSpace = true
	req1.Name = "tank-a"
	req1.MountPoint = mountPoint1
	out1, err := init1.Init(context.Background(), req1)
	if err != nil {
		t.Fatalf("first init+register: %v", err)
	}
	if out1.Space == nil || out1.StableDeviceRef == "" {
		t.Fatalf("first chain did not register: space=%v ref=%q", out1.Space, out1.StableDeviceRef)
	}

	// 第二块盘:8:32 → 分区 8:33。第一块盘的分区(及其词形)仍在宿主上
	// ——这正是真实主机的世界。
	mountPoint2 := filepath.Join(root, "tank-b")
	if err := os.MkdirAll(mountPoint2, 0o755); err != nil {
		t.Fatal(err)
	}
	init2, part2 := newSecondDiskInit(t, db, host, mountPoint2)
	req2 := InitDiskRequest{
		DeviceMajorMinor: "8:32", DeviceRef: "/dev/disk/by-id/wwn-W-32",
		ExpectedWWN: "W-32", ExpectedSerial: "S-32", ExpectedSizeBytes: 1 << 40,
		Table: TableGPT, FSType: "ext4",
		RegisterSpace: true, Name: "tank-b", MountPoint: mountPoint2,
		Confirm: true,
	}
	out2, err := init2.Init(context.Background(), req2)
	if err != nil {
		t.Fatalf("second init+register = %v, want success: the second disk must not be wiped and then refused on a colliding stable reference (mkpart calls landed: %d)",
			err, len(part2.inner.partCalls))
	}
	if out2.Space == nil || out2.StableDeviceRef == "" {
		t.Fatalf("second chain did not register: space=%v ref=%q", out2.Space, out2.StableDeviceRef)
	}
	// ② 解析稳定性钉:两链分区名互异——重复 label 场景被产品路径结构性
	// 排除,udev by-partlabel 符号链接不再依赖枚举序。
	if out1.StableDeviceRef == out2.StableDeviceRef {
		t.Fatalf("both initializations registered the same stable reference %q: a duplicate PARTLABEL is exactly the cross-boot flip hazard", out1.StableDeviceRef)
	}
	spaces, listErr := ListSpaces(context.Background(), db)
	if listErr != nil || len(spaces) != 2 {
		t.Fatalf("spaces = %+v err=%v, want both registrations in the ledger", spaces, listErr)
	}
}
