package storage_test

// mergerfs 聚合创建链的域级竖切(naslo-bene):分支既有目录的独立写前
// 观察腿(typed MERGERFS_BRANCH_* 词表)→ 聚合挂载效应(恰好一次,产品
// 铸造 fsname)→ 收据核算 → 台账 + PENDING 挂载意图 → fstab 结算(探针
// fuse.mergerfs 腿)。零真挂载:效应/mountinfo/fstab/helper 命令面全部
// 注入替身;真机竖切(naslo-a,mergerfs 2.40.2-5 + fuse3)归 tests/vm 腿,
// 2026-10-16 VERDICT PASS 4/4(30 断言)在案。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// mfFSNamePattern 是产品铸造 fsname 的词形("mfs-"+16 hex;与
// providers/mergerfs ValidFSName 同源独立拼写——跨包不互 import)。
var mfFSNamePattern = regexp.MustCompile(`^mfs-[0-9a-f]{16}$`)

// mfChainEffect 是聚合效应替身:按请求渲染收据(与真实 AggregateEffects
// 的自证形态同构——身份 = 请求 fsname,成员 = 请求分支,引用 = 分支表)。
type mfChainEffect struct {
	calls int
	reqs  []storage.RedundantEffectRequest
	// err 模拟效应失败(逐字上抛,零台账)。
	err error
	// dropBranch 模拟收据少报一个分支(核算拒绝钉测)。
	dropBranch string
}

func (f *mfChainEffect) CreateRedundant(_ context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	f.calls++
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return storage.RedundantCreateReceipt{}, f.err
	}
	members := make([]string, 0, len(req.Members))
	for _, m := range req.Members {
		if m == f.dropBranch {
			continue
		}
		members = append(members, m)
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendMergerfs,
		Layout:          req.Layout,
		BackendIdentity: req.FSName,
		DeviceRef:       strings.Join(req.Members, ":"),
		Members:         members,
	}, nil
}

// mfChainTable 是挂载表替身:效应捕获到 fsname 之后渲染产品词形条目
// (fstype=fuse.mergerfs + source=fsname,VM 实机钉死形态);效应前的
// 世界(结算腿不因效应前观察误判)回放 before。
type mfChainTable struct {
	effect     *mfChainEffect
	mountPoint string
	before     string
}

func (f mfChainTable) ReadMountTable(_ context.Context) (string, error) {
	if len(f.effect.reqs) > 0 && f.effect.reqs[0].FSName != "" {
		return "22 1 254:2 / / rw - ext4 /dev/root rw\n" +
			"24 1 0:80 / " + f.mountPoint + " rw - fuse.mergerfs " + f.effect.reqs[0].FSName +
			" rw,user_id=0,group_id=0,default_permissions,allow_other\n", nil
	}
	return f.before, nil
}

// mfAssemble 组装 mergerfs 创建链:真实临时目录作分支与挂载点(写前
// 观察腿与结算探针的 stat 缝走真实 os.Stat),挂载根 = 挂载点父目录。
func mfAssemble(t *testing.T, effect *mfChainEffect, table *mfChainTable, mountPoint string) (*storage.RedundantSpaceCreator, rdHarness) {
	t.Helper()
	db := vtDB(t)
	caller := &vtCaller{}
	creator, err := storage.NewRedundantSpaceCreator(db, &vtScanSource{scans: []*storage.CommittedScan{rdBlankScan()}},
		effect, &vtFormat{}, vtRefs{}, &vtInvalidator{},
		storage.MountApplyOptions{
			FSTabPath:          "/etc/fstab",
			Reader:             table,
			SpacesMountRoot:    filepath.Dir(mountPoint),
			MountpointOwnerUID: &testMountpointOwnerUID,
			MountpointOwnerGID: &testMountpointOwnerGID,
			StatTarget:         os.Stat,
			ReadFstab:          vtFstab("# user row\n/dev/sdz9 /srv/other xfs defaults 0 0\n"),
			Caller:             caller,
			Stale:              &vtInvalidator{},
		},
		vtNoNestedMounts)
	if err != nil {
		t.Fatalf("assemble mergerfs creator: %v", err)
	}
	return creator, rdHarness{db: db, scans: &vtScanSource{scans: []*storage.CommittedScan{rdBlankScan()}},
		effect: nil, format: &vtFormat{}, caller: caller}
}

