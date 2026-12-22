package zfs

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// fakeRunner 是 cmdRunner 替身:按类名回放脚本化应答,并记录全部 argv
// (效应恰好一次、负空间不可达的判定证据)。
type fakeRunner struct {
	calls []fakeCall
	resp  map[string][]fakeResp // 类名 → 按序弹出的应答
}

type fakeCall struct {
	class string
	args  []string
}

type fakeResp struct {
	res executil.Result
	err error
}

func (f *fakeRunner) run(_ context.Context, class string, args []string) (executil.Result, error) {
	f.calls = append(f.calls, fakeCall{class: class, args: args})
	if r, ok := f.resp[class]; ok && len(r) > 0 {
		out := r[0]
		f.resp[class] = r[1:]
		return out.res, out.err
	}
	return executil.Result{ExitCode: 0}, nil
}

func (f *fakeRunner) value(class, stdout string) {
	f.resp[class] = append(f.resp[class], fakeResp{res: executil.Result{ExitCode: 0, Stdout: []byte(stdout)}})
}

func (f *fakeRunner) fail(class, stderr string) {
	f.resp[class] = append(f.resp[class], fakeResp{res: executil.Result{ExitCode: 1, Stderr: []byte(stderr)}})
}

const guid1 = "3977124039645115586"
const guid2 = "4341214828080666279"

func quietStatus() string {
	return `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"NONE","state":"FINISHED","errors":0}}}}`
}

func scrubActiveStatus() string {
	return `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"SCANNING","examined":1024,"to_examine":4096,"processed":1024,"errors":0}}}}`
}

func newTestOps(t *testing.T) (*Ops, *fakeRunner) {
	t.Helper()
	o, err := NewOps(constMounts{table: ""})
	if err != nil {
		t.Fatalf("NewOps: %v", err)
	}
	f := &fakeRunner{resp: map[string][]fakeResp{}}
	o.run = f.run
	o.lstat = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	o.readDir = func(string) ([]os.DirEntry, error) { return nil, nil }
	return o, f
}

// --- 同池串行(意图+原生态双检) ---

func TestPoolSerialIntentLeg(t *testing.T) {
	s := NewPoolSerial()
	release, err := s.Begin("pool:" + guid1)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := s.Begin("pool:" + guid1); !errs.Is(err, CodePoolBusy) {
		t.Fatalf("second Begin err = %v; want typed POOL_BUSY", err)
	}
	release()
	release() // 幂等
	if _, err := s.Begin("pool:" + guid1); err != nil {
		t.Fatalf("Begin after release: %v", err)
	}
}

func TestCreatePoolSerializesByNameAndVerifiesGUID(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available") // 原生态腿:同名缺席
	release, err := o.serial.Begin("create:tank")
	if err != nil {
		t.Fatalf("pre-lock: %v", err)
	}
	_ = release
	// 同名在途 = typed POOL_BUSY,零效应。
	if _, err := o.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: storage.LayoutZFSSingle, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	}); !errs.Is(err, CodePoolBusy) {
		t.Fatalf("concurrent create err = %v; want POOL_BUSY", err)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolCreate {
			t.Fatal("a pool-busy refusal must have zero effects")
		}
	}
}

