package files

// dupefind_fclones_test.go — fclones 优先引擎钉测(naslo-8youc;裁决
// naslo-0eo84)。
//
// 纪律 9 硬门:JSON 词形与 spawn 参数均为 0.35.0 实测钉死(2026-11-17);
// 竖切腿用真实二进制实跑(无二进制宿主诚实 skip 带原因,绝不凭文档钉)。
// 取消三态腿与解析映射腿用假二进制/固定样本驱动,任何宿主都能跑。
import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// newDupefindFixtureWithFclones 是 fclones 引擎变体夹具(Config.FclonesPath
// 注入——引擎选择是装配职责,测试即装配)。
func newDupefindFixtureWithFclones(t *testing.T, binaryPath string) *dupefindFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	dirs := map[string]string{
		dupefindRootA: t.TempDir(),
		dupefindRootB: t.TempDir(),
	}
	roots := dupefindMapResolver{dupefindRootA: dirs[dupefindRootA], dupefindRootB: dirs[dupefindRootB]}
	svc, err := newService(db, Config{
		Roots: roots,
		Authorizer: dupefindStubAuthorizer{
			known: map[string]bool{dupefindRootA: true, dupefindRootB: true},
		},
		Auditor:     txAuditEmitter{},
		FclonesPath: binaryPath,
	})
	if err != nil {
		t.Fatalf("newService(fclones): %v", err)
	}
	f := &dupefindFixture{t: t, db: db, svc: svc, roots: roots, dirs: dirs,
		deny: map[string]bool{}}
	f.runner = operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(f.runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := svc.RegisterDupefindKind(f.runner); err != nil {
		t.Fatalf("RegisterDupefindKind: %v", err)
	}
	return f
}

// fakeFclonesScript 写一个最小假二进制:--version 预检通过,group 调用
// sleep 到被 kill(cancel/deadline 三态腿的确定性宿主,不依赖真 fclones)。
func fakeFclonesScript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fclones-fake")
	script := "#!/bin/sh\n" +
		`if [ "$1" = "--version" ]; then echo "fake-fclones 0.0.0-test"; exit 0; fi` + "\n" +
		"sleep 30\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake fclones: %v", err)
	}
	return path
}

// TestDupefindFclonesPrecheckRefused:注入存在但不能运行的二进制(--version
// 非零退出)→ 构造期 typed 拒——跑不起来的二进制绝不当可用引擎(fail-closed)。
func TestDupefindFclonesPrecheckRefused(t *testing.T) {
	db := testutil.OpenControlClone(t)
	roots := dupefindMapResolver{dupefindRootA: t.TempDir()}
	_, err := newService(db, Config{
		Roots:       roots,
		Authorizer:  dupefindStubAuthorizer{known: map[string]bool{dupefindRootA: true}},
		Auditor:     txAuditEmitter{},
		FclonesPath: "/bin/false",
	})
	if err == nil {
		t.Fatal("precheck must refuse a binary that cannot run")
	}
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("want typed precheck refusal, got %v", err)
	}
}

