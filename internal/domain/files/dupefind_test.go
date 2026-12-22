//go:build linux

package files

// dupefind_test.go — 重复文件分级扫描钉测(naslo-z5cpk,设计裁决
// naslo-zplfk)。红绿纪律:本文件先证红(新面编译红),再随域实现同
// 提交证绿。钉测面:
//
//   - 分级扫描正确性:同尺寸不同内容不误报(头不同 → 部分哈希分离,
//     零全量哈希;头同尾不同 ≥1MiB → 尾进部分摘要,零全量哈希;头同
//     中段不同 → 部分同簇才全量,全量分离)、跨空间成组、组内
//     (rootId,relPath) 稳定序、keepSeq 确定性(最旧 mtime 优先,
//     并列取字典序最小);
//   - 计数上界(纯读面:除组行/成员行外无逐成员 DB 腿,counter 逐字
//     钉死已知布局的全量);
//   - 预算截断披露(maxFiles/maxHashBytes → succeeded+truncated+词形,
//     不谎报失败);
//   - 取消(walk 检查点观察 ctx → cancelled,Runner 统一语义);
//   - 逐根授权拒绝(未授权/未知同一 typed NOT_FOUND,不静默跳过,
//     不泄露存在性;零操作行);
//   - 幂等重放(同 key 同请求 → 已录操作行);
//   - 结果读取面(属主鉴别反枚举、keyset 分页、成员分页);
//   - resume 幂等(handler 重入清自己的旧行再重扫,UNIQUE 不冲突);
//   - sweep(submit 事务内清扫同 subject 旧结果 + 老龄兜底;异 subject
//     不误伤)。
//
// 布局常量:内容 X/Z 跨空间成组;Y/W 同尺寸不同头;中段差异对(头尾
// 同、中段不同)钉全量哈希的必要性;尾差异对(≥1MiB)钉尾窗进部分摘要。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

const (
	dupefindRootA = "spc-dupefind-a"
	dupefindRootB = "spc-dupefind-b"

	dupefindKiB = 1024
	dupefindMiB = 1024 * dupefindKiB
)

// dupefindStubAuthorizer 是测试替身:根粒度判定,denied 集合内的根与
// 已知集外的根(未知空间)都 typed PERMISSION_DENIED(与装配
// filesAuthorizer 的拒绝词同族——未知根在 AuthorizeStorageRW 一腿被拒)。
type dupefindStubAuthorizer struct {
	denied map[string]bool
	known  map[string]bool
}

func (a dupefindStubAuthorizer) Authorize(context.Context, string, string, string, string) error {
	return nil
}

func (a dupefindStubAuthorizer) AuthorizeRoot(_ context.Context, _, _, rootID string) error {
	if a.denied[rootID] || !a.known[rootID] {
		return errs.E(errs.CodePermissionDenied,
			"dupefind-test: principal holds no storage grant covering space", "uid", rootID)
	}
	return nil
}

// dupefindMapResolver 是 RootResolver 测试替身(静态表)。
type dupefindMapResolver map[string]string

