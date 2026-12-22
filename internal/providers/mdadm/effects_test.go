package mdadm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// fakeDirEntry 是 devNodes 缝的注入替身(os.DirEntry 最小实现)。
type fakeDirEntry struct{ name string }

func (f fakeDirEntry) Name() string               { return f.name }
func (f fakeDirEntry) IsDir() bool                { return false }
func (f fakeDirEntry) Type() fs.FileMode          { return 0 }
func (f fakeDirEntry) Info() (fs.FileInfo, error) { return nil, errors.New("not implemented") }

// effectFixture 是效应面的注入替身集:mdstat golden、/dev 节点、成员
// 解析表与命令结局表。
type effectFixture struct {
	t           *testing.T
	mdstatRaw   string
	devNames    []string
	resolve     map[string]string  // ref → major:minor
	outcomes    map[string]outcome // class → 结局(退出码/输出/错误)
	detailQueue []outcome          // 多次 --detail 读回的逐次结局
	calls       map[string]int
	detailCalls []string
}

type outcome struct {
	exit   int
	stdout string
	stderr string
	err    error
}

func (f *effectFixture) runner(_ context.Context, class string, _ []string) (executil.Result, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[class]++
	o, ok := f.outcomes[class]
	if !ok {
		f.t.Fatalf("unexpected command class %q", class)
	}
	if class == ClassDetailRead {
		if len(f.detailQueue) > 0 {
			o, f.detailQueue = f.detailQueue[0], f.detailQueue[1:]
		}
		f.detailCalls = append(f.detailCalls, o.stdout)
	}
	if o.err != nil {
		return executil.Result{}, o.err
	}
	return executil.Result{ExitCode: o.exit, Stdout: []byte(o.stdout), Stderr: []byte(o.stderr)}, nil
}

func (f *effectFixture) effects() *Effects {
	return &Effects{
		run:    f.runner,
		mdstat: ReaderFunc(func(context.Context) (string, error) { return f.mdstatRaw, nil }),
		devNodes: func() ([]os.DirEntry, error) {
			out := make([]os.DirEntry, 0, len(f.devNames))
			for _, n := range f.devNames {
				out = append(out, fakeDirEntry{name: n})
			}
			return out, nil
		},
		resolveMember: func(ref string) (string, error) {
			mm, ok := f.resolve[ref]
			if !ok {
				return "", fs.ErrNotExist
			}
			return mm, nil
		},
	}
}

const (
	refA = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"
	refB = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2"
	refC = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK3"
)

// detailRaid1Golden 是 2026-10-06 容器实建 raid1 的 --detail 逐字样本
// (testdata 同文);成员表 major:minor 7:0/7:1 与 fixture 解析表对齐。
const detailRaid1Golden = `/dev/md0:
           Version : 1.2
     Creation Time : Mon Oct  6 07:31:22 2026
        Raid Level : raid1
        Array Size : 523264 (511.00 MiB 535.82 MB)
     Used Dev Size : 523264 (511.00 MiB 535.82 MB)
      Raid Devices : 2
     Total Devices : 2
       Persistence : Superblock is persistent

     Intent Bitmap : Internal

       Name : any:0  (local to host any)
       UUID : 4da886f9:7b153b10:161612e9:d8c0f6eb
             Events : 17

    Number   Major   Minor   RaidDevice State
       0       7       0        0      active sync   /dev/loop0
       1       7       1        1      active sync   /dev/loop1
`

func newCreateFixture(t *testing.T) *effectFixture {
	t.Helper()
	return &effectFixture{
		t:         t,
		mdstatRaw: "",
		devNames:  []string{"null", "sda"},
		resolve:   map[string]string{refA: "7:0", refB: "7:1", refC: "7:2"},
		outcomes: map[string]outcome{
			ClassCreate:     {exit: 0, stdout: "mdadm: array /dev/md0 started.\n"},
			ClassDetailRead: {exit: 0, stdout: detailRaid1Golden},
		},
		calls: map[string]int{},
	}
}