func TestCreatePoolVerifyBeforeCommit(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available") // 同名缺席核
	f.fail(ClassPoolGet, "read failed")                                // 效应后 GUID 读回失败
	_, err := o.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: storage.LayoutZFSMirror,
		Members:   []string{byID(1), byID(2)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unproven GUID err = %v; want OPERATION_UNCERTAIN", err)
	}
	// 恰好一次效应:失败后绝不二次效应(纪律 4/6)。
	n := 0
	for _, c := range f.calls {
		if c.class == ClassPoolCreate {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("create effect ran %d times; want exactly 1", n)
	}
	// 快乐路径:读回 GUID 落收据。
	o2, f2 := newTestOps(t)
	f2.fail(ClassPoolGet, "cannot open 'tank': no such pool available")
	f2.value(ClassPoolGet, guid1+"\n")
	rec, err := o2.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: storage.LayoutZFSMirror,
		Members:   []string{byID(1), byID(2)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if err != nil {
		t.Fatalf("happy create: %v", err)
	}
	if rec.GUID != guid1 || rec.Name != "tank" || len(rec.Members) != 2 {
		t.Fatalf("receipt = %+v", rec)
	}
}

func TestCreatePoolLayoutGateBeforeAnyIO(t *testing.T) {
	o, f := newTestOps(t)
	_, err := o.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: "ZFS_RAIDZ1",
		Members:   []string{byID(1), byID(2), byID(3)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if err == nil || errs.Is(err, CodePoolBusy) {
		t.Fatalf("whitelist-external layout err = %v; want the domain layout refusal", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a pre-effect layout refusal must have zero IO, got %v", f.calls)
	}
}

func TestCreatePoolNameExists(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n") // 同名池已存在
	_, err := o.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: storage.LayoutZFSSingle, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("existing-pool create err = %v; want ALREADY_EXISTS", err)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolCreate {
			t.Fatal("create over an existing pool must refuse before the effect")
		}
	}
}

// 前检 fail-closed(naslo-p8tk):同名缺席核把身份读 transport 错误当缺席
// 是 fail-open——同名池可能实际在场,仍发起建池/导入。三态纪律:仅
// 「观测到缺席」放行;transport 错误 = 缺席证明不了,typed 拒绝
// (refuseNativeBusy 同款),零效应。
func TestCreatePoolIdentityReadTransportErrorRefused(t *testing.T) {
	o, f := newTestOps(t)
	f.resp[ClassPoolGet] = []fakeResp{{err: errors.New("EXEC_TIMEOUT: killed")}}
	_, err := o.CreatePool(context.Background(), CreatePoolRequest{
		Name: "tank", Layout: storage.LayoutZFSSingle, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, CodePoolBusy) {
		t.Fatalf("transport-error precheck err = %v; want typed POOL_BUSY", err)
	}
	var de *errs.Error
	if !errors.As(err, &de) || de.Details["reason"] != ReasonNativeStateUnreadable {
		t.Fatalf("identity-unreadable refusal must carry the reason, got %+v", de)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolCreate {
			t.Fatal("an unprovable same-name absence must have zero effects")
		}
	}
}

func TestImportPoolIdentityReadTransportErrorRefused(t *testing.T) {
	o, f := newTestOps(t)
	f.resp[ClassPoolGet] = []fakeResp{{err: errors.New("EXEC_TIMEOUT: killed")}}
	_, err := o.ImportPool(context.Background(), ImportPoolRequest{
		Name: "tank", ExpectedGUID: guid2, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, CodePoolBusy) {
		t.Fatalf("transport-error precheck err = %v; want typed POOL_BUSY", err)
	}
	var de *errs.Error
	if !errors.As(err, &de) || de.Details["reason"] != ReasonNativeStateUnreadable {
		t.Fatalf("identity-unreadable refusal must carry the reason, got %+v", de)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolImport {
			t.Fatal("an unprovable already-imported state must have zero effects")
		}
	}
}

// --- 导入:禁 -a/-F 由白名单承担;fence 复核钉死 ---

func TestImportPoolIdentityBindingAndFence(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available") // 未导入核
	f.value(ClassPoolGet, guid2+"\n")                                  // 效应后 GUID
	f.resp[ClassDatasetList] = []fakeResp{{res: executil.Result{ExitCode: 0, Stdout: []byte(
		"tank\tno\toff\tnone\ntank/leaf0\tno\tnoauto\t/srv/nas/leaf0\n")}}}
	rec, err := o.ImportPool(context.Background(), ImportPoolRequest{
		Name: "tank", ExpectedGUID: guid2, Members: []string{byID(1), byID(2)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if err != nil {
		t.Fatalf("clean -N import: %v", err)
	}
	if rec.GUID != guid2 {
		t.Fatalf("receipt GUID = %q", rec.GUID)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolImport {
			// 负空间:导入效应 argv 不携带 -a/-f/-F(白名单已钉;此处双证)。
			for _, a := range c.args {
				if a == "-a" || a == "-f" || a == "-F" {
					t.Fatalf("import argv carries banned flag %q: %v", a, c.args)
				}
			}
		}
	}
}

func TestImportPoolForeignGUIDRefused(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available")
	f.value(ClassPoolGet, guid1+"\n") // 读回 GUID ≠ 期望
	_, err := o.ImportPool(context.Background(), ImportPoolRequest{
		Name: "tank", ExpectedGUID: guid2, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, CodePoolIdentityMismatch) {
		t.Fatalf("foreign-GUID import err = %v; want POOL_IDENTITY_MISMATCH", err)
	}
}

func TestImportPoolFenceBrokenIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available")
	f.value(ClassPoolGet, guid2+"\n")
	f.value(ClassDatasetList, "tank/leaf0\tyes\tnoauto\t/srv/nas/leaf0\n") // 有数据集已挂载
	_, err := o.ImportPool(context.Background(), ImportPoolRequest{
		Name: "tank", ExpectedGUID: guid2, Members: []string{byID(1)},
		Cachefile: "/var/lib/nasd/zfs/cachefile",
	})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("broken-fence import err = %v; want OPERATION_UNCERTAIN", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonImportFenceBroken {
		t.Fatalf("err must carry the fence reason in details, got %v (%+v)", err, e)
	}
}

func TestImportPoolRequiresExpectedGUID(t *testing.T) {
	o, _ := newTestOps(t)
	_, err := o.ImportPool(context.Background(), ImportPoolRequest{
		Name: "tank", Members: []string{byID(1)}, Cachefile: "/var/lib/nasd/zfs/cachefile"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("guid-less import err = %v; want SCHEMA_INVALID", err)
	}
}

// --- 销毁:显式确认门 ---

func TestDestroyPoolConfirmGate(t *testing.T) {
	o, _ := newTestOps(t)
	// 缺确认 = 428 PRECONDITION_REQUIRED。
	if _, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank"}); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("confirm-less destroy err = %v; want PRECONDITION_REQUIRED", err)
	}
	// 确认 GUID 与当场重读不符 = 身份不符。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid2+"\n")
	_, err := o2.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if !errs.Is(err, CodePoolIdentityMismatch) {
		t.Fatalf("mismatched confirm err = %v; want POOL_IDENTITY_MISMATCH", err)
	}
	for _, c := range f2.calls {
		if c.class == ClassPoolDestroy {
			t.Fatal("a mismatched confirmation must have zero effects")
		}
	}
}

func TestDestroyPoolNativeBusyRefused(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")             // 身份重读
	f.value(ClassPoolStatus, scrubActiveStatus()) // 原生腿:scrub 进行中
	_, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if !errs.Is(err, CodePoolBusy) {
		t.Fatalf("busy destroy err = %v; want POOL_BUSY", err)
	}
	var de *errs.Error
	if !errors.As(err, &de) || de.Details["reason"] != ReasonNativeMaintenanceBusy {
		t.Fatalf("busy destroy must carry the native-busy reason, got %+v", de)
	}
	for _, c := range f.calls {
		if c.class == ClassPoolDestroy {
			t.Fatal("destroy during a native scan must have zero effects")
		}
	}
}

func TestDestroyPoolHappyAndGoneVerify(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")                                   // 身份重读
	f.value(ClassPoolStatus, quietStatus())                             // 原生安静
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available.") // gone 复核:读失败
	rec, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if rec.DestroyedGUID != guid1 {
		t.Fatalf("receipt = %+v", rec)
	}
	// gone 证据:效应后恰好一次身份读,失败即 gone。
	goneReads := 0
	for _, c := range f.calls {
		if c.class == ClassPoolGet && len(c.args) >= 7 && c.args[6] == "tank" {
			goneReads++
		}
	}
	if goneReads != 2 {
		t.Fatalf("identity reads = %d; want 2 (re-proof + gone verify)", goneReads)
	}
}

// confirmCallRecord 是确认半边投递的一次记录(类/argv/确认串)。
type confirmCallRecord struct {
	class   string
	args    []string
	confirm string
}

// confirmChannelStub 是通道替身:RunClass 走脚本化应答(fakeRunner 同一
// 回放面),RunClassConfirmed 记录确认半边(naslo-hqxve 的投递证据)。
type confirmChannelStub struct {
	*fakeRunner
	confirmed []confirmCallRecord
}

func (c *confirmChannelStub) RunClass(ctx context.Context, class string, args []string) (executil.Result, error) {
	return c.fakeRunner.run(ctx, class, args)
}

func (c *confirmChannelStub) RunClassConfirmed(_ context.Context, class string, args []string, confirm string) (executil.Result, error) {
	c.confirmed = append(c.confirmed, confirmCallRecord{class: class, args: args, confirm: confirm})
	return executil.Result{ExitCode: 0}, nil
}

// bareChannel 只实现 EffectChannel——无确认半边的通道替身(装配期拒)。
type bareChannel struct{}

func (bareChannel) RunClass(context.Context, string, []string) (executil.Result, error) {
	return executil.Result{}, nil
}

// TestNewOpsViaRequiresConfirmChannel 钉 naslo-hqxve 的装配门:通道化装
// 配不携带确认半边(实现不了 RunClassConfirmed)= 部署错误 typed INTERNAL
// ——销毁类投递无法携带内容身份,helper 的前门无从核对;能力不完整就拒
// 绝,不带病上线。
func TestNewOpsViaRequiresConfirmChannel(t *testing.T) {
	if _, err := NewOpsVia(bareChannel{}, constMounts{table: ""}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("confirm-less channel err = %v, want INTERNAL", err)
	}
	lstat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	readDir := func(string) ([]os.DirEntry, error) { return nil, nil }
	if _, err := NewOpsViaProbes(bareChannel{}, constMounts{table: ""}, lstat, readDir); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("confirm-less channel (probes ctor) err = %v, want INTERNAL", err)
	}
}

// TestDestroyPoolShipsConfirmGUIDViaChannel 钉 naslo-hqxve 的投递半边:
// 通道化 Ops 的销毁类呼叫必须走 RunClassConfirmed,把域面已确认的池
// GUID 带进通道 payload(helper spawn 前经只读探针核对——内容身份前门
// 的下半边);destroy 类绝不走无确认半边的 run 缝。
func TestDestroyPoolShipsConfirmGUIDViaChannel(t *testing.T) {
	ch := &confirmChannelStub{fakeRunner: &fakeRunner{resp: map[string][]fakeResp{}}}
	ch.value(ClassPoolGet, guid1+"\n")                                   // 身份重读
	ch.value(ClassPoolStatus, quietStatus())                             // 原生安静
	ch.fail(ClassPoolGet, "cannot open 'tank': no such pool available.") // gone 复核:缺席
	o, err := NewOpsVia(ch, constMounts{table: ""})
	if err != nil {
		t.Fatalf("NewOpsVia: %v", err)
	}
	rec, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if rec.DestroyedGUID != guid1 {
		t.Fatalf("receipt = %+v", rec)
	}
	if len(ch.confirmed) != 1 {
		t.Fatalf("confirmed calls = %d, want 1", len(ch.confirmed))
	}
	call := ch.confirmed[0]
	if call.class != ClassPoolDestroy || call.confirm != guid1 {
		t.Fatalf("confirmed call = %+v, want [%s destroy tank] with confirm %s", call, ClassPoolDestroy, guid1)
	}
	if len(call.args) != 2 || call.args[0] != "destroy" || call.args[1] != "tank" {
		t.Fatalf("confirmed argv = %q, want [destroy tank]", call.args)
	}
	for _, c := range ch.fakeRunner.calls {
		if c.class == ClassPoolDestroy {
			t.Fatal("the destroy verb must ship only through the confirm-carrying leg (naslo-hqxve)")
		}
	}
}

func TestDestroyPoolStillAnswersIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")       // 身份重读
	f.value(ClassPoolStatus, quietStatus()) // 原生安静
	f.value(ClassPoolGet, guid1+"\n")       // gone 复核:还在!
	_, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("still-answers destroy err = %v; want OPERATION_UNCERTAIN", err)
	}
}

// gone 复核的三态纪律:观测到的非零退出 = 缺席证明;transport 错误(kill/
// 管道失败)证明不了任何事——同一 UNCERTAIN,但绝不结算成已销毁。
func TestDestroyPoolGoneVerifyTransportErrorIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")       // 身份重读
	f.value(ClassPoolStatus, quietStatus()) // 原生安静
	f.resp[ClassPoolGet] = append(f.resp[ClassPoolGet], fakeResp{err: errors.New("EXEC_UNCERTAIN: killed")})
	_, err := o.DestroyPool(context.Background(), DestroyPoolRequest{Name: "tank", ConfirmGUID: guid1})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("transport-error gone verify err = %v; want OPERATION_UNCERTAIN", err)
	}
	var de *errs.Error
	if !errors.As(err, &de) || de.Details["reason"] != ReasonGUIDUnproven {
		t.Fatalf("gone-verify transport failure must carry the unproven reason, got %+v", de)
	}
}

func TestSnapshotDestroyGoneVerifyTransportErrorIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n") // 池串行键
	f.resp[ClassDatasetGet] = append(f.resp[ClassDatasetGet], fakeResp{err: errors.New("EXEC_UNCERTAIN: killed")})
	err := o.SnapshotDestroy(context.Background(), SnapshotRequest{Dataset: "tank/leaf0", Snapshot: "bak1"})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("transport-error snapshot gone verify err = %v; want OPERATION_UNCERTAIN", err)
	}
}

// naslo-3pkb 红→绿钉:gone 复核腿「观测到的非零退出」不再一律结算已
// 删除——权限类失败(get 读不到 ds@snap)证明不了 gone,快照仍可能在
// 场;修前该腿把「快照仍存在」读成 nil。修后 stderr 最小词形分诊:
// permission denied 族与其余一切非缺席词形 → typed OPERATION_UNCERTAIN
// (GUID_UNPROVEN,与 transport 错误臂同形状);只有 does not exist 族
// (实机缺席词形,TestSnapshotVerbs 销毁腿钉住)才结算 gone。
func TestSnapshotDestroyGoneVerifyPermissionDeniedIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n") // 池串行键
	f.fail(ClassDatasetGet, "cannot open 'tank/leaf0@bak1': permission denied")
	err := o.SnapshotDestroy(context.Background(), SnapshotRequest{Dataset: "tank/leaf0", Snapshot: "bak1"})
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("permission-denied gone verify err = %v; want OPERATION_UNCERTAIN, not a settled nil", err)
	}
	var de *errs.Error
	if !errors.As(err, &de) || de.Details["reason"] != ReasonGUIDUnproven {
		t.Fatalf("permission-denied gone verify must carry the unproven reason, got %+v", de)
	}
}

