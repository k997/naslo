package mergerfs

import (
	"context"
	"errors"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// fakeMountTable 是挂载表读替身(词形逐字对齐实机 mountinfo)。
type fakeMountTable struct{ raw string }

func (f fakeMountTable) ReadMountTable(context.Context) (string, error) {
	if f.raw == "" {
		return "", errors.New("mountinfo unreadable")
	}
	return f.raw, nil
}

// mountinfoMounted 是挂载在场的实机形态
// (testdata/mergerfs-effect-mountinfo.golden 同文,裁剪;source 是默认
// 内部序号 0:1——未设 fsname 的裸形态)。
const mountinfoMounted = `340 1006 0:80 / /mnt/agg rw,nosuid,nodev,relatime - fuse.mergerfs 0:1 rw,user_id=0,group_id=0,default_permissions,allow_other
`

// testFSName 是测试产品身份(ValidFSName 词形;产品恒 "mfs-"+16 hex)。
const testFSName = "mfs-0123456789abcdef"

// mountinfoMountedFSName 是产品词形挂载在场的实机形态(naslo-bene:
// 设 fsname= 后挂载表 source 随之换写为该词——2026-10-16 VM 竖切腿4
// mergerfs-mountinfo-fsname golden 形态,裁剪)。
const mountinfoMountedFSName = `340 1006 0:80 / /mnt/agg rw,nosuid,nodev,relatime - fuse.mergerfs ` + testFSName + ` rw,user_id=0,group_id=0,default_permissions,allow_other
`

// branchXattrs 是聚合分支表 xattr 的实机形态(2026-10-07 实测:
// "<b0>=RW:<b1>=RW",键 user.mergerfs.branches)。
func branchXattrs(paths ...string) []ConfigKV {
	parts := make([]string, 0, len(paths))
	for _, p := range paths {
		parts = append(parts, p+"=RW")
	}
	return []ConfigKV{{Key: "user.mergerfs.branches", Value: strings.Join(parts, ":")}}
}

const mountinfoEmpty = `1028 1006 0:43 / /pin.sh ro,nosuid,nodev - tmpfs tmpfs rw,size=8147208k
`

type mergerfsFixture struct {
	t        *testing.T
	outcomes map[string]outcome
	table    string
}

type outcome struct {
	exit   int
	stdout string
	stderr string
	err    error
}

func (f *mergerfsFixture) runner(_ context.Context, class string, _ []string) (executil.Result, error) {
	o, ok := f.outcomes[class]
	if !ok {
		f.t.Fatalf("unexpected command class %q", class)
	}
	if o.err != nil {
		return executil.Result{}, o.err
	}
	return executil.Result{ExitCode: o.exit, Stdout: []byte(o.stdout), Stderr: []byte(o.stderr)}, nil
}

func (f *mergerfsFixture) op() *MountOp {
	o, err := NewMountOp(fakeMountTable{raw: f.table})
	if err != nil {
		f.t.Fatalf("NewMountOp: %v", err)
	}
	o.run = f.runner
	return o
}

func newMountFixture(t *testing.T, table string) *mergerfsFixture {
	t.Helper()
	return &mergerfsFixture{
		t:     t,
		table: table,
		outcomes: map[string]outcome{
			ClassMount: {exit: 0},
		},
	}
}

func TestMountVertical(t *testing.T) {
	// 效应后读挂载表认账(fstype=fuse.mergerfs + 挂载点 + source=fsname
	// 三重;fsname 是产品身份,挂载表 source 随之换写是身份读回面)。
	f := newMountFixture(t, mountinfoMountedFSName)
	if err := f.op().Mount(context.Background(),
		[]string{"/b0", "/b1"}, "/mnt/agg", testFSName); err != nil {
		t.Fatalf("Mount: %v", err)
	}
	// exit 0 而挂载表无条目 = 结果不明(绝不冒充已挂载)。
	f2 := newMountFixture(t, mountinfoEmpty)
	if err := f2.op().Mount(context.Background(), []string{"/b0", "/b1"}, "/mnt/agg", testFSName); err == nil {
		t.Fatal("Mount settled although the mount table carries no entry")
	}
	// exit 0 而挂载表 source 不是产品身份(默认 0:1 形态 = fsname 未生效)
	// = 结果不明(身份读回不认账,先观察)。
	f2b := newMountFixture(t, mountinfoMounted)
	if err := f2b.op().Mount(context.Background(), []string{"/b0", "/b1"}, "/mnt/agg", testFSName); err == nil {
		t.Fatal("Mount settled although the mount table source is not the product identity")
	}
	// 挂载表读不出 = 结果不明(fail closed,绝不折成失败)。
	f3 := newMountFixture(t, "")
	var e *errs.Error
	if err := f3.op().Mount(context.Background(), []string{"/b0"}, "/mnt/agg", testFSName); !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("unreadable table err = %v, want OPERATION_UNCERTAIN", err)
	}
	// 分支词形闸:非绝对/含空白路径在 spawn 之前拒绝(零效应)。
	f4 := newMountFixture(t, mountinfoMountedFSName)
	if err := f4.op().Mount(context.Background(), []string{"b0"}, "/mnt/agg", testFSName); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("branch word gate err = %v, want SCHEMA_INVALID", err)
	}
	// fsname 词形闸:产品身份词形外的 fsname 在 spawn 之前拒绝(零效应)。
	f5 := newMountFixture(t, mountinfoMountedFSName)
	if err := f5.op().Mount(context.Background(), []string{"/b0"}, "/mnt/agg", "MFS UPPER"); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("fsname word gate err = %v, want SCHEMA_INVALID", err)
	}
}