func reqRaid1() storage.RedundantEffectRequest {
	return storage.RedundantEffectRequest{
		Layout:  storage.LayoutMDADMRAID1,
		Members: []string{refA, refB},
	}
}

func TestCreateRedundantVertical(t *testing.T) {
	f := newCreateFixture(t)
	receipt, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.Backend != storage.BackendMDADM || receipt.Layout != storage.LayoutMDADMRAID1 {
		t.Fatalf("receipt identity = %s/%s", receipt.Backend, receipt.Layout)
	}
	if receipt.BackendIdentity != "4da886f9:7b153b10:161612e9:d8c0f6eb" {
		t.Fatalf("BackendIdentity = %q (ARRAY UUID from the detail read-back)", receipt.BackendIdentity)
	}
	if receipt.DeviceRef != "/dev/md0" {
		t.Fatalf("DeviceRef = %q (lowest free md node: mdstat empty, /dev has no md node)", receipt.DeviceRef)
	}
	if len(receipt.Members) != 2 || receipt.Members[0] != refA || receipt.Members[1] != refB {
		t.Fatalf("Members = %v", receipt.Members)
	}
	if len(f.detailCalls) != 1 {
		t.Fatalf("detail read-back ran %d times, want exactly 1 (write-then-observe)", len(f.detailCalls))
	}
}

func TestCreateRedundantPicksNextFreeNode(t *testing.T) {
	f := newCreateFixture(t)
	// mdstat 携带 md1(healthy golden),/dev 既有 md0 节点 → 选点 = md2。
	f.mdstatRaw = golden(t, "mdstat-raid1-healthy.txt")
	f.devNames = append(f.devNames, "md0")
	f.outcomes[ClassCreate] = outcome{exit: 0, stdout: "mdadm: array /dev/md2 started.\n"}
	receipt, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.DeviceRef != "/dev/md2" {
		t.Fatalf("DeviceRef = %q, want /dev/md2 (mdstat md1 + /dev/md0 both occupied)", receipt.DeviceRef)
	}
}

func TestCreateRedundantRaid0Receipt(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassCreate] = outcome{exit: 0, stdout: "mdadm: array /dev/md0 started.\n"}
	detail := strings.Replace(detailRaid1Golden, "Raid Level : raid1", "Raid Level : raid0", 1)
	detail = strings.Replace(detail, "Intent Bitmap : Internal\n\n", "", 1)
	detail = strings.Replace(detail, "UUID : 4da886f9:7b153b10:161612e9:d8c0f6eb",
		"UUID : 9d1b6eb2:6021191e:8e1d0f65:38a2a1c7", 1)
	detail = strings.Replace(detail, "Chunk Size : 512K\n", "", 1)
	detail = strings.Replace(detail, "       Persistence : Superblock is persistent\n",
		"       Persistence : Superblock is persistent\n\n         Chunk Size : 512K\n", 1)
	f.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: detail}
	req := storage.RedundantEffectRequest{
		Layout:  storage.LayoutMDADMRAID0,
		Members: []string{refA, refB},
	}
	receipt, err := f.effects().CreateRedundant(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateRedundant raid0: %v", err)
	}
	if receipt.BackendIdentity != "9d1b6eb2:6021191e:8e1d0f65:38a2a1c7" {
		t.Fatalf("raid0 receipt identity = %q", receipt.BackendIdentity)
	}
}

func TestCreateRedundantDeterministicRefusalIsBlocked(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassCreate] = outcome{exit: 2, stderr: "mdadm: cannot open /dev/disk/by-id/a: No such file or directory\n"}
	_, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("err = %v, want typed DEPENDENCY_BLOCKED (mdadm 的确定性拒绝)", err)
	}
	if !strings.Contains(err.Error(), "cannot open /dev/disk/by-id/a") {
		t.Fatalf("typed refusal lost the verbatim stderr first line: %v", err)
	}
}