// naslo-3pkb 配套钉:非零退出且 stderr 不含缺席词形(未知诊断)同样
// UNCERTAIN——缺席词形是唯一放行结算 gone 的出口(fail-closed 兜底)。
func TestSnapshotDestroyGoneVerifyUnknownWordFormIsUncertain(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n") // 池串行键
	f.fail(ClassDatasetGet, "cannot open 'tank/leaf0@bak1': some unknown diagnostic")
	if err := o.SnapshotDestroy(context.Background(), SnapshotRequest{Dataset: "tank/leaf0", Snapshot: "bak1"}); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unknown-word-form gone verify err = %v; want OPERATION_UNCERTAIN", err)
	}
}

// --- scrub 三态 ---

func TestScrubStartAcceptanceAndBusy(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")             // 串行键
	f.value(ClassPoolStatus, quietStatus())       // 原生安静
	f.value(ClassPoolStatus, scrubActiveStatus()) // 受理读回
	facts, err := o.ScrubStart(context.Background(), "tank")
	if err != nil {
		t.Fatalf("scrub start: %v", err)
	}
	if !facts.Scan.Confirmed || facts.Scan.Kind != ScanScrub || facts.Scan.Phase != ScanActive {
		t.Fatalf("acceptance facts = %+v", facts)
	}
	// 进行中再起 = 原生态腿拒绝。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.value(ClassPoolStatus, scrubActiveStatus())
	if _, err := o2.ScrubStart(context.Background(), "tank"); !errs.Is(err, CodePoolBusy) {
		t.Fatalf("scrub over scrub err = %v; want POOL_BUSY", err)
	}
	// 受理读不出 = UNCERTAIN(exit 不是证据)。
	o3, f3 := newTestOps(t)
	f3.value(ClassPoolGet, guid1+"\n")
	f3.value(ClassPoolStatus, quietStatus())
	f3.value(ClassPoolStatus, quietStatus())
	if _, err := o3.ScrubStart(context.Background(), "tank"); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unproven acceptance err = %v; want OPERATION_UNCERTAIN", err)
	}
}

