package files

// fixture_test.go — 文件级测试基座:真临时目录、真文件、克隆的控制库
// (testutil 基线克隆,persistence.md §7)。恢复场景按"逐场景构造崩溃点"
// 落位:手写证据行(ledger 的领域 API,生产同路径)在目标状态,文件系统
// 状态同步构造,然后跑 RedriveBatch 断言恢复后状态。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/testutil"
)

type filesFixture struct {
	t       *testing.T
	svc     *Service
	root    string
	staging string
}

// testRootID 是夹具世界的主 Storage 根 id(naslo-oivm.3:写面按 rootId
// 寻址;夹具的 map 解析器把它指向夹具目录)。需要第二根的测试用
// newFilesFixtureWithRoots 自带解析器。
const testRootID = "spc-test"

// mapRootResolver 是 RootResolver 的测试替身:静态 id→宿主路径表。
type mapRootResolver map[string]string

func (m mapRootResolver) RootPath(_ context.Context, rootID string) (string, error) {
	p, ok := m[rootID]
	if !ok || p == "" {
		return "", errs.E(errs.CodeNotFound, "files: root is not addressable", "rootId", rootID)
	}
	return p, nil
}

func (m mapRootResolver) RootPaths(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out, nil
}

// allowAllAuthorizer 是测试替身:显式选择"全部放行"。生产装配必须注入
// 真实求值器——Service 构造期拒绝 nil Authorizer(fail-closed),测试里的
// 放行只能是看得见的选择,不是缺省行为。
type allowAllAuthorizer struct{}

func (allowAllAuthorizer) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	return nil
}

func (allowAllAuthorizer) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	return nil
}

func newFilesFixture(t *testing.T, cfg Config) *filesFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	if cfg.Roots == nil {
		cfg.Roots = mapRootResolver{testRootID: root}
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = allowAllAuthorizer{}
	}
	if cfg.Auditor == nil {
		cfg.Auditor = txAuditEmitter{}
	}
	svc, err := newService(db, cfg)
	if err != nil {
		t.Fatalf("newService: %v", err)
	}
	staging := filepath.Join(root, stagingNamespace)
	return &filesFixture{t: t, svc: svc, root: root, staging: staging}
}