func TestCreateRedundantReadbackUnprovenIsUncertain(t *testing.T) {
	// 效应 exit 0 而 --detail 读回失败 = 结果不明(绝不折成失败/成功)。
	f := newCreateFixture(t)
	f.outcomes[ClassDetailRead] = outcome{exit: 1, stderr: "mdadm: cannot open /dev/md0: No such file or directory\n"}
	_, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("err = %v, want typed OPERATION_UNCERTAIN", err)
	}
}

func TestCreateRedundantMemberCoverageAudit(t *testing.T) {
	// 读回成员表缺一个请求成员 = 收据不认账(成员盘身份钉扎的效应侧半)。
	f := newCreateFixture(t)
	short := strings.Replace(detailRaid1Golden,
		"       1       7       1        1      active sync   /dev/loop1\n", "", 1)
	f.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: short}
	_, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("err = %v, want typed OPERATION_UNCERTAIN (partial aggregate)", err)
	}
}

func TestCreateRedundantKillPropagatesTypedUncertain(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassCreate] = outcome{err: errs.E(executil.CodeUncertain,
		"executil: class mdadm.create.array killed: context deadline exceeded")}
	_, err := f.effects().CreateRedundant(context.Background(), reqRaid1())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != executil.CodeUncertain {
		t.Fatalf("err = %v, want EXEC_UNCERTAIN propagated verbatim", err)
	}
}

func TestCreateRedundantLayoutWordGate(t *testing.T) {
	f := newCreateFixture(t)
	_, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{refA, refB},
	})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("err = %v, want typed SCHEMA_INVALID (词表外布局)", err)
	}
}

func TestAssembleVertical(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassAssemble] = outcome{exit: 0, stdout: "mdadm: /dev/md0 has been started with 2 drives.\n"}
	receipt, err := f.effects().Assemble(context.Background(), []string{refA, refB})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if receipt.BackendIdentity != "4da886f9:7b153b10:161612e9:d8c0f6eb" || receipt.DeviceRef != "/dev/md0" {
		t.Fatalf("assemble receipt = %+v", receipt)
	}
}

func TestMemberVerbsReadBack(t *testing.T) {
	// --add:读回成员表出现该成员;--fail:读回 faulty 行;--remove:读回缺席。
	f := newCreateFixture(t)
	f.outcomes[ClassMemberAdd] = outcome{exit: 0, stdout: "mdadm: added /dev/disk/by-id/NASDISK2\n"}
	if err := f.effects().AddMember(context.Background(), "/dev/md0", refB); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	f2 := newCreateFixture(t)
	faulty := strings.Replace(detailRaid1Golden,
		"       1       7       1        1      active sync   /dev/loop1",
		"       1       7       1        -      faulty spare   /dev/loop1", 1)
	f2.outcomes[ClassMemberFail] = outcome{exit: 0, stdout: "mdadm: set /dev/disk/by-id/NASDISK2 faulty in /dev/md0\n"}
	f2.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: faulty}
	if err := f2.effects().FailMember(context.Background(), "/dev/md0", refB); err != nil {
		t.Fatalf("FailMember: %v", err)
	}

	f3 := newCreateFixture(t)
	f3.outcomes[ClassMemberRemove] = outcome{exit: 0, stdout: "mdadm: removed\n"}
	removed := strings.Replace(detailRaid1Golden,
		"       1       7       1        1      active sync   /dev/loop1\n", "", 1)
	f3.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: removed}
	if err := f3.effects().RemoveMember(context.Background(), "/dev/md0", refB); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}

	// remove 后成员仍在表 = 停止未证明,UNCERTAIN。
	f4 := newCreateFixture(t)
	f4.outcomes[ClassMemberRemove] = outcome{exit: 0, stdout: "mdadm: removed\n"}
	if err := f4.effects().RemoveMember(context.Background(), "/dev/md0", refB); err == nil {
		t.Fatal("RemoveMember settled although the member row is still present")
	}
}