func TestScrubStateThreeStatesObservable(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolStatus, scrubActiveStatus())
	active, err := o.ScrubState(context.Background(), "tank")
	if err != nil || !active.Scan.Confirmed || active.Scan.Phase != ScanActive {
		t.Fatalf("active state = %+v err=%v", active, err)
	}
	if active.Scan.ProcessedBytes == nil || *active.Scan.ProcessedBytes != 1024 {
		t.Fatalf("progress figures = %+v", active.Scan)
	}
	f.value(ClassPoolStatus, `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"FINISHED","examined":4096,"to_examine":4096,"processed":4096,"errors":0}}}}`)
	done, err := o.ScrubState(context.Background(), "tank")
	if err != nil || !ScrubDoneToCompletion(done.Scan) {
		t.Fatalf("finished state = %+v err=%v", done, err)
	}
}

func TestScrubStopAcceptance(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")
	f.value(ClassPoolStatus, `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"CANCELED","errors":0}}}}`)
	facts, err := o.ScrubStop(context.Background(), "tank")
	if err != nil {
		t.Fatalf("scrub stop: %v", err)
	}
	if facts.Scan.Phase != ScanCanceled {
		t.Fatalf("post-stop facts = %+v", facts)
	}

	// 未确认轴(scan_stats 缺键)不得结算成功——「证明不了已停」是
	// OPERATION_UNCERTAIN,不是已停(naslo-9b16c;修复前该形态落到
	// return facts,nil)。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.value(ClassPoolStatus, `{"pools":{"tank":{"state":"ONLINE"}}}`)
	_, err = o2.ScrubStop(context.Background(), "tank")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unconfirmed axis err = %v; want OPERATION_UNCERTAIN", err)
	}
	var pe *errs.Error
	if !errors.As(err, &pe) || pe.Details["reason"] != ReasonScrubAcceptanceUnproven {
		t.Fatalf("unconfirmed refusal must carry the reason, got %+v", pe)
	}
}