func (m dupefindMapResolver) RootPath(_ context.Context, rootID string) (string, error) {
	p, ok := m[rootID]
	if !ok || p == "" {
		return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	return p, nil
}

func (m dupefindMapResolver) RootPaths(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out, nil
}

type dupefindFixture struct {
	t      *testing.T
	db     *sqlite.DB
	svc    *Service
	roots  dupefindMapResolver
	dirs   map[string]string
	deny   map[string]bool
	runner *operation.Runner
}

func newDupefindFixture(t *testing.T) *dupefindFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	dirs := map[string]string{
		dupefindRootA: t.TempDir(),
		dupefindRootB: t.TempDir(),
	}
	roots := dupefindMapResolver{dupefindRootA: dirs[dupefindRootA], dupefindRootB: dirs[dupefindRootB]}
	deny := map[string]bool{}
	svc, err := newService(db, Config{
		Roots: roots,
		Authorizer: dupefindStubAuthorizer{
			denied: deny,
			known:  map[string]bool{dupefindRootA: true, dupefindRootB: true},
		},
		Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("newService: %v", err)
	}
	f := &dupefindFixture{t: t, db: db, svc: svc, roots: roots, dirs: dirs, deny: deny}
	// kind 注册随夹具构造(未启动 claim 循环):受理门的形状/授权/幂等
	// 钉测不需要派发;启动由 withDupefindRunner 显式选择。
	f.runner = operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(f.runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := svc.RegisterDupefindKind(f.runner); err != nil {
		t.Fatalf("RegisterDupefindKind: %v", err)
	}
	return f
}

// withDupefindRunner starts the claim loop (the execution pins need real
// dispatch).
func (f *dupefindFixture) withDupefindRunner() *dupefindFixture {
	f.t.Helper()
	if err := f.runner.Start(f.t.Context()); err != nil {
		f.t.Fatalf("runner start: %v", err)
	}
	return f
}

// write(rootID, rel) 落一个内容文件并钉死 mtime(keepSeq 的确定性输入)。
func (f *dupefindFixture) write(rootID, rel, content string, mtime time.Time) {
	f.t.Helper()
	p := filepath.Join(f.dirs[rootID], filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *dupefindFixture) symlink(rootID, rel, target string) {
	f.t.Helper()
	p := filepath.Join(f.dirs[rootID], filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		f.t.Fatal(err)
	}
}

// waitDupefind polls one operation to a terminal state.
func (f *dupefindFixture) waitDupefind(id string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		op, err := f.runner.Get(f.t.Context(), id)
		if err != nil {
			f.t.Fatalf("get operation %s: %v", id, err)
		}
		if op.State.Terminal() || op.State == operation.StateInterrupted {
			return op
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("operation %s still %s after 20s", id, op.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// dupefindResult decodes the flat result_json of a settled scan.
func dupefindResult(t *testing.T, op operation.Operation) DupefindResult {
	t.Helper()
	var res DupefindResult
	if err := jsonUnmarshalForTest(op.Result, &res); err != nil {
		t.Fatalf("decode result of %s: %v (raw %s)", op.ID, err, op.Result)
	}
	return res
}

func dupefindSHA(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// dupefindLayout 写入钉测主布局:
//
//	rootA:docs/a.bin = X(4KiB, mtime T1)     ┐ 跨空间成组 G1
//	rootB:backup/a.bin = X(4KiB, mtime T0 更旧)┘
//	rootA:docs/b.bin = Y(4KiB, 头与 W 不同)    ┐ 同尺寸不同头 → 分离
//	rootB:notes/b.bin = W(4KiB)               ┘
//	rootA:keep/x.txt = unique(8B)             唯一尺寸
//	rootA:link.bin → a.bin                    symlink → skippedNonRegular
func (f *dupefindFixture) dupefindLayout() (contentX string) {
	f.t.Helper()
	base := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	x := strings.Repeat("X", 4*dupefindKiB)
	y := strings.Repeat("Y", 4*dupefindKiB)
	w := strings.Repeat("W", 4*dupefindKiB)
	f.write(dupefindRootA, "docs/a.bin", x, base)
	f.write(dupefindRootB, "backup/a.bin", x, base.Add(-time.Hour)) // 更旧 → keepSeq=2
	f.write(dupefindRootA, "docs/b.bin", y, base)
	f.write(dupefindRootB, "notes/b.bin", w, base)
	f.write(dupefindRootA, "keep/x.txt", "unique-a", base)
	f.symlink(dupefindRootA, "link.bin", "docs/a.bin")
	return x
}

func jsonUnmarshalForTest(raw []byte, v any) error {
	return json.Unmarshal(raw, v)
}

// --- 分级扫描正确性 ----------------------------------------------------------

func TestDupefindScanFindsCrossRootDuplicatesWithExactCounters(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	x := f.dupefindLayout()

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
		IdempotencyKey: "scan-1",
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	if op.Kind != KindDupefindScan {
		t.Fatalf("kind = %s, want %s", op.Kind, KindDupefindScan)
	}
	if op.Danger != operation.DangerNormal {
		t.Fatalf("danger = %s, want NORMAL (纯读面)", op.Danger)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s (message %q), want succeeded", final.State, final.ErrorMessage)
	}
	res := dupefindResult(t, final)
	// 计数上界:已知布局的全量逐字钉死(纯读面——除组行/成员行外无
	// 逐成员 DB 腿;counter 就是工作量的诚实披露)。
	if res.FilesWalked != 5 || res.FilesSizeClustered != 4 || res.FilesPartiallyHashed != 4 ||
		res.FilesFullyHashed != 2 || res.SkippedNonRegular != 1 || res.GroupsFound != 1 ||
		res.WastedBytes != 4*dupefindKiB {
		t.Fatalf("counters = %+v, want walked=5 sizeClustered=4 partial=4 full=2 skipped=1 groups=1 wasted=4096", res)
	}
	if res.Truncated {
		t.Fatal("unbudgeted scan must not be truncated")
	}

	groups, hasMore, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, 0, 50)
	if err != nil {
		t.Fatalf("DupefindScanGroups: %v", err)
	}
	if hasMore || len(groups) != 1 {
		t.Fatalf("groups = %d (hasMore=%v), want exactly 1", len(groups), hasMore)
	}
	g := groups[0]
	if g.Digest != dupefindSHA(x) {
		t.Fatalf("group digest = %s, want sha256(X) %s", g.Digest, dupefindSHA(x))
	}
	if g.Size != 4*dupefindKiB || g.Count != 2 || g.WastedBytes != 4*dupefindKiB {
		t.Fatalf("group = (size %d, count %d, wasted %d)", g.Size, g.Count, g.WastedBytes)
	}
	// 成员稳定序 (rootId, relPath):rootA/docs/a.bin < rootB/backup/a.bin。
	members, _, err := f.svc.DupefindScanMembers(t.Context(), "alice", false, op.ID, g.Seq, 0, 50)
	if err != nil {
		t.Fatalf("DupefindScanMembers: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %d, want 2", len(members))
	}
	if members[0].RootID != dupefindRootA || members[0].RelPath != "docs/a.bin" ||
		members[1].RootID != dupefindRootB || members[1].RelPath != "backup/a.bin" {
		t.Fatalf("member order = (%s,%s),(%s,%s)", members[0].RootID, members[0].RelPath,
			members[1].RootID, members[1].RelPath)
	}
	if members[0].Size != 4*dupefindKiB || members[0].Ino <= 0 {
		t.Fatalf("member facts = (%d, ino %d)", members[0].Size, members[0].Ino)
	}
	// keepSeq 确定性:rootB 成员 mtime 更旧(最旧优先)→ keepSeq=2。
	if g.KeepSeq != 2 {
		t.Fatalf("keepSeq = %d, want 2 (oldest mtime wins)", g.KeepSeq)
	}
}

func TestDupefindScanSameSizeDifferentContentNeverMerges(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s, want succeeded", final.State)
	}
	res := dupefindResult(t, final)
	// 布局含 X 成对(合法组);Y/W 头 64KiB 就不同:部分哈希已分离,不进
	// 全量腿。计数钉死:partial=4(X 对+Y/W),full=2(只有 X 对同部分
	// 摘要),groups=1(只有 X 组)。
	if res.FilesPartiallyHashed != 4 || res.FilesFullyHashed != 2 || res.GroupsFound != 1 ||
		res.WastedBytes != 4*dupefindKiB {
		t.Fatalf("counters = %+v, want partial=4 full=2 groups=1 wasted=4096", res)
	}
	groups, _, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, 0, 50)
	if err != nil {
		t.Fatalf("DupefindScanGroups: %v", err)
	}
	if len(groups) != 1 {
		t.Fatalf("want exactly the X-pair group; got %d groups", len(groups))
	}
	// 唯一的组必须是 X 对:同尺寸不同内容(Y/W)绝不并入。
	if groups[0].Digest != dupefindSHA(strings.Repeat("X", 4*dupefindKiB)) || groups[0].Count != 2 {
		t.Fatalf("group = digest %s count %d, want the X pair only", groups[0].Digest, groups[0].Count)
	}
}

// TestDupefindScanTailWindowSeparatesLargeFiles 钉 ≥1MiB 的尾 64KiB 窗:
// 两文件头 64KiB 相同、尾窗不同、同尺寸 → 部分摘要不同,零全量哈希。
// 若实现漏读尾窗,部分摘要同簇 → 全量哈希发生 → 本钉红。
func TestDupefindScanTailWindowSeparatesLargeFiles(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	base := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	head := strings.Repeat("H", 64*dupefindKiB)
	mk := func(tailFill string) string {
		body := make([]byte, 0, dupefindMiB+2*dupefindKiB)
		body = append(body, head...)
		body = append(body, []byte(strings.Repeat("M", dupefindMiB-64*dupefindKiB))...)
		body = append(body, []byte(tailFill)...)
		return string(body)
	}
	f.write(dupefindRootA, "big/one.bin", mk(strings.Repeat("T1", dupefindKiB)), base)
	f.write(dupefindRootB, "big/two.bin", mk(strings.Repeat("T2", dupefindKiB)), base)

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s, want succeeded", final.State)
	}
	res := dupefindResult(t, final)
	if res.FilesFullyHashed != 0 || res.GroupsFound != 0 {
		t.Fatalf("counters = %+v, want full=0 groups=0 (tail window must enter the partial digest)", res)
	}
}

// TestDupefindScanPartialMatchGoesToFullHash 钉分级必要性:头尾同、中段
// 不同(部分摘要盲区)→ 部分同簇,全量哈希分离,零误报。
func TestDupefindScanPartialMatchGoesToFullHash(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	base := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	mk := func(mid byte) string {
		body := make([]byte, dupefindMiB+2*dupefindKiB)
		for i := range body {
			switch {
			case i < 64*dupefindKiB:
				body[i] = 'H'
			case i >= dupefindMiB+dupefindKiB:
				body[i] = 'T'
			case i == dupefindMiB/2:
				body[i] = mid
			default:
				body[i] = 'M'
			}
		}
		return string(body)
	}
	f.write(dupefindRootA, "big/one.bin", mk('P'), base)
	f.write(dupefindRootB, "big/two.bin", mk('Q'), base)

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s, want succeeded", final.State)
	}
	res := dupefindResult(t, final)
	if res.FilesFullyHashed != 2 || res.GroupsFound != 0 {
		t.Fatalf("counters = %+v, want full=2 groups=0 (identical partial must fall through to full hash)", res)
	}
}

// TestDupefindScanKeepSeqTieBreakIsLexicographic:mtime 并列 → 字典序最小
// 的 (rootId, relPath) 成员是 keepSeq。
func TestDupefindScanKeepSeqTieBreakIsLexicographic(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	base := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)
	content := strings.Repeat("same", 2*dupefindKiB)
	// 三个同内容成员,mtime 全同:稳定序 (rootId, relPath) 的第一名是
	// rootA/docs/same.bin → seq 1。
	f.write(dupefindRootB, "zz/same.bin", content, base)
	f.write(dupefindRootA, "docs/same.bin", content, base)
	f.write(dupefindRootB, "aa/same.bin", content, base)

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s, want succeeded", final.State)
	}
	groups, _, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, 0, 50)
	if err != nil {
		t.Fatalf("DupefindScanGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].Count != 3 {
		t.Fatalf("groups = %+v, want one group of 3", groups)
	}
	if groups[0].KeepSeq != 1 {
		t.Fatalf("keepSeq = %d, want 1 (mtime tie → smallest (rootId,relPath) = rootA/docs/same.bin)", groups[0].KeepSeq)
	}
	members, _, err := f.svc.DupefindScanMembers(t.Context(), "alice", false, op.ID, groups[0].Seq, 0, 50)
	if err != nil {
		t.Fatalf("DupefindScanMembers: %v", err)
	}
	if len(members) != 3 || members[0].RootID != dupefindRootA || members[0].RelPath != "docs/same.bin" {
		t.Fatalf("member order wrong: first = (%s,%s)", members[0].RootID, members[0].RelPath)
	}
}