// 三态诚实(naslo-kn5w):成员动词的效应前身份解析失败(命令零 spawn)
// 是确定性证据缺失,不得谎报 OPERATION_UNCERTAIN——那是「效应已发出而
// 读回不认账,先观察再重试」的语义,会把操作员从可安全直发的重试导向
// 无谓的先观察。三个动词同钉:typed OBSERVATION_STALE(与 AddSpare 写
// 前身份读不到同词形)、非 CodeOperationUncertain、runner 零调用。
func TestMemberVerbsUnresolvableMemberRefusesBeforeEffect(t *testing.T) {
	// refGhost 不在解析表:resolveMember → fs.ErrNotExist,效应从未发出。
	const refGhost = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_GHOST"
	verbs := []struct {
		name string
		run  func(e *Effects) error
	}{
		{"add", func(e *Effects) error {
			return e.AddMember(context.Background(), "/dev/md0", refGhost)
		}},
		{"fail", func(e *Effects) error {
			return e.FailMember(context.Background(), "/dev/md0", refGhost)
		}},
		{"remove", func(e *Effects) error {
			return e.RemoveMember(context.Background(), "/dev/md0", refGhost)
		}},
	}
	for _, v := range verbs {
		t.Run(v.name, func(t *testing.T) {
			f := newCreateFixture(t)
			err := v.run(f.effects())
			var typed *errs.Error
			if !errors.As(err, &typed) {
				t.Fatalf("%s err = %v, want typed", v.name, err)
			}
			if typed.Code != errs.CodeObservationStale {
				t.Fatalf("%s err = %v, want typed OBSERVATION_STALE", v.name, err)
			}
			if errs.Is(err, errs.CodeOperationUncertain) {
				t.Fatalf("%s err = %v, must not claim OPERATION_UNCERTAIN before any effect is issued", v.name, err)
			}
			ran := 0
			for _, n := range f.calls {
				ran += n
			}
			if ran != 0 {
				t.Fatalf("%s ran %d commands, want zero (the refusal precedes any spawn)", v.name, ran)
			}
		})
	}
}

// detailSpareBefore extends the observed healthy raid1 golden with the
// mandatory count fields. The guarded VM scenario verifies the resulting
// idle-spare row shape against the installed mdadm binary.
func detailSpareBefore() string {
	base := strings.Replace(detailRaid1Golden, "      Raid Devices : 2\n",
		"      Raid Devices : 2\n       Active Devices : 2\n      Working Devices : 2\n       Failed Devices : 0\n       Spare Devices : 0\n", 1)
	return strings.Replace(base, "     Persistence : Superblock is persistent\n",
		"             State : clean\n     Persistence : Superblock is persistent\n", 1)
}

func detailSpareAfter() string {
	got := detailSpareBefore()
	got = strings.Replace(got, "     Total Devices : 2\n", "     Total Devices : 3\n", 1)
	got = strings.Replace(got, "      Working Devices : 2\n", "      Working Devices : 3\n", 1)
	got = strings.Replace(got, "       Spare Devices : 0\n", "       Spare Devices : 1\n", 1)
	return got + "       2       7       2        -      spare   /dev/loop2\n"
}

func TestAddSpareVerticalReadback(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassMemberAdd] = outcome{exit: 0, stdout: "mdadm: added /dev/disk/by-id/NASDISK3\n"}
	f.detailQueue = []outcome{
		{exit: 0, stdout: detailSpareBefore()},
		{exit: 0, stdout: detailSpareAfter()},
	}
	if err := f.effects().AddSpare(context.Background(), "/dev/md0", refC); err != nil {
		var typed *errs.Error
		if errors.As(err, &typed) {
			t.Fatalf("AddSpare: %v details=%v", err, typed.Details)
		}
		t.Fatalf("AddSpare: %v", err)
	}
	if f.calls[ClassMemberAdd] != 1 {
		t.Fatalf("--add ran %d times, want exactly once", f.calls[ClassMemberAdd])
	}
	if len(f.detailCalls) != 2 {
		t.Fatalf("--detail ran %d times, want preflight and write-back read", len(f.detailCalls))
	}
}