// mfWorld 造真实分支目录与挂载点(分支在挂载根之外——聚合的是既有
// 文件树,不是产品挂载根内的产品物)。
func mfWorld(t *testing.T) (branches []string, mountPoint string) {
	t.Helper()
	branchRoot := t.TempDir()
	for _, b := range []string{"b0", "b1"} {
		dir := filepath.Join(branchRoot, b)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		branches = append(branches, dir)
	}
	root := t.TempDir()
	mountPoint = filepath.Join(root, "agg")
	if err := os.Mkdir(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	return branches, mountPoint
}

func mfRequest(branches []string, mountPoint string) storage.CreateRedundantSpaceRequest {
	return storage.CreateRedundantSpaceRequest{
		Name:       "agg",
		Layout:     storage.LayoutMergerfsAgg,
		Branches:   branches,
		MountPoint: mountPoint,
		Actor:      "usr-operator",
	}
}

func TestMergerfsAggVerticalChain(t *testing.T) {
	ctx := context.Background()
	branches, mountPoint := mfWorld(t)
	effect := &mfChainEffect{}
	table := &mfChainTable{effect: effect, mountPoint: mountPoint,
		before: "22 1 254:2 / / rw - ext4 /dev/root rw\n"}
	creator, h := mfAssemble(t, effect, table, mountPoint)

	out, err := creator.Create(ctx, mfRequest(branches, mountPoint))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// 效应恰好一次,请求形态:布局词/分支表(按请求序)/挂载点/产品铸造
	// 身份(mfs-+16 hex;收据、挂载 argv、fstab 选项三处同词)。
	if effect.calls != 1 {
		t.Fatalf("effect calls = %d, want exactly 1", effect.calls)
	}
	req := effect.reqs[0]
	if req.Layout != storage.LayoutMergerfsAgg || req.MountPoint != mountPoint {
		t.Fatalf("effect request layout/mountPoint = %s/%s, want %s/%s",
			req.Layout, req.MountPoint, storage.LayoutMergerfsAgg, mountPoint)
	}
	if strings.Join(req.Members, ",") != strings.Join(branches, ",") {
		t.Fatalf("effect members = %v, want branches %v", req.Members, branches)
	}
	if !mfFSNamePattern.MatchString(req.FSName) {
		t.Fatalf("minted fsname %q is outside the product word form (mfs-+16 hex)", req.FSName)
	}
	fsname := req.FSName
	// 台账:空间 managed、绑定携带 fsname(聚合的后端身份,provider=mergerfs)、
	// 挂载记录 APPLIED(fuse.mergerfs 腿探针直接取得证据 → fstab.add → CAS)。
	if out.Space.Name != "agg" || out.Space.Management != storage.ManagementManaged {
		t.Fatalf("space = %+v, want managed agg", out.Space)
	}
	if out.Binding.Provider != storage.BackendMergerfs || out.Binding.FsUUID != fsname {
		t.Fatalf("binding = %+v, want provider mergerfs fs_uuid %s", out.Binding, fsname)
	}
	if out.Mount.State != storage.MountStateApplied || out.Mount.FSType != storage.MergerfsFSType ||
		out.Mount.Device != strings.Join(branches, ":") ||
		out.Mount.Options != "allow_other,default_permissions,fsname="+fsname {
		t.Fatalf("mount record = %+v, want APPLIED fuse.mergerfs on the branch table with the product options", out.Mount)
	}
	if out.FstabBackupPath == "" {
		t.Fatal("fstab backup path is empty: the settle leg did not answer")
	}
	if out.Receipt.BackendIdentity != fsname {
		t.Fatalf("receipt identity = %q, want the minted fsname", out.Receipt.BackendIdentity)
	}
	// 挂载效应不经 mount.add 补挂(mergerfs 的挂载是 Provider 动词):
	// helper 命令面恰好一次 fstab.add。
	if strings.Join(h.caller.actions, ",") != "fstab.add" {
		t.Fatalf("helper actions = %v, want exactly [fstab.add] (no mount.add re-drive)", h.caller.actions)
	}
	// 审计:storage.create 恰好一条,身份语义 identity_kind=mergerfs.fsname。
	var n int
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM audit_events WHERE action = ?`, audit.ActionStorageCreate).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	if n != 1 {
		t.Fatalf("audit rows for storage.create = %d, want exactly 1", n)
	}
	var details string
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT details_json FROM audit_events WHERE action = ?`, audit.ActionStorageCreate).Scan(&details)
	}); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	for _, fact := range []string{"mergerfs", storage.LayoutMergerfsAgg, "identity_kind", "mergerfs.fsname", fsname} {
		if !strings.Contains(details, fact) {
			t.Fatalf("audit details = %q, want the receipt fact %q", details, fact)
		}
	}
}