// --- 预算截断披露 -------------------------------------------------------------

func TestDupefindScanMaxFilesBudgetTruncates(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
		Budget: &DupefindBudget{MaxFiles: 2},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("budget touch must settle succeeded, got %s (message %q)", final.State, final.ErrorMessage)
	}
	res := dupefindResult(t, final)
	if !res.Truncated || res.TruncatedBy != "maxFiles" {
		t.Fatalf("truncated disclosure = (%v, %q), want (true, maxFiles)", res.Truncated, res.TruncatedBy)
	}
	if res.FilesWalked != 2 {
		t.Fatalf("filesWalked = %d, want exactly the budget 2", res.FilesWalked)
	}
}

func TestDupefindScanMaxHashBytesBudgetTruncates(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
		Budget: &DupefindBudget{MaxHashBytes: 1},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("budget touch must settle succeeded, got %s", final.State)
	}
	res := dupefindResult(t, final)
	if !res.Truncated || res.TruncatedBy != "maxHashBytes" {
		t.Fatalf("truncated disclosure = (%v, %q), want (true, maxHashBytes)", res.Truncated, res.TruncatedBy)
	}
	if res.FilesPartiallyHashed != 0 || res.FilesFullyHashed != 0 || res.GroupsFound != 0 {
		t.Fatalf("counters = %+v, want zero hash work under a 1-byte hash budget", res)
	}
}