func TestAddSpareRefusesUnsafeOrIncompletePreflight(t *testing.T) {
	cases := []struct {
		name   string
		detail string
		want   errs.Code
	}{
		{
			name: "degraded array",
			detail: strings.NewReplacer(
				"     Total Devices : 2", "     Total Devices : 1",
				"       Active Devices : 2", "       Active Devices : 1",
				"      Working Devices : 2", "      Working Devices : 1",
			).Replace(detailSpareBefore()),
			want: errs.CodeDependencyBlocked,
		},
		{
			name:   "resyncing array",
			detail: strings.Replace(detailSpareBefore(), "State : clean", "State : clean, resyncing", 1),
			want:   errs.CodeDependencyBlocked,
		},
		{
			name:   "missing spare count",
			detail: strings.Replace(detailSpareBefore(), "       Spare Devices : 0\n", "", 1),
			want:   errs.CodeObservationStale,
		},
		{
			name:   "raid0 cannot use a spare action",
			detail: strings.Replace(detailSpareBefore(), "Raid Level : raid1", "Raid Level : raid0", 1),
			want:   errs.CodeUnsupported,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCreateFixture(t)
			f.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: tc.detail}
			err := f.effects().AddSpare(context.Background(), "/dev/md0", refC)
			var typed *errs.Error
			if !errors.As(err, &typed) || typed.Code != tc.want {
				t.Fatalf("AddSpare err = %v, want typed %s", err, tc.want)
			}
			if f.calls[ClassMemberAdd] != 0 {
				t.Fatalf("--add ran %d times despite unsafe/incomplete preflight", f.calls[ClassMemberAdd])
			}
		})
	}
}

func TestAddSpareUnprovenReadbackIsUncertain(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassMemberAdd] = outcome{exit: 0, stdout: "mdadm: added /dev/disk/by-id/NASDISK3\n"}
	post := strings.Replace(detailSpareAfter(), "      spare   /dev/loop2", "      spare rebuilding   /dev/loop2", 1)
	f.detailQueue = []outcome{
		{exit: 0, stdout: detailSpareBefore()},
		{exit: 0, stdout: post},
	}
	err := f.effects().AddSpare(context.Background(), "/dev/md0", refC)
	var typed *errs.Error
	if !errors.As(err, &typed) || typed.Code != errs.CodeOperationUncertain {
		t.Fatalf("AddSpare err = %v, want typed OPERATION_UNCERTAIN", err)
	}
	if f.calls[ClassMemberAdd] != 1 {
		t.Fatalf("--add ran %d times, want one before uncertain read-back", f.calls[ClassMemberAdd])
	}
}

func TestDetailCountsDistinguishMissingFromZero(t *testing.T) {
	complete, err := ParseMDStatDetail(detailSpareBefore())
	if err != nil {
		t.Fatalf("ParseMDStatDetail complete detail: %v", err)
	}
	if !complete.deviceCountsComplete {
		t.Fatal("complete device count fields were not marked complete")
	}
	incomplete, err := ParseMDStatDetail(strings.Replace(detailSpareBefore(), "       Spare Devices : 0\n", "", 1))
	if err != nil {
		t.Fatalf("ParseMDStatDetail missing spare count: %v", err)
	}
	if incomplete.deviceCountsComplete {
		t.Fatal("missing Spare Devices field was indistinguishable from zero")
	}
}