// --- 数据集/快照/配额 ---

func TestDatasetCreateFenceReadback(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n") // 池串行键
	f.value(ClassDatasetGet, "noauto\n")
	if _, err := o.CreateDataset(context.Background(), DatasetRequest{Name: "tank/leaf0", MountPoint: "/srv/nas/leaf0"}); err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	for _, c := range f.calls {
		if c.class == ClassDatasetCreate {
			joined := strings.Join(c.args, " ")
			for _, must := range []string{"canmount=noauto", "mountpoint=/srv/nas/leaf0", "sharenfs=off", "sharesmb=off"} {
				if !strings.Contains(joined, must) {
					t.Fatalf("dataset template missing %q: %v", must, c.args)
				}
			}
		}
	}
	// fence 漂移 = UNCERTAIN。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.value(ClassDatasetGet, "on\n")
	if _, err := o2.CreateDataset(context.Background(), DatasetRequest{Name: "tank/leaf0", MountPoint: "/srv/nas/leaf0"}); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("canmount drift err = %v; want OPERATION_UNCERTAIN", err)
	}
}

func TestMountDatasetProbe(t *testing.T) {
	// 目标已带内容 → 拒绝(遮蔽)。
	o, _ := newTestOps(t)
	o.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o.readDir = func(string) ([]os.DirEntry, error) { return []os.DirEntry{fakeEntry{}}, nil }
	err := o.probeMountTarget(context.Background(), "/srv/nas/leaf0")
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("shadowing probe err = %v; want typed refusal", err)
	}
	var pe *errs.Error
	if !errors.As(err, &pe) || pe.Details["reason"] != ReasonMountTargetShadows {
		t.Fatalf("shadowing probe must carry the reason in details, got %+v", pe)
	}
	// 不存在的目标放行(zfs 创建之,零遮蔽)。
	o2, _ := newTestOps(t)
	if err := o2.probeMountTarget(context.Background(), "/srv/nas/leaf0"); err != nil {
		t.Fatalf("absent target probe err = %v; want nil", err)
	}
	// 非目录目标拒绝。
	o3, _ := newTestOps(t)
	o3.lstat = func(string) (os.FileInfo, error) { return fakeFile{}, nil }
	if err := o3.probeMountTarget(context.Background(), "/srv/nas/leaf0"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("non-dir target probe err = %v; want typed refusal", err)
	}
	// 目标已是挂载点(mountinfo 命中)拒绝。
	o4, _ := newTestOps(t)
	o4.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o4.mounts = constMounts{table: "36 35 8:1 / / rw - ext4 /dev/sda1 rw\n36 35 8:16 / /srv/nas/leaf0 rw - ext4 /dev/sdb rw\n"}
	if err := o4.probeMountTarget(context.Background(), "/srv/nas/leaf0"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("mounted-target probe err = %v; want typed refusal", err)
	}
	// 空目录且非挂载点放行。
	o5, _ := newTestOps(t)
	o5.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o5.mounts = constMounts{table: "36 35 8:1 / / rw - ext4 /dev/sda1 rw\n"}
	if err := o5.probeMountTarget(context.Background(), "/srv/nas/leaf0"); err != nil {
		t.Fatalf("empty-dir target probe err = %v; want nil", err)
	}
}