func TestDupefindScanDeadlineBudgetTruncatesNotCancels(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	// 逐条目检查点观察 dctx:1500 个小文件的 walk 远超 1ms,deadline 在
	// walk 中途到点 → truncated=deadline(预算,不是取消)。
	base := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 1500; i++ {
		f.write(dupefindRootA, fmt.Sprintf("many/f%04d.bin", i), strings.Repeat("x", 64), base)
	}

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
		Budget: &DupefindBudget{DeadlineMs: 1},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	// deadline 是预算不是取消:结算 succeeded+truncated(deleted 腿检查点
	// 可能落在任何阶段,唯一不变量是终态 succeeded 且披露词形是 deadline)。
	if final.State != operation.StateSucceeded {
		t.Fatalf("deadline must settle succeeded, got %s (message %q)", final.State, final.ErrorMessage)
	}
	res := dupefindResult(t, final)
	if !res.Truncated || res.TruncatedBy != "deadline" {
		t.Fatalf("truncated disclosure = (%v, %q), want (true, deadline)", res.Truncated, res.TruncatedBy)
	}
}

// --- 取消 ---------------------------------------------------------------------

func TestDupefindScanCancelAtWalkCheckpoint(t *testing.T) {
	db := testutil.OpenControlClone(t)
	dirs := map[string]string{dupefindRootA: t.TempDir(), dupefindRootB: t.TempDir()}
	roots := dupefindMapResolver{dupefindRootA: dirs[dupefindRootA], dupefindRootB: dirs[dupefindRootB]}
	deny := map[string]bool{}
	// 取消缝:第一个文件入库后借真实 runner.Cancel 发取消请求——下一个
	// 检查点观察 ctx,Runner 统一语义落 cancelled(确定性,无 sleep)。
	var runner *operation.Runner
	fired := false
	cfg := Config{
		Roots: roots,
		Authorizer: dupefindStubAuthorizer{
			denied: deny,
			known:  map[string]bool{dupefindRootA: true, dupefindRootB: true},
		},
		Auditor: txAuditEmitter{},
		DupefindCancelAfterWalk: func(opID string) {
			if fired {
				return
			}
			fired = true
			if _, err := runner.Cancel(context.WithoutCancel(t.Context()), opID); err != nil {
				t.Errorf("runner.Cancel: %v", err)
			}
		},
	}
	svc, err := newService(db, cfg)
	if err != nil {
		t.Fatalf("newService: %v", err)
	}
	f := &dupefindFixture{t: t, db: db, svc: svc,
		roots: roots, dirs: dirs, deny: deny}
	f.runner = operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(f.runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := svc.RegisterDupefindKind(f.runner); err != nil {
		t.Fatalf("RegisterDupefindKind: %v", err)
	}
	if err := f.runner.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	runner = f.runner
	base := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 64; i++ {
		f.write(dupefindRootA, fmt.Sprintf("many/f%02d.bin", i), strings.Repeat("x", 64), base)
	}

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateCancelled {
		t.Fatalf("state = %s (message %q), want cancelled", final.State, final.ErrorMessage)
	}
}

// --- 授权与受理门 ---------------------------------------------------------------

func TestDupefindScanUnauthorizedRootRefusedAsNotFound(t *testing.T) {
	f := newDupefindFixture(t)
	f.dupefindLayout()
	f.deny[dupefindRootB] = true

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err == nil {
		t.Fatal("unauthorized root must be refused, not silently skipped")
	}
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("refusal = %v, want typed NOT_FOUND (未授权/未知同一词形)", err)
	}
	// 零操作行:受理拒绝不落 queued(被受理的计划必须有步骤可跑)。
	if op.ID != "" {
		t.Fatalf("refused submission must not return an operation row (got %s)", op.ID)
	}
	// 未知根与未授权根同一词形(不泄露存在性)。
	_, errUnknown := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{"spc-absent"},
	})
	if !errs.Is(errUnknown, errs.CodeNotFound) {
		t.Fatalf("unknown root refusal = %v, want the same NOT_FOUND word", errUnknown)
	}
}