func TestMountRendersPinnedArgv(t *testing.T) {
	f := newMountFixture(t, mountinfoMountedFSName)
	var got []string
	f.outcomes[ClassMount] = outcome{exit: 0}
	op := f.op()
	op.run = func(_ context.Context, class string, args []string) (executil.Result, error) {
		got = args
		return executil.Result{ExitCode: 0}, nil
	}
	if err := op.Mount(context.Background(), []string{"/b0", "/b1=RW"}, "/mnt/agg", testFSName); err != nil {
		t.Fatalf("Mount: %v", err)
	}
	want := "-o allow_other,default_permissions,fsname=" + testFSName + " /b0:/b1=RW /mnt/agg"
	if strings.Join(got, " ") != want {
		t.Fatalf("mount argv = %q, want %q (实机词形,commands.go 文件头)", got, want)
	}
}

func TestUnmountGoneReadback(t *testing.T) {
	// 卸载后挂载表观察到缺席 = 事实。
	f := newMountFixture(t, mountinfoEmpty)
	f.outcomes[ClassUnmount] = outcome{exit: 0}
	if err := f.op().Unmount(context.Background(), "/mnt/agg"); err != nil {
		t.Fatalf("Unmount: %v", err)
	}
	// 卸载后条目仍在 = 未证明,UNCERTAIN(绝不折成成功)。
	f2 := newMountFixture(t, mountinfoMounted)
	f2.outcomes[ClassUnmount] = outcome{exit: 0}
	if err := f2.op().Unmount(context.Background(), "/mnt/agg"); err == nil {
		t.Fatal("Unmount settled although the entry is still mounted")
	}
	// fusermount3 非零退出 = 确定性拒绝(typed DEPENDENCY_BLOCKED;
	// 实机重复卸载形态 "not mounted." RC=32,testdata 在案)。
	f3 := newMountFixture(t, mountinfoMounted)
	f3.outcomes[ClassUnmount] = outcome{exit: 32, stderr: "umount: /mnt/agg: not mounted.\n"}
	var e *errs.Error
	err := f3.op().Unmount(context.Background(), "/mnt/agg")
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("unmount refusal err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

func TestSetConfigWordGateAndReadback(t *testing.T) {
	// 键表封闭:实机钉死过写读回环的键才开放。
	err := SetConfig(context.Background(), "/mnt/agg", "posix_acl", "true")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("foreign key err = %v, want SCHEMA_INVALID", err)
	}
	// 值词形:minfreespace 正整数字节;branches 分支表词形。
	if err := SetConfig(context.Background(), "/mnt/agg", "minfreespace", "4GB"); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("minfreespace value gate err = %v, want SCHEMA_INVALID", err)
	}
	if err := SetConfig(context.Background(), "/mnt/agg", "branches", "b0:/b1"); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("branches value gate err = %v, want SCHEMA_INVALID", err)
	}
	// 写→读回逐字(实机:写 1073741824 → 读回逐字,testdata 在案)。
	saved := map[string]map[string]string{}
	origSet, origGet := setXattr, getXattr
	t.Cleanup(func() { setXattr, getXattr = origSet, origGet })
	setXattr = func(path, key, value string) error {
		saved[path] = map[string]string{key: value}
		return nil
	}
	getXattr = func(path, name string) (string, error) {
		if kv, ok := saved[path]; ok {
			if v, ok := kv[name]; ok {
				return v, nil
			}
		}
		return "", errors.New("no such attribute")
	}
	if err := SetConfig(context.Background(), "/mnt/agg", "minfreespace", "1073741824"); err != nil {
		t.Fatalf("SetConfig minfreespace: %v", err)
	}
	if err := SetConfig(context.Background(), "/mnt/agg", "branches", "/b0=RW:/b1=RW"); err != nil {
		t.Fatalf("SetConfig branches: %v", err)
	}
	// 读回漂移 = 结果不明(键可能已变,先观察)。
	getXattr = func(path, name string) (string, error) { return "999", nil }
	if err := SetConfig(context.Background(), "/mnt/agg", "minfreespace", "1073741824"); !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("drifted read-back err = %v, want OPERATION_UNCERTAIN", err)
	}
}