// TestDupefindFclonesDeadlineInterrupted:预算 deadline kill → interrupted
// 行(裁决③:无增量报告,部分证据不可解析;与 cancelled 严格分词)。
func TestDupefindFclonesDeadlineInterrupted(t *testing.T) {
	f := newDupefindFixtureWithFclones(t, fakeFclonesScript(t)).withDupefindRunner()
	f.write(dupefindRootA, "a.bin", "payload", time.Time{})

	op, err := f.svc.SubmitDupefindScan(f.t.Context(), DupefindRequest{
		Principal: "alice",
		RootIDs:   []string{dupefindRootA},
		Budget:    &DupefindBudget{DeadlineMs: 300},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	got := f.waitDupefind(op.ID)
	if got.State != operation.StateInterrupted {
		t.Fatalf("deadline kill must settle interrupted, got %s (error=%s)", got.State, got.ErrorMessage)
	}
}

// TestDupefindFclonesCancelCancelled:用户取消 → kill → cancelled(与
// interrupted 严格分词;Runner 统一取消语义)。
func TestDupefindFclonesCancelCancelled(t *testing.T) {
	f := newDupefindFixtureWithFclones(t, fakeFclonesScript(t)).withDupefindRunner()
	f.write(dupefindRootA, "a.bin", "payload", time.Time{})

	op, err := f.svc.SubmitDupefindScan(f.t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := f.runner.Cancel(f.t.Context(), op.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	got := f.waitDupefind(op.ID)
	if got.State != operation.StateCancelled {
		t.Fatalf("user cancel must settle cancelled, got %s", got.State)
	}
}

// TestDupefindFclonesReportSettleShape 是解析映射钉测(固定 0.35.0 实测
// 样本,无二进制依赖,任何宿主跑):prefix 归属、外路径剔除、剔除后不成
// 组、组序尺寸降序、version/counters 词形。
func TestDupefindFclonesReportSettleShape(t *testing.T) {
	f := newDupefindFixture(t)
	ctx := f.t.Context()
	hostA := f.dirs[dupefindRootA]
	hostB := f.dirs[dupefindRootB]
	// 成员文件真实存在(补 stat 腿要 lstat 到)。
	f.write(dupefindRootA, "big1.bin", strings.Repeat("A", 60), time.Unix(1000, 0))
	f.write(dupefindRootB, "big2.bin", strings.Repeat("A", 60), time.Unix(500, 0))
	f.write(dupefindRootA, "sub/big3.bin", strings.Repeat("A", 60), time.Unix(2000, 0))
	f.write(dupefindRootA, "small1.bin", strings.Repeat("B", 40), time.Unix(0, 0))
	f.write(dupefindRootB, "small2.bin", strings.Repeat("B", 40), time.Unix(0, 0))

	hashBig := dupefindSHA(strings.Repeat("A", 60))
	hashSmall := dupefindSHA(strings.Repeat("B", 40))
	outside := filepath.Join(t.TempDir(), "x.bin")
	report := fmt.Sprintf(`{"header":{"version":"0.35.0","stats":{"group_count":3,
		"total_file_count":8,"total_file_size":400,
		"redundant_file_count":4,"redundant_file_size":140}},
		"groups":[
		{"file_len":40,"file_hash":%[1]q,"files":[%[2]q,%[3]q]},
		{"file_len":60,"file_hash":%[4]q,"files":[%[5]q,%[6]q,%[7]q,%[8]q]}]}`,
		hashSmall,
		filepath.Join(hostA, "small1.bin"), filepath.Join(hostB, "small2.bin"),
		hashBig,
		filepath.Join(hostA, "big1.bin"), filepath.Join(hostB, "big2.bin"),
		filepath.Join(hostA, "sub", "big3.bin"), // 同根嵌套段,合法成员
		outside)                                 // 外路径:剔除,该组剩 3 ≥2 仍成组

	rootByHost := map[string]string{hostA: dupefindRootA, hostB: dupefindRootB}
	res := DupefindResult{}
	op := operation.Operation{ID: "scan-test"}
	if err := f.svc.dupefindFclonesSettle(ctx, op, []byte(report), rootByHost, &res); err != nil {
		t.Fatalf("settle: %v", err)
	}
	// Engine 由 scan 腿填写;settle 直调路径只证 version 词形(竖切腿证
	// 完整 engine 词形)。
	if res.FclonesVersion != "0.35.0" {
		t.Fatalf("fclonesVersion = %q, want the report version word", res.FclonesVersion)
	}
	if res.FilesWalked != 8 {
		t.Fatalf("filesWalked = %d, want header.stats total_file_count 8", res.FilesWalked)
	}
	if res.GroupsFound != 2 {
		t.Fatalf("groupsFound = %d, want 2 (60-byte group first, 40-byte second)", res.GroupsFound)
	}
	if res.WastedBytes != 60*2+40*1 {
		t.Fatalf("wastedBytes = %d, want %d", res.WastedBytes, 60*2+40*1)
	}
	if res.FclonesSkipped != 1 {
		t.Fatalf("fclonesSkipped = %d, want 1 (outside-root path)", res.FclonesSkipped)
	}
	// 组序:尺寸降序——seq1 = 60 字节组(直调 settle 无 operations 行,
	// 属主门读面不可用:台账直读,测试同包)。
	groups, _, err := f.svc.dupefind.listGroups(ctx, op.ID, 0, 10)
	if err != nil {
		t.Fatalf("groups read: %v", err)
	}
	if len(groups) != 2 || groups[0].Size != 60 || groups[1].Size != 40 {
		t.Fatalf("group order/size = %+v", groups)
	}
	// keepSeq:60 字节组最旧 mtime 是 rootB(big2 @500)。
	members, _, err := f.svc.dupefind.listMembers(ctx, op.ID, groups[0].Seq, 0, 10)
	if err != nil {
		t.Fatalf("members read: %v", err)
	}
	if len(members) != 3 {
		t.Fatalf("big group members = %d, want 3 (outside path excluded)", len(members))
	}
	if got := members[groups[0].KeepSeq-1]; got.RootID != dupefindRootB {
		t.Fatalf("keepSeq points at %s, want the oldest-mtime rootB member", got.RootID)
	}
}

// TestDupefindFclonesEngineVertical 是竖切腿(纪律 9):真实 fclones 二进制
// 与自研引擎跑同一布局,组 digest 集合与 keepSeq 必须等价——引擎可替换而
// 报告语义不变。无二进制宿主诚实 skip(绝不凭文档钉词形)。
func TestDupefindFclonesEngineVertical(t *testing.T) {
	binary := DetectFclones()
	if binary == "" {
		t.Skip("fclones binary not available on this host; vertical shape is pinned only where installed (纪律 9)")
	}
	t.Logf("vertical leg runs real engine: %s", binary)

	type groupShape struct {
		digest   string
		size     int64
		members  int
		keepRoot string
	}
	runCase := func(f *dupefindFixture) []groupShape {
		f.withDupefindRunner()
		contentX := f.dupefindLayout()
		op, err := f.svc.SubmitDupefindScan(f.t.Context(), DupefindRequest{
			Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
		})
		if err != nil {
			f.t.Fatalf("submit: %v", err)
		}
		got := f.waitDupefind(op.ID)
		if got.State != operation.StateSucceeded {
			f.t.Fatalf("scan state = %s (error=%s)", got.State, got.ErrorMessage)
		}
		ctx := f.t.Context()
		groups, _, err := f.svc.DupefindScanGroups(ctx, "alice", true, op.ID, 0, 100)
		if err != nil {
			f.t.Fatalf("groups: %v", err)
		}
		out := make([]groupShape, 0, len(groups))
		for _, g := range groups {
			members, _, err := f.svc.DupefindScanMembers(ctx, "alice", true, op.ID, g.Seq, 0, 100)
			if err != nil {
				f.t.Fatalf("members: %v", err)
			}
			shape := groupShape{digest: g.Digest, size: g.Size, members: len(members)}
			if g.KeepSeq >= 1 && g.KeepSeq <= int64(len(members)) {
				shape.keepRoot = members[g.KeepSeq-1].RootID
			}
			out = append(out, shape)
		}
		if len(out) == 0 {
			f.t.Fatal("expected at least one duplicate group")
		}
		wantDigest := dupefindSHA(contentX)
		found := false
		for _, g := range out {
			if g.digest == wantDigest {
				found = true
			}
		}
		if !found {
			f.t.Fatalf("expected the X-content group (digest %s) in %v", wantDigest, out)
		}
		return out
	}

	builtin := runCase(newDupefindFixture(t))
	fclones := runCase(newDupefindFixtureWithFclones(t, binary))
	// 组集合语义比较(同尺寸组在两引擎的完成序可能不同——排序并列不是
	// 契约;digest 集合、每组成员数与 keepSeq 归属才是)。
	sortGroupShapes := func(in []groupShape) []groupShape {
		out := append([]groupShape(nil), in...)
		for i := 1; i < len(out); i++ {
			for j := i; j > 0 && out[j].digest < out[j-1].digest; j-- {
				out[j], out[j-1] = out[j-1], out[j]
			}
		}
		return out
	}
	a, b := sortGroupShapes(builtin), sortGroupShapes(fclones)
	if len(a) != len(b) {
		t.Fatalf("engine group counts differ: builtin=%d fclones=%d", len(a), len(b))
	}
	for i := range a {
		if a[i].digest != b[i].digest || a[i].size != b[i].size || a[i].members != b[i].members {
			t.Fatalf("group %d differs: builtin=%+v fclones=%+v", i, a[i], b[i])
		}
		if a[i].keepRoot != b[i].keepRoot {
			t.Fatalf("group %d keepSeq root differs: builtin=%s fclones=%s", i, a[i].keepRoot, b[i].keepRoot)
		}
	}
}

// 编译期引用守卫(errors 在假二进制腿的 runner.Cancel 错误面使用)。
var _ = errors.Is