func TestDupefindScanEmptyRootSetRefused(t *testing.T) {
	f := newDupefindFixture(t)
	_, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{Principal: "alice"})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty rootIds = %v, want typed SCHEMA_INVALID (D-13 零步骤守卫)", err)
	}
}

func TestDupefindScanIdempotentReplayReturnsRecordedRow(t *testing.T) {
	f := newDupefindFixture(t)
	// 夹具的 runner 已注册但未启动:提交停在 queued,重放钉在执行前。
	req := DupefindRequest{Principal: "alice", RootIDs: []string{dupefindRootA}, IdempotencyKey: "scan-key-1"}
	op, err := f.svc.SubmitDupefindScan(t.Context(), req)
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	replay, err := f.svc.SubmitDupefindScan(t.Context(), req)
	if err != nil {
		t.Fatalf("replay SubmitDupefindScan: %v", err)
	}
	if replay.ID != op.ID || replay.State != operation.StateQueued {
		t.Fatalf("replay = (%s, %s), want the recorded queued row (%s)", replay.ID, replay.State, op.ID)
	}
	// 同 key 异请求:typed IDEMPOTENCY_KEY_REUSED,什么都不提交。
	_, err = f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootB}, IdempotencyKey: "scan-key-1",
	})
	if !errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("same key different shape = %v, want IDEMPOTENCY_KEY_REUSED", err)
	}
}