// TestMountDatasetProbeEscapedMountInfoField:mountinfo 的挂载点字段是
// 内核八进制转义形态(空格 = \040)——比对前必须反转义,含空格的挂载
// 点才能命中 shadow 拒绝(漏检 = 盲挂遮蔽,domain/storage/mountprobe.go
// unescapeMountField 同语义,包内独立实现)。
func TestMountDatasetProbeEscapedMountInfoField(t *testing.T) {
	o, _ := newTestOps(t)
	o.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o.mounts = constMounts{table: "36 35 8:1 / / rw - ext4 /dev/sda1 rw\n" +
		"37 35 8:16 / /srv/my\\040data rw - ext4 /dev/sdb rw\n"}
	err := o.probeMountTarget(context.Background(), "/srv/my data")
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("escaped mount-point probe err = %v; want the shadow refusal", err)
	}
	var pe *errs.Error
	if !errors.As(err, &pe) || pe.Details["reason"] != ReasonMountTargetShadows {
		t.Fatalf("escaped mount-point refusal must carry the shadow reason, got %+v", pe)
	}
	// 未转义的普通挂载点继续命中(既有腿不回退)。
	o2, _ := newTestOps(t)
	o2.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o2.mounts = constMounts{table: "37 35 8:16 / /srv/plain rw - ext4 /dev/sdb rw\n"}
	if err := o2.probeMountTarget(context.Background(), "/srv/plain"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("plain mount-point probe err = %v; want the shadow refusal", err)
	}
	// 不相干的转义路径不误伤:转义后与目标不同 = 放行。
	o3, _ := newTestOps(t)
	o3.lstat = func(string) (os.FileInfo, error) { return fakeDir{}, nil }
	o3.mounts = constMounts{table: "37 35 8:16 / /srv/my\\040data rw - ext4 /dev/sdb rw\n"}
	if err := o3.probeMountTarget(context.Background(), "/srv/my\\040data"); err != nil {
		t.Fatalf("literal backslash-shaped target must not match the unescaped field: %v", err)
	}
	// 反转义辅助钉死:\040 空格、\011 tab、\134 反斜杠、\012 换行。
	for in, want := range map[string]string{
		`/srv/my\040data`: "/srv/my data",
		`a\011b`:          "a\tb",
		`a\134b`:          `a\b`,
		`a\012b`:          "a\nb",
		`/plain`:          "/plain",
		`a\04b`:           `a\04b`, // 不足三位八进制:原样
		`a\040x\140`:      "a x`",  // 多段连续解码
	} {
		if got := unescapeMountField(in); got != want {
			t.Fatalf("unescapeMountField(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMountDatasetConcurrentSameTargetSingleEffect(naslo-1c4h):同目标并发
// 两路挂载,钉恰一次效应、另一路确定性 POOL_BUSY——目标探针必须在池锁内
// (锁后、效应前)执行。锁外探针与 mount 之间的窗口里,第二路凭锁外观察
// 通过后再发效应,外部写入目标的竞态可被盲挂遮蔽。第一路的 lstat 停在门
// 上制造「A 已过探针、B 全速跑完」的确定性交错:A 持锁停在探针内时,B
// 必须在串行闸被拒(零探针、零效应)。
func TestMountDatasetConcurrentSameTargetSingleEffect(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")            // A 的串行键读
	f.value(ClassPoolGet, guid1+"\n")            // B 的串行键读
	f.value(ClassDatasetGet, "/srv/nas/leaf0\n") // A 读 mountpoint
	f.value(ClassDatasetGet, "yes\n")            // A 效应后的 mounted 读回(写后必观察)
	gate := make(chan struct{})
	var probeCalls atomic.Int32
	o.lstat = func(string) (os.FileInfo, error) {
		if probeCalls.Add(1) == 1 {
			<-gate // A 停在探针里(持锁),让 B 全速跑
		}
		return nil, os.ErrNotExist
	}
	errCh := make(chan error, 2)
	go func() { errCh <- o.MountDataset(context.Background(), "tank/leaf0") }() // A
	deadline := time.Now().Add(5 * time.Second)
	for probeCalls.Load() == 0 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if probeCalls.Load() == 0 {
		t.Fatal("first mount never entered the target probe")
	}
	go func() { errCh <- o.MountDataset(context.Background(), "tank/leaf0") }() // B
	bErr := <-errCh                                                             // A 停在门上,首个收口的必为 B
	close(gate)
	aErr := <-errCh
	if aErr != nil {
		t.Fatalf("first mount: %v", aErr)
	}
	if !errs.Is(bErr, CodePoolBusy) {
		t.Fatalf("second mount err = %v; want typed POOL_BUSY (the serialized gate must deterministically refuse it)", bErr)
	}
	n := 0
	for _, c := range f.calls {
		if c.class == ClassDatasetMount {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("mount effects = %d; want exactly 1", n)
	}
}

// --- 配额 ---

func TestQuotaSetReadback(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")
	f.value(ClassDatasetGet, "1073741824\n")
	limit := int64(1073741824)
	if err := o.QuotaSet(context.Background(), QuotaRequest{Dataset: "tank/leaf0", LimitBytes: &limit}); err != nil {
		t.Fatalf("quota set: %v", err)
	}
	for _, c := range f.calls {
		if c.class == ClassQuotaSet && strings.Join(c.args, " ") != "set quota=1073741824 tank/leaf0" {
			t.Fatalf("quota argv = %v", c.args)
		}
	}
	// 读回漂移 = UNCERTAIN(fake 回放实机「未设」词面 "0":
	// testdata/zfs-get-p-quota-word-forms.txt,不是文档词 "-")。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.value(ClassDatasetGet, "0\n")
	if err := o2.QuotaSet(context.Background(), QuotaRequest{Dataset: "tank/leaf0", LimitBytes: &limit}); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("quota drift err = %v; want OPERATION_UNCERTAIN", err)
	}
	// 移除:none 写入,读回实机未设词面 "0"(zfs get -H -p -o value;
	// OpenZFS 2.3.9 逐字,VM 轮 leg7。旧台账的 "-" 词面不符实机,红测先行更正)。
	o3, f3 := newTestOps(t)
	f3.value(ClassPoolGet, guid1+"\n")
	f3.value(ClassDatasetGet, "0\n")
	if err := o3.QuotaSet(context.Background(), QuotaRequest{Dataset: "tank/leaf0"}); err != nil {
		t.Fatalf("quota remove: %v", err)
	}
	for _, c := range f3.calls {
		if c.class == ClassQuotaSet && strings.Join(c.args, " ") != "set quota=none tank/leaf0" {
			t.Fatalf("quota remove argv = %v", c.args)
		}
	}
	if err := o3.QuotaSet(context.Background(), QuotaRequest{Dataset: "tank/leaf0", LimitBytes: &[]int64{0}[0]}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-positive quota err = %v; want SCHEMA_INVALID", err)
	}
}

func TestSnapshotVerbs(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")                 // 池串行键
	f.value(ClassDatasetGet, "2548276853729527255\n") // ds@snap GUID 读回
	guid, err := o.SnapshotCreate(context.Background(), SnapshotRequest{Dataset: "tank/leaf0", Snapshot: "bak1"})
	if err != nil || guid != "2548276853729527255" {
		t.Fatalf("snapshot create = %q err=%v", guid, err)
	}
	for _, c := range f.calls {
		if c.class == ClassSnapshotCreate && strings.Join(c.args, " ") != "snapshot tank/leaf0@bak1" {
			t.Fatalf("snapshot argv = %v", c.args)
		}
	}
	// gone 复核:销毁后目标读失败。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.fail(ClassDatasetGet, "cannot open 'tank/leaf0@bak1': dataset does not exist")
	if err := o2.SnapshotDestroy(context.Background(), SnapshotRequest{Dataset: "tank/leaf0", Snapshot: "bak1"}); err != nil {
		t.Fatalf("snapshot destroy: %v", err)
	}
}

// --- 替身件 ---

type constMounts struct{ table string }

func (c constMounts) ReadMountTable(context.Context) (string, error) { return c.table, nil }

type fakeDir struct{}

func (fakeDir) Name() string       { return "leaf0" }
func (fakeDir) IsDir() bool        { return true }
func (fakeDir) Size() int64        { return 0 }
func (fakeDir) Mode() os.FileMode  { return 0o755 | os.ModeDir }
func (fakeDir) ModTime() time.Time { return time.Unix(0, 0) }
func (fakeDir) Sys() any           { return nil }

type fakeEntry struct{}

func (fakeEntry) Name() string               { return "placeholder.txt" }
func (fakeEntry) IsDir() bool                { return false }
func (fakeEntry) Type() os.FileMode          { return 0 }
func (fakeEntry) Info() (os.FileInfo, error) { return fakeFile{}, nil }

type fakeFile struct{}

func (fakeFile) Name() string       { return "placeholder.txt" }
func (fakeFile) Size() int64        { return 1 }
func (fakeFile) Mode() os.FileMode  { return 0o644 }
func (fakeFile) ModTime() time.Time { return time.Unix(0, 0) }
func (fakeFile) IsDir() bool        { return false }
func (fakeFile) Sys() any           { return nil }

// TestPoolMemberPathsReadsScopeFromPoolStatus:naslo-yoj9 销毁链的成员
// 作用域读——效应前必须从池自身的成员表解析出稳定引用(名字→成员,
// 不是扫描世界的猜测);非零退出与零成员解析都是 typed OBSERVATION_STALE
// (成员证据不完整即零效应)。
func TestPoolMemberPathsReadsScopeFromPoolStatus(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolStatus, `{"pools":{"tank":{"state":"ONLINE","vdevs":{"tank":{"vdev_type":"root","vdevs":`+
		`{"m":{"vdev_type":"mirror","vdevs":`+
		`{"a":{"vdev_type":"disk","path":"/dev/disk/by-id/a-part1"},`+
		`"b":{"vdev_type":"disk","path":"/dev/disk/by-id/b-part1"}}}}}}}}}`)
	paths, err := o.PoolMemberPaths(context.Background(), "tank")
	if err != nil {
		t.Fatalf("PoolMemberPaths: %v", err)
	}
	if len(paths) != 2 || paths[0] != "/dev/disk/by-id/a-part1" || paths[1] != "/dev/disk/by-id/b-part1" {
		t.Fatalf("paths = %v; want the two disk leaves sorted", paths)
	}
	if got := f.calls[0]; got.class != ClassPoolStatus || len(got.args) != 4 || got.args[0] != "status" {
		t.Fatalf("the member read must go through the status class verbatim, got %+v", got)
	}

	// 非零退出 = typed STALE(不猜成员)。
	o2, f2 := newTestOps(t)
	f2.fail(ClassPoolStatus, "cannot open 'tank': no such pool available")
	if _, err := o2.PoolMemberPaths(context.Background(), "tank"); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("non-zero status exit err = %v; want typed OBSERVATION_STALE", err)
	}

	// 零成员解析(树里没有 disk 叶子)= typed STALE,同上。
	o3, f3 := newTestOps(t)
	f3.value(ClassPoolStatus, `{"pools":{"tank":{"state":"ONLINE","vdevs":{}}}}`)
	if _, err := o3.PoolMemberPaths(context.Background(), "tank"); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("no-disk-leaf err = %v; want typed OBSERVATION_STALE", err)
	}
}