func (f *filesFixture) writeRel(t *testing.T, rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *filesFixture) mkdirRel(t *testing.T, rel string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.root, filepath.FromSlash(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *filesFixture) removeRel(t *testing.T, rel string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

func (f *filesFixture) renameRel(t *testing.T, from, to string) {
	f.t.Helper()
	if err := os.Rename(filepath.Join(f.root, filepath.FromSlash(from)),
		filepath.Join(f.root, filepath.FromSlash(to))); err != nil {
		t.Fatal(err)
	}
}

func (f *filesFixture) readRel(t *testing.T, rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func (f *filesFixture) existsRel(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	return err == nil
}

func (f *filesFixture) identity(t *testing.T, rel string) FileIdentity {
	f.t.Helper()
	st, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("lstat %s: %v", rel, err)
	}
	return identityOf(st)
}

func (f *filesFixture) statRel(t *testing.T, rel string) os.FileInfo {
	f.t.Helper()
	st, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("lstat %s: %v", rel, err)
	}
	return st
}

// writeStaging seeds a hand-built staging part under the batch's staging dir
// (crash-window construction: STAGED evidence with a real staged file).
func (f *filesFixture) writeStaging(t *testing.T, batchUID, name, content string) FileIdentity {
	f.t.Helper()
	dir := filepath.Join(f.staging, batchUID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return identityOf(st)
}

func (f *filesFixture) stagingPath(batchUID, name string) string {
	return filepath.Join(f.staging, batchUID, name)
}

func sha256hex(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// item builds a crash-window evidence row: defaults mirror what Submit
// records (PENDING, principal alice); tests overwrite the state/anchors to
// place the crash point.
// refusingAuthorizer denies every action (the OP-015 "current authorization
// refuses the resume" shape).
type refusingAuthorizer struct{}

func (refusingAuthorizer) Authorize(_ context.Context, principal, action, rootID, rel string) error {
	return errs.E(errs.CodePermissionDenied,
		"denied by the test authorization policy: "+principal+" "+action+" "+rootID+" "+rel)
}

func (refusingAuthorizer) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return errs.E(errs.CodePermissionDenied,
		"denied by the test authorization policy: "+principal+" "+action+" "+rootID)
}

func item(kind, src, dst string) ItemRecord {
	dstRootID := ""
	if dst != "" {
		dstRootID = testRootID
	}
	return ItemRecord{
		OpKind:    kind,
		Principal: "alice",
		SrcRel:    src,
		DstRel:    dst,
		SrcRootID: testRootID,
		DstRootID: dstRootID,
		State:     StatePending,
	}
}

func testBatchUID() string { return ids.NewUID("fbatchtest-") }

// insertCrash persists the crafted evidence rows for a batch.
func insertCrash(t *testing.T, f *filesFixture, batchUID string, items ...ItemRecord) {
	t.Helper()
	if err := f.svc.Ledger().InsertItems(t.Context(), batchUID, items); err != nil {
		t.Fatalf("insert crash ledger: %v", err)
	}
}

// ---------------------------------------------------------------------------
// 宿主 FS 形状探测与 inode 锚腿的缺席聚合可见性(naslo-yibjk)
// ---------------------------------------------------------------------------

// inodeAnchorLegs 是以「同 FS rename 保 inode」为前提的钉测清单:TMPDIR
// 落在 overlayfs 等会换 inode 的文件系统(容器开发机常见)上时,这些腿
// 的崩溃窗形状无法在该宿主构造,按诚实缺席纪律逐腿 skip。逐腿 skip 没有
// 聚合可见性——「整个 inode 锚矩阵在该宿主没跑」必须由 TestMain 汇总说
// 出来。新增同前提的腿时把名字登记到这里。
var inodeAnchorLegs = []string{
	"TestRecoverySameFsMoveProvenByInode",        // recovery_nx0376_test.go ②
	"TestDQ6MoveBookFsyncBindsToAnchoredParents", // writeface_dq6_test.go
	"TestDQ6MoveBookFsyncFailureIsUncertain",
	"TestDQ6MoveBookPlantedParentNeverAbsorbsFsync",
}

// inodeAnchorSkips 记录运行期实际 skip 的 inode 锚腿(缺席的聚合台账,
// 由 skipInodeAnchorUnavailable 登记;探测只能预测,这里记实况)。
var inodeAnchorSkips sync.Map // test name → true

// skipInodeAnchorUnavailable 是「宿主 rename 换 inode」时的诚实缺席出口:
// 与原地 t.Skip 逐字同语义、同消息,外加缺席登记(TestMain 汇总用)。
func skipInodeAnchorUnavailable(t *testing.T) {
	t.Helper()
	inodeAnchorSkips.Store(t.Name(), true)
	t.Skip("test host: rename changed the inode — the same-FS anchor shape cannot be built here")
}

// probeRenameKeepsInode 在 TMPDIR 上做一次与本包夹具同形的 rename 探测
// (写文件→lstat→rename→lstat→SameObject;不进任何断言,只描述宿主
// 形状)。失败按「不可判定」上报,不猜。
func probeRenameKeepsInode() (keeps bool, detail string) {
	dir, err := os.MkdirTemp("", "naslo-fs-shape-")
	if err != nil {
		return false, fmt.Sprintf("probe temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	p := filepath.Join(dir, "anchor.bin")
	if err := os.WriteFile(p, []byte("shape"), 0o600); err != nil {
		return false, fmt.Sprintf("probe write: %v", err)
	}
	st, err := os.Lstat(p)
	if err != nil {
		return false, fmt.Sprintf("probe lstat: %v", err)
	}
	before := identityOf(st)
	q := filepath.Join(dir, "renamed.bin")
	if err := os.Rename(p, q); err != nil {
		return false, fmt.Sprintf("probe rename: %v", err)
	}
	st, err = os.Lstat(q)
	if err != nil {
		return false, fmt.Sprintf("probe lstat renamed: %v", err)
	}
	after := identityOf(st)
	return after.SameObject(before), fmt.Sprintf("ino %d → %d, dev %d, under %s",
		before.Ino, after.Ino, before.Dev, os.TempDir())
}

// TestMain 探测宿主 FS 形状一次并给出 inode 锚腿的聚合可见性:支持的
// 宿主照常跑全部腿;rename 换 inode 的宿主上这些腿按诚实缺席纪律 skip
// ——缺席本身合规,缺席不可见才是缺陷。探测行在 m.Run 前直写 stdout
// (不进测试输出缓冲,普通 go test 不带 -v 也可见);实际 skip 台账在
// m.Run 后按实况汇总。
func TestMain(m *testing.M) {
	keeps, detail := probeRenameKeepsInode()
	runnable := len(inodeAnchorLegs)
	if !keeps {
		runnable = 0
	}
	fmt.Printf("host FS shape: rename keeps inode = %t (%s) — %d/%d inode-anchored legs runnable: %s\n",
		keeps, detail, runnable, len(inodeAnchorLegs), strings.Join(inodeAnchorLegs, ", "))
	code := m.Run()
	skipped := 0
	inodeAnchorSkips.Range(func(_, _ any) bool { skipped++; return true })
	if skipped > 0 {
		fmt.Printf("host FS shape: %d/%d inode-anchored legs skipped on this host (honest absence, not passes; see per-leg skip reasons in -v output)\n",
			skipped, len(inodeAnchorLegs))
	}
	os.Exit(code)
}