func TestBranchSpecWordForm(t *testing.T) {
	for _, bad := range []string{"", "b0:/b1", "/b0:/b1:with space", "/b0:/b0", "/b0:has:colon"} {
		if err := validBranchSpec(bad); err == nil {
			t.Fatalf("validBranchSpec(%q) accepted", bad)
		}
	}
	if err := validBranchSpec("/b0:/b1=RW"); err != nil {
		t.Fatalf("validBranchSpec(/b0:/b1=RW) = %v", err)
	}
}

func TestValidFSNameWordForm(t *testing.T) {
	// 产品恒 "mfs-"+16 hex。
	if !ValidFSName(testFSName) {
		t.Fatalf("ValidFSName(%q) = false, want true", testFSName)
	}
	bad := []string{
		"",                      // 空
		"short",                 // < 8 字节
		strings.Repeat("a", 65), // > 64 字节
		"MFS-0123456789abcdef",  // 大写不入词表(空白敏感生态)
		"mfs 0123456789abcdef",  // 空白敌意
		"mfs_0123456789abcdef",  // 下划线不入词表
		"mfs/0123456789abcdef",  // 路径符不入词表
		"-mfs-0123456789",       // '-' 开头(argv 选项伪装)
		"mfs=0123456789",        // '=' 注入字符
	}
	for _, b := range bad {
		if ValidFSName(b) {
			t.Fatalf("ValidFSName(%q) = true, want false", b)
		}
	}
}

// fakeAggChannel 是 EffectChannel 替身(记录投递;回放固定结局)。
type fakeAggChannel struct {
	classes []string
	argvs   [][]string
	result  executil.Result
	err     error
}

func (f *fakeAggChannel) RunClass(_ context.Context, class string, args []string) (executil.Result, error) {
	f.classes = append(f.classes, class)
	f.argvs = append(f.argvs, append([]string(nil), args...))
	if f.err != nil {
		return executil.Result{}, f.err
	}
	return f.result, nil
}

type fakeXattrs struct{ kvs []ConfigKV }

func (f fakeXattrs) ListXattrs(context.Context, string) ([]ConfigKV, error) { return f.kvs, nil }

// flipTable 在第 n 次读之后换内容(身份复读腿的结果不明路径钉测)。
type flipTable struct {
	first, second string
	reads         int
}

func (f *flipTable) ReadMountTable(context.Context) (string, error) {
	f.reads++
	if f.reads == 1 {
		return f.first, nil
	}
	return f.second, nil
}