// TestUnmountDatasetReadback(naslo-3a5h 红绿钉):卸载效应后必须读回
// mounted=no 认账(exit 0 不是证据)——与同文件 MountDataset 的
// mounted=yes 读回、SnapshotDestroy/ExportPool 的 gone 复核、QuotaSet
// 的逐字读回同一收据纪律。三腿:读回 no → nil;读回 yes(效应未获观察
// 确认)→ typed UNCERTAIN + PROPERTY_READBACK_DRIFT;读不回(get 失败)
// → typed UNCERTAIN + GUID_UNPROVEN(cause 逐字携带)。修前:直接以
// effect 的 exit 0 结算,零读回。
func TestUnmountDatasetReadback(t *testing.T) {
	dataset := "tank/data"

	t.Run("settles only on the mounted=no read-back", func(t *testing.T) {
		o, f := newTestOps(t)
		f.value(ClassPoolGet, guid1+"\n") // 池锁串行键读
		f.value(ClassDatasetGet, "no\n")  // 效应后的 mounted 读回
		if err := o.UnmountDataset(context.Background(), dataset); err != nil {
			t.Fatalf("unmount: %v", err)
		}
		// 调用序:串行键读 → unmount 效应 → mounted 读回(写后必观察)。
		if len(f.calls) != 3 {
			t.Fatalf("calls = %+v; want pool-key read, unmount effect, mounted read-back", f.calls)
		}
		last := f.calls[2]
		if last.class != ClassDatasetGet || strings.Join(last.args, " ") != "get -H -p -o value mounted "+dataset {
			t.Fatalf("read-back argv = %+v; want the mounted property read", last)
		}
	})

	t.Run("still-mounted read is typed uncertain", func(t *testing.T) {
		o, f := newTestOps(t)
		f.value(ClassPoolGet, guid1+"\n")
		f.value(ClassDatasetGet, "yes\n") // 卸载应答 exit 0 而挂载仍在
		err := o.UnmountDataset(context.Background(), dataset)
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("err = %v; want typed OPERATION_UNCERTAIN (exit 0 is not evidence)", err)
		}
		var pe *errs.Error
		if !errors.As(err, &pe) || pe.Details["reason"] != ReasonPropertyReadbackDrift {
			t.Fatalf("reason = %v; want PROPERTY_READBACK_DRIFT", err)
		}
	})

	t.Run("unreadable read-back is typed uncertain with the cause", func(t *testing.T) {
		o, f := newTestOps(t)
		f.value(ClassPoolGet, guid1+"\n")
		f.fail(ClassDatasetGet, "cannot open 'tank/data': no such dataset")
		err := o.UnmountDataset(context.Background(), dataset)
		if !errs.Is(err, errs.CodeOperationUncertain) {
			t.Fatalf("err = %v; want typed OPERATION_UNCERTAIN (an unprovable read settles nothing)", err)
		}
		var pe *errs.Error
		if !errors.As(err, &pe) || pe.Details["reason"] != ReasonGUIDUnproven {
			t.Fatalf("reason = %v; want GUID_UNPROVEN", err)
		}
	})
}

