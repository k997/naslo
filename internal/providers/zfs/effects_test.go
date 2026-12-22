package zfs

// 效应面钉测(naslo-bene ZFS 放行腿):域聚合端口(storage.
// RedundantCreateEffect)的 zfs 实现——建池 argv(旋钮+cachefile+池根
// fence+拓扑组词)与数据集 noauto 模板经通道投递(替身回放),收据 =
// 池 GUID + 数据集名 + 成员回显;词形闸(布局词/产品池名/挂载点)与
// 构造期 fail-closed(cachefile/ops 缺席)。实机行为证据:2026-10-16
// VM 竖切 zfs-vertical 9/9 PASS(日志 tests/vm/build/zfs-vertical-
// 20261016-202753.log),本测试钉产品装配对同一批 argv 的消费形状。

import (
	"context"
	"errors"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

const testCachefile = "/var/lib/naslo/zfs/cachefile"

// newTestEffects 组装效应面(替身 runner)。
func newTestEffects(t *testing.T) (*AggregateEffects, *fakeRunner) {
	t.Helper()
	o, f := newTestOps(t)
	fx, err := NewAggregateEffects(o, testCachefile)
	if err != nil {
		t.Fatalf("NewAggregateEffects: %v", err)
	}
	return fx, f
}

// zfEffectRequest 是域效应请求的产品形状(域面铸造池名与挂载点)。
func zfEffectRequest() storage.RedundantEffectRequest {
	return storage.RedundantEffectRequest{
		Layout:     storage.LayoutZFSMirror,
		Members:    []string{"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1", "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2"},
		MountPoint: "/srv/spaces/tank",
		PoolName:   "nsl-0123456789abcdef",
	}
}

// TestAggregateEffectsVerticalChain:建池(同名缺席核 + argv 钉死)→
// 建数据集(noauto 模板 + fence 读回)→ 收据(池 GUID 自证、数据集名、
// 成员逐字回显)。
func TestAggregateEffectsVerticalChain(t *testing.T) {
	fx, f := newTestEffects(t)
	// CreatePool:同名缺席核(PoolGet 非零退出 = 观测到缺席)→ 效应
	// (PoolCreate,默认 exit 0)→ GUID 读回。
	f.fail(ClassPoolGet, "Cannot get properties of x: no such pool available.")
	f.value(ClassPoolGet, guid1+"\n")
	// CreateDataset:池串行键读 + canmount fence 读回。
	f.value(ClassPoolGet, guid1+"\n")
	f.value(ClassDatasetGet, "noauto\n")

	receipt, err := fx.CreateRedundant(context.Background(), zfEffectRequest())
	if err != nil {
		t.Fatalf("create redundant: %v", err)
	}
	if receipt.Backend != storage.BackendZFS || receipt.BackendIdentity != guid1 {
		t.Fatalf("receipt = %+v, want backend zfs with the read-back pool guid", receipt)
	}
	if receipt.DeviceRef != "nsl-0123456789abcdef/data" {
		t.Fatalf("receipt dataset = %q, want <minted pool>/data", receipt.DeviceRef)
	}
	if len(receipt.Members) != 2 || receipt.Members[0] != zfEffectRequest().Members[0] {
		t.Fatalf("receipt members = %v, want the request members verbatim", receipt.Members)
	}
	// 建池 argv:旋钮 + 受控 cachefile + 池根 fence + mirror 组词 + 成员
	// (VM 轮 leg2 逐字模板)。
	for _, c := range f.calls {
		if c.class != ClassPoolCreate {
			continue
		}
		joined := strings.Join(c.args, " ")
		for _, must := range []string{
			"-o autoexpand=off", "-o autoreplace=off", "-o autotrim=off",
			"-o cachefile=" + testCachefile,
			"-O canmount=off", "-O mountpoint=none",
			"nsl-0123456789abcdef", "mirror",
			"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1",
			"/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2",
		} {
			if !strings.Contains(joined, must) {
				t.Fatalf("pool create argv missing %q: %v", must, c.args)
			}
		}
		if strings.Contains(joined, " -f") {
			t.Fatalf("pool create argv must carry no force flag: %v", c.args)
		}
	}
	// 数据集 argv:noauto 模板 + 受控挂载点(VM 轮 leg3 逐字模板)。
	for _, c := range f.calls {
		if c.class != ClassDatasetCreate {
			continue
		}
		joined := strings.Join(c.args, " ")
		for _, must := range []string{"-o canmount=noauto", "-o mountpoint=/srv/spaces/tank",
			"-o sharenfs=off", "-o sharesmb=off", "-o devices=off", "-o setuid=off",
			"-o acltype=posix", "-o xattr=sa", "nsl-0123456789abcdef/data"} {
			if !strings.Contains(joined, must) {
				t.Fatalf("dataset create argv missing %q: %v", must, c.args)
			}
		}
	}
}

// TestAggregateEffectsWordFormGates:词形闸——布局词外/零成员/池名非
// 产品铸造词形/挂载点非绝对路径,全部 SCHEMA_INVALID、零效应。
func TestAggregateEffectsWordFormGates(t *testing.T) {
	fx, _ := newTestEffects(t)
	refuse := func(name string, mutate func(*storage.RedundantEffectRequest)) {
		t.Helper()
		req := zfEffectRequest()
		mutate(&req)
		if _, err := fx.CreateRedundant(context.Background(), req); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
	refuse("layout outside zfs", func(r *storage.RedundantEffectRequest) { r.Layout = storage.LayoutBtrfsRAID1 })
	refuse("no members", func(r *storage.RedundantEffectRequest) { r.Members = nil })
	refuse("client-shaped pool name", func(r *storage.RedundantEffectRequest) { r.PoolName = "tank" })
	refuse("relative mount point", func(r *storage.RedundantEffectRequest) { r.MountPoint = "srv/rel" })
}

// TestAggregateEffectsConstructionFailsClosed:ops/cachefile 缺席 = 部署
// 错误,构造期 typed INTERNAL(受控 cachefile 必需——池永不进系统全局
// zpool.cache,doc.go 裁决)。
func TestAggregateEffectsConstructionFailsClosed(t *testing.T) {
	o, _ := newTestOps(t)
	if _, err := NewAggregateEffects(nil, testCachefile); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil ops err = %v, want INTERNAL", err)
	}
	if _, err := NewAggregateEffects(o, ""); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty cachefile err = %v, want INTERNAL", err)
	}
	if _, err := NewAggregateEffects(o, "relative/zfs.cache"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("relative cachefile err = %v, want INTERNAL", err)
	}
}