func TestAggregateEffectsCreateVertical(t *testing.T) {
	ctx := context.Background()
	newEffects := func(table storage.MountTableReader, kvs []ConfigKV) (*fakeAggChannel, *AggregateEffects) {
		t.Helper()
		ch := &fakeAggChannel{result: executil.Result{ExitCode: 0}}
		f, err := NewAggregateEffects(ch, table, fakeXattrs{kvs: kvs})
		if err != nil {
			t.Fatalf("NewAggregateEffects: %v", err)
		}
		return ch, f
	}
	req := storage.RedundantEffectRequest{
		Layout:     storage.LayoutMergerfsAgg,
		Members:    []string{"/b0", "/b1"},
		MountPoint: "/mnt/agg",
		FSName:     testFSName,
	}
	// 竖切:词形闸 → 挂载(经通道)→ 挂载表身份复读 → 分支表 xattr 读回
	// → 收据(身份 = fsname,成员 = xattr 读回分支,引用 = 分支表词形)。
	ch, f := newEffects(fakeMountTable{raw: mountinfoMountedFSName}, branchXattrs("/b0", "/b1"))
	rc, err := f.CreateRedundant(ctx, req)
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if rc.Backend != storage.BackendMergerfs || rc.Layout != storage.LayoutMergerfsAgg ||
		rc.BackendIdentity != testFSName || rc.DeviceRef != "/b0:/b1" ||
		strings.Join(rc.Members, ",") != "/b0,/b1" {
		t.Fatalf("receipt = %+v, want identity %s device /b0:/b1 members [/b0 /b1]", rc, testFSName)
	}
	if len(ch.classes) != 1 || ch.classes[0] != ClassMount {
		t.Fatalf("channel classes = %v, want exactly [%s]", ch.classes, ClassMount)
	}
	wantArgv := "-o allow_other,default_permissions,fsname=" + testFSName + " /b0:/b1 /mnt/agg"
	if strings.Join(ch.argvs[0], " ") != wantArgv {
		t.Fatalf("channel argv = %q, want %q (产品词形,commands.go 文件头)", strings.Join(ch.argvs[0], " "), wantArgv)
	}
	// 词形闸(零效应):布局词/分支空/挂载点/fsname 任一越形,typed
	// SCHEMA_INVALID,通道零投递。
	negatives := []storage.RedundantEffectRequest{
		{Layout: "MDADM_RAID1", Members: []string{"/b0", "/b1"}, MountPoint: "/mnt/agg", FSName: testFSName},
		{Layout: storage.LayoutMergerfsAgg, Members: nil, MountPoint: "/mnt/agg", FSName: testFSName},
		{Layout: storage.LayoutMergerfsAgg, Members: []string{"/b0", "/b1"}, MountPoint: "mnt/agg", FSName: testFSName},
		{Layout: storage.LayoutMergerfsAgg, Members: []string{"/b0", "/b1"}, MountPoint: "/mnt/agg", FSName: "MFS UPPER"},
	}
	for i, n := range negatives {
		if _, err := f.CreateRedundant(ctx, n); !errors.As(err, new(*errs.Error)) {
			t.Fatalf("negative %d: err = %v, want typed refusal", i, err)
		} else if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("negative %d: err = %v, want SCHEMA_INVALID", i, err)
		}
	}
	if len(ch.classes) != 1 {
		t.Fatalf("word-gated requests reached the channel: %d calls", len(ch.classes)-1)
	}
	// 效应非零退出 = 确定性拒绝逐字上抛(后端对占用的回答,零收据)。
	ch2, f2 := newEffects(fakeMountTable{raw: mountinfoMountedFSName}, branchXattrs("/b0", "/b1"))
	ch2.result = executil.Result{ExitCode: 1, Stderr: []byte("mergerfs: /b0 is already part of an aggregate\n")}
	if _, err := f2.CreateRedundant(ctx, req); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nonzero exit err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 分支表读回缺请求分支 = 聚合与请求不符,UNCERTAIN(效应已发生,
	// 先观察,绝不结算部分聚合)。
	_, f3 := newEffects(fakeMountTable{raw: mountinfoMountedFSName}, branchXattrs("/b0"))
	if _, err := f3.CreateRedundant(ctx, req); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("missing branch read-back err = %v, want OPERATION_UNCERTAIN", err)
	}
	// 挂载落地后身份复读失灵(第二次读换内容) = 结果不明,UNCERTAIN。
	ch4 := &fakeAggChannel{result: executil.Result{ExitCode: 0}}
	f4, err := NewAggregateEffects(ch4, &flipTable{first: mountinfoMountedFSName, second: mountinfoMounted}, fakeXattrs{kvs: branchXattrs("/b0", "/b1")})
	if err != nil {
		t.Fatalf("NewAggregateEffects: %v", err)
	}
	if _, err := f4.CreateRedundant(ctx, req); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("identity re-read drift err = %v, want OPERATION_UNCERTAIN", err)
	}
	// 依赖缺席 typed 拒绝:xattr 读不出(挂载在而配置读不出 = 观察失败,
	// 不折成成功)。
	ch5 := &fakeAggChannel{result: executil.Result{ExitCode: 0}}
	f5, err := NewAggregateEffects(ch5, fakeMountTable{raw: mountinfoMountedFSName}, failXattrs{})
	if err != nil {
		t.Fatalf("NewAggregateEffects: %v", err)
	}
	if _, err := f5.CreateRedundant(ctx, req); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unreadable xattrs err = %v, want OPERATION_UNCERTAIN", err)
	}
}

type failXattrs struct{}

func (failXattrs) ListXattrs(context.Context, string) ([]ConfigKV, error) {
	return nil, errors.New("xattrs unreadable")
}