// --- naslo-b4p6d: 池身份读的 stderr 词形分诊 ---

// TestReadPoolGUIDPermissionDeniedIsNotAbsence(naslo-b4p6d,修前红):
// poolGUIDProbe 修前把一切非零退出二值折叠成 absent——权限类失败与
// 『no such pool』同答,消费方(销毁续作 R3)把未销毁的在役池读成
// 『池效应已落地』。词形分诊后:permission denied 不是缺席证据,typed
// fail-closed 上抛(非 OBSERVATION_STALE)。
func TestReadPoolGUIDPermissionDeniedIsNotAbsence(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': permission denied")
	_, err := o.ReadPoolGUID(context.Background(), "tank")
	if err == nil {
		t.Fatal("permission-denied identity read settled as a value; a failed read proves nothing")
	}
	if errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("permission-denied identity read folded into absence (OBSERVATION_STALE): %v", err)
	}
	// 词形证实的缺席才按缺席上抛(OBSERVATION_STALE)——同词形族对照臂。
	o2, f2 := newTestOps(t)
	f2.fail(ClassPoolGet, "Cannot get properties of tank: no such pool available.")
	if _, err := o2.ReadPoolGUID(context.Background(), "tank"); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("no-such-pool wording err = %v, want OBSERVATION_STALE (the proven absence)", err)
	}
}

// TestReadPoolGUIDUnknownWordingFailClosed(naslo-b4p6d,修前红):未知诊断
// (池损坏/其他 stderr)同样不是缺席证据——缺席词形是唯一放行缺席语义
// 的出口。
func TestReadPoolGUIDUnknownWordingFailClosed(t *testing.T) {
	o, f := newTestOps(t)
	f.fail(ClassPoolGet, "cannot open 'tank': I/O error")
	_, err := o.ReadPoolGUID(context.Background(), "tank")
	if err == nil || errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("unknown-diagnostic identity read err = %v, want a fail-closed typed error (not absence)", err)
	}
}

// TestPoolGUIDProbeAbsenceWordingIsInjectable(naslo-b4p6d):词形判定是
// 显式可注入的纯函数缝——测试可按词形边界驱动三态,生产装配不注入
// (词形常量集中在 absenceWordings 一处,待 VM 腿实证后收紧)。
func TestPoolGUIDProbeAbsenceWordingIsInjectable(t *testing.T) {
	o, f := newTestOps(t)
	o.absenceWording = func(stderr []byte) bool { return true }
	f.fail(ClassPoolGet, "anything at all")
	if _, err := o.ReadPoolGUID(context.Background(), "tank"); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("injected absence wording err = %v, want OBSERVATION_STALE", err)
	}
	o2, f2 := newTestOps(t)
	o2.absenceWording = func([]byte) bool { return false }
	f2.fail(ClassPoolGet, "Cannot get properties of tank: no such pool available.")
	if _, err := o2.ReadPoolGUID(context.Background(), "tank"); err == nil || errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("injected non-absence wording err = %v, want fail-closed (the predicate is the single triage point)", err)
	}
}

// TestAbsenceWordingsMatchRealCapture(naslo-b4p6d):词形常量必须命中实机
// 捕获的缺席族,且不得把权限类/未知诊断读成缺席(fail-closed 兜底)。
func TestAbsenceWordingsMatchRealCapture(t *testing.T) {
	absent := []string{
		"cannot open 'tank': no such pool available",
		"Cannot get properties of tank: no such pool available.",
	}
	for _, s := range absent {
		if !observedPoolAbsence([]byte(s)) {
			t.Fatalf("observedPoolAbsence(%q) = false; the real no-such-pool capture must triage as absence", s)
		}
	}
	failClosed := []string{
		"cannot open 'tank': permission denied",
		"cannot open 'tank': I/O error",
		"internal error: pool metadata is damaged",
		"",
	}
	for _, s := range failClosed {
		if observedPoolAbsence([]byte(s)) {
			t.Fatalf("observedPoolAbsence(%q) = true; a non-absence diagnostic is not presence evidence for either side", s)
		}
	}
}