// TestNewOpsViaRequiresChannel:通道缺席 = 部署错误,typed INTERNAL。
func TestNewOpsViaRequiresChannel(t *testing.T) {
	if _, err := NewOpsVia(nil, constMounts{table: ""}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil channel err = %v, want INTERNAL", err)
	}
}

// TestMountDatasetMountedReadback:挂载动词的写后必观察——exit 0 而
// mounted 读回不认账 = OPERATION_UNCERTAIN(先观察,绝不结算);读回
// 失败同样 UNCERTAIN。
func TestMountDatasetMountedReadback(t *testing.T) {
	o, f := newTestOps(t)
	f.value(ClassPoolGet, guid1+"\n")            // 串行键读
	f.value(ClassDatasetGet, "/srv/nas/leaf0\n") // mountpoint 读
	f.value(ClassDatasetGet, "no\n")             // mounted 读回:漂移
	err := o.MountDataset(context.Background(), "tank/leaf0")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("mount drift err = %v, want OPERATION_UNCERTAIN", err)
	}
	var e *errs.Error
	if !errsAs(err, &e) || e.Details["reason"] != ReasonPropertyReadbackDrift {
		t.Fatalf("drift reason = %+v, want PROPERTY_READBACK_DRIFT", e)
	}
	// 读回失败(传输层)= 同样 UNCERTAIN(GUIDUnproven)。
	o2, f2 := newTestOps(t)
	f2.value(ClassPoolGet, guid1+"\n")
	f2.value(ClassDatasetGet, "/srv/nas/leaf0\n")
	f2.fail(ClassDatasetGet, "transport exploded")
	err = o2.MountDataset(context.Background(), "tank/leaf0")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("unreadable mounted err = %v, want OPERATION_UNCERTAIN", err)
	}
}