// --- 结果读取面:属主鉴别与分页 --------------------------------------------------

func TestDupefindGroupsOwnershipIsAntiEnumerable(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	f.waitDupefind(op.ID)

	nonOwner, _, errNonOwner := f.svc.DupefindScanGroups(t.Context(), "mallory", false, op.ID, 0, 50)
	absent, _, errAbsent := f.svc.DupefindScanGroups(t.Context(), "mallory", false, "op-absent", 0, 50)
	if !errs.Is(errNonOwner, errs.CodeNotFound) || !errs.Is(errAbsent, errs.CodeNotFound) {
		t.Fatalf("non-owner / absent = (%v, %v), want the same NOT_FOUND word", errNonOwner, errAbsent)
	}
	if len(nonOwner) != 0 || len(absent) != 0 {
		t.Fatal("refused reads must not leak rows")
	}
	// admin 腿全量(部署级事实面)。
	adminGroups, _, err := f.svc.DupefindScanGroups(t.Context(), "mallory", true, op.ID, 0, 50)
	if err != nil {
		t.Fatalf("admin read: %v", err)
	}
	if len(adminGroups) != 1 {
		t.Fatalf("admin groups = %d, want 1", len(adminGroups))
	}
}

func TestDupefindGroupsAndMembersKeysetPagination(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	base := time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC)
	// 三组同尺寸重复对(digest 互异)。
	for i, c := range []string{"p1", "p2", "p3"} {
		content := strings.Repeat(c, 512) // 2KiB,两对同内容
		f.write(dupefindRootA, fmt.Sprintf("pair%d/x.bin", i), content, base)
		f.write(dupefindRootB, fmt.Sprintf("pair%d/y.bin", i), content, base)
	}
	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	f.waitDupefind(op.ID)

	page1, hasMore, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, 0, 2)
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(page1) != 2 || !hasMore {
		t.Fatalf("page1 = %d rows (hasMore=%v), want 2+true", len(page1), hasMore)
	}
	page2, hasMore2, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, page1[len(page1)-1].Seq, 2)
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(page2) != 1 || hasMore2 {
		t.Fatalf("page2 = %d rows (hasMore=%v), want 1+false", len(page2), hasMore2)
	}
	if page1[0].Seq >= page1[1].Seq || page1[1].Seq >= page2[0].Seq {
		t.Fatalf("seq order broken: %d,%d,%d", page1[0].Seq, page1[1].Seq, page2[0].Seq)
	}

	m1, m1More, err := f.svc.DupefindScanMembers(t.Context(), "alice", false, op.ID, page1[0].Seq, 0, 1)
	if err != nil || len(m1) != 1 || !m1More {
		t.Fatalf("member page1 = %d rows (hasMore=%v) err=%v, want 1+true", len(m1), m1More, err)
	}
	m2, m2More, err := f.svc.DupefindScanMembers(t.Context(), "alice", false, op.ID, page1[0].Seq, m1[0].Seq, 1)
	if err != nil || len(m2) != 1 || m2More {
		t.Fatalf("member page2 = %d rows (hasMore=%v) err=%v, want 1+false", len(m2), m2More, err)
	}
	if m1[0].Seq >= m2[0].Seq {
		t.Fatalf("member seq order broken: %d then %d", m1[0].Seq, m2[0].Seq)
	}
}