func TestStopGoneReadback(t *testing.T) {
	// --detail 仍 exit 0 = 停止未证明,UNCERTAIN(绝不折成成功)。
	f2 := newCreateFixture(t)
	f2.outcomes[ClassStop] = outcome{exit: 0, stdout: "mdadm: stopped /dev/md0\n"}
	f2.outcomes[ClassDetailRead] = outcome{exit: 0, stdout: detailRaid1Golden}
	if err := f2.effects().Stop(context.Background(), "/dev/md0"); err == nil {
		t.Fatal("Stop settled although the array still answers --detail")
	}
}

// TestStopNonZeroDetailNeedsProvenAbsenceForm 钉 naslo-f66x:--detail 的
// 非零退出是 mdadm 通用错误码,与「阵列已停」不可按退出码区分。gone 复核
// 必须按 stderr 词形分诊:只有实机钉死的缺席词形才结算成功;表空(VM 词
// 形钉死腿未落地)时一切非零退出——含非 root 的 "must be super-user"
// (doc.go 实测词形)与任何「cannot open」形态——都证明不了 gone,保守
// OPERATION_UNCERTAIN:「读不到」绝不冒充「已停」。
func TestStopNonZeroDetailNeedsProvenAbsenceForm(t *testing.T) {
	cases := []struct {
		name   string
		detail outcome
	}{
		{
			name:   "non-root refusal must not settle gone",
			detail: outcome{exit: 4, stderr: "mdadm: must be super-user to perform this action\n"},
		},
		{
			name:   "cannot-open form is not a proven absence word form",
			detail: outcome{exit: 1, stderr: "mdadm: cannot open /dev/md0: No such device or address\n"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCreateFixture(t)
			f.outcomes[ClassStop] = outcome{exit: 0, stdout: "mdadm: stopped /dev/md0\n"}
			f.outcomes[ClassDetailRead] = tc.detail
			err := f.effects().Stop(context.Background(), "/dev/md0")
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
				t.Fatalf("err = %v, want typed OPERATION_UNCERTAIN (an unproven non-zero detail exit must not settle gone)", err)
			}
		})
	}
}

func TestSuperblockGoneReadback(t *testing.T) {
	f := newCreateFixture(t)
	f.outcomes[ClassExamineRead] = outcome{exit: 1, stdout: "mdadm: No md superblock detected on /dev/disk/by-id/a.\n"}
	if err := f.effects().SuperblockGone(context.Background(), refA); err != nil {
		t.Fatalf("SuperblockGone: %v", err)
	}
	f2 := newCreateFixture(t)
	f2.outcomes[ClassExamineRead] = outcome{exit: 0, stdout: "Magic : a92b4efc\n"}
	if err := f2.effects().SuperblockGone(context.Background(), refA); err == nil {
		t.Fatal("SuperblockGone settled although the superblock is still present")
	}
}

func TestPickArrayNodeRefusesOnUnreadableWorld(t *testing.T) {
	f := newCreateFixture(t)
	f.mdstatRaw = ""
	fx := f.effects()
	fx.mdstat = ReaderFunc(func(context.Context) (string, error) {
		return "", errors.New("no /proc/mdstat")
	})
	if _, err := fx.pickArrayNode(context.Background()); err == nil {
		t.Fatal("pickArrayNode accepted an unreadable world (选点证明不了必须拒绝)")
	}
}

// TestPickArrayNodeRefusesOnDriftedMDStat 钉 naslo-mcg9 的消费腿:mdstat
// 携带解不出的阵列行(词形漂移)时,阵列清单不完整,按它选点可能撞上没
// 解出来的在役阵列——选点证明不了,typed OBSERVATION_STALE,绝不盲选。
func TestPickArrayNodeRefusesOnDriftedMDStat(t *testing.T) {
	f := newCreateFixture(t)
	f.mdstatRaw = "md7 : active raid6 ???\n"
	fx := f.effects()
	_, err := fx.pickArrayNode(context.Background())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeObservationStale {
		t.Fatalf("err = %v, want OBSERVATION_STALE on a drifted mdstat", err)
	}
}