// errsAs 包一层 errors.As(测试可读性)。
func errsAs(err error, target **errs.Error) bool { return errors.As(err, target) }

// TestBootOpsAdapterPassesIdentityBoundImport(naslo-hrw3):boot 域端口
// 适配逐字透传——身份读回原样、导入请求(名字+期望 GUID+成员白名单+
// 受控 cachefile)逐字段进 ImportPoolRequest,收据 GUID 原样返回;适配
// 层零判定零缓存(判定全在动词面,ImportPool 法系钉测在 ops_test.go)。
func TestBootOpsAdapterPassesIdentityBoundImport(t *testing.T) {
	o, f := newTestOps(t)
	boot, err := NewBootOps(o, "/var/lib/nasd/zfs/cachefile")
	if err != nil {
		t.Fatalf("NewBootOps: %v", err)
	}
	// 身份读:在场值原样透传。
	f.value(ClassPoolGet, guid2+"\n")
	guid, err := boot.ReadPoolGUID(context.Background(), "tank")
	if err != nil || guid != guid2 {
		t.Fatalf("ReadPoolGUID = (%q,%v), want (%q,nil)", guid, err, guid2)
	}
	// 导入:未导入核缺席 → -N 导入 → GUID 认账 → fence 全 no。
	f.fail(ClassPoolGet, "cannot open 'tank': no such pool available")
	f.value(ClassPoolGet, guid2+"\n")
	f.resp[ClassDatasetList] = []fakeResp{{res: executil.Result{ExitCode: 0, Stdout: []byte(
		"tank\tno\toff\tnone\ntank/leaf0\tno\tnoauto\t/srv/nas/leaf0\n")}}}
	imported, err := boot.ImportPool(context.Background(), "tank", guid2, []string{byID(1), byID(2)})
	if err != nil {
		t.Fatalf("ImportPool: %v", err)
	}
	if imported != guid2 {
		t.Fatalf("imported GUID = %q, want receipt verbatim", imported)
	}
	var importCall *fakeCall
	for i := range f.calls {
		if f.calls[i].class == ClassPoolImport {
			importCall = &f.calls[i]
		}
	}
	if importCall == nil {
		t.Fatal("no import effect call recorded")
	}
	// cachefile 与成员白名单逐字进 argv(-o cachefile= + -d 节点)。
	sawCache, sawMember := false, false
	for i, a := range importCall.args {
		if a == "-o" && i+1 < len(importCall.args) && importCall.args[i+1] == "cachefile=/var/lib/nasd/zfs/cachefile" {
			sawCache = true
		}
		if a == "-d" && i+1 < len(importCall.args) && importCall.args[i+1] == byID(1)+"-part1" {
			sawMember = true
		}
	}
	if !sawCache || !sawMember {
		t.Fatalf("import argv = %v, want pinned cachefile and member allowlist node", importCall.args)
	}
	// 导入拒绝(收据 GUID 异)逐字上抛,不二次包装。
	o2, f2 := newTestOps(t)
	boot2, err := NewBootOps(o2, "/var/lib/nasd/zfs/cachefile")
	if err != nil {
		t.Fatalf("NewBootOps: %v", err)
	}
	f2.fail(ClassPoolGet, "cannot open 'tank': no such pool available")
	f2.value(ClassPoolGet, guid1+"\n") // 读回 ≠ 期望
	if _, err := boot2.ImportPool(context.Background(), "tank", guid2, []string{byID(1)}); !errs.Is(err, CodePoolIdentityMismatch) {
		t.Fatalf("foreign-GUID import err = %v, want POOL_IDENTITY_MISMATCH verbatim", err)
	}
}

// TestBootOpsConstructionFailsClosed:ops 缺席/cachefile 词形不符 =
// 部署错误,typed INTERNAL(NewAggregateEffects 同形)。
func TestBootOpsConstructionFailsClosed(t *testing.T) {
	o, _ := newTestOps(t)
	if _, err := NewBootOps(nil, "/var/lib/nasd/zfs/cachefile"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil ops err = %v, want INTERNAL", err)
	}
	if _, err := NewBootOps(o, "zfs/cachefile"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("relative cachefile err = %v, want INTERNAL", err)
	}
}