func TestMergerfsRequestWordFormRefusals(t *testing.T) {
	ctx := context.Background()
	branches, mountPoint := mfWorld(t)
	newChain := func(t *testing.T) (*storage.RedundantSpaceCreator, *mfChainEffect) {
		t.Helper()
		effect := &mfChainEffect{}
		table := &mfChainTable{effect: effect, mountPoint: mountPoint}
		creator, _ := mfAssemble(t, effect, table, mountPoint)
		return creator, effect
	}
	negatives := []struct {
		name string
		mut  func(*storage.CreateRedundantSpaceRequest)
	}{
		{"member disks submitted", func(r *storage.CreateRedundantSpaceRequest) {
			r.Members = []storage.RedundantMemberSpec{{DeviceRef: "/dev/sda"}}
		}},
		{"fsType submitted", func(r *storage.CreateRedundantSpaceRequest) { r.FSType = "ext4" }},
		{"options submitted", func(r *storage.CreateRedundantSpaceRequest) { r.MountOptions = "rw" }},
		{"no branches", func(r *storage.CreateRedundantSpaceRequest) { r.Branches = nil }},
		{"single branch below the layout minimum", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = branches[:1]
		}},
		{"duplicate branch", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], branches[0]}
		}},
		{"relative branch", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], "srv/relative"}
		}},
		{"unnormalized branch", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], branches[1] + "/"}
		}},
		{"dot-dot segment branch", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], branches[1] + "/.."}
		}},
		{"whitespace branch", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], "/srv/has space"}
		}},
		{"colon branch (branch-table separator)", func(r *storage.CreateRedundantSpaceRequest) {
			r.Branches = []string{branches[0], "/srv/has:colon"}
		}},
		{"unknown layout word", func(r *storage.CreateRedundantSpaceRequest) {
			r.Layout = "MERGERFS_AGGREGATE_X"
		}},
	}
	for _, c := range negatives {
		t.Run(c.name, func(t *testing.T) {
			creator, effect := newChain(t)
			req := mfRequest(branches, mountPoint)
			c.mut(&req)
			_, err := creator.Create(ctx, req)
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("err = %v, want typed SCHEMA_INVALID", err)
			}
			if effect.calls != 0 {
				t.Fatalf("word-form refusal reached the effect: %d calls", effect.calls)
			}
		})
	}
}

func TestMergerfsBranchObservationLegFailsClosed(t *testing.T) {
	ctx := context.Background()
	branches, mountPoint := mfWorld(t)
	// 分支观察不出(缺席) = typed DEPENDENCY_BLOCKED + 专用 reason 词,
	// 零效应零台账——mergerfs 对缺分支的真实回答(建目录还是拒绝)不冒充
	// 为已钉死语义。
	effect := &mfChainEffect{}
	table := &mfChainTable{effect: effect, mountPoint: mountPoint}
	creator, h := mfAssemble(t, effect, table, mountPoint)
	req := mfRequest(branches, mountPoint)
	req.Branches = append(branches, filepath.Join(filepath.Dir(branches[0]), "missing"))
	_, err := creator.Create(ctx, req)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("missing branch err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if e.Details["reason"] != storage.ReasonMergerfsBranchUnobservable {
		t.Fatalf("reason = %v, want %s", e.Details["reason"], storage.ReasonMergerfsBranchUnobservable)
	}
	if effect.calls != 0 {
		t.Fatalf("unobservable branch reached the effect: %d calls", effect.calls)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 0 {
		t.Fatalf("refusal must leave zero ledger rows: %+v", spaces)
	}
	// 分支存在但不是目录 = NOT_DIRECTORY,零效应。
	fileBranch := filepath.Join(filepath.Dir(branches[0]), "notadir")
	if err := os.WriteFile(fileBranch, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	effect2 := &mfChainEffect{}
	table2 := &mfChainTable{effect: effect2, mountPoint: mountPoint}
	creator2, _ := mfAssemble(t, effect2, table2, mountPoint)
	req2 := mfRequest(branches, mountPoint)
	req2.Branches = []string{branches[0], fileBranch}
	_, err = creator2.Create(ctx, req2)
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked ||
		e.Details["reason"] != storage.ReasonMergerfsBranchNotDirectory {
		t.Fatalf("file branch err = %v, want DEPENDENCY_BLOCKED/%s", err, storage.ReasonMergerfsBranchNotDirectory)
	}
	if effect2.calls != 0 {
		t.Fatalf("non-directory branch reached the effect: %d calls", effect2.calls)
	}
}

func TestMergerfsEffectFailureLeavesZeroLedger(t *testing.T) {
	ctx := context.Background()
	branches, mountPoint := mfWorld(t)
	// 效应失败(任何形态:确定性拒绝/结果不明)逐字上抛,零台账行——
	// 重试经完整创建流显式重发,绝不半落账。
	effect := &mfChainEffect{err: errs.E(errs.CodeOperationUncertain,
		"mergerfs: mount exited 0 but the mount table carries no entry")}
	table := &mfChainTable{effect: effect, mountPoint: mountPoint}
	creator, h := mfAssemble(t, effect, table, mountPoint)
	_, err := creator.Create(ctx, mfRequest(branches, mountPoint))
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("effect failure err = %v, want verbatim passthrough", err)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 0 {
		t.Fatalf("failed effect must leave zero ledger rows: %+v", spaces)
	}
}

func TestMergerfsPartialReceiptIsRefusedZeroLedger(t *testing.T) {
	ctx := context.Background()
	branches, mountPoint := mfWorld(t)
	// 收据少报分支 = 效应结果不可信:typed INTERNAL 拒绝落账(效应可能
	// 已发生,聚合的实际状态留给下一次闸判定;绝不结算部分聚合)。
	effect := &mfChainEffect{dropBranch: branches[1]}
	table := &mfChainTable{effect: effect, mountPoint: mountPoint}
	creator, h := mfAssemble(t, effect, table, mountPoint)
	_, err := creator.Create(ctx, mfRequest(branches, mountPoint))
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("partial receipt err = %v, want typed INTERNAL", err)
	}
	spaces, err := storage.ListSpaces(ctx, h.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 0 {
		t.Fatalf("refused receipt must leave zero ledger rows: %+v", spaces)
	}
}