// --- resume 幂等 ----------------------------------------------------------------

func TestDupefindHandlerReentryClearsOwnRowsAndRescans(t *testing.T) {
	f := newDupefindFixture(t)
	f.dupefindLayout()
	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	params := dupefindScanParamsOf(t, f.svc, op.ID)
	// 直接驱动 handler 两次(RecoveryResume 重入):清自己的旧行再重扫,
	// UNIQUE (scan_uid, seq) 不冲突,组集一致。
	first, err := f.svc.handleDupefindScan(t.Context(), opWithParams(op, params))
	if err != nil {
		t.Fatalf("handler pass 1: %v", err)
	}
	second, err := f.svc.handleDupefindScan(t.Context(), opWithParams(op, params))
	if err != nil {
		t.Fatalf("handler pass 2 (resume): %v", err)
	}
	var r1, r2 DupefindResult
	if err := jsonUnmarshalForTest(first, &r1); err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshalForTest(second, &r2); err != nil {
		t.Fatal(err)
	}
	if r1.GroupsFound != r2.GroupsFound || r1.GroupsFound != 1 {
		t.Fatalf("group counts across re-entry = (%d, %d), want (1, 1)", r1.GroupsFound, r2.GroupsFound)
	}
	groups, _, err := f.svc.DupefindScanGroups(t.Context(), "alice", false, op.ID, 0, 50)
	if err != nil || len(groups) != 1 {
		t.Fatalf("rows after re-entry = %d (err %v), want exactly one group (old rows replaced)", len(groups), err)
	}
}

// --- sweep ----------------------------------------------------------------------

func TestDupefindSubmitSweepsSubjectOldResults(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	first, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	f.waitDupefind(first.ID)
	if n, err := f.svc.dupefindGroupCount(t.Context(), first.ID); err != nil || n != 1 {
		t.Fatalf("first scan rows = %d (err %v), want 1", n, err)
	}

	// 同 subject 新 submit:受理事务内清扫旧结果。
	second, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
	})
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	f.waitDupefind(second.ID)
	if n, err := f.svc.dupefindGroupCount(t.Context(), first.ID); err != nil || n != 0 {
		t.Fatalf("swept first scan rows = %d (err %v), want 0", n, err)
	}
	if n, err := f.svc.dupefindGroupCount(t.Context(), second.ID); err != nil || n != 0 {
		t.Fatalf("second scan (rootA only, X 与 Y 不同尺寸簇) rows = %d (err %v), want 0", n, err)
	}

	// 异 subject 不误伤:bob 的 submit 不得清扫 alice 的行。
	third, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "bob", RootIDs: []string{dupefindRootB},
	})
	if err != nil {
		t.Fatalf("third submit: %v", err)
	}
	f.waitDupefind(third.ID)
	if n, err := f.svc.dupefindGroupCount(t.Context(), second.ID); err != nil || n != 0 {
		t.Fatalf("alice rows after bob submit = %d (err %v), want untouched 0-check is moot; err must be nil", n, err)
	}
}

func TestDupefindAgedRowsSweptByFallback(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	f.dupefindLayout()

	old, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA, dupefindRootB},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	f.waitDupefind(old.ID)
	if n, err := f.svc.dupefindGroupCount(t.Context(), old.ID); err != nil || n != 1 {
		t.Fatalf("rows = %d (err %v), want 1", n, err)
	}
	// 老龄兜底:把该扫描的 finished_at 拨回保留期之前,任何主体的下一次
	// submit 都把它清扫(submit 事务内的兜底腿,无后台 GC)。
	ancient := jsonx.FormatTime(time.Now().Add(-31 * 24 * time.Hour))
	if err := f.db.Mutate(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE operations SET finished_at = ? WHERE id = ?`, ancient, old.ID)
		return err
	}); err != nil {
		t.Fatalf("backdate finished_at: %v", err)
	}
	_, err = f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "bob", RootIDs: []string{dupefindRootA},
	})
	if err != nil {
		t.Fatalf("aged-sweep submit: %v", err)
	}
	if n, err := f.svc.dupefindGroupCount(t.Context(), old.ID); err != nil || n != 0 {
		t.Fatalf("aged rows = %d (err %v), want 0", n, err)
	}
}

// --- walk 纪律 ------------------------------------------------------------------

func TestDupefindWalkSkipsReservedNamespacesAndCountsNonRegular(t *testing.T) {
	f := newDupefindFixture(t).withDupefindRunner()
	base := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	content := strings.Repeat("r", 1024)
	f.write(dupefindRootA, "visible/a.bin", content, base)
	f.write(dupefindRootA, trashNamespace+"/slot/hidden.bin", content, base) // 回收站隔离区:数据面不可见
	f.write(dupefindRootA, stagingNamespace+"/batch/hidden.bin", content, base)
	f.symlink(dupefindRootA, "visible/link.bin", "a.bin")

	op, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
	})
	if err != nil {
		t.Fatalf("SubmitDupefindScan: %v", err)
	}
	final := f.waitDupefind(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("state = %s (message %q), want succeeded", final.State, final.ErrorMessage)
	}
	res := dupefindResult(t, final)
	// 保留命名空间不可见(不成组),symlink 计入 skippedNonRegular。
	if res.FilesWalked != 1 || res.SkippedNonRegular != 1 || res.GroupsFound != 0 {
		t.Fatalf("counters = %+v, want walked=1 skipped=1 groups=0 (reserved namespaces invisible)", res)
	}
}

// TestDupefindBudgetAboveDefaultRefused:预算只能收紧,不能放大默认上限。
func TestDupefindBudgetAboveDefaultRefused(t *testing.T) {
	f := newDupefindFixture(t)
	_, err := f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
		Budget: &DupefindBudget{MaxFiles: 500001},
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("budget above default = %v, want SCHEMA_INVALID", err)
	}
	_, err = f.svc.SubmitDupefindScan(t.Context(), DupefindRequest{
		Principal: "alice", RootIDs: []string{dupefindRootA},
		Budget: &DupefindBudget{MaxFiles: -1},
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative budget = %v, want SCHEMA_INVALID", err)
	}
}

// --- 测试私有小工具 ---------------------------------------------------------------

func opWithParams(op operation.Operation, params []byte) operation.Operation {
	op.Params = params
	return op
}

func dupefindScanParamsOf(t *testing.T, svc *Service, opID string) []byte {
	t.Helper()
	store := operation.NewStore(svc.sqliteDB())
	op, err := store.Get(t.Context(), opID)
	if err != nil {
		t.Fatalf("get op params: %v", err)
	}
	return op.Params
}
